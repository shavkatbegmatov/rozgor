package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"math/big"
	"net/netip"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

var (
	// ErrLoginNotPending means the login request is unknown, expired or already decided.
	ErrLoginNotPending = errors.New("login request is not pending")
	// ErrMatchMismatch means the user picked a number other than the one the
	// browser shows; the request has been rejected (there is no second attempt).
	ErrMatchMismatch = errors.New("login match code mismatch")
)

// NewMatchCode returns a uniformly random two-digit number, 10–99.
func NewMatchCode() string {
	n, err := rand.Int(rand.Reader, big.NewInt(90))
	if err != nil {
		panic(err) // crypto/rand does not fail on supported platforms
	}
	return strconv.FormatInt(n.Int64()+10, 10)
}

// ValidMatchCode reports whether s has the shape of a match code.
func ValidMatchCode(s string) bool {
	return len(s) == 2 && s[0] >= '1' && s[0] <= '9' && s[1] >= '0' && s[1] <= '9'
}

// MatchPick is the number-matching rule: the pick approves only if it equals
// the code the browser displays.
func MatchPick(matchCode, pick string) bool {
	return ValidMatchCode(pick) && subtle.ConstantTimeCompare([]byte(matchCode), []byte(pick)) == 1
}

// Login poll statuses (LoginPollResult.status).
const (
	PollPending  = "pending"
	PollApproved = "approved"
	PollRejected = "rejected"
	PollExpired  = "expired"
)

// LoginLinkTTL is how long a browser login request lives.
const LoginLinkTTL = 5 * time.Minute

// LoginLinks implements "log in from the browser via the bot".
//
// The browser gets a pollToken, a deep link carrying a separate code, and a
// two-digit matchCode it displays. In the bot the user must pick that number
// out of three; a wrong pick rejects the request. The browser's poll consumes
// an approval atomically and receives a session. Only sha256 of code and
// pollToken is stored; matchCode is not a secret and is stored as is.
type LoginLinks struct {
	store    *store.Store
	sessions *Sessions
	now      func() time.Time
}

// NewLoginLinks creates the service.
func NewLoginLinks(s *store.Store, sessions *Sessions) *LoginLinks {
	return &LoginLinks{store: s, sessions: sessions, now: time.Now}
}

// CreatedLink is the outcome of Create.
type CreatedLink struct {
	Code      string
	PollToken string
	MatchCode string
	ExpiresAt time.Time
}

// Create registers a new pending login request for the requesting browser.
func (l *LoginLinks) Create(ctx context.Context, userAgent string, ip netip.Addr) (CreatedLink, error) {
	out := CreatedLink{Code: randomToken(18), PollToken: randomToken(32), MatchCode: NewMatchCode()}
	err := l.store.WithSystem(ctx, func(tx *store.Tx) error {
		row, err := tx.CreateLoginRequest(ctx, db.CreateLoginRequestParams{
			CodeHash:  HashToken(out.Code),
			PollHash:  HashToken(out.PollToken),
			MatchCode: out.MatchCode,
			UserAgent: optString(truncate(userAgent, 512)),
			Ip:        optAddr(ip),
			ExpiresAt: l.now().Add(LoginLinkTTL),
		})
		if err != nil {
			return err
		}
		out.ExpiresAt = row.ExpiresAt
		return nil
	})
	return out, err
}

// PendingRequest describes a request awaiting the user's decision in the bot.
type PendingRequest struct {
	UserAgent string
	IP        netip.Addr
	MatchCode string
	ExpiresAt time.Time
}

// Pending looks up a pending, unexpired request by its code.
func (l *LoginLinks) Pending(ctx context.Context, code string) (PendingRequest, error) {
	var out PendingRequest
	if !plausibleCode(code) {
		return out, ErrLoginNotPending
	}
	err := l.store.WithSystem(ctx, func(tx *store.Tx) error {
		row, err := tx.GetPendingLoginRequest(ctx, HashToken(code))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrLoginNotPending
		}
		if err != nil {
			return err
		}
		out.ExpiresAt = row.ExpiresAt
		out.MatchCode = row.MatchCode
		if row.UserAgent != nil {
			out.UserAgent = *row.UserAgent
		}
		if row.Ip != nil {
			out.IP = *row.Ip
		}
		return nil
	})
	return out, err
}

// Approve applies the user's number pick. The right number approves the
// request for the given Telegram user (upserting them); a wrong number rejects
// it and returns ErrMatchMismatch. Blocked users cannot approve.
func (l *LoginLinks) Approve(ctx context.Context, code, pick string, tg TelegramUser) (db.User, error) {
	var user db.User
	if !plausibleCode(code) {
		return user, ErrLoginNotPending
	}
	mismatch := false
	err := l.store.WithSystem(ctx, func(tx *store.Tx) error {
		row, err := tx.LockPendingLoginRequest(ctx, HashToken(code))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrLoginNotPending
		}
		if err != nil {
			return err
		}
		if !MatchPick(row.MatchCode, pick) {
			// Commit the rejection: one wrong pick ends the request.
			mismatch = true
			_, err := tx.DecideLoginRequest(ctx, db.DecideLoginRequestParams{
				Status: "rejected", CodeHash: HashToken(code),
			})
			return err
		}
		u, err := UpsertTelegramUser(ctx, tx, tg)
		if err != nil {
			return err
		}
		if u.BlockedAt != nil {
			return ErrBlocked
		}
		_, err = tx.DecideLoginRequest(ctx, db.DecideLoginRequestParams{
			Status: "approved", UserID: &u.ID, CodeHash: HashToken(code),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrLoginNotPending
		}
		user = u
		return err
	})
	if err == nil && mismatch {
		return db.User{}, ErrMatchMismatch
	}
	return user, err
}

// Reject marks a pending request rejected.
func (l *LoginLinks) Reject(ctx context.Context, code string) error {
	if !plausibleCode(code) {
		return ErrLoginNotPending
	}
	return l.store.WithSystem(ctx, func(tx *store.Tx) error {
		_, err := tx.DecideLoginRequest(ctx, db.DecideLoginRequestParams{
			Status: "rejected", CodeHash: HashToken(code),
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrLoginNotPending
		}
		return err
	})
}

// PollResult is the outcome of Poll. Token is set only when Status is approved.
type PollResult struct {
	Status    string
	User      *db.User
	Token     string
	ExpiresAt time.Time
}

// Poll reports the state of a request. An approved request is consumed
// atomically and turned into a browser session exactly once; every later
// poll (and any unknown token) reports expired.
func (l *LoginLinks) Poll(ctx context.Context, pollToken, userAgent string, ip netip.Addr) (PollResult, error) {
	res := PollResult{Status: PollExpired}
	if pollToken == "" || len(pollToken) > 128 {
		return res, nil
	}
	hash := HashToken(pollToken)
	err := l.store.WithSystem(ctx, func(tx *store.Tx) error {
		row, err := tx.ConsumeApprovedLoginRequest(ctx, hash)
		switch {
		case err == nil:
			if row.UserID == nil {
				return errors.New("approved login request without user")
			}
			u, err := tx.GetUser(ctx, *row.UserID)
			if err != nil {
				return err
			}
			if u.BlockedAt != nil {
				res.Status = PollRejected
				return nil
			}
			token, exp, err := l.sessions.Create(ctx, tx, u.ID, KindBrowser, userAgent, ip)
			if err != nil {
				return err
			}
			res = PollResult{Status: PollApproved, User: &u, Token: token, ExpiresAt: exp}
			return nil
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}

		st, err := tx.GetLoginRequestByPoll(ctx, hash)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if !st.ExpiresAt.After(l.now()) {
			return nil
		}
		switch st.Status {
		case "pending":
			res.Status = PollPending
		case "rejected":
			res.Status = PollRejected
		}
		return nil
	})
	return res, err
}

// UpsertTelegramUser creates or refreshes a user from a Telegram identity.
// A new user starts in the language of their Telegram app (Russian or
// Uzbek); later the language is only what the user chooses (settings, /til).
func UpsertTelegramUser(ctx context.Context, tx *store.Tx, tg TelegramUser) (db.User, error) {
	clean := func(s string, n int) string { return truncate(httpx.StripControl(s), n) }
	first := clean(tg.FirstName, 256)
	if first == "" {
		first = clean(tg.Username, 64)
	}
	_, err := tx.GetUserIDByTelegramID(ctx, tg.ID)
	isNew := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !isNew {
		return db.User{}, err
	}
	u, err := tx.UpsertTelegramUser(ctx, db.UpsertTelegramUserParams{
		TelegramID: tg.ID,
		FirstName:  first,
		LastName:   optString(clean(tg.LastName, 256)),
		Username:   optString(clean(tg.Username, 64)),
		PhotoUrl:   optString(clean(tg.PhotoURL, 1024)),
	})
	if locale := i18n.FromTelegram(tg.LanguageCode); err == nil && isNew && locale != u.Locale {
		u, err = tx.UpdateMyPreferences(ctx, db.UpdateMyPreferencesParams{Locale: &locale, ID: u.ID})
	}
	return u, err
}

// plausibleCode rejects obviously malformed codes before touching the database.
func plausibleCode(code string) bool {
	if code == "" || len(code) > 64 {
		return false
	}
	for _, c := range code {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}
