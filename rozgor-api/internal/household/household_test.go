package household_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/household"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Run(m, "household")) }

var tgSeq atomic.Int64

func init() { tgSeq.Store(8_000_000) }

func scalar(t *testing.T, st *store.Store, sql string, args ...any) int64 {
	t.Helper()
	var v int64
	if err := st.Pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

type home struct {
	st    *store.Store
	svc   *household.Service
	owner db.User
	id    int64
}

func newUser(t *testing.T, st *store.Store, name string) db.User {
	t.Helper()
	var u db.User
	err := st.WithSystem(context.Background(), func(tx *store.Tx) error {
		var err error
		u, err = auth.UpsertTelegramUser(context.Background(), tx, auth.TelegramUser{ID: tgSeq.Add(1), FirstName: name})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func newHome(t *testing.T) *home {
	t.Helper()
	st := testdb.Store(t)
	h := &home{st: st, svc: &household.Service{Store: st}}
	h.owner = newUser(t, st, "Ota")
	d, err := h.svc.Create(context.Background(), h.owner, household.CreateInput{Name: "Bizning uy", DisplayName: "Ota", BaseCurrency: "UZS", Timezone: "Asia/Tashkent"})
	if err != nil {
		t.Fatal(err)
	}
	h.id = d.ID
	return h
}

func (h *home) invite(t *testing.T, in household.InviteInput) string {
	t.Helper()
	in.BotUsername = "rozgor_bot"
	inv, err := h.svc.CreateInvite(context.Background(), h.owner.ID, h.id, in)
	if err != nil {
		t.Fatal(err)
	}
	token, ok := strings.CutPrefix(inv.Link, "https://t.me/rozgor_bot?start=join_")
	if !ok || len(token) != 32 {
		t.Fatalf("link %q", inv.Link)
	}
	return token
}

func tgUser(u db.User) auth.TelegramUser {
	return auth.TelegramUser{ID: u.TelegramID, FirstName: u.FirstName}
}

func TestCreateSeedsDefaults(t *testing.T) {
	h := newHome(t)
	if n := scalar(t, h.st, "SELECT count(*) FROM categories WHERE household_id = $1", h.id); n != 26 {
		t.Fatalf("categories: %d", n)
	}
	if n := scalar(t, h.st, "SELECT count(*) FROM accounts WHERE household_id = $1 AND name = 'Naqd pul' AND type = 'cash' AND currency = 'UZS' AND owner_member_id IS NOT NULL", h.id); n != 1 {
		t.Fatalf("cash account: %d", n)
	}
}

func TestInviteStoredHashed(t *testing.T) {
	h := newHome(t)
	token := h.invite(t, household.InviteInput{Role: "adult"})
	var hash []byte
	if err := h.st.Pool.QueryRow(context.Background(), "SELECT token_hash FROM household_invites WHERE household_id = $1", h.id).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(hash, auth.HashToken(token)) || bytes.Contains(hash, []byte(token)) {
		t.Fatal("token must be stored as sha256 only")
	}
}

func TestAcceptInviteFlows(t *testing.T) {
	ctx := context.Background()
	h := newHome(t)
	guest := newUser(t, h.st, "Mehmon")

	token := h.invite(t, household.InviteInput{Role: "viewer"})
	p, err := h.svc.PreviewInvite(ctx, token, guest.TelegramID)
	if err != nil || p.HouseholdName != "Bizning uy" || p.Role != "viewer" || p.MemberName != "" {
		t.Fatalf("preview: %+v %v", p, err)
	}
	if _, err := h.svc.PreviewInvite(ctx, token, h.owner.TelegramID); !errors.Is(err, household.ErrAlreadyMember) {
		t.Fatalf("owner previews own invite: %v", err)
	}
	p, err = h.svc.AcceptInvite(ctx, token, tgUser(guest))
	if err != nil || p.MemberID == 0 {
		t.Fatalf("accept: %+v %v", p, err)
	}
	if role := scalarText(t, h.st, "SELECT role FROM memberships WHERE id = $1", p.MemberID); role != "viewer" {
		t.Fatalf("role %s", role)
	}
	if n := scalar(t, h.st, "SELECT count(*) FROM accounts WHERE owner_member_id = $1 AND name = 'Naqd pul'", p.MemberID); n != 1 {
		t.Fatalf("new member's cash account: %d", n)
	}
	if n := scalar(t, h.st, "SELECT count(*) FROM audit_log WHERE household_id = $1 AND action = 'member.join' AND actor_member_id = $2", h.id, p.MemberID); n != 1 {
		t.Fatalf("join audit: %d", n)
	}
	if _, err := h.svc.AcceptInvite(ctx, token, tgUser(guest)); !errors.Is(err, household.ErrAlreadyMember) {
		t.Fatalf("second accept by the same user: %v", err)
	}
	if _, err := h.svc.AcceptInvite(ctx, token, tgUser(newUser(t, h.st, "Boshqa"))); !errors.Is(err, household.ErrInviteUsedUp) {
		t.Fatalf("single-use invite reused: %v", err)
	}

	// Multi-use invite.
	multi := h.invite(t, household.InviteInput{Role: "adult", MaxUses: 2})
	for i := range 2 {
		if _, err := h.svc.AcceptInvite(ctx, multi, tgUser(newUser(t, h.st, "Q"))); err != nil {
			t.Fatalf("multi %d: %v", i, err)
		}
	}
	if _, err := h.svc.AcceptInvite(ctx, multi, tgUser(newUser(t, h.st, "Q"))); !errors.Is(err, household.ErrInviteUsedUp) {
		t.Fatalf("multi used up: %v", err)
	}

	// Revoked and expired.
	revoked := h.invite(t, household.InviteInput{Role: "adult"})
	invID := scalar(t, h.st, "SELECT id FROM household_invites WHERE token_hash = $1", auth.HashToken(revoked))
	if err := h.svc.RevokeInvite(ctx, h.owner.ID, h.id, invID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.PreviewInvite(ctx, revoked, 1); !errors.Is(err, household.ErrInviteRevoked) {
		t.Fatalf("preview revoked: %v", err)
	}
	if _, err := h.svc.AcceptInvite(ctx, revoked, tgUser(newUser(t, h.st, "R"))); !errors.Is(err, household.ErrInviteRevoked) {
		t.Fatalf("accept revoked: %v", err)
	}
	expired := h.invite(t, household.InviteInput{Role: "adult", ExpiresInHours: 1})
	late := &household.Service{Store: h.st, Now: func() time.Time { return time.Now().Add(2 * time.Hour) }}
	if _, err := late.AcceptInvite(ctx, expired, tgUser(newUser(t, h.st, "E"))); !errors.Is(err, household.ErrInviteExpired) {
		t.Fatalf("accept expired: %v", err)
	}
	for _, bad := range []string{"", "nope", strings.Repeat("x", 65), "a b"} {
		if _, err := h.svc.AcceptInvite(ctx, bad, tgUser(guest)); !errors.Is(err, household.ErrInviteNotFound) {
			t.Fatalf("token %q: %v", bad, err)
		}
	}

	// Blocked users cannot join.
	blocked := newUser(t, h.st, "B")
	if _, err := h.st.Pool.Exec(ctx, "UPDATE users SET blocked_at = now() WHERE id = $1", blocked.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.AcceptInvite(ctx, h.invite(t, household.InviteInput{Role: "adult"}), tgUser(blocked)); !errors.Is(err, auth.ErrBlocked) {
		t.Fatalf("blocked: %v", err)
	}

	// A member who left can come back with a new invite (new membership row).
	if err := h.svc.RemoveMember(ctx, guest.ID, h.id, p.MemberID); err != nil {
		t.Fatalf("leave: %v", err)
	}
	back, err := h.svc.AcceptInvite(ctx, h.invite(t, household.InviteInput{Role: "adult"}), tgUser(guest))
	if err != nil || back.MemberID == p.MemberID {
		t.Fatalf("rejoin: %+v %v", back, err)
	}
	if n := scalar(t, h.st, "SELECT count(*) FROM memberships WHERE household_id = $1 AND user_id = $2", h.id, guest.ID); n != 2 {
		t.Fatalf("membership rows for returning user: %d", n)
	}
}

func scalarText(t *testing.T, st *store.Store, sql string, args ...any) string {
	t.Helper()
	var v string
	if err := st.Pool.QueryRow(context.Background(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

func TestAcceptTakesOverVirtualMember(t *testing.T) {
	ctx := context.Background()
	h := newHome(t)
	grandma, err := h.svc.AddVirtualMember(ctx, h.owner.ID, h.id, "Buvi", "adult")
	if err != nil || !grandma.IsVirtual {
		t.Fatalf("virtual: %+v %v", grandma, err)
	}
	acc := scalar(t, h.st, "SELECT id FROM accounts WHERE owner_member_id = $1", grandma.ID)
	lsvc := &ledger.Service{Store: h.st}
	food := scalar(t, h.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'food'", h.id)
	if _, _, err := lsvc.CreateTransaction(ctx, h.owner.ID, h.id, ledger.NewTransaction{
		Type: "expense", AmountMinor: 12_000, AccountID: acc, CategoryID: food, MemberID: &grandma.ID,
	}); err != nil {
		t.Fatal(err)
	}
	// Multi-use is forced to 1 for a takeover invite.
	token := h.invite(t, household.InviteInput{Role: "proxy", MemberID: &grandma.ID, MaxUses: 5})
	if n := scalar(t, h.st, "SELECT max_uses FROM household_invites WHERE token_hash = $1", auth.HashToken(token)); n != 1 {
		t.Fatalf("max_uses %d", n)
	}
	user := newUser(t, h.st, "Buvijon")
	p, err := h.svc.PreviewInvite(ctx, token, user.TelegramID)
	if err != nil || p.MemberName != "Buvi" {
		t.Fatalf("preview: %+v %v", p, err)
	}
	p, err = h.svc.AcceptInvite(ctx, token, tgUser(user))
	if err != nil || p.MemberID != grandma.ID {
		t.Fatalf("takeover: %+v %v", p, err)
	}
	if uid := scalar(t, h.st, "SELECT user_id FROM memberships WHERE id = $1", grandma.ID); uid != user.ID {
		t.Fatal("member row not attached to the user")
	}
	if n := scalar(t, h.st, "SELECT count(*) FROM accounts WHERE owner_member_id = $1", grandma.ID); n != 1 {
		t.Fatalf("no second cash account expected: %d", n)
	}
	// Her history is now visible to her under RLS (role proxy reads the ledger).
	as, err := lsvc.ListAccounts(ctx, user.ID, h.id, false)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range as {
		found = found || (a.ID == acc && a.BalanceMinor == -12_000)
	}
	if !found {
		t.Fatalf("taken-over account: %+v", as)
	}

	// A takeover invite for a member that is gone no longer works.
	ghost, _ := h.svc.AddVirtualMember(ctx, h.owner.ID, h.id, "Arvoh", "child")
	tok := h.invite(t, household.InviteInput{Role: "adult", MemberID: &ghost.ID})
	if err := h.svc.RemoveMember(ctx, h.owner.ID, h.id, ghost.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.AcceptInvite(ctx, tok, tgUser(newUser(t, h.st, "X"))); !errors.Is(err, household.ErrInviteRevoked) {
		t.Fatalf("gone member: %v", err)
	}
	// Only virtual members can be taken over.
	if _, err := h.svc.CreateInvite(ctx, h.owner.ID, h.id, household.InviteInput{Role: "adult", MemberID: &grandma.ID, BotUsername: "b"}); !isValidation(err, "memberId") {
		t.Fatalf("invite for a real member: %v", err)
	}
}

func isValidation(err error, field string) bool {
	var ve *access.ValidationError
	if !errors.As(err, &ve) {
		return false
	}
	_, ok := ve.Fields[field]
	return ok
}

func TestConcurrentAcceptSingleUse(t *testing.T) {
	ctx := context.Background()
	h := newHome(t)
	token := h.invite(t, household.InviteInput{Role: "adult"})
	const n = 6
	users := make([]db.User, n)
	for i := range n {
		users[i] = newUser(t, h.st, "C")
	}
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Go(func() {
			<-start
			_, errs[i] = h.svc.AcceptInvite(ctx, token, tgUser(users[i]))
		})
	}
	close(start)
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, household.ErrInviteUsedUp):
			t.Fatalf("unexpected: %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d users joined through a single-use invite", ok)
	}
	if c := scalar(t, h.st, "SELECT used_count FROM household_invites WHERE token_hash = $1", auth.HashToken(token)); c != 1 {
		t.Fatalf("used_count %d", c)
	}
	if c := scalar(t, h.st, "SELECT count(*) FROM memberships WHERE household_id = $1 AND left_at IS NULL", h.id); c != 2 {
		t.Fatalf("members %d", c)
	}

	// The same user pressing twice concurrently joins once.
	multi := h.invite(t, household.InviteInput{Role: "adult", MaxUses: 5})
	u := newUser(t, h.st, "Twice")
	for i := range 2 {
		wg.Go(func() { _, errs[i] = h.svc.AcceptInvite(ctx, multi, tgUser(u)) })
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) || !(errors.Is(errs[0], household.ErrAlreadyMember) || errors.Is(errs[1], household.ErrAlreadyMember)) {
		t.Fatalf("double press: %v / %v", errs[0], errs[1])
	}
}

func isLimit(err error, kind string) bool {
	var le *access.LimitError
	return errors.Is(err, access.ErrLimitReached) && errors.As(err, &le) && le.Kind == kind
}

// concurrently runs fn n times at once and returns how many succeeded; any
// error other than the kind's limit fails the test.
func concurrently(t *testing.T, n int, kind string, fn func() error) int {
	t.Helper()
	errs := make([]error, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Go(func() {
			<-start
			errs[i] = fn()
		})
	}
	close(start)
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case !isLimit(err, kind):
			t.Fatalf("concurrent %s: %v", kind, err)
		}
	}
	return ok
}

func TestMemberAndInviteLimits(t *testing.T) {
	ctx := context.Background()
	h := newHome(t)
	active := func() int64 {
		return scalar(t, h.st, "SELECT count(*) FROM memberships WHERE household_id = $1 AND left_at IS NULL", h.id)
	}

	// Invites: 15 usable, then 10 at once admit exactly 5.
	var last, first household.InviteCreated
	for i := range 15 {
		var err error
		if last, err = h.svc.CreateInvite(ctx, h.owner.ID, h.id, household.InviteInput{Role: "viewer", BotUsername: "b"}); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			first = last
		}
	}
	ok := concurrently(t, 10, "invites", func() error {
		_, err := h.svc.CreateInvite(ctx, h.owner.ID, h.id, household.InviteInput{Role: "viewer", BotUsername: "b"})
		return err
	})
	if ok != 5 {
		t.Fatalf("invites created at the limit: %d", ok)
	}
	if err := h.svc.RevokeInvite(ctx, h.owner.ID, h.id, last.ID); err != nil {
		t.Fatal(err)
	}
	joinToken := h.invite(t, household.InviteInput{Role: "adult", MaxUses: 20}) // a revoked one frees a place

	// Members: the owner plus 44 virtual members, then 10 at once admit exactly 5.
	var virtual household.Member
	for range 44 {
		var err error
		if virtual, err = h.svc.AddVirtualMember(ctx, h.owner.ID, h.id, "V", "adult"); err != nil {
			t.Fatal(err)
		}
	}
	ok = concurrently(t, 10, "members", func() error {
		_, err := h.svc.AddVirtualMember(ctx, h.owner.ID, h.id, "W", "child")
		return err
	})
	if ok != 5 || active() != 50 {
		t.Fatalf("members added at the limit: %d, active %d", ok, active())
	}
	// Joining through an invite is refused too (and uses nothing up) …
	if _, err := h.svc.AcceptInvite(ctx, joinToken, tgUser(newUser(t, h.st, "Yangi"))); !isLimit(err, "members") {
		t.Fatalf("join a full household: %v", err)
	}
	if n := scalar(t, h.st, "SELECT used_count FROM household_invites WHERE token_hash = $1", auth.HashToken(joinToken)); n != 0 {
		t.Fatalf("refused join used the invite: %d", n)
	}
	// … but taking over a virtual member adds nobody and still works.
	if err := h.svc.RevokeInvite(ctx, h.owner.ID, h.id, first.ID); err != nil {
		t.Fatal(err)
	}
	takeover := h.invite(t, household.InviteInput{Role: "adult", MemberID: &virtual.ID})
	if _, err := h.svc.AcceptInvite(ctx, takeover, tgUser(newUser(t, h.st, "Egasi"))); err != nil {
		t.Fatalf("takeover in a full household: %v", err)
	}
	if active() != 50 {
		t.Fatalf("active members %d", active())
	}
	// Leaving frees a place.
	if err := h.svc.RemoveMember(ctx, h.owner.ID, h.id, virtual.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.AcceptInvite(ctx, joinToken, tgUser(newUser(t, h.st, "Keyin"))); err != nil {
		t.Fatalf("join after a place was freed: %v", err)
	}

	// With the accounts full, a new member still joins, just without a cash account.
	if _, err := h.st.Pool.Exec(ctx, `INSERT INTO accounts (household_id, name, type, currency)
		SELECT $1, 'X', 'cash', 'UZS' FROM generate_series(1, 100 - (SELECT count(*) FROM accounts WHERE household_id = $1))`, h.id); err != nil {
		t.Fatal(err)
	}
	if err := h.svc.RemoveMember(ctx, h.owner.ID, h.id, scalar(t, h.st,
		"SELECT max(id) FROM memberships WHERE household_id = $1 AND user_id IS NULL AND left_at IS NULL", h.id)); err != nil {
		t.Fatal(err)
	}
	m, err := h.svc.AddVirtualMember(ctx, h.owner.ID, h.id, "Oxirgi", "adult")
	if err != nil {
		t.Fatalf("member with accounts full: %v", err)
	}
	if n := scalar(t, h.st, "SELECT count(*) FROM accounts WHERE household_id = $1", h.id); n != 100 {
		t.Fatalf("accounts past the limit: %d", n)
	}
	if n := scalar(t, h.st, "SELECT count(*) FROM accounts WHERE owner_member_id = $1", m.ID); n != 0 {
		t.Fatalf("seeded past the limit: %d", n)
	}
}

// goOnlyZone finds a zone name Go's tzdata accepts but the test server's
// PostgreSQL does not ("" when the two databases agree on every candidate).
func goOnlyZone(t *testing.T, st *store.Store) string {
	t.Helper()
	for _, z := range []string{"America/Coyhaique", "America/Ciudad_Juarez", "Europe/Kyiv", "Pacific/Kanton", "America/Nuuk"} {
		if !household.ValidTimezone(z) {
			continue
		}
		var known bool
		if err := st.WithSystem(context.Background(), func(tx *store.Tx) error {
			var err error
			known, err = store.TimezoneKnown(context.Background(), tx, z)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if !known {
			return z
		}
	}
	return ""
}

func TestTimezoneMustBeKnownToPostgres(t *testing.T) {
	h := newHome(t)
	ctx := context.Background()
	// The probe itself: known, unknown, and the transaction stays usable.
	err := h.st.WithSystem(ctx, func(tx *store.Tx) error {
		for z, want := range map[string]bool{"Asia/Tashkent": true, "UTC": true, "Mars/Olympus_Mons": false, "": false} {
			got, err := store.TimezoneKnown(ctx, tx, z)
			if err != nil || got != want {
				t.Errorf("%q: %v %v", z, got, err)
			}
		}
		_, err := tx.Raw.Exec(ctx, "SELECT 1")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	zoneName := goOnlyZone(t, h.st)
	if zoneName == "" {
		t.Skip("Go and PostgreSQL know the same zones here; the Go-side check covers the rest")
	}
	var ve *access.ValidationError
	if _, err := h.svc.Update(ctx, h.owner.ID, h.id, household.UpdateInput{Timezone: &zoneName}); !errors.As(err, &ve) || ve.Fields["timezone"] != "invalid" {
		t.Fatalf("update %s: %v", zoneName, err)
	}
	if _, err := h.svc.SetPreferences(ctx, h.owner.ID, household.Preferences{Timezone: &zoneName}); !errors.As(err, &ve) {
		t.Fatalf("preferences %s: %v", zoneName, err)
	}
	if _, err := h.svc.Create(ctx, h.owner, household.CreateInput{Name: "X", DisplayName: "X", BaseCurrency: "UZS", Timezone: zoneName, TimezoneGiven: true}); !errors.As(err, &ve) {
		t.Fatalf("create %s: %v", zoneName, err)
	}
	// Inherited from the user's profile (an older row): the default instead.
	d, err := h.svc.Create(ctx, h.owner, household.CreateInput{Name: "Y", DisplayName: "Y", BaseCurrency: "UZS", Timezone: zoneName})
	if err != nil || d.Timezone != household.DefaultTimezone {
		t.Fatalf("inherited: %+v %v", d.Household, err)
	}
}
