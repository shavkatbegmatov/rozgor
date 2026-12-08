package ledger_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// days returns instants relative to now (whole seconds), as transactions and
// checkpoints of these tests are dated.
func days() (day func(d int) time.Time, at func(d int) *time.Time) {
	now := time.Now().UTC().Truncate(time.Second)
	day = func(d int) time.Time { return now.AddDate(0, 0, d) }
	at = func(d int) *time.Time { v := day(d); return &v }
	return day, at
}

func (f *fx) checkpointAs(user, acc int64, at time.Time, balance int64) (ledger.Checkpoint, error) {
	return f.svc.CreateCheckpoint(context.Background(), user, f.hh, acc, ledger.CheckpointInput{At: at, BalanceMinor: balance})
}

func (f *fx) checkpoint(acc int64, at time.Time, balance int64) ledger.Checkpoint {
	f.t.Helper()
	c, err := f.checkpointAs(f.user, acc, at, balance)
	if err != nil {
		f.t.Fatalf("checkpoint of %d at %v: %v", acc, at, err)
	}
	return c
}

func (f *fx) reconcile(acc, id int64) ledger.Checkpoint {
	f.t.Helper()
	c, err := f.svc.ReconcileCheckpoint(context.Background(), f.user, f.hh, acc, id)
	if err != nil {
		f.t.Fatalf("reconcile %d: %v", id, err)
	}
	if c.Status != ledger.CheckpointReconciled {
		f.t.Fatalf("reconciled %d: %+v", id, c)
	}
	return c
}

func (f *fx) updateCheckpoint(acc, id int64, p ledger.CheckpointPatch) ledger.Checkpoint {
	f.t.Helper()
	c, err := f.svc.UpdateCheckpoint(context.Background(), f.user, f.hh, acc, id, p)
	if err != nil {
		f.t.Fatalf("update checkpoint %d %+v: %v", id, p, err)
	}
	return c
}

// point reads one checkpoint's detail and checks that the list shows the
// same checkpoint and that its numbers add up.
func (f *fx) point(acc, id int64) ledger.CheckpointDetail {
	f.t.Helper()
	ctx := context.Background()
	d, err := f.svc.GetCheckpoint(ctx, f.user, f.hh, acc, id)
	if err != nil {
		f.t.Fatalf("checkpoint %d: %v", id, err)
	}
	cs, err := f.svc.ListCheckpoints(ctx, f.user, f.hh, acc)
	if err != nil {
		f.t.Fatal(err)
	}
	found := false
	for i, c := range cs {
		if i > 0 && !cs[i-1].At.Before(c.At) {
			f.t.Fatalf("checkpoints out of order: %+v", cs)
		}
		if c.ID == id {
			found = true
			if !reflect.DeepEqual(c, d.Checkpoint) {
				f.t.Fatalf("list and detail differ:\n%+v\n%+v", c, d.Checkpoint)
			}
		}
	}
	iv := d.Interval
	if !found || d.AccountID != acc || iv.InMinor < 0 || iv.OutMinor > 0 || iv.LedgerDeltaMinor != iv.InMinor+iv.OutMinor ||
		iv.DiffMinor != iv.LedgerDeltaMinor-iv.StatedDeltaMinor || d.DiffMinor != d.LedgerBalanceMinor-d.BalanceMinor ||
		d.At.Location() != time.UTC {
		f.t.Fatalf("checkpoint %d does not add up (listed %v): %+v", id, found, d)
	}
	return d
}

func (f *fx) expectPoint(what string, acc, id int64, status string, diff int64, marks ledger.CheckpointMarks) ledger.CheckpointDetail {
	f.t.Helper()
	d := f.point(acc, id)
	if d.Status != status || d.Interval.DiffMinor != diff || d.Interval.Marks != marks {
		f.t.Fatalf("%s: %s, interval diff %d, marks %+v; want %s, %d, %+v", what, d.Status, d.Interval.DiffMinor, d.Interval.Marks, status, diff, marks)
	}
	return d
}

// markOf is transaction id's mark on account acc as the transaction shows it
// (a zero mark: none).
func (f *fx) markOf(id, acc int64) ledger.ReconciledMark {
	f.t.Helper()
	for _, m := range f.get(id).Reconciled {
		if m.AccountID == acc {
			return m
		}
	}
	return ledger.ReconciledMark{}
}

func (f *fx) entries(sql string, args ...any) int64 {
	f.t.Helper()
	return scalar(f.t, f.st, "SELECT count(*) FROM reconciled_entries WHERE "+sql, args...)
}

func (f *fx) spend(acc, amount int64, when *time.Time) ledger.Transaction {
	f.t.Helper()
	return f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: amount, AccountID: acc, CategoryID: f.cats["food"], OccurredAt: when})
}

func expectChanges(t *testing.T, what string, d ledger.CheckpointDetail, want ...ledger.CheckpointChange) {
	t.Helper()
	if !reflect.DeepEqual(d.Changes, want) && !(len(d.Changes) == 0 && len(want) == 0) {
		got, _ := json.Marshal(d.Changes)
		exp, _ := json.Marshal(want)
		t.Fatalf("%s: changes\n got %s\nwant %s", what, got, exp)
	}
}

// An interval adds up when its ledger change is the stated one; each
// interval on its own, the difference of the whole history carries over.
// Not adding up, it is not reconciled and nothing is written.
func TestCheckpointArithmetic(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	day, at := days()
	acc := f.account("Karta", "card", "UZS", 0)
	f.create(ledger.NewTransaction{Type: ledger.TypeIncome, AmountMinor: 100_000, AccountID: acc.ID, CategoryID: f.cats["salary"], OccurredAt: at(-20)})
	f.spend(acc.ID, 30_000, at(-18))

	c1 := f.checkpoint(acc.ID, day(-15), 70_000)
	iv := c1.Interval
	if c1.Status != ledger.CheckpointBalanced || iv.From != nil || iv.Count != 2 || iv.InMinor != 100_000 || iv.OutMinor != -30_000 ||
		iv.StatedDeltaMinor != 70_000 || c1.LedgerBalanceMinor != 70_000 || c1.DiffMinor != 0 || c1.ReconciledAt != nil ||
		c1.CreatedBy != f.member || iv.Marks != (ledger.CheckpointMarks{Unmarked: 2}) {
		t.Fatalf("first checkpoint: %+v", c1)
	}
	f.spend(acc.ID, 5_000, at(-12))
	c2 := f.checkpoint(acc.ID, day(-10), 60_000)
	if iv := c2.Interval; c2.Status != ledger.CheckpointOpen || iv.From == nil || !iv.From.Equal(day(-15)) || iv.LedgerDeltaMinor != -5_000 ||
		iv.StatedDeltaMinor != -10_000 || iv.DiffMinor != 5_000 || c2.LedgerBalanceMinor != 65_000 || c2.DiffMinor != 5_000 {
		t.Fatalf("second checkpoint: %+v", c2)
	}
	// The third interval adds up on its own; the history's difference carries.
	c3 := f.checkpoint(acc.ID, day(-5), 60_000)
	if c3.Status != ledger.CheckpointBalanced || c3.Interval.DiffMinor != 0 || c3.Interval.Count != 0 || c3.DiffMinor != 5_000 {
		t.Fatalf("third checkpoint: %+v", c3)
	}

	rows, audits := f.entries("account_id = $1", acc.ID), f.footprint()
	_, err := f.svc.ReconcileCheckpoint(ctx, f.user, f.hh, acc.ID, c2.ID)
	var bm *access.BalanceMismatchError
	if !errors.As(err, &bm) || *bm != (access.BalanceMismatchError{LedgerDeltaMinor: -5_000, StatedDeltaMinor: -10_000, DiffMinor: 5_000}) {
		t.Fatalf("mismatch: %v", err)
	}
	var he *httpx.Error
	if !errors.As(access.HTTP(err), &he) || he.Status != 409 || he.Code != httpx.CodeBalanceMismatch ||
		he.Details["ledgerDeltaMinor"] != int64(-5_000) || he.Details["statedDeltaMinor"] != int64(-10_000) || he.Details["diffMinor"] != int64(5_000) {
		t.Fatalf("mismatch as HTTP: %+v", he)
	}
	if f.entries("account_id = $1", acc.ID) != rows || f.footprint() != audits || f.point(acc.ID, c2.ID).ReconciledAt != nil {
		t.Fatal("a refused reconciliation wrote something")
	}

	// The missing expense found: the interval adds up and is reconciled.
	f.spend(acc.ID, 5_000, at(-11))
	c2 = f.reconcile(acc.ID, c2.ID)
	if c2.ReconciledAt == nil || c2.ReconciledBy == nil || *c2.ReconciledBy != f.member || c2.Interval.Marks != (ledger.CheckpointMarks{OK: 2}) || c2.DiffMinor != 0 {
		t.Fatalf("reconciled: %+v", c2)
	}
	// The balance is of everything strictly before the instant: a
	// transaction exactly at it belongs to the next interval.
	f.spend(acc.ID, 1_000, at(-10))
	f.expectPoint("at the instant", acc.ID, c2.ID, ledger.CheckpointReconciled, 0, ledger.CheckpointMarks{OK: 2})
	f.expectPoint("the next interval", acc.ID, c3.ID, ledger.CheckpointOpen, -1_000, ledger.CheckpointMarks{Unmarked: 1})

	// reconciledUntil: the latest reconciled checkpoint.
	until := func() *time.Time {
		a, err := f.svc.GetAccount(ctx, f.user, f.hh, acc.ID)
		if err != nil {
			t.Fatal(err)
		}
		return a.ReconciledUntil
	}
	if u := until(); u == nil || !u.Equal(day(-10)) {
		t.Fatalf("reconciledUntil %v", u)
	}
	f.reconcile(acc.ID, c1.ID)
	if u := until(); u == nil || !u.Equal(day(-10)) {
		t.Fatalf("reconciledUntil after an earlier one %v", u)
	}
	for _, a := range f.balancesList() {
		if (a.ID == acc.ID) != (a.ReconciledUntil != nil) {
			t.Fatalf("listed reconciledUntil of %d: %v", a.ID, a.ReconciledUntil)
		}
	}
}

func (f *fx) balancesList() []ledger.Account {
	f.t.Helper()
	as, err := f.svc.ListAccounts(context.Background(), f.user, f.hh, true)
	if err != nil {
		f.t.Fatal(err)
	}
	return as
}

// The state of a mark is derived when read: edits that keep the effect and
// the interval keep it ok, a changed amount or account is changed, another
// interval is moved, a deleted transaction leaves a tombstone, a new one is
// unmarked — and putting the transaction back as it was makes it ok again.
func TestCheckpointMarkStates(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	day, at := days()
	acc := f.account("Karta", "card", "UZS", 0)
	other := f.account("Boshqa", "cash", "UZS", 0)
	in := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 100_000, AccountID: f.cash, ToAccountID: acc.ID, OccurredAt: at(-21)})
	e1 := f.spend(acc.ID, 10_000, at(-20))
	e2 := f.spend(acc.ID, 20_000, at(-19))
	out := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 7_000, AccountID: acc.ID, ToAccountID: f.cash, FeeMinor: 500, OccurredAt: at(-18)})
	fee := scalar(t, f.st, "SELECT id FROM transactions WHERE related_id = $1", out.ID)
	until := localDay(10)
	secret := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 3_000, AccountID: acc.ID, CategoryID: f.cats["gifts"],
		OccurredAt: at(-17), SecretUntil: &until})

	cp := f.checkpoint(acc.ID, day(-15), 59_500)
	later := f.checkpoint(acc.ID, day(-10), 59_500)
	cashCp := f.checkpoint(f.cash, day(-15), -93_000)
	f.expectPoint("before", acc.ID, cp.ID, ledger.CheckpointBalanced, 0, ledger.CheckpointMarks{Unmarked: 6})
	f.reconcile(acc.ID, cp.ID)
	f.reconcile(f.cash, cashCp.ID)
	f.expectPoint("reconciled", acc.ID, cp.ID, ledger.CheckpointReconciled, 0, ledger.CheckpointMarks{OK: 6})
	f.expectPoint("cash side", f.cash, cashCp.ID, ledger.CheckpointReconciled, 0, ledger.CheckpointMarks{OK: 2})

	// A transfer has a mark on each side, each by its own account's
	// checkpoint; the fee is a transaction of its own.
	ms := f.get(in.ID).Reconciled
	if len(ms) != 2 || ms[0] != (ledger.ReconciledMark{AccountID: f.cash, CheckpointID: cashCp.ID, State: ledger.MarkOK, AmountMinor: -100_000, OccurredAt: day(-21)}) ||
		ms[1] != (ledger.ReconciledMark{AccountID: acc.ID, CheckpointID: cp.ID, State: ledger.MarkOK, AmountMinor: 100_000, OccurredAt: day(-21)}) {
		t.Fatalf("transfer's marks: %+v", ms)
	}
	if m := f.markOf(fee, acc.ID); m.State != ledger.MarkOK || m.AmountMinor != -500 {
		t.Fatalf("fee's mark: %+v", m)
	}
	// The list and a batch's answer carry them; reconciling is not an edit.
	if f.get(e1.ID).UpdatedAt != e1.UpdatedAt {
		t.Fatal("reconciling changed updatedAt")
	}
	page, err := f.svc.ListTransactions(ctx, f.user, f.hh, ledger.Filter{AccountID: acc.ID, Limit: 50})
	if err != nil {
		t.Fatal(err)
	}
	for _, tr := range page.Items {
		if len(tr.Reconciled) == 0 || tr.Reconciled[len(tr.Reconciled)-1].AccountID != acc.ID {
			t.Fatalf("listed %d without its mark: %+v", tr.ID, tr.Reconciled)
		}
	}
	res := f.batch(opUpdate(e1.ID, ledger.TransactionPatch{Note: ptr("taksi emas"), CategoryID: ptr(f.cats["transport"])}))
	if r := res[0].Transaction.Reconciled; len(r) != 1 || r[0].State != ledger.MarkOK {
		t.Fatalf("batch answer: %+v", r)
	}

	// Category, note and a time inside the interval keep it ok.
	f.update(e1.ID, ledger.TransactionPatch{OccurredAt: at(-16)})
	if m := f.markOf(e1.ID, acc.ID); m.State != ledger.MarkOK || !m.OccurredAt.Equal(day(-20)) {
		t.Fatalf("within the interval: %+v", m)
	}
	f.expectPoint("edited", acc.ID, cp.ID, ledger.CheckpointReconciled, 0, ledger.CheckpointMarks{OK: 6})

	// Another amount: changed; the amount back: ok.
	f.update(e2.ID, ledger.TransactionPatch{AmountMinor: i64(25_000)})
	d := f.expectPoint("amount", acc.ID, cp.ID, ledger.CheckpointBroken, -5_000, ledger.CheckpointMarks{OK: 5, Changed: 1})
	expectChanges(t, "amount", d, ledger.CheckpointChange{State: ledger.MarkChanged, TransactionID: &e2.ID, ConfirmedAmountMinor: -20_000,
		ConfirmedOccurredAt: day(-19), CurrentAmountMinor: i64(-25_000), CurrentOccurredAt: at(-19)})
	if f.markOf(e2.ID, acc.ID).State != ledger.MarkChanged {
		t.Fatal("e2 not changed")
	}
	f.update(e2.ID, ledger.TransactionPatch{AmountMinor: i64(20_000)})
	f.expectPoint("amount back", acc.ID, cp.ID, ledger.CheckpointReconciled, 0, ledger.CheckpointMarks{OK: 6})

	// Into the next interval: moved there, missing here; back: ok.
	f.update(e1.ID, ledger.TransactionPatch{OccurredAt: at(-12)})
	f.expectPoint("moved out", acc.ID, cp.ID, ledger.CheckpointBroken, 10_000, ledger.CheckpointMarks{OK: 5})
	d = f.expectPoint("moved in", acc.ID, later.ID, ledger.CheckpointOpen, -10_000, ledger.CheckpointMarks{Moved: 1})
	expectChanges(t, "moved", d, ledger.CheckpointChange{State: ledger.MarkMoved, TransactionID: &e1.ID, ConfirmedAmountMinor: -10_000,
		ConfirmedOccurredAt: day(-20), CurrentAmountMinor: i64(-10_000), CurrentOccurredAt: at(-12)})
	if f.markOf(e1.ID, acc.ID).State != ledger.MarkMoved {
		t.Fatal("e1 not moved")
	}
	f.update(e1.ID, ledger.TransactionPatch{OccurredAt: at(-20)})
	f.expectPoint("moved back", acc.ID, cp.ID, ledger.CheckpointReconciled, 0, ledger.CheckpointMarks{OK: 6})
	f.expectPoint("next one back", acc.ID, later.ID, ledger.CheckpointBalanced, 0, ledger.CheckpointMarks{})

	// To another account: changed, its effect here now 0; back: ok.
	f.update(e2.ID, ledger.TransactionPatch{AccountID: &other.ID})
	d = f.expectPoint("other account", acc.ID, cp.ID, ledger.CheckpointBroken, 20_000, ledger.CheckpointMarks{OK: 5, Changed: 1})
	expectChanges(t, "other account", d, ledger.CheckpointChange{State: ledger.MarkChanged, TransactionID: &e2.ID, ConfirmedAmountMinor: -20_000,
		ConfirmedOccurredAt: day(-19), CurrentAmountMinor: i64(0), CurrentOccurredAt: at(-19)})
	f.update(e2.ID, ledger.TransactionPatch{AccountID: &acc.ID})
	f.expectPoint("account back", acc.ID, cp.ID, ledger.CheckpointReconciled, 0, ledger.CheckpointMarks{OK: 6})

	// A sealed secret expense is marked like any other; revealing it keeps the mark.
	if _, err := ledger.RevealSecrets(ctx, f.st, openAt(until)); err != nil {
		t.Fatal(err)
	}
	if tr := f.get(secret.ID); tr.Secret || f.markOf(secret.ID, acc.ID).State != ledger.MarkOK {
		t.Fatalf("revealed secret: %+v", tr)
	}
	f.expectPoint("revealed", acc.ID, cp.ID, ledger.CheckpointReconciled, 0, ledger.CheckpointMarks{OK: 6})

	// Deleted: a tombstone; the interval stays broken until reconciled again.
	if err := f.svc.DeleteTransaction(ctx, f.user, f.hh, e2.ID); err != nil {
		t.Fatal(err)
	}
	d = f.expectPoint("deleted", acc.ID, cp.ID, ledger.CheckpointBroken, 20_000, ledger.CheckpointMarks{OK: 5, Deleted: 1})
	expectChanges(t, "deleted", d, ledger.CheckpointChange{State: ledger.MarkDeleted, ConfirmedAmountMinor: -20_000, ConfirmedOccurredAt: day(-19)})
	// A new transaction makes it add up, but is unmarked.
	e3 := f.spend(acc.ID, 20_000, at(-19))
	d = f.expectPoint("new", acc.ID, cp.ID, ledger.CheckpointBroken, 0, ledger.CheckpointMarks{OK: 5, Deleted: 1, Unmarked: 1})
	if !reflect.DeepEqual(d.UnmarkedTransactionIDs, []int64{e3.ID}) || d.ChangesTruncated || d.UnmarkedTruncated {
		t.Fatalf("unmarked: %+v", d)
	}
	if len(f.markOf(e3.ID, acc.ID).State) != 0 {
		t.Fatal("e3 has a mark")
	}

	// Reconciling again clears the tombstone and marks the new one;
	// repeating it changes nothing.
	f.reconcile(acc.ID, cp.ID)
	f.expectPoint("again", acc.ID, cp.ID, ledger.CheckpointReconciled, 0, ledger.CheckpointMarks{OK: 6})
	f.reconcile(acc.ID, cp.ID)
	if n, tomb := f.entries("checkpoint_id = $1", cp.ID), f.entries("account_id = $1 AND transaction_id IS NULL", acc.ID); n != 6 || tomb != 0 {
		t.Fatalf("after reconciling again: %d marks, %d tombstones", n, tomb)
	}
	// A transaction no longer on the account is no longer marked once the
	// interval is stated again: the transfer leaves (its fee with it).
	f.update(out.ID, ledger.TransactionPatch{AccountID: &other.ID})
	f.expectPoint("transfer left", acc.ID, cp.ID, ledger.CheckpointBroken, 7_500, ledger.CheckpointMarks{OK: 4, Changed: 2})
	c := f.updateCheckpoint(acc.ID, cp.ID, ledger.CheckpointPatch{BalanceMinor: i64(67_000)})
	if c.ReconciledAt != nil || f.entries("checkpoint_id = $1", cp.ID) != 0 {
		t.Fatalf("restated: %+v", c)
	}
	f.reconcile(acc.ID, cp.ID)
	if f.entries("account_id = $1", acc.ID) != 4 || len(f.get(out.ID).Reconciled) != 1 {
		t.Fatalf("after the transfer left: %d marks on the account", f.entries("account_id = $1", acc.ID))
	}
	// The cash side kept its reconciliation throughout: the transfer still
	// lands there.
	f.expectPoint("cash side at the end", f.cash, cashCp.ID, ledger.CheckpointReconciled, 0, ledger.CheckpointMarks{OK: 2})
}

// A checkpoint inside a reconciled interval splits it: the marks stay and
// count where their transactions are — moved in the new half, which is not
// their checkpoint's interval. Restating a reconciled checkpoint withdraws
// its reconciliation; its note does not.
func TestCheckpointEdits(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	day, at := days()
	acc := f.account("Karta", "card", "UZS", 0)
	e1 := f.spend(acc.ID, 10_000, at(-20))
	f.spend(acc.ID, 5_000, at(-12))
	cp := f.checkpoint(acc.ID, day(-10), -15_000)
	f.reconcile(acc.ID, cp.ID)

	mid := f.checkpoint(acc.ID, day(-15), -10_000)
	f.expectPoint("the new half", acc.ID, mid.ID, ledger.CheckpointBalanced, 0, ledger.CheckpointMarks{Moved: 1})
	f.expectPoint("the reconciled half", acc.ID, cp.ID, ledger.CheckpointReconciled, 0, ledger.CheckpointMarks{OK: 1})
	f.updateCheckpoint(acc.ID, mid.ID, ledger.CheckpointPatch{BalanceMinor: i64(-9_000)})
	f.expectPoint("wrong half", acc.ID, mid.ID, ledger.CheckpointOpen, -1_000, ledger.CheckpointMarks{Moved: 1})
	f.expectPoint("broken by it", acc.ID, cp.ID, ledger.CheckpointBroken, 1_000, ledger.CheckpointMarks{OK: 1})
	if err := f.svc.DeleteCheckpoint(ctx, f.user, f.hh, acc.ID, mid.ID); err != nil {
		t.Fatal(err)
	}
	f.expectPoint("whole again", acc.ID, cp.ID, ledger.CheckpointReconciled, 0, ledger.CheckpointMarks{OK: 2})

	// The note alone, or values equal to the stored ones, keep it.
	note := "bank koʻchirmasi"
	c := f.updateCheckpoint(acc.ID, cp.ID, ledger.CheckpointPatch{Note: &note, BalanceMinor: i64(-15_000), At: at(-10)})
	if c.ReconciledAt == nil || c.Note != note || f.entries("checkpoint_id = $1", cp.ID) != 2 {
		t.Fatalf("note: %+v", c)
	}
	// The balance: withdrawn, marks gone.
	c = f.updateCheckpoint(acc.ID, cp.ID, ledger.CheckpointPatch{BalanceMinor: i64(-16_000)})
	if c.ReconciledAt != nil || c.ReconciledBy != nil || c.Status != ledger.CheckpointOpen || f.entries("checkpoint_id = $1", cp.ID) != 0 ||
		c.Interval.Marks != (ledger.CheckpointMarks{Unmarked: 2}) {
		t.Fatalf("restated balance: %+v", c)
	}
	f.updateCheckpoint(acc.ID, cp.ID, ledger.CheckpointPatch{BalanceMinor: i64(-15_000)})
	f.reconcile(acc.ID, cp.ID)
	// The instant: withdrawn as well.
	c = f.updateCheckpoint(acc.ID, cp.ID, ledger.CheckpointPatch{At: at(-11)})
	if c.ReconciledAt != nil || c.Status != ledger.CheckpointBalanced || !c.At.Equal(day(-11)) || f.entries("checkpoint_id = $1", cp.ID) != 0 {
		t.Fatalf("restated instant: %+v", c)
	}

	// Unreconciling removes the marks; an unreconciled one is left as it is.
	f.reconcile(acc.ID, cp.ID)
	c, err := f.svc.UnreconcileCheckpoint(ctx, f.user, f.hh, acc.ID, cp.ID)
	if err != nil || c.ReconciledAt != nil || c.Status != ledger.CheckpointBalanced || f.entries("checkpoint_id = $1", cp.ID) != 0 || len(f.get(e1.ID).Reconciled) != 0 {
		t.Fatalf("unreconciled: %v %+v", err, c)
	}
	audit := func(action string) int64 {
		return scalar(t, f.st, "SELECT count(*) FROM audit_log WHERE household_id = $1 AND entity_id = $2 AND action = $3", f.hh, cp.ID, action)
	}
	if _, err := f.svc.UnreconcileCheckpoint(ctx, f.user, f.hh, acc.ID, cp.ID); err != nil || audit("account_checkpoint.unreconcile") != 1 {
		t.Fatalf("unreconciling twice: %v, %d audit rows", err, audit("account_checkpoint.unreconcile"))
	}
	// Deleting a reconciled checkpoint takes its marks.
	f.reconcile(acc.ID, cp.ID)
	if err := f.svc.DeleteCheckpoint(ctx, f.user, f.hh, acc.ID, cp.ID); err != nil {
		t.Fatal(err)
	}
	if f.entries("account_id = $1", acc.ID) != 0 || len(f.get(e1.ID).Reconciled) != 0 {
		t.Fatal("marks outlived their checkpoint")
	}
	if _, err := f.svc.GetCheckpoint(ctx, f.user, f.hh, acc.ID, cp.ID); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("deleted checkpoint: %v", err)
	}

	// Every write is audited, with amounts, instants and the account — not the note.
	for action, want := range map[string]int64{"account_checkpoint.create": 1, "account_checkpoint.update": 4,
		"account_checkpoint.reconcile": 4, "account_checkpoint.unreconcile": 1, "account_checkpoint.delete": 1} {
		if got := audit(action); got != want {
			t.Fatalf("%s: %d audit rows, want %d", action, got, want)
		}
	}
	var after string
	if err := f.st.Pool.QueryRow(ctx, `SELECT after::text FROM audit_log WHERE household_id = $1 AND entity_id = $2
		AND action = 'account_checkpoint.reconcile' ORDER BY id LIMIT 1`, f.hh, cp.ID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(after, `"marks": 2`) || !strings.Contains(after, `"balanceMinor": -15000`) || strings.Contains(after, "note") {
		t.Fatalf("audit: %s", after)
	}
}

// expectMarksAgree checks that each of ids shows on acc the state its
// checkpoint interval lists it with (not listed: ok): the transaction's
// marks and the checkpoints' intervals derive it apart (transactionMarksSQL,
// checkpointsCTE). ids must lie in some interval.
func (f *fx) expectMarksAgree(what string, acc int64, ids ...int64) {
	f.t.Helper()
	cs, err := f.svc.ListCheckpoints(context.Background(), f.user, f.hh, acc)
	if err != nil {
		f.t.Fatal(err)
	}
	listed := map[int64]string{}
	for _, c := range cs {
		for _, ch := range f.point(acc, c.ID).Changes {
			if ch.TransactionID != nil {
				listed[*ch.TransactionID] = ch.State
			}
		}
	}
	for _, id := range ids {
		want := listed[id]
		if want == "" {
			want = ledger.MarkOK
		}
		if got := f.markOf(id, acc).State; got != want {
			f.t.Fatalf("%s: transaction %d shows %q, its interval %q", what, id, got, want)
		}
	}
}

// A mark is ok only in the interval of the checkpoint that placed it: a
// checkpoint added inside a reconciled interval, a checkpoint's instant
// moved, or a transaction's time edited across a checkpoint leaves it moved
// with the same effect; reconciling the interval it is in now re-homes it.
func TestCheckpointMovedFollowsOwner(t *testing.T) {
	f := newFixture(t, "UZS")
	day, at := days()
	acc := f.account("Karta", "card", "UZS", 0)
	a := f.spend(acc.ID, 1_000, at(-20))
	b := f.spend(acc.ID, 2_000, at(-14))
	c := f.spend(acc.ID, 4_000, at(-12))
	cp := f.checkpoint(acc.ID, day(-10), -7_000)
	f.reconcile(acc.ID, cp.ID)
	all := []int64{a.ID, b.ID, c.ID}

	// A checkpoint inside the reconciled interval: the marks before it are
	// moved and counted in the new interval, with the same time and amount;
	// the reconciled one keeps its status, its own part still adding up.
	mid := f.checkpoint(acc.ID, day(-16), -1_000)
	d := f.expectPoint("the new interval", acc.ID, mid.ID, ledger.CheckpointBalanced, 0, ledger.CheckpointMarks{Moved: 1})
	expectChanges(t, "the new interval", d, ledger.CheckpointChange{State: ledger.MarkMoved, TransactionID: &a.ID, ConfirmedAmountMinor: -1_000,
		ConfirmedOccurredAt: day(-20), CurrentAmountMinor: i64(-1_000), CurrentOccurredAt: at(-20)})
	f.expectPoint("the reconciled one", acc.ID, cp.ID, ledger.CheckpointReconciled, 0, ledger.CheckpointMarks{OK: 2})
	if m := f.markOf(a.ID, acc.ID); m.State != ledger.MarkMoved || m.CheckpointID != cp.ID {
		t.Fatalf("a after the split: %+v", m)
	}
	f.expectMarksAgree("split", acc.ID, all...)

	// Reconciling the new interval re-homes its marks: ok on both sides.
	f.reconcile(acc.ID, mid.ID)
	f.expectPoint("re-homed", acc.ID, mid.ID, ledger.CheckpointReconciled, 0, ledger.CheckpointMarks{OK: 1})
	f.expectPoint("still reconciled", acc.ID, cp.ID, ledger.CheckpointReconciled, 0, ledger.CheckpointMarks{OK: 2})
	if m := f.markOf(a.ID, acc.ID); m.State != ledger.MarkOK || m.CheckpointID != mid.ID {
		t.Fatalf("a re-homed: %+v", m)
	}
	f.expectMarksAgree("re-homed", acc.ID, all...)

	// The previous checkpoint's instant later (restated so that it adds up;
	// its own reconciliation is withdrawn): b left cp's interval and is moved
	// there; cp's own part still adds up.
	f.updateCheckpoint(acc.ID, mid.ID, ledger.CheckpointPatch{At: at(-13), BalanceMinor: i64(-3_000)})
	d = f.expectPoint("bound moved", acc.ID, mid.ID, ledger.CheckpointBalanced, 0, ledger.CheckpointMarks{Moved: 1, Unmarked: 1})
	expectChanges(t, "bound moved", d, ledger.CheckpointChange{State: ledger.MarkMoved, TransactionID: &b.ID, ConfirmedAmountMinor: -2_000,
		ConfirmedOccurredAt: day(-14), CurrentAmountMinor: i64(-2_000), CurrentOccurredAt: at(-14)})
	f.expectPoint("bound moved, cp", acc.ID, cp.ID, ledger.CheckpointReconciled, 0, ledger.CheckpointMarks{OK: 1})
	f.expectMarksAgree("bound moved", acc.ID, b.ID, c.ID)

	// A time edited across a checkpoint: moved; back: ok.
	f.update(c.ID, ledger.TransactionPatch{OccurredAt: at(-15)})
	f.expectPoint("across", acc.ID, mid.ID, ledger.CheckpointOpen, -4_000, ledger.CheckpointMarks{Moved: 2, Unmarked: 1})
	f.expectPoint("across, cp", acc.ID, cp.ID, ledger.CheckpointBroken, 4_000, ledger.CheckpointMarks{})
	f.expectMarksAgree("across", acc.ID, b.ID, c.ID)
	f.update(c.ID, ledger.TransactionPatch{OccurredAt: at(-12)})
	f.expectPoint("back", acc.ID, cp.ID, ledger.CheckpointReconciled, 0, ledger.CheckpointMarks{OK: 1})
	f.expectMarksAgree("back", acc.ID, b.ID, c.ID)
	// Past the last checkpoint no interval covers it: moved too.
	f.update(c.ID, ledger.TransactionPatch{OccurredAt: at(-5)})
	if m := f.markOf(c.ID, acc.ID); m.State != ledger.MarkMoved {
		t.Fatalf("past the last checkpoint: %+v", m)
	}
	f.expectPoint("past the last", acc.ID, cp.ID, ledger.CheckpointBroken, 4_000, ledger.CheckpointMarks{})
	f.update(c.ID, ledger.TransactionPatch{OccurredAt: at(-12)})
	if m := f.markOf(c.ID, acc.ID); m.State != ledger.MarkOK || m.CheckpointID != cp.ID {
		t.Fatalf("back from past the last: %+v", m)
	}
}

func TestCheckpointValidation(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	day, _ := days()
	acc := f.account("Karta", "card", "UZS", 0)
	now := time.Now()
	for name, c := range map[string]struct {
		in            ledger.CheckpointInput
		field, reason string
	}{
		"too far ahead": {ledger.CheckpointInput{At: now.Add(25 * time.Hour)}, "at", access.ReasonOutOfRange},
		"absurd year":   {ledger.CheckpointInput{At: time.Date(1800, 1, 1, 0, 0, 0, 0, time.UTC)}, "at", access.ReasonOutOfRange},
		"balance":       {ledger.CheckpointInput{At: day(-1), BalanceMinor: ledger.MaxBalanceMinor + 1}, "balanceMinor", access.ReasonOutOfRange},
		"negative":      {ledger.CheckpointInput{At: day(-1), BalanceMinor: -ledger.MaxBalanceMinor - 1}, "balanceMinor", access.ReasonOutOfRange},
		"long note":     {ledger.CheckpointInput{At: day(-1), Note: strings.Repeat("oʻ", 101)}, "note", httpx.ReasonTooLong},
		"control":       {ledger.CheckpointInput{At: day(-1), Note: "a\x01b"}, "note", httpx.ReasonInvalid},
	} {
		_, err := f.svc.CreateCheckpoint(ctx, f.user, f.hh, acc.ID, c.in)
		expectInvalid(t, name, err, c.field, c.reason)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM account_checkpoints WHERE account_id = $1", acc.ID); n != 0 {
		t.Fatalf("%d checkpoints written by refused requests", n)
	}
	soon := now.Add(23 * time.Hour)
	c, err := f.svc.CreateCheckpoint(ctx, f.user, f.hh, acc.ID, ledger.CheckpointInput{At: soon, BalanceMinor: ledger.MaxBalanceMinor, Note: " " + strings.Repeat("oʻ", 100) + "\n"})
	if err != nil || !c.At.Equal(soon.Truncate(time.Microsecond)) || c.Note != strings.Repeat("oʻ", 100) {
		t.Fatalf("at the bounds: %v %+v", err, c)
	}

	// One checkpoint per instant (to the microsecond, as stored).
	first := f.checkpoint(acc.ID, day(-5).Add(123456789*time.Nanosecond), 0)
	_, err = f.checkpointAs(f.user, acc.ID, day(-5).Add(123456001*time.Nanosecond), 0)
	var he *httpx.Error
	if !errors.Is(err, access.ErrCheckpointExists) || !errors.As(access.HTTP(err), &he) || he.Status != 409 || he.Code != httpx.CodeCheckpointExists {
		t.Fatalf("same instant: %v", err)
	}
	second := f.checkpoint(acc.ID, day(-4), 0)
	if _, err := f.svc.UpdateCheckpoint(ctx, f.user, f.hh, acc.ID, second.ID, ledger.CheckpointPatch{At: &first.At}); !errors.Is(err, access.ErrCheckpointExists) {
		t.Fatalf("moved onto another: %v", err)
	}

	// Ids: an unknown or another household's account, another account's checkpoint.
	otherAcc := f.account("Boshqa", "cash", "UZS", 0)
	foreign := newFixture(t, "UZS")
	foreignCp := foreign.checkpoint(foreign.cash, day(-3), 0)
	for name, call := range map[string]func() error{
		"unknown account": func() error { _, err := f.checkpointAs(f.user, otherAcc.ID+1_000_000, day(-1), 0); return err },
		"foreign account": func() error { _, err := f.checkpointAs(f.user, foreign.cash, day(-1), 0); return err },
		"list foreign":    func() error { _, err := f.svc.ListCheckpoints(ctx, f.user, f.hh, foreign.cash); return err },
		"not a member":    func() error { _, err := f.svc.ListCheckpoints(ctx, f.user, foreign.hh, foreign.cash); return err },
		"get foreign":     func() error { _, err := f.svc.GetCheckpoint(ctx, f.user, f.hh, foreign.cash, foreignCp.ID); return err },
		"other account's": func() error { _, err := f.svc.GetCheckpoint(ctx, f.user, f.hh, otherAcc.ID, first.ID); return err },
		"update other's": func() error {
			_, err := f.svc.UpdateCheckpoint(ctx, f.user, f.hh, otherAcc.ID, first.ID, ledger.CheckpointPatch{Note: ptr("x")})
			return err
		},
		"delete other's": func() error { return f.svc.DeleteCheckpoint(ctx, f.user, f.hh, otherAcc.ID, first.ID) },
		"reconcile other's": func() error {
			_, err := f.svc.ReconcileCheckpoint(ctx, f.user, f.hh, otherAcc.ID, first.ID)
			return err
		},
		"unreconcile foreign": func() error {
			_, err := f.svc.UnreconcileCheckpoint(ctx, f.user, f.hh, foreign.cash, foreignCp.ID)
			return err
		},
	} {
		if err := call(); !errors.Is(err, access.ErrNotFound) {
			t.Fatalf("%s: %v", name, err)
		}
	}
	if foreign.point(foreign.cash, foreignCp.ID).Note != "" {
		t.Fatal("the foreign checkpoint changed")
	}

	// An archived account takes no new checkpoint; its existing ones are
	// edited, reconciled and deleted.
	if _, err := f.svc.UpdateAccount(ctx, f.user, f.hh, acc.ID, ledger.AccountPatch{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.checkpointAs(f.user, acc.ID, day(-2), 0); !errors.Is(err, access.ErrArchived) {
		t.Fatalf("archived: %v", err)
	}
	f.updateCheckpoint(acc.ID, first.ID, ledger.CheckpointPatch{Note: ptr("arxivda")})
	f.reconcile(acc.ID, first.ID)
	if _, err := f.svc.UnreconcileCheckpoint(ctx, f.user, f.hh, acc.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DeleteCheckpoint(ctx, f.user, f.hh, acc.ID, second.ID); err != nil {
		t.Fatal(err)
	}

	// At most LimitAccountCheckpoints per account (the rest put in by SQL).
	if _, err := f.st.Pool.Exec(ctx, `INSERT INTO account_checkpoints (household_id, account_id, at, balance_minor, created_by)
		SELECT $1, $2, $3::timestamptz - g * interval '1 hour', 0, $4 FROM generate_series(1, $5::int) g`,
		f.hh, otherAcc.ID, day(-30), f.member, access.LimitAccountCheckpoints.Max-1); err != nil {
		t.Fatal(err)
	}
	f.checkpoint(otherAcc.ID, day(-2), 0)
	_, err = f.checkpointAs(f.user, otherAcc.ID, day(-1), 0)
	if !errors.Is(err, access.ErrLimitReached) || !errors.As(access.HTTP(err), &he) || he.Details["limit"] != "account_checkpoints" {
		t.Fatalf("limit: %v", err)
	}
	f.checkpoint(f.cash, day(-1), 0) // per account
}

// Reading: owner, adult, proxy, viewer; writing: owner and adult. A child
// is refused everything, even on its own wallet, and never sees a mark.
func TestCheckpointRoles(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	day, at := days()
	kidUser := newUser(t, f.st)
	kid := f.addMember(kidUser, "child")
	wallet := f.ownedAccount("Hamyon", "UZS", &kid)
	allowance := f.create(ledger.NewTransaction{Type: ledger.TypeTransfer, AmountMinor: 5_000, AccountID: f.cash, ToAccountID: wallet.ID, OccurredAt: at(-3)})
	cp := f.checkpoint(wallet.ID, day(-1), 5_000)
	f.reconcile(wallet.ID, cp.ID)

	writes := func(user int64) map[string]error {
		c, err := f.checkpointAs(user, f.cash, day(-2), -5_000)
		id := c.ID
		if err != nil {
			id = cp.ID
		}
		_, upd := f.svc.UpdateCheckpoint(ctx, user, f.hh, wallet.ID, cp.ID, ledger.CheckpointPatch{Note: ptr("x")})
		_, rec := f.svc.ReconcileCheckpoint(ctx, user, f.hh, wallet.ID, cp.ID)
		_, unr := f.svc.UnreconcileCheckpoint(ctx, user, f.hh, wallet.ID, cp.ID)
		del := f.svc.DeleteCheckpoint(ctx, user, f.hh, f.cash, id)
		f.reconcile(wallet.ID, cp.ID) // as it was
		return map[string]error{"create": err, "update": upd, "reconcile": rec, "unreconcile": unr, "delete": del}
	}
	reads := func(user int64) map[string]error {
		_, list := f.svc.ListCheckpoints(ctx, user, f.hh, wallet.ID)
		_, get := f.svc.GetCheckpoint(ctx, user, f.hh, wallet.ID, cp.ID)
		return map[string]error{"list": list, "get": get}
	}
	for _, role := range []string{"adult", "proxy", "viewer", "child"} {
		u := kidUser
		if role != "child" {
			u = newUser(t, f.st)
			f.addMember(u, role)
		}
		for what, err := range reads(u) {
			if want := role != "child"; (err == nil) != want || (!want && !errors.Is(err, access.ErrForbidden)) {
				t.Fatalf("%s %s: %v", role, what, err)
			}
		}
		for what, err := range writes(u) {
			if want := role == "adult"; (err == nil) != want || (!want && !errors.Is(err, access.ErrForbidden)) {
				t.Fatalf("%s %s: %v", role, what, err)
			}
		}
		// Marks and reconciledUntil: what the ledger's readers see.
		tr, err := f.svc.GetTransaction(ctx, u, f.hh, allowance.ID)
		if err != nil {
			t.Fatal(err)
		}
		accounts, err := f.svc.ListAccounts(ctx, u, f.hh, false)
		if err != nil {
			t.Fatal(err)
		}
		var until *time.Time
		for _, a := range accounts {
			if a.ID == wallet.ID {
				until = a.ReconciledUntil
			}
		}
		if role == "child" {
			if tr.Reconciled == nil || len(tr.Reconciled) != 0 || until != nil {
				t.Fatalf("the child sees marks %v, reconciledUntil %v", tr.Reconciled, until)
			}
			var n int64
			if err := f.st.WithUser(ctx, kidUser, func(tx *store.Tx) error {
				return tx.Raw.QueryRow(ctx, "SELECT (SELECT count(*) FROM account_checkpoints) + (SELECT count(*) FROM reconciled_entries)").Scan(&n)
			}); err != nil || n != 0 {
				t.Fatalf("the child reads %d checkpoint rows: %v", n, err)
			}
		} else if len(tr.Reconciled) != 1 || until == nil || !until.Equal(day(-1)) {
			t.Fatalf("%s sees marks %v, reconciledUntil %v", role, tr.Reconciled, until)
		}
	}

	// A proxy, who may not touch the marks, still deletes a marked
	// transaction: the tombstone is the foreign key's doing.
	proxy := newUser(t, f.st)
	f.addMember(proxy, "proxy")
	marked := f.spend(f.cash, 1_000, at(-4))
	cashCp := f.checkpoint(f.cash, day(-1), -6_000)
	f.reconcile(f.cash, cashCp.ID)
	if err := f.svc.DeleteTransaction(ctx, proxy, f.hh, marked.ID); err != nil {
		t.Fatalf("a proxy deletes a marked transaction: %v", err)
	}
	f.expectPoint("deleted by the proxy", f.cash, cashCp.ID, ledger.CheckpointBroken, 1_000, ledger.CheckpointMarks{OK: 1, Deleted: 1})
}

// A batch create of type opening writes an account's opening balance, as
// account creation does: one per account, not on an archived account.
func TestBatchOpeningBalance(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	day, at := days()
	acc := f.account("Kredit karta", "card", "UZS", 0)
	const key = "6a3c1f0e-8b7d-4e2a-9c5f-1d2e3f4a5b6c"
	opening := ledger.NewTransaction{Type: ledger.TypeOpening, AmountMinor: -50_000, AccountID: acc.ID, OccurredAt: at(-30), Note: " qarz ", ClientID: key}
	res := f.batch(opCreate(opening), opCreate(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1_000, AccountID: acc.ID,
		CategoryID: f.cats["food"], OccurredAt: at(-29)}))
	tr := res[0].Transaction
	if tr.Type != ledger.TypeOpening || tr.AmountMinor != -50_000 || tr.MemberID != f.member || !tr.OccurredAt.Equal(day(-30)) ||
		tr.Note != "qarz" || tr.Source != ledger.SourceApp || tr.CategoryID != nil || tr.Reconciled == nil {
		t.Fatalf("opening: %+v", tr)
	}
	f.expectBalances("opening", map[int64]int64{acc.ID: -51_000})
	if n := scalar(t, f.st, "SELECT count(*) FROM audit_log WHERE entity_id = $1 AND action = 'transaction.create'", tr.ID); n != 1 {
		t.Fatalf("%d audit rows", n)
	}
	// Repeated with its key: the same transaction, nothing new.
	rows := f.footprint()
	if again := f.batch(opCreate(opening)); again[0].ID != tr.ID || f.footprint() != rows {
		t.Fatalf("replay: %+v", again[0])
	}
	other := opening
	other.AmountMinor = -60_000
	_, err := f.batchAs(f.user, opCreate(other))
	expectOpErr(t, "same key, other amount", err, 0, 0, access.ErrConflict)

	// One per account: a second one, also one written earlier in the same
	// batch or by account creation, is refused.
	second := ledger.NewTransaction{Type: ledger.TypeOpening, AmountMinor: 1, AccountID: acc.ID}
	_, err = f.batchAs(f.user, opCreate(second))
	expectOpInvalid(t, "second opening", err, 0, 0, "accountId", ledger.ReasonOpeningExists)
	fresh := f.account("Yangi", "cash", "UZS", 0)
	both := ledger.NewTransaction{Type: ledger.TypeOpening, AmountMinor: 7, AccountID: fresh.ID}
	_, err = f.batchAs(f.user, opCreate(both), opCreate(both))
	expectOpInvalid(t, "two in one batch", err, 1, 0, "accountId", ledger.ReasonOpeningExists)
	if n := scalar(t, f.st, "SELECT count(*) FROM transactions WHERE account_id = $1", fresh.ID); n != 0 {
		t.Fatalf("the refused batch wrote %d transactions", n)
	}
	withOpening := f.account("Omonat", "deposit", "UZS", 5_000)
	_, err = f.batchAs(f.user, opCreate(ledger.NewTransaction{Type: ledger.TypeOpening, AmountMinor: 1, AccountID: withOpening.ID}))
	expectOpInvalid(t, "opened with a balance", err, 0, 0, "accountId", ledger.ReasonOpeningExists)

	// The member is the account's owner.
	kid := f.addMember(newUser(t, f.st), "child")
	wallet := f.ownedAccount("Hamyon", "UZS", &kid)
	if r := f.batch(opCreate(ledger.NewTransaction{Type: ledger.TypeOpening, AmountMinor: 2_000, AccountID: wallet.ID})); r[0].Transaction.MemberID != kid {
		t.Fatalf("a child's wallet: %+v", r[0].Transaction)
	}

	// The body: a signed non-zero amount within bounds, nothing else.
	for name, c := range map[string]struct {
		in            ledger.NewTransaction
		field, reason string
	}{
		"zero":       {ledger.NewTransaction{AmountMinor: 0}, "amountMinor", httpx.ReasonInvalid},
		"too large":  {ledger.NewTransaction{AmountMinor: -ledger.MaxAmountMinor - 1}, "amountMinor", access.ReasonOutOfRange},
		"future":     {ledger.NewTransaction{AmountMinor: 1, OccurredAt: at(2)}, "occurredAt", ledger.ReasonInFuture},
		"category":   {ledger.NewTransaction{AmountMinor: 1, CategoryID: f.cats["food"]}, "categoryId", access.ReasonNotAllowed},
		"member":     {ledger.NewTransaction{AmountMinor: 1, MemberID: &f.member}, "memberId", access.ReasonNotAllowed},
		"fee":        {ledger.NewTransaction{AmountMinor: 1, FeeMinor: 5}, "feeMinor", access.ReasonNotAllowed},
		"secret":     {ledger.NewTransaction{AmountMinor: 1, SecretUntil: ptr(localDay(3))}, "secretUntil", access.ReasonNotAllowed},
		"note":       {ledger.NewTransaction{AmountMinor: 1, Note: strings.Repeat("x", ledger.MaxNoteRunes+1)}, "note", httpx.ReasonTooLong},
		"no account": {ledger.NewTransaction{AmountMinor: 1, AccountID: -1}, "accountId", httpx.ReasonRequired},
	} {
		in := c.in
		in.Type = ledger.TypeOpening
		if in.AccountID == 0 {
			in.AccountID = fresh.ID
		}
		_, err := f.batchAs(f.user, opCreate(in))
		expectOpInvalid(t, name, err, 0, 0, c.field, c.reason)
	}
	foreign := newFixture(t, "UZS")
	_, err = f.batchAs(f.user, opCreate(ledger.NewTransaction{Type: ledger.TypeOpening, AmountMinor: 1, AccountID: foreign.cash}))
	expectOpErr(t, "another household's account", err, 0, 0, access.ErrNotFound)
	if _, err := f.svc.UpdateAccount(ctx, f.user, f.hh, fresh.ID, ledger.AccountPatch{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	_, err = f.batchAs(f.user, opCreate(both))
	expectOpErr(t, "archived", err, 0, 0, access.ErrArchived)

	// Only a batch creates it: a single create refuses the type.
	_, _, err = f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeOpening, AmountMinor: 1, AccountID: wallet.ID})
	expectInvalid(t, "single create", err, "type", "")

	// Dated before the history, it is reconciled like any other transaction.
	cp := f.checkpoint(acc.ID, day(-28), -51_000)
	f.reconcile(acc.ID, cp.ID)
	if f.markOf(tr.ID, acc.ID).State != ledger.MarkOK {
		t.Fatal("the opening is not marked")
	}
}

// Reconciling takes the interval's rows before the account, as every ledger
// writer does: a writer holding a row and waiting for the account is waited
// for, not deadlocked with. The reconciliation waits on the row, not on the
// account: with the account taken first, two backends would wait for the
// advisory lock.
func TestReconcileWaitsForRowHolders(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	day, at := days()
	acc := f.account("Karta", "card", "UZS", 0)
	e1 := f.spend(acc.ID, 1_000, at(-20))
	cp := f.checkpoint(acc.ID, day(-10), -1_000)

	holder, err := f.st.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_xact_lock($1::int, $2::int)", access.LockClassAccountBalance, int32(acc.ID)); err != nil {
		t.Fatal(err)
	}
	deleted := make(chan error, 1)
	go func() { deleted <- f.svc.DeleteTransaction(ctx, f.user, f.hh, e1.ID) }()
	waitFor(t, "the delete waiting for the account", func() bool { return waitingBackends(t, f.st, "advisory") == 1 })
	reconciled := make(chan error, 1)
	go func() { _, err := f.svc.ReconcileCheckpoint(ctx, f.user, f.hh, acc.ID, cp.ID); reconciled <- err }()
	waitFor(t, "the reconciliation waiting for the row", func() bool {
		return waitingBackends(t, f.st, "") == 2 && waitingBackends(t, f.st, "advisory") == 1
	})
	_ = holder.Rollback(ctx)
	if err := <-deleted; err != nil {
		t.Fatal(err)
	}
	var bm *access.BalanceMismatchError
	if err := <-reconciled; !errors.As(err, &bm) || bm.LedgerDeltaMinor != 0 {
		t.Fatalf("reconciled after the delete: %v", err)
	}
}

// A transaction that enters the interval between the reconciliation's first
// look and its account lock, held by a writer that waits for the account,
// is not waited for: the reconciliation is told to retry and writes nothing.
func TestReconcileRetriesOnLateRow(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	day, at := days()
	acc := f.account("Karta", "card", "UZS", 0)
	f.spend(acc.ID, 1_000, at(-20))
	cp := f.checkpoint(acc.ID, day(-10), -3_000)

	holder, err := f.st.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_xact_lock($1::int, $2::int)", access.LockClassAccountBalance, int32(acc.ID)); err != nil {
		t.Fatal(err)
	}
	reconciled := make(chan error, 1)
	go func() { _, err := f.svc.ReconcileCheckpoint(ctx, f.user, f.hh, acc.ID, cp.ID); reconciled <- err }()
	waitFor(t, "the reconciliation waiting for the account", func() bool { return waitingBackends(t, f.st, "advisory") == 1 })
	// In behind its back, then held by a delete that queues for the account
	// after it.
	late := f.insertBehind(acc.ID, 2_000, day(-15))
	deleted := make(chan error, 1)
	go func() { deleted <- f.svc.DeleteTransaction(ctx, f.user, f.hh, late) }()
	waitFor(t, "the delete waiting for the account", func() bool { return waitingBackends(t, f.st, "advisory") == 2 })
	_ = holder.Rollback(ctx)

	err = <-reconciled
	var ce *access.ConflictError
	if !errors.As(err, &ce) || ce.Reason != access.ReasonRetry {
		t.Fatalf("late row: %v", err)
	}
	if err := <-deleted; err != nil {
		t.Fatal(err)
	}
	if f.entries("account_id = $1", acc.ID) != 0 || f.point(acc.ID, cp.ID).ReconciledAt != nil {
		t.Fatal("the retried reconciliation wrote something")
	}
}

// insertBehind writes an expense of amount on acc straight in SQL
// (committed), behind the back of the ledger and its locks.
func (f *fx) insertBehind(acc, amount int64, when time.Time) int64 {
	f.t.Helper()
	return scalar(f.t, f.st, `
		WITH t AS (
		  INSERT INTO transactions (household_id, type, occurred_at, amount_minor, currency, account_id, category_id, member_id, created_by)
		  VALUES ($1, 'expense', $2, $6, 'UZS', $3, $4, $5, $5) RETURNING id
		), p AS (
		  INSERT INTO postings (household_id, transaction_id, leg, account_id, category_id, amount_minor, currency)
		  SELECT $1, id, 'account', $3, NULL, -$6::bigint, 'UZS' FROM t
		  UNION ALL
		  SELECT $1, id, 'category', NULL, $4, $6::bigint, 'UZS' FROM t
		)
		SELECT id FROM t`, f.hh, when, acc, f.cats["food"], f.member, amount)
}

// An interval of more than MaxReconcileTransactions transactions (lowered
// here) is not reconciled: 409 limit_reached, nothing written — on the first
// look, and under the account lock when it grew in between. Split by
// another checkpoint, each part is; exactly at the cap is within it.
func TestReconcileCap(t *testing.T) {
	ledger.SetReconcileCap(2)
	t.Cleanup(func() { ledger.SetReconcileCap(0) })
	f := newFixture(t, "UZS")
	ctx := context.Background()
	day, at := days()
	acc := f.account("Karta", "card", "UZS", 0)
	f.spend(acc.ID, 1_000, at(-20))
	f.spend(acc.ID, 2_000, at(-18))
	f.spend(acc.ID, 4_000, at(-14))
	cp := f.checkpoint(acc.ID, day(-10), -7_000)

	refused := func(what string, err error) {
		t.Helper()
		var le *access.LimitError
		if !errors.As(err, &le) || *le != (access.LimitError{Kind: ledger.LimitReconcileTransactions, Max: 2}) {
			t.Fatalf("%s: %v", what, err)
		}
		var he *httpx.Error
		if !errors.As(access.HTTP(err), &he) || he.Status != 409 || he.Code != httpx.CodeLimitReached ||
			he.Details["limit"] != "reconcile_transactions" || he.Details["max"] != int64(2) ||
			he.Message == httpx.CodeLimitReached+".reconcile_transactions" {
			t.Fatalf("%s as HTTP: %+v", what, he)
		}
	}
	rows, audits := f.entries("account_id = $1", acc.ID), f.footprint()
	_, err := f.svc.ReconcileCheckpoint(ctx, f.user, f.hh, acc.ID, cp.ID)
	refused("over the cap", err)
	if f.entries("account_id = $1", acc.ID) != rows || f.footprint() != audits || f.point(acc.ID, cp.ID).ReconciledAt != nil {
		t.Fatal("a refused reconciliation wrote something")
	}

	// Split: two and one, each reconciled.
	mid := f.checkpoint(acc.ID, day(-16), -3_000)
	f.reconcile(acc.ID, mid.ID)
	f.reconcile(acc.ID, cp.ID)

	// Within the cap on the first look, over it under the account lock.
	holder, err := f.st.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback(ctx) }()
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_xact_lock($1::int, $2::int)", access.LockClassAccountBalance, int32(acc.ID)); err != nil {
		t.Fatal(err)
	}
	reconciled := make(chan error, 1)
	go func() { _, err := f.svc.ReconcileCheckpoint(ctx, f.user, f.hh, acc.ID, mid.ID); reconciled <- err }()
	waitFor(t, "the reconciliation waiting for the account", func() bool { return waitingBackends(t, f.st, "advisory") == 1 })
	f.insertBehind(acc.ID, 500, day(-17))
	_ = holder.Rollback(ctx)
	refused("grown under the lock", <-reconciled)
	if d := f.point(acc.ID, mid.ID); d.ReconciledAt == nil || d.Interval.Marks != (ledger.CheckpointMarks{OK: 2, Unmarked: 1}) {
		t.Fatalf("the refused reconciliation changed the marks: %+v", d)
	}
}
