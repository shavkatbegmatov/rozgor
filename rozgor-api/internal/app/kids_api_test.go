package app

import (
	"context"
	"fmt"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

// ── 6-bosqich: bolalar rejimi ───────────────────────────────────────────────

// The child column of the older role matrices (ledger, planning, utilities):
// a case named here answers a child with this status, every other one 403.
var (
	childLedgerMatrix = map[string]int{
		"list accounts": 200, "list categories": 200, "list transactions": 200, "summary": 200,
		"debt history": 200, "awaiting me": 200, "rejected mine": 200, "related": 200, "frequent expenses": 200,
		// The world's child has no account yet: the owner's account is not its own.
		"create transaction": 422,
		// Transactions outside its wallet do not exist for a child.
		"get transaction": 404, "update transaction": 404, "delete transaction": 404,
		"update opening": 404, "update adjustment note": 404, "delete opening": 404, "delete adjustment": 404,
		"update debt movement": 404, "delete debt movement": 404, "update transfer purpose": 404,
	}
	childPlanningMatrix  = map[string]int{"list goals": 200, "create goal": 422}
	childUtilitiesMatrix = map[string]int{"service payments": 200, "rule payments": 200}
)

// expectRole is the assertion of the role matrices: a granted role gets ok,
// a child what child[name] says (403 when absent), anyone else 403.
func expectRole(t *testing.T, name, role string, r resp, granted bool, ok int, child map[string]int) {
	t.Helper()
	switch {
	case role == "child":
		want, found := child[name]
		if !found {
			want = 403
		}
		expect(t, name+" as child", r, want, codeOf(want))
	case granted:
		expect(t, name+" as "+role, r, ok, "")
	default:
		expect(t, name+" as "+role, r, 403, httpx.CodeForbidden)
	}
}

func codeOf(status int) string {
	switch status {
	case 403:
		return httpx.CodeForbidden
	case 404:
		return httpx.CodeNotFound
	case 422:
		return httpx.CodeValidationFailed
	case 409:
		return httpx.CodeConflict
	}
	return ""
}

// kidsWorld: household A with the parent (owner), an adult, a child "kid"
// with two accounts (cash and a card) and a goal, a second child "sib" with
// its own wallet, and household B (newWorld's outsider). Every account has
// a distinct name, so a leak shows up as a name in a response.
type kidsWorld struct {
	*utilWorld
	kid, sib                     actor
	parentCash, parentCard       int64
	kidCash, kidCard, sibCash    int64
	goalKid, goalParent, goalB   int64
	txParent, txSib, txKid       int64
	allowance                    int64 // parent → kid, pending the kid's decision
	circleA, giftA, budgetA, cpA int64
}

// Names and numbers that must never reach the kid.
var kidSecrets = []string{
	"Ota hamyoni", "Ota kartasi", "Singil hamyoni", "B hamyoni", "B karta", "Mashina", "B maqsad",
	"ota xarajati", "singil xarajati", "7777700", "7727700", "3330000", "Oila doirasi",
}

func sqlExec(t *testing.T, w *world, sql string, args ...any) {
	t.Helper()
	if _, err := w.st.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// addChild signs a user in and makes them a child of A with a cash wallet.
func (w *kidsWorld) addChild(name string) actor {
	a := signIn(w.t, w.srv, name)
	a.memberID = sqlID(w.t, w.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'child', $3) RETURNING id", w.a, a.userID, name)
	sqlExec(w.t, w.world, "SELECT seed_member_defaults($1, $2)", w.a, a.memberID)
	return a
}

func (w *kidsWorld) rename(by actor, path string, id int64, name string) {
	expect(w.t, "rename "+name, by.do("PATCH", path+"/accounts/"+strconv.FormatInt(id, 10), map[string]any{"name": name}, nil), 200, "")
}

func newKidsWorld(t *testing.T) *kidsWorld {
	w := &kidsWorld{utilWorld: newUtilWorld(t)}
	o := w.owner
	// The world's child gets its wallet; a sibling joins.
	w.kid = w.roles["child"]
	sqlExec(t, w.world, "SELECT seed_member_defaults($1, $2)", w.a, w.kid.memberID)
	w.kidCash = sqlID(t, w.st, "SELECT id FROM accounts WHERE household_id = $1 AND owner_member_id = $2", w.a, w.kid.memberID)
	w.sib = w.addChild("Singil")
	w.sibCash = sqlID(t, w.st, "SELECT id FROM accounts WHERE household_id = $1 AND owner_member_id = $2", w.a, w.sib.memberID)
	w.parentCash = w.cashA
	w.rename(o, w.pa, w.parentCash, "Ota hamyoni")
	w.rename(o, w.pa, w.kidCash, "Bola hamyoni")
	w.rename(o, w.pa, w.sibCash, "Singil hamyoni")
	w.rename(w.outsider, w.pb, w.cashB, "B hamyoni")
	expect(t, "B card", w.outsider.do("PATCH", w.pb+"/accounts/"+strconv.FormatInt(w.accountB2, 10), map[string]any{"cardLast4": "5678"}, nil), 200, "")

	r := o.do("POST", w.pa+"/accounts", map[string]any{"name": "Ota kartasi", "type": "card", "cardLast4": "1234", "openingBalanceMinor": 7_777_700}, nil)
	expect(t, "parent card", r, 201, "")
	w.parentCard = num(r, "id")
	r = o.do("POST", w.pa+"/accounts", map[string]any{"name": "Bola karta", "type": "card", "cardLast4": "5678", "ownerMemberId": w.kid.memberID}, nil)
	expect(t, "kid card", r, 201, "")
	w.kidCard = num(r, "id")

	r = o.do("POST", w.pa+"/goals", map[string]any{"title": "Velosiped", "targetMinor": 500_000, "accountId": w.kidCard}, nil)
	expect(t, "kid goal", r, 201, "")
	w.goalKid = num(r, "id")
	r = o.do("POST", w.pa+"/goals", map[string]any{"title": "Mashina", "targetMinor": 9_000_000, "accountId": w.parentCard}, nil)
	expect(t, "parent goal", r, 201, "")
	w.goalParent = num(r, "id")
	r = w.outsider.do("POST", w.pb+"/goals", map[string]any{"title": "B maqsad", "targetMinor": 500, "accountId": w.accountB2}, nil)
	expect(t, "B goal", r, 201, "")
	w.goalB = num(r, "id")

	r = o.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 3_330_000, "accountId": w.parentCash, "categoryId": w.foodA, "note": "ota xarajati"}, nil)
	expect(t, "parent expense", r, 201, "")
	w.txParent = num(r, "id")
	r = w.sib.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 2_000, "accountId": w.sibCash, "categoryId": w.foodA, "note": "singil xarajati"}, nil)
	expect(t, "sibling expense", r, 201, "")
	w.txSib = num(r, "id")
	w.allowance = w.giveAllowance(50_000)
	r = w.kid.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 10_000, "accountId": w.kidCash, "categoryId": w.foodA, "note": "muzqaymoq"}, nil)
	expect(t, "kid expense", r, 201, "")
	w.txKid = num(r, "id")

	r = o.do("POST", "/api/v1/circles", map[string]any{"name": "Oila doirasi", "householdId": w.a}, nil)
	expect(t, "circle", r, 201, "")
	w.circleA = num(r, "id")
	w.giftA = w.freshGift()
	r = o.do("POST", w.pa+"/budgets", map[string]any{"categoryId": w.foodA, "amountMinor": 1000}, nil)
	expect(t, "budget", r, 201, "")
	w.budgetA = num(r, "id")
	w.cpA = w.freshCounterparty()
	return w
}

// giveAllowance: the parent transfers pocket money from their card to the kid.
func (w *kidsWorld) giveAllowance(amount int64) int64 {
	r := w.owner.do("POST", w.pa+"/transactions", map[string]any{"type": "transfer", "amountMinor": amount, "accountId": w.parentCard,
		"toAccountId": w.kidCash, "purpose": "allowance", "note": "choʻntak puli"}, nil)
	expect(w.t, "allowance", r, 201, "")
	if r.body["confirmStatus"] != "pending" || num(r, "confirmMemberId") != w.kid.memberID {
		w.t.Fatalf("allowance is not pending the kid: %s", r.raw)
	}
	return num(r, "id")
}

func (w *kidsWorld) kidExpense(amount int64) int64 {
	r := w.kid.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": amount, "accountId": w.kidCash, "categoryId": w.foodA}, nil)
	expect(w.t, "kid expense", r, 201, "")
	return num(r, "id")
}

// noLeak fails when a response to the kid carries anything of what it does
// not own: another account's name or balance, another member's transaction
// or goal, the circle.
func noLeak(t *testing.T, what string, r resp) {
	t.Helper()
	for _, s := range kidSecrets {
		if strings.Contains(r.raw, s) {
			t.Fatalf("%s leaks %q: %s", what, s, r.raw)
		}
	}
}

var operationIDRe = regexp.MustCompile(`(?m)^\s+operationId:\s*(\w+)\s*$`)

// contractOperations reads every operationId of docs/openapi.yaml.
func contractOperations(t *testing.T) []string {
	t.Helper()
	b, err := os.ReadFile("../../../docs/openapi.yaml")
	if err != nil {
		t.Fatalf("read the contract: %v", err)
	}
	var out []string
	for _, m := range operationIDRe.FindAllStringSubmatch(string(b), -1) {
		out = append(out, m[1])
	}
	if len(out) < 90 {
		t.Fatalf("only %d operations in the contract", len(out))
	}
	return out
}

type kidOp struct {
	want int
	prep func() request
	skip string // why the operation is not called as the kid
}

// TestChildEveryOperation runs every operation of the contract as a child.
// An operation missing from the table fails the test, so a new endpoint
// cannot be forgotten: it is either on the contract's list for children
// (works, restricted to the child's own wallet, nothing foreign in the
// body) or 403 (circles: 404).
func TestChildEveryOperation(t *testing.T) {
	w := newKidsWorld(t)
	id := func(v int64) string { return strconv.FormatInt(v, 10) }
	pa, cx := w.pa, "/api/v1/circles/"+id(w.circleA)
	svc := func() int64 { return w.freshService() }
	reading := func() string {
		s, r := w.freshReading()
		return pa + "/utility-services/" + id(s) + "/readings/" + id(r)
	}
	authSkip := "authentication: not household-scoped, no role applies (calling it would replace the kid's session)"
	// Checkpoints: none of it is a child's, not even of its own wallet.
	kidCps := pa + "/accounts/" + id(w.kidCash) + "/checkpoints"
	r := w.owner.do("POST", kidCps, map[string]any{"at": checkpointAt(), "balanceMinor": 0}, nil)
	expect(t, "checkpoint of the kid's cash", r, 201, "")
	kidCp := kidCps + "/" + id(num(r, "id"))
	ops := map[string]kidOp{
		"getHealth":        {want: 200, prep: func() request { return request{"GET", "/healthz", nil} }},
		"getConfig":        {want: 200, prep: func() request { return request{"GET", "/api/v1/config", nil} }},
		"authTelegram":     {skip: authSkip},
		"createLoginLink":  {skip: authSkip},
		"pollLoginLink":    {skip: authSkip},
		"authDev":          {skip: authSkip},
		"logout":           {skip: authSkip},
		"getMe":            {want: 200, prep: func() request { return request{"GET", "/api/v1/me", nil} }},
		"updateMe":         {want: 200, prep: func() request { return request{"PATCH", "/api/v1/me", map[string]any{"locale": "uz"}} }},
		"listHouseholds":   {want: 200, prep: func() request { return request{"GET", "/api/v1/households", nil} }},
		"createHousehold":  {want: 201, prep: func() request { return request{"POST", "/api/v1/households", map[string]any{"name": "Bola uyi"}} }},
		"getHousehold":     {want: 200, prep: func() request { return request{"GET", pa, nil} }},
		"updateHousehold":  {want: 403, prep: func() request { return request{"PATCH", pa, map[string]any{"name": "x"}} }},
		"addVirtualMember": {want: 403, prep: func() request { return request{"POST", pa + "/members", map[string]any{"displayName": "x"}} }},
		"updateMember": {want: 403, prep: func() request {
			return request{"PATCH", pa + "/members/" + id(w.kid.memberID), map[string]any{"displayName": "x"}}
		}},
		"removeMember": {want: 403, prep: func() request { return request{"DELETE", pa + "/members/" + id(w.sib.memberID), nil} }},
		"listInvites":  {want: 403, prep: func() request { return request{"GET", pa + "/invites", nil} }},
		"createInvite": {want: 403, prep: func() request { return request{"POST", pa + "/invites", map[string]any{"role": "child"}} }},
		"revokeInvite": {want: 403, prep: func() request { return request{"DELETE", pa + "/invites/" + id(w.freshInvite()), nil} }},

		"listAccounts":  {want: 200, prep: func() request { return request{"GET", pa + "/accounts?includeArchived=true", nil} }},
		"createAccount": {want: 403, prep: func() request { return request{"POST", pa + "/accounts", map[string]any{"name": "x", "type": "cash"}} }},
		"updateAccount": {want: 403, prep: func() request {
			return request{"PATCH", pa + "/accounts/" + id(w.kidCash), map[string]any{"name": "x"}}
		}},
		"adjustAccountBalance": {want: 403, prep: func() request {
			return request{"POST", pa + "/accounts/" + id(w.kidCash) + "/adjust", map[string]any{"actualBalanceMinor": 1}}
		}},
		"listCategories": {want: 200, prep: func() request { return request{"GET", pa + "/categories", nil} }},
		"createCategory": {want: 403, prep: func() request {
			return request{"POST", pa + "/categories", map[string]any{"kind": "expense", "name": "x"}}
		}},
		"updateCategory": {want: 403, prep: func() request {
			return request{"PATCH", pa + "/categories/" + id(w.foodA), map[string]any{"name": "x"}}
		}},
		"listTransactions": {want: 200, prep: func() request { return request{"GET", pa + "/transactions?limit=100", nil} }},
		"createTransaction": {want: 201, prep: func() request {
			return request{"POST", pa + "/transactions", map[string]any{"type": "expense", "amountMinor": 500, "accountId": w.kidCard, "categoryId": w.foodA}}
		}},
		"getTransaction": {want: 200, prep: func() request { return request{"GET", pa + "/transactions/" + id(w.allowance), nil} }},
		"updateTransaction": {want: 200, prep: func() request {
			return request{"PATCH", pa + "/transactions/" + id(w.kidExpense(100)), map[string]any{"note": "tuzatdim"}}
		}},
		"deleteTransaction":    {want: 204, prep: func() request { return request{"DELETE", pa + "/transactions/" + id(w.kidExpense(100)), nil} }},
		"listFrequentExpenses": {want: 200, prep: func() request { return request{"GET", pa + "/frequent-expenses", nil} }},
		// Ekspert rejim: neither is part of a child's wallet, not even for its
		// own account and its own expense.
		"applyTransactionBatch": {want: 403, prep: func() request {
			return request{"POST", pa + "/transactions/batch", map[string]any{"operations": []any{
				map[string]any{"op": "update", "id": w.kidExpense(100), "patch": map[string]any{"note": "x"}},
			}}}
		}},
		"getAccountStatement": {want: 403, prep: func() request {
			return request{"GET", pa + "/accounts/" + id(w.kidCash) + "/statement?from=2020-01-01T00:00:00Z&to=2020-12-01T00:00:00Z", nil}
		}},
		"listAccountCheckpoints": {want: 403, prep: func() request { return request{"GET", kidCps, nil} }},
		"createAccountCheckpoint": {want: 403, prep: func() request {
			return request{"POST", kidCps, map[string]any{"at": checkpointAt(), "balanceMinor": 0}}
		}},
		"getAccountCheckpoint":         {want: 403, prep: func() request { return request{"GET", kidCp, nil} }},
		"updateAccountCheckpoint":      {want: 403, prep: func() request { return request{"PATCH", kidCp, map[string]any{"note": "x"}} }},
		"deleteAccountCheckpoint":      {want: 403, prep: func() request { return request{"DELETE", kidCp, nil} }},
		"reconcileAccountCheckpoint":   {want: 403, prep: func() request { return request{"POST", kidCp + "/reconcile", nil} }},
		"unreconcileAccountCheckpoint": {want: 403, prep: func() request { return request{"DELETE", kidCp + "/reconcile", nil} }},
		"getSummary": {want: 200, prep: func() request {
			return request{"GET", pa + "/summary?from=2020-01-01T00:00:00Z&to=2100-01-01T00:00:00Z", nil}
		}},
		"confirmTransaction": {want: 200, prep: func() request {
			return request{"POST", pa + "/transactions/" + id(w.giveAllowance(1_000)) + "/confirm", map[string]any{"accept": true}}
		}},

		"listCounterparties": {want: 403, prep: func() request { return request{"GET", pa + "/counterparties", nil} }},
		"createCounterparty": {want: 403, prep: func() request {
			return request{"POST", pa + "/counterparties", map[string]any{"name": "x", "kind": "person"}}
		}},
		"updateCounterparty": {want: 403, prep: func() request {
			return request{"PATCH", pa + "/counterparties/" + id(w.cpA), map[string]any{"note": "x"}}
		}},
		"listDebts": {want: 403, prep: func() request { return request{"GET", pa + "/debts", nil} }},
		"createDebt": {want: 403, prep: func() request {
			return request{"POST", pa + "/debts", map[string]any{"direction": "lent", "counterparty": map[string]any{"name": "x"}}}
		}},
		"getDebt": {want: 403, prep: func() request { return request{"GET", pa + "/debts/" + id(w.freshDebt()), nil} }},
		"updateDebt": {want: 403, prep: func() request {
			return request{"PATCH", pa + "/debts/" + id(w.freshDebt()), map[string]any{"title": "x"}}
		}},

		"listProperties": {want: 403, prep: func() request { return request{"GET", pa + "/properties", nil} }},
		"createProperty": {want: 403, prep: func() request {
			return request{"POST", pa + "/properties", map[string]any{"name": "Kvartira", "kind": "apartment"}}
		}},
		"updateProperty": {want: 403, prep: func() request {
			return request{"PATCH", pa + "/properties/" + id(w.propA), map[string]any{"note": "x"}}
		}},
		"listUtilityServices": {want: 403, prep: func() request { return request{"GET", pa + "/utility-services", nil} }},
		"createUtilityService": {want: 403, prep: func() request {
			return request{"POST", pa + "/utility-services", map[string]any{"propertyId": w.propA, "kind": "internet", "billingDay": 5}}
		}},
		"getUtilityService": {want: 403, prep: func() request { return request{"GET", pa + "/utility-services/" + id(w.svcA), nil} }},
		"updateUtilityService": {want: 403, prep: func() request {
			return request{"PATCH", pa + "/utility-services/" + id(svc()), map[string]any{"provider": "x"}}
		}},
		"listMeterReadings": {want: 403, prep: func() request { return request{"GET", pa + "/utility-services/" + id(w.svcA) + "/readings", nil} }},
		"createMeterReading": {want: 403, prep: func() request {
			return request{"POST", pa + "/utility-services/" + id(svc()) + "/readings", map[string]any{"value": 12}}
		}},
		"updateMeterReading":    {want: 403, prep: func() request { return request{"PATCH", reading(), map[string]any{"value": 101}} }},
		"deleteMeterReading":    {want: 403, prep: func() request { return request{"DELETE", reading(), nil} }},
		"sendMeterReadingPhoto": {want: 403, prep: func() request { return request{"POST", reading() + "/send-photo", nil} }},
		"listRecurringRules":    {want: 403, prep: func() request { return request{"GET", pa + "/recurring", nil} }},
		"createRecurringRule": {want: 403, prep: func() request {
			return request{"POST", pa + "/recurring", map[string]any{"title": "x", "kind": "expense", "categoryId": w.foodA, "frequency": "monthly", "dayOfMonth": 5}}
		}},
		"updateRecurringRule": {want: 403, prep: func() request {
			return request{"PATCH", pa + "/recurring/" + id(w.freshRule()), map[string]any{"paused": true}}
		}},
		"skipRecurringRule": {want: 403, prep: func() request { return request{"POST", pa + "/recurring/" + id(w.freshRule()) + "/skip", nil} }},
		"getRates":          {want: 200, prep: func() request { return request{"GET", "/api/v1/rates", nil} }},

		// Pocket money: the rule names the source account, so none of it is a child's.
		"listPocketMoneyRules": {want: 403, prep: func() request { return request{"GET", pa + "/pocket-money?includeArchived=true", nil} }},
		"createPocketMoneyRule": {want: 403, prep: func() request {
			return request{"POST", pa + "/pocket-money", w.pocketBody(w.kidCash)}
		}},
		"updatePocketMoneyRule": {want: 403, prep: func() request {
			rule, _ := w.freshPocket()
			return request{"PATCH", pa + "/pocket-money/" + id(rule), map[string]any{"paused": true}}
		}},
		"payPocketMoney": {want: 403, prep: func() request {
			rule, due := w.freshPocket()
			return request{"POST", pa + "/pocket-money/" + id(rule) + "/pay", map[string]any{"dueOn": due}}
		}},
		"skipPocketMoney": {want: 403, prep: func() request {
			rule, due := w.freshPocket()
			return request{"POST", pa + "/pocket-money/" + id(rule) + "/skip", map[string]any{"dueOn": due}}
		}},

		"listBudgets": {want: 403, prep: func() request { return request{"GET", pa + "/budgets", nil} }},
		"createBudget": {want: 403, prep: func() request {
			return request{"POST", pa + "/budgets", map[string]any{"categoryId": w.salaryA, "amountMinor": 100}}
		}},
		"updateBudget": {want: 403, prep: func() request {
			return request{"PATCH", pa + "/budgets/" + id(w.budgetA), map[string]any{"amountMinor": 5}}
		}},
		"listBudgetSuggestions": {want: 403, prep: func() request { return request{"GET", pa + "/budgets/suggestions", nil} }},
		"getSpendingForecast":   {want: 403, prep: func() request { return request{"GET", pa + "/budgets/forecast", nil} }},
		"listGoals":             {want: 200, prep: func() request { return request{"GET", pa + "/goals?includeArchived=true", nil} }},
		"createGoal": {want: 201, prep: func() request {
			return request{"POST", pa + "/goals", map[string]any{"title": "Kitob", "targetMinor": 1000, "accountId": w.kidCash}}
		}},
		"updateGoal": {want: 200, prep: func() request {
			return request{"PATCH", pa + "/goals/" + id(w.goalKid), map[string]any{"title": "Velosiped 2"}}
		}},
		"getMonthlyAnalytics": {want: 403, prep: func() request { return request{"GET", pa + "/analytics/monthly?from=2026-01&to=2026-12", nil} }},
		"getBreakdown": {want: 403, prep: func() request {
			return request{"GET", pa + "/analytics/breakdown?by=accountType&from=" + febFrom + "&to=" + febTo, nil}
		}},
		"getUnusualSpending":   {want: 403, prep: func() request { return request{"GET", pa + "/analytics/unusual?month=2026-02", nil} }},
		"getYearSummary":       {want: 403, prep: func() request { return request{"GET", pa + "/analytics/year?year=2025", nil} }},
		"getNetWorth":          {want: 403, prep: func() request { return request{"GET", pa + "/analytics/net-worth?months=3", nil} }},
		"listUpcomingPayments": {want: 403, prep: func() request { return request{"GET", pa + "/upcoming?days=7", nil} }},
		"exportTransactionsCsv": {want: 403, prep: func() request {
			return request{"GET", pa + "/export/transactions.csv?from=" + febFrom + "&to=" + febTo, nil}
		}},
		"exportTransactionsXlsx": {want: 403, prep: func() request {
			return request{"GET", pa + "/export/transactions.xlsx?from=" + febFrom + "&to=" + febTo, nil}
		}},
		"sendTransactionsCsv": {want: 403, prep: func() request {
			return request{"POST", pa + "/export/transactions/send", map[string]any{"from": "2026-02-01T00:00:00Z", "to": "2026-03-01T00:00:00Z"}}
		}},
		"exportHousehold":     {want: 403, prep: func() request { return request{"GET", pa + "/export/household.json", nil} }},
		"getHouseholdChat":    {want: 403, prep: func() request { return request{"GET", pa + "/chat", nil} }},
		"updateHouseholdChat": {want: 403, prep: func() request { return request{"PATCH", pa + "/chat", map[string]any{"weeklyDigest": false}} }},
		"unlinkHouseholdChat": {want: 403, prep: func() request { return request{"DELETE", pa + "/chat", nil} }},

		// Circles: invisible to a child (404), the lists are empty.
		"listCircles":        {want: 200, prep: func() request { return request{"GET", "/api/v1/circles", nil} }},
		"getCirclesOverview": {want: 200, prep: func() request { return request{"GET", "/api/v1/circles/overview", nil} }},
		"createCircle": {want: 404, prep: func() request {
			return request{"POST", "/api/v1/circles", map[string]any{"name": "N", "householdId": w.a}}
		}},
		"getCircle":             {want: 404, prep: func() request { return request{"GET", cx, nil} }},
		"updateCircle":          {want: 404, prep: func() request { return request{"PATCH", cx, map[string]any{"name": "x"}} }},
		"updateCircleHousehold": {want: 404, prep: func() request { return request{"PATCH", cx + "/households/" + id(w.a), map[string]any{"label": "x"}} }},
		"leaveCircle":           {want: 404, prep: func() request { return request{"DELETE", cx + "/households/" + id(w.a), nil} }},
		"listCircleInvites":     {want: 404, prep: func() request { return request{"GET", cx + "/invites", nil} }},
		"createCircleInvite":    {want: 404, prep: func() request { return request{"POST", cx + "/invites", nil} }},
		"revokeCircleInvite":    {want: 404, prep: func() request { return request{"DELETE", cx + "/invites/1", nil} }},
		"listPots":              {want: 404, prep: func() request { return request{"GET", cx + "/pots", nil} }},
		"createPot": {want: 404, prep: func() request {
			return request{"POST", cx + "/pots", map[string]any{"kind": "event", "title": "T", "householdId": w.a,
				"members": []any{map[string]any{"householdId": w.a, "weight": 1}}}}
		}},
		"getPot":         {want: 404, prep: func() request { return request{"GET", cx + "/pots/1", nil} }},
		"updatePot":      {want: 404, prep: func() request { return request{"PATCH", cx + "/pots/1", map[string]any{"title": "T"}} }},
		"listPotEntries": {want: 404, prep: func() request { return request{"GET", cx + "/pots/1/entries", nil} }},
		"createPotEntry": {want: 404, prep: func() request {
			return request{"POST", cx + "/pots/1/entries", map[string]any{"kind": "expense", "fromHouseholdId": w.a, "amountMinor": 5}}
		}},
		"getPotEntry":    {want: 404, prep: func() request { return request{"GET", cx + "/pots/1/entries/1", nil} }},
		"updatePotEntry": {want: 404, prep: func() request { return request{"PATCH", cx + "/pots/1/entries/1", map[string]any{"note": "x"}} }},
		"deletePotEntry": {want: 404, prep: func() request { return request{"DELETE", cx + "/pots/1/entries/1", nil} }},
		"confirmPotEntry": {want: 404, prep: func() request {
			return request{"POST", cx + "/pots/1/entries/1/confirm", map[string]any{"accept": true}}
		}},
		"listGaps": {want: 404, prep: func() request { return request{"GET", cx + "/gaps", nil} }},
		"createGap": {want: 404, prep: func() request {
			return request{"POST", cx + "/gaps", map[string]any{"title": "Gap", "householdId": w.a, "contributionMinor": 100,
				"startsOn": "2027-01-05", "queue": []int64{w.a, w.a + 1}}}
		}},
		"getGap":    {want: 404, prep: func() request { return request{"GET", cx + "/gaps/1", nil} }},
		"updateGap": {want: 404, prep: func() request { return request{"PATCH", cx + "/gaps/1", map[string]any{"closed": true}} }},
		"createGapPayment": {want: 404, prep: func() request {
			return request{"POST", cx + "/gaps/1/payments", map[string]any{"round": 1, "fromHouseholdId": w.a, "toHouseholdId": w.a + 1}}
		}},
		// Xonadonlararo kommunal: the service's sharing is for owners and adults (403), the circle's side is invisible (404).
		"listServiceCircleShares": {want: 403, prep: func() request {
			return request{"GET", pa + "/utility-services/" + id(w.svcA) + "/circle-shares", nil}
		}},
		"shareServiceWithCircle": {want: 403, prep: func() request {
			return request{"PUT", pa + "/utility-services/" + id(w.svcA) + "/circle-shares/1", nil}
		}},
		"unshareServiceFromCircle": {want: 403, prep: func() request {
			return request{"DELETE", pa + "/utility-services/" + id(w.svcA) + "/circle-shares/1", nil}
		}},
		"listSharedUtilities": {want: 404, prep: func() request { return request{"GET", cx + "/shared-utilities", nil} }},
		"paySharedUtility": {want: 404, prep: func() request {
			return request{"POST", cx + "/shared-utilities/1/payments", map[string]any{"fromHouseholdId": w.a, "amountMinor": 5, "accountId": w.kidCash}}
		}},
		"confirmSharedUtilityPayment": {want: 404, prep: func() request {
			return request{"POST", cx + "/utility-payments/1/confirm", map[string]any{"accept": true}}
		}},
		"withdrawSharedUtilityPayment": {want: 404, prep: func() request { return request{"DELETE", cx + "/utility-payments/1", nil} }},

		"listGifts": {want: 403, prep: func() request { return request{"GET", pa + "/gifts", nil} }},
		"createGift": {want: 403, prep: func() request {
			return request{"POST", pa + "/gifts", map[string]any{"direction": "received", "counterparty": map[string]any{"name": "Q"}, "amountMinor": 500}}
		}},
		"getGift":    {want: 403, prep: func() request { return request{"GET", pa + "/gifts/" + id(w.giftA), nil} }},
		"updateGift": {want: 403, prep: func() request { return request{"PATCH", pa + "/gifts/" + id(w.giftA), map[string]any{"note": "x"}} }},
		"deleteGift": {want: 403, prep: func() request { return request{"DELETE", pa + "/gifts/" + id(w.giftA), nil} }},

		// Statement note rules: owner and adult only, whatever the accounts.
		"listStatementRules": {want: 403, prep: func() request { return request{"GET", pa + "/statement-rules", nil} }},
		"saveStatementRule": {want: 403, prep: func() request {
			return request{"POST", pa + "/statement-rules", map[string]any{"kind": "expense", "match": "exact", "text": "Bola",
				"accountId": w.kidCash, "categoryId": w.foodA}}
		}},
		"updateStatementRule": {want: 403, prep: func() request {
			return request{"PATCH", pa + "/statement-rules/" + id(w.freshStatementRule()), map[string]any{"accountId": w.kidCash}}
		}},
		"deleteStatementRule": {want: 403, prep: func() request {
			return request{"DELETE", pa + "/statement-rules/" + id(w.freshStatementRule()), nil}
		}},

		// Shopping list: the household's, not a child's wallet — neither read nor write.
		"getShoppingList": {want: 403, prep: func() request { return request{"GET", pa + "/shopping", nil} }},
		"addShoppingItems": {want: 403, prep: func() request {
			return request{"POST", pa + "/shopping/items", map[string]any{"titles": []string{"Konfet"}}}
		}},
		"updateShoppingItem": {want: 403, prep: func() request {
			return request{"PATCH", w.shoppingItem(w.freshShoppingItem(false)), map[string]any{"bought": true}}
		}},
		"deleteShoppingItem": {want: 403, prep: func() request { return request{"DELETE", w.shoppingItem(w.freshShoppingItem(false)), nil} }},
		"recordShopping": {want: 403, prep: func() request {
			body := w.shoppingRecord(w.freshShoppingItem(true))
			body["accountId"] = w.kidCash
			return request{"POST", pa + "/shopping/record", body}
		}},
		"clearShoppingItems": {want: 403, prep: func() request {
			return request{"POST", pa + "/shopping/clear", map[string]any{"itemIds": []int64{w.freshShoppingItem(true)}}}
		}},

		"parseBankMessage": {want: 200, prep: func() request {
			return request{"POST", pa + "/bank-messages/parse", map[string]any{"text": "Oplata ➖ 7 000.00 UZS\n💳 HUMOCARD *5678\n💰 1 000.00 UZS"}}
		}},
		"parseBankMessagesBatch": {want: 200, prep: func() request {
			return request{"POST", pa + "/bank-messages/parse-batch", map[string]any{"text": "Oplata ➖ 7 000.00 UZS\n💳 HUMOCARD *5678\n💰 1 000.00 UZS"}}
		}},
		"parseBankBalances": {want: 200, prep: func() request {
			return request{"POST", pa + "/bank-balances/parse", map[string]any{"text": "🔹 HUMOCARD MY BANK *5678\n💵 10'000.00 UZS"}}
		}},
		"listIngestTokens": {want: 403, prep: func() request { return request{"GET", pa + "/ingest-tokens", nil} }},
		"createIngestToken": {want: 403, prep: func() request {
			return request{"POST", pa + "/ingest-tokens", map[string]any{"label": "Phone"}}
		}},
		"revokeIngestToken":      {want: 403, prep: func() request { return request{"DELETE", pa + "/ingest-tokens/1", nil} }},
		"ingestBankNotification": {skip: "uses a personal ingest Bearer token (issued only to owner/adult/proxy), not a session"},
		"parseBankPdf": {want: 200, prep: func() request {
			return request{"POST", pa + "/bank-messages/parse-pdf", map[string]any{"pdfBase64": simpleBankPDFBase64("Oplata 7 000.00 UZS *5678", "Cashback 350.00 UZS")}}
		}},
		"parseReceipt": {want: 200, prep: func() request {
			return request{"POST", pa + "/receipts/parse", map[string]any{"text": "https://ofd.soliq.uz/check?t=UZ1&r=1&c=20261115143205&s=100"}}
		}},
		// Allowed for a child; this world has no RECEIPT_FETCH_URL (503 past the role check).
		"fetchReceipt": {want: 503, prep: func() request {
			return request{"POST", pa + "/receipts/fetch", map[string]any{"receiptRef": "UZ1:1:20261115143205:100"}}
		}},
		"listReceiptItems": {want: 200, prep: func() request { return request{"GET", pa + "/transactions/" + id(w.txKid) + "/receipt-items", nil} }},
		"setTransactionBalance": {want: 403, prep: func() request {
			return request{"PUT", pa + "/transactions/" + id(w.txKid) + "/balances/" + id(w.kidCash), map[string]any{"statedBalanceMinor": 0}}
		}},
	}
	contract := contractOperations(t)
	for _, op := range contract {
		c, ok := ops[op]
		if !ok {
			t.Errorf("operation %s has no child expectation: add it to TestChildEveryOperation (allowed for a child, or 403)", op)
			continue
		}
		if c.skip != "" {
			continue
		}
		req := c.prep()
		r := w.kid.do(req.method, req.path, req.body, nil)
		expect(t, op+" as the kid", r, c.want, codeOf(c.want))
		if r.status < 300 {
			noLeak(t, op, r)
		}
	}
	for op := range ops {
		if !slices.Contains(contract, op) {
			t.Errorf("TestChildEveryOperation lists %s, which the contract does not have", op)
		}
	}
	// The lists that are open to a child show only its own things.
	r = w.kid.do("GET", "/api/v1/circles", nil, nil)
	if items, _ := r.body["items"].([]any); len(items) != 0 {
		t.Fatalf("circles of a child: %s", r.raw)
	}
}

// ownIDs collects the ids of the items of a list response.
func ownIDs(r resp) []int64 {
	var out []int64
	items, _ := r.body["items"].([]any)
	for _, it := range items {
		out = append(out, int64(it.(map[string]any)["id"].(float64)))
	}
	return out
}

// TestChildIsolation is the centrepiece of the children's mode: with ids of
// the parent's, the sibling's and another household's accounts,
// transactions, goals and categories in the path, the query and the body,
// nothing leaks to the kid and nothing can be written.
func TestChildIsolation(t *testing.T) {
	w := newKidsWorld(t)
	k := w.kid
	s := func(v int64) string { return strconv.FormatInt(v, 10) }

	// The parent reconciles the kid's cash; the kid sees neither the marks
	// nor how far its account is reconciled.
	cps := w.pa + "/accounts/" + s(w.kidCash) + "/checkpoints"
	r := w.owner.do("POST", cps, map[string]any{"at": time.Now().UTC(), "balanceMinor": 50_000 - 10_000}, nil)
	expect(t, "checkpoint of the kid's cash", r, 201, "")
	expect(t, "reconcile the kid's cash", w.owner.do("POST", cps+"/"+s(num(r, "id"))+"/reconcile", nil, nil), 200, "")
	r = w.owner.do("GET", w.pa+"/transactions/"+s(w.allowance), nil, nil)
	if marks, _ := r.body["reconciled"].([]any); len(marks) != 1 {
		t.Fatalf("the parent sees the allowance's marks: %s", r.raw)
	}

	// Accounts: its own two, with balances; nothing else.
	r = k.do("GET", w.pa+"/accounts?includeArchived=true", nil, nil)
	if got := ownIDs(r); !slices.Equal(got, []int64{w.kidCash, w.kidCard}) && !slices.Equal(got, []int64{w.kidCard, w.kidCash}) {
		t.Fatalf("kid's accounts %v: %s", got, r.raw)
	}
	noLeak(t, "accounts", r)
	for _, it := range r.body["items"].([]any) {
		a := it.(map[string]any)
		if int64(a["id"].(float64)) == w.kidCash && int64(a["balanceMinor"].(float64)) != 50_000-10_000 {
			t.Fatalf("kid's cash balance: %s", r.raw)
		}
		if a["reconciledUntil"] != nil {
			t.Fatalf("the kid sees reconciledUntil: %s", r.raw)
		}
	}

	// The parent's transfer as the kid sees it: the source id, no name or balance.
	r = k.do("GET", w.pa+"/transactions/"+s(w.allowance), nil, nil)
	expect(t, "allowance as the kid", r, 200, "")
	noLeak(t, "allowance", r)
	if num(r, "accountId") != w.parentCard || num(r, "toAccountId") != w.kidCash || r.body["purpose"] != "allowance" ||
		r.body["confirmStatus"] != "pending" || num(r, "confirmMemberId") != k.memberID || r.body["receiptRef"] != nil {
		t.Fatalf("allowance: %s", r.raw)
	}
	allowed := map[string]bool{}
	for _, f := range []string{"id", "type", "occurredAt", "amountMinor", "currency", "accountId", "toAccountId", "toAmountMinor", "toCurrency",
		"categoryId", "memberId", "note", "source", "createdBy", "createdAt", "updatedAt", "debtId", "debtDeltaMinor", "relatedId", "purpose",
		"confirmStatus", "confirmMemberId", "utilityServiceId", "utilityPeriod", "recurringRuleId", "receiptRef", "receiptUrl",
		"secret", "secretUntil", "reconciled", "balances"} {
		allowed[f] = true
	}
	for key := range r.body {
		if !allowed[key] {
			t.Fatalf("transaction carries %q: %s", key, r.raw)
		}
	}
	if marks, ok := r.body["reconciled"].([]any); !ok || len(marks) != 0 {
		t.Fatalf("the kid sees marks: %s", r.raw)
	}
	bals, ok := r.body["balances"].([]any)
	if !ok || len(bals) != 1 {
		t.Fatalf("allowance balances for kid (want 1 own wallet): %s", r.raw)
	}
	bal, _ := bals[0].(map[string]any)
	if int64(bal["accountId"].(float64)) != w.kidCash || bal["status"] != "auto" ||
		bal["statedBalanceMinor"] != nil || bal["verifiedAt"] != nil {
		t.Fatalf("kid balance leaked parent or metadata: %s", r.raw)
	}

	// Paths with foreign ids: 404, and nothing changes.
	for _, c := range []request{
		{"GET", w.pa + "/transactions/" + s(w.txParent), nil},
		{"GET", w.pa + "/transactions/" + s(w.txSib), nil},
		{"GET", w.pa + "/transactions/" + s(w.txB), nil},
		{"GET", w.pb + "/transactions/" + s(w.txB), nil},
		{"PATCH", w.pa + "/transactions/" + s(w.txParent), map[string]any{"note": "x"}},
		{"PATCH", w.pa + "/transactions/" + s(w.txSib), map[string]any{"note": "x"}},
		{"PATCH", w.pa + "/transactions/" + s(w.txB), map[string]any{"note": "x"}},
		{"DELETE", w.pa + "/transactions/" + s(w.txParent), nil},
		{"DELETE", w.pa + "/transactions/" + s(w.txSib), nil},
		{"DELETE", w.pa + "/transactions/" + s(w.txB), nil},
		{"POST", w.pa + "/transactions/" + s(w.txParent) + "/confirm", map[string]any{"accept": true}},
		{"POST", w.pa + "/transactions/" + s(w.txSib) + "/confirm", map[string]any{"accept": false}},
		{"PATCH", w.pa + "/goals/" + s(w.goalParent), map[string]any{"title": "x"}},
		{"PATCH", w.pa + "/goals/" + s(w.goalB), map[string]any{"title": "x"}},
		{"GET", w.pb + "/accounts", nil},
		{"GET", w.pb + "/goals", nil},
		{"POST", w.pb + "/bank-messages/parse", map[string]any{"text": "Oplata 1 000 UZS karta *5678"}},
		{"POST", w.pb + "/bank-messages/parse-pdf", map[string]any{"pdfBase64": simpleBankPDFBase64("Oplata 1 000 UZS *5678", "")}},
	} {
		expect(t, c.method+" "+c.path, k.do(c.method, c.path, c.body, nil), 404, httpx.CodeNotFound)
	}

	// Bodies with foreign ids: 422 (accounts) / 404 (another household's category) / 403 (another member).
	expense := func(edit map[string]any) map[string]any {
		b := map[string]any{"type": "expense", "amountMinor": 10, "accountId": w.kidCash, "categoryId": w.foodA}
		for key, v := range edit {
			b[key] = v
		}
		return b
	}
	notFoundField := func(what, field string, r resp) {
		t.Helper()
		expect(t, what, r, 422, httpx.CodeValidationFailed)
		f, _ := r.body["error"].(map[string]any)["details"].(map[string]any)["fields"].(map[string]any)
		if f[field] != "not_found" {
			t.Fatalf("%s: %s", what, r.raw)
		}
	}
	for name, acc := range map[string]int64{"parent's cash": w.parentCash, "parent's card": w.parentCard, "sibling's": w.sibCash, "B's": w.cashB} {
		notFoundField("expense from "+name, "accountId", k.do("POST", w.pa+"/transactions", expense(map[string]any{"accountId": acc}), nil))
		notFoundField("transfer to "+name, "toAccountId", k.do("POST", w.pa+"/transactions",
			map[string]any{"type": "transfer", "amountMinor": 1, "accountId": w.kidCash, "toAccountId": acc}, nil))
		notFoundField("transfer from "+name, "accountId", k.do("POST", w.pa+"/transactions",
			map[string]any{"type": "transfer", "amountMinor": 1, "accountId": acc, "toAccountId": w.kidCash}, nil))
		notFoundField("move own expense to "+name, "accountId", k.do("PATCH", w.pa+"/transactions/"+s(w.txKid), map[string]any{"accountId": acc}, nil))
		notFoundField("goal on "+name, "accountId", k.do("POST", w.pa+"/goals", map[string]any{"title": "x", "targetMinor": 1, "accountId": acc}, nil))
		notFoundField("move goal to "+name, "accountId", k.do("PATCH", w.pa+"/goals/"+s(w.goalKid), map[string]any{"accountId": acc}, nil))
	}
	expect(t, "B's category", k.do("POST", w.pa+"/transactions", expense(map[string]any{"categoryId": w.foodB}), nil), 404, httpx.CodeNotFound)
	expect(t, "for the parent", k.do("POST", w.pa+"/transactions", expense(map[string]any{"memberId": w.owner.memberID}), nil), 403, httpx.CodeForbidden)
	expect(t, "for the sibling", k.do("POST", w.pa+"/transactions", expense(map[string]any{"memberId": w.sib.memberID}), nil), 403, httpx.CodeForbidden)
	expect(t, "goal for the parent", k.do("POST", w.pa+"/goals", map[string]any{"title": "x", "targetMinor": 1, "accountId": w.kidCash,
		"memberId": w.owner.memberID}, nil), 403, httpx.CodeForbidden)
	expect(t, "goal with a new account", k.do("POST", w.pa+"/goals", map[string]any{"title": "x", "targetMinor": 1,
		"newAccount": map[string]any{"name": "Yangi"}}, nil), 403, httpx.CodeForbidden)

	// Lists, filters and cursors stay inside the wallet.
	inWallet := func(what string, r resp) {
		t.Helper()
		expect(t, what, r, 200, "")
		noLeak(t, what, r)
		for _, it := range r.body["items"].([]any) {
			tx := it.(map[string]any)
			a, _ := tx["accountId"].(float64)
			to, _ := tx["toAccountId"].(float64)
			if int64(a) != w.kidCash && int64(a) != w.kidCard && int64(to) != w.kidCash && int64(to) != w.kidCard {
				t.Fatalf("%s: a foreign transaction %v", what, tx)
			}
		}
	}
	all := k.do("GET", w.pa+"/transactions?limit=100", nil, nil)
	inWallet("history", all)
	if got := ownIDs(all); len(got) != 2 || !slices.Contains(got, w.allowance) || !slices.Contains(got, w.txKid) {
		t.Fatalf("kid's history %v: %s", got, all.raw)
	}
	for _, q := range []string{"accountId=" + s(w.parentCash), "accountId=" + s(w.sibCash), "accountId=" + s(w.cashB), "accountId=" + s(w.parentCard),
		"categoryId=" + s(w.foodA), "categoryId=" + s(w.foodB), "memberId=" + s(w.owner.memberID), "memberId=" + s(w.sib.memberID),
		"q=xarajat", "type=expense", "type=transfer", "awaitingMe=true", "rejectedMine=true", "relatedId=" + s(w.txParent)} {
		inWallet("filter "+q, k.do("GET", w.pa+"/transactions?"+q, nil, nil))
	}
	if r := k.do("GET", w.pa+"/transactions?accountId="+s(w.sibCash), nil, nil); len(ownIDs(r)) != 0 {
		t.Fatalf("sibling's account filter: %s", r.raw)
	}
	// Pages: the kid's cursor walks its own history; the parent's cursor shows the kid nothing more.
	seen := map[int64]bool{}
	cursor := ""
	for range 5 {
		p := w.pa + "/transactions?limit=1"
		if cursor != "" {
			p += "&cursor=" + cursor
		}
		r := k.do("GET", p, nil, nil)
		inWallet("page", r)
		for _, id := range ownIDs(r) {
			seen[id] = true
		}
		c, _ := r.body["nextCursor"].(string)
		if c == "" {
			break
		}
		cursor = c
	}
	if len(seen) != 2 {
		t.Fatalf("paged history: %v", seen)
	}
	r = w.owner.do("GET", w.pa+"/transactions?limit=1", nil, nil)
	inWallet("parent's cursor", k.do("GET", w.pa+"/transactions?limit=100&cursor="+r.body["nextCursor"].(string), nil, nil))

	// Summary: the kid's own expense only.
	r = k.do("GET", w.pa+"/summary?from=2020-01-01T00:00:00Z&to=2100-01-01T00:00:00Z", nil, nil)
	expect(t, "summary", r, 200, "")
	noLeak(t, "summary", r)
	totals := r.body["totals"].([]any)
	if len(totals) != 1 || int64(totals[0].(map[string]any)["expenseMinor"].(float64)) != 10_000 ||
		int64(totals[0].(map[string]any)["incomeMinor"].(float64)) != 0 || len(r.body["byMember"].([]any)) != 1 {
		t.Fatalf("kid's summary: %s", r.raw)
	}

	// Goals: the one on its card only.
	r = k.do("GET", w.pa+"/goals?includeArchived=true", nil, nil)
	if got := ownIDs(r); !slices.Equal(got, []int64{w.goalKid}) {
		t.Fatalf("kid's goals %v: %s", got, r.raw)
	}
	noLeak(t, "goals", r)

	// The household and its members are open (names of members, no accounts).
	r = k.do("GET", w.pa, nil, nil)
	expect(t, "household", r, 200, "")
	noLeak(t, "household", r)

	// Nothing was written: the parent sees A as before.
	r = w.owner.do("GET", w.pa+"/transactions/"+s(w.txParent), nil, nil)
	if r.status != 200 || r.body["note"] != "ota xarajati" || num(r, "amountMinor") != 3_330_000 || num(r, "accountId") != w.parentCash {
		t.Fatalf("parent's transaction changed: %s", r.raw)
	}
	for _, c := range []struct {
		acc  int64
		want int64
	}{{w.parentCash, -3_330_000}, {w.parentCard, 7_777_700 - 50_000}, {w.sibCash, -2_000}} {
		if got := sqlID(t, w.st, "SELECT COALESCE(SUM(amount_minor), 0)::bigint FROM postings WHERE account_id = $1", c.acc); got != c.want {
			t.Fatalf("balance of %d: %d, want %d", c.acc, got, c.want)
		}
	}
	if n := sqlID(t, w.st, "SELECT count(*) FROM transactions WHERE household_id = $1 AND created_by = $2", w.a, k.memberID); n != 1 {
		t.Fatalf("the kid wrote %d transactions, want 1", n)
	}
	if n := sqlID(t, w.st, "SELECT count(*) FROM goals WHERE household_id = $1", w.a); n != 2 {
		t.Fatalf("goals in A: %d", n)
	}

	// Parents keep seeing the kid's wallet and transactions.
	r = w.owner.do("GET", w.pa+"/transactions/"+s(w.txKid), nil, nil)
	expect(t, "parent sees the kid's expense", r, 200, "")
	r = w.roles["adult"].do("GET", w.pa+"/accounts", nil, nil)
	if got := ownIDs(r); !slices.Contains(got, w.kidCash) || !slices.Contains(got, w.parentCash) || !slices.Contains(got, w.sibCash) {
		t.Fatalf("adult's accounts: %v", got)
	}
}

// frequentPairs reads a frequent-expenses response as "category/account" →
// count.
func frequentPairs(t *testing.T, what string, r resp) map[string]int64 {
	t.Helper()
	expect(t, what, r, 200, "")
	out := map[string]int64{}
	for _, it := range itemsOf(r) {
		out[fmt.Sprintf("%d/%d", numOf(it, "categoryId"), numOf(it, "accountId"))] = numOf(it, "count")
	}
	return out
}

// TestChildFrequentExpenses: a child's quick-entry buttons come from the
// expenses it recorded itself inside its own wallet — never a parent's (not
// even one on the kid's own account), and nothing that has left the wallet:
// its expense moved to a parent's account, or its card given to a sibling.
func TestChildFrequentExpenses(t *testing.T) {
	w := newKidsWorld(t)
	k, o := w.kid, w.owner
	s := func(v int64) string { return strconv.FormatInt(v, 10) }
	transport := sqlID(t, w.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'transport'", w.a)
	key := func(cat, acc int64) string { return s(cat) + "/" + s(acc) }
	spend := func(by actor, acc, cat int64) int64 {
		t.Helper()
		r := by.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 1_000, "accountId": acc, "categoryId": cat}, nil)
		expect(t, "expense", r, 201, "")
		return num(r, "id")
	}
	// The world has one of each: the kid's food on its cash, the parent's
	// on theirs, the sibling's on its own.
	spend(k, w.kidCash, w.foodA)
	spend(k, w.kidCard, w.foodA)
	spend(k, w.kidCard, w.foodA)
	moved := []int64{spend(k, w.kidCash, transport), spend(k, w.kidCash, transport)}
	spend(o, w.parentCash, w.foodA)
	spend(o, w.kidCash, w.foodA) // the parent's, on the kid's cash: not the kid's habit
	spend(o, w.kidCash, w.foodA)
	spend(w.sib, w.sibCash, w.foodA)

	kidList := func(what string) map[string]int64 {
		t.Helper()
		r := k.do("GET", w.pa+"/frequent-expenses", nil, nil)
		got := frequentPairs(t, what, r)
		noLeak(t, what, r)
		for _, it := range itemsOf(r) {
			if a := numOf(it, "accountId"); a != w.kidCash && a != w.kidCard {
				t.Fatalf("%s: a foreign account %d: %s", what, a, r.raw)
			}
		}
		return got
	}
	want := map[string]int64{key(w.foodA, w.kidCash): 2, key(w.foodA, w.kidCard): 2, key(transport, w.kidCash): 2}
	if got := kidList("kid"); !maps.Equal(got, want) {
		t.Fatalf("kid's pairs %v, want %v", got, want)
	}

	// The parent moves the kid's transport to their own cash: recorded by the
	// kid, but outside its wallet now — and not the parent's habit either.
	for _, id := range moved {
		expect(t, "move to the parent's cash", o.do("PATCH", w.pa+"/transactions/"+s(id), map[string]any{"accountId": w.parentCash}, nil), 200, "")
	}
	delete(want, key(transport, w.kidCash))
	if got := kidList("kid after the move"); !maps.Equal(got, want) {
		t.Fatalf("kid's pairs after the move %v, want %v", got, want)
	}
	parent := map[string]int64{key(w.foodA, w.parentCash): 2, key(w.foodA, w.kidCash): 2}
	if got := frequentPairs(t, "parent", o.do("GET", w.pa+"/frequent-expenses", nil, nil)); !maps.Equal(got, parent) {
		t.Fatalf("parent's pairs %v, want %v", got, parent)
	}

	// The kid's card goes to the sibling: its expenses there leave with it,
	// and they are not the sibling's either.
	expect(t, "card to the sibling", o.do("PATCH", w.pa+"/accounts/"+s(w.kidCard), map[string]any{"ownerMemberId": w.sib.memberID}, nil), 200, "")
	delete(want, key(w.foodA, w.kidCard))
	if got := kidList("kid after the card left"); !maps.Equal(got, want) {
		t.Fatalf("kid's pairs after the card left %v, want %v", got, want)
	}
	sib := map[string]int64{key(w.foodA, w.sibCash): 2}
	if got := frequentPairs(t, "sibling", w.sib.do("GET", w.pa+"/frequent-expenses", nil, nil)); !maps.Equal(got, sib) {
		t.Fatalf("sibling's pairs %v, want %v", got, sib)
	}
	// Another household's path: 404 for the kid.
	expect(t, "B's list", k.do("GET", w.pb+"/frequent-expenses", nil, nil), 404, httpx.CodeNotFound)
}

// asApp runs fn as the application role for userID (the RLS of the user
// path), mirroring what the API does.
func asApp(t *testing.T, w *world, userID int64, fn func(tx pgx.Tx)) {
	t.Helper()
	ctx := context.Background()
	tx, err := w.st.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if _, err := tx.Exec(ctx, "SET LOCAL ROLE rozgor_app"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.user_id', $1, true)", strconv.FormatInt(userID, 10)); err != nil {
		t.Fatal(err)
	}
	fn(tx)
}

func count(t *testing.T, tx pgx.Tx, sql string, args ...any) int64 {
	t.Helper()
	var n int64
	if err := tx.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// TestChildSQL mirrors the API checks with direct SQL as the application
// role: the database itself shows the kid only its wallet and refuses
// writes outside it.
func TestChildSQL(t *testing.T) {
	w := newKidsWorld(t)
	ctx := context.Background()
	asApp(t, w.world, w.kid.userID, func(tx pgx.Tx) {
		if n := count(t, tx, "SELECT count(*) FROM accounts"); n != 2 {
			t.Fatalf("accounts visible: %d", n)
		}
		if n := count(t, tx, "SELECT count(*) FROM accounts WHERE id = ANY($1)", []int64{w.parentCash, w.parentCard, w.sibCash, w.cashB}); n != 0 {
			t.Fatalf("foreign accounts visible: %d", n)
		}
		if n := count(t, tx, "SELECT count(*) FROM transactions"); n != 2 {
			t.Fatalf("transactions visible: %d", n)
		}
		if n := count(t, tx, "SELECT count(*) FROM postings WHERE account_id = ANY($1)", []int64{w.parentCash, w.parentCard, w.sibCash, w.cashB}); n != 0 {
			t.Fatalf("foreign postings visible: %d", n)
		}
		// The parent's transfer: only the leg that reached the kid.
		if n := count(t, tx, "SELECT count(*) FROM postings WHERE transaction_id = $1", w.allowance); n != 1 {
			t.Fatalf("allowance postings visible: %d", n)
		}
		if n := count(t, tx, "SELECT count(*) FROM postings WHERE transaction_id = $1", w.txKid); n != 2 {
			t.Fatalf("kid's own postings visible: %d", n)
		}
		if n := count(t, tx, "SELECT count(*) FROM goals"); n != 1 {
			t.Fatalf("goals visible: %d", n)
		}
		if n := count(t, tx, "SELECT count(*) FROM categories WHERE household_id <> $1", w.a); n != 0 {
			t.Fatalf("B's categories visible: %d", n)
		}
		for _, table := range []string{"debts", "counterparties", "budgets", "properties", "utility_services", "recurring_rules", "gift_records", "entry_aliases", "audit_log", "household_invites"} {
			if n := count(t, tx, "SELECT count(*) FROM "+table); n != 0 {
				t.Fatalf("%s visible to the kid: %d", table, n)
			}
		}
		for _, q := range []string{
			"UPDATE transactions SET note = 'x' WHERE id = " + strconv.FormatInt(w.txParent, 10),
			"UPDATE transactions SET note = 'x' WHERE id = " + strconv.FormatInt(w.allowance, 10),
			"DELETE FROM transactions WHERE id = " + strconv.FormatInt(w.allowance, 10),
			"DELETE FROM postings WHERE transaction_id = " + strconv.FormatInt(w.allowance, 10),
			"UPDATE goals SET title = 'x' WHERE id = " + strconv.FormatInt(w.goalParent, 10),
		} {
			tag, err := tx.Exec(ctx, q)
			if err != nil || tag.RowsAffected() != 0 {
				t.Fatalf("%s: %v %d", q, err, tag.RowsAffected())
			}
		}
	})
	// Inserts outside the wallet are refused by the policy.
	const insert = `INSERT INTO transactions (household_id, type, occurred_at, amount_minor, currency, account_id, category_id, member_id, created_by)
		VALUES ($1, 'expense', now(), 1, 'UZS', $2, $3, $4, $5)`
	for name, args := range map[string][]any{
		"expense from the parent's cash": {w.a, w.parentCash, w.foodA, w.kid.memberID, w.kid.memberID},
		"expense from the sibling's":     {w.a, w.sibCash, w.foodA, w.kid.memberID, w.kid.memberID},
		"expense for the parent":         {w.a, w.kidCash, w.foodA, w.owner.memberID, w.kid.memberID},
		"in the parent's name":           {w.a, w.kidCash, w.foodA, w.owner.memberID, w.owner.memberID},
	} {
		asApp(t, w.world, w.kid.userID, func(tx pgx.Tx) {
			_, err := tx.Exec(ctx, insert, args...)
			if err == nil || !strings.Contains(err.Error(), "row-level security") {
				t.Fatalf("%s: %v", name, err)
			}
		})
	}
	// And what the policies allow, the database accepts: its own expense
	// with its postings and audit row, checked at commit.
	asApp(t, w.world, w.kid.userID, func(tx pgx.Tx) {
		var id int64
		if err := tx.QueryRow(ctx, insert+" RETURNING id", w.a, w.kidCash, w.foodA, w.kid.memberID, w.kid.memberID).Scan(&id); err != nil {
			t.Fatalf("own expense: %v", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO postings (household_id, transaction_id, leg, account_id, category_id, amount_minor, currency)
			VALUES ($1, $2, 'account', $3, NULL, -1, 'UZS'), ($1, $2, 'category', NULL, $4, 1, 'UZS')`, w.a, id, w.kidCash, w.foodA); err != nil {
			t.Fatalf("own postings: %v", err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO postings (household_id, transaction_id, leg, account_id, amount_minor, currency)
			VALUES ($1, $2, 'account', $3, -1, 'UZS')`, w.a, w.allowance, w.kidCash); err == nil {
			t.Fatal("a posting on the parent's transfer was accepted")
		}
	})
}

// TestChildSQLCommit: a child's write through SQL passes the deferred
// ledger checks at commit (SECURITY DEFINER functions see every posting).
func TestChildSQLCommit(t *testing.T) {
	w := newKidsWorld(t)
	ctx := context.Background()
	tx, err := w.st.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	for _, q := range []string{"SET LOCAL ROLE rozgor_app", "SELECT set_config('app.user_id', '" + strconv.FormatInt(w.kid.userID, 10) + "', true)"} {
		if _, err := tx.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	var id int64
	if err := tx.QueryRow(ctx, `INSERT INTO transactions (household_id, type, occurred_at, amount_minor, currency, account_id, to_account_id, to_amount_minor, to_currency, member_id, created_by)
		VALUES ($1, 'transfer', now(), 5, 'UZS', $2, $3, 5, 'UZS', $4, $4) RETURNING id`, w.a, w.kidCash, w.kidCard, w.kid.memberID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO postings (household_id, transaction_id, leg, account_id, amount_minor, currency)
		VALUES ($1, $2, 'account', $3, -5, 'UZS'), ($1, $2, 'account', $4, 5, 'UZS')`, w.a, id, w.kidCash, w.kidCard); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit of the kid's own transfer: %v", err)
	}
	// The parent's view is unchanged by the child policies.
	asApp(t, w.world, w.owner.userID, func(tx pgx.Tx) {
		if n := count(t, tx, "SELECT count(*) FROM accounts WHERE household_id = $1", w.a); n < 5 {
			t.Fatalf("parent's accounts: %d", n)
		}
		if n := count(t, tx, "SELECT count(*) FROM postings WHERE transaction_id = $1", w.allowance); n != 2 {
			t.Fatalf("parent's allowance postings: %d", n)
		}
	})
}

// TestChildWriteRules: what a child may record and change in its wallet.
func TestChildWriteRules(t *testing.T) {
	w := newKidsWorld(t)
	k := w.kid
	s := func(v int64) string { return strconv.FormatInt(v, 10) }
	tx := w.pa + "/transactions"
	debt := w.freshDebt()
	expense := func(edit map[string]any) map[string]any {
		b := map[string]any{"type": "expense", "amountMinor": 10, "accountId": w.kidCash, "categoryId": w.foodA}
		for key, v := range edit {
			b[key] = v
		}
		return b
	}
	for name, body := range map[string]map[string]any{
		"debtId":           expense(map[string]any{"debtId": debt}),
		"internalDebt":     expense(map[string]any{"internalDebt": "lend", "memberId": k.memberID}),
		"feeMinor":         {"type": "transfer", "amountMinor": 10, "accountId": w.kidCash, "toAccountId": w.kidCard, "feeMinor": 1},
		"utilityServiceId": expense(map[string]any{"utilityServiceId": w.svcA}),
		"utilityPeriod":    expense(map[string]any{"utilityPeriod": "2026-11"}),
		"recurringRuleId":  expense(map[string]any{"recurringRuleId": w.freshRule()}),
		"memberId":         expense(map[string]any{"memberId": w.sib.memberID}),
		"debt_out":         {"type": "debt_out", "amountMinor": 10, "accountId": w.kidCash, "debtId": debt},
		"debt_in":          {"type": "debt_in", "amountMinor": 10, "accountId": w.kidCash, "debtId": debt},
		"debt_charge":      {"type": "debt_charge", "amountMinor": 10, "categoryId": w.foodA, "debtId": debt},
		"debt_opening":     {"type": "debt_opening", "amountMinor": 10, "debtId": debt},
	} {
		expect(t, "child sends "+name, k.do("POST", tx, body, nil), 403, httpx.CodeForbidden)
	}
	// Allowed: expense and income for itself, a transfer between its own accounts.
	expect(t, "memberId itself", k.do("POST", tx, expense(map[string]any{"memberId": k.memberID}), nil), 201, "")
	expect(t, "income", k.do("POST", tx, map[string]any{"type": "income", "amountMinor": 70, "accountId": w.kidCard, "categoryId": w.salaryA}, nil), 201, "")
	r := k.do("POST", tx, map[string]any{"type": "transfer", "amountMinor": 30, "accountId": w.kidCash, "toAccountId": w.kidCard, "purpose": "other"}, nil)
	if r.status != 201 || r.body["confirmStatus"] != "none" {
		t.Fatalf("own transfer: %s", r.raw)
	}
	ownTransfer := num(r, "id")
	expect(t, "edit own transfer", k.do("PATCH", tx+"/"+s(ownTransfer), map[string]any{"amountMinor": 40, "accountId": w.kidCard, "toAccountId": w.kidCash}, nil), 200, "")

	// Edits: forbidden fields, foreign moves, what others recorded.
	for name, body := range map[string]map[string]any{
		"memberId":         {"memberId": w.owner.memberID},
		"debtId":           {"debtId": debt},
		"internalDebt":     {"internalDebt": "lend"},
		"utilityServiceId": {"utilityServiceId": w.svcA},
	} {
		expect(t, "child edits "+name, k.do("PATCH", tx+"/"+s(w.txKid), body, nil), 403, httpx.CodeForbidden)
	}
	r = w.owner.do("POST", tx, map[string]any{"type": "expense", "amountMinor": 1_500, "accountId": w.kidCash, "categoryId": w.foodA, "memberId": k.memberID}, nil)
	expect(t, "parent pays from the kid's wallet", r, 201, "")
	parentOnKid := num(r, "id")
	for _, id := range []int64{w.allowance, parentOnKid} {
		expect(t, "edit what the parent recorded", k.do("PATCH", tx+"/"+s(id), map[string]any{"note": "x"}, nil), 403, httpx.CodeForbidden)
		expect(t, "delete what the parent recorded", k.do("DELETE", tx+"/"+s(id), nil, nil), 403, httpx.CodeForbidden)
		expect(t, "still there", w.owner.do("GET", tx+"/"+s(id), nil, nil), 200, "")
	}
	// Its own: edit, move between its accounts, delete (with an audit copy).
	r = k.do("PATCH", tx+"/"+s(w.txKid), map[string]any{"amountMinor": 12_000, "accountId": w.kidCard, "note": "kattaroq"}, nil)
	if r.status != 200 || num(r, "accountId") != w.kidCard || num(r, "amountMinor") != 12_000 {
		t.Fatalf("edit own: %s", r.raw)
	}
	expect(t, "delete own", k.do("DELETE", tx+"/"+s(w.txKid), nil, nil), 204, "")
	if n := sqlID(t, w.st, "SELECT count(*) FROM audit_log WHERE action = 'transaction.delete' AND entity_id = $1 AND actor_member_id = $2 AND before IS NOT NULL", w.txKid, k.memberID); n != 1 {
		t.Fatalf("audit of the kid's delete: %d", n)
	}
	if n := sqlID(t, w.st, "SELECT count(*) FROM postings WHERE transaction_id = $1", w.txKid); n != 0 {
		t.Fatalf("postings left: %d", n)
	}

	// Idempotent replay and a changed retry.
	key := "aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"
	body := expense(map[string]any{"clientId": key, "amountMinor": 777})
	first := k.do("POST", tx, body, nil)
	expect(t, "keyed create", first, 201, "")
	again := k.do("POST", tx, body, nil)
	if again.status != 200 || num(again, "id") != num(first, "id") {
		t.Fatalf("replay: %s", again.raw)
	}
	expect(t, "changed retry", k.do("POST", tx, expense(map[string]any{"clientId": key, "amountMinor": 778}), nil), 409, httpx.CodeConflict)
	// The parent moves the keyed expense out of the kid's wallet: the key now answers 409, never 500.
	expect(t, "parent moves it", w.owner.do("PATCH", tx+"/"+s(num(first, "id")), map[string]any{"accountId": w.parentCash}, nil), 200, "")
	expect(t, "replay of a moved one", k.do("POST", tx, body, nil), 409, httpx.CodeConflict)

	// Concurrent creates: the same key records once; distinct keys all record.
	key2 := "aaaaaaaa-bbbb-4ccc-8ddd-ffffffffffff"
	var wg sync.WaitGroup
	statuses := make([]int, 8)
	ids := make([]int64, 8)
	for i := range 8 {
		wg.Go(func() {
			r := k.do("POST", tx, expense(map[string]any{"clientId": key2, "amountMinor": 5}), nil)
			statuses[i], ids[i] = r.status, num(r, "id")
		})
	}
	wg.Wait()
	created := 0
	for i, st := range statuses {
		if st == 201 {
			created++
		} else if st != 200 {
			t.Fatalf("concurrent same key: %v", statuses)
		}
		if ids[i] != ids[0] {
			t.Fatalf("concurrent same key, different ids: %v", ids)
		}
	}
	if created != 1 {
		t.Fatalf("concurrent same key created %d", created)
	}
	before := sqlID(t, w.st, "SELECT COALESCE(SUM(amount_minor), 0)::bigint FROM postings WHERE account_id = $1", w.kidCash)
	for range 6 {
		wg.Go(func() {
			if r := k.do("POST", tx, expense(map[string]any{"amountMinor": 3}), nil); r.status != 201 {
				t.Errorf("concurrent create: %s", r.raw)
			}
		})
	}
	wg.Wait()
	if after := sqlID(t, w.st, "SELECT COALESCE(SUM(amount_minor), 0)::bigint FROM postings WHERE account_id = $1", w.kidCash); after != before-18 {
		t.Fatalf("balance after concurrent creates: %d, want %d", after, before-18)
	}

	// rememberPhrase is ignored for a child; receiptRef is allowed.
	expect(t, "child teaches", k.do("POST", tx, expense(map[string]any{"rememberPhrase": "Bolalar doʻkoni"}), nil), 201, "")
	if n := sqlID(t, w.st, "SELECT count(*) FROM entry_aliases WHERE household_id = $1", w.a); n != 0 {
		t.Fatalf("a child's phrase was learned: %d", n)
	}
	r = k.do("POST", tx, expense(map[string]any{"receiptRef": "UZK1:42:20261115120000:77"}), nil)
	if r.status != 201 || r.body["receiptRef"] != "UZK1:42:20261115120000:77" {
		t.Fatalf("child with a receipt: %s", r.raw)
	}

	// Goals: its own goal (even one the parent set) is editable; it becomes the kid's.
	r = k.do("PATCH", w.pa+"/goals/"+s(w.goalKid), map[string]any{"targetMinor": 600_000, "archived": true}, nil)
	if r.status != 200 || num(r, "memberId") != k.memberID || r.body["archived"] != true {
		t.Fatalf("kid edits its goal: %s", r.raw)
	}
	expect(t, "kid restores its goal", k.do("PATCH", w.pa+"/goals/"+s(w.goalKid), map[string]any{"archived": false}, nil), 200, "")
	expect(t, "goal memberId null", k.do("PATCH", w.pa+"/goals/"+s(w.goalKid), map[string]any{"memberId": nil}, nil), 403, httpx.CodeForbidden)
	r = k.do("POST", w.pa+"/goals", map[string]any{"title": "Planshet", "targetMinor": 100, "accountId": w.kidCash}, nil)
	if r.status != 201 || num(r, "memberId") != k.memberID {
		t.Fatalf("kid's own goal: %s", r.raw)
	}
	expect(t, "second goal on the account", k.do("POST", w.pa+"/goals", map[string]any{"title": "x", "targetMinor": 1, "accountId": w.kidCash}, nil), 409, httpx.CodeConflict)
}

// TestChildConfirms: the kid is the confirming member of a parent's
// transfer, decides it, and is notified; a rejection goes to the parent.
func TestChildConfirms(t *testing.T) {
	w := newKidsWorld(t)
	k := w.kid
	s := func(v int64) string { return strconv.FormatInt(v, 10) }
	if n := sqlID(t, w.st, "SELECT count(*) FROM notifications WHERE user_id = $1 AND kind = 'confirm_request' AND (payload->>'transactionId')::bigint = $2", k.userID, w.allowance); n != 1 {
		t.Fatalf("confirmation requests to the kid: %d", n)
	}
	r := k.do("GET", w.pa+"/transactions?awaitingMe=true", nil, nil)
	if got := ownIDs(r); !slices.Equal(got, []int64{w.allowance}) {
		t.Fatalf("awaiting the kid: %s", r.raw)
	}
	expect(t, "sibling decides", w.sib.do("POST", w.pa+"/transactions/"+s(w.allowance)+"/confirm", map[string]any{"accept": true}, nil), 404, httpx.CodeNotFound)
	if r = k.do("POST", w.pa+"/transactions/"+s(w.allowance)+"/confirm", map[string]any{"accept": true}, nil); r.status != 200 || r.body["confirmStatus"] != "confirmed" {
		t.Fatalf("kid confirms: %s", r.raw)
	}
	noLeak(t, "confirm", r)
	second := w.giveAllowance(2_000)
	if r = k.do("POST", w.pa+"/transactions/"+s(second)+"/confirm", map[string]any{"accept": false}, nil); r.status != 200 || r.body["confirmStatus"] != "rejected" {
		t.Fatalf("kid rejects: %s", r.raw)
	}
	if n := sqlID(t, w.st, "SELECT count(*) FROM notifications WHERE user_id = $1 AND kind = 'confirm_rejected' AND (payload->>'transactionId')::bigint = $2", w.owner.userID, second); n != 1 {
		t.Fatalf("rejection notices to the parent: %d", n)
	}
	// The parent's expense for the kid from the parent's own cash is not the kid's to decide: nobody is asked.
	r = w.owner.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 9, "accountId": w.parentCash, "categoryId": w.foodA,
		"memberId": k.memberID, "internalDebt": "lend"}, nil)
	if r.status != 201 || r.body["confirmStatus"] != "none" {
		t.Fatalf("internal debt for the kid: %s", r.raw)
	}
}

// TestChildRoleChanges: adult ↔ child takes effect at once in both
// directions; a child who left sees nothing.
func TestChildRoleChanges(t *testing.T) {
	w := newKidsWorld(t)
	adult := w.roles["adult"]
	s := func(v int64) string { return strconv.FormatInt(v, 10) }
	sqlExec(t, w.world, "SELECT seed_member_defaults($1, $2)", w.a, adult.memberID)
	adultCash := sqlID(t, w.st, "SELECT id FROM accounts WHERE household_id = $1 AND owner_member_id = $2", w.a, adult.memberID)
	member := w.pa + "/members/" + s(adult.memberID)

	expect(t, "adult sees the parent's expense", adult.do("GET", w.pa+"/transactions/"+s(w.txParent), nil, nil), 200, "")
	expect(t, "adult → child", w.owner.do("PATCH", member, map[string]any{"role": "child"}, nil), 200, "")
	r := adult.do("GET", w.pa+"/accounts", nil, nil)
	if got := ownIDs(r); !slices.Equal(got, []int64{adultCash}) {
		t.Fatalf("accounts as a child now: %v", got)
	}
	noLeak(t, "accounts after the change", r)
	expect(t, "parent's expense hidden", adult.do("GET", w.pa+"/transactions/"+s(w.txParent), nil, nil), 404, httpx.CodeNotFound)
	expect(t, "debts closed", adult.do("GET", w.pa+"/debts", nil, nil), 403, httpx.CodeForbidden)
	expect(t, "child → adult", w.owner.do("PATCH", member, map[string]any{"role": "adult"}, nil), 200, "")
	expect(t, "sees all again", adult.do("GET", w.pa+"/transactions/"+s(w.txParent), nil, nil), 200, "")
	if r = adult.do("GET", w.pa+"/accounts", nil, nil); len(ownIDs(r)) < 5 {
		t.Fatalf("accounts as an adult again: %s", r.raw)
	}

	// The kid leaves: nothing of A is visible any more, also not in SQL.
	k := w.kid
	expect(t, "kid leaves", k.do("DELETE", w.pa+"/members/"+s(k.memberID), nil, nil), 204, "")
	for _, p := range []string{"", "/accounts", "/transactions", "/transactions/" + s(w.allowance), "/goals", "/categories",
		"/summary?from=2020-01-01T00:00:00Z&to=2100-01-01T00:00:00Z"} {
		expect(t, "after leaving "+p, k.do("GET", w.pa+p, nil, nil), 404, httpx.CodeNotFound)
	}
	expect(t, "parse after leaving", k.do("POST", w.pa+"/receipts/parse", map[string]any{"text": "https://ofd.soliq.uz/check?t=UZ1&r=1&c=20261115143205&s=1"}, nil), 404, httpx.CodeNotFound)
	asApp(t, w.world, k.userID, func(tx pgx.Tx) {
		for _, table := range []string{"accounts", "transactions", "postings", "goals", "categories"} {
			if n := count(t, tx, "SELECT count(*) FROM "+table); n != 0 {
				t.Fatalf("%s visible after leaving: %d", table, n)
			}
		}
	})
}

// TestChildInvite: an invite may carry the child role, also to take over a
// virtual child's place.
func TestChildInvite(t *testing.T) {
	w := newWorld(t)
	r := w.owner.do("POST", w.pa+"/invites", map[string]any{"role": "child"}, nil)
	if r.status != 201 || r.body["role"] != "child" {
		t.Fatalf("child invite: %s", r.raw)
	}
	v := w.owner.do("POST", w.pa+"/members", map[string]any{"displayName": "Kichkina", "role": "child"}, nil)
	expect(t, "virtual child", v, 201, "")
	r = w.owner.do("POST", w.pa+"/invites", map[string]any{"role": "child", "memberId": num(v, "id")}, nil)
	if r.status != 201 || r.body["role"] != "child" || num(r, "memberId") != num(v, "id") {
		t.Fatalf("take-over invite: %s", r.raw)
	}
	expect(t, "owner invite", w.owner.do("POST", w.pa+"/invites", map[string]any{"role": "owner"}, nil), 422, httpx.CodeValidationFailed)
}
