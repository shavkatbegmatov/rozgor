// Command tg-bridge is a personal, read-only Telegram MTProto listener that
// forwards incoming messages from selected bank bots (such as @HUMOcardbot)
// to Roʻzgʻor's POST /api/v1/ingest/bank endpoint. Roʻzgʻor never writes to the
// ledger automatically: it pushes an interactive draft to the user's bot chat.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	var (
		envFile       = flag.String("env", ".env", "path to optional .env file")
		backfillDays  = flag.Int("backfill-days", -1, "override TG_BACKFILL_DAYS (0..90)")
		backfillLimit = flag.Int("backfill-limit", -1, "override TG_BACKFILL_LIMIT (1..500)")
		once          = flag.Bool("once", false, "run history sync / catch-up once and exit")
		dryRun        = flag.Bool("dry-run", false, "inspect matched messages without calling Roʻzgʻor")
	)
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))

	if *envFile != "" {
		if err := loadDotEnv(*envFile); err != nil {
			log.Error("failed to read env file", "path", *envFile, "error", err)
			os.Exit(1)
		}
	}

	cfg, err := loadConfig(os.Getenv, func(c *Config) {
		if *backfillDays >= 0 {
			c.BackfillDays = *backfillDays
		}
		if *backfillLimit > 0 {
			c.BackfillLimit = *backfillLimit
		}
		if *once {
			c.Once = true
		}
		if *dryRun {
			c.DryRun = true
		}
	})
	if err != nil {
		log.Error("invalid configuration", "error", err)
		os.Exit(1)
	}

	st, err := loadState(cfg.StateFile)
	if err != nil {
		log.Error("failed to load state file", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var ingest *IngestClient
	if !cfg.DryRun {
		ingest = newIngestClient(cfg.RozgorURL, cfg.IngestToken, nil)
	}
	b := newBridge(cfg, st, ingest, log)
	if err := b.Run(ctx); err != nil && !errors.Is(err, context.Canceled) {
		log.Error("bridge stopped with error", "error", err)
		os.Exit(1)
	}
	log.Info("bridge stopped cleanly")
}
