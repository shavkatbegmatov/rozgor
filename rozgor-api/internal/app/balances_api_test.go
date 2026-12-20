package app

import (
	"strconv"
	"strings"
	"testing"
)

func findBal(t *testing.T, r resp, accountID int64) map[string]any {
	t.Helper()
	list, ok := r.body["balances"].([]any)
	if !ok {
		t.Fatalf("missing balances array: %s", r.raw)
	}
	for _, raw := range list {
		m, _ := raw.(map[string]any)
		if int64(m["accountId"].(float64)) == accountID {
			return m
		}
	}
	t.Fatalf("balance for account %d missing in %s", accountID, r.raw)
	return nil
}

func TestTransactionBalancesAPIAndRoles(t *testing.T) {
	w := newWorld(t)
	s := func(v int64) string { return strconv.FormatInt(v, 10) }

	// Seed income on cashA (1 000 000 tiyin).
	r := w.owner.do("POST", w.pa+"/transactions", map[string]any{
		"type": "income", "amountMinor": 1_000_000, "accountId": w.cashA, "categoryId": w.salaryA,
		"statedBalanceMinor": 1_000_000, "statedBalanceSource": "bank", "verifyBalance": true,
	}, nil)
	expect(t, "create verified income", r, 201, "")
	b := findBal(t, r, w.cashA)
	if b["status"] != "verified" || int64(b["balanceAfterMinor"].(float64)) != 1_000_000 || b["statedSource"] != "bank" {
		t.Fatalf("income balance: %v", b)
	}

	// Expense by proxy with manual stated balance (mismatch by +5 000).
	proxy := w.roles["proxy"]
	r = proxy.do("POST", w.pa+"/transactions", map[string]any{
		"type": "expense", "amountMinor": 250_000, "accountId": w.cashA, "categoryId": w.foodA,
		"statedBalanceMinor": 755_000,
	}, nil)
	expect(t, "proxy create with stated", r, 201, "")
	expID := num(r, "id")
	b = findBal(t, r, w.cashA)
	if b["status"] != "mismatch" || int64(b["balanceAfterMinor"].(float64)) != 750_000 || int64(b["diffMinor"].(float64)) != 5_000 {
		t.Fatalf("proxy expense balance: %v", b)
	}

	// Proxy can read and update statedBalanceMinor, but cannot verify/unverify (403).
	balPath := w.pa + "/transactions/" + s(expID) + "/balances/" + s(w.cashA)
	r = proxy.do("PUT", balPath, map[string]any{"statedBalanceMinor": 750_000, "source": "manual"}, nil)
	expect(t, "proxy set stated", r, 200, "")
	if findBal(t, r, w.cashA)["status"] != "matched" {
		t.Fatalf("expected matched after proxy update: %s", r.raw)
	}
	r = proxy.do("PUT", balPath, map[string]any{"verified": true}, nil)
	expect(t, "proxy verify forbidden", r, 403, "forbidden")

	// Viewer can read, cannot write (403).
	viewer := w.roles["viewer"]
	r = viewer.do("GET", w.pa+"/transactions/"+s(expID), nil, nil)
	expect(t, "viewer read", r, 200, "")
	if findBal(t, r, w.cashA)["status"] != "matched" {
		t.Fatalf("viewer balance status: %s", r.raw)
	}
	r = viewer.do("PUT", balPath, map[string]any{"statedBalanceMinor": 750_000}, nil)
	expect(t, "viewer write forbidden", r, 403, "forbidden")

	// Adult can verify.
	adult := w.roles["adult"]
	r = adult.do("PUT", balPath, map[string]any{"verified": true}, nil)
	expect(t, "adult verify", r, 200, "")
	if findBal(t, r, w.cashA)["status"] != "verified" {
		t.Fatalf("adult verify status: %s", r.raw)
	}

	// Foreign outsider gets 404 even on valid IDs.
	r = w.outsider.do("PUT", balPath, map[string]any{"statedBalanceMinor": 0}, nil)
	expect(t, "outsider 404", r, 404, "not_found")
}

func TestSealedSecretBalanceByOtherAdult(t *testing.T) {
	w := newSecretWorld(t)
	balPath := w.txPath() + "/balances/" + strconv.FormatInt(w.cashA, 10)

	// Owner cannot see secret category/note, yet CAN set stated balance and verify on the card!
	r := w.owner.do("PUT", balPath, map[string]any{
		"statedBalanceMinor": 7_500_000,
		"source":             "bank",
		"verified":           true,
	}, nil)
	expect(t, "owner verifies sealed secret tx balance", r, 200, "")
	if strings.Contains(r.raw, "Velosiped") || strings.Contains(r.raw, "Sovgʻalar") {
		t.Fatalf("secret leaked on balance update: %s", r.raw)
	}
	b := findBal(t, r, w.cashA)
	if b["status"] != "verified" || int64(b["balanceAfterMinor"].(float64)) != 7_500_000 {
		t.Fatalf("sealed secret verified balance: %v", b)
	}
}

func TestAccountAllowNegativeLifecycle(t *testing.T) {
	w := newWorld(t)

	// Default account has allowNegative = false.
	r := w.owner.do("POST", w.pa+"/accounts", map[string]any{
		"name": "Debet", "type": "card", "cardLast4": "1234",
	}, nil)
	expect(t, "create default debit card", r, 201, "")
	if got, ok := r.body["allowNegative"].(bool); !ok || got {
		t.Fatalf("expected allowNegative=false, got %v", r.body["allowNegative"])
	}
	debetID := strconv.FormatInt(num(r, "id"), 10)

	// Credit card created with allowNegative = true.
	r = w.owner.do("POST", w.pa+"/accounts", map[string]any{
		"name": "Kredit", "type": "card", "cardLast4": "5678", "allowNegative": true,
	}, nil)
	expect(t, "create credit card", r, 201, "")
	if got, ok := r.body["allowNegative"].(bool); !ok || !got {
		t.Fatalf("expected allowNegative=true, got %v", r.body["allowNegative"])
	}

	// PATCH updates allowNegative back and forth under rozgor_app RLS.
	r = w.owner.do("PATCH", w.pa+"/accounts/"+debetID, map[string]any{"allowNegative": true}, nil)
	expect(t, "enable allowNegative", r, 200, "")
	if got, ok := r.body["allowNegative"].(bool); !ok || !got {
		t.Fatalf("expected allowNegative=true after patch, got %v", r.body["allowNegative"])
	}
	r = w.owner.do("PATCH", w.pa+"/accounts/"+debetID, map[string]any{"allowNegative": false}, nil)
	expect(t, "disable allowNegative", r, 200, "")
	if got, ok := r.body["allowNegative"].(bool); !ok || got {
		t.Fatalf("expected allowNegative=false after patch, got %v", r.body["allowNegative"])
	}
}
