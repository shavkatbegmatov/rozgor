package bot

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// restart forgets what the process held in memory, as a deploy does.
func (s *smartFx) restart() {
	s.bot.money.Drafts = NewDrafts(s.bot.money.Now)
	s.bot.money.Dialogs = NewDialogs(s.bot.money.Now)
	if s.bot.money.Collect != nil {
		s.collect()
	}
}

func (s *smartFx) storedDrafts(user int64) int64 {
	s.t.Helper()
	return dbScalar(s.t, s.st, "SELECT count(*) FROM bot_drafts WHERE user_id = $1", user)
}

// movingFx is newSmartFx on a clock the test moves.
func movingFx(t *testing.T) (*smartFx, *time.Time) {
	t.Helper()
	now := clockAt(smartNow)()
	return newSmartFxAt(t, func() time.Time { return now }), &now
}

// A bank message's draft is saved days and deploys later: once, with the
// bank's own time and the category chosen meanwhile.
func TestDBDraftSurvivesRestart(t *testing.T) {
	s, now := movingFx(t)
	d := s.say(s.tg, bankKorzinka, true)
	save := d.data("ss:")[0]
	if tok := parseDraftToken(t, save); tok < storedTokenMin {
		t.Fatalf("token %d is a memory one", tok)
	}
	if s.storedDrafts(s.user) != 1 || s.count("") != 0 {
		t.Fatalf("stored %d, written %d", s.storedDrafts(s.user), s.count(""))
	}
	// Never the message's text, only what was read from it.
	if n := dbScalar(t, s.st, "SELECT count(*) FROM bot_drafts WHERE user_id = $1 AND (body::text LIKE '%'||$2||'%' OR body::text LIKE '%Oplata%')",
		s.user, bankMarker); n != 0 {
		t.Fatal("the message's text is stored")
	}

	*now = now.Add(3 * 24 * time.Hour)
	s.restart()
	tok := strings.Split(save, ":")[2]
	r := s.press(s.tg, "sk:"+id64(s.hh)+":"+tok+":"+id64(s.cats["kids"]))
	mustContain(t, r.text, "🏷 Bolalar", "KORZINKA CHILONZOR", "➖ Chiqim: <b>45 000 soʻm</b>")
	s.restart()
	r = s.press(s.tg, save)
	mustContain(t, r.text, "✅ Xarajat yozildi", "🏷 Bolalar", "👛 Humo ·1234", "📝 KORZINKA CHILONZOR")
	// The bank's figure of three days ago is not held against today's balance.
	if strings.Contains(r.text, "Bank aytgan qoldiq") {
		t.Fatalf("a stale balance line: %s", r.text)
	}
	if n := s.count(" AND account_id = $2 AND category_id = $3 AND amount_minor = 4500000 AND occurred_at = '2026-11-15T09:32:00Z'",
		s.humo, s.cats["kids"]); n != 1 || s.count("") != 1 {
		t.Fatalf("saved %d of %d", n, s.count(""))
	}
	if s.storedDrafts(s.user) != 0 {
		t.Fatal("the saved draft is still stored")
	}
	if r = s.press(s.tg, save); r.text != T("uz", msgDraftGone) || s.count("") != 1 {
		t.Fatalf("second save: %+v", r)
	}
	// Cancelling closes the row too.
	d = s.say(s.tg, "Oplata 12 000 UZS\n📍 NON DOʻKONI\n💳 HUMOCARD *1234\n15.11.2026 14:55", true)
	s.restart()
	if r = s.press(s.tg, d.data("sx:")[0]); r.text != T("uz", msgDraftCancelled) || s.storedDrafts(s.user) != 0 || s.count("") != 1 {
		t.Fatalf("cancel: %+v", r)
	}
}

// A message without a time of its own is written with the time it came, not
// the time the button was pressed; once that is another day, the draft says so.
func TestDBDraftArrivalTime(t *testing.T) {
	s, now := movingFx(t)
	d := s.say(s.tg, "Oplata 30 000 UZS\n📍 ZOOMARKET\n💳 HUMOCARD *1234", true)
	if strings.Contains(d.text, "🕓") {
		t.Fatalf("a time nobody gave: %s", d.text)
	}
	*now = now.Add(2 * 24 * time.Hour)
	s.restart()
	r := s.press(s.tg, "sv:"+strings.TrimPrefix(d.data("ss:")[0], "ss:"))
	mustContain(t, r.text, "🕓", "15:00")
	s.press(s.tg, d.data("ss:")[0])
	if n := s.count(" AND occurred_at = $2::timestamptz", smartNow); n != 1 || s.count("") != 1 {
		t.Fatalf("written at arrival: %d of %d", n, s.count(""))
	}
}

// A list of forwarded messages outlives a restart with what was written from it.
func TestDBDraftListSurvivesRestart(t *testing.T) {
	s, now := movingFx(t)
	s.bot.money.Limit = nil
	s.collect()
	for i := range 3 {
		s.forward(s.tg, fmt.Sprintf("💸 To'lov\n➖ %d.000,00 UZS\n📍 SHOP %d\n💳 HUMOCARD *%s\n🕓 11:%02d 15.11.2026",
			i+1, i, []string{"1234", "1234", "7777"}[i], i), *now)
	}
	l := s.flush()[0]
	save := l.data("bw:")[0]
	*now = now.Add(5 * 24 * time.Hour)
	s.restart()
	r := s.press(s.tg, save)
	if r.toast != T("uz", msgBatchSavedToast, 2) || s.count("") != 2 {
		t.Fatalf("save: %+v, %d written", r, s.count(""))
	}
	mustContain(t, r.text, "✅ 1. ", "✅ 2. ", "— ❔ hisob tanlanmagan")
	s.restart()
	if r = s.press(s.tg, save); r.toast != T("uz", msgBatchSavedToast, 0) || s.count("") != 2 {
		t.Fatalf("again: %+v", r)
	}
	mustContain(t, r.text, "✅ 1. ", T("uz", msgBatchDone, 2, 0))
	// The third opens as a draft of its own, stored as well.
	_, msgs := s.pressSend(s.tg, l.data("bo:")[2])
	if len(msgs) != 1 || s.storedDrafts(s.user) != 2 {
		t.Fatalf("open: %+v, %d stored", msgs, s.storedDrafts(s.user))
	}
	// A second list does not replace the first (in memory it did).
	for i := range 2 {
		s.forward(s.tg, fmt.Sprintf("💸 To'lov\n➖ %d.000,00 UZS\n📍 BOZOR %d\n💳 HUMOCARD *1234\n🕓 12:%02d 15.11.2026", i+5, i, i), *now)
	}
	s.flush()
	if r = s.press(s.tg, save); r.toast != T("uz", msgBatchSavedToast, 0) {
		t.Fatalf("the first list after a second: %+v", r)
	}
}

// Two presses at once write one transaction.
func TestDBDraftPressedTwiceAtOnce(t *testing.T) {
	s, _ := movingFx(t)
	for i := range 8 {
		save := s.say(s.tg, fmt.Sprintf("Oplata %d 000 UZS\n📍 SHOP\n💳 HUMOCARD *1234\n15.11.2026 14:%02d", i+10, i), true).data("ss:")[0]
		var wg sync.WaitGroup
		for range 2 {
			wg.Go(func() {
				if _, _, err := s.bot.money.Callback(context.Background(), Callback{From: auth.TelegramUser{ID: s.tg}, Data: save}); err != nil {
					t.Error(err)
				}
			})
		}
		wg.Wait()
		if n := s.count(""); n != int64(i+1) {
			t.Fatalf("%d transactions after %d messages", n, i+1)
		}
	}
}

// A draft waits storedDraftTTL; then it is gone and the purge deletes it.
func TestDBDraftExpires(t *testing.T) {
	s, now := movingFx(t)
	old := s.say(s.tg, bankKorzinka, true).data("ss:")[0]
	*now = now.Add(storedDraftTTL - time.Minute)
	fresh := s.say(s.tg, "Oplata 12 000 UZS\n📍 NON\n💳 HUMOCARD *1234\n28.11.2026 14:55", true).data("ss:")[0]
	view := "sv:" + strings.TrimPrefix(old, "ss:")
	if r := s.press(s.tg, view); len(r.data("ss:")) != 1 {
		t.Fatalf("a minute before: %+v", r)
	}
	*now = now.Add(time.Minute)
	if r := s.press(s.tg, old); r.text != T("uz", msgDraftGone) || s.count("") != 0 {
		t.Fatalf("expired: %+v", r)
	}
	if n, err := PurgeDrafts(context.Background(), s.st, *now); err != nil || n < 1 || s.storedDrafts(s.user) != 1 {
		t.Fatalf("purged %d (%v), %d left", n, err, s.storedDrafts(s.user))
	}
	if r := s.press(s.tg, fresh); !strings.Contains(r.text, "✅ Xarajat yozildi") {
		t.Fatalf("the fresh one: %+v", r)
	}
}

// Beyond the user's limit the oldest of the same kind go.
func TestDBDraftLimit(t *testing.T) {
	s, _ := movingFx(t)
	ctx := context.Background()
	data := &DBData{Store: s.st}
	at := clockAt(smartNow)()
	add := func(tok int64, kind string, keep int) bool {
		t.Helper()
		at = at.Add(time.Second)
		ok, err := data.AddDraft(ctx, s.user, DraftRow{HouseholdID: s.hh, Token: tok, Kind: kind, Body: []byte(`{"v":1}`)}, at, at.Add(time.Hour), keep)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	add(storedTokenMin+100, "bank_list", 3)
	for i := range int64(5) {
		if !add(storedTokenMin+9-i, "bank", 3) {
			t.Fatal("not added")
		}
	}
	for tok, want := range map[int64]bool{9: false, 8: false, 7: true, 6: true, 5: true, 100: true} {
		if _, ok, err := data.Draft(ctx, s.user, s.hh, storedTokenMin+tok, at); ok != want || err != nil {
			t.Errorf("draft %d: open=%v (%v), want %v", tok, ok, err, want)
		}
	}
	// A taken token is refused and changes nothing.
	if add(storedTokenMin+7, "bank", 3) || s.storedDrafts(s.user) != 4 {
		t.Fatal("a taken token was used")
	}
}

// A draft is its user's alone: not another member's, not the household
// owner's, not another household's — in the bot and in the database.
func TestDBDraftIsolation(t *testing.T) {
	s, _ := movingFx(t)
	ctx := context.Background()
	other := newDBFx(t, s.bot.money.Now)
	adultTg, adult, adultMember := s.addMember("adult", "Ali")
	_, viewer, _ := s.addMember("viewer", "Vali")
	_, child, _ := s.addMember("child", "Bola")

	save := s.say(adultTg, bankKorzinka, true).data("ss:")[0]
	tok := parseDraftToken(t, save)
	data := &DBData{Store: s.st}
	now := s.bot.money.Now()
	for name, user := range map[string]int64{"owner": s.user, "viewer": viewer, "child": child, "stranger": other.user} {
		if _, ok, err := data.Draft(ctx, user, s.hh, tok, now); ok || err != nil {
			t.Errorf("%s reads the draft: %v %v", name, ok, err)
		}
		if ok, err := data.SaveDraft(ctx, user, DraftRow{HouseholdID: s.hh, Token: tok, Body: []byte(`{"v":1}`)}, now); ok || err != nil {
			t.Errorf("%s changes the draft: %v %v", name, ok, err)
		}
		if err := data.DropDraft(ctx, user, tok); err != nil {
			t.Error(err)
		}
		if err := s.st.WithUser(ctx, user, func(tx *store.Tx) error {
			var n int64
			if err := tx.Raw.QueryRow(ctx, "SELECT count(*) FROM bot_drafts").Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("%s sees %d drafts", name, n)
			}
			// Deleting without naming a user reaches nobody's.
			_, err := tx.Raw.Exec(ctx, "DELETE FROM bot_drafts")
			return err
		}); err != nil {
			t.Error(err)
		}
	}
	if s.storedDrafts(adult) != 1 {
		t.Fatal("the draft was deleted by someone else")
	}
	// The owner pressing the member's button writes nothing.
	if r := s.press(s.tg, save); r.text != T("uz", msgDraftGone) || s.count("") != 0 {
		t.Fatalf("the owner's press: %+v", r)
	}
	// The same token in another household is not this draft.
	if _, ok, err := data.Draft(ctx, adult, other.hh, tok, now); ok || err != nil {
		t.Fatalf("another household: %v %v", ok, err)
	}

	// Nobody stores a draft for another user, in a foreign household or as a
	// viewer; a child does, for itself.
	insert := func(as, user, hh int64) error {
		return s.st.WithUser(ctx, as, func(tx *store.Tx) error {
			_, err := tx.Raw.Exec(ctx, `INSERT INTO bot_drafts (user_id, token, household_id, kind, body, created_at, expires_at)
				VALUES ($1, 500000001, $2, 'bank', '{"v":1}', now(), now() + interval '1 day')`, user, hh)
			return err
		})
	}
	if insert(s.user, adult, s.hh) == nil {
		t.Error("stored for another user")
	}
	if insert(s.user, s.user, other.hh) == nil {
		t.Error("stored in a foreign household")
	}
	if insert(viewer, viewer, s.hh) == nil {
		t.Error("a viewer stored a draft")
	}
	if err := insert(child, child, s.hh); err != nil {
		t.Errorf("a child: %v", err)
	}
	// Whose, where and until when never change.
	for _, set := range []string{"user_id = user_id", "household_id = household_id", "expires_at = expires_at"} {
		if err := s.st.WithUser(ctx, adult, func(tx *store.Tx) error {
			_, err := tx.Raw.Exec(ctx, "UPDATE bot_drafts SET "+set)
			return err
		}); err == nil {
			t.Errorf("UPDATE SET %s allowed", set)
		}
	}

	// Once the member left, their button is gone and writes nothing.
	if _, err := s.st.Pool.Exec(ctx, "UPDATE memberships SET left_at = now() WHERE id = $1", adultMember); err != nil {
		t.Fatal(err)
	}
	if r := s.press(adultTg, save); r.text != T("uz", msgDraftGone) || s.count("") != 0 {
		t.Fatalf("after leaving: %+v", r)
	}
}

// Secrets, receipts, typed lines and balance lists never reach the table.
func TestDBOnlyBankDraftsStored(t *testing.T) {
	s := newSmartFx(t)
	for _, text := range []string{
		"/sirli 200 ming sovgʻa",
		"150 ming bozor\n20 ming taksi",
		"🔷 HUMOCARD BANK *1234\n💵 981'600.00 UZS",
		"https://ofd.soliq.uz/check?t=UZ210317213324&r=1021&c=20261115143200&s=123456789012",
	} {
		if m := s.say(s.tg, text, false); len(m.buttons) == 0 {
			t.Fatalf("%q opened no draft: %+v", text, m)
		}
		if n := s.storedDrafts(s.user); n != 0 {
			t.Fatalf("%q was stored", text)
		}
	}
}

// failingDrafts is a database that does not answer.
type failingDrafts struct{ DraftStore }

var errNoDatabase = errors.New("no database")

func (failingDrafts) AddDraft(context.Context, int64, DraftRow, time.Time, time.Time, int) (bool, error) {
	return false, errNoDatabase
}
func (failingDrafts) Draft(context.Context, int64, int64, int64, time.Time) (DraftRow, bool, error) {
	return DraftRow{}, false, errNoDatabase
}
func (failingDrafts) SaveDraft(context.Context, int64, DraftRow, time.Time) (bool, error) {
	return false, errNoDatabase
}
func (failingDrafts) DropDraft(context.Context, int64, int64) error { return errNoDatabase }
func (failingDrafts) HalfDrafts(context.Context, int64, int64, storedBank, time.Time) ([]DraftRow, error) {
	return nil, errNoDatabase
}

// halfDrafts reads drafts but cannot write them.
type halfDrafts struct {
	failingDrafts
	from DraftStore
}

func (h halfDrafts) Draft(ctx context.Context, u, hh, tok int64, now time.Time) (DraftRow, bool, error) {
	return h.from.Draft(ctx, u, hh, tok, now)
}
func (h halfDrafts) HalfDrafts(ctx context.Context, u, hh int64, b storedBank, now time.Time) ([]DraftRow, error) {
	return h.from.HalfDrafts(ctx, u, hh, b, now)
}

// A database error is never told as "the draft is gone": the buttons stay
// for another try. After the entry is recorded it no longer matters.
func TestDBDraftStoreErrors(t *testing.T) {
	s := newSmartFx(t)
	save := s.say(s.tg, bankKorzinka, true).data("ss:")[0]
	works := s.bot.money.Stored

	s.bot.money.Stored = failingDrafts{}
	if r := s.press(s.tg, save); r.edited || r.toast != T("uz", msgInternalError) || s.count("") != 0 {
		t.Fatalf("unreadable store: %+v", r)
	}
	if m := s.say(s.tg, "Oplata 12 000 UZS\n📍 NON\n💳 HUMOCARD *1234\n15.11.2026 14:55", true); m.text != T("uz", msgInternalError) {
		t.Fatalf("a draft that is not stored: %+v", m)
	}
	s.bot.money.Stored = halfDrafts{from: works}
	if r := s.press(s.tg, "sx:"+strings.TrimPrefix(save, "ss:")); r.edited || r.toast != T("uz", msgInternalError) {
		t.Fatalf("cancel: %+v", r)
	}
	for range 2 {
		r := s.press(s.tg, save)
		mustContain(t, r.text, "✅ Xarajat yozildi")
		if s.count("") != 1 {
			t.Fatalf("%d transactions", s.count(""))
		}
	}
	if l := s.logText(); !strings.Contains(l, "no database") || strings.Contains(l, "KORZINKA") {
		t.Fatalf("log:\n%s", l)
	}
}

// An account archived while the draft waited: its own is asked again, the
// cashback's is left out — both shown before anything is written.
func TestDBDraftAccountsArchivedMeanwhile(t *testing.T) {
	s := newSmartFx(t)
	ctx := context.Background()
	wallet, err := s.svc.CreateAccount(ctx, s.user, s.hh, ledger.AccountCreate{Name: "Keshbek", Type: "ewallet"})
	if err != nil {
		t.Fatal(err)
	}
	at := clockAt("2026-11-15T09:00:00Z")()
	cashback := int64(50_000)
	if ok, err := s.bot.DeliverBankDraft(ctx, s.tg, s.user, s.hh, "uz", ledger.BankDraft{
		Type: ledger.TypeExpense, AmountMinor: 5_000_000, Currency: "UZS", OccurredAt: &at, AccountID: &s.humo,
		CashbackMinor: &cashback, ClientID: "0b6f7c1e-2d3a-4b5c-8d9e-1f2a3b4c5d6e",
	}); err != nil || !ok {
		t.Fatalf("deliver: %v %v", ok, err)
	}
	d := s.sent()[0]
	mustContain(t, d.text, "Keshbek")
	save := d.data("ss:")[0]
	if _, err := s.st.Pool.Exec(ctx, "UPDATE accounts SET archived_at = now() WHERE id = $1", wallet.ID); err != nil {
		t.Fatal(err)
	}
	if r := s.press(s.tg, save); r.toast != T("uz", msgCashbackSkipped) || len(r.data("ss:")) != 1 || s.count("") != 0 {
		t.Fatalf("cashback account archived: %+v", r)
	}
	if _, err := s.st.Pool.Exec(ctx, "UPDATE accounts SET archived_at = now() WHERE id = $1", s.humo); err != nil {
		t.Fatal(err)
	}
	r := s.press(s.tg, save)
	if r.toast != T("uz", msgDraftChooseFirst) || len(r.data("ss:")) != 0 || s.count("") != 0 {
		t.Fatalf("account archived: %+v", r)
	}
	s.press(s.tg, r.data("sb:")[0])
	mustContain(t, s.press(s.tg, save).text, "✅ Xarajat yozildi", "👛 Naqd pul")
	if s.count("") != 1 {
		t.Fatalf("%d transactions", s.count(""))
	}
}
