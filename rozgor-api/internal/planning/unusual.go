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

// ── Odatdagidan koʻp (analytics/unusual) ────────────────────────────────────
//
// A month's spending in each expense category is compared with the same
// category's usual spending over the months before it (the baseline). A
// category is returned when all of these hold, per currency (currencies are
// never mixed):
//
//   - coverage: every baseline month, taken whole, has some expense in the
//     currency. A household that started recording last month would
//     otherwise see every category as "more than usual";
//   - the category had spending in at least unusualMinActive baseline months,
//     so a one-off purchase is not what is usual;
//   - usual = baseline sum ÷ unusualBaselineMonths, rounded half up, is
//     positive and the month's amount is at least unusualMinRisePercent above
//     it;
//   - the excess (amount − usual) is at least unusualMinSharePercent of the
//     currency's usual total expense (every expense category, the baseline
//     sum ÷ unusualBaselineMonths): a small category going from 10 000 to
//     20 000 is noise, not news.
//
// Compared days: a past month is compared whole with whole months. The
// current, unfinished month (household time zone) is compared day for day:
// when today is day N, only days 1..N of it and of each baseline month count
// (a shorter month whole) — a month's first week against whole months would
// never be above usual.
//
// The category is the posting's (a child category is its own, as in
// analytics/breakdown). The "Sirli xarajat" system category is never an item
// — a sealed expense names nothing, and an item would only point at secrets —
// but its amounts are expense: they count in the total and the coverage.
// Archived categories are compared like any other (the money was spent).
//
// Every amount comes from postings (the expense-category legs, as in
// analytics/monthly); a non-positive sum is no spending. One query reads the
// four months; the rule itself is pickUnusual, a pure function.

// The rule's thresholds (contract: getUnusualSpending).
const (
	unusualBaselineMonths  = 3  // months before the requested one
	unusualMinActive       = 2  // baseline months with spending in the category
	unusualMinRisePercent  = 30 // amount ≥ usual × (100 + 30) %
	unusualMinSharePercent = 5  // excess ≥ 5 % of the currency's usual total
	unusualMaxPerCurrency  = 5  // items per currency
)

const monthLayout = "2006-01" // the contract's YYYY-MM

// UnusualSpending is analytics/unusual: the expense categories of Month
// spent clearly more than usual.
type UnusualSpending struct {
	Month          string   `json:"month"`          // YYYY-MM
	BaselineMonths []string `json:"baselineMonths"` // YYYY-MM, oldest first
	// ThroughDay is N when Month is the current month (days 1..N compared);
	// nil for a past month (whole months).
	ThroughDay *int              `json:"throughDay"`
	Items      []UnusualCategory `json:"items"` // by currency, then excess, biggest first
}

// UnusualCategory is one category spent more than usual in one currency.
type UnusualCategory struct {
	CategoryID  int64  `json:"categoryId"`
	Currency    string `json:"currency"`
	AmountMinor int64  `json:"amountMinor"` // the month's spending (compared days)
	UsualMinor  int64  `json:"usualMinor"`  // baseline sum ÷ 3, rounded half up
	Percent     int    `json:"percent"`     // (amount − usual) × 100 / usual, floored (≥ 30)
}

// Unusual returns the categories of month (any day of it, civil) spent
// clearly more than usual (any role that reads the ledger). A future month
// is a validation error (month: out_of_range).
func (s *Service) Unusual(ctx context.Context, userID, householdID int64, month time.Time) (UnusualSpending, error) {
	var out UnusualSpending
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permRead)
		if err != nil {
			return err
		}
		loc := location(m.Timezone)
		w, err := newUnusualWindow(month, s.now().In(loc))
		if err != nil {
			return err
		}
		from, to := w.bounds(loc)
		rows, err := unusualRows(ctx, tx, householdID, zoneName(m.Timezone), from, to, w.throughDay)
		if err != nil {
			return err
		}
		out = w.result(pickUnusual(w.label(), w.baselineLabels(), rows))
		return nil
	})
	return out, err
}

// unusualWindow is what one request compares: the month and its baseline
// months (first days, civil) and, for the current month, the day it runs to.
type unusualWindow struct {
	month      time.Time
	baseline   [unusualBaselineMonths]time.Time // oldest first
	throughDay *int
}

// newUnusualWindow resolves month (any day of it, civil) against today (the
// household's local time): the current month is compared through today's day.
func newUnusualWindow(month, today time.Time) (unusualWindow, error) {
	month = time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC)
	current := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	if month.After(current) {
		return unusualWindow{}, access.Invalid("month", access.ReasonOutOfRange)
	}
	w := unusualWindow{month: month}
	for i := range w.baseline {
		w.baseline[i] = month.AddDate(0, i-unusualBaselineMonths, 0)
	}
	if month.Equal(current) {
		day := today.Day()
		w.throughDay = &day
	}
	return w, nil
}

// bounds is the [from, to) range the query reads, in loc: from the first
// baseline month's start (the baseline months whole: coverage) to the end of
// the month's compared days.
func (w unusualWindow) bounds(loc *time.Location) (time.Time, time.Time) {
	from, _ := monthBounds(w.baseline[0], loc)
	if w.throughDay != nil {
		return from, time.Date(w.month.Year(), w.month.Month(), *w.throughDay+1, 0, 0, 0, 0, loc)
	}
	_, to := monthBounds(w.month, loc)
	return from, to
}

func (w unusualWindow) label() string { return w.month.Format(monthLayout) }

func (w unusualWindow) baselineLabels() [unusualBaselineMonths]string {
	var out [unusualBaselineMonths]string
	for i, b := range w.baseline {
		out[i] = b.Format(monthLayout)
	}
	return out
}

func (w unusualWindow) result(items []UnusualCategory) UnusualSpending {
	labels := w.baselineLabels()
	return UnusualSpending{Month: w.label(), BaselineMonths: labels[:], ThroughDay: w.throughDay, Items: items}
}

// unusualRow is one category's spending in one month and currency.
type unusualRow struct {
	Month      string // YYYY-MM in the household's time zone
	Currency   string
	CategoryID int64
	Secret     bool  // the "Sirli xarajat" system category
	Compared   int64 // in the compared days (1..throughDay; every day when nil)
	Whole      int64 // in the whole month (the coverage rule)
}

// unusualSQL sums the expense-category legs of [$3, $4) per local month (time
// zone $2), currency and category: in the compared days (day of month ≤ $5;
// every day when NULL) and in the whole month. Signs as in MonthlyAnalytics.
const unusualSQL = `
WITH legs AS (
	SELECT t.occurred_at AT TIME ZONE $2::text AS local, p.currency, p.category_id, p.amount_minor,
	       c.system_key IS NOT DISTINCT FROM $6::text AS secret
	FROM transactions t
	JOIN postings p ON p.transaction_id = t.id AND p.household_id = t.household_id AND p.leg = 'category'
	JOIN categories c ON c.id = p.category_id AND c.household_id = p.household_id AND c.kind = 'expense'
	WHERE t.household_id = $1 AND t.occurred_at >= $3 AND t.occurred_at < $4
)
SELECT to_char(local, 'YYYY-MM'), currency, category_id, secret,
       COALESCE(SUM(amount_minor) FILTER (WHERE $5::int IS NULL OR EXTRACT(DAY FROM local) <= $5::int), 0)::bigint,
       SUM(amount_minor)::bigint
FROM legs
GROUP BY 1, 2, 3, 4`

// unusualRows runs unusualSQL as the caller (RLS applies).
func unusualRows(ctx context.Context, tx *store.Tx, householdID int64, zone string, from, to time.Time, throughDay *int) ([]unusualRow, error) {
	rows, err := tx.Raw.Query(ctx, unusualSQL, householdID, zone, from, to, throughDay, ledger.SystemKeySecret)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []unusualRow
	for rows.Next() {
		var r unusualRow
		if err := rows.Scan(&r.Month, &r.Currency, &r.CategoryID, &r.Secret, &r.Compared, &r.Whole); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// unusualSpent is one category's compared-days spending: [0] the month,
// [1..] the baseline months, oldest first.
type unusualSpent [1 + unusualBaselineMonths]int64

// currencyBaseline is what the rule needs of a currency's baseline months.
type currencyBaseline struct {
	covered [unusualBaselineMonths]bool // the whole month has some expense
	total   u128                        // compared days, every expense category
}

// pickUnusual applies the rule (see the top of this file) to the rows of
// month and its baseline months (YYYY-MM, oldest first); rows of other
// months are ignored. Items are ordered by currency, then by excess, biggest
// first (category id on a tie), at most unusualMaxPerCurrency per currency.
func pickUnusual(month string, baseline [unusualBaselineMonths]string, rows []unusualRow) []UnusualCategory {
	slot := map[string]int{month: 0}
	for i, b := range baseline {
		slot[b] = i + 1
	}
	type key struct {
		currency string
		category int64
	}
	spent := map[key]*unusualSpent{}
	currencies := map[string]*currencyBaseline{}
	for _, r := range rows {
		i, ok := slot[r.Month]
		if !ok {
			continue
		}
		v := max(r.Compared, 0)
		if i > 0 {
			c := currencies[r.Currency]
			if c == nil {
				c = &currencyBaseline{}
				currencies[r.Currency] = c
			}
			c.covered[i-1] = c.covered[i-1] || r.Whole > 0
			c.total = c.total.plus(v)
		}
		if r.Secret {
			continue
		}
		k := key{r.Currency, r.CategoryID}
		if spent[k] == nil {
			spent[k] = &unusualSpent{}
		}
		spent[k][i] = v // one row per month, currency and category
	}

	items := []UnusualCategory{}
	for k, s := range spent {
		c := currencies[k.currency]
		if c == nil || slices.Contains(c.covered[:], false) {
			continue
		}
		if amount, usual, ok := judgeUnusual(*s, c.total); ok {
			items = append(items, UnusualCategory{
				CategoryID: k.category, Currency: k.currency, AmountMinor: amount, UsualMinor: usual, Percent: percentOf(amount-usual, usual),
			})
		}
	}
	slices.SortFunc(items, func(a, b UnusualCategory) int {
		if c := strings.Compare(a.Currency, b.Currency); c != 0 {
			return c
		}
		if c := cmp.Compare(b.AmountMinor-b.UsualMinor, a.AmountMinor-a.UsualMinor); c != 0 {
			return c
		}
		return cmp.Compare(a.CategoryID, b.CategoryID)
	})
	return capPerCurrency(items, unusualMaxPerCurrency)
}

// judgeUnusual applies the per-category rule to s (the category's
// non-negative compared-days spending) and total (the currency's baseline
// sum): ok with the month's amount and the usual amount when the category is
// clearly above usual. The coverage rule is the caller's.
func judgeUnusual(s unusualSpent, total u128) (amount, usual int64, ok bool) {
	var sum u128
	active := 0
	for _, v := range s[1:] {
		if v > 0 {
			active++
			sum = sum.plus(v)
		}
	}
	if active < unusualMinActive {
		return 0, 0, false
	}
	amount, usual = s[0], sum.divRound(unusualBaselineMonths)
	if usual <= 0 || amount <= usual {
		return 0, 0, false
	}
	excess := amount - usual
	switch {
	// amount ≥ usual × (100 + rise) / 100
	case widen(amount, 100).less(widen(usual, 100+unusualMinRisePercent)):
		return 0, 0, false
	// excess ≥ share % × total / months
	case widen(excess, 100*unusualBaselineMonths).less(total.times(unusualMinSharePercent)):
		return 0, 0, false
	}
	return amount, usual, true
}

// capPerCurrency keeps the first n items of each currency (items ordered by
// currency: an item n places after one of its own currency is beyond n).
func capPerCurrency(items []UnusualCategory, n int) []UnusualCategory {
	out := make([]UnusualCategory, 0, len(items))
	for i, it := range items {
		if i >= n && items[i-n].Currency == it.Currency {
			continue
		}
		out = append(out, it)
	}
	return out
}

// u128 is an unsigned 128-bit integer. Amounts are int64, but their sums over
// months and categories and the rule's products are not bounded by it; the
// rule compares them exactly instead of misfiring on an overflow.
type u128 struct{ hi, lo uint64 }

// widen is v × k (v ≥ 0).
func widen(v int64, k uint64) u128 {
	hi, lo := bits.Mul64(uint64(v), k)
	return u128{hi, lo}
}

// plus is a + v (v ≥ 0).
func (a u128) plus(v int64) u128 {
	lo, carry := bits.Add64(a.lo, uint64(v), 0)
	return u128{a.hi + carry, lo}
}

// times is a × k; the caller keeps the product within 128 bits (a sum of
// int64 amounts times a small constant).
func (a u128) times(k uint64) u128 {
	hi, lo := bits.Mul64(a.lo, k)
	return u128{a.hi*k + hi, lo}
}

func (a u128) less(b u128) bool { return a.hi < b.hi || (a.hi == b.hi && a.lo < b.lo) }

// divRound is a ÷ n rounded half up, for a sum of at most n values in
// [0, MaxInt64] (so the result fits int64): ⌊(2a + n) / 2n⌋.
func (a u128) divRound(n uint64) int64 {
	num := a.times(2).plus(int64(n))
	q, _ := bits.Div64(num.hi, num.lo, 2*n) // num < n·2⁶⁴, so num.hi < 2n
	return int64(q)
}
