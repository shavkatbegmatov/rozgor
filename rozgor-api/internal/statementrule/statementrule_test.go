package statementrule_test

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/statementrule"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

func TestSaveListDelete(t *testing.T) {
	f := newFx(t)
	r1, created := f.save(toCategory("expense", "exact", "  KORZINKA \t Chilonzor\n ", &f.card, f.food))
	if !created || r1.Kind != "expense" || r1.Match != "exact" || r1.Text != "KORZINKA Chilonzor" ||
		id(r1.AccountID) != f.card || id(r1.CategoryID) != f.food || r1.TransferAccountID != nil ||
		r1.CreatedAt.IsZero() || !r1.UpdatedAt.Equal(r1.CreatedAt) {
		t.Fatalf("category rule: %+v (created %v)", r1, created)
	}
	r2, created, err := f.svc.Save(f.ctx, f.user["adult"], f.hh, toAccount("income", "contains", "Perevod", f.card, f.cash))
	if err != nil || !created || id(r2.AccountID) != f.card || id(r2.TransferAccountID) != f.cash || r2.CategoryID != nil {
		t.Fatalf("transfer rule by the adult: %+v %v", r2, err)
	}
	r3, _ := f.save(toCategory("expense", "contains", "Yandex Go", nil, f.cafe))
	if r3.AccountID != nil {
		t.Fatalf("a rule for any account: %+v", r3)
	}
	if got := f.list(); !reflect.DeepEqual(got, []statementrule.Rule{r1, r2, r3}) {
		t.Fatalf("list: %+v", got)
	}

	if err := f.svc.Delete(f.ctx, f.user["adult"], f.hh, r2.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.list(); !reflect.DeepEqual(got, []statementrule.Rule{r1, r3}) {
		t.Fatalf("list after delete: %+v", got)
	}
	is(t, "delete again", f.svc.Delete(f.ctx, f.user["owner"], f.hh, r2.ID), access.ErrNotFound)
	if n := scalar(t, f.st, "SELECT count(*) FROM statement_rules WHERE household_id = $1", f.otherHH); n != 1 {
		t.Fatalf("the outsider's rules: %d", n)
	}

	if f.audits("statement_rule.create") != 3 || f.audits("statement_rule.delete") != 1 {
		t.Fatalf("audit: %d creates, %d deletes", f.audits("statement_rule.create"), f.audits("statement_rule.delete"))
	}
	// The audit names the rule but keeps the note fragment out.
	n := scalar(t, f.st, `SELECT count(*) FROM audit_log WHERE household_id = $1 AND action LIKE 'statement_rule.%'
		AND (lower(coalesce(before::text, '') || coalesce(after::text, '')) LIKE '%korzinka%'
		  OR lower(coalesce(before::text, '') || coalesce(after::text, '')) LIKE '%perevod%')`, f.hh)
	if n != 0 {
		t.Fatalf("%d audit entries carry a rule's text", n)
	}
}

func TestSaveIsAnUpsert(t *testing.T) {
	f := newFx(t)
	r, created := f.save(toCategory("expense", "exact", "Korzinka Chilonzor", &f.card, f.food))
	if !created {
		t.Fatal("first save: not created")
	}

	// The same key in another letter case and spacing replaces the target.
	again, created := f.save(toCategory("expense", "exact", "  korzinka    CHILONZOR\t", &f.card, f.cafe))
	if created || again.ID != r.ID || again.Text != r.Text || id(again.CategoryID) != f.cafe ||
		!again.CreatedAt.Equal(r.CreatedAt) || !again.UpdatedAt.After(r.UpdatedAt) {
		t.Fatalf("second save: %+v (created %v), first %+v", again, created, r)
	}
	// A repeated request changes nothing but the time stamp.
	same, created := f.save(toCategory("expense", "exact", "KORZINKA CHILONZOR", &f.card, f.cafe))
	if created || same.ID != r.ID || id(same.CategoryID) != f.cafe || same.UpdatedAt.Before(again.UpdatedAt) {
		t.Fatalf("repeated save: %+v (created %v)", same, created)
	}
	// The target may change kind: a transfer instead of a category.
	moved, created := f.save(toAccount("expense", "exact", "korzinka chilonzor", f.card, f.cash))
	if created || moved.ID != r.ID || moved.CategoryID != nil || id(moved.TransferAccountID) != f.cash {
		t.Fatalf("transfer target: %+v (created %v)", moved, created)
	}
	if n := f.rules(); n != 1 {
		t.Fatalf("%d rules after saving one key four times", n)
	}
	if f.audits("statement_rule.create") != 1 || f.audits("statement_rule.update") != 2 {
		t.Fatalf("audit: %d creates, %d updates", f.audits("statement_rule.create"), f.audits("statement_rule.update"))
	}

	// Another scope, kind or match is another rule — also the outsider's
	// "Korzinka" with any account does not count here.
	seen := map[int64]bool{r.ID: true}
	for _, in := range []statementrule.Input{
		toCategory("expense", "exact", "Korzinka Chilonzor", nil, f.food),
		toCategory("expense", "exact", "Korzinka Chilonzor", &f.cash, f.food),
		toCategory("income", "exact", "Korzinka Chilonzor", &f.card, f.salary),
		toCategory("expense", "contains", "Korzinka Chilonzor", &f.card, f.food),
		toCategory("expense", "exact", "Korzinka", nil, f.food),
	} {
		got, created := f.save(in)
		if !created || seen[got.ID] {
			t.Fatalf("%+v: %+v (created %v)", in, got, created)
		}
		seen[got.ID] = true
	}
	if n := f.rules(); n != 6 {
		t.Fatalf("%d rules, want 6", n)
	}
}

func TestConcurrentSavesMakeOneRule(t *testing.T) {
	f := newFx(t)
	const n = 8
	var wg sync.WaitGroup
	rules := make([]statementrule.Rule, n)
	made := make([]bool, n)
	errs := make([]error, n)
	for i := range n {
		user := f.user["owner"]
		if i%2 == 1 {
			user = f.user["adult"]
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			rules[i], made[i], errs[i] = f.svc.Save(f.ctx, user, f.hh, toCategory("expense", "contains", "Click*Payme", nil, f.food))
		}()
	}
	wg.Wait()
	created := 0
	for i := range n {
		if errs[i] != nil {
			t.Fatalf("save %d: %v", i, errs[i])
		}
		if rules[i].ID != rules[0].ID {
			t.Fatalf("save %d returned rule %d, save 0 rule %d", i, rules[i].ID, rules[0].ID)
		}
		if made[i] {
			created++
		}
	}
	if created != 1 || f.rules() != 1 {
		t.Fatalf("%d saves created a rule, %d rows", created, f.rules())
	}
}

func TestSaveValidation(t *testing.T) {
	f := newFx(t)
	base := func(mod func(in *statementrule.Input)) statementrule.Input {
		in := toCategory("expense", "exact", "Korzinka", &f.card, f.food)
		mod(&in)
		return in
	}
	transfer := func(mod func(in *statementrule.Input)) statementrule.Input {
		in := toAccount("expense", "exact", "Perevod", f.card, f.cash)
		mod(&in)
		return in
	}
	cases := []struct {
		name          string
		in            statementrule.Input
		field, reason string
	}{
		{"no kind", base(func(in *statementrule.Input) { in.Kind = nil }), "kind", "required"},
		{"empty kind", base(func(in *statementrule.Input) { in.Kind = ptr("") }), "kind", "invalid"},
		{"transfer kind", base(func(in *statementrule.Input) { in.Kind = ptr("transfer") }), "kind", "invalid"},
		{"no match", base(func(in *statementrule.Input) { in.Match = nil }), "match", "required"},
		{"unknown match", base(func(in *statementrule.Input) { in.Match = ptr("prefix") }), "match", "invalid"},
		{"upper-case match", base(func(in *statementrule.Input) { in.Match = ptr("EXACT") }), "match", "invalid"},
		{"no text", base(func(in *statementrule.Input) { in.Text = nil }), "text", "required"},
		{"blank text", base(func(in *statementrule.Input) { in.Text = ptr(" \t\n  ") }), "text", "required"},
		{"long text", base(func(in *statementrule.Input) { in.Text = ptr(strings.Repeat("ў", 201)) }), "text", "too_long"},
		{"long after spaces", base(func(in *statementrule.Input) { in.Text = ptr(strings.Repeat("ab ", 67) + "a") }), "text", "too_long"},
		{"nul", base(func(in *statementrule.Input) { in.Text = ptr("Korzinka\x00") }), "text", "invalid"},
		{"bell", base(func(in *statementrule.Input) { in.Text = ptr("Kor\azinka") }), "text", "invalid"},
		{"c1 control", base(func(in *statementrule.Input) { in.Text = ptr("Kor\u009bzinka") }), "text", "invalid"},
		{"short contains", base(func(in *statementrule.Input) { in.Match = ptr("contains"); in.Text = ptr("ab") }), "text", "too_short"},
		{"short after spaces", base(func(in *statementrule.Input) { in.Match = ptr("contains"); in.Text = ptr("  a   ") }), "text", "too_short"},
		{"no target", base(func(in *statementrule.Input) { in.CategoryID = nil }), "categoryId", "required"},
		{"both targets", base(func(in *statementrule.Input) { in.TransferAccountID = &f.cash }), "transferAccountId", "not_allowed"},
		{"foreign category", base(func(in *statementrule.Input) { in.CategoryID = &f.otherCat }), "categoryId", "not_found"},
		{"unknown category", base(func(in *statementrule.Input) { in.CategoryID = ptr(int64(0)) }), "categoryId", "not_found"},
		{"income category", base(func(in *statementrule.Input) { in.CategoryID = &f.salary }), "categoryId", "invalid"},
		{"expense category of income", base(func(in *statementrule.Input) { in.Kind = ptr("income") }), "categoryId", "invalid"},
		{"secret category", base(func(in *statementrule.Input) { in.CategoryID = &f.secret }), "categoryId", "invalid"},
		{"foreign account", base(func(in *statementrule.Input) { in.AccountID = &f.otherCash }), "accountId", "not_found"},
		{"unknown account", base(func(in *statementrule.Input) { in.AccountID = ptr(int64(-1)) }), "accountId", "not_found"},
		{"transfer without account", transfer(func(in *statementrule.Input) { in.AccountID = nil }), "accountId", "required"},
		{"foreign transfer account", transfer(func(in *statementrule.Input) { in.TransferAccountID = &f.otherCash }), "transferAccountId", "not_found"},
		{"unknown transfer account", transfer(func(in *statementrule.Input) { in.TransferAccountID = ptr(int64(1 << 40)) }), "transferAccountId", "not_found"},
		{"transfer to itself", transfer(func(in *statementrule.Input) { in.TransferAccountID = &f.card }), "transferAccountId", "invalid"},
	}
	for _, c := range cases {
		_, _, err := f.svc.Save(f.ctx, f.user["owner"], f.hh, c.in)
		field(t, c.name, err, c.field, c.reason)
	}

	// All field reasons come together.
	_, _, err := f.svc.Save(f.ctx, f.user["owner"], f.hh, statementrule.Input{AccountID: &f.otherCash})
	var ve *access.ValidationError
	if !errors.As(err, &ve) || !reflect.DeepEqual(ve.Fields, map[string]string{
		"kind": "required", "match": "required", "text": "required", "categoryId": "required", "accountId": "not_found"}) {
		t.Fatalf("every reason: %v", err)
	}
	if n := f.rules(); n != 0 {
		t.Fatalf("%d rules written by failed saves", n)
	}

	// The edges that pass: 200 characters of any script, 3 for contains,
	// tabs and line breaks as spaces, a letter whose lower case differs.
	for _, in := range []statementrule.Input{
		toCategory("expense", "exact", strings.Repeat("ў", 200), nil, f.food),
		toCategory("expense", "exact", strings.Repeat("İ", 200), nil, f.food),
		toCategory("expense", "contains", "a b", nil, f.food),
		toCategory("expense", "exact", "ab", nil, f.food),
		toCategory("expense", "exact", "Click\tto\r\npay", nil, f.food),
	} {
		if _, created, err := f.svc.Save(f.ctx, f.user["owner"], f.hh, in); err != nil || !created {
			t.Fatalf("%q: %v (created %v)", *in.Text, err, created)
		}
	}
	if got := f.list()[4].Text; got != "Click to pay" {
		t.Fatalf("stored text %q", got)
	}
}

func TestSaveArchivedAndCurrency(t *testing.T) {
	f := newFx(t)
	old := f.category("expense", "T-eski")
	kept, _ := f.save(toCategory("expense", "exact", "Eski", nil, old))
	f.archiveCategory(old)
	oldCard := f.account(cardIn("Eski karta", "UZS"))
	f.archiveAccount(oldCard)
	oldUSD := f.account(cardIn("Eski dollar", "USD"))
	f.archiveAccount(oldUSD)

	_, _, err := f.svc.Save(f.ctx, f.user["owner"], f.hh, toCategory("expense", "exact", "Yangi", nil, old))
	archived(t, "archived category", err, "categoryId")
	_, _, err = f.svc.Save(f.ctx, f.user["owner"], f.hh, toCategory("expense", "exact", "Yangi", &oldCard, f.food))
	archived(t, "archived scope", err, "accountId")
	_, _, err = f.svc.Save(f.ctx, f.user["owner"], f.hh, toAccount("expense", "exact", "Yangi", oldCard, f.cash))
	archived(t, "archived transfer source", err, "accountId")
	_, _, err = f.svc.Save(f.ctx, f.user["owner"], f.hh, toAccount("expense", "exact", "Yangi", f.card, oldCard))
	archived(t, "archived transfer account", err, "transferAccountId")
	_, _, err = f.svc.Save(f.ctx, f.user["owner"], f.hh, toCategory("expense", "exact", "Yangi", &oldCard, old))
	archived(t, "category before account", err, "categoryId")
	_, _, err = f.svc.Save(f.ctx, f.user["owner"], f.hh, toAccount("expense", "exact", "Yangi", f.card, f.usd))
	is(t, "transfer between currencies", err, access.ErrCurrencyMismatch)
	_, _, err = f.svc.Save(f.ctx, f.user["owner"], f.hh, toAccount("income", "exact", "Yangi", f.usd, f.cash))
	is(t, "income transfer between currencies", err, access.ErrCurrencyMismatch)
	// Archived comes before the currency, field reasons before both.
	_, _, err = f.svc.Save(f.ctx, f.user["owner"], f.hh, toAccount("expense", "exact", "Yangi", f.card, oldUSD))
	archived(t, "archived and another currency", err, "transferAccountId")
	_, _, err = f.svc.Save(f.ctx, f.user["owner"], f.hh, statementrule.Input{Kind: ptr("expense"), Match: ptr("exact"), CategoryID: &old})
	field(t, "archived without text", err, "text", "required")
	_, _, err = f.svc.Save(f.ctx, f.user["owner"], f.hh, toAccount("expense", "exact", "Yangi", oldCard, f.otherCash))
	field(t, "archived and foreign", err, "transferAccountId", "not_found")
	if n := f.rules(); n != 1 {
		t.Fatalf("%d rules", n)
	}
	// A rule whose category was archived later is still listed.
	if got := f.list(); len(got) != 1 || got[0].ID != kept.ID || id(got[0].CategoryID) != old {
		t.Fatalf("list: %+v", got)
	}
}

func TestUpdate(t *testing.T) {
	f := newFx(t)
	cat, _ := f.save(toCategory("expense", "exact", "Korzinka", &f.card, f.food))
	xfer, _ := f.save(toAccount("expense", "exact", "Perevod Humo", f.card, f.cash))

	got := f.update(cat.ID, statementrule.Patch{Text: ptr("  Korzinka   Yunusobod ")})
	if got.Text != "Korzinka Yunusobod" || id(got.CategoryID) != f.food || id(got.AccountID) != f.card ||
		got.Kind != "expense" || !got.UpdatedAt.After(cat.UpdatedAt) {
		t.Fatalf("text: %+v", got)
	}
	// Nothing to change: nothing written.
	same := f.update(cat.ID, statementrule.Patch{Text: ptr("Korzinka Yunusobod"), CategoryID: opt(f.food)})
	if !reflect.DeepEqual(same, got) || f.audits("statement_rule.update") != 1 {
		t.Fatalf("no-op: %+v, %d updates", same, f.audits("statement_rule.update"))
	}
	// Its own key in another case is not a collision.
	if got = f.update(cat.ID, statementrule.Patch{Text: ptr("KORZINKA YUNUSOBOD")}); got.Text != "KORZINKA YUNUSOBOD" {
		t.Fatalf("case: %+v", got)
	}

	// A number in one target clears the other.
	if got = f.update(xfer.ID, statementrule.Patch{CategoryID: opt(f.cafe)}); id(got.CategoryID) != f.cafe || got.TransferAccountID != nil {
		t.Fatalf("to a category: %+v", got)
	}
	if got = f.update(xfer.ID, statementrule.Patch{TransferAccountID: opt(f.cash), CategoryID: null[int64]()}); got.CategoryID != nil || id(got.TransferAccountID) != f.cash {
		t.Fatalf("back to a transfer: %+v", got)
	}
	_, err := f.svc.Update(f.ctx, f.user["owner"], f.hh, xfer.ID, statementrule.Patch{CategoryID: opt(f.cafe), TransferAccountID: opt(f.cash)})
	field(t, "both targets", err, "transferAccountId", "not_allowed")
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, cat.ID, statementrule.Patch{CategoryID: null[int64]()})
	field(t, "no target", err, "categoryId", "required")
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, xfer.ID, statementrule.Patch{TransferAccountID: null[int64]()})
	field(t, "no transfer target", err, "categoryId", "required")
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, cat.ID, statementrule.Patch{CategoryID: opt(f.salary)})
	field(t, "category of the other kind", err, "categoryId", "invalid")
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, cat.ID, statementrule.Patch{CategoryID: opt(f.otherCat)})
	field(t, "foreign category", err, "categoryId", "not_found")
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, xfer.ID, statementrule.Patch{TransferAccountID: opt(f.usd)})
	is(t, "transfer between currencies", err, access.ErrCurrencyMismatch)

	// accountId null widens a category rule; a transfer rule needs its account.
	if got = f.update(cat.ID, statementrule.Patch{AccountID: null[int64]()}); got.AccountID != nil {
		t.Fatalf("any account: %+v", got)
	}
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, xfer.ID, statementrule.Patch{AccountID: null[int64]()})
	field(t, "transfer for any account", err, "accountId", "required")
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, cat.ID, statementrule.Patch{TransferAccountID: opt(f.cash)})
	field(t, "transfer from any account", err, "accountId", "required")

	short, _ := f.save(toCategory("expense", "exact", "ab", nil, f.food))
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, short.ID, statementrule.Patch{Match: ptr("contains")})
	field(t, "contains on a short text", err, "text", "too_short")
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, short.ID, statementrule.Patch{Match: ptr("prefix")})
	field(t, "unknown match", err, "match", "invalid")
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, short.ID, statementrule.Patch{Text: ptr("  ")})
	field(t, "blank text", err, "text", "required")
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, short.ID, statementrule.Patch{Text: ptr("a\x1bb")})
	field(t, "control character", err, "text", "invalid")

	is(t, "unknown rule", errOf(f.svc.Update(f.ctx, f.user["owner"], f.hh, 1<<40, statementrule.Patch{Text: ptr("x")})), access.ErrNotFound)
	is(t, "the outsider's rule", errOf(f.svc.Update(f.ctx, f.user["owner"], f.hh, f.otherRule, statementrule.Patch{Text: ptr("x")})), access.ErrNotFound)
	if f.audits("statement_rule.update") != 5 {
		t.Fatalf("%d update audits", f.audits("statement_rule.update"))
	}
}

func TestUpdateCollision(t *testing.T) {
	f := newFx(t)
	a, _ := f.save(toCategory("expense", "exact", "Korzinka", &f.card, f.food))
	b, _ := f.save(toCategory("expense", "exact", "Makro", &f.card, f.food))
	c, _ := f.save(toCategory("expense", "exact", "Makro", nil, f.cafe))
	before := f.list()

	var re *access.RuleExistsError
	_, err := f.svc.Update(f.ctx, f.user["owner"], f.hh, b.ID, statementrule.Patch{Text: ptr(" KORZINKA "), CategoryID: opt(f.cafe)})
	if !errors.As(err, &re) || re.RuleID != a.ID {
		t.Fatalf("text collision: %v", err)
	}
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, c.ID, statementrule.Patch{AccountID: opt(f.card)})
	if !errors.As(err, &re) || re.RuleID != b.ID {
		t.Fatalf("scope collision: %v", err)
	}
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, b.ID, statementrule.Patch{AccountID: null[int64]()})
	if !errors.As(err, &re) || re.RuleID != c.ID {
		t.Fatalf("widening collision: %v", err)
	}
	if after := f.list(); !reflect.DeepEqual(after, before) {
		t.Fatalf("a refused edit changed the rules: %+v", after)
	}
	// Another match is another key.
	if got := f.update(b.ID, statementrule.Patch{Text: ptr("Korzinka"), Match: ptr("contains")}); got.Text != "Korzinka" || got.Match != "contains" {
		t.Fatalf("other match: %+v", got)
	}
}

func TestUpdateArchivedTarget(t *testing.T) {
	f := newFx(t)
	old := f.category("expense", "T-eski")
	r, _ := f.save(toCategory("expense", "exact", "Eski", &f.card, old))
	f.archiveCategory(old)
	_, err := f.svc.Update(f.ctx, f.user["owner"], f.hh, r.ID, statementrule.Patch{Text: ptr("Yangi")})
	archived(t, "text only", err, "categoryId")
	got := f.update(r.ID, statementrule.Patch{Text: ptr("Yangi"), CategoryID: opt(f.food)})
	if got.Text != "Yangi" || id(got.CategoryID) != f.food {
		t.Fatalf("new target: %+v", got)
	}

	f.archiveAccount(f.card)
	_, err = f.svc.Update(f.ctx, f.user["owner"], f.hh, r.ID, statementrule.Patch{Match: ptr("contains")})
	archived(t, "archived scope", err, "accountId")
	if got = f.update(r.ID, statementrule.Patch{Match: ptr("contains"), AccountID: null[int64]()}); got.AccountID != nil || got.Match != "contains" {
		t.Fatalf("widened: %+v", got)
	}
}

func TestLimit(t *testing.T) {
	f := newFx(t)
	exec(t, f.st, `INSERT INTO statement_rules (household_id, kind, match, text, text_key, category_id, created_by)
		SELECT $1, 'expense', 'exact', 'Qoida ' || g, 'qoida ' || g, $2, $3 FROM generate_series(1, 499) g`,
		f.hh, f.food, f.member["owner"])
	last, created := f.save(toCategory("expense", "exact", "Oxirgi", nil, f.food))
	if !created {
		t.Fatal("the 500th rule was not created")
	}
	_, _, err := f.svc.Save(f.ctx, f.user["owner"], f.hh, toCategory("expense", "exact", "Ortiqcha", nil, f.food))
	var le *access.LimitError
	if !errors.As(err, &le) || le.Kind != "statement_rules" || le.Max != 500 {
		t.Fatalf("the 501st rule: %v", err)
	}
	// Replacing a target and editing do not count.
	if r, created := f.save(toCategory("expense", "exact", "QOIDA 7", nil, f.cafe)); created || id(r.CategoryID) != f.cafe {
		t.Fatalf("replace at the limit: %+v (created %v)", r, created)
	}
	f.update(last.ID, statementrule.Patch{Text: ptr("Oxirgisi")})
	if err := f.svc.Delete(f.ctx, f.user["owner"], f.hh, last.ID); err != nil {
		t.Fatal(err)
	}
	if _, created := f.save(toCategory("expense", "exact", "Ortiqcha", nil, f.food)); !created {
		t.Fatal("a rule after a delete was not created")
	}
	if n := f.rules(); n != 500 {
		t.Fatalf("%d rules", n)
	}
}

func TestRoles(t *testing.T) {
	f := newFx(t)
	r, _ := f.save(toCategory("expense", "exact", "Korzinka", nil, f.food))

	// The adult does everything the owner does.
	if got, err := f.svc.List(f.ctx, f.user["adult"], f.hh); err != nil || len(got) != 1 {
		t.Fatalf("adult list: %v %v", got, err)
	}
	if _, err := f.svc.Update(f.ctx, f.user["adult"], f.hh, r.ID, statementrule.Patch{CategoryID: opt(f.cafe)}); err != nil {
		t.Fatalf("adult update: %v", err)
	}

	in := toCategory("expense", "exact", "Makro", nil, f.food)
	for _, role := range []string{"proxy", "viewer", "child"} {
		u := f.user[role]
		is(t, role+" list", errOf(f.svc.List(f.ctx, u, f.hh)), access.ErrForbidden)
		_, _, err := f.svc.Save(f.ctx, u, f.hh, in)
		is(t, role+" save", err, access.ErrForbidden)
		is(t, role+" update", errOf(f.svc.Update(f.ctx, u, f.hh, r.ID, statementrule.Patch{Text: ptr("x")})), access.ErrForbidden)
		is(t, role+" delete", f.svc.Delete(f.ctx, u, f.hh, r.ID), access.ErrForbidden)
	}
	// Another household's member: the household does not exist for them.
	u := f.otherUser
	is(t, "outsider list", errOf(f.svc.List(f.ctx, u, f.hh)), access.ErrNotFound)
	_, _, err := f.svc.Save(f.ctx, u, f.hh, in)
	is(t, "outsider save", err, access.ErrNotFound)
	is(t, "outsider update", errOf(f.svc.Update(f.ctx, u, f.hh, r.ID, statementrule.Patch{Text: ptr("x")})), access.ErrNotFound)
	is(t, "outsider delete", f.svc.Delete(f.ctx, u, f.hh, r.ID), access.ErrNotFound)
	// Its own household's path does not reach this household's rule either.
	is(t, "outsider update via own household", errOf(f.svc.Update(f.ctx, u, f.otherHH, r.ID, statementrule.Patch{Text: ptr("x")})), access.ErrNotFound)
	is(t, "outsider delete via own household", f.svc.Delete(f.ctx, u, f.otherHH, r.ID), access.ErrNotFound)
	if got := f.list(); len(got) != 1 || got[0].Text != "Korzinka" || id(got[0].CategoryID) != f.cafe {
		t.Fatalf("after refused calls: %+v", got)
	}

	if err := f.svc.Delete(f.ctx, f.user["adult"], f.hh, r.ID); err != nil {
		t.Fatalf("adult delete: %v", err)
	}
}

// TestRowLevelSecurity reaches the table directly under the app role: only
// owners and adults of the household see and write its rules.
func TestRowLevelSecurity(t *testing.T) {
	f := newFx(t)
	r, _ := f.save(toCategory("expense", "exact", "Korzinka", nil, f.food))
	as := func(role string, fn func(tx *store.Tx) error) error {
		u := f.otherUser
		if role != "outsider" {
			u = f.user[role]
		}
		return f.st.WithUser(f.ctx, u, fn)
	}
	count := func(role string) int64 {
		t.Helper()
		var n int64
		if err := as(role, func(tx *store.Tx) error {
			return tx.Raw.QueryRow(f.ctx, "SELECT count(*) FROM statement_rules").Scan(&n)
		}); err != nil {
			t.Fatalf("%s: %v", role, err)
		}
		return n
	}
	for role, want := range map[string]int64{"owner": 1, "adult": 1, "proxy": 0, "viewer": 0, "child": 0, "outsider": 1} {
		if n := count(role); n != want {
			t.Fatalf("%s sees %d rules, want %d", role, n, want)
		}
	}
	// The outsider's one is its own.
	var seen int64
	if err := as("outsider", func(tx *store.Tx) error {
		return tx.Raw.QueryRow(f.ctx, "SELECT id FROM statement_rules").Scan(&seen)
	}); err != nil || seen != f.otherRule {
		t.Fatalf("outsider sees rule %d: %v", seen, err)
	}

	insert := `INSERT INTO statement_rules (household_id, kind, match, text, text_key, category_id, created_by)
		VALUES ($1, 'expense', 'exact', 'Makro', 'makro', $2, $3)`
	for _, role := range []string{"proxy", "viewer", "child"} {
		err := as(role, func(tx *store.Tx) error {
			_, err := tx.Raw.Exec(f.ctx, insert, f.hh, f.food, f.member[role])
			return err
		})
		if pgCode(err) != "42501" {
			t.Fatalf("%s inserts: %v", role, err)
		}
	}
	// An adult writes only in its own name, the outsider not at all.
	err := as("adult", func(tx *store.Tx) error {
		_, err := tx.Raw.Exec(f.ctx, insert, f.hh, f.food, f.member["owner"])
		return err
	})
	if pgCode(err) != "42501" {
		t.Fatalf("adult inserts as the owner: %v", err)
	}
	err = as("outsider", func(tx *store.Tx) error {
		_, err := tx.Raw.Exec(f.ctx, insert, f.hh, f.food, f.member["owner"])
		return err
	})
	if pgCode(err) != "42501" {
		t.Fatalf("outsider inserts: %v", err)
	}
	for _, role := range []string{"proxy", "viewer", "child", "outsider"} {
		var touched int64
		err := as(role, func(tx *store.Tx) error {
			u, err := tx.Raw.Exec(f.ctx, "UPDATE statement_rules SET text = 'x', text_key = 'x' WHERE id = $1", r.ID)
			if err != nil {
				return err
			}
			d, err := tx.Raw.Exec(f.ctx, "DELETE FROM statement_rules WHERE id = $1", r.ID)
			touched = u.RowsAffected() + d.RowsAffected()
			return err
		})
		if err != nil || touched != 0 {
			t.Fatalf("%s changed %d rows: %v", role, touched, err)
		}
	}
	// The kind, household and author never change, not even for the owner.
	for _, set := range []string{"kind = 'income'", "household_id = household_id", "created_by = created_by", "created_at = now()"} {
		err := as("owner", func(tx *store.Tx) error {
			_, err := tx.Raw.Exec(f.ctx, "UPDATE statement_rules SET "+set+" WHERE id = $1", r.ID)
			return err
		})
		if pgCode(err) != "42501" {
			t.Fatalf("owner sets %s: %v", set, err)
		}
	}
	if got := f.list(); len(got) != 1 || got[0].Text != "Korzinka" || got[0].Kind != "expense" {
		t.Fatalf("after refused writes: %+v", got)
	}
}

// TestCascade: a rule goes with the account or category it names (the app
// never deletes them; the table owner may).
func TestCascade(t *testing.T) {
	f := newFx(t)
	scope := f.account(cardIn("Kaskad", "UZS"))
	partner := f.account(cardIn("Sherik", "UZS"))
	cat := f.category("expense", "T-kaskad")
	f.save(toCategory("expense", "exact", "Bir", &scope, f.food))
	f.save(toCategory("expense", "exact", "Ikki", &f.card, cat))
	f.save(toAccount("income", "exact", "Uch", f.card, partner))
	kept, _ := f.save(toCategory("expense", "exact", "Tort", nil, f.food))
	exec(t, f.st, "DELETE FROM accounts WHERE id = $1", scope)
	exec(t, f.st, "DELETE FROM categories WHERE id = $1", cat)
	exec(t, f.st, "DELETE FROM accounts WHERE id = $1", partner)
	if got := f.list(); len(got) != 1 || got[0].ID != kept.ID {
		t.Fatalf("after deletes: %+v", got)
	}
}

// TestTableGuards: the table refuses what the service never writes.
func TestTableGuards(t *testing.T) {
	f := newFx(t)
	f.save(toCategory("expense", "exact", "Korzinka", nil, f.food))
	insert := func(account, category, transfer *int64, kind, match, text, key string) error {
		_, err := f.st.Pool.Exec(f.ctx, `INSERT INTO statement_rules
			(household_id, account_id, kind, match, text, text_key, category_id, transfer_account_id, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
			f.hh, account, kind, match, text, key, category, transfer, f.member["owner"])
		return err
	}
	cases := []struct {
		name string
		err  error
		code string
	}{
		{"same key, any account", insert(nil, &f.cafe, nil, "expense", "exact", "KORZINKA", "korzinka"), "23505"},
		{"no target", insert(nil, nil, nil, "expense", "exact", "A", "a"), "23514"},
		{"two targets", insert(&f.card, &f.food, &f.cash, "expense", "exact", "A", "a"), "23514"},
		{"transfer for any account", insert(nil, nil, &f.cash, "expense", "exact", "A", "a"), "23514"},
		{"transfer to itself", insert(&f.card, nil, &f.card, "expense", "exact", "A", "a"), "23514"},
		{"short contains", insert(nil, &f.food, nil, "expense", "contains", "ab", "ab"), "23514"},
		{"key of another length", insert(nil, &f.food, nil, "expense", "exact", "Abc", "ab"), "23514"},
		{"empty text", insert(nil, &f.food, nil, "expense", "exact", "", ""), "23514"},
		{"long text", insert(nil, &f.food, nil, "expense", "exact", strings.Repeat("a", 201), strings.Repeat("a", 201)), "23514"},
		{"transfer kind", insert(nil, &f.food, nil, "transfer", "exact", "A", "a"), "23514"},
		{"foreign category", insert(nil, &f.otherCat, nil, "expense", "exact", "A", "a"), "23503"},
		{"foreign account", insert(&f.otherCash, &f.food, nil, "expense", "exact", "A", "a"), "23503"},
	}
	for _, c := range cases {
		if got := pgCode(c.err); got != c.code {
			t.Fatalf("%s: %v, want SQLSTATE %s", c.name, c.err, c.code)
		}
	}
}

func errOf[T any](_ T, err error) error { return err }
