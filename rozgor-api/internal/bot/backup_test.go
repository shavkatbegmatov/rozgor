package bot

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tgbot "github.com/go-telegram/bot"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/backup"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/config"
)

// The database backup goes to the operator's chat with an HTML caption
// within Telegram's limit; refused chats name BACKUP_CHAT_ID; notices are
// generic.
func TestSendBackup(t *testing.T) {
	b, _, api := planBot(t)
	ctx := context.Background()
	taken := time.Date(2026, 11, 16, 22, 0, 30, 0, time.UTC) // 03:00 in Tashkent
	f := backup.File{Name: backup.FileName(taken), TakenAt: taken, Write: func(_ context.Context, w io.Writer) error {
		_, err := io.WriteString(w, "Salted__ciphertext")
		return err
	}}
	if err := b.SendBackup(ctx, 4242, f); err != nil {
		t.Fatal(err)
	}
	calls := api.take("sendDocument")
	if len(calls) != 1 {
		t.Fatalf("calls: %+v", calls)
	}
	c := calls[0]
	if c.fields["chat_id"] != "4242" || c.fileName != "rozgor-20261117-0300.sql.gz.enc" || c.file != "Salted__ciphertext" ||
		c.fields["parse_mode"] != "HTML" {
		t.Fatalf("call: %+v", c)
	}
	mustContain(t, c.fields["caption"], "17-noyabr 2026, 03:00", "DEPLOY.md", "«Zaxira nusxa»")
	if utf16Len(c.fields["caption"]) > maxCaptionUnits || capCaption(c.fields["caption"]) != c.fields["caption"] {
		t.Fatalf("caption too long: %d", utf16Len(c.fields["caption"]))
	}
	if strings.Contains(c.fields["caption"], "boʻlak") {
		t.Fatalf("a whole file is captioned as a part: %q", c.fields["caption"])
	}

	// A part: its number in the caption; after the last, the summary.
	part := f
	part.Name, part.Part = backup.PartName(f.Name, 2), 2
	if err := b.SendBackup(ctx, 4242, part); err != nil {
		t.Fatal(err)
	}
	calls = api.take("sendDocument")
	if len(calls) != 1 || calls[0].fileName != "rozgor-20261117-0300.sql.gz.enc.part02" {
		t.Fatalf("part: %+v", calls)
	}
	mustContain(t, calls[0].fields["caption"], "17-noyabr 2026, 03:00", "<b>2-boʻlak</b>", "bitta faylga", "DEPLOY.md")
	if err := b.SendBackupParts(ctx, 4242, taken, f.Name, 3); err != nil {
		t.Fatal(err)
	}
	m := api.take("sendMessage")
	if len(m) != 1 || m[0].fields["chat_id"] != "4242" || m[0].fields["parse_mode"] != "HTML" {
		t.Fatalf("summary: %+v", m)
	}
	mustContain(t, m[0].fields["text"], "17-noyabr 2026, 03:00", "<b>3 boʻlakda</b>",
		"<code>cat rozgor-20261117-0300.sql.gz.enc.part* &gt; rozgor-20261117-0300.sql.gz.enc</code>")
	api.answers["776"] = `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`
	if err := b.SendBackupParts(ctx, 776, taken, f.Name, 3); !errors.Is(err, backup.ErrChatRefused) {
		t.Fatalf("summary to a refused chat: %v", err)
	}
	api.take("sendMessage")

	// A write error stays reachable; nothing is delivered.
	boom := errors.New("boom")
	err := b.SendBackup(ctx, 4242, backup.File{Name: "x", TakenAt: taken, Write: func(context.Context, io.Writer) error { return boom }})
	if !errors.Is(err, boom) {
		t.Fatalf("write error: %v", err)
	}
	api.take("sendDocument")

	// The operator never started the bot.
	api.answers["777"] = `{"ok":false,"error_code":403,"description":"Forbidden: bot can't initiate conversation with a user"}`
	err = b.SendBackup(ctx, 777, f)
	if !errors.Is(err, backup.ErrChatRefused) || !strings.Contains(err.Error(), "BACKUP_CHAT_ID=777") || errors.Is(err, backup.ErrTooLarge) {
		t.Fatalf("403: %v", err)
	}
	api.answers["778"] = `{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`
	if err := b.SendBackupFailure(ctx, 778, backup.ReasonOther); !errors.Is(err, backup.ErrChatRefused) || !strings.Contains(err.Error(), "BACKUP_CHAT_ID=778") {
		t.Fatalf("400: %v", err)
	}
	// Telegram's 413: too large, not a wrong chat; still a bad request for
	// the other callers of telegramResult.
	api.answers["779"] = `{"ok":false,"error_code":413,"description":"Request Entity Too Large"}`
	err = b.SendBackup(ctx, 779, f)
	if !errors.Is(err, backup.ErrTooLarge) || errors.Is(err, backup.ErrChatRefused) || strings.Contains(err.Error(), "BACKUP_CHAT_ID") ||
		backup.ReasonFor(err) != backup.ReasonTooLarge || !backup.Permanent(err) {
		t.Fatalf("413: %v", err)
	}
	if err := telegramResult("sendDocument", 413, []byte(api.answers["779"])); !errors.Is(err, tgbot.ErrorBadRequest) {
		t.Fatalf("413 for other callers: %v", err)
	}
	api.take("sendMessage")

	for reason, want := range map[backup.Reason]string{
		backup.ReasonTooLarge: "(20 boʻlak × 49 MB) katta", backup.ReasonDatabase: "bazadan", backup.ReasonOther: "yuborilmadi.",
		"unknown": "yuborilmadi.",
	} {
		if err := b.SendBackupFailure(ctx, 4242, reason); err != nil {
			t.Fatal(err)
		}
		m := api.take("sendMessage")
		if len(m) != 1 || m[0].fields["chat_id"] != "4242" || !strings.Contains(m[0].fields["text"], want) {
			t.Fatalf("%s: %+v", reason, m)
		}
	}
}

// An upload the server never reads, bounded by the context: the caller gets
// the request's own error (deadline), not "render document: closed pipe".
func TestUploadTimeoutKeepsItsCause(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
	defer srv.Close()
	defer close(release)
	b, err := New(Config{Token: "1:x", Mode: config.TelegramWebhook, WebhookSecret: "s", PublicBaseURL: "https://r.example", APIServerURL: srv.URL},
		Services{}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	var werr error
	err = b.SendBackup(ctx, 1, backup.File{Name: "x", TakenAt: time.Date(2026, 11, 17, 0, 0, 0, 0, time.UTC),
		Write: func(_ context.Context, w io.Writer) error {
			for range 4000 { // 256 MB: far more than any socket buffer
				if _, werr = w.Write(make([]byte, 64<<10)); werr != nil {
					return werr
				}
			}
			return nil
		}})
	var re *errRender
	if err == nil || errors.As(err, &re) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v (writer: %v), want the deadline", err, werr)
	}
}
