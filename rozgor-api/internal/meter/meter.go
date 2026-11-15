// Package meter holds the exact arithmetic of utility meters: quantities,
// tiered tariffs and the derived figures of a service's status.
//
// Meter values are not money, but they are still decimals (NUMERIC(14,3) in
// the database). They are carried as Quantity — an int64 count of thousandths
// of a unit — so readings, consumption and tier limits are exact; nothing here
// uses floating point. A money result (a tariff cost) is computed exactly as a
// fraction of minor units and rounded once, half up, to an int64.
package meter

import (
	"errors"
	"math/big"
	"strconv"
	"strings"
)

// Scale is the number of Quantity steps in one unit (3 decimal places).
const Scale = 1000

// MaxQuantity is the largest value NUMERIC(14,3) holds: 99 999 999 999.999.
const MaxQuantity Quantity = 99_999_999_999_999

// Quantity is an amount of a meter's unit in thousandths (kWh, m³, Gcal).
type Quantity int64

// ParseQuantity reads a decimal literal (a JSON number: optional sign,
// digits, fraction, exponent) exactly. ok is false when it is not a number,
// has more than three decimal places or does not fit in int64 thousandths.
func ParseQuantity(s string) (Quantity, bool) {
	if s == "" || len(s) > 40 || strings.Trim(s, "0123456789.-+eE") != "" {
		return 0, false
	}
	// A huge exponent would make big.Rat allocate without bound.
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(s[i+1:])
		if err != nil || e < -30 || e > 30 {
			return 0, false
		}
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return 0, false
	}
	r.Mul(r, big.NewRat(Scale, 1))
	if !r.IsInt() || !r.Num().IsInt64() {
		return 0, false
	}
	return Quantity(r.Num().Int64()), true
}

// String formats q as a plain decimal without trailing zeros: "12345.678",
// "0.5", "100".
func (q Quantity) String() string {
	neg := q < 0
	u := uint64(q)
	if neg {
		u = uint64(-q)
	}
	whole, frac := u/Scale, u%Scale
	s := strconv.FormatUint(whole, 10)
	if frac != 0 {
		f := strconv.FormatUint(frac+Scale, 10)[1:] // zero-padded to 3 digits
		s += "." + strings.TrimRight(f, "0")
	}
	if neg {
		s = "-" + s
	}
	return s
}

// MarshalJSON writes q as a JSON number with up to three decimals.
func (q Quantity) MarshalJSON() ([]byte, error) { return []byte(q.String()), nil }

// ErrBadQuantity: a JSON value that is not a number with at most three decimals.
var ErrBadQuantity = errors.New("meter: not a quantity with at most three decimal places")

// UnmarshalJSON reads a JSON number exactly (see ParseQuantity).
func (q *Quantity) UnmarshalJSON(b []byte) error {
	s := string(b)
	if s == "" || s[0] == '"' {
		return ErrBadQuantity
	}
	v, ok := ParseQuantity(s)
	if !ok {
		return ErrBadQuantity
	}
	*q = v
	return nil
}

// Ptr returns a pointer to q.
func (q Quantity) Ptr() *Quantity { return &q }

// roundHalfUp rounds the non-negative fraction num/den to an integer.
func roundHalfUp(num, den *big.Int) *big.Int {
	n := new(big.Int).Mul(num, big.NewInt(2))
	n.Add(n, den)
	d := new(big.Int).Mul(den, big.NewInt(2))
	return n.Quo(n, d) // floor((2·num + den) / (2·den)) = floor(num/den + ½)
}

// Div returns q / days rounded half up to a thousandth (a daily average).
func (q Quantity) Div(days int64) Quantity {
	if days <= 0 {
		return 0
	}
	neg := q < 0
	a := big.NewInt(int64(q))
	if neg {
		a.Neg(a)
	}
	r := roundHalfUp(a, big.NewInt(days)).Int64()
	if neg {
		r = -r
	}
	return Quantity(r)
}
