package store_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/migrations"
)

func TestMain(m *testing.M) { os.Exit(testdb.Run(m, "store")) }

func TestMigrateTwiceIsNoop(t *testing.T) {
	st := testdb.Store(t) // already migrated once by testdb
	ctx := context.Background()
	applied, err := store.Migrate(ctx, st.Pool, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != 0 {
		t.Fatalf("second run applied %v", applied)
	}
	// The advisory lock was released (no pooled connection still holds it).
	var held int
	if err := st.Pool.QueryRow(ctx, "SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND granted AND database = (SELECT oid FROM pg_database WHERE datname = current_database())").Scan(&held); err != nil || held != 0 {
		t.Fatalf("advisory locks still held: %d %v", held, err)
	}
	var n int
	if err := st.Pool.QueryRow(ctx, "SELECT count(*) FROM schema_migrations WHERE version = '0001_init.sql'").Scan(&n); err != nil || n != 1 {
		t.Fatalf("schema_migrations: n=%d err=%v", n, err)
	}
}

type fixture struct {
	userA, userB int64
	homeA, homeB int64
}

// seed creates users A and B, each owning one household, plus a session and
// a login request so their tables are non-empty.
func seed(t *testing.T, st *store.Store) fixture {
	t.Helper()
	var f fixture
	err := st.WithSystem(context.Background(), func(tx *store.Tx) error {
		q := func(sql string, args ...any) int64 {
			var id int64
			if err := tx.Raw.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
				t.Fatalf("%s: %v", sql, err)
			}
			return id
		}
		f.userA = q("INSERT INTO users (telegram_id, first_name) VALUES (910001, 'A') RETURNING id")
		f.userB = q("INSERT INTO users (telegram_id, first_name) VALUES (910002, 'B') RETURNING id")
		f.homeA = q("INSERT INTO households (name, created_by) VALUES ('Home A', $1) RETURNING id", f.userA)
		f.homeB = q("INSERT INTO households (name, created_by) VALUES ('Home B', $1) RETURNING id", f.userB)
		q("INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', 'A') RETURNING id", f.homeA, f.userA)
		q("INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'owner', 'B') RETURNING id", f.homeB, f.userB)
		q("INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, NULL, 'child', 'Virtual B') RETURNING id", f.homeB)
		q("INSERT INTO sessions (user_id, token_hash, kind, expires_at) VALUES ($1, '\\x01', 'dev', now() + interval '1 hour') RETURNING id", f.userA)
		q("INSERT INTO login_requests (code_hash, poll_hash, match_code, expires_at) VALUES ('\\x02', '\\x03', '42', now() + interval '5 minutes') RETURNING id")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func ids(t *testing.T, tx *store.Tx, sql string) []int64 {
	t.Helper()
	rows, err := tx.Raw.Query(context.Background(), sql)
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return out
}

func TestRLSIsolation(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	f := seed(t, st)

	err := st.WithUser(ctx, f.userA, func(tx *store.Tx) error {
		if got := ids(t, tx, "SELECT id FROM households"); len(got) != 1 || got[0] != f.homeA {
			t.Errorf("households visible to A: %v", got)
		}
		if got := ids(t, tx, "SELECT household_id FROM memberships"); len(got) != 1 || got[0] != f.homeA {
			t.Errorf("memberships visible to A: %v", got)
		}
		if got := ids(t, tx, "SELECT id FROM users"); len(got) != 1 || got[0] != f.userA {
			t.Errorf("users visible to A: %v", got)
		}
		tag, err := tx.Raw.Exec(ctx, "UPDATE households SET name = 'pwned' WHERE id = $1", f.homeB)
		if err != nil {
			t.Errorf("update B: %v", err)
		} else if tag.RowsAffected() != 0 {
			t.Errorf("update of B's household affected %d rows", tag.RowsAffected())
		}
		tag, err = tx.Raw.Exec(ctx, "UPDATE households SET name = 'Home A2' WHERE id = $1", f.homeA)
		if err != nil || tag.RowsAffected() != 1 {
			t.Errorf("owner update of own household: rows=%d err=%v", tag.RowsAffected(), err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	var name string
	if err := st.Pool.QueryRow(ctx, "SELECT name FROM households WHERE id = $1", f.homeB).Scan(&name); err != nil || name != "Home B" {
		t.Fatalf("B's household changed: %q %v", name, err)
	}

	for _, table := range []string{"sessions", "login_requests"} {
		err := st.WithUser(ctx, f.userA, func(tx *store.Tx) error {
			_, err := tx.Raw.Exec(ctx, "SELECT count(*) FROM "+table)
			return err
		})
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Errorf("%s: want permission denied (42501), got %v", table, err)
		}
	}

	// A user cannot add a real (non-virtual) member, even to their own household.
	err = st.WithUser(ctx, f.userA, func(tx *store.Tx) error {
		_, err := tx.Raw.Exec(ctx, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, 'adult', 'x')", f.homeA, f.userB)
		return err
	})
	if err == nil {
		t.Error("inserting a real member under RLS must fail")
	}
}

func TestWithUserRequiresID(t *testing.T) {
	st := testdb.Store(t)
	if err := st.WithUser(context.Background(), 0, func(*store.Tx) error { return nil }); err == nil {
		t.Fatal("WithUser(0) must fail")
	}
}
