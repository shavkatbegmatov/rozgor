package bot

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-telegram/bot/models"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/config"
)

// blockingLogins blocks Pending until released and records whether the
// handler's context was still alive when it got to work.
type blockingLogins struct {
	*fakeLogins
	entered  chan struct{}
	release  chan struct{}
	ctxAlive atomic.Bool
}

func (b *blockingLogins) Pending(ctx context.Context, code string) (auth.PendingRequest, error) {
	close(b.entered)
	<-b.release
	b.ctxAlive.Store(ctx.Err() == nil)
	return auth.PendingRequest{MatchCode: "42"}, nil
}

func TestDrainWaitsForInFlightHandlers(t *testing.T) {
	// Fake Telegram Bot API: every method succeeds.
	var sent atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/sendMessage") {
			sent.Add(1)
		}
		_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":1,"date":0,"chat":{"id":1,"type":"private"}}}`)
	}))
	defer api.Close()

	links := &blockingLogins{fakeLogins: newFake(), entered: make(chan struct{}), release: make(chan struct{})}
	b, err := New(Config{
		Token: "1:x", Mode: config.TelegramWebhook, WebhookSecret: "s", PublicBaseURL: "https://r.example",
		APIServerURL: api.URL,
	}, Services{Logins: links}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	h := b.WebhookHandler()
	update := `{"update_id":7,"message":{"message_id":1,"date":0,"text":"/start login_` + testCode +
		`","chat":{"id":1,"type":"private"},"from":{"id":5,"is_bot":false,"first_name":"A"}}}`
	post := func(ctx context.Context) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/tg/webhook", strings.NewReader(update)).WithContext(ctx)
		r.Header.Set("X-Telegram-Bot-Api-Secret-Token", "s")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	// The webhook request's context is cancelled (client gone / shutdown):
	// the handler must keep a live context of its own.
	reqCtx, cancelReq := context.WithCancel(context.Background())
	first := make(chan int, 1)
	go func() { first <- post(reqCtx).Code }()
	<-links.entered
	cancelReq()

	short, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if b.Drain(short) {
		t.Fatal("Drain returned true while a handler was still running")
	}
	// Draining: new updates are refused so Telegram redelivers them elsewhere.
	if code := post(context.Background()).Code; code != http.StatusServiceUnavailable {
		t.Fatalf("update during drain: %d, want 503", code)
	}
	b.handle(context.Background(), nil, &models.Update{ID: 8}) // polling path: dropped, must not block

	close(links.release)
	if code := <-first; code != http.StatusOK {
		t.Fatalf("in-flight update: %d", code)
	}
	long, cancel2 := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel2()
	if !b.Drain(long) {
		t.Fatal("Drain did not complete after the handler finished")
	}
	if !links.ctxAlive.Load() {
		t.Fatal("handler context was cancelled with the webhook request")
	}
	if sent.Load() != 1 {
		t.Fatalf("sendMessage calls: %d, want 1 (the prompt)", sent.Load())
	}
}
