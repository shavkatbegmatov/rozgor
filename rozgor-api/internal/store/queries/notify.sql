-- Notification outbox: delivery and reminder scheduling. System path only
-- (store.WithSystem, the scheduler); the application role may only insert.

-- name: ClaimDueNotifications :many
-- Leases a bounded batch of due rows to this delivery run in one short
-- statement: send_after moves to the end of the lease and attempts counts the
-- claim, so another runner (another instance during a deploy) neither sees
-- them now nor before the lease expires. Rows another runner is claiming at
-- this moment are skipped. due_at is the row's send_after before the claim
-- (the delivery order, and what a release puts back).
WITH due AS (
  SELECT n.id, n.send_after AS due_at
  FROM notifications n
  WHERE n.sent_at IS NULL AND n.send_after <= @now AND n.attempts < @max_attempts
  ORDER BY n.send_after, n.id
  LIMIT @lim
  FOR UPDATE SKIP LOCKED
)
UPDATE notifications n
SET send_after = @lease_until, attempts = n.attempts + 1
FROM due, users u
WHERE n.id = due.id AND u.id = n.user_id
RETURNING n.id, n.household_id, n.user_id, n.kind, n.payload, n.dedupe_key, n.attempts, n.created_at,
          due.due_at, u.telegram_id, u.locale;

-- name: MarkNotificationSent :exec
-- The claim already counted the attempt.
UPDATE notifications SET sent_at = @now, last_error = NULL WHERE id = @id;

-- name: MarkNotificationFailed :exec
-- Only while the row is still this run's claim (attempts unchanged since).
UPDATE notifications SET attempts = @attempts, last_error = @last_error, send_after = @send_after
WHERE id = @id AND sent_at IS NULL AND attempts = @claimed_attempts;

-- name: ReleaseNotification :exec
-- Gives a claimed row that was never attempted back as it was.
UPDATE notifications SET attempts = attempts - 1, send_after = @send_after
WHERE id = @id AND sent_at IS NULL AND attempts = @claimed_attempts;

-- name: DeleteNotification :exec
DELETE FROM notifications WHERE id = @id;

-- name: DeleteOldNotifications :execrows
-- Sent or not: after a few days a notification is no longer worth sending.
DELETE FROM notifications WHERE created_at < @before;

-- name: ConfirmRequestCurrent :one
-- A confirmation request is still worth sending: the transaction is pending
-- for this user and no newer request for it exists.
SELECT (EXISTS (
  SELECT 1 FROM transactions t
  JOIN memberships m ON m.id = t.confirm_member_id
  WHERE t.id = @transaction_id AND t.confirm_status = 'pending' AND m.user_id = @user_id AND m.left_at IS NULL
) AND NOT EXISTS (
  SELECT 1 FROM notifications n
  WHERE n.user_id = @user_id AND n.kind = 'confirm_request' AND n.id > @id
    AND (n.payload->>'transactionId')::bigint = @transaction_id
))::bool AS current;

-- name: RecipientRole :one
-- The recipient's role in the notification's household, if they are still an
-- active member of it and the household is not archived (no row otherwise).
SELECT m.role FROM memberships m
JOIN households h ON h.id = m.household_id AND h.archived_at IS NULL
WHERE m.household_id = @household_id AND m.user_id = @user_id AND m.left_at IS NULL
LIMIT 1;

-- name: DropNotification :exec
-- Marks a row that is no longer worth sending as done (its dedupe key stays taken).
UPDATE notifications SET sent_at = @now, last_error = 'dropped: no longer current' WHERE id = @id;

-- name: DebtReminderCurrent :one
-- A reminder is still worth sending: the debt is open with a non-zero balance.
SELECT EXISTS (
  SELECT 1 FROM debts d
  WHERE d.id = @debt_id AND d.closed_at IS NULL
    AND COALESCE((SELECT SUM(t.debt_delta_minor) FROM transactions t WHERE t.debt_id = d.id), 0) <> 0
)::bool AS current;

-- name: ListReminderDebts :many
-- Open external debts with a due date or a payment plan and a non-zero
-- balance, with what a reminder needs: the household's time zone and the
-- recipient (the responsible member's user, or the creator's when that
-- member is virtual, has left or cannot read the ledger). A recipient must be
-- a real, active member whose role can read the ledger (access.ReadLedger:
-- every role but child); without one the debt gets no reminder.
SELECT d.id, d.household_id, d.direction, d.currency, d.title, d.due_on, d.plan_amount_minor, d.plan_day,
       d.counterparty_id, c.name AS counterparty_name, h.timezone,
       b.balance_minor,
       COALESCE(rm.user_id, cm.user_id)::bigint AS user_id
FROM debts d
JOIN households h ON h.id = d.household_id AND h.archived_at IS NULL
JOIN counterparties c ON c.id = d.counterparty_id
JOIN memberships cm ON cm.id = d.created_by
LEFT JOIN memberships rm ON rm.id = d.member_id AND rm.left_at IS NULL AND rm.user_id IS NOT NULL
                          AND rm.role IN ('owner', 'adult', 'proxy', 'viewer')
CROSS JOIN LATERAL (
  SELECT COALESCE(SUM(t.debt_delta_minor), 0)::bigint AS balance_minor
  FROM transactions t WHERE t.debt_id = d.id
) b
WHERE d.kind = 'external' AND d.closed_at IS NULL
  AND (d.due_on IS NOT NULL OR d.plan_day IS NOT NULL)
  AND b.balance_minor <> 0
  AND (rm.user_id IS NOT NULL OR (cm.left_at IS NULL AND cm.user_id IS NOT NULL
                                   AND cm.role IN ('owner', 'adult', 'proxy', 'viewer')))
ORDER BY d.id;

-- ── 3-bosqich: utility and recurring reminders ──────────────────────────────

-- name: ListReminderUtilityServices :many
-- Active services (the service, its property and the household not archived)
-- with a billing or reading day, once per recipient: every real owner and
-- adult of the household (those who manage the services and pay the bills).
SELECT s.id, s.household_id, s.property_id, p.name AS property_name, s.kind, s.name, s.provider,
       s.account_number, s.unit, s.currency, s.billing_day, s.reading_day, h.timezone,
       m.user_id::bigint AS user_id
FROM utility_services s
JOIN properties p ON p.id = s.property_id AND p.household_id = s.household_id AND p.archived_at IS NULL
JOIN households h ON h.id = s.household_id AND h.archived_at IS NULL
JOIN memberships m ON m.household_id = s.household_id AND m.role IN ('owner', 'adult') AND m.left_at IS NULL
                  AND m.user_id IS NOT NULL
WHERE s.archived_at IS NULL AND (s.billing_day IS NOT NULL OR s.reading_day IS NOT NULL)
ORDER BY s.id, m.id;

-- name: UtilityBillOpen :one
-- A billing reminder is still worth sending: the service, its property and
-- household are active, it has a billing day, and no expense linked to it is
-- for the bill of bill_on's month (transactions.utility_period), whenever it
-- was paid: a bill paid the day before its billing date stays paid, and a
-- late payment of last month's bill does not silence this month's.
SELECT EXISTS (
  SELECT 1 FROM utility_services s
  JOIN properties p ON p.id = s.property_id AND p.household_id = s.household_id AND p.archived_at IS NULL
  JOIN households h ON h.id = s.household_id AND h.archived_at IS NULL
  WHERE s.id = @service_id AND s.archived_at IS NULL AND s.billing_day IS NOT NULL
    AND NOT EXISTS (
      SELECT 1 FROM transactions t
      WHERE t.utility_service_id = s.id AND t.household_id = s.household_id
        AND t.utility_period = date_trunc('month', CAST(@bill_on AS date)::timestamp)::date)
)::bool AS open;

-- name: UtilityReadingOpen :one
-- A reading reminder is still worth sending: the service is active with a
-- reading day and has no reading for reading_on yet.
SELECT EXISTS (
  SELECT 1 FROM utility_services s
  JOIN properties p ON p.id = s.property_id AND p.household_id = s.household_id AND p.archived_at IS NULL
  JOIN households h ON h.id = s.household_id AND h.archived_at IS NULL
  WHERE s.id = @service_id AND s.archived_at IS NULL AND s.reading_day IS NOT NULL
    AND NOT EXISTS (SELECT 1 FROM meter_readings r WHERE r.service_id = s.id AND r.reading_on = CAST(@reading_on AS date))
)::bool AS open;

-- name: ListReminderRecurringRules :many
-- Active rules (not paused, not archived, household active) whose due date
-- lies in [from_on, to_on], with the recipient: the rule's member's user, or
-- the creator's when that member is virtual, has left or cannot write
-- transactions (a viewer can neither pay nor skip). Without a recipient who
-- can act on it the rule gets no reminder.
SELECT r.id, r.household_id, r.title, r.kind, r.amount_minor, r.currency, r.account_id, r.category_id,
       r.member_id, r.next_due_on, r.remind_days_before, r.utility_service_id, h.timezone,
       COALESCE(rm.user_id, cm.user_id)::bigint AS user_id
FROM recurring_rules r
JOIN households h ON h.id = r.household_id AND h.archived_at IS NULL
JOIN memberships cm ON cm.id = r.created_by
LEFT JOIN memberships rm ON rm.id = r.member_id AND rm.left_at IS NULL AND rm.user_id IS NOT NULL
                          AND rm.role IN ('owner', 'adult', 'proxy')
WHERE r.archived_at IS NULL AND r.paused_at IS NULL
  AND r.next_due_on BETWEEN @from_on AND @to_on
  AND (rm.user_id IS NOT NULL OR (cm.left_at IS NULL AND cm.user_id IS NOT NULL
                                   AND cm.role IN ('owner', 'adult', 'proxy')))
ORDER BY r.id;

-- name: RecurringDueOpen :one
-- A rule reminder is still worth sending: the rule is active and still due on due_on.
SELECT EXISTS (
  SELECT 1 FROM recurring_rules r
  JOIN households h ON h.id = r.household_id AND h.archived_at IS NULL
  WHERE r.id = @rule_id AND r.archived_at IS NULL AND r.paused_at IS NULL AND r.next_due_on = CAST(@due_on AS date)
)::bool AS open;

-- name: MeterReadingCurrent :one
-- An anomaly notice or a photo is still worth sending: the reading exists
-- (and, for a photo, still has one).
SELECT EXISTS (
  SELECT 1 FROM meter_readings r
  WHERE r.id = @reading_id AND (NOT @need_photo::bool OR r.photo_file_id IS NOT NULL)
)::bool AS current;
