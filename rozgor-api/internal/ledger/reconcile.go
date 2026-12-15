package ledger

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// ── Account checkpoints and reconciliation (migrations/0018) ───────────────
//
// A checkpoint states an account's balance at an instant: everything that
// occurred strictly before `at`. The checkpoints cut the account's history
// into intervals [previous at, at); an interval adds up when its ledger change
// equals the stated one. Reconciling a checkpoint marks every transaction of
// its interval (reconciled_entries: the transaction's effect on the account
// and its time). Nothing on the ledger's write path maintains the marks: their
// state is derived when read, by comparing each mark with the transaction as
// it is now. A mark is ok while the transaction's effect on the account is the
// marked one and the transaction lies in the interval of the checkpoint that
// placed the mark; with the same effect anywhere else it is moved — its time
// changed, or the interval's bounds did (a checkpoint was added, or one's
// instant changed) — and with another effect it is changed.

// Limits and reasons of the checkpoints (contract).
const (
	// MaxCheckpointNoteRunes bounds a checkpoint's note.
	MaxCheckpointNoteRunes = 200
	// MaxCheckpointDetails bounds each list of getAccountCheckpoint.
	MaxCheckpointDetails = 200
	// ReasonOpeningExists: a batch create of type opening on an account that
	// already has its opening balance (accountId).
	ReasonOpeningExists = "opening_exists"
	// MaxReconcileTransactions bounds the transactions one reconciliation
	// marks: a larger interval is refused (*access.LimitError of kind
	// LimitReconcileTransactions) and is split by another checkpoint.
	MaxReconcileTransactions = 20_000
	// LimitReconcileTransactions is the limit kind (details.limit) of an
	// interval too large to reconcile.
	LimitReconcileTransactions = "reconcile_transactions"
)

// reconcileCap is MaxReconcileTransactions; tests lower it.
var reconcileCap = MaxReconcileTransactions

// Checkpoint statuses (AccountCheckpointStatus).
const (
	CheckpointOpen       = "open"
	CheckpointBalanced   = "balanced"
	CheckpointReconciled = "reconciled"
	CheckpointBroken     = "broken"
)

// Mark states (TransactionReconciledMark.state, AccountCheckpointChange.state).
const (
	MarkOK      = "ok"
	MarkChanged = "changed"
	MarkMoved   = "moved"
	MarkDeleted = "deleted"
)

// Checkpoint is the contract's AccountCheckpoint schema.
type Checkpoint struct {
	ID                 int64              `json:"id"`
	AccountID          int64              `json:"accountId"`
	At                 time.Time          `json:"at"`
	BalanceMinor       int64              `json:"balanceMinor"`
	Note               string             `json:"note"`
	CreatedBy          int64              `json:"createdBy"`
	CreatedAt          time.Time          `json:"createdAt"`
	ReconciledAt       *time.Time         `json:"reconciledAt"`
	ReconciledBy       *int64             `json:"reconciledBy"`
	LedgerBalanceMinor int64              `json:"ledgerBalanceMinor"`
	DiffMinor          int64              `json:"diffMinor"`
	Status             string             `json:"status"`
	Interval           CheckpointInterval `json:"interval"`
}

// CheckpointInterval is the contract's AccountCheckpointInterval schema.
type CheckpointInterval struct {
	From             *time.Time      `json:"from"`
	Count            int             `json:"count"`
	InMinor          int64           `json:"inMinor"`
	OutMinor         int64           `json:"outMinor"`
	LedgerDeltaMinor int64           `json:"ledgerDeltaMinor"`
	StatedDeltaMinor int64           `json:"statedDeltaMinor"`
	DiffMinor        int64           `json:"diffMinor"`
	Marks            CheckpointMarks `json:"marks"`
}

// CheckpointMarks is the contract's AccountCheckpointMarks schema.
type CheckpointMarks struct {
	OK       int `json:"ok"`
	Changed  int `json:"changed"`
	Moved    int `json:"moved"`
	Deleted  int `json:"deleted"`
	Unmarked int `json:"unmarked"`
}

// CheckpointDetail is the contract's AccountCheckpointDetail schema.
type CheckpointDetail struct {
	Checkpoint
	Changes                []CheckpointChange `json:"changes"`
	ChangesTruncated       bool               `json:"changesTruncated"`
	UnmarkedTransactionIDs []int64            `json:"unmarkedTransactionIds"`
	UnmarkedTruncated      bool               `json:"unmarkedTruncated"`
}

// CheckpointChange is the contract's AccountCheckpointChange schema.
type CheckpointChange struct {
	State                string     `json:"state"`
	TransactionID        *int64     `json:"transactionId"`
	ConfirmedAmountMinor int64      `json:"confirmedAmountMinor"`
	ConfirmedOccurredAt  time.Time  `json:"confirmedOccurredAt"`
	CurrentAmountMinor   *int64     `json:"currentAmountMinor"`
	CurrentOccurredAt    *time.Time `json:"currentOccurredAt"`
}

// ReconciledMark is the contract's TransactionReconciledMark schema.
type ReconciledMark struct {
	AccountID    int64     `json:"accountId"`
	CheckpointID int64     `json:"checkpointId"`
	State        string    `json:"state"`
	AmountMinor  int64     `json:"amountMinor"`
	OccurredAt   time.Time `json:"occurredAt"`
}

// CheckpointInput is a new checkpoint.
type CheckpointInput struct {
	At           time.Time
	BalanceMinor int64
	Note         string
}

// CheckpointPatch changes a checkpoint; nil = unchanged.
type CheckpointPatch struct {
	At           *time.Time
	BalanceMinor *int64
	Note         *string
}

// derive computes what follows from the scanned numbers: the differences
// and the status.
func (c *Checkpoint) derive() {
	iv := &c.Interval
	iv.LedgerDeltaMinor = iv.InMinor + iv.OutMinor
	iv.DiffMinor = iv.LedgerDeltaMinor - iv.StatedDeltaMinor
	c.DiffMinor = c.LedgerBalanceMinor - c.BalanceMinor
	mk := iv.Marks
	switch {
	case c.ReconciledAt == nil && iv.DiffMinor == 0:
		c.Status = CheckpointBalanced
	case c.ReconciledAt == nil:
		c.Status = CheckpointOpen
	case iv.DiffMinor == 0 && mk.Changed+mk.Moved+mk.Deleted+mk.Unmarked == 0:
		c.Status = CheckpointReconciled
	default:
		c.Status = CheckpointBroken
	}
}

// ── Reading ─────────────────────────────────────────────────────────────────

// checkpointsCTE computes every checkpoint of account $2 (household $1) with
// its interval in one statement, so the numbers come from one snapshot.
//
// cps: the checkpoints in time order; n numbers them from 1, stated_delta is
// the change each one states (its balance minus the previous one's). legs:
// the account's effect of every transaction touching it (as in the
// statement). marks: the account's reconciliation marks, with the number of
// the checkpoint that placed each (owner_n). placed: legs and marks matched
// by transaction, each put in the interval of its time — width_bucket counts
// the checkpoints at or before it, so a time t belongs to checkpoint
// width_bucket + 1, the first one after t (past the last checkpoint: to
// none). A transaction is placed by its current time; a deleted one, or one
// that no longer touches the account, by its marked time. state compares a
// mark with the transaction now: ok when the effect is the marked one and the
// transaction's interval is its owner's, moved when the effect is the same
// but the interval another one (or none). The counts are of every mark placed
// in an interval, whichever checkpoint placed it. points: each checkpoint
// with its interval's sums and mark counts; its ledger balance is the running
// sum of the intervals up to it.
//
// transactionMarksSQL derives the same state for single transactions.
const checkpointsCTE = `
WITH cps AS (
  SELECT id, at, balance_minor, note, created_by, created_at, reconciled_at, reconciled_by,
         row_number() OVER w AS n, lag(at) OVER w AS prev_at,
         balance_minor - COALESCE(lag(balance_minor) OVER w, 0) AS stated_delta
  FROM account_checkpoints
  WHERE household_id = $1 AND account_id = $2
  WINDOW w AS (ORDER BY at)
), bounds AS (
  SELECT COALESCE(array_agg(at ORDER BY at), '{}') AS ats FROM cps
), legs AS (
  SELECT t.id, t.occurred_at, SUM(p.amount_minor)::bigint AS amount
  FROM transactions t
  JOIN postings p ON p.transaction_id = t.id AND p.account_id = $2
  WHERE t.household_id = $1 AND (t.account_id = $2 OR t.to_account_id = $2)
  GROUP BY t.id, t.occurred_at
), marks AS (
  SELECT e.id, e.transaction_id, e.amount_minor, e.occurred_at, c.n AS owner_n
  FROM reconciled_entries e
  JOIN cps c ON c.id = e.checkpoint_id
  WHERE e.household_id = $1 AND e.account_id = $2
), placed AS (
  SELECT width_bucket(COALESCE(l.occurred_at, e.occurred_at), b.ats) + 1 AS n,
         l.id AS leg_id, l.occurred_at AS leg_at, l.amount,
         e.id AS mark_id, e.transaction_id, e.amount_minor AS confirmed_amount, e.occurred_at AS confirmed_at,
         CASE WHEN e.id IS NULL THEN 'unmarked'
              WHEN e.transaction_id IS NULL THEN 'deleted'
              WHEN l.id IS NULL OR l.amount <> e.amount_minor THEN 'changed'
              WHEN width_bucket(l.occurred_at, b.ats) + 1 <> e.owner_n THEN 'moved'
              ELSE 'ok' END AS state
  FROM legs l
  FULL JOIN marks e ON e.transaction_id = l.id
  CROSS JOIN bounds b
), totals AS (
  SELECT n, count(leg_id) AS cnt,
         COALESCE(SUM(amount) FILTER (WHERE amount > 0), 0)::bigint AS in_minor,
         COALESCE(SUM(amount) FILTER (WHERE amount < 0), 0)::bigint AS out_minor,
         count(*) FILTER (WHERE state = 'ok') AS ok,
         count(*) FILTER (WHERE state = 'changed') AS changed,
         count(*) FILTER (WHERE state = 'moved') AS moved,
         count(*) FILTER (WHERE state = 'deleted') AS deleted,
         count(*) FILTER (WHERE state = 'unmarked') AS unmarked
  FROM placed
  GROUP BY n
), points AS (
  SELECT c.id, c.at, c.balance_minor, c.note, c.created_by, c.created_at, c.reconciled_at, c.reconciled_by,
         c.n, c.prev_at, c.stated_delta,
         COALESCE(s.cnt, 0) AS cnt, COALESCE(s.in_minor, 0) AS in_minor, COALESCE(s.out_minor, 0) AS out_minor,
         SUM(COALESCE(s.in_minor, 0) + COALESCE(s.out_minor, 0)) OVER (ORDER BY c.at ROWS UNBOUNDED PRECEDING)::bigint AS ledger_balance,
         COALESCE(s.ok, 0) AS ok, COALESCE(s.changed, 0) AS changed, COALESCE(s.moved, 0) AS moved,
         COALESCE(s.deleted, 0) AS deleted, COALESCE(s.unmarked, 0) AS unmarked
  FROM cps c
  LEFT JOIN totals s ON s.n = c.n
)`

// pointColumns are the points columns every read selects, in dest order.
const pointColumns = `p.id, p.at, p.balance_minor, p.note, p.created_by, p.created_at, p.reconciled_at, p.reconciled_by,
  p.prev_at, p.stated_delta, p.cnt, p.in_minor, p.out_minor, p.ledger_balance,
  p.ok, p.changed, p.moved, p.deleted, p.unmarked`

const listCheckpointsSQL = checkpointsCTE + `
SELECT ` + pointColumns + ` FROM points p ORDER BY p.at`

// checkpointDetailSQL is one checkpoint ($3) with the marks of its interval
// that are not ok and its unmarked transactions, each list in time order
// and cut at $4 (the counts in points are complete). A transaction that no
// longer touches the account has no leg: its current time is read from the
// transaction itself.
const checkpointDetailSQL = checkpointsCTE + `, picked AS (
  SELECT x.*, row_number() OVER (PARTITION BY x.state = 'unmarked'
                                 ORDER BY COALESCE(x.leg_at, x.confirmed_at), x.leg_id, x.mark_id) AS rn
  FROM placed x
  WHERE x.state <> 'ok' AND x.n = (SELECT n FROM cps WHERE id = $3)
), lists AS (
  SELECT COALESCE(array_agg(k.state ORDER BY k.rn) FILTER (WHERE k.state <> 'unmarked'), '{}') AS states,
         COALESCE(array_agg(k.transaction_id ORDER BY k.rn) FILTER (WHERE k.state <> 'unmarked'), '{}') AS tx_ids,
         COALESCE(array_agg(k.confirmed_amount ORDER BY k.rn) FILTER (WHERE k.state <> 'unmarked'), '{}') AS confirmed_amounts,
         COALESCE(array_agg(k.confirmed_at ORDER BY k.rn) FILTER (WHERE k.state <> 'unmarked'), '{}') AS confirmed_ats,
         COALESCE(array_agg(CASE WHEN k.state = 'deleted' THEN NULL ELSE COALESCE(k.amount, 0) END ORDER BY k.rn)
                  FILTER (WHERE k.state <> 'unmarked'), '{}') AS current_amounts,
         COALESCE(array_agg(COALESCE(k.leg_at, t.occurred_at) ORDER BY k.rn) FILTER (WHERE k.state <> 'unmarked'), '{}') AS current_ats,
         COALESCE(array_agg(k.leg_id ORDER BY k.rn) FILTER (WHERE k.state = 'unmarked'), '{}') AS unmarked_ids
  FROM picked k
  LEFT JOIN transactions t ON k.leg_id IS NULL AND t.id = k.transaction_id AND t.household_id = $1
  WHERE k.rn <= $4
)
SELECT ` + pointColumns + `, l.states, l.tx_ids, l.confirmed_amounts, l.confirmed_ats, l.current_amounts, l.current_ats, l.unmarked_ids
FROM points p CROSS JOIN lists l
WHERE p.id = $3`

// dest are the scan destinations of pointColumns.
func (c *Checkpoint) dest() []any {
	iv := &c.Interval
	return []any{&c.ID, &c.At, &c.BalanceMinor, &c.Note, &c.CreatedBy, &c.CreatedAt, &c.ReconciledAt, &c.ReconciledBy,
		&iv.From, &iv.StatedDeltaMinor, &iv.Count, &iv.InMinor, &iv.OutMinor, &c.LedgerBalanceMinor,
		&iv.Marks.OK, &iv.Marks.Changed, &iv.Marks.Moved, &iv.Marks.Deleted, &iv.Marks.Unmarked}
}

// finish completes a scanned checkpoint of accountID.
func (c *Checkpoint) finish(accountID int64) {
	c.AccountID = accountID
	c.At, c.CreatedAt = c.At.UTC(), c.CreatedAt.UTC()
	c.ReconciledAt, c.Interval.From = utcPtr(c.ReconciledAt), utcPtr(c.Interval.From)
	c.derive()
}

func utcPtr(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

// listCheckpoints returns the account's checkpoints in time order.
func listCheckpoints(ctx context.Context, tx *store.Tx, householdID, accountID int64) ([]Checkpoint, error) {
	rows, err := tx.Raw.Query(ctx, listCheckpointsSQL, householdID, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Checkpoint{}
	for rows.Next() {
		var c Checkpoint
		if err := rows.Scan(c.dest()...); err != nil {
			return nil, err
		}
		c.finish(accountID)
		out = append(out, c)
	}
	return out, rows.Err()
}

// checkpointOf returns one checkpoint of the account (ErrNotFound when it has
// no such checkpoint). Its interval depends on its neighbours, so all of
// them are read.
func checkpointOf(ctx context.Context, tx *store.Tx, householdID, accountID, id int64) (Checkpoint, error) {
	cs, err := listCheckpoints(ctx, tx, householdID, accountID)
	if err != nil {
		return Checkpoint{}, err
	}
	if i := slices.IndexFunc(cs, func(c Checkpoint) bool { return c.ID == id }); i >= 0 {
		return cs[i], nil
	}
	return Checkpoint{}, access.ErrNotFound
}

// ListCheckpoints returns the account's checkpoints with their intervals, in
// time order. Read like the statement: owner, adult, proxy, viewer (a child
// is ErrForbidden); an archived account is readable.
func (s *Service) ListCheckpoints(ctx context.Context, userID, householdID, accountID int64) ([]Checkpoint, error) {
	var out []Checkpoint
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, access.ReadLedger); err != nil {
			return err
		}
		if _, err := accountRef(ctx, tx, householdID, accountID); err != nil {
			return err
		}
		var err error
		out, err = listCheckpoints(ctx, tx, householdID, accountID)
		return err
	})
	return out, err
}

// GetCheckpoint returns one checkpoint with what changed in its interval
// since it was reconciled: the marks that are not ok and the unmarked
// transactions, at most MaxCheckpointDetails of each. Read like
// ListCheckpoints.
func (s *Service) GetCheckpoint(ctx context.Context, userID, householdID, accountID, id int64) (CheckpointDetail, error) {
	var out CheckpointDetail
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, access.ReadLedger); err != nil {
			return err
		}
		if _, err := accountRef(ctx, tx, householdID, accountID); err != nil {
			return err
		}
		var (
			states                []string
			txIDs, currentAmounts []*int64
			confirmedAmounts      []int64
			confirmedAts          []time.Time
			currentAts            []*time.Time
		)
		dest := append(out.dest(), &states, &txIDs, &confirmedAmounts, &confirmedAts, &currentAmounts, &currentAts, &out.UnmarkedTransactionIDs)
		err := tx.Raw.QueryRow(ctx, checkpointDetailSQL, householdID, accountID, id, MaxCheckpointDetails).Scan(dest...)
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		out.finish(accountID)
		out.Changes = make([]CheckpointChange, len(states))
		for i, st := range states {
			out.Changes[i] = CheckpointChange{
				State: st, TransactionID: txIDs[i], ConfirmedAmountMinor: confirmedAmounts[i],
				ConfirmedOccurredAt: confirmedAts[i].UTC(), CurrentAmountMinor: currentAmounts[i], CurrentOccurredAt: utcPtr(currentAts[i]),
			}
		}
		mk := out.Interval.Marks
		out.ChangesTruncated = mk.Changed+mk.Moved+mk.Deleted > MaxCheckpointDetails
		out.UnmarkedTruncated = mk.Unmarked > MaxCheckpointDetails
		return nil
	})
	return out, err
}

// ── Writing ─────────────────────────────────────────────────────────────────
//
// Every write takes the account's balance lock first: it serialises the
// checkpoint writes of an account with each other and, for reconciling, with
// the ledger writes that move the account's balance.

// checkpointRow is a stored checkpoint with its predecessor.
type checkpointRow struct {
	ID           int64
	At           time.Time
	BalanceMinor int64
	ReconciledAt *time.Time
	// PrevAt is the previous checkpoint's instant (nil: this is the first),
	// PrevBalanceMinor its balance (0 for the first).
	PrevAt           *time.Time
	PrevBalanceMinor int64
}

const checkpointRowSQL = `
SELECT c.id, c.at, c.balance_minor, c.reconciled_at, p.at, COALESCE(p.balance_minor, 0)
FROM account_checkpoints c
LEFT JOIN LATERAL (
  SELECT at, balance_minor FROM account_checkpoints
  WHERE household_id = c.household_id AND account_id = c.account_id AND at < c.at
  ORDER BY at DESC
  LIMIT 1
) p ON true
WHERE c.id = $3 AND c.household_id = $1 AND c.account_id = $2`

func loadCheckpointRow(ctx context.Context, tx *store.Tx, householdID, accountID, id int64) (checkpointRow, error) {
	var c checkpointRow
	err := tx.Raw.QueryRow(ctx, checkpointRowSQL, householdID, accountID, id).
		Scan(&c.ID, &c.At, &c.BalanceMinor, &c.ReconciledAt, &c.PrevAt, &c.PrevBalanceMinor)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, access.ErrNotFound
	}
	return c, err
}

// checkpointAudit is the audit form of a checkpoint: amounts, instants and
// the account (the note is left out). Marks: how many a reconciliation wrote.
type checkpointAudit struct {
	AccountID    int64      `json:"accountId"`
	At           time.Time  `json:"at"`
	BalanceMinor int64      `json:"balanceMinor"`
	ReconciledAt *time.Time `json:"reconciledAt"`
	Marks        *int       `json:"marks,omitempty"`
}

func (c checkpointRow) audit(accountID int64) checkpointAudit {
	return checkpointAudit{AccountID: accountID, At: c.At.UTC(), BalanceMinor: c.BalanceMinor, ReconciledAt: utcPtr(c.ReconciledAt)}
}

// checkAt validates a checkpoint's instant: not more than MaxFuture ahead,
// within the years a date may have. It returns it as stored (microseconds).
func (s *Service) checkAt(f access.Fields, at time.Time) time.Time {
	if !validDate(at) || at.After(s.now().Add(MaxFuture)) {
		f.Set("at", access.ReasonOutOfRange)
	}
	return at.Truncate(time.Microsecond).UTC()
}

func checkCheckpointBalance(f access.Fields, v int64) {
	if v < -MaxBalanceMinor || v > MaxBalanceMinor {
		f.Set("balanceMinor", access.ReasonOutOfRange)
	}
}

func cleanCheckpointNote(f access.Fields, note string) string {
	clean, reason := CleanNote(note, MaxCheckpointNoteRunes)
	if reason != "" {
		f.Set("note", reason)
	}
	return clean
}

// checkpointExists maps the unique violation of (account, at) onto
// ErrCheckpointExists.
func checkpointExists(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "account_checkpoints_at_uq" {
		return access.ErrCheckpointExists
	}
	return err
}

// CreateCheckpoint states the account's balance at an instant; the new
// checkpoint is not reconciled. Owner and adult (ManageLedger). Not on an
// archived account; at most one checkpoint per instant
// (ErrCheckpointExists) and access.LimitAccountCheckpoints per account.
func (s *Service) CreateCheckpoint(ctx context.Context, userID, householdID, accountID int64, in CheckpointInput) (Checkpoint, error) {
	var out Checkpoint
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageLedger)
		if err != nil {
			return err
		}
		f := access.Fields{}
		at := s.checkAt(f, in.At)
		checkCheckpointBalance(f, in.BalanceMinor)
		note := cleanCheckpointNote(f, in.Note)
		if err := f.Err(); err != nil {
			return err
		}
		if err := lockAccounts(ctx, tx, accountID); err != nil {
			return err
		}
		// The row lock keeps archiving out until commit (as an adjustment's).
		acc, err := tx.LockAccount(ctx, db.LockAccountParams{ID: accountID, HouseholdID: householdID})
		if errors.Is(err, pgx.ErrNoRows) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		if acc.ArchivedAt != nil {
			return access.Archived("accountId")
		}
		if err := access.Reserve(ctx, tx, accountID, access.LimitAccountCheckpoints); err != nil {
			return err
		}
		var id int64
		if err := tx.Raw.QueryRow(ctx, `INSERT INTO account_checkpoints (household_id, account_id, at, balance_minor, note, created_by)
			VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`, householdID, accountID, at, in.BalanceMinor, note, m.ID).Scan(&id); err != nil {
			return checkpointExists(err)
		}
		after := checkpointAudit{AccountID: accountID, At: at, BalanceMinor: in.BalanceMinor}
		if err := Audit(ctx, tx, householdID, m.ID, "account_checkpoint.create", id, nil, after); err != nil {
			return err
		}
		out, err = checkpointOf(ctx, tx, householdID, accountID, id)
		return err
	})
	return out, err
}

// UpdateCheckpoint changes a checkpoint (also of an archived account).
// Changing the instant or the balance of a reconciled checkpoint withdraws
// its reconciliation in the same transaction — its marks are removed — since
// what was reconciled no longer stands; the note alone, or a value equal to
// the stored one, keeps it. Owner and adult.
func (s *Service) UpdateCheckpoint(ctx context.Context, userID, householdID, accountID, id int64, p CheckpointPatch) (Checkpoint, error) {
	var out Checkpoint
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageLedger)
		if err != nil {
			return err
		}
		f := access.Fields{}
		var at time.Time
		if p.At != nil {
			at = s.checkAt(f, *p.At)
		}
		if p.BalanceMinor != nil {
			checkCheckpointBalance(f, *p.BalanceMinor)
		}
		var note string
		if p.Note != nil {
			note = cleanCheckpointNote(f, *p.Note)
		}
		if err := f.Err(); err != nil {
			return err
		}
		if _, err := accountRef(ctx, tx, householdID, accountID); err != nil {
			return err
		}
		if err := lockAccounts(ctx, tx, accountID); err != nil {
			return err
		}
		old, err := loadCheckpointRow(ctx, tx, householdID, accountID, id)
		if err != nil {
			return err
		}
		next := old
		if p.At != nil {
			next.At = at
		}
		if p.BalanceMinor != nil {
			next.BalanceMinor = *p.BalanceMinor
		}
		restated := !next.At.Equal(old.At) || next.BalanceMinor != old.BalanceMinor
		withdraw := restated && old.ReconciledAt != nil
		if withdraw {
			next.ReconciledAt = nil
			if _, err := tx.Raw.Exec(ctx, "DELETE FROM reconciled_entries WHERE checkpoint_id = $1 AND household_id = $2", id, householdID); err != nil {
				return err
			}
		}
		tag, err := tx.Raw.Exec(ctx, `UPDATE account_checkpoints
			SET at = $3, balance_minor = $4, note = COALESCE($5, note),
			    reconciled_at = CASE WHEN $6 THEN NULL ELSE reconciled_at END,
			    reconciled_by = CASE WHEN $6 THEN NULL ELSE reconciled_by END
			WHERE id = $1 AND household_id = $2 AND (at, balance_minor, note) IS DISTINCT FROM ($3, $4, COALESCE($5, note))`,
			id, householdID, next.At, next.BalanceMinor, optionalNote(p.Note, note), withdraw)
		if err != nil {
			return checkpointExists(err)
		}
		if tag.RowsAffected() > 0 {
			if err := Audit(ctx, tx, householdID, m.ID, "account_checkpoint.update", id, old.audit(accountID), next.audit(accountID)); err != nil {
				return err
			}
		}
		out, err = checkpointOf(ctx, tx, householdID, accountID, id)
		return err
	})
	return out, err
}

// optionalNote is the cleaned note when the patch sets one, else nil.
func optionalNote(set *string, clean string) *string {
	if set == nil {
		return nil
	}
	return &clean
}

// DeleteCheckpoint removes a checkpoint and its marks; transactions are not
// touched, and the next checkpoint's interval takes in this one's. Owner and
// adult.
func (s *Service) DeleteCheckpoint(ctx context.Context, userID, householdID, accountID, id int64) error {
	return s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageLedger)
		if err != nil {
			return err
		}
		if _, err := accountRef(ctx, tx, householdID, accountID); err != nil {
			return err
		}
		if err := lockAccounts(ctx, tx, accountID); err != nil {
			return err
		}
		old, err := loadCheckpointRow(ctx, tx, householdID, accountID, id)
		if err != nil {
			return err
		}
		// The marks go by the foreign key's cascade.
		if _, err := tx.Raw.Exec(ctx, "DELETE FROM account_checkpoints WHERE id = $1 AND household_id = $2", id, householdID); err != nil {
			return err
		}
		return Audit(ctx, tx, householdID, m.ID, "account_checkpoint.delete", id, old.audit(accountID), nil)
	})
}

// UnreconcileCheckpoint withdraws a checkpoint's reconciliation: the marks
// it placed are removed. An unreconciled checkpoint is returned unchanged.
// Owner and adult.
func (s *Service) UnreconcileCheckpoint(ctx context.Context, userID, householdID, accountID, id int64) (Checkpoint, error) {
	var out Checkpoint
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageLedger)
		if err != nil {
			return err
		}
		if _, err := accountRef(ctx, tx, householdID, accountID); err != nil {
			return err
		}
		if err := lockAccounts(ctx, tx, accountID); err != nil {
			return err
		}
		old, err := loadCheckpointRow(ctx, tx, householdID, accountID, id)
		if err != nil {
			return err
		}
		if old.ReconciledAt != nil {
			if _, err := tx.Raw.Exec(ctx, "DELETE FROM reconciled_entries WHERE checkpoint_id = $1 AND household_id = $2", id, householdID); err != nil {
				return err
			}
			if _, err := tx.Raw.Exec(ctx, `UPDATE account_checkpoints SET reconciled_at = NULL, reconciled_by = NULL
				WHERE id = $1 AND household_id = $2`, id, householdID); err != nil {
				return err
			}
			next := old
			next.ReconciledAt = nil
			if err := Audit(ctx, tx, householdID, m.ID, "account_checkpoint.unreconcile", id, old.audit(accountID), next.audit(accountID)); err != nil {
				return err
			}
		}
		out, err = checkpointOf(ctx, tx, householdID, accountID, id)
		return err
	})
	return out, err
}

// ── Reconciling ─────────────────────────────────────────────────────────────

// intervalRowsSQL key-share locks the transactions touching account $2 with
// a time in [$3, $4) ($3 NULL: from the beginning), in id order and at most
// $5 of them: rows are locked as they are returned, so an interval over the
// cap (read with $5 = cap + 1) is refused before the rest is locked. The
// lock is the one a mark's foreign key takes; it conflicts with FOR UPDATE,
// which every edit and delete takes on its row first (lockForChange), so
// such a writer and the reconciliation wait for each other here, before
// either holds the account.
const intervalRowsSQL = `
SELECT id FROM transactions
WHERE household_id = $1 AND (account_id = $2 OR to_account_id = $2)
  AND occurred_at < $4 AND ($3::timestamptz IS NULL OR occurred_at >= $3)
ORDER BY id
LIMIT $5
FOR KEY SHARE`

// intervalLegsSQL is the effect on account $2 of each transaction of the
// interval [$3, $4), at most $5 of them.
const intervalLegsSQL = `
SELECT t.id, t.occurred_at, SUM(p.amount_minor)::bigint
FROM transactions t
JOIN postings p ON p.transaction_id = t.id AND p.account_id = $2
WHERE t.household_id = $1 AND (t.account_id = $2 OR t.to_account_id = $2)
  AND t.occurred_at < $4 AND ($3::timestamptz IS NULL OR t.occurred_at >= $3)
GROUP BY t.id, t.occurred_at
ORDER BY t.id
LIMIT $5`

// staleMarksSQL removes the marks the interval [$3, $4) shows as deleted or
// no longer touching the account (they are placed there by their marked
// time): the reconciliation states the interval anew without them.
const staleMarksSQL = `
DELETE FROM reconciled_entries e
WHERE e.household_id = $1 AND e.account_id = $2
  AND e.occurred_at < $4 AND ($3::timestamptz IS NULL OR e.occurred_at >= $3)
  AND (e.transaction_id IS NULL OR NOT EXISTS (
    SELECT 1 FROM transactions t
    WHERE t.id = e.transaction_id AND t.household_id = e.household_id
      AND (t.account_id = e.account_id OR t.to_account_id = e.account_id)))`

// upsertMarksSQL marks transactions $4 with their effects $5 and times $6 for
// checkpoint $2; a mark another checkpoint placed moves to this one.
const upsertMarksSQL = `
INSERT INTO reconciled_entries (household_id, checkpoint_id, account_id, transaction_id, amount_minor, occurred_at)
SELECT $1, $2, $3, u.id, u.amount, u.at
FROM unnest($4::bigint[], $5::bigint[], $6::timestamptz[]) AS u(id, amount, at)
ON CONFLICT (transaction_id, account_id) WHERE transaction_id IS NOT NULL
DO UPDATE SET checkpoint_id = EXCLUDED.checkpoint_id, amount_minor = EXCLUDED.amount_minor, occurred_at = EXCLUDED.occurred_at`

// ReconcileCheckpoint reconciles a checkpoint whose interval adds up: every
// transaction of the interval is marked with its current effect on the
// account and its time, the interval's marks of deleted transactions (and
// of ones that no longer touch the account) are removed, and the checkpoint
// records when and by whom. When the interval does not add up nothing is
// written: *access.BalanceMismatchError. Repeating it rewrites the marks, so
// a broken interval is reconciled again the same way. Owner and adult; an
// archived account's checkpoint too. An interval of more than
// MaxReconcileTransactions transactions is not reconciled: *access.LimitError
// (LimitReconcileTransactions), nothing written — checked on the first look,
// before the rest of the interval is locked, and again under the account
// lock.
//
// Locks: a mark refers to its transaction, so inserting one takes a key-share
// lock on the transaction's row, and a writer that edits or deletes a
// transaction holds its row (FOR UPDATE, lockForChange) before it waits for
// the account. The interval's rows are therefore key-share locked first, then
// the account, as every ledger writer does: an edit or delete of an interval
// row that came first is waited for, one that comes later waits for the
// reconciliation. Under the account lock the interval is read again; a
// transaction that entered it in between and is held by a writer (waiting
// for this account) is not waited for: access.Conflict(ReasonRetry), nothing
// written.
func (s *Service) ReconcileCheckpoint(ctx context.Context, userID, householdID, accountID, id int64) (Checkpoint, error) {
	var out Checkpoint
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ManageLedger)
		if err != nil {
			return err
		}
		if _, err := accountRef(ctx, tx, householdID, accountID); err != nil {
			return err
		}
		c, err := loadCheckpointRow(ctx, tx, householdID, accountID, id)
		if err != nil {
			return err
		}
		limit := reconcileCap
		tooMany := &access.LimitError{Kind: LimitReconcileTransactions, Max: int64(limit)}
		q, err := tx.Raw.Query(ctx, intervalRowsSQL, householdID, accountID, c.PrevAt, c.At, limit+1)
		if err != nil {
			return err
		}
		locked, err := pgx.CollectRows(q, pgx.RowTo[int64])
		if err != nil {
			return err
		}
		if len(locked) > limit {
			return tooMany
		}
		if err := lockAccounts(ctx, tx, accountID); err != nil {
			return err
		}
		// A checkpoint write may have held the account in between.
		if c, err = loadCheckpointRow(ctx, tx, householdID, accountID, id); err != nil {
			return err
		}
		var (
			txIDs, amounts []int64
			ats            []time.Time
			delta          int64
		)
		q, err = tx.Raw.Query(ctx, intervalLegsSQL, householdID, accountID, c.PrevAt, c.At, limit+1)
		if err != nil {
			return err
		}
		for q.Next() {
			var (
				txID, amount int64
				at           time.Time
			)
			if err := q.Scan(&txID, &at, &amount); err != nil {
				q.Close()
				return err
			}
			txIDs, amounts, ats = append(txIDs, txID), append(amounts, amount), append(ats, at)
			delta += amount
		}
		q.Close()
		if err := q.Err(); err != nil {
			return err
		}
		if len(txIDs) > limit { // grown in between, or the checkpoint moved
			return tooMany
		}
		if stated := c.BalanceMinor - c.PrevBalanceMinor; delta != stated {
			return &access.BalanceMismatchError{LedgerDeltaMinor: delta, StatedDeltaMinor: stated, DiffMinor: delta - stated}
		}
		if err := lockLateRows(ctx, tx, householdID, txIDs, locked); err != nil {
			return err
		}
		if _, err := tx.Raw.Exec(ctx, staleMarksSQL, householdID, accountID, c.PrevAt, c.At); err != nil {
			return err
		}
		if _, err := tx.Raw.Exec(ctx, upsertMarksSQL, householdID, id, accountID, txIDs, amounts, ats); err != nil {
			return err
		}
		now := s.now().Truncate(time.Microsecond).UTC()
		if _, err := tx.Raw.Exec(ctx, `UPDATE account_checkpoints SET reconciled_at = $3, reconciled_by = $4
			WHERE id = $1 AND household_id = $2`, id, householdID, now, m.ID); err != nil {
			return err
		}
		after := c.audit(accountID)
		after.ReconciledAt = &now
		n := len(txIDs)
		after.Marks = &n
		if err := Audit(ctx, tx, householdID, m.ID, "account_checkpoint.reconcile", id, c.audit(accountID), after); err != nil {
			return err
		}
		out, err = checkpointOf(ctx, tx, householdID, accountID, id)
		return err
	})
	return out, err
}

// lockLateRows key-share locks the rows of ids that are not in locked
// (sorted) without waiting: such a row entered the interval after the first
// lock, and its holder may be waiting for the account this transaction
// holds. A held row is access.Conflict(ReasonRetry).
func lockLateRows(ctx context.Context, tx *store.Tx, householdID int64, ids, locked []int64) error {
	var late []int64
	for _, id := range ids {
		if _, found := slices.BinarySearch(locked, id); !found {
			late = append(late, id)
		}
	}
	if len(late) == 0 {
		return nil
	}
	_, err := tx.Raw.Exec(ctx, `SELECT id FROM transactions WHERE household_id = $1 AND id = ANY($2::bigint[])
		ORDER BY id FOR KEY SHARE NOWAIT`, householdID, late)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "55P03" { // lock_not_available
		return access.Conflict(access.ReasonRetry)
	}
	return err
}

// ── Marks of transactions, reconciled-until of accounts ─────────────────────

// transactionMarksSQL reads the marks of transactions $2 with their state
// now: changed when the transaction's effect on the account differs from
// the marked one (also when it no longer touches the account: a mark's
// amount is never 0), moved when it is the same but the checkpoint whose
// interval covers the transaction's current time is not the one that placed
// the mark (or none covers it).
//
// This is the state checkpointsCTE derives, checkpoint by checkpoint, for
// the same mark: the interval [prev.at, c.at) covering a time t is that of
// the account's checkpoint with the smallest at > t (ats are unique per
// account), which is checkpoint number width_bucket(t, ats) + 1 there; past
// the last checkpoint neither finds one, and a mark's owner always exists
// (its foreign key cascades), so both say moved. A change to either rule
// changes the other.
const transactionMarksSQL = `
SELECT e.transaction_id, e.account_id, e.checkpoint_id, e.amount_minor, e.occurred_at,
       CASE WHEN COALESCE((SELECT SUM(p.amount_minor) FROM postings p
                           WHERE p.transaction_id = e.transaction_id AND p.account_id = e.account_id), 0) <> e.amount_minor
              THEN 'changed'
            WHEN (SELECT c.id FROM account_checkpoints c
                  WHERE c.household_id = e.household_id AND c.account_id = e.account_id AND c.at > t.occurred_at
                  ORDER BY c.at LIMIT 1) IS DISTINCT FROM e.checkpoint_id
              THEN 'moved'
            ELSE 'ok' END
FROM reconciled_entries e
JOIN transactions t ON t.id = e.transaction_id AND t.household_id = e.household_id
WHERE e.household_id = $1 AND e.transaction_id = ANY($2::bigint[])
ORDER BY e.transaction_id, e.account_id`

// markTransactions fills Transaction.Reconciled of ts in one query.
func markTransactions(ctx context.Context, tx *store.Tx, householdID int64, ts []Transaction) error {
	ids := make([]int64, len(ts))
	for i := range ts {
		ids[i] = ts[i].ID
	}
	rows, err := tx.Raw.Query(ctx, transactionMarksSQL, householdID, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	marks := map[int64][]ReconciledMark{}
	for rows.Next() {
		var (
			txID int64
			mk   ReconciledMark
		)
		if err := rows.Scan(&txID, &mk.AccountID, &mk.CheckpointID, &mk.AmountMinor, &mk.OccurredAt, &mk.State); err != nil {
			return err
		}
		mk.OccurredAt = mk.OccurredAt.UTC()
		marks[txID] = append(marks[txID], mk)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range ts {
		if mk, ok := marks[ts[i].ID]; ok {
			ts[i].Reconciled = mk
		}
	}
	return nil
}

const reconciledUntilSQL = `
SELECT account_id, max(at) FROM account_checkpoints
WHERE household_id = $1 AND account_id = ANY($2::bigint[]) AND reconciled_at IS NOT NULL
GROUP BY account_id`

// fillReconciledUntil sets Account.ReconciledUntil of as: the latest instant
// of each account's reconciled checkpoints. Row-level security hides the
// checkpoints from a child, whose accounts keep nil.
func fillReconciledUntil(ctx context.Context, tx *store.Tx, householdID int64, as []Account) error {
	if len(as) == 0 {
		return nil
	}
	ids := make([]int64, len(as))
	for i := range as {
		ids[i] = as[i].ID
	}
	rows, err := tx.Raw.Query(ctx, reconciledUntilSQL, householdID, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	until := map[int64]time.Time{}
	for rows.Next() {
		var (
			id int64
			at time.Time
		)
		if err := rows.Scan(&id, &at); err != nil {
			return err
		}
		until[id] = at.UTC()
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for i := range as {
		if at, ok := until[as[i].ID]; ok {
			as[i].ReconciledUntil = &at
		}
	}
	return nil
}

// ── Opening balance in a batch ──────────────────────────────────────────────

// recordOpening writes an account's opening balance (type opening): the one
// an account is opened with (CreateAccountTx), or one entered afterwards in
// a batch (createOpening).
func (s *Service) recordOpening(ctx context.Context, tx *store.Tx, m access.Membership, accountID int64, currency string, amount int64, meta rowMeta) (db.Transaction, bool, error) {
	return s.record(ctx, tx, m, header{Type: TypeOpening, AmountMinor: amount, Currency: currency, AccountID: accountID}, meta)
}

const openingExistsSQL = `
SELECT EXISTS (SELECT 1 FROM transactions WHERE household_id = $1 AND account_id = $2 AND type = 'opening')`

// createOpening is a batch create of type opening: the account's opening
// balance, entered after the account was opened (history typed in later).
// It takes the signed amount, the account, a time (default now), a note and
// a client id; anything else is not_allowed. The member is the account's
// owner (a shared account: the caller). One per account: a second one is
// accountId: opening_exists, also when the batch wrote the first. An
// archived account is refused. Owner and adult (ManageLedger), as every
// opening.
func (s *Service) createOpening(ctx context.Context, tx *store.Tx, m access.Membership, in NewTransaction) (db.Transaction, error) {
	if err := m.Require(access.ManageLedger); err != nil {
		return db.Transaction{}, err
	}
	clientID, prior, found, err := priorRequest(ctx, tx, m, in)
	if found || err != nil {
		return prior, err
	}
	f := access.Fields{}
	notAllowed := func(field string, set bool) {
		if set {
			f.Set(field, access.ReasonNotAllowed)
		}
	}
	notAllowed("categoryId", in.CategoryID != 0)
	notAllowed("toAccountId", in.ToAccountID != 0)
	notAllowed("toAmountMinor", in.ToAmountMinor != nil)
	notAllowed("debtId", in.DebtID != 0)
	notAllowed("internalDebt", in.InternalDebt != "")
	notAllowed("feeMinor", in.FeeMinor != 0)
	notAllowed("purpose", in.Purpose != "")
	notAllowed("memberId", in.MemberID != nil)
	notAllowed("utilityServiceId", in.UtilityServiceID != 0)
	notAllowed("utilityPeriod", in.UtilityPeriod != nil)
	notAllowed("recurringRuleId", in.RecurringRuleID != 0)
	notAllowed("recurringDueOn", in.RecurringDueOn != nil)
	notAllowed("rememberPhrase", in.RememberPhrase != "")
	notAllowed("secretUntil", in.SecretUntil != nil)
	notAllowed("toStatedBalanceMinor", in.ToStatedBalanceMinor != nil)
	notAllowed("toVerifyBalance", in.ToVerifyBalance)
	if in.StatedBalanceMinor != nil && !inBalanceRange(*in.StatedBalanceMinor) {
		f.Set("statedBalanceMinor", access.ReasonOutOfRange)
	}
	if !validBalanceSource(in.StatedBalanceSource) {
		f.Set("statedBalanceSource", httpx.ReasonInvalid)
	} else if in.StatedBalanceSource != "" && in.StatedBalanceMinor == nil {
		f.Set("statedBalanceSource", access.ReasonNotAllowed)
	}
	switch {
	case in.AmountMinor == 0:
		f.Set("amountMinor", httpx.ReasonInvalid)
	case !inRange(in.AmountMinor):
		f.Set("amountMinor", access.ReasonOutOfRange)
	}
	if in.AccountID <= 0 {
		f.Set("accountId", httpx.ReasonRequired)
	}
	occurredAt := s.now()
	if in.OccurredAt != nil {
		if occurredAt = *in.OccurredAt; occurredAt.After(s.now().Add(MaxFuture)) {
			f.Set("occurredAt", ReasonInFuture)
		}
	}
	note, reason := cleanNote(in.Note)
	if reason != "" {
		f.Set("note", reason)
	}
	if err := f.Err(); err != nil {
		return db.Transaction{}, err
	}
	acc, err := accountRef(ctx, tx, m.HouseholdID, in.AccountID)
	if err != nil {
		return db.Transaction{}, err
	}
	if acc.ArchivedAt != nil {
		return db.Transaction{}, access.Archived("accountId")
	}
	if err := lockAccounts(ctx, tx, acc.ID); err != nil {
		return db.Transaction{}, err
	}
	var exists bool
	if err := tx.Raw.QueryRow(ctx, openingExistsSQL, m.HouseholdID, acc.ID).Scan(&exists); err != nil {
		return db.Transaction{}, err
	}
	if exists {
		return db.Transaction{}, access.Invalid("accountId", ReasonOpeningExists)
	}
	row, isNew, err := s.recordOpening(ctx, tx, m, acc.ID, acc.Currency, in.AmountMinor, rowMeta{
		OccurredAt: occurredAt, MemberID: ownerOr(acc.OwnerMemberID, m.ID), Note: note, Source: SourceApp, ClientID: clientID,
	})
	if err != nil {
		return row, err
	}
	if !isNew {
		// The same author committed this key concurrently.
		same, err := sameRequestOf(ctx, tx, in, row)
		if err == nil && !same {
			err = access.ErrConflict
		}
		return row, err
	}
	if err := checkBalances(ctx, tx, m.HouseholdID, "amountMinor", acc.ID); err != nil {
		return db.Transaction{}, err
	}
	if in.StatedBalanceMinor != nil || in.VerifyBalance {
		var stated httpx.Optional[int64]
		if in.StatedBalanceMinor != nil {
			stated = httpx.Optional[int64]{Set: true, Value: *in.StatedBalanceMinor}
		}
		var verified *bool
		if in.VerifyBalance {
			v := true
			verified = &v
		}
		if err := s.applyBalanceMeta(ctx, tx, m, row, acc.ID, BalanceSetInput{
			StatedBalanceMinor: stated, Source: in.StatedBalanceSource, Verified: verified,
		}, false); err != nil {
			return db.Transaction{}, err
		}
	}
	return row, nil
}
