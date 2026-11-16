package bot

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
)

// noSecretIn fails when a bot text tells what a secret expense was: its
// note, or its real category with any amount but the gifts budget's empty
// line ("Sovgʻalar: 0 / …", which lists the budget, not the expense).
func noSecretIn(t *testing.T, what, text string) {
	t.Helper()
	rest := strings.ReplaceAll(text, "Sovgʻalar: 0 / 100 000 soʻm", "")
	for _, hidden := range []string{"Velosiped", "Sovgʻalar"} {
		if strings.Contains(rest, hidden) {
			t.Fatalf("%s carries %q:\n%s", what, hidden, text)
		}
	}
}

// A secret expense stays sealed in everything the bot sends — the author's
// own /bugun and /oy included — and in the group's budget alerts and
// monthly report and the owners' monthly copy; the category budget does not
// count it, the general one does. After the reveal the bot shows it.
func TestDBSecretExpenseSealedInBot(t *testing.T) {
	ctx := context.Background()
	pf := newPlanDBFx(t, "2026-10-20T07:00:00Z")
	gifts := pf.cats["gifts"]
	until := time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)
	if _, _, err := pf.svc.CreateTransaction(ctx, pf.user, pf.hh, ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 300_000_00, AccountID: pf.cash, CategoryID: gifts,
		Note: "Velosiped Aliga", SecretUntil: &until,
	}); err != nil {
		t.Fatal(err)
	}
	pf.expense("food", 100_000_00, pf.cash, "2026-10-20T06:00:00Z")
	if _, err := pf.plan.CreateBudget(ctx, pf.user, pf.hh, planning.BudgetCreate{CategoryID: &gifts, AmountMinor: ptr(int64(100_000_00))}); err != nil {
		t.Fatal(err)
	}
	if _, err := pf.plan.CreateBudget(ctx, pf.user, pf.hh, planning.BudgetCreate{AmountMinor: ptr(int64(350_000_00))}); err != nil {
		t.Fatal(err)
	}

	// The author's own reports are sealed too: a bot reply may be shown or
	// sent in a group.
	r := pf.send("/bugun")
	noSecretIn(t, "/bugun", r.Text)
	mustContain(t, r.Text, "Sirli xarajat", "300 000 soʻm")
	r = pf.send("/oy")
	noSecretIn(t, "/oy", r.Text)
	mustContain(t, r.Text, "Sirli xarajat")
	r = pf.send("/byudjet") // the gifts budget is listed, without the sealed amount
	mustContain(t, r.Text, "Umumiy limit: 400 000 / 350 000 soʻm", "Sovgʻalar: 0 / 100 000 soʻm")
	if strings.Contains(r.Text, "Velosiped") {
		t.Fatalf("/byudjet carries the note:\n%s", r.Text)
	}

	if r, ok := pf.group(pf.tg, pf.chat, "/ulash"); !ok || !strings.Contains(r.Text, "ulandi") {
		t.Fatalf("link: %+v", r)
	}
	// Budget alerts: the general limit (400 000 of 350 000) alerts, the gifts
	// budget (0 of 100 000 while sealed) does not.
	msgs := pf.run("sendMessage", pf.chat)
	if len(msgs) != 1 {
		t.Fatalf("alerts: %+v", msgs)
	}
	noSecretIn(t, "budget alert", msgs[0].fields["text"])
	mustContain(t, msgs[0].fields["text"], "400 000 soʻm")

	// The October report to the group and the owners' monthly copy.
	pf.now = time.Date(2026, 11, 1, 4, 30, 0, 0, time.UTC)
	msgs = pf.run("sendMessage", pf.chat)
	if len(msgs) != 1 {
		t.Fatalf("report: %+v", msgs)
	}
	noSecretIn(t, "monthly report", msgs[0].fields["text"])
	mustContain(t, msgs[0].fields["text"], "Sirli xarajat — 300 000 soʻm")
	pf.now = time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)
	if _, err := pf.sched.EnqueuePlanning(ctx); err != nil {
		t.Fatal(err)
	}
	pf.drain()
	found := false
	for _, c := range pf.api.take("sendDocument") {
		if c.fields["chat_id"] == id64(pf.tg) {
			found = true
			if strings.Contains(c.file, "Velosiped") {
				t.Fatalf("the monthly copy carries the note: %s", c.file)
			}
		}
	}
	if !found {
		t.Fatal("no monthly copy for the owner")
	}

	// Revealed on 25 November (Tashkent): /oy of October shows it.
	if _, err := ledger.RevealSecrets(ctx, pf.st, time.Date(2026, 11, 24, 19, 1, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	pf.now = time.Date(2026, 10, 30, 7, 0, 0, 0, time.UTC)
	r = pf.send("/oy")
	mustContain(t, r.Text, "Sovgʻalar")
}
