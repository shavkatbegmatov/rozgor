package main

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds runtime settings for the personal Telegram-to-Roʻzgʻor bridge.
// Never log APIHash or IngestToken.
type Config struct {
	APIID         int
	APIHash       string
	Phone         string
	SessionFile   string
	StateFile     string
	SourceBots    []string // lowercase usernames without leading "@"
	RozgorURL     string
	IngestToken   string
	BackfillDays  int
	BackfillLimit int
	Delay         time.Duration
	Once          bool
	DryRun        bool
}

// loadDotEnv reads KEY=VALUE pairs from path into the process environment
// without overwriting variables that are already set. Missing file is ignored.
func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()

	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k == "" {
			continue
		}
		if len(v) >= 2 && ((v[0] == '"' && v[len(v)-1] == '"') || (v[0] == '\'' && v[len(v)-1] == '\'')) {
			v = v[1 : len(v)-1]
		}
		if _, exists := os.LookupEnv(k); !exists {
			_ = os.Setenv(k, v)
		}
	}
	return sc.Err()
}

func loadConfig(getenv func(string) string, overrides func(*Config)) (Config, error) {
	cfg := Config{
		APIHash:       strings.TrimSpace(getenv("TG_API_HASH")),
		Phone:         strings.TrimSpace(getenv("TG_PHONE")),
		SessionFile:   defaultStr(getenv("TG_SESSION_FILE"), ".tg-session.json"),
		StateFile:     defaultStr(getenv("TG_STATE_FILE"), ".tg-state.json"),
		SourceBots:    parseBotList(defaultStr(getenv("TG_SOURCE_BOTS"), "HUMOcardbot")),
		RozgorURL:     strings.TrimRight(defaultStr(getenv("ROZGOR_BASE_URL"), "http://localhost:8085"), "/"),
		IngestToken:   strings.TrimSpace(getenv("ROZGOR_INGEST_TOKEN")),
		BackfillLimit: 100,
		Delay:         500 * time.Millisecond,
	}
	if s := strings.TrimSpace(getenv("TG_API_ID")); s != "" {
		id, err := strconv.Atoi(s)
		if err != nil || id <= 0 {
			return cfg, errors.New("TG_API_ID must be a positive integer (from https://my.telegram.org)")
		}
		cfg.APIID = id
	}
	if s := strings.TrimSpace(getenv("TG_BACKFILL_DAYS")); s != "" {
		d, err := strconv.Atoi(s)
		if err != nil || d < 0 || d > 90 {
			return cfg, errors.New("TG_BACKFILL_DAYS must be between 0 and 90")
		}
		cfg.BackfillDays = d
	}
	if s := strings.TrimSpace(getenv("TG_BACKFILL_LIMIT")); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > 500 {
			return cfg, errors.New("TG_BACKFILL_LIMIT must be between 1 and 500")
		}
		cfg.BackfillLimit = n
	}
	if s := strings.TrimSpace(getenv("TG_SEND_DELAY_MS")); s != "" {
		ms, err := strconv.Atoi(s)
		if err != nil || ms < 0 || ms > 30_000 {
			return cfg, errors.New("TG_SEND_DELAY_MS must be between 0 and 30000")
		}
		cfg.Delay = time.Duration(ms) * time.Millisecond
	}
	if overrides != nil {
		overrides(&cfg)
	}
	if err := cfg.validate(); err != nil {
		return cfg, err
	}
	return cfg, nil
}

func (c Config) validate() error {
	if c.APIID <= 0 {
		return errors.New("TG_API_ID is required (get it at https://my.telegram.org)")
	}
	if c.APIHash == "" {
		return errors.New("TG_API_HASH is required (get it at https://my.telegram.org)")
	}
	if len(c.SourceBots) == 0 {
		return errors.New("TG_SOURCE_BOTS must list at least one bot username (e.g. HUMOcardbot)")
	}
	if !c.DryRun {
		if c.RozgorURL == "" || (!strings.HasPrefix(c.RozgorURL, "http://") && !strings.HasPrefix(c.RozgorURL, "https://")) {
			return fmt.Errorf("ROZGOR_BASE_URL must start with http:// or https://")
		}
		if c.IngestToken == "" {
			return errors.New("ROZGOR_INGEST_TOKEN is required (create one at Roʻzgʻor → Sozlamalar → Avto-yuborish)")
		}
	}
	if c.BackfillDays < 0 || c.BackfillDays > 90 {
		return errors.New("backfill days must be between 0 and 90")
	}
	if c.BackfillLimit < 1 || c.BackfillLimit > 500 {
		return errors.New("backfill limit must be between 1 and 500")
	}
	return nil
}

func defaultStr(v, fallback string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return fallback
	}
	return v
}

func parseBotList(raw string) []string {
	seen := map[string]bool{}
	var out []string
	for _, part := range strings.Split(raw, ",") {
		name := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(part), "@"))
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, name)
	}
	return out
}
