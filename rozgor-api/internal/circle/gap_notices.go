package circle

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// noticeGapPaid, after the caller confirmed a gap payment: when that
// completes the round (every payer's payment confirmed), the recipient
// household's owners and adults — the caller included, as the summary of the
// round — are told once (notify.GapPaidKey). It is a system step like the
// other circle notices (notices.go) and trusts nothing but the entry id the
// caller just decided: CircleEntryNotice answers only when the caller acts
// for the receiving household, and every other fact is read from the
// database.
func (s *Service) noticeGapPaid(ctx context.Context, tx *store.Tx, entryID int64) error {
	return tx.AsSystem(ctx, func() error {
		n, err := tx.CircleEntryNotice(ctx, db.CircleEntryNoticeParams{ID: entryID, AsReceiver: true})
		if errors.Is(err, pgx.ErrNoRows) {
			return errNoticeRefused
		}
		if err != nil {
			return err
		}
		if n.ToHouseholdID == nil || n.ToLabel == nil {
			return nil
		}
		var (
			round, rounds, payers, confirmed int
			contribution                     int64
			dueOn                            time.Time
		)
		err = tx.Raw.QueryRow(ctx, `SELECT e.gap_round, r.due_on, g.contribution_minor,
			  (SELECT count(*) FROM circle_gap_rounds x WHERE x.pot_id = e.pot_id)::int,
			  (SELECT count(*) - 1 FROM circle_pot_members pm WHERE pm.pot_id = e.pot_id)::int,
			  (SELECT count(*) FROM circle_pot_entries c
			   WHERE c.pot_id = e.pot_id AND c.gap_round = e.gap_round AND c.confirm_status = 'confirmed')::int
			FROM circle_pot_entries e
			JOIN circle_gap_rounds r ON r.pot_id = e.pot_id AND r.round_no = e.gap_round
			JOIN circle_gaps g ON g.pot_id = e.pot_id
			WHERE e.id = $1`, entryID).Scan(&round, &dueOn, &contribution, &rounds, &payers, &confirmed)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // not a gap payment
		}
		if err != nil {
			return err
		}
		if payers < 1 || confirmed < payers {
			return nil
		}
		everyone := int64(0) // the caller too
		rows, err := tx.CircleNoticeRecipients(ctx, db.CircleNoticeRecipientsParams{
			OwnersOnly: false, PotID: n.PotID, HouseholdIds: []int64{*n.ToHouseholdID}, ExceptUser: &everyone,
		})
		if err != nil {
			return err
		}
		p := notify.CircleGapPaidPayload{
			CircleID: n.CircleID, CircleName: n.CircleName, PotID: n.PotID, Title: n.PotTitle,
			Round: round, Rounds: rounds, RecipientHouseholdID: *n.ToHouseholdID, RecipientLabel: *n.ToLabel,
			Payers: payers, TotalMinor: contribution * int64(payers), Currency: n.Currency,
			DueOn: dueOn.Format(time.DateOnly),
		}
		for _, r := range rows {
			if _, err := notify.Enqueue(ctx, tx, r.HouseholdID, r.UserID, notify.KindCircleGapPaid, p,
				notify.GapPaidKey(n.PotID, round), s.now()); err != nil {
				return err
			}
		}
		return nil
	})
}
