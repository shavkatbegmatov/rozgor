package ledger_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

func TestClientIDIdempotency(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	in := ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 100, AccountID: f.cash, CategoryID: f.cats["food"],
		ClientID: "6f1c2b9a-3d4e-4f50-8a61-7b8c9d0e1f2a"}
	first, created, err := f.svc.CreateTransaction(ctx, f.user, f.hh, in)
	if err != nil || !created {
		t.Fatal(err)
	}
	in.Note = "qayta" // an identical retry (note, time and member may differ) returns the original
	again, created, err := f.svc.CreateTransaction(ctx, f.user, f.hh, in)
	if err != nil || created || again.ID != first.ID || again.AmountMinor != 100 || again.Note != "" {
		t.Fatalf("repeat: %+v created=%v err=%v", again, created, err)
	}
	// An edited retry under the same key is a conflict (and writes nothing).
	for name, edit := range map[string]func(*ledger.NewTransaction){
		"amount":   func(n *ledger.NewTransaction) { n.AmountMinor = 999 },
		"category": func(n *ledger.NewTransaction) { n.CategoryID = f.cats["cafe"] },
		"type":     func(n *ledger.NewTransaction) { n.Type, n.CategoryID = ledger.TypeIncome, f.cats["salary"] },
		"account":  func(n *ledger.NewTransaction) { n.AccountID = f.account("K", "card", "", 0).ID },
		"transfer": func(n *ledger.NewTransaction) {
			n.Type, n.CategoryID, n.ToAccountID = ledger.TypeTransfer, 0, f.account("T", "card", "", 0).ID
		},
	} {
		edited := in
		edit(&edited)
		stored, created, err := f.svc.CreateTransaction(ctx, f.user, f.hh, edited)
		if !errors.Is(err, access.ErrConflict) || created || stored.ID != first.ID {
			t.Fatalf("edited retry (%s): %+v created=%v err=%v", name, stored, created, err)
		}
	}
	// The key is per author: another member of the household may use it.
	adult := newUser(t, f.st)
	f.addMember(adult, "adult")
	theirs, created, err := f.svc.CreateTransaction(ctx, adult, f.hh, in)
	if err != nil || !created || theirs.ID == first.ID {
		t.Fatalf("same key, another author: %+v created=%v err=%v", theirs, created, err)
	}
	if mine, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, in); err != nil || mine.ID != first.ID {
		t.Fatalf("author's key after another member used it: %+v %v", mine, err)
	}
	if err := f.svc.DeleteTransaction(ctx, adult, f.hh, theirs.ID); err != nil {
		t.Fatal(err)
	}
	// The key is per household: another household may use the same UUID.
	g := newFixture(t, "UZS")
	in.AccountID, in.CategoryID = g.cash, g.cats["food"]
	if _, created, err := g.svc.CreateTransaction(ctx, g.user, g.hh, in); err != nil || !created {
		t.Fatalf("same key elsewhere: %v %v", created, err)
	}

	// Concurrent double (sextuple) submit: exactly one row.
	const n = 6
	key := "0b7e8f2c-1111-4a2b-9c3d-4e5f60718293"
	var wg sync.WaitGroup
	ids := make([]int64, n)
	createdN := make([]bool, n)
	errs := make([]error, n)
	start := make(chan struct{})
	for i := range n {
		wg.Go(func() {
			<-start
			tr, c, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{
				Type: ledger.TypeExpense, AmountMinor: 777, AccountID: f.cash, CategoryID: f.cats["cafe"], ClientID: key,
			})
			ids[i], createdN[i], errs[i] = tr.ID, c, err
		})
	}
	close(start)
	wg.Wait()
	made := 0
	for i := range n {
		if errs[i] != nil {
			t.Fatalf("concurrent submit %d: %v", i, errs[i])
		}
		if ids[i] != ids[0] {
			t.Fatalf("different ids: %v", ids)
		}
		if createdN[i] {
			made++
		}
	}
	if made != 1 {
		t.Fatalf("created %d times", made)
	}
	if c := scalar(t, f.st, "SELECT count(*) FROM transactions WHERE household_id = $1 AND client_id = $2", f.hh, key); c != 1 {
		t.Fatalf("rows with key: %d", c)
	}
	f.expectBalances("idempotent", map[int64]int64{f.cash: -877})
}

func TestPaginationWithTies(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	tie := at("2026-02-01T12:00:00Z")
	var want []int64 // expected order
	later := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["food"], OccurredAt: at("2026-02-02T00:00:00Z")})
	want = append(want, later.ID)
	var tied []int64
	for range 7 {
		tied = append(tied, f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["food"], OccurredAt: tie}).ID)
	}
	for i := len(tied) - 1; i >= 0; i-- { // same time: higher id first
		want = append(want, tied[i])
	}
	earlier := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["food"], OccurredAt: at("2026-01-31T00:00:00Z")})
	want = append(want, earlier.ID)

	var got []int64
	cursor := ""
	pages := 0
	for {
		p, err := f.svc.ListTransactions(ctx, f.user, f.hh, ledger.Filter{Limit: 3, Cursor: cursor})
		if err != nil {
			t.Fatal(err)
		}
		pages++
		for _, it := range p.Items {
			got = append(got, it.ID)
		}
		if p.NextCursor == nil {
			break
		}
		if len(p.Items) != 3 {
			t.Fatalf("non-final page of %d", len(p.Items))
		}
		cursor = *p.NextCursor
	}
	if pages != 3 || len(got) != len(want) {
		t.Fatalf("pages %d, got %v want %v", pages, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("order: got %v want %v", got, want)
		}
	}
	// Exactly one full page: no next cursor.
	p, _ := f.svc.ListTransactions(ctx, f.user, f.hh, ledger.Filter{Limit: 9})
	if len(p.Items) != 9 || p.NextCursor != nil {
		t.Fatalf("exact page: %d items, cursor %v", len(p.Items), p.NextCursor)
	}
	for _, bad := range []ledger.Filter{{Limit: 101}, {Limit: -1}, {Cursor: "%%%"}, {Type: "gift"}} {
		if _, err := f.svc.ListTransactions(ctx, f.user, f.hh, bad); !isValidation(err, "limit") && !isValidation(err, "cursor") && !isValidation(err, "type") {
			t.Fatalf("%+v: %v", bad, err)
		}
	}
}

func TestHistoryFilters(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	card := f.account("Karta", "card", "", 0)
	kid := f.addMember(0, "child")
	bread, _ := f.svc.CreateCategory(ctx, f.user, f.hh, ledger.CategoryCreate{Kind: "expense", Name: "Non", ParentID: i64(f.cats["food"])})
	mk := func(in ledger.NewTransaction) int64 {
		in.OccurredAt = at("2026-03-10T10:00:00Z")
		return f.create(in).ID
	}
	food := mk(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 10, AccountID: f.cash, CategoryID: f.cats["food"], Note: "Bozordan GOSHT"})
	breadTx := mk(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 20, AccountID: card.ID, CategoryID: bread.ID, MemberID: i64(kid), Note: "100% non"})
	cafe := mk(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 30, AccountID: f.cash, CategoryID: f.cats["cafe"], Note: "kafe_1"})
	salary := mk(ledger.NewTransaction{Type: ledger.TypeIncome, AmountMinor: 40, AccountID: card.ID, CategoryID: f.cats["salary"]})
	transfer := mk(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 5, AccountID: f.cash, ToAccountID: card.ID})
	old := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["food"], OccurredAt: at("2025-12-31T23:59:59Z")}).ID

	check := func(name string, flt ledger.Filter, want ...int64) {
		t.Helper()
		p, err := f.svc.ListTransactions(ctx, f.user, f.hh, flt)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := map[int64]bool{}
		for _, it := range p.Items {
			got[it.ID] = true
		}
		if len(got) != len(want) {
			t.Fatalf("%s: got %v want %v", name, got, want)
		}
		for _, w := range want {
			if !got[w] {
				t.Fatalf("%s: missing %d (got %v)", name, w, got)
			}
		}
	}
	check("type income", ledger.Filter{Type: "income"}, salary)
	check("type transfer", ledger.Filter{Type: "transfer"}, transfer)
	check("account matches source or destination", ledger.Filter{AccountID: card.ID}, breadTx, salary, transfer)
	check("category includes children", ledger.Filter{CategoryID: f.cats["food"]}, food, breadTx, old)
	check("child category alone", ledger.Filter{CategoryID: bread.ID}, breadTx)
	check("member", ledger.Filter{MemberID: kid}, breadTx)
	check("q case-insensitive", ledger.Filter{Q: "gosht"}, food)
	check("q percent is literal", ledger.Filter{Q: "100%"}, breadTx)
	check("q underscore is literal", ledger.Filter{Q: "e_1"}, cafe)
	check("from inclusive / to exclusive", ledger.Filter{From: at("2026-01-01T00:00:00Z"), To: at("2026-03-10T10:00:00Z")})
	check("from", ledger.Filter{From: at("2026-01-01T00:00:00Z")}, food, breadTx, cafe, salary, transfer)
	check("to", ledger.Filter{To: at("2026-01-01T00:00:00Z")}, old)
	check("combined", ledger.Filter{AccountID: f.cash, Type: "expense", Q: "kafe"}, cafe)
	other := newFixture(t, "UZS")
	check("foreign account id finds nothing", ledger.Filter{AccountID: other.cash})
}

func TestSummary(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	usd := f.account("USD", "cash", "USD", 50_000) // opening: not in the summary
	kid := f.addMember(0, "child")
	bread, _ := f.svc.CreateCategory(ctx, f.user, f.hh, ledger.CategoryCreate{Kind: "expense", Name: "Non", ParentID: i64(f.cats["food"])})
	day := at("2026-04-15T10:00:00Z")
	mk := func(in ledger.NewTransaction) { in.OccurredAt = day; f.create(in) }
	mk(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 100_000, AccountID: f.cash, CategoryID: f.cats["food"]})
	mk(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 50_000, AccountID: f.cash, CategoryID: f.cats["food"], MemberID: i64(kid)})
	mk(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 7_000, AccountID: f.cash, CategoryID: bread.ID})
	mk(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1_500, AccountID: usd.ID, CategoryID: f.cats["food"]})
	mk(ledger.NewTransaction{Type: ledger.TypeIncome, AmountMinor: 9_000_000, AccountID: f.cash, CategoryID: f.cats["salary"]})
	mk(ledger.NewTransaction{Type: ledger.TypeIncome, AmountMinor: 30_000, AccountID: usd.ID, CategoryID: f.cats["salary"], MemberID: i64(kid)})
	mk(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 1_270_000, AccountID: f.cash, ToAccountID: usd.ID, ToAmountMinor: i64(10_000)})
	f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["food"], OccurredAt: at("2026-05-01T00:00:00Z")}) // outside
	if _, _, err := f.svc.AdjustAccount(ctx, f.user, f.hh, f.cash, 0, ""); err != nil {
		t.Fatal(err)
	}

	s, err := f.svc.Summary(ctx, f.user, f.hh, *at("2026-04-01T00:00:00Z"), *at("2026-05-01T00:00:00Z"))
	if err != nil {
		t.Fatal(err)
	}
	wantTotals := []ledger.CurrencyTotal{{"USD", 1_500, 30_000}, {"UZS", 157_000, 9_000_000}}
	if len(s.Totals) != 2 || s.Totals[0] != wantTotals[0] || s.Totals[1] != wantTotals[1] {
		t.Fatalf("totals: %+v", s.Totals)
	}
	wantCats := []ledger.CategoryTotal{
		{f.cats["salary"], "income", "UZS", 9_000_000, 1},
		{f.cats["food"], "expense", "UZS", 150_000, 2},
		{f.cats["salary"], "income", "USD", 30_000, 1},
		{bread.ID, "expense", "UZS", 7_000, 1}, // the child stays on its own row
		{f.cats["food"], "expense", "USD", 1_500, 1},
	}
	if len(s.ByCategory) != len(wantCats) {
		t.Fatalf("byCategory: %+v", s.ByCategory)
	}
	for i := range wantCats {
		if s.ByCategory[i] != wantCats[i] {
			t.Fatalf("byCategory[%d]: %+v want %+v", i, s.ByCategory[i], wantCats[i])
		}
	}
	wantMembers := map[[2]any]ledger.MemberTotal{
		{f.member, "USD"}: {f.member, "USD", 1_500, 0},
		{f.member, "UZS"}: {f.member, "UZS", 107_000, 9_000_000},
		{kid, "USD"}:      {kid, "USD", 0, 30_000},
		{kid, "UZS"}:      {kid, "UZS", 50_000, 0},
	}
	if len(s.ByMember) != len(wantMembers) {
		t.Fatalf("byMember: %+v", s.ByMember)
	}
	for _, m := range s.ByMember {
		if wantMembers[[2]any{m.MemberID, m.Currency}] != m {
			t.Fatalf("byMember row %+v", m)
		}
	}
	if _, err := f.svc.Summary(ctx, f.user, f.hh, *day, *day); !isValidation(err, "to") {
		t.Fatalf("empty range: %v", err)
	}
	empty, err := f.svc.Summary(ctx, f.user, f.hh, time.Unix(0, 0), time.Unix(1, 0))
	if err != nil || empty.Totals == nil || len(empty.ByCategory) != 0 {
		t.Fatalf("empty summary: %+v %v", empty, err)
	}
}
