package config

import (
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
