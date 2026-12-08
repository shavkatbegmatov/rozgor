package ledger

import (
	"context"
	"fmt"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// header is the part of a transaction row that determines its postings, plus
// its debt link (which, for an internal debt, has no postings of its own).
type header struct {
	Type          string
	AmountMinor   int64
	Currency      string
	AccountID     int64 // 0 for debt_charge and debt_opening
	ToAccountID   *int64
	ToAmountMinor *int64
	ToCurrency    *string
	CategoryID    *int64
	CategoryKind  string // debt_charge: the category's kind decides the sign
	DebtID        *int64
	DebtDelta     *int64
	DebtDirection string // debt_opening: the external debt's direction decides the sign
	// Creditor and Debtor are the members of an internal-debt link (money
	// went from the creditor to the debtor); 0 without one.
	Creditor, Debtor int64
}

// postingsFor applies the sign tables of migrations/0002_ledger.sql and
// 0003_debts.sql:
//
//	expense     account −S,  category +S
//	income      account +S,  category −S
//	transfer    account −S,  destination +T  (different currencies: trading +S [S], trading −T [T])
//	opening /   account +S (S signed),  equity −S
//	adjustment
//	debt_out    account −S,  debt +S
//	debt_in     account +S,  debt −S
//	debt_charge category +S (expense category) or −S (income category), debt the opposite
//	debt_opening debt +S (lent) or −S (borrowed), equity the opposite
//
// The result sums to zero per currency. An inconsistent header is a bug in
// the caller and returns an error rather than unbalanced postings.
func postingsFor(h header) ([]Posting, error) {
	s, cur := h.AmountMinor, h.Currency
	acc := h.AccountID
	switch h.Type {
	case TypeExpense, TypeIncome:
		if s <= 0 || h.CategoryID == nil || h.ToAccountID != nil || acc == 0 {
			return nil, fmt.Errorf("ledger: malformed %s header", h.Type)
		}
		if h.Type == TypeIncome {
			s = -s
		}
		return []Posting{
			{Leg: LegAccount, AccountID: &acc, AmountMinor: -s, Currency: cur},
			{Leg: LegCategory, CategoryID: h.CategoryID, AmountMinor: s, Currency: cur},
		}, nil
	case TypeTransfer:
		if s <= 0 || h.CategoryID != nil || h.ToAccountID == nil || h.ToAmountMinor == nil ||
			h.ToCurrency == nil || *h.ToAccountID == acc || *h.ToAmountMinor <= 0 || acc == 0 {
			return nil, fmt.Errorf("ledger: malformed transfer header")
		}
		t, tcur := *h.ToAmountMinor, *h.ToCurrency
		to := *h.ToAccountID
		out := []Posting{
			{Leg: LegAccount, AccountID: &acc, AmountMinor: -s, Currency: cur},
			{Leg: LegAccount, AccountID: &to, AmountMinor: t, Currency: tcur},
		}
		if tcur == cur {
			if t != s {
				return nil, fmt.Errorf("ledger: same-currency transfer with different amounts")
			}
			return out, nil
		}
		return append(out,
			Posting{Leg: LegTrading, AmountMinor: s, Currency: cur},
			Posting{Leg: LegTrading, AmountMinor: -t, Currency: tcur},
		), nil
	case TypeOpening, TypeAdjustment:
		if s == 0 || h.CategoryID != nil || h.ToAccountID != nil || acc == 0 {
			return nil, fmt.Errorf("ledger: malformed %s header", h.Type)
		}
		return []Posting{
			{Leg: LegAccount, AccountID: &acc, AmountMinor: s, Currency: cur},
			{Leg: LegEquity, AmountMinor: -s, Currency: cur},
		}, nil
	case TypeDebtOut, TypeDebtIn:
		if s <= 0 || h.CategoryID != nil || h.ToAccountID != nil || h.DebtID == nil || acc == 0 {
			return nil, fmt.Errorf("ledger: malformed %s header", h.Type)
		}
		if h.Type == TypeDebtIn {
			s = -s
		}
		return []Posting{
			{Leg: LegAccount, AccountID: &acc, AmountMinor: -s, Currency: cur},
			{Leg: LegDebt, DebtID: h.DebtID, AmountMinor: s, Currency: cur},
		}, nil
	case TypeDebtCharge:
		if s <= 0 || h.CategoryID == nil || h.ToAccountID != nil || h.DebtID == nil || acc != 0 ||
			(h.CategoryKind != TypeExpense && h.CategoryKind != TypeIncome) {
			return nil, fmt.Errorf("ledger: malformed debt_charge header")
		}
		if h.CategoryKind == TypeIncome {
			s = -s
		}
		return []Posting{
			{Leg: LegCategory, CategoryID: h.CategoryID, AmountMinor: s, Currency: cur},
			{Leg: LegDebt, DebtID: h.DebtID, AmountMinor: -s, Currency: cur},
		}, nil
	case TypeDebtOpening:
		if s <= 0 || h.CategoryID != nil || h.ToAccountID != nil || h.DebtID == nil || acc != 0 ||
			(h.DebtDirection != DebtLent && h.DebtDirection != DebtBorrowed) {
			return nil, fmt.Errorf("ledger: malformed debt_opening header")
		}
		if h.DebtDirection == DebtBorrowed {
			s = -s // a liability
		}
		return []Posting{
			{Leg: LegDebt, DebtID: h.DebtID, AmountMinor: s, Currency: cur},
			{Leg: LegEquity, AmountMinor: -s, Currency: cur},
		}, nil
	}
	return nil, fmt.Errorf("ledger: unknown transaction type %q", h.Type)
}

// externalDelta is a movement's effect on an external debt's balance: the
// debt leg as is for a 'lent' debt (a claim), negated for 'borrowed' (a
// liability). It matches check 6 of ledger_check_transaction.
func externalDelta(direction string, ps []Posting) (int64, error) {
	for _, p := range ps {
		if p.Leg == LegDebt {
			if direction == DebtBorrowed {
				return -p.AmountMinor, nil
			}
			return p.AmountMinor, nil
		}
	}
	return 0, fmt.Errorf("ledger: debt movement without a debt leg")
}

const insertPostingsSQL = `
INSERT INTO postings (household_id, transaction_id, leg, account_id, category_id, amount_minor, currency, debt_id)
SELECT $1, $2, u.leg, u.account_id, u.category_id, u.amount_minor, u.currency, u.debt_id
FROM unnest($3::text[], $4::bigint[], $5::bigint[], $6::bigint[], $7::text[], $8::bigint[])
  AS u(leg, account_id, category_id, amount_minor, currency, debt_id)`

// writePostings inserts the postings of one transaction in a single statement.
// Every write of postings goes through it (batchBalances relies on that).
func writePostings(ctx context.Context, tx *store.Tx, householdID, transactionID int64, ps []Posting) error {
	legs := make([]string, len(ps))
	accs := make([]*int64, len(ps))
	cats := make([]*int64, len(ps))
	amts := make([]int64, len(ps))
	curs := make([]string, len(ps))
	debts := make([]*int64, len(ps))
	for i, p := range ps {
		legs[i], accs[i], cats[i], amts[i], curs[i], debts[i] = p.Leg, p.AccountID, p.CategoryID, p.AmountMinor, p.Currency, p.DebtID
	}
	if _, err := tx.Raw.Exec(ctx, insertPostingsSQL, householdID, transactionID, legs, accs, cats, amts, curs, debts); err != nil {
		return err
	}
	b := batchBalancesOf(ctx)
	for _, p := range ps {
		b.move(p.AccountID, p.AmountMinor)
	}
	return nil
}

const deletePostingsSQL = `
DELETE FROM postings WHERE household_id = $1 AND transaction_id = ANY($2::bigint[])
RETURNING account_id, amount_minor`

// deletePostings deletes the postings of the transactions ids — every
// removal of postings goes through it (or the foreign key's cascade when the
// transaction itself goes, which remove avoids for this reason).
func deletePostings(ctx context.Context, tx *store.Tx, householdID int64, ids ...int64) error {
	rows, err := tx.Raw.Query(ctx, deletePostingsSQL, householdID, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	b := batchBalancesOf(ctx)
	for rows.Next() {
		var account *int64
		var amount int64
		if err := rows.Scan(&account, &amount); err != nil {
			return err
		}
		b.move(account, -amount)
	}
	return rows.Err()
}
