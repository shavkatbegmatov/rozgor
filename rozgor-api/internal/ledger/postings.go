package ledger

import (
	"context"
	"fmt"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// header is the part of a transaction row that determines its postings.
type header struct {
	Type          string
	AmountMinor   int64
	Currency      string
	AccountID     int64
	ToAccountID   *int64
	ToAmountMinor *int64
	ToCurrency    *string
	CategoryID    *int64
}

// postingsFor applies the sign table of migrations/0002_ledger.sql:
//
//	expense     account −S,  category +S
//	income      account +S,  category −S
//	transfer    account −S,  destination +T  (different currencies: trading +S [S], trading −T [T])
//	opening /   account +S (S signed),  equity −S
//	adjustment
//
// The result sums to zero per currency. An inconsistent header is a bug in
// the caller and returns an error rather than unbalanced postings.
func postingsFor(h header) ([]Posting, error) {
	s, cur := h.AmountMinor, h.Currency
	acc := h.AccountID
	switch h.Type {
	case TypeExpense, TypeIncome:
		if s <= 0 || h.CategoryID == nil || h.ToAccountID != nil {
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
			h.ToCurrency == nil || *h.ToAccountID == acc || *h.ToAmountMinor <= 0 {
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
		if s == 0 || h.CategoryID != nil || h.ToAccountID != nil {
			return nil, fmt.Errorf("ledger: malformed %s header", h.Type)
		}
		return []Posting{
			{Leg: LegAccount, AccountID: &acc, AmountMinor: s, Currency: cur},
			{Leg: LegEquity, AmountMinor: -s, Currency: cur},
		}, nil
	}
	return nil, fmt.Errorf("ledger: unknown transaction type %q", h.Type)
}

const insertPostingsSQL = `
INSERT INTO postings (household_id, transaction_id, leg, account_id, category_id, amount_minor, currency)
SELECT $1, $2, u.leg, u.account_id, u.category_id, u.amount_minor, u.currency
FROM unnest($3::text[], $4::bigint[], $5::bigint[], $6::bigint[], $7::text[])
  AS u(leg, account_id, category_id, amount_minor, currency)`

// writePostings inserts the postings of one transaction in a single statement.
func writePostings(ctx context.Context, tx *store.Tx, householdID, transactionID int64, ps []Posting) error {
	legs := make([]string, len(ps))
	accs := make([]*int64, len(ps))
	cats := make([]*int64, len(ps))
	amts := make([]int64, len(ps))
	curs := make([]string, len(ps))
	for i, p := range ps {
		legs[i], accs[i], cats[i], amts[i], curs[i] = p.Leg, p.AccountID, p.CategoryID, p.AmountMinor, p.Currency
	}
	_, err := tx.Raw.Exec(ctx, insertPostingsSQL, householdID, transactionID, legs, accs, cats, amts, curs)
	return err
}
