package circle

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// The notices step of shared utility payments, like notices.go: the
// recipients are owners and adults of another household, so the step runs as
// the connection owner (store.Tx.AsSystem) inside the user transaction, after
// the payment was written or decided under RLS. What it trusts and checks:
//
//   - it takes nothing from the request but the payment id, which this
//     transaction just wrote or decided under RLS;
//   - it re-reads the payment itself (utilityNoticeSQL), only when the caller
//     sees the circle and is an owner or adult of the household the notice
//     speaks for: the paying one for a new payment, the service's one for a
//     rejection. Otherwise nothing is enqueued and the transaction fails;
//   - recipients come from the database alone (utilityRecipientsSQL): real
//     owners and adults of the other household, active in the circle (the
//     household not archived), never the caller;
//   - payloads carry what the circle shows: labels, the circle's name, the
//     shared service's kind, name and property name AS THEY WERE WHEN B PAID
//     (the payment's own snapshot — never read from the household's tables, so
//     a rename after unsharing does not reach the other household), the
//     author's display name, the period, amount and note.
//
// The removal notice (a confirmed payment deleted) is enqueued by the
// database trigger circle_utility_payments_removed from the same snapshot.
//
// Dedupe keys carry the payment's version: a retried write enqueues nothing new.

var errUtilityNoticeRefused = errors.New("circle: notice about a payment the caller does not act for")

// utilityNoticeSQL (system step): the payment with what its notice shows, only
// when the caller may act for the paying household ($2 false) or the
// service's household ($2 true) in a circle they see.
const utilityNoticeSQL = `
SELECT p.id, p.share_id, p.circle_id, c.name, p.service_household_id, sh.label, p.payer_household_id, ph.label,
       p.period, p.paid_on, p.amount_minor, p.currency, p.note, p.updated_at,
       p.service_kind, p.service_name, p.property_name
FROM circle_utility_payments p
JOIN circles c ON c.id = p.circle_id
JOIN circle_households sh ON sh.circle_id = p.circle_id AND sh.household_id = p.service_household_id
JOIN circle_households ph ON ph.circle_id = p.circle_id AND ph.household_id = p.payer_household_id
WHERE p.id = $1
  AND p.circle_id IN (SELECT app_circle_ids())
  AND CASE WHEN $2::bool THEN p.service_household_id IN (SELECT app_manage_household_ids())
           ELSE p.payer_household_id IN (SELECT app_manage_household_ids()) END`

// utilityRecipientsSQL (system step): the real owners and adults of household
// $2, active in circle $1 and not archived, except user $3.
const utilityRecipientsSQL = `
SELECT DISTINCT ON (m.user_id) m.user_id::bigint, ch.label
FROM circle_households ch
JOIN households h ON h.id = ch.household_id AND h.archived_at IS NULL
JOIN memberships m ON m.household_id = ch.household_id AND m.left_at IS NULL AND m.user_id IS NOT NULL
                  AND m.role IN ('owner', 'adult')
WHERE ch.circle_id = $1 AND ch.household_id = $2 AND ch.left_at IS NULL AND m.user_id <> $3
ORDER BY m.user_id`

// noticeUtilityPayment enqueues, for a new payment (rejected false), the
// confirmation request to the service's household; for a rejection (true),
// the notice to the paying household.
func (s *Service) noticeUtilityPayment(ctx context.Context, tx *store.Tx, paymentID int64, rejected bool) error {
	return tx.AsSystem(ctx, func() error {
		var p notify.CircleUtilityPaymentPayload
		var period, paidOn, updated time.Time
		err := tx.Raw.QueryRow(ctx, utilityNoticeSQL, paymentID, rejected).Scan(
			&p.PaymentID, &p.ShareID, &p.CircleID, &p.CircleName, &p.ServiceHouseholdID, &p.ServiceLabel,
			&p.PayerHouseholdID, &p.PayerLabel, &period, &paidOn, &p.AmountMinor, &p.Currency, &p.Note, &updated,
			&p.ServiceKind, &p.ServiceName, &p.PropertyName)
		if errors.Is(err, pgx.ErrNoRows) {
			return errUtilityNoticeRefused
		}
		if err != nil {
			return err
		}
		p.Period, p.PaidOn, p.Version = ledger.FormatPeriod(period), paidOn.Format(time.DateOnly), updated.UnixMicro()
		caller, err := callerID(ctx, tx)
		if err != nil {
			return err
		}
		var name string
		switch err := tx.Raw.QueryRow(ctx, paymentAuthorNamesSQL, []int64{paymentID}).Scan(new(int64), &name); {
		case err == nil:
			p.CreatedByName = name
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		kind, to := notify.KindCircleUtilityPayment, p.ServiceHouseholdID
		if rejected {
			kind, to = notify.KindCircleUtilityPaymentRejected, p.PayerHouseholdID
		}
		key := kind + ":" + strconv.FormatInt(p.PaymentID, 10) + ":" + strconv.FormatInt(p.Version, 10)
		rows, err := tx.Raw.Query(ctx, utilityRecipientsSQL, p.CircleID, to, caller)
		if err != nil {
			return err
		}
		type recipient struct {
			user  int64
			label string
		}
		rs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (recipient, error) {
			var x recipient
			err := r.Scan(&x.user, &x.label)
			return x, err
		})
		if err != nil {
			return err
		}
		for _, r := range rs {
			p.RecipientHouseholdID, p.RecipientLabel = to, r.label
			if _, err := notify.Enqueue(ctx, tx, to, r.user, kind, p, key, s.now()); err != nil {
				return err
			}
		}
		return nil
	})
}
