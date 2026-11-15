package meter

import (
	"encoding/json"
	"testing"
	"time"
)

func q(s string) Quantity {
	v, ok := ParseQuantity(s)
	if !ok {
		panic("bad quantity " + s)
	}
	return v
}

func tiers(spec ...any) Tariff {
	var t Tariff
	for i := 0; i < len(spec); i += 2 {
		var tier Tier
		if s, ok := spec[i].(string); ok {
			tier.UpTo = q(s).Ptr()
		}
		tier.PriceMinor = int64(spec[i+1].(int))
		t = append(t, tier)
	}
	return t
}

func TestParseAndFormatQuantity(t *testing.T) {
	for _, c := range []struct {
		in   string
		want Quantity
		ok   bool
		out  string
	}{
		{"12345.678", 12_345_678, true, "12345.678"},
		{"1.5", 1_500, true, "1.5"},
		{"100", 100_000, true, "100"},
		{"0.001", 1, true, "0.001"},
		{"0", 0, true, "0"},
		{"-1.5", -1_500, true, "-1.5"},
		{"1e2", 100_000, true, "100"},
		{"1.25E-1", 125, true, "0.125"},
		{"99999999999.999", MaxQuantity, true, "99999999999.999"},
		{"12.3456", 0, false, ""}, // a fourth decimal
		{"1.5e-3", 0, false, ""},  // 0.0015
		{"1e400", 0, false, ""},   // exponent bound
		{"0x10", 0, false, ""},
		{"1/2", 0, false, ""},
		{"", 0, false, ""},
		{"abc", 0, false, ""},
		{"99999999999999999999", 0, false, ""}, // beyond int64 thousandths
	} {
		got, ok := ParseQuantity(c.in)
		if ok != c.ok || got != c.want {
			t.Errorf("ParseQuantity(%q) = %d, %v; want %d, %v", c.in, got, ok, c.want, c.ok)
		}
		if ok && got.String() != c.out {
			t.Errorf("%q formats as %q, want %q", c.in, got.String(), c.out)
		}
	}
	var v struct {
		Value Quantity `json:"value"`
	}
	if err := json.Unmarshal([]byte(`{"value": 1234.5}`), &v); err != nil || v.Value != 1_234_500 {
		t.Fatalf("unmarshal: %v %d", err, v.Value)
	}
	if err := json.Unmarshal([]byte(`{"value": "1234.5"}`), &v); err == nil {
		t.Fatal("a string is not a quantity")
	}
	if err := json.Unmarshal([]byte(`{"value": 0.0005}`), &v); err == nil {
		t.Fatal("four decimals accepted")
	}
	b, _ := json.Marshal(v)
	if string(b) != `{"value":1234.5}` {
		t.Fatalf("marshal: %s", b)
	}
}

func TestDivRoundsHalfUp(t *testing.T) {
	for _, c := range []struct {
		q    Quantity
		days int64
		want Quantity
	}{
		{1_000, 3, 333}, // 0.3333…
		{2_000, 3, 667}, // 0.6666…
		{1, 2, 1},       // 0.0005 → 0.001
		{3, 2, 2},       // 0.0015 → 0.002
		{160_500, 30, 5_350},
		{0, 7, 0},
		{-1, 2, -1},
		{5, 0, 0},
	} {
		if got := c.q.Div(c.days); got != c.want {
			t.Errorf("%s / %d = %s, want %s", c.q, c.days, got, c.want)
		}
	}
}

func TestTariffValidate(t *testing.T) {
	seven := Tariff{}
	for i := 1; i <= 6; i++ {
		seven = append(seven, Tier{UpTo: Quantity(i * 1000).Ptr(), PriceMinor: 1})
	}
	seven = append(seven, Tier{PriceMinor: 1})
	for _, c := range []struct {
		name string
		t    Tariff
		want string
	}{
		{"empty", Tariff{}, ""},
		{"single open", tiers(nil, 45_000), ""},
		{"two", tiers("200", 45_000, nil, 90_000), ""},
		{"six", tiers("1", 1, "2", 2, "3", 3, "4", 4, "5", 5, nil, 6), ""},
		{"free tier", tiers("50", 0, nil, 100), ""},
		{"seven", seven, ReasonTooMany},
		{"descending", tiers("200", 1, "100", 2, nil, 3), ReasonOrder},
		{"equal limits", tiers("100", 1, "100", 2, nil, 3), ReasonOrder},
		{"middle open", tiers("100", 1, nil, 2, nil, 3), ReasonOpenEnd},
		{"last closed", tiers("100", 1, "200", 2), ReasonOpenEnd},
		{"single closed", tiers("100", 1), ReasonOpenEnd},
		{"negative price", tiers("100", -1, nil, 2), ReasonPrice},
		{"huge price", Tariff{{PriceMinor: MaxPriceMinor + 1}}, ReasonPrice},
		{"zero limit", tiers("0", 1, nil, 2), ReasonPrice},
		{"negative limit", tiers("-5", 1, nil, 2), ReasonPrice},
	} {
		if got := c.t.Validate(); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestTariffCost(t *testing.T) {
	electricity := tiers("200", 45_000, nil, 90_000) // 450 / 900 soʻm per kWh
	three := tiers("100", 100, "300", 200, nil, 400)
	for _, c := range []struct {
		name string
		t    Tariff
		c    string
		want int64
		ok   bool
	}{
		{"single tier", tiers(nil, 45_000), "123.456", 5_555_520, true},
		{"several tiers", electricity, "250", 200*45_000 + 50*90_000, true},
		{"on the boundary", electricity, "200", 9_000_000, true},
		{"just past the boundary", electricity, "200.001", 9_000_090, true},
		{"three tiers, fractional", three, "350.5", 100*100 + 200*200 + 50_500*400/1000, true},
		{"fraction at a boundary", three, "100.001", 10_000, true}, // 10 000.2
		{"inside the first tier", three, "99.999", 10_000, true},   // 9 999.9
		{"half rounds up", tiers(nil, 500), "0.001", 1, true},      // 0.5
		{"below half rounds down", tiers(nil, 499), "0.001", 0, true},
		{"zero", electricity, "0", 0, true},
		{"free first tier", tiers("50", 0, nil, 100), "60", 1_000, true},
		{"largest reading, cheap", tiers(nil, 1), "99999999999.999", 100_000_000_000, true},
		{"largest reading, too costly", tiers(nil, 45_000), "99999999999.999", 0, false},
		{"no tariff", Tariff{}, "10", 0, false},
	} {
		got, ok := c.t.CostMinor(q(c.c), 30) // a month: the tiers as they are
		if ok != c.ok || got != c.want {
			t.Errorf("%s: cost(%s) = %d, %v; want %d, %v", c.name, c.c, got, ok, c.want, c.ok)
		}
	}
	if n, _ := Tariff(nil).Cost(10, 30); n != nil {
		t.Fatal("cost without tariff")
	}
	if n, _ := electricity.Cost(-1, 30); n != nil {
		t.Fatal("cost without tariff or of negative consumption")
	}
	// Round trip through the stored JSON.
	back := ParseTariff(electricity.JSON())
	if len(back) != 2 || *back[0].UpTo != 200_000 || back[1].UpTo != nil || back[1].PriceMinor != 90_000 {
		t.Fatalf("round trip: %s → %+v", electricity.JSON(), back)
	}
	if string(Tariff(nil).JSON()) != "[]" || len(ParseTariff([]byte("[]"))) != 0 || ParseTariff([]byte("{")) != nil {
		t.Fatal("empty tariff JSON")
	}
}

func day(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

func TestPeriodsAndReset(t *testing.T) {
	a := Reading{On: day("2026-09-01"), Value: q("500")}
	b := Reading{On: day("2026-10-01"), Value: q("600.25")}
	p := Between(a, b)
	if p.Consumption != q("100.25") || p.Days != 30 || p.DailyAverage() != q("3.342") {
		t.Fatalf("period: %+v avg %s", p, p.DailyAverage())
	}
	// A meter replacement: the new meter's value is the period's consumption.
	r := Reading{On: day("2026-10-11"), Value: q("12.5"), Reset: true}
	if p := Between(b, r); p.Consumption != q("12.5") || p.Days != 10 {
		t.Fatalf("reset period: %+v", p)
	}
	if c, _ := tiers("200", 45_000, nil, 90_000).CostMinor(Between(b, r).Consumption, Between(b, r).Days); c != 562_500 {
		t.Fatalf("reset cost: %d", c)
	}
	// Across a DST-free zone and a month end.
	if d := DaysBetween(day("2027-02-28"), day("2027-03-01")); d != 1 {
		t.Fatalf("days: %d", d)
	}
}

func TestAnomalyThreshold(t *testing.T) {
	prev := Period{Consumption: q("100"), Days: 20} // 5 per day
	for _, c := range []struct {
		cur  string
		days int64
		want int
		ok   bool
	}{
		{"139.999", 20, 0, false}, // 39.999 %
		{"140", 20, 40, true},     // exactly 40 %
		{"140.001", 20, 40, true},
		{"150", 20, 50, true},
		{"420", 60, 40, true}, // 7 per day over a longer period
		{"419.999", 60, 0, false},
		{"300", 20, 200, true},
		{"50", 20, 0, false}, // less
	} {
		got, ok := AnomalyPercent(prev, Period{Consumption: q(c.cur), Days: c.days})
		if ok != c.ok || got != c.want {
			t.Errorf("cur %s/%d: %d %v, want %d %v", c.cur, c.days, got, ok, c.want, c.ok)
		}
	}
	if _, ok := AnomalyPercent(Period{Consumption: 0, Days: 20}, Period{Consumption: q("5"), Days: 20}); ok {
		t.Fatal("no baseline is no anomaly")
	}
	// 3.333… per day before, 5.35 after: +60.5 % → 60.
	if pct, ok := AnomalyPercent(Period{Consumption: q("100"), Days: 30}, Period{Consumption: q("160.5"), Days: 30}); !ok || pct != 60 {
		t.Fatalf("60 %%: %d %v", pct, ok)
	}
}

func TestEstimatePrepaid(t *testing.T) {
	flat := tiers(nil, 1_000)
	month := &Period{Consumption: q("30"), Days: 30} // 30 000 per 30 days = 1 000 a day
	pp, ok := EstimatePrepaid(flat, month, 50_000, 20_000, 10)
	if !ok || pp.BalanceMinor != 60_000 || pp.DaysLeft == nil || *pp.DaysLeft != 60 {
		t.Fatalf("flat: %+v %v", pp, ok)
	}
	// 10 000 over 3 days: 3 333.33… a day; one day later 6 667 left, lasting 2 days.
	pp, ok = EstimatePrepaid(flat, &Period{Consumption: q("10"), Days: 3}, 10_000, 0, 1)
	if !ok || pp.BalanceMinor != 6_667 || *pp.DaysLeft != 2 {
		t.Fatalf("thirds: %+v %v", pp, ok)
	}
	// Used up: a negative estimate lasts 0 days.
	pp, ok = EstimatePrepaid(flat, month, 5_000, 0, 10)
	if !ok || pp.BalanceMinor != -5_000 || *pp.DaysLeft != 0 {
		t.Fatalf("used up: %+v", pp)
	}
	// No rate: the balance is known only on the day it was recorded.
	if pp, ok = EstimatePrepaid(Tariff{}, month, 7_000, 3_000, 0); !ok || pp.BalanceMinor != 10_000 || pp.DaysLeft != nil {
		t.Fatalf("same day: %+v %v", pp, ok)
	}
	if _, ok = EstimatePrepaid(Tariff{}, month, 7_000, 0, 1); ok {
		t.Fatal("no rate after a day")
	}
	if _, ok = EstimatePrepaid(flat, nil, 7_000, 0, 1); ok {
		t.Fatal("no period after a day")
	}
	// Free consumption: the balance stays, days left unknown (infinite).
	pp, ok = EstimatePrepaid(tiers(nil, 0), month, 7_000, 0, 5)
	if !ok || pp.BalanceMinor != 7_000 || pp.DaysLeft != nil {
		t.Fatalf("free: %+v %v", pp, ok)
	}
}

// Regression: tier limits are monthly norms. Two months between readings
// must not be pushed into the higher tier, a short period must not stay in
// the cheap one, and about a month is exactly the tariff.
func TestTierScaleByPeriod(t *testing.T) {
	electricity := tiers("200", 45_000, nil, 90_000) // 450 / 900 soʻm per kWh, 200 kWh a month
	for _, c := range []struct {
		name string
		c    string
		days int64
		want int64
	}{
		{"30 days: as is", "400", 30, 200*45_000 + 200*90_000},
		{"28 days: as is", "400", 28, 200*45_000 + 200*90_000},
		{"31 days: as is", "400", 31, 200*45_000 + 200*90_000},
		{"unknown length: as is", "400", 0, 200*45_000 + 200*90_000},
		// 61 days: limit 200·61/31 = 393.548… kWh; 393.548…·450 + 6.451…·900 = 182 903.23 soʻm.
		{"two months", "400", 61, 18_290_323},
		{"two months, all in the norm", "390", 61, 390 * 45_000},
		// 14 days: limit 200·14/28 = 100 kWh.
		{"two weeks", "150", 14, 100*45_000 + 50*90_000},
		// 1 day: limit 200/28 = 7.142857… kWh; 3 214.29 + 2 571.43 = 5 785.71 soʻm.
		{"one day", "10", 1, 578_571},
	} {
		got, ok := electricity.CostMinor(q(c.c), c.days)
		if !ok || got != c.want {
			t.Errorf("%s: %d, want %d", c.name, got, c.want)
		}
	}
	// Continuous: a reading a day earlier or later never jumps the cost.
	a, _ := electricity.CostMinor(q("300"), 27)
	b, _ := electricity.CostMinor(q("300"), 28)
	if a <= b || a-b > b/20 {
		t.Fatalf("27 vs 28 days: %d vs %d", a, b)
	}
	if n, d := TierScale(45); n != 45 || d != MonthMaxDays {
		t.Fatalf("scale: %d/%d", n, d)
	}
	// The parts add up to the total, each in its tier.
	parts := electricity.Parts(q("400"), 61)
	if len(parts) != 2 || parts[0].QtyRounded() != q("393.548") || parts[1].QtyRounded() != q("6.452") {
		t.Fatalf("parts: %+v", parts)
	}
	if ps := electricity.Parts(0, 30); ps == nil || len(ps) != 0 {
		t.Fatalf("zero: %+v", ps)
	}
	if c, ok := electricity.CostMinor(0, 30); !ok || c != 0 {
		t.Fatal("zero cost")
	}
}

// Regression: a daily average over a few days is not a baseline.
func TestAnomalyNeedsLongPeriods(t *testing.T) {
	month := Period{Consumption: q("300"), Days: 30} // 10 a day
	if _, ok := AnomalyPercent(month, Period{Consumption: q("26"), Days: 1}); ok {
		t.Fatal("one day after the last reading")
	}
	if _, ok := AnomalyPercent(month, Period{Consumption: q("260"), Days: AnomalyMinDays - 1}); ok {
		t.Fatal("13 days")
	}
	if pct, ok := AnomalyPercent(month, Period{Consumption: q("280"), Days: AnomalyMinDays}); !ok || pct != 100 {
		t.Fatalf("14 days: %d %v", pct, ok)
	}
	if _, ok := AnomalyPercent(Period{Consumption: q("10"), Days: 3}, Period{Consumption: q("600"), Days: 30}); ok {
		t.Fatal("short baseline")
	}
}
