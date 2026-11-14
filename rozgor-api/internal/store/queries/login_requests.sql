-- name: CreateLoginRequest :one
INSERT INTO login_requests (code_hash, poll_hash, match_code, user_agent, ip, expires_at)
VALUES (@code_hash, @poll_hash, @match_code, sqlc.narg(user_agent), sqlc.narg(ip), @expires_at)
RETURNING id, expires_at;

-- name: GetPendingLoginRequest :one
SELECT id, match_code, user_agent, ip, expires_at
FROM login_requests
WHERE code_hash = $1 AND status = 'pending' AND expires_at > now();

-- name: LockPendingLoginRequest :one
-- Locks the row so the number check and the decision are one atomic step.
SELECT id, match_code
FROM login_requests
WHERE code_hash = $1 AND status = 'pending' AND expires_at > now()
FOR UPDATE;

-- name: DecideLoginRequest :one
-- Only a pending, unexpired request can be decided, and only once.
UPDATE login_requests
SET status = @status, user_id = @user_id, decided_at = now()
WHERE code_hash = @code_hash AND status = 'pending' AND expires_at > now()
RETURNING id;

-- name: ConsumeApprovedLoginRequest :one
-- Atomic hand-off: concurrent polls race on the row lock and only one sees 'approved'.
UPDATE login_requests
SET status = 'consumed'
WHERE poll_hash = $1 AND status = 'approved' AND expires_at > now()
RETURNING id, user_id;

-- name: GetLoginRequestByPoll :one
SELECT status, expires_at FROM login_requests WHERE poll_hash = $1;

-- name: DeleteExpiredLoginRequests :execrows
DELETE FROM login_requests WHERE expires_at < now();
