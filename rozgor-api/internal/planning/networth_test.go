package planning_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
)

func (f *fx) netWorth(user int64, months int) planning.NetWorth {
	f.t.Helper()
	got, err := f.svc.NetWorth(context.Background(), user, f.hh, months)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

// worthPos is a position from its byType, receivable and payable.
func worthPos(cur string, t planning.NetWorthByType, receivable, payable int64) planning.NetWorthPosition {
	accounts := t.Cash + t.Card + t.Deposit + t.Ewallet + t.Other
	return planning.NetWorthPosition{
		Currency: cur, NetMinor: accounts + receivable - payable, AccountsMinor: accounts,
		ReceivableMinor: receivable, PayableMinor: payable, ByType: t,
	}
}

// Every kind of movement, seen on 15 November 2026 over three months.
func TestNetWorthLedger(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	// Rates are shared by the package's tests: only this one stores any.
	exec(t, f.st, `INSERT INTO exchange_rates (rate_on, currency, uzs_per_unit) VALUES
		('2026-10-28', 'USD', 12700.5), ('2026-10-28', 'EUR', 13800), ('2026-11-14', 'USD', 12750.1234), ('2026-11-16', 'USD', 99999)`)

	// Before the window: money and an old loan (debt_opening: no money moves,
	// what we are owed grows).
	f.income(1_000_000, f.cash, f.salary, at(2026, 8, 10, 12, 0, 0))
	opened := at(2026, 8, 20, 12, 0, 0)
	if _, err := f.led.CreateDebt(ctx, f.ownerUser, f.hh, ledger.DebtCreate{
		Direction: ledger.DebtLent, Counterparty: &ledger.CounterpartyInput{Name: ptr("Akmal")}, Title: "Eski qarz",
		Initial: &ledger.DebtInitial{AmountMinor: 70_000, OccurredAt: &opened},
	}); err != nil {
		t.Fatal(err)
	}

	// September: an expense at 23:30 on its last day (Tashkent) is still
	// September; a transfer between two soʻm accounts changes nothing; an
	// account archived later still counts.
	f.expense(200_000, f.cash, f.food, at(2026, 9, 30, 23, 30, 0))
	f.transfer(300_000, f.cash, f.cash2, at(2026, 9, 5, 12, 0, 0))
	old, err := f.led.CreateAccount(ctx, f.ownerUser, f.hh, ledger.AccountCreate{Name: "Eski hamyon", Type: "ewallet"})
	if err != nil {
		t.Fatal(err)
	}
	f.income(60_000, old.ID, f.salary, at(2026, 9, 15, 12, 0, 0))
	if _, err := f.led.UpdateAccount(ctx, f.ownerUser, f.hh, old.ID, ledger.AccountPatch{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}

	// October: 00:30 on its first day is October; soʻm into dollars (the
	// trading legs are no one's money); lending moves cash to what we are owed.
	f.expense(10_000, f.cash, f.food, at(2026, 10, 1, 0, 30, 0))
	f.tx(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 130_000, AccountID: f.cash, ToAccountID: f.card, ToAmountMinor: ptr(int64(10_00))},
		at(2026, 10, 10, 12, 0, 0))
	lentOn := at(2026, 10, 12, 12, 0, 0)
	lent, err := f.led.CreateDebt(ctx, f.ownerUser, f.hh, ledger.DebtCreate{
		Direction: ledger.DebtLent, Counterparty: &ledger.CounterpartyInput{Name: ptr("Bobur")}, Title: "Qarz",
		Initial: &ledger.DebtInitial{AmountMinor: 50_000, AccountID: f.cash, OccurredAt: &lentOn},
	})
	if err != nil {
		t.Fatal(err)
	}

	// November, through today: part of the loan comes back (no change); a
	// purchase on credit (debt_charge) is spent; a child's wallet is the
	// household's; a sealed secret expense is an expense like any other;
	// tomorrow's expense is in no point.
	f.tx(ledger.NewTransaction{Type: ledger.TypeDebtIn, AmountMinor: 20_000, AccountID: f.cash, DebtID: lent.ID}, at(2026, 11, 3, 12, 0, 0))
	shop := f.shopDebt()
	f.tx(ledger.NewTransaction{Type: ledger.TypeDebtCharge, AmountMinor: 40_000, CategoryID: f.food, DebtID: shop}, at(2026, 11, 5, 12, 0, 0))
	kidUser := scalar(t, f.st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'Bola') RETURNING id", tgSeq.Add(1))
	kid := scalar(t, f.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'child', 'Bola') RETURNING id", f.hh, kidUser)
	exec(t, f.st, "SELECT seed_member_defaults($1, $2)", f.hh, kid)
	wallet := scalar(t, f.st, "SELECT id FROM accounts WHERE household_id = $1 AND owner_member_id = $2", f.hh, kid)
	f.transfer(15_000, f.cash, wallet, at(2026, 11, 7, 12, 0, 0))
	until := time.Date(2027, 12, 1, 0, 0, 0, 0, time.UTC) // after the ledger clock's today
	f.tx(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 25_000, AccountID: f.cash, CategoryID: f.food, SecretUntil: &until},
		at(2026, 11, 10, 12, 0, 0))
	f.expense(999_000, f.cash, f.food, at(2026, 11, 16, 0, 0, 0))

	sep := worthPos("UZS", planning.NetWorthByType{Cash: 500_000, Deposit: 300_000, Ewallet: 60_000}, 70_000, 0)
	oct := worthPos("UZS", planning.NetWorthByType{Cash: 310_000, Deposit: 300_000, Ewallet: 60_000}, 120_000, 0)
	nov := worthPos("UZS", planning.NetWorthByType{Cash: 305_000, Deposit: 300_000, Ewallet: 60_000}, 100_000, 40_000)
	dollars := worthPos("USD", planning.NetWorthByType{Card: 10_00}, 0, 0)
	octRates, novRates := "2026-10-28", "2026-11-14"
	want := planning.NetWorth{AsOf: "2026-11-15", Currencies: []string{"UZS", "USD"}, Months: []planning.NetWorthMonth{
		{Month: "2026-09", Date: "2026-09-30", Complete: true, Rates: map[string]string{},
			Positions: []planning.NetWorthPosition{sep, worthPos("USD", planning.NetWorthByType{}, 0, 0)}},
		{Month: "2026-10", Date: "2026-10-31", Complete: true, RatesDate: &octRates, Rates: map[string]string{"USD": "12700.5000"},
			Positions: []planning.NetWorthPosition{oct, dollars}},
		{Month: "2026-11", Date: "2026-11-15", Complete: false, RatesDate: &novRates, Rates: map[string]string{"USD": "12750.1234"},
			Positions: []planning.NetWorthPosition{nov, dollars}},
	}}
	got := f.netWorth(f.ownerUser, 3)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("net worth:\n got %+v\nwant %+v", got, want)
	}
	if sep.NetMinor != 930_000 || oct.NetMinor != 790_000 || nov.NetMinor != 725_000 {
		t.Fatalf("the expected nets moved: %d %d %d", sep.NetMinor, oct.NetMinor, nov.NetMinor)
	}

	// The current point is the accounts' and debts' balances without
	// tomorrow's expense.
	accs, err := f.led.ListAccounts(ctx, f.ownerUser, f.hh, true)
	if err != nil {
		t.Fatal(err)
	}
	var uzs int64
	for _, a := range accs {
		if a.Currency == "UZS" {
			uzs += a.BalanceMinor
		}
	}
	if uzs+999_000 != nov.AccountsMinor {
		t.Fatalf("balances %d, current point %d", uzs, nov.AccountsMinor)
	}

	// The whole history inside the window: nothing before it, the same points
	// at its end; the months before the first money are zero.
	long := f.netWorth(f.ownerUser, 24)
	if len(long.Months) != 24 || long.Months[0].Month != "2024-12" || !reflect.DeepEqual(long.Months[21:], want.Months) ||
		!reflect.DeepEqual(long.Currencies, want.Currencies) {
		t.Fatalf("24 months: %+v", long)
	}
	aug := long.Months[20]
	if aug.Month != "2026-08" || aug.RatesDate != nil || !reflect.DeepEqual(aug.Positions[0], worthPos("UZS", planning.NetWorthByType{Cash: 1_000_000}, 70_000, 0)) {
		t.Fatalf("August: %+v", aug)
	}
	if jul := long.Months[19]; !reflect.DeepEqual(jul.Positions, []planning.NetWorthPosition{worthPos("UZS", planning.NetWorthByType{}, 0, 0), worthPos("USD", planning.NetWorthByType{}, 0, 0)}) {
		t.Fatalf("July: %+v", jul)
	}

	// One month: the history before it is all of the past.
	if one := f.netWorth(f.ownerUser, 1); !reflect.DeepEqual(one.Months, want.Months[2:]) {
		t.Fatalf("one month: %+v", one)
	}
}

// The current point is today's end in the household's zone: a transaction
// at 23:59 today is in it, one at 00:00 tomorrow is not; a past month's ends
// at its last midnight.
func TestNetWorthDayEdges(t *testing.T) {
	f := newFx(t)
	f.now = at(2026, 12, 1, 0, 5, 0) // just after midnight: November is over
	f.income(1_000, f.cash, f.salary, at(2026, 11, 30, 23, 59, 59))
	f.income(200, f.cash, f.salary, at(2026, 12, 1, 0, 0, 0))
	f.income(30, f.cash, f.salary, at(2026, 12, 1, 23, 59, 59))
	f.income(4, f.cash, f.salary, at(2026, 12, 2, 0, 0, 0))
	got := f.netWorth(f.ownerUser, 2)
	if got.AsOf != "2026-12-01" || got.Months[0].Date != "2026-11-30" || got.Months[1].Date != "2026-12-01" ||
		got.Months[0].Positions[0].NetMinor != 1_000 || got.Months[1].Positions[0].NetMinor != 1_230 {
		t.Fatalf("edges: %+v", got)
	}
	// No currency at all: empty lists, every month still there.
	e := newFx(t)
	if empty := e.netWorth(e.ownerUser, 3); empty.Currencies == nil || len(empty.Currencies) != 0 || len(empty.Months) != 3 ||
		empty.Months[2].Positions == nil || len(empty.Months[2].Positions) != 0 {
		t.Fatalf("empty: %+v", empty)
	}
}

// Who may read it: the ledger's readers; a child is refused, another
// household's member sees nothing; months beyond 1 … 24 is out_of_range.
func TestNetWorthAccess(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	f.income(10_000, f.cash, f.salary, at(2026, 10, 1, 12, 0, 0))
	if got := f.netWorth(f.viewerUser, 12); len(got.Currencies) != 1 || len(got.Months) != 12 {
		t.Fatalf("viewer: %+v", got)
	}
	exec(t, f.st, "UPDATE memberships SET role = 'proxy' WHERE id = $1", f.viewer)
	if got := f.netWorth(f.viewerUser, 2); got.Months[1].Positions[0].NetMinor != 10_000 {
		t.Fatalf("proxy: %+v", got)
	}
	exec(t, f.st, "UPDATE memberships SET role = 'child' WHERE id = $1", f.viewer)
	if _, err := f.svc.NetWorth(ctx, f.viewerUser, f.hh, 12); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("child: %v", err)
	}
	other := newFx(t)
	if _, err := f.svc.NetWorth(ctx, other.ownerUser, f.hh, 12); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("another household: %v", err)
	}
	var ve *access.ValidationError
	for _, n := range []int{0, 25, -3} {
		if _, err := f.svc.NetWorth(ctx, f.ownerUser, f.hh, n); !errors.As(err, &ve) || ve.Fields["months"] != access.ReasonOutOfRange {
			t.Fatalf("%d months: %v", n, err)
		}
	}
}
