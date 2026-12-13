package notify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Kechki eslatma (migrations/0020_evening_reminder.sql): a user who chose an
// hour (users.evening_reminder_hour, in their own time zone) and has
// recorded nothing today gets one short reminder in their private chat.
const (
	// KindEveningReminder (EveningReminderPayload): created only by the
	// scheduler, for the user, in the household the bot writes to
	// (eveningHouseholdSQL). At most one per user and local day (dedupe key
	// "evening:<date>"); sent only while nothing is recorded that day.
	KindEveningReminder = "evening_reminder"
	// EveningWindow: a reminder is enqueued and sent only within this long
	// after its hour. A window missed (downtime) is skipped — never sent
	// later in the night or the next morning. An hour near midnight is cut
	// short by the day's end (the reminder is about that day).
	EveningWindow = 2 * time.Hour
)

// EveningReminderPayload: the user had recorded nothing by Hour:00 of Date
// (their local day).
type EveningReminderPayload struct {
	Date string `json:"date"` // YYYY-MM-DD in the user's time zone
	Hour int    `json:"hour"` // 0–23, the hour it was due at
}

// EveningFire is the evening reminder of the user's local day around now:
// it fires at hour:00 in loc and stays due for EveningWindow, and only on
// that day. ok is false outside that window.
func EveningFire(hour int, loc *time.Location, now time.Time) (fireAt time.Time, date string, ok bool) {
	local := now.In(loc)
	y, m, d := local.Date()
	fireAt = time.Date(y, m, d, hour, 0, 0, 0, loc)
	if now.Before(fireAt) || !now.Before(fireAt.Add(EveningWindow)) {
		return time.Time{}, "", false
	}
	return fireAt, local.Format(time.DateOnly), true
}

// eveningUsersSQL lists the users with an evening reminder who are not
// blocked, with the household it goes to: their default household while it
// is an active membership with a role in $1 (access.WriteWallet: a viewer
// does not record, a child records into its own wallet) in a household that
// is not archived, else the lowest such membership. A user without one gets
// nothing.
const eveningUsersSQL = `
SELECT u.id, u.timezone, u.evening_reminder_hour, w.household_id
FROM users u
CROSS JOIN LATERAL (
  SELECT m.household_id
  FROM memberships m
  JOIN households h ON h.id = m.household_id AND h.archived_at IS NULL
  WHERE m.user_id = u.id AND m.left_at IS NULL AND m.role = ANY($1::text[])
  ORDER BY (m.household_id IS NOT DISTINCT FROM u.default_household_id) DESC, m.id
  LIMIT 1
) w
WHERE u.evening_reminder_hour IS NOT NULL AND u.blocked_at IS NULL
ORDER BY u.id`

// enqueueEveningReminders enqueues the evening reminders due now
// (EnqueueReminders' part for them). Whether the user recorded anything is
// left to the delivery check (eveningCurrent): it is decided as late as
// possible, and an entry made after the row was queued still silences it.
func enqueueEveningReminders(ctx context.Context, tx *store.Tx, now time.Time) (int, error) {
	rows, err := tx.Raw.Query(ctx, eveningUsersSQL, access.RolesWith(access.WriteWallet))
	if err != nil {
		return 0, err
	}
	type due struct {
		userID, householdID int64
		tz                  string
		hour                int16
	}
	var all []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.userID, &d.tz, &d.hour, &d.householdID); err != nil {
			rows.Close()
			return 0, err
		}
		all = append(all, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	inserted := 0
	for _, d := range all {
		fireAt, date, ok := EveningFire(int(d.hour), location(d.tz), now)
		if !ok {
			continue
		}
		p := EveningReminderPayload{Date: date, Hour: int(d.hour)}
		ok, err := Enqueue(ctx, tx, d.householdID, d.userID, KindEveningReminder, p, "evening:"+date, fireAt)
		if err != nil {
			return inserted, fmt.Errorf("enqueue evening reminder for user %d: %w", d.userID, err)
		}
		if ok {
			inserted++
		}
	}
	return inserted, nil
}

// eveningRecipientSQL: user $1's reminder hour and time zone, if they are
// not blocked, and whether their membership of household $2 is still active
// with a role in $3 in a household that is not archived.
const eveningRecipientSQL = `
SELECT u.evening_reminder_hour, u.timezone,
       EXISTS (
         SELECT 1 FROM memberships m
         JOIN households h ON h.id = m.household_id AND h.archived_at IS NULL
         WHERE m.household_id = $2 AND m.user_id = u.id AND m.left_at IS NULL AND m.role = ANY($3::text[])
       )
FROM users u
WHERE u.id = $1 AND u.blocked_at IS NULL`

// eveningRecordedSQL: user $1 created a transaction at or after $2 in any
// household (through any of their memberships, also one they have left
// since); transactions_created_by_idx answers it per membership.
const eveningRecordedSQL = `
SELECT EXISTS (
  SELECT 1 FROM memberships m
  JOIN transactions t ON t.created_by = m.id
  WHERE m.user_id = $1 AND t.created_at >= $2
)`

// eveningCurrent is stillCurrent for the evening reminder (handled false for
// other kinds). It runs before the generic role gate: a child records into
// its own wallet and gets the reminder too.
func eveningCurrent(ctx context.Context, tx *store.Tx, r db.ClaimDueNotificationsRow, uid int64, now time.Time) (current, handled bool, err error) {
	if r.Kind != KindEveningReminder {
		return false, false, nil
	}
	var p EveningReminderPayload
	if json.Unmarshal(r.Payload, &p) != nil {
		return false, true, nil
	}
	day, perr := time.Parse(time.DateOnly, p.Date)
	if perr != nil {
		return false, true, nil
	}
	var (
		hour   *int16
		tz     string
		writer bool
	)
	err = tx.Raw.QueryRow(ctx, eveningRecipientSQL, uid, r.HouseholdID, access.RolesWith(access.WriteWallet)).Scan(&hour, &tz, &writer)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, true, nil // blocked, or no such user
	}
	if err != nil {
		return false, true, err
	}
	if hour == nil || int(*hour) != p.Hour || !writer {
		return false, true, nil // turned off, moved to another hour, or no longer records there
	}
	loc := location(tz)
	if _, date, ok := EveningFire(p.Hour, loc, now); !ok || date != p.Date {
		return false, true, nil // past its window, or the day is over
	}
	midnight := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, loc)
	var recorded bool
	if err := tx.Raw.QueryRow(ctx, eveningRecordedSQL, uid, midnight).Scan(&recorded); err != nil {
		return false, true, err
	}
	return !recorded, true, nil
}
