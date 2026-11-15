package app

import (
	"strconv"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

func (w *world) freshGift() int64 {
	r := w.owner.do("POST", w.pa+"/gifts", map[string]any{"direction": "given", "counterpartyId": w.freshCounterparty(), "amountMinor": 100}, nil)
	expect(w.t, "fresh gift", r, 201, "")
	return num(r, "id")
}

// TestGiftsRolesAndIsolation runs every gift endpoint as every role of A
// and as the owner of B.
func TestGiftsRolesAndIsolation(t *testing.T) {
	w := newWorld(t)
	id := func(v int64) string { return strconv.FormatInt(v, 10) }
	cases := []struct {
		name string
		perm perm
		ok   int
		prep func() request
	}{
		{"list gifts", permRead, 200, func() request { return request{"GET", w.pa + "/gifts?direction=given&limit=5", nil} }},
		{"create gift", permWrite, 201, func() request {
			return request{"POST", w.pa + "/gifts", map[string]any{"direction": "received", "counterparty": map[string]any{"name": "Qoʻshni"},
				"amountMinor": 500, "occasion": "Toʻy"}}
		}},
		{"create recorded gift", permWrite, 201, func() request {
			return request{"POST", w.pa + "/gifts", map[string]any{"direction": "given", "counterpartyId": w.freshCounterparty(), "amountMinor": 5,
				"record": map[string]any{"accountId": w.cashA, "categoryId": w.foodA}}}
		}},
		{"update gift", permWrite, 200, func() request {
			return request{"PATCH", w.pa + "/gifts/" + id(w.freshGift()), map[string]any{"amountMinor": 300, "note": "tuzatildi"}}
		}},
		{"delete gift", permWrite, 204, func() request { return request{"DELETE", w.pa + "/gifts/" + id(w.freshGift()), nil} }},
	}
	actors := map[string]actor{"owner": w.owner}
	for role, a := range w.roles {
		actors[role] = a
	}
	for _, c := range cases {
		for role, a := range actors {
			req := c.prep()
			r := a.do(req.method, req.path, req.body, nil)
			if granted[c.perm][role] {
				expect(t, c.name+" as "+role, r, c.ok, "")
			} else {
				expect(t, c.name+" as "+role, r, 403, httpx.CodeForbidden)
			}
		}
		req := c.prep()
		expect(t, c.name+" from another household", w.outsider.do(req.method, req.path, req.body, nil), 404, httpx.CodeNotFound)
	}
}

// TestGiftsForeignIDs: the owner of A uses B's ids in the path, query and body.
func TestGiftsForeignIDs(t *testing.T) {
	w := newWorld(t)
	o := w.owner
	r := w.outsider.do("POST", w.pb+"/gifts", map[string]any{"direction": "given", "counterpartyId": w.cpB, "amountMinor": 1}, nil)
	expect(t, "B's gift", r, 201, "")
	giftB := strconv.FormatInt(num(r, "id"), 10)
	cpA := w.freshCounterparty()
	expect(t, "B's counterparty in body", o.do("POST", w.pa+"/gifts", map[string]any{"direction": "given", "counterpartyId": w.cpB, "amountMinor": 1}, nil), 404, httpx.CodeNotFound)
	expect(t, "B's account in record", o.do("POST", w.pa+"/gifts", map[string]any{"direction": "given", "counterpartyId": cpA, "amountMinor": 1,
		"record": map[string]any{"accountId": w.cashB, "categoryId": w.foodA}}, nil), 404, httpx.CodeNotFound)
	expect(t, "B's category in record", o.do("POST", w.pa+"/gifts", map[string]any{"direction": "given", "counterpartyId": cpA, "amountMinor": 1,
		"record": map[string]any{"accountId": w.cashA, "categoryId": w.foodB}}, nil), 404, httpx.CodeNotFound)
	expect(t, "B's counterparty in filter", o.do("GET", w.pa+"/gifts?counterpartyId="+strconv.FormatInt(w.cpB, 10), nil, nil), 404, httpx.CodeNotFound)
	expect(t, "B's gift under A", o.do("PATCH", w.pa+"/gifts/"+giftB, map[string]any{"note": "x"}, nil), 404, httpx.CodeNotFound)
	expect(t, "B's gift deleted under A", o.do("DELETE", w.pa+"/gifts/"+giftB, nil, nil), 404, httpx.CodeNotFound)
	expect(t, "A's gift moved to B's counterparty", o.do("PATCH", w.pa+"/gifts/"+strconv.FormatInt(w.freshGift(), 10),
		map[string]any{"counterpartyId": w.cpB}, nil), 404, httpx.CodeNotFound)
}

func TestGiftsAPIContract(t *testing.T) {
	w := newWorld(t)
	o := w.owner
	txCount := func() int64 { return sqlID(t, w.st, "SELECT count(*) FROM transactions WHERE household_id = $1", w.a) }
	salaryA := w.salaryA

	// Inline counterparty, recorded as an income.
	t0 := txCount()
	r := o.do("POST", w.pa+"/gifts", map[string]any{"direction": "received", "counterparty": map[string]any{"name": "Karim aka", "kind": "person"},
		"occasion": "Sunnat toʻyi", "occurredOn": "2026-05-01", "amountMinor": 500000, "record": map[string]any{"accountId": w.cashA, "categoryId": salaryA}}, nil)
	expect(t, "received with record", r, 201, "")
	karim := num(r, "counterpartyId")
	txID, _ := r.body["transactionId"].(float64)
	if txID == 0 || r.body["currency"] != "UZS" || r.body["occurredOn"] != "2026-05-01" || txCount() != t0+1 {
		t.Fatalf("received: %s", r.raw)
	}
	tr := o.do("GET", w.pa+"/transactions/"+strconv.FormatInt(int64(txID), 10), nil, nil)
	if tr.body["type"] != "income" || tr.body["amountMinor"] != float64(500000) {
		t.Fatalf("linked income: %s", tr.raw)
	}
	// Given, recorded as an expense; the wrong kind of category is refused with nothing written.
	t1 := txCount()
	expect(t, "given with an income category", o.do("POST", w.pa+"/gifts", map[string]any{"direction": "given", "counterpartyId": karim, "amountMinor": 1,
		"record": map[string]any{"accountId": w.cashA, "categoryId": salaryA}}, nil), 422, httpx.CodeValidationFailed)
	if txCount() != t1 {
		t.Fatal("a refused gift wrote a transaction")
	}
	r = o.do("POST", w.pa+"/gifts", map[string]any{"direction": "given", "counterpartyId": karim, "amountMinor": 200000, "occasion": "Toʻy",
		"record": map[string]any{"accountId": w.cashA, "categoryId": w.foodA}}, nil)
	expect(t, "given with record", r, 201, "")
	givenID := num(r, "id")
	givenTx := num(r, "transactionId")
	if tr := o.do("GET", w.pa+"/transactions/"+strconv.FormatInt(givenTx, 10), nil, nil); tr.body["type"] != "expense" {
		t.Fatalf("linked expense: %s", tr.raw)
	}
	// Another currency and another person.
	other := w.freshCounterparty()
	expect(t, "usd gift", o.do("POST", w.pa+"/gifts", map[string]any{"direction": "given", "counterpartyId": other, "amountMinor": 10000, "currency": "USD"}, nil), 201, "")
	expect(t, "usd given to karim", o.do("POST", w.pa+"/gifts", map[string]any{"direction": "given", "counterpartyId": karim, "amountMinor": 50, "currency": "USD"}, nil), 201, "")
	expect(t, "record currency mismatch", o.do("POST", w.pa+"/gifts", map[string]any{"direction": "given", "counterpartyId": karim, "amountMinor": 50, "currency": "USD",
		"record": map[string]any{"accountId": w.cashA, "categoryId": w.foodA}}, nil), 422, httpx.CodeCurrencyMismatch)

	totals := func(query string) map[string][2]float64 {
		r := o.do("GET", w.pa+"/gifts"+query, nil, nil)
		expect(t, "list "+query, r, 200, "")
		out := map[string][2]float64{}
		for _, it := range r.body["totals"].([]any) {
			m := it.(map[string]any)
			out[m["currency"].(string)] = [2]float64{m["givenMinor"].(float64), m["receivedMinor"].(float64)}
		}
		return out
	}
	r = o.do("GET", w.pa+"/gifts", nil, nil)
	if ts := r.body["totals"].([]any); len(ts) != 2 || ts[0].(map[string]any)["currency"] != "USD" || ts[1].(map[string]any)["currency"] != "UZS" {
		t.Fatalf("totals not ordered by currency: %s", r.raw)
	}
	all := totals("")
	if all["UZS"] != [2]float64{200000, 500000} || all["USD"] != [2]float64{10050, 0} {
		t.Fatalf("totals: %v", all)
	}
	k := totals("?counterpartyId=" + strconv.FormatInt(karim, 10))
	if k["UZS"] != [2]float64{200000, 500000} || k["USD"] != [2]float64{50, 0} {
		t.Fatalf("karim totals: %v", k)
	}
	g := totals("?direction=given&counterpartyId=" + strconv.FormatInt(karim, 10))
	if g["UZS"] != [2]float64{200000, 0} || len(g) != 2 {
		t.Fatalf("karim given: %v", g)
	}
	// Paging: 2 per page, newest first, totals of the whole filter on every page.
	r = o.do("GET", w.pa+"/gifts?limit=2", nil, nil)
	next, _ := r.body["nextCursor"].(string)
	if len(r.body["items"].([]any)) != 2 || next == "" {
		t.Fatalf("page 1: %s", r.raw)
	}
	r = o.do("GET", w.pa+"/gifts?limit=2&cursor="+next, nil, nil)
	if len(r.body["items"].([]any)) != 2 || r.body["nextCursor"] != nil || len(r.body["totals"].([]any)) != 2 {
		t.Fatalf("page 2: %s", r.raw)
	}
	expect(t, "bad direction", o.do("GET", w.pa+"/gifts?direction=x", nil, nil), 422, httpx.CodeValidationFailed)
	expect(t, "both counterparty forms", o.do("POST", w.pa+"/gifts", map[string]any{"direction": "given", "counterpartyId": karim,
		"counterparty": map[string]any{"name": "X"}, "amountMinor": 1}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "no counterparty", o.do("POST", w.pa+"/gifts", map[string]any{"direction": "given", "amountMinor": 1}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "future", o.do("POST", w.pa+"/gifts", map[string]any{"direction": "given", "counterpartyId": karim, "amountMinor": 1, "occurredOn": "2099-01-01"}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "record on update", o.do("PATCH", w.pa+"/gifts/"+strconv.FormatInt(givenID, 10), map[string]any{
		"record": map[string]any{"accountId": w.cashA, "categoryId": w.foodA}}, nil), 422, httpx.CodeValidationFailed)

	// Update leaves the transaction alone; delete keeps it.
	r = o.do("PATCH", w.pa+"/gifts/"+strconv.FormatInt(givenID, 10), map[string]any{"amountMinor": 250000, "direction": "given"}, nil)
	expect(t, "update", r, 200, "")
	if tr := o.do("GET", w.pa+"/transactions/"+strconv.FormatInt(givenTx, 10), nil, nil); tr.body["amountMinor"] != float64(200000) {
		t.Fatalf("update touched the transaction: %s", tr.raw)
	}
	expect(t, "delete", o.do("DELETE", w.pa+"/gifts/"+strconv.FormatInt(givenID, 10), nil, nil), 204, "")
	expect(t, "transaction kept", o.do("GET", w.pa+"/transactions/"+strconv.FormatInt(givenTx, 10), nil, nil), 200, "")
	expect(t, "deleted twice", o.do("DELETE", w.pa+"/gifts/"+strconv.FormatInt(givenID, 10), nil, nil), 404, httpx.CodeNotFound)
	// Deleting the transaction unlinks the gift.
	r = o.do("GET", w.pa+"/gifts?direction=received", nil, nil)
	recID := int64(r.body["items"].([]any)[0].(map[string]any)["id"].(float64))
	expect(t, "delete the income", o.do("DELETE", w.pa+"/transactions/"+strconv.FormatInt(int64(txID), 10), nil, nil), 204, "")
	r = o.do("GET", w.pa+"/gifts?direction=received", nil, nil)
	if it := r.body["items"].([]any)[0].(map[string]any); int64(it["id"].(float64)) != recID || it["transactionId"] != nil {
		t.Fatalf("after the transaction was deleted: %s", r.raw)
	}
}

// TestGiftLimit: at most 5000 gifts per household.
func TestGiftLimit(t *testing.T) {
	w := newWorld(t)
	cp := w.freshCounterparty()
	sqlID(t, w.st, `WITH ins AS (
		INSERT INTO gift_records (household_id, direction, counterparty_id, occurred_on, amount_minor, currency, created_by)
		SELECT $1, 'given', $2, DATE '2026-01-01', 1, 'UZS', $3 FROM generate_series(1, 4999)
		RETURNING 1) SELECT count(*) FROM ins`, w.a, cp, w.owner.memberID)
	expect(t, "5000th", w.owner.do("POST", w.pa+"/gifts", map[string]any{"direction": "given", "counterpartyId": cp, "amountMinor": 1}, nil), 201, "")
	r := w.owner.do("POST", w.pa+"/gifts", map[string]any{"direction": "given", "counterpartyId": cp, "amountMinor": 1}, nil)
	expect(t, "5001st", r, 409, httpx.CodeLimitReached)
	if d := r.body["error"].(map[string]any)["details"].(map[string]any); d["limit"] != "gifts" || d["max"] != float64(5000) {
		t.Fatalf("details: %s", r.raw)
	}
}
