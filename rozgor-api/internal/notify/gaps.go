package notify

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// Gap notification kinds (migrations/0009_gap.sql). Like every circle kind
// they are enqueued on the system path only (the scheduler; the narrow system
// step of the confirming user transaction) and their recipient is re-checked
// against the circle before sending (circleCurrent).
const (
	// KindCircleGapDue reminds a payer household's owners and adults of a gap
	// round's contribution (CircleGapDuePayload): RemindDaysBefore days before
	// the round's due date (StageBefore) and on it (StageDue), at ReminderHour
	// household time — only while the household has no payment of the round
	// that is not rejected and the gap is open. The recipient of the round
	// pays nothing and is not reminded.
	KindCircleGapDue = "circle_gap_due"
	// KindCircleGapPaid tells the round recipient household's owners and
	// adults that every payer's payment of their round is confirmed
	// (CircleGapPaidPayload). Once per round (dedupe key).
	KindCircleGapPaid = "circle_gap_paid"
)

// CircleGapDuePayload: the payer household (HouseholdID, Label — the
// notice's own household) owes AmountMinor to the round's recipient
// (ToHouseholdID, ToLabel) by DueOn. Labels only, as everywhere in a circle.
type CircleGapDuePayload struct {
	CircleID      int64  `json:"circleId"`
	CircleName    string `json:"circleName"`
	PotID         int64  `json:"potId"`
	Title         string `json:"title"`
	Round         int    `json:"round"`
	Rounds        int    `json:"rounds"`
	ToHouseholdID int64  `json:"toHouseholdId"`
	ToLabel       string `json:"toLabel"`
	HouseholdID   int64  `json:"householdId"`
	Label         string `json:"label"`
	AmountMinor   int64  `json:"amountMinor"`
	Currency      string `json:"currency"`
	DueOn         string `json:"dueOn"` // YYYY-MM-DD
	Stage         string `json:"stage"` // before | due
}

// CircleGapPaidPayload: the round of RecipientHouseholdID (the notice's own
// household) is fully paid: Payers payments, TotalMinor in all.
type CircleGapPaidPayload struct {
	CircleID             int64  `json:"circleId"`
	CircleName           string `json:"circleName"`
	PotID                int64  `json:"potId"`
	Title                string `json:"title"`
	Round                int    `json:"round"`
	Rounds               int    `json:"rounds"`
	RecipientHouseholdID int64  `json:"recipientHouseholdId"`
	RecipientLabel       string `json:"recipientLabel"`
	Payers               int    `json:"payers"`
	TotalMinor           int64  `json:"totalMinor"`
	Currency             string `json:"currency"`
	DueOn                string `json:"dueOn"`
}

// GapDueKey is the dedupe key of a gap reminder for a payer household and
// the round's recipient: when the queue moves, the reminder about the old
// recipient is dropped at delivery and one about the new recipient is sent.
func GapDueKey(potID int64, round int, householdID, toHouseholdID int64, stage string) string {
	return KindCircleGapDue + ":" + strconv.FormatInt(potID, 10) + ":" + strconv.Itoa(round) + ":" +
		strconv.FormatInt(householdID, 10) + ":" + strconv.FormatInt(toHouseholdID, 10) + ":" + stage
}

// GapPaidKey is the dedupe key of a "round paid" notice.
func GapPaidKey(potID int64, round int) string {
	return KindCircleGapPaid + ":" + strconv.FormatInt(potID, 10) + ":" + strconv.Itoa(round)
}

// GapOccurrences returns the reminders of a gap round due on dueOn (a civil
// date) that fire in (now−lookback, now]: remindDays days before (when > 0)
// and on the day, at ReminderHour in loc.
func GapOccurrences(dueOn time.Time, remindDays int, loc *time.Location, now time.Time, lookback time.Duration) []Occurrence {
	y, m, d := civil(dueOn.UTC())
	date := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	all := []Occurrence{{Kind: KindCircleGapDue, Stage: StageDue, Date: date, At: at(y, m, d, loc)}}
	if remindDays > 0 {
		all = append([]Occurrence{{Kind: KindCircleGapDue, Stage: StageBefore, Date: date, At: at(y, m, d-remindDays, loc)}}, all...)
	}
	var out []Occurrence
	for _, o := range all {
		if !o.At.After(now) && o.At.After(now.Add(-lookback)) {
			out = append(out, o)
		}
	}
	return out
}

// gapRemindersSQL: the unpaid (payer household, owner or adult) pairs of the
// rounds of open gaps in active circles due between $1 and $2, with what a
// reminder shows. System path (scheduler).
const gapRemindersSQL = `
SELECT p.id, p.circle_id, c.name, p.title, p.currency, g.contribution_minor, g.remind_days_before,
       r.round_no, r.due_on, r.household_id, rc.label,
       (SELECT count(*) FROM circle_gap_rounds x WHERE x.pot_id = p.id)::int AS rounds,
       pm.household_id, ch.label, h.timezone, m.user_id::bigint
FROM circle_gap_rounds r
JOIN circle_pots p ON p.id = r.pot_id AND p.kind = 'gap' AND p.closed_at IS NULL
JOIN circles c ON c.id = p.circle_id AND c.archived_at IS NULL
JOIN circle_gaps g ON g.pot_id = p.id
JOIN circle_households rc ON rc.circle_id = p.circle_id AND rc.household_id = r.household_id
JOIN circle_pot_members pm ON pm.pot_id = p.id AND pm.household_id <> r.household_id
JOIN circle_households ch ON ch.circle_id = p.circle_id AND ch.household_id = pm.household_id AND ch.left_at IS NULL
JOIN households h ON h.id = pm.household_id AND h.archived_at IS NULL
JOIN memberships m ON m.household_id = pm.household_id AND m.left_at IS NULL AND m.user_id IS NOT NULL
                  AND m.role IN ('owner', 'adult')
WHERE r.due_on BETWEEN $1::date AND $2::date
  AND NOT EXISTS (SELECT 1 FROM circle_pot_entries e
                  WHERE e.pot_id = p.id AND e.gap_round = r.round_no AND e.from_household_id = pm.household_id
                    AND e.confirm_status <> 'rejected')
ORDER BY p.id, r.round_no, pm.household_id, m.id`

// maxGapRemindDays bounds the window of gapRemindersSQL (circle.MaxRemindDays).
const maxGapRemindDays = 14

// enqueueGapReminders enqueues the gap reminders due now (system path).
func enqueueGapReminders(ctx context.Context, tx *store.Tx, now time.Time, lookback time.Duration) (int, error) {
	// Due dates that can have a reminder in (now−lookback, now] in any time
	// zone: a little before today, up to the longest lead ahead.
	from := now.UTC().Add(-lookback).AddDate(0, 0, -1)
	to := now.UTC().AddDate(0, 0, maxGapRemindDays+1)
	rows, err := tx.Raw.Query(ctx, gapRemindersSQL, from.Format(time.DateOnly), to.Format(time.DateOnly))
	if err != nil {
		return 0, err
	}
	type row struct {
		p        CircleGapDuePayload
		remind   int
		dueOn    time.Time
		timezone string
		user     int64
	}
	var all []row
	for rows.Next() {
		var r row
		var contribution int64
		if err := rows.Scan(&r.p.PotID, &r.p.CircleID, &r.p.CircleName, &r.p.Title, &r.p.Currency, &contribution, &r.remind,
			&r.p.Round, &r.dueOn, &r.p.ToHouseholdID, &r.p.ToLabel, &r.p.Rounds,
			&r.p.HouseholdID, &r.p.Label, &r.timezone, &r.user); err != nil {
			rows.Close()
			return 0, err
		}
		r.p.AmountMinor = contribution
		r.p.DueOn = r.dueOn.Format(time.DateOnly)
		all = append(all, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	inserted := 0
	for _, r := range all {
		for _, o := range GapOccurrences(r.dueOn, r.remind, location(r.timezone), now, lookback) {
			p := r.p
			p.Stage = o.Stage
			ok, err := Enqueue(ctx, tx, p.HouseholdID, r.user, KindCircleGapDue, p,
				GapDueKey(p.PotID, p.Round, p.HouseholdID, p.ToHouseholdID, o.Stage), o.At)
			if err != nil {
				return inserted, fmt.Errorf("enqueue gap reminder for pot %d: %w", p.PotID, err)
			}
			if ok {
				inserted++
			}
		}
	}
	return inserted, nil
}

// gapDueCurrentSQL: the gap ($1) is open, round $3's recipient is still the
// one the reminder names ($4, not the household), the household ($2) still
// takes part in it and has no payment of the round that is not rejected.
const gapDueCurrentSQL = `
SELECT EXISTS (
  SELECT 1 FROM circle_pots p
  JOIN circle_gap_rounds r ON r.pot_id = p.id AND r.round_no = $3 AND r.household_id = $4 AND r.household_id <> $2
  JOIN circle_pot_members pm ON pm.pot_id = p.id AND pm.household_id = $2
  WHERE p.id = $1 AND p.closed_at IS NULL
    AND NOT EXISTS (SELECT 1 FROM circle_pot_entries e
                    WHERE e.pot_id = p.id AND e.gap_round = $3 AND e.from_household_id = $2
                      AND e.confirm_status <> 'rejected'))`

// gapPaidCurrentSQL: round $2 of gap $1 still belongs to household $3 and
// every payer's payment of it is confirmed.
const gapPaidCurrentSQL = `
SELECT EXISTS (SELECT 1 FROM circle_gap_rounds WHERE pot_id = $1 AND round_no = $2 AND household_id = $3)
   AND (SELECT count(*) FROM circle_pot_entries
        WHERE pot_id = $1 AND gap_round = $2 AND confirm_status = 'confirmed')
       >= (SELECT count(*) - 1 FROM circle_pot_members WHERE pot_id = $1)`

// gapCurrent re-checks a gap notice (after the circle recipient check); to
// is the round's recipient a reminder names.
func gapCurrent(ctx context.Context, tx *store.Tx, kind string, potID int64, round int, household, to int64) (bool, error) {
	var ok bool
	var err error
	switch kind {
	case KindCircleGapDue:
		err = tx.Raw.QueryRow(ctx, gapDueCurrentSQL, potID, household, round, to).Scan(&ok)
	case KindCircleGapPaid:
		err = tx.Raw.QueryRow(ctx, gapPaidCurrentSQL, potID, round, household).Scan(&ok)
	}
	return ok, err
}
