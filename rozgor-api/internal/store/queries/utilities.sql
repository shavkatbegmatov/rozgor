-- Utilities (3-bosqich): properties, utility services, meter readings and
-- recurring rules. They run under RLS (store.WithUser) and are scoped by
-- household_id explicitly. Meter values are NUMERIC(14,3); the application
-- carries them as integer thousandths of a unit (value_milli), converted
-- exactly here in SQL.

-- ── Properties ──────────────────────────────────────────────────────────────

-- name: ListProperties :many
SELECT * FROM properties
WHERE household_id = @household_id AND (@include_archived::bool OR archived_at IS NULL)
ORDER BY id;

-- name: GetProperty :one
SELECT * FROM properties WHERE id = @id AND household_id = @household_id;

-- name: CreateProperty :one
INSERT INTO properties (household_id, name, kind, note)
VALUES (@household_id, @name, @kind, @note)
RETURNING *;

-- name: UpdateProperty :one
UPDATE properties SET
  name        = @name,
  kind        = @kind,
  note        = @note,
  archived_at = CASE WHEN @archived::bool THEN COALESCE(archived_at, now()) ELSE NULL END
WHERE id = @id AND household_id = @household_id
RETURNING *;

-- ── Utility services ────────────────────────────────────────────────────────

-- name: ListUtilityServices :many
-- A service of an archived property counts as archived for the listing.
SELECT s.*, p.archived_at AS property_archived_at
FROM utility_services s
JOIN properties p ON p.id = s.property_id AND p.household_id = s.household_id
WHERE s.household_id = @household_id
  AND (@include_archived::bool OR (s.archived_at IS NULL AND p.archived_at IS NULL))
ORDER BY s.property_id, s.id;

-- name: GetUtilityService :one
SELECT s.*, p.archived_at AS property_archived_at
FROM utility_services s
JOIN properties p ON p.id = s.property_id AND p.household_id = s.household_id
WHERE s.id = @id AND s.household_id = @household_id;

-- name: GetUtilityServiceRef :one
-- What the ledger needs to link a payment: the service and whether it or its
-- property is archived.
SELECT s.id, s.currency, s.archived_at, p.archived_at AS property_archived_at
FROM utility_services s
JOIN properties p ON p.id = s.property_id AND p.household_id = s.household_id
WHERE s.id = @id AND s.household_id = @household_id;

-- name: CreateUtilityService :one
INSERT INTO utility_services (household_id, property_id, kind, name, provider, account_number, unit,
                              has_meter, prepaid, tariff, currency, category_id, billing_day, reading_day)
VALUES (@household_id, @property_id, @kind, @name, @provider, @account_number, @unit,
        @has_meter, @prepaid, @tariff, @currency, sqlc.narg(category_id), sqlc.narg(billing_day),
        sqlc.narg(reading_day))
RETURNING id;

-- name: UpdateUtilityService :execrows
UPDATE utility_services SET
  property_id    = @property_id,
  kind           = @kind,
  name           = @name,
  provider       = @provider,
  account_number = @account_number,
  unit           = @unit,
  has_meter      = @has_meter,
  prepaid        = @prepaid,
  tariff         = @tariff,
  category_id    = sqlc.narg(category_id),
  billing_day    = sqlc.narg(billing_day),
  reading_day    = sqlc.narg(reading_day),
  archived_at    = CASE WHEN @archived::bool THEN COALESCE(archived_at, now()) ELSE NULL END
WHERE id = @id AND household_id = @household_id;

-- name: ServiceHasReadings :one
SELECT EXISTS (SELECT 1 FROM meter_readings WHERE service_id = @service_id AND household_id = @household_id);

-- ── Meter readings ──────────────────────────────────────────────────────────

-- name: ListMeterReadings :many
SELECT id, service_id, reading_on, (value * 1000)::bigint AS value_milli, is_reset, balance_minor,
       photo_file_id, note, created_by, created_at
FROM meter_readings
WHERE household_id = @household_id AND service_id = @service_id
ORDER BY reading_on DESC
LIMIT @lim;

-- name: GetMeterReading :one
SELECT id, service_id, reading_on, (value * 1000)::bigint AS value_milli, is_reset, balance_minor,
       photo_file_id, note, created_by, created_at
FROM meter_readings
WHERE id = @id AND service_id = @service_id AND household_id = @household_id;

-- name: PrevMeterReading :one
-- The reading right before `before` (another reading than exclude_id).
SELECT id, service_id, reading_on, (value * 1000)::bigint AS value_milli, is_reset, balance_minor,
       photo_file_id, note, created_by, created_at
FROM meter_readings
WHERE household_id = @household_id AND service_id = @service_id AND reading_on < @before AND id <> @exclude_id
ORDER BY reading_on DESC
LIMIT 1;

-- name: NextMeterReading :one
-- The reading right after `after` (another reading than exclude_id).
SELECT id, service_id, reading_on, (value * 1000)::bigint AS value_milli, is_reset, balance_minor,
       photo_file_id, note, created_by, created_at
FROM meter_readings
WHERE household_id = @household_id AND service_id = @service_id AND reading_on > @after AND id <> @exclude_id
ORDER BY reading_on
LIMIT 1;

-- name: MeterReadingOnDay :one
SELECT EXISTS (
  SELECT 1 FROM meter_readings
  WHERE household_id = @household_id AND service_id = @service_id AND reading_on = @reading_on AND id <> @exclude_id
);

-- name: CreateMeterReading :one
-- A second reading of the same day inserts nothing (no row returned).
INSERT INTO meter_readings (household_id, service_id, reading_on, value, is_reset, balance_minor,
                            photo_file_id, note, created_by)
VALUES (@household_id, @service_id, @reading_on, (@value_milli::bigint)::numeric / 1000, @is_reset,
        sqlc.narg(balance_minor), sqlc.narg(photo_file_id), @note, @created_by)
ON CONFLICT (service_id, reading_on) DO NOTHING
RETURNING id;

-- name: UpdateMeterReading :execrows
UPDATE meter_readings SET
  reading_on    = @reading_on,
  value         = (@value_milli::bigint)::numeric / 1000,
  is_reset      = @is_reset,
  balance_minor = sqlc.narg(balance_minor),
  photo_file_id = sqlc.narg(photo_file_id),
  note          = @note
WHERE id = @id AND service_id = @service_id AND household_id = @household_id;

-- name: SetMeterReadingReset :exec
UPDATE meter_readings SET is_reset = true
WHERE id = @id AND service_id = @service_id AND household_id = @household_id;

-- name: SetMeterReadingPhoto :execrows
UPDATE meter_readings SET photo_file_id = sqlc.narg(photo_file_id)
WHERE id = @id AND service_id = @service_id AND household_id = @household_id;

-- name: DeleteMeterReading :execrows
DELETE FROM meter_readings WHERE id = @id AND service_id = @service_id AND household_id = @household_id;

-- ── Utility status (batched: a fixed number of queries for any number of services) ──

-- name: StatusReadings :many
-- The last three readings of each service.
SELECT x.id, x.service_id, x.reading_on, x.value_milli, x.is_reset, x.balance_minor,
       x.photo_file_id, x.note, x.created_by, x.created_at
FROM (
  SELECT r.id, r.service_id, r.reading_on, (r.value * 1000)::bigint AS value_milli, r.is_reset, r.balance_minor,
         r.photo_file_id, r.note, r.created_by, r.created_at,
         row_number() OVER (PARTITION BY r.service_id ORDER BY r.reading_on DESC) AS rn
  FROM meter_readings r
  WHERE r.household_id = @household_id AND r.service_id = ANY(@service_ids::bigint[])
) x
WHERE x.rn <= 3
ORDER BY x.service_id, x.reading_on DESC;

-- name: StatusBalanceReadings :many
-- The latest reading with a provider balance of each service.
SELECT DISTINCT ON (r.service_id) r.id, r.service_id, r.reading_on, (r.value * 1000)::bigint AS value_milli,
       r.is_reset, r.balance_minor, r.photo_file_id, r.note, r.created_by, r.created_at
FROM meter_readings r
WHERE r.household_id = @household_id AND r.service_id = ANY(@service_ids::bigint[])
  AND r.balance_minor IS NOT NULL
ORDER BY r.service_id, r.reading_on DESC;

-- name: StatusPayments :many
-- Linked expenses per service: the total paid for the bill of `period` (the
-- first day of a month: transactions.utility_period, whatever day they were
-- paid on), the last payment, and the total paid since the latest reading
-- with a provider balance (money actually paid: from the start of the next
-- day in the household's time zone tz). Totals are in the service's
-- currency only; the last payment counts any.
SELECT s.id AS service_id,
       COALESCE(SUM(t.amount_minor) FILTER (
         WHERE t.currency = s.currency AND t.utility_period = CAST(@period AS date)), 0)::bigint AS paid_this_month_minor,
       COALESCE(SUM(t.amount_minor) FILTER (
         WHERE t.currency = s.currency AND t.occurred_at >= b.since_at), 0)::bigint AS paid_since_minor,
       MAX(t.occurred_at) AS last_paid_at
FROM utility_services s
LEFT JOIN LATERAL (
  SELECT ((r.reading_on + 1)::timestamp AT TIME ZONE @tz::text) AS since_at
  FROM meter_readings r
  WHERE r.service_id = s.id AND r.household_id = s.household_id AND r.balance_minor IS NOT NULL
  ORDER BY r.reading_on DESC
  LIMIT 1
) b ON true
LEFT JOIN transactions t ON t.utility_service_id = s.id AND t.household_id = s.household_id
WHERE s.household_id = @household_id AND s.id = ANY(@service_ids::bigint[])
GROUP BY s.id, b.since_at;

-- name: OpenUtilityBills :many
-- The household's services whose bill of bill_on's month is open: the one
-- rule of the utility bill reminder (notify, the system path) and of the
-- spending forecast's known payments (planning, a user path), kept in one
-- statement so the two cannot drift. A bill is open when the service, its
-- property and the household are active, the service has a billing day, no
-- expense linked to it is for that month's bill (transactions.utility_period),
-- whenever it was paid — a bill paid the day before its billing date stays
-- paid, and a late payment of last month's bill does not close this month's —
-- and no other household of a family circle paid that month's bill with this
-- one's confirmation (xonadonlararo kommunal, 0012). service_id narrows it to
-- one service (NULL: every service of the household).
--
-- The confirmed circle payment is looked up twice on purpose, so the statement
-- means the same on either path: on the system path the raw rows are visible
-- and app_shared_utility_paid sees nothing (no app.user_id); on a user path
-- RLS shows the raw rows only to the circle's owners and adults, and
-- app_shared_utility_paid gives any ledger reader of the household the
-- confirmed ones.
WITH m AS (SELECT date_trunc('month', CAST(@bill_on AS date)::timestamp)::date AS period)
SELECT s.id, s.name, s.currency, s.billing_day::int AS billing_day
FROM utility_services s
JOIN properties p ON p.id = s.property_id AND p.household_id = s.household_id AND p.archived_at IS NULL
JOIN households h ON h.id = s.household_id AND h.archived_at IS NULL
CROSS JOIN m
WHERE s.household_id = @household_id
  AND (sqlc.narg(service_id)::bigint IS NULL OR s.id = sqlc.narg(service_id)::bigint)
  AND s.archived_at IS NULL AND s.billing_day IS NOT NULL
  AND NOT EXISTS (
    SELECT 1 FROM transactions t
    WHERE t.utility_service_id = s.id AND t.household_id = s.household_id AND t.utility_period = m.period)
  AND NOT EXISTS (
    SELECT 1 FROM circle_utility_payments c
    WHERE c.service_id = s.id AND c.period = m.period AND c.confirm_status = 'confirmed')
  AND NOT EXISTS (
    SELECT 1 FROM app_shared_utility_paid(s.household_id, ARRAY[s.id], m.period, NULL::date))
ORDER BY s.id;

-- name: LatestUtilityBillAmounts :many
-- For each of service_ids (the household's): the sum of its linked expenses in
-- its currency for the latest bill month (transactions.utility_period) any of
-- them was for. A service without such an expense has no row.
SELECT s.id AS service_id, SUM(t.amount_minor)::bigint AS amount_minor
FROM utility_services s
JOIN LATERAL (
  SELECT max(l.utility_period) AS period FROM transactions l
  WHERE l.utility_service_id = s.id AND l.household_id = s.household_id AND l.currency = s.currency
) last ON last.period IS NOT NULL
JOIN transactions t ON t.utility_service_id = s.id AND t.household_id = s.household_id
                   AND t.currency = s.currency AND t.utility_period = last.period
WHERE s.household_id = @household_id AND s.id = ANY(@service_ids::bigint[])
GROUP BY s.id
ORDER BY s.id;

-- name: UtilityPropertyNames :many
-- The name of each of service_ids' (the household's) property.
SELECT s.id AS service_id, p.name AS property_name
FROM utility_services s
JOIN properties p ON p.id = s.property_id AND p.household_id = s.household_id
WHERE s.household_id = @household_id AND s.id = ANY(@service_ids::bigint[])
ORDER BY s.id;

-- name: UtilityPeriodPayment :one
-- The latest payment linked to the service for the bill of `period`.
SELECT * FROM transactions
WHERE household_id = @household_id AND utility_service_id = @utility_service_id
  AND utility_period = CAST(@period AS date)
ORDER BY occurred_at DESC, id DESC
LIMIT 1;

-- name: ListOwnerUsers :many
-- The household's owners (always real users).
SELECT user_id::bigint AS user_id FROM memberships
WHERE household_id = @household_id AND role = 'owner' AND left_at IS NULL AND user_id IS NOT NULL
ORDER BY id;

-- ── Recurring rules ─────────────────────────────────────────────────────────

-- name: ListRecurringRules :many
SELECT r.*, lp.last_paid_at
FROM recurring_rules r
LEFT JOIN LATERAL (
  SELECT MAX(t.occurred_at) AS last_paid_at FROM transactions t
  WHERE t.recurring_rule_id = r.id AND t.household_id = r.household_id
) lp ON true
WHERE r.household_id = @household_id AND (@include_archived::bool OR r.archived_at IS NULL)
ORDER BY r.next_due_on, r.id;

-- name: GetRecurringRule :one
SELECT r.*, lp.last_paid_at
FROM recurring_rules r
LEFT JOIN LATERAL (
  SELECT MAX(t.occurred_at) AS last_paid_at FROM transactions t
  WHERE t.recurring_rule_id = r.id AND t.household_id = r.household_id
) lp ON true
WHERE r.id = @id AND r.household_id = @household_id;

-- name: ReadRecurringRule :one
-- The plain row, without a row lock (take access.LockClassRecurringRule first
-- when the due date is about to move).
SELECT * FROM recurring_rules WHERE id = @id AND household_id = @household_id;

-- name: LockRecurringRule :one
SELECT * FROM recurring_rules WHERE id = @id AND household_id = @household_id FOR UPDATE;

-- name: CreateRecurringRule :one
INSERT INTO recurring_rules (household_id, title, kind, amount_minor, currency, account_id, category_id,
                             member_id, frequency, weekday, day_of_month, month, next_due_on,
                             remind_days_before, utility_service_id, created_by)
VALUES (@household_id, @title, @kind, sqlc.narg(amount_minor), @currency, sqlc.narg(account_id), @category_id,
        @member_id, @frequency, sqlc.narg(weekday), sqlc.narg(day_of_month), sqlc.narg(month), @next_due_on,
        @remind_days_before, sqlc.narg(utility_service_id), @created_by)
RETURNING id;

-- name: UpdateRecurringRule :execrows
UPDATE recurring_rules SET
  title              = @title,
  amount_minor       = sqlc.narg(amount_minor),
  account_id         = sqlc.narg(account_id),
  category_id        = @category_id,
  member_id          = @member_id,
  frequency          = @frequency,
  weekday            = sqlc.narg(weekday),
  day_of_month       = sqlc.narg(day_of_month),
  month              = sqlc.narg(month),
  next_due_on        = @next_due_on,
  remind_days_before = @remind_days_before,
  utility_service_id = sqlc.narg(utility_service_id),
  paused_at          = CASE WHEN @paused::bool THEN COALESCE(paused_at, now()) ELSE NULL END,
  archived_at        = CASE WHEN @archived::bool THEN COALESCE(archived_at, now()) ELSE NULL END
WHERE id = @id AND household_id = @household_id;

-- Moving a rule's due date (pay, skip, a deleted payment) goes through the
-- SECURITY DEFINER function app_move_rule_due; see ledger.MoveRuleDue (it
-- returns NULL when nothing moved, which sqlc cannot express).

-- name: LatestRecurringDue :one
-- The latest due date the rule has a payment for (no row: none).
SELECT recurring_due_on FROM transactions
WHERE household_id = @household_id AND recurring_rule_id = @recurring_rule_id
ORDER BY recurring_due_on DESC
LIMIT 1;

-- name: GetTransactionByRecurringDue :one
SELECT * FROM transactions
WHERE household_id = @household_id AND recurring_rule_id = @recurring_rule_id AND recurring_due_on = @due;
