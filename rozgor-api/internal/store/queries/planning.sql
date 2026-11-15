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
