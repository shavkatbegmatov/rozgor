package store

import (
	"context"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

// appRole is the role user transactions switch to (SET LOCAL ROLE): the
// grants and the RLS policies of the migrations are written for it.
const appRole = "rozgor_app"

// scramIterations is PostgreSQL's default SCRAM iteration count.
const scramIterations = 4096

// ProvisionAs connects as the instance administrator (adminDSN) and runs
// Provision for owner. The administrator connection is closed before it
// returns: the server's pool never uses it.
func ProvisionAs(ctx context.Context, adminDSN, owner, password string) ([]string, error) {
	conn, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		return nil, fmt.Errorf("connect as administrator: %w", err)
	}
	defer conn.Close(context.WithoutCancel(ctx)) //nolint:errcheck
	return Provision(ctx, conn, owner, password)
}

// Provision prepares the application database for a restricted owner role, so
// that the server does not have to connect as a superuser. conn is a
// superuser session in that database (POSTGRES_USER of the container).
//
// After Provision:
//   - owner can log in with password and has no instance-level power:
//     NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS;
//   - rozgor_app exists; owner may switch to it (WithUser) and grant it
//     (migration 0001 grants it to CURRENT_USER);
//   - owner owns the database and, with it, schema public (PostgreSQL 15+),
//     so it creates and owns every table. A table owner is not subject to
//     RLS, which is what WithSystem relies on.
//
// It is idempotent and changes only what differs: a restart with the same
// settings writes nothing, a new password is applied (rotation). The password
// is sent as a SCRAM-SHA-256 verifier, never in clear text, so it cannot
// reach the server log. The returned list names what was changed.
//
// It refuses a database whose schema already holds objects of another role:
// that database was migrated by a different user and must be handed over by
// hand.
func Provision(ctx context.Context, conn *pgx.Conn, owner, password string) ([]string, error) {
	if owner == "" || owner == appRole || strings.HasPrefix(owner, "pg_") {
		return nil, fmt.Errorf("provision: %q cannot be the owner role", owner)
	}
	if !printableASCII(password) {
		// Other characters need SASLprep to match what the client sends at login.
		return nil, errors.New("provision: the owner password must be non-empty printable ASCII")
	}
	ownerID := pgx.Identifier{owner}.Sanitize()

	var changed []string
	err := pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
		changed = changed[:0]
		var admin string
		var super bool
		if err := tx.QueryRow(ctx,
			`SELECT rolname::text, rolsuper FROM pg_roles WHERE rolname = current_user`).Scan(&admin, &super); err != nil {
			return err
		}
		if !super {
			return fmt.Errorf("administrator %q is not a superuser", admin)
		}
		if admin == owner {
			return fmt.Errorf("the owner role must differ from the administrator %q", admin)
		}

		// 1. The owner: a plain login role.
		const attrs = "LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS"
		var plain bool
		var stored *string
		err := tx.QueryRow(ctx, `
			SELECT rolcanlogin AND NOT (rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls),
			       rolpassword
			FROM pg_authid WHERE rolname = $1`, owner).Scan(&plain, &stored)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			verifier, err := newScramVerifier(password)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "CREATE ROLE "+ownerID+" "+attrs+" PASSWORD '"+verifier+"'"); err != nil {
				return err
			}
			changed = append(changed, "role created")
		case err != nil:
			return err
		default:
			if !plain {
				if _, err := tx.Exec(ctx, "ALTER ROLE "+ownerID+" "+attrs); err != nil {
					return err
				}
				changed = append(changed, "role attributes reset")
			}
			if stored == nil || !scramMatches(*stored, password) {
				verifier, err := newScramVerifier(password)
				if err != nil {
					return err
				}
				if _, err := tx.Exec(ctx, "ALTER ROLE "+ownerID+" PASSWORD '"+verifier+"'"); err != nil {
					return err
				}
				changed = append(changed, "password set")
			}
		}

		// 2. The runtime role and the owner's right to switch to and grant it.
		var appExists, granted bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = $1),
			       EXISTS (SELECT 1 FROM pg_auth_members m
			               JOIN pg_roles r ON r.oid = m.roleid
			               JOIN pg_roles o ON o.oid = m.member
			               WHERE r.rolname = $1 AND o.rolname = $2 AND m.admin_option)`,
			appRole, owner).Scan(&appExists, &granted); err != nil {
			return err
		}
		if !appExists {
			if _, err := tx.Exec(ctx, "CREATE ROLE "+appRole+" NOLOGIN"); err != nil {
				return err
			}
			changed = append(changed, appRole+" created")
		}
		if !granted {
			if _, err := tx.Exec(ctx, "GRANT "+appRole+" TO "+ownerID+" WITH ADMIN OPTION"); err != nil {
				return err
			}
			changed = append(changed, appRole+" granted")
		}

		// 3. Ownership of the database (and so of schema public).
		var database, current string
		if err := tx.QueryRow(ctx, `
			SELECT d.datname::text, r.rolname::text
			FROM pg_database d JOIN pg_roles r ON r.oid = d.datdba
			WHERE d.datname = current_database()`).Scan(&database, &current); err != nil {
			return err
		}
		if current != owner {
			if _, err := tx.Exec(ctx, "ALTER DATABASE "+pgx.Identifier{database}.Sanitize()+" OWNER TO "+ownerID); err != nil {
				return err
			}
			changed = append(changed, "database owner set")
		}

		// 4. Nothing in the schema may belong to someone else: the owner could
		// neither read nor migrate it.
		var foreign int
		if err := tx.QueryRow(ctx, `
			SELECT count(*) FROM (
			  SELECT c.oid FROM pg_class c
			  JOIN pg_namespace n ON n.oid = c.relnamespace
			  JOIN pg_roles r ON r.oid = c.relowner
			  WHERE n.nspname = 'public' AND c.relkind IN ('r','p','v','m','S','f') AND r.rolname <> $1
			  UNION ALL
			  SELECT p.oid FROM pg_proc p
			  JOIN pg_namespace n ON n.oid = p.pronamespace
			  JOIN pg_roles r ON r.oid = p.proowner
			  WHERE n.nspname = 'public' AND r.rolname <> $1
			) x`, owner).Scan(&foreign); err != nil {
			return err
		}
		if foreign > 0 {
			return fmt.Errorf("%d objects in schema public of database %q belong to another role: "+
				"the database was migrated by a different user and must be handed over to %q by hand", foreign, database, owner)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("provision: %w", err)
	}
	return changed, nil
}

// ErrNotProvisioned: the pool's role has not been prepared by Provision.
var ErrNotProvisioned = errors.New("database role is not prepared")

// CheckProvisioned reports whether the pool's role can run the server without
// the administrator, that is, whether an earlier Provision prepared it: it may
// switch to and grant rozgor_app, and it owns the database. A superuser passes
// (local development). Without the administrator password nothing prepares the
// role, so production starts without it only after one start with it
// (DEPLOY.md, "Baza rollari"); this turns a half-prepared database into one
// clear error instead of a failed migration or a failed first request.
func (s *Store) CheckProvisioned(ctx context.Context) error {
	var role string
	var super, member, owner bool
	err := s.Pool.QueryRow(ctx, `
		SELECT r.rolname::text, r.rolsuper,
		       EXISTS (SELECT 1 FROM pg_auth_members m JOIN pg_roles a ON a.oid = m.roleid
		               WHERE a.rolname = $1 AND m.member = r.oid AND m.admin_option),
		       COALESCE((SELECT d.datdba = r.oid FROM pg_database d WHERE d.datname = current_database()), false)
		FROM pg_roles r WHERE r.rolname = current_user`, appRole).Scan(&role, &super, &member, &owner)
	if err != nil {
		return fmt.Errorf("check database role: %w", err)
	}
	if super {
		return nil
	}
	var missing []string
	if !member {
		missing = append(missing, appRole+" is not granted to it with admin option")
	}
	if !owner {
		missing = append(missing, "it does not own the database")
	}
	if len(missing) > 0 {
		return fmt.Errorf("%w: %q: %s", ErrNotProvisioned, role, strings.Join(missing, "; "))
	}
	return nil
}

// Superuser reports whether the pool's role is a PostgreSQL superuser.
func (s *Store) Superuser(ctx context.Context) (bool, error) {
	var super bool
	err := s.Pool.QueryRow(ctx, `SELECT rolsuper FROM pg_roles WHERE rolname = current_user`).Scan(&super)
	return super, err
}

func printableASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return s != ""
}

// newScramVerifier returns a SCRAM-SHA-256 verifier for password with a fresh salt.
func newScramVerifier(password string) (string, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	return scramVerifier(password, salt, scramIterations)
}

// scramVerifier builds what PostgreSQL stores in pg_authid.rolpassword
// (RFC 5802): SCRAM-SHA-256$<iterations>:<salt>$<StoredKey>:<ServerKey>.
// Its alphabet is base64 plus "$:-", so it needs no quoting in a literal.
func scramVerifier(password string, salt []byte, iterations int) (string, error) {
	salted, err := pbkdf2.Key(sha256.New, password, salt, iterations, sha256.Size)
	if err != nil {
		return "", err
	}
	mac := func(msg string) []byte {
		h := hmac.New(sha256.New, salted)
		h.Write([]byte(msg))
		return h.Sum(nil)
	}
	storedKey := sha256.Sum256(mac("Client Key"))
	b64 := base64.StdEncoding.EncodeToString
	return fmt.Sprintf("SCRAM-SHA-256$%d:%s$%s:%s", iterations, b64(salt), b64(storedKey[:]), b64(mac("Server Key"))), nil
}

// scramMatches reports whether verifier (pg_authid.rolpassword) was derived
// from password. Anything that is not a SCRAM-SHA-256 verifier does not match.
func scramMatches(verifier, password string) bool {
	rest, ok := strings.CutPrefix(verifier, "SCRAM-SHA-256$")
	if !ok {
		return false
	}
	head, _, ok := strings.Cut(rest, "$")
	if !ok {
		return false
	}
	iterText, saltText, ok := strings.Cut(head, ":")
	if !ok {
		return false
	}
	iterations, err := strconv.Atoi(iterText)
	if err != nil || iterations < 1 || iterations > 1_000_000 {
		return false
	}
	salt, err := base64.StdEncoding.DecodeString(saltText)
	if err != nil {
		return false
	}
	want, err := scramVerifier(password, salt, iterations)
	return err == nil && subtle.ConstantTimeCompare([]byte(want), []byte(verifier)) == 1
}
