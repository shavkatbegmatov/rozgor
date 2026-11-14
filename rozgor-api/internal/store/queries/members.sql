-- Members, invites and household settings.

-- name: GetHouseholdMember :one
SELECT m.id, m.user_id, m.display_name, m.role, m.created_at, m.left_at, u.username, u.photo_url
FROM memberships m
LEFT JOIN users u ON u.id = m.user_id
WHERE m.id = @id AND m.household_id = @household_id;

-- name: CreateVirtualMember :one
INSERT INTO memberships (household_id, user_id, role, display_name)
VALUES (@household_id, NULL, @role, @display_name)
RETURNING id;

-- name: UpdateMember :execrows
UPDATE memberships SET
  display_name = COALESCE(sqlc.narg(display_name), display_name),
  role         = COALESCE(sqlc.narg(role), role)
WHERE id = @id AND household_id = @household_id AND left_at IS NULL;

-- name: RemoveMember :execrows
UPDATE memberships SET left_at = now()
WHERE id = @id AND household_id = @household_id AND left_at IS NULL;

-- name: UpdateHousehold :execrows
UPDATE households SET
  name     = COALESCE(sqlc.narg(name), name),
  timezone = COALESCE(sqlc.narg(timezone), timezone)
WHERE id = @id;

-- name: IsActiveMember :one
SELECT EXISTS (
  SELECT 1 FROM memberships
  WHERE household_id = @household_id AND user_id = @user_id AND left_at IS NULL
);

-- ── Invites (owner, under RLS; token_hash is never readable) ───────────────

-- name: ListActiveInvites :many
SELECT id, household_id, role, member_id, created_by, created_at, expires_at, max_uses, used_count, revoked_at
FROM household_invites
WHERE household_id = @household_id AND revoked_at IS NULL AND expires_at > now() AND used_count < max_uses
ORDER BY created_at DESC, id DESC;

-- name: CreateInvite :one
INSERT INTO household_invites (household_id, token_hash, role, member_id, created_by, expires_at, max_uses)
VALUES (@household_id, @token_hash, @role, sqlc.narg(member_id), @created_by, @expires_at, @max_uses)
RETURNING id, household_id, role, member_id, created_by, created_at, expires_at, max_uses, used_count, revoked_at;

-- name: RevokeInvite :one
UPDATE household_invites SET revoked_at = COALESCE(revoked_at, now())
WHERE id = @id AND household_id = @household_id
RETURNING id, household_id, role, member_id, created_by, created_at, expires_at, max_uses, used_count, revoked_at;

-- ── Invite acceptance (system path) ────────────────────────────────────────

-- name: GetInviteByToken :one
SELECT i.id, i.household_id, i.role, i.member_id, i.expires_at, i.max_uses, i.used_count, i.revoked_at,
       h.name AS household_name, h.archived_at AS household_archived_at,
       vm.display_name AS member_name
FROM household_invites i
JOIN households h ON h.id = i.household_id
LEFT JOIN memberships vm ON vm.id = i.member_id
WHERE i.token_hash = @token_hash;

-- name: LockInviteByToken :one
SELECT i.id, i.household_id, i.role, i.member_id, i.expires_at, i.max_uses, i.used_count, i.revoked_at,
       h.name AS household_name, h.archived_at AS household_archived_at
FROM household_invites i
JOIN households h ON h.id = i.household_id
WHERE i.token_hash = @token_hash
FOR UPDATE OF i;

-- name: UseInvite :exec
UPDATE household_invites SET used_count = used_count + 1 WHERE id = @id;

-- name: ActiveMembershipOfUser :one
SELECT id FROM memberships
WHERE household_id = @household_id AND user_id = @user_id AND left_at IS NULL;

-- name: ClaimVirtualMember :one
-- The virtual member keeps its row (accounts and history stay attached to it).
UPDATE memberships SET user_id = @user_id, role = @role
WHERE id = @id AND household_id = @household_id AND user_id IS NULL AND left_at IS NULL
RETURNING id;
