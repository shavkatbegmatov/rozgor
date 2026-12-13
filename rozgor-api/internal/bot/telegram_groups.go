package bot

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
)

func isGroup(t models.ChatType) bool {
	return t == models.ChatTypeGroup || t == models.ChatTypeSupergroup
}

// groupsEnabled: the planning features and the system-path group operations.
func (b *Bot) groupsEnabled() bool {
	return b.money != nil && b.money.Planning != nil && b.svc.Chats != nil
}

// onGroupMessage: service messages keep the link correct (a group upgraded
// to a supergroup gets a new id; the bot left); commands go to the core,
// which answers a few of them; everything else is ignored.
func (b *Bot) onGroupMessage(ctx context.Context, m *models.Message) {
	if !b.groupsEnabled() {
		return
	}
	switch {
	case m.MigrateToChatID != 0: // in the old group
		b.moveChat(ctx, m.Chat.ID, m.MigrateToChatID)
		return
	case m.MigrateFromChatID != 0: // in the new supergroup
		b.moveChat(ctx, m.MigrateFromChatID, m.Chat.ID)
		return
	case m.LeftChatMember != nil && m.LeftChatMember.IsBot && b.isMe(m.LeftChatMember):
		b.forgetChat(ctx, m.Chat.ID)
		return
	case m.From == nil || m.From.IsBot:
		return
	}
	rep, ok, err := b.money.Group(ctx, GroupIncoming{
		ChatID: m.Chat.ID, ChatTitle: m.Chat.Title, MessageID: m.ID,
		From: telegramUser(m.From), Text: m.Text, BotUsername: b.Username(),
	})
	if err != nil {
		b.log.Error("bot group command failed", "error", err)
	}
	if ok {
		b.sendGroup(ctx, m.Chat.ID, rep)
	}
}

func (b *Bot) isMe(u *models.User) bool {
	name := b.Username()
	return name != "" && strings.EqualFold(u.Username, name)
}

// onMyChatMember: the bot was added to a group (greet it) or removed from it
// (forget the link).
func (b *Bot) onMyChatMember(ctx context.Context, u *models.ChatMemberUpdated) {
	if !b.groupsEnabled() {
		return
	}
	gone := func(t models.ChatMemberType) bool {
		return t == models.ChatMemberTypeLeft || t == models.ChatMemberTypeBanned
	}
	switch {
	case gone(u.NewChatMember.Type):
		b.forgetChat(ctx, u.Chat.ID)
	case gone(u.OldChatMember.Type):
		_, locale := b.senderLocale(ctx, &u.From) // in the language of whoever added the bot
		b.sendGroup(ctx, u.Chat.ID, groupWelcome(locale))
	}
}

func (b *Bot) forgetChat(ctx context.Context, chatID int64) {
	if ok, err := b.svc.Chats.ForgetChat(ctx, chatID); err != nil {
		b.log.Error("forget telegram group failed", "error", err)
	} else if ok {
		b.log.Info("telegram group unlinked: the bot left it", "chat_id", chatID)
	}
}

func (b *Bot) moveChat(ctx context.Context, oldID, newID int64) {
	if ok, err := b.svc.Chats.MoveChat(ctx, oldID, newID); err != nil {
		b.log.Error("move telegram group failed", "error", err)
	} else if ok {
		b.log.Info("telegram group moved to a supergroup", "old_chat_id", oldID, "new_chat_id", newID)
	}
}

// sendGroup sends a reply to a group; a reply that can never be delivered
// (the bot was removed, the group moved) updates the link like a
// notification would.
func (b *Bot) sendGroup(ctx context.Context, chatID int64, rep reply) {
	rep.Markup = groupMarkup(rep.Markup)
	err := b.sendText(ctx, chatID, rep)
	if err := b.chatOutcome(ctx, 0, chatID, err, func(newID int64) error { return b.sendText(ctx, newID, rep) }); err != nil {
		b.log.Warn("telegram group sendMessage failed", "error", err)
	}
}

// groupMarkup keeps only callback buttons: Telegram refuses web_app buttons
// outside private chats.
func groupMarkup(m *models.InlineKeyboardMarkup) *models.InlineKeyboardMarkup {
	if m == nil {
		return nil
	}
	var rows [][]models.InlineKeyboardButton
	for _, row := range m.InlineKeyboard {
		var keep []models.InlineKeyboardButton
		for _, btn := range row {
			if btn.WebApp == nil {
				keep = append(keep, btn)
			}
		}
		if len(keep) > 0 {
			rows = append(rows, keep)
		}
	}
	if len(rows) == 0 {
		return nil
	}
	return &models.InlineKeyboardMarkup{InlineKeyboard: rows}
}

// sendText is sendMessage for rep, returning Telegram's error.
func (b *Bot) sendText(ctx context.Context, chatID int64, rep reply) error {
	params := &tgbot.SendMessageParams{ChatID: chatID, Text: rep.Text}
	if rep.Markup != nil {
		params.ReplyMarkup = rep.Markup
	}
	if rep.HTML {
		params.ParseMode = models.ParseModeHTML
	}
	if rep.ReplyTo > 0 {
		params.ReplyParameters = &models.ReplyParameters{MessageID: rep.ReplyTo, AllowSendingWithoutReply: true}
	}
	_, err := b.api.SendMessage(ctx, params)
	return err
}

// onGroupCallback handles a press in a group: the /ulash household choice
// and the shopping list's marks; any other data changes nothing there.
func (b *Bot) onGroupCallback(ctx context.Context, cq *models.CallbackQuery, msg *models.Message) {
	var res callbackResult
	if b.groupsEnabled() && isGroup(msg.Chat.Type) {
		var err error
		res, err = b.money.GroupCallback(ctx, GroupCallback{
			From: telegramUser(&cq.From), Data: cq.Data, ChatID: msg.Chat.ID, ChatTitle: msg.Chat.Title,
		})
		if err != nil {
			b.log.Error("bot group callback failed", "error", err)
		}
	} else {
		_, locale := b.senderLocale(ctx, &cq.From)
		res.Toast = T(locale, msgStaleButton)
	}
	if _, err := b.api.AnswerCallbackQuery(ctx, &tgbot.AnswerCallbackQueryParams{CallbackQueryID: cq.ID, Text: clip(res.Toast, 200)}); err != nil {
		b.log.Warn("telegram answerCallbackQuery failed", "error", err)
	}
	if res.Edit == nil {
		return
	}
	params := &tgbot.EditMessageTextParams{ChatID: msg.Chat.ID, MessageID: msg.ID, Text: res.Edit.Text}
	if res.Edit.HTML {
		params.ParseMode = models.ParseModeHTML
	}
	if markup := groupMarkup(res.Edit.Markup); markup != nil {
		params.ReplyMarkup = markup // the list keeps its buttons
	}
	if _, err := b.api.EditMessageText(ctx, params); err != nil {
		b.log.Warn("telegram editMessageText failed", "error", err)
	}
}

// Telegram descriptions (400) that mean the group itself is gone for the bot.
var chatGoneMarks = []string{
	"chat not found", "group chat was deactivated", "group chat was upgraded",
	"chat was deleted", "bot is not a member", "bot was kicked",
}

// chatOutcome maps a send to a group onto what it means for the link:
//
//   - the group was upgraded to a supergroup (Telegram returns the new id):
//     the link moves, and the message is sent once more, there (resend) —
//     only if the new chat is now linked to the household the message is
//     about (householdID; 0: the household the old chat was linked to). A
//     new id already linked to another household (the move conflicted) or
//     linked to none gets nothing: the error is notify.ErrRecipientGone;
//   - the bot was removed or the group no longer exists: the link is
//     dropped (the group is unlinked) and the error is
//     notify.ErrRecipientGone;
//   - any other 400 or 403 is permanent; the rest may pass later.
//
// Otherwise the result is deliveryError's classification.
func (b *Bot) chatOutcome(ctx context.Context, householdID, chatID int64, err error, resend func(newID int64) error) error {
	if err == nil {
		return nil
	}
	var mig *tgbot.MigrateError
	if errors.As(err, &mig) && mig.MigrateToChatID != 0 {
		newID := int64(mig.MigrateToChatID)
		if householdID == 0 {
			hh, ok, lerr := b.svc.Chats.LinkedHousehold(ctx, chatID)
			if lerr != nil {
				return lerr
			}
			if ok {
				householdID = hh
			}
		}
		b.moveChat(ctx, chatID, newID)
		now, ok, lerr := b.svc.Chats.LinkedHousehold(ctx, newID)
		if lerr != nil {
			return lerr // retried: the check runs again
		}
		if !ok || householdID == 0 || now != householdID {
			return fmt.Errorf("bot: group %d moved to %d, which is not the household's: %w: %w", chatID, newID, notify.ErrRecipientGone, err)
		}
		err2 := resend(newID)
		if errors.As(err2, &mig) {
			// Moved twice: give up.
			return fmt.Errorf("%w: %w", notify.ErrRecipientGone, errors.Join(tgbot.ErrorBadRequest, err2))
		}
		return b.chatOutcome(ctx, householdID, newID, err2, func(int64) error { return err2 })
	}
	if errors.Is(err, tgbot.ErrorForbidden) || (errors.Is(err, tgbot.ErrorBadRequest) && chatGone(err)) {
		b.forgetChat(ctx, chatID)
		return fmt.Errorf("%w: %w", notify.ErrRecipientGone, err)
	}
	return deliveryError(err)
}

func chatGone(err error) bool {
	s := strings.ToLower(err.Error())
	for _, m := range chatGoneMarks {
		if strings.Contains(s, m) {
			return true
		}
	}
	return false
}
