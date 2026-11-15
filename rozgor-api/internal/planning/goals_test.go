package planning_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
)

func date(y int, m time.Month, d int) *planning.Date {
	return &planning.Date{Time: time.Date(y, m, d, 0, 0, 0, 0, time.UTC)}
}

func (f *fx) goal(account int64, target int64, on *planning.Date) planning.Goal {
	f.t.Helper()
	g, err := f.svc.CreateGoal(context.Background(), f.ownerUser, f.hh, planning.GoalCreate{
		Title: ptr("Maqsad"), TargetMinor: &target, AccountID: &account, TargetOn: on,
	})
	if err != nil {
		f.t.Fatalf("goal: %v", err)
	}
	return g
}

func TestGoalProgress(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	f.transfer(10000, f.cash, f.cash2, at(2026, 11, 2, 10, 0, 0))
	g := f.goal(f.cash2, 100000, date(2027, 5, 15))
	if g.SavedMinor != 10000 || g.Percent != 10 || g.Achieved || g.MonthlyNeededMinor == nil || *g.MonthlyNeededMinor != 15000 ||
		g.Currency != "UZS" || g.Icon != "coins" || *g.TargetOn != "2027-05-15" {
		t.Fatalf("goal: %+v", g)
	}
	cases := []struct {
		name string
		on   httpx.Optional[planning.Date]
		want *int64
	}{
		{"a day short of 6 months", httpx.Optional[planning.Date]{Set: true, Value: *date(2027, 5, 14)}, ptr(int64(18000))},
		{"past date", httpx.Optional[planning.Date]{Set: true, Value: *date(2026, 10, 1)}, ptr(int64(90000))},
		{"this month", httpx.Optional[planning.Date]{Set: true, Value: *date(2026, 11, 30)}, ptr(int64(90000))},
		{"rounded up", httpx.Optional[planning.Date]{Set: true, Value: *date(2027, 2, 15)}, ptr(int64(30000))},
		{"no date", httpx.Optional[planning.Date]{Set: true, Null: true}, nil},
	}
	for _, c := range cases {
		u, err := f.svc.UpdateGoal(ctx, f.ownerUser, f.hh, g.ID, planning.GoalUpdate{TargetOn: c.on})
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if (u.MonthlyNeededMinor == nil) != (c.want == nil) || (c.want != nil && *u.MonthlyNeededMinor != *c.want) {
			t.Fatalf("%s: monthly %v, want %v", c.name, u.MonthlyNeededMinor, c.want)
		}
	}
	// ceil(10 / 3) = 4.
	u, err := f.svc.UpdateGoal(ctx, f.ownerUser, f.hh, g.ID, planning.GoalUpdate{
		TargetMinor: ptr(int64(10010)), TargetOn: httpx.Optional[planning.Date]{Set: true, Value: *date(2027, 2, 15)},
	})
	if err != nil || *u.MonthlyNeededMinor != 4 || u.Percent != 99 {
		t.Fatalf("ceil: %+v %v", u, err)
	}
	// Achieved (above the target): percent capped, nothing more needed.
	u, err = f.svc.UpdateGoal(ctx, f.ownerUser, f.hh, g.ID, planning.GoalUpdate{TargetMinor: ptr(int64(5000))})
	if err != nil || !u.Achieved || u.Percent != 100 || u.SavedMinor != 10000 || u.MonthlyNeededMinor != nil {
		t.Fatalf("achieved: %+v %v", u, err)
	}

	// A negative balance counts as nothing saved.
	f.expense(500, f.cash2, f.food, at(2026, 11, 3, 10, 0, 0))
	f.expense(10000, f.cash2, f.food, at(2026, 11, 3, 11, 0, 0))
	list, err := f.svc.ListGoals(ctx, f.viewerUser, f.hh, false)
	if err != nil || len(list) != 1 || list[0].SavedMinor != 0 || list[0].Percent != 0 || list[0].Achieved || list[0].MonthlyNeededMinor == nil || *list[0].MonthlyNeededMinor != 1667 {
		t.Fatalf("negative balance: %+v %v", list, err)
	}
}

func TestGoalAccounts(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	accounts := func() int64 { return scalar(t, f.st, "SELECT count(*) FROM accounts WHERE household_id = $1", f.hh) }

	// A goal with a new account: both exist afterwards.
	g, err := f.svc.CreateGoal(ctx, f.ownerUser, f.hh, planning.GoalCreate{
		Title: ptr(" Haj "), Icon: ptr("plane"), TargetMinor: ptr(int64(5000000)),
		NewAccount: &planning.NewGoalAccount{Name: ptr("Haj uchun"), Currency: ptr("USD")}, MemberID: httpx.Optional[int64]{Set: true, Value: f.owner},
	})
	if err != nil || g.Title != "Haj" || g.Currency != "USD" || g.MemberID == nil || *g.MemberID != f.owner || g.Icon != "plane" {
		t.Fatalf("goal with a new account: %+v %v", g, err)
	}
	if typ := scalar(t, f.st, "SELECT count(*) FROM accounts WHERE id = $1 AND type = 'deposit' AND name = 'Haj uchun'", g.AccountID); typ != 1 {
		t.Fatal("new account not a deposit")
	}

	// Exactly one of accountId and newAccount.
	var ve *access.ValidationError
	for _, in := range []planning.GoalCreate{
		{Title: ptr("X"), TargetMinor: ptr(int64(1))},
		{Title: ptr("X"), TargetMinor: ptr(int64(1)), AccountID: &f.cash, NewAccount: &planning.NewGoalAccount{Name: ptr("Y")}},
		{Title: ptr(""), TargetMinor: ptr(int64(1)), AccountID: &f.cash},
		{Title: ptr("X"), TargetMinor: ptr(int64(0)), AccountID: &f.cash},
		{Title: ptr("X"), Icon: ptr("Bad Icon"), TargetMinor: ptr(int64(1)), AccountID: &f.cash},
		{Title: ptr("X"), TargetMinor: ptr(int64(1)), NewAccount: &planning.NewGoalAccount{Name: ptr("Y"), Type: ptr("vault")}},
	} {
		if _, err := f.svc.CreateGoal(ctx, f.ownerUser, f.hh, in); !errors.As(err, &ve) {
			t.Fatalf("%+v: %v", in, err)
		}
	}
	if _, err := f.svc.CreateGoal(ctx, f.ownerUser, f.hh, planning.GoalCreate{Title: ptr("X"), TargetMinor: ptr(int64(1)),
		NewAccount: &planning.NewGoalAccount{Name: ptr("Y"), Type: ptr("vault")}}); !errors.As(err, &ve) || ve.Fields["newAccount.type"] != "invalid" {
		t.Fatalf("nested field name: %v", err)
	}

	// The goal fails after the account was opened: nothing remains.
	other := newFx(t)
	before := accounts()
	if _, err := f.svc.CreateGoal(ctx, f.ownerUser, f.hh, planning.GoalCreate{Title: ptr("X"), TargetMinor: ptr(int64(1)),
		NewAccount: &planning.NewGoalAccount{Name: ptr("Yoʻqoladi")}, MemberID: httpx.Optional[int64]{Set: true, Value: other.owner}}); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("foreign member: %v", err)
	}
	exec(t, f.st, `WITH a AS (
		INSERT INTO accounts (household_id, name, type, currency) SELECT $1, 'G' || i, 'deposit', 'UZS' FROM generate_series(1, 49) i RETURNING id)
		INSERT INTO goals (household_id, title, target_minor, currency, account_id, created_by) SELECT $1, 'G', 1, 'UZS', id, $2 FROM a`, f.hh, f.owner)
	before = accounts()
	_, err = f.svc.CreateGoal(ctx, f.ownerUser, f.hh, planning.GoalCreate{Title: ptr("X"), TargetMinor: ptr(int64(1)), NewAccount: &planning.NewGoalAccount{Name: ptr("Yoʻqoladi")}})
	var le *access.LimitError
	if !errors.As(err, &le) || le.Kind != "goals" {
		t.Fatalf("51st goal: %v", err)
	}
	if n := accounts(); n != before || scalar(t, f.st, "SELECT count(*) FROM accounts WHERE household_id = $1 AND name = 'Yoʻqoladi'", f.hh) != 0 {
		t.Fatalf("the new account survived the failed goal: %d → %d", before, n)
	}
	exec(t, f.st, "UPDATE goals SET archived_at = now() WHERE household_id = $1 AND title = 'G'", f.hh)

	// One active goal per account; archive frees it; restore conflicts.
	first := f.goal(f.cash2, 1000, nil)
	if _, err := f.svc.CreateGoal(ctx, f.ownerUser, f.hh, planning.GoalCreate{Title: ptr("Ikkinchi"), TargetMinor: ptr(int64(1)), AccountID: &f.cash2}); !errors.Is(err, access.ErrConflict) {
		t.Fatalf("second goal on the account: %v", err)
	}
	if _, err := f.svc.UpdateGoal(ctx, f.ownerUser, f.hh, first.ID, planning.GoalUpdate{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	second := f.goal(f.cash2, 2000, nil)
	if _, err := f.svc.UpdateGoal(ctx, f.ownerUser, f.hh, first.ID, planning.GoalUpdate{Archived: ptr(false)}); !errors.Is(err, access.ErrConflict) {
		t.Fatalf("restore onto a taken account: %v", err)
	}
	// Moving: same currency only, and not onto another active goal.
	if _, err := f.svc.UpdateGoal(ctx, f.ownerUser, f.hh, second.ID, planning.GoalUpdate{AccountID: &f.card}); !errors.Is(err, access.ErrCurrencyMismatch) {
		t.Fatalf("move to USD: %v", err)
	}
	if _, err := f.svc.UpdateGoal(ctx, f.ownerUser, f.hh, second.ID, planning.GoalUpdate{AccountID: &other.cash}); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("move to a foreign account: %v", err)
	}
	moved, err := f.svc.UpdateGoal(ctx, f.ownerUser, f.hh, second.ID, planning.GoalUpdate{AccountID: &f.cash})
	if err != nil || moved.AccountID != f.cash {
		t.Fatalf("move: %+v %v", moved, err)
	}
	if r, err := f.svc.UpdateGoal(ctx, f.ownerUser, f.hh, first.ID, planning.GoalUpdate{Archived: ptr(false)}); err != nil || r.Archived {
		t.Fatalf("restore after the move: %+v %v", r, err)
	}
	if _, err := f.svc.UpdateGoal(ctx, f.ownerUser, f.hh, second.ID, planning.GoalUpdate{AccountID: &f.cash2}); !errors.Is(err, access.ErrConflict) {
		t.Fatalf("move onto an active goal: %v", err)
	}
	// Archived goals only on request; the viewer reads, cannot write.
	all, _ := f.svc.ListGoals(ctx, f.viewerUser, f.hh, true)
	active, _ := f.svc.ListGoals(ctx, f.viewerUser, f.hh, false)
	if len(all) != len(active)+49 {
		t.Fatalf("lists: %d all, %d active", len(all), len(active))
	}
	if _, err := f.svc.UpdateGoal(ctx, f.viewerUser, f.hh, first.ID, planning.GoalUpdate{Title: ptr("x")}); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("viewer: %v", err)
	}
	if _, err := f.svc.UpdateGoal(ctx, other.ownerUser, other.hh, first.ID, planning.GoalUpdate{Title: ptr("x")}); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("foreign goal: %v", err)
	}
}
