// Package access resolves the caller's membership in a household, checks the
// role table of the API contract, and defines the domain errors shared by the
// ledger and household packages (with their mapping onto the HTTP contract).
//
// Role checks happen here, up front, so a forbidden action is a clean 403;
// row-level security in the database remains the second line of defence.
package access

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Roles.
const (
	RoleOwner  = "owner"
	RoleAdult  = "adult"
	RoleChild  = "child"
	RoleViewer = "viewer"
	RoleProxy  = "proxy"
)

// Permission is one row of the contract's role table.
type Permission int

const (
	ReadLedger        Permission = iota // accounts, categories, transactions, summary
	WriteTransactions                   // create, edit, delete transactions
	ManageLedger                        // accounts and categories
	ManageHousehold                     // members, invites, household settings

	// 6-bosqich (bolalar rejimi): the operations a child may also call, for
	// its own wallet only. A child passes these checks, and every service that
	// uses them restricts a child to the accounts it owns (Membership.IsChild);
	// row-level security (the *_child_* policies) is the second line.
	ReadWallet  // ReadLedger, or a child: its own accounts, their transactions, summary, goals
	WriteWallet // WriteTransactions, or a child: plain transactions inside its own wallet
	ManageGoals // goals: owner, adult, or a child for a goal on its own account

	// Ekspert rejim: applyTransactionBatch, its own row of the role table
	// (owner and adult only; a batch may also edit opening and adjustment
	// transactions).
	BatchTransactions
	// StatementRules: the note rules of the bank statement tool
	// (…/statement-rules), its own row of the role table — reading and
	// writing, owner and adult only.
	StatementRules
)

var allowed = map[Permission]map[string]bool{
	ReadLedger:        {RoleOwner: true, RoleAdult: true, RoleProxy: true, RoleViewer: true},
	WriteTransactions: {RoleOwner: true, RoleAdult: true, RoleProxy: true},
	ManageLedger:      {RoleOwner: true, RoleAdult: true},
	ManageHousehold:   {RoleOwner: true},
	ReadWallet:        {RoleOwner: true, RoleAdult: true, RoleProxy: true, RoleViewer: true, RoleChild: true},
	WriteWallet:       {RoleOwner: true, RoleAdult: true, RoleProxy: true, RoleChild: true},
	ManageGoals:       {RoleOwner: true, RoleAdult: true, RoleChild: true},
	BatchTransactions: {RoleOwner: true, RoleAdult: true},
	StatementRules:    {RoleOwner: true, RoleAdult: true},
}

// RolesWith lists the roles that grant p, sorted: for SQL run on the system
// path that must pick the same memberships as Can (role = ANY($n)).
func RolesWith(p Permission) []string {
	return slices.Sorted(maps.Keys(allowed[p]))
}

// IsChild reports whether the membership is a child's (bolalar rejimi): it
// sees and changes only its own wallet.
func (m Membership) IsChild() bool { return m.Role == RoleChild }

// Membership is the caller's active membership in one household.
type Membership struct {
	ID            int64 // member id (memberships.id)
	HouseholdID   int64
	UserID        int64
	Role          string
	HouseholdName string
	BaseCurrency  string
	Timezone      string
}

// Can reports whether the membership's role grants p.
func (m Membership) Can(p Permission) bool { return allowed[p][m.Role] }

// Require returns ErrForbidden unless the role grants p.
func (m Membership) Require(p Permission) error {
	if !m.Can(p) {
		return ErrForbidden
	}
	return nil
}

// Load returns the caller's active membership in householdID, or ErrNotFound
// when the household does not exist, is archived or the caller is not a member.
func Load(ctx context.Context, tx *store.Tx, userID, householdID int64) (Membership, error) {
	uid := userID
	r, err := tx.GetMyMembership(ctx, db.GetMyMembershipParams{HouseholdID: householdID, UserID: &uid})
	if errors.Is(err, pgx.ErrNoRows) {
		return Membership{}, ErrNotFound
	}
	if err != nil {
		return Membership{}, err
	}
	return Membership{
		ID: r.ID, HouseholdID: householdID, UserID: userID, Role: r.Role,
		HouseholdName: r.HouseholdName, BaseCurrency: r.BaseCurrency, Timezone: r.Timezone,
	}, nil
}

// LoadFor is Load followed by Require(p).
func LoadFor(ctx context.Context, tx *store.Tx, userID, householdID int64, p Permission) (Membership, error) {
	m, err := Load(ctx, tx, userID, householdID)
	if err != nil {
		return m, err
	}
	return m, m.Require(p)
}

// Domain errors.
var (
	// ErrNotFound: the resource does not exist or belongs to another household.
	ErrNotFound = errors.New("not found")
	// ErrForbidden: the caller's role does not allow the action.
	ErrForbidden = errors.New("forbidden")
	// ErrArchived: a new reference to an archived account, category or
	// counterparty, or a change to a closed debt. The concrete error is an
	// *ArchivedError naming the field (Archived).
	ErrArchived = errors.New("archived")
	// ErrCurrencyMismatch: a cross-currency transfer without toAmountMinor.
	ErrCurrencyMismatch = errors.New("currency mismatch")
	// ErrLastOwner: the change would leave the household without an owner.
	ErrLastOwner = errors.New("last owner")
	// ErrConflict: the request contradicts stored state, e.g. a clientId that
	// was already used for a different transaction.
	ErrConflict = errors.New("conflict")
	// ErrLimitReached: a household limit (accounts, categories, members,
	// invites) is exhausted. The concrete error is a *LimitError.
	ErrLimitReached = errors.New("limit reached")
	// ErrLedgerInvariant: the database rejected a ledger write at commit. It
	// means a bug in internal/ledger and is never retried or hidden.
	ErrLedgerInvariant = errors.New("ledger invariant violated")
	// ErrDuplicateReceipt: the fiscal receipt is already recorded in the
	// household (6-bosqich). The concrete error is a *DuplicateReceiptError.
	ErrDuplicateReceipt = errors.New("duplicate receipt")
	// ErrCheckpointExists: the account already has a checkpoint at that
	// instant (409 checkpoint_exists).
	ErrCheckpointExists = errors.New("checkpoint exists")
)

// BalanceMismatchError: a checkpoint's interval does not add up — its ledger
// change is not the stated one — so it cannot be reconciled; nothing was
// written. It maps to 409 balance_mismatch with the three numbers.
type BalanceMismatchError struct {
	LedgerDeltaMinor int64
	StatedDeltaMinor int64
	DiffMinor        int64
}

func (e *BalanceMismatchError) Error() string { return "balance mismatch" }

// RuleExistsError: an edit would make a statement rule equal to another rule
// of the household (the same account scope, kind, match and text); nothing was
// written. It maps to 409 rule_exists with details.ruleId, the other rule.
type RuleExistsError struct {
	RuleID int64
}

func (e *RuleExistsError) Error() string { return "rule exists" }

// ItemsChangedError: shopping list items a request named are no longer what
// the caller saw — gone from the list (recorded, cleared or deleted by
// someone else meanwhile) or, for clearing, not bought; nothing was written.
// It maps to 409 items_changed with details.itemIds, the offending ids.
type ItemsChangedError struct {
	ItemIDs []int64
}

func (e *ItemsChangedError) Error() string { return "items changed" }

// DuplicateReceiptError is ErrDuplicateReceipt; TransactionID is the
// transaction that recorded the receipt when the caller can see it (nil
// otherwise: its existence is all that is revealed).
type DuplicateReceiptError struct {
	TransactionID *int64
}

func (e *DuplicateReceiptError) Error() string { return "duplicate receipt" }

func (e *DuplicateReceiptError) Is(target error) bool { return target == ErrDuplicateReceipt }

// ReasonBalanceChanged is the reason of a BalanceChangedError's conflict.
const ReasonBalanceChanged = "balance_changed"

// BalanceChangedError: an account's balance is no longer the one the user
// decided an adjustment on (ledger.AdjustOptions.Expected); nothing was
// written. It is ErrConflict with ReasonBalanceChanged (what the bot checks)
// and maps to 409 balance_changed with details.balanceMinor, the balance
// now.
type BalanceChangedError struct {
	BalanceMinor int64
}

func (e *BalanceChangedError) Error() string { return "conflict: " + ReasonBalanceChanged }

func (e *BalanceChangedError) Unwrap() error { return &ConflictError{Reason: ReasonBalanceChanged} }

// ArchivedError is ErrArchived for one request field: debtId (a closed
// debt), accountId / toAccountId (an archived account), categoryId,
// counterpartyId, parentId. It maps to 422 archived with details.fields
// {field: "archived"}.
type ArchivedError struct {
	Field string
}

func (e *ArchivedError) Error() string { return "archived: " + e.Field }

func (e *ArchivedError) Is(target error) bool { return target == ErrArchived }

// ConflictError is ErrConflict with a reason (details.reason of the 409),
// e.g. why a household cannot leave a circle.
type ConflictError struct {
	Reason string
}

func (e *ConflictError) Error() string { return "conflict: " + e.Reason }

func (e *ConflictError) Is(target error) bool { return target == ErrConflict }

// Conflict returns ErrConflict with reason.
func Conflict(reason string) error { return &ConflictError{Reason: reason} }

// ReasonRetry (details.reason of a 409 conflict): the request met concurrent
// work it could not wait out — the database aborted it to resolve a lock
// conflict, or it did not get its turn or its locks in time. Nothing was
// written; the same request can be sent again.
const ReasonRetry = "retry"

// Aborted reports whether the database aborted the transaction to resolve a
// lock conflict: a deadlock (40P01) or a serialization failure (40001).
func Aborted(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && (pgErr.Code == "40P01" || pgErr.Code == "40001")
}

// RetryIfAborted turns an error that Aborted reports into
// Conflict(ReasonRetry), logged as what with args; other errors pass
// unchanged.
func RetryIfAborted(ctx context.Context, err error, what string, args ...any) error {
	if !Aborted(err) {
		return err
	}
	slog.WarnContext(ctx, what+" aborted by the database, the client may retry", append(args, "error", err)...)
	return Conflict(ReasonRetry)
}

// Archived returns ErrArchived for field.
func Archived(field string) error { return &ArchivedError{Field: field} }

// ValidationError carries per-field reasons (details.fields of the contract).
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string { return "validation failed" }

// Invalid builds a ValidationError for one field.
func Invalid(field, reason string) *ValidationError {
	return &ValidationError{Fields: map[string]string{field: reason}}
}

// Fields collects validation reasons; Err returns nil when there are none.
type Fields map[string]string

// Set records reason for field unless one is already recorded.
func (f Fields) Set(field, reason string) {
	if _, ok := f[field]; !ok {
		f[field] = reason
	}
}

// Err returns the collected reasons as a *ValidationError, or nil.
func (f Fields) Err() error {
	if len(f) == 0 {
		return nil
	}
	return &ValidationError{Fields: maps.Clone(f)}
}

// Constraint names raised by the database's deferred checks.
const (
	constraintKeepOwner      = "memberships_keep_an_owner"
	constraintPostingsZero   = "ledger_postings_balance"
	constraintHeaderPostings = "ledger_header_matches_postings"
	constraintPostingShape   = "ledger_posting_shape"
	constraintDebtLink       = "ledger_debt_link"
	constraintSecretShape    = "secret_expense_shape" // migrations/0010_secret_expense.sql
)

// Classify turns database errors with a domain meaning into domain errors:
// the last-owner trigger becomes ErrLastOwner; a ledger invariant violation
// becomes ErrLedgerInvariant (wrapping the original) and is logged loudly.
func Classify(ctx context.Context, err error) error {
	var pgErr *pgconn.PgError
	if err == nil || !errors.As(err, &pgErr) {
		return err
	}
	if pgErr.Code == "42501" {
		// insufficient_privilege: a row-level security policy (or the
		// confirmation guard) refused a write the Go checks let through —
		// typically a race (an account's owner or the caller's role changed
		// during the request). The database stopped it; the caller gets 403.
		slog.WarnContext(ctx, "write refused by the database's access rules", "message", pgErr.Message)
		return errors.Join(ErrForbidden, err)
	}
	switch pgErr.ConstraintName {
	case constraintKeepOwner:
		return ErrLastOwner
	case constraintPostingsZero, constraintHeaderPostings, constraintPostingShape, constraintDebtLink, constraintSecretShape:
		slog.ErrorContext(ctx, "LEDGER INVARIANT VIOLATED: this is a bug in internal/ledger",
			"constraint", pgErr.ConstraintName, "message", pgErr.Message)
		return errors.Join(ErrLedgerInvariant, err)
	}
	return err
}

// Field reasons used across packages in addition to the httpx ones.
const (
	ReasonOutOfRange = "out_of_range"
	ReasonNotAllowed = "not_allowed"
	ReasonArchived   = "archived" // details.fields of a 422 archived
	// ReasonNotFound: an id in the request body that the caller cannot see
	// (a child naming an account outside its wallet: 422, not 404).
	ReasonNotFound = "not_found"
	// ReasonUnrecognized: smart entry could not read the text (6-bosqich).
	ReasonUnrecognized = "unrecognized"
)

// HTTP maps a domain error onto the API error contract; other errors pass
// through (and become 500 in httpx.WriteError).
func HTTP(err error) error {
	var (
		ve *ValidationError
		bc *BalanceChangedError
		bm *BalanceMismatchError
		re *RuleExistsError
		ic *ItemsChangedError
	)
	switch {
	case err == nil:
		return nil
	case errors.As(err, &ve):
		return httpx.Validation(ve.Fields)
	case errors.Is(err, ErrNotFound):
		return httpx.NotFound()
	case errors.Is(err, ErrForbidden):
		return httpx.Forbidden()
	case errors.Is(err, ErrArchived):
		e := httpx.E(http.StatusUnprocessableEntity, httpx.CodeArchived)
		var ae *ArchivedError
		if errors.As(err, &ae) && ae.Field != "" {
			e.Details = map[string]any{"fields": map[string]any{ae.Field: ReasonArchived}}
		}
		return e
	case errors.Is(err, ErrCurrencyMismatch):
		return httpx.E(http.StatusUnprocessableEntity, httpx.CodeCurrencyMismatch)
	case errors.Is(err, ErrLastOwner):
		return httpx.E(http.StatusConflict, httpx.CodeLastOwner)
	case errors.As(err, &bc):
		e := httpx.E(http.StatusConflict, httpx.CodeBalanceChanged)
		e.Details = map[string]any{"balanceMinor": bc.BalanceMinor}
		return e
	case errors.As(err, &bm):
		e := httpx.E(http.StatusConflict, httpx.CodeBalanceMismatch)
		e.Details = map[string]any{
			"ledgerDeltaMinor": bm.LedgerDeltaMinor, "statedDeltaMinor": bm.StatedDeltaMinor, "diffMinor": bm.DiffMinor,
		}
		return e
	case errors.Is(err, ErrCheckpointExists):
		return httpx.E(http.StatusConflict, httpx.CodeCheckpointExists)
	case errors.As(err, &re):
		e := httpx.E(http.StatusConflict, httpx.CodeRuleExists)
		e.Details = map[string]any{"ruleId": re.RuleID}
		return e
	case errors.As(err, &ic):
		e := httpx.E(http.StatusConflict, httpx.CodeItemsChanged)
		e.Details = map[string]any{"itemIds": ic.ItemIDs}
		return e
	case errors.Is(err, ErrConflict):
		e := httpx.E(http.StatusConflict, httpx.CodeConflict)
		var ce *ConflictError
		if errors.As(err, &ce) && ce.Reason != "" {
			e.Details = map[string]any{"reason": ce.Reason}
		}
		return e
	case errors.Is(err, ErrLimitReached):
		e := httpx.E(http.StatusConflict, httpx.CodeLimitReached)
		var le *LimitError
		if errors.As(err, &le) {
			e.Message = httpx.Message(httpx.CodeLimitReached + "." + le.Kind)
			// details.limit names the limit that was hit (a goal with a new
			// account may hit "accounts", not "goals").
			e.Details = map[string]any{"limit": le.Kind, "max": le.Max}
		}
		return e
	case errors.Is(err, ErrDuplicateReceipt):
		e := httpx.E(http.StatusConflict, httpx.CodeDuplicateReceipt)
		var de *DuplicateReceiptError
		if errors.As(err, &de) && de.TransactionID != nil {
			e.Details = map[string]any{"transactionId": *de.TransactionID}
		}
		return e
	case errors.Is(err, ErrLedgerInvariant):
		e := httpx.E(http.StatusInternalServerError, httpx.CodeInternal)
		e.Err = err
		return e
	}
	return err
}

// PathID parses a positive int64 path value; anything else is ErrNotFound.
func PathID(r *http.Request, name string) (int64, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 64)
	if err != nil || id <= 0 {
		return 0, ErrNotFound
	}
	return id, nil
}
