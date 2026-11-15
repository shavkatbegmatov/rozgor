package planning

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Budget is the contract's Budget schema: a monthly limit with its use in
// the requested month.
type Budget struct {
	ID           int64  `json:"id"`
	CategoryID   *int64 `json:"categoryId"` // nil: the general monthly limit
	Currency     string `json:"currency"`
	AmountMinor  int64  `json:"amountMinor"`
	AlertPercent int    `json:"alertPercent"`
	Archived     bool   `json:"archived"`
	SpentMinor   int64  `json:"spentMinor"`
	// RemainingMinor is AmountMinor − SpentMinor (negative when overspent).
	RemainingMinor int64 `json:"remainingMinor"`
	// Percent is floor(SpentMinor × 100 / AmountMinor), may exceed 100.
	Percent int `json:"percent"`
	// SafeToSpendTodayMinor: only for the general limit in the current
	// month — the remaining amount ÷ the days left in the month (today
	// included), 0 when nothing remains.
	SafeToSpendTodayMinor *int64 `json:"safeToSpendTodayMinor"`
}

// BudgetCreate is the contract's BudgetInput.
type BudgetCreate struct {
	CategoryID   *int64 // nil: the general limit
	Currency     string // "": the household's base currency
	AmountMinor  *int64
	AlertPercent *int // nil: 80
}

// BudgetPatch changes a budget; nil = unchanged. Category and currency never change.
type BudgetPatch struct {
	AmountMinor  *int64 `json:"amountMinor"`
	AlertPercent *int   `json:"alertPercent"`
	Archived     *bool  `json:"archived"`
}

// Empty reports whether the patch changes nothing.
func (p BudgetPatch) Empty() bool {
	return p.AmountMinor == nil && p.AlertPercent == nil && p.Archived == nil
}

// monthState is what a budget's derived fields depend on: whether the
// listed month is the current one, today's day and the month's length.
type monthState struct {
	current   bool
	daysLeft  int64 // today included
	periodStr string
}

func (s *Service) monthOf(m access.Membership, period *time.Time) (time.Time, time.Time, monthState) {
	loc := location(m.Timezone)
	today := s.now().In(loc)
	cur := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	p := cur
	if period != nil {
		p = time.Date(period.Year(), period.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	from, to := monthBounds(p, loc)
	st := monthState{current: p.Equal(cur), periodStr: ledger.FormatPeriod(p)}
	if st.current {
		days := int64(time.Date(p.Year(), p.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day())
		st.daysLeft = days - int64(today.Day()) + 1
	}
	return from, to, st
}

func budgetFrom(r db.ListBudgetsWithSpentRow, st monthState) Budget {
	b := Budget{
		ID: r.ID, CategoryID: r.CategoryID, Currency: r.Currency, AmountMinor: r.AmountMinor,
		AlertPercent: int(r.AlertPercent), Archived: r.ArchivedAt != nil, SpentMinor: r.SpentMinor,
		RemainingMinor: r.AmountMinor - r.SpentMinor, Percent: percentOf(r.SpentMinor, r.AmountMinor),
	}
	if r.CategoryID == nil && st.current && st.daysLeft > 0 {
		safe := int64(0)
		if b.RemainingMinor > 0 {
			safe = b.RemainingMinor / st.daysLeft
		}
		b.SafeToSpendTodayMinor = &safe
	}
	return b
}

// listBudgets is ListBudgets inside tx (budgetID: just that one, archived or not).
func (s *Service) listBudgets(ctx context.Context, tx *store.Tx, m access.Membership, period *time.Time, budgetID *int64, includeArchived bool) (string, []Budget, error) {
	from, to, st := s.monthOf(m, period)
	rows, err := tx.ListBudgetsWithSpent(ctx, db.ListBudgetsWithSpentParams{
		HouseholdID: m.HouseholdID, BudgetID: budgetID, IncludeArchived: includeArchived, FromAt: from, ToAt: to,
	})
	out := make([]Budget, 0, len(rows))
	for _, r := range rows {
		out = append(out, budgetFrom(r, st))
	}
	return st.periodStr, out, err
}

// ListBudgets returns the household's active budgets with their spending in
// month (a civil date in it; nil: the current month in the household's time
// zone) and that month as YYYY-MM. One query for all budgets.
func (s *Service) ListBudgets(ctx context.Context, userID, householdID int64, month *time.Time) (string, []Budget, error) {
	return s.ListAllBudgets(ctx, userID, householdID, month, false)
}

// ListAllBudgets is ListBudgets that, with includeArchived, also returns the
// archived budgets (after the active ones) with their spending in the month
// computed the same way, so one can be offered for restoring.
func (s *Service) ListAllBudgets(ctx context.Context, userID, householdID int64, month *time.Time, includeArchived bool) (string, []Budget, error) {
	var (
		label string
		out   []Budget
	)
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permRead)
		if err != nil {
			return err
		}
		label, out, err = s.listBudgets(ctx, tx, m, month, nil, includeArchived)
		return err
	})
	return label, out, err
}

// BudgetStatus returns one budget (archived too) with its spending in the
// current month: what the bot shows for a budget alert.
func (s *Service) BudgetStatus(ctx context.Context, userID, householdID, budgetID int64) (Budget, error) {
	var out Budget
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permRead)
		if err != nil {
			return err
		}
		out, err = s.oneBudget(ctx, tx, m, budgetID)
		return err
	})
	return out, err
}

func (s *Service) oneBudget(ctx context.Context, tx *store.Tx, m access.Membership, id int64) (Budget, error) {
	_, list, err := s.listBudgets(ctx, tx, m, nil, &id, false)
	if err != nil {
		return Budget{}, err
	}
	if len(list) == 0 {
		return Budget{}, access.ErrNotFound
	}
	return list[0], nil
}

func checkAmount(f access.Fields, field string, v int64) {
	if v < 1 || v > ledger.MaxAmountMinor {
		f.Set(field, access.ReasonOutOfRange)
	}
}

func checkAlert(f access.Fields, v int) {
	if v < minAlert || v > maxAlert {
		f.Set("alertPercent", access.ReasonOutOfRange)
	}
}

// budgetCategory checks a budget's category: in the household (else
// ErrNotFound), an expense category, not archived.
func budgetCategory(ctx context.Context, tx *store.Tx, householdID, id int64) error {
	c, err := tx.GetCategory(ctx, db.GetCategoryParams{ID: id, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return access.ErrNotFound
	}
	if err != nil {
		return err
	}
	if c.Kind != ledger.TypeExpense {
		return access.Invalid("categoryId", ReasonKindMismatch)
	}
	if c.ArchivedAt != nil {
		return access.Archived("categoryId")
	}
	return nil
}

func validCurrency(c string) bool {
	if len(c) != 3 {
		return false
	}
	for i := range 3 {
		if c[i] < 'A' || c[i] > 'Z' {
			return false
		}
	}
	return true
}

// CreateBudget sets a monthly limit (owner, adult): for one expense
// category (and its children) or, without a category, for all expenses; in
// one currency. One active budget per key (409 conflict); at most
// access.LimitBudgets active ones.
func (s *Service) CreateBudget(ctx context.Context, userID, householdID int64, in BudgetCreate) (Budget, error) {
	var out Budget
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permManage)
		if err != nil {
			return err
		}
		f := access.Fields{}
		var amount int64
		if in.AmountMinor == nil {
			f.Set("amountMinor", httpx.ReasonRequired)
		} else {
			amount = *in.AmountMinor
			checkAmount(f, "amountMinor", amount)
		}
		alert := defaultAlert
		if in.AlertPercent != nil {
			alert = *in.AlertPercent
			checkAlert(f, alert)
		}
		currency := in.Currency
		if currency == "" {
			currency = m.BaseCurrency
		} else if !validCurrency(currency) {
			f.Set("currency", httpx.ReasonInvalid)
		}
		if err := f.Err(); err != nil {
			return err
		}
		if in.CategoryID != nil {
			if err := budgetCategory(ctx, tx, householdID, *in.CategoryID); err != nil {
				return err
			}
		}
		if err := access.Reserve(ctx, tx, householdID, access.LimitBudgets); err != nil {
			return err
		}
		taken, err := tx.ActiveBudgetExists(ctx, db.ActiveBudgetExistsParams{HouseholdID: householdID, Currency: currency, CategoryID: in.CategoryID})
		if err != nil {
			return err
		}
		if taken {
			return access.ErrConflict
		}
		id, err := tx.CreateBudget(ctx, db.CreateBudgetParams{
			HouseholdID: householdID, CategoryID: in.CategoryID, Currency: currency, AmountMinor: amount,
			AlertPercent: int32(alert), CreatedBy: m.ID,
		})
		if isUnique(err, "budgets_active_uq") {
			return access.ErrConflict
		}
		if err != nil {
			return err
		}
		if out, err = s.oneBudget(ctx, tx, m, id); err != nil {
			return err
		}
		return ledger.Audit(ctx, tx, householdID, m.ID, "budget.create", id, nil, out)
	})
	return out, err
}

// UpdateBudget changes a budget's amount or alert percentage, or archives
// or restores it (owner, adult). Restoring checks the one-active-per-key
// rule (409) and the limit.
func (s *Service) UpdateBudget(ctx context.Context, userID, householdID, id int64, p BudgetPatch) (Budget, error) {
	var out Budget
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permManage)
		if err != nil {
			return err
		}
		cur, err := tx.GetBudget(ctx, db.GetBudgetParams{ID: id, HouseholdID: householdID})
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		next := db.UpdateBudgetParams{AmountMinor: cur.AmountMinor, AlertPercent: cur.AlertPercent, Archived: cur.ArchivedAt != nil, ID: id, HouseholdID: householdID}
		f := access.Fields{}
		if p.AmountMinor != nil {
			checkAmount(f, "amountMinor", *p.AmountMinor)
			next.AmountMinor = *p.AmountMinor
		}
		if p.AlertPercent != nil {
			checkAlert(f, *p.AlertPercent)
			next.AlertPercent = int32(*p.AlertPercent)
		}
		if p.Archived != nil {
			next.Archived = *p.Archived
		}
		if err := f.Err(); err != nil {
			return err
		}
		if cur.ArchivedAt != nil && !next.Archived { // restore
			if cur.CategoryID != nil {
				if err := budgetCategory(ctx, tx, householdID, *cur.CategoryID); err != nil {
					return err
				}
			}
			if err := access.Reserve(ctx, tx, householdID, access.LimitBudgets); err != nil {
				return err
			}
			taken, err := tx.ActiveBudgetExists(ctx, db.ActiveBudgetExistsParams{
				HouseholdID: householdID, Currency: cur.Currency, CategoryID: cur.CategoryID, ExceptID: id,
			})
			if err != nil {
				return err
			}
			if taken {
				return access.ErrConflict
			}
		}
		before, err := s.oneBudget(ctx, tx, m, id)
		if err != nil {
			return err
		}
		n, err := tx.UpdateBudget(ctx, next)
		if isUnique(err, "budgets_active_uq") {
			return access.ErrConflict
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return access.ErrNotFound
		}
		if out, err = s.oneBudget(ctx, tx, m, id); err != nil {
			return err
		}
		return ledger.Audit(ctx, tx, householdID, m.ID, "budget.update", id, before, out)
	})
	return out, err
}
