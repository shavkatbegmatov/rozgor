// Package planning owns the 4-bosqich resources around the ledger: monthly
// budgets, savings goals, analytics, the exports (CSV and the household's
// full JSON copy) and the household's linked Telegram group.
//
// Every user-facing Service method runs in store.WithUser transactions: the
// caller's role is checked first (access package), every id is resolved
// inside the caller's household (another household's id is
// access.ErrNotFound), and row-level security is the second line of defence.
// Roles (docs/openapi.yaml, "Rejalashtirish va tahlil"):
//
//   - read budgets, goals, analytics, the CSV export, the linked group:
//     owner, adult, proxy, viewer (access.ReadLedger);
//   - create, edit and archive budgets and goals: owner, adult
//     (access.ManageLedger);
//   - the household's JSON copy, linking, configuring and unlinking the
//     group: owner (access.ManageHousehold);
//   - child: nothing.
//
// Budget spending and every analytics total are computed from postings (the
// category legs of expense and income categories); a budget never blocks a
// transaction. A goal's progress is its linked account's balance. Money is
// int64 minor units; currencies are never mixed.
//
// This package never writes transactions or postings. A goal that opens a
// new savings account does it through ledger.Service.CreateAccountTx in the
// goal's own database transaction.
package planning

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"math/big"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// Permissions of this package, in terms of the access role table.
const (
	permRead   = access.ReadLedger      // owner, adult, proxy, viewer
	permManage = access.ManageLedger    // owner, adult: budgets, goals
	permOwner  = access.ManageHousehold // owner: JSON copy, group settings
)

// Limits of the analytics and export ranges (contract).
const (
	MaxMonths     = 24                  // analytics/monthly: months, both ends included
	MaxRangeDays  = ledger.MaxRangeDays // analytics/breakdown and the CSV export
	maxBreakdown  = 20_000
	defaultPage   = 500
	minYear       = 1900
	maxYear       = 2200
	defaultZone   = "Asia/Tashkent"
	percentCap    = 1_000_000 // a percent beyond this is shown as this
	defaultIcon   = "coins"
	defaultAlert  = 80
	minAlert      = 50
	maxAlert      = 99
	maxGoalTitle  = 80
	maxChatTitle  = 120
	defaultGoalAc = "deposit" // a goal's new account: a savings deposit
)

// Validation reasons specific to this package.
const (
	ReasonKindMismatch = "kind_mismatch" // a budget on an income category
)

// Service implements the package on top of the store.
type Service struct {
	Store  *store.Store
	Ledger *ledger.Service  // opens a goal's new account (nil: one on Store)
	Now    func() time.Time // nil: time.Now
	Page   int              // export page size (rows per query); 0: 500
	// SheetRows caps the transactions of one xlsx export; 0: MaxSheetRows
	// (Excel's limit). Tests set a small one.
	SheetRows int
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) ledger() *ledger.Service {
	if s.Ledger != nil {
		return s.Ledger
	}
	return &ledger.Service{Store: s.Store, Now: s.Now}
}

func (s *Service) page() int {
	if s.Page > 0 {
		return s.Page
	}
	return defaultPage
}

func (s *Service) withUser(ctx context.Context, userID int64, fn func(tx *store.Tx) error) error {
	return access.Classify(ctx, s.Store.WithUser(ctx, userID, fn))
}

// location is the household's time zone (Asia/Tashkent when unknown).
func location(tz string) *time.Location {
	if tz != "" {
		if loc, err := time.LoadLocation(tz); err == nil {
			return loc
		}
	}
	if loc, err := time.LoadLocation(defaultZone); err == nil {
		return loc
	}
	return time.FixedZone("UTC+5", 5*3600)
}

// zoneName is the name passed to SQL's AT TIME ZONE (the household's zone,
// or the default when it is not a known zone).
func zoneName(tz string) string {
	if tz != "" {
		if _, err := time.LoadLocation(tz); err == nil {
			return tz
		}
	}
	return defaultZone
}

// civil is the calendar date of t (in t's location) at midnight UTC.
func civil(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// monthBounds is [first day 00:00, next first day 00:00) of period's month
// in loc (period: any day of the month, civil).
func monthBounds(period time.Time, loc *time.Location) (time.Time, time.Time) {
	y, m, _ := period.Date()
	return time.Date(y, m, 1, 0, 0, 0, 0, loc), time.Date(y, m+1, 1, 0, 0, 0, 0, loc)
}

// percentOf is floor(part × 100 / whole) for whole > 0, 0 for part ≤ 0,
// capped at percentCap; exact for any int64.
func percentOf(part, whole int64) int {
	if part <= 0 || whole <= 0 {
		return 0
	}
	if part <= math.MaxInt64/100 {
		return int(min(part*100/whole, percentCap))
	}
	q := new(big.Int).Mul(big.NewInt(part), big.NewInt(100))
	q.Quo(q, big.NewInt(whole))
	if !q.IsInt64() || q.Int64() > percentCap {
		return percentCap
	}
	return int(q.Int64())
}

// isUnique reports whether err is a unique violation of one of constraints.
func isUnique(err error, constraints ...string) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		return false
	}
	for _, c := range constraints {
		if pgErr.ConstraintName == c {
			return true
		}
	}
	return len(constraints) == 0
}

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

func validYear(t time.Time) bool { return t.Year() >= minYear && t.Year() <= maxYear }
