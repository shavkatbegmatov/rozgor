package app

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
)

func TestSendTransactionsCSV(t *testing.T) {
	w := newPlanWorld(t)
	path := w.pa + "/export/transactions/send"
	body := map[string]any{"from": "2026-02-01T00:00:00+05:00", "to": "2026-03-01T00:00:00+05:00"}

	r := w.owner.do("POST", path, body, nil)
	expect(t, "owner", r, 202, "")
	var payload []byte
	if err := w.st.Pool.QueryRow(context.Background(),
		"SELECT payload FROM notifications WHERE household_id = $1 AND user_id = $2 AND kind = 'export_csv' AND chat_id IS NULL ORDER BY id DESC LIMIT 1",
		w.a, w.owner.userID).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	var p notify.ExportCSVPayload
	if err := json.Unmarshal(payload, &p); err != nil || p.HouseholdID != w.a ||
		!p.From.Equal(time.Date(2026, 1, 31, 19, 0, 0, 0, time.UTC)) || !p.To.Equal(time.Date(2026, 2, 28, 19, 0, 0, 0, time.UTC)) {
		t.Fatalf("payload %s: %v", payload, err)
	}
	// Roles: whoever reads the ledger; a child cannot; another household: 404.
	for role, a := range w.roles {
		want := 202
		if role == "child" {
			want = 403
		}
		expect(t, "as "+role, a.do("POST", path, body, nil), want, "")
	}
	expect(t, "outsider", w.outsider.do("POST", path, body, nil), 404, httpx.CodeNotFound)
	// The same range rules as the download (checked before the rate limit).
	for name, b := range map[string]map[string]any{
		"missing to": {"from": "2026-02-01T00:00:00Z"},
		"reversed":   {"from": "2026-03-01T00:00:00Z", "to": "2026-02-01T00:00:00Z"},
		"too long":   {"from": "2024-01-01T00:00:00Z", "to": "2026-01-01T00:00:00Z"},
		"not a time": {"from": "2026-02-01", "to": "2026-03-01"},
	} {
		expect(t, name, w.owner.do("POST", path, b, nil), 422, httpx.CodeValidationFailed)
	}
	// Three a minute per user: the owner has used one. A repeat while the
	// first waits answers 202 but queues nothing (one pending per user and
	// household: every export streams the whole range).
	expect(t, "second", w.owner.do("POST", path, body, nil), 202, "")
	expect(t, "third", w.owner.do("POST", path, body, nil), 202, "")
	if n := sqlID(t, w.st, "SELECT count(*) FROM notifications WHERE household_id = $1 AND user_id = $2 AND kind = 'export_csv'", w.a, w.owner.userID); n != 1 {
		t.Fatalf("%d exports queued for one user", n)
	}
	r = w.owner.do("POST", path, body, nil)
	expect(t, "fourth", r, 429, httpx.CodeRateLimited)
	if r.header.Get("Retry-After") == "" {
		t.Fatal("no Retry-After")
	}
	expect(t, "another user is not limited", w.roles["adult"].do("POST", path, body, nil), 202, "")

	// Excel: its own pending key (a CSV on its way does not swallow it), the
	// format in the payload; an unknown format is refused.
	// (The adult and the proxy have each sent a CSV above.)
	xlsx := map[string]any{"from": body["from"], "to": body["to"], "format": "xlsx"}
	expect(t, "xlsx after csv", w.roles["adult"].do("POST", path, xlsx, nil), 202, "")
	expect(t, "xlsx", w.roles["proxy"].do("POST", path, xlsx, nil), 202, "")
	expect(t, "xlsx again", w.roles["proxy"].do("POST", path, xlsx, nil), 202, "")
	for _, role := range []string{"adult", "proxy"} {
		var formats string
		if err := w.st.Pool.QueryRow(context.Background(),
			"SELECT string_agg(coalesce(payload->>'format', 'csv'), ',' ORDER BY id) FROM notifications WHERE household_id = $1 AND user_id = $2 AND kind = 'export_csv'",
			w.a, w.roles[role].userID).Scan(&formats); err != nil {
			t.Fatal(err)
		}
		if formats != "csv,xlsx" {
			t.Fatalf("%s's exports: %s", role, formats)
		}
	}
	for name, f := range map[string]any{"pdf": "pdf", "empty": "", "number": 1} {
		b := map[string]any{"from": body["from"], "to": body["to"], "format": f}
		r := w.roles["viewer"].do("POST", path, b, nil)
		if name == "number" {
			expect(t, "format "+name, r, 400, httpx.CodeBadRequest)
			continue
		}
		expect(t, "format "+name, r, 422, httpx.CodeValidationFailed)
	}

	// Without the bot: 503.
	srv, _, _ := newServer(t, devEnv, fakeBot(""))
	o := signIn(t, srv, "Botsiz")
	r = o.do("POST", "/api/v1/households", map[string]any{"name": "C uy"}, nil)
	expect(t, "create C", r, 201, "")
	expect(t, "no bot", o.do("POST", "/api/v1/households/"+strconv.FormatInt(num(r, "id"), 10)+"/export/transactions/send", body, nil),
		503, httpx.CodeTelegramNotConfigured)
}

func TestLimitReachedNamesTheLimit(t *testing.T) {
	w := newPlanWorld(t)
	sqlID(t, w.st, `WITH ins AS (INSERT INTO accounts (household_id, name, type, currency)
		SELECT $1, 'x' || g, 'cash', 'UZS' FROM generate_series(1, 100 - (SELECT count(*) FROM accounts WHERE household_id = $1)::int) g
		RETURNING 1) SELECT count(*) FROM ins`, w.a)
	r := w.owner.do("POST", w.pa+"/goals", map[string]any{"title": "Haj", "targetMinor": 1000, "newAccount": map[string]any{"name": "Haj uchun"}}, nil)
	expect(t, "goal with a new account at the account limit", r, 409, httpx.CodeLimitReached)
	e, _ := r.body["error"].(map[string]any)
	d, _ := e["details"].(map[string]any)
	if d["limit"] != "accounts" || d["max"] != float64(100) {
		t.Fatalf("details: %s", r.raw)
	}
	r = w.owner.do("POST", w.pa+"/accounts", map[string]any{"name": "Yana", "type": "cash"}, nil)
	expect(t, "account at the limit", r, 409, httpx.CodeLimitReached)
	if e, _ := r.body["error"].(map[string]any); e["details"].(map[string]any)["limit"] != "accounts" {
		t.Fatalf("details: %s", r.raw)
	}
}

func TestBudgetsIncludeArchived(t *testing.T) {
	w := newPlanWorld(t)
	o := w.owner
	cat := w.freshCategory()
	r := o.do("POST", w.pa+"/budgets", map[string]any{"categoryId": cat, "amountMinor": 1000}, nil)
	expect(t, "budget", r, 201, "")
	old := num(r, "id")
	expect(t, "spend", o.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 300, "accountId": w.cashA, "categoryId": cat}, nil), 201, "")
	expect(t, "archive", o.do("PATCH", w.pa+"/budgets/"+strconv.FormatInt(old, 10), map[string]any{"archived": true}, nil), 200, "")

	find := func(r resp, id int64) map[string]any {
		for _, it := range r.body["items"].([]any) {
			if b := it.(map[string]any); int64(b["id"].(float64)) == id {
				return b
			}
		}
		return nil
	}
	if b := find(o.do("GET", w.pa+"/budgets", nil, nil), old); b != nil {
		t.Fatalf("archived listed by default: %v", b)
	}
	r = o.do("GET", w.pa+"/budgets?includeArchived=true", nil, nil)
	b := find(r, old)
	if b == nil || b["archived"] != true || b["spentMinor"] != float64(300) || b["remainingMinor"] != float64(700) || b["percent"] != float64(30) {
		t.Fatalf("includeArchived: %s", r.raw)
	}
	if items := r.body["items"].([]any); items[len(items)-1].(map[string]any)["archived"] != true {
		t.Fatalf("archived ones come after the active: %s", r.raw)
	}
	expect(t, "bad flag", o.do("GET", w.pa+"/budgets?includeArchived=yes", nil, nil), 422, httpx.CodeValidationFailed)
	expect(t, "viewer", w.roles["viewer"].do("GET", w.pa+"/budgets?includeArchived=true", nil, nil), 200, "")
	if r := w.owner.do("GET", w.pb+"/budgets?includeArchived=true", nil, nil); r.status != 404 {
		t.Fatalf("B's budgets: %d", r.status)
	}

	// Restoring while another active budget has the same key: 409; after
	// archiving that one, the restore works.
	r = o.do("POST", w.pa+"/budgets", map[string]any{"categoryId": cat, "amountMinor": 2000}, nil)
	expect(t, "replacement", r, 201, "")
	repl := num(r, "id")
	expect(t, "restore over an active one", o.do("PATCH", w.pa+"/budgets/"+strconv.FormatInt(old, 10), map[string]any{"archived": false}, nil), 409, httpx.CodeConflict)
	expect(t, "archive the replacement", o.do("PATCH", w.pa+"/budgets/"+strconv.FormatInt(repl, 10), map[string]any{"archived": true}, nil), 200, "")
	r = o.do("PATCH", w.pa+"/budgets/"+strconv.FormatInt(old, 10), map[string]any{"archived": false}, nil)
	expect(t, "restore", r, 200, "")
	if r.body["archived"] != false {
		t.Fatalf("restored: %s", r.raw)
	}
}
