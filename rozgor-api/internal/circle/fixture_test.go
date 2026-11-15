package circle

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Run(m, "circle")) }

var tgSeq atomic.Int64

func init() { tgSeq.Store(7_700_000) }

func q(t testing.TB, st *store.Store, sql string, args ...any) int64 {
	t.Helper()
	var id int64
	if err := st.Pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func newUser(t testing.TB, st *store.Store, name string) int64 {
	return q(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, $2) RETURNING id", tgSeq.Add(1), name)
}

// newHousehold creates a household (with its default accounts and
// categories) owned by owner, whose display name there is "Ega".
func newHousehold(t testing.TB, st *store.Store, owner int64, name string) int64 {
	h := q(t, st, "INSERT INTO households (name, created_by) VALUES ($1, $2) RETURNING id", name, owner)
	m := q(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', 'Ega') RETURNING id",
		h, owner)
	q(t, st, "SELECT 1 FROM (SELECT seed_household_defaults($1, $2)) s", h, m)
	return h
}

func addMember(t testing.TB, st *store.Store, household, user int64, role, name string) int64 {
	return q(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, $3, $4) RETURNING id",
		household, user, role, name)
}

func cashOf(t testing.TB, st *store.Store, household int64) int64 {
	return q(t, st, "SELECT id FROM accounts WHERE household_id = $1 ORDER BY id LIMIT 1", household)
}

func categoryOf(t testing.TB, st *store.Store, household int64, key string) int64 {
	return q(t, st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = $2", household, key)
}

func count(t testing.TB, st *store.Store, sql string, args ...any) int64 {
	return q(t, st, sql, args...)
}

// fam is a set of households with their owners.
type fam struct {
	t     *testing.T
	st    *store.Store
	svc   *Service
	owner map[string]int64 // label → owner user id
	hh    map[string]int64 // label → household id
	admin map[int64]string // circle → the label that opened it
	now   time.Time
}

func newFam(t *testing.T, labels ...string) *fam {
	st := testdb.Store(t)
	f := &fam{t: t, st: st, owner: map[string]int64{}, hh: map[string]int64{}, admin: map[int64]string{}}
	f.svc = &Service{Store: st}
	for _, l := range labels {
		f.owner[l] = newUser(t, st, "Ega "+l)
		f.hh[l] = newHousehold(t, st, f.owner[l], "Xonadon "+l+" (maxfiy)")
	}
	return f
}

// circle opens a circle by the first label's owner and joins the others
// through an invite; labels in the circle are "Oila <label>".
func (f *fam) circle(labels ...string) int64 {
	f.t.Helper()
	ctx := context.Background()
	first := "Oila " + labels[0]
	c, err := f.svc.Create(ctx, f.owner[labels[0]], CreateInput{Name: "Doira", HouseholdID: f.hh[labels[0]], Label: &first})
	if err != nil {
		f.t.Fatalf("create circle: %v", err)
	}
	f.admin[c.ID] = labels[0]
	for _, l := range labels[1:] {
		f.join(c.ID, l)
	}
	return c.ID
}

func (f *fam) invite(circleID int64, by string, uses int) string {
	f.t.Helper()
	inv, err := f.svc.CreateInvite(context.Background(), f.owner[by], circleID, InviteInput{BotUsername: "test_bot", MaxUses: uses})
	if err != nil {
		f.t.Fatalf("invite: %v", err)
	}
	_, token, _ := strings.Cut(inv.Link, "start="+InvitePayloadPrefix)
	return token
}

func (f *fam) join(circleID int64, label string) {
	f.t.Helper()
	token := f.invite(circleID, f.admin[circleID], 1)
	l := "Oila " + label
	if _, err := f.svc.AcceptInvite(context.Background(), token, f.owner[label], f.hh[label], &l); err != nil {
		f.t.Fatalf("accept %s: %v", label, err)
	}
}

func (f *fam) pot(circleID int64, by, kind string, weights map[string]int32) PotDetail {
	f.t.Helper()
	var ms []Member
	for l, w := range weights {
		ms = append(ms, Member{HouseholdID: f.hh[l], Weight: w})
	}
	p, err := f.svc.CreatePot(context.Background(), f.owner[by], circleID, PotCreate{
		Kind: kind, Title: "Toʻy", HouseholdID: f.hh[by], Currency: "UZS", Members: ms,
	})
	if err != nil {
		f.t.Fatalf("create pot: %v", err)
	}
	return p
}

func (f *fam) expense(circleID, potID int64, by string, amount int64) Entry {
	f.t.Helper()
	e, _, err := f.svc.CreateEntry(context.Background(), f.owner[by], circleID, potID, EntryCreate{
		Kind: KindExpense, FromHouseholdID: f.hh[by], AmountMinor: amount,
	})
	if err != nil {
		f.t.Fatalf("expense: %v", err)
	}
	return e
}

func (f *fam) transfer(circleID, potID int64, from, to string, amount int64) Entry {
	f.t.Helper()
	toID := f.hh[to]
	e, _, err := f.svc.CreateEntry(context.Background(), f.owner[from], circleID, potID, EntryCreate{
		Kind: KindTransfer, FromHouseholdID: f.hh[from], ToHouseholdID: &toID, AmountMinor: amount,
	})
	if err != nil {
		f.t.Fatalf("transfer: %v", err)
	}
	return e
}

func (f *fam) net(circleID, potID int64, label string) int64 {
	f.t.Helper()
	p, err := f.svc.GetPot(context.Background(), f.owner[label], circleID, potID)
	if err != nil {
		f.t.Fatalf("get pot: %v", err)
	}
	for _, b := range p.Balances {
		if b.HouseholdID == f.hh[label] {
			return b.NetMinor
		}
	}
	f.t.Fatalf("%s not in pot", label)
	return 0
}

func wantErr(t *testing.T, what string, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("%s: got %v, want %v", what, err, want)
	}
}

func wantField(t *testing.T, what string, err error, field, reason string) {
	t.Helper()
	var ve *access.ValidationError
	if !errors.As(err, &ve) || ve.Fields[field] != reason {
		t.Fatalf("%s: got %v (%+v), want %s: %s", what, err, ve, field, reason)
	}
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }
