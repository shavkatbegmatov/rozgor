package bot

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
)

// env is one Telegram user who owns one household with an own cash account
// and a shared card.
type env struct {
	t      *testing.T
	w      *world
	m      *Money
	tg     int64
	user   int64
	hh     int64
	member int64
	cash   int64
	card   int64
	msg    int
}

func newEnv(t *testing.T) *env {
	w := newWorld()
	e := &env{t: t, w: w, tg: 500}
	e.m = &Money{Data: fakeData{w}, Ledger: fakeLedger{w}, Now: func() time.Time { return w.now }, AppURL: "https://rozgor.example"}
	e.user = w.user(e.tg)
	e.hh = w.household("Bizning uy")
	e.member = w.join(e.user, e.hh, "Bizning uy", "owner")
	e.cash = w.account(e.hh, &e.member, "Naqd pul", "cash", "UZS")
	e.card = w.account(e.hh, nil, "Humo", "card", "UZS")
	return e
}

func (e *env) incoming(text string) Incoming {
	e.msg++
	return Incoming{ChatID: e.tg, ChatType: "private", MessageID: e.msg, From: auth.TelegramUser{ID: e.tg, FirstName: "A"}, Text: text}
}

func (e *env) send(text string) reply {
	e.t.Helper()
	r, ok, err := e.m.Message(context.Background(), e.incoming(text))
	if err != nil || !ok {
		e.t.Fatalf("%q: ok=%v err=%v", text, ok, err)
	}
	return r
}

func (e *env) press(data string) callbackResult {
	e.t.Helper()
	res, ok, err := e.m.Callback(context.Background(), Callback{From: auth.TelegramUser{ID: e.tg}, Data: data})
	if err != nil || !ok {
		e.t.Fatalf("%q: ok=%v err=%v", data, ok, err)
	}
	return res
}

// last returns the only transaction of the household.
func (e *env) last() *ledger.Transaction {
	e.t.Helper()
	if n := len(e.w.txs[e.hh]); n != 1 {
		e.t.Fatalf("household has %d transactions, want 1", n)
	}
	return e.w.onlyTx(e.hh)
}

func buttons(r reply) []string {
	var out []string
	if r.Markup == nil {
		return nil
	}
	for _, row := range r.Markup.InlineKeyboard {
		for _, b := range row {
			out = append(out, b.Text+"|"+b.CallbackData)
		}
	}
	return out
}

func hasButton(r reply, data string) bool {
	for _, b := range buttons(r) {
		if strings.HasSuffix(b, "|"+data) {
			return true
		}
	}
	return false
}

func mustContain(t *testing.T, s string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(s, w) {
			t.Fatalf("missing %q in:\n%s", w, s)
		}
	}
}

func ref(hh, tx int64) string { return strconv.FormatInt(hh, 10) + ":" + strconv.FormatInt(tx, 10) }

func TestRecordExpense(t *testing.T) {
	e := newEnv(t)
	r := e.send("150 ming bozor naqd")
	tx := e.last()
	if tx.AmountMinor != 15_000_000 || tx.Currency != "UZS" || tx.Account() != e.cash ||
		*tx.CategoryID != e.w.cat(e.hh, "food") || tx.Source != ledger.SourceBot || tx.Note != "bozor" {
		t.Fatalf("recorded %+v", tx)
	}
	if !r.HTML {
		t.Fatal("recorded reply must be HTML")
	}
	mustContain(t, r.Text, "✅ Xarajat yozildi", "<b>150 000 soʻm</b>", "🏷 Oziq-ovqat", "👛 Naqd pul", "📅 bugun", "📝 bozor", "Bugun jami xarajat: 150 000 soʻm")
	if strings.Contains(r.Text, "aniqlanmadi") || strings.Contains(r.Text, "Atigi") {
		t.Fatalf("no fallback or slip notice expected:\n%s", r.Text)
	}
	id := ref(e.hh, tx.ID)
	for _, d := range []string{"tc:" + id + ":0", "ta:" + id, "td:" + id} {
		if !hasButton(r, d) {
			t.Fatalf("missing button %s: %v", d, buttons(r))
		}
	}
	if hasButton(r, "tx:"+id) {
		t.Fatal("no ×1000 button for 150 ming")
	}

	// Running total for today, per currency and kind.
	r = e.send("taksi 25000 karta")
	mustContain(t, r.Text, "🏷 Transport", "👛 Humo", "Bugun jami xarajat: 175 000 soʻm")
	r = e.send("+5 mln oylik")
	mustContain(t, r.Text, "✅ Daromad yozildi", "<b>5 000 000 soʻm</b>", "🏷 Maosh", "Bugun jami daromad: 5 000 000 soʻm")
}

func TestRecordScriptsAndDays(t *testing.T) {
	e := newEnv(t)
	r := e.send("кеча дорихона 85 000")
	tx := e.last()
	loc := location("Asia/Tashkent")
	want := e.w.now.In(loc).AddDate(0, 0, -1)
	if tx.AmountMinor != 8_500_000 || *tx.CategoryID != e.w.cat(e.hh, "health") || !tx.OccurredAt.Equal(want) {
		t.Fatalf("recorded %+v (want occurred %v)", tx, want)
	}
	mustContain(t, r.Text, "📅 kecha", "Sogʻliq va dori")
	// The running total is today's, which excludes yesterday's entry.
	mustContain(t, r.Text, "Bugun jami xarajat: 0 soʻm")

	r = e.send("такси 30 тысяч")
	mustContain(t, r.Text, "🏷 Transport", "<b>30 000 soʻm</b>")
}

func TestHouseholdResolution(t *testing.T) {
	t.Run("stale default is cleared, only household used", func(t *testing.T) {
		e := newEnv(t)
		gone := int64(424242)
		e.w.users[e.tg].DefaultHouseholdID = &gone
		e.send("bozor 20 ming")
		if len(e.w.defaultsSet) != 1 || e.w.defaultsSet[0] != nil {
			t.Fatalf("stale default not cleared: %v", e.w.defaultsSet)
		}
		e.last()
	})
	t.Run("valid default wins", func(t *testing.T) {
		e := newEnv(t)
		hh2 := e.w.household("Dacha")
		m2 := e.w.join(e.user, hh2, "Dacha", "adult")
		e.w.account(hh2, &m2, "Naqd", "cash", "UZS")
		e.w.users[e.tg].DefaultHouseholdID = &hh2
		e.send("bozor 20 ming")
		if len(e.w.txs[hh2]) != 1 || len(e.w.txs[e.hh]) != 0 || len(e.w.defaultsSet) != 0 {
			t.Fatalf("default household not used")
		}
	})
	t.Run("two households, stale default: choose and remember", func(t *testing.T) {
		e := newEnv(t)
		hh2 := e.w.household("Dacha")
		m2 := e.w.join(e.user, hh2, "Dacha", "adult")
		e.w.account(hh2, &m2, "Naqd", "cash", "UZS")
		gone := int64(424242)
		e.w.users[e.tg].DefaultHouseholdID = &gone
		in := e.incoming("bozor 20 ming")
		r, _, err := e.m.Message(context.Background(), in)
		if err != nil || e.w.creates != 0 {
			t.Fatalf("must ask first: %v creates=%d", err, e.w.creates)
		}
		mustContain(t, r.Text, "Qaysi xonadonga yozay?")
		if r.ReplyTo != in.MessageID || !hasButton(r, "hh:"+strconv.FormatInt(hh2, 10)+":"+strconv.Itoa(in.MessageID)) {
			t.Fatalf("choice: %+v %v", r, buttons(r))
		}
		if len(e.w.defaultsSet) != 1 || e.w.defaultsSet[0] != nil {
			t.Fatalf("stale default not cleared: %v", e.w.defaultsSet)
		}
		// The choice is remembered and the original message is recorded.
		res, ok, err := e.m.Callback(context.Background(), Callback{
			From: auth.TelegramUser{ID: e.tg}, Data: "hh:" + strconv.FormatInt(hh2, 10) + ":" + strconv.Itoa(in.MessageID), ReplyTo: &in,
		})
		if err != nil || !ok || res.Edit == nil || res.Send == nil {
			t.Fatalf("choose: %+v %v %v", res, ok, err)
		}
		mustContain(t, res.Edit.Text, "«Dacha» xonadoniga tushadi")
		mustContain(t, res.Send.Text, "✅ Xarajat yozildi")
		if d := e.w.users[e.tg].DefaultHouseholdID; d == nil || *d != hh2 || len(e.w.txs[hh2]) != 1 {
			t.Fatal("choice not remembered or entry not recorded")
		}
		// Next message goes straight there.
		e.send("non 5 ming")
		if len(e.w.txs[hh2]) != 2 {
			t.Fatal("second entry not in the chosen household")
		}
		// A choice of a household the user is not in is refused.
		res = e.press("hh:999999:0")
		if res.Edit == nil || res.Edit.Text != T("uz", msgHouseholdGone) {
			t.Fatalf("foreign household: %+v", res)
		}
	})
	t.Run("no household", func(t *testing.T) {
		e := newEnv(t)
		e.w.members[e.user] = nil
		r := e.send("bozor 20 ming")
		if r.Text != T("uz", msgNoHousehold) || r.Markup == nil || e.w.creates != 0 {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("unknown and blocked users", func(t *testing.T) {
		e := newEnv(t)
		r, _, _ := e.m.Message(context.Background(), Incoming{ChatType: "private", MessageID: 1, From: auth.TelegramUser{ID: 9}, Text: "bozor 20 ming"})
		if r.Text != T("uz", msgUnknownUser) || r.Markup == nil {
			t.Fatalf("%+v", r)
		}
		e.w.users[e.tg].Blocked = true
		if r = e.send("bozor 20 ming"); r.Text != T("uz", msgUserBlocked) || e.w.creates != 0 {
			t.Fatalf("%+v", r)
		}
	})
}

func TestRoleRefusal(t *testing.T) {
	// From 6-bosqich a child records into its own wallet (kids_db_test.go).
	for _, role := range []string{"viewer"} {
		e := newEnv(t)
		e.w.members[e.user][0].Role = role
		r := e.send("bozor 20 ming")
		mustContain(t, r.Text, "«Bizning uy» xonadonida rolingiz — "+roleName("uz", role), "ruxsat bermaydi")
		if e.w.creates != 0 {
			t.Fatalf("%s recorded an entry", role)
		}
		r = e.send("/balans")
		mustContain(t, r.Text, "Balans")
	}
}

func TestCategoryChoice(t *testing.T) {
	e := newEnv(t)
	kids := e.w.cat(e.hh, "kids")
	e.w.aliases[e.hh]["bozor"] = kids
	e.w.aliases[e.hh]["oylik"] = kids // wrong kind for income: ignored
	r := e.send("150 ming Bozor")
	if tx := e.w.onlyTx(e.hh); *tx.CategoryID != kids {
		t.Fatalf("alias must beat the parser: %v", *tx.CategoryID)
	}
	mustContain(t, r.Text, "🏷 Bolalar")
	if e.w.hits[e.hh]["bozor"] != 1 {
		t.Fatal("alias use not counted")
	}
	delete(e.w.txs[e.hh], e.w.onlyTx(e.hh).ID)

	e.send("+5 mln oylik")
	if tx := e.w.onlyTx(e.hh); *tx.CategoryID != e.w.cat(e.hh, "salary") {
		t.Fatal("alias of the wrong kind must be ignored")
	}
	delete(e.w.txs[e.hh], e.w.onlyTx(e.hh).ID)

	// An archived guess falls back to the catch-all, with a visible hint.
	for i := range e.w.cats[e.hh] {
		if *e.w.cats[e.hh][i].SystemKey == "transport" {
			e.w.cats[e.hh][i].Archived = true
		}
	}
	r = e.send("taksi 25 ming")
	tx := e.last()
	if *tx.CategoryID != e.w.cat(e.hh, "other_expense") {
		t.Fatalf("fallback: %v", *tx.CategoryID)
	}
	mustContain(t, r.Text, "🏷 Boshqa xarajatlar — toifa aniqlanmadi, pastdagi tugma bilan tanlang")
	if !hasButton(r, "tc:"+ref(e.hh, tx.ID)+":0") || !strings.Contains(strings.Join(buttons(r), " "), "Toifani tanlash") {
		t.Fatalf("fallback must offer to pick: %v", buttons(r))
	}
	delete(e.w.txs[e.hh], tx.ID)

	r = e.send("qwerty 40 ming")
	mustContain(t, r.Text, "Boshqa xarajatlar — toifa aniqlanmadi")
	delete(e.w.txs[e.hh], e.last().ID)
	r = e.send("+300 ming")
	mustContain(t, r.Text, "Boshqa daromad — toifa aniqlanmadi")
}

func TestPickAccount(t *testing.T) {
	me, other := int64(1), int64(2)
	own := func(id int64, typ, cur string) ledger.Account {
		return ledger.Account{ID: id, Type: typ, Currency: cur, OwnerMemberID: &me}
	}
	shared := func(id int64, typ, cur string) ledger.Account {
		return ledger.Account{ID: id, Type: typ, Currency: cur}
	}
	theirs := ledger.Account{ID: 99, Type: "card", Currency: "UZS", OwnerMemberID: &other}
	archived := own(98, "card", "UZS")
	archived.Archived = true
	noLast := func() (int64, bool) { return 0, false }
	lastIs := func(id int64) func() (int64, bool) { return func() (int64, bool) { return id, true } }
	accs := []ledger.Account{theirs, archived, shared(10, "card", "UZS"), own(11, "cash", "UZS"), own(12, "card", "USD"), shared(13, "cash", "UZS"), own(14, "card", "UZS")}

	cases := []struct {
		name     string
		accs     []ledger.Account
		currency string
		hint     quickentry.AccountHint
		last     func() (int64, bool)
		want     int64
		res      pickResult
	}{
		{"card hint: own UZS card (not the archived one, not theirs, not USD)", accs, "", quickentry.AccountCard, noLast, 14, pickOK},
		{"cash hint: own cash", accs, "", quickentry.AccountCash, noLast, 11, pickOK},
		{"cash hint without own cash: shared cash", []ledger.Account{own(14, "card", "UZS"), shared(13, "cash", "UZS")}, "", quickentry.AccountCash, noLast, 13, pickOK},
		{"hint without match: default rules", []ledger.Account{shared(10, "card", "UZS"), own(14, "card", "UZS")}, "", quickentry.AccountCash, noLast, 14, pickOK},
		{"no hint: last used", accs, "", quickentry.AccountNone, lastIs(13), 13, pickOK},
		{"no hint: last used archived or foreign is skipped", accs, "", quickentry.AccountNone, lastIs(99), 11, pickOK},
		{"no hint: last used in another currency is skipped", accs, "", quickentry.AccountNone, lastIs(12), 11, pickOK},
		{"named currency: last used in it counts", append(accs, own(15, "cash", "USD")), "USD", quickentry.AccountNone, lastIs(15), 15, pickOK},
		{"no hint: own first (base currency)", accs, "", quickentry.AccountNone, noLast, 11, pickOK},
		{"no hint, no own: first shared", []ledger.Account{theirs, shared(10, "card", "UZS"), shared(13, "cash", "UZS")}, "", quickentry.AccountNone, noLast, 10, pickOK},
		{"named currency: own USD card", accs, "USD", quickentry.AccountNone, lastIs(11), 12, pickOK},
		{"named currency: none", accs, "EUR", quickentry.AccountNone, noLast, 0, pickNoCurrency},
		{"named currency only on theirs: none", []ledger.Account{theirs, own(11, "cash", "USD")}, "UZS", quickentry.AccountNone, noLast, 0, pickNoCurrency},
		{"no usable account", []ledger.Account{theirs, archived}, "", quickentry.AccountNone, noLast, 0, pickNone},
		{"only a foreign-currency card: still used", []ledger.Account{own(12, "card", "USD")}, "", quickentry.AccountCard, noLast, 12, pickOK},
	}
	for _, c := range cases {
		a, res := pickAccount(c.accs, me, "UZS", c.currency, c.hint, c.last)
		if res != c.res || (res == pickOK && a.ID != c.want) {
			t.Errorf("%s: got %d/%v, want %d/%v", c.name, a.ID, res, c.want, c.res)
		}
	}
	// last is consulted only when no hint matched.
	called := false
	pickAccount(accs, me, "UZS", "", quickentry.AccountCard, func() (int64, bool) { called = true; return 0, false })
	if called {
		t.Fatal("last-used lookup must not run when the hint matched")
	}
}

func TestCurrencyWithoutAccount(t *testing.T) {
	e := newEnv(t)
	r := e.send("100$ sovgʻa")
	mustContain(t, r.Text, "«Bizning uy» xonadonida sizniki yoki umumiy USD hisobi yoʻq", "hech narsa yozilmadi")
	if e.w.creates != 0 {
		t.Fatal("recorded without a USD account")
	}
	usd := e.w.account(e.hh, &e.member, "Dollar", "cash", "USD")
	e.send("100$ sovgʻa")
	if tx := e.last(); tx.Account() != usd || tx.Currency != "USD" || tx.AmountMinor != 10000 {
		t.Fatalf("%+v", tx)
	}
}

func TestLastUsedAccount(t *testing.T) {
	e := newEnv(t)
	e.send("bozor 20 ming karta")
	e.send("non 5 ming") // no hint: the account used last through the bot
	n := 0
	for _, tx := range e.w.txs[e.hh] {
		if tx.Account() != e.card {
			t.Fatalf("entry on %d, want the card %d", tx.Account(), e.card)
		}
		n++
	}
	if n != 2 {
		t.Fatal(n)
	}
}

// A plain amount after a foreign-currency entry stays in the base currency:
// the dollar account used last must not turn "taksi 25000" into dollars.
func TestPlainAmountAfterForeignCurrency(t *testing.T) {
	e := newEnv(t)
	usd := e.w.account(e.hh, &e.member, "Dollar", "cash", "USD")
	e.send("100$ sovgʻa")
	e.send("taksi 25000")
	var taxi *ledger.Transaction
	for _, tx := range e.w.txs[e.hh] {
		if tx.Account() == usd {
			if tx.AmountMinor != 10000 || tx.Currency != "USD" {
				t.Fatalf("dollar entry: %+v", tx)
			}
			continue
		}
		taxi = tx
	}
	if taxi == nil || taxi.Currency != "UZS" || taxi.Account() != e.cash || taxi.AmountMinor != 2_500_000 {
		t.Fatalf("plain amount after a dollar entry: %+v", taxi)
	}
}

// A redelivered message after a correction (×1000) describes the stored
// transaction instead of failing or recording a second one.
func TestRedeliveryAfterCorrection(t *testing.T) {
	e := newEnv(t)
	in := e.incoming("bozor 150")
	if _, _, err := e.m.Message(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	tx := e.last()
	e.press("tx:" + ref(e.hh, tx.ID))
	r, ok, err := e.m.Message(context.Background(), in) // Telegram redelivers the update
	if err != nil || !ok || e.w.creates != 1 || len(e.w.txs[e.hh]) != 1 {
		t.Fatalf("creates=%d ok=%v err=%v", e.w.creates, ok, err)
	}
	mustContain(t, r.Text, "150 000 soʻm")
}

func TestLedgerAmountBoundMatchesParser(t *testing.T) {
	if ledger.MaxAmountMinor != quickentry.MaxAmount {
		t.Fatalf("ledger.MaxAmountMinor %d, quickentry.MaxAmount %d", ledger.MaxAmountMinor, quickentry.MaxAmount)
	}
}

func TestSmallAmount(t *testing.T) {
	e := newEnv(t)
	r := e.send("bozor 150")
	tx := e.last()
	if tx.AmountMinor != 15000 {
		t.Fatalf("must record what was typed: %d", tx.AmountMinor)
	}
	mustContain(t, r.Text, "<b>150 soʻm</b>", "⚠️ Atigi 150 soʻm yozildi. 150 000 soʻm demoqchimidingiz?")
	data := "tx:" + ref(e.hh, tx.ID)
	if !hasButton(r, data) || !strings.Contains(buttons(r)[0], "1000: 150 000 soʻm qilish") {
		t.Fatalf("×1000 button: %v", buttons(r))
	}
	res := e.press(data)
	if tx.AmountMinor != 15_000_000 || res.Toast != "Summa: 150 000 soʻm" || res.Edit == nil {
		t.Fatalf("multiply: %d %+v", tx.AmountMinor, res)
	}
	if hasButton(*res.Edit, data) || strings.Contains(res.Edit.Text, "Atigi") {
		t.Fatal("button must disappear after multiplying")
	}
	// A second press (an old copy of the button) does not multiply again.
	if res = e.press(data); tx.AmountMinor != 15_000_000 || res.Toast != T("uz", msgAlreadyMultiplied) {
		t.Fatalf("second press: %d %+v", tx.AmountMinor, res)
	}

	for _, text := range []string{"0.5 ming bozor", "150 ming bozor", "bozor 150,50", "5$ sovgʻa"} {
		e := newEnv(t)
		e.w.account(e.hh, &e.member, "Dollar", "cash", "USD")
		r := e.send(text)
		if strings.Contains(r.Text, "Atigi") || strings.Contains(strings.Join(buttons(r), " "), "1000") {
			t.Errorf("%q: no slip button expected:\n%s", text, r.Text)
		}
	}
}

func TestParseErrorsRecordNothing(t *testing.T) {
	e := newEnv(t)
	for text, key := range map[string]string{
		"bozor":                       msgNoAmount,
		"100 ming 200 ming":           msgAmbiguousAmount,
		"bozor 0":                     msgInvalidAmount,
		"100-150 bozor":               msgAmbiguousAmount,
		"9999999 mlrd":                msgTooLarge,
		strings.Repeat("bozor ", 300): msgTooLong,
	} {
		r := e.send(text)
		if r.Text != T("uz", key) || !r.HTML {
			t.Errorf("%q: %q, want %s", text, r.Text, key)
		}
	}
	mustContain(t, T("uz", msgNoAmount), "<i>150 ming bozor</i>")
	// Only the sender is read, once per message (the language to answer in).
	if e.w.creates != 0 || e.w.dataCalls != 0 || e.w.ledgerCalls != 0 || e.w.userCalls > 6 {
		t.Fatalf("parse errors must not touch storage: %d %d %d %d", e.w.creates, e.w.dataCalls, e.w.ledgerCalls, e.w.userCalls)
	}
}

func TestRedeliveryIsIdempotent(t *testing.T) {
	e := newEnv(t)
	in := e.incoming("150 ming bozor")
	r1, _, err1 := e.m.Message(context.Background(), in)
	r2, _, err2 := e.m.Message(context.Background(), in) // Telegram redelivers the same update
	if err1 != nil || err2 != nil || e.w.creates != 1 || len(e.w.txs[e.hh]) != 1 {
		t.Fatalf("creates=%d %v %v", e.w.creates, err1, err2)
	}
	if r1.Text != r2.Text {
		t.Fatalf("replies differ:\n%s\n---\n%s", r1.Text, r2.Text)
	}
	if clientID(1, 2) != clientID(1, 2) || clientID(1, 2) == clientID(1, 3) || clientID(1, 2) == clientID(2, 2) {
		t.Fatal("client id must be deterministic and per chat+message")
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-8[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(clientID(-100123, 7)) {
		t.Fatalf("not a v8 UUID: %s", clientID(-100123, 7))
	}
}

func TestChangeCategoryTeaches(t *testing.T) {
	e := newEnv(t)
	e.send("150 ming bozor")
	tx := e.last()
	id := ref(e.hh, tx.ID)

	res := e.press("tc:" + id + ":0")
	all := strings.Join(buttons(*res.Edit), "\n")
	mustContain(t, all, "✅ Oziq-ovqat|ts:"+id+":", "|tv:"+id)
	if strings.Contains(all, "Maosh") {
		t.Fatal("income categories offered for an expense")
	}
	kids := e.w.cat(e.hh, "kids")
	res = e.press("ts:" + id + ":" + strconv.FormatInt(kids, 10))
	if *tx.CategoryID != kids || e.w.aliases[e.hh]["bozor"] != kids {
		t.Fatalf("category %d, alias %v", *tx.CategoryID, e.w.aliases[e.hh])
	}
	mustContain(t, res.Toast, "«bozor» endi shu toifaga yoziladi")
	mustContain(t, res.Edit.Text, "🏷 Bolalar")

	// Teaching again counts a hit.
	e.press("ts:" + id + ":" + strconv.FormatInt(e.w.cat(e.hh, "food"), 10))
	if e.w.hits[e.hh]["bozor"] != 2 || e.w.aliases[e.hh]["bozor"] != e.w.cat(e.hh, "food") {
		t.Fatalf("re-teach: %v %v", e.w.hits[e.hh], e.w.aliases[e.hh])
	}
	// The next "bozor" uses the taught category.
	e.press("ts:" + id + ":" + strconv.FormatInt(kids, 10))
	delete(e.w.txs[e.hh], tx.ID)
	e.send("bozor 30 ming")
	if *e.last().CategoryID != kids {
		t.Fatal("taught phrase not used")
	}
	delete(e.w.txs[e.hh], e.last().ID)

	// A long note is not taught; a category of the other kind or another
	// household is refused.
	e.send("150 ming bozor va boshqa narsalar uchun")
	tx = e.last()
	id = ref(e.hh, tx.ID)
	before := len(e.w.aliases[e.hh])
	e.press("ts:" + id + ":" + strconv.FormatInt(kids, 10))
	if len(e.w.aliases[e.hh]) != before {
		t.Fatal("a four-word note must not be taught")
	}
	for _, cat := range []int64{e.w.cat(e.hh, "salary"), e.w.cat(e.w.household("X"), "food")} {
		res = e.press("ts:" + id + ":" + strconv.FormatInt(cat, 10))
		if res.Toast != T("uz", msgTxNotFound) || *tx.CategoryID != kids {
			t.Fatalf("foreign/mismatched category: %+v", res)
		}
	}
}

func TestCategoryPages(t *testing.T) {
	e := newEnv(t)
	for i := range 15 {
		e.w.cats[e.hh] = append(e.w.cats[e.hh], ledger.Category{ID: e.w.id(), Kind: "expense", Name: "T" + strconv.Itoa(i)})
	}
	e.send("150 ming bozor")
	id := ref(e.hh, e.last().ID)
	p0 := e.press("tc:" + id + ":0").Edit
	mustContain(t, p0.Text, "(1/3)")
	if !hasButton(*p0, "tc:"+id+":1") || hasButton(*p0, "tc:"+id+":-1") {
		t.Fatalf("page 0 nav: %v", buttons(*p0))
	}
	p2 := e.press("tc:" + id + ":2").Edit
	if !hasButton(*p2, "tc:"+id+":1") || hasButton(*p2, "tc:"+id+":3") || !hasButton(*p2, "tv:"+id) {
		t.Fatalf("last page nav: %v", buttons(*p2))
	}
	if p := e.press("tc:" + id + ":50").Edit; !strings.Contains(p.Text, "(3/3)") {
		t.Fatal("page beyond the end must clamp")
	}
	for _, b := range buttons(*p0) {
		if data := b[strings.Index(b, "|")+1:]; len(data) > maxCallbackData {
			t.Fatalf("callback data too long: %s", data)
		}
	}
}

func TestChangeAccount(t *testing.T) {
	e := newEnv(t)
	usd := e.w.account(e.hh, &e.member, "Dollar", "cash", "USD")
	other := e.w.join(e.w.user(777), e.hh, "Bizning uy", "adult")
	theirs := e.w.account(e.hh, &other, "Ularniki", "cash", "UZS")
	e.send("150 ming bozor naqd")
	tx := e.last()
	id := ref(e.hh, tx.ID)
	res := e.press("ta:" + id)
	all := strings.Join(buttons(*res.Edit), "\n")
	mustContain(t, all, "✅ Naqd pul|tb:"+id+":"+strconv.FormatInt(e.cash, 10), "Humo|tb:"+id+":"+strconv.FormatInt(e.card, 10))
	if strings.Contains(all, "Dollar") || strings.Contains(all, "Ularniki") {
		t.Fatalf("other currency or another member's account offered: %s", all)
	}
	res = e.press("tb:" + id + ":" + strconv.FormatInt(e.card, 10))
	if tx.Account() != e.card || res.Toast != "Hisob: Humo" {
		t.Fatalf("%+v %d", res, tx.Account())
	}
	mustContain(t, res.Edit.Text, "👛 Humo")
	for _, acc := range []int64{usd, theirs, 123456} {
		if res = e.press("tb:" + id + ":" + strconv.FormatInt(acc, 10)); tx.Account() != e.card || res.Toast != T("uz", msgStaleButton) {
			t.Fatalf("account %d accepted: %+v", acc, res)
		}
	}
}

func TestDeleteNeedsConfirmation(t *testing.T) {
	e := newEnv(t)
	e.send("150 ming bozor")
	tx := e.last()
	id := ref(e.hh, tx.ID)
	res := e.press("td:" + id)
	if len(e.w.txs[e.hh]) != 1 {
		t.Fatal("deleted before confirmation")
	}
	mustContain(t, res.Edit.Text, "Shu yozuv oʻchirilsinmi?", "<b>150 000 soʻm</b> · Oziq-ovqat · Naqd pul")
	if !hasButton(*res.Edit, "ty:"+id) || !hasButton(*res.Edit, "tv:"+id) {
		t.Fatalf("confirm buttons: %v", buttons(*res.Edit))
	}
	// "Yoʻq" goes back to the view.
	if v := e.press("tv:" + id).Edit; !strings.Contains(v.Text, "Xarajat yozildi") {
		t.Fatalf("back: %+v", v)
	}
	res = e.press("ty:" + id)
	if len(e.w.txs[e.hh]) != 0 {
		t.Fatal("not deleted")
	}
	mustContain(t, res.Edit.Text, "🗑 Yozuv oʻchirildi: 150 000 soʻm · Oziq-ovqat.")
	if res.Edit.Markup != nil {
		t.Fatal("deleted message must have no buttons")
	}
	// Every button of a deleted transaction answers calmly.
	for _, d := range []string{"ty:" + id, "td:" + id, "tc:" + id + ":0", "ta:" + id, "tx:" + id, "tv:" + id,
		"ts:" + id + ":" + strconv.FormatInt(e.w.cat(e.hh, "kids"), 10)} {
		res = e.press(d)
		if res.Toast != T("uz", msgTxNotFound) || res.Edit == nil || res.Edit.Text != T("uz", msgTxNotFound) {
			t.Errorf("%s: %+v", d, res)
		}
	}
}

func TestCallbackOtherHousehold(t *testing.T) {
	e := newEnv(t)
	hh2 := e.w.household("Begona")
	owner := e.w.user(888)
	m2 := e.w.join(owner, hh2, "Begona", "owner")
	e.w.account(hh2, &m2, "Naqd", "cash", "UZS")
	(&env{t: t, w: e.w, m: e.m, tg: 888, user: owner, hh: hh2}).send("150 ming bozor")
	foreign := e.w.onlyTx(hh2)
	for _, d := range []string{
		"ty:" + ref(hh2, foreign.ID), "tx:" + ref(hh2, foreign.ID),
		"ts:" + ref(hh2, foreign.ID) + ":" + strconv.FormatInt(e.w.cat(hh2, "kids"), 10),
		"ty:" + ref(e.hh, foreign.ID), // the right household id of mine, their transaction id
	} {
		if res := e.press(d); res.Toast != T("uz", msgTxNotFound) {
			t.Errorf("%s: %+v", d, res)
		}
	}
	if len(e.w.txs[hh2]) != 1 || *foreign.CategoryID != e.w.cat(hh2, "food") {
		t.Fatal("another household's transaction changed")
	}
}

func TestParseAction(t *testing.T) {
	good := map[string]action{
		"hh:5:0":   {op: "hh", hh: 5},
		"hh:5:77":  {op: "hh", hh: 5, id: 77},
		"tv:1:2":   {op: "tv", hh: 1, id: 2},
		"tc:1:2:3": {op: "tc", hh: 1, id: 2, arg: 3},
		"ts:1:2:3": {op: "ts", hh: 1, id: 2, arg: 3},
		"tb:1:2:3": {op: "tb", hh: 1, id: 2, arg: 3},
		"ty:1:2":   {op: "ty", hh: 1, id: 2},
		"tx:1:2":   {op: "tx", hh: 1, id: 2},
		"tc:1:2:0": {op: "tc", hh: 1, id: 2},
		"td:9223372036854775807:9223372036854775807": {op: "td", hh: 1<<63 - 1, id: 1<<63 - 1},
	}
	for data, want := range good {
		a, known, valid := parseAction(data)
		if !known || !valid || a != want {
			t.Errorf("%q: %+v %v %v", data, a, known, valid)
		}
	}
	bad := []string{
		"tc:1:2", "tc:1:2:3:4", "tv:1", "tv:", "tv:1:", "tv::2", "tv:1:x", "tv:1:2x", "tv:-1:2", "tv:+1:2",
		"tv:0:2", "tv:1:0", "ts:1:2:0", "tb:1:2:-3", "tc:1:2:100", "tv: 1:2", "tv:1:2 ", "tv:1:9223372036854775808",
		"tv:1:00000000000000000001", "hh:0:0", "hh:1:-1", "hh:1:2147483648", "tv:1:2\n", "tv:１:2",
		"ts:" + strings.Repeat("1", 19) + ":" + strings.Repeat("1", 19) + ":" + strings.Repeat("1", 22),
	}
	for _, data := range bad {
		if _, known, valid := parseAction(data); !known || valid {
			t.Errorf("%q: known=%v valid=%v, want known invalid", data, known, valid)
		}
	}
	for _, data := range []string{"", "lp:abc:12", "lc:abc", "ja:tok", "jc:tok", "xx:1:2", "tv", "TV:1:2"} {
		if _, known, _ := parseAction(data); known {
			t.Errorf("%q must not be a ledger button", data)
		}
	}
	// The longest data the bot emits fits Telegram's limit.
	if n := len(cbData(cbSetCat, 1<<63-1, 1<<63-1, 1<<63-1)); n > maxCallbackData {
		t.Fatalf("longest callback data is %d bytes", n)
	}

	// Malformed data with a ledger prefix: a calm notice, no storage access.
	e := newEnv(t)
	for _, data := range bad {
		res := e.press(data)
		if res.Toast != T("uz", msgStaleButton) || res.Edit != nil {
			t.Errorf("%q: %+v", data, res)
		}
	}
	if e.w.dataCalls != 0 || e.w.ledgerCalls != 0 {
		t.Fatal("malformed callbacks must not reach storage")
	}
	if _, ok, _ := e.m.Callback(context.Background(), Callback{Data: "lp:abc:12"}); ok {
		t.Fatal("login callback taken by the ledger")
	}
}

func TestGroupChatIgnored(t *testing.T) {
	e := newEnv(t)
	for _, typ := range []string{"group", "supergroup", "channel", ""} {
		in := e.incoming("150 ming bozor")
		in.ChatType = typ
		r, ok, err := e.m.Message(context.Background(), in)
		if ok || err != nil || r.Text != "" {
			t.Fatalf("%s: %+v %v %v", typ, r, ok, err)
		}
	}
	if e.w.dataCalls+e.w.ledgerCalls != 0 {
		t.Fatal("group messages must not reach storage")
	}
	// Non-text messages in private are silent too.
	if _, ok, _ := e.m.Message(context.Background(), e.incoming("  ")); ok {
		t.Fatal("empty text must be silent")
	}
}

func TestRateLimit(t *testing.T) {
	e := newEnv(t)
	clock := e.w.now
	l := NewLimiter(1, 3, 2)
	l.now = func() time.Time { return clock }
	e.m.Limit = l
	for range 3 {
		e.send("bozor 10 ming")
	}
	r := e.send("bozor 10 ming")
	if r.Text != T("uz", msgRateLimited) || e.w.creates != 3 {
		t.Fatalf("%q creates=%d", r.Text, e.w.creates)
	}
	clock = clock.Add(time.Minute) // one token back
	e.send("bozor 10 ming")
	if e.w.creates != 4 {
		t.Fatal("token not refilled")
	}
	// Bounded memory: a third user is refused while two are tracked …
	l = NewLimiter(1, 3, 2)
	l.now = func() time.Time { return clock }
	if !l.Allow(1) || !l.Allow(2) || l.Len() != 2 {
		t.Fatal("setup")
	}
	if l.Allow(3) || l.Len() != 2 {
		t.Fatal("limiter grew past its cap")
	}
	// … and admitted once idle buckets can be swept.
	clock = clock.Add(time.Hour)
	if !l.Allow(3) || l.Len() != 1 {
		t.Fatalf("idle buckets not swept: len=%d", l.Len())
	}
	var nilLimiter *Limiter
	if !nilLimiter.Allow(1) {
		t.Fatal("nil limiter must allow")
	}
}

// The production limits let a person type in a day's receipts in one sitting.
func TestProductionRateLimit(t *testing.T) {
	clock := time.Date(2026, 11, 15, 7, 0, 0, 0, time.UTC)
	l := NewLimiter(entryPerMinute, entryBurst, maxLimitedUsers)
	l.now = func() time.Time { return clock }
	for i := range 40 { // 40 messages at once
		if !l.Allow(1) {
			t.Fatalf("burst refused at %d", i)
		}
	}
	if l.Allow(1) {
		t.Fatal("41st message at once allowed")
	}
	l = NewLimiter(entryPerMinute, entryBurst, maxLimitedUsers)
	l.now = func() time.Time { return clock }
	for i := range 100 { // 100 receipts, one every 2 seconds
		if !l.Allow(2) {
			t.Fatalf("receipt %d refused", i)
		}
		clock = clock.Add(2 * time.Second)
	}
}

func TestHouseholdCommand(t *testing.T) {
	e := newEnv(t)
	r := e.send("/xonadon")
	mustContain(t, r.Text, "Sizda bitta xonadon bor: «Bizning uy»")
	hh2 := e.w.household("Dacha")
	e.w.join(e.user, hh2, "Dacha", "adult")
	e.w.users[e.tg].DefaultHouseholdID = &e.hh
	r = e.send("/xonadon@rozgor_bot")
	mustContain(t, r.Text, "Hozirgi xonadon: «Bizning uy».")
	if !hasButton(r, "hh:"+strconv.FormatInt(hh2, 10)+":0") || !strings.Contains(buttons(r)[0], "✅ Bizning uy") {
		t.Fatalf("%v", buttons(r))
	}
	e.press("hh:" + strconv.FormatInt(hh2, 10) + ":0")
	if d := e.w.users[e.tg].DefaultHouseholdID; d == nil || *d != hh2 {
		t.Fatal("default not switched")
	}
	if r = e.send("/yordam"); !strings.Contains(r.Text, "150 ming bozor naqd") || !r.HTML {
		t.Fatalf("%+v", r)
	}
	if r = e.send("/nimadir"); r.Text != T("uz", msgHelp) {
		t.Fatal("unknown command must show help")
	}
}

func TestReportsWithFakes(t *testing.T) {
	e := newEnv(t)
	e.send("150 ming bozor naqd")
	e.send("taksi 25000 karta")
	e.send("+5 mln oylik")
	r := e.send("/bugun")
	mustContain(t, r.Text, "📅 <b>Bugun, 15-noyabr</b> · «Bizning uy»",
		"➖ 150 000 soʻm · Oziq-ovqat · bozor", "➖ 25 000 soʻm · Transport · taksi", "➕ 5 000 000 soʻm · Maosh · oylik",
		"Xarajat: <b>175 000 soʻm</b>", "Daromad: <b>5 000 000 soʻm</b>")
	if strings.Index(r.Text, "bozor") > strings.Index(r.Text, "taksi") {
		t.Fatal("entries must be in the order they happened")
	}
	r = e.send("/balans")
	mustContain(t, r.Text, "💰 <b>Balans</b> · «Bizning uy»", "<b>Mening hisoblarim</b>\n• Naqd pul: 0 soʻm", "<b>Umumiy hisoblar</b>\n• Humo: 0 soʻm")
	if r := e.send("/oy"); !strings.Contains(r.Text, "📊 <b>Shu oy: 1–15-noyabr</b>") {
		t.Fatalf("%s", r.Text)
	}
}
