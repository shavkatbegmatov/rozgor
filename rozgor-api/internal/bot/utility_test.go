package bot

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

// uenv is env with a property "Hovli", a metered electricity service with a
// two-tier tariff (billing day 16, reading day 15, last reading 12 345,6 on
// 15 October), gas without a meter, and three recurring rules: Ijara (fixed,
// due today), Bogʻcha (amount asked, due today), Maosh (income, 20 November).
// The clock is 15 November 2026, 12:00 in Tashkent.
type uenv struct {
	*env
	prop    int64
	elec    *utility.UtilityService
	gas     *utility.UtilityService
	rent    *utility.RecurringRule
	kinder  *utility.RecurringRule
	salary  *utility.RecurringRule
	utilCat int64
}

func q(s string) *meter.Quantity {
	v, ok := meter.ParseQuantity(s)
	if !ok {
		panic(s)
	}
	return &v
}

func day(d int32) *int32 { return &d }

func newUtilEnv(t *testing.T) *uenv {
	t.Helper()
	e := &uenv{env: newEnv(t)}
	w := e.w
	// The seeded categories of the fake have no «Kommunal toʻlovlar»: add it.
	key := "utilities"
	e.utilCat = w.id()
	w.cats[e.hh] = append(w.cats[e.hh], ledger.Category{ID: e.utilCat, Kind: "expense", Name: "Kommunal toʻlovlar", SystemKey: &key})
	e.m.Utilities = fakeUtilities{w}
	e.m.Dialogs = NewDialogs(e.m.Now)
	e.m.Dialogs.started = w.now.Add(-time.Hour) // a process that has been running for a while
	e.prop = w.property(e.hh, "Hovli")
	e.elec = w.service(e.hh, utility.UtilityService{
		PropertyID: e.prop, Kind: "electricity", Name: "Elektr energiyasi", Provider: "Hududiy elektr tarmoqlari",
		AccountNumber: "1234567", Unit: "kwh", CategoryID: &e.utilCat, BillingDay: day(16), ReadingDay: day(15),
		Tariff: meter.Tariff{{UpTo: q("200"), PriceMinor: 45_000}, {PriceMinor: 90_000}},
	})
	w.reading(e.elec.ID, "2026-09-15", "12000")
	w.reading(e.elec.ID, "2026-10-15", "12345.6")
	e.gas = w.service(e.hh, utility.UtilityService{PropertyID: e.prop, Kind: "gas", Name: "Gaz", BillingDay: day(25)})
	rentAmount := int64(300_000_000)
	e.rent = w.rule(e.hh, utility.RecurringRule{Title: "Ijara", Kind: "expense", AmountMinor: &rentAmount,
		CategoryID: w.cat(e.hh, "other_expense"), MemberID: e.member, NextDueOn: "2026-11-15", DayOfMonth: day(15)})
	e.kinder = w.rule(e.hh, utility.RecurringRule{Title: "Bogʻcha", Kind: "expense",
		CategoryID: w.cat(e.hh, "kids"), MemberID: e.member, NextDueOn: "2026-11-15", DayOfMonth: day(15)})
	salary := int64(500_000_000)
	e.salary = w.rule(e.hh, utility.RecurringRule{Title: "Maosh", Kind: "income", AmountMinor: &salary,
		CategoryID: w.cat(e.hh, "salary"), MemberID: e.member, NextDueOn: "2026-11-20", DayOfMonth: day(20)})
	return e
}

func (e *uenv) notice(kind string, p any) (reply, error) {
	e.t.Helper()
	b, err := json.Marshal(p)
	if err != nil {
		e.t.Fatal(err)
	}
	return e.m.Notice(context.Background(), notify.Notification{ID: 1, HouseholdID: e.hh, UserID: e.user, TelegramID: e.tg, Locale: "uz", Kind: kind, Payload: b})
}

func (e *uenv) mustNotice(kind string, p any) reply {
	e.t.Helper()
	r, err := e.notice(kind, p)
	if err != nil {
		e.t.Fatalf("%s: %v", kind, err)
	}
	return r
}

func (e *uenv) dropped(what, kind string, p any) {
	e.t.Helper()
	if r, err := e.notice(kind, p); !errors.Is(err, errNoticeSkip) {
		e.t.Fatalf("%s: not dropped: %v\n%s", what, err, r.Text)
	}
}

func (e *uenv) billPayload(stage string) notify.UtilityBillPayload {
	return notify.UtilityBillPayload{HouseholdID: e.hh, ServiceID: e.elec.ID, PropertyID: e.prop, PropertyName: "Hovli",
		ServiceKind: "electricity", ServiceName: "Elektr energiyasi", Stage: stage, BillingOn: "2026-11-16"}
}

func (e *uenv) readingPayload() notify.UtilityReadingPayload {
	return notify.UtilityReadingPayload{HouseholdID: e.hh, ServiceID: e.elec.ID, PropertyID: e.prop, PropertyName: "Hovli",
		ServiceKind: "electricity", ServiceName: "Elektr energiyasi", Unit: "kwh", Stage: notify.StageDay, ReadingOn: "2026-11-15"}
}

func rulePayload(hh int64, r *utility.RecurringRule, stage, due string) notify.RecurringDuePayload {
	return notify.RecurringDuePayload{HouseholdID: hh, RuleID: r.ID, Stage: stage, DueOn: due, Title: r.Title, Kind: r.Kind,
		AmountMinor: r.AmountMinor, Currency: "UZS", CategoryID: r.CategoryID, MemberID: r.MemberID}
}

func dateArg(s string) string { return strings.ReplaceAll(s, "-", "") }

// pressAs presses a button as another Telegram user.
func (e *uenv) pressAs(tg int64, data string) callbackResult {
	e.t.Helper()
	res, ok, err := e.m.Callback(context.Background(), Callback{From: auth.TelegramUser{ID: tg}, Data: data})
	if err != nil || !ok {
		e.t.Fatalf("%q: ok=%v err=%v", data, ok, err)
	}
	return res
}

func (e *uenv) sendAs(tg int64, text string) reply {
	e.t.Helper()
	e.msg++
	r, ok, err := e.m.Message(context.Background(), Incoming{ChatID: tg, ChatType: "private", MessageID: e.msg, From: auth.TelegramUser{ID: tg}, Text: text})
	if err != nil || !ok {
		e.t.Fatalf("%q: ok=%v err=%v", text, ok, err)
	}
	return r
}

func (e *uenv) photo(fileID string) reply {
	e.t.Helper()
	e.msg++
	r, ok, err := e.m.Message(context.Background(), Incoming{ChatID: e.tg, ChatType: "private", MessageID: e.msg, From: auth.TelegramUser{ID: e.tg}, PhotoID: fileID})
	if err != nil || !ok {
		e.t.Fatalf("photo: ok=%v err=%v", ok, err)
	}
	return r
}

func (e *uenv) txCount() int { return len(e.w.txs[e.hh]) }

func mustNotContain(t *testing.T, s string, bad ...string) {
	t.Helper()
	for _, b := range bad {
		if strings.Contains(s, b) {
			t.Fatalf("unexpected %q in:\n%s", b, s)
		}
	}
}

func allFit(t *testing.T, r reply) {
	t.Helper()
	if r.Markup == nil {
		return
	}
	for _, row := range r.Markup.InlineKeyboard {
		for _, b := range row {
			if len(b.CallbackData) > maxCallbackData {
				t.Fatalf("callback data too long: %q", b.CallbackData)
			}
			if b.CallbackData != "" {
				if _, known, valid := parseAction(b.CallbackData); !known || !valid {
					t.Fatalf("own button does not parse: %q", b.CallbackData)
				}
			}
		}
	}
}

// ── Notices ─────────────────────────────────────────────────────────────────

func TestUtilityNoticesRender(t *testing.T) {
	e := newUtilEnv(t)
	// A payment in October gives "what was paid last time".
	e.w.tx(e.hh, ledger.Transaction{Type: "expense", AmountMinor: 28_500_000, Currency: "UZS", AccountID: &e.cash,
		UtilityServiceID: &e.elec.ID, OccurredAt: time.Date(2026, 10, 14, 8, 0, 0, 0, time.UTC)})

	r := e.mustNotice(notify.KindUtilityBill, e.billPayload(notify.StageBefore))
	mustContain(t, r.Text, "🧾 <b>Ertaga toʻlov kuni: Elektr energiyasi</b> · «Bizning uy»", "🏠 Hovli",
		"🏢 Taʼminotchi: Hududiy elektr tarmoqlari", "🔢 Shaxsiy hisob raqami: <code>1234567</code>",
		"📅 Toʻlov kuni: 16-noyabr", "💳 Oxirgi toʻlov: 285 000 soʻm (14-oktyabr)",
		"📈 Koʻrsatkichlar boʻyicha taxminan: <b>221 040 soʻm</b> (345,6 kVt·soat uchun)", "«💳 Toʻladim»")
	if !r.HTML || !hasButton(r, "ub:"+ref(e.hh, e.elec.ID)+":20261116") {
		t.Fatalf("%v", buttons(r))
	}
	allFit(t, r)
	r = e.mustNotice(notify.KindUtilityBill, e.billPayload(notify.StageDay))
	mustContain(t, r.Text, "🧾 <b>Bugun toʻlov kuni: Elektr energiyasi</b>")

	r = e.mustNotice(notify.KindUtilityReading, e.readingPayload())
	mustContain(t, r.Text, "📟 <b>Bugun koʻrsatkich kuni: Elektr energiyasi</b> · «Bizning uy»", "🏠 Hovli",
		"Oxirgi koʻrsatkich: <b>12 345,6 kVt·soat</b> (15-oktyabr).", "rasmini yuborsangiz")
	if !hasButton(r, "ur:"+ref(e.hh, e.elec.ID)) {
		t.Fatalf("%v", buttons(r))
	}

	due := map[string]string{
		notify.StageBefore:  "🔁 <b>Yaqinlashayotgan toʻlov: Ijara</b>",
		notify.StageDue:     "🔁 <b>Bugun toʻlov kuni: Ijara</b>",
		notify.StageOverdue: "⚠️ <b>Toʻlov muddati oʻtdi: Ijara</b>",
	}
	when := map[string]string{
		notify.StageBefore: "📅 Muddat: <b>15-noyabr</b>", notify.StageDue: "📅 Muddat: <b>bugun, 15-noyabr</b>",
		notify.StageOverdue: "📅 Muddat <b>15-noyabr</b> edi (1 kun oldin)",
	}
	for stage, title := range due {
		r = e.mustNotice(notify.KindRecurringDue, rulePayload(e.hh, e.rent, stage, "2026-11-15"))
		mustContain(t, r.Text, title, "💵 Summa: <b>3 000 000 soʻm</b>", when[stage], "toʻlov shu summada oʻzi yoziladi")
		if !hasButton(r, "rp:"+ref(e.hh, e.rent.ID)+":20261115") || !hasButton(r, "rs:"+ref(e.hh, e.rent.ID)+":20261115") {
			t.Fatalf("%v", buttons(r))
		}
		allFit(t, r)
	}
	r = e.mustNotice(notify.KindRecurringDue, rulePayload(e.hh, e.kinder, notify.StageDue, "2026-11-15"))
	mustContain(t, r.Text, "💵 Summa: har safar har xil — toʻlaganingizda yozasiz.", "bosing va summani yozing")

	// An income rule is about receiving. Before: 5 days left.
	r = e.mustNotice(notify.KindRecurringDue, rulePayload(e.hh, e.salary, notify.StageBefore, "2026-11-20"))
	mustContain(t, r.Text, "🔁 <b>Yaqinlashayotgan tushum: Maosh</b>", "(5 kun qoldi)", "Pul tushgach «✅ Oldim»ni bosing")
	mustNotContain(t, r.Text, "Toʻladim", "toʻladingiz")
	if b := buttons(r); len(b) != 2 || !strings.HasPrefix(b[0], "✅ Oldim|") {
		t.Fatalf("%v", b)
	}
	e.salary.NextDueOn = "2026-11-13"
	r = e.mustNotice(notify.KindRecurringDue, rulePayload(e.hh, e.salary, notify.StageOverdue, "2026-11-13"))
	mustContain(t, r.Text, "⚠️ <b>Tushum kechikmoqda: Maosh</b>", "(2 kun oldin)")

	// Anomaly: 30 days at 12,5 a day against 8,1.
	r = e.mustNotice(notify.KindUtilityAnomaly, notify.UtilityAnomalyPayload{HouseholdID: e.hh, ServiceID: e.elec.ID,
		ServiceName: "Elektr energiyasi", PropertyName: "Hovli", Unit: "kwh", ReadingID: e.w.util().readings[e.elec.ID][1].ID,
		ReadingOn: "2026-10-15", Consumption: *q("375"), Days: 30, DailyAverage: *q("12.5"), PreviousDailyAverage: *q("8.1"),
		Percent: 54, RecordedByMemberID: e.member})
	mustContain(t, r.Text, "📈 <b>Isteʼmol oshdi: Elektr energiyasi</b> · «Bizning uy»",
		"15-oktyabrgacha boʻlgan 30 kunda kuniga oʻrtacha <b>12,5 kVt·soat</b> sarflandi — oldingi davrdagidan (8,1 kVt·soat) <b>54%</b> koʻp.",
		"Jami sarf: 375 kVt·soat.",
		// 375 kWh cost 90 000 + 175×900 = 247 500; the 243 kWh baseline 90 000 + 43×900 = 128 700.
		"💸 Tarif boʻyicha taxminan <b>118 800 soʻm</b> ortiqcha toʻlov chiqadi.", "✍️ Koʻrsatkichni yozgan: Aʼzo")

	// The photo goes as sendPhoto by file_id, with a caption.
	rd := e.w.util().readings[e.elec.ID][1]
	photo := "AgACAgIAAxkBAAIB"
	rd.PhotoFileID = &photo
	r = e.mustNotice(notify.KindReadingPhoto, notify.ReadingPhotoPayload{HouseholdID: e.hh, ServiceID: e.elec.ID, ServiceName: "x",
		PropertyName: "y", Unit: "kwh", ReadingID: rd.ID, ReadingOn: rd.ReadingOn, Value: rd.Value, PhotoFileID: photo})
	if r.Photo != photo || r.Text != "📷 <b>Elektr energiyasi</b> · Hovli\n📅 15-oktyabr: <b>12 345,6 kVt·soat</b>" {
		t.Fatalf("%+v", r)
	}

	// A viewer gets the reminders without buttons.
	viewerTg := int64(777)
	viewer := e.w.user(viewerTg)
	e.w.join(viewer, e.hh, "Bizning uy", "viewer")
	b, _ := json.Marshal(rulePayload(e.hh, e.rent, notify.StageDue, "2026-11-15"))
	r, err := e.m.Notice(context.Background(), notify.Notification{HouseholdID: e.hh, UserID: viewer, Locale: "uz", Kind: notify.KindRecurringDue, Payload: b})
	if err != nil || r.Markup != nil || !strings.Contains(r.Text, "Rolingiz toʻlov va koʻrsatkichni yozishga ruxsat bermaydi") {
		t.Fatalf("viewer: %v %+v", err, r)
	}

	// Malformed payloads are permanent failures.
	for kind, p := range map[string]any{
		notify.KindUtilityBill:    notify.UtilityBillPayload{ServiceID: e.elec.ID, Stage: "day", BillingOn: "16.11"},
		notify.KindUtilityReading: notify.UtilityReadingPayload{ServiceID: e.elec.ID, Stage: "before", ReadingOn: "2026-11-15"},
		notify.KindRecurringDue:   notify.RecurringDuePayload{RuleID: e.rent.ID, Stage: "soon", DueOn: "2026-11-15"},
		notify.KindReadingPhoto:   notify.ReadingPhotoPayload{ServiceID: e.elec.ID, ReadingOn: "2026-11-15"},
	} {
		if _, err := e.notice(kind, p); !errors.Is(err, notify.ErrPermanent) {
			t.Errorf("%s: %v", kind, err)
		}
	}
	if _, err := e.m.Notice(context.Background(), notify.Notification{HouseholdID: e.hh, UserID: e.user, Kind: notify.KindUtilityBill, Payload: []byte("{")}); !errors.Is(err, notify.ErrPermanent) {
		t.Errorf("bad json: %v", err)
	}
	// Without the utility service the bot cannot render them: permanent.
	e.m.Utilities = nil
	if _, err := e.notice(notify.KindUtilityBill, e.billPayload(notify.StageDay)); !errors.Is(err, notify.ErrPermanent) {
		t.Errorf("no utilities: %v", err)
	}
}

func TestUtilityNoticesDroppedAtDelivery(t *testing.T) {
	e := newUtilEnv(t)
	bill := e.billPayload(notify.StageDay)
	rule := rulePayload(e.hh, e.rent, notify.StageDue, "2026-11-15")

	// Paid this month (the billing date's month): dropped.
	paid := e.w.tx(e.hh, ledger.Transaction{Type: "expense", AmountMinor: 1, Currency: "UZS", AccountID: &e.cash,
		UtilityServiceID: &e.elec.ID, OccurredAt: time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC)})
	e.dropped("paid", notify.KindUtilityBill, bill)
	delete(e.w.txs[e.hh], paid.ID)
	e.mustNotice(notify.KindUtilityBill, bill)

	// Reading already entered today: dropped.
	e.w.reading(e.elec.ID, "2026-11-15", "12500")
	e.dropped("entered", notify.KindUtilityReading, e.readingPayload())
	rs := e.w.util().readings[e.elec.ID]
	e.w.util().readings[e.elec.ID] = rs[:len(rs)-1]
	e.mustNotice(notify.KindUtilityReading, e.readingPayload())

	// Rule paid or skipped (moved on), paused, archived: dropped.
	e.rent.NextDueOn = "2026-12-15"
	e.dropped("moved on", notify.KindRecurringDue, rule)
	e.rent.NextDueOn = "2026-11-15"
	e.rent.Paused = true
	e.dropped("paused", notify.KindRecurringDue, rule)
	e.rent.Paused, e.rent.Archived = false, true
	e.dropped("archived rule", notify.KindRecurringDue, rule)
	e.rent.Archived = false
	e.mustNotice(notify.KindRecurringDue, rule)

	// Service archived, property archived: dropped.
	e.elec.Archived = true
	e.dropped("archived service", notify.KindUtilityBill, bill)
	e.dropped("archived service", notify.KindUtilityReading, e.readingPayload())
	e.elec.Archived = false
	e.w.util().props[e.hh][0].Archived = true
	e.dropped("archived property", notify.KindUtilityBill, bill)
	e.w.util().props[e.hh][0].Archived = false

	// Anomaly of a deleted reading; photo removed.
	e.dropped("deleted reading", notify.KindUtilityAnomaly, notify.UtilityAnomalyPayload{ServiceID: e.elec.ID, ReadingID: 424242, ReadingOn: "2026-11-15", Days: 30})
	rd := e.w.util().readings[e.elec.ID][1]
	e.dropped("photo removed", notify.KindReadingPhoto, notify.ReadingPhotoPayload{ServiceID: e.elec.ID, ReadingID: rd.ID, ReadingOn: rd.ReadingOn, PhotoFileID: "x"})

	// Unknown ids (another household's) and a recipient who left: dropped.
	e.dropped("foreign service", notify.KindUtilityBill, notify.UtilityBillPayload{ServiceID: 999999, Stage: "day", BillingOn: "2026-11-16"})
	e.dropped("foreign rule", notify.KindRecurringDue, notify.RecurringDuePayload{RuleID: 999999, Stage: "due", DueOn: "2026-11-15"})
	e.w.members[e.user] = nil
	for kind, p := range map[string]any{notify.KindUtilityBill: bill, notify.KindRecurringDue: rule, notify.KindUtilityReading: e.readingPayload()} {
		e.dropped("left: "+kind, kind, p)
	}
}

// ── Recurring rules ─────────────────────────────────────────────────────────

func TestRulePayFixedTwice(t *testing.T) {
	e := newUtilEnv(t)
	data := "rp:" + ref(e.hh, e.rent.ID) + ":20261115"
	res := e.press(data)
	if res.Edit == nil || res.Send != nil || res.Toast != "Yozildi" {
		t.Fatalf("%+v", res)
	}
	mustContain(t, res.Edit.Text, "✅ <b>Ijara</b>: toʻlov yozildi", "<b>3 000 000 soʻm</b>", "🏷 Boshqa xarajatlar",
		"👛 Naqd pul", "📅 Muddat: 15-noyabr", "⏭ Keyingi muddat: <b>15-dekabr</b>")
	tx := e.last()
	if tx.AmountMinor != 300_000_000 || tx.RecurringRuleID == nil || tx.RecurringDueOn.Format(time.DateOnly) != "2026-11-15" ||
		tx.Source != ledger.SourceBot || e.rent.NextDueOn != "2026-12-15" {
		t.Fatalf("%+v / rule %s", tx, e.rent.NextDueOn)
	}
	// Pressed again: nothing new, the stored payment is described.
	res = e.press(data)
	if e.txCount() != 1 || res.Edit == nil || e.rent.NextDueOn != "2026-12-15" {
		t.Fatalf("%d %+v", e.txCount(), res)
	}
	mustContain(t, res.Edit.Text, "<b>Ijara</b>: 15-noyabr muddati uchun toʻlov allaqachon yozilgan (3 000 000 soʻm). Qayta yozilmadi.",
		"⏭ Keyingi muddat: <b>15-dekabr</b>")
	// From /tolovlar ("wp") the outcome is a new message.
	res = e.press("wp:" + ref(e.hh, e.rent.ID) + ":20261115")
	if res.Edit != nil || res.Send == nil || e.txCount() != 1 {
		t.Fatalf("%+v", res)
	}
	// The rule's account comes first when it is usable.
	e.rent.NextDueOn = "2026-12-15"
	e.rent.AccountID = &e.card
	e.press("rp:" + ref(e.hh, e.rent.ID) + ":20261215")
	for _, t2 := range e.w.txs[e.hh] {
		if t2.RecurringDueOn != nil && t2.RecurringDueOn.Format(time.DateOnly) == "2026-12-15" && t2.Account() != e.card {
			t.Fatalf("account %d, want the rule's card", t2.Account())
		}
	}
}

func TestRulePayVariableAndIncome(t *testing.T) {
	e := newUtilEnv(t)
	res := e.press("rp:" + ref(e.hh, e.kinder.ID) + ":20261115")
	if res.Send == nil || res.Edit != nil || e.txCount() != 0 {
		t.Fatalf("%+v", res)
	}
	p := res.Send.Text
	mustContain(t, p, "💬 <b>Bogʻcha</b> — 15-noyabr muddati uchun qancha toʻladingiz?",
		"⚠️ Keyingi xabaringizdagi summa <b>Bogʻcha</b> toʻlovi sifatida yoziladi — alohida xarajat sifatida emas.",
		"Bekor qilish uchun pastdagi tugmani bosing yoki istalgan buyruqni yuboring.")
	if !strings.HasPrefix(p, T("uz", msgPromptMark)) || !hasButton(*res.Send, "qx:"+ref(e.hh, e.kinder.ID)+":2") {
		t.Fatalf("%q %v", p, buttons(*res.Send))
	}
	// Words besides the amount: refused, still open, nothing recorded.
	r := e.send("800 ming bozor")
	mustContain(t, r.Text, "Javobda summadan boshqa soʻzlar bor («bozor»)", "Savol hali ochiq")
	r = e.send("100$")
	mustContain(t, r.Text, "summani shu valyutada yozing")
	// The strict parser decides: "2 mln 300" is not an amount.
	r = e.send("2 mln 300")
	mustContain(t, r.Text, "Summani tushunmadim, hech narsa yozilmadi.")
	if e.txCount() != 0 {
		t.Fatal("recorded a refused answer")
	}
	r = e.send("800 ming")
	mustContain(t, r.Text, "↩️ Xabaringiz savolga javob sifatida qabul qilindi: bu — <b>Bogʻcha</b> toʻlovi, alohida xarajat emas.",
		"✅ <b>Bogʻcha</b>: toʻlov yozildi", "<b>800 000 soʻm</b>", "🏷 Bolalar", "⏭ Keyingi muddat: <b>15-dekabr</b>")
	tx := e.last()
	if tx.AmountMinor != 80_000_000 || tx.RecurringRuleID == nil || *tx.RecurringRuleID != e.kinder.ID {
		t.Fatalf("%+v", tx)
	}
	// The question is closed: the next number is an ordinary expense.
	r = e.send("taksi 20 ming")
	mustContain(t, r.Text, "✅ Xarajat yozildi", "🏷 Transport")
	// Pressing again records nothing and asks nothing.
	res = e.press("rp:" + ref(e.hh, e.kinder.ID) + ":20261115")
	mustContain(t, res.Edit.Text, "allaqachon yozilgan (800 000 soʻm)")
	if _, st := e.m.Dialogs.Get(e.tg); st != dialogNone || e.txCount() != 2 {
		t.Fatalf("state %v, %d txs", st, e.txCount())
	}

	// Income: receiving wording, recorded as income.
	res = e.press("rp:" + ref(e.hh, e.salary.ID) + ":20261120")
	mustContain(t, res.Edit.Text, "✅ <b>Maosh</b>: tushum yozildi", "<b>5 000 000 soʻm</b>", "🏷 Maosh")
	e.salary.AmountMinor = nil
	e.salary.NextDueOn = "2026-12-20"
	res = e.press("rp:" + ref(e.hh, e.salary.ID) + ":20261220")
	mustContain(t, res.Send.Text, "💬 <b>Maosh</b> — 20-dekabr muddati uchun qancha pul tushdi?", "<b>Maosh</b> tushumi sifatida yoziladi")
	r = e.send("4,5 mln karta")
	mustContain(t, r.Text, "bu — <b>Maosh</b> tushumi.", "✅ <b>Maosh</b>: tushum yozildi", "👛 Humo")
}

func TestRuleSkipTwice(t *testing.T) {
	e := newUtilEnv(t)
	data := "rs:" + ref(e.hh, e.rent.ID) + ":20261115"
	res := e.press(data)
	mustContain(t, res.Edit.Text, "⏭ <b>Ijara</b>: 15-noyabr muddati oʻtkazib yuborildi, hech narsa yozilmadi.", "⏭ Keyingi muddat: <b>15-dekabr</b>")
	if e.rent.NextDueOn != "2026-12-15" || e.txCount() != 0 || e.w.util().skips != 1 {
		t.Fatalf("%s %d", e.rent.NextDueOn, e.txCount())
	}
	res = e.press(data)
	mustContain(t, res.Edit.Text, "15-noyabr muddati oʻtkazib yuborilgan yoki qoida oʻzgartirilgan — hech narsa yozilmadi.")
	if e.rent.NextDueOn != "2026-12-15" || e.w.util().skips != 1 {
		t.Fatal("skipped twice")
	}
	// "Toʻladim" on the skipped date records nothing either.
	res = e.press("rp:" + ref(e.hh, e.rent.ID) + ":20261115")
	if e.txCount() != 0 || !strings.Contains(res.Edit.Text, "oʻtkazib yuborilgan") {
		t.Fatalf("%+v", res)
	}
	// Paused and archived rules refuse.
	e.kinder.Paused = true
	mustContain(t, e.press("rs:"+ref(e.hh, e.kinder.ID)+":20261115").Edit.Text, "qoidasi toʻxtatilgan")
	e.kinder.Paused, e.kinder.Archived = false, true
	mustContain(t, e.press("rp:"+ref(e.hh, e.kinder.ID)+":20261115").Edit.Text, "qoidasi arxivlangan")
	// A malformed date is a stale button.
	if res := e.press("rs:" + ref(e.hh, e.rent.ID) + ":20261131"); res.Toast != T("uz", msgStaleButton) {
		t.Fatalf("%+v", res)
	}
}

// ── Utility bill ────────────────────────────────────────────────────────────

func TestBillAmountTwice(t *testing.T) {
	e := newUtilEnv(t)
	data := "ub:" + ref(e.hh, e.elec.ID) + ":20261116"
	res := e.press(data)
	if res.Send == nil {
		t.Fatalf("%+v", res)
	}
	mustContain(t, res.Send.Text, "💬 <b>Elektr energiyasi</b> (Hovli) uchun qancha toʻladingiz?",
		"⚠️ Keyingi xabaringizdagi summa <b>Elektr energiyasi</b> toʻlovi sifatida yoziladi va shu xizmatga bogʻlanadi")
	r := e.send("221 040 karta")
	mustContain(t, r.Text, "✅ <b>Elektr energiyasi</b> toʻlovi yozildi",
		"↩️ Xabaringiz savolga javob sifatida qabul qilindi: bu — <b>Elektr energiyasi</b> toʻlovi.",
		"<b>221 040 soʻm</b>", "🏷 Kommunal toʻlovlar", "👛 Humo", "🔗 Xizmat: Elektr energiyasi (Hovli)")
	tx := e.last()
	if tx.UtilityServiceID == nil || *tx.UtilityServiceID != e.elec.ID || tx.AmountMinor != 22_104_000 || *tx.CategoryID != e.utilCat {
		t.Fatalf("%+v", tx)
	}
	if !hasButton(r, "ta:"+ref(e.hh, tx.ID)) || !hasButton(r, "td:"+ref(e.hh, tx.ID)) {
		t.Fatalf("%v", buttons(r))
	}
	// Pressed again: paid this month, no question.
	res = e.press(data)
	mustContain(t, res.Send.Text, "✅ <b>Elektr energiyasi</b>: noyabr oyi uchun toʻlov allaqachon yozilgan — 221 040 soʻm (bugun).")
	if _, st := e.m.Dialogs.Get(e.tg); st != dialogNone {
		t.Fatal("asked again")
	}
	// And the reminder for that month is now dropped.
	e.dropped("paid via bot", notify.KindUtilityBill, e.billPayload(notify.StageDay))
	// A redelivered answer (same message) records nothing new.
	e.msg--
	e.send("221 040 karta")
	if e.txCount() != 1 {
		t.Fatalf("%d", e.txCount())
	}
}

// ── Readings ────────────────────────────────────────────────────────────────

func TestReadingDialogue(t *testing.T) {
	e := newUtilEnv(t)
	res := e.press("ur:" + ref(e.hh, e.elec.ID))
	mustContain(t, res.Send.Text, "💬 <b>Elektr energiyasi</b> (Hovli) — hisoblagich koʻrsatkichini yozing",
		"Oxirgi koʻrsatkich: <b>12 345,6 kVt·soat</b> (15-oktyabr).",
		"⚠️ Keyingi xabaringizdagi raqam <b>koʻrsatkich</b> sifatida yoziladi — xarajat sifatida emas.")
	// Not a number: still open; a photo now is refused.
	mustContain(t, e.send("koʻp").Text, "Koʻrsatkichni tushunmadim", "Savol hali ochiq")
	mustContain(t, e.photo("ph1").Text, "Avval koʻrsatkich raqamini yozing")
	// Lower than the previous: the bot asks instead of failing or guessing.
	r := e.send("12 300")
	mustContain(t, r.Text, "💬 ⚠️ <b>12 300 kVt·soat</b> oldingi koʻrsatkichdan (<b>12 345,6 kVt·soat</b>, 15-oktyabr) kichik. Hozircha hech narsa yozilmadi.",
		"Hisoblagich almashtirildimi?")
	if !hasButton(r, "uy:"+ref(e.hh, e.elec.ID)) || !hasButton(r, "un:"+ref(e.hh, e.elec.ID)) || !hasButton(r, "qx:"+ref(e.hh, e.elec.ID)+":3") {
		t.Fatalf("%v", buttons(r))
	}
	if n := len(e.w.util().readings[e.elec.ID]); n != 2 {
		t.Fatalf("%d readings", n)
	}
	// "Qayta yozaman": asked again; then the right value.
	res = e.press("un:" + ref(e.hh, e.elec.ID))
	mustContain(t, res.Edit.Text, "hisoblagich koʻrsatkichini yozing")
	r = e.send("12 845,6")
	mustContain(t, r.Text, "✅ Koʻrsatkich yozildi: <b>Elektr energiyasi</b> · Hovli",
		"↩️ Xabaringiz savolga javob sifatida qabul qilindi: bu — hisoblagich koʻrsatkichi, xarajat emas.",
		"📟 <b>12 845,6 kVt·soat</b> (bugun)", "Oldingi: 12 345,6 kVt·soat (15-oktyabr)", "Sarf: <b>500 kVt·soat</b>, 31 kunda",
		"Kuniga oʻrtacha: 16,129 kVt·soat", "💰 Kutilayotgan summa: <b>360 000 soʻm</b>",
		"  • 200 kVt·soat × 450 soʻm = 90 000 soʻm", "  • 300 kVt·soat × 900 soʻm = 270 000 soʻm",
		"📷 Hisoblagich rasmini hozir yuborsangiz, shu koʻrsatkichga biriktiraman.")
	if e.txCount() != 0 {
		t.Fatal("a reading became an expense")
	}
	rs := e.w.util().readings[e.elec.ID]
	last := rs[len(rs)-1]
	if last.Value != *q("12845.6") || last.Reset {
		t.Fatalf("%+v", last)
	}
	// The photo sent next is attached; a second one is not.
	r = e.photo("AgACAgIAAxkBAAIC")
	mustContain(t, r.Text, "📷 Rasm <b>Elektr energiyasi</b> koʻrsatkichiga biriktirildi (bugun, 12 845,6 kVt·soat).")
	if last.PhotoFileID == nil || *last.PhotoFileID != "AgACAgIAAxkBAAIC" {
		t.Fatal("photo not attached")
	}
	mustContain(t, e.photo("ph2").Text, "Rasmni nimaga biriktirishni bilmayman")
	// A second reading today: said so, nothing changes.
	res = e.press("ur:" + ref(e.hh, e.elec.ID))
	mustContain(t, res.Send.Text, "bugungi koʻrsatkich allaqachon yozilgan — 12 845,6 kVt·soat")
}

func TestReadingMeterReplaced(t *testing.T) {
	e := newUtilEnv(t)
	e.press("ur:" + ref(e.hh, e.elec.ID))
	e.send("150")
	res := e.press("uy:" + ref(e.hh, e.elec.ID))
	mustContain(t, res.Edit.Text, "📟 <b>150 kVt·soat</b> (bugun) — yangi hisoblagich", "Sarf: <b>150 kVt·soat</b>, 31 kunda")
	rs := e.w.util().readings[e.elec.ID]
	if last := rs[len(rs)-1]; !last.Reset || last.Value != *q("150") {
		t.Fatalf("%+v", last)
	}
	// Pressed twice: the question is closed, nothing is recorded again.
	res = e.press("uy:" + ref(e.hh, e.elec.ID))
	if res.Edit.Text != T("uz", msgAskClosed) || len(e.w.util().readings[e.elec.ID]) != 3 {
		t.Fatalf("%+v", res)
	}
	// A text ends the photo wait.
	e.send("/bugun")
	mustContain(t, e.photo("late").Text, "Rasmni nimaga biriktirishni bilmayman")
}

func TestReadingWithoutPreviousOrTariff(t *testing.T) {
	e := newUtilEnv(t)
	water := e.w.service(e.hh, utility.UtilityService{PropertyID: e.prop, Kind: "cold_water", Name: "Suv", Unit: "m3"})
	res := e.press("ur:" + ref(e.hh, water.ID))
	mustNotContain(t, res.Send.Text, "Oxirgi koʻrsatkich")
	r := e.send("15")
	mustContain(t, r.Text, "📟 <b>15 m³</b> (bugun)", "Bu birinchi koʻrsatkich: sarf keyingi koʻrsatkichdan keyin hisoblanadi.")
	e.w.util().readings[water.ID][0].ReadingOn = "2026-11-01"
	e.send("/bekor")
	e.press("ur:" + ref(e.hh, water.ID))
	r = e.send("18,5")
	mustContain(t, r.Text, "Sarf: <b>3,5 m³</b>, 14 kunda", "Tarif kiritilmagan")
	// A service without a meter has no reading button.
	if res := e.press("ur:" + ref(e.hh, e.gas.ID)); res.Toast != T("uz", msgNoMeter) {
		t.Fatalf("%+v", res)
	}
}

// ── Open-question state ─────────────────────────────────────────────────────

func TestOpenQuestionState(t *testing.T) {
	e := newUtilEnv(t)
	start := e.w.now
	// A number answers the question instead of becoming an expense.
	e.press("ur:" + ref(e.hh, e.elec.ID))
	e.send("12 400")
	if e.txCount() != 0 || len(e.w.util().readings[e.elec.ID]) != 3 {
		t.Fatal("not taken as the answer")
	}

	// A command cancels it, and says so.
	e.press("rp:" + ref(e.hh, e.kinder.ID) + ":20261115")
	r := e.send("/balans")
	if !strings.HasPrefix(r.Text, "✖️ Ochiq savol bekor qilindi, hech narsa yozilmadi.\n\n") || !strings.Contains(r.Text, "Balans") {
		t.Fatalf("%q", r.Text)
	}
	r = e.send("50 ming")
	mustContain(t, r.Text, "✅ Xarajat yozildi")
	if e.txCount() != 1 {
		t.Fatal()
	}
	// /bekor and the cancel button.
	e.press("rp:" + ref(e.hh, e.kinder.ID) + ":20261115")
	if r := e.send("/bekor"); r.Text != T("uz", msgAskCancelled) {
		t.Fatalf("%q", r.Text)
	}
	if r := e.send("/bekor"); r.Text != T("uz", msgNothingToCancel) {
		t.Fatalf("%q", r.Text)
	}
	e.press("rp:" + ref(e.hh, e.kinder.ID) + ":20261115")
	if res := e.press("qx:" + ref(e.hh, e.elec.ID) + ":3"); res.Edit.Text != T("uz", msgAskClosed) {
		t.Fatalf("another question's cancel: %+v", res) // not this question's button
	}
	if res := e.press("qx:" + ref(e.hh, e.kinder.ID) + ":2"); res.Edit.Text != T("uz", msgAskCancelled) {
		t.Fatalf("%+v", res)
	}
	if _, st := e.m.Dialogs.Get(e.tg); st != dialogNone {
		t.Fatal("still open")
	}

	// Expired: a late bare number is not recorded; the next one is.
	e.press("rp:" + ref(e.hh, e.kinder.ID) + ":20261115")
	e.w.now = start.Add(questionTTL + time.Minute)
	r = e.send("800 ming")
	mustContain(t, r.Text, "⌛ Bu xabarni javob sifatida qabul qila olmayman", "Hech narsa yozilmadi.")
	if e.txCount() != 1 {
		t.Fatal("late answer recorded")
	}
	e.send("800 ming")
	if e.txCount() != 2 {
		t.Fatal("ordinary entry blocked")
	}
	// An expired question does not stop words with a number.
	e.press("rp:" + ref(e.hh, e.kinder.ID) + ":20261115")
	e.w.now = e.w.now.Add(questionTTL + time.Minute)
	mustContain(t, e.send("non 5 ming").Text, "✅ Xarajat yozildi")

	// Per user: someone else's number is theirs.
	otherTg := int64(600)
	other := e.w.user(otherTg)
	om := e.w.join(other, e.hh, "Bizning uy", "adult")
	e.w.account(e.hh, &om, "Hamyon", "cash", "UZS")
	e.press("rp:" + ref(e.hh, e.kinder.ID) + ":20261115")
	mustContain(t, e.sendAs(otherTg, "30 ming").Text, "✅ Xarajat yozildi", "👛 Hamyon")
	mustContain(t, e.send("700 ming").Text, "bu — <b>Bogʻcha</b> toʻlovi")

	// A reply to a prompt the bot forgot (restart) is refused, whatever it says.
	e.msg++
	r, _, _ = e.m.Message(context.Background(), Incoming{ChatID: e.tg, ChatType: "private", MessageID: e.msg, From: auth.TelegramUser{ID: e.tg},
		Text: "taksi 20000", ReplyText: "💬 Bogʻcha — 15-noyabr muddati uchun qancha toʻladingiz?"})
	mustContain(t, r.Text, "⌛ Bu xabarni javob sifatida qabul qila olmayman")

	// Just after a restart, a bare number is not recorded; an entry with words is.
	n := e.txCount()
	e.m.Dialogs = NewDialogs(e.m.Now)
	mustContain(t, e.send("450000").Text, "⌛")
	mustContain(t, e.send("bozor 45 ming").Text, "✅ Xarajat yozildi")
	if e.txCount() != n+1 {
		t.Fatal()
	}
}

func TestDialogsBounded(t *testing.T) {
	now := time.Date(2026, 11, 15, 7, 0, 0, 0, time.UTC)
	s := NewDialogs(func() time.Time { return now })
	s.max = 3
	for u := int64(1); u <= 3; u++ {
		if !s.Open(u, dialog{kind: askReading, hh: 1, target: u}) {
			t.Fatal(u)
		}
	}
	if s.Open(4, dialog{kind: askReading}) {
		t.Fatal("over the bound")
	}
	if !s.Open(2, dialog{kind: askBillAmount, hh: 1, target: 9}) { // replacing one's own is fine
		t.Fatal("replace")
	}
	if d, st := s.Get(2); st != dialogOpen || d.target != 9 {
		t.Fatal(d, st)
	}
	// Expired questions become tombstones, which make room when needed.
	now = now.Add(questionTTL + time.Second)
	if _, st := s.Get(1); st != dialogExpired {
		t.Fatal(st)
	}
	if !s.Open(4, dialog{kind: askReading}) || s.Len() > 3 {
		t.Fatalf("len %d", s.Len())
	}
	// Tombstones go away after tombstoneTTL; a photo wait leaves none.
	s.Open(5, dialog{kind: awaitPhoto})
	now = now.Add(tombstoneTTL + questionTTL)
	for u := int64(1); u <= 5; u++ {
		if _, st := s.Get(u); st != dialogNone {
			t.Fatalf("user %d: %v", u, st)
		}
	}
	if s.Len() != 0 {
		t.Fatalf("len %d", s.Len())
	}
	// A full store refuses a new question with a calm toast.
	e := newUtilEnv(t)
	e.m.Dialogs.max = 0
	if res := e.press("ur:" + ref(e.hh, e.elec.ID)); res.Toast != T("uz", msgDialogsFull) || res.Send != nil {
		t.Fatalf("%+v", res)
	}
	var nilStore *Dialogs
	if nilStore.Clear(1) || nilStore.Open(1, dialog{}) || nilStore.RecentStart() {
		t.Fatal("nil store")
	}
}

// ── Reports ─────────────────────────────────────────────────────────────────

func TestUtilitiesReport(t *testing.T) {
	e := newUtilEnv(t)
	r := e.send("/kommunal")
	mustContain(t, r.Text, "🏠 <b>Kommunal</b> · «Bizning uy» · noyabr", "<b>Hovli</b>",
		"⏰ <b>Elektr energiyasi</b> — ertaga toʻlov kuni",
		"└ 📟 12 345,6 kVt·soat (15-oktyabr) · ⏰ koʻrsatkich kutilmoqda (15-noyabr) · 💰 ~221 040 soʻm",
		"▫️ <b>Gaz</b> — toʻlov kuni 25-noyabr")
	if strings.Index(r.Text, "Elektr") > strings.Index(r.Text, "Gaz") {
		t.Fatal("attention first")
	}
	if !hasButton(r, "ur:"+ref(e.hh, e.elec.ID)) || !hasButton(r, "ub:"+ref(e.hh, e.elec.ID)+":20261116") || !hasButton(r, "ub:"+ref(e.hh, e.gas.ID)+":20261125") {
		t.Fatalf("%v", buttons(r))
	}
	allFit(t, r)
	// Paid, prepaid, anomaly; the attention item (gas: prepaid low) comes first.
	e.w.tx(e.hh, ledger.Transaction{Type: "expense", AmountMinor: 15_000_000, Currency: "UZS", AccountID: &e.cash, UtilityServiceID: &e.elec.ID, OccurredAt: e.w.now.Add(-time.Hour)})
	bal, days := int64(4_000_000), int64(3)
	e.gas.Prepaid = true
	e.gas.Status.PrepaidBalanceMinor, e.gas.Status.PrepaidDaysLeft = &bal, &days
	pct := 54
	e.elec.Status.AnomalyPercent = &pct
	e.w.reading(e.elec.ID, "2026-11-15", "12845.6")
	r = e.send("/kommunal")
	mustContain(t, r.Text, "✅ <b>Elektr energiyasi</b> — toʻlangan: 150 000 soʻm (bugun)", "📈 sarf +40%",
		"▫️ <b>Gaz</b> — toʻlov kuni 25-noyabr\n└ 🔋 40 000 soʻm (~3 kunga yetadi)")
	mustNotContain(t, r.Text, "koʻrsatkich kutilmoqda")
	if hasButton(r, "ub:"+ref(e.hh, e.elec.ID)+":20261116") {
		t.Fatal("pay button on a paid service")
	}
	// A viewer reads it without buttons; a child cannot.
	viewerTg, childTg := int64(701), int64(702)
	e.w.join(e.w.user(viewerTg), e.hh, "Bizning uy", "viewer")
	e.w.join(e.w.user(childTg), e.hh, "Bizning uy", "child")
	if r := e.sendAs(viewerTg, "/kommunal"); r.Markup != nil || !strings.Contains(r.Text, "Elektr energiyasi") {
		t.Fatalf("%+v", r)
	}
	mustContain(t, e.sendAs(childTg, "/kommunal").Text, "hisobotlarni koʻrishga ruxsat bermaydi")

	// Empty household.
	e.w.util().services[e.hh] = nil
	r = e.send("/kommunal")
	mustContain(t, r.Text, "Hali kommunal xizmat qoʻshilmagan")
}

func TestPaymentsReport(t *testing.T) {
	e := newUtilEnv(t)
	overdueAmount := int64(12_000_000)
	e.w.rule(e.hh, utility.RecurringRule{Title: "Internet <Uzonline>", Kind: "expense", AmountMinor: &overdueAmount,
		CategoryID: e.w.cat(e.hh, "other_expense"), MemberID: e.member, NextDueOn: "2026-11-10"})
	far := e.w.rule(e.hh, utility.RecurringRule{Title: "Sugʻurta", Kind: "expense", AmountMinor: &overdueAmount,
		CategoryID: e.w.cat(e.hh, "other_expense"), MemberID: e.member, NextDueOn: "2026-12-20"})
	r := e.send("/tolovlar")
	mustContain(t, r.Text, "📋 <b>Toʻlovlar</b> · «Bizning uy» · 15-noyabr – 29-noyabr",
		"⚠️ <b>Muddati oʻtgan</b>\n• 10-noyabr · <b>Internet &lt;Uzonline&gt;</b> — 120 000 soʻm",
		"📅 <b>Yaqin ikki hafta</b>",
		"• bugun · <b>Ijara</b> — 3 000 000 soʻm", "• bugun · <b>Bogʻcha</b> — summa har safar har xil",
		"• ertaga · <b>Elektr energiyasi</b> (Hovli) — ~221 040 soʻm",
		"• 20-noyabr · <b>Maosh</b> — ➕ tushum 5 000 000 soʻm",
		"• 25-noyabr · <b>Gaz</b> (Hovli) — summani toʻlaganda yozasiz")
	mustNotContain(t, r.Text, "Sugʻurta", "<Uzonline>")
	if strings.Index(r.Text, "Internet") > strings.Index(r.Text, "Ijara") {
		t.Fatal("overdue first")
	}
	b := buttons(r)
	if len(b) != 10 || !strings.HasPrefix(b[0], "✅ Toʻladim: Internet <Uzonlin…|wp:") || !strings.HasPrefix(b[1], "⏭|ws:") {
		t.Fatalf("%q", b)
	}
	if !hasButton(r, "wp:"+ref(e.hh, e.salary.ID)+":20261120") || !hasButton(r, "ub:"+ref(e.hh, e.elec.ID)+":20261116") {
		t.Fatalf("%v", b)
	}
	allFit(t, r)
	// Paid this month: the next bill (16 December) is outside the window.
	e.w.tx(e.hh, ledger.Transaction{Type: "expense", AmountMinor: 1, Currency: "UZS", AccountID: &e.cash, UtilityServiceID: &e.elec.ID, OccurredAt: e.w.now})
	mustNotContain(t, e.send("/tolovlar").Text, "Elektr")
	_ = far

	// Viewer: no buttons. Empty.
	viewerTg := int64(703)
	e.w.join(e.w.user(viewerTg), e.hh, "Bizning uy", "viewer")
	if r := e.sendAs(viewerTg, "/tolovlar"); r.Markup != nil {
		t.Fatal("viewer buttons")
	}
	e.w.util().rules[e.hh] = nil
	e.w.util().services[e.hh] = nil
	mustContain(t, e.send("/tolovlar").Text, "Keyingi ikki haftada kutilayotgan toʻlov yoʻq.")
}

func TestUtilityReportsFitOneMessage(t *testing.T) {
	e := newUtilEnv(t)
	long := strings.Repeat("Juda uzun nomli xizmat ", 3)
	for i := range 100 {
		p := e.w.property(e.hh, "Obyekt "+strconv.Itoa(i%20)+" "+long)
		e.w.service(e.hh, utility.UtilityService{PropertyID: p, Kind: "other", Name: long + strconv.Itoa(i), Unit: "kwh", BillingDay: day(int32(i%28 + 1))})
		amount := int64(i + 1)
		e.w.rule(e.hh, utility.RecurringRule{Title: long + strconv.Itoa(i), Kind: "expense", AmountMinor: &amount,
			CategoryID: e.w.cat(e.hh, "other_expense"), MemberID: e.member, NextDueOn: "2026-11-1" + strconv.Itoa(i%10)})
	}
	for _, cmd := range []string{"/kommunal", "/tolovlar"} {
		r := e.send(cmd)
		checkFits(t, cmd, r.Text)
		if !strings.Contains(r.Text, "… va yana") {
			t.Fatalf("%s: no overflow line", cmd)
		}
		if n := len(buttons(r)); n == 0 || n > 2*reportButtons {
			t.Fatalf("%s: %d buttons", cmd, n)
		}
		allFit(t, r)
	}
}

// ── Auto-link ───────────────────────────────────────────────────────────────

func TestUtilityAutoLink(t *testing.T) {
	e := newUtilEnv(t)
	r := e.send("svet 120 ming")
	tx := e.w.onlyTx(e.hh)
	if tx.UtilityServiceID == nil || *tx.UtilityServiceID != e.elec.ID {
		t.Fatalf("not linked: %+v", tx)
	}
	mustContain(t, r.Text, "🔗 <b>Elektr energiyasi</b> toʻlovi sifatida bogʻlandi", "🏷 Kommunal toʻlovlar")
	// The link survives a correction view.
	res := e.press("tv:" + ref(e.hh, tx.ID))
	mustContain(t, res.Edit.Text, "🔗 <b>Elektr energiyasi</b>")
	delete(e.w.txs[e.hh], tx.ID)

	water := e.w.service(e.hh, utility.UtilityService{PropertyID: e.prop, Kind: "cold_water", Name: "Sovuq suv", CategoryID: &e.utilCat})
	for _, c := range []struct {
		text string
		want int64 // 0: no link
	}{
		{"за свет 85000", e.elec.ID},
		{"svetga 50 ming", e.elec.ID},
		{"газ пули 40 ming", e.gas.ID},
		{"gaz toʻlovi 40 ming", e.gas.ID},
		{"sovuq suv 30 ming", water.ID},
		{"suv puliga 30 ming", water.ID},
		// Regression: everyday purchases are not bills.
		{"газ 40 ming", 0},           // car fuel (metan) as often as the bill
		{"mashina gaz 40 ming", 0},   // car fuel
		{"suv 5 ming", 0},            // bottled water
		{"ichimlik suvi 12 ming", 0}, // bottled water
		{"вода 8000", 0},
		{"internet 100 ming", 0},   // zero internet services
		{"svet va gaz 90 ming", 0}, // two kinds named
		{"bozor 50 ming", 0},
	} {
		e.send(c.text)
		var got *ledger.Transaction
		for _, t2 := range e.w.txs[e.hh] {
			got = t2
		}
		if (c.want == 0) != (got.UtilityServiceID == nil) || (c.want != 0 && *got.UtilityServiceID != c.want) {
			t.Errorf("%q: link %v, want %d", c.text, got.UtilityServiceID, c.want)
		}
		delete(e.w.txs[e.hh], got.ID)
	}
	// Regression: words that name the bill, but recorded in a category chosen
	// for something else (here a phrase the household taught), do not link.
	e.w.aliases[e.hh]["svet"] = e.w.cat(e.hh, "transport")
	e.send("svet 60 ming")
	if t2 := e.w.onlyTx(e.hh); t2.UtilityServiceID != nil || *t2.CategoryID != e.w.cat(e.hh, "transport") {
		t.Fatalf("linked in another category: %+v", t2)
	}
	delete(e.w.aliases[e.hh], "svet")
	for id := range e.w.txs[e.hh] {
		delete(e.w.txs[e.hh], id)
	}
	if !linkAllowed(ledger.Category{ID: e.utilCat}, *e.elec) || linkAllowed(ledger.Category{ID: e.w.cat(e.hh, "food")}, *e.elec) {
		t.Fatal("linkAllowed")
	}
	// Two services of the kind: no link, no question.
	e.w.service(e.hh, utility.UtilityService{PropertyID: e.w.property(e.hh, "Dacha"), Kind: "electricity", Name: "Dacha svet"})
	r = e.send("svet 120 ming")
	if t2 := e.w.onlyTx(e.hh); t2.UtilityServiceID != nil || strings.Contains(r.Text, "🔗") || r.Markup == nil {
		t.Fatalf("linked with two: %+v", t2)
	}
	// Income is never linked.
	if k, ok := utilityKindOf("+5 mln svet"); !ok || k != "electricity" {
		t.Fatal(k)
	}
	for note, want := range map[string]string{
		"issiq suv": "hot_water", "suv": "", "sovuq suv": "cold_water", "Горячая вода": "hot_water", "отопление": "heating",
		"интернет": "internet", "elektr energiyasi": "electricity", "gazeta": "", "gaz svet": "", "": "",
		"gaz": "", "gazga": "", "benzin gaz": "", "gaz puli": "gas", "Газ тўлови": "gas", "оплата газа": "gas",
		"ichimlik suvi": "", "suv puli": "cold_water", "musor": "", "musor puli": "waste", "tok": "",
	} {
		if got, _ := utilityKindOf(note); got != want {
			t.Errorf("%q: %q, want %q", note, got, want)
		}
	}
}

// ── Roles and crafted data ──────────────────────────────────────────────────

func TestUtilityRoles(t *testing.T) {
	e := newUtilEnv(t)
	viewerTg, proxyTg := int64(801), int64(802)
	e.w.join(e.w.user(viewerTg), e.hh, "Bizning uy", "viewer")
	proxy := e.w.user(proxyTg)
	pm := e.w.join(proxy, e.hh, "Bizning uy", "proxy")
	e.w.account(e.hh, &pm, "Vakil naqd", "cash", "UZS")
	for _, d := range []string{
		"rp:" + ref(e.hh, e.rent.ID) + ":20261115", "rs:" + ref(e.hh, e.rent.ID) + ":20261115",
		"ub:" + ref(e.hh, e.elec.ID) + ":20261116", "ur:" + ref(e.hh, e.elec.ID),
	} {
		if res := e.pressAs(viewerTg, d); res.Toast != T("uz", msgForbiddenShort) || res.Send != nil || res.Edit != nil {
			t.Fatalf("viewer %s: %+v", d, res)
		}
	}
	if e.txCount() != 0 || e.rent.NextDueOn != "2026-11-15" {
		t.Fatal("viewer changed something")
	}
	// A proxy records readings and payments.
	e.pressAs(proxyTg, "ur:"+ref(e.hh, e.elec.ID))
	mustContain(t, e.sendAs(proxyTg, "12 400").Text, "✅ Koʻrsatkich yozildi")
	res := e.pressAs(proxyTg, "rp:"+ref(e.hh, e.rent.ID)+":20261115")
	mustContain(t, res.Edit.Text, "toʻlov yozildi", "👛 Vakil naqd")
	if tx := e.last(); tx.MemberID != e.member || tx.CreatedBy != pm {
		t.Fatalf("recorded in the rule member's name: %+v", tx)
	}
}

func TestUtilityCraftedCallbacks(t *testing.T) {
	e := newUtilEnv(t)
	// Another household's user (with their own household) presses our ids.
	otherTg := int64(901)
	other := e.w.user(otherTg)
	hh2 := e.w.household("Begona")
	m2 := e.w.join(other, hh2, "Begona", "owner")
	e.w.account(hh2, &m2, "Naqd", "cash", "UZS")
	for _, hh := range []int64{e.hh, hh2} {
		for _, d := range []string{
			"rp:" + ref(hh, e.rent.ID) + ":20261115", "rs:" + ref(hh, e.rent.ID) + ":20261115",
			"wp:" + ref(hh, e.kinder.ID) + ":20261115", "ws:" + ref(hh, e.kinder.ID) + ":20261115",
			"ub:" + ref(hh, e.elec.ID) + ":20261116", "ur:" + ref(hh, e.elec.ID),
			"uy:" + ref(hh, e.elec.ID), "un:" + ref(hh, e.elec.ID), "qx:" + ref(hh, e.elec.ID) + ":3",
		} {
			res := e.pressAs(otherTg, d)
			if res.Send != nil && strings.HasPrefix(res.Send.Text, "💬") {
				t.Fatalf("%s: asked %+v", d, res)
			}
			if res.Edit != nil && strings.Contains(res.Edit.Text, "Ijara") {
				t.Fatalf("%s: %+v", d, res)
			}
		}
	}
	if e.txCount() != 0 || len(e.w.txs[hh2]) != 0 || e.rent.NextDueOn != "2026-11-15" || e.kinder.NextDueOn != "2026-11-15" ||
		len(e.w.util().readings[e.elec.ID]) != 2 || e.w.util().skips != 0 {
		t.Fatal("a foreign press changed something")
	}
	if _, st := e.m.Dialogs.Get(otherTg); st != dialogNone {
		t.Fatal("a foreign press opened a question")
	}
	// Our own reset button without an open question does nothing.
	if res := e.press("uy:" + ref(e.hh, e.elec.ID)); res.Edit.Text != T("uz", msgAskClosed) {
		t.Fatalf("%+v", res)
	}
}

// ── Parsing and formatting ──────────────────────────────────────────────────

func TestUtilityParseAction(t *testing.T) {
	good := map[string]action{
		"ub:1:2:20261116": {op: "ub", hh: 1, id: 2, arg: 20261116},
		"ur:1:2":          {op: "ur", hh: 1, id: 2},
		"uy:1:2":          {op: "uy", hh: 1, id: 2},
		"un:1:2":          {op: "un", hh: 1, id: 2},
		"rp:1:2:20261115": {op: "rp", hh: 1, id: 2, arg: 20261115},
		"rs:1:2:20261115": {op: "rs", hh: 1, id: 2, arg: 20261115},
		"wp:1:2:20261115": {op: "wp", hh: 1, id: 2, arg: 20261115},
		"ws:1:2:20261115": {op: "ws", hh: 1, id: 2, arg: 20261115},
		"qx:1:2:3":        {op: "qx", hh: 1, id: 2, arg: 3},
	}
	for data, want := range good {
		if a, known, valid := parseAction(data); !known || !valid || a != want {
			t.Errorf("%q: %+v %v %v", data, a, known, valid)
		}
	}
	for _, data := range []string{"ub:1:2", "ur:1:2:3", "rp:0:2:20261115", "rp:1:0:20261115", "rp:1:2:0", "rs:1:2:-1",
		"qx:1:2", "rp:1:2:2026-11-15", "ur:1:x"} {
		if _, known, valid := parseAction(data); !known || valid {
			t.Errorf("%q: known=%v valid=%v", data, known, valid)
		}
	}
	if s := cbData(cbRulePay, 1<<63-1, 1<<63-1, 22001231); len(s) > maxCallbackData {
		t.Fatalf("%d bytes", len(s))
	}
	for _, n := range []int64{20261131, 19991231, 22010101, 2026111, 0} {
		if _, ok := numDate(n); ok {
			t.Errorf("%d accepted", n)
		}
	}
	if d, ok := numDate(20280229); !ok || d.Format(time.DateOnly) != "2028-02-29" {
		t.Error("leap day")
	}
}

func TestParseReading(t *testing.T) {
	for in, want := range map[string]string{
		"12345": "12345", "12 345": "12345", "12 345,6": "12345.6", "12345.678": "12345.678", " 0 ": "0",
		"1 234 567,5": "1234567.5", "12 345": "12345", "7,05": "7.05",
	} {
		got, ok := parseReading(in)
		if !ok || got.String() != want {
			t.Errorf("%q: %v %v, want %s", in, got, ok, want)
		}
	}
	for _, in := range []string{"", "abc", "12,3456", "1,2,3", "12 34", "1234 567", "-5", "12 345 kvt", "1e5", ",5", "5,", "12  345", "１２"} {
		if v, ok := parseReading(in); ok {
			t.Errorf("%q accepted as %v", in, v)
		}
	}
	if s := qtyText(*q("1234567.5")); s != "1 234 567,5" {
		t.Error(s)
	}
	if s := qtyText(*q("0.005")); s != "0,005" {
		t.Error(s)
	}
	parts := tierBreakdown(meter.Tariff{{UpTo: q("100"), PriceMinor: 29_500}, {UpTo: q("200"), PriceMinor: 59_000}, {PriceMinor: 90_000}}, *q("150.5"), 30)
	if len(parts) != 2 || parts[0].cost != 2_950_000 || parts[1].qty != *q("50.5") || parts[1].cost != 2_979_500 {
		t.Fatalf("%+v", parts)
	}
	if !bareNumber("450 000") || !bareNumber("12 345,6") || !bareNumber("1,5 mln") || bareNumber("bozor 45") || bareNumber("salom") {
		t.Fatal("bareNumber")
	}
}

func TestHelpMentionsUtilities(t *testing.T) {
	e := newUtilEnv(t)
	mustContain(t, e.send("/yordam").Text, "/kommunal — kommunal xizmatlar", "/tolovlar — yaqin ikki haftadagi toʻlovlar", "/bekor")
	mustContain(t, startReply("uz", "A", "http://x").Text, "/kommunal", "/tolovlar")
	// Every prompt starts with the mark that recognises replies to it.
	for _, k := range []string{msgBillPrompt, msgRulePrompt, msgIncPrompt, msgReadingPrompt, msgResetPrompt} {
		if !strings.HasPrefix(T("uz", k), T("uz", msgPromptMark)) {
			t.Errorf("%s does not start with the prompt mark", k)
		}
	}
}

// Regression: a bill answered from its reminder is paid for the month of the
// billing date, whatever day it is paid on.
func TestBillPaidForItsMonth(t *testing.T) {
	e := newUtilEnv(t)
	inet := e.w.service(e.hh, utility.UtilityService{PropertyID: e.prop, Kind: "internet", Name: "Internet", BillingDay: day(1), CategoryID: &e.utilCat})
	e.w.tx(e.hh, ledger.Transaction{Type: "expense", AmountMinor: 12_000_000, Currency: "UZS", AccountID: &e.cash, UtilityServiceID: &inet.ID,
		OccurredAt: time.Date(2026, 11, 2, 5, 0, 0, 0, time.UTC)}) // November's bill
	// 30 November, 10:00 in Tashkent: the reminder of the 1 December bill.
	e.w.now = time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)
	dec := notify.UtilityBillPayload{HouseholdID: e.hh, ServiceID: inet.ID, PropertyID: e.prop, PropertyName: "Hovli",
		ServiceKind: "internet", ServiceName: "Internet", Stage: notify.StageBefore, BillingOn: "2026-12-01"}
	e.mustNotice(notify.KindUtilityBill, dec)
	data := "ub:" + ref(e.hh, inet.ID) + ":20261201"
	e.press(data)
	e.send("120 000")
	var paid *ledger.Transaction
	for _, t2 := range e.w.txs[e.hh] {
		if t2.AmountMinor == 12_000_000 && t2.OccurredAt.After(time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)) {
			paid = t2
		}
	}
	if paid == nil || paid.UtilityPeriod == nil || *paid.UtilityPeriod != "2026-12" {
		t.Fatalf("December's bill paid on 30 November: %+v", paid)
	}
	// Still 30 November: /tolovlar does not list the 1 December bill as due.
	mustNotContain(t, e.send("/tolovlar").Text, "Internet")
	// 1 December: paid — no reminder, /kommunal says so, no second question.
	e.w.now = time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	dec.Stage = notify.StageDay
	e.dropped("paid the day before", notify.KindUtilityBill, dec)
	mustContain(t, e.send("/kommunal").Text, "✅ <b>Internet</b> — toʻlangan: 120 000 soʻm")
	res := e.press(data)
	mustContain(t, res.Send.Text, "<b>Internet</b>: dekabr oyi uchun toʻlov allaqachon yozilgan — 120 000 soʻm")
	if _, st := e.m.Dialogs.Get(e.tg); st != dialogNone {
		t.Fatal("asked again")
	}

	// November's electricity bill (16 November) paid late, on 2 December:
	// it is November's, and December's reminder still comes.
	e.w.now = time.Date(2026, 12, 2, 5, 0, 0, 0, time.UTC)
	e.press("ub:" + ref(e.hh, e.elec.ID) + ":20261116")
	e.send("221 040")
	var late *ledger.Transaction
	for _, t2 := range e.w.txs[e.hh] {
		if t2.UtilityServiceID != nil && *t2.UtilityServiceID == e.elec.ID {
			late = t2
		}
	}
	if late == nil || *late.UtilityPeriod != "2026-11" {
		t.Fatalf("late payment: %+v", late)
	}
	e.w.now = time.Date(2026, 12, 15, 5, 0, 0, 0, time.UTC)
	p := e.billPayload(notify.StageBefore)
	p.BillingOn = "2026-12-16"
	mustContain(t, e.mustNotice(notify.KindUtilityBill, p).Text, "Elektr energiyasi")
}

// Regression: after a reading is saved, while its photo is awaited, a bare
// number (repeated, mistyped) is not an expense, and the reading's message
// delivered again by Telegram creates nothing.
func TestReadingSavedNotAnExpense(t *testing.T) {
	e := newUtilEnv(t)
	ctx := context.Background()
	e.press("ur:" + ref(e.hh, e.elec.ID))
	in := e.incoming("12 845,6")
	r, ok, err := e.m.Message(ctx, in)
	if err != nil || !ok {
		t.Fatal(err)
	}
	mustContain(t, r.Text, "✅ Koʻrsatkich yozildi")
	readings := func() int { return len(e.w.util().readings[e.elec.ID]) }
	if readings() != 3 {
		t.Fatal(readings())
	}
	// Telegram delivers the same message again: silently nothing.
	if r, ok, err := e.m.Message(ctx, in); err != nil || ok || r.Text != "" {
		t.Fatalf("redelivered: %q %v %v", r.Text, ok, err)
	}
	// The value typed again, or another bare number: explained, not recorded.
	for _, text := range []string{"12 845,6", "12845", "45 000"} {
		mustContain(t, e.send(text).Text, "<b>Elektr energiyasi</b>: koʻrsatkich allaqachon saqlangan (12 845,6 kVt·soat)",
			"xarajat sifatida ham yozilmadi", "<i>150 ming bozor</i>")
	}
	if e.txCount() != 0 || readings() != 3 {
		t.Fatalf("recorded: %d transactions, %d readings", e.txCount(), readings())
	}
	// The photo still attaches; the reading's message is still recognised after it.
	mustContain(t, e.photo("ph").Text, "📷 Rasm <b>Elektr energiyasi</b> koʻrsatkichiga biriktirildi")
	if _, ok, _ := e.m.Message(ctx, in); ok {
		t.Fatal("redelivered after the photo")
	}
	// The photo wait is over: a bare number is an expense again; so are words.
	mustContain(t, e.send("45 000").Text, "✅ Xarajat yozildi")
	if e.txCount() != 1 {
		t.Fatal(e.txCount())
	}

	// Without a photo: once the wait is over, a bare number is an ordinary expense.
	e.w.now = e.w.now.Add(24 * time.Hour)
	e.press("ur:" + ref(e.hh, e.elec.ID))
	e.send("13 000")
	mustContain(t, e.send("13 000").Text, "koʻrsatkich allaqachon saqlangan")
	mustContain(t, e.send("non 5 ming").Text, "✅ Xarajat yozildi") // words end the wait
	e.press("ur:" + ref(e.hh, e.gas.ID))                           // no meter: nothing opened
	e.w.now = e.w.now.Add(24 * time.Hour)
	e.press("ur:" + ref(e.hh, e.elec.ID))
	e.send("13 100")
	e.w.now = e.w.now.Add(photoTTL + time.Minute)
	n := e.txCount()
	mustContain(t, e.send("7 000").Text, "✅ Xarajat yozildi")
	if e.txCount() != n+1 {
		t.Fatal("not recorded after the wait")
	}
}
