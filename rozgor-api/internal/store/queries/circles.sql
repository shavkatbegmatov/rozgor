-- 5-bosqich: family circles, shared pots and the gift ledger.
--
-- User-path queries run under RLS (store.WithUser): a circle and everything
-- in it is visible only through app_circle_ids() (the caller is an owner or
-- adult of an active member household). They never join a household's own
-- tables (households, memberships, accounts, ...) of another household: the
-- circle shows only its own rows. Queries marked "System path" run as the
-- connection owner, either in store.WithSystem (creating and joining a
-- circle, the scheduler) or in the narrow system step of a user transaction
-- (store.Tx.AsSystem: author names, notifications), and carry their own
-- explicit checks.

-- ── Circles ─────────────────────────────────────────────────────────────────

-- name: ListMyCircles :many
SELECT c.id, c.name, c.archived_at, c.created_at,
       (c.id IN (SELECT app_admin_circle_ids()))::bool AS i_am_admin
FROM circles c
ORDER BY c.archived_at NULLS FIRST, c.id;

-- name: GetCircle :one
SELECT c.id, c.name, c.archived_at, c.created_at,
       (c.id IN (SELECT app_admin_circle_ids()))::bool AS i_am_admin
FROM circles c
WHERE c.id = @id;

-- name: ListCircleHouseholds :many
-- The active households of the circles, with whether the caller may act for
-- them (owner or adult).
SELECT ch.circle_id, ch.household_id, ch.label, ch.is_admin,
       (ch.household_id IN (SELECT app_manage_household_ids()))::bool AS is_mine
FROM circle_households ch
WHERE ch.circle_id = ANY(@circle_ids::bigint[]) AND ch.left_at IS NULL
ORDER BY ch.circle_id, ch.joined_at, ch.household_id;

-- name: ListDepartedCircleHouseholds :many
-- Households that left the circles but are still referenced by one of their
-- pots (a member: every entry's households and the custodian are members),
-- so their label can be shown next to old entries and positions. Nothing
-- but the label is read.
SELECT ch.circle_id, ch.household_id, ch.label
FROM circle_households ch
WHERE ch.circle_id = ANY(@circle_ids::bigint[]) AND ch.left_at IS NOT NULL
  AND EXISTS (SELECT 1 FROM circle_pot_members pm
              WHERE pm.circle_id = ch.circle_id AND pm.household_id = ch.household_id)
ORDER BY ch.circle_id, ch.joined_at, ch.household_id;

-- name: GetCircleHousehold :one
-- An active household of the circle.
SELECT ch.circle_id, ch.household_id, ch.label, ch.is_admin,
       (ch.household_id IN (SELECT app_manage_household_ids()))::bool AS is_mine,
       (ch.household_id IN (SELECT app_owned_household_ids()))::bool AS is_owned
FROM circle_households ch
WHERE ch.circle_id = @circle_id AND ch.household_id = @household_id AND ch.left_at IS NULL;

-- name: CountCircleAdmins :one
SELECT count(*)::bigint FROM circle_households
WHERE circle_id = @circle_id AND is_admin AND left_at IS NULL;

-- name: UpdateCircle :execrows
UPDATE circles SET
  name        = @name,
  archived_at = CASE WHEN @archived::bool THEN COALESCE(archived_at, now()) ELSE NULL END
WHERE id = @id;

-- name: UpdateCircleHousehold :execrows
UPDATE circle_households SET label = @label, is_admin = @is_admin
WHERE circle_id = @circle_id AND household_id = @household_id AND left_at IS NULL;

-- name: LeaveCircleHousehold :execrows
UPDATE circle_households SET left_at = now(), is_admin = false
WHERE circle_id = @circle_id AND household_id = @household_id AND left_at IS NULL;

-- name: CallerHousehold :one
-- System path. The caller's active membership in a household that is not
-- archived (creating a circle, accepting an invite).
SELECT m.role, h.name, h.base_currency
FROM memberships m
JOIN households h ON h.id = m.household_id AND h.archived_at IS NULL
WHERE m.household_id = @household_id AND m.user_id = @user_id AND m.left_at IS NULL;

-- name: InsertCircle :one
-- System path.
INSERT INTO circles (name, created_by) VALUES (@name, @created_by) RETURNING id;

-- name: JoinCircle :execrows
-- System path. Adds the household or brings back one that left; an active
-- member is left as it is (0 rows).
INSERT INTO circle_households (circle_id, household_id, label, is_admin)
VALUES (@circle_id, @household_id, @label, @is_admin)
ON CONFLICT (circle_id, household_id) DO UPDATE
  SET label = EXCLUDED.label, is_admin = EXCLUDED.is_admin, joined_at = now(), left_at = NULL
  WHERE circle_households.left_at IS NOT NULL;

-- name: OwnedHouseholdsForCircle :many
-- System path. The households the user owns (active, not archived) and
-- whether each is already an active member of the circle.
SELECT h.id, h.name,
       EXISTS (SELECT 1 FROM circle_households ch
               WHERE ch.circle_id = @circle_id AND ch.household_id = h.id AND ch.left_at IS NULL)::bool AS in_circle
FROM memberships m
JOIN households h ON h.id = m.household_id AND h.archived_at IS NULL
WHERE m.user_id = @user_id AND m.left_at IS NULL AND m.role = 'owner'
ORDER BY h.id;

-- ── Invites ─────────────────────────────────────────────────────────────────

-- name: ListCircleInvites :many
-- The usable invites: not revoked, not expired, not used up.
SELECT id, expires_at, max_uses, used_count, created_at FROM circle_invites
WHERE circle_id = @circle_id AND revoked_at IS NULL AND expires_at > now() AND used_count < max_uses
ORDER BY id;

-- name: CreateCircleInvite :one
INSERT INTO circle_invites (circle_id, token_hash, created_by, expires_at, max_uses)
VALUES (@circle_id, @token_hash, @created_by, @expires_at, @max_uses)
RETURNING id, expires_at, max_uses, used_count, created_at;

-- name: RevokeCircleInvite :execrows
UPDATE circle_invites SET revoked_at = COALESCE(revoked_at, now())
WHERE id = @id AND circle_id = @circle_id;

-- name: GetCircleInviteByToken :one
-- System path.
SELECT i.id, i.circle_id, i.expires_at, i.max_uses, i.used_count, i.revoked_at,
       c.name AS circle_name, c.archived_at AS circle_archived_at
FROM circle_invites i
JOIN circles c ON c.id = i.circle_id
WHERE i.token_hash = @token_hash;

-- name: LockCircleInviteByToken :one
-- System path. Serialises the accepts of one invite.
SELECT i.id, i.circle_id, i.expires_at, i.max_uses, i.used_count, i.revoked_at,
       c.name AS circle_name, c.archived_at AS circle_archived_at
FROM circle_invites i
JOIN circles c ON c.id = i.circle_id
WHERE i.token_hash = @token_hash
FOR UPDATE OF i;

-- name: UseCircleInvite :exec
-- System path.
UPDATE circle_invites SET used_count = used_count + 1 WHERE id = @id;

-- ── Pots ────────────────────────────────────────────────────────────────────

-- name: ListPots :many
SELECT * FROM circle_pots
WHERE circle_id = @circle_id
  AND (@state::text = 'all' OR (@state::text = 'open') = (closed_at IS NULL))
ORDER BY closed_at NULLS FIRST, starts_on DESC, id DESC;

-- name: GetPot :one
SELECT * FROM circle_pots WHERE id = @id AND circle_id = @circle_id;

-- name: PotMembers :many
SELECT pot_id, household_id, weight FROM circle_pot_members
WHERE pot_id = ANY(@pot_ids::bigint[])
ORDER BY pot_id, household_id;

-- name: PotSums :many
-- Per pot and household: paid (expenses), sent and received (transfers);
-- rejected transfers are left out, pending ones count. The amounts are
-- bounded at write time (PotWithinBounds), so the sums fit a bigint.
SELECT x.pot_id, x.household_id,
       SUM(x.paid)::bigint AS paid_minor, SUM(x.sent)::bigint AS sent_minor,
       SUM(x.received)::bigint AS received_minor
FROM (
  SELECT e.pot_id, e.from_household_id AS household_id,
         CASE WHEN e.kind = 'expense' THEN e.amount_minor ELSE 0 END AS paid,
         CASE WHEN e.kind = 'transfer' THEN e.amount_minor ELSE 0 END AS sent,
         0::bigint AS received
  FROM circle_pot_entries e
  WHERE e.pot_id = ANY(@pot_ids::bigint[]) AND e.confirm_status <> 'rejected'
  UNION ALL
  SELECT e.pot_id, e.to_household_id, 0::bigint, 0::bigint, e.amount_minor
  FROM circle_pot_entries e
  WHERE e.pot_id = ANY(@pot_ids::bigint[]) AND e.kind = 'transfer' AND e.confirm_status <> 'rejected'
) x
GROUP BY x.pot_id, x.household_id
ORDER BY x.pot_id, x.household_id;

-- name: PotWithinBounds :one
-- The sum of every amount in the pot (any kind or status) stays within @max:
-- then every total, share and position is far inside int64.
SELECT (COALESCE(SUM(amount_minor), 0) <= @max::bigint)::bool AS ok
FROM circle_pot_entries WHERE pot_id = @pot_id;

-- name: InsertPot :one
INSERT INTO circle_pots (circle_id, kind, title, currency, note, custodian_household_id, monthly_minor,
                         starts_on, created_by_household, created_by)
VALUES (@circle_id, @kind, @title, @currency, @note, sqlc.narg(custodian_household_id), sqlc.narg(monthly_minor),
        @starts_on, @created_by_household, @created_by)
RETURNING id;

-- name: UpdatePot :execrows
UPDATE circle_pots SET
  title = @title, note = @note,
  custodian_household_id = sqlc.narg(custodian_household_id),
  monthly_minor = sqlc.narg(monthly_minor),
  closed_at = CASE WHEN @closed::bool THEN COALESCE(closed_at, now()) ELSE NULL END
WHERE id = @id AND circle_id = @circle_id;

-- name: InsertPotMember :exec
INSERT INTO circle_pot_members (pot_id, circle_id, household_id, weight)
VALUES (@pot_id, @circle_id, @household_id, @weight);

-- name: UpdatePotMemberWeight :exec
UPDATE circle_pot_members SET weight = @weight WHERE pot_id = @pot_id AND household_id = @household_id;

-- name: DeletePotMember :exec
DELETE FROM circle_pot_members WHERE pot_id = @pot_id AND household_id = @household_id;

-- name: PotHouseholdsWithEntries :many
SELECT DISTINCT h::bigint AS household_id FROM (
  SELECT from_household_id AS h FROM circle_pot_entries WHERE pot_id = @pot_id::bigint
  UNION
  SELECT to_household_id FROM circle_pot_entries WHERE pot_id = @pot_id::bigint AND to_household_id IS NOT NULL
) x
ORDER BY 1;

-- name: OpenPotsOfHousehold :many
-- The circle's open pots the household takes part in.
SELECT p.id FROM circle_pots p
JOIN circle_pot_members pm ON pm.pot_id = p.id AND pm.household_id = @household_id
WHERE p.circle_id = @circle_id AND p.closed_at IS NULL
ORDER BY p.id;

-- name: DropIdlePotMemberships :execrows
-- System path (the leave step). Removes a household that left the circle
-- from the circle's open pots in which it has no entry.
DELETE FROM circle_pot_members
WHERE circle_pot_members.circle_id = @circle_id::bigint AND circle_pot_members.household_id = @household_id::bigint
  AND circle_pot_members.pot_id IN (SELECT p.id FROM circle_pots p
                                    WHERE p.circle_id = @circle_id::bigint AND p.closed_at IS NULL)
  AND NOT EXISTS (SELECT 1 FROM circle_pot_entries e
                  WHERE e.pot_id = circle_pot_members.pot_id
                    AND (e.from_household_id = @household_id::bigint OR e.to_household_id = @household_id::bigint));

-- ── Entries ─────────────────────────────────────────────────────────────────

-- name: ListPotEntries :many
-- Newest first (occurred_on, id), keyset after the cursor.
SELECT * FROM circle_pot_entries
WHERE pot_id = @pot_id AND circle_id = @circle_id
  AND (sqlc.narg(cursor_on)::date IS NULL
       OR (occurred_on, id) < (sqlc.narg(cursor_on)::date, @cursor_id::bigint))
ORDER BY occurred_on DESC, id DESC
LIMIT @lim;

-- name: GetPotEntry :one
SELECT * FROM circle_pot_entries WHERE id = @id AND pot_id = @pot_id AND circle_id = @circle_id;

-- name: GetPotEntryByClientID :one
SELECT * FROM circle_pot_entries WHERE pot_id = @pot_id AND created_by = @created_by AND client_id = @client_id;

-- name: InsertPotEntry :one
INSERT INTO circle_pot_entries (pot_id, circle_id, kind, from_household_id, to_household_id, amount_minor,
                                currency, occurred_on, note, confirm_status, client_id, created_by)
VALUES (@pot_id, @circle_id, @kind, @from_household_id, sqlc.narg(to_household_id), @amount_minor,
        @currency, @occurred_on, @note, @confirm_status, @client_id, @created_by)
ON CONFLICT (pot_id, created_by, client_id) WHERE client_id IS NOT NULL DO NOTHING
RETURNING *;

-- name: UpdatePotEntry :one
-- reset: the transfer's amount or recipient changed, so it is pending again.
UPDATE circle_pot_entries SET
  to_household_id = sqlc.narg(to_household_id),
  amount_minor = @amount_minor, occurred_on = @occurred_on, note = @note,
  confirm_status = CASE WHEN @reset::bool THEN 'pending' ELSE confirm_status END,
  confirm_decided_at = CASE WHEN @reset::bool THEN NULL ELSE confirm_decided_at END
WHERE id = @id AND pot_id = @pot_id
RETURNING *;

-- name: DeletePotEntry :execrows
DELETE FROM circle_pot_entries WHERE id = @id AND pot_id = @pot_id;

-- name: CountPotEntries :one
SELECT count(*)::bigint FROM circle_pot_entries WHERE pot_id = @pot_id;

-- name: CountPendingTransfersFrom :one
-- Pending transfers of one household in a pot (except one entry, 0: none).
SELECT count(*)::bigint FROM circle_pot_entries
WHERE pot_id = @pot_id AND from_household_id = @household_id AND kind = 'transfer'
  AND confirm_status = 'pending' AND id <> @except_id;

-- name: EntryAuthorNames :many
-- System path (the names step of a user transaction). The author's display
-- name in the household the entry was recorded for (their latest membership
-- there), or their Telegram first name; only for entries of circles the
-- caller sees (app_circle_ids, evaluated for app.user_id). Nothing but the
-- name leaves this query.
SELECT e.id, COALESCE(m.display_name, u.first_name)::text AS name
FROM circle_pot_entries e
JOIN users u ON u.id = e.created_by
LEFT JOIN LATERAL (
  SELECT mm.display_name FROM memberships mm
  WHERE mm.household_id = e.from_household_id AND mm.user_id = e.created_by
  ORDER BY mm.left_at NULLS FIRST, mm.id DESC
  LIMIT 1
) m ON true
WHERE e.id = ANY(@ids::bigint[]) AND e.circle_id IN (SELECT app_circle_ids());

-- ── Notifications (system path) ─────────────────────────────────────────────

-- name: CircleEntryNotice :one
-- System path (the notification step of a user transaction). The entry with
-- what a notice shows, only when the caller (app.user_id) may act for the
-- household the notice is about: the recording one (@as_receiver false) or
-- the receiving one (true). No row otherwise.
SELECT e.id, e.pot_id, e.circle_id, e.kind, e.from_household_id, e.to_household_id, e.amount_minor,
       e.currency, e.occurred_on, e.note, e.confirm_status, e.updated_at, e.created_by,
       p.title AS pot_title, p.kind AS pot_kind, c.name AS circle_name,
       fh.label AS from_label, th.label AS to_label
FROM circle_pot_entries e
JOIN circle_pots p ON p.id = e.pot_id
JOIN circles c ON c.id = e.circle_id
JOIN circle_households fh ON fh.circle_id = e.circle_id AND fh.household_id = e.from_household_id
LEFT JOIN circle_households th ON th.circle_id = e.circle_id AND th.household_id = e.to_household_id
WHERE e.id = @id
  AND e.circle_id IN (SELECT app_circle_ids())
  AND CASE WHEN @as_receiver::bool THEN e.to_household_id IN (SELECT app_manage_household_ids())
           ELSE e.from_household_id IN (SELECT app_manage_household_ids()) END;

-- name: CircleNoticeRecipients :many
-- System path. The real owners and adults (owners only with @owners_only) of
-- the pot's member households listed in @household_ids that are active in
-- the circle (households not archived), except @except_user.
SELECT DISTINCT ON (m.household_id, m.user_id) m.household_id, m.user_id::bigint AS user_id, ch.label
FROM circle_pot_members pm
JOIN circle_households ch ON ch.circle_id = pm.circle_id AND ch.household_id = pm.household_id AND ch.left_at IS NULL
JOIN households h ON h.id = pm.household_id AND h.archived_at IS NULL
JOIN memberships m ON m.household_id = pm.household_id AND m.left_at IS NULL AND m.user_id IS NOT NULL
                  AND (m.role = 'owner' OR (m.role = 'adult' AND NOT @owners_only::bool))
WHERE pm.pot_id = @pot_id AND pm.household_id = ANY(@household_ids::bigint[])
  AND m.user_id <> @except_user
ORDER BY m.household_id, m.user_id;

-- name: ListFundReminders :many
-- System path (scheduler). Open funds with a monthly contribution in active
-- circles, once per contributing household (weight > 0, not the custodian,
-- active in the circle, household not archived) and owner of it.
SELECT p.id AS pot_id, p.circle_id, c.name AS circle_name, p.title, p.currency, p.monthly_minor::bigint AS monthly_minor,
       p.starts_on, p.custodian_household_id, cu.label AS custodian_label,
       pm.household_id, pm.weight, ch.label, h.timezone, m.user_id::bigint AS user_id
FROM circle_pots p
JOIN circles c ON c.id = p.circle_id AND c.archived_at IS NULL
JOIN circle_pot_members pm ON pm.pot_id = p.id AND pm.weight > 0
JOIN circle_households ch ON ch.circle_id = p.circle_id AND ch.household_id = pm.household_id AND ch.left_at IS NULL
JOIN households h ON h.id = pm.household_id AND h.archived_at IS NULL
JOIN memberships m ON m.household_id = pm.household_id AND m.role = 'owner' AND m.left_at IS NULL
                  AND m.user_id IS NOT NULL
LEFT JOIN circle_households cu ON cu.circle_id = p.circle_id AND cu.household_id = p.custodian_household_id
WHERE p.kind = 'fund' AND p.closed_at IS NULL AND p.monthly_minor IS NOT NULL
  AND pm.household_id IS DISTINCT FROM p.custodian_household_id
ORDER BY p.id, pm.household_id, m.id;

-- name: CircleRecipientCurrent :one
-- System path (scheduler). A circle notice is still worth sending: the
-- recipient is still an owner (or, unless @owners_only, an adult) of the
-- household, which is still active in the circle, and the circle is not
-- archived.
SELECT EXISTS (
  SELECT 1 FROM circle_households ch
  JOIN circles c ON c.id = ch.circle_id AND c.archived_at IS NULL
  JOIN memberships m ON m.household_id = ch.household_id AND m.user_id = @user_id AND m.left_at IS NULL
                    AND (m.role = 'owner' OR (m.role = 'adult' AND NOT @owners_only::bool))
  WHERE ch.circle_id = @circle_id AND ch.household_id = @household_id AND ch.left_at IS NULL
)::bool AS current;

-- name: CircleTransferRequestCurrent :one
-- System path (scheduler). The transfer is still pending for the household
-- and no newer request about it went to this user.
SELECT (EXISTS (
  SELECT 1 FROM circle_pot_entries e
  WHERE e.id = @entry_id AND e.kind = 'transfer' AND e.confirm_status = 'pending' AND e.to_household_id = @household_id
) AND NOT EXISTS (
  SELECT 1 FROM notifications n
  WHERE n.user_id = @user_id AND n.kind = 'circle_transfer_request' AND n.id > @id
    AND (n.payload->>'entryId')::bigint = @entry_id
))::bool AS current;

-- name: CircleEntryReceiver :one
-- System path (scheduler). The entry's receiving household (0 when the entry
-- is gone or has none).
SELECT COALESCE((SELECT to_household_id FROM circle_pot_entries WHERE id = @entry_id), 0)::bigint AS household_id;

-- name: CircleEntryStatus :one
-- System path (scheduler). The entry's confirmation status ('' when it is gone).
SELECT COALESCE((SELECT confirm_status FROM circle_pot_entries WHERE id = @entry_id), '')::text AS status;

-- name: FundDueCurrent :one
-- System path (scheduler). The fund is still open with a monthly
-- contribution and the household still contributes to it.
SELECT EXISTS (
  SELECT 1 FROM circle_pots p
  JOIN circle_pot_members pm ON pm.pot_id = p.id AND pm.household_id = @household_id AND pm.weight > 0
  WHERE p.id = @pot_id AND p.closed_at IS NULL AND p.monthly_minor IS NOT NULL
    AND pm.household_id IS DISTINCT FROM p.custodian_household_id
)::bool AS current;

-- ── Gift ledger (household-scoped) ──────────────────────────────────────────

-- name: ListGifts :many
-- @q is an ILIKE pattern (wildcards of the search text escaped with \):
-- the counterparty's name, the occasion or the note.
SELECT * FROM gift_records
WHERE gift_records.household_id = @household_id::bigint
  AND (sqlc.narg(counterparty_id)::bigint IS NULL OR counterparty_id = sqlc.narg(counterparty_id)::bigint)
  AND (sqlc.narg(direction)::text IS NULL OR direction = sqlc.narg(direction)::text)
  AND (sqlc.narg(q)::text IS NULL OR occasion ILIKE sqlc.narg(q)::text OR note ILIKE sqlc.narg(q)::text
       OR EXISTS (SELECT 1 FROM counterparties c WHERE c.id = gift_records.counterparty_id
                  AND c.household_id = gift_records.household_id AND c.name ILIKE sqlc.narg(q)::text))
  AND (sqlc.narg(cursor_on)::date IS NULL
       OR (occurred_on, id) < (sqlc.narg(cursor_on)::date, @cursor_id::bigint))
ORDER BY occurred_on DESC, id DESC
LIMIT @lim;

-- name: GiftTotals :many
-- Per currency for the same filter (5000 rows at most per household, each
-- at most 10^12: the sums stay below 2^53).
SELECT currency,
       COALESCE(SUM(amount_minor) FILTER (WHERE direction = 'given'), 0)::bigint AS given_minor,
       COALESCE(SUM(amount_minor) FILTER (WHERE direction = 'received'), 0)::bigint AS received_minor
FROM gift_records
WHERE gift_records.household_id = @household_id::bigint
  AND (sqlc.narg(counterparty_id)::bigint IS NULL OR counterparty_id = sqlc.narg(counterparty_id)::bigint)
  AND (sqlc.narg(direction)::text IS NULL OR direction = sqlc.narg(direction)::text)
  AND (sqlc.narg(q)::text IS NULL OR occasion ILIKE sqlc.narg(q)::text OR note ILIKE sqlc.narg(q)::text
       OR EXISTS (SELECT 1 FROM counterparties c WHERE c.id = gift_records.counterparty_id
                  AND c.household_id = gift_records.household_id AND c.name ILIKE sqlc.narg(q)::text))
GROUP BY currency
ORDER BY currency COLLATE "C";

-- name: GetGift :one
SELECT * FROM gift_records WHERE id = @id AND household_id = @household_id;

-- name: InsertGift :one
INSERT INTO gift_records (household_id, direction, counterparty_id, occasion, occurred_on, amount_minor,
                          currency, note, transaction_id, client_id, created_by)
VALUES (@household_id, @direction, @counterparty_id, @occasion, @occurred_on, @amount_minor,
        @currency, @note, sqlc.narg(transaction_id), @client_id, @created_by)
ON CONFLICT (household_id, created_by, client_id) WHERE client_id IS NOT NULL DO NOTHING
RETURNING *;

-- name: GetGiftByClientID :one
SELECT * FROM gift_records WHERE household_id = @household_id AND created_by = @created_by AND client_id = @client_id;

-- name: UpdateGift :one
UPDATE gift_records SET
  direction = @direction, counterparty_id = @counterparty_id, occasion = @occasion, occurred_on = @occurred_on,
  amount_minor = @amount_minor, currency = @currency, note = @note
WHERE id = @id AND household_id = @household_id
RETURNING *;

-- name: DeleteGift :execrows
DELETE FROM gift_records WHERE id = @id AND household_id = @household_id;

-- name: AccountCurrency :one
-- An account of the household (any state) and its currency.
SELECT currency FROM accounts WHERE id = @id AND household_id = @household_id;

-- ── Overview (Home screen) ──────────────────────────────────────────────────

-- name: OverviewAwaiting :many
-- Pending transfers to a household the caller acts for (owner or adult,
-- active in the circle) in circles that are not archived, newest first.
SELECT e.*, p.title AS pot_title, (p.closed_at IS NOT NULL)::bool AS pot_closed, c.name AS circle_name,
       fh.label AS from_label,
       (e.from_household_id IN (SELECT app_manage_household_ids()) AND fh.left_at IS NULL)::bool AS from_mine
FROM circle_pot_entries e
JOIN circle_pots p ON p.id = e.pot_id
JOIN circles c ON c.id = e.circle_id AND c.archived_at IS NULL
JOIN circle_households fh ON fh.circle_id = e.circle_id AND fh.household_id = e.from_household_id
JOIN circle_households th ON th.circle_id = e.circle_id AND th.household_id = e.to_household_id AND th.left_at IS NULL
WHERE e.kind = 'transfer' AND e.confirm_status = 'pending'
  AND e.to_household_id IN (SELECT app_manage_household_ids())
ORDER BY e.created_at DESC, e.id DESC
LIMIT @lim;

-- name: OverviewPots :many
-- Open pots of circles that are not archived in which a household the
-- caller acts for (active in the circle) takes part.
SELECT DISTINCT p.id, p.circle_id, p.currency, c.name AS circle_name
FROM circle_pots p
JOIN circles c ON c.id = p.circle_id AND c.archived_at IS NULL
JOIN circle_pot_members pm ON pm.pot_id = p.id
JOIN circle_households ch ON ch.circle_id = p.circle_id AND ch.household_id = pm.household_id AND ch.left_at IS NULL
WHERE p.closed_at IS NULL AND pm.household_id IN (SELECT app_manage_household_ids())
ORDER BY p.id;
