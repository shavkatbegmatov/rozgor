package app

import (
	"strconv"
	"testing"
	"time"
)

// TestGapsAPI: the gap endpoints over HTTP in the circle world (A and B in
// circle X, C in circle Y; A has a member of every role).
func TestGapsAPI(t *testing.T) {
	w := newCircleWorld(t)
	loc, _ := time.LoadLocation("Asia/Tashkent")
	y, m, _ := time.Now().In(loc).Date()
	start := time.Date(y, m+1, 1, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
	gaps := w.px() + "/gaps"

	r := w.a.do("POST", gaps, map[string]any{"title": "Gap", "householdId": w.ha, "contributionMinor": 100_000,
		"startsOn": start, "queue": []int64{w.ha, w.hb}}, nil)
	expect(t, "create", r, 201, "")
	privateBody(t, "created gap", r)
	id := num(r, "id")
	gap := gaps + "/" + strconv.FormatInt(id, 10)
	if r.body["potMinor"] != float64(100_000) || r.body["currentRound"] != float64(1) {
		t.Fatalf("created %s", r.raw)
	}
	expect(t, "monthly on the 29th", w.a.do("POST", gaps, map[string]any{"title": "Gap", "householdId": w.ha,
		"contributionMinor": 1, "startsOn": "2027-01-29", "queue": []int64{w.ha, w.hb}}, nil), 422, "validation_failed")
	expect(t, "no queue", w.a.do("POST", gaps, map[string]any{"title": "Gap", "householdId": w.ha,
		"contributionMinor": 1, "startsOn": start}, nil), 422, "validation_failed")

	// B sees it (labels only); another circle's household and A's proxy,
	// viewer and child do not.
	r = w.b.do("GET", gap, nil, nil)
	expect(t, "B gets", r, 200, "")
	privateBody(t, "gap for B", r)
	r = w.b.do("GET", gaps, nil, nil)
	expect(t, "B lists", r, 200, "")
	if items, _ := r.body["items"].([]any); len(items) != 1 {
		t.Fatalf("list %s", r.raw)
	}
	for name, who := range map[string]actor{"C": w.c, "proxy": w.roles["proxy"], "viewer": w.roles["viewer"], "child": w.roles["child"]} {
		expect(t, name+" gets", who.do("GET", gap, nil, nil), 404, "not_found")
		expect(t, name+" lists", who.do("GET", gaps, nil, nil), 404, "not_found")
		expect(t, name+" pays", who.do("POST", gap+"/payments", map[string]any{"round": 2, "fromHouseholdId": w.ha, "toHouseholdId": w.hb}, nil),
			404, "not_found")
		expect(t, name+" closes", who.do("PATCH", gap, map[string]any{"closed": true}, nil), 404, "not_found")
	}
	expect(t, "C pays for C", w.c.do("POST", gap+"/payments", map[string]any{"round": 1, "fromHouseholdId": w.hc, "toHouseholdId": w.ha}, nil),
		404, "not_found")
	expect(t, "C's own circle", w.c.do("GET", "/api/v1/circles/"+strconv.FormatInt(w.y, 10)+"/gaps/"+strconv.FormatInt(id, 10), nil, nil),
		404, "not_found")

	// B pays round 1 (to A) and records it in its ledger; a repeat answers the
	// same payment. The payer names the recipient it was shown: another one is
	// refused, nothing is recorded; no recipient at all is 422; "record" takes
	// an account only (no category: it is a transfer, not an expense).
	r = w.b.do("POST", gap+"/payments", map[string]any{"round": 1, "fromHouseholdId": w.hb, "toHouseholdId": w.hc}, nil)
	expect(t, "B pays the wrong recipient", r, 409, "conflict")
	if e, _ := r.body["error"].(map[string]any); e["details"].(map[string]any)["reason"] != "recipient_changed" {
		t.Fatalf("reason: %s", r.raw)
	}
	expect(t, "no recipient", w.b.do("POST", gap+"/payments", map[string]any{"round": 1, "fromHouseholdId": w.hb}, nil), 422, "validation_failed")
	expect(t, "record with a category", w.b.do("POST", gap+"/payments", map[string]any{"round": 1, "fromHouseholdId": w.hb, "toHouseholdId": w.ha,
		"record": map[string]any{"accountId": w.cashB, "categoryId": w.foodB}}, nil), 400, "")
	expectField(t, "record without an account", w.b.do("POST", gap+"/payments", map[string]any{"round": 1, "fromHouseholdId": w.hb,
		"toHouseholdId": w.ha, "record": map[string]any{}}, nil), "record.accountId", "required")
	expect(t, "record into A's account", w.b.do("POST", gap+"/payments", map[string]any{"round": 1, "fromHouseholdId": w.hb,
		"toHouseholdId": w.ha, "record": map[string]any{"accountId": w.cashA}}, nil), 404, "not_found")
	r = w.b.do("POST", gap+"/payments", map[string]any{"round": 1, "fromHouseholdId": w.hb, "toHouseholdId": w.ha, "note": "naqd",
		"record": map[string]any{"accountId": w.cashB}}, nil)
	expect(t, "B pays", r, 201, "")
	entry := num(r, "id")
	r = w.b.do("GET", gap, nil, nil)
	if la := ownGapAccounts(t, "B", r, w.hb); len(la) != 1 || la[0]["balanceMinor"] != float64(100_000) || la[0]["name"] != "Gap: Gap" {
		t.Fatalf("B's gap account: %s", r.raw)
	}
	if la := ownGapAccounts(t, "A", w.a.do("GET", gap, nil, nil), w.ha); len(la) != 0 {
		t.Fatalf("A sees %v", la)
	}
	if r = w.b.do("POST", gap+"/payments", map[string]any{"round": 1, "fromHouseholdId": w.hb, "toHouseholdId": w.ha}, nil); r.status != 200 || num(r, "id") != entry {
		t.Fatalf("repeat: %d %s", r.status, r.raw)
	}
	expect(t, "B for A", w.b.do("POST", gap+"/payments", map[string]any{"round": 2, "fromHouseholdId": w.ha, "toHouseholdId": w.hb}, nil), 403, "forbidden")
	expect(t, "the recipient pays", w.a.do("POST", gap+"/payments", map[string]any{"round": 1, "fromHouseholdId": w.ha, "toHouseholdId": w.ha}, nil),
		422, "validation_failed")
	expect(t, "no round", w.a.do("POST", gap+"/payments", map[string]any{"fromHouseholdId": w.ha, "toHouseholdId": w.hb}, nil), 422, "validation_failed")
	pot := w.px() + "/pots/" + strconv.FormatInt(id, 10)
	expect(t, "a pot entry in a gap", w.a.do("POST", pot+"/entries", map[string]any{"kind": "expense", "fromHouseholdId": w.ha, "amountMinor": 5}, nil),
		409, "conflict")
	expect(t, "the gap as a pot", w.a.do("PATCH", pot, map[string]any{"title": "x"}, nil), 409, "conflict")
	if r = w.a.do("GET", pot, nil, nil); r.status != 200 || r.body["kind"] != "gap" {
		t.Fatalf("getPot: %s", r.raw)
	}
	r = w.a.do("GET", w.px()+"/pots", nil, nil)
	for _, it := range r.body["items"].([]any) {
		if it.(map[string]any)["kind"] == "gap" {
			t.Fatalf("listPots lists the gap: %s", r.raw)
		}
	}

	// A's adult confirms it through the pot entry endpoint: round 1 is paid.
	r = w.roles["adult"].do("GET", gap, nil, nil)
	rounds := r.body["rounds"].([]any)
	p := rounds[0].(map[string]any)["payments"].([]any)[0].(map[string]any)
	if p["status"] != "pending" || p["canConfirm"] != true {
		t.Fatalf("payment for A's adult: %v", p)
	}
	confirm := pot + "/entries/" + strconv.FormatInt(entry, 10) + "/confirm"
	expectField(t, "gapRecord on a rejection", w.roles["adult"].do("POST", confirm,
		map[string]any{"accept": false, "updatedAt": p["updatedAt"], "gapRecord": map[string]any{"accountId": w.cashA}}, nil), "gapRecord", "not_allowed")
	expect(t, "gapRecord with a category", w.roles["adult"].do("POST", confirm,
		map[string]any{"accept": true, "gapRecord": map[string]any{"accountId": w.cashA, "categoryId": w.foodA}}, nil), 400, "")
	expect(t, "confirm", w.roles["adult"].do("POST", confirm,
		map[string]any{"accept": true, "updatedAt": p["updatedAt"], "gapRecord": map[string]any{"accountId": w.cashA}}, nil), 200, "")
	r = w.a.do("GET", gap, nil, nil)
	privateBody(t, "gap for A", r)
	if la := ownGapAccounts(t, "A", r, w.ha); len(la) != 1 || la[0]["balanceMinor"] != float64(-100_000) {
		t.Fatalf("A's gap account: %s", r.raw)
	}
	r = w.b.do("GET", gap, nil, nil)
	if r.body["paidRounds"] != float64(1) || r.body["rounds"].([]any)[0].(map[string]any)["state"] != "paid" {
		t.Fatalf("after confirming: %s", r.raw)
	}
	if n := sqlID(t, w.st, "SELECT count(*) FROM notifications WHERE kind = 'circle_gap_paid' AND household_id = $1", w.ha); n == 0 {
		t.Fatal("no round-paid notice")
	}

	// Only the opener (or the admin) changes it; an empty patch is refused.
	expect(t, "B renames", w.b.do("PATCH", gap, map[string]any{"title": "x"}, nil), 403, "forbidden")
	expect(t, "empty patch", w.a.do("PATCH", gap, map[string]any{}, nil), 422, "validation_failed")
	expect(t, "round 1 moves", w.a.do("PATCH", gap, map[string]any{"queue": []int64{w.hb, w.ha}}, nil), 422, "validation_failed")
	// Half done (round 1 paid, round 2 not): closing would drop what A owes B.
	r = w.a.do("PATCH", gap, map[string]any{"closed": true}, nil)
	expect(t, "close in the middle", r, 409, "conflict")
	if e, _ := r.body["error"].(map[string]any); e["details"].(map[string]any)["reason"] != "unfinished" {
		t.Fatalf("reason: %s", r.raw)
	}
	// A gap without payments is cancelled.
	r = w.a.do("POST", gaps, map[string]any{"title": "Ikkinchi", "householdId": w.ha, "contributionMinor": 5_000,
		"period": "weekly", "remindDaysBefore": 6, "startsOn": start, "queue": []int64{w.hb, w.ha}}, nil)
	expect(t, "second gap", r, 201, "")
	second := gaps + "/" + strconv.FormatInt(num(r, "id"), 10)
	expect(t, "weekly remind 7", w.a.do("PATCH", second, map[string]any{"remindDaysBefore": 7}, nil), 422, "validation_failed")
	r = w.a.do("PATCH", second, map[string]any{"title": "Bekor", "closed": true}, nil)
	expect(t, "cancel", r, 200, "")
	if r.body["closed"] != true || r.body["title"] != "Bekor" {
		t.Fatalf("closed %s", r.raw)
	}
	expectArchivedField(t, "pay a closed gap", w.a.do("POST", second+"/payments",
		map[string]any{"round": 1, "fromHouseholdId": w.ha, "toHouseholdId": w.hb}, nil), "gapId")
	r = w.a.do("GET", gaps+"?state=closed", nil, nil)
	if items, _ := r.body["items"].([]any); r.status != 200 || len(items) != 1 {
		t.Fatalf("closed list %s", r.raw)
	}
}

// ownGapAccounts returns a gap detail's ledgerAccounts, failing when one
// belongs to a household other than own (the caller's).
func ownGapAccounts(t *testing.T, who string, r resp, own ...int64) []map[string]any {
	t.Helper()
	if r.status != 200 {
		t.Fatalf("%s gets the gap: %d %s", who, r.status, r.raw)
	}
	list, ok := r.body["ledgerAccounts"].([]any)
	if !ok {
		t.Fatalf("%s: no ledgerAccounts array: %s", who, r.raw)
	}
	out := make([]map[string]any, 0, len(list))
	for _, v := range list {
		a := v.(map[string]any)
		mine := false
		for _, h := range own {
			mine = mine || a["householdId"] == float64(h)
		}
		if !mine {
			t.Fatalf("%s sees another household's gap account: %s", who, r.raw)
		}
		out = append(out, a)
	}
	return out
}
