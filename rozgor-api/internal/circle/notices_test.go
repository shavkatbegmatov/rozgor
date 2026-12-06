package circle

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

type noticeRow struct {
	household, user int64
	kind            string
	payload         string
}

func notices(t *testing.T, f *fam, circleID int64) []noticeRow {
	t.Helper()
	rows, err := f.st.Pool.Query(context.Background(),
		"SELECT household_id, user_id, kind, payload::text FROM notifications WHERE kind LIKE 'circle_%' AND (payload->>'circleId')::bigint = $1 ORDER BY id", circleID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []noticeRow
	for rows.Next() {
		var n noticeRow
		if err := rows.Scan(&n.household, &n.user, &n.kind, &n.payload); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}

// privatePayload fails when a payload carries a household's own name or any
// identifier of members, users or accounts.
func privatePayload(t *testing.T, n noticeRow) {
	t.Helper()
	if strings.Contains(n.payload, "(maxfiy)") {
		t.Fatalf("household name in %s: %s", n.kind, n.payload)
	}
	var m map[string]any
	_ = json.Unmarshal([]byte(n.payload), &m)
	for k := range m {
		lk := strings.ToLower(k)
		if strings.Contains(lk, "member") || strings.Contains(lk, "user") || strings.Contains(lk, "account") ||
			k == "householdName" || k == "createdBy" {
			t.Fatalf("%s carries %q: %s", n.kind, k, n.payload)
		}
	}
}

type recorder struct {
	mu     sync.Mutex
	circle int64 // only this circle's notices are kept (0: all)
	sent   []notify.Notification
}

func (r *recorder) Enabled() bool { return true }

func (r *recorder) Notify(_ context.Context, n notify.Notification) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	var p struct {
		CircleID int64 `json:"circleId"`
	}
	_ = json.Unmarshal(n.Payload, &p)
	if r.circle == 0 || p.CircleID == r.circle {
		r.sent = append(r.sent, n)
	}
	return nil
}

func TestNotices(t *testing.T) {
	f := newFam(t, "A", "B", "C")
	ctx := context.Background()
	st := f.st
	// The notices and their delivery run on the database's clock: the
	// outbox compares due times and retention with rows it stamped.
	f.svc.Now = testdb.Clock(t, st)
	adultA, adultB, viewerC := newUser(t, st, "A katta"), newUser(t, st, "B katta"), newUser(t, st, "C koʻruvchi")
	addMember(t, st, f.hh["A"], adultA, "adult", "A katta")
	addMember(t, st, f.hh["B"], adultB, "adult", "B katta")
	addMember(t, st, f.hh["C"], viewerC, "viewer", "C koʻruvchi")
	id := f.circle("A", "B", "C")
	p := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1, "C": 1})

	// An expense by A's adult: B's and C's owners and adults; A's owner is
	// not told by the system step (only other households), the author never.
	_, _, err := f.svc.CreateEntry(ctx, adultA, id, p.ID, EntryCreate{Kind: KindExpense, FromHouseholdID: f.hh["A"], AmountMinor: 900, Note: "osh"})
	if err != nil {
		t.Fatal(err)
	}
	ns := notices(t, f, id)
	got := map[int64]string{}
	for _, n := range ns {
		privatePayload(t, n)
		got[n.user] = n.kind
		if n.kind != notify.KindCircleEntry {
			t.Fatalf("kind %s", n.kind)
		}
		var pl notify.CircleEntryPayload
		_ = json.Unmarshal([]byte(n.payload), &pl)
		if pl.RecipientHouseholdID != n.household || pl.FromLabel != "Oila A" || pl.CreatedByName != "A katta" || pl.Note != "osh" {
			t.Fatalf("payload %+v (row household %d)", pl, n.household)
		}
	}
	want := map[int64]string{f.owner["B"]: notify.KindCircleEntry, adultB: notify.KindCircleEntry, f.owner["C"]: notify.KindCircleEntry}
	if len(got) != len(want) {
		t.Fatalf("expense notices to %v, want %v", got, want)
	}
	for u := range want {
		if got[u] == "" {
			t.Fatalf("expense notices to %v, want %v", got, want)
		}
	}

	// A transfer A → B: B is asked; C is told; A is not.
	before := len(ns)
	tr := f.transfer(id, p.ID, "A", "B", 300)
	ns = notices(t, f, id)[before:]
	kinds := map[int64]string{}
	for _, n := range ns {
		privatePayload(t, n)
		kinds[n.user] = n.kind
	}
	if len(ns) != 3 || kinds[f.owner["B"]] != notify.KindCircleTransferRequest || kinds[adultB] != notify.KindCircleTransferRequest ||
		kinds[f.owner["C"]] != notify.KindCircleEntry {
		t.Fatalf("transfer notices: %v", kinds)
	}
	// An edit of the amount asks again (a new version); a rejection tells A.
	before += len(ns)
	e, _ := f.svc.UpdateEntry(ctx, f.owner["A"], id, p.ID, tr.ID, EntryPatch{AmountMinor: ptr(int64(310))})
	ns = notices(t, f, id)[before:]
	var pl notify.CircleEntryPayload
	if len(ns) > 0 {
		_ = json.Unmarshal([]byte(ns[0].payload), &pl)
	}
	if len(ns) != 2 || ns[0].kind != notify.KindCircleTransferRequest || pl.Reason != notify.ReasonChanged {
		t.Fatalf("edit notices: %+v", ns)
	}
	if pl.Version != e.Version() {
		t.Fatalf("version %d, entry %d", pl.Version, e.Version())
	}
	before += len(ns)
	if _, err := f.svc.ConfirmEntry(ctx, adultB, id, p.ID, tr.ID, Decision{Accept: false}); err != nil {
		t.Fatal(err)
	}
	ns = notices(t, f, id)[before:]
	if len(ns) != 2 {
		t.Fatalf("reject notices: %+v", ns)
	}
	for _, n := range ns {
		privatePayload(t, n)
		if n.kind != notify.KindCircleTransferRejected || n.household != f.hh["A"] || (n.user != f.owner["A"] && n.user != adultA) {
			t.Fatalf("reject notice %+v", n)
		}
	}

	// Delivery re-checks: the old requests are stale (rejected, a newer
	// version), so they are dropped; the rest go out.
	rec := &recorder{circle: id}
	sched := &notify.Scheduler{Store: st, Notifier: rec, Now: f.svc.Now}
	for range 1000 {
		if _, _, err := sched.Deliver(ctx); err != nil {
			t.Fatal(err)
		}
		if count(t, st, "SELECT count(*) FROM notifications WHERE sent_at IS NULL AND send_after <= now()") == 0 {
			break
		}
	}
	for _, n := range rec.sent {
		if n.Kind == notify.KindCircleTransferRequest {
			t.Fatalf("a stale transfer request was sent: %s", n.Payload)
		}
	}
	sentKinds := map[string]int{}
	for _, n := range rec.sent {
		sentKinds[n.Kind]++
	}
	if sentKinds[notify.KindCircleEntry] != 4 || sentKinds[notify.KindCircleTransferRejected] != 2 {
		t.Fatalf("delivered %v", sentKinds)
	}
}

func TestFundReminders(t *testing.T) {
	f := newFam(t, "A", "B", "C")
	ctx := context.Background()
	st := f.st
	adultA := newUser(t, st, "A katta")
	addMember(t, st, f.hh["A"], adultA, "adult", "A katta")
	id := f.circle("A", "B", "C")
	cID := f.hh["C"]
	monthly := int64(1000)
	start := time.Date(2026, 3, 31, 0, 0, 0, 0, time.UTC) // day 31 → reminders on the 28th
	p, err := f.svc.CreatePot(ctx, f.owner["A"], id, PotCreate{
		Kind: KindFund, Title: "Ota-onaga", HouseholdID: f.hh["A"], Currency: "UZS",
		CustodianHouseholdID: &cID, MonthlyMinor: &monthly, StartsOn: &start,
		Members: []Member{{f.hh["A"], 2}, {f.hh["B"], 0}, {cID, 1}},
	})
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Tashkent")
	sched := &notify.Scheduler{Store: st}
	run := func(at time.Time) {
		sched.Now = func() time.Time { return at }
		if _, err := sched.EnqueueReminders(ctx); err != nil {
			t.Fatal(err)
		}
	}
	run(time.Date(2026, 3, 28, 10, 0, 0, 0, loc)) // before startsOn: none
	run(time.Date(2026, 4, 28, 10, 0, 0, 0, loc))
	run(time.Date(2026, 4, 28, 11, 0, 0, 0, loc)) // repeated: no-op
	ns := notices(t, f, id)
	if len(ns) != 1 || ns[0].kind != notify.KindCircleFundDue || ns[0].user != f.owner["A"] || ns[0].household != f.hh["A"] {
		t.Fatalf("fund reminders: %+v", ns)
	}
	privatePayload(t, ns[0])
	var pl notify.CircleFundDuePayload
	_ = json.Unmarshal([]byte(ns[0].payload), &pl)
	if pl.AmountMinor != 2000 || pl.DueOn != "2026-04-28" || pl.PotID != p.ID || pl.CustodianLabel == nil || *pl.CustodianLabel != "Oila C" || pl.Label != "Oila A" {
		t.Fatalf("payload %+v", pl)
	}
	deliver := func(at time.Time) []notify.Notification {
		rec := &recorder{circle: id}
		d := &notify.Scheduler{Store: st, Notifier: rec, Now: func() time.Time { return at }, Retention: 10000 * time.Hour, Batch: 1000}
		if _, _, err := d.Deliver(ctx); err != nil {
			t.Fatal(err)
		}
		return rec.sent
	}
	if sent := deliver(time.Date(2026, 4, 28, 10, 5, 0, 0, loc)); len(sent) != 1 || sent[0].Kind != notify.KindCircleFundDue {
		t.Fatalf("April delivery: %+v", sent)
	}
	// May's reminder is queued, then the fund closes: it is dropped at
	// delivery, and no later month is queued.
	run(time.Date(2026, 5, 28, 10, 0, 0, 0, loc))
	if n := len(notices(t, f, id)); n != 2 {
		t.Fatalf("May: %d reminders", n)
	}
	if _, err := f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Closed: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if sent := deliver(time.Date(2026, 5, 28, 10, 5, 0, 0, loc)); len(sent) != 0 {
		t.Fatalf("a reminder of a closed fund was sent: %+v", sent)
	}
	run(time.Date(2026, 6, 28, 10, 0, 0, 0, loc))
	if n := len(notices(t, f, id)); n != 2 {
		t.Fatalf("closed fund: %d reminders", n)
	}
}
