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

// dmtx models a transaction of the debts model: its account effect and its
// debt delta.
type dmtx struct {
	typ      string
	amount   int64
	acc, to  int64
	cat      int64
	catKind  string
	member   int64
	debt     int64 // 0: none
	delta    int64
	internal bool
	fee      int64 // a transfer: its fee expense (0: none)
	parent   int64 // a fee: its transfer
}

// TestRandomizedDebtsAgainstModel extends the randomized ledger model with
// debts: random external movements (debt_out, debt_in, debt_charge,
// debt_opening), internal ones (transfers and expenses between members),
// transfers with a fee and moves of their source (the fee follows, or the
// move is refused for another currency), amount edits, moves between debts
// and deletions. After every step every account balance
// and every debt balance is checked against an in-memory model — including
// which writes must be refused (an external balance below zero, a currency
// mismatch). LEDGER_MODEL_SEED reproduces a failing run.
func TestRandomizedDebtsAgainstModel(t *testing.T) {
	seed := uint64(20261116)
	if s := os.Getenv("LEDGER_MODEL_SEED"); s != "" {
		v, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		seed = v
	}
	t.Logf("seed %d (set LEDGER_MODEL_SEED to reproduce)", seed)
	rng := rand.New(rand.NewPCG(seed, seed^0x51afd7ed558ccd))
	steps := 400
	if testing.Short() {
		steps = 100
	}
	f := newFixture(t, "UZS")
	ctx := context.Background()
	wife := f.addMember(newUser(t, f.st), "adult")
	kid := f.addMember(0, "child")
	owner := map[int64]int64{f.cash: f.member}
	cur := map[int64]string{f.cash: "UZS"}
	for _, a := range []struct {
		name, cur string
		owner     int64
	}{{"Karta", "UZS", f.member}, {"Xotin", "UZS", wife}, {"Bola", "UZS", kid}, {"Dollar", "USD", f.member}} {
		o := a.owner
		acc, err := f.svc.CreateAccount(ctx, f.user, f.hh, ledger.AccountCreate{Name: a.name, Type: "cash", Currency: a.cur, OwnerMemberID: &o})
		if err != nil {
			t.Fatal(err)
		}
		owner[acc.ID], cur[acc.ID] = o, a.cur
	}
	accounts := make([]int64, 0, len(cur))
	for a := range cur {
		accounts = append(accounts, a)
	}
	slices.Sort(accounts)
	var uzs []int64
	for _, a := range accounts {
		if cur[a] == "UZS" {
			uzs = append(uzs, a)
		}
	}
	// Starting balances (adjustments, outside the modelled transactions).
	base := map[int64]int64{}
	for _, a := range accounts {
		base[a] = 5_000_000
		if _, _, err := f.svc.AdjustAccount(ctx, f.user, f.hh, a, base[a], ""); err != nil {
			t.Fatal(err)
		}
	}
	dir := map[int64]string{}
	dcur := map[int64]string{}
	var external []int64
	for _, d := range []struct{ dir, cur string }{{ledger.DebtLent, "UZS"}, {ledger.DebtBorrowed, "UZS"}, {ledger.DebtLent, "USD"}, {ledger.DebtBorrowed, "USD"}} {
		dd, err := f.svc.CreateDebt(ctx, f.user, f.hh, ledger.DebtCreate{Direction: d.dir, Currency: d.cur, Counterparty: &ledger.CounterpartyInput{Name: ptr("K")}})
		if err != nil {
			t.Fatal(err)
		}
		dir[dd.ID], dcur[dd.ID] = d.dir, d.cur
		external = append(external, dd.ID)
	}
	expenseCats := []int64{f.cats["food"], f.cats["debt_writeoff"]}
	incomeCats := []int64{f.cats["salary"], f.cats["debt_forgiven"]}
	members := []int64{f.member, wife, kid}

	txs := map[int64]*dmtx{}
	pairs := map[int64]bool{}
	// The model's own sign rules (written from the contract, not the code).
	extDelta := func(typ, direction, catKind string, s int64) int64 {
		var d int64
		switch typ {
		case ledger.TypeDebtOpening: // the balance grows, whatever the direction
			return s
		case ledger.TypeDebtOut: // lent: we gave more
			d = s
		case ledger.TypeDebtIn: // lent: they paid back
			d = -s
		case ledger.TypeDebtCharge: // lent: write-off (expense) −, surcharge (income) +
			if catKind == "expense" {
				d = -s
			} else {
				d = s
			}
		}
		if direction == ledger.DebtBorrowed {
			d = -d
		}
		return d
	}
	// Positive: the higher member id (B) owes the lower one (A).
	intDelta := func(creditor, debtor, s int64) int64 {
		if creditor < debtor {
			return s
		}
		return -s
	}
	accBalances := func() map[int64]int64 {
		out := map[int64]int64{}
		for a, v := range base {
			out[a] = v
		}
		for _, x := range txs {
			switch x.typ {
			case ledger.TypeDebtOut, ledger.TypeExpense:
				out[x.acc] -= x.amount
			case ledger.TypeDebtIn:
				out[x.acc] += x.amount
			case ledger.TypeTransfer:
				out[x.acc] -= x.amount
				out[x.to] += x.amount
			}
		}
		return out
	}
	debtBalances := func() map[int64]int64 {
		out := map[int64]int64{}
		for _, d := range external {
			out[d] = 0
		}
		for d := range pairs {
			out[d] = 0
		}
		for _, x := range txs {
			if x.debt != 0 {
				out[x.debt] += x.delta
			}
		}
		return out
	}
	// wouldBe: the debt balances if txs[id] were replaced by next (nil: removed).
	wouldBe := func(id int64, next *dmtx) map[int64]int64 {
		old, had := txs[id]
		if next == nil {
			delete(txs, id)
		} else {
			txs[id] = next
		}
		out := debtBalances()
		if had {
			txs[id] = old
		} else {
			delete(txs, id)
		}
		return out
	}
	negativeExternal := func(b map[int64]int64) bool {
		for _, d := range external {
			if b[d] < 0 {
				return true
			}
		}
		return false
	}
	ids := func(pred func(*dmtx) bool) []int64 {
		out := []int64{}
		for id, x := range txs {
			if pred(x) {
				out = append(out, id)
			}
		}
		slices.Sort(out)
		return out
	}
	pick := func(xs []int64) int64 { return xs[rng.IntN(len(xs))] }
	amount := func() int64 { return 1 + rng.Int64N(200_000) }
	isOutOfRange := func(err error) bool {
		var ve *access.ValidationError
		if !errors.As(err, &ve) {
			return false
		}
		for _, r := range ve.Fields {
			if r == access.ReasonOutOfRange {
				return true
			}
		}
		return false
	}
	counts := map[string]int{}

	for step := range steps {
		op := rng.IntN(100)
		switch {
		case op < 35: // external movement
			d := pick(external)
			x := &dmtx{amount: amount(), debt: d}
			in := ledger.NewTransaction{AmountMinor: x.amount, DebtID: d}
			switch rng.IntN(4) {
			case 0:
				x.typ = ledger.TypeDebtOut
			case 1:
				x.typ = ledger.TypeDebtIn
			case 2:
				x.typ = ledger.TypeDebtOpening
			default:
				x.typ = ledger.TypeDebtCharge
				if rng.IntN(2) == 0 {
					x.cat, x.catKind = pick(expenseCats), "expense"
				} else {
					x.cat, x.catKind = pick(incomeCats), "income"
				}
				in.CategoryID = x.cat
			}
			in.Type = x.typ
			mismatch := false
			if x.typ != ledger.TypeDebtCharge && x.typ != ledger.TypeDebtOpening {
				x.acc = pick(accounts)
				in.AccountID = x.acc
				mismatch = cur[x.acc] != dcur[d]
			}
			x.delta = extDelta(x.typ, dir[d], x.catKind, x.amount)
			tr, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, in)
			switch {
			case mismatch:
				if !errors.Is(err, access.ErrCurrencyMismatch) {
					t.Fatalf("step %d: want currency mismatch, got %v", step, err)
				}
				counts["external refused (currency)"]++
			case negativeExternal(wouldBe(-1, x)):
				if !isOutOfRange(err) {
					t.Fatalf("step %d: %s %d on %s debt %d (balance %d): want out_of_range, got %v", step, x.typ, x.amount, dir[d], d, debtBalances()[d], err)
				}
				counts["external refused (balance)"]++
			default:
				if err != nil {
					t.Fatalf("step %d: create %+v: %v", step, in, err)
				}
				if *tr.DebtDeltaMinor != x.delta {
					t.Fatalf("step %d: delta %d, model %d", step, *tr.DebtDeltaMinor, x.delta)
				}
				txs[tr.ID] = x
				counts["external"]++
			}

		case op < 48: // internal: a transfer between members, or an expense paid for another
			x := &dmtx{amount: amount(), internal: true}
			in := ledger.NewTransaction{AmountMinor: x.amount, InternalDebt: ledger.InternalLend}
			var creditor, debtor int64
			if rng.IntN(3) > 0 {
				x.typ, x.acc = ledger.TypeTransfer, pick(uzs)
				for x.to = pick(uzs); owner[x.to] == owner[x.acc]; x.to = pick(uzs) {
				}
				if rng.IntN(2) == 0 {
					in.InternalDebt = ledger.InternalRepay
				}
				in.ToAccountID = x.to
				creditor, debtor = owner[x.acc], owner[x.to]
			} else {
				x.typ, x.acc, x.cat = ledger.TypeExpense, pick(uzs), f.cats["food"]
				for x.member = pick(members); x.member == owner[x.acc]; x.member = pick(members) {
				}
				in.CategoryID, in.MemberID = x.cat, &x.member
				creditor, debtor = owner[x.acc], x.member
			}
			in.Type, in.AccountID = x.typ, x.acc
			x.delta = intDelta(creditor, debtor, x.amount)
			tr, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, in)
			if err != nil {
				t.Fatalf("step %d: internal %+v: %v", step, in, err)
			}
			if tr.DebtID == nil || *tr.DebtDeltaMinor != x.delta {
				t.Fatalf("step %d: internal %+v → %+v, model delta %d", step, in, tr, x.delta)
			}
			x.debt = *tr.DebtID
			pairs[x.debt] = true
			txs[tr.ID] = x
			counts["internal"]++

		case op < 55: // a transfer with a fee (fee: an expense on the source, linked)
			x := &dmtx{typ: ledger.TypeTransfer, amount: amount(), acc: pick(uzs)}
			for x.to = pick(uzs); x.to == x.acc; x.to = pick(uzs) {
			}
			fee := &dmtx{typ: ledger.TypeExpense, amount: 1 + rng.Int64N(5_000), acc: x.acc, cat: f.cats["fees"]}
			tr, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{
				Type: x.typ, AmountMinor: x.amount, AccountID: x.acc, ToAccountID: x.to, FeeMinor: fee.amount,
			})
			if err != nil {
				t.Fatalf("step %d: transfer with fee: %v", step, err)
			}
			var feeID int64
			if err := f.st.Pool.QueryRow(ctx, "SELECT id FROM transactions WHERE related_id = $1", tr.ID).Scan(&feeID); err != nil {
				t.Fatalf("step %d: fee row: %v", step, err)
			}
			x.fee, fee.parent = feeID, tr.ID
			txs[tr.ID], txs[feeID] = x, fee
			counts["fee transfer"]++

		case op < 60: // move the source of a transfer with a fee
			cands := ids(func(x *dmtx) bool { return x.typ == ledger.TypeTransfer && !x.internal && x.fee != 0 })
			if len(cands) == 0 {
				break
			}
			id := pick(cands)
			x := txs[id]
			src := pick(accounts)
			if src == x.to || src == x.acc {
				break
			}
			fee := txs[x.fee]
			follows := fee.acc == x.acc
			if cur[src] != "UZS" {
				if !follows {
					break // would succeed as a cross-currency transfer: not modelled
				}
				// The destination is in UZS: a cross-currency move names both amounts.
				_, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, id, ledger.TransactionPatch{AccountID: &src, AmountMinor: i64(x.amount), ToAmountMinor: i64(x.amount)})
				var ve *access.ValidationError
				if !errors.As(err, &ve) || ve.Fields["accountId"] != ledger.ReasonFeeCurrency {
					t.Fatalf("step %d: move %d to %s source: want fee_currency, got %v", step, id, cur[src], err)
				}
				counts["source move refused (fee currency)"]++
				break
			}
			if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, id, ledger.TransactionPatch{AccountID: &src}); err != nil {
				t.Fatalf("step %d: move source of %d: %v", step, id, err)
			}
			if follows {
				fee.acc = src
			}
			x.acc = src
			counts["source move"]++

		case op < 75: // change the amount
			if len(txs) == 0 {
				break
			}
			id := pick(ids(func(*dmtx) bool { return true }))
			old := txs[id]
			next := *old
			next.amount = amount()
			if old.internal {
				next.delta = old.delta / old.amount * next.amount // the sign stays
			} else {
				next.delta = extDelta(old.typ, dir[old.debt], old.catKind, next.amount)
			}
			_, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, id, ledger.TransactionPatch{AmountMinor: &next.amount})
			if negativeExternal(wouldBe(id, &next)) {
				if !isOutOfRange(err) {
					t.Fatalf("step %d: update %d to %d: want out_of_range, got %v", step, id, next.amount, err)
				}
				counts["update refused"]++
				break
			}
			if err != nil {
				t.Fatalf("step %d: update %d (%+v) to %d: %v", step, id, *old, next.amount, err)
			}
			txs[id] = &next
			counts["update"]++

		case op < 85: // move an external movement to another debt of its currency
			cands := ids(func(x *dmtx) bool { return !x.internal && x.debt != 0 })
			if len(cands) == 0 {
				break
			}
			id := pick(cands)
			old := txs[id]
			to := pick(external)
			if dcur[to] != dcur[old.debt] || to == old.debt {
				break
			}
			next := *old
			next.debt, next.delta = to, extDelta(old.typ, dir[to], old.catKind, old.amount)
			_, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, id, ledger.TransactionPatch{DebtID: &to})
			if negativeExternal(wouldBe(id, &next)) {
				if !isOutOfRange(err) {
					t.Fatalf("step %d: move %d to %d: want out_of_range, got %v", step, id, to, err)
				}
				counts["move refused"]++
				break
			}
			if err != nil {
				t.Fatalf("step %d: move %d to %d: %v", step, id, to, err)
			}
			txs[id] = &next
			counts["move"]++

		default: // delete
			if len(txs) == 0 {
				break
			}
			id := pick(ids(func(*dmtx) bool { return true }))
			err := f.svc.DeleteTransaction(ctx, f.user, f.hh, id)
			if negativeExternal(wouldBe(id, nil)) {
				if !isOutOfRange(err) {
					t.Fatalf("step %d: delete %d: want out_of_range, got %v", step, id, err)
				}
				counts["delete refused"]++
				break
			}
			if err != nil {
				t.Fatalf("step %d: delete %d: %v", step, id, err)
			}
			x := txs[id]
			delete(txs, id)
			if x.fee != 0 {
				delete(txs, x.fee) // the fee goes with its transfer
			}
			if p := txs[x.parent]; x.parent != 0 && p != nil {
				p.fee = 0
			}
			counts["delete"]++
		}

		got := f.balances()
		for a, want := range accBalances() {
			if got[a] != want {
				t.Fatalf("step %d: account %d (%s) balance %d, model %d", step, a, cur[a], got[a], want)
			}
		}
		for d, want := range debtBalances() {
			if b := f.debt(d).BalanceMinor; b != want {
				t.Fatalf("step %d: debt %d balance %d, model %d", step, d, b, want)
			}
		}
		if step%25 == 0 || step == steps-1 {
			f.checkInvariants("step " + strconv.Itoa(step))
		}
	}
	for _, k := range []string{"external", "internal", "update", "move", "delete", "external refused (balance)",
		"fee transfer", "source move", "source move refused (fee currency)"} {
		if counts[k] == 0 {
			t.Fatalf("the run did not exercise %q: %v", k, counts)
		}
	}
	t.Logf("operations: %v", counts)
}
