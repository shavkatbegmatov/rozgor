// Package rates keeps the Central Bank of Uzbekistan's exchange rates
// (soʻm per one unit of a currency) in `exchange_rates`. They are for display
// only ("≈ soʻmda"): ledger amounts are never converted.
//
// A Job fetches once a day on the system path (store.WithSystem; the
// application role may only read the table) through a Fetcher; HTTPFetcher
// reads the bank's public JSON. The response is untrusted: its size, time,
// shape, types and values are all checked, and rates are parsed and stored
// as exact decimals (never float64).
package rates

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Scale: rates are stored with four decimals (NUMERIC(18, 4)).
const (
	Scale       = 4
	scaleFactor = 10_000
)

// Plausible per-unit rates, in ten-thousandths of a soʻm: from 0.0001 to
// ten million soʻm per unit. Anything outside is rejected as absurd.
const (
	MinScaled int64 = 1
	MaxScaled int64 = 10_000_000 * scaleFactor
)

// Decimal is a non-negative rate in ten-thousandths of a soʻm (exact).
type Decimal int64

// String renders d with Scale decimals ("12734.5600").
func (d Decimal) String() string {
	v := int64(d)
	return strconv.FormatInt(v/scaleFactor, 10) + "." + fmt.Sprintf("%04d", v%scaleFactor)
}

// ParseDecimal reads a stored rate ("12734.5600": digits, an optional dot
// and up to Scale decimals).
func ParseDecimal(s string) (Decimal, error) {
	if !storedRe.MatchString(s) {
		return 0, fmt.Errorf("rates: bad decimal %q", s)
	}
	whole, frac, _ := strings.Cut(s, ".")
	frac += strings.Repeat("0", Scale-len(frac))
	w, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || w > (1<<62)/scaleFactor {
		return 0, fmt.Errorf("rates: bad decimal %q", s)
	}
	f, _ := strconv.ParseInt(frac, 10, 64)
	return Decimal(w*scaleFactor + f), nil
}

var storedRe = regexp.MustCompile(`^[0-9]{1,14}(\.[0-9]{1,4})?$`)

// Snapshot is one day's rates: currency code → soʻm per unit.
type Snapshot struct {
	Date  time.Time // civil date (midnight UTC)
	Rates map[string]Decimal
}

// Fetcher loads the current rates for the wanted currencies.
type Fetcher interface {
	Fetch(ctx context.Context, want map[string]bool) (Snapshot, error)
}

// ErrInvalid wraps every rejection of a response (shape, types, values).
var ErrInvalid = errors.New("rates: invalid response")

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, args...))
}

var (
	ccyRe     = regexp.MustCompile(`^[A-Z]{3}$`)
	rateRe    = regexp.MustCompile(`^[0-9]{1,12}(\.[0-9]{1,8})?$`)
	nominalRe = regexp.MustCompile(`^[1-9][0-9]{0,6}$`)
)

// MaxNominal bounds the bank's "Nominal" (units the rate is quoted for).
const MaxNominal = 1_000_000

// perUnit converts a quoted rate for nominal units to soʻm per unit, rounded
// half up to Scale decimals, exactly (big.Rat; the inputs are validated
// literals, so the numbers stay small).
func perUnit(rate string, nominal int64) (Decimal, bool) {
	r, ok := new(big.Rat).SetString(rate)
	if !ok || r.Sign() <= 0 {
		return 0, false
	}
	r.Quo(r, new(big.Rat).SetInt64(nominal))
	r.Mul(r, new(big.Rat).SetInt64(scaleFactor))
	// Round half up: floor(r + 1/2) for r > 0.
	r.Add(r, big.NewRat(1, 2))
	q := new(big.Int).Quo(r.Num(), r.Denom())
	if !q.IsInt64() {
		return 0, false
	}
	v := q.Int64()
	if v < MinScaled || v > MaxScaled {
		return 0, false
	}
	return Decimal(v), true
}
