package planning_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
)

// budgetData records November 2026 (Asia/Tashkent) spending:
//
//	food UZS:   3000 (Nov 1 00:30 local = Oct 31 UTC) + 2000 (bread, a child)
//	            + 1500 (debt_charge on credit) + 800 (Nov 30 23:59:59) = 7300
//	transport:  500
//	USD food:   700
//	excluded:   999 food on Oct 31 23:59 local, 400 food on Dec 1 00:00 local,
//	            a 5000 transfer, a 50000 salary, a 100 debt repayment (debt_out)
func budgetData(f *fx) {
	f.expense(3000, f.cash, f.food, at(2026, 11, 1, 0, 30, 0))
	f.expense(999, f.cash, f.food, at(2026, 10, 31, 23, 59, 0))
	f.expense(2000, f.cash, f.bread, at(2026, 11, 10, 9, 0, 0))
	debt := f.shopDebt()
	f.tx(ledger.NewTransaction{Type: ledger.TypeDebtCharge, AmountMinor: 1500, CategoryID: f.food, DebtID: debt}, at(2026, 11, 12, 18, 0, 0))
	f.tx(ledger.NewTransaction{Type: ledger.TypeDebtOut, AmountMinor: 100, AccountID: f.cash, DebtID: debt}, at(2026, 11, 13, 18, 0, 0))
	f.expense(800, f.cash, f.food, at(2026, 11, 30, 23, 59, 59))
	f.expense(400, f.cash, f.food, at(2026, 12, 1, 0, 0, 0))
	f.expense(500, f.cash, f.transport, at(2026, 11, 5, 8, 0, 0))
	f.expense(700, f.card, f.food, at(2026, 11, 6, 8, 0, 0))
	f.transfer(5000, f.cash, f.cash2, at(2026, 11, 7, 8, 0, 0))
	f.income(50000, f.cash, f.salary, at(2026, 11, 8, 8, 0, 0))
}

func (f *fx) budget(category *int64, currency string, amount int64) planning.Budget {
	f.t.Helper()
	b, err := f.svc.CreateBudget(context.Background(), f.ownerUser, f.hh, planning.BudgetCreate{CategoryID: category, Currency: currency, AmountMinor: &amount})
	if err != nil {
		f.t.Fatalf("budget %v %s: %v", category, currency, err)
	}
	return b
}

func byID(list []planning.Budget) map[int64]planning.Budget {
	out := map[int64]planning.Budget{}
	for _, b := range list {
		out[b.ID] = b
	}
	return out
}

func TestBudgetSpending(t *testing.T) {
	f := newFx(t)
	budgetData(f)
	ctx := context.Background()
	food := f.budget(&f.food, "", 10000)
	bread := f.budget(&f.bread, "UZS", 5000)
	transport := f.budget(&f.transport, "", 400)
	general := f.budget(nil, "", 20000)
	usd := f.budget(nil, "USD", 1000)
	usdFood := f.budget(&f.food, "USD", 600)

	month, list, err := f.svc.ListBudgets(ctx, f.viewerUser, f.hh, nil)
	if err != nil {
		t.Fatal(err)
	}
	if month != "2026-11" || len(list) != 6 {
		t.Fatalf("month %s, %d budgets", month, len(list))
	}
	if list[0].CategoryID != nil {
		t.Fatalf("general limits first: %+v", list[0])
	}
	got := byID(list)
	check := func(name string, b planning.Budget, spent, remaining int64, percent int, safe *int64) {
		t.Helper()
		g := got[b.ID]
		if g.SpentMinor != spent || g.RemainingMinor != remaining || g.Percent != percent {
			t.Fatalf("%s: spent %d remaining %d percent %d, want %d %d %d", name, g.SpentMinor, g.RemainingMinor, g.Percent, spent, remaining, percent)
		}
		if (g.SafeToSpendTodayMinor == nil) != (safe == nil) || (safe != nil && *g.SafeToSpendTodayMinor != *safe) {
			t.Fatalf("%s: safe %v, want %v", name, g.SafeToSpendTodayMinor, safe)
		}
	}
	check("food", food, 7300, 2700, 73, nil)
	check("bread", bread, 2000, 3000, 40, nil)
	check("transport", transport, 500, -100, 125, nil)
	// Nov 15: 16 days left (today included): 12200 / 16 = 762.
	check("general", general, 7800, 12200, 39, ptr(int64(762)))
	check("usd", usd, 700, 300, 70, ptr(int64(18))) // 300 / 16
	check("usd food", usdFood, 700, -100, 116, nil)

	// A past month: October's 999, no safe-to-spend.
	oct := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	month, list, err = f.svc.ListBudgets(ctx, f.ownerUser, f.hh, &oct)
	if err != nil || month != "2026-10" {
		t.Fatal(month, err)
	}
	got = byID(list)
	check("general in October", general, 999, 20000-999, 4, nil)
	check("food in October", food, 999, 10000-999, 9, nil)
	// December: the 400 at midnight.
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	_, list, _ = f.svc.ListBudgets(ctx, f.ownerUser, f.hh, &dec)
	got = byID(list)
	check("food in December", food, 400, 9600, 4, nil)

	// Safe to spend on the first and the last day of the month.
	f.now = at(2026, 11, 1, 0, 0, 1)
	_, list, _ = f.svc.ListBudgets(ctx, f.ownerUser, f.hh, nil)
	got = byID(list)
	check("general on the 1st", general, 7800, 12200, 39, ptr(int64(12200/30)))
	f.now = at(2026, 11, 30, 23, 0, 0)
	_, list, _ = f.svc.ListBudgets(ctx, f.ownerUser, f.hh, nil)
	got = byID(list)
	check("general on the 30th", general, 7800, 12200, 39, ptr(int64(12200)))

	// Overspent: safe to spend is 0.
	f.now = at(2026, 11, 20, 12, 0, 0)
	if _, err := f.svc.UpdateBudget(ctx, f.ownerUser, f.hh, general.ID, planning.BudgetPatch{AmountMinor: ptr(int64(7000))}); err != nil {
		t.Fatal(err)
	}
	b, err := f.svc.BudgetStatus(ctx, f.ownerUser, f.hh, general.ID)
	if err != nil || b.RemainingMinor != -800 || b.Percent != 111 || b.SafeToSpendTodayMinor == nil || *b.SafeToSpendTodayMinor != 0 {
		t.Fatalf("overspent: %+v %v", b, err)
	}
}

func TestBudgetRules(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	food := f.budget(&f.food, "", 10000)
	amount := int64(5)
	create := func(in planning.BudgetCreate) error {
		if in.AmountMinor == nil {
			in.AmountMinor = &amount
		}
		_, err := f.svc.CreateBudget(ctx, f.ownerUser, f.hh, in)
		return err
	}
	if err := create(planning.BudgetCreate{CategoryID: &f.food}); !errors.Is(err, access.ErrConflict) {
		t.Fatalf("second food UZS budget: %v", err)
	}
	if err := create(planning.BudgetCreate{CategoryID: &f.food, Currency: "EUR"}); err != nil {
		t.Fatalf("food EUR: %v", err)
	}
	if err := create(planning.BudgetCreate{}); err != nil {
		t.Fatalf("general: %v", err)
	}
	if err := create(planning.BudgetCreate{Currency: "UZS"}); !errors.Is(err, access.ErrConflict) {
		t.Fatalf("second general: %v", err)
	}
	var ve *access.ValidationError
	if err := create(planning.BudgetCreate{CategoryID: &f.salary}); !errors.As(err, &ve) || ve.Fields["categoryId"] != planning.ReasonKindMismatch {
		t.Fatalf("income category: %v", err)
	}
	for _, in := range []planning.BudgetCreate{
		{AmountMinor: ptr(int64(0))}, {AmountMinor: ptr(ledger.MaxAmountMinor + 1)}, {AlertPercent: ptr(49)}, {AlertPercent: ptr(100)}, {Currency: "usd"},
	} {
		if err := create(in); !errors.As(err, &ve) {
			t.Fatalf("%+v: %v", in, err)
		}
	}
	if _, err := f.svc.CreateBudget(ctx, f.ownerUser, f.hh, planning.BudgetCreate{}); !errors.As(err, &ve) || ve.Fields["amountMinor"] != "required" {
		t.Fatalf("no amount: %v", err)
	}
	other := newFx(t)
	if err := create(planning.BudgetCreate{CategoryID: &other.food}); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("foreign category: %v", err)
	}
	if _, err := f.svc.CreateBudget(ctx, f.viewerUser, f.hh, planning.BudgetCreate{AmountMinor: &amount, Currency: "RUB"}); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("viewer: %v", err)
	}
	if _, err := f.svc.UpdateBudget(ctx, other.ownerUser, other.hh, food.ID, planning.BudgetPatch{AmountMinor: &amount}); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("foreign budget: %v", err)
	}

	// Archive, then re-create; restoring the archived one now conflicts.
	arch, err := f.svc.UpdateBudget(ctx, f.ownerUser, f.hh, food.ID, planning.BudgetPatch{Archived: ptr(true), AlertPercent: ptr(90)})
	if err != nil || !arch.Archived || arch.AlertPercent != 90 {
		t.Fatalf("archive: %+v %v", arch, err)
	}
	_, list, _ := f.svc.ListBudgets(ctx, f.ownerUser, f.hh, nil)
	for _, b := range list {
		if b.ID == food.ID {
			t.Fatal("archived budget listed")
		}
	}
	again := f.budget(&f.food, "UZS", 20000)
	if _, err := f.svc.UpdateBudget(ctx, f.ownerUser, f.hh, food.ID, planning.BudgetPatch{Archived: ptr(false)}); !errors.Is(err, access.ErrConflict) {
		t.Fatalf("restore over an active one: %v", err)
	}
	if _, err := f.svc.UpdateBudget(ctx, f.ownerUser, f.hh, again.ID, planning.BudgetPatch{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if b, err := f.svc.UpdateBudget(ctx, f.ownerUser, f.hh, food.ID, planning.BudgetPatch{Archived: ptr(false)}); err != nil || b.Archived {
		t.Fatalf("restore: %+v %v", b, err)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM audit_log WHERE household_id = $1 AND action LIKE 'budget.%'", f.hh); n < 6 {
		t.Fatalf("audit rows: %d", n)
	}
}

func TestBudgetLimit(t *testing.T) {
	f := newFx(t)
	exec(t, f.st, `INSERT INTO budgets (household_id, currency, amount_minor, created_by)
		SELECT $1, 'X' || chr(65 + i / 26) || chr(65 + i % 26), 1, $2 FROM generate_series(0, 99) i`, f.hh, f.owner)
	amount := int64(1)
	_, err := f.svc.CreateBudget(context.Background(), f.ownerUser, f.hh, planning.BudgetCreate{AmountMinor: &amount})
	var le *access.LimitError
	if !errors.As(err, &le) || le.Kind != "budgets" {
		t.Fatalf("101st budget: %v", err)
	}
	exec(t, f.st, "UPDATE budgets SET archived_at = now() WHERE household_id = $1 AND currency = 'XAA'", f.hh)
	if _, err := f.svc.CreateBudget(context.Background(), f.ownerUser, f.hh, planning.BudgetCreate{AmountMinor: &amount}); err != nil {
		t.Fatalf("after archiving one: %v", err)
	}
}
