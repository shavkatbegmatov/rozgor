package circle

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// A queue change after a reminder went out: the old reminder (naming the old
// recipient) is dropped at delivery, a reminder about the new recipient is
// queued and sent, and paying to the old recipient is refused.
func TestGapReminderFollowsQueue(t *testing.T) {
	f := newFam(t, "A", "B", "C")
	ctx := context.Background()
	st := f.st
	id := f.circle("A", "B", "C")
	start := gapStart(time.Now())
	due2 := start.AddDate(0, 1, 0)
	clk := &clock{t: at10(due2.AddDate(0, 0, -3))}
	f.svc.Now = clk.now
	g := f.gap(id, "A", 1000, start, "A", "B", "C") // round 2 → B
	sched := &notify.Scheduler{Store: st}
	run := func(at time.Time) {
		t.Helper()
		sched.Now = func() time.Time { return at }
		if _, err := sched.EnqueueReminders(ctx); err != nil {
			t.Fatal(err)
		}
	}
	round2 := func() []notify.CircleGapDuePayload {
		var out []notify.CircleGapDuePayload
		for _, n := range notices(t, f, id) {
			var p notify.CircleGapDuePayload
			_ = json.Unmarshal([]byte(n.payload), &p)
			if n.kind == notify.KindCircleGapDue && p.Round == 2 {
				out = append(out, p)
			}
		}
		return out
	}

	run(clk.t)
	if ps := round2(); len(ps) != 2 || ps[0].ToHouseholdID != f.hh["B"] || ps[1].ToHouseholdID != f.hh["B"] {
		t.Fatalf("round 2 reminders before the change: %+v", ps)
	}
	if _, err := f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Queue: &[]int64{f.hh["A"], f.hh["C"], f.hh["B"]}}); err != nil {
		t.Fatal(err)
	}
	// The stale "pay B" button of A's reminder records nothing.
	_, _, err := f.svc.PayRound(ctx, f.owner["A"], id, g.ID, GapPay{Round: 2, FromHouseholdID: f.hh["A"], ToHouseholdID: f.hh["B"]})
	wantReason(t, "paying the old recipient", err, ConflictRecipientChanged)
	if n := count(t, st, "SELECT count(*) FROM circle_pot_entries WHERE pot_id = $1", g.ID); n != 0 {
		t.Fatalf("%d payments recorded", n)
	}

	run(clk.t.Add(time.Hour))
	var toC int
	for _, p := range round2() {
		if p.ToHouseholdID == f.hh["C"] {
			toC++
			if p.ToLabel != "Oila C" || (p.HouseholdID != f.hh["A"] && p.HouseholdID != f.hh["B"]) {
				t.Fatalf("corrected reminder %+v", p)
			}
		}
	}
	if toC != 2 {
		t.Fatalf("corrected reminders: %+v", round2())
	}
	rec := &recorder{circle: id}
	d := &notify.Scheduler{Store: st, Notifier: rec, Now: func() time.Time { return clk.t.Add(2 * time.Hour) },
		Retention: 10000 * time.Hour, Batch: 1000}
	if _, _, err := d.Deliver(ctx); err != nil {
		t.Fatal(err)
	}
	sent := 0
	for _, n := range rec.sent {
		var p notify.CircleGapDuePayload
		_ = json.Unmarshal(n.Payload, &p)
		if n.Kind != notify.KindCircleGapDue || p.Round != 2 {
			continue
		}
		if p.ToHouseholdID != f.hh["C"] {
			t.Fatalf("a reminder naming the old recipient was sent: %s", n.Payload)
		}
		sent++
	}
	if sent != 2 {
		t.Fatalf("sent %d corrected reminders: %+v", sent, rec.sent)
	}
}

// Two people of the recipient household confirm the round's last two
// payments at the same moment: the second waits for the first and the
// round-paid notice is queued.
func TestGapConcurrentConfirmations(t *testing.T) {
	f := newFam(t, "A", "B", "C")
	ctx := context.Background()
	st := f.st
	adultA := newUser(t, st, "A katta")
	addMember(t, st, f.hh["A"], adultA, "adult", "A katta")
	id := f.circle("A", "B", "C")
	start := gapStart(time.Now())
	f.svc.Now = (&clock{t: at10(start.AddDate(0, 0, -3))}).now
	for i := range 6 {
		g := f.gap(id, "A", 1000, start, "A", "B", "C")
		eB, _ := f.pay(id, g.ID, f.owner["B"], "B", 1)
		eC, _ := f.pay(id, g.ID, f.owner["C"], "C", 1)
		var wg sync.WaitGroup
		begin := make(chan struct{})
		errs := make([]error, 2)
		for j, c := range []struct {
			user int64
			e    Entry
		}{{f.owner["A"], eB}, {adultA, eC}} {
			wg.Go(func() {
				<-begin
				v := c.e.UpdatedAt
				_, errs[j] = f.svc.ConfirmEntry(ctx, c.user, id, g.ID, c.e.ID, Decision{Accept: true, Version: &v})
			})
		}
		close(begin)
		wg.Wait()
		if errs[0] != nil || errs[1] != nil {
			t.Fatalf("run %d: %v", i, errs)
		}
		if n := count(t, st, `SELECT count(*) FROM notifications WHERE kind = 'circle_gap_paid'
			AND (payload->>'potId')::bigint = $1`, g.ID); n != 2 {
			t.Fatalf("run %d: %d round-paid notices, want 2 (A's owner and adult)", i, n)
		}
		if _, err := f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Closed: ptr(true)}); err == nil {
			t.Fatalf("run %d: an unfinished gap with payments closed", i)
		}
	}
}

// The Home overview leaves gaps out: an early recipient is not "in debt".
func TestGapOverviewExcluded(t *testing.T) {
	f := newFam(t, "A", "B")
	ctx := context.Background()
	id := f.circle("A", "B")
	start := gapStart(time.Now())
	f.svc.Now = (&clock{t: at10(start.AddDate(0, 0, -3))}).now
	g := f.gap(id, "A", 70_000, start, "A", "B")
	e, _ := f.pay(id, g.ID, f.owner["B"], "B", 1)
	if ov, err := f.svc.Overview(ctx, f.owner["A"]); err != nil || len(ov.Awaiting) != 1 || ov.Awaiting[0].PotKind != KindGap {
		t.Fatalf("A's awaiting: %+v, %v", ov.Awaiting, err)
	}
	f.decide(id, g.ID, f.owner["A"], e, true)
	if n := f.net(id, g.ID, "A"); n != -70_000 {
		t.Fatalf("A's gap position %d", n)
	}
	ev := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1})
	f.expense(id, ev.ID, "A", 100)
	ov, err := f.svc.Overview(ctx, f.owner["A"])
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Positions) != 1 || ov.Positions[0].NetMinor != 50 {
		t.Fatalf("A's positions %+v: the gap must not count", ov.Positions)
	}
}

// The database's own rules, written as the application role (RLS on) the way
// a buggy query would write them.
func TestGapConstraints(t *testing.T) {
	f := newFam(t, "A", "B", "C")
	st := f.st
	id := f.circle("A", "B", "C")
	start := gapStart(time.Now())
	f.svc.Now = (&clock{t: at10(start.AddDate(0, 0, -3))}).now
	g := f.gap(id, "A", 1000, start, "A", "B", "C") // round 1 → A
	paid, _ := f.pay(id, g.ID, f.owner["B"], "B", 1)
	insert := func(to int64, amount int64, round any) string {
		return sqlState(t, st, f.owner["C"], `INSERT INTO circle_pot_entries (pot_id, circle_id, kind, from_household_id,
			to_household_id, amount_minor, currency, occurred_on, note, confirm_status, created_by, gap_round)
			VALUES ($1, $2, 'transfer', $3, $4, $5, 'UZS', CURRENT_DATE, '', 'pending', $6, $7)`,
			g.ID, id, f.hh["C"], to, amount, f.owner["C"], round)
	}
	for _, c := range []struct {
		what, state string
		got         func() string
	}{
		{"a wrong amount", "23514", func() string { return insert(f.hh["A"], 999, 1) }},
		{"no round", "23514", func() string { return insert(f.hh["A"], 1000, nil) }},
		{"another recipient", "23503", func() string { return insert(f.hh["B"], 1000, 1) }},
		{"no such round", "23503", func() string { return insert(f.hh["A"], 1000, 9) }},
		{"the right one", "", func() string { return insert(f.hh["A"], 1000, 1) }},
		{"a second live payment", "23505", func() string { return insert(f.hh["A"], 1000, 1) }},
		{"moving a payment to another round", "42501", func() string {
			return sqlState(t, st, f.owner["B"], `UPDATE circle_pot_entries SET gap_round = 2 WHERE id = $1`, paid.ID)
		}},
		{"changing a payment's amount", "23514", func() string {
			return sqlState(t, st, f.owner["B"], `UPDATE circle_pot_entries SET amount_minor = 5 WHERE id = $1`, paid.ID)
		}},
		{"changing a payment's recipient", "23503", func() string {
			return sqlState(t, st, f.owner["B"], `UPDATE circle_pot_entries SET to_household_id = $2 WHERE id = $1`, paid.ID, f.hh["C"])
		}},
		{"changing the contribution", "42501", func() string {
			return sqlState(t, st, f.owner["A"], `UPDATE circle_gaps SET contribution_minor = 5 WHERE pot_id = $1`, g.ID)
		}},
		{"dropping a paid round", "23503", func() string {
			return sqlState(t, st, f.owner["A"], `DELETE FROM circle_gap_rounds WHERE pot_id = $1 AND round_no = 1`, g.ID)
		}},
	} {
		if got := c.got(); got != c.state {
			t.Errorf("%s: SQLSTATE %q, want %q", c.what, got, c.state)
		}
	}
}

// sqlState runs one statement as userID on the user path and returns its
// SQLSTATE ("" when it succeeded).
func sqlState(t *testing.T, st *store.Store, userID int64, sql string, args ...any) string {
	t.Helper()
	err := st.WithUser(context.Background(), userID, func(tx *store.Tx) error {
		_, err := tx.Raw.Exec(context.Background(), sql, args...)
		return err
	})
	var pe *pgconn.PgError
	switch {
	case err == nil:
		return ""
	case errors.As(err, &pe):
		return pe.Code
	}
	t.Fatalf("%s: %v", sql, err)
	return ""
}

// A gap at the very sum bound: a rejected payment (counted nowhere) never
// makes the last payments fail.
func TestGapBoundHeadroom(t *testing.T) {
	f := newFam(t, "A", "B", "C", "D")
	ctx := context.Background()
	id := f.circle("A", "B", "C", "D")
	start := gapStart(time.Now())
	f.svc.Now = (&clock{t: at10(start.AddDate(0, 0, -3))}).now
	contribution := MaxPotSum / 12 // 4 households: 12 payments in all
	g := f.gap(id, "A", contribution, start, "A", "B", "C", "D")
	d1, _ := f.pay(id, g.ID, f.owner["D"], "D", 1)
	f.decide(id, g.ID, f.owner["A"], d1, false)
	labels := []string{"A", "B", "C", "D"}
	for round, recipient := range labels {
		for _, payer := range labels {
			if payer == recipient {
				continue
			}
			if _, _, err := f.svc.PayRound(ctx, f.owner[payer], id, g.ID, GapPay{
				Round: round + 1, FromHouseholdID: f.hh[payer], ToHouseholdID: f.hh[recipient],
			}); err != nil {
				t.Fatalf("%s pays round %d: %v", payer, round+1, err)
			}
		}
	}
	if n := count(t, f.st, "SELECT count(*) FROM circle_pot_entries WHERE pot_id = $1 AND confirm_status = 'pending'", g.ID); n != 12 {
		t.Fatalf("%d pending payments", n)
	}
}

// Closing: a cancellation (only rejected payments) is allowed.
func TestGapCancel(t *testing.T) {
	f := newFam(t, "A", "B")
	ctx := context.Background()
	id := f.circle("A", "B")
	start := gapStart(time.Now())
	f.svc.Now = (&clock{t: at10(start.AddDate(0, 0, -3))}).now
	g := f.gap(id, "A", 1000, start, "A", "B")
	e, _ := f.pay(id, g.ID, f.owner["B"], "B", 1)
	_, err := f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Closed: ptr(true)})
	wantReason(t, "closing with a pending payment", err, ConflictUnfinished)
	f.decide(id, g.ID, f.owner["A"], e, false)
	if g, err := f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Closed: ptr(true)}); err != nil || !g.Closed {
		t.Fatalf("cancelling with a rejected payment only: %v", err)
	}
}
