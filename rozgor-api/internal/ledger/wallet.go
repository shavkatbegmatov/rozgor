package ledger

import (
	"context"
	"errors"
	"hash/fnv"
	"strconv"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/quickentry"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/smartentry"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// ── Bolalar rejimi (6-bosqich) ──────────────────────────────────────────────
//
// A child (access.RoleChild) sees and changes only its own wallet: the
// accounts whose owner is its membership. The Go checks here give the
// contract's status codes; the *_child_* policies of migrations/0007_kids.sql
// enforce the same in the database:
//
//   - reads: accounts, transactions and summary are restricted to the wallet
//     (explicitly in the queries, and by RLS);
//   - writes: only expense, income and a transfer between its own accounts,
//     for itself, without debt, utility, recurring or fee links (403);
//     an account outside the wallet named in the body is 422 not_found;
//   - edits and deletes: only transactions it recorded itself (403).

// Wallet is the set of a child's own account ids. It is nil for every other
// role, and a nil Wallet restricts nothing.
type Wallet map[int64]bool

// LoadWallet returns the wallet of a child membership (nil for other roles).
// The bot uses it to pick a child's account and show its balance.
func LoadWallet(ctx context.Context, tx *store.Tx, m access.Membership) (Wallet, error) {
	if !m.IsChild() {
		return nil, nil
	}
	id := m.ID
	ids, err := tx.ListWalletAccountIDs(ctx, db.ListWalletAccountIDsParams{HouseholdID: m.HouseholdID, MemberID: &id})
	if err != nil {
		return nil, err
	}
	w := make(Wallet, len(ids))
	for _, a := range ids {
		w[a] = true
	}
	return w, nil
}

// Restricted reports whether w limits the caller (a child's wallet).
func (w Wallet) Restricted() bool { return w != nil }

// Has reports whether account id is visible through w (always, when unrestricted).
func (w Wallet) Has(id int64) bool { return w == nil || w[id] }

func (w Wallet) hasPtr(id *int64) bool { return id != nil && w.Has(*id) }

// touches: the transaction posts to an account of the wallet (a child sees it).
func (w Wallet) touches(t db.Transaction) bool {
	return w == nil || w.hasPtr(t.AccountID) || w.hasPtr(t.ToAccountID)
}

// inside: every account of the transaction is in the wallet (a child may change it).
func (w Wallet) inside(t db.Transaction) bool {
	return w == nil || (w.hasPtr(t.AccountID) && (t.ToAccountID == nil || w.Has(*t.ToAccountID)))
}

// walletRef resolves an account named in a request body. For a child an
// account outside its wallet (another member's, or unknown) is 422
// field: not_found, as the contract says; for other roles it is accountRef.
func walletRef(ctx context.Context, tx *store.Tx, m access.Membership, w Wallet, id int64, field string) (db.GetAccountRefRow, error) {
	a, err := accountRef(ctx, tx, m.HouseholdID, id)
	if w.Restricted() && (errors.Is(err, access.ErrNotFound) || (err == nil && !w.Has(a.ID))) {
		return db.GetAccountRefRow{}, access.Invalid(field, access.ReasonNotFound)
	}
	return a, err
}

// childCreate checks what only a child is refused when recording: anything
// but expense, income and transfer; links to debts, utilities, recurring
// rules and fees; another member. Each is 403.
func childCreate(m access.Membership, in NewTransaction) error {
	if !m.IsChild() {
		return nil
	}
	switch {
	case in.Type != TypeExpense && in.Type != TypeIncome && in.Type != TypeTransfer:
		return access.ErrForbidden
	case in.DebtID != 0, in.InternalDebt != "", in.FeeMinor != 0,
		in.CashbackMinor != 0, in.CashbackAccountID != 0,
		in.UtilityServiceID != 0, in.UtilityPeriod != nil, in.UtilityOnce,
		in.RecurringRuleID != 0, in.RecurringDueOn != nil,
		in.SecretUntil != nil, // parents keep seeing what a child spends on
		in.StatedBalanceMinor != nil, in.ToStatedBalanceMinor != nil,
		in.StatedBalanceSource != "", in.VerifyBalance, in.ToVerifyBalance:
		return access.ErrForbidden
	case in.MemberID != nil && *in.MemberID != m.ID:
		return access.ErrForbidden
	}
	return nil
}

// childPatch is childCreate for an edit.
func childPatch(m access.Membership, p TransactionPatch) error {
	if !m.IsChild() {
		return nil
	}
	if p.DebtID != nil || p.InternalDebt.Set || p.UtilityServiceID.Set || p.UtilityPeriod != nil ||
		p.SecretUntil.Set || (p.MemberID != nil && *p.MemberID != m.ID) ||
		p.StatedBalanceMinor.Set || p.ToStatedBalanceMinor.Set || p.StatedBalanceSource != "" ||
		p.BalanceVerified != nil || p.ToBalanceVerified != nil {
		return access.ErrForbidden
	}
	return nil
}

// childChange: a child changes only plain transactions it recorded itself,
// entirely inside its wallet (a transfer a parent made to it is 403).
func childChange(m access.Membership, w Wallet, t db.Transaction) error {
	if !m.IsChild() {
		return nil
	}
	if t.CreatedBy != m.ID || !w.inside(t) ||
		(t.Type != TypeExpense && t.Type != TypeIncome && t.Type != TypeTransfer) {
		return access.ErrForbidden
	}
	return nil
}

// ── Chek havolasi ───────────────────────────────────────────────────────────

// ValidReceiptRef reports whether s is a receipt reference
// (transactions.receipt_ref): <terminal>:<number>:<YYYYMMDDHHMMSS>:<fiscal
// sign>, with ":epi" for an /epi link (smartentry.ParseRef).
func ValidReceiptRef(s string) bool {
	_, ok := smartentry.ParseRef(s)
	return ok
}

// ReceiptURL is the tax site's link of a stored receipt reference, rebuilt on
// the fixed host (never stored text); nil without a valid reference.
func ReceiptURL(ref *string) *string {
	if ref == nil {
		return nil
	}
	u, ok := smartentry.ReceiptURL(*ref)
	if !ok {
		return nil
	}
	return &u
}

// receiptLockKey folds (household, receipt) into the advisory lock key.
func receiptLockKey(householdID int64, ref string) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(strconv.FormatInt(householdID, 10) + ":" + ref))
	return int64(h.Sum64() & 0x7fffffff)
}

const constraintReceiptUnique = "transactions_receipt_uq"

// checkReceipt serialises the recording of ref in the household and refuses
// a receipt that is already recorded: with the transaction's id when the
// caller can see it. A recorded receipt the caller cannot see passes here
// and fails at the insert on the unique index (duplicateReceipt), which
// reveals nothing but its existence.
func checkReceipt(ctx context.Context, tx *store.Tx, householdID int64, ref string) error {
	if err := access.XactLock(ctx, tx, access.LockClassReceipt, receiptLockKey(householdID, ref)); err != nil {
		return err
	}
	id, err := tx.GetTransactionByReceipt(ctx, db.GetTransactionByReceiptParams{HouseholdID: householdID, ReceiptRef: &ref})
	if err == nil {
		return &access.DuplicateReceiptError{TransactionID: &id}
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	return err
}

// duplicateReceipt maps the unique violation of transactions_receipt_uq.
func duplicateReceipt(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraintReceiptUnique {
		return &access.DuplicateReceiptError{}
	}
	return err
}

// ReceiptRecorded reports whether ref is recorded in the caller's household
// at all, also when the transaction is not visible to the caller (a child
// scanning a receipt a parent recorded), and returns its id only when it is
// visible. The existence check is the one narrow step that runs as the
// connection owner (store.Tx.AsSystem): a single EXISTS bounded by the
// household id of m, which the caller's own membership was validated for
// under RLS. It reads nothing but that boolean.
func ReceiptRecorded(ctx context.Context, tx *store.Tx, m access.Membership, ref string) (recorded bool, visible *int64, err error) {
	id, err := tx.GetTransactionByReceipt(ctx, db.GetTransactionByReceiptParams{HouseholdID: m.HouseholdID, ReceiptRef: &ref})
	switch {
	case err == nil:
		return true, &id, nil
	case !errors.Is(err, pgx.ErrNoRows):
		return false, nil, err
	}
	err = tx.AsSystem(ctx, func() error {
		return tx.Raw.QueryRow(ctx,
			"SELECT EXISTS (SELECT 1 FROM transactions WHERE household_id = $1 AND receipt_ref = $2)",
			m.HouseholdID, ref).Scan(&recorded)
	})
	return recorded, nil, err
}

// ── Oʻrganilgan iboralar ────────────────────────────────────────────────────

// MaxPhraseRunes bounds a learned phrase (entry_aliases.phrase).
const MaxPhraseRunes = 60

// AliasPhrase is the key of a learned phrase: quickentry.Normalize of s (the
// form the bot stores). reason is "" when the phrase is usable.
func AliasPhrase(s string) (phrase, reason string) {
	if httpx.HasControl(s) {
		return "", httpx.ReasonInvalid
	}
	p := quickentry.Normalize(s)
	switch n := utf8.RuneCountInString(p); {
	case n == 0:
		return "", httpx.ReasonInvalid
	case n > MaxPhraseRunes:
		return "", httpx.ReasonTooLong
	}
	return p, ""
}

// LearnedCategory returns the category taught for phrase (already
// normalized) when it is of kind and still active; 0 otherwise. A read
// only: nothing is counted or written. RLS applies (a child, who cannot read
// entry_aliases, gets 0).
func LearnedCategory(ctx context.Context, tx *store.Tx, householdID int64, phrase, kind string) (int64, error) {
	if phrase == "" {
		return 0, nil
	}
	id, err := tx.GetEntryAlias(ctx, db.GetEntryAliasParams{HouseholdID: householdID, Phrase: phrase})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	c, err := categoryRef(ctx, tx, householdID, id)
	if errors.Is(err, access.ErrNotFound) {
		return 0, nil
	}
	if err != nil || c.Kind != kind || c.ArchivedAt != nil {
		return 0, err
	}
	return c.ID, nil
}

// forMember is t as m may see it: for a child the debt link (debtId,
// debtDeltaMinor) is hidden — debts are closed to it. The reconciliation
// marks are an empty list until present fills them (never for a child).
func forMember(m access.Membership, t Transaction) Transaction {
	if m.IsChild() {
		t.DebtID, t.DebtDeltaMinor = nil, nil
	}
	if t.Reconciled == nil {
		t.Reconciled = []ReconciledMark{}
	}
	if t.Balances == nil {
		t.Balances = []TransactionAccountBalance{}
	}
	return t
}

// raceHook, when set (tests), runs at a stage of a write ("insert" before a
// transaction's header is inserted, "update" before it is updated), so a
// test can change what the Go checks saw — an account's owner, a role —
// before the database applies its policies.
var raceHook func(stage string)

func testHook(stage string) {
	if raceHook != nil {
		raceHook(stage)
	}
}

// MaxPhrases bounds the learned phrases of a household (entry_aliases).
const MaxPhrases = 500

const evictPhrasesSQL = `
DELETE FROM entry_aliases
WHERE household_id = $1 AND phrase IN (
  SELECT phrase FROM entry_aliases WHERE household_id = $1
  ORDER BY updated_at DESC, phrase
  OFFSET $2
)`

// TeachPhrase learns phrase (already normalised: AliasPhrase) for
// categoryID in tx, and keeps at most MaxPhrases per household: the least
// recently used ones (by updated_at — a use counts, see UseEntryAlias) give
// way. Teachers of one household are serialised, so concurrent teaching
// cannot overshoot the bound.
func TeachPhrase(ctx context.Context, tx *store.Tx, householdID int64, phrase string, categoryID int64) error {
	if err := access.XactLock(ctx, tx, access.LockClassPhrases, householdID); err != nil {
		return err
	}
	if err := tx.UpsertEntryAlias(ctx, db.UpsertEntryAliasParams{HouseholdID: householdID, Phrase: phrase, CategoryID: categoryID}); err != nil {
		return err
	}
	_, err := tx.Raw.Exec(ctx, evictPhrasesSQL, householdID, MaxPhrases)
	return err
}
