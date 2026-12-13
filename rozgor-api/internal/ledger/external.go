package ledger

import (
	"context"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// Entry points for packages that record into a household's ledger inside
// their own database transaction (5-bosqich: a circle pot entry or a gift
// "also recorded" in the household). The ledger stays the only writer of
// transactions and postings; these run every check CreateTransaction runs.

// CreateTransactionTx is CreateTransaction inside an open user transaction
// for the membership m (the caller's, already checked for
// access.WriteTransactions). Without a ClientID it always records.
func (s *Service) CreateTransactionTx(ctx context.Context, tx *store.Tx, m access.Membership, in NewTransaction) (Transaction, error) {
	if err := m.Require(access.WriteTransactions); err != nil {
		return Transaction{}, err
	}
	row, _, err := s.create(ctx, tx, m, in)
	if err != nil {
		return Transaction{}, err
	}
	return transactionFrom(row), nil
}

// RecordTransactionTx is CreateTransactionTx for a write that goes with
// other rows of its own (the shopping list's items): created is false when
// the caller already used in.ClientID — nothing was written, the stored
// transaction is returned (with access.ErrConflict when it is not the same
// request), and the caller leaves its own rows alone. The transaction is
// presented as CreateTransaction presents it.
func (s *Service) RecordTransactionTx(ctx context.Context, tx *store.Tx, m access.Membership, in NewTransaction) (Transaction, bool, error) {
	if err := m.Require(access.WriteTransactions); err != nil {
		return Transaction{}, false, err
	}
	row, created, err := s.create(ctx, tx, m, in)
	if err != nil {
		return Transaction{}, false, err
	}
	t, err := presentOne(ctx, tx, m, row)
	if err == nil {
		err = markReceiptItems(ctx, tx, m.HouseholdID, &t)
	}
	return t, created, err
}

// PriorTransactionTx is the transaction the caller already recorded with
// in.ClientID (found), presented; err is access.ErrConflict when it is not
// what in would record (CreateTransaction's rule), and found is false when
// the key is unused or empty. Nothing is written.
func (s *Service) PriorTransactionTx(ctx context.Context, tx *store.Tx, m access.Membership, in NewTransaction) (Transaction, bool, error) {
	_, row, found, verdict := priorRequest(ctx, tx, m, in)
	if !found {
		return Transaction{}, false, verdict
	}
	t, err := presentOne(ctx, tx, m, row)
	if err == nil {
		err = markReceiptItems(ctx, tx, m.HouseholdID, &t)
	}
	if err != nil {
		return Transaction{}, false, err
	}
	return t, true, verdict
}

// NewCounterpartyTx creates a counterparty for m inside an open user
// transaction (limit and audit included). Validation fields are named
// prefix+field (e.g. "counterparty.name").
func NewCounterpartyTx(ctx context.Context, tx *store.Tx, m access.Membership, in CounterpartyInput, prefix string) (Counterparty, error) {
	if err := m.Require(access.WriteTransactions); err != nil {
		return Counterparty{}, err
	}
	c, err := newCounterparty(ctx, tx, m, in, prefix)
	if err != nil {
		return Counterparty{}, err
	}
	return counterpartyFrom(c), nil
}

// PrefixFields renames the fields of a validation or archived error (e.g.
// accountId → record.accountId); other errors pass through.
func PrefixFields(err error, prefix string) error { return prefixFields(err, prefix) }
