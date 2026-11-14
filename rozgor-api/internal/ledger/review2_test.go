package ledger_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// Regression tests for the second review of the debts phase.

func (f *fx) requestsFor(user int64) int64 {
	f.t.Helper()
	return scalar(f.t, f.st, "SELECT count(*) FROM notifications WHERE user_id = $1 AND kind = 'confirm_request'", user)
}

func (f *fx) pairBalance(a, b int64) int64 {
	f.t.Helper()
	lo, hi := min(a, b), max(a, b)
	return scalar(f.t, f.st, `SELECT COALESCE(SUM(t.debt_delta_minor), 0) FROM debts d
		LEFT JOIN transactions t ON t.debt_id = d.id
		WHERE d.household_id = $1 AND d.kind = 'internal' AND d.member_a_id = $2 AND d.member_b_id = $3`, f.hh, lo, hi)
}

func (f *fx) setOwner(acc int64, owner *int64) {
	f.t.Helper()
	p := ledger.AccountPatch{OwnerMemberID: null[int64]()}
	if owner != nil {
		p.OwnerMemberID = optional(*owner)
	}
	if _, err := f.svc.UpdateAccount(context.Background(), f.user, f.hh, acc, p); err != nil {
		f.t.Fatalf("owner of %d: %v", acc, err)
	}
}

// Editing an old internal-debt transaction must not move the debt to the
// accounts' current owners, nor fail because an account became shared.
func TestInternalDebtEditKeepsItsPair(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	wifeUser, sonUser := newUser(t, f.st), newUser(t, f.st)
	wife := f.addMember(wifeUser, "adult")
	son := f.addMember(sonUser, "adult")
	f.fund(f.cash, 1_000_000)
	card := f.ownedAccount("Karta", "UZS", &wife)

	tr := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 100, AccountID: f.cash, ToAccountID: card.ID, InternalDebt: ledger.InternalLend})
	if _, err := f.svc.ConfirmTransaction(ctx, wifeUser, f.hh, tr.ID, true); err != nil {
		t.Fatal(err)
	}
	food := f.cats["food"]
	if food == 0 {
		food = scalar(t, f.st, "SELECT id FROM categories WHERE household_id = $1 AND kind = 'expense' ORDER BY id LIMIT 1", f.hh)
	}
	other := scalar(t, f.st, "SELECT id FROM categories WHERE household_id = $1 AND kind = 'expense' AND id <> $2 ORDER BY id LIMIT 1", f.hh, food)
	exp := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 40, AccountID: f.cash, CategoryID: food, MemberID: &wife, InternalDebt: ledger.InternalLend})
	if _, err := f.svc.ConfirmTransaction(ctx, wifeUser, f.hh, exp.ID, true); err != nil {
		t.Fatal(err)
	}
	if got := f.pairBalance(f.member, wife); got == 0 || abs(got) != 140 {
		t.Fatalf("pair owner–wife: %d", got)
	}
	ownerWife := f.pairBalance(f.member, wife)

	// The card now belongs to the son; the cash became shared.
	f.setOwner(card.ID, &son)
	f.setOwner(f.cash, nil)
	sonAsked := f.requestsFor(sonUser)

	// Note-only and date-only edits, and the bot's category button.
	tr2 := f.update(tr.ID, ledger.TransactionPatch{Note: ptr("tuzatildi")})
	f.update(tr.ID, ledger.TransactionPatch{OccurredAt: at("2026-01-02T10:00:00Z")})
	exp2 := f.update(exp.ID, ledger.TransactionPatch{CategoryID: &other})
	if f.pairBalance(f.member, wife) != ownerWife || f.pairBalance(f.member, son) != 0 || f.pairBalance(wife, son) != 0 {
		t.Fatalf("debt moved: owner–wife %d, owner–son %d, wife–son %d",
			f.pairBalance(f.member, wife), f.pairBalance(f.member, son), f.pairBalance(wife, son))
	}
	if *tr2.DebtID != *tr.DebtID || *tr2.DebtDeltaMinor != *tr.DebtDeltaMinor || *exp2.DebtID != *exp.DebtID {
		t.Fatalf("link changed: %+v / %+v", tr2, exp2)
	}
	if tr2.ConfirmStatus != ledger.ConfirmConfirmed || *tr2.ConfirmMemberID != wife || exp2.ConfirmStatus != ledger.ConfirmConfirmed {
		t.Fatalf("confirmation changed: %s %v / %s", tr2.ConfirmStatus, tr2.ConfirmMemberID, exp2.ConfirmStatus)
	}
	if f.requestsFor(sonUser) != sonAsked {
		t.Fatal("the new owner was asked to confirm")
	}

	// The ×1000 button (amount): the same pair, re-signed, asked again — the
	// pair's member, not the new owner.
	tr3 := f.update(tr.ID, ledger.TransactionPatch{AmountMinor: i64(100_000)})
	if *tr3.DebtID != *tr.DebtID || *tr3.DebtDeltaMinor != *tr.DebtDeltaMinor*1000 {
		t.Fatalf("amount edit: %+v", tr3)
	}
	if tr3.ConfirmStatus != ledger.ConfirmPending || *tr3.ConfirmMemberID != wife {
		t.Fatalf("amount edit confirmation: %s %v", tr3.ConfirmStatus, tr3.ConfirmMemberID)
	}
	if f.pairBalance(f.member, son) != 0 || f.requestsFor(sonUser) != sonAsked {
		t.Fatal("amount edit involved the new owner")
	}
	exp3 := f.update(exp.ID, ledger.TransactionPatch{AmountMinor: i64(50)})
	if *exp3.DebtID != *exp.DebtID || abs(*exp3.DebtDeltaMinor) != 50 || (*exp3.DebtDeltaMinor > 0) != (*exp.DebtDeltaMinor > 0) {
		t.Fatalf("expense amount edit: %+v", exp3)
	}
	// Restating the link changes nothing either.
	if tr4 := f.update(tr.ID, ledger.TransactionPatch{InternalDebt: optional(ledger.InternalRepay)}); *tr4.DebtID != *tr.DebtID || *tr4.DebtDeltaMinor != *tr3.DebtDeltaMinor {
		t.Fatalf("restated link: %+v", tr4)
	}

	// Changing what decides the pair recomputes it from the current owners.
	_, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, tr.ID, ledger.TransactionPatch{ToAccountID: &f.cash, AccountID: &card.ID})
	expectInvalid(t, "new accounts, shared source", err, "internalDebt", ledger.ReasonOwnerRequired)
	f.checkInvariants("after edits")
}

func abs(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

// A confirmation request is created only when the transaction is created or
// when what the member confirms changes — never by a note-only edit.
func TestNoteEditStartsNoConfirmation(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	f.fund(f.cash, 1_000)
	wifeUser := newUser(t, f.st)
	wife := f.addMember(wifeUser, "adult")
	card := f.ownedAccount("Karta", "UZS", &wife)
	virtual := f.addMember(0, "adult")
	vacc := f.ownedAccount("Buvi", "UZS", &virtual)

	// A transfer recorded before confirmations existed.
	old := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 10, AccountID: f.cash, ToAccountID: card.ID})
	if _, err := f.st.Pool.Exec(ctx, "UPDATE transactions SET confirm_status = 'none', confirm_member_id = NULL WHERE id = $1", old.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.Pool.Exec(ctx, "DELETE FROM notifications"); err != nil {
		t.Fatal(err)
	}
	// A transfer to a virtual member who is later claimed by a real user.
	toV := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 20, AccountID: f.cash, ToAccountID: vacc.ID})
	claimer := newUser(t, f.st)
	if _, err := f.st.Pool.Exec(ctx, "UPDATE memberships SET user_id = $2 WHERE id = $1", virtual, claimer); err != nil {
		t.Fatal(err)
	}

	for _, id := range []int64{old.ID, toV.ID} {
		tr := f.update(id, ledger.TransactionPatch{Note: ptr("izoh")})
		if tr.ConfirmStatus != ledger.ConfirmNone || tr.ConfirmMemberID != nil {
			t.Fatalf("note edit of %d: %s %v", id, tr.ConfirmStatus, tr.ConfirmMemberID)
		}
	}
	if f.requestsFor(wifeUser)+f.requestsFor(claimer) != 0 {
		t.Fatal("a note edit sent a confirmation request")
	}
	// The amount is what the member confirms: now they are asked.
	if tr := f.update(toV.ID, ledger.TransactionPatch{AmountMinor: i64(25)}); tr.ConfirmStatus != ledger.ConfirmPending || *tr.ConfirmMemberID != virtual {
		t.Fatalf("amount edit: %s %v", tr.ConfirmStatus, tr.ConfirmMemberID)
	}
	if f.requestsFor(claimer) != 1 {
		t.Fatal("amount edit did not ask")
	}
}

// The member who would be asked edits the amount themselves: confirmed at
// once — allowed by the confirmation guard because it is their own decision.
func TestConfirmerEditsTheirOwnTransfer(t *testing.T) {
	f := newFixture(t, "UZS")
	f.fund(f.cash, 1_000)
	wifeUser := newUser(t, f.st)
	wife := f.addMember(wifeUser, "adult")
	card := f.ownedAccount("Karta", "UZS", &wife)
	tr := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 10, AccountID: f.cash, ToAccountID: card.ID})
	if tr.ConfirmStatus != ledger.ConfirmPending {
		t.Fatalf("status %s", tr.ConfirmStatus)
	}
	got, err := f.svc.UpdateTransaction(context.Background(), wifeUser, f.hh, tr.ID, ledger.TransactionPatch{AmountMinor: i64(12)})
	if err != nil || got.ConfirmStatus != ledger.ConfirmConfirmed || *got.ConfirmMemberID != wife {
		t.Fatalf("confirmer's own edit: %+v %v", got, err)
	}
	// The author's later change asks again.
	if got := f.update(tr.ID, ledger.TransactionPatch{AmountMinor: i64(15)}); got.ConfirmStatus != ledger.ConfirmPending {
		t.Fatalf("author's edit: %s", got.ConfirmStatus)
	}
}

// The confirmer decides on the version they saw: an author's edit that holds
// the row lock while the decision waits leaves the changed transaction
// pending.
func TestConfirmRaceWithEdit(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	f.fund(f.cash, 1_000)
	wifeUser := newUser(t, f.st)
	wife := f.addMember(wifeUser, "adult")
	card := f.ownedAccount("Karta", "UZS", &wife)
	tr := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 10, AccountID: f.cash, ToAccountID: card.ID})
	seen := tr.Version()

	// The author's edit, uncommitted, holding the row lock.
	edit, err := f.st.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer edit.Rollback(ctx) //nolint:errcheck
	if _, err := edit.Exec(ctx, "UPDATE transactions SET note = 'oʻzgardi', updated_at = now() + interval '1 second' WHERE id = $1", tr.ID); err != nil {
		t.Fatal(err)
	}
	type result struct {
		tr  ledger.Transaction
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := f.svc.ConfirmTransactionVersion(ctx, wifeUser, f.hh, tr.ID, true, seen)
		done <- result{out, err}
	}()
	// Wait until the decision is blocked on the row lock (it already read the
	// old version, which still matched).
	deadline := time.Now().Add(10 * time.Second)
	for scalar(t, f.st, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database()
		AND wait_event_type = 'Lock' AND query LIKE '%app_decide_confirmation%'`) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the decision never waited for the row lock")
		}
		select {
		case r := <-done:
			t.Fatalf("decided without waiting: %+v %v", r.tr, r.err)
		case <-time.After(5 * time.Millisecond):
		}
	}
	if err := edit.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	r := <-done
	if !errors.Is(r.err, ledger.ErrChanged) || !errors.Is(r.err, access.ErrConflict) {
		t.Fatalf("decision on a stale version: %+v %v", r.tr, r.err)
	}
	now, err := f.svc.GetTransaction(ctx, f.user, f.hh, tr.ID)
	if err != nil || now.ConfirmStatus != ledger.ConfirmPending || now.Note != "oʻzgardi" {
		t.Fatalf("after the race: %+v %v", now, err)
	}
	// Deciding on the version now shown works; without a version (HTTP) too.
	if out, err := f.svc.ConfirmTransactionVersion(ctx, wifeUser, f.hh, tr.ID, true, now.Version()); err != nil || out.ConfirmStatus != ledger.ConfirmConfirmed {
		t.Fatalf("current version: %+v %v", out, err)
	}
	tr2 := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 11, AccountID: f.cash, ToAccountID: card.ID})
	if out, err := f.svc.ConfirmTransaction(ctx, wifeUser, f.hh, tr2.ID, false); err != nil || out.ConfirmStatus != ledger.ConfirmRejected {
		t.Fatalf("without a version: %+v %v", out, err)
	}
}

// DebtCreate.clientId: the author's repeated key returns the existing debt,
// with nothing recorded twice — also under a concurrent double submit.
func TestCreateDebtClientID(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	f.fund(f.cash, 1_000_000)
	key := "0b9a3f4e-8a51-4e8c-9d1e-2f5b7c6a1d00"
	in := ledger.DebtCreate{Direction: ledger.DebtLent, ClientID: key, Counterparty: &ledger.CounterpartyInput{Name: ptr("Akmal")},
		Initial: &ledger.DebtInitial{AmountMinor: 300, AccountID: f.cash}}
	d1, created, err := f.svc.CreateDebtKeyed(ctx, f.user, f.hh, in)
	if err != nil || !created {
		t.Fatalf("first: %v %v", created, err)
	}
	d2, created, err := f.svc.CreateDebtKeyed(ctx, f.user, f.hh, in)
	if err != nil || created || d2.ID != d1.ID || d2.BalanceMinor != 300 {
		t.Fatalf("repeat: %+v %v %v", d2, created, err)
	}
	count := func(sql string) int64 { return scalar(t, f.st, sql, f.hh) }
	if n := count("SELECT count(*) FROM counterparties WHERE household_id = $1"); n != 1 {
		t.Fatalf("counterparties: %d", n)
	}
	if n := count("SELECT count(*) FROM transactions WHERE household_id = $1 AND debt_id IS NOT NULL"); n != 1 {
		t.Fatalf("movements: %d", n)
	}
	f.expectBalances("one movement", map[int64]int64{f.cash: 1_000_000 - 300})

	// Concurrent double submit with a new key.
	in.ClientID = "0b9a3f4e-8a51-4e8c-9d1e-2f5b7c6a1d01"
	var wg sync.WaitGroup
	res := make([]ledger.Debt, 4)
	errs := make([]error, 4)
	made := make([]bool, 4)
	for i := range res {
		wg.Go(func() { res[i], made[i], errs[i] = f.svc.CreateDebtKeyed(ctx, f.user, f.hh, in) })
	}
	wg.Wait()
	nCreated := 0
	for i := range res {
		if errs[i] != nil || res[i].ID != res[0].ID {
			t.Fatalf("concurrent %d: %+v %v", i, res[i], errs[i])
		}
		if made[i] {
			nCreated++
		}
	}
	if nCreated != 1 || count("SELECT count(*) FROM debts WHERE household_id = $1") != 2 ||
		count("SELECT count(*) FROM transactions WHERE household_id = $1 AND debt_id IS NOT NULL") != 2 ||
		count("SELECT count(*) FROM counterparties WHERE household_id = $1") != 2 {
		t.Fatalf("concurrent submit created %d debts", nCreated)
	}
	f.expectBalances("two movements", map[int64]int64{f.cash: 1_000_000 - 600})

	// The key is per author; a malformed key is invalid.
	otherUser := newUser(t, f.st)
	f.addMember(otherUser, "adult")
	d3, created, err := f.svc.CreateDebtKeyed(ctx, otherUser, f.hh, ledger.DebtCreate{Direction: ledger.DebtLent, ClientID: key, CounterpartyID: *d1.CounterpartyID})
	if err != nil || !created || d3.ID == d1.ID {
		t.Fatalf("another author's key: %+v %v %v", d3, created, err)
	}
	_, _, err = f.svc.CreateDebtKeyed(ctx, f.user, f.hh, ledger.DebtCreate{Direction: ledger.DebtLent, ClientID: "nope", CounterpartyID: *d1.CounterpartyID})
	expectInvalid(t, "malformed clientId", err, "clientId", httpx.ReasonInvalid)
	// A repeated key at the debts limit still returns the existing debt.
	if _, err := f.st.Pool.Exec(ctx, `INSERT INTO debts (household_id, kind, direction, counterparty_id, member_id, currency, created_by)
		SELECT $1, 'external', 'lent', $2, $3, 'UZS', $3 FROM generate_series(1, 300)`, f.hh, *d1.CounterpartyID, f.member); err != nil {
		t.Fatal(err)
	}
	if d, created, err := f.svc.CreateDebtKeyed(ctx, f.user, f.hh, ledger.DebtCreate{Direction: ledger.DebtLent, ClientID: key, CounterpartyID: *d1.CounterpartyID}); err != nil || created || d.ID != d1.ID {
		t.Fatalf("repeat at the limit: %+v %v %v", d, created, err)
	}
}
