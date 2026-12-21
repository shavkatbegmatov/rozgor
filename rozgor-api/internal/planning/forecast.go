package planning

import (
	"cmp"
	"context"
	"math"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/recur"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// ── Oy oxiri prognozi (budgets/forecast) ────────────────────────────────────
//
// Where the current calendar month's spending (the household's time zone) is
// heading, per currency (currencies are never mixed): what was spent, a pace
// for the days left and the known payments still due. Everything comes from
// postings and the existing rules, in integers; nothing is written. A budget
// never stops a transaction: this is only shown.
//
// t is today's day of the month, D the month's days, daysLeft = D − t (today
// is not left). An amount is one transaction's expense category legs in the
// currency (signs as in ListBudgetsWithSpent: spending is positive).
//
//   - spent: every expense leg of the month, future-dated ones too — exactly
//     the general limit's spentMinor (ListBudgetsWithSpent). A sealed secret
//     expense is an ordinary expense leg in the "Sirli xarajat" category, so it
//     counts here and in the pace like any other; secret_expenses is never read.
//   - Scheduled: linked to a recurring rule or a utility service. Never in the
//     pace: what is still due of it comes as upcoming.
//   - One-off: a non-scheduled amount ≥ forecastOneOffTimes × p90, p90 being
//     the nearest-rank forecastPercentile-th percentile (the ⌈0.9·n⌉-th
//     smallest) of the non-scheduled positive amounts of the history and of
//     the month through today. With fewer than forecastMinSample of those
//     nothing is a one-off. Never in the pace, neither the history's nor the
//     month's; the month's (future-dated ones too) are in spent and in
//     oneOffMinor / oneOffCount.
//   - Ordinary: neither. The pace is made of these only.
//   - History: the forecastHistoryMonths whole months before the current one,
//     counted from the currency's first expense day (any expense leg; one
//     before the history: all of it). With historyDays ≥
//     forecastMinHistoryDays the basis is history: h = the history's ordinary
//     ÷ historyDays and daily = (V + P·h) ÷ (t + P), P = forecastPriorDays (the
//     history weighs as a week observed), V = the month's ordinary through
//     today. Otherwise the basis is month (historyDays 0): daily = V ÷ t, and
//     the currency is left out before day forecastMinMonthDay. Future-dated
//     amounts are not in V. A negative pace is 0.
//   - pace = daily × daysLeft. daily and pace are each rounded half up from
//     the exact fraction (big integers: nothing overflows), so daily ×
//     daysLeft may differ from pace a little.
//   - upcoming (the rest of the month, not paid yet — overdue and today's
//     too): every date of an active expense rule's schedule from
//     max(nextDueOn, the month's first day) to the month's end, at the rule's
//     amount, else its latest linked payment's in its currency, else unknown;
//     and every open utility bill (OpenUtilityBills, the bill reminder's own
//     rule) of a service no active expense rule is linked to (that one comes
//     as the rule), due on the month's billing day, at its latest bill month's
//     linked payments in its currency, else unknown. upcomingMinor sums the
//     known amounts, upcomingCount counts all, unknownCount the unknown ones;
//     at most forecastMaxUpcoming are listed: by date, recurring before
//     utility, then id.
//   - projected = spent + pace + upcomingMinor; budget: the currency's active
//     general limit. A value beyond int64 (never for real amounts) is capped.
//   - A currency is returned when the month has an expense, an upcoming
//     payment (its amount known or not) or an active general limit in it and
//     its basis allows it; by code.
//
// At most six queries per call (ForecastExpenses, ActiveRecurringRules,
// OpenUtilityBills, LatestUtilityBillAmounts, ActiveGeneralBudgets,
// ExpenseCurrenciesBefore), each over the household's own rows; the rule
// itself is buildForecast, a pure function.

// The rule's constants (contract: getSpendingForecast).
const (
	forecastHistoryMonths  = 3  // whole months before the current one
	forecastMinHistoryDays = 14 // history days for the history basis
	forecastPriorDays      = 7  // the history weighs as this many observed days
	forecastMinMonthDay    = 7  // month basis: the first day of the month a pace is given
	forecastOneOffTimes    = 4  // one-off: amount ≥ 4 × p90
	forecastPercentile     = 90 // p90, nearest rank
	forecastMinSample      = 20 // amounts needed before anything is a one-off
	forecastMaxUpcoming    = 10 // payments listed per currency
)

// Forecast bases and payment kinds (contract). The forecast's known payments
// are recurring and utility ones; the upcoming payments (upcoming.go) have
// every kind.
const (
	ForecastBasisHistory = "history"
	ForecastBasisMonth   = "month"
	PaymentRecurring     = "recurring"
	PaymentUtility       = "utility"
	PaymentDebt          = "debt"
	PaymentPocket        = "pocket"
	PaymentGap           = "gap"
)

// paymentKinds are the payment kinds in the contract's order within a day.
var paymentKinds = []string{PaymentRecurring, PaymentUtility, PaymentDebt, PaymentPocket, PaymentGap}

// SpendingForecast is budgets/forecast: the current month's spending forecast.
type SpendingForecast struct {
	Month       string             `json:"month"` // YYYY-MM
	Today       string             `json:"today"` // YYYY-MM-DD
	DaysInMonth int                `json:"daysInMonth"`
	DaysLeft    int                `json:"daysLeft"` // after today; 0 on the month's last day
	Currencies  []ForecastCurrency `json:"currencies"`
}

// ForecastCurrency is the forecast of one currency.
type ForecastCurrency struct {
	Currency       string            `json:"currency"`
	Basis          string            `json:"basis"`       // ForecastBasisHistory | ForecastBasisMonth
	HistoryDays    int               `json:"historyDays"` // 0 with ForecastBasisMonth
	SpentMinor     int64             `json:"spentMinor"`
	DailyPaceMinor int64             `json:"dailyPaceMinor"`
	PaceMinor      int64             `json:"paceMinor"`
	UpcomingMinor  int64             `json:"upcomingMinor"`
	UpcomingCount  int               `json:"upcomingCount"`
	UnknownCount   int               `json:"unknownCount"`
	Upcoming       []ForecastPayment `json:"upcoming"` // never nil
	OneOffMinor    int64             `json:"oneOffMinor"`
	OneOffCount    int               `json:"oneOffCount"`
	ProjectedMinor int64             `json:"projectedMinor"`
	BudgetMinor    *int64            `json:"budgetMinor"` // nil: no active general limit
}

// ForecastPayment is one known payment still due this month.
type ForecastPayment struct {
	Kind        string `json:"kind"` // PaymentRecurring (ID: the rule) | PaymentUtility (ID: the service)
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	DueOn       string `json:"dueOn"`       // YYYY-MM-DD; before today: overdue
	AmountMinor *int64 `json:"amountMinor"` // nil: unknown
}

// Forecast returns the current month's spending forecast (any role that
// reads the ledger; a child is 403).
func (s *Service) Forecast(ctx context.Context, userID, householdID int64) (SpendingForecast, error) {
	var out SpendingForecast
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permRead)
		if err != nil {
			return err
		}
		loc := location(m.Timezone)
		w := newForecastWindow(s.now().In(loc))
		in, err := forecastRows(ctx, tx, householdID, w, loc)
		if err != nil {
			return err
		}
		out = buildForecast(w, in)
		return nil
	})
	return out, err
}

// forecastWindow is the calendar of one forecast (civil dates, midnight UTC).
type forecastWindow struct {
	today   time.Time
	month   time.Time // today's month's first day
	history time.Time // the history's first day
}

// newForecastWindow is the window of now (in the household's location).
func newForecastWindow(now time.Time) forecastWindow {
	today := civil(now)
	month := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	return forecastWindow{today: today, month: month, history: month.AddDate(0, -forecastHistoryMonths, 0)}
}

func (w forecastWindow) end() time.Time   { return w.month.AddDate(0, 1, 0) } // the next month's first day
func (w forecastWindow) day() int         { return w.today.Day() }
func (w forecastWindow) daysInMonth() int { return w.end().AddDate(0, 0, -1).Day() }
func (w forecastWindow) daysLeft() int    { return w.daysInMonth() - w.day() }

// daysBetween is the number of days from a to b (civil dates).
func daysBetween(a, b time.Time) int { return int(b.Sub(a) / (24 * time.Hour)) }

// forecastInput is what the rule reads.
type forecastInput struct {
	expenses []forecastExpense
	before   map[string]bool  // currencies with an expense before the history
	rules    []forecastRule   // the active expense rules
	bills    []forecastBill   // the month's open utility bills
	budgets  map[string]int64 // currency → its active general limit
}

// forecastExpense is one transaction's expense legs in one currency.
type forecastExpense struct {
	currency  string
	day       time.Time // civil, household time
	scheduled bool      // linked to a recurring rule or a utility service
	amount    int64
}

// forecastRule is an active expense rule.
type forecastRule struct {
	id       int64
	title    string
	currency string
	amount   *int64 // the rule's own amount; nil: different every time
	last     *int64 // its latest linked payment's, in its currency; nil: none
	schedule recur.Schedule
	nextDue  time.Time
	service  *int64 // the utility service it pays
}

// forecastBill is the month's open bill of a utility service.
type forecastBill struct {
	id         int64
	title      string
	currency   string
	billingDay int
	amount     *int64 // its latest bill month's linked payments; nil: none
}

// forecastRows reads the window's rows (as the caller: RLS applies).
func forecastRows(ctx context.Context, tx *store.Tx, householdID int64, w forecastWindow, loc *time.Location) (forecastInput, error) {
	in := forecastInput{before: map[string]bool{}, budgets: map[string]int64{}}
	// The currencies buildForecast may return (an expense this month, an
	// active rule, an open bill, a limit): only these are probed for an
	// expense before the history. The probe walks the older history back to
	// that expense, all of it for a currency never spent before.
	currencies := map[string]bool{}
	from, _ := monthBounds(w.history, loc)
	_, to := monthBounds(w.month, loc)
	expenses, err := tx.ForecastExpenses(ctx, db.ForecastExpensesParams{HouseholdID: householdID, FromAt: from, ToAt: to})
	if err != nil {
		return in, err
	}
	in.expenses = make([]forecastExpense, len(expenses))
	for i, r := range expenses {
		e := forecastExpense{currency: r.Currency, day: civil(r.OccurredAt.In(loc)), scheduled: r.Scheduled, amount: r.AmountMinor}
		in.expenses[i] = e
		if !e.day.Before(w.month) {
			currencies[e.currency] = true
		}
	}

	rules, err := tx.ActiveRecurringRules(ctx, householdID)
	if err != nil {
		return in, err
	}
	for _, r := range rules {
		rule := r.RecurringRule
		if rule.Kind != ledger.TypeExpense { // an income rule is no spending
			continue
		}
		fr := forecastRule{
			id: rule.ID, title: rule.Title, currency: rule.Currency, amount: rule.AmountMinor,
			schedule: ledger.ScheduleOf(rule), nextDue: rule.NextDueOn, service: rule.UtilityServiceID,
		}
		if r.LastAmountMinor > 0 { // 0: never paid (an expense's amount is positive)
			fr.last = &r.LastAmountMinor
		}
		in.rules = append(in.rules, fr)
		currencies[rule.Currency] = true
	}

	bills, err := tx.OpenUtilityBills(ctx, db.OpenUtilityBillsParams{HouseholdID: householdID, BillOn: w.month})
	if err != nil {
		return in, err
	}
	if len(bills) > 0 {
		ids := make([]int64, len(bills))
		for i, b := range bills {
			ids[i] = b.ID
		}
		amounts, err := tx.LatestUtilityBillAmounts(ctx, db.LatestUtilityBillAmountsParams{HouseholdID: householdID, ServiceIds: ids})
		if err != nil {
			return in, err
		}
		latest := make(map[int64]int64, len(amounts))
		for _, a := range amounts {
			latest[a.ServiceID] = a.AmountMinor
		}
		for _, b := range bills {
			fb := forecastBill{id: b.ID, title: b.Name, currency: b.Currency, billingDay: int(b.BillingDay)}
			if v, ok := latest[b.ID]; ok {
				fb.amount = &v
			}
			in.bills = append(in.bills, fb)
			currencies[b.Currency] = true
		}
	}

	budgets, err := tx.ActiveGeneralBudgets(ctx, householdID)
	if err != nil {
		return in, err
	}
	for _, b := range budgets {
		in.budgets[b.Currency] = b.AmountMinor
		currencies[b.Currency] = true
	}

	if len(currencies) == 0 {
		return in, nil
	}
	codes := make([]string, 0, len(currencies))
	for c := range currencies {
		codes = append(codes, c)
	}
	slices.Sort(codes)
	before, err := tx.ExpenseCurrenciesBefore(ctx, db.ExpenseCurrenciesBeforeParams{Currencies: codes, HouseholdID: householdID, BeforeAt: from})
	if err != nil {
		return in, err
	}
	for _, c := range before {
		in.before[c] = true
	}
	return in, nil
}

// forecastTally is what the rule gathers of one currency.
type forecastTally struct {
	spent    s128      // every amount of the month
	inMonth  bool      // the month has an expense
	first    time.Time // the first history day with an expense; zero: none
	sample   []int64   // the one-off sample: non-scheduled positive amounts through today
	oneOffs  bool      // the sample is big enough to tell one-offs apart
	limit    u128      // with oneOffs: an amount at least this is a one-off
	history  s128      // the history's ordinary amounts
	current  s128      // the month's ordinary amounts through today (V)
	oneOff   s128      // the month's one-offs
	nOneOff  int       // and their count
	payments []forecastDue
}

// forecastDue is one known payment of the month.
type forecastDue struct {
	kind   string
	id     int64
	title  string
	due    time.Time
	amount *int64
}

// buildForecast applies the rule (see the top of this file) to the window's
// rows; rows outside the window are ignored.
func buildForecast(w forecastWindow, in forecastInput) SpendingForecast {
	out := SpendingForecast{
		Month: w.month.Format(monthLayout), Today: w.today.Format(time.DateOnly),
		DaysInMonth: w.daysInMonth(), DaysLeft: w.daysLeft(), Currencies: []ForecastCurrency{},
	}
	tallies := map[string]*forecastTally{}
	tally := func(code string) *forecastTally {
		t, ok := tallies[code]
		if !ok {
			t = &forecastTally{}
			tallies[code] = t
		}
		return t
	}
	end := w.end()
	inWindow := func(e forecastExpense) bool { return !e.day.Before(w.history) && e.day.Before(end) }

	// The month's spending, the history's first day and the one-off sample.
	for _, e := range in.expenses {
		if !inWindow(e) {
			continue
		}
		t := tally(e.currency)
		if e.day.Before(w.month) {
			if t.first.IsZero() || e.day.Before(t.first) {
				t.first = e.day
			}
		} else {
			t.inMonth = true
			t.spent = t.spent.add(e.amount)
		}
		if !e.scheduled && e.amount > 0 && !e.day.After(w.today) {
			t.sample = append(t.sample, e.amount)
		}
	}
	for _, t := range tallies {
		if n := len(t.sample); n >= forecastMinSample {
			slices.Sort(t.sample)
			rank := (forecastPercentile*n + 99) / 100 // ⌈n × 90 / 100⌉
			t.oneOffs, t.limit = true, widen(t.sample[rank-1], forecastOneOffTimes)
		}
	}
	// One-offs and ordinary amounts (scheduled ones are spent only).
	for _, e := range in.expenses {
		if !inWindow(e) || e.scheduled {
			continue
		}
		t := tallies[e.currency]
		inMonth := !e.day.Before(w.month)
		if t.oneOffs && e.amount > 0 && !widen(e.amount, 1).less(t.limit) {
			if inMonth {
				t.oneOff = t.oneOff.add(e.amount)
				t.nOneOff++
			}
			continue
		}
		switch {
		case !inMonth:
			t.history = t.history.add(e.amount)
		case !e.day.After(w.today):
			t.current = t.current.add(e.amount)
		}
	}

	// Known payments: rules, then the bills no rule pays.
	ruled := map[int64]bool{}
	for _, r := range in.rules {
		if r.service != nil {
			ruled[*r.service] = true
		}
		if !r.schedule.Valid() { // never stored so; Next would not move on
			continue
		}
		amount := r.amount
		if amount == nil {
			amount = r.last
		}
		start := r.nextDue
		if start.Before(w.month) {
			start = w.month
		}
		for d := r.schedule.FirstOnOrAfter(start); d.Before(end); d = r.schedule.Next(d) {
			t := tally(r.currency)
			t.payments = append(t.payments, forecastDue{kind: PaymentRecurring, id: r.id, title: r.title, due: d, amount: amount})
		}
	}
	for _, b := range in.bills {
		if ruled[b.id] || b.billingDay < 1 || b.billingDay > 28 {
			continue
		}
		t := tally(b.currency)
		due := time.Date(w.month.Year(), w.month.Month(), b.billingDay, 0, 0, 0, 0, time.UTC)
		t.payments = append(t.payments, forecastDue{kind: PaymentUtility, id: b.id, title: b.title, due: due, amount: b.amount})
	}

	for code := range in.budgets {
		tally(code) // a limit in a currency nothing was recorded in
	}
	for code, t := range tallies {
		budget, limited := in.budgets[code]
		if !t.inMonth && len(t.payments) == 0 && !limited {
			continue
		}
		c, ok := forecastPace(w, t, in.before[code])
		if !ok {
			continue
		}
		c.Currency = code
		c.SpentMinor = clampInt64(t.spent.big())
		c.OneOffMinor, c.OneOffCount = clampInt64(t.oneOff.big()), t.nOneOff
		upcoming := forecastUpcoming(&c, t.payments)
		projected := t.spent.big()
		projected.Add(projected, big.NewInt(c.PaceMinor))
		projected.Add(projected, upcoming)
		c.ProjectedMinor = clampInt64(projected)
		if limited {
			c.BudgetMinor = &budget
		}
		out.Currencies = append(out.Currencies, c)
	}
	slices.SortFunc(out.Currencies, func(a, b ForecastCurrency) int { return strings.Compare(a.Currency, b.Currency) })
	return out
}

// forecastPace is a currency's basis, history days, daily pace and pace;
// false when it cannot be forecast (month basis before forecastMinMonthDay).
// before: the currency has an expense before the history.
func forecastPace(w forecastWindow, t *forecastTally, before bool) (ForecastCurrency, bool) {
	first := t.first
	if before {
		first = w.history
	}
	historyDays := 0
	if !first.IsZero() {
		historyDays = daysBetween(first, w.month)
	}
	day := int64(w.day())
	var num, den *big.Int
	var c ForecastCurrency
	if historyDays >= forecastMinHistoryDays {
		// daily = (V + P·Hs/Hd) ÷ (t + P) = (V·Hd + P·Hs) ÷ (Hd·(t + P))
		hd := big.NewInt(int64(historyDays))
		num = new(big.Int).Mul(t.current.big(), hd)
		num.Add(num, new(big.Int).Mul(t.history.big(), big.NewInt(forecastPriorDays)))
		den = new(big.Int).Mul(hd, big.NewInt(day+forecastPriorDays))
		c.Basis, c.HistoryDays = ForecastBasisHistory, historyDays
	} else {
		if day < forecastMinMonthDay {
			return c, false
		}
		num, den = t.current.big(), big.NewInt(day)
		c.Basis = ForecastBasisMonth
	}
	c.DailyPaceMinor = roundHalfUp(num, den)
	c.PaceMinor = roundHalfUp(new(big.Int).Mul(num, big.NewInt(int64(w.daysLeft()))), den)
	return c, true
}

// forecastUpcoming fills c's known payments from payments (ordered and capped
// here) and returns the sum of the known amounts.
func forecastUpcoming(c *ForecastCurrency, payments []forecastDue) *big.Int {
	slices.SortFunc(payments, func(a, b forecastDue) int {
		return cmp.Or(a.due.Compare(b.due), cmp.Compare(paymentRank(a.kind), paymentRank(b.kind)), cmp.Compare(a.id, b.id))
	})
	var sum s128
	c.Upcoming = make([]ForecastPayment, 0, min(len(payments), forecastMaxUpcoming))
	for _, p := range payments {
		var amount *int64
		if p.amount != nil {
			v := *p.amount
			amount = &v
			sum = sum.add(v)
		} else {
			c.UnknownCount++
		}
		if len(c.Upcoming) < forecastMaxUpcoming {
			c.Upcoming = append(c.Upcoming, ForecastPayment{Kind: p.kind, ID: p.id, Title: p.title, DueOn: p.due.Format(time.DateOnly), AmountMinor: amount})
		}
	}
	c.UpcomingCount = len(payments)
	total := sum.big()
	c.UpcomingMinor = clampInt64(total)
	return total
}

// paymentRank orders payments of one day (paymentKinds: rules before utility
// bills, …).
func paymentRank(kind string) int { return slices.Index(paymentKinds, kind) }

// roundHalfUp is num ÷ den (den > 0) rounded half up — ⌊(2·num + den) ÷
// 2·den⌋ — or 0 when num ≤ 0 (a negative pace is none), capped at int64.
func roundHalfUp(num, den *big.Int) int64 {
	if num.Sign() <= 0 {
		return 0
	}
	q := new(big.Int).Lsh(num, 1)
	q.Add(q, den)
	return clampInt64(q.Quo(q, new(big.Int).Lsh(den, 1)))
}

// clampInt64 is v within [MinInt64, MaxInt64].
func clampInt64(v *big.Int) int64 {
	switch {
	case v.IsInt64():
		return v.Int64()
	case v.Sign() > 0:
		return math.MaxInt64
	}
	return math.MinInt64
}

// big is a as a big integer.
func (a u128) big() *big.Int {
	v := new(big.Int).SetUint64(a.hi)
	v.Lsh(v, 64)
	return v.Or(v, new(big.Int).SetUint64(a.lo))
}

// big is a's value (pos − neg) as a big integer.
func (a s128) big() *big.Int { return new(big.Int).Sub(a.pos.big(), a.neg.big()) }
