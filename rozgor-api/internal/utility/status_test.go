package utility_test

import (
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

func TestStatusFields(t *testing.T) {
	f := newFx(t)
	own := f.user["owner"]
	gas := f.meterService(utility.ServiceInput{
		Kind: ptr("gas"), Unit: ptr("m3"), Prepaid: ptr(true),
		Tariff: opt(meter.Tariff{tier("100", 1_000), tier("", 2_000)}),
	})
	if gas.Name != "Gaz" || gas.Currency != "UZS" || gas.CategoryID == nil || *gas.CategoryID != f.util || !gas.HasMeter {
		t.Fatalf("defaults: %+v", gas)
	}
	st := gas.Status
	if st.LastReading != nil || st.Consumption != nil || st.ExpectedCostMinor != nil || st.PaidThisMonthMinor != 0 ||
		st.LastPaidAt != nil || st.PrepaidBalanceMinor != nil || st.AnomalyPercent != nil {
		t.Fatalf("empty status: %+v", st)
	}
	f.reading(gas.ID, "2026-09-01", "500", false)
	f.reading(gas.ID, "2026-10-01", "600", false) // 100 m³ in 30 days
	r3, err := f.svc.CreateReading(f.ctx, own, f.hh, gas.ID, utility.ReadingInput{
		ReadingOn: date("2026-10-31"), Value: qty("760.5"), BalanceMinor: opt[int64](200_000),
	}) // 160.5 m³ in 30 days, provider balance 2 000 soʻm
	if err != nil {
		t.Fatal(err)
	}
	// Payments (today is 15 November in Tashkent, UTC+5).
	f.pay(gas.ID, 10_000, time.Date(2026, 10, 31, 18, 0, 0, 0, time.UTC), f.cash) // 23:00 on 31 October: last month
	f.pay(gas.ID, 30_000, time.Date(2026, 10, 31, 20, 0, 0, 0, time.UTC), f.cash) // 01:00 on 1 November
	last := f.pay(gas.ID, 50_000, time.Date(2026, 11, 2, 7, 0, 0, 0, time.UTC), f.cash)
	usd, err := f.led.CreateAccount(f.ctx, own, f.hh, ledgerAccount("Dollar", "USD"))
	if err != nil {
		t.Fatal(err)
	}
	f.pay(gas.ID, 7, time.Date(2026, 11, 1, 7, 0, 0, 0, time.UTC), usd.ID) // another currency: not in the totals

	got, err := f.svc.GetService(f.ctx, f.user["viewer"], f.hh, gas.ID)
	if err != nil {
		t.Fatal(err)
	}
	st = got.Status
	check := func(name string, ok bool) {
		t.Helper()
		if !ok {
			t.Fatalf("%s: %+v", name, st)
		}
	}
	check("last reading", st.LastReading != nil && st.LastReading.ID == r3.ID && st.LastReading.Value.String() == "760.5")
	check("previous reading", st.PreviousReading != nil && st.PreviousReading.ReadingOn == "2026-10-01")
	check("consumption", st.Consumption != nil && st.Consumption.String() == "160.5")
	check("days", st.Days != nil && *st.Days == 30)
	check("daily average", st.DailyAverage != nil && st.DailyAverage.String() == "5.35")
	// 100 × 1 000 + 60.5 × 2 000
	check("expected cost", st.ExpectedCostMinor != nil && *st.ExpectedCostMinor == 221_000)
	check("paid this month", st.PaidThisMonthMinor == 80_000)
	check("last paid", st.LastPaidAt != nil && st.LastPaidAt.Equal(last.OccurredAt))
	// 200 000 + (30 000 + 50 000) − 221 000 × 15 / 30 = 169 500; 169 500 / (221 000 / 30) = 23.0…
	check("prepaid balance", st.PrepaidBalanceMinor != nil && *st.PrepaidBalanceMinor == 169_500)
	check("prepaid days", st.PrepaidDaysLeft != nil && *st.PrepaidDaysLeft == 23)
	// 3.333… → 5.35 a day: +60.5 %
	check("anomaly", st.AnomalyPercent != nil && *st.AnomalyPercent == 60)

	// The list computes the same status (in a fixed number of queries).
	f.meterService(utility.ServiceInput{Name: ptr("Ikkinchi")})
	list, err := f.svc.ListServices(f.ctx, f.user["proxy"], f.hh, false)
	if err != nil || len(list) != 2 {
		t.Fatalf("list: %+v %v", list, err)
	}
	for _, s := range list {
		if s.ID == gas.ID && (s.Status.PrepaidBalanceMinor == nil || *s.Status.PrepaidBalanceMinor != 169_500 || *s.Status.AnomalyPercent != 60) {
			t.Fatalf("listed status: %+v", s.Status)
		}
		if s.ID != gas.ID && (s.Status.LastReading != nil || s.Status.PaidThisMonthMinor != 0) {
			t.Fatalf("other service: %+v", s.Status)
		}
	}

	// Not prepaid: no estimate. A day later the prepaid estimate moves on.
	if _, err := f.svc.UpdateService(f.ctx, own, f.hh, gas.ID, utility.ServiceInput{Prepaid: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	got, _ = f.svc.GetService(f.ctx, own, f.hh, gas.ID)
	if got.Status.PrepaidBalanceMinor != nil || got.Status.PrepaidDaysLeft != nil {
		t.Fatalf("not prepaid: %+v", got.Status)
	}
	if _, err := f.svc.UpdateService(f.ctx, own, f.hh, gas.ID, utility.ServiceInput{Prepaid: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(24 * time.Hour)
	got, _ = f.svc.GetService(f.ctx, own, f.hh, gas.ID)
	// 280 000 − 221 000 × 16 / 30 = 280 000 − 117 866.67 → 162 133
	if got.Status.PrepaidBalanceMinor == nil || *got.Status.PrepaidBalanceMinor != 162_133 {
		t.Fatalf("a day later: %+v", got.Status)
	}
	// In December nothing is paid this month yet.
	f.now = time.Date(2026, 11, 30, 19, 0, 0, 0, time.UTC) // 00:00 on 1 December in Tashkent
	got, _ = f.svc.GetService(f.ctx, own, f.hh, gas.ID)
	if got.Status.PaidThisMonthMinor != 0 || got.Status.LastPaidAt == nil {
		t.Fatalf("December: %+v", got.Status)
	}
	// The unit cannot change once there are readings.
	_, err = f.svc.UpdateService(f.ctx, own, f.hh, gas.ID, utility.ServiceInput{Unit: ptr("kwh")})
	field(t, "unit with readings", err, "unit", utility.ReasonHasReadings)
}

func TestStatusAnomalyThresholdAndNotice(t *testing.T) {
	f := newFx(t)
	own := f.user["owner"]
	// A second owner: both get the notice.
	second := scalar(t, f.st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'Ona') RETURNING id", tgSeq.Add(1))
	exec(t, f.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', 'Ona')", f.hh, second)
	s := f.meterService(utility.ServiceInput{}).ID
	f.reading(s, "2026-07-01", "0", false)
	f.reading(s, "2026-07-21", "200", false) // 10 a day
	c := f.reading(s, "2026-08-10", "479.998", false)
	got, _ := f.svc.GetService(f.ctx, own, f.hh, s)
	if got.Status.AnomalyPercent != nil {
		t.Fatalf("39.999 %%: %v", *got.Status.AnomalyPercent)
	}
	notices := func() int64 {
		return scalar(t, f.st, "SELECT count(*) FROM notifications WHERE household_id = $1 AND kind = 'utility_anomaly'", f.hh)
	}
	if n := notices(); n != 0 {
		t.Fatalf("notices below the threshold: %d", n)
	}
	if _, err := f.svc.UpdateReading(f.ctx, own, f.hh, s, c.ID, utility.ReadingInput{Value: qty("480")}); err != nil {
		t.Fatal(err)
	}
	got, _ = f.svc.GetService(f.ctx, own, f.hh, s)
	if got.Status.AnomalyPercent == nil || *got.Status.AnomalyPercent != 40 {
		t.Fatalf("exactly 40 %%: %+v", got.Status)
	}
	if n := notices(); n != 0 {
		t.Fatalf("a correction is not a new reading: %d", n)
	}
	// A new latest reading with a jump: 10 a day before, 30 a day now.
	d, err := f.svc.CreateReading(f.ctx, f.user["proxy"], f.hh, s, utility.ReadingInput{ReadingOn: date("2026-08-30"), Value: qty("1080")})
	if err != nil {
		t.Fatal(err)
	}
	if n := notices(); n != 2 {
		t.Fatalf("notices for two owners: %d", n)
	}
	var pct, readingID int64
	var cons, avg, prev string
	if err := f.st.Pool.QueryRow(f.ctx, `SELECT (payload->>'percent')::bigint, (payload->>'readingId')::bigint,
		payload->>'consumption', payload->>'dailyAverage', payload->>'previousDailyAverage'
		FROM notifications WHERE user_id = $1 AND kind = 'utility_anomaly'`, second).Scan(&pct, &readingID, &cons, &avg, &prev); err != nil {
		t.Fatal(err)
	}
	// 600 in 20 days after 280 in 20 days: +114.28… %
	if pct != 114 || readingID != d.ID || cons != "600" || avg != "30" || prev != "14" {
		t.Fatalf("payload: %d %d %s %s %s", pct, readingID, cons, avg, prev)
	}
	// A back-dated reading (not the latest) notifies nobody.
	if _, err := f.svc.CreateReading(f.ctx, own, f.hh, s, utility.ReadingInput{ReadingOn: date("2026-08-15"), Value: qty("600")}); err != nil {
		t.Fatal(err)
	}
	if n := notices(); n != 2 {
		t.Fatalf("back-dated reading notified: %d", n)
	}
	// Regression: a reading the day after the last one (120 in a day, four
	// times the average) is too short a period to compare: no anomaly.
	if _, err := f.svc.CreateReading(f.ctx, own, f.hh, s, utility.ReadingInput{ReadingOn: date("2026-08-31"), Value: qty("1200")}); err != nil {
		t.Fatal(err)
	}
	got, _ = f.svc.GetService(f.ctx, own, f.hh, s)
	if got.Status.AnomalyPercent != nil || *got.Status.Days != 1 {
		t.Fatalf("one-day period: %+v", got.Status)
	}
	if n := notices(); n != 2 {
		t.Fatalf("one-day period notified: %d", n)
	}
}

// Regression: the tiers are monthly norms; two months between readings are
// costed against twice the norm, not pushed into the higher tier.
func TestStatusCostScalesWithPeriod(t *testing.T) {
	f := newFx(t)
	s := f.meterService(utility.ServiceInput{}).ID // 200 kWh at 450 soʻm, then 900 soʻm
	f.reading(s, "2026-07-31", "0", false)
	f.reading(s, "2026-09-30", "400", false) // 61 days
	got, _ := f.svc.GetService(f.ctx, f.user["owner"], f.hh, s)
	// Limit 200 × 61/31 = 393.548… kWh: 393.548… × 450 + 6.451… × 900 = 182 903.23 soʻm
	// (unscaled it would be 200 × 450 + 200 × 900 = 270 000 soʻm).
	if got.Status.ExpectedCostMinor == nil || *got.Status.ExpectedCostMinor != 18_290_323 {
		t.Fatalf("two months: %+v", got.Status)
	}
	f.reading(s, "2026-10-30", "800", false) // 30 days: the tariff as it is
	got, _ = f.svc.GetService(f.ctx, f.user["owner"], f.hh, s)
	if *got.Status.ExpectedCostMinor != 27_000_000 {
		t.Fatalf("a month: %+v", got.Status)
	}
}

func TestServiceValidation(t *testing.T) {
	f := newFx(t)
	own := f.user["owner"]
	create := func(in utility.ServiceInput) error {
		if in.PropertyID == nil {
			in.PropertyID = &f.property
		}
		if in.Kind == nil {
			in.Kind = ptr("electricity")
		}
		_, err := f.svc.CreateService(f.ctx, own, f.hh, in)
		return err
	}
	field(t, "no property", func() error {
		_, err := f.svc.CreateService(f.ctx, own, f.hh, utility.ServiceInput{Kind: ptr("gas")})
		return err
	}(), "propertyId", "required")
	field(t, "bad kind", create(utility.ServiceInput{Kind: ptr("sauna")}), "kind", "invalid")
	field(t, "bad unit", create(utility.ServiceInput{Unit: ptr("litre")}), "unit", "invalid")
	field(t, "descending tariff", create(utility.ServiceInput{Unit: ptr("kwh"), Tariff: opt(meter.Tariff{tier("200", 1), tier("100", 2), tier("", 3)})}), "tariff", meter.ReasonOrder)
	field(t, "closed tariff", create(utility.ServiceInput{Unit: ptr("kwh"), Tariff: opt(meter.Tariff{tier("200", 1)})}), "tariff", meter.ReasonOpenEnd)
	field(t, "seven tiers", create(utility.ServiceInput{Unit: ptr("kwh"), Tariff: opt(meter.Tariff{
		tier("1", 1), tier("2", 1), tier("3", 1), tier("4", 1), tier("5", 1), tier("6", 1), tier("", 1)})}), "tariff", meter.ReasonTooMany)
	field(t, "negative price", create(utility.ServiceInput{Unit: ptr("kwh"), Tariff: opt(meter.Tariff{tier("", -1)})}), "tariff", meter.ReasonPrice)
	field(t, "reading day without a meter", create(utility.ServiceInput{ReadingDay: opt[int32](5)}), "readingDay", access.ReasonNotAllowed)
	field(t, "billing day 29", create(utility.ServiceInput{BillingDay: opt[int32](29)}), "billingDay", access.ReasonOutOfRange)
	field(t, "income category", create(utility.ServiceInput{CategoryID: opt(f.sal)}), "categoryId", utility.ReasonKindMismatch)
	field(t, "long account number", create(utility.ServiceInput{AccountNumber: ptr("12345678901234567890123456789012345678901")}), "accountNumber", "too_long")
	is(t, "unknown property", func() error {
		p := int64(999_999_999)
		return create(utility.ServiceInput{PropertyID: &p})
	}(), access.ErrNotFound)

	// No category at all; a telecom default; the reading day goes with the meter.
	s, err := f.svc.CreateService(f.ctx, own, f.hh, utility.ServiceInput{PropertyID: &f.property, Kind: ptr("tv"), CategoryID: null[int64]()})
	if err != nil || s.CategoryID != nil || s.Name != "Televideniye" || len(s.Tariff) != 0 {
		t.Fatalf("no category: %+v %v", s, err)
	}
	tel := scalar(t, f.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'telecom'", f.hh)
	s, err = f.svc.CreateService(f.ctx, own, f.hh, utility.ServiceInput{PropertyID: &f.property, Kind: ptr("internet"), Provider: ptr(" Uzonline "), BillingDay: opt[int32](5)})
	if err != nil || s.CategoryID == nil || *s.CategoryID != tel || s.Provider != "Uzonline" || *s.BillingDay != 5 {
		t.Fatalf("telecom default: %+v %v", s, err)
	}
	m := f.meterService(utility.ServiceInput{ReadingDay: opt[int32](25)})
	m2, err := f.svc.UpdateService(f.ctx, own, f.hh, m.ID, utility.ServiceInput{Unit: ptr("none")})
	if err != nil || m2.HasMeter || m2.ReadingDay != nil {
		t.Fatalf("meter off drops the reading day: %+v %v", m2, err)
	}
	_, err = f.svc.UpdateService(f.ctx, own, f.hh, m.ID, utility.ServiceInput{ReadingDay: opt[int32](3)})
	field(t, "reading day on a plain service", err, "readingDay", access.ReasonNotAllowed)

	// An archived property: no new services; its services leave the list.
	if _, err := f.svc.UpdateProperty(f.ctx, own, f.hh, f.property, utility.PropertyInput{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	is(t, "archived property", create(utility.ServiceInput{}), access.ErrArchived)
	if list, _ := f.svc.ListServices(f.ctx, own, f.hh, false); len(list) != 0 {
		t.Fatalf("services of an archived property listed: %d", len(list))
	}
	if list, _ := f.svc.ListServices(f.ctx, own, f.hh, true); len(list) != 3 {
		t.Fatalf("with archived: %d", len(list))
	}
}
