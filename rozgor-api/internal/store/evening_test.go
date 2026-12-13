package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

// The evening reminder hour (0020) is the user's own setting: the
// application role changes it on its own row only (users_update_self), and
// only to an hour of the day.
func TestEveningReminderHourIsOwn(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	var a, b int64
	for tg, id := range map[int64]*int64{910101: &a, 910102: &b} {
		if err := st.Pool.QueryRow(ctx, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'U') RETURNING id", tg).Scan(id); err != nil {
			t.Fatal(err)
		}
	}
	err := st.WithUser(ctx, a, func(tx *store.Tx) error {
		tag, err := tx.Raw.Exec(ctx, "UPDATE users SET evening_reminder_hour = 21 WHERE id = $1", b)
		if err != nil || tag.RowsAffected() != 0 {
			t.Errorf("another user's hour: rows=%d err=%v", tag.RowsAffected(), err)
		}
		tag, err = tx.Raw.Exec(ctx, "UPDATE users SET evening_reminder_hour = 21 WHERE id = $1", a)
		if err != nil || tag.RowsAffected() != 1 {
			t.Errorf("own hour: rows=%d err=%v", tag.RowsAffected(), err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range []int{-1, 24} {
		err := st.WithUser(ctx, a, func(tx *store.Tx) error {
			_, err := tx.Raw.Exec(ctx, "UPDATE users SET evening_reminder_hour = $2 WHERE id = $1", a, h)
			return err
		})
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
			t.Errorf("hour %d: want a check violation (23514), got %v", h, err)
		}
	}
	var hourA, hourB *int16
	if err := st.Pool.QueryRow(ctx, "SELECT (SELECT evening_reminder_hour FROM users WHERE id = $1), (SELECT evening_reminder_hour FROM users WHERE id = $2)",
		a, b).Scan(&hourA, &hourB); err != nil {
		t.Fatal(err)
	}
	if hourA == nil || *hourA != 21 || hourB != nil {
		t.Fatalf("hours after the updates: A %v, B %v", hourA, hourB)
	}
}
