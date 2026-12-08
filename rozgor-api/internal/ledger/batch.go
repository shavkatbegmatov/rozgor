package ledger

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// ── Ekspert rejim: several transactions in one database transaction ─────────

// MaxBatchOperations is the most operations one batch may carry (contract).
const MaxBatchOperations = 500

// BatchTimeout bounds one batch's database transaction. Past it the batch is
// rolled back, never committed, and answered with ErrBatchTimeout. It also
// bounds how long a batch keeps the household's single writes waiting for
// the rows and accounts it holds. The HTTP server's write timeout (30 s)
// leaves room for the answer.
const BatchTimeout = 20 * time.Second

// BatchLockTimeout is the batch's lock_timeout: the longest one statement of
// the batch waits for a lock (ErrBatchLockTimeout). A batch waiting for one
// lock holds all it took before (rows, accounts), so the household's single
// writes queue behind it; this lets it give way well before the deadline. It
// also bounds the wait on the server's side: the deadline is enforced by the
// client, which drops the connection, and the database does not notice a
// dropped connection while a backend waits for a lock — pgx's cancel request
// on the way out is best effort (a connection of its own). No other writer
// holds a household's ledger locks for seconds (single writes hold them for
// milliseconds, one batch runs at a time), so a wait this long means the
// batch should give way.
const BatchLockTimeout = 5 * time.Second

// Batch operation kinds (BatchOp.Op).
const (
	OpCreate = "create"
	OpUpdate = "update"
	OpDelete = "delete"
)

const (
	// ReasonDuplicate: a batch names the same transaction twice
	// (operations.<n>.id, n the second occurrence).
	ReasonDuplicate = "duplicate"
	// ReasonRetry: details.reason of every ErrBatch* conflict below.
	ReasonRetry = access.ReasonRetry
)

// ErrTransactionChanged: an operation's expectedUpdatedAt is not the version
// the transaction had when the batch began (409 transaction_changed).
var ErrTransactionChanged = fmt.Errorf("transaction changed since the client read it: %w", access.ErrConflict)

// A batch stopped by other work or by time is ErrConflict with ReasonRetry
// (409 conflict, details.reason retry): nothing of it was written, and the
// same request can be sent again. The names tell the cases apart in logs and
// tests; the client sees one answer.
var (
	// ErrBatchBusy: another batch of the household is being applied; this
	// one did not start.
	ErrBatchBusy = retryLater("another transaction batch of the household is being applied")
	// ErrBatchTimeout: the batch did not finish within BatchTimeout.
	ErrBatchTimeout = retryLater("the transaction batch did not finish in time")
	// ErrBatchLockTimeout: a statement of the batch waited longer than
	// BatchLockTimeout for a lock.
	ErrBatchLockTimeout = retryLater("the transaction batch waited too long for a lock")
	// ErrBatchAborted: the database aborted the batch to resolve a lock
	// conflict (access.Aborted: a deadlock, a serialization failure).
	ErrBatchAborted = retryLater("the database aborted the transaction batch")
)

func retryLater(what string) error { return fmt.Errorf("%s: %w", what, access.Conflict(ReasonRetry)) }

// errBatchDeadline is the cause (context.Cause) of a batch context that
// reached its deadline.
var errBatchDeadline = errors.New("transaction batch deadline")

// Test seams (export_test.go).
var (
	batchTimeout     = BatchTimeout
	batchLockTimeout = BatchLockTimeout
	// batchHook, when set, runs with the batch's context after its last
	// statement, right before the check that keeps a batch past its deadline
	// from committing.
	batchHook func(ctx context.Context)
)

// BatchOp is one operation of ApplyBatch.
type BatchOp struct {
	Op string // OpCreate, OpUpdate or OpDelete
	// ID (update, delete): the transaction changed.
	ID *int64
	// ExpectedUpdatedAt (update, delete; optional): Transaction.UpdatedAt as
	// the client read it. It is compared at the microsecond the API returns
	// with the version the batch found when it began — before its own
	// earlier operations, so an edit that moves a fee does not make a later
	// operation on that fee look stale.
	ExpectedUpdatedAt *time.Time
	// Create (create): the new transaction; Type TypeOpening is an
	// account's opening balance (createOpening), which only a batch creates
	// besides CreateAccount.
	Create *NewTransaction
	Patch  *TransactionPatch // update
	// Invalid: the operation's body already failed the checks its own
	// endpoint makes before the service (createTransaction's). It is the
	// operation's error and is reported when the batch reaches it, so that
	// the first failing operation in list order is the one reported.
	Invalid error
}

// BatchResult is one operation's outcome: its transaction as it stands at
// the end of the batch (presented like createTransaction /
// updateTransaction), including what later operations of the batch did to
// it — a fee moves with its transfer. Transaction is nil when the row no
// longer exists: deleted by its own operation, or with its transfer by a
// later one.
type BatchResult struct {
	ID          int64        `json:"id"`
	Transaction *Transaction `json:"transaction"`
}

// OpError is the error of the batch operation at Index; TransactionID is the
// transaction an update or delete named (0 for a create).
type OpError struct {
	Index         int
	TransactionID int64
	Err           error
}

func (e *OpError) Error() string { return "operation " + strconv.Itoa(e.Index) + ": " + e.Err.Error() }

func (e *OpError) Unwrap() error { return e.Err }

// ApplyBatch applies ops in order in one database transaction: all of them or
// none. Owner and adult only (BatchTransactions); the role is checked before
// anything else. Each operation goes through the same internals as its own
// endpoint (create, update, remove), so every rule, audit row, confirmation
// request and notification is the same, and each check sees the state left
// by the operations before it. An opening balance goes through the writer
// account creation uses (createOpening, recordOpening).
//
// One batch runs at a time in a household (LockClassBatch, tried after the
// checks above): a second one is ErrBatchBusy at once. A batch's
// transaction is bounded by BatchTimeout and each of its lock waits by
// BatchLockTimeout.
//
// Errors: the batch's own validation (ops nil: operations required; empty
// or over MaxBatchOperations: out_of_range; per operation
// operations.<n>.<field>, a repeated id: duplicate, receiptRef and
// receiptItems: not_allowed) as a ValidationError. The first failing
// operation's error as an *OpError (wrapping, e.g., ErrTransactionChanged,
// ErrNotFound for a missing or invisible transaction). ErrBatchBusy,
// ErrBatchTimeout, ErrBatchLockTimeout and ErrBatchAborted — all ErrConflict
// with ReasonRetry — when other work or time stopped it: nothing was
// written.
func (s *Service) ApplyBatch(ctx context.Context, userID, householdID int64, ops []BatchOp) ([]BatchResult, error) {
	// The deadline governs the batch's statements. Beginning and committing
	// the transaction run on ctx: a COMMIT cut off in flight would leave the
	// outcome unknown, and a batch answered "retry" must not have been
	// written. Instead the deadline is checked after the last statement,
	// right before the commit: past it, the batch is rolled back.
	opCtx, cancel := context.WithTimeoutCause(ctx, batchTimeout, errBatchDeadline)
	defer cancel()
	var out []BatchResult
	err := s.withUser(ctx, userID, func(tx *store.Tx) (err error) {
		if out, err = s.applyBatch(opCtx, tx, userID, householdID, ops); err != nil {
			return err
		}
		if batchHook != nil {
			batchHook(opCtx)
		}
		if opCtx.Err() != nil {
			return context.Cause(opCtx)
		}
		return nil
	})
	if err != nil {
		return nil, batchError(ctx, opCtx, householdID, len(ops), err)
	}
	return out, nil
}

// applyBatch is ApplyBatch inside its database transaction.
func (s *Service) applyBatch(ctx context.Context, tx *store.Tx, userID, householdID int64, ops []BatchOp) ([]BatchResult, error) {
	m, err := access.LoadFor(ctx, tx, userID, householdID, access.BatchTransactions)
	if err != nil {
		return nil, err
	}
	if err := checkBatch(ops); err != nil {
		return nil, err
	}
	if free, err := access.TryXactLock(ctx, tx, access.LockClassBatch, householdID); err != nil {
		return nil, err
	} else if !free {
		return nil, ErrBatchBusy
	}
	if _, err := tx.Raw.Exec(ctx, "SELECT set_config('lock_timeout', $1, true)",
		strconv.FormatInt(batchLockTimeout.Milliseconds(), 10)); err != nil {
		return nil, err
	}
	seen, accounts, err := lockBatch(ctx, tx, householdID, ops)
	if err != nil {
		return nil, err
	}
	// Locked, these balances move only by this batch from now on.
	balances, err := readBalances(ctx, tx, householdID, accounts)
	if err != nil {
		return nil, err
	}
	opCtx := withBatchBalances(ctx, balances)
	rows := make([]db.Transaction, len(ops))
	for i, op := range ops {
		if rows[i], err = s.apply(opCtx, tx, m, op, seen); err != nil {
			return nil, &OpError{Index: i, TransactionID: deref(op.ID), Err: err}
		}
	}
	if err := balances.reconcile(ctx, tx, householdID); err != nil {
		return nil, err
	}
	return batchResults(ctx, tx, m, ops, rows)
}

// batchError maps the ways other work or time stops a batch onto the
// ErrBatch* conflicts, logging what happened (the client sees only "retry");
// other errors pass unchanged. ErrBatchBusy is already one.
func batchError(ctx, opCtx context.Context, householdID int64, n int, err error) error {
	var (
		pgErr *pgconn.PgError
		to    error
	)
	switch {
	case errors.Is(context.Cause(opCtx), errBatchDeadline) &&
		(errors.Is(err, errBatchDeadline) || errors.Is(err, context.DeadlineExceeded)):
		to = ErrBatchTimeout
	case errors.As(err, &pgErr) && pgErr.Code == "55P03": // lock_not_available: BatchLockTimeout
		to = ErrBatchLockTimeout
	case access.Aborted(err):
		to = ErrBatchAborted
	default:
		return err
	}
	slog.WarnContext(ctx, "transaction batch stopped, the client may retry",
		"household_id", householdID, "operations", n, "reason", to, "error", err)
	return to
}

// checkBatch validates the batch as a whole: its size and each operation's
// shape (which fields its kind takes). The first operation with a problem is
// reported, as operations.<n>.<field>.
func checkBatch(ops []BatchOp) error {
	switch {
	case ops == nil:
		return access.Invalid("operations", httpx.ReasonRequired)
	case len(ops) == 0 || len(ops) > MaxBatchOperations:
		return access.Invalid("operations", access.ReasonOutOfRange)
	}
	named := make(map[int64]bool, len(ops))
	for i, op := range ops {
		f := access.Fields{}
		field := func(name string) string { return "operations." + strconv.Itoa(i) + "." + name }
		notAllowed := func(name string, set bool) {
			if set {
				f.Set(field(name), access.ReasonNotAllowed)
			}
		}
		switch op.Op {
		case OpCreate:
			if op.Create == nil {
				f.Set(field("transaction"), httpx.ReasonRequired)
			} else {
				// A fiscal receipt is recorded on its own (createTransaction):
				// its lines would make a batch's size unbounded (up to 64 KB of
				// text each), and each receipt takes a lock of its own.
				notAllowed("transaction.receiptRef", op.Create.ReceiptRef != "")
				notAllowed("transaction.receiptItems", op.Create.ReceiptItems != nil)
			}
			notAllowed("id", op.ID != nil)
			notAllowed("expectedUpdatedAt", op.ExpectedUpdatedAt != nil)
			notAllowed("patch", op.Patch != nil)
		case OpUpdate, OpDelete:
			switch {
			case op.ID == nil:
				f.Set(field("id"), httpx.ReasonRequired)
			case named[*op.ID]:
				f.Set(field("id"), ReasonDuplicate)
			default:
				named[*op.ID] = true
			}
			notAllowed("transaction", op.Create != nil)
			if op.Op == OpDelete {
				notAllowed("patch", op.Patch != nil)
			} else if op.Patch == nil || op.Patch.Empty() {
				f.Set(field("patch"), httpx.ReasonRequired) // as updateTransaction's empty body
			}
		case "":
			f.Set(field("op"), httpx.ReasonRequired)
		default:
			f.Set(field("op"), httpx.ReasonInvalid)
		}
		if err := f.Err(); err != nil {
			return err
		}
	}
	return nil
}

// apply runs one operation (checkBatch passed).
func (s *Service) apply(ctx context.Context, tx *store.Tx, m access.Membership, op BatchOp, seen map[int64]time.Time) (db.Transaction, error) {
	if op.Invalid != nil {
		return db.Transaction{}, op.Invalid
	}
	if op.ExpectedUpdatedAt != nil {
		// An id the batch did not find is left to the operation (404).
		if at, ok := seen[*op.ID]; ok && !op.ExpectedUpdatedAt.Truncate(time.Microsecond).Equal(at) {
			return db.Transaction{}, ErrTransactionChanged
		}
	}
	switch op.Op {
	case OpCreate:
		if op.Create.Type == TypeOpening {
			return s.createOpening(ctx, tx, m, *op.Create)
		}
		row, _, err := s.create(ctx, tx, m, *op.Create)
		return row, err
	case OpUpdate:
		return s.update(ctx, tx, m, *op.ID, *op.Patch)
	}
	return db.Transaction{}, s.remove(ctx, tx, m, *op.ID)
}

// batchResultsSQL reads the batch's transactions again at its end (the
// columns of GetTransaction, which db.Transaction mirrors).
const batchResultsSQL = `
SELECT id, household_id, type, occurred_at, amount_minor, currency, account_id, to_account_id, to_amount_minor,
       to_currency, category_id, member_id, note, source, client_id, created_by, created_at, updated_at, debt_id,
       debt_delta_minor, related_id, purpose, confirm_status, confirm_member_id, confirm_decided_at,
       utility_service_id, utility_period, recurring_rule_id, recurring_due_on, receipt_ref
FROM transactions
WHERE household_id = $1 AND id = ANY($2::bigint[])`

// batchResults presents each operation's transaction as it stands at the
// end of the batch, not as its own operation left it: a later operation may
// have changed the row (a fee moves with its transfer) or removed it (a fee
// goes with its transfer). All rows are read again in one query and
// presented once (one query for the caller's own secrets, one for receipt
// lines); a row that no longer exists has a nil Transaction.
func batchResults(ctx context.Context, tx *store.Tx, m access.Membership, ops []BatchOp, rows []db.Transaction) ([]BatchResult, error) {
	ids := make([]int64, len(ops))
	for i, op := range ops {
		if op.Op == OpCreate {
			ids[i] = rows[i].ID
		} else {
			ids[i] = *op.ID
		}
	}
	q, err := tx.Raw.Query(ctx, batchResultsSQL, m.HouseholdID, sortedIDs(ids))
	if err != nil {
		return nil, err
	}
	current, err := pgx.CollectRows(q, pgx.RowToStructByName[db.Transaction])
	if err != nil {
		return nil, err
	}
	ts, err := present(ctx, tx, m, current...)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]*Transaction, len(ts))
	ptrs := make([]*Transaction, len(ts))
	for i := range ts {
		ptrs[i] = &ts[i]
		byID[ts[i].ID] = ptrs[i]
	}
	if err := markReceiptItems(ctx, tx, m.HouseholdID, ptrs...); err != nil {
		return nil, err
	}
	out := make([]BatchResult, len(ops))
	for i, id := range ids {
		out[i] = BatchResult{ID: id, Transaction: byID[id]}
	}
	return out, nil
}

// ── Locking ─────────────────────────────────────────────────────────────────

// batchRowsSQL locks the rows the batch changes and the rows linked to them
// (a transfer's fee follows or goes with it) in id order: a transfer before
// its fee, as update and remove lock them.
const batchRowsSQL = `
SELECT id, type, updated_at, account_id, to_account_id, debt_id, recurring_rule_id
FROM transactions
WHERE household_id = $1 AND (id = ANY($2::bigint[]) OR related_id = ANY($2::bigint[]))
ORDER BY id
FOR UPDATE`

// batchDebtsSQL locks debts in id order: the named ones and, when internal
// is true, every internal debt of the household (an internal link may move
// to the pair of a new account or member; there are only a few such rows).
const batchDebtsSQL = `
SELECT id FROM debts
WHERE household_id = $1 AND (id = ANY($2::bigint[]) OR ($3 AND kind = 'internal'))
ORDER BY id
FOR UPDATE`

// Ids of the household among the named ones (another household's or an
// unknown id is left to the operation, which answers 404 for it).
const (
	batchAccountsSQL = `SELECT id FROM accounts WHERE household_id = $1 AND id = ANY($2::bigint[])`
	batchRulesSQL    = `SELECT id FROM recurring_rules WHERE household_id = $1 AND id = ANY($2::bigint[])`
)

// lockBatch takes, before the first operation runs, the locks the operations
// will take that can be known from the request and the stored rows, in the
// order every ledger writer follows: transaction rows (in id order), debts,
// recurring rules, accounts, learned phrases (a receipt's lock, which a
// single create takes between rules and accounts, never: receipts are not
// allowed in a batch). Each operation then takes them again, which a holder
// is granted at once, so a batch and single edits touching the same rows in
// any order queue up instead of deadlocking. Not known in advance: an
// internal debt pair created on the way and the member asked to confirm (a
// shared lock that conflicts only with that member leaving); a deadlock
// there is aborted by the database and reported as retryable (ApplyBatch).
//
// It returns the version (updated_at) of every locked row as the batch found
// it, for expectedUpdatedAt, and the accounts it locked.
func lockBatch(ctx context.Context, tx *store.Tx, householdID int64, ops []BatchOp) (map[int64]time.Time, []int64, error) {
	var targets, accounts, debts, rules []int64
	internal, phrases := false, false
	for _, op := range ops {
		switch op.Op {
		case OpCreate:
			in := op.Create
			accounts = append(accounts, in.AccountID, in.ToAccountID)
			debts = append(debts, in.DebtID)
			rules = append(rules, in.RecurringRuleID)
			internal = internal || in.InternalDebt != ""
			phrases = phrases || (in.RememberPhrase != "" && in.SecretUntil == nil)
		case OpUpdate:
			targets = append(targets, *op.ID)
			p := op.Patch
			accounts = append(accounts, deref(p.AccountID), deref(p.ToAccountID))
			debts = append(debts, deref(p.DebtID))
			internal = internal || (p.InternalDebt.Set && !p.InternalDebt.Null)
		case OpDelete:
			targets = append(targets, *op.ID)
		}
	}

	seen := map[int64]time.Time{}
	if targets = sortedIDs(targets); len(targets) > 0 {
		rows, err := tx.Raw.Query(ctx, batchRowsSQL, householdID, targets)
		if err != nil {
			return nil, nil, err
		}
		for rows.Next() {
			var (
				id                         int64
				typ                        string
				at                         time.Time
				acc, toAcc, debtID, ruleID *int64
			)
			if err := rows.Scan(&id, &typ, &at, &acc, &toAcc, &debtID, &ruleID); err != nil {
				rows.Close()
				return nil, nil, err
			}
			seen[id] = at
			accounts = append(accounts, deref(acc), deref(toAcc))
			debts = append(debts, deref(debtID))
			rules = append(rules, deref(ruleID))
			// A linked transfer or expense may move to another internal pair.
			internal = internal || (debtID != nil && (typ == TypeTransfer || typ == TypeExpense))
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, nil, err
		}
	}
	if debts = sortedIDs(debts); len(debts) > 0 || internal {
		if _, err := tx.Raw.Exec(ctx, batchDebtsSQL, householdID, debts, internal); err != nil {
			return nil, nil, err
		}
	}
	rules, err := ownIDs(ctx, tx, batchRulesSQL, householdID, rules)
	if err != nil {
		return nil, nil, err
	}
	if err := xactLocks(ctx, tx, access.LockClassRecurringRule, rules); err != nil {
		return nil, nil, err
	}
	if accounts, err = ownIDs(ctx, tx, batchAccountsSQL, householdID, accounts); err != nil {
		return nil, nil, err
	}
	if err := lockAccounts(ctx, tx, accounts...); err != nil {
		return nil, nil, err
	}
	if phrases {
		if err := access.XactLock(ctx, tx, access.LockClassPhrases, householdID); err != nil {
			return nil, nil, err
		}
	}
	return seen, accounts, nil
}

// sortedIDs returns the positive values of v, sorted, without repeats.
func sortedIDs(v []int64) []int64 {
	v = slices.DeleteFunc(slices.Clone(v), func(id int64) bool { return id <= 0 })
	slices.Sort(v)
	return slices.Compact(v)
}

// ownIDs runs one of the batch*SQL id filters.
func ownIDs(ctx context.Context, tx *store.Tx, sql string, householdID int64, v []int64) ([]int64, error) {
	v = sortedIDs(v)
	if len(v) == 0 {
		return nil, nil
	}
	rows, err := tx.Raw.Query(ctx, sql, householdID, v)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[int64])
}
