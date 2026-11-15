package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// 3-bosqich: the month a utility payment is for. "Paid for this bill" is
// decided by transactions.utility_period, never by the day the money moved:
// a bill of 1 December paid on 30 November is December's, and November's
// bill paid late on 2 December is still November's.

// ErrAlreadyPaid: a bill payment asked to be the only one of its service and
// month (NewTransaction.UtilityOnce) found one recorded already. The
// transaction returned with it is that payment.
var ErrAlreadyPaid = errors.New("utility bill already paid for that month")

// PeriodOf is the first day of t's calendar month (civil, midnight UTC). t is
// read as a civil date: convert an instant to the household's zone first.
func PeriodOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
}

// PeriodAt is the month of the instant t in the household's time zone tz.
func PeriodAt(t time.Time, tz string) time.Time { return PeriodOf(t.In(zone(tz))) }

// FormatPeriod renders a period as the contract's YYYY-MM.
func FormatPeriod(p time.Time) string { return p.Format("2006-01") }

// ParsePeriod reads YYYY-MM (a real month in the supported years).
func ParsePeriod(s string) (time.Time, bool) {
	if len(s) != 7 {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01", s)
	if err != nil || !validDate(t) {
		return time.Time{}, false
	}
	return t, true
}

// Period is the contract's utilityPeriod in a request: "YYYY-MM"; anything
// else is a 400. The value is the first day of that month.
type Period struct{ time.Time }

// UnmarshalJSON implements json.Unmarshaler.
func (p *Period) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	t, ok := ParsePeriod(s)
	if !ok {
		return errors.New("utilityPeriod: not YYYY-MM")
	}
	p.Time = t
	return nil
}

// Ptr returns nil for a nil *Period, else its time.
func (p *Period) Ptr() *time.Time {
	if p == nil {
		return nil
	}
	t := p.Time
	return &t
}

func periodString(p *time.Time) *string {
	if p == nil {
		return nil
	}
	s := FormatPeriod(*p)
	return &s
}

func zone(tz string) *time.Location {
	if loc, err := time.LoadLocation(tz); err == nil && tz != "" {
		return loc
	}
	if loc, err := time.LoadLocation(defaultTimezone); err == nil {
		return loc
	}
	return time.UTC
}

// MoveRuleDue moves a recurring rule's due date from expected to next
// through app_move_rule_due (one schedule step forward or back, only while the
// rule is still due on expected, only for members who may write
// transactions). moved is false when nothing changed.
func MoveRuleDue(ctx context.Context, tx *store.Tx, ruleID int64, expected, next time.Time) (bool, error) {
	var moved *time.Time
	err := tx.Raw.QueryRow(ctx, "SELECT app_move_rule_due($1::bigint, $2::date, $3::date)", ruleID, expected, next).Scan(&moved)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return moved != nil, err
}
