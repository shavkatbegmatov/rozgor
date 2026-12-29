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

-- Stored drafts of bank messages (0026): as the user under RLS, except the purge.

-- name: InsertBotDraft :execrows
-- 0 rows: the user has a draft with this token already.
INSERT INTO bot_drafts (user_id, token, household_id, kind, body, created_at, expires_at)
VALUES (@user_id, @token, @household_id, @kind, @body, @created_at, @expires_at)
ON CONFLICT (user_id, token) DO NOTHING;

-- name: TrimBotDrafts :exec
-- Keeps the user's newest @keep drafts of a kind.
DELETE FROM bot_drafts d
WHERE d.user_id = @user_id AND d.kind = @kind
  AND d.token IN (SELECT o.token FROM bot_drafts o
                  WHERE o.user_id = @user_id AND o.kind = @kind
                  ORDER BY o.created_at DESC, o.token DESC
                  OFFSET @keep::int);

-- name: GetBotDraft :one
SELECT kind, body FROM bot_drafts
WHERE user_id = @user_id AND token = @token AND household_id = @household_id
  AND expires_at > @now::timestamptz;

-- name: FindBotDraftHalves :many
-- Open drafts of single bank messages with this direction, sum and currency
-- (bank_moves.go: the other half of a transfer); accounts and times are the bot's to compare.
SELECT token, body FROM bot_drafts
WHERE user_id = @user_id AND household_id = @household_id AND kind = 'bank'
  AND expires_at > @now::timestamptz
  AND body @> jsonb_build_object('type', @type::text, 'amount', @amount_minor::bigint, 'currency', @currency::text)
ORDER BY created_at DESC, token
LIMIT @max_rows;

-- name: UpdateBotDraft :execrows
UPDATE bot_drafts SET body = @body
WHERE user_id = @user_id AND token = @token AND household_id = @household_id
  AND expires_at > @now::timestamptz;

-- name: DeleteBotDraft :exec
DELETE FROM bot_drafts WHERE user_id = @user_id AND token = @token;

-- name: PurgeBotDrafts :execrows
-- System path (scheduler): expired drafts at @now, at most @max_rows per run.
DELETE FROM bot_drafts
WHERE (user_id, token) IN (SELECT o.user_id, o.token FROM bot_drafts o
                           WHERE o.expires_at <= @now::timestamptz
                           LIMIT @max_rows);
