package ledger

import (
	"context"
	"encoding/hex"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Validation reasons specific to transactions.
const (
	ReasonInFuture     = "in_future"
	ReasonKindMismatch = "kind_mismatch"
	ReasonSameAccount  = "same_account"
	ReasonInactive     = "inactive"
)

// NewTransaction is a request to record an expense, income or transfer.
// Opening and adjustment transactions are created through the account
// operations (CreateAccount, AdjustAccount), never here.
type NewTransaction struct {
	Type          string // TypeExpense, TypeIncome or TypeTransfer
	AmountMinor   int64  // > 0
	AccountID     int64  // transfer: source
	CategoryID    int64  // expense/income: a category of the same kind
	ToAccountID   int64  // transfer: destination
	ToAmountMinor *int64 // transfer: required when the currencies differ
	OccurredAt    *time.Time
	MemberID      *int64 // nil: the caller's member
	Note          string
	ClientID      string // optional UUID; a repeated key returns the existing transaction
	Source        string // SourceApp (default) or SourceBot
}

// TransactionPatch changes fields of an existing transaction; nil = unchanged.
// The type never changes. Opening and adjustment accept only AmountMinor
// (signed), OccurredAt and Note.
type TransactionPatch struct {
	AmountMinor   *int64
	AccountID     *int64
	CategoryID    *int64
	ToAccountID   *int64
	ToAmountMinor *int64
	OccurredAt    *time.Time
	MemberID      *int64
	Note          *string
}

// Empty reports whether the patch changes nothing.
func (p TransactionPatch) Empty() bool {
	return p.AmountMinor == nil && p.AccountID == nil && p.CategoryID == nil && p.ToAccountID == nil &&
		p.ToAmountMinor == nil && p.OccurredAt == nil && p.MemberID == nil && p.Note == nil
}

// snapshot is the audit form of a transaction: header plus postings.
type snapshot struct {
	Transaction Transaction `json:"transaction"`
	Postings    []Posting   `json:"postings"`
}

// ── Reference resolution (inside the caller's household) ───────────────────

func accountRef(ctx context.Context, tx *store.Tx, householdID, id int64) (db.GetAccountRefRow, error) {
	a, err := tx.GetAccountRef(ctx, db.GetAccountRefParams{ID: id, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return a, access.ErrNotFound
	}
	return a, err
}

func categoryRef(ctx context.Context, tx *store.Tx, householdID, id int64) (db.Category, error) {
	c, err := tx.GetCategory(ctx, db.GetCategoryParams{ID: id, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return c, access.ErrNotFound
	}
	return c, err
}

// checkMember requires id to be an active member of the household: another
// household's (or unknown) id is ErrNotFound, a member who left is 422.
func checkMember(ctx context.Context, tx *store.Tx, householdID, id int64, field string) error {
	m, err := tx.GetHouseholdMember(ctx, db.GetHouseholdMemberParams{ID: id, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return access.ErrNotFound
	}
	if err != nil {
		return err
	}
	if m.LeftAt != nil {
		return access.Invalid(field, ReasonInactive)
	}
	return nil
}

// parseUUID accepts the canonical 8-4-4-4-12 hex form.
func parseUUID(s string) (pgtype.UUID, bool) {
	var u pgtype.UUID
	if len(s) != 36 || s[8] != '-' || s[13] != '-' || s[18] != '-' || s[23] != '-' {
		return u, false
	}
	h := s[0:8] + s[9:13] + s[14:18] + s[19:23] + s[24:36]
	if _, err := hex.Decode(u.Bytes[:], []byte(h)); err != nil {
		return u, false
	}
	u.Valid = true
	return u, true
}

// ── Writing ─────────────────────────────────────────────────────────────────

// record inserts a header and its postings and writes the audit row. created
// is false when the author already used clientID (nothing is written then;
// the stored row is returned).
func (s *Service) record(ctx context.Context, tx *store.Tx, m access.Membership, h header,
	occurredAt time.Time, memberID int64, note, source string, clientID pgtype.UUID,
) (db.Transaction, bool, error) {
	ps, err := postingsFor(h)
	if err != nil {
		return db.Transaction{}, false, err
	}
	row, err := tx.InsertTransaction(ctx, db.InsertTransactionParams{
		HouseholdID: m.HouseholdID, Type: h.Type, OccurredAt: occurredAt, AmountMinor: h.AmountMinor,
		Currency: h.Currency, AccountID: h.AccountID, ToAccountID: h.ToAccountID,
		ToAmountMinor: h.ToAmountMinor, ToCurrency: h.ToCurrency, CategoryID: h.CategoryID,
		MemberID: memberID, Note: note, Source: source, ClientID: clientID, CreatedBy: m.ID,
	})
	if errors.Is(err, pgx.ErrNoRows) && clientID.Valid {
		// Same clientId committed concurrently by the same author: return that one.
		row, err = tx.GetTransactionByClientID(ctx, db.GetTransactionByClientIDParams{HouseholdID: m.HouseholdID, CreatedBy: m.ID, ClientID: clientID})
		return row, false, err
	}
	if err != nil {
		return row, false, err
	}
	if err := writePostings(ctx, tx, m.HouseholdID, row.ID, ps); err != nil {
		return row, false, err
	}
	err = Audit(ctx, tx, m.HouseholdID, m.ID, "transaction.create", row.ID, nil, snapshot{transactionFrom(row), ps})
	return row, true, err
}

// sameRequest reports whether a stored transaction is what in would create:
// the same type, amount, account, category, destination account and
// destination amount. Occurrence time, member, note and source may differ
// (the stored row may have been corrected since).
func sameRequest(in NewTransaction, t db.Transaction) bool {
	deref := func(p *int64) int64 {
		if p == nil {
			return 0
		}
		return *p
	}
	if in.Type != t.Type || in.AmountMinor != t.AmountMinor || in.AccountID != t.AccountID ||
		in.CategoryID != deref(t.CategoryID) || in.ToAccountID != deref(t.ToAccountID) {
		return false
	}
	if in.ToAmountMinor != nil {
		return t.ToAmountMinor != nil && *in.ToAmountMinor == *t.ToAmountMinor
	}
	// No destination amount: a non-transfer, or a same-currency transfer
	// (whose destination amount is the amount).
	return t.ToAmountMinor == nil || (t.ToCurrency != nil && *t.ToCurrency == t.Currency)
}

// CreateTransaction records an expense, income or transfer for userID in
// householdID.
//
// ClientID is an idempotency key, unique per author. When the caller already
// used it, nothing is written: created is false and the stored transaction is
// returned if it matches in (sameRequest), otherwise the error is
// access.ErrConflict — and out is still the stored transaction, so the bot can
// describe what the key recorded.
func (s *Service) CreateTransaction(ctx context.Context, userID, householdID int64, in NewTransaction) (out Transaction, created bool, err error) {
	err = s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteTransactions)
		if err != nil {
			return err
		}
		var clientID pgtype.UUID
		if in.ClientID != "" {
			var ok bool
			if clientID, ok = parseUUID(in.ClientID); !ok {
				return access.Invalid("clientId", httpx.ReasonInvalid)
			}
			row, err := tx.GetTransactionByClientID(ctx, db.GetTransactionByClientIDParams{HouseholdID: householdID, CreatedBy: m.ID, ClientID: clientID})
			if err == nil {
				out = transactionFrom(row)
				if !sameRequest(in, row) {
					return access.ErrConflict
				}
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}

		f := access.Fields{}
		switch in.Type {
		case TypeExpense, TypeIncome:
			if in.CategoryID <= 0 {
				f.Set("categoryId", httpx.ReasonRequired)
			}
			if in.ToAccountID != 0 {
				f.Set("toAccountId", access.ReasonNotAllowed)
			}
			if in.ToAmountMinor != nil {
				f.Set("toAmountMinor", access.ReasonNotAllowed)
			}
		case TypeTransfer:
			switch {
			case in.ToAccountID <= 0:
				f.Set("toAccountId", httpx.ReasonRequired)
			case in.ToAccountID == in.AccountID:
				f.Set("toAccountId", ReasonSameAccount)
			}
			if in.CategoryID != 0 {
				f.Set("categoryId", access.ReasonNotAllowed)
			}
			if in.ToAmountMinor != nil {
				checkPositive(f, "toAmountMinor", *in.ToAmountMinor)
			}
		default:
			f.Set("type", httpx.ReasonInvalid)
		}
		checkPositive(f, "amountMinor", in.AmountMinor)
		if in.AccountID <= 0 {
			f.Set("accountId", httpx.ReasonRequired)
		}
		occurredAt := s.now()
		if in.OccurredAt != nil {
			occurredAt = *in.OccurredAt
			if occurredAt.After(s.now().Add(MaxFuture)) {
				f.Set("occurredAt", ReasonInFuture)
			}
		}
		note, reason := cleanNote(in.Note)
		if reason != "" {
			f.Set("note", reason)
		}
		source := in.Source
		if source == "" {
			source = SourceApp
		}
		if source != SourceApp && source != SourceBot {
			f.Set("source", httpx.ReasonInvalid)
		}
		if err := f.Err(); err != nil {
			return err
		}

		// References: unknown or foreign ids are 404 before any other rule.
		acc, err := accountRef(ctx, tx, householdID, in.AccountID)
		if err != nil {
			return err
		}
		var cat db.Category
		var toAcc db.GetAccountRefRow
		if in.Type == TypeTransfer {
			if toAcc, err = accountRef(ctx, tx, householdID, in.ToAccountID); err != nil {
				return err
			}
		} else if cat, err = categoryRef(ctx, tx, householdID, in.CategoryID); err != nil {
			return err
		}
		memberID := m.ID
		if in.MemberID != nil {
			if err := checkMember(ctx, tx, householdID, *in.MemberID, "memberId"); err != nil {
				return err
			}
			memberID = *in.MemberID
		}
		if acc.ArchivedAt != nil || toAcc.ArchivedAt != nil || cat.ArchivedAt != nil {
			return access.ErrArchived
		}

		h := header{Type: in.Type, AmountMinor: in.AmountMinor, Currency: acc.Currency, AccountID: acc.ID}
		if in.Type == TypeTransfer {
			to, amt, cur, err := transferLeg(acc.Currency, toAcc, in.AmountMinor, in.ToAmountMinor, nil)
			if err != nil {
				return err
			}
			h.ToAccountID, h.ToAmountMinor, h.ToCurrency = &to, &amt, &cur
		} else {
			if cat.Kind != in.Type {
				return access.Invalid("categoryId", ReasonKindMismatch)
			}
			h.CategoryID = &cat.ID
		}
		accounts := headerAccounts(h)
		if err := lockAccounts(ctx, tx, accounts...); err != nil {
			return err
		}
		row, isNew, err := s.record(ctx, tx, m, h, occurredAt, memberID, note, source, clientID)
		if err != nil {
			return err
		}
		out, created = transactionFrom(row), isNew
		if !isNew {
			// The same author committed this key concurrently.
			if !sameRequest(in, row) {
				return access.ErrConflict
			}
			return nil
		}
		return checkBalances(ctx, tx, householdID, "amountMinor", accounts...)
	})
	switch {
	case errors.Is(err, access.ErrConflict) && out.ID != 0:
		return out, false, err
	case err != nil:
		return Transaction{}, false, err
	}
	return out, created, nil
}

func checkPositive(f access.Fields, field string, v int64) {
	switch {
	case v <= 0:
		f.Set(field, httpx.ReasonInvalid)
	case v > MaxAmountMinor:
		f.Set(field, access.ReasonOutOfRange)
	}
}

// transferLeg decides the destination amount. Same currency: it equals
// amount (a different toAmount is invalid). Different currencies: toAmount is
// required, except on update when the destination currency is unchanged and
// the previous destination amount (keep, in that currency) can stay.
func transferLeg(fromCurrency string, to db.GetAccountRefRow, amount int64, toAmount, keep *int64) (int64, int64, string, error) {
	if to.Currency == fromCurrency {
		if toAmount != nil && *toAmount != amount {
			return 0, 0, "", access.Invalid("toAmountMinor", httpx.ReasonInvalid)
		}
		return to.ID, amount, to.Currency, nil
	}
	switch {
	case toAmount != nil:
		return to.ID, *toAmount, to.Currency, nil
	case keep != nil:
		return to.ID, *keep, to.Currency, nil
	}
	return 0, 0, "", access.ErrCurrencyMismatch
}

// GetTransaction returns one transaction.
func (s *Service) GetTransaction(ctx context.Context, userID, householdID, id int64) (Transaction, error) {
	var out Transaction
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, access.ReadLedger); err != nil {
			return err
		}
		row, err := tx.GetTransaction(ctx, db.GetTransactionParams{ID: id, HouseholdID: householdID})
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		out = transactionFrom(row)
		return err
	})
	return out, err
}

func loadSnapshot(ctx context.Context, tx *store.Tx, row db.Transaction) (snapshot, error) {
	ps, err := tx.ListPostings(ctx, db.ListPostingsParams{TransactionID: row.ID, HouseholdID: row.HouseholdID})
	if err != nil {
		return snapshot{}, err
	}
	out := snapshot{Transaction: transactionFrom(row), Postings: make([]Posting, 0, len(ps))}
	for _, p := range ps {
		out.Postings = append(out.Postings, postingFrom(p))
	}
	return out, nil
}

// lockForChange loads and row-locks a transaction the caller is about to
// edit or delete. Opening and adjustment transactions belong to account
// management: without that permission they are ErrForbidden. The check runs
// before the row lock, which row-level security would hide from a proxy.
func lockForChange(ctx context.Context, tx *store.Tx, m access.Membership, id int64) (db.Transaction, error) {
	cur, err := tx.GetTransaction(ctx, db.GetTransactionParams{ID: id, HouseholdID: m.HouseholdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return cur, access.ErrNotFound
	}
	if err != nil {
		return cur, err
	}
	if cur.Type == TypeOpening || cur.Type == TypeAdjustment {
		if err := m.Require(access.ManageLedger); err != nil {
			return cur, err
		}
	}
	old, err := tx.LockTransaction(ctx, db.LockTransactionParams{ID: id, HouseholdID: m.HouseholdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return old, access.ErrNotFound // deleted meanwhile
	}
	return old, err
}

// UpdateTransaction changes a transaction: the header is updated and its
// postings are replaced in the same database transaction. New references
// follow the creation rules (archived, kind, membership); references that do
// not change are not re-checked, so an old transaction on an archived account
// can still be corrected. Moving a side of the transaction to an account in
// another currency requires the amount of that side in the same patch
// (ErrCurrencyMismatch otherwise): a number is never reinterpreted in a new
// currency.
func (s *Service) UpdateTransaction(ctx context.Context, userID, householdID, id int64, p TransactionPatch) (Transaction, error) {
	var out Transaction
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteTransactions)
		if err != nil {
			return err
		}
		old, err := lockForChange(ctx, tx, m, id)
		if err != nil {
			return err
		}

		f := access.Fields{}
		signed := old.Type == TypeOpening || old.Type == TypeAdjustment
		switch old.Type {
		case TypeExpense, TypeIncome:
			if p.ToAccountID != nil {
				f.Set("toAccountId", access.ReasonNotAllowed)
			}
			if p.ToAmountMinor != nil {
				f.Set("toAmountMinor", access.ReasonNotAllowed)
			}
		case TypeTransfer:
			if p.CategoryID != nil {
				f.Set("categoryId", access.ReasonNotAllowed)
			}
		default: // opening, adjustment
			for field, set := range map[string]bool{
				"accountId": p.AccountID != nil, "categoryId": p.CategoryID != nil,
				"toAccountId": p.ToAccountID != nil, "toAmountMinor": p.ToAmountMinor != nil,
				"memberId": p.MemberID != nil,
			} {
				if set {
					f.Set(field, access.ReasonNotAllowed)
				}
			}
		}
		amount := old.AmountMinor
		if p.AmountMinor != nil {
			amount = *p.AmountMinor
			if signed {
				if amount == 0 {
					f.Set("amountMinor", httpx.ReasonInvalid)
				} else if !inRange(amount) {
					f.Set("amountMinor", access.ReasonOutOfRange)
				}
			} else {
				checkPositive(f, "amountMinor", amount)
			}
		}
		if p.ToAmountMinor != nil {
			checkPositive(f, "toAmountMinor", *p.ToAmountMinor)
		}
		occurredAt := old.OccurredAt
		if p.OccurredAt != nil {
			occurredAt = *p.OccurredAt
			if occurredAt.After(s.now().Add(MaxFuture)) {
				f.Set("occurredAt", ReasonInFuture)
			}
		}
		note := old.Note
		if p.Note != nil {
			var reason string
			if note, reason = cleanNote(*p.Note); reason != "" {
				f.Set("note", reason)
			}
		}
		accountID := old.AccountID
		if p.AccountID != nil {
			accountID = *p.AccountID
		}
		if err := f.Err(); err != nil {
			return err
		}

		acc, err := accountRef(ctx, tx, householdID, accountID)
		if err != nil {
			return err
		}
		if acc.Currency != old.Currency && p.AmountMinor == nil {
			return access.ErrCurrencyMismatch // the old amount is in the old currency
		}
		archived := accountID != old.AccountID && acc.ArchivedAt != nil
		h := header{Type: old.Type, AmountMinor: amount, Currency: acc.Currency, AccountID: acc.ID}
		switch old.Type {
		case TypeExpense, TypeIncome:
			catID := *old.CategoryID
			if p.CategoryID != nil && *p.CategoryID != catID {
				cat, err := categoryRef(ctx, tx, householdID, *p.CategoryID)
				if err != nil {
					return err
				}
				if cat.Kind != old.Type {
					return access.Invalid("categoryId", ReasonKindMismatch)
				}
				archived = archived || cat.ArchivedAt != nil
				catID = cat.ID
			}
			h.CategoryID = &catID
		case TypeTransfer:
			toID := *old.ToAccountID
			if p.ToAccountID != nil {
				toID = *p.ToAccountID
			}
			toAcc, err := accountRef(ctx, tx, householdID, toID)
			if err != nil {
				return err
			}
			if toID == acc.ID {
				return access.Invalid("toAccountId", ReasonSameAccount)
			}
			archived = archived || (toID != *old.ToAccountID && toAcc.ArchivedAt != nil)
			// The old destination amount may stay only in its own currency;
			// otherwise a cross-currency result needs toAmountMinor.
			var keep *int64
			if toAcc.Currency == *old.ToCurrency {
				keep = old.ToAmountMinor
			}
			to, amt, cur, err := transferLeg(acc.Currency, toAcc, amount, p.ToAmountMinor, keep)
			if err != nil {
				return err
			}
			h.ToAccountID, h.ToAmountMinor, h.ToCurrency = &to, &amt, &cur
		}
		memberID := old.MemberID
		if p.MemberID != nil && *p.MemberID != old.MemberID {
			if err := checkMember(ctx, tx, householdID, *p.MemberID, "memberId"); err != nil {
				return err
			}
			memberID = *p.MemberID
		}
		if archived {
			return access.ErrArchived
		}

		// Every account whose balance changes: the old and the new postings'.
		accounts := append(headerAccounts(h), old.AccountID)
		if old.ToAccountID != nil {
			accounts = append(accounts, *old.ToAccountID)
		}
		if err := lockAccounts(ctx, tx, accounts...); err != nil {
			return err
		}
		before, err := loadSnapshot(ctx, tx, old)
		if err != nil {
			return err
		}
		ps, err := postingsFor(h)
		if err != nil {
			return err
		}
		row, err := tx.UpdateTransactionHeader(ctx, db.UpdateTransactionHeaderParams{
			OccurredAt: occurredAt, AmountMinor: h.AmountMinor, Currency: h.Currency, AccountID: h.AccountID,
			ToAccountID: h.ToAccountID, ToAmountMinor: h.ToAmountMinor, ToCurrency: h.ToCurrency,
			CategoryID: h.CategoryID, MemberID: memberID, Note: note, ID: id, HouseholdID: householdID,
		})
		if err != nil {
			return err
		}
		if err := tx.DeletePostings(ctx, db.DeletePostingsParams{TransactionID: id, HouseholdID: householdID}); err != nil {
			return err
		}
		if err := writePostings(ctx, tx, householdID, id, ps); err != nil {
			return err
		}
		if err := checkBalances(ctx, tx, householdID, "amountMinor", accounts...); err != nil {
			return err
		}
		out = transactionFrom(row)
		return Audit(ctx, tx, householdID, m.ID, "transaction.update", id, before, snapshot{out, ps})
	})
	return out, err
}

// DeleteTransaction writes the full snapshot to audit_log and deletes the
// transaction with its postings.
func (s *Service) DeleteTransaction(ctx context.Context, userID, householdID, id int64) error {
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteTransactions)
		if err != nil {
			return err
		}
		old, err := lockForChange(ctx, tx, m, id)
		if err != nil {
			return err
		}
		accounts := []int64{old.AccountID}
		if old.ToAccountID != nil {
			accounts = append(accounts, *old.ToAccountID)
		}
		if err := lockAccounts(ctx, tx, accounts...); err != nil {
			return err
		}
		before, err := loadSnapshot(ctx, tx, old)
		if err != nil {
			return err
		}
		if err := Audit(ctx, tx, householdID, m.ID, "transaction.delete", id, before, nil); err != nil {
			return err
		}
		if err := tx.DeletePostings(ctx, db.DeletePostingsParams{TransactionID: id, HouseholdID: householdID}); err != nil {
			return err
		}
		n, err := tx.DeleteTransaction(ctx, db.DeleteTransactionParams{ID: id, HouseholdID: householdID})
		if err == nil && n != 1 {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		return checkBalances(ctx, tx, householdID, "transactionId", accounts...)
	})
}
