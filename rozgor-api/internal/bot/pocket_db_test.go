package bot

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/pocket"
)

// pocketFx is kidFx with the pocket money service wired into the bot and a
// weekly Sunday rule: 30 000 soʻm from the owner's cash into Bola's wallet.
// The clock is Sunday 15 November 2026, 15:00 in Tashkent: the rule is due.
type pocketFx struct {
	*kidFx
	ps   *pocket.Service
	rule pocket.Rule
}

func newPocketFx(t *testing.T) *pocketFx {
	t.Helper()
	p := &pocketFx{kidFx: newKidFx(t)}
	p.ps = &pocket.Service{Store: p.st, Ledger: p.svc, Now: p.bot.money.Now}
	p.bot.money.Pocket = p.ps
	r, err := p.ps.Create(context.Background(), p.user, p.hh, pocket.Input{
		AccountID: &p.cash, ToAccountID: &p.kidCash, AmountMinor: ptr(int64(3_000_000)), Frequency: ptr("weekly"),
		Weekday: httpx.Optional[int32]{Set: true, Value: 7}, Note: ptr("haftalik"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.NextDueOn != "2026-11-15" {
		t.Fatalf("rule: %+v", r)
	}
	p.rule = r
	return p
}

// deliver runs the scheduler (reminders, then the outbox) and returns the
// messages sent to tg.
func (p *pocketFx) deliver(tg int64) []sentMsg {
	p.t.Helper()
	ctx := context.Background()
	if _, err := p.sched.EnqueueReminders(ctx); err != nil {
		p.t.Fatal(err)
	}
	for range 3 {
		if _, _, err := p.sched.Deliver(ctx); err != nil {
			p.t.Fatal(err)
		}
	}
	var out []sentMsg
	for _, c := range p.api.take("sendMessage") {
		if c.fields["chat_id"] == id64(tg) {
			out = append(out, decodeSent(p.t, c))
		}
	}
	return out
}

func (p *pocketFx) transfers() int64 {
	return p.count(" AND type = 'transfer' AND to_account_id = $2", p.kidCash)
}

func TestBotPocketMoneyReminderAndPay(t *testing.T) {
	p := newPocketFx(t)
	ref := id64(p.hh) + ":" + id64(p.rule.ID)

	// The owner (the rule's creator) is reminded on the due date.
	got := p.deliver(p.tg)
	if len(got) != 1 {
		t.Fatalf("owner got %d messages", len(got))
	}
	m := got[0]
	mustContain(t, m.text, "👛 <b>Choʻntak puli</b> · «Uy»", "<b>Bola</b> uchun — bugun (15-noyabr)",
		"💰 Summa: <b>30 000 soʻm</b>", "➡️ Naqd pul → Choʻntak", "🗓 Har hafta, yakshanba", "📝 haftalik",
		"Pul oʻzi hech qachon oʻtmaydi")
	pay, skip := m.data("zp:"), m.data("zs:")
	if len(pay) != 1 || len(skip) != 1 || pay[0] != "zp:"+ref+":20261115" || skip[0] != "zs:"+ref+":20261115" {
		t.Fatalf("buttons: %v", m.buttons)
	}
	for _, b := range m.buttons {
		if parts := strings.Split(b, "|"); len(parts[1]) > maxCallbackData {
			t.Fatalf("callback data too long: %q", parts[1])
		}
	}
	// Nobody else is reminded: not the child, not another adult.
	if kid := p.deliver(p.kidTg); len(kid) != 0 {
		t.Fatalf("the child was reminded: %v", kid)
	}

	// The child cannot press it; a viewer cannot either; nothing is written.
	if r := p.press(p.kidTg, pay[0]); r.toast != T("uz", msgForbiddenShort) || r.edited {
		t.Fatalf("child press: %+v", r)
	}
	viewerTg, _, _ := p.addMember("viewer", "Buvi")
	if r := p.press(viewerTg, pay[0]); r.toast != T("uz", msgForbiddenShort) {
		t.Fatalf("viewer press: %+v", r)
	}
	if r := p.press(p.tg, "zp:999999999:"+id64(p.rule.ID)+":20261115"); r.toast != T("uz", msgHouseholdGone) {
		t.Fatalf("foreign household: %+v", r)
	}
	if p.transfers() != 0 {
		t.Fatal("a refused press wrote a transfer")
	}

	// «Oʻtkazish»: one transfer, the reminder replaced by the result.
	r := p.press(p.tg, pay[0])
	if !r.edited || r.toast != T("uz", msgPocketPaidToast) {
		t.Fatalf("pay: %+v", r)
	}
	mustContain(t, r.text, "✅ <b>Choʻntak puli oʻtkazildi</b>", "<b>Bola</b>: 30 000 soʻm → Choʻntak", "Muddat: 15-noyabr",
		"Keyingisi: 22-noyabr.")
	if n := p.count(" AND type = 'transfer' AND to_account_id = $2 AND account_id = $3 AND amount_minor = 3000000"+
		" AND purpose = 'allowance' AND confirm_status = 'none' AND source = 'bot' AND created_by = $4", p.kidCash, p.cash, p.member); n != 1 {
		t.Fatal("the transfer differs")
	}
	// A second press: nothing more.
	r = p.press(p.tg, pay[0])
	mustContain(t, r.text, "15-noyabr uchun choʻntak puli allaqachon oʻtkazilgan (30 000 soʻm)", "Keyingisi: 22-noyabr.")
	if r.toast != T("uz", msgPocketClosedToast) || p.transfers() != 1 {
		t.Fatalf("second press: %+v (transfers %d)", r, p.transfers())
	}

	// The child is told — no confirmation card, no source account.
	kid := p.deliver(p.kidTg)
	if len(kid) != 1 {
		t.Fatalf("child got %d messages", len(kid))
	}
	mustContain(t, kid[0].text, "💰 <b>Choʻntak puli keldi!</b>", "<b>Ega</b> sizga <b>30 000 soʻm</b> choʻntak puli berdi.",
		"👛 Qayerga: Choʻntak", "Hamyoningizda endi: <b>30 000 soʻm</b>")
	for _, absent := range []string{"Naqd pul", "Pulni oldingizmi?", "haftalik"} {
		if strings.Contains(kid[0].text, absent) {
			t.Fatalf("child notice shows %q:\n%s", absent, kid[0].text)
		}
	}
	if len(kid[0].data("ca:")) != 0 {
		t.Fatalf("child asked to confirm: %v", kid[0].buttons)
	}
	// The owner gets no reminder of the paid date any more.
	if again := p.deliver(p.tg); len(again) != 0 {
		t.Fatalf("owner reminded again: %v", again)
	}

	// «Oʻtkazib yuborish» of the next date (a press from /chontak's day).
	next := "zs:" + ref + ":20261122"
	r = p.press(p.tg, next)
	mustContain(t, r.text, "22-noyabr choʻntak puli oʻtkazib yuborildi — pul oʻtkazilmadi.", "Keyingisi: 29-noyabr.")
	r = p.press(p.tg, next)
	mustContain(t, r.text, "22-noyabr muddati yopilgan", "Keyingisi: 29-noyabr.")
	if got := dbScalarText(t, p.kidFx, "SELECT next_due_on::text FROM pocket_money_rules WHERE id = $1", p.rule.ID); got != "2026-11-29" {
		t.Fatalf("next due %s", got)
	}
	if p.transfers() != 1 {
		t.Fatal("skip wrote a transfer")
	}
	// Paying a skipped date is refused.
	r = p.press(p.tg, "zp:"+ref+":20261122")
	mustContain(t, r.text, "22-noyabr muddati yopilgan")
	if p.transfers() != 1 {
		t.Fatal("a skipped date was paid")
	}
}

func TestBotPocketMoneyCommand(t *testing.T) {
	p := newPocketFx(t)
	r := p.say(p.tg, "/chontak", false)
	mustContain(t, r.text, "👛 <b>Choʻntak puli</b> · «Uy»", "• <b>Bola</b>: 30 000 soʻm, Har hafta, yakshanba",
		"💸 Bugun berilishi kerak", "Qoida qoʻshish va tahrirlash — ilovada")
	if b := r.data("zq:"); len(b) != 1 || !strings.HasSuffix(b[0], ":20261115") || len(r.data("zt:")) != 1 {
		t.Fatalf("buttons: %v", r.buttons)
	}
	// The list's pay button sends the result as a new message.
	p.post(map[string]any{"callback_query": map[string]any{
		"id": "q", "data": r.data("zq:")[0],
		"from":    map[string]any{"id": p.tg, "is_bot": false, "first_name": "U"},
		"message": map[string]any{"message_id": 77, "date": 1, "text": "x", "chat": map[string]any{"id": p.tg, "type": "private"}},
	}})
	sent := p.api.take("sendMessage")
	if len(sent) != 1 || !strings.Contains(decodeSent(t, sent[0]).text, "Choʻntak puli oʻtkazildi") || p.transfers() != 1 {
		t.Fatalf("list pay: %d messages, %d transfers", len(sent), p.transfers())
	}
	r = p.say(p.tg, "/chontak", false)
	mustContain(t, r.text, "Keyingisi: 22-noyabr")
	if len(r.buttons) != 0 {
		t.Fatalf("buttons for a rule not due: %v", r.buttons)
	}
	// Paused: shown so, no buttons.
	if _, err := p.ps.Update(context.Background(), p.user, p.hh, p.rule.ID, pocket.Input{Paused: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	mustContain(t, p.say(p.tg, "/chontak", false).text, "⏸ Toʻxtatib qoʻyilgan")
	// Skipping a paused rule is refused like paying it.
	skip := p.press(p.tg, "zs:"+id64(p.hh)+":"+id64(p.rule.ID)+":20261122")
	mustContain(t, skip.text, "Bu qoida toʻxtatib qoʻyilgan")
	if got := dbScalarText(t, p.kidFx, "SELECT next_due_on::text FROM pocket_money_rules WHERE id = $1", p.rule.ID); got != "2026-11-22" {
		t.Fatalf("a paused rule was skipped: %s", got)
	}
	// A child: the friendly line; a viewer: the list without buttons.
	if got := p.say(p.kidTg, "/chontak", false).text; got != T("uz", msgChildNotForYou) {
		t.Fatalf("child /chontak: %q", got)
	}
	viewerTg, _, _ := p.addMember("viewer", "Buvi")
	v := p.say(viewerTg, "/chontak", false)
	mustContain(t, v.text, "• <b>Bola</b>")
	if len(v.buttons) != 0 {
		t.Fatalf("viewer buttons: %v", v.buttons)
	}
}

// A rule left alone for weeks: /chontak says how many due dates are open and
// offers «faqat oxirgisi», which pays today's and skips the earlier ones.
func TestBotPocketMoneyBehind(t *testing.T) {
	p := newPocketFx(t) // Sunday 15 November
	if _, err := p.st.Pool.Exec(context.Background(),
		"UPDATE pocket_money_rules SET starts_on = '2026-11-01', next_due_on = '2026-11-01' WHERE id = $1", p.rule.ID); err != nil {
		t.Fatal(err)
	}
	ref := id64(p.hh) + ":" + id64(p.rule.ID)
	r := p.say(p.tg, "/chontak", false)
	mustContain(t, r.text, "⏰ 3 ta muddat berilmagan, birinchisi — 1-noyabr", "faqat oxirgisi")
	if b := r.data("zq:"); len(b) != 1 || b[0] != "zq:"+ref+":20261101" {
		t.Fatalf("pay button: %v", r.buttons)
	}
	latest := r.data("zr:")
	if len(latest) != 1 || latest[0] != "zr:"+ref+":20261115" {
		t.Fatalf("latest button: %v", r.buttons)
	}
	for _, b := range r.buttons {
		if strings.HasSuffix(b, "|"+latest[0]) && !strings.Contains(b, "Bola: faqat oxirgisi (") {
			t.Fatalf("latest button text: %q", b)
		}
	}
	press := func(data string) string {
		p.post(map[string]any{"callback_query": map[string]any{
			"id": "q", "data": data,
			"from":    map[string]any{"id": p.tg, "is_bot": false, "first_name": "U"},
			"message": map[string]any{"message_id": 77, "date": 1, "text": "x", "chat": map[string]any{"id": p.tg, "type": "private"}},
		}})
		sent := p.api.take("sendMessage")
		if len(sent) != 1 {
			t.Fatalf("%s: %d messages", data, len(sent))
		}
		return decodeSent(t, sent[0]).text
	}
	mustContain(t, press(latest[0]), "Choʻntak puli oʻtkazildi", "Muddat: 15-noyabr",
		"Oldingi 2 ta muddat oʻtkazib yuborildi", "Keyingisi: 22-noyabr.")
	if p.transfers() != 1 || dbScalarText(t, p.kidFx, "SELECT next_due_on::text FROM pocket_money_rules WHERE id = $1", p.rule.ID) != "2026-11-22" {
		t.Fatalf("transfers %d", p.transfers())
	}
	// Pressed again: nothing more; the old first date is closed.
	mustContain(t, press(latest[0]), "15-noyabr uchun choʻntak puli allaqachon oʻtkazilgan")
	mustContain(t, press("zq:"+ref+":20261101"), "1-noyabr muddati yopilgan")
	if p.transfers() != 1 {
		t.Fatal("paid twice")
	}
	if r := p.say(p.tg, "/chontak", false); len(r.buttons) != 0 || strings.Contains(r.text, "berilmagan") {
		t.Fatalf("after catching up: %v %s", r.buttons, r.text)
	}
}

// A rule whose source became a child's wallet cannot be paid: its reminder
// is not rendered, a press is refused, /chontak offers no button.
func TestBotPocketMoneyBlockedSource(t *testing.T) {
	p := newPocketFx(t)
	ctx := context.Background()
	payload, _ := json.Marshal(notify.PocketDuePayload{HouseholdID: p.hh, RuleID: p.rule.ID, Stage: notify.StageDue, DueOn: "2026-11-15"})
	n := notify.Notification{HouseholdID: p.hh, UserID: p.user, Kind: notify.KindPocketDue, Payload: payload, Locale: "uz"}
	if _, err := p.bot.money.Notice(ctx, n); err != nil {
		t.Fatalf("payable rule: %v", err)
	}
	// The owner's cash goes to the child Bola.
	exec := func(sql string, args ...any) {
		if _, err := p.st.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("UPDATE accounts SET owner_member_id = $1 WHERE id = $2", p.kid, p.cash)
	if _, err := p.bot.money.Notice(ctx, n); !errors.Is(err, errNoticeSkip) {
		t.Fatalf("blocked rule rendered: %v", err)
	}
	r := p.press(p.tg, "zp:"+id64(p.hh)+":"+id64(p.rule.ID)+":20261115")
	mustContain(t, r.text, "Pul olinadigan hisob endi bolaning hamyoni")
	if p.transfers() != 0 {
		t.Fatal("money moved from a child's wallet")
	}
	if l := p.say(p.tg, "/chontak", false); len(l.buttons) != 0 {
		t.Fatalf("buttons for a blocked rule: %v", l.buttons)
	}
}

// A virtual child's rule: the parents are reminded and pay it; nobody is told.
func TestBotPocketMoneyVirtualChild(t *testing.T) {
	p := newPocketFx(t)
	ctx := context.Background()
	virtual := dbScalar(t, p.st, "INSERT INTO memberships (household_id, role, display_name) VALUES ($1, 'child', 'Kichik') RETURNING id", p.hh)
	wallet := dbScalar(t, p.st, "INSERT INTO accounts (household_id, name, type, currency, owner_member_id) VALUES ($1, 'Kichik hamyoni', 'cash', 'UZS', $2) RETURNING id", p.hh, virtual)
	r, err := p.ps.Create(ctx, p.user, p.hh, pocket.Input{AccountID: &p.cash, ToAccountID: &wallet, AmountMinor: ptr(int64(100_000)),
		Frequency: ptr("monthly"), DayOfMonth: httpx.Optional[int32]{Set: true, Value: 15}})
	if err != nil {
		t.Fatal(err)
	}
	got := p.deliver(p.tg)
	var forVirtual []string
	for _, m := range got {
		forVirtual = append(forVirtual, m.data("zp:"+id64(p.hh)+":"+id64(r.ID)+":")...)
	}
	if len(got) != 2 || len(forVirtual) != 1 {
		t.Fatalf("reminders: %d, for the virtual child's rule %v", len(got), forVirtual)
	}
	res := p.press(p.tg, forVirtual[0])
	mustContain(t, res.text, "<b>Kichik</b>: 1 000 soʻm → Kichik hamyoni", "Keyingisi: 15-dekabr.")
	if n := dbScalar(t, p.st, "SELECT count(*) FROM notifications WHERE household_id = $1 AND kind = 'pocket_money'", p.hh); n != 0 {
		t.Fatalf("%d notices for a virtual child", n)
	}
}
