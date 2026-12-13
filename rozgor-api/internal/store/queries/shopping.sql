-- Xarid roʻyxati (migrations/0021_shopping.sql). Tugamagan narsalar — `done_at IS NULL`.

-- name: ListShoppingItems :many
-- The list: the items to buy (by created_at, id), then the bought ones (by bought_at, id).
SELECT * FROM shopping_items
WHERE household_id = @household_id AND done_at IS NULL
ORDER BY bought_at IS NOT NULL, COALESCE(bought_at, created_at), id;

-- name: ShoppingItemsByKeys :many
SELECT * FROM shopping_items
WHERE household_id = @household_id AND done_at IS NULL AND title_key = ANY(@keys::text[]);

-- name: InsertShoppingItem :one
INSERT INTO shopping_items (household_id, title, title_key, added_by, created_at)
VALUES (@household_id, @title, @title_key, @added_by, @created_at)
RETURNING *;

-- name: UpdateShoppingItem :one
-- A null title keeps the title (and its key); a null bought keeps the mark,
-- true keeps the first buyer, false clears it.
UPDATE shopping_items SET
  title = COALESCE(sqlc.narg(title)::text, title),
  title_key = COALESCE(sqlc.narg(title_key)::text, title_key),
  bought_by = CASE WHEN sqlc.narg(bought)::boolean IS NULL THEN bought_by
                   WHEN sqlc.narg(bought)::boolean THEN COALESCE(bought_by, @member_id::bigint) END,
  bought_at = CASE WHEN sqlc.narg(bought)::boolean IS NULL THEN bought_at
                   WHEN sqlc.narg(bought)::boolean THEN COALESCE(bought_at, @now::timestamptz) END
WHERE id = @id AND household_id = @household_id AND done_at IS NULL
RETURNING *;

-- name: DeleteShoppingItem :execrows
DELETE FROM shopping_items WHERE id = @id AND household_id = @household_id AND done_at IS NULL;

-- name: LockShoppingItems :many
-- The named items still on the list, locked in id order (one order for every
-- writer, so two of them never wait for each other in a circle).
SELECT * FROM shopping_items
WHERE household_id = @household_id AND id = ANY(@ids::bigint[]) AND done_at IS NULL
ORDER BY id
FOR UPDATE;

-- name: FinishShoppingItems :execrows
-- Takes the items off the list: the ones not bought yet are bought by the
-- member now; transaction_id is the expense that recorded them (NULL: cleared).
UPDATE shopping_items SET
  bought_by = COALESCE(bought_by, @member_id::bigint),
  bought_at = COALESCE(bought_at, @now::timestamptz),
  done_by = @member_id::bigint,
  done_at = @now::timestamptz,
  transaction_id = sqlc.narg(transaction_id)::bigint
WHERE household_id = @household_id AND id = ANY(@ids::bigint[]) AND done_at IS NULL;

-- name: FrequentShoppingTitles :many
-- «Tez-tez olinadi»: the keys done at least twice since @since that are not
-- on the list now; the title of each is its latest done item's.
SELECT (array_agg(i.title ORDER BY i.done_at DESC, i.id DESC))[1]::text AS title
FROM shopping_items i
WHERE i.household_id = @household_id AND i.done_at IS NOT NULL AND i.done_at >= @since::timestamptz
  AND NOT EXISTS (SELECT 1 FROM shopping_items o
                  WHERE o.household_id = i.household_id AND o.done_at IS NULL AND o.title_key = i.title_key)
GROUP BY i.title_key
HAVING count(*) >= 2
ORDER BY count(*) DESC, max(i.done_at) DESC, i.title_key
LIMIT @max_titles;

-- name: LastShoppingRecord :one
-- The account and category of the member's latest expense recorded from the
-- list that still exists.
SELECT t.account_id::bigint AS account_id, t.category_id::bigint AS category_id
FROM shopping_items i
JOIN transactions t ON t.id = i.transaction_id AND t.household_id = i.household_id
WHERE i.household_id = @household_id AND i.done_at IS NOT NULL AND i.done_by = @member_id::bigint
  AND t.type = 'expense' AND t.account_id IS NOT NULL AND t.category_id IS NOT NULL
ORDER BY i.done_at DESC, i.id DESC
LIMIT 1;

-- name: PurgeShoppingItems :execrows
-- System path (scheduler): done items older than @before, at most @max_rows per run.
DELETE FROM shopping_items
WHERE id IN (SELECT id FROM shopping_items
             WHERE done_at IS NOT NULL AND done_at < @before::timestamptz
             LIMIT @max_rows);
