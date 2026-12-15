package bot

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/config"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
)

// apiCall is one request to the fake Bot API, its multipart form decoded.
type apiCall struct {
	method   string
	fields   map[string]string
	fileName string
	file     string
}

// formAPI is a fake Telegram Bot API that decodes every form and answers
// with a configured error per chat id (else ok).
type formAPI struct {
	mu      sync.Mutex
	calls   []apiCall
	answers map[string]string // chat id → error body
	files   map[string][]byte // file_id → document body for getFile + /file/bot...
}

func newFormAPI(t *testing.T) (*formAPI, string) {
	a := &formAPI{answers: map[string]string{}, files: map[string][]byte{}}
	srv := httptest.NewServer(http.HandlerFunc(a.handler))
	t.Cleanup(srv.Close)
	return a, srv.URL
}

func (a *formAPI) handler(w http.ResponseWriter, r *http.Request) {
	if strings.Contains(r.URL.Path, "/file/") {
		id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		a.mu.Lock()
		body, ok := a.files[id]
		a.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
		return
	}
	c := apiCall{method: r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:], fields: map[string]string{}}
	if _, params, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err == nil && params["boundary"] != "" {
		mr := multipart.NewReader(r.Body, params["boundary"])
		for {
			p, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			var b []byte
			if err == nil {
				b, err = io.ReadAll(p)
			}
			if err != nil {
				// The body was cut short: sendDocument aborts an upload whose file
				// failed to render, and Telegram then delivers nothing. Not recorded:
				// this handler may still be running long after the bot gave up, and
				// a late record would land in whatever the test takes next.
				return
			}
			if p.FileName() != "" {
				c.fileName, c.file = p.FileName(), string(b)
			} else {
				c.fields[p.FormName()] = string(b)
			}
		}
	}
	a.mu.Lock()
	a.calls = append(a.calls, c)
	answer, bad := a.answers[c.fields["chat_id"]]
	a.mu.Unlock()
	if bad {
		var probe struct {
			Code int `json:"error_code"`
		}
		_ = json.Unmarshal([]byte(answer), &probe)
		w.WriteHeader(probe.Code)
		_, _ = io.WriteString(w, answer)
		return
	}
	if c.method == "getFile" {
		id := c.fields["file_id"]
		a.mu.Lock()
		body, ok := a.files[id]
		a.mu.Unlock()
		if ok {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok": true,
				"result": map[string]any{
					"file_id":   id,
					"file_size": len(body),
					"file_path": "docs/" + id,
				},
			})
			return
		}
	}
	_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":1,"date":0,"chat":{"id":1,"type":"group"}}}`)
}

func (a *formAPI) take(method string) []apiCall {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out []apiCall
	for _, c := range a.calls {
		if c.method == method {
			out = append(out, c)
		}
	}
	a.calls = nil
	return out
}

// planBot is a bot on fakes and the fake API, with the planning features.
func planBot(t *testing.T) (*Bot, *env, *formAPI) {
	e := planEnv(t)
	api, url := newFormAPI(t)
	b, err := New(Config{Token: "1:x", Mode: config.TelegramWebhook, WebhookSecret: "s", PublicBaseURL: "https://r.example", APIServerURL: url},
		Services{Ledger: fakeLedger{e.w}, Data: fakeData{e.w}, Planning: fakePlanning{e.w}, Chats: fakeChats{e.w}, Rates: fakeRates{e.w}},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	b.money.Now = e.m.Now
	b.username = "rozgor_bot"
	b.ready.Store(true)
	e.m = b.money
	return b, e, api
}

func (b *Bot) webhook(t *testing.T, update string) {
	t.Helper()
	r := httptest.NewRequest("POST", "/tg/webhook", strings.NewReader(update))
	r.Header.Set("X-Telegram-Bot-Api-Secret-Token", "s")
	w := httptest.NewRecorder()
	b.WebhookHandler().ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatalf("webhook: %d", w.Code)
	}
}

func groupUpdate(from int64, text string) string {
	b, _ := json.Marshal(text)
	return `{"update_id":1,"message":{"message_id":5,"date":1,"chat":{"id":` + strconv.FormatInt(testGroup, 10) +
		`,"type":"supergroup","title":"Oila"},"from":{"id":` + strconv.FormatInt(from, 10) + `,"is_bot":false,"first_name":"A"},"text":` + string(b) + `}}`
}

func TestTelegramGroupFlow(t *testing.T) {
	b, e, api := planBot(t)
	pw := e.w.plan()
	gid := strconv.FormatInt(testGroup, 10)

	// Added to the group: a welcome; then the deep link links it.
	b.webhook(t, `{"update_id":1,"my_chat_member":{"chat":{"id":`+gid+`,"type":"group","title":"Oila"},"from":{"id":1,"is_bot":false,"first_name":"A"},"date":1,
		"old_chat_member":{"status":"left","user":{"id":2,"is_bot":true,"first_name":"B"}},"new_chat_member":{"status":"member","user":{"id":2,"is_bot":true,"first_name":"B"}}}}`)
	if c := api.take("sendMessage"); len(c) != 1 || !strings.Contains(c[0].fields["text"], "/ulash") || c[0].fields["chat_id"] != gid {
		t.Fatalf("welcome: %+v", c)
	}
	b.webhook(t, groupUpdate(e.tg, "/start@rozgor_bot ulash"))
	c := api.take("sendMessage")
	if len(c) != 1 || !strings.Contains(c[0].fields["text"], "xonadoniga ulandi") || pw.chatOf[testGroup] != e.hh || strings.Contains(c[0].fields["reply_markup"], "web_app") {
		t.Fatalf("link: %+v", c)
	}
	// Chatter and strangers: nothing.
	b.webhook(t, groupUpdate(e.tg, "bugun 150 ming bozor"))
	b.webhook(t, groupUpdate(424242, "/hisobot"))
	if c := api.take("sendMessage"); len(c) != 0 {
		t.Fatalf("answered: %+v", c)
	}
	// A press of a ledger button in a group changes nothing and shows nothing.
	b.webhook(t, `{"update_id":2,"callback_query":{"id":"q","from":{"id":`+id64(e.tg)+`,"is_bot":false,"first_name":"A"},"data":"tv:`+id64(e.hh)+`:1",
		"message":{"message_id":7,"date":1,"chat":{"id":`+gid+`,"type":"supergroup"},"text":"x"}}}`)
	if c := api.take("editMessageText"); len(c) != 0 {
		t.Fatalf("edited in group: %+v", c)
	}
	// The group becomes a supergroup: the link follows.
	b.webhook(t, `{"update_id":3,"message":{"message_id":9,"date":1,"chat":{"id":`+gid+`,"type":"group"},"migrate_to_chat_id":-100999}}`)
	if pw.chatOf[-100999] != e.hh || pw.hhChat[e.hh] != -100999 {
		t.Fatalf("moved: %v", pw.chatOf)
	}
	// Removed from the group: the link is forgotten.
	b.webhook(t, `{"update_id":4,"my_chat_member":{"chat":{"id":-100999,"type":"supergroup","title":"Oila"},"from":{"id":1,"is_bot":false,"first_name":"A"},"date":1,
		"old_chat_member":{"status":"member","user":{"id":2,"is_bot":true,"first_name":"B"}},"new_chat_member":{"status":"kicked","user":{"id":2,"is_bot":true,"first_name":"B"},"until_date":0}}}`)
	if _, ok := pw.hhChat[e.hh]; ok {
		t.Fatalf("still linked: %v", pw.hhChat)
	}
}

func groupRow(e *env, chat int64) notify.Notification {
	food := e.w.cat(e.hh, "food")
	e.w.plan().budgets[e.hh] = []planning.Budget{budget(5, &food, 100_00, 200_00, 80)}
	p, _ := json.Marshal(notify.BudgetAlertPayload{BudgetID: 5, Month: "2026-11", Level: notify.LevelLimit})
	return notify.Notification{ID: 1, HouseholdID: e.hh, ChatID: chat, Kind: notify.KindBudgetAlert, Payload: p, Locale: "uz"}
}

func TestNotifyGroupOutcomes(t *testing.T) {
	b, e, api := planBot(t)
	pw := e.w.plan()
	link := func(chat int64) { pw.chatOf[chat], pw.hhChat[e.hh] = e.hh, chat }

	// Delivered to the chat, rendered as the acting owner, no buttons.
	link(testGroup)
	if err := b.Notify(context.Background(), groupRow(e, testGroup)); err != nil {
		t.Fatal(err)
	}
	c := api.take("sendMessage")
	if len(c) != 1 || c[0].fields["chat_id"] != strconv.FormatInt(testGroup, 10) || !strings.Contains(c[0].fields["text"], "Byudjet limiti tugadi") || c[0].fields["reply_markup"] != "" {
		t.Fatalf("sent: %+v", c)
	}
	// The bot was removed: unlinked, permanent.
	api.answers[strconv.FormatInt(testGroup, 10)] = `{"ok":false,"error_code":403,"description":"Forbidden: bot was kicked from the supergroup chat"}`
	if err := b.Notify(context.Background(), groupRow(e, testGroup)); !errors.Is(err, notify.ErrRecipientGone) {
		t.Fatalf("kicked: %v", err)
	}
	if _, ok := pw.chatOf[testGroup]; ok {
		t.Fatal("still linked after 403")
	}
	// The chat no longer exists: the same.
	link(-2)
	api.answers["-2"] = `{"ok":false,"error_code":400,"description":"Bad Request: chat not found"}`
	if err := b.Notify(context.Background(), groupRow(e, -2)); !errors.Is(err, notify.ErrRecipientGone) || pw.chatOf[-2] != 0 {
		t.Fatalf("not found: %v %v", err, pw.chatOf)
	}
	// Another 400 (e.g. a refused text) is permanent but keeps the link.
	link(-3)
	api.answers["-3"] = `{"ok":false,"error_code":400,"description":"Bad Request: not enough rights to send text messages to the chat"}`
	if err := b.Notify(context.Background(), groupRow(e, -3)); !errors.Is(err, notify.ErrPermanent) || errors.Is(err, notify.ErrRecipientGone) || pw.chatOf[-3] != e.hh {
		t.Fatalf("rights: %v", err)
	}
	// Upgraded to a supergroup: moved, and delivered there.
	link(-4)
	api.answers["-4"] = `{"ok":false,"error_code":400,"description":"Bad Request: group chat was upgraded to a supergroup chat","parameters":{"migrate_to_chat_id":-1004}}`
	api.take("sendMessage")
	if err := b.Notify(context.Background(), groupRow(e, -4)); err != nil {
		t.Fatal(err)
	}
	if pw.chatOf[-1004] != e.hh {
		t.Fatalf("not moved: %v", pw.chatOf)
	}
	if c := api.take("sendMessage"); len(c) != 2 || c[1].fields["chat_id"] != "-1004" {
		t.Fatalf("resend: %+v", c)
	}
	// Upgraded, but the new id is linked to another household (the move
	// conflicts): our household's data is not resent there; the group is
	// gone for us (the scheduler then tells the owners).
	other := e.hh + 1000
	link(-6)
	pw.chatOf[-1006] = other
	api.answers["-6"] = `{"ok":false,"error_code":400,"description":"Bad Request: group chat was upgraded to a supergroup chat","parameters":{"migrate_to_chat_id":-1006}}`
	if err := b.Notify(context.Background(), groupRow(e, -6)); !errors.Is(err, notify.ErrRecipientGone) {
		t.Fatalf("conflicting move: %v", err)
	}
	for _, c := range api.take("sendMessage") {
		if c.fields["chat_id"] == "-1006" {
			t.Fatalf("another household's group got our report: %+v", c)
		}
	}
	if pw.chatOf[-1006] != other {
		t.Fatalf("the other link changed: %v", pw.chatOf)
	}
	// A row for a chat that is not (or no longer) the household's: nothing sent.
	delete(pw.chatOf, -7)
	if err := b.Notify(context.Background(), groupRow(e, -7)); !errors.Is(err, notify.ErrRecipientGone) {
		t.Fatalf("unlinked chat: %v", err)
	}
	pw.chatOf[-8] = other
	if err := b.Notify(context.Background(), groupRow(e, -8)); !errors.Is(err, notify.ErrRecipientGone) {
		t.Fatalf("another household's chat: %v", err)
	}
	if c := api.take("sendMessage"); len(c) != 0 {
		t.Fatalf("sent to a chat that is not ours: %+v", c)
	}
	// A transient failure is retried.
	link(-5)
	api.answers["-5"] = `{"ok":false,"error_code":502,"description":"Bad Gateway"}`
	if err := b.Notify(context.Background(), groupRow(e, -5)); err == nil || errors.Is(err, notify.ErrPermanent) || pw.chatOf[-5] != e.hh {
		t.Fatalf("transient: %v", err)
	}
	// No owner left: nothing to render with, dropped.
	delete(pw.owners, e.hh)
	if err := b.Notify(context.Background(), groupRow(e, testGroup)); err != nil {
		t.Fatalf("no owner: %v", err)
	}
}

func TestSendDocumentStreams(t *testing.T) {
	b, e, api := planBot(t)
	pw := e.w.plan()
	pw.json[e.hh] = strings.Repeat(`{"x":"oʻ"}`, 50_000) // ~0.5 MB
	p, _ := json.Marshal(notify.HouseholdBackupPayload{HouseholdID: e.hh, On: "2026-11-01"})
	n := notify.Notification{ID: 2, HouseholdID: e.hh, UserID: e.user, TelegramID: e.tg, Kind: notify.KindHouseholdBackup, Payload: p, Locale: "uz"}
	if err := b.Notify(context.Background(), n); err != nil {
		t.Fatal(err)
	}
	c := api.take("sendDocument")
	if len(c) != 1 || c[0].fields["chat_id"] != id64(e.tg) || c[0].fileName != "rozgor-nusxa-"+id64(e.hh)+"-20261115.json" ||
		c[0].file != pw.json[e.hh] || c[0].fields["parse_mode"] != "HTML" || !strings.Contains(c[0].fields["caption"], "oylik nusxasi") {
		t.Fatalf("document: %d calls, name %q, %d bytes", len(c), c[0].fileName, len(c[0].file))
	}
	if pw.exportUsers[len(pw.exportUsers)-1] != e.user {
		t.Fatal("export not run as the owner")
	}
	// The recipient blocked the bot: permanent.
	api.answers[id64(e.tg)] = `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`
	if err := b.Notify(context.Background(), n); !errors.Is(err, notify.ErrPermanent) {
		t.Fatalf("blocked: %v", err)
	}
	delete(api.answers, id64(e.tg))
	// The export refuses (no longer an owner by the time it runs): nothing sent, dropped.
	api.take("sendDocument")
	d := b.money.backupDoc(e.user, Membership{HouseholdID: e.hh + 1, HouseholdName: "x"}, "uz", msgBackupCaption)
	err := b.documentError(n, deliveryError(b.sendDocument(context.Background(), e.tg, d)))
	if err != nil {
		t.Fatalf("refused export: %v", err)
	}
	if c := api.take("sendDocument"); len(c) != 0 {
		t.Fatalf("a refused export was delivered: %+v", c)
	}
	// /nusxa through the webhook: queued, answered at once, no upload in the update.
	b.webhook(t, `{"update_id":9,"message":{"message_id":3,"date":1,"chat":{"id":`+id64(e.tg)+`,"type":"private"},"from":{"id":`+id64(e.tg)+`,"is_bot":false,"first_name":"A"},"text":"/nusxa"}}`)
	api.mu.Lock()
	calls := api.calls
	api.calls = nil
	api.mu.Unlock()
	var answers []apiCall
	for _, c := range calls {
		switch {
		case c.method == "sendDocument":
			t.Fatalf("/nusxa uploaded inline: %+v", c)
		case c.method == "sendMessage":
			answers = append(answers, c)
		}
	}
	if len(answers) != 1 || answers[0].fields["text"] != T("uz", msgBackupQueued) {
		t.Fatalf("/nusxa answer: %+v", answers)
	}
	// The queued copy (requested): the on-demand caption.
	p, _ = json.Marshal(notify.HouseholdBackupPayload{HouseholdID: e.hh, On: "2026-11-15", Requested: true})
	rn := notify.Notification{ID: 4, HouseholdID: e.hh, UserID: e.user, TelegramID: e.tg, Kind: notify.KindHouseholdBackup, Payload: p, Locale: "uz"}
	if err := b.Notify(context.Background(), rn); err != nil {
		t.Fatal(err)
	}
	if c := api.take("sendDocument"); len(c) != 1 || c[0].file != pw.json[e.hh] ||
		!strings.Contains(c[0].fields["caption"], "xonadonining nusxasi") || strings.Contains(c[0].fields["caption"], "oylik") {
		t.Fatalf("requested copy: %+v", c)
	}
	// A CSV export for the requester.
	pw.csv[e.hh] = "\xef\xbb\xbfSana\r\n"
	p, _ = json.Marshal(notify.ExportCSVPayload{HouseholdID: e.hh, From: e.w.now.AddDate(0, 0, -10), To: e.w.now})
	n = notify.Notification{ID: 3, HouseholdID: e.hh, UserID: e.user, TelegramID: e.tg, Kind: notify.KindExportCSV, Payload: p, Locale: "uz"}
	if err := b.Notify(context.Background(), n); err != nil {
		t.Fatal(err)
	}
	if c := api.take("sendDocument"); len(c) != 1 || c[0].file != pw.csv[e.hh] || !strings.HasSuffix(c[0].fileName, ".csv") {
		t.Fatalf("csv: %+v", c)
	}
	// The same as Excel.
	p, _ = json.Marshal(notify.ExportCSVPayload{HouseholdID: e.hh, From: e.w.now.AddDate(0, 0, -10), To: e.w.now, Format: "xlsx"})
	n = notify.Notification{ID: 5, HouseholdID: e.hh, UserID: e.user, TelegramID: e.tg, Kind: notify.KindExportCSV, Payload: p, Locale: "uz"}
	if err := b.Notify(context.Background(), n); err != nil {
		t.Fatal(err)
	}
	if c := api.take("sendDocument"); len(c) != 1 || c[0].file != "xlsx:"+pw.csv[e.hh] || !strings.HasSuffix(c[0].fileName, ".xlsx") {
		t.Fatalf("xlsx: %+v", c)
	}
	// Telegram's answers keep the library's error kinds.
	if err := telegramResult("sendDocument", 400, []byte(`{"ok":false,"error_code":400,"description":"x","parameters":{"migrate_to_chat_id":-7}}`)); err == nil || !strings.Contains(err.Error(), "-7") {
		t.Fatalf("migrate: %v", err)
	}
	if err := telegramResult("sendDocument", 200, []byte(`not json`)); err == nil {
		t.Fatal("garbage accepted")
	}
}
