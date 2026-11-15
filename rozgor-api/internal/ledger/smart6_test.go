package ledger_test

import (
	"context"
	"errors"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// childFx: a household with a real child owning a cash wallet.
func childFx(t *testing.T) (*fx, int64, int64, int64) {
	f := newFixture(t, "UZS")
	kidUser := newUser(t, f.st)
	kid := f.addMember(kidUser, "child")
	if _, err := f.st.Pool.Exec(context.Background(), "SELECT seed_member_defaults($1, $2)", f.hh, kid); err != nil {
		t.Fatal(err)
	}
	wallet := scalar(t, f.st, "SELECT id FROM accounts WHERE household_id = $1 AND owner_member_id = $2", f.hh, kid)
	return f, kidUser, kid, wallet
}

// Parsing a draft holds no pool connection: the text is read before the
// database transaction is opened.
func TestDraftParsingHoldsNoConnection(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	var held []int32
	ledger.SetAfterSmartParse(func() { held = append(held, f.st.Pool.Stat().AcquiredConns()) })
	defer ledger.SetAfterSmartParse(nil)
	if _, err := f.svc.DraftBankMessage(ctx, f.user, f.hh, "Oplata ➖ 1 000 UZS\n💳 *1234\n💰 5 000 UZS"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.DraftReceipt(ctx, f.user, f.hh, "https://ofd.soliq.uz/check?t=UZ1&r=1&c=20261115143205&s=1"); err != nil {
		t.Fatal(err)
	}
	if len(held) != 2 || held[0] != 0 || held[1] != 0 {
		t.Fatalf("connections held while parsing: %v", held)
	}
}

// Without a date and a balance two identical purchases cannot be told
// apart: a random key, no "already recorded".
func TestBankClientIDRule(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	plain := "Oplata 10 000 UZS, karta *1234"
	a, err := f.svc.DraftBankMessage(ctx, f.user, f.hh, plain)
	if err != nil {
		t.Fatal(err)
	}
	f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1_000_000, AccountID: f.cash, CategoryID: f.cats["food"], ClientID: a.ClientID})
	b, err := f.svc.DraftBankMessage(ctx, f.user, f.hh, plain)
	if err != nil || b.ClientID == a.ClientID || b.ExistingTransactionID != nil || b.ClientID[14] != '4' {
		t.Fatalf("plain message: %+v %+v %v", a, b, err)
	}
	f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1_000_000, AccountID: f.cash, CategoryID: f.cats["food"], ClientID: b.ClientID})
	for _, text := range []string{"Oplata 10 000 UZS, karta *1234, 15.11.2026 10:00", "Oplata 10 000 UZS, karta *1234, balans 5 000 UZS"} {
		x, err1 := f.svc.DraftBankMessage(ctx, f.user, f.hh, text)
		y, err2 := f.svc.DraftBankMessage(ctx, f.user, f.hh, text)
		if err1 != nil || err2 != nil || x.ClientID != y.ClientID || x.ClientID[14] != '5' {
			t.Fatalf("%q: %+v %+v", text, x, y)
		}
	}
}

// A row-level-security refusal the Go checks did not foresee (the wallet's
// owner changed between the check and the write) is a clean 403/404, never 500.
func TestChildWriteRaceIsClean(t *testing.T) {
	f, kidUser, kid, wallet := childFx(t)
	ctx := context.Background()
	move := func(owner int64) func(string) {
		return func(string) {
			if _, err := f.st.Pool.Exec(ctx, "UPDATE accounts SET owner_member_id = $1 WHERE id = $2", owner, wallet); err != nil {
				t.Error(err)
			}
		}
	}
	defer ledger.SetRaceHook(nil)

	// Insert: the wallet becomes the parent's right before the header is inserted.
	ledger.SetRaceHook(move(f.member))
	_, _, err := f.svc.CreateTransaction(ctx, kidUser, f.hh, ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 5, AccountID: wallet, CategoryID: f.cats["food"]})
	if !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("insert race: %v", err)
	}
	if access.HTTP(err).Error() != "forbidden" {
		t.Fatalf("insert race maps to %v", access.HTTP(err))
	}
	ledger.SetRaceHook(nil)
	move(kid)("")

	// Update: the same, before the header is updated.
	tr, _, err := f.svc.CreateTransaction(ctx, kidUser, f.hh, ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 5, AccountID: wallet, CategoryID: f.cats["food"]})
	if err != nil {
		t.Fatal(err)
	}
	note := "x"
	ledger.SetRaceHook(func(stage string) {
		if stage == "update" {
			move(f.member)(stage)
		}
	})
	_, err = f.svc.UpdateTransaction(ctx, kidUser, f.hh, tr.ID, ledger.TransactionPatch{Note: &note})
	if !errors.Is(err, access.ErrNotFound) && !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("update race: %v", err)
	}
	ledger.SetRaceHook(nil)
	if n := scalar(t, f.st, "SELECT count(*) FROM transactions WHERE household_id = $1 AND created_by = $2 AND note = 'x'", f.hh, kid); n != 0 {
		t.Fatal("the racing edit was written")
	}
}

// Learned phrases: at most ledger.MaxPhrases per household, the least
// recently used one gives way; normalisation is unchanged.
func TestPhraseCap(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	if _, err := f.st.Pool.Exec(ctx, `INSERT INTO entry_aliases (household_id, phrase, category_id, updated_at)
		SELECT $1, 'ibora ' || g, $2, now() - (g || ' minutes')::interval FROM generate_series(1, $3) g`, f.hh, f.cats["food"], ledger.MaxPhrases); err != nil {
		t.Fatal(err)
	}
	f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["cafe"], RememberPhrase: "Yangi  Joy"})
	if n := scalar(t, f.st, "SELECT count(*) FROM entry_aliases WHERE household_id = $1", f.hh); n != ledger.MaxPhrases {
		t.Fatalf("phrases: %d", n)
	}
	oldest := "ibora 500" // the oldest updated_at
	if n := scalar(t, f.st, "SELECT count(*) FROM entry_aliases WHERE household_id = $1 AND phrase = $2", f.hh, oldest); n != 0 {
		t.Fatal("the least recently used phrase stayed")
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM entry_aliases WHERE household_id = $1 AND phrase = 'yangi joy' AND category_id = $2", f.hh, f.cats["cafe"]); n != 1 {
		t.Fatal("the new phrase is missing")
	}
	// Re-teaching a kept phrase keeps the count.
	f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: f.cash, CategoryID: f.cats["food"], RememberPhrase: "ibora 1"})
	if n := scalar(t, f.st, "SELECT count(*) FROM entry_aliases WHERE household_id = $1", f.hh); n != ledger.MaxPhrases {
		t.Fatalf("phrases after re-teaching: %d", n)
	}
}
