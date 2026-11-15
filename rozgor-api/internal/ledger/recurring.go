package ledger

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/recur"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// 3-bosqich: payments of utility services and recurring rules. A payment is
// an ordinary expense (or income, for a rule) linked by utility_service_id /
// recurring_rule_id; the ledger checks the links and, for a rule, records the
// due date paid and moves the rule on in the same database transaction.

// ScheduleOf is a stored rule's schedule.
func ScheduleOf(r db.RecurringRule) recur.Schedule {
	s := recur.Schedule{Frequency: r.Frequency}
	if r.Weekday != nil {
		s.Weekday = int(*r.Weekday)
	}
	if r.DayOfMonth != nil {
		s.DayOfMonth = int(*r.DayOfMonth)
	}
	if r.Month != nil {
		s.Month = int(*r.Month)
	}
	return s
}

// serviceRef resolves a utility service inside the household (ErrNotFound otherwise).
func serviceRef(ctx context.Context, tx *store.Tx, householdID, id int64) (db.GetUtilityServiceRefRow, error) {
	r, err := tx.GetUtilityServiceRef(ctx, db.GetUtilityServiceRefParams{ID: id, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, access.ErrNotFound
	}
	return r, err
}

// recurringPayment is a rule being paid: the row (locked) and the due date.
type recurringPayment struct {
	rule db.RecurringRule
	due  time.Time
}

// advance moves the rule exactly one period past the due date just paid
// (through app_move_rule_due, so a proxy can do it too). The caller holds the
// rule's lock, so the rule is still due on p.due unless an edit raced in:
// then ErrConflict.
func (p recurringPayment) advance(ctx context.Context, tx *store.Tx) error {
	moved, err := MoveRuleDue(ctx, tx, p.rule.ID, p.due, ScheduleOf(p.rule).Next(p.due))
	if err == nil && !moved {
		return access.ErrConflict
	}
	return err
}

// LockRule takes the rule's lock (access.LockClassRecurringRule) and reads it
// afresh: every write that moves a rule's due date holds this lock, so what
// it reads cannot change under it.
func LockRule(ctx context.Context, tx *store.Tx, householdID, id int64) (db.RecurringRule, error) {
	if err := access.XactLock(ctx, tx, access.LockClassRecurringRule, id); err != nil {
		return db.RecurringRule{}, err
	}
	r, err := tx.ReadRecurringRule(ctx, db.ReadRecurringRuleParams{ID: id, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, access.ErrNotFound
	}
	return r, err
}

// resolveRecurring decides which due date a payment of in.RecurringRuleID is
// for and whether it is paid already (existing is then that payment).
//
// The due date is the rule's nextDueOn as read before the rule's lock
// (or in.RecurringDueOn), so two "paid" taps that run concurrently both mean
// the same date: the first records it and moves the rule on; the second
// waits for the lock, finds that payment and returns it. A rule moved on
// without a payment for that date (skipped or edited meanwhile) is paid for
// its current due date, except when the caller named the date
// (RecurringDueOn): that is ErrConflict.
func resolveRecurring(ctx context.Context, tx *store.Tx, householdID int64, in NewTransaction) (recurringPayment, db.Transaction, error) {
	snap, err := tx.ReadRecurringRule(ctx, db.ReadRecurringRuleParams{ID: in.RecurringRuleID, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return recurringPayment{}, db.Transaction{}, access.ErrNotFound
	}
	if err != nil {
		return recurringPayment{}, db.Transaction{}, err
	}
	if snap.Kind != in.Type {
		return recurringPayment{}, db.Transaction{}, access.Invalid("recurringRuleId", ReasonKindMismatch)
	}
	if snap.ArchivedAt != nil {
		return recurringPayment{}, db.Transaction{}, access.Archived("recurringRuleId")
	}
	due := snap.NextDueOn
	explicit := in.RecurringDueOn != nil
	if explicit {
		due = recur.Civil(*in.RecurringDueOn)
	}
	rule, err := LockRule(ctx, tx, householdID, snap.ID)
	if err != nil {
		return recurringPayment{}, db.Transaction{}, err
	}
	for range 2 {
		p := recurringPayment{rule: rule, due: due}
		existing, err := tx.GetTransactionByRecurringDue(ctx, db.GetTransactionByRecurringDueParams{
			HouseholdID: householdID, RecurringRuleID: &rule.ID, Due: &due,
		})
		switch {
		case err == nil:
			// Paid already. A rule still pointing at that date (moved back by
			// an edit) moves on, so it does not wait for a payment it has.
			if rule.NextDueOn.Equal(due) {
				if _, err := MoveRuleDue(ctx, tx, rule.ID, due, ScheduleOf(rule).Next(due)); err != nil {
					return p, db.Transaction{}, err
				}
			}
			return p, existing, nil
		case !errors.Is(err, pgx.ErrNoRows):
			return p, db.Transaction{}, err
		case rule.NextDueOn.Equal(due):
			return p, db.Transaction{}, nil
		case explicit:
			return p, db.Transaction{}, access.ErrConflict
		}
		due = rule.NextDueOn
	}
	return recurringPayment{rule: rule, due: due}, db.Transaction{}, nil // unreachable: the second round matches
}

// unpayRecurring runs when a transaction recorded for a rule's due date is
// deleted (the caller holds the rule's lock): when it is the rule's latest
// payment and the rule has not moved since (it is due exactly one period
// after that date), the rule moves back to that date, so it can be paid again.
// It reports whether the rule moved.
func unpayRecurring(ctx context.Context, tx *store.Tx, rule db.RecurringRule, due time.Time) (bool, error) {
	latest, err := tx.LatestRecurringDue(ctx, db.LatestRecurringDueParams{HouseholdID: rule.HouseholdID, RecurringRuleID: &rule.ID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && (latest == nil || !latest.Equal(due))) {
		return false, nil
	}
	if err != nil || rule.ArchivedAt != nil || !ScheduleOf(rule).Next(due).Equal(rule.NextDueOn) {
		return false, err
	}
	return MoveRuleDue(ctx, tx, rule.ID, rule.NextDueOn, due)
}

// paymentService is the utility service an expense is linked to: the one the
// caller named (it must be active), else the paid rule's service when it is
// still active, else none.
func paymentService(ctx context.Context, tx *store.Tx, householdID int64, in NewTransaction, pay recurringPayment) (*int64, error) {
	if in.UtilityServiceID != 0 {
		ref, err := serviceRef(ctx, tx, householdID, in.UtilityServiceID)
		if err != nil {
			return nil, err
		}
		if ref.ArchivedAt != nil || ref.PropertyArchivedAt != nil {
			return nil, access.Archived("utilityServiceId")
		}
		return &ref.ID, nil
	}
	if in.Type != TypeExpense || pay.rule.UtilityServiceID == nil {
		return nil, nil
	}
	ref, err := serviceRef(ctx, tx, householdID, *pay.rule.UtilityServiceID)
	if errors.Is(err, access.ErrNotFound) || (err == nil && (ref.ArchivedAt != nil || ref.PropertyArchivedAt != nil)) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &ref.ID, nil
}
