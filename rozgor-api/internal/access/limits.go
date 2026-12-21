package access

import (
	"context"
	"strconv"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// Limit is one per-household limit of the contract ("Chegaralar").
type Limit struct {
	Kind  string // accounts | categories | members | invites | debts | counterparties | properties | utility_services | recurring_rules
	Max   int64
	class int32  // advisory lock class
	count string // counts the household's rows ($1 = household id)
}

// The household limits. Archived accounts and categories count (they are
// still rows); members are the active ones (virtual members included);
// invites are the usable ones (not revoked, not expired, not used up).
var (
	LimitAccounts   = Limit{"accounts", 100, lockClassAccounts, `SELECT count(*) FROM accounts WHERE household_id = $1`}
	LimitCategories = Limit{"categories", 300, lockClassCategories, `SELECT count(*) FROM categories WHERE household_id = $1`}
	LimitMembers    = Limit{"members", 50, lockClassMembers, `SELECT count(*) FROM memberships WHERE household_id = $1 AND left_at IS NULL`}
	LimitInvites    = Limit{"invites", 20, lockClassInvites, `SELECT count(*) FROM household_invites
		WHERE household_id = $1 AND revoked_at IS NULL AND expires_at > now() AND used_count < max_uses`}
	// Debts count the open external debts only: a closed debt cannot be
	// deleted, and internal debts (one row per member pair and currency) are
	// bounded by the members limit and created implicitly by transfers.
	LimitDebts = Limit{"debts", 300, lockClassDebts, `SELECT count(*) FROM debts
		WHERE household_id = $1 AND kind = 'external' AND closed_at IS NULL`}
	LimitCounterparties = Limit{"counterparties", 300, lockClassCounterparties, `SELECT count(*) FROM counterparties WHERE household_id = $1`}
	// 3-bosqich. Archived rows count, as for accounts and categories: there is
	// no delete, and an archived row can be restored.
	LimitProperties      = Limit{"properties", 20, lockClassProperties, `SELECT count(*) FROM properties WHERE household_id = $1`}
	LimitUtilityServices = Limit{"utility_services", 100, lockClassUtilityServices, `SELECT count(*) FROM utility_services WHERE household_id = $1`}
	LimitRecurringRules  = Limit{"recurring_rules", 100, lockClassRecurringRules, `SELECT count(*) FROM recurring_rules WHERE household_id = $1`}
	// 4-bosqich. Only active (not archived) budgets and goals count:
	// archiving is how they are removed, and an archived one can be replaced.
	LimitBudgets = Limit{"budgets", 100, lockClassBudgets, `SELECT count(*) FROM budgets WHERE household_id = $1 AND archived_at IS NULL`}
	LimitGoals   = Limit{"goals", 50, lockClassGoals, `SELECT count(*) FROM goals WHERE household_id = $1 AND archived_at IS NULL`}
	// 5-bosqich. LimitCircles is per household (the circles it is active in,
	// archived circles included: they can be restored); the circle limits
	// take the circle id as $1: active households, open pots, usable
	// invites. LimitGifts is per household.
	LimitCircles          = Limit{"circles", 10, lockClassCircles, `SELECT count(*) FROM circle_households WHERE household_id = $1 AND left_at IS NULL`}
	LimitCircleHouseholds = Limit{"circle_households", 30, lockClassCircleHouseholds,
		`SELECT count(*) FROM circle_households WHERE circle_id = $1 AND left_at IS NULL`}
	LimitOpenPots      = Limit{"pots", 100, lockClassOpenPots, `SELECT count(*) FROM circle_pots WHERE circle_id = $1 AND closed_at IS NULL`}
	LimitCircleInvites = Limit{"circle_invites", 20, lockClassCircleInvites, `SELECT count(*) FROM circle_invites
		WHERE circle_id = $1 AND revoked_at IS NULL AND expires_at > now() AND used_count < max_uses`}
	LimitGifts = Limit{"gifts", 5000, lockClassGifts, `SELECT count(*) FROM gift_records WHERE household_id = $1`}
	// Pocket money rules per household; archived ones count (they can be restored).
	LimitPocketRules = Limit{"pocket_money_rules", 50, lockClassPocketRules, `SELECT count(*) FROM pocket_money_rules WHERE household_id = $1`}
	// Checkpoints of one account: $1 is the account id.
	LimitAccountCheckpoints = Limit{"account_checkpoints", 500, lockClassAccountCheckpoints,
		`SELECT count(*) FROM account_checkpoints WHERE account_id = $1`}
	// Note rules of the bank statement tool per household. Its lock also
	// serialises every write of the household's rules (the upsert key).
	LimitStatementRules = Limit{"statement_rules", 500, lockClassStatementRules,
		`SELECT count(*) FROM statement_rules WHERE household_id = $1`}
	// Items on the household's shopping list (done ones do not count). Its
	// lock also serialises the writes that set an item's key (adding,
	// renaming), so a key is checked and written under it.
	LimitShoppingItems = Limit{"shopping_items", 200, lockClassShoppingItems,
		`SELECT count(*) FROM shopping_items WHERE household_id = $1 AND done_at IS NULL`}
)

// Advisory lock classes (the first key of pg_advisory_xact_lock(int, int)).
// The second key is the household or account id folded into 31 bits; a
// collision only makes two unrelated writers wait for each other.
const (
	lockClassAccounts           int32 = 0x525a0001
	lockClassCategories         int32 = 0x525a0002
	lockClassMembers            int32 = 0x525a0003
	lockClassInvites            int32 = 0x525a0004
	lockClassDebts              int32 = 0x525a0005
	lockClassCounterparties     int32 = 0x525a0006
	lockClassProperties         int32 = 0x525a0007
	lockClassUtilityServices    int32 = 0x525a0008
	lockClassRecurringRules     int32 = 0x525a0009
	lockClassBudgets            int32 = 0x525a000a
	lockClassGoals              int32 = 0x525a000b
	lockClassCircles            int32 = 0x525a000c
	lockClassCircleHouseholds   int32 = 0x525a000d
	lockClassOpenPots           int32 = 0x525a000e
	lockClassCircleInvites      int32 = 0x525a000f
	lockClassGifts              int32 = 0x525a0014
	lockClassPocketRules        int32 = 0x525a0b01
	lockClassAccountCheckpoints int32 = 0x525a0b02
	lockClassStatementRules     int32 = 0x525a0b03
	lockClassShoppingItems      int32 = 0x525a0b04
	// LockClassPot serialises the writes of one circle pot (entries, members)
	// and the checks that depend on its positions (leaving the circle, the
	// bounds of its sums).
	LockClassPot int32 = 0x525a0015
	// LockClassCircle serialises changes of one circle's admins and member
	// households (the last-admin rule).
	LockClassCircle int32 = 0x525a0016
	// LockClassAccountBalance serialises writes that change or depend on an
	// account's balance (ledger package).
	LockClassAccountBalance int32 = 0x525a0010
	// LockClassMeterReadings serialises writes of one service's meter
	// readings (create, update, delete), so the ordering checks against the
	// neighbouring readings see each other's result.
	LockClassMeterReadings int32 = 0x525a0011
	// LockClassRecurringRule serialises the writes that move one recurring
	// rule's due date (a payment, a skip, a deleted payment, an edit). A row
	// lock would need the rule's UPDATE policy, which a proxy (who may pay and
	// skip) does not have.
	LockClassRecurringRule int32 = 0x525a0012
	// LockClassUtilityBill serialises "record this bill once" payments of one
	// utility service, so two members answering the same reminder cannot both
	// record it.
	LockClassUtilityBill int32 = 0x525a0013
	// LockClassReceipt serialises the recording of one fiscal receipt in a
	// household (6-bosqich), so of two concurrent creates with the same
	// receiptRef the second sees the first and answers duplicate_receipt.
	LockClassReceipt int32 = 0x525a0017
	// LockClassPhrases serialises the teaching of learned phrases of one
	// household (their bound, ledger.MaxPhrases).
	LockClassPhrases int32 = 0x525a0018
	// LockClassConfirmMember (key: the membership id) orders "ask this member
	// to confirm" against "this member leaves": the ledger takes it shared
	// before it picks a member as the one to confirm, the member's leaving
	// takes it exclusive before cancelling what is pending for them
	// (ledger.MemberLeft). A row lock would need the memberships UPDATE
	// policy, which most writers (adult, proxy) do not have.
	LockClassConfirmMember int32 = 0x525a0019
	// LockClassBatch (key: the household) lets one transaction batch
	// (ledger.ApplyBatch) run at a time in a household. It is only ever
	// tried (TryXactLock): a second batch is answered at once instead of
	// queueing behind the first.
	LockClassBatch int32 = 0x525a001a
	// LockClassIngestTokens (key: userID^householdID) serialises creation of
	// personal phone notification ingest tokens per user per household.
	LockClassIngestTokens int32 = 0x525a001b
)

// LimitError is the concrete ErrLimitReached.
type LimitError struct {
	Kind string
	Max  int64
}

func (e *LimitError) Error() string {
	return "limit reached: at most " + strconv.FormatInt(e.Max, 10) + " " + e.Kind
}

func (e *LimitError) Is(target error) bool { return target == ErrLimitReached }

// XactLock takes a transaction-scoped advisory lock (released at commit or
// rollback). It needs no table privileges, so it works under RLS for every
// role, unlike SELECT … FOR UPDATE.
func XactLock(ctx context.Context, tx *store.Tx, class int32, id int64) error {
	_, err := tx.Raw.Exec(ctx, "SELECT pg_advisory_xact_lock($1::int, $2::int)", class, int32(id&0x7fffffff))
	return err
}

// XactLockShared is XactLock in shared mode: holders of the shared lock do
// not wait for each other, only for (and block) an exclusive holder.
func XactLockShared(ctx context.Context, tx *store.Tx, class int32, id int64) error {
	_, err := tx.Raw.Exec(ctx, "SELECT pg_advisory_xact_lock_shared($1::int, $2::int)", class, int32(id&0x7fffffff))
	return err
}

// TryXactLock is XactLock without waiting: it reports whether the lock was
// granted, and a granted lock is held until the end of the transaction.
func TryXactLock(ctx context.Context, tx *store.Tx, class int32, id int64) (bool, error) {
	var ok bool
	err := tx.Raw.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock($1::int, $2::int)", class, int32(id&0x7fffffff)).Scan(&ok)
	return ok, err
}

// Room serialises creations of l's kind in the household until the end of
// the transaction and reports whether one more fits. Because the count runs
// after the lock is granted (READ COMMITTED: a fresh snapshot per statement),
// it sees every row committed by the previous holder, so concurrent creates
// cannot overshoot the limit.
func Room(ctx context.Context, tx *store.Tx, householdID int64, l Limit) (bool, error) {
	if err := XactLock(ctx, tx, l.class, householdID); err != nil {
		return false, err
	}
	var n int64
	if err := tx.Raw.QueryRow(ctx, l.count, householdID).Scan(&n); err != nil {
		return false, err
	}
	return n < l.Max, nil
}

// Lock takes Room's lock for l without counting: it serialises creations of
// l's kind in the household until the end of the transaction.
func Lock(ctx context.Context, tx *store.Tx, householdID int64, l Limit) error {
	return XactLock(ctx, tx, l.class, householdID)
}

// ReserveWhole is Reserve for a caller whom row-level security shows only
// part of the household's rows (a child sees only its own goals), so the
// count under RLS would be too low. The count alone runs as the connection
// owner (store.Tx.AsSystem), bounded by householdID, which the caller's
// membership was validated for under RLS; it returns nothing but a number.
func ReserveWhole(ctx context.Context, tx *store.Tx, householdID int64, l Limit) error {
	if err := XactLock(ctx, tx, l.class, householdID); err != nil {
		return err
	}
	var n int64
	if err := tx.AsSystem(ctx, func() error { return tx.Raw.QueryRow(ctx, l.count, householdID).Scan(&n) }); err != nil {
		return err
	}
	if n >= l.Max {
		return &LimitError{Kind: l.Kind, Max: l.Max}
	}
	return nil
}

// Reserve is Room that answers a *LimitError when the limit is reached.
func Reserve(ctx context.Context, tx *store.Tx, householdID int64, l Limit) error {
	ok, err := Room(ctx, tx, householdID, l)
	if err == nil && !ok {
		return &LimitError{Kind: l.Kind, Max: l.Max}
	}
	return err
}

// ReserveN is Reserve for n new rows at once: a *LimitError unless all of
// them fit (none is created then).
func ReserveN(ctx context.Context, tx *store.Tx, householdID int64, l Limit, n int64) error {
	if err := XactLock(ctx, tx, l.class, householdID); err != nil {
		return err
	}
	var have int64
	if err := tx.Raw.QueryRow(ctx, l.count, householdID).Scan(&have); err != nil {
		return err
	}
	if have+n > l.Max {
		return &LimitError{Kind: l.Kind, Max: l.Max}
	}
	return nil
}
