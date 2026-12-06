package circle

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
)

func TestCreateCircleRules(t *testing.T) {
	f := newFam(t, "A")
	ctx := context.Background()
	st := f.st
	adult, proxy, stranger := newUser(t, st, "Katta"), newUser(t, st, "Vakil"), newUser(t, st, "Begona")
	addMember(t, st, f.hh["A"], adult, "adult", "Katta")
	addMember(t, st, f.hh["A"], proxy, "proxy", "Vakil")

	_, err := f.svc.Create(ctx, adult, CreateInput{Name: "D", HouseholdID: f.hh["A"]})
	wantErr(t, "adult creates", err, access.ErrForbidden)
	_, err = f.svc.Create(ctx, proxy, CreateInput{Name: "D", HouseholdID: f.hh["A"]})
	wantErr(t, "proxy creates", err, access.ErrNotFound)
	_, err = f.svc.Create(ctx, stranger, CreateInput{Name: "D", HouseholdID: f.hh["A"]})
	wantErr(t, "stranger creates", err, access.ErrNotFound)
	_, err = f.svc.Create(ctx, f.owner["A"], CreateInput{Name: "  ", HouseholdID: f.hh["A"]})
	wantField(t, "empty name", err, "name", "required")

	c, err := f.svc.Create(ctx, f.owner["A"], CreateInput{Name: " Aka-ukalar ", HouseholdID: f.hh["A"]})
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "Aka-ukalar" || !c.IAmAdmin || len(c.Households) != 1 || !c.Households[0].IsAdmin ||
		!c.Households[0].IsMine || c.Households[0].Label != "Xonadon A (maxfiy)" {
		t.Fatalf("created: %+v", c)
	}
	// The adult sees it (not admin); the proxy does not.
	if cs, _ := f.svc.List(ctx, adult); len(cs) != 1 || cs[0].IAmAdmin || !cs[0].Households[0].IsMine {
		t.Fatalf("adult list: %+v", cs)
	}
	if cs, _ := f.svc.List(ctx, proxy); len(cs) != 0 {
		t.Fatalf("proxy list: %+v", cs)
	}
	_, err = f.svc.Get(ctx, proxy, c.ID)
	wantErr(t, "proxy get", err, access.ErrNotFound)

	// At most 10 circles per household.
	for range 9 {
		if _, err := f.svc.Create(ctx, f.owner["A"], CreateInput{Name: "D", HouseholdID: f.hh["A"]}); err != nil {
			t.Fatal(err)
		}
	}
	_, err = f.svc.Create(ctx, f.owner["A"], CreateInput{Name: "D", HouseholdID: f.hh["A"]})
	var le *access.LimitError
	if !errors.As(err, &le) || le.Kind != "circles" || le.Max != 10 {
		t.Fatalf("11th circle: %v", err)
	}
}

func TestJoinLeaveAndAdmins(t *testing.T) {
	f := newFam(t, "A", "B", "C")
	ctx := context.Background()
	id := f.circle("A", "B")

	// Preview and accept rules.
	token := f.invite(id, "A", 2)
	pv, err := f.svc.PreviewInvite(ctx, token, f.owner["C"])
	if err != nil || pv.CircleName != "Doira" || len(pv.Households) != 1 || pv.Households[0].HouseholdID != f.hh["C"] {
		t.Fatalf("preview: %+v %v", pv, err)
	}
	_, err = f.svc.PreviewInvite(ctx, token, f.owner["B"])
	wantErr(t, "preview by a member's owner", err, ErrNoHousehold)
	_, err = f.svc.AcceptInvite(ctx, token, f.owner["C"], f.hh["A"], nil)
	wantErr(t, "accept with a household not owned", err, access.ErrNotFound)
	_, err = f.svc.AcceptInvite(ctx, token, f.owner["B"], f.hh["B"], nil)
	wantErr(t, "accept again", err, ErrAlreadyInCircle)
	_, err = f.svc.PreviewInvite(ctx, "nope", f.owner["C"])
	wantErr(t, "bad token", err, ErrInviteNotFound)

	// Admin rules.
	_, err = f.svc.UpdateHousehold(ctx, f.owner["B"], id, f.hh["B"], HouseholdPatch{IsAdmin: ptr(true)})
	wantErr(t, "non-admin grants admin", err, access.ErrForbidden)
	_, err = f.svc.UpdateHousehold(ctx, f.owner["B"], id, f.hh["A"], HouseholdPatch{Label: ptr("X")})
	wantErr(t, "B renames A", err, access.ErrForbidden)
	if c, err := f.svc.UpdateHousehold(ctx, f.owner["B"], id, f.hh["B"], HouseholdPatch{Label: ptr("Biz")}); err != nil || c.Households[1].Label != "Biz" {
		t.Fatalf("B renames itself: %+v %v", c, err)
	}
	_, err = f.svc.UpdateHousehold(ctx, f.owner["A"], id, f.hh["A"], HouseholdPatch{IsAdmin: ptr(false)})
	wantErr(t, "last admin demoted", err, access.ErrLastOwner)
	err = f.svc.Leave(ctx, f.owner["A"], id, f.hh["A"])
	wantErr(t, "last admin leaves", err, access.ErrLastOwner)
	err = f.svc.Leave(ctx, f.owner["B"], id, f.hh["A"])
	wantErr(t, "B removes A", err, access.ErrForbidden)
	_, err = f.svc.Update(ctx, f.owner["B"], id, CirclePatch{Name: ptr("Yangi")})
	wantErr(t, "B renames circle", err, access.ErrForbidden)

	// Leaving: open_position, then has_entries, then custodian, in open pots.
	p := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1})
	f.expense(id, p.ID, "A", 100)
	wantReason(t, "leave with a debt", f.svc.Leave(ctx, f.owner["B"], id, f.hh["B"]), LeaveOpenPosition)
	f.transfer(id, p.ID, "B", "A", 50)
	wantReason(t, "leave with entries", f.svc.Leave(ctx, f.owner["B"], id, f.hh["B"]), LeaveHasEntries)
	if _, err := f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Closed: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Leave(ctx, f.owner["B"], id, f.hh["B"]); err != nil {
		t.Fatalf("leave once the pot is closed: %v", err)
	}
	_, err = f.svc.Get(ctx, f.owner["B"], id)
	wantErr(t, "B after leaving", err, access.ErrNotFound)
	// A closed pot is read-only; it cannot be reopened while B is gone.
	_, err = f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Title: ptr("X")})
	var ae *access.ArchivedError
	if !errors.As(err, &ae) || ae.Field != "potId" {
		t.Fatalf("edit a closed pot: %v", err)
	}
	_, err = f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Closed: ptr(false), Note: ptr("x")})
	wantErr(t, "reopen with another change", err, access.ErrArchived)
	_, err = f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Closed: ptr(false)})
	wantReason(t, "reopen without B", err, ReopenMemberLeft)
	if _, err := f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Closed: ptr(true)}); err != nil {
		t.Fatalf("close a closed pot again: %v", err)
	}
	// B can come back through an invite (not admin); then the pot reopens.
	f.join(id, "B")
	c, _ := f.svc.Get(ctx, f.owner["B"], id)
	if len(c.Households) != 2 || c.IAmAdmin {
		t.Fatalf("rejoined: %+v", c)
	}
	if _, err := f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Closed: ptr(false)}); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	// With a second admin, A may hand over.
	if _, err := f.svc.UpdateHousehold(ctx, f.owner["A"], id, f.hh["B"], HouseholdPatch{IsAdmin: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdateHousehold(ctx, f.owner["B"], id, f.hh["A"], HouseholdPatch{IsAdmin: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	f.admin[id] = "B"
	// A's position: paid 100 − received 50 − share 50 = 0; one more unit sent makes it non-zero.
	f.transfer(id, p.ID, "A", "B", 1)
	wantReason(t, "A leaves with a position", f.svc.Leave(ctx, f.owner["A"], id, f.hh["A"]), LeaveOpenPosition)
	wantReason(t, "the admin removes A", f.svc.Leave(ctx, f.owner["B"], id, f.hh["A"]), LeaveOpenPosition)

	// A custodian cannot leave; an idle household is dropped from open pots.
	f.join(id, "C")
	p2 := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "C": 1})
	cID := f.hh["C"]
	fund, err := f.svc.CreatePot(ctx, f.owner["A"], id, PotCreate{Kind: KindFund, Title: "Jamgʻarma", HouseholdID: f.hh["A"],
		CustodianHouseholdID: &cID, Members: []Member{{f.hh["A"], 1}, {cID, 0}}})
	if err != nil {
		t.Fatal(err)
	}
	wantReason(t, "custodian leaves", f.svc.Leave(ctx, f.owner["C"], id, cID), LeaveCustodian)
	if _, err := f.svc.UpdatePot(ctx, f.owner["A"], id, fund.ID, PotPatch{Closed: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Leave(ctx, f.owner["C"], id, f.hh["C"]); err != nil {
		t.Fatal(err)
	}
	if n := count(t, f.st, "SELECT count(*) FROM circle_pot_members WHERE pot_id = $1 AND household_id = $2", p2.ID, f.hh["C"]); n != 0 {
		t.Fatalf("idle member kept: %d", n)
	}
}

// A household cannot leave while a transfer to it waits for its decision,
// even in a closed pot: once gone it no longer sees the transfer, and nobody
// else may decide it. A transfer it sent does not hold it back.
func TestLeaveWaitsForUnconfirmedTransfers(t *testing.T) {
	f := newFam(t, "A", "B", "C")
	ctx := context.Background()
	id := f.circle("A", "B", "C")
	p := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1, "C": 1})
	toB := f.transfer(id, p.ID, "A", "B", 50)
	toB2 := f.transfer(id, p.ID, "C", "B", 20)
	fromB := f.transfer(id, p.ID, "B", "C", 30)
	if _, err := f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Closed: ptr(true)}); err != nil {
		t.Fatal(err)
	}

	wantReason(t, "B leaves with a transfer to decide", f.svc.Leave(ctx, f.owner["B"], id, f.hh["B"]), LeaveUnconfirmed)
	wantReason(t, "the admin removes B", f.svc.Leave(ctx, f.owner["A"], id, f.hh["B"]), LeaveUnconfirmed)

	// Deciding is possible in the closed pot; one decision is not enough.
	if _, err := f.svc.ConfirmEntry(ctx, f.owner["B"], id, p.ID, toB.ID, Decision{Accept: true}); err != nil {
		t.Fatalf("B confirms in a closed pot: %v", err)
	}
	wantReason(t, "one transfer still pending", f.svc.Leave(ctx, f.owner["B"], id, f.hh["B"]), LeaveUnconfirmed)
	if _, err := f.svc.ConfirmEntry(ctx, f.owner["B"], id, p.ID, toB2.ID, Decision{Accept: false}); err != nil {
		t.Fatalf("B rejects: %v", err)
	}

	// B's own transfer to C is still pending: that is C's to decide, and C stays.
	if err := f.svc.Leave(ctx, f.owner["B"], id, f.hh["B"]); err != nil {
		t.Fatalf("leave once decided: %v", err)
	}
	if e, err := f.svc.ConfirmEntry(ctx, f.owner["C"], id, p.ID, fromB.ID, Decision{Accept: true}); err != nil || e.ConfirmStatus != StatusConfirmed {
		t.Fatalf("C confirms the transfer of a household that left: %+v %v", e, err)
	}
}

func TestInviteSingleUseUnderConcurrency(t *testing.T) {
	labels := []string{"A", "B1", "B2", "B3", "B4", "B5", "B6", "B7", "B8"}
	f := newFam(t, labels...)
	ctx := context.Background()
	id := f.circle("A")
	token := f.invite(id, "A", 1)
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok, usedUp := 0, 0
	for _, l := range labels[1:] {
		wg.Go(func() {
			_, err := f.svc.AcceptInvite(ctx, token, f.owner[l], f.hh[l], nil)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, ErrInviteUsedUp):
				usedUp++
			default:
				t.Errorf("accept: %v", err)
			}
		})
	}
	wg.Wait()
	if ok != 1 || usedUp != len(labels)-2 {
		t.Fatalf("single-use invite: %d accepted, %d used up", ok, usedUp)
	}
	if n := count(t, f.st, "SELECT count(*) FROM circle_households WHERE circle_id = $1", id); n != 2 {
		t.Fatalf("households: %d", n)
	}
	if err := f.svc.RevokeInvite(ctx, f.owner["A"], id, 999999); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("revoke unknown: %v", err)
	}
}

func TestCircleLimits(t *testing.T) {
	f := newFam(t, "A")
	ctx := context.Background()
	id := f.circle("A")
	// 30 households per circle: a 20-use invite and one more.
	var tokens []string
	tokens = append(tokens, f.invite(id, "A", 20), f.invite(id, "A", 20))
	var users, homes []int64
	for i := range 30 {
		u := newUser(t, f.st, "U")
		users = append(users, u)
		homes = append(homes, newHousehold(t, f.st, u, "H"+itoa(int64(i))))
	}
	joined := 1
	for i := range 30 {
		_, err := f.svc.AcceptInvite(ctx, tokens[i/20], users[i], homes[i], nil)
		if joined < 30 {
			if err != nil {
				t.Fatalf("join %d: %v", i, err)
			}
			joined++
			continue
		}
		var le *access.LimitError
		if !errors.As(err, &le) || le.Kind != "circle_households" || le.Max != 30 {
			t.Fatalf("31st household: %v", err)
		}
	}
	// 100 open pots per circle; closing one makes room, reopening needs room.
	first := int64(0)
	for i := range 100 {
		p, err := f.svc.CreatePot(ctx, f.owner["A"], id, PotCreate{Kind: KindEvent, Title: "P", HouseholdID: f.hh["A"],
			Members: []Member{{f.hh["A"], 1}, {homes[0], 1}}})
		if err != nil {
			t.Fatalf("pot %d: %v", i, err)
		}
		if first == 0 {
			first = p.ID
		}
	}
	mk := func() error {
		_, err := f.svc.CreatePot(ctx, f.owner["A"], id, PotCreate{Kind: KindEvent, Title: "P", HouseholdID: f.hh["A"],
			Members: []Member{{f.hh["A"], 1}, {homes[0], 1}}})
		return err
	}
	var le *access.LimitError
	if err := mk(); !errors.As(err, &le) || le.Kind != "pots" {
		t.Fatalf("101st pot: %v", err)
	}
	if _, err := f.svc.UpdatePot(ctx, f.owner["A"], id, first, PotPatch{Closed: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if err := mk(); err != nil {
		t.Fatalf("after closing one: %v", err)
	}
	if _, err := f.svc.UpdatePot(ctx, f.owner["A"], id, first, PotPatch{Closed: ptr(false)}); !errors.As(err, &le) {
		t.Fatalf("reopen over the limit: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }

func wantReason(t *testing.T, what string, err error, reason string) {
	t.Helper()
	var ce *access.ConflictError
	if !errors.As(err, &ce) || ce.Reason != reason {
		t.Fatalf("%s: got %v, want conflict %s", what, err, reason)
	}
}
