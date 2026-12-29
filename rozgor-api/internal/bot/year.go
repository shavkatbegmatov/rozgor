package bot

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
)

// ── Yil yakuni ──────────────────────────────────────────────────────────────
//
// /yil (/year) shows the current year so far, /yil 2025 that year; in the
// private chat and in the linked group, for the roles that read the ledger
// (a child gets the friendly refusal privately and silence in a group). The
// 1 January year report (notify.KindYearReport) is the same message about the
// year that ended, closed with a new-year wish. Everything comes from
// planning.Service.Year, read as the asking user (the recipient, or the
// acting owner for a group); nothing is written.
//
// One message: the head — title, totals (≈ in soʻm when rates are known),
// per currency what was saved, how spending compares with the year before,
// the busiest month and the top categories — is never cut. Then the biggest
// single expenses and who spent how much, which shrink until it fits
// (fitLines). A year before that was recorded only in part is not compared
// with: one line says so, and the categories carry no change
// (planning.YearSummary.PrevRecorded). A group never sees single
// transactions, so never the biggest expenses; who spent how much it sees as
// with the monthly report: in the 1 January report, not in /yil (household
// level, as /hisobot). No note of any transaction is shown anywhere.

// Sizes of the year message.
const (
	yearTopCategories = 5 // categories per currency (the service returns up to 10)
	yearBiggestShown  = 3 // biggest expenses per currency (the service returns up to 5)
)

// yearShow is what a year message shows beyond its head.
type yearShow struct {
	biggest bool // the biggest single expenses (private chat only)
	members bool // who spent how much
	wish    bool // the new-year wish (the 1 January report)
}

// yearCommand is /yil [year] in the private chat.
func (c *Money) yearCommand(ctx context.Context, in Incoming, locale string) (reply, bool, error) {
	_, arg := cutCommand(in.Text)
	return c.reportAs(ctx, in, locale, func(ctx context.Context, u BotUser, m Membership, locale string) (reply, error) {
		return c.yearReply(ctx, u.ID, m, arg, false, locale)
	}, nil, access.ReadLedger)
}

// yearReply renders /yil [arg] as userID in m's household: no argument is
// the current year (household time); an argument that is not a year the
// service accepts gets one short usage line.
func (c *Money) yearReply(ctx context.Context, userID int64, m Membership, arg string, group bool, locale string) (reply, error) {
	now := c.now().In(location(m.Timezone))
	usage := reply{Text: T(locale, msgYearUsage, now.Year())}
	year := now.Year()
	if arg != "" {
		y, err := strconv.Atoi(arg)
		if err != nil {
			return usage, nil
		}
		year = y
	}
	s, err := c.Planning.Year(ctx, userID, m.HouseholdID, year)
	var ve *access.ValidationError
	if errors.As(err, &ve) {
		return usage, nil // before 2000 or in the future
	}
	if err != nil {
		return reply{}, err
	}
	text, err := c.yearText(ctx, userID, m, s, yearShow{biggest: !group, members: !group}, locale)
	if err != nil {
		return reply{}, err
	}
	return reply{Text: text, HTML: true}, nil
}

// yearReport is the 1 January notice about p.Year; skipped when the year has
// nothing left to show (deleted meanwhile).
func (c *Money) yearReport(ctx context.Context, userID int64, m Membership, p notify.YearReportPayload, group bool, locale string) (reply, error) {
	s, err := c.Planning.Year(ctx, userID, m.HouseholdID, p.Year)
	var ve *access.ValidationError
	if errors.As(err, &ve) {
		return reply{}, fmt.Errorf("bot: year_report of %d: %v: %w", p.Year, err, notify.ErrPermanent)
	}
	if err != nil {
		return reply{}, err
	}
	if yearEmpty(s) {
		return reply{}, errNoticeSkip
	}
	text, err := c.yearText(ctx, userID, m, s, yearShow{biggest: !group, members: true, wish: true}, locale)
	if err != nil {
		return reply{}, err
	}
	return reply{Text: text, HTML: true}, nil
}

// yearEmpty: no currency has any expense or income.
func yearEmpty(s planning.YearSummary) bool {
	for _, cur := range s.Currencies {
		if cur.ExpenseMinor != 0 || cur.IncomeMinor != 0 {
			return false
		}
	}
	return true
}

// yearText renders the summary (see the top of the file).
func (c *Money) yearText(ctx context.Context, userID int64, m Membership, s planning.YearSummary, show yearShow, locale string) (string, error) {
	loc := location(m.Timezone)
	through, err := time.Parse(time.DateOnly, s.ThroughDate)
	if err != nil {
		return "", err
	}
	var title string
	if s.Complete {
		title = T(locale, msgYearTitle, s.Year, esc(m.HouseholdName))
	} else {
		period := dayMonth(locale, 1, time.January)
		if through.YearDay() > 1 {
			period += " – " + dayMonth(locale, through.Day(), through.Month())
		}
		title = T(locale, msgYearSoFarTitle, s.Year, period, esc(m.HouseholdName))
	}
	head := []string{title, ""}
	if yearEmpty(s) {
		return strings.Join(append(head, T(locale, msgYearEmpty)), "\n"), nil
	}

	currencies := slices.Clone(s.Currencies)
	order := currencyOrder(m.BaseCurrency)
	slices.SortStableFunc(currencies, func(a, b planning.YearCurrency) int { return order(a.Currency, b.Currency) })
	exp, inc := map[string]int64{}, map[string]int64{}
	needNames, needMembers := false, false
	for _, cur := range currencies {
		exp[cur.Currency], inc[cur.Currency] = cur.ExpenseMinor, cur.IncomeMinor
		needNames = needNames || len(cur.Categories) > 0 || (show.biggest && len(cur.Biggest) > 0)
		needMembers = needMembers || (show.members && len(cur.Members) > 0)
	}
	head = append(head, totalLines(locale, exp, inc, m.BaseCurrency)...)
	approx, err := c.approxLines(ctx, userID, exp, inc, through, locale)
	if err != nil {
		return "", err
	}
	head = append(head, approx...)

	var names map[int64]string
	if needNames {
		if names, _, err = c.categoryNames(ctx, userID, m.HouseholdID); err != nil {
			return "", err
		}
	}
	catName := func(id int64) string {
		if n := names[id]; n != "" {
			return esc(clip(n, 60))
		}
		return T(locale, msgBudgetUnknownCat)
	}

	// Per currency, the base currency first: its facts, then its top
	// categories (a long list of currencies cuts the last ones, never the
	// base currency's).
	prevYear := s.Year - 1
	topTitle, partial := msgYearTopTitle, msgYearVsPartial
	if !s.Complete {
		topTitle, partial = msgYearPartTopTitle, msgYearPartVsPartial
	}
	notCompared := T(locale, partial, prevYear) // said once, however many currencies
	for _, cur := range currencies {
		instead := ""
		if !s.PrevRecorded && cur.PrevExpenseMinor > 0 {
			instead, notCompared = notCompared, ""
		}
		if facts := yearFacts(locale, cur, prevYear, s.Complete, s.PrevRecorded, instead); len(facts) > 0 {
			head = append(append(head, ""), facts...)
		}
		if len(cur.Categories) == 0 {
			continue
		}
		if s.PrevRecorded {
			head = append(head, "", T(locale, topTitle, currencyLabel(locale, cur.Currency), prevYear))
		} else {
			head = append(head, "", T(locale, msgTopExpenses, currencyLabel(locale, cur.Currency)))
		}
		for i, yc := range cur.Categories[:min(len(cur.Categories), yearTopCategories)] {
			name, amount := catName(yc.CategoryID), esc(money(locale, yc.AmountMinor, cur.Currency))
			if !s.PrevRecorded {
				head = append(head, T(locale, msgTopExpenseLine, i+1, name, amount, yc.Percent))
				continue
			}
			change := T(locale, msgYearNew)
			if yc.PrevAmountMinor > 0 {
				change = signedChange(yc.AmountMinor, yc.PrevAmountMinor)
			}
			head = append(head, T(locale, msgYearTopLine, i+1, name, amount, yc.Percent, change))
		}
	}

	// The biggest single expenses: category, amount and day, never a note.
	type biggest struct {
		title string
		lines []string
	}
	var biggestLists []biggest
	if show.biggest {
		for _, cur := range currencies {
			if len(cur.Biggest) == 0 {
				continue
			}
			b := biggest{title: T(locale, msgYearBiggestTitle, currencyLabel(locale, cur.Currency))}
			for _, e := range cur.Biggest[:min(len(cur.Biggest), yearBiggestShown)] {
				at := e.OccurredAt.In(loc)
				b.lines = append(b.lines, T(locale, msgYearBiggestLine, catName(e.CategoryID), esc(money(locale, e.AmountMinor, cur.Currency)), dayMonth(locale, at.Day(), at.Month())))
			}
			biggestLists = append(biggestLists, b)
		}
	}

	memberLines, err := c.yearMembers(ctx, userID, m, currencies, needMembers, locale)
	if err != nil {
		return "", err
	}
	footer := T(locale, msgYearFooter, groupDigits(s.EntryDays), groupDigits(s.TransactionCount))
	return fitLines(max(min(len(memberLines), membersMaxLines), yearBiggestShown), func(k int) []string {
		lines := slices.Clone(head)
		for _, b := range biggestLists {
			if n := min(k, len(b.lines)); n > 0 {
				lines = append(lines, "", b.title)
				lines = append(lines, b.lines[:n]...)
			}
		}
		if len(memberLines) > 0 {
			lines = append(lines, "", T(locale, msgMembersTitle))
			lines = cappedLines(lines, memberLines, min(k, membersMaxLines), func(n int) string { return T(locale, msgMoreMembers, n) })
		}
		lines = append(lines, "", footer)
		if show.wish {
			lines = append(lines, "", T(locale, msgYearNewYear))
		}
		return lines
	}), nil
}

// yearFacts are one currency's lines: saved (or overspent) when there was
// income, spending against the year before (instead, when not empty, stands
// for it after a year recorded only in part), the busiest month.
func yearFacts(locale string, cur planning.YearCurrency, prevYear int, complete, prevRecorded bool, instead string) []string {
	var out []string
	code := cur.Currency
	switch {
	case cur.IncomeMinor <= 0:
	case cur.SavedMinor > 0 && cur.SavedPercent != nil:
		out = append(out, T(locale, msgYearSaved, esc(money(locale, cur.SavedMinor, code)), *cur.SavedPercent))
	case cur.SavedMinor < 0:
		out = append(out, T(locale, msgYearOverspent, esc(money(locale, -cur.SavedMinor, code))))
	}
	keys := [4]string{msgYearVsNone, msgYearVsSame, msgYearVsUp, msgYearVsDown}
	if !complete {
		keys = [4]string{msgYearPartVsNone, msgYearPartVsSame, msgYearPartVsUp, msgYearPartVsDown}
	}
	now, before := cur.ExpenseMinor, cur.PrevExpenseMinor
	switch {
	case before <= 0:
		if now > 0 {
			out = append(out, T(locale, keys[0], prevYear, currencyLabel(locale, code)))
		}
	case !prevRecorded:
		if instead != "" {
			out = append(out, instead)
		}
	case changePercent(now, before) == 0: // within 1 %: as the year before
		out = append(out, T(locale, keys[1], prevYear, esc(money(locale, before, code))))
	case now > before:
		out = append(out, T(locale, keys[2], prevYear, changePercent(now, before), esc(money(locale, before, code))))
	default:
		out = append(out, T(locale, keys[3], prevYear, changePercent(now, before), esc(money(locale, before, code))))
	}
	busiest := -1
	for i, mo := range cur.Months {
		if mo.ExpenseMinor > 0 && (busiest < 0 || mo.ExpenseMinor > cur.Months[busiest].ExpenseMinor) {
			busiest = i
		}
	}
	if busiest >= 0 {
		out = append(out, T(locale, msgYearBusiestMonth, monthName(locale, time.Month(busiest+1)), esc(money(locale, cur.Months[busiest].ExpenseMinor, code))))
	}
	return out
}

// yearMembers are the "who spent how much" lines: each member's expense per
// currency (positive only), the biggest in the base currency first, then by
// name. A member who left is "oila aʼzosi".
func (c *Money) yearMembers(ctx context.Context, userID int64, m Membership, currencies []planning.YearCurrency, need bool, locale string) ([]string, error) {
	if !need {
		return nil, nil
	}
	names, err := c.Data.Members(ctx, userID, m.HouseholdID)
	if err != nil {
		return nil, err
	}
	type spender struct {
		name   string
		amount map[string]int64
	}
	byMember := map[int64]*spender{}
	for _, cur := range currencies {
		for _, ym := range cur.Members {
			if ym.ExpenseMinor <= 0 {
				continue
			}
			s := byMember[ym.MemberID]
			if s == nil {
				name := names[ym.MemberID]
				if name == "" {
					name = T(locale, msgSomeMember)
				}
				s = &spender{name: name, amount: map[string]int64{}}
				byMember[ym.MemberID] = s
			}
			s.amount[cur.Currency] += ym.ExpenseMinor
		}
	}
	spenders := make([]*spender, 0, len(byMember))
	for _, s := range byMember {
		spenders = append(spenders, s)
	}
	slices.SortFunc(spenders, func(a, b *spender) int {
		return cmp.Or(cmp.Compare(b.amount[m.BaseCurrency], a.amount[m.BaseCurrency]), strings.Compare(a.name, b.name))
	})
	out := make([]string, 0, len(spenders))
	for _, s := range spenders {
		out = append(out, T(locale, msgMemberLine, esc(clip(s.name, 60)), amountsLine(locale, s.amount, m.BaseCurrency)))
	}
	return out, nil
}

// changePercent is |now − before| × 100 / before truncated toward zero, for
// before > 0; exact for any int64 (display only, but no float near money).
func changePercent(now, before int64) int {
	if before <= 0 {
		return 0
	}
	d := new(big.Int).Sub(big.NewInt(now), big.NewInt(before))
	d.Abs(d).Mul(d, big.NewInt(100)).Quo(d, big.NewInt(before))
	if !d.IsInt64() || d.Int64() > 1_000_000 {
		return 1_000_000
	}
	return int(d.Int64())
}

// signedChange is "+14%", "−5%" or "0%" (within 1 %): a category against
// the year before.
func signedChange(now, before int64) string {
	pct := changePercent(now, before)
	p := strconv.Itoa(pct) + "%"
	switch {
	case pct == 0:
		return p
	case now > before:
		return "+" + p
	}
	return "−" + p
}

// groupDigits is n with its thousands separated as in amounts ("1 240").
func groupDigits(n int) string { return quickentry.FormatAmount(int64(n) * 100) }
