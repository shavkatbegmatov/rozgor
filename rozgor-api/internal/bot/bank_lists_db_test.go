package bot

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// forward posts a private text forwarded from a bank bot (sent there at at)
// and returns the messages the bot answered with at once.
func (s *smartFx) forward(tg int64, text string, at time.Time) []sentMsg {
	s.t.Helper()
	s.msg++
	m := map[string]any{
		"message_id": s.msg, "date": 1, "text": text,
		"chat":           map[string]any{"id": tg, "type": "private"},
		"from":           map[string]any{"id": tg, "is_bot": false, "first_name": "U"},
		"forward_origin": map[string]any{"type": "hidden_user", "date": at.Unix(), "sender_user_name": "HUMO"},
	}
	s.post(map[string]any{"message": m})
	return s.sent()
}

// sent takes the messages the bot sent since the last look.
func (s *smartFx) sent() []sentMsg {
	s.t.Helper()
	var out []sentMsg
	for _, c := range s.api.take("sendMessage") {
		out = append(out, decodeSent(s.t, c))
	}
	return out
}

// collect turns the burst collector on; only flush answers its bursts.
func (s *smartFx) collect() {
	s.bot.money.Collect = &Collector{Window: time.Hour, MaxWait: time.Hour, Run: s.bot.run, Answer: s.bot.answerBurst}
	s.t.Cleanup(s.bot.money.Collect.FlushAll) // no timer outlives the test
}

// flush answers every waiting burst and returns what the bot sent.
func (s *smartFx) flush() []sentMsg {
	s.t.Helper()
	s.bot.money.Collect.FlushAll()
	return s.sent()
}

// pressSend is press for a button that sends a new message: the toast, the
// edit (if any) and the messages sent.
func (s *smartFx) pressSend(tg int64, data string) (sentMsg, []sentMsg) {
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
	var sent []sentMsg
	for _, c := range calls {
		switch c.method {
		case "answerCallbackQuery":
			out.toast = c.fields["text"]
		case "editMessageText":
			e := decodeSent(s.t, c)
			e.toast, e.edited = out.toast, true
			out = e
		case "sendMessage":
			sent = append(sent, decodeSent(s.t, c))
		}
	}
	return out, sent
}

func checkCallbackLengths(t *testing.T, m sentMsg) {
	t.Helper()
	for _, b := range m.buttons {
		if parts := strings.Split(b, "|"); len(parts[1]) > maxCallbackData {
			t.Fatalf("callback data too long: %q", parts[1])
		}
	}
}

// A bank's balance list is compared with the accounts of its cards; an owner
// sets a different one to the bank's figure only while the list is fresh and
// the balance is still the one shown. Nothing is written by itself.
func TestBotBalanceList(t *testing.T) {
	s := newSmartFx(t)
	ctx := context.Background()
	now := clockAt(smartNow)()
	uzc, err := s.svc.CreateAccount(ctx, s.user, s.hh, ledger.AccountCreate{
		Name: "Uzcard", Type: "card", CardLast4: ptr("5678"), OpeningBalanceMinor: 20_000_000})
	if err != nil {
		t.Fatal(err)
	}
	list := "🔷 HUMOCARD BANK *1234\n💵 1'050'000.00 UZS\n\n🔷 UZCARD BANK *5678\n💵 210'000.00 UZS\n\n" +
		"🔷 HUMOCARD BANK *9999\n💵 5'000.00 UZS"
	got := s.forward(s.tg, list, now.Add(-2*time.Minute))
	if len(got) != 1 {
		t.Fatalf("answers: %d", len(got))
	}
	r := got[0]
	mustContain(t, r.text, "🏦 <b>Bank balansi</b> · «Uy»", "🕓 Bank yuborgan vaqt: bugun, 14:58",
		"✅ Humo ·1234: <b>1 050 000 soʻm</b> — mos",
		"⚠️ Uzcard ·5678: bankda <b>210 000 soʻm</b>, Roʻzgʻorda 200 000 soʻm (farq +10 000 soʻm)",
		"❔ Karta ••9999: 5 000 soʻm — bu karta hech bir hisobga bogʻlanmagan",
		T("uz", msgBalancesDiffHint), T("uz", msgBalancesFixHint), T("uz", msgBalancesLinkHint))
	checkCallbackLengths(t, r)
	fix, view := r.data("bj:"), r.data("bv:")
	if len(fix) != 1 || !strings.HasSuffix(fix[0], ":"+id64(uzc.ID)) || len(view) != 1 {
		t.Fatalf("buttons: %v", r.buttons)
	}
	if n := s.count(""); n != 0 {
		t.Fatalf("a balance list wrote %d transactions", n)
	}

	// An expense recorded in between: the shown balance is stale, nothing is
	// set, the list is shown anew.
	if _, _, err := s.svc.CreateTransaction(ctx, s.user, s.hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 500_000, AccountID: uzc.ID, CategoryID: s.cats["food"]}); err != nil {
		t.Fatal(err)
	}
	e := s.press(s.tg, fix[0])
	if e.toast != T("uz", msgBalanceChanged) || s.count(" AND type = 'adjustment'") != 0 {
		t.Fatalf("stale balance: %+v", e)
	}
	mustContain(t, e.text, "Roʻzgʻorda 195 000 soʻm (farq +15 000 soʻm)")
	// Now as shown: one adjustment from the bot, the account equals the bank.
	e = s.press(s.tg, e.data("bj:")[0])
	if e.toast != T("uz", msgBalanceFixed) {
		t.Fatalf("fix: %+v", e)
	}
	mustContain(t, e.text, "✅ Uzcard ·5678: <b>210 000 soʻm</b> — mos")
	if len(e.data("bj:")) != 0 || len(e.data("bv:")) != 0 {
		t.Fatalf("buttons after the fix: %v", e.buttons)
	}
	if n := s.count(" AND type = 'adjustment' AND source = 'bot' AND account_id = $2 AND amount_minor = 1500000 AND note = $3",
		uzc.ID, T("uz", msgBalanceFixNote)); n != 1 {
		t.Fatal("adjustment differs")
	}
	s.expect("fixed", map[int64]int64{uzc.ID: 21_000_000, s.humo: 105_000_000})
	// Another account than the list's, or the same press again: nothing.
	// The account is the last field; the household and the list token before it
	// may start with the same digits, so it is replaced by position.
	parts := strings.Split(fix[0], ":")
	parts[len(parts)-1] = id64(s.cash)
	if e = s.press(s.tg, strings.Join(parts, ":")); e.toast != T("uz", msgStaleButton) {
		t.Fatalf("foreign account: %+v", e)
	}
	if n := s.count(" AND type = 'adjustment'"); n != 1 {
		t.Fatalf("adjustments: %d", n)
	}

	// An old list (or a pasted one: its time is unknown) is only compared.
	one := "🔷 UZCARD BANK *5678\n💵 1'000.00 UZS"
	r = s.forward(s.tg, one, now.Add(-time.Hour))[0]
	mustContain(t, r.text, "Roʻzgʻorda 210 000 soʻm", T("uz", msgBalancesFixStale, 15))
	if len(r.data("bj:")) != 0 || len(r.data("bv:")) != 1 {
		t.Fatalf("old list buttons: %v", r.buttons)
	}
	tok := strings.Split(r.data("bv:")[0], ":")[2]
	if e = s.press(s.tg, "bj:"+id64(s.hh)+":"+tok+":"+id64(uzc.ID)); e.toast != T("uz", msgBalancesStaleToast) {
		t.Fatalf("forged fix of an old list: %+v", e)
	}
	r = s.say(s.tg, one, false)
	if strings.Contains(r.text, "Bank yuborgan vaqt") || len(r.data("bj:")) != 0 {
		t.Fatalf("pasted list: %+v", r)
	}

	// A proxy sees the comparison, without setting anything.
	ptg, _, _ := s.addMember("proxy", "Yordamchi")
	r = s.forward(ptg, one, now)[0]
	mustContain(t, r.text, "⚠️ Uzcard ·5678")
	if len(r.data("bj:")) != 0 || strings.Contains(r.text, T("uz", msgBalancesFixHint)) {
		t.Fatalf("proxy: %+v", r)
	}
	tok = strings.Split(r.data("bv:")[0], ":")[2]
	if e = s.press(ptg, "bj:"+id64(s.hh)+":"+tok+":"+id64(uzc.ID)); e.toast != T("uz", msgForbiddenShort) {
		t.Fatalf("proxy fix: %+v", e)
	}
	// A viewer is refused like any other bank message.
	vtg, _, _ := s.addMember("viewer", "Kuzatuvchi")
	if r = s.forward(vtg, one, now)[0]; strings.Contains(r.text, "Bank balansi") {
		t.Fatalf("viewer: %q", r.text)
	}
	if n := s.count(" AND type = 'adjustment'"); n != 1 {
		t.Fatalf("adjustments: %d", n)
	}
	if l := s.logText(); strings.Contains(l, "HUMOCARD") || strings.Contains(l, "UZCARD") {
		t.Fatalf("a bank text reached the log:\n%s", l)
	}
}

// Forwarded bank messages that come together are answered as one list;
// «Hammasini yozish» records the ready ones once, the rest open one by one.
func TestBotBankBurst(t *testing.T) {
	s := newSmartFx(t)
	s.bot.money.Limit = nil
	now := clockAt(smartNow)()
	// Recorded before, on its own.
	d := s.say(s.tg, bankKorzinka, true)
	s.press(s.tg, d.data("ss:")[0])
	base := s.count("")

	s.collect()
	octo := "💸 To'lov\n➖ 23.400,00 UZS\n📍 OCTOBANK YANDEX DELI\n💳 HUMOCARD *1234\n🕓 14:37 15.11.2026\n💰 976.600,00 UZS"
	unknown := "💸 To'lov\n➖ 12.000,00 UZS\n📍 BOOK CAFE\n💳 HUMOCARD *7777\n🕓 14:40 15.11.2026\n💰 88.000,00 UZS"
	balances := "🔷 HUMOCARD BANK *1234\n💵 981'600.00 UZS"
	for _, text := range []string{octo, bankKorzinka, unknown, balances} {
		if got := s.forward(s.tg, text, now); len(got) != 0 {
			t.Fatalf("answered before the burst ended: %+v", got)
		}
	}
	if n := s.bot.money.Collect.Waiting(); n != 1 {
		t.Fatalf("bursts waiting: %d", n)
	}
	sent := s.flush()
	if len(sent) != 2 {
		t.Fatalf("answers: %d", len(sent))
	}
	l, b := sent[0], sent[1]
	mustContain(t, l.text, "📥 <b>Bank xabarlari</b> · «Uy»: 3 ta",
		"1. 15.11 14:32 · ➖ 45 000 soʻm · KORZINKA CHILONZOR — oldin yozilgan",
		"2. 15.11 14:37 · ➖ 23 400 soʻm · OCTOBANK YANDEX DELI → ",
		"3. 15.11 14:40 · ➖ 12 000 soʻm · BOOK CAFE — ❔ hisob tanlanmagan",
		T("uz", msgBatchHint, 1), T("uz", msgBatchHintUnset), T("uz", msgBatchHintOpen))
	checkCallbackLengths(t, l)
	save, open := l.data("bw:"), l.data("bo:")
	if len(save) != 1 || len(open) != 3 || len(l.data("bx:")) != 1 || !strings.Contains(strings.Join(l.buttons, " "), "💾 Hammasini yozish (1)|") {
		t.Fatalf("list buttons: %v", l.buttons)
	}
	mustContain(t, b.text, "Bank balansi", "Roʻzgʻorda 1 005 000 soʻm (farq −23 400 soʻm)")
	if s.count("") != base {
		t.Fatal("a list wrote before «Hammasini yozish»")
	}

	// «Hammasini yozish»: the ready one only, with its bank time, as the bot's.
	r := s.press(s.tg, save[0])
	if r.toast != T("uz", msgBatchSavedToast, 1) {
		t.Fatalf("save: %+v", r)
	}
	mustContain(t, r.text, "✅ 2. 15.11 14:37", T("uz", msgBatchDone, 1, 1), "— ❔ hisob tanlanmagan")
	if len(r.data("bw:")) != 0 || len(r.data("bo:")) != 3 {
		t.Fatalf("buttons after saving: %v", r.buttons)
	}
	if n := s.count(" AND account_id = $2 AND amount_minor = 2340000 AND note = 'OCTOBANK YANDEX DELI' AND source = 'bot'"+
		" AND client_id IS NOT NULL AND occurred_at = '2026-11-15T09:37:00Z'", s.humo); n != 1 || s.count("") != base+1 {
		t.Fatalf("saved: %d of %d", n, s.count(""))
	}
	// Pressed again: nothing more.
	if r = s.press(s.tg, save[0]); r.toast != T("uz", msgBatchSavedToast, 0) || s.count("") != base+1 {
		t.Fatalf("second save: %+v", r)
	}
	// The balance now matches.
	r = s.press(s.tg, b.data("bv:")[0])
	mustContain(t, r.text, "✅ Humo ·1234: <b>981 600 soʻm</b> — mos", T("uz", msgBalancesAllSame))

	// The one without an account opens as a usual draft: choose, save.
	tok := strings.Split(save[0], ":")[2]
	_, msgs := s.pressSend(s.tg, "bo:"+id64(s.hh)+":"+tok+":3")
	if len(msgs) != 1 || len(msgs[0].data("sb:")) != 2 {
		t.Fatalf("open the third: %+v", msgs)
	}
	var cashBtn string
	for _, c := range msgs[0].data("sb:") {
		if strings.HasSuffix(c, ":"+id64(s.cash)) {
			cashBtn = c
		}
	}
	r = s.press(s.tg, cashBtn)
	r = s.press(s.tg, r.data("ss:")[0])
	mustContain(t, r.text, "✅ Xarajat yozildi", "👛 Naqd pul", "📝 BOOK CAFE")
	if s.count("") != base+2 {
		t.Fatalf("transactions: %d", s.count(""))
	}
	// A recorded one opens as what it recorded.
	_, msgs = s.pressSend(s.tg, "bo:"+id64(s.hh)+":"+tok+":1")
	if len(msgs) != 1 || !strings.Contains(msgs[0].text, "Bu xabar allaqachon yozilgan") {
		t.Fatalf("open the first: %+v", msgs)
	}
	if r = s.press(s.tg, "bo:"+id64(s.hh)+":"+tok+":4"); r.toast != T("uz", msgStaleButton) {
		t.Fatalf("beyond the list: %+v", r)
	}
	// Closing: the buttons are gone, what was written stays.
	if r = s.press(s.tg, "bx:"+id64(s.hh)+":"+tok); r.text != T("uz", msgBatchClosed) {
		t.Fatalf("close: %+v", r)
	}
	if r = s.press(s.tg, save[0]); r.text != T("uz", msgDraftGone) || s.count("") != base+2 {
		t.Fatalf("save after close: %+v", r)
	}

	// A single forwarded message is the usual draft.
	if got := s.forward(s.tg, "💸 To'lov\n➖ 9.000,00 UZS\n📍 NON\n💳 HUMOCARD *1234\n🕓 14:50 15.11.2026", now); len(got) != 0 {
		t.Fatal("answered at once")
	}
	sent = s.flush()
	if len(sent) != 1 || len(sent[0].data("ss:")) != 1 {
		t.Fatalf("single: %+v", sent)
	}

	// More than a list holds: the rest are counted, not kept.
	for i := range maxBurstItems + 1 {
		s.forward(s.tg, fmt.Sprintf("💸 To'lov\n➖ %d.000,00 UZS\n📍 SHOP %d\n💳 HUMOCARD *1234\n🕓 11:%02d 15.11.2026", i+1, i, i), now)
	}
	sent = s.flush()
	if len(sent) != 1 {
		t.Fatalf("answers: %d", len(sent))
	}
	mustContain(t, sent[0].text, "· «Uy»: 25 ta", T("uz", msgBatchDropped, maxBurstItems, 1))
	if len(sent[0].data("bo:")) != maxBurstItems {
		t.Fatalf("buttons: %d", len(sent[0].data("bo:")))
	}
	checkCallbackLengths(t, sent[0])
	if l := s.logText(); strings.Contains(l, "OCTOBANK") || strings.Contains(l, "BOOK CAFE") || strings.Contains(l, bankMarker) {
		t.Fatalf("a bank text reached the log:\n%s", l)
	}
}

// A burst is answered by its timer, and Drain answers what still waits.
func TestBotBurstTimerAndDrain(t *testing.T) {
	s := newSmartFx(t)
	now := clockAt(smartNow)()
	s.bot.money.Collect = &Collector{Window: 30 * time.Millisecond, MaxWait: time.Second, Run: s.bot.run, Answer: s.bot.answerBurst}
	if got := s.forward(s.tg, bankKorzinka, now); len(got) != 0 {
		t.Fatal("answered at once")
	}
	var sent []sentMsg
	for deadline := time.Now().Add(5 * time.Second); len(sent) == 0 && time.Now().Before(deadline); {
		time.Sleep(10 * time.Millisecond)
		sent = s.sent()
	}
	if len(sent) != 1 || len(sent[0].data("ss:")) != 1 {
		t.Fatalf("timer: %+v", sent)
	}

	s.collect()
	if got := s.forward(s.tg, bankKorzinka2, now); len(got) != 0 {
		t.Fatal("answered at once")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if !s.bot.Drain(ctx) {
		t.Fatal("drain timed out")
	}
	if sent = s.sent(); len(sent) != 1 || s.bot.money.Collect.Waiting() != 0 {
		t.Fatalf("drain: %+v", sent)
	}
}
