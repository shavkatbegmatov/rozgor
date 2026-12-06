package ledger_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

func TestEveryTransactionType(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	card := f.account("Humo", "card", "", 1_000_000)
	usd := f.account("Dollar", "cash", "USD", -2_500) // negative opening is allowed
	f.expectBalances("openings", map[int64]int64{f.cash: 0, card.ID: 1_000_000, usd.ID: -2_500})
	if card.BalanceMinor != 1_000_000 || card.Currency != "UZS" || usd.Currency != "USD" {
		t.Fatalf("created accounts: %+v %+v", card, usd)
	}

	exp := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 150_000, AccountID: f.cash, CategoryID: f.cats["food"], Note: "non"})
	if exp.Currency != "UZS" || exp.MemberID != f.member || exp.CreatedBy != f.member || exp.Source != "app" || exp.CategoryID == nil {
		t.Fatalf("expense header: %+v", exp)
	}
	f.expectBalances("expense", map[int64]int64{f.cash: -150_000})

	f.create(ledger.NewTransaction{Type: ledger.TypeIncome, AmountMinor: 5_000_000, AccountID: card.ID, CategoryID: f.cats["salary"]})
	f.expectBalances("income", map[int64]int64{card.ID: 6_000_000})

	tr := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 400_000, AccountID: card.ID, ToAccountID: f.cash})
	if tr.ToAmountMinor == nil || *tr.ToAmountMinor != 400_000 || *tr.ToCurrency != "UZS" {
		t.Fatalf("same-currency transfer header: %+v", tr)
	}
	f.expectBalances("transfer", map[int64]int64{card.ID: 5_600_000, f.cash: 250_000})

	// Cross-currency: 1 270 000 soʻm → 100 dollars (10 000 cents).
	_, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 127_000_000, AccountID: card.ID, ToAccountID: usd.ID})
	if !errors.Is(err, access.ErrCurrencyMismatch) {
		t.Fatalf("fx transfer without toAmount: %v", err)
	}
	fx := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 1_270_000, AccountID: card.ID, ToAccountID: usd.ID, ToAmountMinor: i64(10_000)})
	if *fx.ToCurrency != "USD" || fx.Currency != "UZS" || *fx.ToAmountMinor != 10_000 {
		t.Fatalf("fx header: %+v", fx)
	}
	f.expectBalances("fx transfer", map[int64]int64{card.ID: 4_330_000, usd.ID: 7_500})
	if n := scalar(t, f.st, "SELECT count(*) FROM postings WHERE transaction_id = $1 AND leg = 'trading'", fx.ID); n != 2 {
		t.Fatalf("trading legs: %d", n)
	}

	// Adjustment: the wallet really holds 300 000.
	acc, adj, err := f.svc.AdjustAccount(ctx, f.user, f.hh, f.cash, 300_000, "sanab chiqdim")
	if err != nil || adj == nil || adj.Type != ledger.TypeAdjustment || adj.AmountMinor != 50_000 || acc.BalanceMinor != 300_000 {
		t.Fatalf("adjust: %+v %+v %v", acc, adj, err)
	}
	acc, adj, err = f.svc.AdjustAccount(ctx, f.user, f.hh, f.cash, 300_000, "")
	if err != nil || adj != nil || acc.BalanceMinor != 300_000 {
		t.Fatalf("adjust without difference must not write: %+v %+v %v", acc, adj, err)
	}
	acc, adj, err = f.svc.AdjustAccount(ctx, f.user, f.hh, usd.ID, 0, "")
	if err != nil || adj == nil || adj.AmountMinor != -7_500 || acc.BalanceMinor != 0 {
		t.Fatalf("adjust down: %+v %+v %v", acc, adj, err)
	}
	f.expectBalances("adjustments", map[int64]int64{f.cash: 300_000, usd.ID: 0, card.ID: 4_330_000})

	// From the bot after a bank's balance list: only while the balance is
	// still what the user saw, recorded as the bot's.
	stale := int64(4_000_000)
	_, adj, err = f.svc.AdjustAccountWith(ctx, f.user, f.hh, card.ID, 4_400_000, "bank", ledger.AdjustOptions{Source: ledger.SourceBot, Expected: &stale})
	var ce *access.ConflictError
	if !errors.As(err, &ce) || ce.Reason != ledger.ReasonBalanceChanged || adj != nil {
		t.Fatalf("adjust from a stale balance: %+v %v", adj, err)
	}
	seen := int64(4_330_000)
	acc, adj, err = f.svc.AdjustAccountWith(ctx, f.user, f.hh, card.ID, 4_400_000, "bank", ledger.AdjustOptions{Source: ledger.SourceBot, Expected: &seen})
	if err != nil || adj == nil || adj.AmountMinor != 70_000 || adj.Source != ledger.SourceBot || acc.BalanceMinor != 4_400_000 {
		t.Fatalf("adjust from the bot: %+v %+v %v", acc, adj, err)
	}
	f.expectBalances("bot adjustment", map[int64]int64{f.cash: 300_000, usd.ID: 0, card.ID: 4_400_000})

	n := scalar(t, f.st, "SELECT count(*) FROM transactions WHERE household_id = $1 AND type IN ('opening', 'adjustment')", f.hh)
	if n != 5 { // two openings, three adjustments
		t.Fatalf("opening/adjustment rows: %d", n)
	}
}

func TestUpdateEveryField(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	card := f.account("Karta", "card", "", 0)
	usd := f.account("USD", "cash", "USD", 0)
	eur := f.account("EUR", "cash", "EUR", 0)
	kid := f.addMember(0, "child")

	e := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1000, AccountID: f.cash, CategoryID: f.cats["food"], OccurredAt: at("2026-01-10T08:00:00Z")})
	e = f.update(e.ID, ledger.TransactionPatch{AmountMinor: i64(2500)})
	f.expectBalances("amount", map[int64]int64{f.cash: -2500})
	e = f.update(e.ID, ledger.TransactionPatch{AccountID: i64(card.ID)})
	f.expectBalances("moved to another account", map[int64]int64{f.cash: 0, card.ID: -2500})
	// Another currency: the number 2500 (soʻm tiyin) must not become 25 dollars.
	if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, e.ID, ledger.TransactionPatch{AccountID: i64(usd.ID)}); !errors.Is(err, access.ErrCurrencyMismatch) {
		t.Fatalf("moving to a USD account without amountMinor: %v", err)
	}
	f.expectBalances("rejected move across currency", map[int64]int64{card.ID: -2500, usd.ID: 0})
	e = f.update(e.ID, ledger.TransactionPatch{AccountID: i64(usd.ID), AmountMinor: i64(2)})
	if e.Currency != "USD" || e.AmountMinor != 2 {
		t.Fatalf("moving to a USD account must change the currency: %+v", e)
	}
	f.expectBalances("moved across currency", map[int64]int64{card.ID: 0, usd.ID: -2})
	e = f.update(e.ID, ledger.TransactionPatch{CategoryID: i64(f.cats["cafe"]), MemberID: i64(kid), Note: ptr("choyxona"), OccurredAt: at("2026-01-11T09:00:00Z")})
	if *e.CategoryID != f.cats["cafe"] || e.MemberID != kid || e.Note != "choyxona" || !e.OccurredAt.Equal(*at("2026-01-11T09:00:00Z")) {
		t.Fatalf("fields: %+v", e)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM postings WHERE transaction_id = $1 AND leg = 'category' AND category_id = $2", e.ID, f.cats["cafe"]); n != 1 {
		t.Fatal("category posting not replaced")
	}
	if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, e.ID, ledger.TransactionPatch{CategoryID: i64(f.cats["salary"])}); !isValidation(err, "categoryId") {
		t.Fatalf("income category on expense: %v", err)
	}
	if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, e.ID, ledger.TransactionPatch{ToAccountID: i64(card.ID)}); !isValidation(err, "toAccountId") {
		t.Fatalf("toAccountId on expense: %v", err)
	}

	// Transfer: change destination, amounts, currency pair.
	tr := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 700, AccountID: f.cash, ToAccountID: card.ID})
	f.expectBalances("transfer", map[int64]int64{f.cash: -700, card.ID: 700})
	tr = f.update(tr.ID, ledger.TransactionPatch{AmountMinor: i64(900)})
	if *tr.ToAmountMinor != 900 {
		t.Fatalf("same-currency transfer keeps toAmount = amount: %+v", tr)
	}
	f.expectBalances("transfer amount", map[int64]int64{f.cash: -900, card.ID: 900})
	if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, tr.ID, ledger.TransactionPatch{ToAccountID: i64(usd.ID)}); !errors.Is(err, access.ErrCurrencyMismatch) {
		t.Fatalf("destination to USD without toAmount: %v", err)
	}
	tr = f.update(tr.ID, ledger.TransactionPatch{ToAccountID: i64(usd.ID), ToAmountMinor: i64(7)})
	f.expectBalances("destination changed to USD", map[int64]int64{f.cash: -900, card.ID: 0, usd.ID: -2 + 7})
	tr = f.update(tr.ID, ledger.TransactionPatch{AmountMinor: i64(1300)}) // pair unchanged: toAmount stays
	if *tr.ToAmountMinor != 7 {
		t.Fatalf("toAmount must stay when only the source amount changes: %+v", tr)
	}
	if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, tr.ID, ledger.TransactionPatch{ToAccountID: i64(eur.ID)}); !errors.Is(err, access.ErrCurrencyMismatch) {
		t.Fatalf("new currency pair without toAmount: %v", err)
	}
	if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, tr.ID, ledger.TransactionPatch{ToAccountID: i64(f.cash)}); !isValidation(err, "toAccountId") {
		t.Fatalf("destination = source: %v", err)
	}
	// The source moves to EUR: its amount must come along; the destination
	// (USD, unchanged) keeps its 7 cents.
	if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, tr.ID, ledger.TransactionPatch{AccountID: i64(eur.ID)}); !errors.Is(err, access.ErrCurrencyMismatch) {
		t.Fatalf("source to EUR without amountMinor: %v", err)
	}
	tr = f.update(tr.ID, ledger.TransactionPatch{AccountID: i64(eur.ID), AmountMinor: i64(1200)})
	if tr.Currency != "EUR" || tr.AmountMinor != 1200 || *tr.ToAmountMinor != 7 || *tr.ToCurrency != "USD" {
		t.Fatalf("source moved, destination kept: %+v", tr)
	}
	f.expectBalances("source moved to EUR", map[int64]int64{f.cash: 0, eur.ID: -1200, usd.ID: -2 + 7})
	tr = f.update(tr.ID, ledger.TransactionPatch{AccountID: i64(f.cash), AmountMinor: i64(1300)})
	tr = f.update(tr.ID, ledger.TransactionPatch{AccountID: i64(eur.ID), AmountMinor: i64(1300), ToAccountID: i64(card.ID), ToAmountMinor: i64(50_000)})
	f.expectBalances("both ends moved", map[int64]int64{f.cash: 0, eur.ID: -1300, card.ID: 50_000, usd.ID: -2})
	if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, tr.ID, ledger.TransactionPatch{AccountID: i64(f.cash)}); !errors.Is(err, access.ErrCurrencyMismatch) {
		t.Fatalf("source back to UZS without amountMinor: %v", err)
	}
	tr = f.update(tr.ID, ledger.TransactionPatch{AccountID: i64(f.cash), AmountMinor: i64(1300)}) // UZS → UZS again: toAmount = amount
	if *tr.ToAmountMinor != 1300 || tr.Currency != "UZS" {
		t.Fatalf("back to same currency: %+v", tr)
	}
	f.expectBalances("back to same currency", map[int64]int64{f.cash: -1300, eur.ID: 0, card.ID: 1300})
	if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, tr.ID, ledger.TransactionPatch{CategoryID: i64(f.cats["food"])}); !isValidation(err, "categoryId") {
		t.Fatalf("category on transfer: %v", err)
	}

	// Opening: only amount (signed), occurredAt and note.
	withOpening := f.account("Omonat", "deposit", "", 10_000)
	opID := scalar(t, f.st, "SELECT id FROM transactions WHERE account_id = $1 AND type = 'opening'", withOpening.ID)
	f.update(opID, ledger.TransactionPatch{AmountMinor: i64(-4_000), Note: ptr("qarz")})
	f.expectBalances("opening edited", map[int64]int64{withOpening.ID: -4_000})
	if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, opID, ledger.TransactionPatch{AccountID: i64(f.cash)}); !isValidation(err, "accountId") {
		t.Fatalf("opening account change: %v", err)
	}
	if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, opID, ledger.TransactionPatch{AmountMinor: i64(0)}); !isValidation(err, "amountMinor") {
		t.Fatalf("zero opening: %v", err)
	}
	if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, e.ID, ledger.TransactionPatch{AmountMinor: i64(-5)}); !isValidation(err, "amountMinor") {
		t.Fatalf("negative expense: %v", err)
	}

	// Audit has before and after for every update.
	var before, after []byte
	if err := f.st.Pool.QueryRow(ctx, "SELECT before, after FROM audit_log WHERE action = 'transaction.update' AND entity_id = $1 ORDER BY id LIMIT 1", e.ID).Scan(&before, &after); err != nil {
		t.Fatal(err)
	}
	var b, a struct {
		Transaction ledger.Transaction `json:"transaction"`
		Postings    []ledger.Posting   `json:"postings"`
	}
	if json.Unmarshal(before, &b) != nil || json.Unmarshal(after, &a) != nil || b.Transaction.AmountMinor != 1000 || a.Transaction.AmountMinor != 2500 || len(a.Postings) != 2 {
		t.Fatalf("audit update: %s → %s", before, after)
	}
}

func ptr[T any](v T) *T { return &v }

func TestDeleteWritesSnapshot(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	usd := f.account("USD", "cash", "USD", 0)
	tr := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 1_270_000, AccountID: f.cash, ToAccountID: usd.ID, ToAmountMinor: i64(10_000)})
	f.expectBalances("before delete", map[int64]int64{f.cash: -1_270_000, usd.ID: 10_000})
	if err := f.svc.DeleteTransaction(ctx, f.user, f.hh, tr.ID); err != nil {
		t.Fatal(err)
	}
	f.expectBalances("after delete", map[int64]int64{f.cash: 0, usd.ID: 0})
	if err := f.svc.DeleteTransaction(ctx, f.user, f.hh, tr.ID); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
	if _, err := f.svc.GetTransaction(ctx, f.user, f.hh, tr.ID); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("get deleted: %v", err)
	}
	var before []byte
	var after *string
	if err := f.st.Pool.QueryRow(ctx, "SELECT before, after::text FROM audit_log WHERE action = 'transaction.delete' AND entity_id = $1", tr.ID).Scan(&before, &after); err != nil {
		t.Fatal(err)
	}
	var snap struct {
		Transaction ledger.Transaction `json:"transaction"`
		Postings    []ledger.Posting   `json:"postings"`
	}
	if err := json.Unmarshal(before, &snap); err != nil || after != nil || snap.Transaction.ID != tr.ID || len(snap.Postings) != 4 || *snap.Transaction.ToAmountMinor != 10_000 {
		t.Fatalf("delete snapshot: %s (after %v)", before, after)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM postings WHERE transaction_id = $1", tr.ID); n != 0 {
		t.Fatalf("postings left: %d", n)
	}
}

func TestValidationRules(t *testing.T) {
	f := newFixture(t, "UZS")
	other := newFixture(t, "UZS")
	ctx := context.Background()
	left := f.addMember(newUser(t, f.st), "adult")
	if _, err := f.st.Pool.Exec(ctx, "UPDATE memberships SET left_at = now() WHERE id = $1", left); err != nil {
		t.Fatal(err)
	}
	base := func() ledger.NewTransaction {
		return ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 100, AccountID: f.cash, CategoryID: f.cats["food"]}
	}
	cases := []struct {
		name  string
		edit  func(*ledger.NewTransaction)
		check func(error) bool
	}{
		{"25h ahead", func(n *ledger.NewTransaction) { n.OccurredAt = at("2999-01-01T00:00:00Z") }, func(e error) bool { return isValidation(e, "occurredAt") }},
		{"zero amount", func(n *ledger.NewTransaction) { n.AmountMinor = 0 }, func(e error) bool { return isValidation(e, "amountMinor") }},
		{"huge amount", func(n *ledger.NewTransaction) { n.AmountMinor = ledger.MaxAmountMinor + 1 }, func(e error) bool { return isValidation(e, "amountMinor") }},
		{"income category", func(n *ledger.NewTransaction) { n.CategoryID = f.cats["salary"] }, func(e error) bool { return isValidation(e, "categoryId") }},
		{"no category", func(n *ledger.NewTransaction) { n.CategoryID = 0 }, func(e error) bool { return isValidation(e, "categoryId") }},
		{"left member", func(n *ledger.NewTransaction) { n.MemberID = i64(left) }, func(e error) bool { return isValidation(e, "memberId") }},
		{"foreign member", func(n *ledger.NewTransaction) { n.MemberID = i64(other.member) }, func(e error) bool { return errors.Is(e, access.ErrNotFound) }},
		{"foreign account", func(n *ledger.NewTransaction) { n.AccountID = other.cash }, func(e error) bool { return errors.Is(e, access.ErrNotFound) }},
		{"foreign category", func(n *ledger.NewTransaction) { n.CategoryID = other.cats["food"] }, func(e error) bool { return errors.Is(e, access.ErrNotFound) }},
		{"foreign destination", func(n *ledger.NewTransaction) {
			n.Type, n.CategoryID, n.ToAccountID = ledger.TypeTransfer, 0, other.cash
		}, func(e error) bool { return errors.Is(e, access.ErrNotFound) }},
		{"same account", func(n *ledger.NewTransaction) { n.Type, n.CategoryID, n.ToAccountID = ledger.TypeTransfer, 0, f.cash }, func(e error) bool { return isValidation(e, "toAccountId") }},
		{"same currency different toAmount", func(n *ledger.NewTransaction) {
			card := f.account("K", "card", "", 0)
			n.Type, n.CategoryID, n.ToAccountID, n.ToAmountMinor = ledger.TypeTransfer, 0, card.ID, i64(99)
		}, func(e error) bool { return isValidation(e, "toAmountMinor") }},
		{"opening type", func(n *ledger.NewTransaction) { n.Type = ledger.TypeOpening }, func(e error) bool { return isValidation(e, "type") }},
		{"bad clientId", func(n *ledger.NewTransaction) { n.ClientID = "not-a-uuid" }, func(e error) bool { return isValidation(e, "clientId") }},
		{"note NUL", func(n *ledger.NewTransaction) { n.Note = "a\x00" }, func(e error) bool { return isValidation(e, "note") }},
	}
	for _, c := range cases {
		in := base()
		c.edit(&in)
		_, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, in)
		if !c.check(err) {
			t.Errorf("%s: unexpected %v", c.name, err)
		}
	}
	// Just under 24 h ahead is fine.
	in := base()
	in.OccurredAt = ptr(nowPlus(23))
	if _, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, in); err != nil {
		t.Fatalf("23 h ahead: %v", err)
	}
	f.checkInvariants("validation")
}

func TestArchived(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	card := f.account("Karta", "card", "", 0)
	old := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 100, AccountID: card.ID, CategoryID: f.cats["food"]})
	if _, err := f.svc.UpdateAccount(ctx, f.user, f.hh, card.ID, ledger.AccountPatch{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdateCategory(ctx, f.user, f.hh, f.cats["cafe"], ledger.CategoryPatch{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	for field, in := range map[string]ledger.NewTransaction{
		"accountId":   {Type: ledger.TypeExpense, AmountMinor: 1, AccountID: card.ID, CategoryID: f.cats["food"]},
		"categoryId":  {Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["cafe"]},
		"toAccountId": {Type: ledger.TypeTransfer, AmountMinor: 1, AccountID: f.cash, ToAccountID: card.ID},
	} {
		_, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, in)
		expectArchived(t, "archived "+field, err, field)
	}
	// Correcting an old transaction on the archived account is still possible …
	f.update(old.ID, ledger.TransactionPatch{Note: ptr("eski"), AmountMinor: i64(150)})
	// … but moving something onto it, or onto an archived category, is not.
	e := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["food"]})
	_, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, e.ID, ledger.TransactionPatch{AccountID: i64(card.ID)})
	expectArchived(t, "move onto archived account", err, "accountId")
	_, err = f.svc.UpdateTransaction(ctx, f.user, f.hh, e.ID, ledger.TransactionPatch{CategoryID: i64(f.cats["cafe"])})
	expectArchived(t, "move onto archived category", err, "categoryId")
	tr := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 1, AccountID: f.cash, ToAccountID: f.account("Boshqa", "cash", "", 0).ID})
	_, err = f.svc.UpdateTransaction(ctx, f.user, f.hh, tr.ID, ledger.TransactionPatch{ToAccountID: i64(card.ID)})
	expectArchived(t, "move onto archived destination", err, "toAccountId")
	_, _, err = f.svc.AdjustAccount(ctx, f.user, f.hh, card.ID, 5, "")
	expectArchived(t, "adjust archived", err, "accountId")
	// A new debt's first movement from an archived account names it.
	_, err = f.svc.CreateDebt(ctx, f.user, f.hh, ledger.DebtCreate{Direction: ledger.DebtLent, Counterparty: &ledger.CounterpartyInput{Name: ptr("A")},
		Initial: &ledger.DebtInitial{AmountMinor: 1, AccountID: card.ID}})
	expectArchived(t, "debt from an archived account", err, "initial.accountId")
	// Lists hide archived rows unless asked.
	as, _ := f.svc.ListAccounts(ctx, f.user, f.hh, false)
	all, _ := f.svc.ListAccounts(ctx, f.user, f.hh, true)
	if len(all) != len(as)+1 {
		t.Fatalf("archived listing: %d vs %d", len(all), len(as))
	}
	for _, a := range all {
		if a.ID == card.ID && (!a.Archived || a.BalanceMinor != -150) {
			t.Fatalf("archived account keeps its balance: %+v", a)
		}
	}
	// Unarchive works.
	if a, err := f.svc.UpdateAccount(ctx, f.user, f.hh, card.ID, ledger.AccountPatch{Archived: ptr(false)}); err != nil || a.Archived {
		t.Fatalf("unarchive: %+v %v", a, err)
	}
	f.checkInvariants("archived")
}

func TestCategoryTwoLevels(t *testing.T) {
	f := newFixture(t, "UZS")
	other := newFixture(t, "UZS")
	ctx := context.Background()
	food := f.cats["food"]
	bread, err := f.svc.CreateCategory(ctx, f.user, f.hh, ledger.CategoryCreate{Kind: "expense", Name: "Non", ParentID: i64(food), Icon: "basket"})
	if err != nil || bread.ParentID == nil || *bread.ParentID != food || bread.SystemKey != nil {
		t.Fatalf("child: %+v %v", bread, err)
	}
	if _, err := f.svc.CreateCategory(ctx, f.user, f.hh, ledger.CategoryCreate{Kind: "expense", Name: "Patir", ParentID: i64(bread.ID)}); !isValidation(err, "parentId") {
		t.Fatalf("third level: %v", err)
	}
	if _, err := f.svc.CreateCategory(ctx, f.user, f.hh, ledger.CategoryCreate{Kind: "income", Name: "X", ParentID: i64(food)}); !isValidation(err, "parentId") {
		t.Fatalf("kind mismatch: %v", err)
	}
	if _, err := f.svc.CreateCategory(ctx, f.user, f.hh, ledger.CategoryCreate{Kind: "expense", Name: "X", ParentID: i64(other.cats["food"])}); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("foreign parent: %v", err)
	}
	if _, err := f.svc.UpdateCategory(ctx, f.user, f.hh, food, ledger.CategoryPatch{ParentID: optional(f.cats["cafe"])}); !isValidation(err, "parentId") {
		t.Fatalf("category with children cannot get a parent: %v", err)
	}
	if _, err := f.svc.UpdateCategory(ctx, f.user, f.hh, f.cats["cafe"], ledger.CategoryPatch{ParentID: optional(f.cats["cafe"])}); !isValidation(err, "parentId") {
		t.Fatalf("self parent: %v", err)
	}
	moved, err := f.svc.UpdateCategory(ctx, f.user, f.hh, f.cats["cafe"], ledger.CategoryPatch{ParentID: optional(food), Name: ptr("Kafe")})
	if err != nil || *moved.ParentID != food || moved.Name != "Kafe" {
		t.Fatalf("re-parent: %+v %v", moved, err)
	}
	top, err := f.svc.UpdateCategory(ctx, f.user, f.hh, f.cats["cafe"], ledger.CategoryPatch{ParentID: null[int64]()})
	if err != nil || top.ParentID != nil {
		t.Fatalf("back to top level: %+v %v", top, err)
	}
	cats, _ := f.svc.ListCategories(ctx, f.user, f.hh, false)
	if len(cats) != 27 || cats[0].Kind != "expense" || cats[len(cats)-1].Kind != "income" {
		t.Fatalf("list: %d categories", len(cats))
	}
}

func TestAuditRows(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	a := f.account("Karta", "card", "", 10)
	f.svc.UpdateAccount(ctx, f.user, f.hh, a.ID, ledger.AccountPatch{Name: ptr("Uzcard")})
	c, _ := f.svc.CreateCategory(ctx, f.user, f.hh, ledger.CategoryCreate{Kind: "expense", Name: "Mushuk", Icon: "paw"})
	f.svc.UpdateCategory(ctx, f.user, f.hh, c.ID, ledger.CategoryPatch{Archived: ptr(true)})
	tr := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 5, AccountID: a.ID, CategoryID: f.cats["food"]})
	f.update(tr.ID, ledger.TransactionPatch{Note: ptr("x")})
	_ = f.svc.DeleteTransaction(ctx, f.user, f.hh, tr.ID)
	rows, err := f.st.Pool.Query(ctx, "SELECT action, count(*) FROM audit_log WHERE household_id = $1 AND actor_member_id = $2 GROUP BY action", f.hh, f.member)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int64{}
	for rows.Next() {
		var k string
		var n int64
		_ = rows.Scan(&k, &n)
		got[k] = n
	}
	want := map[string]int64{"account.create": 1, "account.update": 1, "category.create": 1, "category.update": 1,
		"transaction.create": 2 /* opening + expense */, "transaction.update": 1, "transaction.delete": 1}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("audit %s: %d want %d (all %v)", k, got[k], v, got)
		}
	}
}

func TestInvariantViolationSurfaces(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	tr := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 5, AccountID: f.cash, CategoryID: f.cats["food"]})
	// Simulate a bug: an extra unbalanced posting written under the app role.
	err := access.Classify(ctx, f.st.WithUser(ctx, f.user, func(tx *store.Tx) error {
		_, err := tx.Raw.Exec(ctx, "INSERT INTO postings (household_id, transaction_id, leg, amount_minor, currency) VALUES ($1, $2, 'equity', 1, 'UZS')", f.hh, tr.ID)
		return err
	}))
	if !errors.Is(err, access.ErrLedgerInvariant) {
		t.Fatalf("want ErrLedgerInvariant, got %v", err)
	}
	if he := access.HTTP(err); he == nil || he.Error() == "" {
		t.Fatal("no HTTP mapping")
	}
	f.expectBalances("rolled back", map[int64]int64{f.cash: -5})
}
