package ledger_test

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// frequentNow is the service clock of the quick-entry tests: the window is
// computed from it, never from the real date.
var frequentNow = time.Date(2026, 6, 15, 9, 0, 0, 0, time.UTC)

// frequentFixture is a household whose service runs on a clock the test moves.
func frequentFixture(t *testing.T) (*fx, *time.Time) {
	f := newFixture(t, "UZS")
	now := frequentNow
	f.svc.Now = func() time.Time { return now }
	return f, &now
}

func daysAgo(now time.Time, d int) *time.Time {
	v := now.AddDate(0, 0, -d)
	return &v
}

// spendAt records an expense of the owner at a given time.
func (f *fx) spendAt(cat, acc int64, at *time.Time) ledger.Transaction {
	f.t.Helper()
	return f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1_000, AccountID: acc, CategoryID: cat, OccurredAt: at})
}

func (f *fx) frequent(user int64) []ledger.FrequentExpense {
	f.t.Helper()
	items, err := f.svc.FrequentExpenses(context.Background(), user, f.hh)
	if err != nil {
		f.t.Fatalf("frequent expenses: %v", err)
	}
	if items == nil {
		f.t.Fatal("frequent expenses: nil list")
	}
	return items
}

type pair struct{ cat, acc, count int64 }

func expectFrequent(t *testing.T, what string, got []ledger.FrequentExpense, want ...pair) {
	t.Helper()
	g := make([]pair, len(got))
	for i, it := range got {
		g[i] = pair{it.CategoryID, it.AccountID, int64(it.Count)}
	}
	if fmt.Sprint(g) != fmt.Sprint(want) {
		t.Fatalf("%s:\n got  %v\n want %v", what, g, want)
	}
}

// Ranking: count, then the latest use, then category id, then account id; a
// pair seen once is no habit; at most six.
func TestFrequentExpensesRanking(t *testing.T) {
	f, now := frequentFixture(t)
	card := f.account("Karta", "card", "UZS", 0).ID
	c := f.cats
	at := func(d int) *time.Time { return daysAgo(*now, d) }
	for d := 1; d <= 4; d++ {
		f.spendAt(c["food"], f.cash, at(d))
	}
	for _, d := range []int{5, 20, 30} { // three, latest 5 days ago: before transport
		f.spendAt(c["cafe"], f.cash, at(d))
	}
	for _, d := range []int{10, 11, 12} {
		f.spendAt(c["transport"], card, at(d))
	}
	// Three pairs of two, all last used at the very same instant: the ids decide.
	for _, p := range []struct{ cat, acc int64 }{{c["household"], f.cash}, {c["household"], card}, {c["clothes"], f.cash}} {
		f.spendAt(p.cat, p.acc, at(40))
		f.spendAt(p.cat, p.acc, at(45))
	}
	// Two more pairs of two, used longer ago: past the six.
	f.spendAt(c["food"], card, at(50))
	f.spendAt(c["food"], card, at(60))
	f.spendAt(c["kids"], card, at(70))
	f.spendAt(c["kids"], card, at(80))
	f.spendAt(c["health"], f.cash, at(2)) // once: not a habit

	tied := []pair{{c["household"], f.cash, 2}, {c["household"], card, 2}, {c["clothes"], f.cash, 2}}
	slices.SortFunc(tied, func(a, b pair) int { return cmp.Or(cmp.Compare(a.cat, b.cat), cmp.Compare(a.acc, b.acc)) })
	want := append([]pair{{c["food"], f.cash, 4}, {c["cafe"], f.cash, 3}, {c["transport"], card, 3}}, tied...)
	if len(want) != ledger.FrequentMaxItems {
		t.Fatalf("the test expects exactly %d items", ledger.FrequentMaxItems)
	}
	expectFrequent(t, "ranking", f.frequent(f.user), want...)

	// Used once more, transport catches up with food and, used later, passes it.
	f.spendAt(c["transport"], card, at(0))
	got := f.frequent(f.user)
	expectFrequent(t, "transport used now", got[:3], pair{c["transport"], card, 4}, pair{c["food"], f.cash, 4}, pair{c["cafe"], f.cash, 3})
}

// The window is the 90 days up to the service's now, both ends included; a
// future-dated expense counts once its time has come.
func TestFrequentExpensesWindow(t *testing.T) {
	f, now := frequentFixture(t)
	c := f.cats
	edge := now.AddDate(0, 0, -ledger.FrequentWindowDays)
	justOut := edge.Add(-time.Second)
	recent := now.Add(-time.Hour)
	soon := now.Add(time.Hour)
	f.spendAt(c["food"], f.cash, &edge)
	f.spendAt(c["food"], f.cash, &recent)
	f.spendAt(c["transport"], f.cash, &justOut)
	f.spendAt(c["transport"], f.cash, &recent)
	f.spendAt(c["cafe"], f.cash, &soon)
	f.spendAt(c["cafe"], f.cash, &recent)
	expectFrequent(t, "now", f.frequent(f.user), pair{c["food"], f.cash, 2})

	*now = now.Add(2 * time.Hour) // the edge leaves the window, the future one enters it
	expectFrequent(t, "two hours later", f.frequent(f.user), pair{c["cafe"], f.cash, 2})

	*now = now.AddDate(1, 0, 0)
	expectFrequent(t, "a year later", f.frequent(f.user))
}

// Only expenses the caller recorded (created_by), whoever they were for.
func TestFrequentExpensesOwnOnly(t *testing.T) {
	f, now := frequentFixture(t)
	ctx := context.Background()
	c := f.cats
	wifeUser := newUser(t, f.st)
	wife := f.addMember(wifeUser, "adult")
	for d := 1; d <= 3; d++ {
		if _, _, err := f.svc.CreateTransaction(ctx, wifeUser, f.hh, ledger.NewTransaction{
			Type: ledger.TypeExpense, AmountMinor: 500, AccountID: f.cash, CategoryID: c["food"], OccurredAt: daysAgo(*now, d),
		}); err != nil {
			t.Fatal(err)
		}
	}
	f.spendAt(c["food"], f.cash, daysAgo(*now, 4))
	f.spendAt(c["food"], f.cash, daysAgo(*now, 5))
	for d := 1; d <= 2; d++ { // the owner records the wife's shopping: still the owner's habit
		f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 700, AccountID: f.cash, CategoryID: c["clothes"],
			MemberID: &wife, OccurredAt: daysAgo(*now, d)})
	}
	expectFrequent(t, "owner", f.frequent(f.user), pair{c["clothes"], f.cash, 2}, pair{c["food"], f.cash, 2})
	expectFrequent(t, "wife", f.frequent(wifeUser), pair{c["food"], f.cash, 3})
}

// Excluded: secret (the author's own too), fees, utility, recurring and debt
// links, system-source transactions, archived categories and accounts;
// income and transfers are not expenses.
func TestFrequentExpensesExclusions(t *testing.T) {
	f, now := frequentFixture(t)
	ctx := context.Background()
	c := f.cats
	card := f.account("Karta", "card", "UZS", 0).ID
	twice := func(fn func(d int)) { fn(1); fn(2) }
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.st.Pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}

	// The control: an ordinary habit.
	twice(func(d int) { f.spendAt(c["food"], f.cash, daysAgo(*now, d)) })

	// Secret gifts by the owner (sealed until next week).
	until := time.Date(2026, 6, 22, 0, 0, 0, 0, time.UTC)
	twice(func(d int) {
		tr := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 900, AccountID: f.cash, CategoryID: c["gifts"],
			OccurredAt: daysAgo(*now, d), SecretUntil: &until})
		if !tr.Secret {
			t.Fatalf("not sealed: %+v", tr)
		}
	})
	// Transfers with a fee: the fee is a linked expense in "fees" from the cash.
	twice(func(d int) {
		f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 5_000, AccountID: f.cash, ToAccountID: card,
			FeeMinor: 50, OccurredAt: daysAgo(*now, d)})
	})
	// Utility payments.
	prop := scalar(t, f.st, "INSERT INTO properties (household_id, name) VALUES ($1, 'Uy') RETURNING id", f.hh)
	svc := scalar(t, f.st, `INSERT INTO utility_services (household_id, property_id, kind, name, currency)
		VALUES ($1, $2, 'electricity', 'Svet', 'UZS') RETURNING id`, f.hh, prop)
	twice(func(d int) {
		f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 800, AccountID: f.cash, CategoryID: c["utilities"],
			UtilityServiceID: svc, OccurredAt: daysAgo(*now, d)})
	})
	// Payments of a recurring rule (each pays its next due date).
	rule := scalar(t, f.st, `INSERT INTO recurring_rules (household_id, title, kind, currency, category_id, member_id,
		frequency, day_of_month, next_due_on, created_by)
		VALUES ($1, 'Internet', 'expense', 'UZS', $2, $3, 'monthly', 5, '2026-05-05', $3) RETURNING id`, f.hh, c["telecom"], f.member)
	twice(func(d int) {
		tr := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 600, AccountID: f.cash, CategoryID: c["telecom"],
			RecurringRuleID: rule, OccurredAt: daysAgo(*now, d)})
		if tr.RecurringRuleID == nil {
			t.Fatalf("not linked to the rule: %+v", tr)
		}
	})
	// Paid for another member as an internal loan (debt link).
	m2 := f.addMember(0, "adult")
	twice(func(d int) {
		tr := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 300, AccountID: f.cash, CategoryID: c["kids"],
			MemberID: &m2, InternalDebt: ledger.InternalLend, OccurredAt: daysAgo(*now, d)})
		if tr.DebtID == nil {
			t.Fatalf("not linked to a debt: %+v", tr)
		}
	})
	// Written by the system.
	var system []int64
	twice(func(d int) { system = append(system, f.spendAt(c["education"], f.cash, daysAgo(*now, d)).ID) })
	exec("UPDATE transactions SET source = 'system' WHERE id = ANY($1)", system)
	// An archived category; an archived account.
	twice(func(d int) { f.spendAt(c["charity"], f.cash, daysAgo(*now, d)) })
	exec("UPDATE categories SET archived_at = now() WHERE id = $1", c["charity"])
	old := f.account("Eski karta", "card", "UZS", 0).ID
	twice(func(d int) { f.spendAt(c["beauty"], old, daysAgo(*now, d)) })
	exec("UPDATE accounts SET archived_at = now() WHERE id = $1", old)
	// Income and plain transfers.
	twice(func(d int) {
		f.create(ledger.NewTransaction{Type: ledger.TypeIncome, AmountMinor: 9_000, AccountID: card, CategoryID: c["salary"], OccurredAt: daysAgo(*now, d)})
		f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 100, AccountID: card, ToAccountID: f.cash, OccurredAt: daysAgo(*now, d)})
	})

	expectFrequent(t, "only the control", f.frequent(f.user), pair{c["food"], f.cash, 2})

	// Unarchived, the category and the account count again: the archive is
	// the reason, not the history. The secret category is left out by its
	// key, archived or not.
	secret := scalar(t, f.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = $2", f.hh, ledger.SystemKeySecret)
	exec("UPDATE categories SET archived_at = NULL WHERE id = ANY($1)", []int64{c["charity"], secret})
	exec("UPDATE accounts SET archived_at = NULL WHERE id = $1", old)
	want := []pair{{c["food"], f.cash, 2}, {c["charity"], f.cash, 2}, {c["beauty"], old, 2}} // all last used at the same instant
	slices.SortFunc(want, func(a, b pair) int { return cmp.Or(cmp.Compare(a.cat, b.cat), cmp.Compare(a.acc, b.acc)) })
	expectFrequent(t, "unarchived", f.frequent(f.user), want...)
}

// A viewer is refused; a stranger does not see the household.
func TestFrequentExpensesAccess(t *testing.T) {
	f, _ := frequentFixture(t)
	ctx := context.Background()
	viewer := newUser(t, f.st)
	f.addMember(viewer, "viewer")
	if _, err := f.svc.FrequentExpenses(ctx, viewer, f.hh); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("viewer: %v", err)
	}
	if _, err := f.svc.FrequentExpenses(ctx, newUser(t, f.st), f.hh); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("stranger: %v", err)
	}
	proxy := newUser(t, f.st)
	f.addMember(proxy, "proxy")
	if items, err := f.svc.FrequentExpenses(ctx, proxy, f.hh); err != nil || items == nil || len(items) != 0 {
		t.Fatalf("proxy: %+v %v", items, err)
	}
}
