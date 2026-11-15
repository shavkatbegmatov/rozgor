package app

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

// TestCircleDefaultLabel: a household that joins without a label is shown
// to the others under its own name (what its owner saw when joining) — and
// nothing else of it: exactly {householdId, label, isAdmin, isMine, active}.
func TestCircleDefaultLabel(t *testing.T) {
	w := newCircleWorld(t)
	d := signIn(t, w.srv, "Dilshod")
	r := d.do("POST", "/api/v1/households", map[string]any{"name": "Dilshod uyi"}, nil)
	expect(t, "D's household", r, 201, "")
	hd := num(r, "id")
	r = w.a.do("POST", w.px()+"/invites", nil, nil)
	expect(t, "invite", r, 201, "")
	link, _ := r.body["link"].(string)
	token := link[len("https://t.me/rozgor_test_bot?start=circle_"):]
	if _, err := w.svc.AcceptInvite(context.Background(), token, d.userID, hd, nil); err != nil {
		t.Fatal(err)
	}
	r = w.b.do("GET", w.px(), nil, nil)
	expect(t, "B reads X", r, 200, "")
	var c struct {
		Households []map[string]any `json:"households"`
	}
	_ = json.Unmarshal([]byte(r.raw), &c)
	var seen map[string]any
	for _, h := range c.Households {
		if int64(h["householdId"].(float64)) == hd {
			seen = h
		}
	}
	want := map[string]any{"householdId": float64(hd), "label": "Dilshod uyi", "isAdmin": false, "isMine": false, "active": true}
	if len(seen) != len(want) {
		t.Fatalf("D as B sees it: %v", seen)
	}
	for k, v := range want {
		if seen[k] != v {
			t.Fatalf("D as B sees it: %v", seen)
		}
	}
	privateBody(t, "B reads X", r)
	// The entry endpoint: same visibility as the list.
	r = w.b.do("GET", w.pe(w.expenseA), nil, nil)
	expect(t, "B gets A's entry", r, 200, "")
	if r.body["createdByName"] != "Anvar" || r.body["canEdit"] != false {
		t.Fatalf("entry: %s", r.raw)
	}
	expect(t, "entry of another pot", w.b.do("GET", w.px()+"/pots/999999/entries/"+strconv.FormatInt(w.expenseA, 10), nil, nil), 404, httpx.CodeNotFound)
}

func TestGiftsRound2(t *testing.T) {
	w := newWorld(t)
	o := w.owner
	cp := w.freshCounterparty()

	// Get: roles as the list.
	r := o.do("POST", w.pa+"/gifts", map[string]any{"direction": "given", "counterpartyId": cp, "amountMinor": 7, "occasion": "Toʻy 100%_ chegirma"}, nil)
	expect(t, "gift", r, 201, "")
	gid := strconv.FormatInt(num(r, "id"), 10)
	for role, a := range w.roles {
		r := a.do("GET", w.pa+"/gifts/"+gid, nil, nil)
		if granted[permRead][role] {
			expect(t, "get as "+role, r, 200, "")
		} else {
			expect(t, "get as "+role, r, 403, httpx.CodeForbidden)
		}
	}
	expect(t, "get from B", w.outsider.do("GET", w.pa+"/gifts/"+gid, nil, nil), 404, httpx.CodeNotFound)
	expect(t, "unknown gift", o.do("GET", w.pa+"/gifts/999999", nil, nil), 404, httpx.CodeNotFound)

	// The amount cap.
	expect(t, "over 10^12", o.do("POST", w.pa+"/gifts", map[string]any{"direction": "given", "counterpartyId": cp, "amountMinor": 1_000_000_000_001}, nil), 422, httpx.CodeValidationFailed)

	// Search: name, occasion, note; any case; wildcards are literal; totals follow.
	r = o.do("POST", w.pa+"/gifts", map[string]any{"direction": "received", "counterparty": map[string]any{"name": "Gʻulom Aka"}, "amountMinor": 30, "note": "sunnat"}, nil)
	expect(t, "gift 2", r, 201, "")
	expect(t, "gift 3", o.do("POST", w.pa+"/gifts", map[string]any{"direction": "given", "counterpartyId": cp, "amountMinor": 500, "note": "Sunnat toʻyi"}, nil), 201, "")
	search := func(q string) (int, float64, float64) {
		t.Helper()
		r := o.do("GET", w.pa+"/gifts?q="+url.QueryEscape(q), nil, nil)
		expect(t, "search "+q, r, 200, "")
		var given, received float64
		for _, tt := range r.body["totals"].([]any) {
			m := tt.(map[string]any)
			given += m["givenMinor"].(float64)
			received += m["receivedMinor"].(float64)
		}
		return len(r.body["items"].([]any)), given, received
	}
	if n, g, rc := search("SUNNAT"); n != 2 || g != 500 || rc != 30 {
		t.Fatalf("search SUNNAT: %d %v %v", n, g, rc)
	}
	if n, _, rc := search("gʻulom"); n != 1 || rc != 30 {
		t.Fatalf("search by name: %d", n)
	}
	if n, g, _ := search("100%_"); n != 1 || g != 7 {
		t.Fatalf("literal wildcards: %d %v", n, g)
	}
	if n, _, _ := search("%"); n != 1 {
		t.Fatalf("a lone %% matched %d", n)
	}
	expect(t, "long q", o.do("GET", w.pa+"/gifts?q="+strings.Repeat("a", 101), nil, nil), 422, httpx.CodeValidationFailed)

	// clientId: a replay returns 200 and writes nothing, not even a second
	// ledger transaction; a different replay is 409; concurrent replays
	// create one gift.
	txs := func() int64 { return sqlID(t, w.st, "SELECT count(*) FROM transactions WHERE household_id = $1", w.a) }
	key := "8a1f6c0e-2b3d-4e5f-9a6b-7c8d9e0f1a2b"
	body := map[string]any{"direction": "given", "counterpartyId": cp, "amountMinor": 4000, "clientId": key,
		"record": map[string]any{"accountId": w.cashA, "categoryId": w.foodA}}
	t0 := txs()
	var wg sync.WaitGroup
	var mu sync.Mutex
	statuses := map[int]int{}
	ids := map[float64]bool{}
	for range 8 {
		wg.Go(func() {
			r := o.do("POST", w.pa+"/gifts", body, nil)
			mu.Lock()
			defer mu.Unlock()
			statuses[r.status]++
			ids[r.body["id"].(float64)] = true
		})
	}
	wg.Wait()
	if statuses[201] != 1 || statuses[200] != 7 || len(ids) != 1 || txs() != t0+1 {
		t.Fatalf("concurrent replays: %v, %d ids, %d transactions", statuses, len(ids), txs()-t0)
	}
	body["amountMinor"] = 4001
	expect(t, "different replay", o.do("POST", w.pa+"/gifts", body, nil), 409, httpx.CodeConflict)
	if txs() != t0+1 {
		t.Fatal("a refused replay wrote a transaction")
	}
	inline := map[string]any{"direction": "received", "counterparty": map[string]any{"name": "Yangi odam"}, "amountMinor": 9,
		"clientId": "1b2c3d4e-5f60-4718-8293-a4b5c6d7e8f9"}
	expect(t, "inline", o.do("POST", w.pa+"/gifts", inline, nil), 201, "")
	expect(t, "inline replay", o.do("POST", w.pa+"/gifts", inline, nil), 200, "")
	expect(t, "clientId on update", o.do("PATCH", w.pa+"/gifts/"+gid, map[string]any{"clientId": key}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "bad clientId", o.do("POST", w.pa+"/gifts", map[string]any{"direction": "given", "counterpartyId": cp, "amountMinor": 1, "clientId": "x"}, nil), 422, httpx.CodeValidationFailed)
}

// TestGiftPagesOnOneDate: many gifts on the same date page without loss or
// repetition (the id breaks the ties).
func TestGiftPagesOnOneDate(t *testing.T) {
	w := newWorld(t)
	cp := w.freshCounterparty()
	sqlID(t, w.st, `WITH ins AS (
		INSERT INTO gift_records (household_id, direction, counterparty_id, occurred_on, amount_minor, currency, created_by)
		SELECT $1, 'given', $2, DATE '2026-03-08', g, 'UZS', $3 FROM generate_series(1, 237) g
		RETURNING 1) SELECT count(*) FROM ins`, w.a, cp, w.owner.memberID)
	seen := map[float64]bool{}
	cursor := ""
	for pages := 0; ; pages++ {
		path := w.pa + "/gifts?limit=50"
		if cursor != "" {
			path += "&cursor=" + url.QueryEscape(cursor)
		}
		r := w.owner.do("GET", path, nil, nil)
		expect(t, "page", r, 200, "")
		var last float64 = 1 << 53
		for _, it := range r.body["items"].([]any) {
			id := it.(map[string]any)["id"].(float64)
			if seen[id] || id >= last {
				t.Fatalf("page %d: id %v out of order or repeated", pages, id)
			}
			seen[id], last = true, id
		}
		next, _ := r.body["nextCursor"].(string)
		if next == "" {
			break
		}
		cursor = next
	}
	if len(seen) != 237 {
		t.Fatalf("paged %d gifts", len(seen))
	}
}
