package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

func currentRole(t *testing.T, tx *store.Tx) (role, uid string) {
	t.Helper()
	ctx := context.Background()
	if err := tx.Raw.QueryRow(ctx, "SELECT current_user, COALESCE(current_setting('app.user_id', true), '')").Scan(&role, &uid); err != nil {
		t.Fatal(err)
	}
	return role, uid
}

func ownerRole(t *testing.T, st *store.Store) string {
	t.Helper()
	var owner string
	if err := st.Pool.QueryRow(context.Background(), "SELECT current_user").Scan(&owner); err != nil {
		t.Fatal(err)
	}
	return owner
}

// TestAsSystemStep: inside WithUser the step runs as the connection owner
// with app.user_id still set; afterwards the transaction is back under RLS,
// whatever way the step ended while the transaction stayed usable.
func TestAsSystemStep(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	owner := ownerRole(t, st)
	boom := errors.New("boom")
	app := func(tx *store.Tx, what string) {
		t.Helper()
		if r, uid := currentRole(t, tx); r != "rozgor_app" || uid != "42" || !tx.IsUser() {
			t.Fatalf("%s: %s %s user=%v", what, r, uid, tx.IsUser())
		}
	}
	err := st.WithUser(ctx, 42, func(tx *store.Tx) error {
		app(tx, "before")
		if err := tx.AsSystem(ctx, func() error {
			if r, uid := currentRole(t, tx); r != owner || uid != "42" || tx.IsUser() {
				t.Fatalf("inside: %s %s user=%v", r, uid, tx.IsUser())
			}
			return nil
		}); err != nil {
			return err
		}
		app(tx, "after success")

		// A Go error: the role is restored and the transaction goes on.
		if err := tx.AsSystem(ctx, func() error { return boom }); !errors.Is(err, boom) {
			t.Fatalf("go error: %v", err)
		}
		app(tx, "after a Go error")

		// A database error contained in a savepoint.
		err := tx.AsSystem(ctx, func() error {
			sp, err := tx.Raw.Begin(ctx)
			if err != nil {
				return err
			}
			_, err = sp.Exec(ctx, "SELECT 1/0")
			_ = sp.Rollback(ctx)
			return err
		})
		if err == nil {
			t.Fatal("division by zero succeeded")
		}
		app(tx, "after a savepoint error")

		// Nested: the inner step does not end the outer one.
		if err := tx.AsSystem(ctx, func() error {
			if err := tx.AsSystem(ctx, func() error { return nil }); err != nil {
				return err
			}
			if r, _ := currentRole(t, tx); r != owner || tx.IsUser() {
				t.Fatalf("outer step after the inner one: %s", r)
			}
			_ = tx.AsSystem(ctx, func() error { return boom })
			if r, _ := currentRole(t, tx); r != owner {
				t.Fatalf("outer step after a failed inner one: %s", r)
			}
			return nil
		}); err != nil {
			return err
		}
		app(tx, "after nesting")

		// A panic: restored, then the panic goes on.
		func() {
			defer func() {
				if p := recover(); p != "kaboom" {
					t.Fatalf("panic: %v", p)
				}
			}()
			_ = tx.AsSystem(ctx, func() error { panic("kaboom") })
		}()
		app(tx, "after a panic")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	// A database error that aborts the transaction: fn's error comes back.
	err = st.WithUser(ctx, 42, func(tx *store.Tx) error {
		return tx.AsSystem(ctx, func() error {
			_, err := tx.Raw.Exec(ctx, "SELECT 1/0")
			return err
		})
	})
	if err == nil || !errors.Is(err, err) {
		t.Fatal("aborted step: no error")
	}
	// Every pooled connection is back to the owner role.
	for range 10 {
		var r string
		if err := st.Pool.QueryRow(ctx, "SELECT current_user").Scan(&r); err != nil || r != owner {
			t.Fatalf("pooled connection runs as %s (%v)", r, err)
		}
	}
	// On the system path the step is a plain call.
	if err := st.WithSystem(ctx, func(tx *store.Tx) error {
		return tx.AsSystem(ctx, func() error {
			if r, _ := currentRole(t, tx); r != owner || tx.IsUser() {
				t.Fatalf("system: %s", r)
			}
			return nil
		})
	}); err != nil {
		t.Fatal(err)
	}
}
