package store

import (
	"context"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// migrationLockKey is the pg_advisory_lock key that serialises migration runs
// of several instances against the same database ("rozgor" in ASCII).
const migrationLockKey int64 = 0x726f7a676f72

// Migrate applies every not-yet-applied *.sql file of fsys (root directory,
// sorted by name), each in its own transaction. It is forward-only: applied
// files are recorded in schema_migrations by file name and never re-run.
// It returns the names of the files applied by this call.
func Migrate(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("read migrations: %w", err)
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	conn, err := pool.Acquire(ctx)
	if err != nil {
		return nil, fmt.Errorf("acquire connection: %w", err)
	}
	if _, err := conn.Exec(ctx, "SELECT pg_advisory_lock($1)", migrationLockKey); err != nil {
		// The lock may or may not have been granted: never pool this connection.
		discard(conn)
		return nil, fmt.Errorf("advisory lock: %w", err)
	}
	defer releaseLock(ctx, conn)

	if _, err := conn.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version    TEXT PRIMARY KEY,
		applied_at TIMESTAMPTZ NOT NULL DEFAULT now()
	)`); err != nil {
		return nil, fmt.Errorf("create schema_migrations: %w", err)
	}

	rows, err := conn.Query(ctx, "SELECT version FROM schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("read schema_migrations: %w", err)
	}
	done, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("read schema_migrations: %w", err)
	}
	applied := make(map[string]bool, len(done))
	for _, v := range done {
		applied[v] = true
	}

	var ran []string
	for _, name := range names {
		if applied[name] {
			continue
		}
		body, err := fs.ReadFile(fsys, path.Clean(name))
		if err != nil {
			return ran, fmt.Errorf("read %s: %w", name, err)
		}
		err = pgx.BeginFunc(ctx, conn, func(tx pgx.Tx) error {
			// No arguments: pgx uses the simple protocol, so a file may hold many statements.
			if _, err := tx.Exec(ctx, string(body)); err != nil {
				return err
			}
			_, err := tx.Exec(ctx, "INSERT INTO schema_migrations (version) VALUES ($1)", name)
			return err
		})
		if err != nil {
			return ran, fmt.Errorf("apply %s: %w", name, err)
		}
		ran = append(ran, name)
	}
	return ran, nil
}

// lockReleaser is the part of *pgxpool.Conn that releaseLock needs (an
// interface so the failure path can be tested).
type lockReleaser interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Release()
	Hijack() *pgx.Conn
}

// releaseLock unlocks the session-level advisory lock and returns the
// connection to the pool. If unlocking fails (or reports that the lock was
// not held), the connection is closed instead: a pooled connection still
// holding the lock would block every later migration run until it dies.
func releaseLock(ctx context.Context, conn lockReleaser) {
	// A fresh, bounded context: the caller's may already be cancelled.
	uctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	var unlocked bool
	if err := conn.QueryRow(uctx, "SELECT pg_advisory_unlock($1)", migrationLockKey).Scan(&unlocked); err != nil || !unlocked {
		discard(conn)
		return
	}
	conn.Release()
}

// discard removes the connection from the pool and closes it, which ends the
// session and with it any advisory lock it holds.
func discard(conn interface{ Hijack() *pgx.Conn }) {
	c := conn.Hijack()
	if c == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = c.Close(ctx)
}
