package notify

import (
	"context"
	"encoding/json"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Xonadonlararo kommunal (0012_shared_utilities.sql): a household of a family
// circle paid another household's shared utility bill. Like every circle
// kind, these go to owners and adults of another household and are enqueued
// only in the narrow system step of the user transaction that wrote the
// payment or decided it (internal/circle). Each row's household_id is the
// recipient's household.
const (
	// KindCircleUtilityPayment asks the service's household (owners and
	// adults) to confirm or reject a payment of its bill
	// (CircleUtilityPaymentPayload). The decision is
	// circle.Service.ConfirmUtilityPayment with Version.
	KindCircleUtilityPayment = "circle_utility_payment"
	// KindCircleUtilityPaymentRejected tells the paying household (owners and
	// adults) that the service's household rejected its payment.
	KindCircleUtilityPaymentRejected = "circle_utility_payment_rejected"
	// KindCircleUtilityPaymentRemoved tells the service's household (owners
	// and adults) that a payment it had confirmed is gone (the payer deleted
	// its expense): the month is unpaid again. Enqueued by the database
	// trigger circle_utility_payments_removed (0012), the payload built there
	// from the deleted row alone.
	KindCircleUtilityPaymentRemoved = "circle_utility_payment_removed"
)

// CircleUtilityPaymentPayload describes a payment of a shared service. It
// carries only what the circle shows of the shared service (its kind, name
// and property name) and of the households (labels), the author's display
// name, the period, the amount and the note: never readings, tariffs,
// accounts or anything of a household's ledger.
type CircleUtilityPaymentPayload struct {
	CircleID             int64  `json:"circleId"`
	CircleName           string `json:"circleName"`
	ShareID              int64  `json:"shareId"`
	PaymentID            int64  `json:"paymentId"`
	ServiceKind          string `json:"serviceKind"`
	ServiceName          string `json:"serviceName"`
	PropertyName         string `json:"propertyName"`
	ServiceHouseholdID   int64  `json:"serviceHouseholdId"`
	ServiceLabel         string `json:"serviceLabel"`
	PayerHouseholdID     int64  `json:"payerHouseholdId"`
	PayerLabel           string `json:"payerLabel"`
	Period               string `json:"period"` // YYYY-MM
	PaidOn               string `json:"paidOn"` // YYYY-MM-DD
	AmountMinor          int64  `json:"amountMinor"`
	Currency             string `json:"currency"`
	Note                 string `json:"note"`
	CreatedByName        string `json:"createdByName"`
	RecipientHouseholdID int64  `json:"recipientHouseholdId"`
	RecipientLabel       string `json:"recipientLabel"`
	Version              int64  `json:"version"` // the payment's updated_at in Unix microseconds
}

// utilityPaymentStatusSQL: the payment's confirmation status (” when it is
// gone: the payer deleted its expense).
const utilityPaymentStatusSQL = `SELECT COALESCE((SELECT confirm_status FROM circle_utility_payments WHERE id = $1), '')`

// utilityPaymentCurrent re-checks a payment notice (after circleCurrent's
// recipient check): a request is sent while the payment is still pending, a
// rejection while it is still rejected, a removal while it is still gone.
func utilityPaymentCurrent(ctx context.Context, tx *store.Tx, r db.ClaimDueNotificationsRow) (bool, error) {
	var p struct {
		PaymentID int64 `json:"paymentId"`
	}
	if json.Unmarshal(r.Payload, &p) != nil || p.PaymentID <= 0 {
		return false, nil
	}
	var status string
	if err := tx.Raw.QueryRow(ctx, utilityPaymentStatusSQL, p.PaymentID).Scan(&status); err != nil {
		return false, err
	}
	switch r.Kind {
	case KindCircleUtilityPayment:
		return status == "pending", nil
	case KindCircleUtilityPaymentRemoved:
		return status == "", nil
	}
	return status == "rejected", nil
}

// sharedBillPaidSQL: a confirmed circle payment covers the bill of $2's month.
const sharedBillPaidSQL = `
SELECT EXISTS (
  SELECT 1 FROM circle_utility_payments
  WHERE service_id = $1 AND period = date_trunc('month', $2::date::timestamp)::date AND confirm_status = 'confirmed'
)`

// utilityBillOpen is UtilityBillOpen that also counts the bill paid when
// another household of a family circle paid it and this one confirmed it
// (xonadonlararo kommunal): no "unpaid bill" reminder for it.
func utilityBillOpen(ctx context.Context, tx *store.Tx, serviceID int64, billOn time.Time) (bool, error) {
	open, err := tx.UtilityBillOpen(ctx, db.UtilityBillOpenParams{ServiceID: serviceID, BillOn: billOn})
	if err != nil || !open {
		return open, err
	}
	var covered bool
	if err := tx.Raw.QueryRow(ctx, sharedBillPaidSQL, serviceID, billOn).Scan(&covered); err != nil {
		return false, err
	}
	return !covered, nil
}
