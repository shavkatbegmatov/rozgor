package planning

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// ── Yil yakuni (analytics/year) ─────────────────────────────────────────────
//
// One calendar year of the household (its time zone), from postings only (the
// category legs, signs as in analytics/monthly); nothing is written and
// currencies are never added.
//
// Period: [1 January 00:00, the day after throughDate 00:00). A past year runs
// to 31 December; the current year to today (household time), so tomorrow's
// and later transactions are not in it. A future year, or one before
// yearMin, is 422 year: out_of_range.
//
// Previous period: the previous year's same days — 1 January to throughDate's
// day in that year (29 February → 28 February). An unfinished year is
// compared with as many days of the year before, not with a whole year.
//
// prevRecorded: whether that previous period was recorded at all — it has an
// expense, and so has each of its whole calendar months (in any currency;
// the month it stops in is not asked for). A household that started half-way
// through the year before, or is still entering its history, is not compared:
// the prev… sums are returned as they are, but a whole year against two
// months of the year before would read as a huge rise.
//
// Per currency (only a currency with a category posting in the period;
// ordered by code):
//
//   - expense, income and saved = income − expense (may be negative);
//     savedPercent = saved × 100 / income truncated toward zero, nil when
//     income ≤ 0. The previous period's expense and income (0 when none);
//   - months: always the year's 12, January first, zero where nothing was
//     recorded (and after throughDate);
//   - categories: top-level expense categories (a child category's spending
//     goes to its parent, archived ones too), positive sums only, biggest
//     first (tie: smaller id), at most yearMaxCategories. percent = amount ×
//     100 / the currency's expense truncated (0 when expense ≤ 0); prev is
//     the previous period's sum (0 when negative or none); count = the
//     period's transactions with a category leg in it or its children;
//   - biggest: the period's biggest expenses — a transaction's amount is the
//     sum of its expense category legs in the currency, its category the
//     biggest of those (tie: smaller id) — at most yearMaxBiggest, ties to
//     the earlier one (occurred_at, then id);
//   - members: each member's (the transaction's member) expense and income,
//     both zero left out, by expense (biggest first), then member id.
//
// The "Sirli xarajat" system category is never a category item and a sealed
// secret expense (its leg is in that category) is never a biggest one; its
// amount is expense like any other (totals, months, members). After it is
// revealed it is an ordinary expense. secret_expenses is never read here.
//
// entryDays: the period's days (household time) with a transaction that has
// a category leg; transactionCount: such transactions (every currency).
//
// Four queries per call (YearMonths, YearCategories, YearBiggest,
// YearMembers); the rest is pure (yearWindow, buildYear).

// The rule's limits (contract: getYearSummary).
const (
	yearMin           = 2000 // the oldest year asked about
	yearMaxCategories = 10   // categories per currency
	yearMaxBiggest    = 5    // biggest expenses per currency
)

// YearSummary is analytics/year.
type YearSummary struct {
	Year             int            `json:"year"`
	ThroughDate      string         `json:"throughDate"` // YYYY-MM-DD, included
	Complete         bool           `json:"complete"`    // throughDate is 31 December
	PrevThroughDate  string         `json:"prevThroughDate"`
	PrevRecorded     bool           `json:"prevRecorded"` // false: clients compare nothing with the previous period
	Days             int            `json:"days"`         // 1 January … throughDate, both included
	EntryDays        int            `json:"entryDays"`
	TransactionCount int            `json:"transactionCount"`
	Currencies       []YearCurrency `json:"currencies"`
}

// YearCurrency is one currency of the year.
type YearCurrency struct {
	Currency         string         `json:"currency"`
	ExpenseMinor     int64          `json:"expenseMinor"`
	IncomeMinor      int64          `json:"incomeMinor"`
	SavedMinor       int64          `json:"savedMinor"`
	SavedPercent     *int           `json:"savedPercent"`
	PrevExpenseMinor int64          `json:"prevExpenseMinor"`
	PrevIncomeMinor  int64          `json:"prevIncomeMinor"`
	Months           []YearMonth    `json:"months"` // always 12
	Categories       []YearCategory `json:"categories"`
	Biggest          []YearExpense  `json:"biggest"`
	Members          []YearMember   `json:"members"`
}

// YearMonth is one month's totals.
type YearMonth struct {
	Month        string `json:"month"` // YYYY-MM
	ExpenseMinor int64  `json:"expenseMinor"`
	IncomeMinor  int64  `json:"incomeMinor"`
}

// YearCategory is one top-level expense category's spending.
type YearCategory struct {
	CategoryID      int64 `json:"categoryId"`
	AmountMinor     int64 `json:"amountMinor"`
	Percent         int   `json:"percent"`
	PrevAmountMinor int64 `json:"prevAmountMinor"`
	Count           int   `json:"count"`
}

// YearExpense is one of the biggest expenses.
type YearExpense struct {
	TransactionID int64     `json:"transactionId"`
	OccurredAt    time.Time `json:"occurredAt"`
	AmountMinor   int64     `json:"amountMinor"`
	CategoryID    int64     `json:"categoryId"`
	MemberID      int64     `json:"memberId"`
	Note          *string   `json:"note"` // nil when empty
}

// YearMember is one member's totals.
type YearMember struct {
	MemberID     int64 `json:"memberId"`
	ExpenseMinor int64 `json:"expenseMinor"`
	IncomeMinor  int64 `json:"incomeMinor"`
}

// Year returns the summary of year (any role that reads the ledger; a child
// is 403). For the bot's year report the scheduler's notice calls it as the
// recipient (or the acting owner, for a group).
func (s *Service) Year(ctx context.Context, userID, householdID int64, year int) (YearSummary, error) {
	var out YearSummary
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permRead)
		if err != nil {
			return err
		}
		loc := location(m.Timezone)
		w, err := newYearWindow(year, s.now().In(loc))
		if err != nil {
			return err
		}
		from, to, prevFrom, prevTo := w.bounds(loc)
		zone := zoneName(m.Timezone)
		var in yearRows
		if in.months, err = tx.YearMonths(ctx, db.YearMonthsParams{
			Tz: zone, HouseholdID: householdID, FromAt: from, ToAt: to, PrevFrom: prevFrom, PrevTo: prevTo,
		}); err != nil {
			return err
		}
		if in.categories, err = tx.YearCategories(ctx, db.YearCategoriesParams{
			HouseholdID: householdID, FromAt: from, ToAt: to, PrevFrom: prevFrom, PrevTo: prevTo, SecretKey: ledger.SystemKeySecret,
		}); err != nil {
			return err
		}
		if in.biggest, err = tx.YearBiggest(ctx, db.YearBiggestParams{
			HouseholdID: householdID, FromAt: from, ToAt: to, SecretKey: ledger.SystemKeySecret, Lim: yearMaxBiggest,
		}); err != nil {
			return err
		}
		if in.members, err = tx.YearMembers(ctx, db.YearMembersParams{
			Tz: zone, HouseholdID: householdID, FromAt: from, ToAt: to,
		}); err != nil {
			return err
		}
		out = buildYear(w, in)
		return nil
	})
	return out, err
}

// yearWindow is what one request covers: the year, its last day and the
// previous year's last compared day (civil dates, midnight UTC).
type yearWindow struct {
	year        int
	through     time.Time
	prevThrough time.Time
}

// newYearWindow resolves year against today (the household's local time):
// a past year runs to 31 December, the current one to today.
func newYearWindow(year int, today time.Time) (yearWindow, error) {
	if year < yearMin || year > today.Year() {
		return yearWindow{}, access.Invalid("year", access.ReasonOutOfRange)
	}
	through := time.Date(year, time.December, 31, 0, 0, 0, 0, time.UTC)
	if year == today.Year() {
		through = civil(today)
	}
	return yearWindow{year: year, through: through, prevThrough: sameDayYearBefore(through)}, nil
}

// sameDayYearBefore is d's month and day a year earlier; 29 February is 28
// February (the year before is never a leap year).
func sameDayYearBefore(d time.Time) time.Time {
	day := d.Day()
	if d.Month() == time.February && day == 29 {
		day = 28
	}
	return time.Date(d.Year()-1, d.Month(), day, 0, 0, 0, 0, time.UTC)
}

// bounds is the period [from, to) and the previous period [prevFrom,
// prevTo), in loc.
func (w yearWindow) bounds(loc *time.Location) (from, to, prevFrom, prevTo time.Time) {
	from = time.Date(w.year, time.January, 1, 0, 0, 0, 0, loc)
	to = time.Date(w.year, w.through.Month(), w.through.Day()+1, 0, 0, 0, 0, loc)
	prevFrom = time.Date(w.year-1, time.January, 1, 0, 0, 0, 0, loc)
	prevTo = time.Date(w.year-1, w.prevThrough.Month(), w.prevThrough.Day()+1, 0, 0, 0, 0, loc)
	return
}

// complete: the period runs to 31 December.
func (w yearWindow) complete() bool {
	return w.through.Month() == time.December && w.through.Day() == 31
}

// prevRecorded: the previous period has an expense, and so has each of its
// whole calendar months, in any currency (see the top of the file).
func (w yearWindow) prevRecorded(rows []db.YearMonthsRow) bool {
	spent := map[string]bool{}
	for _, r := range rows {
		if !r.Current && r.ExpenseMinor > 0 {
			spent[r.Month] = true
		}
	}
	if len(spent) == 0 {
		return false
	}
	whole := w.prevThrough.AddDate(0, 0, 1) // the first day not compared
	for m := time.Date(w.year-1, time.January, 1, 0, 0, 0, 0, time.UTC); !m.AddDate(0, 1, 0).After(whole); m = m.AddDate(0, 1, 0) {
		if !spent[m.Format(monthLayout)] {
			return false
		}
	}
	return true
}

// yearRows is what the four queries returned.
type yearRows struct {
	months     []db.YearMonthsRow
	categories []db.YearCategoriesRow
	biggest    []db.YearBiggestRow
	members    []db.YearMembersRow
}

// buildYear assembles the summary from the queries' rows (pure).
func buildYear(w yearWindow, in yearRows) YearSummary {
	out := YearSummary{
		Year: w.year, ThroughDate: w.through.Format(time.DateOnly), Complete: w.complete(),
		PrevThroughDate: w.prevThrough.Format(time.DateOnly), PrevRecorded: w.prevRecorded(in.months), Days: w.through.YearDay(),
		Currencies: []YearCurrency{},
	}
	byCurrency := map[string]*YearCurrency{}
	cur := func(code string) *YearCurrency {
		if c, ok := byCurrency[code]; ok {
			return c
		}
		c := &YearCurrency{Currency: code, Months: make([]YearMonth, 12), Categories: []YearCategory{}, Biggest: []YearExpense{}, Members: []YearMember{}}
		for i := range c.Months {
			c.Months[i].Month = time.Date(w.year, time.Month(i+1), 1, 0, 0, 0, 0, time.UTC).Format(monthLayout)
		}
		byCurrency[code] = c
		return c
	}
	// The period's months decide which currencies there are.
	for _, r := range in.months {
		if !r.Current {
			continue
		}
		c := cur(r.Currency)
		for i := range c.Months {
			if c.Months[i].Month == r.Month {
				c.Months[i].ExpenseMinor += r.ExpenseMinor
				c.Months[i].IncomeMinor += r.IncomeMinor
			}
		}
		c.ExpenseMinor += r.ExpenseMinor
		c.IncomeMinor += r.IncomeMinor
	}
	for _, r := range in.months {
		if c, ok := byCurrency[r.Currency]; ok && !r.Current {
			c.PrevExpenseMinor += r.ExpenseMinor
			c.PrevIncomeMinor += r.IncomeMinor
		}
	}
	for _, c := range byCurrency {
		c.SavedMinor = c.IncomeMinor - c.ExpenseMinor
		if c.IncomeMinor > 0 {
			p := truncPercent(c.SavedMinor, c.IncomeMinor)
			c.SavedPercent = &p
		}
	}
	for _, r := range in.categories {
		c, ok := byCurrency[r.Currency]
		if !ok || r.AmountMinor <= 0 {
			continue
		}
		c.Categories = append(c.Categories, YearCategory{
			CategoryID: r.CategoryID, AmountMinor: r.AmountMinor, Percent: percentOf(r.AmountMinor, c.ExpenseMinor),
			PrevAmountMinor: max(r.PrevMinor, 0), Count: int(r.TxCount),
		})
	}
	for _, r := range in.biggest {
		c, ok := byCurrency[r.Currency]
		if !ok || len(c.Biggest) >= yearMaxBiggest {
			continue
		}
		e := YearExpense{TransactionID: r.TransactionID, OccurredAt: r.OccurredAt.UTC(), AmountMinor: r.AmountMinor, CategoryID: r.CategoryID, MemberID: r.MemberID}
		if r.Note != "" {
			note := r.Note
			e.Note = &note
		}
		c.Biggest = append(c.Biggest, e)
	}
	for _, r := range in.members {
		out.TransactionCount, out.EntryDays = int(r.TxCount), int(r.EntryDays)
		c, ok := byCurrency[r.Currency]
		if !ok || (r.ExpenseMinor == 0 && r.IncomeMinor == 0) {
			continue
		}
		c.Members = append(c.Members, YearMember{MemberID: r.MemberID, ExpenseMinor: r.ExpenseMinor, IncomeMinor: r.IncomeMinor})
	}
	for _, c := range byCurrency {
		slices.SortFunc(c.Categories, func(a, b YearCategory) int {
			return cmp.Or(cmp.Compare(b.AmountMinor, a.AmountMinor), cmp.Compare(a.CategoryID, b.CategoryID))
		})
		if len(c.Categories) > yearMaxCategories {
			c.Categories = c.Categories[:yearMaxCategories]
		}
		slices.SortStableFunc(c.Biggest, func(a, b YearExpense) int {
			return cmp.Or(cmp.Compare(b.AmountMinor, a.AmountMinor), a.OccurredAt.Compare(b.OccurredAt), cmp.Compare(a.TransactionID, b.TransactionID))
		})
		slices.SortFunc(c.Members, func(a, b YearMember) int {
			return cmp.Or(cmp.Compare(b.ExpenseMinor, a.ExpenseMinor), cmp.Compare(a.MemberID, b.MemberID))
		})
		out.Currencies = append(out.Currencies, *c)
	}
	slices.SortFunc(out.Currencies, func(a, b YearCurrency) int { return strings.Compare(a.Currency, b.Currency) })
	return out
}

// truncPercent is part × 100 / whole truncated toward zero for whole > 0 (0
// otherwise), within ±percentCap; exact for any int64.
func truncPercent(part, whole int64) int {
	switch {
	case whole <= 0:
		return 0
	case part >= 0:
		return percentOf(part, whole)
	case part == math.MinInt64:
		return -percentCap
	}
	return -percentOf(-part, whole)
}
