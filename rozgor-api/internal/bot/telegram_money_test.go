package bot

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/config"
)

// fakeAPI is a Telegram Bot API that accepts everything and records calls.
type fakeAPI struct {
	mu    sync.Mutex
	calls []string // "method body"
}

func (f *fakeAPI) handler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	f.calls = append(f.calls, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]+" "+string(body))
	f.mu.Unlock()
	_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":1,"date":0,"chat":{"id":1,"type":"private"}}}`)
}

func (f *fakeAPI) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.calls
	f.calls = nil
	return out
}

func TestTelegramLedgerFlow(t *testing.T) {
	api := &fakeAPI{}
	srv := httptest.NewServer(http.HandlerFunc(api.handler))
	defer srv.Close()
	e := newEnv(t)
	b, err := New(Config{Token: "1:x", Mode: config.TelegramWebhook, WebhookSecret: "s", PublicBaseURL: "https://r.example", APIServerURL: srv.URL},
		Services{Logins: newFake(), Ledger: fakeLedger{e.w}, Data: fakeData{e.w}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	b.money.Now = e.m.Now
	post := func(update string) {
		t.Helper()
		r := httptest.NewRequest("POST", "/tg/webhook", strings.NewReader(update))
		r.Header.Set("X-Telegram-Bot-Api-Secret-Token", "s")
		w := httptest.NewRecorder()
		b.WebhookHandler().ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("webhook: %d", w.Code)
		}
	}

	// A group message is ignored: no reply, no storage access.
	post(`{"update_id":1,"message":{"message_id":5,"date":0,"text":"150 ming bozor",` +
		`"chat":{"id":-100,"type":"group"},"from":{"id":500,"is_bot":false,"first_name":"A"}}}`)
	if calls := api.take(); len(calls) != 0 || e.w.dataCalls+e.w.ledgerCalls != 0 {
		t.Fatalf("group message answered: %v", calls)
	}

	// A private message is recorded and answered in HTML with buttons.
	post(`{"update_id":2,"message":{"message_id":6,"date":0,"text":"150 ming bozor",` +
		`"chat":{"id":500,"type":"private"},"from":{"id":500,"is_bot":false,"first_name":"A"}}}`)
	calls := api.take()
	if len(calls) != 1 || !strings.HasPrefix(calls[0], "sendMessage ") || !strings.Contains(calls[0], "parse_mode") || !strings.Contains(calls[0], "HTML") ||
		!strings.Contains(calls[0], `"inline_keyboard"`) || e.w.creates != 1 {
		t.Fatalf("calls: %v", calls)
	}
	tx := e.last()

	// A delete button press asks for confirmation by editing the message.
	post(`{"update_id":3,"callback_query":{"id":"q1","from":{"id":500,"is_bot":false,"first_name":"A"},"data":"td:` + ref(e.hh, tx.ID) +
		`","message":{"message_id":7,"date":1,"chat":{"id":500,"type":"private"},"text":"x"}}}`)
	calls = api.take()
	if len(calls) != 2 || !strings.HasPrefix(calls[0], "answerCallbackQuery ") || !strings.HasPrefix(calls[1], "editMessageText ") ||
		!strings.Contains(calls[1], "ty:"+ref(e.hh, tx.ID)) {
		t.Fatalf("calls: %v", calls)
	}

	// The household prompt replies to the user's message; the choice records it.
	hh2 := e.w.household("Dacha")
	m2 := e.w.join(e.user, hh2, "Dacha", "adult")
	e.w.account(hh2, &m2, "Naqd", "cash", "UZS")
	post(`{"update_id":4,"message":{"message_id":8,"date":0,"text":"non 5 ming",` +
		`"chat":{"id":500,"type":"private"},"from":{"id":500,"is_bot":false,"first_name":"A"}}}`)
	calls = api.take()
	if len(calls) != 1 || !strings.Contains(calls[0], `{"message_id":8`) {
		t.Fatalf("calls: %v", calls)
	}
	post(`{"update_id":5,"callback_query":{"id":"q2","from":{"id":500,"is_bot":false,"first_name":"A"},"data":"hh:` + ref(hh2, 8) +
		`","message":{"message_id":9,"date":1,"chat":{"id":500,"type":"private"},"text":"x",` +
		`"reply_to_message":{"message_id":8,"date":0,"text":"non 5 ming","chat":{"id":500,"type":"private"},"from":{"id":500,"is_bot":false,"first_name":"A"}}}}}`)
	calls = api.take()
	if len(calls) != 3 || !strings.HasPrefix(calls[2], "sendMessage ") || !strings.Contains(calls[2], "Xarajat yozildi") || len(e.w.txs[hh2]) != 1 {
		t.Fatalf("calls: %v", calls)
	}

	// Login callbacks still reach the login flow.
	post(`{"update_id":6,"callback_query":{"id":"q3","from":{"id":500,"is_bot":false,"first_name":"A"},"data":"lc:` + testCode +
		`","message":{"message_id":10,"date":1,"chat":{"id":500,"type":"private"},"text":"x"}}}`)
	if calls = api.take(); len(calls) != 2 || !strings.Contains(calls[1], "eskirgan") {
		t.Fatalf("calls: %v", calls)
	}
}
