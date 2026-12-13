package planning_test

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

func set[T any](v T) httpx.Optional[T] { return httpx.Optional[T]{Set: true, Value: v} }

// forecastData is a household's bills and rules for the forecast tests.
type forecastData struct {
	*fx
	util     *utility.Service
	utilCat  int64
	property int64
}

func newForecastData(f *fx) *forecastData {
	f.t.Helper()
	d := &forecastData{fx: f, util: &utility.Service{Store: f.st, Now: func() time.Time { return f.now }}}
	d.utilCat = scalar(f.t, f.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'utilities'", f.hh)
	p, err := d.util.CreateProperty(context.Background(), f.ownerUser, f.hh, utility.PropertyInput{Name: ptr("Uy")})
	if err != nil {
		f.t.Fatal(err)
	}
	d.property = p.ID
	return d
}

// service creates a utility service; billingDay 0: none.
func (d *forecastData) service(kind, name string, billingDay int32) int64 {
	d.t.Helper()
	in := utility.ServiceInput{PropertyID: &d.property, Kind: &kind, Name: &name}
	if billingDay > 0 {
		in.BillingDay = set(billingDay)
	}
	s, err := d.util.CreateService(context.Background(), d.ownerUser, d.hh, in)
	if err != nil {
		d.t.Fatalf("service %s: %v", name, err)
	}
	return s.ID
}

// rule creates a recurring rule (an expense from cash on food unless in says
// otherwise) and applies after (pause, archive) when set.
func (d *forecastData) rule(in utility.RuleInput, after *utility.RuleInput) int64 {
	d.t.Helper()
	if in.Kind == nil {
		in.Kind = ptr(ledger.TypeExpense)
	}
	if in.CategoryID == nil {
		in.CategoryID = &d.food
	}
	if !in.AccountID.Set {
		in.AccountID = set(d.cash)
	}
	ctx := context.Background()
	r, err := d.util.CreateRule(ctx, d.ownerUser, d.hh, in)
	if err != nil {
		d.t.Fatalf("rule %s: %v", *in.Title, err)
	}
	if after != nil {
		if _, err := d.util.UpdateRule(ctx, d.ownerUser, d.hh, r.ID, *after); err != nil {
			d.t.Fatalf("rule %s: %v", *in.Title, err)
		}
	}
	return r.ID
}

func (d *forecastData) payBill(service, amount int64, when time.Time) {
	d.tx(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: amount, AccountID: d.cash, CategoryID: d.utilCat, UtilityServiceID: service}, when)
}

func dateOf(s string) *utility.Date {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return &utility.Date{Time: t}
}

func (f *fx) forecast(user int64) planning.SpendingForecast {
	f.t.Helper()
	out, err := f.svc.Forecast(context.Background(), user, f.hh)
	if err != nil {
		f.t.Fatalf("forecast: %v", err)
	}
	return out
}

func known(v int64) *int64 { return &v }

// TestSpendingForecast is the whole rule on a household's real rows, seen on
// 15 November 2026 12:00 in Tashkent.
func TestSpendingForecast(t *testing.T) {
	f := newFx(t)
	d := newForecastData(f)
	ctx := context.Background()

	// Before the history: all three months count (92 days).
	f.expense(1_000, f.cash, f.food, at(2026, 7, 20, 12, 0, 0))
	// The history's ordinary spending: 920 000 (October's last half hour in
	// Tashkent is still October).
	f.expense(900_000, f.cash, f.food, at(2026, 9, 10, 12, 0, 0))
	f.expense(20_000, f.cash, f.food, at(2026, 10, 31, 23, 30, 0))
	// The month's ordinary spending through today: 200 000 (its first half
	// hour is still October in UTC; a sealed secret expense is spending).
	f.expense(20_000, f.cash, f.food, at(2026, 11, 1, 0, 30, 0))
	f.expense(100_000, f.cash, f.transport, at(2026, 11, 5, 12, 0, 0))
	until := time.Date(2027, 12, 1, 0, 0, 0, 0, time.UTC) // after the ledger clock's today
	f.tx(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 30_000, AccountID: f.cash, CategoryID: f.food, SecretUntil: &until},
		at(2026, 11, 10, 12, 0, 0))
	f.expense(50_000, f.cash, f.food, at(2026, 11, 15, 10, 0, 0))
	// Future-dated: spent, not in the pace.
	f.expense(50_000, f.cash, f.food, at(2026, 11, 20, 12, 0, 0))
	// Income and transfers are no spending.
	f.income(5_000_000, f.cash, f.salary, at(2026, 11, 3, 12, 0, 0))
	f.transfer(1_000_000, f.cash, f.cash2, at(2026, 11, 4, 12, 0, 0))
	// Dollars on their own: no history, the month basis.
	f.expense(10_00, f.card, f.food, at(2026, 11, 2, 12, 0, 0))

	// Utility bills: Gaz is open (its latest bill month, October, was paid
	// in two parts); Suv is paid for November; Elektr is paid by a rule;
	// Internet was never paid; TV has no billing day; Eski is archived.
	gas := d.service("gas", "Gaz", 10)
	d.payBill(gas, 80_000, at(2026, 9, 10, 13, 0, 0))
	d.payBill(gas, 60_000, at(2026, 10, 11, 12, 0, 0))
	d.payBill(gas, 40_000, at(2026, 10, 12, 12, 0, 0))
	water := d.service("cold_water", "Suv", 12)
	d.payBill(water, 45_000, at(2026, 11, 12, 12, 0, 0))
	power := d.service("other", "Elektr", 8)
	internet := d.service("internet", "Internet", 25)
	d.service("tv", "TV", 0)
	old := d.service("other", "Eski", 3)
	if _, err := d.util.UpdateService(ctx, f.ownerUser, f.hh, old, utility.ServiceInput{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}

	// Rules: the rent is overdue; the kindergarten has no amount and was
	// paid on Monday the 2nd (55 000), so it is due every Monday from the 9th
	// at that amount; the insurance was never paid; paused, archived and
	// income rules are not spending.
	monthly, weekly := ptr("monthly"), ptr("weekly")
	rent := d.rule(utility.RuleInput{Title: ptr("Ijara"), AmountMinor: set(int64(3_000_000)), Frequency: monthly, DayOfMonth: set(int32(5)),
		NextDueOn: dateOf("2026-11-05")}, nil)
	kinder := d.rule(utility.RuleInput{Title: ptr("Bogʻcha"), Frequency: weekly, Weekday: set(int32(1)), NextDueOn: dateOf("2026-11-02")}, nil)
	f.tx(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 55_000, AccountID: f.cash, CategoryID: f.food, RecurringRuleID: kinder},
		at(2026, 11, 2, 9, 0, 0))
	insurance := d.rule(utility.RuleInput{Title: ptr("Sugʻurta"), Frequency: monthly, DayOfMonth: set(int32(20)), NextDueOn: dateOf("2026-11-20")}, nil)
	powerRule := d.rule(utility.RuleInput{Title: ptr("Svet"), AmountMinor: set(int64(70_000)), Frequency: monthly, DayOfMonth: set(int32(8)),
		NextDueOn: dateOf("2026-11-08"), CategoryID: &d.utilCat, UtilityServiceID: set(power)}, nil)
	d.rule(utility.RuleInput{Title: ptr("Toʻxtatilgan"), AmountMinor: set(int64(1_000)), Frequency: monthly, DayOfMonth: set(int32(25)),
		NextDueOn: dateOf("2026-11-25")}, &utility.RuleInput{Paused: ptr(true)})
	d.rule(utility.RuleInput{Title: ptr("Arxiv"), AmountMinor: set(int64(1_000)), Frequency: monthly, DayOfMonth: set(int32(26)),
		NextDueOn: dateOf("2026-11-26")}, &utility.RuleInput{Archived: ptr(true)})
	d.rule(utility.RuleInput{Title: ptr("Maosh"), Kind: ptr(ledger.TypeIncome), CategoryID: &f.salary, AmountMinor: set(int64(1_000)),
		Frequency: monthly, DayOfMonth: set(int32(28)), NextDueOn: dateOf("2026-11-28")}, nil)

	general := f.budget(nil, "UZS", 5_000_000)

	got := f.forecast(f.ownerUser)
	// UZS: spent 350 000 (the month's ordinary 250 000 with the future-dated
	// one, the kindergarten's 55 000 and Suv's 45 000); daily = (200 000·92
	// + 7·920 000) ÷ (92·22) = 12 272.7, pace = ×15 = 184 090.9.
	uzs := planning.ForecastCurrency{
		Currency: "UZS", Basis: planning.ForecastBasisHistory, HistoryDays: 92, SpentMinor: 350_000,
		DailyPaceMinor: 12_273, PaceMinor: 184_091,
		UpcomingMinor: 3_000_000 + 70_000 + 4*55_000 + 100_000, UpcomingCount: 9, UnknownCount: 2,
		Upcoming: []planning.ForecastPayment{
			{Kind: planning.PaymentRecurring, ID: rent, Title: "Ijara", DueOn: "2026-11-05", AmountMinor: known(3_000_000)},
			{Kind: planning.PaymentRecurring, ID: powerRule, Title: "Svet", DueOn: "2026-11-08", AmountMinor: known(70_000)},
			{Kind: planning.PaymentRecurring, ID: kinder, Title: "Bogʻcha", DueOn: "2026-11-09", AmountMinor: known(55_000)},
			{Kind: planning.PaymentUtility, ID: gas, Title: "Gaz", DueOn: "2026-11-10", AmountMinor: known(100_000)},
			{Kind: planning.PaymentRecurring, ID: kinder, Title: "Bogʻcha", DueOn: "2026-11-16", AmountMinor: known(55_000)},
			{Kind: planning.PaymentRecurring, ID: insurance, Title: "Sugʻurta", DueOn: "2026-11-20"},
			{Kind: planning.PaymentRecurring, ID: kinder, Title: "Bogʻcha", DueOn: "2026-11-23", AmountMinor: known(55_000)},
			{Kind: planning.PaymentUtility, ID: internet, Title: "Internet", DueOn: "2026-11-25"},
			{Kind: planning.PaymentRecurring, ID: kinder, Title: "Bogʻcha", DueOn: "2026-11-30", AmountMinor: known(55_000)},
		},
		ProjectedMinor: 350_000 + 184_091 + 3_390_000, BudgetMinor: known(5_000_000),
	}
	// USD: 10.00 ÷ 15 days = 0.667 a day, 10.00 for the 15 left.
	usd := planning.ForecastCurrency{
		Currency: "USD", Basis: planning.ForecastBasisMonth, SpentMinor: 10_00, DailyPaceMinor: 67, PaceMinor: 10_00,
		Upcoming: []planning.ForecastPayment{}, ProjectedMinor: 20_00,
	}
	want := planning.SpendingForecast{Month: "2026-11", Today: "2026-11-15", DaysInMonth: 30, DaysLeft: 15,
		Currencies: []planning.ForecastCurrency{usd, uzs}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("forecast:\n got %+v\nwant %+v", got, want)
	}

	// spent is the general limit's spentMinor.
	_, budgets, err := f.svc.ListBudgets(ctx, f.ownerUser, f.hh, nil)
	if err != nil {
		t.Fatal(err)
	}
	if b, ok := byID(budgets)[general.ID]; !ok || b.SpentMinor != uzs.SpentMinor {
		t.Fatalf("general limit %+v, forecast spent %d", b, uzs.SpentMinor)
	}

	// Every role that reads the ledger sees the same; a child may not ask,
	// a stranger finds nothing.
	member := func(role string) int64 {
		user := scalar(t, f.st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, $2) RETURNING id", tgSeq.Add(1), role)
		exec(t, f.st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, $3, $3)", f.hh, user, role)
		return user
	}
	for _, user := range []int64{f.viewerUser, member("proxy"), member("adult")} {
		if again := f.forecast(user); !reflect.DeepEqual(again, want) {
			t.Fatalf("user %d: %+v", user, again)
		}
	}
	if _, err := f.svc.Forecast(ctx, member("child"), f.hh); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("child: %v", err)
	}
	stranger := scalar(t, f.st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'Begona') RETURNING id", tgSeq.Add(1))
	if _, err := f.svc.Forecast(ctx, stranger, f.hh); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("stranger: %v", err)
	}
	other := newFx(t)
	if _, err := f.svc.Forecast(ctx, other.ownerUser, f.hh); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("another household's owner: %v", err)
	}
}

// TestSpendingForecastCalendar: the window follows the clock in the
// household's time zone; without a history nothing is forecast before the
// 7th, and a limit alone is a currency.
func TestSpendingForecastCalendar(t *testing.T) {
	f := newFx(t)
	f.expense(70_000, f.cash, f.food, at(2026, 11, 2, 12, 0, 0))
	f.budget(nil, "EUR", 100_00)

	// 6 November 23:59: no currency can be forecast yet.
	f.now = at(2026, 11, 6, 23, 59, 0)
	want := planning.SpendingForecast{Month: "2026-11", Today: "2026-11-06", DaysInMonth: 30, DaysLeft: 24, Currencies: []planning.ForecastCurrency{}}
	if got := f.forecast(f.ownerUser); !reflect.DeepEqual(got, want) {
		t.Fatalf("6 November: %+v", got)
	}
	// 7 November 00:00 in Tashkent (still the 6th in UTC): 70 000 ÷ 7.
	f.now = at(2026, 11, 7, 0, 0, 0)
	got := f.forecast(f.ownerUser)
	want = planning.SpendingForecast{Month: "2026-11", Today: "2026-11-07", DaysInMonth: 30, DaysLeft: 23, Currencies: []planning.ForecastCurrency{
		{Currency: "EUR", Basis: planning.ForecastBasisMonth, Upcoming: []planning.ForecastPayment{}, BudgetMinor: known(100_00)},
		{Currency: "UZS", Basis: planning.ForecastBasisMonth, SpentMinor: 70_000, DailyPaceMinor: 10_000, PaceMinor: 230_000,
			Upcoming: []planning.ForecastPayment{}, ProjectedMinor: 300_000},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("7 November:\n got %+v\nwant %+v", got, want)
	}
	// 1 December: November is history now (from its first expense, 30 days);
	// December has nothing yet, but the limit keeps EUR (and its history is
	// none: the month basis, too early). UZS has nothing this month.
	f.now = at(2026, 12, 1, 0, 30, 0)
	want = planning.SpendingForecast{Month: "2026-12", Today: "2026-12-01", DaysInMonth: 31, DaysLeft: 30, Currencies: []planning.ForecastCurrency{}}
	if got := f.forecast(f.ownerUser); !reflect.DeepEqual(got, want) {
		t.Fatalf("1 December: %+v", got)
	}
	// With a December expense UZS is back, its history from November's
	// first expense (2–30: 29 days): daily = (1·29 + 7·70 000) ÷ (29·8) =
	// 2 112.2, pace = × 30 = 63 365.8.
	f.expense(1, f.cash, f.food, at(2026, 12, 1, 0, 10, 0))
	got = f.forecast(f.ownerUser)
	if len(got.Currencies) != 1 {
		t.Fatalf("1 December with an expense: %+v", got)
	}
	c := got.Currencies[0]
	if c.Currency != "UZS" || c.Basis != planning.ForecastBasisHistory || c.HistoryDays != 29 || c.SpentMinor != 1 ||
		c.DailyPaceMinor != 2_112 || c.PaceMinor != 63_366 {
		t.Fatalf("1 December with an expense: %+v", c)
	}
}
