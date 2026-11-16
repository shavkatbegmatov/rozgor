package app

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

// TestSharedUtilityAPI: xonadonlararo kommunal over HTTP. A shares one of its
// two services with circle X; B pays it and A confirms. Every new endpoint is
// tried by everyone who must not reach it: C (another circle), A's proxy,
// viewer and child, a member who left A, and B on A's household paths.
func TestSharedUtilityAPI(t *testing.T) {
	w := newCircleWorld(t)
	id := func(v int64) string { return strconv.FormatInt(v, 10) }
	ha := "/api/v1/households/" + id(w.ha)
	r := w.a.do("POST", ha+"/properties", map[string]any{"name": "Hovli"}, nil)
	expect(t, "property", r, 201, "")
	prop := num(r, "id")
	r = w.a.do("POST", ha+"/utility-services", map[string]any{"propertyId": prop, "kind": "gas", "unit": "m3",
		"name": "Gaz", "provider": "Maxfiy gaz", "accountNumber": "98-7654-3210", "billingDay": 7}, nil)
	expect(t, "service", r, 201, "")
	gas := num(r, "id")
	r = w.a.do("POST", ha+"/utility-services", map[string]any{"propertyId": prop, "kind": "electricity", "unit": "kwh", "name": "Elektr"}, nil)
	expect(t, "second service", r, 201, "")
	power := num(r, "id")
	shares := ha + "/utility-services/" + id(gas) + "/circle-shares"
	share := shares + "/" + id(w.x)

	// The service household's settings: owner and adult only.
	for _, role := range []string{"proxy", "viewer", "child"} {
		a := w.roles[role]
		expect(t, role+" lists shares", a.do("GET", shares, nil, nil), 403, httpx.CodeForbidden)
		expect(t, role+" shares", a.do("PUT", share, nil, nil), 403, httpx.CodeForbidden)
		expect(t, role+" unshares", a.do("DELETE", share, nil, nil), 403, httpx.CodeForbidden)
	}
	for who, a := range map[string]actor{"B": w.b, "C": w.c, "leaver": w.leaver} {
		expect(t, who+" lists A's shares", a.do("GET", shares, nil, nil), 404, httpx.CodeNotFound)
		expect(t, who+" shares A's service", a.do("PUT", share, nil, nil), 404, httpx.CodeNotFound)
		expect(t, who+" unshares A's service", a.do("DELETE", share, nil, nil), 404, httpx.CodeNotFound)
	}
	// B names A's service under its own household.
	hb := "/api/v1/households/" + id(w.hb)
	expect(t, "B: A's service under B", w.b.do("PUT", hb+"/utility-services/"+id(gas)+"/circle-shares/"+id(w.x), nil, nil), 404, httpx.CodeNotFound)
	// A shares with a circle it is not in.
	expect(t, "A shares with Y", w.a.do("PUT", shares+"/"+id(w.y), nil, nil), 404, httpx.CodeNotFound)

	r = w.a.do("PUT", share, nil, nil)
	expect(t, "A shares Gaz with X", r, 200, "")
	if r.body["shared"] != true || r.body["label"] != "Katta aka" {
		t.Fatalf("share: %s", r.raw)
	}
	shareID := num(r, "shareId")
	r = w.roles["adult"].do("GET", shares, nil, nil)
	expect(t, "A's adult lists shares", r, 200, "")

	// What B sees: the contract's fields of Gaz only.
	list := w.px() + "/shared-utilities"
	r = w.b.do("GET", list, nil, nil)
	expect(t, "B lists", r, 200, "")
	items := r.body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("B sees %d services: %s", len(items), r.raw)
	}
	g := items[0].(map[string]any)
	if g["name"] != "Gaz" || g["accountLast4"] != "3210" || g["householdLabel"] != "Katta aka" || g["isMine"] != false {
		t.Fatalf("shared service: %s", r.raw)
	}
	for _, leak := range []string{"Maxfiy", "Elektr", "98-7654", "tariff", "reading", "provider", "Anvar"} {
		if strings.Contains(r.raw, leak) {
			t.Fatalf("B sees %q: %s", leak, r.raw)
		}
	}
	_ = power

	pay := w.px() + "/shared-utilities/" + id(shareID) + "/payments"
	body := map[string]any{"fromHouseholdId": w.hb, "amountMinor": 2_500_000, "accountId": w.cashB,
		"clientId": "1b2c3d4e-5f60-4718-8a9b-0c1d2e3f4a5b", "note": "dekabr"}
	// Everyone outside X, and wrong ids.
	for who, a := range map[string]actor{"C": w.c, "proxy": w.roles["proxy"], "viewer": w.roles["viewer"], "child": w.roles["child"], "leaver": w.leaver} {
		expect(t, who+" lists", a.do("GET", list, nil, nil), 404, httpx.CodeNotFound)
		expect(t, who+" pays", a.do("POST", pay, body, nil), 404, httpx.CodeNotFound)
	}
	py := "/api/v1/circles/" + id(w.y)
	expect(t, "C: X's share under Y", w.c.do("POST", py+"/shared-utilities/"+id(shareID)+"/payments",
		map[string]any{"fromHouseholdId": w.hc, "amountMinor": 1, "accountId": w.cashA}, nil), 404, httpx.CodeNotFound)
	expect(t, "B pays for A", w.b.do("POST", pay, map[string]any{"fromHouseholdId": w.ha, "amountMinor": 1, "accountId": w.cashA}, nil), 403, httpx.CodeForbidden)
	expect(t, "B pays from A's account", w.b.do("POST", pay, map[string]any{"fromHouseholdId": w.hb, "amountMinor": 1, "accountId": w.cashA}, nil), 404, httpx.CodeNotFound)
	expect(t, "B pays with A's category", w.b.do("POST", pay, map[string]any{"fromHouseholdId": w.hb, "amountMinor": 1, "accountId": w.cashB,
		"categoryId": w.foodA}, nil), 404, httpx.CodeNotFound)
	expect(t, "A pays its own", w.a.do("POST", pay, map[string]any{"fromHouseholdId": w.ha, "amountMinor": 1, "accountId": w.cashA}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "bad period", w.b.do("POST", pay, map[string]any{"fromHouseholdId": w.hb, "amountMinor": 1, "accountId": w.cashB, "period": "2026-13"}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "no account", w.b.do("POST", pay, map[string]any{"fromHouseholdId": w.hb, "amountMinor": 1}, nil), 422, httpx.CodeValidationFailed)

	r = w.b.do("POST", pay, body, nil)
	expect(t, "B pays", r, 201, "")
	payment := num(r, "id")
	if r.body["confirmStatus"] != "pending" || r.body["isMine"] != true || r.body["transactionId"] == nil || r.body["payerLabel"] != "Kichik uka" {
		t.Fatalf("payment: %s", r.raw)
	}
	expect(t, "B pays again (same clientId)", w.b.do("POST", pay, body, nil), 200, "")

	// A's view of it: no transaction id of B's ledger.
	r = w.a.do("GET", shares, nil, nil)
	expect(t, "A lists shares", r, 200, "")
	var got struct {
		Items []struct {
			CircleID int64 `json:"circleId"`
			Shared   bool  `json:"shared"`
			Payments []struct {
				ID            int64  `json:"id"`
				CanConfirm    bool   `json:"canConfirm"`
				TransactionID *int64 `json:"transactionId"`
				UpdatedAt     string `json:"updatedAt"`
			} `json:"payments"`
		} `json:"items"`
	}
	if err := json.Unmarshal([]byte(r.raw), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Items) != 1 || !got.Items[0].Shared || len(got.Items[0].Payments) != 1 || !got.Items[0].Payments[0].CanConfirm ||
		got.Items[0].Payments[0].TransactionID != nil || got.Items[0].Payments[0].ID != payment {
		t.Fatalf("A's shares: %s", r.raw)
	}
	if strings.Contains(r.raw, "Maxfiy-B") || strings.Contains(r.raw, "Botir uyi") {
		t.Fatalf("A sees B's household: %s", r.raw)
	}

	confirm := w.px() + "/utility-payments/" + id(payment) + "/confirm"
	decision := map[string]any{"accept": true, "updatedAt": got.Items[0].Payments[0].UpdatedAt}
	for who, a := range map[string]actor{"C": w.c, "proxy": w.roles["proxy"], "viewer": w.roles["viewer"], "child": w.roles["child"], "leaver": w.leaver} {
		expect(t, who+" confirms", a.do("POST", confirm, decision, nil), 404, httpx.CodeNotFound)
	}
	expect(t, "B confirms its own", w.b.do("POST", confirm, decision, nil), 403, httpx.CodeForbidden)
	expect(t, "C: X's payment under Y", w.c.do("POST", py+"/utility-payments/"+id(payment)+"/confirm", decision, nil), 404, httpx.CodeNotFound)
	expect(t, "no accept", w.a.do("POST", confirm, map[string]any{}, nil), 422, httpx.CodeValidationFailed)
	r = w.a.do("POST", confirm, decision, nil)
	expect(t, "A confirms", r, 200, "")
	if r.body["confirmStatus"] != "confirmed" {
		t.Fatalf("confirm: %s", r.raw)
	}
	expect(t, "A confirms twice", w.a.do("POST", confirm, decision, nil), 409, httpx.CodeConflict)

	// A's status counts it; A's viewer sees that too; A's ledger is untouched.
	for who, a := range map[string]actor{"A": w.a, "viewer": w.roles["viewer"]} {
		r = a.do("GET", ha+"/utility-services/"+id(gas), nil, nil)
		expect(t, who+" reads Gaz", r, 200, "")
		st := r.body["status"].(map[string]any)
		if st["sharedPaidThisMonthMinor"] != float64(2_500_000) || st["paidThisMonthMinor"] != float64(0) {
			t.Fatalf("%s: status %s", who, r.raw)
		}
	}
	r = w.a.do("GET", ha+"/transactions", nil, nil)
	expect(t, "A's history", r, 200, "")
	if strings.Contains(r.raw, "2500000") {
		t.Fatalf("the payment reached A's ledger: %s", r.raw)
	}
	r = w.b.do("GET", hb+"/transactions", nil, nil)
	expect(t, "B's history", r, 200, "")
	if !strings.Contains(r.raw, "2500000") || !strings.Contains(r.raw, "Gaz · Katta aka: dekabr") {
		t.Fatalf("B's expense: %s", r.raw)
	}
	r = w.b.do("GET", list, nil, nil)
	if !strings.Contains(r.raw, `"periodPaid":true`) {
		t.Fatalf("B's view after confirming: %s", r.raw)
	}

	// Withdrawing a pending payment: the payer's owner/adult only.
	body["clientId"] = "3b2c3d4e-5f60-4718-8a9b-0c1d2e3f4a5b"
	r = w.b.do("POST", pay, body, nil)
	expect(t, "B pays again", r, 201, "")
	withdraw := w.px() + "/utility-payments/" + id(num(r, "id"))
	for who, a := range map[string]actor{"C": w.c, "proxy": w.roles["proxy"], "viewer": w.roles["viewer"], "child": w.roles["child"], "leaver": w.leaver} {
		expect(t, who+" withdraws", a.do("DELETE", withdraw, nil, nil), 404, httpx.CodeNotFound)
	}
	expect(t, "A withdraws B's payment", w.a.do("DELETE", withdraw, nil, nil), 403, httpx.CodeForbidden)
	expect(t, "B withdraws a confirmed one", w.b.do("DELETE", w.px()+"/utility-payments/"+id(payment), nil, nil), 409, httpx.CodeConflict)
	expect(t, "B withdraws", w.b.do("DELETE", withdraw, nil, nil), 204, "")
	expect(t, "B withdraws twice", w.b.do("DELETE", withdraw, nil, nil), 404, httpx.CodeNotFound)

	// Unsharing hides it from B at once.
	expect(t, "A unshares", w.a.do("DELETE", share, nil, nil), 204, "")
	r = w.b.do("GET", list, nil, nil)
	expect(t, "B lists after unsharing", r, 200, "")
	if len(r.body["items"].([]any)) != 0 {
		t.Fatalf("visible after unsharing: %s", r.raw)
	}
	body["clientId"] = "2b2c3d4e-5f60-4718-8a9b-0c1d2e3f4a5b"
	expect(t, "B pays after unsharing", w.b.do("POST", pay, body, nil), 404, httpx.CodeNotFound)
}
