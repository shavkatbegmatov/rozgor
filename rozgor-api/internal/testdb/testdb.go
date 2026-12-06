// Package testdb gives each test package its own freshly migrated database.
//
// Usage in a package:
//
//	func TestMain(m *testing.M) { os.Exit(testdb.Run(m, "auth")) }
//	func TestX(t *testing.T) { st := testdb.Store(t); ... }
//
// TEST_DATABASE_URL points at a server where the user may CREATE DATABASE
// (default: the docker-compose.dev.yml instance). When it is unreachable the
// DB tests are skipped locally but fail when CI=true.
//
// When that user is a superuser (the dev instance, CI), the tests do not run
// as it: store.Provision prepares a restricted owner role, exactly as the
// server does in production, and the package's Store connects as that role.
// A migration or a query that needs superuser rights therefore fails here
// first.
package testdb

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/migrations"
)

// DefaultURL is used when TEST_DATABASE_URL is unset.
const DefaultURL = "postgres://rozgor:rozgor-dev@127.0.0.1:5439/postgres?sslmode=disable"

// setupLockKey serialises database creation and migration across test
// processes. It is taken in the admin database: advisory locks are
// per-database, while the roles (rozgor_app, the test owner) are cluster-wide.
const setupLockKey int64 = 0x726f7a74657374

// The restricted role the tests connect as when the admin user is a
// superuser. It is shared by all test databases of the instance.
const (
	ownerRole     = "rozgor_test_owner"
	ownerPassword = "rozgor-test"
)

var (
	shared   *store.Store
	setupErr error
)

// URL returns the admin connection URL for tests.
func URL() string {
	if u := os.Getenv("TEST_DATABASE_URL"); u != "" {
		return u
	}
	return DefaultURL
}

// Run creates and migrates a database named after label, runs the tests and
// drops the database afterwards.
func Run(m *testing.M, label string) int {
	name, err := setup(label)
	if err != nil {
		setupErr = err
		fmt.Fprintf(os.Stderr, "testdb: database unavailable: %v\n", err)
	}
	code := m.Run()
	if shared != nil {
		shared.Close()
		if err := drop(name); err != nil {
			fmt.Fprintf(os.Stderr, "testdb: drop %s: %v\n", name, err)
		}
	}
	return code
}

// Store returns the package database, skipping (or failing in CI) when it is unavailable.
func Store(t testing.TB) *store.Store {
	t.Helper()
	if shared == nil {
		if os.Getenv("CI") == "true" {
			t.Fatalf("test database unavailable (CI=true): %v", setupErr)
		}
		t.Skipf("test database unavailable: %v", setupErr)
	}
	return shared
}

// Now returns the database server's current time.
func Now(t testing.TB, st *store.Store) time.Time {
	t.Helper()
	var now time.Time
	if err := st.Pool.QueryRow(context.Background(), "SELECT clock_timestamp()").Scan(&now); err != nil {
		t.Fatal(err)
	}
	return now
}

// Clock returns a clock that runs on the database server's time: the gap
// between the two clocks is measured once and added to every reading of Go's.
//
// A test gives it to the services whose "now" meets times the database
// stamped itself (now(), column defaults, triggers): session and login
// expiry, the outbox's due times, leases and retention. In production the two
// clocks agree (one host), but the calendar check (docs/HOLAT.md, "Testlar
// haqida") moves Go's clock only, and such a test then failed from the gap
// alone. Logic that depends on the date itself (due days, "yesterday", gap
// rounds) keeps Go's clock, so the calendar check still moves it.
func Clock(t testing.TB, st *store.Store) func() time.Time {
	t.Helper()
	before := time.Now()
	db := Now(t, st)
	off := db.Sub(before.Add(time.Since(before) / 2))
	return func() time.Time { return time.Now().Add(off) }
}

func setup(label string) (string, error) {
	name, st, err := create(label)
	if err != nil {
		return "", err
	}
	shared = st
	return name, nil
}

// create makes a freshly migrated database and connects to it as the
// restricted owner role (when the admin is a superuser).
func create(label string) (string, *store.Store, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, URL())
	if err != nil {
		return "", nil, err
	}
	defer admin.Close(context.Background())

	var b [4]byte
	_, _ = rand.Read(b[:])
	name := fmt.Sprintf("rozgor_test_%s_%d_%s", sanitize(label), os.Getpid(), hex.EncodeToString(b[:]))

	if _, err := admin.Exec(ctx, "SELECT pg_advisory_lock($1)", setupLockKey); err != nil {
		return "", nil, err
	}
	defer admin.Exec(context.Background(), "SELECT pg_advisory_unlock($1)", setupLockKey) //nolint:errcheck

	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		return "", nil, fmt.Errorf("create database: %w", err)
	}
	u, err := url.Parse(AdminURL(name))
	if err != nil {
		_ = drop(name)
		return "", nil, err
	}
	var super bool
	if err := admin.QueryRow(ctx, "SELECT rolsuper FROM pg_roles WHERE rolname = current_user").Scan(&super); err != nil {
		_ = drop(name)
		return "", nil, err
	}
	if super {
		if _, err := store.ProvisionAs(ctx, u.String(), ownerRole, ownerPassword); err != nil {
			_ = drop(name)
			return "", nil, err
		}
		u.User = url.UserPassword(ownerRole, ownerPassword)
	}
	st, err := store.Open(ctx, u.String(), 8)
	if err != nil {
		_ = drop(name)
		return "", nil, err
	}
	if _, err := store.Migrate(ctx, st.Pool, migrations.FS); err != nil {
		st.Close()
		_ = drop(name)
		return "", nil, fmt.Errorf("migrate: %w", err)
	}
	return name, st, nil
}

// AdminURL is the admin connection URL (URL) pointed at database name.
func AdminURL(name string) string {
	u, err := url.Parse(URL())
	if err != nil {
		return ""
	}
	u.Path = "/" + name
	return u.String()
}

// Name returns the name of the database st is connected to.
func Name(t testing.TB, st *store.Store) string {
	t.Helper()
	return st.Pool.Config().ConnConfig.Database
}

// Another creates one more freshly migrated database for t (connected as
// the same restricted role as Store) and drops it when t ends. It returns
// the store and the database name (AdminURL(name) reaches it as the admin).
func Another(t testing.TB, label string) (*store.Store, string) {
	t.Helper()
	Store(t) // skip or fail like the package database
	name, st, err := create(label)
	if err != nil {
		t.Fatalf("testdb: another database: %v", err)
	}
	t.Cleanup(func() {
		st.Close()
		if err := drop(name); err != nil {
			t.Errorf("testdb: drop %s: %v", name, err)
		}
	})
	return st, name
}

// AdminIsSuperuser reports whether the admin connection (URL) is a
// superuser; tests that need one skip otherwise (and fail when CI=true).
func AdminIsSuperuser(t testing.TB) bool {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, URL())
	if err != nil {
		t.Fatalf("testdb: admin connection: %v", err)
	}
	defer admin.Close(context.Background())
	var super bool
	if err := admin.QueryRow(ctx, "SELECT rolsuper FROM pg_roles WHERE rolname = current_user").Scan(&super); err != nil {
		t.Fatalf("testdb: admin role: %v", err)
	}
	return super
}

func drop(name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	admin, err := pgx.Connect(ctx, URL())
	if err != nil {
		return err
	}
	defer admin.Close(context.Background())
	_, err = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
	return err
}

func sanitize(s string) string {
	var b strings.Builder
	for _, c := range strings.ToLower(s) {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			b.WriteRune(c)
		}
	}
	return b.String()
}
