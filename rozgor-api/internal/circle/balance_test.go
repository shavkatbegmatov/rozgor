package circle

import (
	"math/big"
	"math/rand/v2"
	"slices"
	"testing"
)

func TestSharesHandComputed(t *testing.T) {
	cases := []struct {
		name    string
		members []Member
		total   int64
		want    []int64
	}{
		{"100 three ways: the extra unit to the smallest id", []Member{{1, 1}, {2, 1}, {3, 1}}, 100, []int64{34, 33, 33}},
		{"equal weights, no remainder", []Member{{5, 2}, {9, 2}}, 1000, []int64{500, 500}},
		{"unequal 2:1", []Member{{1, 2}, {2, 1}}, 100, []int64{67, 33}},
		{"larger weight first, before a smaller id", []Member{{1, 1}, {2, 3}}, 5, []int64{1, 4}},
		{"zero weight never gets a unit", []Member{{1, 1}, {2, 0}, {3, 1}}, 101, []int64{51, 0, 50}},
		{"remainder 2 of 3 equal", []Member{{7, 1}, {3, 1}, {5, 1}}, 101, []int64{33, 34, 34}},
		{"order of the input does not matter", []Member{{3, 1}, {1, 1}, {2, 1}}, 100, []int64{33, 34, 33}},
		{"nothing spent", []Member{{1, 1}, {2, 1}}, 0, []int64{0, 0}},
		{"one unit, weights 1 and 1000", []Member{{1, 1}, {2, 1000}}, 1, []int64{0, 1}},
	}
	for _, c := range cases {
		got := Shares(c.members, c.total)
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: Shares = %v, want %v", c.name, got, c.want)
		}
	}
}

// bigShares is an independent model: exact quotient with big integers, the
// remainder handed out in the contract's order.
func bigShares(members []Member, total int64) []int64 {
	var w int64
	for _, m := range members {
		w += int64(m.Weight)
	}
	out := make([]int64, len(members))
	if w == 0 {
		return out
	}
	rest := total
	for i, m := range members {
		q := new(big.Int).Mul(big.NewInt(total), big.NewInt(int64(m.Weight)))
		q.Quo(q, big.NewInt(w))
		out[i] = q.Int64()
		rest -= out[i]
	}
	idx := make([]int, len(members))
	for i := range idx {
		idx[i] = i
	}
	slices.SortStableFunc(idx, func(a, b int) int {
		if members[a].Weight != members[b].Weight {
			return int(members[b].Weight) - int(members[a].Weight)
		}
		switch {
		case members[a].HouseholdID < members[b].HouseholdID:
			return -1
		case members[a].HouseholdID > members[b].HouseholdID:
			return 1
		}
		return 0
	})
	for k := 0; rest > 0; k++ {
		out[idx[k]]++
		rest--
	}
	return out
}

func TestSharesLargeAndRandom(t *testing.T) {
	big := []Member{{1, 1000}, {2, 1000}, {3, 999}, {4, 1}}
	got := Shares(big, MaxPotSum)
	var sum int64
	for _, s := range got {
		sum += s
	}
	if sum != MaxPotSum || !slices.Equal(got, bigShares(big, MaxPotSum)) {
		t.Fatalf("large: %v (sum %d), want %v", got, sum, bigShares(big, MaxPotSum))
	}
	r := rand.New(rand.NewPCG(1, 2))
	for range 5000 {
		n := 1 + r.IntN(MaxPotMembers)
		ms := make([]Member, n)
		used := map[int64]bool{}
		var weights int64
		for i := range ms {
			id := int64(1 + r.IntN(1000))
			for used[id] {
				id = int64(1 + r.IntN(1000))
			}
			used[id] = true
			ms[i] = Member{id, int32(r.IntN(MaxWeight + 1))}
			if r.IntN(4) == 0 {
				ms[i].Weight = 0
			}
			weights += int64(ms[i].Weight)
		}
		if weights == 0 {
			ms[0].Weight = 1
		}
		total := r.Int64N(MaxPotSum + 1)
		if r.IntN(2) == 0 {
			total = r.Int64N(1000)
		}
		got := Shares(ms, total)
		want := bigShares(ms, total)
		if !slices.Equal(got, want) {
			t.Fatalf("members %v total %d: %v, want %v", ms, total, got, want)
		}
		var s int64
		for i, v := range got {
			s += v
			if ms[i].Weight == 0 && v != 0 {
				t.Fatalf("weight 0 got %d", v)
			}
		}
		if s != total {
			t.Fatalf("sum %d != total %d", s, total)
		}
	}
}

func netSum(bs []Balance) int64 {
	var s int64
	for _, b := range bs {
		s += b.NetMinor
	}
	return s
}

func applySettlements(t *testing.T, bs []Balance, ss []Settlement) {
	t.Helper()
	nets := map[int64]int64{}
	for _, b := range bs {
		nets[b.HouseholdID] = b.NetMinor
	}
	for _, s := range ss {
		if s.AmountMinor <= 0 || s.FromHouseholdID == s.ToHouseholdID {
			t.Fatalf("bad settlement %+v", s)
		}
		if nets[s.FromHouseholdID] >= 0 || nets[s.ToHouseholdID] <= 0 {
			t.Fatalf("settlement %+v not from a debtor to a creditor (%v)", s, nets)
		}
		nets[s.FromHouseholdID] += s.AmountMinor
		nets[s.ToHouseholdID] -= s.AmountMinor
	}
	for id, n := range nets {
		if n != 0 {
			t.Fatalf("after settlements household %d at %d (%v)", id, n, ss)
		}
	}
	nonzero := 0
	for _, b := range bs {
		if b.NetMinor != 0 {
			nonzero++
		}
	}
	if nonzero > 0 && len(ss) > nonzero-1 {
		t.Fatalf("%d settlements for %d positions", len(ss), nonzero)
	}
}

func TestBalancesAndSettlementsHandComputed(t *testing.T) {
	// A paid 300 for all three (equal shares 100): B and C owe A 100 each.
	ms := []Member{{3, 1}, {1, 1}, {2, 1}}
	bs := Balances(ms, map[int64]Sums{1: {Paid: 300}})
	want := []Balance{
		{HouseholdID: 1, PaidMinor: 300, ShareMinor: 100, NetMinor: 200},
		{HouseholdID: 2, ShareMinor: 100, NetMinor: -100},
		{HouseholdID: 3, ShareMinor: 100, NetMinor: -100},
	}
	if !slices.Equal(bs, want) {
		t.Fatalf("balances %+v, want %+v", bs, want)
	}
	ss := Settle(bs)
	wantS := []Settlement{{2, 1, 100}, {3, 1, 100}} // equal debts: the smaller id first
	if !slices.Equal(ss, wantS) {
		t.Fatalf("settlements %+v, want %+v", ss, wantS)
	}
	// B already sent A 100 (pending counts): only C owes.
	bs = Balances(ms, map[int64]Sums{1: {Paid: 300, Received: 100}, 2: {Sent: 100}})
	if bs[0].NetMinor != 100 || bs[1].NetMinor != 0 || bs[2].NetMinor != -100 || netSum(bs) != 0 {
		t.Fatalf("after B's transfer: %+v", bs)
	}
	if ss := Settle(bs); !slices.Equal(ss, []Settlement{{3, 1, 100}}) {
		t.Fatalf("settlements %+v", ss)
	}

	// 100 three ways, paid by 2: shares 34/33/33 (id 1 gets the unit).
	bs = Balances([]Member{{1, 1}, {2, 1}, {3, 1}}, map[int64]Sums{2: {Paid: 100}})
	if bs[0].ShareMinor != 34 || bs[1].NetMinor != 67 || bs[0].NetMinor != -34 || bs[2].NetMinor != -33 {
		t.Fatalf("remainder: %+v", bs)
	}
	applySettlements(t, bs, Settle(bs))

	// A fund: C keeps the money (weight 0), A and B contribute 100 each,
	// C spends 150 → shares 75/75/0; C holds 50 of the others' money.
	bs = Balances([]Member{{1, 1}, {2, 1}, {3, 0}}, map[int64]Sums{
		1: {Sent: 100}, 2: {Sent: 100}, 3: {Paid: 150, Received: 200},
	})
	want = []Balance{
		{HouseholdID: 1, ShareMinor: 75, SentMinor: 100, NetMinor: 25},
		{HouseholdID: 2, ShareMinor: 75, SentMinor: 100, NetMinor: 25},
		{HouseholdID: 3, PaidMinor: 150, ReceivedMinor: 200, NetMinor: -50},
	}
	if !slices.Equal(bs, want) {
		t.Fatalf("fund: %+v", bs)
	}
	if ss := Settle(bs); !slices.Equal(ss, []Settlement{{3, 1, 25}, {3, 2, 25}}) {
		t.Fatalf("fund settlements %+v", ss)
	}

	// Unequal weights 2:1:1, two payers.
	bs = Balances([]Member{{1, 2}, {2, 1}, {3, 1}}, map[int64]Sums{1: {Paid: 50}, 2: {Paid: 351}})
	// total 401: 200.5→200, 100.25→100, 100.25→100, rest 1 → id 1 (weight 2).
	if bs[0].ShareMinor != 201 || bs[1].ShareMinor != 100 || bs[2].ShareMinor != 100 {
		t.Fatalf("2:1:1 shares %+v", bs)
	}
	if bs[0].NetMinor != -151 || bs[1].NetMinor != 251 || bs[2].NetMinor != -100 || netSum(bs) != 0 {
		t.Fatalf("2:1:1 nets %+v", bs)
	}
	applySettlements(t, bs, Settle(bs))

	// Large amounts stay exact.
	bs = Balances([]Member{{1, 1000}, {2, 1000}, {3, 1}}, map[int64]Sums{1: {Paid: MaxPotSum}})
	if netSum(bs) != 0 || bs[0].ShareMinor+bs[1].ShareMinor+bs[2].ShareMinor != MaxPotSum {
		t.Fatalf("large: %+v", bs)
	}
	applySettlements(t, bs, Settle(bs))
	if ss := Settle(Balances(ms, nil)); len(ss) != 0 {
		t.Fatalf("no entries: %v", ss)
	}
}

func TestSettleRandom(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for range 3000 {
		n := 2 + r.IntN(MaxPotMembers-1)
		bs := make([]Balance, n)
		var sum int64
		for i := range n - 1 {
			v := r.Int64N(2_000_000) - 1_000_000
			if r.IntN(5) == 0 {
				v = 0
			}
			if r.IntN(7) == 0 && i > 0 {
				v = bs[i-1].NetMinor // equal amounts
			}
			bs[i] = Balance{HouseholdID: int64(i + 1), NetMinor: v}
			sum += v
		}
		bs[n-1] = Balance{HouseholdID: int64(n), NetMinor: -sum}
		ss := Settle(bs)
		applySettlements(t, bs, ss)
		if again := Settle(bs); !slices.Equal(again, ss) {
			t.Fatal("not deterministic")
		}
	}
}
