package config

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func load(env map[string]string) (Config, error) {
	return Load(func(k string) string { return env[k] })
}

func TestDefaults(t *testing.T) {
	c, err := load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.AppEnv != "development" || c.HTTPAddr != ":8080" || c.DBPort != 5439 || c.DBMaxConns != 5 ||
		c.TelegramMode != TelegramPolling || c.SessionTTL != 720*time.Hour || c.DevLoginEnabled() ||
		c.PublicOrigin() != "http://localhost:5173" || c.HealthcheckURL() != "http://127.0.0.1:8080/healthz" {
		t.Fatalf("defaults: %+v", c)
	}
}

func TestProductionRules(t *testing.T) {
	c, err := load(map[string]string{"APP_ENV": "production", "AUTH_DEV_LOGIN": "true", "PUBLIC_BASE_URL": "https://r.example/"})
	if err != nil {
		t.Fatal(err)
	}
	if c.TelegramMode != TelegramWebhook || c.DevLoginEnabled() || c.DBPassword != "" || c.PublicBaseURL != "https://r.example" {
		t.Fatalf("production: %+v", c)
	}
	// Webhook mode with a token needs a secret and https.
	if _, err := load(map[string]string{"APP_ENV": "production", "TELEGRAM_BOT_TOKEN": "1:x", "PUBLIC_BASE_URL": "https://r.example"}); err == nil {
		t.Fatal("missing webhook secret must fail")
	}
	if _, err := load(map[string]string{"APP_ENV": "production", "TELEGRAM_BOT_TOKEN": "1:x", "TELEGRAM_WEBHOOK_SECRET": "ok_secret", "PUBLIC_BASE_URL": "https://r.example"}); err != nil {
		t.Fatal(err)
	}
	if _, err := load(map[string]string{"APP_ENV": "staging"}); err == nil {
		t.Fatal("unknown APP_ENV must fail")
	}
	if _, err := load(map[string]string{"DB_MAX_CONNS": "x"}); err == nil {
		t.Fatal("bad integer must fail")
	}
}

func TestRatesURL(t *testing.T) {
	if c, err := load(nil); err != nil || c.RatesURL != "" {
		t.Fatalf("default: %q %v", c.RatesURL, err)
	}
	if c, err := load(map[string]string{"RATES_URL": " https://cbu.example/json/ "}); err != nil || c.RatesURL != "https://cbu.example/json/" {
		t.Fatalf("set: %q %v", c.RatesURL, err)
	}
	for _, bad := range []string{"cbu.uz/json", "ftp://cbu.uz/", "https://"} {
		if _, err := load(map[string]string{"RATES_URL": bad}); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
}

func TestReceiptFetchURL(t *testing.T) {
	if c, err := load(nil); err != nil || c.ReceiptFetchURL != "" {
		t.Fatalf("default (off): %q %v", c.ReceiptFetchURL, err)
	}
	if c, err := load(map[string]string{"RECEIPT_FETCH_URL": " https://new-ofd.soliq.uz/api/payment "}); err != nil ||
		c.ReceiptFetchURL != "https://new-ofd.soliq.uz/api/payment" {
		t.Fatalf("set: %q %v", c.ReceiptFetchURL, err)
	}
	for _, bad := range []string{"http://new-ofd.soliq.uz/api/payment", "new-ofd.soliq.uz/api/payment", "https://x/api?t=1", "https://a:b@x/api"} {
		if _, err := load(map[string]string{"RECEIPT_FETCH_URL": bad}); err == nil {
			t.Fatalf("%q accepted", bad)
		}
	}
}

func TestDatabaseAdministrator(t *testing.T) {
	// Off by default: the server just connects as DB_USERNAME.
	if c, err := load(nil); err != nil || c.DBAdminPassword != "" || c.DBAdminUser != "postgres" {
		t.Fatalf("default: %+v %v", c, err)
	}
	c, err := load(map[string]string{"DB_ADMIN_PASSWORD": "admin-secret", "DB_USERNAME": "rozgor", "DB_PASSWORD": "app-secret"})
	if err != nil || c.DBAdminUser != "postgres" || c.DBAdminPassword != "admin-secret" || c.DBUser != "rozgor" {
		t.Fatalf("set: %+v %v", c, err)
	}
	// The server never runs as the administrator.
	if _, err := load(map[string]string{"DB_ADMIN_PASSWORD": "x", "DB_ADMIN_USERNAME": "rozgor", "DB_USERNAME": "rozgor"}); err == nil {
		t.Fatal("DB_USERNAME equal to DB_ADMIN_USERNAME must fail")
	}
	// Without an administrator password the names may coincide (nothing is provisioned).
	if _, err := load(map[string]string{"DB_ADMIN_USERNAME": "rozgor", "DB_USERNAME": "rozgor"}); err != nil {
		t.Fatal(err)
	}
}

func TestBackup(t *testing.T) {
	const pass = "correct-horse-battery-staple-42"
	// Off by default.
	if c, err := load(nil); err != nil || c.BackupEnabled() || c.BackupChatID != 0 || c.BackupPassphrase != "" {
		t.Fatalf("default: %+v %v", c, err)
	}
	c, err := load(map[string]string{"BACKUP_CHAT_ID": " 123456789 ", "BACKUP_PASSPHRASE": pass})
	if err != nil || !c.BackupEnabled() || c.BackupChatID != 123456789 || c.BackupPassphrase.Value() != pass {
		t.Fatalf("set: %v %v", c.BackupChatID, err)
	}
	// The passphrase never shows in printed configuration.
	for _, s := range []string{fmt.Sprintf("%v", c), fmt.Sprintf("%+v", c), fmt.Sprintf("%#v", c), fmt.Sprint(c.BackupPassphrase)} {
		if strings.Contains(s, pass) {
			t.Fatalf("passphrase printed: %s", s)
		}
	}
	var buf bytes.Buffer
	slog.New(slog.NewJSONHandler(&buf, nil)).Info("x", "cfg", c, "pass", c.BackupPassphrase)
	slog.New(slog.NewTextHandler(&buf, nil)).Info("x", "cfg", c, "pass", c.BackupPassphrase)
	if strings.Contains(buf.String(), pass) {
		t.Fatalf("passphrase logged: %s", buf.String())
	}

	bad := []map[string]string{
		{"BACKUP_CHAT_ID": "123"},                                        // one without the other
		{"BACKUP_PASSPHRASE": pass},                                      // one without the other
		{"BACKUP_CHAT_ID": "-1001234", "BACKUP_PASSPHRASE": pass},        // a group
		{"BACKUP_CHAT_ID": "0", "BACKUP_PASSPHRASE": pass},               // not a user
		{"BACKUP_CHAT_ID": "abc", "BACKUP_PASSPHRASE": pass},             // not a number
		{"BACKUP_CHAT_ID": "123", "BACKUP_PASSPHRASE": "short-pass-123"}, // too short
		{"BACKUP_CHAT_ID": "123", "BACKUP_PASSPHRASE": " " + pass},       // space at the start
		{"BACKUP_CHAT_ID": "123", "BACKUP_PASSPHRASE": pass + " "},       // space at the end
		{"BACKUP_CHAT_ID": "123", "BACKUP_PASSPHRASE": pass + "oʻ"},      // not ASCII
		{"BACKUP_CHAT_ID": "123", "BACKUP_PASSPHRASE": pass + "\tx"},     // control character
		{"BACKUP_CHAT_ID": "123", "BACKUP_PASSPHRASE": pass + "$HOME"},   // Compose would substitute it
		{"BACKUP_CHAT_ID": "123", "BACKUP_PASSPHRASE": "$$" + pass},      // an escaped $ too
	}
	for _, env := range bad {
		_, err := load(env)
		if err == nil {
			t.Fatalf("accepted: %q", env["BACKUP_CHAT_ID"])
		}
		if p := env["BACKUP_PASSPHRASE"]; p != "" && strings.Contains(err.Error(), p) {
			t.Fatalf("error shows the passphrase: %v", err)
		}
	}
	// Inner spaces are fine.
	if _, err := load(map[string]string{"BACKUP_CHAT_ID": "123", "BACKUP_PASSPHRASE": "four words of passphrase"}); err != nil {
		t.Fatal(err)
	}
}
