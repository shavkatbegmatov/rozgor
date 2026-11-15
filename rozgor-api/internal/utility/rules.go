package utility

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
)

// DefaultRemindDaysBefore is a new rule's reminder lead time.
const DefaultRemindDaysBefore = 1

// RuleInput creates (Title, Kind, CategoryID, Frequency and its day fields
// required) or changes a recurring rule; absent = unchanged. AmountMinor,
// AccountID, Weekday, DayOfMonth, Month and UtilityServiceID accept null.
//
// The currency is the account's, else the household's base currency; it
// never changes (a new account must be in the rule's currency). Kind never
// changes. When the schedule changes without NextDueOn, the due date moves
// within its current period (same frequency) or to the first date on or
// after today (another frequency).
type RuleInput struct {
	Title            *string               `json:"title"`
	Kind             *string               `json:"kind"`
	AmountMinor      httpx.Optional[int64] `json:"amountMinor"`
	AccountID        httpx.Optional[int64] `json:"accountId"`
	CategoryID       *int64                `json:"categoryId"`
	MemberID         *int64                `json:"memberId"`
	Frequency        *string               `json:"frequency"`
	Weekday          httpx.Optional[int32] `json:"weekday"`
	DayOfMonth       httpx.Optional[int32] `json:"dayOfMonth"`
	Month            httpx.Optional[int32] `json:"month"`
	NextDueOn        *Date                 `json:"nextDueOn"`
	RemindDaysBefore *int32                `json:"remindDaysBefore"`
	UtilityServiceID httpx.Optional[int64] `json:"utilityServiceId"`
	Paused           *bool                 `json:"paused"`   // update only
	Archived         *bool                 `json:"archived"` // update only
}

// Empty reports whether the input changes nothing.
func (in RuleInput) Empty() bool {
	return in.Title == nil && in.Kind == nil && !in.AmountMinor.Set && !in.AccountID.Set && in.CategoryID == nil &&
		in.MemberID == nil && in.Frequency == nil && !in.Weekday.Set && !in.DayOfMonth.Set && !in.Month.Set &&
		in.NextDueOn == nil && in.RemindDaysBefore == nil && !in.UtilityServiceID.Set && in.Paused == nil && in.Archived == nil
}

func getRule(ctx context.Context, tx *store.Tx, householdID, id int64) (ruleRow, error) {
	r, err := tx.GetRecurringRule(ctx, db.GetRecurringRuleParams{ID: id, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, access.ErrNotFound
	}
	return r, err
}

// lockRule takes the rule's advisory lock (as payments and skips do) and its
// row lock (owner/adult only: the row lock needs the UPDATE policy).
func lockRule(ctx context.Context, tx *store.Tx, householdID, id int64) (db.RecurringRule, error) {
	if err := access.XactLock(ctx, tx, access.LockClassRecurringRule, id); err != nil {
		return db.RecurringRule{}, err
	}
	r, err := tx.LockRecurringRule(ctx, db.LockRecurringRuleParams{ID: id, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, access.ErrNotFound
	}
	return r, err
}

// ruleDraft is a rule's state while a write is validated.
type ruleDraft struct {
	db.UpdateRecurringRuleParams
	Kind     string
	Currency string
}

func (d ruleDraft) schedule() recur.Schedule {
	s := recur.Schedule{Frequency: d.Frequency}
	if d.Weekday != nil {
		s.Weekday = int(*d.Weekday)
	}
	if d.DayOfMonth != nil {
		s.DayOfMonth = int(*d.DayOfMonth)
	}
	if d.Month != nil {
		s.Month = int(*d.Month)
	}
	return s
}

// applySchedule merges the schedule fields of in into d: a field the new
// frequency does not use is dropped (an explicit value for it is
// not_allowed); a field it needs must be present.
func applySchedule(f access.Fields, in RuleInput, d *ruleDraft) {
	if in.Frequency != nil {
		switch *in.Frequency {
		case recur.Weekly, recur.Monthly, recur.Yearly:
		default:
			f.Set("frequency", httpx.ReasonInvalid)
			return
		}
		d.Frequency = *in.Frequency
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
	set("month", in.Month, 1, 12, &d.Month)
	uses := map[string]bool{
		"weekday":    d.Frequency == recur.Weekly,
		"dayOfMonth": d.Frequency == recur.Monthly || d.Frequency == recur.Yearly,
		"month":      d.Frequency == recur.Yearly,
	}
	for field, p := range map[string]struct {
		explicit bool
		dst      **int32
	}{
		"weekday":    {in.Weekday.Set && !in.Weekday.Null, &d.Weekday},
		"dayOfMonth": {in.DayOfMonth.Set && !in.DayOfMonth.Null, &d.DayOfMonth},
		"month":      {in.Month.Set && !in.Month.Null, &d.Month},
	} {
		switch {
		case !uses[field] && p.explicit:
			f.Set(field, access.ReasonNotAllowed)
		case !uses[field]:
			*p.dst = nil
		case *p.dst == nil:
			f.Set(field, httpx.ReasonRequired)
		}
	}
}

// applyRule validates the scalar fields of in onto d.
func applyRule(f access.Fields, in RuleInput, d *ruleDraft) {
	if in.Title != nil {
		t, reason := ledger.CleanText(*in.Title, maxRuleTitle)
		if reason != "" {
			f.Set("title", reason)
		}
		d.Title = t
	}
	if v := in.AmountMinor; v.Set {
		d.AmountMinor = nil
		if !v.Null {
			switch {
			case v.Value <= 0:
				f.Set("amountMinor", httpx.ReasonInvalid)
			case v.Value > ledger.MaxAmountMinor:
				f.Set("amountMinor", access.ReasonOutOfRange)
			}
			a := v.Value
			d.AmountMinor = &a
		}
	}
	if in.RemindDaysBefore != nil {
		if *in.RemindDaysBefore < 0 || *in.RemindDaysBefore > 7 {
			f.Set("remindDaysBefore", access.ReasonOutOfRange)
		}
		d.RemindDaysBefore = *in.RemindDaysBefore
	}
	if in.NextDueOn != nil && !validDate(in.NextDueOn.Time) {
		f.Set("nextDueOn", access.ReasonOutOfRange)
	}
	if in.Paused != nil {
		d.Paused = *in.Paused
	}
	if in.Archived != nil {
		d.Archived = *in.Archived
	}
	applySchedule(f, in, d)
}

// resolveRuleRefs checks the references of in that are new for d (cur: the
// stored rule, nil on create): account (in the rule's currency on update),
// category (of the rule's kind), member (active), utility service (an
// expense rule only). Unknown or foreign ids are ErrNotFound; a newly
// referenced archived one is ErrArchived.
func resolveRuleRefs(ctx context.Context, tx *store.Tx, householdID int64, in RuleInput, d *ruleDraft, cur *db.RecurringRule) error {
	archived := ""
	archive := func(field string, is bool) {
		if is && archived == "" {
			archived = field
		}
	}
	if v := in.AccountID; v.Set {
		d.AccountID = nil
		if !v.Null && (cur == nil || cur.AccountID == nil || *cur.AccountID != v.Value) {
			a, err := tx.GetAccountRef(ctx, db.GetAccountRefParams{ID: v.Value, HouseholdID: householdID})
			if errors.Is(err, pgx.ErrNoRows) {
				return access.ErrNotFound
			}
			if err != nil {
				return err
			}
			if cur == nil {
				d.Currency = a.Currency
			} else if a.Currency != d.Currency {
				return access.ErrCurrencyMismatch
			}
			archive("accountId", a.ArchivedAt != nil)
			d.AccountID = &a.ID
		} else if !v.Null {
			d.AccountID = cur.AccountID
		}
	}
	if in.CategoryID != nil && (cur == nil || cur.CategoryID != *in.CategoryID) {
		c, err := tx.GetCategory(ctx, db.GetCategoryParams{ID: *in.CategoryID, HouseholdID: householdID})
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		if c.Kind != d.Kind {
			return access.Invalid("categoryId", ReasonKindMismatch)
		}
		archive("categoryId", c.ArchivedAt != nil)
		d.CategoryID = c.ID
	}
	if in.MemberID != nil && (cur == nil || cur.MemberID != *in.MemberID) {
		if err := ledger.CheckMember(ctx, tx, householdID, *in.MemberID, "memberId"); err != nil {
			return err
		}
		d.MemberID = *in.MemberID
	}
	if v := in.UtilityServiceID; v.Set {
		d.UtilityServiceID = nil
		if !v.Null {
			if cur == nil || cur.UtilityServiceID == nil || *cur.UtilityServiceID != v.Value {
				svc, err := getService(ctx, tx, householdID, v.Value)
				if err != nil {
					return err
				}
				archive("utilityServiceId", svc.ArchivedAt != nil || svc.PropertyArchivedAt != nil)
			}
			id := v.Value
			d.UtilityServiceID = &id
		}
	}
	if d.UtilityServiceID != nil && d.Kind != ledger.TypeExpense {
		return access.Invalid("utilityServiceId", access.ReasonNotAllowed)
	}
	if archived != "" {
		return access.Archived(archived)
	}
	return nil
}

// ListRules returns the household's rules, the nearest due date first.
func (s *Service) ListRules(ctx context.Context, userID, householdID int64, includeArchived bool) ([]RecurringRule, error) {
	out := []RecurringRule{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, permRead); err != nil {
			return err
		}
		rows, err := tx.ListRecurringRules(ctx, db.ListRecurringRulesParams{HouseholdID: householdID, IncludeArchived: includeArchived})
		for _, r := range rows {
			out = append(out, ruleFrom(ruleRow(r)))
		}
		return err
	})
	return out, err
}

// GetRule returns one rule.
func (s *Service) GetRule(ctx context.Context, userID, householdID, id int64) (RecurringRule, error) {
	var out RecurringRule
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, permRead); err != nil {
			return err
		}
		r, err := getRule(ctx, tx, householdID, id)
		out = ruleFrom(r)
		return err
	})
	return out, err
}

// CreateRule adds a recurring rule (owner, adult). NextDueOn, when given,
// must be on the schedule (nextDueOn: not_on_schedule); otherwise it is the
// first date of the schedule on or after today (household time zone). At
// most access.LimitRecurringRules per household.
func (s *Service) CreateRule(ctx context.Context, userID, householdID int64, in RuleInput) (RecurringRule, error) {
	var out RecurringRule
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permManage)
		if err != nil {
			return err
		}
		f := access.Fields{}
		for field, missing := range map[string]bool{
			"title": in.Title == nil, "kind": in.Kind == nil, "categoryId": in.CategoryID == nil, "frequency": in.Frequency == nil,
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
		d := ruleDraft{Currency: m.BaseCurrency}
		d.MemberID, d.RemindDaysBefore = m.ID, DefaultRemindDaysBefore
		if in.Kind != nil {
			if *in.Kind != ledger.TypeExpense && *in.Kind != ledger.TypeIncome {
				f.Set("kind", httpx.ReasonInvalid)
			}
			d.Kind = *in.Kind
		}
		applyRule(f, in, &d)
		if err := f.Err(); err != nil {
			return err
		}
		if err := resolveRuleRefs(ctx, tx, householdID, in, &d, nil); err != nil {
			return err
		}
		sched := d.schedule()
		if in.NextDueOn != nil {
			if !sched.Matches(in.NextDueOn.Time) {
				return access.Invalid("nextDueOn", ReasonNotOnSchedule)
			}
			d.NextDueOn = in.NextDueOn.Time
		} else {
			d.NextDueOn = sched.FirstOnOrAfter(s.today(m.Timezone))
		}
		if err := access.Reserve(ctx, tx, householdID, access.LimitRecurringRules); err != nil {
			return err
		}
		id, err := tx.CreateRecurringRule(ctx, db.CreateRecurringRuleParams{
			HouseholdID: householdID, Title: d.Title, Kind: d.Kind, AmountMinor: d.AmountMinor, Currency: d.Currency,
			AccountID: d.AccountID, CategoryID: d.CategoryID, MemberID: d.MemberID, Frequency: d.Frequency,
			Weekday: d.Weekday, DayOfMonth: d.DayOfMonth, Month: d.Month, NextDueOn: d.NextDueOn,
			RemindDaysBefore: d.RemindDaysBefore, UtilityServiceID: d.UtilityServiceID, CreatedBy: m.ID,
		})
		if err != nil {
			return err
		}
		r, err := getRule(ctx, tx, householdID, id)
		if err != nil {
			return err
		}
		out = ruleFrom(r)
		return ledger.Audit(ctx, tx, householdID, m.ID, "recurring_rule.create", id, nil, out)
	})
	return out, err
}

// UpdateRule edits, pauses or archives a rule (owner, adult). Resuming a
// paused rule keeps its due date (skip it or set nextDueOn to move on).
func (s *Service) UpdateRule(ctx context.Context, userID, householdID, id int64, in RuleInput) (RecurringRule, error) {
	var out RecurringRule
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permManage)
		if err != nil {
			return err
		}
		cur, err := lockRule(ctx, tx, householdID, id)
		if err != nil {
			return err
		}
		d := ruleDraft{Kind: cur.Kind, Currency: cur.Currency, UpdateRecurringRuleParams: db.UpdateRecurringRuleParams{
			Title: cur.Title, AmountMinor: cur.AmountMinor, AccountID: cur.AccountID, CategoryID: cur.CategoryID,
			MemberID: cur.MemberID, Frequency: cur.Frequency, Weekday: cur.Weekday, DayOfMonth: cur.DayOfMonth,
			Month: cur.Month, NextDueOn: cur.NextDueOn, RemindDaysBefore: cur.RemindDaysBefore,
			UtilityServiceID: cur.UtilityServiceID, Paused: cur.PausedAt != nil, Archived: cur.ArchivedAt != nil,
			ID: id, HouseholdID: householdID,
		}}
		f := access.Fields{}
		if in.Kind != nil && *in.Kind != cur.Kind {
			f.Set("kind", access.ReasonNotAllowed)
		}
		applyRule(f, in, &d)
		if err := f.Err(); err != nil {
			return err
		}
		if err := resolveRuleRefs(ctx, tx, householdID, in, &d, &cur); err != nil {
			return err
		}
		sched := d.schedule()
		switch {
		case in.NextDueOn != nil:
			if !sched.Matches(in.NextDueOn.Time) {
				return access.Invalid("nextDueOn", ReasonNotOnSchedule)
			}
			d.NextDueOn = in.NextDueOn.Time
		case sched == ledger.ScheduleOf(cur):
		case d.Frequency == cur.Frequency:
			d.NextDueOn = sched.InPeriodOf(cur.NextDueOn)
		default:
			d.NextDueOn = sched.FirstOnOrAfter(s.today(m.Timezone))
		}
		before, err := getRule(ctx, tx, householdID, id)
		if err != nil {
			return err
		}
		if n, err := tx.UpdateRecurringRule(ctx, d.UpdateRecurringRuleParams); err != nil {
			return err
		} else if n != 1 {
			return access.ErrNotFound
		}
		r, err := getRule(ctx, tx, householdID, id)
		if err != nil {
			return err
		}
		out = ruleFrom(r)
		return ledger.Audit(ctx, tx, householdID, m.ID, "recurring_rule.update", id, ruleFrom(before), out)
	})
	return out, err
}

// SkipRule moves a rule's due date exactly one period on without recording a
// transaction (owner, adult, proxy). expectedDue (the date the client showed:
// a reminder, the screen; nil = the current one) makes a repeated tap
// harmless: when the rule is no longer due on it, nothing changes and the
// rule is returned. The date moves through app_move_rule_due, so a proxy can
// skip without being able to edit the rule.
func (s *Service) SkipRule(ctx context.Context, userID, householdID, id int64, expectedDue *time.Time) (RecurringRule, error) {
	var out RecurringRule
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, permWrite)
		if err != nil {
			return err
		}
		cur, err := ledger.LockRule(ctx, tx, householdID, id)
		if err != nil {
			return err
		}
		if expectedDue == nil || recur.Civil(*expectedDue).Equal(cur.NextDueOn) {
			next := ledger.ScheduleOf(cur).Next(cur.NextDueOn)
			moved, err := ledger.MoveRuleDue(ctx, tx, id, cur.NextDueOn, next)
			if err != nil {
				return err
			}
			if moved {
				if err := ledger.Audit(ctx, tx, householdID, m.ID, "recurring_rule.skip", id,
					map[string]string{"nextDueOn": formatDate(cur.NextDueOn)}, map[string]string{"nextDueOn": formatDate(next)}); err != nil {
					return err
				}
			}
		}
		r, err := getRule(ctx, tx, householdID, id)
		out = ruleFrom(r)
		return err
	})
	return out, err
}
