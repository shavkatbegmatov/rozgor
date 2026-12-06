package circle

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

// kindsFor counts the circle notices of an entry by kind and user.
func kindsFor(t *testing.T, f *fam, entryID int64) map[string]map[int64]int {
	t.Helper()
	rows, err := f.st.Pool.Query(context.Background(),
		"SELECT kind, user_id FROM notifications WHERE (payload->>'entryId')::bigint = $1", entryID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]map[int64]int{}
	for rows.Next() {
		var k string
		var u int64
		if err := rows.Scan(&k, &u); err != nil {
			t.Fatal(err)
		}
		if out[k] == nil {
			out[k] = map[int64]int{}
		}
		out[k][u]++
	}
	return out
}

func TestTransferRemovedAndEditNotices(t *testing.T) {
	f := newFam(t, "A", "B", "C")
	ctx := context.Background()
	// The notices and their delivery run on the database's clock: the
	// outbox compares due times and retention with rows it stamped.
	f.svc.Now = testdb.Clock(t, f.st)
	id := f.circle("A", "B", "C")
	p := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1, "C": 1})
	cID, bID := f.hh["C"], f.hh["B"]

	tr := f.transfer(id, p.ID, "A", "B", 300)
	// A note- or date-only edit of a pending transfer asks nothing new.
	yesterday := f.svc.Now().In(location("Asia/Tashkent")).AddDate(0, 0, -1)
	day := time.Date(yesterday.Year(), yesterday.Month(), yesterday.Day(), 0, 0, 0, 0, time.UTC)
	if _, err := f.svc.UpdateEntry(ctx, f.owner["A"], id, p.ID, tr.ID, EntryPatch{Note: ptr("naqd"), OccurredOn: &day}); err != nil {
		t.Fatal(err)
	}
	if k := kindsFor(t, f, tr.ID); k[notify.KindCircleTransferRequest][f.owner["B"]] != 1 {
		t.Fatalf("note edit asked again: %v", k)
	}
	if _, err := f.svc.ConfirmEntry(ctx, f.owner["B"], id, p.ID, tr.ID, Decision{Accept: true}); err != nil {
		t.Fatal(err)
	}
	// Moved to C: B hears it was removed (as it was: 300 to B), C is asked.
	e, err := f.svc.UpdateEntry(ctx, f.owner["A"], id, p.ID, tr.ID, EntryPatch{ToHouseholdID: &cID})
	if err != nil || e.ConfirmStatus != StatusPending {
		t.Fatalf("retarget: %+v %v", e, err)
	}
	k := kindsFor(t, f, tr.ID)
	if k[notify.KindCircleTransferRemoved][f.owner["B"]] != 1 || k[notify.KindCircleTransferRequest][f.owner["C"]] != 1 {
		t.Fatalf("retarget notices: %v", k)
	}
	var pl notify.CircleEntryPayload
	var raw []byte
	if err := f.st.Pool.QueryRow(ctx, "SELECT payload FROM notifications WHERE kind = $1 AND user_id = $2 AND (payload->>'entryId')::bigint = $3",
		notify.KindCircleTransferRemoved, f.owner["B"], tr.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal(raw, &pl)
	if pl.Reason != notify.ReasonRetargeted || *pl.ToHouseholdID != bID || pl.RecipientHouseholdID != bID || pl.AmountMinor != 300 || pl.Note != "naqd" {
		t.Fatalf("removed payload: %+v", pl)
	}
	// Back to B: B's "removed" is stale at delivery; C's is sent.
	if _, err := f.svc.UpdateEntry(ctx, f.owner["A"], id, p.ID, tr.ID, EntryPatch{ToHouseholdID: &bID}); err != nil {
		t.Fatal(err)
	}
	rec := &recorder{circle: id}
	sched := &notify.Scheduler{Store: f.st, Notifier: rec, Now: f.svc.Now}
	for range 1000 {
		if _, _, err := sched.Deliver(ctx); err != nil {
			t.Fatal(err)
		}
		if count(t, f.st, "SELECT count(*) FROM notifications WHERE sent_at IS NULL AND send_after <= now()") == 0 {
			break
		}
	}
	removedTo := map[int64]bool{}
	for _, n := range rec.sent {
		if n.Kind == notify.KindCircleTransferRemoved {
			removedTo[n.UserID] = true
		}
	}
	if removedTo[f.owner["B"]] || !removedTo[f.owner["C"]] {
		t.Fatalf("removed delivered to %v", removedTo)
	}

	// Deleted while pending: B hears it; a rejected one deleted: nobody.
	if err := f.svc.DeleteEntry(ctx, f.owner["A"], id, p.ID, tr.ID); err != nil {
		t.Fatal(err)
	}
	if n := count(t, f.st, "SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2 AND payload->>'reason' = 'deleted' AND (payload->>'entryId')::bigint = $3",
		notify.KindCircleTransferRemoved, f.owner["B"], tr.ID); n != 1 {
		t.Fatalf("deleted notices: %d", n)
	}
	rj := f.transfer(id, p.ID, "A", "B", 5)
	if _, err := f.svc.ConfirmEntry(ctx, f.owner["B"], id, p.ID, rj.ID, Decision{Accept: false}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DeleteEntry(ctx, f.owner["A"], id, p.ID, rj.ID); err != nil {
		t.Fatal(err)
	}
	if k := kindsFor(t, f, rj.ID); len(k[notify.KindCircleTransferRemoved]) != 0 {
		t.Fatalf("a rejected transfer's removal was told: %v", k)
	}
}

func TestExpenseNoticeWindow(t *testing.T) {
	f := newFam(t, "A", "B")
	ctx := context.Background()
	id := f.circle("A", "B")
	p := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1})
	clock := time.Date(2026, 11, 15, 6, 0, 0, 0, time.UTC) // a 10-minute boundary
	f.svc.Now = func() time.Time { return clock }
	defer func() { f.svc.Now = nil }()
	toB := func() int64 {
		return count(t, f.st, "SELECT count(*) FROM notifications WHERE kind = 'circle_entry' AND user_id = $1 AND (payload->>'potId')::bigint = $2", f.owner["B"], p.ID)
	}
	e := f.expense(id, p.ID, "A", 100)
	clock = clock.Add(time.Minute)
	f.expense(id, p.ID, "A", 200)
	if n := toB(); n != 1 {
		t.Fatalf("two expenses in one window: %d notices", n)
	}
	clock = clock.Add(20 * time.Minute)
	if _, err := f.svc.UpdateEntry(ctx, f.owner["A"], id, p.ID, e.ID, EntryPatch{Note: ptr("x")}); err != nil {
		t.Fatal(err)
	}
	if n := toB(); n != 1 {
		t.Fatalf("a note edit told the others: %d", n)
	}
	if _, err := f.svc.UpdateEntry(ctx, f.owner["A"], id, p.ID, e.ID, EntryPatch{AmountMinor: ptr(int64(150))}); err != nil {
		t.Fatal(err)
	}
	if n := toB(); n != 2 {
		t.Fatalf("an amount edit in a new window: %d", n)
	}
}

func TestPendingTransfersLimit(t *testing.T) {
	f := newFam(t, "A", "B")
	ctx := context.Background()
	id := f.circle("A", "B")
	p := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1})
	var first Entry
	for i := range MaxPendingFrom {
		e := f.transfer(id, p.ID, "A", "B", 1)
		if i == 0 {
			first = e
		}
	}
	bID := f.hh["B"]
	limit := func(err error) {
		t.Helper()
		var le *access.LimitError
		if !errors.As(err, &le) || le.Kind != LimitPendingTransfers || le.Max != MaxPendingFrom {
			t.Fatalf("want the pending-transfers limit: %v", err)
		}
	}
	_, _, err := f.svc.CreateEntry(ctx, f.owner["A"], id, p.ID, EntryCreate{Kind: KindTransfer, FromHouseholdID: f.hh["A"], ToHouseholdID: &bID, AmountMinor: 1})
	limit(err)
	// B's transfers are not A's; an expense is not a transfer.
	f.transfer(id, p.ID, "B", "A", 1)
	f.expense(id, p.ID, "A", 1)
	// A rejected one goes back to pending on edit: over the limit again.
	if _, err := f.svc.ConfirmEntry(ctx, f.owner["B"], id, p.ID, first.ID, Decision{Accept: false}); err != nil {
		t.Fatal(err)
	}
	f.transfer(id, p.ID, "A", "B", 1)
	_, err = f.svc.UpdateEntry(ctx, f.owner["A"], id, p.ID, first.ID, EntryPatch{Note: ptr("qayta")})
	limit(err)
}

func TestConfirmInClosedPotAndArchivedCircle(t *testing.T) {
	f := newFam(t, "A", "B")
	ctx := context.Background()
	id := f.circle("A", "B")
	p := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1})
	t1 := f.transfer(id, p.ID, "A", "B", 10)
	t2 := f.transfer(id, p.ID, "A", "B", 20)
	if _, err := f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Closed: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if e, err := f.svc.ConfirmEntry(ctx, f.owner["B"], id, p.ID, t1.ID, Decision{Accept: true}); err != nil || e.ConfirmStatus != StatusConfirmed {
		t.Fatalf("decide in a closed pot: %+v %v", e, err)
	}
	if _, err := f.svc.Update(ctx, f.owner["A"], id, CirclePatch{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	_, err := f.svc.ConfirmEntry(ctx, f.owner["B"], id, p.ID, t2.ID, Decision{Accept: true})
	var ae *access.ArchivedError
	if !errors.As(err, &ae) || ae.Field != "circleId" {
		t.Fatalf("decide in an archived circle: %v", err)
	}
	if e, _ := f.svc.GetEntry(ctx, f.owner["B"], id, p.ID, t2.ID); e.CanConfirm {
		t.Fatal("canConfirm in an archived circle")
	}
	if o, _ := f.svc.Overview(ctx, f.owner["B"]); len(o.Awaiting) != 0 {
		t.Fatalf("overview offers an archived circle's transfer: %+v", o.Awaiting)
	}
}

// TestDepartedReceiver: a transfer to a household is still pending in a
// closed pot. The household cannot leave before deciding it (nobody could
// afterwards: TestLeaveWaitsForUnconfirmedTransfers); once it has, it may
// leave, is listed as departed (label only), and its people get 404.
func TestDepartedReceiver(t *testing.T) {
	f := newFam(t, "A", "B", "C")
	ctx := context.Background()
	id := f.circle("A", "B", "C")
	p := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1})
	tr := f.transfer(id, p.ID, "A", "B", 10)
	if _, err := f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Closed: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	wantReason(t, "leave with a transfer to decide", f.svc.Leave(ctx, f.owner["B"], id, f.hh["B"]), LeaveUnconfirmed)
	if _, err := f.svc.ConfirmEntry(ctx, f.owner["B"], id, p.ID, tr.ID, Decision{Accept: false}); err != nil {
		t.Fatalf("B rejects in a closed pot: %v", err)
	}
	if err := f.svc.Leave(ctx, f.owner["B"], id, f.hh["B"]); err != nil {
		t.Fatalf("leave with only closed pots: %v", err)
	}
	if err := f.svc.Leave(ctx, f.owner["C"], id, f.hh["C"]); err != nil { // no pot references C
		t.Fatal(err)
	}
	if e, err := f.svc.GetEntry(ctx, f.owner["A"], id, p.ID, tr.ID); err != nil || e.CanConfirm || e.ConfirmStatus != StatusRejected {
		t.Fatalf("entry after B left: %+v %v", e, err)
	}
	if o, _ := f.svc.Overview(ctx, f.owner["B"]); len(o.Awaiting) != 0 || len(o.Positions) != 0 {
		t.Fatalf("B's overview: %+v", o)
	}
	_, err := f.svc.ConfirmEntry(ctx, f.owner["B"], id, p.ID, tr.ID, Decision{Accept: true})
	wantErr(t, "B decides after leaving", err, access.ErrNotFound)
	_, err = f.svc.Get(ctx, f.owner["B"], id)
	wantErr(t, "B reads the circle", err, access.ErrNotFound)
	c, err := f.svc.Get(ctx, f.owner["A"], id)
	if err != nil {
		t.Fatal(err)
	}
	want := []Household{
		{HouseholdID: f.hh["A"], Label: "Oila A", IsAdmin: true, IsMine: true, Active: true},
		{HouseholdID: f.hh["B"], Label: "Oila B"},
	}
	if len(c.Households) != 2 || c.Households[0] != want[0] || c.Households[1] != want[1] {
		t.Fatalf("households: %+v", c.Households)
	}
	if cs, _ := f.svc.List(ctx, f.owner["A"]); len(cs) != 1 || len(cs[0].Households) != 2 || cs[0].Households[1].Active {
		t.Fatalf("list: %+v", cs)
	}
	// A pot cannot take a departed household, nor reopen with one.
	_, err = f.svc.CreatePot(ctx, f.owner["A"], id, PotCreate{Kind: KindEvent, Title: "T", HouseholdID: f.hh["A"],
		Members: []Member{{f.hh["A"], 1}, {f.hh["B"], 1}}})
	wantErr(t, "pot with a departed household", err, access.ErrNotFound)
	_, err = f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Closed: ptr(false)})
	wantReason(t, "reopen", err, ReopenMemberLeft)
}

// waitForLockWaiter returns once some session waits for an advisory lock.
func waitForLockWaiter(t *testing.T, st *store.Store) {
	t.Helper()
	for range 500 {
		if count(t, st, "SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted") > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("nobody waits for the lock")
}

// holdLock runs fn as the owner in a transaction that first holds the
// advisory lock (class, key), commits after the caller's step started
// waiting for it, and returns the step's error.
func holdLock(t *testing.T, st *store.Store, class int32, key int64, change string, args []any, step func() error) error {
	t.Helper()
	ctx := context.Background()
	tx, err := st.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1::int, $2::int)", class, int32(key&0x7fffffff)); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, change, args...); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- step() }()
	waitForLockWaiter(t, st)
	if err := tx.Commit(ctx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
		t.Fatal(err)
	}
	return <-done
}

// TestLockRaces: a household leaving while a pot is created with it, and a
// pot closing while an entry is recorded: the waiting step sees the other's
// result after the lock.
func TestLockRaces(t *testing.T) {
	f := newFam(t, "A", "B", "C")
	ctx := context.Background()
	id := f.circle("A", "B", "C")
	err := holdLock(t, f.st, access.LockClassCircle, id,
		"UPDATE circle_households SET left_at = now() WHERE circle_id = $1 AND household_id = $2", []any{id, f.hh["C"]},
		func() error {
			_, err := f.svc.CreatePot(ctx, f.owner["A"], id, PotCreate{Kind: KindEvent, Title: "T", HouseholdID: f.hh["A"],
				Members: []Member{{f.hh["A"], 1}, {f.hh["C"], 1}}})
			return err
		})
	wantErr(t, "create pot racing a leave", err, access.ErrNotFound)

	p := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1})
	err = holdLock(t, f.st, access.LockClassPot, p.ID,
		"UPDATE circle_pots SET closed_at = now() WHERE id = $1", []any{p.ID},
		func() error {
			_, _, err := f.svc.CreateEntry(ctx, f.owner["A"], id, p.ID, EntryCreate{Kind: KindExpense, FromHouseholdID: f.hh["A"], AmountMinor: 5})
			return err
		})
	var ae *access.ArchivedError
	if !errors.As(err, &ae) || ae.Field != "potId" {
		t.Fatalf("create entry racing a close: %v", err)
	}
	if n := count(t, f.st, "SELECT count(*) FROM circle_pot_entries WHERE pot_id = $1", p.ID); n != 0 {
		t.Fatalf("an entry in the closed pot: %d", n)
	}
	// Members changed while a household leaves: the update waits and fails.
	p2 := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1})
	f.join(id, "C")
	err = holdLock(t, f.st, access.LockClassCircle, id,
		"UPDATE circle_households SET left_at = now() WHERE circle_id = $1 AND household_id = $2", []any{id, f.hh["C"]},
		func() error {
			_, err := f.svc.UpdatePot(ctx, f.owner["A"], id, p2.ID, PotPatch{Members: &[]Member{{f.hh["A"], 1}, {f.hh["B"], 1}, {f.hh["C"], 1}}})
			return err
		})
	wantErr(t, "members racing a leave", err, access.ErrNotFound)
}

// TestGuardTriggers: what RLS cannot express, as the application role.
func TestGuardTriggers(t *testing.T) {
	f := newFam(t, "A", "B", "C")
	ctx := context.Background()
	id := f.circle("A", "B", "C")
	asUser := func(user int64, sql string, args ...any) error {
		return f.st.WithUser(ctx, user, func(tx *store.Tx) error {
			_, err := tx.Raw.Exec(ctx, sql, args...)
			return err
		})
	}
	isAdmin := func(h int64) bool {
		return count(t, f.st, "SELECT count(*) FROM circle_households WHERE circle_id = $1 AND household_id = $2 AND is_admin", id, h) == 1
	}
	if err := asUser(f.owner["B"], "UPDATE circle_households SET is_admin = true WHERE circle_id = $1 AND household_id = $2", id, f.hh["B"]); err == nil || isAdmin(f.hh["B"]) {
		t.Fatalf("self-promotion: %v", err)
	}
	if err := asUser(f.owner["B"], "UPDATE circle_households SET label = 'Biz' WHERE circle_id = $1 AND household_id = $2", id, f.hh["B"]); err != nil {
		t.Fatalf("own label: %v", err)
	}
	if err := f.svc.Leave(ctx, f.owner["C"], id, f.hh["C"]); err != nil {
		t.Fatal(err)
	}
	if err := asUser(f.owner["A"], "UPDATE circle_households SET left_at = NULL WHERE circle_id = $1 AND household_id = $2", id, f.hh["C"]); err == nil {
		t.Fatal("the admin brought back a household that left")
	}
	p := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1})
	tr := f.transfer(id, p.ID, "A", "B", 100)
	if _, err := f.svc.ConfirmEntry(ctx, f.owner["B"], id, p.ID, tr.ID, Decision{Accept: true}); err != nil {
		t.Fatal(err)
	}
	if err := asUser(f.owner["A"], "UPDATE circle_pot_entries SET amount_minor = 999 WHERE id = $1", tr.ID); err == nil {
		t.Fatal("the amount of a confirmed transfer changed without asking again")
	}
	if err := asUser(f.owner["A"], "UPDATE circle_pot_entries SET amount_minor = 999, confirm_status = 'pending' WHERE id = $1", tr.ID); err != nil {
		t.Fatalf("with the reset: %v", err)
	}
}
