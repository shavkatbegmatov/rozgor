package notify_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

// Telegram is called outside any database transaction: a slow send must not
// pin a pool connection (or hold row locks) for its duration.
func TestDeliverHoldsNoTransactionWhileSending(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	f := newFx(t, "Asia/Tashkent")
	ctx := context.Background()
	for range 3 {
		f.toWife(1)
	}
	var inTx []int64
	fk := &fake{fail: func(notify.Notification) error {
		inTx = append(inTx, scalar(t, st, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND pid <> pg_backend_pid() AND state LIKE 'idle in transaction%'`))
		return nil
	}}
	clk := &clock{t: testdb.Now(t, st).Add(time.Second)}
	s := &notify.Scheduler{Store: st, Notifier: fk, Now: clk.now}
	if sent, _, err := s.Deliver(ctx); sent != 3 || err != nil {
		t.Fatalf("delivered %d %v", sent, err)
	}
	for i, n := range inTx {
		if n != 0 {
			t.Fatalf("send %d ran with %d open transactions", i+1, n)
		}
	}
}

// A batch cut short (a deploy cancels the scheduler mid-batch) keeps what it
// already sent: only the row in flight may go out again, after its lease.
func TestDeliverCancelledMidBatch(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	f := newFx(t, "Asia/Tashkent")
	var ids []int64
	for i := range 5 {
		tr := f.toWife(int64(10 + i))
		id, _, _ := rowOf(t, st, tr.ID)
		ids = append(ids, id)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	calls := 0
	fk := &fake{fail: func(notify.Notification) error {
		calls++
		if calls == 3 {
			cancel() // shutting down while Telegram is answering
			return context.Canceled
		}
		return nil
	}}
	clk := &clock{t: testdb.Now(t, st).Add(time.Second)}
	s := &notify.Scheduler{Store: st, Notifier: fk, Now: clk.now, Lease: 10 * time.Minute}
	sent, _, err := s.Deliver(ctx)
	if sent != 2 || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled batch: sent %d, %v", sent, err)
	}
	state := func(id int64) (sentAt bool, attempts int64, leased bool) {
		var s *time.Time
		var a int32
		var after time.Time
		if err := st.Pool.QueryRow(context.Background(), "SELECT sent_at, attempts, send_after FROM notifications WHERE id = $1", id).Scan(&s, &a, &after); err != nil {
			t.Fatal(err)
		}
		return s != nil, int64(a), after.After(clk.t)
	}
	for i, id := range ids {
		sentAt, attempts, leased := state(id)
		switch {
		case i < 2 && (!sentAt || attempts != 1):
			t.Fatalf("row %d: sent %v attempts %d — a sent message was not recorded", i, sentAt, attempts)
		case i == 2 && (sentAt || !leased):
			t.Fatalf("in-flight row: sent %v leased %v", sentAt, leased)
		case i > 2 && (sentAt || attempts != 0 || leased):
			t.Fatalf("untried row %d: sent %v attempts %d leased %v — not given back", i, sentAt, attempts, leased)
		}
	}

	// The next run (another instance) sends the untried rows only.
	fk.fail = nil
	if sent, _, err := s.Deliver(context.Background()); sent != 2 || err != nil {
		t.Fatalf("next run: %d %v", sent, err)
	}
	// After the lease the in-flight row is tried once more; nothing else.
	clk.t = clk.t.Add(11 * time.Minute)
	if sent, _, err := s.Deliver(context.Background()); sent != 1 || err != nil {
		t.Fatalf("after the lease: %d %v", sent, err)
	}
	if sent, _, _ := s.Deliver(context.Background()); sent != 0 {
		t.Fatalf("delivered again: %d", sent)
	}
	for i, id := range ids {
		want := 1
		if i == 2 {
			want = 2
		}
		if got := fk.count(id); got != want {
			t.Fatalf("row %d sent %d times, want %d", i, got, want)
		}
	}
}

// A claimed row is leased: another runner does not see it until the lease
// ends, even when the first runner never records an outcome (it crashed).
func TestDeliverLeaseHidesClaimedRows(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	f := newFx(t, "Asia/Tashkent")
	tr := f.toWife(3)
	id, _, _ := rowOf(t, st, tr.ID)
	clk := &clock{t: testdb.Now(t, st).Add(time.Second)}
	crashed := &fake{fail: func(notify.Notification) error {
		// Simulate a crash between send and mark: the lease stays.
		panic("crash")
	}}
	s := &notify.Scheduler{Store: st, Notifier: crashed, Now: clk.now, Lease: 5 * time.Minute}
	func() {
		defer func() { _ = recover() }()
		_, _, _ = s.Deliver(context.Background())
	}()
	other := &fake{}
	s2 := &notify.Scheduler{Store: st, Notifier: other, Now: clk.now, Lease: 5 * time.Minute}
	if sent, _, _ := s2.Deliver(context.Background()); sent != 0 {
		t.Fatal("a leased row was sent by another runner")
	}
	clk.t = clk.t.Add(6 * time.Minute)
	if sent, _, err := s2.Deliver(context.Background()); sent != 1 || err != nil || other.count(id) != 1 {
		t.Fatalf("after the lease: %d %v", sent, err)
	}
}

// Every kind is re-checked at delivery: the recipient must still be an
// active member whose role can read the ledger.
func TestDeliverRechecksRecipient(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	f := newFx(t, "Asia/Tashkent")
	ctx := context.Background()
	clk := &clock{t: testdb.Now(t, st).Add(time.Second)}
	fk := &fake{}
	s := &notify.Scheduler{Store: st, Notifier: fk, Now: clk.now}

	// The author of a rejected transaction left the household before delivery.
	tr := f.toWife(4)
	if _, err := f.svc.ConfirmTransaction(ctx, f.wifeUsr, f.hh, tr.ID, false); err != nil {
		t.Fatal(err)
	}
	// The wife is asked about another transfer, then becomes a child: from
	// 6-bosqich a child is still asked about a transfer into its own wallet.
	five := f.toWife(5)
	// She was also asked about an internal-debt expense paid from the
	// owner's cash for her: as a child she cannot see it, so it is dropped.
	food := scalar(t, st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'food'", f.hh)
	if _, _, err := f.svc.CreateTransaction(ctx, f.ownerUser, f.hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 6, AccountID: f.ownerCash, CategoryID: food, MemberID: &f.wife, InternalDebt: ledger.InternalLend,
	}); err != nil {
		t.Fatal(err)
	}
	exec(t, st, "UPDATE memberships SET role = 'child' WHERE id = $1", f.wife)
	// The author leaves (another owner stays: a household keeps one).
	boss := scalar(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'B') RETURNING id", tgSeq.Add(1))
	exec(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', 'B')", f.hh, boss)
	exec(t, st, "UPDATE memberships SET left_at = now() WHERE id = $1", f.owner)
	if sent, _, err := s.Deliver(ctx); sent != 1 || err != nil || len(fk.got) != 1 || fk.got[0].UserID != f.wifeUsr ||
		!strings.Contains(string(fk.got[0].Payload), `"transactionId": `+strconv.FormatInt(five.ID, 10)) {
		t.Fatalf("delivered %d (want only the child's own transfer): %v %+v", sent, err, fk.got)
	}
	if n := scalar(t, st, "SELECT count(*) FROM notifications WHERE last_error LIKE 'dropped%'"); n != 3 {
		t.Fatalf("dropped: %d", n)
	}
}

// TestChildRecipientRules (6-bosqich): of every notification kind, a child
// receives only the confirmation request of a transfer into its own wallet.
// Each row is queued for the child directly (as if its role changed after
// the row was queued) and must be dropped at delivery.
func TestChildRecipientRules(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	f := newFx(t, "Asia/Tashkent")
	ctx := context.Background()
	tr := f.toWife(7) // queues the confirmation request while she is an adult
	exec(t, st, "UPDATE memberships SET role = 'child' WHERE id = $1", f.wife)
	kinds := []string{
		notify.KindConfirmRejected, notify.KindDebtDue, notify.KindDebtPlan,
		notify.KindUtilityBill, notify.KindUtilityReading, notify.KindRecurringDue, notify.KindUtilityAnomaly, notify.KindReadingPhoto,
		notify.KindBudgetAlert, notify.KindWeeklyDigest, notify.KindMonthlyReport, notify.KindHouseholdBackup, notify.KindExportCSV,
		notify.KindCircleEntry, notify.KindCircleTransferRequest, notify.KindCircleTransferRejected, notify.KindCircleFundDue, notify.KindCircleTransferRemoved,
	}
	for i, k := range kinds {
		exec(t, st, `INSERT INTO notifications (household_id, user_id, kind, payload, dedupe_key, send_after)
			VALUES ($1, $2, $3, $4::jsonb, $5, now() - interval '1 minute')`, f.hh, f.wifeUsr, k,
			`{"householdId": `+strconv.FormatInt(f.hh, 10)+`, "transactionId": `+strconv.FormatInt(tr.ID, 10)+`}`, "child-test:"+strconv.Itoa(i))
	}
	fk := &fake{}
	dbNow := testdb.Clock(t, st)
	s := &notify.Scheduler{Store: st, Notifier: fk, Now: func() time.Time { return dbNow().Add(time.Second) }}
	for range 3 { // the document lane claims one row at a time
		for _, lane := range []notify.Lane{notify.LaneMessages, notify.LaneDocuments} {
			if _, _, err := s.DeliverLane(ctx, lane); err != nil {
				t.Fatal(err)
			}
		}
	}
	if len(fk.got) != 1 || fk.got[0].Kind != notify.KindConfirmRequest || fk.got[0].UserID != f.wifeUsr {
		t.Fatalf("delivered to the child: %+v", fk.got)
	}
	if n := scalar(t, st, "SELECT count(*) FROM notifications WHERE user_id = $1 AND last_error LIKE 'dropped%'", f.wifeUsr); n != int64(len(kinds)) {
		t.Fatalf("dropped %d of %d other kinds", n, len(kinds))
	}
}

// Debt reminders go only to someone who can read the ledger: a responsible
// member who cannot (child) is skipped for the creator.
func TestRemindersSkipChildRecipients(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	f := newFx(t, "Asia/Tashkent")
	ctx := context.Background()
	d, err := f.svc.CreateDebt(ctx, f.ownerUser, f.hh, ledger.DebtCreate{
		Direction: ledger.DebtLent, MemberID: &f.wife, DueOn: date("2030-03-10"), OpenedOn: date("2030-01-01"),
		Counterparty: &ledger.CounterpartyInput{Name: ptr("Akmal")},
		Initial:      &ledger.DebtInitial{AmountMinor: 100, AccountID: f.ownerCash},
	})
	if err != nil {
		t.Fatal(err)
	}
	exec(t, st, "UPDATE memberships SET role = 'child' WHERE id = $1", f.wife)
	clk := &clock{t: utc("2030-03-10T04:00:00Z")}
	s := &notify.Scheduler{Store: st, Now: clk.now}
	if n, err := s.EnqueueReminders(ctx); err != nil || n != 1 {
		t.Fatalf("enqueued %d %v", n, err)
	}
	if u := scalar(t, st, "SELECT user_id FROM notifications WHERE (payload->>'debtId')::bigint = $1", d.ID); u != f.ownerUser {
		t.Fatalf("reminder to user %d, want the creator %d", u, f.ownerUser)
	}
	// Nobody who can read the ledger: no reminder at all (the creator left;
	// another owner stays, but reminders go to the debt's people only).
	reset(t, st)
	boss := scalar(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'B') RETURNING id", tgSeq.Add(1))
	exec(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', 'B')", f.hh, boss)
	exec(t, st, "UPDATE memberships SET left_at = now() WHERE id = $1", f.owner)
	if n, err := s.EnqueueReminders(ctx); err != nil || n != 0 {
		t.Fatalf("enqueued %d for children: %v", n, err)
	}
}
