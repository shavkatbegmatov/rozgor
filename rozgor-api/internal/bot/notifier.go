package bot

import (
	"context"
	"errors"
	"fmt"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
)

var (
	_ notify.Notifier       = (*Bot)(nil)
	_ ledger.DraftDeliverer = (*Bot)(nil)
)

// DeliverBankDraft implements ledger.DraftDeliverer: pushes an interactive
// draft (Saqlash / Toifa / Hisob / Bekor qilish) to the user's private chat
// when a bank notification arrives via POST /api/v1/ingest/bank.
func (b *Bot) DeliverBankDraft(ctx context.Context, telegramID, userID, householdID int64, locale string, d ledger.BankDraft) (bool, error) {
	if !b.Enabled() || b.money.Smart == nil || b.money.Drafts == nil || telegramID == 0 {
		return false, nil
	}
	rep, ok, err := b.money.PushedBankDraft(ctx, telegramID, userID, householdID, locale, d)
	if err != nil || !ok {
		return false, err
	}
	if err := b.sendText(ctx, telegramID, rep); err != nil {
		return false, err
	}
	return true, nil
}

// Enabled implements notify.Notifier: delivery starts once Run has resolved
// the bot's identity (Telegram is reachable and the token works), and needs
// the ledger features that render the messages.
func (b *Bot) Enabled() bool {
	return b != nil && b.money != nil && b.ready.Load()
}

// Notify implements notify.Notifier: it renders n for its recipient (Money.
// Notice, as that user) and sends it to their private chat. A notification
// that is no longer relevant counts as delivered. Errors that retrying cannot
// fix (blocked bot, unknown chat, malformed payload) wrap notify.ErrPermanent;
// others (network, rate limits) are retried by the scheduler.
//
// A row for a household's group (n.ChatID) is rendered as an acting owner of
// the household (reads stay under RLS) and sent to the group; Telegram's
// answers that can never succeed update the link (chatOutcome). Documents
// (the backup, a CSV export) are streamed with sendDocument.
func (b *Bot) Notify(ctx context.Context, n notify.Notification) error {
	if n.ChatID != 0 {
		return b.notifyChat(ctx, n)
	}
	if n.TelegramID == 0 {
		return fmt.Errorf("bot: user %d has no telegram id: %w", n.UserID, notify.ErrPermanent)
	}
	rep, err := b.money.Notice(ctx, n)
	if errors.Is(err, errNoticeSkip) {
		b.log.Debug("notification skipped", "id", n.ID, "kind", n.Kind)
		return nil
	}
	if err != nil {
		return err
	}
	if rep.Doc != nil {
		return b.documentError(n, deliveryError(b.sendDocument(ctx, n.TelegramID, rep.Doc)))
	}
	if rep.Photo != "" {
		// reading_photo: the stored file_id is sent back; a file_id Telegram
		// no longer knows is a 400, which is permanent.
		params := &tgbot.SendPhotoParams{ChatID: n.TelegramID, Photo: &models.InputFileString{Data: rep.Photo}, Caption: rep.Text}
		if rep.HTML {
			params.ParseMode = models.ParseModeHTML
		}
		_, err = b.api.SendPhoto(ctx, params)
		return deliveryError(err)
	}
	params := &tgbot.SendMessageParams{ChatID: n.TelegramID, Text: rep.Text}
	if rep.HTML {
		params.ParseMode = models.ParseModeHTML
	}
	if rep.Markup != nil {
		params.ReplyMarkup = rep.Markup
	}
	_, err = b.api.SendMessage(ctx, params)
	return deliveryError(err)
}

// deliveryError classifies a sendMessage error. 403 (the user blocked the
// bot, deactivated, never started it) and 400 (chat not found, or a message
// Telegram refuses — rendering is deterministic, so a retry fails the same
// way) are permanent; anything else may pass later.
func deliveryError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, tgbot.ErrorForbidden), errors.Is(err, tgbot.ErrorBadRequest):
		return fmt.Errorf("%w: %w", notify.ErrPermanent, err)
	}
	return err
}

// documentError maps a document's rendering failure: the recipient may no
// longer read it (left, role changed) — nothing to send; an invalid request
// (a range the export refuses) never succeeds. Others pass through.
func (b *Bot) documentError(n notify.Notification, err error) error {
	var re *errRender
	if !errors.As(err, &re) {
		return err
	}
	var ve *access.ValidationError
	switch {
	case errors.Is(re, access.ErrForbidden), errors.Is(re, access.ErrNotFound):
		b.log.Debug("document skipped", "id", n.ID, "kind", n.Kind)
		return nil
	case errors.As(re, &ve):
		return fmt.Errorf("%w: %w", notify.ErrPermanent, re)
	}
	return re
}

// notifyChat delivers a group row: rendered as the household's acting owner,
// sent to the group (no buttons, never a document).
func (b *Bot) notifyChat(ctx context.Context, n notify.Notification) error {
	if !b.groupsEnabled() {
		return fmt.Errorf("bot: group notifications need planning: %w", notify.ErrPermanent)
	}
	owner, ok, err := b.svc.Chats.ActingOwner(ctx, n.HouseholdID)
	if err != nil {
		return err
	}
	if !ok {
		b.log.Debug("group notification skipped: no owner", "id", n.ID)
		return nil
	}
	// The group reads it in the language of the owner whose view it is.
	locale, err := b.svc.Chats.UserLocale(ctx, owner)
	if err != nil {
		return err
	}
	rep, err := b.money.GroupNotice(ctx, n, owner, locale)
	if errors.Is(err, errNoticeSkip) {
		b.log.Debug("notification skipped", "id", n.ID, "kind", n.Kind)
		return nil
	}
	if err != nil {
		return err
	}
	rep.Markup = groupMarkup(rep.Markup)
	// The link may have changed while the message was rendered: a
	// household's data goes only to a chat linked to it at this moment.
	if hh, linked, err := b.svc.Chats.LinkedHousehold(ctx, n.ChatID); err != nil {
		return err
	} else if !linked || hh != n.HouseholdID {
		return fmt.Errorf("bot: group %d is no longer the household's: %w", n.ChatID, notify.ErrRecipientGone)
	}
	err = b.sendText(ctx, n.ChatID, rep)
	return b.chatOutcome(ctx, n.HouseholdID, n.ChatID, err, func(newID int64) error { return b.sendText(ctx, newID, rep) })
}
