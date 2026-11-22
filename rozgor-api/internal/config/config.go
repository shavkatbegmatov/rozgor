// Package config reads the process configuration from environment variables.
// Names and defaults follow the table in CLAUDE.md.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/receiptfetch"
)

// Telegram modes.
const (
	TelegramWebhook = "webhook"
	TelegramPolling = "polling"
	TelegramOff     = "off"
)

// Config is the full runtime configuration.
type Config struct {
	AppEnv        string
	HTTPAddr      string
	PublicBaseURL string

	DBHost     string
	DBPort     int
	DBName     string
	DBUser     string
	DBPassword string
	DBSSLMode  string
	DBMaxConns int32

	// DBAdminUser and DBAdminPassword are the PostgreSQL administrator
	// (superuser). When the password is set, the server connects as the
	// administrator once at startup to prepare DBUser as a restricted role
	// (store.Provision) and then works only as DBUser. Empty: DBUser must
	// already be prepared (local development, or production after a start
	// with it: store.CheckProvisioned; the prod compose passes it only from
	// DB_PROVISION_PASSWORD, DEPLOY.md "Baza rollari").
	DBAdminUser     string
	DBAdminPassword string

	TelegramBotToken      string
	TelegramMode          string
	TelegramWebhookSecret string

	AuthDevLogin      bool
	SessionTTL        time.Duration
	TrustProxyHeaders bool
	LogLevel          slog.Level

	// RatesURL is the Central Bank's exchange-rate JSON; empty disables the
	// daily fetch (GET /api/v1/rates then serves what is stored).
	RatesURL string

	// ReceiptFetchURL is the tax system's endpoint that answers a fiscal
	// receipt's content (total and lines) when a user asks for it while
	// recording a receipt; empty disables it (the user types the amount).
	// Only https; see internal/receiptfetch.
	ReceiptFetchURL string

	// BackupChatID is the Telegram user id of the instance operator, who
	// receives the nightly encrypted backup of the whole database in a
	// private chat; BackupPassphrase encrypts it. Both empty: no backup.
	BackupChatID     int64
	BackupPassphrase Secret
}

// Secret is a configuration value that must never be printed: fmt and slog
// show it as "***" (also inside a printed Config). Value returns it.
type Secret string

// Value returns the secret itself.
func (s Secret) Value() string { return string(s) }

func (s Secret) String() string {
	if s == "" {
		return ""
	}
	return "***"
}

// GoString keeps %#v from printing the value.
func (s Secret) GoString() string { return `"` + s.String() + `"` }

// MarshalText keeps encoding/json (slog's JSON handler) from printing the value.
func (s Secret) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// LogValue keeps slog from printing the value.
func (s Secret) LogValue() slog.Value { return slog.StringValue(s.String()) }

// MinBackupPassphrase is the shortest BACKUP_PASSPHRASE accepted.
const MinBackupPassphrase = 20

// BackupEnabled reports whether the nightly backup is configured.
func (c Config) BackupEnabled() bool { return c.BackupChatID != 0 && c.BackupPassphrase != "" }

// Production reports whether APP_ENV=production.
func (c Config) Production() bool { return c.AppEnv == "production" }

// DevLoginEnabled is true only in development with AUTH_DEV_LOGIN=true.
func (c Config) DevLoginEnabled() bool { return c.AppEnv == "development" && c.AuthDevLogin }

// BotEnabled reports whether a bot token is configured and the mode is not off.
func (c Config) BotEnabled() bool {
	return c.TelegramBotToken != "" && c.TelegramMode != TelegramOff
}

var webhookSecretRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)

// Load reads the environment. getenv is os.Getenv in production; tests pass a map lookup.
func Load(getenv func(string) string) (Config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	str := func(key, def string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return def
	}
	var errs []error
	integer := func(key string, def int) int {
		v := str(key, "")
		if v == "" {
			return def
		}
		n, err := strconv.Atoi(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: not an integer", key))
			return def
		}
		return n
	}
	boolean := func(key string, def bool) bool {
		v := str(key, "")
		if v == "" {
			return def
		}
		b, err := strconv.ParseBool(v)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: not a boolean", key))
			return def
		}
		return b
	}

	c := Config{
		AppEnv:                str("APP_ENV", "development"),
		HTTPAddr:              str("HTTP_ADDR", ":8080"),
		PublicBaseURL:         strings.TrimRight(str("PUBLIC_BASE_URL", "http://localhost:5173"), "/"),
		DBHost:                str("DB_HOST", "127.0.0.1"),
		DBPort:                integer("DB_PORT", 5439),
		DBName:                str("DB_NAME", "rozgor"),
		DBUser:                str("DB_USERNAME", "rozgor"),
		DBPassword:            getenv("DB_PASSWORD"),
		DBSSLMode:             str("DB_SSLMODE", "disable"),
		DBMaxConns:            int32(integer("DB_MAX_CONNS", 5)),
		DBAdminUser:           str("DB_ADMIN_USERNAME", "postgres"),
		DBAdminPassword:       getenv("DB_ADMIN_PASSWORD"),
		TelegramBotToken:      str("TELEGRAM_BOT_TOKEN", ""),
		TelegramWebhookSecret: str("TELEGRAM_WEBHOOK_SECRET", ""),
		AuthDevLogin:          boolean("AUTH_DEV_LOGIN", false),
		SessionTTL:            time.Duration(integer("SESSION_TTL_HOURS", 720)) * time.Hour,
		TrustProxyHeaders:     boolean("TRUST_PROXY_HEADERS", false),
		RatesURL:              str("RATES_URL", ""),
		ReceiptFetchURL:       str("RECEIPT_FETCH_URL", ""),
	}

	// Convenience for `go run ./cmd/server` against docker-compose.dev.yml.
	if c.DBPassword == "" && c.AppEnv == "development" {
		c.DBPassword = "rozgor-dev"
	}

	switch c.AppEnv {
	case "development", "production":
	default:
		errs = append(errs, fmt.Errorf("APP_ENV must be development or production, got %q", c.AppEnv))
	}

	defMode := TelegramPolling
	if c.Production() {
		defMode = TelegramWebhook
	}
	c.TelegramMode = strings.ToLower(str("TELEGRAM_MODE", defMode))
	switch c.TelegramMode {
	case TelegramWebhook, TelegramPolling, TelegramOff:
	default:
		errs = append(errs, fmt.Errorf("TELEGRAM_MODE must be webhook, polling or off, got %q", c.TelegramMode))
	}
	if c.TelegramBotToken != "" && c.TelegramMode == TelegramWebhook {
		if !webhookSecretRe.MatchString(c.TelegramWebhookSecret) {
			errs = append(errs, errors.New("TELEGRAM_WEBHOOK_SECRET is required in webhook mode (1-256 chars of A-Z a-z 0-9 _ -)"))
		}
		if !strings.HasPrefix(c.PublicBaseURL, "https://") {
			errs = append(errs, errors.New("PUBLIC_BASE_URL must be https in webhook mode"))
		}
	}

	if u, err := url.Parse(c.PublicBaseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, fmt.Errorf("PUBLIC_BASE_URL must be an absolute http(s) URL, got %q", c.PublicBaseURL))
	}
	if c.RatesURL != "" {
		if u, err := url.Parse(c.RatesURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			errs = append(errs, fmt.Errorf("RATES_URL must be an absolute http(s) URL, got %q", c.RatesURL))
		}
	}
	if c.ReceiptFetchURL != "" {
		if _, err := receiptfetch.CheckURL(c.ReceiptFetchURL); err != nil {
			errs = append(errs, err)
		}
	}
	errs = append(errs, c.loadBackup(getenv)...)
	if _, _, err := net.SplitHostPort(c.HTTPAddr); err != nil {
		errs = append(errs, fmt.Errorf("HTTP_ADDR: %v", err))
	}
	if c.DBAdminPassword != "" && c.DBAdminUser == c.DBUser {
		errs = append(errs, errors.New("DB_USERNAME must differ from DB_ADMIN_USERNAME: the server does not run as the administrator"))
	}
	if c.DBMaxConns < 1 {
		errs = append(errs, errors.New("DB_MAX_CONNS must be >= 1"))
	}
	if c.SessionTTL < time.Hour {
		errs = append(errs, errors.New("SESSION_TTL_HOURS must be >= 1"))
	}
	if err := c.LogLevel.UnmarshalText([]byte(str("LOG_LEVEL", "info"))); err != nil {
		errs = append(errs, fmt.Errorf("LOG_LEVEL: %v", err))
	}
	return c, errors.Join(errs...)
}

// loadBackup reads BACKUP_CHAT_ID and BACKUP_PASSPHRASE: both or neither.
// Error messages never contain the passphrase.
func (c *Config) loadBackup(getenv func(string) string) []error {
	chat := strings.TrimSpace(getenv("BACKUP_CHAT_ID"))
	pass := getenv("BACKUP_PASSPHRASE")
	if chat == "" && pass == "" {
		return nil
	}
	if chat == "" || pass == "" {
		return []error{errors.New("BACKUP_CHAT_ID and BACKUP_PASSPHRASE must be set together (or both left empty to disable the backup)")}
	}
	var errs []error
	id, err := strconv.ParseInt(chat, 10, 64)
	if err != nil || id <= 0 {
		// A group's id is negative: the file holds every household's data and
		// goes to one person's private chat only.
		errs = append(errs, errors.New("BACKUP_CHAT_ID must be a positive Telegram user id (a private chat, never a group)"))
	}
	if !backupPassphraseOK(pass) {
		errs = append(errs, fmt.Errorf("BACKUP_PASSPHRASE must be at least %d characters of printable ASCII without \"$\" "+
			"(Compose/Coolify would substitute it) and without spaces at the ends", MinBackupPassphrase))
	}
	if len(errs) == 0 {
		c.BackupChatID, c.BackupPassphrase = id, Secret(pass)
	}
	return errs
}

func backupPassphraseOK(s string) bool {
	if len(s) < MinBackupPassphrase || s[0] == ' ' || s[len(s)-1] == ' ' {
		return false
	}
	for i := range len(s) {
		// $ is refused: Compose and Coolify interpolate it, so the value the
		// app gets would silently differ from the one in the password manager.
		if s[i] < 0x20 || s[i] > 0x7e || s[i] == '$' {
			return false
		}
	}
	return true
}

// PublicOrigin returns scheme://host[:port] of PUBLIC_BASE_URL.
func (c Config) PublicOrigin() string {
	u, err := url.Parse(c.PublicBaseURL)
	if err != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// HealthcheckURL is the loopback URL used by `server -healthcheck`.
func (c Config) HealthcheckURL() string {
	_, port, err := net.SplitHostPort(c.HTTPAddr)
	if err != nil || port == "" {
		port = "8080"
	}
	return "http://" + net.JoinHostPort("127.0.0.1", port) + "/healthz"
}
