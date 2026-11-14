package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

// sysID runs one INSERT ... RETURNING id on the system path.
func sysID(t *testing.T, st *store.Store, sql string, args ...any) int64 {
	t.Helper()
	var id int64
	if err := st.Pool.QueryRow(context.Background(), sql, args...).Scan(&id); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return id
}

func newUserID(t *testing.T, st *store.Store, tgID int64) int64 {
	return sysID(t, st, "INSERT INTO users (telegram_id, first_name) VALUES ($1, 'U') RETURNING id", tgID)
}

func member(t *testing.T, st *store.Store, household, user int64, role string) int64 {
	return sysID(t, st, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, $2, $3, 'M') RETURNING id",
		household, user, role)
}

// asUser runs one statement under RLS (committing, so deferred triggers fire)
// and returns rows affected.
func asUser(st *store.Store, user int64, sql string, args ...any) (int64, error) {
	var n int64
	err := st.WithUser(context.Background(), user, func(tx *store.Tx) error {
		tag, err := tx.Raw.Exec(context.Background(), sql, args...)
		n = tag.RowsAffected()
		return err
	})
	return n, err
}

func pgCode(err error) (code, constraint string) {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code, pgErr.ConstraintName
	}
	return "", ""
}

func TestMembershipPolicies(t *testing.T) {
	st := testdb.Store(t)
	owner := newUserID(t, st, 920001)
	adult := newUserID(t, st, 920002)
	leaver := newUserID(t, st, 920003)
	coOwner := newUserID(t, st, 920004)

	home := sysID(t, st, "INSERT INTO households (name, created_by) VALUES ('Policies', $1) RETURNING id", owner)
	ownerRow := member(t, st, home, owner, "owner")
	adultRow := member(t, st, home, adult, "adult")
	leftRow := member(t, st, home, leaver, "adult")
	if _, err := st.Pool.Exec(context.Background(), "UPDATE memberships SET left_at = now() WHERE id = $1", leftRow); err != nil {
		t.Fatal(err)
	}
	coOwnerRow := member(t, st, home, coOwner, "owner")

	// Positive control: an owner edits an active non-owner member.
	if n, err := asUser(st, owner, "UPDATE memberships SET display_name = 'Katta oʻgʻil' WHERE id = $1", adultRow); err != nil || n != 1 {
		t.Fatalf("owner edits adult: n=%d err=%v", n, err)
	}

	// A member who left cannot be silently re-added by clearing left_at.
	if n, err := asUser(st, owner, "UPDATE memberships SET left_at = NULL WHERE id = $1", leftRow); err != nil || n != 0 {
		t.Fatalf("owner revives left member: n=%d err=%v (want 0 rows)", n, err)
	}
	// Another owner's row is off limits.
	if n, err := asUser(st, owner, "UPDATE memberships SET role = 'adult' WHERE id = $1", coOwnerRow); err != nil || n != 0 {
		t.Fatalf("owner demotes co-owner: n=%d err=%v (want 0 rows)", n, err)
	}
	if n, err := asUser(st, owner, "UPDATE memberships SET display_name = 'x' WHERE id = $1", coOwnerRow); err != nil || n != 0 {
		t.Fatalf("owner renames co-owner: n=%d err=%v (want 0 rows)", n, err)
	}
	// Not an owner: cannot edit anyone.
	if n, err := asUser(st, adult, "UPDATE memberships SET display_name = 'x' WHERE id = $1", ownerRow); err != nil || n != 0 {
		t.Fatalf("adult edits owner: n=%d err=%v (want 0 rows)", n, err)
	}

	// With a second owner present, an owner may step down.
	if n, err := asUser(st, owner, "UPDATE memberships SET role = 'adult' WHERE id = $1", ownerRow); err != nil || n != 1 {
		t.Fatalf("owner steps down while a co-owner exists: n=%d err=%v", n, err)
	}
	// Now coOwner is the last owner: cannot demote themself or leave.
	for _, sql := range []string{
		"UPDATE memberships SET role = 'adult' WHERE id = $1",
		"UPDATE memberships SET left_at = now() WHERE id = $1",
	} {
		_, err := asUser(st, coOwner, sql, coOwnerRow)
		if code, constraint := pgCode(err); code != "23514" || constraint != "memberships_keep_an_owner" {
			t.Fatalf("%s by last owner: want check_violation memberships_keep_an_owner, got %v", sql, err)
		}
	}
	var role string
	var leftAt *string
	if err := st.Pool.QueryRow(context.Background(), "SELECT role, left_at::text FROM memberships WHERE id = $1", coOwnerRow).Scan(&role, &leftAt); err != nil || role != "owner" || leftAt != nil {
		t.Fatalf("last owner row changed: %s %v %v", role, leftAt, err)
	}

	// Handing over in one transaction is fine (the check is deferred to commit):
	// promote the adult, then step down.
	err := st.WithUser(context.Background(), coOwner, func(tx *store.Tx) error {
		ctx := context.Background()
		if _, err := tx.Raw.Exec(ctx, "UPDATE memberships SET role = 'owner' WHERE id = $1", adultRow); err != nil {
			return err
		}
		_, err := tx.Raw.Exec(ctx, "UPDATE memberships SET left_at = now() WHERE id = $1", coOwnerRow)
		return err
	})
	if err != nil {
		t.Fatalf("ownership hand-over: %v", err)
	}
}

func TestMembershipInsertColumns(t *testing.T) {
	st := testdb.Store(t)
	owner := newUserID(t, st, 920101)
	home := sysID(t, st, "INSERT INTO households (name, created_by) VALUES ('Insert', $1) RETURNING id", owner)
	member(t, st, home, owner, "owner")

	// Positive control: an owner adds a virtual member through the granted columns.
	if n, err := asUser(st, owner, "INSERT INTO memberships (household_id, user_id, role, display_name) VALUES ($1, NULL, 'child', 'Kichkina')", home); err != nil || n != 1 {
		t.Fatalf("virtual member insert: n=%d err=%v", n, err)
	}
	for _, sql := range []string{
		"INSERT INTO memberships (household_id, role, display_name, created_at) VALUES ($1, 'child', 'x', now() - interval '1 year')",
		"INSERT INTO memberships (household_id, role, display_name, left_at) VALUES ($1, 'child', 'x', now())",
	} {
		_, err := asUser(st, owner, sql, home)
		if code, _ := pgCode(err); code != "42501" {
			t.Fatalf("%s: want permission denied (42501), got %v", sql, err)
		}
	}
}
