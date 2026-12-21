// Command server runs the Roʻzgʻor API, the Telegram bot and the embedded SPA
// in one process.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata" // IANA zones for timezone validation on distroless

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/app"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/auth"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/backup"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/bot"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/circle"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/config"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/gift"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/household"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/pocket"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/rates"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/receiptfetch"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/shopping"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/migrations"
)

// version is set at build time: -ldflags "-X main.version=...".
var version = "dev"

func main() {
	healthcheck := flag.Bool("healthcheck", false, "GET /healthz on the local port and exit 0 (healthy) or 1")
	flag.Parse()

	cfg, err := config.Load(os.Getenv)
	if *healthcheck {
		os.Exit(runHealthcheck(cfg.HealthcheckURL()))
	}
	log := newLogger(cfg)
	slog.SetDefault(log)
	if err != nil {
		log.Error("invalid configuration", "error", err)
		os.Exit(1)
	}
	if err := run(cfg, log); err != nil {
		log.Error("server stopped", "error", err)
		os.Exit(1)
	}
}

func newLogger(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.Production() {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}

func runHealthcheck(url string) int {
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(os.Stderr, "healthcheck: status", resp.StatusCode)
		return 1
	}
	return 0
}

func run(cfg config.Config, log *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	startCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// With an administrator configured, prepare DB_USERNAME as a restricted
	// role first. The administrator connection is closed again right away;
	// everything below runs as DB_USERNAME.
	if cfg.DBAdminPassword != "" {
		adminDSN := store.DSN(cfg.DBHost, cfg.DBPort, cfg.DBName, cfg.DBAdminUser, cfg.DBAdminPassword, cfg.DBSSLMode)
		changed, err := store.ProvisionAs(startCtx, adminDSN, cfg.DBUser, cfg.DBPassword)
		if err != nil {
			return fmt.Errorf("database role: %w", err)
		}
		log.Info("database role ready", "role", cfg.DBUser, "changed", changed)
	}

	dsn := store.DSN(cfg.DBHost, cfg.DBPort, cfg.DBName, cfg.DBUser, cfg.DBPassword, cfg.DBSSLMode)
	st, err := store.Open(startCtx, dsn, cfg.DBMaxConns)
	if err != nil {
		var pgErr *pgconn.PgError
		if cfg.DBAdminPassword == "" && errors.As(err, &pgErr) && pgErr.Code == "28P01" { // invalid_password
			return fmt.Errorf("%w (a new DB_PASSWORD is applied by a start with the administrator password: "+
				"DB_ADMIN_PASSWORD, on Coolify DB_PROVISION_PASSWORD, see DEPLOY.md)", err)
		}
		return err
	}
	defer st.Close()

	// A superuser is not subject to any permission check and can run programs
	// on the database host, so production refuses to work as one.
	if super, err := st.Superuser(startCtx); err != nil {
		return fmt.Errorf("check database role: %w", err)
	} else if super {
		if cfg.Production() {
			return fmt.Errorf("database role %q is a superuser: production runs as a restricted role "+
				"(set DB_ADMIN_PASSWORD and a DB_USERNAME other than the administrator, see DEPLOY.md)", cfg.DBUser)
		}
		log.Warn("database role is a superuser (fine for local development only)", "role", cfg.DBUser)
	}
	// Without the administrator nothing prepares the role: an earlier start
	// with DB_ADMIN_PASSWORD must have done it (first deploy, DB_PASSWORD
	// change). The password then stays out of the running server's environment.
	if cfg.DBAdminPassword == "" {
		if err := st.CheckProvisioned(startCtx); err != nil {
			return fmt.Errorf("%w (start once with the administrator password: DB_ADMIN_PASSWORD, "+
				"on Coolify DB_PROVISION_PASSWORD, see DEPLOY.md)", err)
		}
	}

	applied, err := store.Migrate(startCtx, st.Pool, migrations.FS)
	if err != nil {
		return fmt.Errorf("migrate: %w", err)
	}
	log.Info("migrations", "applied", applied)

	sessions := auth.NewSessions(st, cfg.SessionTTL)
	links := auth.NewLoginLinks(st, sessions)
	utilities := &utility.Service{Store: st}
	// One fetcher for the API and the bot: the per-user limit is shared.
	fetcher, err := receiptfetch.New(cfg.ReceiptFetchURL, receiptfetch.Options{Log: log})
	if err != nil {
		return err
	}
	var receipts ledger.ReceiptSource // a nil *Fetcher must stay a nil interface
	if fetcher != nil {
		receipts = fetcher
		log.Info("receipt fetch enabled", "host", fetcher.Host())
	} else {
		log.Info("receipt fetch disabled (RECEIPT_FETCH_URL is empty)")
	}
	ledgerSvc := &ledger.Service{Store: st, Receipts: receipts}
	tg, err := bot.New(bot.Config{
		Token: cfg.TelegramBotToken, Mode: cfg.TelegramMode,
		WebhookSecret: cfg.TelegramWebhookSecret, PublicBaseURL: cfg.PublicBaseURL,
	}, bot.Services{
		Logins: links, Invites: &household.Service{Store: st},
		Ledger: ledgerSvc, Data: &bot.DBData{Store: st},
		Utilities: utilities,
		Planning:  &planning.Service{Store: st}, Chats: &bot.DBChats{Store: st}, Rates: &rates.Service{Store: st},
		Circles: &circle.Service{Store: st}, Gifts: &gift.Service{Store: st},
		Pocket:   &pocket.Service{Store: st, Ledger: ledgerSvc},
		Shopping: &shopping.Service{Store: st, Ledger: ledgerSvc},
	}, log)
	if err != nil {
		return fmt.Errorf("telegram bot: %w", err)
	}
	utilities.BotEnabled = func() bool { return tg.Username() != "" }

	deps := app.Deps{
		Config: cfg, Store: st, Log: log, Version: version,
		Sessions: sessions, LoginLinks: links,
		// Without the bot the outbox fills (reminders, confirmations) and waits.
		Notifier: notify.Disabled{},
		Receipts: receipts,
	}
	if tg != nil {
		deps.Bot = tg
		deps.Webhook = tg.WebhookHandler()
		deps.Notifier = tg // enabled once the bot has resolved its identity
		deps.DraftDeliverer = tg
	} else {
		log.Info("telegram bot disabled")
	}
	switch {
	case !cfg.BackupEnabled():
		log.Info("database backup disabled (BACKUP_CHAT_ID and BACKUP_PASSPHRASE are empty)")
	case tg == nil:
		log.Error("database backup configured but the telegram bot is disabled: no backup will be sent")
	default:
		deps.Backup = backup.NewJob(st, tg, cfg.BackupChatID, cfg.BackupPassphrase.Value(), version, log)
		log.Info("database backup enabled", "chat_id", cfg.BackupChatID)
	}
	a := app.New(deps)

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           a.Handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    32 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
		// No BaseContext: request contexts must survive the shutdown signal.
	}
	ln, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return err
	}

	// Background jobs and the bot get their own contexts, cancelled in order
	// during shutdown rather than by the signal itself.
	bgCtx, bgStop := context.WithCancel(context.Background())
	defer bgStop()
	bgDone := make(chan struct{})
	go func() {
		defer close(bgDone)
		a.RunBackground(bgCtx, st, log)
	}()
	botCtx, botStop := context.WithCancel(context.Background())
	defer botStop()
	botDone := make(chan struct{})
	go func() {
		defer close(botDone)
		if tg != nil {
			tg.Run(botCtx)
		}
	}()

	log.Info("http server listening", "addr", ln.Addr().String(), "version", version, "env", cfg.AppEnv)
	serveErr := app.Serve(ctx, srv, ln, httpGrace) // returns once HTTP has fully stopped
	log.Info("shutting down")

	// 1. Stop polling, then wait (bounded) for bot update handlers still running.
	botStop()
	drainCtx, drainCancel := context.WithTimeout(context.Background(), botDrainTimeout)
	defer drainCancel()
	select {
	case <-botDone:
	case <-drainCtx.Done():
	}
	if !tg.Drain(drainCtx) {
		log.Warn("telegram handlers still running after drain timeout")
	}
	// 2. Stop background jobs and wait for them.
	bgStop()
	select {
	case <-bgDone:
	case <-time.After(5 * time.Second):
		log.Warn("background jobs did not stop in time")
	}
	// 3. The pool is closed by the deferred st.Close().
	return serveErr
}

const (
	httpGrace       = 15 * time.Second
	botDrainTimeout = 10 * time.Second
)
