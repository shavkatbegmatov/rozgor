package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// 3-bosqich notification kinds. The reminders (utility_bill,
// utility_reading, recurring_due) are created only by the scheduler (system
// path); utility_anomaly and reading_photo are enqueued on the user path
// (the notifications_insert policy allows those two to the application role).
const (
	// KindUtilityBill reminds the household's owners and adults of a
	// service's monthly billing day (UtilityBillPayload): the day before
	// (StageBefore) and on the day (StageDay), only while no payment linked to
	// the service is for the billing date's month (transactions.utility_period,
	// whatever day it was paid) and no confirmed payment of that month by
	// another household of a family circle exists (utilityBillOpen).
	KindUtilityBill = "utility_bill"
	// KindUtilityReading reminds the owners and adults to record a meter
	// reading on the service's reading day (UtilityReadingPayload, StageDay),
	// unless a reading for that day exists.
	KindUtilityReading = "utility_reading"
	// KindRecurringDue reminds of a recurring rule's due date
	// (RecurringDuePayload): RemindDaysBefore days before (StageBefore; none
	// when it is 0), on the day (StageDue) and once two days after
	// (StageOverdue), each only while the rule is still due on that date
	// (paying or skipping moves it on). Paused and archived rules get none.
	// It goes to the rule's member, or to its creator when the member cannot
	// write transactions (virtual, left, viewer), or to nobody.
	KindRecurringDue = "recurring_due"
	// KindUtilityAnomaly tells the owners that a new reading shows a daily
	// consumption at least meter.AnomalyThreshold % above the previous
	// period's (UtilityAnomalyPayload); once per reading.
	KindUtilityAnomaly = "utility_anomaly"
	// KindReadingPhoto sends a reading's photo (a Telegram file_id) to the
	// member who asked for it (ReadingPhotoPayload).
	KindReadingPhoto = "reading_photo"
)

// RecurringOverdueDays: the overdue reminder of a rule comes this many days
// after the due date.
const RecurringOverdueDays = 2

// UtilityBillPayload: pay a service's bill. BillingOn is the billing date
// (YYYY-MM-DD) the reminder is about.
type UtilityBillPayload struct {
	HouseholdID   int64  `json:"householdId"`
	ServiceID     int64  `json:"serviceId"`
	PropertyID    int64  `json:"propertyId"`
	PropertyName  string `json:"propertyName"`
	ServiceKind   string `json:"serviceKind"` // UtilityKind of the contract
	ServiceName   string `json:"serviceName"`
	Provider      string `json:"provider"`
	AccountNumber string `json:"accountNumber"`
	Currency      string `json:"currency"`
	Stage         string `json:"stage"`     // before | day
	BillingOn     string `json:"billingOn"` // YYYY-MM-DD
}

// UtilityReadingPayload: record a meter reading for ReadingOn.
type UtilityReadingPayload struct {
	HouseholdID  int64  `json:"householdId"`
	ServiceID    int64  `json:"serviceId"`
	PropertyID   int64  `json:"propertyId"`
	PropertyName string `json:"propertyName"`
	ServiceKind  string `json:"serviceKind"`
	ServiceName  string `json:"serviceName"`
	Unit         string `json:"unit"`      // kwh | m3 | gcal
	Stage        string `json:"stage"`     // day
	ReadingOn    string `json:"readingOn"` // YYYY-MM-DD
}

// RecurringDuePayload: a recurring payment or income is due on DueOn. Paying
// it is ledger.NewTransaction{RecurringRuleID, RecurringDueOn: DueOn, …};
// skipping it is utility.Service.SkipRecurringRule with the same date.
type RecurringDuePayload struct {
	HouseholdID      int64  `json:"householdId"`
	RuleID           int64  `json:"ruleId"`
	Stage            string `json:"stage"` // before | due | overdue
	DueOn            string `json:"dueOn"` // YYYY-MM-DD
	Title            string `json:"title"`
	Kind             string `json:"kind"`        // expense | income
	AmountMinor      *int64 `json:"amountMinor"` // nil: ask every time
	Currency         string `json:"currency"`
	AccountID        *int64 `json:"accountId"`
	CategoryID       int64  `json:"categoryId"`
	MemberID         int64  `json:"memberId"` // in whose name the transaction is recorded
	UtilityServiceID *int64 `json:"utilityServiceId"`
}

// UtilityAnomalyPayload: the period ending at ReadingID used DailyAverage per
// day, Percent % more than PreviousDailyAverage. Quantities are JSON numbers
// with up to three decimals (meter.Quantity).
type UtilityAnomalyPayload struct {
	HouseholdID          int64          `json:"householdId"`
	ServiceID            int64          `json:"serviceId"`
	ServiceName          string         `json:"serviceName"`
	PropertyName         string         `json:"propertyName"`
	Unit                 string         `json:"unit"`
	ReadingID            int64          `json:"readingId"`
	ReadingOn            string         `json:"readingOn"` // YYYY-MM-DD
	Consumption          meter.Quantity `json:"consumption"`
	Days                 int64          `json:"days"`
	DailyAverage         meter.Quantity `json:"dailyAverage"`
	PreviousDailyAverage meter.Quantity `json:"previousDailyAverage"`
	Percent              int            `json:"percent"`
	RecordedByMemberID   int64          `json:"recordedByMemberId"`
}

// ReadingPhotoPayload: send the photo PhotoFileID (a Telegram file_id of
// this bot) of a reading to the recipient.
type ReadingPhotoPayload struct {
	HouseholdID  int64          `json:"householdId"`
	ServiceID    int64          `json:"serviceId"`
	ServiceName  string         `json:"serviceName"`
	PropertyName string         `json:"propertyName"`
	Unit         string         `json:"unit"`
	ReadingID    int64          `json:"readingId"`
	ReadingOn    string         `json:"readingOn"` // YYYY-MM-DD
	Value        meter.Quantity `json:"value"`
	PhotoFileID  string         `json:"photoFileId"`
}

// UtilityOccurrences returns the reminders of a service that fire in
// (now−lookback, now]: the billing day (the day before and on the day) and
// the reading day (on the day), every month, at ReminderHour in loc. Whether
// the bill is still unpaid or the reading still missing is the caller's check.
func UtilityOccurrences(billingDay, readingDay *int32, loc *time.Location, now time.Time, lookback time.Duration) []Occurrence {
	var all []Occurrence
	ly, lm, _ := now.In(loc).Date()
	for _, off := range []int{-1, 0, 1} {
		if billingDay != nil && *billingDay >= 1 && *billingDay <= 28 {
			b := time.Date(ly, lm+time.Month(off), int(*billingDay), 0, 0, 0, 0, time.UTC)
			y, m, d := civil(b)
			all = append(all,
				Occurrence{Kind: KindUtilityBill, Stage: StageBefore, Date: b, At: at(y, m, d-1, loc)},
				Occurrence{Kind: KindUtilityBill, Stage: StageDay, Date: b, At: at(y, m, d, loc)},
			)
		}
		if readingDay != nil && *readingDay >= 1 && *readingDay <= 28 {
			r := time.Date(ly, lm+time.Month(off), int(*readingDay), 0, 0, 0, 0, time.UTC)
			y, m, d := civil(r)
			all = append(all, Occurrence{Kind: KindUtilityReading, Stage: StageDay, Date: r, At: at(y, m, d, loc)})
		}
	}
	return inWindow(all, now, lookback)
}

// RecurringOccurrences returns the reminders of a rule due on dueOn (a civil
// date) that fire in (now−lookback, now]: remindDaysBefore days before (none
// when 0), on the day, and RecurringOverdueDays after, at ReminderHour in loc.
func RecurringOccurrences(dueOn time.Time, remindDaysBefore int, loc *time.Location, now time.Time, lookback time.Duration) []Occurrence {
	y, m, d := civil(dueOn.UTC())
	date := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	var all []Occurrence
	if remindDaysBefore > 0 {
		all = append(all, Occurrence{Kind: KindRecurringDue, Stage: StageBefore, Date: date, At: at(y, m, d-remindDaysBefore, loc)})
	}
	all = append(all,
		Occurrence{Kind: KindRecurringDue, Stage: StageDue, Date: date, At: at(y, m, d, loc)},
		Occurrence{Kind: KindRecurringDue, Stage: StageOverdue, Date: date, At: at(y, m, d+RecurringOverdueDays, loc)},
	)
	return inWindow(all, now, lookback)
}

func inWindow(all []Occurrence, now time.Time, lookback time.Duration) []Occurrence {
	out := all[:0]
	for _, o := range all {
		if !o.At.After(now) && o.At.After(now.Add(-lookback)) {
			out = append(out, o)
		}
	}
	return out
}

// enqueueUtilityReminders enqueues the due reminders of services and rules
// (EnqueueReminders' 3-bosqich part).
func enqueueUtilityReminders(ctx context.Context, tx *store.Tx, now time.Time, lookback time.Duration) (int, error) {
	inserted := 0
	services, err := tx.ListReminderUtilityServices(ctx)
	if err != nil {
		return 0, err
	}
	for _, s := range services {
		for _, o := range UtilityOccurrences(s.BillingDay, s.ReadingDay, location(s.Timezone), now, lookback) {
			var (
				open    bool
				payload any
			)
			switch o.Kind {
			case KindUtilityBill:
				if open, err = utilityBillOpen(ctx, tx, s.HouseholdID, s.ID, o.Date); err != nil {
					return inserted, err
				}
				payload = UtilityBillPayload{
					HouseholdID: s.HouseholdID, ServiceID: s.ID, PropertyID: s.PropertyID, PropertyName: s.PropertyName,
					ServiceKind: s.Kind, ServiceName: s.Name, Provider: s.Provider, AccountNumber: s.AccountNumber,
					Currency: s.Currency, Stage: o.Stage, BillingOn: o.Date.Format(time.DateOnly),
				}
			case KindUtilityReading:
				if open, err = tx.UtilityReadingOpen(ctx, db.UtilityReadingOpenParams{ServiceID: s.ID, ReadingOn: o.Date}); err != nil {
					return inserted, err
				}
				payload = UtilityReadingPayload{
					HouseholdID: s.HouseholdID, ServiceID: s.ID, PropertyID: s.PropertyID, PropertyName: s.PropertyName,
					ServiceKind: s.Kind, ServiceName: s.Name, Unit: s.Unit, Stage: o.Stage, ReadingOn: o.Date.Format(time.DateOnly),
				}
			}
			if !open {
				continue
			}
			ok, err := Enqueue(ctx, tx, s.HouseholdID, s.UserID, o.Kind, payload, o.Key(s.ID), o.At)
			if err != nil {
				return inserted, fmt.Errorf("enqueue reminder for utility service %d: %w", s.ID, err)
			}
			if ok {
				inserted++
			}
		}
	}

	// Rules due within a window wide enough for any reminder in the lookback
	// and any time zone: before (≤ 7 days ahead), due, overdue (2 days after).
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	rules, err := tx.ListReminderRecurringRules(ctx, db.ListReminderRecurringRulesParams{
		FromOn: today.AddDate(0, 0, -(RecurringOverdueDays + 2)), ToOn: today.AddDate(0, 0, 7+2),
	})
	if err != nil {
		return inserted, err
	}
	for _, r := range rules {
		for _, o := range RecurringOccurrences(r.NextDueOn, int(r.RemindDaysBefore), location(r.Timezone), now, lookback) {
			payload := RecurringDuePayload{
				HouseholdID: r.HouseholdID, RuleID: r.ID, Stage: o.Stage, DueOn: o.Date.Format(time.DateOnly),
				Title: r.Title, Kind: r.Kind, AmountMinor: r.AmountMinor, Currency: r.Currency, AccountID: r.AccountID,
				CategoryID: r.CategoryID, MemberID: r.MemberID, UtilityServiceID: r.UtilityServiceID,
			}
			ok, err := Enqueue(ctx, tx, r.HouseholdID, r.UserID, o.Kind, payload, o.Key(r.ID), o.At)
			if err != nil {
				return inserted, fmt.Errorf("enqueue reminder for recurring rule %d: %w", r.ID, err)
			}
			if ok {
				inserted++
			}
		}
	}
	return inserted, nil
}

// utilityCurrent is stillCurrent for the 3-bosqich kinds; handled is false
// for other kinds.
func utilityCurrent(ctx context.Context, tx *store.Tx, r db.ClaimDueNotificationsRow) (current, handled bool, err error) {
	var p struct {
		ServiceID int64  `json:"serviceId"`
		RuleID    int64  `json:"ruleId"`
		ReadingID int64  `json:"readingId"`
		BillingOn string `json:"billingOn"`
		ReadingOn string `json:"readingOn"`
		DueOn     string `json:"dueOn"`
	}
	switch r.Kind {
	case KindUtilityBill, KindUtilityReading, KindRecurringDue, KindUtilityAnomaly, KindReadingPhoto:
	default:
		return false, false, nil
	}
	if json.Unmarshal(r.Payload, &p) != nil {
		return false, true, nil
	}
	date := func(s string) (time.Time, bool) {
		d, err := time.Parse(time.DateOnly, s)
		return d, err == nil
	}
	switch r.Kind {
	case KindUtilityBill:
		d, ok := date(p.BillingOn)
		if !ok {
			return false, true, nil
		}
		current, err = utilityBillOpen(ctx, tx, r.HouseholdID, p.ServiceID, d)
	case KindUtilityReading:
		d, ok := date(p.ReadingOn)
		if !ok {
			return false, true, nil
		}
		current, err = tx.UtilityReadingOpen(ctx, db.UtilityReadingOpenParams{ServiceID: p.ServiceID, ReadingOn: d})
	case KindRecurringDue:
		d, ok := date(p.DueOn)
		if !ok {
			return false, true, nil
		}
		current, err = tx.RecurringDueOpen(ctx, db.RecurringDueOpenParams{RuleID: p.RuleID, DueOn: d})
	case KindUtilityAnomaly, KindReadingPhoto:
		current, err = tx.MeterReadingCurrent(ctx, db.MeterReadingCurrentParams{ReadingID: p.ReadingID, NeedPhoto: r.Kind == KindReadingPhoto})
	}
	return current, true, err
}
