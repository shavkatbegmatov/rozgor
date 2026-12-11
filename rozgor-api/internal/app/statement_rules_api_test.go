package app

import (
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

var ruleSeq atomic.Int64

// freshStatementRule is a new rule of A (any account, food) saved by the
// owner; each has its own text.
func (w *world) freshStatementRule() int64 {
	r := w.owner.do("POST", w.pa+"/statement-rules", w.ruleBody(), nil)
	expect(w.t, "fresh statement rule", r, 201, "")
	return num(r, "id")
}

// ruleBody is a save body with a text no rule of the world has yet.
func (w *world) ruleBody() map[string]any {
	return map[string]any{"kind": "expense", "match": "contains",
		"text": "Qoida " + strconv.FormatInt(ruleSeq.Add(1), 10), "categoryId": w.foodA}
}

func TestStatementRulesRolesAndIsolation(t *testing.T) {
	w := newWorld(t)
	path := func(rule int64) string { return w.pa + "/statement-rules/" + strconv.FormatInt(rule, 10) }
	cases := []struct {
		name string
		ok   int
		prep func() request
	}{
		{"list statement rules", 200, func() request { return request{"GET", w.pa + "/statement-rules", nil} }},
		{"save statement rule", 201, func() request { return request{"POST", w.pa + "/statement-rules", w.ruleBody()} }},
		{"update statement rule", 200, func() request {
			return request{"PATCH", path(w.freshStatementRule()), map[string]any{"match": "exact"}}
		}},
		{"delete statement rule", 204, func() request { return request{"DELETE", path(w.freshStatementRule()), nil} }},
	}
	actors := map[string]actor{"owner": w.owner}
	for role, a := range w.roles {
		actors[role] = a
	}
	for _, c := range cases {
		for role, a := range actors {
			req := c.prep()
			r := a.do(req.method, req.path, req.body, nil)
			expectRole(t, c.name, role, r, granted[permManage][role], c.ok, nil)
		}
		req := c.prep()
		expect(t, c.name+" from another household", w.outsider.do(req.method, req.path, req.body, nil), 404, httpx.CodeNotFound)
	}

	// B's rule through A's path, and A's rule through B's.
	r := w.outsider.do("POST", w.pb+"/statement-rules", map[string]any{"kind": "expense", "match": "exact", "text": "B qoidasi", "categoryId": w.foodB}, nil)
	expect(t, "B's rule", r, 201, "")
	ruleB := num(r, "id")
	expect(t, "patch B's rule via A", w.owner.do("PATCH", path(ruleB), map[string]any{"text": "x"}, nil), 404, httpx.CodeNotFound)
	expect(t, "delete B's rule via A", w.owner.do("DELETE", path(ruleB), nil, nil), 404, httpx.CodeNotFound)
	ruleA := strconv.FormatInt(w.freshStatementRule(), 10)
	expect(t, "patch A's rule via B", w.outsider.do("PATCH", w.pb+"/statement-rules/"+ruleA, map[string]any{"text": "x"}, nil), 404, httpx.CodeNotFound)
	r = w.owner.do("GET", w.pa+"/statement-rules", nil, nil)
	expect(t, "list A", r, 200, "")
	if strings.Contains(r.raw, "B qoidasi") {
		t.Fatalf("A's list shows B's rule: %s", r.raw)
	}

	// Ids of B inside A's body are unknown here, and nothing of B comes back.
	for name, c := range map[string]struct {
		body  map[string]any
		field string
	}{
		"B's category":         {map[string]any{"categoryId": w.foodB}, "categoryId"},
		"B's account":          {map[string]any{"accountId": w.accountB2}, "accountId"},
		"B's transfer account": {map[string]any{"categoryId": nil, "accountId": w.cashA, "transferAccountId": w.accountB2}, "transferAccountId"},
	} {
		body := w.ruleBody()
		for k, v := range c.body {
			body[k] = v
		}
		r := w.owner.do("POST", w.pa+"/statement-rules", body, nil)
		expectField(t, name, r, c.field, "not_found")
		if strings.Contains(r.raw, "B karta") || strings.Contains(r.raw, "Qoida") {
			t.Fatalf("%s: the error tells too much: %s", name, r.raw)
		}
		rule := strconv.FormatInt(w.freshStatementRule(), 10)
		r = w.owner.do("PATCH", w.pa+"/statement-rules/"+rule, c.body, nil)
		expectField(t, name+" in an edit", r, c.field, "not_found")
	}
}

func TestStatementRulesAPI(t *testing.T) {
	w := newWorld(t)
	o := w.owner
	base := w.pa + "/statement-rules"
	path := func(rule int64) string { return base + "/" + strconv.FormatInt(rule, 10) }

	r := o.do("POST", base, map[string]any{"kind": "expense", "match": "exact", "text": "  Korzinka\t Chilonzor ", "categoryId": w.foodA}, nil)
	expect(t, "save", r, 201, "")
	first := num(r, "id")
	want := map[string]any{"id": float64(first), "kind": "expense", "match": "exact", "text": "Korzinka Chilonzor",
		"accountId": nil, "categoryId": float64(w.foodA), "transferAccountId": nil}
	for k, v := range want {
		if got, ok := r.body[k]; !ok || got != v {
			t.Fatalf("save: %s = %v, want %v (%s)", k, got, v, r.raw)
		}
	}
	if len(r.body) != 9 || r.body["createdAt"] == nil || r.body["createdAt"] != r.body["updatedAt"] {
		t.Fatalf("save: %s", r.raw)
	}
	// The same key replaces the target: 200, the same rule.
	r = o.do("POST", base, map[string]any{"kind": "expense", "match": "exact", "text": "KORZINKA CHILONZOR", "accountId": nil,
		"categoryId": nil, "transferAccountId": nil}, nil)
	expectField(t, "save without a target", r, "categoryId", "required")
	r = o.do("POST", base, map[string]any{"kind": "expense", "match": "exact", "text": "KORZINKA CHILONZOR", "categoryId": w.freshCategory()}, nil)
	expect(t, "save again", r, 200, "")
	if num(r, "id") != first || r.body["text"] != "Korzinka Chilonzor" {
		t.Fatalf("save again: %s", r.raw)
	}
	card := w.freshAccount()
	r = o.do("POST", base, map[string]any{"kind": "income", "match": "contains", "text": "Perevod", "accountId": card, "transferAccountId": w.cashA}, nil)
	expect(t, "transfer rule", r, 201, "")
	second := num(r, "id")
	if r.body["categoryId"] != nil || num(r, "transferAccountId") != w.cashA || num(r, "accountId") != card {
		t.Fatalf("transfer rule: %s", r.raw)
	}
	r = o.do("GET", base, nil, nil)
	expect(t, "list", r, 200, "")
	items, _ := r.body["items"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["id"] != float64(first) || items[1].(map[string]any)["id"] != float64(second) {
		t.Fatalf("list: %s", r.raw)
	}

	// The text of a rule is never echoed in an error.
	r = o.do("POST", base, map[string]any{"kind": "expense", "match": "exact", "text": "Maxfiy\u0007izoh", "categoryId": w.foodA}, nil)
	expectField(t, "control character", r, "text", "invalid")
	if strings.Contains(r.raw, "Maxfiy") {
		t.Fatalf("the error echoes the text: %s", r.raw)
	}
	r = o.do("POST", base, map[string]any{"kind": "expense", "match": "contains", "text": "ab", "categoryId": w.foodA}, nil)
	expectField(t, "short contains", r, "text", "too_short")

	// Shapes outside the schema.
	expect(t, "unknown field", o.do("POST", base, map[string]any{"kind": "expense", "match": "exact", "text": "x", "categoryId": w.foodA, "note": "x"}, nil), 400, httpx.CodeBadRequest)
	expect(t, "kind in an edit", o.do("PATCH", path(first), map[string]any{"kind": "income"}, nil), 400, httpx.CodeBadRequest)
	expectField(t, "empty edit", o.do("PATCH", path(first), map[string]any{}, nil), "body", "required")

	// An edit onto another rule's key.
	r = o.do("PATCH", path(second), map[string]any{"kind": nil}, nil)
	expect(t, "kind null in an edit", r, 400, httpx.CodeBadRequest)
	r = o.do("POST", base, map[string]any{"kind": "expense", "match": "exact", "text": "Makro", "categoryId": w.foodA}, nil)
	expect(t, "third rule", r, 201, "")
	third := num(r, "id")
	r = o.do("PATCH", path(third), map[string]any{"text": "korzinka  chilonzor"}, nil)
	expect(t, "collision", r, 409, httpx.CodeRuleExists)
	e, _ := r.body["error"].(map[string]any)
	d, _ := e["details"].(map[string]any)
	if d["ruleId"] != float64(first) || strings.Contains(r.raw, "orzinka") {
		t.Fatalf("collision details: %s", r.raw)
	}
	r = o.do("PATCH", path(third), map[string]any{"text": "Makro Yunusobod", "accountId": card}, nil)
	expect(t, "edit", r, 200, "")
	if r.body["text"] != "Makro Yunusobod" || num(r, "accountId") != card {
		t.Fatalf("edit: %s", r.raw)
	}

	// Archived and another currency.
	old := w.freshCategory()
	expect(t, "archive category", o.do("PATCH", w.pa+"/categories/"+strconv.FormatInt(old, 10), map[string]any{"archived": true}, nil), 200, "")
	expectArchivedField(t, "archived category", o.do("POST", base, map[string]any{"kind": "expense", "match": "exact", "text": "Eski", "categoryId": old}, nil), "categoryId")
	expectArchivedField(t, "archived target of an edit", o.do("PATCH", path(third), map[string]any{"categoryId": old}, nil), "categoryId")
	r = o.do("POST", w.pa+"/accounts", map[string]any{"name": "Dollar", "type": "cash", "currency": "USD"}, nil)
	expect(t, "usd account", r, 201, "")
	usd := num(r, "id")
	expect(t, "currency mismatch", o.do("POST", base, map[string]any{"kind": "expense", "match": "exact", "text": "Valyuta", "accountId": card, "transferAccountId": usd}, nil),
		422, httpx.CodeCurrencyMismatch)

	// The limit.
	sqlExec(t, w, `INSERT INTO statement_rules (household_id, kind, match, text, text_key, category_id, created_by)
		SELECT $1, 'income', 'exact', 'Q' || g, 'q' || g, $2, $3 FROM generate_series(1, 497) g`, w.a, w.salaryA, w.owner.memberID)
	r = o.do("POST", base, w.ruleBody(), nil)
	expect(t, "over the limit", r, 409, httpx.CodeLimitReached)
	e, _ = r.body["error"].(map[string]any)
	d, _ = e["details"].(map[string]any)
	if d["limit"] != "statement_rules" || d["max"] != float64(500) {
		t.Fatalf("limit details: %s", r.raw)
	}
	expect(t, "replace at the limit", o.do("POST", base, map[string]any{"kind": "income", "match": "exact", "text": "q7", "categoryId": w.salaryA}, nil), 200, "")

	expect(t, "delete", o.do("DELETE", path(second), nil, nil), 204, "")
	expect(t, "delete again", o.do("DELETE", path(second), nil, nil), 404, httpx.CodeNotFound)
	expect(t, "edit deleted", o.do("PATCH", path(second), map[string]any{"text": "x"}, nil), 404, httpx.CodeNotFound)
}
