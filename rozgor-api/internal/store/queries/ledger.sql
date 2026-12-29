-- Ledger queries. They run under RLS (store.WithUser); every one is also
-- scoped by household_id explicitly, so a caller's other households never mix in.

-- name: GetMyMembership :one
SELECT m.id, m.role, h.name AS household_name, h.base_currency, h.timezone
FROM memberships m
JOIN households h ON h.id = m.household_id
WHERE m.household_id = @household_id AND m.user_id = @user_id
  AND m.left_at IS NULL AND h.archived_at IS NULL;

-- ── Accounts ────────────────────────────────────────────────────────────────

-- name: ListAccounts :many
SELECT a.id, a.name, a.type, a.currency, a.owner_member_id, a.card_last4, a.sort_order,
       a.allow_negative, a.archived_at, a.created_at,
       COALESCE((SELECT SUM(p.amount_minor) FROM postings p WHERE p.account_id = a.id), 0)::bigint AS balance_minor
FROM accounts a
WHERE a.household_id = @household_id AND (@include_archived::bool OR a.archived_at IS NULL)
ORDER BY a.sort_order, a.id;

-- name: GetAccount :one
SELECT a.id, a.name, a.type, a.currency, a.owner_member_id, a.card_last4, a.sort_order,
       a.allow_negative, a.archived_at, a.created_at,
       COALESCE((SELECT SUM(p.amount_minor) FROM postings p WHERE p.account_id = a.id), 0)::bigint AS balance_minor
FROM accounts a
WHERE a.id = @id AND a.household_id = @household_id;

-- name: LockAccount :one
-- Serialises balance-dependent writes (adjust) on one account.
SELECT id, currency, archived_at FROM accounts
WHERE id = @id AND household_id = @household_id
FOR UPDATE;

-- name: GetAccountRef :one
SELECT id, currency, archived_at, owner_member_id FROM accounts
WHERE id = @id AND household_id = @household_id;

-- name: CreateAccount :one
INSERT INTO accounts (household_id, name, type, currency, owner_member_id, card_last4, allow_negative)
VALUES (@household_id, @name, @type, @currency, sqlc.narg(owner_member_id), sqlc.narg(card_last4), @allow_negative)
RETURNING id;

-- name: UpdateAccount :execrows
UPDATE accounts SET
  name            = @name,
  owner_member_id = sqlc.narg(owner_member_id),
  card_last4      = sqlc.narg(card_last4),
  sort_order      = @sort_order,
  allow_negative  = @allow_negative,
  archived_at     = CASE WHEN @archived::bool THEN COALESCE(archived_at, now()) ELSE NULL END
WHERE id = @id AND household_id = @household_id;

-- ── Categories ──────────────────────────────────────────────────────────────

-- name: ListCategories :many
SELECT * FROM categories
WHERE household_id = @household_id AND (@include_archived::bool OR archived_at IS NULL)
ORDER BY kind, sort_order, id;

-- name: GetCategory :one
SELECT * FROM categories WHERE id = @id AND household_id = @household_id;

-- name: LockCategories :many
-- Locks the rows in id order, so writers that touch overlapping sets of
-- categories (re-parenting, archiving, adding a child) serialise without
-- deadlocks and see each other's committed result.
SELECT * FROM categories
WHERE household_id = @household_id AND id = ANY(@ids::bigint[])
ORDER BY id
FOR UPDATE;

-- name: ArchiveChildCategories :many
-- Archives the active children of a category (its parent is being archived).
UPDATE categories SET archived_at = now()
WHERE household_id = @household_id AND parent_id = @parent_id AND archived_at IS NULL
RETURNING *;

-- name: CategoryHasChildren :one
SELECT EXISTS (SELECT 1 FROM categories WHERE parent_id = @id AND household_id = @household_id);

-- name: NextCategorySortOrder :one
-- After the last category of the level, but before the trailing system
-- categories ("Qarzdan kechish" / "Kechilgan qarz" at 980, the catch-all
-- "Boshqa xarajatlar" / "Boshqa daromad" at 990) when the level has them.
SELECT LEAST(
         COALESCE(MAX(sort_order::bigint) FILTER (
           WHERE system_key IS NULL OR system_key NOT IN ('other_expense', 'other_income', 'debt_writeoff', 'debt_forgiven')), 0) + 10,
         COALESCE(MIN(sort_order::bigint) FILTER (
           WHERE system_key IN ('other_expense', 'other_income', 'debt_writeoff', 'debt_forgiven')) - 1, 2147483647)
       )::int
FROM categories
WHERE household_id = @household_id AND kind = @kind
  AND parent_id IS NOT DISTINCT FROM sqlc.narg(parent_id)::bigint;

-- name: CreateCategory :one
INSERT INTO categories (household_id, kind, parent_id, name, icon, sort_order)
VALUES (@household_id, @kind, sqlc.narg(parent_id), @name, @icon, @sort_order)
RETURNING *;

-- name: UpdateCategory :one
UPDATE categories SET
  parent_id   = sqlc.narg(parent_id),
  name        = @name,
  icon        = @icon,
  sort_order  = @sort_order,
  archived_at = CASE WHEN @archived::bool THEN COALESCE(archived_at, now()) ELSE NULL END
WHERE id = @id AND household_id = @household_id
RETURNING *;

-- ── Transactions ────────────────────────────────────────────────────────────

-- name: GetTransaction :one
SELECT * FROM transactions WHERE id = @id AND household_id = @household_id;

-- name: LockTransaction :one
SELECT * FROM transactions WHERE id = @id AND household_id = @household_id FOR UPDATE;

-- name: GetTransactionByClientID :one
-- The key is unique per author (transactions_client_id_uq).
SELECT * FROM transactions
WHERE household_id = @household_id AND created_by = @created_by AND client_id = @client_id;

-- name: FindPossibleDuplicate :one
-- The rule is in internal/ledger/duplicate.go: close_from..close_to is the
-- ±5 minutes, wide_from..wide_to the hours in which a hand-written entry of
-- the same operation is expected (it includes the former). out_account and
-- in_account are the draft's accounts the money left and came to.
SELECT t.id
FROM transactions t
WHERE t.household_id = @household_id
  AND ((t.amount_minor = @amount_minor AND t.currency = @currency
        AND ((t.type = @type AND NOT @is_move::boolean)
             OR (t.type IN ('expense', 'debt_out', 'transfer') AND t.account_id = sqlc.narg('out_account')::bigint)
             OR (t.type IN ('income', 'debt_in') AND t.account_id = sqlc.narg('in_account')::bigint)))
       OR (t.type = 'transfer' AND t.to_account_id = sqlc.narg('in_account')::bigint
           AND t.to_amount_minor = @amount_minor AND t.to_currency = @currency))
  AND t.occurred_at BETWEEN @wide_from AND @wide_to
  AND t.related_id IS NULL
  AND t.id > @after_id
  AND t.id <> ALL (@except_ids::bigint[])
  AND (sqlc.narg('receipt_ref')::text IS NULL OR t.receipt_ref IS NULL)
  AND (t.occurred_at BETWEEN @close_from AND @close_to
       OR NOT EXISTS (
         SELECT 1
         FROM transaction_balances b
         WHERE b.transaction_id = t.id
           AND b.stated_source = 'bank'
           AND b.stated_balance_minor IS DISTINCT FROM sqlc.narg('balance_after')::bigint
           AND ((t.type = @type AND NOT @is_move::boolean) OR b.account_id = sqlc.narg('account_id')::bigint)))
ORDER BY
  CASE WHEN t.account_id = sqlc.narg('out_account')::bigint OR t.account_id = sqlc.narg('in_account')::bigint
            OR t.to_account_id = sqlc.narg('in_account')::bigint THEN 0 ELSE 1 END,
  ABS(EXTRACT(EPOCH FROM (t.occurred_at - @target_at::timestamptz))),
  t.id
LIMIT 1;

-- name: InsertTransaction :one
-- A repeated client_id of the same author inserts nothing (no row returned);
-- a concurrent insert of the same key waits for the other transaction and
-- then inserts nothing.
INSERT INTO transactions (household_id, type, occurred_at, amount_minor, currency, account_id,
                          to_account_id, to_amount_minor, to_currency, category_id, member_id,
                          note, source, client_id, created_by, debt_id, debt_delta_minor,
                          related_id, purpose, confirm_status, confirm_member_id,
                          utility_service_id, utility_period, recurring_rule_id, recurring_due_on,
                          receipt_ref)
VALUES (@household_id, @type, @occurred_at, @amount_minor, @currency, sqlc.narg(account_id),
        sqlc.narg(to_account_id), sqlc.narg(to_amount_minor), sqlc.narg(to_currency),
        sqlc.narg(category_id), @member_id, @note, @source, sqlc.narg(client_id), @created_by,
        sqlc.narg(debt_id), sqlc.narg(debt_delta_minor), sqlc.narg(related_id), sqlc.narg(purpose),
        @confirm_status, sqlc.narg(confirm_member_id),
        sqlc.narg(utility_service_id), sqlc.narg(utility_period), sqlc.narg(recurring_rule_id),
        sqlc.narg(recurring_due_on), sqlc.narg(receipt_ref))
ON CONFLICT (household_id, created_by, client_id) WHERE client_id IS NOT NULL DO NOTHING
RETURNING *;

-- name: UpdateTransactionHeader :one
UPDATE transactions SET
  occurred_at        = @occurred_at,
  amount_minor       = @amount_minor,
  currency           = @currency,
  account_id         = sqlc.narg(account_id),
  to_account_id      = sqlc.narg(to_account_id),
  to_amount_minor    = sqlc.narg(to_amount_minor),
  to_currency        = sqlc.narg(to_currency),
  category_id        = sqlc.narg(category_id),
  member_id          = @member_id,
  note               = @note,
  debt_id            = sqlc.narg(debt_id),
  debt_delta_minor   = sqlc.narg(debt_delta_minor),
  purpose            = sqlc.narg(purpose),
  confirm_status     = @confirm_status,
  confirm_member_id  = sqlc.narg(confirm_member_id),
  confirm_decided_at = sqlc.narg(confirm_decided_at),
  utility_service_id = sqlc.narg(utility_service_id),
  utility_period     = sqlc.narg(utility_period)
WHERE id = @id AND household_id = @household_id
RETURNING *;

-- name: DeleteTransaction :execrows
DELETE FROM transactions WHERE id = @id AND household_id = @household_id;

-- name: ListRelatedTransactions :many
-- The transactions linked to id (the fee of a transfer).
SELECT * FROM transactions WHERE related_id = @id AND household_id = @household_id ORDER BY id;

-- name: GetSystemCategory :one
SELECT * FROM categories WHERE household_id = @household_id AND system_key = @system_key;

-- name: ListPostings :many
SELECT * FROM postings WHERE transaction_id = @transaction_id AND household_id = @household_id ORDER BY id;

-- name: ListTransactions :many
SELECT * FROM transactions t
WHERE t.household_id = @household_id
  AND (sqlc.narg(from_at)::timestamptz IS NULL OR t.occurred_at >= sqlc.narg(from_at)::timestamptz)
  AND (sqlc.narg(to_at)::timestamptz IS NULL OR t.occurred_at < sqlc.narg(to_at)::timestamptz)
  AND (sqlc.narg(type)::text IS NULL OR t.type = sqlc.narg(type)::text)
  AND (sqlc.narg(account_id)::bigint IS NULL
       OR t.account_id = sqlc.narg(account_id)::bigint OR t.to_account_id = sqlc.narg(account_id)::bigint)
  AND (sqlc.narg(category_id)::bigint IS NULL OR t.category_id IN (
         SELECT c.id FROM categories c
         WHERE c.household_id = @household_id
           AND (c.id = sqlc.narg(category_id)::bigint OR c.parent_id = sqlc.narg(category_id)::bigint)))
  AND (sqlc.narg(member_id)::bigint IS NULL OR t.member_id = sqlc.narg(member_id)::bigint)
  AND (sqlc.narg(q)::text IS NULL OR t.note ILIKE '%' || sqlc.narg(q)::text || '%')
  AND (sqlc.narg(debt_id)::bigint IS NULL OR t.debt_id = sqlc.narg(debt_id)::bigint)
  AND (sqlc.narg(awaiting_member_id)::bigint IS NULL
       OR (t.confirm_status = 'pending' AND t.confirm_member_id = sqlc.narg(awaiting_member_id)::bigint))
  AND (sqlc.narg(rejected_author_id)::bigint IS NULL
       OR (t.confirm_status = 'rejected' AND t.created_by = sqlc.narg(rejected_author_id)::bigint))
  AND (sqlc.narg(related_id)::bigint IS NULL OR t.related_id = sqlc.narg(related_id)::bigint)
  AND (sqlc.narg(utility_service_id)::bigint IS NULL OR t.utility_service_id = sqlc.narg(utility_service_id)::bigint)
  AND (sqlc.narg(recurring_rule_id)::bigint IS NULL OR t.recurring_rule_id = sqlc.narg(recurring_rule_id)::bigint)
  AND (sqlc.narg(utility_period)::date IS NULL OR t.utility_period = sqlc.narg(utility_period)::date)
  -- 6-bosqich: a child's history is its own wallet (also enforced by RLS).
  AND (sqlc.narg(wallet_member_id)::bigint IS NULL
       OR t.account_id IN (SELECT a.id FROM accounts a
                           WHERE a.household_id = @household_id AND a.owner_member_id = sqlc.narg(wallet_member_id)::bigint)
       OR t.to_account_id IN (SELECT a.id FROM accounts a
                              WHERE a.household_id = @household_id AND a.owner_member_id = sqlc.narg(wallet_member_id)::bigint))
  AND (sqlc.narg(cursor_at)::timestamptz IS NULL
       OR (t.occurred_at, t.id) < (sqlc.narg(cursor_at)::timestamptz, sqlc.narg(cursor_id)::bigint))
ORDER BY t.occurred_at DESC, t.id DESC
LIMIT @lim;

-- name: GetTransactionByReceipt :one
-- The transaction that recorded a fiscal receipt, if the caller can see it
-- (6-bosqich; a receipt is unique per household: transactions_receipt_uq).
SELECT id FROM transactions WHERE household_id = @household_id AND receipt_ref = @receipt_ref;

-- name: ListWalletAccountIDs :many
-- The accounts a member owns (a child's wallet, 6-bosqich).
SELECT id FROM accounts WHERE household_id = @household_id AND owner_member_id = @member_id ORDER BY id;

-- ── Summary (from postings: the category legs) ──────────────────────────────
-- Every category posting counts under its category's kind: expense and income
-- and, from 2-bosqich, debt_charge (purchase on credit, write-off, surcharge).
-- transfer, opening, adjustment, debt_out and debt_in have no category leg,
-- so they are neither expense nor income.

-- name: SummaryByCategory :many
SELECT p.category_id::bigint AS category_id, c.kind, p.currency,
       SUM(CASE WHEN c.kind = 'expense' THEN p.amount_minor ELSE -p.amount_minor END)::bigint AS total_minor,
       COUNT(DISTINCT t.id)::int AS tx_count
FROM postings p
JOIN transactions t ON t.id = p.transaction_id AND t.household_id = p.household_id
JOIN categories c ON c.id = p.category_id AND c.household_id = p.household_id
WHERE p.household_id = @household_id AND p.leg = 'category'
  AND t.occurred_at >= @from_at AND t.occurred_at < @to_at
  AND (sqlc.narg(wallet_member_id)::bigint IS NULL
       OR t.account_id IN (SELECT a.id FROM accounts a
                           WHERE a.household_id = @household_id AND a.owner_member_id = sqlc.narg(wallet_member_id)::bigint))
GROUP BY p.category_id, c.kind, p.currency
ORDER BY total_minor DESC, p.category_id, p.currency;

-- name: SummaryByMember :many
SELECT t.member_id, p.currency,
       COALESCE(SUM(p.amount_minor) FILTER (WHERE c.kind = 'expense'), 0)::bigint AS expense_minor,
       COALESCE(-SUM(p.amount_minor) FILTER (WHERE c.kind = 'income'), 0)::bigint AS income_minor
FROM postings p
JOIN transactions t ON t.id = p.transaction_id AND t.household_id = p.household_id
JOIN categories c ON c.id = p.category_id AND c.household_id = p.household_id
WHERE p.household_id = @household_id AND p.leg = 'category'
  AND t.occurred_at >= @from_at AND t.occurred_at < @to_at
  AND (sqlc.narg(wallet_member_id)::bigint IS NULL
       OR t.account_id IN (SELECT a.id FROM accounts a
                           WHERE a.household_id = @household_id AND a.owner_member_id = sqlc.narg(wallet_member_id)::bigint))
GROUP BY t.member_id, p.currency
ORDER BY t.member_id, p.currency;

-- ── Learned phrases (6-bosqich) ─────────────────────────────────────────────

-- name: GetEntryAlias :one
-- The category taught for a normalized phrase. A read only: smart-entry
-- drafts write nothing, so the use is not counted.
SELECT category_id FROM entry_aliases WHERE household_id = @household_id AND phrase = @phrase;

-- ── Audit ───────────────────────────────────────────────────────────────────

-- name: InsertAudit :exec
INSERT INTO audit_log (household_id, actor_member_id, action, entity_id, before, after)
VALUES (@household_id, sqlc.narg(actor_member_id), @action, sqlc.narg(entity_id), sqlc.narg(before), sqlc.narg(after));
