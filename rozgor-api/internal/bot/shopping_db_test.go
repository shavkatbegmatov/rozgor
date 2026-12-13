package bot

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/shopping"
)

// newShopDBFx is a real household with a bot that has the shopping list (on
// the real service), drafts, questions and the group link, on one clock.
func newShopDBFx(t *testing.T) (*planDBFx, *shopping.Service) {
	t.Helper()
	pf := newPlanDBFx(t, "2026-11-15T10:00:00Z")
	clock := func() time.Time { return pf.now }
	s := &shopping.Service{Store: pf.st, Ledger: pf.svc, Now: clock}
	pf.m.Shopping, pf.m.Drafts, pf.m.Dialogs = s, NewDrafts(clock), NewDialogs(clock)
	return pf, s
}

// shopItem is the id of the household's item titled title (done or not).
func (pf *planDBFx) shopItem(title string) int64 {
	pf.t.Helper()
	return dbScalar(pf.t, pf.st, "SELECT id FROM shopping_items WHERE household_id = $1 AND title = $2", pf.hh, title)
}

// shopState is "open", "bought by <member>", "done <tx>" or "done" (no transaction).
func (pf *planDBFx) shopState(id int64) string {
	pf.t.Helper()
	var by, tx *int64
	var done bool
	if err := pf.st.Pool.QueryRow(context.Background(),
		"SELECT bought_by, done_at IS NOT NULL, transaction_id FROM shopping_items WHERE id = $1", id).Scan(&by, &done, &tx); err != nil {
		pf.t.Fatal(err)
	}
	switch {
	case done && tx != nil:
		return "done " + id64(*tx)
	case done:
		return "done"
	case by != nil:
		return "bought by " + id64(*by)
	}
	return "open"
}

func (pf *planDBFx) shopMember(role, name string) (tg, member int64) {
	pf.t.Helper()
	tg = dbTgSeq.Add(1)
	user := dbScalar(pf.t, pf.st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, $2) RETURNING id", tg, name)
	member = dbScalar(pf.t, pf.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, $3, $4) RETURNING id",
		pf.hh, user, role, name)
	return tg, member
}

func TestDBShoppingBot(t *testing.T) {
	pf, svc := newShopDBFx(t)
	ctx := context.Background()
	hh, owner := pf.hh, id64(pf.member)

	r := pf.send("/xarid non, sut, tuxum")
	mustContain(t, r.Text, "➕ Qoʻshildi: non, sut, tuxum", "Olish kerak: <b>3</b>")
	non, sut, tuxum := pf.shopItem("non"), pf.shopItem("sut"), pf.shopItem("tuxum")
	pf.press(cbData(cbShopBuy, hh, non))
	res := pf.press(cbData(cbShopBuy, hh, sut))
	mustContain(t, res.Edit.Text, "• non — Ega", "• sut — Ega")
	if pf.shopState(non) != "bought by "+owner || pf.shopState(tuxum) != "open" {
		t.Fatalf("marks: %s %s", pf.shopState(non), pf.shopState(tuxum))
	}

	// «🧾 Yozish»: the amount, the draft, then two presses of «Saqlash» at once.
	if res = pf.press(cbData(cbShopRecord, hh, 2)); res.Edit == nil || !strings.Contains(res.Edit.Text, "Olingan 2 ta narsa: non, sut") {
		t.Fatalf("record: %+v", res)
	}
	r = pf.send("45 000")
	mustContain(t, r.Text, "➖ Chiqim: <b>45 000 soʻm</b>", "🏷 Oziq-ovqat", "🛒 2 ta narsa: non, sut")
	save := dataWith(t, r, cbDraftSave+":")
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Go(func() {
			if _, _, err := pf.m.Callback(ctx, Callback{From: auth.TelegramUser{ID: pf.tg}, Data: save}); err != nil {
				errs <- err
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatal(err)
	}
	if n := dbScalar(t, pf.st, "SELECT count(*) FROM transactions WHERE household_id = $1 AND type = 'expense'", hh); n != 1 {
		t.Fatalf("%d expenses after two presses", n)
	}
	tx := pf.lastTx()
	if got := dbScalar(t, pf.st, `SELECT count(*) FROM transactions WHERE id = $1 AND amount_minor = 4500000 AND category_id = $2
		AND account_id = $3 AND note = 'non, sut' AND source = 'bot' AND member_id = $4`, tx, pf.cats["food"], pf.cash, pf.member); got != 1 {
		t.Fatal("the purchase is not the expense it shows")
	}
	if pf.shopState(non) != "done "+id64(tx) || pf.shopState(sut) != "done "+id64(tx) || pf.shopState(tuxum) != "open" {
		t.Fatalf("after the purchase: %s %s %s", pf.shopState(non), pf.shopState(sut), pf.shopState(tuxum))
	}
	pf.expect("purchase", map[int64]int64{pf.cash: -4_500_000})
	if res = pf.press(save); res.Toast != T("uz", msgShopAlready) || pf.lastTx() != tx {
		t.Fatalf("third press: %+v", res)
	}
	// A recorded item's button is stale: the list as it is now.
	if res = pf.press(cbData(cbShopUnbuy, hh, non)); res.Toast != T("uz", msgShopItemGone) || strings.Contains(res.Edit.Text, "• non") {
		t.Fatalf("recorded item pressed: %+v", res)
	}

	// Taken off the list in the app between the draft and «Saqlash»: nothing
	// recorded. (Unmarked meanwhile is not a change: the purchase marks it.)
	pf.send("/xarid olma")
	olma := pf.shopItem("olma")
	pf.press(cbData(cbShopBuy, hh, tuxum))
	pf.press(cbData(cbShopBuy, hh, olma))
	pf.press(cbData(cbShopRecord, hh, 2))
	r = pf.send("12 000")
	if err := svc.Clear(ctx, pf.user, hh, []int64{tuxum}); err != nil {
		t.Fatal(err)
	}
	no := false
	if _, err := svc.Update(ctx, pf.user, hh, olma, shopping.Patch{Bought: &no}); err != nil {
		t.Fatal(err)
	}
	res = pf.press(dataWith(t, r, cbDraftSave+":"))
	if res.Toast != T("uz", msgShopChanged) || res.Edit == nil || !strings.Contains(res.Edit.Text, "Hech narsa yozilmadi") ||
		pf.lastTx() != tx || pf.shopState(olma) != "open" {
		t.Fatalf("changed meanwhile: %+v %s", res, pf.shopState(olma))
	}

	// «🧹 Tozalash»: off the list, no money.
	pf.press(cbData(cbShopBuy, hh, olma))
	if res = pf.press(cbData(cbShopClear, hh, 1)); res.Edit == nil || !strings.Contains(res.Edit.Text, "Pul yozilmaydi") {
		t.Fatalf("clear ask: %+v", res)
	}
	if res = pf.press(cbData(cbShopClearOK, hh, 1)); res.Toast != "🧹 Olib tashlandi: 1 ta" || pf.shopState(olma) != "done" || pf.lastTx() != tx {
		t.Fatalf("clear: %+v %s", res, pf.shopState(olma))
	}

	// Another household: its owner reaches nothing of this list.
	other := newDBFx(t, func() time.Time { return pf.now })
	pf.send("/xarid choy")
	choy := pf.shopItem("choy")
	for _, data := range []string{cbData(cbShopBuy, hh, choy), cbData(cbShopBuy, other.hh, choy), cbData(cbShopRecord, hh, 1),
		cbData(cbShopRefresh, hh, 1)} {
		res, _, err := pf.m.Callback(ctx, Callback{From: auth.TelegramUser{ID: other.tg}, Data: data})
		if err != nil || res.Edit != nil && strings.Contains(res.Edit.Text, "choy") {
			t.Fatalf("%s: %+v %v", data, res, err)
		}
	}
	if pf.shopState(choy) != "open" {
		t.Fatal("another household marked the item")
	}
}

func TestDBShoppingGroup(t *testing.T) {
	pf, _ := newShopDBFx(t)
	ctx := context.Background()
	if _, err := pf.plan.LinkChat(ctx, pf.user, pf.hh, pf.chat, "Oila"); err != nil {
		t.Fatal(err)
	}
	viewer, _ := pf.shopMember("viewer", "Buvi")
	adult, adultMember := pf.shopMember("adult", "Ona")
	other := newDBFx(t, func() time.Time { return pf.now })

	r, ok := pf.group(adult, pf.chat, "/xarid non;\nsut")
	if !ok {
		t.Fatal("silent")
	}
	mustContain(t, r.Text, "➕ Qoʻshildi: non, sut", "shaxsiy chatda yoziladi")
	if _, ok := pf.group(other.tg, pf.chat, "/xarid"); ok {
		t.Fatal("another household's owner got the list")
	}
	non := pf.shopItem("non")

	// A press in the group: marked by the presser, the message keeps its buttons.
	press := func(tg int64, data string) (toast string, edits []apiCall) {
		t.Helper()
		pf.bot.webhook(t, pressUpdate(tg, pf.chat, "supergroup", data))
		pf.api.mu.Lock()
		calls := pf.api.calls
		pf.api.calls = nil
		pf.api.mu.Unlock()
		answered := false
		for _, c := range calls {
			switch c.method {
			case "answerCallbackQuery":
				toast, answered = c.fields["text"], true
			case "editMessageText":
				edits = append(edits, c)
			}
		}
		if !answered {
			t.Fatalf("%s: not answered", data)
		}
		return toast, edits
	}
	toast, edits := press(adult, cbData(cbShopBuy, pf.hh, non))
	if toast != "✅ Olindi: non" || len(edits) != 1 || !strings.Contains(edits[0].fields["text"], "• non — Ona") ||
		!strings.Contains(edits[0].fields["reply_markup"], `"`+cbData(cbShopUnbuy, pf.hh, non)+`"`) ||
		strings.Contains(edits[0].fields["reply_markup"], `"`+cbShopRecord+`:`) {
		t.Fatalf("group press: %q %+v", toast, edits)
	}
	if pf.shopState(non) != "bought by "+id64(adultMember) {
		t.Fatalf("state: %s", pf.shopState(non))
	}
	for _, c := range []struct {
		tg    int64
		data  string
		toast string
	}{
		{viewer, cbData(cbShopUnbuy, pf.hh, non), T("uz", msgForbiddenShort)},
		{other.tg, cbData(cbShopUnbuy, pf.hh, non), T("uz", msgShopGroupNotMember)},
		{other.tg, cbData(cbShopUnbuy, other.hh, non), T("uz", msgStaleButton)}, // not the group's household
		{pf.tg, cbData(cbShopRecord, pf.hh, 1), T("uz", msgStaleButton)},
	} {
		if toast, edits := press(c.tg, c.data); toast != c.toast || len(edits) != 0 {
			t.Fatalf("%d %s: %q %+v", c.tg, c.data, toast, edits)
		}
	}
	if pf.shopState(non) != "bought by "+id64(adultMember) {
		t.Fatal("a refused press changed the item")
	}
	// Unlinked: the buttons are stale.
	if err := pf.plan.UnlinkChat(ctx, pf.user, pf.hh); err != nil {
		t.Fatal(err)
	}
	if toast, edits := press(adult, cbData(cbShopUnbuy, pf.hh, non)); toast != T("uz", msgStaleButton) || len(edits) != 0 ||
		pf.shopState(non) != "bought by "+id64(adultMember) {
		t.Fatalf("unlinked: %q %+v", toast, edits)
	}
}
