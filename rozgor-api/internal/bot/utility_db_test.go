package bot

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/config"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

// utilFx is notifyFx with the utility service wired into the bot.
type utilFx struct {
	*notifyFx
	us   *utility.Service
	prop int64
	msg  int
}

func newUtilFx(t *testing.T, now string) *utilFx {
	t.Helper()
	nf := newNotifyFx(t, now)
	clock := func() time.Time { return nf.now }
	uf := &utilFx{notifyFx: nf, us: &utility.Service{Store: nf.st, Now: clock, BotEnabled: func() bool { return true }}, msg: 100}
	b, err := New(Config{Token: "1:x", Mode: config.TelegramWebhook, WebhookSecret: "s", PublicBaseURL: "https://r.example", APIServerURL: nf.apiURL},
		Services{Ledger: nf.svc, Data: &DBData{Store: nf.st}, Utilities: uf.us}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	b.money.Now = clock
	b.money.Dialogs = NewDialogs(clock)
	b.money.Dialogs.started = nf.now.Add(-time.Hour)
	b.ready.Store(true)
	nf.bot = b
	nf.sched.Notifier = b
	p, err := uf.us.CreateProperty(context.Background(), nf.user, nf.hh, utility.PropertyInput{Name: ptr("Hovli")})
	if err != nil {
		t.Fatal(err)
	}
	uf.prop = p.ID
	nf.drain()
	return uf
}

// message posts a private message (text, or a photo when photo != "") from tg through the webhook.
func (uf *utilFx) message(tg int64, text, photo string) []string {
	uf.t.Helper()
	uf.msg++
	id := strconv.FormatInt(tg, 10)
	body := map[string]any{
		"message_id": uf.msg, "date": 0,
		"chat": map[string]any{"id": tg, "type": "private"},
		"from": map[string]any{"id": tg, "is_bot": false, "first_name": "U"},
	}
	if photo != "" {
		body["photo"] = []map[string]any{
			{"file_id": "small-" + photo, "file_unique_id": "s", "width": 90, "height": 90},
			{"file_id": photo, "file_unique_id": "b", "width": 1280, "height": 960},
		}
	} else {
		body["text"] = text
	}
	b, _ := json.Marshal(map[string]any{"update_id": uf.msg, "message": body})
	_ = id
	r := httptest.NewRequest("POST", "/tg/webhook", strings.NewReader(string(b)))
	r.Header.Set("X-Telegram-Bot-Api-Secret-Token", "s")
	w := httptest.NewRecorder()
	uf.bot.WebhookHandler().ServeHTTP(w, r)
	if w.Code != 200 {
		uf.t.Fatalf("webhook: %d", w.Code)
	}
	return uf.api.take()
}

var anyButtonRe = regexp.MustCompile(`"callback_data":"([a-z]{2}:[0-9:]+)"`)

// button finds the callback data with prefix op in the calls.
func findButton(t *testing.T, calls []string, op string) string {
	t.Helper()
	for _, c := range calls {
		for _, m := range anyButtonRe.FindAllStringSubmatch(c, -1) {
			if strings.HasPrefix(m[1], op+":") {
				return m[1]
			}
		}
	}
	t.Fatalf("no %s button in %v", op, calls)
	return ""
}

func joined(calls []string) string { return strings.Join(calls, "\n") }

func TestDBRuleReminderPaidThroughBot(t *testing.T) {
	// 09:30 on 15 November in Tashkent: the due-day reminder of a rule due today.
	uf := newUtilFx(t, "2026-11-15T04:30:00Z")
	ctx := context.Background()
	rule, err := uf.us.CreateRule(ctx, uf.user, uf.hh, utility.RuleInput{
		Title: ptr("Ijara"), Kind: ptr("expense"), AmountMinor: httpx.Optional[int64]{Set: true, Value: 300_000_000},
		CategoryID: ptr(uf.cats["other_expense"]), Frequency: ptr("monthly"), DayOfMonth: httpx.Optional[int32]{Set: true, Value: 15},
	})
	if err != nil || rule.NextDueOn != "2026-11-15" {
		t.Fatalf("%+v %v", rule, err)
	}
	if _, err := uf.sched.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	_, _, calls := uf.deliver()
	msgs := sentTo(calls, uf.tg)
	if len(msgs) != 1 {
		t.Fatalf("reminder: %v", calls)
	}
	mustContain(t, msgs[0], "Bugun toʻlov kuni: Ijara", "3 000 000 soʻm", "bugun, 15-noyabr")
	pay := findButton(t, msgs, "rp")
	if pay != "rp:"+ref(uf.hh, rule.ID)+":20261115" {
		t.Fatalf("%s", pay)
	}
	calls = uf.pressWebhook(uf.tg, pay)
	mustContain(t, joined(calls), "toʻlov yozildi", "Keyingi muddat: <b>15-dekabr</b>")
	count := func() int64 {
		return dbScalar(t, uf.st, "SELECT count(*) FROM transactions WHERE recurring_rule_id = $1 AND recurring_due_on = '2026-11-15' AND amount_minor = 300000000", rule.ID)
	}
	if count() != 1 {
		t.Fatal("not recorded for that due date")
	}
	var next string
	if err := uf.st.Pool.QueryRow(ctx, "SELECT next_due_on::text FROM recurring_rules WHERE id = $1", rule.ID).Scan(&next); err != nil || next != "2026-12-15" {
		t.Fatalf("next %s %v", next, err)
	}
	// Pressing again changes nothing.
	calls = uf.pressWebhook(uf.tg, pay)
	mustContain(t, joined(calls), "allaqachon yozilgan")
	if count() != 1 || dbScalar(t, uf.st, "SELECT count(*) FROM transactions WHERE recurring_rule_id = $1", rule.ID) != 1 {
		t.Fatal("recorded twice")
	}
	// The overdue reminder two days later is dropped: the rule moved on.
	uf.now = time.Date(2026, 11, 17, 4, 30, 0, 0, time.UTC)
	if _, err := uf.sched.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, calls := uf.deliver(); len(sentTo(calls, uf.tg)) != 0 {
		t.Fatalf("paid rule reminded: %v", calls)
	}
}

func TestDBBillReminderAnsweredInBot(t *testing.T) {
	// 09:30 on 15 November: the "day before" reminder of a 16 November bill.
	uf := newUtilFx(t, "2026-11-15T04:30:00Z")
	ctx := context.Background()
	svc, err := uf.us.CreateService(ctx, uf.user, uf.hh, utility.ServiceInput{
		PropertyID: &uf.prop, Kind: ptr("electricity"), Provider: ptr("Hududiy elektr tarmoqlari"), AccountNumber: ptr("1234567"),
		BillingDay: httpx.Optional[int32]{Set: true, Value: 16},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uf.sched.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	_, _, calls := uf.deliver()
	msgs := sentTo(calls, uf.tg)
	if len(msgs) != 1 {
		t.Fatalf("reminder: %v", calls)
	}
	mustContain(t, msgs[0], "Ertaga toʻlov kuni: Elektr", "Hududiy elektr tarmoqlari", "1234567", "hali yozilmagan")
	calls = uf.pressWebhook(uf.tg, findButton(t, msgs, "ub"))
	if p := sentTo(calls, uf.tg); len(p) != 1 || !strings.Contains(p[0], "qancha toʻladingiz") {
		t.Fatalf("prompt: %v", calls)
	}
	calls = uf.message(uf.tg, "185 000", "")
	mustContain(t, joined(calls), "<b>Elektr</b> toʻlovi yozildi", "javob sifatida qabul qilindi")
	if n := dbScalar(t, uf.st, "SELECT count(*) FROM transactions WHERE utility_service_id = $1 AND amount_minor = 18500000 AND type = 'expense'", svc.ID); n != 1 {
		t.Fatalf("linked payments: %d", n)
	}
	// The next day's reminder is dropped as paid.
	uf.now = time.Date(2026, 11, 16, 4, 30, 0, 0, time.UTC)
	if _, err := uf.sched.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, calls := uf.deliver(); len(sentTo(calls, uf.tg)) != 0 {
		t.Fatalf("paid bill reminded: %v", calls)
	}
	// And plain text with the word links to the only electricity service.
	uf.message(uf.tg, "svet 20 ming", "")
	if n := dbScalar(t, uf.st, "SELECT count(*) FROM transactions WHERE utility_service_id = $1", svc.ID); n != 2 {
		t.Fatalf("auto-link: %d", n)
	}
}

func TestDBReadingAnomalyAndPhoto(t *testing.T) {
	uf := newUtilFx(t, "2026-11-15T04:30:00Z")
	ctx := context.Background()
	tariff := meter.Tariff{{PriceMinor: 60_000}}
	svc, err := uf.us.CreateService(ctx, uf.user, uf.hh, utility.ServiceInput{
		PropertyID: &uf.prop, Kind: ptr("electricity"), Unit: ptr("kwh"), ReadingDay: httpx.Optional[int32]{Set: true, Value: 15},
		Tariff: httpx.Optional[meter.Tariff]{Set: true, Value: tariff},
	})
	if err != nil {
		t.Fatal(err)
	}
	for on, v := range map[string]string{"2026-09-15": "1000", "2026-10-15": "1100"} {
		d, _ := time.Parse(time.DateOnly, on)
		val, _ := meter.ParseQuantity(v)
		if _, err := uf.us.CreateReading(ctx, uf.user, uf.hh, svc.ID, utility.ReadingInput{ReadingOn: &utility.Date{Time: d}, Value: &val}); err != nil {
			t.Fatal(err)
		}
	}
	uf.drain()
	if _, err := uf.sched.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	_, _, calls := uf.deliver()
	msgs := sentTo(calls, uf.tg)
	if len(msgs) != 1 {
		t.Fatalf("reminder: %v", calls)
	}
	mustContain(t, msgs[0], "Bugun koʻrsatkich kuni: Elektr", "1 100 kVt·soat")
	uf.pressWebhook(uf.tg, findButton(t, msgs, "ur"))
	// 200 kWh in 31 days after 100 in 30: an anomaly.
	calls = uf.message(uf.tg, "1 300", "")
	mustContain(t, joined(calls), "Koʻrsatkich yozildi", "200 kVt·soat", "31 kunda", "120 000 soʻm", "93% koʻp", "rasmini hozir yuborsangiz")
	var readingID int64
	if err := uf.st.Pool.QueryRow(ctx, "SELECT id FROM meter_readings WHERE service_id = $1 AND reading_on = '2026-11-15' AND value = 1300", svc.ID).Scan(&readingID); err != nil {
		t.Fatalf("reading not stored: %v", err)
	}
	if n := dbScalar(t, uf.st, "SELECT count(*) FROM transactions WHERE household_id = $1", uf.hh); n != 0 {
		t.Fatal("a reading became a transaction")
	}
	if n := dbScalar(t, uf.st, "SELECT count(*) FROM notifications WHERE user_id = $1 AND kind = 'utility_anomaly' AND sent_at IS NULL", uf.user); n != 1 {
		t.Fatalf("anomaly rows: %d", n)
	}
	// The photo sent next is attached.
	calls = uf.message(uf.tg, "", "AgACAgIAAxkBAAIBPHOTO")
	mustContain(t, joined(calls), "Rasm <b>Elektr</b> koʻrsatkichiga biriktirildi")
	var photo string
	if err := uf.st.Pool.QueryRow(ctx, "SELECT photo_file_id FROM meter_readings WHERE id = $1", readingID).Scan(&photo); err != nil || photo != "AgACAgIAAxkBAAIBPHOTO" {
		t.Fatalf("photo %q %v", photo, err)
	}
	// The anomaly notice reaches the owner.
	_, _, calls = uf.deliver()
	msgs = sentTo(calls, uf.tg)
	if len(msgs) != 1 {
		t.Fatalf("anomaly: %v", calls)
	}
	mustContain(t, msgs[0], "Isteʼmol oshdi: Elektr", "93%", "6,452 kVt·soat", "3,333 kVt·soat")
	// The stored photo goes back through reading_photo (sendPhoto by file_id).
	if err := uf.us.SendReadingPhoto(ctx, uf.user, uf.hh, svc.ID, readingID); err != nil {
		t.Fatal(err)
	}
	_, _, calls = uf.deliver()
	var sent []string
	for _, c := range calls {
		if strings.HasPrefix(c, "sendPhoto ") {
			sent = append(sent, c)
		}
	}
	if len(sent) != 1 || !strings.Contains(sent[0], "AgACAgIAAxkBAAIBPHOTO") || !strings.Contains(sent[0], "1 300 kVt·soat") {
		t.Fatalf("photo: %v", calls)
	}
}

func TestDBUtilityCraftedFromAnotherHousehold(t *testing.T) {
	uf := newUtilFx(t, "2026-11-15T04:30:00Z")
	ctx := context.Background()
	svc, err := uf.us.CreateService(ctx, uf.user, uf.hh, utility.ServiceInput{PropertyID: &uf.prop, Kind: ptr("electricity"), Unit: ptr("kwh"),
		BillingDay: httpx.Optional[int32]{Set: true, Value: 16}})
	if err != nil {
		t.Fatal(err)
	}
	rule, err := uf.us.CreateRule(ctx, uf.user, uf.hh, utility.RuleInput{Title: ptr("Ijara"), Kind: ptr("expense"),
		AmountMinor: httpx.Optional[int64]{Set: true, Value: 100}, CategoryID: ptr(uf.cats["other_expense"]), Frequency: ptr("monthly"),
		DayOfMonth: httpx.Optional[int32]{Set: true, Value: 15}})
	if err != nil {
		t.Fatal(err)
	}
	other := newDBFx(t, func() time.Time { return uf.now })
	other.m = uf.bot.money // the same bot, another Telegram user
	for _, hh := range []int64{uf.hh, other.hh} {
		for _, d := range []string{
			"rp:" + ref(hh, rule.ID) + ":20261115", "rs:" + ref(hh, rule.ID) + ":20261115",
			"wp:" + ref(hh, rule.ID) + ":20261115", "ws:" + ref(hh, rule.ID) + ":20261115",
			"ub:" + ref(hh, svc.ID) + ":20261116", "ur:" + ref(hh, svc.ID),
			"uy:" + ref(hh, svc.ID), "un:" + ref(hh, svc.ID), "qx:" + ref(hh, svc.ID) + ":3",
		} {
			res := other.press(d)
			if (res.Send != nil && strings.HasPrefix(res.Send.Text, "💬")) || (res.Edit != nil && strings.Contains(res.Edit.Text, "Ijara")) {
				t.Fatalf("%s: %+v", d, res)
			}
		}
	}
	if _, st := uf.bot.money.Dialogs.Get(other.tg); st != dialogNone {
		t.Fatal("a foreign press opened a question")
	}
	var next string
	if err := uf.st.Pool.QueryRow(ctx, "SELECT next_due_on::text FROM recurring_rules WHERE id = $1", rule.ID).Scan(&next); err != nil || next != "2026-11-15" {
		t.Fatalf("rule moved: %s %v", next, err)
	}
	for _, hh := range []int64{uf.hh, other.hh} {
		if n := dbScalar(t, uf.st, "SELECT count(*) FROM transactions WHERE household_id = $1", hh); n != 0 {
			t.Fatalf("household %d: %d transactions", hh, n)
		}
	}
	// Their reports show nothing of ours.
	for _, cmd := range []string{"/kommunal", "/tolovlar"} {
		if r := other.send(cmd); strings.Contains(r.Text, "Elektr") || strings.Contains(r.Text, "Ijara") {
			t.Fatalf("%s leaks:\n%s", cmd, r.Text)
		}
	}
}

// Regression: the owner and the wife both open the bill question from their
// reminders; the owner answers first. The wife's answer is not recorded
// again: she is told who recorded it and how much.
func TestDBBillAnsweredByTwo(t *testing.T) {
	uf := newUtilFx(t, "2026-11-15T04:30:00Z")
	ctx := context.Background()
	svc, err := uf.us.CreateService(ctx, uf.user, uf.hh, utility.ServiceInput{
		PropertyID: &uf.prop, Kind: ptr("electricity"), BillingDay: httpx.Optional[int32]{Set: true, Value: 16},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := uf.sched.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	_, _, calls := uf.deliver()
	mine, hers := sentTo(calls, uf.tg), sentTo(calls, uf.wifeTg)
	if len(mine) != 1 || len(hers) != 1 {
		t.Fatalf("reminders to the owner and the adult: %v", calls)
	}
	uf.pressWebhook(uf.tg, findButton(t, mine, "ub"))
	uf.pressWebhook(uf.wifeTg, findButton(t, hers, "ub"))
	mustContain(t, joined(uf.message(uf.tg, "185 000", "")), "toʻlovi yozildi")
	got := joined(uf.message(uf.wifeTg, "190 000", ""))
	mustContain(t, got, "noyabr oyi uchun toʻlovni", "allaqachon yozgan", "185 000 soʻm", "yozilmadi")
	if n := dbScalar(t, uf.st, "SELECT count(*) FROM transactions WHERE utility_service_id = $1", svc.ID); n != 1 {
		t.Fatalf("payments: %d", n)
	}
	if n := dbScalar(t, uf.st, "SELECT count(*) FROM transactions WHERE utility_service_id = $1 AND utility_period = '2026-11-01'", svc.ID); n != 1 {
		t.Fatalf("period: %d", n)
	}
	// Typed deliberately, an extra payment is still possible.
	uf.message(uf.wifeTg, "svet 5 ming", "")
	if n := dbScalar(t, uf.st, "SELECT count(*) FROM transactions WHERE utility_service_id = $1", svc.ID); n != 2 {
		t.Fatalf("extra payment: %d", n)
	}
}

// Regression: «Oʻchirish» right after recording a rule's payment moves the
// rule back, so that due date can be paid again from the bot.
func TestDBRulePaymentDeletedInBot(t *testing.T) {
	uf := newUtilFx(t, "2026-11-15T04:30:00Z")
	ctx := context.Background()
	rule, err := uf.us.CreateRule(ctx, uf.user, uf.hh, utility.RuleInput{
		Title: ptr("Ijara"), Kind: ptr("expense"), AmountMinor: httpx.Optional[int64]{Set: true, Value: 300_000_000},
		CategoryID: ptr(uf.cats["other_expense"]), Frequency: ptr("monthly"), DayOfMonth: httpx.Optional[int32]{Set: true, Value: 15},
	})
	if err != nil {
		t.Fatal(err)
	}
	pay := "rp:" + ref(uf.hh, rule.ID) + ":20261115"
	calls := uf.pressWebhook(uf.tg, pay)
	mustContain(t, joined(calls), "toʻlov yozildi")
	del := findButton(t, calls, "td")
	calls = uf.pressWebhook(uf.tg, del)
	uf.pressWebhook(uf.tg, findButton(t, calls, "ty"))
	next := func() string {
		var s string
		if err := uf.st.Pool.QueryRow(ctx, "SELECT next_due_on::text FROM recurring_rules WHERE id = $1", rule.ID).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if n := next(); n != "2026-11-15" {
		t.Fatalf("after deleting the payment: %s", n)
	}
	calls = uf.pressWebhook(uf.tg, pay)
	mustContain(t, joined(calls), "toʻlov yozildi")
	if n := dbScalar(t, uf.st, "SELECT count(*) FROM transactions WHERE recurring_rule_id = $1 AND recurring_due_on = '2026-11-15'", rule.ID); n != 1 || next() != "2026-12-15" {
		t.Fatalf("paid again: %d, %s", n, next())
	}
}
