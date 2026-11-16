package bot

import (
	"context"
	"errors"
	"io"
	"strings"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
)

// Exports through the bot (/nusxa) per Telegram user: two at once, then one
// every five minutes. Each streams the whole household from the database.
const (
	exportPerMinute = 1 // ×5 below: NewLimiter takes whole minutes
	exportBurst     = 2
)

// NewExportLimiter is the /nusxa limiter (one per five minutes after a burst of two).
func NewExportLimiter() *Limiter {
	l := NewLimiter(exportPerMinute, exportBurst, maxLimitedUsers)
	l.rate /= 5
	l.idle = time.Duration(float64(l.burst)/l.rate*float64(time.Second)) + time.Minute
	return l
}

// budgets (/byudjet, also in a group): this month's active budgets with
// their progress; the general limit says how much may still be spent today.
func (c *Money) budgets(ctx context.Context, u BotUser, m Membership, locale string) (reply, error) {
	label, list, err := c.Planning.ListBudgets(ctx, u.ID, m.HouseholdID, nil)
	if err != nil {
		return reply{}, err
	}
	period, _ := ledger.ParsePeriod(label)
	if period.IsZero() {
		period = c.now().In(location(m.Timezone))
	}
	title := T(locale, msgBudgetsTitle, monthLabel(locale, period), esc(m.HouseholdName))
	if len(list) == 0 {
		return reply{Text: title + "\n\n" + T(locale, msgBudgetsEmpty), HTML: true}, nil
	}
	names, _, err := c.categoryNames(ctx, u.ID, m.HouseholdID)
	if err != nil {
		return reply{}, err
	}
	sortBudgets(list, names, m.BaseCurrency)
	// Each budget is a head line and a detail line, rendered once.
	entries := make([]string, 0, len(list))
	for _, b := range list {
		var parts []string
		switch r := b.RemainingMinor; {
		case r > 0:
			parts = append(parts, T(locale, msgBudgetLeft, esc(money(locale, r, b.Currency))))
		case r == 0:
			parts = append(parts, T(locale, msgBudgetUsedUp))
		default:
			parts = append(parts, T(locale, msgBudgetOver, esc(money(locale, -r, b.Currency))))
		}
		if b.SafeToSpendTodayMinor != nil && *b.SafeToSpendTodayMinor > 0 {
			parts = append(parts, T(locale, msgBudgetSafe, esc(money(locale, *b.SafeToSpendTodayMinor, b.Currency))))
		}
		entries = append(entries, T(locale, msgBudgetLine, budgetIcon(b), budgetName(locale, b, names),
			pair(locale, b.SpentMinor, b.AmountMinor, b.Currency), b.Percent)+"\n"+T(locale, msgDetail, strings.Join(parts, " · ")))
	}
	text := fitLines(budgetsMaxLines, func(k int) []string {
		return cappedLines([]string{title, ""}, entries, k, func(n int) string { return T(locale, msgMoreBudgets, n) })
	})
	return reply{Text: text, HTML: true}, nil
}

// goals (/maqsad): the active goals with their progress and what to add per
// month to reach a dated goal.
func (c *Money) goals(ctx context.Context, u BotUser, m Membership, locale string) (reply, error) {
	list, err := c.Planning.ListGoals(ctx, u.ID, m.HouseholdID, false)
	if err != nil {
		return reply{}, err
	}
	title := T(locale, msgGoalsTitle, esc(m.HouseholdName))
	if len(list) == 0 {
		return reply{Text: title + "\n\n" + T(locale, msgGoalsEmpty), HTML: true, Markup: appButton(locale, c.AppURL)}, nil
	}
	now := c.now().In(location(m.Timezone))
	entries := make([]string, 0, len(list))
	for _, g := range list {
		line := T(locale, msgGoalLine, esc(clip(g.Title, 80)), pair(locale, g.SavedMinor, g.TargetMinor, g.Currency), g.Percent)
		var detail string
		switch {
		case g.Achieved:
			detail = T(locale, msgGoalAchieved)
		case g.MonthlyNeededMinor != nil && g.TargetOn != nil:
			due, _ := parseDate(*g.TargetOn)
			detail = T(locale, msgGoalNeed, esc(money(locale, *g.MonthlyNeededMinor, g.Currency)), dateLabel(locale, due, now))
		}
		if detail != "" {
			line += "\n" + T(locale, msgDetail, detail)
		}
		entries = append(entries, line)
	}
	text := fitLines(goalsMaxLines, func(k int) []string {
		return cappedLines([]string{title, ""}, entries, k, func(n int) string { return T(locale, msgMoreGoals, n) })
	})
	return reply{Text: text, HTML: true}, nil
}

// backupCommand (/nusxa): the household's full copy as a document, for
// owners. The export of a large household takes longer than one update may
// run, so it is queued (household_backup in the outbox's document lane, at
// most one pending per owner and household) and the answer is immediate.
func (c *Money) backupCommand(ctx context.Context, in Incoming, locale string) (reply, bool, error) {
	u, rep, ok, err := c.user(ctx, in.From.ID, locale)
	if !ok {
		return rep, true, err
	}
	m, rep, ok, err := c.household(ctx, u, locale, in.MessageID)
	if !ok {
		return rep, true, err
	}
	if !(access.Membership{Role: m.Role}).Can(access.ManageHousehold) {
		return roleRefusal(locale, m, msgForbiddenBackup), true, nil
	}
	if !c.ExportLimit.Allow(in.From.ID) {
		return reply{Text: T(locale, msgExportLimited)}, true, nil
	}
	queued, err := c.Planning.RequestBackup(ctx, u.ID, m.HouseholdID)
	switch {
	case errors.Is(err, access.ErrForbidden) || errors.Is(err, access.ErrNotFound):
		return roleRefusal(locale, m, msgForbiddenBackup), true, nil
	case err != nil:
		rep, err := ledgerErrorReply(locale, err)
		return rep, true, err
	case !queued:
		return reply{Text: T(locale, msgBackupPending)}, true, nil
	}
	return reply{Text: T(locale, msgBackupQueued)}, true, nil
}

// backupDoc is the household's JSON copy, rendered as userID (an owner).
func (c *Money) backupDoc(userID int64, m Membership, locale, captionKey string) *document {
	now := c.now()
	return &document{
		Name:    planning.JSONFileName(m.HouseholdID, now, m.Timezone),
		Caption: T(locale, captionKey, esc(m.HouseholdName), fullDate(locale, now.In(location(m.Timezone)))),
		Write: func(ctx context.Context, w io.Writer) error {
			return c.Planning.ExportHouseholdJSON(ctx, userID, m.HouseholdID, w)
		},
	}
}

// exportDoc is the transactions export of [from, to) in format (CSV or
// xlsx), rendered as userID. Both have the same caption.
func (c *Money) exportDoc(userID int64, m Membership, from, to time.Time, format, locale string) *document {
	loc := location(m.Timezone)
	now := c.now().In(loc)
	last := to.Add(-time.Nanosecond).In(loc)
	d := &document{
		Name:    planning.CSVFileName(from, to, m.Timezone),
		Caption: T(locale, msgCSVCaption, esc(m.HouseholdName), dateLabel(locale, from.In(loc), now), dateLabel(locale, last, now)),
		Write: func(ctx context.Context, w io.Writer) error {
			return c.Planning.ExportTransactionsCSV(ctx, userID, m.HouseholdID, from, to, w)
		},
	}
	if format == planning.FormatXLSX {
		d.Name = planning.XLSXFileName(from, to, m.Timezone)
		d.Write = func(ctx context.Context, w io.Writer) error {
			return c.Planning.ExportTransactionsXLSX(ctx, userID, m.HouseholdID, from, to, w)
		}
	}
	return d
}

// afterExpense returns the short lines shown under a recorded expense when
// a budget makes them worth it: a warning when the expense's category budget
// passed its alert level or its limit, and how much may still be spent
// today under the general limit (or that it is used up). A failed lookup
// never blocks the entry; it is returned to be logged.
func (c *Money) afterExpense(ctx context.Context, u BotUser, m Membership, tx ledger.Transaction, cats []ledger.Category, locale string) ([]string, error) {
	if c.Planning == nil || tx.Type != ledger.TypeExpense || tx.CategoryID == nil {
		return nil, nil
	}
	_, list, err := c.Planning.ListBudgets(ctx, u.ID, m.HouseholdID, nil)
	if errors.Is(err, access.ErrForbidden) || errors.Is(err, access.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// The expense's category and its parent (a budget covers its children).
	covered := map[int64]bool{*tx.CategoryID: true}
	var catName string
	if cc := categoryByID(cats, *tx.CategoryID); cc != nil && cc.ParentID != nil {
		covered[*cc.ParentID] = true
	}
	var out []string
	var general *planning.Budget
	for i, b := range list {
		if b.Currency != tx.Currency {
			continue
		}
		if b.CategoryID == nil {
			general = &list[i]
			continue
		}
		if !covered[*b.CategoryID] {
			continue
		}
		if cc := categoryByID(cats, *b.CategoryID); cc != nil {
			catName = cc.Name
		}
		switch {
		case b.SpentMinor > b.AmountMinor:
			out = append(out, T(locale, msgAfterCatOver, esc(catName), esc(money(locale, b.SpentMinor-b.AmountMinor, b.Currency))))
		case b.SpentMinor == b.AmountMinor:
			out = append(out, T(locale, msgAfterCatUsedUp, esc(catName)))
		case b.Percent >= b.AlertPercent:
			out = append(out, T(locale, msgAfterCatAlert, esc(catName), b.Percent, esc(money(locale, b.RemainingMinor, b.Currency))))
		}
	}
	if general != nil {
		switch r := general.RemainingMinor; {
		case r < 0:
			out = append(out, T(locale, msgAfterGeneralOver, esc(money(locale, -r, general.Currency))))
		case r == 0:
			out = append(out, T(locale, msgAfterGeneralUsedUp))
		case general.SafeToSpendTodayMinor != nil:
			out = append(out, T(locale, msgAfterSafe, esc(money(locale, *general.SafeToSpendTodayMinor, general.Currency))))
		}
	}
	return out, nil
}
