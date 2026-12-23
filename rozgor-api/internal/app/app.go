// Package app wires the HTTP surface together; cmd/server and the end-to-end
// tests build the same handler through it.
package app

import (
	"context"
	"io/fs"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/backup"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/bot"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/circle"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/config"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/gift"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/household"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/pocket"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/rates"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/shopping"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/statementrule"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

// Deps are the collaborators of the HTTP layer.
type Deps struct {
	Config  config.Config
	Store   *store.Store
	Log     *slog.Logger
	Version string
	Bot     auth.BotInfo // may be a nil interface or a nil *bot.Bot
	Webhook http.Handler // POST /tg/webhook; nil → 404
	WebUI   fs.FS        // built SPA
	// Notifier delivers the notification outbox; nil: notify.Disabled (rows wait).
	Notifier notify.Notifier
	// Services are created by New when nil (tests may inject their own).
	Sessions   *auth.Sessions
	LoginLinks *auth.LoginLinks
	// Backup sends the nightly database backup; nil when not configured.
	Backup *backup.Job
	// Receipts fetches a receipt's content on the user's request
	// (receiptfetch.Fetcher, shared with the bot); nil: off.
	Receipts ledger.ReceiptSource
	// DraftDeliverer pushes parsed bank notifications received via
	// POST /api/v1/ingest/bank to the user's Telegram bot chat; nil: off.
	DraftDeliverer ledger.DraftDeliverer
}

// App is the assembled HTTP application.
type App struct {
	Handler    http.Handler
	Sessions   *auth.Sessions
	LoginLinks *auth.LoginLinks
	Limiters   Limiters
	Notifier   notify.Notifier
	// Rates fetches the exchange rates daily; nil when RATES_URL is empty.
	Rates *rates.Job
	// Backup sends the nightly database backup; nil when not configured.
	Backup *backup.Job
}

// Limiters are the per-client rate limiters of /api/v1/auth/* and /api/v1/ingest/*.
type Limiters struct {
	Telegram   *httpx.RateLimiter // Mini App sign-in: many users may share one CGNAT address
	CreateLink *httpx.RateLimiter // login-link creation: each creates a DB row
	Poll       *httpx.RateLimiter // poll every 2 s for up to 5 min
	Other      *httpx.RateLimiter // dev login, logout
	Ingest     *httpx.RateLimiter // phone notification ingest (MacroDroid / Shortcuts)
}

// NewLimiters returns the production limits.
func NewLimiters() Limiters {
	return Limiters{
		Telegram:   httpx.NewRateLimiter(120, 40),
		CreateLink: httpx.NewRateLimiter(10, 5),
		Poll:       httpx.NewRateLimiter(60, 20),
		Other:      httpx.NewRateLimiter(20, 10),
		Ingest:     httpx.NewRateLimiter(60, 20),
	}
}

func (l Limiters) all() []*httpx.RateLimiter {
	return []*httpx.RateLimiter{l.Telegram, l.CreateLink, l.Poll, l.Other, l.Ingest}
}

type nobot struct{}

func (nobot) Username() string { return "" }

// New builds the application handler.
func New(d Deps) *App {
	cfg := d.Config
	if d.Sessions == nil {
		d.Sessions = auth.NewSessions(d.Store, cfg.SessionTTL)
	}
	if d.LoginLinks == nil {
		d.LoginLinks = auth.NewLoginLinks(d.Store, d.Sessions)
	}
	botInfo := d.Bot
	if botInfo == nil {
		botInfo = nobot{}
	}
	cookies := auth.Cookies{Secure: cfg.Production()}
	signedIn, guard := auth.Require(d.Sessions, cookies), foreignIs404(d.Store)
	require := func(h http.Handler) http.Handler { return signedIn(guard(h)) }

	lim := NewLimiters()

	api := http.NewServeMux()
	api.HandleFunc("GET /api/v1/config", func(w http.ResponseWriter, r *http.Request) {
		var username *string
		if u := botInfo.Username(); u != "" {
			username = &u
		}
		httpx.WriteJSON(w, http.StatusOK, struct {
			Version     string  `json:"version"`
			BotUsername *string `json:"botUsername"`
			DevLogin    bool    `json:"devLogin"`
		}{d.Version, username, cfg.DevLoginEnabled()})
	})
	(&auth.Handlers{
		Store: d.Store, Sessions: d.Sessions, LoginLinks: d.LoginLinks, Cookies: cookies,
		BotToken: cfg.TelegramBotToken, Bot: botInfo, DevLogin: cfg.DevLoginEnabled(),
	}).Register(api, auth.Limits{
		Telegram:   lim.Telegram.Middleware,
		CreateLink: lim.CreateLink.Middleware,
		Poll:       lim.Poll.Middleware,
		Other:      lim.Other.Middleware,
	}, require)
	(&household.Handlers{Service: &household.Service{Store: d.Store}, Bot: botInfo}).Register(api, require)
	ledgerH := &ledger.Handlers{Service: &ledger.Service{Store: d.Store, Receipts: d.Receipts}, Deliverer: d.DraftDeliverer}
	ledgerH.Register(api, require)
	ledgerH.RegisterIngest(api, lim.Ingest.Middleware)
	(&utility.Handlers{Service: &utility.Service{
		Store: d.Store, BotEnabled: func() bool { return botInfo.Username() != "" },
	}}).Register(api, require)
	(&planning.Handlers{
		Service: &planning.Service{Store: d.Store}, BotEnabled: func() bool { return botInfo.Username() != "" },
	}).Register(api, require)
	(&rates.Handlers{Service: &rates.Service{Store: d.Store}}).Register(api, require)
	(&circle.Handlers{Service: &circle.Service{Store: d.Store}, Bot: botInfo}).Register(api, require)
	(&gift.Handlers{Service: &gift.Service{Store: d.Store}}).Register(api, require)
	(&pocket.Handlers{Service: &pocket.Service{Store: d.Store, Ledger: &ledger.Service{Store: d.Store}}}).Register(api, require)
	(&statementrule.Handlers{Service: &statementrule.Service{Store: d.Store}}).Register(api, require)
	(&shopping.Handlers{Service: &shopping.Service{Store: d.Store}}).Register(api, require)

	cop := http.NewCrossOriginProtection()
	if origin := cfg.PublicOrigin(); origin != "" {
		if err := cop.AddTrustedOrigin(origin); err != nil {
			d.Log.Warn("PUBLIC_BASE_URL is not a valid trusted origin", "error", err)
		}
	}
	apiHandler := httpx.Chain(httpx.JSONFallback(api), httpx.NoStore, auth.CSRF(cop))

	tg := http.NewServeMux()
	webhook := d.Webhook
	if webhook == nil {
		webhook = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			httpx.WriteError(w, r, httpx.NotFound())
		})
	}
	tg.Handle("POST /tg/webhook", webhook)

	root := http.NewServeMux()
	root.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		w.Header().Set("Cache-Control", "no-store")
		if err := d.Store.Pool.Ping(ctx); err != nil {
			httpx.WriteError(w, r, &httpx.Error{
				Status: http.StatusServiceUnavailable, Code: httpx.CodeInternal,
				Message: httpx.Message("database_unavailable"), Err: err,
			})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, struct {
			Status  string `json:"status"`
			Version string `json:"version"`
		}{"ok", d.Version})
	})
	root.Handle("/api/", apiHandler)
	root.Handle("/tg/", httpx.JSONFallback(tg))
	root.Handle("/", webuiHandler(d.WebUI))

	h := httpx.Chain(httpx.JSONFallback(root),
		httpx.RequestIDs,
		httpx.ClientIPs(cfg.TrustProxyHeaders),
		httpx.AccessLog(d.Log),
		httpx.Recover(d.Log),
		httpx.SecurityHeaders(cfg.Production()),
		httpx.BodyLimit,
	)
	return &App{
		Handler: h, Sessions: d.Sessions, LoginLinks: d.LoginLinks, Limiters: lim, Notifier: d.Notifier,
		Rates: rates.NewJob(cfg.RatesURL, d.Store, d.Log), Backup: d.Backup,
	}
}

// RunBackground runs the periodic jobs (housekeeping, rate-limiter cleanup,
// reminders and notification delivery, the daily exchange-rate fetch, the
// nightly database backup) and returns only after all of them
// have stopped, so the caller may close the pool afterwards.
func (a *App) RunBackground(ctx context.Context, s *store.Store, log *slog.Logger) {
	var wg sync.WaitGroup
	for _, l := range a.Limiters.all() {
		wg.Go(func() { l.RunCleanup(ctx, 5*time.Minute) })
	}
	sched := &notify.Scheduler{Store: s, Notifier: a.Notifier, Log: log}
	wg.Go(func() { sched.Run(ctx, time.Minute) })
	// Secret expenses open on their household-local date (ledger.RevealSecrets).
	wg.Go(func() { ledger.RunSecretReveal(ctx, s, log, time.Minute) })
	if a.Rates != nil {
		wg.Go(func() { a.Rates.Run(ctx, rates.DefaultInterval) })
	}
	if a.Backup != nil {
		wg.Go(func() { a.Backup.Run(ctx, backup.DefaultInterval) })
	}
	RunHousekeeping(ctx, s, log, time.Hour)
	wg.Wait()
}

// Housekeep deletes sessions expired or revoked more than 7 days ago and
// expired login requests.
func Housekeep(ctx context.Context, s *store.Store) (sessions, logins int64, err error) {
	err = s.WithSystem(ctx, func(tx *store.Tx) error {
		var err error
		if sessions, err = tx.DeleteStaleSessions(ctx); err != nil {
			return err
		}
		logins, err = tx.DeleteExpiredLoginRequests(ctx)
		return err
	})
	return
}

// RunHousekeeping runs Housekeep now and then every interval until ctx is
// done; with it, the done shopping items past their window (shopping.Purge)
// and the bot's expired drafts (bot.PurgeDrafts) go.
func RunHousekeeping(ctx context.Context, s *store.Store, log *slog.Logger, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		sessions, logins, err := Housekeep(ctx, s)
		switch {
		case err != nil && ctx.Err() == nil:
			log.Error("housekeeping failed", "error", err)
		case sessions+logins > 0:
			log.Info("housekeeping", "sessions_deleted", sessions, "login_requests_deleted", logins)
		}
		items, err := shopping.Purge(ctx, s, time.Now())
		switch {
		case err != nil && ctx.Err() == nil:
			log.Error("shopping list purge failed", "error", err)
		case items > 0:
			log.Info("shopping list purged", "items_deleted", items)
		}
		drafts, err := bot.PurgeDrafts(ctx, s, time.Now())
		switch {
		case err != nil && ctx.Err() == nil:
			log.Error("bot drafts purge failed", "error", err)
		case drafts > 0:
			log.Info("bot drafts purged", "drafts_deleted", drafts)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
