package ledger

import (
	"context"
	"errors"
	"math"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Account types.
var accountTypes = map[string]bool{"cash": true, "card": true, "deposit": true, "ewallet": true, "other": true}

const maxNameRunes = 60

// AccountCreate is a request to open an account.
type AccountCreate struct {
	Name                string
	Type                string
	Currency            string // "": the household's base currency
	OwnerMemberID       *int64 // nil: shared account
	CardLast4           *string
	OpeningBalanceMinor int64 // non-zero: an `opening` transaction is recorded
	AllowNegative       bool
}

// AccountPatch changes an account; type and currency never change.
type AccountPatch struct {
	Name          *string
	OwnerMemberID httpx.Optional[int64]
	CardLast4     httpx.Optional[string]
	SortOrder     *int64
	AllowNegative *bool
	Archived      *bool
}

func validLast4(s string) bool {
	if len(s) != 4 {
		return false
	}
	for i := range 4 {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func getAccount(ctx context.Context, tx *store.Tx, householdID, id int64) (Account, error) {
	a, err := tx.GetAccount(ctx, db.GetAccountParams{ID: id, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Account{}, access.ErrNotFound
	}
	if err != nil {
		return Account{}, err
	}
	out := []Account{accountFrom(a.ID, a.Name, a.Type, a.Currency, a.OwnerMemberID, a.CardLast4, a.SortOrder, a.AllowNegative, a.ArchivedAt, a.CreatedAt, a.BalanceMinor)}
	if err := fillReconciledUntil(ctx, tx, householdID, out); err != nil {
		return Account{}, err
	}
	return out[0], nil
}

// ListAccounts returns the accounts with their balances (from postings),
// ordered by sortOrder, then id. A child gets its own accounts only.
func (s *Service) ListAccounts(ctx context.Context, userID, householdID int64, includeArchived bool) ([]Account, error) {
	out := []Account{}
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ReadWallet)
		if err != nil {
			return err
		}
		rows, err := tx.ListAccounts(ctx, db.ListAccountsParams{HouseholdID: householdID, IncludeArchived: includeArchived})
		if err != nil {
			return err
		}
		for _, a := range rows {
			if m.IsChild() && (a.OwnerMemberID == nil || *a.OwnerMemberID != m.ID) {
				continue // RLS hides them too
			}
			out = append(out, accountFrom(a.ID, a.Name, a.Type, a.Currency, a.OwnerMemberID, a.CardLast4, a.SortOrder, a.AllowNegative, a.ArchivedAt, a.CreatedAt, a.BalanceMinor))
		}
		return fillReconciledUntil(ctx, tx, householdID, out)
	})
	return out, err
}

// GetAccount returns one account with its balance (for a child: one of its
// own, ErrNotFound otherwise).
func (s *Service) GetAccount(ctx context.Context, userID, householdID, id int64) (Account, error) {
	var out Account
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ReadWallet)
		if err != nil {
			return err
		}
		out, err = getAccount(ctx, tx, householdID, id)
		if err == nil && m.IsChild() && (out.OwnerMemberID == nil || *out.OwnerMemberID != m.ID) {
			out, err = Account{}, access.ErrNotFound
		}
		return err
	})
	return out, err
}

// CreateAccount opens an account; a non-zero opening balance is recorded as
// an `opening` transaction in the same database transaction.
func (s *Service) CreateAccount(ctx context.Context, userID, householdID int64, in AccountCreate) (Account, error) {
	var out Account
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageLedger)
		if err != nil {
			return err
		}
		out, err = s.CreateAccountTx(ctx, tx, m, in)
		return err
	})
	return out, err
}

// CreateAccountTx is CreateAccount inside the caller's transaction tx (a
// store.WithUser one) for the membership m, which must grant
// access.ManageLedger. 4-bosqich: a goal opens its savings account through
// it, so a failing goal rolls the account back too.
func (s *Service) CreateAccountTx(ctx context.Context, tx *store.Tx, m access.Membership, in AccountCreate) (Account, error) {
	if err := m.Require(access.ManageLedger); err != nil {
		return Account{}, err
	}
	householdID := m.HouseholdID
	var out Account
	err := func() error {
		f := access.Fields{}
		name, reason := CleanText(in.Name, maxNameRunes)
		if reason != "" {
			f.Set("name", reason)
		}
		if !accountTypes[in.Type] {
			f.Set("type", httpx.ReasonInvalid)
		}
		currency := in.Currency
		if currency == "" {
			currency = m.BaseCurrency
		} else if !validCurrency(currency) {
			f.Set("currency", httpx.ReasonInvalid)
		}
		if in.CardLast4 != nil {
			if !validLast4(*in.CardLast4) {
				f.Set("cardLast4", httpx.ReasonInvalid)
			} else if in.Type != "card" {
				f.Set("cardLast4", access.ReasonNotAllowed)
			}
		}
		if !inRange(in.OpeningBalanceMinor) {
			f.Set("openingBalanceMinor", access.ReasonOutOfRange)
		}
		if err := f.Err(); err != nil {
			return err
		}
		if in.OwnerMemberID != nil {
			if err := checkMember(ctx, tx, householdID, *in.OwnerMemberID, "ownerMemberId"); err != nil {
				return err
			}
		}
		if err := access.Reserve(ctx, tx, householdID, access.LimitAccounts); err != nil {
			return err
		}
		id, err := tx.CreateAccount(ctx, db.CreateAccountParams{
			HouseholdID: householdID, Name: name, Type: in.Type, Currency: currency,
			OwnerMemberID: in.OwnerMemberID, CardLast4: in.CardLast4, AllowNegative: in.AllowNegative,
		})
		if err != nil {
			return err
		}
		created, err := getAccount(ctx, tx, householdID, id)
		if err != nil {
			return err
		}
		if err := Audit(ctx, tx, householdID, m.ID, "account.create", id, nil, created); err != nil {
			return err
		}
		if in.OpeningBalanceMinor != 0 {
			meta := rowMeta{OccurredAt: s.now(), MemberID: ownerOr(in.OwnerMemberID, m.ID), Source: SourceApp}
			if _, _, err := s.recordOpening(ctx, tx, m, id, currency, in.OpeningBalanceMinor, meta); err != nil {
				return err
			}
		}
		out, err = getAccount(ctx, tx, householdID, id)
		return err
	}()
	return out, err
}

func ownerOr(owner *int64, fallback int64) int64 {
	if owner != nil {
		return *owner
	}
	return fallback
}

// UpdateAccount edits or archives an account.
func (s *Service) UpdateAccount(ctx context.Context, userID, householdID, id int64, p AccountPatch) (Account, error) {
	var out Account
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageLedger)
		if err != nil {
			return err
		}
		if _, err := tx.LockAccount(ctx, db.LockAccountParams{ID: id, HouseholdID: householdID}); errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		} else if err != nil {
			return err
		}
		before, err := getAccount(ctx, tx, householdID, id)
		if err != nil {
			return err
		}
		next := db.UpdateAccountParams{
			Name: before.Name, OwnerMemberID: before.OwnerMemberID, CardLast4: before.CardLast4,
			SortOrder: before.SortOrder, AllowNegative: before.AllowNegative, Archived: before.Archived, ID: id, HouseholdID: householdID,
		}
		f := access.Fields{}
		if p.Name != nil {
			name, reason := CleanText(*p.Name, maxNameRunes)
			if reason != "" {
				f.Set("name", reason)
			}
			next.Name = name
		}
		if p.CardLast4.Set {
			next.CardLast4 = p.CardLast4.Ptr()
			if next.CardLast4 != nil {
				if !validLast4(*next.CardLast4) {
					f.Set("cardLast4", httpx.ReasonInvalid)
				} else if before.Type != "card" {
					f.Set("cardLast4", access.ReasonNotAllowed)
				}
			}
		}
		if p.SortOrder != nil {
			if *p.SortOrder < math.MinInt32 || *p.SortOrder > math.MaxInt32 {
				f.Set("sortOrder", access.ReasonOutOfRange)
			} else {
				next.SortOrder = int32(*p.SortOrder)
			}
		}
		if p.Archived != nil {
			next.Archived = *p.Archived
		}
		if p.AllowNegative != nil {
			next.AllowNegative = *p.AllowNegative
		}
		if err := f.Err(); err != nil {
			return err
		}
		if p.OwnerMemberID.Set {
			next.OwnerMemberID = p.OwnerMemberID.Ptr()
			if next.OwnerMemberID != nil && (before.OwnerMemberID == nil || *before.OwnerMemberID != *next.OwnerMemberID) {
				if err := checkMember(ctx, tx, householdID, *next.OwnerMemberID, "ownerMemberId"); err != nil {
					return err
				}
			}
		}
		if _, err := tx.UpdateAccount(ctx, next); err != nil {
			return err
		}
		if out, err = getAccount(ctx, tx, householdID, id); err != nil {
			return err
		}
		return Audit(ctx, tx, householdID, m.ID, "account.update", id, before, out)
	})
	return out, err
}

// AdjustAccount sets the balance to actual by recording the difference as an
// `adjustment` transaction. No difference: no transaction (nil).
func (s *Service) AdjustAccount(ctx context.Context, userID, householdID, id, actual int64, note string) (Account, *Transaction, error) {
	return s.AdjustAccountWith(ctx, userID, householdID, id, actual, note, AdjustOptions{})
}

// AdjustOptions is how AdjustAccountWith records an adjustment.
type AdjustOptions struct {
	// Source of the adjustment (SourceApp when empty).
	Source string
	// Expected, when set, is the balance the user saw when deciding: once the
	// balance has moved since, nothing is written (*access.BalanceChangedError
	// with the balance now: ErrConflict, "balance_changed") — the bot's
	// "tenglashtirish" after a bank's balance list and the API's
	// expectedBalanceMinor must not swallow a transaction recorded in
	// between. It is compared under the account's balance lock, in the
	// transaction that writes the adjustment.
	Expected *int64
}

// ReasonBalanceChanged is AdjustOptions.Expected's conflict.
const ReasonBalanceChanged = access.ReasonBalanceChanged

// AdjustAccountWith is AdjustAccount with its source and an optional check
// of the balance the user saw.
func (s *Service) AdjustAccountWith(ctx context.Context, userID, householdID, id, actual int64, note string, o AdjustOptions) (Account, *Transaction, error) {
	source := o.Source
	if source == "" {
		source = SourceApp
	}
	var (
		out Account
		txn *Transaction
	)
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageLedger)
		if err != nil {
			return err
		}
		f := access.Fields{}
		if actual < -MaxBalanceMinor || actual > MaxBalanceMinor {
			f.Set("actualBalanceMinor", access.ReasonOutOfRange)
		}
		clean, reason := cleanNote(note)
		if reason != "" {
			f.Set("note", reason)
		}
		if err := f.Err(); err != nil {
			return err
		}
		// Every write that changes this account's postings (create, update,
		// delete) takes the same balance lock, so the balance read below
		// stays current until commit. The row lock keeps archiving out.
		if err := lockAccounts(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.LockAccount(ctx, db.LockAccountParams{ID: id, HouseholdID: householdID}); errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		} else if err != nil {
			return err
		}
		acc, err := getAccount(ctx, tx, householdID, id)
		if err != nil {
			return err
		}
		if acc.Archived {
			return access.Archived("accountId")
		}
		if o.Expected != nil && *o.Expected != acc.BalanceMinor {
			return &access.BalanceChangedError{BalanceMinor: acc.BalanceMinor}
		}
		diff := actual - acc.BalanceMinor // both within ±MaxBalanceMinor: no overflow
		if diff == 0 {
			out = acc
			return nil
		}
		if !inRange(diff) {
			return access.Invalid("actualBalanceMinor", access.ReasonOutOfRange)
		}
		h := header{Type: TypeAdjustment, AmountMinor: diff, Currency: acc.Currency, AccountID: id}
		row, _, err := s.record(ctx, tx, m, h, rowMeta{OccurredAt: s.now(), MemberID: ownerOr(acc.OwnerMemberID, m.ID), Note: clean, Source: source})
		if err != nil {
			return err
		}
		t, err := presentOne(ctx, tx, m, row)
		if err != nil {
			return err
		}
		txn = &t
		out, err = getAccount(ctx, tx, householdID, id)
		return err
	})
	if err != nil {
		return Account{}, nil, err
	}
	return out, txn, nil
}
