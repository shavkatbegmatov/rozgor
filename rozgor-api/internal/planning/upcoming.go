package planning

import (
	"cmp"
	"context"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/recur"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// ── Yaqin toʻlovlar (upcoming) ──────────────────────────────────────────────
//
// What the household has to pay, receive or move from today through `through`
// (today + days − 1; today is the household's civil date) and what is overdue
// and still not settled, in one list. Everything comes from the existing rules
// and rows; nothing is written and nothing is paid (each row is paid on its own
// screen). Currencies are never added.
//
// A row is one due date of one source, or one row for all of a source's
// overdue dates: dueOn the oldest, count how many (otherwise 1). overdue is
// dueOn < today. amountMinor is one due date's amount, nil when unknown.
//
//   - recurring: an active rule (not archived, not paused); an expense is out,
//     an income in. Its dates follow its schedule from nextDueOn (paying or
//     skipping moves it on; what is before it is settled): those in
//     [nextDueOn, today) are one overdue row, every one in [max(nextDueOn,
//     today), through] a row of its own. Amount: the rule's, else its latest
//     linked transaction's in its currency (by recurringDueOn —
//     ActiveRecurringRules, the forecast's statement), else unknown. id the rule.
//   - utility: a service with a billing day that no active expense rule pays
//     (that one comes as the rule). For each calendar month from today's
//     through through's whose bill is open (OpenUtilityBills, the bill
//     reminder's and the forecast's statement: a confirmed payment from the
//     circle closes it too) a row due on that month's billing day — overdue in
//     today's month once the day passed, none when it is after through.
//     Earlier months' bills are not looked at (as by the reminder). Amount:
//     the latest bill month's linked payments in its currency
//     (LatestUtilityBillAmounts, the forecast's), else unknown. out; id and
//     title the service, detail its property's name.
//   - debt: an open external debt with a positive balance and a payment plan
//     or a due date; borrowed is out, lent in. id the debt, title the
//     counterparty, detail the debt's title (nil when empty). A transaction's
//     date is its civil date in the household's time zone.
//     With a plan (P = planAmountMinor): the plan dates are each month's
//     planDay strictly after openedOn. F is the latest one before today, else
//     the first one not before today. R is what the transactions that reduced
//     the debt (debtDeltaMinor < 0) dated strictly after F − 1 month (its
//     planDay) took off it — future-dated ones too. By date from F, with left
//     = balance + R: need = min(P, left), left −= need; R covers min(R, need)
//     of it (the oldest date first) and what it does not cover, when positive,
//     is a row of that amount. It stops once left is 0 or the date is after
//     through. Only F can be before today (overdue, count 1); the months
//     before it are not looked at. The due date gives no row of its own.
//     Without a plan, with a due date on or before through: one row, the
//     whole balance.
//   - pocket: an active pocket money rule that can be paid — the reminder's
//     own condition (notify.PocketActiveSQL: not paused, archived or ended,
//     the wallet still an active child's, the source active and no child's).
//     transfer: the money stays in the household. Its dates as recurring's,
//     from nextDueOn and never after endsOn; the rule's amount. id the rule,
//     title the child member's name.
//   - gap: only when the caller is the household's owner or adult (other roles
//     get no gap row at all). The open gaps the household takes part in (the
//     circle not archived, the household active in it), their rounds due on or
//     before through:
//       - another household's round the household has no payment of that is
//         not rejected: out, the contribution, detail the recipient's label
//         in the circle. Those before today are one overdue row per gap (the
//         oldest's dueOn, round and detail; count how many), the others a
//         row each.
//       - its own round: in, contribution × payers (the gap's members but
//         itself) minus the round's payments that are not rejected; no row
//         when that is not positive. detail nil, count 1 (overdue too).
//     id the gap (its pot), circleId, round, title the gap's.
//
// Order: dueOn, kind (recurring, utility, debt, pocket, gap), id, round. At
// most UpcomingMaxItems rows are listed; more counts the rest. currencies
// covers every row, listed or not: per direction the sum of amountMinor ×
// count of the rows whose amount is known (exact, then capped at int64),
// unknownCount the rows whose amount is not; only currencies with a row, UZS
// first, then by code. Every known amount is positive (the database's checks
// and the rules above), so the sums only grow.
//
// days: 1 … UpcomingMaxDays (the handler's default is UpcomingDefaultDays);
// outside it is 422 days: out_of_range. Any role that reads the ledger; a
// child is 403.
//
// Queries besides the membership, each over the household's own rows as the
// caller: ActiveRecurringRules; OpenUtilityBills once per calendar month of
// the window (at most four), then LatestUtilityBillAmounts and
// UtilityPropertyNames when a bill is open; UpcomingDebts, then
// UpcomingDebtReductions when a debt has a plan; the pocket money rules
// (upcomingPocketSQL); UpcomingGapRounds for an owner or adult. The rule
// itself is buildUpcoming, a pure function.

// The rule's limits (contract: listUpcomingPayments).
const (
	UpcomingDefaultDays = 30
	UpcomingMaxDays     = 62
	UpcomingMaxItems    = 200 // rows listed; more counts the rest
)

// Directions of an upcoming payment (contract).
const (
	DirectionOut      = "out"      // leaves the household
	DirectionIn       = "in"       // comes to the household
	DirectionTransfer = "transfer" // stays in it (pocket money)
)

// UpcomingPayments is …/upcoming.
type UpcomingPayments struct {
	Today      string             `json:"today"`   // YYYY-MM-DD, household time
	Through    string             `json:"through"` // today + days − 1
	Days       int                `json:"days"`
	Items      []UpcomingPayment  `json:"items"` // never nil; at most UpcomingMaxItems
	More       int                `json:"more"`  // rows beyond Items
	Currencies []UpcomingCurrency `json:"currencies"`
}

// UpcomingPayment is one row: one due date of a source, or all of its overdue
// ones.
type UpcomingPayment struct {
	Kind        string  `json:"kind"`     // Payment*
	ID          int64   `json:"id"`       // the rule, service, debt or gap
	CircleID    *int64  `json:"circleId"` // gap only
	Round       *int    `json:"round"`    // gap only
	Title       string  `json:"title"`
	Detail      *string `json:"detail"`
	Direction   string  `json:"direction"` // Direction*
	Currency    string  `json:"currency"`
	DueOn       string  `json:"dueOn"` // YYYY-MM-DD; an overdue row's oldest
	Overdue     bool    `json:"overdue"`
	Count       int     `json:"count"`       // due dates in the row
	AmountMinor *int64  `json:"amountMinor"` // one due date's; nil: unknown
}

// UpcomingCurrency is one currency's totals over every row.
type UpcomingCurrency struct {
	Currency      string `json:"currency"`
	OutMinor      int64  `json:"outMinor"`
	InMinor       int64  `json:"inMinor"`
	TransferMinor int64  `json:"transferMinor"`
	UnknownCount  int    `json:"unknownCount"`
}

// Upcoming returns the household's payments due in the next days days and the
// overdue ones (any role that reads the ledger; a child is 403; gap rows only
// for an owner or adult).
func (s *Service) Upcoming(ctx context.Context, userID, householdID int64, days int) (UpcomingPayments, error) {
	var out UpcomingPayments
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permRead)
		if err != nil {
			return err
		}
		loc := location(m.Timezone)
		w, err := newUpcomingWindow(days, s.now().In(loc))
		if err != nil {
			return err
		}
		in, err := upcomingRows(ctx, tx, m, w, loc)
		if err != nil {
			return err
		}
		out = buildUpcoming(w, in)
		return nil
	})
	return out, err
}

// upcomingWindow is the calendar of one request (civil dates, midnight UTC).
type upcomingWindow struct {
	today, through time.Time
	days           int
}

// newUpcomingWindow is the window of days days from now's date (in the
// household's location).
func newUpcomingWindow(days int, now time.Time) (upcomingWindow, error) {
	if days < 1 || days > UpcomingMaxDays {
		return upcomingWindow{}, access.Invalid("days", access.ReasonOutOfRange)
	}
	today := civil(now)
	return upcomingWindow{today: today, through: today.AddDate(0, 0, days-1), days: days}, nil
}

// months are the first days of the calendar months from today's through
// through's: at most four (62 days from 31 January reach 2 April).
func (w upcomingWindow) months() []time.Time {
	var out []time.Time
	for m := monthOf(w.today); !m.After(w.through); m = m.AddDate(0, 1, 0) {
		out = append(out, m)
	}
	return out
}

// debtsFrom is where a plan's reductions may start counting, in loc: R counts
// those after F − 1 month, and F (the latest plan date before today, or a
// later one) is never before the previous month's first day — so nothing
// before the first day of the month before that counts.
func (w upcomingWindow) debtsFrom(loc *time.Location) time.Time {
	m := monthOf(w.today).AddDate(0, -2, 0)
	return time.Date(m.Year(), m.Month(), 1, 0, 0, 0, 0, loc)
}

// monthOf is the first day of d's month (civil).
func monthOf(d time.Time) time.Time { return time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC) }

// upcomingInput is what the rule reads.
type upcomingInput struct {
	rules   []upcomingRule
	bills   []upcomingBill
	debts   []upcomingDebt
	pockets []upcomingPocket
	rounds  []upcomingRound // only for an owner or adult
}

// upcomingRule is an active recurring rule.
type upcomingRule struct {
	id       int64
	title    string
	currency string
	income   bool
	amount   *int64 // the rule's own; nil: different every time
	last     *int64 // its latest linked transaction's, in its currency; nil: none
	schedule recur.Schedule
	nextDue  time.Time
	service  *int64 // the utility service it pays
}

// upcomingBill is a service's open bill of one month.
type upcomingBill struct {
	id         int64
	title      string // the service's name
	property   string // its property's name
	currency   string
	billingDay int
	month      time.Time // the bill's month (its first day)
	amount     *int64    // its latest bill month's linked payments; nil: none
}

// upcomingDebt is an open external debt with a plan or a due date.
type upcomingDebt struct {
	id         int64
	lent       bool
	currency   string
	title      string // the counterparty's name
	detail     string // the debt's own title
	balance    int64
	openedOn   time.Time
	dueOn      *time.Time
	plan       *debtPlan
	reductions []debtReduction // with a plan: those dated from upcomingWindow.debtsFrom
}

// debtPlan is a debt's monthly payment plan.
type debtPlan struct {
	amount int64 // P
	day    int   // 1..28
}

// debtReduction is a transaction that reduced a debt.
type debtReduction struct {
	day    time.Time // civil, household time
	amount int64     // what it took off the debt (positive)
}

// upcomingPocket is a pocket money rule a reminder is sent for.
type upcomingPocket struct {
	id       int64
	child    string // the child member's name
	currency string
	amount   int64
	schedule recur.Schedule
	nextDue  time.Time
	endsOn   *time.Time
}

// upcomingRound is a round of an open gap the household takes part in.
type upcomingRound struct {
	gap, circle  int64
	title        string
	currency     string
	contribution int64
	round        int
	dueOn        time.Time
	mine         bool   // the household is the round's recipient
	label        string // the recipient's label in the circle
	payers       int    // the gap's members but the recipient
	paid         bool   // the household has a payment of the round that is not rejected
	received     int64  // the round's payments that are not rejected
}

// upcomingRows reads the window's rows (as the caller: RLS applies).
func upcomingRows(ctx context.Context, tx *store.Tx, m access.Membership, w upcomingWindow, loc *time.Location) (upcomingInput, error) {
	var (
		in  upcomingInput
		err error
	)
	hh := m.HouseholdID
	if in.rules, err = upcomingRules(ctx, tx, hh); err != nil {
		return in, err
	}
	if in.bills, err = upcomingBills(ctx, tx, hh, w); err != nil {
		return in, err
	}
	if in.debts, err = upcomingDebts(ctx, tx, hh, w, loc); err != nil {
		return in, err
	}
	if in.pockets, err = upcomingPockets(ctx, tx, hh); err != nil {
		return in, err
	}
	// The circle is the owners' and adults' (RLS shows other roles none of
	// it): a gap is not the other roles' business.
	if m.Can(access.ManageLedger) {
		in.rounds, err = upcomingRounds(ctx, tx, hh, w)
	}
	return in, err
}

func upcomingRules(ctx context.Context, tx *store.Tx, householdID int64) ([]upcomingRule, error) {
	rows, err := tx.ActiveRecurringRules(ctx, householdID)
	if err != nil {
		return nil, err
	}
	out := make([]upcomingRule, len(rows))
	for i, r := range rows {
		rule := r.RecurringRule
		out[i] = upcomingRule{
			id: rule.ID, title: rule.Title, currency: rule.Currency, income: rule.Kind == ledger.TypeIncome,
			amount: rule.AmountMinor, schedule: ledger.ScheduleOf(rule), nextDue: rule.NextDueOn, service: rule.UtilityServiceID,
		}
		if r.LastAmountMinor > 0 { // 0: never paid (a linked amount is positive)
			out[i].last = &r.LastAmountMinor
		}
	}
	return out, nil
}

// upcomingBills reads the open bills of every month of the window and, for
// their services, the latest bill month's amount and the property's name.
func upcomingBills(ctx context.Context, tx *store.Tx, householdID int64, w upcomingWindow) ([]upcomingBill, error) {
	var (
		out []upcomingBill
		ids []int64
	)
	for _, month := range w.months() {
		bills, err := tx.OpenUtilityBills(ctx, db.OpenUtilityBillsParams{HouseholdID: householdID, BillOn: month})
		if err != nil {
			return nil, err
		}
		for _, b := range bills {
			out = append(out, upcomingBill{id: b.ID, title: b.Name, currency: b.Currency, billingDay: int(b.BillingDay), month: month})
			if !slices.Contains(ids, b.ID) {
				ids = append(ids, b.ID)
			}
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	amounts, err := tx.LatestUtilityBillAmounts(ctx, db.LatestUtilityBillAmountsParams{HouseholdID: householdID, ServiceIds: ids})
	if err != nil {
		return nil, err
	}
	latest := make(map[int64]int64, len(amounts))
	for _, a := range amounts {
		latest[a.ServiceID] = a.AmountMinor
	}
	names, err := tx.UtilityPropertyNames(ctx, db.UtilityPropertyNamesParams{HouseholdID: householdID, ServiceIds: ids})
	if err != nil {
		return nil, err
	}
	property := make(map[int64]string, len(names))
	for _, n := range names {
		property[n.ServiceID] = n.PropertyName
	}
	for i := range out {
		b := &out[i]
		b.property = property[b.id]
		if v, ok := latest[b.id]; ok {
			b.amount = &v
		}
	}
	return out, nil
}

// upcomingDebts reads the debts and, when one has a plan, the reductions
// recent enough to count (upcomingWindow.debtsFrom), as civil dates in loc.
func upcomingDebts(ctx context.Context, tx *store.Tx, householdID int64, w upcomingWindow, loc *time.Location) ([]upcomingDebt, error) {
	rows, err := tx.UpcomingDebts(ctx, householdID)
	if err != nil {
		return nil, err
	}
	out := make([]upcomingDebt, len(rows))
	planned := map[int64]*upcomingDebt{}
	for i, r := range rows {
		out[i] = upcomingDebt{
			id: r.ID, lent: r.Direction == ledger.DebtLent, currency: r.Currency, title: r.CounterpartyName, detail: r.Title,
			balance: r.BalanceMinor, openedOn: r.OpenedOn, dueOn: r.DueOn,
		}
		if r.PlanAmountMinor != nil && r.PlanDay != nil { // both or neither (a check)
			out[i].plan = &debtPlan{amount: *r.PlanAmountMinor, day: int(*r.PlanDay)}
			planned[r.ID] = &out[i]
		}
	}
	if len(planned) == 0 {
		return out, nil
	}
	reductions, err := tx.UpcomingDebtReductions(ctx, db.UpcomingDebtReductionsParams{HouseholdID: householdID, FromAt: w.debtsFrom(loc)})
	if err != nil {
		return nil, err
	}
	for _, r := range reductions {
		if d := planned[r.DebtID]; d != nil {
			d.reductions = append(d.reductions, debtReduction{day: civil(r.OccurredAt.In(loc)), amount: r.AmountMinor})
		}
	}
	return out, nil
}

// upcomingPocketSQL lists the household's pocket money rules a reminder is
// sent for — the reminder's own joins and condition, so a rule that cannot be
// paid is never listed — with the child member's name.
var upcomingPocketSQL = "SELECT " + ledger.PocketRuleColumnsOf("r") + ", ch.display_name\nFROM pocket_money_rules r" +
	notify.PocketPayableSQL + "\nWHERE r.household_id = $1 AND " + notify.PocketActiveSQL + "\nORDER BY r.id"

func upcomingPockets(ctx context.Context, tx *store.Tx, householdID int64) ([]upcomingPocket, error) {
	rows, err := tx.Raw.Query(ctx, upcomingPocketSQL, householdID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []upcomingPocket
	for rows.Next() {
		var (
			r     ledger.PocketRule
			child string
		)
		if err := rows.Scan(append(ledger.PocketRuleDest(&r), &child)...); err != nil {
			return nil, err
		}
		out = append(out, upcomingPocket{
			id: r.ID, child: child, currency: r.Currency, amount: r.AmountMinor,
			schedule: r.Schedule(), nextDue: r.NextDueOn, endsOn: r.EndsOn,
		})
	}
	return out, rows.Err()
}

func upcomingRounds(ctx context.Context, tx *store.Tx, householdID int64, w upcomingWindow) ([]upcomingRound, error) {
	rows, err := tx.UpcomingGapRounds(ctx, db.UpcomingGapRoundsParams{HouseholdID: householdID, Through: w.through})
	if err != nil {
		return nil, err
	}
	out := make([]upcomingRound, len(rows))
	for i, r := range rows {
		out[i] = upcomingRound{
			gap: r.GapID, circle: r.CircleID, title: r.Title, currency: r.Currency, contribution: r.ContributionMinor,
			round: int(r.RoundNo), dueOn: r.DueOn, mine: r.RecipientID == householdID, label: r.RecipientLabel,
			payers: int(r.Payers), paid: r.Paid, received: r.ReceivedMinor,
		}
	}
	return out, nil
}

// upcomingRow is a row with its due date (civil).
type upcomingRow struct {
	UpcomingPayment
	due time.Time
}

// upcomingList gathers the rows of one window.
type upcomingList struct {
	w    upcomingWindow
	rows []upcomingRow
}

// add appends p due on due.
func (l *upcomingList) add(p UpcomingPayment, due time.Time) {
	p.DueOn, p.Overdue = due.Format(time.DateOnly), due.Before(l.w.today)
	l.rows = append(l.rows, upcomingRow{p, due})
}

// buildUpcoming applies the rule (see the top of this file) to the window's
// rows.
func buildUpcoming(w upcomingWindow, in upcomingInput) UpcomingPayments {
	l := &upcomingList{w: w}
	ruled := map[int64]bool{} // services an active expense rule pays
	for _, r := range in.rules {
		if !r.income && r.service != nil {
			ruled[*r.service] = true
		}
		l.rule(r)
	}
	for _, b := range in.bills {
		if !ruled[b.id] {
			l.bill(b)
		}
	}
	for _, d := range in.debts {
		l.debt(d)
	}
	for _, p := range in.pockets {
		l.pocket(p)
	}
	l.gaps(in.rounds)
	return l.result()
}

func (l *upcomingList) rule(r upcomingRule) {
	p := UpcomingPayment{Kind: PaymentRecurring, ID: r.id, Title: r.title, Direction: DirectionOut, Currency: r.currency, AmountMinor: r.amount}
	if r.income {
		p.Direction = DirectionIn
	}
	if p.AmountMinor == nil {
		p.AmountMinor = r.last
	}
	l.schedule(p, r.schedule, r.nextDue, nil)
}

func (l *upcomingList) pocket(r upcomingPocket) {
	p := UpcomingPayment{Kind: PaymentPocket, ID: r.id, Title: r.child, Direction: DirectionTransfer, Currency: r.currency, AmountMinor: &r.amount}
	l.schedule(p, r.schedule, r.nextDue, r.endsOn)
}

// schedule adds a rule's rows: its dates from next (moved onto the schedule)
// and never after ends (nil: none) — those before today as one overdue row,
// every one from today through through as its own.
func (l *upcomingList) schedule(p UpcomingPayment, s recur.Schedule, next time.Time, ends *time.Time) {
	if !s.Valid() { // never stored so; Next would not move on
		return
	}
	first := s.FirstOnOrAfter(next)
	overdueEnd, last := l.w.today, l.w.through // overdue: [first, overdueEnd); listed: up to last
	if ends != nil {
		if e := ends.AddDate(0, 0, 1); e.Before(overdueEnd) {
			overdueEnd = e
		}
		if ends.Before(last) {
			last = *ends
		}
	}
	if n := countDates(s, first, overdueEnd); n > 0 {
		p.Count = n
		l.add(p, first)
	}
	p.Count = 1
	from := first
	if from.Before(l.w.today) {
		from = s.FirstOnOrAfter(l.w.today)
	}
	for d := from; !d.After(last); d = s.Next(d) {
		l.add(p, d)
	}
}

// countDates is how many of the schedule's dates are in [first, end), first
// being one of them (s valid). Constant time: a rule due long ago (any date
// from 1900 can be stored) would otherwise walk every period since.
func countDates(s recur.Schedule, first, end time.Time) int {
	if !first.Before(end) {
		return 0
	}
	var n int // the dates before the one in end's period
	switch s.Frequency {
	case recur.Weekly:
		return (daysBetween(first, end) + 6) / 7 // first + 7k < end
	case recur.Monthly:
		n = (end.Year()-first.Year())*12 + int(end.Month()) - int(first.Month())
		if first.AddDate(0, n, 0).Before(end) { // its day is 1..28: no overflow into the next month
			n++
		}
	case recur.Yearly:
		n = end.Year() - first.Year()
		if first.AddDate(n, 0, 0).Before(end) {
			n++
		}
	}
	return n
}

func (l *upcomingList) bill(b upcomingBill) {
	if b.billingDay < 1 || b.billingDay > 28 || b.month.Before(monthOf(l.w.today)) {
		return // never stored so / an earlier month's bill is not looked at
	}
	due := time.Date(b.month.Year(), b.month.Month(), b.billingDay, 0, 0, 0, 0, time.UTC)
	if due.After(l.w.through) {
		return
	}
	l.add(UpcomingPayment{
		Kind: PaymentUtility, ID: b.id, Title: b.title, Detail: &b.property, Direction: DirectionOut,
		Currency: b.currency, Count: 1, AmountMinor: b.amount,
	}, due)
}

func (l *upcomingList) debt(d upcomingDebt) {
	if d.balance <= 0 {
		return
	}
	p := UpcomingPayment{Kind: PaymentDebt, ID: d.id, Title: d.title, Direction: DirectionOut, Currency: d.currency, Count: 1}
	if d.lent {
		p.Direction = DirectionIn
	}
	if d.detail != "" {
		p.Detail = &d.detail
	}
	switch {
	case d.plan != nil:
		l.debtPlan(p, d)
	case d.dueOn != nil && !d.dueOn.After(l.w.through):
		p.AmountMinor = &d.balance
		l.add(p, *d.dueOn)
	}
}

// debtPlan adds the rows of a debt's payment plan (see the top of this file).
func (l *upcomingList) debtPlan(p UpcomingPayment, d upcomingDebt) {
	plan := *d.plan
	f := planStart(d.openedOn, plan.day, l.w.today)
	cutoff := f.AddDate(0, -1, 0)
	var covering int64 // R, what is left of it
	for _, r := range d.reductions {
		if r.day.After(cutoff) {
			covering = addCapped(covering, r.amount)
		}
	}
	left := addCapped(d.balance, covering)
	for due := f; left > 0 && !due.After(l.w.through); due = due.AddDate(0, 1, 0) {
		need := min(plan.amount, left)
		left -= need
		covered := min(covering, need)
		covering -= covered
		if open := need - covered; open > 0 {
			row := p
			row.AmountMinor = &open
			l.add(row, due)
		}
	}
}

// planStart is F: the latest plan date (day day of a month, strictly after
// opened) before today, else the first one not before today.
func planStart(opened time.Time, day int, today time.Time) time.Time {
	first := time.Date(opened.Year(), opened.Month(), day, 0, 0, 0, 0, time.UTC)
	if !first.After(opened) {
		first = first.AddDate(0, 1, 0)
	}
	latest := time.Date(today.Year(), today.Month(), day, 0, 0, 0, 0, time.UTC)
	if !latest.Before(today) {
		latest = latest.AddDate(0, -1, 0)
	}
	if latest.Before(first) { // no plan date before today: the first one is not either
		return first
	}
	return latest
}

// addCapped is a + b for a, b ≥ 0, capped at MaxInt64 (sums of real amounts
// never reach it).
func addCapped(a, b int64) int64 {
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

// gaps adds the household's gap rows (rounds: any order).
func (l *upcomingList) gaps(rounds []upcomingRound) {
	oldest := map[int64]upcomingRound{} // gap → its oldest unpaid overdue round
	overdue := map[int64]int{}          // gap → how many
	for _, r := range rounds {
		switch {
		case r.dueOn.After(l.w.through): // not in the window
		case r.mine:
			if owed := r.contribution*int64(r.payers) - r.received; owed > 0 {
				l.gapRow(r, DirectionIn, nil, owed, 1)
			}
		case r.paid: // settled by the household's payment
		case r.dueOn.Before(l.w.today):
			overdue[r.gap]++
			if o, ok := oldest[r.gap]; !ok || r.dueOn.Before(o.dueOn) || (r.dueOn.Equal(o.dueOn) && r.round < o.round) {
				oldest[r.gap] = r
			}
		default:
			l.gapRow(r, DirectionOut, &r.label, r.contribution, 1)
		}
	}
	for gap, r := range oldest {
		l.gapRow(r, DirectionOut, &r.label, r.contribution, overdue[gap])
	}
}

func (l *upcomingList) gapRow(r upcomingRound, direction string, detail *string, amount int64, count int) {
	l.add(UpcomingPayment{
		Kind: PaymentGap, ID: r.gap, CircleID: &r.circle, Round: &r.round, Title: r.title, Detail: detail,
		Direction: direction, Currency: r.currency, Count: count, AmountMinor: &amount,
	}, r.dueOn)
}

// result orders the rows, lists the first UpcomingMaxItems and totals all.
func (l *upcomingList) result() UpcomingPayments {
	slices.SortFunc(l.rows, func(a, b upcomingRow) int {
		return cmp.Or(a.due.Compare(b.due), cmp.Compare(paymentRank(a.Kind), paymentRank(b.Kind)),
			cmp.Compare(a.ID, b.ID), cmp.Compare(roundOf(a.UpcomingPayment), roundOf(b.UpcomingPayment)))
	})
	n := min(len(l.rows), UpcomingMaxItems)
	out := UpcomingPayments{
		Today: l.w.today.Format(time.DateOnly), Through: l.w.through.Format(time.DateOnly), Days: l.w.days,
		Items: make([]UpcomingPayment, n), More: len(l.rows) - n, Currencies: upcomingTotals(l.rows),
	}
	for i := range out.Items {
		out.Items[i] = l.rows[i].UpcomingPayment
	}
	return out
}

func roundOf(p UpcomingPayment) int {
	if p.Round == nil {
		return 0
	}
	return *p.Round
}

// upcomingTotals are the currencies' totals over rows.
func upcomingTotals(rows []upcomingRow) []UpcomingCurrency {
	type tally struct {
		out, in, transfer u128
		unknown           int
	}
	tallies := map[string]*tally{}
	for _, r := range rows {
		t := tallies[r.Currency]
		if t == nil {
			t = &tally{}
			tallies[r.Currency] = t
		}
		if r.AmountMinor == nil {
			t.unknown++
			continue
		}
		v := widen(*r.AmountMinor, uint64(r.Count)) // both positive
		switch r.Direction {
		case DirectionOut:
			t.out = t.out.add(v)
		case DirectionIn:
			t.in = t.in.add(v)
		default:
			t.transfer = t.transfer.add(v)
		}
	}
	out := make([]UpcomingCurrency, 0, len(tallies))
	for _, code := range slices.SortedFunc(maps.Keys(tallies), compareCurrencies) {
		t := tallies[code]
		out = append(out, UpcomingCurrency{
			Currency: code, OutMinor: clampInt64(t.out.big()), InMinor: clampInt64(t.in.big()),
			TransferMinor: clampInt64(t.transfer.big()), UnknownCount: t.unknown,
		})
	}
	return out
}
