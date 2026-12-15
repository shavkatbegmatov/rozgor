package app

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

var tgSeq atomic.Int64

func init() { tgSeq.Store(5_600_000) }

// actor is a signed-in user with their member id in household A (0 = none).
type actor struct {
	*client
	userID   int64
	memberID int64
}

func signIn(t *testing.T, srv *httptest.Server, name string) actor {
	t.Helper()
	c := newClient(t, srv)
	r := c.do("POST", "/api/v1/auth/dev", map[string]any{"telegramId": tgSeq.Add(1), "firstName": name}, nil)
	expect(t, "dev login "+name, r, 200, "")
	return actor{client: c, userID: int64(r.body["user"].(map[string]any)["id"].(float64))}
}

func num(r resp, key string) int64 {
	v, _ := r.body[key].(float64)
	return int64(v)
}

func sqlID(t *testing.T, st *store.Store, sql string, args ...any) int64 {
	t.Helper()
	var id int64
	if err := st.Pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return id
}

// world is two households: A with one member of every role, B with its owner.
type world struct {
	t         *testing.T
	st        *store.Store
	srv       *httptest.Server
	owner     actor
	roles     map[string]actor // adult, proxy, viewer, child (real users) in A
	outsider  actor            // owner of B
	a, b      int64
	pa, pb    string // "/api/v1/households/<id>"
	cashA     int64
	cashB     int64
	foodA     int64
	foodB     int64
	salaryA   int64
	virtualB  int64
	txB       int64
	inviteB   int64
	accountB2 int64
	debtB     int64 // B's external debt (lent, with B's counterparty)
	cpB       int64
	debtTxB   int64 // its initial movement
}

func newWorld(t *testing.T) *world {
	srv, _, st := newServer(t, devEnv, fakeBot("rozgor_test_bot"))
	w := &world{t: t, st: st, srv: srv, roles: map[string]actor{}}
	w.owner = signIn(t, srv, "Ota")
	r := w.owner.do("POST", "/api/v1/households", map[string]any{"name": "A uy"}, nil)
	expect(t, "create A", r, 201, "")
	w.a, w.owner.memberID = num(r, "id"), num(r, "myMemberId")
	w.pa = "/api/v1/households/" + strconv.FormatInt(w.a, 10)
	for _, role := range []string{"adult", "proxy", "viewer", "child"} {
		u := signIn(t, srv, role)
		u.memberID = sqlID(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, $3, $3) RETURNING id", w.a, u.userID, role)
		w.roles[role] = u
	}
	w.outsider = signIn(t, srv, "Begona")
	r = w.outsider.do("POST", "/api/v1/households", map[string]any{"name": "B uy"}, nil)
	expect(t, "create B", r, 201, "")
	w.b, w.outsider.memberID = num(r, "id"), num(r, "myMemberId")
	w.pb = "/api/v1/households/" + strconv.FormatInt(w.b, 10)

	w.cashA = sqlID(t, st, "SELECT id FROM accounts WHERE household_id = $1", w.a)
	w.cashB = sqlID(t, st, "SELECT id FROM accounts WHERE household_id = $1", w.b)
	w.foodA = sqlID(t, st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'food'", w.a)
	w.foodB = sqlID(t, st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'food'", w.b)
	w.salaryA = sqlID(t, st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'salary'", w.a)

	// B's resources, to be referenced from A.
	ob := w.outsider
	r = ob.do("POST", w.pb+"/members", map[string]any{"displayName": "B bola", "role": "child"}, nil)
	expect(t, "B virtual", r, 201, "")
	w.virtualB = num(r, "id")
	r = ob.do("POST", w.pb+"/transactions", map[string]any{"type": "expense", "amountMinor": 5, "accountId": w.cashB, "categoryId": w.foodB}, nil)
	expect(t, "B tx", r, 201, "")
	w.txB = num(r, "id")
	r = ob.do("POST", w.pb+"/invites", map[string]any{"role": "adult"}, nil)
	expect(t, "B invite", r, 201, "")
	w.inviteB = num(r, "id")
	r = ob.do("POST", w.pb+"/accounts", map[string]any{"name": "B karta", "type": "card"}, nil)
	expect(t, "B account", r, 201, "")
	w.accountB2 = num(r, "id")
	r = ob.do("POST", w.pb+"/debts", map[string]any{"direction": "lent", "counterparty": map[string]any{"name": "B kontragent"},
		"initial": map[string]any{"amountMinor": 50, "accountId": w.cashB}}, nil)
	expect(t, "B debt", r, 201, "")
	w.debtB, w.cpB = num(r, "id"), num(r, "counterpartyId")
	w.debtTxB = sqlID(t, st, "SELECT id FROM transactions WHERE debt_id = $1", w.debtB)
	return w
}

// fresh helpers create resources in A as the owner.
func (w *world) freshAccount() int64 {
	r := w.owner.do("POST", w.pa+"/accounts", map[string]any{"name": "Karta", "type": "card", "cardLast4": "1234"}, nil)
	expect(w.t, "fresh account", r, 201, "")
	return num(r, "id")
}

func (w *world) freshTx() int64 {
	r := w.owner.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 100, "accountId": w.cashA, "categoryId": w.foodA}, nil)
	expect(w.t, "fresh tx", r, 201, "")
	return num(r, "id")
}

// freshOpening is the opening transaction of a new account; freshAdjustment
// an adjustment of a new account.
func (w *world) freshOpening() int64 {
	r := w.owner.do("POST", w.pa+"/accounts", map[string]any{"name": "Omonat", "type": "deposit", "openingBalanceMinor": 5000}, nil)
	expect(w.t, "account with opening", r, 201, "")
	return sqlID(w.t, w.st, "SELECT id FROM transactions WHERE account_id = $1 AND type = 'opening'", num(r, "id"))
}

func (w *world) freshAdjustment() int64 {
	r := w.owner.do("POST", w.pa+"/accounts/"+strconv.FormatInt(w.freshAccount(), 10)+"/adjust", map[string]any{"actualBalanceMinor": 42}, nil)
	expect(w.t, "adjustment", r, 200, "")
	return int64(r.body["transaction"].(map[string]any)["id"].(float64))
}

// The tests' checkpoints are a second apart, from a day before the tests
// started: before every transaction of a world, so that a checkpoint of
// balance 0 adds up.
var (
	checkpointBase = time.Now().UTC().AddDate(0, 0, -1)
	checkpointSeq  atomic.Int64
)

func checkpointAt() time.Time {
	return checkpointBase.Add(-time.Duration(checkpointSeq.Add(1)) * time.Second)
}

// freshCheckpoint is the path of a new checkpoint (balance 0) of A's cash.
func (w *world) freshCheckpoint() string {
	cps := w.pa + "/accounts/" + strconv.FormatInt(w.cashA, 10) + "/checkpoints"
	r := w.owner.do("POST", cps, map[string]any{"at": checkpointAt(), "balanceMinor": 0}, nil)
	expect(w.t, "fresh checkpoint", r, 201, "")
	return cps + "/" + strconv.FormatInt(num(r, "id"), 10)
}

func (w *world) freshCategory() int64 {
	r := w.owner.do("POST", w.pa+"/categories", map[string]any{"kind": "expense", "name": "Yangi"}, nil)
	expect(w.t, "fresh category", r, 201, "")
	return num(r, "id")
}

func (w *world) freshVirtual() int64 {
	r := w.owner.do("POST", w.pa+"/members", map[string]any{"displayName": "Buvi"}, nil)
	expect(w.t, "fresh virtual", r, 201, "")
	return num(r, "id")
}

func (w *world) freshInvite() int64 {
	r := w.owner.do("POST", w.pa+"/invites", map[string]any{"role": "viewer"}, nil)
	expect(w.t, "fresh invite", r, 201, "")
	return num(r, "id")
}

func (w *world) freshCounterparty() int64 {
	r := w.owner.do("POST", w.pa+"/counterparties", map[string]any{"name": "Qoʻshni", "kind": "person"}, nil)
	expect(w.t, "fresh counterparty", r, 201, "")
	return num(r, "id")
}

// freshDebt is a lent debt of 1000 from the owner's cash.
func (w *world) freshDebt() int64 {
	r := w.owner.do("POST", w.pa+"/debts", map[string]any{"direction": "lent", "counterpartyId": w.freshCounterparty(),
		"initial": map[string]any{"amountMinor": 1000, "accountId": w.cashA}}, nil)
	expect(w.t, "fresh debt", r, 201, "")
	return num(r, "id")
}

// freshDebtTx is a repayment of 100 on a fresh debt.
func (w *world) freshDebtTx() int64 {
	r := w.owner.do("POST", w.pa+"/transactions", map[string]any{"type": "debt_in", "amountMinor": 100, "accountId": w.cashA, "debtId": w.freshDebt()}, nil)
	expect(w.t, "fresh debt tx", r, 201, "")
	return num(r, "id")
}

type perm int

const (
	permRead perm = iota
	permWrite
	permManage
	permHousehold
)

var granted = map[perm]map[string]bool{
	permRead:      {"owner": true, "adult": true, "proxy": true, "viewer": true},
	permWrite:     {"owner": true, "adult": true, "proxy": true},
	permManage:    {"owner": true, "adult": true},
	permHousehold: {"owner": true},
}

type request struct {
	method, path string
	body         any
}

// TestRolesAndIsolationEveryEndpoint runs every new endpoint as every role
// of household A and as the owner of household B.
func TestRolesAndIsolationEveryEndpoint(t *testing.T) {
	w := newWorld(t)
	id := func(v int64) string { return strconv.FormatInt(v, 10) }
	cases := []struct {
		name string
		perm perm
		ok   int
		prep func() request
	}{
		{"list accounts", permRead, 200, func() request { return request{"GET", w.pa + "/accounts?includeArchived=true", nil} }},
		{"list categories", permRead, 200, func() request { return request{"GET", w.pa + "/categories", nil} }},
		{"list transactions", permRead, 200, func() request { return request{"GET", w.pa + "/transactions?limit=5", nil} }},
		{"get transaction", permRead, 200, func() request { return request{"GET", w.pa + "/transactions/" + id(w.freshTx()), nil} }},
		{"summary", permRead, 200, func() request {
			return request{"GET", w.pa + "/summary?from=2020-01-01T00:00:00Z&to=2100-01-01T00:00:00Z", nil}
		}},

		{"create transaction", permWrite, 201, func() request {
			return request{"POST", w.pa + "/transactions", map[string]any{"type": "income", "amountMinor": 7, "accountId": w.cashA, "categoryId": w.salaryA}}
		}},
		{"update transaction", permWrite, 200, func() request {
			return request{"PATCH", w.pa + "/transactions/" + id(w.freshTx()), map[string]any{"amountMinor": 300, "note": "tuzatildi"}}
		}},
		{"delete transaction", permWrite, 204, func() request { return request{"DELETE", w.pa + "/transactions/" + id(w.freshTx()), nil} }},
		// Tez yozish: for those who record expenses (a viewer has nothing to tap).
		{"frequent expenses", permWrite, 200, func() request { return request{"GET", w.pa + "/frequent-expenses", nil} }},

		{"create account", permManage, 201, func() request {
			return request{"POST", w.pa + "/accounts", map[string]any{"name": "Omonat", "type": "deposit", "openingBalanceMinor": 1000}}
		}},
		{"update account", permManage, 200, func() request {
			return request{"PATCH", w.pa + "/accounts/" + id(w.freshAccount()), map[string]any{"name": "Uzcard", "cardLast4": nil}}
		}},
		{"adjust account", permManage, 200, func() request {
			return request{"POST", w.pa + "/accounts/" + id(w.freshAccount()) + "/adjust", map[string]any{"actualBalanceMinor": 42}}
		}},
		{"adjust account, expected balance", permManage, 200, func() request {
			return request{"POST", w.pa + "/accounts/" + id(w.freshAccount()) + "/adjust", map[string]any{"actualBalanceMinor": 42, "expectedBalanceMinor": 0}}
		}},
		{"create category", permManage, 201, func() request {
			return request{"POST", w.pa + "/categories", map[string]any{"kind": "expense", "name": "Non", "parentId": w.foodA}}
		}},
		{"update category", permManage, 200, func() request {
			return request{"PATCH", w.pa + "/categories/" + id(w.freshCategory()), map[string]any{"archived": true}}
		}},
		{"update opening", permManage, 200, func() request {
			return request{"PATCH", w.pa + "/transactions/" + id(w.freshOpening()), map[string]any{"amountMinor": -300}}
		}},
		{"update adjustment note", permManage, 200, func() request {
			return request{"PATCH", w.pa + "/transactions/" + id(w.freshAdjustment()), map[string]any{"note": "sanadim"}}
		}},
		{"delete opening", permManage, 204, func() request { return request{"DELETE", w.pa + "/transactions/" + id(w.freshOpening()), nil} }},
		{"delete adjustment", permManage, 204, func() request {
			return request{"DELETE", w.pa + "/transactions/" + id(w.freshAdjustment()), nil}
		}},
		// Ekspert rejim: the batch is owner/adult only (also for plain
		// transactions); the statement reads like the accounts.
		{"transaction batch", permManage, 200, func() request {
			return request{"POST", w.pa + "/transactions/batch", map[string]any{"operations": []any{
				map[string]any{"op": "create", "transaction": map[string]any{"type": "income", "amountMinor": 7, "accountId": w.cashA, "categoryId": w.salaryA}},
				map[string]any{"op": "update", "id": w.freshTx(), "patch": map[string]any{"amountMinor": 300}},
				map[string]any{"op": "delete", "id": w.freshTx()},
			}}}
		}},
		{"account statement", permRead, 200, func() request {
			return request{"GET", w.pa + "/accounts/" + id(w.cashA) + "/statement?from=2020-01-01T00:00:00Z&to=2020-12-01T00:00:00Z", nil}
		}},
		// Checkpoints read like the accounts and are written like them.
		{"list checkpoints", permRead, 200, func() request { return request{"GET", w.pa + "/accounts/" + id(w.cashA) + "/checkpoints", nil} }},
		{"get checkpoint", permRead, 200, func() request { return request{"GET", w.freshCheckpoint(), nil} }},
		{"create checkpoint", permManage, 201, func() request {
			return request{"POST", w.pa + "/accounts/" + id(w.cashA) + "/checkpoints", map[string]any{"at": checkpointAt(), "balanceMinor": 0}}
		}},
		{"update checkpoint", permManage, 200, func() request { return request{"PATCH", w.freshCheckpoint(), map[string]any{"note": "bank"}} }},
		{"delete checkpoint", permManage, 204, func() request { return request{"DELETE", w.freshCheckpoint(), nil} }},
		{"reconcile checkpoint", permManage, 200, func() request { return request{"POST", w.freshCheckpoint() + "/reconcile", nil} }},
		{"unreconcile checkpoint", permManage, 200, func() request {
			cp := w.freshCheckpoint()
			expect(w.t, "reconcile", w.owner.do("POST", cp+"/reconcile", nil, nil), 200, "")
			return request{"DELETE", cp + "/reconcile", nil}
		}},

		{"update household", permHousehold, 200, func() request { return request{"PATCH", w.pa, map[string]any{"name": "A uy"}} }},
		{"add member", permHousehold, 201, func() request {
			return request{"POST", w.pa + "/members", map[string]any{"displayName": "Bobo", "role": "adult"}}
		}},
		{"update member", permHousehold, 200, func() request {
			return request{"PATCH", w.pa + "/members/" + id(w.freshVirtual()), map[string]any{"role": "child"}}
		}},
		{"remove member", permHousehold, 204, func() request { return request{"DELETE", w.pa + "/members/" + id(w.freshVirtual()), nil} }},
		{"list invites", permHousehold, 200, func() request { return request{"GET", w.pa + "/invites", nil} }},
		{"create invite", permHousehold, 201, func() request { return request{"POST", w.pa + "/invites", map[string]any{"role": "proxy"}} }},
		{"revoke invite", permHousehold, 204, func() request { return request{"DELETE", w.pa + "/invites/" + id(w.freshInvite()), nil} }},

		// 2-bosqich
		{"list counterparties", permRead, 200, func() request { return request{"GET", w.pa + "/counterparties?includeArchived=true", nil} }},
		{"list debts", permRead, 200, func() request { return request{"GET", w.pa + "/debts?state=all", nil} }},
		{"get debt", permRead, 200, func() request { return request{"GET", w.pa + "/debts/" + id(w.freshDebt()), nil} }},
		{"debt history", permRead, 200, func() request { return request{"GET", w.pa + "/transactions?debtId=" + id(w.freshDebt()), nil} }},
		{"awaiting me", permRead, 200, func() request { return request{"GET", w.pa + "/transactions?awaitingMe=true", nil} }},
		{"create counterparty", permWrite, 201, func() request {
			return request{"POST", w.pa + "/counterparties", map[string]any{"name": "Doʻkon", "kind": "shop", "phone": "+998901112233"}}
		}},
		{"update counterparty", permWrite, 200, func() request {
			return request{"PATCH", w.pa + "/counterparties/" + id(w.freshCounterparty()), map[string]any{"note": "eski", "archived": true}}
		}},
		{"create debt", permWrite, 201, func() request {
			return request{"POST", w.pa + "/debts", map[string]any{"direction": "borrowed", "counterparty": map[string]any{"name": "Bank"},
				"planAmountMinor": 100, "planDay": 5, "initial": map[string]any{"amountMinor": 500, "accountId": w.cashA}}}
		}},
		{"update debt", permWrite, 200, func() request {
			return request{"PATCH", w.pa + "/debts/" + id(w.freshDebt()), map[string]any{"title": "Telefon", "dueOn": laterDay()}}
		}},
		{"create debt_out", permWrite, 201, func() request {
			return request{"POST", w.pa + "/transactions", map[string]any{"type": "debt_out", "amountMinor": 5, "accountId": w.cashA, "debtId": w.freshDebt()}}
		}},
		{"create debt_charge", permWrite, 201, func() request {
			return request{"POST", w.pa + "/transactions", map[string]any{"type": "debt_charge", "amountMinor": 5, "categoryId": w.foodA, "debtId": w.freshDebt()}}
		}},
		{"update debt movement", permWrite, 200, func() request {
			return request{"PATCH", w.pa + "/transactions/" + id(w.freshDebtTx()), map[string]any{"amountMinor": 200}}
		}},
		{"delete debt movement", permWrite, 204, func() request { return request{"DELETE", w.pa + "/transactions/" + id(w.freshDebtTx()), nil} }},
		{"rejected mine", permRead, 200, func() request { return request{"GET", w.pa + "/transactions?rejectedMine=true", nil} }},
		{"related", permRead, 200, func() request { return request{"GET", w.pa + "/transactions?relatedId=" + id(w.freshTx()), nil} }},
		{"create debt_opening", permWrite, 201, func() request {
			return request{"POST", w.pa + "/transactions", map[string]any{"type": "debt_opening", "amountMinor": 5, "debtId": w.freshDebt()}}
		}},
		{"create debt with old balance", permWrite, 201, func() request {
			return request{"POST", w.pa + "/debts", map[string]any{"direction": "borrowed", "counterparty": map[string]any{"name": "Doʻkon"},
				"initial": map[string]any{"amountMinor": 500}}}
		}},
		{"update transfer purpose", permWrite, 200, func() request {
			r := w.owner.do("POST", w.pa+"/transactions", map[string]any{"type": "transfer", "amountMinor": 5, "accountId": w.cashA, "toAccountId": w.freshAccount()}, nil)
			expect(w.t, "fresh transfer", r, 201, "")
			return request{"PATCH", w.pa + "/transactions/" + id(num(r, "id")), map[string]any{"purpose": "gift"}}
		}},
		{"transfer with fee", permWrite, 201, func() request {
			return request{"POST", w.pa + "/transactions", map[string]any{"type": "transfer", "amountMinor": 5, "accountId": w.cashA,
				"toAccountId": w.freshAccount(), "feeMinor": 1, "purpose": "household"}}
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
			expectRole(t, c.name, role, r, granted[c.perm][role], c.ok, childLedgerMatrix)
		}
		req := c.prep()
		expect(t, c.name+" from another household", w.outsider.do(req.method, req.path, req.body, nil), 404, httpx.CodeNotFound)
	}
}

// TestForeignIDsInsideOwnHousehold: the caller is an owner of A, but ids in
// the path or body point into B. Every one of them is 404.
func TestForeignIDsInsideOwnHousehold(t *testing.T) {
	w := newWorld(t)
	o := w.owner
	tx := w.freshTx()
	acc := w.freshAccount()
	cat := w.freshCategory()
	s := func(v int64) string { return strconv.FormatInt(v, 10) }
	cpsB := w.pb + "/accounts/" + s(w.cashB) + "/checkpoints"
	r := w.outsider.do("POST", cpsB, map[string]any{"at": checkpointAt(), "balanceMinor": 0}, nil)
	expect(t, "B's checkpoint", r, 201, "")
	cpB := s(num(r, "id"))
	onB, onA := w.pa+"/accounts/"+s(w.cashB)+"/checkpoints", w.pa+"/accounts/"+s(w.cashA)+"/checkpoints"
	expense := func(edit map[string]any) map[string]any {
		b := map[string]any{"type": "expense", "amountMinor": 10, "accountId": w.cashA, "categoryId": w.foodA}
		for k, v := range edit {
			b[k] = v
		}
		return b
	}
	for _, c := range []struct {
		name string
		req  request
	}{
		{"tx accountId", request{"POST", w.pa + "/transactions", expense(map[string]any{"accountId": w.cashB})}},
		{"tx categoryId", request{"POST", w.pa + "/transactions", expense(map[string]any{"categoryId": w.foodB})}},
		{"tx memberId", request{"POST", w.pa + "/transactions", expense(map[string]any{"memberId": w.outsider.memberID})}},
		{"tx toAccountId", request{"POST", w.pa + "/transactions", map[string]any{"type": "transfer", "amountMinor": 1, "accountId": w.cashA, "toAccountId": w.cashB}}},
		{"tx source from B", request{"POST", w.pa + "/transactions", map[string]any{"type": "transfer", "amountMinor": 1, "accountId": w.cashB, "toAccountId": w.cashA}}},
		{"patch tx accountId", request{"PATCH", w.pa + "/transactions/" + s(tx), map[string]any{"accountId": w.cashB}}},
		{"patch tx categoryId", request{"PATCH", w.pa + "/transactions/" + s(tx), map[string]any{"categoryId": w.foodB}}},
		{"patch tx memberId", request{"PATCH", w.pa + "/transactions/" + s(tx), map[string]any{"memberId": w.virtualB}}},
		{"get B's tx", request{"GET", w.pa + "/transactions/" + s(w.txB), nil}},
		{"patch B's tx", request{"PATCH", w.pa + "/transactions/" + s(w.txB), map[string]any{"note": "x"}}},
		{"delete B's tx", request{"DELETE", w.pa + "/transactions/" + s(w.txB), nil}},
		{"account ownerMemberId", request{"POST", w.pa + "/accounts", map[string]any{"name": "X", "type": "cash", "ownerMemberId": w.virtualB}}},
		{"patch account ownerMemberId", request{"PATCH", w.pa + "/accounts/" + s(acc), map[string]any{"ownerMemberId": w.outsider.memberID}}},
		{"patch B's account", request{"PATCH", w.pa + "/accounts/" + s(w.accountB2), map[string]any{"name": "x"}}},
		{"adjust B's account", request{"POST", w.pa + "/accounts/" + s(w.cashB) + "/adjust", map[string]any{"actualBalanceMinor": 1}}},
		{"category parentId", request{"POST", w.pa + "/categories", map[string]any{"kind": "expense", "name": "X", "parentId": w.foodB}}},
		{"patch category parentId", request{"PATCH", w.pa + "/categories/" + s(cat), map[string]any{"parentId": w.foodB}}},
		{"patch B's category", request{"PATCH", w.pa + "/categories/" + s(w.foodB), map[string]any{"name": "x"}}},
		{"invite memberId", request{"POST", w.pa + "/invites", map[string]any{"role": "adult", "memberId": w.virtualB}}},
		{"revoke B's invite", request{"DELETE", w.pa + "/invites/" + s(w.inviteB), nil}},
		{"patch B's member", request{"PATCH", w.pa + "/members/" + s(w.virtualB), map[string]any{"displayName": "x"}}},
		{"remove B's member", request{"DELETE", w.pa + "/members/" + s(w.virtualB), nil}},
		{"tx debtId", request{"POST", w.pa + "/transactions", map[string]any{"type": "debt_out", "amountMinor": 1, "accountId": w.cashA, "debtId": w.debtB}}},
		{"debt_charge debtId", request{"POST", w.pa + "/transactions", map[string]any{"type": "debt_charge", "amountMinor": 1, "categoryId": w.foodA, "debtId": w.debtB}}},
		{"debt_charge categoryId", request{"POST", w.pa + "/transactions", map[string]any{"type": "debt_charge", "amountMinor": 1, "categoryId": w.foodB, "debtId": w.freshDebt()}}},
		{"internal debt to B's account", request{"POST", w.pa + "/transactions", map[string]any{"type": "transfer", "amountMinor": 1, "accountId": w.cashA, "toAccountId": w.cashB, "internalDebt": "lend"}}},
		{"patch tx debtId", request{"PATCH", w.pa + "/transactions/" + s(w.freshDebtTx()), map[string]any{"debtId": w.debtB}}},
		{"patch B's debt tx", request{"PATCH", w.pa + "/transactions/" + s(w.debtTxB), map[string]any{"amountMinor": 1}}},
		{"delete B's debt tx", request{"DELETE", w.pa + "/transactions/" + s(w.debtTxB), nil}},
		{"confirm B's tx", request{"POST", w.pa + "/transactions/" + s(w.txB) + "/confirm", map[string]any{"accept": true}}},
		{"debt_opening debtId", request{"POST", w.pa + "/transactions", map[string]any{"type": "debt_opening", "amountMinor": 1, "debtId": w.debtB}}},
		{"debt counterpartyId", request{"POST", w.pa + "/debts", map[string]any{"direction": "lent", "counterpartyId": w.cpB}}},
		{"debt memberId", request{"POST", w.pa + "/debts", map[string]any{"direction": "lent", "counterparty": map[string]any{"name": "X"}, "memberId": w.virtualB}}},
		{"debt initial.accountId", request{"POST", w.pa + "/debts", map[string]any{"direction": "lent", "counterparty": map[string]any{"name": "X"},
			"initial": map[string]any{"amountMinor": 1, "accountId": w.cashB}}}},
		{"get B's debt", request{"GET", w.pa + "/debts/" + s(w.debtB), nil}},
		{"patch B's debt", request{"PATCH", w.pa + "/debts/" + s(w.debtB), map[string]any{"title": "x"}}},
		{"patch debt memberId", request{"PATCH", w.pa + "/debts/" + s(w.freshDebt()), map[string]any{"memberId": w.outsider.memberID}}},
		{"patch B's counterparty", request{"PATCH", w.pa + "/counterparties/" + s(w.cpB), map[string]any{"name": "x"}}},
		{"non-numeric household", request{"GET", "/api/v1/households/abc/accounts", nil}},
		{"unknown household", request{"GET", "/api/v1/households/999999999/transactions", nil}},
		// Ekspert rejim
		{"statement of B's account", request{"GET", w.pa + "/accounts/" + s(w.cashB) + "/statement?from=2020-01-01T00:00:00Z&to=2020-02-01T00:00:00Z", nil}},
		{"batch: patch B's tx", request{"POST", w.pa + "/transactions/batch", batchOf(opUpdate(w.txB, map[string]any{"note": "x"}))}},
		{"batch: delete B's tx", request{"POST", w.pa + "/transactions/batch", batchOf(opDelete(w.txB))}},
		{"batch: delete B's debt tx", request{"POST", w.pa + "/transactions/batch", batchOf(opDelete(w.debtTxB))}},
		{"batch: create on B's account", request{"POST", w.pa + "/transactions/batch", batchOf(opCreate(expense(map[string]any{"accountId": w.cashB})))}},
		{"batch: patch tx accountId", request{"POST", w.pa + "/transactions/batch", batchOf(opUpdate(tx, map[string]any{"accountId": w.cashB}))}},
		{"batch: opening of B's account", request{"POST", w.pa + "/transactions/batch", batchOf(opCreate(map[string]any{"type": "opening", "amountMinor": 1, "accountId": w.cashB}))}},
		// Checkpoints: of B's account, and B's checkpoint under A's account.
		{"checkpoints of B's account", request{"GET", onB, nil}},
		{"checkpoint on B's account", request{"POST", onB, map[string]any{"at": checkpointAt(), "balanceMinor": 0}}},
		{"get B's checkpoint", request{"GET", onB + "/" + cpB, nil}},
		{"get B's checkpoint under A's account", request{"GET", onA + "/" + cpB, nil}},
		{"patch B's checkpoint", request{"PATCH", onB + "/" + cpB, map[string]any{"note": "x"}}},
		{"patch B's checkpoint under A's account", request{"PATCH", onA + "/" + cpB, map[string]any{"balanceMinor": 1}}},
		{"delete B's checkpoint", request{"DELETE", onB + "/" + cpB, nil}},
		{"delete B's checkpoint under A's account", request{"DELETE", onA + "/" + cpB, nil}},
		{"reconcile B's checkpoint", request{"POST", onB + "/" + cpB + "/reconcile", nil}},
		{"unreconcile B's checkpoint under A's account", request{"DELETE", onA + "/" + cpB + "/reconcile", nil}},
	} {
		expect(t, c.name, o.do(c.req.method, c.req.path, c.req.body, nil), 404, httpx.CodeNotFound)
	}
	// B's data is unchanged.
	r = w.outsider.do("GET", cpsB+"/"+cpB, nil, nil)
	if r.status != 200 || r.body["note"] != "" || num(r, "balanceMinor") != 0 || r.body["reconciledAt"] != nil {
		t.Fatalf("B's checkpoint changed: %s", r.raw)
	}
	r = w.outsider.do("GET", w.pb+"/transactions/"+s(w.txB), nil, nil)
	if r.status != 200 || r.body["note"] != "" || num(r, "amountMinor") != 5 {
		t.Fatalf("B's transaction changed: %s", r.raw)
	}
	// Filters with B's ids just find nothing.
	r = w.outsider.do("GET", w.pb+"/debts/"+s(w.debtB), nil, nil)
	if r.status != 200 || r.body["title"] != "" || num(r, "balanceMinor") != 50 {
		t.Fatalf("B's debt changed: %s", r.raw)
	}
	if r = o.do("GET", w.pa+"/counterparties?includeArchived=true", nil, nil); strings.Contains(r.raw, "B kontragent") {
		t.Fatalf("B's counterparty listed in A: %s", r.raw)
	}
	for _, q := range []string{"accountId=" + s(w.cashB), "categoryId=" + s(w.foodB), "memberId=" + s(w.outsider.memberID), "debtId=" + s(w.debtB),
		"relatedId=" + s(w.txB)} {
		r := o.do("GET", w.pa+"/transactions?"+q, nil, nil)
		if r.status != 200 || len(r.body["items"].([]any)) != 0 {
			t.Fatalf("filter %s: %s", q, r.raw)
		}
	}
	expect(t, "default household elsewhere", o.do("PATCH", "/api/v1/me", map[string]any{"defaultHouseholdId": w.b}, nil), 422, httpx.CodeValidationFailed)
}

func TestMembersAndInvitesAPI(t *testing.T) {
	w := newWorld(t)
	o := w.owner
	s := func(v int64) string { return strconv.FormatInt(v, 10) }

	// Sole owner cannot step down or leave.
	expect(t, "demote last owner", o.do("PATCH", w.pa+"/members/"+s(o.memberID), map[string]any{"role": "adult"}, nil), 409, httpx.CodeLastOwner)
	expect(t, "last owner leaves", o.do("DELETE", w.pa+"/members/"+s(o.memberID), nil, nil), 409, httpx.CodeLastOwner)
	r := o.do("PATCH", w.pa+"/members/"+s(o.memberID), map[string]any{"displayName": "Dadam"}, nil)
	if r.status != 200 || r.body["displayName"] != "Dadam" || r.body["isMe"] != true || r.body["role"] != "owner" {
		t.Fatalf("rename self: %s", r.raw)
	}

	// Roles: a real member may be a child (6-bosqich); a virtual one only adult/child.
	adult := w.roles["adult"]
	if r := o.do("PATCH", w.pa+"/members/"+s(adult.memberID), map[string]any{"role": "child"}, nil); r.status != 200 || r.body["role"] != "child" {
		t.Fatalf("real child: %s", r.raw)
	}
	expect(t, "child back to adult", o.do("PATCH", w.pa+"/members/"+s(adult.memberID), map[string]any{"role": "adult"}, nil), 200, "")
	v := w.freshVirtual()
	expect(t, "virtual viewer", o.do("PATCH", w.pa+"/members/"+s(v), map[string]any{"role": "viewer"}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "add virtual owner", o.do("POST", w.pa+"/members", map[string]any{"displayName": "X", "role": "owner"}, nil), 422, httpx.CodeValidationFailed)
	r = o.do("GET", w.pa+"/accounts", nil, nil)
	found := false
	for _, it := range r.body["items"].([]any) {
		a := it.(map[string]any)
		found = found || (int64(a["ownerMemberId"].(float64)) == v && a["name"] == "Naqd pul")
	}
	if !found {
		t.Fatalf("virtual member has no cash account: %s", r.raw)
	}

	// Another owner's row is off limits; promoting the adult makes them an owner.
	expect(t, "promote adult", o.do("PATCH", w.pa+"/members/"+s(adult.memberID), map[string]any{"role": "owner"}, nil), 200, "")
	expect(t, "edit other owner", o.do("PATCH", w.pa+"/members/"+s(adult.memberID), map[string]any{"displayName": "x"}, nil), 403, httpx.CodeForbidden)
	expect(t, "remove other owner", o.do("DELETE", w.pa+"/members/"+s(adult.memberID), nil, nil), 403, httpx.CodeForbidden)
	expect(t, "step down with a co-owner", o.do("PATCH", w.pa+"/members/"+s(o.memberID), map[string]any{"role": "adult"}, nil), 200, "")
	expect(t, "former owner manages members", o.do("POST", w.pa+"/members", map[string]any{"displayName": "Y"}, nil), 403, httpx.CodeForbidden)

	// Self-leave of a non-owner.
	viewer := w.roles["viewer"]
	expect(t, "viewer leaves", viewer.do("DELETE", w.pa+"/members/"+s(viewer.memberID), nil, nil), 204, "")
	expect(t, "viewer after leaving", viewer.do("GET", w.pa, nil, nil), 404, httpx.CodeNotFound)
	expect(t, "viewer ledger after leaving", viewer.do("GET", w.pa+"/accounts", nil, nil), 404, httpx.CodeNotFound)
	proxy := w.roles["proxy"]
	expect(t, "proxy removes viewer", proxy.do("DELETE", w.pa+"/members/"+s(w.roles["child"].memberID), nil, nil), 403, httpx.CodeForbidden)

	// Audit rows for membership changes.
	var n int64
	if err := w.st.Pool.QueryRow(context.Background(), "SELECT count(*) FROM audit_log WHERE household_id = $1 AND action IN ('member.update', 'member.leave', 'member.create')", w.a).Scan(&n); err != nil || n < 5 {
		t.Fatalf("member audit rows: %d %v", n, err)
	}

	// Invites (new owner = the promoted adult).
	boss := adult
	r = boss.do("POST", w.pa+"/invites", map[string]any{"role": "proxy", "expiresInHours": 24, "maxUses": 3}, nil)
	expect(t, "create invite", r, 201, "")
	link, _ := r.body["link"].(string)
	if !strings.HasPrefix(link, "https://t.me/rozgor_test_bot?start=join_") || len(link) != len("https://t.me/rozgor_test_bot?start=join_")+32 ||
		num(r, "maxUses") != 3 || num(r, "usedCount") != 0 || r.body["memberId"] != nil || r.body["role"] != "proxy" {
		t.Fatalf("invite: %s", r.raw)
	}
	inv := num(r, "id")
	r = boss.do("POST", w.pa+"/invites", map[string]any{"role": "adult", "memberId": v, "maxUses": 5}, nil)
	if r.status != 201 || num(r, "maxUses") != 1 || num(r, "memberId") != v {
		t.Fatalf("takeover invite: %s", r.raw)
	}
	expect(t, "invite owner role", boss.do("POST", w.pa+"/invites", map[string]any{"role": "owner"}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "invite too long", boss.do("POST", w.pa+"/invites", map[string]any{"role": "adult", "expiresInHours": 169}, nil), 422, httpx.CodeValidationFailed)
	r = boss.do("GET", w.pa+"/invites", nil, nil)
	if items := r.body["items"].([]any); len(items) != 2 || strings.Contains(r.raw, "link") || strings.Contains(r.raw, "token") {
		t.Fatalf("list invites: %s", r.raw)
	}
	expect(t, "revoke", boss.do("DELETE", w.pa+"/invites/"+s(inv), nil, nil), 204, "")
	expect(t, "revoke again", boss.do("DELETE", w.pa+"/invites/"+s(inv), nil, nil), 204, "")
	if r = boss.do("GET", w.pa+"/invites", nil, nil); len(r.body["items"].([]any)) != 1 {
		t.Fatalf("revoked invite still listed: %s", r.raw)
	}

	// Household settings and /me.
	r = boss.do("PATCH", w.pa, map[string]any{"name": " Yangi nom ", "timezone": "Asia/Samarkand"}, nil)
	if r.status != 200 || r.body["name"] != "Yangi nom" || r.body["timezone"] != "Asia/Samarkand" || len(r.body["members"].([]any)) < 2 {
		t.Fatalf("patch household: %s", r.raw)
	}
	expect(t, "bad timezone", boss.do("PATCH", w.pa, map[string]any{"timezone": "Mars/Base"}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "empty patch", boss.do("PATCH", w.pa, map[string]any{}, nil), 422, httpx.CodeValidationFailed)
	r = boss.do("PATCH", "/api/v1/me", map[string]any{"defaultHouseholdId": w.a}, nil)
	if r.status != 200 || num(r, "defaultHouseholdId") != w.a {
		t.Fatalf("set default: %s", r.raw)
	}
	r = boss.do("GET", "/api/v1/me", nil, nil)
	if int64(r.body["user"].(map[string]any)["defaultHouseholdId"].(float64)) != w.a {
		t.Fatalf("me: %s", r.raw)
	}
	r = boss.do("PATCH", "/api/v1/me", map[string]any{"defaultHouseholdId": nil}, nil)
	if r.status != 200 || r.body["defaultHouseholdId"] != nil {
		t.Fatalf("clear default: %s", r.raw)
	}
	if r = boss.do("PATCH", "/api/v1/me", map[string]any{"locale": "uz"}, nil); r.status != 200 || r.body["defaultHouseholdId"] != nil {
		t.Fatalf("locale only keeps default: %s", r.raw)
	}
}

func TestInviteNeedsBot(t *testing.T) {
	srv, _, _ := newServer(t, devEnv, nil)
	o := signIn(t, srv, "Ota")
	r := o.do("POST", "/api/v1/households", map[string]any{"name": "Uy"}, nil)
	p := fmt.Sprintf("/api/v1/households/%d", num(r, "id"))
	expect(t, "invite without bot", o.do("POST", p+"/invites", map[string]any{"role": "adult"}, nil), 503, httpx.CodeTelegramNotConfigured)
	// Seeded on creation.
	if r := o.do("GET", p+"/categories", nil, nil); len(r.body["items"].([]any)) != 27 {
		t.Fatalf("seeded categories: %s", r.raw)
	}
	if r := o.do("GET", p+"/accounts", nil, nil); len(r.body["items"].([]any)) != 1 {
		t.Fatalf("seeded account: %s", r.raw)
	}
}

func TestLedgerAPIContract(t *testing.T) {
	w := newWorld(t)
	o := w.owner
	usd := o.do("POST", w.pa+"/accounts", map[string]any{"name": "Dollar", "type": "cash", "currency": "USD", "openingBalanceMinor": 10_000}, nil)
	expect(t, "usd", usd, 201, "")
	if num(usd, "balanceMinor") != 10_000 || usd.body["currency"] != "USD" || usd.body["archived"] != false {
		t.Fatalf("usd account: %s", usd.raw)
	}
	key := "11111111-2222-4333-8444-555555555555"
	body := map[string]any{"type": "expense", "amountMinor": 150_000, "accountId": w.cashA, "categoryId": w.foodA, "clientId": key, "note": "bozor"}
	r := o.do("POST", w.pa+"/transactions", body, nil)
	expect(t, "create", r, 201, "")
	first := num(r, "id")
	for _, k := range []string{"id", "type", "occurredAt", "amountMinor", "currency", "accountId", "toAccountId", "toAmountMinor", "toCurrency", "categoryId", "memberId", "note", "source", "createdBy", "createdAt", "updatedAt"} {
		if _, ok := r.body[k]; !ok {
			t.Fatalf("Transaction lacks %s: %s", k, r.raw)
		}
	}
	r = o.do("POST", w.pa+"/transactions", body, nil)
	if r.status != 200 || num(r, "id") != first {
		t.Fatalf("idempotent repeat: %d %s", r.status, r.raw)
	}
	edited := map[string]any{}
	for k, v := range body {
		edited[k] = v
	}
	edited["amountMinor"] = 160_000
	expect(t, "edited retry under the same clientId", o.do("POST", w.pa+"/transactions", edited, nil), 409, httpx.CodeConflict)
	// Another member's key does not collide with the owner's.
	r = w.roles["adult"].do("POST", w.pa+"/transactions", body, nil)
	if r.status != 201 || num(r, "id") == first {
		t.Fatalf("same clientId, another author: %d %s", r.status, r.raw)
	}
	expect(t, "adult deletes theirs", w.roles["adult"].do("DELETE", w.pa+"/transactions/"+strconv.FormatInt(num(r, "id"), 10), nil, nil), 204, "")
	// Moving the 150 000 soʻm expense to the dollar account needs the amount in dollars.
	path := w.pa + "/transactions/" + strconv.FormatInt(first, 10)
	expect(t, "move to USD without amount", o.do("PATCH", path, map[string]any{"accountId": num(usd, "id")}, nil), 422, httpx.CodeCurrencyMismatch)
	r = o.do("PATCH", path, map[string]any{"accountId": num(usd, "id"), "amountMinor": 1_200}, nil)
	if r.status != 200 || r.body["currency"] != "USD" || num(r, "amountMinor") != 1_200 {
		t.Fatalf("move to USD with amount: %s", r.raw)
	}
	expect(t, "move back", o.do("PATCH", path, map[string]any{"accountId": w.cashA, "amountMinor": 150_000}, nil), 200, "")
	expect(t, "fx without toAmount", o.do("POST", w.pa+"/transactions", map[string]any{"type": "transfer", "amountMinor": 1, "accountId": w.cashA, "toAccountId": num(usd, "id")}, nil), 422, httpx.CodeCurrencyMismatch)
	expect(t, "opening via transactions", o.do("POST", w.pa+"/transactions", map[string]any{"type": "opening", "amountMinor": 1, "accountId": w.cashA}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "float amount", o.do("POST", w.pa+"/transactions", `{"type":"expense","amountMinor":1.5,"accountId":1,"categoryId":1}`, nil), 400, httpx.CodeBadRequest)
	expect(t, "missing fields", o.do("POST", w.pa+"/transactions", map[string]any{"type": "expense"}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "unknown field", o.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 1, "accountId": w.cashA, "categoryId": w.foodA, "x": 1}, nil), 400, httpx.CodeBadRequest)
	acc := w.freshAccount()
	expect(t, "archive", o.do("PATCH", w.pa+"/accounts/"+strconv.FormatInt(acc, 10), map[string]any{"archived": true}, nil), 200, "")
	expectArchivedField(t, "archived", o.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 1, "accountId": acc, "categoryId": w.foodA}, nil), "accountId")

	r = o.do("POST", w.pa+"/accounts/"+strconv.FormatInt(w.cashA, 10)+"/adjust", map[string]any{"actualBalanceMinor": -150_000}, nil)
	if r.status != 200 || r.body["transaction"] != nil || int64(r.body["account"].(map[string]any)["balanceMinor"].(float64)) != -150_000 {
		t.Fatalf("adjust without difference: %s", r.raw)
	}
	r = o.do("POST", w.pa+"/accounts/"+strconv.FormatInt(w.cashA, 10)+"/adjust", map[string]any{"actualBalanceMinor": 0, "note": "sanadim"}, nil)
	if tx, _ := r.body["transaction"].(map[string]any); r.status != 200 || tx["type"] != "adjustment" || tx["amountMinor"].(float64) != 150_000 {
		t.Fatalf("adjust: %s", r.raw)
	}

	expect(t, "summary without range", o.do("GET", w.pa+"/summary", nil, nil), 422, httpx.CodeValidationFailed)
	expect(t, "bad limit", o.do("GET", w.pa+"/transactions?limit=0", nil, nil), 422, httpx.CodeValidationFailed)
	expect(t, "bad cursor", o.do("GET", w.pa+"/transactions?cursor=@@", nil, nil), 422, httpx.CodeValidationFailed)
	r = o.do("GET", w.pa+"/transactions?limit=1", nil, nil)
	if r.status != 200 || len(r.body["items"].([]any)) != 1 || r.body["nextCursor"] == nil {
		t.Fatalf("page: %s", r.raw)
	}
	r = o.do("GET", w.pa+"/transactions?limit=1&cursor="+r.body["nextCursor"].(string), nil, nil)
	expect(t, "next page", r, 200, "")
}
