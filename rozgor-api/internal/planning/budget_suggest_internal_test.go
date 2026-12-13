package planning

import (
	"math"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

var suggestBaseline = [suggestBaselineMonths]string{"2026-08", "2026-09", "2026-10"}

// legs is one scope's rows: one raw sum per baseline month, oldest first (0:
// no row).
func legs(currency string, scope int64, amounts ...int64) []suggestRow {
	var out []suggestRow
	for i, a := range amounts {
		if a != 0 {
			out = append(out, suggestRow{Month: suggestBaseline[i], Currency: currency, ScopeID: scope, Minor: a})
		}
	}
	return out
}

func secretLegs(currency string, scope int64, amounts ...int64) []suggestRow {
	out := legs(currency, scope, amounts...)
	for i := range out {
		out[i].Secret = true
	}
	return out
}

func archivedLegs(currency string, scope int64, amounts ...int64) []suggestRow {
	out := legs(currency, scope, amounts...)
	for i := range out {
		out[i].Archived = true
	}
	return out
}

func suggestRowsOf(parts ...[]suggestRow) []suggestRow {
	var out []suggestRow
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func generalLimit(currency string, months [suggestBaselineMonths]int64, usual, suggested int64) BudgetSuggestion {
	return BudgetSuggestion{Currency: currency, MonthsMinor: months, UsualMinor: usual, SuggestedMinor: suggested}
}

func categoryLimit(category int64, currency string, months [suggestBaselineMonths]int64, usual, suggested int64) BudgetSuggestion {
	return BudgetSuggestion{CategoryID: &category, Currency: currency, MonthsMinor: months, UsualMinor: usual, SuggestedMinor: suggested}
}

func TestPickBudgetSuggestions(t *testing.T) {
	const (
		maxI = math.MaxInt64
		minI = math.MinInt64
		m    = ledger.MaxAmountMinor
	)
	tenOfTwelve := func() []suggestRow {
		rows := suggestRowsOf(legs("UZS", 12, 2000, 2000, 2000), legs("UZS", 11, 1500, 1500, 1500))
		for id := int64(1); id <= 10; id++ { // ties: by category id
			rows = append(rows, legs("UZS", id, 1000, 1000, 1000)...)
		}
		return suggestRowsOf(rows,
			legs("USD", 21, 100, 100, 100), legs("USD", 22, 300, 300, 300),
			legs("EUR", 31, 50, 50, 50))
	}
	cases := []struct {
		name string
		rows []suggestRow
		want []BudgetSuggestion
	}{
		{"nothing", nil, nil},
		{"the general limit and the categories",
			suggestRowsOf(legs("UZS", 1, 1000, 1000, 1000), legs("UZS", 2, 500, 0, 400), legs("UZS", 3, 0, 0, 9000)),
			[]BudgetSuggestion{
				generalLimit("UZS", [3]int64{1500, 1000, 10400}, 4300, 4300),
				categoryLimit(1, "UZS", [3]int64{1000, 1000, 1000}, 1000, 1000),
				categoryLimit(2, "UZS", [3]int64{500, 0, 400}, 300, 300),
			}},
		{"one active month is no category limit, two are",
			suggestRowsOf(legs("UZS", 1, 3000, 3000, 3000), legs("UZS", 2, 0, 900, 0), legs("UZS", 3, 0, 900, 900)),
			[]BudgetSuggestion{
				generalLimit("UZS", [3]int64{3000, 4800, 3900}, 3900, 3900),
				categoryLimit(1, "UZS", [3]int64{3000, 3000, 3000}, 3000, 3000),
				categoryLimit(3, "UZS", [3]int64{0, 900, 900}, 600, 600),
			}},
		{"a month without spending drops the currency; another is still suggested",
			suggestRowsOf(legs("UZS", 1, 1000, 0, 1000), legs("UZS", 2, 1000, 0, 1000), legs("USD", 5, 100, 100, 100)),
			[]BudgetSuggestion{
				generalLimit("USD", [3]int64{100, 100, 100}, 100, 100),
				categoryLimit(5, "USD", [3]int64{100, 100, 100}, 100, 100),
			}},
		{"a month of refunds is no spending, so no coverage",
			suggestRowsOf(legs("UZS", 1, 1000, -500, 1000)), nil},
		{"the month's raw sum is clamped, not each category",
			suggestRowsOf(legs("UZS", 1, 1000, 1000, 1000), legs("UZS", 2, 300, -200, 300)),
			[]BudgetSuggestion{
				generalLimit("UZS", [3]int64{1300, 800, 1300}, 1133, 1200),
				categoryLimit(1, "UZS", [3]int64{1000, 1000, 1000}, 1000, 1000),
				categoryLimit(2, "UZS", [3]int64{300, 0, 300}, 200, 200),
			}},
		// 900 × 100 = 3 × 30 000.
		{"a category exactly 3 % of the total",
			suggestRowsOf(legs("UZS", 1, 9700, 9700, 9700), legs("UZS", 2, 300, 300, 300)),
			[]BudgetSuggestion{
				generalLimit("UZS", [3]int64{10000, 10000, 10000}, 10000, 10000),
				categoryLimit(1, "UZS", [3]int64{9700, 9700, 9700}, 9700, 9700),
				categoryLimit(2, "UZS", [3]int64{300, 300, 300}, 300, 300),
			}},
		// 899 × 100 < 3 × 29 999.
		{"a category just under 3 % of the total",
			suggestRowsOf(legs("UZS", 1, 9700, 9700, 9700), legs("UZS", 2, 300, 300, 299)),
			[]BudgetSuggestion{
				generalLimit("UZS", [3]int64{10000, 10000, 9999}, 10000, 10000),
				categoryLimit(1, "UZS", [3]int64{9700, 9700, 9700}, 9700, 9700),
			}},
		{"at most ten categories per currency, ordered by currency, general first, then usual",
			tenOfTwelve(),
			[]BudgetSuggestion{
				generalLimit("EUR", [3]int64{50, 50, 50}, 50, 50),
				categoryLimit(31, "EUR", [3]int64{50, 50, 50}, 50, 50),
				generalLimit("USD", [3]int64{400, 400, 400}, 400, 400),
				categoryLimit(22, "USD", [3]int64{300, 300, 300}, 300, 300),
				categoryLimit(21, "USD", [3]int64{100, 100, 100}, 100, 100),
				generalLimit("UZS", [3]int64{13500, 13500, 13500}, 13500, 14000),
				categoryLimit(12, "UZS", [3]int64{2000, 2000, 2000}, 2000, 2000),
				categoryLimit(11, "UZS", [3]int64{1500, 1500, 1500}, 1500, 1500),
				categoryLimit(1, "UZS", [3]int64{1000, 1000, 1000}, 1000, 1000),
				categoryLimit(2, "UZS", [3]int64{1000, 1000, 1000}, 1000, 1000),
				categoryLimit(3, "UZS", [3]int64{1000, 1000, 1000}, 1000, 1000),
				categoryLimit(4, "UZS", [3]int64{1000, 1000, 1000}, 1000, 1000),
				categoryLimit(5, "UZS", [3]int64{1000, 1000, 1000}, 1000, 1000),
				categoryLimit(6, "UZS", [3]int64{1000, 1000, 1000}, 1000, 1000),
				categoryLimit(7, "UZS", [3]int64{1000, 1000, 1000}, 1000, 1000),
				categoryLimit(8, "UZS", [3]int64{1000, 1000, 1000}, 1000, 1000),
			}},
		{"the secret category is never a limit but counts in the general one",
			suggestRowsOf(legs("UZS", 1, 1000, 1000, 1000), secretLegs("UZS", 7, 20000, 20000, 20000)),
			[]BudgetSuggestion{
				generalLimit("UZS", [3]int64{21000, 21000, 21000}, 21000, 21000),
				categoryLimit(1, "UZS", [3]int64{1000, 1000, 1000}, 1000, 1000),
			}},
		// 3 000 × 100 < 3 × 123 000.
		{"the secret category counts in the share's total",
			suggestRowsOf(legs("UZS", 1, 1000, 1000, 1000), secretLegs("UZS", 7, 40000, 40000, 40000)),
			[]BudgetSuggestion{generalLimit("UZS", [3]int64{41000, 41000, 41000}, 41000, 41000)}},
		{"the secret category covers its month",
			suggestRowsOf(legs("UZS", 1, 1000, 0, 1000), secretLegs("UZS", 7, 0, 50, 0)),
			[]BudgetSuggestion{
				generalLimit("UZS", [3]int64{1000, 50, 1000}, 683, 690),
				categoryLimit(1, "UZS", [3]int64{1000, 0, 1000}, 667, 670),
			}},
		{"an archived category is no limit but counts in the general one",
			suggestRowsOf(legs("UZS", 1, 1000, 1000, 1000), archivedLegs("UZS", 4, 5000, 5000, 5000)),
			[]BudgetSuggestion{
				generalLimit("UZS", [3]int64{6000, 6000, 6000}, 6000, 6000),
				categoryLimit(1, "UZS", [3]int64{1000, 1000, 1000}, 1000, 1000),
			}},
		{"rows of other months are ignored",
			suggestRowsOf(legs("UZS", 1, 1000, 1000, 1000), []suggestRow{
				{Month: "2026-07", Currency: "UZS", ScopeID: 2, Minor: 1_000_000},
				{Month: "2026-11", Currency: "UZS", ScopeID: 2, Minor: 1_000_000},
				{Month: "2026-11", Currency: "EUR", ScopeID: 3, Minor: 1_000_000},
				{Month: "2026-07", Currency: "UZS", ScopeID: 1, Minor: -1_000_000},
			}),
			[]BudgetSuggestion{
				generalLimit("UZS", [3]int64{1000, 1000, 1000}, 1000, 1000),
				categoryLimit(1, "UZS", [3]int64{1000, 1000, 1000}, 1000, 1000),
			}},
		// Sums beyond int64 are exact: no wrap-around, no panic.
		{"a total beyond int64",
			suggestRowsOf(legs("UZS", 1, maxI, maxI, maxI), legs("UZS", 2, maxI, maxI, maxI), legs("UZS", 3, 1000, 1000, 1000)), nil},
		// September: maxI + 2·minI + 300 < 0 — no coverage.
		{"refunds beyond int64",
			suggestRowsOf(legs("UZS", 1, maxI, 0, 0), legs("UZS", 2, minI, minI, 0), legs("UZS", 5, 0, minI, 0),
				legs("UZS", 4, 0, maxI, 0), legs("UZS", 3, 300, 300, 300)),
			nil},
		{"refunds and spending beyond int64 net to a small month",
			suggestRowsOf(legs("UZS", 1, maxI, 0, 0), legs("UZS", 2, minI, 0, 0), legs("UZS", 3, 300, 300, 300)),
			[]BudgetSuggestion{
				generalLimit("UZS", [3]int64{299, 300, 300}, 300, 300),
				categoryLimit(3, "UZS", [3]int64{300, 300, 300}, 300, 300),
			}},
		// Sum 3M + 1: usual M (the maximum amount) is suggested as M.
		{"usual at the maximum amount",
			legs("USD", 1, m, m, m+1),
			[]BudgetSuggestion{
				generalLimit("USD", [3]int64{m, m, m + 1}, m, m),
				categoryLimit(1, "USD", [3]int64{m, m, m + 1}, m, m),
			}},
		{"usual beyond the maximum amount", legs("USD", 1, m, m+1, m+1), nil},
		{"a general limit beyond the maximum is dropped, its categories are not",
			suggestRowsOf(legs("UZS", 2, m, m, m), legs("UZS", 1, m, m, m)),
			[]BudgetSuggestion{
				categoryLimit(1, "UZS", [3]int64{m, m, m}, m, m),
				categoryLimit(2, "UZS", [3]int64{m, m, m}, m, m),
			}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := pickBudgetSuggestions(suggestBaseline, c.rows)
			if got == nil {
				t.Fatal("nil items (the contract's list is never null)")
			}
			if len(got) == 0 && len(c.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got  %s\nwant %s", fmtSuggestions(got), fmtSuggestions(c.want))
			}
		})
	}
}

func fmtSuggestions(items []BudgetSuggestion) string {
	out := ""
	for _, it := range items {
		cat := "general"
		if it.CategoryID != nil {
			cat = "cat " + itoa64(*it.CategoryID)
		}
		out += "\n  " + it.Currency + " " + cat + " " + itoa64(it.MonthsMinor[0]) + "/" + itoa64(it.MonthsMinor[1]) + "/" +
			itoa64(it.MonthsMinor[2]) + " usual " + itoa64(it.UsualMinor) + " suggested " + itoa64(it.SuggestedMinor)
	}
	return out
}

func itoa64(v int64) string { return strconv.FormatInt(v, 10) }

func TestRoundUpTwoSignificant(t *testing.T) {
	const m = ledger.MaxAmountMinor
	for _, c := range []struct{ v, want int64 }{
		{0, 0}, {1, 1}, {99, 99}, {100, 100}, {101, 110}, {109, 110}, {110, 110}, {994, 1000}, {999, 1000},
		{1000, 1000}, {1001, 1100}, {1234, 1300}, {9950, 10000}, {4_500_000, 4_500_000}, {4_530_000, 4_600_000},
		{274_533_333, 280_000_000}, {9_900_000_000_001, m}, {m - 1, m}, {m, m},
	} {
		if got := roundUpTwoSignificant(c.v); got != c.want {
			t.Errorf("%d: %d, want %d", c.v, got, c.want)
		}
	}
	// Within [0, MaxAmountMinor] the result is the smallest value ≥ v with
	// two significant digits, and never beyond MaxAmountMinor.
	check := func(v int64) {
		got := roundUpTwoSignificant(v)
		if v < 100 {
			if got != v {
				t.Fatalf("%d: %d", v, got)
			}
			return
		}
		p := int64(1) // v's step: 10 ≤ v/p < 100
		for v/p >= 100 {
			p *= 10
		}
		if got < v || got > m || got%p != 0 || got/p > 100 || got-v >= p {
			t.Fatalf("%d: %d (step %d)", v, got, p)
		}
	}
	for v := int64(1); v <= m; v *= 10 {
		for _, w := range []int64{v - 1, v, v + 1, v * 5, v*9 + 1, v*99 + 1, v*995 - 1} {
			if w >= 0 && w <= m {
				check(w)
			}
		}
	}
	x := uint64(88172645463325252) // xorshift: a fixed spread over [0, M]
	for range 100_000 {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		check(int64(x % uint64(m+1)))
	}
}

func TestS128(t *testing.T) {
	for _, c := range []struct {
		add  []int64
		want u128
	}{
		{nil, u128{}},
		{[]int64{5, -3}, u128{0, 2}},
		{[]int64{3, -5}, u128{}},
		{[]int64{-5, 5}, u128{}},
		{[]int64{math.MinInt64, math.MaxInt64, 1}, u128{}},
		{[]int64{math.MinInt64, math.MaxInt64, 2}, u128{0, 1}},
		{[]int64{math.MaxInt64, math.MaxInt64, math.MaxInt64, math.MinInt64}, u128{0, math.MaxUint64 - 2}},
		{[]int64{math.MaxInt64, math.MaxInt64, math.MaxInt64}, u128{1, math.MaxUint64/2 - 2}},
	} {
		var s s128
		for _, v := range c.add {
			s = s.add(v)
		}
		if got := s.clamped(); got != c.want {
			t.Fatalf("%v: %+v, want %+v", c.add, got, c.want)
		}
	}
}

func TestSuggestWindow(t *testing.T) {
	tashkent := location("Asia/Tashkent")
	for _, c := range []struct {
		today    time.Time
		labels   [suggestBaselineMonths]string
		from, to time.Time
	}{
		// The baseline crosses the year; the current month is not read.
		{time.Date(2026, 1, 15, 12, 0, 0, 0, tashkent), [3]string{"2025-10", "2025-11", "2025-12"},
			time.Date(2025, 10, 1, 0, 0, 0, 0, tashkent), time.Date(2026, 1, 1, 0, 0, 0, 0, tashkent)},
		// The first half minute of December in Tashkent (still November in UTC).
		{time.Date(2026, 12, 1, 0, 0, 30, 0, tashkent), [3]string{"2026-09", "2026-10", "2026-11"},
			time.Date(2026, 9, 1, 0, 0, 0, 0, tashkent), time.Date(2026, 12, 1, 0, 0, 0, 0, tashkent)},
		{time.Date(2026, 3, 31, 23, 59, 59, 0, tashkent), [3]string{"2025-12", "2026-01", "2026-02"},
			time.Date(2025, 12, 1, 0, 0, 0, 0, tashkent), time.Date(2026, 3, 1, 0, 0, 0, 0, tashkent)},
	} {
		labels, from, to := suggestWindow(c.today, tashkent)
		if labels != c.labels || !from.Equal(c.from) || !to.Equal(c.to) {
			t.Fatalf("%v: %v %v – %v", c.today, labels, from, to)
		}
	}
}
