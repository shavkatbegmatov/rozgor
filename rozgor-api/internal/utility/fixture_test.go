package utility_test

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
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

func TestMain(m *testing.M) { os.Exit(testdb.Run(m, "utility")) }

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

// fx is a household (Asia/Tashkent, UZS) with a real member of every role
// that can read the ledger, a shared clock, and the two services.
type fx struct {
	t    *testing.T
	st   *store.Store
	ctx  context.Context
	now  time.Time
	svc  *utility.Service
	led  *ledger.Service
	hh   int64
	cash int64 // the owner's cash account
	food int64 // an expense category
	util int64 // «Kommunal toʻlovlar»
	sal  int64 // an income category
	// user ids and member ids per role
	user, member map[string]int64
	property     int64
}

func newFx(t *testing.T) *fx {
	t.Helper()
	st := testdb.Store(t)
	f := &fx{t: t, st: st, ctx: context.Background(), user: map[string]int64{}, member: map[string]int64{}}
	// 2026-11-15 10:00 in Tashkent.
	f.now = time.Date(2026, 11, 15, 5, 0, 0, 0, time.UTC)
	clock := func() time.Time { return f.now }
	f.svc = &utility.Service{Store: st, Now: clock, BotEnabled: func() bool { return true }}
	f.led = &ledger.Service{Store: st, Now: clock}
	for _, role := range []string{"owner", "adult", "proxy", "viewer", "child"} {
		f.user[role] = scalar(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, $2) RETURNING id", tgSeq.Add(1), role)
	}
	f.hh = scalar(t, st, "INSERT INTO households (name, base_currency, timezone, created_by) VALUES ('Uy', 'UZS', 'Asia/Tashkent', $1) RETURNING id", f.user["owner"])
	for _, role := range []string{"owner", "adult", "proxy", "viewer"} {
		f.member[role] = scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, $3, $3) RETURNING id", f.hh, f.user[role], role)
	}
	// A child is only ever virtual; a real user with the child role still must get nothing.
	f.member["child"] = scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'child', 'child') RETURNING id", f.hh, f.user["child"])
	exec(t, st, "SELECT seed_household_defaults($1, $2)", f.hh, f.member["owner"])
	f.cash = scalar(t, st, "SELECT id FROM accounts WHERE household_id = $1 AND owner_member_id = $2", f.hh, f.member["owner"])
	f.food = scalar(t, st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'food'", f.hh)
	f.util = scalar(t, st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'utilities'", f.hh)
	f.sal = scalar(t, st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'salary'", f.hh)
	p, err := f.svc.CreateProperty(f.ctx, f.user["owner"], f.hh, utility.PropertyInput{Name: ptr("Uy")})
	if err != nil {
		t.Fatal(err)
	}
	f.property = p.ID
	return f
}

func ptr[T any](v T) *T { return &v }

func opt[T any](v T) httpx.Optional[T] { return httpx.Optional[T]{Set: true, Value: v} }

func null[T any]() httpx.Optional[T] { return httpx.Optional[T]{Set: true, Null: true} }

func qty(s string) *meter.Quantity {
	v, ok := meter.ParseQuantity(s)
	if !ok {
		panic(s)
	}
	return &v
}

func date(s string) *utility.Date {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return &utility.Date{Time: d}
}

func tier(upTo string, price int64) meter.Tier {
	t := meter.Tier{PriceMinor: price}
	if upTo != "" {
		t.UpTo = qty(upTo)
	}
	return t
}

// meterService creates an electricity service with a two-tier tariff.
func (f *fx) meterService(in utility.ServiceInput) utility.UtilityService {
	f.t.Helper()
	if in.PropertyID == nil {
		in.PropertyID = &f.property
	}
	if in.Kind == nil {
		in.Kind = ptr("electricity")
	}
	if in.Unit == nil {
		in.Unit = ptr("kwh")
	}
	if !in.Tariff.Set {
		in.Tariff = opt(meter.Tariff{tier("200", 45_000), tier("", 90_000)})
	}
	s, err := f.svc.CreateService(f.ctx, f.user["owner"], f.hh, in)
	if err != nil {
		f.t.Fatal(err)
	}
	return s
}

func (f *fx) reading(service int64, on, value string, reset bool) utility.MeterReading {
	f.t.Helper()
	r, err := f.svc.CreateReading(f.ctx, f.user["owner"], f.hh, service, utility.ReadingInput{ReadingOn: date(on), Value: qty(value), Reset: &reset})
	if err != nil {
		f.t.Fatalf("reading %s %s: %v", on, value, err)
	}
	return r
}

// pay records an expense linked to a service at an instant.
func (f *fx) pay(service, amount int64, at time.Time, account int64) ledger.Transaction {
	f.t.Helper()
	tx, _, err := f.led.CreateTransaction(f.ctx, f.user["owner"], f.hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: amount, AccountID: account, CategoryID: f.util,
		OccurredAt: &at, UtilityServiceID: service,
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return tx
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

func ledgerAccount(name, currency string) ledger.AccountCreate {
	return ledger.AccountCreate{Name: name, Type: "cash", Currency: currency}
}
