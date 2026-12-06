package auth

import (
	"context"
	"errors"
	"io/fs"
	"net/netip"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/migrations"
)

func TestMain(m *testing.M) { os.Exit(testdb.Run(m, "auth")) }

var tgSeq atomic.Int64

func newUser(t *testing.T, st *store.Store) db.User {
	t.Helper()
	var u db.User
	err := st.WithSystem(context.Background(), func(tx *store.Tx) error {
		var err error
		u, err = UpsertTelegramUser(context.Background(), tx, TelegramUser{ID: 7_000_000 + tgSeq.Add(1), FirstName: "Test"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// A new user (after 0014: the test database has every migration) starts in
// their Telegram app's language; later logins never
// change it (the choice is the user's: settings, /til).
func TestNewUserLanguage(t *testing.T) {
	st := testdb.Store(t)
	upsert := func(tg TelegramUser) db.User {
		t.Helper()
		var u db.User
		if err := st.WithSystem(context.Background(), func(tx *store.Tx) error {
			var err error
			u, err = UpsertTelegramUser(context.Background(), tx, tg)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return u
	}
	ru := TelegramUser{ID: 7_000_000 + tgSeq.Add(1), FirstName: "Ivan", LanguageCode: "ru"}
	if u := upsert(ru); u.Locale != "ru" {
		t.Fatalf("new ru user: %q", u.Locale)
	}
	for code, want := range map[string]string{"uz": "uz", "en": "uz", "": "uz"} {
		if u := upsert(TelegramUser{ID: 7_000_000 + tgSeq.Add(1), FirstName: "A", LanguageCode: code}); u.Locale != want {
			t.Fatalf("new %q user: %q", code, u.Locale)
		}
	}
	// The user chose Uzbek Cyrillic; logging in again from a Russian Telegram keeps it.
	if _, err := st.Pool.Exec(context.Background(), "UPDATE users SET locale = 'uz-Cyrl' WHERE telegram_id = $1", ru.ID); err != nil {
		t.Fatal(err)
	}
	if u := upsert(ru); u.Locale != "uz-Cyrl" {
		t.Fatalf("returning user: %q", u.Locale)
	}
}

// 0014: languages saved before they had any effect are reset to uz on
// deploy; nobody's language changes unless they choose again. Run in a
// transaction that is rolled back, so other tests' users are untouched.
func TestLocaleResetMigration(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	body, err := fs.ReadFile(migrations.FS, "0014_locale_reset.sql")
	if err != nil {
		t.Fatal(err)
	}
	var applied bool
	if err := st.Pool.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = '0014_locale_reset.sql')").Scan(&applied); err != nil || !applied {
		t.Fatalf("0014 not applied: %v", err)
	}
	tx, err := st.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	ids := map[string]int64{}
	for _, l := range []string{"uz", "uz-Cyrl", "ru"} {
		var id int64
		if err := tx.QueryRow(ctx, "INSERT INTO users (telegram_id, first_name, locale) VALUES ($1, 'L', $2) RETURNING id",
			7_000_000+tgSeq.Add(1), l).Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids[l] = id
	}
	if _, err := tx.Exec(ctx, string(body)); err != nil {
		t.Fatal(err)
	}
	for l, id := range ids {
		var got string
		if err := tx.QueryRow(ctx, "SELECT locale FROM users WHERE id = $1", id).Scan(&got); err != nil || got != "uz" {
			t.Fatalf("%s user after 0014: %q %v", l, got, err)
		}
	}
}

func createSession(t *testing.T, st *store.Store, s *Sessions, userID int64) string {
	t.Helper()
	var token string
	err := st.WithSystem(context.Background(), func(tx *store.Tx) error {
		var err error
		token, _, err = s.Create(context.Background(), tx, userID, KindDev, "test-agent", netip.MustParseAddr("127.0.0.1"))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return token
}

// newSessions and newLoginLinks run the services on the database's clock
// (testdb.Clock): expiry and the sliding TTL compare their time with rows the
// database stamped, which the calendar check (Go's clock moved) must not break.
func newSessions(t *testing.T, st *store.Store, ttl time.Duration) *Sessions {
	t.Helper()
	s := NewSessions(st, ttl)
	s.now = testdb.Clock(t, st)
	return s
}

func newLoginLinks(t *testing.T, st *store.Store) *LoginLinks {
	t.Helper()
	l := NewLoginLinks(st, newSessions(t, st, time.Hour))
	l.now = testdb.Clock(t, st)
	return l
}

func TestSessionLifecycle(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	s := newSessions(t, st, 24*time.Hour)
	u := newUser(t, st)
	token := createSession(t, st, s, u.ID)

	// Only the hash is stored.
	var n int
	if err := st.Pool.QueryRow(ctx, "SELECT count(*) FROM sessions WHERE token_hash = $1 AND user_id = $2", HashToken(token), u.ID).Scan(&n); err != nil || n != 1 {
		t.Fatalf("session row by hash: n=%d err=%v", n, err)
	}

	p, err := s.Authenticate(ctx, token)
	if err != nil {
		t.Fatalf("authenticate: %v", err)
	}
	if p.User.ID != u.ID || p.Touched {
		t.Fatalf("principal: %+v", p)
	}
	if _, err := s.Authenticate(ctx, token+"x"); !errors.Is(err, ErrNoSession) {
		t.Fatalf("wrong token: %v", err)
	}

	if err := s.Revoke(ctx, p.SessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, token); !errors.Is(err, ErrNoSession) {
		t.Fatalf("after logout: want ErrNoSession, got %v", err)
	}
}

func TestSessionExpiryAndSliding(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	s := newSessions(t, st, 24*time.Hour)
	u := newUser(t, st)
	token := createSession(t, st, s, u.ID)

	// Last seen long ago: the next request extends the session (sliding TTL).
	if _, err := st.Pool.Exec(ctx, "UPDATE sessions SET last_seen_at = now() - interval '1 hour', expires_at = now() + interval '1 hour' WHERE token_hash = $1", HashToken(token)); err != nil {
		t.Fatal(err)
	}
	p, err := s.Authenticate(ctx, token)
	if err != nil || !p.Touched || p.ExpiresAt.Sub(s.now()) < 23*time.Hour {
		t.Fatalf("sliding: p=%+v err=%v", p, err)
	}
	// Seen just now: no further write.
	if p, err = s.Authenticate(ctx, token); err != nil || p.Touched {
		t.Fatalf("second request must not touch: p=%+v err=%v", p, err)
	}

	if _, err := st.Pool.Exec(ctx, "UPDATE sessions SET expires_at = now() - interval '1 second' WHERE token_hash = $1", HashToken(token)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, token); !errors.Is(err, ErrNoSession) {
		t.Fatalf("expired: want ErrNoSession, got %v", err)
	}
}

func TestSessionBlockedUser(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	s := newSessions(t, st, time.Hour)
	u := newUser(t, st)
	token := createSession(t, st, s, u.ID)
	if _, err := st.Pool.Exec(ctx, "UPDATE users SET blocked_at = now() WHERE id = $1", u.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(ctx, token); !errors.Is(err, ErrBlocked) {
		t.Fatalf("want ErrBlocked, got %v", err)
	}
}

func tgUser() TelegramUser {
	return TelegramUser{ID: 8_000_000 + tgSeq.Add(1), FirstName: "Bot", Username: "approver"}
}

func TestLoginLinkApprove(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	l := newLoginLinks(t, st)
	ip := netip.MustParseAddr("10.0.0.1")

	link, err := l.Create(ctx, "Mozilla/5.0 (Windows NT 10.0) Chrome/130.0", ip)
	if err != nil {
		t.Fatal(err)
	}
	if res, _ := l.Poll(ctx, link.PollToken, "", ip); res.Status != PollPending {
		t.Fatalf("before approval: %s", res.Status)
	}
	p, err := l.Pending(ctx, link.Code)
	if err != nil || p.UserAgent == "" {
		t.Fatalf("pending: %+v %v", p, err)
	}
	if _, err := l.Pending(ctx, link.PollToken); !errors.Is(err, ErrLoginNotPending) {
		t.Fatalf("poll token must not work as code: %v", err)
	}

	tg := tgUser()
	u, err := l.Approve(ctx, link.Code, link.MatchCode, tg)
	if err != nil || u.TelegramID != tg.ID {
		t.Fatalf("approve: %+v %v", u, err)
	}
	if _, err := l.Approve(ctx, link.Code, link.MatchCode, tg); !errors.Is(err, ErrLoginNotPending) {
		t.Fatalf("second approve: %v", err)
	}

	res, err := l.Poll(ctx, link.PollToken, "ua", ip)
	if err != nil || res.Status != PollApproved || res.Token == "" || res.User == nil || res.User.ID != u.ID {
		t.Fatalf("first poll: %+v %v", res, err)
	}
	if _, err := newSessions(t, st, time.Hour).Authenticate(ctx, res.Token); err != nil {
		t.Fatalf("issued session must work: %v", err)
	}
	for range 2 {
		if res, err := l.Poll(ctx, link.PollToken, "ua", ip); err != nil || res.Status != PollExpired || res.Token != "" {
			t.Fatalf("later poll: %+v %v", res, err)
		}
	}
	if res, _ := l.Poll(ctx, "unknown-token", "ua", ip); res.Status != PollExpired {
		t.Fatalf("unknown token: %s", res.Status)
	}
}

func TestLoginLinkReject(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	l := newLoginLinks(t, st)
	link, err := l.Create(ctx, "", netip.Addr{})
	if err != nil {
		t.Fatal(err)
	}
	if err := l.Reject(ctx, link.Code); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Approve(ctx, link.Code, link.MatchCode, tgUser()); !errors.Is(err, ErrLoginNotPending) {
		t.Fatalf("approve after reject: %v", err)
	}
	if res, _ := l.Poll(ctx, link.PollToken, "", netip.Addr{}); res.Status != PollRejected || res.Token != "" {
		t.Fatalf("poll after reject: %+v", res)
	}
}

func TestLoginLinkExpiry(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	l := newLoginLinks(t, st)

	// Pending request that expired: cannot be decided, polls as expired.
	link, _ := l.Create(ctx, "", netip.Addr{})
	if _, err := st.Pool.Exec(ctx, "UPDATE login_requests SET expires_at = now() - interval '1 second' WHERE poll_hash = $1", HashToken(link.PollToken)); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Approve(ctx, link.Code, link.MatchCode, tgUser()); !errors.Is(err, ErrLoginNotPending) {
		t.Fatalf("approve expired: %v", err)
	}
	if res, _ := l.Poll(ctx, link.PollToken, "", netip.Addr{}); res.Status != PollExpired {
		t.Fatalf("poll expired: %s", res.Status)
	}

	// Approved, then expired before the browser polled: no session.
	link2, _ := l.Create(ctx, "", netip.Addr{})
	if _, err := l.Approve(ctx, link2.Code, link2.MatchCode, tgUser()); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Pool.Exec(ctx, "UPDATE login_requests SET expires_at = now() - interval '1 second' WHERE poll_hash = $1", HashToken(link2.PollToken)); err != nil {
		t.Fatal(err)
	}
	if res, _ := l.Poll(ctx, link2.PollToken, "", netip.Addr{}); res.Status != PollExpired || res.Token != "" {
		t.Fatalf("approved-but-expired poll: %+v", res)
	}
}

func TestLoginLinkConcurrentPolls(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	l := newLoginLinks(t, st)
	for round := range 5 {
		link, _ := l.Create(ctx, "", netip.Addr{})
		u, err := l.Approve(ctx, link.Code, link.MatchCode, tgUser())
		if err != nil {
			t.Fatal(err)
		}
		const n = 6
		var (
			wg       sync.WaitGroup
			approved atomic.Int32
			start    = make(chan struct{})
		)
		for range n {
			wg.Go(func() {
				<-start
				res, err := l.Poll(ctx, link.PollToken, "", netip.Addr{})
				if err != nil {
					t.Error(err)
					return
				}
				if res.Status == PollApproved {
					approved.Add(1)
				}
			})
		}
		close(start)
		wg.Wait()
		var sessions int
		if err := st.Pool.QueryRow(ctx, "SELECT count(*) FROM sessions WHERE user_id = $1", u.ID).Scan(&sessions); err != nil {
			t.Fatal(err)
		}
		if approved.Load() != 1 || sessions != 1 {
			t.Fatalf("round %d: approved=%d sessions=%d, want 1/1", round, approved.Load(), sessions)
		}
	}
}

func TestBlockedUserCannotApprove(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	l := newLoginLinks(t, st)
	tg := tgUser()
	link, _ := l.Create(ctx, "", netip.Addr{})
	if _, err := st.Pool.Exec(ctx, "INSERT INTO users (telegram_id, first_name, blocked_at) VALUES ($1, 'B', now())", tg.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Approve(ctx, link.Code, link.MatchCode, tg); !errors.Is(err, ErrBlocked) {
		t.Fatalf("want ErrBlocked, got %v", err)
	}
}

func TestLoginLinkWrongNumberRejects(t *testing.T) {
	st := testdb.Store(t)
	ctx := context.Background()
	l := newLoginLinks(t, st)
	link, err := l.Create(ctx, "", netip.Addr{})
	if err != nil {
		t.Fatal(err)
	}
	if !ValidMatchCode(link.MatchCode) {
		t.Fatalf("match code %q", link.MatchCode)
	}
	p, err := l.Pending(ctx, link.Code)
	if err != nil || p.MatchCode != link.MatchCode {
		t.Fatalf("pending match code: %+v %v", p, err)
	}
	wrong := "10"
	if link.MatchCode == wrong {
		wrong = "11"
	}
	if _, err := l.Approve(ctx, link.Code, wrong, tgUser()); !errors.Is(err, ErrMatchMismatch) {
		t.Fatalf("wrong pick: want ErrMatchMismatch, got %v", err)
	}
	// No second attempt: the request is rejected for good.
	if _, err := l.Approve(ctx, link.Code, link.MatchCode, tgUser()); !errors.Is(err, ErrLoginNotPending) {
		t.Fatalf("right pick after wrong pick: %v", err)
	}
	if res, _ := l.Poll(ctx, link.PollToken, "", netip.Addr{}); res.Status != PollRejected || res.Token != "" {
		t.Fatalf("poll after wrong pick: %+v", res)
	}
	// Garbage picks are mismatches too.
	link2, _ := l.Create(ctx, "", netip.Addr{})
	if _, err := l.Approve(ctx, link2.Code, "", tgUser()); !errors.Is(err, ErrMatchMismatch) {
		t.Fatalf("empty pick: %v", err)
	}
}

func TestMatchCode(t *testing.T) {
	seen := map[string]bool{}
	for range 2000 {
		c := NewMatchCode()
		if !ValidMatchCode(c) {
			t.Fatalf("invalid match code %q", c)
		}
		seen[c] = true
	}
	if !seen["10"] || !seen["99"] || len(seen) < 85 {
		t.Fatalf("match codes not spread over 10–99: %d distinct", len(seen))
	}
	for _, bad := range []string{"", "0", "09", "100", "ab", "1a"} {
		if ValidMatchCode(bad) || MatchPick(bad, bad) {
			t.Fatalf("%q accepted", bad)
		}
	}
	if !MatchPick("42", "42") || MatchPick("42", "24") {
		t.Fatal("MatchPick")
	}
}
