-- name: UpsertTelegramUser :one
-- Telegram is the source of truth for names; a missing photo keeps the old one
-- (bot updates carry no photo).
INSERT INTO users (telegram_id, first_name, last_name, username, photo_url)
VALUES (@telegram_id, @first_name, sqlc.narg(last_name), sqlc.narg(username), sqlc.narg(photo_url))
ON CONFLICT (telegram_id) DO UPDATE SET
  first_name = EXCLUDED.first_name,
  last_name  = EXCLUDED.last_name,
  username   = EXCLUDED.username,
  photo_url  = COALESCE(EXCLUDED.photo_url, users.photo_url)
RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: LockUser :one
SELECT id FROM users WHERE id = $1 FOR UPDATE;

-- name: TouchUserLastSeen :exec
UPDATE users SET last_seen_at = now() WHERE id = $1;

-- name: UpdateMyPreferences :one
-- The user's own settings (users_update_self): a NULL locale or timezone
-- keeps the stored one; the default household and the evening reminder hour
-- change only when their set_* flag is true (NULL then clears them).
UPDATE users SET
  locale   = COALESCE(sqlc.narg(locale), locale),
  timezone = COALESCE(sqlc.narg(timezone), timezone),
  default_household_id = CASE WHEN @set_default_household::bool
                              THEN sqlc.narg(default_household_id)::bigint
                              ELSE default_household_id END,
  evening_reminder_hour = CASE WHEN @set_evening_reminder::bool
                               THEN sqlc.narg(evening_reminder_hour)::smallint
                               ELSE evening_reminder_hour END
WHERE id = @id
RETURNING *;

-- name: GetUserIDByTelegramID :one
SELECT id FROM users WHERE telegram_id = $1;
