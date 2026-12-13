package shopping_test

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/shopping"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Run(m, "shopping")) }

var tgSeq atomic.Int64

func init() { tgSeq.Store(9_950_000) }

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

// fx is a household (UZS) with a real member of every role, an outsider
// household with an item and an account of its own, and one clock for the
// list and the ledger (it starts at the database's time and moves by hand).
type fx struct {
	t   *testing.T
	st  *store.Store
	ctx context.Context
	svc *shopping.Service
	led *ledger.Service
	now time.Time
	hh  int64
	// user ids and member ids per role: owner, adult, proxy, viewer, child
	user, member map[string]int64
	cash, card   int64 // UZS: the owner's cash, a shared card
	food, cafe   int64 // expense categories
	salary       int64 // an income category
	otherHH      int64
	otherUser    int64
	otherCash    int64
	otherItem    int64
}

func newFx(t *testing.T) *fx {
	t.Helper()
	st := testdb.Store(t)
	f := &fx{t: t, st: st, ctx: context.Background(), user: map[string]int64{}, member: map[string]int64{}}
	f.now = testdb.Now(t, st).Truncate(time.Microsecond)
	clock := func() time.Time { return f.now }
	f.led = &ledger.Service{Store: st, Now: clock}
	f.svc = &shopping.Service{Store: st, Ledger: f.led, Now: clock}
	roles := []string{"owner", "adult", "proxy", "viewer", "child"}
	for _, role := range roles {
		f.user[role] = scalar(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, $2) RETURNING id", tgSeq.Add(1), role)
	}
	f.hh = scalar(t, st, "INSERT INTO households (name, base_currency, timezone, created_by) VALUES ('Uy', 'UZS', 'Asia/Tashkent', $1) RETURNING id", f.user["owner"])
	for _, role := range roles {
		f.member[role] = scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, $3, $3) RETURNING id",
			f.hh, f.user[role], role)
	}
	exec(t, st, "SELECT seed_household_defaults($1, $2)", f.hh, f.member["owner"])
	f.cash = scalar(t, st, "SELECT id FROM accounts WHERE household_id = $1 AND owner_member_id = $2", f.hh, f.member["owner"])
	f.card = f.account("Humo", "card")
	f.food = scalar(t, st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'food'", f.hh)
	f.cafe = f.category("expense", "T-kafe")
	f.salary = f.category("income", "T-oylik")

	f.otherUser = scalar(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'Begona') RETURNING id", tgSeq.Add(1))
	f.otherHH = scalar(t, st, "INSERT INTO households (name, base_currency, timezone, created_by) VALUES ('B', 'UZS', 'Asia/Tashkent', $1) RETURNING id", f.otherUser)
	om := scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', 'Begona') RETURNING id", f.otherHH, f.otherUser)
	exec(t, st, "SELECT seed_household_defaults($1, $2)", f.otherHH, om)
	f.otherCash = scalar(t, st, "SELECT id FROM accounts WHERE household_id = $1", f.otherHH)
	items, err := f.svc.Add(f.ctx, f.otherUser, f.otherHH, []string{"Begona non"})
	if err != nil {
		t.Fatalf("the outsider's item: %v", err)
	}
	f.otherItem = items[0].ID
	return f
}

func (f *fx) account(name, typ string) int64 {
	f.t.Helper()
	a, err := f.led.CreateAccount(f.ctx, f.user["owner"], f.hh, ledger.AccountCreate{Name: name, Type: typ})
	if err != nil {
		f.t.Fatal(err)
	}
	return a.ID
}

func (f *fx) category(kind, name string) int64 {
	f.t.Helper()
	c, err := f.led.CreateCategory(f.ctx, f.user["owner"], f.hh, ledger.CategoryCreate{Kind: kind, Name: name})
	if err != nil {
		f.t.Fatal(err)
	}
	return c.ID
}

// tick moves the clock on by d.
func (f *fx) tick(d time.Duration) { f.now = f.now.Add(d) }

// add adds titles as role and must succeed.
func (f *fx) add(role string, titles ...string) []shopping.Item {
	f.t.Helper()
	out, err := f.svc.Add(f.ctx, f.user[role], f.hh, titles)
	if err != nil {
		f.t.Fatalf("add %q: %v", titles, err)
	}
	return out
}

// ids are the ids of items.
func ids(items ...shopping.Item) []int64 {
	out := make([]int64, len(items))
	for i, it := range items {
		out[i] = it.ID
	}
	return out
}

// buy marks the item bought as role and must succeed.
func (f *fx) buy(role string, id int64) shopping.Item {
	f.t.Helper()
	it, err := f.svc.Update(f.ctx, f.user[role], f.hh, id, shopping.Patch{Bought: ptr(true)})
	if err != nil {
		f.t.Fatalf("buy %d: %v", id, err)
	}
	return it
}

func (f *fx) list(role string) shopping.List {
	f.t.Helper()
	l, err := f.svc.List(f.ctx, f.user[role], f.hh)
	if err != nil {
		f.t.Fatalf("list as %s: %v", role, err)
	}
	return l
}

// titles are the titles of the list's items, in its order.
func (f *fx) titles() []string {
	f.t.Helper()
	var out []string
	for _, it := range f.list("owner").Items {
		out = append(out, it.Title)
	}
	return out
}

// recordIn is a record of ids on the cash account, food, with a fresh key.
func (f *fx) recordIn(amount int64, ids ...int64) shopping.RecordInput {
	return shopping.RecordInput{ItemIDs: ids, AmountMinor: amount, AccountID: f.cash, CategoryID: f.food, ClientID: uuid()}
}

// record records as role and must succeed with a new expense.
func (f *fx) record(role string, in shopping.RecordInput) ledger.Transaction {
	f.t.Helper()
	tx, created, err := f.svc.Record(f.ctx, f.user[role], f.hh, in)
	if err != nil || !created {
		f.t.Fatalf("record: %v (created %v)", err, created)
	}
	return tx
}

// done inserts an item of the household done at at (bought and done by the
// owner, no transaction), as the scheduler and the suggestions meet it.
func (f *fx) done(title string, at time.Time) int64 {
	f.t.Helper()
	return scalar(f.t, f.st, `INSERT INTO shopping_items (household_id, title, title_key, added_by, created_at, bought_by, bought_at, done_by, done_at)
		VALUES ($1, $2, $3, $4, $5, $4, $5, $4, $5) RETURNING id`, f.hh, title, shopping.Key(title), f.member["owner"], at)
}

type itemRow struct {
	boughtBy, doneBy, transactionID *int64
	boughtAt, doneAt                *time.Time
}

// row reads an item's marks (also a done one).
func (f *fx) row(id int64) itemRow {
	f.t.Helper()
	var r itemRow
	if err := f.st.Pool.QueryRow(f.ctx, `SELECT bought_by, bought_at, done_by, done_at, transaction_id FROM shopping_items WHERE id = $1`, id).
		Scan(&r.boughtBy, &r.boughtAt, &r.doneBy, &r.doneAt, &r.transactionID); err != nil {
		f.t.Fatalf("item %d: %v", id, err)
	}
	return r
}

// expenses counts the household's transactions (the opening ones aside).
func (f *fx) expenses() int64 {
	f.t.Helper()
	return scalar(f.t, f.st, "SELECT count(*) FROM transactions WHERE household_id = $1 AND type = 'expense'", f.hh)
}

func (f *fx) items() int64 {
	f.t.Helper()
	return scalar(f.t, f.st, "SELECT count(*) FROM shopping_items WHERE household_id = $1", f.hh)
}

func ptr[T any](v T) *T { return &v }

func uuid() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// field asserts err is a validation error with reason on name.
func field(t *testing.T, what string, err error, name, reason string) {
	t.Helper()
	var ve *access.ValidationError
	if !errors.As(err, &ve) || ve.Fields[name] != reason {
		t.Fatalf("%s: %v, want %s: %s", what, err, name, reason)
	}
}

func is(t *testing.T, what string, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("%s: %v, want %v", what, err, target)
	}
}

// changed asserts err is items_changed naming want.
func changed(t *testing.T, what string, err error, want ...int64) {
	t.Helper()
	var ic *access.ItemsChangedError
	if !errors.As(err, &ic) || !slices.Equal(ic.ItemIDs, want) {
		t.Fatalf("%s: %v, want items_changed %v", what, err, want)
	}
}
