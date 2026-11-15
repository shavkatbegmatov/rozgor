package notify_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

// utilFx is fx with a property, helpers for services and rules, and a
// cleanup that archives the household (the scheduler scans every household
// of the shared test database).
type utilFx struct {
	*fx
	property int64
	utilCat  int64
	foodCat  int64
}

func newUtilFx(t *testing.T) *utilFx {
	f := &utilFx{fx: newFx(t, "Asia/Tashkent")}
	f.property = scalar(t, f.st, "INSERT INTO properties (household_id, name) VALUES ($1, 'Uy') RETURNING id", f.hh)
	f.utilCat = scalar(t, f.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'utilities'", f.hh)
	f.foodCat = scalar(t, f.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'food'", f.hh)
	t.Cleanup(func() { exec(t, f.st, "UPDATE households SET archived_at = now() WHERE id = $1", f.hh) })
	return f
}

func (f *utilFx) service(name string, billingDay, readingDay any) int64 {
	unit, meter := "none", false
	if readingDay != nil {
		unit, meter = "kwh", true
	}
	return scalar(f.t, f.st, `INSERT INTO utility_services (household_id, property_id, kind, name, unit, has_meter, currency, billing_day, reading_day)
		VALUES ($1, $2, 'electricity', $3, $4, $5, 'UZS', $6, $7) RETURNING id`, f.hh, f.property, name, unit, meter, billingDay, readingDay)
}

func (f *utilFx) payService(service int64, at string) {
	f.t.Helper()
	f.payFor(service, at, "")
}

// payFor pays a service's bill on at; period ("YYYY-MM", "" = the default:
// the month of at in the household's zone) is the bill it is for.
func (f *utilFx) payFor(service int64, at, period string) {
	f.t.Helper()
	when := utc(at)
	in := ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 100, AccountID: f.ownerCash, CategoryID: f.utilCat,
		OccurredAt: &when, UtilityServiceID: service,
	}
	if period != "" {
		p, ok := ledger.ParsePeriod(period)
		if !ok {
			f.t.Fatal(period)
		}
		in.UtilityPeriod = &p
	}
	if _, _, err := f.svc.CreateTransaction(context.Background(), f.ownerUser, f.hh, in); err != nil {
		f.t.Fatal(err)
	}
}

// recipients maps each dedupe key to the users it was queued for.
func recipients(ns []note) map[string]map[int64]bool {
	out := map[string]map[int64]bool{}
	for _, n := range ns {
		if out[n.key] == nil {
			out[n.key] = map[int64]bool{}
		}
		out[n.key][n.user] = true
	}
	return out
}

func (f *utilFx) rule(title string, member int64, due string, remind int) int64 {
	return scalar(f.t, f.st, `INSERT INTO recurring_rules (household_id, title, kind, currency, category_id, member_id,
		frequency, day_of_month, next_due_on, remind_days_before, created_by)
		VALUES ($1, $2, 'expense', 'UZS', $3, $4, 'monthly', extract(day FROM $5::date)::int, $5::date, $6, $7) RETURNING id`,
		f.hh, title, f.foodCat, member, due, remind, f.owner)
}

type note struct {
	user  int64
	kind  string
	key   string
	stage string
}

// notes are this household's rows of the given kinds, oldest first.
func (f *utilFx) notes(kinds ...string) []note {
	f.t.Helper()
	rows, err := f.st.Pool.Query(context.Background(), `SELECT user_id, kind, dedupe_key, COALESCE(payload->>'stage', '')
		FROM notifications WHERE household_id = $1 AND kind = ANY($2) ORDER BY id`, f.hh, kinds)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []note
	for rows.Next() {
		var n note
		if err := rows.Scan(&n.user, &n.kind, &n.key, &n.stage); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, n)
	}
	return out
}

func noteKeys(ns []note) map[string]int64 {
	out := map[string]int64{}
	for _, n := range ns {
		out[n.key] = n.user
	}
	return out
}

func id(v int64) string { return strconv.FormatInt(v, 10) }

func TestUtilityBillReminders(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	f := newUtilFx(t)
	ctx := context.Background()
	paid := f.service("Toʻlangan", 10, nil)
	lastMonth := f.service("Oktyabrda toʻlangan", 10, nil)
	f.payService(paid, "2026-11-05T07:00:00Z")
	f.payService(lastMonth, "2026-10-20T07:00:00Z")
	// Tashkent's month starts at 19:00 UTC the day before.
	novEarly := f.service("1-noyabr 00:30", 10, nil)
	f.payService(novEarly, "2026-10-31T19:30:00Z")
	octLate := f.service("31-oktyabr 23:30", 10, nil)
	f.payService(octLate, "2026-10-31T18:30:00Z")
	archived := f.service("Arxiv", 10, nil)
	exec(t, st, "UPDATE utility_services SET archived_at = now() WHERE id = $1", archived)
	otherProp := scalar(t, st, "INSERT INTO properties (household_id, name, archived_at) VALUES ($1, 'Eski', now()) RETURNING id", f.hh)
	oldHouse := scalar(t, st, `INSERT INTO utility_services (household_id, property_id, kind, name, currency, billing_day)
		VALUES ($1, $2, 'gas', 'Eski uy', 'UZS', 10) RETURNING id`, f.hh, otherProp)
	firstDay := f.service("1-kun", 1, nil)

	clk := &clock{t: utc("2026-11-09T03:59:00Z")} // 08:59 on the 9th in Tashkent
	s := &notify.Scheduler{Store: st, Now: clk.now}
	if _, err := s.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.notes(notify.KindUtilityBill); len(got) != 0 {
		t.Fatalf("before 09:00: %+v", got)
	}
	clk.t = utc("2026-11-09T04:00:00Z") // the day before, 09:00
	if _, err := s.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	k := func(svc int64, date, stage string) string {
		return "utility_bill:" + id(svc) + ":" + date + ":" + stage
	}
	got := noteKeys(f.notes(notify.KindUtilityBill))
	want := []string{k(lastMonth, "2026-11-10", "before"), k(octLate, "2026-11-10", "before")}
	if len(got) != len(want) {
		t.Fatalf("day before: %+v, want %+v", got, want)
	}
	// Owners and adults are reminded (they pay the bills).
	to := recipients(f.notes(notify.KindUtilityBill))
	for _, key := range want {
		if len(to[key]) != 2 || !to[key][f.ownerUser] || !to[key][f.wifeUsr] {
			t.Fatalf("day before: %+v lacks %s for the owner and the adult", to, key)
		}
	}
	for _, svc := range []int64{paid, novEarly, archived, oldHouse, firstDay} {
		for key := range got {
			if key == k(svc, "2026-11-10", "before") {
				t.Fatalf("service %d reminded: %v", svc, got)
			}
		}
	}
	// Repeated runs insert nothing.
	n := len(f.notes(notify.KindUtilityBill))
	if _, err := s.EnqueueReminders(ctx); err != nil || len(f.notes(notify.KindUtilityBill)) != n {
		t.Fatalf("dedupe: %v", err)
	}

	// On the day: the October payer is still due; pay it before delivery and the reminder is dropped.
	clk.t = utc("2026-11-10T04:00:00Z")
	if _, err := s.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	got = noteKeys(f.notes(notify.KindUtilityBill))
	if _, ok := got[k(lastMonth, "2026-11-10", "day")]; !ok {
		t.Fatalf("on the day: %+v", got)
	}
	f.payService(lastMonth, "2026-11-10T05:00:00Z")
	fk := &fake{}
	s.Notifier = fk
	for range 3 {
		if _, _, err := s.Deliver(ctx); err != nil {
			t.Fatal(err)
		}
	}
	var sentLast, sentLate int
	for _, g := range fk.got {
		if g.Kind != notify.KindUtilityBill {
			continue
		}
		var p notify.UtilityBillPayload
		if err := json.Unmarshal(g.Payload, &p); err != nil {
			t.Fatal(err)
		}
		switch p.ServiceID {
		case lastMonth:
			sentLast++
		case octLate:
			sentLate++
			if p.ServiceName != "31-oktyabr 23:30" || p.PropertyName != "Uy" || p.Currency != "UZS" || p.HouseholdID != f.hh {
				t.Fatalf("payload: %+v", p)
			}
		}
	}
	if sentLast != 0 || sentLate != 4 { // before and day, to the owner and the adult
		t.Fatalf("delivered: paid-meanwhile %d, unpaid %d", sentLast, sentLate)
	}

	// Month end: billing day 1 is reminded on the last day of the month before.
	clk.t = utc("2026-11-30T04:00:00Z")
	if _, err := s.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := noteKeys(f.notes(notify.KindUtilityBill))[k(firstDay, "2026-12-01", "before")]; !ok {
		t.Fatalf("billing day 1, the day before: %+v", f.notes(notify.KindUtilityBill))
	}
	clk.t = utc("2026-12-01T04:00:00Z")
	if _, err := s.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := noteKeys(f.notes(notify.KindUtilityBill))[k(firstDay, "2026-12-01", "day")]; !ok {
		t.Fatalf("billing day 1: %+v", f.notes(notify.KindUtilityBill))
	}
}

func TestUtilityReadingReminders(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	f := newUtilFx(t)
	ctx := context.Background()
	done := f.service("Yozilgan", nil, 10)
	yesterday := f.service("Kecha yozilgan", nil, 10)
	plain := f.service("Hisoblagichsiz", 10, nil)
	exec(t, st, "INSERT INTO meter_readings (household_id, service_id, reading_on, value, created_by) VALUES ($1, $2, '2026-11-10', 100, $3)", f.hh, done, f.owner)
	exec(t, st, "INSERT INTO meter_readings (household_id, service_id, reading_on, value, created_by) VALUES ($1, $2, '2026-11-09', 100, $3)", f.hh, yesterday, f.owner)
	clk := &clock{t: utc("2026-11-09T04:00:00Z")}
	s := &notify.Scheduler{Store: st, Now: clk.now}
	if _, err := s.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.notes(notify.KindUtilityReading); len(got) != 0 {
		t.Fatalf("no reading reminder the day before: %+v", got)
	}
	clk.t = utc("2026-11-10T04:00:00Z")
	if _, err := s.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	got := f.notes(notify.KindUtilityReading)
	to := recipients(got)["utility_reading:"+id(yesterday)+":2026-11-10:day"]
	if len(got) != 2 || len(to) != 2 || !to[f.ownerUser] || !to[f.wifeUsr] {
		t.Fatalf("reading reminders (owner and adult): %+v (plain %d)", got, plain)
	}
	// Recorded before delivery: dropped.
	exec(t, st, "INSERT INTO meter_readings (household_id, service_id, reading_on, value, created_by) VALUES ($1, $2, '2026-11-10', 120, $3)", f.hh, yesterday, f.owner)
	fk := &fake{}
	s.Notifier = fk
	if _, _, err := s.Deliver(ctx); err != nil {
		t.Fatal(err)
	}
	for _, g := range fk.got {
		if g.Kind == notify.KindUtilityReading {
			t.Fatalf("sent after the reading was recorded: %s", g.Payload)
		}
	}
}

func TestRecurringReminders(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	f := newUtilFx(t)
	ctx := context.Background()
	virtual := scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, NULL, 'child', 'Bola') RETURNING id", f.hh)
	rent := f.rule("Ijara", f.wife, "2026-11-20", 3)      // to the wife
	kinder := f.rule("Bogʻcha", virtual, "2026-11-20", 0) // virtual member: the creator; no day-before
	paused := f.rule("Toʻxtatilgan", f.owner, "2026-11-20", 1)
	exec(t, st, "UPDATE recurring_rules SET paused_at = now() WHERE id = $1", paused)
	archived := f.rule("Arxiv", f.owner, "2026-11-20", 1)
	exec(t, st, "UPDATE recurring_rules SET archived_at = now() WHERE id = $1", archived)
	goneUser := scalar(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'Ketgan') RETURNING id", tgSeq.Add(1))
	gone := scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name, left_at) VALUES ($1, $2, 'adult', 'Ketgan', now()) RETURNING id", f.hh, goneUser)
	left := f.rule("Ketganniki", gone, "2026-12-05", 0) // a member who left: the creator
	k := func(rule int64, stage string) string { return "recurring_due:" + id(rule) + ":2026-11-20:" + stage }

	clk := &clock{t: utc("2026-11-17T03:59:00Z")}
	s := &notify.Scheduler{Store: st, Now: clk.now}
	run := func(at string) map[string]int64 {
		t.Helper()
		clk.t = utc(at)
		if _, err := s.EnqueueReminders(ctx); err != nil {
			t.Fatal(err)
		}
		return noteKeys(f.notes(notify.KindRecurringDue))
	}
	if got := run("2026-11-17T03:59:00Z"); len(got) != 0 {
		t.Fatalf("08:59 three days before: %+v", got)
	}
	got := run("2026-11-17T04:00:00Z")
	if len(got) != 1 || got[k(rent, "before")] != f.wifeUsr {
		t.Fatalf("three days before: %+v", got)
	}
	got = run("2026-11-20T04:00:00Z")
	if len(got) != 3 || got[k(rent, "due")] != f.wifeUsr || got[k(kinder, "due")] != f.ownerUser {
		t.Fatalf("on the day: %+v", got)
	}
	for _, r := range []int64{paused, archived} {
		if _, ok := got[k(r, "due")]; ok {
			t.Fatalf("paused or archived rule reminded: %+v", got)
		}
	}
	// The rent is paid (the rule moves on): no overdue reminder; the kindergarten gets one.
	exec(t, st, "UPDATE recurring_rules SET next_due_on = '2026-12-20' WHERE id = $1", rent)
	got = run("2026-11-22T04:00:00Z")
	if _, ok := got[k(rent, "overdue")]; ok || got[k(kinder, "overdue")] != f.ownerUser || len(got) != 4 {
		t.Fatalf("two days after: %+v", got)
	}
	if got = run("2026-11-23T04:00:00Z"); len(got) != 4 {
		t.Fatalf("only one overdue reminder: %+v", got)
	}
	var p notify.RecurringDuePayload
	var raw []byte
	if err := st.Pool.QueryRow(ctx, "SELECT payload FROM notifications WHERE dedupe_key = $1", k(kinder, "overdue")).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.RuleID != kinder || p.Stage != notify.StageOverdue || p.DueOn != "2026-11-20" ||
		p.Title != "Bogʻcha" || p.Kind != "expense" || p.AmountMinor != nil || p.MemberID != virtual || p.CategoryID != f.foodCat {
		t.Fatalf("payload %s: %+v", raw, p)
	}
	// Skipped before delivery: the pending reminders of that date are dropped.
	exec(t, st, "UPDATE recurring_rules SET next_due_on = '2026-12-20' WHERE id = $1", kinder)
	fk := &fake{}
	s.Notifier = fk
	for range 3 {
		if _, _, err := s.Deliver(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range fk.got {
		if g.Kind == notify.KindRecurringDue {
			t.Fatalf("reminder of a rule that moved on: %s", g.Payload)
		}
	}
	if got := run("2026-12-05T04:00:00Z"); got["recurring_due:"+id(left)+":2026-12-05:due"] != f.ownerUser {
		t.Fatalf("member who left: %+v", got)
	}
}

// TestUnknownKindIsNotRetried: a notifier that does not know a kind answers
// ErrPermanent; the row is attempted once and never again.
func TestUnknownKindIsNotRetried(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	f := newUtilFx(t)
	ctx := context.Background()
	svc := f.service("Elektr", 10, nil)
	clk := &clock{t: utc("2026-11-10T04:00:00Z")}
	fk := &fake{fail: func(n notify.Notification) error {
		if n.Kind == notify.KindUtilityBill {
			return errors.Join(notify.ErrPermanent, errors.New("unknown notification kind"))
		}
		return nil
	}}
	s := &notify.Scheduler{Store: st, Notifier: fk, Now: clk.now}
	if _, err := s.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, _, err := s.Deliver(ctx); err != nil {
			t.Fatal(err)
		}
		clk.t = clk.t.Add(2 * time.Hour)
	}
	tries := 0
	for _, g := range fk.got {
		if g.Kind == notify.KindUtilityBill {
			tries++
		}
	}
	attempts := scalar(t, st, "SELECT attempts FROM notifications WHERE dedupe_key = $1 AND user_id = $2",
		"utility_bill:"+id(svc)+":2026-11-10:day", f.ownerUser)
	if tries != 2 || attempts != notify.DefaultMaxAttempts { // once to each of the two recipients
		t.Fatalf("tries %d, attempts %d", tries, attempts)
	}
}

// Regression: "paid" is decided by the month the payment is for, not by the
// day it was made. A bill of 1 December paid on 30 November (from its
// reminder) is not due again on 1 December; November's bill paid late on 2
// December does not silence December's reminders.
func TestUtilityBillByPeriod(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	f := newUtilFx(t)
	ctx := context.Background()
	early := f.service("Oldindan", 1, nil)
	late := f.service("Kechikkan", 5, nil)
	byDate := f.service("Sanasi boʻyicha", 5, nil)
	clk := &clock{t: utc("2026-11-30T04:00:00Z")} // 09:00 on 30 November in Tashkent
	s := &notify.Scheduler{Store: st, Now: clk.now}
	f.svc.Now = func() time.Time { return utc("2026-12-31T00:00:00Z") } // payments of the coming days are not "in the future"
	defer func() { f.svc.Now = nil }()
	run := func(at string) map[string]map[int64]bool {
		t.Helper()
		clk.t = utc(at)
		if _, err := s.EnqueueReminders(ctx); err != nil {
			t.Fatal(err)
		}
		return recipients(f.notes(notify.KindUtilityBill))
	}
	k := func(svc int64, date, stage string) string {
		return "utility_bill:" + id(svc) + ":" + date + ":" + stage
	}
	if got := run("2026-11-30T04:00:00Z"); len(got[k(early, "2026-12-01", "before")]) != 2 {
		t.Fatalf("the day before 1 December: %+v", got)
	}
	f.payFor(early, "2026-11-30T05:00:00Z", "2026-12") // answered from that reminder
	fk := &fake{}
	s.Notifier = fk
	if _, _, err := s.Deliver(ctx); err != nil {
		t.Fatal(err)
	}
	for _, g := range fk.got {
		t.Fatalf("delivered after the bill was paid: %s", g.Payload)
	}
	if got := run("2026-12-01T04:00:00Z"); got[k(early, "2026-12-01", "day")] != nil {
		t.Fatalf("1 December, paid on 30 November: %+v", got)
	}
	// November's bill of `late` paid on 2 December; `byDate` paid that day
	// through the API without a period (December by default).
	f.payFor(late, "2026-12-02T05:00:00Z", "2026-11")
	f.payService(byDate, "2026-12-02T05:00:00Z")
	got := run("2026-12-04T04:00:00Z")
	if len(got[k(late, "2026-12-05", "before")]) != 2 {
		t.Fatalf("December's reminder after November's late payment: %+v", got)
	}
	if got[k(byDate, "2026-12-05", "before")] != nil {
		t.Fatalf("paid in December for December: %+v", got)
	}

	// The adult became a viewer before delivery: her reminder is dropped.
	exec(t, st, "UPDATE memberships SET role = 'viewer' WHERE id = $1", f.wife)
	fk = &fake{}
	s.Notifier = fk
	for range 2 {
		if _, _, err := s.Deliver(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if len(fk.got) != 1 || fk.got[0].UserID != f.ownerUser || fk.got[0].Kind != notify.KindUtilityBill {
		t.Fatalf("delivered: %+v", fk.got)
	}
}

// Regression: a rule's reminder goes to someone who can pay or skip it.
func TestRecurringReminderRecipients(t *testing.T) {
	st := testdb.Store(t)
	reset(t, st)
	f := newUtilFx(t)
	ctx := context.Background()
	viewerUser := scalar(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'Buvi') RETURNING id", tgSeq.Add(1))
	viewer := scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'viewer', 'Buvi') RETURNING id", f.hh, viewerUser)
	proxyUser := scalar(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'Oʻgʻil') RETURNING id", tgSeq.Add(1))
	proxy := scalar(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'proxy', 'Oʻgʻil') RETURNING id", f.hh, proxyUser)
	toViewer := f.rule("Buvining nafaqasi", viewer, "2026-11-20", 0) // a viewer cannot act: the creator
	toProxy := f.rule("Oʻgʻilning toʻlovi", proxy, "2026-11-20", 0)
	nobody := scalar(t, st, `INSERT INTO recurring_rules (household_id, title, kind, currency, category_id, member_id,
		frequency, day_of_month, next_due_on, remind_days_before, created_by)
		VALUES ($1, 'Hech kim', 'expense', 'UZS', $2, $3, 'monthly', 20, '2026-11-20', 0, $3) RETURNING id`, f.hh, f.foodCat, viewer)
	clk := &clock{t: utc("2026-11-20T04:00:00Z")}
	s := &notify.Scheduler{Store: st, Now: clk.now}
	if _, err := s.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	got := recipients(f.notes(notify.KindRecurringDue))
	k := func(rule int64) string { return "recurring_due:" + id(rule) + ":2026-11-20:due" }
	if len(got[k(toViewer)]) != 1 || !got[k(toViewer)][f.ownerUser] {
		t.Fatalf("viewer's rule: %+v", got)
	}
	if len(got[k(toProxy)]) != 1 || !got[k(toProxy)][proxyUser] {
		t.Fatalf("proxy's rule: %+v", got)
	}
	if got[k(nobody)] != nil {
		t.Fatalf("a viewer's rule created by a viewer: %+v", got)
	}
	// The proxy became a viewer before delivery: dropped.
	exec(t, st, "UPDATE memberships SET role = 'viewer' WHERE id = $1", proxy)
	fk := &fake{}
	s.Notifier = fk
	for range 2 {
		if _, _, err := s.Deliver(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range fk.got {
		if g.UserID == proxyUser {
			t.Fatalf("sent to a viewer: %s", g.Payload)
		}
	}
	if len(fk.got) != 1 || fk.got[0].UserID != f.ownerUser {
		t.Fatalf("delivered: %+v", fk.got)
	}
}
