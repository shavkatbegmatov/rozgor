package pocket_test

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
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/pocket"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

func TestMain(m *testing.M) { os.Exit(testdb.Run(m, "pocket")) }

var tgSeq atomic.Int64

func init() { tgSeq.Store(9_700_000) }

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

// fx is a household (Asia/Tashkent, UZS) with a real member of every role, a
// real child "Bola" and a virtual child "Kichik" with their wallets, and an
// outsider household; the clock is shared and movable.
type fx struct {
	t   *testing.T
	st  *store.Store
	ctx context.Context
	now time.Time
	svc *pocket.Service
	led *ledger.Service
	hh  int64
	// user ids and member ids per role ("owner", "adult", "proxy", "viewer",
	// "child" — the real child Bola)
	user, member map[string]int64
	virtual      int64 // the virtual child Kichik
	cash         int64 // the owner's cash
	card         int64 // a shared card with money on it
	usd          int64 // a shared USD account
	adultCash    int64 // the adult's personal cash
	kidCash      int64 // Bola's wallet
	kidUSD       int64 // Bola's USD wallet
	virtualCash  int64 // Kichik's wallet
	otherHH      int64
	otherUser    int64
	otherCash    int64
}

// 2026-11-18 (a Wednesday) 10:00 in Tashkent.
var wednesday = time.Date(2026, 11, 18, 5, 0, 0, 0, time.UTC)

func newFx(t *testing.T) *fx {
	t.Helper()
	st := testdb.Store(t)
	f := &fx{t: t, st: st, ctx: context.Background(), now: wednesday, user: map[string]int64{}, member: map[string]int64{}}
	clock := func() time.Time { return f.now }
	f.led = &ledger.Service{Store: st, Now: clock}
	f.svc = &pocket.Service{Store: st, Ledger: f.led, Now: clock}
	for _, role := range []string{"owner", "adult", "proxy", "viewer", "child"} {
		f.user[role] = scalar(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, $2) RETURNING id", tgSeq.Add(1), role)
	}
	f.hh = scalar(t, st, "INSERT INTO households (name, base_currency, timezone, created_by) VALUES ('Uy', 'UZS', 'Asia/Tashkent', $1) RETURNING id", f.user["owner"])
	for _, role := range []string{"owner", "adult", "proxy", "viewer", "child"} {
		name := role
		if role == "child" {
			name = "Bola"
		}
		f.member[role] = scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, $3, $4) RETURNING id",
			f.hh, f.user[role], role, name)
	}
	f.virtual = scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, NULL, 'child', 'Kichik') RETURNING id", f.hh)
	exec(t, st, "SELECT seed_household_defaults($1, $2)", f.hh, f.member["owner"])
	for _, m := range []int64{f.member["adult"], f.member["child"], f.virtual} {
		exec(t, st, "SELECT seed_member_defaults($1, $2)", f.hh, m)
	}
	owned := func(m int64) int64 {
		return scalar(t, st, "SELECT id FROM accounts WHERE household_id = $1 AND owner_member_id = $2", f.hh, m)
	}
	f.cash, f.adultCash, f.kidCash, f.virtualCash = owned(f.member["owner"]), owned(f.member["adult"]), owned(f.member["child"]), owned(f.virtual)
	f.card = f.account(ledger.AccountCreate{Name: "Humo", Type: "card", OpeningBalanceMinor: 10_000_000})
	f.usd = f.account(ledger.AccountCreate{Name: "Dollar", Type: "cash", Currency: "USD", OpeningBalanceMinor: 100_00})
	f.kidUSD = f.account(ledger.AccountCreate{Name: "Bola dollari", Type: "cash", Currency: "USD", OwnerMemberID: ptr(f.member["child"])})

	f.otherUser = scalar(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'Begona') RETURNING id", tgSeq.Add(1))
	f.otherHH = scalar(t, st, "INSERT INTO households (name, base_currency, timezone, created_by) VALUES ('B', 'UZS', 'Asia/Tashkent', $1) RETURNING id", f.otherUser)
	om := scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', 'Begona') RETURNING id", f.otherHH, f.otherUser)
	exec(t, st, "SELECT seed_household_defaults($1, $2)", f.otherHH, om)
	f.otherCash = scalar(t, st, "SELECT id FROM accounts WHERE household_id = $1", f.otherHH)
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

func ptr[T any](v T) *T { return &v }

func ledgerCard(name string, owner int64) ledger.AccountCreate {
	return ledger.AccountCreate{Name: name, Type: "card", OwnerMemberID: &owner}
}

func opt[T any](v T) httpx.Optional[T] { return httpx.Optional[T]{Set: true, Value: v} }

func null[T any]() httpx.Optional[T] { return httpx.Optional[T]{Set: true, Null: true} }

func day(s string) time.Time {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return d
}

func date(s string) *utility.Date { return &utility.Date{Time: day(s)} }

// weekly is a create input: 50 000 soʻm from the card to Bola, weekly on wd.
func (f *fx) weekly(wd int32) pocket.Input {
	return pocket.Input{AccountID: &f.card, ToAccountID: &f.kidCash, AmountMinor: ptr(int64(5_000_000)),
		Frequency: ptr("weekly"), Weekday: opt(wd)}
}

func (f *fx) monthly(d int32) pocket.Input {
	return pocket.Input{AccountID: &f.card, ToAccountID: &f.kidCash, AmountMinor: ptr(int64(20_000_000)),
		Frequency: ptr("monthly"), DayOfMonth: opt(d)}
}

func (f *fx) create(in pocket.Input) pocket.Rule {
	f.t.Helper()
	r, err := f.svc.Create(f.ctx, f.user["owner"], f.hh, in)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func (f *fx) get(id int64) pocket.Rule {
	f.t.Helper()
	r, err := f.svc.Get(f.ctx, f.user["owner"], f.hh, id)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func (f *fx) pay(id int64, due string) pocket.Payment {
	f.t.Helper()
	p, err := f.svc.Pay(f.ctx, f.user["owner"], f.hh, id, day(due), ledger.SourceApp)
	if err != nil {
		f.t.Fatalf("pay %s: %v", due, err)
	}
	return p
}

// transfers counts the household's transfers into account to.
func (f *fx) transfers(to int64) int64 {
	f.t.Helper()
	return scalar(f.t, f.st, "SELECT count(*) FROM transactions WHERE household_id = $1 AND type = 'transfer' AND to_account_id = $2", f.hh, to)
}

func (f *fx) notices(kind string) int64 {
	f.t.Helper()
	return scalar(f.t, f.st, "SELECT count(*) FROM notifications WHERE household_id = $1 AND kind = $2", f.hh, kind)
}

// field asserts err is a validation error with reason on field.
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

// conflict asserts err is a 409 with reason.
func conflict(t *testing.T, what string, err error, reason string) {
	t.Helper()
	var ce *access.ConflictError
	if !errors.As(err, &ce) || ce.Reason != reason {
		t.Fatalf("%s: %v, want conflict %s", what, err, reason)
	}
}

// must is the payment of a call that must succeed.
func (f *fx) must(p pocket.Payment, err error) pocket.Payment {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
	return p
}
