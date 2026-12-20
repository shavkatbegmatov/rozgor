package bot

import (
	"cmp"
	"context"
	"errors"
	"io"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/rates"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// Planning is the part of planning.Service the bot uses (4-bosqich). Every
// call runs as the given user (store.WithUser inside the service): RLS and
// the roles apply, another household's id is access.ErrNotFound.
type Planning interface {
	ListBudgets(ctx context.Context, userID, householdID int64, month *time.Time) (string, []planning.Budget, error)
	BudgetStatus(ctx context.Context, userID, householdID, budgetID int64) (planning.Budget, error)
	ListGoals(ctx context.Context, userID, householdID int64, includeArchived bool) ([]planning.Goal, error)
	Digest(ctx context.Context, userID, householdID int64, from, to time.Time) (planning.Digest, error)
	// Unusual is analytics/unusual: the month's categories spent clearly
	// more than usual (the monthly report's «Odatdagidan koʻp»).
	Unusual(ctx context.Context, userID, householdID int64, month time.Time) (planning.UnusualSpending, error)
	// Year is analytics/year: «Yil yakuni» (/yil and the 1 January report).
	Year(ctx context.Context, userID, householdID int64, year int) (planning.YearSummary, error)
	// NetWorth is analytics/net-worth: the household's position at the end
	// of each of the last months months (the monthly report's «Oila boyligi»).
	NetWorth(ctx context.Context, userID, householdID int64, months int) (planning.NetWorth, error)
	ExportHouseholdJSON(ctx context.Context, userID, householdID int64, w io.Writer) error
	ExportTransactionsCSV(ctx context.Context, userID, householdID int64, from, to time.Time, w io.Writer) error
	ExportTransactionsXLSX(ctx context.Context, userID, householdID int64, from, to time.Time, w io.Writer) error
	// RequestBackup queues the household's JSON copy for the caller (/nusxa);
	// queued is false when one is pending already.
	RequestBackup(ctx context.Context, userID, householdID int64) (queued bool, err error)
	LinkChat(ctx context.Context, userID, householdID, chatID int64, title string) (planning.HouseholdChat, error)
	UnlinkChat(ctx context.Context, userID, householdID int64) error
	ChatHousehold(ctx context.Context, userID, chatID int64) (int64, bool, error)
}

var _ Planning = (*planning.Service)(nil)

// Chats are the system-path operations on linked groups: no member acts
// when Telegram reports that the bot left a group or that a group moved,
// and a group notification has no user of its own.
type Chats interface {
	ForgetChat(ctx context.Context, chatID int64) (bool, error)
	MoveChat(ctx context.Context, oldChatID, newChatID int64) (bool, error)
	// ActingOwner is the user whose rights render a group notification.
	ActingOwner(ctx context.Context, householdID int64) (int64, bool, error)
	// UserLocale is that user's language: the group notification's.
	UserLocale(ctx context.Context, userID int64) (string, error)
	// LinkedHousehold is the household the group is linked to now (ok false:
	// none). Checked before a household's data goes to a migrated chat.
	LinkedHousehold(ctx context.Context, chatID int64) (int64, bool, error)
}

// Rates reads stored exchange rates (rates.Service).
type Rates interface {
	Lookup(ctx context.Context, userID int64, on *time.Time) (rates.Snapshot, bool, error)
}

var _ Rates = (*rates.Service)(nil)

// DBChats implements Chats on PostgreSQL (planning's system-path functions).
type DBChats struct {
	Store *store.Store
}

var _ Chats = (*DBChats)(nil)

func (d *DBChats) ForgetChat(ctx context.Context, chatID int64) (bool, error) {
	return planning.ForgetChat(ctx, d.Store, chatID)
}

func (d *DBChats) MoveChat(ctx context.Context, oldChatID, newChatID int64) (bool, error) {
	return planning.MoveChat(ctx, d.Store, oldChatID, newChatID)
}

func (d *DBChats) ActingOwner(ctx context.Context, householdID int64) (int64, bool, error) {
	return planning.ActingOwner(ctx, d.Store, householdID)
}

func (d *DBChats) UserLocale(ctx context.Context, userID int64) (string, error) {
	locale := i18n.Default
	err := d.Store.WithSystem(ctx, func(tx *store.Tx) error {
		err := tx.Raw.QueryRow(ctx, "SELECT locale FROM users WHERE id = $1", userID).Scan(&locale)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return err
	})
	return i18n.Normalize(locale), err
}

func (d *DBChats) LinkedHousehold(ctx context.Context, chatID int64) (int64, bool, error) {
	return planning.LinkedHousehold(ctx, d.Store, chatID)
}

// document is a file to send (sendDocument): Write renders it into the
// upload as it is sent, so it is never held in memory as a whole.
type document struct {
	Name    string
	Caption string // HTML
	Write   func(ctx context.Context, w io.Writer) error
}

// maxCaptionUnits is Telegram's caption limit (UTF-16 code units).
const maxCaptionUnits = 1024

// ── Shared rendering ────────────────────────────────────────────────────────

// Sizes of the planning reports.
const (
	budgetsMaxLines = 40
	goalsMaxLines   = 30
	membersMaxLines = 20
	// unusualPerCurrency: the monthly report's «Odatdagidan koʻp» lines per
	// currency (the app lists all of them).
	unusualPerCurrency = 3
)

// categoryNames maps category ids (archived included) to "Parent / Child" names.
func (c *Money) categoryNames(ctx context.Context, userID, hh int64) (map[int64]string, []ledger.Category, error) {
	cats, err := c.Ledger.ListCategories(ctx, userID, hh, true)
	if err != nil {
		return nil, nil, err
	}
	byID := make(map[int64]ledger.Category, len(cats))
	for _, cc := range cats {
		byID[cc.ID] = cc
	}
	out := make(map[int64]string, len(cats))
	for _, cc := range cats {
		name := cc.Name
		if cc.ParentID != nil {
			if p, ok := byID[*cc.ParentID]; ok {
				name = p.Name + " / " + cc.Name
			}
		}
		out[cc.ID] = name
	}
	return out, cats, nil
}

// budgetName is the budget's category name, or "Umumiy limit". Escaped.
func budgetName(locale string, b planning.Budget, names map[int64]string) string {
	if b.CategoryID == nil {
		return T(locale, msgBudgetGeneral)
	}
	if n, ok := names[*b.CategoryID]; ok && n != "" {
		return esc(n)
	}
	return T(locale, msgBudgetUnknownCat)
}

// budgetIcon: 🛑 at or over the limit, ⚠️ from the alert percentage, ✅ below.
func budgetIcon(b planning.Budget) string {
	switch {
	case b.SpentMinor >= b.AmountMinor:
		return "🛑"
	case b.Percent >= b.AlertPercent:
		return "⚠️"
	}
	return "✅"
}

// pair is "1 700 000 / 2 000 000 soʻm". Escaped.
func pair(locale string, part, whole int64, currency string) string {
	return esc(quickentry.FormatAmount(part) + " / " + money(locale, whole, currency))
}

// sortBudgets orders budgets: the general limit first, then by currency
// (the base one first) and category name.
func sortBudgets(list []planning.Budget, names map[int64]string, base string) {
	order := currencyOrder(base)
	slices.SortStableFunc(list, func(a, b planning.Budget) int {
		if (a.CategoryID == nil) != (b.CategoryID == nil) {
			if a.CategoryID == nil {
				return -1
			}
			return 1
		}
		if c := order(a.Currency, b.Currency); c != 0 {
			return c
		}
		var na, nb string
		if a.CategoryID != nil {
			na = names[*a.CategoryID]
		}
		if b.CategoryID != nil {
			nb = names[*b.CategoryID]
		}
		return strings.Compare(na, nb)
	})
}

// monthLabel is "noyabr 2026".
func monthLabel(locale string, t time.Time) string {
	return monthName(locale, t.Month()) + " " + itoa(t.Year())
}

func itoa(n int) string { return strconv.Itoa(n) }

// fullDate is "15-noyabr 2026".
func fullDate(locale string, t time.Time) string {
	return dayMonth(locale, t.Day(), t.Month()) + " " + itoa(t.Year())
}

// daysInMonth is the number of days of t's month.
func daysInMonth(t time.Time) int {
	return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// approxUZS converts minor units of a currency to tiyin at a rate (soʻm per
// unit, four decimals), rounded half up to whole soʻm. Exact integer
// arithmetic: this is display only, but money is never a float.
func approxUZS(minor int64, rate rates.Decimal) int64 {
	// tiyin = minor × rate / 10⁴; whole soʻm = round(tiyin / 100).
	v := new(big.Int).Mul(big.NewInt(minor), big.NewInt(int64(rate)))
	den := big.NewInt(1_000_000)
	half := new(big.Int).Quo(den, big.NewInt(2))
	if v.Sign() < 0 {
		v.Sub(v, half)
	} else {
		v.Add(v, half)
	}
	v.Quo(v, den)
	v.Mul(v, big.NewInt(100))
	if !v.IsInt64() {
		return 0
	}
	return v.Int64()
}

// approxTotal sums amounts (currency → minor) in soʻm at snap's rates; ok
// is false when a rate is missing.
func approxTotal(amounts map[string]int64, snap rates.Snapshot) (int64, bool) {
	var sum int64
	for cur, v := range amounts {
		switch {
		case v == 0:
		case cur == quickentry.CurrencyUZS:
			sum += v
		default:
			r, ok := snap.Rates[cur]
			if !ok {
				return 0, false
			}
			sum += approxUZS(v, r)
		}
	}
	return sum, true
}

// hasForeign reports a non-zero amount in a currency other than soʻm.
func hasForeign(amounts map[string]int64) bool {
	for cur, v := range amounts {
		if v != 0 && cur != quickentry.CurrencyUZS {
			return true
		}
	}
	return false
}

// sortedCurrencies are the keys with a non-zero value, the base currency first.
func sortedCurrencies(amounts map[string]int64, base string) []string {
	out := make([]string, 0, len(amounts))
	for cur, v := range amounts {
		if v != 0 {
			out = append(out, cur)
		}
	}
	slices.SortFunc(out, currencyOrder(base))
	return out
}

// digestTotals splits a digest's totals into expense and income per currency.
func digestTotals(d planning.Digest) (exp, inc map[string]int64) {
	exp, inc = map[string]int64{}, map[string]int64{}
	for _, t := range d.Totals {
		exp[t.Currency] += t.ExpenseMinor
		inc[t.Currency] += t.IncomeMinor
	}
	return exp, inc
}

// totalLines are "Xarajat: …" and "Daromad: …" for per-currency amounts.
func totalLines(locale string, exp, inc map[string]int64, base string) []string {
	var out []string
	if s := amountsLine(locale, exp, base); s != "" {
		out = append(out, T(locale, msgExpenseTotal, s))
	}
	if s := amountsLine(locale, inc, base); s != "" {
		out = append(out, T(locale, msgIncomeTotal, s))
	}
	return out
}

// topLines lists the digest's biggest expense categories per currency with
// their share of that currency's expense.
func topLines(locale string, d planning.Digest, exp map[string]int64, base string) []string {
	var out []string
	for _, cur := range sortedCurrencies(exp, base) {
		var top []planning.DigestCategory
		for _, tc := range d.TopCategories {
			if tc.Currency == cur {
				top = append(top, tc)
			}
		}
		if len(top) == 0 {
			continue
		}
		slices.SortStableFunc(top, func(a, b planning.DigestCategory) int { return cmp.Compare(b.ExpenseMinor, a.ExpenseMinor) })
		out = append(out, "", T(locale, msgTopExpenses, currencyLabel(locale, cur)))
		for i, tc := range top {
			name := tc.Name
			if name == "" {
				name = T(locale, msgBudgetUnknownCat)
			}
			out = append(out, T(locale, msgTopExpenseLine, i+1, esc(name), esc(money(locale, tc.ExpenseMinor, cur)), percent(tc.ExpenseMinor, exp[cur])))
		}
	}
	return out
}

// unusualLines are the report's «Odatdagidan koʻp» entries: per currency
// (the base one first; within one, the service's order — the biggest excess
// first), at most unusualPerCurrency each, numbered through. names maps
// category ids to "Parent / Child" names (categoryNames).
func unusualLines(locale string, items []planning.UnusualCategory, names map[int64]string, base string) []string {
	list := slices.Clone(items)
	order := currencyOrder(base)
	slices.SortStableFunc(list, func(a, b planning.UnusualCategory) int { return order(a.Currency, b.Currency) })
	out := make([]string, 0, len(list))
	shown := map[string]int{}
	for _, it := range list {
		if shown[it.Currency] >= unusualPerCurrency {
			continue
		}
		shown[it.Currency]++
		name := names[it.CategoryID]
		if name == "" {
			name = T(locale, msgBudgetUnknownCat)
		}
		out = append(out, T(locale, msgUnusualLine, len(out)+1, esc(name),
			esc(money(locale, it.AmountMinor, it.Currency)), esc(money(locale, roundWhole(it.UsualMinor), it.Currency)), it.Percent))
	}
	return out
}

// roundWhole rounds non-negative minor units half up to whole units. The
// usual amount is a three-month average: its tiyin ("2 745 333,33") are noise
// next to an exact amount, and the percentage is the service's exact one.
func roundWhole(minor int64) int64 {
	if minor > math.MaxInt64-50 {
		return minor
	}
	return (minor + 50) / 100 * 100
}

// budgetProgressLines: one line per budget with its icon, spent / amount and
// percentage (the current month's view).
func budgetProgressLines(locale string, list []planning.Budget, names map[int64]string) []string {
	out := make([]string, 0, len(list))
	for _, b := range list {
		out = append(out, T(locale, msgBudgetLine, budgetIcon(b), budgetName(locale, b, names), pair(locale, b.SpentMinor, b.AmountMinor, b.Currency), b.Percent))
	}
	return out
}

// capped appends at most k of entries and a "… va yana n ta" line.
func cappedLines(lines, entries []string, k int, more func(n int) string) []string {
	if len(entries) <= k {
		return append(lines, entries...)
	}
	return append(append(lines, entries[:k]...), more(len(entries)-k))
}
