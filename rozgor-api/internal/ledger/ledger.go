// Package ledger owns accounts, categories and transactions. It is the only
// package that writes `transactions` and `postings`; the HTTP API and the bot
// both go through Service.
//
// Every Service method runs in one store.WithUser transaction: the caller's
// membership and role are checked first (access package), all ids in the
// input are resolved inside the caller's household (another household's id is
// ErrNotFound), and the database's deferred ledger checks run at commit.
//
// Money is int64 minor units throughout; balances and totals are computed from
// postings, per currency, never mixing currencies.
package ledger

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Transaction types.
const (
	TypeExpense    = "expense"
	TypeIncome     = "income"
	TypeTransfer   = "transfer"
	TypeOpening    = "opening"
	TypeAdjustment = "adjustment"
	// 2-bosqich: movements of an external debt (see migrations/0003_debts.sql).
	TypeDebtOut    = "debt_out"    // account −S, debt +S
	TypeDebtIn     = "debt_in"     // account +S, debt −S
	TypeDebtCharge = "debt_charge" // category ±S, debt ∓S (no account)
	// TypeDebtOpening is the opening balance of an external debt (a debt from
	// before the app was used): debt ±S, equity ∓S, no account, no category.
	// It never moves money and is neither expense nor income.
	TypeDebtOpening = "debt_opening"
)

// Confirmation states of a transaction.
const (
	ConfirmNone      = "none"
	ConfirmPending   = "pending"
	ConfirmConfirmed = "confirmed"
	ConfirmRejected  = "rejected"
)

// Internal debt links (NewTransaction.InternalDebt).
const (
	InternalLend  = "lend"
	InternalRepay = "repay"
)

// Debt kinds and directions.
const (
	DebtExternal = "external"
	DebtInternal = "internal"
	DebtLent     = "lent"
	DebtBorrowed = "borrowed"
)

var purposes = map[string]bool{"household": true, "allowance": true, "gift": true, "other": true}

// isDebtType reports whether typ is a movement of an external debt.
func isDebtType(typ string) bool {
	return typ == TypeDebtOut || typ == TypeDebtIn || typ == TypeDebtCharge || typ == TypeDebtOpening
}

// hasAccount reports whether a transaction of type typ posts to an account
// (every type except debt_charge and debt_opening).
func hasAccount(typ string) bool { return typ != TypeDebtCharge && typ != TypeDebtOpening }

// Sources of a transaction.
const (
	SourceApp    = "app"
	SourceBot    = "bot"
	SourceSystem = "system"
)

// Posting legs.
const (
	LegAccount  = "account"
	LegCategory = "category"
	LegEquity   = "equity"
	LegTrading  = "trading"
	LegDebt     = "debt"
)

// MaxAmountMinor bounds every single amount (also the signed amount of an
// opening or adjustment): 10^13 minor units, the same bound as
// quickentry.MaxAmount (100 billion soʻm).
const MaxAmountMinor int64 = 10_000_000_000_000

// MaxBalanceMinor bounds every account balance (±). A write that would leave
// a balance outside it is rejected with out_of_range. Every balance is then
// an exact integer in JavaScript (2^53 ≈ 9.007·10^15), and sums over a
// household's accounts stay far inside int64.
const MaxBalanceMinor int64 = 9_000_000_000_000_000

// MaxFuture is how far in the future occurredAt may lie.
const MaxFuture = 24 * time.Hour

// MaxNoteRunes is the note length limit (characters).
const MaxNoteRunes = 500

// Service implements the ledger on top of the store.
type Service struct {
	Store *store.Store
	Now   func() time.Time // nil: time.Now
	// Receipts fetches a receipt's content on the user's request (nil: off,
	// the user types the amount). See receipts.go.
	Receipts ReceiptSource
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// withUser runs fn under RLS and classifies commit-time database errors.
func (s *Service) withUser(ctx context.Context, userID int64, fn func(tx *store.Tx) error) error {
	return access.Classify(ctx, s.Store.WithUser(ctx, userID, fn))
}

// Account is the contract's Account schema.
type Account struct {
	ID            int64     `json:"id"`
	Name          string    `json:"name"`
	Type          string    `json:"type"`
	Currency      string    `json:"currency"`
	OwnerMemberID *int64    `json:"ownerMemberId"`
	CardLast4     *string   `json:"cardLast4"`
	BalanceMinor  int64     `json:"balanceMinor"`
	SortOrder     int32     `json:"sortOrder"`
	AllowNegative bool      `json:"allowNegative"`
	Archived      bool      `json:"archived"`
	CreatedAt     time.Time `json:"createdAt"`
	// ReconciledUntil is the latest instant of the account's reconciled
	// checkpoints (reconcile.go); nil when none is.
	ReconciledUntil *time.Time `json:"reconciledUntil"`
}

// Category is the contract's Category schema.
type Category struct {
	ID        int64   `json:"id"`
	Kind      string  `json:"kind"`
	ParentID  *int64  `json:"parentId"`
	Name      string  `json:"name"`
	Icon      string  `json:"icon"`
	SystemKey *string `json:"systemKey"`
	SortOrder int32   `json:"sortOrder"`
	Archived  bool    `json:"archived"`
}

// Transaction is the contract's Transaction schema.
type Transaction struct {
	ID              int64     `json:"id"`
	Type            string    `json:"type"`
	OccurredAt      time.Time `json:"occurredAt"`
	AmountMinor     int64     `json:"amountMinor"`
	Currency        string    `json:"currency"`
	AccountID       *int64    `json:"accountId"` // nil only for debt_charge and debt_opening
	ToAccountID     *int64    `json:"toAccountId"`
	ToAmountMinor   *int64    `json:"toAmountMinor"`
	ToCurrency      *string   `json:"toCurrency"`
	CategoryID      *int64    `json:"categoryId"`
	MemberID        int64     `json:"memberId"`
	Note            string    `json:"note"`
	Source          string    `json:"source"`
	CreatedBy       int64     `json:"createdBy"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
	DebtID          *int64    `json:"debtId"`
	DebtDeltaMinor  *int64    `json:"debtDeltaMinor"`
	RelatedID       *int64    `json:"relatedId"`
	Purpose         *string   `json:"purpose"`
	ConfirmStatus   string    `json:"confirmStatus"`
	ConfirmMemberID *int64    `json:"confirmMemberId"`
	// 3-bosqich: the utility service a payment is linked to, and the
	// recurring rule (with the due date it was recorded for).
	UtilityServiceID *int64 `json:"utilityServiceId"`
	// UtilityPeriod is the month (YYYY-MM) the linked payment is for; nil
	// exactly when UtilityServiceID is.
	UtilityPeriod   *string    `json:"utilityPeriod"`
	RecurringRuleID *int64     `json:"recurringRuleId"`
	RecurringDueOn  *time.Time `json:"-"` // civil date; not part of the API contract
	// ReceiptRef (6-bosqich): the fiscal receipt an expense was recorded from.
	ReceiptRef *string `json:"receiptRef"`
	// ReceiptURL is the receipt's link on the tax site, built by the server
	// from ReceiptRef on the fixed host; nil without a receipt.
	ReceiptURL *string `json:"receiptUrl"`
	// Secret: a sealed secret expense (secret.go). Its CategoryID is the
	// household's "Sirli xarajat" category and its Note is empty — except for
	// its author in the app's transaction views (ShowOwnSecrets), who gets the
	// real ones and SecretUntil.
	Secret bool `json:"secret"`
	// SecretUntil is the household-local date (YYYY-MM-DD) a secret expense
	// opens to everyone; set only for its author, nil otherwise.
	SecretUntil *string `json:"secretUntil"`
	// HasReceiptItems (receipts only, in the answers of getTransaction,
	// createTransaction and updateTransaction): lines are stored with it, so
	// listReceiptItems is worth calling. Absent elsewhere (lists).
	HasReceiptItems *bool `json:"hasReceiptItems,omitempty"`
	// Reconciled: the transaction's reconciliation marks (reconcile.go),
	// filled by present; every other answer carries an empty list
	// (forMember). The audit snapshots leave it null: the marks are not part
	// of the transaction.
	Reconciled []ReconciledMark `json:"reconciled"`
	// Balances: per-account post-transaction balances and stated/verified
	// status (balances.go), filled by present; audit snapshots leave it nil.
	Balances []TransactionAccountBalance `json:"balances"`
}

// Account returns the account id, 0 for a debt_charge or debt_opening (which have none).
func (t Transaction) Account() int64 {
	if t.AccountID == nil {
		return 0
	}
	return *t.AccountID
}

// Posting is one double-entry line (also the shape written to audit_log).
type Posting struct {
	Leg         string `json:"leg"`
	AccountID   *int64 `json:"accountId,omitempty"`
	CategoryID  *int64 `json:"categoryId,omitempty"`
	AmountMinor int64  `json:"amountMinor"`
	Currency    string `json:"currency"`
	DebtID      *int64 `json:"debtId,omitempty"`
}

func accountFrom(id int64, name, typ, currency string, owner *int64, last4 *string, sort int32, allowNeg bool, archived *time.Time, created time.Time, balance int64) Account {
	return Account{
		ID: id, Name: name, Type: typ, Currency: currency, OwnerMemberID: owner, CardLast4: last4,
		BalanceMinor: balance, SortOrder: sort, AllowNegative: allowNeg, Archived: archived != nil, CreatedAt: created.UTC(),
	}
}

func categoryFrom(c db.Category) Category {
	return Category{
		ID: c.ID, Kind: c.Kind, ParentID: c.ParentID, Name: c.Name, Icon: c.Icon,
		SystemKey: c.SystemKey, SortOrder: c.SortOrder, Archived: c.ArchivedAt != nil,
	}
}

func transactionFrom(t db.Transaction) Transaction {
	return Transaction{
		ID: t.ID, Type: t.Type, OccurredAt: t.OccurredAt.UTC(), AmountMinor: t.AmountMinor,
		Currency: t.Currency, AccountID: t.AccountID, ToAccountID: t.ToAccountID,
		ToAmountMinor: t.ToAmountMinor, ToCurrency: t.ToCurrency, CategoryID: t.CategoryID,
		MemberID: t.MemberID, Note: t.Note, Source: t.Source, CreatedBy: t.CreatedBy,
		CreatedAt: t.CreatedAt.UTC(), UpdatedAt: t.UpdatedAt.UTC(),
		DebtID: t.DebtID, DebtDeltaMinor: t.DebtDeltaMinor, RelatedID: t.RelatedID, Purpose: t.Purpose,
		ConfirmStatus: t.ConfirmStatus, ConfirmMemberID: t.ConfirmMemberID,
		UtilityServiceID: t.UtilityServiceID, UtilityPeriod: periodString(t.UtilityPeriod),
		RecurringRuleID: t.RecurringRuleID, RecurringDueOn: t.RecurringDueOn,
		ReceiptRef: t.ReceiptRef, ReceiptURL: ReceiptURL(t.ReceiptRef),
	}
}

func postingFrom(p db.Posting) Posting {
	return Posting{Leg: p.Leg, AccountID: p.AccountID, CategoryID: p.CategoryID, AmountMinor: p.AmountMinor, Currency: p.Currency, DebtID: p.DebtID}
}

// ── Audit ───────────────────────────────────────────────────────────────────

// Audit writes one audit_log row as actor; before/after are JSON-encoded
// (nil stays NULL). The household and member packages use it too.
func Audit(ctx context.Context, tx *store.Tx, householdID, actorMemberID int64, action string, entityID int64, before, after any) error {
	enc := func(v any) ([]byte, error) {
		if v == nil {
			return nil, nil
		}
		return json.Marshal(v)
	}
	b, err := enc(before)
	if err != nil {
		return err
	}
	a, err := enc(after)
	if err != nil {
		return err
	}
	var actor *int64
	if actorMemberID > 0 {
		actor = &actorMemberID
	}
	return tx.InsertAudit(ctx, db.InsertAuditParams{
		HouseholdID: householdID, ActorMemberID: actor, Action: action,
		EntityID: &entityID, Before: b, After: a,
	})
}

// ── Shared validation ───────────────────────────────────────────────────────

// CleanText trims s and validates it as a single-line name of at most max
// characters; reason is "" when valid.
func CleanText(s string, max int) (clean, reason string) {
	if httpx.HasControl(s) {
		return "", httpx.ReasonInvalid
	}
	clean = strings.TrimSpace(s)
	switch n := utf8.RuneCountInString(clean); {
	case n == 0:
		return "", httpx.ReasonRequired
	case n > max:
		return "", httpx.ReasonTooLong
	}
	return clean, ""
}

// cleanNote trims a note; newlines and tabs are allowed, other controls are not.
func cleanNote(s string) (string, string) { return cleanMultiline(s, MaxNoteRunes) }

// CleanNote trims a multi-line note of at most max characters (newlines and
// tabs allowed, other controls not); reason is "" when valid. The utility
// package uses it for its notes.
func CleanNote(s string, max int) (clean, reason string) { return cleanMultiline(s, max) }

// cleanMultiline is cleanNote with another length limit.
func cleanMultiline(s string, max int) (string, string) {
	if !utf8.ValidString(s) {
		return "", httpx.ReasonInvalid
	}
	for _, r := range s {
		if r != '\n' && r != '\t' && (r < 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0)) {
			return "", httpx.ReasonInvalid
		}
	}
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > max {
		return "", httpx.ReasonTooLong
	}
	return s, ""
}

func validCurrency(c string) bool {
	if len(c) != 3 {
		return false
	}
	for i := range 3 {
		if c[i] < 'A' || c[i] > 'Z' {
			return false
		}
	}
	return true
}

func inRange(v int64) bool { return v >= -MaxAmountMinor && v <= MaxAmountMinor }

// ── Account balances ────────────────────────────────────────────────────────

// lockAccounts serialises balance-changing writes on the given accounts until
// the end of the transaction: every write that changes postings of an
// account (create, update, delete, adjust) takes this lock first, so a
// balance read after it (adjust, the range check) cannot be overtaken by a
// concurrent write. The locks are taken in ascending id order, which rules
// out deadlocks between writers that touch overlapping sets of accounts.
//
// Advisory locks rather than SELECT … FOR UPDATE: row locks on accounts need
// the accounts UPDATE policy, which a proxy (who may edit and delete
// transactions) does not have.
func lockAccounts(ctx context.Context, tx *store.Tx, ids ...int64) error {
	return xactLocks(ctx, tx, access.LockClassAccountBalance, ids)
}

// xactLocks takes the advisory locks of class for keys, each once, in
// ascending order.
func xactLocks(ctx context.Context, tx *store.Tx, class int32, keys []int64) error {
	keys = slices.Clone(keys)
	slices.Sort(keys)
	for _, k := range slices.Compact(keys) {
		if err := access.XactLock(ctx, tx, class, k); err != nil {
			return err
		}
	}
	return nil
}

const balancesOutOfRangeSQL = `
SELECT EXISTS (
  SELECT 1 FROM postings
  WHERE household_id = $1 AND account_id = ANY($2::bigint[])
  GROUP BY account_id
  HAVING abs(SUM(amount_minor)) > $3
)`

// checkBalances runs after a write (with the accounts locked): if any of the
// accounts' balances left ±MaxBalanceMinor, the write is rejected as field
// out_of_range (the transaction rolls back). Inside a batch that tracks all
// of the accounts it reads the tracked balances instead of the postings.
func checkBalances(ctx context.Context, tx *store.Tx, householdID int64, field string, ids ...int64) error {
	var bad bool
	if b := batchBalancesOf(ctx); b.tracks(ids) {
		for _, id := range ids {
			bad = bad || b[id] > MaxBalanceMinor || b[id] < -MaxBalanceMinor
		}
	} else if err := tx.Raw.QueryRow(ctx, balancesOutOfRangeSQL, householdID, ids, MaxBalanceMinor).Scan(&bad); err != nil {
		return err
	}
	if bad {
		return access.Invalid(field, access.ReasonOutOfRange)
	}
	return nil
}

// batchBalances are the balances of the accounts a batch has locked, read
// once and then moved by the batch's own writes: every write of postings goes
// through writePostings or deletePostings, which apply it here. Summing an
// account's postings after each operation, as a single write does, made a
// 1000-operation batch on an account with years of history take seconds per
// hundred operations. The batch's end checks them against the postings
// (reconcile), so a write that bypassed the two functions fails the batch
// rather than having passed a check on a wrong number. Only a batch carries
// them (withBatchBalances); nil tracks nothing.
type batchBalances map[int64]int64

type batchBalancesKey struct{}

func withBatchBalances(ctx context.Context, b batchBalances) context.Context {
	return context.WithValue(ctx, batchBalancesKey{}, b)
}

func batchBalancesOf(ctx context.Context) batchBalances {
	b, _ := ctx.Value(batchBalancesKey{}).(batchBalances)
	return b
}

const accountBalancesSQL = `
SELECT account_id, SUM(amount_minor)::bigint FROM postings
WHERE household_id = $1 AND account_id = ANY($2::bigint[])
GROUP BY account_id`

// readBalances returns the balances of the accounts ids (0 for an account
// without postings). The caller holds the accounts' locks.
func readBalances(ctx context.Context, tx *store.Tx, householdID int64, ids []int64) (batchBalances, error) {
	b := make(batchBalances, len(ids))
	for _, id := range ids {
		b[id] = 0
	}
	rows, err := tx.Raw.Query(ctx, accountBalancesSQL, householdID, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, balance int64
		if err := rows.Scan(&id, &balance); err != nil {
			return nil, err
		}
		b[id] = balance
	}
	return b, rows.Err()
}

// tracks reports whether all of ids are tracked.
func (b batchBalances) tracks(ids []int64) bool {
	if b == nil {
		return false
	}
	for _, id := range ids {
		if _, ok := b[id]; !ok {
			return false
		}
	}
	return true
}

// move applies a posting written (amount) or deleted (-amount) to its
// account, if tracked.
func (b batchBalances) move(accountID *int64, amount int64) {
	if accountID == nil {
		return
	}
	if v, ok := b[*accountID]; ok {
		b[*accountID] = v + amount
	}
}

// reconcile compares the tracked balances with the postings; a difference
// is a ledger bug (ErrLedgerInvariant: 500, the batch rolls back).
func (b batchBalances) reconcile(ctx context.Context, tx *store.Tx, householdID int64) error {
	actual, err := readBalances(ctx, tx, householdID, slices.Collect(maps.Keys(b)))
	if err != nil {
		return err
	}
	for id, v := range b {
		if actual[id] != v {
			return fmt.Errorf("ledger: batch tracked balance %d of account %d, its postings sum to %d: %w", v, id, actual[id], access.ErrLedgerInvariant)
		}
	}
	return nil
}

// headerAccounts are the accounts a header posts to (none for debt_charge and debt_opening).
func headerAccounts(h header) []int64 {
	var out []int64
	if h.AccountID != 0 {
		out = append(out, h.AccountID)
	}
	if h.ToAccountID != nil {
		out = append(out, *h.ToAccountID)
	}
	return out
}

// rowAccounts are the accounts a stored transaction posts to.
func rowAccounts(t db.Transaction) []int64 {
	var out []int64
	if t.AccountID != nil {
		out = append(out, *t.AccountID)
	}
	if t.ToAccountID != nil {
		out = append(out, *t.ToAccountID)
	}
	return out
}
