package circle

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

const clientKey = "6f1c2a3b-4d5e-4f60-8a7b-9c0d1e2f3a4b"

func TestEntryIdempotency(t *testing.T) {
	f := newFam(t, "A", "B")
	ctx := context.Background()
	id := f.circle("A", "B")
	p := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1})
	in := EntryCreate{Kind: KindExpense, FromHouseholdID: f.hh["A"], AmountMinor: 700, ClientID: clientKey}
	first, created, err := f.svc.CreateEntry(ctx, f.owner["A"], id, p.ID, in)
	if err != nil || !created {
		t.Fatalf("first: %v %v", created, err)
	}
	again, created, err := f.svc.CreateEntry(ctx, f.owner["A"], id, p.ID, in)
	if err != nil || created || again.ID != first.ID {
		t.Fatalf("repeat: %+v %v %v", again, created, err)
	}
	other := in
	other.AmountMinor = 800
	_, _, err = f.svc.CreateEntry(ctx, f.owner["A"], id, p.ID, other)
	wantErr(t, "same key, other entry", err, access.ErrConflict)
	_, _, err = f.svc.CreateEntry(ctx, f.owner["A"], id, p.ID, EntryCreate{Kind: KindExpense, FromHouseholdID: f.hh["A"], AmountMinor: 1, ClientID: "x"})
	wantField(t, "bad client id", err, "clientId", "invalid")

	// Concurrent: one entry, every caller gets it.
	const key = "0b6f1c2a-3b4d-4e5f-8607-a8b9c0d1e2f3"
	var wg sync.WaitGroup
	var mu sync.Mutex
	ids := map[int64]int{}
	createdN := 0
	for range 12 {
		wg.Go(func() {
			e, c, err := f.svc.CreateEntry(ctx, f.owner["B"], id, p.ID, EntryCreate{Kind: KindExpense, FromHouseholdID: f.hh["B"], AmountMinor: 5, ClientID: key})
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Errorf("concurrent: %v", err)
				return
			}
			ids[e.ID]++
			if c {
				createdN++
			}
		})
	}
	wg.Wait()
	if len(ids) != 1 || createdN != 1 {
		t.Fatalf("concurrent idempotency: ids %v, created %d", ids, createdN)
	}
	if n := count(t, f.st, "SELECT count(*) FROM circle_pot_entries WHERE pot_id = $1", p.ID); n != 2 {
		t.Fatalf("entries: %d", n)
	}
}

func TestEntryRulesAndPotUpdates(t *testing.T) {
	f := newFam(t, "A", "B", "C")
	ctx := context.Background()
	id := f.circle("A", "B", "C")
	p := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1})
	bID, cID := f.hh["B"], f.hh["C"]

	mk := func(in EntryCreate) error {
		_, _, err := f.svc.CreateEntry(ctx, f.owner["A"], id, p.ID, in)
		return err
	}
	wantField(t, "expense with a recipient", mk(EntryCreate{Kind: KindExpense, FromHouseholdID: f.hh["A"], ToHouseholdID: &bID, AmountMinor: 1}), "toHouseholdId", "not_allowed")
	wantField(t, "transfer to a non-member", mk(EntryCreate{Kind: KindTransfer, FromHouseholdID: f.hh["A"], ToHouseholdID: &cID, AmountMinor: 1}), "toHouseholdId", ReasonNotMember)
	aID := f.hh["A"]
	wantField(t, "transfer to itself", mk(EntryCreate{Kind: KindTransfer, FromHouseholdID: aID, ToHouseholdID: &aID, AmountMinor: 1}), "toHouseholdId", ReasonSame)
	wantField(t, "zero amount", mk(EntryCreate{Kind: KindExpense, FromHouseholdID: aID, AmountMinor: 0}), "amountMinor", "out_of_range")
	wantField(t, "too large", mk(EntryCreate{Kind: KindExpense, FromHouseholdID: aID, AmountMinor: MaxAmountMinor + 1}), "amountMinor", "out_of_range")
	future := time.Now().AddDate(0, 0, 3).UTC().Truncate(24 * time.Hour)
	wantField(t, "future", mk(EntryCreate{Kind: KindExpense, FromHouseholdID: aID, AmountMinor: 1, OccurredOn: &future}), "occurredOn", ReasonInFuture)
	_, _, err := f.svc.CreateEntry(ctx, f.owner["C"], id, p.ID, EntryCreate{Kind: KindExpense, FromHouseholdID: cID, AmountMinor: 1})
	wantField(t, "a non-member household records", err, "fromHouseholdId", ReasonNotMember)
	_, _, err = f.svc.CreateEntry(ctx, f.owner["B"], id, p.ID, EntryCreate{Kind: KindExpense, FromHouseholdID: aID, AmountMinor: 1})
	wantErr(t, "B on behalf of A", err, access.ErrForbidden)

	e := f.expense(id, p.ID, "A", 100)
	_, err = f.svc.UpdateEntry(ctx, f.owner["B"], id, p.ID, e.ID, EntryPatch{AmountMinor: ptr(int64(5))})
	wantErr(t, "B edits A's entry", err, access.ErrForbidden)
	wantErr(t, "B deletes A's entry", f.svc.DeleteEntry(ctx, f.owner["B"], id, p.ID, e.ID), access.ErrForbidden)

	// Members: a household with entries stays; a new one must be in the circle.
	_, err = f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Members: &[]Member{{bID, 1}, {cID, 1}}})
	wantField(t, "drop a household with entries", err, "members", ReasonHasEntries)
	_, err = f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Members: &[]Member{{aID, 1}, {999999, 1}}})
	wantErr(t, "a stranger as member", err, access.ErrNotFound)
	_, err = f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Members: &[]Member{{aID, 0}, {bID, 0}}})
	wantField(t, "zero weights", err, "members", ReasonNoWeight)
	_, err = f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Members: &[]Member{{aID, 1}, {aID, 1}}})
	wantField(t, "duplicate", err, "members", ReasonDuplicate)
	_, err = f.svc.UpdatePot(ctx, f.owner["B"], id, p.ID, PotPatch{Title: ptr("X")})
	wantErr(t, "B edits A's pot (B not admin)", err, access.ErrForbidden)
	_, err = f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{CustodianHouseholdID: optional(bID)})
	wantField(t, "custodian on an event", err, "custodianHouseholdId", "not_allowed")
	d, err := f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Members: &[]Member{{aID, 2}, {bID, 1}, {cID, 1}}})
	if err != nil || len(d.Members) != 3 || d.Balances[0].ShareMinor != 50 || d.Balances[2].ShareMinor != 25 {
		t.Fatalf("members replaced: %+v %v", d, err)
	}

	// A closed pot refuses entries and edits; reopening allows them again.
	if _, err := f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Closed: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	err = mk(EntryCreate{Kind: KindExpense, FromHouseholdID: aID, AmountMinor: 1})
	var ae *access.ArchivedError
	if !errors.As(err, &ae) || ae.Field != "potId" {
		t.Fatalf("entry in a closed pot: %v", err)
	}
	_, err = f.svc.UpdateEntry(ctx, f.owner["A"], id, p.ID, e.ID, EntryPatch{Note: ptr("x")})
	wantErr(t, "edit in a closed pot", err, access.ErrArchived)
	if _, err := f.svc.UpdatePot(ctx, f.owner["A"], id, p.ID, PotPatch{Closed: ptr(false)}); err != nil {
		t.Fatal(err)
	}

	// Bounds: the pot's sums stay within MaxPotSum.
	q(t, f.st, "UPDATE circle_pot_entries SET amount_minor = $1 WHERE id = $2 RETURNING id", MaxAmountMinor, e.ID)
	for range 8 {
		q(t, f.st, `INSERT INTO circle_pot_entries (pot_id, circle_id, kind, from_household_id, amount_minor, currency, created_by)
			VALUES ($1, $2, 'expense', $3, $4, 'UZS', $5) RETURNING id`, p.ID, id, aID, MaxAmountMinor, f.owner["A"])
	}
	// 9 × 10^13 = MaxPotSum exactly: one more unit is out of range.
	err = mk(EntryCreate{Kind: KindExpense, FromHouseholdID: aID, AmountMinor: 1})
	wantField(t, "over the pot bound", err, "amountMinor", "out_of_range")
	got, err := f.svc.GetPot(ctx, f.owner["A"], id, p.ID)
	if err != nil || got.TotalExpenseMinor != MaxPotSum {
		t.Fatalf("at the bound: %d %v", got.TotalExpenseMinor, err)
	}
	var sum int64
	for _, b := range got.Balances {
		sum += b.NetMinor
	}
	if sum != 0 {
		t.Fatalf("nets at the bound sum to %d", sum)
	}

	// At most MaxPotEntries entries per pot; pagination over them, newest
	// first, stable cursors (many on one date).
	p3 := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1})
	q(t, f.st, `WITH ins AS (INSERT INTO circle_pot_entries (pot_id, circle_id, kind, from_household_id, amount_minor, currency, created_by)
		SELECT $1, $2, 'expense', $3, 1, 'UZS', $4 FROM generate_series(1, $5) RETURNING 1) SELECT count(*) FROM ins`,
		p3.ID, id, aID, f.owner["A"], MaxPotEntries-1)
	f.expense(id, p3.ID, "A", 1)
	_, _, err = f.svc.CreateEntry(ctx, f.owner["A"], id, p3.ID, EntryCreate{Kind: KindExpense, FromHouseholdID: aID, AmountMinor: 1})
	var le *access.LimitError
	if !errors.As(err, &le) || le.Kind != LimitPotEntries || le.Max != MaxPotEntries {
		t.Fatalf("entry %d: %v", MaxPotEntries+1, err)
	}
	page, err := f.svc.ListEntries(ctx, f.owner["B"], id, p3.ID, 100, "")
	if err != nil || len(page.Items) != 100 || page.NextCursor == nil {
		t.Fatalf("page 1: %d %v", len(page.Items), err)
	}
	seen := map[int64]bool{}
	cur := ""
	for {
		pg, err := f.svc.ListEntries(ctx, f.owner["B"], id, p3.ID, 77, cur)
		if err != nil {
			t.Fatal(err)
		}
		for _, it := range pg.Items {
			if seen[it.ID] {
				t.Fatalf("entry %d twice", it.ID)
			}
			seen[it.ID] = true
		}
		if pg.NextCursor == nil {
			break
		}
		cur = *pg.NextCursor
	}
	if len(seen) != MaxPotEntries {
		t.Fatalf("paged %d entries", len(seen))
	}
}

func TestConfirmationFlow(t *testing.T) {
	f := newFam(t, "A", "B")
	ctx := context.Background()
	st := f.st
	id := f.circle("A", "B")
	p := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1})
	adultB := newUser(t, st, "B katta")
	addMember(t, st, f.hh["B"], adultB, "adult", "B katta")
	viewerB := newUser(t, st, "B koʻruvchi")
	addMember(t, st, f.hh["B"], viewerB, "viewer", "B koʻruvchi")

	tr := f.transfer(id, p.ID, "A", "B", 300)
	if tr.ConfirmStatus != StatusPending || tr.CanConfirm || !tr.CanEdit {
		t.Fatalf("as recorder: %+v", tr)
	}
	_, err := f.svc.ConfirmEntry(ctx, f.owner["A"], id, p.ID, tr.ID, Decision{Accept: true})
	wantErr(t, "the sender confirms", err, access.ErrForbidden)
	_, err = f.svc.ConfirmEntry(ctx, viewerB, id, p.ID, tr.ID, Decision{Accept: true})
	wantErr(t, "B's viewer confirms", err, access.ErrNotFound)
	page, _ := f.svc.ListEntries(ctx, adultB, id, p.ID, 0, "")
	if len(page.Items) != 1 || !page.Items[0].CanConfirm || page.Items[0].CanEdit || page.Items[0].CreatedByName != "Ega" {
		t.Fatalf("as receiver: %+v", page.Items)
	}

	// An edit after the receiver looked: the decision on the old version fails.
	seen := page.Items[0].UpdatedAt
	if _, err := f.svc.UpdateEntry(ctx, f.owner["A"], id, p.ID, tr.ID, EntryPatch{AmountMinor: ptr(int64(350))}); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.ConfirmEntry(ctx, adultB, id, p.ID, tr.ID, Decision{Accept: true, Version: &seen})
	wantErr(t, "stale version", err, ErrChanged)

	e, err := f.svc.ConfirmEntry(ctx, adultB, id, p.ID, tr.ID, Decision{Accept: false})
	if err != nil || e.ConfirmStatus != StatusRejected || e.CanConfirm {
		t.Fatalf("reject: %+v %v", e, err)
	}
	_, err = f.svc.ConfirmEntry(ctx, adultB, id, p.ID, tr.ID, Decision{Accept: true})
	wantErr(t, "decided twice", err, access.ErrConflict)
	// Rejected: out of the positions.
	if n := f.net(id, p.ID, "A"); n != 0 {
		t.Fatalf("rejected transfer counted: %d", n)
	}
	// Any edit of a rejected transfer (a note here) asks again; a note-only
	// edit of a pending one keeps it pending.
	e, _ = f.svc.UpdateEntry(ctx, f.owner["A"], id, p.ID, tr.ID, EntryPatch{Note: ptr("naqd")})
	if e.ConfirmStatus != StatusPending {
		t.Fatalf("note edit of a rejected transfer: %s", e.ConfirmStatus)
	}
	e, _ = f.svc.UpdateEntry(ctx, f.owner["A"], id, p.ID, tr.ID, EntryPatch{AmountMinor: ptr(int64(300))})
	if e.ConfirmStatus != StatusPending {
		t.Fatalf("amount edit: %s", e.ConfirmStatus)
	}
	if n := f.net(id, p.ID, "A"); n != 300 {
		t.Fatalf("pending transfer not counted: %d", n)
	}
	ver := e.UpdatedAt
	e, err = f.svc.ConfirmEntry(ctx, f.owner["B"], id, p.ID, tr.ID, Decision{Accept: true, Version: &ver})
	if err != nil || e.ConfirmStatus != StatusConfirmed {
		t.Fatalf("confirm: %+v %v", e, err)
	}
	ex := f.expense(id, p.ID, "A", 10)
	_, err = f.svc.ConfirmEntry(ctx, f.owner["B"], id, p.ID, ex.ID, Decision{Accept: true})
	wantErr(t, "confirm an expense", err, access.ErrConflict)

	// The application role cannot decide by writing the column (neither side).
	pending := f.transfer(id, p.ID, "A", "B", 7)
	for _, who := range []string{"A", "B"} {
		err = f.st.WithUser(ctx, f.owner[who], func(tx *store.Tx) error {
			_, err := tx.Raw.Exec(ctx, "UPDATE circle_pot_entries SET confirm_status = 'confirmed' WHERE id = $1", pending.ID)
			return err
		})
		if err == nil && count(t, st, "SELECT count(*) FROM circle_pot_entries WHERE id = $1 AND confirm_status = 'confirmed'", pending.ID) > 0 {
			t.Fatalf("%s set the status directly", who)
		}
	}
}

// TestEditDecisionRace: a decision taken on a version races an edit of the
// amount. Whatever the order, the entry ends pending with the new amount:
// the decision either failed or was reset by the edit; a transfer is never
// confirmed at an amount the receiver did not see.
func TestEditDecisionRace(t *testing.T) {
	f := newFam(t, "A", "B")
	ctx := context.Background()
	id := f.circle("A", "B")
	p := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1})
	for i := range 25 {
		tr := f.transfer(id, p.ID, "A", "B", 100)
		ver := tr.UpdatedAt
		var wg sync.WaitGroup
		var decided Entry
		var decErr, editErr error
		wg.Go(func() {
			decided, decErr = f.svc.ConfirmEntry(ctx, f.owner["B"], id, p.ID, tr.ID, Decision{Accept: true, Version: &ver})
		})
		wg.Go(func() {
			_, editErr = f.svc.UpdateEntry(ctx, f.owner["A"], id, p.ID, tr.ID, EntryPatch{AmountMinor: ptr(int64(200 + i))})
		})
		wg.Wait()
		if editErr != nil {
			t.Fatalf("edit: %v", editErr)
		}
		if decErr == nil && decided.AmountMinor != 100 {
			t.Fatalf("confirmed at %d, saw 100", decided.AmountMinor)
		}
		if decErr != nil && !errors.Is(decErr, access.ErrConflict) {
			t.Fatalf("decision: %v", decErr)
		}
		var status string
		var amount int64
		if err := f.st.Pool.QueryRow(ctx, "SELECT confirm_status, amount_minor FROM circle_pot_entries WHERE id = $1", tr.ID).Scan(&status, &amount); err != nil {
			t.Fatal(err)
		}
		if status != StatusPending || amount != int64(200+i) {
			t.Fatalf("round %d: %s %d", i, status, amount)
		}
		// At most 20 pending transfers from A in the pot: clear the round.
		if err := f.svc.DeleteEntry(ctx, f.owner["A"], id, p.ID, tr.ID); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRecordInOwnLedger(t *testing.T) {
	f := newFam(t, "A", "B")
	ctx := context.Background()
	st := f.st
	id := f.circle("A", "B")
	p := f.pot(id, "A", KindEvent, map[string]int32{"A": 1, "B": 1})
	cashA, foodA, salaryA := cashOf(t, st, f.hh["A"]), categoryOf(t, st, f.hh["A"], "food"), categoryOf(t, st, f.hh["A"], "salary")
	cashB, foodB, salaryB := cashOf(t, st, f.hh["B"]), categoryOf(t, st, f.hh["B"], "food"), categoryOf(t, st, f.hh["B"], "salary")
	txs := func(h int64) int64 {
		return count(t, st, "SELECT count(*) FROM transactions WHERE household_id = $1", h)
	}
	entries := func() int64 { return count(t, st, "SELECT count(*) FROM circle_pot_entries WHERE pot_id = $1", p.ID) }
	a0, b0 := txs(f.hh["A"]), txs(f.hh["B"])

	_, _, err := f.svc.CreateEntry(ctx, f.owner["A"], id, p.ID, EntryCreate{Kind: KindExpense, FromHouseholdID: f.hh["A"], AmountMinor: 900,
		Record: &Record{AccountID: cashA, CategoryID: foodA}, Note: "osh"})
	if err != nil {
		t.Fatal(err)
	}
	if txs(f.hh["A"]) != a0+1 || txs(f.hh["B"]) != b0 {
		t.Fatalf("transactions: A %d→%d, B %d→%d", a0, txs(f.hh["A"]), b0, txs(f.hh["B"]))
	}
	var typ, note string
	var amt int64
	if err := st.Pool.QueryRow(ctx, "SELECT type, amount_minor, note FROM transactions WHERE household_id = $1 ORDER BY id DESC LIMIT 1", f.hh["A"]).Scan(&typ, &amt, &note); err != nil {
		t.Fatal(err)
	}
	if typ != "expense" || amt != 900 || note != "Toʻy: osh" {
		t.Fatalf("recorded: %s %d %q", typ, amt, note)
	}

	// Failures roll the entry back with the transaction.
	n0, a1 := entries(), txs(f.hh["A"])
	bad := []struct {
		name string
		rec  Record
		want func(error) bool
	}{
		{"an income category", Record{cashA, salaryA}, func(err error) bool {
			var ve *access.ValidationError
			return errors.As(err, &ve) && ve.Fields["record.categoryId"] == "kind_mismatch"
		}},
		{"B's account", Record{cashB, foodA}, func(err error) bool { return errors.Is(err, access.ErrNotFound) }},
		{"B's category", Record{cashA, foodB}, func(err error) bool { return errors.Is(err, access.ErrNotFound) }},
	}
	for _, c := range bad {
		_, _, err := f.svc.CreateEntry(ctx, f.owner["A"], id, p.ID, EntryCreate{Kind: KindExpense, FromHouseholdID: f.hh["A"], AmountMinor: 5, Record: &c.rec})
		if !c.want(err) {
			t.Fatalf("%s: %v", c.name, err)
		}
	}
	usd := q(t, st, "INSERT INTO accounts (household_id, name, type, currency) VALUES ($1, 'Dollar', 'cash', 'USD') RETURNING id", f.hh["A"])
	_, _, err = f.svc.CreateEntry(ctx, f.owner["A"], id, p.ID, EntryCreate{Kind: KindExpense, FromHouseholdID: f.hh["A"], AmountMinor: 5, Record: &Record{usd, foodA}})
	wantErr(t, "an account in another currency", err, access.ErrCurrencyMismatch)
	// The ledger refuses after the entry was inserted (archived category): both roll back.
	q(t, st, "UPDATE categories SET archived_at = now() WHERE id = $1 RETURNING id", foodA)
	_, _, err = f.svc.CreateEntry(ctx, f.owner["A"], id, p.ID, EntryCreate{Kind: KindExpense, FromHouseholdID: f.hh["A"], AmountMinor: 5, Record: &Record{cashA, foodA}})
	var ae *access.ArchivedError
	if !errors.As(err, &ae) || ae.Field != "record.categoryId" {
		t.Fatalf("archived category: %v", err)
	}
	if entries() != n0 || txs(f.hh["A"]) != a1 {
		t.Fatalf("not rolled back: entries %d→%d, transactions %d→%d", n0, entries(), a1, txs(f.hh["A"]))
	}

	// An outgoing transfer is recorded as an expense; confirming with record
	// writes an income in the receiver's ledger.
	q(t, st, "UPDATE categories SET archived_at = NULL WHERE id = $1 RETURNING id", foodA)
	bID := f.hh["B"]
	tr, _, err := f.svc.CreateEntry(ctx, f.owner["A"], id, p.ID, EntryCreate{Kind: KindTransfer, FromHouseholdID: f.hh["A"], ToHouseholdID: &bID,
		AmountMinor: 400, Record: &Record{cashA, foodA}})
	if err != nil || txs(f.hh["A"]) != a1+1 {
		t.Fatalf("transfer with record: %v", err)
	}
	_, err = f.svc.ConfirmEntry(ctx, f.owner["B"], id, p.ID, tr.ID, Decision{Accept: true, Record: &Record{cashA, salaryA}})
	wantErr(t, "receiver records into A's ledger", err, access.ErrNotFound)
	_, err = f.svc.ConfirmEntry(ctx, f.owner["B"], id, p.ID, tr.ID, Decision{Accept: false, Record: &Record{cashB, salaryB}})
	wantField(t, "record on reject", err, "record", "not_allowed")
	if e, _ := f.svc.ListEntries(ctx, f.owner["B"], id, p.ID, 1, ""); e.Items[0].ConfirmStatus != StatusPending {
		t.Fatalf("a failed decision changed the status: %+v", e.Items[0])
	}
	_, err = f.svc.ConfirmEntry(ctx, f.owner["B"], id, p.ID, tr.ID, Decision{Accept: true, Record: &Record{cashB, salaryB}})
	if err != nil || txs(f.hh["B"]) != b0+1 || txs(f.hh["A"]) != a1+1 {
		t.Fatalf("confirm with record: %v (B %d)", err, txs(f.hh["B"]))
	}
	if err := st.Pool.QueryRow(ctx, "SELECT type, amount_minor FROM transactions WHERE household_id = $1 ORDER BY id DESC LIMIT 1", f.hh["B"]).Scan(&typ, &amt); err != nil || typ != "income" || amt != 400 {
		t.Fatalf("B's income: %s %d %v", typ, amt, err)
	}
}

func optional(v int64) (o httpx.Optional[int64]) {
	o.Set, o.Value = true, v
	return o
}
