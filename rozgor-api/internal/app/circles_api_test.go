package app

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/circle"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// circleWorld: households A, B and C. A and B are in circle X (A admin), C
// in circle Y. A has a member of every role and one who left. X has a pot
// with an expense of A (recorded in A's ledger) and a pending transfer
// B → A. Every secret of a household (its name, its members' names) contains
// "Maxfiy" so a leak is visible in any response body.
type circleWorld struct {
	t            *testing.T
	srv          *httptest.Server
	st           *store.Store
	svc          *circle.Service
	a, b, c      actor // owners
	roles        map[string]actor
	leaver       actor
	ha, hb, hc   int64
	x, y         int64 // circles
	pot          int64 // in X
	expenseA     int64 // entry
	transferBA   int64 // entry, pending
	inviteX      int64
	cashA, foodA int64
	cashB, foodB int64
	salaryB      int64
}

func (w *circleWorld) px() string { return "/api/v1/circles/" + strconv.FormatInt(w.x, 10) }
func (w *circleWorld) pp() string { return w.px() + "/pots/" + strconv.FormatInt(w.pot, 10) }
func (w *circleWorld) pe(id int64) string {
	return w.pp() + "/entries/" + strconv.FormatInt(id, 10)
}

func newCircleWorld(t *testing.T) *circleWorld {
	srv, _, st := newServer(t, devEnv, fakeBot("rozgor_test_bot"))
	w := &circleWorld{t: t, st: st, svc: &circle.Service{Store: st}, roles: map[string]actor{}}
	w.srv = srv
	mk := func(name, household string) (actor, int64) {
		a := signIn(t, srv, name)
		r := a.do("POST", "/api/v1/households", map[string]any{"name": household, "displayName": name}, nil)
		expect(t, "create "+household, r, 201, "")
		a.memberID = num(r, "myMemberId")
		return a, num(r, "id")
	}
	w.a, w.ha = mk("Anvar", "Maxfiy-A uyi")
	w.b, w.hb = mk("Botir", "Maxfiy-B uyi")
	w.c, w.hc = mk("Cesar", "Maxfiy-C uyi")
	for _, role := range []string{"adult", "proxy", "viewer", "child"} {
		name := "Maxfiy" + role
		if role == "adult" {
			name = "Kamola" // an author below: her name is visible as createdByName
		}
		u := signIn(t, srv, name)
		u.memberID = sqlID(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, $3, $4) RETURNING id",
			w.ha, u.userID, role, name)
		w.roles[role] = u
	}
	w.leaver = signIn(t, srv, "Maxfiyketgan")
	w.leaver.memberID = sqlID(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'adult', 'Maxfiyketgan') RETURNING id",
		w.ha, w.leaver.userID)
	w.cashA = sqlID(t, st, "SELECT id FROM accounts WHERE household_id = $1", w.ha)
	w.cashB = sqlID(t, st, "SELECT id FROM accounts WHERE household_id = $1", w.hb)
	w.foodA = sqlID(t, st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'food'", w.ha)
	w.foodB = sqlID(t, st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'food'", w.hb)
	w.salaryB = sqlID(t, st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'salary'", w.hb)

	r := w.a.do("POST", "/api/v1/circles", map[string]any{"name": "Aka-ukalar", "householdId": w.ha, "label": "Katta aka"}, nil)
	expect(t, "create X", r, 201, "")
	w.x = num(r, "id")
	r = w.a.do("POST", w.px()+"/invites", map[string]any{"maxUses": 2}, nil)
	expect(t, "invite to X", r, 201, "")
	w.inviteX = num(r, "id")
	link, _ := r.body["link"].(string)
	if !strings.HasPrefix(link, "https://t.me/rozgor_test_bot?start=circle_") {
		t.Fatalf("link %q", link)
	}
	_, token, _ := strings.Cut(link, "start=circle_")
	label := "Kichik uka"
	if _, err := w.svc.AcceptInvite(context.Background(), token, w.b.userID, w.hb, &label); err != nil {
		t.Fatalf("B joins X: %v", err)
	}
	r = w.c.do("POST", "/api/v1/circles", map[string]any{"name": "Boshqa doira", "householdId": w.hc}, nil)
	expect(t, "create Y", r, 201, "")
	w.y = num(r, "id")
	// A's leaver leaves only now (it saw X before).
	if _, err := st.Pool.Exec(context.Background(), "UPDATE memberships SET left_at = now() WHERE id = $1", w.leaver.memberID); err != nil {
		t.Fatal(err)
	}

	r = w.a.do("POST", w.px()+"/pots", map[string]any{"kind": "event", "title": "Toʻy", "householdId": w.ha,
		"members": []any{map[string]any{"householdId": w.ha, "weight": 1}, map[string]any{"householdId": w.hb, "weight": 1}}}, nil)
	expect(t, "pot in X", r, 201, "")
	w.pot = num(r, "id")
	r = w.a.do("POST", w.pp()+"/entries", map[string]any{"kind": "expense", "fromHouseholdId": w.ha, "amountMinor": 1000,
		"note": "osh", "record": map[string]any{"accountId": w.cashA, "categoryId": w.foodA}}, nil)
	expect(t, "A's expense", r, 201, "")
	w.expenseA = num(r, "id")
	r = w.b.do("POST", w.pp()+"/entries", map[string]any{"kind": "transfer", "fromHouseholdId": w.hb, "toHouseholdId": w.ha, "amountMinor": 300}, nil)
	expect(t, "B's transfer", r, 201, "")
	w.transferBA = num(r, "id")
	return w
}

// privateBody fails when a response of the circle API carries anything of
// another household beyond its label: a household or member name, or an
// account, category, member or user id (no such key may appear at all). The
// one exception is a gap's ledgerAccounts — the caller's own households' gap
// accounts, which ownGapAccounts checks.
func privateBody(t *testing.T, what string, r resp) {
	t.Helper()
	if strings.Contains(r.raw, "Maxfiy") {
		t.Fatalf("%s leaks a household secret: %s", what, r.raw)
	}
	var v any
	_ = json.Unmarshal([]byte(r.raw), &v)
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, val := range x {
				if k == "ledgerAccounts" {
					continue
				}
				lk := strings.ToLower(k)
				if strings.Contains(lk, "account") || strings.Contains(lk, "category") || strings.Contains(lk, "member") && k != "members" ||
					strings.Contains(lk, "user") {
					t.Fatalf("%s carries %q: %s", what, k, r.raw)
				}
				walk(val)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(v)
}

// circleRequests are every circle endpoint aimed at X, its pot and entries,
// with A's and B's ids in the bodies.
func (w *circleWorld) circleRequests() []request {
	id := func(v int64) string { return strconv.FormatInt(v, 10) }
	return []request{
		{"GET", w.px(), nil},
		{"PATCH", w.px(), map[string]any{"name": "Oʻgʻirlandi"}},
		{"PATCH", w.px() + "/households/" + id(w.ha), map[string]any{"label": "X"}},
		{"DELETE", w.px() + "/households/" + id(w.hb), nil},
		{"GET", w.px() + "/invites", nil},
		{"POST", w.px() + "/invites", nil},
		{"DELETE", w.px() + "/invites/" + id(w.inviteX), nil},
		{"GET", w.px() + "/pots?state=all", nil},
		{"POST", w.px() + "/pots", map[string]any{"kind": "event", "title": "T", "householdId": w.ha,
			"members": []any{map[string]any{"householdId": w.ha, "weight": 1}, map[string]any{"householdId": w.hb, "weight": 1}}}},
		{"GET", w.pp(), nil},
		{"PATCH", w.pp(), map[string]any{"title": "T"}},
		{"GET", w.pp() + "/entries", nil},
		{"GET", w.pe(w.expenseA), nil},
		{"POST", w.pp() + "/entries", map[string]any{"kind": "expense", "fromHouseholdId": w.ha, "amountMinor": 5}},
		{"PATCH", w.pe(w.expenseA), map[string]any{"note": "x"}},
		{"DELETE", w.pe(w.expenseA), nil},
		{"POST", w.pe(w.transferBA) + "/confirm", map[string]any{"accept": true}},
	}
}

// TestCircleIsolation is the centrepiece: C (another circle), A's proxy,
// viewer and child, and a member who left A get 404 from every circle
// endpoint of X; B cannot act on behalf of A; nothing of a household beyond
// its label reaches the other one.
func TestCircleIsolation(t *testing.T) {
	w := newCircleWorld(t)
	outsiders := map[string]actor{"C": w.c, "proxy": w.roles["proxy"], "viewer": w.roles["viewer"], "child": w.roles["child"], "leaver": w.leaver}
	for who, a := range outsiders {
		for _, req := range w.circleRequests() {
			expect(t, who+" "+req.method+" "+req.path, a.do(req.method, req.path, req.body, nil), 404, httpx.CodeNotFound)
		}
		r := a.do("GET", "/api/v1/circles", nil, nil)
		expect(t, who+" lists circles", r, 200, "")
		for _, it := range r.body["items"].([]any) {
			if int64(it.(map[string]any)["id"].(float64)) == w.x {
				t.Fatalf("%s sees X: %s", who, r.raw)
			}
		}
	}
	// A's adult sees X and acts for A.
	adult := w.roles["adult"]
	expect(t, "adult gets X", adult.do("GET", w.px(), nil, nil), 200, "")
	r := adult.do("POST", w.pp()+"/entries", map[string]any{"kind": "expense", "fromHouseholdId": w.ha, "amountMinor": 2}, nil)
	expect(t, "adult records for A", r, 201, "")
	expect(t, "adult is not admin", adult.do("PATCH", w.px(), map[string]any{"name": "N"}, nil), 403, httpx.CodeForbidden)
	// A proxy/viewer/child cannot open a circle for A.
	for _, role := range []string{"proxy", "viewer", "child"} {
		expect(t, role+" creates a circle", w.roles[role].do("POST", "/api/v1/circles", map[string]any{"name": "N", "householdId": w.ha}, nil), 404, httpx.CodeNotFound)
	}
	expect(t, "adult creates a circle", adult.do("POST", "/api/v1/circles", map[string]any{"name": "N", "householdId": w.ha}, nil), 403, httpx.CodeForbidden)
	expect(t, "B creates a circle for A", w.b.do("POST", "/api/v1/circles", map[string]any{"name": "N", "householdId": w.ha}, nil), 404, httpx.CodeNotFound)

	// C puts X's households into its own circle's bodies.
	py := "/api/v1/circles/" + strconv.FormatInt(w.y, 10)
	expect(t, "C: pot with A as member", w.c.do("POST", py+"/pots", map[string]any{"kind": "event", "title": "T", "householdId": w.hc,
		"members": []any{map[string]any{"householdId": w.hc, "weight": 1}, map[string]any{"householdId": w.ha, "weight": 1}}}, nil), 404, httpx.CodeNotFound)
	expect(t, "C: pot on behalf of A", w.c.do("POST", py+"/pots", map[string]any{"kind": "event", "title": "T", "householdId": w.ha,
		"members": []any{map[string]any{"householdId": w.hc, "weight": 1}, map[string]any{"householdId": w.hb, "weight": 1}}}, nil), 404, httpx.CodeNotFound)
	expect(t, "C: rename A in Y", w.c.do("PATCH", py+"/households/"+strconv.FormatInt(w.ha, 10), map[string]any{"label": "X"}, nil), 404, httpx.CodeNotFound)
	expect(t, "C: X's pot under Y", w.c.do("GET", py+"/pots/"+strconv.FormatInt(w.pot, 10), nil, nil), 404, httpx.CodeNotFound)

	// B cannot act on behalf of A.
	members := []any{map[string]any{"householdId": w.ha, "weight": 1}, map[string]any{"householdId": w.hb, "weight": 1}}
	expect(t, "B: pot on behalf of A", w.b.do("POST", w.px()+"/pots", map[string]any{"kind": "event", "title": "T", "householdId": w.ha, "members": members}, nil), 403, httpx.CodeForbidden)
	expect(t, "B: entry from A", w.b.do("POST", w.pp()+"/entries", map[string]any{"kind": "expense", "fromHouseholdId": w.ha, "amountMinor": 5}, nil), 403, httpx.CodeForbidden)
	expect(t, "B: transfer from A to B", w.b.do("POST", w.pp()+"/entries", map[string]any{"kind": "transfer", "fromHouseholdId": w.ha, "toHouseholdId": w.hb, "amountMinor": 5}, nil), 403, httpx.CodeForbidden)
	expect(t, "B: record into A's account", w.b.do("POST", w.pp()+"/entries", map[string]any{"kind": "expense", "fromHouseholdId": w.hb, "amountMinor": 5,
		"record": map[string]any{"accountId": w.cashA, "categoryId": w.foodB}}, nil), 404, httpx.CodeNotFound)
	expect(t, "B: record with A's category", w.b.do("POST", w.pp()+"/entries", map[string]any{"kind": "expense", "fromHouseholdId": w.hb, "amountMinor": 5,
		"record": map[string]any{"accountId": w.cashB, "categoryId": w.foodA}}, nil), 404, httpx.CodeNotFound)
	expect(t, "B: edit A's entry", w.b.do("PATCH", w.pe(w.expenseA), map[string]any{"amountMinor": 1}, nil), 403, httpx.CodeForbidden)
	expect(t, "B: delete A's entry", w.b.do("DELETE", w.pe(w.expenseA), nil, nil), 403, httpx.CodeForbidden)
	expect(t, "B: confirms its own transfer", w.b.do("POST", w.pe(w.transferBA)+"/confirm", map[string]any{"accept": true}, nil), 403, httpx.CodeForbidden)
	expect(t, "B: renames A", w.b.do("PATCH", w.px()+"/households/"+strconv.FormatInt(w.ha, 10), map[string]any{"label": "X"}, nil), 403, httpx.CodeForbidden)
	expect(t, "B: removes A", w.b.do("DELETE", w.px()+"/households/"+strconv.FormatInt(w.ha, 10), nil, nil), 403, httpx.CodeForbidden)
	expect(t, "B: edits A's pot", w.b.do("PATCH", w.pp(), map[string]any{"title": "T"}, nil), 403, httpx.CodeForbidden)
	expect(t, "B: invites", w.b.do("GET", w.px()+"/invites", nil, nil), 403, httpx.CodeForbidden)
	expect(t, "A: confirm into B's ledger", w.a.do("POST", w.pe(w.transferBA)+"/confirm", map[string]any{"accept": true,
		"record": map[string]any{"accountId": w.cashB, "categoryId": w.salaryB}}, nil), 404, httpx.CodeNotFound)

	// What B sees of A: the label only.
	for _, path := range []string{"/api/v1/circles", w.px(), w.px() + "/pots?state=all", w.pp(), w.pp() + "/entries"} {
		r := w.b.do("GET", path, nil, nil)
		expect(t, "B reads "+path, r, 200, "")
		privateBody(t, "B reads "+path, r)
	}
	r = w.b.do("GET", w.pp()+"/entries", nil, nil)
	var names []string
	for _, it := range r.body["items"].([]any) {
		m := it.(map[string]any)
		names = append(names, m["createdByName"].(string))
		if int64(m["fromHouseholdId"].(float64)) == w.ha && m["canEdit"] != false {
			t.Fatalf("B may edit A's entry: %s", r.raw)
		}
	}
	if !strings.Contains(strings.Join(names, ","), "Anvar") {
		t.Fatalf("author names %v", names)
	}
	r = w.b.do("GET", w.px(), nil, nil)
	if !strings.Contains(r.raw, "Katta aka") || !strings.Contains(r.raw, "Kichik uka") {
		t.Fatalf("labels: %s", r.raw)
	}
	// And A sees nothing of B either.
	for _, path := range []string{w.px(), w.pp(), w.pp() + "/entries"} {
		privateBody(t, "A reads "+path, w.a.do("GET", path, nil, nil))
	}

	// Direct SQL as the application role: a circle member cannot read the
	// other household's own rows.
	ctx := context.Background()
	checks := map[string]string{
		"households":   "SELECT count(*) FROM households WHERE id = $1",
		"accounts":     "SELECT count(*) FROM accounts WHERE household_id = $1",
		"transactions": "SELECT count(*) FROM transactions WHERE household_id = $1",
		"memberships":  "SELECT count(*) FROM memberships WHERE household_id = $1",
		"categories":   "SELECT count(*) FROM categories WHERE household_id = $1",
		"gifts":        "SELECT count(*) FROM gift_records WHERE household_id = $1",
		"users":        "SELECT count(*) FROM users u JOIN (SELECT 1) x ON true WHERE u.id = (SELECT $1::bigint)",
	}
	for table, sql := range checks {
		for _, pair := range [][3]int64{{w.b.userID, w.ha, w.a.userID}, {w.a.userID, w.hb, w.b.userID}} {
			arg := pair[1]
			if table == "users" {
				arg = pair[2]
			}
			var n int64
			err := w.st.WithUser(ctx, pair[0], func(tx *store.Tx) error {
				return tx.Raw.QueryRow(ctx, sql, arg).Scan(&n)
			})
			if err != nil || n != 0 {
				t.Fatalf("user %d reads %s of %d: %d rows (%v)", pair[0], table, arg, n, err)
			}
		}
	}
	// The owner path still works for the owners themselves (sanity).
	var n int64
	_ = w.st.WithUser(ctx, w.a.userID, func(tx *store.Tx) error {
		return tx.Raw.QueryRow(ctx, "SELECT count(*) FROM accounts WHERE household_id = $1", w.ha).Scan(&n)
	})
	if n == 0 {
		t.Fatal("A cannot read its own accounts")
	}
}

// TestCircleAPIContract walks the happy path through HTTP: shapes and
// statuses of the contract.
func TestCircleAPIContract(t *testing.T) {
	w := newCircleWorld(t)
	r := w.a.do("GET", w.pp(), nil, nil)
	expect(t, "pot detail", r, 200, "")
	for _, k := range []string{"id", "kind", "title", "currency", "note", "custodianHouseholdId", "monthlyMinor", "startsOn", "closed",
		"totalExpenseMinor", "myNetMinor", "createdByHouseholdId", "createdAt", "members", "balances", "settlements"} {
		if _, ok := r.body[k]; !ok {
			t.Fatalf("pot detail lacks %s: %s", k, r.raw)
		}
	}
	// 1000 split 1:1; B's pending 300 counts: A +200, B −200.
	if r.body["totalExpenseMinor"] != float64(1000) || r.body["myNetMinor"] != float64(200) {
		t.Fatalf("pot: %s", r.raw)
	}
	st := r.body["settlements"].([]any)
	if len(st) != 1 || st[0].(map[string]any)["amountMinor"] != float64(200) {
		t.Fatalf("settlements: %s", r.raw)
	}
	r = w.a.do("GET", w.pp()+"/entries?limit=1", nil, nil)
	expect(t, "entries page", r, 200, "")
	next, _ := r.body["nextCursor"].(string)
	if len(r.body["items"].([]any)) != 1 || next == "" {
		t.Fatalf("page: %s", r.raw)
	}
	item := r.body["items"].([]any)[0].(map[string]any)
	for _, k := range []string{"id", "kind", "fromHouseholdId", "toHouseholdId", "amountMinor", "currency", "occurredOn", "note",
		"confirmStatus", "createdByName", "canEdit", "canConfirm", "createdAt", "updatedAt"} {
		if _, ok := item[k]; !ok {
			t.Fatalf("entry lacks %s: %s", k, r.raw)
		}
	}
	r = w.a.do("GET", w.pp()+"/entries?limit=1&cursor="+url.QueryEscape(next), nil, nil)
	expect(t, "entries page 2", r, 200, "")
	expect(t, "bad cursor", w.a.do("GET", w.pp()+"/entries?cursor=bm9wZQ", nil, nil), 422, httpx.CodeValidationFailed)
	expect(t, "bad limit", w.a.do("GET", w.pp()+"/entries?limit=101", nil, nil), 422, httpx.CodeValidationFailed)
	expect(t, "bad state", w.a.do("GET", w.px()+"/pots?state=x", nil, nil), 422, httpx.CodeValidationFailed)

	// Idempotent create: 201 then 200.
	body := map[string]any{"kind": "expense", "fromHouseholdId": w.ha, "amountMinor": 9, "clientId": "5d2c7b1e-8f3a-4c6d-9e0b-1a2b3c4d5e6f"}
	expect(t, "keyed create", w.a.do("POST", w.pp()+"/entries", body, nil), 201, "")
	expect(t, "keyed repeat", w.a.do("POST", w.pp()+"/entries", body, nil), 200, "")
	body["amountMinor"] = 10
	expect(t, "keyed conflict", w.a.do("POST", w.pp()+"/entries", body, nil), 409, httpx.CodeConflict)

	// Confirm with a stale version is a 409; with the current one it works.
	r = w.a.do("GET", w.pp()+"/entries?limit=100", nil, nil)
	var updated string
	for _, it := range r.body["items"].([]any) {
		m := it.(map[string]any)
		if int64(m["id"].(float64)) == w.transferBA {
			updated = m["updatedAt"].(string)
			if m["canConfirm"] != true {
				t.Fatalf("A cannot confirm: %v", m)
			}
		}
	}
	expect(t, "stale version", w.a.do("POST", w.pe(w.transferBA)+"/confirm", map[string]any{"accept": true, "updatedAt": "2020-01-01T00:00:00Z"}, nil), 409, httpx.CodeConflict)
	r = w.a.do("POST", w.pe(w.transferBA)+"/confirm", map[string]any{"accept": true, "updatedAt": updated,
		"record": map[string]any{"accountId": w.cashA, "categoryId": sqlID(t, w.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'salary'", w.ha)}}, nil)
	expect(t, "confirm", r, 200, "")
	if r.body["confirmStatus"] != "confirmed" {
		t.Fatalf("confirm: %s", r.raw)
	}
	expect(t, "confirm twice", w.a.do("POST", w.pe(w.transferBA)+"/confirm", map[string]any{"accept": false}, nil), 409, httpx.CodeConflict)

	// Leaving with a non-zero position; the last admin.
	expect(t, "B leaves owing", w.b.do("DELETE", w.px()+"/households/"+strconv.FormatInt(w.hb, 10), nil, nil), 409, httpx.CodeConflict)
	expect(t, "A demotes itself", w.a.do("PATCH", w.px()+"/households/"+strconv.FormatInt(w.ha, 10), map[string]any{"isAdmin": false}, nil), 409, httpx.CodeLastOwner)
	expect(t, "A leaves", w.a.do("DELETE", w.px()+"/households/"+strconv.FormatInt(w.ha, 10), nil, nil), 409, httpx.CodeLastOwner)

	// Close: no new entries (422 archived); reopen.
	expect(t, "close", w.a.do("PATCH", w.pp(), map[string]any{"closed": true}, nil), 200, "")
	expectArchivedField(t, "entry in closed pot", w.a.do("POST", w.pp()+"/entries", map[string]any{"kind": "expense", "fromHouseholdId": w.ha, "amountMinor": 1}, nil), "potId")
	expect(t, "reopen", w.a.do("PATCH", w.pp(), map[string]any{"closed": false}, nil), 200, "")
	expect(t, "empty patch", w.a.do("PATCH", w.pp(), map[string]any{}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "remove B with entries", w.a.do("PATCH", w.pp(), map[string]any{"members": []any{
		map[string]any{"householdId": w.ha, "weight": 1}, map[string]any{"householdId": w.hc, "weight": 1}}}, nil), 404, httpx.CodeNotFound)

	// Invites: list, revoke; the bot is required.
	r = w.a.do("GET", w.px()+"/invites", nil, nil)
	expect(t, "list invites", r, 200, "")
	expect(t, "revoke", w.a.do("DELETE", w.px()+"/invites/"+strconv.FormatInt(w.inviteX, 10), nil, nil), 204, "")
	expect(t, "invite unknown field", w.a.do("POST", w.px()+"/invites", map[string]any{"role": "adult"}, nil), 400, httpx.CodeBadRequest)
}

func TestCircleInviteNeedsBot(t *testing.T) {
	srv, _, _ := newServer(t, devEnv, nil)
	a := signIn(t, srv, "Yolgʻiz")
	r := a.do("POST", "/api/v1/households", map[string]any{"name": "Uy"}, nil)
	expect(t, "household", r, 201, "")
	r = a.do("POST", "/api/v1/circles", map[string]any{"name": "D", "householdId": num(r, "id")}, nil)
	expect(t, "circle", r, 201, "")
	expect(t, "invite without bot", a.do("POST", "/api/v1/circles/"+strconv.FormatInt(num(r, "id"), 10)+"/invites", nil, nil), 503, httpx.CodeTelegramNotConfigured)
}
