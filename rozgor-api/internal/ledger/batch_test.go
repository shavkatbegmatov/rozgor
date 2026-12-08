package ledger_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

func opCreate(in ledger.NewTransaction) ledger.BatchOp {
	return ledger.BatchOp{Op: ledger.OpCreate, Create: &in}
}

func opUpdate(id int64, p ledger.TransactionPatch) ledger.BatchOp {
	return ledger.BatchOp{Op: ledger.OpUpdate, ID: &id, Patch: &p}
}

func opDelete(id int64) ledger.BatchOp { return ledger.BatchOp{Op: ledger.OpDelete, ID: &id} }

// expecting returns op with expectedUpdatedAt set.
func expecting(op ledger.BatchOp, at time.Time) ledger.BatchOp {
	op.ExpectedUpdatedAt = &at
	return op
}

func (f *fx) batchAs(user int64, ops ...ledger.BatchOp) ([]ledger.BatchResult, error) {
	return f.svc.ApplyBatch(ledger.ShowOwnSecrets(context.Background()), user, f.hh, ops)
}

func (f *fx) batch(ops ...ledger.BatchOp) []ledger.BatchResult {
	f.t.Helper()
	res, err := f.batchAs(f.user, ops...)
	if err != nil {
		f.t.Fatalf("batch: %v", err)
	}
	if len(res) != len(ops) {
		f.t.Fatalf("batch: %d results for %d operations", len(res), len(ops))
	}
	return res
}

func (f *fx) expense(amount int64, cat string) ledger.Transaction {
	f.t.Helper()
	return f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: amount, AccountID: f.cash, CategoryID: f.cats[cat]})
}

func (f *fx) exists(id int64) bool {
	f.t.Helper()
	return scalar(f.t, f.st, "SELECT count(*) FROM transactions WHERE id = $1", id) == 1
}

func (f *fx) get(id int64) ledger.Transaction {
	f.t.Helper()
	tr, err := f.svc.GetTransaction(context.Background(), f.user, f.hh, id)
	if err != nil {
		f.t.Fatalf("get %d: %v", id, err)
	}
	return tr
}

// footprint counts every row a batch could leave behind in the household.
func (f *fx) footprint() [5]int64 {
	f.t.Helper()
	return [5]int64{
		scalar(f.t, f.st, "SELECT count(*) FROM transactions WHERE household_id = $1", f.hh),
		scalar(f.t, f.st, "SELECT count(*) FROM postings WHERE household_id = $1", f.hh),
		scalar(f.t, f.st, "SELECT count(*) FROM audit_log WHERE household_id = $1", f.hh),
		scalar(f.t, f.st, "SELECT count(*) FROM notifications WHERE household_id = $1", f.hh),
		scalar(f.t, f.st, "SELECT count(*) FROM entry_aliases WHERE household_id = $1", f.hh),
	}
}

// expectOpErr: the batch failed at index (naming txID for an update or a
// delete) with an error that is want.
func expectOpErr(t *testing.T, what string, err error, index int, txID int64, want error) {
	t.Helper()
	var oe *ledger.OpError
	if !errors.As(err, &oe) || oe.Index != index || oe.TransactionID != txID || !errors.Is(err, want) {
		t.Fatalf("%s: got %v, want operation %d (transaction %d): %v", what, err, index, txID, want)
	}
}

// expectOpInvalid: the batch failed at index with field: reason.
func expectOpInvalid(t *testing.T, what string, err error, index int, txID int64, field, reason string) {
	t.Helper()
	var oe *ledger.OpError
	if !errors.As(err, &oe) || oe.Index != index || oe.TransactionID != txID {
		t.Fatalf("%s: got %v, want operation %d (transaction %d)", what, err, index, txID)
	}
	expectInvalid(t, what, err, field, reason)
}

func TestBatchEachOperation(t *testing.T) {
	f := newFixture(t, "UZS")
	f.fund(f.cash, 1_000_000)
	a, b := f.expense(100_000, "food"), f.expense(50_000, "food")
	res := f.batch(
		opCreate(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 30_000, AccountID: f.cash, CategoryID: f.cats["transport"], Note: "taksi"}),
		opUpdate(a.ID, ledger.TransactionPatch{AmountMinor: i64(120_000)}),
		opDelete(b.ID),
	)
	created := res[0].Transaction
	if created == nil || res[0].ID != created.ID || created.AmountMinor != 30_000 || created.Note != "taksi" || created.Source != ledger.SourceApp {
		t.Fatalf("create result: %+v", res[0])
	}
	if u := res[1].Transaction; res[1].ID != a.ID || u == nil || u.AmountMinor != 120_000 || !u.UpdatedAt.After(a.UpdatedAt) {
		t.Fatalf("update result: %+v", res[1])
	}
	if res[2].ID != b.ID || res[2].Transaction != nil || f.exists(b.ID) {
		t.Fatalf("delete result: %+v", res[2])
	}
	f.expectBalances("after the batch", map[int64]int64{f.cash: 1_000_000 - 30_000 - 120_000})
	// The audit trail is the single endpoints' one.
	for id, action := range map[int64]string{created.ID: "transaction.create", a.ID: "transaction.update", b.ID: "transaction.delete"} {
		if n := scalar(t, f.st, "SELECT count(*) FROM audit_log WHERE household_id = $1 AND entity_id = $2 AND action = $3", f.hh, id, action); n != 1 {
			t.Fatalf("%s of %d: %d audit rows", action, id, n)
		}
	}
}

// Splitting and merging are the client's update + create / update + delete.
func TestBatchSplitAndMerge(t *testing.T) {
	f := newFixture(t, "UZS")
	f.fund(f.cash, 1_000_000)
	whole := f.expense(100_000, "food")
	res := f.batch(
		opUpdate(whole.ID, ledger.TransactionPatch{AmountMinor: i64(60_000)}),
		opCreate(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 40_000, AccountID: f.cash, CategoryID: f.cats["transport"],
			OccurredAt: &whole.OccurredAt}),
	)
	if res[0].Transaction.AmountMinor != 60_000 || *res[1].Transaction.CategoryID != f.cats["transport"] ||
		!res[1].Transaction.OccurredAt.Equal(whole.OccurredAt) {
		t.Fatalf("split: %+v %+v", res[0].Transaction, res[1].Transaction)
	}
	f.expectBalances("split", map[int64]int64{f.cash: 900_000})

	x, y := f.expense(30_000, "food"), f.expense(20_000, "food")
	f.batch(
		opUpdate(x.ID, ledger.TransactionPatch{AmountMinor: i64(50_000), Note: ptr("birlashtirildi")}),
		opDelete(y.ID),
	)
	if f.exists(y.ID) {
		t.Fatal("merged-away transaction still exists")
	}
	f.expectBalances("merge", map[int64]int64{f.cash: 850_000})
	food := scalar(t, f.st, `SELECT COALESCE(SUM(amount_minor), 0) FROM postings WHERE household_id = $1 AND category_id = $2`, f.hh, f.cats["food"])
	if food != 60_000+50_000 {
		t.Fatalf("food postings %d", food)
	}
}

// A failing operation leaves nothing behind: no rows, postings, audit
// entries, notifications or learned phrases of the operations before it.
func TestBatchAllOrNothing(t *testing.T) {
	f := newFixture(t, "UZS")
	f.fund(f.cash, 1_000_000)
	adultUser := newUser(t, f.st)
	adult := f.addMember(adultUser, "adult")
	adultCard := f.ownedAccount("Karta", "UZS", &adult)
	a, gone := f.expense(10_000, "food"), f.expense(20_000, "food")
	before, requests := f.footprint(), f.requestsFor(adultUser)
	steps := []ledger.BatchOp{
		opCreate(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1_000, AccountID: f.cash, CategoryID: f.cats["food"], RememberPhrase: "Korzinka"}),
		opUpdate(a.ID, ledger.TransactionPatch{AmountMinor: i64(15_000)}),
		// Asks the adult to confirm: a notification, rolled back with the rest.
		opCreate(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 5_000, AccountID: f.cash, ToAccountID: adultCard.ID}),
		opDelete(gone.ID),
	}
	missing := gone.ID + 1_000_000
	_, err := f.batchAs(f.user, append(steps, opUpdate(missing, ledger.TransactionPatch{Note: ptr("x")}))...)
	expectOpErr(t, "missing transaction", err, 4, missing, access.ErrNotFound)
	_, err = f.batchAs(f.user, append(steps, opCreate(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["salary"]}))...)
	expectOpInvalid(t, "kind mismatch", err, 4, 0, "categoryId", ledger.ReasonKindMismatch)
	if after := f.footprint(); after != before || f.requestsFor(adultUser) != requests {
		t.Fatalf("a failed batch left rows behind: %v → %v", before, after)
	}
	f.expectBalances("unchanged", map[int64]int64{f.cash: 1_000_000 - 30_000, adultCard.ID: 0})
	if got := f.get(a.ID); got.AmountMinor != 10_000 || !got.UpdatedAt.Equal(a.UpdatedAt) {
		t.Fatalf("a failed batch changed %+v", got)
	}
	// The same steps on their own commit, with their side effects.
	f.batch(steps...)
	if f.requestsFor(adultUser) != requests+1 {
		t.Fatal("the confirmation request of a batch transfer was not queued")
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM entry_aliases WHERE household_id = $1 AND category_id = $2", f.hh, f.cats["food"]); n != 1 {
		t.Fatalf("learned phrases: %d", n)
	}
}

// The batch's own validation, and that the caller's role is checked first.
func TestBatchValidationAndRoles(t *testing.T) {
	f := newFixture(t, "UZS")
	a := f.expense(1_000, "food")
	_, err := f.batchAs(f.user)
	expectInvalid(t, "nil", err, "operations", "required")
	_, err = f.svc.ApplyBatch(context.Background(), f.user, f.hh, []ledger.BatchOp{})
	expectInvalid(t, "empty", err, "operations", access.ReasonOutOfRange)
	many := make([]ledger.BatchOp, ledger.MaxBatchOperations+1)
	for i := range many {
		many[i] = opDelete(int64(i + 1))
	}
	_, err = f.batchAs(f.user, many...)
	expectInvalid(t, "over the cap", err, "operations", access.ReasonOutOfRange)

	receipt := ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1_000, AccountID: f.cash, CategoryID: f.cats["food"],
		ReceiptRef: "t=EP000000000001&r=1&c=20261201120000&s=1"}
	lines := ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1_000, AccountID: f.cash, CategoryID: f.cats["food"],
		ReceiptItems: []ledger.ReceiptItemInput{}}
	for name, c := range map[string]struct {
		ops           []ledger.BatchOp
		field, reason string
	}{
		"same id twice":       {[]ledger.BatchOp{opDelete(a.ID + 7), opUpdate(a.ID, ledger.TransactionPatch{Note: ptr("x")}), opDelete(a.ID)}, "operations.2.id", ledger.ReasonDuplicate},
		"unknown op":          {[]ledger.BatchOp{{Op: "move", ID: &a.ID}}, "operations.0.op", "invalid"},
		"no op":               {[]ledger.BatchOp{{ID: &a.ID}}, "operations.0.op", "required"},
		"update without id":   {[]ledger.BatchOp{{Op: ledger.OpUpdate, Patch: &ledger.TransactionPatch{Note: ptr("x")}}}, "operations.0.id", "required"},
		"update, no patch":    {[]ledger.BatchOp{{Op: ledger.OpUpdate, ID: &a.ID}}, "operations.0.patch", "required"},
		"update, empty patch": {[]ledger.BatchOp{opUpdate(a.ID, ledger.TransactionPatch{})}, "operations.0.patch", "required"},
		"create, no body":     {[]ledger.BatchOp{{Op: ledger.OpCreate}}, "operations.0.transaction", "required"},
		"create with an id": {[]ledger.BatchOp{opDelete(a.ID + 9), {Op: ledger.OpCreate, ID: &a.ID, Create: &ledger.NewTransaction{}}},
			"operations.1.id", access.ReasonNotAllowed},
		"delete with a patch": {[]ledger.BatchOp{{Op: ledger.OpDelete, ID: &a.ID, Patch: &ledger.TransactionPatch{Note: ptr("x")}}}, "operations.0.patch", access.ReasonNotAllowed},
		// Receipts are recorded one by one (createTransaction).
		"a receipt":     {[]ledger.BatchOp{opDelete(a.ID + 9), opCreate(receipt)}, "operations.1.transaction.receiptRef", access.ReasonNotAllowed},
		"receipt lines": {[]ledger.BatchOp{opCreate(lines)}, "operations.0.transaction.receiptItems", access.ReasonNotAllowed},
		"a receipt, otherwise refused": {[]ledger.BatchOp{{Op: ledger.OpCreate, Create: &receipt, Invalid: access.Invalid("type", "required")}},
			"operations.0.transaction.receiptRef", access.ReasonNotAllowed},
	} {
		before := f.footprint()
		_, err := f.batchAs(f.user, c.ops...)
		expectInvalid(t, name, err, c.field, c.reason)
		if oe := (*ledger.OpError)(nil); errors.As(err, &oe) {
			t.Fatalf("%s: reported as operation %d's error, not the batch's", name, oe.Index)
		}
		if f.footprint() != before {
			t.Fatalf("%s: rows written", name)
		}
	}
	// The handler's own refusal of a create body is that operation's error,
	// reported in list order (after an earlier failing operation).
	bad := ledger.BatchOp{Op: ledger.OpCreate, Create: &ledger.NewTransaction{}, Invalid: access.Invalid("type", "required")}
	_, err = f.batchAs(f.user, opUpdate(a.ID, ledger.TransactionPatch{Note: ptr("ok")}), bad)
	expectOpInvalid(t, "handler's refusal", err, 1, 0, "type", "required")
	_, err = f.batchAs(f.user, opDelete(a.ID+1_000_000), bad)
	expectOpErr(t, "earlier failure first", err, 0, a.ID+1_000_000, access.ErrNotFound)

	// Roles: 403 before anything else, also for a batch that is invalid.
	for _, role := range []string{"proxy", "viewer", "child"} {
		u := newUser(t, f.st)
		f.addMember(u, role)
		for _, ops := range [][]ledger.BatchOp{nil, {opDelete(a.ID)}} {
			if _, err := f.batchAs(u, ops...); !errors.Is(err, access.ErrForbidden) {
				t.Fatalf("%s: %v", role, err)
			}
		}
	}
	other := newFixture(t, "UZS")
	if _, err := other.batchAs(f.user, opDelete(other.expense(1, "food").ID)); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("not a member: %v", err)
	}
	// Another household's transaction is 404 at its index, and nothing of the
	// batch is applied.
	_, err = f.batchAs(f.user, opUpdate(a.ID, ledger.TransactionPatch{Note: ptr("changed")}), opDelete(other.expense(1, "food").ID))
	var oe *ledger.OpError
	if !errors.As(err, &oe) || oe.Index != 1 || !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("foreign transaction: %v", err)
	}
	if f.get(a.ID).Note != "" || other.footprint()[0] != 2 {
		t.Fatal("a batch naming a foreign transaction changed something")
	}
}

// expectedUpdatedAt: the value the API returns always matches; any change
// since (an edit, a moved fee, a confirmation) is ErrTransactionChanged.
func TestBatchExpectedUpdatedAt(t *testing.T) {
	f := newFixture(t, "UZS")
	f.fund(f.cash, 1_000_000)
	// The version as a client reads it: the JSON the API writes.
	version := func(tr ledger.Transaction) time.Time {
		t.Helper()
		b, err := json.Marshal(tr)
		if err != nil {
			t.Fatal(err)
		}
		var v struct {
			UpdatedAt string `json:"updatedAt"`
		}
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		at, err := time.Parse(time.RFC3339Nano, v.UpdatedAt)
		if err != nil {
			t.Fatal(err)
		}
		return at
	}
	a := f.expense(1_000, "food")
	listed := func(id int64) ledger.Transaction {
		page, err := f.svc.ListTransactions(context.Background(), f.user, f.hh, ledger.Filter{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		for _, tr := range page.Items {
			if tr.ID == id {
				return tr
			}
		}
		t.Fatalf("%d not listed", id)
		return ledger.Transaction{}
	}
	for i := range 5 { // created, then each batch's result, then the list's copy
		res := f.batch(expecting(opUpdate(a.ID, ledger.TransactionPatch{AmountMinor: i64(int64(2_000 + i))}), version(a)))
		a = *res[0].Transaction
		if i%2 == 1 {
			a = listed(a.ID)
		}
	}
	stale := version(a)
	f.update(a.ID, ledger.TransactionPatch{Note: ptr("boshqa qurilmada")})
	_, err := f.batchAs(f.user, opUpdate(a.ID+1_000_000, ledger.TransactionPatch{Note: ptr("x")}))
	expectOpErr(t, "unknown id with no version", err, 0, a.ID+1_000_000, access.ErrNotFound)
	_, err = f.batchAs(f.user, expecting(opDelete(a.ID), stale))
	expectOpErr(t, "stale delete", err, 0, a.ID, ledger.ErrTransactionChanged)
	if !errors.Is(err, access.ErrConflict) || !f.exists(a.ID) {
		t.Fatalf("stale delete: %v", err)
	}
	if at := f.get(a.ID).UpdatedAt; at.Nanosecond()%int(time.Millisecond) != 0 {
		// A client that drops the microseconds (a JS Date) does not match.
		_, err = f.batchAs(f.user, expecting(opDelete(a.ID), at.Truncate(time.Millisecond)))
		expectOpErr(t, "milliseconds only", err, 0, a.ID, ledger.ErrTransactionChanged)
	}

	// A transfer whose source moves takes its fee along (a new version of
	// the fee). An operation on the fee in the same batch is compared with
	// the version the batch found, not with what the batch itself wrote.
	card := f.account("Karta", "card", "UZS", 0)
	f.fund(card.ID, 500_000)
	tr := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 10_000, AccountID: f.cash, ToAccountID: card.ID, FeeMinor: 100})
	fee := f.get(scalar(t, f.st, "SELECT id FROM transactions WHERE related_id = $1", tr.ID))
	other := f.account("Boshqa", "cash", "UZS", 0)
	f.fund(other.ID, 500_000)
	res := f.batch(
		expecting(opUpdate(tr.ID, ledger.TransactionPatch{AccountID: &other.ID}), version(tr)),
		expecting(opUpdate(fee.ID, ledger.TransactionPatch{Note: ptr("bank")}), version(fee)),
	)
	if moved := res[1].Transaction; *moved.AccountID != other.ID || moved.Note != "bank" {
		t.Fatalf("fee: %+v", moved)
	}
	_, err = f.batchAs(f.user, expecting(opUpdate(fee.ID, ledger.TransactionPatch{Note: ptr("x")}), version(fee)))
	expectOpErr(t, "fee changed by the earlier batch", err, 0, fee.ID, ledger.ErrTransactionChanged)

	// A confirmation decision is a change too (updated_at is set by the
	// database on every update of the row).
	adultUser := newUser(t, f.st)
	adult := f.addMember(adultUser, "adult")
	adultCard := f.ownedAccount("Uning kartasi", "UZS", &adult)
	asked := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 1_000, AccountID: f.cash, ToAccountID: adultCard.ID})
	if _, err := f.svc.ConfirmTransaction(context.Background(), adultUser, f.hh, asked.ID, true); err != nil {
		t.Fatal(err)
	}
	_, err = f.batchAs(f.user, expecting(opUpdate(asked.ID, ledger.TransactionPatch{Note: ptr("x")}), version(asked)))
	expectOpErr(t, "confirmed meanwhile", err, 0, asked.ID, ledger.ErrTransactionChanged)
}

// A transfer's fee goes with it; naming the fee after its transfer in the
// same batch is 404 at that operation (it no longer exists), and the batch is
// not applied.
func TestBatchTransferFee(t *testing.T) {
	f := newFixture(t, "UZS")
	f.fund(f.cash, 1_000_000)
	card := f.account("Karta", "card", "UZS", 0)
	tr := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 100_000, AccountID: f.cash, ToAccountID: card.ID, FeeMinor: 1_000})
	fee := scalar(t, f.st, "SELECT id FROM transactions WHERE related_id = $1", tr.ID)
	_, err := f.batchAs(f.user, opDelete(tr.ID), opDelete(fee))
	expectOpErr(t, "fee after its transfer", err, 1, fee, access.ErrNotFound)
	if !f.exists(tr.ID) || !f.exists(fee) {
		t.Fatal("the failed batch deleted something")
	}
	f.batch(opDelete(tr.ID))
	if f.exists(fee) {
		t.Fatal("the fee outlived its transfer")
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM audit_log WHERE entity_id = $1 AND action = 'transaction.delete'", fee); n != 1 {
		t.Fatalf("fee delete audited %d times", n)
	}
	f.expectBalances("deleted", map[int64]int64{f.cash: 1_000_000, card.ID: 0})
}

// Results show the transactions as the whole batch left them: an operation
// on a fee followed by one that moves its transfer shows the fee on the new
// account; followed by one that deletes the transfer, it shows no
// transaction (the fee went with it).
func TestBatchResultsAtTheEnd(t *testing.T) {
	f := newFixture(t, "UZS")
	f.fund(f.cash, 1_000_000)
	card := f.account("Karta", "card", "UZS", 0)
	other := f.account("Boshqa", "cash", "UZS", 0)
	f.fund(other.ID, 1_000_000)
	asJSON := func(v any) string {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	transfer := func() (tr, fee int64) {
		tr = f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 10_000, AccountID: f.cash, ToAccountID: card.ID, FeeMinor: 100}).ID
		return tr, scalar(t, f.st, "SELECT id FROM transactions WHERE related_id = $1", tr)
	}

	tr, fee := transfer()
	res := f.batch(
		opUpdate(fee, ledger.TransactionPatch{Note: ptr("bank")}),
		opUpdate(tr, ledger.TransactionPatch{AccountID: &other.ID}),
	)
	if got := res[0].Transaction; res[0].ID != fee || got == nil || *got.AccountID != other.ID || got.Note != "bank" ||
		asJSON(*got) != asJSON(f.get(fee)) {
		t.Fatalf("fee result: %+v, stored %+v", got, f.get(fee))
	}
	if got := res[1].Transaction; asJSON(*got) != asJSON(f.get(tr)) {
		t.Fatalf("transfer result: %+v", got)
	}

	tr, fee = transfer()
	res = f.batch(
		opUpdate(fee, ledger.TransactionPatch{Note: ptr("bank")}),
		opCreate(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1_000, AccountID: f.cash, CategoryID: f.cats["food"]}),
		opDelete(tr),
	)
	if res[0].ID != fee || res[0].Transaction != nil || res[2].ID != tr || res[2].Transaction != nil || f.exists(fee) {
		t.Fatalf("fee deleted with its transfer: %s", asJSON(res))
	}
	if got := res[1].Transaction; got == nil || res[1].ID != got.ID || asJSON(*got) != asJSON(f.get(got.ID)) {
		t.Fatalf("create result: %s", asJSON(res[1]))
	}
	if !strings.Contains(asJSON(res[0]), `"transaction":null`) {
		t.Fatalf("wire form: %s", asJSON(res[0]))
	}
}

// Each operation's checks see the state the operations before it left: an
// order that takes an external debt's balance below zero on the way is
// refused, the other order is not.
func TestBatchIntermediateState(t *testing.T) {
	f := newFixture(t, "UZS")
	f.fund(f.cash, 1_000_000)
	d := f.newDebt(ledger.DebtCreate{Direction: ledger.DebtLent, Initial: &ledger.DebtInitial{AmountMinor: 100_000, AccountID: f.cash}})
	lent := scalar(t, f.st, "SELECT id FROM transactions WHERE debt_id = $1 AND type = 'debt_out'", d.ID)
	repaid := f.create(ledger.NewTransaction{Type: ledger.TypeDebtIn, AmountMinor: 80_000, AccountID: f.cash, DebtID: d.ID})
	_, err := f.batchAs(f.user,
		opUpdate(repaid.ID, ledger.TransactionPatch{AmountMinor: i64(120_000)}), // −20 000 on the way
		opUpdate(lent, ledger.TransactionPatch{AmountMinor: i64(150_000)}),
	)
	expectOpInvalid(t, "negative on the way", err, 0, repaid.ID, "amountMinor", access.ReasonOutOfRange)
	f.expectDebt("refused", d.ID, 20_000)
	f.batch(
		opUpdate(lent, ledger.TransactionPatch{AmountMinor: i64(150_000)}),
		opUpdate(repaid.ID, ledger.TransactionPatch{AmountMinor: i64(120_000)}),
	)
	f.expectDebt("applied", d.ID, 30_000)
}

// Sealed secret expenses: only the author edits them (403 at the index), and
// the author's batch result shows the real category and note.
func TestBatchSecretExpenses(t *testing.T) {
	s := newSecretFx(t)
	res := s.batch(opUpdate(s.gift.ID, ledger.TransactionPatch{Note: ptr(giftNote + "!")}))
	if got := res[0].Transaction; !got.Secret || *got.CategoryID != s.cats["gifts"] || got.Note != giftNote+"!" || got.SecretUntil == nil {
		t.Fatalf("own secret in the result: %+v", got)
	}
	mine, _, err := s.svc.CreateTransaction(ledger.ShowOwnSecrets(context.Background()), s.adultUser, s.hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 1_000, AccountID: s.cash, CategoryID: s.cats["gifts"], Note: "Sovgʻa", SecretUntil: &s.until,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []ledger.BatchOp{opUpdate(mine.ID, ledger.TransactionPatch{AmountMinor: i64(2_000)}), opDelete(mine.ID)} {
		_, err := s.batchAs(s.user, opUpdate(s.gift.ID, ledger.TransactionPatch{Note: ptr("x")}), op)
		expectOpErr(t, "another author's secret", err, 1, mine.ID, access.ErrForbidden)
	}
	if s.get(s.user, true).Note != giftNote+"!" {
		t.Fatal("the failed batch changed the owner's secret")
	}
	// And the adult's batch on its own one.
	res, err = s.batchAs(s.adultUser, opUpdate(mine.ID, ledger.TransactionPatch{Note: ptr("Sovgʻa 2")}))
	if err != nil || res[0].Transaction.Note != "Sovgʻa 2" {
		t.Fatalf("adult's own secret: %v %+v", err, res)
	}
}

// Opening and adjustment transactions belong to account management, which
// the batch's roles (owner, adult) have.
func TestBatchOpeningAndAdjustment(t *testing.T) {
	f := newFixture(t, "UZS")
	adultUser := newUser(t, f.st)
	f.addMember(adultUser, "adult")
	acc := f.account("Omonat", "deposit", "UZS", 50_000)
	opening := scalar(t, f.st, "SELECT id FROM transactions WHERE account_id = $1 AND type = 'opening'", acc.ID)
	_, adj, err := f.svc.AdjustAccount(context.Background(), f.user, f.hh, acc.ID, 70_000, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.batchAs(adultUser, opUpdate(opening, ledger.TransactionPatch{AmountMinor: i64(-5_000)}), opDelete(adj.ID)); err != nil {
		t.Fatal(err)
	}
	f.expectBalances("opening and adjustment", map[int64]int64{acc.ID: -5_000})
}

func TestBatchClientIDReplay(t *testing.T) {
	f := newFixture(t, "UZS")
	f.fund(f.cash, 100_000)
	const key = "4b0f6a2e-2d0c-4c8e-9a51-0d6f1f6c2a11"
	in := ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 3_000, AccountID: f.cash, CategoryID: f.cats["food"], ClientID: key}
	first := f.batch(opCreate(in))[0]
	rows := f.footprint()
	again := f.batch(opCreate(in))[0]
	if again.ID != first.ID || again.Transaction.AmountMinor != 3_000 || f.footprint() != rows {
		t.Fatalf("replay: %+v, rows %v → %v", again, rows, f.footprint())
	}
	in.AmountMinor = 4_000
	_, err := f.batchAs(f.user, opCreate(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["food"]}), opCreate(in))
	expectOpErr(t, "same key, other content", err, 1, 0, access.ErrConflict)
	if f.footprint() != rows {
		t.Fatal("the refused replay wrote rows")
	}
}

// Batches touching the same transactions in different orders, and single
// edits of the same rows meanwhile, never deadlock: the batch takes its locks
// up front in the order every writer uses. Batches of one household run one
// at a time: one that finds another running is told to retry (ErrBatchBusy)
// and is sent again here.
func TestBatchConcurrentOppositeOrders(t *testing.T) {
	f := newFixture(t, "UZS")
	f.fund(f.cash, 10_000_000)
	card := f.account("Karta", "card", "UZS", 0)
	spare := f.account("Zaxira", "cash", "UZS", 0)
	f.fund(spare.ID, 10_000_000)
	t1, t2, t3 := f.expense(1_000, "food"), f.expense(2_000, "food"), f.expense(3_000, "transport")
	tr := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 5_000, AccountID: f.cash, ToAccountID: card.ID, FeeMinor: 50})
	fee := scalar(t, f.st, "SELECT id FROM transactions WHERE related_id = $1", tr.ID)
	ids := []int64{t1.ID, t2.ID, t3.ID, tr.ID, fee}

	const rounds = 15
	var (
		wg      sync.WaitGroup
		mu      sync.Mutex
		retries []string
		failure []string
	)
	run := func(name string, step func(i int) error) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range rounds {
				err := step(i)
				for errors.Is(err, ledger.ErrBatchBusy) {
					time.Sleep(time.Millisecond) // another batch's turn
					err = step(i)
				}
				var ce *access.ConflictError
				mu.Lock()
				switch {
				case err == nil:
				case errors.As(err, &ce) && ce.Reason == ledger.ReasonRetry:
					retries = append(retries, name+": "+err.Error())
				default:
					failure = append(failure, name+": "+err.Error())
				}
				mu.Unlock()
			}
		}()
	}
	batchOver := func(order []int64) func(i int) error {
		return func(i int) error {
			ops := make([]ledger.BatchOp, 0, len(order))
			for _, id := range order {
				ops = append(ops, opUpdate(id, ledger.TransactionPatch{AmountMinor: i64(int64(100 + i))}))
			}
			_, err := f.batchAs(f.user, ops...)
			return err
		}
	}
	run("ascending", batchOver(ids))
	run("descending", batchOver([]int64{fee, tr.ID, t3.ID, t2.ID, t1.ID}))
	run("mixed", batchOver([]int64{t2.ID, fee, t1.ID, tr.ID, t3.ID}))
	run("single edits", func(i int) error {
		_, err := f.svc.UpdateTransaction(context.Background(), f.user, f.hh, ids[i%len(ids)], ledger.TransactionPatch{Note: ptr("bitta")})
		return err
	})
	run("moving the transfer's source", func(i int) error { // the fee follows: transfer row, fee row, accounts
		src := f.cash
		if i%2 == 0 {
			src = spare.ID
		}
		_, err := f.svc.UpdateTransaction(context.Background(), f.user, f.hh, tr.ID, ledger.TransactionPatch{AccountID: &src})
		return err
	})
	wg.Wait()
	if len(failure) > 0 {
		t.Fatalf("%d failures, e.g. %s", len(failure), failure[0])
	}
	if len(retries) > 0 {
		t.Fatalf("%d batches were stopped (deadlock or timeout), e.g. %s", len(retries), retries[0])
	}
	f.checkInvariants("after the concurrent batches")
}

// waitedFor reports whether a backend of this database has been waiting for
// a lock of locktype for at least d, by the server's clock.
func waitedFor(t *testing.T, st *store.Store, locktype string, d time.Duration) bool {
	t.Helper()
	return scalar(t, st, `SELECT count(*) FROM pg_locks l JOIN pg_database d ON d.oid = l.database
		WHERE d.datname = current_database() AND NOT l.granted AND l.locktype = $1
		  AND l.waitstart <= clock_timestamp() - make_interval(secs => $2)`, locktype, d.Seconds()) > 0
}

// expectRetry: err is one of the batch's retryable conflicts, want, and its
// HTTP form is 409 conflict with details.reason retry.
func expectRetry(t *testing.T, what string, err, want error) {
	t.Helper()
	var ce *access.ConflictError
	if !errors.Is(err, want) || !errors.As(err, &ce) || ce.Reason != ledger.ReasonRetry {
		t.Fatalf("%s: got %v, want %v", what, err, want)
	}
	var he *httpx.Error
	if !errors.As(access.HTTP(err), &he) || he.Status != 409 || he.Code != httpx.CodeConflict || he.Details["reason"] != ledger.ReasonRetry {
		t.Fatalf("%s: HTTP form %+v", what, he)
	}
	if oe := (*ledger.OpError)(nil); errors.As(err, &oe) {
		t.Fatalf("%s: reported as operation %d's error", what, oe.Index)
	}
}

// A deadlock the database resolves by aborting the batch is a retryable 409
// (conflict, reason retry), never a 500, and nothing of the batch is written.
// The other party here takes the locks in the wrong order on purpose. Of two
// waiters the database aborts the one whose deadlock check (deadlock_timeout
// after its wait began) runs first, so the other party starts to wait only
// once the server shows the batch waiting for a while: timers a few
// milliseconds apart fire in either order (Windows ticks are ~16 ms). Should
// the other party be aborted all the same, the batch goes through and the
// scenario is run again.
func TestBatchDeadlockIsRetryable(t *testing.T) {
	f := newFixture(t, "UZS")
	f.fund(f.cash, 100_000)
	ctx := context.Background()
	for attempt := 1; ; attempt++ {
		a := f.expense(1_000, "food")
		before := f.footprint()
		holder, err := f.st.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := holder.Exec(ctx, "SELECT pg_advisory_xact_lock($1::int, $2::int)", access.LockClassAccountBalance, int32(f.cash)); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() {
			_, err := f.batchAs(f.user, opUpdate(a.ID, ledger.TransactionPatch{AmountMinor: i64(2_000)}))
			done <- err
		}()
		// The batch holds a's row and waits for the account.
		waitFor(t, "the batch waiting for the account", func() bool { return waitedFor(t, f.st, "advisory", 300*time.Millisecond) })
		_, lockErr := holder.Exec(ctx, "SELECT 1 FROM transactions WHERE id = $1 FOR UPDATE", a.ID)
		_ = holder.Rollback(ctx)
		err = <-done
		if lockErr != nil {
			if !access.Aborted(lockErr) || err != nil || attempt == 5 {
				t.Fatalf("attempt %d: the other party: %v; the batch: %v", attempt, lockErr, err)
			}
			t.Logf("attempt %d: the other party was aborted: %v", attempt, lockErr)
			continue
		}
		expectRetry(t, "deadlock", err, ledger.ErrBatchAborted)
		if f.footprint() != before || f.get(a.ID).AmountMinor != 1_000 {
			t.Fatal("the aborted batch left changes")
		}
		return
	}
}

// One batch at a time in a household: a second one is told to retry at once,
// without waiting and without doing anything — after the batch's own checks,
// so a malformed batch still gets its 422. Other households are not held up.
func TestBatchOneAtATime(t *testing.T) {
	f := newFixture(t, "UZS")
	f.fund(f.cash, 100_000)
	a := f.expense(1_000, "food")
	release := holdRow(t, f.st, "SELECT pg_advisory_xact_lock($1::int, $2::int)", access.LockClassBatch, int32(f.hh))
	before := f.footprint()
	_, err := f.batchAs(f.user, opUpdate(a.ID, ledger.TransactionPatch{Note: ptr("x")}), opCreate(ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["food"]}))
	expectRetry(t, "busy", err, ledger.ErrBatchBusy)
	if f.footprint() != before || f.get(a.ID).Note != "" {
		t.Fatal("a busy batch did something")
	}
	_, err = f.batchAs(f.user)
	expectInvalid(t, "malformed while busy", err, "operations", "required")
	other := newFixture(t, "UZS")
	other.batch(opCreate(ledger.NewTransaction{Type: ledger.TypeIncome, AmountMinor: 1, AccountID: other.cash, CategoryID: other.cats["salary"]}))
	release()
	if res := f.batch(opUpdate(a.ID, ledger.TransactionPatch{Note: ptr("x")})); res[0].Transaction.Note != "x" {
		t.Fatalf("after the other batch: %+v", res[0])
	}
}

// withBatchTimeouts sets the batch's deadline and lock timeout (and hook) for
// one test.
func withBatchTimeouts(t *testing.T, total, lock time.Duration, hook func(ctx context.Context)) {
	ledger.SetBatchTimeouts(total, lock)
	ledger.SetBatchHook(hook)
	t.Cleanup(func() {
		ledger.SetBatchTimeouts(0, 0)
		ledger.SetBatchHook(nil)
	})
}

// A batch that reaches its deadline is rolled back and told to retry, also
// when its last statement has already run: past the deadline nothing is
// committed. The hook holds the finished batch until its deadline passes;
// a deadline so short that the batch's own work reaches it first ends the
// same way, and is lengthened until the hook is reached.
func TestBatchDeadlineBeforeCommit(t *testing.T) {
	f := newFixture(t, "UZS")
	f.fund(f.cash, 100_000)
	a := f.expense(1_000, "food")
	before := f.footprint()
	for deadline := 100 * time.Millisecond; ; deadline *= 2 {
		reached := false
		withBatchTimeouts(t, deadline, 0, func(ctx context.Context) {
			reached = true
			<-ctx.Done()
		})
		_, err := f.batchAs(f.user, opUpdate(a.ID, ledger.TransactionPatch{AmountMinor: i64(2_000)}), opCreate(ledger.NewTransaction{
			Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["food"]}))
		expectRetry(t, "past the deadline", err, ledger.ErrBatchTimeout)
		if f.footprint() != before || f.get(a.ID).AmountMinor != 1_000 {
			t.Fatal("a batch past its deadline was committed")
		}
		if reached {
			break
		}
		if deadline > 10*time.Second {
			t.Fatal("the batch never reached its commit")
		}
	}
	// Within it, the same batch commits.
	withBatchTimeouts(t, 0, 0, func(ctx context.Context) {})
	f.batch(opUpdate(a.ID, ledger.TransactionPatch{AmountMinor: i64(2_000)}))
}

// A batch waiting for a lock that is held longer than its lock timeout is
// told to retry, and nothing is written. It was rolled back before the
// answer: the household's next batch runs at once.
func TestBatchLockTimeout(t *testing.T) {
	f := newFixture(t, "UZS")
	f.fund(f.cash, 100_000)
	a, b := f.expense(1_000, "food"), f.expense(1_000, "food")
	before := f.footprint()
	release := holdRow(t, f.st, "SELECT 1 FROM transactions WHERE id = $1 FOR UPDATE", a.ID)
	withBatchTimeouts(t, time.Hour, 100*time.Millisecond, nil)
	_, err := f.batchAs(f.user, opUpdate(b.ID, ledger.TransactionPatch{Note: ptr("b")}), opUpdate(a.ID, ledger.TransactionPatch{AmountMinor: i64(2_000)}))
	expectRetry(t, "lock timeout", err, ledger.ErrBatchLockTimeout)
	if f.footprint() != before || f.get(a.ID).AmountMinor != 1_000 || f.get(b.ID).Note != "" {
		t.Fatal("a stopped batch left changes")
	}
	f.batch(opUpdate(b.ID, ledger.TransactionPatch{Note: ptr("b")}))
	release()
	f.batch(opUpdate(a.ID, ledger.TransactionPatch{AmountMinor: i64(2_000)}))
}

// A batch waiting for a lock past its deadline is told to retry, and nothing
// is written. Its database side, which the dropped connection alone does not
// stop, is cancelled (pgx's cancel request, or else the lock timeout) while
// the row is still held and lets go of the batch's locks: the household's
// next batch gets through without the row being released.
func TestBatchDeadlineWhileWaiting(t *testing.T) {
	f := newFixture(t, "UZS")
	f.fund(f.cash, 100_000)
	a, b := f.expense(1_000, "food"), f.expense(1_000, "food")
	before := f.footprint()
	release := holdRow(t, f.st, "SELECT 1 FROM transactions WHERE id = $1 FOR UPDATE", a.ID)
	withBatchTimeouts(t, 100*time.Millisecond, 300*time.Millisecond, nil)
	_, err := f.batchAs(f.user, opUpdate(a.ID, ledger.TransactionPatch{AmountMinor: i64(2_000)}))
	expectRetry(t, "deadline", err, ledger.ErrBatchTimeout)
	if f.footprint() != before || f.get(a.ID).AmountMinor != 1_000 {
		t.Fatal("a batch past its deadline left changes")
	}
	withBatchTimeouts(t, 0, 0, nil)
	waitFor(t, "the household's next batch", func() bool {
		_, err = f.batchAs(f.user, opUpdate(b.ID, ledger.TransactionPatch{Note: ptr("b")}))
		return !errors.Is(err, ledger.ErrBatchBusy)
	})
	if err != nil || f.get(b.ID).Note != "b" {
		t.Fatalf("the next batch: %v", err)
	}
	release()
	if f.get(a.ID).AmountMinor != 1_000 {
		t.Fatal("the cut-off batch was written after all")
	}
}

// The fee's row is locked right after its transfer's and before any account
// lock (update moving the source, delete): an edit of the fee itself takes
// the fee's row and then its accounts, so the other order could deadlock.
func TestFeeRowLockedBeforeAccounts(t *testing.T) {
	f := newFixture(t, "UZS")
	f.fund(f.cash, 1_000_000)
	card := f.account("Karta", "card", "UZS", 0)
	other := f.account("Boshqa", "cash", "UZS", 0)
	for name, change := range map[string]func(id int64) error{
		"update": func(id int64) error {
			_, err := f.svc.UpdateTransaction(context.Background(), f.user, f.hh, id, ledger.TransactionPatch{AccountID: &other.ID})
			return err
		},
		"delete": func(id int64) error { return f.svc.DeleteTransaction(context.Background(), f.user, f.hh, id) },
	} {
		tr := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 1_000, AccountID: f.cash, ToAccountID: card.ID, FeeMinor: 10})
		fee := scalar(t, f.st, "SELECT id FROM transactions WHERE related_id = $1", tr.ID)
		ctx := context.Background()
		holder, err := f.st.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := holder.Exec(ctx, "SELECT 1 FROM transactions WHERE id = $1 FOR UPDATE", fee); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- change(tr.ID) }()
		waitFor(t, name+" waiting for the fee", func() bool { return waitingBackends(t, f.st, "") > 0 })
		// The change waits for the fee's row without holding the accounts.
		var free bool
		if err := holder.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock($1::int, $2::int)", access.LockClassAccountBalance, int32(f.cash)).Scan(&free); err != nil {
			t.Fatal(err)
		}
		_ = holder.Rollback(ctx)
		if err := <-done; err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !free {
			t.Fatalf("%s holds the account locks while it waits for the fee's row", name)
		}
	}
	f.checkInvariants("fee lock order")
}

// The ledger's single endpoints keep their behaviour: they now delegate to
// the same internals as the batch.
func TestSingleEndpointsUnchangedByBatch(t *testing.T) {
	f := newFixture(t, "UZS")
	f.fund(f.cash, 100_000)
	card := f.account("Karta", "card", "UZS", 0)
	tr := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 10_000, AccountID: f.cash, ToAccountID: card.ID, FeeMinor: 100})
	fee := scalar(t, f.st, "SELECT id FROM transactions WHERE related_id = $1", tr.ID)
	other := f.account("Boshqa", "cash", "UZS", 0)
	f.fund(other.ID, 100_000)
	f.update(tr.ID, ledger.TransactionPatch{AccountID: &other.ID})
	if got := f.get(fee); *got.AccountID != other.ID {
		t.Fatalf("fee did not follow: %+v", got)
	}
	if err := f.svc.DeleteTransaction(context.Background(), f.user, f.hh, tr.ID); err != nil {
		t.Fatal(err)
	}
	if f.exists(fee) {
		t.Fatal("fee left behind")
	}
	f.expectBalances("single endpoints", map[int64]int64{f.cash: 100_000, other.ID: 100_000, card.ID: 0})
	if err := f.svc.DeleteTransaction(context.Background(), f.user, f.hh, tr.ID); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("delete twice: %v", err)
	}
	if _, err := f.svc.UpdateTransaction(context.Background(), f.user, f.hh, tr.ID, ledger.TransactionPatch{Note: ptr("x")}); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("update deleted: %v", err)
	}
}

// The balance bound is checked after every operation, as by the single
// endpoints, on the balances the batch tracks: the first operation past it
// fails, even if a later one would come back.
func TestBatchBalanceBound(t *testing.T) {
	f := newFixture(t, "UZS")
	full := f.fullAccount().ID
	food, salary := f.cats["food"], f.cats["salary"]
	expense := func(n int64) ledger.NewTransaction {
		return ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: n, AccountID: full, CategoryID: food}
	}
	income := func(n int64) ledger.NewTransaction {
		return ledger.NewTransaction{Type: ledger.TypeIncome, AmountMinor: n, AccountID: full, CategoryID: salary}
	}
	before := f.footprint()
	_, err := f.batchAs(f.user, opCreate(expense(100)), opCreate(income(100)), opCreate(income(1)), opCreate(expense(1)))
	expectOpInvalid(t, "past the bound on the way", err, 2, 0, "amountMinor", access.ReasonOutOfRange)
	_, err = f.batchAs(f.user, opCreate(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 1, AccountID: f.cash, ToAccountID: full}))
	expectOpInvalid(t, "a transfer in", err, 0, 0, "amountMinor", access.ReasonOutOfRange)
	if f.footprint() != before {
		t.Fatal("a failed batch left rows")
	}

	// Down and back up to exactly the bound; then moving an income onto it
	// and deleting an expense of it.
	res := f.batch(opCreate(expense(100)), opCreate(income(60)), opCreate(income(40)))
	inc := f.create(ledger.NewTransaction{Type: ledger.TypeIncome, AmountMinor: 11, AccountID: f.cash, CategoryID: salary})
	_, err = f.batchAs(f.user, opUpdate(res[1].ID, ledger.TransactionPatch{AmountMinor: ptr(int64(50))}), opUpdate(inc.ID, ledger.TransactionPatch{AccountID: &full}))
	expectOpInvalid(t, "moved onto it", err, 1, inc.ID, "amountMinor", access.ReasonOutOfRange)
	f.batch(opUpdate(res[1].ID, ledger.TransactionPatch{AmountMinor: ptr(int64(49))}), opUpdate(inc.ID, ledger.TransactionPatch{AccountID: &full}))
	f.expectBalances("at the bound", map[int64]int64{full: ledger.MaxBalanceMinor})
	_, err = f.batchAs(f.user, opDelete(res[0].ID))
	expectOpInvalid(t, "deleting an expense", err, 0, res[0].ID, "transactionId", access.ReasonOutOfRange)
	f.checkInvariants("balance bound")
}

// The tracked balances are reconciled with the postings before the batch
// commits: postings written past writePostings fail the batch as a ledger
// bug, not pass the bound check on a wrong number. The stray write is a test
// trigger that changes one posting's amount on its way in.
func TestBatchBalancesReconciled(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	acc := f.account("Karta", "card", "", 1_000).ID
	fn := "test_skew_" + strconv.FormatInt(acc, 10)
	if _, err := f.st.Pool.Exec(ctx, `CREATE FUNCTION `+fn+`() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
		  IF NEW.account_id = `+strconv.FormatInt(acc, 10)+` AND NEW.amount_minor = -777 THEN NEW.amount_minor := -778; END IF;
		  RETURN NEW;
		END $$;
		CREATE TRIGGER `+fn+` BEFORE INSERT ON postings FOR EACH ROW EXECUTE FUNCTION `+fn+`()`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := f.st.Pool.Exec(ctx, "DROP TRIGGER "+fn+" ON postings; DROP FUNCTION "+fn+"()"); err != nil {
			t.Error(err)
		}
	})
	before := f.footprint()
	_, err := f.batchAs(f.user, opCreate(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 777, AccountID: acc, CategoryID: f.cats["food"]}))
	if !errors.Is(err, access.ErrLedgerInvariant) || !strings.Contains(err.Error(), "batch tracked balance") {
		t.Fatalf("skewed posting: %v", err)
	}
	if f.footprint() != before {
		t.Fatal("the batch was not rolled back")
	}
	f.batch(opCreate(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 776, AccountID: acc, CategoryID: f.cats["food"]}))
}
