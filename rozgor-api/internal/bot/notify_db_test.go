package bot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	tgbot "github.com/go-telegram/bot"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/config"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
)

// tgAPI is a fake Telegram Bot API: it records every call and answers 403
// (bot blocked) for sendMessage to the chats in blocked.
type tgAPI struct {
	mu      sync.Mutex
	calls   []string
	blocked map[int64]bool
}

func (a *tgAPI) handler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	a.mu.Lock()
	a.calls = append(a.calls, method+" "+string(body))
	blocked := false
	for id := range a.blocked {
		blocked = blocked || (method == "sendMessage" && strings.Contains(string(body), "\r\n\r\n"+strconv.FormatInt(id, 10)+"\r\n"))
	}
	a.mu.Unlock()
	if blocked {
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`)
		return
	}
	_, _ = io.WriteString(w, `{"ok":true,"result":{"message_id":1,"date":0,"chat":{"id":1,"type":"private"}}}`)
}

func (a *tgAPI) take() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := a.calls
	a.calls = nil
	return out
}

// sent returns the sendMessage bodies addressed to chat.
func sentTo(calls []string, chat int64) []string {
	var out []string
	for _, c := range calls {
		if strings.HasPrefix(c, "sendMessage ") && strings.Contains(c, "\r\n\r\n"+strconv.FormatInt(chat, 10)+"\r\n") {
			out = append(out, c)
		}
	}
	return out
}

// notifyFx is a real household (owner "Ega") with a second real member
// ("Zuhra") who owns a card, a bot on a fake Telegram API and the outbox
// scheduler, all on one clock.
type notifyFx struct {
	*dbFx
	api      *tgAPI
	apiURL   string
	bot      *Bot
	sched    *notify.Scheduler
	now      time.Time
	wifeTg   int64
	wifeUser int64
	wife     int64
	wifeCard int64
}

func newNotifyFx(t *testing.T, now string) *notifyFx {
	t.Helper()
	nf := &notifyFx{api: &tgAPI{blocked: map[int64]bool{}}}
	tm, err := time.Parse(time.RFC3339, now)
	if err != nil {
		t.Fatal(err)
	}
	nf.now = tm
	clock := func() time.Time { return nf.now }
	nf.dbFx = newDBFx(t, clock)
	srv := httptest.NewServer(http.HandlerFunc(nf.api.handler))
	t.Cleanup(srv.Close)
	nf.apiURL = srv.URL
	nf.bot, err = New(Config{Token: "1:x", Mode: config.TelegramWebhook, WebhookSecret: "s", PublicBaseURL: "https://r.example", APIServerURL: srv.URL},
		Services{Ledger: nf.svc, Data: &DBData{Store: nf.st}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	nf.bot.money.Now = clock
	if nf.bot.Enabled() {
		t.Fatal("enabled before the identity is known")
	}
	nf.bot.ready.Store(true) // what Run does after getMe
	nf.sched = &notify.Scheduler{Store: nf.st, Notifier: nf.bot, Now: clock}
	nf.wifeTg = dbTgSeq.Add(1)
	nf.wifeUser = dbScalar(t, nf.st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'Z') RETURNING id", nf.wifeTg)
	nf.wife = dbScalar(t, nf.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'adult', 'Zuhra') RETURNING id", nf.hh, nf.wifeUser)
	card, err := nf.svc.CreateAccount(context.Background(), nf.user, nf.hh, ledger.AccountCreate{Name: "Uzcard", Type: "card", OwnerMemberID: &nf.wife})
	if err != nil {
		t.Fatal(err)
	}
	nf.wifeCard = card.ID
	nf.drain()
	return nf
}

// drain delivers whatever is due (also other tests' leftovers) and forgets the calls.
func (nf *notifyFx) drain() {
	nf.t.Helper()
	for range 5 {
		if _, _, err := nf.sched.Deliver(context.Background()); err != nil {
			nf.t.Fatal(err)
		}
	}
	nf.api.take()
}

func (nf *notifyFx) deliver() (int, int, []string) {
	nf.t.Helper()
	sent, failed, err := nf.sched.Deliver(context.Background())
	if err != nil {
		nf.t.Fatal(err)
	}
	return sent, failed, nf.api.take()
}

func (nf *notifyFx) transferToWife(amount int64) ledger.Transaction {
	nf.t.Helper()
	tr, _, err := nf.svc.CreateTransaction(context.Background(), nf.user, nf.hh, ledger.NewTransaction{
		Type: ledger.TypeTransfer, AmountMinor: amount, AccountID: nf.cash, ToAccountID: nf.wifeCard, Note: "choʻntak puli",
	})
	if err != nil || tr.ConfirmStatus != ledger.ConfirmPending {
		nf.t.Fatalf("transfer: %+v %v", tr, err)
	}
	return tr
}

// pressWebhook delivers a callback_query from tg with data through the webhook.
func (nf *notifyFx) pressWebhook(tg int64, data string) []string {
	nf.t.Helper()
	id := strconv.FormatInt(tg, 10)
	update := `{"update_id":1,"callback_query":{"id":"q","from":{"id":` + id + `,"is_bot":false,"first_name":"Z"},"data":"` + data +
		`","message":{"message_id":7,"date":1,"chat":{"id":` + id + `,"type":"private"},"text":"x"}}}`
	r := httptest.NewRequest("POST", "/tg/webhook", strings.NewReader(update))
	r.Header.Set("X-Telegram-Bot-Api-Secret-Token", "s")
	w := httptest.NewRecorder()
	nf.bot.WebhookHandler().ServeHTTP(w, r)
	if w.Code != 200 {
		nf.t.Fatalf("webhook: %d", w.Code)
	}
	return nf.api.take()
}

var callbackRe = regexp.MustCompile(`"callback_data":"(c[ar]:[0-9:]+)"`)

func buttonsIn(body string) []string {
	var out []string
	for _, m := range callbackRe.FindAllStringSubmatch(body, -1) {
		out = append(out, m[1])
	}
	return out
}

func (nf *notifyFx) status(tx int64) string {
	nf.t.Helper()
	var s string
	if err := nf.st.Pool.QueryRow(context.Background(), "SELECT confirm_status FROM transactions WHERE id = $1", tx).Scan(&s); err != nil {
		nf.t.Fatal(err)
	}
	return s
}

func TestDBConfirmThroughBot(t *testing.T) {
	nf := newNotifyFx(t, "2026-11-15T07:00:00Z")
	tr := nf.transferToWife(50_000_000)
	if n := dbScalar(t, nf.st, "SELECT count(*) FROM notifications WHERE user_id = $1 AND kind = 'confirm_request' AND sent_at IS NULL", nf.wifeUser); n != 1 {
		t.Fatalf("outbox rows: %d", n)
	}
	sent, failed, calls := nf.deliver()
	msgs := sentTo(calls, nf.wifeTg)
	if sent != 1 || failed != 0 || len(msgs) != 1 {
		t.Fatalf("delivery: sent=%d failed=%d calls=%v", sent, failed, calls)
	}
	mustContain(t, msgs[0], "Tasdiqlash soʻrovi</b> · «Uy»", "<b>Ega</b> sizga tegishli amal yozdi:", "💸 Oʻtkazma: <b>500 000 soʻm</b>",
		"↗️ Qayerdan: Naqd pul (Ega)", "↘️ Qayerga: Uzcard (sizniki)", "📝 choʻntak puli", "HTML")
	btns := buttonsIn(msgs[0])
	ver := strconv.FormatInt(tr.Version(), 10)
	if len(btns) != 2 || btns[0] != "ca:"+ref(nf.hh, tr.ID)+":"+ver || btns[1] != "cr:"+ref(nf.hh, tr.ID)+":"+ver {
		t.Fatalf("buttons: %v", btns)
	}
	if sent, _, calls := nf.deliver(); sent != 0 || len(calls) != 0 {
		t.Fatalf("sent twice: %v", calls)
	}

	// The owner cannot decide for her through the bot.
	calls = nf.pressWebhook(nf.tg, btns[0])
	if nf.status(tr.ID) != ledger.ConfirmPending || !strings.Contains(strings.Join(calls, " "), T("uz", msgConfirmNotYours)) {
		t.Fatalf("owner pressed: %v", calls)
	}
	// She confirms: the message is edited without buttons.
	calls = nf.pressWebhook(nf.wifeTg, btns[0])
	if nf.status(tr.ID) != ledger.ConfirmConfirmed {
		t.Fatalf("status %s", nf.status(tr.ID))
	}
	if len(calls) != 2 || !strings.HasPrefix(calls[1], "editMessageText ") || !strings.Contains(calls[1], "Siz tasdiqladingiz") || strings.Contains(calls[1], "callback_data") {
		t.Fatalf("calls: %v", calls)
	}
	if n := dbScalar(t, nf.st, "SELECT count(*) FROM audit_log WHERE action = 'transaction.confirm' AND entity_id = $1", tr.ID); n != 1 {
		t.Fatalf("audit: %d", n)
	}
	// Pressing again changes nothing.
	calls = nf.pressWebhook(nf.wifeTg, btns[1])
	if nf.status(tr.ID) != ledger.ConfirmConfirmed || !strings.Contains(strings.Join(calls, " "), "allaqachon tasdiqlangan") {
		t.Fatalf("again: %v", calls)
	}

	// An amount change asks again; the old button then shows the new state.
	if _, err := nf.svc.UpdateTransaction(context.Background(), nf.user, nf.hh, tr.ID, ledger.TransactionPatch{AmountMinor: ptr(int64(60_000_000))}); err != nil {
		t.Fatal(err)
	}
	_, _, calls = nf.deliver()
	msgs = sentTo(calls, nf.wifeTg)
	if len(msgs) != 1 || !strings.Contains(msgs[0], "Amal oʻzgartirildi") || !strings.Contains(msgs[0], "600 000 soʻm") {
		t.Fatalf("changed request: %v", calls)
	}
	fresh := buttonsIn(msgs[0])
	calls = nf.pressWebhook(nf.wifeTg, btns[0])
	if nf.status(tr.ID) != ledger.ConfirmPending || !strings.Contains(strings.Join(calls, " "), "koʻrganingizdan keyin oʻzgartirildi") {
		t.Fatalf("stale button: %v", calls)
	}
	nf.pressWebhook(nf.wifeTg, fresh[0])
	if nf.status(tr.ID) != ledger.ConfirmConfirmed {
		t.Fatalf("fresh button: %s", nf.status(tr.ID))
	}

	// Deleted after the request: the button says so calmly.
	tr2 := nf.transferToWife(1_000_000)
	_, _, calls = nf.deliver()
	b2 := buttonsIn(sentTo(calls, nf.wifeTg)[0])
	if err := nf.svc.DeleteTransaction(context.Background(), nf.user, nf.hh, tr2.ID); err != nil {
		t.Fatal(err)
	}
	if calls = nf.pressWebhook(nf.wifeTg, b2[0]); !strings.Contains(strings.Join(calls, " "), "oʻchirilgan — tasdiqlash shart emas") {
		t.Fatalf("deleted: %v", calls)
	}
	// A request whose transaction was deleted before delivery is dropped, not sent.
	tr3 := nf.transferToWife(2_000_000)
	if err := nf.svc.DeleteTransaction(context.Background(), nf.user, nf.hh, tr3.ID); err != nil {
		t.Fatal(err)
	}
	if sent, _, calls := nf.deliver(); sent != 0 || len(sentTo(calls, nf.wifeTg)) != 0 {
		t.Fatalf("deleted request sent: %v", calls)
	}
}

func TestDBRejectNotifiesAuthor(t *testing.T) {
	nf := newNotifyFx(t, "2026-11-15T07:00:00Z")
	tr := nf.transferToWife(25_000_000)
	_, _, calls := nf.deliver()
	btns := buttonsIn(sentTo(calls, nf.wifeTg)[0])
	calls = nf.pressWebhook(nf.wifeTg, btns[1])
	if nf.status(tr.ID) != ledger.ConfirmRejected || !strings.Contains(strings.Join(calls, " "), "Siz rad etdingiz. Ega xabar oladi") {
		t.Fatalf("reject: %v (%s)", calls, nf.status(tr.ID))
	}
	sent, _, calls := nf.deliver()
	msgs := sentTo(calls, nf.tg)
	if sent != 1 || len(msgs) != 1 {
		t.Fatalf("author notice: %v", calls)
	}
	mustContain(t, msgs[0], "❌ <b>Amal rad etildi</b> · «Uy»", "<b>Zuhra</b> siz yozgan amalni rad etdi:", "💸 Oʻtkazma: <b>250 000 soʻm</b>",
		"↘️ Qayerga: Uzcard (Zuhra)", "tuzating yoki oʻchiring", "web_app")
	// The author's history shows it under rejectedMine.
	page, err := nf.svc.ListTransactions(context.Background(), nf.user, nf.hh, ledger.Filter{RejectedMine: true})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != tr.ID {
		t.Fatalf("rejectedMine: %+v %v", page.Items, err)
	}
}

func TestDBDueReminderThroughBot(t *testing.T) {
	// 09:30 on 15 November in Tashkent: the "3 days before" reminder of an 18 November due date.
	nf := newNotifyFx(t, "2026-11-15T04:30:00Z")
	due := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	d, err := nf.svc.CreateDebt(context.Background(), nf.user, nf.hh, ledger.DebtCreate{
		Direction: ledger.DebtLent, Title: "Telefon", DueOn: &due, Counterparty: &ledger.CounterpartyInput{Name: ptr("Akmal")},
		Initial: &ledger.DebtInitial{AmountMinor: 30_000_000, AccountID: nf.cash},
	})
	if err != nil {
		t.Fatal(err)
	}
	n, err := nf.sched.EnqueueReminders(context.Background())
	if err != nil || n < 1 {
		t.Fatalf("reminders: %d %v", n, err)
	}
	_, _, calls := nf.deliver()
	msgs := sentTo(calls, nf.tg)
	if len(msgs) != 1 {
		t.Fatalf("reminder: %v", calls)
	}
	mustContain(t, msgs[0], "⏰ <b>Qarz muddati yaqinlashmoqda</b> · «Uy»", "<b>Akmal (Telefon)</b> bizga qarzdor. Qolgan qarz: <b>300 000 soʻm</b>.",
		"Qaytarish muddati: <b>18-noyabr</b> (3 kun qoldi).", "Eslatib qoʻyishingiz mumkin.")
	// A repeated run sends nothing new.
	if n, _ := nf.sched.EnqueueReminders(context.Background()); n != 0 {
		t.Fatalf("enqueued again: %d", n)
	}
	// Settled: the next stage is not sent.
	if _, _, err := nf.svc.CreateTransaction(context.Background(), nf.user, nf.hh, ledger.NewTransaction{Type: ledger.TypeDebtIn, AmountMinor: 30_000_000, AccountID: nf.cash, DebtID: d.ID}); err != nil {
		t.Fatal(err)
	}
	nf.now = time.Date(2026, 11, 18, 4, 30, 0, 0, time.UTC)
	if _, err := nf.sched.EnqueueReminders(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, _, calls := nf.deliver(); len(sentTo(calls, nf.tg)) != 0 {
		t.Fatalf("settled debt reminded: %v", calls)
	}
}

func TestDBBlockedRecipientIsNotRetried(t *testing.T) {
	nf := newNotifyFx(t, "2026-11-15T07:00:00Z")
	nf.api.blocked[nf.wifeTg] = true
	nf.transferToWife(1_000)
	sent, failed, calls := nf.deliver()
	if sent != 0 || failed != 1 || len(sentTo(calls, nf.wifeTg)) != 1 {
		t.Fatalf("first attempt: sent=%d failed=%d %v", sent, failed, calls)
	}
	var attempts int
	var lastErr string
	if err := nf.st.Pool.QueryRow(context.Background(),
		"SELECT attempts, last_error FROM notifications WHERE user_id = $1 AND kind = 'confirm_request'", nf.wifeUser).Scan(&attempts, &lastErr); err != nil {
		t.Fatal(err)
	}
	if attempts != notify.DefaultMaxAttempts || !strings.Contains(lastErr, "blocked") {
		t.Fatalf("attempts %d, last error %q", attempts, lastErr)
	}
	// Even long after any backoff, it is not tried again.
	nf.now = nf.now.Add(6 * time.Hour)
	if _, _, calls := nf.deliver(); len(sentTo(calls, nf.wifeTg)) != 0 {
		t.Fatalf("retried: %v", calls)
	}
	// A transient failure (5xx) is retried later.
	if err := deliveryError(errTransient); err == nil || isPermanent(err) {
		t.Fatalf("transient classified as %v", err)
	}
}

func TestDBCraftedConfirmFromAnotherHousehold(t *testing.T) {
	nf := newNotifyFx(t, "2026-11-15T07:00:00Z")
	tr := nf.transferToWife(5_000_000)
	_, _, calls := nf.deliver()
	btns := buttonsIn(sentTo(calls, nf.wifeTg)[0])
	other := newDBFx(t, func() time.Time { return nf.now })
	other.m = nf.bot.money // the same bot, another Telegram user
	ver := strconv.FormatInt(tr.Version(), 10)
	for _, d := range []string{
		btns[0], btns[1],
		"ca:" + ref(other.hh, tr.ID) + ":" + ver, // their household, our transaction
		"cr:" + ref(other.hh, tr.ID) + ":" + ver,
		"ca:" + ref(nf.hh, tr.ID) + ":1",
	} {
		res := other.press(d)
		if strings.Contains(res.Toast, "Tasdiqlandi") || strings.Contains(res.Toast, "Rad etildi") || (res.Edit != nil && strings.Contains(res.Edit.Text, "500")) {
			t.Fatalf("%s: %+v", d, res)
		}
	}
	if nf.status(tr.ID) != ledger.ConfirmPending {
		t.Fatalf("status %s", nf.status(tr.ID))
	}
	// Their /qarz and /bugun show nothing of ours.
	if _, err := nf.svc.CreateDebt(context.Background(), nf.user, nf.hh, ledger.DebtCreate{Direction: ledger.DebtBorrowed, Counterparty: &ledger.CounterpartyInput{Name: ptr("Maxfiy")},
		Initial: &ledger.DebtInitial{AmountMinor: 1}}); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"/qarz", "/bugun"} {
		if r := other.send(cmd); strings.Contains(r.Text, "Maxfiy") || strings.Contains(r.Text, "50 000") {
			t.Fatalf("%s leaks:\n%s", cmd, r.Text)
		}
	}
	mustContain(t, nf.send("/qarz").Text, "<b>Biz qarzdormiz</b>\n• Maxfiy: <b>0,01 soʻm</b>")
}

var errTransient = fmt.Errorf("error response from telegram for method sendMessage, 502 Bad Gateway")

func isPermanent(err error) bool { return errors.Is(err, notify.ErrPermanent) }

func TestDeliveryErrorClassification(t *testing.T) {
	for _, c := range []struct {
		err       error
		permanent bool
	}{
		{fmt.Errorf("%w, Forbidden: bot was blocked by the user", tgbot.ErrorForbidden), true},
		{fmt.Errorf("%w, Forbidden: user is deactivated", tgbot.ErrorForbidden), true},
		{fmt.Errorf("%w, Bad Request: chat not found", tgbot.ErrorBadRequest), true},
		{&tgbot.TooManyRequestsError{Message: "too many requests", RetryAfter: 5}, false},
		{errTransient, false},
		{context.DeadlineExceeded, false},
	} {
		if got := deliveryError(c.err); got == nil || isPermanent(got) != c.permanent {
			t.Errorf("%v: permanent=%v", c.err, isPermanent(got))
		}
	}
	if deliveryError(nil) != nil {
		t.Error("nil")
	}
	var nb *Bot
	if nb.Enabled() {
		t.Error("a nil bot is enabled")
	}
	b := &Bot{}
	b.ready.Store(true)
	if b.Enabled() {
		t.Error("enabled without the ledger features")
	}
	if err := (&Bot{money: &Money{}}).Notify(context.Background(), notify.Notification{}); !isPermanent(err) {
		t.Errorf("no telegram id: %v", err)
	}
}
