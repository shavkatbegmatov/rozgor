package app

import (
	"crypto/rand"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

var shoppingSeq atomic.Int64

// freshShoppingItem is a new item on A's list, added by the owner (bought
// by them when bought); each has its own title.
func (w *world) freshShoppingItem(bought bool) int64 {
	w.t.Helper()
	r := w.owner.do("POST", w.pa+"/shopping/items", map[string]any{"titles": []string{"Narsa " + strconv.FormatInt(shoppingSeq.Add(1), 10)}}, nil)
	expect(w.t, "fresh shopping item", r, 200, "")
	id := int64(r.body["items"].([]any)[0].(map[string]any)["id"].(float64))
	if bought {
		expect(w.t, "buy the fresh item", w.owner.do("PATCH", w.shoppingItem(id), map[string]any{"bought": true}, nil), 200, "")
	}
	return id
}

func (w *world) shoppingItem(id int64) string {
	return w.pa + "/shopping/items/" + strconv.FormatInt(id, 10)
}

// shoppingRecord is a record body of the items on A's cash, food, with a fresh key.
func (w *world) shoppingRecord(ids ...int64) map[string]any {
	return map[string]any{"itemIds": ids, "amountMinor": 25_000_00, "accountId": w.cashA, "categoryId": w.foodA, "clientId": newUUID()}
}

func newUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

func TestShoppingRolesAndIsolation(t *testing.T) {
	w := newWorld(t)
	cases := []struct {
		name string
		p    perm
		ok   int
		prep func() request
	}{
		{"get shopping list", permRead, 200, func() request { return request{"GET", w.pa + "/shopping", nil} }},
		{"add shopping items", permWrite, 200, func() request {
			return request{"POST", w.pa + "/shopping/items", map[string]any{"titles": []string{"non", "Sut"}}}
		}},
		{"buy shopping item", permWrite, 200, func() request {
			return request{"PATCH", w.shoppingItem(w.freshShoppingItem(false)), map[string]any{"bought": true}}
		}},
		{"delete shopping item", permWrite, 204, func() request { return request{"DELETE", w.shoppingItem(w.freshShoppingItem(false)), nil} }},
		{"record shopping", permWrite, 201, func() request {
			return request{"POST", w.pa + "/shopping/record", w.shoppingRecord(w.freshShoppingItem(true), w.freshShoppingItem(false))}
		}},
		{"clear shopping items", permWrite, 204, func() request {
			return request{"POST", w.pa + "/shopping/clear", map[string]any{"itemIds": []int64{w.freshShoppingItem(true)}}}
		}},
	}
	actors := map[string]actor{"owner": w.owner}
	for role, a := range w.roles {
		actors[role] = a
	}
	for _, c := range cases {
		for role, a := range actors {
			req := c.prep()
			r := a.do(req.method, req.path, req.body, nil)
			expectRole(t, c.name, role, r, granted[c.p][role], c.ok, nil)
		}
		req := c.prep()
		expect(t, c.name+" from another household", w.outsider.do(req.method, req.path, req.body, nil), 404, httpx.CodeNotFound)
	}

	// B's item through A's path is not found, and A's list shows nothing of B.
	r := w.outsider.do("POST", w.pb+"/shopping/items", map[string]any{"titles": []string{"B narsasi"}}, nil)
	expect(t, "B's item", r, 200, "")
	itemB := int64(r.body["items"].([]any)[0].(map[string]any)["id"].(float64))
	expect(t, "patch B's item via A", w.owner.do("PATCH", w.shoppingItem(itemB), map[string]any{"bought": true}, nil), 404, httpx.CodeNotFound)
	expect(t, "delete B's item via A", w.owner.do("DELETE", w.shoppingItem(itemB), nil, nil), 404, httpx.CodeNotFound)
	r = w.owner.do("POST", w.pa+"/shopping/clear", map[string]any{"itemIds": []int64{itemB}}, nil)
	expect(t, "clear B's item via A", r, 409, httpx.CodeItemsChanged)
	r = w.owner.do("GET", w.pa+"/shopping", nil, nil)
	expect(t, "A's list", r, 200, "")
	if strings.Contains(r.raw, "B narsasi") {
		t.Fatalf("A's list shows B's item: %s", r.raw)
	}
	// B's account in A's record is unknown here, as in createTransaction.
	body := w.shoppingRecord(w.freshShoppingItem(true))
	body["accountId"] = w.cashB
	expect(t, "record on B's account", w.owner.do("POST", w.pa+"/shopping/record", body, nil), 404, httpx.CodeNotFound)
}

func TestShoppingAPI(t *testing.T) {
	w := newWorld(t)
	o, adult := w.owner, w.roles["adult"]
	base := w.pa + "/shopping"

	r := o.do("GET", base, nil, nil)
	expect(t, "empty list", r, 200, "")
	if strings.TrimSpace(r.raw) != `{"items":[],"frequent":[],"lastRecord":null}` {
		t.Fatalf("empty list: %s", r.raw)
	}
	r = o.do("POST", base+"/items", map[string]any{"titles": []string{" Non ", "sut", "NON", "Oʻrik", "o'rik"}}, nil)
	expect(t, "add", r, 200, "")
	items := r.body["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("add: %s", r.raw)
	}
	non := items[0].(map[string]any)
	if len(non) != 6 || non["title"] != "Non" || num(resp{body: non}, "addedBy") != o.memberID || non["boughtBy"] != nil ||
		non["boughtAt"] != nil || non["createdAt"] == nil {
		t.Fatalf("item: %v", non)
	}
	nonID := num(resp{body: non}, "id")
	sutID := num(resp{body: items[1].(map[string]any)}, "id")

	r = o.do("POST", base+"/items", map[string]any{"titles": []string{"guruch", "\u0007"}}, nil)
	expectField(t, "invalid title", r, "titles.1", httpx.ReasonInvalid)
	expectField(t, "no titles", o.do("POST", base+"/items", map[string]any{"titles": []string{}}, nil), "titles", httpx.ReasonRequired)
	expect(t, "unknown field", o.do("POST", base+"/items", map[string]any{"titles": []string{"a"}, "x": 1}, nil), 400, httpx.CodeBadRequest)

	r = adult.do("PATCH", w.shoppingItem(nonID), map[string]any{"bought": true}, nil)
	expect(t, "buy", r, 200, "")
	if num(r, "boughtBy") != adult.memberID || r.body["boughtAt"] == nil {
		t.Fatalf("buy: %s", r.raw)
	}
	expectField(t, "empty patch", o.do("PATCH", w.shoppingItem(nonID), map[string]any{}, nil), "body", httpx.ReasonRequired)
	expectField(t, "duplicate title", o.do("PATCH", w.shoppingItem(sutID), map[string]any{"title": "non"}, nil), "title", "duplicate")

	// Clear: sut is not bought — 409 naming it, nothing changes.
	r = o.do("POST", base+"/clear", map[string]any{"itemIds": []int64{nonID, sutID}}, nil)
	expect(t, "clear an unbought item", r, 409, httpx.CodeItemsChanged)
	details := r.body["error"].(map[string]any)["details"].(map[string]any)
	if ids, _ := details["itemIds"].([]any); len(ids) != 1 || ids[0] != float64(sutID) {
		t.Fatalf("details: %s", r.raw)
	}

	// Record: 201, then the same key 200 with the same expense.
	rec := w.shoppingRecord(nonID, sutID)
	r = adult.do("POST", base+"/record", rec, nil)
	expect(t, "record", r, 201, "")
	txID := num(r, "id")
	if r.body["type"] != "expense" || r.body["note"] != "sut, Non" || num(r, "memberId") != adult.memberID || r.body["source"] != "app" {
		t.Fatalf("record: %s", r.raw)
	}
	r = adult.do("POST", base+"/record", rec, nil)
	expect(t, "record again", r, 200, "")
	if num(r, "id") != txID {
		t.Fatalf("record again: %s", r.raw)
	}
	r = o.do("POST", base+"/record", w.shoppingRecord(nonID), nil)
	expect(t, "record a done item", r, 409, httpx.CodeItemsChanged)
	expect(t, "patch a done item", o.do("PATCH", w.shoppingItem(nonID), map[string]any{"bought": false}, nil), 404, httpx.CodeNotFound)
	expect(t, "delete a done item", o.do("DELETE", w.shoppingItem(nonID), nil, nil), 404, httpx.CodeNotFound)

	// The record body: absent numbers are required, as in createTransaction.
	r = o.do("POST", base+"/record", map[string]any{"itemIds": []int64{}}, nil)
	expectField(t, "empty record", r, "itemIds", httpx.ReasonRequired)
	for _, f := range []string{"amountMinor", "accountId", "categoryId", "clientId"} {
		if fields := r.body["error"].(map[string]any)["details"].(map[string]any)["fields"].(map[string]any); fields[f] != httpx.ReasonRequired {
			t.Fatalf("empty record: %s", r.raw)
		}
	}
	body := w.shoppingRecord(w.freshShoppingItem(true))
	body["categoryId"] = w.salaryA
	expectField(t, "income category", o.do("POST", base+"/record", body, nil), "categoryId", "kind_mismatch")

	r = adult.do("GET", base, nil, nil)
	expect(t, "list", r, 200, "")
	last, _ := r.body["lastRecord"].(map[string]any)
	if last == nil || num(resp{body: last}, "accountId") != w.cashA || num(resp{body: last}, "categoryId") != w.foodA {
		t.Fatalf("last record: %s", r.raw)
	}
	r = o.do("GET", base, nil, nil)
	if r.body["lastRecord"] != nil {
		t.Fatalf("the owner's last record: %s", r.raw)
	}

	// The limit: 200 on the list, all or nothing.
	have := len(r.body["items"].([]any))
	for have < 200 {
		var titles []string
		for range min(50, 200-have) {
			titles = append(titles, "to'ldirish "+strconv.FormatInt(shoppingSeq.Add(1), 10))
		}
		expect(t, "fill", o.do("POST", base+"/items", map[string]any{"titles": titles}, nil), 200, "")
		have += len(titles)
	}
	r = o.do("POST", base+"/items", map[string]any{"titles": []string{"ortiqcha"}}, nil)
	expect(t, "over the limit", r, 409, httpx.CodeLimitReached)
	if d := r.body["error"].(map[string]any)["details"].(map[string]any); d["limit"] != "shopping_items" || d["max"] != float64(200) {
		t.Fatalf("limit details: %s", r.raw)
	}
}
