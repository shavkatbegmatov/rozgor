package planning_test

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
)

func (f *fx) year(user int64, year int) planning.YearSummary {
	f.t.Helper()
	got, err := f.svc.Year(context.Background(), user, f.hh, year)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

// yearMonths is the 12 months of year with the given non-zero ones
// ("MM" → expense, income).
func yearMonths(year int, set map[int][2]int64) []planning.YearMonth {
	out := make([]planning.YearMonth, 12)
	for i := range out {
		out[i] = planning.YearMonth{Month: time.Date(year, time.Month(i+1), 1, 0, 0, 0, 0, time.UTC).Format("2006-01")}
		if v, ok := set[i+1]; ok {
			out[i].ExpenseMinor, out[i].IncomeMinor = v[0], v[1]
		}
	}
	return out
}

// 2025 seen on 15 November 2026: the whole year against the whole of 2024.
func TestYearPastYear(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	gifts := f.cat("gifts")
	// 1 January 00:30 in Tashkent is still 2024 in UTC: the year is the household's.
	jan := f.expense(100_000, f.cash, f.food, at(2025, 1, 1, 0, 30, 0))
	f.income(1_000_000, f.cash, f.salary, at(2025, 2, 5, 12, 0, 0))
	bread := f.tx(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 50_000, AccountID: f.cash, CategoryID: f.bread, Note: "non va sut"}, at(2025, 3, 10, 12, 0, 0))
	bus := f.tx(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 30_000, AccountID: f.cash, CategoryID: f.transport, MemberID: &f.viewer}, at(2025, 3, 15, 12, 0, 0))
	f.transfer(250_000, f.cash, f.cash2, at(2025, 4, 1, 12, 0, 0)) // no category leg: nowhere
	until := time.Date(2027, 12, 1, 0, 0, 0, 0, time.UTC)          // after the ledger clock's today
	bike := f.tx(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 500_000, AccountID: f.cash, CategoryID: gifts, Note: "velosiped", SecretUntil: &until}, at(2025, 5, 1, 12, 0, 0))
	usd := f.expense(40_00, f.card, f.food, at(2025, 6, 1, 12, 0, 0))
	f.income(30_00, f.card, f.salary, at(2025, 6, 2, 12, 0, 0))
	// The year before.
	f.expense(7_000, f.cash, f.transport, at(2024, 12, 31, 23, 30, 0))
	f.expense(80_000, f.cash, f.food, at(2024, 7, 1, 12, 0, 0))
	f.income(900_000, f.cash, f.salary, at(2024, 4, 1, 12, 0, 0))
	f.expense(5_00, f.card, f.food, at(2024, 3, 1, 12, 0, 0))
	// The year after.
	f.expense(9_000_000, f.cash, f.food, at(2026, 1, 1, 0, 30, 0))

	saved, lost := 32, -33 // (1 000 000 − 680 000) %; (30 − 40) / 30, truncated toward zero
	uzs := planning.YearCurrency{
		Currency: "UZS", ExpenseMinor: 680_000, IncomeMinor: 1_000_000, SavedMinor: 320_000, SavedPercent: &saved,
		PrevExpenseMinor: 87_000, PrevIncomeMinor: 900_000,
		Months: yearMonths(2025, map[int][2]int64{1: {100_000, 0}, 2: {0, 1_000_000}, 3: {80_000, 0}, 5: {500_000, 0}}),
		Categories: []planning.YearCategory{
			{CategoryID: f.food, AmountMinor: 150_000, Percent: 22, PrevAmountMinor: 80_000, Count: 2}, // bread is food
			{CategoryID: f.transport, AmountMinor: 30_000, Percent: 4, PrevAmountMinor: 7_000, Count: 1},
		},
		Biggest: []planning.YearExpense{
			{TransactionID: jan.ID, OccurredAt: at(2025, 1, 1, 0, 30, 0).UTC(), AmountMinor: 100_000, CategoryID: f.food, MemberID: f.owner},
			{TransactionID: bread.ID, OccurredAt: at(2025, 3, 10, 12, 0, 0).UTC(), AmountMinor: 50_000, CategoryID: f.bread, MemberID: f.owner, Note: ptr("non va sut")},
			{TransactionID: bus.ID, OccurredAt: at(2025, 3, 15, 12, 0, 0).UTC(), AmountMinor: 30_000, CategoryID: f.transport, MemberID: f.viewer},
		},
		Members: []planning.YearMember{
			{MemberID: f.owner, ExpenseMinor: 650_000, IncomeMinor: 1_000_000}, // the sealed expense is still the owner's
			{MemberID: f.viewer, ExpenseMinor: 30_000},
		},
	}
	dollars := planning.YearCurrency{
		Currency: "USD", ExpenseMinor: 40_00, IncomeMinor: 30_00, SavedMinor: -10_00, SavedPercent: &lost,
		PrevExpenseMinor: 5_00,
		Months:           yearMonths(2025, map[int][2]int64{6: {40_00, 30_00}}),
		Categories:       []planning.YearCategory{{CategoryID: f.food, AmountMinor: 40_00, Percent: 100, PrevAmountMinor: 5_00, Count: 1}},
		Biggest:          []planning.YearExpense{{TransactionID: usd.ID, OccurredAt: at(2025, 6, 1, 12, 0, 0).UTC(), AmountMinor: 40_00, CategoryID: f.food, MemberID: f.owner}},
		Members:          []planning.YearMember{{MemberID: f.owner, ExpenseMinor: 40_00, IncomeMinor: 30_00}},
	}
	want := planning.YearSummary{
		Year: 2025, ThroughDate: "2025-12-31", Complete: true, PrevThroughDate: "2024-12-31", Days: 365,
		EntryDays: 7, TransactionCount: 7, Currencies: []planning.YearCurrency{dollars, uzs}, // by code
	}
	// The author of the sealed expense sees it sealed here too.
	for _, user := range []int64{f.viewerUser, f.ownerUser} {
		if got := f.year(user, 2025); !reflect.DeepEqual(got, want) {
			t.Fatalf("got  %+v\nwant %+v", got, want)
		}
	}

	// Revealed, it is an ordinary expense: a category and the biggest one.
	if _, err := ledger.RevealSecrets(ctx, f.st, time.Date(2027, 12, 2, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	uzs.Categories = append([]planning.YearCategory{{CategoryID: gifts, AmountMinor: 500_000, Percent: 73, Count: 1}}, uzs.Categories...)
	uzs.Biggest = append([]planning.YearExpense{{
		TransactionID: bike.ID, OccurredAt: at(2025, 5, 1, 12, 0, 0).UTC(), AmountMinor: 500_000, CategoryID: gifts, MemberID: f.owner, Note: ptr("velosiped"),
	}}, uzs.Biggest...)
	want.Currencies = []planning.YearCurrency{dollars, uzs}
	if got := f.year(f.viewerUser, 2025); !reflect.DeepEqual(got, want) {
		t.Fatalf("revealed:\n got %+v\nwant %+v", got, want)
	}

	// 2024 has no year before it recorded: zeros, not missing.
	got := f.year(f.ownerUser, 2024)
	if len(got.Currencies) != 2 || got.Currencies[1].PrevExpenseMinor != 0 || got.Currencies[1].Categories[0].PrevAmountMinor != 0 ||
		got.Currencies[1].ExpenseMinor != 87_000 || got.EntryDays != 4 || got.TransactionCount != 4 || got.Days != 366 {
		t.Fatalf("2024: %+v", got)
	}
}

// The current year runs to today (household time) and is compared with the
// same days of the year before.
func TestYearCurrentYear(t *testing.T) {
	f := newFx(t)
	f.expense(100_000, f.cash, f.food, at(2026, 3, 1, 12, 0, 0))
	f.expense(20_000, f.cash, f.food, at(2026, 11, 15, 23, 30, 0))  // later today
	f.expense(500_000, f.cash, f.food, at(2026, 11, 16, 0, 30, 0))  // tomorrow in Tashkent
	f.expense(500_000, f.cash, f.food, at(2026, 12, 20, 12, 0, 0))  // next month
	f.expense(60_000, f.cash, f.food, at(2025, 11, 15, 23, 30, 0))  // the last compared day
	f.expense(700_000, f.cash, f.food, at(2025, 11, 16, 0, 30, 0))  // after it
	f.income(300_000, f.cash, f.salary, at(2025, 12, 31, 12, 0, 0)) // after it

	got := f.year(f.ownerUser, 2026)
	if got.ThroughDate != "2026-11-15" || got.Complete || got.PrevThroughDate != "2025-11-15" || got.Days != 319 ||
		got.EntryDays != 2 || got.TransactionCount != 2 || len(got.Currencies) != 1 {
		t.Fatalf("got %+v", got)
	}
	c := got.Currencies[0]
	if c.ExpenseMinor != 120_000 || c.PrevExpenseMinor != 60_000 || c.PrevIncomeMinor != 0 || c.SavedPercent != nil ||
		!reflect.DeepEqual(c.Months, yearMonths(2026, map[int][2]int64{3: {100_000, 0}, 11: {20_000, 0}})) ||
		!reflect.DeepEqual(c.Categories, []planning.YearCategory{{CategoryID: f.food, AmountMinor: 120_000, Percent: 100, PrevAmountMinor: 60_000, Count: 2}}) {
		t.Fatalf("UZS: %+v", c)
	}

	// The last day of the year is the whole year (complete), also before it ends.
	f.now = at(2026, 12, 31, 0, 0, 1)
	got = f.year(f.viewerUser, 2026)
	if got.ThroughDate != "2026-12-31" || !got.Complete || got.Days != 365 || got.Currencies[0].ExpenseMinor != 1_120_000 ||
		got.Currencies[0].PrevExpenseMinor != 760_000 || got.Currencies[0].PrevIncomeMinor != 300_000 {
		t.Fatalf("31 December: %+v", got)
	}

	// A future year and one before 2000 are refused; 2000 is an empty year.
	var ve *access.ValidationError
	for _, y := range []int{2027, 1999, 0, -1} {
		if _, err := f.svc.Year(context.Background(), f.ownerUser, f.hh, y); !errors.As(err, &ve) || ve.Fields["year"] != access.ReasonOutOfRange {
			t.Fatalf("%d: %v", y, err)
		}
	}
	empty := f.year(f.ownerUser, 2000)
	if empty.Currencies == nil || len(empty.Currencies) != 0 || empty.EntryDays != 0 || empty.ThroughDate != "2000-12-31" || empty.Days != 366 {
		t.Fatalf("2000: %+v", empty)
	}
	// On 1 January (Tashkent; still 31 December in UTC) the new year has begun.
	f.now = at(2027, 1, 1, 0, 30, 0)
	if got := f.year(f.ownerUser, 2027); got.ThroughDate != "2027-01-01" || got.Days != 1 || got.PrevThroughDate != "2026-01-01" {
		t.Fatalf("1 January: %+v", got)
	}
}

// 29 February is compared with 28 February of the year before.
func TestYearLeapDay(t *testing.T) {
	f := newFx(t)
	f.led.Now = func() time.Time { return time.Date(2028, 6, 1, 0, 0, 0, 0, time.UTC) }
	f.now = at(2028, 2, 29, 12, 0, 0)
	f.expense(10_000, f.cash, f.food, at(2028, 2, 29, 12, 0, 0))
	f.expense(20_000, f.cash, f.food, at(2027, 2, 28, 23, 30, 0))
	f.expense(40_000, f.cash, f.food, at(2027, 3, 1, 0, 30, 0))
	got := f.year(f.ownerUser, 2028)
	if got.ThroughDate != "2028-02-29" || got.PrevThroughDate != "2027-02-28" || got.Days != 60 || len(got.Currencies) != 1 ||
		got.Currencies[0].PrevExpenseMinor != 20_000 || got.Currencies[0].ExpenseMinor != 10_000 {
		t.Fatalf("got %+v", got)
	}
}

// Ten categories and five expenses per currency at most; ties as the
// contract orders them.
func TestYearLimits(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	cats := make([]int64, 12)
	for i := range cats {
		c, err := f.led.CreateCategory(ctx, f.ownerUser, f.hh, ledger.CategoryCreate{Kind: "expense", Name: "Toifa " + strconv.Itoa(i)})
		if err != nil {
			t.Fatal(err)
		}
		cats[i] = c.ID
		f.expense(int64(100_000-i*1_000), f.cash, c.ID, at(2025, 1, 10+i, 12, 0, 0))
	}
	// 200 000 three times: earlier first, the same instant by id.
	same := at(2025, 8, 1, 12, 0, 0)
	late := f.expense(200_000, f.cash, cats[11], at(2025, 9, 1, 12, 0, 0))
	first := f.expense(200_000, f.cash, cats[11], same)
	second := f.expense(200_000, f.cash, cats[10], same)
	f.expense(150_000, f.cash, cats[9], at(2025, 10, 1, 12, 0, 0))
	f.expense(150_000, f.cash, cats[8], at(2025, 10, 2, 12, 0, 0))
	f.expense(150_000, f.cash, cats[7], at(2025, 10, 3, 12, 0, 0))

	c := f.year(f.ownerUser, 2025).Currencies[0]
	if len(c.Categories) != 10 || c.Categories[0].CategoryID != cats[11] || c.Categories[0].AmountMinor != 489_000 ||
		c.Categories[0].Count != 3 || c.Categories[2].CategoryID != cats[7] || c.Categories[9].CategoryID != cats[4] {
		t.Fatalf("categories: %+v", c.Categories)
	}
	var ids []int64
	for _, e := range c.Biggest {
		ids = append(ids, e.TransactionID)
	}
	if len(ids) != 5 || ids[0] != first.ID || ids[1] != second.ID || ids[2] != late.ID || c.Biggest[3].AmountMinor != 150_000 ||
		c.Biggest[3].CategoryID != cats[9] || c.Biggest[4].CategoryID != cats[8] {
		t.Fatalf("biggest: %+v", c.Biggest)
	}
}

// Who may read it: the ledger's readers; a child is refused, another
// household's member sees nothing.
func TestYearAccess(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	f.expense(10_000, f.cash, f.food, at(2026, 2, 1, 12, 0, 0))
	exec(t, f.st, "UPDATE memberships SET role = 'proxy' WHERE id = $1", f.viewer)
	if got := f.year(f.viewerUser, 2026); len(got.Currencies) != 1 {
		t.Fatalf("proxy: %+v", got)
	}
	exec(t, f.st, "UPDATE memberships SET role = 'child' WHERE id = $1", f.viewer)
	if _, err := f.svc.Year(ctx, f.viewerUser, f.hh, 2026); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("child: %v", err)
	}
	other := newFx(t)
	if _, err := f.svc.Year(ctx, other.ownerUser, f.hh, 2026); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("another household: %v", err)
	}
}
