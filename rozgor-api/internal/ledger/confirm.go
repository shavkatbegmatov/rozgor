package ledger

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// requestConfirmation enqueues a confirm_request to the user of the row's
// confirm member, in the same database transaction as the write. The dedupe
// key carries the row's version (updated_at), so every change that resets
// the confirmation asks again, while a retried write does not.
func (s *Service) requestConfirmation(ctx context.Context, tx *store.Tx, row db.Transaction, reason string) error {
	if row.ConfirmMemberID == nil {
		return nil
	}
	uid, err := memberUser(ctx, tx, row.HouseholdID, *row.ConfirmMemberID)
	if err != nil || uid == nil {
		return err
	}
	p := notify.ConfirmRequestPayload{
		HouseholdID: row.HouseholdID, TransactionID: row.ID, Type: row.Type, AmountMinor: row.AmountMinor,
		Currency: row.Currency, ToAmountMinor: row.ToAmountMinor, ToCurrency: row.ToCurrency,
		AccountID: row.AccountID, ToAccountID: row.ToAccountID, AuthorMemberID: row.CreatedBy,
		ConfirmMemberID: *row.ConfirmMemberID, DebtID: row.DebtID, DebtDeltaMinor: row.DebtDeltaMinor,
		Note: row.Note, Reason: reason,
	}
	key := notify.KindConfirmRequest + ":" + strconv.FormatInt(row.ID, 10) + ":" + strconv.FormatInt(row.UpdatedAt.UnixMicro(), 10)
	_, err = notify.Enqueue(ctx, tx, row.HouseholdID, *uid, notify.KindConfirmRequest, p, key, s.now())
	return err
}

// ConfirmTransaction records the decision of the member named in
// confirmMemberId: accept (confirmed) or reject (rejected). Any role may
// decide (also a viewer) — but only that member (ErrForbidden otherwise) and
// only while pending (ErrConflict otherwise). Rejection does not undo the
// transaction: its author is notified (confirm_rejected) to fix or delete it.
//
// The bot uses ConfirmTransactionVersion for the buttons of a confirm_request.
func (s *Service) ConfirmTransaction(ctx context.Context, userID, householdID, id int64, accept bool) (Transaction, error) {
	return s.ConfirmTransactionVersion(ctx, userID, householdID, id, accept, 0)
}

// ErrChanged: the transaction changed after the version the caller decided
// on (it wraps access.ErrConflict).
var ErrChanged = fmt.Errorf("ledger: transaction changed since it was shown: %w", access.ErrConflict)

// Version is a transaction's version for ConfirmTransactionVersion: its
// updated_at in Unix microseconds.
func (t Transaction) Version() int64 { return t.UpdatedAt.UnixMicro() }

// ConfirmTransactionVersion is ConfirmTransaction for a decision taken on a
// particular version of the transaction (Transaction.Version; 0: any): when
// it changed since — its amount, its note, anything — the result is
// ErrChanged and nothing is decided.
func (s *Service) ConfirmTransactionVersion(ctx context.Context, userID, householdID, id int64, accept bool, version int64) (Transaction, error) {
	var out Transaction
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.Load(ctx, tx, userID, householdID)
		if err != nil {
			return err
		}
		if !m.Can(access.ReadWallet) {
			return access.ErrForbidden
		}
		// A child is asked only about a transfer into its own wallet
		// (confirmTarget), so it decides only what it can see.
		w, err := LoadWallet(ctx, tx, m)
		if err != nil {
			return err
		}
		row, err := tx.GetTransaction(ctx, db.GetTransactionParams{ID: id, HouseholdID: householdID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !w.touches(row)) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		if row.ConfirmMemberID == nil || *row.ConfirmMemberID != m.ID {
			return access.ErrForbidden
		}
		if row.ConfirmStatus != ConfirmPending {
			return access.ErrConflict
		}
		if version != 0 && row.UpdatedAt.UnixMicro() != version {
			return ErrChanged
		}
		// The version goes into the UPDATE's own condition: an edit that
		// committed while this decision waited for the row lock leaves the
		// changed transaction pending (READ COMMITTED re-checks the row).
		var seen *time.Time
		if version != 0 {
			v := time.UnixMicro(version)
			seen = &v
		}
		var status *string
		if err := tx.Raw.QueryRow(ctx, "SELECT app_decide_confirmation($1, $2, $3)", id, accept, seen).Scan(&status); err != nil {
			return err
		}
		if status == nil {
			// Decided, reset or changed concurrently.
			now, err := tx.GetTransaction(ctx, db.GetTransactionParams{ID: id, HouseholdID: householdID})
			if errors.Is(err, pgx.ErrNoRows) {
				return access.ErrNotFound
			}
			if err != nil {
				return err
			}
			if version != 0 && now.ConfirmStatus == ConfirmPending && now.ConfirmMemberID != nil &&
				*now.ConfirmMemberID == m.ID && now.UpdatedAt.UnixMicro() != version {
				return ErrChanged
			}
			return access.ErrConflict
		}
		if row, err = tx.GetTransaction(ctx, db.GetTransactionParams{ID: id, HouseholdID: householdID}); err != nil {
			return err
		}
		out = forMember(m, transactionFrom(row))
		type decision struct {
			ConfirmStatus string `json:"confirmStatus"`
		}
		if err := Audit(ctx, tx, householdID, m.ID, "transaction.confirm", id,
			decision{ConfirmPending}, decision{*status}); err != nil {
			return err
		}
		if *status != ConfirmRejected {
			return nil
		}
		author, err := memberUser(ctx, tx, householdID, row.CreatedBy)
		if err != nil || author == nil {
			return err
		}
		at := s.now()
		if row.ConfirmDecidedAt != nil {
			at = *row.ConfirmDecidedAt
		}
		key := notify.KindConfirmRejected + ":" + strconv.FormatInt(id, 10) + ":" + strconv.FormatInt(at.UnixMicro(), 10)
		_, err = notify.Enqueue(ctx, tx, householdID, *author, notify.KindConfirmRejected, notify.ConfirmRejectedPayload{
			HouseholdID: householdID, TransactionID: id, Type: row.Type, AmountMinor: row.AmountMinor,
			Currency: row.Currency, AuthorMemberID: row.CreatedBy, RejectedByMemberID: m.ID, Note: row.Note,
		}, key, s.now())
		return err
	})
	return out, err
}
