package bot

import (
	"context"
	"errors"
	"fmt"

	tgbot "github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
)

var _ notify.Notifier = (*Bot)(nil)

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
func (b *Bot) Notify(ctx context.Context, n notify.Notification) error {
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
