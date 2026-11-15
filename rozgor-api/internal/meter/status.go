package meter

import (
	"math/big"
	"time"
)

// AnomalyThreshold: daily consumption at least this many percent above the
// previous period's is an anomaly.
const AnomalyThreshold = 40

// AnomalyMinDays: both periods compared must be at least this long. A daily
// average over a few days says more about when the readings were taken (a
// weekend at home, a reading the day after the last) than about consumption;
// two weeks still lets a household that reads twice a month be warned.
const AnomalyMinDays = 14

// Reading is what the status needs of a meter reading.
type Reading struct {
	On    time.Time // civil date (midnight UTC)
	Value Quantity
	Reset bool // the meter was replaced: the period's consumption is Value itself
}

// Period is the consumption between two consecutive readings.
type Period struct {
	Consumption Quantity
	Days        int64
}

// Between returns the period ending at cur after prev (cur later).
func Between(prev, cur Reading) Period {
	c := cur.Value - prev.Value
	if cur.Reset {
		c = cur.Value
	}
	return Period{Consumption: c, Days: DaysBetween(prev.On, cur.On)}
}

// DaysBetween is the number of calendar days from a to b (civil dates).
func DaysBetween(a, b time.Time) int64 {
	ay, am, ad := a.Date()
	by, bm, bd := b.Date()
	ta := time.Date(ay, am, ad, 0, 0, 0, 0, time.UTC)
	tb := time.Date(by, bm, bd, 0, 0, 0, 0, time.UTC)
	return int64(tb.Sub(ta) / (24 * time.Hour))
}

// DailyAverage is the period's consumption per day, half up to a thousandth.
func (p Period) DailyAverage() Quantity { return p.Consumption.Div(p.Days) }

// AnomalyPercent compares the daily consumption of cur with prev's: when it is
// at least AnomalyThreshold % higher, it returns the increase in whole
// percent (rounded down, so never below the threshold) and true. A previous
// period without consumption has no baseline: no anomaly; neither is there
// one when either period is shorter than AnomalyMinDays.
func AnomalyPercent(prev, cur Period) (int, bool) {
	if prev.Days < AnomalyMinDays || cur.Days < AnomalyMinDays || prev.Consumption <= 0 || cur.Consumption < 0 {
		return 0, false
	}
	// cur/curDays ≥ (1 + T/100) · prev/prevDays  ⇔  100·cur·prevDays ≥ (100+T)·prev·curDays
	a := new(big.Int).Mul(big.NewInt(int64(cur.Consumption)), big.NewInt(prev.Days)) // cur·prevDays
	b := new(big.Int).Mul(big.NewInt(int64(prev.Consumption)), big.NewInt(cur.Days)) // prev·curDays
	lhs := new(big.Int).Mul(a, big.NewInt(100))
	rhs := new(big.Int).Mul(b, big.NewInt(100+AnomalyThreshold))
	if lhs.Cmp(rhs) < 0 {
		return 0, false
	}
	// percent = floor(100·(a − b) / b)
	diff := new(big.Int).Sub(a, b)
	diff.Mul(diff, big.NewInt(100))
	pct := diff.Quo(diff, b)
	if !pct.IsInt64() || pct.Int64() > 1_000_000_000 {
		return 1_000_000_000, true
	}
	return int(pct.Int64()), true
}

// Prepaid is the estimate of a prepaid service's provider balance.
type Prepaid struct {
	BalanceMinor int64
	DaysLeft     *int64 // nil: unknown (no consumption cost to divide by)
}

// EstimatePrepaid estimates the current provider balance: the recorded
// balance, plus payments since, minus the cost of the average consumption
// over the elapsed days. The average cost per day is the tariff cost of the
// last period (tier limits scaled to its length, see TierScale) divided by
// its days (exact; rounded once at the end).
//
// last is the period between the last two readings (nil when unknown);
// elapsed is the number of days from the balance reading to today. Without
// a cost rate the balance is known only when no day has passed (ok false
// otherwise). DaysLeft is how many whole days the balance lasts at that
// rate (0 when it is already used up; nil when the rate is zero or unknown).
func EstimatePrepaid(t Tariff, last *Period, recordedMinor, paidSinceMinor int64, elapsed int64) (Prepaid, bool) {
	base := new(big.Int).Add(big.NewInt(recordedMinor), big.NewInt(paidSinceMinor))
	// The period's cost in thousandths of a minor unit is costMilli/costDen.
	var costMilli, costDen *big.Int
	if last != nil && last.Days > 0 {
		costMilli, costDen = t.Cost(last.Consumption, last.Days)
	}
	if costMilli == nil {
		if elapsed > 0 {
			return Prepaid{}, false
		}
		if !base.IsInt64() {
			return Prepaid{}, false
		}
		return Prepaid{BalanceMinor: base.Int64()}, true
	}
	// spent = costMilli/costDen/1000 · elapsed/days (minor units)
	den := new(big.Int).Mul(big.NewInt(Scale), big.NewInt(last.Days))
	den.Mul(den, costDen)
	spentNum := new(big.Int).Mul(costMilli, big.NewInt(max(elapsed, 0)))
	spent := roundHalfUp(spentNum, den)
	bal := new(big.Int).Sub(base, spent)
	if !bal.IsInt64() {
		return Prepaid{}, false
	}
	out := Prepaid{BalanceMinor: bal.Int64()}
	if costMilli.Sign() > 0 {
		var days int64
		if bal.Sign() > 0 {
			// floor(balance / (costMilli / den)) = floor(balance · den / costMilli)
			n := new(big.Int).Mul(bal, den)
			n.Quo(n, costMilli)
			if n.IsInt64() {
				days = n.Int64()
			} else {
				days = 1 << 53
			}
		}
		out.DaysLeft = &days
	}
	return out, true
}
