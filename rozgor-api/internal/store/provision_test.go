package store_test

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

// The tests themselves run as a restricted role (testdb provisions one), the
// way production does: no superuser, nothing that reaches outside the database.
func TestStoreRoleIsRestricted(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	super, err := st.Superuser(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if super {
		t.Fatal("the test store runs as a superuser")
	}
	for _, stmt := range []string{
		"COPY (SELECT 1) TO PROGRAM 'true'",
		"CREATE ROLE rozgor_must_not_exist",
		"SELECT pg_read_file('postgresql.conf')",
		"ALTER SYSTEM SET work_mem = '1MB'",
	} {
		_, err := st.Pool.Exec(ctx, stmt)
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
			t.Errorf("%s: want insufficient_privilege, got %v", stmt, err)
		}
	}
	// The system path still sees everything (table owner), the user path is under RLS.
	if err := st.WithSystem(ctx, func(tx *store.Tx) error {
		var who string
		if err := tx.Raw.QueryRow(ctx, "SELECT current_user::text").Scan(&who); err != nil {
			return err
		}
		var owned bool
		if err := tx.Raw.QueryRow(ctx,
			"SELECT pg_get_userbyid(relowner) = current_user FROM pg_class WHERE oid = 'users'::regclass").Scan(&owned); err != nil {
			return err
		}
		if !owned {
			t.Errorf("%s does not own the tables", who)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// adminConn opens an admin connection to database (the admin database when
// empty) and returns it with its URL.
func adminConn(t *testing.T, ctx context.Context, database string) (*pgx.Conn, string) {
	t.Helper()
	u, err := url.Parse(testdb.URL())
	if err != nil {
		t.Fatal(err)
	}
	if database != "" {
		u.Path = "/" + database
	}
	conn, err := pgx.Connect(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	return conn, u.String()
}

func roleURL(t *testing.T, adminURL, role, password string) string {
	t.Helper()
	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(role, password)
	return u.String()
}

func TestProvision(t *testing.T) {
	testdb.Store(t) // skips (or fails in CI) without a database
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	root, _ := adminConn(t, ctx, "")
	var super bool
	if err := root.QueryRow(ctx, "SELECT rolsuper FROM pg_roles WHERE rolname = current_user").Scan(&super); err != nil {
		t.Fatal(err)
	}
	if !super {
		t.Skip("the test admin is not a superuser: nothing to provision")
	}
	var b [4]byte
	_, _ = rand.Read(b[:])
	database := fmt.Sprintf("rozgor_prov_%d_%s", os.Getpid(), hex.EncodeToString(b[:]))
	role := database + "_owner"
	dbID, roleID := pgx.Identifier{database}.Sanitize(), pgx.Identifier{role}.Sanitize()
	if _, err := root.Exec(ctx, "CREATE DATABASE "+dbID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		c := context.Background()
		if _, err := root.Exec(c, "DROP DATABASE IF EXISTS "+dbID+" WITH (FORCE)"); err != nil {
			t.Errorf("drop database: %v", err)
		}
		if _, err := root.Exec(c, "DROP ROLE IF EXISTS "+roleID); err != nil {
			t.Errorf("drop role: %v", err)
		}
	})
	admin, adminURL := adminConn(t, ctx, database)

	login := func(password string) error {
		c, err := pgx.Connect(ctx, roleURL(t, adminURL, role, password))
		if err != nil {
			return err
		}
		return c.Close(ctx)
	}

	// 1. A fresh database: role, grant and ownership are all set up.
	changed, err := store.ProvisionAs(ctx, adminURL, role, "first-password")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"role created", "rozgor_app granted", "database owner set"} {
		if !slices.Contains(changed, want) {
			t.Errorf("fresh: %q missing in %v", want, changed)
		}
	}
	var plain bool
	var verifier string
	if err := admin.QueryRow(ctx, `
		SELECT rolcanlogin AND NOT (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls), rolpassword
		FROM pg_authid WHERE rolname = $1`, role).Scan(&plain, &verifier); err != nil {
		t.Fatal(err)
	}
	if !plain || !strings.HasPrefix(verifier, "SCRAM-SHA-256$4096:") || strings.Contains(verifier, "first-password") {
		t.Fatalf("role: plain=%v verifier=%q", plain, verifier)
	}

	// The role can do what the server needs — and what migration 0001 does.
	owner, err := pgx.Connect(ctx, roleURL(t, adminURL, role, "first-password"))
	if err != nil {
		t.Fatalf("login as the provisioned role: %v", err)
	}
	for _, stmt := range []string{
		"GRANT rozgor_app TO CURRENT_USER",
		"GRANT USAGE ON SCHEMA public TO rozgor_app",
		"CREATE TABLE provision_probe (id INT)",
		"ALTER TABLE provision_probe ENABLE ROW LEVEL SECURITY",
		"GRANT SELECT ON provision_probe TO rozgor_app",
		"INSERT INTO provision_probe VALUES (1)",
	} {
		if _, err := owner.Exec(ctx, stmt); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
	}
	var asOwner, asApp int
	if err := owner.QueryRow(ctx, "SELECT count(*) FROM provision_probe").Scan(&asOwner); err != nil {
		t.Fatal(err)
	}
	if err := pgx.BeginFunc(ctx, owner, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL ROLE rozgor_app"); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "SELECT count(*) FROM provision_probe").Scan(&asApp)
	}); err != nil {
		t.Fatal(err)
	}
	if asOwner != 1 || asApp != 0 { // no policy: RLS hides every row from rozgor_app
		t.Fatalf("rows: owner=%d rozgor_app=%d", asOwner, asApp)
	}
	if err := owner.Close(ctx); err != nil {
		t.Fatal(err)
	}

	// 2. Same settings again: nothing is written.
	if changed, err = store.ProvisionAs(ctx, adminURL, role, "first-password"); err != nil || len(changed) != 0 {
		t.Fatalf("second run: %v %v", changed, err)
	}
	var again string
	if err := admin.QueryRow(ctx, "SELECT rolpassword FROM pg_authid WHERE rolname = $1", role).Scan(&again); err != nil || again != verifier {
		t.Fatalf("second run rewrote the password: %v", err)
	}

	// 3. A new password is applied.
	if changed, err = store.ProvisionAs(ctx, adminURL, role, "second-password"); err != nil || !slices.Equal(changed, []string{"password set"}) {
		t.Fatalf("rotation: %v %v", changed, err)
	}
	if err := login("second-password"); err != nil {
		t.Fatalf("login with the new password: %v", err)
	}
	if login("surely-wrong-password") != nil { // the server checks passwords (not trust auth)
		if login("first-password") == nil {
			t.Fatal("the old password still works")
		}
	}

	// 4. A password hashed by the server itself is recognised: the verifier
	// computed here is the one PostgreSQL computes.
	if _, err := admin.Exec(ctx, "ALTER ROLE "+roleID+" PASSWORD 'hashed-by-server'"); err != nil {
		t.Fatal(err)
	}
	if changed, err = store.ProvisionAs(ctx, adminURL, role, "hashed-by-server"); err != nil || len(changed) != 0 {
		t.Fatalf("server-side hash not recognised: %v %v", changed, err)
	}

	// 5. Privileges gained behind our back are taken away.
	if _, err := admin.Exec(ctx, "ALTER ROLE "+roleID+" SUPERUSER CREATEDB CREATEROLE BYPASSRLS"); err != nil {
		t.Fatal(err)
	}
	if changed, err = store.ProvisionAs(ctx, adminURL, role, "hashed-by-server"); err != nil || !slices.Equal(changed, []string{"role attributes reset"}) {
		t.Fatalf("attribute reset: %v %v", changed, err)
	}
	if err := admin.QueryRow(ctx, "SELECT rolsuper OR rolcreatedb OR rolcreaterole OR rolbypassrls FROM pg_roles WHERE rolname = $1", role).Scan(&super); err != nil || super {
		t.Fatalf("role kept its privileges: %v %v", super, err)
	}

	// 6. A schema that holds somebody else's objects is refused.
	if _, err := admin.Exec(ctx, "CREATE TABLE made_by_admin (id INT)"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ProvisionAs(ctx, adminURL, role, "hashed-by-server"); err == nil || !strings.Contains(err.Error(), "belong to another role") {
		t.Fatalf("foreign objects: %v", err)
	}
	if _, err := admin.Exec(ctx, "DROP TABLE made_by_admin"); err != nil {
		t.Fatal(err)
	}

	// 7. Bad input.
	var adminName string
	if err := admin.QueryRow(ctx, "SELECT current_user::text").Scan(&adminName); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ owner, password string }{
		"administrator as owner": {adminName, "x"},
		"runtime role as owner":  {"rozgor_app", "x"},
		"system role as owner":   {"pg_monitor", "x"},
		"empty owner":            {"", "x"},
		"empty password":         {role, ""},
		"non-ASCII password":     {role, "parolʻ"},
		"control character":      {role, "a\nb"},
	} {
		if _, err := store.ProvisionAs(ctx, adminURL, c.owner, c.password); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// None of the refused calls left a trace.
	if changed, err = store.ProvisionAs(ctx, adminURL, role, "hashed-by-server"); err != nil || len(changed) != 0 {
		t.Fatalf("after refused calls: %v %v", changed, err)
	}
}

// A role that is not a superuser cannot provision.
func TestProvisionNeedsSuperuser(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	if super, err := st.Superuser(ctx); err != nil || super {
		t.Skipf("store role: superuser=%v err=%v", super, err)
	}
	conn, err := st.Pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := store.Provision(ctx, conn.Conn(), "rozgor_never_created", "x"); err == nil || !strings.Contains(err.Error(), "not a superuser") {
		t.Fatalf("want a superuser error, got %v", err)
	}
}

// The server starts without the administrator only on a role an earlier
// Provision prepared (cmd/server): CheckProvisioned refuses a role that cannot
// switch to rozgor_app or does not own the database, and accepts it afterwards.
func TestCheckProvisioned(t *testing.T) {
	st := testdb.Store(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if err := st.CheckProvisioned(ctx); err != nil {
		t.Fatalf("the test store: %v", err)
	}
	root, _ := adminConn(t, ctx, "")
	var super bool
	if err := root.QueryRow(ctx, "SELECT rolsuper FROM pg_roles WHERE rolname = current_user").Scan(&super); err != nil {
		t.Fatal(err)
	}
	if !super {
		t.Skip("the test admin is not a superuser: cannot create an unprepared role")
	}
	var b [4]byte
	_, _ = rand.Read(b[:])
	database := fmt.Sprintf("rozgor_check_%d_%s", os.Getpid(), hex.EncodeToString(b[:]))
	role := database + "_owner"
	dbID, roleID := pgx.Identifier{database}.Sanitize(), pgx.Identifier{role}.Sanitize()
	for _, stmt := range []string{
		"CREATE DATABASE " + dbID,
		"CREATE ROLE " + roleID + " LOGIN PASSWORD 'plain-password'",
	} {
		if _, err := root.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		c := context.Background()
		_, _ = root.Exec(c, "DROP DATABASE IF EXISTS "+dbID+" WITH (FORCE)")
		_, _ = root.Exec(c, "DROP ROLE IF EXISTS "+roleID)
	})
	_, adminURL := adminConn(t, ctx, database)
	check := func() error {
		s, err := store.Open(ctx, roleURL(t, adminURL, role, "plain-password"), 1)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		return s.CheckProvisioned(ctx)
	}

	err := check()
	if !errors.Is(err, store.ErrNotProvisioned) || !strings.Contains(err.Error(), "rozgor_app") ||
		!strings.Contains(err.Error(), "does not own the database") {
		t.Fatalf("unprepared role: %v", err)
	}
	if _, err := store.ProvisionAs(ctx, adminURL, role, "plain-password"); err != nil {
		t.Fatal(err)
	}
	if err := check(); err != nil {
		t.Fatalf("after Provision: %v", err)
	}
	// Half-prepared: the database handed back to the administrator.
	if _, err := root.Exec(ctx, "ALTER DATABASE "+dbID+" OWNER TO CURRENT_USER"); err != nil {
		t.Fatal(err)
	}
	if err := check(); !errors.Is(err, store.ErrNotProvisioned) || strings.Contains(err.Error(), "rozgor_app") {
		t.Fatalf("not the owner: %v", err)
	}
}
