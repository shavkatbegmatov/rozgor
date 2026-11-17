package app

import (
	"strconv"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

// laterDay is a due date that stays in the future whatever day the tests run
// on: a debt's due date may not be before the day it is opened (today), so a
// fixed date would start failing once the calendar passes it.
func laterDay() string { return strconv.Itoa(time.Now().Year()+3) + "-05-01" }

// TestConfirmEndpointRoles: only the named member decides, whatever their
// role; everyone else in the household is 403, another household 404.
func TestConfirmEndpointRoles(t *testing.T) {
	w := newWorld(t)
	s := func(v int64) string { return strconv.FormatInt(v, 10) }
	actors := map[string]actor{"owner": w.owner}
	for role, a := range w.roles {
		actors[role] = a
	}
	for _, named := range []string{"adult", "proxy", "viewer"} {
		m := actors[named]
		r := w.owner.do("POST", w.pa+"/accounts", map[string]any{"name": "Shaxsiy", "type": "cash", "ownerMemberId": m.memberID}, nil)
		expect(t, "account of "+named, r, 201, "")
		r = w.owner.do("POST", w.pa+"/transactions", map[string]any{"type": "transfer", "amountMinor": 10, "accountId": w.cashA, "toAccountId": num(r, "id")}, nil)
		expect(t, "transfer to "+named, r, 201, "")
		if r.body["confirmStatus"] != "pending" || num(r, "confirmMemberId") != m.memberID {
			t.Fatalf("transfer to %s: %s", named, r.raw)
		}
		path := w.pa + "/transactions/" + s(num(r, "id")) + "/confirm"
		for role, a := range actors {
			switch {
			case role == named:
			case role == "child":
				// 6-bosqich: a transaction outside a child's wallet does not exist for it.
				expect(t, role+" decides for "+named, a.do("POST", path, map[string]any{"accept": true}, nil), 404, httpx.CodeNotFound)
			default:
				expect(t, role+" decides for "+named, a.do("POST", path, map[string]any{"accept": true}, nil), 403, httpx.CodeForbidden)
			}
		}
		expect(t, "outsider decides", w.outsider.do("POST", path, map[string]any{"accept": true}, nil), 404, httpx.CodeNotFound)
		expect(t, "no accept", m.do("POST", path, map[string]any{}, nil), 422, httpx.CodeValidationFailed)
		r = m.do("POST", path, map[string]any{"accept": named != "proxy"}, nil)
		want := "confirmed"
		if named == "proxy" {
			want = "rejected"
		}
		if r.status != 200 || r.body["confirmStatus"] != want {
			t.Fatalf("%s decides: %s", named, r.raw)
		}
		expect(t, named+" decides twice", m.do("POST", path, map[string]any{"accept": true}, nil), 409, httpx.CodeConflict)
	}
	// 6-bosqich: a child's account: the child is asked (it sees its wallet).
	child := w.roles["child"]
	r := w.owner.do("POST", w.pa+"/accounts", map[string]any{"name": "Bola", "type": "cash", "ownerMemberId": child.memberID}, nil)
	expect(t, "child account", r, 201, "")
	r = w.owner.do("POST", w.pa+"/transactions", map[string]any{"type": "transfer", "amountMinor": 10, "accountId": w.cashA, "toAccountId": num(r, "id")}, nil)
	if r.status != 201 || r.body["confirmStatus"] != "pending" || num(r, "confirmMemberId") != child.memberID {
		t.Fatalf("transfer to the child: %s", r.raw)
	}
	path := w.pa + "/transactions/" + s(num(r, "id")) + "/confirm"
	expect(t, "viewer decides for the child", w.roles["viewer"].do("POST", path, map[string]any{"accept": true}, nil), 403, httpx.CodeForbidden)
	if r = child.do("POST", path, map[string]any{"accept": true}, nil); r.status != 200 || r.body["confirmStatus"] != "confirmed" {
		t.Fatalf("child decides: %s", r.raw)
	}
	r = w.roles["viewer"].do("GET", w.pa+"/transactions?awaitingMe=true", nil, nil)
	if r.status != 200 || len(r.body["items"].([]any)) != 0 {
		t.Fatalf("viewer awaiting after deciding: %s", r.raw)
	}
	expect(t, "bad awaitingMe", w.owner.do("GET", w.pa+"/transactions?awaitingMe=yes", nil, nil), 422, httpx.CodeValidationFailed)
}

func TestDebtAPIContract(t *testing.T) {
	w := newWorld(t)
	o := w.owner
	s := func(v int64) string { return strconv.FormatInt(v, 10) }
	due := laterDay()
	r := o.do("POST", w.pa+"/debts", map[string]any{
		"direction": "lent", "title": "Telefon", "dueOn": due,
		"counterparty": map[string]any{"name": "Akmal", "phone": "+998901234567"},
		"initial":      map[string]any{"amountMinor": 300_000, "accountId": w.cashA, "note": "naqd"},
	}, nil)
	expect(t, "create debt", r, 201, "")
	for _, k := range []string{"id", "kind", "direction", "counterpartyId", "memberId", "memberAId", "memberBId", "currency", "title",
		"openedOn", "dueOn", "planAmountMinor", "planDay", "balanceMinor", "closed", "createdAt"} {
		if _, ok := r.body[k]; !ok {
			t.Fatalf("Debt lacks %s: %s", k, r.raw)
		}
	}
	if r.body["kind"] != "external" || r.body["direction"] != "lent" || r.body["dueOn"] != due || num(r, "balanceMinor") != 300_000 ||
		r.body["currency"] != "UZS" || num(r, "memberId") != o.memberID || r.body["memberAId"] != nil || r.body["closed"] != false {
		t.Fatalf("debt: %s", r.raw)
	}
	debt := num(r, "id")
	path := w.pa + "/debts/" + s(debt)

	r = o.do("GET", w.pa+"/transactions?debtId="+s(debt), nil, nil)
	items := r.body["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("movements: %s", r.raw)
	}
	tx := items[0].(map[string]any)
	for _, k := range []string{"debtId", "debtDeltaMinor", "relatedId", "purpose", "confirmStatus", "confirmMemberId"} {
		if _, ok := tx[k]; !ok {
			t.Fatalf("Transaction lacks %s: %s", k, r.raw)
		}
	}
	if tx["type"] != "debt_out" || tx["debtDeltaMinor"].(float64) != 300_000 || tx["confirmStatus"] != "none" || tx["note"] != "naqd" {
		t.Fatalf("initial movement: %v", tx)
	}

	r = o.do("POST", w.pa+"/transactions", map[string]any{"type": "debt_charge", "amountMinor": 300_000, "categoryId": sqlID(t, w.st,
		"SELECT id FROM categories WHERE household_id = $1 AND system_key = 'debt_writeoff'", w.a), "debtId": debt}, nil)
	if r.status != 201 || r.body["accountId"] != nil || r.body["debtDeltaMinor"].(float64) != -300_000 {
		t.Fatalf("write-off: %s", r.raw)
	}
	expect(t, "debt_charge with accountId", o.do("POST", w.pa+"/transactions", map[string]any{"type": "debt_charge", "amountMinor": 1, "accountId": w.cashA, "categoryId": w.foodA, "debtId": debt}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "overpayment", o.do("POST", w.pa+"/transactions", map[string]any{"type": "debt_in", "amountMinor": 1, "accountId": w.cashA, "debtId": debt}, nil), 422, httpx.CodeValidationFailed)

	expect(t, "close", o.do("PATCH", path, map[string]any{"closed": true}, nil), 200, "")
	expectArchivedField(t, "movement on closed", o.do("POST", w.pa+"/transactions", map[string]any{"type": "debt_out", "amountMinor": 1, "accountId": w.cashA, "debtId": debt}, nil), "debtId")
	r = o.do("GET", w.pa+"/debts?state=closed", nil, nil)
	if r.status != 200 || len(r.body["items"].([]any)) != 1 {
		t.Fatalf("closed list: %s", r.raw)
	}
	expect(t, "reopen", o.do("PATCH", path, map[string]any{"closed": false}, nil), 200, "")
	expect(t, "new movement", o.do("POST", w.pa+"/transactions", map[string]any{"type": "debt_out", "amountMinor": 1, "accountId": w.cashA, "debtId": debt}, nil), 201, "")
	r = o.do("PATCH", path, map[string]any{"closed": true}, nil)
	expect(t, "close unsettled", r, 422, httpx.CodeValidationFailed)
	if f := r.body["error"].(map[string]any)["details"].(map[string]any)["fields"].(map[string]any); f["closed"] != "not_settled" {
		t.Fatalf("details: %s", r.raw)
	}
	r = o.do("PATCH", path, map[string]any{"dueOn": nil, "planAmountMinor": 5000, "planDay": 10}, nil)
	if r.status != 200 || r.body["dueOn"] != nil || num(r, "planDay") != 10 || num(r, "planAmountMinor") != 5000 {
		t.Fatalf("plan: %s", r.raw)
	}
	expect(t, "plan day alone", o.do("PATCH", path, map[string]any{"planDay": 11}, nil), 422, httpx.CodeValidationFailed)
	r = o.do("PATCH", path, map[string]any{"planAmountMinor": nil, "planDay": nil}, nil)
	if r.status != 200 || r.body["planDay"] != nil {
		t.Fatalf("plan cleared: %s", r.raw)
	}
	expect(t, "bad date", o.do("PATCH", path, map[string]any{"dueOn": "01.05.2030"}, nil), 400, httpx.CodeBadRequest)
	expect(t, "empty patch", o.do("PATCH", path, map[string]any{}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "bad state", o.do("GET", w.pa+"/debts?state=bogus", nil, nil), 422, httpx.CodeValidationFailed)
	expect(t, "no direction", o.do("POST", w.pa+"/debts", map[string]any{"counterparty": map[string]any{"name": "X"}}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "both counterparty forms", o.do("POST", w.pa+"/debts", map[string]any{"direction": "lent", "counterpartyId": 1, "counterparty": map[string]any{"name": "X"}}, nil), 422, httpx.CodeValidationFailed)

	// Internal debt through a transfer, removed by internalDebt: null.
	r = o.do("POST", w.pa+"/accounts", map[string]any{"name": "Kattalar", "type": "cash", "ownerMemberId": w.roles["adult"].memberID}, nil)
	adultAcc := num(r, "id")
	r = o.do("POST", w.pa+"/transactions", map[string]any{"type": "transfer", "amountMinor": 70, "accountId": w.cashA, "toAccountId": adultAcc, "internalDebt": "lend", "purpose": "allowance"}, nil)
	if r.status != 201 || r.body["debtId"] == nil || r.body["purpose"] != "allowance" || r.body["confirmStatus"] != "pending" {
		t.Fatalf("internal lend: %s", r.raw)
	}
	pair, lend := num(r, "debtId"), num(r, "id")
	r = o.do("GET", w.pa+"/debts/"+s(pair), nil, nil)
	if r.body["kind"] != "internal" || r.body["direction"] != nil || num(r, "memberAId") != o.memberID || num(r, "memberBId") != w.roles["adult"].memberID || num(r, "balanceMinor") != 70 {
		t.Fatalf("pair: %s", r.raw)
	}
	expect(t, "patch internal debt", o.do("PATCH", w.pa+"/debts/"+s(pair), map[string]any{"title": "x"}, nil), 422, httpx.CodeValidationFailed)
	r = o.do("PATCH", w.pa+"/transactions/"+s(lend), map[string]any{"internalDebt": nil}, nil)
	if r.status != 200 || r.body["debtId"] != nil || r.body["confirmStatus"] != "pending" {
		t.Fatalf("unlink: %s", r.raw)
	}
	if r = o.do("GET", w.pa+"/debts/"+s(pair), nil, nil); num(r, "balanceMinor") != 0 {
		t.Fatalf("pair after unlink: %s", r.raw)
	}
	expect(t, "internal repay on an expense", o.do("PATCH", w.pa+"/transactions/"+s(w.freshTx()), map[string]any{"internalDebt": "repay"}, nil), 422, httpx.CodeValidationFailed)

	// Counterparties.
	r = o.do("GET", w.pa+"/counterparties", nil, nil)
	if items := r.body["items"].([]any); len(items) != 1 || items[0].(map[string]any)["phone"] != "+998901234567" {
		t.Fatalf("counterparties: %s", r.raw)
	}
	cp := int64(r.body["items"].([]any)[0].(map[string]any)["id"].(float64))
	r = o.do("PATCH", w.pa+"/counterparties/"+s(cp), map[string]any{"phone": nil, "kind": "bank", "archived": true}, nil)
	if r.status != 200 || r.body["phone"] != nil || r.body["kind"] != "bank" || r.body["archived"] != true {
		t.Fatalf("patch counterparty: %s", r.raw)
	}
	expectArchivedField(t, "debt with archived counterparty", o.do("POST", w.pa+"/debts", map[string]any{"direction": "lent", "counterpartyId": cp}, nil), "counterpartyId")
	expect(t, "bad phone", o.do("POST", w.pa+"/counterparties", map[string]any{"name": "Y", "phone": "abc"}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "bad kind", o.do("POST", w.pa+"/counterparties", map[string]any{"name": "Y", "kind": "alien"}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "no name", o.do("POST", w.pa+"/counterparties", map[string]any{"kind": "shop"}, nil), 422, httpx.CodeValidationFailed)
	// clientId: a repeated submit returns the existing debt with 200 and
	// records nothing again.
	keyed := map[string]any{"direction": "lent", "clientId": "5f0c2a7e-1d3b-4c8a-9e6f-0a1b2c3d4e5f",
		"counterparty": map[string]any{"name": "Takror"}, "initial": map[string]any{"amountMinor": 7, "accountId": w.cashA}}
	first := o.do("POST", w.pa+"/debts", keyed, nil)
	expect(t, "keyed debt", first, 201, "")
	again := o.do("POST", w.pa+"/debts", keyed, nil)
	expect(t, "repeated clientId", again, 200, "")
	if num(again, "id") != num(first, "id") || num(again, "balanceMinor") != 7 {
		t.Fatalf("repeat: %s vs %s", again.raw, first.raw)
	}
	if n := sqlID(t, w.st, "SELECT count(*) FROM counterparties WHERE household_id = $1 AND name = 'Takror'", w.a); n != 1 {
		t.Fatalf("counterparty recorded %d times", n)
	}
	expect(t, "bad clientId", o.do("POST", w.pa+"/debts", map[string]any{"direction": "lent", "clientId": "x", "counterparty": map[string]any{"name": "Y"}}, nil), 422, httpx.CodeValidationFailed)
}
