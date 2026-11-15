package meter

import (
	"encoding/json"
	"math/big"
)

// MaxTiers is the most tiers a tariff may have.
const MaxTiers = 6

// MaxPriceMinor bounds the price of one unit (the ledger's single-amount bound).
const MaxPriceMinor int64 = 10_000_000_000_000

// MaxCostMinor bounds a computed cost; a larger result is reported as unknown.
const MaxCostMinor int64 = 10_000_000_000_000

// Tier is one step of a tariff: units up to UpTo (cumulative, from zero) cost
// PriceMinor each; UpTo nil is the open-ended last tier.
type Tier struct {
	UpTo       *Quantity `json:"upTo"`
	PriceMinor int64     `json:"priceMinor"`
}

// Tariff is a service's tiered price list (JSON array in utility_services.tariff).
type Tariff []Tier

// Tariff validation reasons (details.fields values).
const (
	ReasonTooMany = "too_many"      // more than MaxTiers tiers
	ReasonOrder   = "not_ascending" // limits must strictly increase
	ReasonOpenEnd = "open_end"      // only the last tier, and it must, have upTo null
	ReasonPrice   = "out_of_range"  // a negative or too large price, or a limit out of range
)

// Validate checks the tariff: at most MaxTiers tiers, limits positive and
// strictly ascending, exactly the last tier open-ended, prices in
// [0, MaxPriceMinor]. An empty tariff is valid (no price known). It returns
// "" or a reason.
func (t Tariff) Validate() string {
	if len(t) == 0 {
		return ""
	}
	if len(t) > MaxTiers {
		return ReasonTooMany
	}
	var prev Quantity
	for i, tier := range t {
		if tier.PriceMinor < 0 || tier.PriceMinor > MaxPriceMinor {
			return ReasonPrice
		}
		last := i == len(t)-1
		switch {
		case last && tier.UpTo != nil, !last && tier.UpTo == nil:
			return ReasonOpenEnd
		case tier.UpTo == nil:
		case *tier.UpTo <= 0 || *tier.UpTo > MaxQuantity:
			return ReasonPrice
		case *tier.UpTo <= prev:
			return ReasonOrder
		default:
			prev = *tier.UpTo
		}
	}
	return ""
}

// ParseTariff decodes the stored JSON (invalid or empty JSON is no tariff).
func ParseTariff(b []byte) Tariff {
	var t Tariff
	if len(b) == 0 || json.Unmarshal(b, &t) != nil {
		return nil
	}
	return t
}

// JSON encodes the tariff for storage (never null: an empty array).
func (t Tariff) JSON() []byte {
	if t == nil {
		t = Tariff{}
	}
	b, _ := json.Marshal(t)
	return b
}

// Tier limits are monthly norms, while readings are taken whenever people
// take them. The limits are therefore scaled to the length of the period the
// consumption covers, by
//
//	f = days / MonthMinDays   for a period shorter than MonthMinDays days,
//	f = 1                     for MonthMinDays … MonthMaxDays days (any calendar month),
//	f = days / MonthMaxDays   for a longer period,
//
// so a period of about a month gives exactly the unscaled tariff, two
// months between readings get (about) twice the norm instead of being pushed
// into the higher tiers, and the factor is continuous (a reading taken a day
// earlier or later never jumps the cost). The arithmetic stays exact: a
// scaled limit is the fraction upTo·num/den, compared with the consumption
// in units of 1/den thousandths.
const (
	MonthMinDays = 28
	MonthMaxDays = 31
)

// TierScale is the factor f = num/den for a period of days (days ≤ 0, an
// unknown length, counts as one month).
func TierScale(days int64) (num, den int64) {
	switch {
	case days <= 0, days >= MonthMinDays && days <= MonthMaxDays:
		return 1, 1
	case days < MonthMinDays:
		return days, MonthMinDays
	}
	return days, MonthMaxDays
}

// Part is the share of a consumption in one tier: Qty (exact, in 1/Den
// thousandths of a unit) at PriceMinor per unit.
type Part struct {
	Qty        *big.Int
	Den        int64
	PriceMinor int64
}

// Parts splits consumption c over a period of days into the tariff's tiers,
// with the limits scaled by TierScale(days). Nil when there is no tariff or
// c < 0.
func (t Tariff) Parts(c Quantity, days int64) []Part {
	if len(t) == 0 || c < 0 {
		return nil
	}
	num, den := TierScale(days)
	total := new(big.Int).Mul(big.NewInt(int64(c)), big.NewInt(den)) // c in 1/den thousandths
	from := new(big.Int)
	out := []Part{}
	for _, tier := range t {
		to := total
		if tier.UpTo != nil {
			if limit := new(big.Int).Mul(big.NewInt(int64(*tier.UpTo)), big.NewInt(num)); limit.Cmp(total) < 0 {
				to = limit
			}
		}
		if to.Cmp(from) > 0 {
			out = append(out, Part{Qty: new(big.Int).Sub(to, from), Den: den, PriceMinor: tier.PriceMinor})
			from = to
		}
		if to == total {
			break
		}
	}
	return out
}

// CostMilli is the exact price of a part in thousandths of a minor unit,
// as num/den.
func (p Part) CostMilli() (*big.Int, *big.Int) {
	return new(big.Int).Mul(p.Qty, big.NewInt(p.PriceMinor)), big.NewInt(p.Den)
}

// QtyRounded is the part's quantity rounded half up to a thousandth.
func (p Part) QtyRounded() Quantity {
	return Quantity(roundHalfUp(p.Qty, big.NewInt(p.Den)).Int64())
}

// CostMinor is the part's price rounded half up to whole minor units.
func (p Part) CostMinor() (int64, bool) {
	n, d := p.CostMilli()
	return ratMinor(n, d.Mul(d, big.NewInt(Scale)))
}

// Cost is the exact price of consumption c over a period of days, in
// thousandths of a minor unit, as the fraction num/den (Σ part × price, the
// tier limits scaled by TierScale(days)). Nil when there is no tariff or
// c < 0.
func (t Tariff) Cost(c Quantity, days int64) (num, den *big.Int) {
	parts := t.Parts(c, days)
	if parts == nil {
		return nil, nil
	}
	_, d := TierScale(days)
	num = new(big.Int)
	for _, p := range parts {
		n, _ := p.CostMilli()
		num.Add(num, n)
	}
	return num, big.NewInt(d)
}

// CostMinor is Cost rounded half up, once, to whole minor units; ok is false
// without a tariff or when the result exceeds MaxCostMinor.
func (t Tariff) CostMinor(c Quantity, days int64) (int64, bool) {
	num, den := t.Cost(c, days)
	if num == nil {
		return 0, false
	}
	return ratMinor(num, den.Mul(den, big.NewInt(Scale)))
}

// ratMinor rounds num/den half up and bounds it by MaxCostMinor.
func ratMinor(num, den *big.Int) (int64, bool) {
	r := roundHalfUp(num, den)
	if !r.IsInt64() || r.Int64() > MaxCostMinor {
		return 0, false
	}
	return r.Int64(), true
}
