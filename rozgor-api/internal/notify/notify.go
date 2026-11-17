// Package notify is the notification outbox: rows of the `notifications`
// table are enqueued in the same database transaction as the event that
// causes them (the ledger does that on the user path, the reminder scheduler
// on the system path), and a scheduler delivers them through a Notifier.
//
// Delivery is at-least-once per row and at-most-once per (user, dedupe_key):
// a repeated key inserts nothing. When the Notifier is disabled (bot off),
// rows simply wait until it is enabled or they expire (Retention).
//
// Payloads are JSON objects; their shapes are the *Payload types below (the
// bot decodes Notification.Payload by Kind).
package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Notification kinds.
const (
	// KindConfirmRequest asks the named member to confirm or reject a
	// transaction (ConfirmRequestPayload). Sent to confirmMemberId's user.
	KindConfirmRequest = "confirm_request"
	// KindConfirmRejected tells the author that their transaction was
	// rejected (ConfirmRejectedPayload). Sent to the author's user.
	KindConfirmRejected = "confirm_rejected"
	// KindDebtDue reminds of a debt's due date (DebtDuePayload).
	KindDebtDue = "debt_due"
	// KindDebtPlan reminds of a monthly plan payment (DebtPlanPayload).
	KindDebtPlan = "debt_plan"
)

// ConfirmRequestPayload: the receiver of a transfer, or the other side of an
// internal debt, is asked to confirm. Reason is "created" or "changed" (the
// amount, an account or the debt link of an already recorded transaction
// changed, so the earlier answer no longer applies).
type ConfirmRequestPayload struct {
	HouseholdID     int64   `json:"householdId"`
	TransactionID   int64   `json:"transactionId"`
	Type            string  `json:"type"` // transfer | expense
	AmountMinor     int64   `json:"amountMinor"`
	Currency        string  `json:"currency"`
	ToAmountMinor   *int64  `json:"toAmountMinor"` // transfer: what reached the receiver
	ToCurrency      *string `json:"toCurrency"`
	AccountID       *int64  `json:"accountId"`
	ToAccountID     *int64  `json:"toAccountId"`
	AuthorMemberID  int64   `json:"authorMemberId"`  // who recorded it
	ConfirmMemberID int64   `json:"confirmMemberId"` // who is asked (the recipient)
	DebtID          *int64  `json:"debtId"`          // internal debt, if linked
	DebtDeltaMinor  *int64  `json:"debtDeltaMinor"`
	Note            string  `json:"note"`
	Reason          string  `json:"reason"`
}

// ConfirmRejectedPayload: the named member rejected the author's transaction.
type ConfirmRejectedPayload struct {
	HouseholdID        int64  `json:"householdId"`
	TransactionID      int64  `json:"transactionId"`
	Type               string `json:"type"`
	AmountMinor        int64  `json:"amountMinor"`
	Currency           string `json:"currency"`
	AuthorMemberID     int64  `json:"authorMemberId"`
	RejectedByMemberID int64  `json:"rejectedByMemberId"`
	Note               string `json:"note"`
}

// Reminder stages.
const (
	StageBefore  = "before"  // debt_due: 3 days before; debt_plan: the day before
	StageDue     = "due"     // debt_due: on the due date
	StageOverdue = "overdue" // debt_due: weekly after the due date (OverdueWeek 1..4)
	StageDay     = "day"     // debt_plan: on the payment day
)

// DebtDuePayload reminds of an external debt's due date. Direction "lent":
// the counterparty owes us; "borrowed": we owe them.
type DebtDuePayload struct {
	HouseholdID      int64  `json:"householdId"`
	DebtID           int64  `json:"debtId"`
	Stage            string `json:"stage"`       // before | due | overdue
	OverdueWeek      int    `json:"overdueWeek"` // 1..4 for overdue, else 0
	DueOn            string `json:"dueOn"`       // YYYY-MM-DD
	Direction        string `json:"direction"`
	Currency         string `json:"currency"`
	BalanceMinor     int64  `json:"balanceMinor"` // when enqueued
	CounterpartyID   int64  `json:"counterpartyId"`
	CounterpartyName string `json:"counterpartyName"`
	Title            string `json:"title"`
}

// DebtPlanPayload reminds of a monthly plan payment of an external debt.
type DebtPlanPayload struct {
	HouseholdID      int64  `json:"householdId"`
	DebtID           int64  `json:"debtId"`
	Stage            string `json:"stage"`     // before | day
	PaymentOn        string `json:"paymentOn"` // YYYY-MM-DD, the plan day of that month
	PlanAmountMinor  int64  `json:"planAmountMinor"`
	Direction        string `json:"direction"`
	Currency         string `json:"currency"`
	BalanceMinor     int64  `json:"balanceMinor"` // when enqueued
	CounterpartyID   int64  `json:"counterpartyId"`
	CounterpartyName string `json:"counterpartyName"`
	Title            string `json:"title"`
}

// Notification is one row handed to a Notifier. It is for exactly one of a
// user (UserID, with their TelegramID and Locale: it is rendered in that
// user's language) or, from 4-bosqich, a household's Telegram group (ChatID:
// the group's chat id; UserID and TelegramID are 0 and Locale is "uz" — the
// bot renders it in the language of the household's acting owner).
type Notification struct {
	ID          int64
	HouseholdID int64
	UserID      int64
	ChatID      int64
	TelegramID  int64
	Locale      string // the user's locale (uz, uz-Cyrl, ru)
	Kind        string
	Payload     json.RawMessage
	Attempt     int // 1 on the first delivery attempt
	CreatedAt   time.Time
}

// Notifier delivers notifications (the Telegram bot implements it).
type Notifier interface {
	// Enabled reports whether delivery is possible now; when false the
	// scheduler leaves every row waiting.
	Enabled() bool
	// Notify delivers one notification. An error schedules a retry with
	// backoff; an error wrapping ErrPermanent gives up on the row at once
	// (e.g. the user blocked the bot).
	Notify(ctx context.Context, n Notification) error
}

// ErrPermanent marks a delivery error that retrying cannot fix.
var ErrPermanent = errors.New("permanent delivery failure")

// ErrRecipientGone is a permanent failure about the recipient, not the
// notification: a group the bot was removed from, that no longer exists or
// moved to a chat that is not linked to the household. It wraps
// ErrPermanent; for a group's budget alert or monthly report the scheduler
// then queues the same notification for the household's owners.
var ErrRecipientGone = fmt.Errorf("recipient gone: %w", ErrPermanent)

// Disabled is the Notifier used while the bot is off: nothing is delivered.
type Disabled struct{}

// Enabled implements Notifier.
func (Disabled) Enabled() bool { return false }

// Notify implements Notifier.
func (Disabled) Notify(context.Context, Notification) error { return errors.New("notifier disabled") }

// Enqueue inserts one notification in tx; a repeated (user, dedupeKey) is a
// no-op and returns false. It works on the user path (the policy lets a
// member notify people of their own households) and on the system path.
func Enqueue(ctx context.Context, tx *store.Tx, householdID, userID int64, kind string, payload any, dedupeKey string, sendAfter time.Time) (bool, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return false, err
	}
	n, err := tx.EnqueueNotification(ctx, db.EnqueueNotificationParams{
		HouseholdID: householdID, UserID: &userID, Kind: kind, Payload: b, DedupeKey: dedupeKey, SendAfter: sendAfter,
	})
	return n == 1, err
}

// EnqueueChat inserts one notification for a household's Telegram group
// (chatID) in tx; a repeated (chat, dedupeKey) is a no-op and returns false.
// System path only: the application role cannot insert chat rows.
func EnqueueChat(ctx context.Context, tx *store.Tx, householdID, chatID int64, kind string, payload any, dedupeKey string, sendAfter time.Time) (bool, error) {
	b, err := json.Marshal(payload)
	if err != nil {
		return false, err
	}
	n, err := tx.EnqueueChatNotification(ctx, db.EnqueueChatNotificationParams{
		HouseholdID: householdID, ChatID: &chatID, Kind: kind, Payload: b, DedupeKey: dedupeKey, SendAfter: sendAfter,
	})
	return n == 1, err
}
