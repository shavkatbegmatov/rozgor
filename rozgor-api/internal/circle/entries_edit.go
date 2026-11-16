package circle

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// GetEntry returns one entry of a pot the caller sees (as in ListEntries).
func (s *Service) GetEntry(ctx context.Context, userID, circleID, potID, id int64) (Entry, error) {
	var out Entry
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, err := loadScope(ctx, tx, circleID)
		if err != nil {
			return err
		}
		pot, err := getPot(ctx, tx, circleID, potID)
		if err != nil {
			return err
		}
		e, err := getEntry(ctx, tx, circleID, potID, id)
		if err != nil {
			return err
		}
		out, err = oneOut(ctx, tx, sc, pot, e)
		return err
	})
	return out, err
}

// lockedEntry takes the pot's lock and then reads, as they are after it,
// the circle's scope, the pot (open, else 422 archived potId) and the
// entry, which the caller must be able to edit (an owner or adult of the
// recording household, active in the circle; else 403).
func lockedEntry(ctx context.Context, tx *store.Tx, circleID, potID, id int64) (*scope, db.CirclePot, db.CirclePotEntry, error) {
	var (
		pot db.CirclePot
		e   db.CirclePotEntry
	)
	// Visibility first (404 before anything else), then the lock.
	if _, err := loadScope(ctx, tx, circleID); err != nil {
		return nil, pot, e, err
	}
	if _, err := getPot(ctx, tx, circleID, potID); err != nil {
		return nil, pot, e, err
	}
	if _, err := getEntry(ctx, tx, circleID, potID, id); err != nil {
		return nil, pot, e, err
	}
	if err := lockPot(ctx, tx, potID); err != nil {
		return nil, pot, e, err
	}
	sc, err := loadScope(ctx, tx, circleID)
	if err != nil {
		return nil, pot, e, err
	}
	if pot, err = getPot(ctx, tx, circleID, potID); err != nil {
		return nil, pot, e, err
	}
	if e, err = getEntry(ctx, tx, circleID, potID, id); err != nil {
		return nil, pot, e, err
	}
	if !sc.mine(e.FromHouseholdID) {
		return nil, pot, e, access.ErrForbidden
	}
	return sc, pot, e, nil
}

// checkPendingRoom: one household may have at most MaxPendingFrom pending
// transfers in a pot (counted under the pot lock; except: the entry being
// edited).
func checkPendingRoom(ctx context.Context, tx *store.Tx, potID, householdID, except int64) error {
	n, err := tx.CountPendingTransfersFrom(ctx, db.CountPendingTransfersFromParams{PotID: potID, HouseholdID: householdID, ExceptID: except})
	if err != nil {
		return err
	}
	if n >= MaxPendingFrom {
		return &access.LimitError{Kind: LimitPendingTransfers, Max: MaxPendingFrom}
	}
	return nil
}

// UpdateEntry corrects an entry (an owner or adult of the recording
// household; the pot open). A transfer goes back to pending — and the
// (new) receiver is asked again — when its amount or receiver changes, and
// on any edit while it is rejected; a note- or date-only edit of a pending
// or confirmed transfer asks nothing. A transfer moved to another receiver
// tells the previous one it was removed (unless it had rejected it). An
// expense tells the other households only when its amount changes.
func (s *Service) UpdateEntry(ctx context.Context, userID, circleID, potID, id int64, p EntryPatch) (Entry, error) {
	var out Entry
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		sc, pot, e, err := lockedEntry(ctx, tx, circleID, potID, id)
		if err != nil {
			return err
		}
		m, err := acting(ctx, tx, userID, e.FromHouseholdID)
		if err != nil {
			return err
		}
		f := access.Fields{}
		next := db.UpdatePotEntryParams{
			ToHouseholdID: e.ToHouseholdID, AmountMinor: e.AmountMinor, OccurredOn: e.OccurredOn, Note: e.Note,
			ID: id, PotID: potID,
		}
		if pot.Kind == KindGap {
			// The round fixes a gap payment's amount and receiver.
			if p.AmountMinor != nil && *p.AmountMinor != e.AmountMinor {
				f.Set("amountMinor", access.ReasonNotAllowed)
			}
			if p.ToHouseholdID != nil && (e.ToHouseholdID == nil || *p.ToHouseholdID != *e.ToHouseholdID) {
				f.Set("toHouseholdId", access.ReasonNotAllowed)
			}
			if err := f.Err(); err != nil {
				return err
			}
			p.AmountMinor, p.ToHouseholdID = nil, nil
		}
		if p.AmountMinor != nil {
			if *p.AmountMinor < 1 || *p.AmountMinor > MaxAmountMinor {
				f.Set("amountMinor", access.ReasonOutOfRange)
			}
			next.AmountMinor = *p.AmountMinor
		}
		retarget := false
		if p.ToHouseholdID != nil {
			if e.Kind != KindTransfer {
				f.Set("toHouseholdId", access.ReasonNotAllowed)
			} else if e.ToHouseholdID == nil || *e.ToHouseholdID != *p.ToHouseholdID {
				members, err := potMembers(ctx, tx, potID)
				if err != nil {
					return err
				}
				if err := checkCounterpart(f, sc, members, e.FromHouseholdID, *p.ToHouseholdID); err != nil {
					return err
				}
				retarget = true
			}
			next.ToHouseholdID = p.ToHouseholdID
		}
		if p.OccurredOn != nil {
			today := civil(s.now(), location(m.Timezone))
			switch {
			case !validDate(*p.OccurredOn):
				f.Set("occurredOn", access.ReasonOutOfRange)
			case p.OccurredOn.After(today):
				f.Set("occurredOn", ReasonInFuture)
			}
			next.OccurredOn = *p.OccurredOn
		}
		if p.Note != nil {
			next.Note = cleanNote(f, "note", *p.Note)
		}
		if err := f.Err(); err != nil {
			return err
		}
		if pot.ClosedAt != nil {
			return access.Archived("potId")
		}
		transfer := e.Kind == KindTransfer
		amountChanged := next.AmountMinor != e.AmountMinor
		next.Reset = transfer && (amountChanged || retarget || e.ConfirmStatus == StatusRejected)
		if next.Reset && e.ConfirmStatus != StatusPending {
			if err := checkPendingRoom(ctx, tx, potID, e.FromHouseholdID, id); err != nil {
				return err
			}
		}
		if next.Reset && pot.Kind == KindGap {
			if err := checkRepend(ctx, tx, potID, e); err != nil {
				return err
			}
		}
		if transfer && retarget && e.ConfirmStatus != StatusRejected {
			// Built from the entry as it is now, before the change.
			if err := s.noticeRemoved(ctx, tx, id, notify.ReasonRetargeted); err != nil {
				return err
			}
		}
		row, err := tx.UpdatePotEntry(ctx, next)
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		if err := checkBounds(ctx, tx, potID); err != nil {
			return err
		}
		switch {
		case next.Reset:
			err = s.noticeEntry(ctx, tx, row.ID, notify.ReasonChanged)
		case !transfer && amountChanged:
			err = s.noticeEntry(ctx, tx, row.ID, notify.ReasonChanged)
		}
		if err != nil {
			return err
		}
		out, err = oneOut(ctx, tx, sc, pot, row)
		return err
	})
	return out, err
}

// DeleteEntry deletes an entry (an owner or adult of the recording
// household; the pot open). A transfer that was not rejected tells its
// receiver it was removed. A transaction the entry was also recorded as
// stays in the household's ledger.
func (s *Service) DeleteEntry(ctx context.Context, userID, circleID, potID, id int64) error {
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		_, pot, e, err := lockedEntry(ctx, tx, circleID, potID, id)
		if err != nil {
			return err
		}
		if pot.ClosedAt != nil {
			return access.Archived("potId")
		}
		if e.Kind == KindTransfer && e.ConfirmStatus != StatusRejected {
			if err := s.noticeRemoved(ctx, tx, id, notify.ReasonDeleted); err != nil {
				return err
			}
		}
		n, err := tx.DeletePotEntry(ctx, db.DeletePotEntryParams{ID: id, PotID: potID})
		if err != nil {
			return err
		}
		if n == 0 {
			return access.ErrNotFound
		}
		return nil
	})
}
