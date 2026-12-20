package ledger_test

// Regression tests for the Phase 1 review: roles on opening/adjustment,
// balance locks, limits, categories and the posting-shape invariant.

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// waitFor polls cond until it holds (or fails the test after 10 s).
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// waitingBackends counts this database's backends waiting for a heavyweight
// lock; with locktype "advisory", only those waiting for an advisory lock.
func waitingBackends(t *testing.T, st *store.Store, locktype string) int64 {
	if locktype == "advisory" {
		return scalar(t, st, `SELECT count(*) FROM pg_locks l JOIN pg_database d ON d.oid = l.database
			WHERE d.datname = current_database() AND NOT l.granted AND l.locktype = 'advisory'`)
	}
	return scalar(t, st, `SELECT count(*) FROM pg_stat_activity
		WHERE datname = current_database() AND wait_event_type = 'Lock'`)
}

// holdRow locks one row FOR UPDATE in a separate transaction until release.
func holdRow(t *testing.T, st *store.Store, sql string, args ...any) (release func()) {
	t.Helper()
	ctx := context.Background()
	tx, err := st.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, sql, args...); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	var once sync.Once
	release = func() { once.Do(func() { _ = tx.Rollback(ctx) }) }
	t.Cleanup(release)
	return release
}

func TestOpeningAndAdjustmentNeedAccountManagement(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	proxy := newUser(t, f.st)
	f.addMember(proxy, "proxy")
	acc := f.account("Omonat", "deposit", "", 10_000)
	opening := scalar(t, f.st, "SELECT id FROM transactions WHERE account_id = $1 AND type = 'opening'", acc.ID)
	_, adj, err := f.svc.AdjustAccount(ctx, f.user, f.hh, acc.ID, 4_000, "")
	if err != nil || adj == nil {
		t.Fatal(err)
	}
	for _, id := range []int64{opening, adj.ID} {
		if _, err := f.svc.UpdateTransaction(ctx, proxy, f.hh, id, ledger.TransactionPatch{AmountMinor: i64(1)}); !errors.Is(err, access.ErrForbidden) {
			t.Fatalf("proxy edits %d: %v", id, err)
		}
		if _, err := f.svc.UpdateTransaction(ctx, proxy, f.hh, id, ledger.TransactionPatch{Note: ptr("x")}); !errors.Is(err, access.ErrForbidden) {
			t.Fatalf("proxy edits the note of %d: %v", id, err)
		}
		if err := f.svc.DeleteTransaction(ctx, proxy, f.hh, id); !errors.Is(err, access.ErrForbidden) {
			t.Fatalf("proxy deletes %d: %v", id, err)
		}
	}
	f.expectBalances("untouched by the proxy", map[int64]int64{acc.ID: 4_000})
	// The proxy still edits and deletes ordinary transactions …
	e := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 100, AccountID: f.cash, CategoryID: f.cats["food"]})
	if _, err := f.svc.UpdateTransaction(ctx, proxy, f.hh, e.ID, ledger.TransactionPatch{AmountMinor: i64(200)}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DeleteTransaction(ctx, proxy, f.hh, e.ID); err != nil {
		t.Fatal(err)
	}
	// … and the owner still edits and deletes openings.
	f.update(opening, ledger.TransactionPatch{AmountMinor: i64(20_000)})
	if err := f.svc.DeleteTransaction(ctx, f.user, f.hh, adj.ID); err != nil {
		t.Fatal(err)
	}
	f.expectBalances("owner edits", map[int64]int64{acc.ID: 20_000})

	// RLS is the backstop: even bypassing the service, the proxy's role
	// cannot change or delete an opening row.
	for _, sql := range []string{
		"UPDATE transactions SET note = 'x' WHERE id = $1",
		"DELETE FROM transactions WHERE id = $1",
	} {
		var n int64
		err := f.st.WithUser(ctx, proxy, func(tx *store.Tx) error {
			ct, err := tx.Raw.Exec(ctx, sql, opening)
			n = ct.RowsAffected()
			return err
		})
		if err != nil || n != 0 {
			t.Fatalf("%s as proxy: %d rows, %v", sql, n, err)
		}
	}
}

// TestBalanceLockAgainstAdjust: an adjustment has read the balance and is
// about to write; a concurrent delete or move of a transaction on the same
// account must wait for it instead of committing underneath (which would
// leave the account off the counted amount). The adjustment is held right
// after its balance read by locking its author's membership row, which its
// INSERT's foreign-key check needs; the other writer is another member.
func TestBalanceLockAgainstAdjust(t *testing.T) {
	for _, op := range []string{"delete", "move"} {
		t.Run(op, func(t *testing.T) {
			f := newFixture(t, "UZS")
			ctx := context.Background()
			adult := newUser(t, f.st)
			f.addMember(adult, "adult")
			card := f.account("Karta", "card", "", 0)
			e := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 500, AccountID: f.cash, CategoryID: f.cats["food"]})

			release := holdRow(t, f.st, "SELECT 1 FROM memberships WHERE id = $1 FOR UPDATE", f.member)
			type adjResult struct {
				tr  *ledger.Transaction
				err error
			}
			adjDone := make(chan adjResult, 1)
			go func() {
				_, tr, err := f.svc.AdjustAccount(ctx, f.user, f.hh, f.cash, 1_000, "sanadim")
				adjDone <- adjResult{tr, err}
			}()
			waitFor(t, "the adjustment to block after reading the balance", func() bool { return waitingBackends(t, f.st, "") >= 1 })

			opDone := make(chan error, 1)
			go func() {
				if op == "delete" {
					opDone <- f.svc.DeleteTransaction(ctx, adult, f.hh, e.ID)
					return
				}
				_, err := f.svc.UpdateTransaction(ctx, adult, f.hh, e.ID, ledger.TransactionPatch{AccountID: i64(card.ID)})
				opDone <- err
			}()
			deadline := time.Now().Add(10 * time.Second)
			for waitingBackends(t, f.st, "advisory") == 0 {
				select {
				case err := <-opDone:
					t.Fatalf("%s committed while an adjustment of the account was in flight (err %v)", op, err)
				default:
				}
				if time.Now().After(deadline) {
					t.Fatalf("%s neither waited nor finished", op)
				}
				time.Sleep(5 * time.Millisecond)
			}
			release()
			r := <-adjDone
			if err := <-opDone; err != nil || r.err != nil {
				t.Fatalf("adjust %v, %s %v", r.err, op, err)
			}
			// Serialised adjust → op: the adjustment counted the expense …
			if r.tr == nil || r.tr.AmountMinor != 1_500 {
				t.Fatalf("adjustment: %+v", r.tr)
			}
			// … and the later delete/move gave the 500 back.
			f.expectBalances("after both", map[int64]int64{f.cash: 1_500})
		})
	}
}

// fullAccount is an account at the balance bound: its opening, written
// directly (the service never writes one that large; the database accepts it).
func (f *fx) fullAccount() ledger.Account {
	f.t.Helper()
	ctx := context.Background()
	full := f.account("Toʻla", "deposit", "", 0)
	err := f.st.WithSystem(ctx, func(tx *store.Tx) error {
		var id int64
		if err := tx.Raw.QueryRow(ctx, `INSERT INTO transactions (household_id, type, occurred_at, amount_minor, currency, account_id, member_id, created_by)
			VALUES ($1, 'opening', now(), $2, 'UZS', $3, $4, $4) RETURNING id`, f.hh, ledger.MaxBalanceMinor, full.ID, f.member).Scan(&id); err != nil {
			return err
		}
		_, err := tx.Raw.Exec(ctx, `INSERT INTO postings (household_id, transaction_id, leg, account_id, amount_minor, currency)
			VALUES ($1, $2, 'account', $3, $4, 'UZS'), ($1, $2, 'equity', NULL, -$4::bigint, 'UZS')`, f.hh, id, full.ID, ledger.MaxBalanceMinor)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return full
}

func TestBalanceAndAmountBounds(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	if ledger.MaxAmountMinor != 10_000_000_000_000 || ledger.MaxBalanceMinor != 9_000_000_000_000_000 {
		t.Fatal("bounds changed")
	}
	if _, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeIncome, AmountMinor: ledger.MaxAmountMinor + 1, AccountID: f.cash, CategoryID: f.cats["salary"]}); !isValidation(err, "amountMinor") {
		t.Fatalf("amount over 10^13: %v", err)
	}
	if _, err := f.svc.CreateAccount(ctx, f.user, f.hh, ledger.AccountCreate{Name: "X", Type: "cash", OpeningBalanceMinor: -ledger.MaxAmountMinor - 1}); !isValidation(err, "openingBalanceMinor") {
		t.Fatalf("opening over 10^13: %v", err)
	}

	full := f.fullAccount()
	e := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 100, AccountID: full.ID, CategoryID: f.cats["food"]})
	if _, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeIncome, AmountMinor: 101, AccountID: full.ID, CategoryID: f.cats["salary"]}); !isValidation(err, "amountMinor") {
		t.Fatalf("income past the balance bound: %v", err)
	}
	if _, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 101, AccountID: f.cash, ToAccountID: full.ID}); !isValidation(err, "amountMinor") {
		t.Fatalf("transfer into the full account: %v", err)
	}
	inc := f.create(ledger.NewTransaction{Type: ledger.TypeIncome, AmountMinor: 101, AccountID: f.cash, CategoryID: f.cats["salary"]})
	if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, inc.ID, ledger.TransactionPatch{AccountID: i64(full.ID)}); !isValidation(err, "amountMinor") {
		t.Fatalf("moving an income onto the full account: %v", err)
	}
	if _, _, err := f.svc.AdjustAccount(ctx, f.user, f.hh, full.ID, ledger.MaxBalanceMinor+1, ""); !isValidation(err, "actualBalanceMinor") {
		t.Fatalf("adjust past the bound: %v", err)
	}
	// Exactly at the bound is fine.
	if err := f.svc.DeleteTransaction(ctx, f.user, f.hh, e.ID); err != nil {
		t.Fatal(err)
	}
	f.expectBalances("at the bound", map[int64]int64{full.ID: ledger.MaxBalanceMinor, f.cash: 101})
}

func TestAccountAndCategoryLimits(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	isLimit := func(err error, kind string) bool {
		var le *access.LimitError
		return errors.Is(err, access.ErrLimitReached) && errors.As(err, &le) && le.Kind == kind
	}

	// Accounts: one is seeded; fill to 95, then 10 concurrent creates admit exactly 5.
	for range 94 {
		f.account("A", "cash", "", 0)
	}
	var wg sync.WaitGroup
	errs := make([]error, 10)
	for i := range errs {
		wg.Go(func() {
			_, errs[i] = f.svc.CreateAccount(ctx, f.user, f.hh, ledger.AccountCreate{Name: "B", Type: "cash"})
		})
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case !isLimit(err, "accounts"):
			t.Fatalf("concurrent account create: %v", err)
		}
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM accounts WHERE household_id = $1", f.hh); ok != 5 || n != 100 {
		t.Fatalf("accounts: %d created, %d total", ok, n)
	}
	_, err := f.svc.CreateAccount(ctx, f.user, f.hh, ledger.AccountCreate{Name: "C", Type: "cash"})
	if !isLimit(err, "accounts") {
		t.Fatalf("101st account: %v", err)
	}
	var he *httpx.Error
	if !errors.As(access.HTTP(err), &he) || he.Status != 409 || he.Code != httpx.CodeLimitReached || he.Message != "Xonadonda koʻpi bilan 100 ta hisob boʻlishi mumkin" {
		t.Fatalf("HTTP mapping: %+v", he)
	}

	// Categories: 27 are seeded (24 + two debt categories of 0003 + cashback of 0024); archived ones count too.
	for i := range 267 {
		c, err := f.svc.CreateCategory(ctx, f.user, f.hh, ledger.CategoryCreate{Kind: "expense", Name: "K"})
		if err != nil {
			t.Fatalf("category %d: %v", i, err)
		}
		if i%2 == 0 {
			if _, err := f.svc.UpdateCategory(ctx, f.user, f.hh, c.ID, ledger.CategoryPatch{Archived: ptr(true)}); err != nil {
				t.Fatal(err)
			}
		}
	}
	errs = make([]error, 10)
	for i := range errs {
		wg.Go(func() {
			_, errs[i] = f.svc.CreateCategory(ctx, f.user, f.hh, ledger.CategoryCreate{Kind: "income", Name: "D", ParentID: i64(f.cats["salary"])})
		})
	}
	wg.Wait()
	ok = 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case !isLimit(err, "categories"):
			t.Fatalf("concurrent category create: %v", err)
		}
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM categories WHERE household_id = $1", f.hh); ok != 6 || n != 300 {
		t.Fatalf("categories: %d created, %d total", ok, n)
	}
}

func TestCategoryArchiveCascade(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	food := f.cats["food"]
	bread, err := f.svc.CreateCategory(ctx, f.user, f.hh, ledger.CategoryCreate{Kind: "expense", Name: "Non", ParentID: i64(food)})
	if err != nil {
		t.Fatal(err)
	}
	meat, err := f.svc.CreateCategory(ctx, f.user, f.hh, ledger.CategoryCreate{Kind: "expense", Name: "Goʻsht", ParentID: i64(food)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdateCategory(ctx, f.user, f.hh, food, ledger.CategoryPatch{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	archived := func(id int64) bool {
		return scalar(t, f.st, "SELECT count(*) FROM categories WHERE id = $1 AND archived_at IS NOT NULL", id) == 1
	}
	if !archived(bread.ID) || !archived(meat.ID) {
		t.Fatal("children of an archived parent must be archived too")
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM audit_log WHERE action = 'category.update' AND entity_id IN ($1, $2)", bread.ID, meat.ID); n != 2 {
		t.Fatalf("audit rows for the archived children: %d", n)
	}
	// A child cannot come back while its parent is archived …
	if _, err := f.svc.UpdateCategory(ctx, f.user, f.hh, bread.ID, ledger.CategoryPatch{Archived: ptr(false)}); !isArchived(err, "parentId") {
		t.Fatalf("un-archive under an archived parent: %v", err)
	}
	// … no new child can be added under it, and "has children" still counts the archived ones.
	if _, err := f.svc.CreateCategory(ctx, f.user, f.hh, ledger.CategoryCreate{Kind: "expense", Name: "Sut", ParentID: i64(food)}); !isArchived(err, "parentId") {
		t.Fatalf("child under an archived parent: %v", err)
	}
	if _, err := f.svc.UpdateCategory(ctx, f.user, f.hh, food, ledger.CategoryPatch{ParentID: optional(f.cats["cafe"])}); !isValidation(err, "parentId") {
		t.Fatalf("parent with archived children gets a parent: %v", err)
	}
	// Moving it to the top level, or un-archiving the parent first, works.
	if c, err := f.svc.UpdateCategory(ctx, f.user, f.hh, meat.ID, ledger.CategoryPatch{Archived: ptr(false), ParentID: null[int64]()}); err != nil || c.Archived || c.ParentID != nil {
		t.Fatalf("un-archive to the top level: %+v %v", c, err)
	}
	if _, err := f.svc.UpdateCategory(ctx, f.user, f.hh, food, ledger.CategoryPatch{Archived: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if c, err := f.svc.UpdateCategory(ctx, f.user, f.hh, bread.ID, ledger.CategoryPatch{Archived: ptr(false)}); err != nil || c.Archived {
		t.Fatalf("un-archive after the parent: %+v %v", c, err)
	}
	// Renaming an archived child under an archived parent stays possible.
	if _, err := f.svc.UpdateCategory(ctx, f.user, f.hh, food, ledger.CategoryPatch{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdateCategory(ctx, f.user, f.hh, bread.ID, ledger.CategoryPatch{Name: ptr("Non-patir")}); err != nil {
		t.Fatalf("rename an archived child: %v", err)
	}
}

// TestConcurrentReparentNoCycle: "A under B" and "B under A" at the same time.
// Both requests are released together after both have started (the test
// holds the two rows until then), so without row locks taken before the
// checks both would pass them on the same snapshot and commit a cycle.
func TestConcurrentReparentNoCycle(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	a, b := f.cats["food"], f.cats["cafe"]
	release := holdRow(t, f.st, "SELECT 1 FROM categories WHERE id IN ($1, $2) FOR UPDATE", a, b)
	errs := make(chan error, 2)
	for _, pair := range [][2]int64{{a, b}, {b, a}} {
		go func() {
			_, err := f.svc.UpdateCategory(ctx, f.user, f.hh, pair[0], ledger.CategoryPatch{ParentID: optional(pair[1])})
			errs <- err
		}()
	}
	waitFor(t, "both re-parents to block", func() bool { return waitingBackends(t, f.st, "") >= 2 })
	release()
	e1, e2 := <-errs, <-errs
	if (e1 == nil) == (e2 == nil) {
		t.Fatalf("exactly one re-parent must win: %v / %v", e1, e2)
	}
	if e1 != nil && !isValidation(e1, "parentId") || e2 != nil && !isValidation(e2, "parentId") {
		t.Fatalf("loser must be a parentId validation error: %v / %v", e1, e2)
	}
	if n := scalar(t, f.st, `SELECT count(*) FROM categories c JOIN categories p ON p.id = c.parent_id
		WHERE c.household_id = $1 AND p.parent_id IS NOT NULL`, f.hh); n != 0 {
		t.Fatalf("%d categories three levels deep (cycle)", n)
	}
}

func TestPostingShapeInvariantSurfaces(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	other := f.account("Boshqa", "card", "", 0)
	tr := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 5, AccountID: f.cash, CategoryID: f.cats["food"]})
	// Simulate a bug: a balanced extra pair (another account +1, equity −1)
	// that passes the sum and header checks but not the shape check.
	err := access.Classify(ctx, f.st.WithUser(ctx, f.user, func(tx *store.Tx) error {
		_, err := tx.Raw.Exec(ctx, `INSERT INTO postings (household_id, transaction_id, leg, account_id, amount_minor, currency)
			VALUES ($1, $2, 'account', $3, 1, 'UZS'), ($1, $2, 'equity', NULL, -1, 'UZS')`, f.hh, tr.ID, other.ID)
		return err
	}))
	if !errors.Is(err, access.ErrLedgerInvariant) {
		t.Fatalf("want ErrLedgerInvariant, got %v", err)
	}
	var he *httpx.Error
	if !errors.As(access.HTTP(err), &he) || he.Status != 500 || he.Code != httpx.CodeInternal {
		t.Fatalf("HTTP mapping: %+v", he)
	}
	f.expectBalances("rolled back", map[int64]int64{f.cash: -5, other.ID: 0})
}
