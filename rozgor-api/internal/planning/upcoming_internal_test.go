package planning

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/recur"
)

// Unless a test says otherwise the window is seen on Sunday 15 November 2026,
// 12:00 in Tashkent. Its Mondays are 2, 9, 16, 23 and 30 November, 7 and 14
// December.

// upOn is the window of days days seen at noon of a day of 2026 in Tashkent.
func upOn(days int, m time.Month, d int) upcomingWindow {
	w, err := newUpcomingWindow(days, time.Date(2026, m, d, 12, 0, 0, 0, forecastTZ))
	if err != nil {
		panic(err)
	}
	return w
}

// cday is a civil date.
func cday(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

// amt is a known amount.
func amt(v int64) *int64 { return &v }

// monthly and weekly are schedules (weekday 1: Monday).
func monthly(day int) recur.Schedule {
	return recur.Schedule{Frequency: recur.Monthly, DayOfMonth: day}
}

func weekly(wd int) recur.Schedule { return recur.Schedule{Frequency: recur.Weekly, Weekday: wd} }

// upRow is an expected row: base (kind, id, title, …) due on due for count
// dates of amount; overdue when due is before today.
func upRow(base UpcomingPayment, today, due string, count int, amount *int64) UpcomingPayment {
	base.DueOn, base.Overdue, base.Count, base.AmountMinor = due, due < today, count, amount
	return base
}

// showRows prints rows with their pointers followed.
func showRows(rows []UpcomingPayment) string {
	var b strings.Builder
	opt := func(p any) string {
		switch v := p.(type) {
		case *int64:
			if v != nil {
				return fmt.Sprint(*v)
			}
		case *int:
			if v != nil {
				return fmt.Sprint(*v)
			}
		case *string:
			if v != nil {
				return fmt.Sprintf("%q", *v)
			}
		}
		return "nil"
	}
	for _, r := range rows {
		fmt.Fprintf(&b, "\n  %s %d circle=%s round=%s %q detail=%s %s %s %s overdue=%v ×%d amount=%s",
			r.Kind, r.ID, opt(r.CircleID), opt(r.Round), r.Title, opt(r.Detail), r.Direction, r.Currency, r.DueOn,
			r.Overdue, r.Count, opt(r.AmountMinor))
	}
	return b.String()
}

func sameRows(got, want []UpcomingPayment) bool {
	return showRows(got) == showRows(want)
}

func checkRows(t *testing.T, name string, got, want []UpcomingPayment) {
	t.Helper()
	if !sameRows(got, want) {
		t.Errorf("%s:\n got%s\nwant%s", name, showRows(got), showRows(want))
	}
}

func TestUpcomingWindow(t *testing.T) {
	for _, c := range []struct {
		days          int
		now           time.Time
		today, thru   string
		months        []time.Time
		debtsFromDate string
	}{
		{30, time.Date(2026, 11, 15, 12, 0, 0, 0, forecastTZ), "2026-11-15", "2026-12-14",
			[]time.Time{cday(2026, 11, 1), cday(2026, 12, 1)}, "2026-09-01"},
		{1, time.Date(2026, 11, 15, 12, 0, 0, 0, forecastTZ), "2026-11-15", "2026-11-15", []time.Time{cday(2026, 11, 1)}, "2026-09-01"},
		// 62 days from 31 January reach 2 April: four calendar months.
		{62, time.Date(2027, 1, 31, 9, 0, 0, 0, forecastTZ), "2027-01-31", "2027-04-02",
			[]time.Time{cday(2027, 1, 1), cday(2027, 2, 1), cday(2027, 3, 1), cday(2027, 4, 1)}, "2026-11-01"},
		// 00:30 on 1 December in Tashkent is still 30 November in UTC.
		{2, time.Date(2026, 12, 1, 0, 30, 0, 0, forecastTZ), "2026-12-01", "2026-12-02", []time.Time{cday(2026, 12, 1)}, "2026-10-01"},
	} {
		w, err := newUpcomingWindow(c.days, c.now)
		if err != nil {
			t.Fatal(err)
		}
		from := w.debtsFrom(forecastTZ)
		if got := buildUpcoming(w, upcomingInput{}); got.Today != c.today || got.Through != c.thru || got.Days != c.days ||
			got.Items == nil || len(got.Items) != 0 || got.More != 0 || got.Currencies == nil || len(got.Currencies) != 0 ||
			fmt.Sprint(w.months()) != fmt.Sprint(c.months) ||
			!from.Equal(time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, forecastTZ)) || from.Format(time.DateOnly) != c.debtsFromDate {
			t.Errorf("%d days on %v: %+v, months %v, debts from %v", c.days, c.now, got, w.months(), from)
		}
	}
	for _, days := range []int{0, -1, 63, 1000} {
		_, err := newUpcomingWindow(days, time.Now())
		var ve *access.ValidationError
		if !errors.As(err, &ve) || ve.Fields["days"] != access.ReasonOutOfRange {
			t.Errorf("%d days: %v", days, err)
		}
	}
}

// countDates agrees with walking the schedule, and is quick for a rule due in
// 1900.
func TestCountDates(t *testing.T) {
	walk := func(s recur.Schedule, first, end time.Time) int {
		n := 0
		for d := first; d.Before(end); d = s.Next(d) {
			n++
		}
		return n
	}
	schedules := []recur.Schedule{
		weekly(1), weekly(7), monthly(1), monthly(15), monthly(28),
		{Frequency: recur.Yearly, Month: 2, DayOfMonth: 28}, {Frequency: recur.Yearly, Month: 12, DayOfMonth: 1},
	}
	for _, s := range schedules {
		first := s.FirstOnOrAfter(cday(2023, 12, 30))
		for end := cday(2023, 12, 1); end.Before(cday(2027, 3, 1)); end = end.AddDate(0, 0, 1) {
			if got, want := countDates(s, first, end), walk(s, first, end); got != want {
				t.Fatalf("%+v from %v before %v: %d, want %d", s, first, end, got, want)
			}
		}
	}
	// 46 339 days from Monday 1 January 1900 to 15 November 2026.
	if got := countDates(weekly(1), cday(1900, 1, 1), cday(2026, 11, 15)); got != 6620 {
		t.Fatalf("weekly since 1900: %d", got)
	}
}

func TestUpcomingRecurring(t *testing.T) {
	const today = "2026-11-15"
	w := upOn(30, 11, 15) // through 14 December
	rent := UpcomingPayment{Kind: PaymentRecurring, ID: 1, Title: "Ijara", Direction: DirectionOut, Currency: "UZS"}
	club := UpcomingPayment{Kind: PaymentRecurring, ID: 2, Title: "Toʻgarak", Direction: DirectionOut, Currency: "UZS"}
	salary := UpcomingPayment{Kind: PaymentRecurring, ID: 3, Title: "Avans", Direction: DirectionIn, Currency: "UZS"}
	net := UpcomingPayment{Kind: PaymentRecurring, ID: 4, Title: "Internet", Direction: DirectionOut, Currency: "USD"}
	in := upcomingInput{rules: []upcomingRule{
		// Monthly on the 20th, two months behind: September and October are
		// one overdue row; December's 20th is after through.
		{id: 1, title: "Ijara", currency: "UZS", amount: amt(3_000_000), schedule: monthly(20), nextDue: cday(2026, 9, 20)},
		// Weekly on Mondays, paid through 2 November: the 9th is overdue.
		{id: 2, title: "Toʻgarak", currency: "UZS", last: amt(50_000), schedule: weekly(1), nextDue: cday(2026, 11, 9)},
		// An income without an amount nor a payment: unknown.
		{id: 3, title: "Avans", currency: "UZS", income: true, schedule: monthly(25), nextDue: cday(2026, 11, 25)},
		// Its own amount wins over the last payment's; due today, not overdue.
		{id: 4, title: "Internet", currency: "USD", amount: amt(15_00), last: amt(14_00), schedule: monthly(15), nextDue: cday(2026, 11, 15)},
		// Yearly, due after through: no row. Not on the schedule: moved onto it.
		{id: 5, title: "Soliq", currency: "UZS", amount: amt(1), schedule: recur.Schedule{Frequency: recur.Yearly, Month: 12, DayOfMonth: 15},
			nextDue: cday(2026, 12, 1)},
		// Never stored so: nothing.
		{id: 6, title: "Buzuq", currency: "UZS", amount: amt(1), schedule: recur.Schedule{Frequency: "daily"}, nextDue: cday(2026, 11, 1)},
	}}
	got := buildUpcoming(w, in)
	checkRows(t, "rows", got.Items, []UpcomingPayment{
		upRow(rent, today, "2026-09-20", 2, amt(3_000_000)),
		upRow(club, today, "2026-11-09", 1, amt(50_000)),
		upRow(net, today, "2026-11-15", 1, amt(15_00)),
		upRow(club, today, "2026-11-16", 1, amt(50_000)),
		upRow(rent, today, "2026-11-20", 1, amt(3_000_000)),
		upRow(club, today, "2026-11-23", 1, amt(50_000)),
		upRow(salary, today, "2026-11-25", 1, nil),
		upRow(club, today, "2026-11-30", 1, amt(50_000)),
		upRow(club, today, "2026-12-07", 1, amt(50_000)),
		upRow(club, today, "2026-12-14", 1, amt(50_000)),
	})
	want := []UpcomingCurrency{
		{Currency: "UZS", OutMinor: 3*3_000_000 + 6*50_000, UnknownCount: 1},
		{Currency: "USD", OutMinor: 15_00},
	}
	if fmt.Sprint(got.Currencies) != fmt.Sprint(want) {
		t.Fatalf("currencies %+v, want %+v", got.Currencies, want)
	}

	// The rule due on Monday 14 December is listed on a 30-day window from
	// the 15th, not on a 29-day one.
	if got := buildUpcoming(upOn(29, 11, 15), upcomingInput{rules: in.rules[1:2]}); len(got.Items) != 5 || got.Items[4].DueOn != "2026-12-07" {
		t.Fatalf("29 days:%s", showRows(got.Items))
	}
}

func TestUpcomingUtility(t *testing.T) {
	const today = "2026-11-15"
	w := upOn(62, 11, 15) // through 15 January 2027
	gas := UpcomingPayment{Kind: PaymentUtility, ID: 10, Title: "Gaz", Detail: fcPtr("Uy"), Direction: DirectionOut, Currency: "UZS"}
	water := UpcomingPayment{Kind: PaymentUtility, ID: 11, Title: "Suv", Detail: fcPtr("Dacha"), Direction: DirectionOut, Currency: "UZS"}
	bill := func(id int64, title, property string, day int, month time.Time, amount *int64) upcomingBill {
		return upcomingBill{id: id, title: title, property: property, currency: "UZS", billingDay: day, month: month, amount: amount}
	}
	in := upcomingInput{
		rules: []upcomingRule{
			// An active expense rule pays the power bill: it comes as the rule.
			{id: 1, title: "Elektr", currency: "UZS", amount: amt(90_000), schedule: monthly(5), nextDue: cday(2026, 12, 5), service: fcPtr(int64(12))},
			// An income rule linked to the water service does not stand for it.
			{id: 2, title: "Qaytim", currency: "UZS", income: true, amount: amt(1), schedule: monthly(1), nextDue: cday(2027, 2, 1), service: fcPtr(int64(11))},
		},
		bills: []upcomingBill{
			// Gas, billed on the 10th: November's is overdue, December's and
			// January's are due.
			bill(10, "Gaz", "Uy", 10, cday(2026, 11, 1), amt(120_000)),
			bill(10, "Gaz", "Uy", 10, cday(2026, 12, 1), amt(120_000)),
			bill(10, "Gaz", "Uy", 10, cday(2027, 1, 1), amt(120_000)),
			// Water, billed on the 20th, never paid: December's bill is paid
			// (no row), January's 20th is after through.
			bill(11, "Suv", "Dacha", 20, cday(2026, 11, 1), nil),
			bill(11, "Suv", "Dacha", 20, cday(2027, 1, 1), nil),
			// The rule's service; an earlier month's bill; a broken billing day.
			bill(12, "Elektr", "Uy", 5, cday(2026, 12, 1), amt(80_000)),
			bill(13, "Eski", "Uy", 3, cday(2026, 10, 1), amt(1)),
			bill(14, "Buzuq", "Uy", 31, cday(2026, 12, 1), amt(1)),
		},
	}
	rule := UpcomingPayment{Kind: PaymentRecurring, ID: 1, Title: "Elektr", Direction: DirectionOut, Currency: "UZS"}
	got := buildUpcoming(w, in)
	checkRows(t, "rows", got.Items, []UpcomingPayment{
		upRow(gas, today, "2026-11-10", 1, amt(120_000)),
		upRow(water, today, "2026-11-20", 1, nil),
		upRow(rule, today, "2026-12-05", 1, amt(90_000)),
		upRow(gas, today, "2026-12-10", 1, amt(120_000)),
		upRow(rule, today, "2027-01-05", 1, amt(90_000)),
		upRow(gas, today, "2027-01-10", 1, amt(120_000)),
	})
}

func TestUpcomingDebts(t *testing.T) {
	const today = "2026-11-15"
	w := upOn(62, 11, 15) // through 15 January 2027: plan days 10 November (F), 10 December, 10 January
	plan := func(p int64) *debtPlan { return &debtPlan{amount: p, day: 10} }
	paid := func(m time.Month, d int, amount int64) debtReduction {
		y := 2026
		if m < 3 {
			y = 2027
		}
		return debtReduction{day: cday(y, m, d), amount: amount}
	}
	shop := UpcomingPayment{Kind: PaymentDebt, ID: 7, Title: "Doʻkon", Detail: fcPtr("Muzlatkich"), Direction: DirectionOut, Currency: "UZS"}
	debt := func(balance int64, p *debtPlan, opened time.Time, reductions ...debtReduction) upcomingDebt {
		return upcomingDebt{id: 7, title: "Doʻkon", detail: "Muzlatkich", currency: "UZS", balance: balance, openedOn: opened, plan: p, reductions: reductions}
	}
	opened := cday(2026, 8, 25)
	for _, c := range []struct {
		name string
		w    upcomingWindow
		d    upcomingDebt
		want []UpcomingPayment
	}{
		{"no payment: F overdue, then every plan date", w, debt(1_000, plan(300), opened), []UpcomingPayment{
			upRow(shop, today, "2026-11-10", 1, amt(300)), upRow(shop, today, "2026-12-10", 1, amt(300)), upRow(shop, today, "2027-01-10", 1, amt(300)),
		}},
		{"paid F, then December early", w, debt(400, plan(300), opened, paid(10, 12, 300), paid(11, 12, 300)), []UpcomingPayment{
			upRow(shop, today, "2027-01-10", 1, amt(300)),
		}},
		{"a late payment covers F first, the rest goes to December", w, debt(550, plan(300), opened, paid(11, 14, 450)), []UpcomingPayment{
			upRow(shop, today, "2026-12-10", 1, amt(150)), upRow(shop, today, "2027-01-10", 1, amt(300)),
		}},
		{"a partial payment leaves the rest", w, debt(900, plan(300), opened, paid(11, 12, 100)), []UpcomingPayment{
			upRow(shop, today, "2026-11-10", 1, amt(200)), upRow(shop, today, "2026-12-10", 1, amt(300)), upRow(shop, today, "2027-01-10", 1, amt(300)),
		}},
		{"the last installment is smaller", w, debt(400, plan(300), opened), []UpcomingPayment{
			upRow(shop, today, "2026-11-10", 1, amt(300)), upRow(shop, today, "2026-12-10", 1, amt(100)),
		}},
		{"the balance runs out", w, debt(300, plan(300), opened), []UpcomingPayment{
			upRow(shop, today, "2026-11-10", 1, amt(300)),
		}},
		{"paid off early: nothing left", w, debt(0, plan(300), opened, paid(11, 1, 900)), nil},
		{"opened after the last plan date: nothing overdue", w, debt(1_000, plan(300), cday(2026, 11, 12)), []UpcomingPayment{
			upRow(shop, today, "2026-12-10", 1, amt(300)), upRow(shop, today, "2027-01-10", 1, amt(300)),
		}},
		{"opened on a plan day: the first plan date is a month later", w, debt(1_000, plan(300), cday(2026, 11, 10)), []UpcomingPayment{
			upRow(shop, today, "2026-12-10", 1, amt(300)), upRow(shop, today, "2027-01-10", 1, amt(300)),
		}},
		{"opened in October: F is 10 November, nothing before it", w, debt(1_000, plan(300), cday(2026, 10, 3)), []UpcomingPayment{
			upRow(shop, today, "2026-11-10", 1, amt(300)), upRow(shop, today, "2026-12-10", 1, amt(300)), upRow(shop, today, "2027-01-10", 1, amt(300)),
		}},
		// R counts after 10 October (F − 1 month) only; a future-dated payment
		// counts too.
		{"R's bounds", w, debt(1_000, plan(300), opened, paid(10, 10, 300), paid(10, 11, 100), paid(12, 20, 300)), []UpcomingPayment{
			upRow(shop, today, "2026-12-10", 1, amt(200)), upRow(shop, today, "2027-01-10", 1, amt(300)),
		}},
		{"the first plan date after through", upOn(30, 11, 15), debt(1_000, plan(300), cday(2026, 12, 20)), nil},
		// Seen on a plan day: F is the month before, today's is due today.
		{"today is a plan day", upOn(1, 12, 10), debt(1_000, plan(300), opened), []UpcomingPayment{
			upRow(shop, "2026-12-10", "2026-11-10", 1, amt(300)), upRow(shop, "2026-12-10", "2026-12-10", 1, amt(300)),
		}},
		{"a plan's due date gives no row", w, func() upcomingDebt {
			d := debt(300, plan(300), opened)
			d.dueOn = fcPtr(cday(2026, 12, 1))
			return d
		}(), []UpcomingPayment{upRow(shop, today, "2026-11-10", 1, amt(300))}},
	} {
		got := buildUpcoming(c.w, upcomingInput{debts: []upcomingDebt{c.d}})
		checkRows(t, c.name, got.Items, c.want)
	}

	// Without a plan: the due date, for the whole balance; lent is in; an
	// empty title is no detail.
	lent := UpcomingPayment{Kind: PaymentDebt, ID: 8, Title: "Akmal", Direction: DirectionIn, Currency: "USD"}
	due := func(id int64, on time.Time, balance int64) upcomingDebt {
		return upcomingDebt{id: id, lent: true, title: "Akmal", currency: "USD", balance: balance, openedOn: opened, dueOn: &on}
	}
	got := buildUpcoming(w, upcomingInput{debts: []upcomingDebt{
		due(8, cday(2026, 10, 1), 500), due(9, cday(2026, 12, 31), 700), due(10, cday(2027, 1, 16), 900), due(11, cday(2026, 12, 1), 0),
		{id: 12, title: "Akmal", currency: "USD", balance: 1, openedOn: opened}, // neither plan nor due date (never listed by the query)
	}})
	lent9 := lent
	lent9.ID = 9
	checkRows(t, "due dates", got.Items, []UpcomingPayment{
		upRow(lent, today, "2026-10-01", 1, amt(500)), upRow(lent9, today, "2026-12-31", 1, amt(700)),
	})

	// A lent debt with a plan is in.
	d := debt(300, plan(300), opened)
	d.lent = true
	in := shop
	in.Direction = DirectionIn
	checkRows(t, "lent plan", buildUpcoming(w, upcomingInput{debts: []upcomingDebt{d}}).Items, []UpcomingPayment{upRow(in, today, "2026-11-10", 1, amt(300))})

	// Huge amounts do not overflow: R and the balance are capped.
	huge := debt(math.MaxInt64, plan(math.MaxInt64), opened, paid(11, 1, math.MaxInt64), paid(11, 2, math.MaxInt64))
	if got := buildUpcoming(w, upcomingInput{debts: []upcomingDebt{huge}}); len(got.Items) != 0 {
		t.Fatalf("huge:%s", showRows(got.Items))
	}
}

func TestUpcomingPocket(t *testing.T) {
	const today = "2026-11-15"
	w := upOn(30, 11, 15)
	ali := UpcomingPayment{Kind: PaymentPocket, ID: 20, Title: "Ali", Direction: DirectionTransfer, Currency: "UZS"}
	vali := UpcomingPayment{Kind: PaymentPocket, ID: 21, Title: "Vali", Direction: DirectionTransfer, Currency: "UZS"}
	got := buildUpcoming(w, upcomingInput{pockets: []upcomingPocket{
		// Weekly on Mondays from 2 November, ending on 23 November.
		{id: 20, child: "Ali", currency: "UZS", amount: 20_000, schedule: weekly(1), nextDue: cday(2026, 11, 2), endsOn: fcPtr(cday(2026, 11, 23))},
		// Ending before today: one overdue date and nothing more.
		{id: 21, child: "Vali", currency: "UZS", amount: 5_000, schedule: weekly(1), nextDue: cday(2026, 11, 9), endsOn: fcPtr(cday(2026, 11, 12))},
		// Monthly on the 1st, no end.
		{id: 22, child: "Ali", currency: "UZS", amount: 100_000, schedule: monthly(1), nextDue: cday(2026, 12, 1)},
	}})
	ali22 := ali
	ali22.ID = 22
	checkRows(t, "rows", got.Items, []UpcomingPayment{
		upRow(ali, today, "2026-11-02", 2, amt(20_000)),
		upRow(vali, today, "2026-11-09", 1, amt(5_000)),
		upRow(ali, today, "2026-11-16", 1, amt(20_000)),
		upRow(ali, today, "2026-11-23", 1, amt(20_000)),
		upRow(ali22, today, "2026-12-01", 1, amt(100_000)),
	})
	if want := []UpcomingCurrency{{Currency: "UZS", TransferMinor: 4*20_000 + 5_000 + 100_000}}; fmt.Sprint(got.Currencies) != fmt.Sprint(want) {
		t.Fatalf("currencies %+v", got.Currencies)
	}
}

func TestUpcomingGaps(t *testing.T) {
	const today = "2026-11-15"
	w := upOn(30, 11, 15)
	round := func(gap int64, no int, due time.Time, recipient string) upcomingRound {
		return upcomingRound{gap: gap, circle: 3, title: "Gap", currency: "UZS", contribution: 100, round: no, dueOn: due, label: recipient, payers: 3}
	}
	mine := func(r upcomingRound, received int64) upcomingRound {
		r.mine, r.received, r.label = true, received, "Biz"
		return r
	}
	paid := func(r upcomingRound) upcomingRound {
		r.paid = true
		return r
	}
	rounds := []upcomingRound{
		// Gap 30 (the rounds in any order): rounds 1 and 3 are unpaid and
		// overdue — one row, the oldest; round 2 is paid; round 4 is ours
		// with one payment of three; round 5 is unpaid and due.
		round(30, 3, cday(2026, 11, 5), "Uchinchi"),
		round(30, 1, cday(2026, 9, 5), "Birinchi"),
		paid(round(30, 2, cday(2026, 10, 5), "Ikkinchi")),
		mine(round(30, 4, cday(2026, 11, 20), ""), 100),
		round(30, 5, cday(2026, 12, 5), "Beshinchi"),
		round(30, 6, cday(2027, 1, 5), "Oltinchi"), // after through (never listed by the query)
		// Gap 31: our overdue round, still owed in part; a fully paid one of
		// ours; one round of another household, overdue.
		mine(round(31, 1, cday(2026, 10, 1), ""), 200),
		mine(round(31, 2, cday(2026, 11, 1), ""), 300),
		round(31, 3, cday(2026, 11, 8), "Qoʻshni"),
	}
	gap := func(id int64, no int, dir string, detail *string) UpcomingPayment {
		return UpcomingPayment{Kind: PaymentGap, ID: id, CircleID: fcPtr(int64(3)), Round: fcPtr(no), Title: "Gap", Detail: detail, Direction: dir, Currency: "UZS"}
	}
	got := buildUpcoming(w, upcomingInput{rounds: rounds})
	checkRows(t, "rows", got.Items, []UpcomingPayment{
		upRow(gap(30, 1, DirectionOut, fcPtr("Birinchi")), today, "2026-09-05", 2, amt(100)),
		upRow(gap(31, 1, DirectionIn, nil), today, "2026-10-01", 1, amt(100)),
		upRow(gap(31, 3, DirectionOut, fcPtr("Qoʻshni")), today, "2026-11-08", 1, amt(100)),
		upRow(gap(30, 4, DirectionIn, nil), today, "2026-11-20", 1, amt(200)),
		upRow(gap(30, 5, DirectionOut, fcPtr("Beshinchi")), today, "2026-12-05", 1, amt(100)),
	})
	if want := []UpcomingCurrency{{Currency: "UZS", OutMinor: 400, InMinor: 300}}; fmt.Sprint(got.Currencies) != fmt.Sprint(want) {
		t.Fatalf("currencies %+v", got.Currencies)
	}
}

// One day of every kind, the cap and the totals over every row.
func TestUpcomingOrderAndTotals(t *testing.T) {
	const today = "2026-11-15"
	w := upOn(30, 11, 15)
	day := cday(2026, 11, 20)
	in := upcomingInput{
		rules: []upcomingRule{
			{id: 9, title: "B", currency: "UZS", amount: amt(1), schedule: monthly(20), nextDue: day},
			{id: 8, title: "A", currency: "UZS", amount: amt(2), schedule: monthly(20), nextDue: day},
		},
		bills:   []upcomingBill{{id: 1, title: "Gaz", currency: "EUR", billingDay: 20, month: cday(2026, 11, 1)}},
		debts:   []upcomingDebt{{id: 1, title: "Doʻkon", currency: "USD", balance: 7, openedOn: cday(2026, 1, 1), dueOn: &day}},
		pockets: []upcomingPocket{{id: 1, child: "Ali", currency: "UZS", amount: 4, schedule: monthly(20), nextDue: day}},
		rounds: []upcomingRound{
			{gap: 1, circle: 2, title: "Gap", currency: "UZS", contribution: 5, round: 3, dueOn: day, label: "X", payers: 1},
			{gap: 1, circle: 2, title: "Gap", currency: "UZS", contribution: 5, round: 2, dueOn: day, label: "Y", payers: 1},
		},
	}
	got := buildUpcoming(w, in)
	var kinds []string
	for _, r := range got.Items {
		kinds = append(kinds, fmt.Sprintf("%s/%d/%d", r.Kind, r.ID, roundOf(r)))
	}
	if strings.Join(kinds, " ") != "recurring/8/0 recurring/9/0 utility/1/0 debt/1/0 pocket/1/0 gap/1/2 gap/1/3" {
		t.Fatalf("order %v", kinds)
	}
	want := []UpcomingCurrency{
		{Currency: "UZS", OutMinor: 1 + 2 + 5 + 5, TransferMinor: 4},
		{Currency: "EUR", UnknownCount: 1},
		{Currency: "USD", OutMinor: 7},
	}
	if fmt.Sprint(got.Currencies) != fmt.Sprint(want) {
		t.Fatalf("currencies %+v", got.Currencies)
	}

	// 50 weekly rules: 250 rows, 200 listed, totals over all; one rule far
	// behind is overdue many times (amount × count, capped at int64).
	var rules []upcomingRule
	for i := range 50 {
		rules = append(rules, upcomingRule{id: int64(i + 1), title: "R", currency: "UZS", amount: amt(10), schedule: weekly(1), nextDue: cday(2026, 11, 16)})
	}
	got = buildUpcoming(w, upcomingInput{rules: rules})
	if len(got.Items) != UpcomingMaxItems || got.More != 50 || got.Items[199].DueOn != "2026-12-07" || got.Items[199].ID != 50 ||
		fmt.Sprint(got.Currencies) != fmt.Sprint([]UpcomingCurrency{{Currency: "UZS", OutMinor: 250 * 10}}) {
		t.Fatalf("capped: %d items, more %d, last %+v, %+v", len(got.Items), got.More, got.Items[len(got.Items)-1], got.Currencies)
	}
	behind := upcomingRule{id: 1, title: "R", currency: "UZS", amount: amt(1_000), schedule: weekly(1), nextDue: cday(2026, 11, 2)}
	r := UpcomingPayment{Kind: PaymentRecurring, ID: 1, Title: "R", Direction: DirectionOut, Currency: "UZS"}
	got = buildUpcoming(w, upcomingInput{rules: []upcomingRule{behind}})
	if !sameRows(got.Items[:1], []UpcomingPayment{upRow(r, today, "2026-11-02", 2, amt(1_000))}) || got.Currencies[0].OutMinor != 7*1_000 {
		t.Fatalf("behind:%s %+v", showRows(got.Items), got.Currencies)
	}
	behind.amount, behind.nextDue = amt(math.MaxInt64/2), cday(1900, 1, 1)
	got = buildUpcoming(w, upcomingInput{rules: []upcomingRule{behind}})
	if got.Items[0].Count != 6620 || got.Currencies[0].OutMinor != math.MaxInt64 {
		t.Fatalf("since 1900: %+v %+v", got.Items[0], got.Currencies)
	}
}
