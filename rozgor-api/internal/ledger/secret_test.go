package ledger_test

import (
	"context"
	"errors"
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
	// The audit log never holds the hidden note.
	if n := scalar(t, s.st, "SELECT count(*) FROM audit_log WHERE household_id = $1 AND (before::text LIKE '%Velosiped%' OR after::text LIKE '%Velosiped%')", s.hh); n != 0 {
		t.Fatalf("audit log carries the hidden note (%d rows)", n)
	}
	s.checkInvariants("sealed")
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
	// Seal it again with a patch; edit as the adult is refused again.
	if tr, err = s.svc.UpdateTransaction(ctx, s.user, s.hh, s.gift.ID, ledger.TransactionPatch{SecretUntil: optional(localDay(5))}); err != nil || !tr.Secret || *tr.CategoryID != s.cats["clothes"] {
		t.Fatalf("seal again: %+v %v", tr, err)
	}
	s.expectSealedID(s.get(s.adultUser, true))
	// A transfer cannot be secret.
	acc := s.account("Karta", "card", "UZS", 1000)
	trf := s.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 10, AccountID: acc.ID, ToAccountID: s.cash})
	if _, err := s.svc.UpdateTransaction(ctx, s.user, s.hh, trf.ID, ledger.TransactionPatch{SecretUntil: optional(localDay(5))}); !isValidation(err, "secretUntil") {
		t.Fatalf("secret transfer: %v", err)
	}

	// A repeated clientId of a secret expense returns it (compared by the real category).
	key := "6f1c2a4e-8b7d-4c3a-9e5f-0a1b2c3d4e51"
	until := localDay(7)
	in := ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 500, AccountID: s.cash, CategoryID: s.cats["gifts"], ClientID: key, SecretUntil: &until}
	first, created, err := s.svc.CreateTransaction(ctx, s.user, s.hh, in)
	if err != nil || !created {
		t.Fatal(created, err)
	}
	again, created, err := s.svc.CreateTransaction(ctx, s.user, s.hh, in)
	if err != nil || created || again.ID != first.ID || *again.CategoryID != s.cats["gifts"] {
		t.Fatalf("retry: %+v created=%v err=%v", again, created, err)
	}
	// The author deletes a sealed expense; its details go with it.
	if err := s.svc.DeleteTransaction(ctx, s.user, s.hh, first.ID); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, s.st, "SELECT count(*) FROM secret_expenses WHERE transaction_id = $1", first.ID); n != 0 {
		t.Fatalf("details row left after delete: %d", n)
	}
	s.checkInvariants("author edits")
}

func (s *secretFx) expectSealedID(tr ledger.Transaction) {
	s.t.Helper()
	if !tr.Secret || *tr.CategoryID != s.secretCat || tr.Note != "" || tr.SecretUntil != nil {
		s.t.Fatalf("not sealed: %+v", tr)
	}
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
