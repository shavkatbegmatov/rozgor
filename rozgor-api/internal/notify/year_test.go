package notify_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

// yearWindows is the year-report windows of PlanningWindows.
func yearWindows(loc *time.Location, now time.Time) []notify.Window {
	var out []notify.Window
	for _, w := range notify.PlanningWindows(loc, now, notify.DefaultLookback) {
		if w.Kind == notify.KindYearReport {
			out = append(out, w)
		}
	}
	return out
}

// The year report fires on 1 January at YearReportHour local time and is
// about the year that ended; the lookback decides how late it may still be
// queued.
func TestYearReportWindow(t *testing.T) {
	tk := zone(t, "Asia/Tashkent")
	at := time.Date(2027, 1, 1, notify.YearReportHour, 0, 0, 0, tk)
	for _, now := range []time.Time{at, at.Add(notify.DefaultLookback - time.Second)} {
		ws := yearWindows(tk, now)
		if len(ws) != 1 {
			t.Fatalf("%v: %+v", now, ws)
		}
		w := ws[0]
		if !w.At.Equal(at) || w.Label != "2026" || !w.From.Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, tk)) ||
			!w.To.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, tk)) || w.Key(42) != "year_report:42:2026" {
			t.Fatalf("%v: %+v", now, w)
		}
	}
	for _, now := range []time.Time{
		at.Add(-time.Second),                   // before noon
		at.Add(notify.DefaultLookback),         // a day late
		time.Date(2027, 3, 1, 12, 0, 0, 0, tk), // any other first of the month
		time.Date(2026, 12, 31, 23, 59, 0, 0, tk),
	} {
		if ws := yearWindows(tk, now); len(ws) != 0 {
			t.Fatalf("%v: %+v", now, ws)
		}
	}
	// 1 January noon in New York is 2 January in Tashkent: each household's
	// own clock.
	ny := zone(t, "America/New_York")
	if ws := yearWindows(ny, time.Date(2027, 1, 1, 12, 0, 0, 0, ny)); len(ws) != 1 || ws[0].Label != "2026" {
		t.Fatalf("New York: %+v", ws)
	}
}

// Queued like the monthly report: to the group with monthly reports on,
// otherwise to every owner; once per household and year; not for a year
// without transactions. At delivery a group that switched the monthly
// report off sends it to the owners.
func TestYearReportQueueAndDelivery(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	t.Cleanup(func() { reset(t, st) })
	tk := zone(t, "Asia/Tashkent")
	start := time.Date(2027, 1, 1, notify.YearReportHour-1, 59, 0, 0, tk)
	groupOn := newPfx(t, "Asia/Tashkent", start)
	groupLater := newPfx(t, "Asia/Tashkent", start)
	private := newPfx(t, "Asia/Tashkent", start)
	switchedOff := newPfx(t, "Asia/Tashkent", start)
	quiet := newPfx(t, "Asia/Tashkent", start)
	all := []*pfx{groupOn, groupLater, private, switchedOff, quiet}
	for _, x := range all[1:] {
		x.clk, x.sched = groupOn.clk, groupOn.sched
		x.svc.Now = groupOn.clk.now
	}
	chatOn, chatLater, chatOff := -1008870000-groupOn.hh, -1008870000-groupLater.hh, -1008870000-switchedOff.hh
	exec(t, st, "INSERT INTO household_chats (household_id, chat_id, linked_by) VALUES ($1, $2, $3), ($4, $5, $6), ($7, $8, $9)",
		groupOn.hh, chatOn, groupOn.owner, groupLater.hh, chatLater, groupLater.owner, switchedOff.hh, chatOff, switchedOff.owner)
	exec(t, st, "UPDATE household_chats SET monthly_report = false WHERE household_id = $1", switchedOff.hh)
	exec(t, st, "UPDATE memberships SET role = 'owner' WHERE id = $1", private.wife) // two owners
	for _, x := range all[:4] {
		x.spend(100, time.Date(2026, 6, 1, 12, 0, 0, 0, tk))
	}
	quiet.spend(100, time.Date(2025, 12, 31, 23, 30, 0, 0, tk)) // the year before
	quiet.spend(100, time.Date(2027, 1, 1, 0, 10, 0, 0, tk))    // the new year

	groupOn.enqueue()
	for _, x := range all {
		if r := rows(t, st, x.hh, notify.KindYearReport); len(r) != 0 {
			t.Fatalf("year report before noon: %+v", r)
		}
	}
	groupOn.clk.t = time.Date(2027, 1, 1, notify.YearReportHour, 0, 0, 0, tk)
	groupOn.enqueue()
	groupOn.enqueue()
	for _, x := range []*pfx{groupOn, groupLater} {
		r := rows(t, st, x.hh, notify.KindYearReport)
		if len(r) != 1 || r[0].ChatID == nil || r[0].UserID != nil || r[0].Key != "year_report:"+itoa(x.hh)+":2026" {
			t.Fatalf("group year report: %+v", r)
		}
		var p notify.YearReportPayload
		if err := json.Unmarshal(r[0].Payload, &p); err != nil || p.HouseholdID != x.hh || p.Year != 2026 ||
			!p.From.Equal(time.Date(2026, 1, 1, 0, 0, 0, 0, tk)) || !p.To.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, tk)) {
			t.Fatalf("payload %s: %v", r[0].Payload, err)
		}
	}
	if r := rows(t, st, private.hh, notify.KindYearReport); len(r) != 2 || r[0].UserID == nil || r[1].UserID == nil {
		t.Fatalf("to both owners privately: %+v", r)
	}
	if r := rows(t, st, switchedOff.hh, notify.KindYearReport); len(r) != 1 || r[0].UserID == nil || *r[0].UserID != switchedOff.ownerUser {
		t.Fatalf("monthly reports off in the group, so to the owner: %+v", r)
	}
	if r := rows(t, st, quiet.hh, notify.KindYearReport); len(r) != 0 {
		t.Fatalf("a year without transactions: %+v", r)
	}

	// The group switches monthly reports off before delivery: the owner gets
	// it instead, once; the other group gets its own.
	exec(t, st, "UPDATE household_chats SET monthly_report = false WHERE household_id = $1", groupLater.hh)
	fk := &fake{}
	groupOn.sched.Notifier = fk
	deliverAll(t, groupOn.sched)
	if to(fk, notify.KindYearReport, 0, chatOn) != 1 || to(fk, notify.KindYearReport, groupOn.ownerUser, 0) != 0 {
		t.Fatalf("group on: %+v", fk.got)
	}
	if to(fk, notify.KindYearReport, 0, chatLater) != 0 || to(fk, notify.KindYearReport, groupLater.ownerUser, 0) != 1 {
		t.Fatalf("switched off before delivery: %+v", fk.got)
	}
	if to(fk, notify.KindYearReport, private.ownerUser, 0) != 1 || to(fk, notify.KindYearReport, private.wifeUsr, 0) != 1 ||
		to(fk, notify.KindYearReport, switchedOff.ownerUser, 0) != 1 || to(fk, notify.KindYearReport, 0, chatOff) != 0 {
		t.Fatalf("owners: %+v", fk.got)
	}

	// Later the same day and the next morning nothing new is queued; the
	// re-enabled group gets no second copy.
	exec(t, st, "UPDATE household_chats SET monthly_report = true WHERE household_id = $1", groupLater.hh)
	groupOn.clk.t = time.Date(2027, 1, 2, notify.YearReportHour-1, 0, 0, 0, tk)
	groupOn.enqueue()
	deliverAll(t, groupOn.sched)
	for _, x := range all {
		n := len(rows(t, st, x.hh, notify.KindYearReport))
		if want := map[*pfx]int{groupOn: 1, groupLater: 2, private: 2, switchedOff: 1, quiet: 0}[x]; n != want {
			t.Fatalf("household %d: %d rows, want %d", x.hh, n, want)
		}
	}
	if to(fk, notify.KindYearReport, 0, chatLater) != 0 || to(fk, notify.KindYearReport, groupLater.ownerUser, 0) != 1 {
		t.Fatalf("a second copy: %+v", fk.got)
	}
}
