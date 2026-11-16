package ledger_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

func (f *fx) ownedAccount(name, cur string, owner *int64) ledger.Account {
	f.t.Helper()
	a, err := f.svc.CreateAccount(context.Background(), f.user, f.hh, ledger.AccountCreate{Name: name, Type: "cash", Currency: cur, OwnerMemberID: owner})
	if err != nil {
		f.t.Fatalf("create account %s: %v", name, err)
	}
	return a
}

func (f *fx) debt(id int64) ledger.Debt {
	f.t.Helper()
	d, err := f.svc.GetDebt(context.Background(), f.user, f.hh, id)
	if err != nil {
		f.t.Fatalf("get debt %d: %v", id, err)
	}
	return d
}

func (f *fx) expectDebt(what string, id, want int64) {
	f.t.Helper()
	if got := f.debt(id).BalanceMinor; got != want {
		f.t.Fatalf("%s: debt %d balance %d, want %d", what, id, got, want)
	}
	f.checkInvariants(what)
}

func (f *fx) newDebt(in ledger.DebtCreate) ledger.Debt {
	f.t.Helper()
	if in.Counterparty == nil && in.CounterpartyID == 0 {
		in.Counterparty = &ledger.CounterpartyInput{Name: ptr("Akmal")}
	}
	d, err := f.svc.CreateDebt(context.Background(), f.user, f.hh, in)
	if err != nil {
		f.t.Fatalf("create debt %+v: %v", in, err)
	}
	return d
}

func (f *fx) fund(acc, balance int64) {
	f.t.Helper()
	if _, _, err := f.svc.AdjustAccount(context.Background(), f.user, f.hh, acc, balance, ""); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fx) summary() ledger.Summary {
	f.t.Helper()
	s, err := f.svc.Summary(context.Background(), f.user, f.hh, time.Now().Add(-48*time.Hour), time.Now().Add(48*time.Hour))
	if err != nil {
		f.t.Fatal(err)
	}
	return s
}

func expectErr(t *testing.T, what string, err error, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("%s: got %v, want %v", what, err, want)
	}
}

// expectArchived: ErrArchived naming field, and its HTTP form (422 archived
// with details.fields {field: "archived"}).
func expectArchived(t *testing.T, what string, err error, field string) {
	t.Helper()
	var ae *access.ArchivedError
	if !errors.Is(err, access.ErrArchived) || !errors.As(err, &ae) || ae.Field != field {
		t.Fatalf("%s: got %v, want archived %s", what, err, field)
	}
	var he *httpx.Error
	if !errors.As(access.HTTP(err), &he) || he.Status != 422 || he.Code != httpx.CodeArchived {
		t.Fatalf("%s: HTTP %+v", what, he)
	}
	if f, _ := he.Details["fields"].(map[string]any); len(f) != 1 || f[field] != access.ReasonArchived {
		t.Fatalf("%s: details %v", what, he.Details)
	}
}

func isArchived(err error, field string) bool {
	var ae *access.ArchivedError
	return errors.As(err, &ae) && ae.Field == field && errors.Is(err, access.ErrArchived)
}

func expectInvalid(t *testing.T, what string, err error, field, reason string) {
	t.Helper()
	var ve *access.ValidationError
	if !errors.As(err, &ve) || (reason != "" && ve.Fields[field] != reason) || (reason == "" && ve.Fields[field] == "") {
		t.Fatalf("%s: got %v, want %s: %s", what, err, field, reason)
	}
}

// lend → partial repay → write-off → close.
func TestDebtLendFlow(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	f.fund(f.cash, 1_000_000)

	d := f.newDebt(ledger.DebtCreate{Direction: ledger.DebtLent, Title: "Telefon uchun",
		Initial: &ledger.DebtInitial{AmountMinor: 300_000, AccountID: f.cash, Note: "berdim"}})
	if d.Kind != ledger.DebtExternal || *d.Direction != ledger.DebtLent || d.Currency != "UZS" || *d.MemberID != f.member ||
		d.BalanceMinor != 300_000 || d.Closed || d.CounterpartyID == nil {
		t.Fatalf("debt: %+v", d)
	}
	f.expectBalances("lent", map[int64]int64{f.cash: 700_000})
	page, err := f.svc.ListTransactions(ctx, f.user, f.hh, ledger.Filter{DebtID: d.ID})
	if err != nil || len(page.Items) != 1 || page.Items[0].Type != ledger.TypeDebtOut || *page.Items[0].DebtDeltaMinor != 300_000 || page.Items[0].Note != "berdim" {
		t.Fatalf("initial movement: %+v %v", page.Items, err)
	}

	repay := f.create(ledger.NewTransaction{Type: ledger.TypeDebtIn, AmountMinor: 100_000, AccountID: f.cash, DebtID: d.ID})
	if *repay.DebtDeltaMinor != -100_000 || *repay.DebtID != d.ID || repay.ConfirmStatus != ledger.ConfirmNone {
		t.Fatalf("repay: %+v", repay)
	}
	f.expectBalances("repaid", map[int64]int64{f.cash: 800_000})
	f.expectDebt("repaid", d.ID, 200_000)

	_, err = f.svc.UpdateDebt(ctx, f.user, f.hh, d.ID, ledger.DebtPatch{Closed: ptr(true)})
	expectInvalid(t, "close unsettled", err, "closed", ledger.ReasonNotSettled)

	wo := f.create(ledger.NewTransaction{Type: ledger.TypeDebtCharge, AmountMinor: 200_000, CategoryID: f.cats["debt_writeoff"], DebtID: d.ID})
	if wo.AccountID != nil || *wo.DebtDeltaMinor != -200_000 {
		t.Fatalf("write-off: %+v", wo)
	}
	f.expectBalances("written off", map[int64]int64{f.cash: 800_000})
	f.expectDebt("written off", d.ID, 0)

	// Summary: the write-off is an expense under its category; lending and
	// repayment are neither.
	s := f.summary()
	if len(s.Totals) != 1 || s.Totals[0].ExpenseMinor != 200_000 || s.Totals[0].IncomeMinor != 0 ||
		len(s.ByCategory) != 1 || s.ByCategory[0].CategoryID != f.cats["debt_writeoff"] || s.ByCategory[0].Kind != "expense" {
		t.Fatalf("summary: %+v", s)
	}

	closed, err := f.svc.UpdateDebt(ctx, f.user, f.hh, d.ID, ledger.DebtPatch{Closed: ptr(true)})
	if err != nil || !closed.Closed {
		t.Fatalf("close: %+v %v", closed, err)
	}
	_, _, err = f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeDebtOut, AmountMinor: 1, AccountID: f.cash, DebtID: d.ID})
	expectArchived(t, "movement on a closed debt", err, "debtId")
	expectArchived(t, "delete on a closed debt", f.svc.DeleteTransaction(ctx, f.user, f.hh, repay.ID), "debtId")
	_, err = f.svc.UpdateTransaction(ctx, f.user, f.hh, repay.ID, ledger.TransactionPatch{AmountMinor: i64(1)})
	expectArchived(t, "amount change on a closed debt", err, "debtId")
	f.update(repay.ID, ledger.TransactionPatch{Note: ptr("izoh")}) // not the balance: fine
	if open, err := f.svc.ListDebts(ctx, f.user, f.hh, ""); err != nil || len(open) != 0 {
		t.Fatalf("open debts: %+v %v", open, err)
	}
	if all, err := f.svc.ListDebts(ctx, f.user, f.hh, "closed"); err != nil || len(all) != 1 {
		t.Fatalf("closed debts: %+v %v", all, err)
	}
	reopened, err := f.svc.UpdateDebt(ctx, f.user, f.hh, d.ID, ledger.DebtPatch{Closed: ptr(false)})
	if err != nil || reopened.Closed {
		t.Fatalf("reopen: %+v %v", reopened, err)
	}
	f.create(ledger.NewTransaction{Type: ledger.TypeDebtOut, AmountMinor: 1, AccountID: f.cash, DebtID: d.ID})
	f.expectDebt("reopened", d.ID, 1)
	if n := scalar(t, f.st, "SELECT count(*) FROM audit_log WHERE household_id = $1 AND action IN ('debt.create', 'debt.update', 'counterparty.create')", f.hh); n != 4 {
		t.Fatalf("debt audit rows: %d", n)
	}
}

// borrow → purchase on credit → repay; overpayment refused.
func TestDebtBorrowFlow(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	shop, err := f.svc.CreateCounterparty(ctx, f.user, f.hh, ledger.CounterpartyInput{Name: ptr(" Doʻkon "), Kind: ptr("shop"), Phone: optional("+998901234567")})
	if err != nil || shop.Name != "Doʻkon" || shop.Kind != "shop" || *shop.Phone != "+998901234567" {
		t.Fatalf("counterparty: %+v %v", shop, err)
	}
	// A due date that stays in the future: it may not be before the opening
	// day (today), so a fixed date would fail once the calendar passes it.
	due := time.Date(time.Now().Year()+1, time.June, 1, 0, 0, 0, 0, time.UTC)
	d := f.newDebt(ledger.DebtCreate{Direction: ledger.DebtBorrowed, CounterpartyID: shop.ID, PlanAmountMinor: i64(50_000), PlanDay: i64(5),
		DueOn: &due, Initial: &ledger.DebtInitial{AmountMinor: 500_000, AccountID: f.cash}})
	if *d.PlanDay != 5 || *d.PlanAmountMinor != 50_000 || *d.DueOn != due.Format(time.DateOnly) || d.BalanceMinor != 500_000 {
		t.Fatalf("debt: %+v", d)
	}
	f.expectBalances("borrowed", map[int64]int64{f.cash: 500_000})

	credit := f.create(ledger.NewTransaction{Type: ledger.TypeDebtCharge, AmountMinor: 120_000, CategoryID: f.cats["food"], DebtID: d.ID})
	if *credit.DebtDeltaMinor != 120_000 {
		t.Fatalf("purchase on credit: %+v", credit)
	}
	f.expectBalances("on credit", map[int64]int64{f.cash: 500_000})
	f.expectDebt("on credit", d.ID, 620_000)

	pay := f.create(ledger.NewTransaction{Type: ledger.TypeDebtOut, AmountMinor: 200_000, AccountID: f.cash, DebtID: d.ID})
	if *pay.DebtDeltaMinor != -200_000 {
		t.Fatalf("repay: %+v", pay)
	}
	f.expectBalances("repaid", map[int64]int64{f.cash: 300_000})
	f.expectDebt("repaid", d.ID, 420_000)

	_, _, err = f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeDebtOut, AmountMinor: 420_001, AccountID: f.cash, DebtID: d.ID})
	expectInvalid(t, "overpayment", err, "amountMinor", access.ReasonOutOfRange)
	f.expectBalances("after overpayment", map[int64]int64{f.cash: 300_000})
	f.expectDebt("after overpayment", d.ID, 420_000)

	forgiven := f.create(ledger.NewTransaction{Type: ledger.TypeDebtCharge, AmountMinor: 20_000, CategoryID: f.cats["debt_forgiven"], DebtID: d.ID})
	if *forgiven.DebtDeltaMinor != -20_000 {
		t.Fatalf("forgiven: %+v", forgiven)
	}
	f.expectDebt("forgiven", d.ID, 400_000)
	f.create(ledger.NewTransaction{Type: ledger.TypeDebtOut, AmountMinor: 400_000, AccountID: f.cash, DebtID: d.ID})
	f.expectDebt("paid off", d.ID, 0)
	f.expectBalances("paid off", map[int64]int64{f.cash: -100_000})

	s := f.summary()
	if len(s.Totals) != 1 || s.Totals[0].ExpenseMinor != 120_000 || s.Totals[0].IncomeMinor != 20_000 {
		t.Fatalf("summary: %+v", s)
	}
}

func TestDebtMovementsEditDeleteAndRules(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	d := f.newDebt(ledger.DebtCreate{Direction: ledger.DebtLent, Initial: &ledger.DebtInitial{AmountMinor: 300, AccountID: f.cash}})
	loan := scalar(t, f.st, "SELECT id FROM transactions WHERE debt_id = $1", d.ID)
	repay := f.create(ledger.NewTransaction{Type: ledger.TypeDebtIn, AmountMinor: 200, AccountID: f.cash, DebtID: d.ID})
	f.expectDebt("start", d.ID, 100)

	// Deleting the early loan would leave the debt at −200.
	expectInvalid(t, "delete repaid loan", f.svc.DeleteTransaction(ctx, f.user, f.hh, loan), "transactionId", access.ReasonOutOfRange)
	f.expectDebt("delete refused", d.ID, 100)
	_, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, repay.ID, ledger.TransactionPatch{AmountMinor: i64(400)})
	expectInvalid(t, "repay above the debt", err, "amountMinor", access.ReasonOutOfRange)
	f.update(repay.ID, ledger.TransactionPatch{AmountMinor: i64(300)})
	f.expectDebt("repay edited", d.ID, 0)
	f.expectBalances("repay edited", map[int64]int64{f.cash: 0})
	f.update(loan, ledger.TransactionPatch{AmountMinor: i64(500)})
	f.expectDebt("loan edited", d.ID, 200)
	f.expectBalances("loan edited", map[int64]int64{f.cash: -200})

	// Moving movements between debts.
	d2 := f.newDebt(ledger.DebtCreate{Direction: ledger.DebtLent})
	_, err = f.svc.UpdateTransaction(ctx, f.user, f.hh, repay.ID, ledger.TransactionPatch{DebtID: &d2.ID})
	expectInvalid(t, "move repayment to an empty debt", err, "amountMinor", access.ReasonOutOfRange)
	_, err = f.svc.UpdateTransaction(ctx, f.user, f.hh, loan, ledger.TransactionPatch{DebtID: &d2.ID})
	expectInvalid(t, "move the loan away from its repayment", err, "amountMinor", access.ReasonOutOfRange)
	extra := f.create(ledger.NewTransaction{Type: ledger.TypeDebtOut, AmountMinor: 70, AccountID: f.cash, DebtID: d2.ID})
	moved := f.update(extra.ID, ledger.TransactionPatch{DebtID: &d.ID})
	if *moved.DebtID != d.ID || *moved.DebtDeltaMinor != 70 {
		t.Fatalf("moved: %+v", moved)
	}
	f.expectDebt("moved to d", d.ID, 270)
	f.expectDebt("moved from d2", d2.ID, 0)
	if err := f.svc.DeleteTransaction(ctx, f.user, f.hh, extra.ID); err != nil {
		t.Fatal(err)
	}
	f.expectDebt("deleted", d.ID, 200)

	// A borrowed debt: the same types move it the other way.
	b := f.newDebt(ledger.DebtCreate{Direction: ledger.DebtBorrowed})
	_, _, err = f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeDebtOut, AmountMinor: 1, AccountID: f.cash, DebtID: b.ID})
	expectInvalid(t, "repay a debt we do not have", err, "amountMinor", access.ReasonOutOfRange)
	in := f.create(ledger.NewTransaction{Type: ledger.TypeDebtIn, AmountMinor: 90, AccountID: f.cash, DebtID: b.ID})
	if *in.DebtDeltaMinor != 90 {
		t.Fatalf("borrowed debt_in: %+v", in)
	}
	// debt_charge: changing to an income category flips the sign.
	ch := f.create(ledger.NewTransaction{Type: ledger.TypeDebtCharge, AmountMinor: 10, CategoryID: f.cats["food"], DebtID: b.ID})
	f.expectDebt("charged", b.ID, 100)
	ch = f.update(ch.ID, ledger.TransactionPatch{CategoryID: i64(f.cats["debt_forgiven"])})
	if *ch.DebtDeltaMinor != -10 {
		t.Fatalf("charge as income: %+v", ch)
	}
	f.expectDebt("forgiven", b.ID, 80)

	// Currencies.
	usd := f.account("Dollar", "cash", "USD", 0)
	_, _, err = f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeDebtOut, AmountMinor: 1, AccountID: usd.ID, DebtID: d.ID})
	expectErr(t, "wrong currency", err, access.ErrCurrencyMismatch)
	_, err = f.svc.UpdateTransaction(ctx, f.user, f.hh, loan, ledger.TransactionPatch{AccountID: &usd.ID, AmountMinor: i64(5)})
	expectErr(t, "move to a USD account", err, access.ErrCurrencyMismatch)
	du := f.newDebt(ledger.DebtCreate{Direction: ledger.DebtLent, Currency: "USD"})
	_, err = f.svc.UpdateTransaction(ctx, f.user, f.hh, ch.ID, ledger.TransactionPatch{DebtID: &du.ID})
	expectErr(t, "charge to a USD debt without an amount", err, access.ErrCurrencyMismatch)
	_, err = f.svc.CreateDebt(ctx, f.user, f.hh, ledger.DebtCreate{Direction: ledger.DebtLent, Currency: "EUR",
		Counterparty: &ledger.CounterpartyInput{Name: ptr("X")}, Initial: &ledger.DebtInitial{AmountMinor: 1, AccountID: f.cash}})
	expectErr(t, "initial in another currency", err, access.ErrCurrencyMismatch)

	// Shapes.
	for name, c := range map[string]struct {
		in    ledger.NewTransaction
		field string
	}{
		"no debt":               {ledger.NewTransaction{Type: ledger.TypeDebtOut, AmountMinor: 1, AccountID: f.cash}, "debtId"},
		"no account":            {ledger.NewTransaction{Type: ledger.TypeDebtIn, AmountMinor: 1, DebtID: d.ID}, "accountId"},
		"charge with account":   {ledger.NewTransaction{Type: ledger.TypeDebtCharge, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["food"], DebtID: d.ID}, "accountId"},
		"charge no category":    {ledger.NewTransaction{Type: ledger.TypeDebtCharge, AmountMinor: 1, DebtID: d.ID}, "categoryId"},
		"debt on expense":       {ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["food"], DebtID: d.ID}, "debtId"},
		"debt_out with to":      {ledger.NewTransaction{Type: ledger.TypeDebtOut, AmountMinor: 1, AccountID: f.cash, DebtID: d.ID, ToAccountID: usd.ID}, "toAccountId"},
		"internal on debt type": {ledger.NewTransaction{Type: ledger.TypeDebtOut, AmountMinor: 1, AccountID: f.cash, DebtID: d.ID, InternalDebt: "lend"}, "internalDebt"},
	} {
		_, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, c.in)
		expectInvalid(t, name, err, c.field, "")
	}
	other := newFixture(t, "UZS")
	od := other.newDebt(ledger.DebtCreate{Direction: ledger.DebtLent})
	_, _, err = f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeDebtOut, AmountMinor: 1, AccountID: f.cash, DebtID: od.ID})
	expectErr(t, "another household's debt", err, access.ErrNotFound)
	_, err = f.svc.UpdateTransaction(ctx, f.user, f.hh, loan, ledger.TransactionPatch{DebtID: &od.ID})
	expectErr(t, "move to another household's debt", err, access.ErrNotFound)

	// Validation of debts and counterparties.
	_, err = f.svc.CreateDebt(ctx, f.user, f.hh, ledger.DebtCreate{Direction: "given", Counterparty: &ledger.CounterpartyInput{Name: ptr("X")}})
	expectInvalid(t, "direction", err, "direction", httpx.ReasonInvalid)
	_, err = f.svc.CreateDebt(ctx, f.user, f.hh, ledger.DebtCreate{Direction: ledger.DebtLent})
	expectInvalid(t, "no counterparty", err, "counterpartyId", httpx.ReasonRequired)
	_, err = f.svc.CreateDebt(ctx, f.user, f.hh, ledger.DebtCreate{Direction: ledger.DebtLent, Counterparty: &ledger.CounterpartyInput{Name: ptr("X")}, PlanDay: i64(3)})
	expectInvalid(t, "plan day alone", err, "planAmountMinor", httpx.ReasonRequired)
	_, err = f.svc.CreateDebt(ctx, f.user, f.hh, ledger.DebtCreate{Direction: ledger.DebtLent, Counterparty: &ledger.CounterpartyInput{Name: ptr("X")}, PlanDay: i64(29), PlanAmountMinor: i64(1)})
	expectInvalid(t, "plan day 29", err, "planDay", access.ReasonOutOfRange)
	_, err = f.svc.CreateDebt(ctx, f.user, f.hh, ledger.DebtCreate{Direction: ledger.DebtLent, Counterparty: &ledger.CounterpartyInput{Name: ptr("X"), Phone: optional("12")}})
	expectInvalid(t, "inline counterparty phone", err, "counterparty.phone", httpx.ReasonInvalid)
	_, err = f.svc.CreateDebt(ctx, f.user, f.hh, ledger.DebtCreate{Direction: ledger.DebtLent, Counterparty: &ledger.CounterpartyInput{Name: ptr("X")},
		Initial: &ledger.DebtInitial{AmountMinor: 0, AccountID: f.cash}})
	expectInvalid(t, "initial amount", err, "initial.amountMinor", httpx.ReasonInvalid)
	cp := *d.CounterpartyID
	if _, err := f.svc.UpdateCounterparty(ctx, f.user, f.hh, cp, ledger.CounterpartyInput{Archived: ptr(true), Phone: null[string]()}); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.CreateDebt(ctx, f.user, f.hh, ledger.DebtCreate{Direction: ledger.DebtLent, CounterpartyID: cp})
	expectArchived(t, "archived counterparty", err, "counterpartyId")
	if l, _ := f.svc.ListCounterparties(ctx, f.user, f.hh, false); len(l) != 3 {
		t.Fatalf("active counterparties: %+v", l)
	}

	// Internal debts are not edited through UpdateDebt nor moved by debt types.
	m2 := f.addMember(0, "adult")
	a2 := f.ownedAccount("Bola", "UZS", &m2)
	own := f.ownedAccount("Mening", "UZS", &f.member)
	tr := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 5, AccountID: own.ID, ToAccountID: a2.ID, InternalDebt: ledger.InternalLend})
	_, err = f.svc.UpdateDebt(ctx, f.user, f.hh, *tr.DebtID, ledger.DebtPatch{Title: ptr("x")})
	expectInvalid(t, "update internal debt", err, "kind", access.ReasonNotAllowed)
	_, _, err = f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeDebtOut, AmountMinor: 1, AccountID: f.cash, DebtID: *tr.DebtID})
	expectInvalid(t, "debt_out on an internal debt", err, "debtId", access.ReasonNotAllowed)
}

func TestInternalDebts(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	wifeUser := newUser(t, f.st)
	wife := f.addMember(wifeUser, "adult") // wife > owner: the pair is (owner, wife); positive = wife owes owner
	wifeCard := f.ownedAccount("Xotin karta", "UZS", &wife)
	f.fund(f.cash, 1_000)
	f.fund(wifeCard.ID, 1_000)

	lend := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 100, AccountID: f.cash, ToAccountID: wifeCard.ID, InternalDebt: ledger.InternalLend, Purpose: "allowance"})
	if lend.DebtID == nil || *lend.DebtDeltaMinor != 100 || *lend.Purpose != "allowance" {
		t.Fatalf("lend: %+v", lend)
	}
	pair := *lend.DebtID
	d := f.debt(pair)
	if d.Kind != ledger.DebtInternal || *d.MemberAID != f.member || *d.MemberBID != wife || d.Direction != nil || d.BalanceMinor != 100 {
		t.Fatalf("pair: %+v", d)
	}
	f.expectBalances("lent", map[int64]int64{f.cash: 900, wifeCard.ID: 1_100})

	onBehalf := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 50, AccountID: f.cash, CategoryID: f.cats["food"], MemberID: &wife, InternalDebt: ledger.InternalLend})
	if *onBehalf.DebtID != pair || *onBehalf.DebtDeltaMinor != 50 {
		t.Fatalf("paid on behalf: %+v", onBehalf)
	}
	f.expectDebt("on behalf", pair, 150)

	repay := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 150, AccountID: wifeCard.ID, ToAccountID: f.cash, InternalDebt: ledger.InternalRepay})
	if *repay.DebtDeltaMinor != -150 {
		t.Fatalf("repay: %+v", repay)
	}
	f.expectDebt("netted to zero", pair, 0)
	if l, err := f.svc.ListDebts(ctx, f.user, f.hh, "open"); err != nil || len(l) != 1 || l[0].BalanceMinor != 0 {
		t.Fatalf("a zero pair is still listed: %+v %v", l, err)
	}
	flip := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 70, AccountID: wifeCard.ID, ToAccountID: f.cash, InternalDebt: ledger.InternalLend})
	if *flip.DebtID != pair || *flip.DebtDeltaMinor != -70 {
		t.Fatalf("flip: %+v", flip)
	}
	f.expectDebt("sign flipped: owner owes wife", pair, -70)
	f.expectBalances("after internal", map[int64]int64{f.cash: 1_070, wifeCard.ID: 880})
	if n := scalar(t, f.st, "SELECT count(*) FROM debts WHERE household_id = $1 AND kind = 'internal'", f.hh); n != 1 {
		t.Fatalf("internal pair rows: %d", n)
	}
	// Internal debts are neither expense nor income; the on-behalf expense is an expense.
	if s := f.summary(); len(s.Totals) != 1 || s.Totals[0].ExpenseMinor != 50 || s.Totals[0].IncomeMinor != 0 {
		t.Fatalf("summary: %+v", s)
	}

	// Refusals.
	usd := f.ownedAccount("Dollar", "USD", &f.member)
	_, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 1, AccountID: usd.ID, ToAccountID: wifeCard.ID, ToAmountMinor: i64(12_000), InternalDebt: ledger.InternalLend})
	expectErr(t, "cross-currency", err, access.ErrCurrencyMismatch)
	mine := f.ownedAccount("Karta", "UZS", &f.member)
	_, _, err = f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 1, AccountID: f.cash, ToAccountID: mine.ID, InternalDebt: ledger.InternalLend})
	expectInvalid(t, "same owner", err, "internalDebt", ledger.ReasonSameOwner)
	shared := f.ownedAccount("Umumiy", "UZS", nil)
	_, _, err = f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 1, AccountID: shared.ID, ToAccountID: wifeCard.ID, InternalDebt: ledger.InternalLend})
	expectInvalid(t, "shared account", err, "internalDebt", ledger.ReasonOwnerRequired)
	_, _, err = f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["food"], InternalDebt: ledger.InternalLend})
	expectInvalid(t, "expense for the payer themselves", err, "internalDebt", ledger.ReasonSameOwner)
	_, _, err = f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["food"], MemberID: &wife, InternalDebt: ledger.InternalRepay})
	expectInvalid(t, "expense repay", err, "internalDebt", httpx.ReasonInvalid)
	_, _, err = f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeIncome, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["salary"], InternalDebt: ledger.InternalLend})
	expectInvalid(t, "income", err, "internalDebt", access.ReasonNotAllowed)

	// Editing re-links: the amount, the destination (another pair), then unlink.
	edited := f.update(lend.ID, ledger.TransactionPatch{AmountMinor: i64(130)})
	if *edited.DebtDeltaMinor != 130 {
		t.Fatalf("edited amount: %+v", edited)
	}
	f.expectDebt("amount edited", pair, -40)
	kid := f.addMember(0, "child")
	kidCash := f.ownedAccount("Bola", "UZS", &kid)
	relinked := f.update(lend.ID, ledger.TransactionPatch{ToAccountID: &kidCash.ID})
	if *relinked.DebtID == pair || *relinked.DebtDeltaMinor != 130 {
		t.Fatalf("relinked: %+v", relinked)
	}
	f.expectDebt("old pair after relink", pair, -170)
	f.expectDebt("new pair", *relinked.DebtID, 130)
	unlinked := f.update(lend.ID, ledger.TransactionPatch{InternalDebt: null[string]()})
	if unlinked.DebtID != nil || unlinked.DebtDeltaMinor != nil {
		t.Fatalf("unlinked: %+v", unlinked)
	}
	f.expectDebt("unlinked", *relinked.DebtID, 0)
	linked := f.update(lend.ID, ledger.TransactionPatch{InternalDebt: optional(ledger.InternalLend)})
	if *linked.DebtID != *relinked.DebtID {
		t.Fatalf("linked again: %+v", linked)
	}
	_, err = f.svc.UpdateTransaction(ctx, f.user, f.hh, lend.ID, ledger.TransactionPatch{ToAccountID: &mine.ID})
	expectInvalid(t, "edit to the same owner", err, "internalDebt", ledger.ReasonSameOwner)
	// The expense: the member it was paid for is the debtor.
	exp := f.update(onBehalf.ID, ledger.TransactionPatch{MemberID: &kid})
	if *exp.DebtID != *relinked.DebtID {
		t.Fatalf("expense for the kid: %+v", exp)
	}
	f.expectDebt("kid owes", *relinked.DebtID, 180)
	f.expectDebt("wife pair without the expense", pair, -220)
	if err := f.svc.DeleteTransaction(ctx, f.user, f.hh, flip.ID); err != nil {
		t.Fatal(err)
	}
	f.expectDebt("flip deleted", pair, -150)
}

func TestInternalPairCreatedOnceUnderConcurrency(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	other := f.addMember(0, "adult")
	to := f.ownedAccount("Ikkinchi", "UZS", &other)
	const n = 8
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Go(func() {
			_, _, errs[i] = f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{
				Type: ledger.TypeTransfer, AmountMinor: 10, AccountID: f.cash, ToAccountID: to.ID, InternalDebt: ledger.InternalLend,
			})
		})
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("writer %d: %v", i, err)
		}
	}
	if c := scalar(t, f.st, "SELECT count(*) FROM debts WHERE household_id = $1 AND kind = 'internal'", f.hh); c != 1 {
		t.Fatalf("pair rows: %d", c)
	}
	id := scalar(t, f.st, "SELECT id FROM debts WHERE household_id = $1 AND kind = 'internal'", f.hh)
	f.expectDebt("concurrent", id, 10*n)
	f.expectBalances("concurrent", map[int64]int64{f.cash: -10 * n, to.ID: 10 * n})
}

func TestTransferFee(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	card := f.account("Karta", "card", "UZS", 0)
	tr := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 100_000, AccountID: f.cash, ToAccountID: card.ID, FeeMinor: 2_000, Purpose: "household"})
	if tr.Purpose == nil || *tr.Purpose != "household" || tr.AmountMinor != 100_000 {
		t.Fatalf("transfer: %+v", tr)
	}
	f.expectBalances("with fee", map[int64]int64{f.cash: -102_000, card.ID: 100_000})
	fee := scalar(t, f.st, "SELECT id FROM transactions WHERE related_id = $1", tr.ID)
	ft, err := f.svc.GetTransaction(ctx, f.user, f.hh, fee)
	if err != nil || ft.Type != ledger.TypeExpense || ft.AmountMinor != 2_000 || *ft.CategoryID != f.cats["fees"] || ft.Account() != f.cash || *ft.RelatedID != tr.ID {
		t.Fatalf("fee: %+v %v", ft, err)
	}
	if s := f.summary(); s.Totals[0].ExpenseMinor != 2_000 {
		t.Fatalf("summary: %+v", s)
	}
	if err := f.svc.DeleteTransaction(ctx, f.user, f.hh, tr.ID); err != nil {
		t.Fatal(err)
	}
	f.expectBalances("deleted", map[int64]int64{f.cash: 0, card.ID: 0})
	if n := scalar(t, f.st, "SELECT count(*) FROM transactions WHERE id IN ($1, $2)", tr.ID, fee); n != 0 {
		t.Fatalf("left: %d", n)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM audit_log WHERE action = 'transaction.delete' AND entity_id IN ($1, $2) AND before IS NOT NULL", tr.ID, fee); n != 2 {
		t.Fatalf("delete audit rows: %d", n)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM audit_log WHERE action = 'transaction.create' AND entity_id = $1 AND (after->'transaction'->>'relatedId')::bigint = $2", fee, tr.ID); n != 1 {
		t.Fatalf("fee create audit: %d", n)
	}
	for name, c := range map[string]struct {
		in    ledger.NewTransaction
		field string
	}{
		"fee on expense":     {ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["food"], FeeMinor: 1}, "feeMinor"},
		"negative fee":       {ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 1, AccountID: f.cash, ToAccountID: card.ID, FeeMinor: -1}, "feeMinor"},
		"purpose on expense": {ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["food"], Purpose: "gift"}, "purpose"},
		"unknown purpose":    {ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 1, AccountID: f.cash, ToAccountID: card.ID, Purpose: "bribe"}, "purpose"},
	} {
		_, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, c.in)
		expectInvalid(t, name, err, c.field, "")
	}
}

func TestConfirmation(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	wifeUser := newUser(t, f.st)
	wife := f.addMember(wifeUser, "adult")
	viewerUser := newUser(t, f.st)
	viewer := f.addMember(viewerUser, "viewer")
	kid := f.addMember(0, "child")
	wifeCard := f.ownedAccount("Xotin", "UZS", &wife)
	viewerCard := f.ownedAccount("Kuzatuvchi", "UZS", &viewer)
	kidCash := f.ownedAccount("Bola", "UZS", &kid)
	mine := f.ownedAccount("Karta", "UZS", &f.member)
	shared := f.ownedAccount("Umumiy", "UZS", nil)
	requests := func(txID int64) int64 {
		return scalar(t, f.st, "SELECT count(*) FROM notifications WHERE kind = 'confirm_request' AND (payload->>'transactionId')::bigint = $1", txID)
	}
	transfer := func(from, to int64, internal string) ledger.Transaction {
		return f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 10, AccountID: from, ToAccountID: to, InternalDebt: internal})
	}
	expectAsk := func(what string, tr ledger.Transaction, member int64) {
		t.Helper()
		if member == 0 {
			if tr.ConfirmStatus != ledger.ConfirmNone || tr.ConfirmMemberID != nil || requests(tr.ID) != 0 {
				t.Fatalf("%s: %s %v (%d requests)", what, tr.ConfirmStatus, tr.ConfirmMemberID, requests(tr.ID))
			}
			return
		}
		if tr.ConfirmStatus != ledger.ConfirmPending || tr.ConfirmMemberID == nil || *tr.ConfirmMemberID != member || requests(tr.ID) != 1 {
			t.Fatalf("%s: %s %v (%d requests), want pending for %d", what, tr.ConfirmStatus, tr.ConfirmMemberID, requests(tr.ID), member)
		}
	}

	toWife := transfer(f.cash, wifeCard.ID, "")
	expectAsk("another real member's account", toWife, wife)
	if uid := scalar(t, f.st, "SELECT user_id FROM notifications WHERE (payload->>'transactionId')::bigint = $1", toWife.ID); uid != wifeUser {
		t.Fatalf("request goes to user %d, want %d", uid, wifeUser)
	}
	expectAsk("virtual member's account", transfer(f.cash, kidCash.ID, ""), 0)
	expectAsk("own accounts", transfer(f.cash, mine.ID, ""), 0)
	expectAsk("shared account", transfer(f.cash, shared.ID, ""), 0)
	onBehalf := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 5, AccountID: f.cash, CategoryID: f.cats["food"], MemberID: &wife, InternalDebt: ledger.InternalLend})
	expectAsk("internal debt (expense)", onBehalf, wife)
	fromWife := transfer(wifeCard.ID, f.cash, ledger.InternalRepay)
	expectAsk("internal debt, the author receives: the sender is asked", fromWife, wife)
	expectAsk("plain transfer to the author", transfer(wifeCard.ID, mine.ID, ""), 0)

	// Decisions.
	_, err := f.svc.ConfirmTransaction(ctx, f.user, f.hh, toWife.ID, true)
	expectErr(t, "the author decides", err, access.ErrForbidden)
	_, err = f.svc.ConfirmTransaction(ctx, viewerUser, f.hh, toWife.ID, true)
	expectErr(t, "another member decides", err, access.ErrForbidden)
	ok, err := f.svc.ConfirmTransaction(ctx, wifeUser, f.hh, toWife.ID, true)
	if err != nil || ok.ConfirmStatus != ledger.ConfirmConfirmed {
		t.Fatalf("accept: %+v %v", ok, err)
	}
	_, err = f.svc.ConfirmTransaction(ctx, wifeUser, f.hh, toWife.ID, false)
	expectErr(t, "decide twice", err, access.ErrConflict)
	_, err = f.svc.ConfirmTransaction(ctx, wifeUser, f.hh, transfer(f.cash, mine.ID, "").ID, true)
	expectErr(t, "nothing to confirm", err, access.ErrForbidden)
	outsider := newFixture(t, "UZS")
	_, err = f.svc.ConfirmTransaction(ctx, outsider.user, f.hh, toWife.ID, true)
	expectErr(t, "outsider", err, access.ErrNotFound)

	// Reset on edit: the note keeps the decision, the amount does not.
	if tr := f.update(toWife.ID, ledger.TransactionPatch{Note: ptr("izoh")}); tr.ConfirmStatus != ledger.ConfirmConfirmed || requests(toWife.ID) != 1 {
		t.Fatalf("note edit: %+v", tr)
	}
	if tr := f.update(toWife.ID, ledger.TransactionPatch{AmountMinor: i64(11)}); tr.ConfirmStatus != ledger.ConfirmPending || requests(toWife.ID) != 2 {
		t.Fatalf("amount edit: %+v (%d requests)", tr, requests(toWife.ID))
	}
	// Moving it to an own account: nobody to ask.
	if tr := f.update(toWife.ID, ledger.TransactionPatch{ToAccountID: &mine.ID}); tr.ConfirmStatus != ledger.ConfirmNone || tr.ConfirmMemberID != nil {
		t.Fatalf("to own account: %+v", tr)
	}
	if tr := f.update(toWife.ID, ledger.TransactionPatch{ToAccountID: &wifeCard.ID}); tr.ConfirmStatus != ledger.ConfirmPending || requests(toWife.ID) != 3 {
		t.Fatalf("back to wife: %+v", tr)
	}
	// The member who would be asked edits it herself: confirmed.
	if tr, err := f.svc.UpdateTransaction(ctx, wifeUser, f.hh, toWife.ID, ledger.TransactionPatch{AmountMinor: i64(12)}); err != nil || tr.ConfirmStatus != ledger.ConfirmConfirmed {
		t.Fatalf("edited by the receiver: %+v %v", tr, err)
	}

	// Rejection notifies the author.
	no, err := f.svc.ConfirmTransaction(ctx, wifeUser, f.hh, onBehalf.ID, false)
	if err != nil || no.ConfirmStatus != ledger.ConfirmRejected {
		t.Fatalf("reject: %+v %v", no, err)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM notifications WHERE kind = 'confirm_rejected' AND user_id = $1 AND (payload->>'transactionId')::bigint = $2 AND (payload->>'rejectedByMemberId')::bigint = $3", f.user, onBehalf.ID, wife); n != 1 {
		t.Fatalf("rejection notifications: %d", n)
	}

	// A viewer named as the receiver decides (and sees only theirs with awaitingMe).
	toViewer := transfer(f.cash, viewerCard.ID, "")
	expectAsk("viewer's account", toViewer, viewer)
	page, err := f.svc.ListTransactions(ctx, viewerUser, f.hh, ledger.Filter{AwaitingMe: true})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != toViewer.ID {
		t.Fatalf("viewer awaitingMe: %+v %v", page.Items, err)
	}
	if tr, err := f.svc.ConfirmTransaction(ctx, viewerUser, f.hh, toViewer.ID, true); err != nil || tr.ConfirmStatus != ledger.ConfirmConfirmed {
		t.Fatalf("viewer decides: %+v %v", tr, err)
	}
	if page, _ := f.svc.ListTransactions(ctx, viewerUser, f.hh, ledger.Filter{AwaitingMe: true}); len(page.Items) != 0 {
		t.Fatalf("viewer awaiting after decision: %+v", page.Items)
	}
	page, err = f.svc.ListTransactions(ctx, wifeUser, f.hh, ledger.Filter{AwaitingMe: true})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != fromWife.ID {
		t.Fatalf("wife awaitingMe: %+v %v", page.Items, err)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM audit_log WHERE action = 'transaction.confirm' AND household_id = $1", f.hh); n != 3 {
		t.Fatalf("confirm audit rows: %d", n)
	}
}

func TestDebtAndCounterpartyLimits(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	if _, err := f.st.Pool.Exec(ctx, `INSERT INTO counterparties (household_id, name) SELECT $1, 'K' || g FROM generate_series(1, 299) g`, f.hh); err != nil {
		t.Fatal(err)
	}
	cp, err := f.svc.CreateCounterparty(ctx, f.user, f.hh, ledger.CounterpartyInput{Name: ptr("300-chi")})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.CreateCounterparty(ctx, f.user, f.hh, ledger.CounterpartyInput{Name: ptr("301-chi")})
	expectErr(t, "301st counterparty", err, access.ErrLimitReached)
	var he *httpx.Error
	if !errors.As(access.HTTP(err), &he) || he.Status != 409 || he.Message != "Xonadonda koʻpi bilan 300 ta kontragent boʻlishi mumkin" {
		t.Fatalf("HTTP mapping: %+v", he)
	}
	_, err = f.svc.CreateDebt(ctx, f.user, f.hh, ledger.DebtCreate{Direction: ledger.DebtLent, Counterparty: &ledger.CounterpartyInput{Name: ptr("X")}})
	expectErr(t, "inline counterparty over the limit", err, access.ErrLimitReached)

	if _, err := f.st.Pool.Exec(ctx, `INSERT INTO debts (household_id, kind, direction, counterparty_id, member_id, currency, created_by)
		SELECT $1, 'external', 'lent', $2, $3, 'UZS', $3 FROM generate_series(1, 299)`, f.hh, cp.ID, f.member); err != nil {
		t.Fatal(err)
	}
	f.newDebt(ledger.DebtCreate{Direction: ledger.DebtLent, CounterpartyID: cp.ID})
	_, err = f.svc.CreateDebt(ctx, f.user, f.hh, ledger.DebtCreate{Direction: ledger.DebtLent, CounterpartyID: cp.ID})
	expectErr(t, "301st debt", err, access.ErrLimitReached)
	// Internal pairs do not count: the first transfer between two members
	// still works with 300 open external debts.
	other := f.addMember(0, "adult")
	to := f.ownedAccount("Ikkinchi", "UZS", &other)
	if _, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 1, AccountID: f.cash, ToAccountID: to.ID, InternalDebt: ledger.InternalLend}); err != nil {
		t.Fatalf("first internal pair at the limit: %v", err)
	}
	// Closed debts do not count: closing one makes room for a new one, and
	// reopening it is then over the limit.
	ids := []int64{
		scalar(t, f.st, "SELECT min(id) FROM debts WHERE household_id = $1 AND kind = 'external'", f.hh),
		scalar(t, f.st, "SELECT min(id) + 1 FROM debts WHERE household_id = $1 AND kind = 'external'", f.hh),
	}
	for _, id := range ids {
		if _, err := f.svc.UpdateDebt(ctx, f.user, f.hh, id, ledger.DebtPatch{Closed: ptr(true)}); err != nil {
			t.Fatal(err)
		}
	}
	f.newDebt(ledger.DebtCreate{Direction: ledger.DebtLent, CounterpartyID: cp.ID})
	if _, err := f.svc.UpdateDebt(ctx, f.user, f.hh, ids[0], ledger.DebtPatch{Closed: ptr(false)}); err != nil {
		t.Fatalf("reopen with room: %v", err)
	}
	_, err = f.svc.UpdateDebt(ctx, f.user, f.hh, ids[1], ledger.DebtPatch{Closed: ptr(false)})
	expectErr(t, "reopen over the limit", err, access.ErrLimitReached)
	// Many closed debts never block a new one.
	if _, err := f.st.Pool.Exec(ctx, `UPDATE debts SET closed_at = now() WHERE household_id = $1 AND kind = 'external'`, f.hh); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.Pool.Exec(ctx, `INSERT INTO debts (household_id, kind, direction, counterparty_id, member_id, currency, created_by, closed_at)
		SELECT $1, 'external', 'lent', $2, $3, 'UZS', $3, now() FROM generate_series(1, 400)`, f.hh, cp.ID, f.member); err != nil {
		t.Fatal(err)
	}
	f.newDebt(ledger.DebtCreate{Direction: ledger.DebtLent, CounterpartyID: cp.ID})
}

func TestDebtRolesAndBalanceBounds(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	d := f.newDebt(ledger.DebtCreate{Direction: ledger.DebtBorrowed})
	for role, can := range map[string]bool{"adult": true, "proxy": true, "viewer": false, "child": false} {
		u := newUser(t, f.st)
		f.addMember(u, role)
		_, _, err := f.svc.CreateTransaction(ctx, u, f.hh, ledger.NewTransaction{Type: ledger.TypeDebtIn, AmountMinor: 1, AccountID: f.cash, DebtID: d.ID})
		_, err2 := f.svc.CreateDebt(ctx, u, f.hh, ledger.DebtCreate{Direction: ledger.DebtLent, CounterpartyID: *d.CounterpartyID})
		_, err3 := f.svc.GetDebt(ctx, u, f.hh, d.ID)
		switch {
		case can && (err != nil || err2 != nil || err3 != nil):
			t.Fatalf("%s: %v %v %v", role, err, err2, err3)
		case !can && (!errors.Is(err, access.ErrForbidden) || !errors.Is(err2, access.ErrForbidden)):
			t.Fatalf("%s writes: %v %v", role, err, err2)
		case role == "viewer" && err3 != nil, role == "child" && !errors.Is(err3, access.ErrForbidden):
			t.Fatalf("%s reads: %v", role, err3)
		}
	}
	// Account balance bounds apply to debt movements.
	big := ledger.MaxAmountMinor
	for range 899 {
		if _, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeDebtIn, AmountMinor: big, AccountID: f.cash, DebtID: d.ID}); err != nil {
			t.Fatal(err)
		}
	}
	_, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeDebtIn, AmountMinor: big, AccountID: f.cash, DebtID: d.ID})
	expectInvalid(t, "account balance bound", err, "amountMinor", access.ReasonOutOfRange)
}
