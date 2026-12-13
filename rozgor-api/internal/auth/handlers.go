package auth

import (
	"errors"
	"log/slog"
	"net/http"
	"time"
	"unicode/utf8"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// UserJSON is the contract's User schema.
type UserJSON struct {
	ID                 int64   `json:"id"`
	FirstName          string  `json:"firstName"`
	LastName           *string `json:"lastName"`
	Username           *string `json:"username"`
	PhotoURL           *string `json:"photoUrl"`
	Locale             string  `json:"locale"`
	Timezone           string  `json:"timezone"`
	DefaultHouseholdID *int64  `json:"defaultHouseholdId"`
	// EveningReminderHour is the hour (0–23, in Timezone) of the evening
	// reminder; nil: off.
	EveningReminderHour *int16 `json:"eveningReminderHour"`
}

// NewUserJSON converts a database user.
func NewUserJSON(u db.User) UserJSON {
	return UserJSON{
		ID: u.ID, FirstName: u.FirstName, LastName: u.LastName, Username: u.Username,
		PhotoURL: u.PhotoUrl, Locale: u.Locale, Timezone: u.Timezone,
		DefaultHouseholdID: u.DefaultHouseholdID, EveningReminderHour: u.EveningReminderHour,
	}
}

// BotInfo is what the HTTP layer needs to know about the Telegram bot.
type BotInfo interface {
	// Username is the bot's @username without "@", or "" when unknown/disabled.
	Username() string
}

// Handlers serves /api/v1/auth/*.
type Handlers struct {
	Store      *store.Store
	Sessions   *Sessions
	LoginLinks *LoginLinks
	Cookies    Cookies
	BotToken   string // empty: Telegram login unavailable
	Bot        BotInfo
	DevLogin   bool
	Now        func() time.Time
}

// PollIntervalMs is the advised browser poll interval.
const PollIntervalMs = 2000

// Limits are the per-endpoint rate limiters (middlewares) of the auth routes.
type Limits struct {
	Telegram   func(http.Handler) http.Handler // Mini App sign-in: high, CGNAT-friendly
	CreateLink func(http.Handler) http.Handler // login-link creation: low
	Poll       func(http.Handler) http.Handler // login-link polling: every 2 s
	Other      func(http.Handler) http.Handler // dev login, logout
}

// Register mounts the auth routes; require wraps the authenticated ones.
func (h *Handlers) Register(mux *http.ServeMux, lim Limits, require func(http.Handler) http.Handler) {
	mux.Handle("POST /api/v1/auth/telegram", lim.Telegram(http.HandlerFunc(h.telegram)))
	mux.Handle("POST /api/v1/auth/login-links", lim.CreateLink(http.HandlerFunc(h.createLoginLink)))
	mux.Handle("POST /api/v1/auth/login-links/poll", lim.Poll(http.HandlerFunc(h.poll)))
	mux.Handle("POST /api/v1/auth/dev", lim.Other(http.HandlerFunc(h.dev)))
	mux.Handle("POST /api/v1/auth/logout", lim.Other(require(http.HandlerFunc(h.logout))))
}

func (h *Handlers) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

type authSessionJSON struct {
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expiresAt"`
	User      UserJSON  `json:"user"`
}

func (h *Handlers) telegram(w http.ResponseWriter, r *http.Request) {
	if h.BotToken == "" {
		httpx.WriteError(w, r, httpx.TelegramNotConfigured())
		return
	}
	var in struct {
		InitData string `json:"initData"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	switch {
	case in.InitData == "":
		httpx.WriteError(w, r, httpx.Validation(map[string]string{"initData": httpx.ReasonRequired}))
		return
	case len(in.InitData) > 4096:
		httpx.WriteError(w, r, httpx.Validation(map[string]string{"initData": httpx.ReasonTooLong}))
		return
	}
	tg, err := ValidateInitData(in.InitData, h.BotToken, h.now())
	if err != nil {
		slog.InfoContext(r.Context(), "initData rejected", "reason", err.Error(), "request_id", httpx.RequestID(r.Context()))
		httpx.WriteError(w, r, httpx.E(http.StatusUnauthorized, httpx.CodeInvalidInitData))
		return
	}
	var out authSessionJSON
	err = h.Store.WithSystem(r.Context(), func(tx *store.Tx) error {
		u, err := UpsertTelegramUser(r.Context(), tx, tg)
		if err != nil {
			return err
		}
		if u.BlockedAt != nil {
			return ErrBlocked
		}
		token, exp, err := h.Sessions.Create(r.Context(), tx, u.ID, KindMiniApp, r.UserAgent(), httpx.ClientIP(r))
		if err != nil {
			return err
		}
		out = authSessionJSON{Token: token, ExpiresAt: exp.UTC(), User: NewUserJSON(u)}
		return nil
	})
	if errors.Is(err, ErrBlocked) {
		httpx.WriteError(w, r, httpx.UserBlocked())
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) createLoginLink(w http.ResponseWriter, r *http.Request) {
	username := ""
	if h.Bot != nil {
		username = h.Bot.Username()
	}
	if h.BotToken == "" || username == "" {
		httpx.WriteError(w, r, httpx.TelegramNotConfigured())
		return
	}
	link, err := h.LoginLinks.Create(r.Context(), r.UserAgent(), httpx.ClientIP(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, struct {
		DeepLink       string    `json:"deepLink"`
		MatchCode      string    `json:"matchCode"`
		PollToken      string    `json:"pollToken"`
		ExpiresAt      time.Time `json:"expiresAt"`
		PollIntervalMs int       `json:"pollIntervalMs"`
	}{
		DeepLink:       "https://t.me/" + username + "?start=login_" + link.Code,
		MatchCode:      link.MatchCode,
		PollToken:      link.PollToken,
		ExpiresAt:      link.ExpiresAt.UTC(),
		PollIntervalMs: PollIntervalMs,
	})
}

func (h *Handlers) poll(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PollToken string `json:"pollToken"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	switch {
	case in.PollToken == "":
		httpx.WriteError(w, r, httpx.Validation(map[string]string{"pollToken": httpx.ReasonRequired}))
		return
	case len(in.PollToken) > 128:
		httpx.WriteError(w, r, httpx.Validation(map[string]string{"pollToken": httpx.ReasonTooLong}))
		return
	}
	res, err := h.LoginLinks.Poll(r.Context(), in.PollToken, r.UserAgent(), httpx.ClientIP(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := struct {
		Status string    `json:"status"`
		User   *UserJSON `json:"user,omitempty"`
	}{Status: res.Status}
	if res.Status == PollApproved {
		u := NewUserJSON(*res.User)
		out.User = &u
		h.Cookies.Set(w, res.Token, res.ExpiresAt)
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handlers) dev(w http.ResponseWriter, r *http.Request) {
	if !h.DevLogin {
		httpx.WriteError(w, r, httpx.NotFound())
		return
	}
	var in struct {
		TelegramID int64  `json:"telegramId"`
		FirstName  string `json:"firstName"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	fields := map[string]string{}
	if in.TelegramID < 1 {
		fields["telegramId"] = httpx.ReasonInvalid
	}
	switch n := utf8.RuneCountInString(in.FirstName); {
	case httpx.HasControl(in.FirstName):
		fields["firstName"] = httpx.ReasonInvalid
	case n == 0:
		fields["firstName"] = httpx.ReasonRequired
	case n > 64:
		fields["firstName"] = httpx.ReasonTooLong
	}
	if len(fields) > 0 {
		httpx.WriteError(w, r, httpx.Validation(fields))
		return
	}
	var (
		user  db.User
		token string
		exp   time.Time
	)
	err := h.Store.WithSystem(r.Context(), func(tx *store.Tx) error {
		u, err := UpsertTelegramUser(r.Context(), tx, TelegramUser{ID: in.TelegramID, FirstName: in.FirstName})
		if err != nil {
			return err
		}
		if u.BlockedAt != nil {
			return ErrBlocked
		}
		user = u
		token, exp, err = h.Sessions.Create(r.Context(), tx, u.ID, KindDev, r.UserAgent(), httpx.ClientIP(r))
		return err
	})
	if errors.Is(err, ErrBlocked) {
		httpx.WriteError(w, r, httpx.UserBlocked())
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.Cookies.Set(w, token, exp)
	httpx.WriteJSON(w, http.StatusOK, struct {
		User UserJSON `json:"user"`
	}{NewUserJSON(user)})
}

func (h *Handlers) logout(w http.ResponseWriter, r *http.Request) {
	p := PrincipalFrom(r.Context())
	if err := h.Sessions.Revoke(r.Context(), p.SessionID); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	h.Cookies.Clear(w)
	w.WriteHeader(http.StatusNoContent)
}
