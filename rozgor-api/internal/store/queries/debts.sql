-- Counterparties and debts (2-bosqich). Under RLS (store.WithUser), scoped by
-- household_id explicitly. A debt's balance is the sum of debt_delta_minor of
-- its transactions.

-- ── Counterparties ──────────────────────────────────────────────────────────

-- name: ListCounterparties :many
SELECT * FROM counterparties
WHERE household_id = @household_id AND (@include_archived::bool OR archived_at IS NULL)
ORDER BY lower(name), id;

-- name: GetCounterparty :one
SELECT * FROM counterparties WHERE id = @id AND household_id = @household_id;

-- name: LockCounterparty :one
SELECT * FROM counterparties WHERE id = @id AND household_id = @household_id FOR UPDATE;

-- name: CreateCounterparty :one
INSERT INTO counterparties (household_id, name, kind, phone, note)
VALUES (@household_id, @name, @kind, sqlc.narg(phone), @note)
RETURNING *;

-- name: UpdateCounterparty :one
UPDATE counterparties SET
  name        = @name,
  kind        = @kind,
  phone       = sqlc.narg(phone),
  note        = @note,
  archived_at = CASE WHEN @archived::bool THEN COALESCE(archived_at, now()) ELSE NULL END
WHERE id = @id AND household_id = @household_id
RETURNING *;

-- ── Debts ───────────────────────────────────────────────────────────────────

-- name: ListDebts :many
-- state: 'open', 'closed' or 'all'.
SELECT d.*,
       COALESCE((SELECT SUM(t.debt_delta_minor) FROM transactions t WHERE t.debt_id = d.id), 0)::bigint AS balance_minor
FROM debts d
WHERE d.household_id = @household_id
  AND (@state::text = 'all'
       OR (@state::text = 'open' AND d.closed_at IS NULL)
       OR (@state::text = 'closed' AND d.closed_at IS NOT NULL))
ORDER BY d.closed_at IS NOT NULL, d.id;

-- name: GetDebt :one
SELECT d.*,
       COALESCE((SELECT SUM(t.debt_delta_minor) FROM transactions t WHERE t.debt_id = d.id), 0)::bigint AS balance_minor
FROM debts d
WHERE d.id = @id AND d.household_id = @household_id;

-- name: LockDebt :one
-- Serialises every write that changes or depends on the debt's balance
-- (movements, closing): the row lock needs the debts UPDATE policy, which
-- every role that may write movements has.
SELECT * FROM debts WHERE id = @id AND household_id = @household_id FOR UPDATE;

-- name: DebtBalance :one
SELECT COALESCE(SUM(debt_delta_minor), 0)::bigint FROM transactions
WHERE debt_id = @debt_id AND household_id = @household_id;

-- name: CreateExternalDebt :one
INSERT INTO debts (household_id, kind, direction, counterparty_id, member_id, currency, title,
                   opened_on, due_on, plan_amount_minor, plan_day, client_id, created_by)
VALUES (@household_id, 'external', @direction, @counterparty_id, @member_id, @currency, @title,
        @opened_on, sqlc.narg(due_on), sqlc.narg(plan_amount_minor), sqlc.narg(plan_day), sqlc.narg(client_id), @created_by)
RETURNING id;

-- name: GetDebtIDByClientID :one
-- The debt an author already opened with this client key.
SELECT id FROM debts
WHERE household_id = @household_id AND created_by = @created_by AND client_id = @client_id;

-- name: UpdateDebt :exec
UPDATE debts SET
  member_id         = sqlc.narg(member_id),
  title             = @title,
  due_on            = sqlc.narg(due_on),
  plan_amount_minor = sqlc.narg(plan_amount_minor),
  plan_day          = sqlc.narg(plan_day),
  closed_at         = CASE WHEN @closed::bool THEN COALESCE(closed_at, now()) ELSE NULL END
WHERE id = @id AND household_id = @household_id;

-- name: FindInternalDebt :one
SELECT * FROM debts
WHERE household_id = @household_id AND kind = 'internal'
  AND member_a_id = @member_a_id AND member_b_id = @member_b_id AND currency = @currency
FOR UPDATE;

-- name: InsertInternalDebt :exec
-- The pair row is unique (debts_internal_pair_uq); a concurrent first use waits
-- for the other insert and then inserts nothing.
INSERT INTO debts (household_id, kind, member_a_id, member_b_id, currency, created_by)
VALUES (@household_id, 'internal', @member_a_id, @member_b_id, @currency, @created_by)
ON CONFLICT DO NOTHING;

-- ── Notifications (insert: user or system path) ─────────────────────────────

-- name: EnqueueNotification :execrows
-- A repeated (user, dedupe_key) inserts nothing. No conflict target: the
-- application role has no SELECT on notifications.
INSERT INTO notifications (household_id, user_id, kind, payload, dedupe_key, send_after)
VALUES (@household_id, @user_id, @kind, @payload, @dedupe_key, @send_after)
ON CONFLICT DO NOTHING;
