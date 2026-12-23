package bot

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/config"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/rates"
)

var dbChatSeq = func() func() int64 {
	var n int64 = -1_009_000_000
	return func() int64 { n--; return n }
}()

// planDBFx is a real household with a bot that has every 4-bosqich service,
// on the fake form API, and the scheduler, all on one clock.
type planDBFx struct {
	*dbFx
	api   *formAPI
	bot   *Bot
	plan  *planning.Service
	sched *notify.Scheduler
	now   time.Time
	chat  int64
}

func newPlanDBFx(t *testing.T, now string) *planDBFx {
	t.Helper()
	pf := &planDBFx{chat: dbChatSeq()}
	pf.now, _ = time.Parse(time.RFC3339, now)
	clock := func() time.Time { return pf.now }
	pf.dbFx = newDBFx(t, clock)
	var url string
	pf.api, url = newFormAPI(t)
	pf.plan = &planning.Service{Store: pf.st, Now: clock}
	var err error
	pf.bot, err = New(Config{Token: "1:x", Mode: config.TelegramWebhook, WebhookSecret: "s", PublicBaseURL: "https://r.example", APIServerURL: url},
		Services{Ledger: pf.svc, Data: &DBData{Store: pf.st}, Planning: pf.plan, Chats: &DBChats{Store: pf.st}, Rates: &rates.Service{Store: pf.st}},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	pf.bot.money.Now = clock
	pf.bot.username = "rozgor_bot"
	pf.bot.ready.Store(true)
	pf.m = pf.bot.money
	pf.sched = &notify.Scheduler{Store: pf.st, Notifier: pf.bot, Now: clock}
	return pf
}

func (pf *planDBFx) group(tg int64, chat int64, text string) (reply, bool) {
	pf.t.Helper()
	pf.msg++
	r, ok, err := pf.m.Group(context.Background(), GroupIncoming{ChatID: chat, ChatTitle: "Oila", MessageID: pf.msg, From: auth.TelegramUser{ID: tg}, Text: text, BotUsername: "rozgor_bot"})
	if err != nil {
		pf.t.Fatalf("%q: %v", text, err)
	}
	return r, ok
}

func (pf *planDBFx) expense(cat string, amount int64, acc int64, at string) {
	pf.t.Helper()
	tm, _ := time.Parse(time.RFC3339, at)
	if _, _, err := pf.svc.CreateTransaction(context.Background(), pf.user, pf.hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: amount, AccountID: acc, CategoryID: pf.cats[cat], OccurredAt: &tm, Note: "maxfiy izoh",
	}); err != nil {
		pf.t.Fatal(err)
	}
}

func (pf *planDBFx) drain() {
	pf.t.Helper()
	drainQueue(pf.t, pf.sched)
}

// drainQueue delivers in both lanes until nothing is due, however much that
// is: the package's tests share one database, so every household they opened
// gets its rows too, and documents go out one per round.
func drainQueue(t *testing.T, s *notify.Scheduler) {
	t.Helper()
	for range 2000 {
		sent, failed, err := s.Deliver(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if sent+failed == 0 {
			return
		}
	}
	t.Fatal("the queue never empties")
}

// run enqueues the planning rows due now and delivers them; it returns the
// calls of method addressed to chat.
func (pf *planDBFx) run(method string, chat int64) []apiCall {
	pf.t.Helper()
	if _, err := pf.sched.EnqueuePlanning(context.Background()); err != nil {
		pf.t.Fatal(err)
	}
	pf.drain()
	var out []apiCall
	for _, c := range pf.api.take(method) {
		if c.fields["chat_id"] == strconv.FormatInt(chat, 10) {
			out = append(out, c)
		}
	}
	return out
}

func TestDBGroupReportsBudgetAlertAndBackup(t *testing.T) {
	ctx := context.Background()
	pf := newPlanDBFx(t, "2026-10-20T07:00:00Z")
	usd, err := pf.svc.CreateAccount(ctx, pf.user, pf.hh, ledger.AccountCreate{Name: "Dollar", Type: "cash", Currency: "USD", OwnerMemberID: &pf.member})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pf.st.Pool.Exec(ctx, "INSERT INTO exchange_rates (rate_on, currency, uzs_per_unit) VALUES ('2026-10-31', 'USD', 12734.56) ON CONFLICT DO NOTHING"); err != nil {
		t.Fatal(err)
	}
	pf.expense("food", 300_000_00, pf.cash, "2026-10-05T07:00:00Z")
	pf.expense("transport", 100_000_00, pf.cash, "2026-10-06T07:00:00Z")
	pf.expense("food", 20_00, usd.ID, "2026-10-07T07:00:00Z")
	food := pf.cats["food"]
	if _, err := pf.plan.CreateBudget(ctx, pf.user, pf.hh, planning.BudgetCreate{CategoryID: &food, AmountMinor: ptr(int64(250_000_00))}); err != nil {
		t.Fatal(err)
	}
	// A second owner (gets the backup too).
	owner2Tg := dbTgSeq.Add(1)
	owner2 := dbScalar(t, pf.st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'O2') RETURNING id", owner2Tg)
	dbScalar(t, pf.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', 'Ona') RETURNING id", pf.hh, owner2)

	// The owner links the group in it.
	r, ok := pf.group(pf.tg, pf.chat, "/ulash")
	if !ok || !strings.Contains(r.Text, "«Uy» xonadoniga ulandi") {
		t.Fatalf("link: %+v", r)
	}
	if n := dbScalar(t, pf.st, "SELECT count(*) FROM household_chats WHERE household_id = $1 AND chat_id = $2 AND title = 'Oila'", pf.hh, pf.chat); n != 1 {
		t.Fatal("not linked")
	}

	// The budget alert goes to the group, once.
	msgs := pf.run("sendMessage", pf.chat)
	if len(msgs) != 1 {
		t.Fatalf("alert: %+v", msgs)
	}
	mustContain(t, msgs[0].fields["text"], "🛑 <b>Byudjet limiti tugadi: Oziq-ovqat</b> · «Uy»", "Sarflandi: <b>300 000 soʻm</b> / 250 000 soʻm (120%)",
		"Limitdan <b>50 000 soʻm</b> oshdi.", "📅 Oy tugashiga 12 kun qoldi (bugun bilan).")
	if msgs[0].fields["reply_markup"] != "" {
		t.Fatal("buttons in the group")
	}
	for _, owner := range []int64{pf.tg, owner2Tg} {
		if len(pf.run("sendMessage", owner)) != 0 {
			t.Fatal("the alert also went to an owner")
		}
	}
	pf.now = pf.now.Add(10 * time.Minute)
	if msgs := pf.run("sendMessage", pf.chat); len(msgs) != 0 {
		t.Fatalf("alert repeated: %+v", msgs)
	}

	// 1 November, 09:30 in Tashkent: the October report to the group.
	pf.now = time.Date(2026, 11, 1, 4, 30, 0, 0, time.UTC)
	msgs = pf.run("sendMessage", pf.chat)
	if len(msgs) != 1 {
		t.Fatalf("report: %+v", msgs)
	}
	text := msgs[0].fields["text"]
	mustContain(t, text, "📊 <b>Oylik hisobot: oktyabr 2026</b> · «Uy»",
		"Xarajat: <b>400 000 soʻm · 20 USD</b>",
		"≈ Soʻmda: xarajat <b>~654 691 soʻm</b>", "Markaziy bank kursi, 31-oktyabr 2026",
		"<b>Eng koʻp xarajat (soʻm)</b>\n1. Oziq-ovqat — 300 000 soʻm (75%)\n2. Transport — 100 000 soʻm (25%)",
		"<b>Kim qancha sarfladi</b>\n• Ega: 400 000 soʻm · 20 USD",
		"<b>Byudjetlar</b> — 1 tadan 0 tasida limit saqlandi", "🛑 Oziq-ovqat: 300 000 / 250 000 soʻm — 50 000 soʻm oshdi")
	if strings.Contains(text, "maxfiy izoh") || strings.Contains(text, "Naqd pul") {
		t.Fatalf("the group sees notes or accounts:\n%s", text)
	}
	showText(t, "DB monthly_report (guruh)", text)
	if len(pf.run("sendMessage", pf.tg)) != 0 {
		t.Fatal("the report also went privately")
	}

	// 10:30: the backup document to each owner, with no secrets in it.
	pf.now = time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)
	if _, err := pf.sched.EnqueuePlanning(ctx); err != nil {
		t.Fatal(err)
	}
	pf.drain()
	docs := map[string]apiCall{}
	for _, c := range pf.api.take("sendDocument") {
		docs[c.fields["chat_id"]] = c
	}
	for _, owner := range []int64{pf.tg, owner2Tg} {
		d, ok := docs[id64(owner)]
		if !ok {
			t.Fatalf("no backup for owner %d: %v", owner, docs)
		}
		if d.fileName != "rozgor-nusxa-"+id64(pf.hh)+"-20261101.json" || !strings.Contains(d.fields["caption"], "«Uy» xonadonining oylik nusxasi") {
			t.Fatalf("backup: %q %q", d.fileName, d.fields["caption"])
		}
		var doc map[string]any
		if err := json.Unmarshal([]byte(d.file), &doc); err != nil || doc["format"] != planning.ExportFormat {
			t.Fatalf("backup body: %v", err)
		}
		for _, secret := range []string{id64(pf.tg), id64(owner2Tg), id64(pf.chat), "telegram", "session", "token"} {
			if strings.Contains(d.file, secret) {
				t.Fatalf("the backup contains %q", secret)
			}
		}
	}
	if len(docs) != 2 {
		// other households of this package may get theirs too; ours are two
		n := 0
		for k := range docs {
			if k == id64(pf.tg) || k == id64(owner2Tg) {
				n++
			}
		}
		if n != 2 {
			t.Fatalf("backups: %v", docs)
		}
	}
}

func TestDBReportWithoutGroupGoesToOwners(t *testing.T) {
	pf := newPlanDBFx(t, "2026-10-20T07:00:00Z")
	pf.expense("food", 50_000_00, pf.cash, "2026-10-05T07:00:00Z")
	pf.now = time.Date(2026, 11, 1, 4, 30, 0, 0, time.UTC)
	msgs := pf.run("sendMessage", pf.tg)
	if len(msgs) != 1 || !strings.Contains(msgs[0].fields["text"], "Oylik hisobot: oktyabr 2026") || !strings.Contains(msgs[0].fields["reply_markup"], "web_app") {
		t.Fatalf("private report: %+v", msgs)
	}
	mustContain(t, msgs[0].fields["text"], "Xarajat: <b>50 000 soʻm</b>")
}

// The October report, sent on 1 November, compares October with July to
// September (whole months) through the real planning service.
func TestDBMonthlyReportUnusual(t *testing.T) {
	pf := newPlanDBFx(t, "2026-10-20T07:00:00Z")
	for _, on := range []string{"2026-07-05T07:00:00Z", "2026-08-05T07:00:00Z", "2026-09-30T18:30:00Z"} { // the last: 23:30 in Tashkent
		pf.expense("food", 100_000_00, pf.cash, on)
	}
	pf.expense("food", 300_000_00, pf.cash, "2026-10-05T07:00:00Z")
	pf.expense("transport", 50_000_00, pf.cash, "2026-10-06T07:00:00Z") // no history: not "more than usual"
	pf.now = time.Date(2026, 11, 1, 4, 30, 0, 0, time.UTC)
	msgs := pf.run("sendMessage", pf.tg)
	if len(msgs) != 1 {
		t.Fatalf("report: %+v", msgs)
	}
	text := msgs[0].fields["text"]
	mustContain(t, text, "2. Transport — 50 000 soʻm (14%)\n\n<b>Odatdagidan koʻp</b>\n1. Oziq-ovqat — 300 000 soʻm, odatda 100 000 soʻm (+200%)\n\n<b>Kim qancha sarfladi</b>")
	showText(t, "DB monthly_report (odatdagidan koʻp)", text)
}

func TestDBRemovedBotUnlinksAndStops(t *testing.T) {
	ctx := context.Background()
	pf := newPlanDBFx(t, "2026-10-20T07:00:00Z")
	pf.expense("food", 300_000_00, pf.cash, "2026-10-05T07:00:00Z")
	food := pf.cats["food"]
	if _, err := pf.plan.CreateBudget(ctx, pf.user, pf.hh, planning.BudgetCreate{CategoryID: &food, AmountMinor: ptr(int64(100_000_00))}); err != nil {
		t.Fatal(err)
	}
	if _, ok := pf.group(pf.tg, pf.chat, "/ulash"); !ok {
		t.Fatal("not linked")
	}
	pf.api.answers[id64(pf.chat)] = `{"ok":false,"error_code":403,"description":"Forbidden: bot was kicked from the group chat"}`
	if _, err := pf.sched.EnqueuePlanning(ctx); err != nil {
		t.Fatal(err)
	}
	pf.drain()
	var toGroup, toOwner []apiCall
	for _, c := range pf.api.take("sendMessage") {
		switch c.fields["chat_id"] {
		case id64(pf.chat):
			toGroup = append(toGroup, c)
		case id64(pf.tg):
			toOwner = append(toOwner, c)
		}
	}
	if len(toGroup) != 1 {
		t.Fatalf("attempts: %+v", toGroup)
	}
	// The group cannot receive it: the owner gets the alert privately, once.
	if len(toOwner) != 1 || !strings.Contains(toOwner[0].fields["text"], "Byudjet limiti tugadi") {
		t.Fatalf("owner fallback: %+v", toOwner)
	}
	if msgs := pf.run("sendMessage", pf.tg); len(msgs) != 0 {
		t.Fatalf("owner fallback repeated: %+v", msgs)
	}
	if n := dbScalar(t, pf.st, "SELECT count(*) FROM household_chats WHERE household_id = $1", pf.hh); n != 0 {
		t.Fatal("still linked")
	}
	var attempts int
	if err := pf.st.Pool.QueryRow(ctx, "SELECT attempts FROM notifications WHERE chat_id = $1", pf.chat).Scan(&attempts); err != nil || attempts != notify.DefaultMaxAttempts {
		t.Fatalf("attempts %d %v", attempts, err)
	}
	pf.now = pf.now.Add(6 * time.Hour)
	if msgs := pf.run("sendMessage", pf.chat); len(msgs) != 0 {
		t.Fatalf("retried: %+v", msgs)
	}
	// Telegram's own report of the removal does the same (here: nothing left).
	if ok, err := planning.ForgetChat(ctx, pf.st, pf.chat); ok || err != nil {
		t.Fatalf("forget again: %v %v", ok, err)
	}
	// Relinking and a migration through the webhook keep it right.
	if _, ok := pf.group(pf.tg, pf.chat, "/ulash"); !ok {
		t.Fatal("relink")
	}
	newID := dbChatSeq()
	pf.bot.webhook(t, `{"update_id":3,"message":{"message_id":9,"date":1,"chat":{"id":`+id64(pf.chat)+`,"type":"group"},"migrate_to_chat_id":`+id64(newID)+`}}`)
	if n := dbScalar(t, pf.st, "SELECT count(*) FROM household_chats WHERE household_id = $1 AND chat_id = $2", pf.hh, newID); n != 1 {
		t.Fatal("not moved")
	}
}

func TestDBCSVThroughBot(t *testing.T) {
	ctx := context.Background()
	pf := newPlanDBFx(t, "2026-11-15T07:00:00Z")
	pf.expense("food", 150_000_00, pf.cash, "2026-11-10T07:00:00Z")
	from, to := time.Date(2026, 10, 31, 19, 0, 0, 0, time.UTC), time.Date(2026, 11, 15, 19, 0, 0, 0, time.UTC)
	if err := pf.plan.SendTransactionsCSV(ctx, pf.user, pf.hh, from, to); err != nil {
		t.Fatal(err)
	}
	pf.drain()
	var got []apiCall
	for _, c := range pf.api.take("sendDocument") {
		if c.fields["chat_id"] == id64(pf.tg) {
			got = append(got, c)
		}
	}
	if len(got) != 1 || got[0].fileName != "rozgor-amallar-20261101-20261115.csv" || !strings.HasPrefix(got[0].file, "\xef\xbb\xbfSana;") ||
		!strings.Contains(got[0].file, "150000,00") || !strings.Contains(got[0].fields["caption"], "«Uy» · amallar") {
		t.Fatalf("csv: %+v", got)
	}
	// Another household's user cannot ask for ours.
	other := newDBFx(t, func() time.Time { return pf.now })
	if err := pf.plan.SendTransactionsCSV(ctx, other.user, pf.hh, from, to); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("cross-household: %v", err)
	}
	if err := pf.plan.SendTransactionsCSV(ctx, pf.user, pf.hh, to, from); err == nil {
		t.Fatal("reversed range accepted")
	}
}

func TestDBGroupCraftedInput(t *testing.T) {
	ctx := context.Background()
	pf := newPlanDBFx(t, "2026-11-15T07:00:00Z")
	if _, ok := pf.group(pf.tg, pf.chat, "/ulash"); !ok {
		t.Fatal("link")
	}
	pf.expense("food", 10_000_00, pf.cash, "2026-11-10T07:00:00Z")
	other := newDBFx(t, func() time.Time { return pf.now })
	linked := func() int64 {
		return dbScalar(t, pf.st, "SELECT count(*) FROM household_chats WHERE household_id = $1 AND chat_id = $2", pf.hh, pf.chat)
	}
	// Another household's owner in our group: cannot read, unlink or take it over.
	if _, ok := pf.group(other.tg, pf.chat, "/hisobot"); ok {
		t.Fatal("a stranger got the report")
	}
	if _, ok := pf.group(other.tg, pf.chat, "/byudjet"); ok {
		t.Fatal("a stranger got the budgets")
	}
	if r, _ := pf.group(other.tg, pf.chat, "/uzish"); r.Text != T("uz", msgGroupNotLinkedYours) || linked() != 1 {
		t.Fatalf("stranger unlink: %+v", r)
	}
	if r, _ := pf.group(other.tg, pf.chat, "/ulash"); r.Text != T("uz", msgGroupLinkedElsewhere) || linked() != 1 {
		t.Fatalf("stranger link: %+v", r)
	}
	// Crafted presses: our household id, theirs pointing at our group.
	for _, d := range []string{"gl:" + id64(pf.hh), "gl:" + id64(other.hh)} {
		res, err := pf.m.GroupCallback(ctx, GroupCallback{From: auth.TelegramUser{ID: other.tg}, Data: d, ChatID: pf.chat})
		if err != nil || res.Edit != nil || linked() != 1 {
			t.Fatalf("%s: %+v %v", d, res, err)
		}
	}
	// Their own group cannot be linked to our household either.
	theirChat := dbChatSeq()
	res, err := pf.m.GroupCallback(ctx, GroupCallback{From: auth.TelegramUser{ID: other.tg}, Data: "gl:" + id64(pf.hh), ChatID: theirChat})
	if err != nil || res.Edit != nil || dbScalar(t, pf.st, "SELECT count(*) FROM household_chats WHERE chat_id = $1", theirChat) != 0 {
		t.Fatalf("their chat: %+v %v", res, err)
	}
	// A viewer of ours reads; an adult cannot unlink.
	viewerTg := dbTgSeq.Add(1)
	viewer := dbScalar(t, pf.st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'V') RETURNING id", viewerTg)
	dbScalar(t, pf.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'viewer', 'Koʻruvchi') RETURNING id", pf.hh, viewer)
	r, ok := pf.group(viewerTg, pf.chat, "/hisobot")
	if !ok {
		t.Fatal("viewer got nothing")
	}
	mustContain(t, r.Text, "Shu oy: 1–15-noyabr", "Xarajat: <b>10 000 soʻm</b>", "1. Oziq-ovqat — 10 000 soʻm (100%)")
	if strings.Contains(r.Text, "maxfiy izoh") {
		t.Fatal("a note in the group")
	}
	if r, _ := pf.group(viewerTg, pf.chat, "/uzish"); !strings.Contains(r.Text, "faqat «Uy» xonadoni boshligʻi") || linked() != 1 {
		t.Fatalf("viewer unlink: %+v", r)
	}
	// The owner unlinks.
	if r, _ := pf.group(pf.tg, pf.chat, "/uzish"); !strings.Contains(r.Text, "uzildi") || linked() != 0 {
		t.Fatalf("unlink: %+v", r)
	}
	// /byudjet and /maqsad privately, and the extra line after an expense.
	if _, err := pf.plan.CreateBudget(ctx, pf.user, pf.hh, planning.BudgetCreate{AmountMinor: ptr(int64(1_600_000_00))}); err != nil {
		t.Fatal(err)
	}
	r = pf.send("taksi 25000")
	mustContain(t, r.Text, "💡 Bugun yana <b>97 812,50 soʻm</b> sarflash mumkin (umumiy limit)")
	mustContain(t, pf.send("/byudjet").Text, "✅ Umumiy limit: 35 000 / 1 600 000 soʻm (2%)")
	mustContain(t, pf.send("/maqsad").Text, "Hali maqsad yoʻq")
}
