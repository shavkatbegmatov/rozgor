package bot

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// Report sizes.
const (
	todayMaxLines  = 30
	monthTopCount  = 5
	reportNoteRune = 40
)

type reportFunc func(ctx context.Context, u BotUser, m Membership, locale string) (reply, error)

// report resolves the user and household (as for an entry), checks that the
// role may read the ledger and renders fn.
func (c *Money) report(ctx context.Context, in Incoming, locale string, fn reportFunc) (reply, bool, error) {
	u, rep, ok, err := c.user(ctx, in.From.ID, locale)
	if !ok {
		return rep, true, err
	}
	m, rep, ok, err := c.household(ctx, u, locale, in.MessageID)
	if !ok {
		return rep, true, err
	}
	if !(access.Membership{Role: m.Role}).Can(access.ReadLedger) {
		return roleRefusal(locale, m, msgForbiddenRead), true, nil
	}
	rep, err = fn(ctx, u, m, locale)
	if err != nil {
		rep, err = ledgerErrorReply(locale, err)
	}
	return rep, true, err
}

// currencyOrder sorts currencies with the household's base currency first.
func currencyOrder(base string) func(a, b string) int {
	return func(a, b string) int {
		switch {
		case a == b:
			return 0
		case a == base:
			return -1
		case b == base:
			return 1
		}
		return strings.Compare(a, b)
	}
}

// balance: the member's own and the shared active accounts with balances,
// and their totals per currency.
func (c *Money) balance(ctx context.Context, u BotUser, m Membership, locale string) (reply, error) {
	accs, err := c.Ledger.ListAccounts(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return reply{}, err
	}
	var own, shared []string
	totals := map[string]int64{}
	for _, a := range usableAccounts(accs, m.MemberID, "") {
		line := T(locale, msgAccountLine, esc(accountName(a)), esc(money(locale, a.BalanceMinor, a.Currency)))
		if a.OwnerMemberID != nil {
			own = append(own, line)
		} else {
			shared = append(shared, line)
		}
		totals[a.Currency] += a.BalanceMinor
	}
	lines := []string{T(locale, msgBalanceTitle, esc(m.HouseholdName))}
	if len(own) == 0 && len(shared) == 0 {
		lines = append(lines, "", T(locale, msgNoAccounts))
		return reply{Text: strings.Join(lines, "\n"), HTML: true, Markup: appButton(locale, c.AppURL)}, nil
	}
	if len(own) > 0 {
		lines = append(lines, "", T(locale, msgOwnAccounts))
		lines = append(lines, own...)
	}
	if len(shared) > 0 {
		lines = append(lines, "", T(locale, msgSharedAccounts))
		lines = append(lines, shared...)
	}
	lines = append(lines, "", T(locale, msgTotals))
	curs := make([]string, 0, len(totals))
	for cur := range totals {
		curs = append(curs, cur)
	}
	slices.SortFunc(curs, currencyOrder(m.BaseCurrency))
	for _, cur := range curs {
		lines = append(lines, T(locale, msgTotalLine, esc(money(locale, totals[cur], cur))))
	}
	return reply{Text: strings.Join(lines, "\n"), HTML: true}, nil
}

// amountsLine joins per-currency amounts: "175 000 soʻm · 20 USD".
func amountsLine(locale string, amounts map[string]int64, base string) string {
	curs := make([]string, 0, len(amounts))
	for cur, v := range amounts {
		if v != 0 {
			curs = append(curs, cur)
		}
	}
	slices.SortFunc(curs, currencyOrder(base))
	parts := make([]string, 0, len(curs))
	for _, cur := range curs {
		parts = append(parts, esc(money(locale, amounts[cur], cur)))
	}
	return strings.Join(parts, " · ")
}

func totalsLines(locale string, totals []ledger.CurrencyTotal, base string) []string {
	exp, inc := map[string]int64{}, map[string]int64{}
	for _, t := range totals {
		exp[t.Currency] += t.ExpenseMinor
		inc[t.Currency] += t.IncomeMinor
	}
	var out []string
	if s := amountsLine(locale, exp, base); s != "" {
		out = append(out, T(locale, msgExpenseTotal, s))
	}
	if s := amountsLine(locale, inc, base); s != "" {
		out = append(out, T(locale, msgIncomeTotal, s))
	}
	return out
}

// today: the household's expenses and income of today (in its time zone),
// in the order they happened, and the totals per currency.
func (c *Money) today(ctx context.Context, u BotUser, m Membership, locale string) (reply, error) {
	now := c.now().In(location(m.Timezone))
	from, to := dayBounds(now)
	page, err := c.Ledger.ListTransactions(ctx, u.ID, m.HouseholdID, ledger.Filter{From: &from, To: &to, Limit: ledger.MaxPageSize})
	if err != nil {
		return reply{}, err
	}
	sum, err := c.Ledger.Summary(ctx, u.ID, m.HouseholdID, from, to)
	if err != nil {
		return reply{}, err
	}
	cats, err := c.Ledger.ListCategories(ctx, u.ID, m.HouseholdID, true)
	if err != nil {
		return reply{}, err
	}
	var entries []ledger.Transaction
	for _, t := range page.Items {
		if t.Type == ledger.TypeExpense || t.Type == ledger.TypeIncome {
			entries = append(entries, t)
		}
	}
	slices.Reverse(entries) // oldest first
	lines := []string{T(locale, msgTodayTitle, dateLabel(locale, now, now), esc(m.HouseholdName))}
	if len(entries) == 0 {
		lines = append(lines, "", T(locale, msgTodayEmpty))
		return reply{Text: strings.Join(lines, "\n"), HTML: true}, nil
	}
	lines = append(lines, "")
	for i, t := range entries {
		if i == todayMaxLines {
			more := strconv.Itoa(len(entries) - todayMaxLines)
			if page.NextCursor != nil {
				more += "+"
			}
			lines = append(lines, T(locale, msgMoreEntries, more))
			break
		}
		key := msgEntryExpense
		if t.Type == ledger.TypeIncome {
			key = msgEntryIncome
		}
		catName := ""
		if t.CategoryID != nil {
			if cc := categoryByID(cats, *t.CategoryID); cc != nil {
				catName = cc.Name
			}
		}
		line := T(locale, key, esc(money(locale, t.AmountMinor, t.Currency)), esc(catName))
		if t.Note != "" {
			line += " · " + esc(clip(t.Note, reportNoteRune))
		}
		lines = append(lines, line)
	}
	lines = append(lines, "")
	lines = append(lines, totalsLines(locale, sum.Totals, m.BaseCurrency)...)
	return reply{Text: strings.Join(lines, "\n"), HTML: true}, nil
}

// percent is part/whole rounded to a whole percent. A ratio for display, not
// money: float64 is fine here and cannot overflow like part*100 could.
func percent(part, whole int64) int {
	if whole <= 0 {
		return 0
	}
	return int(math.Round(float64(part) / float64(whole) * 100))
}

// month: this month so far (household time zone): expense and income per
// currency and the top expense categories with their share.
func (c *Money) month(ctx context.Context, u BotUser, m Membership, locale string) (reply, error) {
	now := c.now().In(location(m.Timezone))
	from, to := monthBounds(now)
	sum, err := c.Ledger.Summary(ctx, u.ID, m.HouseholdID, from, to)
	if err != nil {
		return reply{}, err
	}
	period := dateLabel(locale, now, now)
	if now.Day() > 1 {
		period = T(locale, msgMonthPeriod, now.Day(), monthName(locale, now.Month()))
	}
	lines := []string{T(locale, msgMonthTitle, period, esc(m.HouseholdName))}
	totals := totalsLines(locale, sum.Totals, m.BaseCurrency)
	if len(totals) == 0 {
		lines = append(lines, "", T(locale, msgMonthEmpty))
		return reply{Text: strings.Join(lines, "\n"), HTML: true}, nil
	}
	lines = append(lines, "")
	lines = append(lines, totals...)

	cats, err := c.Ledger.ListCategories(ctx, u.ID, m.HouseholdID, true)
	if err != nil {
		return reply{}, err
	}
	expense := map[string]int64{}
	for _, t := range sum.Totals {
		expense[t.Currency] = t.ExpenseMinor
	}
	curs := make([]string, 0, len(expense))
	for cur, v := range expense {
		if v > 0 {
			curs = append(curs, cur)
		}
	}
	slices.SortFunc(curs, currencyOrder(m.BaseCurrency))
	for _, cur := range curs {
		var top []ledger.CategoryTotal
		for _, ct := range sum.ByCategory { // already sorted by amount, descending
			if ct.Kind == ledger.TypeExpense && ct.Currency == cur && len(top) < monthTopCount {
				top = append(top, ct)
			}
		}
		lines = append(lines, "", T(locale, msgTopExpenses, currencyLabel(locale, cur)))
		for i, ct := range top {
			name := ""
			if cc := categoryByID(cats, ct.CategoryID); cc != nil {
				name = cc.Name
			}
			lines = append(lines, T(locale, msgTopExpenseLine, i+1, esc(name),
				esc(money(locale, ct.AmountMinor, cur)), percent(ct.AmountMinor, expense[cur])))
		}
	}
	return reply{Text: strings.Join(lines, "\n"), HTML: true}, nil
}
