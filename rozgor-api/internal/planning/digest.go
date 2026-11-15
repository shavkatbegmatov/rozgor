package planning

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// DigestTopCategories is how many expense categories per currency a Digest lists.
const DigestTopCategories = 5

// Digest is what the bot renders for a weekly digest or a monthly report of
// [From, To): totals and the biggest expense categories per currency, each
// member's totals, the budgets of the month the period ends in and the
// active goals. Every amount comes from postings.
type Digest struct {
	HouseholdName string
	Timezone      string
	From, To      time.Time
	Month         string // YYYY-MM of Budgets
	Totals        []DigestTotal
	TopCategories []DigestCategory // per currency, biggest first
	Members       []DigestMember
	Budgets       []Budget
	Goals         []Goal
}

// DigestTotal is one currency's totals; Count is the number of transactions
// with an expense or income category.
type DigestTotal struct {
	Currency     string
	ExpenseMinor int64
	IncomeMinor  int64
	Count        int
}

// DigestCategory is one expense category's total.
type DigestCategory struct {
	CategoryID   int64
	Name         string // "Parent / Child" for a child category
	Currency     string
	ExpenseMinor int64
}

// DigestMember is one member's totals in one currency.
type DigestMember struct {
	MemberID     int64
	Name         string
	Currency     string
	ExpenseMinor int64
	IncomeMinor  int64
}

// Digest returns the data of a digest or report of [from, to) (any role
// that reads the ledger). For a group notification the bot calls it as
// ActingOwner.
func (s *Service) Digest(ctx context.Context, userID, householdID int64, from, to time.Time) (Digest, error) {
	if !from.Before(to) {
		return Digest{}, access.Invalid("to", "invalid")
	}
	var out Digest
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permRead)
		if err != nil {
			return err
		}
		out = Digest{HouseholdName: m.HouseholdName, Timezone: m.Timezone, From: from.UTC(), To: to.UTC()}
		cats, err := tx.ListCategories(ctx, db.ListCategoriesParams{HouseholdID: householdID, IncludeArchived: true})
		if err != nil {
			return err
		}
		names := make(map[int64]db.Category, len(cats))
		for _, c := range cats {
			names[c.ID] = c
		}
		catName := func(id int64) string {
			c := names[id]
			if c.ParentID != nil {
				return names[*c.ParentID].Name + " / " + c.Name
			}
			return c.Name
		}
		byCat, err := tx.SummaryByCategory(ctx, db.SummaryByCategoryParams{HouseholdID: householdID, FromAt: from, ToAt: to})
		if err != nil {
			return err
		}
		perCurrency := map[string]int{}
		for _, r := range byCat { // ordered by total, biggest first
			if r.Kind != "expense" || perCurrency[r.Currency] >= DigestTopCategories || r.TotalMinor <= 0 {
				continue
			}
			perCurrency[r.Currency]++
			out.TopCategories = append(out.TopCategories, DigestCategory{CategoryID: r.CategoryID, Name: catName(r.CategoryID), Currency: r.Currency, ExpenseMinor: r.TotalMinor})
		}
		slices.SortStableFunc(out.TopCategories, func(a, b DigestCategory) int { return strings.Compare(a.Currency, b.Currency) })

		totals, err := tx.BreakdownAnalytics(ctx, db.BreakdownAnalyticsParams{
			By: ByAccountType, Tz: zoneName(m.Timezone), HouseholdID: householdID, FromAt: from, ToAt: to, Lim: maxBreakdown,
		})
		if err != nil {
			return err
		}
		idx := map[string]int{}
		for _, r := range totals {
			i, ok := idx[r.Currency]
			if !ok {
				i = len(out.Totals)
				idx[r.Currency] = i
				out.Totals = append(out.Totals, DigestTotal{Currency: r.Currency})
			}
			out.Totals[i].ExpenseMinor += r.ExpenseMinor
			out.Totals[i].IncomeMinor += r.IncomeMinor
		}
		counts, err := countByCurrency(ctx, tx, householdID, from, to)
		if err != nil {
			return err
		}
		for i := range out.Totals {
			out.Totals[i].Count = counts[out.Totals[i].Currency]
		}
		slices.SortFunc(out.Totals, func(a, b DigestTotal) int { return strings.Compare(a.Currency, b.Currency) })

		members, err := tx.ListHouseholdMembers(ctx, householdID)
		if err != nil {
			return err
		}
		mnames := map[int64]string{}
		for _, mm := range members {
			mnames[mm.ID] = mm.DisplayName
		}
		byMember, err := tx.SummaryByMember(ctx, db.SummaryByMemberParams{HouseholdID: householdID, FromAt: from, ToAt: to})
		if err != nil {
			return err
		}
		for _, r := range byMember {
			out.Members = append(out.Members, DigestMember{MemberID: r.MemberID, Name: mnames[r.MemberID], Currency: r.Currency, ExpenseMinor: r.ExpenseMinor, IncomeMinor: r.IncomeMinor})
		}

		last := to.Add(-time.Nanosecond).In(location(m.Timezone))
		month := time.Date(last.Year(), last.Month(), 1, 0, 0, 0, 0, time.UTC)
		if out.Month, out.Budgets, err = s.listBudgets(ctx, tx, m, &month, nil, false); err != nil {
			return err
		}
		out.Goals, err = s.listGoals(ctx, tx, m, false, nil)
		return err
	})
	return out, err
}

// countByCurrency counts the transactions with a category leg per currency.
func countByCurrency(ctx context.Context, tx *store.Tx, householdID int64, from, to time.Time) (map[string]int, error) {
	rows, err := tx.Raw.Query(ctx, `
SELECT p.currency, COUNT(DISTINCT t.id)::int
FROM transactions t
JOIN postings p ON p.transaction_id = t.id AND p.household_id = t.household_id AND p.leg = 'category'
WHERE t.household_id = $1 AND t.occurred_at >= $2 AND t.occurred_at < $3
GROUP BY p.currency`, householdID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var (
			c string
			n int
		)
		if err := rows.Scan(&c, &n); err != nil {
			return nil, err
		}
		out[c] = n
	}
	return out, rows.Err()
}
