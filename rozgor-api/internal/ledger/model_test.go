package ledger_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// mtx is the model of one transaction: just what moves account balances.
type mtx struct {
	typ          string
	amount       int64 // signed for opening/adjustment
	acc, to      int64
	toAmount     int64
	cat          int64
	accCur, toCu string
}

type model struct {
	txs map[int64]*mtx
	cur map[int64]string // account → currency
}

func (m *model) balances() map[int64]int64 {
	out := map[int64]int64{}
	for a := range m.cur {
		out[a] = 0
	}
	for _, t := range m.txs {
		switch t.typ {
		case ledger.TypeExpense:
			out[t.acc] -= t.amount
		case ledger.TypeIncome, ledger.TypeOpening, ledger.TypeAdjustment:
			out[t.acc] += t.amount
		case ledger.TypeTransfer:
			out[t.acc] -= t.amount
			out[t.to] += t.toAmount
		}
	}
	return out
}

// TestRandomizedAgainstModel applies random creates, updates, deletes and
// adjustments and checks every account balance against an in-memory model
// after each step. LEDGER_MODEL_SEED reproduces a failing run.
func TestRandomizedAgainstModel(t *testing.T) {
	seed := uint64(20261115)
	if s := os.Getenv("LEDGER_MODEL_SEED"); s != "" {
		v, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		seed = v
	}
	t.Logf("seed %d (set LEDGER_MODEL_SEED to reproduce)", seed)
	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b97f4a7c15))
	steps := 400
	if testing.Short() {
		steps = 100
	}

	f := newFixture(t, "UZS")
	ctx := context.Background()
	m := &model{txs: map[int64]*mtx{}, cur: map[int64]string{f.cash: "UZS"}}
	for _, spec := range []struct {
		name, cur string
		opening   int64
	}{{"Karta", "UZS", 5_000_000}, {"Dollar", "USD", 20_000}, {"Yevro", "EUR", 0}, {"Omonat", "USD", -1_000}} {
		a := f.account(spec.name, "cash", spec.cur, spec.opening)
		m.cur[a.ID] = spec.cur
		if spec.opening != 0 {
			id := scalar(t, f.st, "SELECT id FROM transactions WHERE account_id = $1 AND type = 'opening'", a.ID)
			m.txs[id] = &mtx{typ: ledger.TypeOpening, amount: spec.opening, acc: a.ID, accCur: spec.cur}
		}
	}
	accounts := make([]int64, 0, len(m.cur))
	for a := range m.cur {
		accounts = append(accounts, a)
	}
	slices.Sort(accounts)
	child, err := f.svc.CreateCategory(ctx, f.user, f.hh, ledger.CategoryCreate{Kind: "expense", Name: "Non", ParentID: i64(f.cats["food"])})
	if err != nil {
		t.Fatal(err)
	}
	expenseCats := []int64{f.cats["food"], f.cats["cafe"], f.cats["transport"], child.ID}
	incomeCats := []int64{f.cats["salary"], f.cats["other_income"]}
	virtual := f.addMember(0, "adult")
	members := []int64{f.member, virtual}

	pick := func(xs []int64) int64 { return xs[rng.IntN(len(xs))] }
	amount := func() int64 { return 1 + rng.Int64N(2_000_000) }
	otherAccount := func(not int64) int64 {
		for {
			if a := pick(accounts); a != not {
				return a
			}
		}
	}
	txIDs := func() []int64 {
		ids := make([]int64, 0, len(m.txs))
		for id := range m.txs {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		return ids
	}
	var counts = map[string]int{}

	for step := range steps {
		op := rng.IntN(100)
		switch {
		case op < 40 || len(m.txs) < 3: // create
			in := ledger.NewTransaction{AmountMinor: amount(), AccountID: pick(accounts), MemberID: i64(pick(members))}
			mt := &mtx{amount: in.AmountMinor, acc: in.AccountID, accCur: m.cur[in.AccountID]}
			switch rng.IntN(3) {
			case 0:
				in.Type, in.CategoryID = ledger.TypeExpense, pick(expenseCats)
			case 1:
				in.Type, in.CategoryID = ledger.TypeIncome, pick(incomeCats)
			default:
				in.Type, in.ToAccountID = ledger.TypeTransfer, otherAccount(in.AccountID)
				mt.to, mt.toCu, mt.toAmount = in.ToAccountID, m.cur[in.ToAccountID], in.AmountMinor
				if mt.toCu != mt.accCur {
					mt.toAmount = amount()
					in.ToAmountMinor = i64(mt.toAmount)
				}
			}
			mt.typ, mt.cat = in.Type, in.CategoryID
			tr, created, err := f.svc.CreateTransaction(ctx, f.user, f.hh, in)
			if err != nil || !created {
				t.Fatalf("step %d create %+v: %v", step, in, err)
			}
			m.txs[tr.ID] = mt
			counts["create"]++

		case op < 75: // update
			id := pick(txIDs())
			old := m.txs[id]
			next := *old
			var p ledger.TransactionPatch
			wantErr := error(nil)
			if rng.IntN(2) == 0 {
				v := amount()
				if old.typ == ledger.TypeOpening || old.typ == ledger.TypeAdjustment {
					v -= 1_000_000
					if v == 0 {
						v = 1
					}
				}
				p.AmountMinor, next.amount = i64(v), v
				if old.typ == ledger.TypeTransfer && old.toCu == old.accCur {
					next.toAmount = v
				}
			}
			if rng.IntN(3) == 0 {
				p.OccurredAt = ptr(nowPlus(-rng.IntN(2000)))
			}
			if rng.IntN(4) == 0 {
				p.Note = ptr("izoh " + strconv.Itoa(step))
			}
			switch old.typ {
			case ledger.TypeExpense, ledger.TypeIncome:
				if rng.IntN(2) == 0 {
					next.acc = pick(accounts)
					next.accCur = m.cur[next.acc]
					p.AccountID = i64(next.acc)
				}
				if rng.IntN(3) == 0 {
					cats := expenseCats
					if old.typ == ledger.TypeIncome {
						cats = incomeCats
					}
					next.cat = pick(cats)
					p.CategoryID = i64(next.cat)
				}
				if rng.IntN(4) == 0 {
					p.MemberID = i64(pick(members))
				}
			case ledger.TypeTransfer:
				if rng.IntN(2) == 0 {
					next.acc = pick(accounts)
					p.AccountID = i64(next.acc)
				}
				if rng.IntN(2) == 0 {
					next.to = pick(accounts)
					p.ToAccountID = i64(next.to)
				}
				next.accCur, next.toCu = m.cur[next.acc], m.cur[next.to]
				giveTo := rng.IntN(3) == 0
				if giveTo {
					v := amount()
					p.ToAmountMinor = i64(v)
					next.toAmount = v
				}
				// The service's order: source currency, same account, then the
				// destination amount.
				switch {
				case next.accCur != old.accCur && p.AmountMinor == nil:
					wantErr = access.ErrCurrencyMismatch
				case next.acc == next.to:
					wantErr = &access.ValidationError{}
				case next.accCur == next.toCu:
					if giveTo && *p.ToAmountMinor != next.amount {
						wantErr = &access.ValidationError{}
					}
					next.toAmount = next.amount
				case !giveTo && next.toCu != old.toCu:
					wantErr = access.ErrCurrencyMismatch
				case !giveTo:
					next.toAmount = old.toAmount // in its unchanged currency
				}
			}
			if (old.typ == ledger.TypeExpense || old.typ == ledger.TypeIncome) &&
				next.accCur != old.accCur && p.AmountMinor == nil {
				wantErr = access.ErrCurrencyMismatch // a number never changes currency
			}
			if p.Empty() {
				p.Note = ptr("")
			}
			_, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, id, p)
			switch want := wantErr.(type) {
			case nil:
				if err != nil {
					t.Fatalf("step %d update %d (%+v) with %+v: %v", step, id, *old, p, err)
				}
				m.txs[id] = &next
				counts["update"]++
			case *access.ValidationError:
				var ve *access.ValidationError
				if !errors.As(err, &ve) {
					t.Fatalf("step %d update %d: want validation error, got %v", step, id, err)
				}
				counts["update rejected"]++
			default:
				if !errors.Is(err, want) {
					t.Fatalf("step %d update %d: want %v, got %v", step, id, want, err)
				}
				counts["update rejected"]++
			}

		case op < 92: // delete
			id := pick(txIDs())
			if err := f.svc.DeleteTransaction(ctx, f.user, f.hh, id); err != nil {
				t.Fatalf("step %d delete %d: %v", step, id, err)
			}
			delete(m.txs, id)
			counts["delete"]++

		default: // adjust
			acc := pick(accounts)
			target := rng.Int64N(10_000_000) - 2_000_000
			cur := m.balances()[acc]
			_, tr, err := f.svc.AdjustAccount(ctx, f.user, f.hh, acc, target, "")
			if err != nil {
				t.Fatalf("step %d adjust %d: %v", step, acc, err)
			}
			if (tr == nil) != (target == cur) {
				t.Fatalf("step %d adjust %d: tx %v for difference %d", step, acc, tr, target-cur)
			}
			if tr != nil {
				m.txs[tr.ID] = &mtx{typ: ledger.TypeAdjustment, amount: target - cur, acc: acc, accCur: m.cur[acc]}
			}
			counts["adjust"]++
		}

		got := f.balances()
		for a, want := range m.balances() {
			if got[a] != want {
				t.Fatalf("step %d: account %d (%s) balance %d, model %d", step, a, m.cur[a], got[a], want)
			}
		}
		if step%25 == 0 || step == steps-1 {
			f.checkInvariants("step " + strconv.Itoa(step))
		}
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM transactions WHERE household_id = $1", f.hh); n != int64(len(m.txs)) {
		t.Fatalf("transaction count %d, model %d", n, len(m.txs))
	}
	t.Logf("operations: %v", counts)
}
