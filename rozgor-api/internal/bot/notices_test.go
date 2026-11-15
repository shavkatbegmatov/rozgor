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
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
)

// family is env plus a second real member (the wife) with her own card.
type family struct {
	*env
	wifeTg   int64
	wifeUser int64
	wife     int64
	wifeCard int64
}

func newFamily(t *testing.T) *family {
	e := newEnv(t)
	f := &family{env: e, wifeTg: 600}
	e.w.name(e.hh, e.member, "Ali")
	f.wifeUser = e.w.user(f.wifeTg)
	f.wife = e.w.join(f.wifeUser, e.hh, "Bizning uy", "adult")
	e.w.name(e.hh, f.wife, "Zuhra")
	f.wifeCard = e.w.account(e.hh, &f.wife, "Uzcard", "card", "UZS")
	return f
}

func payload(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func (f *family) notice(userID int64, kind string, p any) (reply, error) {
	return f.m.Notice(context.Background(), notify.Notification{ID: 1, HouseholdID: f.hh, UserID: userID, TelegramID: 1, Locale: "uz", Kind: kind, Payload: payload(f.t, p)})
}

func (f *family) mustNotice(userID int64, kind string, p any) reply {
	f.t.Helper()
	r, err := f.notice(userID, kind, p)
	if err != nil {
		f.t.Fatalf("%s: %v", kind, err)
	}
	if !r.HTML {
		f.t.Fatalf("%s: not HTML", kind)
	}
	f.t.Logf("── %s ──\n%s\nbuttons: %v", kind, r.Text, buttons(r))
	return r
}

// transferToWife is the owner's pending transfer to the wife's card.
func (f *family) transferToWife(note string) *ledger.Transaction {
	return f.w.tx(f.hh, ledger.Transaction{
		Type: ledger.TypeTransfer, AmountMinor: 50_000_000, Currency: "UZS", AccountID: &f.cash,
		ToAccountID: &f.wifeCard, ToAmountMinor: ptr(int64(50_000_000)), ToCurrency: ptr("UZS"),
		MemberID: f.member, CreatedBy: f.member, Note: note, Purpose: ptr("allowance"),
		ConfirmStatus: ledger.ConfirmPending, ConfirmMemberID: &f.wife,
	})
}

func (f *family) pressAs(tg int64, data string) callbackResult {
	f.t.Helper()
	res, ok, err := f.m.Callback(context.Background(), Callback{From: auth.TelegramUser{ID: tg}, Data: data})
	if err != nil || !ok {
		f.t.Fatalf("%q: ok=%v err=%v", data, ok, err)
	}
	return res
}

func confirmData(op string, hh int64, tx *ledger.Transaction) string {
	return op + ":" + ref(hh, tx.ID) + ":" + strconv.FormatInt(tx.Version(), 10)
}

func TestNoticeConfirmRequest(t *testing.T) {
	f := newFamily(t)
	tx := f.transferToWife("<b>oylik</b> & bonus")
	r := f.mustNotice(f.wifeUser, notify.KindConfirmRequest, notify.ConfirmRequestPayload{TransactionID: tx.ID, Reason: "created"})
	mustContain(t, r.Text,
		"🔔 <b>Tasdiqlash soʻrovi</b> · «Bizning uy»\n<b>Ali</b> sizga tegishli amal yozdi:\n\n",
		"💸 Oʻtkazma: <b>500 000 soʻm</b>",
		"↗️ Qayerdan: Naqd pul (Ali)",
		"↘️ Qayerga: Uzcard (sizniki)",
		"🎯 Maqsad: choʻntak puli",
		"📅 bugun",
		"📝 &lt;b&gt;oylik&lt;/b&gt; &amp; bonus",
		"ℹ️ Bu — xabardorlik uchun: amal balansga allaqachon kiritilgan.",
		"rad eting: Ali uni tuzatadi yoki oʻchiradi.")
	ver := strconv.FormatInt(tx.Version(), 10)
	if !hasButton(r, "ca:"+ref(f.hh, tx.ID)+":"+ver) || !hasButton(r, "cr:"+ref(f.hh, tx.ID)+":"+ver) {
		t.Fatalf("buttons: %v", buttons(r))
	}
	for _, b := range buttons(r) {
		if data := b[strings.Index(b, "|")+1:]; len(data) > maxCallbackData {
			t.Fatalf("callback data too long: %q", data)
		}
	}

	// Changed.
	r = f.mustNotice(f.wifeUser, notify.KindConfirmRequest, notify.ConfirmRequestPayload{TransactionID: tx.ID, Reason: "changed"})
	mustContain(t, r.Text, "✏️ <b>Amal oʻzgartirildi</b> · «Bizning uy»\n<b>Ali</b> sizga tegishli amalni oʻzgartirdi — qaytadan koʻrib chiqing:")

	// Cross-currency, from the wife's dollars to the owner (internal repay): the owner is asked.
	usd := f.w.account(f.hh, &f.wife, "Dollar", "cash", "USD")
	pair := f.w.debt(f.hh, ledger.Debt{Kind: ledger.DebtInternal, MemberAID: &f.member, MemberBID: &f.wife, Currency: "UZS", BalanceMinor: -2_000_000})
	x := f.w.tx(f.hh, ledger.Transaction{
		Type: ledger.TypeTransfer, AmountMinor: 10_000, Currency: "USD", AccountID: &usd,
		ToAccountID: &f.cash, ToAmountMinor: ptr(int64(126_000_000)), ToCurrency: ptr("UZS"),
		MemberID: f.wife, CreatedBy: f.wife, ConfirmStatus: ledger.ConfirmPending, ConfirmMemberID: &f.member,
	})
	r = f.mustNotice(f.user, notify.KindConfirmRequest, notify.ConfirmRequestPayload{TransactionID: x.ID, Reason: "created"})
	mustContain(t, r.Text, "<b>Zuhra</b> sizga tegishli amal yozdi:", "💸 Oʻtkazma: <b>100 USD → 1 260 000 soʻm</b>",
		"↗️ Qayerdan: Dollar (Zuhra)", "↘️ Qayerga: Naqd pul (sizniki)")

	// An expense the owner paid for the wife, linked to their family debt.
	ex := f.w.tx(f.hh, ledger.Transaction{
		Type: ledger.TypeExpense, AmountMinor: 8_500_000, Currency: "UZS", AccountID: &f.cash,
		CategoryID: ptr(f.w.cat(f.hh, "health")), MemberID: f.wife, CreatedBy: f.member,
		DebtID: &pair, DebtDeltaMinor: ptr(int64(8_500_000)), ConfirmStatus: ledger.ConfirmPending, ConfirmMemberID: &f.wife,
	})
	r = f.mustNotice(f.wifeUser, notify.KindConfirmRequest, notify.ConfirmRequestPayload{TransactionID: ex.ID, Reason: "created"})
	mustContain(t, r.Text, "🛒 Xarajat: <b>85 000 soʻm</b>", "🏷 Sogʻliq va dori", "👛 Naqd pul (Ali)", "👤 Kim uchun: siz",
		"🤝 Oila ichidagi qarz sifatida yozilgan. Endi Ali sizga 20 000 soʻm qarzdor.")
	// The same debt from the owner's side and when settled.
	f.w.debts[f.hh][0].BalanceMinor = 3_000_000
	ex.ConfirmMemberID = &f.member
	r = f.mustNotice(f.user, notify.KindConfirmRequest, notify.ConfirmRequestPayload{TransactionID: ex.ID})
	mustContain(t, r.Text, "👤 Kim uchun: Zuhra", "Endi Zuhra sizga 30 000 soʻm qarzdor.", "👛 Naqd pul (sizniki)")
	f.w.debts[f.hh][0].BalanceMinor = 0
	r = f.mustNotice(f.user, notify.KindConfirmRequest, notify.ConfirmRequestPayload{TransactionID: ex.ID})
	mustContain(t, r.Text, "Endi oʻzaro qarz qolmadi.")

	// Nothing to send any more.
	for name, c := range map[string]struct {
		user int64
		p    notify.ConfirmRequestPayload
		prep func()
	}{
		"not the confirm member": {f.wifeUser, notify.ConfirmRequestPayload{TransactionID: x.ID}, func() {}},
		"deleted":                {f.wifeUser, notify.ConfirmRequestPayload{TransactionID: 999_999}, func() {}},
		"already decided": {f.wifeUser, notify.ConfirmRequestPayload{TransactionID: tx.ID}, func() {
			tx.ConfirmStatus = ledger.ConfirmConfirmed
		}},
		"recipient left": {f.wifeUser, notify.ConfirmRequestPayload{TransactionID: tx.ID}, func() {
			tx.ConfirmStatus = ledger.ConfirmPending
			f.w.members[f.wifeUser] = nil
		}},
	} {
		c.prep()
		if _, err := f.notice(c.user, notify.KindConfirmRequest, c.p); !errors.Is(err, errNoticeSkip) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Malformed rows fail permanently.
	if _, err := f.m.Notice(context.Background(), notify.Notification{HouseholdID: f.hh, UserID: f.user, Kind: notify.KindConfirmRequest, Payload: json.RawMessage(`{"transactionId":"x"}`)}); !errors.Is(err, notify.ErrPermanent) {
		t.Errorf("bad payload: %v", err)
	}
	if _, err := f.m.Notice(context.Background(), notify.Notification{HouseholdID: f.hh, UserID: f.user, Kind: "mystery", Payload: json.RawMessage(`{}`)}); !errors.Is(err, notify.ErrPermanent) {
		t.Errorf("unknown kind: %v", err)
	}
}

func TestNoticeConfirmRejected(t *testing.T) {
	f := newFamily(t)
	tx := f.transferToWife("")
	tx.ConfirmStatus = ledger.ConfirmRejected
	r := f.mustNotice(f.user, notify.KindConfirmRejected, notify.ConfirmRejectedPayload{TransactionID: tx.ID, RejectedByMemberID: f.wife})
	mustContain(t, r.Text,
		"❌ <b>Amal rad etildi</b> · «Bizning uy»\n<b>Zuhra</b> siz yozgan amalni rad etdi:\n\n",
		"💸 Oʻtkazma: <b>500 000 soʻm</b>", "↗️ Qayerdan: Naqd pul (sizniki)", "↘️ Qayerga: Uzcard (Zuhra)",
		"Amal hali ham balansda turibdi. Ilovada tekshirib, tuzating yoki oʻchiring — tuzatsangiz, tasdiq yana soʻraladi.")
	if r.Markup == nil || r.Markup.InlineKeyboard[0][0].WebApp == nil {
		t.Fatalf("no app button: %+v", r.Markup)
	}
	// Fixed meanwhile (pending again) or deleted: skipped.
	tx.ConfirmStatus = ledger.ConfirmPending
	if _, err := f.notice(f.user, notify.KindConfirmRejected, notify.ConfirmRejectedPayload{TransactionID: tx.ID, RejectedByMemberID: f.wife}); !errors.Is(err, errNoticeSkip) {
		t.Fatalf("fixed: %v", err)
	}
	delete(f.w.txs[f.hh], tx.ID)
	if _, err := f.notice(f.user, notify.KindConfirmRejected, notify.ConfirmRejectedPayload{TransactionID: tx.ID}); !errors.Is(err, errNoticeSkip) {
		t.Fatalf("deleted: %v", err)
	}
}

func TestNoticeReminders(t *testing.T) {
	f := newFamily(t) // today: 15 November 2026 in Tashkent
	due := func(stage, dir, date string, week int) string {
		return f.mustNotice(f.user, notify.KindDebtDue, notify.DebtDuePayload{
			Stage: stage, OverdueWeek: week, DueOn: date, Direction: dir, Currency: "UZS",
			BalanceMinor: 30_000_000, CounterpartyName: "Akmal <aka>", Title: "Telefon",
		}).Text
	}
	mustContain(t, due(notify.StageBefore, ledger.DebtLent, "2026-11-18", 0),
		"⏰ <b>Qarz muddati yaqinlashmoqda</b> · «Bizning uy»\n\n<b>Akmal &lt;aka&gt; (Telefon)</b> bizga qarzdor. Qolgan qarz: <b>300 000 soʻm</b>.\n"+
			"Qaytarish muddati: <b>18-noyabr</b> (3 kun qoldi).\n\nEslatib qoʻyishingiz mumkin. Qaytarilganda ilovada yozib qoʻying.")
	mustContain(t, due(notify.StageBefore, ledger.DebtBorrowed, "2026-11-18", 0),
		"Biz <b>Akmal &lt;aka&gt; (Telefon)</b> oldida qarzdormiz. Qolgan qarz: <b>300 000 soʻm</b>.",
		"Toʻlovni rejalashtiring. Qaytarganingizda ilovada yozib qoʻying.")
	mustContain(t, due(notify.StageBefore, ledger.DebtLent, "2026-11-15", 0), "Qaytarish muddati: <b>15-noyabr</b>.") // delivered late
	mustContain(t, due(notify.StageDue, ledger.DebtLent, "2026-11-15", 0),
		"⏰ <b>Bugun qarzni qaytarish kuni</b> · «Bizning uy»", "Qaytarish muddati: <b>bugun, 15-noyabr</b>.")
	mustContain(t, due(notify.StageDue, ledger.DebtBorrowed, "2026-11-15", 0), "Biz <b>Akmal")
	mustContain(t, due(notify.StageOverdue, ledger.DebtLent, "2026-11-01", 2),
		"⚠️ <b>Qarz muddati oʻtdi</b> · «Bizning uy»", "Qaytarish muddati <b>1-noyabr</b> edi — 2 hafta oʻtdi.")
	mustContain(t, due(notify.StageOverdue, ledger.DebtBorrowed, "2025-12-20", 1), "<b>20-dekabr 2025</b> edi — 1 hafta oʻtdi.", "Biz <b>")

	plan := func(stage, dir, date string) string {
		return f.mustNotice(f.user, notify.KindDebtPlan, notify.DebtPlanPayload{
			Stage: stage, PaymentOn: date, PlanAmountMinor: 120_000_000, Direction: dir, Currency: "UZS",
			BalanceMinor: 900_000_000, CounterpartyName: "Kapitalbank",
		}).Text
	}
	mustContain(t, plan(notify.StageBefore, ledger.DebtBorrowed, "2026-11-16"),
		"📅 <b>Ertaga oylik toʻlov kuni</b> · «Bizning uy»\n\nBiz <b>Kapitalbank</b> oldida qarzdormiz. Qolgan qarz: <b>9 000 000 soʻm</b>.\n"+
			"Oylik toʻlov: <b>1 200 000 soʻm</b> · toʻlov kuni: 16-noyabr.\n\nToʻlaganingizdan keyin ilovada yozib qoʻying.")
	mustContain(t, plan(notify.StageDay, ledger.DebtBorrowed, "2026-11-15"), "📅 <b>Bugun oylik toʻlov kuni</b>")
	mustContain(t, plan(notify.StageBefore, ledger.DebtLent, "2026-11-16"), "<b>Kapitalbank</b> bizga qarzdor.", "Toʻlov kelganda ilovada yozib qoʻying.")
	mustContain(t, plan(notify.StageDay, ledger.DebtLent, "2026-11-15"), "<b>Kapitalbank</b> bizga qarzdor.")

	for name, n := range map[string]notify.Notification{
		"bad due stage":  {Kind: notify.KindDebtDue, Payload: payload(t, notify.DebtDuePayload{Stage: "x", DueOn: "2026-11-15"})},
		"bad due date":   {Kind: notify.KindDebtDue, Payload: payload(t, notify.DebtDuePayload{Stage: notify.StageDue, DueOn: "15.11"})},
		"bad plan stage": {Kind: notify.KindDebtPlan, Payload: payload(t, notify.DebtPlanPayload{Stage: "due", PaymentOn: "2026-11-15"})},
	} {
		n.HouseholdID, n.UserID = f.hh, f.user
		if _, err := f.m.Notice(context.Background(), n); !errors.Is(err, notify.ErrPermanent) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestConfirmButtons(t *testing.T) {
	f := newFamily(t)
	tx := f.transferToWife("")

	// Someone else in the household (the owner) presses the wife's button.
	if res := f.pressAs(f.tg, confirmData(cbAccept, f.hh, tx)); res.Toast != T("uz", msgConfirmNotYours) || res.Edit != nil || f.w.confirms != 0 {
		t.Fatalf("someone else: %+v", res)
	}
	// Accept.
	res := f.pressAs(f.wifeTg, confirmData(cbAccept, f.hh, tx))
	if res.Toast != T("uz", msgAcceptedToast) || res.Edit == nil || res.Edit.Markup != nil || tx.ConfirmStatus != ledger.ConfirmConfirmed {
		t.Fatalf("accept: %+v", res)
	}
	t.Logf("accepted:\n%s", res.Edit.Text)
	mustContain(t, res.Edit.Text, "<b>Ali</b> yozgan amal · «Bizning uy»\n\n💸 Oʻtkazma: <b>500 000 soʻm</b>", "\n\n✅ Siz tasdiqladingiz. Rahmat!")
	// Twice (an old button, or the same one again).
	res = f.pressAs(f.wifeTg, "cr:"+ref(f.hh, tx.ID)+":"+strconv.FormatInt(tx.Version()-1_000_000, 10))
	if res.Toast != T("uz", msgAlreadyConfirmed) || res.Edit == nil || res.Edit.Markup != nil || tx.ConfirmStatus != ledger.ConfirmConfirmed {
		t.Fatalf("twice: %+v", res)
	}
	mustContain(t, res.Edit.Text, T("uz", msgAlreadyConfirmed))

	// Reject.
	tx2 := f.transferToWife("ikkinchi")
	res = f.pressAs(f.wifeTg, confirmData(cbReject, f.hh, tx2))
	if res.Toast != T("uz", msgRejectedToast) || tx2.ConfirmStatus != ledger.ConfirmRejected {
		t.Fatalf("reject: %+v", res)
	}
	t.Logf("rejected:\n%s", res.Edit.Text)
	mustContain(t, res.Edit.Text, "❌ Siz rad etdingiz. Ali xabar oladi va amalni tuzatadi yoki oʻchiradi.")
	res = f.pressAs(f.wifeTg, confirmData(cbAccept, f.hh, tx2))
	if res.Toast != T("uz", msgAlreadyRejected) || tx2.ConfirmStatus != ledger.ConfirmRejected {
		t.Fatalf("accept after reject: %+v", res)
	}

	// Changed after the message was drawn: shown again with fresh buttons.
	tx3 := f.transferToWife("")
	old := confirmData(cbAccept, f.hh, tx3)
	tx3.AmountMinor, tx3.UpdatedAt = 60_000_000, tx3.UpdatedAt.Add(time.Minute)
	res = f.pressAs(f.wifeTg, old)
	if res.Toast != T("uz", msgConfirmChangedTst) || res.Edit == nil || !hasButton(*res.Edit, confirmData(cbAccept, f.hh, tx3)) || tx3.ConfirmStatus != ledger.ConfirmPending {
		t.Fatalf("changed: %+v", res)
	}
	t.Logf("changed:\n%s", res.Edit.Text)
	mustContain(t, res.Edit.Text, T("uz", msgConfirmChanged)+"\n\n<b>Ali</b> yozgan amal", "<b>600 000 soʻm</b>")
	if res = f.pressAs(f.wifeTg, confirmData(cbAccept, f.hh, tx3)); tx3.ConfirmStatus != ledger.ConfirmConfirmed {
		t.Fatalf("fresh button: %+v", res)
	}
	// Changed so that nobody needs to confirm.
	tx4 := f.transferToWife("")
	data := confirmData(cbAccept, f.hh, tx4)
	tx4.ConfirmStatus, tx4.ConfirmMemberID = ledger.ConfirmNone, nil
	if res = f.pressAs(f.wifeTg, data); res.Toast != T("uz", msgConfirmNotNeeded) || res.Edit == nil || res.Edit.Markup != nil {
		t.Fatalf("not needed: %+v", res)
	}
	// Deleted.
	tx5 := f.transferToWife("")
	data = confirmData(cbAccept, f.hh, tx5)
	delete(f.w.txs[f.hh], tx5.ID)
	if res = f.pressAs(f.wifeTg, data); res.Toast != T("uz", msgConfirmDeleted) || res.Edit == nil || res.Edit.Text != T("uz", msgConfirmDeleted) {
		t.Fatalf("deleted: %+v", res)
	}

	// Another household's user, and crafted ids.
	stranger := f.w.user(700)
	sh := f.w.household("Begona")
	f.w.join(stranger, sh, "Begona", "owner")
	tx6 := f.transferToWife("")
	for d, want := range map[string]string{
		confirmData(cbAccept, f.hh, tx6):                                     T("uz", msgTxNotFound),     // not a member there
		"ca:" + ref(sh, tx6.ID) + ":" + strconv.FormatInt(tx6.Version(), 10): T("uz", msgConfirmDeleted), // not in their household
	} {
		res := f.pressAs(700, d)
		if res.Toast != want || tx6.ConfirmStatus != ledger.ConfirmPending {
			t.Fatalf("stranger %s: %+v", d, res)
		}
	}
	// Malformed data: calm, nothing decided.
	before := f.w.confirms
	for _, d := range []string{
		"ca:" + ref(f.hh, tx6.ID), // no version
		"ca:" + ref(f.hh, tx6.ID) + ":0",
		"ca:" + ref(f.hh, tx6.ID) + ":-5",
		"ca:" + ref(f.hh, tx6.ID) + ":1x",
		"ca:" + ref(f.hh, tx6.ID) + ":1:2",
		"ca:0:" + strconv.FormatInt(tx6.ID, 10) + ":1",
		"cr::1:1",
		"ca:" + ref(f.hh, tx6.ID) + ":" + strings.Repeat("9", 40),
	} {
		if res := f.pressAs(f.wifeTg, d); res.Toast != T("uz", msgStaleButton) || res.Edit != nil {
			t.Errorf("%q: %+v", d, res)
		}
	}
	// Well-formed but unknown ids are simply not found.
	if res := f.pressAs(f.wifeTg, "ca:9223372036854775807:9223372036854775807:99999999999999999"); res.Toast != T("uz", msgTxNotFound) {
		t.Errorf("huge ids: %+v", res)
	}
	if f.w.confirms != before || tx6.ConfirmStatus != ledger.ConfirmPending {
		t.Fatal("malformed data decided something")
	}
	// The biggest real ids still fit Telegram's 64 bytes.
	if d := cbData(cbReject, 1<<63-1, 1<<63-1, time.Date(2286, 1, 1, 0, 0, 0, 0, time.UTC).UnixMicro()-1); len(d) > maxCallbackData {
		t.Fatalf("%q is %d bytes", d, len(d))
	}
}

func TestDebtsCommand(t *testing.T) {
	f := newFamily(t) // today: 15 November 2026
	r := f.send("/qarz")
	mustContain(t, r.Text, "🤝 <b>Qarzlar</b> · «Bizning uy»\n\n"+T("uz", msgDebtsEmpty))
	if r.Markup == nil {
		t.Fatal("empty /qarz without the app button")
	}
	t.Logf("/qarz empty:\n%s", r.Text)

	akmal := f.w.counterparty(f.hh, "Akmal")
	shop := f.w.counterparty(f.hh, "Doʻkon <1>")
	bank := f.w.counterparty(f.hh, "Kapitalbank")
	lent, borrowed := ledger.DebtLent, ledger.DebtBorrowed
	f.w.debt(f.hh, ledger.Debt{Kind: ledger.DebtExternal, Direction: &lent, CounterpartyID: &akmal, Currency: "UZS", Title: "Telefon", BalanceMinor: 30_000_000, DueOn: ptr("2026-11-20")})
	f.w.debt(f.hh, ledger.Debt{Kind: ledger.DebtExternal, Direction: &lent, CounterpartyID: &akmal, Currency: "USD", BalanceMinor: 20_000, DueOn: ptr("2026-11-10")})
	f.w.debt(f.hh, ledger.Debt{Kind: ledger.DebtExternal, Direction: &lent, CounterpartyID: &bank, Currency: "UZS", BalanceMinor: 0}) // settled: hidden
	f.w.debt(f.hh, ledger.Debt{Kind: ledger.DebtExternal, Direction: &lent, CounterpartyID: &shop, Currency: "UZS", BalanceMinor: 5_000_000, DueOn: ptr("2026-11-15")})
	f.w.debt(f.hh, ledger.Debt{Kind: ledger.DebtExternal, Direction: &borrowed, CounterpartyID: &shop, Currency: "UZS", BalanceMinor: 25_000_000})
	f.w.debt(f.hh, ledger.Debt{Kind: ledger.DebtExternal, Direction: &borrowed, CounterpartyID: &bank, Currency: "UZS", BalanceMinor: 900_000_000,
		PlanAmountMinor: ptr(int64(120_000_000)), PlanDay: ptr(int32(5))})
	f.w.debt(f.hh, ledger.Debt{Kind: ledger.DebtExternal, Direction: &borrowed, CounterpartyID: &bank, Currency: "UZS", BalanceMinor: 1, Closed: true}) // closed: hidden
	son := f.w.join(f.w.user(800), f.hh, "Bizning uy", "adult")
	f.w.name(f.hh, son, "Sardor")
	f.w.debt(f.hh, ledger.Debt{Kind: ledger.DebtInternal, MemberAID: &f.member, MemberBID: &f.wife, Currency: "UZS", BalanceMinor: 7_000_000}) // wife owes me
	f.w.debt(f.hh, ledger.Debt{Kind: ledger.DebtInternal, MemberAID: &f.member, MemberBID: &son, Currency: "USD", BalanceMinor: -2_000})       // I owe son
	f.w.debt(f.hh, ledger.Debt{Kind: ledger.DebtInternal, MemberAID: &f.wife, MemberBID: &son, Currency: "UZS", BalanceMinor: 500_000})        // son owes wife
	f.w.debt(f.hh, ledger.Debt{Kind: ledger.DebtInternal, MemberAID: &f.wife, MemberBID: &son, Currency: "USD", BalanceMinor: 0})              // settled: hidden

	r = f.send("/qarz")
	t.Logf("/qarz (owner):\n%s", r.Text)
	want := "🤝 <b>Qarzlar</b> · «Bizning uy»\n\n" +
		"<b>Bizga qarzdor</b>\n" +
		"• Akmal: <b>200 USD</b> · ⚠️ muddati oʻtgan (10-noyabr)\n" +
		"• Doʻkon &lt;1&gt;: <b>50 000 soʻm</b> · ⏰ muddat bugun\n" +
		"• Akmal (Telefon): <b>300 000 soʻm</b> · muddat 20-noyabr\n" +
		"Jami: <b>350 000 soʻm · 200 USD</b>\n\n" +
		"<b>Biz qarzdormiz</b>\n" +
		"• Doʻkon &lt;1&gt;: <b>250 000 soʻm</b>\n" +
		"• Kapitalbank: <b>9 000 000 soʻm</b> · oyiga 1 200 000 soʻm, har oyning 5-kuni\n" +
		"Jami: <b>9 250 000 soʻm</b>\n\n" +
		"<b>Oila ichida</b>\n" +
		"• Zuhra sizga qarzdor: <b>70 000 soʻm</b>\n" +
		"• Siz Sardor oldida qarzdorsiz: <b>20 USD</b>\n" +
		"• Sardor Zuhra oldida qarzdor: <b>5 000 soʻm</b>"
	if r.Text != want || !r.HTML {
		t.Fatalf("/qarz:\n%s\nwant:\n%s", r.Text, want)
	}
	// The wife sees the same pairs from her side.
	f.w.users[f.wifeTg].DefaultHouseholdID = &f.hh
	rr, _, err := f.m.Message(context.Background(), Incoming{ChatID: f.wifeTg, ChatType: "private", MessageID: 1, From: auth.TelegramUser{ID: f.wifeTg}, Text: "/qarz"})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("/qarz (wife):\n%s", rr.Text)
	mustContain(t, rr.Text, "• Siz Ali oldida qarzdorsiz: <b>70 000 soʻm</b>", "• Sardor sizga qarzdor: <b>5 000 soʻm</b>", "• Ali Sardor oldida qarzdor: <b>20 USD</b>")
	if strings.Index(rr.Text, "Ali Sardor") < strings.Index(rr.Text, "Sardor sizga") {
		t.Error("the reader's own pairs come first")
	}
	// Only external debts in one currency: one total, no family group.
	g := newFamily(t)
	cp := g.w.counterparty(g.hh, "Ota")
	g.w.debt(g.hh, ledger.Debt{Kind: ledger.DebtExternal, Direction: &borrowed, CounterpartyID: &cp, Currency: "EUR", BalanceMinor: 1_050})
	r = g.send("/qarz")
	if r.Text != "🤝 <b>Qarzlar</b> · «Bizning uy»\n\n<b>Biz qarzdormiz</b>\n• Ota: <b>10,50 EUR</b>\nJami: <b>10,50 EUR</b>" {
		t.Fatalf("one group:\n%s", r.Text)
	}
	// A child cannot see debts.
	kid := g.w.user(900)
	g.w.join(kid, g.hh, "Bizning uy", "child")
	rr, _, _ = g.m.Message(context.Background(), Incoming{ChatID: 900, ChatType: "private", MessageID: 1, From: auth.TelegramUser{ID: 900}, Text: "/qarz"})
	if rr.Text != T("uz", msgChildNotForYou) {
		t.Fatalf("child /qarz: %q", rr.Text)
	}
}

func TestTodayWithDebtMovements(t *testing.T) {
	f := newFamily(t)
	at := func(h int) time.Time { return time.Date(2026, 11, 15, h, 0, 0, 0, time.UTC) } // +5 in Tashkent
	akmal := f.w.counterparty(f.hh, "Akmal")
	shop := f.w.counterparty(f.hh, "Doʻkon")
	lent, borrowed := ledger.DebtLent, ledger.DebtBorrowed
	dl := f.w.debt(f.hh, ledger.Debt{Kind: ledger.DebtExternal, Direction: &lent, CounterpartyID: &akmal, Currency: "UZS"})
	db := f.w.debt(f.hh, ledger.Debt{Kind: ledger.DebtExternal, Direction: &borrowed, CounterpartyID: &shop, Currency: "UZS", Title: "nasiya"})
	pair := f.w.debt(f.hh, ledger.Debt{Kind: ledger.DebtInternal, MemberAID: &f.member, MemberBID: &f.wife, Currency: "UZS"})
	food := f.w.cat(f.hh, "food")
	add := func(t ledger.Transaction) { f.w.tx(f.hh, t) }
	add(ledger.Transaction{Type: ledger.TypeExpense, AmountMinor: 5_000_000, Currency: "UZS", AccountID: &f.cash, CategoryID: &food, OccurredAt: at(1)})
	add(ledger.Transaction{Type: ledger.TypeDebtCharge, AmountMinor: 12_000_000, Currency: "UZS", CategoryID: &food, DebtID: &db, OccurredAt: at(2), Note: "un"})
	add(ledger.Transaction{Type: ledger.TypeDebtOut, AmountMinor: 30_000_000, Currency: "UZS", AccountID: &f.cash, DebtID: &dl, OccurredAt: at(3)})
	add(ledger.Transaction{Type: ledger.TypeDebtIn, AmountMinor: 10_000_000, Currency: "UZS", AccountID: &f.cash, DebtID: &dl, OccurredAt: at(4)})
	add(ledger.Transaction{Type: ledger.TypeDebtOut, AmountMinor: 2_000_000, Currency: "UZS", AccountID: &f.cash, DebtID: &db, OccurredAt: at(5)})
	add(ledger.Transaction{Type: ledger.TypeDebtIn, AmountMinor: 1_000_000, Currency: "UZS", AccountID: &f.cash, DebtID: &db, OccurredAt: at(6)})
	add(ledger.Transaction{Type: ledger.TypeDebtOpening, AmountMinor: 7_000_000, Currency: "UZS", DebtID: &dl, OccurredAt: at(6).Add(time.Minute), Note: "eski"})
	add(ledger.Transaction{Type: ledger.TypeTransfer, AmountMinor: 3_000_000, Currency: "UZS", AccountID: &f.cash, ToAccountID: &f.wifeCard, DebtID: &pair, OccurredAt: at(6).Add(2 * time.Minute)})
	r := f.send("/bugun")
	t.Logf("/bugun:\n%s", r.Text)
	mustContain(t, r.Text,
		"➖ 50 000 soʻm · Oziq-ovqat\n➖ 120 000 soʻm · Oziq-ovqat · 🤝 Doʻkon (nasiya) · un\n\nXarajat: <b>170 000 soʻm</b>\n\n"+
			"<b>Qarz harakatlari</b> (xarajat ham, daromad ham emas)\n"+
			"🤝 300 000 soʻm · qarz berildi · Akmal\n"+
			"🤝 100 000 soʻm · qarz qaytarib olindi · Akmal\n"+
			"🤝 20 000 soʻm · qarz qaytarildi · Doʻkon (nasiya)\n"+
			"🤝 10 000 soʻm · qarz olindi · Doʻkon (nasiya)\n"+
			"🤝 70 000 soʻm · eski qarz yozildi · Akmal · eski")
	if strings.Contains(r.Text, "30 000 soʻm") || strings.Contains(r.Text, "Daromad") {
		t.Fatalf("a transfer or a debt movement counted:\n%s", r.Text)
	}
	// Only debt movements: no expense totals at all.
	g := newFamily(t)
	gc := g.w.counterparty(g.hh, "Akmal")
	gd := g.w.debt(g.hh, ledger.Debt{Kind: ledger.DebtExternal, Direction: &lent, CounterpartyID: &gc, Currency: "UZS"})
	g.w.tx(g.hh, ledger.Transaction{Type: ledger.TypeDebtOut, AmountMinor: 100, Currency: "UZS", AccountID: &g.cash, DebtID: &gd, OccurredAt: at(1)})
	r = g.send("/bugun")
	if strings.Contains(r.Text, "Xarajat") || !strings.Contains(r.Text, "🤝 1 soʻm · qarz berildi · Akmal") {
		t.Fatalf("only movements:\n%s", r.Text)
	}
}

func TestHelpAndStartMentionDebts(t *testing.T) {
	e := newEnv(t)
	mustContain(t, e.send("/yordam").Text, "/qarz — ochiq qarzlar")
	mustContain(t, startReply("uz", "A", "http://x").Text, "/qarz — ochiq qarzlar")
}
