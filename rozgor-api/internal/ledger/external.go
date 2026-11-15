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
