// Package pocket owns the recurring pocket money rules
// (migrations/0011_pocket_money.sql): a fixed amount from a parent's account
// into a child's wallet, weekly or monthly. A rule never moves money by
// itself: on the due date the scheduler reminds (notify.KindPocketDue), and
// the transfer is written by internal/ledger (Service.PayPocketMoney) when a
// parent confirms. This package creates, edits, lists and skips the rules.
//
// Roles (docs/openapi.yaml, "Choʻntak puli"): reading — owner, adult, proxy,
// viewer; creating, editing, pausing, archiving, paying and skipping — owner
// and adult; a child — nothing (403): the rule names the source account,
// which a child never sees. Row-level security is the second line.
package pocket

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/recur"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

// Permissions in terms of the access role table.
const (
	permRead   = access.ReadLedger   // owner, adult, proxy, viewer
	permManage = access.ManageLedger // owner, adult
)

// Validation reasons of this package (besides the httpx and access ones).
const (
	ReasonSameAccount = ledger.ReasonSameAccount // toAccountId equals accountId
	ReasonNotChild    = ledger.ReasonNotChild    // toAccountId is not a child's wallet
	ReasonChildWallet = ledger.ReasonChildWallet // accountId is a child's wallet
	ReasonBeforeStart = "before_start"           // endsOn before startsOn
)

// Limits.
const (
	maxNote          = 300
	minYear, maxYear = 2000, 2200
	defaultTimezone  = "Asia/Tashkent"
)

// Service implements the package on top of the store; Ledger writes the
// transfers (Pay).
type Service struct {
	Store  *store.Store
	Ledger *ledger.Service
	Now    func() time.Time // nil: time.Now
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Service) withUser(ctx context.Context, userID int64, fn func(tx *store.Tx) error) error {
	return access.Classify(ctx, s.Store.WithUser(ctx, userID, fn))
}

func location(tz string) *time.Location {
	if loc, err := time.LoadLocation(tz); err == nil && tz != "" {
		return loc
	}
	if loc, err := time.LoadLocation(defaultTimezone); err == nil {
		return loc
	}
	return time.FixedZone("UTC+5", 5*3600)
}

// today is the civil date now in the household's time zone.
func (s *Service) today(tz string) time.Time { return recur.Civil(s.now().In(location(tz))) }

func formatDate(t time.Time) string { return t.Format(time.DateOnly) }

func validDate(t time.Time) bool { return t.Year() >= minYear && t.Year() <= maxYear }

// ── Contract schemas ────────────────────────────────────────────────────────

// Rule is the contract's PocketMoneyRule schema.
type Rule struct {
	ID            int64   `json:"id"`
	AccountID     int64   `json:"accountId"`
	ToAccountID   int64   `json:"toAccountId"`
	ChildMemberID *int64  `json:"childMemberId"`
	AmountMinor   int64   `json:"amountMinor"`
	Currency      string  `json:"currency"`
	Frequency     string  `json:"frequency"`
	Weekday       *int32  `json:"weekday"`
	DayOfMonth    *int32  `json:"dayOfMonth"`
	StartsOn      string  `json:"startsOn"`
	EndsOn        *string `json:"endsOn"`
	NextDueOn     string  `json:"nextDueOn"`
	Note          string  `json:"note"`
	Paused        bool    `json:"paused"`
	Archived      bool    `json:"archived"`
	Ended         bool    `json:"ended"`
	LastPaidOn    *string `json:"lastPaidOn"`
	CreatedBy     int64   `json:"createdBy"`
	// DueCount and LatestDueOn: the rule's due dates from NextDueOn through
	// today — how many, and the last (nil when none). Two or more: it is
	// behind, and Pay with skipEarlier pays just the last.
	DueCount    int     `json:"dueCount"`
	LatestDueOn *string `json:"latestDueOn"`
	// Blocked (not in the contract; the bot reads it): an account of the rule
	// is archived or the source has become a child's wallet, so it cannot be
	// paid until a parent fixes it.
	Blocked bool `json:"-"`
}

// Payment is the contract's PocketMoneyPayment schema.
type Payment struct {
	Rule        Rule               `json:"rule"`
	Transaction ledger.Transaction `json:"transaction"`
	Created     bool               `json:"created"`
	Skipped     int                `json:"skipped"`
}

func ruleFrom(r ledger.PocketRule, child *int64, lastPaid *time.Time, today time.Time) Rule {
	out := Rule{
		ID: r.ID, AccountID: r.AccountID, ToAccountID: r.ToAccountID, ChildMemberID: child, AmountMinor: r.AmountMinor,
		Currency: r.Currency, Frequency: r.Frequency, Weekday: r.Weekday, DayOfMonth: r.DayOfMonth,
		StartsOn: formatDate(r.StartsOn), NextDueOn: formatDate(r.NextDueOn), Note: r.Note,
		Paused: r.PausedAt != nil, Archived: r.ArchivedAt != nil, Ended: r.Ended(), CreatedBy: r.CreatedBy,
	}
	if r.EndsOn != nil {
		e := formatDate(*r.EndsOn)
		out.EndsOn = &e
	}
	if lastPaid != nil {
		l := formatDate(*lastPaid)
		out.LastPaidOn = &l
	}
	if dues := ledger.PocketDueDates(r, today); len(dues) > 0 {
		l := formatDate(dues[len(dues)-1])
		out.DueCount, out.LatestDueOn = len(dues), &l
	}
	return out
}

// listFrom reads rules with the wallet's child member (an active child owning
// the target account, else NULL), the latest paid due date (a handled date
// whose transfer still exists) and whether an account blocks paying.
const listFrom = `
FROM pocket_money_rules r
LEFT JOIN accounts ta ON ta.id = r.to_account_id AND ta.household_id = r.household_id
LEFT JOIN memberships ch ON ch.id = ta.owner_member_id AND ch.household_id = r.household_id
                        AND ch.role = 'child' AND ch.left_at IS NULL
LEFT JOIN accounts sa ON sa.id = r.account_id AND sa.household_id = r.household_id
LEFT JOIN memberships so ON so.id = sa.owner_member_id AND so.household_id = r.household_id
                        AND so.role = 'child' AND so.left_at IS NULL
LEFT JOIN LATERAL (
  SELECT max(p.due_on) AS due FROM pocket_money_payments p
  WHERE p.rule_id = r.id AND p.household_id = r.household_id AND p.transaction_id IS NOT NULL
) lp ON true
WHERE r.household_id = $1 AND `

// listQuery is the rule listing with the given condition (and order).
func listQuery(where string) string {
	return "SELECT " + ledger.PocketRuleColumnsOf("r") + ", ch.id, lp.due, " +
		"(sa.archived_at IS NOT NULL OR ta.archived_at IS NOT NULL OR so.id IS NOT NULL)" + listFrom + where
}

// scanRules reads the rules of listQuery; today (the household's civil date)
// counts their due dates.
func scanRules(rows pgx.Rows, today time.Time) ([]Rule, error) {
	defer rows.Close()
	out := []Rule{}
	for rows.Next() {
		var (
			r       ledger.PocketRule
			child   *int64
			last    *time.Time
			blocked bool
		)
		if err := rows.Scan(append(ledger.PocketRuleDest(&r), &child, &last, &blocked)...); err != nil {
			return nil, err
		}
		rule := ruleFrom(r, child, last, today)
		rule.Blocked = blocked
		out = append(out, rule)
	}
	return out, rows.Err()
}

func getRule(ctx context.Context, tx *store.Tx, householdID, id int64, today time.Time) (Rule, error) {
	rows, err := tx.Raw.Query(ctx, listQuery("r.id = $2"), householdID, id)
	if err != nil {
		return Rule{}, err
	}
	rules, err := scanRules(rows, today)
	if err != nil {
		return Rule{}, err
	}
	if len(rules) == 0 {
		return Rule{}, access.ErrNotFound
	}
	return rules[0], nil
}

// List returns the household's rules, the nearest due date first (owner,
// adult, proxy, viewer).
func (s *Service) List(ctx context.Context, userID, householdID int64, includeArchived bool) ([]Rule, error) {
	var out []Rule
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permRead)
		if err != nil {
			return err
		}
		rows, err := tx.Raw.Query(ctx, listQuery("($2 OR r.archived_at IS NULL) ORDER BY r.next_due_on, r.id"), householdID, includeArchived)
		if err != nil {
			return err
		}
		out, err = scanRules(rows, s.today(m.Timezone))
		return err
	})
	return out, err
}

// Get returns one rule (owner, adult, proxy, viewer).
func (s *Service) Get(ctx context.Context, userID, householdID, id int64) (Rule, error) {
	var out Rule
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permRead)
		if err != nil {
			return err
		}
		out, err = getRule(ctx, tx, householdID, id, s.today(m.Timezone))
		return err
	})
	return out, err
}

// ── Writing ─────────────────────────────────────────────────────────────────

// Input creates (AccountID, ToAccountID, AmountMinor, Frequency and its day
// required) or changes a rule; absent = unchanged. Weekday, DayOfMonth and
// EndsOn accept null. The currency is the accounts' and never changes.
type Input struct {
	AccountID   *int64                       `json:"accountId"`
	ToAccountID *int64                       `json:"toAccountId"`
	AmountMinor *int64                       `json:"amountMinor"`
	Frequency   *string                      `json:"frequency"`
	Weekday     httpx.Optional[int32]        `json:"weekday"`
	DayOfMonth  httpx.Optional[int32]        `json:"dayOfMonth"`
	StartsOn    *utility.Date                `json:"startsOn"`
	EndsOn      httpx.Optional[utility.Date] `json:"endsOn"`
	Note        *string                      `json:"note"`
	Paused      *bool                        `json:"paused"`   // update only
	Archived    *bool                        `json:"archived"` // update only
}

// Empty reports whether the input changes nothing.
func (in Input) Empty() bool {
	return in.AccountID == nil && in.ToAccountID == nil && in.AmountMinor == nil && in.Frequency == nil &&
		!in.Weekday.Set && !in.DayOfMonth.Set && in.StartsOn == nil && !in.EndsOn.Set && in.Note == nil &&
		in.Paused == nil && in.Archived == nil
}

// draft is a rule's state while a write is validated.
type draft struct {
	ledger.PocketRule
	paused, archived bool
}

// applySchedule merges the frequency and its day into d: a day field the
// frequency does not use is dropped (an explicit value is not_allowed); the
// one it needs must be present.
func applySchedule(f access.Fields, in Input, d *draft) {
	if in.Frequency != nil {
		switch *in.Frequency {
		case recur.Weekly, recur.Monthly:
			d.Frequency = *in.Frequency
		default:
			f.Set("frequency", httpx.ReasonInvalid)
			return
		}
	}
	set := func(field string, v httpx.Optional[int32], lo, hi int32, dst **int32) {
		if !v.Set {
			return
		}
		*dst = nil
		if v.Null {
			return
		}
		if v.Value < lo || v.Value > hi {
			f.Set(field, access.ReasonOutOfRange)
		}
		x := v.Value
		*dst = &x
	}
	set("weekday", in.Weekday, 1, 7, &d.Weekday)
	set("dayOfMonth", in.DayOfMonth, 1, 28, &d.DayOfMonth)
	for _, p := range []struct {
		field    string
		uses     bool
		explicit bool
		dst      **int32
	}{
		{"weekday", d.Frequency == recur.Weekly, in.Weekday.Set && !in.Weekday.Null, &d.Weekday},
		{"dayOfMonth", d.Frequency == recur.Monthly, in.DayOfMonth.Set && !in.DayOfMonth.Null, &d.DayOfMonth},
	} {
		switch {
		case !p.uses && p.explicit:
			f.Set(p.field, access.ReasonNotAllowed)
		case !p.uses:
			*p.dst = nil
		case *p.dst == nil:
			f.Set(p.field, httpx.ReasonRequired)
		}
	}
}

// apply validates the scalar fields of in onto d.
func apply(f access.Fields, in Input, d *draft) {
	if in.AmountMinor != nil {
		switch v := *in.AmountMinor; {
		case v <= 0:
			f.Set("amountMinor", httpx.ReasonInvalid)
		case v > ledger.MaxAmountMinor:
			f.Set("amountMinor", access.ReasonOutOfRange)
		}
		d.AmountMinor = *in.AmountMinor
	}
	if in.StartsOn != nil {
		if !validDate(in.StartsOn.Time) {
			f.Set("startsOn", access.ReasonOutOfRange)
		}
		d.StartsOn = in.StartsOn.Time
	}
	if in.EndsOn.Set {
		d.EndsOn = nil
		if !in.EndsOn.Null {
			if !validDate(in.EndsOn.Value.Time) {
				f.Set("endsOn", access.ReasonOutOfRange)
			}
			e := in.EndsOn.Value.Time
			d.EndsOn = &e
		}
	}
	if d.EndsOn != nil && d.EndsOn.Before(d.StartsOn) {
		f.Set("endsOn", ReasonBeforeStart)
	}
	if in.Note != nil {
		n, reason := ledger.CleanNote(*in.Note, maxNote)
		if reason != "" {
			f.Set("note", reason)
		}
		d.Note = n
	}
	if in.Paused != nil {
		d.paused = *in.Paused
	}
	if in.Archived != nil {
		d.archived = *in.Archived
	}
	applySchedule(f, in, d)
}

// resolveAccounts checks the accounts of in that are new for d (cur: the
// stored rule, nil on create): in the household (404 otherwise), active
// (422 archived), the source not a child's wallet, the target a child's, not
// the same account, one currency (the rule's on update).
func resolveAccounts(ctx context.Context, tx *store.Tx, householdID int64, in Input, d *draft, cur *ledger.PocketRule) error {
	type ref struct {
		currency string
		archived bool
	}
	get := func(id int64) (ref, error) {
		a, err := tx.GetAccountRef(ctx, db.GetAccountRefParams{ID: id, HouseholdID: householdID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ref{}, access.ErrNotFound
		}
		return ref{currency: a.Currency, archived: a.ArchivedAt != nil}, err
	}
	archived := ""
	newSource := in.AccountID != nil && (cur == nil || cur.AccountID != *in.AccountID)
	newTarget := in.ToAccountID != nil && (cur == nil || cur.ToAccountID != *in.ToAccountID)
	var src, dst ref
	var err error
	if newSource {
		if src, err = get(*in.AccountID); err != nil {
			return err
		}
		d.AccountID = *in.AccountID
	}
	if newTarget {
		if dst, err = get(*in.ToAccountID); err != nil {
			return err
		}
		d.ToAccountID = *in.ToAccountID
	}
	if d.AccountID == d.ToAccountID {
		return access.Invalid("toAccountId", ReasonSameAccount)
	}
	if newSource {
		child, err := ledger.PocketChildOf(ctx, tx, householdID, d.AccountID)
		if err != nil {
			return err
		}
		if child != nil {
			return access.Invalid("accountId", ReasonChildWallet)
		}
		if src.archived {
			archived = "accountId"
		}
	}
	if newTarget {
		child, err := ledger.PocketChildOf(ctx, tx, householdID, d.ToAccountID)
		if err != nil {
			return err
		}
		if child == nil {
			return access.Invalid("toAccountId", ReasonNotChild)
		}
		if dst.archived && archived == "" {
			archived = "toAccountId"
		}
	}
	switch {
	case cur == nil && src.currency != dst.currency:
		return access.ErrCurrencyMismatch
	case cur == nil:
		d.Currency = src.currency
	case newSource && src.currency != d.Currency, newTarget && dst.currency != d.Currency:
		return access.ErrCurrencyMismatch
	}
	if archived != "" {
		return access.Archived(archived)
	}
	return nil
}

// handledOn reports whether the rule's due date due is handled: paid (also
// when that transfer was deleted since) or skipped.
func handledOn(ctx context.Context, tx *store.Tx, ruleID int64, due time.Time) (bool, error) {
	var ok bool
	err := tx.Raw.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM pocket_money_payments WHERE rule_id = $1 AND due_on = $2)", ruleID, due).Scan(&ok)
	return ok, err
}

// pastHandled moves next on while it is a handled date: an edit never puts
// the rule back on a date that was paid or skipped (paying it would be
// refused, or would pay a period twice).
func pastHandled(ctx context.Context, tx *store.Tx, ruleID int64, sched recur.Schedule, next time.Time) (time.Time, error) {
	for range 8 {
		handled, err := handledOn(ctx, tx, ruleID, next)
		if err != nil || !handled {
			return next, err
		}
		next = sched.Next(next)
	}
	return next, nil
}

// Create adds a rule (owner, adult). The first due date is the first date of
// the schedule on or after both startsOn (default: today) and today, in the
// household's time zone: past periods are never asked for. At most
// access.LimitPocketRules per household.
func (s *Service) Create(ctx context.Context, userID, householdID int64, in Input) (Rule, error) {
	var out Rule
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permManage)
		if err != nil {
			return err
		}
		f := access.Fields{}
		for field, missing := range map[string]bool{
			"accountId": in.AccountID == nil, "toAccountId": in.ToAccountID == nil,
			"amountMinor": in.AmountMinor == nil, "frequency": in.Frequency == nil,
		} {
			if missing {
				f.Set(field, httpx.ReasonRequired)
			}
		}
		if in.Paused != nil {
			f.Set("paused", access.ReasonNotAllowed)
		}
		if in.Archived != nil {
			f.Set("archived", access.ReasonNotAllowed)
		}
		today := s.today(m.Timezone)
		d := draft{}
		d.StartsOn = today
		apply(f, in, &d)
		if err := f.Err(); err != nil {
			return err
		}
		if err := resolveAccounts(ctx, tx, householdID, in, &d, nil); err != nil {
			return err
		}
		d.NextDueOn = d.Schedule().FirstOnOrAfter(later(d.StartsOn, today))
		if err := access.Reserve(ctx, tx, householdID, access.LimitPocketRules); err != nil {
			return err
		}
		var id int64
		if err := tx.Raw.QueryRow(ctx, `INSERT INTO pocket_money_rules (household_id, account_id, to_account_id, amount_minor,
				currency, frequency, weekday, day_of_month, starts_on, ends_on, next_due_on, note, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) RETURNING id`,
			householdID, d.AccountID, d.ToAccountID, d.AmountMinor, d.Currency, d.Frequency, d.Weekday, d.DayOfMonth,
			d.StartsOn, d.EndsOn, d.NextDueOn, d.Note, m.ID).Scan(&id); err != nil {
			return err
		}
		out, err = getRule(ctx, tx, householdID, id, today)
		if err != nil {
			return err
		}
		return ledger.Audit(ctx, tx, householdID, m.ID, "pocket_money_rule.create", id, nil, out)
	})
	return out, err
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// Update edits, pauses, resumes, archives or restores a rule (owner, adult).
//
// When the schedule changes the due date moves within its current period
// (same frequency: no period is paid twice, none is skipped) or to the first
// date on or after today (another frequency). A rule that becomes active
// again (resumed, restored, or an ended rule whose end is moved or cleared)
// with a due date in the past moves to the first date on or after today: the
// periods it was stopped for are not asked for. The due date never falls
// before startsOn nor on a handled date (paid, its transfer deleted, or
// skipped).
func (s *Service) Update(ctx context.Context, userID, householdID, id int64, in Input) (Rule, error) {
	var out Rule
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permManage)
		if err != nil {
			return err
		}
		cur, err := ledger.LockPocketRule(ctx, tx, householdID, id)
		if err != nil {
			return err
		}
		today := s.today(m.Timezone)
		before, err := getRule(ctx, tx, householdID, id, today)
		if err != nil {
			return err
		}
		d := draft{PocketRule: cur, paused: cur.PausedAt != nil, archived: cur.ArchivedAt != nil}
		f := access.Fields{}
		apply(f, in, &d)
		if err := f.Err(); err != nil {
			return err
		}
		if err := resolveAccounts(ctx, tx, householdID, in, &d, &cur); err != nil {
			return err
		}
		sched, old := d.Schedule(), cur.Schedule()
		next := cur.NextDueOn
		switch {
		case sched == old:
		case d.Frequency == cur.Frequency:
			next = sched.InPeriodOf(cur.NextDueOn)
		default:
			next = sched.FirstOnOrAfter(later(today, d.StartsOn))
		}
		// Ended counts as stopped: extending an ended rule must not ask for
		// the periods between its old due date and today.
		wasActive := cur.PausedAt == nil && cur.ArchivedAt == nil && !cur.Ended()
		if !wasActive && !d.paused && !d.archived && next.Before(today) {
			next = sched.FirstOnOrAfter(today)
		}
		if next.Before(d.StartsOn) {
			next = sched.FirstOnOrAfter(d.StartsOn)
		}
		if !next.Equal(cur.NextDueOn) {
			if next, err = pastHandled(ctx, tx, id, sched, next); err != nil {
				return err
			}
		}
		tag, err := tx.Raw.Exec(ctx, `UPDATE pocket_money_rules SET
				account_id = $3, to_account_id = $4, amount_minor = $5, frequency = $6, weekday = $7, day_of_month = $8,
				starts_on = $9, ends_on = $10, next_due_on = $11, note = $12,
				paused_at   = CASE WHEN $13::bool THEN COALESCE(paused_at, now()) ELSE NULL END,
				archived_at = CASE WHEN $14::bool THEN COALESCE(archived_at, now()) ELSE NULL END
			WHERE id = $1 AND household_id = $2`,
			id, householdID, d.AccountID, d.ToAccountID, d.AmountMinor, d.Frequency, d.Weekday, d.DayOfMonth,
			d.StartsOn, d.EndsOn, next, d.Note, d.paused, d.archived)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return access.ErrNotFound
		}
		if out, err = getRule(ctx, tx, householdID, id, today); err != nil {
			return err
		}
		return ledger.Audit(ctx, tx, householdID, m.ID, "pocket_money_rule.update", id, before, out)
	})
	return out, err
}

// Skip moves a rule exactly one period past due without a transfer (owner,
// adult) and records due as handled (pocket_money_payments without a
// transfer), so no edit brings the rule back to it. When the rule is no
// longer due on that date nothing changes (a repeated tap skips nothing more)
// and the rule is returned. Like paying, skipping refuses a rule that is
// archived, paused or ended (access.Conflict with ledger.PocketArchived,
// PocketPaused, PocketEnded).
func (s *Service) Skip(ctx context.Context, userID, householdID, id int64, due time.Time) (Rule, error) {
	var out Rule
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permManage)
		if err != nil {
			return err
		}
		cur, err := ledger.LockPocketRule(ctx, tx, householdID, id)
		if err != nil {
			return err
		}
		switch {
		case cur.ArchivedAt != nil:
			return access.Conflict(ledger.PocketArchived)
		case cur.PausedAt != nil:
			return access.Conflict(ledger.PocketPaused)
		}
		due = recur.Civil(due)
		if cur.NextDueOn.Equal(due) {
			if cur.Ended() {
				return access.Conflict(ledger.PocketEnded)
			}
			next := cur.Schedule().Next(due)
			if _, err := tx.Raw.Exec(ctx, `INSERT INTO pocket_money_payments (household_id, rule_id, due_on, transaction_id, created_by)
				VALUES ($1, $2, $3, NULL, $4) ON CONFLICT DO NOTHING`, householdID, id, due, m.ID); err != nil {
				return err
			}
			if _, err := ledger.MovePocketDue(ctx, tx, householdID, id, due, next); err != nil {
				return err
			}
			if err := ledger.Audit(ctx, tx, householdID, m.ID, "pocket_money_rule.skip", id,
				map[string]string{"nextDueOn": formatDate(due)}, map[string]string{"nextDueOn": formatDate(next)}); err != nil {
				return err
			}
		}
		out, err = getRule(ctx, tx, householdID, id, s.today(m.Timezone))
		return err
	})
	return out, err
}

// Pay records the transfer of the rule's due date (owner, adult) through the
// ledger (ledger.Service.PayPocketMoney) and returns it with the rule as it
// is now. source is ledger.SourceApp or ledger.SourceBot.
func (s *Service) Pay(ctx context.Context, userID, householdID, id int64, due time.Time, source string) (Payment, error) {
	return s.pay(ctx, userID, householdID, id, due, false, source)
}

// PayLatest is «Faqat oxirgisini oʻtkazish»: Pay for a later due date of a
// rule that is behind (its LatestDueOn), the earlier ones skipped in the same
// transaction (Payment.Skipped).
func (s *Service) PayLatest(ctx context.Context, userID, householdID, id int64, due time.Time, source string) (Payment, error) {
	return s.pay(ctx, userID, householdID, id, due, true, source)
}

func (s *Service) pay(ctx context.Context, userID, householdID, id int64, due time.Time, skipEarlier bool, source string) (Payment, error) {
	if s.Ledger == nil {
		return Payment{}, errors.New("pocket: no ledger")
	}
	p, err := s.Ledger.PayPocketMoney(ctx, userID, householdID, id, due, skipEarlier, source)
	if err != nil {
		return Payment{}, err
	}
	rule, err := s.Get(ctx, userID, householdID, id)
	if err != nil {
		return Payment{}, err
	}
	return Payment{Rule: rule, Transaction: p.Transaction, Created: p.Created, Skipped: p.Skipped}, nil
}
