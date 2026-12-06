package notify_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

// isDoc reports the document kinds.
func isDoc(kind string) bool {
	return kind == notify.KindExportCSV || kind == notify.KindHouseholdBackup
}

// A queue of slow documents (each upload hangs) must not hold back ordinary
// messages: Run delivers them in their own lane, one claim at a time, so a
// hung upload leases one row for the short document lease only.
func TestDocumentsDoNotDelayMessages(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	t.Cleanup(func() { reset(t, st) })
	f := newFx(t, "Asia/Tashkent")
	// 25 exports queued earlier than the confirmation request.
	for i := range 25 {
		exec(t, st, `INSERT INTO notifications (household_id, user_id, kind, payload, dedupe_key, send_after)
			VALUES ($1, $2, 'export_csv', '{}', $3, now() - interval '1 hour')`, f.hh, f.ownerUser, fmt.Sprintf("export_csv:test:%d", i))
	}
	tr := f.toWife(7)
	confirmID, _, _ := rowOf(t, st, tr.ID)

	release := make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	fk := &fake{}
	// Every document upload hangs until release (or the scheduler stops).
	n := &laneNotifier{fk: fk, release: release}
	s := &notify.Scheduler{Store: st, Notifier: n, Now: testdb.Clock(t, st)}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { s.Run(ctx, 50*time.Millisecond); close(done) }()
	defer func() {
		cancel()
		once.Do(func() { close(release) })
		<-done
	}()

	deadline := time.Now().Add(10 * time.Second)
	for fk.count(confirmID) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the confirmation request waited behind the documents")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Exactly one document is in flight; the others are not leased.
	leased := func() int64 {
		return scalar(t, st, "SELECT count(*) FROM notifications WHERE kind = 'export_csv' AND attempts > 0")
	}
	for leased() == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the document lane never started")
		}
		time.Sleep(20 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond) // a few more ticks
	if n := leased(); n != 1 {
		t.Fatalf("%d documents leased at once", n)
	}
	// The in-flight one is leased for the document lease (1 × 60 s + 1 min),
	// not a whole batch of documents.
	if late := scalar(t, st, "SELECT count(*) FROM notifications WHERE kind = 'export_csv' AND attempts > 0 AND send_after > now() + interval '3 minutes'"); late != 0 {
		t.Fatal("a document is leased for longer than the document lease")
	}
}

// laneNotifier blocks documents until release, outside the fake's lock.
type laneNotifier struct {
	fk      *fake
	release chan struct{}
}

func (l *laneNotifier) Enabled() bool { return true }

func (l *laneNotifier) Notify(ctx context.Context, n notify.Notification) error {
	if isDoc(n.Kind) {
		select {
		case <-l.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	l.fk.mu.Lock()
	l.fk.got = append(l.fk.got, n)
	l.fk.mu.Unlock()
	return nil
}

// The message lane never claims documents, however many are older; the
// document lane claims one at a time.
func TestLanesClaimApart(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	t.Cleanup(func() { reset(t, st) })
	f := newFx(t, "Asia/Tashkent")
	for i := range 30 {
		exec(t, st, `INSERT INTO notifications (household_id, user_id, kind, payload, dedupe_key, send_after)
			VALUES ($1, $2, 'household_backup', '{}', $3, now() - interval '1 hour')`, f.hh, f.ownerUser, fmt.Sprintf("household_backup:test:%d", i))
	}
	tr := f.toWife(8)
	id, _, _ := rowOf(t, st, tr.ID)
	fk := &fake{}
	clk := &clock{t: testdb.Now(t, st).Add(time.Second)}
	s := &notify.Scheduler{Store: st, Notifier: fk, Now: clk.now}
	if sent, _, err := s.DeliverLane(context.Background(), notify.LaneMessages); err != nil || sent != 1 || fk.count(id) != 1 {
		t.Fatalf("message lane: %d %v %+v", sent, err, fk.got)
	}
	for _, n := range fk.got {
		if isDoc(n.Kind) {
			t.Fatalf("the message lane sent a document: %+v", n)
		}
	}
	fk.got = nil
	if sent, failed, err := s.DeliverLane(context.Background(), notify.LaneDocuments); err != nil || sent+failed != 1 {
		t.Fatalf("document lane: %d+%d %v", sent, failed, err)
	}
}

// One pending CSV export per user and household: repeats while it waits
// queue nothing; once it is sent (or given up) a new request queues again.
func TestExportCSVOnePending(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	t.Cleanup(func() { reset(t, st) })
	f := newFx(t, "Asia/Tashkent")
	ctx := context.Background()
	svc := &planning.Service{Store: st, Now: testdb.Clock(t, st)}
	from, to := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	count := func() int64 {
		return scalar(t, st, "SELECT count(*) FROM notifications WHERE kind = 'export_csv' AND user_id = $1", f.ownerUser)
	}
	for range 3 {
		if err := svc.SendTransactionsCSV(ctx, f.ownerUser, f.hh, from, to); err != nil {
			t.Fatal(err)
		}
	}
	if n := count(); n != 1 {
		t.Fatalf("%d exports pending for one user", n)
	}
	// Another member of the household has their own.
	if err := svc.SendTransactionsCSV(ctx, f.wifeUsr, f.hh, from, to); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, st, "SELECT count(*) FROM notifications WHERE kind = 'export_csv' AND user_id = $1", f.wifeUsr); n != 1 {
		t.Fatalf("the adult's export: %d", n)
	}
	fk := &fake{}
	clk := &clock{t: testdb.Now(t, st).Add(time.Second)}
	s := &notify.Scheduler{Store: st, Notifier: fk, Now: clk.now}
	for range 3 {
		if _, _, err := s.Deliver(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(fk.got) != 2 {
		t.Fatalf("delivered: %+v", fk.got)
	}
	// Sent: the next request queues.
	if err := svc.SendTransactionsCSV(ctx, f.ownerUser, f.hh, from, to); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 2 {
		t.Fatalf("after delivery: %d", n)
	}
	// Given up (a permanent failure): the key is free again too.
	fk.fail = func(notify.Notification) error { return fmt.Errorf("refused: %w", notify.ErrPermanent) }
	clk.t = clk.t.Add(time.Second)
	_, _, _ = s.Deliver(ctx)
	if err := svc.SendTransactionsCSV(ctx, f.ownerUser, f.hh, from, to); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 3 {
		t.Fatalf("after a permanent failure: %d", n)
	}
	// Out of attempts after a crash on the last one (lease expired, never
	// recorded): Cleanup frees the key.
	exec(t, st, "UPDATE notifications SET attempts = $1, send_after = now() - interval '1 minute' WHERE kind = 'export_csv' AND user_id = $2 AND sent_at IS NULL",
		notify.DefaultMaxAttempts, f.ownerUser)
	s.Now = testdb.Clock(t, st)
	if _, err := s.Cleanup(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.SendTransactionsCSV(ctx, f.ownerUser, f.hh, from, to); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 4 {
		t.Fatalf("after exhausted attempts: %d", n)
	}
}

// /nusxa goes through the outbox: one pending per owner and household, and
// the recipient must still be an owner at delivery.
func TestRequestBackupQueued(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	t.Cleanup(func() { reset(t, st) })
	f := newFx(t, "Asia/Tashkent")
	ctx := context.Background()
	svc := &planning.Service{Store: st, Now: testdb.Clock(t, st)}
	if q, err := svc.RequestBackup(ctx, f.ownerUser, f.hh); err != nil || !q {
		t.Fatalf("first: %v %v", q, err)
	}
	if q, err := svc.RequestBackup(ctx, f.ownerUser, f.hh); err != nil || q {
		t.Fatalf("repeat while pending: %v %v", q, err)
	}
	if _, err := svc.RequestBackup(ctx, f.wifeUsr, f.hh); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("an adult: %v", err)
	}
	other := newFx(t, "Asia/Tashkent")
	if _, err := svc.RequestBackup(ctx, other.ownerUser, f.hh); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("another household's owner: %v", err)
	}
	r := rows(t, st, f.hh, notify.KindHouseholdBackup)
	if len(r) != 1 || r[0].UserID == nil || *r[0].UserID != f.ownerUser || r[0].Key != planning.PendingKey(notify.KindHouseholdBackup, f.hh) {
		t.Fatalf("rows: %+v", r)
	}
	// No longer an owner by delivery: dropped, nothing sent, the key freed.
	exec(t, st, "UPDATE memberships SET role = 'owner' WHERE id = $1", f.wife)
	exec(t, st, "UPDATE memberships SET role = 'adult' WHERE id = $1", f.owner)
	fk := &fake{}
	clk := &clock{t: testdb.Now(t, st).Add(time.Second)}
	s := &notify.Scheduler{Store: st, Notifier: fk, Now: clk.now}
	if _, _, err := s.Deliver(ctx); err != nil {
		t.Fatal(err)
	}
	if len(fk.got) != 0 {
		t.Fatalf("delivered to a former owner: %+v", fk.got)
	}
	if q, err := svc.RequestBackup(ctx, f.wifeUsr, f.hh); err != nil || !q {
		t.Fatalf("the new owner: %v %v", q, err)
	}
	clk.t = clk.t.Add(time.Second)
	if _, _, err := s.Deliver(ctx); err != nil {
		t.Fatal(err)
	}
	if len(fk.got) != 1 || fk.got[0].UserID != f.wifeUsr || fk.got[0].Kind != notify.KindHouseholdBackup {
		t.Fatalf("delivered: %+v", fk.got)
	}
}
