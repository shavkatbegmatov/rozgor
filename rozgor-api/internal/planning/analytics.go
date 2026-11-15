package planning

import (
	"context"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// MonthlyItem is one row of analytics/monthly.
type MonthlyItem struct {
	Month        string `json:"month"` // YYYY-MM
	Currency     string `json:"currency"`
	ExpenseMinor int64  `json:"expenseMinor"`
	IncomeMinor  int64  `json:"incomeMinor"`
}

// BreakdownItem is one row of analytics/breakdown.
type BreakdownItem struct {
	Key          string `json:"key"`
	Currency     string `json:"currency"`
	ExpenseMinor int64  `json:"expenseMinor"`
	IncomeMinor  int64  `json:"incomeMinor"`
	Count        int    `json:"count"`
}

// Breakdown dimensions.
const (
	ByCategory    = "category"
	ByMember      = "member"
	ByAccountType = "accountType"
	ByDay         = "day"
)

var breakdowns = map[string]bool{ByCategory: true, ByMember: true, ByAccountType: true, ByDay: true}

// CheckMonths validates an analytics/monthly range: both YYYY-MM periods
// (first days), to not before from, at most MaxMonths months.
func CheckMonths(from, to time.Time) error {
	n := (to.Year()-from.Year())*12 + int(to.Month()-from.Month()) + 1
	switch {
	case n < 1:
		return access.Invalid("to", httpx.ReasonInvalid)
	case n > MaxMonths:
		return access.Invalid("to", access.ReasonOutOfRange)
	}
	return nil
}

// CheckRange validates a [from, to) time range of at most MaxRangeDays days.
func CheckRange(from, to time.Time) error {
	switch {
	case !from.Before(to):
		return access.Invalid("to", httpx.ReasonInvalid)
	case to.Sub(from) > MaxRangeDays*24*time.Hour:
		return access.Invalid("to", access.ReasonOutOfRange)
	case !validYear(from) || !validYear(to):
		return access.Invalid("from", access.ReasonOutOfRange)
	}
	return nil
}

// Monthly returns expense and income per month and currency for the months
// from..to (first days of months, both included, household time zone).
func (s *Service) Monthly(ctx context.Context, userID, householdID int64, from, to time.Time) ([]MonthlyItem, error) {
	if err := CheckMonths(from, to); err != nil {
		return nil, err
	}
	out := []MonthlyItem{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permRead)
		if err != nil {
			return err
		}
		loc := location(m.Timezone)
		start, _ := monthBounds(from, loc)
		_, end := monthBounds(to, loc)
		rows, err := tx.MonthlyAnalytics(ctx, db.MonthlyAnalyticsParams{Tz: zoneName(m.Timezone), HouseholdID: householdID, FromAt: start, ToAt: end})
		for _, r := range rows {
			out = append(out, MonthlyItem{Month: r.Month, Currency: r.Currency, ExpenseMinor: r.ExpenseMinor, IncomeMinor: r.IncomeMinor})
		}
		return err
	})
	return out, err
}

// Breakdown returns expense and income in [from, to) per key of by
// (ByCategory, ByMember, ByAccountType, ByDay) and currency.
func (s *Service) Breakdown(ctx context.Context, userID, householdID int64, by string, from, to time.Time) ([]BreakdownItem, error) {
	if !breakdowns[by] {
		return nil, access.Invalid("by", httpx.ReasonInvalid)
	}
	if err := CheckRange(from, to); err != nil {
		return nil, err
	}
	out := []BreakdownItem{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permRead)
		if err != nil {
			return err
		}
		rows, err := tx.BreakdownAnalytics(ctx, db.BreakdownAnalyticsParams{
			By: by, Tz: zoneName(m.Timezone), HouseholdID: householdID, FromAt: from, ToAt: to, Lim: maxBreakdown,
		})
		for _, r := range rows {
			out = append(out, BreakdownItem{Key: r.Key, Currency: r.Currency, ExpenseMinor: r.ExpenseMinor, IncomeMinor: r.IncomeMinor, Count: int(r.TxCount)})
		}
		return err
	})
	return out, err
}
