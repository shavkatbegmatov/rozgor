package bot

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
)

// isPlanningKind reports the 4-bosqich kinds.
func isPlanningKind(kind string) bool {
	switch kind {
	case notify.KindBudgetAlert, notify.KindWeeklyDigest, notify.KindMonthlyReport, notify.KindYearReport,
		notify.KindHouseholdBackup, notify.KindExportCSV:
		return true
	}
	return false
}

// groupKind reports the kinds a household's group may receive.
func groupKind(kind string) bool {
	switch kind {
	case notify.KindBudgetAlert, notify.KindWeeklyDigest, notify.KindMonthlyReport, notify.KindYearReport:
		return true
	}
	return false
}

// planningNotice renders a 4-bosqich notification from live data, read as
// m's user (the recipient, or for a group the acting owner). In a group
// there are no buttons (Telegram allows web_app buttons only in private
// chats) and never a document.
func (c *Money) planningNotice(ctx context.Context, n notify.Notification, userID int64, m Membership, locale string, group bool) (reply, error) {
	if c.Planning == nil {
		return reply{}, fmt.Errorf("bot: %s without planning: %w", n.Kind, notify.ErrPermanent)
	}
	if group && !groupKind(n.Kind) {
		return reply{}, fmt.Errorf("bot: %s is not for a group: %w", n.Kind, notify.ErrPermanent)
	}
	bad := func(err error) error {
		return fmt.Errorf("bot: %s payload: %v: %w", n.Kind, err, notify.ErrPermanent)
	}
	var (
		rep reply
		err error
	)
	switch n.Kind {
	case notify.KindBudgetAlert:
		var p notify.BudgetAlertPayload
		if err := json.Unmarshal(n.Payload, &p); err != nil {
			return reply{}, bad(err)
		}
		rep, err = c.budgetAlert(ctx, userID, m, p, locale)
	case notify.KindWeeklyDigest:
		var p notify.WeeklyDigestPayload
		if err := json.Unmarshal(n.Payload, &p); err != nil || !p.From.Before(p.To) {
			return reply{}, bad(err)
		}
		if !group {
			return reply{}, errNoticeSkip // the digest is for the group only
		}
		rep, err = c.weeklyDigest(ctx, userID, m, p, locale)
	case notify.KindMonthlyReport:
		var p notify.MonthlyReportPayload
		if err := json.Unmarshal(n.Payload, &p); err != nil || !p.From.Before(p.To) {
			return reply{}, bad(err)
		}
		rep, err = c.monthlyReport(ctx, userID, m, p, locale)
	case notify.KindYearReport:
		var p notify.YearReportPayload
		if err := json.Unmarshal(n.Payload, &p); err != nil || p.Year < 2000 || !p.From.Before(p.To) {
			return reply{}, bad(err)
		}
		rep, err = c.yearReport(ctx, userID, m, p, group, locale)
	case notify.KindHouseholdBackup:
		var p notify.HouseholdBackupPayload
		if err := json.Unmarshal(n.Payload, &p); err != nil {
			return reply{}, bad(err)
		}
		if !(access.Membership{Role: m.Role}).Can(access.ManageHousehold) {
			return reply{}, errNoticeSkip // no longer an owner
		}
		caption := msgBackupMonthlyCaption
		if p.Requested {
			caption = msgBackupCaption // /nusxa
		}
		return reply{Doc: c.backupDoc(userID, m, locale, caption)}, nil
	case notify.KindExportCSV:
		var p notify.ExportCSVPayload
		if err := json.Unmarshal(n.Payload, &p); err != nil {
			return reply{}, bad(err)
		}
		if err := planning.CheckRange(p.From, p.To); err != nil {
			return reply{}, bad(err)
		}
		if p.Format != "" && p.Format != planning.FormatCSV && p.Format != planning.FormatXLSX {
			return reply{}, bad(fmt.Errorf("format %q", p.Format))
		}
		if !(access.Membership{Role: m.Role}).Can(access.ReadLedger) {
			return reply{}, errNoticeSkip
		}
		return reply{Doc: c.exportDoc(userID, m, p.From, p.To, p.Format, locale)}, nil
	}
	if errors.Is(err, access.ErrNotFound) || errors.Is(err, access.ErrForbidden) {
		return reply{}, errNoticeSkip
	}
	if err != nil {
		return reply{}, err
	}
	if !group {
		rep.Markup = appButton(locale, c.AppURL)
	}
	return rep, nil
}

// budgetAlert: which budget, spent of how much, what is left or by how much
// it is over, and the days left in the month. Dropped when the budget was
// archived, the month is over or the level no longer holds.
func (c *Money) budgetAlert(ctx context.Context, userID int64, m Membership, p notify.BudgetAlertPayload, locale string) (reply, error) {
	b, err := c.Planning.BudgetStatus(ctx, userID, m.HouseholdID, p.BudgetID)
	if err != nil {
		return reply{}, err
	}
	now := c.now().In(location(m.Timezone))
	switch {
	case b.Archived, now.Format("2006-01") != p.Month:
		return reply{}, errNoticeSkip
	case p.Level == notify.LevelLimit && b.SpentMinor < b.AmountMinor:
		return reply{}, errNoticeSkip // the limit was raised meanwhile
	case p.Level == notify.LevelAlert && (b.Percent < b.AlertPercent || b.SpentMinor >= b.AmountMinor):
		return reply{}, errNoticeSkip // below the alert again, or the limit notice follows
	case p.Level != notify.LevelLimit && p.Level != notify.LevelAlert:
		return reply{}, fmt.Errorf("bot: budget_alert level %q: %w", p.Level, notify.ErrPermanent)
	}
	names, _, err := c.categoryNames(ctx, userID, m.HouseholdID)
	if err != nil {
		return reply{}, err
	}
	name := budgetName(locale, b, names)
	var lines []string
	if p.Level == notify.LevelLimit {
		lines = append(lines, T(locale, msgLimitTitle, name, esc(m.HouseholdName)))
	} else {
		lines = append(lines, T(locale, msgAlertTitle, b.Percent, name, esc(m.HouseholdName)))
	}
	lines = append(lines, "", T(locale, msgAlertSpent, esc(money(locale, b.SpentMinor, b.Currency)), esc(money(locale, b.AmountMinor, b.Currency)), b.Percent))
	days := daysInMonth(now) - now.Day() + 1
	switch r := b.RemainingMinor; {
	case r > 0:
		lines = append(lines, T(locale, msgAlertLeft, esc(money(locale, r, b.Currency))))
	case r == 0:
		lines = append(lines, T(locale, msgAlertExact))
	default:
		lines = append(lines, T(locale, msgAlertOver, esc(money(locale, -r, b.Currency))))
	}
	if days <= 1 {
		lines = append(lines, T(locale, msgAlertLastDay))
	} else {
		lines = append(lines, T(locale, msgAlertDays, days))
	}
	if b.RemainingMinor > 0 {
		lines = append(lines, T(locale, msgAlertDaily, esc(money(locale, b.RemainingMinor/int64(days), b.Currency))))
	}
	return reply{Text: strings.Join(lines, "\n"), HTML: true}, nil
}

// periodLabel is "9–15-noyabr" or "27-oktyabr – 2-noyabr" ("9–15 ноября") for [from, to).
func periodLabel(locale string, from, to time.Time, loc *time.Location) string {
	a, b := from.In(loc), to.Add(-time.Nanosecond).In(loc)
	if a.Month() == b.Month() && a.Year() == b.Year() {
		return itoa(a.Day()) + "–" + dayMonth(locale, b.Day(), b.Month())
	}
	return dayMonth(locale, a.Day(), a.Month()) + " – " + dayMonth(locale, b.Day(), b.Month())
}

// weeklyDigest: the week's spending and income per currency, how spending
// compares with the previous week, the top categories and budget progress.
func (c *Money) weeklyDigest(ctx context.Context, userID int64, m Membership, p notify.WeeklyDigestPayload, locale string) (reply, error) {
	d, err := c.Planning.Digest(ctx, userID, m.HouseholdID, p.From, p.To)
	if err != nil {
		return reply{}, err
	}
	exp, inc := digestTotals(d)
	if len(sortedCurrencies(exp, m.BaseCurrency))+len(sortedCurrencies(inc, m.BaseCurrency)) == 0 {
		return reply{}, errNoticeSkip // nothing left of the week (deleted meanwhile)
	}
	loc := location(m.Timezone)
	prev, err := c.Ledger.Summary(ctx, userID, m.HouseholdID, p.From.In(loc).AddDate(0, 0, -7), p.From)
	if err != nil {
		return reply{}, err
	}
	prevExp := map[string]int64{}
	for _, t := range prev.Totals {
		prevExp[t.Currency] += t.ExpenseMinor
	}
	head := []string{T(locale, msgWeekTitle, periodLabel(locale, p.From, p.To, loc), esc(m.HouseholdName)), ""}
	head = append(head, totalLines(locale, exp, inc, m.BaseCurrency)...)
	for _, cur := range sortedCurrencies(exp, m.BaseCurrency) {
		now, before := exp[cur], prevExp[cur]
		switch {
		case before <= 0:
			head = append(head, T(locale, msgVsWeekNew, currencyLabel(locale, cur)))
		case now == before:
			head = append(head, T(locale, msgVsWeekSame, esc(money(locale, before, cur))))
		case now > before:
			head = append(head, T(locale, msgVsWeekUp, percent(now-before, before), esc(money(locale, before, cur))))
		default:
			head = append(head, T(locale, msgVsWeekDown, percent(before-now, before), esc(money(locale, before, cur))))
		}
	}
	head = append(head, topLines(locale, d, exp, m.BaseCurrency)...)
	names, budgets, err := c.digestBudgets(ctx, userID, m, d)
	if err != nil {
		return reply{}, err
	}
	entries := budgetProgressLines(locale, budgets, names)
	month, _ := ledger.ParsePeriod(d.Month)
	text := fitLines(budgetsMaxLines, func(k int) []string {
		lines := slices.Clone(head)
		if len(entries) > 0 {
			lines = append(lines, "", T(locale, msgDigestBudgets, monthName(locale, month.Month())))
			lines = cappedLines(lines, entries, k, func(n int) string { return T(locale, msgMoreBudgets, n) })
		}
		return lines
	})
	return reply{Text: text, HTML: true}, nil
}

// digestBudgets returns the category names and the digest's budgets, sorted.
func (c *Money) digestBudgets(ctx context.Context, userID int64, m Membership, d planning.Digest) (map[int64]string, []planning.Budget, error) {
	if len(d.Budgets) == 0 {
		return nil, nil, nil
	}
	names, _, err := c.categoryNames(ctx, userID, m.HouseholdID)
	if err != nil {
		return nil, nil, err
	}
	list := slices.Clone(d.Budgets)
	sortBudgets(list, names, m.BaseCurrency)
	return names, list, nil
}

// monthlyReport: the month that ended — totals per currency (and ≈ in soʻm
// when rates are known), top categories with shares, the categories spent
// more than usual, who spent how much, the budgets kept or exceeded, goals,
// and at the end the family's net worth at the month's end and the open
// debts, one line each.
//
// Fitting one message: the head (title, totals, top categories) is never
// cut; every list section after it shows at most k lines and a "… va yana"
// line, k shrinking until the text fits (fitLines). The longest lists
// (members, budgets, goals) give way first; the «Odatdagidan koʻp» section
// (at most unusualPerCurrency lines per currency) only once k is below its
// length. capText drops whole lines from the end if even k = 0 is too long.
func (c *Money) monthlyReport(ctx context.Context, userID int64, m Membership, p notify.MonthlyReportPayload, locale string) (reply, error) {
	d, err := c.Planning.Digest(ctx, userID, m.HouseholdID, p.From, p.To)
	if err != nil {
		return reply{}, err
	}
	exp, inc := digestTotals(d)
	if len(sortedCurrencies(exp, m.BaseCurrency))+len(sortedCurrencies(inc, m.BaseCurrency)) == 0 {
		return reply{}, errNoticeSkip
	}
	loc := location(m.Timezone)
	month := p.From.In(loc)
	head := []string{T(locale, msgReportTitle, monthLabel(locale, month), esc(m.HouseholdName)), ""}
	head = append(head, totalLines(locale, exp, inc, m.BaseCurrency)...)
	approx, err := c.approxLines(ctx, userID, exp, inc, p.To.Add(-time.Nanosecond).In(loc), locale)
	if err != nil {
		return reply{}, err
	}
	head = append(head, approx...)
	head = append(head, topLines(locale, d, exp, m.BaseCurrency)...)

	// Who spent how much: each member's expense per currency, biggest first.
	type spender struct {
		name   string
		amount map[string]int64
	}
	byMember := map[int64]*spender{}
	for _, dm := range d.Members {
		if dm.ExpenseMinor <= 0 {
			continue
		}
		s := byMember[dm.MemberID]
		if s == nil {
			name := dm.Name
			if name == "" {
				name = T(locale, msgSomeMember)
			}
			s = &spender{name: name, amount: map[string]int64{}}
			byMember[dm.MemberID] = s
		}
		s.amount[dm.Currency] += dm.ExpenseMinor
	}
	spenders := make([]*spender, 0, len(byMember))
	for _, s := range byMember {
		spenders = append(spenders, s)
	}
	slices.SortFunc(spenders, func(a, b *spender) int {
		if c := cmp.Compare(b.amount[m.BaseCurrency], a.amount[m.BaseCurrency]); c != 0 {
			return c
		}
		return strings.Compare(a.name, b.name)
	})
	memberLines := make([]string, 0, len(spenders))
	for _, s := range spenders {
		memberLines = append(memberLines, T(locale, msgMemberLine, esc(clip(s.name, 60)), amountsLine(locale, s.amount, m.BaseCurrency)))
	}

	names, budgets, err := c.digestBudgets(ctx, userID, m, d)
	if err != nil {
		return reply{}, err
	}
	unusual, err := c.reportUnusual(ctx, userID, m, month, names, locale)
	if err != nil {
		return reply{}, err
	}
	kept := 0
	budgetLines := make([]string, 0, len(budgets))
	for _, b := range budgets {
		if b.SpentMinor <= b.AmountMinor {
			kept++
			budgetLines = append(budgetLines, T(locale, msgReportBudgetKept, budgetName(locale, b, names), pair(locale, b.SpentMinor, b.AmountMinor, b.Currency), b.Percent))
		} else {
			budgetLines = append(budgetLines, T(locale, msgReportBudgetOver, budgetName(locale, b, names), pair(locale, b.SpentMinor, b.AmountMinor, b.Currency),
				esc(money(locale, b.SpentMinor-b.AmountMinor, b.Currency))))
		}
	}

	now := c.now().In(loc)
	goalLines := make([]string, 0, len(d.Goals))
	for _, g := range d.Goals {
		line := T(locale, msgReportGoalLine, esc(clip(g.Title, 80)), pair(locale, g.SavedMinor, g.TargetMinor, g.Currency), g.Percent)
		switch {
		case g.Achieved:
			line += " · " + T(locale, msgGoalAchievedShort)
		case g.MonthlyNeededMinor != nil && g.TargetOn != nil:
			due, _ := parseDate(*g.TargetOn)
			line += " · " + T(locale, msgGoalNeedShort, esc(money(locale, *g.MonthlyNeededMinor, g.Currency)), dateLabel(locale, due, now))
		}
		goalLines = append(goalLines, line)
	}

	debtLine, err := c.debtsLine(ctx, userID, m, locale)
	if err != nil {
		return reply{}, err
	}
	netWorth, err := c.netWorthLine(ctx, userID, m, month, locale)
	if err != nil {
		return reply{}, err
	}
	var tail []string // the household's position: short lines, never cut by k
	for _, l := range []string{netWorth, debtLine} {
		if l != "" {
			tail = append(tail, l)
		}
	}
	text := fitLines(max(len(unusual), len(memberLines), len(budgetLines), len(goalLines), 1), func(k int) []string {
		lines := slices.Clone(head)
		if len(unusual) > 0 {
			lines = append(lines, "", T(locale, msgUnusualTitle))
			lines = cappedLines(lines, unusual, k, func(n int) string { return T(locale, msgMoreUnusual, n) })
		}
		if len(memberLines) > 0 {
			lines = append(lines, "", T(locale, msgMembersTitle))
			lines = cappedLines(lines, memberLines, min(k, membersMaxLines), func(n int) string { return T(locale, msgMoreMembers, n) })
		}
		if len(budgetLines) > 0 {
			lines = append(lines, "", T(locale, msgReportBudgets, len(budgetLines), kept))
			lines = cappedLines(lines, budgetLines, min(k, budgetsMaxLines), func(n int) string { return T(locale, msgMoreBudgets, n) })
		}
		if len(goalLines) > 0 {
			lines = append(lines, "", T(locale, msgGoalsSection))
			lines = cappedLines(lines, goalLines, min(k, goalsMaxLines), func(n int) string { return T(locale, msgMoreGoals, n) })
		}
		if len(tail) > 0 {
			lines = append(append(lines, ""), tail...)
		}
		return lines
	})
	return reply{Text: text, HTML: true}, nil
}

// reportUnusual returns the «Odatdagidan koʻp» lines of the report's month
// (month: its first instant, household time); none when nothing is above
// usual. names are the category names when the caller has them already
// (nil: read here, only if needed).
func (c *Money) reportUnusual(ctx context.Context, userID int64, m Membership, month time.Time, names map[int64]string, locale string) ([]string, error) {
	u, err := c.Planning.Unusual(ctx, userID, m.HouseholdID, time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC))
	if err != nil || len(u.Items) == 0 {
		return nil, err
	}
	if names == nil {
		if names, _, err = c.categoryNames(ctx, userID, m.HouseholdID); err != nil {
			return nil, err
		}
	}
	return unusualLines(locale, u.Items, names, m.BaseCurrency), nil
}

// approxLines are the "≈ soʻmda" totals at the latest rates on or before
// day, clearly marked approximate with the rate date; none when there is
// nothing to convert or a rate is missing.
func (c *Money) approxLines(ctx context.Context, userID int64, exp, inc map[string]int64, day time.Time, locale string) ([]string, error) {
	if c.Rates == nil {
		return nil, nil
	}
	if !hasForeign(exp) && !hasForeign(inc) {
		return nil, nil
	}
	on := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, time.UTC)
	snap, ok, err := c.Rates.Lookup(ctx, userID, &on)
	if err != nil || !ok {
		return nil, err
	}
	e, okE := approxTotal(exp, snap)
	i, okI := approxTotal(inc, snap)
	if !okE || !okI {
		return nil, nil // a rate is missing: no partial sums
	}
	var parts []string
	if len(sortedCurrencies(exp, "")) > 0 {
		parts = append(parts, T(locale, msgApproxExpense, esc(money(locale, e, quickentry.CurrencyUZS))))
	}
	if len(sortedCurrencies(inc, "")) > 0 {
		parts = append(parts, T(locale, msgApproxIncome, esc(money(locale, i, quickentry.CurrencyUZS))))
	}
	return []string{T(locale, msgApproxLine, strings.Join(parts, ", ")), T(locale, msgApproxNote, fullDate(locale, snap.Date))}, nil
}

// netWorthMaxCurrencies bounds the «Oila boyligi» line.
const netWorthMaxCurrencies = 3

// netWorthLine is the report's «Oila boyligi» (analytics/net-worth) at the
// end of the reported month (month: its first instant, household time): per
// currency, in the service's order (UZS first), the net and its change over
// the month — against the previous month's end. A currency is shown when it
// is non-zero at either end; its change is left out when it was all zero at
// the previous end (no history then: the change would only repeat the net).
// At most netWorthMaxCurrencies; "" when there is none or the month is no
// longer in the window (a report delayed for years). Household totals only,
// no names: the report may go to the group, as the debts line does.
func (c *Money) netWorthLine(ctx context.Context, userID int64, m Membership, month time.Time, locale string) (string, error) {
	now := c.now().In(location(m.Timezone))
	label := month.Format("2006-01")
	// The window runs from the month before the reported one to the current one.
	months := (now.Year()-month.Year())*12 + int(now.Month()-month.Month()) + 2
	if months < 2 || months > planning.NetWorthMaxMonths {
		return "", nil
	}
	nw, err := c.Planning.NetWorth(ctx, userID, m.HouseholdID, months)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(nw.Months, func(mo planning.NetWorthMonth) bool { return mo.Month == label })
	if i < 1 {
		return "", nil
	}
	end, before := nw.Months[i].Positions, nw.Months[i-1].Positions
	var parts []string
	for j := range end {
		if len(parts) == netWorthMaxCurrencies || j >= len(before) {
			break
		}
		at, prev := end[j], before[j]
		if netWorthEmpty(at) && netWorthEmpty(prev) {
			continue
		}
		part := esc(money(locale, at.NetMinor, at.Currency))
		if !netWorthEmpty(prev) {
			part = T(locale, msgNetWorthPart, part, esc(signedAmount(at.NetMinor-prev.NetMinor)))
		}
		parts = append(parts, part)
	}
	if len(parts) == 0 {
		return "", nil
	}
	return T(locale, msgReportNetWorth, strings.Join(parts, " · ")), nil
}

// netWorthEmpty: every component of the position is zero.
func netWorthEmpty(p planning.NetWorthPosition) bool {
	return p.NetMinor == 0 && p.AccountsMinor == 0 && p.ReceivableMinor == 0 && p.PayableMinor == 0 &&
		p.ByType == planning.NetWorthByType{}
}

// signedAmount is a change in minor units with its sign: "+1 200 000",
// "−50" (U+2212, as signedChange) or "±0".
func signedAmount(minor int64) string {
	switch {
	case minor > 0:
		return "+" + quickentry.FormatAmount(minor)
	case minor < 0:
		return "−" + strings.TrimPrefix(quickentry.FormatAmount(minor), "-")
	}
	return "±0"
}

// debtsLine sums the open external debts per direction and currency in one
// line (no names: the report may go to the group); "" when there are none.
func (c *Money) debtsLine(ctx context.Context, userID int64, m Membership, locale string) (string, error) {
	ds, err := c.Ledger.ListDebts(ctx, userID, m.HouseholdID, ledger.DebtStateOpen)
	if err != nil {
		return "", err
	}
	owed, owe := map[string]int64{}, map[string]int64{}
	for _, d := range ds {
		if d.Kind != ledger.DebtExternal || d.BalanceMinor == 0 || d.Direction == nil {
			continue
		}
		amount := d.BalanceMinor
		if amount < 0 {
			amount = -amount
		}
		if *d.Direction == ledger.DebtBorrowed {
			owe[d.Currency] += amount
		} else {
			owed[d.Currency] += amount
		}
	}
	var parts []string
	if s := amountsLine(locale, owed, m.BaseCurrency); s != "" {
		parts = append(parts, T(locale, msgDebtsOwedPart, s))
	}
	if s := amountsLine(locale, owe, m.BaseCurrency); s != "" {
		parts = append(parts, T(locale, msgDebtsOwePart, s))
	}
	if len(parts) == 0 {
		return "", nil
	}
	return T(locale, msgReportDebts, strings.Join(parts, " · ")), nil
}
