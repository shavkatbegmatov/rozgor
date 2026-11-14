package app

import (
	"strconv"
	"strings"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

// TestDebtOpeningAndNewFiltersAPI: debt_opening on the wire, the optional
// initial.accountId, purpose on PATCH, the fee following its transfer,
// rejectedMine and relatedId.
func TestDebtOpeningAndNewFiltersAPI(t *testing.T) {
	w := newWorld(t)
	o := w.owner
	s := func(v int64) string { return strconv.FormatInt(v, 10) }
	r := o.do("POST", w.pa+"/debts", map[string]any{"direction": "borrowed", "counterparty": map[string]any{"name": "Doʻkon", "kind": "shop"},
		"initial": map[string]any{"amountMinor": 120_000, "note": "daftarda"}}, nil)
	expect(t, "debt with an old balance", r, 201, "")
	debt := num(r, "id")
	if num(r, "balanceMinor") != 120_000 {
		t.Fatalf("debt: %s", r.raw)
	}
	r = o.do("GET", w.pa+"/transactions?type=debt_opening&debtId="+s(debt), nil, nil)
	items := r.body["items"].([]any)
	if r.status != 200 || len(items) != 1 {
		t.Fatalf("opening in history: %s", r.raw)
	}
	op := items[0].(map[string]any)
	if op["accountId"] != nil || op["categoryId"] != nil || op["debtDeltaMinor"].(float64) != 120_000 || op["note"] != "daftarda" {
		t.Fatalf("opening: %v", op)
	}
	expect(t, "initial.accountId 0", o.do("POST", w.pa+"/debts", map[string]any{"direction": "lent", "counterparty": map[string]any{"name": "X"},
		"initial": map[string]any{"amountMinor": 1, "accountId": 0}}, nil), 422, httpx.CodeValidationFailed)
	r = o.do("POST", w.pa+"/transactions", map[string]any{"type": "debt_opening", "amountMinor": 30_000, "debtId": debt}, nil)
	if r.status != 201 || r.body["accountId"] != nil || r.body["debtDeltaMinor"].(float64) != 30_000 {
		t.Fatalf("debt_opening: %s", r.raw)
	}
	opening := num(r, "id")
	expect(t, "debt_opening with accountId", o.do("POST", w.pa+"/transactions", map[string]any{"type": "debt_opening", "amountMinor": 1, "accountId": w.cashA, "debtId": debt}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "debt_opening without debtId", o.do("POST", w.pa+"/transactions", map[string]any{"type": "debt_opening", "amountMinor": 1}, nil), 422, httpx.CodeValidationFailed)
	r = o.do("PATCH", w.pa+"/transactions/"+s(opening), map[string]any{"amountMinor": 40_000, "note": "tuzatildi"}, nil)
	if r.status != 200 || r.body["debtDeltaMinor"].(float64) != 40_000 {
		t.Fatalf("edit opening: %s", r.raw)
	}
	if r = o.do("GET", w.pa+"/debts/"+s(debt), nil, nil); num(r, "balanceMinor") != 160_000 {
		t.Fatalf("balance: %s", r.raw)
	}
	r = o.do("GET", w.pa+"/summary?from=2000-01-01T00:00:00Z&to=2100-01-01T00:00:00Z", nil, nil)
	if r.status != 200 || strings.Contains(r.raw, "160000") || strings.Contains(r.raw, "40000") {
		t.Fatalf("summary includes an opening: %s", r.raw)
	}
	expect(t, "delete opening", o.do("DELETE", w.pa+"/transactions/"+s(opening), nil, nil), 204, "")

	// purpose on PATCH: set, null clears, not on an expense.
	r = o.do("POST", w.pa+"/transactions", map[string]any{"type": "transfer", "amountMinor": 9, "accountId": w.cashA, "toAccountId": w.freshAccount(), "feeMinor": 1}, nil)
	expect(t, "transfer", r, 201, "")
	tr := num(r, "id")
	if r = o.do("PATCH", w.pa+"/transactions/"+s(tr), map[string]any{"purpose": "allowance"}, nil); r.status != 200 || r.body["purpose"] != "allowance" {
		t.Fatalf("purpose: %s", r.raw)
	}
	if r = o.do("PATCH", w.pa+"/transactions/"+s(tr), map[string]any{"purpose": nil}, nil); r.status != 200 || r.body["purpose"] != nil {
		t.Fatalf("purpose null: %s", r.raw)
	}
	expect(t, "purpose on an expense", o.do("PATCH", w.pa+"/transactions/"+s(w.freshTx()), map[string]any{"purpose": "gift"}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "bad purpose", o.do("PATCH", w.pa+"/transactions/"+s(tr), map[string]any{"purpose": "x"}, nil), 422, httpx.CodeValidationFailed)

	// relatedId: the fee of the transfer.
	r = o.do("GET", w.pa+"/transactions?relatedId="+s(tr), nil, nil)
	if items := r.body["items"].([]any); r.status != 200 || len(items) != 1 || int64(items[0].(map[string]any)["relatedId"].(float64)) != tr {
		t.Fatalf("relatedId: %s", r.raw)
	}
	expect(t, "bad relatedId", o.do("GET", w.pa+"/transactions?relatedId=abc", nil, nil), 422, httpx.CodeValidationFailed)

	// The fee follows the source; another currency is refused with fee_currency.
	r = o.do("POST", w.pa+"/accounts", map[string]any{"name": "Dollar", "type": "cash", "currency": "USD"}, nil)
	expect(t, "usd account", r, 201, "")
	usd := num(r, "id")
	r = o.do("PATCH", w.pa+"/transactions/"+s(tr), map[string]any{"accountId": usd, "amountMinor": 1, "toAmountMinor": 9}, nil)
	expect(t, "fee in another currency", r, 422, httpx.CodeValidationFailed)
	if f := r.body["error"].(map[string]any)["details"].(map[string]any)["fields"].(map[string]any); f["accountId"] != "fee_currency" {
		t.Fatalf("details: %s", r.raw)
	}
	src := w.freshAccount()
	expect(t, "move source", o.do("PATCH", w.pa+"/transactions/"+s(tr), map[string]any{"accountId": src}, nil), 200, "")
	r = o.do("GET", w.pa+"/transactions?relatedId="+s(tr), nil, nil)
	if fee := r.body["items"].([]any)[0].(map[string]any); int64(fee["accountId"].(float64)) != src {
		t.Fatalf("fee did not follow: %s", r.raw)
	}

	// rejectedMine: the adult rejects the owner's transfer.
	adult := w.roles["adult"]
	r = o.do("POST", w.pa+"/accounts", map[string]any{"name": "Kattalar", "type": "cash", "ownerMemberId": adult.memberID}, nil)
	expect(t, "adult account", r, 201, "")
	r = o.do("POST", w.pa+"/transactions", map[string]any{"type": "transfer", "amountMinor": 3, "accountId": w.cashA, "toAccountId": num(r, "id")}, nil)
	expect(t, "to adult", r, 201, "")
	rej := num(r, "id")
	expect(t, "reject", adult.do("POST", w.pa+"/transactions/"+s(rej)+"/confirm", map[string]any{"accept": false}, nil), 200, "")
	r = o.do("GET", w.pa+"/transactions?rejectedMine=true", nil, nil)
	if items := r.body["items"].([]any); len(items) != 1 || int64(items[0].(map[string]any)["id"].(float64)) != rej {
		t.Fatalf("rejectedMine: %s", r.raw)
	}
	if r = adult.do("GET", w.pa+"/transactions?rejectedMine=true", nil, nil); len(r.body["items"].([]any)) != 0 {
		t.Fatalf("adult rejectedMine: %s", r.raw)
	}
	expect(t, "bad rejectedMine", o.do("GET", w.pa+"/transactions?rejectedMine=1", nil, nil), 422, httpx.CodeValidationFailed)
}
