package planning

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

func TestNetWorthWindow(t *testing.T) {
	tk := location("Asia/Tashkent")
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	for _, c := range []struct {
		name   string
		months int
		now    time.Time
		first  time.Time // the first month's first day
		days   []string  // the points' days: the first and the last two
	}{
		{"one month", 1, time.Date(2026, 11, 15, 12, 0, 0, 0, tk), day(2026, 11, 1), []string{"2026-11-15"}},
		{"across a year", 3, time.Date(2027, 1, 1, 0, 0, 0, 0, tk), day(2026, 11, 1), []string{"2026-11-30", "2026-12-31", "2027-01-01"}},
		{"a leap February", 2, time.Date(2028, 3, 31, 23, 59, 0, 0, tk), day(2028, 2, 1), []string{"2028-02-29", "2028-02-29", "2028-03-31"}},
		{"24 months", 24, time.Date(2026, 12, 21, 9, 0, 0, 0, tk), day(2025, 1, 1), []string{"2025-01-31", "2026-11-30", "2026-12-21"}},
	} {
		w, err := newNetWorthWindow(c.months, c.now)
		if err != nil || len(w.months) != c.months || !w.months[0].Equal(c.first) {
			t.Errorf("%s: %+v %v", c.name, w, err)
			continue
		}
		got := []string{w.day(0).Format(time.DateOnly)}
		if c.months > 1 {
			got = append(got, w.day(c.months-2).Format(time.DateOnly), w.day(c.months-1).Format(time.DateOnly))
		}
		if !reflect.DeepEqual(got, c.days) {
			t.Errorf("%s: days %v, want %v", c.name, got, c.days)
		}
		for i := 1; i < c.months; i++ {
			if !w.months[i].Equal(w.months[i-1].AddDate(0, 1, 0)) {
				t.Errorf("%s: month %d is %v after %v", c.name, i, w.months[i], w.months[i-1])
			}
		}
	}
	var ve *access.ValidationError
	for _, n := range []int{0, -1, 25, 1 << 40} {
		if _, err := newNetWorthWindow(n, time.Now()); !errors.As(err, &ve) || ve.Fields["months"] != access.ReasonOutOfRange {
			t.Errorf("%d months: %v", n, err)
		}
	}

	// The bounds are the months' local midnights and the end of today; the
	// household's zone decides them.
	w, _ := newNetWorthWindow(2, time.Date(2026, 11, 15, 23, 30, 0, 0, tk))
	want := []time.Time{time.Date(2026, 10, 1, 0, 0, 0, 0, tk), time.Date(2026, 11, 1, 0, 0, 0, 0, tk), time.Date(2026, 11, 16, 0, 0, 0, 0, tk)}
	got := w.bounds(tk)
	if len(got) != len(want) {
		t.Fatalf("bounds %v", got)
	}
	for i := range want {
		if !got[i].Equal(want[i]) {
			t.Errorf("bound %d: %v, want %v", i, got[i], want[i])
		}
	}
	if b := w.bounds(time.UTC); !b[0].Equal(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)) || b[0].Equal(want[0]) {
		t.Errorf("UTC bounds %v", b)
	}
}

// acc and debt are NetWorthMovements rows.
func acc(cur, typ string, bucket int32, amount int64) db.NetWorthMovementsRow {
	return db.NetWorthMovementsRow{Currency: cur, AccountType: typ, Bucket: bucket, AmountMinor: amount}
}

func debt(cur, direction string, bucket int32, amount int64) db.NetWorthMovementsRow {
	return db.NetWorthMovementsRow{Currency: cur, Direction: direction, Bucket: bucket, AmountMinor: amount}
}

// pos is a position from its byType and debt legs (as posted).
func pos(cur string, t NetWorthByType, lent, borrowed int64) NetWorthPosition {
	accounts := t.Cash + t.Card + t.Deposit + t.Ewallet + t.Other
	return NetWorthPosition{Currency: cur, NetMinor: accounts + lent + borrowed, AccountsMinor: accounts, ReceivableMinor: lent, PayableMinor: -borrowed, ByType: t}
}

func TestBuildNetWorth(t *testing.T) {
	now := time.Date(2026, 11, 15, 12, 0, 0, 0, location("Asia/Tashkent"))
	w3, _ := newNetWorthWindow(3, now)
	month := func(label, date string, complete bool, positions ...NetWorthPosition) NetWorthMonth {
		if positions == nil {
			positions = []NetWorthPosition{}
		}
		return NetWorthMonth{Month: label, Date: date, Complete: complete, Rates: map[string]string{}, Positions: positions}
	}
	for _, c := range []struct {
		name  string
		w     netWorthWindow
		moves []db.NetWorthMovementsRow
		want  NetWorth
	}{
		{
			name: "nothing at all",
			w:    w3,
			want: NetWorth{AsOf: "2026-11-15", Currencies: []string{}, Months: []NetWorthMonth{
				month("2026-09", "2026-09-30", true), month("2026-10", "2026-10-31", true), month("2026-11", "2026-11-15", false),
			}},
		},
		{
			// The history before the window opens every point; each month adds
			// its own; the current one is partial. Debts: lent is the
			// receivable, borrowed the payable negated.
			name: "running sums",
			w:    w3,
			moves: []db.NetWorthMovementsRow{
				acc("UZS", "cash", 0, 1_000_000), acc("UZS", "deposit", 0, 500_000), debt("UZS", "lent", 0, 70_000),
				acc("UZS", "cash", 1, -200_000), acc("UZS", "card", 1, 300_000),
				debt("UZS", "borrowed", 2, -40_000), acc("UZS", "ewallet", 2, 5_000), acc("UZS", "other", 2, 1),
				acc("UZS", "cash", 3, 20_000), debt("UZS", "lent", 3, -20_000),
			},
			want: NetWorth{AsOf: "2026-11-15", Currencies: []string{"UZS"}, Months: []NetWorthMonth{
				month("2026-09", "2026-09-30", true, pos("UZS", NetWorthByType{Cash: 800_000, Card: 300_000, Deposit: 500_000}, 70_000, 0)),
				month("2026-10", "2026-10-31", true, pos("UZS", NetWorthByType{Cash: 800_000, Card: 300_000, Deposit: 500_000, Ewallet: 5_000, Other: 1}, 70_000, -40_000)),
				month("2026-11", "2026-11-15", false, pos("UZS", NetWorthByType{Cash: 820_000, Card: 300_000, Deposit: 500_000, Ewallet: 5_000, Other: 1}, 50_000, -40_000)),
			}},
		},
		{
			// UZS first, then by code. A currency zero at every point (spent
			// before the window, back to zero inside it) is left out; one that
			// nets to zero across types is not (its components are not zero);
			// one that only appears later is zero before, listed all along.
			// Buckets beyond the window (none come from SQL) are ignored.
			name: "currencies",
			w:    w3,
			moves: []db.NetWorthMovementsRow{
				acc("USD", "card", 0, 10_00), acc("UZS", "cash", 2, 1), acc("AAA", "cash", 0, 5), acc("AAA", "cash", 1, -5),
				acc("EUR", "cash", 1, 100), acc("EUR", "card", 1, -100),
				acc("GBP", "cash", 4, 7), acc("GBP", "cash", -1, 7),
			},
			want: NetWorth{AsOf: "2026-11-15", Currencies: []string{"UZS", "EUR", "USD"}, Months: []NetWorthMonth{
				month("2026-09", "2026-09-30", true,
					pos("UZS", NetWorthByType{}, 0, 0), pos("EUR", NetWorthByType{Cash: 100, Card: -100}, 0, 0), pos("USD", NetWorthByType{Card: 10_00}, 0, 0)),
				month("2026-10", "2026-10-31", true,
					pos("UZS", NetWorthByType{Cash: 1}, 0, 0), pos("EUR", NetWorthByType{Cash: 100, Card: -100}, 0, 0), pos("USD", NetWorthByType{Card: 10_00}, 0, 0)),
				month("2026-11", "2026-11-15", false,
					pos("UZS", NetWorthByType{Cash: 1}, 0, 0), pos("EUR", NetWorthByType{Cash: 100, Card: -100}, 0, 0), pos("USD", NetWorthByType{Card: 10_00}, 0, 0)),
			}},
		},
		{
			// An overpaid debt is shown as it is: a negative receivable, a
			// negative payable. A negative account too.
			name: "negative",
			w:    w3,
			moves: []db.NetWorthMovementsRow{
				debt("USD", "lent", 3, -5_00), debt("USD", "borrowed", 3, 3_00), acc("USD", "card", 3, -1_00),
				db.NetWorthMovementsRow{Currency: "USD", Bucket: 3, AmountMinor: 99}, // neither an account nor a debt
			},
			want: NetWorth{AsOf: "2026-11-15", Currencies: []string{"USD"}, Months: []NetWorthMonth{
				month("2026-09", "2026-09-30", true, pos("USD", NetWorthByType{}, 0, 0)),
				month("2026-10", "2026-10-31", true, pos("USD", NetWorthByType{}, 0, 0)),
				month("2026-11", "2026-11-15", false, NetWorthPosition{Currency: "USD", NetMinor: -3_00, AccountsMinor: -1_00, ReceivableMinor: -5_00, PayableMinor: -3_00, ByType: NetWorthByType{Card: -1_00}}),
			}},
		},
	} {
		got := buildNetWorth(c.w, c.moves, nil)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.name, got, c.want)
		}
		for _, m := range got.Months {
			for _, p := range m.Positions {
				b := p.ByType
				if b.Cash+b.Card+b.Deposit+b.Ewallet+b.Other != p.AccountsMinor || p.NetMinor != p.AccountsMinor+p.ReceivableMinor-p.PayableMinor {
					t.Errorf("%s %s: inconsistent %+v", c.name, m.Month, p)
				}
			}
		}
	}
}

func TestBuildNetWorthSpans(t *testing.T) {
	now := time.Date(2026, 12, 21, 9, 0, 0, 0, location("Asia/Tashkent"))
	// One month: the current one only, the history before it opens it.
	w1, _ := newNetWorthWindow(1, now)
	got := buildNetWorth(w1, []db.NetWorthMovementsRow{acc("UZS", "cash", 0, 100), acc("UZS", "cash", 1, 5)}, nil)
	if len(got.Months) != 1 || got.Months[0].Month != "2026-12" || got.Months[0].Date != "2026-12-21" || got.Months[0].Complete ||
		got.Months[0].Positions[0].NetMinor != 105 {
		t.Fatalf("one month: %+v", got)
	}
	// 24 months: a movement in every month, each point one more.
	w24, _ := newNetWorthWindow(24, now)
	moves := []db.NetWorthMovementsRow{acc("UZS", "cash", 0, 1_000)}
	for k := int32(1); k <= 24; k++ {
		moves = append(moves, acc("UZS", "cash", k, 1))
	}
	got = buildNetWorth(w24, moves, nil)
	if len(got.Months) != 24 || got.Months[0].Month != "2025-01" || got.Months[0].Date != "2025-01-31" || got.Months[23].Month != "2026-12" {
		t.Fatalf("24 months: %+v", got.Months)
	}
	for i, m := range got.Months {
		if m.Positions[0].NetMinor != int64(1_001+i) || m.Complete != (i < 23) {
			t.Errorf("month %d: %+v", i, m)
		}
	}
}

func TestBuildNetWorthRates(t *testing.T) {
	now := time.Date(2026, 11, 15, 12, 0, 0, 0, location("Asia/Tashkent"))
	w, _ := newNetWorthWindow(3, now)
	d := func(s string) time.Time {
		t, _ := time.Parse(time.DateOnly, s)
		return t
	}
	moves := []db.NetWorthMovementsRow{
		acc("UZS", "cash", 0, 1), acc("USD", "card", 0, 10_00), acc("EUR", "cash", 2, 5_00), acc("EUR", "cash", 3, -5_00),
		acc("RUB", "cash", 0, 100),
	}
	rates := []db.NetWorthRatesRow{
		// September's day has no rate before it: no row. October's latest
		// rate day is the 30th, with no rate for RUB; November's has none of
		// the currencies at all.
		{Day: d("2026-10-31"), RateOn: d("2026-10-30"), Currency: "EUR", UzsPerUnit: "13850.1200"},
		{Day: d("2026-10-31"), RateOn: d("2026-10-30"), Currency: "USD", UzsPerUnit: "12734.5600"},
		{Day: d("2026-10-31"), RateOn: d("2026-10-30"), Currency: "UZS", UzsPerUnit: "1.0000"}, // never listed
		{Day: d("2026-11-15"), RateOn: d("2026-11-14")},
	}
	got := buildNetWorth(w, moves, rates)
	if got.Months[0].RatesDate != nil || len(got.Months[0].Rates) != 0 || got.Months[0].Rates == nil {
		t.Errorf("no rate day: %+v", got.Months[0])
	}
	if m := got.Months[1]; m.RatesDate == nil || *m.RatesDate != "2026-10-30" ||
		!reflect.DeepEqual(m.Rates, map[string]string{"EUR": "13850.1200", "USD": "12734.5600"}) {
		t.Errorf("October: %+v", m)
	}
	// November: EUR is zero again (no rate asked of it), the day has none.
	if m := got.Months[2]; m.RatesDate == nil || *m.RatesDate != "2026-11-14" || len(m.Rates) != 0 {
		t.Errorf("November: %+v", m)
	}
	if !reflect.DeepEqual(got.Currencies, []string{"UZS", "EUR", "RUB", "USD"}) {
		t.Errorf("currencies %v", got.Currencies)
	}
	// Rates are asked for every currency but soʻm.
	if c := foreignCurrencies(moves); !reflect.DeepEqual(c, []string{"USD", "EUR", "RUB"}) {
		t.Errorf("foreign %v", c)
	}
	if c := foreignCurrencies(nil); c == nil || len(c) != 0 {
		t.Errorf("foreign of nothing %v", c)
	}
}
