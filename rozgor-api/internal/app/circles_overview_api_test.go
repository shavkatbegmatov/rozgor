package app

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

type overview struct {
	awaiting  []map[string]any
	positions map[string]float64 // "<circleId>/<currency>" → net
	raw       resp
}

func (w *circleWorld) overview(a actor) overview {
	w.t.Helper()
	r := a.do("GET", "/api/v1/circles/overview", nil, nil)
	expect(w.t, "overview", r, 200, "")
	o := overview{positions: map[string]float64{}, raw: r}
	aw, ok1 := r.body["awaiting"].([]any)
	ps, ok2 := r.body["positions"].([]any)
	if !ok1 || !ok2 {
		w.t.Fatalf("overview shape: %s", r.raw)
	}
	for _, x := range aw {
		o.awaiting = append(o.awaiting, x.(map[string]any))
	}
	for _, x := range ps {
		m := x.(map[string]any)
		if m["netMinor"] == float64(0) {
			w.t.Fatalf("a zero position: %s", r.raw)
		}
		o.positions[strconv.FormatInt(int64(m["circleId"].(float64)), 10)+"/"+m["currency"].(string)] = m["netMinor"].(float64)
	}
	return o
}

func (w *circleWorld) myNet(a actor) float64 {
	w.t.Helper()
	r := a.do("GET", w.pp(), nil, nil)
	expect(w.t, "pot", r, 200, "")
	v, _ := r.body["myNetMinor"].(float64)
	return v
}

func TestCirclesOverview(t *testing.T) {
	w := newCircleWorld(t)
	xKey := strconv.FormatInt(w.x, 10) + "/UZS"

	// A: B's pending transfer awaits A; A's position (pending counts) is
	// the pot detail's myNetMinor.
	o := w.overview(w.a)
	if len(o.awaiting) != 1 {
		t.Fatalf("A awaiting: %s", o.raw.raw)
	}
	aw := o.awaiting[0]
	entry := aw["entry"].(map[string]any)
	if int64(aw["circleId"].(float64)) != w.x || aw["circleName"] != "Aka-ukalar" || int64(aw["potId"].(float64)) != w.pot ||
		aw["potTitle"] != "Toʻy" || aw["fromLabel"] != "Kichik uka" || int64(entry["id"].(float64)) != w.transferBA ||
		entry["canConfirm"] != true || entry["canEdit"] != false || entry["createdByName"] != "Botir" {
		t.Fatalf("A awaiting: %s", o.raw.raw)
	}
	if len(o.positions) != 1 || o.positions[xKey] != 200 || w.myNet(w.a) != 200 {
		t.Fatalf("A positions: %v (pot %v)", o.positions, w.myNet(w.a))
	}
	// A's adult acts for A too.
	if o := w.overview(w.roles["adult"]); len(o.awaiting) != 1 || o.positions[xKey] != 200 {
		t.Fatalf("adult: %s", o.raw.raw)
	}
	// B: nothing to decide, the mirror position; nothing of A beyond its label.
	o = w.overview(w.b)
	if len(o.awaiting) != 0 || len(o.positions) != 1 || o.positions[xKey] != -200 || w.myNet(w.b) != -200 {
		t.Fatalf("B: %s", o.raw.raw)
	}
	privateBody(t, "B overview", o.raw)
	privateBody(t, "A overview", w.overview(w.a).raw)
	// C, A's proxy, viewer, child and the leaver: two empty lists.
	for who, a := range map[string]actor{"C": w.c, "proxy": w.roles["proxy"], "viewer": w.roles["viewer"], "child": w.roles["child"], "leaver": w.leaver} {
		if o := w.overview(a); len(o.awaiting) != 0 || len(o.positions) != 0 {
			t.Fatalf("%s: %s", who, o.raw.raw)
		}
	}
	expect(t, "signed out", (&client{t: t, base: w.a.base, http: &http.Client{}}).do("GET", "/api/v1/circles/overview", nil, nil), 401, httpx.CodeUnauthorized)

	// Rejected: out of awaiting and of the positions.
	expect(t, "reject", w.a.do("POST", w.pe(w.transferBA)+"/confirm", map[string]any{"accept": false}, nil), 200, "")
	o = w.overview(w.a)
	if len(o.awaiting) != 0 || o.positions[xKey] != 500 || w.myNet(w.a) != 500 {
		t.Fatalf("after rejecting: %s", o.raw.raw)
	}
	if o := w.overview(w.b); o.positions[xKey] != -500 {
		t.Fatalf("B after rejecting: %s", o.raw.raw)
	}
	// A new pending transfer awaits; a closed pot leaves the positions (the
	// transfer can still be decided).
	r := w.b.do("POST", w.pp()+"/entries", map[string]any{"kind": "transfer", "fromHouseholdId": w.hb, "toHouseholdId": w.ha, "amountMinor": 100}, nil)
	expect(t, "transfer", r, 201, "")
	expect(t, "close", w.a.do("PATCH", w.pp(), map[string]any{"closed": true}, nil), 200, "")
	o = w.overview(w.a)
	if len(o.awaiting) != 1 || len(o.positions) != 0 || o.awaiting[0]["entry"].(map[string]any)["canEdit"] != false {
		t.Fatalf("closed pot: %s", o.raw.raw)
	}
	// An archived circle is left out entirely.
	expect(t, "reopen", w.a.do("PATCH", w.pp(), map[string]any{"closed": false}, nil), 200, "")
	expect(t, "archive", w.a.do("PATCH", w.px(), map[string]any{"archived": true}, nil), 200, "")
	if o := w.overview(w.a); len(o.awaiting) != 0 || len(o.positions) != 0 {
		t.Fatalf("archived circle: %s", o.raw.raw)
	}
}

// TestLeaveReasonsAndRecordedEntries: the 409 of a refused leave names the
// reason; editing or deleting an entry never touches its ledger transaction.
func TestLeaveReasonsAndRecordedEntries(t *testing.T) {
	w := newCircleWorld(t)
	leave := w.px() + "/households/" + strconv.FormatInt(w.hb, 10)
	reason := func(r resp) any {
		e, _ := r.body["error"].(map[string]any)
		d, _ := e["details"].(map[string]any)
		return d["reason"]
	}
	r := w.b.do("DELETE", leave, nil, nil)
	expect(t, "B leaves owing", r, 409, httpx.CodeConflict)
	if reason(r) != "open_position" {
		t.Fatalf("reason: %s", r.raw)
	}
	r = w.a.do("DELETE", leave, nil, nil)
	expect(t, "the admin removes B", r, 409, httpx.CodeConflict)
	if reason(r) != "open_position" {
		t.Fatalf("reason: %s", r.raw)
	}
	// Settle exactly: B's pending 300 + 200 more → position 0, entries remain.
	expect(t, "settle", w.b.do("POST", w.pp()+"/entries", map[string]any{"kind": "transfer", "fromHouseholdId": w.hb, "toHouseholdId": w.ha, "amountMinor": 200}, nil), 201, "")
	r = w.b.do("DELETE", leave, nil, nil)
	if r.status != 409 || reason(r) != "has_entries" {
		t.Fatalf("has entries: %s", r.raw)
	}

	// A's expense was recorded in A's ledger: edit and delete leave it alone.
	tx := sqlID(t, w.st, "SELECT id FROM transactions WHERE household_id = $1 AND type = 'expense' AND amount_minor = 1000", w.ha)
	before := w.a.do("GET", "/api/v1/households/"+strconv.FormatInt(w.ha, 10)+"/transactions/"+strconv.FormatInt(tx, 10), nil, nil)
	expect(t, "ledger tx", before, 200, "")
	expect(t, "edit entry", w.a.do("PATCH", w.pe(w.expenseA), map[string]any{"amountMinor": 1500, "note": "yangi"}, nil), 200, "")
	after := w.a.do("GET", "/api/v1/households/"+strconv.FormatInt(w.ha, 10)+"/transactions/"+strconv.FormatInt(tx, 10), nil, nil)
	if after.raw != before.raw {
		t.Fatalf("edit touched the transaction:\n%s\n%s", before.raw, after.raw)
	}
	expect(t, "delete entry", w.a.do("DELETE", w.pe(w.expenseA), nil, nil), 204, "")
	after = w.a.do("GET", "/api/v1/households/"+strconv.FormatInt(w.ha, 10)+"/transactions/"+strconv.FormatInt(tx, 10), nil, nil)
	if after.raw != before.raw {
		t.Fatalf("delete touched the transaction:\n%s\n%s", before.raw, after.raw)
	}
}
