package household_test

import (
	"context"
	"sync"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/household"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/migrations"
)

// joinAs adds a member with role through an invite; it returns the user id,
// the membership id and the member's own cash account.
func (h *home) joinAs(t *testing.T, role, name string) (userID, memberID, cash int64) {
	t.Helper()
	u := newUser(t, h.st, name)
	p, err := h.svc.AcceptInvite(context.Background(), h.invite(t, household.InviteInput{Role: role}), tgUser(u))
	if err != nil {
		t.Fatalf("join %s: %v", name, err)
	}
	return u.ID, p.MemberID, scalar(t, h.st, "SELECT id FROM accounts WHERE owner_member_id = $1", p.MemberID)
}

func (h *home) ownerMember(t *testing.T) (memberID, cash int64) {
	t.Helper()
	memberID = scalar(t, h.st, "SELECT id FROM memberships WHERE household_id = $1 AND user_id = $2", h.id, h.owner.ID)
	return memberID, scalar(t, h.st, "SELECT id FROM accounts WHERE owner_member_id = $1", memberID)
}

// sendTo records a transfer from the owner's cash into account to; the
// receiving member is asked to confirm it.
func (h *home) sendTo(t *testing.T, l *ledger.Service, to int64, amount int64) ledger.Transaction {
	t.Helper()
	_, from := h.ownerMember(t)
	tr, _, err := l.CreateTransaction(context.Background(), h.owner.ID, h.id, ledger.NewTransaction{
		Type: ledger.TypeTransfer, AmountMinor: amount, AccountID: from, ToAccountID: to,
	})
	if err != nil {
		t.Fatalf("transfer: %v", err)
	}
	return tr
}

type confirmRow struct {
	status string
	member *int64
}

func confirmOf(t *testing.T, h *home, id int64) confirmRow {
	t.Helper()
	var r confirmRow
	if err := h.st.Pool.QueryRow(context.Background(),
		"SELECT confirm_status, confirm_member_id FROM transactions WHERE id = $1", id).Scan(&r.status, &r.member); err != nil {
		t.Fatal(err)
	}
	return r
}

// A member who leaves or is removed can no longer decide the confirmations
// asked of them, and nobody else may: they are cancelled when the member
// goes, with an audit row each; the money stays where it is.
func TestLeavingCancelsPendingConfirmations(t *testing.T) {
	ctx := context.Background()
	h := newHome(t)
	l := &ledger.Service{Store: h.st}
	owner, _ := h.ownerMember(t)
	_, adult, adultCash := h.joinAs(t, "adult", "Aka")
	viewerUser, viewer, viewerCash := h.joinAs(t, "viewer", "Opa")

	toAdult := h.sendTo(t, l, adultCash, 50_000)
	toAdult2 := h.sendTo(t, l, adultCash, 7_000)
	toViewer := h.sendTo(t, l, viewerCash, 20_000)
	for _, tr := range []ledger.Transaction{toAdult, toAdult2, toViewer} {
		if tr.ConfirmStatus != ledger.ConfirmPending {
			t.Fatalf("transfer %d not pending: %s", tr.ID, tr.ConfirmStatus)
		}
	}
	balanceBefore := scalar(t, h.st, "SELECT COALESCE(SUM(amount_minor), 0) FROM postings WHERE account_id = $1", adultCash)

	// The owner removes the adult: only the adult's requests go.
	if err := h.svc.RemoveMember(ctx, h.owner.ID, h.id, adult); err != nil {
		t.Fatal(err)
	}
	for _, tr := range []ledger.Transaction{toAdult, toAdult2} {
		if r := confirmOf(t, h, tr.ID); r.status != ledger.ConfirmNone || r.member != nil {
			t.Fatalf("after removal %d: %+v", tr.ID, r)
		}
		if n := scalar(t, h.st, `SELECT count(*) FROM audit_log WHERE action = 'transaction.confirm_cancel'
			AND entity_id = $1 AND actor_member_id = $2 AND (before->>'confirmMemberId')::bigint = $3
			AND before->>'confirmStatus' = 'pending' AND after->>'confirmStatus' = 'none'`, tr.ID, owner, adult); n != 1 {
			t.Fatalf("audit of %d: %d", tr.ID, n)
		}
	}
	if r := confirmOf(t, h, toViewer.ID); r.status != ledger.ConfirmPending || r.member == nil || *r.member != viewer {
		t.Fatalf("another member's request changed: %+v", r)
	}
	if b := scalar(t, h.st, "SELECT COALESCE(SUM(amount_minor), 0) FROM postings WHERE account_id = $1", adultCash); b != balanceBefore {
		t.Fatalf("balance moved: %d → %d", balanceBefore, b)
	}

	// A viewer cannot write transactions, yet leaving cancels its own requests.
	if err := h.svc.RemoveMember(ctx, viewerUser, h.id, viewer); err != nil {
		t.Fatalf("viewer leaves: %v", err)
	}
	if r := confirmOf(t, h, toViewer.ID); r.status != ledger.ConfirmNone || r.member != nil {
		t.Fatalf("after leaving: %+v", r)
	}
	if n := scalar(t, h.st, `SELECT count(*) FROM audit_log WHERE action = 'transaction.confirm_cancel'
		AND entity_id = $1 AND actor_member_id = $2`, toViewer.ID, viewer); n != 1 {
		t.Fatalf("audit of the viewer's leave: %d", n)
	}

	// A later edit of the amount does not ask the departed member again.
	amount := int64(8_000)
	tr, err := l.UpdateTransaction(ctx, h.owner.ID, h.id, toAdult2.ID, ledger.TransactionPatch{AmountMinor: &amount})
	if err != nil || tr.ConfirmStatus != ledger.ConfirmNone {
		t.Fatalf("edit after leaving: %+v %v", tr, err)
	}
}

// Migration 0016 applies the rule once to members who left before it: their
// pending requests are cancelled by the system, decided ones stay.
func TestMigrationCancelsDepartedConfirmations(t *testing.T) {
	ctx := context.Background()
	h := newHome(t)
	l := &ledger.Service{Store: h.st}
	user, member, cash := h.joinAs(t, "adult", "Uka")
	pending := h.sendTo(t, l, cash, 3_000)
	decided := h.sendTo(t, l, cash, 4_000)
	if _, err := l.ConfirmTransaction(ctx, user, h.id, decided.ID, true); err != nil {
		t.Fatal(err)
	}
	_, _, stayingCash := h.joinAs(t, "adult", "Qoladi")
	stay := h.sendTo(t, l, stayingCash, 5_000)
	// Left the way it did before the fix: nothing cancelled.
	if _, err := h.st.Pool.Exec(ctx, "UPDATE memberships SET left_at = now() WHERE id = $1", member); err != nil {
		t.Fatal(err)
	}
	if r := confirmOf(t, h, pending.ID); r.status != ledger.ConfirmPending {
		t.Fatalf("setup: %+v", r)
	}

	sql, err := migrations.FS.ReadFile("0016_departed_confirmations.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.st.Pool.Exec(ctx, string(sql)); err != nil {
		t.Fatalf("migration: %v", err)
	}
	if r := confirmOf(t, h, pending.ID); r.status != ledger.ConfirmNone || r.member != nil {
		t.Fatalf("pending of a departed member: %+v", r)
	}
	if r := confirmOf(t, h, decided.ID); r.status != ledger.ConfirmConfirmed || r.member == nil || *r.member != member {
		t.Fatalf("decided one changed: %+v", r)
	}
	if r := confirmOf(t, h, stay.ID); r.status != ledger.ConfirmPending {
		t.Fatalf("a present member's request changed: %+v", r)
	}
	if n := scalar(t, h.st, `SELECT count(*) FROM audit_log WHERE action = 'transaction.confirm_cancel'
		AND entity_id = $1 AND actor_member_id IS NULL AND (before->>'confirmMemberId')::bigint = $2`, pending.ID, member); n != 1 {
		t.Fatalf("audit: %d", n)
	}
	// Run again (as a repeated deploy would not, but harmless): nothing more.
	if _, err := h.st.Pool.Exec(ctx, string(sql)); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, h.st, "SELECT count(*) FROM audit_log WHERE action = 'transaction.confirm_cancel' AND household_id = $1", h.id); n != 1 {
		t.Fatalf("audit rows after a second run: %d", n)
	}
}

// Requests written while the member is being removed: each either sees the
// member gone or is cancelled by the removal — none stays pending for them.
func TestLeavingRacesConfirmRequests(t *testing.T) {
	ctx := context.Background()
	h := newHome(t)
	l := &ledger.Service{Store: h.st}
	_, from := h.ownerMember(t)
	for round := range 5 {
		_, member, cash := h.joinAs(t, "adult", "Poyga")
		var wg sync.WaitGroup
		start := make(chan struct{})
		errs := make(chan error, 9)
		for range 8 {
			wg.Go(func() {
				<-start
				_, _, err := l.CreateTransaction(ctx, h.owner.ID, h.id, ledger.NewTransaction{
					Type: ledger.TypeTransfer, AmountMinor: 1_000, AccountID: from, ToAccountID: cash,
				})
				errs <- err
			})
		}
		wg.Go(func() {
			<-start
			errs <- h.svc.RemoveMember(ctx, h.owner.ID, h.id, member)
		})
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("round %d: %v", round, err)
			}
		}
		if n := scalar(t, h.st, "SELECT count(*) FROM transactions WHERE confirm_member_id = $1 AND confirm_status = 'pending'", member); n != 0 {
			t.Fatalf("round %d: %d requests left pending for a removed member", round, n)
		}
	}
}
