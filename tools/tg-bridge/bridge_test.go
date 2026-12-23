package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestConfigValidationAndBotList(t *testing.T) {
	base := map[string]string{
		"TG_API_ID":           "123456",
		"TG_API_HASH":         "0123456789abcdef",
		"ROZGOR_BASE_URL":     "https://rozgor.example/",
		"ROZGOR_INGEST_TOKEN": "rzi_example_token_1234567890",
		"TG_SOURCE_BOTS":      " @HUMOcardbot , UzcardBot, humocardbot ",
		"TG_BACKFILL_DAYS":    "7",
		"TG_SEND_DELAY_MS":    "250",
	}
	getenv := func(k string) string { return base[k] }

	cfg, err := loadConfig(getenv, nil)
	if err != nil {
		t.Fatalf("valid config failed: %v", err)
	}
	if cfg.RozgorURL != "https://rozgor.example" || cfg.BackfillDays != 7 || cfg.Delay != 250*time.Millisecond {
		t.Fatalf("unexpected cfg: %+v", cfg)
	}
	if len(cfg.SourceBots) != 2 || cfg.SourceBots[0] != "humocardbot" || cfg.SourceBots[1] != "uzcardbot" {
		t.Fatalf("source bots: %v", cfg.SourceBots)
	}

	// DryRun does not require ROZGOR_INGEST_TOKEN.
	noToken := func(k string) string {
		if k == "ROZGOR_INGEST_TOKEN" {
			return ""
		}
		return base[k]
	}
	if _, err := loadConfig(noToken, nil); err == nil {
		t.Fatal("expected missing token error outside dry-run")
	}
	if _, err := loadConfig(noToken, func(c *Config) { c.DryRun = true }); err != nil {
		t.Fatalf("dry-run should allow empty token: %v", err)
	}
}

func TestDotEnvLoader(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, ".env")
	content := "# comment\nTG_BRIDGE_TEST_A=hello\nexport TG_BRIDGE_TEST_B=\"world 123\"\nTG_BRIDGE_TEST_C='single'\n"
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TG_BRIDGE_TEST_A", "preset")
	_ = os.Unsetenv("TG_BRIDGE_TEST_B")
	_ = os.Unsetenv("TG_BRIDGE_TEST_C")
	t.Cleanup(func() {
		_ = os.Unsetenv("TG_BRIDGE_TEST_B")
		_ = os.Unsetenv("TG_BRIDGE_TEST_C")
	})

	if err := loadDotEnv(p); err != nil {
		t.Fatal(err)
	}
	if got := os.Getenv("TG_BRIDGE_TEST_A"); got != "preset" {
		t.Fatalf("dotenv overwrote existing env: %q", got)
	}
	if got := os.Getenv("TG_BRIDGE_TEST_B"); got != "world 123" {
		t.Fatalf("B: %q", got)
	}
	if got := os.Getenv("TG_BRIDGE_TEST_C"); got != "single" {
		t.Fatalf("C: %q", got)
	}
}

func TestStateMonotonicPersistence(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".tg-state.json")
	st, err := loadState(p)
	if err != nil {
		t.Fatal(err)
	}
	if st.LastID("humocardbot") != 0 {
		t.Fatal("initial state must be 0")
	}
	if err := st.Mark("humocardbot", 100); err != nil {
		t.Fatal(err)
	}
	// Smaller IDs never move the cursor backwards.
	if err := st.Mark("humocardbot", 50); err != nil {
		t.Fatal(err)
	}
	reloaded, err := loadState(p)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.LastID("humocardbot") != 100 {
		t.Fatalf("reloaded cursor: got %d, want 100", reloaded.LastID("humocardbot"))
	}
}

func TestIngestClientOutcomesAndRetry(t *testing.T) {
	const secret = "rzi_super_secret_token_do_not_leak"
	var mode atomic.Int32
	var calls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/ingest/bank" || r.Method != http.MethodPost {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body struct {
			Text string `json:"text"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		n := calls.Add(1)
		switch mode.Load() {
		case 0:
			_, _ = w.Write([]byte(`{"status":"draft_sent"}`))
		case 1:
			_, _ = w.Write([]byte(`{"status":"duplicate"}`))
		case 2:
			w.WriteHeader(http.StatusUnprocessableEntity)
		case 3:
			if n == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write([]byte(`{"status":"draft_sent"}`))
		case 4:
			if n == 1 {
				_, _ = w.Write([]byte(`{"status":"parsed"}`))
				return
			}
			_, _ = w.Write([]byte(`{"status":"draft_sent"}`))
		case 5:
			_, _ = w.Write([]byte(`{"status":"parsed"}`))
		case 6:
			_, _ = w.Write([]byte(`{"status":"something newer"}`))
		}
	}))
	defer srv.Close()

	client := newIngestClient(srv.URL, secret, srv.Client())
	client.backoff = time.Millisecond

	ctx := context.Background()
	out, err := client.Send(ctx, "💸 To'lov ➖ 55.000,00 UZS")
	if err != nil || out != OutcomeDraftSent {
		t.Fatalf("draft_sent: out=%q err=%v", out, err)
	}

	mode.Store(1)
	if out, err := client.Send(ctx, "same"); err != nil || out != OutcomeDuplicate {
		t.Fatalf("duplicate: out=%q err=%v", out, err)
	}

	mode.Store(2)
	if out, err := client.Send(ctx, "Asosiy menyu"); err != nil || out != OutcomeSkipped {
		t.Fatalf("422 skip: out=%q err=%v", out, err)
	}

	// Transient 503 retries and succeeds.
	calls.Store(0)
	mode.Store(3)
	if out, err := client.Send(ctx, "retry me"); err != nil || out != OutcomeDraftSent || calls.Load() != 2 {
		t.Fatalf("503 retry: out=%q err=%v calls=%d", out, err, calls.Load())
	}

	// Read, but not shown in the chat (the bot is not ready yet): sent again.
	calls.Store(0)
	mode.Store(4)
	if out, err := client.Send(ctx, "not shown"); err != nil || out != OutcomeDraftSent || calls.Load() != 2 {
		t.Fatalf("parsed, then shown: out=%q err=%v calls=%d", out, err, calls.Load())
	}
	mode.Store(5)
	if out, err := client.Send(ctx, "MAXFIY_TEXT_1234"); !errors.Is(err, ErrRefused) || out != "" || strings.Contains(err.Error(), "MAXFIY") {
		t.Fatalf("never shown: out=%q err=%v", out, err)
	}
	mode.Store(6)
	if out, err := client.Send(ctx, "newer server"); err != nil || out != OutcomeUnknown {
		t.Fatalf("unknown status: out=%q err=%v", out, err)
	}

	// Wrong token → ErrUnauthorized, never leaks secret or message text.
	bad := newIngestClient(srv.URL, "rzi_wrong_secret_999999", srv.Client())
	bad.backoff = time.Millisecond
	_, err = bad.Send(ctx, "MAXFIY_TEXT_1234")
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}
	if strings.Contains(err.Error(), "rzi_wrong") || strings.Contains(err.Error(), "MAXFIY") {
		t.Fatalf("error leaked secret/text: %v", err)
	}
}

func TestHandleMessageDeduplicatesAndAdvancesState(t *testing.T) {
	var sent atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent.Add(1)
		_, _ = w.Write([]byte(`{"status":"draft_sent"}`))
	}))
	defer srv.Close()

	st, err := loadState(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	b := newBridge(Config{RozgorURL: srv.URL, IngestToken: "rzi_tok"}, st, newIngestClient(srv.URL, "rzi_tok", srv.Client()), log)

	if err := b.handleMessage(context.Background(), "humocardbot", 42, "💸 To'lov"); err != nil {
		t.Fatal(err)
	}
	// Same or older message ID is ignored without hitting API again.
	if err := b.handleMessage(context.Background(), "humocardbot", 42, "💸 To'lov"); err != nil {
		t.Fatal(err)
	}
	if err := b.handleMessage(context.Background(), "humocardbot", 41, "💸 To'lov"); err != nil {
		t.Fatal(err)
	}
	if sent.Load() != 1 || st.LastID("humocardbot") != 42 {
		t.Fatalf("sent=%d lastID=%d", sent.Load(), st.LastID("humocardbot"))
	}
}
