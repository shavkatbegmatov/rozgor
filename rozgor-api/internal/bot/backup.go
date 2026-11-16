package bot

import (
	"context"
	"errors"
	"fmt"
	"time"

	tgbot "github.com/go-telegram/bot"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/backup"
)

// The nightly database backup (internal/backup) is delivered by the bot to
// the operator's private chat (BACKUP_CHAT_ID).
var _ backup.Sender = (*Bot)(nil)

// Message keys of the database backup; texts in backupCatalog.
const (
	msgDBBackupCaption       = "db_backup_caption"
	msgDBBackupFailTooLarge  = "db_backup_fail_too_large"
	msgDBBackupFailDatabase  = "db_backup_fail_database"
	msgDBBackupFailOther     = "db_backup_fail_other"
	dbBackupLocale           = defaultLocale
	dbBackupTimezone         = "Asia/Tashkent"
	dbBackupChatHintTemplate = "%w BACKUP_CHAT_ID=%d " +
		"(the operator must open the bot and press Start; the id must be a user's, not a group's): %w"
)

var backupCatalog = map[string]map[string]string{
	"uz": {
		msgDBBackupCaption: "🗄 <b>Bazaning shifrlangan zaxira nusxasi</b> · %s\n\n" + // HTML
			"Ichida barcha xonadonlarning maʼlumotlari bor. Ochish va tiklash tartibi — DEPLOY.md, «Zaxira nusxa» boʻlimi. " +
			"Parolni fayl bilan bir joyda saqlamang.",
		msgDBBackupFailTooLarge: "⚠️ Tungi zaxira nusxa yuborilmadi: shifrlangan fayl Telegram chegarasidan (50 MB) katta. " +
			"Zaxira usulini qayta koʻrib chiqish kerak; tafsilotlar ilova logida.",
		msgDBBackupFailDatabase: "⚠️ Tungi zaxira nusxa yuborilmadi: bazadan oʻqishda xato. " +
			"Ilova qayta urinib koʻradi; tafsilotlar ilova logida.",
		msgDBBackupFailOther: "⚠️ Tungi zaxira nusxa yuborilmadi. " +
			"Ilova qayta urinib koʻradi; tafsilotlar ilova logida.",
	},
}

func init() {
	for locale, msgs := range backupCatalog {
		if catalog[locale] == nil {
			catalog[locale] = map[string]string{}
		}
		for k, v := range msgs {
			if _, dup := catalog[locale][k]; dup {
				panic("bot: duplicate message key " + k)
			}
			catalog[locale][k] = v
		}
	}
}

// backupCaption is the caption of the file taken at t: "17-noyabr 2026, 03:00".
func backupCaption(t time.Time) string {
	l := t.In(location(dbBackupTimezone))
	return T(dbBackupLocale, msgDBBackupCaption, fullDate(dbBackupLocale, l)+", "+l.Format("15:04"))
}

// SendBackup implements backup.Sender: f is streamed to chatID with
// sendDocument. An error of f.Write stays reachable (errors.Is/As); Telegram
// refusing the chat (403: the operator never started the bot; 400: no such
// chat) wraps backup.ErrChatRefused with a message naming BACKUP_CHAT_ID;
// Telegram's 413 is backup.ErrTooLarge.
func (b *Bot) SendBackup(ctx context.Context, chatID int64, f backup.File) error {
	err := b.sendDocument(ctx, chatID, &document{Name: f.Name, Caption: backupCaption(f.TakenAt), Write: f.Write})
	return backupChatError(chatID, err)
}

// SendBackupFailure implements backup.Sender: a short, generic notice (never
// the error itself).
func (b *Bot) SendBackupFailure(ctx context.Context, chatID int64, reason backup.Reason) error {
	key := msgDBBackupFailOther
	switch reason {
	case backup.ReasonTooLarge:
		key = msgDBBackupFailTooLarge
	case backup.ReasonDatabase:
		key = msgDBBackupFailDatabase
	}
	_, err := b.api.SendMessage(ctx, &tgbot.SendMessageParams{ChatID: chatID, Text: T(dbBackupLocale, key)})
	return backupChatError(chatID, err)
}

// backupChatError maps Telegram's answers that retrying cannot fix: a file
// too large (413) to backup.ErrTooLarge, a refused chat (403, 400) to
// backup.ErrChatRefused with a message naming BACKUP_CHAT_ID.
func backupChatError(chatID int64, err error) error {
	switch {
	case err == nil || renderFailure(err) != nil:
		return err
	case errors.Is(err, errEntityTooLarge):
		return fmt.Errorf("%w: %w", backup.ErrTooLarge, err)
	case errors.Is(err, tgbot.ErrorForbidden), errors.Is(err, tgbot.ErrorBadRequest):
		return fmt.Errorf(dbBackupChatHintTemplate, backup.ErrChatRefused, chatID, err)
	}
	return err
}
