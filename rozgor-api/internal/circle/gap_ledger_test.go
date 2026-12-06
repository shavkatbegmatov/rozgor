package circle

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

func wantArchived(t *testing.T, what string, err error, field string) {
	t.Helper()
	var ae *access.ArchivedError
	if !errors.As(err, &ae) || ae.Field != field {
		t.Fatalf("%s: got %v, want archived %s", what, err, field)
	}
}

// lastTx is household's latest transaction: type, amount, source and
// destination accounts, note.
func lastTx(t *testing.T, f *fam, household int64) (typ string, amount, from, to int64, note string) {
	t.Helper()
	var dst *int64
	if err := f.st.Pool.QueryRow(context.Background(), `SELECT type, amount_minor, account_id, to_account_id, note
		FROM transactions WHERE household_id = $1 ORDER BY id DESC LIMIT 1`, household).Scan(&typ, &amount, &from, &dst, &note); err != nil {
		t.Fatal(err)
	}
	if dst != nil {
		to = *dst
	}
	return typ, amount, from, to, note
}

func TestGapLedgerRecord(t *testing.T) {
	f := newFam(t, "A", "B", "C")
	ctx := context.Background()
	st := f.st
	id := f.circle("A", "B", "C")
	start := gapStart(time.Now())
	f.svc.Now = (&clock{t: at10(start.AddDate(0, 0, -5))}).now
	g := f.gap(id, "A", 100_000, start, "B", "A", "C")
	cashA, cashB, cashC := cashOf(t, st, f.hh["A"]), cashOf(t, st, f.hh["B"]), cashOf(t, st, f.hh["C"])
	txs := func(label string) int64 {
		return count(t, st, "SELECT count(*) FROM transactions WHERE household_id = $1", f.hh[label])
	}
	gapAccountOf := func(label string) int64 {
		return count(t, st, "SELECT COALESCE(max(account_id), 0) FROM circle_gap_accounts WHERE household_id = $1 AND pot_id = $2", f.hh[label], g.ID)
	}
	payRec := func(user int64, from string, round int, r *GapRecord) (Entry, bool, error) {
		to := f.getGap(id, g.ID, user).Rounds[round-1].RecipientHouseholdID
		return f.svc.PayRound(ctx, user, id, g.ID, GapPay{Round: round, FromHouseholdID: f.hh[from], ToHouseholdID: to, Record: r})
	}
	a0, b0, c0 := txs("A"), txs("B"), txs("C")

	// A pays round 1 (to B) and records it: cash → «Gap: Oylik gap», opened now.
	eA, created, err := payRec(f.owner["A"], "A", 1, &GapRecord{AccountID: cashA})
	if err != nil || !created {
		t.Fatalf("A pays with record: %v (created %v)", err, created)
	}
	gapA := gapAccountOf("A")
	if gapA == 0 || txs("A") != a0+1 {
		t.Fatalf("A's gap account %d, transactions %d→%d", gapA, a0, txs("A"))
	}
	if typ, amt, from, to, note := lastTx(t, f, f.hh["A"]); typ != ledger.TypeTransfer || amt != 100_000 || from != cashA || to != gapA || note != "Oylik gap" {
		t.Fatalf("A recorded %s %d %d→%d %q", typ, amt, from, to, note)
	}
	var name, typ, cur string
	var owner *int64
	if err := st.Pool.QueryRow(ctx, "SELECT name, type, currency, owner_member_id FROM accounts WHERE id = $1", gapA).Scan(&name, &typ, &cur, &owner); err != nil {
		t.Fatal(err)
	}
	if name != "Gap: Oylik gap" || typ != "other" || cur != "UZS" || owner != nil {
		t.Fatalf("A's gap account: %q %s %s %v", name, typ, cur, owner)
	}
	if la := f.getGap(id, g.ID, f.owner["A"]).LedgerAccounts; len(la) != 1 ||
		la[0] != (GapLedgerAccount{HouseholdID: f.hh["A"], AccountID: gapA, Name: "Gap: Oylik gap", BalanceMinor: 100_000}) {
		t.Fatalf("A's ledger accounts %+v", la)
	}
	// The other households never see it.
	for _, l := range []string{"B", "C"} {
		if la := f.getGap(id, g.ID, f.owner[l]).LedgerAccounts; la == nil || len(la) != 0 {
			t.Fatalf("%s sees %+v", l, la)
		}
	}
	// Pressing again returns the payment and records nothing.
	if again, created, err := payRec(f.owner["A"], "A", 1, &GapRecord{AccountID: cashA}); err != nil || created || again.ID != eA.ID || txs("A") != a0+1 {
		t.Fatalf("again: %+v created %v, %v, transactions %d", again, created, err, txs("A"))
	}

	// C pays without recording: nothing in C's ledger, no gap account.
	eC, _, err := payRec(f.owner["C"], "C", 1, nil)
	if err != nil || txs("C") != c0 || gapAccountOf("C") != 0 {
		t.Fatalf("C without record: %v, transactions %d, account %d", err, txs("C"), gapAccountOf("C"))
	}

	// B confirms A's payment and records what it received: gap account → cash.
	v := eA.UpdatedAt
	if _, err := f.svc.ConfirmEntry(ctx, f.owner["B"], id, g.ID, eA.ID, Decision{Accept: true, Version: &v, GapRecord: &GapRecord{AccountID: cashB}}); err != nil {
		t.Fatalf("B confirms with gapRecord: %v", err)
	}
	gapB := gapAccountOf("B")
	if typ, amt, from, to, _ := lastTx(t, f, f.hh["B"]); gapB == 0 || txs("B") != b0+1 || typ != ledger.TypeTransfer || amt != 100_000 || from != gapB || to != cashB {
		t.Fatalf("B recorded %s %d %d→%d (gap %d)", typ, amt, from, to, gapB)
	}
	// B confirms C's payment without recording.
	f.decide(id, g.ID, f.owner["B"], eC, true)
	if txs("B") != b0+1 {
		t.Fatalf("B's transactions %d", txs("B"))
	}
	if la := f.getGap(id, g.ID, f.owner["B"]).LedgerAccounts; len(la) != 1 || la[0].AccountID != gapB || la[0].BalanceMinor != -100_000 {
		t.Fatalf("B's ledger accounts %+v", la)
	}

	// Refusals; each leaves no entry and no transaction behind.
	entries := func() int64 { return count(t, st, "SELECT count(*) FROM circle_pot_entries WHERE pot_id = $1", g.ID) }
	n0, a1 := entries(), txs("A")
	_, _, err = payRec(f.owner["A"], "A", 3, &GapRecord{AccountID: gapA})
	wantField(t, "the gap account as the source", err, "record.accountId", ReasonGapAccount)
	_, _, err = payRec(f.owner["A"], "A", 3, &GapRecord{AccountID: cashB})
	wantErr(t, "B's account", err, access.ErrNotFound)
	_, _, err = payRec(f.owner["A"], "A", 3, &GapRecord{})
	wantField(t, "no account", err, "record.accountId", "required")
	usd, err := f.svc.ledger().CreateAccount(ctx, f.owner["A"], f.hh["A"], ledger.AccountCreate{Name: "Dollar", Type: "cash", Currency: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = payRec(f.owner["A"], "A", 3, &GapRecord{AccountID: usd.ID})
	wantErr(t, "another currency", err, access.ErrCurrencyMismatch)
	card, err := f.svc.ledger().CreateAccount(ctx, f.owner["A"], f.hh["A"], ledger.AccountCreate{Name: "Karta", Type: "card", Currency: "UZS"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ledger().UpdateAccount(ctx, f.owner["A"], f.hh["A"], card.ID, ledger.AccountPatch{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	_, _, err = payRec(f.owner["A"], "A", 3, &GapRecord{AccountID: card.ID})
	wantArchived(t, "an archived account", err, "record.accountId")
	// An archived gap account is not written to (not reopened either).
	if _, err := f.svc.ledger().UpdateAccount(ctx, f.owner["A"], f.hh["A"], gapA, ledger.AccountPatch{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	_, _, err = payRec(f.owner["A"], "A", 3, &GapRecord{AccountID: cashA})
	wantArchived(t, "an archived gap account", err, "record")
	if entries() != n0 || txs("A") != a1 || gapAccountOf("A") != gapA {
		t.Fatalf("refusals left entries %d→%d, transactions %d→%d", n0, entries(), a1, txs("A"))
	}
	if la := f.getGap(id, g.ID, f.owner["A"]).LedgerAccounts; len(la) != 1 || !la[0].Archived {
		t.Fatalf("archived gap account shown as %+v", la)
	}

	// gapRecord: only accepting a gap's payment.
	e3, _, err := payRec(f.owner["A"], "A", 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.ConfirmEntry(ctx, f.owner["C"], id, g.ID, e3.ID, Decision{Accept: false, GapRecord: &GapRecord{AccountID: cashC}})
	wantField(t, "gapRecord on a rejection", err, "gapRecord", access.ReasonNotAllowed)
	_, err = f.svc.ConfirmEntry(ctx, f.owner["C"], id, g.ID, e3.ID, Decision{Accept: true, GapRecord: &GapRecord{AccountID: cashA}})
	wantErr(t, "A's account in C's ledger", err, access.ErrNotFound)
	pot := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1})
	tr := f.transfer(id, pot.ID, "A", "B", 500)
	_, err = f.svc.ConfirmEntry(ctx, f.owner["B"], id, pot.ID, tr.ID, Decision{Accept: true, GapRecord: &GapRecord{AccountID: cashB}})
	wantField(t, "gapRecord in a pot", err, "gapRecord", access.ReasonNotAllowed)

	// The account is named in the language of whoever opens it.
	if _, err := st.Pool.Exec(ctx, "UPDATE users SET locale = 'ru' WHERE id = $1", f.owner["C"]); err != nil {
		t.Fatal(err)
	}
	if _, _, err := payRec(f.owner["C"], "C", 2, &GapRecord{AccountID: cashC}); err != nil {
		t.Fatalf("C pays round 2 with record: %v", err)
	}
	if err := st.Pool.QueryRow(ctx, "SELECT name FROM accounts WHERE id = $1", gapAccountOf("C")).Scan(&name); err != nil || name != "Гап: Oylik gap" {
		t.Fatalf("C's gap account %q, %v", name, err)
	}
}

// Every payment of a whole gap recorded on both sides: each household's gap
// account ends at zero, and so does its cash.
func TestGapLedgerFullCycle(t *testing.T) {
	f := newFam(t, "A", "B", "C")
	ctx := context.Background()
	id := f.circle("A", "B", "C")
	start := gapStart(time.Now())
	f.svc.Now = (&clock{t: at10(start.AddDate(0, 0, -5))}).now
	g := f.gap(id, "A", 70_000, start, "C", "A", "B")
	labels := []string{"A", "B", "C"}
	cash := map[string]int64{}
	for _, l := range labels {
		cash[l] = cashOf(t, f.st, f.hh[l])
	}
	labelOf := map[int64]string{}
	for _, l := range labels {
		labelOf[f.hh[l]] = l
	}
	balance := func(account int64) int64 {
		return count(t, f.st, "SELECT COALESCE(sum(amount_minor), 0) FROM postings WHERE account_id = $1", account)
	}
	for _, r := range g.Rounds {
		to := labelOf[r.RecipientHouseholdID]
		for _, p := range r.Payments {
			from := labelOf[p.HouseholdID]
			e, _, err := f.svc.PayRound(ctx, f.owner[from], id, g.ID, GapPay{Round: r.Round, FromHouseholdID: p.HouseholdID,
				ToHouseholdID: r.RecipientHouseholdID, Record: &GapRecord{AccountID: cash[from]}})
			if err != nil {
				t.Fatalf("%s pays round %d: %v", from, r.Round, err)
			}
			if _, err := f.svc.ConfirmEntry(ctx, f.owner[to], id, g.ID, e.ID, Decision{Accept: true, GapRecord: &GapRecord{AccountID: cash[to]}}); err != nil {
				t.Fatalf("%s confirms round %d: %v", to, r.Round, err)
			}
		}
		// Midway the positions add up to zero across the households.
		var sum int64
		for _, l := range labels {
			la := f.getGap(id, g.ID, f.owner[l]).LedgerAccounts
			if len(la) != 1 {
				t.Fatalf("%s: %+v", l, la)
			}
			sum += la[0].BalanceMinor
		}
		if sum != 0 {
			t.Fatalf("after round %d the positions sum to %d", r.Round, sum)
		}
	}
	if !f.getGap(id, g.ID, f.owner["A"]).Finished {
		t.Fatal("gap not finished")
	}
	for _, l := range labels {
		la := f.getGap(id, g.ID, f.owner[l]).LedgerAccounts
		if la[0].BalanceMinor != 0 || balance(la[0].AccountID) != 0 || balance(cash[l]) != 0 {
			t.Fatalf("%s at the end: gap %d, cash %d", l, la[0].BalanceMinor, balance(cash[l]))
		}
	}
}

func TestGapAccountName(t *testing.T) {
	if got := gapAccountName("uz", "Oylik gap"); got != "Gap: Oylik gap" {
		t.Fatalf("uz: %q", got)
	}
	long := strings.Repeat("ʻ", 3) + strings.Repeat("a", 70)
	got := gapAccountName("ru", long)
	if utf8.RuneCountInString(got) != maxAccountName || !strings.HasPrefix(got, "Гап: ʻʻʻaaa") {
		t.Fatalf("clipped: %q (%d)", got, utf8.RuneCountInString(got))
	}
	if got := gapAccountName("uz", strings.Repeat("b", 54)+" c"); got != "Gap: "+strings.Repeat("b", 54) {
		t.Fatalf("trailing space kept: %q", got)
	}
}
