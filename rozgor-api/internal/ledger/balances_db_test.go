package ledger_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

func balOf(t *testing.T, tx ledger.Transaction, accID int64) ledger.TransactionAccountBalance {
	t.Helper()
	for _, b := range tx.Balances {
		if b.AccountID == accID {
			return b
		}
	}
	t.Fatalf("tx %d missing balance for account %d: %+v", tx.ID, accID, tx.Balances)
	return ledger.TransactionAccountBalance{}
}

func TestTransactionBalancesLifecycleAndTieBreak(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "UZS")
	day, _ := days()

	card := f.account("Karta", "card", "UZS", 1_000_000)
	usd := f.account("Dollar", "cash", "USD", 5_000)

	// Move both openings to an early day so all events come strictly after them.
	early := day(-10)
	for _, accID := range []int64{card.ID, usd.ID} {
		pageOpen, err := f.svc.ListTransactions(ctx, f.user, f.hh, ledger.Filter{AccountID: accID, Type: ledger.TypeOpening})
		if err != nil || len(pageOpen.Items) != 1 {
			t.Fatalf("opening lookup (acc=%d): %v len=%d", accID, err, len(pageOpen.Items))
		}
		if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, pageOpen.Items[0].ID, ledger.TransactionPatch{OccurredAt: &early}); err != nil {
			t.Fatal(err)
		}
	}

	tSame := day(-3)
	// Two transactions at identical occurredAt: running balance must follow (occurred_at, id).
	tx1, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 200_000, AccountID: card.ID, CategoryID: f.cats["food"],
		OccurredAt: &tSame, StatedBalanceMinor: ptr(int64(800_000)), StatedBalanceSource: ledger.BalanceSourceBank,
		VerifyBalance: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	b1 := balOf(t, tx1, card.ID)
	if b1.BalanceAfterMinor != 800_000 || b1.Status != ledger.BalanceStatusVerified ||
		b1.StatedBalanceMinor == nil || *b1.StatedBalanceMinor != 800_000 ||
		b1.StatedSource == nil || *b1.StatedSource != ledger.BalanceSourceBank ||
		b1.VerifiedVia == nil || *b1.VerifiedVia != ledger.BalanceVerifiedViaRow {
		t.Fatalf("tx1 balance: %+v", b1)
	}

	tx2, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 50_000, AccountID: card.ID, CategoryID: f.cats["food"],
		OccurredAt: &tSame, StatedBalanceMinor: ptr(int64(740_000)), // intentionally 10k off -> mismatch
	})
	if err != nil {
		t.Fatal(err)
	}
	b2 := balOf(t, tx2, card.ID)
	if b2.BalanceAfterMinor != 750_000 || b2.Status != ledger.BalanceStatusMismatch ||
		b2.DiffMinor == nil || *b2.DiffMinor != -10_000 ||
		b2.StatedSource == nil || *b2.StatedSource != ledger.BalanceSourceManual {
		t.Fatalf("tx2 mismatch: %+v", b2)
	}

	// Verifying while stated != ledger -> BalanceMismatchError (409 balance_mismatch).
	_, err = f.svc.SetTransactionBalance(ctx, f.user, f.hh, tx2.ID, card.ID, ledger.BalanceSetInput{Verified: ptr(true)})
	var bm *access.BalanceMismatchError
	if !errors.As(err, &bm) || bm.LedgerDeltaMinor != 750_000 || bm.StatedDeltaMinor != 740_000 || bm.DiffMinor != -10_000 {
		t.Fatalf("verify mismatch err = %v", err)
	}

	// Clear stated balance on tx2 and verify it -> verified.
	tx2Cleared, err := f.svc.SetTransactionBalance(ctx, f.user, f.hh, tx2.ID, card.ID, ledger.BalanceSetInput{
		StatedBalanceMinor: httpx.Optional[int64]{Set: true, Null: true},
		Verified:           ptr(true),
	})
	if err != nil {
		t.Fatal(err)
	}
	b2v := balOf(t, tx2Cleared, card.ID)
	if b2v.Status != ledger.BalanceStatusVerified || b2v.StatedBalanceMinor != nil || b2v.VerifiedBalanceMinor == nil || *b2v.VerifiedBalanceMinor != 750_000 {
		t.Fatalf("tx2 verified after clear: %+v", b2v)
	}

	// Cross-currency transfer: both accounts get accurate post-op balances.
	tXfer := day(-2)
	toAmt := int64(500)
	xfer, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{
		Type: ledger.TypeTransfer, AmountMinor: 60_000, AccountID: card.ID, ToAccountID: usd.ID, ToAmountMinor: &toAmt,
		OccurredAt: &tXfer, StatedBalanceMinor: ptr(int64(690_000)), ToStatedBalanceMinor: ptr(int64(5_500)),
		VerifyBalance: true, ToVerifyBalance: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(xfer.Balances) != 2 {
		t.Fatalf("transfer balances len = %d", len(xfer.Balances))
	}
	bxFrom := balOf(t, xfer, card.ID)
	bxTo := balOf(t, xfer, usd.ID)
	if bxFrom.BalanceAfterMinor != 690_000 || bxFrom.Status != ledger.BalanceStatusVerified ||
		bxTo.BalanceAfterMinor != 5_500 || bxTo.Currency != "USD" || bxTo.Status != ledger.BalanceStatusVerified {
		t.Fatalf("transfer legs: from=%+v to=%+v", bxFrom, bxTo)
	}

	// Editing an earlier transaction (tx1 amount 200k -> 210k) shifts tx2 & xfer on card -> both become "broken"!
	if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, tx1.ID, ledger.TransactionPatch{AmountMinor: ptr(int64(210_000))}); err != nil {
		t.Fatal(err)
	}
	tx2AfterEdit, err := f.svc.GetTransaction(ctx, f.user, f.hh, tx2.ID)
	if err != nil {
		t.Fatal(err)
	}
	b2Broken := balOf(t, tx2AfterEdit, card.ID)
	if b2Broken.BalanceAfterMinor != 740_000 || b2Broken.Status != ledger.BalanceStatusBroken ||
		b2Broken.DiffMinor == nil || *b2Broken.DiffMinor != 10_000 {
		t.Fatalf("tx2 after earlier edit should be broken: %+v", b2Broken)
	}
	// Reverting tx1 back to 200k restores tx2 to verified!
	if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, tx1.ID, ledger.TransactionPatch{AmountMinor: ptr(int64(200_000))}); err != nil {
		t.Fatal(err)
	}
	tx2Restored, err := f.svc.GetTransaction(ctx, f.user, f.hh, tx2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if b := balOf(t, tx2Restored, card.ID); b.Status != ledger.BalanceStatusVerified {
		t.Fatalf("tx2 after revert should be verified again: %+v", b)
	}

	// Moving tx1 from card to f.cash deletes stale transaction_balances for card!
	if _, err := f.svc.UpdateTransaction(ctx, f.user, f.hh, tx1.ID, ledger.TransactionPatch{AccountID: &f.cash}); err != nil {
		t.Fatal(err)
	}
	tx1Moved, err := f.svc.GetTransaction(ctx, f.user, f.hh, tx1.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tx1Moved.Balances) != 1 || tx1Moved.Balances[0].AccountID != f.cash || tx1Moved.Balances[0].Status != ledger.BalanceStatusAuto {
		t.Fatalf("moved tx should drop stale account balance meta: %+v", tx1Moved.Balances)
	}
}

func TestTransactionBalancesCheckpointSynergyAndNoAccount(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "UZS")
	day, _ := days()

	card := f.account("Humo", "card", "UZS", 0)
	t1 := day(-4)
	tx1, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{
		Type: ledger.TypeIncome, AmountMinor: 500_000, AccountID: card.ID, CategoryID: f.cats["salary"],
		OccurredAt: &t1,
	})
	if err != nil {
		t.Fatal(err)
	}
	cp := f.checkpoint(card.ID, day(-3), 500_000)
	f.reconcile(card.ID, cp.ID)

	// Covered by checkpoint -> verifiedVia == "checkpoint", even without row-level mark.
	got1, err := f.svc.GetTransaction(ctx, f.user, f.hh, tx1.ID)
	if err != nil {
		t.Fatal(err)
	}
	b1 := balOf(t, got1, card.ID)
	if b1.Status != ledger.BalanceStatusVerified || b1.VerifiedVia == nil || *b1.VerifiedVia != ledger.BalanceVerifiedViaCheckpoint {
		t.Fatalf("checkpoint verified: %+v", b1)
	}

	// Add row-level verify -> verifiedVia == "both".
	gotBoth, err := f.svc.SetTransactionBalance(ctx, f.user, f.hh, tx1.ID, card.ID, ledger.BalanceSetInput{Verified: ptr(true)})
	if err != nil {
		t.Fatal(err)
	}
	if b := balOf(t, gotBoth, card.ID); b.Status != ledger.BalanceStatusVerified || b.VerifiedVia == nil || *b.VerifiedVia != ledger.BalanceVerifiedViaBoth {
		t.Fatalf("both verified: %+v", b)
	}

	// Debt charge has no account -> Balances is empty slice [].
	var cpID int64
	if err := f.st.Pool.QueryRow(ctx, `INSERT INTO counterparties (household_id, name, kind) VALUES ($1, 'Doʻkon', 'shop') RETURNING id`, f.hh).Scan(&cpID); err != nil {
		t.Fatal(err)
	}
	d, err := f.svc.CreateDebt(ctx, f.user, f.hh, ledger.DebtCreate{
		CounterpartyID: cpID, Direction: ledger.DebtBorrowed, Title: "Nasiya", Currency: "UZS",
		Initial: &ledger.DebtInitial{AmountMinor: 100_000},
	})
	if err != nil {
		t.Fatal(err)
	}
	charge, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{
		Type: ledger.TypeDebtCharge, AmountMinor: 25_000, DebtID: d.ID, CategoryID: f.cats["food"],
	})
	if err != nil {
		t.Fatal(err)
	}
	if charge.Balances == nil || len(charge.Balances) != 0 {
		t.Fatalf("debt_charge balances want empty slice, got %+v", charge.Balances)
	}
}

func TestTransactionBalancesPerformance2000Rows(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "UZS")
	card := f.account("MainCard", "card", "UZS", 100_000_000)

	// Seed 2,000 synthetic transactions directly across batch groups (4x500).
	base := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	for g := range 4 {
		ops := make([]ledger.BatchOp, 500)
		for i := range 500 {
			at := base.Add(time.Duration(g*500+i) * time.Hour)
			ops[i] = ledger.BatchOp{
				Op: ledger.OpCreate,
				Create: &ledger.NewTransaction{
					Type:        ledger.TypeExpense,
					AmountMinor: 1_000,
					AccountID:   card.ID,
					CategoryID:  f.cats["food"],
					OccurredAt:  &at,
				},
			}
		}
		if _, err := f.svc.ApplyBatch(ctx, f.user, f.hh, ops); err != nil {
			t.Fatalf("batch %d: %v", g, err)
		}
	}

	start := time.Now()
	page, err := f.svc.ListTransactions(ctx, f.user, f.hh, ledger.Filter{AccountID: card.ID, Limit: 100})
	elapsed := time.Since(start)
	if err != nil || len(page.Items) != 100 {
		t.Fatalf("list: %v len=%d", err, len(page.Items))
	}
	// Latest balance should equal opening 100_000_000 - 2000*1_000 = 98_000_000.
	bFirst := balOf(t, page.Items[0], card.ID)
	if bFirst.BalanceAfterMinor != 98_000_000 {
		t.Fatalf("newest balanceAfterMinor = %d, want 98000000", bFirst.BalanceAfterMinor)
	}
	if elapsed > 250*time.Millisecond {
		t.Fatalf("ListTransactions on 2000 rows took %v (too slow)", elapsed)
	}

	// Verify EXPLAIN does not do a sequential scan on transactions.
	rows, err := f.st.Pool.Query(ctx, fmt.Sprintf(`EXPLAIN
WITH bounds AS (SELECT account_id, min_at FROM unnest(ARRAY[%d]::bigint[], ARRAY['2025-03-10T00:00:00Z']::timestamptz[]) AS b(account_id, min_at)),
totals AS (SELECT b.account_id, COALESCE(SUM(p.amount_minor), 0)::bigint AS total FROM bounds b LEFT JOIN postings p ON p.household_id = %d AND p.account_id = b.account_id GROUP BY b.account_id),
touched_tx AS (
  SELECT b.account_id, t.id AS transaction_id, t.occurred_at FROM bounds b JOIN transactions t ON t.household_id = %d AND t.account_id = b.account_id AND t.occurred_at >= b.min_at
  UNION
  SELECT b.account_id, t.id AS transaction_id, t.occurred_at FROM bounds b JOIN transactions t ON t.household_id = %d AND t.to_account_id = b.account_id AND t.occurred_at >= b.min_at
)
SELECT * FROM touched_tx`, card.ID, f.hh, f.hh, f.hh))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan strings.Builder
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		plan.WriteString(line)
		plan.WriteByte('\n')
	}
	if strings.Contains(plan.String(), "Seq Scan on transactions") {
		t.Fatalf("expected index scan on transactions, got:\n%s", plan.String())
	}
}
