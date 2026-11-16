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
// role may read the ledger and renders fn. A child gets one friendly line.
func (c *Money) report(ctx context.Context, in Incoming, locale string, fn reportFunc) (reply, bool, error) {
	return c.reportAs(ctx, in, locale, fn, nil, access.ReadLedger)
}

// reportAs is report with a child's own rendering (forChild; nil: the
// friendly refusal) and the permission the other roles need.
func (c *Money) reportAs(ctx context.Context, in Incoming, locale string, fn, forChild reportFunc, need access.Permission) (reply, bool, error) {
	u, rep, ok, err := c.user(ctx, in.From.ID, locale)
	if !ok {
		return rep, true, err
	}
	m, rep, ok, err := c.household(ctx, u, locale, in.MessageID)
	if !ok {
		return rep, true, err
	}
	if m.Role == access.RoleChild {
		if forChild == nil {
			return childRefusal(locale), true, nil
		}
		fn = forChild
	} else if !(access.Membership{Role: m.Role}).Can(need) {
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
	var own, shared []string // every account; fitLines decides how many show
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
	title := T(locale, msgBalanceTitle, esc(m.HouseholdName))
	if len(own) == 0 && len(shared) == 0 {
		return reply{Text: title + "\n\n" + T(locale, msgNoAccounts), HTML: true, Markup: appButton(locale, c.AppURL)}, nil
	}
	curs := make([]string, 0, len(totals))
	for cur := range totals {
		curs = append(curs, cur)
	}
	slices.SortFunc(curs, currencyOrder(m.BaseCurrency))
	text := fitLines(max(len(own), len(shared)), func(k int) []string {
		lines := []string{title}
		if len(own) > 0 {
			lines = append(lines, "", T(locale, msgOwnAccounts))
			lines = appendCapped(lines, locale, own, k)
		}
		if len(shared) > 0 {
			lines = append(lines, "", T(locale, msgSharedAccounts))
			lines = appendCapped(lines, locale, shared, k)
		}
		lines = append(lines, "", T(locale, msgTotals))
		for _, cur := range curs {
			lines = append(lines, T(locale, msgTotalLine, esc(money(locale, totals[cur], cur))))
		}
		return lines
	})
	return reply{Text: text, HTML: true}, nil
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
// in the order they happened, and the totals per currency. A debt_charge
// (purchase on credit, write-off) is an expense or income under its category
// and is listed with them, marked with its counterparty; debt_out, debt_in
// and debt_opening move no expense or income and are listed apart. The
// totals come from the summary, which counts exactly the listed entries.
// Transfers, openings and adjustments are not listed.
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
	var entries, moves []ledger.Transaction
	for _, t := range page.Items {
		switch t.Type {
		case ledger.TypeExpense, ledger.TypeIncome, ledger.TypeDebtCharge:
			entries = append(entries, t)
		case ledger.TypeDebtOut, ledger.TypeDebtIn, ledger.TypeDebtOpening:
			moves = append(moves, t)
		}
	}
	slices.Reverse(entries) // oldest first
	slices.Reverse(moves)
	lines := []string{T(locale, msgTodayTitle, dateLabel(locale, now, now), esc(m.HouseholdName))}
	if len(entries) == 0 && len(moves) == 0 {
		lines = append(lines, "", T(locale, msgTodayEmpty))
		return reply{Text: strings.Join(lines, "\n"), HTML: true}, nil
	}
	var debts map[int64]debtRef
	if len(moves) > 0 || slices.ContainsFunc(entries, func(t ledger.Transaction) bool { return t.DebtID != nil }) {
		if debts, err = c.debtRefs(ctx, u.ID, m.HouseholdID); err != nil {
			return reply{}, err
		}
	}
	more := func(n int) string {
		s := strconv.Itoa(n)
		if page.NextCursor != nil {
			s += "+"
		}
		return T(locale, msgMoreEntries, s)
	}
	capped := func(lines, entries []string, k int) []string {
		if len(entries) <= k {
			return append(lines, entries...)
		}
		return append(append(lines, entries[:k]...), more(len(entries)-k))
	}
	// Each line is rendered once; fitLines only chooses how many show.
	entryLines := make([]string, 0, len(entries))
	for _, t := range entries {
		var cat *ledger.Category
		if t.CategoryID != nil {
			cat = categoryByID(cats, *t.CategoryID)
		}
		key := msgEntryExpense
		if t.Type == ledger.TypeIncome || (t.Type == ledger.TypeDebtCharge && cat != nil && cat.Kind == ledger.TypeIncome) {
			key = msgEntryIncome
		}
		catName := ""
		if cat != nil {
			catName = cat.Name
		}
		line := T(locale, key, esc(money(locale, t.AmountMinor, t.Currency)), esc(catName))
		if t.Type == ledger.TypeDebtCharge && t.DebtID != nil {
			line += " · " + T(locale, msgDebtChargeSuffix, esc(debts[*t.DebtID].name))
		}
		if t.Note != "" {
			line += " · " + esc(clip(t.Note, reportNoteRune))
		}
		entryLines = append(entryLines, line)
	}
	moveLines := make([]string, 0, len(moves))
	for _, t := range moves {
		d := debtRef{}
		if t.DebtID != nil {
			d = debts[*t.DebtID]
		}
		line := T(locale, msgTodayDebtLine, esc(money(locale, t.AmountMinor, t.Currency)), debtMoveName(locale, t.Type, d.direction), esc(d.name))
		if t.Note != "" {
			line += " · " + esc(clip(t.Note, reportNoteRune))
		}
		moveLines = append(moveLines, line)
	}
	head := lines
	text := fitLines(todayMaxLines, func(k int) []string {
		lines := slices.Clone(head)
		if len(entryLines) > 0 {
			lines = append(lines, "")
			lines = capped(lines, entryLines, k)
			lines = append(lines, "")
			lines = append(lines, totalsLines(locale, sum.Totals, m.BaseCurrency)...)
		}
		if len(moveLines) > 0 {
			lines = append(lines, "", T(locale, msgTodayDebtsTitle))
			lines = capped(lines, moveLines, k)
		}
		return lines
	})
	return reply{Text: text, HTML: true}, nil
}

// debtRef is what a history line needs of an external debt.
type debtRef struct{ name, direction string }

// debtRefs maps the household's external debts (open or closed) to their
// counterparty (and title) and direction.
func (c *Money) debtRefs(ctx context.Context, userID, householdID int64) (map[int64]debtRef, error) {
	ds, err := c.Ledger.ListDebts(ctx, userID, householdID, ledger.DebtStateAll)
	if err != nil {
		return nil, err
	}
	cps, err := c.Ledger.ListCounterparties(ctx, userID, householdID, true)
	if err != nil {
		return nil, err
	}
	names := map[int64]string{}
	for _, cp := range cps {
		names[cp.ID] = cp.Name
	}
	out := map[int64]debtRef{}
	for _, d := range ds {
		if d.Kind != ledger.DebtExternal || d.CounterpartyID == nil || d.Direction == nil {
			continue
		}
		name := names[*d.CounterpartyID]
		if d.Title != "" {
			name += " (" + d.Title + ")"
		}
		out[d.ID] = debtRef{name: name, direction: *d.Direction}
	}
	return out, nil
}

// debtMoveName says what a debt movement was, from the household's side.
func debtMoveName(locale, typ, direction string) string {
	borrowed := direction == ledger.DebtBorrowed
	switch {
	case typ == ledger.TypeDebtOpening:
		return T(locale, msgDebtOpened)
	case typ == ledger.TypeDebtOut && borrowed:
		return T(locale, msgDebtRepaidByUs)
	case typ == ledger.TypeDebtOut:
		return T(locale, msgDebtLent)
	case borrowed:
		return T(locale, msgDebtBorrowed)
	}
	return T(locale, msgDebtRepaidToUs)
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
		period = T(locale, msgMonthPeriod, now.Day(), monthAfterDay(locale, now.Month()))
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
	// Bounded per currency; many currencies are still kept within one message.
	return reply{Text: capText(strings.Join(lines, "\n")), HTML: true}, nil
}
