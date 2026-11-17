package circle

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
)

// gapStart is the first day of the month after now's month (Tashkent): a
// monthly gap's day 1, always in the future of now.
func gapStart(now time.Time) time.Time {
	y, m, _ := now.In(location(GapZone)).Date()
	return time.Date(y, m+1, 1, 0, 0, 0, 0, time.UTC)
}

// at10 is 10:00 Tashkent time on the civil date d.
func at10(d time.Time) time.Time {
	y, m, dd := d.Date()
	return time.Date(y, m, dd, 10, 0, 0, 0, location(GapZone))
}

// clock is a settable Service.Now.
type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func (f *fam) gap(circleID int64, by string, contribution int64, start time.Time, queue ...string) GapDetail {
	f.t.Helper()
	q := make([]int64, len(queue))
	for i, l := range queue {
		q[i] = f.hh[l]
	}
	g, err := f.svc.CreateGap(context.Background(), f.owner[by], circleID, GapCreate{
		Title: "Oylik gap", HouseholdID: f.hh[by], Currency: "UZS", ContributionMinor: contribution,
		StartsOn: start, Queue: q,
	})
	if err != nil {
		f.t.Fatalf("create gap: %v", err)
	}
	return g
}

// pay records from's payment of round to the recipient the gap shows now.
func (f *fam) pay(circleID, gapID int64, user int64, from string, round int) (Entry, bool) {
	f.t.Helper()
	to := f.getGap(circleID, gapID, user).Rounds[round-1].RecipientHouseholdID
	e, created, err := f.svc.PayRound(context.Background(), user, circleID, gapID,
		GapPay{Round: round, FromHouseholdID: f.hh[from], ToHouseholdID: to})
	if err != nil {
		f.t.Fatalf("%s pays round %d: %v", from, round, err)
	}
	return e, created
}

func (f *fam) decide(circleID, gapID int64, user int64, e Entry, accept bool) {
	f.t.Helper()
	v := e.UpdatedAt
	if _, err := f.svc.ConfirmEntry(context.Background(), user, circleID, gapID, e.ID, Decision{Accept: accept, Version: &v}); err != nil {
		f.t.Fatalf("decide entry %d: %v", e.ID, err)
	}
}

func (f *fam) getGap(circleID, gapID int64, user int64) GapDetail {
	f.t.Helper()
	g, err := f.svc.GetGap(context.Background(), user, circleID, gapID)
	if err != nil {
		f.t.Fatalf("get gap: %v", err)
	}
	return g
}

func paymentOf(t *testing.T, r Round, household int64) Payment {
	t.Helper()
	for _, p := range r.Payments {
		if p.HouseholdID == household {
			return p
		}
	}
	t.Fatalf("household %d does not pay round %d", household, r.Round)
	return Payment{}
}

func kindsOf(ns []noticeRow) map[string]int {
	out := map[string]int{}
	for _, n := range ns {
		out[n.kind]++
	}
	return out
}

func TestGapRotation(t *testing.T) {
	f := newFam(t, "A", "B", "C")
	ctx := context.Background()
	st := f.st
	adultB := newUser(t, st, "B katta")
	addMember(t, st, f.hh["B"], adultB, "adult", "B katta")
	id := f.circle("A", "B", "C")
	start := gapStart(time.Now())
	clk := &clock{t: at10(start.AddDate(0, 0, -5))}
	f.svc.Now = clk.now

	g := f.gap(id, "A", 100_000, start, "B", "A", "C")
	if g.Participants != 3 || g.PotMinor != 200_000 || len(g.Rounds) != 3 || g.Period != PeriodMonthly || g.RemindDaysBefore != DefaultRemindDays {
		t.Fatalf("gap %+v", g.Gap)
	}
	for i, want := range []string{"B", "A", "C"} {
		r := g.Rounds[i]
		if r.RecipientHouseholdID != f.hh[want] || !r.DueOn.Equal(start.AddDate(0, i, 0)) || r.Payers != 2 ||
			r.ExpectedMinor != 200_000 || r.Locked || len(r.Payments) != 2 {
			t.Fatalf("round %d: %+v", i+1, r)
		}
	}
	if g.CurrentRound == nil || *g.CurrentRound != 1 || g.Rounds[0].State != RoundCurrent || g.Rounds[1].State != RoundUpcoming {
		t.Fatalf("current %v, states %s %s", g.CurrentRound, g.Rounds[0].State, g.Rounds[1].State)
	}
	if p := paymentOf(t, g.Rounds[0], f.hh["A"]); p.Status != PaymentNone || !p.CanPay {
		t.Fatalf("A's round 1 for A: %+v", p)
	}
	if p := paymentOf(t, g.Rounds[0], f.hh["C"]); p.CanPay {
		t.Fatalf("A's owner may pay for C: %+v", p)
	}

	// The gap is a pot, but not one of the pot list; its detail settles nothing.
	pots, err := f.svc.ListPots(ctx, f.owner["A"], id, "all")
	if err != nil || len(pots) != 0 {
		t.Fatalf("pots %+v, %v", pots, err)
	}
	pd, err := f.svc.GetPot(ctx, f.owner["A"], id, g.ID)
	if err != nil || pd.Kind != KindGap || len(pd.Settlements) != 0 {
		t.Fatalf("gap as a pot: %+v, %v", pd, err)
	}

	// Round 1 (recipient B): A and C pay; a second press returns A's payment.
	before := len(notices(t, f, id))
	eA, created := f.pay(id, g.ID, f.owner["A"], "A", 1)
	if !created || eA.AmountMinor != 100_000 || eA.ToHouseholdID == nil || *eA.ToHouseholdID != f.hh["B"] || eA.ConfirmStatus != StatusPending {
		t.Fatalf("A's payment %+v", eA)
	}
	if again, created := f.pay(id, g.ID, f.owner["A"], "A", 1); created || again.ID != eA.ID {
		t.Fatalf("second payment %+v (created %v)", again, created)
	}
	ns := notices(t, f, id)[before:]
	if k := kindsOf(ns); len(ns) != 2 || k[notify.KindCircleTransferRequest] != 2 {
		t.Fatalf("a gap payment asks the recipient only: %+v", ns)
	}
	for _, n := range ns {
		privatePayload(t, n)
		if n.household != f.hh["B"] {
			t.Fatalf("request to %+v", n)
		}
	}
	eC, _ := f.pay(id, g.ID, f.owner["C"], "C", 1)

	_, _, err = f.svc.PayRound(ctx, f.owner["B"], id, g.ID, GapPay{Round: 1, FromHouseholdID: f.hh["B"], ToHouseholdID: f.hh["B"]})
	wantField(t, "the recipient pays", err, "fromHouseholdId", ReasonRecipient)
	_, _, err = f.svc.PayRound(ctx, f.owner["A"], id, g.ID, GapPay{Round: 4, FromHouseholdID: f.hh["A"], ToHouseholdID: f.hh["B"]})
	wantField(t, "round 4", err, "round", access.ReasonOutOfRange)
	_, _, err = f.svc.PayRound(ctx, f.owner["B"], id, g.ID, GapPay{Round: 2, FromHouseholdID: f.hh["A"], ToHouseholdID: f.hh["A"]})
	wantErr(t, "B pays for A", err, access.ErrForbidden)
	_, _, err = f.svc.PayRound(ctx, f.owner["A"], id, g.ID, GapPay{Round: 3, FromHouseholdID: f.hh["A"]})
	wantField(t, "no recipient named", err, "toHouseholdId", "required")
	_, _, err = f.svc.PayRound(ctx, f.owner["A"], id, g.ID, GapPay{Round: 3, FromHouseholdID: f.hh["A"], ToHouseholdID: f.hh["B"]})
	wantReason(t, "another recipient", err, ConflictRecipientChanged)
	_, _, err = f.svc.CreateEntry(ctx, f.owner["A"], id, g.ID, EntryCreate{Kind: KindExpense, FromHouseholdID: f.hh["A"], AmountMinor: 5})
	wantReason(t, "an expense in a gap", err, ConflictGap)
	_, err = f.svc.UpdatePot(ctx, f.owner["A"], id, g.ID, PotPatch{Title: ptr("Boshqa")})
	wantReason(t, "the gap through UpdatePot", err, ConflictGap)
	_, err = f.svc.UpdateEntry(ctx, f.owner["A"], id, g.ID, eA.ID, EntryPatch{AmountMinor: ptr(int64(1))})
	wantField(t, "a gap payment's amount", err, "amountMinor", access.ReasonNotAllowed)
	_, err = f.svc.UpdateEntry(ctx, f.owner["A"], id, g.ID, eA.ID, EntryPatch{ToHouseholdID: ptr(f.hh["C"])})
	wantField(t, "a gap payment's recipient", err, "toHouseholdId", access.ReasonNotAllowed)
	_, err = f.svc.ConfirmEntry(ctx, f.owner["B"], id, g.ID, eA.ID, Decision{Accept: true,
		Record: &Record{AccountID: cashOf(t, st, f.hh["B"]), CategoryID: categoryOf(t, st, f.hh["B"], "salary")}})
	wantField(t, "a gap's pot as an income", err, "record", access.ReasonNotAllowed)
	_, err = f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Closed: ptr(true)})
	wantReason(t, "closing a gap in the middle", err, ConflictUnfinished)
	if e, err := f.svc.UpdateEntry(ctx, f.owner["A"], id, g.ID, eA.ID, EntryPatch{Note: ptr("naqd")}); err != nil || e.Note != "naqd" ||
		e.ConfirmStatus != StatusPending {
		t.Fatalf("note edit: %+v, %v", e, err)
	} else {
		eA = e
	}

	// B confirms both (owner, then adult): the second completes the round and
	// both of B's people hear of it, once.
	f.decide(id, g.ID, f.owner["B"], eA, true)
	if r := f.getGap(id, g.ID, f.owner["B"]).Rounds[0]; r.State != RoundCurrent || r.ConfirmedCount != 1 || r.PendingCount != 1 ||
		!paymentOf(t, r, f.hh["C"]).CanConfirm || !r.Locked {
		t.Fatalf("after one confirmation: %+v", r)
	}
	if k := kindsOf(notices(t, f, id)); k[notify.KindCircleGapPaid] != 0 {
		t.Fatalf("round paid too early: %v", k)
	}
	f.decide(id, g.ID, adultB, eC, true)
	g = f.getGap(id, g.ID, f.owner["A"])
	if r := g.Rounds[0]; r.State != RoundPaid || r.ConfirmedCount != 2 || r.ConfirmedMinor != 200_000 || g.PaidRounds != 1 {
		t.Fatalf("round 1 paid: %+v", r)
	}
	var paid []noticeRow
	for _, n := range notices(t, f, id) {
		if n.kind == notify.KindCircleGapPaid {
			paid = append(paid, n)
		}
	}
	if len(paid) != 2 {
		t.Fatalf("round paid notices: %+v", paid)
	}
	for _, n := range paid {
		privatePayload(t, n)
		var pl notify.CircleGapPaidPayload
		_ = json.Unmarshal([]byte(n.payload), &pl)
		if n.household != f.hh["B"] || (n.user != f.owner["B"] && n.user != adultB) || pl.Round != 1 || pl.Rounds != 3 ||
			pl.TotalMinor != 200_000 || pl.Payers != 2 || pl.RecipientLabel != "Oila B" {
			t.Fatalf("paid notice %+v %+v", n, pl)
		}
	}

	// Round 2 (recipient A), a month on: A rejects C's payment, C pays again.
	clk.t = at10(start.AddDate(0, 1, -2))
	g = f.getGap(id, g.ID, f.owner["C"])
	if *g.CurrentRound != 2 || g.Rounds[0].State != RoundPaid || g.Rounds[1].State != RoundCurrent {
		t.Fatalf("a month on: current %d, %s %s", *g.CurrentRound, g.Rounds[0].State, g.Rounds[1].State)
	}
	b2, _ := f.pay(id, g.ID, adultB, "B", 2)
	c2, _ := f.pay(id, g.ID, f.owner["C"], "C", 2)
	f.decide(id, g.ID, f.owner["A"], c2, false)
	if p := paymentOf(t, f.getGap(id, g.ID, f.owner["C"]).Rounds[1], f.hh["C"]); p.Status != StatusRejected || !p.CanPay {
		t.Fatalf("C's rejected payment: %+v", p)
	}
	c2b, created := f.pay(id, g.ID, f.owner["C"], "C", 2)
	if !created || c2b.ID == c2.ID {
		t.Fatalf("paid again: %+v", c2b)
	}
	_, err = f.svc.UpdateEntry(ctx, f.owner["C"], id, g.ID, c2.ID, EntryPatch{Note: ptr("qayta")})
	wantReason(t, "asking the rejected one again", err, ConflictAlreadyPaid)
	f.decide(id, g.ID, f.owner["A"], b2, true)
	f.decide(id, g.ID, f.owner["A"], c2b, true)

	// Round 3 (recipient C): done, the positions are back to zero.
	clk.t = at10(start.AddDate(0, 2, 0))
	a3, _ := f.pay(id, g.ID, f.owner["A"], "A", 3)
	b3, _ := f.pay(id, g.ID, f.owner["B"], "B", 3)
	f.decide(id, g.ID, f.owner["C"], a3, true)
	f.decide(id, g.ID, f.owner["C"], b3, true)
	g = f.getGap(id, g.ID, f.owner["A"])
	if !g.Finished || g.PaidRounds != 3 || g.Closed {
		t.Fatalf("finished? %+v", g.Gap)
	}
	for _, l := range []string{"A", "B", "C"} {
		if n := f.net(id, g.ID, l); n != 0 {
			t.Fatalf("%s's position after the gap: %d", l, n)
		}
	}

	// Closing: no more payments; reopening works while everyone is still in.
	if g, err := f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Closed: ptr(true)}); err != nil || !g.Closed {
		t.Fatalf("close: %+v, %v", g.Gap, err)
	}
	_, _, err = f.svc.PayRound(ctx, f.owner["A"], id, g.ID, GapPay{Round: 1, FromHouseholdID: f.hh["A"], ToHouseholdID: f.hh["B"]})
	wantErr(t, "paying a closed gap", err, access.ErrArchived)
	_, err = f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Title: ptr("x")})
	wantErr(t, "editing a closed gap", err, access.ErrArchived)
	if g, err := f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Closed: ptr(false)}); err != nil || g.Closed {
		t.Fatalf("reopen: %+v, %v", g.Gap, err)
	}

	// The round-paid notices go out (still current at delivery).
	rec := &recorder{circle: id}
	later := clk.t.Add(time.Minute) // the notices were queued at the service's clock
	sched := &notify.Scheduler{Store: st, Notifier: rec, Retention: 10000 * time.Hour, Batch: 1000,
		Now: func() time.Time { return later }}
	if _, _, err := sched.Deliver(ctx); err != nil {
		t.Fatal(err)
	}
	sent := map[string]int{}
	for _, n := range rec.sent {
		sent[n.Kind]++
	}
	// Round 1 → B's owner and adult, round 2 → A's owner, round 3 → C's owner.
	if sent[notify.KindCircleGapPaid] != 4 {
		t.Fatalf("delivered %v", sent)
	}
}

func TestGapQueue(t *testing.T) {
	f := newFam(t, "A", "B", "C")
	ctx := context.Background()
	id := f.circle("A", "B", "C")
	start := gapStart(time.Now())
	clk := &clock{t: at10(start.AddDate(0, 0, -3))}
	f.svc.Now = clk.now
	g := f.gap(id, "A", 1000, start, "A", "B", "C")
	queue := func(ls ...string) *[]int64 {
		q := make([]int64, len(ls))
		for i, l := range ls {
			q[i] = f.hh[l]
		}
		return &q
	}
	recipients := func(g GapDetail) string {
		var b strings.Builder
		for _, r := range g.Rounds {
			for l, h := range f.hh {
				if h == r.RecipientHouseholdID {
					b.WriteString(l)
				}
			}
		}
		return b.String()
	}

	// Nothing is locked yet: rounds 1 and 2 swap.
	g, err := f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Queue: queue("B", "A", "C")})
	if err != nil || recipients(g) != "BAC" {
		t.Fatalf("swap: %s, %v", recipients(g), err)
	}
	// B is not the opener nor the admin.
	_, err = f.svc.UpdateGap(ctx, f.owner["B"], id, g.ID, GapPatch{Queue: queue("A", "B", "C")})
	wantErr(t, "B reorders", err, access.ErrForbidden)

	// A payment locks round 1: only the later rounds move.
	f.pay(id, g.ID, f.owner["A"], "A", 1)
	_, err = f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Queue: queue("C", "A", "B")})
	wantField(t, "moving a paid round", err, "queue", ReasonLocked)
	if g, err = f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Queue: queue("B", "C", "A")}); err != nil || recipients(g) != "BCA" {
		t.Fatalf("future swap: %s, %v", recipients(g), err)
	}
	if !g.Rounds[0].Locked || g.Rounds[1].Locked || !g.Rounds[1].DueOn.Equal(start.AddDate(0, 1, 0)) {
		t.Fatalf("rounds after the swap: %+v", g.Rounds)
	}

	// Round 2's due date comes: it is locked by date.
	clk.t = at10(start.AddDate(0, 1, 0))
	_, err = f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Queue: queue("B", "A", "C")})
	wantField(t, "moving a due round", err, "queue", ReasonLocked)

	// The same households, each once.
	other := []int64{f.hh["B"], f.hh["C"], 1 << 40}
	_, err = f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Queue: &other})
	wantField(t, "another household", err, "queue", ReasonNotMember)
	_, err = f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Queue: queue("B", "C")})
	wantField(t, "a shorter queue", err, "queue", ReasonNotMember)
	_, err = f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Queue: queue("B", "B", "A")})
	wantField(t, "a duplicate", err, "queue", ReasonDuplicate)

	// Settings that may change.
	g, err = f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Title: ptr("Yangi nom"), RemindDaysBefore: ptr(0)})
	if err != nil || g.Title != "Yangi nom" || g.RemindDaysBefore != 0 {
		t.Fatalf("settings: %+v, %v", g.Gap, err)
	}
	_, err = f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{RemindDaysBefore: ptr(15)})
	wantField(t, "remind 15", err, "remindDaysBefore", access.ReasonOutOfRange)
}

func TestGapValidation(t *testing.T) {
	f := newFam(t, "A", "B", "O")
	ctx := context.Background()
	id := f.circle("A", "B")
	f.circle("O")
	start := gapStart(time.Now())
	mk := func(in GapCreate) error {
		if in.Title == "" {
			in.Title = "Gap"
		}
		in.HouseholdID = f.hh["A"]
		if in.Queue == nil {
			in.Queue = []int64{f.hh["A"], f.hh["B"]}
		}
		if in.ContributionMinor == 0 {
			in.ContributionMinor = 1000
		}
		if in.StartsOn.IsZero() {
			in.StartsOn = start
		}
		_, err := f.svc.CreateGap(ctx, f.owner["A"], id, in)
		return err
	}
	day29 := time.Date(start.Year(), 1, 29, 0, 0, 0, 0, time.UTC)
	wantField(t, "monthly on the 29th", mk(GapCreate{StartsOn: day29}), "startsOn", ReasonDayAfter28)
	if err := mk(GapCreate{StartsOn: day29, Period: PeriodWeekly}); err != nil {
		t.Fatalf("weekly on the 29th: %v", err)
	}
	wantField(t, "period", mk(GapCreate{Period: "daily"}), "period", "invalid")
	wantField(t, "one household", mk(GapCreate{Queue: []int64{f.hh["A"]}}), "queue", access.ReasonOutOfRange)
	wantField(t, "twice", mk(GapCreate{Queue: []int64{f.hh["A"], f.hh["A"]}}), "queue", ReasonDuplicate)
	wantErr(t, "an outsider in the queue", mk(GapCreate{Queue: []int64{f.hh["A"], f.hh["O"]}}), access.ErrNotFound)
	wantField(t, "too much in all", mk(GapCreate{ContributionMinor: MaxPotSum/2 + 1}), "contributionMinor", access.ReasonOutOfRange)
	wantField(t, "remind", mk(GapCreate{RemindDaysBefore: ptr(-1)}), "remindDaysBefore", access.ReasonOutOfRange)
	wantField(t, "weekly, a week ahead", mk(GapCreate{Period: PeriodWeekly, RemindDaysBefore: ptr(7)}), "remindDaysBefore",
		access.ReasonOutOfRange)

	// Weekly rounds are 7 days apart.
	g, err := f.svc.CreateGap(ctx, f.owner["A"], id, GapCreate{Title: "Haftalik", HouseholdID: f.hh["A"], ContributionMinor: 500,
		Period: PeriodWeekly, StartsOn: start, Queue: []int64{f.hh["B"], f.hh["A"]}})
	if err != nil || !g.Rounds[1].DueOn.Equal(start.AddDate(0, 0, 7)) || g.Currency != "UZS" {
		t.Fatalf("weekly: %+v, %v", g.Rounds, err)
	}
	if list, err := f.svc.ListGaps(ctx, f.owner["B"], id, ""); err != nil || len(list) != 2 {
		t.Fatalf("list: %d, %v", len(list), err)
	}
	if g, err = f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{RemindDaysBefore: ptr(6)}); err != nil || g.RemindDaysBefore != 6 {
		t.Fatalf("weekly remind 6: %v", err)
	}
	_, err = f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{RemindDaysBefore: ptr(7)})
	wantField(t, "weekly remind 7", err, "remindDaysBefore", access.ReasonOutOfRange)
}

func TestGapReminders(t *testing.T) {
	f := newFam(t, "A", "B")
	ctx := context.Background()
	st := f.st
	adultA, viewerA := newUser(t, st, "A katta"), newUser(t, st, "A koʻruvchi")
	addMember(t, st, f.hh["A"], adultA, "adult", "A katta")
	addMember(t, st, f.hh["A"], viewerA, "viewer", "A koʻruvchi")
	id := f.circle("A", "B")
	start := gapStart(time.Now())
	clk := &clock{t: at10(start.AddDate(0, 0, -10))}
	f.svc.Now = clk.now
	g := f.gap(id, "A", 50_000, start, "A", "B") // round 1 → A (B pays), round 2 → B (A pays)

	sched := &notify.Scheduler{Store: st}
	run := func(at time.Time) {
		t.Helper()
		sched.Now = func() time.Time { return at }
		if _, err := sched.EnqueueReminders(ctx); err != nil {
			t.Fatal(err)
		}
	}
	gapNotices := func() []noticeRow {
		var out []noticeRow
		for _, n := range notices(t, f, id) {
			if n.kind == notify.KindCircleGapDue {
				out = append(out, n)
			}
		}
		return out
	}
	deliver := func(at time.Time) []notify.Notification {
		t.Helper()
		rec := &recorder{circle: id}
		d := &notify.Scheduler{Store: st, Notifier: rec, Now: func() time.Time { return at }, Retention: 10000 * time.Hour, Batch: 1000}
		if _, _, err := d.Deliver(ctx); err != nil {
			t.Fatal(err)
		}
		return rec.sent
	}

	run(at10(start.AddDate(0, 0, -4))) // before the lead time: nothing
	if ns := gapNotices(); len(ns) != 0 {
		t.Fatalf("too early: %+v", ns)
	}
	run(at10(start.AddDate(0, 0, -3))) // 3 days before round 1: B's owner
	run(at10(start.AddDate(0, 0, -3)).Add(time.Hour))
	ns := gapNotices()
	if len(ns) != 1 || ns[0].household != f.hh["B"] || ns[0].user != f.owner["B"] {
		t.Fatalf("round 1, before: %+v", ns)
	}
	privatePayload(t, ns[0])
	var pl notify.CircleGapDuePayload
	_ = json.Unmarshal([]byte(ns[0].payload), &pl)
	if pl.Stage != notify.StageBefore || pl.Round != 1 || pl.Rounds != 2 || pl.AmountMinor != 50_000 || pl.ToLabel != "Oila A" ||
		pl.Label != "Oila B" || pl.DueOn != start.Format(time.DateOnly) || pl.PotID != g.ID {
		t.Fatalf("payload %+v", pl)
	}
	if sent := deliver(at10(start.AddDate(0, 0, -3)).Add(time.Minute)); len(sent) != 1 || sent[0].Kind != notify.KindCircleGapDue {
		t.Fatalf("delivered %+v", sent)
	}

	// B pays before the day: no reminder on the day.
	clk.t = at10(start.AddDate(0, 0, -1))
	b1, _ := f.pay(id, g.ID, f.owner["B"], "B", 1)
	run(at10(start))
	if n := len(gapNotices()); n != 1 {
		t.Fatalf("a paid household reminded on the day: %d", n)
	}

	// Round 2 (recipient B): A's owner and adult (not the viewer), before and
	// on the day.
	due2 := start.AddDate(0, 1, 0)
	run(at10(due2.AddDate(0, 0, -3)))
	run(at10(due2))
	ns = gapNotices()[1:]
	users := map[int64]int{}
	for _, n := range ns {
		privatePayload(t, n)
		users[n.user]++
	}
	if len(ns) != 4 || users[f.owner["A"]] != 2 || users[adultA] != 2 {
		t.Fatalf("round 2 reminders: %+v", ns)
	}
	// A pays meanwhile: the queued reminders are dropped at delivery.
	clk.t = at10(due2)
	a2, _ := f.pay(id, g.ID, adultA, "A", 2)
	for _, n := range deliver(at10(due2).Add(time.Minute)) {
		if n.Kind == notify.KindCircleGapDue {
			t.Fatalf("a reminder of a paid round was sent: %s", n.Payload)
		}
	}

	// A closed (finished) gap reminds nobody.
	f.decide(id, g.ID, f.owner["A"], b1, true)
	f.decide(id, g.ID, f.owner["B"], a2, true)
	if _, err := f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Closed: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	before := len(gapNotices())
	run(at10(start.AddDate(0, 2, 0)))
	if n := len(gapNotices()); n != before {
		t.Fatalf("closed gap reminded: %d → %d", before, n)
	}
}

func TestGapPrivacyAndRoles(t *testing.T) {
	f := newFam(t, "A", "B", "O")
	ctx := context.Background()
	st := f.st
	id := f.circle("A", "B")
	f.circle("O")
	start := gapStart(time.Now())
	f.svc.Now = (&clock{t: at10(start.AddDate(0, 0, -3))}).now
	g := f.gap(id, "A", 1000, start, "A", "B")

	// A household outside the circle sees nothing of it.
	_, err := f.svc.GetGap(ctx, f.owner["O"], id, g.ID)
	wantErr(t, "outsider get", err, access.ErrNotFound)
	_, err = f.svc.ListGaps(ctx, f.owner["O"], id, "")
	wantErr(t, "outsider list", err, access.ErrNotFound)
	_, _, err = f.svc.PayRound(ctx, f.owner["O"], id, g.ID, GapPay{Round: 1, FromHouseholdID: f.hh["O"], ToHouseholdID: f.hh["A"]})
	wantErr(t, "outsider pays", err, access.ErrNotFound)
	_, err = f.svc.UpdateGap(ctx, f.owner["O"], id, g.ID, GapPatch{Closed: ptr(true)})
	wantErr(t, "outsider closes", err, access.ErrNotFound)
	_, err = f.svc.GetGap(ctx, f.owner["A"], id, 1<<40)
	wantErr(t, "no such gap", err, access.ErrNotFound)

	// A child, a viewer and a proxy of a member household: no circle at all.
	for _, role := range []string{"child", "viewer", "proxy"} {
		u := newUser(t, st, "A "+role)
		addMember(t, st, f.hh["A"], u, role, "A "+role)
		_, err := f.svc.GetGap(ctx, u, id, g.ID)
		wantErr(t, role+" get", err, access.ErrNotFound)
		_, _, err = f.svc.PayRound(ctx, u, id, g.ID, GapPay{Round: 2, FromHouseholdID: f.hh["A"], ToHouseholdID: f.hh["B"]})
		wantErr(t, role+" pays", err, access.ErrNotFound)
		if gs, err := f.svc.OpenGaps(ctx, u); err != nil || len(gs) != 0 {
			t.Fatalf("%s's open gaps: %d, %v", role, len(gs), err)
		}
	}

	// A member household sees labels only, never another household's name.
	b, _ := json.Marshal(f.getGap(id, g.ID, f.owner["B"]))
	if strings.Contains(string(b), "maxfiy") {
		t.Fatalf("household name in the gap: %s", b)
	}
	if gs, err := f.svc.OpenGaps(ctx, f.owner["B"]); err != nil || len(gs) != 1 || gs[0].CircleName != "Doira" {
		t.Fatalf("B's open gaps: %+v, %v", gs, err)
	}

	// Nobody of an open gap leaves the circle — that reason first, before an
	// open position elsewhere; after cancelling the gap (no payments yet) and
	// settling the rest they may.
	ev := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1})
	f.expense(id, ev.ID, "B", 100)
	err = f.svc.Leave(ctx, f.owner["B"], id, f.hh["B"])
	wantReason(t, "leave with an open gap and a position", err, LeaveGap)
	if _, err := f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Closed: ptr(true)}); err != nil {
		t.Fatalf("cancelling a gap without payments: %v", err)
	}
	err = f.svc.Leave(ctx, f.owner["B"], id, f.hh["B"])
	wantReason(t, "leave with a position", err, LeaveOpenPosition)
	if _, err := f.svc.UpdatePot(ctx, f.owner["A"], id, ev.ID, PotPatch{Closed: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Leave(ctx, f.owner["B"], id, f.hh["B"]); err != nil {
		t.Fatalf("leave after closing: %v", err)
	}
	_, err = f.svc.UpdateGap(ctx, f.owner["A"], id, g.ID, GapPatch{Closed: ptr(false)})
	wantReason(t, "reopen without B", err, ReopenMemberLeft)
}
