package notify_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

func TestMain(m *testing.M) { os.Exit(testdb.Run(m, "notify")) }

var tgSeq atomic.Int64

func init() { tgSeq.Store(8_100_000) }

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

// fx: a household with its owner and a second real member (wife), each
// with a personal cash account.
type fx struct {
	t                  *testing.T
	st                 *store.Store
	svc                *ledger.Service
	hh                 int64
	owner, wife        int64 // member ids
	ownerUser, wifeUsr int64
	ownerTg, wifeTg    int64
	ownerCash, wifeAcc int64
	tz                 string
}

func newFx(t *testing.T, tz string) *fx {
	t.Helper()
	st := testdb.Store(t)
	f := &fx{t: t, st: st, svc: &ledger.Service{Store: st, Now: testdb.Clock(t, st)}, tz: tz}
	f.ownerTg, f.wifeTg = tgSeq.Add(1), tgSeq.Add(1)
	f.ownerUser = scalar(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'Ota') RETURNING id", f.ownerTg)
	f.wifeUsr = scalar(t, st, "INSERT INTO users (telegram_id, first_name, locale) VALUES ($1, 'Ona', 'ru') RETURNING id", f.wifeTg)
	f.hh = scalar(t, st, "INSERT INTO households (name, base_currency, timezone, created_by) VALUES ('Uy', 'UZS', $1, $2) RETURNING id", tz, f.ownerUser)
	f.owner = scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', 'Ota') RETURNING id", f.hh, f.ownerUser)
	f.wife = scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'adult', 'Ona') RETURNING id", f.hh, f.wifeUsr)
	exec(t, st, "SELECT seed_household_defaults($1, $2)", f.hh, f.owner)
	exec(t, st, "SELECT seed_member_defaults($1, $2)", f.hh, f.wife)
	f.ownerCash = scalar(t, st, "SELECT id FROM accounts WHERE household_id = $1 AND owner_member_id = $2", f.hh, f.owner)
	f.wifeAcc = scalar(t, st, "SELECT id FROM accounts WHERE household_id = $1 AND owner_member_id = $2", f.hh, f.wife)
	return f
}

func (f *fx) toWife(amount int64) ledger.Transaction {
	f.t.Helper()
	tr, _, err := f.svc.CreateTransaction(context.Background(), f.ownerUser, f.hh, ledger.NewTransaction{
		Type: ledger.TypeTransfer, AmountMinor: amount, AccountID: f.ownerCash, ToAccountID: f.wifeAcc,
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return tr
}

// fake records deliveries; fail decides the error per attempt.
type fake struct {
	mu   sync.Mutex
	off  bool
	got  []notify.Notification
	fail func(n notify.Notification) error
}

func (f *fake) Enabled() bool { return !f.off }

func (f *fake) Notify(_ context.Context, n notify.Notification) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, n)
	if f.fail != nil {
		return f.fail(n)
	}
	return nil
}

func (f *fake) count(id int64) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, g := range f.got {
		if g.ID == id {
			n++
		}
	}
	return n
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func reset(t *testing.T, st *store.Store) { exec(t, st, "DELETE FROM notifications") }

func rowOf(t *testing.T, st *store.Store, txID int64) (id int64, attempts int64, sent bool) {
	t.Helper()
	var sentAt *time.Time
	var a int32
	if err := st.Pool.QueryRow(context.Background(), `SELECT id, attempts, sent_at FROM notifications
		WHERE kind = 'confirm_request' AND (payload->>'transactionId')::bigint = $1 ORDER BY id DESC LIMIT 1`, txID).Scan(&id, &a, &sentAt); err != nil {
		t.Fatal(err)
	}
	return id, int64(a), sentAt != nil
}

func TestOutboxDelivery(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	f := newFx(t, "Asia/Tashkent")
	ctx := context.Background()
	clk := &clock{t: testdb.Now(t, st).Add(time.Second)}

	tr := f.toWife(100)
	id, attempts, sent := rowOf(t, st, tr.ID)
	var raw []byte
	if err := st.Pool.QueryRow(ctx, "SELECT payload FROM notifications WHERE id = $1", id).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var p notify.ConfirmRequestPayload
	if err := json.Unmarshal(raw, &p); err != nil || p.TransactionID != tr.ID || p.ConfirmMemberID != f.wife || p.AuthorMemberID != f.owner ||
		p.AmountMinor != 100 || p.Reason != "created" || p.HouseholdID != f.hh || p.Type != "transfer" {
		t.Fatalf("payload %s: %+v %v", raw, p, err)
	}
	if attempts != 0 || sent {
		t.Fatalf("fresh row: %d %v", attempts, sent)
	}

	// Disabled: nothing is claimed, the row waits.
	for _, n := range []notify.Notifier{nil, notify.Disabled{}, &fake{off: true}} {
		s := &notify.Scheduler{Store: st, Notifier: n, Now: clk.now}
		if sent, failed, err := s.Deliver(ctx); sent+failed != 0 || err != nil {
			t.Fatalf("disabled delivered: %d %d %v", sent, failed, err)
		}
	}
	if _, a, s := rowOf(t, st, tr.ID); a != 0 || s {
		t.Fatalf("disabled touched the row: %d %v", a, s)
	}

	// First attempt fails, the retry waits for the backoff, then succeeds once.
	fk := &fake{fail: func(n notify.Notification) error {
		if n.Attempt == 1 {
			return errors.New("telegram: 502")
		}
		return nil
	}}
	s := &notify.Scheduler{Store: st, Notifier: fk, Now: clk.now}
	if sent, failed, err := s.Deliver(ctx); sent != 0 || failed != 1 || err != nil {
		t.Fatalf("first attempt: %d %d %v", sent, failed, err)
	}
	var lastErr string
	var sendAfter time.Time
	if err := st.Pool.QueryRow(ctx, "SELECT attempts, last_error, send_after FROM notifications WHERE id = $1", id).Scan(&attempts, &lastErr, &sendAfter); err != nil {
		t.Fatal(err)
	}
	if attempts != 1 || lastErr != "telegram: 502" || !sendAfter.Equal(clk.t.Add(notify.Backoff(1)).Truncate(time.Microsecond)) {
		t.Fatalf("after failure: %d %q %v", attempts, lastErr, sendAfter)
	}
	if sent, failed, _ := s.Deliver(ctx); sent+failed != 0 {
		t.Fatal("retried before the backoff")
	}
	clk.t = clk.t.Add(61 * time.Second)
	if sent, failed, err := s.Deliver(ctx); sent != 1 || failed != 0 || err != nil {
		t.Fatalf("retry: %d %d %v", sent, failed, err)
	}
	if sent, failed, _ := s.Deliver(ctx); sent+failed != 0 || fk.count(id) != 2 {
		t.Fatalf("delivered more than once: %d", fk.count(id))
	}
	last := fk.got[len(fk.got)-1]
	if last.UserID != f.wifeUsr || last.TelegramID != f.wifeTg || last.Locale != "ru" || last.Kind != notify.KindConfirmRequest || last.Attempt != 2 || last.HouseholdID != f.hh {
		t.Fatalf("notification: %+v", last)
	}

	// Permanent failure: given up at once.
	tr2 := f.toWife(5)
	id2, _, _ := rowOf(t, st, tr2.ID)
	fk.fail = func(notify.Notification) error {
		return errors.Join(notify.ErrPermanent, errors.New("bot was blocked by the user"))
	}
	clk.t = testdb.Now(t, st).Add(time.Second)
	if _, failed, _ := s.Deliver(ctx); failed != 1 {
		t.Fatalf("permanent: %d", failed)
	}
	clk.t = clk.t.Add(3 * time.Hour)
	if sent, failed, _ := s.Deliver(ctx); sent+failed != 0 || fk.count(id2) != 1 {
		t.Fatalf("permanent retried: %d", fk.count(id2))
	}
	if a := scalar(t, st, "SELECT attempts FROM notifications WHERE id = $1", id2); a != notify.DefaultMaxAttempts {
		t.Fatalf("attempts after permanent: %d", a)
	}

	// Retries stop after MaxAttempts.
	tr3 := f.toWife(6)
	id3, _, _ := rowOf(t, st, tr3.ID)
	exec(t, st, "UPDATE notifications SET attempts = $2 WHERE id = $1", id3, notify.DefaultMaxAttempts-1)
	fk.fail = func(notify.Notification) error { return errors.New("down") }
	if _, failed, _ := s.Deliver(ctx); failed != 1 {
		t.Fatal("last attempt not made")
	}
	clk.t = clk.t.Add(2 * time.Hour)
	if sent, failed, _ := s.Deliver(ctx); sent+failed != 0 {
		t.Fatal("attempted beyond the maximum")
	}

	// Stale rows are dropped, not sent: a decided transaction, and an older
	// request superseded by a newer one (the amount changed).
	fk.fail = nil
	tr4 := f.toWife(7)
	if _, err := f.svc.ConfirmTransaction(ctx, f.wifeUsr, f.hh, tr4.ID, true); err != nil {
		t.Fatal(err)
	}
	tr5 := f.toWife(8)
	old5, _, _ := rowOf(t, st, tr5.ID)
	if _, err := f.svc.UpdateTransaction(ctx, f.ownerUser, f.hh, tr5.ID, ledger.TransactionPatch{AmountMinor: ptr[int64](9)}); err != nil {
		t.Fatal(err)
	}
	new5, _, _ := rowOf(t, st, tr5.ID)
	clk.t = testdb.Now(t, st).Add(time.Second)
	before := len(fk.got)
	if sent, _, err := s.Deliver(ctx); sent != 1 || err != nil {
		t.Fatalf("stale run: %d %v", sent, err)
	}
	if len(fk.got) != before+1 || fk.got[before].ID != new5 || fk.count(old5) != 0 {
		t.Fatalf("delivered %+v, want only %d", fk.got[before:], new5)
	}
	if n := scalar(t, st, "SELECT count(*) FROM notifications WHERE sent_at IS NOT NULL AND last_error LIKE 'dropped%'"); n != 2 {
		t.Fatalf("dropped rows: %d", n)
	}

	// Rejection: the author's notification goes out.
	tr6 := f.toWife(10)
	if _, err := f.svc.ConfirmTransaction(ctx, f.wifeUsr, f.hh, tr6.ID, false); err != nil {
		t.Fatal(err)
	}
	clk.t = testdb.Now(t, st).Add(time.Second)
	before = len(fk.got)
	if sent, _, err := s.Deliver(ctx); sent != 1 || err != nil || fk.got[before].Kind != notify.KindConfirmRejected || fk.got[before].UserID != f.ownerUser {
		t.Fatalf("rejection: %d %v %+v", sent, err, fk.got[before:])
	}
	var rp notify.ConfirmRejectedPayload
	if err := json.Unmarshal(fk.got[before].Payload, &rp); err != nil || rp.TransactionID != tr6.ID || rp.RejectedByMemberID != f.wife || rp.AuthorMemberID != f.owner {
		t.Fatalf("rejection payload: %+v %v", rp, err)
	}
}

func TestOutboxBatchesAndSkipLocked(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	f := newFx(t, "Asia/Tashkent")
	ctx := context.Background()
	for range 25 {
		f.toWife(1)
	}
	clk := &clock{t: testdb.Now(t, st).Add(time.Second)}
	fk := &fake{}
	s := &notify.Scheduler{Store: st, Notifier: fk, Now: clk.now, Batch: 10}
	// Two runners at once never send a row twice.
	var wg sync.WaitGroup
	var total atomic.Int64
	for range 2 {
		wg.Go(func() {
			for {
				sent, _, err := s.Deliver(ctx)
				if err != nil {
					t.Error(err)
					return
				}
				if sent == 0 {
					return
				}
				if sent > 10 {
					t.Errorf("batch of %d", sent)
				}
				total.Add(int64(sent))
			}
		})
	}
	wg.Wait()
	if total.Load() != 25 || len(fk.got) != 25 {
		t.Fatalf("sent %d, notifier saw %d", total.Load(), len(fk.got))
	}
	seen := map[int64]bool{}
	for _, n := range fk.got {
		if seen[n.ID] {
			t.Fatalf("row %d sent twice", n.ID)
		}
		seen[n.ID] = true
	}
}

func TestEnqueueDedupeAndAtomicity(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	f := newFx(t, "Asia/Tashkent")
	ctx := context.Background()
	at := time.Now()
	err := st.WithUser(ctx, f.ownerUser, func(tx *store.Tx) error {
		ok1, err := notify.Enqueue(ctx, tx, f.hh, f.wifeUsr, notify.KindConfirmRejected, map[string]int{"a": 1}, "k1", at)
		if err != nil {
			return err
		}
		ok2, err := notify.Enqueue(ctx, tx, f.hh, f.wifeUsr, notify.KindConfirmRejected, map[string]int{"a": 2}, "k1", at)
		if err != nil {
			return err
		}
		if !ok1 || ok2 {
			t.Errorf("dedupe: %v %v", ok1, ok2)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Same key for another user is another row.
	if err := st.WithUser(ctx, f.ownerUser, func(tx *store.Tx) error {
		ok, err := notify.Enqueue(ctx, tx, f.hh, f.ownerUser, notify.KindConfirmRejected, nil, "k1", at)
		if !ok {
			t.Error("other user's key collided")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// Rolled back with the event.
	boom := errors.New("event failed")
	if err := st.WithUser(ctx, f.ownerUser, func(tx *store.Tx) error {
		if _, err := notify.Enqueue(ctx, tx, f.hh, f.wifeUsr, notify.KindConfirmRejected, nil, "k2", at); err != nil {
			return err
		}
		return boom
	}); !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if n := scalar(t, st, "SELECT count(*) FROM notifications WHERE kind = 'confirm_rejected'"); n != 2 {
		t.Fatalf("rows: %d", n)
	}
	// A user outside the household cannot be targeted from the user path.
	stranger := scalar(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'X') RETURNING id", tgSeq.Add(1))
	if err := st.WithUser(ctx, f.ownerUser, func(tx *store.Tx) error {
		_, err := notify.Enqueue(ctx, tx, f.hh, stranger, notify.KindConfirmRejected, nil, "k3", at)
		return err
	}); err == nil {
		t.Fatal("enqueued for a stranger")
	}
	// Reminders are enqueued on the system path only: a member cannot forge one.
	for _, kind := range []string{notify.KindDebtDue, notify.KindDebtPlan, "test_kind"} {
		if err := st.WithUser(ctx, f.ownerUser, func(tx *store.Tx) error {
			_, err := notify.Enqueue(ctx, tx, f.hh, f.wifeUsr, kind, nil, "k4", at)
			return err
		}); err == nil {
			t.Fatalf("user path enqueued %s", kind)
		}
	}
	// A ledger write that fails leaves no request behind.
	exec(t, st, `WITH t AS (
		INSERT INTO transactions (household_id, type, occurred_at, amount_minor, currency, account_id, member_id, created_by)
		VALUES ($1, 'opening', now(), $3, 'UZS', $2, $4, $4) RETURNING id)
	INSERT INTO postings (household_id, transaction_id, leg, account_id, amount_minor, currency)
	SELECT $1, t.id, v.leg, v.acc, v.amt, 'UZS' FROM t,
	  (VALUES ('account', $2::bigint, $3::bigint), ('equity', NULL, -$3::bigint)) AS v(leg, acc, amt)`,
		f.hh, f.wifeAcc, ledger.MaxBalanceMinor, f.owner)
	if _, _, err := f.svc.CreateTransaction(ctx, f.ownerUser, f.hh, ledger.NewTransaction{
		Type: ledger.TypeTransfer, AmountMinor: 1, AccountID: f.ownerCash, ToAccountID: f.wifeAcc,
	}); err == nil {
		t.Fatal("transfer over the balance bound")
	}
	if n := scalar(t, st, "SELECT count(*) FROM notifications WHERE kind = 'confirm_request'"); n != 0 {
		t.Fatalf("request without its transaction: %d", n)
	}
}

func TestCleanup(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	f := newFx(t, "Asia/Tashkent")
	exec(t, st, `INSERT INTO notifications (household_id, user_id, kind, dedupe_key, created_at) VALUES
		($1, $2, 'x', 'old', now() - interval '4 days'), ($1, $2, 'x', 'new', now() - interval '1 day')`, f.hh, f.wifeUsr)
	s := &notify.Scheduler{Store: st, Now: testdb.Clock(t, st)}
	n, err := s.Cleanup(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("cleanup: %d %v", n, err)
	}
	if k := scalar(t, st, "SELECT count(*) FROM notifications WHERE dedupe_key = 'new'"); k != 1 {
		t.Fatal("recent row removed")
	}
}

func ptr[T any](v T) *T { return &v }

func utc(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func date(s string) *time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return &t
}

func keys(os []notify.Occurrence, debt int64) []string {
	out := []string{}
	for _, o := range os {
		out = append(out, o.Key(debt))
	}
	return out
}

func TestOccurrencesBoundaries(t *testing.T) {
	tash, err := time.LoadLocation("Asia/Tashkent")
	if err != nil {
		t.Fatal(err)
	}
	day := 24 * time.Hour
	due := date("2026-11-20")
	cases := []struct {
		name    string
		dueOn   *time.Time
		planDay *int32
		now     string
		want    []string
	}{
		{"3 days before, a second early", due, nil, "2026-11-17T03:59:59Z", []string{}},
		{"3 days before, 09:00 Tashkent", due, nil, "2026-11-17T04:00:00Z", []string{"debt_due:1:2026-11-20:before"}},
		{"due day starts at local midnight, reminder at 09:00", due, nil, "2026-11-19T19:00:00Z", []string{}},
		{"due day 09:00", due, nil, "2026-11-20T04:00:00Z", []string{"debt_due:1:2026-11-20:due"}},
		{"due day, later the same day", due, nil, "2026-11-20T18:59:00Z", []string{"debt_due:1:2026-11-20:due"}},
		{"due day, past the lookback", due, nil, "2026-11-21T04:00:01Z", []string{}},
		{"overdue week 1", due, nil, "2026-11-27T04:00:00Z", []string{"debt_due:1:2026-11-20:overdue:1"}},
		{"overdue week 4", due, nil, "2026-12-18T05:00:00Z", []string{"debt_due:1:2026-11-20:overdue:4"}},
		{"no 5th weekly reminder", due, nil, "2026-12-25T05:00:00Z", []string{}},
		{"plan day 1: the day before is the month's last day", nil, ptr[int32](1), "2027-02-28T04:00:00Z", []string{"debt_plan:1:2027-03-01:before"}},
		{"plan day 1 in a leap year", nil, ptr[int32](1), "2028-02-29T04:00:00Z", []string{"debt_plan:1:2028-03-01:before"}},
		{"leap year, Feb 28 is not the day before", nil, ptr[int32](1), "2028-02-28T04:00:00Z", []string{}},
		{"plan day 1 on the day, across new year", nil, ptr[int32](1), "2027-01-01T04:30:00Z", []string{"debt_plan:1:2027-01-01:day"}},
		{"plan day 28", nil, ptr[int32](28), "2026-12-28T04:00:00Z", []string{"debt_plan:1:2026-12-28:day"}},
		{"plan day 28, the day before", nil, ptr[int32](28), "2026-12-27T04:00:00Z", []string{"debt_plan:1:2026-12-28:before"}},
		{"both series on one day", date("2026-12-05"), ptr[int32](5), "2026-12-05T04:00:00Z", []string{"debt_due:1:2026-12-05:due", "debt_plan:1:2026-12-05:day"}},
	}
	for _, c := range cases {
		got := keys(notify.Occurrences(c.dueOn, c.planDay, tash, utc(c.now), day), 1)
		if len(got) != len(c.want) {
			t.Fatalf("%s: %v, want %v", c.name, got, c.want)
		}
		for i := range got {
			if got[i] != c.want[i] {
				t.Fatalf("%s: %v, want %v", c.name, got, c.want)
			}
		}
	}
	// A whole month of plan reminders, hour by hour: exactly two per month.
	n := 0
	for h := utc("2027-03-01T00:00:00Z"); h.Before(utc("2027-04-01T00:00:00Z")); h = h.Add(time.Hour) {
		n += len(notify.Occurrences(nil, ptr[int32](15), tash, h, time.Hour))
	}
	if n != 2 {
		t.Fatalf("plan reminders in March: %d", n)
	}
	// And the whole due series: 2 + 4 occurrences, each fired once.
	n = 0
	for h := utc("2026-11-01T00:00:00Z"); h.Before(utc("2027-02-01T00:00:00Z")); h = h.Add(time.Hour) {
		n += len(notify.Occurrences(due, nil, tash, h, time.Hour))
	}
	if n != 2+notify.OverdueWeeks {
		t.Fatalf("due series: %d", n)
	}
}

func TestEnqueueReminders(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	f := newFx(t, "Asia/Tashkent")
	ctx := context.Background()
	virtual := scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, NULL, 'adult', 'Buvi') RETURNING id", f.hh)
	mk := func(direction string, member int64, due *time.Time, plan bool, amount int64) ledger.Debt {
		t.Helper()
		in := ledger.DebtCreate{Direction: direction, MemberID: &member, DueOn: due, OpenedOn: date("2030-01-01"),
			Counterparty: &ledger.CounterpartyInput{Name: ptr("Akmal")}}
		if plan {
			in.PlanAmountMinor, in.PlanDay = ptr[int64](1_000), ptr[int64](10)
		}
		if amount > 0 {
			in.Initial = &ledger.DebtInitial{AmountMinor: amount, AccountID: f.ownerCash}
		}
		d, err := f.svc.CreateDebt(ctx, f.ownerUser, f.hh, in)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	dueDate := date("2030-03-10")
	wifeDebt := mk(ledger.DebtLent, f.wife, dueDate, false, 500)     // recipient: the wife
	virtDebt := mk(ledger.DebtBorrowed, virtual, dueDate, true, 700) // virtual member: the creator (owner)
	settled := mk(ledger.DebtLent, f.owner, dueDate, true, 0)        // zero balance: nothing
	closed := mk(ledger.DebtLent, f.owner, dueDate, false, 0)        // closed: nothing
	if _, err := f.svc.UpdateDebt(ctx, f.ownerUser, f.hh, closed.ID, ledger.DebtPatch{Closed: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	noDates := mk(ledger.DebtLent, f.owner, nil, false, 100) // no due date, no plan: nothing
	_ = noDates

	clk := &clock{t: utc("2030-03-10T04:00:00Z")} // the due day and the plan day 10 at 09:00 Tashkent
	s := &notify.Scheduler{Store: st, Now: clk.now}
	n, err := s.EnqueueReminders(ctx)
	if err != nil || n != 3 {
		t.Fatalf("enqueued %d %v", n, err)
	}
	type row struct {
		user int64
		kind string
		key  string
	}
	rows := map[int64][]row{}
	r, err := st.Pool.Query(ctx, "SELECT (payload->>'debtId')::bigint, user_id, kind, dedupe_key FROM notifications ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	for r.Next() {
		var d int64
		var x row
		if err := r.Scan(&d, &x.user, &x.kind, &x.key); err != nil {
			t.Fatal(err)
		}
		rows[d] = append(rows[d], x)
	}
	if got := rows[wifeDebt.ID]; len(got) != 1 || got[0].user != f.wifeUsr || got[0].key != "debt_due:"+strconv.FormatInt(wifeDebt.ID, 10)+":2030-03-10:due" {
		t.Fatalf("wife's debt: %+v", got)
	}
	if got := rows[virtDebt.ID]; len(got) != 2 || got[0].user != f.ownerUser || got[1].user != f.ownerUser {
		t.Fatalf("virtual member's debt: %+v", got)
	}
	if len(rows[settled.ID])+len(rows[closed.ID])+len(rows[noDates.ID]) != 0 {
		t.Fatalf("settled/closed/undated got reminders: %+v", rows)
	}
	// Repeated runs insert nothing new.
	if n, err := s.EnqueueReminders(ctx); err != nil || n != 0 {
		t.Fatalf("second run: %d %v", n, err)
	}
	var pl notify.DebtPlanPayload
	var raw []byte
	if err := st.Pool.QueryRow(ctx, "SELECT payload FROM notifications WHERE kind = 'debt_plan'").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &pl); err != nil || pl.DebtID != virtDebt.ID || pl.Stage != notify.StageDay || pl.PaymentOn != "2030-03-10" ||
		pl.PlanAmountMinor != 1_000 || pl.BalanceMinor != 700 || pl.Direction != ledger.DebtBorrowed || pl.CounterpartyName != "Akmal" {
		t.Fatalf("plan payload %s: %+v", raw, pl)
	}

	// The wife's debt is settled before delivery: its reminder is dropped.
	if _, _, err := f.svc.CreateTransaction(ctx, f.ownerUser, f.hh, ledger.NewTransaction{Type: ledger.TypeDebtIn, AmountMinor: 500, AccountID: f.ownerCash, DebtID: wifeDebt.ID}); err != nil {
		t.Fatal(err)
	}
	fk := &fake{}
	s.Notifier = fk
	if sent, _, err := s.Deliver(ctx); err != nil || sent != 2 {
		t.Fatalf("delivered %d %v", sent, err)
	}
	for _, g := range fk.got {
		var p struct {
			DebtID int64 `json:"debtId"`
		}
		_ = json.Unmarshal(g.Payload, &p)
		if p.DebtID == wifeDebt.ID {
			t.Fatal("reminder of a settled debt sent")
		}
	}

	// Three days before and the weekly overdue ones.
	clk.t = utc("2030-03-07T04:00:00Z")
	if n, _ := s.EnqueueReminders(ctx); n != 1 { // only the virtual member's debt still has a balance
		t.Fatalf("3 days before: %d", n)
	}
	clk.t = utc("2030-03-17T04:00:00Z")
	if n, _ := s.EnqueueReminders(ctx); n != 1 {
		t.Fatalf("overdue week 1: %d", n)
	}
	clk.t = utc("2030-04-09T04:00:00Z") // the day before plan day 10
	if n, _ := s.EnqueueReminders(ctx); n != 1 {
		t.Fatalf("plan: day before: %d", n)
	}
}
