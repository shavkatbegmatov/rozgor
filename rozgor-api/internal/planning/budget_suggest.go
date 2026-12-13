package planning

import (
	"cmp"
	"context"
	"math/bits"
	"slices"
	"strings"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// ── Byudjet takliflari (budgets/suggestions) ────────────────────────────────
//
// A monthly limit is suggested from what the household actually spent in the
// suggestBaselineMonths whole calendar months before the current one (the
// household's time zone; the current, unfinished month is never read), per
// currency (currencies are never mixed). Existing budgets are not consulted:
// the client decides what to create with createBudget / updateBudget.
//
// A scope's month value is what a budget on it would have shown as spentMinor
// for that month (ListBudgetsWithSpent): a category scope is the top-level
// category and its children (archived children too — the budget counts
// them), the general scope every expense leg of the currency ("Sirli
// xarajat" included). The raw sum of the month is clamped at 0 (a month of
// refunds is no spending).
//
//   - coverage: a currency is suggested only when its general month value is
//     positive in every baseline month; a history recorded only in part makes
//     no limit, not even a category one;
//   - the general limit (categoryId nil) for every covered currency;
//   - a category limit only for a top-level, non-archived expense category
//     other than the "Sirli xarajat" system category (a sealed expense names
//     nothing; its legs count in the general limit only), when its month
//     value is positive in at least suggestMinActive baseline months and its
//     baseline sum is at least suggestMinSharePercent of the currency's
//     general baseline sum (exact integers);
//   - usual = baseline sum ÷ suggestBaselineMonths, rounded half up;
//     suggested = usual rounded up to two significant digits
//     (roundUpTwoSignificant). An item whose usual exceeds
//     ledger.MaxAmountMinor is dropped (createBudget would refuse it; the
//     rounding of a value within it stays within it);
//   - order: currency; within it the general limit first, then categories by
//     usual, biggest first (category id on a tie), at most suggestMaxCategories
//     per currency.
//
// Every amount comes from postings (the expense-category legs). One query
// reads the three months; the rule itself is pickBudgetSuggestions, a pure
// function. Nothing is written.

// The rule's thresholds (contract: listBudgetSuggestions).
const (
	suggestBaselineMonths  = 3  // whole months before the current one
	suggestMinActive       = 2  // baseline months with spending in the category
	suggestMinSharePercent = 3  // category sum ≥ 3 % of the currency's general sum
	suggestMaxCategories   = 10 // category items per currency
)

// BudgetSuggestions is budgets/suggestions: limits suggested from the
// baseline months' spending.
type BudgetSuggestions struct {
	BaselineMonths []string           `json:"baselineMonths"` // YYYY-MM, oldest first
	Items          []BudgetSuggestion `json:"items"`
}

// BudgetSuggestion is one suggested monthly limit in one currency.
type BudgetSuggestion struct {
	CategoryID *int64 `json:"categoryId"` // nil: the general monthly limit
	Currency   string `json:"currency"`
	// MonthsMinor is the scope's spending in each baseline month (as the
	// budget would count it, clamped at 0), in BaselineMonths order.
	MonthsMinor    [suggestBaselineMonths]int64 `json:"monthsMinor"`
	UsualMinor     int64                        `json:"usualMinor"`     // baseline sum ÷ 3, rounded half up
	SuggestedMinor int64                        `json:"suggestedMinor"` // UsualMinor rounded up to two significant digits
}

// BudgetSuggestions returns the limits suggested from the household's last
// three whole months (owner, adult).
func (s *Service) BudgetSuggestions(ctx context.Context, userID, householdID int64) (BudgetSuggestions, error) {
	var out BudgetSuggestions
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permManage)
		if err != nil {
			return err
		}
		loc := location(m.Timezone)
		labels, from, to := suggestWindow(s.now().In(loc), loc)
		rows, err := suggestRows(ctx, tx, householdID, zoneName(m.Timezone), from, to)
		if err != nil {
			return err
		}
		out = BudgetSuggestions{BaselineMonths: labels[:], Items: pickBudgetSuggestions(labels, rows)}
		return nil
	})
	return out, err
}

// suggestWindow is the baseline of today (the household's local time): the
// months' labels, oldest first, and the [from, to) range the query reads in
// loc — from the first baseline month's start to the current month's start.
func suggestWindow(today time.Time, loc *time.Location) (labels [suggestBaselineMonths]string, from, to time.Time) {
	current := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	for i := range labels {
		labels[i] = current.AddDate(0, i-suggestBaselineMonths, 0).Format(monthLayout)
	}
	from, _ = monthBounds(current.AddDate(0, -suggestBaselineMonths, 0), loc)
	to, _ = monthBounds(current, loc)
	return labels, from, to
}

// suggestRow is the raw sum of one month's expense-category legs in one
// currency and top-level category scope.
type suggestRow struct {
	Month    string // YYYY-MM in the household's time zone
	Currency string
	ScopeID  int64 // the top-level category: the leg's category or its parent
	Archived bool  // the top-level category is archived
	Secret   bool  // the leg's category (or its top-level one) is "Sirli xarajat"
	Minor    int64 // raw sum; negative when refunds outweigh spending
}

// suggestSQL sums the expense-category legs of [$3, $4) per local month (time
// zone $2), currency and top-level category (categories are two levels deep,
// as in ListBudgetsWithSpent), with the flags the rule needs. Signs as in
// ListBudgetsWithSpent: an expense leg is positive spending.
const suggestSQL = `
SELECT to_char(t.occurred_at AT TIME ZONE $2::text, 'YYYY-MM'), p.currency, top.id,
       top.archived_at IS NOT NULL,
       (c.system_key IS NOT DISTINCT FROM $5::text OR top.system_key IS NOT DISTINCT FROM $5::text),
       SUM(p.amount_minor)::bigint
FROM transactions t
JOIN postings p ON p.transaction_id = t.id AND p.household_id = t.household_id AND p.leg = 'category'
JOIN categories c ON c.id = p.category_id AND c.household_id = p.household_id AND c.kind = 'expense'
JOIN categories top ON top.id = COALESCE(c.parent_id, c.id) AND top.household_id = c.household_id
WHERE t.household_id = $1 AND t.occurred_at >= $3 AND t.occurred_at < $4
GROUP BY 1, 2, 3, 4, 5`

// suggestRows runs suggestSQL as the caller (RLS applies).
func suggestRows(ctx context.Context, tx *store.Tx, householdID int64, zone string, from, to time.Time) ([]suggestRow, error) {
	rows, err := tx.Raw.Query(ctx, suggestSQL, householdID, zone, from, to, ledger.SystemKeySecret)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []suggestRow
	for rows.Next() {
		var r suggestRow
		if err := rows.Scan(&r.Month, &r.Currency, &r.ScopeID, &r.Archived, &r.Secret, &r.Minor); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// suggestMonths is a scope's raw sums, one per baseline month, oldest first.
type suggestMonths [suggestBaselineMonths]s128

// clamped is the month values: each raw sum, 0 when not positive.
func (m *suggestMonths) clamped() [suggestBaselineMonths]u128 {
	var out [suggestBaselineMonths]u128
	for i, v := range m {
		out[i] = v.clamped()
	}
	return out
}

// pickBudgetSuggestions applies the rule (see the top of this file) to the
// rows of the baseline months (YYYY-MM, oldest first); rows of other months
// are ignored. Never nil.
func pickBudgetSuggestions(baseline [suggestBaselineMonths]string, rows []suggestRow) []BudgetSuggestion {
	slot := map[string]int{}
	for i, b := range baseline {
		slot[b] = i
	}
	type key struct {
		currency string
		scope    int64
	}
	general := map[string]*suggestMonths{}
	scopes := map[key]*suggestMonths{}
	for _, r := range rows {
		i, ok := slot[r.Month]
		if !ok {
			continue
		}
		g := general[r.Currency]
		if g == nil {
			g = &suggestMonths{}
			general[r.Currency] = g
		}
		g[i] = g[i].add(r.Minor)
		if r.Secret || r.Archived {
			continue // counted in the general limit only
		}
		k := key{r.Currency, r.ScopeID}
		s := scopes[k]
		if s == nil {
			s = &suggestMonths{}
			scopes[k] = s
		}
		s[i] = s[i].add(r.Minor)
	}

	items := []BudgetSuggestion{}
	totals := map[string]u128{} // covered currencies: the general baseline sum
	for currency, g := range general {
		months := g.clamped()
		if slices.ContainsFunc(months[:], u128.zero) {
			continue
		}
		total := sumOf(months)
		totals[currency] = total
		if it, ok := suggestion(nil, currency, months, total); ok {
			items = append(items, it)
		}
	}
	for k, s := range scopes {
		total, covered := totals[k.currency]
		if !covered {
			continue
		}
		months := s.clamped()
		active := 0
		for _, v := range months {
			if !v.zero() {
				active++
			}
		}
		sum := sumOf(months)
		// sum × 100 ≥ share × total
		if active < suggestMinActive || sum.times(100).less(total.times(suggestMinSharePercent)) {
			continue
		}
		id := k.scope
		if it, ok := suggestion(&id, k.currency, months, sum); ok {
			items = append(items, it)
		}
	}
	slices.SortFunc(items, func(a, b BudgetSuggestion) int {
		if c := strings.Compare(a.Currency, b.Currency); c != 0 {
			return c
		}
		switch {
		case a.CategoryID == nil && b.CategoryID == nil:
			return 0
		case a.CategoryID == nil:
			return -1
		case b.CategoryID == nil:
			return 1
		}
		if c := cmp.Compare(b.UsualMinor, a.UsualMinor); c != 0 {
			return c
		}
		return cmp.Compare(*a.CategoryID, *b.CategoryID)
	})
	out := items[:0]
	categories := map[string]int{}
	for _, it := range items {
		if it.CategoryID != nil {
			if categories[it.Currency] == suggestMaxCategories {
				continue
			}
			categories[it.Currency]++
		}
		out = append(out, it)
	}
	return out
}

// suggestion is the item of a scope with month values months (clamped) and
// their sum: false when its usual amount is beyond ledger.MaxAmountMinor.
func suggestion(category *int64, currency string, months [suggestBaselineMonths]u128, sum u128) (BudgetSuggestion, bool) {
	if sum.hi != 0 { // usual ≥ 2⁶⁴ ÷ 3, far beyond the limit (and divRound's range)
		return BudgetSuggestion{}, false
	}
	usual := sum.divRound(suggestBaselineMonths)
	if usual > ledger.MaxAmountMinor {
		return BudgetSuggestion{}, false
	}
	it := BudgetSuggestion{CategoryID: category, Currency: currency, UsualMinor: usual, SuggestedMinor: roundUpTwoSignificant(usual)}
	for i, v := range months {
		it.MonthsMinor[i] = int64(v.lo) // v ≤ sum ≤ 3 × MaxAmountMinor + 1: fits
	}
	return it, true
}

func sumOf(months [suggestBaselineMonths]u128) u128 {
	var s u128
	for _, v := range months {
		s = s.add(v)
	}
	return s
}

// roundUpTwoSignificant rounds v up to two significant digits (274 533 333 →
// 280 000 000, 101 → 110, 994 → 1 000); a value under 100 is unchanged. For v
// in [0, ledger.MaxAmountMinor] the result stays within it (10^13 is a power
// of ten).
func roundUpTwoSignificant(v int64) int64 {
	if v < 100 {
		return v
	}
	p := int64(1)
	for v/p >= 100 {
		p *= 10
	}
	return (v + p - 1) / p * p
}

// add is a + b; the caller keeps the sum within 128 bits.
func (a u128) add(b u128) u128 {
	lo, carry := bits.Add64(a.lo, b.lo, 0)
	return u128{a.hi + b.hi + carry, lo}
}

// sub is a − b for b ≤ a.
func (a u128) sub(b u128) u128 {
	lo, borrow := bits.Sub64(a.lo, b.lo, 0)
	return u128{a.hi - b.hi - borrow, lo}
}

func (a u128) zero() bool { return a.hi == 0 && a.lo == 0 }

// s128 is a signed sum of int64 values, kept as pos − neg: a month's raw sum
// over categories is not bounded by int64.
type s128 struct{ pos, neg u128 }

// add is a + v (any int64, math.MinInt64 included).
func (a s128) add(v int64) s128 {
	if v >= 0 {
		a.pos = a.pos.plus(v)
	} else {
		a.neg = a.neg.add(u128{lo: uint64(-(v + 1)) + 1}) // |v| without overflowing int64
	}
	return a
}

// clamped is the sum when it is positive, 0 otherwise.
func (a s128) clamped() u128 {
	if !a.neg.less(a.pos) {
		return u128{}
	}
	return a.pos.sub(a.neg)
}
