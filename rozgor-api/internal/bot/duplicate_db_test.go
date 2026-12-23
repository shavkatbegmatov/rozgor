package bot

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// An expense typed by hand while its bank draft waited is not written twice
// without a word: the draft comes back with a warning, and only the button
// that names the entry shown saves it.
func TestDBDraftFindsEntryWrittenMeanwhile(t *testing.T) {
	s, now := movingFx(t)
	d := s.say(s.tg, bankKorzinka, true)
	if strings.Contains(d.text, "⚠️") || len(d.data("sd:")) != 0 {
		t.Fatalf("a warning about nothing: %+v", d)
	}
	save := d.data("ss:")[0]
	*now = now.Add(3 * time.Hour)
	s.say(s.tg, "45000 bozor", false)
	first := s.lastTx()

	s.restart()
	r := s.press(s.tg, save)
	if r.toast != T("uz", msgDraftSimilarToast) || s.count("") != 1 {
		t.Fatalf("saved over a similar entry: %+v, %d written", r, s.count(""))
	}
	mustContain(t, r.text, T("uz", msgDraftPossibleDup), T("uz", msgDraftHintDup))
	anyway := r.data("sd:")
	if len(r.data("ss:")) != 0 || len(anyway) != 1 || !strings.HasSuffix(anyway[0], ":"+id64(first)) {
		t.Fatalf("buttons: %v", r.buttons)
	}
	checkCallbackLengths(t, r)
	// A second tap on the button drawn before the warning.
	if r = s.press(s.tg, save); r.toast != T("uz", msgDraftSimilarToast) || s.count("") != 1 {
		t.Fatalf("the old button saved: %+v", r)
	}
	_, msgs := s.pressSend(s.tg, r.data("sw:")[0])
	if len(msgs) != 1 {
		t.Fatalf("the similar entry: %+v", msgs)
	}
	mustContain(t, msgs[0].text, T("uz", msgDraftSimilarLead), "45 000 soʻm", "bozor")

	// Another one since: the button that names the first does not cover it.
	s.say(s.tg, "45000 dori", false)
	second := s.lastTx()
	r = s.press(s.tg, anyway[0])
	if r.toast != T("uz", msgDraftSimilarToast) || s.count("") != 2 || !strings.HasSuffix(r.data("sd:")[0], ":"+id64(second)) {
		t.Fatalf("a second similar entry: %+v, %d written", r, s.count(""))
	}
	r = s.press(s.tg, r.data("sd:")[0])
	mustContain(t, r.text, "✅ Xarajat yozildi", "KORZINKA CHILONZOR")
	if s.count("") != 3 {
		t.Fatalf("written: %d", s.count(""))
	}
	if r = s.press(s.tg, anyway[0]); r.text != T("uz", msgDraftGone) || s.count("") != 3 {
		t.Fatalf("pressed again: %+v", r)
	}
}

// Two drafts of a message that says neither when nor the balance cannot be
// told apart (random keys): the second one warns once the first is saved.
func TestDBDraftRepeatedPlainMessage(t *testing.T) {
	s, _ := movingFx(t)
	plain := "Oplata 30 000 UZS\n📍 ZOOMARKET\n💳 HUMOCARD *1234"
	a, b := s.say(s.tg, plain, true), s.say(s.tg, plain, true)
	s.press(s.tg, a.data("ss:")[0])
	if r := s.press(s.tg, b.data("ss:")[0]); r.toast != T("uz", msgDraftSimilarToast) || s.count("") != 1 {
		t.Fatalf("written twice: %+v, %d", r, s.count(""))
	}
	// Sent once more: the draft says so at once.
	if c := s.say(s.tg, plain, true); !strings.Contains(c.text, T("uz", msgDraftPossibleDup)) || len(c.data("sd:")) != 1 {
		t.Fatalf("a third draft: %+v", c)
	}
}

// The entry the draft warned about was deleted: nothing to be warned about.
func TestDBDraftSimilarDeleted(t *testing.T) {
	s, _ := movingFx(t)
	s.say(s.tg, "45000 bozor", false)
	tx := s.lastTx()
	d := s.say(s.tg, bankKorzinka, true)
	mustContain(t, d.text, T("uz", msgDraftPossibleDup))
	if err := s.svc.DeleteTransaction(context.Background(), s.user, s.hh, tx); err != nil {
		t.Fatal(err)
	}
	r := s.press(s.tg, d.data("sw:")[0])
	if r.toast != T("uz", msgDraftSimilarGone) || strings.Contains(r.text, "⚠️") || len(r.data("ss:")) != 1 || len(r.data("sw:")) != 0 {
		t.Fatalf("after the entry went away: %+v", r)
	}
	r = s.press(s.tg, r.data("ss:")[0])
	mustContain(t, r.text, "✅ Xarajat yozildi")
	if s.count("") != 1 {
		t.Fatalf("written: %d", s.count(""))
	}
}

// A list marks the messages whose operation is recorded another way, when it
// is drawn and again when it is saved, and leaves them to be opened. Its own
// entries do not count: two equal fares are both written.
func TestDBDraftListFindsEntryWrittenMeanwhile(t *testing.T) {
	s, now := movingFx(t)
	s.bot.money.Limit = nil
	s.collect()
	s.say(s.tg, "7000 non", false)
	for i, sum := range []int{2, 2, 7, 9} {
		s.forward(s.tg, fmt.Sprintf("💸 To'lov\n➖ %d.000,00 UZS\n📍 SHOP %d\n💳 HUMOCARD *1234\n🕓 11:%02d 15.11.2026", sum, i, i), *now)
	}
	l := s.flush()[0]
	mustContain(t, l.text, "3. 15.11 11:02 · ➖ 7 000 soʻm · SHOP 2 — ⚠️ "+T("uz", msgBatchDup), T("uz", msgBatchHint, 3), T("uz", msgBatchHintDup))
	if !strings.Contains(strings.Join(l.buttons, " "), "⚠️3|") {
		t.Fatalf("buttons: %v", l.buttons)
	}
	s.say(s.tg, "9000 choy", false)
	s.restart()
	r := s.press(s.tg, l.data("bw:")[0])
	if r.toast != T("uz", msgBatchSavedToast, 2) || s.count("") != 4 {
		t.Fatalf("save: %+v, %d written", r, s.count(""))
	}
	mustContain(t, r.text, "✅ 1. ", "✅ 2. ", "SHOP 2 — ⚠️ ", "SHOP 3 — ⚠️ ")
	if len(r.data("bw:")) != 0 {
		t.Fatalf("nothing is left to save at once: %v", r.buttons)
	}
	if r = s.press(s.tg, l.data("bw:")[0]); r.toast != T("uz", msgBatchSavedToast, 0) || s.count("") != 4 {
		t.Fatalf("again: %+v", r)
	}
	// Opened on its own it can still be saved, knowingly.
	_, msgs := s.pressSend(s.tg, l.data("bo:")[3])
	if len(msgs) != 1 || len(msgs[0].data("sd:")) != 1 {
		t.Fatalf("open: %+v", msgs)
	}
	s.press(s.tg, msgs[0].data("sd:")[0])
	if s.count(" AND note = 'SHOP 3'") != 1 || s.count("") != 5 {
		t.Fatalf("written: %d", s.count(""))
	}
}

// A purchase known from the bank's message and from its receipt.
func TestDBDraftReceiptAfterBankMessage(t *testing.T) {
	s, _ := movingFx(t)
	link := "https://ofd.soliq.uz/check?t=UZ170703100597&r=2421&c=20261115143005&s=514343190161"
	draft := func() sentMsg {
		s.say(s.tg, link, false)
		r := s.say(s.tg, "45 000", false)
		for _, b := range r.data("sb:") {
			if strings.HasSuffix(b, ":"+id64(s.humo)) {
				return s.press(s.tg, b)
			}
		}
		t.Fatalf("no account button: %+v", r)
		return sentMsg{}
	}
	a, b := draft(), draft()
	d := s.say(s.tg, bankKorzinka, true)
	s.press(s.tg, d.data("ss:")[0])
	r := s.press(s.tg, a.data("ss:")[0])
	if r.toast != T("uz", msgDraftSimilarToast) || s.count("") != 1 {
		t.Fatalf("receipt after the bank message: %+v, %d", r, s.count(""))
	}
	s.press(s.tg, r.data("sd:")[0])
	if s.count(" AND receipt_ref IS NOT NULL") != 1 || s.count("") != 2 {
		t.Fatalf("written: %d", s.count(""))
	}
	// Its other draft is told what it is, not that something looks like it.
	if r = s.press(s.tg, b.data("ss:")[0]); r.toast != T("uz", msgReceiptAlready) || s.count("") != 2 {
		t.Fatalf("the same receipt: %+v", r)
	}
}

// The card's digits are added to a name that lacks them, once.
func TestAccountNameCard(t *testing.T) {
	for _, c := range []struct{ name, card, want string }{
		{"Humo", "1234", "Humo ·1234"},
		{"Humo *1234", "1234", "Humo *1234"},
		{"Humo 9912", "1234", "Humo 9912 ·1234"},
		{"Naqd pul", "", "Naqd pul"},
	} {
		a := ledger.Account{Name: c.name}
		if c.card != "" {
			a.CardLast4 = &c.card
		}
		if got := accountName(a); got != c.want {
			t.Errorf("%q + %q = %q, want %q", c.name, c.card, got, c.want)
		}
	}
}

// A pushed notification whose message did not reach the chat leaves no draft
// behind (its sender tries again), so retries do not push out waiting drafts.
func TestDBPushedDraftNotDelivered(t *testing.T) {
	s, _ := movingFx(t)
	ctx := context.Background()
	d, err := s.svc.DraftBankMessage(ctx, s.user, s.hh, bankKorzinka)
	if err != nil {
		t.Fatal(err)
	}
	answer := func(body string) {
		s.api.mu.Lock()
		defer s.api.mu.Unlock()
		if body == "" {
			delete(s.api.answers, id64(s.tg))
			return
		}
		s.api.answers[id64(s.tg)] = body
	}
	answer(`{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`)
	for range 3 {
		if ok, err := s.bot.DeliverBankDraft(ctx, s.tg, s.user, s.hh, "uz", d); ok || err == nil {
			t.Fatalf("delivered to a chat that refused: %v %v", ok, err)
		}
	}
	if n := s.storedDrafts(s.user); n != 0 {
		t.Fatalf("%d drafts nobody has seen", n)
	}
	answer("")
	s.api.take("sendMessage")
	if ok, err := s.bot.DeliverBankDraft(ctx, s.tg, s.user, s.hh, "uz", d); !ok || err != nil || s.storedDrafts(s.user) != 1 {
		t.Fatalf("delivered: %v %v, %d stored", ok, err, s.storedDrafts(s.user))
	}
	m := decodeSent(t, s.api.take("sendMessage")[0])
	r := s.press(s.tg, m.data("ss:")[0])
	mustContain(t, r.text, "✅ Xarajat yozildi")
	// Recorded since the message was read: shown as such.
	if d, err = s.svc.DraftBankMessage(ctx, s.user, s.hh, bankKorzinka); err != nil || d.ExistingTransactionID == nil {
		t.Fatalf("read again: %+v %v", d, err)
	}
	if ok, err := s.bot.DeliverBankDraft(ctx, s.tg, s.user, s.hh, "uz", d); !ok || err != nil || s.storedDrafts(s.user) != 0 {
		t.Fatalf("a recorded one: %v %v", ok, err)
	}
	mustContain(t, decodeSent(t, s.api.take("sendMessage")[0]).text, "Bu xabar allaqachon yozilgan")
}

// What a list wrote itself does not make its remaining messages suspicious: an
// equal fare from a card whose account came back later is written too.
func TestDBDraftListOwnEntriesAreNotSimilar(t *testing.T) {
	s, now := movingFx(t)
	s.bot.money.Limit = nil
	ctx := context.Background()
	second, err := s.svc.CreateAccount(ctx, s.user, s.hh, ledger.AccountCreate{Name: "Uzcard", Type: "card", CardLast4: ptr("5678")})
	if err != nil {
		t.Fatal(err)
	}
	s.collect()
	for i, card := range []string{"1234", "5678"} {
		s.forward(s.tg, fmt.Sprintf("💸 To'lov\n➖ 2.000,00 UZS\n📍 METRO\n💳 HUMOCARD *%s\n🕓 11:%02d 15.11.2026", card, i), *now)
	}
	save := s.flush()[0].data("bw:")[0]
	archive := func(on bool) {
		if _, err := s.svc.UpdateAccount(ctx, s.user, s.hh, second.ID, ledger.AccountPatch{Archived: &on}); err != nil {
			t.Fatal(err)
		}
	}
	archive(true)
	if r := s.press(s.tg, save); r.toast != T("uz", msgBatchSavedToast, 1) {
		t.Fatalf("the first fare: %+v", r)
	}
	archive(false)
	if r := s.press(s.tg, save); r.toast != T("uz", msgBatchSavedToast, 1) || s.count("") != 2 || strings.Contains(r.text, "⚠️") {
		t.Fatalf("the second fare: %+v, %d written", r, s.count(""))
	}
}
