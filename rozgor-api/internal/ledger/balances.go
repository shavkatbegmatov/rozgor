package ledger

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Post-transaction balance status values (contract: TransactionBalanceStatus).
const (
	BalanceStatusAuto     = "auto"
	BalanceStatusMatched  = "matched"
	BalanceStatusVerified = "verified"
	BalanceStatusMismatch = "mismatch"
	BalanceStatusBroken   = "broken"
)

// Stated balance sources (contract: TransactionBalanceSource).
const (
	BalanceSourceManual = "manual"
	BalanceSourceBank   = "bank"
)

// Verification provenance (contract: TransactionBalanceVerifiedVia).
const (
	BalanceVerifiedViaRow        = "row"
	BalanceVerifiedViaCheckpoint = "checkpoint"
	BalanceVerifiedViaBoth       = "both"
)

// TransactionAccountBalance is one entry of Transaction.Balances: the ledger
// balance on AccountID right after the transaction, any stated reference balance,
// and the derived verification status.
type TransactionAccountBalance struct {
	AccountID            int64      `json:"accountId"`
	Currency             string     `json:"currency"`
	BalanceAfterMinor    int64      `json:"balanceAfterMinor"`
	Status               string     `json:"status"`
	StatedBalanceMinor   *int64     `json:"statedBalanceMinor"`
	StatedSource         *string    `json:"statedSource"`
	DiffMinor            *int64     `json:"diffMinor"`
	VerifiedAt           *time.Time `json:"verifiedAt"`
	VerifiedBy           *int64     `json:"verifiedBy"`
	VerifiedBalanceMinor *int64     `json:"verifiedBalanceMinor"`
	VerifiedVia          *string    `json:"verifiedVia"`
}

// BalanceSetInput is the request to set or clear a transaction's stated
// balance or verification mark on one account.
type BalanceSetInput struct {
	StatedBalanceMinor httpx.Optional[int64]
	Source             string
	Verified           *bool
}

type storedTxBalance struct {
	TransactionID        int64
	AccountID            int64
	StatedBalanceMinor   *int64
	StatedSource         *string
	VerifiedAt           *time.Time
	VerifiedBy           *int64
	VerifiedBalanceMinor *int64
}

func (b *storedTxBalance) present() bool {
	return b != nil && (b.StatedBalanceMinor != nil || b.VerifiedAt != nil)
}

func (b *storedTxBalance) auditPayload() map[string]any {
	if !b.present() {
		return nil
	}
	return map[string]any{
		"accountId":            b.AccountID,
		"statedBalanceMinor":   b.StatedBalanceMinor,
		"statedSource":         b.StatedSource,
		"verifiedAt":           b.VerifiedAt,
		"verifiedBy":           b.VerifiedBy,
		"verifiedBalanceMinor": b.VerifiedBalanceMinor,
	}
}

func (b *storedTxBalance) clone() *storedTxBalance {
	if b == nil {
		return nil
	}
	c := *b
	if b.StatedBalanceMinor != nil {
		v := *b.StatedBalanceMinor
		c.StatedBalanceMinor = &v
	}
	if b.StatedSource != nil {
		v := *b.StatedSource
		c.StatedSource = &v
	}
	if b.VerifiedAt != nil {
		v := b.VerifiedAt.UTC()
		c.VerifiedAt = &v
	}
	if b.VerifiedBy != nil {
		v := *b.VerifiedBy
		c.VerifiedBy = &v
	}
	if b.VerifiedBalanceMinor != nil {
		v := *b.VerifiedBalanceMinor
		c.VerifiedBalanceMinor = &v
	}
	return &c
}

func validBalanceSource(s string) bool {
	return s == "" || s == BalanceSourceManual || s == BalanceSourceBank
}

func cleanBalanceSource(s string) string {
	if s == "" {
		return BalanceSourceManual
	}
	return s
}

func inBalanceRange(v int64) bool {
	return v >= -MaxBalanceMinor && v <= MaxBalanceMinor
}

// deriveAccountBalance computes Status, DiffMinor and VerifiedVia on read.
// Priority: broken > mismatch > verified > matched > auto.
func deriveAccountBalance(accountID int64, currency string, ledgerBal int64, stored *storedTxBalance, cpMark *ReconciledMark) TransactionAccountBalance {
	out := TransactionAccountBalance{
		AccountID:         accountID,
		Currency:          currency,
		BalanceAfterMinor: ledgerBal,
		Status:            BalanceStatusAuto,
	}
	hasStated := stored != nil && stored.StatedBalanceMinor != nil
	if hasStated {
		v := *stored.StatedBalanceMinor
		out.StatedBalanceMinor = &v
		if stored.StatedSource != nil {
			src := *stored.StatedSource
			out.StatedSource = &src
		}
	}
	hasRowVerified := stored != nil && stored.VerifiedAt != nil && stored.VerifiedBalanceMinor != nil
	if hasRowVerified {
		at := stored.VerifiedAt.UTC()
		out.VerifiedAt = &at
		if stored.VerifiedBy != nil {
			by := *stored.VerifiedBy
			out.VerifiedBy = &by
		}
		vb := *stored.VerifiedBalanceMinor
		out.VerifiedBalanceMinor = &vb
	}
	rowOK := hasRowVerified && *stored.VerifiedBalanceMinor == ledgerBal
	rowBroken := hasRowVerified && *stored.VerifiedBalanceMinor != ledgerBal
	cpOK := cpMark != nil && cpMark.State == MarkOK
	cpBroken := cpMark != nil && cpMark.State != MarkOK

	switch {
	case (rowOK || rowBroken) && (cpOK || cpBroken):
		v := BalanceVerifiedViaBoth
		out.VerifiedVia = &v
	case rowOK || rowBroken:
		v := BalanceVerifiedViaRow
		out.VerifiedVia = &v
	case cpOK || cpBroken:
		v := BalanceVerifiedViaCheckpoint
		out.VerifiedVia = &v
	}

	statedMismatch := hasStated && *stored.StatedBalanceMinor != ledgerBal
	switch {
	case rowBroken || cpBroken:
		out.Status = BalanceStatusBroken
	case statedMismatch:
		out.Status = BalanceStatusMismatch
	case rowOK || cpOK:
		out.Status = BalanceStatusVerified
	case hasStated:
		out.Status = BalanceStatusMatched
	default:
		out.Status = BalanceStatusAuto
	}

	if hasStated {
		d := *stored.StatedBalanceMinor - ledgerBal
		out.DiffMinor = &d
	} else if rowBroken {
		d := *stored.VerifiedBalanceMinor - ledgerBal
		out.DiffMinor = &d
	}
	return out
}

// transactionRunningBalancesSQL computes the exact running ledger balance after
// each requested (transaction_id, account_id) without scanning history before the
// earliest loaded transaction on that account. Uses UNION (not OR) so PostgreSQL
// uses both transactions_account_idx and transactions_to_account_occurred_idx.
const transactionRunningBalancesSQL = `
WITH bounds AS (
  SELECT account_id, min_at
  FROM unnest($2::bigint[], $3::timestamptz[]) AS b(account_id, min_at)
),
totals AS (
  SELECT b.account_id, COALESCE(SUM(p.amount_minor), 0)::bigint AS total
  FROM bounds b
  LEFT JOIN postings p ON p.household_id = $1 AND p.account_id = b.account_id
  GROUP BY b.account_id
),
touched_tx AS (
  SELECT b.account_id, t.id AS transaction_id, t.occurred_at
  FROM bounds b
  JOIN transactions t ON t.household_id = $1 AND t.account_id = b.account_id AND t.occurred_at >= b.min_at
  UNION
  SELECT b.account_id, t.id AS transaction_id, t.occurred_at
  FROM bounds b
  JOIN transactions t ON t.household_id = $1 AND t.to_account_id = b.account_id AND t.occurred_at >= b.min_at
),
legs AS (
  SELECT tt.account_id, tt.transaction_id, tt.occurred_at, SUM(p.amount_minor)::bigint AS delta
  FROM touched_tx tt
  JOIN postings p ON p.household_id = $1 AND p.transaction_id = tt.transaction_id AND p.account_id = tt.account_id
  GROUP BY tt.account_id, tt.transaction_id, tt.occurred_at
),
from_min AS (
  SELECT account_id, COALESCE(SUM(delta), 0)::bigint AS sum_from_min
  FROM legs
  GROUP BY account_id
),
running AS (
  SELECT l.account_id, l.transaction_id,
         (tot.total - COALESCE(fm.sum_from_min, 0)
          + SUM(l.delta) OVER (PARTITION BY l.account_id ORDER BY l.occurred_at ASC, l.transaction_id ASC ROWS UNBOUNDED PRECEDING))::bigint AS balance_after_minor
  FROM legs l
  JOIN totals tot ON tot.account_id = l.account_id
  LEFT JOIN from_min fm ON fm.account_id = l.account_id
)
SELECT r.transaction_id, r.account_id, r.balance_after_minor
FROM running r
WHERE r.transaction_id = ANY($4::bigint[])`

const transactionBalancesMetaSQL = `
SELECT transaction_id, account_id, stated_balance_minor, stated_source,
       verified_at, verified_by, verified_balance_minor
FROM transaction_balances
WHERE household_id = $1 AND transaction_id = ANY($2::bigint[])`

type txAccKey struct {
	txID      int64
	accountID int64
}

type accountLeg struct {
	accountID int64
	currency  string
}

func transactionLegs(t Transaction, w Wallet) []accountLeg {
	var legs []accountLeg
	if t.AccountID != nil && w.Has(*t.AccountID) {
		legs = append(legs, accountLeg{accountID: *t.AccountID, currency: t.Currency})
	}
	if t.Type == TypeTransfer && t.ToAccountID != nil && w.Has(*t.ToAccountID) {
		if t.AccountID == nil || *t.ToAccountID != *t.AccountID {
			cur := t.Currency
			if t.ToCurrency != nil {
				cur = *t.ToCurrency
			}
			legs = append(legs, accountLeg{accountID: *t.ToAccountID, currency: cur})
		}
	}
	return legs
}

// fillTransactionBalances populates Transaction.Balances in a small fixed
// number of batch queries. Children receive only their own wallet accounts with
// computed auto balances (never stated/verified metadata, and never the other
// side of a parent->child transfer).
func fillTransactionBalances(ctx context.Context, tx *store.Tx, m access.Membership, ts []Transaction) error {
	if len(ts) == 0 {
		return nil
	}
	w, err := LoadWallet(ctx, tx, m)
	if err != nil {
		return err
	}
	minAtByAcc := map[int64]time.Time{}
	txIDs := make([]int64, 0, len(ts))
	for i := range ts {
		ts[i].Balances = []TransactionAccountBalance{}
		legs := transactionLegs(ts[i], w)
		if len(legs) == 0 {
			continue
		}
		txIDs = append(txIDs, ts[i].ID)
		for _, leg := range legs {
			cur, ok := minAtByAcc[leg.accountID]
			if !ok || ts[i].OccurredAt.Before(cur) {
				minAtByAcc[leg.accountID] = ts[i].OccurredAt
			}
		}
	}
	if len(minAtByAcc) == 0 {
		return nil
	}
	accIDs := make([]int64, 0, len(minAtByAcc))
	minAts := make([]time.Time, 0, len(minAtByAcc))
	for id, at := range minAtByAcc {
		accIDs = append(accIDs, id)
		minAts = append(minAts, at)
	}

	running := map[txAccKey]int64{}
	rows, err := tx.Raw.Query(ctx, transactionRunningBalancesSQL, m.HouseholdID, accIDs, minAts, txIDs)
	if err != nil {
		return err
	}
	for rows.Next() {
		var (
			txID, accID, bal int64
		)
		if err := rows.Scan(&txID, &accID, &bal); err != nil {
			rows.Close()
			return err
		}
		running[txAccKey{txID: txID, accountID: accID}] = bal
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	storedMap := map[txAccKey]*storedTxBalance{}
	if !m.IsChild() {
		metaRows, err := tx.Raw.Query(ctx, transactionBalancesMetaSQL, m.HouseholdID, txIDs)
		if err != nil {
			return err
		}
		for metaRows.Next() {
			var b storedTxBalance
			if err := metaRows.Scan(&b.TransactionID, &b.AccountID, &b.StatedBalanceMinor, &b.StatedSource,
				&b.VerifiedAt, &b.VerifiedBy, &b.VerifiedBalanceMinor); err != nil {
				metaRows.Close()
				return err
			}
			c := b
			storedMap[txAccKey{txID: b.TransactionID, accountID: b.AccountID}] = &c
		}
		metaRows.Close()
		if err := metaRows.Err(); err != nil {
			return err
		}
	}

	for i := range ts {
		legs := transactionLegs(ts[i], w)
		if len(legs) == 0 {
			continue
		}
		marksByAcc := map[int64]*ReconciledMark{}
		if !m.IsChild() {
			for j := range ts[i].Reconciled {
				mk := &ts[i].Reconciled[j]
				marksByAcc[mk.AccountID] = mk
			}
		}
		balances := make([]TransactionAccountBalance, 0, len(legs))
		for _, leg := range legs {
			bal, ok := running[txAccKey{txID: ts[i].ID, accountID: leg.accountID}]
			if !ok {
				continue
			}
			k := txAccKey{txID: ts[i].ID, accountID: leg.accountID}
			balances = append(balances, deriveAccountBalance(leg.accountID, leg.currency, bal, storedMap[k], marksByAcc[leg.accountID]))
		}
		ts[i].Balances = balances
	}
	return nil
}

const ledgerBalanceAtSQL = `
WITH after_tx AS (
  SELECT t.id, p.amount_minor
  FROM transactions t
  JOIN postings p ON p.transaction_id = t.id AND p.account_id = $2
  WHERE t.household_id = $1 AND t.account_id = $2
    AND (t.occurred_at > $3 OR (t.occurred_at = $3 AND t.id > $4))
  UNION ALL
  SELECT t.id, p.amount_minor
  FROM transactions t
  JOIN postings p ON p.transaction_id = t.id AND p.account_id = $2
  WHERE t.household_id = $1 AND t.to_account_id = $2 AND t.to_account_id <> COALESCE(t.account_id, 0)
    AND (t.occurred_at > $3 OR (t.occurred_at = $3 AND t.id > $4))
)
SELECT ((SELECT COALESCE(SUM(amount_minor), 0) FROM postings WHERE household_id = $1 AND account_id = $2)
      - (SELECT COALESCE(SUM(amount_minor), 0) FROM after_tx))::bigint`

// ledgerBalanceAt returns the exact ledger balance of accountID right after
// transaction row (ordered by occurred_at, id). Caller holds account lock.
func ledgerBalanceAt(ctx context.Context, tx *store.Tx, householdID, accountID int64, occurredAt time.Time, txID int64) (int64, error) {
	var bal int64
	err := tx.Raw.QueryRow(ctx, ledgerBalanceAtSQL, householdID, accountID, occurredAt, txID).Scan(&bal)
	return bal, err
}

func loadStoredTxBalance(ctx context.Context, tx *store.Tx, householdID, txID, accountID int64) (*storedTxBalance, error) {
	var b storedTxBalance
	err := tx.Raw.QueryRow(ctx, `
		SELECT transaction_id, account_id, stated_balance_minor, stated_source,
		       verified_at, verified_by, verified_balance_minor
		FROM transaction_balances
		WHERE household_id = $1 AND transaction_id = $2 AND account_id = $3`,
		householdID, txID, accountID,
	).Scan(&b.TransactionID, &b.AccountID, &b.StatedBalanceMinor, &b.StatedSource,
		&b.VerifiedAt, &b.VerifiedBy, &b.VerifiedBalanceMinor)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &b, nil
}

func (s *Service) applyBalanceMeta(ctx context.Context, tx *store.Tx, m access.Membership, row db.Transaction, accountID int64, in BalanceSetInput, writeAudit bool) error {
	old, err := loadStoredTxBalance(ctx, tx, m.HouseholdID, row.ID, accountID)
	if err != nil {
		return err
	}
	var next storedTxBalance
	if old != nil {
		next = *old.clone()
	} else {
		next = storedTxBalance{TransactionID: row.ID, AccountID: accountID}
	}

	if in.StatedBalanceMinor.Set {
		if in.StatedBalanceMinor.Null {
			next.StatedBalanceMinor = nil
			next.StatedSource = nil
		} else {
			v := in.StatedBalanceMinor.Value
			src := cleanBalanceSource(in.Source)
			next.StatedBalanceMinor = &v
			next.StatedSource = &src
		}
	}
	if in.Verified != nil {
		if err := m.Require(access.ManageLedger); err != nil {
			return err
		}
		if *in.Verified {
			ledgerBal, err := ledgerBalanceAt(ctx, tx, m.HouseholdID, accountID, row.OccurredAt, row.ID)
			if err != nil {
				return err
			}
			if next.StatedBalanceMinor != nil && *next.StatedBalanceMinor != ledgerBal {
				return &access.BalanceMismatchError{
					LedgerDeltaMinor: ledgerBal,
					StatedDeltaMinor: *next.StatedBalanceMinor,
					DiffMinor:        *next.StatedBalanceMinor - ledgerBal,
				}
			}
			now := s.now()
			by := m.ID
			next.VerifiedAt = &now
			next.VerifiedBy = &by
			next.VerifiedBalanceMinor = &ledgerBal
		} else {
			next.VerifiedAt = nil
			next.VerifiedBy = nil
			next.VerifiedBalanceMinor = nil
		}
	}

	changed := !equalStoredBalance(old, &next)
	if !next.present() {
		if old.present() {
			if _, err := tx.Raw.Exec(ctx, `
				DELETE FROM transaction_balances
				WHERE household_id = $1 AND transaction_id = $2 AND account_id = $3`,
				m.HouseholdID, row.ID, accountID); err != nil {
				return err
			}
		}
	} else {
		if _, err := tx.Raw.Exec(ctx, `
			INSERT INTO transaction_balances (
				transaction_id, account_id, household_id,
				stated_balance_minor, stated_source,
				verified_at, verified_by, verified_balance_minor,
				updated_by, updated_at
			) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, now())
			ON CONFLICT (transaction_id, account_id) DO UPDATE SET
				stated_balance_minor = EXCLUDED.stated_balance_minor,
				stated_source = EXCLUDED.stated_source,
				verified_at = EXCLUDED.verified_at,
				verified_by = EXCLUDED.verified_by,
				verified_balance_minor = EXCLUDED.verified_balance_minor,
				updated_by = EXCLUDED.updated_by,
				updated_at = now()`,
			row.ID, accountID, m.HouseholdID,
			next.StatedBalanceMinor, next.StatedSource,
			next.VerifiedAt, next.VerifiedBy, next.VerifiedBalanceMinor,
			m.ID,
		); err != nil {
			return err
		}
	}
	if writeAudit && changed {
		return Audit(ctx, tx, m.HouseholdID, m.ID, "transaction.balance_set", row.ID, old.auditPayload(), next.auditPayload())
	}
	return nil
}

func equalStoredBalance(a, b *storedTxBalance) bool {
	if !a.present() && !b.present() {
		return true
	}
	if a.present() != b.present() {
		return false
	}
	sameStr := func(x, y *string) bool { return (x == nil) == (y == nil) && (x == nil || *x == *y) }
	return sameID(a.StatedBalanceMinor, b.StatedBalanceMinor) &&
		sameStr(a.StatedSource, b.StatedSource) &&
		(a.VerifiedAt == nil) == (b.VerifiedAt == nil) &&
		sameID(a.VerifiedBy, b.VerifiedBy) &&
		sameID(a.VerifiedBalanceMinor, b.VerifiedBalanceMinor)
}

func deleteStaleTxBalances(ctx context.Context, tx *store.Tx, householdID, txID int64, keepAccounts ...int64) error {
	var keep []int64
	for _, id := range keepAccounts {
		if id > 0 && !slices.Contains(keep, id) {
			keep = append(keep, id)
		}
	}
	if len(keep) == 0 {
		_, err := tx.Raw.Exec(ctx, `DELETE FROM transaction_balances WHERE household_id = $1 AND transaction_id = $2`,
			householdID, txID)
		return err
	}
	_, err := tx.Raw.Exec(ctx, `
		DELETE FROM transaction_balances
		WHERE household_id = $1 AND transaction_id = $2 AND account_id <> ALL($3::bigint[])`,
		householdID, txID, keep)
	return err
}

func checkBalanceSetInput(f access.Fields, in BalanceSetInput) {
	if in.StatedBalanceMinor.Set && !in.StatedBalanceMinor.Null && !inBalanceRange(in.StatedBalanceMinor.Value) {
		f.Set("statedBalanceMinor", access.ReasonOutOfRange)
	}
	if !validBalanceSource(in.Source) {
		f.Set("source", httpx.ReasonInvalid)
	} else if in.Source != "" && (!in.StatedBalanceMinor.Set || in.StatedBalanceMinor.Null) {
		f.Set("source", access.ReasonNotAllowed)
	}
}

const lockTxKeyShareSQL = `
SELECT id, household_id, type, occurred_at, amount_minor, currency, account_id, to_account_id, to_amount_minor,
       to_currency, category_id, member_id, note, source, client_id, created_by, created_at, updated_at, debt_id,
       debt_delta_minor, related_id, purpose, confirm_status, confirm_member_id, confirm_decided_at,
       utility_service_id, utility_period, recurring_rule_id, recurring_due_on, receipt_ref
FROM transactions
WHERE id = $1 AND household_id = $2
FOR KEY SHARE`

// lockTxKeyShare takes a key-share lock under SELECT RLS (unlike FOR UPDATE),
// so SetTransactionBalance works on another member's sealed secret expense
// while still serialising against concurrent FOR UPDATE edits and deletes.
func lockTxKeyShare(ctx context.Context, tx *store.Tx, householdID, txID int64) (db.Transaction, error) {
	rows, err := tx.Raw.Query(ctx, lockTxKeyShareSQL, txID, householdID)
	if err != nil {
		return db.Transaction{}, err
	}
	return pgx.CollectOneRow(rows, pgx.RowToStructByName[db.Transaction])
}

// SetTransactionBalance sets or clears a transaction's stated post-operation
// balance and/or verification mark on one of the accounts it touches. Does not
// mutate postings and works on another member's sealed secret expense without
// exposing or modifying secret fields.
func (s *Service) SetTransactionBalance(ctx context.Context, userID, householdID, txID, accountID int64, in BalanceSetInput) (Transaction, error) {
	var out Transaction
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteWallet)
		if err != nil {
			return err
		}
		if m.IsChild() {
			return access.ErrForbidden
		}
		if in.Verified != nil {
			if err := m.Require(access.ManageLedger); err != nil {
				return err
			}
		}
		if !in.StatedBalanceMinor.Set && in.Verified == nil {
			return access.Invalid("body", httpx.ReasonRequired)
		}
		f := access.Fields{}
		checkBalanceSetInput(f, in)
		if err := f.Err(); err != nil {
			return err
		}
		cur, err := tx.GetTransaction(ctx, db.GetTransactionParams{ID: txID, HouseholdID: householdID})
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		if cur.Type == TypeOpening || cur.Type == TypeAdjustment {
			if err := m.Require(access.ManageLedger); err != nil {
				return err
			}
		}
		if _, err := accountRef(ctx, tx, householdID, accountID); err != nil {
			return err
		}
		touches := (cur.AccountID != nil && *cur.AccountID == accountID) ||
			(cur.ToAccountID != nil && *cur.ToAccountID == accountID)
		if !touches {
			return access.Invalid("accountId", httpx.ReasonInvalid)
		}
		row, err := lockTxKeyShare(ctx, tx, householdID, txID)
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		// Re-check after lock in case an account changed concurrently.
		touches = (row.AccountID != nil && *row.AccountID == accountID) ||
			(row.ToAccountID != nil && *row.ToAccountID == accountID)
		if !touches {
			return access.Invalid("accountId", httpx.ReasonInvalid)
		}
		if err := lockAccounts(ctx, tx, accountID); err != nil {
			return err
		}
		if err := s.applyBalanceMeta(ctx, tx, m, row, accountID, in, true); err != nil {
			return err
		}
		if out, err = presentOne(ctx, tx, m, row); err != nil {
			return err
		}
		return markReceiptItems(ctx, tx, householdID, &out)
	})
	return out, err
}
