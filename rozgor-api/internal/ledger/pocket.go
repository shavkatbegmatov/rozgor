package ledger

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/recur"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Choʻntak puli (migrations/0011_pocket_money.sql): a rule moves a fixed
// amount from a parent's account into a child's wallet on a weekly or monthly
// schedule — but never by itself. The rules are owned by internal/pocket; the
// transfer that pays a due date is written here, with its link
// (pocket_money_payments, one row per rule and due date) and the move of the
// rule's due date, in one database transaction.

// PurposeAllowance is the purpose of a pocket money transfer.
const PurposeAllowance = "allowance"

// Pocket money conflicts (409 details.reason) and validation reasons.
const (
	PocketMoved    = "moved"    // the rule moved past the date without a payment (skipped, edited)
	PocketPaused   = "paused"   // the rule is paused
	PocketArchived = "archived" // the rule is archived
	PocketEnded    = "ended"    // the due date is after the rule's end
	// ReasonNotChild: the wallet is no longer an account of a child member.
	ReasonNotChild = "not_child"
	// ReasonChildWallet: a child's wallet named as the source of pocket money.
	ReasonChildWallet = "child_wallet"
)

// PocketRule is a stored pocket money rule.
type PocketRule struct {
	ID          int64
	HouseholdID int64
	AccountID   int64
	ToAccountID int64
	AmountMinor int64
	Currency    string
	Frequency   string
	Weekday     *int32
	DayOfMonth  *int32
	StartsOn    time.Time // civil date
	EndsOn      *time.Time
	NextDueOn   time.Time
	Note        string
	PausedAt    *time.Time
	CreatedBy   int64
	CreatedAt   time.Time
	UpdatedAt   time.Time
	ArchivedAt  *time.Time
}

// PocketRuleColumns are the columns ScanPocketRule reads, in order (prefix
// them with an alias when the query joins: PocketRuleColumnsOf).
const PocketRuleColumns = "id, household_id, account_id, to_account_id, amount_minor, currency, frequency, weekday, " +
	"day_of_month, starts_on, ends_on, next_due_on, note, paused_at, created_by, created_at, updated_at, archived_at"

// PocketRuleColumnsOf is PocketRuleColumns qualified by the table alias a.
func PocketRuleColumnsOf(a string) string {
	return a + ".id, " + a + ".household_id, " + a + ".account_id, " + a + ".to_account_id, " + a + ".amount_minor, " +
		a + ".currency, " + a + ".frequency, " + a + ".weekday, " + a + ".day_of_month, " + a + ".starts_on, " +
		a + ".ends_on, " + a + ".next_due_on, " + a + ".note, " + a + ".paused_at, " + a + ".created_by, " +
		a + ".created_at, " + a + ".updated_at, " + a + ".archived_at"
}

// PocketRuleDest are the scan destinations of PocketRuleColumns into r
// (callers that read more columns append theirs).
func PocketRuleDest(r *PocketRule) []any {
	return []any{&r.ID, &r.HouseholdID, &r.AccountID, &r.ToAccountID, &r.AmountMinor, &r.Currency, &r.Frequency,
		&r.Weekday, &r.DayOfMonth, &r.StartsOn, &r.EndsOn, &r.NextDueOn, &r.Note, &r.PausedAt, &r.CreatedBy,
		&r.CreatedAt, &r.UpdatedAt, &r.ArchivedAt}
}

// Schedule is the rule's recurrence.
func (r PocketRule) Schedule() recur.Schedule {
	s := recur.Schedule{Frequency: r.Frequency}
	if r.Weekday != nil {
		s.Weekday = int(*r.Weekday)
	}
	if r.DayOfMonth != nil {
		s.DayOfMonth = int(*r.DayOfMonth)
	}
	return s
}

// Ended reports whether the rule has no due date left: the next one is after
// its end.
func (r PocketRule) Ended() bool { return r.EndsOn != nil && r.NextDueOn.After(*r.EndsOn) }

// Active reports whether the rule's next due date may be paid: not archived,
// not paused, not ended.
func (r PocketRule) Active() bool { return r.ArchivedAt == nil && r.PausedAt == nil && !r.Ended() }

func readPocketRule(ctx context.Context, tx *store.Tx, householdID, id int64, lock bool) (PocketRule, error) {
	q := "SELECT " + PocketRuleColumns + " FROM pocket_money_rules WHERE id = $1 AND household_id = $2"
	if lock {
		q += " FOR UPDATE"
	}
	var r PocketRule
	err := tx.Raw.QueryRow(ctx, q, id, householdID).Scan(PocketRuleDest(&r)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, access.ErrNotFound
	}
	return r, err
}

// ReadPocketRule reads one rule of the household (ErrNotFound otherwise).
func ReadPocketRule(ctx context.Context, tx *store.Tx, householdID, id int64) (PocketRule, error) {
	return readPocketRule(ctx, tx, householdID, id, false)
}

// LockPocketRule reads one rule with its row lock. Every write that moves a
// rule's due date (pay, skip, edit) holds it, so what it reads cannot change
// under it. Only owners and adults get it (the UPDATE policy) — and only they
// may write pocket money.
func LockPocketRule(ctx context.Context, tx *store.Tx, householdID, id int64) (PocketRule, error) {
	return readPocketRule(ctx, tx, householdID, id, true)
}

// MovePocketDue moves a rule's due date from expected to next; false when the
// rule is no longer due on expected.
func MovePocketDue(ctx context.Context, tx *store.Tx, householdID, id int64, expected, next time.Time) (bool, error) {
	tag, err := tx.Raw.Exec(ctx,
		"UPDATE pocket_money_rules SET next_due_on = $4 WHERE id = $1 AND household_id = $2 AND next_due_on = $3",
		id, householdID, expected, next)
	return tag.RowsAffected() == 1, err
}

// PocketChild is the child member a wallet belongs to.
type PocketChild struct {
	MemberID int64
	UserID   *int64 // nil: a virtual member
}

// PocketChildOf returns the owner of account id when it is an active child
// member of the household; nil otherwise (a shared account, an adult's, a
// child who left or an unknown account).
func PocketChildOf(ctx context.Context, tx *store.Tx, householdID, accountID int64) (*PocketChild, error) {
	var c PocketChild
	err := tx.Raw.QueryRow(ctx, `
		SELECT m.id, m.user_id FROM accounts a
		JOIN memberships m ON m.id = a.owner_member_id AND m.household_id = a.household_id
		WHERE a.id = $1 AND a.household_id = $2 AND m.role = 'child' AND m.left_at IS NULL`,
		accountID, householdID).Scan(&c.MemberID, &c.UserID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// PocketPayment is the transfer recorded for a rule's due date. Created is
// false when that due date was paid before (nothing new was written).
type PocketPayment struct {
	Transaction Transaction
	Created     bool
}

// PayPocketMoney records the transfer of rule's due date due (owner, adult):
// one transfer from the rule's account into the child's wallet
// (purpose allowance, in the presser's name, without a confirmation request),
// its link to the rule and due date, the rule's next due date, and the
// child's "pocket money arrived" notice when the child has Telegram — all in
// one database transaction under the rule's row lock.
//
// A due date is handled once (pocket_money_payments): when it already has a
// transfer, that transfer is returned (Created false) — a double tap never
// pays twice; when it was skipped or its transfer was deleted, it is closed
// (access.Conflict(PocketMoved)). Otherwise the rule must still be due on
// that date (PocketMoved when it was edited past it) and be active
// (PocketPaused, PocketArchived, PocketEnded), the wallet must still be a
// child's (422 toAccountId: not_child) and the source must not have become
// one (422 accountId: child_wallet); an archived account is the ledger's 422.
func (s *Service) PayPocketMoney(ctx context.Context, userID, householdID, ruleID int64, due time.Time, source string) (PocketPayment, error) {
	var out PocketPayment
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageLedger)
		if err != nil {
			return err
		}
		rule, err := LockPocketRule(ctx, tx, householdID, ruleID)
		if err != nil {
			return err
		}
		due = recur.Civil(due)
		var paid *int64
		err = tx.Raw.QueryRow(ctx, "SELECT transaction_id FROM pocket_money_payments WHERE rule_id = $1 AND due_on = $2",
			rule.ID, due).Scan(&paid)
		switch {
		case err == nil:
			// Handled already. A rule still pointing at that date (edits never
			// put it back on a handled date, but be safe) moves on.
			if rule.NextDueOn.Equal(due) {
				if _, err := MovePocketDue(ctx, tx, householdID, rule.ID, due, rule.Schedule().Next(due)); err != nil {
					return err
				}
			}
			if paid == nil {
				return access.Conflict(PocketMoved) // skipped, or its transfer was deleted
			}
			row, err := tx.GetTransaction(ctx, db.GetTransactionParams{ID: *paid, HouseholdID: householdID})
			if err != nil {
				return err
			}
			out = PocketPayment{Transaction: forMember(m, transactionFrom(row))}
			return nil
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		switch {
		case rule.ArchivedAt != nil:
			return access.Conflict(PocketArchived)
		case rule.PausedAt != nil:
			return access.Conflict(PocketPaused)
		case !rule.NextDueOn.Equal(due):
			return access.Conflict(PocketMoved)
		case rule.Ended():
			return access.Conflict(PocketEnded)
		}
		child, err := PocketChildOf(ctx, tx, householdID, rule.ToAccountID)
		if err != nil {
			return err
		}
		if child == nil {
			return access.Invalid("toAccountId", ReasonNotChild)
		}
		// The source may have become a child's wallet since the rule was made
		// (its owner turned into a child, or it was given to one): never move
		// money from one child's wallet to another.
		if src, err := PocketChildOf(ctx, tx, householdID, rule.AccountID); err != nil {
			return err
		} else if src != nil {
			return access.Invalid("accountId", ReasonChildWallet)
		}
		row, created, err := s.create(ctx, tx, m, NewTransaction{
			Type: TypeTransfer, AmountMinor: rule.AmountMinor, AccountID: rule.AccountID, ToAccountID: rule.ToAccountID,
			Purpose: PurposeAllowance, Note: rule.Note, Source: source, noConfirm: true,
		})
		if err != nil {
			return err
		}
		if !created {
			return access.ErrConflict // no client id: cannot happen
		}
		if _, err := tx.Raw.Exec(ctx, `INSERT INTO pocket_money_payments (household_id, rule_id, due_on, transaction_id, created_by)
			VALUES ($1, $2, $3, $4, $5)`, householdID, rule.ID, due, row.ID, m.ID); err != nil {
			return err
		}
		moved, err := MovePocketDue(ctx, tx, householdID, rule.ID, due, rule.Schedule().Next(due))
		if err != nil {
			return err
		}
		if !moved {
			return access.ErrConflict // the row lock is held: cannot happen
		}
		if child.UserID != nil {
			p := notify.PocketMoneyPayload{
				HouseholdID: householdID, RuleID: rule.ID, TransactionID: row.ID, AmountMinor: row.AmountMinor,
				Currency: row.Currency, ToAccountID: rule.ToAccountID, DueOn: due.Format(time.DateOnly),
			}
			key := notify.KindPocketMoney + ":" + strconv.FormatInt(row.ID, 10)
			if _, err := notify.Enqueue(ctx, tx, householdID, *child.UserID, notify.KindPocketMoney, p, key, s.now()); err != nil {
				return err
			}
		}
		out = PocketPayment{Transaction: forMember(m, transactionFrom(row)), Created: true}
		return nil
	})
	if err != nil {
		return PocketPayment{}, err
	}
	return out, nil
}
