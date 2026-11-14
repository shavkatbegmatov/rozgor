// Package store owns the PostgreSQL pool and the two transaction entry points.
//
//   - WithSystem: a plain transaction as the connection owner (RLS bypassed).
//     Only for auth, household creation, invitations and the scheduler.
//   - WithUser: a transaction that switches to the rozgor_app role and sets
//     app.user_id, so row-level security applies to every statement in fn.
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
		return fn(&Tx{Queries: db.New(t), Raw: t})
	})
}
