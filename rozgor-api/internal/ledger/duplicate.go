package ledger

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// The rule for an entry that may be the same operation as a draft, recorded
// another way (by hand, from the bank's SMS, from the receipt). It has the
// draft's amount and currency, is not a linked fee or cashback, moved the
// money as the draft says —
//
//   - it is of the draft's type, on any account (a hand-written one may name
//     the wrong account), or
//   - it moved the same sum the same way on the draft's own account: a
//     transfer or a debt entry for an expense or income, and for a draft of a
//     transfer (OtherAccountID) whatever took the sum from the one account or
//     brought it to the other. So the second bank's message about a transfer
//     already recorded is not written as an income on top of it —
//
// and
//
//   - lies within duplicateClose of the operation, or
//   - lies between the start of the operation's day (in the household's zone)
//     and duplicateLate after it: an entry typed by hand usually comes later
//     and bears the time it was typed. An entry that carries a balance from
//     the bank other than the draft's is left out here — the bank has told
//     about it on its own, so it is another operation (two equal bus fares).
//     Of an entry of another type only the balance of the draft's own account
//     tells: a transfer bears the other bank's as well.
//
// For a fiscal receipt's draft an entry with a receipt of its own is another
// purchase as well.
//
// It is only ever a warning: the user decides, nothing is refused.
const (
	duplicateClose = 5 * time.Minute
	duplicateLate  = 24 * time.Hour
)

// DuplicateQuery is a drafted operation to look for.
type DuplicateQuery struct {
	Type        string // TypeExpense or TypeIncome: which way the money went on AccountID
	AmountMinor int64
	Currency    string
	At          time.Time
	AccountID   *int64 // the draft's own account; preferred among several entries
	// OtherAccountID (with AccountID): the draft is a transfer, to this
	// account (TypeExpense) or from it (TypeIncome).
	OtherAccountID    *int64
	BalanceAfterMinor *int64 // what the bank said of AccountID, if it did
	// ClientID is the key the draft will be recorded with ("" none). Once it
	// is recorded there is nothing to warn about: recording it again finds
	// that entry.
	ClientID string
	// ReceiptRef is the draft's fiscal receipt ("" none); the same holds.
	ReceiptRef string
	// After: only entries with a larger id, that is, written after the one
	// the user has been warned about already (0: any).
	After int64
	// Except are entries known to be other operations.
	Except []int64
}

// PossibleDuplicates looks for an entry that may already be the operation of
// each query (0: none), as the user sees the ledger. A draft can wait for days
// before it is saved, and the same expense may be typed by hand meanwhile.
func (s *Service) PossibleDuplicates(ctx context.Context, userID, householdID int64, qs []DuplicateQuery) ([]int64, error) {
	out := make([]int64, len(qs))
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteWallet)
		if err != nil {
			return err
		}
		for i, q := range qs {
			if out[i], err = possibleDuplicate(ctx, tx, m, q); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func possibleDuplicate(ctx context.Context, tx *store.Tx, m access.Membership, q DuplicateQuery) (int64, error) {
	if u, ok := parseUUID(q.ClientID); ok {
		_, err := tx.GetTransactionByClientID(ctx, db.GetTransactionByClientIDParams{HouseholdID: m.HouseholdID, CreatedBy: m.ID, ClientID: u})
		if err == nil {
			return 0, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
	}
	var receipt *string
	if q.ReceiptRef != "" {
		if recorded, _, err := ReceiptRecorded(ctx, tx, m, q.ReceiptRef); err != nil || recorded {
			return 0, err
		}
		receipt = &q.ReceiptRef
	}
	at := q.At.In(location(m.Timezone))
	closeFrom := at.Add(-duplicateClose)
	wideFrom := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, at.Location())
	if closeFrom.Before(wideFrom) {
		wideFrom = closeFrom
	}
	out, in := q.AccountID, q.OtherAccountID
	if q.Type == TypeIncome {
		out, in = in, out
	}
	id, err := tx.FindPossibleDuplicate(ctx, db.FindPossibleDuplicateParams{
		HouseholdID:  m.HouseholdID,
		Type:         q.Type,
		IsMove:       q.AccountID != nil && q.OtherAccountID != nil,
		OutAccount:   out,
		InAccount:    in,
		AmountMinor:  q.AmountMinor,
		Currency:     q.Currency,
		WideFrom:     wideFrom,
		WideTo:       at.Add(duplicateLate),
		AfterID:      q.After,
		ExceptIds:    append([]int64{}, q.Except...), // never NULL: "<> ALL (NULL)" matches nothing
		CloseFrom:    closeFrom,
		CloseTo:      at.Add(duplicateClose),
		BalanceAfter: q.BalanceAfterMinor,
		ReceiptRef:   receipt,
		AccountID:    q.AccountID,
		TargetAt:     at,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	return id, err
}
