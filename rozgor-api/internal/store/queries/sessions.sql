-- name: CreateSession :one
INSERT INTO sessions (user_id, token_hash, kind, user_agent, ip, expires_at)
VALUES (@user_id, @token_hash, @kind, sqlc.narg(user_agent), sqlc.narg(ip), @expires_at)
RETURNING id, expires_at;

-- name: GetActiveSession :one
SELECT s.id AS session_id, s.last_seen_at AS session_last_seen_at, s.expires_at AS session_expires_at,
       sqlc.embed(u)
FROM sessions s
JOIN users u ON u.id = s.user_id
WHERE s.token_hash = $1 AND s.revoked_at IS NULL AND s.expires_at > now();

-- name: TouchSession :exec
UPDATE sessions SET last_seen_at = now(), expires_at = @expires_at
WHERE id = @id AND revoked_at IS NULL;

-- name: RevokeSession :exec
UPDATE sessions SET revoked_at = now() WHERE id = $1 AND revoked_at IS NULL;

-- name: DeleteStaleSessions :execrows
DELETE FROM sessions
WHERE expires_at < now() - interval '7 days'
   OR revoked_at < now() - interval '7 days';
