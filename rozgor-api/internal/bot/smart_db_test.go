package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/config"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/household"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/smartentry"
)

// smartFx is a real household (owner "Ega" with a cash account and a shared
// Humo card ending 1234) talking to a real bot on the fake Bot API (formAPI),
// with planning, invites and the outbox wired, and every log line captured.
type smartFx struct {
	*dbFx
	api   *formAPI
	bot   *Bot
	ps    *planning.Service
	hs    *household.Service
	sched *notify.Scheduler
	humo  int64
	upd   int
	logMu sync.Mutex
	logs  bytes.Buffer
}

func (s *smartFx) Write(p []byte) (int, error) {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	return s.logs.Write(p)
}

func (s *smartFx) logText() string {
	s.logMu.Lock()
	defer s.logMu.Unlock()
	return s.logs.String()
}

// 15:00 on 15 November 2026 in Tashkent.
const smartNow = "2026-11-15T10:00:00Z"

func newSmartFx(t *testing.T) *smartFx {
	t.Helper()
	return newSmartFxAt(t, clockAt(smartNow))
}

// newSmartFxAt is newSmartFx on the given clock (shared by the bot, its
// drafts and questions, the ledger and the scheduler).
func newSmartFxAt(t *testing.T, clock func() time.Time) *smartFx {
	t.Helper()
	s := &smartFx{dbFx: newDBFx(t, clock)}
	logger := slog.New(slog.NewTextHandler(s, &slog.HandlerOptions{Level: slog.LevelDebug}))
	prev := slog.Default()
	slog.SetDefault(logger)
	t.Cleanup(func() { slog.SetDefault(prev) })
	var url string
	s.api, url = newFormAPI(t)
	s.ps = &planning.Service{Store: s.st, Ledger: s.svc, Now: clock}
	s.hs = &household.Service{Store: s.st}
	b, err := New(Config{Token: "1:x", Mode: config.TelegramWebhook, WebhookSecret: "s", PublicBaseURL: "https://r.example", APIServerURL: url},
		Services{Ledger: s.svc, Data: &DBData{Store: s.st}, Planning: s.ps, Chats: &DBChats{Store: s.st}, Invites: s.hs}, logger)
	if err != nil {
		t.Fatal(err)
	}
	if b.money.Smart == nil || b.money.Drafts == nil {
		t.Fatal("smart entry not wired from ledger.Service")
	}
	b.money.Now = clock
	b.money.Drafts = NewDrafts(clock)
	b.money.Dialogs = NewDialogs(clock)
	if b.money.Collect == nil {
		t.Fatal("bank bursts not wired")
	}
	// A forwarded bank message is answered at once here; the burst tests
	// (bank_lists_db_test.go) collect them (collect).
	b.money.Collect = nil
	b.username = "rozgor_bot"
	b.ready.Store(true)
	s.bot = b
	s.sched = &notify.Scheduler{Store: s.st, Notifier: b, Now: clock}
	humo, err := s.svc.CreateAccount(context.Background(), s.user, s.hh, ledger.AccountCreate{
		Name: "Humo", Type: "card", CardLast4: ptr("1234"), OpeningBalanceMinor: 105_000_000})
	if err != nil {
		t.Fatal(err)
	}
	s.humo = humo.ID
	return s
}

// post sends one update through the webhook.
func (s *smartFx) post(update map[string]any) {
	s.t.Helper()
	s.upd++
	update["update_id"] = s.upd
	body, _ := json.Marshal(update)
	r := httptest.NewRequest("POST", "/tg/webhook", bytes.NewReader(body))
	r.Header.Set("X-Telegram-Bot-Api-Secret-Token", "s")
	w := httptest.NewRecorder()
	s.bot.WebhookHandler().ServeHTTP(w, r)
	if w.Code != 200 {
		s.t.Fatalf("webhook: %d", w.Code)
	}
}

// say posts a private text from tg (forwarded from a bank bot when fwd) and
// returns the one message the bot sent back.
func (s *smartFx) say(tg int64, text string, fwd bool) sentMsg {
	s.t.Helper()
	s.msg++
	m := map[string]any{
		"message_id": s.msg, "date": 1, "text": text,
		"chat": map[string]any{"id": tg, "type": "private"},
		"from": map[string]any{"id": tg, "is_bot": false, "first_name": "U"},
	}
	if fwd {
		m["forward_origin"] = map[string]any{"type": "hidden_user", "date": 1, "sender_user_name": "HUMO"}
	}
	s.post(map[string]any{"message": m})
	calls := s.api.take("sendMessage")
	if len(calls) != 1 {
		s.t.Fatalf("%q: %d messages sent", text, len(calls))
	}
	return decodeSent(s.t, calls[0])
}

// press posts a button press from tg and returns the edited message (or the
// toast alone when nothing was edited).
func (s *smartFx) press(tg int64, data string) sentMsg {
	s.t.Helper()
	s.post(map[string]any{"callback_query": map[string]any{
		"id": "q", "data": data,
		"from":    map[string]any{"id": tg, "is_bot": false, "first_name": "U"},
		"message": map[string]any{"message_id": 77, "date": 1, "text": "x", "chat": map[string]any{"id": tg, "type": "private"}},
	}})
	s.api.mu.Lock()
	calls := s.api.calls
	s.api.calls = nil
	s.api.mu.Unlock()
	var out sentMsg
	for _, c := range calls {
		switch c.method {
		case "answerCallbackQuery":
			out.toast = c.fields["text"]
		case "editMessageText":
			e := decodeSent(s.t, c)
			e.toast = out.toast
			out = e
			out.edited = true
		}
	}
	return out
}

// sentMsg is a message the bot sent or edited, decoded.
type sentMsg struct {
	text    string
	buttons []string // "text|callback_data|url"
	toast   string
	edited  bool
}

func (m sentMsg) data(prefix string) []string {
	var out []string
	for _, b := range m.buttons {
		if parts := strings.Split(b, "|"); strings.HasPrefix(parts[1], prefix) {
			out = append(out, parts[1])
		}
	}
	return out
}

func decodeSent(t *testing.T, c apiCall) sentMsg {
	t.Helper()
	out := sentMsg{text: c.fields["text"]}
	if rm := c.fields["reply_markup"]; rm != "" {
		var kb struct {
			InlineKeyboard [][]struct {
				Text         string `json:"text"`
				CallbackData string `json:"callback_data"`
				URL          string `json:"url"`
			} `json:"inline_keyboard"`
		}
		if err := json.Unmarshal([]byte(rm), &kb); err != nil {
			t.Fatalf("reply_markup %q: %v", rm, err)
		}
		for _, row := range kb.InlineKeyboard {
			for _, b := range row {
				out.buttons = append(out.buttons, b.Text+"|"+b.CallbackData+"|"+b.URL)
			}
		}
	}
	return out
}

func (s *smartFx) count(where string, args ...any) int64 {
	s.t.Helper()
	return dbScalar(s.t, s.st, "SELECT count(*) FROM transactions WHERE household_id = $1 AND type <> 'opening'"+where, append([]any{s.hh}, args...)...)
}

// member adds a real user with a membership of role in the household and
// returns its telegram id, user id and member id.
func (s *smartFx) addMember(role, name string) (tg, user, member int64) {
	s.t.Helper()
	tg = dbTgSeq.Add(1)
	user = dbScalar(s.t, s.st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, $2) RETURNING id", tg, name)
	member = dbScalar(s.t, s.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, $3, $4) RETURNING id",
		s.hh, user, role, name)
	return tg, user, member
}

const bankMarker = "MAXFIYZ9"

// The forwarded Humo notification of the tests (an INVENTED sample). The
// marker sits on a line of its own that is neither merchant nor amount.
var bankKorzinka = "💸 Oplata ➖ 45 000.00 UZS\n📍 KORZINKA CHILONZOR\n💳 HUMOCARD *1234\n🕓 14:32 15.11.2026\n💰 1 000 000.00 UZS\nID " + bankMarker

func TestBotBankMessageFlow(t *testing.T) {
	s := newSmartFx(t)

	// Recognised → a draft; nothing is written yet.
	d := s.say(s.tg, bankKorzinka, true)
	mustContain(t, d.text, "🏦 <b>Bank xabari</b> · «Uy»", "➖ Chiqim: <b>45 000 soʻm</b>", "💳 Karta ••1234 → Humo ·1234",
		"🏪 KORZINKA CHILONZOR", "🏷 Oziq-ovqat", "🕓 bugun, 14:32", "«Saqlash»ni bosing")
	if n := s.count(""); n != 0 {
		t.Fatalf("a draft wrote %d transactions", n)
	}
	save := d.data("ss:")
	if len(save) != 1 || len(d.data("sc:")) != 1 || len(d.data("sa:")) != 1 || len(d.data("sx:")) != 1 {
		t.Fatalf("draft buttons: %v", d.buttons)
	}
	for _, b := range d.buttons {
		if parts := strings.Split(b, "|"); len(parts[1]) > maxCallbackData {
			t.Fatalf("callback data too long: %q", parts[1])
		}
	}

	// Save: one transaction, the merchant as the note, the bank's time, the
	// content-derived client id; the balance difference is one quiet line.
	r := s.press(s.tg, save[0])
	mustContain(t, r.text, "✅ Xarajat yozildi", "<b>45 000 soʻm</b>", "🏷 Oziq-ovqat", "👛 Humo ·1234", "📝 KORZINKA CHILONZOR",
		"Bank aytgan qoldiq: 1 000 000 soʻm, Roʻzgʻorda: 1 005 000 soʻm (farq −5 000 soʻm)", "Balansni toʻgʻrilash")
	if r.toast != T("uz", msgDraftSavedToast) {
		t.Fatalf("toast %q", r.toast)
	}
	tx := s.lastTx()
	if n := s.count(" AND id = $2 AND account_id = $3 AND category_id = $4 AND amount_minor = 4500000 AND note = 'KORZINKA CHILONZOR'"+
		" AND source = 'bot' AND client_id IS NOT NULL AND occurred_at = '2026-11-15T09:32:00Z'", tx, s.humo, s.cats["food"]); n != 1 {
		t.Fatal("saved transaction differs")
	}
	s.expect("saved", map[int64]int64{s.humo: 100_500_000})
	// The balance was not adjusted, only reported.
	if n := s.count(" AND type = 'adjustment'"); n != 0 {
		t.Fatal("balance adjusted automatically")
	}

	// The same message again: recorded already, nothing new.
	again := s.say(s.tg, bankKorzinka, true)
	mustContain(t, again.text, "Bu xabar allaqachon yozilgan", "✅ Xarajat yozildi", "📝 KORZINKA CHILONZOR")
	if len(again.data("ss:")) != 0 || len(again.data("td:")) != 1 || s.count("") != 1 {
		t.Fatalf("again: %+v, %d transactions", again, s.count(""))
	}
	// The saved draft's button is gone.
	if g := s.press(s.tg, save[0]); g.text != T("uz", msgDraftGone) || s.count("") != 1 {
		t.Fatalf("second save: %+v", g)
	}

	// No card: the account is asked (cash and Humo both fit); no "Saqlash" yet.
	zoo := "Oplata 30 000 UZS\n📍 ZOOMARKET PLUS\n15.11.2026 14:50"
	d = s.say(s.tg, zoo, false)
	mustContain(t, d.text, "👛 Hisobni tanlang", "🏪 ZOOMARKET PLUS", "Toifa tanlanmagan — «Boshqa", "Qaysi hisobdan?")
	if len(d.data("ss:")) != 0 || len(d.data("sb:")) != 2 {
		t.Fatalf("account choice: %v", d.buttons)
	}
	var cashBtn string
	for _, b := range d.data("sb:") {
		if strings.HasSuffix(b, ":"+id64(s.cash)) {
			cashBtn = b
		}
	}
	r = s.press(s.tg, cashBtn)
	mustContain(t, r.text, "👛 Naqd pul", "«Saqlash»ni bosing")
	tok := strings.Split(cashBtn, ":")[2]
	// Category correction: the picker, then "Bolalar".
	r = s.press(s.tg, "sc:"+id64(s.hh)+":"+tok+":0")
	if !strings.Contains(strings.Join(r.buttons, " "), "Bolalar|sk:"+id64(s.hh)+":"+tok+":"+id64(s.cats["kids"])) {
		t.Fatalf("picker: %v", r.buttons)
	}
	// A category of the other kind is refused.
	if r = s.press(s.tg, "sk:"+id64(s.hh)+":"+tok+":"+id64(s.cats["salary"])); r.toast != T("uz", msgStaleButton) {
		t.Fatalf("income category on an expense: %+v", r)
	}
	r = s.press(s.tg, "sk:"+id64(s.hh)+":"+tok+":"+id64(s.cats["kids"]))
	mustContain(t, r.text, "🏷 Bolalar")
	r = s.press(s.tg, "ss:"+id64(s.hh)+":"+tok)
	mustContain(t, r.text, "✅ Xarajat yozildi", "🏷 Bolalar", "👛 Naqd pul", "🧠 «ZOOMARKET PLUS» bundan keyin «Bolalar» toifasiga tushadi")
	if strings.Contains(r.text, "Bank aytgan qoldiq") {
		t.Fatal("balance line without a balance")
	}
	if n := dbScalar(t, s.st, "SELECT count(*) FROM entry_aliases WHERE household_id = $1 AND phrase = 'zoomarket plus' AND category_id = $2", s.hh, s.cats["kids"]); n != 1 {
		t.Fatal("merchant not remembered")
	}

	// The next message from that shop needs one tap: the category is known.
	d = s.say(s.tg, "Oplata 12 000 UZS\n📍 ZOOMARKET PLUS\n15.11.2026 14:55", false)
	mustContain(t, d.text, "🏷 Bolalar (oldingi safar shunday tanlagansiz)")
	// Cancel writes nothing.
	tok = strings.Split(d.data("sx:")[0], ":")[2]
	before := s.count("")
	r = s.press(s.tg, "sx:"+id64(s.hh)+":"+tok)
	if r.text != T("uz", msgDraftCancelled) || s.count("") != before {
		t.Fatalf("cancel: %+v", r)
	}
	if r = s.press(s.tg, "ss:"+id64(s.hh)+":"+tok); r.text != T("uz", msgDraftGone) || s.count("") != before {
		t.Fatalf("save after cancel: %+v", r)
	}

	// Bank-like but unreadable: one line, and never a quick entry (the "3"
	// would otherwise become a 3 soʻm expense).
	u := s.say(s.tg, "Karta *1234 bloklandi 3 kunga", false)
	if u.text != T("uz", msgBankUnreadable) || s.count("") != before {
		t.Fatalf("unreadable: %q", u.text)
	}

	// Another user's draft token is not found for me; a forged token neither.
	other := s.say(s.tg, bankKorzinka2, true)
	foreignTok := strings.Split(other.data("ss:")[0], ":")[2]
	viewerTg, _, _ := s.addMember("viewer", "Kuzatuvchi")
	if r = s.press(viewerTg, "ss:"+id64(s.hh)+":"+foreignTok); r.text != T("uz", msgDraftGone) {
		t.Fatalf("foreign draft: %+v", r)
	}
	if r = s.press(s.tg, "ss:"+id64(s.hh)+":999999998"); r.text != T("uz", msgDraftGone) {
		t.Fatalf("forged token: %+v", r)
	}
	if r = s.press(s.tg, "ss:"+id64(s.hh)+":9999999999"); r.toast != T("uz", msgStaleButton) {
		t.Fatalf("out-of-range token: %+v", r)
	}
	// A draft is bound to its household too.
	if r = s.press(s.tg, "ss:"+id64(s.hh+1)+":"+foreignTok); r.text != T("uz", msgDraftGone) {
		t.Fatalf("other household: %+v", r)
	}

	// A viewer is refused (and nothing is drafted).
	v := s.say(viewerTg, bankKorzinka, true)
	mustContain(t, v.text, "rolingiz — kuzatuvchi", "ruxsat bermaydi")

	// In a group nothing happens: no answer, no draft, no transaction.
	before = s.count("")
	s.post(map[string]any{"message": map[string]any{
		"message_id": 900, "date": 1, "text": bankKorzinka,
		"chat": map[string]any{"id": -100777, "type": "supergroup", "title": "Oila"},
		"from": map[string]any{"id": s.tg, "is_bot": false, "first_name": "U"},
	}})
	if c := s.api.take("sendMessage"); len(c) != 0 || s.count("") != before {
		t.Fatalf("group answered: %+v", c)
	}

	// The raw text reached no log line and no table.
	if s.logText() == "" {
		t.Fatal("nothing was logged at all: the capture is not wired")
	}
	if strings.Contains(s.logText(), bankMarker) {
		t.Fatalf("the bank text reached the log:\n%s", s.logText())
	}
	assertNoMarker(t, s, bankMarker)
}

var bankKorzinka2 = "💸 Oplata ➖ 7 000.00 UZS\n📍 KORZINKA YUNUSOBOD\n💳 HUMOCARD *1234\n🕓 15:01 15.11.2026\nID " + bankMarker

// assertNoMarker scans every public table's rows (as text) for marker.
func assertNoMarker(t *testing.T, s *smartFx, marker string) {
	t.Helper()
	ctx := context.Background()
	rows, err := s.st.Pool.Query(ctx, "SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' AND table_type = 'BASE TABLE'")
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, n)
	}
	rows.Close()
	if len(tables) < 10 {
		t.Fatalf("only %d tables found", len(tables))
	}
	for _, tbl := range tables {
		var n int64
		q := "SELECT count(*) FROM " + strconv.Quote(tbl) + " x WHERE x::text LIKE '%' || $1 || '%'"
		if err := s.st.Pool.QueryRow(ctx, q, marker).Scan(&n); err != nil {
			t.Fatalf("%s: %v", tbl, err)
		}
		if n != 0 {
			t.Fatalf("table %s holds the bank text (%d rows)", tbl, n)
		}
	}
}

func TestBotReceiptFlow(t *testing.T) {
	s := newSmartFx(t)
	// The shape of the vendor documentation's example: s is the fiscal sign,
	// the QR code has no amount.
	link := "https://ofd.soliq.uz/check?t=UZ170703100597&r=2421&c=20261115143205&s=514343190161"
	ref := "UZ170703100597:2421:20261115143205:514343190161"

	// The link: the bot asks for the sum, with the official page one button away.
	d := s.say(s.tg, link, false)
	mustContain(t, d.text, "🧾 <b>Soliq cheki</b> · «Uy»", "QR kodda summa yoʻq")
	var open string
	for _, b := range d.buttons {
		if strings.HasPrefix(b, T("uz", msgBtnOpenReceipt)+"||") {
			open = strings.Split(b, "|")[2]
		}
	}
	if open != link {
		t.Fatalf("receipt button: %v", d.buttons)
	}
	if len(d.data("ss:")) != 0 || s.count("") != 0 {
		t.Fatal("saved or saveable before the sum was given")
	}
	// A sum with extra words is not taken; a plain one opens the draft.
	if r := s.say(s.tg, "45 000 ming non", false); strings.Contains(r.text, "Chiqim") {
		t.Fatalf("extra words taken as the sum: %q", r.text)
	}
	d = s.say(s.tg, "45 000,50", false)
	mustContain(t, d.text, "🧾 <b>Soliq cheki</b> · «Uy»", "➖ Chiqim: <b>45 000,50 soʻm</b>", "👛 Hisobni tanlang", "🏷 Oziq-ovqat", "🕓 bugun, 14:32")
	if len(d.data("ss:")) != 0 || s.count("") != 0 {
		t.Fatal("saved or saveable before an account was chosen")
	}
	var cashBtn string
	for _, b := range d.data("sb:") {
		if strings.HasSuffix(b, ":"+id64(s.cash)) {
			cashBtn = b
		}
	}
	r := s.press(s.tg, cashBtn)
	r = s.press(s.tg, r.data("ss:")[0])
	mustContain(t, r.text, "✅ Xarajat yozildi", "<b>45 000,50 soʻm</b>", "🏷 Oziq-ovqat", "👛 Naqd pul")
	tx := s.lastTx()
	if n := s.count(" AND id = $2 AND receipt_ref = $4 AND account_id = $3 AND occurred_at = '2026-11-15T09:32:05Z' AND amount_minor = 4500050", tx, s.cash, ref); n != 1 {
		t.Fatal("receipt transaction differs")
	}

	// The same receipt again, by its recorder: shown, not written, no sum asked.
	again := s.say(s.tg, link, false)
	mustContain(t, again.text, "Bu chek allaqachon yozilgan", "✅ Xarajat yozildi", "45 000,50")
	if s.count("") != 1 {
		t.Fatal("duplicate written")
	}

	// A child of the household cannot see that entry: only its existence.
	kidTg, _, kid := s.addMember("child", "Bola")
	kidAcc, err := s.svc.CreateAccount(context.Background(), s.user, s.hh, ledger.AccountCreate{Name: "Choʻntak", Type: "cash", OwnerMemberID: &kid})
	if err != nil {
		t.Fatal(err)
	}
	k := s.say(kidTg, link, false)
	if k.text != T("uz", msgReceiptAlreadyElse) || strings.Contains(k.text, "Naqd pul") {
		t.Fatalf("child duplicate: %q", k.text)
	}

	// A child records its own receipt (an /epi link) into its only account.
	k = s.say(kidTg, "https://ofd.soliq.uz/epi?t=EZ000000000102&r=777&c=20261115120000&s=420808230750", false)
	mustContain(t, k.text, "🧾 <b>Soliq cheki</b>", "QR kodda summa yoʻq")
	k = s.say(kidTg, "8000", false)
	mustContain(t, k.text, "<b>8 000 soʻm</b>", "👛 Choʻntak")
	r = s.press(kidTg, k.data("ss:")[0])
	mustContain(t, r.text, "✅ Xarajat yozildi", "👛 Choʻntak")
	if n := s.count(" AND account_id = $2 AND created_by = $3 AND receipt_ref = 'EZ000000000102:777:20261115120000:420808230750:epi'", kidAcc.ID, kid); n != 1 {
		t.Fatal("child's receipt not in its wallet")
	}

	// Other hosts are not receipts. A look-alike naming the host is refused
	// in one line; any other bare link is never an entry.
	before := s.count("")
	for _, bad := range []string{
		"https://ofd.soliq.uz.evil.example/check?t=UZ1&r=1&c=20261115143205&s=45000",
		"http://ofd.soliq.uz/check?t=UZ1&r=1&c=20261115143205&s=45000",
		"https://ofd.soliq.uz/check?t=UZ1&r=1&c=20261115143205",
	} {
		if r := s.say(s.tg, bad, false); r.text != T("uz", msgReceiptUnreadable) {
			t.Fatalf("%s: %q", bad, r.text)
		}
	}
	for _, l := range []string{"https://evil.example/check?t=UZ1&r=1&c=20261115143205&s=45000", "http://example.uz/5000"} {
		if r2 := s.say(s.tg, l, false); r2.text != T("uz", msgLinkNotEntry) || len(r2.data("ss:")) != 0 {
			t.Fatalf("a link became something: %q", r2.text)
		}
	}
	if n := s.count(" AND receipt_ref IS NOT NULL"); n != 2 || s.count("") != before {
		t.Fatalf("receipts: %d, %d transactions (was %d)", n, s.count(""), before)
	}
}

// classifySmart decides between a bank message, a receipt and a quick entry.
func TestClassifySmart(t *testing.T) {
	for text, want := range map[string]smartKind{
		bankKorzinka:                     smartBank,
		"Oplata 10 000 UZS, karta *1234": smartBank,
		"Покупка 45 000,00 сум\nКарта: 8600 **** **** 1234\nМесто: EVOS MAGIC CITY":    smartBank,
		"Oʻtkazma kelib tushdi: +1 500 000 UZS\nKimdan: ALIYEV VALI\n15.11.2026 10:00": smartBank,
		"Karta *1234 bloklandi 3 kunga":                              smartBankUnreadable,
		"💳 Karta: 1234\nBalans: 100":                                 smartBankUnreadable,
		"https://ofd.soliq.uz/check?t=A1&r=1&c=20261115143205&s=100": smartReceipt,
		"https://ofd.soliq.uz/":                                      smartReceiptUnreadable,
		// Quick entries stay quick entries.
		"150 ming bozor naqd":  smartNone,
		"taksi 25000 karta":    smartNone,
		"humo 100 ming bozor":  smartNone,
		"xarid 50000 soʻm":     smartNone,
		"+5 mln oylik":         smartNone,
		"toʻlov 30 000 sum":    smartNone,
		"uzcard 20 ming non":   smartNone,
		"https://evil.example": smartLinkOnly,
	} {
		if got := classifySmart(text, false); got != want {
			t.Errorf("%q: %d, want %d", text, got, want)
		}
	}
	// Forwarded, a readable notification without a card counts too.
	if got := classifySmart("Xarid 50 000 soʻm", true); got != smartBank {
		t.Errorf("forwarded: %d", got)
	}
}

// Draft callback data is parsed as strictly as the other ledger buttons.
func TestDraftCallbackParse(t *testing.T) {
	for data, valid := range map[string]bool{
		"ss:1:5": true, "sv:1:5": true, "sx:1:999999999": true, "sc:1:5:0": true, "sc:1:5:99": true,
		"sk:1:5:7": true, "sa:1:5": true, "sb:1:5:9223372036854775807": true,
		"sq:1:5": true, "sr:1:5:0": true, "sr:1:5:7": true,
		"sd:1:5:7": true, "sd:1:5:0": false, "sd:1:5": false, "sw:1:5": true, "sw:1:5:7": false,
		"ss:1:0": false, "ss:0:5": false, "ss:1:1000000000": false, "sc:1:1000000000:0": false,
		"sc:1:5:100": false, "sk:1:5:0": false, "sb:1:5:-1": false, "ss:1:5:6": false, "ss:1:x": false,
		"sq:1:5:1": false, "sr:1:5": false, "sr:1:5:-1": false,
		"sb:1:5:" + strings.Repeat("9", 20): false,
	} {
		_, known, ok := parseAction(data)
		if !known || ok != valid {
			t.Errorf("%q: known=%v valid=%v, want valid=%v", data, known, ok, valid)
		}
	}
}

// The drafts store: per-user, bounded, expiring.
func TestDraftsStore(t *testing.T) {
	now := time.Date(2026, 11, 15, 10, 0, 0, 0, time.UTC)
	s := NewDrafts(func() time.Time { return now })
	a, ok := s.Open(1, smartDraft{hh: 7, amount: 1})
	if !ok || a.token <= 0 || a.token >= maxDraftToken {
		t.Fatalf("open: %+v", a)
	}
	if _, ok := s.Get(2, 7, a.token); ok {
		t.Fatal("another user sees the draft")
	}
	if _, ok := s.Get(1, 8, a.token); ok {
		t.Fatal("another household matches")
	}
	for i := range draftsPerUser {
		s.Open(1, smartDraft{hh: 7, amount: int64(10 + i)})
	}
	if _, ok := s.Get(1, 7, a.token); ok {
		t.Fatal("oldest draft kept beyond the per-user limit")
	}
	b, _ := s.Open(1, smartDraft{hh: 7, amount: 99})
	b.amount = 100
	if !s.Put(1, b) {
		t.Fatal("put")
	}
	if got, _ := s.Get(1, 7, b.token); got.amount != 100 {
		t.Fatalf("put lost: %+v", got)
	}
	now = now.Add(draftTTL)
	if _, ok := s.Get(1, 7, b.token); ok || s.Put(1, b) || s.Close(1, b.token) {
		t.Fatal("expired draft still open")
	}
}

func syntheticPDF(lines ...string) []byte {
	var stream strings.Builder
	stream.WriteString("BT\n/F1 12 Tf\n")
	y := 750
	for _, line := range lines {
		esc := strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`).Replace(line)
		fmt.Fprintf(&stream, "1 0 0 1 40 %d Tm (%s) Tj\n", y, esc)
		y -= 20
	}
	stream.WriteString("ET\n")
	st := stream.String()
	objs := []string{
		"1 0 obj << /Type /Catalog /Pages 2 0 R >> endobj\n",
		"2 0 obj << /Type /Pages /Kids [3 0 R] /Count 1 >> endobj\n",
		"3 0 obj << /Type /Page /Parent 2 0 R /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >> endobj\n",
		"4 0 obj << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> endobj\n",
		fmt.Sprintf("5 0 obj << /Length %d >>\nstream\n%sendstream\nendobj\n", len(st), st),
	}
	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	offs := make([]int, len(objs)+1)
	for i, o := range objs {
		offs[i+1] = pdf.Len()
		pdf.WriteString(o)
	}
	xref := pdf.Len()
	fmt.Fprintf(&pdf, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for i := 1; i <= len(objs); i++ {
		fmt.Fprintf(&pdf, "%010d 00000 n \n", offs[i])
	}
	fmt.Fprintf(&pdf, "trailer << /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return pdf.Bytes()
}

func (s *smartFx) sendPDF(tg int64, fileID string, size int64, body []byte) sentMsg {
	s.t.Helper()
	if body != nil {
		s.api.mu.Lock()
		s.api.files[fileID] = body
		s.api.mu.Unlock()
		if size == 0 {
			size = int64(len(body))
		}
	}
	s.msg++
	s.post(map[string]any{"message": map[string]any{
		"message_id": s.msg, "date": 1,
		"chat": map[string]any{"id": tg, "type": "private"},
		"from": map[string]any{"id": tg, "is_bot": false, "first_name": "U"},
		"document": map[string]any{
			"file_id":   fileID,
			"file_name": "chek.pdf",
			"mime_type": "application/pdf",
			"file_size": size,
		},
	}})
	calls := s.api.take("sendMessage")
	if len(calls) != 1 {
		s.t.Fatalf("pdf %s: %d messages sent", fileID, len(calls))
	}
	return decodeSent(s.t, calls[0])
}

// PDF receipt upload in Telegram: parses cashback, pre-selects ewallet cashback
// account, allows switching/saving, warns on exact & soft duplicates, handles
// oversized and unreadable PDFs without leaking content to logs.
func TestBotPDFReceiptAndCashback(t *testing.T) {
	s := newSmartFx(t)
	ctx := context.Background()
	cbAcc, err := s.svc.CreateAccount(ctx, s.user, s.hh, ledger.AccountCreate{
		Name: "Keshbek hamyoni", Type: "ewallet", Currency: "UZS", OpeningBalanceMinor: 0,
	})
	if err != nil {
		t.Fatal(err)
	}

	pdf1 := syntheticPDF(
		"Karta: ****1234",
		"To'lovchi: Test Customer",
		"Sotuvchi: Synth Market",
		"To'lov summasi: 50 000.00 UZS",
		"Keshbek: 1 000.00 UZS",
		"Sana: 15.11.2026 14:30",
		"Tranzaktsiya: synth-pdf-bot-1",
	)
	msg := s.sendPDF(s.tg, "pdf1", 0, pdf1)
	if !strings.Contains(msg.text, "50 000") || !strings.Contains(msg.text, "Keshbek hamyoni") {
		t.Fatalf("draft view unexpected: %q", msg.text)
	}
	cbBtns := msg.data(cbDraftCashbackAccs + ":")
	if len(cbBtns) != 1 {
		t.Fatalf("expected cashback button, got %v", msg.buttons)
	}
	picker := s.press(s.tg, cbBtns[0])
	setOpts := picker.data(cbDraftSetCashbackAcc + ":")
	if len(setOpts) < 2 {
		t.Fatalf("expected cashback account options + skip, got %v", picker.buttons)
	}
	// Toggle skip ("...:0"), then restore cashback wallet.
	skipped := s.press(s.tg, cbData(cbDraftSetCashbackAcc, s.hh, parseDraftToken(t, cbBtns[0]), 0))
	if !strings.Contains(skipped.text, T(defaultLocale, msgDraftCashbackSkip)) {
		t.Fatalf("expected skip label, got %q", skipped.text)
	}
	restored := s.press(s.tg, cbData(cbDraftSetCashbackAcc, s.hh, parseDraftToken(t, cbBtns[0]), cbAcc.ID))
	saveBtns := restored.data(cbDraftSave + ":")
	if len(saveBtns) != 1 {
		t.Fatalf("expected save button, got %v", restored.buttons)
	}
	saved := s.press(s.tg, saveBtns[0])
	if !saved.edited || !strings.Contains(saved.text, "50 000") {
		t.Fatalf("unexpected save result: %+v", saved)
	}

	txs, err := s.svc.ListTransactions(ctx, s.user, s.hh, ledger.Filter{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(txs.Items) != 3 {
		t.Fatalf("want 3 transactions (opening + expense + cashback), got %d", len(txs.Items))
	}
	var expID, cbRelID int64
	for _, it := range txs.Items {
		if it.Type == ledger.TypeExpense {
			expID = it.ID
		}
		if it.Type == ledger.TypeIncome && it.RelatedID != nil {
			cbRelID = *it.RelatedID
		}
	}
	if expID == 0 || cbRelID != expID {
		t.Fatalf("cashback relation mismatch: expID=%d cbRelID=%d", expID, cbRelID)
	}
	gotAcc, err := s.svc.GetAccount(ctx, s.user, s.hh, cbAcc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if gotAcc.BalanceMinor != 100_000 {
		t.Fatalf("cashback balance = %d, want 100000", gotAcc.BalanceMinor)
	}

	// Same PDF uploaded again returns already recorded without opening draft.
	dupExact := s.sendPDF(s.tg, "pdf1", 0, pdf1)
	if !strings.Contains(dupExact.text, T(defaultLocale, msgBankAlready)) {
		t.Fatalf("expected exact duplicate notice, got %q", dupExact.text)
	}

	// Different receipt ref, same amount & close time => draft with soft duplicate warning.
	pdf2 := syntheticPDF(
		"Karta: ****1234",
		"Sotuvchi: Synth Market",
		"To'lov summasi: 50 000.00 UZS",
		"Sana: 15.11.2026 14:32",
		"Tranzaktsiya: synth-pdf-bot-2",
	)
	softDup := s.sendPDF(s.tg, "pdf2", 0, pdf2)
	if !strings.Contains(softDup.text, "Dublikat") && !strings.Contains(softDup.text, "oʻxshash") {
		t.Fatalf("expected soft duplicate warning, got %q", softDup.text)
	}

	// Oversized PDF refused before download.
	big := s.sendPDF(s.tg, "bigpdf", int64(smartentry.MaxPDFBytes)+1, nil)
	if big.text != T(defaultLocale, msgPDFTooLarge) {
		t.Fatalf("expected too-large message, got %q", big.text)
	}

	// Corrupt PDF returns unreadable message without logging body.
	bad := s.sendPDF(s.tg, "badpdf", 0, []byte("not-a-pdf SynthSecretMarker"))
	if !strings.Contains(bad.text, "PDF") {
		t.Fatalf("expected pdf unreadable message, got %q", bad.text)
	}
	if strings.Contains(s.logText(), "SynthSecretMarker") {
		t.Fatal("corrupt PDF payload leaked into logs")
	}
}

func TestBotHumoP2PAndPushedDraft(t *testing.T) {
	s := newSmartFx(t)

	// 1. HUMO "Amaliyot" P2P message shows the P2P transfer hint on the draft.
	p2p := "💸 Amaliyot\n➖ 100.500,00 UZS\n📍 BRB P2P HUMODAN HUMO\n💳 HUMOCARD *1234\n🕒 19:46 26.11.2026\n💰 949.500,00 UZS"
	m := s.say(s.tg, p2p, true)
	if !strings.Contains(m.text, "100 500") || !strings.Contains(m.text, "P2P") || len(m.data("ss:")) != 1 {
		t.Fatalf("p2p draft: %+v", m)
	}

	// 2. DeliverBankDraft (phone ingest) pushes an interactive draft to the user's chat.
	draft, err := s.svc.DraftBankMessage(context.Background(), s.user, s.hh,
		"💸 To'lov\n➖ 55.000,00 UZS\n📍 CLICK KOMMUNAL>TASHK\n💳 HUMOCARD *1234\n🕒 09:32 26.11.2026\n💰 1.256.276,28 UZS")
	if err != nil {
		t.Fatal(err)
	}
	delivered, err := s.bot.DeliverBankDraft(context.Background(), s.tg, s.user, s.hh, "uz", draft)
	if err != nil || !delivered {
		t.Fatalf("DeliverBankDraft: delivered=%v err=%v", delivered, err)
	}
	calls := s.api.take("sendMessage")
	if len(calls) != 1 {
		t.Fatalf("expected 1 pushed draft, got %d", len(calls))
	}
	pushed := decodeSent(t, calls[0])
	if !strings.Contains(pushed.text, "55 000") || len(pushed.data("ss:")) != 1 {
		t.Fatalf("pushed draft: %+v", pushed)
	}
}

func parseDraftToken(t *testing.T, data string) int64 {
	t.Helper()
	parts := strings.Split(data, ":")
	if len(parts) < 3 {
		t.Fatalf("bad callback %q", data)
	}
	v, err := strconv.ParseInt(parts[2], 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
