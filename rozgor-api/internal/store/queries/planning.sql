-- 4-bosqich: budgets, goals, analytics, exports, group chat, exchange rates.
-- User-path queries (store.WithUser, under RLS) scoped by household_id
-- explicitly; the system-path ones (rates fetch, scheduler) are marked.
--
-- Spending is read from postings only: the category legs of expense
-- categories (expense and, from 2-bosqich, debt_charge). transfer, opening,
-- adjustment, debt_out, debt_in and debt_opening have no category leg, so they
-- are never spending.

-- ── Budgets ─────────────────────────────────────────────────────────────────

-- name: ListBudgetsWithSpent :many
-- The household's active budgets (archived ones too with include_archived;
-- or the one budget_id, archived or not) with
-- their spending in [from_at, to_at): a category budget covers the category
-- and its children (categories are two levels deep), the general limit
-- (category_id NULL) every expense category; always in the budget's currency.
-- One aggregate over the period's postings, joined to every budget.
WITH agg AS (
  SELECT p.category_id, c.parent_id, p.currency, SUM(p.amount_minor)::bigint AS amt
  FROM transactions t
  JOIN postings p ON p.transaction_id = t.id AND p.household_id = t.household_id AND p.leg = 'category'
  JOIN categories c ON c.id = p.category_id AND c.household_id = p.household_id AND c.kind = 'expense'
  WHERE t.household_id = @household_id AND t.occurred_at >= @from_at AND t.occurred_at < @to_at
  GROUP BY p.category_id, c.parent_id, p.currency
)
SELECT b.id, b.category_id, b.currency, b.amount_minor, b.alert_percent, b.archived_at,
       COALESCE(SUM(agg.amt), 0)::bigint AS spent_minor
FROM budgets b
LEFT JOIN agg ON agg.currency = b.currency
  AND (b.category_id IS NULL OR agg.category_id = b.category_id OR agg.parent_id = b.category_id)
WHERE b.household_id = @household_id
  AND ((sqlc.narg(budget_id)::bigint IS NULL AND (b.archived_at IS NULL OR @include_archived::bool))
       OR b.id = sqlc.narg(budget_id)::bigint)
GROUP BY b.id
ORDER BY b.archived_at NULLS FIRST, b.category_id NULLS FIRST, b.currency, b.id;

-- name: GetBudget :one
SELECT * FROM budgets WHERE id = @id AND household_id = @household_id;

-- name: ActiveBudgetExists :one
-- Another active budget for the same key (category or general, currency).
SELECT EXISTS (
  SELECT 1 FROM budgets
  WHERE household_id = @household_id AND archived_at IS NULL AND currency = @currency
    AND COALESCE(category_id, 0) = COALESCE(sqlc.narg(category_id)::bigint, 0)
    AND id <> @except_id
)::bool AS taken;

-- name: CreateBudget :one
INSERT INTO budgets (household_id, category_id, currency, amount_minor, alert_percent, created_by)
VALUES (@household_id, sqlc.narg(category_id), @currency, @amount_minor, @alert_percent, @created_by)
RETURNING id;

-- name: UpdateBudget :execrows
UPDATE budgets SET
  amount_minor  = @amount_minor,
  alert_percent = @alert_percent,
  archived_at   = CASE WHEN @archived::bool THEN COALESCE(archived_at, now()) ELSE NULL END
WHERE id = @id AND household_id = @household_id;

-- ── Goals ───────────────────────────────────────────────────────────────────

-- name: ListGoals :many
-- Goals with the linked account's balance (from postings).
SELECT g.id, g.title, g.icon, g.target_minor, g.currency, g.account_id, g.member_id, g.target_on,
       g.created_at, g.archived_at,
       COALESCE((SELECT SUM(p.amount_minor) FROM postings p WHERE p.account_id = g.account_id), 0)::bigint AS balance_minor
FROM goals g
WHERE g.household_id = @household_id
  AND (@include_archived::bool OR g.archived_at IS NULL)
  AND (sqlc.narg(goal_id)::bigint IS NULL OR g.id = sqlc.narg(goal_id)::bigint)
ORDER BY g.archived_at NULLS FIRST, g.target_on NULLS LAST, g.id;

-- name: GetGoal :one
SELECT * FROM goals WHERE id = @id AND household_id = @household_id;

-- name: ActiveGoalOnAccount :one
SELECT EXISTS (
  SELECT 1 FROM goals
  WHERE household_id = @household_id AND account_id = @account_id AND archived_at IS NULL AND id <> @except_id
)::bool AS taken;

-- name: CreateGoal :one
INSERT INTO goals (household_id, title, icon, target_minor, currency, account_id, member_id, target_on, created_by)
VALUES (@household_id, @title, @icon, @target_minor, @currency, @account_id, sqlc.narg(member_id),
        sqlc.narg(target_on), @created_by)
RETURNING id;

-- name: UpdateGoal :execrows
UPDATE goals SET
  title        = @title,
  icon         = @icon,
  target_minor = @target_minor,
  account_id   = @account_id,
  member_id    = sqlc.narg(member_id),
  target_on    = sqlc.narg(target_on),
  archived_at  = CASE WHEN @archived::bool THEN COALESCE(archived_at, now()) ELSE NULL END
WHERE id = @id AND household_id = @household_id;

-- ── Analytics ───────────────────────────────────────────────────────────────

-- name: MonthlyAnalytics :many
-- Expense and income per month (in the household's time zone tz) and
-- currency over [from_at, to_at); months without category postings are absent.
SELECT to_char(t.occurred_at AT TIME ZONE @tz::text, 'YYYY-MM')::text AS month, p.currency,
       COALESCE(SUM(p.amount_minor) FILTER (WHERE c.kind = 'expense'), 0)::bigint AS expense_minor,
       COALESCE(-SUM(p.amount_minor) FILTER (WHERE c.kind = 'income'), 0)::bigint AS income_minor
FROM transactions t
JOIN postings p ON p.transaction_id = t.id AND p.household_id = t.household_id AND p.leg = 'category'
JOIN categories c ON c.id = p.category_id AND c.household_id = p.household_id
WHERE t.household_id = @household_id AND t.occurred_at >= @from_at AND t.occurred_at < @to_at
GROUP BY 1, 2
ORDER BY 1, 2;

-- name: BreakdownAnalytics :many
-- Expense and income over [from_at, to_at) per key and currency. by:
-- category (the posting's category id), member (the transaction's member id),
-- accountType (the transaction's account type; 'none' for a debt_charge,
-- which has no account), day (YYYY-MM-DD in tz). count is the number of
-- transactions. lim bounds the result (the caller's ranges keep it far below).
SELECT (CASE @by::text
          WHEN 'category' THEN p.category_id::text
          WHEN 'member' THEN t.member_id::text
          WHEN 'accountType' THEN COALESCE(a.type, 'none')
          ELSE to_char(t.occurred_at AT TIME ZONE @tz::text, 'YYYY-MM-DD')
        END)::text AS key,
       p.currency,
       COALESCE(SUM(p.amount_minor) FILTER (WHERE c.kind = 'expense'), 0)::bigint AS expense_minor,
       COALESCE(-SUM(p.amount_minor) FILTER (WHERE c.kind = 'income'), 0)::bigint AS income_minor,
       COUNT(DISTINCT t.id)::int AS tx_count
FROM transactions t
JOIN postings p ON p.transaction_id = t.id AND p.household_id = t.household_id AND p.leg = 'category'
JOIN categories c ON c.id = p.category_id AND c.household_id = p.household_id
LEFT JOIN accounts a ON a.id = t.account_id AND a.household_id = t.household_id
WHERE t.household_id = @household_id AND t.occurred_at >= @from_at AND t.occurred_at < @to_at
GROUP BY 1, 2
ORDER BY 1, 2
LIMIT @lim;

-- ── Year summary (internal/planning/year.go) ────────────────────────────────

-- name: YearMonths :many
-- Expense and income per month (in tz) and currency over the year's period
-- [from_at, to_at) (current) and the previous year's same days
-- [prev_from, prev_to) (not current); prev_to <= from_at. Months without
-- category postings are absent.
SELECT (t.occurred_at >= @from_at::timestamptz)::bool AS current,
       to_char(t.occurred_at AT TIME ZONE @tz::text, 'YYYY-MM')::text AS month, p.currency,
       COALESCE(SUM(p.amount_minor) FILTER (WHERE c.kind = 'expense'), 0)::bigint AS expense_minor,
       COALESCE(-SUM(p.amount_minor) FILTER (WHERE c.kind = 'income'), 0)::bigint AS income_minor
FROM transactions t
JOIN postings p ON p.transaction_id = t.id AND p.household_id = t.household_id AND p.leg = 'category'
JOIN categories c ON c.id = p.category_id AND c.household_id = p.household_id
WHERE t.household_id = @household_id
  AND ((t.occurred_at >= @from_at::timestamptz AND t.occurred_at < @to_at::timestamptz)
    OR (t.occurred_at >= @prev_from::timestamptz AND t.occurred_at < @prev_to::timestamptz))
GROUP BY 1, 2, 3
ORDER BY 1, 2, 3;

-- name: YearCategories :many
-- Expense per top-level expense category (a child category's spending goes to
-- its parent, archived ones too) and currency: amount_minor over the period
-- [from_at, to_at), prev_minor over the previous year's [prev_from, prev_to),
-- tx_count = the period's transactions with a category leg in it. The secret
-- system category (secret_key) is left out.
SELECT top.id AS category_id, p.currency,
       COALESCE(SUM(p.amount_minor) FILTER (WHERE t.occurred_at >= @from_at::timestamptz), 0)::bigint AS amount_minor,
       COALESCE(SUM(p.amount_minor) FILTER (WHERE t.occurred_at < @from_at::timestamptz), 0)::bigint AS prev_minor,
       (COUNT(DISTINCT t.id) FILTER (WHERE t.occurred_at >= @from_at::timestamptz))::int AS tx_count
FROM transactions t
JOIN postings p ON p.transaction_id = t.id AND p.household_id = t.household_id AND p.leg = 'category'
JOIN categories c ON c.id = p.category_id AND c.household_id = p.household_id AND c.kind = 'expense'
JOIN categories top ON top.id = COALESCE(c.parent_id, c.id) AND top.household_id = c.household_id
WHERE t.household_id = @household_id
  AND ((t.occurred_at >= @from_at::timestamptz AND t.occurred_at < @to_at::timestamptz)
    OR (t.occurred_at >= @prev_from::timestamptz AND t.occurred_at < @prev_to::timestamptz))
  AND c.system_key IS DISTINCT FROM @secret_key::text
  AND top.system_key IS DISTINCT FROM @secret_key::text
GROUP BY top.id, p.currency
ORDER BY p.currency, top.id;

-- name: YearBiggest :many
-- The lim biggest expenses per currency over [from_at, to_at): a
-- transaction's amount is the sum of its expense category legs in the
-- currency (only positive ones), its category the biggest of those legs'
-- categories (tie: smaller id). Ties: earlier occurred_at, then smaller id.
-- A transaction with a leg in the secret system category (a sealed secret
-- expense) is never one.
WITH legs AS (
  SELECT t.id, t.occurred_at, t.member_id, t.note, p.currency, p.category_id,
         SUM(p.amount_minor) AS amount_minor,
         bool_or(c.system_key IS NOT DISTINCT FROM @secret_key::text) AS secret
  FROM transactions t
  JOIN postings p ON p.transaction_id = t.id AND p.household_id = t.household_id AND p.leg = 'category'
  JOIN categories c ON c.id = p.category_id AND c.household_id = p.household_id AND c.kind = 'expense'
  WHERE t.household_id = @household_id AND t.occurred_at >= @from_at::timestamptz AND t.occurred_at < @to_at::timestamptz
  GROUP BY t.id, t.occurred_at, t.member_id, t.note, p.currency, p.category_id
), txs AS (
  SELECT id, occurred_at, member_id, note, currency, SUM(amount_minor) AS amount_minor,
         (array_agg(category_id ORDER BY amount_minor DESC, category_id))[1] AS category_id
  FROM legs
  GROUP BY id, occurred_at, member_id, note, currency
  HAVING NOT bool_or(secret)
), ranked AS (
  SELECT txs.*, row_number() OVER (PARTITION BY currency ORDER BY amount_minor DESC, occurred_at, id) AS rn
  FROM txs
  WHERE amount_minor > 0
)
SELECT id::bigint AS transaction_id, occurred_at::timestamptz AS occurred_at, member_id::bigint AS member_id,
       note::text AS note, currency::text AS currency, amount_minor::bigint AS amount_minor,
       category_id::bigint AS category_id
FROM ranked
WHERE rn <= @lim::int
ORDER BY currency, rn;

-- name: YearMembers :many
-- Expense and income per member (the transaction's member_id) and currency
-- over [from_at, to_at); every row also carries the period's counts:
-- tx_count = transactions with a category leg, entry_days = the days (in tz)
-- with such a transaction. No row: no category postings at all.
WITH cur AS (
  SELECT t.id, t.member_id, t.occurred_at, p.currency, c.kind, p.amount_minor
  FROM transactions t
  JOIN postings p ON p.transaction_id = t.id AND p.household_id = t.household_id AND p.leg = 'category'
  JOIN categories c ON c.id = p.category_id AND c.household_id = p.household_id
  WHERE t.household_id = @household_id AND t.occurred_at >= @from_at::timestamptz AND t.occurred_at < @to_at::timestamptz
)
SELECT member_id::bigint AS member_id, currency::text AS currency,
       COALESCE(SUM(amount_minor) FILTER (WHERE kind = 'expense'), 0)::bigint AS expense_minor,
       COALESCE(-SUM(amount_minor) FILTER (WHERE kind = 'income'), 0)::bigint AS income_minor,
       (SELECT COUNT(DISTINCT id) FROM cur)::int AS tx_count,
       (SELECT COUNT(DISTINCT (occurred_at AT TIME ZONE @tz::text)::date) FROM cur)::int AS entry_days
FROM cur
GROUP BY member_id, currency
ORDER BY member_id, currency;

-- ── Spending forecast (internal/planning/forecast.go) ───────────────────────

-- name: ForecastExpenses :many
-- Every transaction with an expense category leg in [from_at, to_at): the sum
-- of those legs per currency (signs as in ListBudgetsWithSpent: spending is
-- positive), when it happened, and whether it is scheduled (linked to a
-- recurring rule or a utility service).
SELECT t.occurred_at, p.currency,
       (t.recurring_rule_id IS NOT NULL OR t.utility_service_id IS NOT NULL)::bool AS scheduled,
       SUM(p.amount_minor)::bigint AS amount_minor
FROM transactions t
JOIN postings p ON p.transaction_id = t.id AND p.household_id = t.household_id AND p.leg = 'category'
JOIN categories c ON c.id = p.category_id AND c.household_id = p.household_id AND c.kind = 'expense'
WHERE t.household_id = @household_id AND t.occurred_at >= @from_at AND t.occurred_at < @to_at
GROUP BY t.id, p.currency;

-- name: ExpenseCurrenciesBefore :many
-- Which of currencies have an expense category leg before before_at. One
-- probe per currency, newest first, that stops at the first leg found.
SELECT c.code::text AS currency
FROM unnest(@currencies::text[]) AS c(code)
CROSS JOIN LATERAL (
  SELECT 1 AS found
  FROM transactions t
  JOIN postings p ON p.transaction_id = t.id AND p.household_id = t.household_id AND p.leg = 'category'
  JOIN categories k ON k.id = p.category_id AND k.household_id = p.household_id AND k.kind = 'expense'
  WHERE t.household_id = @household_id AND t.occurred_at < @before_at AND p.currency = c.code
  ORDER BY t.occurred_at DESC
  LIMIT 1
) e
ORDER BY 1;

-- name: ActiveRecurringRules :many
-- The household's active rules (not archived, not paused) of both kinds with
-- the amount of the latest transaction linked to the rule in its currency (by
-- the due date it paid; 0: none — an expense's or an income's amount is
-- positive). One statement for the spending forecast (it takes the expense
-- rules) and the upcoming payments (both kinds), so their amounts agree.
SELECT sqlc.embed(r),
       COALESCE((SELECT t.amount_minor FROM transactions t
                 WHERE t.recurring_rule_id = r.id AND t.household_id = r.household_id AND t.currency = r.currency
                 ORDER BY t.recurring_due_on DESC
                 LIMIT 1), 0)::bigint AS last_amount_minor
FROM recurring_rules r
WHERE r.household_id = @household_id AND r.archived_at IS NULL AND r.paused_at IS NULL
ORDER BY r.id;

-- name: ActiveGeneralBudgets :many
-- The household's active general monthly limits (category_id NULL), one per
-- currency at most (budgets_active_uq).
SELECT currency, amount_minor FROM budgets
WHERE household_id = @household_id AND category_id IS NULL AND archived_at IS NULL
ORDER BY currency;

-- ── Family net worth (internal/planning/networth.go) ────────────────────────

-- name: NetWorthMovements :many
-- The household's account and debt postings per currency, account type
-- (accounts; empty for a debt), debt direction (debts; empty for an account)
-- and bucket. bounds are ascending instants: the window's months' starts and,
-- last, the end of today (all in the household's time zone, from Go);
-- bucket k (1 … cardinality − 1) is [bounds[k], bounds[k+1]), bucket 0 is
-- everything before bounds[1]. Postings at or after the last bound (future
-- dated) are in no bucket.
--
-- Only the window's transactions are read row by row (recent:
-- transactions_history_idx, then each one's postings on
-- postings_transaction_idx — OFFSET 0 keeps that lateral from being flattened
-- into a hash join over the whole postings table, every household's). Bucket 0
-- is each account's and each external debt's whole sum (one probe per account
-- on postings_account_idx and per debt on postings_debt_idx, as ListAccounts
-- sums a balance; a join there let the planner walk the whole index) minus
-- its recent postings, future-dated ones included. One statement, so both
-- come from one snapshot. A zero sum is left out.
WITH recent AS MATERIALIZED (
  SELECT p.account_id, p.debt_id, width_bucket(t.occurred_at, @bounds::timestamptz[]) AS bucket,
         SUM(p.amount_minor) AS amount_minor
  FROM transactions t
  CROSS JOIN LATERAL (
    SELECT p.account_id, p.debt_id, p.amount_minor FROM postings p
    WHERE p.transaction_id = t.id AND p.leg IN ('account', 'debt')
    OFFSET 0
  ) p
  WHERE t.household_id = @household_id AND t.occurred_at >= (@bounds::timestamptz[])[1]
  GROUP BY 1, 2, 3
), moves AS (
  SELECT a.id AS account_id, NULL::bigint AS debt_id, 0 AS bucket,
         (SELECT SUM(p.amount_minor) FROM postings p WHERE p.account_id = a.id) AS amount_minor
  FROM accounts a
  WHERE a.household_id = @household_id
  UNION ALL
  SELECT NULL::bigint, d.id, 0, (SELECT SUM(p.amount_minor) FROM postings p WHERE p.debt_id = d.id)
  FROM debts d
  WHERE d.household_id = @household_id AND d.kind = 'external'
  UNION ALL
  SELECT account_id, debt_id, 0, -amount_minor FROM recent
  UNION ALL
  SELECT account_id, debt_id, bucket, amount_minor FROM recent WHERE bucket < cardinality(@bounds::timestamptz[])
)
SELECT COALESCE(a.currency, d.currency)::text AS currency,
       COALESCE(a.type, '')::text AS account_type,
       COALESCE(d.direction, '')::text AS direction,
       m.bucket::int AS bucket,
       SUM(m.amount_minor)::bigint AS amount_minor
FROM moves m
LEFT JOIN accounts a ON a.id = m.account_id AND a.household_id = @household_id
LEFT JOIN debts d ON d.id = m.debt_id AND d.household_id = @household_id
GROUP BY 1, 2, 3, 4
HAVING SUM(m.amount_minor) <> 0
ORDER BY 1, 2, 3, 4;

-- name: NetWorthRates :many
-- For each of days: the latest day on or before it with any rates
-- (LatestRateDate's rule) and that day's rates of currencies (uzs_per_unit as
-- ListRatesOn formats it) — one row per rate, or one row with an empty
-- currency when that day has none of them. A day before every stored rate
-- has no row.
SELECT d.day::date AS day, r.rate_on::date AS rate_on,
       COALESCE(x.currency, '')::text AS currency, COALESCE(x.uzs_per_unit::text, '')::text AS uzs_per_unit
FROM unnest(@days::date[]) AS d(day)
CROSS JOIN LATERAL (
  SELECT e.rate_on FROM exchange_rates e WHERE e.rate_on <= d.day ORDER BY e.rate_on DESC LIMIT 1
) r
LEFT JOIN exchange_rates x ON x.rate_on = r.rate_on AND x.currency = ANY(@currencies::text[])
ORDER BY 1, 3;

-- ── Upcoming payments (internal/planning/upcoming.go) ───────────────────────

-- name: UpcomingDebts :many
-- The household's open external debts with a payment plan or a due date, with
-- the counterparty's name and the balance (the sum of the linked transactions'
-- debt deltas, as ListDebts).
SELECT d.id, d.direction::text AS direction, d.currency, d.title, d.opened_on, d.due_on,
       d.plan_amount_minor, d.plan_day, c.name AS counterparty_name,
       COALESCE((SELECT SUM(t.debt_delta_minor) FROM transactions t WHERE t.debt_id = d.id), 0)::bigint AS balance_minor
FROM debts d
JOIN counterparties c ON c.id = d.counterparty_id AND c.household_id = d.household_id
WHERE d.household_id = @household_id AND d.kind = 'external' AND d.closed_at IS NULL
  AND (d.due_on IS NOT NULL OR d.plan_day IS NOT NULL)
ORDER BY d.id;

-- name: UpcomingDebtReductions :many
-- The transactions at or after from_at (future-dated ones too) that reduced
-- an open external debt with a payment plan (debt_delta_minor < 0), with the
-- amount they took off it (positive).
SELECT t.debt_id::bigint AS debt_id, t.occurred_at, (-t.debt_delta_minor)::bigint AS amount_minor
FROM debts d
JOIN transactions t ON t.debt_id = d.id AND t.household_id = d.household_id
WHERE d.household_id = @household_id AND d.kind = 'external' AND d.closed_at IS NULL AND d.plan_day IS NOT NULL
  AND t.debt_delta_minor < 0 AND t.occurred_at >= @from_at
ORDER BY t.debt_id, t.occurred_at, t.id;

-- name: UpcomingGapRounds :many
-- The rounds due on or before through of the open gaps household_id takes
-- part in (the circle not archived, the household active in it and a member
-- of the gap): the round's recipient and its label in the circle, the gap's
-- payers (its members but the recipient), whether household_id has a payment
-- of the round that is not rejected, and the sum of the round's payments that
-- are not rejected (what its recipient got or is about to get). Only this
-- household's obligations: other households' payments to each other count
-- for nothing here but the recipient's sum. The caller is the household's
-- owner or adult (RLS shows a user the circles of those households only).
SELECT p.id AS gap_id, p.circle_id, p.title, p.currency, g.contribution_minor,
       r.round_no, r.due_on, r.household_id AS recipient_id, rc.label AS recipient_label,
       ((SELECT count(*) FROM circle_pot_members x WHERE x.pot_id = p.id) - 1)::int AS payers,
       EXISTS (SELECT 1 FROM circle_pot_entries e
               WHERE e.pot_id = p.id AND e.gap_round = r.round_no AND e.from_household_id = @household_id
                 AND e.confirm_status <> 'rejected')::bool AS paid,
       COALESCE((SELECT SUM(e.amount_minor) FROM circle_pot_entries e
                 WHERE e.pot_id = p.id AND e.gap_round = r.round_no AND e.to_household_id = r.household_id
                   AND e.confirm_status <> 'rejected'), 0)::bigint AS received_minor
FROM circle_households me
JOIN circles c ON c.id = me.circle_id AND c.archived_at IS NULL
JOIN circle_pot_members pm ON pm.circle_id = me.circle_id AND pm.household_id = me.household_id
JOIN circle_pots p ON p.id = pm.pot_id AND p.kind = 'gap' AND p.closed_at IS NULL
JOIN circle_gaps g ON g.pot_id = p.id
JOIN circle_gap_rounds r ON r.pot_id = p.id AND r.due_on <= @through::date
JOIN circle_households rc ON rc.circle_id = p.circle_id AND rc.household_id = r.household_id
WHERE me.household_id = @household_id AND me.left_at IS NULL
ORDER BY p.id, r.round_no;

-- ── Export ──────────────────────────────────────────────────────────────────

-- name: ExportTransactionsPage :many
-- One page of the CSV export, oldest first, after the cursor (occurred_at, id).
SELECT t.id, t.type, t.occurred_at, t.amount_minor, t.currency,
       a.name AS account_name, ta.name AS to_account_name, t.to_amount_minor, t.to_currency,
       c.name AS category_name, pc.name AS parent_category_name,
       m.display_name AS member_name,
       cp.name AS counterparty_name, d.title AS debt_title, d.kind AS debt_kind,
       ma.display_name AS debt_member_a, mb.display_name AS debt_member_b,
       us.name AS service_name, pr.name AS property_name,
       t.note, cb.display_name AS created_by_name
FROM transactions t
JOIN memberships m ON m.id = t.member_id AND m.household_id = t.household_id
JOIN memberships cb ON cb.id = t.created_by AND cb.household_id = t.household_id
LEFT JOIN accounts a ON a.id = t.account_id AND a.household_id = t.household_id
LEFT JOIN accounts ta ON ta.id = t.to_account_id AND ta.household_id = t.household_id
LEFT JOIN categories c ON c.id = t.category_id AND c.household_id = t.household_id
LEFT JOIN categories pc ON pc.id = c.parent_id AND pc.household_id = t.household_id
LEFT JOIN debts d ON d.id = t.debt_id AND d.household_id = t.household_id
LEFT JOIN counterparties cp ON cp.id = d.counterparty_id AND cp.household_id = t.household_id
LEFT JOIN memberships ma ON ma.id = d.member_a_id AND ma.household_id = t.household_id
LEFT JOIN memberships mb ON mb.id = d.member_b_id AND mb.household_id = t.household_id
LEFT JOIN utility_services us ON us.id = t.utility_service_id AND us.household_id = t.household_id
LEFT JOIN properties pr ON pr.id = us.property_id AND pr.household_id = t.household_id
WHERE t.household_id = @household_id AND t.occurred_at >= @from_at AND t.occurred_at < @to_at
  AND (sqlc.narg(cursor_at)::timestamptz IS NULL
       OR (t.occurred_at, t.id) > (sqlc.narg(cursor_at)::timestamptz, @cursor_id::bigint))
ORDER BY t.occurred_at, t.id
LIMIT @lim;

-- ── Group chat ──────────────────────────────────────────────────────────────

-- name: GetHouseholdChat :one
SELECT * FROM household_chats WHERE household_id = @household_id;

-- name: FindChatHousehold :one
-- The household a Telegram group is linked to, if the caller is a member of
-- it (RLS hides other households' links).
SELECT household_id FROM household_chats WHERE chat_id = @chat_id;

-- name: InsertHouseholdChat :one
-- System path only (the application role has no INSERT on household_chats);
-- the unique keys settle a race between two links.
INSERT INTO household_chats (household_id, chat_id, title, linked_by)
VALUES (@household_id, @chat_id, @title, @linked_by)
RETURNING *;

-- name: UpdateHouseholdChat :one
UPDATE household_chats SET title = @title, weekly_digest = @weekly_digest, monthly_report = @monthly_report
WHERE household_id = @household_id
RETURNING *;

-- name: DeleteHouseholdChat :execrows
DELETE FROM household_chats WHERE household_id = @household_id;

-- name: ForgetTelegramChat :execrows
-- System path (the bot was removed from the group): unlink it wherever it is.
DELETE FROM household_chats WHERE chat_id = @chat_id;

-- name: ChatLinkedHousehold :one
-- System path: the household a Telegram group is linked to (no row: none).
SELECT household_id FROM household_chats WHERE chat_id = @chat_id;

-- name: MoveTelegramChat :execrows
-- System path: Telegram moved a group to a new id (upgrade to a supergroup).
UPDATE household_chats SET chat_id = @new_chat_id WHERE chat_id = @old_chat_id;

-- ── Exchange rates ──────────────────────────────────────────────────────────

-- name: InsertExchangeRate :execrows
-- System path. A day's rate is stored once; a repeated fetch inserts nothing.
INSERT INTO exchange_rates (rate_on, currency, uzs_per_unit)
VALUES (@rate_on, @currency, CAST(@uzs_per_unit::text AS numeric))
ON CONFLICT (rate_on, currency) DO NOTHING;

-- name: HasRatesOn :one
SELECT EXISTS (SELECT 1 FROM exchange_rates WHERE rate_on = @rate_on)::bool AS present;

-- name: ListAccountCurrencies :many
-- System path: every currency some account uses (other than soʻm).
SELECT DISTINCT currency FROM accounts WHERE currency <> 'UZS' ORDER BY currency;

-- name: ListMyAccountCurrencies :many
-- User path: the currencies (other than soʻm) of accounts in the caller's
-- own households (RLS applies as well).
SELECT DISTINCT a.currency FROM accounts a
JOIN memberships m ON m.household_id = a.household_id AND m.user_id = @user_id AND m.left_at IS NULL
WHERE a.currency <> 'UZS'
ORDER BY a.currency;

-- name: PreviousRates :many
-- System path: each currency's latest stored rate before rate_on.
SELECT DISTINCT ON (currency) currency, uzs_per_unit::text AS uzs_per_unit FROM exchange_rates
WHERE rate_on < @rate_on
ORDER BY currency, rate_on DESC;

-- name: LatestRateDate :one
-- The latest day with rates on or before on_or_before (NULL: any day); no
-- row when there is none.
SELECT rate_on FROM exchange_rates
WHERE sqlc.narg(on_or_before)::date IS NULL OR rate_on <= sqlc.narg(on_or_before)::date
ORDER BY rate_on DESC
LIMIT 1;

-- name: ListRatesOn :many
SELECT currency, uzs_per_unit::text AS uzs_per_unit FROM exchange_rates
WHERE rate_on = @rate_on ORDER BY currency;
