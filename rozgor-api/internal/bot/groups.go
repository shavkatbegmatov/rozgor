package bot

import (
	"context"
	"errors"
	"html"
	"strconv"
	"strings"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
)

// Groups (4-bosqich). A Telegram group can be linked to one household; it
// then receives the weekly digest, the monthly report and budget alerts.
// In a group the bot answers a few commands and stays silent otherwise:
//
//	/ulash, /start ulash  link the group (an owner of a household)
//	/uzish                unlink it (an owner of the linked household)
//	/hisobot, /byudjet    this month's totals / budgets (members of the
//	                      linked household who may read the ledger)
//	/yil [year]           «Yil yakuni» of this year or another (the same
//	                      members; household level — year.go)
//	/xarid [titles]       the shopping list, its titles put on it first (the
//	                      same members; adding and marking need a role that
//	                      writes — shopping.go)
//	/yordam               what the bot does here (registered users)
//	/sirli                refused: a secret expense only in the private chat
//
// Nothing is ever recorded from a group (the shopping list is marked there,
// its purchase recorded in the private chat), ordinary messages get no reply and
// people who are not members of the linked household get no data. Every
// read runs as the sender through the services (RLS and roles apply).
//
// What a group sees is household-level: totals, categories, budgets (and in
// the monthly report what it lists: who spent how much, goals, open debts
// as totals). Never accounts and balances, single transactions, notes,
// counterparties or family debts between members.

// GroupLinkPayload is the deep-link payload the web app uses
// (t.me/<bot>?startgroup=ulash): Telegram then sends "/start ulash" in the group.
const GroupLinkPayload = "ulash"

// Callback data of the household choice when linking a group:
//
//	"gl:<household>"  link the pressed message's group to this household
//
// At most 3 + 19 bytes. The group is the chat of the pressed message (from
// Telegram, not from the data); the household is resolved as the presser.
const cbGroupLink = "gl:"

// GroupIncoming is a group message, reduced to what the core needs.
type GroupIncoming struct {
	ChatID      int64
	ChatTitle   string
	MessageID   int
	From        auth.TelegramUser
	Text        string
	BotUsername string // the bot's own username: "/cmd@other_bot" is not ours
}

// parseGroupCommand splits "/name[@bot] [arg]" (the argument may also start
// on the next line). ok is false for a text that is not a command or a
// command addressed to another bot.
func parseGroupCommand(text, botUsername string) (name, arg string, ok bool) {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "/") {
		return "", "", false
	}
	cmd, rest := cutCommand(text)
	name, target, addressed := strings.Cut(cmd[1:], "@")
	if addressed && (botUsername == "" || !strings.EqualFold(target, botUsername)) {
		return "", "", false
	}
	return strings.ToLower(name), rest, name != ""
}

// Group handles a message in a group or supergroup. ok is false when the
// bot stays silent.
func (c *Money) Group(ctx context.Context, in GroupIncoming) (reply, bool, error) {
	if c.Planning == nil {
		return reply{}, false, nil
	}
	cmd, arg, ok := parseGroupCommand(in.Text, in.BotUsername)
	if !ok {
		return reply{}, false, nil
	}
	if cmd == "start" {
		cmd = "yordam"
		if arg == GroupLinkPayload {
			cmd = "ulash"
		}
	}
	switch cmd {
	case "ulash", "uzish", "hisobot", "byudjet", "yil", "year", "yordam", "help", "sirli", "secret":
	case "xarid", "shopping":
		if c.Shopping == nil {
			return reply{}, false, nil
		}
	default:
		return reply{}, false, nil
	}
	if !c.Limit.Allow(in.From.ID) {
		return reply{}, false, nil
	}
	// A reply in a group is in the language of whoever asked (locale.go).
	u, err := c.lookupUser(ctx, in.From.ID)
	locale := userLocale(u, err, in.From)
	switch {
	case errors.Is(err, ErrUnknownUser):
		if cmd == "ulash" {
			return reply{Text: T(locale, msgGroupUnknownUser), ReplyTo: in.MessageID}, true, nil
		}
		return reply{}, false, nil
	case err != nil:
		return reply{}, false, err
	case u.Blocked:
		return reply{}, false, nil
	}
	var rep reply
	switch cmd {
	case "ulash":
		rep, err = c.groupLink(ctx, u, in, locale)
	case "uzish":
		rep, err = c.groupUnlink(ctx, u, in, locale)
	case "yordam", "help":
		rep = reply{Text: T(locale, msgGroupHelp), HTML: true}
	case "sirli", "secret":
		// A secret is written only in the private chat: nothing is parsed
		// or recorded from a group (whose members just read the message).
		rep = reply{Text: T(locale, msgSecretGroup)}
	case "xarid", "shopping":
		var silent bool
		rep, silent, err = c.groupShopping(ctx, u, in, arg, locale)
		if silent {
			return reply{}, false, err
		}
	default:
		var silent bool
		rep, silent, err = c.groupRead(ctx, u, in, cmd, arg, locale)
		if silent {
			return reply{}, false, err
		}
	}
	if err != nil {
		text, known := ledgerErrorText(locale, err)
		if !known {
			return reply{Text: text, ReplyTo: in.MessageID}, true, err
		}
		rep, err = reply{Text: text}, nil
	}
	rep.ReplyTo = in.MessageID
	return rep, true, nil
}

// groupWelcome is what the bot says when it is added to a group (in the
// language of whoever added it).
func groupWelcome(locale string) reply {
	return reply{Text: T(locale, msgGroupWelcome), HTML: true}
}

func owned(hs []Membership) []Membership {
	var out []Membership
	for _, h := range hs {
		if (access.Membership{Role: h.Role}).Can(access.ManageHousehold) {
			out = append(out, h)
		}
	}
	return out
}

func findMembership(hs []Membership, hh int64) (Membership, bool) {
	for _, h := range hs {
		if h.HouseholdID == hh {
			return h, true
		}
	}
	return Membership{}, false
}

// groupLink (/ulash): link the group to the sender's household; asked which
// one when they own several.
func (c *Money) groupLink(ctx context.Context, u BotUser, in GroupIncoming, locale string) (reply, error) {
	hs, err := c.Data.Households(ctx, u.ID)
	if err != nil {
		return reply{}, err
	}
	mine := owned(hs)
	if hh, linked, err := c.Planning.ChatHousehold(ctx, u.ID, in.ChatID); err != nil {
		return reply{}, err
	} else if linked {
		m, _ := findMembership(hs, hh)
		if _, isOwner := findMembership(mine, hh); isOwner {
			// The same pair again: only the title is refreshed.
			if _, err := c.Planning.LinkChat(ctx, u.ID, hh, in.ChatID, in.ChatTitle); err != nil {
				return reply{}, err
			}
			return reply{Text: T(locale, msgGroupAlreadyLinked, esc(m.HouseholdName)), HTML: true}, nil
		}
		return reply{Text: T(locale, msgGroupLinkedOther, esc(m.HouseholdName)), HTML: true}, nil
	}
	switch len(mine) {
	case 0:
		return reply{Text: T(locale, msgGroupNotOwner)}, nil
	case 1:
		rep, _, err := c.linkTo(ctx, u, mine[0], in.ChatID, in.ChatTitle, locale)
		return rep, err
	}
	var rows [][]models.InlineKeyboardButton
	for _, h := range mine {
		rows = append(rows, []models.InlineKeyboardButton{{
			Text: clip(h.HouseholdName, 60), CallbackData: cbGroupLink + strconv.FormatInt(h.HouseholdID, 10),
		}})
	}
	return reply{Text: T(locale, msgGroupChoose), Markup: &models.InlineKeyboardMarkup{InlineKeyboard: rows}}, nil
}

// linkTo links chatID to m's household as u and explains the outcome.
func (c *Money) linkTo(ctx context.Context, u BotUser, m Membership, chatID int64, title, locale string) (reply, bool, error) {
	_, err := c.Planning.LinkChat(ctx, u.ID, m.HouseholdID, chatID, title)
	name := esc(m.HouseholdName)
	switch {
	case err == nil:
		return reply{Text: T(locale, msgGroupLinked, name), HTML: true}, true, nil
	case errors.Is(err, planning.ErrHouseholdHasChat):
		return reply{Text: T(locale, msgGroupHouseholdHasChat, name), HTML: true}, false, nil
	case errors.Is(err, planning.ErrChatLinkedElsewhere):
		return reply{Text: T(locale, msgGroupLinkedElsewhere)}, false, nil
	case errors.Is(err, access.ErrForbidden), errors.Is(err, access.ErrNotFound):
		return reply{Text: T(locale, msgGroupNotOwner)}, false, nil
	}
	return reply{}, false, err
}

// groupUnlink (/uzish): an owner of the linked household unlinks the group.
func (c *Money) groupUnlink(ctx context.Context, u BotUser, in GroupIncoming, locale string) (reply, error) {
	hh, linked, err := c.Planning.ChatHousehold(ctx, u.ID, in.ChatID)
	if err != nil {
		return reply{}, err
	}
	if !linked {
		return reply{Text: T(locale, msgGroupNotLinkedYours)}, nil
	}
	hs, err := c.Data.Households(ctx, u.ID)
	if err != nil {
		return reply{}, err
	}
	m, ok := findMembership(hs, hh)
	if !ok {
		return reply{Text: T(locale, msgGroupNotLinkedYours)}, nil
	}
	if !(access.Membership{Role: m.Role}).Can(access.ManageHousehold) {
		return reply{Text: T(locale, msgGroupUnlinkNotOwner, esc(m.HouseholdName)), HTML: true}, nil
	}
	if err := c.Planning.UnlinkChat(ctx, u.ID, hh); err != nil {
		if errors.Is(err, access.ErrNotFound) {
			return reply{Text: T(locale, msgGroupNotLinkedYours)}, nil
		}
		return reply{}, err
	}
	return reply{Text: T(locale, msgGroupUnlinked, esc(m.HouseholdName)), HTML: true}, nil
}

// groupRead answers /hisobot, /byudjet and /yil (arg: its year) for a
// member of the linked household whose role reads the ledger; silent for
// everyone else.
func (c *Money) groupRead(ctx context.Context, u BotUser, in GroupIncoming, cmd, arg, locale string) (reply, bool, error) {
	hh, linked, err := c.Planning.ChatHousehold(ctx, u.ID, in.ChatID)
	if err != nil || !linked {
		return reply{}, true, err
	}
	hs, err := c.Data.Households(ctx, u.ID)
	if err != nil {
		return reply{}, true, err
	}
	m, ok := findMembership(hs, hh)
	if !ok || !(access.Membership{Role: m.Role}).Can(access.ReadLedger) {
		return reply{}, true, nil
	}
	var rep reply
	switch cmd {
	case "byudjet":
		rep, err = c.budgets(ctx, u, m, locale)
	case "yil", "year":
		rep, err = c.yearReply(ctx, u.ID, m, arg, true, locale)
	default:
		rep, err = c.groupMonth(ctx, u, m, locale)
	}
	rep.Markup = nil // no web_app buttons in groups
	return rep, false, err
}

// groupMonth (/hisobot in a group): this month so far — totals per currency,
// the top categories and the budgets. Household level only.
func (c *Money) groupMonth(ctx context.Context, u BotUser, m Membership, locale string) (reply, error) {
	now := c.now().In(location(m.Timezone))
	from, to := monthBounds(now)
	d, err := c.Planning.Digest(ctx, u.ID, m.HouseholdID, from, to)
	if err != nil {
		return reply{}, err
	}
	period := dateLabel(locale, now, now)
	if now.Day() > 1 {
		period = T(locale, msgMonthPeriod, now.Day(), monthAfterDay(locale, now.Month()))
	}
	head := []string{T(locale, msgMonthTitle, period, esc(m.HouseholdName)), ""}
	exp, inc := digestTotals(d)
	totals := totalLines(locale, exp, inc, m.BaseCurrency)
	if len(totals) == 0 {
		return reply{Text: strings.Join(append(head, T(locale, msgMonthEmpty)), "\n"), HTML: true}, nil
	}
	head = append(head, totals...)
	head = append(head, topLines(locale, d, exp, m.BaseCurrency)...)
	names, budgets, err := c.digestBudgets(ctx, u.ID, m, d)
	if err != nil {
		return reply{}, err
	}
	entries := budgetProgressLines(locale, budgets, names)
	text := fitLines(budgetsMaxLines, func(k int) []string {
		lines := append([]string(nil), head...)
		if len(entries) > 0 {
			lines = append(lines, "", T(locale, msgDigestBudgets, monthName(locale, now.Month())))
			lines = cappedLines(lines, entries, k, func(n int) string { return T(locale, msgMoreBudgets, n) })
		}
		return lines
	})
	return reply{Text: text, HTML: true}, nil
}

// GroupCallback is a button press in a group.
type GroupCallback struct {
	From      auth.TelegramUser
	Data      string
	ChatID    int64 // the pressed message's chat (a group)
	ChatTitle string
}

// parseGroupLink parses "gl:<household>" strictly.
func parseGroupLink(data string) (int64, bool) {
	rest, found := strings.CutPrefix(data, cbGroupLink)
	if !found || len(data) > maxCallbackData || rest == "" || len(rest) > 19 || strings.Trim(rest, "0123456789") != "" {
		return 0, false
	}
	id, err := strconv.ParseInt(rest, 10, 64)
	return id, err == nil && id > 0
}

// GroupCallback handles a press in a group: the household choice of /ulash
// and the shopping list's marks (shoppingGroupPress). Anything else is
// answered as stale and changes nothing (ledger buttons are never shown in
// groups). ok is always true for a group press.
func (c *Money) GroupCallback(ctx context.Context, cb GroupCallback) (callbackResult, error) {
	u, err := c.lookupUser(ctx, cb.From.ID)
	locale := userLocale(u, err, cb.From)
	if a, known, valid := parseAction(cb.Data); known && isShoppingOp(a.op) {
		return c.shoppingGroupPress(ctx, u, err, cb, a, valid, locale)
	}
	hh, valid := parseGroupLink(cb.Data)
	if !valid || c.Planning == nil {
		return callbackResult{Toast: T(locale, msgStaleButton)}, nil
	}
	switch {
	case errors.Is(err, ErrUnknownUser):
		return callbackResult{Toast: T(locale, msgGroupNotOwner)}, nil
	case err != nil:
		return callbackResult{Toast: T(locale, msgInternalError)}, err
	case u.Blocked:
		return callbackResult{Toast: T(locale, msgUserBlocked)}, nil
	}
	hs, err := c.Data.Households(ctx, u.ID)
	if err != nil {
		return callbackResult{Toast: T(locale, msgInternalError)}, err
	}
	m, ok := findMembership(owned(hs), hh)
	if !ok {
		// Not an owner of that household (or a crafted id): nothing changes.
		return callbackResult{Toast: T(locale, msgGroupNotOwner)}, nil
	}
	rep, linked, err := c.linkTo(ctx, u, m, cb.ChatID, cb.ChatTitle, locale)
	if err != nil {
		return callbackResult{Toast: T(locale, msgInternalError)}, err
	}
	if !linked {
		return callbackResult{Toast: clip(html.UnescapeString(rep.Text), 200)}, nil // the choice stays for another owner
	}
	return callbackResult{Toast: T(locale, msgGroupLinkToast), Edit: &rep}, nil
}
