package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
)

// CookieName is the browser session cookie.
const CookieName = "rozgor_session"

type ctxKey struct{}

// PrincipalFrom returns the authenticated caller or nil.
func PrincipalFrom(ctx context.Context) *Principal {
	p, _ := ctx.Value(ctxKey{}).(*Principal)
	return p
}

// WithPrincipal stores p in ctx (used by Require; exported for tests).
func WithPrincipal(ctx context.Context, p *Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// Cookies writes and clears the session cookie.
type Cookies struct {
	Secure bool
}

// Set writes the session cookie, expiring with the session.
func (c Cookies) Set(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   c.Secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// Clear removes the session cookie.
func (c Cookies) Clear(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   c.Secure,
		SameSite: http.SameSiteLaxMode,
	})
}

// credentials extracts the session token. Bearer wins over the cookie.
// A malformed Authorization header is an error, not a fallback to the cookie.
func credentials(r *http.Request) (token string, viaCookie bool, ok bool) {
	if h := r.Header.Get("Authorization"); h != "" {
		scheme, tok, found := strings.Cut(h, " ")
		if !found || !strings.EqualFold(scheme, "Bearer") || strings.TrimSpace(tok) == "" {
			return "", false, false
		}
		return strings.TrimSpace(tok), false, true
	}
	if c, err := r.Cookie(CookieName); err == nil && c.Value != "" {
		return c.Value, true, true
	}
	return "", false, false
}

func hasBearer(r *http.Request) bool {
	scheme, _, _ := strings.Cut(r.Header.Get("Authorization"), " ")
	return strings.EqualFold(scheme, "Bearer")
}

// CSRF applies net/http.CrossOriginProtection to unsafe requests that are not
// Bearer-authenticated (cookie sessions and the cookie-issuing login endpoints).
// Bearer requests cannot be forged cross-site and are exempt.
func CSRF(cop *http.CrossOriginProtection) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !hasBearer(r) {
				if err := cop.Check(r); err != nil {
					httpx.WriteError(w, r, httpx.Forbidden())
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Require rejects unauthenticated requests with 401 and blocked users with
// 403 user_blocked; otherwise the Principal is available via PrincipalFrom.
func Require(s *Sessions, cookies Cookies) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, viaCookie, ok := credentials(r)
			if !ok {
				httpx.WriteError(w, r, httpx.Unauthorized())
				return
			}
			p, err := s.Authenticate(r.Context(), token)
			switch {
			case errors.Is(err, ErrNoSession):
				if viaCookie {
					cookies.Clear(w)
				}
				httpx.WriteError(w, r, httpx.Unauthorized())
				return
			case errors.Is(err, ErrBlocked):
				httpx.WriteError(w, r, httpx.UserBlocked())
				return
			case err != nil:
				httpx.WriteError(w, r, err)
				return
			}
			if viaCookie && p.Touched {
				cookies.Set(w, token, p.ExpiresAt)
			}
			next.ServeHTTP(w, r.WithContext(WithPrincipal(r.Context(), p)))
		})
	}
}
