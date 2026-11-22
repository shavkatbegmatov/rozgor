package ledger_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// tashkent is the fixtures' household time zone (the default).
var tashkent = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Tashkent")
	if err != nil {
		panic(err)
	}
	return loc
}()

// localDay is the civil date d days after today in Asia/Tashkent.
func localDay(d int) time.Time {
	y, m, dd := time.Now().In(tashkent).Date()
	return time.Date(y, m, dd, 0, 0, 0, 0, time.UTC).AddDate(0, 0, d)
}

// openAt is the instant a reveal date opens in Asia/Tashkent (plus a minute).
func openAt(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 1, 0, 0, tashkent)
}

// secretFx is a household with the owner (the secret's author unless said
// otherwise) and a real adult member, and a secret gift recorded by the owner.
type secretFx struct {
	*fx
	adultUser, adult int64
	gift             ledger.Transaction // as the author sees it
	until            time.Time
	secretCat        int64
}

const giftNote = "Velosiped Aliga tugʻilgan kuniga"

func newSecretFx(t *testing.T) *secretFx {
	f := newFixture(t, "UZS")
	s := &secretFx{fx: f}
	s.adultUser = newUser(t, f.st)
	s.adult = f.addMember(s.adultUser, "adult")
	f.fund(f.cash, 10_000_000)
	s.until = localDay(10)
	tr, created, err := f.svc.CreateTransaction(ledger.ShowOwnSecrets(context.Background()), f.user, f.hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 2_500_000, AccountID: f.cash, CategoryID: f.cats["gifts"],
		Note: giftNote, SecretUntil: &s.until,
	})
	if err != nil || !created {
		t.Fatalf("create secret: created=%v err=%v", created, err)
	}
	s.gift = tr
	s.secretCat = scalar(t, f.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'secret'", f.hh)
	return s
}

func (s *secretFx) get(user int64, own bool) ledger.Transaction {
	s.t.Helper()
	ctx := context.Background()
	if own {
		ctx = ledger.ShowOwnSecrets(ctx)
	}
	tr, err := s.svc.GetTransaction(ctx, user, s.hh, s.gift.ID)
	if err != nil {
		s.t.Fatal(err)
	}
	return tr
}

// expectSealed: what everyone but the author sees.
func (s *secretFx) expectSealed(what string, tr ledger.Transaction) {
	s.t.Helper()
	if !tr.Secret || tr.CategoryID == nil || *tr.CategoryID != s.secretCat || tr.Note != "" || tr.SecretUntil != nil {
		s.t.Fatalf("%s: not sealed: %+v", what, tr)
	}
	if tr.AmountMinor != 2_500_000 || tr.Account() != s.cash || tr.MemberID != s.member {
		s.t.Fatalf("%s: amount, account or member hidden: %+v", what, tr)
	}
}

// expectReal: the author's view (or anyone's after the reveal when open).
func (s *secretFx) expectReal(what string, tr ledger.Transaction, secret bool) {
	s.t.Helper()
	if tr.Secret != secret || tr.CategoryID == nil || *tr.CategoryID != s.cats["gifts"] || tr.Note != giftNote {
		s.t.Fatalf("%s: %+v", what, tr)
	}
	if secret && (tr.SecretUntil == nil || *tr.SecretUntil != s.until.Format(time.DateOnly)) {
		s.t.Fatalf("%s: secretUntil %v, want %s", what, tr.SecretUntil, s.until.Format(time.DateOnly))
	}
	if !secret && tr.SecretUntil != nil {
		s.t.Fatalf("%s: secretUntil %v on an open expense", what, *tr.SecretUntil)
	}
}

func (s *secretFx) list(user int64, flt ledger.Filter) []ledger.Transaction {
	s.t.Helper()
	page, err := s.svc.ListTransactions(ledger.ShowOwnSecrets(context.Background()), user, s.hh, flt)
	if err != nil {
		s.t.Fatal(err)
	}
	return page.Items
}

func findTx(items []ledger.Transaction, id int64) (ledger.Transaction, bool) {
	for _, t := range items {
		if t.ID == id {
			return t, true
		}
	}
	return ledger.Transaction{}, false
}

func (s *secretFx) summaryOf(user int64) ledger.Summary {
	s.t.Helper()
	sum, err := s.svc.Summary(context.Background(), user, s.hh, time.Now().Add(-48*time.Hour), time.Now().Add(48*time.Hour))
	if err != nil {
		s.t.Fatal(err)
	}
	return sum
}

func categoryTotal(sum ledger.Summary, cat int64) int64 {
	var n int64
	for _, c := range sum.ByCategory {
		if c.CategoryID == cat {
			n += c.AmountMinor
		}
	}
	return n
}

// Before the reveal: the author sees the real category, note and date (in
// the app's views only); everyone else, the owner role included, sees the
// sealed form. Balances and totals are identical; the amount sits in the
// "Sirli xarajat" bucket for everybody.
func TestSecretExpenseSealedForOthers(t *testing.T) {
	s := newSecretFx(t)
	s.expectReal("create response", s.gift, true)
	s.expectReal("author, detail", s.get(s.user, true), true)
	s.expectSealed("author, outside the app views (bot, exports)", s.get(s.user, false))
	s.expectSealed("adult, detail", s.get(s.adultUser, true))

	// History.
	if tr, ok := findTx(s.list(s.adultUser, ledger.Filter{}), s.gift.ID); !ok {
		t.Fatal("adult: secret expense missing from history")
	} else {
		s.expectSealed("adult, history", tr)
	}
	if tr, ok := findTx(s.list(s.user, ledger.Filter{}), s.gift.ID); !ok {
		t.Fatal("author: secret expense missing from history")
	} else {
		s.expectReal("author, history", tr, true)
	}
	// Filters by what is hidden find nothing; by the bucket, the row.
	for name, flt := range map[string]ledger.Filter{
		"real category": {CategoryID: s.cats["gifts"]},
		"note search":   {Q: "Velosiped"},
	} {
		if _, ok := findTx(s.list(s.adultUser, flt), s.gift.ID); ok {
			t.Fatalf("adult: filter by %s returned the secret expense", name)
		}
	}
	if _, ok := findTx(s.list(s.adultUser, ledger.Filter{CategoryID: s.secretCat}), s.gift.ID); !ok {
		t.Fatal("adult: filter by the secret bucket misses the expense")
	}

	// Balances and summary: identical for both; the amount in the bucket.
	ab, err := s.svc.ListAccounts(context.Background(), s.adultUser, s.hh, true)
	if err != nil {
		t.Fatal(err)
	}
	ob := s.balances()
	for _, a := range ab {
		if ob[a.ID] != a.BalanceMinor {
			t.Fatalf("balance of %d: author %d, adult %d", a.ID, ob[a.ID], a.BalanceMinor)
		}
	}
	if ob[s.cash] != 10_000_000-2_500_000 {
		t.Fatalf("cash balance %d", ob[s.cash])
	}
	for who, user := range map[string]int64{"author": s.user, "adult": s.adultUser} {
		sum := s.summaryOf(user)
		if got := categoryTotal(sum, s.secretCat); got != 2_500_000 {
			t.Fatalf("%s: secret bucket %d", who, got)
		}
		if got := categoryTotal(sum, s.cats["gifts"]); got != 0 {
			t.Fatalf("%s: real category shows %d before the reveal", who, got)
		}
		if len(sum.Totals) != 1 || sum.Totals[0].ExpenseMinor != 2_500_000 {
			t.Fatalf("%s: totals %+v", who, sum.Totals)
		}
	}

	// The details table: RLS shows it to the author only, not to the owner
	// role of another member nor to the adult.
	count := func(user int64) int64 {
		var n int64
		err := s.st.WithUser(context.Background(), user, func(tx *store.Tx) error {
			return tx.Raw.QueryRow(context.Background(), "SELECT count(*) FROM secret_expenses").Scan(&n)
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count(s.user) != 1 || count(s.adultUser) != 0 {
		t.Fatalf("secret_expenses visible: author %d, adult %d", count(s.user), count(s.adultUser))
	}
	// The audit log's snapshots never hold the hidden note; its write-only
	// column does (the full copy), and the app role cannot read that column.
	if n := scalar(t, s.st, "SELECT count(*) FROM audit_log WHERE household_id = $1 AND (before::text LIKE '%Velosiped%' OR after::text LIKE '%Velosiped%')", s.hh); n != 0 {
		t.Fatalf("audit snapshots carry the hidden note (%d rows)", n)
	}
	if n := scalar(t, s.st, "SELECT count(*) FROM audit_log WHERE household_id = $1 AND action = 'transaction.create' AND entity_id = $2 AND hidden->'after'->>'note' = $3 AND (hidden->'after'->>'categoryId')::bigint = $4", s.hh, s.gift.ID, giftNote, s.cats["gifts"]); n != 1 {
		t.Fatalf("create audit row without the hidden fields: %d", n)
	}
	for who, user := range map[string]int64{"author": s.user, "adult": s.adultUser} {
		err := s.st.WithUser(context.Background(), user, func(tx *store.Tx) error {
			var h *string
			return tx.Raw.QueryRow(context.Background(), "SELECT hidden::text FROM audit_log LIMIT 1").Scan(&h)
		})
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Fatalf("%s reads audit_log.hidden: %v", who, err)
		}
	}
	s.checkInvariants("sealed")
}

// hidden returns audit_log.hidden->side of the newest row of action on id
// (read as the owner role, as the operator would).
func (s *secretFx) hidden(action string, id int64, side string) (note string, category int64) {
	s.t.Helper()
	var n *string
	var c *int64
	err := s.st.Pool.QueryRow(context.Background(), `SELECT hidden->$3->>'note', (hidden->$3->>'categoryId')::bigint FROM audit_log
		WHERE household_id = $1 AND action = $2 AND entity_id = $4 ORDER BY id DESC LIMIT 1`, s.hh, action, side, id).Scan(&n, &c)
	if err != nil {
		s.t.Fatalf("audit %s of %d: %v", action, id, err)
	}
	if n == nil || c == nil {
		s.t.Fatalf("audit %s of %d: no hidden %s", action, id, side)
	}
	return *n, *c
}

// The owner role does not make an exception: a secret recorded by an adult
// is closed to the household's owner in the database, as in the API.
func TestSecretExpenseClosedToTheOwner(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	authorUser := newUser(t, f.st)
	author := f.addMember(authorUser, "adult")
	otherUser := newUser(t, f.st)
	f.addMember(otherUser, "adult")
	acc := f.ownedAccount("Karta", "UZS", &author)
	f.fund(acc.ID, 1_000_000)
	until := localDay(4)
	tr, _, err := f.svc.CreateTransaction(ctx, authorUser, f.hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 500, AccountID: acc.ID, CategoryID: f.cats["gifts"], Note: "Uzuk", SecretUntil: &until,
	})
	if err != nil {
		t.Fatal(err)
	}
	count := func(user int64) (n int64) {
		err := f.st.WithUser(ctx, user, func(tx *store.Tx) error {
			return tx.Raw.QueryRow(ctx, "SELECT count(*) FROM secret_expenses WHERE household_id = $1", f.hh).Scan(&n)
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count(f.user) != 0 || count(otherUser) != 0 || count(authorUser) != 1 {
		t.Fatalf("secret_expenses rows: owner %d, adult %d, author %d", count(f.user), count(otherUser), count(authorUser))
	}
	seen, err := f.svc.GetTransaction(ledger.ShowOwnSecrets(ctx), f.user, f.hh, tr.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !seen.Secret || seen.Note != "" || *seen.CategoryID == f.cats["gifts"] || seen.SecretUntil != nil {
		t.Fatalf("owner sees: %+v", seen)
	}
	if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, tr.ID, ledger.TransactionPatch{SecretUntil: null[time.Time]()}); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("owner opening it: %v", err)
	}
}

// A repeated clientId never turns a secret request into a plain "saved" (or
// back): the secret and its date are part of the request.
func TestSecretExpenseIdempotency(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := ledger.ShowOwnSecrets(context.Background())
	f.fund(f.cash, 1_000_000)
	day, other := localDay(5), localDay(6)
	in := func(key string, until *time.Time) ledger.NewTransaction {
		return ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 700, AccountID: f.cash, CategoryID: f.cats["gifts"], ClientID: key, SecretUntil: until}
	}
	create := func(n ledger.NewTransaction) (ledger.Transaction, bool, error) {
		return f.svc.CreateTransaction(ctx, f.user, f.hh, n)
	}
	// Plain first, then the same key asking for a secret: 409, nothing sealed.
	plain, _, err := create(in("6f1c2a4e-8b7d-4c3a-9e5f-0a1b2c3d4e61", nil))
	if err != nil {
		t.Fatal(err)
	}
	if got, created, err := create(in("6f1c2a4e-8b7d-4c3a-9e5f-0a1b2c3d4e61", &day)); !errors.Is(err, access.ErrConflict) || created || got.Secret {
		t.Fatalf("secret replay of a plain expense: %+v created=%v err=%v", got, created, err)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM secret_expenses WHERE transaction_id = $1", plain.ID); n != 0 {
		t.Fatal("the plain expense was sealed by a replay")
	}
	// Secret first, then a plain replay or another date: 409; the same: 200.
	secret, _, err := create(in("6f1c2a4e-8b7d-4c3a-9e5f-0a1b2c3d4e62", &day))
	if err != nil || !secret.Secret {
		t.Fatal(secret, err)
	}
	if _, _, err := create(in("6f1c2a4e-8b7d-4c3a-9e5f-0a1b2c3d4e62", nil)); !errors.Is(err, access.ErrConflict) {
		t.Fatalf("plain replay of a secret: %v", err)
	}
	if _, _, err := create(in("6f1c2a4e-8b7d-4c3a-9e5f-0a1b2c3d4e62", &other)); !errors.Is(err, access.ErrConflict) {
		t.Fatalf("replay with another date: %v", err)
	}
	again, created, err := create(in("6f1c2a4e-8b7d-4c3a-9e5f-0a1b2c3d4e62", &day))
	if err != nil || created || again.ID != secret.ID || *again.SecretUntil != day.Format(time.DateOnly) {
		t.Fatalf("identical replay: %+v created=%v err=%v", again, created, err)
	}
}

// Only the author changes a sealed expense; the database refuses it too.
func TestSecretExpenseOnlyAuthorChanges(t *testing.T) {
	s := newSecretFx(t)
	ctx := context.Background()
	note := "x"
	if _, err := s.svc.UpdateTransaction(ctx, s.adultUser, s.hh, s.gift.ID, ledger.TransactionPatch{Note: &note}); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("adult edit: %v", err)
	}
	if _, err := s.svc.UpdateTransaction(ctx, s.adultUser, s.hh, s.gift.ID, ledger.TransactionPatch{SecretUntil: null[time.Time]()}); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("adult opening it: %v", err)
	}
	if err := s.svc.DeleteTransaction(ctx, s.adultUser, s.hh, s.gift.ID); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("adult delete: %v", err)
	}
	// Second line: the database guard, should the Go check be bypassed.
	for _, sql := range []string{
		"UPDATE transactions SET amount_minor = amount_minor WHERE id = $1",
		"DELETE FROM transactions WHERE id = $1",
	} {
		err := s.st.WithUser(ctx, s.adultUser, func(tx *store.Tx) error {
			_, err := tx.Raw.Exec(ctx, sql, s.gift.ID)
			return err
		})
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Fatalf("%s as the adult: %v", sql, err)
		}
	}
	// Sealing someone else's expense is the author's right only.
	plain := s.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 100, AccountID: s.cash, CategoryID: s.cats["food"]})
	if _, err := s.svc.UpdateTransaction(ctx, s.adultUser, s.hh, plain.ID, ledger.TransactionPatch{SecretUntil: optional(localDay(3))}); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("adult sealing the owner's expense: %v", err)
	}
	s.expectSealed("after refused changes", s.get(s.adultUser, true))
}

// The author edits the hidden fields, moves the date, opens it early, and
// seals an existing expense; a retried clientId is not a conflict.
func TestSecretExpenseAuthorEdits(t *testing.T) {
	s := newSecretFx(t)
	ctx := ledger.ShowOwnSecrets(context.Background())
	newNote := "Soat"
	tr, err := s.svc.UpdateTransaction(ctx, s.user, s.hh, s.gift.ID, ledger.TransactionPatch{
		CategoryID: i64(s.cats["clothes"]), Note: &newNote, AmountMinor: i64(3_000_000),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !tr.Secret || *tr.CategoryID != s.cats["clothes"] || tr.Note != "Soat" || tr.AmountMinor != 3_000_000 {
		t.Fatalf("author edit: %+v", tr)
	}
	other := s.get(s.adultUser, true)
	if !other.Secret || *other.CategoryID != s.secretCat || other.Note != "" || other.AmountMinor != 3_000_000 {
		t.Fatalf("adult after the author's edit: %+v", other)
	}
	if got := s.balances()[s.cash]; got != 10_000_000-3_000_000 {
		t.Fatalf("balance %d after the amount edit", got)
	}
	// The edit of the hidden fields is audited (in the write-only column).
	if note, cat := s.hidden("transaction.update", s.gift.ID, "before"); note != giftNote || cat != s.cats["gifts"] {
		t.Fatalf("audit before: %q %d", note, cat)
	}
	if note, cat := s.hidden("transaction.update", s.gift.ID, "after"); note != "Soat" || cat != s.cats["clothes"] {
		t.Fatalf("audit after: %q %d", note, cat)
	}
	// Links that could tell what it was are refused while sealed.
	if _, err := s.svc.UpdateTransaction(ctx, s.user, s.hh, s.gift.ID, ledger.TransactionPatch{UtilityServiceID: optional(int64(1))}); !isValidation(err, "utilityServiceId") {
		t.Fatalf("utility link on a sealed expense: %v", err)
	}
	if _, err := s.svc.UpdateTransaction(ctx, s.user, s.hh, s.gift.ID, ledger.TransactionPatch{InternalDebt: optional(ledger.InternalLend)}); !isValidation(err, "internalDebt") {
		t.Fatalf("internal debt on a sealed expense: %v", err)
	}
	// The real category cannot be the bucket itself.
	if _, err := s.svc.UpdateTransaction(ctx, s.user, s.hh, s.gift.ID, ledger.TransactionPatch{CategoryID: i64(s.secretCat)}); !errors.Is(err, access.ErrArchived) {
		t.Fatalf("bucket as the real category: %v", err)
	}
	// Move the date, then out of range.
	later := localDay(20)
	if tr, err = s.svc.UpdateTransaction(ctx, s.user, s.hh, s.gift.ID, ledger.TransactionPatch{SecretUntil: optional(later)}); err != nil || *tr.SecretUntil != later.Format(time.DateOnly) {
		t.Fatalf("move the date: %+v %v", tr, err)
	}
	if _, err := s.svc.UpdateTransaction(ctx, s.user, s.hh, s.gift.ID, ledger.TransactionPatch{SecretUntil: optional(localDay(0))}); !isValidation(err, "secretUntil") {
		t.Fatalf("today as the date: %v", err)
	}
	// Open it now.
	if tr, err = s.svc.UpdateTransaction(ctx, s.user, s.hh, s.gift.ID, ledger.TransactionPatch{SecretUntil: null[time.Time]()}); err != nil || tr.Secret {
		t.Fatalf("open now: %+v %v", tr, err)
	}
	other = s.get(s.adultUser, true)
	if other.Secret || *other.CategoryID != s.cats["clothes"] || other.Note != "Soat" {
		t.Fatalf("adult after opening: %+v", other)
	}
	if n := scalar(t, s.st, "SELECT count(*) FROM secret_expenses WHERE transaction_id = $1", s.gift.ID); n != 0 {
		t.Fatalf("details row left after opening: %d", n)
	}
	// Once everybody has seen it, it cannot be sealed again: only on creation.
	if _, err := s.svc.UpdateTransaction(ctx, s.user, s.hh, s.gift.ID, ledger.TransactionPatch{SecretUntil: optional(localDay(5))}); !isValidation(err, "secretUntil") {
		t.Fatalf("seal an open expense: %v", err)
	}
	plain := s.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 100, AccountID: s.cash, CategoryID: s.cats["food"]})
	if _, err := s.svc.UpdateTransaction(ctx, s.user, s.hh, plain.ID, ledger.TransactionPatch{SecretUntil: optional(localDay(5))}); !isValidation(err, "secretUntil") {
		t.Fatalf("seal a plain expense later: %v", err)
	}
	// A transfer cannot be secret.
	acc := s.account("Karta", "card", "UZS", 1000)
	trf := s.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 10, AccountID: acc.ID, ToAccountID: s.cash})
	if _, err := s.svc.UpdateTransaction(ctx, s.user, s.hh, trf.ID, ledger.TransactionPatch{SecretUntil: optional(localDay(5))}); !isValidation(err, "secretUntil") {
		t.Fatalf("secret transfer: %v", err)
	}

	// A repeated clientId of a secret expense returns it (compared by the real category).
	key := "6f1c2a4e-8b7d-4c3a-9e5f-0a1b2c3d4e51"
	until := localDay(7)
	in := ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 500, AccountID: s.cash, CategoryID: s.cats["gifts"], ClientID: key, Note: "Kitob", SecretUntil: &until}
	first, created, err := s.svc.CreateTransaction(ctx, s.user, s.hh, in)
	if err != nil || !created {
		t.Fatal(created, err)
	}
	again, created, err := s.svc.CreateTransaction(ctx, s.user, s.hh, in)
	if err != nil || created || again.ID != first.ID || *again.CategoryID != s.cats["gifts"] {
		t.Fatalf("retry: %+v created=%v err=%v", again, created, err)
	}
	// The author deletes a sealed expense; its details go with it, and the
	// audit row keeps the full copy (the real category in the hidden column).
	if err := s.svc.DeleteTransaction(ctx, s.user, s.hh, first.ID); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, s.st, "SELECT count(*) FROM secret_expenses WHERE transaction_id = $1", first.ID); n != 0 {
		t.Fatalf("details row left after delete: %d", n)
	}
	if note, cat := s.hidden("transaction.delete", first.ID, "before"); cat != s.cats["gifts"] || note != "Kitob" {
		t.Fatalf("delete audit: %q %d", note, cat)
	}
	s.checkInvariants("author edits")
}

// What a secret expense may not be.
func TestSecretExpenseValidation(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	f.fund(f.cash, 1_000_000)
	base := ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 100, AccountID: f.cash, CategoryID: f.cats["gifts"]}
	with := func(mod func(*ledger.NewTransaction)) error {
		in := base
		mod(&in)
		_, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, in)
		return err
	}
	day := func(d int) *time.Time { v := localDay(d); return &v }
	cases := map[string]struct {
		mod   func(*ledger.NewTransaction)
		field string
	}{
		"income": {func(in *ledger.NewTransaction) {
			in.Type, in.CategoryID, in.SecretUntil = ledger.TypeIncome, f.cats["salary"], day(3)
		}, "secretUntil"},
		"today":     {func(in *ledger.NewTransaction) { in.SecretUntil = day(0) }, "secretUntil"},
		"past":      {func(in *ledger.NewTransaction) { in.SecretUntil = day(-1) }, "secretUntil"},
		"too far":   {func(in *ledger.NewTransaction) { in.SecretUntil = day(ledger.MaxSecretDays + 1) }, "secretUntil"},
		"receipt":   {func(in *ledger.NewTransaction) { in.SecretUntil, in.ReceiptRef = day(3), "UZ1:1:20261115143205:1" }, "secretUntil"},
		"internal":  {func(in *ledger.NewTransaction) { in.SecretUntil, in.InternalDebt = day(3), ledger.InternalLend }, "secretUntil"},
		"utility":   {func(in *ledger.NewTransaction) { in.SecretUntil, in.UtilityServiceID = day(3), 1 }, "secretUntil"},
		"recurring": {func(in *ledger.NewTransaction) { in.SecretUntil, in.RecurringRuleID = day(3), 1 }, "secretUntil"},
	}
	for name, c := range cases {
		if err := with(c.mod); !isValidation(err, c.field) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := with(func(in *ledger.NewTransaction) { in.SecretUntil = day(ledger.MaxSecretDays) }); err != nil {
		t.Fatalf("the farthest date: %v", err)
	}
	secret := scalar(t, f.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'secret'", f.hh)
	// The bucket is archived: no plain expense, no new child category, no change.
	if err := with(func(in *ledger.NewTransaction) { in.CategoryID = secret }); !errors.Is(err, access.ErrArchived) {
		t.Fatalf("plain expense in the bucket: %v", err)
	}
	if _, err := f.svc.CreateCategory(ctx, f.user, f.hh, ledger.CategoryCreate{Kind: "expense", Name: "Ichki", ParentID: &secret}); !errors.Is(err, access.ErrArchived) {
		t.Fatalf("child of the bucket: %v", err)
	}
	no := false
	if _, err := f.svc.UpdateCategory(ctx, f.user, f.hh, secret, ledger.CategoryPatch{Archived: &no}); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("un-archiving the bucket: %v", err)
	}
	cats, err := f.svc.ListCategories(ctx, f.user, f.hh, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range cats {
		if c.ID == secret {
			t.Fatal("the bucket is offered among active categories")
		}
	}
	// The database refuses changing it too.
	err = f.st.WithUser(ctx, f.user, func(tx *store.Tx) error {
		_, err := tx.Raw.Exec(ctx, "UPDATE categories SET archived_at = NULL WHERE id = $1", secret)
		return err
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("un-archiving the bucket in SQL: %v", err)
	}
	// A learned phrase is not taught by a secret expense.
	if err := with(func(in *ledger.NewTransaction) { in.SecretUntil, in.RememberPhrase = day(3), "Velomarket" }); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM entry_aliases WHERE household_id = $1", f.hh); n != 0 {
		t.Fatalf("a secret expense taught %d phrases", n)
	}
}

// A child does not record secret expenses; a parent's secret expense from the
// child's wallet is sealed for the child.
func TestSecretExpenseChild(t *testing.T) {
	f, kidUser, kid, wallet := childFx(t)
	ctx := ledger.ShowOwnSecrets(context.Background())
	f.fund(wallet, 50_000)
	until := localDay(3)
	if _, _, err := f.svc.CreateTransaction(ctx, kidUser, f.hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 100, AccountID: wallet, CategoryID: f.cats["gifts"], SecretUntil: &until,
	}); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("child secret: %v", err)
	}
	tr, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 100, AccountID: wallet, CategoryID: f.cats["gifts"], Note: "Sovgʻa", SecretUntil: &until, MemberID: &kid,
	})
	if err != nil {
		t.Fatal(err)
	}
	seen, err := f.svc.GetTransaction(ctx, kidUser, f.hh, tr.ID)
	if err != nil {
		t.Fatal(err)
	}
	secret := scalar(t, f.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'secret'", f.hh)
	if !seen.Secret || *seen.CategoryID != secret || seen.Note != "" || seen.SecretUntil != nil {
		t.Fatalf("child sees: %+v", seen)
	}
	note := "x"
	if _, err := f.svc.UpdateTransaction(ctx, kidUser, f.hh, tr.ID, ledger.TransactionPatch{Note: &note}); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("child edit: %v", err)
	}
}

// Reveal: nothing before the household-local date; on it the real category
// and note are back for everyone, totals move from the bucket, and the audit
// log records it. A secret of another household is untouched.
func TestSecretExpenseReveal(t *testing.T) {
	s := newSecretFx(t)
	other := newSecretFx(t)
	ctx := context.Background()
	// The other household's secret opens later.
	later := localDay(30)
	if _, err := other.svc.UpdateTransaction(ctx, other.user, other.hh, other.gift.ID, ledger.TransactionPatch{SecretUntil: optional(later)}); err != nil {
		t.Fatal(err)
	}
	// The evening before, in Tashkent: still sealed.
	eve := openAt(s.until).Add(-2 * time.Minute)
	if _, err := ledger.RevealSecrets(ctx, s.st, eve); err != nil {
		t.Fatalf("reveal the evening before: %v", err)
	}
	s.expectSealed("evening before", s.get(s.adultUser, true))
	// Just after local midnight of the date (still the previous day in UTC).
	if n, err := ledger.RevealSecrets(ctx, s.st, openAt(s.until)); err != nil || n < 1 {
		t.Fatalf("reveal: %d %v", n, err)
	}
	s.expectReal("adult after the reveal", s.get(s.adultUser, true), false)
	s.expectReal("adult after the reveal, outside the app views", s.get(s.adultUser, false), false)
	s.expectReal("author after the reveal", s.get(s.user, true), false)
	sum := s.summaryOf(s.adultUser)
	if categoryTotal(sum, s.cats["gifts"]) != 2_500_000 || categoryTotal(sum, s.secretCat) != 0 {
		t.Fatalf("summary after the reveal: %+v", sum.ByCategory)
	}
	if _, ok := findTx(s.list(s.adultUser, ledger.Filter{Q: "Velosiped"}), s.gift.ID); !ok {
		t.Fatal("note search misses the revealed expense")
	}
	if n := scalar(t, s.st, "SELECT count(*) FROM audit_log WHERE household_id = $1 AND action = 'transaction.reveal' AND entity_id = $2 AND actor_member_id IS NULL", s.hh, s.gift.ID); n != 1 {
		t.Fatalf("reveal audit rows: %d", n)
	}
	// Anyone may change it now.
	note := "Ochildi"
	if _, err := s.svc.UpdateTransaction(ctx, s.adultUser, s.hh, s.gift.ID, ledger.TransactionPatch{Note: &note}); err != nil {
		t.Fatalf("adult edit after the reveal: %v", err)
	}
	other.expectSealed("other household", other.get(other.adultUser, true))
	s.checkInvariants("revealed")
}

// The reveal batch takes only secrets already due in their household's zone
// (one not due yet never takes a slot), and one failing secret does not stop
// the others.
func TestSecretExpenseRevealBatchAndFailures(t *testing.T) {
	ctx := context.Background()
	west := newSecretFx(t) // recorded first: it would come first in the batch
	east := newSecretFx(t)
	at := openAt(east.until) // 00:01 in Tashkent; still the day before in Los Angeles
	if _, err := west.st.Pool.Exec(ctx, "UPDATE households SET timezone = 'America/Los_Angeles' WHERE id = $1", west.hh); err != nil {
		t.Fatal(err)
	}
	// Two more of the east household, due at the same moment.
	failing := east.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 10, AccountID: east.cash, CategoryID: east.cats["gifts"], Note: "a", SecretUntil: &east.until})
	passing := east.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 20, AccountID: east.cash, CategoryID: east.cats["gifts"], Note: "b", SecretUntil: &east.until})

	ledger.SetRevealBatch(1)
	defer ledger.SetRevealBatch(0)
	ledger.SetRevealHook(func(id int64) error {
		if id == failing.ID {
			return errors.New("boom")
		}
		return nil
	})
	defer ledger.SetRevealHook(nil)
	sealed := func(id int64) bool {
		return scalar(t, east.st, "SELECT count(*) FROM secret_expenses WHERE transaction_id = $1", id) == 1
	}
	// One slot per run: the west household's secret (not due there) never takes it.
	for range 5 {
		if _, err := ledger.RevealSecrets(ctx, east.st, at); err != nil && !strings.Contains(err.Error(), "boom") {
			t.Fatal(err)
		}
		if !sealed(east.gift.ID) {
			break
		}
	}
	if sealed(east.gift.ID) || !sealed(west.gift.ID) {
		t.Fatalf("batch of one: east sealed=%v, west sealed=%v", sealed(east.gift.ID), sealed(west.gift.ID))
	}
	// A failure is reported with its transaction, and the rest go on.
	ledger.SetRevealBatch(0)
	n, err := ledger.RevealSecrets(ctx, east.st, at)
	if err == nil || !strings.Contains(err.Error(), "reveal transaction "+strconv.FormatInt(failing.ID, 10)) {
		t.Fatalf("failure not reported: %d %v", n, err)
	}
	if !sealed(failing.ID) || sealed(passing.ID) {
		t.Fatalf("after a failure: failing sealed=%v, passing sealed=%v", sealed(failing.ID), sealed(passing.ID))
	}
	ledger.SetRevealHook(nil)
	if _, err := ledger.RevealSecrets(ctx, east.st, at); err != nil || sealed(failing.ID) {
		t.Fatalf("retry: %v, sealed=%v", err, sealed(failing.ID))
	}
	// Los Angeles reaches the date later.
	if _, err := ledger.RevealSecrets(ctx, east.st, at.Add(14*time.Hour)); err != nil || sealed(west.gift.ID) {
		t.Fatalf("west after its midnight: %v, sealed=%v", err, sealed(west.gift.ID))
	}
}

// Isolation of the new database functions: another household's secret
// category cannot be created, and a foreign transaction never reads as locked.
func TestSecretExpenseIsolation(t *testing.T) {
	s := newSecretFx(t)
	b := newFixture(t, "UZS")
	ctx := context.Background()
	err := b.st.WithUser(ctx, b.user, func(tx *store.Tx) error {
		_, err := tx.Raw.Exec(ctx, "SELECT app_secret_category($1)", s.hh)
		return err
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("secret category of another household: %v", err)
	}
	var locked bool
	err = b.st.WithUser(ctx, b.user, func(tx *store.Tx) error {
		return tx.Raw.QueryRow(ctx, "SELECT app_secret_locked($1)", s.gift.ID).Scan(&locked)
	})
	if err != nil || locked {
		t.Fatalf("foreign secret reads as locked=%v (%v)", locked, err)
	}
	if _, err := b.svc.GetTransaction(ledger.ShowOwnSecrets(ctx), b.user, s.hh, s.gift.ID); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("foreign secret expense: %v", err)
	}
	var n int64
	err = b.st.WithUser(ctx, b.user, func(tx *store.Tx) error {
		return tx.Raw.QueryRow(ctx, "SELECT count(*) FROM secret_expenses").Scan(&n)
	})
	if err != nil || n != 0 {
		t.Fatalf("foreign secret_expenses rows: %d %v", n, err)
	}
}

// The "Sirli xarajat" category is opened in its first author's language.
func TestSecretCategoryInAuthorsLanguage(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	if _, err := f.st.Pool.Exec(ctx, "UPDATE users SET locale = 'ru' WHERE id = $1", f.user); err != nil {
		t.Fatal(err)
	}
	f.fund(f.cash, 1_000_000)
	until := localDay(10)
	if _, _, err := f.svc.CreateTransaction(ledger.ShowOwnSecrets(ctx), f.user, f.hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 100_000, AccountID: f.cash, CategoryID: f.cats["gifts"], SecretUntil: &until,
	}); err != nil {
		t.Fatal(err)
	}
	var name string
	if err := f.st.Pool.QueryRow(ctx, "SELECT name FROM categories WHERE household_id = $1 AND system_key = 'secret'", f.hh).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "Секретный расход" {
		t.Fatalf("secret category %q", name)
	}
}
