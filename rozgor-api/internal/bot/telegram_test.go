package bot

import (
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/config"
)

func TestNewDisabled(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, cfg := range []Config{{Token: "", Mode: config.TelegramPolling}, {Token: "1:x", Mode: config.TelegramOff}} {
		b, err := New(cfg, Services{Logins: newFake()}, log)
		if err != nil || b != nil {
			t.Fatalf("%+v: want disabled bot, got %v %v", cfg, b, err)
		}
		if b.Username() != "" {
			t.Fatal("nil bot must have no username")
		}
	}
}

func TestWebhookSecret(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	b, err := New(Config{Token: "1:x", Mode: config.TelegramWebhook, WebhookSecret: "s3cret", PublicBaseURL: "https://rozgor.example"}, Services{Logins: newFake()}, log)
	if err != nil || b == nil {
		t.Fatalf("new: %v", err)
	}
	h := b.WebhookHandler()
	for secret, want := range map[string]int{"": 401, "wrong": 401, "s3cret": 200} {
		r := httptest.NewRequest("POST", "/tg/webhook", strings.NewReader(`{"update_id":1}`))
		if secret != "" {
			r.Header.Set("X-Telegram-Bot-Api-Secret-Token", secret)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Errorf("secret %q: got %d want %d", secret, w.Code, want)
		}
	}

	// Polling-mode bots do not accept webhooks.
	p, _ := New(Config{Token: "1:x", Mode: config.TelegramPolling}, Services{Logins: newFake()}, log)
	w := httptest.NewRecorder()
	p.WebhookHandler().ServeHTTP(w, httptest.NewRequest("POST", "/tg/webhook", strings.NewReader(`{}`)))
	if w.Code != 404 {
		t.Fatalf("polling webhook: %d", w.Code)
	}
}
