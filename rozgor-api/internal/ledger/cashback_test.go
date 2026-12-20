package ledger_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

func TestCashbackLifecycle(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t, "UZS")
	card := f.account("Karta *4321", "card", "UZS", 100_000).ID
	cbWallet := f.account("Bonus keshbek", "ewallet", "UZS", 0).ID
	usdAcc := f.account("USD", "card", "USD", 1_000).ID
	b := true

	// Record expense on card with linked cashback income on separate ewallet.
	exp := f.create(ledger.NewTransaction{
		Type:              ledger.TypeExpense,
		AmountMinor:       170_000,
		AccountID:         card,
		CategoryID:        f.cats["transport"],
		Note:              "Avtobus",
		CashbackMinor:     34_000,
		CashbackAccountID: cbWallet,
	})
	f.expectBalances("after cashback expense", map[int64]int64{
		card:     -70_000,
		cbWallet: 34_000,
	})

	// Linked cashback income row uses cashback system category and relatedId.
	page, err := f.svc.ListTransactions(ctx, f.user, f.hh, ledger.Filter{RelatedID: exp.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("related items = %d, want 1", len(page.Items))
	}
	cbTx := page.Items[0]
	if cbTx.Type != ledger.TypeIncome || cbTx.AmountMinor != 34_000 ||
		cbTx.AccountID == nil || *cbTx.AccountID != cbWallet ||
		cbTx.CategoryID == nil || *cbTx.CategoryID != f.cats["cashback"] ||
		cbTx.RelatedID == nil || *cbTx.RelatedID != exp.ID {
		t.Fatalf("unexpected linked cashback tx: %+v", cbTx)
	}

	// Deleting parent expense cascades and reverses BOTH accounts.
	if err := f.svc.DeleteTransaction(ctx, f.user, f.hh, exp.ID); err != nil {
		t.Fatal(err)
	}
	f.expectBalances("after delete expense", map[int64]int64{
		card:     100_000,
		cbWallet: 0,
	})

	// Omitting CashbackAccountID defaults to the expense account itself.
	expSame := f.create(ledger.NewTransaction{
		Type:          ledger.TypeExpense,
		AmountMinor:   20_000,
		AccountID:     card,
		CategoryID:    f.cats["food"],
		CashbackMinor: 1_000,
	})
	f.expectBalances("same-account cashback", map[int64]int64{card: 81_000})
	_ = f.svc.DeleteTransaction(ctx, f.user, f.hh, expSame.ID)

	// Validation rules.
	if _, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{
		Type: ledger.TypeIncome, AmountMinor: 100, AccountID: card, CategoryID: f.cats["salary"], CashbackMinor: 10,
	}); !isValidation(err, "cashbackMinor") {
		t.Fatalf("income cashback: %v", err)
	}
	if _, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 100, AccountID: card, CategoryID: f.cats["food"], CashbackAccountID: cbWallet,
	}); !isValidation(err, "cashbackAccountId") {
		t.Fatalf("cashbackAccountId without amount: %v", err)
	}
	tomorrow := time.Now().Add(24 * time.Hour)
	if _, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 100, AccountID: card, CategoryID: f.cats["food"],
		SecretUntil: &tomorrow, CashbackMinor: 10, CashbackAccountID: cbWallet,
	}); !isValidation(err, "secretUntil") {
		t.Fatalf("secret with cashback: %v", err)
	}
	if _, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 100, AccountID: card, CategoryID: f.cats["food"],
		CashbackMinor: 10, CashbackAccountID: usdAcc,
	}); !errors.Is(err, access.ErrCurrencyMismatch) {
		t.Fatalf("currency mismatch: got %v", err)
	}
	if _, err := f.svc.UpdateAccount(ctx, f.user, f.hh, cbWallet, ledger.AccountPatch{Archived: &b}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 100, AccountID: card, CategoryID: f.cats["food"],
		CashbackMinor: 10, CashbackAccountID: cbWallet,
	}); !errors.Is(err, access.ErrArchived) {
		t.Fatalf("archived cashback account: %v", err)
	}
}
