package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Choʻntak puli (migrations/0011_pocket_money.sql) notification kinds.
const (
	// KindPocketDue reminds of a pocket money rule's due date
	// (PocketDuePayload): on the day (StageDue) and once RecurringOverdueDays
	// after (StageOverdue), each only while the rule is active and still due
	// on that date. Created only by the scheduler. It goes to the rule's
	// creator while they are an active owner or adult with Telegram, else to
	// the household's owners; only to a wallet that is still a child's.
	KindPocketDue = "pocket_due"
	// KindPocketMoney tells the child that pocket money arrived
	// (PocketMoneyPayload). Enqueued by the ledger with the transfer, on the
	// paying parent's user path; sent while the transfer still goes into the
	// recipient's wallet. Virtual children get none (no user).
	KindPocketMoney = "pocket_money"
)

// PocketDuePayload: a rule's pocket money is due on DueOn. Paying it is
// ledger.Service.PayPocketMoney with that date; skipping it is
// pocket.Service.Skip with the same date.
type PocketDuePayload struct {
	HouseholdID   int64  `json:"householdId"`
	RuleID        int64  `json:"ruleId"`
	Stage         string `json:"stage"` // due | overdue
	DueOn         string `json:"dueOn"` // YYYY-MM-DD
	AmountMinor   int64  `json:"amountMinor"`
	Currency      string `json:"currency"`
	AccountID     int64  `json:"accountId"`
	ToAccountID   int64  `json:"toAccountId"`
	ChildMemberID int64  `json:"childMemberId"`
}

// PocketMoneyPayload: the transfer TransactionID paid the rule's DueOn into
// the child's account ToAccountID.
type PocketMoneyPayload struct {
	HouseholdID   int64  `json:"householdId"`
	RuleID        int64  `json:"ruleId"`
	TransactionID int64  `json:"transactionId"`
	AmountMinor   int64  `json:"amountMinor"`
	Currency      string `json:"currency"`
	ToAccountID   int64  `json:"toAccountId"`
	DueOn         string `json:"dueOn"` // YYYY-MM-DD
}

// PocketOccurrences returns the reminders of a pocket money rule due on dueOn
// (a civil date) that fire in (now−lookback, now]: on the day and
// RecurringOverdueDays after, at ReminderHour in loc.
func PocketOccurrences(dueOn time.Time, loc *time.Location, now time.Time, lookback time.Duration) []Occurrence {
	y, m, d := civil(dueOn.UTC())
	date := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	return inWindow([]Occurrence{
		{Kind: KindPocketDue, Stage: StageDue, Date: date, At: at(y, m, d, loc)},
		{Kind: KindPocketDue, Stage: StageOverdue, Date: date, At: at(y, m, d+RecurringOverdueDays, loc)},
	}, now, lookback)
}

// pocketReminderSQL lists the rules reminded of (PocketActiveSQL) due in
// [$1, $2], once per recipient: the creator while they are an active owner or
// adult with a user, else every real owner of the household.
const pocketReminderSQL = `
SELECT r.id, r.household_id, r.amount_minor, r.currency, r.account_id, r.to_account_id, r.next_due_on,
       h.timezone, ch.id, rcpt.user_id
FROM pocket_money_rules r
JOIN households h ON h.id = r.household_id AND h.archived_at IS NULL` + PocketPayableSQL + `
JOIN memberships cm ON cm.id = r.created_by
JOIN LATERAL (
  SELECT cm.user_id::bigint AS user_id
  WHERE cm.left_at IS NULL AND cm.user_id IS NOT NULL AND cm.role IN ('owner', 'adult')
  UNION ALL
  SELECT o.user_id::bigint FROM memberships o
  WHERE NOT (cm.left_at IS NULL AND cm.user_id IS NOT NULL AND cm.role IN ('owner', 'adult'))
    AND o.household_id = r.household_id AND o.role = 'owner' AND o.left_at IS NULL AND o.user_id IS NOT NULL
) rcpt ON true
WHERE ` + PocketActiveSQL + `
  AND r.next_due_on BETWEEN $1 AND $2
ORDER BY r.id, rcpt.user_id`

// PocketPayableSQL joins what ledger.PayPocketMoney requires of a rule r's
// accounts: both active, the wallet an active child's (ch), the source not
// one (so is NULL — PocketActiveSQL says so), so that no reminder is sent
// for a rule that cannot be paid.
const PocketPayableSQL = `
JOIN accounts sa ON sa.id = r.account_id AND sa.archived_at IS NULL
JOIN accounts ta ON ta.id = r.to_account_id AND ta.archived_at IS NULL
JOIN memberships ch ON ch.id = ta.owner_member_id AND ch.household_id = r.household_id
                   AND ch.role = 'child' AND ch.left_at IS NULL
LEFT JOIN memberships so ON so.id = sa.owner_member_id AND so.household_id = r.household_id
                        AND so.role = 'child' AND so.left_at IS NULL`

// PocketActiveSQL is the condition, on a rule r joined by PocketPayableSQL,
// of a rule that is reminded of: active (not archived, paused or ended) and
// payable. The upcoming payments (planning) list exactly these rules.
const PocketActiveSQL = `r.archived_at IS NULL AND r.paused_at IS NULL
  AND (r.ends_on IS NULL OR r.next_due_on <= r.ends_on) AND so.id IS NULL`

// pocketDueOpenSQL: rule $1 is active, still due on $2 and can be paid.
const pocketDueOpenSQL = `
SELECT EXISTS (
  SELECT 1 FROM pocket_money_rules r
  JOIN households h ON h.id = r.household_id AND h.archived_at IS NULL` + PocketPayableSQL + `
  WHERE r.id = $1 AND r.next_due_on = $2::date AND ` + PocketActiveSQL + `
)`

// enqueuePocketReminders enqueues the due reminders of pocket money rules
// (EnqueueReminders' part for them).
func enqueuePocketReminders(ctx context.Context, tx *store.Tx, now time.Time, lookback time.Duration) (int, error) {
	// A window wide enough for any reminder in the lookback and any time zone:
	// due (today) and overdue (RecurringOverdueDays after).
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	rows, err := tx.Raw.Query(ctx, pocketReminderSQL, today.AddDate(0, 0, -(RecurringOverdueDays+2)), today.AddDate(0, 0, 2))
	if err != nil {
		return 0, err
	}
	type due struct {
		p      PocketDuePayload
		dueOn  time.Time
		tz     string
		userID int64
	}
	var all []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.p.RuleID, &d.p.HouseholdID, &d.p.AmountMinor, &d.p.Currency, &d.p.AccountID, &d.p.ToAccountID,
			&d.dueOn, &d.tz, &d.p.ChildMemberID, &d.userID); err != nil {
			rows.Close()
			return 0, err
		}
		all = append(all, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	inserted := 0
	for _, d := range all {
		for _, o := range PocketOccurrences(d.dueOn, location(d.tz), now, lookback) {
			p := d.p
			p.Stage, p.DueOn = o.Stage, o.Date.Format(time.DateOnly)
			ok, err := Enqueue(ctx, tx, p.HouseholdID, d.userID, o.Kind, p, o.Key(p.RuleID), o.At)
			if err != nil {
				return inserted, fmt.Errorf("enqueue reminder for pocket money rule %d: %w", p.RuleID, err)
			}
			if ok {
				inserted++
			}
		}
	}
	return inserted, nil
}

// pocketCurrent is stillCurrent for the pocket money kinds (handled false for
// other kinds): a reminder needs an owner or adult and a rule still due on
// its date; a notice needs the transfer still going into the recipient's
// wallet.
func pocketCurrent(ctx context.Context, tx *store.Tx, r db.ClaimDueNotificationsRow, uid int64, role string) (current, handled bool, err error) {
	var p struct {
		RuleID        int64  `json:"ruleId"`
		TransactionID int64  `json:"transactionId"`
		DueOn         string `json:"dueOn"`
	}
	switch r.Kind {
	case KindPocketDue, KindPocketMoney:
	default:
		return false, false, nil
	}
	if json.Unmarshal(r.Payload, &p) != nil {
		return false, true, nil
	}
	if r.Kind == KindPocketMoney {
		err = tx.Raw.QueryRow(ctx, childTransferSQL, p.TransactionID, r.HouseholdID, uid).Scan(&current)
		return current, true, err
	}
	if !(access.Membership{Role: role}).Can(access.ManageLedger) {
		return false, true, nil
	}
	d, perr := time.Parse(time.DateOnly, p.DueOn)
	if perr != nil {
		return false, true, nil
	}
	err = tx.Raw.QueryRow(ctx, pocketDueOpenSQL, p.RuleID, d).Scan(&current)
	return current, true, err
}
