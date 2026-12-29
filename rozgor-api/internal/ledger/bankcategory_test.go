package ledger_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
)

// The web's test reads the same file (statement/suggest.test.ts).
func TestNoteKey(t *testing.T) {
	raw, err := os.ReadFile("testdata/notekeys.json")
	if err != nil {
		t.Fatal(err)
	}
	var v struct{ Keys [][2]string }
	if err := json.Unmarshal(raw, &v); err != nil || len(v.Keys) < 20 {
		t.Fatalf("%d keys, %v", len(v.Keys), err)
	}
	for _, k := range v.Keys {
		if got := ledger.NoteKey(k[0]); got != k[1] {
			t.Errorf("noteKey(%q) = %q, want %q", k[0], got, k[1])
		}
	}
}

// catFx is a household with two cards of the test, and a clock.
type catFx struct {
	*fx
	card, other ledger.Account
	now         time.Time
}

func categoryFixture(t *testing.T) *catFx {
	f := newFixture(t, "UZS")
	c := &catFx{fx: f, now: time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)}
	f.svc.Now = func() time.Time { return c.now }
	c.card = c.cardAccount("Humo", "1234", "UZS")
	c.other = c.cardAccount("Uzcard", "5678", "UZS")
	return c
}

func (c *catFx) cardAccount(name, last4, cur string) ledger.Account {
	c.t.Helper()
	a, err := c.svc.CreateAccount(context.Background(), c.user, c.hh, ledger.AccountCreate{Name: name, Type: "card", Currency: cur, CardLast4: &last4})
	if err != nil {
		c.t.Fatal(err)
	}
	return a
}

// rule stores a rule as the statement tool saves it; account and partner 0: null.
func (c *catFx) rule(kind, match, text string, account, category, partner int64) int64 {
	c.t.Helper()
	return scalar(c.t, c.st, `INSERT INTO statement_rules (household_id, account_id, kind, match, text, text_key, category_id, transfer_account_id, created_by)
		VALUES ($1, nullif($2::bigint, 0), $3, $4, $5, lower($5), nullif($6::bigint, 0), nullif($7::bigint, 0), $8) RETURNING id`,
		c.hh, account, kind, match, text, category, partner, c.member)
}

func (c *catFx) dropRules() {
	c.t.Helper()
	if _, err := c.st.Pool.Exec(context.Background(), "DELETE FROM statement_rules WHERE household_id = $1", c.hh); err != nil {
		c.t.Fatal(err)
	}
}

// spend records n entries with this note, d days before now.
func (c *catFx) spend(n int, note, cat string, d int) {
	c.t.Helper()
	at := c.now.AddDate(0, 0, -d)
	for range n {
		c.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 700, AccountID: c.cash, CategoryID: c.cats[cat], Note: note, OccurredAt: &at})
	}
}

func bankText(sign, shop, card string) string {
	return "💸 Amal\n" + sign + " 45.000,00 UZS\n📍 " + shop + "\n💳 HUMOCARD *" + card + "\n🕓 14:32 15.11.2026\n💰 900.000,00 UZS"
}

func (c *catFx) draftAs(user int64, text string) ledger.BankDraft {
	c.t.Helper()
	d, err := c.svc.DraftBankMessage(context.Background(), user, c.hh, text)
	if err != nil {
		c.t.Fatal(err)
	}
	return d
}

// expect checks what an outgoing message of the first card proposes for shop:
// the category's key ("" none), its source, and the transfer partner (0 none).
func (c *catFx) expect(what, shop, cat, source string, partner int64) {
	c.t.Helper()
	c.expectDraft(what, c.draftAs(c.user, bankText("➖", shop, "1234")), cat, source, partner)
}

func (c *catFx) expectDraft(what string, d ledger.BankDraft, cat, source string, partner int64) {
	c.t.Helper()
	show := func(cat int64, source string, partner int64) string {
		return fmt.Sprintf("%d %q %d", cat, source, partner)
	}
	val := func(p *int64) int64 {
		if p == nil {
			return 0
		}
		return *p
	}
	src := ""
	if d.CategorySource != nil {
		src = *d.CategorySource
	}
	if got, want := show(val(d.CategoryID), src, val(d.RuleTransferAccountID)), show(c.cats[cat], source, partner); got != want {
		c.t.Errorf("%s: category, source, transfer = %s, want %s", what, got, want)
	}
}

func TestBankDraftRules(t *testing.T) {
	c := categoryFixture(t)
	c.expect("nothing known", "KORZINKA", "", "", 0)

	c.rule("expense", "exact", "korzinka 24", 0, c.cats["food"], 0)
	c.expect("exact, digits and case aside", "KORZINKA", "food", "rule", 0)
	c.expect("exact is the whole name", "KORZINKA GO", "", "", 0)
	c.expectDraft("the other direction", c.draftAs(c.user, bankText("➕", "KORZINKA", "1234")), "", "", 0)
	c.rule("expense", "exact", "«MAKRO» MCHJ.", 0, c.cats["household"], 0)
	c.expect("punctuation at the ends", "«MAKRO» MCHJ", "household", "rule", 0)

	// Precedence: exact, then this account's, then the longer key, then the older.
	c.dropRules()
	c.rule("expense", "contains", "yandex", 0, c.cats["transport"], 0)
	c.expect("contains", "OCTOBANK YANDEX DELI", "transport", "rule", 0)
	c.rule("expense", "contains", "yandex deli", 0, c.cats["food"], 0)
	c.expect("the longer key", "OCTOBANK YANDEX DELI", "food", "rule", 0)
	c.rule("expense", "contains", "yandex", c.other.ID, c.cats["household"], 0)
	c.expect("another account's rule", "OCTOBANK YANDEX DELI", "food", "rule", 0)
	c.expectDraft("this account's rule", c.draftAs(c.user, bankText("➖", "OCTOBANK YANDEX DELI", "5678")), "household", "rule", 0)
	c.expectDraft("an unknown card: any account's rules", c.draftAs(c.user, bankText("➖", "OCTOBANK YANDEX DELI", "9999")), "food", "rule", 0)
	c.rule("expense", "exact", "octobank yandex deli", 0, c.cats["cafe"], 0)
	c.expectDraft("exact wins", c.draftAs(c.user, bankText("➖", "OCTOBANK YANDEX DELI", "5678")), "cafe", "rule", 0)

	// A key too short to mean anything (its digits are not compared).
	c.dropRules()
	c.rule("expense", "contains", "go 2026", 0, c.cats["food"], 0)
	c.expect("a short key", "YANDEX GO", "", "", 0)

	// A target that may not be chosen now is passed over for the next rule.
	c.dropRules()
	c.rule("expense", "exact", "makro", 0, c.cats["cafe"], 0)
	c.rule("expense", "contains", "makro", 0, c.cats["food"], 0)
	if _, err := c.st.Pool.Exec(context.Background(), "UPDATE categories SET archived_at = now() WHERE id = $1", c.cats["cafe"]); err != nil {
		t.Fatal(err)
	}
	c.expect("an archived category", "MAKRO", "food", "rule", 0)

	// The phrase taught by hand comes first.
	c.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: c.cash, CategoryID: c.cats["household"], RememberPhrase: "Makro"})
	c.expect("the taught phrase", "MAKRO", "household", "phrase", 0)
}

func TestBankDraftTransferRule(t *testing.T) {
	c := categoryFixture(t)
	c.spend(3, "SQB MOBILE HUMO", "food", 10)
	c.expect("history", "SQB MOBILE HUMO", "food", "history", 0)

	c.rule("expense", "exact", "SQB MOBILE HUMO", c.card.ID, 0, c.other.ID)
	c.expect("a transfer: no expense category from history", "SQB MOBILE HUMO", "", "", c.other.ID)
	if d := c.draftAs(c.user, bankText("➖", "SQB MOBILE HUMO", "1234")); d.Type != ledger.TypeExpense {
		t.Errorf("the draft became %s", d.Type)
	}
	c.expectDraft("not on another card", c.draftAs(c.user, bankText("➖", "SQB MOBILE HUMO", "5678")), "food", "history", 0)
	c.expectDraft("not without the account", c.draftAs(c.user, bankText("➖", "SQB MOBILE HUMO", "9999")), "food", "history", 0)

	c.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1, AccountID: c.cash, CategoryID: c.cats["household"], RememberPhrase: "sqb mobile humo"})
	c.expect("both are said", "SQB MOBILE HUMO", "household", "phrase", c.other.ID)

	yes := true
	if _, err := c.svc.UpdateAccount(context.Background(), c.user, c.hh, c.other.ID, ledger.AccountPatch{Archived: &yes}); err != nil {
		t.Fatal(err)
	}
	c.expect("an archived partner", "SQB MOBILE HUMO", "household", "phrase", 0)
}

func TestBankDraftHistory(t *testing.T) {
	c := categoryFixture(t)
	c.spend(1, "HAVAS", "food", 5)
	c.expect("once is not a habit", "HAVAS", "", "", 0)
	c.spend(1, "HAVAS", "food", 6)
	c.expect("twice", "HAVAS", "food", "history", 0)
	c.spend(2, "HAVAS", "household", 7)
	c.expect("half is not most", "HAVAS", "", "", 0)
	c.spend(1, "HAVAS", "food", 8)
	c.expect("most", "HAVAS", "food", "history", 0)
	c.expectDraft("the other direction", c.draftAs(c.user, bankText("➕", "HAVAS", "1234")), "", "", 0)

	// The catch-all is never proposed, but its entries count.
	c.spend(4, "CLICK.UZ", "other_expense", 5)
	c.expect("the catch-all", "CLICK.UZ", "", "", 0)
	c.spend(3, "CLICK.UZ", "food", 5)
	c.expect("less than the catch-all", "CLICK.UZ", "", "", 0)

	c.spend(3, "ESKI JOY", "food", 200)
	c.expect("too long ago", "ESKI JOY", "", "", 0)

	// A sealed secret says nothing: its note is empty in the household's rows.
	until := c.now.AddDate(0, 0, 30)
	for range 2 {
		c.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 5, AccountID: c.cash, CategoryID: c.cats["food"], Note: "SOVGA UYI", SecretUntil: &until})
	}
	c.expect("a secret", "SOVGA UYI", "", "", 0)

	// Several messages at once: the same answers.
	c.rule("expense", "exact", "korzinka", 0, c.cats["household"], 0)
	b, err := c.svc.DraftBankBatch(context.Background(), c.user, c.hh, bankText("➖", "HAVAS", "1234")+"\n\n"+bankText("➖", "KORZINKA", "1234")+"\n\n"+bankText("➖", "KORZINKA", "5678"))
	if err != nil || len(b.Items) != 3 {
		t.Fatalf("batch: %d items, %v", len(b.Items), err)
	}
	c.expectDraft("batch 1", b.Items[0], "food", "history", 0)
	c.expectDraft("batch 2", b.Items[1], "household", "rule", 0)
	c.expectDraft("batch 3", b.Items[2], "household", "rule", 0)
}

// Rules are the owner's and adults'; a child gets no proposal at all; another
// household's rules and entries are never read.
func TestBankDraftCategoryAccess(t *testing.T) {
	c := categoryFixture(t)
	c.rule("expense", "exact", "korzinka", 0, c.cats["household"], 0)
	c.spend(2, "KORZINKA", "food", 3)
	text := bankText("➖", "KORZINKA", "1234")
	for role, want := range map[string][2]string{
		access.RoleAdult: {"household", "rule"},
		access.RoleProxy: {"food", "history"},
		access.RoleChild: {"", ""},
	} {
		user := newUser(t, c.st)
		c.addMember(user, role)
		c.expectDraft(role, c.draftAs(user, text), want[0], want[1], 0)
	}

	other := categoryFixture(t)
	other.expect("another household", "KORZINKA", "", "", 0)
}
