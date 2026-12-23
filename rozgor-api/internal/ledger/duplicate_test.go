package ledger_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

func (f *fx) similar(user int64, q ledger.DuplicateQuery) int64 {
	f.t.Helper()
	ids, err := f.svc.PossibleDuplicates(context.Background(), user, f.hh, []ledger.DuplicateQuery{q})
	if err != nil {
		f.t.Fatalf("possible duplicates: %v", err)
	}
	return ids[0]
}

// The rule of duplicate.go, edge by edge: which entry is taken for the
// drafted operation. The household is in Asia/Tashkent (UTC+5).
func TestPossibleDuplicateRule(t *testing.T) {
	f := newFixture(t, "UZS")
	card, card2 := f.account("Humo", "card", "UZS", 0), f.account("Uzcard", "card", "UZS", 0)
	op := time.Date(2026, 11, 15, 9, 32, 0, 0, time.UTC)        // 14:32 in Tashkent
	midnight := time.Date(2026, 11, 14, 19, 0, 0, 0, time.UTC)  // the start of its day there
	justAfter := time.Date(2026, 11, 14, 19, 2, 0, 0, time.UTC) // 00:02 of that day
	bank := func(b int64) *int64 { return &b }
	base := ledger.DuplicateQuery{Type: ledger.TypeExpense, AmountMinor: 500_000, Currency: "UZS", At: op}
	with := func(edit func(q *ledger.DuplicateQuery)) ledger.DuplicateQuery {
		q := base
		edit(&q)
		return q
	}
	for _, c := range []struct {
		name  string
		at    time.Time // of the entry
		bank  *int64    // the bank's balance on it
		q     ledger.DuplicateQuery
		found bool
	}{
		{"same moment", op, nil, base, true},
		{"start of the day", midnight, nil, base, true},
		{"the evening before", midnight.Add(-time.Second), nil, base, false},
		{"typed that night", op.Add(10 * time.Hour), nil, base, true},
		{"24 hours later", op.Add(24 * time.Hour), nil, base, true},
		{"later than that", op.Add(24*time.Hour + time.Second), nil, base, false},
		{"minutes before midnight", justAfter.Add(-5 * time.Minute), nil, with(func(q *ledger.DuplicateQuery) { q.At = justAfter }), true},
		{"further before midnight", justAfter.Add(-5*time.Minute - time.Second), nil, with(func(q *ledger.DuplicateQuery) { q.At = justAfter }), false},

		{"another amount", op, nil, with(func(q *ledger.DuplicateQuery) { q.AmountMinor++ }), false},
		{"another type", op, nil, with(func(q *ledger.DuplicateQuery) { q.Type = ledger.TypeIncome }), false},
		{"another currency", op, nil, with(func(q *ledger.DuplicateQuery) { q.Currency = "USD" }), false},

		{"the bank's other operation", op.Add(time.Hour), bank(100), with(func(q *ledger.DuplicateQuery) { q.BalanceAfterMinor = bank(200) }), false},
		{"the bank's same operation", op.Add(time.Hour), bank(200), with(func(q *ledger.DuplicateQuery) { q.BalanceAfterMinor = bank(200) }), true},
		{"an entry of the bank's, a draft without a balance", op.Add(time.Hour), bank(100), base, false},
		{"another balance minutes away", op.Add(5 * time.Minute), bank(100), with(func(q *ledger.DuplicateQuery) { q.BalanceAfterMinor = bank(200) }), true},
		{"another balance beyond them", op.Add(5*time.Minute + time.Second), bank(100), with(func(q *ledger.DuplicateQuery) { q.BalanceAfterMinor = bank(200) }), false},
		{"by hand, a draft with a balance", op.Add(time.Hour), nil, with(func(q *ledger.DuplicateQuery) { q.BalanceAfterMinor = bank(200) }), true},
	} {
		in := ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 500_000, AccountID: card.ID, CategoryID: f.cats["food"], OccurredAt: &c.at}
		if c.bank != nil {
			in.StatedBalanceMinor, in.StatedBalanceSource = c.bank, ledger.BalanceSourceBank
		}
		tx := f.create(in)
		want := int64(0)
		if c.found {
			want = tx.ID
		}
		if got := f.similar(f.user, c.q); got != want {
			t.Errorf("%s: %d, want %d", c.name, got, want)
		}
		if err := f.svc.DeleteTransaction(context.Background(), f.user, f.hh, tx.ID); err != nil {
			t.Fatal(err)
		}
	}

	// Several: the draft's account first, then the nearest; entries the user
	// has seen (After) or that are other operations (Except) do not count.
	spend := func(acc int64, at time.Time) int64 {
		return f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 500_000, AccountID: acc, CategoryID: f.cats["food"], OccurredAt: &at}).ID
	}
	far, near, other := spend(card.ID, op.Add(2*time.Hour)), spend(card.ID, op.Add(time.Hour)), spend(card2.ID, op)
	for name, c := range map[string]struct {
		q    ledger.DuplicateQuery
		want int64
	}{
		"nearest":         {base, other},
		"on the account":  {with(func(q *ledger.DuplicateQuery) { q.AccountID = &card.ID }), near},
		"after the first": {with(func(q *ledger.DuplicateQuery) { q.AccountID, q.After = &card.ID, far }), near},
		"after two":       {with(func(q *ledger.DuplicateQuery) { q.AccountID, q.After = &card.ID, near }), other},
		"after the last":  {with(func(q *ledger.DuplicateQuery) { q.After = other }), 0},
		"except two":      {with(func(q *ledger.DuplicateQuery) { q.Except = []int64{other, near} }), far},
	} {
		if got := f.similar(f.user, c.q); got != c.want {
			t.Errorf("%s: %d, want %d", name, got, c.want)
		}
	}
}

// A draft that is recorded already needs no warning: recording it again finds
// its own entry. A receipt is compared only with entries without one.
func TestPossibleDuplicateOwnKeys(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	at := time.Date(2026, 11, 15, 9, 32, 0, 0, time.UTC)
	text := "Oplata 5 000 UZS\n📍 NON\n💳 HUMOCARD *1234\n15.11.2026 14:32"
	d, err := f.svc.DraftBankMessage(ctx, f.user, f.hh, text)
	if err != nil {
		t.Fatal(err)
	}
	q := ledger.DuplicateQuery{Type: ledger.TypeExpense, AmountMinor: 500_000, Currency: "UZS", At: at, ClientID: d.ClientID}
	in := ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 500_000, AccountID: f.cash, CategoryID: f.cats["food"], OccurredAt: &at}
	hand := f.create(in)
	if got := f.similar(f.user, q); got != hand.ID {
		t.Fatalf("by hand: %d", got)
	}
	in.ClientID = d.ClientID
	f.create(in)
	if got := f.similar(f.user, q); got != 0 {
		t.Fatalf("recorded already, yet a warning about %d", got)
	}

	f2 := newFixture(t, "UZS")
	in = ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 500_000, AccountID: f2.cash, CategoryID: f2.cats["food"], OccurredAt: &at, ReceiptRef: "UZ1:1:20261115143205:1"}
	f2.create(in)
	q = ledger.DuplicateQuery{Type: ledger.TypeExpense, AmountMinor: 500_000, Currency: "UZS", At: at}
	if got := f2.similar(f2.user, q); got == 0 {
		t.Fatal("a bank message does not see the receipt's entry")
	}
	q.ReceiptRef = "UZ1:2:20261115143305:1"
	if got := f2.similar(f2.user, q); got != 0 {
		t.Fatalf("another receipt taken for this one: %d", got)
	}
	in.ReceiptRef, in.OccurredAt = "", &at
	plain := f2.create(in)
	if got := f2.similar(f2.user, q); got != plain.ID {
		t.Fatalf("an entry without a receipt: %d, want %d", got, plain.ID)
	}
	q.ReceiptRef = "UZ1:1:20261115143205:1"
	if got := f2.similar(f2.user, q); got != 0 {
		t.Fatalf("a recorded receipt, yet a warning about %d", got)
	}
}

// Everyone looks only where they may write and see.
func TestPossibleDuplicateIsolation(t *testing.T) {
	f, kidUser, _, wallet := childFx(t)
	ctx := context.Background()
	at := time.Date(2026, 11, 15, 9, 32, 0, 0, time.UTC)
	q := ledger.DuplicateQuery{Type: ledger.TypeExpense, AmountMinor: 500_000, Currency: "UZS", At: at}
	in := ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 500_000, AccountID: f.cash, CategoryID: f.cats["food"], OccurredAt: &at}
	f.create(in)
	if got := f.similar(kidUser, q); got != 0 {
		t.Fatalf("a child learned of its parent's entry %d", got)
	}
	in.AccountID = wallet
	own := f.create(in)
	if got := f.similar(kidUser, q); got != own.ID {
		t.Fatalf("the child's wallet: %d, want %d", got, own.ID)
	}
	stranger, viewer := newUser(t, f.st), newUser(t, f.st)
	f.addMember(viewer, "viewer")
	if _, err := f.svc.PossibleDuplicates(ctx, stranger, f.hh, []ledger.DuplicateQuery{q}); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("a stranger: %v", err)
	}
	if _, err := f.svc.PossibleDuplicates(ctx, viewer, f.hh, []ledger.DuplicateQuery{q}); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("a viewer: %v", err)
	}
	other := newFixture(t, "UZS")
	if got := other.similar(other.user, q); got != 0 {
		t.Fatalf("another household's entry %d", got)
	}
}
