package planning_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/pocket"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

func (f *fx) upcoming(user int64, days int) planning.UpcomingPayments {
	f.t.Helper()
	out, err := f.svc.Upcoming(context.Background(), user, f.hh, days)
	if err != nil {
		f.t.Fatalf("upcoming: %v", err)
	}
	return out
}

// upLine is a row in one line, its pointers followed.
func upLine(p planning.UpcomingPayment) string {
	opt := func(v any) string {
		switch x := v.(type) {
		case *int64:
			if x != nil {
				return fmt.Sprint(*x)
			}
		case *int:
			if x != nil {
				return fmt.Sprint(*x)
			}
		case *string:
			if x != nil {
				return *x
			}
		}
		return "-"
	}
	return fmt.Sprintf("%s %s %d circle=%s round=%s %s/%s %s %s overdue=%v ×%d %s",
		p.DueOn, p.Kind, p.ID, opt(p.CircleID), opt(p.Round), p.Title, opt(p.Detail), p.Direction, p.Currency, p.Overdue, p.Count,
		opt(p.AmountMinor))
}

func upLines(rows []planning.UpcomingPayment) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, upLine(r))
	}
	return out
}

// TestUpcoming: every source on real rows, seen on Sunday 15 November 2026.
func TestUpcoming(t *testing.T) {
	f := newFx(t)
	d := newForecastData(f)
	ctx := context.Background()
	id := func(v int64) string { return fmt.Sprint(v) }

	// Recurring rules: the rent; the kindergarten (no amount, paid on Monday
	// the 2nd, so due every Monday from the 9th at that amount); the salary
	// (an income, no amount, never paid: unknown); the power bill's rule; a
	// paused one.
	monthly, weekly := ptr("monthly"), ptr("weekly")
	rent := d.rule(utility.RuleInput{Title: ptr("Ijara"), AmountMinor: set(int64(3_000_000)), Frequency: monthly, DayOfMonth: set(int32(20)),
		NextDueOn: dateOf("2026-11-20")}, nil)
	kinder := d.rule(utility.RuleInput{Title: ptr("Bogʻcha"), Frequency: weekly, Weekday: set(int32(1)), NextDueOn: dateOf("2026-11-02")}, nil)
	f.tx(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 55_000, AccountID: f.cash, CategoryID: f.food, RecurringRuleID: kinder},
		at(2026, 11, 2, 9, 0, 0))
	salary := d.rule(utility.RuleInput{Title: ptr("Maosh"), Kind: ptr(ledger.TypeIncome), CategoryID: &f.salary, Frequency: monthly,
		DayOfMonth: set(int32(25)), NextDueOn: dateOf("2026-11-25")}, nil)
	d.rule(utility.RuleInput{Title: ptr("Toʻxtatilgan"), AmountMinor: set(int64(1_000)), Frequency: monthly, DayOfMonth: set(int32(1)),
		NextDueOn: dateOf("2026-12-01")}, &utility.RuleInput{Paused: ptr(true)})

	// Utility services (property "Uy"): gas billed on the 10th, October paid,
	// November not; water on the 5th, November paid; power on the 8th, paid
	// by its rule; the TV has no billing day.
	gas := d.service("gas", "Gaz", 10)
	d.payBill(gas, 100_000, at(2026, 10, 9, 10, 0, 0))
	water := d.service("cold_water", "Suv", 5)
	d.payBill(water, 45_000, at(2026, 11, 4, 10, 0, 0))
	power := d.service("electricity", "Elektr", 8)
	d.payBill(power, 80_000, at(2026, 11, 7, 10, 0, 0))
	powerRule := d.rule(utility.RuleInput{Title: ptr("Svet"), AmountMinor: set(int64(70_000)), Frequency: monthly, DayOfMonth: set(int32(8)),
		NextDueOn: dateOf("2026-12-08"), CategoryID: &d.utilCat, UtilityServiceID: set(power)}, nil)
	d.service("tv", "TV", 0)

	// Debts: the shop's installments (300 000 on the 10th, since August; the
	// 12 November payment covers the 10th's), a loan to Akmal due on
	// 1 December, and a debt with neither plan nor due date.
	shop, err := f.led.CreateDebt(ctx, f.ownerUser, f.hh, ledger.DebtCreate{
		Direction: ledger.DebtBorrowed, Counterparty: &ledger.CounterpartyInput{Name: ptr("Doʻkon"), Kind: ptr("shop")}, Title: "Nasiya",
		OpenedOn: ptr(time.Date(2026, 8, 25, 0, 0, 0, 0, time.UTC)), PlanAmountMinor: ptr(int64(300_000)), PlanDay: ptr(int64(10)),
		Initial: &ledger.DebtInitial{AmountMinor: 1_000_000, OccurredAt: ptr(at(2026, 8, 25, 10, 0, 0))},
	})
	if err != nil {
		t.Fatal(err)
	}
	f.tx(ledger.NewTransaction{Type: ledger.TypeDebtOut, AmountMinor: 300_000, AccountID: f.cash, DebtID: shop.ID}, at(2026, 11, 12, 10, 0, 0))
	akmal, err := f.led.CreateDebt(ctx, f.ownerUser, f.hh, ledger.DebtCreate{
		Direction: ledger.DebtLent, Counterparty: &ledger.CounterpartyInput{Name: ptr("Akmal"), Kind: ptr("person")},
		OpenedOn: ptr(time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)), DueOn: ptr(time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)),
		Initial: &ledger.DebtInitial{AmountMinor: 500_000, AccountID: f.cash, OccurredAt: ptr(at(2026, 10, 1, 10, 0, 0))},
	})
	if err != nil {
		t.Fatal(err)
	}
	f.shopDebt()

	// Pocket money: Ali's monthly rule on the 1st (first due 1 December), and
	// a paused one.
	ali := scalar(t, f.st, "INSERT INTO memberships (household_id, role, display_name) VALUES ($1, 'child', 'Ali') RETURNING id", f.hh)
	wallet := scalar(t, f.st, "INSERT INTO accounts (household_id, name, type, currency, owner_member_id) VALUES ($1, 'Ali hamyoni', 'cash', 'UZS', $2) RETURNING id",
		f.hh, ali)
	ps := &pocket.Service{Store: f.st, Ledger: f.led, Now: func() time.Time { return f.now }}
	pr, err := ps.Create(ctx, f.ownerUser, f.hh, pocket.Input{AccountID: &f.cash, ToAccountID: &wallet, AmountMinor: ptr(int64(100_000)),
		Frequency: monthly, DayOfMonth: httpx.Optional[int32]{Set: true, Value: 1}})
	if err != nil {
		t.Fatal(err)
	}
	paused, err := ps.Create(ctx, f.ownerUser, f.hh, pocket.Input{AccountID: &f.cash, ToAccountID: &wallet, AmountMinor: ptr(int64(5_000)),
		Frequency: weekly, Weekday: httpx.Optional[int32]{Set: true, Value: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ps.Update(ctx, f.ownerUser, f.hh, paused.ID, pocket.Input{Paused: ptr(true)}); err != nil {
		t.Fatal(err)
	}

	// A gap of three households, 100 000 a month. Round 1 (to Opa): our
	// payment is pending — paid. Round 2 (to Aka): our payment was rejected —
	// still owed, overdue. Round 3 is ours: Opa paid, Aka's was rejected.
	var hh [3]int64
	hh[0] = f.hh
	for i, name := range []string{"Opa uyi", "Aka uyi"} {
		user := scalar(t, f.st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, $2) RETURNING id", tgSeq.Add(1), name)
		hh[i+1] = scalar(t, f.st, "INSERT INTO households (name, base_currency, timezone, created_by) VALUES ($1, 'UZS', 'Asia/Tashkent', $2) RETURNING id",
			name, user)
	}
	circle := scalar(t, f.st, "INSERT INTO circles (name, created_by) VALUES ('Oila', $1) RETURNING id", f.ownerUser)
	for i, label := range []string{"Biz", "Opa", "Aka"} {
		exec(t, f.st, "INSERT INTO circle_households (circle_id, household_id, label, is_admin) VALUES ($1, $2, $3, $4)", circle, hh[i], label, i == 0)
	}
	gap := scalar(t, f.st, `INSERT INTO circle_pots (circle_id, kind, title, currency, note, starts_on, created_by_household, created_by)
		VALUES ($1, 'gap', 'Oltin gap', 'UZS', '', '2026-09-05', $2, $3) RETURNING id`, circle, f.hh, f.ownerUser)
	for _, h := range hh {
		exec(t, f.st, "INSERT INTO circle_pot_members (pot_id, circle_id, household_id, weight) VALUES ($1, $2, $3, 1)", gap, circle, h)
	}
	exec(t, f.st, "INSERT INTO circle_gaps (pot_id, circle_id, contribution_minor, period, remind_days_before) VALUES ($1, $2, 100000, 'monthly', 3)",
		gap, circle)
	exec(t, f.st, `INSERT INTO circle_gap_rounds (pot_id, circle_id, round_no, household_id, due_on)
		VALUES ($1, $2, 1, $3, '2026-09-05'), ($1, $2, 2, $4, '2026-10-05'), ($1, $2, 3, $5, '2026-11-20')`, gap, circle, hh[1], hh[2], hh[0])
	pay := func(round int, from, to int64, status string) {
		exec(t, f.st, `INSERT INTO circle_pot_entries (pot_id, circle_id, kind, from_household_id, to_household_id, amount_minor, currency,
			occurred_on, confirm_status, created_by, gap_round) VALUES ($1, $2, 'transfer', $3, $4, 100000, 'UZS', '2026-11-01', $5, $6, $7)`,
			gap, circle, from, to, status, f.ownerUser, round)
	}
	pay(1, hh[0], hh[1], "pending")
	pay(2, hh[0], hh[2], "rejected")
	pay(2, hh[1], hh[2], "confirmed")
	pay(3, hh[1], hh[0], "confirmed")
	pay(3, hh[2], hh[0], "rejected")

	gapLines := []string{
		"2026-10-05 gap " + id(gap) + " circle=" + id(circle) + " round=2 Oltin gap/Aka out UZS overdue=true ×1 100000",
		"2026-11-20 gap " + id(gap) + " circle=" + id(circle) + " round=3 Oltin gap/- in UZS overdue=false ×1 100000",
	}
	kinderAt := func(day string, overdue bool) string {
		return day + " recurring " + id(kinder) + " circle=- round=- Bogʻcha/- out UZS overdue=" + fmt.Sprint(overdue) + " ×1 55000"
	}
	want := []string{
		gapLines[0],
		kinderAt("2026-11-09", true),
		"2026-11-10 utility " + id(gas) + " circle=- round=- Gaz/Uy out UZS overdue=true ×1 100000",
		kinderAt("2026-11-16", false),
		"2026-11-20 recurring " + id(rent) + " circle=- round=- Ijara/- out UZS overdue=false ×1 3000000",
		gapLines[1],
		kinderAt("2026-11-23", false),
		"2026-11-25 recurring " + id(salary) + " circle=- round=- Maosh/- in UZS overdue=false ×1 -",
		kinderAt("2026-11-30", false),
		"2026-12-01 debt " + id(akmal.ID) + " circle=- round=- Akmal/- in UZS overdue=false ×1 500000",
		"2026-12-01 pocket " + id(pr.ID) + " circle=- round=- Ali/- transfer UZS overdue=false ×1 100000",
		"2026-12-05 utility " + id(water) + " circle=- round=- Suv/Uy out UZS overdue=false ×1 45000",
		kinderAt("2026-12-07", false),
		"2026-12-08 recurring " + id(powerRule) + " circle=- round=- Svet/- out UZS overdue=false ×1 70000",
		"2026-12-10 utility " + id(gas) + " circle=- round=- Gaz/Uy out UZS overdue=false ×1 100000",
		"2026-12-10 debt " + id(shop.ID) + " circle=- round=- Doʻkon/Nasiya out UZS overdue=false ×1 300000",
		kinderAt("2026-12-14", false),
	}
	all := []planning.UpcomingCurrency{{Currency: "UZS", OutMinor: 3_000_000 + 6*55_000 + 70_000 + 2*100_000 + 45_000 + 300_000 + 100_000,
		InMinor: 500_000 + 100_000, TransferMinor: 100_000, UnknownCount: 1}}

	got := f.upcoming(f.ownerUser, planning.UpcomingDefaultDays)
	if got.Today != "2026-11-15" || got.Through != "2026-12-14" || got.Days != 30 || got.More != 0 {
		t.Fatalf("window %+v", got)
	}
	if lines := upLines(got.Items); !reflect.DeepEqual(lines, want) {
		t.Fatalf("rows:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
	if !reflect.DeepEqual(got.Currencies, all) {
		t.Fatalf("currencies %+v, want %+v", got.Currencies, all)
	}

	// An adult sees the same; the viewer and the proxy see no gap.
	member := func(role string) int64 {
		user := scalar(t, f.st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, $2) RETURNING id", tgSeq.Add(1), role)
		exec(t, f.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, $3, $3)", f.hh, user, role)
		return user
	}
	if again := f.upcoming(member("adult"), 30); !reflect.DeepEqual(again, got) {
		t.Fatalf("adult:\n%s", strings.Join(upLines(again.Items), "\n"))
	}
	var noGap []string
	for _, l := range want {
		if l != gapLines[0] && l != gapLines[1] {
			noGap = append(noGap, l)
		}
	}
	noGapTotals := []planning.UpcomingCurrency{{Currency: "UZS", OutMinor: all[0].OutMinor - 100_000, InMinor: 500_000, TransferMinor: 100_000, UnknownCount: 1}}
	for _, user := range []int64{f.viewerUser, member("proxy")} {
		got := f.upcoming(user, 30)
		if lines := upLines(got.Items); !reflect.DeepEqual(lines, noGap) || !reflect.DeepEqual(got.Currencies, noGapTotals) {
			t.Fatalf("user %d:\n%s\n%+v", user, strings.Join(lines, "\n"), got.Currencies)
		}
	}

	// One day: today's and the overdue ones only.
	if lines := upLines(f.upcoming(f.ownerUser, 1).Items); !reflect.DeepEqual(lines, want[:3]) {
		t.Fatalf("one day:\n%s", strings.Join(lines, "\n"))
	}
	// 62 days (through 15 January): January's bills, plan dates and rules too.
	long := f.upcoming(f.ownerUser, planning.UpcomingMaxDays)
	if long.Through != "2027-01-15" || !strings.Contains(strings.Join(upLines(long.Items), "\n"),
		"2027-01-10 debt "+id(shop.ID)+" circle=- round=- Doʻkon/Nasiya out UZS overdue=false ×1 300000") {
		t.Fatalf("62 days:\n%s", strings.Join(upLines(long.Items), "\n"))
	}

	for _, days := range []int{0, 63} {
		var ve *access.ValidationError
		if _, err := f.svc.Upcoming(ctx, f.ownerUser, f.hh, days); !errors.As(err, &ve) || ve.Fields["days"] != access.ReasonOutOfRange {
			t.Fatalf("%d days: %v", days, err)
		}
	}
	if _, err := f.svc.Upcoming(ctx, member("child"), f.hh, 30); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("child: %v", err)
	}
	stranger := scalar(t, f.st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'Begona') RETURNING id", tgSeq.Add(1))
	if _, err := f.svc.Upcoming(ctx, stranger, f.hh, 30); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("stranger: %v", err)
	}
	other := newFx(t)
	if _, err := f.svc.Upcoming(ctx, other.ownerUser, f.hh, 30); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("another household's owner: %v", err)
	}
	// The other household has nothing coming: empty lists, not null.
	if empty := other.upcoming(other.ownerUser, 30); empty.Items == nil || len(empty.Items) != 0 || empty.Currencies == nil || len(empty.Currencies) != 0 {
		t.Fatalf("empty: %+v", empty)
	}
}
