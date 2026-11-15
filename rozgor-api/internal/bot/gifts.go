package bot

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/gift"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
)

// Gifts is the part of gift.Service the bot uses (5-bosqich): the gift
// ledger of one household, read as the user (store.WithUser inside).
type Gifts interface {
	List(ctx context.Context, userID, householdID int64, f gift.Filter) (gift.Page, error)
}

const (
	maxGiftMatches = 5  // people shown by /toyona
	maxGiftLookups = 20 // name matches looked at (one query each)
	giftRecent     = 3  // their last records
	maxGiftQuery   = 60
)

const (
	sysCelebration = "celebration"
	sysGifts       = "gifts"
)

// giftCategory: the expense categories whose entries are probably a gift
// worth noting in the gift ledger.
func giftCategory(c ledger.Category) bool {
	return c.Kind == ledger.TypeExpense && c.SystemKey != nil && (*c.SystemKey == sysCelebration || *c.SystemKey == sysGifts)
}

// commandArg is the text after "/cmd" or "/cmd@bot", trimmed.
func commandArg(text string) string {
	_, rest, _ := strings.Cut(strings.TrimSpace(text), " ")
	return strings.TrimSpace(rest)
}

// giftsCommand handles "/toyona <name>": the people of the gift ledger whose
// name matches (Uzbek spelling variants and scripts folded), with what was
// given each way per currency and their last records. Without a name: how
// to use it, and the gift ledger in the app.
func (c *Money) giftsCommand(ctx context.Context, in Incoming, locale string) (reply, bool, error) {
	query := commandArg(in.Text)
	return c.report(ctx, in, locale, func(ctx context.Context, u BotUser, m Membership, locale string) (reply, error) {
		return c.giftsReport(ctx, u, m, query, locale)
	})
}

func (c *Money) giftsReport(ctx context.Context, u BotUser, m Membership, query, locale string) (reply, error) {
	canWrite := (access.Membership{Role: m.Role}).Can(access.WriteTransactions)
	ledgerRow := webRow(T(locale, msgBtnGiftLedger), c.AppURL, "/gifts")
	newRow := func() []models.InlineKeyboardButton {
		if !canWrite {
			return nil
		}
		return webRow(T(locale, msgBtnGiftNew), c.AppURL, "/gifts/new")
	}
	if query == "" {
		return reply{Text: T(locale, msgGiftsUsage), Markup: keyboard(ledgerRow)}, nil
	}
	query = clip(query, maxGiftQuery)
	needle := quickentry.Normalize(query)
	if needle == "" {
		return reply{Text: T(locale, msgGiftsUsage), Markup: keyboard(ledgerRow)}, nil
	}
	cps, err := c.Ledger.ListCounterparties(ctx, u.ID, m.HouseholdID, true)
	if err != nil {
		return reply{}, err
	}
	var matches []ledger.Counterparty
	for _, cp := range cps {
		if strings.Contains(quickentry.Normalize(cp.Name), needle) {
			matches = append(matches, cp)
		}
	}
	// Exact names first, then active before archived, then by name.
	slices.SortStableFunc(matches, func(a, b ledger.Counterparty) int {
		ea, eb := quickentry.Normalize(a.Name) == needle, quickentry.Normalize(b.Name) == needle
		switch {
		case ea != eb && ea:
			return -1
		case ea != eb:
			return 1
		case a.Archived != b.Archived && !a.Archived:
			return -1
		case a.Archived != b.Archived:
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	now := c.now().In(location(m.Timezone))
	var lines []string
	var rows [][]models.InlineKeyboardButton
	shown, more := 0, false
	for i, cp := range matches {
		if i == maxGiftLookups {
			break
		}
		page, err := c.Gifts.List(ctx, u.ID, m.HouseholdID, gift.Filter{CounterpartyID: &cp.ID, Limit: giftRecent})
		if err != nil {
			return reply{}, err
		}
		if len(page.Items) == 0 {
			continue // a debt counterparty with no gifts
		}
		if shown == maxGiftMatches {
			more = true
			break
		}
		shown++
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, giftPerson(locale, cp, page, m.BaseCurrency, now)...)
		row := webRow(clip(cp.Name, 40), c.AppURL, "/gifts/people/"+strconv.FormatInt(cp.ID, 10))
		if canWrite {
			if b, ok := webButton(T(locale, msgBtnGiftAdd), c.AppURL, "/gifts/new?counterpartyId="+strconv.FormatInt(cp.ID, 10)); ok {
				row = append(row, b)
			}
		}
		rows = append(rows, row)
	}
	if shown == 0 {
		return reply{Text: T(locale, msgGiftsNone, esc(query)), HTML: true, Markup: keyboard(ledgerRow, newRow())}, nil
	}
	if more {
		lines = append(lines, "", T(locale, msgGiftsMore))
	}
	rows = append(rows, ledgerRow)
	return reply{Text: capText(strings.Join(lines, "\n")), HTML: true, Markup: keyboard(rows...)}, nil
}

// giftPerson: the name, the totals each way per currency (base currency
// first, never added across currencies) and the last records.
func giftPerson(locale string, cp ledger.Counterparty, page gift.Page, base string, now time.Time) []string {
	totals := slices.Clone(page.Totals)
	slices.SortStableFunc(totals, func(a, b gift.Total) int { return currencyOrder(base)(a.Currency, b.Currency) })
	var given, received []string
	for _, t := range totals {
		if t.GivenMinor != 0 {
			given = append(given, esc(money(locale, t.GivenMinor, t.Currency)))
		}
		if t.ReceivedMinor != 0 {
			received = append(received, esc(money(locale, t.ReceivedMinor, t.Currency)))
		}
	}
	side := func(parts []string) string {
		if len(parts) == 0 {
			return T(locale, msgGiftsZero)
		}
		return "<b>" + strings.Join(parts, " · ") + "</b>"
	}
	lines := []string{
		T(locale, msgGiftsPerson, esc(cp.Name)),
		T(locale, msgGiftsWeGave, side(given)),
		T(locale, msgGiftsTheyGave, side(received)),
		T(locale, msgGiftsLast),
	}
	for _, g := range page.Items {
		when := dateLabel(locale, g.OccurredOn.Time, now)
		if g.Occasion != "" {
			when += " · " + esc(clip(g.Occasion, 60))
		}
		key := msgGiftLineGiven
		if g.Direction == gift.Received {
			key = msgGiftLineReceived
		}
		lines = append(lines, T(locale, key, when, esc(money(locale, g.AmountMinor, g.Currency))))
	}
	return lines
}
