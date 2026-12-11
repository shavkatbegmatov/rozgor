package circle

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// TestFrequentExpensesSkipCirclePayments: paying a utility shared in the
// circle writes a plain «Ota-onaga yordam» expense in the payer's ledger. The
// quick-entry list (ledger.FrequentExpenses) must not offer it as a button —
// a tap would record an expense the service household never sees as paid —
// even after the payer has left the circle and can no longer read the
// payment rows. Plain expenses in the same category and account still count.
func TestFrequentExpensesSkipCirclePayments(t *testing.T) {
	s := newShared(t)
	ctx := context.Background()
	l := &ledger.Service{Store: s.st, Now: func() time.Time { return s.clock }}
	shareID := *s.share(s.gas).ShareID
	for _, period := range []time.Time{s.periodNov, s.periodOct} {
		p := period
		if _, created, err := s.svc.PaySharedUtility(ctx, s.owner["B"], s.circle, shareID, UtilityPaymentCreate{
			FromHouseholdID: s.hh["B"], AmountMinor: 250_000, AccountID: s.cashB, Period: &p,
		}); err != nil || !created {
			t.Fatalf("pay %s: %v (created %v)", p.Format("2006-01"), err, created)
		}
	}
	_, help := s.parentsHelp(s.hh["B"])
	if help == 0 {
		t.Fatal("no «Ota-onaga yordam» category in B")
	}
	frequent := func(what string) string {
		t.Helper()
		items, err := l.FrequentExpenses(ctx, s.owner["B"], s.hh["B"])
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		return fmt.Sprint(items)
	}
	if got := frequent("circle payments only"); got != "[]" {
		t.Fatalf("circle payments became a button: %s", got)
	}

	// Plain help to the parents from the same account is an ordinary habit.
	for d := 1; d <= 2; d++ {
		at := s.clock.AddDate(0, 0, -d)
		if _, _, err := l.CreateTransaction(ctx, s.owner["B"], s.hh["B"], ledger.NewTransaction{
			Type: ledger.TypeExpense, AmountMinor: 100_000, AccountID: s.cashB, CategoryID: help, OccurredAt: &at,
		}); err != nil {
			t.Fatal(err)
		}
	}
	want := fmt.Sprint([]ledger.FrequentExpense{{CategoryID: help, AccountID: s.cashB, Count: 2}})
	if got := frequent("with plain help"); got != want {
		t.Fatalf("plain help: got %s, want %s", got, want)
	}

	// Out of the circle, B no longer reads the payment rows; the expenses stay
	// and must still not count.
	if err := s.svc.Leave(ctx, s.owner["B"], s.circle, s.hh["B"]); err != nil {
		t.Fatalf("leave: %v", err)
	}
	if got := frequent("after leaving"); got != want {
		t.Fatalf("after leaving the circle: got %s, want %s", got, want)
	}
}
