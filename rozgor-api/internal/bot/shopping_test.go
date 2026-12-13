package bot

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/shopping"
)

// sendAs is send from another Telegram user (tg) in their private chat.
func (e *env) sendAs(tg int64, text string) reply {
	e.t.Helper()
	e.msg++
	r, ok, err := e.m.Message(context.Background(), Incoming{
		ChatID: tg, ChatType: "private", MessageID: e.msg, From: auth.TelegramUser{ID: tg, FirstName: "B"}, Text: text,
	})
	if err != nil || !ok {
		e.t.Fatalf("%q: ok=%v err=%v", text, ok, err)
	}
	return r
}

// pressAs is press by another Telegram user (tg).
func (e *env) pressAs(tg int64, data string) callbackResult {
	e.t.Helper()
	res, ok, err := e.m.Callback(context.Background(), Callback{From: auth.TelegramUser{ID: tg}, Data: data})
	if err != nil || !ok {
		e.t.Fatalf("%q: ok=%v err=%v", data, ok, err)
	}
	return res
}

// dataWith is the callback data of r's first button whose data starts with prefix.
func dataWith(t *testing.T, r reply, prefix string) string {
	t.Helper()
	for _, b := range buttons(r) {
		if _, data, _ := strings.Cut(b, "|"); strings.HasPrefix(data, prefix) {
			return data
		}
	}
	t.Fatalf("no %q button in %v", prefix, buttons(r))
	return ""
}

func shopData(op string, hh, id int64) string { return cbData(op, hh, id) }

func TestSplitTitles(t *testing.T) {
	for in, want := range map[string][]string{
		"":                                nil,
		"  ":                              nil,
		"non":                             {"non"},
		"non, sut; tuxum\nchoy\r\nshakar": {"non", "sut", "tuxum", "choy", "shakar"},
		" , ;non,,  ;":                    {"non"},
		"sut 2,5%, qaymoq":                {"sut 2,5%", "qaymoq"},
		"1,5 kg goʻsht, 2, 3 ta limon":    {"1,5 kg goʻsht", "2", "3 ta limon"},
		"olma,nok":                        {"olma", "nok"},
		"5,":                              {"5"},
	} {
		if got := splitTitles(in); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestShoppingCallbackData(t *testing.T) {
	for _, op := range []string{cbShopBuy, cbShopUnbuy, cbShopRefresh, cbShopRecord, cbShopClear, cbShopClearOK} {
		data := cbData(op, math.MaxInt64, math.MaxInt64)
		if len(data) > maxCallbackData {
			t.Errorf("%s: %d bytes", op, len(data))
		}
		if a, known, valid := parseAction(data); !known || !valid || a.op != op || a.hh != math.MaxInt64 || a.id != math.MaxInt64 {
			t.Errorf("%s: %+v %v %v", data, a, known, valid)
		}
		for _, bad := range []string{op + ":1", op + ":1:0", op + ":0:1", op + ":1:2:3", op + ":1:x"} {
			if _, known, valid := parseAction(bad); !known || valid {
				t.Errorf("%q: known=%v valid=%v", bad, known, valid)
			}
		}
	}
}

func TestShoppingCommandAndMarks(t *testing.T) {
	e, s := shopEnv(t)
	e.w.name(e.hh, e.member, "Ota")

	r := e.send("/xarid")
	mustContain(t, r.Text, "🛒 <b>Xarid roʻyxati</b> · «Bizning uy»", "Roʻyxat boʻsh.", "<code>/xarid non, sut, tuxum</code>")
	if got := buttons(r); !slices.Equal(got, []string{"🔄|" + shopData(cbShopRefresh, e.hh, 1)}) {
		t.Fatalf("empty list buttons: %v", got)
	}

	r = e.send("/xarid non, sut; tuxum\nchoy, sut 2,5%")
	mustContain(t, r.Text, "➕ Qoʻshildi: non, sut, tuxum, choy, sut 2,5%", "Olish kerak: <b>5</b> · Olindi: <b>0</b>")
	if got := s.titles(e.hh); !slices.Equal(got, []string{"-non", "-sut", "-tuxum", "-choy", "-sut 2,5%"}) {
		t.Fatalf("list: %v", got)
	}
	non := s.id(e.hh, "non")
	if !hasButton(r, shopData(cbShopBuy, e.hh, non)) || slices.ContainsFunc(buttons(r), func(b string) bool {
		return strings.Contains(b, "|"+cbShopRecord+":") || strings.Contains(b, "|"+cbShopClear+":")
	}) {
		t.Fatalf("buttons: %v", buttons(r))
	}
	showText(t, "/xarid", r.Text)

	// A title already on the list (in another case or form) is not added again.
	r = e.send("/xarid NON")
	mustContain(t, r.Text, "➕ Qoʻshildi: non", "Olish kerak: <b>5</b>")

	// A press marks the item bought by the presser; a second press takes it off.
	res := e.press(shopData(cbShopBuy, e.hh, non))
	if res.Toast != "✅ Olindi: non" || res.Edit == nil {
		t.Fatalf("buy: %+v", res)
	}
	mustContain(t, res.Edit.Text, "Olish kerak: <b>4</b> · Olindi: <b>1</b>", "✅ <b>Olindi</b>", "• non — Ota")
	if !hasButton(*res.Edit, shopData(cbShopUnbuy, e.hh, non)) || !hasButton(*res.Edit, shopData(cbShopRecord, e.hh, 1)) ||
		!hasButton(*res.Edit, shopData(cbShopClear, e.hh, 1)) {
		t.Fatalf("bought buttons: %v", buttons(*res.Edit))
	}
	if b := buttons(*res.Edit); !strings.HasPrefix(b[len(b)-5], "⬜ sut 2,5%|") || !strings.HasPrefix(b[len(b)-4], "✅ non|") ||
		!strings.HasPrefix(b[len(b)-3], "🧾 Yozish (1)|") {
		t.Fatalf("order: %v", b)
	}
	showText(t, "/xarid (olindi)", res.Edit.Text)
	res = e.press(shopData(cbShopUnbuy, e.hh, non))
	if res.Toast != "⬜ Yana olinadi: non" || !strings.Contains(res.Edit.Text, "Olindi: <b>0</b>") {
		t.Fatalf("unbuy: %+v", res)
	}
	// An item gone meanwhile: a toast and the list as it is now.
	res = e.press(shopData(cbShopBuy, e.hh, 999_999))
	if res.Toast != T("uz", msgShopItemGone) || res.Edit == nil || !strings.Contains(res.Edit.Text, "Olish kerak: <b>5</b>") {
		t.Fatalf("gone: %+v", res)
	}
	if res = e.press(shopData(cbShopRefresh, e.hh, 1)); res.Toast != "Yangilandi" || res.Edit == nil {
		t.Fatalf("refresh: %+v", res)
	}

	// Titles the service would refuse are explained, nothing is added.
	for text, want := range map[string]string{
		"/xarid " + strings.Repeat("a", 81):  "nomi juda uzun (koʻpi bilan 80 belgi)",
		"/xarid " + strings.Repeat("x,", 51): "koʻpi bilan 50 ta",
	} {
		if r := e.send(text); !strings.Contains(r.Text, want) {
			t.Fatalf("%.20q: %s", text, r.Text)
		}
	}
	if n := len(s.items[e.hh]); n != 5 {
		t.Fatalf("%d items after refusals", n)
	}
	// A full list.
	for i := range shopping.MaxItems - 5 {
		s.items[e.hh] = append(s.items[e.hh], &shopping.Item{ID: e.w.id(), Title: "n" + strconv.FormatInt(i, 10), CreatedAt: e.w.now})
	}
	if r := e.send("/xarid yana bir"); !strings.Contains(r.Text, "koʻpi bilan 200 ta narsa") {
		t.Fatalf("full: %s", r.Text)
	}
}

func TestShoppingRecordFlow(t *testing.T) {
	e, s := shopEnv(t)
	e.send("/xarid non, sut, choy")
	non, sut := s.id(e.hh, "non"), s.id(e.hh, "sut")
	e.press(shopData(cbShopBuy, e.hh, non))
	e.press(shopData(cbShopBuy, e.hh, sut))

	// The count on the button no longer true: nothing asked, the list again.
	res := e.press(shopData(cbShopRecord, e.hh, 3))
	if res.Toast != T("uz", msgShopChanged) || res.Edit == nil || !hasButton(*res.Edit, shopData(cbShopRecord, e.hh, 2)) {
		t.Fatalf("stale count: %+v", res)
	}
	if _, st := e.m.Dialogs.Get(e.tg); st != dialogNone {
		t.Fatal("a question opened for a stale count")
	}

	res = e.press(shopData(cbShopRecord, e.hh, 2))
	if res.Edit == nil {
		t.Fatalf("record: %+v", res)
	}
	mustContain(t, res.Edit.Text, "🧾 <b>Xaridni yozish</b> · «Bizning uy»", "Olingan 2 ta narsa: non, sut", "Hammasiga qancha toʻladingiz?")
	showText(t, "Yozish", res.Edit.Text)
	if r := e.send("non"); !strings.Contains(r.Text, "Savol hali ochiq") {
		t.Fatalf("not an amount: %s", r.Text)
	}
	r := e.send("85 000")
	mustContain(t, r.Text, "🧾 <b>Xarid</b> · «Bizning uy»", "➖ Chiqim: <b>85 000 soʻm</b>", "👛 Naqd pul",
		"🛒 2 ta narsa: non, sut", "🏷 Oziq-ovqat")
	showText(t, "Yozish qoralamasi", r.Text)
	save := dataWith(t, r, cbDraftSave+":")
	if e.w.creates != 0 {
		t.Fatal("recorded before «Saqlash»")
	}
	res = e.press(save)
	if res.Toast != "Saqlandi" || res.Edit == nil || !strings.Contains(res.Edit.Text, "🧾 Xarid yozildi, roʻyxatdan 2 ta narsa olindi.") {
		t.Fatalf("save: %+v", res)
	}
	tx := e.last()
	if tx.AmountMinor != 8_500_000 || *tx.CategoryID != e.w.cat(e.hh, "food") || tx.Account() != e.cash || tx.Source != "bot" ||
		s.notes[tx.ID] != "non, sut" {
		t.Fatalf("transaction: %+v", tx)
	}
	if got := s.titles(e.hh); !slices.Equal(got, []string{"-choy"}) {
		t.Fatalf("list after the purchase: %v", got)
	}
	// A second press shows the expense, records nothing.
	res = e.press(save)
	if res.Toast != T("uz", msgShopAlready) || e.w.creates != 1 {
		t.Fatalf("second save: %+v (%d)", res, e.w.creates)
	}

	// The next purchase: the last one's category, a card typed with the amount,
	// another category picked; «kecha» dates it yesterday.
	e.press(shopData(cbShopBuy, e.hh, s.id(e.hh, "choy")))
	e.press(shopData(cbShopRecord, e.hh, 1))
	r = e.send("kecha 20 ming karta")
	mustContain(t, r.Text, "20 000 soʻm", "👛 Humo", "🏷 Oziq-ovqat", "kecha")
	token := strings.Split(dataWith(t, r, cbDraftSave+":"), ":")[2]
	transport := e.w.cat(e.hh, "transport")
	res = e.press(cbDraftSetCat + ":" + strconv.FormatInt(e.hh, 10) + ":" + token + ":" + strconv.FormatInt(transport, 10))
	if res.Edit == nil || !strings.Contains(res.Edit.Text, "🏷 Transport") {
		t.Fatalf("category: %+v", res)
	}
	e.press(dataWith(t, *res.Edit, cbDraftSave+":"))
	var choy *int64
	for _, tx := range e.w.txs[e.hh] {
		if s.notes[tx.ID] == "choy" {
			choy = tx.CategoryID
			if tx.Account() != e.card || !tx.OccurredAt.Equal(e.w.now.AddDate(0, 0, -1)) {
				t.Fatalf("second purchase: %+v", tx)
			}
		}
	}
	if choy == nil || *choy != transport {
		t.Fatalf("second purchase's category: %v", choy)
	}
}

func TestShoppingRecordChangedMeanwhile(t *testing.T) {
	e, s := shopEnv(t)
	e.send("/xarid non, sut")
	non, sut := s.id(e.hh, "non"), s.id(e.hh, "sut")
	s.buy(e.hh, non, e.member)
	s.buy(e.hh, sut, e.member)
	e.press(shopData(cbShopRecord, e.hh, 2))
	r := e.send("10 000")
	// Someone records "sut" from the app before «Saqlash».
	s.items[e.hh] = slices.DeleteFunc(s.items[e.hh], func(it *shopping.Item) bool { return it.ID == sut })
	res := e.press(dataWith(t, r, cbDraftSave+":"))
	if res.Toast != T("uz", msgShopChanged) || res.Edit == nil || e.w.creates != 0 {
		t.Fatalf("changed: %+v (%d)", res, e.w.creates)
	}
	mustContain(t, res.Edit.Text, "Hech narsa yozilmadi", "Olindi: <b>1</b>")
	// The draft is closed: its buttons are gone.
	if res = e.press(dataWith(t, r, cbDraftSave+":")); res.Toast != T("uz", msgDraftGone) {
		t.Fatalf("closed draft: %+v", res)
	}

	// No category to suggest: the user picks one before «Saqlash» appears.
	for i := range e.w.cats[e.hh] {
		if k := e.w.cats[e.hh][i].SystemKey; k != nil && *k == "food" {
			e.w.cats[e.hh][i].Archived = true
		}
	}
	e.press(shopData(cbShopRecord, e.hh, 1))
	r = e.send("10 000")
	mustContain(t, r.Text, "🏷 Toifa tanlanmagan", "Toifani tanlang")
	if hasButton(r, strings.Replace(dataWith(t, r, cbDraftCats+":"), cbDraftCats, cbDraftSave, 1)) {
		t.Fatal("«Saqlash» without a category")
	}
}

func TestShoppingClear(t *testing.T) {
	e, s := shopEnv(t)
	e.send("/xarid non, sut, choy")
	s.buy(e.hh, s.id(e.hh, "non"), e.member)
	s.buy(e.hh, s.id(e.hh, "sut"), e.member)
	res := e.press(shopData(cbShopClear, e.hh, 2))
	if res.Edit == nil || !hasButton(*res.Edit, shopData(cbShopClearOK, e.hh, 2)) || !hasButton(*res.Edit, shopData(cbShopRefresh, e.hh, 1)) {
		t.Fatalf("ask: %+v", res)
	}
	mustContain(t, res.Edit.Text, "«Bizning uy» roʻyxatidan olingan 2 ta narsani olib tashlaymi?", "non, sut", "Pul yozilmaydi")
	if len(s.items[e.hh]) != 3 {
		t.Fatal("cleared before the confirmation")
	}
	// Bought meanwhile: the count is stale, nothing is cleared.
	s.buy(e.hh, s.id(e.hh, "choy"), e.member)
	if res = e.press(shopData(cbShopClearOK, e.hh, 2)); res.Toast != T("uz", msgShopChanged) || len(s.items[e.hh]) != 3 {
		t.Fatalf("stale clear: %+v", res)
	}
	res = e.press(shopData(cbShopClearOK, e.hh, 3))
	if res.Toast != "🧹 Olib tashlandi: 3 ta" || len(s.items[e.hh]) != 0 || e.w.creates != 0 {
		t.Fatalf("clear: %+v", res)
	}
	// Taken off between the list and the press (the service says so): the list again.
	e.send("/xarid olma")
	s.buy(e.hh, s.id(e.hh, "olma"), e.member)
	s.hook = func(op string, hh int64, ids []int64) { s.items[hh] = nil }
	if res = e.press(shopData(cbShopClearOK, e.hh, 1)); res.Toast != T("uz", msgShopChanged) || res.Edit == nil {
		t.Fatalf("race: %+v", res)
	}
}

func TestShoppingRoles(t *testing.T) {
	e, s := shopEnv(t)
	e.send("/xarid non")
	non := s.id(e.hh, "non")
	s.buy(e.hh, non, e.member)

	e.another(9301, e.hh, "viewer")
	r := e.sendAs(9301, "/xarid")
	mustContain(t, r.Text, "• non — ")
	if hasButton(r, shopData(cbShopRecord, e.hh, 1)) || hasButton(r, shopData(cbShopClear, e.hh, 1)) {
		t.Fatalf("viewer's actions: %v", buttons(r))
	}
	if r = e.sendAs(9301, "/xarid sut"); !strings.Contains(r.Text, "rolingiz — kuzatuvchi") {
		t.Fatalf("viewer adds: %s", r.Text)
	}
	for _, data := range []string{shopData(cbShopUnbuy, e.hh, non), shopData(cbShopRecord, e.hh, 1), shopData(cbShopClearOK, e.hh, 1)} {
		if res := e.pressAs(9301, data); res.Toast != T("uz", msgForbiddenShort) {
			t.Fatalf("viewer %s: %+v", data, res)
		}
	}

	e.another(9302, e.hh, "proxy")
	if r = e.sendAs(9302, "/xarid sut"); !strings.Contains(r.Text, "➕ Qoʻshildi: sut") || !hasButton(r, shopData(cbShopRecord, e.hh, 1)) {
		t.Fatalf("proxy: %s %v", r.Text, buttons(r))
	}

	e.another(9303, e.hh, "child")
	for _, text := range []string{"/xarid", "/xarid konfet", "/shopping"} {
		if r = e.sendAs(9303, text); r.Text != T("uz", msgChildNotForYou) {
			t.Fatalf("child %q: %s", text, r.Text)
		}
	}
	if res := e.pressAs(9303, shopData(cbShopBuy, e.hh, s.id(e.hh, "sut"))); res.Toast != T("uz", msgForbiddenShort) {
		t.Fatalf("child press: %+v", res)
	}

	// Another household's list: not a member, nothing read or changed.
	other := e.w.household("Boshqa")
	e.w.join(e.user, other, "Boshqa", "owner")
	stranger := e.w.user(9304)
	e.w.join(stranger, e.w.household("Uchinchi"), "Uchinchi", "owner")
	if res := e.pressAs(9304, shopData(cbShopBuy, e.hh, non)); res.Toast != T("uz", msgHouseholdGone) {
		t.Fatalf("stranger: %+v", res)
	}
	if it := s.find(e.hh, non); it == nil || *it.BoughtBy != e.member {
		t.Fatal("a stranger changed the list")
	}
}

func TestShoppingGroup(t *testing.T) {
	e, s := shopEnv(t)
	e.m.Planning, e.m.Rates = fakePlanning{e.w}, fakeRates{e.w}
	pw := e.w.plan()
	pw.chatOf[testGroup], pw.hhChat[e.hh] = e.hh, testGroup
	e.w.name(e.hh, e.member, "Ota")
	e.another(9401, e.hh, "viewer")
	e.another(9402, e.hh, "child")
	stranger := e.w.user(9403)
	strangerHH := e.w.household("Boshqa")
	e.w.join(stranger, strangerHH, "Boshqa", "owner")

	r, ok := e.group(e.tg, "/xarid@rozgor_bot non\nsut")
	if !ok {
		t.Fatal("silent")
	}
	mustContain(t, r.Text, "➕ Qoʻshildi: non, sut", "shaxsiy chatda yoziladi: /xarid")
	non := s.id(e.hh, "non")
	want := []string{"⬜ non|" + shopData(cbShopBuy, e.hh, non), "⬜ sut|" + shopData(cbShopBuy, e.hh, s.id(e.hh, "sut")), "🔄|" + shopData(cbShopRefresh, e.hh, 1)}
	if got := buttons(r); !slices.Equal(got, want) {
		t.Fatalf("group buttons: %v", got)
	}
	showText(t, "guruh /xarid", r.Text)

	// Only members of the linked household who read the ledger get an answer.
	for _, c := range []struct {
		tg   int64
		text string
	}{{9402, "/xarid"}, {9403, "/xarid"}, {9499, "/xarid"}, {9401, "/xarid@other_bot"}} {
		if r, ok := e.group(c.tg, c.text); ok {
			t.Fatalf("%d %q: %+v", c.tg, c.text, r)
		}
	}
	if r, ok = e.group(9401, "/xarid"); !ok || !hasButton(r, shopData(cbShopBuy, e.hh, non)) {
		t.Fatalf("viewer: %v %+v", ok, r)
	}
	if r, _ = e.group(9401, "/xarid choy"); !strings.Contains(r.Text, "rolingiz — kuzatuvchi") || len(s.items[e.hh]) != 2 {
		t.Fatalf("viewer adds: %+v", r)
	}

	// A mark from the group, by the presser.
	res := e.groupPress(e.tg, shopData(cbShopBuy, e.hh, non))
	if res.Toast != "✅ Olindi: non" || res.Edit == nil || !hasButton(*res.Edit, shopData(cbShopUnbuy, e.hh, non)) {
		t.Fatalf("group mark: %+v", res)
	}
	mustContain(t, res.Edit.Text, "• non — Ota", "shaxsiy chatda")
	if hasButton(*res.Edit, shopData(cbShopRecord, e.hh, 1)) || hasButton(*res.Edit, shopData(cbShopClear, e.hh, 1)) {
		t.Fatalf("group actions: %v", buttons(*res.Edit))
	}
	for _, c := range []struct {
		tg    int64
		data  string
		toast string
	}{
		{9401, shopData(cbShopUnbuy, e.hh, non), T("uz", msgForbiddenShort)},     // a viewer
		{9402, shopData(cbShopUnbuy, e.hh, non), T("uz", msgForbiddenShort)},     // a child
		{9403, shopData(cbShopUnbuy, e.hh, non), T("uz", msgShopGroupNotMember)}, // another household's owner
		{9499, shopData(cbShopUnbuy, e.hh, non), T("uz", msgShopGroupNotMember)}, // nobody
		{e.tg, shopData(cbShopRecord, e.hh, 1), T("uz", msgStaleButton)},         // never drawn in a group
		{e.tg, shopData(cbShopClearOK, e.hh, 1), T("uz", msgStaleButton)},
		{e.tg, cbShopUnbuy + ":" + strconv.FormatInt(e.hh, 10) + ":0", T("uz", msgStaleButton)},
		{9403, shopData(cbShopBuy, strangerHH, 1), T("uz", msgStaleButton)}, // a household the group is not linked to
	} {
		if res := e.groupPress(c.tg, c.data); res.Toast != c.toast || res.Edit != nil {
			t.Fatalf("%d %s: %+v", c.tg, c.data, res)
		}
	}
	if it := s.find(e.hh, non); it == nil || !it.Bought() {
		t.Fatal("a refused press changed the item")
	}
	// The group linked to another household since: the old buttons are stale.
	pw.chatOf[testGroup] = strangerHH
	if res := e.groupPress(e.tg, shopData(cbShopUnbuy, e.hh, non)); res.Toast != T("uz", msgStaleButton) || !s.find(e.hh, non).Bought() {
		t.Fatalf("relinked: %+v", res)
	}
	if e.w.creates != 0 {
		t.Fatal("a group recorded a transaction")
	}
}

// The list fits one message and the keyboard Telegram's bounds however long
// the list, its titles and the names are.
func TestShoppingListFits(t *testing.T) {
	m := Membership{HouseholdID: math.MaxInt64, HouseholdName: strings.Repeat("🏠", 60)}
	names := map[int64]string{}
	var items []shopping.Item
	at := time.Date(2026, 11, 15, 7, 0, 0, 0, time.UTC)
	for i := range int(shopping.MaxItems) {
		id := int64(math.MaxInt64 - i)
		by := int64(i)
		names[by] = strings.Repeat("Ѳ", 60) + "&<>"
		it := shopping.Item{ID: id, Title: strings.Repeat("🥛", shopping.MaxTitleRunes-3) + "<&>", CreatedAt: at}
		if i%4 != 0 {
			it.BoughtBy, it.BoughtAt = &by, &at
		}
		items = append(items, it)
	}
	for _, locale := range i18n.Locales {
		for _, mode := range []listMode{{group: true}, {write: true, record: true}, {}} {
			r := shoppingReply(locale, m, items, names, mode, T(locale, msgShopAdded, esc(titleList([]string{items[0].Title, items[1].Title}))))
			if n := utf16Len(r.Text); n > maxMessageUnits {
				t.Fatalf("%s %+v: %d units", locale, mode, n)
			}
			if strings.Contains(r.Text, "<&>") {
				t.Fatal("a title not escaped")
			}
			total := 0
			for _, row := range r.Markup.InlineKeyboard {
				for _, b := range row {
					total++
					if len(b.CallbackData) > maxCallbackData || utf8.RuneCountInString(b.Text) > shopButtonRunes+2 {
						t.Fatalf("button %q %q", b.Text, b.CallbackData)
					}
				}
			}
			if total > 100 || total < shopButtons+1 {
				t.Fatalf("%s %+v: %d buttons", locale, mode, total)
			}
			if !strings.Contains(r.Text, T(locale, msgShopMoreInApp, int(shopping.MaxItems)-shopButtons)) {
				t.Fatalf("%s: the hidden items are not counted:\n%s", locale, r.Text)
			}
		}
	}
}

// A refused add names the bound it hit: the list's size, the title's length.
func TestShoppingLimitErrorText(t *testing.T) {
	rep, err := shoppingAddFailure("uz", &access.LimitError{Kind: "shopping_items", Max: 200})
	if err != nil || !strings.Contains(rep.Text, "koʻpi bilan 200 ta") {
		t.Fatalf("%+v %v", rep, err)
	}
	if rep, err = shoppingAddFailure("ru", &access.ValidationError{Fields: map[string]string{"titles.0": "invalid"}}); err != nil ||
		!strings.Contains(rep.Text, "80") {
		t.Fatalf("%+v %v", rep, err)
	}
}
