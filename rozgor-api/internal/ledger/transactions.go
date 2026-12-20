package ledger

import (
	"context"
	"encoding/hex"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/smartentry"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Validation reasons specific to transactions.
const (
	ReasonInFuture      = "in_future"
	ReasonKindMismatch  = "kind_mismatch"
	ReasonSameAccount   = "same_account"
	ReasonInactive      = "inactive"
	ReasonOwnerRequired = "owner_required" // internalDebt: an account without an owner
	ReasonSameOwner     = "same_owner"     // internalDebt: both sides are the same member
	// ReasonFeeCurrency: a transfer with a fee cannot move to a source account
	// in another currency (the fee is in the old one); delete the fee first.
	ReasonFeeCurrency = "fee_currency"
)

// NewTransaction is a request to record an expense, income, transfer or a
// movement of an external debt (debt_opening included). Opening and adjustment transactions are
// created through the account operations (CreateAccount, AdjustAccount),
// never here; an opening also by a batch create (ApplyBatch, AmountMinor
// signed).
type NewTransaction struct {
	Type              string // TypeExpense, TypeIncome, TypeTransfer, TypeDebtOut, TypeDebtIn, TypeDebtCharge, TypeDebtOpening
	AmountMinor       int64  // > 0
	AccountID         int64  // transfer: source; debt_charge, debt_opening: none (0)
	CategoryID        int64  // expense/income: a category of the same kind; debt_charge: any kind
	ToAccountID       int64  // transfer: destination
	ToAmountMinor     *int64 // transfer: required when the currencies differ
	DebtID            int64  // debt_out, debt_in, debt_charge, debt_opening: an open external debt
	InternalDebt      string // transfer: InternalLend or InternalRepay; expense: InternalLend
	FeeMinor          int64  // transfer: a fee recorded as a linked expense (category "fees")
	CashbackMinor     int64  // expense: cashback bonus recorded as a linked income (category "cashback")
	CashbackAccountID int64  // expense: optional destination account for cashback (0 = AccountID)
	Purpose           string // transfer: household | allowance | gift | other
	OccurredAt        *time.Time
	MemberID          *int64 // nil: the caller's member
	Note              string
	ClientID          string // optional UUID; a repeated key returns the existing transaction
	Source            string // SourceApp (default) or SourceBot
	// UtilityServiceID links an expense to a utility service (3-bosqich).
	// Zero: no link, unless the recurring rule paid has a service (then that one).
	UtilityServiceID int64
	// RecurringRuleID records the payment of a recurring rule's current due
	// date (expense or income, the rule's kind); the rule moves on to the next
	// period in the same database transaction. When that due date already has
	// a payment, it is returned (created false) and nothing is written.
	RecurringRuleID int64
	// RecurringDueOn (optional): the due date the user is paying, as shown in
	// a reminder or on screen. When the rule has already moved past it, the
	// payment recorded for it is returned, or ErrConflict when there is none
	// (the date was skipped or the rule was edited).
	RecurringDueOn *time.Time
	// UtilityPeriod (with UtilityServiceID only): the month whose bill this
	// pays (any day of it; stored as the first). Default: the month of the
	// due date paid when the service comes from a recurring rule, else the
	// month of OccurredAt in the household's time zone.
	UtilityPeriod *time.Time
	// UtilityOnce (the bot's bill answer): record only when the service has
	// no payment for that month yet. Otherwise nothing is written and the
	// error is ErrAlreadyPaid with that payment returned. The check runs under
	// a per-service lock, so of two members answering the same reminder only
	// one records it. A deliberate extra payment simply leaves it unset.
	UtilityOnce bool
	// ReceiptRef (6-bosqich, expense only): the fiscal receipt the expense is
	// recorded from (ValidReceiptRef). A receipt is recorded once per
	// household: a second time is access.ErrDuplicateReceipt.
	ReceiptRef string
	// ReceiptItems (with ReceiptRef only): the receipt's lines the user saw
	// (FetchReceipt), stored in receipt_items with the transaction. Not money:
	// their sum need not equal AmountMinor. At most smartentry.MaxReceiptItems.
	ReceiptItems []ReceiptItemInput
	// RememberPhrase (6-bosqich, expense or income): the phrase (e.g. a bank
	// message's merchant) is learned for the transaction's category, so the
	// bot and smart entry suggest it next time. Ignored for a child and for a
	// secret expense.
	RememberPhrase string
	// noConfirm (pocket money, PayPocketMoney only): the transfer into a
	// child's wallet is recorded without a confirmation request — the child
	// gets a "pocket money arrived" notice instead.
	noConfirm bool
	// SecretUntil (expense only; secret.go): the expense is sealed until this
	// household-local date (civil, after today, at most MaxSecretDays ahead).
	// Not with a receipt, utility service, recurring rule or internal debt;
	// a child may not (403).
	SecretUntil *time.Time
	// Post-transaction balance control (balances.go; forbidden for a child):
	// observed balance after this operation on AccountID / ToAccountID and
	// optional verification mark (owner/adult only). Never alters postings.
	StatedBalanceMinor   *int64
	ToStatedBalanceMinor *int64
	StatedBalanceSource  string // BalanceSourceManual (default) or BalanceSourceBank
	VerifyBalance        bool
	ToVerifyBalance      bool
}

// TransactionPatch changes fields of an existing transaction; nil = unchanged.
// The type never changes. Opening and adjustment accept only AmountMinor
// (signed), OccurredAt and Note.
//
// DebtID moves a debt movement (debt_out, debt_in, debt_charge, debt_opening)
// to another external debt. InternalDebt manages the internal-debt link of a
// transfer or an expense: absent keeps the link as it is (recomputed from the
// new accounts, member and amount when linked), "lend"/"repay" links it, null
// removes it. Purpose (transfers only) sets or, with null, clears the purpose.
//
// A transfer's fee expense follows the transfer to a new source account of
// the same currency; to a source in another currency the change is refused
// (accountId: fee_currency) — the fee has to be deleted first.
type TransactionPatch struct {
	AmountMinor   *int64
	AccountID     *int64
	CategoryID    *int64
	ToAccountID   *int64
	ToAmountMinor *int64
	OccurredAt    *time.Time
	MemberID      *int64
	Note          *string
	DebtID        *int64
	InternalDebt  httpx.Optional[string]
	Purpose       httpx.Optional[string]
	// UtilityServiceID (expenses only) links the payment to a service, or with
	// null removes the link (and the period). A new link without
	// UtilityPeriod is for the month of the transaction's date.
	UtilityServiceID httpx.Optional[int64]
	// UtilityPeriod: the month the linked payment is for (not_allowed on a
	// transaction that is not, or will not be, linked to a service).
	UtilityPeriod *time.Time
	// SecretUntil (the author of an expense only; secret.go): a date seals the
	// expense until then (or moves the date of a sealed one), null removes
	// the secret now.
	SecretUntil httpx.Optional[time.Time]
	// Post-transaction balance control (balances.go; forbidden for a child).
	StatedBalanceMinor   httpx.Optional[int64]
	ToStatedBalanceMinor httpx.Optional[int64]
	StatedBalanceSource  string
	BalanceVerified      *bool
	ToBalanceVerified    *bool
}

// Empty reports whether the patch changes nothing.
func (p TransactionPatch) Empty() bool {
	return p.AmountMinor == nil && p.AccountID == nil && p.CategoryID == nil && p.ToAccountID == nil &&
		p.ToAmountMinor == nil && p.OccurredAt == nil && p.MemberID == nil && p.Note == nil &&
		p.DebtID == nil && !p.InternalDebt.Set && !p.Purpose.Set && !p.UtilityServiceID.Set &&
		p.UtilityPeriod == nil && !p.SecretUntil.Set &&
		!p.StatedBalanceMinor.Set && !p.ToStatedBalanceMinor.Set && p.StatedBalanceSource == "" &&
		p.BalanceVerified == nil && p.ToBalanceVerified == nil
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

// CheckMember is checkMember for other packages (the utility rules).
func CheckMember(ctx context.Context, tx *store.Tx, householdID, id int64, field string) error {
	return checkMember(ctx, tx, householdID, id, field)
}

// memberUser returns the user of an active real member (nil: virtual, left
// or unknown).
func memberUser(ctx context.Context, tx *store.Tx, householdID, id int64) (*int64, error) {
	m, err := tx.GetHouseholdMember(ctx, db.GetHouseholdMemberParams{ID: id, HouseholdID: householdID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil || m.LeftAt != nil {
		return nil, err
	}
	return m.UserID, nil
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

func deref(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func ptrIf(v int64) *int64 {
	if v == 0 {
		return nil
	}
	return &v
}

func sameID(a, b *int64) bool { return (a == nil) == (b == nil) && (a == nil || *a == *b) }

// ── Writing ─────────────────────────────────────────────────────────────────

// rowMeta is the part of a new row that does not affect its postings.
type rowMeta struct {
	OccurredAt       time.Time
	MemberID         int64
	Note             string
	Source           string
	ClientID         pgtype.UUID
	RelatedID        *int64
	Purpose          *string
	ConfirmMemberID  *int64 // non-nil: the row is written as pending confirmation
	UtilityServiceID *int64
	UtilityPeriod    *time.Time
	RecurringRuleID  *int64
	RecurringDueOn   *time.Time
	ReceiptRef       *string
	ReceiptItems     []smartentry.ReceiptLine // written with the row (receipt_items)
	// Secret (a secret expense): the real category, note and reveal date,
	// written to secret_expenses; the header is already sealed.
	Secret *secretDetails
}

// record inserts a header and its postings and writes the audit row. created
// is false when the author already used the client id (nothing is written
// then; the stored row is returned).
func (s *Service) record(ctx context.Context, tx *store.Tx, m access.Membership, h header, meta rowMeta) (db.Transaction, bool, error) {
	ps, err := postingsFor(h)
	if err != nil {
		return db.Transaction{}, false, err
	}
	status := ConfirmNone
	if meta.ConfirmMemberID != nil {
		status = ConfirmPending
	}
	testHook("insert")
	row, err := tx.InsertTransaction(ctx, db.InsertTransactionParams{
		HouseholdID: m.HouseholdID, Type: h.Type, OccurredAt: meta.OccurredAt, AmountMinor: h.AmountMinor,
		Currency: h.Currency, AccountID: ptrIf(h.AccountID), ToAccountID: h.ToAccountID,
		ToAmountMinor: h.ToAmountMinor, ToCurrency: h.ToCurrency, CategoryID: h.CategoryID,
		MemberID: meta.MemberID, Note: meta.Note, Source: meta.Source, ClientID: meta.ClientID, CreatedBy: m.ID,
		DebtID: h.DebtID, DebtDeltaMinor: h.DebtDelta, RelatedID: meta.RelatedID, Purpose: meta.Purpose,
		ConfirmStatus: status, ConfirmMemberID: meta.ConfirmMemberID,
		UtilityServiceID: meta.UtilityServiceID, UtilityPeriod: meta.UtilityPeriod,
		RecurringRuleID: meta.RecurringRuleID, RecurringDueOn: meta.RecurringDueOn,
		ReceiptRef: meta.ReceiptRef,
	})
	if errors.Is(err, pgx.ErrNoRows) && meta.ClientID.Valid {
		// Same clientId committed concurrently by the same author: return that one.
		row, err = tx.GetTransactionByClientID(ctx, db.GetTransactionByClientIDParams{HouseholdID: m.HouseholdID, CreatedBy: m.ID, ClientID: meta.ClientID})
		if errors.Is(err, pgx.ErrNoRows) {
			// The key's transaction exists but is no longer visible to its
			// author (a child's, moved out of its wallet by a parent).
			return row, false, access.ErrConflict
		}
		return row, false, err
	}
	if err != nil {
		return row, false, duplicateReceipt(err)
	}
	if err := writePostings(ctx, tx, m.HouseholdID, row.ID, ps); err != nil {
		return row, false, err
	}
	if meta.Secret != nil {
		if err := writeSecret(ctx, tx, row, *meta.Secret, true); err != nil {
			return row, false, err
		}
	}
	var after any = snapshot{transactionFrom(row), ps}
	if len(meta.ReceiptItems) > 0 {
		if err := insertReceiptItems(ctx, tx, m.HouseholdID, row.ID, row.Currency, meta.ReceiptItems); err != nil {
			return row, false, err
		}
		after = receiptSnapshot{snapshot{transactionFrom(row), ps}, linesSnapshot(meta.ReceiptItems)}
	}
	err = auditSecret(ctx, tx, m.HouseholdID, m.ID, "transaction.create", row.ID, nil, after, nil, meta.Secret)
	return row, true, err
}

// sameRequest reports whether a stored transaction is what in would create:
// the same type, amount, account, category, destination account and amount,
// and debt link. Occurrence time, member, note and source may differ (the
// stored row may have been corrected since).
func sameRequest(in NewTransaction, t db.Transaction) bool {
	if in.Type != t.Type || in.AmountMinor != t.AmountMinor || in.AccountID != deref(t.AccountID) ||
		in.CategoryID != deref(t.CategoryID) || in.ToAccountID != deref(t.ToAccountID) {
		return false
	}
	if isDebtType(in.Type) {
		if in.DebtID != deref(t.DebtID) {
			return false
		}
	} else if (in.InternalDebt != "") != (t.DebtID != nil) {
		return false
	}
	if in.RecurringRuleID != deref(t.RecurringRuleID) ||
		(in.UtilityServiceID != 0 && in.UtilityServiceID != deref(t.UtilityServiceID)) {
		return false
	}
	if in.ToAmountMinor != nil {
		return t.ToAmountMinor != nil && *in.ToAmountMinor == *t.ToAmountMinor
	}
	// No destination amount: a non-transfer, or a same-currency transfer
	// (whose destination amount is the amount).
	return t.ToAmountMinor == nil || (t.ToCurrency != nil && *t.ToCurrency == t.Currency)
}

// sameRequestOf is sameRequest for a stored row of the caller (a repeated
// clientId): a sealed secret expense is compared by its real category, and
// the secret is part of the request — a secret request answered by a plain
// stored expense (or the other way round), or by one sealed until another
// date, is a different request (409), never a silent "saved".
func sameRequestOf(ctx context.Context, tx *store.Tx, in NewTransaction, t db.Transaction) (bool, error) {
	d, ok, err := secretOf(ctx, tx, t)
	if err != nil {
		return false, err
	}
	if (in.SecretUntil != nil) != ok || (ok && !civilDate(*in.SecretUntil).Equal(d.Until)) {
		return false, nil
	}
	if ok {
		t.CategoryID = &d.CategoryID
	}
	return sameRequest(in, t), nil
}

// priorRequest resolves in.ClientID: the parsed key and, when the caller
// already used it, the transaction it recorded (found) — returned with
// access.ErrConflict unless it is the same request (sameRequestOf).
func priorRequest(ctx context.Context, tx *store.Tx, m access.Membership, in NewTransaction) (pgtype.UUID, db.Transaction, bool, error) {
	if in.ClientID == "" {
		return pgtype.UUID{}, db.Transaction{}, false, nil
	}
	clientID, ok := parseUUID(in.ClientID)
	if !ok {
		return clientID, db.Transaction{}, false, access.Invalid("clientId", httpx.ReasonInvalid)
	}
	row, err := tx.GetTransactionByClientID(ctx, db.GetTransactionByClientIDParams{HouseholdID: m.HouseholdID, CreatedBy: m.ID, ClientID: clientID})
	if errors.Is(err, pgx.ErrNoRows) {
		return clientID, db.Transaction{}, false, nil
	}
	if err != nil {
		return clientID, db.Transaction{}, false, err
	}
	same, err := sameRequestOf(ctx, tx, in, row)
	if err == nil && !same {
		err = access.ErrConflict
	}
	return clientID, row, true, err
}

// CreateTransaction records a transaction for userID in householdID.
//
// ClientID is an idempotency key, unique per author. When the caller already
// used it, nothing is written: created is false and the stored transaction is
// returned if it matches in (sameRequest), otherwise the error is
// access.ErrConflict — and out is still the stored transaction, so the bot can
// describe what the key recorded.
//
// A transfer with FeeMinor also records the fee expense (relatedId → the
// transfer) in the same database transaction; out is the transfer.
func (s *Service) CreateTransaction(ctx context.Context, userID, householdID int64, in NewTransaction) (out Transaction, created bool, err error) {
	err = s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteWallet)
		if err != nil {
			return err
		}
		row, isNew, err := s.create(ctx, tx, m, in)
		if row.ID != 0 {
			t, perr := presentOne(ctx, tx, m, row)
			switch {
			case perr == nil:
				out = t
			case err == nil:
				return perr
			default: // the database transaction may be aborted: the sealed form
				out = forMember(m, transactionFrom(row))
			}
		}
		created = isNew
		if err == nil {
			err = markReceiptItems(ctx, tx, householdID, &out)
		}
		return err
	})
	switch {
	case (errors.Is(err, access.ErrConflict) || errors.Is(err, ErrAlreadyPaid)) && out.ID != 0:
		return out, false, err
	case err != nil:
		return Transaction{}, false, err
	}
	return out, created, nil
}

// create is CreateTransaction inside an open database transaction (also used
// for the initial movement of a new debt).
func (s *Service) create(ctx context.Context, tx *store.Tx, m access.Membership, in NewTransaction) (db.Transaction, bool, error) {
	householdID := m.HouseholdID
	if err := childCreate(m, in); err != nil {
		return db.Transaction{}, false, err
	}
	w, err := LoadWallet(ctx, tx, m)
	if err != nil {
		return db.Transaction{}, false, err
	}
	clientID, prior, found, err := priorRequest(ctx, tx, m, in)
	if found || err != nil {
		return prior, false, err
	}

	f := access.Fields{}
	notAllowed := func(field string, set bool) {
		if set {
			f.Set(field, access.ReasonNotAllowed)
		}
	}
	switch in.Type {
	case TypeExpense, TypeIncome:
		if in.CategoryID <= 0 {
			f.Set("categoryId", httpx.ReasonRequired)
		}
		notAllowed("toAccountId", in.ToAccountID != 0)
		notAllowed("toAmountMinor", in.ToAmountMinor != nil)
	case TypeTransfer:
		switch {
		case in.ToAccountID <= 0:
			f.Set("toAccountId", httpx.ReasonRequired)
		case in.ToAccountID == in.AccountID:
			f.Set("toAccountId", ReasonSameAccount)
		}
		notAllowed("categoryId", in.CategoryID != 0)
		if in.ToAmountMinor != nil {
			checkPositive(f, "toAmountMinor", *in.ToAmountMinor)
		}
	case TypeDebtOut, TypeDebtIn:
		notAllowed("categoryId", in.CategoryID != 0)
		notAllowed("toAccountId", in.ToAccountID != 0)
		notAllowed("toAmountMinor", in.ToAmountMinor != nil)
	case TypeDebtCharge:
		if in.CategoryID <= 0 {
			f.Set("categoryId", httpx.ReasonRequired)
		}
		notAllowed("accountId", in.AccountID != 0)
		notAllowed("toAccountId", in.ToAccountID != 0)
		notAllowed("toAmountMinor", in.ToAmountMinor != nil)
	case TypeDebtOpening:
		notAllowed("accountId", in.AccountID != 0)
		notAllowed("categoryId", in.CategoryID != 0)
		notAllowed("toAccountId", in.ToAccountID != 0)
		notAllowed("toAmountMinor", in.ToAmountMinor != nil)
	default:
		f.Set("type", httpx.ReasonInvalid)
	}
	if isDebtType(in.Type) {
		if in.DebtID <= 0 {
			f.Set("debtId", httpx.ReasonRequired)
		}
	} else {
		notAllowed("debtId", in.DebtID != 0)
	}
	switch {
	case in.InternalDebt == "":
	case in.Type == TypeTransfer:
		if in.InternalDebt != InternalLend && in.InternalDebt != InternalRepay {
			f.Set("internalDebt", httpx.ReasonInvalid)
		}
	case in.Type == TypeExpense:
		if in.InternalDebt != InternalLend {
			f.Set("internalDebt", httpx.ReasonInvalid)
		}
	default:
		f.Set("internalDebt", access.ReasonNotAllowed)
	}
	if in.FeeMinor != 0 {
		if in.Type != TypeTransfer {
			f.Set("feeMinor", access.ReasonNotAllowed)
		} else {
			checkPositive(f, "feeMinor", in.FeeMinor)
		}
	}
	if in.CashbackMinor != 0 {
		if in.Type != TypeExpense {
			f.Set("cashbackMinor", access.ReasonNotAllowed)
		} else {
			checkPositive(f, "cashbackMinor", in.CashbackMinor)
		}
	}
	if in.CashbackAccountID != 0 {
		if in.Type != TypeExpense || in.CashbackMinor <= 0 {
			f.Set("cashbackAccountId", access.ReasonNotAllowed)
		} else if in.CashbackAccountID < 0 {
			f.Set("cashbackAccountId", httpx.ReasonInvalid)
		}
	}
	switch {
	case in.UtilityServiceID == 0:
	case in.Type != TypeExpense:
		f.Set("utilityServiceId", access.ReasonNotAllowed)
	case in.UtilityServiceID < 0:
		f.Set("utilityServiceId", httpx.ReasonInvalid)
	}
	switch {
	case in.UtilityPeriod == nil:
	case in.UtilityServiceID == 0:
		f.Set("utilityPeriod", access.ReasonNotAllowed)
	case !validDate(*in.UtilityPeriod):
		f.Set("utilityPeriod", access.ReasonOutOfRange)
	}
	switch {
	case in.RecurringRuleID == 0:
		notAllowed("recurringDueOn", in.RecurringDueOn != nil)
	case in.Type != TypeExpense && in.Type != TypeIncome:
		f.Set("recurringRuleId", access.ReasonNotAllowed)
	case in.RecurringRuleID < 0:
		f.Set("recurringRuleId", httpx.ReasonInvalid)
	}
	var purpose *string
	if in.Purpose != "" {
		switch {
		case in.Type != TypeTransfer:
			f.Set("purpose", access.ReasonNotAllowed)
		case !purposes[in.Purpose]:
			f.Set("purpose", httpx.ReasonInvalid)
		default:
			purpose = &in.Purpose
		}
	}
	checkPositive(f, "amountMinor", in.AmountMinor)
	if hasAccount(in.Type) && in.AccountID <= 0 {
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
	var receipt *string
	switch {
	case in.ReceiptRef == "":
	case in.Type != TypeExpense:
		f.Set("receiptRef", access.ReasonNotAllowed)
	case !ValidReceiptRef(in.ReceiptRef):
		f.Set("receiptRef", httpx.ReasonInvalid)
	default:
		receipt = &in.ReceiptRef
	}
	// A secret expense (secret.go) carries nothing that could tell what it
	// was: no receipt, utility, recurring or internal-debt link.
	var secretUntil *time.Time
	if in.SecretUntil != nil {
		switch {
		case in.Type != TypeExpense:
			f.Set("secretUntil", access.ReasonNotAllowed)
		case in.ReceiptRef != "", in.UtilityServiceID != 0, in.UtilityPeriod != nil, in.UtilityOnce,
			in.RecurringRuleID != 0, in.RecurringDueOn != nil, in.InternalDebt != "",
			in.CashbackMinor != 0, in.CashbackAccountID != 0:
			f.Set("secretUntil", access.ReasonNotAllowed)
		default:
			checkSecretUntil(f, *in.SecretUntil, s.today(m.Timezone))
			u := civilDate(*in.SecretUntil)
			secretUntil = &u
		}
	}
	var lines []smartentry.ReceiptLine
	switch {
	case len(in.ReceiptItems) == 0:
	case in.ReceiptRef == "":
		f.Set("receiptItems", access.ReasonNotAllowed)
	case len(in.ReceiptItems) > smartentry.MaxReceiptItems:
		f.Set("receiptItems", access.ReasonOutOfRange)
	default:
		lines = receiptLines(f, in.ReceiptItems, in.AmountMinor)
	}
	if in.VerifyBalance || in.ToVerifyBalance {
		if err := m.Require(access.ManageLedger); err != nil {
			return db.Transaction{}, false, err
		}
	}
	notAllowed("statedBalanceMinor", !hasAccount(in.Type) && in.StatedBalanceMinor != nil)
	notAllowed("verifyBalance", !hasAccount(in.Type) && in.VerifyBalance)
	notAllowed("toStatedBalanceMinor", in.Type != TypeTransfer && in.ToStatedBalanceMinor != nil)
	notAllowed("toVerifyBalance", in.Type != TypeTransfer && in.ToVerifyBalance)
	if in.StatedBalanceMinor != nil && !inBalanceRange(*in.StatedBalanceMinor) {
		f.Set("statedBalanceMinor", access.ReasonOutOfRange)
	}
	if in.ToStatedBalanceMinor != nil && !inBalanceRange(*in.ToStatedBalanceMinor) {
		f.Set("toStatedBalanceMinor", access.ReasonOutOfRange)
	}
	if !validBalanceSource(in.StatedBalanceSource) {
		f.Set("statedBalanceSource", httpx.ReasonInvalid)
	} else if in.StatedBalanceSource != "" && in.StatedBalanceMinor == nil && in.ToStatedBalanceMinor == nil {
		f.Set("statedBalanceSource", access.ReasonNotAllowed)
	}
	var phrase string
	switch {
	case in.RememberPhrase == "" || m.IsChild() || in.SecretUntil != nil: // a child's phrase and a secret's are ignored
	case in.Type != TypeExpense && in.Type != TypeIncome:
		f.Set("rememberPhrase", access.ReasonNotAllowed)
	default:
		var reason string
		if phrase, reason = AliasPhrase(in.RememberPhrase); reason != "" {
			f.Set("rememberPhrase", reason)
		}
	}
	if err := f.Err(); err != nil {
		return db.Transaction{}, false, err
	}

	// References: unknown or foreign ids are 404 before any other rule (for
	// a child, an account outside its wallet is 422 not_found).
	var (
		acc, toAcc, cbAcc db.GetAccountRefRow
		cat               db.Category
	)
	if hasAccount(in.Type) {
		if acc, err = walletRef(ctx, tx, m, w, in.AccountID, "accountId"); err != nil {
			return db.Transaction{}, false, err
		}
	}
	if in.Type == TypeTransfer {
		if toAcc, err = walletRef(ctx, tx, m, w, in.ToAccountID, "toAccountId"); err != nil {
			return db.Transaction{}, false, err
		}
	} else if in.CategoryID != 0 {
		if cat, err = categoryRef(ctx, tx, householdID, in.CategoryID); err != nil {
			return db.Transaction{}, false, err
		}
	}
	if in.CashbackMinor > 0 {
		if in.CashbackAccountID == 0 || in.CashbackAccountID == acc.ID {
			cbAcc = acc
		} else {
			if cbAcc, err = walletRef(ctx, tx, m, w, in.CashbackAccountID, "cashbackAccountId"); err != nil {
				return db.Transaction{}, false, err
			}
			if cbAcc.ArchivedAt != nil {
				return db.Transaction{}, false, access.Archived("cashbackAccountId")
			}
			if cbAcc.Currency != acc.Currency {
				return db.Transaction{}, false, access.ErrCurrencyMismatch
			}
		}
	}
	memberID := m.ID
	if in.MemberID != nil {
		if err := checkMember(ctx, tx, householdID, *in.MemberID, "memberId"); err != nil {
			return db.Transaction{}, false, err
		}
		memberID = *in.MemberID
	}
	var debt db.Debt
	if isDebtType(in.Type) {
		locked, err := lockDebts(ctx, tx, householdID, in.DebtID)
		if err != nil {
			return db.Transaction{}, false, err
		}
		debt = locked[in.DebtID]
	}
	switch {
	case acc.ArchivedAt != nil:
		return db.Transaction{}, false, access.Archived("accountId")
	case toAcc.ArchivedAt != nil:
		return db.Transaction{}, false, access.Archived("toAccountId")
	case cat.ArchivedAt != nil:
		return db.Transaction{}, false, access.Archived("categoryId")
	}
	if len(lines) > 0 {
		// The lines are in the receipt's currency; so must the expense be.
		if r, _ := smartentry.ParseRef(*receipt); acc.Currency != r.Currency {
			return db.Transaction{}, false, access.Invalid("receiptItems", ReasonReceiptCurrency)
		}
	}

	// 3-bosqich: the recurring rule paid and the utility service linked.
	var pay recurringPayment
	if in.RecurringRuleID != 0 {
		var existing db.Transaction
		if pay, existing, err = resolveRecurring(ctx, tx, householdID, in); err != nil {
			return db.Transaction{}, false, err
		}
		if existing.ID != 0 {
			return existing, false, nil // this due date is paid already
		}
	}
	serviceID, err := paymentService(ctx, tx, householdID, in, pay)
	if err != nil {
		return db.Transaction{}, false, err
	}
	var period *time.Time
	if serviceID != nil {
		var p time.Time
		switch {
		case in.UtilityPeriod != nil:
			p = PeriodOf(*in.UtilityPeriod)
		case pay.rule.ID != 0:
			p = PeriodOf(pay.due)
		default:
			p = PeriodAt(occurredAt, m.Timezone)
		}
		period = &p
		if in.UtilityOnce {
			// Serialised per service: the second of two concurrent answers
			// waits here, then sees the first one's committed payment.
			if err := access.XactLock(ctx, tx, access.LockClassUtilityBill, *serviceID); err != nil {
				return db.Transaction{}, false, err
			}
			paid, err := tx.UtilityPeriodPayment(ctx, db.UtilityPeriodPaymentParams{HouseholdID: householdID, UtilityServiceID: serviceID, Period: p})
			if err == nil {
				return paid, false, ErrAlreadyPaid
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return db.Transaction{}, false, err
			}
		}
	}

	h := header{Type: in.Type, AmountMinor: in.AmountMinor, Currency: acc.Currency, AccountID: acc.ID}
	switch in.Type {
	case TypeTransfer:
		to, amt, cur, err := transferLeg(acc.Currency, toAcc, in.AmountMinor, in.ToAmountMinor, nil)
		if err != nil {
			return db.Transaction{}, false, err
		}
		h.ToAccountID, h.ToAmountMinor, h.ToCurrency = &to, &amt, &cur
	case TypeExpense, TypeIncome:
		if cat.Kind != in.Type {
			return db.Transaction{}, false, access.Invalid("categoryId", ReasonKindMismatch)
		}
		h.CategoryID = &cat.ID
	case TypeDebtCharge:
		h.Currency, h.CategoryID, h.CategoryKind = debt.Currency, &cat.ID, cat.Kind
	case TypeDebtOpening:
		h.Currency = debt.Currency
	}
	if isDebtType(in.Type) {
		if err := linkExternal(&h, debt, true); err != nil {
			return db.Transaction{}, false, err
		}
	}
	if in.InternalDebt != "" {
		if err := s.linkInternal(ctx, tx, m, &h, acc, toAcc, memberID); err != nil {
			return db.Transaction{}, false, err
		}
		if debt, err = lockedDebt(ctx, tx, householdID, *h.DebtID); err != nil {
			return db.Transaction{}, false, err
		}
	}
	var confirm *int64
	if !in.noConfirm {
		if confirm, err = confirmTarget(ctx, tx, householdID, m.ID, h, toAcc); err != nil {
			return db.Transaction{}, false, err
		}
	}
	// Sealing: the header goes to the "Sirli xarajat" category with an empty
	// note; record writes the real ones to secret_expenses.
	var secret *secretDetails
	if secretUntil != nil {
		secretID, err := ensureSecretCategory(ctx, tx, householdID)
		if err != nil {
			return db.Transaction{}, false, err
		}
		secret = &secretDetails{Until: *secretUntil, CategoryID: *h.CategoryID, Note: note}
		h.CategoryID, note = &secretID, ""
	}

	if receipt != nil {
		if err := checkReceipt(ctx, tx, householdID, *receipt); err != nil {
			return db.Transaction{}, false, err
		}
	}
	accounts := headerAccounts(h)
	if cbAcc.ID != 0 && cbAcc.ID != acc.ID {
		accounts = append(accounts, cbAcc.ID)
	}
	if err := lockAccounts(ctx, tx, accounts...); err != nil {
		return db.Transaction{}, false, err
	}
	meta := rowMeta{
		OccurredAt: occurredAt, MemberID: memberID, Note: note, Source: source, ClientID: clientID,
		Purpose: purpose, ConfirmMemberID: confirm, UtilityServiceID: serviceID, UtilityPeriod: period,
		ReceiptRef: receipt, ReceiptItems: lines, Secret: secret,
	}
	if pay.rule.ID != 0 {
		meta.RecurringRuleID, meta.RecurringDueOn = &pay.rule.ID, &pay.due
	}
	row, isNew, err := s.record(ctx, tx, m, h, meta)
	if err != nil {
		return row, false, err
	}
	if !isNew {
		// The same author committed this key concurrently.
		same, err := sameRequestOf(ctx, tx, in, row)
		if err != nil {
			return row, false, err
		}
		if !same {
			return row, false, access.ErrConflict
		}
		return row, false, nil
	}
	if pay.rule.ID != 0 {
		if err := pay.advance(ctx, tx); err != nil {
			return row, false, err
		}
	}
	if in.FeeMinor > 0 {
		fees, err := tx.GetSystemCategory(ctx, db.GetSystemCategoryParams{HouseholdID: householdID, SystemKey: refOf("fees")})
		if err != nil {
			return row, false, err
		}
		fh := header{Type: TypeExpense, AmountMinor: in.FeeMinor, Currency: acc.Currency, AccountID: acc.ID, CategoryID: &fees.ID}
		if _, _, err := s.record(ctx, tx, m, fh, rowMeta{
			OccurredAt: occurredAt, MemberID: memberID, Source: source, RelatedID: &row.ID,
		}); err != nil {
			return row, false, err
		}
	}
	if in.CashbackMinor > 0 {
		cbCat, err := tx.GetSystemCategory(ctx, db.GetSystemCategoryParams{HouseholdID: householdID, SystemKey: refOf("cashback")})
		if err != nil {
			return row, false, err
		}
		ch := header{Type: TypeIncome, AmountMinor: in.CashbackMinor, Currency: acc.Currency, AccountID: cbAcc.ID, CategoryID: &cbCat.ID}
		if _, _, err := s.record(ctx, tx, m, ch, rowMeta{
			OccurredAt: occurredAt, MemberID: memberID, Note: note, Source: source, RelatedID: &row.ID,
		}); err != nil {
			return row, false, err
		}
	}
	if err := checkBalances(ctx, tx, householdID, "amountMinor", accounts...); err != nil {
		return row, false, err
	}
	if hasAccount(in.Type) && (in.StatedBalanceMinor != nil || in.VerifyBalance) {
		var stated httpx.Optional[int64]
		if in.StatedBalanceMinor != nil {
			stated = httpx.Optional[int64]{Set: true, Value: *in.StatedBalanceMinor}
		}
		var verified *bool
		if in.VerifyBalance {
			v := true
			verified = &v
		}
		if err := s.applyBalanceMeta(ctx, tx, m, row, h.AccountID, BalanceSetInput{
			StatedBalanceMinor: stated, Source: in.StatedBalanceSource, Verified: verified,
		}, false); err != nil {
			return db.Transaction{}, false, err
		}
	}
	if h.ToAccountID != nil && (in.ToStatedBalanceMinor != nil || in.ToVerifyBalance) {
		var stated httpx.Optional[int64]
		if in.ToStatedBalanceMinor != nil {
			stated = httpx.Optional[int64]{Set: true, Value: *in.ToStatedBalanceMinor}
		}
		var verified *bool
		if in.ToVerifyBalance {
			v := true
			verified = &v
		}
		if err := s.applyBalanceMeta(ctx, tx, m, row, *h.ToAccountID, BalanceSetInput{
			StatedBalanceMinor: stated, Source: in.StatedBalanceSource, Verified: verified,
		}, false); err != nil {
			return db.Transaction{}, false, err
		}
	}
	if h.DebtID != nil {
		if err := checkDebt(ctx, tx, debt, "amountMinor"); err != nil {
			return row, false, err
		}
	}
	if confirm != nil {
		if err := s.requestConfirmation(ctx, tx, row, "created"); err != nil {
			return row, false, err
		}
	}
	if phrase != "" && h.CategoryID != nil {
		if err := TeachPhrase(ctx, tx, householdID, phrase, *h.CategoryID); err != nil {
			return row, false, err
		}
	}
	return row, true, nil
}

func refOf[T any](v T) *T { return &v }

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
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ReadWallet)
		if err != nil {
			return err
		}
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
		if out, err = presentOne(ctx, tx, m, row); err != nil {
			return err
		}
		return markReceiptItems(ctx, tx, householdID, &out)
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
//
// A child (w restricted) sees only transactions touching its wallet (others
// are ErrNotFound) and changes only its own plain ones (ErrForbidden). A
// sealed secret expense is changed only by its author (ErrForbidden).
func lockForChange(ctx context.Context, tx *store.Tx, m access.Membership, w Wallet, id int64) (db.Transaction, error) {
	cur, err := tx.GetTransaction(ctx, db.GetTransactionParams{ID: id, HouseholdID: m.HouseholdID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !w.touches(cur)) {
		return cur, access.ErrNotFound
	}
	if err != nil {
		return cur, err
	}
	if err := childChange(m, w, cur); err != nil {
		return cur, err
	}
	if err := guardSecret(ctx, tx, m, cur); err != nil {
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
// follow the creation rules (archived, kind, membership, open debt);
// references that do not change are not re-checked, so an old transaction
// on an archived account can still be corrected. Moving a side of the
// transaction to an account in another currency requires the amount of that
// side in the same patch (ErrCurrencyMismatch otherwise): a number is never
// reinterpreted in a new currency.
//
// The debt link follows the change: a debt movement's delta is recomputed;
// a linked transfer or expense is re-linked to the pair of its new sides.
// When the amount, an account, the member of a linked expense or the debt
// changes, a confirmation already given no longer applies: the transaction
// becomes pending again (and the member is asked again).
func (s *Service) UpdateTransaction(ctx context.Context, userID, householdID, id int64, p TransactionPatch) (Transaction, error) {
	var out Transaction
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteWallet)
		if err != nil {
			return err
		}
		row, err := s.update(ctx, tx, m, id, p)
		if err != nil {
			return err
		}
		if out, err = presentOne(ctx, tx, m, row); err != nil {
			return err
		}
		return markReceiptItems(ctx, tx, householdID, &out)
	})
	return out, err
}

// update is UpdateTransaction inside an open database transaction, for a
// caller whose role already passed (WriteWallet or BatchTransactions). It
// returns the stored row as written.
func (s *Service) update(ctx context.Context, tx *store.Tx, m access.Membership, id int64, p TransactionPatch) (db.Transaction, error) {
	householdID := m.HouseholdID
	if err := childPatch(m, p); err != nil {
		return db.Transaction{}, err
	}
	w, err := LoadWallet(ctx, tx, m)
	if err != nil {
		return db.Transaction{}, err
	}
	old, err := lockForChange(ctx, tx, m, w, id)
	if err != nil {
		return db.Transaction{}, err
	}
	// A transfer's fee follows a new source account (below). Its row is
	// locked now, right after the transfer's and before any debt or account
	// lock — the order every writer follows (a transaction, then the
	// transactions linked to it, then debts, rules and accounts). Locking it
	// only when it is moved, after the accounts, could deadlock against an
	// edit of the fee itself.
	var fees []db.Transaction
	if old.Type == TypeTransfer && p.AccountID != nil && *p.AccountID != *old.AccountID {
		if fees, err = lockRelated(ctx, tx, old); err != nil {
			return db.Transaction{}, err
		}
	}
	// A sealed secret expense (only its author gets here): the real
	// category and note are the starting point of the edit.
	secretID, err := secretCategoryID(ctx, tx, householdID)
	if err != nil {
		return db.Transaction{}, err
	}
	sealed := isSealed(old, secretID)
	var sec secretDetails
	if sealed {
		var ok bool
		if sec, ok, err = secretOf(ctx, tx, old); err != nil {
			return db.Transaction{}, err
		}
		if !ok || old.CreatedBy != m.ID {
			return db.Transaction{}, access.ErrForbidden // sealed by another member meanwhile
		}
	}

	f := access.Fields{}
	notAllowed := func(field string, set bool) {
		if set {
			f.Set(field, access.ReasonNotAllowed)
		}
	}
	// seal: whether the result is a sealed secret expense, until when. An
	// expense is sealed only when created: one everybody has already seen
	// (reports, exports, learned phrases) is not made secret afterwards.
	seal, until := sealed, sec.Until
	if v := p.SecretUntil; v.Set {
		switch {
		case old.CreatedBy != m.ID:
			return db.Transaction{}, access.ErrForbidden // only the author moves or opens it
		case v.Null:
			seal = false
		case !sealed:
			f.Set("secretUntil", access.ReasonNotAllowed)
		default:
			checkSecretUntil(f, v.Value, s.today(m.Timezone))
			until = civilDate(v.Value)
		}
	}
	if seal {
		notAllowed("utilityServiceId", p.UtilityServiceID.Set && !p.UtilityServiceID.Null)
		notAllowed("utilityPeriod", p.UtilityPeriod != nil)
		notAllowed("internalDebt", p.InternalDebt.Set && !p.InternalDebt.Null)
	}
	signed := old.Type == TypeOpening || old.Type == TypeAdjustment
	purpose := old.Purpose
	if v := p.Purpose; v.Set {
		switch {
		case old.Type != TypeTransfer:
			f.Set("purpose", access.ReasonNotAllowed)
		case v.Null:
			purpose = nil
		case !purposes[v.Value]:
			f.Set("purpose", httpx.ReasonInvalid)
		default:
			purpose = &v.Value
		}
	}
	switch old.Type {
	case TypeExpense, TypeIncome:
		notAllowed("toAccountId", p.ToAccountID != nil)
		notAllowed("toAmountMinor", p.ToAmountMinor != nil)
		notAllowed("debtId", p.DebtID != nil)
		if old.Type == TypeIncome {
			notAllowed("internalDebt", p.InternalDebt.Set)
		} else if p.InternalDebt.Set && !p.InternalDebt.Null && p.InternalDebt.Value != InternalLend {
			f.Set("internalDebt", httpx.ReasonInvalid)
		}
	case TypeTransfer:
		notAllowed("categoryId", p.CategoryID != nil)
		notAllowed("debtId", p.DebtID != nil)
		if v := p.InternalDebt; v.Set && !v.Null && v.Value != InternalLend && v.Value != InternalRepay {
			f.Set("internalDebt", httpx.ReasonInvalid)
		}
	case TypeDebtOut, TypeDebtIn, TypeDebtCharge, TypeDebtOpening:
		notAllowed("toAccountId", p.ToAccountID != nil)
		notAllowed("toAmountMinor", p.ToAmountMinor != nil)
		notAllowed("internalDebt", p.InternalDebt.Set)
		notAllowed("accountId", !hasAccount(old.Type) && p.AccountID != nil)
		notAllowed("categoryId", old.Type != TypeDebtCharge && p.CategoryID != nil)
		if p.DebtID != nil && *p.DebtID <= 0 {
			f.Set("debtId", httpx.ReasonInvalid)
		}
	default: // opening, adjustment
		for field, set := range map[string]bool{
			"accountId": p.AccountID != nil, "categoryId": p.CategoryID != nil,
			"toAccountId": p.ToAccountID != nil, "toAmountMinor": p.ToAmountMinor != nil,
			"memberId": p.MemberID != nil, "debtId": p.DebtID != nil, "internalDebt": p.InternalDebt.Set,
		} {
			notAllowed(field, set)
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
	if sealed {
		note = sec.Note
	}
	if p.Note != nil {
		var reason string
		if note, reason = cleanNote(*p.Note); reason != "" {
			f.Set("note", reason)
		}
	}
	if p.BalanceVerified != nil || p.ToBalanceVerified != nil {
		if err := m.Require(access.ManageLedger); err != nil {
			return db.Transaction{}, err
		}
	}
	notAllowed("statedBalanceMinor", !hasAccount(old.Type) && p.StatedBalanceMinor.Set)
	notAllowed("balanceVerified", !hasAccount(old.Type) && p.BalanceVerified != nil)
	notAllowed("toStatedBalanceMinor", old.Type != TypeTransfer && p.ToStatedBalanceMinor.Set)
	notAllowed("toBalanceVerified", old.Type != TypeTransfer && p.ToBalanceVerified != nil)
	if p.StatedBalanceMinor.Set && !p.StatedBalanceMinor.Null && !inBalanceRange(p.StatedBalanceMinor.Value) {
		f.Set("statedBalanceMinor", access.ReasonOutOfRange)
	}
	if p.ToStatedBalanceMinor.Set && !p.ToStatedBalanceMinor.Null && !inBalanceRange(p.ToStatedBalanceMinor.Value) {
		f.Set("toStatedBalanceMinor", access.ReasonOutOfRange)
	}
	if !validBalanceSource(p.StatedBalanceSource) {
		f.Set("statedBalanceSource", httpx.ReasonInvalid)
	} else if p.StatedBalanceSource != "" && !p.StatedBalanceMinor.Set && !p.ToStatedBalanceMinor.Set {
		f.Set("statedBalanceSource", access.ReasonNotAllowed)
	}
	if err := f.Err(); err != nil {
		return db.Transaction{}, err
	}

	h := header{Type: old.Type, AmountMinor: amount}
	archived := "" // the first newly referenced archived field
	archive := func(field string, is bool) {
		if is && archived == "" {
			archived = field
		}
	}
	var acc, toAcc db.GetAccountRefRow
	if hasAccount(old.Type) {
		accountID := *old.AccountID
		if p.AccountID != nil {
			accountID = *p.AccountID
		}
		if acc, err = walletRef(ctx, tx, m, w, accountID, "accountId"); err != nil {
			return db.Transaction{}, err
		}
		if old.ReceiptRef != nil && acc.Currency != old.Currency {
			// Receipt lines stay in their currency: no move to another one.
			if err := keepReceiptCurrency(ctx, tx, householdID, id, acc.Currency); err != nil {
				return db.Transaction{}, err
			}
		}
		if acc.Currency != old.Currency && p.AmountMinor == nil {
			return db.Transaction{}, access.ErrCurrencyMismatch // the old amount is in the old currency
		}
		archive("accountId", accountID != *old.AccountID && acc.ArchivedAt != nil)
		h.Currency, h.AccountID = acc.Currency, acc.ID
	}
	switch old.Type {
	case TypeExpense, TypeIncome:
		catID := *old.CategoryID
		if sealed {
			catID = sec.CategoryID
		}
		if p.CategoryID != nil && *p.CategoryID != catID {
			cat, err := categoryRef(ctx, tx, householdID, *p.CategoryID)
			if err != nil {
				return db.Transaction{}, err
			}
			if cat.Kind != old.Type {
				return db.Transaction{}, access.Invalid("categoryId", ReasonKindMismatch)
			}
			archive("categoryId", cat.ArchivedAt != nil)
			catID = cat.ID
		}
		h.CategoryID = &catID
	case TypeDebtCharge:
		catID := *old.CategoryID
		if p.CategoryID != nil {
			catID = *p.CategoryID
		}
		cat, err := categoryRef(ctx, tx, householdID, catID)
		if err != nil {
			return db.Transaction{}, err
		}
		archive("categoryId", catID != *old.CategoryID && cat.ArchivedAt != nil)
		h.CategoryID, h.CategoryKind = &cat.ID, cat.Kind
	case TypeTransfer:
		toID := *old.ToAccountID
		if p.ToAccountID != nil {
			toID = *p.ToAccountID
		}
		if toAcc, err = walletRef(ctx, tx, m, w, toID, "toAccountId"); err != nil {
			return db.Transaction{}, err
		}
		if toID == acc.ID {
			return db.Transaction{}, access.Invalid("toAccountId", ReasonSameAccount)
		}
		archive("toAccountId", toID != *old.ToAccountID && toAcc.ArchivedAt != nil)
		// The old destination amount may stay only in its own currency;
		// otherwise a cross-currency result needs toAmountMinor.
		var keep *int64
		if toAcc.Currency == *old.ToCurrency {
			keep = old.ToAmountMinor
		}
		to, amt, cur, err := transferLeg(acc.Currency, toAcc, amount, p.ToAmountMinor, keep)
		if err != nil {
			return db.Transaction{}, err
		}
		h.ToAccountID, h.ToAmountMinor, h.ToCurrency = &to, &amt, &cur
	}
	serviceID, period := old.UtilityServiceID, old.UtilityPeriod
	if v := p.UtilityServiceID; v.Set {
		switch {
		case old.Type != TypeExpense:
			return db.Transaction{}, access.Invalid("utilityServiceId", access.ReasonNotAllowed)
		case v.Null:
			serviceID, period = nil, nil
		case old.UtilityServiceID == nil || *old.UtilityServiceID != v.Value:
			ref, err := serviceRef(ctx, tx, householdID, v.Value)
			if err != nil {
				return db.Transaction{}, err
			}
			archive("utilityServiceId", ref.ArchivedAt != nil || ref.PropertyArchivedAt != nil)
			serviceID = &ref.ID
			if period == nil {
				pp := PeriodAt(occurredAt, m.Timezone)
				period = &pp
			}
		}
	}
	if p.UtilityPeriod != nil {
		switch {
		case serviceID == nil:
			return db.Transaction{}, access.Invalid("utilityPeriod", access.ReasonNotAllowed)
		case !validDate(*p.UtilityPeriod):
			return db.Transaction{}, access.Invalid("utilityPeriod", access.ReasonOutOfRange)
		}
		pp := PeriodOf(*p.UtilityPeriod)
		period = &pp
	}
	memberID := old.MemberID
	if p.MemberID != nil && *p.MemberID != old.MemberID {
		if err := checkMember(ctx, tx, householdID, *p.MemberID, "memberId"); err != nil {
			return db.Transaction{}, err
		}
		memberID = *p.MemberID
	}

	// The debt link. Debts are locked before accounts (as everywhere).
	debts := map[int64]db.Debt{}
	switch old.Type {
	case TypeDebtOut, TypeDebtIn, TypeDebtCharge, TypeDebtOpening:
		debtID := *old.DebtID
		if p.DebtID != nil {
			debtID = *p.DebtID
		}
		if debts, err = lockDebts(ctx, tx, householdID, *old.DebtID, debtID); err != nil {
			return db.Transaction{}, err
		}
		nd := debts[debtID]
		if !hasAccount(old.Type) {
			if nd.Currency != old.Currency && p.AmountMinor == nil {
				return db.Transaction{}, access.ErrCurrencyMismatch
			}
			h.Currency = nd.Currency
		}
		if err := linkExternal(&h, nd, debtID != *old.DebtID); err != nil {
			return db.Transaction{}, err
		}
		// A closed debt's balance must not move: neither by changing this
		// movement nor by moving it to or away from that debt.
		// (linkExternal refused a newly chosen closed debt.)
		if od := debts[*old.DebtID]; od.ClosedAt != nil && (debtID != od.ID || *h.DebtDelta != *old.DebtDeltaMinor) {
			return db.Transaction{}, access.Archived("debtId")
		}
	case TypeTransfer, TypeExpense:
		linked := old.DebtID != nil
		if p.InternalDebt.Set {
			linked = !p.InternalDebt.Null
		}
		// The pair is decided once, when the link is made. It is
		// recomputed from the accounts' current owners only when what
		// determines it changes (an account, the member of an expense, or
		// a new link); otherwise the link stays (an owner changed since
		// must not move the debt to another pair) and only the amount is
		// re-signed.
		pairChanged := old.DebtID == nil || h.AccountID != *old.AccountID ||
			!sameID(h.ToAccountID, old.ToAccountID) || (old.Type == TypeExpense && memberID != old.MemberID)
		if linked {
			var d db.Debt
			if pairChanged {
				if err := s.linkInternal(ctx, tx, m, &h, acc, toAcc, memberID); err != nil {
					return db.Transaction{}, err
				}
				if d, err = lockedDebt(ctx, tx, householdID, *h.DebtID); err != nil {
					return db.Transaction{}, err
				}
			} else {
				if d, err = lockedDebt(ctx, tx, householdID, *old.DebtID); err != nil {
					return db.Transaction{}, err
				}
				if err := keepInternal(&h, d, *old.DebtDeltaMinor); err != nil {
					return db.Transaction{}, err
				}
			}
			debts[d.ID] = d
		}
	}
	if archived != "" {
		return db.Transaction{}, access.Archived(archived)
	}

	// The fee of a transfer follows its source account (same currency
	// only); fees holds the linked rows, locked above.
	fees = slices.DeleteFunc(fees, func(r db.Transaction) bool {
		return r.Type != TypeExpense || r.AccountID == nil || *r.AccountID != *old.AccountID // only a fee taken from the old source moves
	})
	for _, r := range fees {
		if r.Currency != h.Currency {
			return db.Transaction{}, access.Invalid("accountId", ReasonFeeCurrency)
		}
	}

	// Confirmation: decided again only when what the member confirms
	// changed (the amount, an account, the debt link). Anything else (a
	// note, the date, a category) keeps it exactly as it was: a note-only
	// edit never starts a request, also not on a transfer recorded before
	// confirmations existed or to a member who was virtual then.
	relevant := amount != old.AmountMinor || !sameID(ptrIf(h.AccountID), old.AccountID) ||
		!sameID(h.ToAccountID, old.ToAccountID) || !sameID(h.ToAmountMinor, old.ToAmountMinor) ||
		!sameID(h.DebtID, old.DebtID) || !sameID(h.DebtDelta, old.DebtDeltaMinor) ||
		(old.Type == TypeExpense && h.DebtID != nil && memberID != old.MemberID)
	status, confirmMember, decidedAt := old.ConfirmStatus, old.ConfirmMemberID, old.ConfirmDecidedAt
	ask := false
	if relevant {
		target, err := confirmTarget(ctx, tx, householdID, old.CreatedBy, h, toAcc)
		if err != nil {
			return db.Transaction{}, err
		}
		switch {
		case target == nil:
			status, confirmMember, decidedAt = ConfirmNone, nil, nil
		case *target == m.ID:
			// The member who would be asked made the change themselves.
			now := s.now()
			status, confirmMember, decidedAt = ConfirmConfirmed, target, &now
		default:
			status, confirmMember, decidedAt, ask = ConfirmPending, target, nil, true
		}
	}

	// A sealed result: nothing linked that could tell what it was, and
	// the header in the "Sirli xarajat" category with an empty note (the
	// real category and note go to secret_expenses below).
	headerNote := note
	var secret secretDetails
	if seal { // (only an expense sealed when it was created)
		if serviceID != nil || h.DebtID != nil || old.RecurringRuleID != nil || old.ReceiptRef != nil ||
			old.RelatedID != nil || confirmMember != nil {
			return db.Transaction{}, access.Invalid("secretUntil", access.ReasonNotAllowed)
		}
		secret = secretDetails{Until: until, CategoryID: *h.CategoryID, Note: note}
		h.CategoryID, headerNote = &secretID, ""
	}

	// Every account whose balance changes: the old and the new postings'.
	accounts := append(headerAccounts(h), rowAccounts(old)...)
	if err := lockAccounts(ctx, tx, accounts...); err != nil {
		return db.Transaction{}, err
	}
	before, err := loadSnapshot(ctx, tx, old)
	if err != nil {
		return db.Transaction{}, err
	}
	ps, err := postingsFor(h)
	if err != nil {
		return db.Transaction{}, err
	}
	testHook("update")
	row, err := tx.UpdateTransactionHeader(ctx, db.UpdateTransactionHeaderParams{
		OccurredAt: occurredAt, AmountMinor: h.AmountMinor, Currency: h.Currency, AccountID: ptrIf(h.AccountID),
		ToAccountID: h.ToAccountID, ToAmountMinor: h.ToAmountMinor, ToCurrency: h.ToCurrency,
		CategoryID: h.CategoryID, MemberID: memberID, Note: headerNote,
		DebtID: h.DebtID, DebtDeltaMinor: h.DebtDelta, Purpose: purpose,
		ConfirmStatus: status, ConfirmMemberID: confirmMember, ConfirmDecidedAt: decidedAt,
		UtilityServiceID: serviceID, UtilityPeriod: period, ID: id, HouseholdID: householdID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Transaction{}, access.ErrNotFound // the row left the caller's reach meanwhile (RLS)
	}
	if err != nil {
		return db.Transaction{}, err
	}
	if err := deletePostings(ctx, tx, householdID, id); err != nil {
		return db.Transaction{}, err
	}
	if err := writePostings(ctx, tx, householdID, id, ps); err != nil {
		return db.Transaction{}, err
	}
	var was, now *secretDetails // for audit_log.hidden
	switch {
	case seal:
		if err := writeSecret(ctx, tx, row, secret, false); err != nil {
			return db.Transaction{}, err
		}
		was, now = &sec, &secret
	case sealed: // the author opened it
		if err := deleteSecret(ctx, tx, row); err != nil {
			return db.Transaction{}, err
		}
		was = &sec
	}
	for _, fee := range fees {
		if err := moveFee(ctx, tx, m, fee, h.AccountID); err != nil {
			return db.Transaction{}, err
		}
	}
	if err := checkBalances(ctx, tx, householdID, "amountMinor", accounts...); err != nil {
		return db.Transaction{}, err
	}
	if !m.IsChild() {
		if err := deleteStaleTxBalances(ctx, tx, householdID, row.ID, h.AccountID, deref(h.ToAccountID)); err != nil {
			return db.Transaction{}, err
		}
		if hasAccount(row.Type) && (p.StatedBalanceMinor.Set || p.BalanceVerified != nil) {
			if err := s.applyBalanceMeta(ctx, tx, m, row, h.AccountID, BalanceSetInput{
				StatedBalanceMinor: p.StatedBalanceMinor, Source: p.StatedBalanceSource, Verified: p.BalanceVerified,
			}, true); err != nil {
				return db.Transaction{}, err
			}
		}
		if h.ToAccountID != nil && (p.ToStatedBalanceMinor.Set || p.ToBalanceVerified != nil) {
			if err := s.applyBalanceMeta(ctx, tx, m, row, *h.ToAccountID, BalanceSetInput{
				StatedBalanceMinor: p.ToStatedBalanceMinor, Source: p.StatedBalanceSource, Verified: p.ToBalanceVerified,
			}, true); err != nil {
				return db.Transaction{}, err
			}
		}
	}
	if old.DebtID != nil && debts[*old.DebtID].ID == 0 {
		// An unlinked internal debt: only its bound is checked.
		d, err := tx.GetDebt(ctx, db.GetDebtParams{ID: *old.DebtID, HouseholdID: householdID})
		if err != nil {
			return db.Transaction{}, err
		}
		debts[d.ID] = debtFromRow(d)
	}
	for _, d := range debts {
		if err := checkDebt(ctx, tx, d, "amountMinor"); err != nil {
			return db.Transaction{}, err
		}
	}
	if ask {
		if err := s.requestConfirmation(ctx, tx, row, "changed"); err != nil {
			return db.Transaction{}, err
		}
	}
	// The snapshots keep the sealed form while the expense is secret; the
	// real fields before and after go to audit_log.hidden.
	if err := auditSecret(ctx, tx, householdID, m.ID, "transaction.update", id, before, snapshot{transactionFrom(row), ps}, was, now); err != nil {
		return db.Transaction{}, err
	}
	return row, nil
}

// lockRelated row-locks the transactions linked to row (the fee of a
// transfer), in id order, and returns them as locked. The caller holds row's
// lock, so no linked row can be added meanwhile (the insert would need a key
// share lock on row); one deleted meanwhile is skipped.
func lockRelated(ctx context.Context, tx *store.Tx, row db.Transaction) ([]db.Transaction, error) {
	listed, err := tx.ListRelatedTransactions(ctx, db.ListRelatedTransactionsParams{ID: &row.ID, HouseholdID: row.HouseholdID})
	if err != nil {
		return nil, err
	}
	out := listed[:0]
	for _, r := range listed {
		locked, err := tx.LockTransaction(ctx, db.LockTransactionParams{ID: r.ID, HouseholdID: r.HouseholdID})
		if errors.Is(err, pgx.ErrNoRows) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, locked)
	}
	return out, nil
}

// moveFee moves a transfer's fee expense (locked by lockRelated) to the
// transfer's new source account (same currency; the caller holds the account
// locks): header, postings and an audit row, like any other update.
func moveFee(ctx context.Context, tx *store.Tx, m access.Membership, fee db.Transaction, accountID int64) error {
	before, err := loadSnapshot(ctx, tx, fee)
	if err != nil {
		return err
	}
	ps, err := postingsFor(header{Type: fee.Type, AmountMinor: fee.AmountMinor, Currency: fee.Currency, AccountID: accountID, CategoryID: fee.CategoryID})
	if err != nil {
		return err
	}
	row, err := tx.UpdateTransactionHeader(ctx, db.UpdateTransactionHeaderParams{
		OccurredAt: fee.OccurredAt, AmountMinor: fee.AmountMinor, Currency: fee.Currency, AccountID: &accountID,
		CategoryID: fee.CategoryID, MemberID: fee.MemberID, Note: fee.Note,
		DebtID: fee.DebtID, DebtDeltaMinor: fee.DebtDeltaMinor, Purpose: fee.Purpose,
		ConfirmStatus: fee.ConfirmStatus, ConfirmMemberID: fee.ConfirmMemberID, ConfirmDecidedAt: fee.ConfirmDecidedAt,
		UtilityServiceID: fee.UtilityServiceID, UtilityPeriod: fee.UtilityPeriod, ID: fee.ID, HouseholdID: fee.HouseholdID,
	})
	if err != nil {
		return err
	}
	if err := deletePostings(ctx, tx, fee.HouseholdID, fee.ID); err != nil {
		return err
	}
	if err := writePostings(ctx, tx, fee.HouseholdID, fee.ID, ps); err != nil {
		return err
	}
	return Audit(ctx, tx, fee.HouseholdID, m.ID, "transaction.update", fee.ID, before, snapshot{transactionFrom(row), ps})
}

// DeleteTransaction writes the full snapshot to audit_log and deletes the
// transaction with its postings. A transfer's fee expense goes with it (the
// foreign key cascades); its snapshot is audited as well. Removing a
// movement must leave an external debt's balance non-negative
// (out_of_range otherwise), and a closed debt's movements cannot be deleted.
//
// Deleting a recurring rule's latest payment while the rule has not moved
// since (it is due one period after that date) moves the rule back to that
// date in the same database transaction, so it can be paid again.
func (s *Service) DeleteTransaction(ctx context.Context, userID, householdID, id int64) error {
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteWallet)
		if err != nil {
			return err
		}
		return s.remove(ctx, tx, m, id)
	})
}

// remove is DeleteTransaction inside an open database transaction, for a
// caller whose role already passed (WriteWallet or BatchTransactions).
func (s *Service) remove(ctx context.Context, tx *store.Tx, m access.Membership, id int64) error {
	householdID := m.HouseholdID
	w, err := LoadWallet(ctx, tx, m)
	if err != nil {
		return err
	}
	old, err := lockForChange(ctx, tx, m, w, id)
	if err != nil {
		return err
	}
	// The linked rows (a transfer's fee) go with it by the foreign key's
	// cascade. They are locked here, before the debts and accounts, as in
	// update: the cascade would otherwise lock them only after the accounts.
	related, err := lockRelated(ctx, tx, old)
	if err != nil {
		return err
	}
	accounts := rowAccounts(old)
	var debtIDs []int64
	for _, r := range append([]db.Transaction{old}, related...) {
		accounts = append(accounts, rowAccounts(r)...)
		if r.DebtID != nil {
			debtIDs = append(debtIDs, *r.DebtID)
		}
	}
	debts, err := lockDebts(ctx, tx, householdID, debtIDs...)
	if err != nil {
		return err
	}
	for _, id := range debtIDs {
		if d := debts[id]; d.Kind == DebtExternal && d.ClosedAt != nil {
			return access.Archived("debtId")
		}
	}
	var rule db.RecurringRule
	if old.RecurringRuleID != nil {
		if rule, err = LockRule(ctx, tx, householdID, *old.RecurringRuleID); err != nil {
			return err
		}
	}
	if err := lockAccounts(ctx, tx, accounts...); err != nil {
		return err
	}
	if rule.ID != 0 && old.RecurringDueOn != nil {
		before := rule.NextDueOn
		moved, err := unpayRecurring(ctx, tx, rule, *old.RecurringDueOn)
		if err != nil {
			return err
		}
		if moved {
			if err := Audit(ctx, tx, householdID, m.ID, "recurring_rule.unpay", rule.ID,
				map[string]string{"nextDueOn": before.Format(time.DateOnly)},
				map[string]string{"nextDueOn": old.RecurringDueOn.Format(time.DateOnly)}); err != nil {
				return err
			}
		}
	}
	for _, r := range related {
		before, err := loadSnapshot(ctx, tx, r)
		if err != nil {
			return err
		}
		if err := Audit(ctx, tx, householdID, m.ID, "transaction.delete", r.ID, before, nil); err != nil {
			return err
		}
	}
	snap, err := loadSnapshot(ctx, tx, old)
	if err != nil {
		return err
	}
	before, err := withReceiptItems(ctx, tx, old, snap)
	if err != nil {
		return err
	}
	// A sealed expense (only its author deletes it): its real category,
	// note and date are kept in audit_log.hidden — the full copy.
	var hidden *secretDetails
	if d, ok, err := secretOf(ctx, tx, old); err != nil {
		return err
	} else if ok {
		hidden = &d
	}
	if err := auditSecret(ctx, tx, householdID, m.ID, "transaction.delete", id, before, nil, hidden, nil); err != nil {
		return err
	}
	// The fees' postings as well (the fee rows go by the cascade): cascaded,
	// they would leave past deletePostings, which batchBalances relies on.
	ids := []int64{id}
	for _, r := range related {
		ids = append(ids, r.ID)
	}
	if err := deletePostings(ctx, tx, householdID, ids...); err != nil {
		return err
	}
	n, err := tx.DeleteTransaction(ctx, db.DeleteTransactionParams{ID: id, HouseholdID: householdID})
	if err == nil && n != 1 {
		return access.ErrNotFound
	}
	if err != nil {
		return err
	}
	if err := checkBalances(ctx, tx, householdID, "transactionId", accounts...); err != nil {
		return err
	}
	for _, d := range debts {
		if err := checkDebt(ctx, tx, d, "transactionId"); err != nil {
			return err
		}
	}
	return nil
}
