package bot

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// movesFx is newSmartFx with a second shared card, ending 5678.
func movesFx(t *testing.T) (*smartFx, int64) {
	t.Helper()
	s := newSmartFx(t)
	uzc, err := s.svc.CreateAccount(context.Background(), s.user, s.hh, ledger.AccountCreate{Name: "Uzcard", Type: "card", CardLast4: ptr("5678")})
	if err != nil {
		t.Fatal(err)
	}
	return s, uzc.ID
}

// bankMsg is an INVENTED bank message: sign ➖ or ➕, the card's last four,
// the time and, when it is not "", the balance after it.
func bankMsg(sign, sum, card, clock, balance string) string {
	text := "💸 Amaliyot\n" + sign + " " + sum + ",00 UZS\n📍 BRB P2P\n💳 HUMOCARD *" + card + "\n🕓 " + clock + " 15.11.2026"
	if balance != "" {
		text += "\n💰 " + balance + ",00 UZS"
	}
	return text
}

func (s *smartFx) token(m sentMsg) string {
	s.t.Helper()
	for _, op := range []string{"ss:", "sm:", "sd:"} {
		if d := m.data(op); len(d) == 1 {
			return strings.Split(d[0], ":")[2]
		}
	}
	s.t.Fatalf("no save button: %+v", m)
	return ""
}

// A bank message is made a transfer by hand: its account and the chosen one,
// in the direction the message says, once, with the bank's balance on the
// account it speaks of; then it is shown and deleted in the bot.
func TestBotDraftAsMove(t *testing.T) {
	s, uzc := movesFx(t)
	d := s.say(s.tg, bankMsg("➖", "250.000", "1234", "14:32", "800.000"), true)
	tok := s.token(d)
	mustContain(t, d.text, "➖ Chiqim: <b>250 000 soʻm</b>", T("uz", msgDraftP2PHint))
	r := s.press(s.tg, d.data("sp:")[0])
	mustContain(t, r.text, "↔️ 250 000 soʻm qaysi hisobga oʻtdi?")
	if got := len(r.data("st:")); got != 2 { // the cash account and the other card, not its own
		t.Fatalf("offered: %v", r.buttons)
	}
	checkCallbackLengths(t, r)
	set := "st:" + id64(s.hh) + ":" + tok + ":"
	r = s.press(s.tg, set+id64(uzc))
	mustContain(t, r.text, "↔️ Oʻtkazma: <b>250 000 soʻm</b>", "👛 Humo ·1234 → Uzcard ·5678")
	if r.toast != "Oʻtkazma: Humo ·1234 → Uzcard ·5678" || strings.Contains(r.text, "🏷") || strings.Contains(r.text, "Tasdiqlashi") {
		t.Fatalf("as a transfer: %+v", r)
	}
	// Its own account, one of nobody's and an old button do nothing.
	for _, bad := range []int64{s.humo, 1 << 40} {
		if b := s.press(s.tg, set+id64(bad)); b.edited || b.toast != T("uz", msgStaleButton) {
			t.Fatalf("account %d: %+v", bad, b)
		}
	}
	if b := s.press(s.tg, "ss:"+id64(s.hh)+":"+tok); b.toast != T("uz", msgDraftChanged) || s.count("") != 0 {
		t.Fatalf("the expense's button: %+v", b)
	}
	if b := s.press(s.tg, "sm:"+id64(s.hh)+":"+tok+":"+id64(s.cash)); b.toast != T("uz", msgDraftChanged) || s.count("") != 0 {
		t.Fatalf("another transfer's button: %+v", b)
	}
	save := r.data("sm:")[0]
	for range 2 {
		r = s.press(s.tg, save)
		if s.count("") != 1 {
			t.Fatalf("%d written", s.count(""))
		}
	}
	id := dbScalar(t, s.st, `SELECT t.id FROM transactions t JOIN transaction_balances b ON b.transaction_id = t.id
		WHERE t.household_id = $1 AND t.type = 'transfer' AND t.account_id = $2 AND t.to_account_id = $3 AND t.amount_minor = 25000000 AND t.source = 'bot'
		  AND b.account_id = $2 AND b.stated_balance_minor = 80000000 AND b.stated_source = 'bank'`, s.hh, s.humo, uzc)
	r = s.press(s.tg, "tv:"+id64(s.hh)+":"+id64(id))
	mustContain(t, r.text, "✅ Oʻtkazma yozildi", "👛 Humo ·1234 → Uzcard ·5678", "💳 Humo ·1234: <b>-250 000 soʻm</b> · ⚠️ farq bor", "💳 Uzcard ·5678: <b>250 000 soʻm</b>")
	r = s.press(s.tg, r.data("td:")[0])
	mustContain(t, r.text, "🗑 Shu oʻtkazma oʻchirilsinmi?", "Humo ·1234 → Uzcard ·5678")
	r = s.press(s.tg, r.data("ty:")[0])
	mustContain(t, r.text, "🗑 Oʻtkazma oʻchirildi: 250 000 soʻm")
	if s.count("") != 0 {
		t.Fatal("not deleted")
	}

	// An income: from the chosen account to the message's.
	d = s.say(s.tg, bankMsg("➕", "90.000", "5678", "14:40", "90.000"), true)
	r = s.press(s.tg, d.data("sp:")[0])
	mustContain(t, r.text, "↔️ 90 000 soʻm qaysi hisobdan keldi?")
	r = s.press(s.tg, "st:"+id64(s.hh)+":"+s.token(d)+":"+id64(s.humo))
	mustContain(t, r.text, "👛 Humo ·1234 → Uzcard ·5678")
	r = s.press(s.tg, r.data("sm:")[0])
	mustContain(t, r.text, "✅ Oʻtkazma yozildi")
	if n := dbScalar(t, s.st, `SELECT count(*) FROM transactions t JOIN transaction_balances b ON b.transaction_id = t.id
		WHERE t.household_id = $1 AND t.type = 'transfer' AND t.account_id = $2 AND t.to_account_id = $3
		  AND b.account_id = $3 AND b.stated_balance_minor = 9000000`, s.hh, s.humo, uzc); n != 1 {
		t.Fatal("the income's transfer or its balance is wrong")
	}

	// The transfer chosen, then its own account changed to the other one:
	// an ordinary entry again.
	d = s.say(s.tg, bankMsg("➖", "11.000", "1234", "14:45", ""), true)
	tok = s.token(d)
	s.press(s.tg, "st:"+id64(s.hh)+":"+tok+":"+id64(uzc))
	r = s.press(s.tg, "sb:"+id64(s.hh)+":"+tok+":"+id64(uzc))
	mustContain(t, r.text, "➖ Chiqim: <b>11 000 soʻm</b>", "Uzcard ·5678")
}

// The other half's message finds the recorded transfer: it is not written as
// an income on top of it without a warning, and the transfer is shown.
func TestBotMoveOtherHalfAfter(t *testing.T) {
	s, uzc := movesFx(t)
	d := s.say(s.tg, bankMsg("➖", "250.000", "1234", "14:32", ""), true)
	r := s.press(s.tg, "st:"+id64(s.hh)+":"+s.token(d)+":"+id64(uzc))
	s.press(s.tg, r.data("sm:")[0])

	d = s.say(s.tg, bankMsg("➕", "250.000", "5678", "14:33", "250.000"), true)
	mustContain(t, d.text, "➕ Kirim: <b>250 000 soʻm</b>", T("uz", msgDraftPossibleDup))
	if len(d.data("ss:"))+len(d.data("sm:")) != 0 {
		t.Fatalf("a plain save button: %v", d.buttons)
	}
	_, sent := s.pressSend(s.tg, d.data("sw:")[0])
	if len(sent) != 1 {
		t.Fatalf("shown: %+v", sent)
	}
	mustContain(t, sent[0].text, "✅ Oʻtkazma yozildi", "Humo ·1234 → Uzcard ·5678")
	if s.count("") != 1 {
		t.Fatalf("%d written", s.count(""))
	}
}

// The transfer's save button names an account, «Baribir saqlash» an entry: the
// same number does not make the one answer the warning of the other.
func TestBotMoveButtonIsNoAnswerToWarning(t *testing.T) {
	s, uzc := movesFx(t)
	d := s.say(s.tg, bankMsg("➖", "250.000", "1234", "14:32", ""), true)
	r := s.press(s.tg, "st:"+id64(s.hh)+":"+s.token(d)+":"+id64(uzc))
	if _, err := s.st.Pool.Exec(context.Background(), `UPDATE bot_drafts SET body = body || jsonb_build_object('possibleDupId', $2::bigint) WHERE user_id = $1`, s.user, uzc); err != nil {
		t.Fatal(err)
	}
	if r = s.press(s.tg, r.data("sm:")[0]); r.toast != T("uz", msgDraftSimilarToast) || s.count("") != 0 {
		t.Fatalf("saved past the warning: %+v", r)
	}
	if s.press(s.tg, r.data("sd:")[0]); s.count(" AND type = 'transfer'") != 1 {
		t.Fatal("«Baribir saqlash» did not save")
	}
}

// Both messages wait as drafts (sent one by one, or by the phone): the second
// comes as the transfer, and the first says so before it is written.
func TestBotMoveHalvesAsDrafts(t *testing.T) {
	s, uzc := movesFx(t)
	first := s.say(s.tg, bankMsg("➖", "250.000", "1234", "14:32", "800.000"), true)
	mustContain(t, first.text, "➖ Chiqim")
	second := s.say(s.tg, bankMsg("➕", "250.000", "5678", "14:33", "250.000"), true)
	mustContain(t, second.text, "↔️ Oʻtkazma: <b>250 000 soʻm</b>", "👛 Humo ·1234 → Uzcard ·5678", "«Humo ·1234» hisobidan ham shu paytda shu summa haqida xabar keldi")

	// The first one's button: said once, nothing written.
	r := s.press(s.tg, first.data("ss:")[0])
	mustContain(t, r.text, "↔️ Oʻtkazma: <b>250 000 soʻm</b>", "«Uzcard ·5678» hisobidan ham")
	if r.toast != T("uz", msgMoveFoundToast) || s.count("") != 0 {
		t.Fatalf("the first half: %+v", r)
	}
	r = s.press(s.tg, r.data("sm:")[0])
	mustContain(t, r.text, "✅ Oʻtkazma yozildi")
	if n := dbScalar(t, s.st, `SELECT count(*) FROM transaction_balances b JOIN transactions t ON t.id = b.transaction_id
		WHERE t.household_id = $1 AND t.type = 'transfer' AND b.stated_source = 'bank'
		  AND (b.account_id, b.stated_balance_minor) IN (($2::bigint, 80000000), ($3::bigint, 25000000))`, s.hh, s.humo, uzc); n != 2 {
		t.Fatalf("%d of the two banks' balances", n)
	}
	// The second, still open, meets the recorded transfer.
	r = s.press(s.tg, second.data("sm:")[0])
	mustContain(t, r.text, T("uz", msgDraftPossibleDup))
	if r.toast != T("uz", msgDraftSimilarToast) || s.count("") != 1 {
		t.Fatalf("the second half: %+v, %d written", r, s.count(""))
	}

	// The user says it is not one: an expense, and it is not asked again.
	s.say(s.tg, bankMsg("➕", "70.000", "5678", "13:01", ""), true)
	d := s.say(s.tg, bankMsg("➖", "70.000", "1234", "13:01", ""), true)
	mustContain(t, d.text, "↔️ Oʻtkazma")
	r = s.press(s.tg, d.data("st:")[0])
	mustContain(t, r.text, "➖ Chiqim: <b>70 000 soʻm</b>")
	if r.toast != T("uz", msgPlainOutToast) {
		t.Fatalf("toast %q", r.toast)
	}
	s.press(s.tg, r.data("ss:")[0])
	if n := s.count(" AND type = 'expense' AND amount_minor = 7000000"); n != 1 {
		t.Fatal("the expense was not written")
	}
}

// What is not the other half: too far apart, another sum, the same account,
// or two accounts that could both be.
func TestBotMoveNotHalves(t *testing.T) {
	s, _ := movesFx(t)
	if _, err := s.svc.CreateAccount(context.Background(), s.user, s.hh, ledger.AccountCreate{Name: "Visa", Type: "card", CardLast4: ptr("9999")}); err != nil {
		t.Fatal(err)
	}
	for i, c := range []struct {
		first []string // "sign sum card clock"
		want  bool
	}{
		{[]string{"➕ 10.000 5678 12:02"}, true},
		{[]string{"➕ 20.000 5678 12:03"}, false},
		{[]string{"➕ 30.001 5678 12:00"}, false},
		{[]string{"➖ 40.000 5678 12:00"}, false},
		{[]string{"➕ 50.000 1234 12:00"}, false},
		{[]string{"➕ 60.000 5678 12:00", "➕ 60.000 9999 12:01"}, false},
	} {
		for _, f := range c.first {
			p := strings.Fields(f)
			s.say(s.tg, bankMsg(p[0], p[1], p[2], p[3], ""), true)
		}
		d := s.say(s.tg, bankMsg("➖", fmt.Sprintf("%d0.000", i+1), "1234", "12:00", ""), true)
		if got := strings.Contains(d.text, "↔️ Oʻtkazma:"); got != c.want {
			t.Errorf("%v: transfer %v, want %v\n%s", c.first, got, c.want, d.text)
		}
	}
	// Another user's waiting message is not seen: the drafts are one's own.
	tg, _, _ := s.addMember("adult", "Dilnoza")
	s.say(tg, bankMsg("➕", "77.000", "5678", "12:00", ""), true)
	if d := s.say(s.tg, bankMsg("➖", "77.000", "1234", "12:00", ""), true); strings.Contains(d.text, "↔️ Oʻtkazma:") {
		t.Fatalf("another member's draft: %s", d.text)
	}
}

// A chat forwarded in one go: the two messages of a transfer are one line of
// the plan each and one transaction, and the chat sent again writes nothing.
func TestBotBurstWithMoves(t *testing.T) {
	s, uzc := movesFx(t)
	s.bot.money.Limit = nil
	s.collect()
	now := clockAt(smartNow)()
	send := func() sentMsg {
		t.Helper()
		s.forward(s.tg, bankMsg("➖", "250.000", "1234", "11:00", "800.000"), now)
		s.forward(s.tg, bankMsg("➕", "250.000", "5678", "11:01", "250.000"), now)
		s.forward(s.tg, bankMsg("➖", "18.000", "1234", "11:05", "782.000"), now)
		sent := s.flush()
		if len(sent) != 1 {
			t.Fatalf("answers: %d", len(sent))
		}
		return sent[0]
	}
	l := send()
	mustContain(t, l.text, "➖ 250 000 soʻm · BRB P2P — ↔️ oʻtkazma: Humo ·1234 → Uzcard ·5678", "➕ 250 000 soʻm · BRB P2P — ↔️ 1-xabar bilan bitta oʻtkazma",
		"«Hammasini yozish» 3 ta xabarni", T("uz", msgBatchHintPair))
	// Opened by its number the message is the transfer already.
	_, sent := s.pressSend(s.tg, l.data("bo:")[1])
	if len(sent) != 1 {
		t.Fatalf("opened: %+v", sent)
	}
	mustContain(t, sent[0].text, "👛 Humo ·1234 → Uzcard ·5678")

	for range 2 {
		r := s.press(s.tg, l.data("bw:")[0])
		mustContain(t, r.text, "✅ 1. ", "✅ 2. ", "✅ 3. ", T("uz", msgBatchDone, 3, 0))
		if s.count("") != 2 || s.count(" AND type = 'transfer' AND account_id = $2 AND to_account_id = $3", s.humo, uzc) != 1 {
			t.Fatalf("%d written", s.count(""))
		}
	}
	l = send()
	mustContain(t, l.text, T("uz", msgBatchDone, 0, 3))
	if len(l.data("bw:")) != 0 {
		t.Fatalf("sent again, still to be written: %+v", l)
	}
	// The opened one meets the transfer the list wrote.
	r := s.press(s.tg, sent[0].data("sm:")[0])
	if r.toast != T("uz", msgDraftSimilarToast) || s.count("") != 2 {
		t.Fatalf("the opened half: %+v", r)
	}
}

// One of a pair opened and saved by itself: the list then writes nothing more
// for either.
func TestBotBurstHalfSavedAlone(t *testing.T) {
	for _, half := range []int{0, 1} {
		s, _ := movesFx(t)
		s.bot.money.Limit = nil
		s.collect()
		now := clockAt(smartNow)()
		s.forward(s.tg, bankMsg("➖", "250.000", "1234", "11:00", ""), now)
		s.forward(s.tg, bankMsg("➕", "250.000", "5678", "11:01", ""), now)
		l := s.flush()[0]
		_, sent := s.pressSend(s.tg, l.data("bo:")[half])
		s.press(s.tg, sent[0].data("sm:")[0])
		for range 2 {
			s.press(s.tg, l.data("bw:")[0])
		}
		if s.count("") != 1 || s.count(" AND type = 'transfer'") != 1 {
			t.Fatalf("half %d: %d written", half+1, s.count(""))
		}
	}
}

// A member's own card moved to another member's: that member is asked, a
// virtual one is not. A child has no transfers; a proxy has.
func TestBotMoveRoles(t *testing.T) {
	s := newSmartFx(t)
	ctx := context.Background()
	wtg, _, wife := s.addMember("adult", "Dilnoza")
	granny := dbScalar(t, s.st, "INSERT INTO memberships (household_id, role, display_name) VALUES ($1, 'adult', 'Buvi') RETURNING id", s.hh)
	acc := map[int64]int64{}
	for _, m := range []int64{wife, granny} {
		a, err := s.svc.CreateAccount(ctx, s.user, s.hh, ledger.AccountCreate{Name: "Hamyon", Type: "cash", OwnerMemberID: &m})
		if err != nil {
			t.Fatal(err)
		}
		acc[m] = a.ID
	}
	d := s.say(s.tg, bankMsg("➖", "50.000", "1234", "14:10", ""), true)
	r := s.press(s.tg, d.data("sp:")[0])
	names := strings.Join(r.buttons, "\n")
	if !strings.Contains(names, "Dilnoza: Hamyon|") || !strings.Contains(names, "Buvi: Hamyon|") {
		t.Fatalf("owners: %s", names)
	}
	set := "st:" + id64(s.hh) + ":" + s.token(d) + ":"
	r = s.press(s.tg, set+id64(acc[granny]))
	if strings.Contains(r.text, "Tasdiqlashi") {
		t.Fatalf("a virtual member is asked: %s", r.text)
	}
	r = s.press(s.tg, set+id64(acc[wife]))
	mustContain(t, r.text, "🤝 Tasdiqlashi soʻraladi: Dilnoza")
	s.press(s.tg, r.data("sm:")[0])
	if n := s.count(" AND type = 'transfer' AND confirm_status = 'pending' AND confirm_member_id = $2", wife); n != 1 {
		t.Fatal("she is not asked")
	}
	// She sees and may delete it here as in the app.
	id := dbScalar(t, s.st, "SELECT id FROM transactions WHERE household_id = $1 AND type = 'transfer'", s.hh)
	mustContain(t, s.press(wtg, "tv:"+id64(s.hh)+":"+id64(id)).text, "✅ Oʻtkazma yozildi")

	ptg, _, _ := s.addMember("proxy", "Yordamchi")
	if d = s.say(ptg, bankMsg("➖", "51.000", "1234", "14:11", ""), true); len(d.data("sp:")) != 1 {
		t.Fatalf("a proxy: %v", d.buttons)
	}
	ctg, _, child := s.addMember("child", "Ali")
	for _, name := range []string{"Karta", "Kissa"} {
		if _, err := s.svc.CreateAccount(ctx, s.user, s.hh, ledger.AccountCreate{Name: name, Type: "card", OwnerMemberID: &child}); err != nil {
			t.Fatal(err)
		}
	}
	d = s.say(ctg, bankMsg("➖", "5.000", "4321", "14:12", ""), true)
	if len(d.data("sp:")) != 0 {
		t.Fatalf("a child is offered a transfer: %v", d.buttons)
	}
	if tok := strings.Split(d.data("sb:")[0], ":")[2]; true {
		own := strings.Split(d.data("sb:")[0], ":")[3]
		s.press(ctg, "sb:"+id64(s.hh)+":"+tok+":"+own)
		if r = s.press(ctg, "st:"+id64(s.hh)+":"+tok+":"+id64(s.cash)); r.edited || r.toast != T("uz", msgStaleButton) {
			t.Fatalf("a child's transfer: %+v", r)
		}
	}
}
