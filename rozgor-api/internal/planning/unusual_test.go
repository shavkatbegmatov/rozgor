package planning_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
)

// cat is the household's seeded category with system key key.
func (f *fx) cat(key string) int64 {
	f.t.Helper()
	return scalar(f.t, f.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = $2", f.hh, key)
}

// monthly records amounts (UZS on cash) in category on the 10th of each
// month from first on (0: nothing that month).
func (f *fx) monthly(category int64, first time.Month, amounts ...int64) {
	f.t.Helper()
	for i, a := range amounts {
		if a != 0 {
			f.expense(a, f.cash, category, at(2026, first+time.Month(i), 10, 12, 0, 0))
		}
	}
}

func (f *fx) unusual(user int64, month time.Time) planning.UnusualSpending {
	f.t.Helper()
	got, err := f.svc.Unusual(context.Background(), user, f.hh, month)
	if err != nil {
		f.t.Fatal(err)
	}
	return got
}

func unusualItem(category int64, currency string, amount, usual int64, percent int) planning.UnusualCategory {
	return planning.UnusualCategory{CategoryID: category, Currency: currency, AmountMinor: amount, UsualMinor: usual, Percent: percent}
}

// October 2026 seen on 15 November: whole months, July–September. Each
// category below sits on one side of one rule.
func TestUnusualPastMonth(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	cafe, telecom, household := f.cat("cafe"), f.cat("telecom"), f.cat("household")
	clothes, health, gifts := f.cat("clothes"), f.cat("health"), f.cat("gifts")

	// +30 % exactly. 1 October 00:30 in Tashkent is still 30 September in
	// UTC: the months are the household's.
	f.monthly(f.food, time.July, 100_000, 100_000, 100_000)
	f.expense(100_000, f.cash, f.food, at(2026, 10, 1, 0, 30, 0))
	f.expense(30_000, f.cash, f.food, at(2026, 10, 15, 12, 0, 0))
	// A child category is its own.
	f.monthly(f.bread, time.July, 10_000, 10_000, 10_000, 25_000)
	// Two baseline months with spending are enough; one is not.
	f.monthly(f.transport, time.July, 60_000, 0, 60_000, 100_000)
	f.monthly(cafe, time.July, 0, 0, 30_000, 90_000)
	// +200 %, but 6 000 is under 5 % of the usual 247 000.
	f.monthly(telecom, time.July, 3_000, 3_000, 3_000, 9_000)
	// Just under +30 %.
	f.monthly(household, time.July, 50_000, 50_000, 50_000, 64_999)
	// The excess exactly 5 % of the usual total (741 000 / 3 × 5 % = 12 350),
	// and an archived category is still compared.
	f.monthly(clothes, time.July, 7_000, 7_000, 7_000, 19_350)
	if _, err := f.led.UpdateCategory(ctx, f.ownerUser, f.hh, clothes, ledger.CategoryPatch{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	// 12 000 over: enough without the secret expenses in the total, not with them.
	f.monthly(health, time.July, 7_000, 7_000, 7_000, 19_000)
	// Sealed gifts: far above usual, never an item, but they are expense.
	until := time.Date(2027, 12, 1, 0, 0, 0, 0, time.UTC) // after the ledger clock's today
	for i, a := range []int64{20_000, 20_000, 20_000, 100_000} {
		f.tx(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: a, AccountID: f.cash, CategoryID: gifts, SecretUntil: &until},
			at(2026, time.July+time.Month(i), 12, 12, 0, 0))
	}
	// Dollars are compared on their own.
	for i, a := range []int64{10_00, 10_00, 10_00, 50_00} {
		f.expense(a, f.card, f.food, at(2026, time.July+time.Month(i), 11, 12, 0, 0))
	}
	// Outside the four months.
	f.expense(9_000_000, f.cash, telecom, at(2026, 6, 30, 12, 0, 0))
	f.expense(9_000_000, f.cash, f.food, at(2026, 11, 1, 0, 30, 0))

	want := planning.UnusualSpending{
		Month: "2026-10", BaselineMonths: []string{"2026-07", "2026-08", "2026-09"},
		Items: []planning.UnusualCategory{
			unusualItem(f.food, "USD", 50_00, 10_00, 400),
			unusualItem(f.transport, "UZS", 100_000, 40_000, 150),
			unusualItem(f.food, "UZS", 130_000, 100_000, 30),
			unusualItem(f.bread, "UZS", 25_000, 10_000, 150),
			unusualItem(clothes, "UZS", 19_350, 7_000, 176),
		},
	}
	for _, user := range []int64{f.viewerUser, f.ownerUser} {
		if got := f.unusual(user, month(2026, 10)); !reflect.DeepEqual(got, want) {
			t.Fatalf("got  %+v\nwant %+v", got, want)
		}
	}
	// Any day of the month names it.
	if got := f.unusual(f.ownerUser, time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)); !reflect.DeepEqual(got, want) {
		t.Fatalf("by its last day: %+v", got)
	}
}

// The current month on its 15th: days 1–15 of it and of each baseline month,
// in Asia/Tashkent; the coverage still asks for whole months.
func TestUnusualCurrentMonth(t *testing.T) {
	f := newFx(t)
	f.expense(50_000, f.cash, f.food, at(2026, 8, 10, 12, 0, 0))
	f.expense(50_000, f.cash, f.food, at(2026, 8, 16, 0, 30, 0)) // the 16th in Tashkent, the 15th in UTC
	f.expense(50_000, f.cash, f.food, at(2026, 9, 5, 12, 0, 0))
	f.expense(50_000, f.cash, f.food, at(2026, 10, 14, 12, 0, 0))
	f.expense(100_000, f.cash, f.food, at(2026, 11, 3, 12, 0, 0))
	f.expense(20_000, f.cash, f.food, at(2026, 11, 15, 23, 30, 0)) // later today
	f.expense(500_000, f.cash, f.food, at(2026, 11, 16, 0, 30, 0)) // tomorrow in Tashkent
	// The only dollars of August are after the 15th: the month counts as
	// covered, but they are not compared.
	f.expense(10_00, f.card, f.food, at(2026, 8, 20, 12, 0, 0))
	f.expense(10_00, f.card, f.food, at(2026, 9, 5, 12, 0, 0))
	f.expense(10_00, f.card, f.food, at(2026, 10, 5, 12, 0, 0))
	f.expense(30_00, f.card, f.food, at(2026, 11, 5, 12, 0, 0))

	got := f.unusual(f.viewerUser, month(2026, 11))
	fifteen := 15
	want := planning.UnusualSpending{
		Month: "2026-11", BaselineMonths: []string{"2026-08", "2026-09", "2026-10"}, ThroughDay: &fifteen,
		Items: []planning.UnusualCategory{
			unusualItem(f.food, "USD", 30_00, 667, 349),
			unusualItem(f.food, "UZS", 120_000, 50_000, 140),
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v (through %v)\nwant %+v", got, got.ThroughDay, want)
	}

	// A future month is refused; so are the months after it.
	var ve *access.ValidationError
	for _, m := range []time.Time{month(2026, 12), month(2027, 11)} {
		if _, err := f.svc.Unusual(context.Background(), f.ownerUser, f.hh, m); !errors.As(err, &ve) || ve.Fields["month"] != access.ReasonOutOfRange {
			t.Fatalf("%v: %v", m, err)
		}
	}
	// On 1 December November is past: whole months, both halves of August
	// and the 16th of November included.
	f.now = at(2026, 12, 1, 0, 0, 1)
	got = f.unusual(f.ownerUser, month(2026, 11))
	want = planning.UnusualSpending{
		Month: "2026-11", BaselineMonths: []string{"2026-08", "2026-09", "2026-10"},
		Items: []planning.UnusualCategory{
			unusualItem(f.food, "USD", 30_00, 10_00, 200),
			unusualItem(f.food, "UZS", 620_000, 66_667, 829),
		},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("November from December:\n got %+v\nwant %+v", got, want)
	}
}

// Five per currency at most, the biggest excess first (category id on a tie).
func TestUnusualAtMostFive(t *testing.T) {
	f := newFx(t)
	keys := []string{"cafe", "car", "utilities", "telecom", "household", "clothes", "health"}
	october := []int64{26_000, 25_000, 24_000, 23_000, 22_000, 22_000, 21_000}
	ids := make([]int64, len(keys))
	for i, k := range keys {
		ids[i] = f.cat(k)
		f.monthly(ids[i], time.July, 10_000, 10_000, 10_000, october[i])
	}
	tied := min(ids[4], ids[5])
	got := f.unusual(f.ownerUser, month(2026, 10)).Items
	want := []planning.UnusualCategory{
		unusualItem(ids[0], "UZS", 26_000, 10_000, 160),
		unusualItem(ids[1], "UZS", 25_000, 10_000, 150),
		unusualItem(ids[2], "UZS", 24_000, 10_000, 140),
		unusualItem(ids[3], "UZS", 23_000, 10_000, 130),
		unusualItem(tied, "UZS", 22_000, 10_000, 120),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
}

// A currency is compared only when each baseline month has expense in it.
func TestUnusualCoverage(t *testing.T) {
	f := newFx(t)
	f.monthly(f.transport, time.July, 0, 10_000, 10_000, 50_000) // nothing in soʻm in July
	f.monthly(f.cat("cafe"), time.July, 0, 0, 5_000, 50_000)
	for i, a := range []int64{10_00, 10_00, 10_00, 20_00} {
		f.expense(a, f.card, f.food, at(2026, time.July+time.Month(i), 11, 12, 0, 0))
	}
	usd := unusualItem(f.food, "USD", 20_00, 10_00, 100)
	if got := f.unusual(f.ownerUser, month(2026, 10)).Items; !reflect.DeepEqual(got, []planning.UnusualCategory{usd}) {
		t.Fatalf("July without soʻm: %+v", got)
	}
	// Any soʻm expense in July covers it — its first half hour in Tashkent
	// (still June in UTC) too.
	f.expense(1_000, f.cash, f.cat("telecom"), at(2026, 7, 1, 0, 30, 0))
	got := f.unusual(f.ownerUser, month(2026, 10)).Items
	want := []planning.UnusualCategory{usd, unusualItem(f.transport, "UZS", 50_000, 6_667, 649)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	if slices.ContainsFunc(got, func(c planning.UnusualCategory) bool { return c.CategoryID == f.cat("cafe") }) {
		t.Fatal("one baseline month made cafe usual")
	}
}
