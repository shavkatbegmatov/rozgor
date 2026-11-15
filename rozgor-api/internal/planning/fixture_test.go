package planning_test

import (
	"context"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Run(m, "planning")) }

var tgSeq atomic.Int64

func init() { tgSeq.Store(9_300_000) }

func scalar(t *testing.T, st *store.Store, sql string, args ...any) int64 {
	t.Helper()
	var v int64
	if err := st.Pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func exec(t *testing.T, st *store.Store, sql string, args ...any) {
	t.Helper()
	if _, err := st.Pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

var tashkent = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Tashkent")
	if err != nil {
		panic(err)
	}
	return loc
}()

// at is a wall-clock time in Asia/Tashkent.
func at(y int, m time.Month, d, hh, mm, ss int) time.Time {
	return time.Date(y, m, d, hh, mm, ss, 0, tashkent)
}

// fx is one household in Asia/Tashkent: its owner (and a viewer), the
// owner's UZS cash, a USD card, food with a child category, transport and
// salary. The ledger's clock is far ahead so any test date can be recorded;
// the planning clock is fx.now.
type fx struct {
	t                      *testing.T
	st                     *store.Store
	led                    *ledger.Service
	svc                    *planning.Service
	now                    time.Time
	hh                     int64
	ownerUser, owner       int64
	viewerUser, viewer     int64
	ownerTg                int64
	cash, card, cash2      int64
	food, bread, transport int64
	salary                 int64
}

func newFx(t *testing.T) *fx {
	t.Helper()
	st := testdb.Store(t)
	f := &fx{t: t, st: st, now: at(2026, 11, 15, 12, 0, 0)}
	f.led = &ledger.Service{Store: st, Now: func() time.Time { return time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC) }}
	f.svc = &planning.Service{Store: st, Ledger: f.led, Now: func() time.Time { return f.now }}
	f.ownerTg = tgSeq.Add(1)
	f.ownerUser = scalar(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'Ota') RETURNING id", f.ownerTg)
	f.viewerUser = scalar(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'Kuzatuvchi') RETURNING id", tgSeq.Add(1))
	f.hh = scalar(t, st, "INSERT INTO households (name, base_currency, timezone, created_by) VALUES ('Uy', 'UZS', 'Asia/Tashkent', $1) RETURNING id", f.ownerUser)
	f.owner = scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', 'Ota') RETURNING id", f.hh, f.ownerUser)
	f.viewer = scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'viewer', 'Kuzatuvchi') RETURNING id", f.hh, f.viewerUser)
	exec(t, st, "SELECT seed_household_defaults($1, $2)", f.hh, f.owner)
	exec(t, st, "SELECT seed_member_defaults($1, $2)", f.hh, f.owner)
	f.cash = scalar(t, st, "SELECT id FROM accounts WHERE household_id = $1 AND owner_member_id = $2", f.hh, f.owner)
	f.food = scalar(t, st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'food'", f.hh)
	f.transport = scalar(t, st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'transport'", f.hh)
	f.salary = scalar(t, st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'salary'", f.hh)
	ctx := context.Background()
	card, err := f.led.CreateAccount(ctx, f.ownerUser, f.hh, ledger.AccountCreate{Name: "Dollar karta", Type: "card", Currency: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	f.card = card.ID
	cash2, err := f.led.CreateAccount(ctx, f.ownerUser, f.hh, ledger.AccountCreate{Name: "Omonat", Type: "deposit"})
	if err != nil {
		t.Fatal(err)
	}
	f.cash2 = cash2.ID
	bread, err := f.led.CreateCategory(ctx, f.ownerUser, f.hh, ledger.CategoryCreate{Kind: "expense", Name: "Non", ParentID: &f.food})
	if err != nil {
		t.Fatal(err)
	}
	f.bread = bread.ID
	return f
}

func (f *fx) tx(in ledger.NewTransaction, when time.Time) ledger.Transaction {
	f.t.Helper()
	in.OccurredAt = &when
	tr, _, err := f.led.CreateTransaction(context.Background(), f.ownerUser, f.hh, in)
	if err != nil {
		f.t.Fatalf("transaction %+v: %v", in, err)
	}
	return tr
}

func (f *fx) expense(amount, account, category int64, when time.Time) ledger.Transaction {
	return f.tx(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: amount, AccountID: account, CategoryID: category}, when)
}

func (f *fx) income(amount, account, category int64, when time.Time) ledger.Transaction {
	return f.tx(ledger.NewTransaction{Type: ledger.TypeIncome, AmountMinor: amount, AccountID: account, CategoryID: category}, when)
}

func (f *fx) transfer(amount, from, to int64, when time.Time) ledger.Transaction {
	return f.tx(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: amount, AccountID: from, ToAccountID: to}, when)
}

// shopDebt opens a borrowed debt with a shop (no money moves) and returns it.
func (f *fx) shopDebt() int64 {
	f.t.Helper()
	d, err := f.led.CreateDebt(context.Background(), f.ownerUser, f.hh, ledger.DebtCreate{
		Direction: ledger.DebtBorrowed, Counterparty: &ledger.CounterpartyInput{Name: ptr("Doʻkon"), Kind: ptr("shop")}, Title: "Nasiya",
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return d.ID
}

func ptr[T any](v T) *T { return &v }

func itoa(v int64) string { return strconv.FormatInt(v, 10) }
