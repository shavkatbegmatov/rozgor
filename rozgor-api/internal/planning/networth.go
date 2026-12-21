package planning

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// ── Oila boyligi (analytics/net-worth) ──────────────────────────────────────
//
// What the household owns at the end of each of the last `months` calendar
// months (its time zone), per currency — currencies are never added: the
// accounts' balances plus what others owe it minus what it owes. Everything
// comes from postings (the account and debt legs); nothing is written. The
// bot's monthly report draws its «Oila boyligi» line from the same rule.
//
//   - Points: oldest first, the last one is the current month. A past month's
//     point is the end of its last day; the current month's is the end of
//     today (complete false). Transactions dated after today are in no point,
//     so the current point may differ from the accounts list (which counts
//     future-dated transactions too).
//   - accounts: every account leg of the household — archived accounts,
//     children's wallets, gap and goal accounts included (all of it is the
//     household's money or its claim). byType splits it by the account's
//     current type and always sums to accounts.
//   - Debts: the external ones only (an internal debt has no postings and
//     does not change the household's money). receivable = the lent debts'
//     debt legs; payable = −(the borrowed debts' debt legs). Both are usually
//     positive; an overpaid debt makes one negative and it is shown as it is.
//     net = accounts + receivable − payable, so lending or being repaid moves
//     money between accounts and receivable and leaves net as it was, while a
//     purchase on credit (debt_charge) or an old debt entered (debt_opening)
//     changes it. A sealed secret expense is an ordinary account leg here;
//     nothing about it is hidden or revealed (categories and secret_expenses
//     are never read).
//   - currencies: those with a non-zero component (net, accounts,
//     receivable, payable or any byType) at some point; UZS first, then by
//     code. Every month lists exactly these, in this order, zeros too.
//   - rates (display only, the client's "≈ soʻmda"): ratesDate is the latest
//     day with rates on or before the point's day (getRates' rule), rates that
//     day's rates (soʻm per unit, as getRates formats them) of the currencies
//     non-zero at the point other than UZS; one without a rate is left out.
//     No rate day: ratesDate null, rates {}. Ledger amounts are never
//     converted.
//   - months: 1 … NetWorthMaxMonths (the handler's default is
//     NetWorthDefaultMonths); outside it is 422 months: out_of_range.
//
// Two queries per call besides the membership: NetWorthMovements (the
// postings summed per currency, account type, debt direction and month; the
// history before the window as the accounts' and debts' whole sums minus the
// window's) and NetWorthRates (the rate day of every point at once). The rest
// is pure: newNetWorthWindow and buildNetWorth.

// The rule's limits (contract: getNetWorth).
const (
	NetWorthDefaultMonths = 12
	NetWorthMaxMonths     = 24
)

// netWorthFirst is the currency listed first (the contract's soʻm).
const netWorthFirst = "UZS"

// NetWorth is analytics/net-worth.
type NetWorth struct {
	AsOf       string          `json:"asOf"`       // today, YYYY-MM-DD
	Currencies []string        `json:"currencies"` // never nil
	Months     []NetWorthMonth `json:"months"`     // oldest first; the last is the current month
}

// NetWorthMonth is the position at one month's end (today for the current
// month).
type NetWorthMonth struct {
	Month     string             `json:"month"` // YYYY-MM
	Date      string             `json:"date"`  // the point's day (included), YYYY-MM-DD
	Complete  bool               `json:"complete"`
	RatesDate *string            `json:"ratesDate"` // nil: no rates at all on or before Date
	Rates     map[string]string  `json:"rates"`     // never nil
	Positions []NetWorthPosition `json:"positions"` // NetWorth.Currencies, in order
}

// NetWorthPosition is one currency at one point.
type NetWorthPosition struct {
	Currency        string         `json:"currency"`
	NetMinor        int64          `json:"netMinor"`
	AccountsMinor   int64          `json:"accountsMinor"`
	ReceivableMinor int64          `json:"receivableMinor"`
	PayableMinor    int64          `json:"payableMinor"`
	ByType          NetWorthByType `json:"byType"`
}

// NetWorthByType is the accounts' balance per account type.
type NetWorthByType struct {
	Cash    int64 `json:"cash"`
	Card    int64 `json:"card"`
	Deposit int64 `json:"deposit"`
	Ewallet int64 `json:"ewallet"`
	Other   int64 `json:"other"`
}

// NetWorth returns the household's position at the end of each of the last
// months calendar months (any role that reads the ledger; a child is 403).
// The bot's monthly report calls it as the recipient (or the acting owner,
// for a group).
func (s *Service) NetWorth(ctx context.Context, userID, householdID int64, months int) (NetWorth, error) {
	var out NetWorth
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permRead)
		if err != nil {
			return err
		}
		loc := location(m.Timezone)
		w, err := newNetWorthWindow(months, s.now().In(loc))
		if err != nil {
			return err
		}
		moves, err := tx.NetWorthMovements(ctx, db.NetWorthMovementsParams{HouseholdID: householdID, Bounds: w.bounds(loc)})
		if err != nil {
			return err
		}
		days := make([]time.Time, len(w.months))
		for i := range days {
			days[i] = w.day(i)
		}
		rates, err := tx.NetWorthRates(ctx, db.NetWorthRatesParams{Days: days, Currencies: foreignCurrencies(moves)})
		if err != nil {
			return err
		}
		out = buildNetWorth(w, moves, rates)
		return nil
	})
	return out, err
}

// compareCurrencies orders currency codes as the contract lists them: UZS
// (netWorthFirst) first, then by code.
func compareCurrencies(a, b string) int {
	switch {
	case a == b:
		return 0
	case a == netWorthFirst:
		return -1
	case b == netWorthFirst:
		return 1
	}
	return strings.Compare(a, b)
}

// foreignCurrencies are the currencies of rows other than UZS: the only ones
// a rate is read for.
func foreignCurrencies(rows []db.NetWorthMovementsRow) []string {
	out := []string{}
	for _, r := range rows {
		if r.Currency != netWorthFirst && !slices.Contains(out, r.Currency) {
			out = append(out, r.Currency)
		}
	}
	return out
}

// netWorthWindow is the calendar of one request (civil dates, midnight UTC):
// today and the window's months (their first days), oldest first — the last
// is today's month.
type netWorthWindow struct {
	today  time.Time
	months []time.Time
}

// newNetWorthWindow is the window of the last months months ending with
// now's (in the household's location).
func newNetWorthWindow(months int, now time.Time) (netWorthWindow, error) {
	if months < 1 || months > NetWorthMaxMonths {
		return netWorthWindow{}, access.Invalid("months", access.ReasonOutOfRange)
	}
	today := civil(now)
	current := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	w := netWorthWindow{today: today, months: make([]time.Time, months)}
	for i := range w.months {
		w.months[i] = current.AddDate(0, i-months+1, 0)
	}
	return w, nil
}

// day is the i-th point's day: its month's last day, today for the current
// month.
func (w netWorthWindow) day(i int) time.Time {
	if i == len(w.months)-1 {
		return w.today
	}
	return w.months[i].AddDate(0, 1, -1)
}

// bounds are NetWorthMovements' bounds in loc: each month's first instant,
// then the end of today (tomorrow's first instant).
func (w netWorthWindow) bounds(loc *time.Location) []time.Time {
	out := make([]time.Time, 0, len(w.months)+1)
	for _, m := range w.months {
		out = append(out, time.Date(m.Year(), m.Month(), 1, 0, 0, 0, 0, loc))
	}
	return append(out, time.Date(w.today.Year(), w.today.Month(), w.today.Day()+1, 0, 0, 0, 0, loc))
}

// netWorthPos is one currency's components: the accounts per type and the
// debt legs per direction (as posted: lent ones are the receivable, borrowed
// ones the payable negated).
type netWorthPos struct {
	byType         NetWorthByType
	lent, borrowed int64
}

// add books one NetWorthMovements row. An account of a type the contract
// does not name (the database allows none) counts as other, so byType still
// sums to the accounts; a row that is neither an account nor an external
// debt (none exists) is ignored.
func (p *netWorthPos) add(r db.NetWorthMovementsRow) {
	if r.AccountType == "" {
		switch r.Direction {
		case ledger.DebtLent:
			p.lent += r.AmountMinor
		case ledger.DebtBorrowed:
			p.borrowed += r.AmountMinor
		}
		return
	}
	switch r.AccountType {
	case "cash":
		p.byType.Cash += r.AmountMinor
	case "card":
		p.byType.Card += r.AmountMinor
	case "deposit":
		p.byType.Deposit += r.AmountMinor
	case "ewallet":
		p.byType.Ewallet += r.AmountMinor
	default:
		p.byType.Other += r.AmountMinor
	}
}

func (p netWorthPos) plus(q netWorthPos) netWorthPos {
	return netWorthPos{
		byType: NetWorthByType{
			Cash: p.byType.Cash + q.byType.Cash, Card: p.byType.Card + q.byType.Card, Deposit: p.byType.Deposit + q.byType.Deposit,
			Ewallet: p.byType.Ewallet + q.byType.Ewallet, Other: p.byType.Other + q.byType.Other,
		},
		lent: p.lent + q.lent, borrowed: p.borrowed + q.borrowed,
	}
}

// zero: no component is non-zero (net is their sum, so it is zero too).
func (p netWorthPos) zero() bool { return p == netWorthPos{} }

func (p netWorthPos) position(currency string) NetWorthPosition {
	t := p.byType
	accounts := t.Cash + t.Card + t.Deposit + t.Ewallet + t.Other
	return NetWorthPosition{
		Currency: currency, NetMinor: accounts + p.lent + p.borrowed, AccountsMinor: accounts,
		ReceivableMinor: p.lent, PayableMinor: -p.borrowed, ByType: t,
	}
}

// buildNetWorth assembles the points from the queries' rows (pure): bucket
// 0 is the history before the window, bucket k the window's k-th month; a
// point is the running sum through its month.
func buildNetWorth(w netWorthWindow, moves []db.NetWorthMovementsRow, rates []db.NetWorthRatesRow) NetWorth {
	n := len(w.months)
	buckets := map[string][]netWorthPos{} // currency → buckets 0 … n
	for _, r := range moves {
		if r.Bucket < 0 || int(r.Bucket) > n {
			continue
		}
		b, ok := buckets[r.Currency]
		if !ok {
			b = make([]netWorthPos, n+1)
			buckets[r.Currency] = b
		}
		b[r.Bucket].add(r)
	}
	out := NetWorth{AsOf: w.today.Format(time.DateOnly), Currencies: []string{}, Months: make([]NetWorthMonth, n)}
	points := map[string][]netWorthPos{} // currency → its position at each point
	for cur, b := range buckets {
		pts, run, seen := make([]netWorthPos, n), b[0], false
		for i := range pts {
			run = run.plus(b[i+1])
			pts[i] = run
			seen = seen || !run.zero()
		}
		if seen {
			points[cur] = pts
			out.Currencies = append(out.Currencies, cur)
		}
	}
	slices.SortFunc(out.Currencies, compareCurrencies)

	// The rate day of each point's day and that day's rates.
	type rateDay struct {
		on    string
		rates map[string]string
	}
	byDay := map[string]*rateDay{} // the point's day, YYYY-MM-DD
	for _, r := range rates {
		key := r.Day.Format(time.DateOnly)
		d, ok := byDay[key]
		if !ok {
			d = &rateDay{on: r.RateOn.Format(time.DateOnly), rates: map[string]string{}}
			byDay[key] = d
		}
		if r.Currency != "" {
			d.rates[r.Currency] = r.UzsPerUnit
		}
	}

	for i := range out.Months {
		day := w.day(i).Format(time.DateOnly)
		mo := NetWorthMonth{
			Month: w.months[i].Format(monthLayout), Date: day, Complete: i < n-1,
			Rates: map[string]string{}, Positions: make([]NetWorthPosition, 0, len(out.Currencies)),
		}
		rd := byDay[day]
		if rd != nil {
			on := rd.on
			mo.RatesDate = &on
		}
		for _, cur := range out.Currencies {
			p := points[cur][i]
			mo.Positions = append(mo.Positions, p.position(cur))
			if rd == nil || cur == netWorthFirst || p.zero() {
				continue
			}
			if rate, ok := rd.rates[cur]; ok {
				mo.Rates[cur] = rate
			}
		}
		out.Months[i] = mo
	}
	return out
}
