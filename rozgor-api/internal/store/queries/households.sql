-- name: CountActiveHouseholdsCreatedBy :one
SELECT count(*) FROM households WHERE created_by = $1 AND archived_at IS NULL;

-- name: CreateHousehold :one
INSERT INTO households (name, base_currency, timezone, created_by)
VALUES (@name, @base_currency, @timezone, @created_by)
RETURNING id;

-- name: CreateMembership :one
INSERT INTO memberships (household_id, user_id, role, display_name)
VALUES (@household_id, @user_id, @role, @display_name)
RETURNING id;

-- name: ListMyHouseholds :many
SELECT h.id, h.name, h.base_currency, h.timezone, h.created_at,
       m.role AS my_role, m.id AS my_member_id,
       (SELECT count(*) FROM memberships c
        WHERE c.household_id = h.id AND c.left_at IS NULL)::int AS member_count
FROM households h
JOIN memberships m ON m.household_id = h.id AND m.user_id = sqlc.arg(user_id)::bigint AND m.left_at IS NULL
WHERE h.archived_at IS NULL
ORDER BY h.created_at, h.id;

-- name: GetMyHousehold :one
SELECT h.id, h.name, h.base_currency, h.timezone, h.created_at,
       m.role AS my_role, m.id AS my_member_id,
       (SELECT count(*) FROM memberships c
        WHERE c.household_id = h.id AND c.left_at IS NULL)::int AS member_count
FROM households h
JOIN memberships m ON m.household_id = h.id AND m.user_id = sqlc.arg(user_id)::bigint AND m.left_at IS NULL
WHERE h.id = sqlc.arg(id) AND h.archived_at IS NULL;

-- name: ListHouseholdMembers :many
SELECT m.id, m.user_id, m.display_name, m.role, m.created_at, u.username, u.photo_url
FROM memberships m
LEFT JOIN users u ON u.id = m.user_id
WHERE m.household_id = $1 AND m.left_at IS NULL
ORDER BY m.id;
