package bot

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// An INVENTED sample of the bank's alert that does not say the direction.
func bankChanged(sum int, card, clock string) string {
	return fmt.Sprintf("ℹ️ Karta hisobi o'zgardi\n💸 %d.000,00 UZS\n💳 HUMO-CARD *%s\n🕘 %s 15.11.2026", sum, card, clock)
}

func bankTopUp(sum int, card, clock string) string {
	return fmt.Sprintf("🎉 To'ldirish\n➕ %d.000,00 UZS\n📍 BANK OFFICE\n💳 HUMOCARD *%s\n🕓 %s 15.11.2026", sum, card, clock)
}

// The alert becomes an income draft that says it is a guess; it is written
// once, as an income, also after a deploy.
func TestDBDraftChanged(t *testing.T) {
	s, now := movingFx(t)
	d := s.say(s.tg, bankChanged(300, "1234", "11:05"), true)
	mustContain(t, d.text, "🏦 <b>Bank xabari</b>", "➕ Kirim: <b>300 000 soʻm</b>\n"+T("uz", msgDraftAssumed), "💳 Karta ••1234 → Humo ·1234")
	if s.count("") != 0 {
		t.Fatal("written before the press")
	}
	*now = now.Add(20 * time.Hour)
	s.restart()
	save := d.data("ss:")[0]
	r := s.press(s.tg, save)
	mustContain(t, r.text, "✅ Daromad yozildi", "300 000 soʻm")
	s.press(s.tg, save)
	if n := s.count(" AND type = 'income' AND amount_minor = 30000000 AND occurred_at = '2026-11-15T06:05:00Z'"); n != 1 || s.count("") != 1 {
		t.Fatalf("written: %d of %d", n, s.count(""))
	}
	// The usual message says nothing about a guess, and the Russian text exists.
	if d := s.say(s.tg, bankTopUp(40, "1234", "11:30"), true); strings.Contains(d.text, "ℹ️") {
		t.Fatalf("a guess about a clear message: %s", d.text)
	}
	if ru := T("ru", msgDraftAssumed); ru == T("uz", msgDraftAssumed) {
		t.Fatalf("no Russian text: %s", ru)
	}
}

// The bank may send both alerts about the same money: a list writes one of
// them, and the other one warns when it is opened and saved.
func TestDBListChangedTwin(t *testing.T) {
	s, now := movingFx(t)
	s.bot.money.Limit = nil
	s.collect()
	for _, m := range []string{
		bankChanged(300, "1234", "11:05"), // 1: the twin of 2
		bankTopUp(300, "1234", "11:06"),   // 2
		bankChanged(300, "1234", "11:09"), // 3: three minutes later: another one
		bankChanged(70, "1234", "11:20"),  // 4: another sum than 5
		bankTopUp(80, "1234", "11:20"),    // 5
	} {
		s.forward(s.tg, m, *now)
	}
	l := s.flush()[0]
	mustContain(t, l.text, "1. 15.11 11:05 · ➕ 300 000 soʻm — ⚠️ "+T("uz", msgBatchTwin), "3. 15.11 11:09 · ➕ 300 000 soʻm → ",
		T("uz", msgBatchHint, 4), T("uz", msgBatchAssumed, 2), T("uz", msgBatchHintTwin))
	if strings.Contains(l.text, T("uz", msgBatchHintDup)) || !strings.Contains(strings.Join(l.buttons, " "), "⚠️1|") {
		t.Fatalf("list: %+v", l)
	}
	s.restart()
	r := s.press(s.tg, l.data("bw:")[0])
	if r.toast != T("uz", msgBatchSavedToast, 4) || s.count(" AND type = 'income'") != 4 {
		t.Fatalf("saved: %+v, %d written", r, s.count(""))
	}
	mustContain(t, r.text, "1. 15.11 11:05 · ➕ 300 000 soʻm — ⚠️ ", T("uz", msgBatchHintTwin))
	if len(r.data("bw:")) != 0 || strings.Contains(r.text, T("uz", msgBatchAssumed, 2)) {
		t.Fatalf("after saving: %+v", r)
	}
	_, msgs := s.pressSend(s.tg, l.data("bo:")[0])
	if len(msgs) != 1 {
		t.Fatalf("opened: %+v", msgs)
	}
	if r := s.press(s.tg, msgs[0].data("ss:")[0]); r.toast != T("uz", msgDraftSimilarToast) || s.count("") != 4 {
		t.Fatalf("the twin was written: %+v, %d", r, s.count(""))
	}
}

func TestIsTwin(t *testing.T) {
	at := time.Date(2026, 11, 15, 11, 5, 0, 0, time.UTC)
	mk := func(assumed bool, after time.Duration, change func(*smartDraft)) batchItem {
		when := at.Add(after)
		d := smartDraft{kind: draftBank, typ: ledger.TypeIncome, amount: 5, currency: "UZS", card: "1234", occurredAt: &when, assumed: assumed}
		if change != nil {
			change(&d)
		}
		return batchItem{draft: d}
	}
	guess := mk(true, 0, nil)
	for name, c := range map[string]struct {
		other batchItem
		want  bool
	}{
		"same time":        {mk(false, 0, nil), true},
		"two minutes":      {mk(false, 2*time.Minute, nil), true},
		"before":           {mk(false, -2*time.Minute, nil), true},
		"later":            {mk(false, 3*time.Minute, nil), false},
		"another guess":    {mk(true, 0, nil), false},
		"another card":     {mk(false, 0, func(d *smartDraft) { d.card = "5678" }), false},
		"another sum":      {mk(false, 0, func(d *smartDraft) { d.amount = 6 }), false},
		"another currency": {mk(false, 0, func(d *smartDraft) { d.currency = "USD" }), false},
		"an expense":       {mk(false, 0, func(d *smartDraft) { d.typ = ledger.TypeExpense }), false},
		"no time":          {mk(false, 0, func(d *smartDraft) { d.occurredAt = nil }), false},
	} {
		items := []batchItem{guess, c.other}
		if isTwin(items, 0) != c.want || isTwin(items, 1) {
			t.Errorf("%s: %v / %v", name, isTwin(items, 0), isTwin(items, 1))
		}
	}
}
