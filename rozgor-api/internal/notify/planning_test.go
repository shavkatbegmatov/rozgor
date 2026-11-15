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

func zone(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// pfx is fx with a controllable ledger clock and the scheduler.
type pfx struct {
	*fx
	clk   *clock
	sched *notify.Scheduler
	food  int64
}

func newPfx(t *testing.T, tz string, now time.Time) *pfx {
	f := newFx(t, tz)
	p := &pfx{fx: f, clk: &clock{t: now}}
	f.svc.Now = p.clk.now
	p.sched = &notify.Scheduler{Store: f.st, Now: p.clk.now}
	p.food = scalar(t, f.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'food'", f.hh)
	return p
}

func (p *pfx) spend(amount int64, when time.Time) {
	p.t.Helper()
	if _, _, err := p.svc.CreateTransaction(context.Background(), p.ownerUser, p.hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: amount, AccountID: p.ownerCash, CategoryID: p.food, OccurredAt: &when,
	}); err != nil {
		p.t.Fatal(err)
	}
}

func (p *pfx) enqueue() int {
	p.t.Helper()
	n, err := p.sched.EnqueuePlanning(context.Background())
	if err != nil {
		p.t.Fatal(err)
	}
	return n
}

type prow struct {
	ID      int64
	UserID  *int64
	ChatID  *int64
	Kind    string
	Key     string
	Payload []byte
	Sent    bool
	Error   *string
}

func rows(t *testing.T, st *store.Store, hh int64, kind string) []prow {
	t.Helper()
	r, err := st.Pool.Query(context.Background(), `SELECT id, user_id, chat_id, kind, dedupe_key, payload, sent_at IS NOT NULL, last_error
		FROM notifications WHERE household_id = $1 AND kind = $2 ORDER BY id`, hh, kind)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var out []prow
	for r.Next() {
		var x prow
		if err := r.Scan(&x.ID, &x.UserID, &x.ChatID, &x.Kind, &x.Key, &x.Payload, &x.Sent, &x.Error); err != nil {
			t.Fatal(err)
		}
		out = append(out, x)
	}
	return out
}

func (p *pfx) budget(amount int64, alert int) int64 {
	return scalar(p.t, p.st, "INSERT INTO budgets (household_id, currency, amount_minor, alert_percent, created_by) VALUES ($1, 'UZS', $2, $3, $4) RETURNING id",
		p.hh, amount, alert, p.owner)
}

func TestBudgetAlertsOncePerLevel(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	t.Cleanup(func() { reset(t, st) })
	tk := zone(t, "Asia/Tashkent")
	p := newPfx(t, "Asia/Tashkent", time.Date(2027, 3, 10, 12, 0, 0, 0, tk))
	b := p.budget(1000, 80)
	p.spend(700, time.Date(2027, 3, 5, 10, 0, 0, 0, tk))
	// Spending of the previous month does not count.
	p.spend(5000, time.Date(2027, 2, 28, 23, 59, 0, 0, tk))
	p.enqueue()
	if r := rows(t, st, p.hh, notify.KindBudgetAlert); len(r) != 0 {
		t.Fatalf("alert at 70 %%: %+v", r)
	}
	p.spend(100, time.Date(2027, 3, 6, 10, 0, 0, 0, tk))
	p.enqueue()
	p.enqueue()
	r := rows(t, st, p.hh, notify.KindBudgetAlert)
	if len(r) != 1 || r[0].UserID == nil || *r[0].UserID != p.ownerUser || r[0].ChatID != nil {
		t.Fatalf("one alert to the owner (not the adult): %+v", r)
	}
	var pl notify.BudgetAlertPayload
	if err := json.Unmarshal(r[0].Payload, &pl); err != nil || pl.Level != notify.LevelAlert || pl.BudgetID != b || pl.Month != "2027-03" ||
		pl.SpentMinor != 800 || pl.AmountMinor != 1000 || pl.AlertPercent != 80 || pl.CategoryID != nil || pl.Currency != "UZS" {
		t.Fatalf("payload %s: %v", r[0].Payload, err)
	}
	p.spend(300, time.Date(2027, 3, 7, 10, 0, 0, 0, tk))
	p.enqueue()
	p.enqueue()
	r = rows(t, st, p.hh, notify.KindBudgetAlert)
	if len(r) != 2 || r[1].Key != notify.BudgetAlertKey(b, "2027-03", notify.LevelLimit) {
		t.Fatalf("limit alert: %+v", r)
	}

	// Delivered once each; the notifier sees the user.
	fk := &fake{}
	p.sched.Notifier = fk
	if _, _, err := p.sched.Deliver(context.Background()); err != nil {
		t.Fatal(err)
	}
	if fk.count(r[0].ID) != 1 || fk.count(r[1].ID) != 1 {
		t.Fatalf("delivery: %+v", fk.got)
	}
	// The rows outlive the general retention (they remember the levels).
	// (created_at is the database clock; align it with the test clock.)
	exec(t, st, "UPDATE notifications SET created_at = send_after WHERE household_id = $1", p.hh)
	p.clk.t = p.clk.t.Add(5 * 24 * time.Hour)
	if _, err := p.sched.Cleanup(context.Background()); err != nil {
		t.Fatal(err)
	}
	p.enqueue()
	if r := rows(t, st, p.hh, notify.KindBudgetAlert); len(r) != 2 {
		t.Fatalf("after cleanup: %+v", r)
	}

	// A new month starts over; jumping straight past 100 % sends only the limit.
	p.clk.t = time.Date(2027, 4, 2, 12, 0, 0, 0, tk)
	p.enqueue()
	if r := rows(t, st, p.hh, notify.KindBudgetAlert); len(r) != 2 {
		t.Fatalf("April without spending: %+v", r)
	}
	p.spend(1200, time.Date(2027, 4, 2, 9, 0, 0, 0, tk))
	p.enqueue()
	r = rows(t, st, p.hh, notify.KindBudgetAlert)
	if len(r) != 3 || r[2].Key != notify.BudgetAlertKey(b, "2027-04", notify.LevelLimit) {
		t.Fatalf("April: %+v", r)
	}
	// Spending falls back between the levels (a deleted transaction): the
	// alert level is not sent after the limit one.
	exec(t, st, "UPDATE budgets SET amount_minor = 1400 WHERE id = $1", b) // 1200 = 85 %
	p.enqueue()
	if r := rows(t, st, p.hh, notify.KindBudgetAlert); len(r) != 3 {
		t.Fatalf("alert after limit: %+v", r)
	}
}

func TestBudgetAlertRaisedArchivedAndGroup(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	t.Cleanup(func() { reset(t, st) })
	tk := zone(t, "Asia/Tashkent")
	ctx := context.Background()
	p := newPfx(t, "Asia/Tashkent", time.Date(2027, 5, 20, 12, 0, 0, 0, tk))
	raised := p.budget(1000, 80)
	p.spend(850, time.Date(2027, 5, 3, 10, 0, 0, 0, tk))
	p.enqueue()
	if r := rows(t, st, p.hh, notify.KindBudgetAlert); len(r) != 1 {
		t.Fatalf("alert: %+v", r)
	}
	// Raised above the spending before delivery: dropped, and no new alert.
	exec(t, st, "UPDATE budgets SET amount_minor = 2000 WHERE id = $1", raised)
	fk := &fake{}
	p.sched.Notifier = fk
	if _, _, err := p.sched.Deliver(ctx); err != nil {
		t.Fatal(err)
	}
	r := rows(t, st, p.hh, notify.KindBudgetAlert)
	if len(fk.got) != 0 || !r[0].Sent || r[0].Error == nil {
		t.Fatalf("raised budget alert delivered: %+v %+v", fk.got, r)
	}
	p.enqueue()
	if r := rows(t, st, p.hh, notify.KindBudgetAlert); len(r) != 1 {
		t.Fatalf("raised budget alerted again: %+v", r)
	}

	// An archived budget does not alert; one archived after its alert was
	// queued is dropped.
	exec(t, st, "UPDATE budgets SET archived_at = now() WHERE id = $1", raised)
	q := scalar(t, st, "INSERT INTO budgets (household_id, currency, amount_minor, created_by, archived_at) VALUES ($1, 'UZS', 100, $2, now()) RETURNING id", p.hh, p.owner)
	p.enqueue()
	if r := rows(t, st, p.hh, notify.KindBudgetAlert); len(r) != 1 {
		t.Fatalf("archived budget alerted: %+v %d", r, q)
	}
	late := p.budget(800, 50)
	p.enqueue()
	exec(t, st, "UPDATE budgets SET archived_at = now() WHERE id = $1", late)
	fk.got = nil
	_, _, _ = p.sched.Deliver(ctx)
	if len(fk.got) != 0 {
		t.Fatalf("alert of an archived budget delivered: %+v", fk.got)
	}

	// With a linked group the alert goes to the group only, and the bot gets the chat id.
	const chat = int64(-1005550001)
	exec(t, st, "INSERT INTO household_chats (household_id, chat_id, title, linked_by) VALUES ($1, $2, 'Oila', $3)", p.hh, chat, p.owner)
	group := p.budget(500, 80)
	p.enqueue()
	var gr []prow
	for _, x := range rows(t, st, p.hh, notify.KindBudgetAlert) {
		if x.Key == notify.BudgetAlertKey(group, "2027-05", notify.LevelLimit) {
			gr = append(gr, x)
		}
	}
	if len(gr) != 1 || gr[0].ChatID == nil || *gr[0].ChatID != chat || gr[0].UserID != nil {
		t.Fatalf("group alert: %+v", gr)
	}
	fk.got = nil
	_, _, _ = p.sched.Deliver(ctx)
	if len(fk.got) != 1 || fk.got[0].ChatID != chat || fk.got[0].UserID != 0 || fk.got[0].TelegramID != 0 || fk.got[0].Locale != "uz" || fk.got[0].HouseholdID != p.hh {
		t.Fatalf("delivered to the group: %+v", fk.got)
	}
	// Unlinked before delivery: dropped.
	exec(t, st, "UPDATE budgets SET archived_at = now() WHERE id = $1", group)
	another := p.budget(400, 80)
	p.enqueue()
	exec(t, st, "DELETE FROM household_chats WHERE household_id = $1", p.hh)
	fk.got = nil
	_, _, _ = p.sched.Deliver(ctx)
	if len(fk.got) != 0 {
		t.Fatalf("delivered to an unlinked group: %+v (%d)", fk.got, another)
	}
}

func TestWeeklyDigestTiming(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	t.Cleanup(func() { reset(t, st) })
	tk, lon := zone(t, "Asia/Tashkent"), zone(t, "Europe/London")
	// Sunday 14 March 2027, 19:59 in Tashkent.
	p := newPfx(t, "Asia/Tashkent", time.Date(2027, 3, 14, 19, 59, 0, 0, tk))
	l := newPfx(t, "Europe/London", p.clk.t)
	l.clk, l.sched.Now = p.clk, p.clk.now
	l.svc.Now = p.clk.now
	empty := newPfx(t, "Asia/Tashkent", p.clk.t)
	off := newPfx(t, "Asia/Tashkent", p.clk.t)
	noChat := newPfx(t, "Asia/Tashkent", p.clk.t)
	for i, x := range []*pfx{p, l, empty, off} {
		exec(t, st, "INSERT INTO household_chats (household_id, chat_id, linked_by) VALUES ($1, $2, $3)", x.hh, int64(-1007770000-i), x.owner)
	}
	exec(t, st, "UPDATE household_chats SET weekly_digest = false WHERE household_id = $1", off.hh)
	// Monday 00:00 Tashkent is in the week; the previous Sunday is not.
	p.spend(100, time.Date(2027, 3, 8, 0, 0, 0, 0, tk))
	empty.spend(100, time.Date(2027, 3, 7, 23, 59, 0, 0, tk))
	l.spend(100, time.Date(2027, 3, 10, 12, 0, 0, 0, lon))
	off.spend(100, time.Date(2027, 3, 10, 12, 0, 0, 0, tk))
	noChat.spend(100, time.Date(2027, 3, 10, 12, 0, 0, 0, tk))

	p.enqueue()
	if r := rows(t, st, p.hh, notify.KindWeeklyDigest); len(r) != 0 {
		t.Fatalf("digest before 20:00: %+v", r)
	}
	p.clk.t = time.Date(2027, 3, 14, 20, 0, 0, 0, tk) // 15:00 UTC, 15:00 in London
	p.enqueue()
	p.enqueue()
	r := rows(t, st, p.hh, notify.KindWeeklyDigest)
	if len(r) != 1 || r[0].ChatID == nil {
		t.Fatalf("Tashkent digest: %+v", r)
	}
	var pl notify.WeeklyDigestPayload
	_ = json.Unmarshal(r[0].Payload, &pl)
	if pl.WeekStart != "2027-03-08" || !pl.From.Equal(time.Date(2027, 3, 8, 0, 0, 0, 0, tk)) || !pl.To.Equal(time.Date(2027, 3, 15, 0, 0, 0, 0, tk)) || pl.HouseholdID != p.hh {
		t.Fatalf("payload: %s", r[0].Payload)
	}
	for _, x := range []*pfx{l, empty, off, noChat} {
		if r := rows(t, st, x.hh, notify.KindWeeklyDigest); len(r) != 0 {
			t.Fatalf("household %d got a digest: %+v", x.hh, r)
		}
	}
	p.clk.t = time.Date(2027, 3, 14, 20, 0, 0, 0, lon)
	p.enqueue()
	if r := rows(t, st, l.hh, notify.KindWeeklyDigest); len(r) != 1 {
		t.Fatalf("London digest at its 20:00: %+v", r)
	}
	if r := rows(t, st, p.hh, notify.KindWeeklyDigest); len(r) != 1 {
		t.Fatalf("Tashkent digest twice: %+v", r)
	}
	// A day later the window has passed; the next Sunday brings the next one.
	p.clk.t = time.Date(2027, 3, 21, 20, 30, 0, 0, tk)
	p.spend(5, time.Date(2027, 3, 16, 9, 0, 0, 0, tk))
	p.enqueue()
	if r := rows(t, st, p.hh, notify.KindWeeklyDigest); len(r) != 2 || r[1].Key != notify.KindWeeklyDigest+":"+itoa(p.hh)+":2027-03-15" {
		t.Fatalf("second week: %+v", r)
	}
	// Delivery rechecks the setting.
	exec(t, st, "UPDATE household_chats SET weekly_digest = false WHERE household_id = $1", p.hh)
	fk := &fake{}
	p.sched.Notifier = fk
	_, _, _ = p.sched.Deliver(context.Background())
	for _, n := range fk.got {
		if n.HouseholdID == p.hh {
			t.Fatalf("digest delivered after it was switched off: %+v", n)
		}
	}
}

func TestMonthlyReportAndBackup(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	t.Cleanup(func() { reset(t, st) })
	tk := zone(t, "Asia/Tashkent")
	start := time.Date(2027, 4, 1, 8, 59, 0, 0, tk)
	group := newPfx(t, "Asia/Tashkent", start)
	private := newPfx(t, "Asia/Tashkent", start)
	switchedOff := newPfx(t, "Asia/Tashkent", start)
	lateOnly := newPfx(t, "Asia/Tashkent", start)
	never := newPfx(t, "Asia/Tashkent", start)
	all := []*pfx{group, private, switchedOff, lateOnly}
	for _, x := range all[1:] {
		x.clk, x.sched = group.clk, group.sched
		x.svc.Now = group.clk.now
	}
	exec(t, st, "INSERT INTO household_chats (household_id, chat_id, linked_by) VALUES ($1, -1008880001, $2), ($3, -1008880002, $4)",
		group.hh, group.owner, switchedOff.hh, switchedOff.owner)
	exec(t, st, "UPDATE household_chats SET monthly_report = false WHERE household_id = $1", switchedOff.hh)
	exec(t, st, "UPDATE memberships SET role = 'owner' WHERE id = $1", private.wife) // two owners
	group.spend(100, time.Date(2027, 3, 31, 23, 30, 0, 0, tk))
	private.spend(100, time.Date(2027, 3, 1, 0, 0, 0, 0, tk))
	switchedOff.spend(100, time.Date(2027, 3, 15, 0, 0, 0, 0, tk))
	lateOnly.spend(100, time.Date(2027, 4, 1, 0, 10, 0, 0, tk)) // April, not March

	group.enqueue()
	for _, x := range all {
		if r := rows(t, st, x.hh, notify.KindMonthlyReport); len(r) != 0 {
			t.Fatalf("report before 09:00: %+v", r)
		}
	}
	group.clk.t = time.Date(2027, 4, 1, 9, 0, 0, 0, tk)
	group.enqueue()
	group.enqueue()
	if r := rows(t, st, group.hh, notify.KindMonthlyReport); len(r) != 1 || r[0].ChatID == nil {
		t.Fatalf("group report: %+v", r)
	}
	var pl notify.MonthlyReportPayload
	_ = json.Unmarshal(rows(t, st, group.hh, notify.KindMonthlyReport)[0].Payload, &pl)
	if pl.Month != "2027-03" || !pl.From.Equal(time.Date(2027, 3, 1, 0, 0, 0, 0, tk)) || !pl.To.Equal(time.Date(2027, 4, 1, 0, 0, 0, 0, tk)) {
		t.Fatalf("report payload: %+v", pl)
	}
	if r := rows(t, st, private.hh, notify.KindMonthlyReport); len(r) != 2 || r[0].UserID == nil || r[1].UserID == nil {
		t.Fatalf("report to both owners privately: %+v", r)
	}
	if r := rows(t, st, switchedOff.hh, notify.KindMonthlyReport); len(r) != 1 || r[0].UserID == nil || *r[0].UserID != switchedOff.ownerUser {
		t.Fatalf("switched off in the group, so to the owner: %+v", r)
	}
	if r := rows(t, st, lateOnly.hh, notify.KindMonthlyReport); len(r) != 0 {
		t.Fatalf("report of an empty month: %+v", r)
	}
	for _, x := range all {
		if r := rows(t, st, x.hh, notify.KindHouseholdBackup); len(r) != 0 {
			t.Fatalf("backup before 10:00: %+v", r)
		}
	}

	// Backups at 10:00: one per owner, once a month, never to the group.
	group.clk.t = time.Date(2027, 4, 1, 10, 0, 0, 0, tk)
	group.enqueue()
	group.enqueue()
	if r := rows(t, st, private.hh, notify.KindHouseholdBackup); len(r) != 2 {
		t.Fatalf("backup per owner: %+v", r)
	}
	for _, x := range []*pfx{group, switchedOff, lateOnly} {
		r := rows(t, st, x.hh, notify.KindHouseholdBackup)
		if len(r) != 1 || r[0].UserID == nil || *r[0].UserID != x.ownerUser || r[0].ChatID != nil {
			t.Fatalf("backup of %d: %+v", x.hh, r)
		}
		var bp notify.HouseholdBackupPayload
		if err := json.Unmarshal(r[0].Payload, &bp); err != nil || bp.On != "2027-04-01" || bp.HouseholdID != x.hh {
			t.Fatalf("backup payload: %s", r[0].Payload)
		}
	}
	if r := rows(t, st, never.hh, notify.KindHouseholdBackup); len(r) != 0 {
		t.Fatalf("backup of a household without transactions: %+v", r)
	}
	group.clk.t = time.Date(2027, 4, 15, 10, 0, 0, 0, tk)
	group.enqueue()
	if r := rows(t, st, group.hh, notify.KindHouseholdBackup); len(r) != 1 {
		t.Fatalf("second backup in April: %+v", r)
	}
	group.clk.t = time.Date(2027, 5, 1, 10, 30, 0, 0, tk)
	group.enqueue()
	if r := rows(t, st, group.hh, notify.KindHouseholdBackup); len(r) != 2 {
		t.Fatalf("May backup: %+v", r)
	}

	// Delivery: a backup to someone who is no longer an owner is dropped.
	exec(t, st, "UPDATE memberships SET role = 'adult' WHERE id = $1", private.wife)
	fk := &fake{}
	group.sched.Notifier = fk
	if _, _, err := group.sched.Deliver(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, n := range fk.got {
		if n.UserID == private.wifeUsr {
			t.Fatalf("delivered to a former owner: %+v", n)
		}
	}
}

func itoa(v int64) string { return jsonNum(v) }

func jsonNum(v int64) string { b, _ := json.Marshal(v); return string(b) }

// A time zone PostgreSQL does not know (stored before validation, or by a
// newer Go tzdata) must not stop budget alerts for every household.
func TestBudgetAlertsSurviveAnUnknownZone(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	t.Cleanup(func() { reset(t, st) })
	tk := zone(t, "Asia/Tashkent")
	now := time.Date(2027, 3, 10, 12, 0, 0, 0, tk)
	good := newPfx(t, "Asia/Tashkent", now)
	bad := newPfx(t, "Asia/Tashkent", now)
	good.budget(1000, 80)
	bad.budget(1000, 80)
	good.spend(900, time.Date(2027, 3, 5, 10, 0, 0, 0, tk))
	bad.spend(900, time.Date(2027, 3, 5, 10, 0, 0, 0, tk))
	if _, err := st.Pool.Exec(context.Background(), "UPDATE households SET timezone = 'Mars/Olympus_Mons' WHERE id = $1", bad.hh); err != nil {
		t.Fatal(err)
	}
	if n, err := good.sched.EnqueuePlanning(context.Background()); err != nil || n == 0 {
		t.Fatalf("enqueue: %d %v", n, err)
	}
	for _, p := range []*pfx{good, bad} {
		if r := rows(t, st, p.hh, notify.KindBudgetAlert); len(r) != 1 {
			t.Fatalf("household %d: %+v", p.hh, r)
		}
	}
	// Delivery re-checks the alert with the same fallback.
	fk := &fake{}
	good.sched.Notifier = fk
	if sent, _, err := good.sched.Deliver(context.Background()); err != nil || sent < 2 {
		t.Fatalf("deliver: %d %v", sent, err)
	}
}
