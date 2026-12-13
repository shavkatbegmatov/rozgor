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

func (f *fx) suggestions(user int64) planning.BudgetSuggestions {
	f.t.Helper()
	got, err := f.svc.BudgetSuggestions(context.Background(), user, f.hh)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

func suggested(category *int64, currency string, months [3]int64, usual, limit int64) planning.BudgetSuggestion {
	return planning.BudgetSuggestion{CategoryID: category, Currency: currency, MonthsMinor: months, UsualMinor: usual, SuggestedMinor: limit}
}

// Seen on 15 November 2026: August–October, whole months in Asia/Tashkent.
// Each category below sits on one side of one rule.
func TestBudgetSuggestions(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	cafe, clothes, gifts := f.cat("cafe"), f.cat("clothes"), f.cat("gifts")
	milk, err := f.led.CreateCategory(ctx, f.ownerUser, f.hh, ledger.CategoryCreate{Kind: "expense", Name: "Sut", ParentID: &f.food})
	if err != nil {
		t.Fatal(err)
	}

	// Food and its child bread are one limit. 1 August 00:30 and 1 September
	// 00:30 in Tashkent are still the previous day in UTC; 31 August
	// 23:59:59 and 31 October 23:30 are the last moments of their months.
	f.expense(100_000, f.cash, f.food, at(2026, 8, 1, 0, 30, 0))
	f.expense(100_000, f.cash, f.food, at(2026, 9, 1, 0, 30, 0))
	f.expense(100_000, f.cash, f.food, at(2026, 10, 10, 12, 0, 0))
	f.expense(20_000, f.cash, f.bread, at(2026, 8, 31, 23, 59, 59))
	f.expense(20_000, f.cash, f.bread, at(2026, 9, 10, 12, 0, 0))
	f.expense(20_000, f.cash, f.bread, at(2026, 10, 31, 23, 30, 0))
	// An archived child still counts in its parent's limit.
	f.expense(10_000, f.cash, milk.ID, at(2026, 8, 10, 12, 0, 0))
	// Two months with spending are enough; one is not.
	f.monthly(f.transport, time.August, 0, 40_000, 40_000)
	f.monthly(cafe, time.August, 0, 0, 90_000)
	// An archived top-level category is no limit, but it is spending.
	f.monthly(clothes, time.August, 50_000, 50_000, 50_000)
	// Sealed gifts: never a limit (as "Sirli xarajat" or as gifts), but spending.
	until := time.Date(2027, 12, 1, 0, 0, 0, 0, time.UTC) // after the ledger clock's today
	for i := range 3 {
		f.tx(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 30_000, AccountID: f.cash, CategoryID: gifts, SecretUntil: &until},
			at(2026, time.August+time.Month(i), 12, 12, 0, 0))
	}
	// Dollars are suggested on their own.
	for i := range 3 {
		f.expense(10_00, f.card, f.food, at(2026, time.August+time.Month(i), 11, 12, 0, 0))
	}
	// Income and transfers are no spending.
	for i := range 3 {
		f.income(5_000_000, f.cash, f.salary, at(2026, time.August+time.Month(i), 5, 12, 0, 0))
		f.transfer(1_000_000, f.cash, f.cash2, at(2026, time.August+time.Month(i), 6, 12, 0, 0))
	}
	// Outside the baseline: July (its last half hour in Tashkent) and the
	// current month (its first half hour, still October in UTC).
	f.expense(9_000_000, f.cash, f.food, at(2026, 7, 31, 23, 30, 0))
	f.expense(9_000_000, f.cash, f.food, at(2026, 11, 1, 0, 30, 0))
	f.expense(9_000_000, f.cash, cafe, at(2026, 11, 10, 12, 0, 0))
	for _, c := range []int64{milk.ID, clothes} {
		if _, err := f.led.UpdateCategory(ctx, f.ownerUser, f.hh, c, ledger.CategoryPatch{Archived: ptr(true)}); err != nil {
			t.Fatal(err)
		}
	}

	want := planning.BudgetSuggestions{
		BaselineMonths: []string{"2026-08", "2026-09", "2026-10"},
		Items: []planning.BudgetSuggestion{
			suggested(nil, "USD", [3]int64{10_00, 10_00, 10_00}, 10_00, 10_00),
			suggested(&f.food, "USD", [3]int64{10_00, 10_00, 10_00}, 10_00, 10_00),
			// 100 + 20 + 10 (milk) + 50 (clothes) + 30 (secret); + 40 transport; + 90 cafe.
			suggested(nil, "UZS", [3]int64{210_000, 240_000, 330_000}, 260_000, 260_000),
			suggested(&f.food, "UZS", [3]int64{130_000, 120_000, 120_000}, 123_333, 130_000),
			suggested(&f.transport, "UZS", [3]int64{0, 40_000, 40_000}, 26_667, 27_000),
		},
	}
	got := f.suggestions(f.ownerUser)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}

	// The months are what the budgets themselves count.
	for _, b := range []planning.BudgetCreate{{}, {CategoryID: &f.food}, {CategoryID: &f.transport}, {Currency: "USD"}} {
		b.AmountMinor = ptr(int64(1))
		if _, err := f.svc.CreateBudget(ctx, f.ownerUser, f.hh, b); err != nil {
			t.Fatal(err)
		}
	}
	for i, m := range []time.Time{month(2026, 8), month(2026, 9), month(2026, 10)} {
		_, budgets, err := f.svc.ListBudgets(ctx, f.ownerUser, f.hh, &m)
		if err != nil {
			t.Fatal(err)
		}
		for _, b := range budgets {
			found := false
			for _, it := range got.Items {
				if it.Currency == b.Currency && reflect.DeepEqual(it.CategoryID, b.CategoryID) {
					found = true
					if it.MonthsMinor[i] != b.SpentMinor {
						t.Fatalf("%s %v %s: suggestion %d, budget %d", m.Format("2006-01"), b.CategoryID, b.Currency, it.MonthsMinor[i], b.SpentMinor)
					}
				}
			}
			if !found {
				t.Fatalf("budget %+v has no suggestion", b)
			}
		}
	}

	// Existing budgets change nothing; an adult sees the same, a viewer may
	// not ask.
	if again := f.suggestions(f.ownerUser); !reflect.DeepEqual(again, want) {
		t.Fatalf("with budgets: %+v", again)
	}
	adultUser := scalar(t, f.st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'Ona') RETURNING id", tgSeq.Add(1))
	exec(t, f.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'adult', 'Ona')", f.hh, adultUser)
	if got := f.suggestions(adultUser); !reflect.DeepEqual(got, want) {
		t.Fatalf("adult: %+v", got)
	}
	if _, err := f.svc.BudgetSuggestions(ctx, f.viewerUser, f.hh); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("viewer: %v", err)
	}
}

// A currency without spending in one baseline month is not suggested at all;
// another currency still is. The baseline follows the clock.
func TestBudgetSuggestionsCoverage(t *testing.T) {
	f := newFx(t)
	f.monthly(f.food, time.August, 100_000, 0, 100_000)
	f.monthly(f.transport, time.August, 50_000, 0, 50_000)
	for i := range 3 {
		f.expense(10_00, f.card, f.food, at(2026, time.August+time.Month(i), 11, 12, 0, 0))
	}
	usd := []planning.BudgetSuggestion{
		suggested(nil, "USD", [3]int64{10_00, 10_00, 10_00}, 10_00, 10_00),
		suggested(&f.food, "USD", [3]int64{10_00, 10_00, 10_00}, 10_00, 10_00),
	}
	got := f.suggestions(f.ownerUser)
	if !reflect.DeepEqual(got.Items, usd) || !reflect.DeepEqual(got.BaselineMonths, []string{"2026-08", "2026-09", "2026-10"}) {
		t.Fatalf("September without soʻm: %+v", got)
	}

	// On 1 December 00:00:30 in Tashkent (still November in UTC) the baseline
	// is September–November: no dollars in November, soʻm in every month.
	f.monthly(f.food, time.November, 30_000)
	f.now = at(2026, 12, 1, 0, 0, 30)
	got = f.suggestions(f.ownerUser)
	want := planning.BudgetSuggestions{
		BaselineMonths: []string{"2026-09", "2026-10", "2026-11"},
		Items:          []planning.BudgetSuggestion{},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("September still without soʻm: %+v", got)
	}
	f.expense(1, f.cash, f.cat("telecom"), at(2026, 9, 30, 23, 59, 59))
	got = f.suggestions(f.ownerUser)
	want.Items = []planning.BudgetSuggestion{
		// Transport and telecom have spending in one month each.
		suggested(nil, "UZS", [3]int64{1, 150_000, 30_000}, 60_000, 60_000),
		suggested(&f.food, "UZS", [3]int64{0, 100_000, 30_000}, 43_333, 44_000),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}
