package bot

import (
	"context"
	"strings"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// A bank message's category comes from the household's note rules and entries,
// and the draft says from which. A message a rule calls a transfer is drafted
// and written as one (bank_moves.go).
func TestBotBankCategorySources(t *testing.T) {
	s := newSmartFx(t)
	ctx := context.Background()
	now := clockAt(smartNow)()
	uzc, err := s.svc.CreateAccount(ctx, s.user, s.hh, ledger.AccountCreate{Name: "Uzcard", Type: "card", CardLast4: ptr("5678")})
	if err != nil {
		t.Fatal(err)
	}
	rule := func(match, text string, account, category, partner int64) {
		t.Helper()
		if _, err := s.st.Pool.Exec(ctx, `INSERT INTO statement_rules (household_id, account_id, kind, match, text, text_key, category_id, transfer_account_id, created_by)
			SELECT $1, nullif($2::bigint, 0), 'expense', $3, $4, lower($4), nullif($5::bigint, 0), nullif($6::bigint, 0), id
			FROM memberships WHERE household_id = $1 AND user_id = $7`, s.hh, account, match, text, category, partner, s.user); err != nil {
			t.Fatal(err)
		}
	}
	rule("contains", "zoomarket", 0, s.cats["kids"], 0)
	rule("exact", "SQB MOBILE HUMO", s.humo, 0, uzc.ID)
	past := now.AddDate(0, 0, -3)
	for range 2 {
		if _, _, err := s.svc.CreateTransaction(ctx, s.user, s.hh, ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 900, AccountID: s.cash,
			CategoryID: s.cats["leisure"], Note: "PARK 7", OccurredAt: &past}); err != nil {
			t.Fatal(err)
		}
	}
	base := s.count("")
	text := func(sum, shop, clock string) string {
		return "💸 To'lov\n➖ " + sum + ",00 UZS\n📍 " + shop + "\n💳 HUMOCARD *1234\n🕓 " + clock + " 15.11.2026"
	}

	d := s.say(s.tg, text("30.000", "ZOOMARKET PLUS", "10:01"), true)
	mustContain(t, d.text, "🏷 Bolalar (izoh qoidangiz boʻyicha)")
	d = s.say(s.tg, text("31.000", "PARK 7", "10:02"), true)
	mustContain(t, d.text, "🏷 Koʻngilochar (bu nom bilan odatda shunday yozilgan)")
	// Another category is chosen by hand: the line no longer names a source.
	tok := strings.Split(d.data("ss:")[0], ":")[2]
	r := s.press(s.tg, "sk:"+id64(s.hh)+":"+tok+":"+id64(s.cats["kids"]))
	mustContain(t, r.text, "🏷 Bolalar\n")

	// The transfer: both accounts, no category; one press back to an expense,
	// which still says what the rule says.
	d = s.say(s.tg, text("32.000", "SQB MOBILE HUMO", "10:03"), true)
	mustContain(t, d.text, "↔️ Oʻtkazma: <b>32 000 soʻm</b>", "👛 Humo ·1234 → Uzcard ·5678", T("uz", msgDraftMoveRule), "«Saqlash»ni bosing")
	if strings.Contains(d.text, "P2P") || strings.Contains(d.text, "🏷") || len(d.data("ss:")) != 0 {
		t.Fatalf("a transfer's draft: %+v", d)
	}
	tok = strings.Split(d.data("sm:")[0], ":")[2]
	r = s.press(s.tg, "st:"+id64(s.hh)+":"+tok+":0")
	mustContain(t, r.text, "➖ Chiqim: <b>32 000 soʻm</b>", "↔️ Izoh qoidangiz boʻyicha bu — «Uzcard ·5678» hisobiga oʻtkazma")
	// The rule spoke of this card only: with another account it says nothing.
	r = s.press(s.tg, "sb:"+id64(s.hh)+":"+tok+":"+id64(s.cash))
	if strings.Contains(r.text, "Izoh qoidangiz") {
		t.Fatalf("another account: %s", r.text)
	}

	s.collect()
	s.forward(s.tg, text("41.000", "ZOOMARKET PLUS", "11:01"), now)
	s.forward(s.tg, text("42.000", "SQB MOBILE HUMO", "11:02"), now)
	s.forward(s.tg, text("43.000", "PARK 7", "11:03"), now)
	sent := s.flush()
	if len(sent) != 1 {
		t.Fatalf("answers: %d", len(sent))
	}
	l := sent[0]
	mustContain(t, l.text, "ZOOMARKET PLUS → Bolalar", "SQB MOBILE HUMO — ↔️ oʻtkazma: Humo ·1234 → Uzcard ·5678", "PARK 7 → Koʻngilochar",
		"«Hammasini yozish» 3 ta xabarni", T("uz", msgBatchHintPair))
	r = s.press(s.tg, l.data("bw:")[0])
	mustContain(t, r.text, "✅ Yozildi: 3 ta")
	if n := s.count("") - base; n != 3 {
		t.Fatalf("wrote %d", n)
	}
	if n := s.count(" AND note = 'ZOOMARKET PLUS' AND category_id = $2", s.cats["kids"]); n != 1 {
		t.Fatal("the rule's category was not written")
	}
	if n := s.count(" AND type = 'transfer' AND account_id = $2 AND to_account_id = $3 AND amount_minor = 4200000 AND note = 'SQB MOBILE HUMO'", s.humo, uzc.ID); n != 1 {
		t.Fatal("the rule's transfer was not written as one")
	}

	// The partner is archived meanwhile: an open draft reads as it came, and
	// the transfer's button writes nothing.
	s.bot.money.Collect = nil
	d = s.say(s.tg, text("33.000", "SQB MOBILE HUMO", "10:05"), true)
	move := d.data("sm:")[0]
	yes := true
	if _, err := s.svc.UpdateAccount(ctx, s.user, s.hh, uzc.ID, ledger.AccountPatch{Archived: &yes}); err != nil {
		t.Fatal(err)
	}
	r = s.press(s.tg, move)
	mustContain(t, r.text, "➖ Chiqim: <b>33 000 soʻm</b>")
	if r.toast != T("uz", msgDraftChanged) || s.count("")-base != 3 {
		t.Fatalf("archived partner: %+v, %d written", r, s.count("")-base)
	}
	if r = s.press(s.tg, r.data("ss:")[0]); s.count(" AND type = 'expense' AND amount_minor = 3300000") != 1 {
		t.Fatalf("as an expense: %+v", r)
	}
}

// A rule's transfer to another member's account asks that member: the list
// leaves it to be opened, and its draft says who will be asked.
func TestBotBankRuleMoveToMember(t *testing.T) {
	s := newSmartFx(t)
	ctx := context.Background()
	_, _, wife := s.addMember("adult", "Dilnoza")
	hers, err := s.svc.CreateAccount(ctx, s.user, s.hh, ledger.AccountCreate{Name: "Uzcard", Type: "card", CardLast4: ptr("5678"), OwnerMemberID: &wife})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.Pool.Exec(ctx, `INSERT INTO statement_rules (household_id, account_id, kind, match, text, text_key, transfer_account_id, created_by)
		SELECT $1, $2, 'expense', 'exact', 'SQB MOBILE HUMO', 'sqb mobile humo', $3, id FROM memberships WHERE household_id = $1 AND user_id = $4`,
		s.hh, s.humo, hers.ID, s.user); err != nil {
		t.Fatal(err)
	}
	s.collect()
	now := clockAt(smartNow)()
	s.forward(s.tg, "💸 To'lov\n➖ 42.000,00 UZS\n📍 SQB MOBILE HUMO\n💳 HUMOCARD *1234\n🕓 11:02 15.11.2026", now)
	s.forward(s.tg, "💸 To'lov\n➖ 43.000,00 UZS\n📍 NON\n💳 HUMOCARD *1234\n🕓 11:03 15.11.2026", now)
	l := s.flush()[0]
	mustContain(t, l.text, "SQB MOBILE HUMO — ↔️ oʻtkazma (izoh qoidasi)", "«Hammasini yozish» 1 ta xabarni", T("uz", msgBatchHintMove))
	if !strings.Contains(strings.Join(l.buttons, " "), "↔️1|") {
		t.Fatalf("buttons: %v", l.buttons)
	}
	if r := s.press(s.tg, l.data("bw:")[0]); s.count("") != 1 {
		t.Fatalf("the list wrote it: %+v", r)
	}
	_, sent := s.pressSend(s.tg, l.data("bo:")[0])
	if len(sent) != 1 {
		t.Fatalf("opened: %+v", sent)
	}
	mustContain(t, sent[0].text, "👛 Humo ·1234 → Uzcard ·5678", "🤝 Tasdiqlashi soʻraladi: Dilnoza")
	r := s.press(s.tg, sent[0].data("sm:")[0])
	mustContain(t, r.text, "✅ Oʻtkazma yozildi", "🤝 Tasdiqlashi kutilmoqda: Dilnoza")
	if n := s.count(" AND type = 'transfer' AND to_account_id = $2 AND confirm_member_id = $3", hers.ID, wife); n != 1 {
		t.Fatal("not a transfer she is asked about")
	}
}
