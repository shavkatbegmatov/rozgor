package bot

import (
	"context"
	"strings"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/circle"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
)

// TestSharedUtilityNotices: the child's household pays the parents' shared
// gas bill; the parents get a request with buttons, confirm it from the bot;
// a second payment is rejected and the child's household hears of it.
func TestSharedUtilityNotices(t *testing.T) {
	f := newCircleFx(t)
	ctx := context.Background()
	parents := f.owner("P")
	child := f.owner("K")
	cid := f.circle("Katta oila", parents, "Ota-onam", map[string]person{"Oʻgʻlim": child})
	prop := dbScalar(t, f.st, "INSERT INTO properties (household_id, name) VALUES ($1, 'Hovli') RETURNING id", parents.hh)
	gas := dbScalar(t, f.st, `INSERT INTO utility_services (household_id, property_id, kind, name, account_number, currency, billing_day)
		VALUES ($1, $2, 'gas', 'Gaz', '0012345678', 'UZS', 5) RETURNING id`, parents.hh, prop)
	share, err := f.csvc.ShareService(ctx, parents.user, parents.hh, gas, cid, nil)
	if err != nil {
		t.Fatal(err)
	}
	cash := dbScalar(t, f.st, "SELECT id FROM accounts WHERE household_id = $1 ORDER BY id LIMIT 1", child.hh)
	pay := func(amount int64) circle.UtilityPayment {
		t.Helper()
		p, _, err := f.csvc.PaySharedUtility(ctx, child.user, cid, *share.ShareID, circle.UtilityPaymentCreate{
			FromHouseholdID: child.hh, AmountMinor: amount, AccountID: cash, Note: "<b>gaz</b>",
		})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	status := func(id int64) string {
		t.Helper()
		var s string
		if err := f.st.Pool.QueryRow(ctx, "SELECT confirm_status FROM circle_utility_payments WHERE id = $1", id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	p := pay(15_000_000)
	r := f.notice(f.lastPayload(parents, notify.KindCircleUtilityPayment))
	mustContain(t, r.Text, "Kommunal toʻlovini tasdiqlang", "«Oʻgʻlim» xonadoni «Gaz» (Hovli) uchun", "150 000", "Ega K",
		"&lt;b&gt;gaz&lt;/b&gt;", "hech narsa yozilmaydi")
	if strings.Contains(r.Text, "Maxfiy") || strings.Contains(r.Text, "0012345678") {
		t.Fatalf("the notice leaks: %s", r.Text)
	}
	accept := callbackOf(t, r.Markup, cbUtilityAccept+":")
	reject := callbackOf(t, r.Markup, cbUtilityReject+":")
	if len(accept) > maxCallbackData || !hasURL(r.Markup, "https://r.example/circles/"+id64(cid)) {
		t.Fatalf("buttons: %v", kbd(r.Markup))
	}
	// The payer cannot press the parents' button; another chat neither.
	if res := f.press(child, accept); res.Toast != T("uz", msgCircleNotYours) || status(p.ID) != "pending" {
		t.Fatalf("payer pressed: %+v", res)
	}
	if res := f.pressIn(parents, parents.tg+1, accept); res.Toast != T("uz", msgCircleNotYours) {
		t.Fatalf("foreign chat: %+v", res)
	}
	res := f.press(parents, accept)
	if res.Outcome != T("uz", msgSharedAccepted) || status(p.ID) != "confirmed" {
		t.Fatalf("accept: %+v (%s)", res, status(p.ID))
	}
	if res := f.press(parents, reject); res.Outcome != T("uz", msgSharedDecided) || status(p.ID) != "confirmed" {
		t.Fatalf("second press: %+v", res)
	}

	p2 := pay(1_000_000)
	r = f.notice(f.lastPayload(parents, notify.KindCircleUtilityPayment))
	if res := f.press(parents, callbackOf(t, r.Markup, cbUtilityReject+":")); res.Outcome != T("uz", msgSharedRejectedDone) || status(p2.ID) != "rejected" {
		t.Fatalf("reject: %+v", res)
	}
	r = f.notice(f.lastPayload(child, notify.KindCircleUtilityPaymentRejected))
	mustContain(t, r.Text, "Kommunal toʻlovi rad etildi", "«Ota-onam» xonadoni «Gaz» (Hovli)", "10 000", "xarajatni tarixdan oʻchiring")
	if hasCallback(r.Markup, cbUtilityAccept) {
		t.Fatalf("a rejection with decide buttons: %v", kbd(r.Markup))
	}
	// The child's household deletes the confirmed payment's expense: the parents are told.
	if err := f.lsvc.DeleteTransaction(ctx, child.user, child.hh, *p.TransactionID); err != nil {
		t.Fatal(err)
	}
	r = f.notice(f.lastPayload(parents, notify.KindCircleUtilityPaymentRemoved))
	mustContain(t, r.Text, "olib tashlandi", "«Oʻgʻlim» xonadoni «Gaz» (Hovli) uchun", "150 000", "yana toʻlanmagan")
	if hasCallback(r.Markup, cbUtilityAccept) || strings.Contains(r.Text, "Maxfiy") {
		t.Fatalf("removal notice: %s %v", r.Text, kbd(r.Markup))
	}

	// A crafted payment id: not found.
	if res := f.press(parents, "kv:"+b36(cid)+":"+b36(*share.ShareID)+":"+b36(p2.ID+1000)+":1"); res.Outcome != T("uz", msgSharedGone) {
		t.Fatalf("crafted: %+v", res)
	}
}
