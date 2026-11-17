package bot

import (
	"context"
	"strings"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
)

// The bot answers everyone in their own language (users.locale, chosen in
// the app's settings or with /til); someone it does not know yet in the
// language of their Telegram app (Russian or Uzbek). In a group, a reply to
// a command is in the language of whoever wrote it; what the bot posts there
// on its own (digests, reports, budget alerts) is in the language of the
// household's acting owner, whose view it renders (Bot.notifyChat).
// Notifications to a person are rendered in that person's language (the
// outbox row carries it).

// senderKey keys the per-update memo of the sender lookup in a context.
type senderKey struct{}

type senderMemo struct {
	telegramID int64
	u          BotUser
	err        error
}

// sender looks the Telegram sender up once per update: it returns a context
// that carries the result (lookupUser and user reuse it, so the update does
// not query the user again) and the language to answer in.
func (c *Money) sender(ctx context.Context, from auth.TelegramUser) (context.Context, string) {
	if m := memo(ctx, from.ID); m != nil {
		return ctx, m.locale(from)
	}
	u, err := c.Data.User(ctx, from.ID)
	m := &senderMemo{telegramID: from.ID, u: u, err: err}
	return context.WithValue(ctx, senderKey{}, m), m.locale(from)
}

// memo is the update's lookup of telegramID, or nil.
func memo(ctx context.Context, telegramID int64) *senderMemo {
	if m, _ := ctx.Value(senderKey{}).(*senderMemo); m != nil && m.telegramID == telegramID {
		return m
	}
	return nil
}

// forgetSender drops the memo: the sender's row changed within the update
// (a new default household) and is read again.
func forgetSender(ctx context.Context) context.Context {
	return context.WithValue(ctx, senderKey{}, (*senderMemo)(nil))
}

func (m *senderMemo) locale(from auth.TelegramUser) string {
	return userLocale(m.u, m.err, from)
}

// userLocale is the language of a looked-up user: their own, else (unknown,
// lookup failed) their Telegram app's.
func userLocale(u BotUser, err error, from auth.TelegramUser) string {
	if err == nil && i18n.Valid(u.Locale) {
		return u.Locale
	}
	return i18n.FromTelegram(from.LanguageCode)
}

// lookupUser is Data.User, answered from the update's memo when it has one.
func (c *Money) lookupUser(ctx context.Context, telegramID int64) (BotUser, error) {
	if m := memo(ctx, telegramID); m != nil {
		return m.u, m.err
	}
	return c.Data.User(ctx, telegramID)
}

// senderLocale is the language to answer from in; without the ledger core
// (no user data) the Telegram app's language.
func (b *Bot) senderLocale(ctx context.Context, from *models.User) (context.Context, string) {
	if from == nil {
		return ctx, defaultLocale
	}
	if b.money == nil {
		return ctx, i18n.FromTelegram(from.LanguageCode)
	}
	return b.money.sender(ctx, telegramUser(from))
}

// ── /til ────────────────────────────────────────────────────────────────────

// Callback data of the language buttons: "lg:<locale>" (at most 10 bytes).
const cbLanguage = "lg:"

// localeNames are shown in their own language whatever the current one is,
// so a user who picked a language they cannot read still finds theirs.
var localeNames = map[string]string{i18n.UZ: "Oʻzbekcha", i18n.UZCyrl: "Ўзбекча", i18n.RU: "Русский"}

// languageReply is /til: the choice, the current language marked.
func languageReply(locale string) reply {
	var row []models.InlineKeyboardButton
	for _, l := range i18n.Locales {
		label := localeNames[l]
		if l == locale {
			label = "✅ " + label
		}
		row = append(row, models.InlineKeyboardButton{Text: label, CallbackData: cbLanguage + l})
	}
	return reply{Text: T(locale, msgLanguagePrompt), Markup: &models.InlineKeyboardMarkup{InlineKeyboard: [][]models.InlineKeyboardButton{row}}}
}

// languageCommand is /til for a registered user (anyone else is sent to
// register first, like every other command). It also sets the chat's
// command hints in the user's language.
func (c *Money) languageCommand(ctx context.Context, in Incoming, locale string) (reply, bool, error) {
	if _, rep, ok, err := c.user(ctx, in.From.ID, locale); !ok {
		return rep, true, err
	}
	rep := languageReply(locale)
	rep.Scope, rep.ScopeNow = c.hintsScope(ctx, in.From.ID), true
	return rep, true, nil
}

// hintsScope is the kind of command hints the user's private chat gets: a
// child's short list or the whole one.
func (c *Money) hintsScope(ctx context.Context, telegramID int64) cmdScope {
	if _, m, ok := c.quietMembership(ctx, telegramID); ok && m.Role == access.RoleChild {
		return scopeChild
	}
	return scopeAdult
}

// languageCallback saves the pressed language as the user's (the app uses it
// too) and answers in it. ok is false when data is not a language button.
func (c *Money) languageCallback(ctx context.Context, cb Callback) (callbackResult, bool, error) {
	chosen, found := strings.CutPrefix(cb.Data, cbLanguage)
	if !found {
		return callbackResult{}, false, nil
	}
	ctx, locale := c.sender(ctx, cb.From)
	if !i18n.Valid(chosen) {
		return callbackResult{Toast: T(locale, msgStaleButton)}, true, nil
	}
	u, rep, ok, err := c.user(ctx, cb.From.ID, locale)
	if !ok {
		return callbackResult{Toast: rep.Text}, true, err
	}
	if err := c.Data.SetLocale(ctx, u.ID, chosen); err != nil {
		return callbackResult{Toast: T(locale, msgInternalError)}, true, err
	}
	edit := languageReply(chosen)
	edit.Text = T(chosen, msgLanguageChanged)
	return callbackResult{Toast: T(chosen, msgLanguageToast), Edit: &edit,
		Scope: c.hintsScope(ctx, cb.From.ID), ScopeLocale: chosen}, true, nil
}
