package planning

import (
	"errors"
	"math"
	"reflect"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
)

const testMonth = "2026-10"

var testBaseline = [unusualBaselineMonths]string{"2026-07", "2026-08", "2026-09"}

// spend is one category's rows: amounts[0] in testMonth, then one per
// baseline month, oldest first (0: no row). The whole month equals the
// compared days.
func spend(currency string, category int64, amounts ...int64) []unusualRow {
	months := append([]string{testMonth}, testBaseline[:]...)
	var out []unusualRow
	for i, a := range amounts {
		if a != 0 {
			out = append(out, unusualRow{Month: months[i], Currency: currency, CategoryID: category, Compared: a, Whole: a})
		}
	}
	return out
}

func secretSpend(currency string, category int64, amounts ...int64) []unusualRow {
	out := spend(currency, category, amounts...)
	for i := range out {
		out[i].Secret = true
	}
	return out
}

func rowsOf(parts ...[]unusualRow) []unusualRow {
	var out []unusualRow
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func item(category int64, currency string, amount, usual int64, percent int) UnusualCategory {
	return UnusualCategory{CategoryID: category, Currency: currency, AmountMinor: amount, UsualMinor: usual, Percent: percent}
}

func TestPickUnusual(t *testing.T) {
	const q = math.MaxInt64 / 4 // 2305843009213693951; MaxInt64 = 4q + 3
	cases := []struct {
		name string
		rows []unusualRow
		want []UnusualCategory
	}{
		{"nothing", nil, nil},
		{"exactly 30 % above", spend("UZS", 1, 1300, 1000, 1000, 1000), []UnusualCategory{item(1, "UZS", 1300, 1000, 30)}},
		{"just under 30 %", spend("UZS", 1, 1299, 1000, 1000, 1000), nil},
		{"usual is rounded half up",
			rowsOf(spend("UZS", 1, 2000, 1000, 1000, 1001), spend("UZS", 2, 2000, 1000, 1001, 1001)),
			[]UnusualCategory{item(1, "UZS", 2000, 1000, 100), item(2, "UZS", 2000, 1001, 99)}},
		{"two baseline months with spending are enough",
			rowsOf(spend("UZS", 1, 3000, 0, 1000, 1000), spend("UZS", 9, 0, 10)),
			[]UnusualCategory{item(1, "UZS", 3000, 667, 349)}},
		{"one baseline month is not usual",
			rowsOf(spend("UZS", 1, 3000, 0, 0, 1000), spend("UZS", 9, 0, 10, 10)), nil},
		{"a baseline month without expense in the currency",
			rowsOf(spend("UZS", 1, 3000, 0, 1000, 1000), spend("USD", 5, 300, 100, 100, 100)),
			[]UnusualCategory{item(5, "USD", 300, 100, 200)}},
		{"coverage counts the whole month",
			rowsOf(spend("UZS", 1, 3000, 0, 1000, 1000), []unusualRow{{Month: "2026-07", Currency: "UZS", CategoryID: 9, Whole: 500}}),
			[]UnusualCategory{item(1, "UZS", 3000, 667, 349)}},
		{"excess under 5 % of the usual total",
			rowsOf(spend("UZS", 1, 2049, 1000, 1000, 1000), spend("UZS", 2, 20000, 20000, 20000, 20000)), nil},
		{"excess exactly 5 % of the usual total",
			rowsOf(spend("UZS", 1, 2050, 1000, 1000, 1000), spend("UZS", 2, 20000, 20000, 20000, 20000)),
			[]UnusualCategory{item(1, "UZS", 2050, 1000, 105)}},
		{"the secret category is never an item but counts in the total",
			rowsOf(spend("UZS", 1, 2049, 1000, 1000, 1000), secretSpend("UZS", 7, 100000, 20000, 20000, 20000)), nil},
		{"the secret category is never an item",
			rowsOf(spend("UZS", 1, 2050, 1000, 1000, 1000), secretSpend("UZS", 7, 100000, 20000, 20000, 20000)),
			[]UnusualCategory{item(1, "UZS", 2050, 1000, 105)}},
		{"the secret category covers its months",
			rowsOf(spend("UZS", 1, 3000, 0, 1000, 1000), secretSpend("UZS", 7, 0, 10)),
			[]UnusualCategory{item(1, "UZS", 3000, 667, 349)}},
		{"at most five per currency, ordered by currency and excess",
			rowsOf(
				spend("UZS", 11, 2000, 1000, 1000, 1000), spend("UZS", 12, 2600, 1000, 1000, 1000),
				spend("UZS", 13, 2500, 1000, 1000, 1000), spend("UZS", 14, 2400, 1000, 1000, 1000),
				spend("UZS", 15, 2300, 1000, 1000, 1000), spend("UZS", 17, 2200, 1000, 1000, 1000),
				spend("UZS", 16, 2200, 1000, 1000, 1000),
				spend("USD", 21, 200, 100, 100, 100), spend("USD", 22, 300, 100, 100, 100),
			),
			[]UnusualCategory{
				item(22, "USD", 300, 100, 200), item(21, "USD", 200, 100, 100),
				item(12, "UZS", 2600, 1000, 160), item(13, "UZS", 2500, 1000, 150), item(14, "UZS", 2400, 1000, 140),
				item(15, "UZS", 2300, 1000, 130), item(16, "UZS", 2200, 1000, 120),
			}},
		{"a non-positive sum is no spending",
			rowsOf(spend("UZS", 1, 2000, -500, 1000, 1000), spend("UZS", 2, -100, 1000, 1000, 1000), spend("UZS", 9, 0, 10)),
			[]UnusualCategory{item(1, "UZS", 2000, 667, 199)}},
		{"rows of other months are ignored",
			rowsOf(spend("UZS", 1, 1300, 1000, 1000, 1000), []unusualRow{
				{Month: "2026-06", Currency: "UZS", CategoryID: 1, Compared: 1_000_000, Whole: 1_000_000},
				{Month: "2026-11", Currency: "UZS", CategoryID: 2, Compared: 1_000_000, Whole: 1_000_000},
				{Month: "2026-06", Currency: "EUR", CategoryID: 3, Compared: 1_000_000, Whole: 1_000_000},
			}),
			[]UnusualCategory{item(1, "UZS", 1300, 1000, 30)}},
		// Products and sums beyond int64 are compared exactly.
		{"huge amounts", spend("UZS", 1, math.MaxInt64, q, q, q), []UnusualCategory{item(1, "UZS", math.MaxInt64, q, 300)}},
		{"a total beyond int64",
			rowsOf(spend("UZS", 1, math.MaxInt64, 1000, 1000, 1000), spend("UZS", 2, 0, math.MaxInt64, math.MaxInt64, math.MaxInt64)),
			[]UnusualCategory{item(1, "UZS", math.MaxInt64, 1000, percentCap)}},
		{"huge but under 5 % of a total beyond int64",
			rowsOf(spend("UZS", 1, 4e17, 1e17, 1e17, 1e17), spend("UZS", 2, 0, math.MaxInt64, math.MaxInt64, math.MaxInt64)), nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := pickUnusual(testMonth, testBaseline, c.rows)
			if got == nil {
				t.Fatal("nil items (the contract's list is never null)")
			}
			if len(got) == 0 && len(c.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got  %+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestU128DivRound(t *testing.T) {
	for _, c := range []struct {
		sum  []int64
		want int64
	}{
		{nil, 0}, {[]int64{1}, 0}, {[]int64{2}, 1}, {[]int64{3}, 1}, {[]int64{4}, 1}, {[]int64{5}, 2},
		{[]int64{1000, 1000, 1001}, 1000}, {[]int64{1000, 1001, 1001}, 1001},
		{[]int64{math.MaxInt64, math.MaxInt64, math.MaxInt64}, math.MaxInt64},
		{[]int64{math.MaxInt64, math.MaxInt64, math.MaxInt64 - 1}, math.MaxInt64}, // 3·Max − 1: ⅔ rounds up
		{[]int64{math.MaxInt64, math.MaxInt64 - 1, math.MaxInt64 - 1}, math.MaxInt64 - 1},
	} {
		var s u128
		for _, v := range c.sum {
			s = s.plus(v)
		}
		if got := s.divRound(3); got != c.want {
			t.Fatalf("%v / 3: %d, want %d", c.sum, got, c.want)
		}
	}
}

func TestUnusualWindow(t *testing.T) {
	tashkent := location("Asia/Tashkent")
	today := time.Date(2026, 11, 15, 12, 0, 0, 0, tashkent)
	month := func(y int, m time.Month) time.Time { return time.Date(y, m, 1, 0, 0, 0, 0, time.UTC) }

	// A past month: whole months; the baseline crosses the year.
	w, err := newUnusualWindow(time.Date(2026, 2, 17, 0, 0, 0, 0, time.UTC), today)
	if err != nil {
		t.Fatal(err)
	}
	got := w.result(nil)
	if got.Month != "2026-02" || !reflect.DeepEqual(got.BaselineMonths, []string{"2025-11", "2025-12", "2026-01"}) || got.ThroughDay != nil {
		t.Fatalf("past month: %+v", got)
	}
	from, to := w.bounds(tashkent)
	if !from.Equal(time.Date(2025, 11, 1, 0, 0, 0, 0, tashkent)) || !to.Equal(time.Date(2026, 3, 1, 0, 0, 0, 0, tashkent)) {
		t.Fatalf("past bounds: %v – %v", from, to)
	}

	// The current month: through today, in the household's zone.
	w, err = newUnusualWindow(month(2026, 11), today)
	if err != nil {
		t.Fatal(err)
	}
	if got := w.result(nil); got.ThroughDay == nil || *got.ThroughDay != 15 || got.BaselineMonths[0] != "2026-08" {
		t.Fatalf("current month: %+v", got)
	}
	from, to = w.bounds(tashkent)
	if !from.Equal(time.Date(2026, 8, 1, 0, 0, 0, 0, tashkent)) || !to.Equal(time.Date(2026, 11, 16, 0, 0, 0, 0, tashkent)) {
		t.Fatalf("current bounds: %v – %v", from, to)
	}
	// Its last day runs to the next month's first instant.
	w, _ = newUnusualWindow(month(2026, 11), time.Date(2026, 11, 30, 23, 0, 0, 0, tashkent))
	if _, to = w.bounds(tashkent); !to.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, tashkent)) || *w.throughDay != 30 {
		t.Fatalf("last day: %v %d", to, *w.throughDay)
	}

	// A future month.
	var ve *access.ValidationError
	if _, err := newUnusualWindow(month(2026, 12), today); !errors.As(err, &ve) || ve.Fields["month"] != access.ReasonOutOfRange {
		t.Fatalf("future month: %v", err)
	}
}
