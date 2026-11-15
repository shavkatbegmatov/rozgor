package rates

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// Job defaults.
const (
	// DefaultFetchAfter: the daily fetch happens this long after midnight in
	// Asia/Tashkent (the bank publishes a day's rates the evening before).
	DefaultFetchAfter = 30 * time.Minute
	// DefaultInterval is how often Run checks whether a fetch is due.
	DefaultInterval = time.Minute
	maxBackoff      = time.Hour
)

// MaxChangeFactor bounds a new rate against the previous stored one for the
// same currency: it must lie within [previous / MaxChangeFactor, previous ×
// MaxChangeFactor]. Twice is beyond any real day's move (the 2017 soʻm
// devaluation was ×1.9) and catches a misplaced decimal point or a hostile
// figure.
const MaxChangeFactor = 2

// Plausible reports whether next is within MaxChangeFactor of prev.
func Plausible(prev, next Decimal) bool {
	p, n := int64(prev), int64(next)
	if p <= 0 {
		return true
	}
	// Both are at most MaxScaled (10¹¹): the products fit in int64.
	return n <= p*MaxChangeFactor && n*MaxChangeFactor >= p
}

// BaseCurrencies are always fetched; so is every currency an account uses.
var BaseCurrencies = []string{"USD", "EUR", "RUB"}

// Job fetches the rates once a day (and at startup when today's are
// missing), retrying with backoff on failure. It keeps its state in memory;
// run one Job per process.
type Job struct {
	Store      *store.Store
	Fetcher    Fetcher
	Log        *slog.Logger
	Now        func() time.Time // nil: time.Now
	FetchAfter time.Duration    // 0: DefaultFetchAfter

	doneDay  time.Time // the Tashkent day of the last successful fetch
	checked  bool      // the startup check has run
	failures int
	next     time.Time // no attempt before this (backoff)
}

// NewJob returns the job for url, or nil when url is empty (disabled).
func NewJob(url string, st *store.Store, log *slog.Logger) *Job {
	if url == "" {
		return nil
	}
	return &Job{Store: st, Fetcher: &HTTPFetcher{URL: url}, Log: log}
}

func (j *Job) now() time.Time {
	if j.Now != nil {
		return j.Now()
	}
	return time.Now()
}

func (j *Job) log() *slog.Logger {
	if j.Log == nil {
		return slog.Default()
	}
	return j.Log
}

// Backoff is the wait after `failures` consecutive failed fetches: 1, 2, 4,
// … minutes, at most an hour.
func Backoff(failures int) time.Duration {
	if failures < 1 {
		failures = 1
	}
	if failures > 7 {
		return maxBackoff
	}
	return min(time.Minute<<(failures-1), maxBackoff)
}

// Run calls Tick every interval until ctx is done. A nil Job returns at once.
func (j *Job) Run(ctx context.Context, interval time.Duration) {
	if j == nil {
		return
	}
	if interval <= 0 {
		interval = DefaultInterval
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if n, attempted, err := j.Tick(ctx); err != nil && ctx.Err() == nil {
			j.log().Warn("exchange rates fetch failed", "error", err, "retry_in", Backoff(j.failures))
		} else if attempted {
			j.log().Info("exchange rates fetched", "stored", n)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Tick fetches and stores the rates if a fetch is due: never twice on one
// Tashkent day after a success, not before the backoff after a failure, at
// startup only when today's rates are missing, otherwise once FetchAfter has
// passed since local midnight. stored is the number of new rows.
func (j *Job) Tick(ctx context.Context) (stored int, attempted bool, err error) {
	now := j.now()
	loc := tashkent()
	local := now.In(loc)
	today := civil(local)
	if j.doneDay.Equal(today) || now.Before(j.next) {
		return 0, false, nil
	}
	if !j.checked {
		var has bool
		if err := j.Store.WithSystem(ctx, func(tx *store.Tx) error {
			var err error
			has, err = tx.HasRatesOn(ctx, today)
			return err
		}); err != nil {
			return 0, false, err
		}
		j.checked = true
		if has {
			j.doneDay = today
			return 0, false, nil
		}
	} else {
		after := j.FetchAfter
		if after <= 0 {
			after = DefaultFetchAfter
		}
		y, m, d := local.Date()
		if local.Before(time.Date(y, m, d, 0, 0, 0, 0, loc).Add(after)) {
			return 0, false, nil
		}
	}
	stored, err = j.fetch(ctx)
	if err != nil {
		j.failures++
		j.next = now.Add(Backoff(j.failures))
		return 0, true, err
	}
	j.failures, j.next, j.doneDay = 0, time.Time{}, today
	return stored, true, nil
}

func (j *Job) fetch(ctx context.Context) (int, error) {
	want := map[string]bool{}
	for _, c := range BaseCurrencies {
		want[c] = true
	}
	if err := j.Store.WithSystem(ctx, func(tx *store.Tx) error {
		cs, err := tx.ListAccountCurrencies(ctx)
		for _, c := range cs {
			want[c] = true
		}
		return err
	}); err != nil {
		return 0, err
	}
	snap, err := j.Fetcher.Fetch(ctx, want)
	if err != nil {
		return 0, err
	}
	codes := make([]string, 0, len(snap.Rates))
	for c := range snap.Rates {
		codes = append(codes, c)
	}
	sort.Strings(codes)
	stored := 0
	err = j.Store.WithSystem(ctx, func(tx *store.Tx) error {
		prev, err := tx.PreviousRates(ctx, snap.Date)
		if err != nil {
			return err
		}
		before := make(map[string]Decimal, len(prev))
		for _, p := range prev {
			if d, err := ParseDecimal(p.UzsPerUnit); err == nil {
				before[p.Currency] = d
			}
		}
		for _, c := range codes {
			if old, ok := before[c]; ok && !Plausible(old, snap.Rates[c]) {
				// A broken or hostile source must not store a wildly wrong
				// figure: nothing is stored for c on this day; its previous
				// rate stays the latest stored one.
				j.log().Error("exchange rate rejected: too far from the previous one",
					"currency", c, "previous", old.String(), "new", snap.Rates[c].String(), "date", snap.Date.Format(time.DateOnly))
				continue
			}
			n, err := tx.InsertExchangeRate(ctx, db.InsertExchangeRateParams{RateOn: snap.Date, Currency: c, UzsPerUnit: snap.Rates[c].String()})
			if err != nil {
				return fmt.Errorf("store %s: %w", c, err)
			}
			stored += int(n)
		}
		return nil
	})
	return stored, err
}
