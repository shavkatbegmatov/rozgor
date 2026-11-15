package circle

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
)

type modelEntry struct {
	kind     string
	from, to string
	amount   int64
	status   string
}

// TestRandomizedAgainstModel records, edits, deletes and decides random
// entries across five households and, after every step, compares the
// server's positions with a plain in-memory model (big-integer shares,
// rejected transfers left out).
func TestRandomizedAgainstModel(t *testing.T) {
	labels := []string{"A", "B", "C", "D", "E"}
	f := newFam(t, labels...)
	ctx := context.Background()
	id := f.circle(labels...)
	weights := map[string]int32{"A": 2, "B": 1, "C": 0, "D": 3, "E": 1}
	p := f.pot(id, "A", KindEvent, weights)
	r := rand.New(rand.NewPCG(42, 7))
	model := map[int64]*modelEntry{}
	label := map[int64]string{}
	for _, l := range labels {
		label[f.hh[l]] = l
	}
	pick := func() string { return labels[r.IntN(len(labels))] }
	amount := func() int64 {
		switch r.IntN(4) {
		case 0:
			return 1 + r.Int64N(3)
		case 1:
			return 1 + r.Int64N(1_000_000_000_000)
		default:
			return 1 + r.Int64N(100_000)
		}
	}
	ids := func() []int64 {
		out := make([]int64, 0, len(model))
		for id := range model {
			out = append(out, id)
		}
		slices.Sort(out)
		return out
	}

	pendingFrom := func(l string, except int64) int {
		n := 0
		for id, e := range model {
			if id != except && e.kind == KindTransfer && e.from == l && e.status == StatusPending {
				n++
			}
		}
		return n
	}

	check := func(step int, op string) {
		t.Helper()
		got, err := f.svc.GetPot(ctx, f.owner["A"], id, p.ID)
		if err != nil {
			t.Fatalf("step %d (%s): %v", step, op, err)
		}
		members := make([]Member, 0, len(labels))
		for _, l := range labels {
			members = append(members, Member{HouseholdID: f.hh[l], Weight: weights[l]})
		}
		slices.SortFunc(members, func(a, b Member) int { return int(a.HouseholdID - b.HouseholdID) })
		var total int64
		paid, sent, recv := map[string]int64{}, map[string]int64{}, map[string]int64{}
		for _, e := range model {
			switch {
			case e.kind == KindExpense:
				paid[e.from] += e.amount
				total += e.amount
			case e.status != StatusRejected:
				sent[e.from] += e.amount
				recv[e.to] += e.amount
			}
		}
		shares := bigShares(members, total)
		if got.TotalExpenseMinor != total {
			t.Fatalf("step %d (%s): total %d, model %d", step, op, got.TotalExpenseMinor, total)
		}
		if len(got.Balances) != len(members) {
			t.Fatalf("step %d: %d balances", step, len(got.Balances))
		}
		var sum int64
		for i, m := range members {
			l := label[m.HouseholdID]
			want := Balance{
				HouseholdID: m.HouseholdID, PaidMinor: paid[l], ShareMinor: shares[i], SentMinor: sent[l], ReceivedMinor: recv[l],
				NetMinor: paid[l] + sent[l] - recv[l] - shares[i],
			}
			if got.Balances[i] != want {
				t.Fatalf("step %d (%s): %s is %+v, model %+v", step, op, l, got.Balances[i], want)
			}
			sum += want.NetMinor
		}
		if sum != 0 {
			t.Fatalf("step %d: nets sum to %d", step, sum)
		}
		applySettlements(t, got.Balances, got.Settlements)
		pots, err := f.svc.ListPots(ctx, f.owner["D"], id, "")
		if err != nil || len(pots) != 1 || pots[0].MyNetMinor == nil || *pots[0].MyNetMinor != got.Balances[slices.IndexFunc(got.Balances, func(b Balance) bool { return b.HouseholdID == f.hh["D"] })].NetMinor {
			t.Fatalf("step %d: list for D: %+v %v", step, pots, err)
		}
	}

	for step := range 300 {
		op := ""
		switch k := r.IntN(10); {
		case k < 3 || len(model) == 0: // expense
			from := pick()
			e, _, err := f.svc.CreateEntry(ctx, f.owner[from], id, p.ID, EntryCreate{Kind: KindExpense, FromHouseholdID: f.hh[from], AmountMinor: amount()})
			if err != nil {
				t.Fatalf("step %d: expense: %v", step, err)
			}
			model[e.ID] = &modelEntry{kind: KindExpense, from: from, amount: e.AmountMinor, status: StatusNone}
			op = "expense"
		case k < 5: // transfer
			from, to := pick(), pick()
			for to == from {
				to = pick()
			}
			toID := f.hh[to]
			e, _, err := f.svc.CreateEntry(ctx, f.owner[from], id, p.ID, EntryCreate{Kind: KindTransfer, FromHouseholdID: f.hh[from], ToHouseholdID: &toID, AmountMinor: amount()})
			if pendingFrom(from, 0) >= MaxPendingFrom {
				wantLimit(t, step, err)
				continue
			}
			if err != nil {
				t.Fatalf("step %d: transfer: %v", step, err)
			}
			model[e.ID] = &modelEntry{kind: KindTransfer, from: from, to: to, amount: e.AmountMinor, status: StatusPending}
			op = "transfer"
		case k < 7: // edit
			all := ids()
			eid := all[r.IntN(len(all))]
			m := model[eid]
			var patch EntryPatch
			switch r.IntN(3) {
			case 0:
				a := amount()
				patch.AmountMinor = &a
			case 1:
				if m.kind == KindTransfer {
					to := pick()
					for to == m.from {
						to = pick()
					}
					toID := f.hh[to]
					patch.ToHouseholdID = &toID
				} else {
					patch.Note = ptr("tuzatildi")
				}
			default:
				patch.Note = ptr("izoh")
			}
			changed := (patch.AmountMinor != nil && *patch.AmountMinor != m.amount) ||
				(patch.ToHouseholdID != nil && label[*patch.ToHouseholdID] != m.to)
			reset := m.kind == KindTransfer && (changed || m.status == StatusRejected)
			e, err := f.svc.UpdateEntry(ctx, f.owner[m.from], id, p.ID, eid, patch)
			if reset && m.status != StatusPending && pendingFrom(m.from, eid) >= MaxPendingFrom {
				wantLimit(t, step, err)
				continue
			}
			if err != nil {
				t.Fatalf("step %d: edit: %v", step, err)
			}
			m.amount = e.AmountMinor
			if m.kind == KindTransfer {
				m.to = label[*e.ToHouseholdID]
				if reset {
					m.status = StatusPending
				}
			}
			if e.ConfirmStatus != m.status {
				t.Fatalf("step %d: edit status %s, model %s", step, e.ConfirmStatus, m.status)
			}
			op = "edit"
		case k < 8: // delete
			all := ids()
			eid := all[r.IntN(len(all))]
			if err := f.svc.DeleteEntry(ctx, f.owner[model[eid].from], id, p.ID, eid); err != nil {
				t.Fatalf("step %d: delete: %v", step, err)
			}
			delete(model, eid)
			op = "delete"
		case k < 9: // decide
			var pending []int64
			for _, eid := range ids() {
				if model[eid].status == StatusPending {
					pending = append(pending, eid)
				}
			}
			if len(pending) == 0 {
				continue
			}
			eid := pending[r.IntN(len(pending))]
			accept := r.IntN(3) > 0
			e, err := f.svc.ConfirmEntry(ctx, f.owner[model[eid].to], id, p.ID, eid, Decision{Accept: accept})
			if err != nil {
				t.Fatalf("step %d: decide: %v", step, err)
			}
			model[eid].status = map[bool]string{true: StatusConfirmed, false: StatusRejected}[accept]
			if e.ConfirmStatus != model[eid].status {
				t.Fatalf("step %d: decided %s", step, e.ConfirmStatus)
			}
			op = "decide"
		default: // reweight (every household stays)
			ms := make([]Member, 0, len(labels))
			for _, l := range labels {
				weights[l] = int32(r.IntN(4))
				ms = append(ms, Member{HouseholdID: f.hh[l], Weight: weights[l]})
			}
			if weights["A"]+weights["B"]+weights["C"]+weights["D"]+weights["E"] == 0 {
				weights["A"], ms[0].Weight = 1, 1
			}
			if _, err := f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Members: &ms}); err != nil {
				t.Fatalf("step %d: reweight: %v", step, err)
			}
			op = "reweight"
		}
		check(step, op)
	}
}

func wantLimit(t *testing.T, step int, err error) {
	t.Helper()
	var le *access.LimitError
	if !errors.As(err, &le) || le.Kind != LimitPendingTransfers {
		t.Fatalf("step %d: want the pending-transfers limit, got %v", step, err)
	}
}
