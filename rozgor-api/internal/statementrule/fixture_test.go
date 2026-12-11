package statementrule_test

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/statementrule"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Run(m, "statementrule")) }

var tgSeq atomic.Int64

func init() { tgSeq.Store(9_900_000) }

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

// fx is a household (UZS) with a real member of every role and an outsider
// household with a rule of its own.
type fx struct {
	t   *testing.T
	st  *store.Store
	ctx context.Context
	svc *statementrule.Service
	led *ledger.Service
	hh  int64
	// user ids and member ids per role: owner, adult, proxy, viewer, child
	user, member map[string]int64
	cash, card   int64 // UZS: the owner's cash, a shared card
	usd          int64 // a shared USD account
	food, cafe   int64 // expense categories
	salary       int64 // an income category
	secret       int64 // the household's "Sirli xarajat" system category
	otherHH      int64
	otherUser    int64
	otherCash    int64
	otherCat     int64
	otherRule    int64
}

func newFx(t *testing.T) *fx {
	t.Helper()
	st := testdb.Store(t)
	f := &fx{t: t, st: st, ctx: context.Background(), user: map[string]int64{}, member: map[string]int64{}}
	f.led = &ledger.Service{Store: st}
	f.svc = &statementrule.Service{Store: st}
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
	f.card = f.account(ledger.AccountCreate{Name: "Humo", Type: "card"})
	f.usd = f.account(ledger.AccountCreate{Name: "Dollar", Type: "cash", Currency: "USD"})
	f.food = f.category("expense", "T-bozor")
	f.cafe = f.category("expense", "T-kafe")
	f.salary = f.category("income", "T-oylik")
	f.secret = scalar(t, st, `INSERT INTO categories (household_id, kind, name, icon, system_key, sort_order, archived_at)
		VALUES ($1, 'expense', 'Sirli xarajat', 'lock', 'secret', 0, now()) RETURNING id`, f.hh)

	f.otherUser = scalar(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'Begona') RETURNING id", tgSeq.Add(1))
	f.otherHH = scalar(t, st, "INSERT INTO households (name, base_currency, timezone, created_by) VALUES ('B', 'UZS', 'Asia/Tashkent', $1) RETURNING id", f.otherUser)
	om := scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', 'Begona') RETURNING id", f.otherHH, f.otherUser)
	exec(t, st, "SELECT seed_household_defaults($1, $2)", f.otherHH, om)
	f.otherCash = scalar(t, st, "SELECT id FROM accounts WHERE household_id = $1", f.otherHH)
	f.otherCat = scalar(t, st, "SELECT id FROM categories WHERE household_id = $1 AND kind = 'expense' ORDER BY id LIMIT 1", f.otherHH)
	other, created, err := f.svc.Save(f.ctx, f.otherUser, f.otherHH, statementrule.Input{
		Kind: ptr("expense"), Match: ptr("exact"), Text: ptr("Korzinka"), CategoryID: &f.otherCat})
	if err != nil || !created {
		t.Fatalf("the outsider's rule: %v (created %v)", err, created)
	}
	f.otherRule = other.ID
	return f
}

func (f *fx) account(in ledger.AccountCreate) int64 {
	f.t.Helper()
	a, err := f.led.CreateAccount(f.ctx, f.user["owner"], f.hh, in)
	if err != nil {
		f.t.Fatal(err)
	}
	return a.ID
}

// cardIn is an account input: a shared card in currency.
func cardIn(name, currency string) ledger.AccountCreate {
	return ledger.AccountCreate{Name: name, Type: "card", Currency: currency}
}

func (f *fx) category(kind, name string) int64 {
	f.t.Helper()
	c, err := f.led.CreateCategory(f.ctx, f.user["owner"], f.hh, ledger.CategoryCreate{Kind: kind, Name: name})
	if err != nil {
		f.t.Fatal(err)
	}
	return c.ID
}

func (f *fx) archiveAccount(id int64) {
	f.t.Helper()
	if _, err := f.led.UpdateAccount(f.ctx, f.user["owner"], f.hh, id, ledger.AccountPatch{Archived: ptr(true)}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fx) archiveCategory(id int64) {
	f.t.Helper()
	if _, err := f.led.UpdateCategory(f.ctx, f.user["owner"], f.hh, id, ledger.CategoryPatch{Archived: ptr(true)}); err != nil {
		f.t.Fatal(err)
	}
}

// toCategory is a save input: kind rows with match/text in the statement of
// account (nil: any) become category cat.
func toCategory(kind, match, text string, account *int64, cat int64) statementrule.Input {
	return statementrule.Input{Kind: &kind, Match: &match, Text: &text, AccountID: account, CategoryID: &cat}
}

// toAccount is a save input: a transfer between account and to.
func toAccount(kind, match, text string, account, to int64) statementrule.Input {
	return statementrule.Input{Kind: &kind, Match: &match, Text: &text, AccountID: &account, TransferAccountID: &to}
}

// save saves as the owner and must succeed.
func (f *fx) save(in statementrule.Input) (statementrule.Rule, bool) {
	f.t.Helper()
	r, created, err := f.svc.Save(f.ctx, f.user["owner"], f.hh, in)
	if err != nil {
		f.t.Fatalf("save: %v", err)
	}
	return r, created
}

// update updates as the owner and must succeed.
func (f *fx) update(id int64, p statementrule.Patch) statementrule.Rule {
	f.t.Helper()
	r, err := f.svc.Update(f.ctx, f.user["owner"], f.hh, id, p)
	if err != nil {
		f.t.Fatalf("update: %v", err)
	}
	return r
}

func (f *fx) list() []statementrule.Rule {
	f.t.Helper()
	out, err := f.svc.List(f.ctx, f.user["owner"], f.hh)
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

// rules counts the household's rows.
func (f *fx) rules() int64 {
	f.t.Helper()
	return scalar(f.t, f.st, "SELECT count(*) FROM statement_rules WHERE household_id = $1", f.hh)
}

func (f *fx) audits(action string) int64 {
	f.t.Helper()
	return scalar(f.t, f.st, "SELECT count(*) FROM audit_log WHERE household_id = $1 AND action = $2", f.hh, action)
}

func ptr[T any](v T) *T { return &v }

func opt[T any](v T) httpx.Optional[T] { return httpx.Optional[T]{Set: true, Value: v} }

func null[T any]() httpx.Optional[T] { return httpx.Optional[T]{Set: true, Null: true} }

// field asserts err is a validation error with reason on field.
func field(t *testing.T, what string, err error, name, reason string) {
	t.Helper()
	var ve *access.ValidationError
	if !errors.As(err, &ve) || ve.Fields[name] != reason {
		t.Fatalf("%s: %v, want %s: %s", what, err, name, reason)
	}
}

// archived asserts err is 422 archived on field.
func archived(t *testing.T, what string, err error, name string) {
	t.Helper()
	var ae *access.ArchivedError
	if !errors.As(err, &ae) || ae.Field != name {
		t.Fatalf("%s: %v, want archived %s", what, err, name)
	}
}

func is(t *testing.T, what string, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("%s: %v, want %v", what, err, target)
	}
}

// pgCode is the SQLSTATE of err, "" when it is not a database error.
func pgCode(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	return ""
}

func id(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}
