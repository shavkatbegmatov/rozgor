// Package backup produces the nightly backup of the whole database: a plain
// SQL data script (Dump), gzip-compressed and encrypted in OpenSSL's format
// (NewEncrypter), sent to the instance operator through the Telegram bot
// (Job). The schema is not part of the backup: it is rebuilt from the
// migrations, and the script refuses a database whose migrations differ.
//
// No row data ever reaches a log line or an error message of this package.
package backup

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// FormatVersion is written into the script header.
const FormatVersion = 1

// lockKey serialises backup runs (of several instances on one database):
// "rozbak" in ASCII.
const lockKey int64 = 0x726f7a62616b

// ErrBusy: another backup holds the lock; the caller skips quietly.
var ErrBusy = errors.New("backup: another backup is in progress")

// Meta is what the script header records.
type Meta struct {
	TakenAt time.Time
	Version string // application version
}

// Stats describes a written script.
type Stats struct {
	Tables    int
	Rows      int64
	Sequences int
}

// migrationsTable is checked, not dumped: the restore target must have been
// migrated to exactly the same versions.
const migrationsTable = "schema_migrations"

// versionRe bounds what a migration version may look like, so that it can be
// written into a comment and a string literal without any escaping question.
var versionRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,200}$`)

// Dump writes a data-only SQL script of schema public to w, restorable with
// psql (see the package documentation). It runs on conn in one REPEATABLE
// READ READ ONLY transaction, so the copy is consistent; the connection must
// be idle and is left idle. Row data is streamed (COPY) and never held in
// memory. It returns ErrBusy when another backup is running.
//
// Statement order matters. TRUNCATE and a table-rewriting ALTER TABLE are
// not MVCC-safe: committed after the transaction's snapshot but before a
// table is read, they make that table look empty and the copy would
// silently lose it. So every table is locked (ACCESS SHARE, which such
// statements wait for) BEFORE the snapshot is taken: in REPEATABLE READ the
// snapshot is taken by the first statement that is not a utility command,
// and BEGIN, SET and LOCK are utility commands. They are sent with the
// simple protocol, so no extended-protocol step can take one either. No
// SELECT - not even the advisory lock - may run before the LOCK.
func Dump(ctx context.Context, conn *pgx.Conn, w io.Writer, meta Meta) (st Stats, err error) {
	// a. The tables to lock, read before the transaction (autocommit).
	locked, err := publicTables(ctx, conn)
	if err != nil {
		return st, err
	}

	// b. BEGIN, settings and LOCK: no snapshot yet.
	pg := conn.PgConn()
	exec := func(sql string) error {
		_, err := pg.Exec(ctx, sql).ReadAll()
		return err
	}
	if err := exec("BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY"); err != nil {
		return st, fmt.Errorf("backup: begin: %w", err)
	}
	defer func() {
		// Read only: nothing to keep. Bounded, so a dead connection cannot
		// hang the caller (or shutdown).
		if pg.TxStatus() == 'I' || pg.IsClosed() {
			return
		}
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		_, _ = pg.Exec(rctx, "ROLLBACK").ReadAll()
	}()
	for _, s := range []string{
		// A row-filtering policy raises an error instead of silently
		// producing a partial copy (as pg_dump does).
		"SET LOCAL row_security = off",
		"SET LOCAL datestyle = 'ISO, YMD'",
		"SET LOCAL intervalstyle = 'postgres'",
		"SET LOCAL extra_float_digits = 3",
		"SET LOCAL timezone = 'UTC'",
		"SET LOCAL bytea_output = 'hex'",
		// A migration holding a table for longer fails the run (retried
		// later) instead of blocking it for good.
		"SET LOCAL lock_timeout = '30s'",
	} {
		if err := exec(s); err != nil {
			return st, fmt.Errorf("backup: %s: %w", s, err)
		}
	}
	names := make([]string, len(locked))
	for i, t := range locked {
		names[i] = "public." + quoteIdent(t)
	}
	if err := exec("LOCK TABLE " + strings.Join(names, ", ") + " IN ACCESS SHARE MODE"); err != nil {
		return st, fmt.Errorf("backup: lock tables: %w", err)
	}
	if afterLock != nil {
		afterLock()
	}

	// c. From here on, the snapshot (taken by the next statement).
	var tx querier = conn
	var got bool
	if err := tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock($1)", lockKey).Scan(&got); err != nil {
		return st, fmt.Errorf("backup: advisory lock: %w", err)
	}
	if !got {
		return st, ErrBusy
	}
	if err := otherSchemas(ctx, tx); err != nil {
		return st, err
	}
	tables, err := listTables(ctx, tx)
	if err != nil {
		return st, err
	}
	if err := sameTables(locked, tables); err != nil {
		return st, err
	}
	versions, err := migrationVersions(ctx, tx)
	if err != nil {
		return st, err
	}
	seqs, err := listSequences(ctx, tx)
	if err != nil {
		return st, err
	}

	bw := bufio.NewWriterSize(w, 32<<10)
	header(bw, meta, versions, tables)
	for _, t := range tables {
		if len(t.cols) == 0 {
			continue // nothing to copy; the TRUNCATE above empties it
		}
		cols := make([]string, len(t.cols))
		for i, c := range t.cols {
			cols[i] = quoteIdent(c)
		}
		target := "public." + quoteIdent(t.name) + " (" + strings.Join(cols, ", ") + ")"
		fmt.Fprintf(bw, "\nCOPY %s FROM stdin;\n", target)
		tag, err := pg.CopyTo(ctx, bw, "COPY "+target+" TO STDOUT")
		if err != nil {
			return st, fmt.Errorf("backup: copy %s: %w", t.name, err)
		}
		bw.WriteString("\\.\n")
		st.Rows += tag.RowsAffected()
		st.Tables++
	}

	// Sequences after the tables: read inside the same transaction, they are
	// at least as far as any value a copied row holds (nextval is not
	// transactional).
	if len(seqs) > 0 {
		bw.WriteString("\n")
	}
	for _, s := range seqs {
		var last int64
		var called bool
		q := "SELECT last_value, is_called FROM public." + quoteIdent(s)
		if err := tx.QueryRow(ctx, q).Scan(&last, &called); err != nil {
			return st, fmt.Errorf("backup: sequence %s: %w", s, err)
		}
		fmt.Fprintf(bw, "SELECT pg_catalog.setval(%s, %d, %t);\n", quoteLiteral("public."+quoteIdent(s)), last, called)
		st.Sequences++
	}
	bw.WriteString("\nCOMMIT;\n")
	if err := bw.Flush(); err != nil {
		return st, fmt.Errorf("backup: write: %w", err)
	}
	if err := exec("COMMIT"); err != nil {
		return st, fmt.Errorf("backup: commit: %w", err)
	}
	return st, nil
}

// afterLock is a test hook: called right after the LOCK, before the
// snapshot is taken.
var afterLock func()

// querier is what the listings need: a connection, inside or outside the
// hand-run transaction.
type querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// publicTables lists the ordinary tables of schema public (schema_migrations
// included), ordered by name.
func publicTables(ctx context.Context, q querier) ([]string, error) {
	rows, err := q.Query(ctx, `
		SELECT c.relname::text
		FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind = 'r'
		ORDER BY c.relname COLLATE "C"`)
	if err != nil {
		return nil, fmt.Errorf("backup: list tables: %w", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("backup: list tables: %w", err)
	}
	if len(names) == 0 {
		return nil, errors.New("backup: no tables in schema public")
	}
	return names, nil
}

// sameTables fails when a table was created or dropped between the listing
// before the transaction and the one inside it (the job retries).
func sameTables(locked []string, tables []table) error {
	inTx := []string{migrationsTable}
	for _, t := range tables {
		inTx = append(inTx, t.name)
	}
	slices.Sort(inTx)
	if !slices.Equal(locked, inTx) {
		return errors.New("backup: the set of tables changed while the backup started (a migration ran?); it is retried")
	}
	return nil
}

// otherSchemas fails when data lives outside schema public: the backup
// copies public only and must not leave anything out silently.
func otherSchemas(ctx context.Context, q querier) error {
	var name string
	err := q.QueryRow(ctx, `
		SELECT n.nspname::text || '.' || c.relname::text
		FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE c.relkind IN ('r', 'p', 'm', 'f')
		  AND n.nspname NOT IN ('public', 'pg_catalog', 'information_schema')
		  AND n.nspname NOT LIKE 'pg\_toast%'
		  AND n.nspname NOT LIKE 'pg\_temp%'
		ORDER BY 1 LIMIT 1`).Scan(&name)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil
	case err != nil:
		return fmt.Errorf("backup: list schemas: %w", err)
	}
	return fmt.Errorf("backup: %s is outside schema public: the backup does not copy it", name)
}

type table struct {
	name string
	cols []string
}

// listTables returns the ordinary tables of schema public (but
// schema_migrations), ordered by name, with their copyable columns. Any
// other data-bearing relation kind is an error: a future migration must not
// be left out of the backup silently.
func listTables(ctx context.Context, tx querier) ([]table, error) {
	rows, err := tx.Query(ctx, `
		SELECT c.oid, c.relname::text, c.relkind::text
		FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind IN ('r', 'p', 'm', 'f')
		ORDER BY c.relname COLLATE "C"`)
	if err != nil {
		return nil, fmt.Errorf("backup: list tables: %w", err)
	}
	type rel struct {
		oid  uint32
		name string
		kind string
	}
	var rels []rel
	for rows.Next() {
		var r rel
		if err := rows.Scan(&r.oid, &r.name, &r.kind); err != nil {
			rows.Close()
			return nil, fmt.Errorf("backup: list tables: %w", err)
		}
		rels = append(rels, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("backup: list tables: %w", err)
	}
	var out []table
	sawMigrations := false
	for _, r := range rels {
		if r.kind != "r" {
			return nil, fmt.Errorf("backup: public.%s is a relation of kind %q (partitioned table, materialized view or foreign table): "+
				"the backup does not support it yet", r.name, r.kind)
		}
		if r.name == migrationsTable {
			sawMigrations = true
			continue
		}
		cr, err := tx.Query(ctx, `
			SELECT attname::text FROM pg_catalog.pg_attribute
			WHERE attrelid = $1 AND attnum > 0 AND NOT attisdropped AND attgenerated = ''
			ORDER BY attnum`, r.oid)
		if err != nil {
			return nil, fmt.Errorf("backup: columns of %s: %w", r.name, err)
		}
		cols, err := pgx.CollectRows(cr, pgx.RowTo[string])
		if err != nil {
			return nil, fmt.Errorf("backup: columns of %s: %w", r.name, err)
		}
		out = append(out, table{name: r.name, cols: cols})
	}
	if !sawMigrations {
		return nil, errors.New("backup: public.schema_migrations is missing")
	}
	if len(out) == 0 {
		return nil, errors.New("backup: no tables in schema public")
	}
	return out, nil
}

// migrationVersions returns the applied migrations, sorted bytewise.
func migrationVersions(ctx context.Context, tx querier) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT version FROM public.schema_migrations ORDER BY version COLLATE "C"`)
	if err != nil {
		return nil, fmt.Errorf("backup: read schema_migrations: %w", err)
	}
	vs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("backup: read schema_migrations: %w", err)
	}
	if len(vs) == 0 {
		return nil, errors.New("backup: schema_migrations is empty")
	}
	for _, v := range vs {
		if !versionRe.MatchString(v) {
			return nil, fmt.Errorf("backup: unexpected migration version %q", v)
		}
	}
	return vs, nil
}

// listSequences returns the sequences of schema public (identity ones
// included), ordered by name.
func listSequences(ctx context.Context, tx querier) ([]string, error) {
	rows, err := tx.Query(ctx, `
		SELECT c.relname::text
		FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		WHERE n.nspname = 'public' AND c.relkind = 'S'
		ORDER BY c.relname COLLATE "C"`)
	if err != nil {
		return nil, fmt.Errorf("backup: list sequences: %w", err)
	}
	seqs, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return nil, fmt.Errorf("backup: list sequences: %w", err)
	}
	return seqs, nil
}

// header writes everything up to the first COPY block.
func header(w *bufio.Writer, meta Meta, versions []string, tables []table) {
	joined := strings.Join(versions, ",")
	version := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, meta.Version)
	fmt.Fprintf(w, "-- Roʻzgʻor data backup, format %d\n", FormatVersion)
	fmt.Fprintf(w, "-- taken at: %s\n", meta.TakenAt.UTC().Format(time.RFC3339))
	fmt.Fprintf(w, "-- app version: %s\n", version)
	fmt.Fprintf(w, "-- migrations: %s\n", joined)
	w.WriteString(`--
-- Data only: create the database and its schema first (run the same version
-- of the application against it once), then, as the database administrator:
--   psql -X -v ON_ERROR_STOP=1 -f FILE "postgres://ADMIN@HOST/DB"
-- The whole script is one transaction: it replaces the data of every table
-- or, on any error, changes nothing.

\set ON_ERROR_STOP on
SET client_encoding = 'UTF8';
SET standard_conforming_strings = on;
BEGIN;
-- Triggers and foreign-key checks are off while loading (the copy is
-- consistent as a whole); this needs a superuser.
SET LOCAL session_replication_role = replica;
SET LOCAL datestyle = 'ISO, YMD';
SET LOCAL intervalstyle = 'postgres';
SET LOCAL timezone = 'UTC';
`)
	fmt.Fprintf(w, `DO $rozgor$
DECLARE
  got text;
BEGIN
  SELECT string_agg(version, ',' ORDER BY version COLLATE "C") INTO got FROM public.schema_migrations;
  IF got IS DISTINCT FROM %[1]s THEN
    RAISE EXCEPTION 'schema mismatch: the backup needs migrations %%, this database has %%', %[1]s, coalesce(got, '(none)');
  END IF;
END
$rozgor$;
`, quoteLiteral(joined))
	names := make([]string, len(tables))
	for i, t := range tables {
		names[i] = "public." + quoteIdent(t.name)
	}
	fmt.Fprintf(w, "TRUNCATE TABLE %s;\n", strings.Join(names, ", "))
}

// quoteIdent quotes a SQL identifier.
func quoteIdent(s string) string { return pgx.Identifier{s}.Sanitize() }

// quoteLiteral quotes a SQL string literal (standard_conforming_strings on).
func quoteLiteral(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
