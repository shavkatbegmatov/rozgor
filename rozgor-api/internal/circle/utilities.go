package circle

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Xonadonlararo kommunal (migrations/0012_shared_utilities.sql, CLAUDE.md
// "Xonadonlararo kommunal"): a household (A) shares one of its utility
// services with a circle it belongs to; another member household (B) pays a
// month of it. The payment is an ordinary expense in B's ledger (through
// internal/ledger) plus a circle record that A confirms or rejects; A's
// ledger is never written. A confirmed payment makes the month paid in A's
// utility status and reminders (internal/utility, internal/notify).
//
// What the circle sees of a shared service is fixed here (SharedUtility):
// kind, name, property name, the last four characters of the account number,
// currency, billing day, the current month, the expected amount A's app
// computes and whether the month is paid. The application role cannot read
// another household's services, so those few fields are read in a narrow
// system step (store.Tx.AsSystem) by sharedDetails: only for shares the caller
// was shown under RLS, bounded again by app_circle_ids(), returning nothing
// else (readings and the tariff stay inside the step: only the computed
// amount leaves it). Notices to the other household go through the same kind
// of step (utility_notices.go).

// Limits of shared utilities.
const (
	// MaxSharedPerCircle: the active shares of one household in one circle.
	MaxSharedPerCircle = 20
	// MaxPendingUtilityPayments: the pending payments of one household for
	// one shared service.
	MaxPendingUtilityPayments = 5
	// maxSharePayments: the payments listed per share (newest first).
	maxSharePayments = 20
	// PaidOnMonthsBefore: a payment's day is at most this many months before
	// the first day of the month it pays (paying ahead), never in the future.
	PaidOnMonthsBefore = 1

	LimitSharedUtilities        = "shared_utilities"
	LimitUtilityPaymentsPending = "utility_payments_pending"

	// ParentsHelpKey is the system_key of the expense category a payment is
	// recorded under by default («Ota-onaga yordam»); «Kommunal toʻlovlar»
	// when the household has none.
	ParentsHelpKey = "parents_help"
	utilitiesKey   = "utilities"
)

// Advisory lock classes of this file (kept here rather than in internal/access
// so they never collide in merges; the values are outside access's range).
const (
	// lockClassShare serialises the payments of one share (the pending limit
	// and the client-id replay).
	lockClassShare int32 = 0x525a0030
	// lockClassShareLimit serialises the sharing of one household's services
	// (the per-circle limit).
	lockClassShareLimit int32 = 0x525a0031
)

// UtilityPayment is the contract's SharedUtilityPayment.
type UtilityPayment struct {
	ID                 int64     `json:"id"`
	ShareID            int64     `json:"shareId"`
	CircleID           int64     `json:"circleId"`
	ServiceHouseholdID int64     `json:"serviceHouseholdId"`
	ServiceName        string    `json:"serviceName"`  // as when paid
	PropertyName       string    `json:"propertyName"` // as when paid
	PayerHouseholdID   int64     `json:"payerHouseholdId"`
	PayerLabel         string    `json:"payerLabel"`
	Period             string    `json:"period"`
	PaidOn             Date      `json:"paidOn"`
	AmountMinor        int64     `json:"amountMinor"`
	Currency           string    `json:"currency"`
	Note               string    `json:"note"`
	ConfirmStatus      string    `json:"confirmStatus"`
	CreatedByName      string    `json:"createdByName"`
	CanConfirm         bool      `json:"canConfirm"`
	IsMine             bool      `json:"isMine"`
	TransactionID      *int64    `json:"transactionId"`
	CreatedAt          time.Time `json:"createdAt"`
	UpdatedAt          time.Time `json:"updatedAt"`
}

// Version is the payment's version for ConfirmUtilityPayment (updated_at in
// Unix microseconds, as notify.CircleUtilityPaymentPayload.Version carries it).
func (p UtilityPayment) Version() int64 { return p.UpdatedAt.UnixMicro() }

// SharedUtility is the contract's SharedUtility: a shared service as the
// circle sees it.
type SharedUtility struct {
	ID                int64            `json:"id"`
	HouseholdID       int64            `json:"householdId"`
	HouseholdLabel    string           `json:"householdLabel"`
	IsMine            bool             `json:"isMine"`
	Kind              string           `json:"kind"`
	Name              string           `json:"name"`
	PropertyName      string           `json:"propertyName"`
	AccountLast4      *string          `json:"accountLast4"`
	Currency          string           `json:"currency"`
	BillingDay        *int32           `json:"billingDay"`
	Period            string           `json:"period"`
	ExpectedCostMinor *int64           `json:"expectedCostMinor"`
	PeriodPaid        bool             `json:"periodPaid"`
	Payments          []UtilityPayment `json:"payments"`
}

// SharedUtilities is the circle's list (the contract's listSharedUtilities):
// the shared services, and the caller's own pending payments of shares that
// are no longer shown (stopped, or their household left) — still theirs to
// see and to withdraw.
type SharedUtilities struct {
	Items          []SharedUtility  `json:"items"`
	MyOtherPending []UtilityPayment `json:"myOtherPending"`
}

// ServiceShare is the contract's ServiceCircleShare: one circle of the
// service's household and whether the service is shared with it.
type ServiceShare struct {
	CircleID       int64            `json:"circleId"`
	CircleName     string           `json:"circleName"`
	CircleArchived bool             `json:"circleArchived"`
	Label          string           `json:"label"`
	Shared         bool             `json:"shared"`
	ShowAmount     bool             `json:"showAmount"`
	ShareID        *int64           `json:"shareId"`
	Payments       []UtilityPayment `json:"payments"`
}

// UtilityPaymentCreate is a request to pay a month of a shared service.
type UtilityPaymentCreate struct {
	FromHouseholdID int64
	AmountMinor     int64
	AccountID       int64
	CategoryID      *int64     // nil: «Ota-onaga yordam» (or «Kommunal toʻlovlar»)
	Period          *time.Time // nil: the current month (the service household's time zone)
	PaidOn          *time.Time // nil: today (the payer's time zone)
	Note            string
	ClientID        string
	Source          string // ledger.SourceApp (default) or ledger.SourceBot
}

// UtilityDecision confirms or rejects a payment.
type UtilityDecision struct {
	Accept bool
	// Version (optional): the payment's updatedAt as the caller saw it.
	Version *time.Time
}

// ── Rows ────────────────────────────────────────────────────────────────────

type paymentRow struct {
	ID, ShareID, CircleID, ServiceHouseholdID, ServiceID, PayerHouseholdID int64
	ServiceKind, ServiceName, PropertyName                                 string
	Period, PaidOn                                                         time.Time
	AmountMinor                                                            int64
	Currency, Note                                                         string
	TransactionID                                                          int64
	ConfirmStatus                                                          string
	ClientID                                                               pgtype.UUID
	CreatedBy                                                              int64
	CreatedAt, UpdatedAt                                                   time.Time
}

const paymentColumns = `id, share_id, circle_id, service_household_id, service_id, service_kind, service_name,
  property_name, payer_household_id, period, paid_on, amount_minor, currency, note, transaction_id, confirm_status,
  client_id, created_by, created_at, updated_at`

func scanPayment(row pgx.Row) (paymentRow, error) {
	var p paymentRow
	err := row.Scan(&p.ID, &p.ShareID, &p.CircleID, &p.ServiceHouseholdID, &p.ServiceID, &p.ServiceKind,
		&p.ServiceName, &p.PropertyName, &p.PayerHouseholdID, &p.Period, &p.PaidOn, &p.AmountMinor, &p.Currency,
		&p.Note, &p.TransactionID, &p.ConfirmStatus, &p.ClientID, &p.CreatedBy, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

func queryPayments(ctx context.Context, tx *store.Tx, sql string, args ...any) ([]paymentRow, error) {
	rows, err := tx.Raw.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (paymentRow, error) { return scanPayment(r) })
}

// shareRow is a share as the caller sees it under RLS.
type shareRow struct {
	ID, CircleID, HouseholdID, ServiceID int64
}

// activeSharesSQL: the circle's shares that are visible now — not stopped,
// made while the owner household is (still) in the circle.
const activeSharesSQL = `
SELECT s.id, s.circle_id, s.household_id, s.service_id
FROM circle_shared_services s
JOIN circle_households ch ON ch.circle_id = s.circle_id AND ch.household_id = s.household_id AND ch.left_at IS NULL
WHERE s.circle_id = $1 AND s.unshared_at IS NULL AND s.shared_at >= ch.joined_at
  AND ($2::bigint = 0 OR s.id = $2::bigint)
ORDER BY s.id`

func activeShares(ctx context.Context, tx *store.Tx, circleID, shareID int64) ([]shareRow, error) {
	rows, err := tx.Raw.Query(ctx, activeSharesSQL, circleID, shareID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (shareRow, error) {
		var s shareRow
		err := r.Scan(&s.ID, &s.CircleID, &s.HouseholdID, &s.ServiceID)
		return s, err
	})
}

// shareDetail is what the system step reads of a shared service.
type shareDetail struct {
	ShareID, HouseholdID, ServiceID  int64
	Kind, Name, PropertyName, Number string
	Currency                         string
	BillingDay                       *int32
	Period                           time.Time // the current month in the owner household's time zone
	Expected                         *int64    // nil also when the owner does not show the amount
	Paid                             bool
}

// sharedDetailsSQL (system step): the shown fields of the shares $1 — only
// shares of circles the caller sees, still active, of an active service of an
// active property of a household that is not archived. The tariff stays in
// the step (it only feeds the expected amount, and only when show_amount).
const sharedDetailsSQL = `
SELECT s.id, s.household_id, s.service_id, us.kind, us.name, p.name, us.account_number, us.currency,
       us.billing_day, us.tariff, h.timezone, s.show_amount
FROM circle_shared_services s
JOIN circle_households ch ON ch.circle_id = s.circle_id AND ch.household_id = s.household_id AND ch.left_at IS NULL
JOIN utility_services us ON us.id = s.service_id AND us.household_id = s.household_id AND us.archived_at IS NULL
JOIN properties p ON p.id = us.property_id AND p.household_id = us.household_id AND p.archived_at IS NULL
JOIN households h ON h.id = s.household_id AND h.archived_at IS NULL
WHERE s.id = ANY($1::bigint[]) AND s.unshared_at IS NULL AND s.shared_at >= ch.joined_at
  AND s.circle_id IN (SELECT app_circle_ids())
ORDER BY s.id`

// lastReadingsSQL (system step): the last two readings of the services $1
// (the services sharedDetailsSQL just returned).
const lastReadingsSQL = `
SELECT x.service_id, x.reading_on, x.value_milli, x.is_reset FROM (
  SELECT r.service_id, r.reading_on, (r.value * 1000)::bigint AS value_milli, r.is_reset,
         row_number() OVER (PARTITION BY r.service_id ORDER BY r.reading_on DESC) AS rn
  FROM meter_readings r WHERE r.service_id = ANY($1::bigint[])
) x WHERE x.rn <= 2
ORDER BY x.service_id, x.reading_on DESC`

// periodPaidSQL (system step): which of the services $1 have their month $2
// paid — a payment linked in the owner's ledger, or a confirmed circle payment.
const periodPaidSQL = `
SELECT x.id FROM unnest($1::bigint[], $2::date[]) AS x(id, period)
WHERE EXISTS (SELECT 1 FROM transactions t WHERE t.utility_service_id = x.id AND t.utility_period = x.period)
   OR EXISTS (SELECT 1 FROM circle_utility_payments cp
              WHERE cp.service_id = x.id AND cp.period = x.period AND cp.confirm_status = 'confirmed')`

// sharedDetails is the details step for the shares (already shown to the
// caller under RLS). It returns nothing beyond shareDetail.
func (s *Service) sharedDetails(ctx context.Context, tx *store.Tx, shares []shareRow) (map[int64]shareDetail, error) {
	out := make(map[int64]shareDetail, len(shares))
	if len(shares) == 0 {
		return out, nil
	}
	ids := make([]int64, len(shares))
	for i, sh := range shares {
		ids[i] = sh.ID
	}
	err := tx.AsSystem(ctx, func() error {
		rows, err := tx.Raw.Query(ctx, sharedDetailsSQL, ids)
		if err != nil {
			return err
		}
		tariffs := map[int64]meter.Tariff{}
		var svcIDs []int64
		var periods []time.Time
		for rows.Next() {
			var d shareDetail
			var tariff []byte
			var tz string
			var show bool
			if err := rows.Scan(&d.ShareID, &d.HouseholdID, &d.ServiceID, &d.Kind, &d.Name, &d.PropertyName, &d.Number,
				&d.Currency, &d.BillingDay, &tariff, &tz, &show); err != nil {
				rows.Close()
				return err
			}
			d.Period = ledger.PeriodOf(civil(s.now(), location(tz)))
			if show { // the owner may keep the amount (and so the consumption) to itself
				tariffs[d.ServiceID] = meter.ParseTariff(tariff)
			}
			out[d.ShareID] = d
			svcIDs = append(svcIDs, d.ServiceID)
			periods = append(periods, d.Period)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(svcIDs) == 0 {
			return nil
		}
		readings := map[int64][]meter.Reading{}
		rr, err := tx.Raw.Query(ctx, lastReadingsSQL, svcIDs)
		if err != nil {
			return err
		}
		for rr.Next() {
			var id, milli int64
			var on time.Time
			var reset bool
			if err := rr.Scan(&id, &on, &milli, &reset); err != nil {
				rr.Close()
				return err
			}
			readings[id] = append(readings[id], meter.Reading{On: on, Value: meter.Quantity(milli), Reset: reset})
		}
		if err := rr.Err(); err != nil {
			return err
		}
		paid := map[int64]bool{}
		pr, err := tx.Raw.Query(ctx, periodPaidSQL, svcIDs, periods)
		if err != nil {
			return err
		}
		for pr.Next() {
			var id int64
			if err := pr.Scan(&id); err != nil {
				pr.Close()
				return err
			}
			paid[id] = true
		}
		if err := pr.Err(); err != nil {
			return err
		}
		for k, d := range out {
			if t, shown := tariffs[d.ServiceID]; shown && len(readings[d.ServiceID]) == 2 {
				rs := readings[d.ServiceID]
				p := meter.Between(rs[1], rs[0])
				if c, ok := t.CostMinor(p.Consumption, p.Days); ok {
					d.Expected = &c
				}
			}
			d.Paid = paid[d.ServiceID]
			out[k] = d
		}
		return nil
	})
	return out, err
}

// last4 is the masked account number: its last four characters (spaces and
// dashes left out). A number of four characters or fewer would be shown
// whole, so it is not shown at all (nil), like a missing one.
func last4(number string) *string {
	n := strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '-' {
			return -1
		}
		return r
	}, number)
	if utf8.RuneCountInString(n) <= 4 {
		return nil
	}
	r := []rune(n)
	n = string(r[len(r)-4:])
	return &n
}

// ── Labels, names, the caller's households ──────────────────────────────────

// householdLabels: (circle, household) → label in the circles (any state:
// a payer that left keeps its name on old payments).
func householdLabels(ctx context.Context, tx *store.Tx, circleIDs []int64) (map[[2]int64]string, error) {
	rows, err := tx.Raw.Query(ctx, `SELECT circle_id, household_id, label FROM circle_households WHERE circle_id = ANY($1::bigint[])`, circleIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[[2]int64]string{}
	for rows.Next() {
		var c, h int64
		var label string
		if err := rows.Scan(&c, &h, &label); err != nil {
			return nil, err
		}
		out[[2]int64{c, h}] = label
	}
	return out, rows.Err()
}

// managedHouseholds: the households the caller is an owner or adult of.
func managedHouseholds(ctx context.Context, tx *store.Tx) (map[int64]bool, error) {
	rows, err := tx.Raw.Query(ctx, `SELECT h FROM app_manage_household_ids() AS h`)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	out := make(map[int64]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out, err
}

// paymentAuthorNamesSQL (system step, like EntryAuthorNames): the author's
// display name in the paying household, or their Telegram first name; only
// for payments of circles the caller sees. Nothing but the name leaves it.
const paymentAuthorNamesSQL = `
SELECT p.id, COALESCE(m.display_name, u.first_name)::text
FROM circle_utility_payments p
JOIN users u ON u.id = p.created_by
LEFT JOIN LATERAL (
  SELECT mm.display_name FROM memberships mm
  WHERE mm.household_id = p.payer_household_id AND mm.user_id = p.created_by
  ORDER BY mm.left_at NULLS FIRST, mm.id DESC
  LIMIT 1
) m ON true
WHERE p.id = ANY($1::bigint[]) AND p.circle_id IN (SELECT app_circle_ids())`

func paymentAuthorNames(ctx context.Context, tx *store.Tx, ids []int64) (map[int64]string, error) {
	out := make(map[int64]string, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	err := tx.AsSystem(ctx, func() error {
		rows, err := tx.Raw.Query(ctx, paymentAuthorNamesSQL, ids)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var name string
			if err := rows.Scan(&id, &name); err != nil {
				return err
			}
			out[id] = name
		}
		return rows.Err()
	})
	return out, err
}

// paymentsOut renders payments. archived: the circles that are archived
// (nothing is decided there); active: (circle, household) pairs active now.
func paymentsOut(ctx context.Context, tx *store.Tx, ps []paymentRow, archived map[int64]bool) ([]UtilityPayment, error) {
	out := make([]UtilityPayment, 0, len(ps))
	if len(ps) == 0 {
		return out, nil
	}
	var circles, ids []int64
	seen := map[int64]bool{}
	for _, p := range ps {
		ids = append(ids, p.ID)
		if !seen[p.CircleID] {
			seen[p.CircleID] = true
			circles = append(circles, p.CircleID)
		}
	}
	labels, err := householdLabels(ctx, tx, circles)
	if err != nil {
		return nil, err
	}
	mine, err := managedHouseholds(ctx, tx)
	if err != nil {
		return nil, err
	}
	active, err := activeHouseholds(ctx, tx, circles)
	if err != nil {
		return nil, err
	}
	names, err := paymentAuthorNames(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	for _, p := range ps {
		o := UtilityPayment{
			ID: p.ID, ShareID: p.ShareID, CircleID: p.CircleID, ServiceHouseholdID: p.ServiceHouseholdID,
			ServiceName: p.ServiceName, PropertyName: p.PropertyName,
			PayerHouseholdID: p.PayerHouseholdID, PayerLabel: labels[[2]int64{p.CircleID, p.PayerHouseholdID}],
			Period: ledger.FormatPeriod(p.Period), PaidOn: Date{p.PaidOn}, AmountMinor: p.AmountMinor,
			Currency: p.Currency, Note: p.Note, ConfirmStatus: p.ConfirmStatus, CreatedByName: names[p.ID],
			IsMine:    mine[p.PayerHouseholdID],
			CreatedAt: p.CreatedAt.UTC(), UpdatedAt: p.UpdatedAt.UTC(),
		}
		o.CanConfirm = p.ConfirmStatus == StatusPending && mine[p.ServiceHouseholdID] && !archived[p.CircleID] &&
			active[[2]int64{p.CircleID, p.ServiceHouseholdID}]
		if o.IsMine {
			id := p.TransactionID
			o.TransactionID = &id
		}
		out = append(out, o)
	}
	return out, nil
}

func activeHouseholds(ctx context.Context, tx *store.Tx, circleIDs []int64) (map[[2]int64]bool, error) {
	rows, err := tx.Raw.Query(ctx, `SELECT circle_id, household_id FROM circle_households
		WHERE circle_id = ANY($1::bigint[]) AND left_at IS NULL`, circleIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[[2]int64]bool{}
	for rows.Next() {
		var c, h int64
		if err := rows.Scan(&c, &h); err != nil {
			return nil, err
		}
		out[[2]int64{c, h}] = true
	}
	return out, rows.Err()
}

// ── The circle's view ───────────────────────────────────────────────────────

// ListSharedUtilities returns the services shared with the circle (the
// caller's own households' too, isMine), each with the payments of its
// current and previous month and every pending payment of the caller's own
// households (whatever the month: they count towards the pending limit), and
// the caller's own pending payments of shares no longer shown.
func (s *Service) ListSharedUtilities(ctx context.Context, userID, circleID int64) (SharedUtilities, error) {
	out := SharedUtilities{Items: []SharedUtility{}, MyOtherPending: []UtilityPayment{}}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		shares, err := activeShares(ctx, tx, circleID, 0)
		if err != nil {
			return err
		}
		if out.Items, err = s.sharedOut(ctx, tx, sc, shares); err != nil {
			return err
		}
		shown := make([]int64, 0, len(out.Items))
		for _, it := range out.Items {
			shown = append(shown, it.ID)
		}
		var mine []int64
		for _, h := range sc.households {
			if h.IsMine {
				mine = append(mine, h.HouseholdID)
			}
		}
		if len(mine) == 0 {
			return nil
		}
		rows, err := queryPayments(ctx, tx, `SELECT `+paymentColumns+` FROM circle_utility_payments
			WHERE circle_id = $1 AND confirm_status = 'pending' AND payer_household_id = ANY($2::bigint[])
			  AND share_id <> ALL($3::bigint[])
			ORDER BY period DESC, id DESC
			LIMIT 100`, circleID, mine, shown)
		if err != nil {
			return err
		}
		out.MyOtherPending, err = paymentsOut(ctx, tx, rows, map[int64]bool{circleID: sc.circle.ArchivedAt != nil})
		return err
	})
	return out, err
}

func (s *Service) sharedOut(ctx context.Context, tx *store.Tx, sc *scope, shares []shareRow) ([]SharedUtility, error) {
	out := []SharedUtility{}
	details, err := s.sharedDetails(ctx, tx, shares)
	if err != nil || len(details) == 0 {
		return out, err
	}
	var ids []int64
	earliest := time.Time{}
	for _, sh := range shares {
		d, ok := details[sh.ID]
		if !ok {
			continue
		}
		ids = append(ids, sh.ID)
		if prev := d.Period.AddDate(0, -1, 0); earliest.IsZero() || prev.Before(earliest) {
			earliest = prev
		}
	}
	// Pending ones of any month: a household has at most
	// MaxPendingUtilityPayments per share, so this stays small.
	rows, err := queryPayments(ctx, tx, `SELECT `+paymentColumns+` FROM circle_utility_payments
		WHERE circle_id = $1 AND share_id = ANY($2::bigint[]) AND (period >= $3::date OR confirm_status = 'pending')
		ORDER BY period DESC, id DESC`, sc.circle.ID, ids, earliest)
	if err != nil {
		return nil, err
	}
	byShare := map[int64][]paymentRow{}
	var shown []paymentRow
	for _, p := range rows {
		d := details[p.ShareID]
		recent := p.Period.Equal(d.Period) || p.Period.Equal(d.Period.AddDate(0, -1, 0))
		myPending := p.ConfirmStatus == StatusPending && sc.mine(p.PayerHouseholdID)
		if (recent || myPending) && len(byShare[p.ShareID]) < maxSharePayments {
			byShare[p.ShareID] = append(byShare[p.ShareID], p)
			shown = append(shown, p)
		}
	}
	rendered, err := paymentsOut(ctx, tx, shown, map[int64]bool{sc.circle.ID: sc.circle.ArchivedAt != nil})
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]UtilityPayment, len(rendered))
	for _, p := range rendered {
		byID[p.ID] = p
	}
	for _, sh := range shares {
		d, ok := details[sh.ID]
		if !ok {
			continue
		}
		su := SharedUtility{
			ID: sh.ID, HouseholdID: sh.HouseholdID, HouseholdLabel: sc.byID[sh.HouseholdID].Label,
			IsMine: sc.mine(sh.HouseholdID), Kind: d.Kind, Name: d.Name, PropertyName: d.PropertyName,
			AccountLast4: last4(d.Number), Currency: d.Currency, BillingDay: d.BillingDay,
			Period: ledger.FormatPeriod(d.Period), ExpectedCostMinor: d.Expected, PeriodPaid: d.Paid,
			Payments: []UtilityPayment{},
		}
		for _, p := range byShare[sh.ID] {
			su.Payments = append(su.Payments, byID[p.ID])
		}
		out = append(out, su)
	}
	return out, nil
}

// ── Paying ──────────────────────────────────────────────────────────────────

// samePayment reports whether a stored payment is what in asks for: the
// payer, amount, note, the month and day when given, and the expense's
// account (and category when given) in the payer's ledger.
func samePayment(ctx context.Context, tx *store.Tx, in UtilityPaymentCreate, p paymentRow) (bool, error) {
	if in.FromHouseholdID != p.PayerHouseholdID || in.AmountMinor != p.AmountMinor {
		return false, nil
	}
	if in.Period != nil && !ledger.PeriodOf(*in.Period).Equal(p.Period) {
		return false, nil
	}
	if in.PaidOn != nil && !in.PaidOn.Equal(p.PaidOn) {
		return false, nil
	}
	if note, reason := ledger.CleanNote(in.Note, MaxNoteRunes); reason != "" || note != p.Note {
		return false, nil
	}
	var account, category *int64
	err := tx.Raw.QueryRow(ctx, `SELECT account_id, category_id FROM transactions WHERE id = $1 AND household_id = $2`,
		p.TransactionID, p.PayerHouseholdID).Scan(&account, &category)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if account == nil || *account != in.AccountID {
		return false, nil
	}
	return in.CategoryID == nil || (category != nil && *category == *in.CategoryID), nil
}

// storedPayment is the payment the caller already made with clientID for the
// share (any state of the share), or found false.
func storedPayment(ctx context.Context, tx *store.Tx, sc *scope, shareID, userID int64, clientID pgtype.UUID, in UtilityPaymentCreate) (UtilityPayment, bool, error) {
	p, err := scanPayment(tx.Raw.QueryRow(ctx, `SELECT `+paymentColumns+` FROM circle_utility_payments
		WHERE circle_id = $1 AND share_id = $2 AND created_by = $3 AND client_id = $4`, sc.circle.ID, shareID, userID, clientID))
	if errors.Is(err, pgx.ErrNoRows) {
		return UtilityPayment{}, false, nil
	}
	if err != nil {
		return UtilityPayment{}, false, err
	}
	same, err := samePayment(ctx, tx, in, p)
	if err != nil {
		return UtilityPayment{}, false, err
	}
	if !same {
		return UtilityPayment{}, false, access.ErrConflict
	}
	o, err := paymentsOut(ctx, tx, []paymentRow{p}, map[int64]bool{sc.circle.ID: sc.circle.ArchivedAt != nil})
	if err != nil {
		return UtilityPayment{}, false, err
	}
	return o[0], true, nil
}

// paymentCategory resolves the expense category of a payment: the requested
// one (the ledger checks it), else the paying household's «Ota-onaga yordam»
// — opened on its first payment (app_parents_help_category: the application
// role cannot set a system key), within the categories limit — else its
// «Kommunal toʻlovlar»; none of them: categoryId required.
func paymentCategory(ctx context.Context, tx *store.Tx, householdID int64, requested *int64) (int64, error) {
	if requested != nil {
		return *requested, nil
	}
	system := func(key string) (int64, bool, error) {
		c, err := tx.GetSystemCategory(ctx, db.GetSystemCategoryParams{HouseholdID: householdID, SystemKey: &key})
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return 0, false, nil
		case err != nil:
			return 0, false, err
		}
		return c.ID, c.ArchivedAt == nil && c.Kind == ledger.TypeExpense, nil
	}
	id, usable, err := system(ParentsHelpKey)
	if err != nil {
		return 0, err
	}
	if usable {
		return id, nil
	}
	if id == 0 { // never opened in this household
		room, err := access.Room(ctx, tx, householdID, access.LimitCategories)
		if err != nil {
			return 0, err
		}
		if room {
			// Named in the payer's language (0015_localized_defaults.sql).
			name, _ := i18n.DefaultName(ledger.CallerLocale(ctx, tx), ParentsHelpKey)
			var created *int64
			if err := tx.Raw.QueryRow(ctx, "SELECT app_parents_help_category($1, $2)", householdID, name).Scan(&created); err != nil {
				return 0, err
			}
			if created != nil {
				return *created, nil
			}
		}
	}
	if id, usable, err = system(utilitiesKey); err != nil || usable {
		return id, err
	}
	return 0, access.Invalid("categoryId", httpx.ReasonRequired)
}

// PaySharedUtility pays a month of a shared service on behalf of
// in.FromHouseholdID (a household the caller is an owner or adult of, active
// in the circle, not the service's own household). In one database
// transaction: an expense in that household's ledger and a pending circle
// payment; the service's household is asked to confirm it. A repeated
// ClientID returns the stored payment (created false) when it describes the
// same payment, else access.ErrConflict.
func (s *Service) PaySharedUtility(ctx context.Context, userID, circleID, shareID int64, in UtilityPaymentCreate) (out UtilityPayment, created bool, err error) {
	err = s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		var clientID pgtype.UUID
		if in.ClientID != "" {
			var ok bool
			if clientID, ok = parseUUID(in.ClientID); !ok {
				return access.Invalid("clientId", httpx.ReasonInvalid)
			}
		}
		// A retry of a payment already made is answered with it — even when the
		// share was stopped since: it is the caller's own record.
		replay := func() (bool, error) {
			if !clientID.Valid {
				return false, nil
			}
			p, found, err := storedPayment(ctx, tx, sc, shareID, userID, clientID, in)
			if found {
				out = p
			}
			return found, err
		}
		if done, err := replay(); done || err != nil {
			return err
		}
		shares, err := activeShares(ctx, tx, circleID, shareID)
		if err != nil {
			return err
		}
		if len(shares) != 1 {
			return access.ErrNotFound
		}
		share := shares[0]
		if err := sc.actFor(in.FromHouseholdID); err != nil {
			return err
		}
		if in.FromHouseholdID == share.HouseholdID {
			return access.Invalid("fromHouseholdId", ReasonSame)
		}
		details, err := s.sharedDetails(ctx, tx, shares)
		if err != nil {
			return err
		}
		d, ok := details[share.ID]
		if !ok { // the service or its property was archived meanwhile
			return access.ErrNotFound
		}
		if err := access.XactLock(ctx, tx, lockClassShare, share.ID); err != nil {
			return err
		}
		// The same key committed concurrently by the same author.
		if done, err := replay(); done || err != nil {
			return err
		}
		if sc.circle.ArchivedAt != nil {
			return access.Archived("circleId")
		}
		m, err := acting(ctx, tx, userID, in.FromHouseholdID)
		if err != nil {
			return err
		}

		f := access.Fields{}
		if in.AmountMinor < 1 || in.AmountMinor > MaxAmountMinor {
			f.Set("amountMinor", access.ReasonOutOfRange)
		}
		if in.AccountID <= 0 {
			f.Set("accountId", httpx.ReasonRequired)
		}
		period := d.Period
		if in.Period != nil {
			p := ledger.PeriodOf(*in.Period)
			if !p.Equal(d.Period) && !p.Equal(d.Period.AddDate(0, -1, 0)) {
				f.Set("period", access.ReasonOutOfRange)
			}
			period = p
		}
		loc := location(m.Timezone)
		today := civil(s.now(), loc)
		paidOn := today
		if in.PaidOn != nil {
			paidOn = *in.PaidOn
			switch {
			case paidOn.After(today):
				f.Set("paidOn", ReasonInFuture)
			case paidOn.Before(period.AddDate(0, -PaidOnMonthsBefore, 0)):
				// A bill is paid in its month, a little late or a little early —
				// not long before its month.
				f.Set("paidOn", access.ReasonOutOfRange)
			}
		}
		note := cleanNote(f, "note", in.Note)
		source := in.Source
		if source == "" {
			source = ledger.SourceApp
		}
		if source != ledger.SourceApp && source != ledger.SourceBot {
			f.Set("source", httpx.ReasonInvalid)
		}
		if err := f.Err(); err != nil {
			return err
		}
		var pending int64
		if err := tx.Raw.QueryRow(ctx, `SELECT count(*) FROM circle_utility_payments
			WHERE share_id = $1 AND payer_household_id = $2 AND confirm_status = 'pending'`,
			share.ID, in.FromHouseholdID).Scan(&pending); err != nil {
			return err
		}
		if pending >= MaxPendingUtilityPayments {
			return &access.LimitError{Kind: LimitUtilityPaymentsPending, Max: MaxPendingUtilityPayments}
		}
		cur, err := tx.AccountCurrency(ctx, db.AccountCurrencyParams{ID: in.AccountID, HouseholdID: in.FromHouseholdID})
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		if cur != d.Currency {
			return access.ErrCurrencyMismatch
		}
		category, err := paymentCategory(ctx, tx, in.FromHouseholdID, in.CategoryID)
		if err != nil {
			return err
		}
		// The expense in the payer's own ledger: what the circle shows of the
		// service and of the owner household, nothing more.
		text := d.Name + " · " + sc.byID[share.HouseholdID].Label
		if note != "" {
			text += ": " + note
		}
		at := occurredAt(paidOn, s.now(), loc)
		t, err := s.ledger().CreateTransactionTx(ctx, tx, m, ledger.NewTransaction{
			Type: ledger.TypeExpense, AmountMinor: in.AmountMinor, AccountID: in.AccountID, CategoryID: category,
			OccurredAt: &at, Note: text, Source: source,
		})
		if err != nil {
			return err
		}
		// The service's names are kept as they are now: every later notice
		// shows this snapshot, never what the owner renames them to.
		p, err := scanPayment(tx.Raw.QueryRow(ctx, `INSERT INTO circle_utility_payments
			(share_id, circle_id, service_household_id, service_id, service_kind, service_name, property_name,
			 payer_household_id, period, paid_on, amount_minor, currency, note, transaction_id, client_id, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
			RETURNING `+paymentColumns,
			share.ID, circleID, share.HouseholdID, share.ServiceID, d.Kind, d.Name, d.PropertyName, in.FromHouseholdID,
			period, paidOn, in.AmountMinor, d.Currency, note, t.ID, clientID, userID))
		if err != nil {
			return err
		}
		if err := s.noticeUtilityPayment(ctx, tx, p.ID, false); err != nil {
			return err
		}
		o, err := paymentsOut(ctx, tx, []paymentRow{p}, map[int64]bool{circleID: false})
		if err != nil {
			return err
		}
		out, created = o[0], true
		return nil
	})
	if err != nil {
		return UtilityPayment{}, false, err
	}
	return out, created, nil
}

// ErrPaymentChanged: the payment changed after the version the caller decided
// on (wraps access.ErrConflict).
var ErrPaymentChanged = fmt.Errorf("circle: payment changed since it was shown: %w", access.ErrConflict)

// ConfirmUtilityPayment confirms or rejects a pending payment of a service
// of a household the caller is an owner or adult of (else access.ErrForbidden;
// a household no longer in the circle: access.ErrNotFound). Not pending:
// access.ErrConflict. A rejection notifies the paying household.
func (s *Service) ConfirmUtilityPayment(ctx context.Context, userID, circleID, paymentID int64, d UtilityDecision) (UtilityPayment, error) {
	var out UtilityPayment
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		p, err := scanPayment(tx.Raw.QueryRow(ctx, `SELECT `+paymentColumns+` FROM circle_utility_payments
			WHERE id = $1 AND circle_id = $2`, paymentID, circleID))
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := sc.actFor(p.ServiceHouseholdID); err != nil {
			return err
		}
		if sc.circle.ArchivedAt != nil {
			return access.Archived("circleId")
		}
		if p.ConfirmStatus != StatusPending {
			return access.ErrConflict
		}
		if d.Version != nil && !p.UpdatedAt.Equal(*d.Version) {
			return ErrPaymentChanged
		}
		status := StatusRejected
		if d.Accept {
			status = StatusConfirmed
		}
		p, err = scanPayment(tx.Raw.QueryRow(ctx, `UPDATE circle_utility_payments
			SET confirm_status = $3, confirm_decided_at = now()
			WHERE id = $1 AND circle_id = $2 AND confirm_status = 'pending'
			  AND ($4::timestamptz IS NULL OR updated_at = $4::timestamptz)
			RETURNING `+paymentColumns, paymentID, circleID, status, d.Version))
		if errors.Is(err, pgx.ErrNoRows) {
			// Decided by someone else, or changed, while this one waited.
			return access.ErrConflict
		}
		if err != nil {
			return err
		}
		if status == StatusRejected {
			if err := s.noticeUtilityPayment(ctx, tx, p.ID, true); err != nil {
				return err
			}
		}
		o, err := paymentsOut(ctx, tx, []paymentRow{p}, map[int64]bool{circleID: false})
		if err != nil {
			return err
		}
		out = o[0]
		return nil
	})
	return out, err
}

// WithdrawUtilityPayment withdraws a pending payment made on behalf of a
// household the caller is an owner or adult of (else access.ErrForbidden;
// outside the circle access.ErrNotFound). Only the circle's record goes: the
// expense stays in that household's ledger (deleting it there removes the
// record too). Decided already: access.ErrConflict. The service's household
// keeps a trace in its journal (the database trigger).
func (s *Service) WithdrawUtilityPayment(ctx context.Context, userID, circleID, paymentID int64) error {
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		p, err := scanPayment(tx.Raw.QueryRow(ctx, `SELECT `+paymentColumns+` FROM circle_utility_payments
			WHERE id = $1 AND circle_id = $2`, paymentID, circleID))
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := sc.actFor(p.PayerHouseholdID); err != nil {
			return err
		}
		if p.ConfirmStatus != StatusPending {
			return access.ErrConflict
		}
		tag, err := tx.Raw.Exec(ctx, `DELETE FROM circle_utility_payments
			WHERE id = $1 AND circle_id = $2 AND confirm_status = 'pending'`, paymentID, circleID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 { // decided meanwhile
			return access.ErrConflict
		}
		return nil
	})
}

// ── The service household's side ────────────────────────────────────────────

// myCircle is one circle of the service's household.
type myCircle struct {
	ID       int64
	Name     string
	Archived bool
	Label    string
	JoinedAt time.Time
}

func householdCircles(ctx context.Context, tx *store.Tx, householdID int64) ([]myCircle, error) {
	rows, err := tx.Raw.Query(ctx, `SELECT c.id, c.name, c.archived_at IS NOT NULL, ch.label, ch.joined_at
		FROM circle_households ch JOIN circles c ON c.id = ch.circle_id
		WHERE ch.household_id = $1 AND ch.left_at IS NULL
		ORDER BY c.id`, householdID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (myCircle, error) {
		var c myCircle
		err := r.Scan(&c.ID, &c.Name, &c.Archived, &c.Label, &c.JoinedAt)
		return c, err
	})
}

// serviceOf resolves a service of the household (another household's: 404).
func serviceOf(ctx context.Context, tx *store.Tx, householdID, serviceID int64) (db.GetUtilityServiceRow, error) {
	r, err := tx.GetUtilityService(ctx, db.GetUtilityServiceParams{ID: serviceID, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return r, access.ErrNotFound
	}
	return r, err
}

// serviceShares is ListServiceShares inside the transaction, for every circle
// of the household (circleID 0) or one.
func serviceShares(ctx context.Context, tx *store.Tx, householdID, serviceID, circleID int64, now time.Time, tz string) ([]ServiceShare, error) {
	circles, err := householdCircles(ctx, tx, householdID)
	if err != nil {
		return nil, err
	}
	out := []ServiceShare{}
	var ids []int64
	for _, c := range circles {
		if circleID == 0 || c.ID == circleID {
			ids = append(ids, c.ID)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	type share struct {
		id       int64
		sharedAt time.Time
		unshared bool
		show     bool
	}
	shares := map[int64]share{}
	rows, err := tx.Raw.Query(ctx, `SELECT id, circle_id, shared_at, unshared_at IS NOT NULL, show_amount FROM circle_shared_services
		WHERE household_id = $1 AND service_id = $2 AND circle_id = ANY($3::bigint[])`, householdID, serviceID, ids)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var sh share
		var c int64
		if err := rows.Scan(&sh.id, &c, &sh.sharedAt, &sh.unshared, &sh.show); err != nil {
			rows.Close()
			return nil, err
		}
		shares[c] = sh
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	since := ledger.PeriodAt(now, tz).AddDate(0, -2, 0)
	ps, err := queryPayments(ctx, tx, `SELECT `+paymentColumns+` FROM circle_utility_payments
		WHERE service_household_id = $1 AND service_id = $2 AND circle_id = ANY($3::bigint[])
		  AND (confirm_status = 'pending' OR period >= $4::date)
		ORDER BY period DESC, id DESC
		LIMIT 500`, householdID, serviceID, ids, since)
	if err != nil {
		return nil, err
	}
	archived := map[int64]bool{}
	for _, c := range circles {
		archived[c.ID] = c.Archived
	}
	count := map[int64]int{}
	var shown []paymentRow
	for _, p := range ps {
		if count[p.CircleID] < maxSharePayments {
			count[p.CircleID]++
			shown = append(shown, p)
		}
	}
	rendered, err := paymentsOut(ctx, tx, shown, archived)
	if err != nil {
		return nil, err
	}
	for _, c := range circles {
		if circleID != 0 && c.ID != circleID {
			continue
		}
		ss := ServiceShare{CircleID: c.ID, CircleName: c.Name, CircleArchived: c.Archived, Label: c.Label,
			ShowAmount: true, Payments: []UtilityPayment{}}
		if sh, ok := shares[c.ID]; ok {
			id := sh.id
			ss.ShareID = &id
			ss.Shared = !sh.unshared && !sh.sharedAt.Before(c.JoinedAt)
			ss.ShowAmount = sh.show
		}
		for _, p := range rendered {
			if p.CircleID == c.ID {
				ss.Payments = append(ss.Payments, p)
			}
		}
		out = append(out, ss)
	}
	return out, nil
}

// ListServiceShares returns the circles of the household (an owner or adult
// of it; others 403) and, for each, whether the service is shared with it and
// the payments of the service that came from the circle.
func (s *Service) ListServiceShares(ctx context.Context, userID, householdID, serviceID int64) ([]ServiceShare, error) {
	var out []ServiceShare
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageLedger)
		if err != nil {
			return err
		}
		if _, err := serviceOf(ctx, tx, householdID, serviceID); err != nil {
			return err
		}
		out, err = serviceShares(ctx, tx, householdID, serviceID, 0, s.now(), m.Timezone)
		return err
	})
	return out, err
}

// ShareService shares the service with the circle (an owner or adult of the
// household, which must be active in the circle). Sharing again changes
// nothing but showAmount when given: whether the circle sees the expected
// amount (default: it does). An archived service or property: 422 archived
// (serviceId); an archived circle: 422 archived (circleId).
func (s *Service) ShareService(ctx context.Context, userID, householdID, serviceID, circleID int64, showAmount *bool) (ServiceShare, error) {
	var out ServiceShare
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageLedger)
		if err != nil {
			return err
		}
		svc, err := serviceOf(ctx, tx, householdID, serviceID)
		if err != nil {
			return err
		}
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		if err := sc.actFor(householdID); err != nil {
			return err
		}
		switch {
		case svc.ArchivedAt != nil || svc.PropertyArchivedAt != nil:
			return access.Archived("serviceId")
		case sc.circle.ArchivedAt != nil:
			return access.Archived("circleId")
		}
		if err := access.XactLock(ctx, tx, lockClassShareLimit, householdID); err != nil {
			return err
		}
		var (
			existing *int64
			active   bool
		)
		var id int64
		err = tx.Raw.QueryRow(ctx, `SELECT s.id, (s.unshared_at IS NULL AND s.shared_at >= ch.joined_at)
			FROM circle_shared_services s
			JOIN circle_households ch ON ch.circle_id = s.circle_id AND ch.household_id = s.household_id
			WHERE s.circle_id = $1 AND s.service_id = $2`, circleID, serviceID).Scan(&id, &active)
		switch {
		case err == nil:
			existing = &id
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		if !active {
			var n int64
			if err := tx.Raw.QueryRow(ctx, `SELECT count(*) FROM circle_shared_services s
				JOIN circle_households ch ON ch.circle_id = s.circle_id AND ch.household_id = s.household_id
				WHERE s.circle_id = $1 AND s.household_id = $2 AND s.unshared_at IS NULL AND s.shared_at >= ch.joined_at`,
				circleID, householdID).Scan(&n); err != nil {
				return err
			}
			if n >= MaxSharedPerCircle {
				return &access.LimitError{Kind: LimitSharedUtilities, Max: MaxSharedPerCircle}
			}
			if existing != nil {
				_, err = tx.Raw.Exec(ctx, `UPDATE circle_shared_services SET unshared_at = NULL, shared_at = now(), shared_by = $2,
					show_amount = COALESCE($3, show_amount) WHERE id = $1`, *existing, userID, showAmount)
			} else {
				_, err = tx.Raw.Exec(ctx, `INSERT INTO circle_shared_services (circle_id, household_id, service_id, show_amount, shared_by)
					VALUES ($1, $2, $3, COALESCE($4, true), $5)`, circleID, householdID, serviceID, showAmount, userID)
			}
			if err != nil {
				return err
			}
			if err := ledger.Audit(ctx, tx, householdID, m.ID, "utility_service.share", serviceID, nil,
				map[string]any{"circleId": circleID, "showAmount": showAmount}); err != nil {
				return err
			}
		} else if showAmount != nil {
			tag, err := tx.Raw.Exec(ctx, `UPDATE circle_shared_services SET show_amount = $2
				WHERE id = $1 AND show_amount <> $2`, *existing, *showAmount)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				if err := ledger.Audit(ctx, tx, householdID, m.ID, "utility_service.share", serviceID, nil,
					map[string]any{"circleId": circleID, "showAmount": *showAmount}); err != nil {
					return err
				}
			}
		}
		ss, err := serviceShares(ctx, tx, householdID, serviceID, circleID, s.now(), m.Timezone)
		if err != nil {
			return err
		}
		if len(ss) != 1 {
			return access.ErrNotFound
		}
		out = ss[0]
		return nil
	})
	return out, err
}

// UnshareService stops sharing the service with the circle: it disappears
// from the circle at once (an owner or adult of the household, which must be
// in the circle). Not shared: nothing happens.
func (s *Service) UnshareService(ctx context.Context, userID, householdID, serviceID, circleID int64) error {
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageLedger)
		if err != nil {
			return err
		}
		if _, err := serviceOf(ctx, tx, householdID, serviceID); err != nil {
			return err
		}
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		if err := sc.actFor(householdID); err != nil {
			return err
		}
		tag, err := tx.Raw.Exec(ctx, `UPDATE circle_shared_services SET unshared_at = now()
			WHERE circle_id = $1 AND household_id = $2 AND service_id = $3 AND unshared_at IS NULL`,
			circleID, householdID, serviceID)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return ledger.Audit(ctx, tx, householdID, m.ID, "utility_service.unshare", serviceID,
			map[string]int64{"circleId": circleID}, nil)
	})
}
