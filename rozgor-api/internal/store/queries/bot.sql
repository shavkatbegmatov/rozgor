-- Telegram bot: sender lookup (system path) and the bot's own per-household
-- memory. Everything except GetBotUser runs under RLS (store.WithUser).

-- name: GetBotUser :one
-- System path: identifies the Telegram sender before anything runs as them.
SELECT id, default_household_id, blocked_at FROM users WHERE telegram_id = $1;

-- name: SetDefaultHousehold :exec
UPDATE users SET default_household_id = sqlc.narg(household_id)::bigint WHERE id = @id;

-- name: ClearDefaultHousehold :exec
-- Only when it still points at household_id (leaving one household must not
-- reset a default that points elsewhere).
UPDATE users SET default_household_id = NULL
WHERE id = @id AND default_household_id = @household_id;

-- name: UseEntryAlias :one
-- Looks a taught phrase up and counts the use.
UPDATE entry_aliases SET hits = hits + 1, updated_at = now()
WHERE household_id = @household_id AND phrase = @phrase
RETURNING category_id;

-- name: UpsertEntryAlias :exec
INSERT INTO entry_aliases (household_id, phrase, category_id)
VALUES (@household_id, @phrase, @category_id)
ON CONFLICT (household_id, phrase) DO UPDATE SET
  category_id = EXCLUDED.category_id,
  hits        = entry_aliases.hits + 1,
  updated_at  = now();

-- name: LastBotAccount :one
-- The account of the member's most recent bot entry.
SELECT account_id FROM transactions
WHERE household_id = @household_id AND created_by = @member_id AND source = 'bot'
ORDER BY created_at DESC, id DESC
LIMIT 1;
