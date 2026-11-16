// Package utility owns the 3-bosqich resources around the ledger: properties
// (a house, a flat, a dacha), their utility services with tiered tariffs,
// meter readings, and recurring rules (rent, kindergarten, subscriptions,
// salary). Payments are ordinary ledger transactions linked to a service or a
// rule; this package never writes transactions or postings (internal/ledger
// does, see ledger.NewTransaction.UtilityServiceID / RecurringRuleID).
//
// Every Service method runs in one store.WithUser transaction: the caller's
// role is checked first (access package), every id is resolved inside the
// caller's household (another household's id is access.ErrNotFound), and
// row-level security is the second line of defence. Roles:
//
//   - read properties, services, readings, rules: owner, adult, proxy, viewer;
//   - create and edit properties, services, rules: owner, adult;
//   - record, correct and delete readings, skip a rule's due date: owner,
//     adult, proxy (linking payments is the ledger's WriteTransactions);
//   - child: nothing.
//
// Meter values are meter.Quantity (thousandths of a unit, exact); money is
// int64 minor units. A service's status (UtilityStatus) is computed on read.
package utility

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/recur"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Permissions of this package, in terms of the access role table.
const (
	permRead   = access.ReadLedger        // owner, adult, proxy, viewer
	permWrite  = access.WriteTransactions // owner, adult, proxy: readings, skip
	permManage = access.ManageLedger      // owner, adult: properties, services, rules
)

// Validation reasons specific to this package.
const (
	ReasonInFuture      = "in_future"       // a reading dated after today
	ReasonKindMismatch  = "kind_mismatch"   // a category or rule of the other kind
	ReasonNoMeter       = "no_meter"        // a reading of a service without a meter
	ReasonHasReadings   = "has_readings"    // changing the unit of a service with readings
	ReasonNotOnSchedule = "not_on_schedule" // nextDueOn is not a date of the rule's schedule
)

// Text limits.
const (
	maxName          = 60
	maxNote          = 300
	maxProvider      = 80
	maxAccountNumber = 40
	maxRuleTitle     = 80
	maxPhotoFileID   = 200
	minYear, maxYear = 1900, 2200
	defaultTimezone  = "Asia/Tashkent"
	// DefaultReadingsLimit and MaxReadingsLimit bound ListReadings.
	DefaultReadingsLimit = 24
	MaxReadingsLimit     = 120
)

// ErrBotUnavailable: the Telegram bot is not configured (send-photo is 503).
var ErrBotUnavailable = errors.New("utility: telegram bot not configured")

// Service implements the package on top of the store.
type Service struct {
	Store *store.Store
	Now   func() time.Time // nil: time.Now
	// BotEnabled reports whether the Telegram bot is configured (nil: it is
	// not); a photo can only be sent through it.
	BotEnabled func() bool
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) withUser(ctx context.Context, userID int64, fn func(tx *store.Tx) error) error {
	return access.Classify(ctx, s.Store.WithUser(ctx, userID, fn))
}

// location is the household's time zone (Asia/Tashkent when unknown).
func location(tz string) *time.Location {
	if loc, err := time.LoadLocation(tz); err == nil {
		return loc
	}
	if loc, err := time.LoadLocation(defaultTimezone); err == nil {
		return loc
	}
	return time.FixedZone("UTC+5", 5*3600)
}

// today is the civil date now in the household's time zone.
func (s *Service) today(tz string) time.Time { return recur.Civil(s.now().In(location(tz))) }

func validDate(t time.Time) bool { return t.Year() >= minYear && t.Year() <= maxYear }

// Date is a contract `format: date` (YYYY-MM-DD) in a request; anything else
// is a 400. The value is a civil date at midnight UTC.
type Date struct{ time.Time }

// UnmarshalJSON implements json.Unmarshaler.
func (d *Date) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return err
	}
	d.Time = t
	return nil
}

// Ptr returns nil for a nil *Date, else its time.
func (d *Date) Ptr() *time.Time {
	if d == nil {
		return nil
	}
	t := d.Time
	return &t
}

func formatDate(t time.Time) string { return t.Format(time.DateOnly) }

// cleanLine validates an optional single-line text (may be empty).
func cleanLine(s string, max int) (string, string) {
	if httpx.HasControl(s) {
		return "", httpx.ReasonInvalid
	}
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max {
		return "", httpx.ReasonTooLong
	}
	return s, ""
}

// ── Contract schemas ────────────────────────────────────────────────────────

// Property is the contract's Property schema.
type Property struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Note     string `json:"note"`
	Archived bool   `json:"archived"`
}

func propertyFrom(p db.Property) Property {
	return Property{ID: p.ID, Name: p.Name, Kind: p.Kind, Note: p.Note, Archived: p.ArchivedAt != nil}
}

// MeterReading is the contract's MeterReading schema (Value: up to three
// decimals). ServiceID and PhotoFileID are for the bot, not the API.
type MeterReading struct {
	ID           int64          `json:"id"`
	ReadingOn    string         `json:"readingOn"`
	Value        meter.Quantity `json:"value"`
	Reset        bool           `json:"reset"`
	BalanceMinor *int64         `json:"balanceMinor"`
	HasPhoto     bool           `json:"hasPhoto"`
	Note         string         `json:"note"`
	CreatedBy    int64          `json:"createdBy"`
	CreatedAt    time.Time      `json:"createdAt"`
	ServiceID    int64          `json:"-"`
	PhotoFileID  *string        `json:"-"`
}

type readingRow = db.GetMeterReadingRow

func readingFrom(r readingRow) MeterReading {
	return MeterReading{
		ID: r.ID, ReadingOn: formatDate(r.ReadingOn), Value: meter.Quantity(r.ValueMilli), Reset: r.IsReset,
		BalanceMinor: r.BalanceMinor, HasPhoto: r.PhotoFileID != nil, Note: r.Note, CreatedBy: r.CreatedBy,
		CreatedAt: r.CreatedAt.UTC(), ServiceID: r.ServiceID, PhotoFileID: r.PhotoFileID,
	}
}

func meterOf(r readingRow) meter.Reading {
	return meter.Reading{On: r.ReadingOn, Value: meter.Quantity(r.ValueMilli), Reset: r.IsReset}
}

// UtilityStatus is the contract's UtilityStatus schema (see computeStatus).
type UtilityStatus struct {
	LastReading        *MeterReading   `json:"lastReading"`
	PreviousReading    *MeterReading   `json:"previousReading"`
	Consumption        *meter.Quantity `json:"consumption"`
	Days               *int64          `json:"days"`
	DailyAverage       *meter.Quantity `json:"dailyAverage"`
	ExpectedCostMinor  *int64          `json:"expectedCostMinor"`
	PaidThisMonthMinor int64           `json:"paidThisMonthMinor"`
	// SharedPaidThisMonthMinor: this month's bill paid by other households of
	// a family circle and confirmed by this one (0012_shared_utilities.sql);
	// never in this household's ledger.
	SharedPaidThisMonthMinor int64      `json:"sharedPaidThisMonthMinor"`
	LastPaidAt               *time.Time `json:"lastPaidAt"`
	PrepaidBalanceMinor      *int64     `json:"prepaidBalanceMinor"`
	PrepaidDaysLeft          *int64     `json:"prepaidDaysLeft"`
	AnomalyPercent           *int       `json:"anomalyPercent"`
}

// UtilityService is the contract's UtilityService schema. PropertyName is
// for the bot.
type UtilityService struct {
	ID            int64         `json:"id"`
	PropertyID    int64         `json:"propertyId"`
	Kind          string        `json:"kind"`
	Name          string        `json:"name"`
	Provider      string        `json:"provider"`
	AccountNumber string        `json:"accountNumber"`
	Unit          string        `json:"unit"`
	HasMeter      bool          `json:"hasMeter"`
	Prepaid       bool          `json:"prepaid"`
	Tariff        meter.Tariff  `json:"tariff"`
	Currency      string        `json:"currency"`
	CategoryID    *int64        `json:"categoryId"`
	BillingDay    *int32        `json:"billingDay"`
	ReadingDay    *int32        `json:"readingDay"`
	Archived      bool          `json:"archived"`
	Status        UtilityStatus `json:"status"`
}

type serviceRow = db.GetUtilityServiceRow

func serviceFrom(r serviceRow, st UtilityStatus) UtilityService {
	t := meter.ParseTariff(r.Tariff)
	if t == nil {
		t = meter.Tariff{}
	}
	return UtilityService{
		ID: r.ID, PropertyID: r.PropertyID, Kind: r.Kind, Name: r.Name, Provider: r.Provider,
		AccountNumber: r.AccountNumber, Unit: r.Unit, HasMeter: r.HasMeter, Prepaid: r.Prepaid, Tariff: t,
		Currency: r.Currency, CategoryID: r.CategoryID, BillingDay: r.BillingDay, ReadingDay: r.ReadingDay,
		Archived: r.ArchivedAt != nil, Status: st,
	}
}

// RecurringRule is the contract's RecurringRule schema.
type RecurringRule struct {
	ID               int64      `json:"id"`
	Title            string     `json:"title"`
	Kind             string     `json:"kind"`
	AmountMinor      *int64     `json:"amountMinor"`
	Currency         string     `json:"currency"`
	AccountID        *int64     `json:"accountId"`
	CategoryID       int64      `json:"categoryId"`
	MemberID         int64      `json:"memberId"`
	Frequency        string     `json:"frequency"`
	Weekday          *int32     `json:"weekday"`
	DayOfMonth       *int32     `json:"dayOfMonth"`
	Month            *int32     `json:"month"`
	NextDueOn        string     `json:"nextDueOn"`
	RemindDaysBefore int32      `json:"remindDaysBefore"`
	UtilityServiceID *int64     `json:"utilityServiceId"`
	Paused           bool       `json:"paused"`
	Archived         bool       `json:"archived"`
	LastPaidAt       *time.Time `json:"lastPaidAt"`
}

type ruleRow = db.GetRecurringRuleRow

// timeOf reads a nullable timestamptz scanned into interface{}.
func timeOf(v any) *time.Time {
	if t, ok := v.(time.Time); ok {
		t = t.UTC()
		return &t
	}
	return nil
}

func ruleFrom(r ruleRow) RecurringRule {
	return RecurringRule{
		ID: r.ID, Title: r.Title, Kind: r.Kind, AmountMinor: r.AmountMinor, Currency: r.Currency,
		AccountID: r.AccountID, CategoryID: r.CategoryID, MemberID: r.MemberID, Frequency: r.Frequency,
		Weekday: r.Weekday, DayOfMonth: r.DayOfMonth, Month: r.Month, NextDueOn: formatDate(r.NextDueOn),
		RemindDaysBefore: r.RemindDaysBefore, UtilityServiceID: r.UtilityServiceID,
		Paused: r.PausedAt != nil, Archived: r.ArchivedAt != nil, LastPaidAt: timeOf(r.LastPaidAt),
	}
}
