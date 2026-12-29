package app

import (
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

// planWorld is world with 4-bosqich resources in both households and a
// group linked to A.
type planWorld struct {
	*world
	budgetB, goalB int64
	chatSeq        int64
}

func newPlanWorld(t *testing.T) *planWorld {
	w := &planWorld{world: newWorld(t)}
	ob := w.outsider
	r := ob.do("POST", w.pb+"/budgets", map[string]any{"categoryId": w.foodB, "amountMinor": 1000}, nil)
	expect(t, "B budget", r, 201, "")
	w.budgetB = num(r, "id")
	r = ob.do("POST", w.pb+"/goals", map[string]any{"title": "B maqsad", "targetMinor": 500, "accountId": w.accountB2}, nil)
	expect(t, "B goal", r, 201, "")
	w.goalB = num(r, "id")
	w.relinkA()
	return w
}

// relinkA links a fresh group to household A (replacing any).
func (w *planWorld) relinkA() {
	w.chatSeq = chatSeq.Add(-1)
	sqlID(w.t, w.st, "WITH d AS (DELETE FROM household_chats WHERE household_id = $1 RETURNING 1) SELECT count(*) FROM d", w.a)
	sqlID(w.t, w.st, "INSERT INTO household_chats (household_id, chat_id, title, linked_by) VALUES ($1, $2, 'A guruh', $3) RETURNING id", w.a, w.chatSeq, w.owner.memberID)
}

func (w *planWorld) freshBudget() int64 {
	r := w.owner.do("POST", w.pa+"/budgets", map[string]any{"categoryId": w.freshCategory(), "amountMinor": 100}, nil)
	expect(w.t, "fresh budget", r, 201, "")
	return num(r, "id")
}

func (w *planWorld) freshGoal() int64 {
	r := w.owner.do("POST", w.pa+"/goals", map[string]any{"title": "Velosiped", "targetMinor": 100, "accountId": w.freshAccount()}, nil)
	expect(w.t, "fresh goal", r, 201, "")
	return num(r, "id")
}

var chatSeq atomic.Int64

func init() { chatSeq.Store(-100_000_000_000) }

const (
	febFrom = "2026-02-01T00:00:00%2B05:00"
	febTo   = "2026-03-01T00:00:00%2B05:00"
)

// TestPlanningRolesAndIsolation runs every 4-bosqich endpoint as every role
// of household A and as the owner of household B.
func TestPlanningRolesAndIsolation(t *testing.T) {
	w := newPlanWorld(t)
	id := func(v int64) string { return strconv.FormatInt(v, 10) }
	cases := []struct {
		name string
		perm perm
		ok   int
		prep func() request
	}{
		{"list budgets", permRead, 200, func() request { return request{"GET", w.pa + "/budgets?month=2026-02", nil} }},
		{"spending forecast", permRead, 200, func() request { return request{"GET", w.pa + "/budgets/forecast", nil} }},
		{"list goals", permRead, 200, func() request { return request{"GET", w.pa + "/goals?includeArchived=true", nil} }},
		{"monthly analytics", permRead, 200, func() request { return request{"GET", w.pa + "/analytics/monthly?from=2026-01&to=2026-12", nil} }},
		{"breakdown", permRead, 200, func() request {
			return request{"GET", w.pa + "/analytics/breakdown?by=accountType&from=" + febFrom + "&to=" + febTo, nil}
		}},
		{"unusual spending", permRead, 200, func() request { return request{"GET", w.pa + "/analytics/unusual?month=2026-02", nil} }},
		{"year summary", permRead, 200, func() request { return request{"GET", w.pa + "/analytics/year?year=2025", nil} }},
		{"net worth", permRead, 200, func() request { return request{"GET", w.pa + "/analytics/net-worth", nil} }},
		{"upcoming payments", permRead, 200, func() request { return request{"GET", w.pa + "/upcoming", nil} }},
		{"csv export", permRead, 200, func() request {
			return request{"GET", w.pa + "/export/transactions.csv?from=" + febFrom + "&to=" + febTo, nil}
		}},
		{"xlsx export", permRead, 200, func() request {
			return request{"GET", w.pa + "/export/transactions.xlsx?from=" + febFrom + "&to=" + febTo, nil}
		}},
		{"get chat", permRead, 200, func() request { return request{"GET", w.pa + "/chat", nil} }},

		{"create budget", permManage, 201, func() request {
			return request{"POST", w.pa + "/budgets", map[string]any{"categoryId": w.freshCategory(), "amountMinor": 500, "alertPercent": 90}}
		}},
		{"update budget", permManage, 200, func() request {
			return request{"PATCH", w.pa + "/budgets/" + id(w.freshBudget()), map[string]any{"amountMinor": 700, "archived": true}}
		}},
		{"budget suggestions", permManage, 200, func() request { return request{"GET", w.pa + "/budgets/suggestions", nil} }},
		{"create goal", permManage, 201, func() request {
			return request{"POST", w.pa + "/goals", map[string]any{"title": "Uy", "targetMinor": 1000, "accountId": w.freshAccount(), "targetOn": "2027-06-01"}}
		}},
		{"update goal", permManage, 200, func() request {
			return request{"PATCH", w.pa + "/goals/" + id(w.freshGoal()), map[string]any{"title": "Mashina", "targetOn": nil, "memberId": w.owner.memberID}}
		}},

		{"household json", permHousehold, 200, func() request { return request{"GET", w.pa + "/export/household.json", nil} }},
		{"update chat", permHousehold, 200, func() request {
			w.relinkA()
			return request{"PATCH", w.pa + "/chat", map[string]any{"weeklyDigest": false}}
		}},
		{"unlink chat", permHousehold, 204, func() request {
			w.relinkA()
			return request{"DELETE", w.pa + "/chat", nil}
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
			expectRole(t, c.name, role, r, granted[c.perm][role], c.ok, childPlanningMatrix)
		}
		req := c.prep()
		expect(t, c.name+" from another household", w.outsider.do(req.method, req.path, req.body, nil), 404, httpx.CodeNotFound)
	}
	// Rates: any signed-in user (no household), nobody else.
	for role, a := range actors {
		expect(t, "rates as "+role, a.do("GET", "/api/v1/rates", nil, nil), 200, "")
	}
	expect(t, "rates signed out", newClient(t, w.srv).do("GET", "/api/v1/rates", nil, nil), 401, httpx.CodeUnauthorized)
	expect(t, "rates bad date", w.owner.do("GET", "/api/v1/rates?date=2026-13-01", nil, nil), 422, httpx.CodeValidationFailed)
}

// TestPlanningForeignIDs: the owner of A uses ids of B in the path and the body.
func TestPlanningForeignIDs(t *testing.T) {
	w := newPlanWorld(t)
	o := w.owner
	s := func(v int64) string { return strconv.FormatInt(v, 10) }
	goalA := w.freshGoal()
	for _, c := range []struct {
		name string
		req  request
	}{
		{"budget categoryId", request{"POST", w.pa + "/budgets", map[string]any{"categoryId": w.foodB, "amountMinor": 1}}},
		{"patch B's budget", request{"PATCH", w.pa + "/budgets/" + s(w.budgetB), map[string]any{"amountMinor": 1}}},
		{"B's budget in B's path", request{"PATCH", w.pb + "/budgets/" + s(w.budgetB), map[string]any{"amountMinor": 1}}},
		{"goal accountId", request{"POST", w.pa + "/goals", map[string]any{"title": "x", "targetMinor": 1, "accountId": w.cashB}}},
		{"goal memberId", request{"POST", w.pa + "/goals", map[string]any{"title": "x", "targetMinor": 1, "accountId": w.freshAccount(), "memberId": w.outsider.memberID}}},
		{"goal newAccount owner", request{"POST", w.pa + "/goals", map[string]any{"title": "x", "targetMinor": 1,
			"newAccount": map[string]any{"name": "y", "ownerMemberId": w.virtualB}}}},
		{"patch B's goal", request{"PATCH", w.pa + "/goals/" + s(w.goalB), map[string]any{"title": "x"}}},
		{"patch goal accountId", request{"PATCH", w.pa + "/goals/" + s(goalA), map[string]any{"accountId": w.accountB2}}},
		{"patch goal memberId", request{"PATCH", w.pa + "/goals/" + s(goalA), map[string]any{"memberId": w.virtualB}}},
		{"B's export", request{"GET", w.pb + "/export/household.json", nil}},
		{"B's chat", request{"GET", w.pb + "/chat", nil}},
	} {
		expect(t, c.name, o.do(c.req.method, c.req.path, c.req.body, nil), 404, httpx.CodeNotFound)
	}
	// A's lists and exports do not show B's data.
	for _, p := range []string{"/budgets", "/goals?includeArchived=true", "/export/household.json",
		"/export/transactions.csv?from=2020-01-01T00:00:00Z&to=2021-01-01T00:00:00Z"} {
		if r := o.do("GET", w.pa+p, nil, nil); r.status != 200 || strings.Contains(r.raw, "B maqsad") || strings.Contains(r.raw, "B karta") || strings.Contains(r.raw, "B kontragent") {
			t.Fatalf("B listed in A %s: %d %s", p, r.status, r.raw)
		}
	}
	if r := w.outsider.do("GET", w.pb+"/goals", nil, nil); !strings.Contains(r.raw, "B maqsad") {
		t.Fatalf("B's goal: %s", r.raw)
	}
}

func TestPlanningAPIContract(t *testing.T) {
	w := newPlanWorld(t)
	o := w.owner
	s := func(v int64) string { return strconv.FormatInt(v, 10) }

	r := o.do("POST", w.pa+"/budgets", map[string]any{"amountMinor": 100000}, nil)
	expect(t, "general budget", r, 201, "")
	for _, k := range []string{"id", "categoryId", "currency", "amountMinor", "alertPercent", "archived", "spentMinor", "remainingMinor", "percent", "safeToSpendTodayMinor"} {
		if _, ok := r.body[k]; !ok {
			t.Fatalf("Budget lacks %s: %s", k, r.raw)
		}
	}
	if r.body["categoryId"] != nil || r.body["currency"] != "UZS" || r.body["alertPercent"] != float64(80) || r.body["safeToSpendTodayMinor"] == nil {
		t.Fatalf("budget: %s", r.raw)
	}
	expect(t, "second general budget", o.do("POST", w.pa+"/budgets", map[string]any{"amountMinor": 1, "categoryId": nil}, nil), 409, httpx.CodeConflict)
	expect(t, "income budget", o.do("POST", w.pa+"/budgets", map[string]any{"amountMinor": 1, "categoryId": w.salaryA}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "budget currency of nothing", o.do("POST", w.pa+"/budgets", map[string]any{"amountMinor": 1, "currency": ""}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "budget empty patch", o.do("PATCH", w.pa+"/budgets/"+s(num(r, "id")), map[string]any{}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "budget patch category", o.do("PATCH", w.pa+"/budgets/"+s(num(r, "id")), map[string]any{"categoryId": w.foodA}, nil), 400, httpx.CodeBadRequest)
	r = o.do("GET", w.pa+"/budgets?month=2026-02", nil, nil)
	if r.status != 200 || r.body["month"] != "2026-02" || len(r.body["items"].([]any)) != 1 {
		t.Fatalf("list: %s", r.raw)
	}
	if b := r.body["items"].([]any)[0].(map[string]any); b["safeToSpendTodayMinor"] != nil {
		t.Fatalf("past month safe-to-spend: %s", r.raw)
	}
	expect(t, "bad month", o.do("GET", w.pa+"/budgets?month=2026-2", nil, nil), 422, httpx.CodeValidationFailed)

	// Byudjet takliflari: the three whole months before the current one
	// (Asia/Tashkent; skipped when the request straddles midnight at a
	// month's end), nothing recorded in them, an existing budget or not.
	{
		before := time.Now().In(tashkentZone)
		r := o.do("GET", w.pa+"/budgets/suggestions", nil, nil)
		if after := time.Now().In(tashkentZone); after.Format("2006-01") == before.Format("2006-01") {
			cur := time.Date(before.Year(), before.Month(), 1, 0, 0, 0, 0, time.UTC)
			want := `{"baselineMonths":["` + cur.AddDate(0, -3, 0).Format("2006-01") + `","` + cur.AddDate(0, -2, 0).Format("2006-01") +
				`","` + cur.AddDate(0, -1, 0).Format("2006-01") + `"],"items":[]}` + "\n"
			if r.status != 200 || r.raw != want {
				t.Fatalf("empty suggestions: %d %s, want %s", r.status, r.raw, want)
			}
		}
	}

	// Oy oxiri prognozi: the contract's shape (the numbers are the rule's,
	// internal/planning). Whether a currency is forecast depends on today's
	// day, so only what is there is checked.
	{
		r := o.do("GET", w.pa+"/budgets/forecast", nil, nil)
		expect(t, "forecast", r, 200, "")
		for _, k := range []string{"month", "today", "daysInMonth", "daysLeft", "currencies"} {
			if _, ok := r.body[k]; !ok {
				t.Fatalf("SpendingForecast lacks %s: %s", k, r.raw)
			}
		}
		currencies, ok := r.body["currencies"].([]any)
		if !ok {
			t.Fatalf("forecast currencies: %s", r.raw)
		}
		for _, c := range currencies {
			c := c.(map[string]any)
			for _, k := range []string{"currency", "basis", "historyDays", "spentMinor", "dailyPaceMinor", "paceMinor", "upcomingMinor",
				"upcomingCount", "unknownCount", "upcoming", "oneOffMinor", "oneOffCount", "projectedMinor", "budgetMinor"} {
				if _, ok := c[k]; !ok {
					t.Fatalf("ForecastCurrency lacks %s: %s", k, r.raw)
				}
			}
			if _, ok := c["upcoming"].([]any); !ok || (c["currency"] == "UZS" && c["budgetMinor"] != float64(100000)) {
				t.Fatalf("forecast currency: %s", r.raw)
			}
		}
	}

	// Goals.
	r = o.do("POST", w.pa+"/goals", map[string]any{"title": "Haj", "targetMinor": 1000, "newAccount": map[string]any{"name": "Haj uchun", "type": "deposit"}}, nil)
	expect(t, "goal with a new account", r, 201, "")
	for _, k := range []string{"id", "title", "icon", "targetMinor", "currency", "accountId", "memberId", "targetOn", "savedMinor", "percent",
		"monthlyNeededMinor", "achieved", "archived", "createdAt"} {
		if _, ok := r.body[k]; !ok {
			t.Fatalf("Goal lacks %s: %s", k, r.raw)
		}
	}
	goal, acct := num(r, "id"), num(r, "accountId")
	expect(t, "second goal on the account", o.do("POST", w.pa+"/goals", map[string]any{"title": "x", "targetMinor": 1, "accountId": acct}, nil), 409, httpx.CodeConflict)
	expect(t, "goal without account", o.do("POST", w.pa+"/goals", map[string]any{"title": "x", "targetMinor": 1}, nil), 422, httpx.CodeValidationFailed)
	usd := o.do("POST", w.pa+"/accounts", map[string]any{"name": "USD", "type": "card", "currency": "USD"}, nil)
	expect(t, "move to USD", o.do("PATCH", w.pa+"/goals/"+s(goal), map[string]any{"accountId": num(usd, "id")}, nil), 422, httpx.CodeCurrencyMismatch)
	expect(t, "goal unknown field", o.do("POST", w.pa+"/goals", map[string]any{"title": "x", "targetMinor": 1, "accountId": acct, "saved": 5}, nil), 400, httpx.CodeBadRequest)

	// Limits.
	sqlID(t, w.st, `WITH a AS (INSERT INTO accounts (household_id, name, type, currency) SELECT $1, 'L' || i, 'deposit', 'UZS' FROM generate_series(1, 49) i RETURNING id),
		g AS (INSERT INTO goals (household_id, title, target_minor, currency, account_id, created_by) SELECT $1, 'L', 1, 'UZS', id, $2 FROM a RETURNING 1)
		SELECT count(*) FROM g`, w.a, w.owner.memberID)
	r = o.do("POST", w.pa+"/goals", map[string]any{"title": "x", "targetMinor": 1, "accountId": w.freshAccount()}, nil)
	expect(t, "51st goal", r, 409, httpx.CodeLimitReached)
	if e := r.body["error"].(map[string]any); !strings.Contains(e["message"].(string), "50") {
		t.Fatalf("limit message: %s", r.raw)
	}

	// Analytics ranges.
	expect(t, "25 months", o.do("GET", w.pa+"/analytics/monthly?from=2024-12&to=2026-12", nil, nil), 422, httpx.CodeValidationFailed)
	expect(t, "monthly without to", o.do("GET", w.pa+"/analytics/monthly?from=2026-01", nil, nil), 422, httpx.CodeValidationFailed)
	expect(t, "401 days", o.do("GET", w.pa+"/analytics/breakdown?by=day&from=2025-01-01T00:00:00Z&to=2026-02-06T00:00:00Z", nil, nil), 422, httpx.CodeValidationFailed)
	expect(t, "unknown by", o.do("GET", w.pa+"/analytics/breakdown?by=weekday&from="+febFrom+"&to="+febTo, nil, nil), 422, httpx.CodeValidationFailed)
	r = o.do("GET", w.pa+"/analytics/monthly?from=2020-01&to=2021-12", nil, nil)
	if r.status != 200 || !strings.Contains(r.raw, `"items":[]`) {
		t.Fatalf("empty monthly: %s", r.raw)
	}

	// Odatdagidan koʻp: a well-formed month, not in the future.
	for _, q := range []string{"", "?month=", "?month=2026-13", "?month=2026-1", "?month=2026-02-01"} {
		expect(t, "unusual "+q, o.do("GET", w.pa+"/analytics/unusual"+q, nil, nil), 422, httpx.CodeValidationFailed)
	}
	r = o.do("GET", w.pa+"/analytics/unusual?month=2199-12", nil, nil)
	expect(t, "unusual future month", r, 422, httpx.CodeValidationFailed)
	if !strings.Contains(r.raw, `"fields":{"month":"out_of_range"}`) {
		t.Fatalf("future month details: %s", r.raw)
	}
	r = o.do("GET", w.pa+"/analytics/unusual?month=2020-03", nil, nil)
	if r.status != 200 || r.raw != `{"month":"2020-03","baselineMonths":["2019-12","2020-01","2020-02"],"throughDay":null,"items":[]}`+"\n" {
		t.Fatalf("past month: %d %s", r.status, r.raw)
	}
	// The current month is compared through today (Asia/Tashkent); skipped
	// when the request straddles midnight at a month's end.
	before := time.Now().In(tashkentZone)
	r = o.do("GET", w.pa+"/analytics/unusual?month="+before.Format("2006-01"), nil, nil)
	if after := time.Now().In(tashkentZone); after.Format("2006-01") == before.Format("2006-01") {
		day, ok := r.body["throughDay"].(float64)
		if r.status != 200 || !ok || (int(day) != before.Day() && int(day) != after.Day()) {
			t.Fatalf("current month: %d %s", r.status, r.raw)
		}
	}

	// Yil yakuni: an integer year from 2000 to the current one.
	for _, q := range []string{"", "?year=", "?year=abc", "?year=2025.0", "?year=2025-01", "?year=99999999999999999999"} {
		r = o.do("GET", w.pa+"/analytics/year"+q, nil, nil)
		expect(t, "year "+q, r, 422, httpx.CodeValidationFailed)
		if !strings.Contains(r.raw, `"fields":{"year":"invalid"}`) {
			t.Fatalf("year %q details: %s", q, r.raw)
		}
	}
	for _, q := range []string{"1999", "-1", strconv.Itoa(time.Now().In(tashkentZone).Year() + 1)} {
		r = o.do("GET", w.pa+"/analytics/year?year="+q, nil, nil)
		expect(t, "year "+q, r, 422, httpx.CodeValidationFailed)
		if !strings.Contains(r.raw, `"fields":{"year":"out_of_range"}`) {
			t.Fatalf("year %s details: %s", q, r.raw)
		}
	}
	r = o.do("GET", w.pa+"/analytics/year?year=2001", nil, nil)
	if r.status != 200 || r.raw != `{"year":2001,"throughDate":"2001-12-31","complete":true,"prevThroughDate":"2000-12-31","prevRecorded":false,"days":365,"entryDays":0,"transactionCount":0,"currencies":[]}`+"\n" {
		t.Fatalf("empty year: %d %s", r.status, r.raw)
	}
	// The current year runs to today (Asia/Tashkent); skipped when the
	// request straddles midnight.
	before = time.Now().In(tashkentZone)
	r = o.do("GET", w.pa+"/analytics/year?year="+strconv.Itoa(before.Year()), nil, nil)
	if after := time.Now().In(tashkentZone); after.Format(time.DateOnly) == before.Format(time.DateOnly) {
		if r.status != 200 || r.body["throughDate"] != before.Format(time.DateOnly) || r.body["days"] != float64(before.YearDay()) {
			t.Fatalf("current year: %d %s", r.status, r.raw)
		}
	}

	// Oila boyligi: months is an optional integer from 1 to 24 (12 by default).
	for _, q := range []string{"?months=", "?months=abc", "?months=3.0", "?months=1e1", "?months=99999999999999999999"} {
		r = o.do("GET", w.pa+"/analytics/net-worth"+q, nil, nil)
		expect(t, "net worth "+q, r, 422, httpx.CodeValidationFailed)
		if !strings.Contains(r.raw, `"fields":{"months":"invalid"}`) {
			t.Fatalf("net worth %q details: %s", q, r.raw)
		}
	}
	for _, q := range []string{"0", "25", "-1"} {
		r = o.do("GET", w.pa+"/analytics/net-worth?months="+q, nil, nil)
		expect(t, "net worth "+q, r, 422, httpx.CodeValidationFailed)
		if !strings.Contains(r.raw, `"fields":{"months":"out_of_range"}`) {
			t.Fatalf("net worth %s details: %s", q, r.raw)
		}
	}
	for q, n := range map[string]int{"": 12, "?months=1": 1, "?months=24": 24} {
		r = o.do("GET", w.pa+"/analytics/net-worth"+q, nil, nil)
		months, _ := r.body["months"].([]any)
		if r.status != 200 || len(months) != n {
			t.Fatalf("net worth %q: %d %s", q, r.status, r.raw)
		}
		last, _ := months[n-1].(map[string]any)
		if last["complete"] != false || last["rates"] == nil || last["positions"] == nil {
			t.Fatalf("net worth %q, the current month: %s", q, r.raw)
		}
	}

	// Yaqin toʻlovlar: days is an optional integer from 1 to 62 (30 by
	// default); lists are empty, not null.
	for _, q := range []string{"?days=", "?days=abc", "?days=3.0", "?days=1e1", "?days=99999999999999999999"} {
		r = o.do("GET", w.pa+"/upcoming"+q, nil, nil)
		expect(t, "upcoming "+q, r, 422, httpx.CodeValidationFailed)
		if !strings.Contains(r.raw, `"fields":{"days":"invalid"}`) {
			t.Fatalf("upcoming %q details: %s", q, r.raw)
		}
	}
	for _, q := range []string{"0", "63", "-1"} {
		r = o.do("GET", w.pa+"/upcoming?days="+q, nil, nil)
		expect(t, "upcoming "+q, r, 422, httpx.CodeValidationFailed)
		if !strings.Contains(r.raw, `"fields":{"days":"out_of_range"}`) {
			t.Fatalf("upcoming %s details: %s", q, r.raw)
		}
	}
	for q, n := range map[string]int{"": 30, "?days=1": 1, "?days=62": 62} {
		before := time.Now().In(tashkentZone)
		r = o.do("GET", w.pa+"/upcoming"+q, nil, nil)
		if r.status != 200 || r.body["days"] != float64(n) || r.body["more"] != float64(0) ||
			!strings.Contains(r.raw, `"items":[`) || !strings.Contains(r.raw, `"currencies":[`) {
			t.Fatalf("upcoming %q: %d %s", q, r.status, r.raw)
		}
		// today and through are the household's dates; skipped when the
		// request straddles midnight.
		if after := time.Now().In(tashkentZone); after.Format(time.DateOnly) == before.Format(time.DateOnly) {
			if r.body["today"] != before.Format(time.DateOnly) || r.body["through"] != before.AddDate(0, 0, n-1).Format(time.DateOnly) {
				t.Fatalf("upcoming %q dates: %s", q, r.raw)
			}
		}
	}

	// Exports.
	tx := o.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 12345, "accountId": w.cashA, "categoryId": w.foodA, "note": "=1+1"}, nil)
	expect(t, "tx", tx, 201, "")
	when := tx.body["occurredAt"].(string)
	// The range is taken around the transaction itself: it is dated now, so a
	// fixed year would leave it out once the calendar moves on.
	txAt, perr := time.Parse(time.RFC3339Nano, when)
	if perr != nil {
		t.Fatalf("occurredAt %q: %v", when, perr)
	}
	csvRange := "from=" + txAt.Add(-24*time.Hour).UTC().Format(time.RFC3339) + "&to=" + txAt.Add(24*time.Hour).UTC().Format(time.RFC3339)
	r = o.do("GET", w.pa+"/export/transactions.csv?"+csvRange, nil, nil)
	if r.status != 200 || r.header.Get("Content-Type") != "text/csv; charset=utf-8" ||
		!strings.HasPrefix(r.header.Get("Content-Disposition"), `attachment; filename=rozgor-amallar-`) ||
		!strings.HasPrefix(r.raw, "\xef\xbb\xbfSana;Vaqt;Turi;") || !strings.Contains(r.raw, ";123,45;UZS;") || !strings.Contains(r.raw, ";'=1+1;") {
		t.Fatalf("csv (%s): %d %v %q", when, r.status, r.header, r.raw)
	}
	expect(t, "csv without from", o.do("GET", w.pa+"/export/transactions.csv?to="+febTo, nil, nil), 422, httpx.CodeValidationFailed)
	r = o.do("GET", w.pa+"/export/transactions.xlsx?from=2026-01-01T00:00:00Z&to=2027-01-01T00:00:00Z", nil, nil)
	if r.status != 200 || r.header.Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" ||
		!strings.HasPrefix(r.header.Get("Content-Disposition"), `attachment; filename=rozgor-amallar-`) ||
		!strings.HasSuffix(r.header.Get("Content-Disposition"), ".xlsx") || !strings.HasPrefix(r.raw, "PK\x03\x04") {
		t.Fatalf("xlsx: %d %v %.100q", r.status, r.header, r.raw)
	}
	expect(t, "xlsx without from", o.do("GET", w.pa+"/export/transactions.xlsx?to="+febTo, nil, nil), 422, httpx.CodeValidationFailed)
	expect(t, "xlsx over 400 days", o.do("GET", w.pa+"/export/transactions.xlsx?from=2025-01-01T00:00:00Z&to=2026-03-01T00:00:00Z", nil, nil),
		422, httpx.CodeValidationFailed)
	r = o.do("GET", w.pa+"/export/household.json", nil, nil)
	if r.status != 200 || !strings.HasPrefix(r.header.Get("Content-Type"), "application/json") || r.body["format"] != "rozgor.household" ||
		!strings.HasSuffix(r.header.Get("Content-Disposition"), ".json") {
		t.Fatalf("json export: %d %v %.300s", r.status, r.header, r.raw)
	}

	// Chat.
	r = o.do("GET", w.pa+"/chat", nil, nil)
	c, _ := r.body["chat"].(map[string]any)
	if c == nil || c["title"] != "A guruh" || c["weeklyDigest"] != true || c["linkedAt"] == nil || strings.Contains(r.raw, s(w.chatSeq)) {
		t.Fatalf("chat: %s", r.raw)
	}
	expect(t, "chat empty patch", o.do("PATCH", w.pa+"/chat", map[string]any{}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "unlink", o.do("DELETE", w.pa+"/chat", nil, nil), 204, "")
	if r := o.do("GET", w.pa+"/chat", nil, nil); r.status != 200 || r.raw != "{\"chat\":null}\n" {
		t.Fatalf("no chat: %s", r.raw)
	}
	expect(t, "patch without chat", o.do("PATCH", w.pa+"/chat", map[string]any{"monthlyReport": false}, nil), 404, httpx.CodeNotFound)

	// Rates.
	sqlID(t, w.st, "INSERT INTO exchange_rates (rate_on, currency, uzs_per_unit) VALUES ('2026-02-02', 'USD', 12734.56), ('2026-02-02', 'EUR', 13450) RETURNING 1")
	r = o.do("GET", "/api/v1/rates?date=2026-02-05", nil, nil)
	if r.status != 200 || r.raw != `{"date":"2026-02-02","base":"UZS","rates":{"EUR":"13450.0000","USD":"12734.5600"}}`+"\n" {
		t.Fatalf("rates: %s", r.raw)
	}
	if r := o.do("GET", "/api/v1/rates?date=2000-01-01", nil, nil); r.raw != `{"date":null,"base":"UZS","rates":{}}`+"\n" {
		t.Fatalf("no rates: %s", r.raw)
	}
}
