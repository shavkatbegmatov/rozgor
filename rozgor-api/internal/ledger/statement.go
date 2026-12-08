package ledger

import (
	"context"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// Limits of the account statement (contract).
const (
	// MaxRangeDays bounds a [from, to) range read in one request: the account
	// statement here, the analytics breakdown and the exports (planning).
	MaxRangeDays = 400
	// MaxStatementLines bounds the lines of one statement; a busier range is
	// refused (to: out_of_range) rather than cut, so a statement is never
	// silently incomplete.
	MaxStatementLines = 10_000
)

// CheckRange validates a [from, to) time range of at most MaxRangeDays days.
func CheckRange(from, to time.Time) error {
	switch {
	case !from.Before(to):
		return access.Invalid("to", httpx.ReasonInvalid)
	case to.Sub(from) > MaxRangeDays*24*time.Hour:
		return access.Invalid("to", access.ReasonOutOfRange)
	case !validDate(from) || !validDate(to):
		return access.Invalid("from", access.ReasonOutOfRange)
	}
	return nil
}

// AccountStatement is the contract's AccountStatement schema.
type AccountStatement struct {
	AccountID           int64           `json:"accountId"`
	Currency            string          `json:"currency"`
	From                time.Time       `json:"from"`
	To                  time.Time       `json:"to"`
	OpeningBalanceMinor int64           `json:"openingBalanceMinor"`
	ClosingBalanceMinor int64           `json:"closingBalanceMinor"`
	Lines               []StatementLine `json:"lines"`
}

// StatementLine is one transaction's effect on the account and the balance
// right after it.
type StatementLine struct {
	TransactionID int64     `json:"transactionId"`
	OccurredAt    time.Time `json:"occurredAt"`
	AmountMinor   int64     `json:"amountMinor"`
	BalanceMinor  int64     `json:"balanceMinor"`
}

// statementSQL reads a statement in one statement, so that the opening
// balance and the lines come from the same snapshot (two queries could
// straddle a concurrent commit and disagree).
//
// legs: the account's postings of the transactions from $3 on (a transaction
// touches an account only through account_id or to_account_id;
// transactions_account_idx serves the first by (account_id, occurred_at),
// transactions_to_account_idx the second by to_account_id alone, its
// occurred_at bound checked per row). The opening balance is the
// account's whole balance — the sum ListAccounts shows — minus those legs, so
// the history before $3 is never joined row by row; legs stay ungrouped for
// that sum, only the lines in [$3, $4) are grouped per transaction.
// MATERIALIZED: the opening is referenced twice below, and inlined it was
// computed twice (each a scan of the account's postings). The running balance
// is a window over the lines; the LIMIT ($5 = the cap + 1) applies after it,
// which only drops lines from the end. LEFT JOIN: a range without lines still
// returns the opening balance (one row whose line columns are NULL).
const statementSQL = `
WITH legs AS (
  SELECT t.id, t.occurred_at, p.amount_minor
  FROM transactions t
  JOIN postings p ON p.transaction_id = t.id AND p.account_id = $2
  WHERE t.household_id = $1 AND t.occurred_at >= $3
    AND (t.account_id = $2 OR t.to_account_id = $2)
), opening AS MATERIALIZED (
  SELECT (SELECT COALESCE(SUM(amount_minor), 0) FROM postings WHERE household_id = $1 AND account_id = $2)::bigint
       - (SELECT COALESCE(SUM(amount_minor), 0) FROM legs)::bigint AS amount
), lines AS (
  SELECT id, occurred_at, SUM(amount_minor)::bigint AS amount,
         SUM(SUM(amount_minor)) OVER (ORDER BY occurred_at, id ROWS UNBOUNDED PRECEDING)::bigint AS running
  FROM legs
  WHERE occurred_at < $4
  GROUP BY id, occurred_at
  ORDER BY occurred_at, id
  LIMIT $5
)
SELECT o.amount, l.id, l.occurred_at, l.amount, o.amount + l.running
FROM opening o LEFT JOIN lines l ON true
ORDER BY l.occurred_at, l.id`

// Statement returns the movements of an account in [from, to): one line per
// transaction touching it, with its signed effect and the balance after it,
// all computed from postings. Read like accounts (owner, adult, proxy,
// viewer; a child is ErrForbidden — the statement is not part of its
// wallet's operations). An archived account is readable. Sealed secret
// expenses appear like any other line: only their amount, time and account,
// which everybody sees anyway.
func (s *Service) Statement(ctx context.Context, userID, householdID, accountID int64, from, to time.Time) (AccountStatement, error) {
	var out AccountStatement
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, access.ReadLedger); err != nil {
			return err
		}
		a, err := accountRef(ctx, tx, householdID, accountID)
		if err != nil {
			return err
		}
		if err := CheckRange(from, to); err != nil {
			return err
		}
		rows, err := tx.Raw.Query(ctx, statementSQL, householdID, accountID, from, to, MaxStatementLines+1)
		if err != nil {
			return err
		}
		defer rows.Close()
		out = AccountStatement{AccountID: a.ID, Currency: a.Currency, From: from.UTC(), To: to.UTC(), Lines: []StatementLine{}}
		for rows.Next() {
			var (
				id      *int64
				at      *time.Time
				amount  *int64
				balance *int64
			)
			if err := rows.Scan(&out.OpeningBalanceMinor, &id, &at, &amount, &balance); err != nil {
				return err
			}
			if id != nil {
				out.Lines = append(out.Lines, StatementLine{TransactionID: *id, OccurredAt: at.UTC(), AmountMinor: *amount, BalanceMinor: *balance})
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if len(out.Lines) > MaxStatementLines {
			return access.Invalid("to", access.ReasonOutOfRange)
		}
		out.ClosingBalanceMinor = out.OpeningBalanceMinor
		if n := len(out.Lines); n > 0 {
			out.ClosingBalanceMinor = out.Lines[n-1].BalanceMinor
		}
		return nil
	})
	return out, err
}
