package app

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

// utilWorld is world with utility resources in both households.
type utilWorld struct {
	*world
	propA, svcA int64
	propB, svcB int64
	readingB    int64
	ruleB       int64
}

func newUtilWorld(t *testing.T) *utilWorld {
	w := &utilWorld{world: newWorld(t)}
	w.propA = w.freshProperty()
	w.svcA = w.freshService()
	ob := w.outsider
	r := ob.do("POST", w.pb+"/properties", map[string]any{"name": "B uy"}, nil)
	expect(t, "B property", r, 201, "")
	w.propB = num(r, "id")
	r = ob.do("POST", w.pb+"/utility-services", map[string]any{"propertyId": w.propB, "kind": "gas", "unit": "m3"}, nil)
	expect(t, "B service", r, 201, "")
	w.svcB = num(r, "id")
	r = ob.do("POST", w.pb+"/utility-services/"+strconv.FormatInt(w.svcB, 10)+"/readings", map[string]any{"value": 10, "readingOn": "2026-01-01"}, nil)
	expect(t, "B reading", r, 201, "")
	w.readingB = num(r, "id")
	sqlID(t, w.st, "UPDATE meter_readings SET photo_file_id = 'b-photo' WHERE id = $1 RETURNING id", w.readingB)
	r = ob.do("POST", w.pb+"/recurring", map[string]any{"title": "B ijara", "kind": "expense", "categoryId": w.foodB, "frequency": "monthly", "dayOfMonth": 5}, nil)
	expect(t, "B rule", r, 201, "")
	w.ruleB = num(r, "id")
	return w
}

func (w *utilWorld) freshProperty() int64 {
	r := w.owner.do("POST", w.pa+"/properties", map[string]any{"name": "Dala hovli", "kind": "dacha"}, nil)
	expect(w.t, "fresh property", r, 201, "")
	return num(r, "id")
}

func (w *utilWorld) freshService() int64 {
	r := w.owner.do("POST", w.pa+"/utility-services", map[string]any{"propertyId": w.propA, "kind": "electricity", "unit": "kwh",
		"tariff": []any{map[string]any{"upTo": 200, "priceMinor": 45000}, map[string]any{"upTo": nil, "priceMinor": 90000}}}, nil)
	expect(w.t, "fresh service", r, 201, "")
	return num(r, "id")
}

// freshReading is a reading of a fresh service (readings are one per day).
func (w *utilWorld) freshReading() (service, reading int64) {
	service = w.freshService()
	r := w.owner.do("POST", w.pa+"/utility-services/"+strconv.FormatInt(service, 10)+"/readings", map[string]any{"value": 100.5, "readingOn": "2026-01-01"}, nil)
	expect(w.t, "fresh reading", r, 201, "")
	return service, num(r, "id")
}

func (w *utilWorld) freshRule() int64 {
	r := w.owner.do("POST", w.pa+"/recurring", map[string]any{"title": "Ijara", "kind": "expense", "categoryId": w.foodA, "frequency": "monthly", "dayOfMonth": 28}, nil)
	expect(w.t, "fresh rule", r, 201, "")
	return num(r, "id")
}

// TestUtilitiesRolesAndIsolation runs every 3-bosqich endpoint as every role
// of household A and as the owner of household B.
func TestUtilitiesRolesAndIsolation(t *testing.T) {
	w := newUtilWorld(t)
	id := func(v int64) string { return strconv.FormatInt(v, 10) }
	svcPath := func(s int64) string { return w.pa + "/utility-services/" + id(s) }
	readingPath := func(s, r int64) string { return svcPath(s) + "/readings/" + id(r) }
	cases := []struct {
		name string
		perm perm
		ok   int
		prep func() request
	}{
		{"list properties", permRead, 200, func() request { return request{"GET", w.pa + "/properties?includeArchived=true", nil} }},
		{"list services", permRead, 200, func() request { return request{"GET", w.pa + "/utility-services", nil} }},
		{"get service", permRead, 200, func() request { return request{"GET", svcPath(w.svcA), nil} }},
		{"list readings", permRead, 200, func() request { return request{"GET", svcPath(w.svcA) + "/readings?limit=5", nil} }},
		{"list rules", permRead, 200, func() request { return request{"GET", w.pa + "/recurring?includeArchived=true", nil} }},
		{"service payments", permRead, 200, func() request { return request{"GET", w.pa + "/transactions?utilityServiceId=" + id(w.svcA), nil} }},
		{"rule payments", permRead, 200, func() request {
			return request{"GET", w.pa + "/transactions?recurringRuleId=" + id(w.freshRule()), nil}
		}},
		{"send photo", permRead, 202, func() request {
			s, r := w.freshReading()
			sqlID(t, w.st, "UPDATE meter_readings SET photo_file_id = 'a-photo' WHERE id = $1 RETURNING id", r)
			return request{"POST", readingPath(s, r) + "/send-photo", nil}
		}},

		{"create property", permManage, 201, func() request {
			return request{"POST", w.pa + "/properties", map[string]any{"name": "Kvartira", "kind": "apartment"}}
		}},
		{"update property", permManage, 200, func() request {
			return request{"PATCH", w.pa + "/properties/" + id(w.freshProperty()), map[string]any{"note": "ijarada", "archived": true}}
		}},
		{"create service", permManage, 201, func() request {
			return request{"POST", w.pa + "/utility-services", map[string]any{"propertyId": w.propA, "kind": "internet", "billingDay": 5}}
		}},
		{"update service", permManage, 200, func() request {
			return request{"PATCH", svcPath(w.freshService()), map[string]any{"provider": "Hududiy elektr", "readingDay": 25, "categoryId": nil}}
		}},
		{"create rule", permManage, 201, func() request {
			return request{"POST", w.pa + "/recurring", map[string]any{"title": "Bogʻcha", "kind": "expense", "categoryId": w.foodA,
				"frequency": "weekly", "weekday": 1, "amountMinor": 50000, "accountId": w.cashA}}
		}},
		{"update rule", permManage, 200, func() request {
			return request{"PATCH", w.pa + "/recurring/" + id(w.freshRule()), map[string]any{"paused": true, "remindDaysBefore": 3}}
		}},

		{"create reading", permWrite, 201, func() request {
			return request{"POST", svcPath(w.freshService()) + "/readings", map[string]any{"value": 12345.678, "balanceMinor": 5000}}
		}},
		{"update reading", permWrite, 200, func() request {
			s, r := w.freshReading()
			return request{"PATCH", readingPath(s, r), map[string]any{"value": 101, "note": "tuzatildi"}}
		}},
		{"delete reading", permWrite, 204, func() request {
			s, r := w.freshReading()
			return request{"DELETE", readingPath(s, r), nil}
		}},
		{"skip rule", permWrite, 200, func() request { return request{"POST", w.pa + "/recurring/" + id(w.freshRule()) + "/skip", nil} }},
		{"pay a service", permWrite, 201, func() request {
			return request{"POST", w.pa + "/transactions", map[string]any{"type": "expense", "amountMinor": 7, "accountId": w.cashA,
				"categoryId": w.foodA, "utilityServiceId": w.svcA}}
		}},
		{"pay a rule", permWrite, 201, func() request {
			return request{"POST", w.pa + "/transactions", map[string]any{"type": "expense", "amountMinor": 7, "accountId": w.cashA,
				"categoryId": w.foodA, "recurringRuleId": w.freshRule()}}
		}},
		{"link a payment", permWrite, 200, func() request {
			return request{"PATCH", w.pa + "/transactions/" + id(w.freshTx()), map[string]any{"utilityServiceId": w.svcA}}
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
			switch {
			case granted[c.perm][role]:
				expect(t, c.name+" as "+role, r, c.ok, "")
			default:
				expect(t, c.name+" as "+role, r, 403, httpx.CodeForbidden)
			}
		}
		req := c.prep()
		expect(t, c.name+" from another household", w.outsider.do(req.method, req.path, req.body, nil), 404, httpx.CodeNotFound)
	}
}

// TestUtilitiesForeignIDs: the owner of A uses ids of B in the path and the body.
func TestUtilitiesForeignIDs(t *testing.T) {
	w := newUtilWorld(t)
	o := w.owner
	s := func(v int64) string { return strconv.FormatInt(v, 10) }
	svcA, readingA := w.freshReading()
	ruleA := w.freshRule()
	tx := w.freshTx()
	rule := func(edit map[string]any) map[string]any {
		b := map[string]any{"title": "X", "kind": "expense", "categoryId": w.foodA, "frequency": "monthly", "dayOfMonth": 1}
		for k, v := range edit {
			b[k] = v
		}
		return b
	}
	for _, c := range []struct {
		name string
		req  request
	}{
		{"patch B's property", request{"PATCH", w.pa + "/properties/" + s(w.propB), map[string]any{"name": "x"}}},
		{"service propertyId", request{"POST", w.pa + "/utility-services", map[string]any{"propertyId": w.propB, "kind": "gas"}}},
		{"service categoryId", request{"POST", w.pa + "/utility-services", map[string]any{"propertyId": w.propA, "kind": "gas", "categoryId": w.foodB}}},
		{"get B's service", request{"GET", w.pa + "/utility-services/" + s(w.svcB), nil}},
		{"patch B's service", request{"PATCH", w.pa + "/utility-services/" + s(w.svcB), map[string]any{"name": "x"}}},
		{"patch service propertyId", request{"PATCH", w.pa + "/utility-services/" + s(svcA), map[string]any{"propertyId": w.propB}}},
		{"patch service categoryId", request{"PATCH", w.pa + "/utility-services/" + s(svcA), map[string]any{"categoryId": w.foodB}}},
		{"B's readings", request{"GET", w.pa + "/utility-services/" + s(w.svcB) + "/readings", nil}},
		{"reading of B's service", request{"POST", w.pa + "/utility-services/" + s(w.svcB) + "/readings", map[string]any{"value": 20}}},
		{"patch B's reading", request{"PATCH", w.pa + "/utility-services/" + s(svcA) + "/readings/" + s(w.readingB), map[string]any{"value": 1}}},
		{"patch B's reading under B's service", request{"PATCH", w.pa + "/utility-services/" + s(w.svcB) + "/readings/" + s(w.readingB), map[string]any{"value": 1}}},
		{"delete B's reading", request{"DELETE", w.pa + "/utility-services/" + s(svcA) + "/readings/" + s(w.readingB), nil}},
		{"A's reading under B's service", request{"DELETE", w.pa + "/utility-services/" + s(w.svcB) + "/readings/" + s(readingA), nil}},
		{"send B's photo", request{"POST", w.pa + "/utility-services/" + s(w.svcB) + "/readings/" + s(w.readingB) + "/send-photo", nil}},
		{"patch B's rule", request{"PATCH", w.pa + "/recurring/" + s(w.ruleB), map[string]any{"title": "x"}}},
		{"skip B's rule", request{"POST", w.pa + "/recurring/" + s(w.ruleB) + "/skip", nil}},
		{"rule categoryId", request{"POST", w.pa + "/recurring", rule(map[string]any{"categoryId": w.foodB})}},
		{"rule accountId", request{"POST", w.pa + "/recurring", rule(map[string]any{"accountId": w.cashB})}},
		{"rule memberId", request{"POST", w.pa + "/recurring", rule(map[string]any{"memberId": w.outsider.memberID})}},
		{"rule utilityServiceId", request{"POST", w.pa + "/recurring", rule(map[string]any{"utilityServiceId": w.svcB})}},
		{"patch rule accountId", request{"PATCH", w.pa + "/recurring/" + s(ruleA), map[string]any{"accountId": w.cashB}}},
		{"patch rule categoryId", request{"PATCH", w.pa + "/recurring/" + s(ruleA), map[string]any{"categoryId": w.foodB}}},
		{"patch rule memberId", request{"PATCH", w.pa + "/recurring/" + s(ruleA), map[string]any{"memberId": w.virtualB}}},
		{"patch rule utilityServiceId", request{"PATCH", w.pa + "/recurring/" + s(ruleA), map[string]any{"utilityServiceId": w.svcB}}},
		{"tx utilityServiceId", request{"POST", w.pa + "/transactions", map[string]any{"type": "expense", "amountMinor": 1, "accountId": w.cashA,
			"categoryId": w.foodA, "utilityServiceId": w.svcB}}},
		{"tx recurringRuleId", request{"POST", w.pa + "/transactions", map[string]any{"type": "expense", "amountMinor": 1, "accountId": w.cashA,
			"categoryId": w.foodA, "recurringRuleId": w.ruleB}}},
		{"patch tx utilityServiceId", request{"PATCH", w.pa + "/transactions/" + s(tx), map[string]any{"utilityServiceId": w.svcB}}},
		{"service in B's path", request{"GET", w.pb + "/utility-services/" + s(svcA), nil}},
	} {
		expect(t, c.name, o.do(c.req.method, c.req.path, c.req.body, nil), 404, httpx.CodeNotFound)
	}
	for _, q := range []string{"utilityServiceId=" + s(w.svcB), "recurringRuleId=" + s(w.ruleB)} {
		r := o.do("GET", w.pa+"/transactions?"+q, nil, nil)
		if r.status != 200 || len(r.body["items"].([]any)) != 0 {
			t.Fatalf("filter %s: %s", q, r.raw)
		}
	}
	// B's data is unchanged and A's lists do not show it.
	if n := sqlID(t, w.st, "SELECT count(*) FROM notifications WHERE kind = 'reading_photo' AND household_id = $1", w.b); n != 0 {
		t.Fatalf("B's photo sent: %d", n)
	}
	r := w.outsider.do("GET", w.pb+"/recurring", nil, nil)
	if items := r.body["items"].([]any); len(items) != 1 || items[0].(map[string]any)["title"] != "B ijara" || items[0].(map[string]any)["nextDueOn"] == nil {
		t.Fatalf("B's rule: %s", r.raw)
	}
	for _, p := range []string{"/properties?includeArchived=true", "/utility-services?includeArchived=true", "/recurring?includeArchived=true"} {
		if r := o.do("GET", w.pa+p, nil, nil); strings.Contains(r.raw, "B uy") || strings.Contains(r.raw, "B ijara") || strings.Contains(r.raw, fmt.Sprintf(`"id":%d,"propertyId":%d`, w.svcB, w.propB)) {
			t.Fatalf("B listed in A %s: %s", p, r.raw)
		}
	}
}

func TestUtilitiesAPIContract(t *testing.T) {
	w := newUtilWorld(t)
	o := w.owner
	s := func(v int64) string { return strconv.FormatInt(v, 10) }
	r := o.do("GET", w.pa+"/utility-services/"+s(w.svcA), nil, nil)
	expect(t, "get service", r, 200, "")
	for _, k := range []string{"id", "propertyId", "kind", "name", "provider", "accountNumber", "unit", "hasMeter", "prepaid", "tariff",
		"currency", "categoryId", "billingDay", "readingDay", "archived", "status"} {
		if _, ok := r.body[k]; !ok {
			t.Fatalf("UtilityService lacks %s: %s", k, r.raw)
		}
	}
	if r.body["name"] != "Elektr" || r.body["hasMeter"] != true || r.body["currency"] != "UZS" ||
		!strings.Contains(r.raw, `"tariff":[{"upTo":200,"priceMinor":45000},{"upTo":null,"priceMinor":90000}]`) {
		t.Fatalf("service: %s", r.raw)
	}
	st := r.body["status"].(map[string]any)
	for _, k := range []string{"lastReading", "previousReading", "consumption", "days", "dailyAverage", "expectedCostMinor",
		"paidThisMonthMinor", "lastPaidAt", "prepaidBalanceMinor", "prepaidDaysLeft", "anomalyPercent"} {
		if _, ok := st[k]; !ok {
			t.Fatalf("UtilityStatus lacks %s: %s", k, r.raw)
		}
	}
	rp := w.pa + "/utility-services/" + s(w.svcA) + "/readings"
	r = o.do("POST", rp, map[string]any{"value": 1000.5, "readingOn": "2026-01-01"}, nil)
	expect(t, "reading", r, 201, "")
	for _, k := range []string{"id", "readingOn", "value", "reset", "balanceMinor", "hasPhoto", "note", "createdBy", "createdAt"} {
		if _, ok := r.body[k]; !ok {
			t.Fatalf("MeterReading lacks %s: %s", k, r.raw)
		}
	}
	if !strings.Contains(r.raw, `"value":1000.5`) || r.body["readingOn"] != "2026-01-01" || r.body["hasPhoto"] != false || strings.Contains(r.raw, "photoFileId") {
		t.Fatalf("reading: %s", r.raw)
	}
	expect(t, "second reading", o.do("POST", rp, map[string]any{"value": 1250.75, "readingOn": "2026-01-31"}, nil), 201, "")
	r = o.do("GET", w.pa+"/utility-services/"+s(w.svcA), nil, nil)
	if !strings.Contains(r.raw, `"consumption":250.25`) || !strings.Contains(r.raw, `"dailyAverage":8.342`) || !strings.Contains(r.raw, `"days":30`) ||
		!strings.Contains(r.raw, `"expectedCostMinor":13522500`) { // 200 × 45 000 + 50.25 × 90 000
		t.Fatalf("status: %s", r.raw)
	}
	expect(t, "same day", o.do("POST", rp, map[string]any{"value": 1300, "readingOn": "2026-01-31"}, nil), 409, httpx.CodeConflict)
	expect(t, "below", o.do("POST", rp, map[string]any{"value": 1, "readingOn": "2026-02-01"}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "four decimals", o.do("POST", rp, map[string]any{"value": 1.0005}, nil), 400, httpx.CodeBadRequest)
	expect(t, "value as text", o.do("POST", rp, `{"value":"12"}`, nil), 400, httpx.CodeBadRequest)
	expect(t, "photoFileId from the API", o.do("POST", rp, map[string]any{"value": 2000, "photoFileId": "x"}, nil), 400, httpx.CodeBadRequest)
	expect(t, "bad date", o.do("POST", rp, map[string]any{"value": 2000, "readingOn": "01.02.2026"}, nil), 400, httpx.CodeBadRequest)
	expect(t, "empty patch", o.do("PATCH", rp+"/1", map[string]any{}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "bad limit", o.do("GET", rp+"?limit=121", nil, nil), 422, httpx.CodeValidationFailed)
	expect(t, "archived on create", o.do("POST", w.pa+"/utility-services", map[string]any{"propertyId": w.propA, "kind": "gas", "archived": true}, nil), 400, httpx.CodeBadRequest)
	expect(t, "archived property on create", o.do("POST", w.pa+"/properties", map[string]any{"name": "X", "archived": true}, nil), 400, httpx.CodeBadRequest)
	expect(t, "bad tariff", o.do("POST", w.pa+"/utility-services", map[string]any{"propertyId": w.propA, "kind": "gas", "unit": "m3",
		"tariff": []any{map[string]any{"upTo": 100, "priceMinor": 1}}}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "bad includeArchived", o.do("GET", w.pa+"/properties?includeArchived=yes", nil, nil), 422, httpx.CodeValidationFailed)

	// A rule, paid twice for the same due date through the API: the second is the same transaction.
	r = o.do("POST", w.pa+"/recurring", map[string]any{"title": "Ijara", "kind": "expense", "categoryId": w.foodA, "frequency": "yearly",
		"month": 9, "dayOfMonth": 1, "amountMinor": 1_000_000, "remindDaysBefore": 0}, nil)
	expect(t, "rule", r, 201, "")
	for _, k := range []string{"id", "title", "kind", "amountMinor", "currency", "accountId", "categoryId", "memberId", "frequency", "weekday",
		"dayOfMonth", "month", "nextDueOn", "remindDaysBefore", "utilityServiceId", "paused", "archived", "lastPaidAt"} {
		if _, ok := r.body[k]; !ok {
			t.Fatalf("RecurringRule lacks %s: %s", k, r.raw)
		}
	}
	rule := num(r, "id")
	due := r.body["nextDueOn"].(string)
	if r.body["memberId"].(float64) != float64(o.memberID) || r.body["weekday"] != nil || r.body["lastPaidAt"] != nil || len(due) != 10 {
		t.Fatalf("rule: %s", r.raw)
	}
	pay := map[string]any{"type": "expense", "amountMinor": 1_000_000, "accountId": w.cashA, "categoryId": w.foodA, "recurringRuleId": rule}
	r = o.do("POST", w.pa+"/transactions", pay, nil)
	expect(t, "pay", r, 201, "")
	if num(r, "recurringRuleId") != rule || r.body["utilityServiceId"] != nil {
		t.Fatalf("payment: %s", r.raw)
	}
	r = o.do("GET", w.pa+"/recurring", nil, nil)
	got := r.body["items"].([]any)[0].(map[string]any)
	if got["nextDueOn"] == due || got["lastPaidAt"] == nil {
		t.Fatalf("after paying: %s", r.raw)
	}
	expect(t, "income on an expense rule", o.do("POST", w.pa+"/transactions", map[string]any{"type": "income", "amountMinor": 1, "accountId": w.cashA,
		"categoryId": w.salaryA, "recurringRuleId": rule}, nil), 422, httpx.CodeValidationFailed)
	r = o.do("PATCH", w.pa+"/recurring/"+s(rule), map[string]any{"nextDueOn": due}, nil)
	expect(t, "move back", r, 200, "")
	first := sqlID(t, w.st, "SELECT id FROM transactions WHERE recurring_rule_id = $1", rule)
	r = o.do("POST", w.pa+"/transactions", pay, nil)
	if r.status != 200 || num(r, "id") != first {
		t.Fatalf("second payment for the same date: %d %s", r.status, r.raw)
	}
	expect(t, "not on schedule", o.do("PATCH", w.pa+"/recurring/"+s(rule), map[string]any{"nextDueOn": "2030-09-02"}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "paused on create", o.do("POST", w.pa+"/recurring", map[string]any{"title": "X", "paused": true}, nil), 400, httpx.CodeBadRequest)
	expect(t, "empty rule patch", o.do("PATCH", w.pa+"/recurring/"+s(rule), map[string]any{}, nil), 422, httpx.CodeValidationFailed)

	// Limits and their texts.
	if _, err := w.st.Pool.Exec(context.Background(), "INSERT INTO properties (household_id, name) SELECT $1, 'P' || g FROM generate_series(1, 19) g", w.a); err != nil {
		t.Fatal(err)
	}
	r = o.do("POST", w.pa+"/properties", map[string]any{"name": "Ortiqcha"}, nil)
	expect(t, "21st property", r, 409, httpx.CodeLimitReached)
	if !strings.Contains(r.raw, "20 ta obyekt") {
		t.Fatalf("limit text: %s", r.raw)
	}
}

func TestSendPhotoNeedsBot(t *testing.T) {
	srv, _, st := newServer(t, devEnv, nil)
	o := signIn(t, srv, "Ota")
	r := o.do("POST", "/api/v1/households", map[string]any{"name": "Uy"}, nil)
	p := fmt.Sprintf("/api/v1/households/%d", num(r, "id"))
	r = o.do("POST", p+"/properties", map[string]any{"name": "Uy"}, nil)
	r = o.do("POST", p+"/utility-services", map[string]any{"propertyId": num(r, "id"), "kind": "gas", "unit": "m3"}, nil)
	svc := num(r, "id")
	r = o.do("POST", fmt.Sprintf("%s/utility-services/%d/readings", p, svc), map[string]any{"value": 5}, nil)
	expect(t, "reading", r, 201, "")
	path := fmt.Sprintf("%s/utility-services/%d/readings/%d/send-photo", p, svc, num(r, "id"))
	expect(t, "no photo", o.do("POST", path, nil, nil), 404, httpx.CodeNotFound)
	sqlID(t, st, "UPDATE meter_readings SET photo_file_id = 'x' WHERE id = $1 RETURNING id", num(r, "id"))
	expect(t, "no bot", o.do("POST", path, nil, nil), 503, httpx.CodeTelegramNotConfigured)
}

// TestUtilitiesAPIPeriodsAndDueDates: utilityPeriod on transactions,
// recurringDueOn on create, {dueOn} on skip and the rule moving back when its
// latest payment is deleted, per the contract.
func TestUtilitiesAPIPeriodsAndDueDates(t *testing.T) {
	w := newUtilWorld(t)
	o := w.owner
	s := func(v int64) string { return strconv.FormatInt(v, 10) }
	tx := func(extra map[string]any) map[string]any {
		b := map[string]any{"type": "expense", "amountMinor": 10_000, "accountId": w.cashA, "categoryId": w.foodA}
		for k, v := range extra {
			b[k] = v
		}
		return b
	}
	// A payment for a named month; the default is the month of its date (household zone).
	r := o.do("POST", w.pa+"/transactions", tx(map[string]any{"utilityServiceId": w.svcA, "utilityPeriod": "2026-03"}), nil)
	expect(t, "payment for March", r, 201, "")
	if r.body["utilityPeriod"] != "2026-03" {
		t.Fatalf("utilityPeriod: %s", r.raw)
	}
	paid := num(r, "id")
	r = o.do("POST", w.pa+"/transactions", tx(map[string]any{"utilityServiceId": w.svcA, "occurredAt": "2026-04-30T19:30:00Z"}), nil)
	expect(t, "default period", r, 201, "")
	if r.body["utilityPeriod"] != "2026-05" { // 00:30 on 1 May in Tashkent
		t.Fatalf("default period: %s", r.raw)
	}
	r = o.do("POST", w.pa+"/transactions", tx(nil), nil)
	if v, ok := r.body["utilityPeriod"]; !ok || v != nil {
		t.Fatalf("unlinked payment: %s", r.raw)
	}
	plain := num(r, "id")
	expect(t, "period without a service", o.do("POST", w.pa+"/transactions", tx(map[string]any{"utilityPeriod": "2026-03"}), nil), 422, httpx.CodeValidationFailed)
	for _, bad := range []string{"2026-13", "2026-3", "03.2026", "2026-03-01"} {
		expect(t, "period "+bad, o.do("POST", w.pa+"/transactions", tx(map[string]any{"utilityServiceId": w.svcA, "utilityPeriod": bad}), nil), 400, httpx.CodeBadRequest)
	}
	// Editing the period and the link.
	r = o.do("PATCH", w.pa+"/transactions/"+s(paid), map[string]any{"utilityPeriod": "2026-04"}, nil)
	if r.status != 200 || r.body["utilityPeriod"] != "2026-04" {
		t.Fatalf("patch period: %d %s", r.status, r.raw)
	}
	r = o.do("PATCH", w.pa+"/transactions/"+s(paid), map[string]any{"utilityServiceId": nil}, nil)
	if r.status != 200 || r.body["utilityServiceId"] != nil || r.body["utilityPeriod"] != nil {
		t.Fatalf("unlink: %d %s", r.status, r.raw)
	}
	expect(t, "period of an unlinked payment", o.do("PATCH", w.pa+"/transactions/"+s(plain), map[string]any{"utilityPeriod": "2026-04"}, nil), 422, httpx.CodeValidationFailed)
	r = o.do("PATCH", w.pa+"/transactions/"+s(plain), map[string]any{"utilityServiceId": w.svcA, "utilityPeriod": "2026-02"}, nil)
	if r.status != 200 || r.body["utilityPeriod"] != "2026-02" {
		t.Fatalf("link with a period: %d %s", r.status, r.raw)
	}

	// recurringDueOn: the date shown on screen.
	rule := w.freshRule()
	ruleDue := func() string {
		t.Helper()
		r := o.do("GET", w.pa+"/recurring", nil, nil)
		for _, it := range r.body["items"].([]any) {
			if m := it.(map[string]any); int64(m["id"].(float64)) == rule {
				return m["nextDueOn"].(string)
			}
		}
		t.Fatalf("rule %d not listed: %s", rule, r.raw)
		return ""
	}
	due := ruleDue()
	dueT, _ := time.Parse(time.DateOnly, due)
	next := dueT.AddDate(0, 1, 0).Format(time.DateOnly)
	pay := tx(map[string]any{"recurringRuleId": rule, "recurringDueOn": due})
	r = o.do("POST", w.pa+"/transactions", pay, nil)
	expect(t, "pay the date shown", r, 201, "")
	first := num(r, "id")
	r = o.do("POST", w.pa+"/transactions", pay, nil) // a second tap after the rule moved on
	if r.status != 200 || num(r, "id") != first {
		t.Fatalf("second tap: %d %s", r.status, r.raw)
	}
	if got := ruleDue(); got != next {
		t.Fatalf("after paying: %s", got)
	}
	expect(t, "a date never due", o.do("POST", w.pa+"/transactions", tx(map[string]any{"recurringRuleId": rule,
		"recurringDueOn": dueT.AddDate(0, -1, 0).Format(time.DateOnly)}), nil), 409, httpx.CodeConflict)
	expect(t, "bad recurringDueOn", o.do("POST", w.pa+"/transactions", tx(map[string]any{"recurringRuleId": rule, "recurringDueOn": "28.12.2026"}), nil), 400, httpx.CodeBadRequest)
	expect(t, "recurringDueOn without a rule", o.do("POST", w.pa+"/transactions", tx(map[string]any{"recurringDueOn": due}), nil), 422, httpx.CodeValidationFailed)

	// Deleting the latest payment moves the rule back to its date.
	expect(t, "delete the payment", o.do("DELETE", w.pa+"/transactions/"+s(first), nil, nil), 204, "")
	if got := ruleDue(); got != due {
		t.Fatalf("after deleting the latest payment: %s", got)
	}

	// Skip with the date shown: a repeated tap skips nothing more.
	w.roles["proxy"].do("POST", w.pa+"/recurring/"+s(rule)+"/skip", map[string]any{"dueOn": due}, nil)
	for range 2 {
		r = w.roles["proxy"].do("POST", w.pa+"/recurring/"+s(rule)+"/skip", map[string]any{"dueOn": due}, nil)
		if r.status != 200 || r.body["nextDueOn"] != next {
			t.Fatalf("skip with dueOn: %d %s", r.status, r.raw)
		}
	}
	r = o.do("POST", w.pa+"/recurring/"+s(rule)+"/skip", `{}`, nil)
	if r.status != 200 || r.body["nextDueOn"] != dueT.AddDate(0, 2, 0).Format(time.DateOnly) {
		t.Fatalf("skip with an empty object: %d %s", r.status, r.raw)
	}
	r = o.do("POST", w.pa+"/recurring/"+s(rule)+"/skip", nil, nil)
	if r.status != 200 || r.body["nextDueOn"] != dueT.AddDate(0, 3, 0).Format(time.DateOnly) {
		t.Fatalf("skip without a body: %d %s", r.status, r.raw)
	}
	expect(t, "bad dueOn", o.do("POST", w.pa+"/recurring/"+s(rule)+"/skip", map[string]any{"dueOn": "tomorrow"}, nil), 400, httpx.CodeBadRequest)
	expect(t, "unknown field", o.do("POST", w.pa+"/recurring/"+s(rule)+"/skip", map[string]any{"due": due}, nil), 400, httpx.CodeBadRequest)
}
