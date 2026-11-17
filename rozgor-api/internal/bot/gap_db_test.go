package bot

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/circle"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
)

// gapStartAfter is the first day of the month after now's (Tashkent): a
// monthly gap's day, in the future of the circle service's real clock.
func gapStartAfter(now time.Time) time.Time {
	loc, _ := time.LoadLocation("Asia/Tashkent")
	y, m, _ := now.In(loc).Date()
	return time.Date(y, m+1, 1, 0, 0, 0, 0, time.UTC)
}

func TestGapCommandAndButtons(t *testing.T) {
	f := newCircleFx(t)
	ctx := context.Background()
	a, b := f.owner("A"), f.owner("B")
	bAdult := f.join(b, "adult", "B katta")
	child := f.join(a, "child", "Bola")
	id := f.circle("Katta oila", a, "Oila A", map[string]person{"Oila B": b})
	start := gapStartAfter(time.Now())
	g, err := f.csvc.CreateGap(ctx, a.user, id, circle.GapCreate{
		Title: "Opa-singil gapi", HouseholdID: a.hh, Currency: "UZS", ContributionMinor: 50_000_000,
		StartsOn: start, Queue: []int64{a.hh, b.hh},
	})
	if err != nil {
		t.Fatal(err)
	}
	gapURL := "https://r.example/circles/" + strconv.FormatInt(id, 10) + "/gaps/" + strconv.FormatInt(g.ID, 10)

	// B owes round 1 to A: /gap says so and offers "Toʻladim".
	r := f.send(b, "/gap")
	for _, want := range []string{"Opa-singil gapi", "Katta oila", "1-navbat", "«Oila A»", "«Oila B»: hali toʻlanmagan", "500 000"} {
		if !strings.Contains(html2text(r.Text), want) {
			t.Fatalf("/gap for B lacks %q:\n%s", want, r.Text)
		}
	}
	if strings.Contains(r.Text, "Maxfiy") {
		t.Fatalf("/gap leaks a household name: %s", r.Text)
	}
	if !hasURL(r.Markup, gapURL) {
		t.Fatalf("no gap button: %v", kbd(r.Markup))
	}
	data := callbackOf(t, r.Markup, cbGapPaid+":")

	// Pressed in another chat: nothing; pressed by B: recorded; by B's adult: already.
	if res := f.pressIn(b, -100, data); res.Outcome != "" {
		t.Fatalf("group press: %+v", res)
	}
	res := f.press(b, data)
	if !strings.Contains(res.Outcome, "oʻtkazma yozildi") || !hasURL(res.Markup, gapURL) {
		t.Fatalf("press: %+v", res)
	}
	if res := f.press(bAdult, data); res.Outcome != T("uz", msgGapAlready) {
		t.Fatalf("second press: %+v", res)
	}
	if n := dbScalar(t, f.st, "SELECT count(*) FROM circle_pot_entries WHERE pot_id = $1", g.ID); n != 1 {
		t.Fatalf("%d payments", n)
	}

	// A receives this round and is asked to confirm; the request opens the gap.
	r = f.send(a, "/gap")
	if !strings.Contains(r.Text, "bu navbatda oladi") || !strings.Contains(r.Text, "kutayotgan toʻlovlar: 1") || hasCallback(r.Markup, cbGapPaid+":") {
		t.Fatalf("/gap for A:\n%s %v", r.Text, kbd(r.Markup))
	}
	req := f.notice(f.lastPayload(a, notify.KindCircleTransferRequest))
	if !hasURL(req.Markup, gapURL) {
		t.Fatalf("request buttons: %v", kbd(req.Markup))
	}
	if res := f.press(a, callbackOf(t, req.Markup, cbCircleAccept+":")); res.Outcome != T("uz", msgCircleAccepted) {
		t.Fatalf("accept: %+v", res)
	}

	// The round is complete: A hears of it.
	paid := f.notice(f.lastPayload(a, notify.KindCircleGapPaid))
	if !strings.Contains(paid.Text, "Navbatingiz yigʻildi") || !strings.Contains(paid.Text, "500 000") || !hasURL(paid.Markup, gapURL) {
		t.Fatalf("paid notice: %s %v", paid.Text, kbd(paid.Markup))
	}

	// A reminder of round 2 (A pays B) with its button; pressing it records A's payment.
	due := start.AddDate(0, 1, 0)
	n := notify.Notification{ID: 1, HouseholdID: a.hh, UserID: a.user, TelegramID: a.tg, Kind: notify.KindCircleGapDue, Locale: "uz",
		Payload: circlePayload(t, notify.CircleGapDuePayload{
			CircleID: id, CircleName: "Katta oila", PotID: g.ID, Title: "Opa-singil gapi", Round: 2, Rounds: 2,
			ToHouseholdID: b.hh, ToLabel: "Oila B", HouseholdID: a.hh, Label: "Oila A", AmountMinor: 50_000_000,
			Currency: "UZS", DueOn: due.Format(time.DateOnly), Stage: notify.StageBefore,
		})}
	rem := f.notice(n)
	if !strings.Contains(rem.Text, "Gap badali yaqinlashdi") || !strings.Contains(rem.Text, "2-navbat") {
		t.Fatalf("reminder: %s", rem.Text)
	}
	if res := f.press(a, callbackOf(t, rem.Markup, cbGapPaid+":")); !strings.Contains(res.Outcome, "oʻtkazma yozildi") {
		t.Fatalf("reminder press: %+v", res)
	}
	// A reminder that speaks for another household is refused.
	n.HouseholdID, n.UserID = b.hh, b.user
	if _, err := f.m.Notice(ctx, n); err == nil {
		t.Fatal("a reminder for the wrong household rendered")
	}

	// A child has no gaps.
	if r := f.send(child, "/gap"); !strings.Contains(r.Text, "kattalar uchun") {
		t.Fatalf("child: %s", r.Text)
	}
}

// The queue moves after a "Toʻladim" button went out: pressing it records
// nothing and says so; /gap then offers the button for the new recipient.
func TestGapStaleButton(t *testing.T) {
	f := newCircleFx(t)
	ctx := context.Background()
	a, b, c := f.owner("A"), f.owner("B"), f.owner("C")
	id := f.circle("Katta oila", a, "Oila A", map[string]person{"Oila B": b, "Oila C": c})
	start := gapStartAfter(time.Now())
	g, err := f.csvc.CreateGap(ctx, a.user, id, circle.GapCreate{
		Title: "Gap", HouseholdID: a.hh, Currency: "UZS", ContributionMinor: 1_000_00,
		StartsOn: start, Queue: []int64{a.hh, b.hh, c.hh},
	})
	if err != nil {
		t.Fatal(err)
	}
	// A's reminder of round 2: "pay B".
	n := notify.Notification{ID: 1, HouseholdID: a.hh, UserID: a.user, TelegramID: a.tg, Kind: notify.KindCircleGapDue, Locale: "uz",
		Payload: circlePayload(t, notify.CircleGapDuePayload{
			CircleID: id, CircleName: "Katta oila", PotID: g.ID, Title: "Gap", Round: 2, Rounds: 3,
			ToHouseholdID: b.hh, ToLabel: "Oila B", HouseholdID: a.hh, Label: "Oila A", AmountMinor: 1_000_00,
			Currency: "UZS", DueOn: start.AddDate(0, 1, 0).Format(time.DateOnly), Stage: notify.StageBefore,
		})}
	stale := callbackOf(t, f.notice(n).Markup, cbGapPaid+":")
	if _, err := f.csvc.UpdateGap(ctx, a.user, id, g.ID, circle.GapPatch{Queue: &[]int64{a.hh, c.hh, b.hh}}); err != nil {
		t.Fatal(err)
	}
	if res := f.press(a, stale); res.Outcome != T("uz", msgGapRecipientChanged) {
		t.Fatalf("stale press: %+v", res)
	}
	if n := dbScalar(t, f.st, "SELECT count(*) FROM circle_pot_entries WHERE pot_id = $1", g.ID); n != 0 {
		t.Fatalf("%d payments after a stale press", n)
	}
	// B owes round 1 (to A); round 2 is now C's: B's /gap button names A.
	r := f.send(b, "/gap")
	data := callbackOf(t, r.Markup, cbGapPaid+":")
	if !strings.HasSuffix(data, ":"+b36(a.hh)) {
		t.Fatalf("B's button %q does not name A", data)
	}
	if res := f.press(b, data); !strings.Contains(res.Outcome, "oʻtkazma yozildi") {
		t.Fatalf("press: %+v", res)
	}
	var to int64
	if err := f.st.Pool.QueryRow(ctx, "SELECT to_household_id FROM circle_pot_entries WHERE pot_id = $1", g.ID).Scan(&to); err != nil || to != a.hh {
		t.Fatalf("recorded to %d (%v), want A", to, err)
	}
}

func TestGapCommandEmpty(t *testing.T) {
	f := newCircleFx(t)
	a := f.owner("A")
	r := f.send(a, "/gap")
	if !strings.Contains(r.Text, "Hozir ochiq gapingiz yoʻq") {
		t.Fatalf("no gaps: %s", r.Text)
	}
}

// html2text drops the tags of an HTML reply (the checks look at words).
func html2text(s string) string {
	var b strings.Builder
	in := false
	for _, r := range s {
		switch {
		case r == '<':
			in = true
		case r == '>':
			in = false
		case !in:
			b.WriteRune(r)
		}
	}
	return b.String()
}
