package circle

import (
	"cmp"
	"math/bits"
	"slices"
)

// Positions of a pot (docs/openapi.yaml, PotBalance):
//
//	share_i = the total expense split by weight; the minor units left over
//	          by the integer division go one each to the members with the
//	          largest weight first (ties: smaller household id first), so the
//	          shares sum to the total exactly;
//	net_i   = paid_i + sent_i − received_i − share_i.
//
// Rejected transfers are not counted (the caller passes sums without them);
// pending ones count. The nets sum to zero: Σpaid = total = Σshare and
// Σsent = Σreceived.
//
// All arithmetic is int64. The writes keep the sum of every amount in a pot
// at most MaxPotSum (9·10^13), so total × weight ≤ 9·10^16 fits easily; the
// multiplication goes through 128 bits regardless.

// Member is a pot member and its weight.
type Member struct {
	HouseholdID int64 `json:"householdId"`
	Weight      int32 `json:"weight"`
}

// Sums are one household's amounts in a pot.
type Sums struct {
	Paid, Sent, Received int64
}

// Balance is the contract's PotBalance.
type Balance struct {
	HouseholdID   int64 `json:"householdId"`
	PaidMinor     int64 `json:"paidMinor"`
	ShareMinor    int64 `json:"shareMinor"`
	SentMinor     int64 `json:"sentMinor"`
	ReceivedMinor int64 `json:"receivedMinor"`
	NetMinor      int64 `json:"netMinor"`
}

// Settlement is the contract's PotSettlement.
type Settlement struct {
	FromHouseholdID int64 `json:"fromHouseholdId"`
	ToHouseholdID   int64 `json:"toHouseholdId"`
	AmountMinor     int64 `json:"amountMinor"`
}

// mulDiv is floor(a × b / c) for a, b ≥ 0, c > 0 and a×b/c < 2^63.
func mulDiv(a, b, c int64) int64 {
	hi, lo := bits.Mul64(uint64(a), uint64(b))
	q, _ := bits.Div64(hi, lo, uint64(c)) // hi < c because the quotient fits
	return int64(q)
}

// Shares splits total by the members' weights (see above). It returns one
// share per member, in the members' order. With no positive weight every
// share is zero (the API never allows that state).
func Shares(members []Member, total int64) []int64 {
	out := make([]int64, len(members))
	var weights int64
	for _, m := range members {
		weights += int64(m.Weight)
	}
	if weights <= 0 || total <= 0 {
		return out
	}
	rest := total
	for i, m := range members {
		out[i] = mulDiv(total, int64(m.Weight), weights)
		rest -= out[i]
	}
	if rest == 0 {
		return out
	}
	order := make([]int, len(members))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int {
		if c := cmp.Compare(members[b].Weight, members[a].Weight); c != 0 {
			return c
		}
		return cmp.Compare(members[a].HouseholdID, members[b].HouseholdID)
	})
	// rest < the number of members with a positive weight (each leaves a
	// fraction below one), so a weight-0 member never receives a unit.
	for k := 0; rest > 0; k = (k + 1) % len(order) {
		out[order[k]]++
		rest--
	}
	return out
}

// Balances computes every member's position, sorted by household id. sums
// may miss members (no entries) and must not name a non-member.
func Balances(members []Member, sums map[int64]Sums) []Balance {
	ms := slices.Clone(members)
	slices.SortFunc(ms, func(a, b Member) int { return cmp.Compare(a.HouseholdID, b.HouseholdID) })
	var total int64
	for _, m := range ms {
		total += sums[m.HouseholdID].Paid
	}
	shares := Shares(ms, total)
	out := make([]Balance, len(ms))
	for i, m := range ms {
		s := sums[m.HouseholdID]
		out[i] = Balance{
			HouseholdID: m.HouseholdID, PaidMinor: s.Paid, ShareMinor: shares[i], SentMinor: s.Sent,
			ReceivedMinor: s.Received, NetMinor: s.Paid + s.Sent - s.Received - shares[i],
		}
	}
	return out
}

// Settle proposes transfers that bring every net to zero: repeatedly the
// largest debtor pays the largest creditor the smaller of the two amounts
// (ties: smaller household id first). Each step zeroes at least one side,
// so n positions need at most n−1 transfers; the result is deterministic.
func Settle(balances []Balance) []Settlement {
	type side struct {
		id     int64
		amount int64 // > 0: owed to them (creditor) or owed by them (debtor)
	}
	var creditors, debtors []side
	for _, b := range balances {
		switch {
		case b.NetMinor > 0:
			creditors = append(creditors, side{b.HouseholdID, b.NetMinor})
		case b.NetMinor < 0:
			debtors = append(debtors, side{b.HouseholdID, -b.NetMinor})
		}
	}
	largest := func(s []side) int {
		best := -1
		for i, x := range s {
			if x.amount == 0 {
				continue
			}
			if best < 0 || x.amount > s[best].amount || (x.amount == s[best].amount && x.id < s[best].id) {
				best = i
			}
		}
		return best
	}
	out := []Settlement{}
	for {
		d, c := largest(debtors), largest(creditors)
		if d < 0 || c < 0 {
			return out
		}
		amt := min(debtors[d].amount, creditors[c].amount)
		out = append(out, Settlement{FromHouseholdID: debtors[d].id, ToHouseholdID: creditors[c].id, AmountMinor: amt})
		debtors[d].amount -= amt
		creditors[c].amount -= amt
	}
}
