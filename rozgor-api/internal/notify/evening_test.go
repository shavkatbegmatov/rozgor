package notify_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

func TestEveningFire(t *testing.T) {
	tashkent, _ := time.LoadLocation("Asia/Tashkent")
	newYork, _ := time.LoadLocation("America/New_York")
	cases := []struct {
		name string
		hour int
		loc  *time.Location
		now  string
		ok   bool
		date string
		fire string
	}{
		{"before the hour", 21, tashkent, "2030-06-10T15:59:59Z", false, "", ""},
		{"at the hour", 21, tashkent, "2030-06-10T16:00:00Z", true, "2030-06-10", "2030-06-10T16:00:00Z"},
		{"last second of the window", 21, tashkent, "2030-06-10T17:59:59Z", true, "2030-06-10", "2030-06-10T16:00:00Z"},
		{"window over", 21, tashkent, "2030-06-10T18:00:00Z", false, "", ""},
		{"23:00 the next morning", 23, tashkent, "2030-06-10T19:30:00Z", false, "", ""}, // 00:30 of 11 June
		{"midnight hour", 0, tashkent, "2030-06-10T19:30:00Z", true, "2030-06-11", "2030-06-10T19:00:00Z"},
		{"another zone", 20, newYork, "2030-06-11T00:30:00Z", true, "2030-06-10", "2030-06-11T00:00:00Z"},
		{"another zone, too early", 20, newYork, "2030-06-10T16:00:00Z", false, "", ""},
	}
	for _, c := range cases {
		fire, date, ok := notify.EveningFire(c.hour, c.loc, utc(c.now))
		if ok != c.ok || date != c.date || (ok && !fire.Equal(utc(c.fire))) {
			t.Errorf("%s: EveningFire(%d, %s, %s) = %s %q %v", c.name, c.hour, c.loc, c.now, fire, date, ok)
		}
	}
}

// eveningCleanup turns every evening reminder off and removes their rows
// when the test ends: the package's other tests count what EnqueueReminders
// inserts.
func eveningCleanup(t *testing.T, st *store.Store) {
	t.Cleanup(func() {
		exec(t, st, "UPDATE users SET evening_reminder_hour = NULL WHERE evening_reminder_hour IS NOT NULL")
		exec(t, st, "DELETE FROM notifications WHERE kind = $1", notify.KindEveningReminder)
	})
}

// evUser is a user with an evening reminder at hour (nil: off) in zone tz.
func evUser(t *testing.T, st *store.Store, tz string, hour *int) int64 {
	t.Helper()
	return scalar(t, st, "INSERT INTO users (telegram_id, first_name, timezone, evening_reminder_hour) VALUES ($1, 'Kim', $2, $3) RETURNING id",
		tgSeq.Add(1), tz, hour)
}

// evJoin makes user a member of hh with role and a cash wallet.
func evJoin(t *testing.T, st *store.Store, hh, user int64, role string) (member, cash int64) {
	t.Helper()
	member = scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, $3, 'Kim') RETURNING id", hh, user, role)
	exec(t, st, "SELECT seed_member_defaults($1, $2)", hh, member)
	cash = scalar(t, st, "SELECT id FROM accounts WHERE household_id = $1 AND owner_member_id = $2", hh, member)
	return member, cash
}

// evHousehold is a second household of f's owner (with its default
// categories).
func evHousehold(t *testing.T, f *fx, name string) int64 {
	t.Helper()
	hh := scalar(t, f.st, "INSERT INTO households (name, base_currency, timezone, created_by) VALUES ($1, 'UZS', 'Asia/Tashkent', $2) RETURNING id", name, f.ownerUser)
	owner := scalar(t, f.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', 'Ota') RETURNING id", hh, f.ownerUser)
	exec(t, f.st, "SELECT seed_household_defaults($1, $2)", hh, owner)
	return hh
}

type eveningRow struct {
	household int64
	key       string
	sendAfter time.Time
	payload   notify.EveningReminderPayload
}

func eveningRows(t *testing.T, st *store.Store, user int64) []eveningRow {
	t.Helper()
	rows, err := st.Pool.Query(context.Background(), `SELECT household_id, dedupe_key, send_after, payload FROM notifications
		WHERE kind = $1 AND user_id = $2 ORDER BY id`, notify.KindEveningReminder, user)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []eveningRow
	for rows.Next() {
		var r eveningRow
		var raw []byte
		if err := rows.Scan(&r.household, &r.key, &r.sendAfter, &raw); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, &r.payload); err != nil {
			t.Fatal(err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEveningReminderEnqueue(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	eveningCleanup(t, st)
	f := newFx(t, "Asia/Tashkent")
	ctx := context.Background()
	hh2 := evHousehold(t, f, "Dacha")
	archived := evHousehold(t, f, "Eski")
	exec(t, st, "UPDATE households SET archived_at = now() WHERE id = $1", archived)
	at := func(h int) *int { return &h }

	// 21:00 in Tashkent; no default household: the owner's lowest
	// membership (the fixture's household; the other two came later).
	owner := f.ownerUser
	exec(t, st, "UPDATE users SET evening_reminder_hour = 21 WHERE id = $1", owner)
	// The default household when it records there; else the lowest
	// membership that records (a child records into its own wallet).
	byDefault := evUser(t, st, "Asia/Tashkent", at(21))
	evJoin(t, st, f.hh, byDefault, "adult")
	evJoin(t, st, hh2, byDefault, "owner")
	exec(t, st, "UPDATE users SET default_household_id = $2 WHERE id = $1", byDefault, hh2)
	lowest := evUser(t, st, "Asia/Tashkent", at(21))
	evJoin(t, st, f.hh, lowest, "proxy")
	evJoin(t, st, hh2, lowest, "adult")
	child := evUser(t, st, "Asia/Tashkent", at(21))
	evJoin(t, st, f.hh, child, "viewer")
	evJoin(t, st, hh2, child, "child")
	exec(t, st, "UPDATE users SET default_household_id = $2 WHERE id = $1", child, f.hh) // a viewer there
	notArchived := evUser(t, st, "Asia/Tashkent", at(21))
	evJoin(t, st, archived, notArchived, "adult")
	evJoin(t, st, hh2, notArchived, "adult")
	exec(t, st, "UPDATE users SET default_household_id = $2 WHERE id = $1", notArchived, archived)
	// Nothing for these.
	viewer := evUser(t, st, "Asia/Tashkent", at(21))
	evJoin(t, st, f.hh, viewer, "viewer")
	blocked := evUser(t, st, "Asia/Tashkent", at(21))
	evJoin(t, st, f.hh, blocked, "adult")
	exec(t, st, "UPDATE users SET blocked_at = now() WHERE id = $1", blocked)
	off := evUser(t, st, "Asia/Tashkent", nil)
	evJoin(t, st, f.hh, off, "adult")
	left := evUser(t, st, "Asia/Tashkent", at(21))
	evJoin(t, st, f.hh, left, "adult")
	exec(t, st, "UPDATE memberships SET left_at = now() WHERE user_id = $1", left)
	onlyArchived := evUser(t, st, "Asia/Tashkent", at(21))
	evJoin(t, st, archived, onlyArchived, "adult")
	noHousehold := evUser(t, st, "Asia/Tashkent", at(21))
	// 20:00 in New York (UTC−4 in June).
	newYork := evUser(t, st, "America/New_York", at(20))
	evJoin(t, st, f.hh, newYork, "adult")

	clk := &clock{t: utc("2030-06-10T15:59:59Z")} // 20:59:59 in Tashkent
	s := &notify.Scheduler{Store: st, Now: clk.now}
	run := func() {
		t.Helper()
		if _, err := s.EnqueueReminders(ctx); err != nil {
			t.Fatal(err)
		}
	}
	run()
	if got := eveningRows(t, st, owner); len(got) != 0 {
		t.Fatalf("before the hour: %+v", got)
	}

	clk.t = utc("2030-06-10T16:00:00Z") // 21:00
	run()
	clk.t = utc("2030-06-10T17:30:00Z") // again, within the window
	run()
	want := map[int64]int64{owner: f.hh, byDefault: hh2, lowest: f.hh, child: hh2, notArchived: hh2}
	for user, hh := range want {
		got := eveningRows(t, st, user)
		if len(got) != 1 || got[0].household != hh || got[0].key != "evening:2030-06-10" ||
			!got[0].sendAfter.Equal(utc("2030-06-10T16:00:00Z")) || got[0].payload != (notify.EveningReminderPayload{Date: "2030-06-10", Hour: 21}) {
			t.Errorf("user %d: want one row in household %d, got %+v", user, hh, got)
		}
	}
	for _, user := range []int64{viewer, blocked, off, left, onlyArchived, noHousehold, newYork} {
		if got := eveningRows(t, st, user); len(got) != 0 {
			t.Errorf("user %d: want nothing, got %+v", user, got)
		}
	}

	// The window is over: the next day's 23:00 enqueues nothing.
	clk.t = utc("2030-06-11T18:00:00Z")
	run()
	if got := eveningRows(t, st, owner); len(got) != 1 {
		t.Fatalf("after the window: %+v", got)
	}

	// New York's 20:00 is 00:00 UTC of the next day; Tashkent's evening users
	// get nothing then (05:00 there).
	clk.t = utc("2030-06-11T00:30:00Z")
	run()
	if got := eveningRows(t, st, newYork); len(got) != 1 || got[0].payload.Date != "2030-06-10" || got[0].key != "evening:2030-06-10" ||
		!got[0].sendAfter.Equal(utc("2030-06-11T00:00:00Z")) {
		t.Fatalf("New York: %+v", got)
	}
	if got := eveningRows(t, st, owner); len(got) != 1 {
		t.Fatalf("Tashkent at 05:30: %+v", got)
	}
}

func TestEveningReminderDelivery(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	eveningCleanup(t, st)
	f := newFx(t, "Asia/Tashkent")
	ctx := context.Background()
	hh2 := evHousehold(t, f, "Dacha")
	at := func(h int) *int { return &h }
	food := scalar(t, st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'food'", f.hh)
	food2 := scalar(t, st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'food'", hh2)
	// record makes user write an expense in hh, created at createdAt.
	record := func(user, hh, cash, category int64, createdAt string) {
		t.Helper()
		tr, _, err := f.svc.CreateTransaction(ctx, user, hh, ledger.NewTransaction{
			Type: ledger.TypeExpense, AmountMinor: 5_000, AccountID: cash, CategoryID: category,
		})
		if err != nil {
			t.Fatal(err)
		}
		exec(t, st, "UPDATE transactions SET created_at = $2 WHERE id = $1", tr.ID, utc(createdAt))
	}
	user := func(role string, hour int) (id, member, cash int64) {
		t.Helper()
		id = evUser(t, st, "Asia/Tashkent", at(hour))
		member, cash = evJoin(t, st, f.hh, id, role)
		return id, member, cash
	}

	sent, _, _ := user("adult", 21)
	recordedHere, _, hereCash := user("adult", 21)
	recordedElsewhere, _, _ := user("adult", 21)
	_, elsewhereCash := evJoin(t, st, hh2, recordedElsewhere, "adult")
	yesterday, _, yesterdayCash := user("adult", 21)
	record(yesterday, f.hh, yesterdayCash, food, "2030-06-09T18:59:59Z") // 23:59:59 of 9 June in Tashkent
	turnedOff, _, _ := user("adult", 21)
	moved, _, _ := user("adult", 21)
	leftHousehold, leftMember, _ := user("adult", 21)
	nowViewer, viewerMember, _ := user("adult", 21)
	blocked, _, _ := user("adult", 21)
	child, _, _ := user("child", 21)
	late, _, _ := user("adult", 19)
	midnight, _, _ := user("adult", 23)

	clk := &clock{t: utc("2030-06-10T14:30:00Z")} // 19:30: the 19:00 one only
	fk := &fake{}
	s := &notify.Scheduler{Store: st, Now: clk.now, Notifier: fk}
	if _, err := s.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	clk.t = utc("2030-06-10T16:00:00Z") // 21:00
	if _, err := s.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	// Between the queueing and the delivery.
	record(recordedHere, f.hh, hereCash, food, "2030-06-10T16:10:00Z")
	record(recordedElsewhere, hh2, elsewhereCash, food2, "2030-06-09T19:00:00Z") // the local midnight itself
	exec(t, st, "UPDATE users SET evening_reminder_hour = NULL WHERE id = $1", turnedOff)
	exec(t, st, "UPDATE users SET evening_reminder_hour = 22 WHERE id = $1", moved)
	exec(t, st, "UPDATE memberships SET left_at = now() WHERE id = $1", leftMember)
	exec(t, st, "UPDATE memberships SET role = 'viewer' WHERE id = $1", viewerMember)
	exec(t, st, "UPDATE users SET blocked_at = now() WHERE id = $1", blocked)

	clk.t = utc("2030-06-10T16:30:00Z")
	if _, _, err := s.Deliver(ctx); err != nil {
		t.Fatal(err)
	}
	got := func(user int64) []notify.Notification {
		fk.mu.Lock()
		defer fk.mu.Unlock()
		var out []notify.Notification
		for _, n := range fk.got {
			if n.Kind == notify.KindEveningReminder && n.UserID == user {
				out = append(out, n)
			}
		}
		return out
	}
	dropped := func(user int64) bool {
		t.Helper()
		var n int64
		if err := st.Pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE kind = $1 AND user_id = $2
			AND sent_at IS NOT NULL AND last_error = 'dropped: no longer current'`, notify.KindEveningReminder, user).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	for name, u := range map[string]int64{"nothing recorded": sent, "recorded only yesterday": yesterday, "child": child} {
		ns := got(u)
		if len(ns) != 1 || ns[0].HouseholdID != f.hh {
			t.Errorf("%s: want it sent, got %+v", name, ns)
			continue
		}
		var p notify.EveningReminderPayload
		if err := json.Unmarshal(ns[0].Payload, &p); err != nil || p != (notify.EveningReminderPayload{Date: "2030-06-10", Hour: 21}) {
			t.Errorf("%s: payload %s", name, ns[0].Payload)
		}
	}
	for name, u := range map[string]int64{
		"recorded after it was queued": recordedHere, "recorded in another household": recordedElsewhere,
		"turned off": turnedOff, "moved to another hour": moved, "left the household": leftHousehold,
		"became a viewer": nowViewer, "blocked": blocked, "its window is over": late,
	} {
		if ns := got(u); len(ns) != 0 || !dropped(u) {
			t.Errorf("%s: want it dropped, got %+v", name, ns)
		}
	}

	// 23:00, delivered at 00:30 of the next day (still within two hours):
	// the day it was about is over.
	clk.t = utc("2030-06-10T18:30:00Z")
	if _, err := s.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	if rows := eveningRows(t, st, midnight); len(rows) != 1 {
		t.Fatalf("23:00: %+v", rows)
	}
	clk.t = utc("2030-06-10T19:30:00Z")
	if _, _, err := s.Deliver(ctx); err != nil {
		t.Fatal(err)
	}
	if ns := got(midnight); len(ns) != 0 || !dropped(midnight) {
		t.Errorf("after midnight: want it dropped, got %+v", ns)
	}
}
