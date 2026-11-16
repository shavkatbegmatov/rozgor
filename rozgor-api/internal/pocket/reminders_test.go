package pocket_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/pocket"
)

// capture is a Notifier that records what it is given.
type capture struct {
	mu  sync.Mutex
	got []notify.Notification
}

func (c *capture) Enabled() bool { return true }

func (c *capture) Notify(_ context.Context, n notify.Notification) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = append(c.got, n)
	return nil
}

func (c *capture) take() []notify.Notification {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := c.got
	c.got = nil
	return out
}

// tashkent is the instant of a local wall-clock time in Asia/Tashkent (UTC+5).
func tashkent(s string) time.Time {
	t, err := time.Parse("2006-01-02 15:04", s)
	if err != nil {
		panic(err)
	}
	return t.Add(-5 * time.Hour)
}

type sched struct {
	*notify.Scheduler
	f   *fx
	out *capture
	now time.Time
}

func newSched(f *fx) *sched {
	s := &sched{f: f, out: &capture{}}
	s.Scheduler = &notify.Scheduler{Store: f.st, Notifier: s.out, Now: func() time.Time { return s.now }}
	return s
}

// at runs the scheduler at local time when: enqueue, then deliver; it returns
// the pocket money notifications delivered.
func (s *sched) at(when string) []notify.Notification {
	s.f.t.Helper()
	s.now = tashkent(when)
	if _, err := s.EnqueueReminders(context.Background()); err != nil {
		s.f.t.Fatal(err)
	}
	for range 3 {
		if _, _, err := s.Deliver(context.Background()); err != nil {
			s.f.t.Fatal(err)
		}
	}
	return s.mine()
}

// mine takes the delivered pocket money notifications of the fixture's
// household (the package database is shared by the tests).
func (s *sched) mine() []notify.Notification {
	var out []notify.Notification
	for _, n := range s.out.take() {
		if n.HouseholdID == s.f.hh && (n.Kind == notify.KindPocketDue || n.Kind == notify.KindPocketMoney) {
			out = append(out, n)
		}
	}
	return out
}

func duePayload(t *testing.T, n notify.Notification) notify.PocketDuePayload {
	t.Helper()
	var p notify.PocketDuePayload
	if err := json.Unmarshal(n.Payload, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestPocketOccurrences(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Tashkent")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		due, now string
		want     []string // stage@local time
	}{
		{"2026-11-18", "2026-11-18 08:59", nil},
		{"2026-11-18", "2026-11-18 09:00", []string{"due@2026-11-18 09:00"}},
		{"2026-11-18", "2026-11-19 08:59", []string{"due@2026-11-18 09:00"}},
		{"2026-11-18", "2026-11-19 09:01", nil},
		{"2026-11-18", "2026-11-20 09:00", []string{"overdue@2026-11-20 09:00"}},
		// Across the end of a month: February of a common and of a leap year.
		{"2027-02-28", "2027-03-02 09:30", []string{"overdue@2027-03-02 09:00"}},
		{"2028-02-28", "2028-03-01 09:30", []string{"overdue@2028-03-01 09:00"}},
		{"2026-12-28", "2026-12-30 10:00", []string{"overdue@2026-12-30 09:00"}},
	} {
		var got []string
		for _, o := range notify.PocketOccurrences(day(c.due), loc, tashkent(c.now), 24*time.Hour) {
			got = append(got, o.Stage+"@"+o.At.In(loc).Format("2006-01-02 15:04"))
			if o.Kind != notify.KindPocketDue || o.Date.Format(time.DateOnly) != c.due {
				t.Errorf("%s: %+v", c.due, o)
			}
		}
		if len(got) != len(c.want) || (len(got) > 0 && got[0] != c.want[0]) {
			t.Errorf("due %s at %s: %v, want %v", c.due, c.now, got, c.want)
		}
	}
}

func TestRemindersWeekly(t *testing.T) {
	f := newFx(t)
	s := newSched(f)
	r := f.create(f.weekly(3)) // Wednesday 18 November, by the owner

	if got := s.at("2026-11-18 08:59"); len(got) != 0 {
		t.Fatalf("before 09:00: %v", got)
	}
	got := s.at("2026-11-18 09:00")
	if len(got) != 1 || got[0].UserID != f.user["owner"] || got[0].Kind != notify.KindPocketDue {
		t.Fatalf("due: %+v", got)
	}
	p := duePayload(t, got[0])
	if p.RuleID != r.ID || p.Stage != notify.StageDue || p.DueOn != "2026-11-18" || p.AmountMinor != 5_000_000 ||
		p.AccountID != f.card || p.ToAccountID != f.kidCash || p.ChildMemberID != f.member["child"] {
		t.Fatalf("payload: %+v", p)
	}
	// Again the same day: nothing new.
	if got := s.at("2026-11-18 15:00"); len(got) != 0 {
		t.Fatalf("repeated: %v", got)
	}
	// Two days later, still unpaid: one overdue reminder.
	got = s.at("2026-11-20 09:05")
	if len(got) != 1 || duePayload(t, got[0]).Stage != notify.StageOverdue {
		t.Fatalf("overdue: %+v", got)
	}

	// Paid: the next week's reminder comes on its day; nothing about the old date.
	f.pay(r.ID, "2026-11-18")
	child := s.at("2026-11-20 10:00")
	if len(child) != 1 || child[0].Kind != notify.KindPocketMoney || child[0].UserID != f.user["child"] {
		t.Fatalf("child notice: %+v", child)
	}
	if got := s.at("2026-11-24 09:00"); len(got) != 0 {
		t.Fatalf("before the next date: %v", got)
	}
	if got := s.at("2026-11-25 09:00"); len(got) != 1 || duePayload(t, got[0]).DueOn != "2026-11-25" {
		t.Fatalf("next week: %+v", got)
	}

	// A queued reminder of a date that is paid meanwhile is dropped.
	s.now = tashkent("2026-12-02 09:00")
	if _, err := s.EnqueueReminders(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.pay(r.ID, "2026-11-25")
	f.pay(r.ID, "2026-12-02")
	for range 3 {
		if _, _, err := s.Deliver(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range s.mine() {
		if n.Kind == notify.KindPocketDue {
			t.Fatalf("a reminder of a paid date was sent: %s", n.Payload)
		}
	}
}

func TestRemindersRecipientsAndStops(t *testing.T) {
	f := newFx(t)
	s := newSched(f)
	o := f.user["owner"]
	// Created by the adult: the adult is reminded.
	byAdult, err := f.svc.Create(f.ctx, f.user["adult"], f.hh, f.weekly(3))
	if err != nil {
		t.Fatal(err)
	}
	got := s.at("2026-11-18 09:00")
	if len(got) != 1 || got[0].UserID != f.user["adult"] {
		t.Fatalf("adult's rule: %+v", got)
	}
	// The adult became a viewer: the owners are reminded instead, and the
	// adult's queued reminder is not sent any more.
	exec(t, f.st, "UPDATE memberships SET role = 'viewer' WHERE id = $1", f.member["adult"])
	s.now = tashkent("2026-11-20 09:00")
	if _, err := s.EnqueueReminders(context.Background()); err != nil {
		t.Fatal(err)
	}
	got = s.at("2026-11-20 09:00")
	if len(got) != 1 || got[0].UserID != o || duePayload(t, got[0]).Stage != notify.StageOverdue {
		t.Fatalf("after the creator's demotion: %+v", got)
	}
	_ = byAdult

	// Paused, archived and ended rules, and a wallet that is not a child's any
	// more, are not reminded of; a virtual child's rule is (the parents pay it).
	f.now = time.Date(2026, 11, 23, 5, 0, 0, 0, time.UTC) // Monday 23 November
	paused := f.create(f.weekly(3))
	archived := f.create(f.weekly(3))
	ended := f.create(func() pocket.Input { in := f.weekly(3); in.EndsOn = opt(*date("2026-11-24")); return in }())
	if !ended.Ended {
		t.Fatalf("not ended: %+v", ended)
	}
	kidCard := f.account(ledgerCard("Bola kartasi", f.member["child"]))
	given := f.create(pocket.Input{AccountID: &f.card, ToAccountID: &kidCard, AmountMinor: ptr(int64(1)), Frequency: ptr("weekly"), Weekday: opt(int32(3))})
	virtual := f.create(pocket.Input{AccountID: &f.cash, ToAccountID: &f.virtualCash, AmountMinor: ptr(int64(100)), Frequency: ptr("weekly"), Weekday: opt(int32(3))})
	for id, in := range map[int64]pocket.Input{paused.ID: {Paused: ptr(true)}, archived.ID: {Archived: ptr(true)}} {
		if _, err := f.svc.Update(f.ctx, o, f.hh, id, in); err != nil {
			t.Fatal(err)
		}
	}
	exec(t, f.st, "UPDATE accounts SET owner_member_id = $1 WHERE id = $2", f.member["owner"], kidCard)
	// Rules that cannot be paid: the source became a child's wallet, or was archived.
	proxyCard := f.account(ledgerCard("Proksi kartasi", f.member["proxy"]))
	childSource := f.create(pocket.Input{AccountID: &proxyCard, ToAccountID: &f.kidCash, AmountMinor: ptr(int64(1)), Frequency: ptr("weekly"), Weekday: opt(int32(3))})
	exec(t, f.st, "UPDATE memberships SET role = 'child' WHERE id = $1", f.member["proxy"])
	spare := f.account(ledgerCard("Zaxira", f.member["owner"]))
	archivedSource := f.create(pocket.Input{AccountID: &spare, ToAccountID: &f.kidCash, AmountMinor: ptr(int64(1)), Frequency: ptr("weekly"), Weekday: opt(int32(3))})
	exec(t, f.st, "UPDATE accounts SET archived_at = now() WHERE id = $1", spare)
	got = s.at("2026-11-25 09:00")
	rules := map[int64]bool{}
	for _, n := range got {
		rules[duePayload(t, n).RuleID] = true
	}
	if !rules[virtual.ID] || len(rules) != 1 {
		t.Fatalf("reminded rules %v (virtual %d; paused %d, archived %d, ended %d, given away %d, child source %d, archived source %d)",
			rules, virtual.ID, paused.ID, archived.ID, ended.ID, given.ID, childSource.ID, archivedSource.ID)
	}
	// A reminder queued while a rule could be paid is not sent once it cannot.
	exec(t, f.st, "UPDATE memberships SET role = 'proxy' WHERE id = $1", f.member["proxy"])
	s.now = tashkent("2026-11-27 09:00") // the overdue stage of 25 November
	if _, err := s.EnqueueReminders(context.Background()); err != nil {
		t.Fatal(err)
	}
	exec(t, f.st, "UPDATE memberships SET role = 'child' WHERE id = $1", f.member["proxy"])
	for _, n := range s.at("2026-11-27 09:00") {
		if p := duePayload(t, n); p.RuleID == childSource.ID {
			t.Fatalf("reminder of a rule that cannot be paid was sent: %+v", p)
		}
	}
}

func TestRemindersMonthly(t *testing.T) {
	f := newFx(t)
	s := newSched(f)
	f.now = time.Date(2027, 2, 1, 5, 0, 0, 0, time.UTC)
	r := f.create(f.monthly(28))
	if r.NextDueOn != "2027-02-28" {
		t.Fatalf("first due: %+v", r)
	}
	if got := s.at("2027-02-27 09:00"); len(got) != 0 {
		t.Fatalf("the day before: %v", got)
	}
	if got := s.at("2027-02-28 09:00"); len(got) != 1 || duePayload(t, got[0]).DueOn != "2027-02-28" {
		t.Fatalf("on 28 February: %+v", got)
	}
	if got := s.at("2027-03-02 09:00"); len(got) != 1 || duePayload(t, got[0]).Stage != notify.StageOverdue {
		t.Fatalf("overdue on 2 March: %+v", got)
	}
	f.now = time.Date(2027, 3, 2, 5, 0, 0, 0, time.UTC)
	if p := f.pay(r.ID, "2027-02-28"); p.Rule.NextDueOn != "2027-03-28" {
		t.Fatalf("after paying February: %+v", p.Rule)
	}
	s.at("2027-03-02 10:00") // the child's notice
	if got := s.at("2027-03-28 09:00"); len(got) != 1 || duePayload(t, got[0]).DueOn != "2027-03-28" {
		t.Fatalf("March: %+v", got)
	}
}
