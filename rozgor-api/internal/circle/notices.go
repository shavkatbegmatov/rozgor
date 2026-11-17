package circle

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// The notices step. The recipients are owners and adults of other
// households, whom the notifications insert policy does not let the
// application role address, so the step runs as the connection owner
// (store.Tx.AsSystem) inside the user transaction, after the write it
// reports on was validated and done under RLS. What it trusts and checks:
//
//   - it takes nothing from the request but the entry id, and that id was
//     just written (or decided) by this transaction under RLS;
//   - it re-reads the entry itself (CircleEntryNotice), and only when the
//     caller (app.user_id) sees the circle and is an owner or adult of the
//     household the notice speaks for: the recording household for a new or
//     changed entry, the receiving one for a rejection. Otherwise nothing is
//     enqueued and the transaction fails;
//   - recipients come from the database alone (CircleNoticeRecipients): real
//     owners and adults of the pot's member households that are active in
//     the circle, never the caller;
//   - payloads are built from that row (labels, title, circle name, author
//     name, amounts, note): nothing the recipient's circle does not show.
//
// Dedupe keys carry the entry's version, so a retried write enqueues nothing
// new and every version of a transfer that needs a decision asks once;
// expense notices are keyed per pot and ExpenseNoticeWindow instead.

var errNoticeRefused = errors.New("circle: notice about an entry the caller does not act for")

func payloadOf(n db.CircleEntryNoticeRow, author string) notify.CircleEntryPayload {
	return notify.CircleEntryPayload{
		CircleID: n.CircleID, CircleName: n.CircleName, PotID: n.PotID, PotTitle: n.PotTitle, PotKind: n.PotKind,
		EntryID: n.ID, Kind: n.Kind, FromHouseholdID: n.FromHouseholdID, FromLabel: n.FromLabel,
		ToHouseholdID: n.ToHouseholdID, ToLabel: n.ToLabel, AmountMinor: n.AmountMinor, Currency: n.Currency,
		OccurredOn: n.OccurredOn.Format(time.DateOnly), Note: n.Note, CreatedByName: author,
		Version: n.UpdatedAt.UnixMicro(),
	}
}

func noticeKey(kind string, n db.CircleEntryNoticeRow) string {
	return kind + ":" + strconv.FormatInt(n.ID, 10) + ":" + strconv.FormatInt(n.UpdatedAt.UnixMicro(), 10)
}

// ExpenseNoticeWindow: the other households hear of a pot's expenses at
// most once per this window (per recipient; the first one wins, the rest
// are seen in the app).
const ExpenseNoticeWindow = 10 * time.Minute

// expenseKey is the dedupe key of an expense notice: per pot and window.
func expenseKey(potID int64, at time.Time) string {
	bucket := at.Unix() / int64(ExpenseNoticeWindow/time.Second)
	return notify.KindCircleEntry + ":pot:" + strconv.FormatInt(potID, 10) + ":" + strconv.FormatInt(bucket, 10)
}

// enqueueTo sends p (with the recipient's household) under key to the
// owners and adults of households, except the caller.
func (s *Service) enqueueTo(ctx context.Context, tx *store.Tx, n db.CircleEntryNoticeRow, households []int64,
	kind, key string, p notify.CircleEntryPayload, caller int64) error {
	if len(households) == 0 {
		return nil
	}
	rows, err := tx.CircleNoticeRecipients(ctx, db.CircleNoticeRecipientsParams{
		OwnersOnly: false, PotID: n.PotID, HouseholdIds: households, ExceptUser: &caller,
	})
	if err != nil {
		return err
	}
	for _, r := range rows {
		p.RecipientHouseholdID, p.RecipientLabel = r.HouseholdID, r.Label
		if _, err := notify.Enqueue(ctx, tx, r.HouseholdID, r.UserID, kind, p, key, s.now()); err != nil {
			return err
		}
	}
	return nil
}

func callerID(ctx context.Context, tx *store.Tx) (int64, error) {
	var uid int64
	err := tx.Raw.QueryRow(ctx, "SELECT app_user_id()").Scan(&uid)
	return uid, err
}

// notice reads the entry for a notice (CircleEntryNotice: only when the
// caller acts for the recording household, or with asReceiver for the
// receiving one) and builds its payload; it runs inside the system step.
func notice(ctx context.Context, tx *store.Tx, entryID int64, asReceiver bool) (db.CircleEntryNoticeRow, notify.CircleEntryPayload, int64, error) {
	n, err := tx.CircleEntryNotice(ctx, db.CircleEntryNoticeParams{ID: entryID, AsReceiver: asReceiver})
	if errors.Is(err, pgx.ErrNoRows) {
		return n, notify.CircleEntryPayload{}, 0, errNoticeRefused
	}
	if err != nil {
		return n, notify.CircleEntryPayload{}, 0, err
	}
	caller, err := callerID(ctx, tx)
	if err != nil {
		return n, notify.CircleEntryPayload{}, 0, err
	}
	names, err := tx.EntryAuthorNames(ctx, []int64{n.ID})
	if err != nil {
		return n, notify.CircleEntryPayload{}, 0, err
	}
	author := ""
	if len(names) == 1 {
		author = names[0].Name
	}
	return n, payloadOf(n, author), caller, nil
}

// othersOf are the pot's member households other than the entry's sides.
func othersOf(ctx context.Context, tx *store.Tx, n db.CircleEntryNoticeRow) ([]int64, error) {
	members, err := tx.PotMembers(ctx, []int64{n.PotID})
	if err != nil {
		return nil, err
	}
	var out []int64
	for _, m := range members {
		if m.HouseholdID == n.FromHouseholdID || (n.ToHouseholdID != nil && m.HouseholdID == *n.ToHouseholdID) {
			continue
		}
		out = append(out, m.HouseholdID)
	}
	return out, nil
}

// noticeEntry, after an entry was recorded (reason created) or changed
// (reason changed):
//   - a transfer asks its receiver to confirm (each version separately);
//     a new one also tells the pot's other households, per entry;
//   - an expense (new, or with a new amount) tells the pot's other
//     households, at most once per pot and ExpenseNoticeWindow each.
func (s *Service) noticeEntry(ctx context.Context, tx *store.Tx, entryID int64, reason string) error {
	return tx.AsSystem(ctx, func() error {
		n, p, caller, err := notice(ctx, tx, entryID, false)
		if err != nil {
			return err
		}
		others, err := othersOf(ctx, tx, n)
		if err != nil {
			return err
		}
		if n.Kind == KindExpense {
			p.Reason = reason
			return s.enqueueTo(ctx, tx, n, others, notify.KindCircleEntry, expenseKey(n.PotID, s.now()), p, caller)
		}
		if n.ToHouseholdID == nil {
			return nil
		}
		rp := p
		rp.Reason = reason
		if err := s.enqueueTo(ctx, tx, n, []int64{*n.ToHouseholdID}, notify.KindCircleTransferRequest,
			noticeKey(notify.KindCircleTransferRequest, n), rp, caller); err != nil {
			return err
		}
		if reason != notify.ReasonCreated || n.PotKind == KindGap {
			// A gap payment concerns its recipient only: the others see the
			// round's progress in the app.
			return nil
		}
		return s.enqueueTo(ctx, tx, n, others, notify.KindCircleEntry, noticeKey(notify.KindCircleEntry, n), p, caller)
	})
}

// noticeRemoved tells a transfer's receiver that the transfer is gone from
// them (reason deleted or retargeted). It must run BEFORE the change: the
// notice is built from the entry as the receiver knew it.
func (s *Service) noticeRemoved(ctx context.Context, tx *store.Tx, entryID int64, reason string) error {
	return tx.AsSystem(ctx, func() error {
		n, p, caller, err := notice(ctx, tx, entryID, false)
		if err != nil || n.ToHouseholdID == nil {
			return err
		}
		p.Reason = reason
		return s.enqueueTo(ctx, tx, n, []int64{*n.ToHouseholdID}, notify.KindCircleTransferRemoved,
			noticeKey(notify.KindCircleTransferRemoved, n), p, caller)
	})
}

// noticeRejected tells the recording household that the receiving one
// (the caller's) rejected its transfer.
func (s *Service) noticeRejected(ctx context.Context, tx *store.Tx, entryID int64) error {
	return tx.AsSystem(ctx, func() error {
		n, p, caller, err := notice(ctx, tx, entryID, true)
		if err != nil {
			return err
		}
		return s.enqueueTo(ctx, tx, n, []int64{n.FromHouseholdID}, notify.KindCircleTransferRejected,
			noticeKey(notify.KindCircleTransferRejected, n), p, caller)
	})
}
