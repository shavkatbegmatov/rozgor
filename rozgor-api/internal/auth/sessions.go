package auth

import (
	"context"
	"errors"
	"net/netip"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Session kinds (sessions.kind).
const (
	KindMiniApp = "miniapp"
	KindBrowser = "browser"
	KindDev     = "dev"
)

var (
	// ErrNoSession means the token is unknown, expired or revoked.
	ErrNoSession = errors.New("no active session")
	// ErrBlocked means the user is blocked.
	ErrBlocked = errors.New("user blocked")
)

// touchInterval bounds how often an active session is written back (sliding TTL).
const touchInterval = 10 * time.Minute

// Principal is the authenticated caller.
type Principal struct {
	SessionID int64
	User      db.User
	ExpiresAt time.Time
	Touched   bool // expiry was extended by this request
}

// Sessions issues and verifies opaque session tokens. Only sha256(token) is stored.
type Sessions struct {
	store *store.Store
	ttl   time.Duration
	now   func() time.Time
}

// NewSessions creates the session service with a sliding ttl.
func NewSessions(s *store.Store, ttl time.Duration) *Sessions {
	return &Sessions{store: s, ttl: ttl, now: time.Now}
}

// TTL returns the configured sliding lifetime.
func (s *Sessions) TTL() time.Duration { return s.ttl }

// Create issues a new session inside an existing system transaction.
func (s *Sessions) Create(ctx context.Context, tx *store.Tx, userID int64, kind, userAgent string, ip netip.Addr) (string, time.Time, error) {
	token := randomToken(32)
	row, err := tx.CreateSession(ctx, db.CreateSessionParams{
		UserID:    userID,
		TokenHash: HashToken(token),
		Kind:      kind,
		UserAgent: optString(truncate(userAgent, 512)),
		Ip:        optAddr(ip),
		ExpiresAt: s.now().Add(s.ttl),
	})
	if err != nil {
		return "", time.Time{}, err
	}
	return token, row.ExpiresAt, nil
}

// Authenticate resolves a token to its principal, extending the session at
// most once per touchInterval.
func (s *Sessions) Authenticate(ctx context.Context, token string) (*Principal, error) {
	if token == "" || len(token) > 128 {
		return nil, ErrNoSession
	}
	var p *Principal
	err := s.store.WithSystem(ctx, func(tx *store.Tx) error {
		row, err := tx.GetActiveSession(ctx, HashToken(token))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoSession
		}
		if err != nil {
			return err
		}
		if row.User.BlockedAt != nil {
			return ErrBlocked
		}
		p = &Principal{SessionID: row.SessionID, User: row.User, ExpiresAt: row.SessionExpiresAt}
		now := s.now()
		if now.Sub(row.SessionLastSeenAt) >= touchInterval {
			p.ExpiresAt = now.Add(s.ttl)
			p.Touched = true
			if err := tx.TouchSession(ctx, db.TouchSessionParams{ID: row.SessionID, ExpiresAt: p.ExpiresAt}); err != nil {
				return err
			}
			return tx.TouchUserLastSeen(ctx, row.User.ID)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return p, nil
}

// Revoke ends a session.
func (s *Sessions) Revoke(ctx context.Context, sessionID int64) error {
	return s.store.WithSystem(ctx, func(tx *store.Tx) error {
		return tx.RevokeSession(ctx, sessionID)
	})
}

func optString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func optAddr(a netip.Addr) *netip.Addr {
	if !a.IsValid() {
		return nil
	}
	return &a
}

// truncate cuts s to at most n bytes without splitting a UTF-8 sequence.
func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && s[n]&0xC0 == 0x80 {
		n--
	}
	return s[:n]
}
