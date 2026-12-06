package circle

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Gaps (migrations/0009_gap.sql): a group of the circle's households agrees
// on a contribution and a period; every round each participant but the
// round's recipient pays the contribution to the recipient, who is queue[k-1]
// for round k; after everyone received once the gap is finished.
//
// A gap is a pot of kind "gap" (its id is the gap id), its participants are
// the pot's members (weight 1, there are no expenses), its settings live in
// circle_gaps and its queue in circle_gap_rounds. A payment is a transfer
// entry of the pot with its round (gap_round): it is confirmed, rejected,
// corrected and deleted exactly as any pot transfer. It is never an expense
// or an income in the household's ledger; a household may record it there as
// a transfer through its gap account (gap_ledger.go). Nothing is written by itself:
// reminders remind, the "round paid" notice informs.
//
// The gap's calendar ("today": which round is current, which are locked) runs
// in GapZone. Reminders fire in each payer household's own time zone.

// Gap periods.
const (
	PeriodMonthly = "monthly"
	PeriodWeekly  = "weekly"
)

// Round states (the contract's GapRoundSummary.state).
const (
	RoundPaid     = "paid"     // every payer's payment is confirmed
	RoundCurrent  = "current"  // the nearest round due today or later
	RoundOverdue  = "overdue"  // past its due date, not fully paid
	RoundUpcoming = "upcoming" // later rounds
)

// Payment statuses of a payer in a round (GapPayment.status).
const (
	PaymentNone = "none"
)

// Bounds of a gap.
const (
	MinGapParticipants = 2
	MaxGapParticipants = 30
	MaxGapDay          = 28 // a monthly gap's day: every month has it
	MaxRemindDays      = 14
	// MaxRemindDaysWeekly: a weekly gap's reminder comes after the previous
	// round's due date.
	MaxRemindDaysWeekly = 6
	DefaultRemindDays   = 3
	// GapZone is the time zone of the gap's calendar.
	GapZone = defaultZone
)

// Validation and conflict reasons of gaps.
const (
	ReasonDayAfter28 = "day_after_28" // startsOn of a monthly gap: the day must be 1..28
	ReasonLocked     = "locked"       // queue: a locked round's recipient would change
	ReasonRecipient  = "recipient"    // fromHouseholdId: the round's recipient pays nobody
	// ConflictGap (details.reason of a 409): a generic pot operation that a
	// gap does not take (its entries come from createGapPayment, its
	// settings from updateGap), or leaving a circle while in an open gap.
	ConflictGap = "gap"
	// ConflictAlreadyPaid: a rejected payment cannot be asked again while the
	// household has another (not rejected) payment for the same round.
	ConflictAlreadyPaid = "already_paid"
	// ConflictRecipientChanged: the round's recipient is no longer the one
	// the payer was shown (the queue moved): nothing is recorded.
	ConflictRecipientChanged = "recipient_changed"
	// ConflictUnfinished: a gap with payments is closed only once every round
	// is fully paid (closing it earlier would drop what the early
	// recipients still owe); a gap without payments may be cancelled.
	ConflictUnfinished = "unfinished"
)

// Gap is the contract's Gap.
type Gap struct {
	ID                   int64         `json:"id"`
	Title                string        `json:"title"`
	Currency             string        `json:"currency"`
	Note                 string        `json:"note"`
	ContributionMinor    int64         `json:"contributionMinor"`
	Period               string        `json:"period"`
	StartsOn             Date          `json:"startsOn"`
	RemindDaysBefore     int           `json:"remindDaysBefore"`
	Participants         int           `json:"participants"`
	PotMinor             int64         `json:"potMinor"`
	CurrentRound         *int          `json:"currentRound"`
	Current              *RoundSummary `json:"current"`
	PaidRounds           int           `json:"paidRounds"`
	Finished             bool          `json:"finished"`
	Closed               bool          `json:"closed"`
	CreatedByHouseholdID int64         `json:"createdByHouseholdId"`
	CreatedAt            time.Time     `json:"createdAt"`
	// The circle, for callers that list gaps of several circles (the bot).
	CircleID   int64  `json:"-"`
	CircleName string `json:"-"`
}

// RoundSummary is the contract's GapRoundSummary.
type RoundSummary struct {
	Round                int    `json:"round"`
	RecipientHouseholdID int64  `json:"recipientHouseholdId"`
	DueOn                Date   `json:"dueOn"`
	State                string `json:"state"`
	Payers               int    `json:"payers"`
	ConfirmedCount       int    `json:"confirmedCount"`
	PendingCount         int    `json:"pendingCount"`
	ExpectedMinor        int64  `json:"expectedMinor"`
	ConfirmedMinor       int64  `json:"confirmedMinor"`
}

// Round is the contract's GapRound.
type Round struct {
	RoundSummary
	Locked   bool      `json:"locked"`
	Payments []Payment `json:"payments"`
}

// Payment is the contract's GapPayment: one payer household in one round.
type Payment struct {
	HouseholdID int64      `json:"householdId"`
	Status      string     `json:"status"`
	EntryID     *int64     `json:"entryId"`
	AmountMinor *int64     `json:"amountMinor"`
	OccurredOn  *Date      `json:"occurredOn"`
	UpdatedAt   *time.Time `json:"updatedAt"`
	CanPay      bool       `json:"canPay"`
	CanConfirm  bool       `json:"canConfirm"`
}

// GapDetail is the contract's GapDetail.
type GapDetail struct {
	Gap
	Rounds []Round `json:"rounds"`
	// LedgerAccounts: the gap accounts of the caller's households (filled by
	// gapDetailTx; empty elsewhere).
	LedgerAccounts []GapLedgerAccount `json:"ledgerAccounts"`
}

// GapCreate is a request to open a gap.
type GapCreate struct {
	Title             string
	HouseholdID       int64  // on whose behalf
	Currency          string // "": the household's base currency
	Note              string
	ContributionMinor int64
	Period            string // "": monthly
	StartsOn          time.Time
	RemindDaysBefore  *int    // nil: DefaultRemindDays
	Queue             []int64 // the recipients in round order
}

// GapPatch changes a gap; nil = unchanged. Queue is the whole new order.
type GapPatch struct {
	Title            *string
	Note             *string
	RemindDaysBefore *int
	Queue            *[]int64
	Closed           *bool
}

// Empty reports whether the patch changes nothing.
func (p GapPatch) Empty() bool {
	return p.Title == nil && p.Note == nil && p.RemindDaysBefore == nil && p.Queue == nil && p.Closed == nil
}

// GapPay records a payer household's payment of a round. A gap contribution
// is not an expense, nor is the pot received an income (CLAUDE.md, debts:
// lending is not spending); Record writes it into the household's ledger as a
// transfer to its gap account instead (gap_ledger.go).
type GapPay struct {
	Round           int
	FromHouseholdID int64
	// ToHouseholdID is the recipient the payer was shown; another recipient
	// now (the queue moved) is ConflictRecipientChanged.
	ToHouseholdID int64
	OccurredOn    *time.Time
	Note          string
	ClientID      string
	Source        string // ledger.SourceApp (default) or ledger.SourceBot
	Record        *GapRecord
}

// DueOn is the due date of round k (1-based) of a gap starting on startsOn.
func DueOn(startsOn time.Time, period string, k int) time.Time {
	y, m, d := startsOn.Date()
	start := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	if period == PeriodWeekly {
		return start.AddDate(0, 0, 7*(k-1))
	}
	return start.AddDate(0, k-1, 0) // the day is at most 28: no month overflows
}

// ── State ───────────────────────────────────────────────────────────────────

type gapRound struct {
	no        int
	household int64 // the recipient
	dueOn     time.Time
}

type gapPayment struct {
	id         int64
	round      int
	from       int64
	amount     int64
	status     string
	occurredOn time.Time
	updatedAt  time.Time
}

// gapState is a gap pot with its settings, queue and payments.
type gapState struct {
	pot          db.CirclePot
	contribution int64
	period       string
	remind       int
	rounds       []gapRound     // by round number
	members      []int64        // participants (pot members) by household id
	payments     []gapPayment   // by round, payer, id
	used         map[int]bool   // rounds with any entry (any status)
	stats        map[int][2]int // round → confirmed, pending
}

// loadGaps reads the gap state of pots (all of kind gap) in four queries.
func loadGaps(ctx context.Context, tx *store.Tx, pots []db.CirclePot) (map[int64]*gapState, error) {
	out := make(map[int64]*gapState, len(pots))
	ids := make([]int64, len(pots))
	for i, p := range pots {
		ids[i] = p.ID
		out[p.ID] = &gapState{pot: p, used: map[int]bool{}, stats: map[int][2]int{}}
	}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Raw.Query(ctx, `SELECT pot_id, contribution_minor, period, remind_days_before
		FROM circle_gaps WHERE pot_id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var g gapState
		if err := rows.Scan(&id, &g.contribution, &g.period, &g.remind); err != nil {
			rows.Close()
			return nil, err
		}
		if s := out[id]; s != nil {
			s.contribution, s.period, s.remind = g.contribution, g.period, g.remind
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.Raw.Query(ctx, `SELECT pot_id, round_no, household_id, due_on
		FROM circle_gap_rounds WHERE pot_id = ANY($1) ORDER BY pot_id, round_no`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var r gapRound
		var no int32
		if err := rows.Scan(&id, &no, &r.household, &r.dueOn); err != nil {
			rows.Close()
			return nil, err
		}
		r.no = int(no)
		if s := out[id]; s != nil {
			s.rounds = append(s.rounds, r)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	ms, err := tx.PotMembers(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, m := range ms {
		if s := out[m.PotID]; s != nil {
			s.members = append(s.members, m.HouseholdID)
		}
	}
	rows, err = tx.Raw.Query(ctx, `SELECT id, pot_id, gap_round, from_household_id, amount_minor, confirm_status,
		       occurred_on, updated_at
		FROM circle_pot_entries WHERE pot_id = ANY($1) AND gap_round IS NOT NULL
		ORDER BY pot_id, gap_round, from_household_id, id`, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var potID int64
		var p gapPayment
		var round int32
		if err := rows.Scan(&p.id, &potID, &round, &p.from, &p.amount, &p.status, &p.occurredOn, &p.updatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		p.round = int(round)
		s := out[potID]
		if s == nil {
			continue
		}
		s.payments = append(s.payments, p)
		s.used[p.round] = true
		st := s.stats[p.round]
		switch p.status {
		case StatusConfirmed:
			st[0]++
		case StatusPending:
			st[1]++
		}
		s.stats[p.round] = st
	}
	rows.Close()
	return out, rows.Err()
}

func loadGap(ctx context.Context, tx *store.Tx, pot db.CirclePot) (*gapState, error) {
	m, err := loadGaps(ctx, tx, []db.CirclePot{pot})
	if err != nil {
		return nil, err
	}
	return m[pot.ID], nil
}

// getGapPot reads a pot that is a gap, or access.ErrNotFound.
func getGapPot(ctx context.Context, tx *store.Tx, circleID, gapID int64) (db.CirclePot, error) {
	p, err := getPot(ctx, tx, circleID, gapID)
	if err == nil && p.Kind != KindGap {
		return p, access.ErrNotFound
	}
	return p, err
}

func gapToday(now time.Time) time.Time { return civil(now, location(GapZone)) }

func (g *gapState) payers() int { return len(g.members) - 1 }

// current is the nearest round due today or later (0: none).
func (g *gapState) current(today time.Time) int {
	for _, r := range g.rounds {
		if !r.dueOn.Before(today) {
			return r.no
		}
	}
	return 0
}

// locked: the round's recipient no longer changes (due today or earlier, or
// with an entry of any status).
func (g *gapState) locked(r gapRound, today time.Time) bool {
	return !r.dueOn.After(today) || g.used[r.no]
}

func (g *gapState) summary(r gapRound, current int, today time.Time) RoundSummary {
	st := g.stats[r.no]
	payers := g.payers()
	out := RoundSummary{
		Round: r.no, RecipientHouseholdID: r.household, DueOn: Date{r.dueOn}, Payers: payers,
		ConfirmedCount: st[0], PendingCount: st[1],
		ExpectedMinor: g.contribution * int64(payers), ConfirmedMinor: g.contribution * int64(st[0]),
	}
	switch {
	case payers > 0 && st[0] >= payers:
		out.State = RoundPaid
	case r.no == current:
		out.State = RoundCurrent
	case r.dueOn.Before(today):
		out.State = RoundOverdue
	default:
		out.State = RoundUpcoming
	}
	return out
}

func (g *gapState) out(today time.Time, sc *scope) Gap {
	payers := g.payers()
	out := Gap{
		ID: g.pot.ID, Title: g.pot.Title, Currency: g.pot.Currency, Note: g.pot.Note,
		ContributionMinor: g.contribution, Period: g.period, StartsOn: Date{g.pot.StartsOn},
		RemindDaysBefore: g.remind, Participants: len(g.members), PotMinor: g.contribution * int64(max(payers, 0)),
		Closed: g.pot.ClosedAt != nil, CreatedByHouseholdID: g.pot.CreatedByHousehold, CreatedAt: g.pot.CreatedAt.UTC(),
		CircleID: g.pot.CircleID, CircleName: sc.circle.Name,
	}
	cur := g.current(today)
	for _, r := range g.rounds {
		s := g.summary(r, cur, today)
		if s.State == RoundPaid {
			out.PaidRounds++
		}
		if r.no == cur {
			n := cur
			out.CurrentRound = &n
			out.Current = &s
		}
	}
	out.Finished = len(g.rounds) > 0 && out.PaidRounds == len(g.rounds)
	return out
}

// detail is the gap with every round and every payer's payment, as the
// caller may act on them.
func (g *gapState) detail(today time.Time, sc *scope) GapDetail {
	out := GapDetail{Gap: g.out(today, sc), Rounds: make([]Round, 0, len(g.rounds)), LedgerAccounts: []GapLedgerAccount{}}
	cur := g.current(today)
	writable := g.pot.ClosedAt == nil && sc.circle.ArchivedAt == nil
	decidable := sc.circle.ArchivedAt == nil
	// The payment shown per (round, payer): the one not rejected, else the
	// latest rejected one.
	shown := map[[2]int64]gapPayment{}
	for _, p := range g.payments {
		k := [2]int64{int64(p.round), p.from}
		if prev, ok := shown[k]; ok && prev.status != StatusRejected {
			continue
		}
		shown[k] = p
	}
	for _, r := range g.rounds {
		rd := Round{RoundSummary: g.summary(r, cur, today), Locked: g.locked(r, today), Payments: []Payment{}}
		for _, h := range g.queue() {
			if h == r.household {
				continue
			}
			pm := Payment{HouseholdID: h, Status: PaymentNone}
			if p, ok := shown[[2]int64{int64(r.no), h}]; ok {
				id, amount, on, at := p.id, p.amount, Date{p.occurredOn}, p.updatedAt.UTC()
				pm.Status, pm.EntryID, pm.AmountMinor, pm.OccurredOn, pm.UpdatedAt = p.status, &id, &amount, &on, &at
				pm.CanConfirm = p.status == StatusPending && decidable && sc.mine(r.household)
			}
			pm.CanPay = writable && sc.mine(h) && (pm.Status == PaymentNone || pm.Status == StatusRejected)
			rd.Payments = append(rd.Payments, pm)
		}
		out.Rounds = append(out.Rounds, rd)
	}
	return out
}

// closable: every round is fully paid (finished), or no round has a payment
// that is not rejected (a cancellation). In between, closing would drop what
// the early recipients still owe the later ones.
func (g *gapState) closable() bool {
	finished := len(g.rounds) > 0
	for _, r := range g.rounds {
		if g.payers() < 1 || g.stats[r.no][0] < g.payers() {
			finished = false
		}
	}
	if finished {
		return true
	}
	for _, p := range g.payments {
		if p.status != StatusRejected {
			return false
		}
	}
	return true
}

// queue is the recipients in round order.
func (g *gapState) queue() []int64 {
	out := make([]int64, len(g.rounds))
	for i, r := range g.rounds {
		out[i] = r.household
	}
	return out
}

func (g *gapState) round(k int) (gapRound, bool) {
	if k < 1 || k > len(g.rounds) {
		return gapRound{}, false
	}
	return g.rounds[k-1], true
}

func (g *gapState) member(h int64) bool {
	for _, m := range g.members {
		if m == h {
			return true
		}
	}
	return false
}

// ── Reading ─────────────────────────────────────────────────────────────────

// ListGaps returns the circle's gaps: state open (default), closed or all.
func (s *Service) ListGaps(ctx context.Context, userID, circleID int64, state string) ([]Gap, error) {
	out := []Gap{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		switch state {
		case "":
			state = "open"
		case "open", "closed", "all":
		default:
			return access.Invalid("state", httpx.ReasonInvalid)
		}
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		out, err = s.gapsOf(ctx, tx, sc, state)
		return err
	})
	return out, err
}

func (s *Service) gapsOf(ctx context.Context, tx *store.Tx, sc *scope, state string) ([]Gap, error) {
	pots, err := tx.ListPots(ctx, db.ListPotsParams{CircleID: sc.circle.ID, State: state})
	if err != nil {
		return nil, err
	}
	var gaps []db.CirclePot
	for _, p := range pots {
		if p.Kind == KindGap {
			gaps = append(gaps, p)
		}
	}
	st, err := loadGaps(ctx, tx, gaps)
	if err != nil {
		return nil, err
	}
	today := gapToday(s.now())
	out := make([]Gap, 0, len(gaps))
	for _, p := range gaps {
		out = append(out, st[p.ID].out(today, sc))
	}
	return out, nil
}

// OpenGaps returns the open gaps of every circle the caller sees that is not
// archived, with their rounds (the bot's /gap), circle by circle.
func (s *Service) OpenGaps(ctx context.Context, userID int64) ([]GapDetail, error) {
	out := []GapDetail{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		cs, err := tx.ListMyCircles(ctx)
		if err != nil {
			return err
		}
		today := gapToday(s.now())
		for _, c := range cs {
			if c.ArchivedAt != nil {
				continue
			}
			sc, err := loadScope(ctx, tx, c.ID)
			if err != nil {
				return err
			}
			pots, err := tx.ListPots(ctx, db.ListPotsParams{CircleID: c.ID, State: "open"})
			if err != nil {
				return err
			}
			var gaps []db.CirclePot
			for _, p := range pots {
				if p.Kind == KindGap {
					gaps = append(gaps, p)
				}
			}
			st, err := loadGaps(ctx, tx, gaps)
			if err != nil {
				return err
			}
			for _, p := range gaps {
				out = append(out, st[p.ID].detail(today, sc))
			}
		}
		return nil
	})
	return out, err
}

// GetGap returns a gap with every round and payment.
func (s *Service) GetGap(ctx context.Context, userID, circleID, gapID int64) (GapDetail, error) {
	var out GapDetail
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		pot, err := getGapPot(ctx, tx, circleID, gapID)
		if err != nil {
			return err
		}
		out, err = s.gapDetailTx(ctx, tx, sc, pot)
		return err
	})
	return out, err
}

func (s *Service) gapDetailTx(ctx context.Context, tx *store.Tx, sc *scope, pot db.CirclePot) (GapDetail, error) {
	g, err := loadGap(ctx, tx, pot)
	if err != nil {
		return GapDetail{}, err
	}
	out := g.detail(gapToday(s.now()), sc)
	if out.LedgerAccounts, err = gapLedgerAccounts(ctx, tx, pot.ID); err != nil {
		return GapDetail{}, err
	}
	return out, nil
}

// ── Creating and changing ───────────────────────────────────────────────────

// checkQueue validates a queue: 2..30 distinct households, each active in the
// circle (one that is not: access.ErrNotFound).
func checkQueue(f access.Fields, sc *scope, queue []int64) error {
	if len(queue) < MinGapParticipants || len(queue) > MaxGapParticipants {
		f.Set("queue", access.ReasonOutOfRange)
		return nil
	}
	seen := map[int64]bool{}
	for _, h := range queue {
		if seen[h] {
			f.Set("queue", ReasonDuplicate)
			return nil
		}
		seen[h] = true
	}
	for _, h := range queue {
		if !sc.active(h) {
			return access.ErrNotFound
		}
	}
	return nil
}

// validRemind: 0..MaxRemindDays, and for a weekly gap below the period
// (MaxRemindDaysWeekly), so a round's reminder never comes before the
// previous round is due.
func validRemind(f access.Fields, v int, period string) {
	limit := MaxRemindDays
	if period == PeriodWeekly {
		limit = MaxRemindDaysWeekly
	}
	if v < 0 || v > limit {
		f.Set("remindDaysBefore", access.ReasonOutOfRange)
	}
}

// CreateGap opens a gap on behalf of in.HouseholdID (a household of the circle
// the caller is an owner or adult of; it need not take part). A gap counts
// against access.LimitOpenPots; an archived circle takes none (422 archived).
func (s *Service) CreateGap(ctx context.Context, userID, circleID int64, in GapCreate) (GapDetail, error) {
	var out GapDetail
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		// The circle lock (as Leave takes it), then the scope again.
		if err := lockCircle(ctx, tx, circleID); err != nil {
			return err
		}
		if sc, err = loadScope(ctx, tx, circleID); err != nil {
			return err
		}
		if err := sc.actFor(in.HouseholdID); err != nil {
			return err
		}
		m, err := acting(ctx, tx, userID, in.HouseholdID)
		if err != nil {
			return err
		}
		if sc.circle.ArchivedAt != nil {
			return access.Archived("circleId")
		}
		f := access.Fields{}
		title := cleanName(f, "title", in.Title)
		note := cleanNote(f, "note", in.Note)
		currency := in.Currency
		if currency == "" {
			currency = m.BaseCurrency
		} else if !validCurrency(currency) {
			f.Set("currency", httpx.ReasonInvalid)
		}
		period := in.Period
		switch period {
		case "":
			period = PeriodMonthly
		case PeriodMonthly, PeriodWeekly:
		default:
			f.Set("period", httpx.ReasonInvalid)
		}
		switch {
		case !validDate(in.StartsOn):
			f.Set("startsOn", access.ReasonOutOfRange)
		case period == PeriodMonthly && in.StartsOn.Day() > MaxGapDay:
			f.Set("startsOn", ReasonDayAfter28)
		}
		remind := DefaultRemindDays
		if in.RemindDaysBefore != nil {
			remind = *in.RemindDaysBefore
			validRemind(f, remind, period)
		}
		if err := checkQueue(f, sc, in.Queue); err != nil {
			return err
		}
		n := int64(len(in.Queue))
		if in.ContributionMinor < 1 || in.ContributionMinor > MaxAmountMinor ||
			(n >= MinGapParticipants && in.ContributionMinor > MaxPotSum/(n*(n-1))) {
			f.Set("contributionMinor", access.ReasonOutOfRange)
		}
		if err := f.Err(); err != nil {
			return err
		}
		if err := access.Reserve(ctx, tx, circleID, access.LimitOpenPots); err != nil {
			return err
		}
		y, mo, d := in.StartsOn.Date()
		startsOn := time.Date(y, mo, d, 0, 0, 0, 0, time.UTC)
		id, err := tx.InsertPot(ctx, db.InsertPotParams{
			CircleID: circleID, Kind: KindGap, Title: title, Currency: currency, Note: note,
			StartsOn: startsOn, CreatedByHousehold: in.HouseholdID, CreatedBy: userID,
		})
		if err != nil {
			return err
		}
		for _, h := range sortedIDs(in.Queue) {
			if err := tx.InsertPotMember(ctx, db.InsertPotMemberParams{PotID: id, CircleID: circleID, HouseholdID: h, Weight: 1}); err != nil {
				return err
			}
		}
		if _, err := tx.Raw.Exec(ctx, `INSERT INTO circle_gaps (pot_id, circle_id, contribution_minor, period, remind_days_before)
			VALUES ($1, $2, $3, $4, $5)`, id, circleID, in.ContributionMinor, period, remind); err != nil {
			return err
		}
		for i, h := range in.Queue {
			if err := insertRound(ctx, tx, id, circleID, i+1, h, DueOn(startsOn, period, i+1)); err != nil {
				return err
			}
		}
		pot, err := getPot(ctx, tx, circleID, id)
		if err != nil {
			return err
		}
		out, err = s.gapDetailTx(ctx, tx, sc, pot)
		return err
	})
	return out, err
}

func insertRound(ctx context.Context, tx *store.Tx, potID, circleID int64, no int, household int64, dueOn time.Time) error {
	_, err := tx.Raw.Exec(ctx, `INSERT INTO circle_gap_rounds (pot_id, circle_id, round_no, household_id, due_on)
		VALUES ($1, $2, $3, $4, $5)`, potID, circleID, no, household, dueOn)
	return err
}

func sortedIDs(ids []int64) []int64 {
	out := append([]int64(nil), ids...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// UpdateGap edits, reorders, closes or reopens a gap (an owner or adult of
// the household that opened it, or the circle admin). Queue is the whole new
// order of the same households; only rounds that are not locked may get
// another recipient (422 queue locked). A closed gap is read-only (422
// archived gapId) except for reopening, which needs every participant still
// in the circle (409 member_left) and counts against access.LimitOpenPots.
func (s *Service) UpdateGap(ctx context.Context, userID, circleID, gapID int64, p GapPatch) (GapDetail, error) {
	var out GapDetail
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		pot, err := getGapPot(ctx, tx, circleID, gapID)
		if err != nil {
			return err
		}
		if !sc.circle.IAmAdmin && !sc.mine(pot.CreatedByHousehold) {
			return access.ErrForbidden
		}
		// Circle lock, then pot lock (the order Leave takes them), then the
		// scope and the gap as they are now.
		if err := lockCircle(ctx, tx, circleID); err != nil {
			return err
		}
		if err := lockPot(ctx, tx, gapID); err != nil {
			return err
		}
		if sc, err = loadScope(ctx, tx, circleID); err != nil {
			return err
		}
		if pot, err = getGapPot(ctx, tx, circleID, gapID); err != nil {
			return err
		}
		if !sc.circle.IAmAdmin && !sc.mine(pot.CreatedByHousehold) {
			return access.ErrForbidden
		}
		g, err := loadGap(ctx, tx, pot)
		if err != nil {
			return err
		}
		if pot.ClosedAt != nil {
			if p.Title != nil || p.Note != nil || p.RemindDaysBefore != nil || p.Queue != nil || p.Closed == nil {
				return access.Archived("gapId")
			}
			if !*p.Closed {
				for _, h := range g.members {
					if !sc.active(h) {
						return access.Conflict(ReopenMemberLeft)
					}
				}
			}
		}
		f := access.Fields{}
		next := db.UpdatePotParams{Title: pot.Title, Note: pot.Note, Closed: pot.ClosedAt != nil, ID: gapID, CircleID: circleID}
		if p.Title != nil {
			next.Title = cleanName(f, "title", *p.Title)
		}
		if p.Note != nil {
			next.Note = cleanNote(f, "note", *p.Note)
		}
		if p.Closed != nil {
			next.Closed = *p.Closed
		}
		if p.RemindDaysBefore != nil {
			validRemind(f, *p.RemindDaysBefore, g.period)
		}
		var moves []gapRound // rounds that get another recipient
		if p.Queue != nil {
			q := *p.Queue
			current := g.queue()
			switch {
			case len(q) != len(current):
				f.Set("queue", ReasonNotMember)
			default:
				seen := map[int64]bool{}
				for _, h := range q {
					switch {
					case seen[h]:
						f.Set("queue", ReasonDuplicate)
					case !g.member(h):
						f.Set("queue", ReasonNotMember)
					}
					seen[h] = true
				}
			}
			if f.Err() == nil {
				today := gapToday(s.now())
				for i, r := range g.rounds {
					if q[i] == r.household {
						continue
					}
					if g.locked(r, today) {
						f.Set("queue", ReasonLocked)
						break
					}
					moves = append(moves, gapRound{no: r.no, household: q[i], dueOn: r.dueOn})
				}
			}
		}
		if err := f.Err(); err != nil {
			return err
		}
		if pot.ClosedAt != nil && !next.Closed {
			if err := access.Reserve(ctx, tx, circleID, access.LimitOpenPots); err != nil {
				return err
			}
		}
		if pot.ClosedAt == nil && next.Closed && !g.closable() {
			return access.Conflict(ConflictUnfinished)
		}
		if _, err := tx.UpdatePot(ctx, next); err != nil {
			return err
		}
		if p.RemindDaysBefore != nil {
			if _, err := tx.Raw.Exec(ctx, `UPDATE circle_gaps SET remind_days_before = $1 WHERE pot_id = $2`,
				*p.RemindDaysBefore, gapID); err != nil {
				return err
			}
		}
		if len(moves) > 0 {
			// The moved rounds go first, then come back with their new
			// recipients (each household receives once: a unique key).
			nos := make([]int32, len(moves))
			for i, r := range moves {
				nos[i] = int32(r.no)
			}
			if _, err := tx.Raw.Exec(ctx, `DELETE FROM circle_gap_rounds WHERE pot_id = $1 AND round_no = ANY($2)`,
				gapID, nos); err != nil {
				return err
			}
			for _, r := range moves {
				if err := insertRound(ctx, tx, gapID, circleID, r.no, r.household, r.dueOn); err != nil {
					return err
				}
			}
		}
		if pot, err = getPot(ctx, tx, circleID, gapID); err != nil {
			return err
		}
		out, err = s.gapDetailTx(ctx, tx, sc, pot)
		return err
	})
	return out, err
}

// ── Paying ──────────────────────────────────────────────────────────────────

// existingPayment is the household's payment of the round that is not
// rejected (0: none).
func existingPayment(ctx context.Context, tx *store.Tx, potID int64, round int, from int64) (int64, error) {
	var id int64
	err := tx.Raw.QueryRow(ctx, `SELECT id FROM circle_pot_entries
		WHERE pot_id = $1 AND gap_round = $2 AND from_household_id = $3 AND confirm_status <> 'rejected'
		ORDER BY id LIMIT 1`, potID, round, from).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}

// PayRound records that in.FromHouseholdID (a participant the caller is an
// owner or adult of) paid round in.Round: a transfer of the contribution to
// the round's recipient, awaiting its confirmation like any pot transfer.
// At most one payment per household and round that is not rejected: an
// existing one is returned (created false) whoever of the household recorded
// it. A closed gap is 422 archived gapId. in.ToHouseholdID is the recipient
// the payer was shown: when the queue moved since, nothing is recorded
// (ConflictRecipientChanged).
func (s *Service) PayRound(ctx context.Context, userID, circleID, gapID int64, in GapPay) (out Entry, created bool, err error) {
	err = s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		pot, err := getGapPot(ctx, tx, circleID, gapID)
		if err != nil {
			return err
		}
		if err := sc.actFor(in.FromHouseholdID); err != nil {
			return err
		}
		if err := lockPot(ctx, tx, gapID); err != nil {
			return err
		}
		if sc, err = loadScope(ctx, tx, circleID); err != nil {
			return err
		}
		if pot, err = getGapPot(ctx, tx, circleID, gapID); err != nil {
			return err
		}
		if err := sc.actFor(in.FromHouseholdID); err != nil {
			return err
		}
		g, err := loadGap(ctx, tx, pot)
		if err != nil {
			return err
		}
		r, ok := g.round(in.Round)
		f := access.Fields{}
		switch {
		case !ok:
			f.Set("round", access.ReasonOutOfRange)
		case !g.member(in.FromHouseholdID):
			f.Set("fromHouseholdId", ReasonNotMember)
		case r.household == in.FromHouseholdID:
			f.Set("fromHouseholdId", ReasonRecipient)
		}
		if in.ToHouseholdID <= 0 {
			f.Set("toHouseholdId", httpx.ReasonRequired)
		}
		if err := f.Err(); err != nil {
			return err
		}
		if pot.ClosedAt != nil {
			return access.Archived("gapId")
		}
		// Read under the pot lock, which a queue change takes too: the
		// recipient the payer saw is still the round's.
		if r.household != in.ToHouseholdID {
			return access.Conflict(ConflictRecipientChanged)
		}
		existing, err := existingPayment(ctx, tx, gapID, in.Round, in.FromHouseholdID)
		if err != nil {
			return err
		}
		if existing != 0 {
			e, err := getEntry(ctx, tx, circleID, gapID, existing)
			if err != nil {
				return err
			}
			out, err = oneOut(ctx, tx, sc, pot, e)
			return err
		}
		to := r.household
		out, created, err = s.createEntry(ctx, tx, userID, circleID, gapID, EntryCreate{
			Kind: KindTransfer, FromHouseholdID: in.FromHouseholdID, ToHouseholdID: &to, AmountMinor: g.contribution,
			OccurredOn: in.OccurredOn, Note: in.Note, ClientID: in.ClientID, Source: in.Source,
			gapRound: in.Round, gapRecord: in.Record,
		})
		return err
	})
	if err != nil {
		return Entry{}, false, err
	}
	return out, created, nil
}

// insertGapEntry is InsertPotEntry with the payment's round.
func insertGapEntry(ctx context.Context, tx *store.Tx, p db.InsertPotEntryParams, round int) (db.CirclePotEntry, error) {
	var e db.CirclePotEntry
	err := tx.Raw.QueryRow(ctx, `INSERT INTO circle_pot_entries (pot_id, circle_id, kind, from_household_id, to_household_id,
		  amount_minor, currency, occurred_on, note, confirm_status, client_id, created_by, gap_round)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
		ON CONFLICT (pot_id, created_by, client_id) WHERE client_id IS NOT NULL DO NOTHING
		RETURNING id, pot_id, circle_id, kind, from_household_id, to_household_id, amount_minor, currency, occurred_on,
		  note, confirm_status, confirm_decided_at, client_id, created_by, created_at, updated_at`,
		p.PotID, p.CircleID, p.Kind, p.FromHouseholdID, p.ToHouseholdID, p.AmountMinor, p.Currency, p.OccurredOn,
		p.Note, p.ConfirmStatus, p.ClientID, p.CreatedBy, round,
	).Scan(&e.ID, &e.PotID, &e.CircleID, &e.Kind, &e.FromHouseholdID, &e.ToHouseholdID, &e.AmountMinor, &e.Currency,
		&e.OccurredOn, &e.Note, &e.ConfirmStatus, &e.ConfirmDecidedAt, &e.ClientID, &e.CreatedBy, &e.CreatedAt, &e.UpdatedAt)
	return e, err
}

// boundsOf checks the pot's sum bound after a write: checkBounds, or for a
// gap checkGapBounds.
func boundsOf(ctx context.Context, tx *store.Tx, pot db.CirclePot) error {
	if pot.Kind == KindGap {
		return checkGapBounds(ctx, tx, pot.ID)
	}
	return checkBounds(ctx, tx, pot.ID)
}

// checkGapBounds is checkBounds for a gap, over the payments that are not
// rejected only: those are at most one per payer and round, each the
// contribution, and CreateGap bounded contribution × n × (n − 1) by
// MaxPotSum — so the bound always holds for them, and rejected payments
// (which count in no sum) can never make the last ones fail.
func checkGapBounds(ctx context.Context, tx *store.Tx, potID int64) error {
	var ok bool
	if err := tx.Raw.QueryRow(ctx, `SELECT COALESCE(SUM(amount_minor), 0) <= $1::bigint FROM circle_pot_entries
		WHERE pot_id = $2 AND confirm_status <> 'rejected'`, MaxPotSum, potID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return access.Invalid("amountMinor", access.ReasonOutOfRange)
	}
	return nil
}

// gapRoundOf is the round of a gap payment (0: not a gap payment).
func gapRoundOf(ctx context.Context, tx *store.Tx, entryID int64) (int, error) {
	var round *int32
	err := tx.Raw.QueryRow(ctx, `SELECT gap_round FROM circle_pot_entries WHERE id = $1`, entryID).Scan(&round)
	if errors.Is(err, pgx.ErrNoRows) || round == nil {
		return 0, nil
	}
	return int(*round), err
}

// checkRepend: a rejected gap payment asked again must not stand next to
// another payment of the household for the same round (409 already_paid).
func checkRepend(ctx context.Context, tx *store.Tx, potID int64, e db.CirclePotEntry) error {
	round, err := gapRoundOf(ctx, tx, e.ID)
	if err != nil || round == 0 {
		return err
	}
	other, err := existingPayment(ctx, tx, potID, round, e.FromHouseholdID)
	if err != nil {
		return err
	}
	if other != 0 && other != e.ID {
		return access.Conflict(ConflictAlreadyPaid)
	}
	return nil
}

// gapIDs is the subset of pot ids that are gaps.
func gapIDs(ctx context.Context, tx *store.Tx, potIDs []int64) (map[int64]bool, error) {
	out := map[int64]bool{}
	if len(potIDs) == 0 {
		return out, nil
	}
	rows, err := tx.Raw.Query(ctx, `SELECT pot_id FROM circle_gaps WHERE pot_id = ANY($1)`, potIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// potKinds is the kind of each of the pots (seen under RLS).
func potKinds(ctx context.Context, tx *store.Tx, potIDs []int64) (map[int64]string, error) {
	out := map[int64]string{}
	if len(potIDs) == 0 {
		return out, nil
	}
	rows, err := tx.Raw.Query(ctx, `SELECT id, kind FROM circle_pots WHERE id = ANY($1)`, potIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var kind string
		if err := rows.Scan(&id, &kind); err != nil {
			return nil, err
		}
		out[id] = kind
	}
	return out, rows.Err()
}

// gapMember: the household is a participant of an open gap of the circle.
func gapMember(ctx context.Context, tx *store.Tx, circleID, householdID int64) (bool, error) {
	var in bool
	err := tx.Raw.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM circle_gap_rounds r JOIN circle_pots p ON p.id = r.pot_id
		WHERE p.circle_id = $1 AND p.closed_at IS NULL AND r.household_id = $2)`, circleID, householdID).Scan(&in)
	return in, err
}
