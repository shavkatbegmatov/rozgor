// Package store owns the PostgreSQL pool and the two transaction entry points.
//
//   - WithSystem: a plain transaction as the connection owner (RLS bypassed).
//     Only for auth, household creation, invitations and the scheduler.
//   - WithUser: a transaction that switches to the rozgor_app role and sets
//     app.user_id, so row-level security applies to every statement in fn.
//
// Tx.AsSystem is the one narrow exception inside a WithUser transaction (5-bosqich):
// a step that runs as the connection owner, after the user-path work was
// validated under RLS, for what the application role cannot address (the
// members and names of other households in a family circle). Its callers
// bound every query by explicit checks; see AsSystem for what they may do.
//
// The connection owner owns the tables (which is why RLS does not apply to
// it) but is not a superuser: Provision prepares it as a restricted role and
// production refuses to start as a superuser.
package store

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Store wraps the connection pool.
type Store struct {
	Pool *pgxpool.Pool
}

// Tx is what a transaction callback receives: generated queries plus the raw
// transaction for the rare statement that has no generated query.
type Tx struct {
	*db.Queries
	Raw pgx.Tx
	// user is true inside WithUser (the statements run as rozgor_app).
	user bool
	// system counts the AsSystem steps in progress (nesting depth).
	system int
}

// IsUser reports whether statements run under RLS right now: inside
// WithUser and not inside an AsSystem step.
func (t *Tx) IsUser() bool { return t.user && t.system == 0 }

// AsSystem runs fn as the connection owner (RLS bypassed) within the same
// database transaction and then switches back to rozgor_app. app.user_id
// stays set, so the RLS helper functions (app_circle_ids() and the like)
// still describe the caller and fn's queries bound themselves by them.
//
// The application role is restored whenever the transaction is still
// usable: after fn succeeds, after fn returns an error of its own (a Go
// error, or a database error it contained in a savepoint), and after a
// panic. When fn's error aborted the transaction, the restore cannot run
// (and need not: no further statement can run either) and fn's error is
// returned. A nested call runs fn as it is: only the outermost step
// switches roles, so an inner step never ends the outer one early. Inside
// WithSystem it simply runs fn.
//
// Inside fn a caller may only run its own narrowly scoped queries on tx,
// each bounded by an explicit check (an id validated under RLS earlier in
// the transaction, app_circle_ids() and the like). It must not call
// user-path service methods (they rely on RLS), keep tx for use after fn
// returns, or use tx from another goroutine.
func (t *Tx) AsSystem(ctx context.Context, fn func() error) (err error) {
	if !t.user || t.system > 0 {
		t.system++
		defer func() { t.system-- }()
		return fn()
	}
	if _, err := t.Raw.Exec(ctx, "SET LOCAL ROLE NONE"); err != nil {
		return fmt.Errorf("system step: %w", err)
	}
	t.system++
	defer func() {
		t.system--
		p := recover()
		_, rerr := t.Raw.Exec(context.WithoutCancel(ctx), "SET LOCAL ROLE rozgor_app")
		switch {
		case p != nil:
			panic(p)
		case err == nil && rerr != nil:
			err = fmt.Errorf("system step: back to rozgor_app: %w", rerr)
		}
	}()
	return fn()
}

// DSN builds a PostgreSQL URL from discrete settings.
func DSN(host string, port int, name, user, password, sslmode string) string {
	u := url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, password),
		Host:     net.JoinHostPort(host, strconv.Itoa(port)),
		Path:     "/" + name,
		RawQuery: url.Values{"sslmode": {sslmode}}.Encode(),
	}
	return u.String()
}

// Open creates the pool and verifies connectivity.
func Open(ctx context.Context, dsn string, maxConns int32) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse database config: %w", err)
	}
	if maxConns > 0 {
		cfg.MaxConns = maxConns
	}
	cfg.MinConns = 0
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = time.Minute
	cfg.ConnConfig.RuntimeParams["application_name"] = "rozgor-api"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping database: %w", err)
	}
	return &Store{Pool: pool}, nil
}

// Close closes the pool.
func (s *Store) Close() { s.Pool.Close() }

// WithSystem runs fn in a transaction as the connection owner.
func (s *Store) WithSystem(ctx context.Context, fn func(tx *Tx) error) error {
	return pgx.BeginFunc(ctx, s.Pool, func(t pgx.Tx) error {
		return fn(&Tx{Queries: db.New(t), Raw: t})
	})
}

// WithUser runs fn in a transaction under the rozgor_app role with
// app.user_id = userID, so RLS policies restrict every statement.
func (s *Store) WithUser(ctx context.Context, userID int64, fn func(tx *Tx) error) error {
	if userID <= 0 {
		return fmt.Errorf("store: WithUser requires a user id")
	}
	return pgx.BeginFunc(ctx, s.Pool, func(t pgx.Tx) error {
		if _, err := t.Exec(ctx, "SET LOCAL ROLE rozgor_app"); err != nil {
			return fmt.Errorf("set role: %w", err)
		}
		if _, err := t.Exec(ctx, "SELECT set_config('app.user_id', $1, true)", strconv.FormatInt(userID, 10)); err != nil {
			return fmt.Errorf("set app.user_id: %w", err)
		}
		return fn(&Tx{Queries: db.New(t), Raw: t, user: true})
	})
}
