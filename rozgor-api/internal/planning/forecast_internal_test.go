package planning

import (
	"math"
	"math/big"
	"reflect"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/recur"
)

var forecastTZ = location("Asia/Tashkent")

// forecastOn is the window of a wall-clock time in Asia/Tashkent, 2026.
func forecastOn(m time.Month, d, hh, mm int) forecastWindow {
	return newForecastWindow(time.Date(2026, m, d, hh, mm, 0, 0, forecastTZ))
}

// fday is a civil date of 2026.
func fday(m time.Month, d int) time.Time { return time.Date(2026, m, d, 0, 0, 0, 0, time.UTC) }

func fcSpend(currency string, m time.Month, d int, amount int64) forecastExpense {
	return forecastExpense{currency: currency, day: fday(m, d), amount: amount}
}

func fcScheduled(e forecastExpense) forecastExpense {
	e.scheduled = true
	return e
}

// fcur is an expected currency without known payments, one-offs or a limit;
// projected is spent + pace.
func fcur(code, basis string, historyDays int, spent, daily, pace int64) ForecastCurrency {
	return ForecastCurrency{
		Currency: code, Basis: basis, HistoryDays: historyDays, SpentMinor: spent, DailyPaceMinor: daily, PaceMinor: pace,
		Upcoming: []ForecastPayment{}, ProjectedMinor: spent + pace,
	}
}

func fcBefore(codes ...string) map[string]bool {
	out := map[string]bool{}
	for _, c := range codes {
		out[c] = true
	}
	return out
}

func TestForecastWindow(t *testing.T) {
	for _, c := range []struct {
		name                 string
		w                    forecastWindow
		month, today         string
		history              time.Time
		days, daysLeft, tDay int
	}{
		{"mid-month", forecastOn(11, 15, 12, 0), "2026-11", "2026-11-15", fday(8, 1), 30, 15, 15},
		{"the last day", forecastOn(11, 30, 23, 59), "2026-11", "2026-11-30", fday(8, 1), 30, 0, 30},
		// 00:30 on 1 December in Tashkent is still 30 November in UTC.
		{"the first minutes", forecastOn(12, 1, 0, 30), "2026-12", "2026-12-01", fday(9, 1), 31, 30, 1},
		{"January", forecastOn(1, 31, 9, 0), "2026-01", "2026-01-31", time.Date(2025, 10, 1, 0, 0, 0, 0, time.UTC), 31, 0, 31},
		{"February", newForecastWindow(time.Date(2028, 2, 10, 9, 0, 0, 0, forecastTZ)), "2028-02", "2028-02-10",
			time.Date(2027, 11, 1, 0, 0, 0, 0, time.UTC), 29, 19, 10},
	} {
		got := buildForecast(c.w, forecastInput{})
		want := SpendingForecast{Month: c.month, Today: c.today, DaysInMonth: c.days, DaysLeft: c.daysLeft, Currencies: []ForecastCurrency{}}
		if !reflect.DeepEqual(got, want) || !c.w.history.Equal(c.history) || c.w.day() != c.tDay {
			t.Errorf("%s: %+v, history %v, day %d", c.name, got, c.w.history, c.w.day())
		}
	}
	// The history is the three whole months before: 31 + 30 + 31 days.
	if w := forecastOn(11, 15, 12, 0); daysBetween(w.history, w.month) != 92 {
		t.Fatalf("history days %d", daysBetween(w.history, w.month))
	}
}

// Every case is seen on 15 November 2026 (t = 15, 15 days left, a history of
// 92 days: August–October) unless it names another day.
func TestForecastPace(t *testing.T) {
	nov15 := forecastOn(11, 15, 12, 0)
	seventeen := func() []forecastExpense { // 17 × 1 000 on 1–17 September, 2 500 on the 18th
		var out []forecastExpense
		for d := 1; d <= 17; d++ {
			out = append(out, fcSpend("UZS", 9, d, 1_000))
		}
		return append(out, fcSpend("UZS", 9, 18, 2_500))
	}
	with := func(list []forecastExpense, more ...forecastExpense) []forecastExpense { return append(list, more...) }
	nineteen := with(seventeen(), fcSpend("UZS", 11, 2, 10_000))
	twenty := with(seventeen(), fcSpend("UZS", 10, 1, 9_999), fcSpend("UZS", 11, 2, 10_000))
	oneOff := func(c ForecastCurrency, minor int64, n int) ForecastCurrency {
		c.OneOffMinor, c.OneOffCount = minor, n
		return c
	}
	for _, c := range []struct {
		name string
		w    forecastWindow
		in   forecastInput
		want []ForecastCurrency
	}{
		{
			// (150 000·92 + 7·920 000) ÷ (92·22) = 10 000 a day; scheduled and
			// future-dated amounts are spent only; rows outside the window
			// are ignored.
			"history basis", nov15, forecastInput{before: fcBefore("UZS"), expenses: []forecastExpense{
				fcSpend("UZS", 9, 10, 920_000), fcScheduled(fcSpend("UZS", 11, 3, 30_000)), fcSpend("UZS", 11, 5, 100_000),
				fcSpend("UZS", 11, 15, 50_000), fcSpend("UZS", 11, 20, 50_000), fcSpend("UZS", 7, 31, 999), fcSpend("UZS", 12, 1, 777),
			}},
			[]ForecastCurrency{fcur("UZS", ForecastBasisHistory, 92, 230_000, 10_000, 150_000)},
		},
		{
			// From the first expense day, 18 October: 14 days, h = 1 000;
			// (30 000·14 + 7·14 000) ÷ (14·22) = 1 681.8.
			"14 history days", nov15, forecastInput{expenses: []forecastExpense{
				fcSpend("UZS", 10, 18, 14_000), fcSpend("UZS", 11, 10, 30_000),
			}},
			[]ForecastCurrency{fcur("UZS", ForecastBasisHistory, 14, 30_000, 1_682, 25_227)},
		},
		{
			"13 history days: the month only", nov15, forecastInput{expenses: []forecastExpense{
				fcSpend("UZS", 10, 19, 13_000), fcSpend("UZS", 11, 10, 30_000),
			}},
			[]ForecastCurrency{fcur("UZS", ForecastBasisMonth, 0, 30_000, 2_000, 30_000)},
		},
		{
			// A scheduled expense is an expense: the history starts with it.
			"a scheduled first expense", nov15, forecastInput{expenses: []forecastExpense{
				fcScheduled(fcSpend("UZS", 10, 18, 14_000)), fcSpend("UZS", 11, 10, 30_000),
			}},
			[]ForecastCurrency{fcur("UZS", ForecastBasisHistory, 14, 30_000, 1_364, 20_455)},
		},
		{
			"month basis before the 7th", forecastOn(11, 6, 23, 0), forecastInput{expenses: []forecastExpense{fcSpend("UZS", 11, 2, 10_000)}},
			[]ForecastCurrency{},
		},
		{
			// 10 000 ÷ 7 = 1 428.6; × 23 days = 32 857.1.
			"month basis on the 7th", forecastOn(11, 7, 0, 5), forecastInput{expenses: []forecastExpense{fcSpend("UZS", 11, 2, 10_000)}},
			[]ForecastCurrency{fcur("UZS", ForecastBasisMonth, 0, 10_000, 1_429, 32_857)},
		},
		{
			"a negative pace is 0", nov15, forecastInput{before: fcBefore("UZS"), expenses: []forecastExpense{
				fcSpend("UZS", 9, 10, -5_000), fcSpend("UZS", 11, 3, -1_000),
			}},
			[]ForecastCurrency{fcur("UZS", ForecastBasisHistory, 92, -1_000, 0, 0)},
		},
		{
			// t = 8, 22 days left: 2/8 = 0.25 → 0 but 2·22/8 = 5.5 → 6; 4/8 =
			// 0.5 → 1, 4·22/8 = 11; 12/8 = 1.5 → 2, 12·22/8 = 33.
			"half up, month basis", forecastOn(11, 8, 12, 0), forecastInput{expenses: []forecastExpense{
				fcSpend("UZS", 11, 1, 2), fcSpend("USD", 11, 1, 4), fcSpend("EUR", 11, 1, 12),
			}},
			[]ForecastCurrency{
				fcur("EUR", ForecastBasisMonth, 0, 12, 2, 33), fcur("USD", ForecastBasisMonth, 0, 4, 1, 11),
				fcur("UZS", ForecastBasisMonth, 0, 2, 0, 6),
			},
		},
		{
			// 11·92 ÷ 2 024 = 0.5 → 1; × 15 = 7.5 → 8.
			"half up, history basis", nov15, forecastInput{before: fcBefore("UZS"), expenses: []forecastExpense{fcSpend("UZS", 11, 1, 11)}},
			[]ForecastCurrency{fcur("UZS", ForecastBasisHistory, 92, 11, 1, 8)},
		},
		{
			// 19 non-scheduled positive amounts: nothing is a one-off.
			// (10 000·92 + 7·19 500) ÷ 2 024 = 521.98.
			"19 amounts", nov15, forecastInput{before: fcBefore("UZS"), expenses: nineteen},
			[]ForecastCurrency{fcur("UZS", ForecastBasisHistory, 92, 10_000, 522, 7_830)},
		},
		{
			// A negative amount is not in the sample.
			"19 amounts and a refund", nov15, forecastInput{before: fcBefore("UZS"), expenses: with(nineteen, fcSpend("UZS", 11, 4, -500))},
			[]ForecastCurrency{fcur("UZS", ForecastBasisHistory, 92, 9_500, 499, 7_489)},
		},
		{
			// n = 20: p90 is the 18th smallest, 2 500; 10 000 ≥ 4 × 2 500 is a
			// one-off, 9 999 is not. 7·29 499 ÷ 2 024 = 102.02.
			"20 amounts", nov15, forecastInput{before: fcBefore("UZS"), expenses: twenty},
			[]ForecastCurrency{oneOff(fcur("UZS", ForecastBasisHistory, 92, 10_000, 102, 1_530), 10_000, 1)},
		},
		{
			// n = 21: p90 is the 19th smallest, 9 999. The history's 40 000 is
			// a one-off (left out of the history), November's 10 000 is not.
			// (10 000·92 + 7·29 499) ÷ 2 024 = 556.57; × 15 = 8 348.52.
			"21 amounts", nov15, forecastInput{before: fcBefore("UZS"), expenses: with(twenty, fcSpend("UZS", 8, 5, 40_000))},
			[]ForecastCurrency{fcur("UZS", ForecastBasisHistory, 92, 10_000, 557, 8_349)},
		},
		{
			// Scheduled and future-dated amounts are not in the sample; a
			// scheduled amount is never a one-off, a future-dated one is (and
			// is spent).
			"scheduled and future-dated", nov15, forecastInput{before: fcBefore("UZS"), expenses: with(twenty, func() []forecastExpense {
				out := []forecastExpense{fcSpend("UZS", 11, 20, 50_000), fcScheduled(fcSpend("UZS", 11, 3, 1_000_000))}
				for d := 1; d <= 30; d++ {
					out = append(out, fcScheduled(fcSpend("UZS", 8, d, 100_000)))
				}
				return out
			}()...)},
			[]ForecastCurrency{oneOff(fcur("UZS", ForecastBasisHistory, 92, 1_060_000, 102, 1_530), 60_000, 2)},
		},
		{
			// The last day: nothing is left.
			"the last day", forecastOn(11, 30, 23, 59), forecastInput{before: fcBefore("UZS"), expenses: []forecastExpense{fcSpend("UZS", 11, 10, 30_000)}},
			[]ForecastCurrency{fcur("UZS", ForecastBasisHistory, 92, 30_000, 811, 0)},
		},
	} {
		got := buildForecast(c.w, c.in).Currencies
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
	}
}

// Amounts at the ledger's limit, a hundred a day for 107 days: the products
// are beyond int64, the results are not.
func TestForecastHugeAmounts(t *testing.T) {
	const top = ledger.MaxAmountMinor
	var in forecastInput
	in.before = fcBefore("UZS")
	for d := fday(8, 1); !d.After(fday(11, 15)); d = d.AddDate(0, 0, 1) {
		for range 100 {
			in.expenses = append(in.expenses, forecastExpense{currency: "UZS", day: d, amount: top})
		}
	}
	// V = 1 500·top, history 9 200·top: daily = (1 500·92 + 7·9 200)·top ÷ 2 024 = 100·top.
	got := buildForecast(forecastOn(11, 15, 12, 0), in).Currencies
	want := []ForecastCurrency{fcur("UZS", ForecastBasisHistory, 92, 1_500*top, 100*top, 1_500*top)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}

	// 4 × p90 beyond int64 does not wrap around (which would make every
	// amount a one-off); the history's sum is beyond int64 too.
	in = forecastInput{before: fcBefore("UZS")}
	half := int64(math.MaxInt64 / 2)
	for d := 1; d <= 20; d++ {
		in.expenses = append(in.expenses, fcSpend("UZS", 9, d, half))
	}
	c := buildForecast(forecastOn(11, 15, 12, 0), in).Currencies
	if len(c) != 0 {
		t.Fatalf("history only is no currency: %+v", c)
	}
	in.budgets = map[string]int64{"UZS": 1}
	c = buildForecast(forecastOn(11, 15, 12, 0), in).Currencies
	hs := new(big.Int).Mul(big.NewInt(half), big.NewInt(20))
	num := new(big.Int).Mul(hs, big.NewInt(7))
	daily := new(big.Int).Quo(new(big.Int).Add(new(big.Int).Lsh(num, 1), big.NewInt(2024)), big.NewInt(2*2024))
	pace := new(big.Int).Mul(num, big.NewInt(15))
	pace.Quo(pace.Add(pace.Lsh(pace, 1), big.NewInt(2024)), big.NewInt(2*2024))
	if len(c) != 1 || c[0].OneOffCount != 0 || c[0].DailyPaceMinor != daily.Int64() || c[0].PaceMinor != pace.Int64() || c[0].ProjectedMinor != pace.Int64() {
		t.Fatalf("got %+v, want daily %v pace %v", c, daily, pace)
	}
}

func TestRoundHalfUp(t *testing.T) {
	huge := new(big.Int).Lsh(big.NewInt(1), 70)
	for _, c := range []struct {
		num, den *big.Int
		want     int64
	}{
		{big.NewInt(5), big.NewInt(2), 3},
		{big.NewInt(7), big.NewInt(2), 4},
		{big.NewInt(1), big.NewInt(3), 0},
		{big.NewInt(2), big.NewInt(3), 1},
		{big.NewInt(0), big.NewInt(3), 0},
		{big.NewInt(-5), big.NewInt(2), 0},
		{huge, big.NewInt(1), math.MaxInt64},
		{huge, new(big.Int).Lsh(big.NewInt(1), 10), 1 << 60},
	} {
		if got := roundHalfUp(c.num, c.den); got != c.want {
			t.Errorf("%v / %v = %d, want %d", c.num, c.den, got, c.want)
		}
	}
	if clampInt64(new(big.Int).Neg(huge)) != math.MinInt64 || clampInt64(big.NewInt(-7)) != -7 {
		t.Fatal("clampInt64")
	}
	var s s128
	s = s.add(math.MaxInt64).add(math.MaxInt64).add(math.MinInt64)
	if s.big().Cmp(big.NewInt(math.MaxInt64-1)) != 0 {
		t.Fatalf("s128: %v", s.big())
	}
}

func fcWeekly(day int) recur.Schedule { return recur.Schedule{Frequency: recur.Weekly, Weekday: day} }
func fcMonthly(day int) recur.Schedule {
	return recur.Schedule{Frequency: recur.Monthly, DayOfMonth: day}
}

func fcPaid(kind string, id int64, title string, due time.Time, amount *int64) ForecastPayment {
	return ForecastPayment{Kind: kind, ID: id, Title: title, DueOn: due.Format(time.DateOnly), AmountMinor: amount}
}

// Known payments on 15 November 2026 (1 November is a Sunday).
func TestForecastUpcoming(t *testing.T) {
	p := func(v int64) *int64 { return &v }
	internet, broken := int64(21), int64(23)
	in := forecastInput{
		before: fcBefore("UZS"),
		rules: []forecastRule{
			// Last paid in October: November's date is overdue.
			{id: 11, title: "Ijara", currency: "UZS", amount: p(3_000_000), schedule: fcMonthly(5), nextDue: fday(10, 5)},
			// Mondays from the 9th, at the latest payment's amount.
			{id: 12, title: "Bogʻcha", currency: "UZS", last: p(50_000), schedule: fcWeekly(1), nextDue: fday(11, 9)},
			// Paid for November: nothing; it pays the internet bill.
			{id: 13, title: "Internet", currency: "UZS", amount: p(90_000), schedule: fcMonthly(20), nextDue: fday(12, 20), service: &internet},
			// Never paid, no amount: unknown.
			{id: 14, title: "Sugʻurta", currency: "UZS", schedule: recur.Schedule{Frequency: recur.Yearly, DayOfMonth: 25, Month: 11}, nextDue: fday(11, 25)},
			// Sundays from the 1st, in dollars.
			{id: 15, title: "Obuna", currency: "USD", amount: p(1_000), schedule: fcWeekly(7), nextDue: fday(11, 1)},
			// A schedule that cannot be stored: no dates, but it still pays its bill.
			{id: 16, title: "Buzuq", currency: "UZS", amount: p(1), service: &broken, nextDue: fday(11, 1)},
			// Tuesdays from the 3rd.
			{id: 17, title: "Non", currency: "UZS", amount: p(2_000), schedule: fcWeekly(2), nextDue: fday(11, 3)},
			// Due next year.
			{id: 18, title: "Kelasi yil", currency: "UZS", amount: p(5), schedule: fcMonthly(1), nextDue: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)},
		},
		bills: []forecastBill{
			{id: 21, title: "Internet", currency: "UZS", billingDay: 20, amount: p(90_000)},
			{id: 22, title: "Gaz", currency: "UZS", billingDay: 9, amount: p(120_000)},
			{id: 23, title: "Issiq suv", currency: "UZS", billingDay: 9, amount: p(1)},
			{id: 24, title: "Elektr", currency: "UZS", billingDay: 5},
			{id: 20, title: "Suv", currency: "UZS", billingDay: 5, amount: p(10_000)},
		},
	}
	got := buildForecast(forecastOn(11, 15, 12, 0), in).Currencies
	usd := fcur("USD", ForecastBasisMonth, 0, 0, 0, 0)
	usd.Upcoming = []ForecastPayment{
		fcPaid(PaymentRecurring, 15, "Obuna", fday(11, 1), p(1_000)), fcPaid(PaymentRecurring, 15, "Obuna", fday(11, 8), p(1_000)),
		fcPaid(PaymentRecurring, 15, "Obuna", fday(11, 15), p(1_000)), fcPaid(PaymentRecurring, 15, "Obuna", fday(11, 22), p(1_000)),
		fcPaid(PaymentRecurring, 15, "Obuna", fday(11, 29), p(1_000)),
	}
	usd.UpcomingMinor, usd.UpcomingCount, usd.ProjectedMinor = 5_000, 5, 5_000
	uzs := fcur("UZS", ForecastBasisHistory, 92, 0, 0, 0)
	uzs.Upcoming = []ForecastPayment{
		fcPaid(PaymentRecurring, 17, "Non", fday(11, 3), p(2_000)),
		fcPaid(PaymentRecurring, 11, "Ijara", fday(11, 5), p(3_000_000)),
		fcPaid(PaymentUtility, 20, "Suv", fday(11, 5), p(10_000)),
		fcPaid(PaymentUtility, 24, "Elektr", fday(11, 5), nil),
		fcPaid(PaymentRecurring, 12, "Bogʻcha", fday(11, 9), p(50_000)),
		fcPaid(PaymentUtility, 22, "Gaz", fday(11, 9), p(120_000)),
		fcPaid(PaymentRecurring, 17, "Non", fday(11, 10), p(2_000)),
		fcPaid(PaymentRecurring, 12, "Bogʻcha", fday(11, 16), p(50_000)),
		fcPaid(PaymentRecurring, 17, "Non", fday(11, 17), p(2_000)),
		fcPaid(PaymentRecurring, 12, "Bogʻcha", fday(11, 23), p(50_000)),
		// Beyond the ten listed: Non on the 24th, Sugʻurta (unknown) on the
		// 25th, Bogʻcha on the 30th.
	}
	// 4 × 2 000 + 3 000 000 + 10 000 + 4 × 50 000 + 120 000.
	uzs.UpcomingMinor, uzs.UpcomingCount, uzs.UnknownCount, uzs.ProjectedMinor = 3_338_000, 13, 2, 3_338_000
	if want := []ForecastCurrency{usd, uzs}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	// Payments are copies: one rule's dates do not share an amount.
	*got[0].Upcoming[0].AmountMinor = 7
	if *got[0].Upcoming[1].AmountMinor != 1_000 || *in.rules[4].amount != 1_000 {
		t.Fatal("amounts shared")
	}

	// On the last day: today's date is still due; the pace adds nothing.
	in = forecastInput{before: fcBefore("UZS"), expenses: []forecastExpense{fcSpend("UZS", 11, 10, 30_000)},
		rules: []forecastRule{{id: 12, title: "Bogʻcha", currency: "UZS", amount: p(50_000), schedule: fcWeekly(1), nextDue: fday(11, 30)}}}
	got = buildForecast(forecastOn(11, 30, 22, 0), in).Currencies
	// (30 000·92) ÷ (92·37) = 810.8.
	last := fcur("UZS", ForecastBasisHistory, 92, 30_000, 811, 0)
	last.Upcoming = []ForecastPayment{fcPaid(PaymentRecurring, 12, "Bogʻcha", fday(11, 30), p(50_000))}
	last.UpcomingMinor, last.UpcomingCount, last.ProjectedMinor = 50_000, 1, 80_000
	if !reflect.DeepEqual(got, []ForecastCurrency{last}) {
		t.Fatalf("last day: %+v", got)
	}
}

// Which currencies are returned, and their order.
func TestForecastCurrencies(t *testing.T) {
	in := forecastInput{
		before:  fcBefore("GBP"),
		budgets: map[string]int64{"EUR": 100_00, "GBP": 50_00},
		expenses: []forecastExpense{
			fcSpend("UZS", 10, 10, 5_000), // history only: not returned
			fcSpend("USD", 11, 1, 10_00),
		},
	}
	eur := fcur("EUR", ForecastBasisMonth, 0, 0, 0, 0)
	eur.BudgetMinor = fcPtr(int64(100_00))
	gbp := fcur("GBP", ForecastBasisHistory, 92, 0, 0, 0)
	gbp.BudgetMinor = fcPtr(int64(50_00))
	usd := fcur("USD", ForecastBasisMonth, 0, 10_00, 67, 10_00) // 1 000 ÷ 15 = 66.7
	got := buildForecast(forecastOn(11, 15, 12, 0), in)
	if want := []ForecastCurrency{eur, gbp, usd}; !reflect.DeepEqual(got.Currencies, want) {
		t.Fatalf("got  %+v\nwant %+v", got.Currencies, want)
	}
	// On the 5th only the currency with a history can be forecast.
	got = buildForecast(forecastOn(11, 5, 12, 0), in)
	gbp.PaceMinor = 0
	if want := []ForecastCurrency{gbp}; !reflect.DeepEqual(got.Currencies, want) {
		t.Fatalf("on the 5th: %+v", got.Currencies)
	}
}

func fcPtr[T any](v T) *T { return &v }
