package bot

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// debtsMaxLines bounds each /qarz group; the whole text is also kept within
// one Telegram message (fitLines).
const debtsMaxLines = 25

// debts (/qarz): the household's open debts with a non-zero balance in three
// groups — owed to us, we owe (external, with totals per currency) and
// within the family (each pair from the reader's side). Due dates are shown,
// overdue ones marked.
func (c *Money) debts(ctx context.Context, u BotUser, m Membership, locale string) (reply, error) {
	list, err := c.Ledger.ListDebts(ctx, u.ID, m.HouseholdID, ledger.DebtStateOpen)
	if err != nil {
		return reply{}, err
	}
	cps, err := c.Ledger.ListCounterparties(ctx, u.ID, m.HouseholdID, true)
	if err != nil {
		return reply{}, err
	}
	cpName := map[int64]string{}
	for _, cp := range cps {
		cpName[cp.ID] = cp.Name
	}
	now := c.now().In(location(m.Timezone))
	y, mo, d := now.Date()
	today := time.Date(y, mo, d, 0, 0, 0, 0, time.UTC)

	var lent, borrowed, internal []ledger.Debt
	for _, d := range list {
		switch {
		case d.BalanceMinor == 0:
		case d.Kind == ledger.DebtInternal:
			internal = append(internal, d)
		case d.Direction != nil && *d.Direction == ledger.DebtBorrowed:
			borrowed = append(borrowed, d)
		default:
			lent = append(lent, d)
		}
	}
	title := T(locale, msgDebtsTitle, esc(m.HouseholdName))
	if len(lent)+len(borrowed)+len(internal) == 0 {
		return reply{Text: title + "\n\n" + T(locale, msgDebtsEmpty), HTML: true, Markup: appButton(locale, c.AppURL)}, nil
	}
	slices.SortStableFunc(lent, byDue)
	slices.SortStableFunc(borrowed, byDue)
	var names map[int64]string
	if len(internal) > 0 {
		if names, err = c.Data.Members(ctx, u.ID, m.HouseholdID); err != nil {
			return reply{}, err
		}
		// The reader's own pairs first.
		slices.SortStableFunc(internal, func(a, b ledger.Debt) int {
			return cmp.Compare(boolRank(!involves(a, m.MemberID)), boolRank(!involves(b, m.MemberID)))
		})
	}
	// Each entry line is rendered once; fitLines only chooses how many show.
	lentLines := make([]string, len(lent))
	for i, d := range lent {
		lentLines[i] = externalLine(locale, d, cpName, today, now)
	}
	borrowedLines := make([]string, len(borrowed))
	for i, d := range borrowed {
		borrowedLines[i] = externalLine(locale, d, cpName, today, now)
	}
	familyLines := make([]string, len(internal))
	for i, d := range internal {
		familyLines[i] = familyLine(locale, d, names, m.MemberID, listFamilyKeys)
	}
	total := func(ds []ledger.Debt) string {
		totals := map[string]int64{}
		for _, d := range ds {
			totals[d.Currency] += d.BalanceMinor
		}
		return T(locale, msgDebtsTotal, amountsLine(locale, totals, m.BaseCurrency))
	}
	lentTotal, borrowedTotal := total(lent), total(borrowed)
	text := fitLines(debtsMaxLines, func(k int) []string {
		lines := []string{title}
		group := func(head string, entries []string, totalLine string) {
			if len(entries) == 0 {
				return
			}
			lines = append(lines, "", T(locale, head))
			lines = appendCapped(lines, locale, entries, k)
			if totalLine != "" {
				lines = append(lines, totalLine)
			}
		}
		group(msgDebtsOwedToUs, lentLines, lentTotal)
		group(msgDebtsWeOwe, borrowedLines, borrowedTotal)
		group(msgDebtsFamily, familyLines, "")
		return lines
	})
	return reply{Text: text, HTML: true}, nil
}

// appendCapped appends at most k of entries and, when some are left out, a
// "… va yana N ta yozuv" line.
func appendCapped(lines []string, locale string, entries []string, k int) []string {
	if len(entries) <= k {
		return append(lines, entries...)
	}
	lines = append(lines, entries[:k]...)
	return append(lines, T(locale, msgMoreEntries, strconv.Itoa(len(entries)-k)))
}

func boolRank(b bool) int {
	if b {
		return 1
	}
	return 0
}

func involves(d ledger.Debt, member int64) bool {
	return (d.MemberAID != nil && *d.MemberAID == member) || (d.MemberBID != nil && *d.MemberBID == member)
}

// byDue orders by due date (earliest, so overdue, first; none last), then id.
func byDue(a, b ledger.Debt) int {
	switch {
	case a.DueOn == nil && b.DueOn == nil:
		return cmp.Compare(a.ID, b.ID)
	case a.DueOn == nil:
		return 1
	case b.DueOn == nil:
		return -1
	}
	if c := strings.Compare(*a.DueOn, *b.DueOn); c != 0 {
		return c
	}
	return cmp.Compare(a.ID, b.ID)
}

// externalLine: "• Akmal (Telefon): 300 000 soʻm · muddat 20-noyabr".
func externalLine(locale string, d ledger.Debt, cpName map[int64]string, today, now time.Time) string {
	name := ""
	if d.CounterpartyID != nil {
		name = cpName[*d.CounterpartyID]
	}
	line := T(locale, msgDebtLine, counterpartyLabel(locale, name, d.Title), esc(money(locale, d.BalanceMinor, d.Currency)))
	if d.DueOn != nil {
		if due, ok := parseDate(*d.DueOn); ok {
			label := dateLabel(locale, due, now)
			switch {
			case due.Before(today):
				line += " · " + T(locale, msgDebtOverdue, label)
			case due.Equal(today):
				line += " · " + T(locale, msgDebtDueToday)
			default:
				line += " · " + T(locale, msgDebtDue, label)
			}
		}
	}
	if d.PlanAmountMinor != nil && d.PlanDay != nil {
		line += " · " + T(locale, msgDebtPlan, esc(money(locale, *d.PlanAmountMinor, d.Currency)), *d.PlanDay)
	}
	return line
}
