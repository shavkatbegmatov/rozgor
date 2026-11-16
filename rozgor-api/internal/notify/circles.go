package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// 5-bosqich notification kinds (family circles). Their recipients are owners
// and adults of other households, whom the application role cannot address,
// so every one of them is enqueued on the system path: the scheduler (fund
// reminders) or the narrow system step of the user transaction that recorded
// the entry (internal/circle). Each row's household_id is the RECIPIENT's
// household, so the usual re-check (an active member who can read the
// ledger) applies to it.
//
// Payloads carry only what a circle shows to every one of its households:
// the circle's name, the pot's title, household labels (the name each
// household has in the circle), the author's display name, the amounts and
// the note. Never a household's own name, member ids, user ids, accounts or
// anything of a household's ledger.
const (
	// KindCircleEntry tells the owners and adults of the pot's other member
	// households that an entry was recorded (CircleEntryPayload): an expense,
	// or a transfer between two other households. Not sent to the recording
	// household nor, for a transfer, to the receiving one (it gets
	// KindCircleTransferRequest). An expense (new, or with a changed amount:
	// Reason) is told at most once per pot, recipient and 10 minutes (the
	// first one wins; the bot says more may have been added); a transfer to a
	// third household is told once per entry.
	KindCircleEntry = "circle_entry"
	// KindCircleTransferRequest asks the receiving household's owners and
	// adults to confirm or reject a transfer (CircleEntryPayload with Reason
	// "created" or "changed"). The decision is circle.Service.ConfirmEntry with
	// Version.
	KindCircleTransferRequest = "circle_transfer_request"
	// KindCircleTransferRejected tells the recording household's owners and
	// adults that the receiving household rejected their transfer
	// (CircleEntryPayload): they correct or delete it.
	KindCircleTransferRejected = "circle_transfer_rejected"
	// KindCircleFundDue reminds a contributing household's owners of a fund's
	// monthly contribution (CircleFundDuePayload): on the fund's day of the
	// month (the day of startsOn, at most 28) at ReminderHour, household
	// time. Only open funds with monthlyMinor; not the custodian, not
	// members with weight 0.
	KindCircleFundDue = "circle_fund_due"
	// KindCircleTransferRemoved tells the owners and adults of a transfer's
	// receiving household that it was deleted or moved to another receiver
	// (CircleEntryPayload as it was before the change, Reason "deleted" or
	// "retargeted"). Not sent for a transfer they had rejected.
	KindCircleTransferRemoved = "circle_transfer_removed"
)

// Reasons of a CircleEntryPayload: created | changed (an entry or a
// transfer request), deleted | retargeted (a KindCircleTransferRemoved).
const (
	ReasonCreated    = "created"
	ReasonChanged    = "changed"
	ReasonDeleted    = "deleted"
	ReasonRetargeted = "retargeted"
)

// CircleEntryPayload describes a pot entry. RecipientHouseholdID and
// RecipientLabel name the recipient's household the notice is for (the one
// they act for: a member household, the receiving one or the recording one).
// Version is the entry's version (updated_at in Unix microseconds) the
// notice was made for; a transfer request is decided on it.
type CircleEntryPayload struct {
	CircleID             int64   `json:"circleId"`
	CircleName           string  `json:"circleName"`
	PotID                int64   `json:"potId"`
	PotTitle             string  `json:"potTitle"`
	PotKind              string  `json:"potKind"` // event | fund
	EntryID              int64   `json:"entryId"`
	Kind                 string  `json:"kind"` // expense | transfer
	FromHouseholdID      int64   `json:"fromHouseholdId"`
	FromLabel            string  `json:"fromLabel"`
	ToHouseholdID        *int64  `json:"toHouseholdId"`
	ToLabel              *string `json:"toLabel"`
	AmountMinor          int64   `json:"amountMinor"`
	Currency             string  `json:"currency"`
	OccurredOn           string  `json:"occurredOn"` // YYYY-MM-DD
	Note                 string  `json:"note"`
	CreatedByName        string  `json:"createdByName"`
	RecipientHouseholdID int64   `json:"recipientHouseholdId"`
	RecipientLabel       string  `json:"recipientLabel"`
	Reason               string  `json:"reason,omitempty"` // created | changed | deleted | retargeted
	Version              int64   `json:"version"`
}

// CircleFundDuePayload: the household's monthly contribution to a fund is
// due. AmountMinor = MonthlyMinor × Weight (the household's shares).
type CircleFundDuePayload struct {
	CircleID             int64   `json:"circleId"`
	CircleName           string  `json:"circleName"`
	PotID                int64   `json:"potId"`
	PotTitle             string  `json:"potTitle"`
	CustodianHouseholdID *int64  `json:"custodianHouseholdId"`
	CustodianLabel       *string `json:"custodianLabel"`
	HouseholdID          int64   `json:"householdId"` // the recipient's household
	Label                string  `json:"label"`
	MonthlyMinor         int64   `json:"monthlyMinor"`
	Weight               int     `json:"weight"`
	AmountMinor          int64   `json:"amountMinor"`
	Currency             string  `json:"currency"`
	DueOn                string  `json:"dueOn"` // YYYY-MM-DD
}

// CircleKinds are the kinds whose recipient is re-checked against the circle.
func isCircleKind(kind string) bool {
	switch kind {
	case KindCircleEntry, KindCircleTransferRequest, KindCircleTransferRejected, KindCircleFundDue, KindCircleTransferRemoved,
		KindCircleGapDue, KindCircleGapPaid, KindCircleUtilityPayment, KindCircleUtilityPaymentRejected, KindCircleUtilityPaymentRemoved:
		return true
	}
	return false
}

// circleCurrent re-checks a circle notice before it is sent (after the
// generic recipient check): the recipient still acts for the household in
// the circle (owner or adult; owner for a fund reminder), the household is
// still active in the circle and the circle is not archived; and the thing
// it is about still holds: the entry exists, a transfer request is still
// pending for that household with no newer request, a rejection is still a
// rejection, a fund still asks this household for a contribution.
func circleCurrent(ctx context.Context, tx *store.Tx, r db.ClaimDueNotificationsRow) (current, handled bool, err error) {
	if !isCircleKind(r.Kind) {
		return false, false, nil
	}
	if r.UserID == nil {
		return false, true, nil
	}
	var p struct {
		CircleID             int64 `json:"circleId"`
		PotID                int64 `json:"potId"`
		EntryID              int64 `json:"entryId"`
		RecipientHouseholdID int64 `json:"recipientHouseholdId"`
		HouseholdID          int64 `json:"householdId"`
		Round                int   `json:"round"`
		ToHouseholdID        int64 `json:"toHouseholdId"`
	}
	if err := json.Unmarshal(r.Payload, &p); err != nil {
		return false, true, nil
	}
	household := p.RecipientHouseholdID
	if r.Kind == KindCircleFundDue || r.Kind == KindCircleGapDue {
		household = p.HouseholdID
	}
	if household != r.HouseholdID {
		return false, true, nil
	}
	ok, err := tx.CircleRecipientCurrent(ctx, db.CircleRecipientCurrentParams{
		UserID: r.UserID, OwnersOnly: r.Kind == KindCircleFundDue, CircleID: p.CircleID, HouseholdID: household,
	})
	if err != nil || !ok {
		return false, true, err
	}
	switch r.Kind {
	case KindCircleTransferRequest:
		ok, err = tx.CircleTransferRequestCurrent(ctx, db.CircleTransferRequestCurrentParams{
			EntryID: p.EntryID, HouseholdID: &household, UserID: r.UserID, ID: r.ID,
		})
	case KindCircleTransferRejected:
		var status string
		status, err = tx.CircleEntryStatus(ctx, p.EntryID)
		ok = status == "rejected"
	case KindCircleEntry:
		var status string
		status, err = tx.CircleEntryStatus(ctx, p.EntryID)
		ok = status != ""
	case KindCircleTransferRemoved:
		// Still removed from this household: gone, or now with another receiver.
		var to int64
		to, err = tx.CircleEntryReceiver(ctx, p.EntryID)
		ok = to != household
	case KindCircleFundDue:
		ok, err = tx.FundDueCurrent(ctx, db.FundDueCurrentParams{HouseholdID: household, PotID: p.PotID})
	case KindCircleGapDue, KindCircleGapPaid:
		ok, err = gapCurrent(ctx, tx, r.Kind, p.PotID, p.Round, household, p.ToHouseholdID)
	case KindCircleUtilityPayment, KindCircleUtilityPaymentRejected, KindCircleUtilityPaymentRemoved:
		ok, err = utilityPaymentCurrent(ctx, tx, r)
	}
	return ok, true, err
}

// FundDay is the day of the month a fund's contribution is due: the day of
// its start date, at most 28 (so every month has it).
func FundDay(startsOn time.Time) int { return min(startsOn.UTC().Day(), 28) }

// FundOccurrences returns the due dates of a fund's monthly contribution
// whose reminder fires in (now−lookback, now] (ReminderHour in loc), never
// before startsOn: this and the previous month's.
func FundOccurrences(startsOn time.Time, loc *time.Location, now time.Time, lookback time.Duration) []Occurrence {
	day := FundDay(startsOn)
	sy, sm, sd := startsOn.UTC().Date()
	start := time.Date(sy, sm, sd, 0, 0, 0, 0, time.UTC)
	ly, lm, _ := now.In(loc).Date()
	var out []Occurrence
	for _, off := range []int{-1, 0} {
		date := time.Date(ly, lm+time.Month(off), day, 0, 0, 0, 0, time.UTC)
		y, m, d := date.Date()
		o := Occurrence{Kind: KindCircleFundDue, Stage: StageDay, Date: date, At: at(y, m, d, loc)}
		if !date.Before(start) && !o.At.After(now) && o.At.After(now.Add(-lookback)) {
			out = append(out, o)
		}
	}
	return out
}

// FundDueKey is the dedupe key of a fund reminder for a household and month.
func FundDueKey(potID, householdID int64, dueOn time.Time) string {
	return KindCircleFundDue + ":" + strconv.FormatInt(potID, 10) + ":" + strconv.FormatInt(householdID, 10) +
		":" + dueOn.Format("2006-01")
}

// enqueueCircleReminders enqueues the fund reminders due now (system path).
func enqueueCircleReminders(ctx context.Context, tx *store.Tx, now time.Time, lookback time.Duration) (int, error) {
	rows, err := tx.ListFundReminders(ctx)
	if err != nil {
		return 0, err
	}
	inserted := 0
	for _, f := range rows {
		for _, o := range FundOccurrences(f.StartsOn, location(f.Timezone), now, lookback) {
			p := CircleFundDuePayload{
				CircleID: f.CircleID, CircleName: f.CircleName, PotID: f.PotID, PotTitle: f.Title,
				CustodianHouseholdID: f.CustodianHouseholdID, CustodianLabel: f.CustodianLabel,
				HouseholdID: f.HouseholdID, Label: f.Label, MonthlyMinor: f.MonthlyMinor, Weight: int(f.Weight),
				AmountMinor: f.MonthlyMinor * int64(f.Weight), Currency: f.Currency, DueOn: o.Date.Format(time.DateOnly),
			}
			ok, err := Enqueue(ctx, tx, f.HouseholdID, f.UserID, KindCircleFundDue, p, FundDueKey(f.PotID, f.HouseholdID, o.Date), o.At)
			if err != nil {
				return inserted, fmt.Errorf("enqueue fund reminder for pot %d: %w", f.PotID, err)
			}
			if ok {
				inserted++
			}
		}
	}
	return inserted, nil
}
