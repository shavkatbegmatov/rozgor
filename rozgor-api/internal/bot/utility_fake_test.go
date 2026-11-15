package bot

import (
	"context"
	"slices"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/recur"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

// utilWorld is the 3-bosqich part of the fake database.
type utilWorld struct {
	props    map[int64][]utility.Property
	services map[int64][]*utility.UtilityService
	readings map[int64][]*utility.MeterReading // service → readings, oldest first
	rules    map[int64][]*utility.RecurringRule
	skips    int
}

func (w *world) util() *utilWorld {
	if w.uw == nil {
		w.uw = &utilWorld{
			props: map[int64][]utility.Property{}, services: map[int64][]*utility.UtilityService{},
			readings: map[int64][]*utility.MeterReading{}, rules: map[int64][]*utility.RecurringRule{},
		}
	}
	return w.uw
}

func (w *world) property(hh int64, name string) int64 {
	p := utility.Property{ID: w.id(), Name: name, Kind: "house"}
	w.util().props[hh] = append(w.util().props[hh], p)
	return p.ID
}

// service adds a service (id assigned); it returns it for further setup.
func (w *world) service(hh int64, s utility.UtilityService) *utility.UtilityService {
	s.ID = w.id()
	if s.Currency == "" {
		s.Currency = "UZS"
	}
	if s.Unit == "" {
		s.Unit = utility.UnitNone
	}
	s.HasMeter = s.Unit != utility.UnitNone
	w.util().services[hh] = append(w.util().services[hh], &s)
	return &s
}

func (w *world) reading(svc int64, on string, value string) *utility.MeterReading {
	q, ok := meter.ParseQuantity(value)
	if !ok {
		panic(value)
	}
	r := &utility.MeterReading{ID: w.id(), ReadingOn: on, Value: q, ServiceID: svc}
	w.util().readings[svc] = append(w.util().readings[svc], r)
	slices.SortFunc(w.util().readings[svc], func(a, b *utility.MeterReading) int { return compareStr(a.ReadingOn, b.ReadingOn) })
	return r
}

func compareStr(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func (w *world) rule(hh int64, r utility.RecurringRule) *utility.RecurringRule {
	r.ID = w.id()
	if r.Currency == "" {
		r.Currency = "UZS"
	}
	if r.Frequency == "" {
		r.Frequency = recur.Monthly
	}
	w.util().rules[hh] = append(w.util().rules[hh], &r)
	return &r
}

func (w *world) findService(hh, id int64) *utility.UtilityService {
	for _, s := range w.util().services[hh] {
		if s.ID == id {
			return s
		}
	}
	return nil
}

func (w *world) findRule(hh, id int64) *utility.RecurringRule {
	for _, r := range w.util().rules[hh] {
		if r.ID == id {
			return r
		}
	}
	return nil
}

func (w *world) propArchived(hh, id int64) bool {
	for _, p := range w.util().props[hh] {
		if p.ID == id {
			return p.Archived
		}
	}
	return true
}

// status computes a service's status like utility.computeStatus (without
// the prepaid estimate, which tests set by hand).
func (w *world) status(hh int64, s *utility.UtilityService) utility.UtilityStatus {
	st := s.Status
	st.LastReading, st.PreviousReading, st.Consumption, st.Days, st.DailyAverage, st.ExpectedCostMinor = nil, nil, nil, nil, nil, nil
	rs := w.util().readings[s.ID]
	mr := func(r *utility.MeterReading) meter.Reading {
		d, _ := time.Parse(time.DateOnly, r.ReadingOn)
		return meter.Reading{On: d, Value: r.Value, Reset: r.Reset}
	}
	if n := len(rs); n > 0 {
		last := *rs[n-1]
		st.LastReading = &last
		if n > 1 {
			prev := *rs[n-2]
			st.PreviousReading = &prev
			p := meter.Between(mr(rs[n-2]), mr(rs[n-1]))
			avg := p.DailyAverage()
			st.Consumption, st.Days, st.DailyAverage = &p.Consumption, &p.Days, &avg
			if c, ok := s.Tariff.CostMinor(p.Consumption, p.Days); ok {
				st.ExpectedCostMinor = &c
			}
			if n > 2 {
				if pct, ok := meter.AnomalyPercent(meter.Between(mr(rs[n-3]), mr(rs[n-2])), p); ok {
					st.AnomalyPercent = &pct
				}
			}
		}
	}
	// Payments for this month's bill (the period, Tashkent).
	period := ledger.FormatPeriod(ledger.PeriodAt(w.now, "Asia/Tashkent"))
	st.PaidThisMonthMinor, st.LastPaidAt = 0, nil
	for _, t := range w.txs[hh] {
		if t.UtilityServiceID == nil || *t.UtilityServiceID != s.ID {
			continue
		}
		if t.UtilityPeriod != nil && *t.UtilityPeriod == period {
			st.PaidThisMonthMinor += t.AmountMinor
		}
		if st.LastPaidAt == nil || t.OccurredAt.After(*st.LastPaidAt) {
			at := t.OccurredAt
			st.LastPaidAt = &at
		}
	}
	return st
}

type fakeUtilities struct{ w *world }

var _ Utilities = fakeUtilities{}

func (f fakeUtilities) ListProperties(_ context.Context, userID, hh int64, incl bool) ([]utility.Property, error) {
	if _, err := f.w.load(userID, hh, access.ReadLedger); err != nil {
		return nil, err
	}
	var out []utility.Property
	for _, p := range f.w.util().props[hh] {
		if incl || !p.Archived {
			out = append(out, p)
		}
	}
	return out, nil
}

func (f fakeUtilities) ListServices(_ context.Context, userID, hh int64, incl bool) ([]utility.UtilityService, error) {
	if _, err := f.w.load(userID, hh, access.ReadLedger); err != nil {
		return nil, err
	}
	out := []utility.UtilityService{}
	for _, s := range f.w.util().services[hh] {
		archived := s.Archived || f.w.propArchived(hh, s.PropertyID)
		if incl || !archived {
			c := *s
			c.Archived = archived
			c.Status = f.w.status(hh, s)
			out = append(out, c)
		}
	}
	return out, nil
}

func (f fakeUtilities) GetService(_ context.Context, userID, hh, id int64) (utility.UtilityService, error) {
	if _, err := f.w.load(userID, hh, access.ReadLedger); err != nil {
		return utility.UtilityService{}, err
	}
	s := f.w.findService(hh, id)
	if s == nil {
		return utility.UtilityService{}, access.ErrNotFound
	}
	c := *s
	c.Status = f.w.status(hh, s)
	return c, nil
}

func (f fakeUtilities) ListReadings(_ context.Context, userID, hh, svc int64, limit int) ([]utility.MeterReading, error) {
	if _, err := f.w.load(userID, hh, access.ReadLedger); err != nil {
		return nil, err
	}
	if f.w.findService(hh, svc) == nil {
		return nil, access.ErrNotFound
	}
	rs := f.w.util().readings[svc]
	var out []utility.MeterReading
	for i := len(rs) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, *rs[i])
	}
	return out, nil
}

func (f fakeUtilities) CreateReading(_ context.Context, userID, hh, svcID int64, in utility.ReadingInput) (utility.MeterReading, error) {
	m, err := f.w.load(userID, hh, access.WriteTransactions)
	if err != nil {
		return utility.MeterReading{}, err
	}
	s := f.w.findService(hh, svcID)
	switch {
	case s == nil:
		return utility.MeterReading{}, access.ErrNotFound
	case !s.HasMeter:
		return utility.MeterReading{}, access.Invalid("value", utility.ReasonNoMeter)
	case s.Archived || f.w.propArchived(hh, s.PropertyID):
		return utility.MeterReading{}, access.Archived("serviceId")
	}
	today := recur.Civil(f.w.now.In(location("Asia/Tashkent"))).Format(time.DateOnly)
	rs := f.w.util().readings[svcID]
	for _, r := range rs {
		if r.ReadingOn == today {
			return utility.MeterReading{}, access.ErrConflict
		}
	}
	reset := in.Reset != nil && *in.Reset
	if n := len(rs); n > 0 && !reset && *in.Value < rs[n-1].Value {
		return utility.MeterReading{}, access.Invalid("value", access.ReasonOutOfRange)
	}
	r := f.w.reading(svcID, today, in.Value.String())
	r.Reset, r.CreatedBy = reset, m.MemberID
	return *r, nil
}

func (f fakeUtilities) AttachReadingPhoto(_ context.Context, userID, hh, svcID, readingID int64, fileID string) (utility.MeterReading, error) {
	if _, err := f.w.load(userID, hh, access.WriteTransactions); err != nil {
		return utility.MeterReading{}, err
	}
	if f.w.findService(hh, svcID) == nil {
		return utility.MeterReading{}, access.ErrNotFound
	}
	for _, r := range f.w.util().readings[svcID] {
		if r.ID == readingID {
			id := fileID
			r.PhotoFileID, r.HasPhoto = &id, true
			return *r, nil
		}
	}
	return utility.MeterReading{}, access.ErrNotFound
}

func (f fakeUtilities) ListRules(_ context.Context, userID, hh int64, incl bool) ([]utility.RecurringRule, error) {
	if _, err := f.w.load(userID, hh, access.ReadLedger); err != nil {
		return nil, err
	}
	out := []utility.RecurringRule{}
	for _, r := range f.w.util().rules[hh] {
		if incl || !r.Archived {
			out = append(out, *r)
		}
	}
	return out, nil
}

func (f fakeUtilities) GetRule(_ context.Context, userID, hh, id int64) (utility.RecurringRule, error) {
	if _, err := f.w.load(userID, hh, access.ReadLedger); err != nil {
		return utility.RecurringRule{}, err
	}
	r := f.w.findRule(hh, id)
	if r == nil {
		return utility.RecurringRule{}, access.ErrNotFound
	}
	return *r, nil
}

func nextMonth(s string) string {
	d, _ := time.Parse(time.DateOnly, s)
	return d.AddDate(0, 1, 0).Format(time.DateOnly)
}

func (f fakeUtilities) SkipRule(_ context.Context, userID, hh, id int64, expected *time.Time) (utility.RecurringRule, error) {
	if _, err := f.w.load(userID, hh, access.WriteTransactions); err != nil {
		return utility.RecurringRule{}, err
	}
	r := f.w.findRule(hh, id)
	if r == nil {
		return utility.RecurringRule{}, access.ErrNotFound
	}
	if expected == nil || expected.Format(time.DateOnly) == r.NextDueOn {
		r.NextDueOn = nextMonth(r.NextDueOn)
		f.w.util().skips++
	}
	return *r, nil
}

// createRecurring is the ledger's recurring-payment handling for the fake:
// one payment per due date, the rule moved on in the same step.
func (l fakeLedger) createRecurring(hh int64, in ledger.NewTransaction) (*ledger.Transaction, time.Time, error) {
	r := l.w.findRule(hh, in.RecurringRuleID)
	if r == nil {
		return nil, time.Time{}, access.ErrNotFound
	}
	if r.Archived {
		return nil, time.Time{}, access.Archived("recurringRuleId")
	}
	due, _ := time.Parse(time.DateOnly, r.NextDueOn)
	explicit := in.RecurringDueOn != nil
	if explicit {
		due = recur.Civil(*in.RecurringDueOn)
	}
	for _, t := range l.w.txs[hh] {
		if t.RecurringRuleID != nil && *t.RecurringRuleID == r.ID && t.RecurringDueOn != nil && t.RecurringDueOn.Equal(due) {
			return t, due, nil
		}
	}
	if r.NextDueOn != due.Format(time.DateOnly) {
		if explicit {
			return nil, due, access.ErrConflict
		}
		due, _ = time.Parse(time.DateOnly, r.NextDueOn)
	}
	return nil, due, nil
}

var _ = ledger.TypeExpense
