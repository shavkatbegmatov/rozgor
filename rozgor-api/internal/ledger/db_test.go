package ledger_test

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Run(m, "ledger")) }

var tgSeq atomic.Int64

func init() { tgSeq.Store(7_000_000) }

// fx is one household with its owner and the seeded defaults.
type fx struct {
	t      *testing.T
	st     *store.Store
	svc    *ledger.Service
	user   int64 // owner's user id
	hh     int64
	member int64 // owner's member id
	cash   int64 // the seeded "Naqd pul" account (base currency)
	cats   map[string]int64
}

func scalar(t *testing.T, st *store.Store, sql string, args ...any) int64 {
	t.Helper()
	var v int64
	if err := st.Pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func newUser(t *testing.T, st *store.Store) int64 {
	return scalar(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'U') RETURNING id", tgSeq.Add(1))
}

// newFixture creates a user owning a fresh household (base currency cur),
// seeded exactly as household creation does.
func newFixture(t *testing.T, cur string) *fx {
	t.Helper()
	st := testdb.Store(t)
	f := &fx{t: t, st: st, svc: &ledger.Service{Store: st}, cats: map[string]int64{}}
	f.user = newUser(t, st)
	f.hh = scalar(t, st, "INSERT INTO households (name, base_currency, created_by) VALUES ('Uy', $1, $2) RETURNING id", cur, f.user)
	f.member = scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', 'Ega') RETURNING id", f.hh, f.user)
	if _, err := st.Pool.Exec(context.Background(), "SELECT seed_household_defaults($1, $2)", f.hh, f.member); err != nil {
		t.Fatal(err)
	}
	f.cash = scalar(t, st, "SELECT id FROM accounts WHERE household_id = $1 AND owner_member_id = $2", f.hh, f.member)
	rows, err := st.Pool.Query(context.Background(), "SELECT system_key, id FROM categories WHERE household_id = $1", f.hh)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var k string
		var id int64
		if err := rows.Scan(&k, &id); err != nil {
			t.Fatal(err)
		}
		f.cats[k] = id
	}
	return f
}

// addMember adds a member with role; user 0 means a virtual member.
func (f *fx) addMember(user int64, role string) int64 {
	var u any
	if user != 0 {
		u = user
	}
	return scalar(f.t, f.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, $3, 'M') RETURNING id", f.hh, u, role)
}

func (f *fx) account(name, typ, cur string, opening int64) ledger.Account {
	f.t.Helper()
	a, err := f.svc.CreateAccount(context.Background(), f.user, f.hh, ledger.AccountCreate{Name: name, Type: typ, Currency: cur, OpeningBalanceMinor: opening})
	if err != nil {
		f.t.Fatalf("create account %s: %v", name, err)
	}
	return a
}

func (f *fx) create(in ledger.NewTransaction) ledger.Transaction {
	f.t.Helper()
	tr, created, err := f.svc.CreateTransaction(context.Background(), f.user, f.hh, in)
	if err != nil || !created {
		f.t.Fatalf("create %+v: created=%v err=%v", in, created, err)
	}
	return tr
}

func (f *fx) update(id int64, p ledger.TransactionPatch) ledger.Transaction {
	f.t.Helper()
	tr, err := f.svc.UpdateTransaction(context.Background(), f.user, f.hh, id, p)
	if err != nil {
		f.t.Fatalf("update %d %+v: %v", id, p, err)
	}
	return tr
}

func (f *fx) balances() map[int64]int64 {
	f.t.Helper()
	as, err := f.svc.ListAccounts(context.Background(), f.user, f.hh, true)
	if err != nil {
		f.t.Fatal(err)
	}
	out := map[int64]int64{}
	for _, a := range as {
		out[a.ID] = a.BalanceMinor
	}
	return out
}

func (f *fx) expectBalances(what string, want map[int64]int64) {
	f.t.Helper()
	got := f.balances()
	for id, w := range want {
		if got[id] != w {
			f.t.Fatalf("%s: account %d balance %d, want %d (all: %v)", what, id, got[id], w, got)
		}
	}
	f.checkInvariants(what)
}

// checkInvariants re-verifies the ledger rules over the whole database.
func (f *fx) checkInvariants(what string) {
	f.t.Helper()
	if n := scalar(f.t, f.st, `SELECT count(*) FROM (SELECT transaction_id, currency FROM postings
		GROUP BY 1, 2 HAVING SUM(amount_minor) <> 0) x`); n != 0 {
		f.t.Fatalf("%s: %d unbalanced (transaction, currency) groups", what, n)
	}
	if n := scalar(f.t, f.st, `SELECT count(*) FROM transactions t WHERE NOT EXISTS (SELECT 1 FROM postings p WHERE p.transaction_id = t.id)`); n != 0 {
		f.t.Fatalf("%s: %d transactions without postings", what, n)
	}
}

func i64(v int64) *int64 { return &v }

func isValidation(err error, field string) bool {
	var ve *access.ValidationError
	if !errors.As(err, &ve) {
		return false
	}
	_, ok := ve.Fields[field]
	return ok
}

func at(s string) *time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return &t
}

func nowPlus(hours int) time.Time { return time.Now().Add(time.Duration(hours) * time.Hour) }

func optional[T any](v T) httpx.Optional[T] { return httpx.Optional[T]{Set: true, Value: v} }

func null[T any]() httpx.Optional[T] { return httpx.Optional[T]{Set: true, Null: true} }
