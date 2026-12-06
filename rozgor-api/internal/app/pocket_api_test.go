package app

import (
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

// ── Choʻntak puli ───────────────────────────────────────────────────────────
//
// The server runs on the real clock: every due date the tests send is the
// one the server returned (nextDueOn), never a fixed date.

// pocketBody is a weekly (Monday) rule from the parent's card into wallet.
func (w *kidsWorld) pocketBody(wallet int64) map[string]any {
	return map[string]any{"accountId": w.parentCard, "toAccountId": wallet, "amountMinor": 500_000,
		"frequency": "weekly", "weekday": 1, "note": "choʻntak"}
}

// freshPocket is a new rule into the kid's wallet, created by the owner: its
// id and next due date.
func (w *kidsWorld) freshPocket() (int64, string) {
	r := w.owner.do("POST", w.pa+"/pocket-money", w.pocketBody(w.kidCash), nil)
	expect(w.t, "fresh pocket rule", r, 201, "")
	due, _ := r.body["nextDueOn"].(string)
	return num(r, "id"), due
}

// TestPocketMoneyRolesAndIsolation runs every pocket money endpoint as every
// role of household A (a child: 403) and as the owner of household B (404).
func TestPocketMoneyRolesAndIsolation(t *testing.T) {
	w := newKidsWorld(t)
	id := func(v int64) string { return strconv.FormatInt(v, 10) }
	path := func(rule int64) string { return w.pa + "/pocket-money/" + id(rule) }
	cases := []struct {
		name string
		perm perm
		ok   int
		prep func() request
	}{
		{"list pocket money", permRead, 200, func() request { return request{"GET", w.pa + "/pocket-money?includeArchived=true", nil} }},
		{"create pocket money", permManage, 201, func() request { return request{"POST", w.pa + "/pocket-money", w.pocketBody(w.kidCash)} }},
		{"update pocket money", permManage, 200, func() request {
			rule, _ := w.freshPocket()
			return request{"PATCH", path(rule), map[string]any{"paused": true, "amountMinor": 700_000}}
		}},
		{"pay pocket money", permManage, 201, func() request {
			rule, due := w.freshPocket()
			return request{"POST", path(rule) + "/pay", map[string]any{"dueOn": due}}
		}},
		{"skip pocket money", permManage, 200, func() request {
			rule, due := w.freshPocket()
			return request{"POST", path(rule) + "/skip", map[string]any{"dueOn": due}}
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
			expectRole(t, c.name, role, r, granted[c.perm][role], c.ok, nil)
		}
		req := c.prep()
		expect(t, c.name+" from another household", w.outsider.do(req.method, req.path, req.body, nil), 404, httpx.CodeNotFound)
	}
}

func TestPocketMoneyAPI(t *testing.T) {
	w := newKidsWorld(t)
	o := w.owner
	id := func(v int64) string { return strconv.FormatInt(v, 10) }

	// Validation and foreign ids.
	body := func(edit map[string]any) map[string]any {
		b := w.pocketBody(w.kidCash)
		for k, v := range edit {
			if v == nil {
				delete(b, k)
				continue
			}
			b[k] = v
		}
		return b
	}
	for name, c := range map[string]struct {
		edit        map[string]any
		status      int
		code, field string
		fieldReason string
	}{
		"no wallet":           {map[string]any{"toAccountId": nil}, 422, httpx.CodeValidationFailed, "toAccountId", "required"},
		"parent as wallet":    {map[string]any{"toAccountId": w.parentCash}, 422, httpx.CodeValidationFailed, "toAccountId", "not_child"},
		"wallet as source":    {map[string]any{"accountId": w.sibCash}, 422, httpx.CodeValidationFailed, "accountId", "child_wallet"},
		"same account":        {map[string]any{"accountId": w.kidCash}, 422, httpx.CodeValidationFailed, "toAccountId", "same_account"},
		"weekday for monthly": {map[string]any{"frequency": "monthly", "dayOfMonth": 5}, 422, httpx.CodeValidationFailed, "weekday", "not_allowed"},
		"B's wallet":          {map[string]any{"toAccountId": w.cashB}, 404, httpx.CodeNotFound, "", ""},
		"B's source":          {map[string]any{"accountId": w.accountB2}, 404, httpx.CodeNotFound, "", ""},
		"unknown field":       {map[string]any{"evil": 1}, 400, httpx.CodeBadRequest, "", ""},
		"paused on create":    {map[string]any{"paused": true}, 400, httpx.CodeBadRequest, "", ""},
	} {
		r := o.do("POST", w.pa+"/pocket-money", body(c.edit), nil)
		expect(t, name, r, c.status, c.code)
		if c.field != "" && !strings.Contains(r.raw, `"`+c.field+`":"`+c.fieldReason+`"`) {
			t.Fatalf("%s: %s", name, r.raw)
		}
	}

	// Create → pay → pay again → wrong date → skip.
	r := o.do("POST", w.pa+"/pocket-money", w.pocketBody(w.kidCash), nil)
	expect(t, "create", r, 201, "")
	rule, due := num(r, "id"), r.body["nextDueOn"].(string)
	if r.body["childMemberId"] != float64(w.kid.memberID) || r.body["currency"] != "UZS" || r.body["paused"] != false ||
		r.body["lastPaidOn"] != nil || r.body["weekday"] != float64(1) || r.body["dayOfMonth"] != nil {
		t.Fatalf("created: %s", r.raw)
	}
	// Due today (a Monday) or later: at most one due date so far.
	if c, ok := r.body["dueCount"].(float64); !ok || c > 1 || (c == 1) != (r.body["latestDueOn"] == due) || (c == 0) != (r.body["latestDueOn"] == nil) {
		t.Fatalf("due count: %s", r.raw)
	}
	path := w.pa + "/pocket-money/" + id(rule)
	expect(t, "pay without a date", o.do("POST", path+"/pay", map[string]any{}, nil), 422, httpx.CodeValidationFailed)
	r = o.do("POST", path+"/pay", map[string]any{"dueOn": due}, nil)
	expect(t, "pay", r, 201, "")
	tx := r.body["transaction"].(map[string]any)
	rl := r.body["rule"].(map[string]any)
	if r.body["created"] != true || r.body["skipped"] != float64(0) || tx["type"] != "transfer" || tx["purpose"] != "allowance" || tx["confirmStatus"] != "none" ||
		tx["toAccountId"] != float64(w.kidCash) || tx["amountMinor"] != float64(500_000) || rl["lastPaidOn"] != due || rl["nextDueOn"] == due ||
		rl["dueCount"] != float64(0) || rl["latestDueOn"] != nil {
		t.Fatalf("pay: %s", r.raw)
	}
	txID := int64(tx["id"].(float64))
	r = o.do("POST", path+"/pay", map[string]any{"dueOn": due}, nil)
	expect(t, "pay again", r, 200, "")
	if r.body["created"] != false || int64(r.body["transaction"].(map[string]any)["id"].(float64)) != txID {
		t.Fatalf("pay again: %s", r.raw)
	}
	r = o.do("POST", path+"/pay", map[string]any{"dueOn": "2000-01-03"}, nil)
	expect(t, "pay a date the rule is not on", r, 409, httpx.CodeConflict)
	if !strings.Contains(r.raw, `"reason":"moved"`) {
		t.Fatalf("conflict reason: %s", r.raw)
	}
	next := rl["nextDueOn"].(string)
	// «Faqat oxirgisini oʻtkazish» never reaches past today; the flag is pay's only.
	later, err := time.Parse(time.DateOnly, next)
	if err != nil {
		t.Fatal(err)
	}
	r = o.do("POST", path+"/pay", map[string]any{"dueOn": later.AddDate(0, 0, 7).Format(time.DateOnly), "skipEarlier": true}, nil)
	expect(t, "skip ahead to a future date", r, 422, httpx.CodeValidationFailed)
	if !strings.Contains(r.raw, `"dueOn":"out_of_range"`) {
		t.Fatalf("future date: %s", r.raw)
	}
	expect(t, "skipEarlier not a boolean", o.do("POST", path+"/pay", map[string]any{"dueOn": next, "skipEarlier": "yes"}, nil), 400, httpx.CodeBadRequest)
	expect(t, "skipEarlier on skip", o.do("POST", path+"/skip", map[string]any{"dueOn": next, "skipEarlier": true}, nil), 400, httpx.CodeBadRequest)
	r = o.do("POST", path+"/skip", map[string]any{"dueOn": next}, nil)
	expect(t, "skip", r, 200, "")
	if r.body["nextDueOn"] == next {
		t.Fatalf("skip did not move: %s", r.raw)
	}
	again := o.do("POST", path+"/skip", map[string]any{"dueOn": next}, nil)
	if again.body["nextDueOn"] != r.body["nextDueOn"] {
		t.Fatalf("skip twice moved twice: %s / %s", r.raw, again.raw)
	}
	expect(t, "empty patch", o.do("PATCH", path, map[string]any{}, nil), 422, httpx.CodeValidationFailed)
	r = o.do("PATCH", path, map[string]any{"paused": true}, nil)
	expect(t, "pause", r, 200, "")
	r = o.do("POST", path+"/pay", map[string]any{"dueOn": r.body["nextDueOn"]}, nil)
	expect(t, "pay paused", r, 409, httpx.CodeConflict)
	if !strings.Contains(r.raw, `"reason":"paused"`) {
		t.Fatalf("paused reason: %s", r.raw)
	}

	// The kid sees the money it got, never the source account's name; the
	// rules themselves are closed to it.
	r = w.kid.do("GET", w.pa+"/transactions/"+id(txID), nil, nil)
	expect(t, "kid reads the transfer", r, 200, "")
	noLeak(t, "kid's view of pocket money", r)
	r = w.kid.do("GET", w.pa+"/accounts", nil, nil)
	noLeak(t, "kid's accounts after pocket money", r)
	expect(t, "kid lists rules", w.kid.do("GET", w.pa+"/pocket-money", nil, nil), 403, httpx.CodeForbidden)

	// B's rule from A's path, A's rule from B's path.
	rb := w.outsider.do("POST", w.pb+"/pocket-money", map[string]any{"accountId": w.cashB, "toAccountId": w.accountB2,
		"amountMinor": 1, "frequency": "weekly", "weekday": 1}, nil)
	expect(t, "B: a wallet that is not a child's", rb, 422, httpx.CodeValidationFailed)
	for name, req := range map[string]request{
		"patch A's rule from B":  {"PATCH", w.pb + "/pocket-money/" + id(rule), map[string]any{"note": "x"}},
		"pay A's rule from B":    {"POST", w.pb + "/pocket-money/" + id(rule) + "/pay", map[string]any{"dueOn": due}},
		"skip A's rule from B":   {"POST", w.pb + "/pocket-money/" + id(rule) + "/skip", map[string]any{"dueOn": due}},
		"patch with B's account": {"PATCH", path, map[string]any{"accountId": w.cashB}},
	} {
		a := w.outsider
		if strings.HasPrefix(name, "patch with") {
			a = o
		}
		expect(t, name, a.do(req.method, req.path, req.body, nil), 404, httpx.CodeNotFound)
	}
}
