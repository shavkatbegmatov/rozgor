package ledger_test

import (
	"context"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// debt_opening: an older debt's balance without any money moving.
func TestDebtOpening(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	f.fund(f.cash, 1_000_000)

	// Through DebtCreate.initial without an account.
	lent := f.newDebt(ledger.DebtCreate{Direction: ledger.DebtLent, Initial: &ledger.DebtInitial{AmountMinor: 400_000, Note: "eski qarz"}})
	if lent.BalanceMinor != 400_000 || lent.Currency != "UZS" {
		t.Fatalf("lent with opening: %+v", lent)
	}
	page, err := f.svc.ListTransactions(ctx, f.user, f.hh, ledger.Filter{DebtID: lent.ID})
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("movements: %+v %v", page.Items, err)
	}
	op := page.Items[0]
	if op.Type != ledger.TypeDebtOpening || op.AccountID != nil || op.CategoryID != nil || *op.DebtDeltaMinor != 400_000 ||
		op.Note != "eski qarz" || op.ConfirmStatus != ledger.ConfirmNone {
		t.Fatalf("opening: %+v", op)
	}
	f.expectBalances("opening moves no money", map[int64]int64{f.cash: 1_000_000})
	if n := scalar(t, f.st, `SELECT count(*) FROM postings WHERE transaction_id = $1 AND
		((leg = 'debt' AND amount_minor = 400000) OR (leg = 'equity' AND amount_minor = -400000))`, op.ID); n != 2 {
		t.Fatalf("lent opening postings: %d", n)
	}

	// Through createTransaction on a borrowed debt: the liability leg is negative.
	shop := f.newDebt(ledger.DebtCreate{Direction: ledger.DebtBorrowed, Counterparty: &ledger.CounterpartyInput{Name: ptr("Doʻkon"), Kind: ptr("shop")}})
	nasiya := f.create(ledger.NewTransaction{Type: ledger.TypeDebtOpening, AmountMinor: 250_000, DebtID: shop.ID, Note: "daftarda"})
	if *nasiya.DebtDeltaMinor != 250_000 || nasiya.AccountID != nil || nasiya.Currency != "UZS" {
		t.Fatalf("borrowed opening: %+v", nasiya)
	}
	f.expectDebt("borrowed opening", shop.ID, 250_000)
	if n := scalar(t, f.st, `SELECT count(*) FROM postings WHERE transaction_id = $1 AND
		((leg = 'debt' AND amount_minor = -250000) OR (leg = 'equity' AND amount_minor = 250000))`, nasiya.ID); n != 2 {
		t.Fatalf("borrowed opening postings: %d", n)
	}
	// Neither expense nor income.
	if s := f.summary(); len(s.Totals) != 0 || len(s.ByCategory) != 0 {
		t.Fatalf("summary includes an opening: %+v", s)
	}
	// History: by type.
	if p, err := f.svc.ListTransactions(ctx, f.user, f.hh, ledger.Filter{Type: ledger.TypeDebtOpening}); err != nil || len(p.Items) != 2 {
		t.Fatalf("type filter: %+v %v", p.Items, err)
	}

	// Creation rules.
	usd := f.account("Dollar", "cash", "USD", 0)
	for name, c := range map[string]struct {
		in     ledger.NewTransaction
		field  string
		reason string
	}{
		"with an account":  {ledger.NewTransaction{Type: ledger.TypeDebtOpening, AmountMinor: 1, AccountID: f.cash, DebtID: shop.ID}, "accountId", access.ReasonNotAllowed},
		"with a category":  {ledger.NewTransaction{Type: ledger.TypeDebtOpening, AmountMinor: 1, CategoryID: f.cats["food"], DebtID: shop.ID}, "categoryId", access.ReasonNotAllowed},
		"without a debt":   {ledger.NewTransaction{Type: ledger.TypeDebtOpening, AmountMinor: 1}, "debtId", httpx.ReasonRequired},
		"zero amount":      {ledger.NewTransaction{Type: ledger.TypeDebtOpening, AmountMinor: 0, DebtID: shop.ID}, "amountMinor", httpx.ReasonInvalid},
		"with a fee":       {ledger.NewTransaction{Type: ledger.TypeDebtOpening, AmountMinor: 1, DebtID: shop.ID, FeeMinor: 1}, "feeMinor", access.ReasonNotAllowed},
		"internal link":    {ledger.NewTransaction{Type: ledger.TypeDebtOpening, AmountMinor: 1, DebtID: shop.ID, InternalDebt: ledger.InternalLend}, "internalDebt", access.ReasonNotAllowed},
		"with toAccountId": {ledger.NewTransaction{Type: ledger.TypeDebtOpening, AmountMinor: 1, DebtID: shop.ID, ToAccountID: usd.ID}, "toAccountId", access.ReasonNotAllowed},
	} {
		_, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, c.in)
		expectInvalid(t, name, err, c.field, c.reason)
	}
	// An internal pair is not an external debt.
	wife := f.addMember(newUser(t, f.st), "adult")
	wifeCash := f.ownedAccount("Xotin", "UZS", &wife)
	mine := f.ownedAccount("Mening", "UZS", &f.member)
	f.fund(mine.ID, 100)
	internal := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 10, AccountID: mine.ID, ToAccountID: wifeCash.ID, InternalDebt: ledger.InternalLend})
	_, _, err = f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeDebtOpening, AmountMinor: 1, DebtID: *internal.DebtID})
	expectInvalid(t, "on an internal debt", err, "debtId", access.ReasonNotAllowed)
	other := newFixture(t, "UZS")
	_, _, err = f.svc.CreateTransaction(ctx, other.user, other.hh, ledger.NewTransaction{Type: ledger.TypeDebtOpening, AmountMinor: 1, DebtID: shop.ID})
	expectErr(t, "another household's debt", err, access.ErrNotFound)

	// Edit: amount, date, note; never below what was repaid.
	f.create(ledger.NewTransaction{Type: ledger.TypeDebtOut, AmountMinor: 200_000, AccountID: f.cash, DebtID: shop.ID}) // we paid 200 000 back
	f.expectDebt("repaid part", shop.ID, 50_000)
	f.expectBalances("repaid part", map[int64]int64{f.cash: 800_000})
	upd := f.update(nasiya.ID, ledger.TransactionPatch{AmountMinor: i64(300_000), OccurredAt: at("2026-01-10T10:00:00Z"), Note: ptr("daftar boʻyicha")})
	if upd.AmountMinor != 300_000 || *upd.DebtDeltaMinor != 300_000 || upd.Note != "daftar boʻyicha" || upd.OccurredAt.Year() != 2026 {
		t.Fatalf("edit: %+v", upd)
	}
	f.expectDebt("edited", shop.ID, 100_000)
	f.expectBalances("edit moves no money", map[int64]int64{f.cash: 800_000})
	_, err = f.svc.UpdateTransaction(ctx, f.user, f.hh, nasiya.ID, ledger.TransactionPatch{AmountMinor: i64(199_999)})
	expectInvalid(t, "below the repaid amount", err, "amountMinor", access.ReasonOutOfRange)
	expectInvalid(t, "delete below zero", f.svc.DeleteTransaction(ctx, f.user, f.hh, nasiya.ID), "transactionId", access.ReasonOutOfRange)
	for name, p := range map[string]ledger.TransactionPatch{
		"accountId":    {AccountID: &f.cash},
		"categoryId":   {CategoryID: i64(f.cats["food"])},
		"toAccountId":  {ToAccountID: &f.cash},
		"internalDebt": {InternalDebt: optional(ledger.InternalLend)},
		"purpose":      {Purpose: optional("gift")},
	} {
		_, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, nasiya.ID, p)
		expectInvalid(t, "patch "+name, err, name, access.ReasonNotAllowed)
	}
	// Move to another debt (the delta stays +S whatever its direction).
	moved := f.update(op.ID, ledger.TransactionPatch{DebtID: &shop.ID})
	if *moved.DebtID != shop.ID || *moved.DebtDeltaMinor != 400_000 {
		t.Fatalf("moved: %+v", moved)
	}
	f.expectDebt("moved away", lent.ID, 0)
	f.expectDebt("moved in", shop.ID, 500_000)
	usdDebt := f.newDebt(ledger.DebtCreate{Direction: ledger.DebtLent, Currency: "USD"})
	_, err = f.svc.UpdateTransaction(ctx, f.user, f.hh, op.ID, ledger.TransactionPatch{DebtID: &usdDebt.ID})
	expectErr(t, "move to another currency", err, access.ErrCurrencyMismatch)

	// Delete: fine while the balance stays non-negative; on a closed debt refused.
	if err := f.svc.DeleteTransaction(ctx, f.user, f.hh, op.ID); err != nil {
		t.Fatal(err)
	}
	f.expectDebt("deleted", shop.ID, 100_000)
	settle := f.create(ledger.NewTransaction{Type: ledger.TypeDebtOut, AmountMinor: 100_000, AccountID: f.cash, DebtID: shop.ID})
	if _, err := f.svc.UpdateDebt(ctx, f.user, f.hh, shop.ID, ledger.DebtPatch{Closed: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	_, _, err = f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeDebtOpening, AmountMinor: 1, DebtID: shop.ID})
	expectArchived(t, "opening on a closed debt", err, "debtId")
	expectArchived(t, "delete on a closed debt", f.svc.DeleteTransaction(ctx, f.user, f.hh, nasiya.ID), "debtId")
	_ = settle
	if n := scalar(t, f.st, "SELECT count(*) FROM audit_log WHERE household_id = $1 AND action = 'transaction.delete' AND entity_id = $2", f.hh, op.ID); n != 1 {
		t.Fatalf("delete audit: %d", n)
	}

	// Roles: a viewer cannot record one.
	viewerUser := newUser(t, f.st)
	f.addMember(viewerUser, "viewer")
	_, _, err = f.svc.CreateTransaction(ctx, viewerUser, f.hh, ledger.NewTransaction{Type: ledger.TypeDebtOpening, AmountMinor: 1, DebtID: lent.ID})
	expectErr(t, "viewer", err, access.ErrForbidden)
	// DebtCreate.initial with a negative account id.
	_, err = f.svc.CreateDebt(ctx, f.user, f.hh, ledger.DebtCreate{Direction: ledger.DebtLent, Counterparty: &ledger.CounterpartyInput{Name: ptr("X")},
		Initial: &ledger.DebtInitial{AmountMinor: 1, AccountID: -1}})
	expectInvalid(t, "negative initial account", err, "initial.accountId", httpx.ReasonInvalid)
}

func TestHistoryFiltersRejectedMineAndRelated(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	wifeUser := newUser(t, f.st)
	wife := f.addMember(wifeUser, "adult")
	wifeCard := f.ownedAccount("Xotin", "UZS", &wife)
	f.fund(f.cash, 1_000_000)

	a := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 10, AccountID: f.cash, ToAccountID: wifeCard.ID})
	b := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 20, AccountID: f.cash, ToAccountID: wifeCard.ID, FeeMinor: 3})
	if _, err := f.svc.ConfirmTransaction(ctx, wifeUser, f.hh, a.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ConfirmTransaction(ctx, wifeUser, f.hh, b.ID, true); err != nil {
		t.Fatal(err)
	}
	// The wife records one herself that the owner rejects.
	mine := f.ownedAccount("Mening", "UZS", &f.member)
	f.fund(wifeCard.ID, 1_000)
	c, _, err := f.svc.CreateTransaction(ctx, wifeUser, f.hh, ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 5, AccountID: wifeCard.ID, ToAccountID: mine.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ConfirmTransaction(ctx, f.user, f.hh, c.ID, false); err != nil {
		t.Fatal(err)
	}

	ids := func(user int64, flt ledger.Filter) []int64 {
		t.Helper()
		p, err := f.svc.ListTransactions(ctx, user, f.hh, flt)
		if err != nil {
			t.Fatal(err)
		}
		var out []int64
		for _, it := range p.Items {
			out = append(out, it.ID)
		}
		return out
	}
	if got := ids(f.user, ledger.Filter{RejectedMine: true}); len(got) != 1 || got[0] != a.ID {
		t.Fatalf("owner rejectedMine: %v", got)
	}
	if got := ids(wifeUser, ledger.Filter{RejectedMine: true}); len(got) != 1 || got[0] != c.ID {
		t.Fatalf("wife rejectedMine: %v", got)
	}
	fee := scalar(t, f.st, "SELECT id FROM transactions WHERE related_id = $1", b.ID)
	if got := ids(f.user, ledger.Filter{RelatedID: b.ID}); len(got) != 1 || got[0] != fee {
		t.Fatalf("relatedId: %v", got)
	}
	if got := ids(f.user, ledger.Filter{RelatedID: a.ID}); len(got) != 0 {
		t.Fatalf("relatedId without fee: %v", got)
	}
	// Combined with the others; another household's id finds nothing.
	if got := ids(f.user, ledger.Filter{RelatedID: b.ID, Type: ledger.TypeTransfer}); len(got) != 0 {
		t.Fatalf("relatedId + type: %v", got)
	}
	other := newFixture(t, "UZS")
	if got := ids(f.user, ledger.Filter{RelatedID: other.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: other.cash, CategoryID: other.cats["food"]}).ID}); len(got) != 0 {
		t.Fatalf("foreign relatedId: %v", got)
	}
	// Fixing the rejected transfer resets it to pending: no longer "rejected".
	f.update(a.ID, ledger.TransactionPatch{AmountMinor: i64(11)})
	if got := ids(f.user, ledger.Filter{RejectedMine: true}); len(got) != 0 {
		t.Fatalf("after fixing: %v", got)
	}
}

func TestUpdatePurpose(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	card := f.account("Karta", "card", "UZS", 0)
	tr := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 10, AccountID: f.cash, ToAccountID: card.ID})
	if tr.Purpose != nil {
		t.Fatalf("purpose: %v", *tr.Purpose)
	}
	if got := f.update(tr.ID, ledger.TransactionPatch{Purpose: optional("allowance")}); got.Purpose == nil || *got.Purpose != "allowance" {
		t.Fatalf("set: %+v", got)
	}
	if got := f.update(tr.ID, ledger.TransactionPatch{Note: ptr("x")}); got.Purpose == nil || *got.Purpose != "allowance" {
		t.Fatalf("kept: %+v", got)
	}
	if got := f.update(tr.ID, ledger.TransactionPatch{Purpose: optional("gift")}); *got.Purpose != "gift" {
		t.Fatalf("changed: %+v", got)
	}
	if got := f.update(tr.ID, ledger.TransactionPatch{Purpose: null[string]()}); got.Purpose != nil {
		t.Fatalf("cleared: %+v", got)
	}
	_, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, tr.ID, ledger.TransactionPatch{Purpose: optional("bribe")})
	expectInvalid(t, "unknown purpose", err, "purpose", httpx.ReasonInvalid)
	ex := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["food"]})
	_, err = f.svc.UpdateTransaction(ctx, f.user, f.hh, ex.ID, ledger.TransactionPatch{Purpose: optional("gift")})
	expectInvalid(t, "purpose on an expense", err, "purpose", access.ReasonNotAllowed)
	_, err = f.svc.UpdateTransaction(ctx, f.user, f.hh, ex.ID, ledger.TransactionPatch{Purpose: null[string]()})
	expectInvalid(t, "null purpose on an expense", err, "purpose", access.ReasonNotAllowed)
	if (ledger.TransactionPatch{Purpose: null[string]()}).Empty() {
		t.Fatal("a purpose-only patch is not empty")
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM audit_log WHERE action = 'transaction.update' AND entity_id = $1 AND after->'transaction'->>'purpose' = 'gift'", tr.ID); n != 1 {
		t.Fatalf("purpose audit: %d", n)
	}
}

// A transfer's fee follows the transfer to a new source of the same currency.
func TestTransferFeeFollowsSource(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	card := f.account("Karta", "card", "UZS", 0)
	humo := f.account("Humo", "card", "UZS", 0)
	usd := f.account("Dollar", "cash", "USD", 0)
	tr := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 100_000, AccountID: f.cash, ToAccountID: card.ID, FeeMinor: 1_000})
	fee := scalar(t, f.st, "SELECT id FROM transactions WHERE related_id = $1", tr.ID)
	f.expectBalances("created", map[int64]int64{f.cash: -101_000, card.ID: 100_000, humo.ID: 0})

	// Destination change: the fee stays where it is.
	f.update(tr.ID, ledger.TransactionPatch{ToAccountID: &humo.ID})
	f.expectBalances("destination moved", map[int64]int64{f.cash: -101_000, card.ID: 0, humo.ID: 100_000})

	// Source change, same currency: the fee moves too, audited.
	f.update(tr.ID, ledger.TransactionPatch{AccountID: &card.ID})
	f.expectBalances("source moved", map[int64]int64{f.cash: 0, card.ID: -101_000, humo.ID: 100_000})
	ft, err := f.svc.GetTransaction(ctx, f.user, f.hh, fee)
	if err != nil || ft.Account() != card.ID || ft.AmountMinor != 1_000 || *ft.RelatedID != tr.ID || *ft.CategoryID != f.cats["fees"] {
		t.Fatalf("fee after move: %+v %v", ft, err)
	}
	if n := scalar(t, f.st, `SELECT count(*) FROM audit_log WHERE action = 'transaction.update' AND entity_id = $1
		AND (before->'transaction'->>'accountId')::bigint = $2 AND (after->'transaction'->>'accountId')::bigint = $3`, fee, f.cash, card.ID); n != 1 {
		t.Fatalf("fee move audit: %d", n)
	}
	// A fee edited onto another account stays there.
	f.update(fee, ledger.TransactionPatch{AccountID: &f.cash})
	f.update(tr.ID, ledger.TransactionPatch{AccountID: &humo.ID, ToAccountID: &card.ID})
	f.expectBalances("fee elsewhere", map[int64]int64{f.cash: -1_000, card.ID: 100_000, humo.ID: -100_000})
	f.update(fee, ledger.TransactionPatch{AccountID: &humo.ID})

	// Source in another currency: refused, nothing changes.
	before := f.balances()
	_, err = f.svc.UpdateTransaction(ctx, f.user, f.hh, tr.ID, ledger.TransactionPatch{AccountID: &usd.ID, AmountMinor: i64(800), ToAmountMinor: i64(100_000)})
	expectInvalid(t, "fee in another currency", err, "accountId", ledger.ReasonFeeCurrency)
	f.expectBalances("refused", before)
	// After deleting the fee the move is fine.
	if err := f.svc.DeleteTransaction(ctx, f.user, f.hh, fee); err != nil {
		t.Fatal(err)
	}
	moved := f.update(tr.ID, ledger.TransactionPatch{AccountID: &usd.ID, AmountMinor: i64(800), ToAmountMinor: i64(100_000)})
	if moved.Currency != "USD" || *moved.ToCurrency != "UZS" {
		t.Fatalf("moved: %+v", moved)
	}
	f.expectBalances("cross-currency without fee", map[int64]int64{usd.ID: -800, card.ID: 100_000, humo.ID: 0})
	// Deleting the transfer later removes nothing else.
	if err := f.svc.DeleteTransaction(ctx, f.user, f.hh, tr.ID); err != nil {
		t.Fatal(err)
	}
	f.expectBalances("deleted", map[int64]int64{f.cash: 0, usd.ID: 0, card.ID: 0, humo.ID: 0})
}
