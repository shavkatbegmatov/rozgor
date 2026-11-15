package utility_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

func (f *fx) rule(in utility.RuleInput) utility.RecurringRule {
	f.t.Helper()
	if in.Title == nil {
		in.Title = ptr("Ijara")
	}
	if in.Kind == nil {
		in.Kind = ptr("expense")
	}
	if in.CategoryID == nil {
		in.CategoryID = &f.food
	}
	if in.Frequency == nil {
		in.Frequency, in.DayOfMonth = ptr("monthly"), opt[int32](28)
	}
	r, err := f.svc.CreateRule(f.ctx, f.user["owner"], f.hh, in)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func (f *fx) payRule(user, rule int64, kind string, amount int64, due *time.Time) (ledger.Transaction, bool, error) {
	cat := f.food
	if kind == ledger.TypeIncome {
		cat = f.sal
	}
	return f.led.CreateTransaction(f.ctx, user, f.hh, ledger.NewTransaction{
		Type: kind, AmountMinor: amount, AccountID: f.cash, CategoryID: cat, RecurringRuleID: rule, RecurringDueOn: due,
	})
}

func TestRuleNextDueOn(t *testing.T) {
	f := newFx(t) // today: Sunday 2026-11-15 in Tashkent
	for _, c := range []struct {
		name string
		in   utility.RuleInput
		want string
	}{
		{"weekly Monday", utility.RuleInput{Frequency: ptr("weekly"), Weekday: opt[int32](1)}, "2026-11-16"},
		{"weekly Sunday is today", utility.RuleInput{Frequency: ptr("weekly"), Weekday: opt[int32](7)}, "2026-11-15"},
		{"monthly 28", utility.RuleInput{Frequency: ptr("monthly"), DayOfMonth: opt[int32](28)}, "2026-11-28"},
		{"monthly 15 is today", utility.RuleInput{Frequency: ptr("monthly"), DayOfMonth: opt[int32](15)}, "2026-11-15"},
		{"monthly 1", utility.RuleInput{Frequency: ptr("monthly"), DayOfMonth: opt[int32](1)}, "2026-12-01"},
		{"yearly September", utility.RuleInput{Frequency: ptr("yearly"), Month: opt[int32](9), DayOfMonth: opt[int32](1)}, "2027-09-01"},
		{"yearly December", utility.RuleInput{Frequency: ptr("yearly"), Month: opt[int32](12), DayOfMonth: opt[int32](25)}, "2026-12-25"},
		{"given", utility.RuleInput{Frequency: ptr("monthly"), DayOfMonth: opt[int32](5), NextDueOn: date("2026-10-05")}, "2026-10-05"},
	} {
		r := f.rule(c.in)
		if r.NextDueOn != c.want {
			t.Errorf("%s: %s, want %s", c.name, r.NextDueOn, c.want)
		}
	}
	own := f.user["owner"]
	_, err := f.svc.CreateRule(f.ctx, own, f.hh, utility.RuleInput{Title: ptr("X"), Kind: ptr("expense"), CategoryID: &f.food,
		Frequency: ptr("monthly"), DayOfMonth: opt[int32](5), NextDueOn: date("2026-12-06")})
	field(t, "off schedule", err, "nextDueOn", utility.ReasonNotOnSchedule)
	_, err = f.svc.CreateRule(f.ctx, own, f.hh, utility.RuleInput{Title: ptr("X"), Kind: ptr("expense"), CategoryID: &f.food, Frequency: ptr("monthly")})
	field(t, "no day", err, "dayOfMonth", "required")
	_, err = f.svc.CreateRule(f.ctx, own, f.hh, utility.RuleInput{Title: ptr("X"), Kind: ptr("expense"), CategoryID: &f.food,
		Frequency: ptr("weekly"), Weekday: opt[int32](1), DayOfMonth: opt[int32](3)})
	field(t, "day on a weekly rule", err, "dayOfMonth", access.ReasonNotAllowed)
	_, err = f.svc.CreateRule(f.ctx, own, f.hh, utility.RuleInput{Title: ptr("X"), Kind: ptr("expense"), CategoryID: &f.food,
		Frequency: ptr("monthly"), DayOfMonth: opt[int32](29)})
	field(t, "day 29", err, "dayOfMonth", access.ReasonOutOfRange)
	_, err = f.svc.CreateRule(f.ctx, own, f.hh, utility.RuleInput{Title: ptr("X"), Kind: ptr("income"), CategoryID: &f.food,
		Frequency: ptr("monthly"), DayOfMonth: opt[int32](1)})
	field(t, "income with an expense category", err, "categoryId", utility.ReasonKindMismatch)
	_, err = f.svc.CreateRule(f.ctx, own, f.hh, utility.RuleInput{Title: ptr("X"), Kind: ptr("expense"), CategoryID: &f.food,
		Frequency: ptr("monthly"), DayOfMonth: opt[int32](1), RemindDaysBefore: ptr[int32](8)})
	field(t, "remind 8 days", err, "remindDaysBefore", access.ReasonOutOfRange)
	is(t, "adult creates", func() error {
		_, err := f.svc.CreateRule(f.ctx, f.user["adult"], f.hh, utility.RuleInput{Title: ptr("X"), Kind: ptr("expense"), CategoryID: &f.food,
			Frequency: ptr("monthly"), DayOfMonth: opt[int32](1)})
		return err
	}(), nil)
	is(t, "proxy creates", func() error {
		_, err := f.svc.CreateRule(f.ctx, f.user["proxy"], f.hh, utility.RuleInput{Title: ptr("X"), Kind: ptr("expense"), CategoryID: &f.food,
			Frequency: ptr("monthly"), DayOfMonth: opt[int32](1)})
		return err
	}(), access.ErrForbidden)
}

func TestRulePaymentAdvancesOnce(t *testing.T) {
	f := newFx(t)
	fixed := f.rule(utility.RuleInput{AmountMinor: opt[int64](3_000_000), AccountID: opt(f.cash), MemberID: ptr(f.member["adult"])})
	if fixed.AmountMinor == nil || *fixed.AmountMinor != 3_000_000 || fixed.Currency != "UZS" || *fixed.AccountID != f.cash ||
		fixed.MemberID != f.member["adult"] || fixed.RemindDaysBefore != 1 || fixed.LastPaidAt != nil || fixed.NextDueOn != "2026-11-28" {
		t.Fatalf("fixed rule: %+v", fixed)
	}
	// The proxy pays: the payment is for 28 November and the rule moves to 28 December.
	tx, created, err := f.payRule(f.user["proxy"], fixed.ID, ledger.TypeExpense, 3_000_000, nil)
	if err != nil || !created || tx.RecurringRuleID == nil || *tx.RecurringRuleID != fixed.ID || tx.RecurringDueOn.Format(time.DateOnly) != "2026-11-28" {
		t.Fatalf("pay: %+v %v %v", tx, created, err)
	}
	r, _ := f.svc.GetRule(f.ctx, f.user["viewer"], f.hh, fixed.ID)
	if r.NextDueOn != "2026-12-28" || r.LastPaidAt == nil || !r.LastPaidAt.Equal(tx.OccurredAt) {
		t.Fatalf("after paying: %+v", r)
	}
	// The bot's second tap names the paid date: the first payment comes back.
	nov28 := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	again, created, err := f.payRule(f.user["owner"], fixed.ID, ledger.TypeExpense, 3_000_000, &nov28)
	if err != nil || created || again.ID != tx.ID {
		t.Fatalf("second tap: %+v %v %v", again, created, err)
	}
	if r, _ = f.svc.GetRule(f.ctx, f.user["owner"], f.hh, fixed.ID); r.NextDueOn != "2026-12-28" {
		t.Fatalf("moved twice: %s", r.NextDueOn)
	}
	// A rule moved back to a paid date by an edit: paying returns that payment and moves on.
	if _, err := f.svc.UpdateRule(f.ctx, f.user["owner"], f.hh, fixed.ID, utility.RuleInput{NextDueOn: date("2026-11-28")}); err != nil {
		t.Fatal(err)
	}
	again, created, err = f.payRule(f.user["adult"], fixed.ID, ledger.TypeExpense, 3_000_000, nil)
	if err != nil || created || again.ID != tx.ID {
		t.Fatalf("paid date again: %+v %v %v", again, created, err)
	}
	if r, _ = f.svc.GetRule(f.ctx, f.user["owner"], f.hh, fixed.ID); r.NextDueOn != "2026-12-28" {
		t.Fatalf("not moved on: %s", r.NextDueOn)
	}
	// A date that was skipped (no payment for it): conflict for the bot.
	skipped := time.Date(2026, 10, 28, 0, 0, 0, 0, time.UTC)
	_, _, err = f.payRule(f.user["owner"], fixed.ID, ledger.TypeExpense, 3_000_000, &skipped)
	is(t, "a date without payment", err, access.ErrConflict)
	// The next payment is for December.
	dec, created, err := f.payRule(f.user["owner"], fixed.ID, ledger.TypeExpense, 2_900_000, nil)
	if err != nil || !created || dec.RecurringDueOn.Format(time.DateOnly) != "2026-12-28" || dec.AmountMinor != 2_900_000 {
		t.Fatalf("December: %+v %v %v", dec, created, err)
	}
	// Regression: deleting the rule's latest payment (the bot offers
	// «Oʻchirish» right after recording) moves the rule back to that date when
	// it has not moved since — also for a proxy — so that date can be paid
	// again, from the bot too.
	if err := f.led.DeleteTransaction(f.ctx, f.user["proxy"], f.hh, dec.ID); err != nil {
		t.Fatal(err)
	}
	if r, _ = f.svc.GetRule(f.ctx, f.user["owner"], f.hh, fixed.ID); r.NextDueOn != "2026-12-28" {
		t.Fatalf("after deleting the latest payment: %s", r.NextDueOn)
	}
	page, _ := f.led.ListTransactions(f.ctx, f.user["owner"], f.hh, ledger.Filter{RecurringRuleID: fixed.ID})
	if len(page.Items) != 1 || page.Items[0].ID != tx.ID {
		t.Fatalf("filter by rule: %+v", page.Items)
	}
	dec28 := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	dec, created, err = f.payRule(f.user["proxy"], fixed.ID, ledger.TypeExpense, 2_950_000, &dec28)
	if err != nil || !created || dec.RecurringDueOn.Format(time.DateOnly) != "2026-12-28" {
		t.Fatalf("December again: %+v %v %v", dec, created, err)
	}
	// Not the latest payment (November's): the rule stays.
	if err := f.led.DeleteTransaction(f.ctx, f.user["owner"], f.hh, tx.ID); err != nil {
		t.Fatal(err)
	}
	if r, _ = f.svc.GetRule(f.ctx, f.user["owner"], f.hh, fixed.ID); r.NextDueOn != "2027-01-28" {
		t.Fatalf("after deleting an older payment: %s", r.NextDueOn)
	}
	// Moved since (January skipped): deleting December's payment leaves the rule.
	if _, err := f.svc.SkipRule(f.ctx, f.user["owner"], f.hh, fixed.ID, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.led.DeleteTransaction(f.ctx, f.user["owner"], f.hh, dec.ID); err != nil {
		t.Fatal(err)
	}
	if r, _ = f.svc.GetRule(f.ctx, f.user["owner"], f.hh, fixed.ID); r.NextDueOn != "2027-02-28" {
		t.Fatalf("after deleting a payment of a rule that moved on: %s", r.NextDueOn)
	}

	// Without a fixed amount; an income rule; the wrong kind; a viewer.
	salary := f.rule(utility.RuleInput{Title: ptr("Maosh"), Kind: ptr("income"), CategoryID: &f.sal, Frequency: ptr("monthly"), DayOfMonth: opt[int32](10)})
	if salary.AmountMinor != nil || salary.NextDueOn != "2026-12-10" {
		t.Fatalf("salary: %+v", salary)
	}
	_, _, err = f.payRule(f.user["owner"], salary.ID, ledger.TypeExpense, 1, nil)
	field(t, "expense for an income rule", err, "recurringRuleId", ledger.ReasonKindMismatch)
	_, _, err = f.payRule(f.user["viewer"], salary.ID, ledger.TypeIncome, 1, nil)
	is(t, "viewer pays", err, access.ErrForbidden)
	inc, created, err := f.payRule(f.user["owner"], salary.ID, ledger.TypeIncome, 8_000_000, nil)
	if err != nil || !created || inc.RecurringDueOn.Format(time.DateOnly) != "2026-12-10" {
		t.Fatalf("salary paid: %+v %v", inc, err)
	}
	_, _, err = f.led.CreateTransaction(f.ctx, f.user["owner"], f.hh, ledger.NewTransaction{
		Type: ledger.TypeTransfer, AmountMinor: 1, AccountID: f.cash, ToAccountID: f.cash, RecurringRuleID: salary.ID,
	})
	field(t, "transfer with a rule", err, "recurringRuleId", access.ReasonNotAllowed)

	// Archived rules take no payments; paused ones do.
	if _, err := f.svc.UpdateRule(f.ctx, f.user["owner"], f.hh, salary.ID, utility.RuleInput{Paused: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	if _, created, err := f.payRule(f.user["owner"], salary.ID, ledger.TypeIncome, 1, nil); err != nil || !created {
		t.Fatalf("paused rule paid: %v", err)
	}
	if _, err := f.svc.UpdateRule(f.ctx, f.user["owner"], f.hh, salary.ID, utility.RuleInput{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	_, _, err = f.payRule(f.user["owner"], salary.ID, ledger.TypeIncome, 1, nil)
	is(t, "archived rule", err, access.ErrArchived)
}

// TestRuleConcurrentDoublePayment: two members tap "paid" for the same due
// date at the same time. Both read the due date, then queue on the rule's
// lock (access.LockClassRecurringRule, held here by a third transaction);
// the first records it, the second finds that payment and returns it.
func TestRuleConcurrentDoublePayment(t *testing.T) {
	f := newFx(t)
	rule := f.rule(utility.RuleInput{AmountMinor: opt[int64](500_000)})
	ctx := context.Background()
	locker, err := f.st.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := locker.Exec(ctx, "SELECT pg_advisory_xact_lock($1::int, $2::int)", access.LockClassRecurringRule, int32(rule.ID)); err != nil {
		t.Fatal(err)
	}
	type result struct {
		tx      ledger.Transaction
		created bool
		err     error
	}
	results := make([]result, 2)
	var wg sync.WaitGroup
	for i, who := range []string{"owner", "adult"} {
		wg.Go(func() {
			tx, created, err := f.payRule(f.user[who], rule.ID, ledger.TypeExpense, 500_000, nil)
			results[i] = result{tx, created, err}
		})
	}
	// Wait until both are blocked on the rule's lock.
	deadline := time.Now().Add(10 * time.Second)
	for {
		n := scalar(t, f.st, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%pg_advisory_xact_lock%'`)
		if n >= 2 {
			break
		}
		if time.Now().After(deadline) {
			_ = locker.Rollback(ctx)
			t.Fatalf("payments did not queue on the rule lock (%d waiting)", n)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := locker.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	a, b := results[0], results[1]
	if a.err != nil || b.err != nil || a.tx.ID != b.tx.ID || a.created == b.created {
		t.Fatalf("concurrent payments: %+v / %+v", a, b)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM transactions WHERE recurring_rule_id = $1", rule.ID); n != 1 {
		t.Fatalf("payments recorded: %d", n)
	}
	if r, _ := f.svc.GetRule(f.ctx, f.user["owner"], f.hh, rule.ID); r.NextDueOn != "2026-12-28" {
		t.Fatalf("advanced: %s", r.NextDueOn)
	}
}

func TestRuleSkipPauseAndEdit(t *testing.T) {
	f := newFx(t)
	own, proxy := f.user["owner"], f.user["proxy"]
	r := f.rule(utility.RuleInput{})
	got, err := f.svc.SkipRule(f.ctx, proxy, f.hh, r.ID, nil)
	if err != nil || got.NextDueOn != "2026-12-28" || got.LastPaidAt != nil {
		t.Fatalf("skip: %+v %v", got, err)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM transactions WHERE recurring_rule_id = $1", r.ID); n != 0 {
		t.Fatalf("skip wrote a transaction: %d", n)
	}
	// The bot's repeated tap for the date already skipped changes nothing.
	nov := time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)
	if got, err = f.svc.SkipRule(f.ctx, proxy, f.hh, r.ID, &nov); err != nil || got.NextDueOn != "2026-12-28" {
		t.Fatalf("repeated skip: %+v %v", got, err)
	}
	is(t, "viewer skips", func() error { _, err := f.svc.SkipRule(f.ctx, f.user["viewer"], f.hh, r.ID, nil); return err }(), access.ErrForbidden)
	is(t, "proxy edits", func() error {
		_, err := f.svc.UpdateRule(f.ctx, proxy, f.hh, r.ID, utility.RuleInput{Title: ptr("x")})
		return err
	}(), access.ErrForbidden)

	// Pause and resume keep the due date.
	got, err = f.svc.UpdateRule(f.ctx, own, f.hh, r.ID, utility.RuleInput{Paused: ptr(true)})
	if err != nil || !got.Paused || got.NextDueOn != "2026-12-28" {
		t.Fatalf("pause: %+v %v", got, err)
	}
	if got, _ = f.svc.UpdateRule(f.ctx, own, f.hh, r.ID, utility.RuleInput{Paused: ptr(false)}); got.Paused || got.NextDueOn != "2026-12-28" {
		t.Fatalf("resume: %+v", got)
	}
	// A new day in the same frequency moves the due date within its period.
	if got, _ = f.svc.UpdateRule(f.ctx, own, f.hh, r.ID, utility.RuleInput{DayOfMonth: opt[int32](10)}); got.NextDueOn != "2026-12-10" {
		t.Fatalf("day 28 → 10: %+v", got)
	}
	// Another frequency starts afresh from today; the monthly day is dropped.
	got, err = f.svc.UpdateRule(f.ctx, own, f.hh, r.ID, utility.RuleInput{Frequency: ptr("weekly"), Weekday: opt[int32](3)})
	if err != nil || got.NextDueOn != "2026-11-18" || got.DayOfMonth != nil || *got.Weekday != 3 {
		t.Fatalf("weekly: %+v %v", got, err)
	}
	if got, _ = f.svc.SkipRule(f.ctx, own, f.hh, r.ID, nil); got.NextDueOn != "2026-11-25" {
		t.Fatalf("weekly skip: %+v", got)
	}
	_, err = f.svc.UpdateRule(f.ctx, own, f.hh, r.ID, utility.RuleInput{Frequency: ptr("yearly"), DayOfMonth: opt[int32](1)})
	field(t, "yearly without a month", err, "month", "required")
	_, err = f.svc.UpdateRule(f.ctx, own, f.hh, r.ID, utility.RuleInput{Kind: ptr("income")})
	field(t, "kind", err, "kind", access.ReasonNotAllowed)
	// Amount cleared; an account in another currency is refused.
	if got, _ = f.svc.UpdateRule(f.ctx, own, f.hh, r.ID, utility.RuleInput{AmountMinor: null[int64](), AccountID: opt(f.cash)}); got.AmountMinor != nil || *got.AccountID != f.cash {
		t.Fatalf("amount cleared: %+v", got)
	}
	usd, _ := f.led.CreateAccount(f.ctx, own, f.hh, ledgerAccount("Dollar", "USD"))
	_, err = f.svc.UpdateRule(f.ctx, own, f.hh, r.ID, utility.RuleInput{AccountID: opt(usd.ID)})
	is(t, "account in USD", err, access.ErrCurrencyMismatch)
	// A USD rule takes its currency from its account.
	ur := f.rule(utility.RuleInput{AccountID: opt(usd.ID)})
	if ur.Currency != "USD" {
		t.Fatalf("USD rule: %+v", ur)
	}
	// A rule linked to a service passes the link to its payments.
	svc := f.meterService(utility.ServiceInput{})
	got, err = f.svc.UpdateRule(f.ctx, own, f.hh, r.ID, utility.RuleInput{UtilityServiceID: opt(svc.ID)})
	if err != nil || got.UtilityServiceID == nil || *got.UtilityServiceID != svc.ID {
		t.Fatalf("link service: %+v %v", got, err)
	}
	tx, _, err := f.payRule(own, r.ID, ledger.TypeExpense, 70_000, nil)
	if err != nil || tx.UtilityServiceID == nil || *tx.UtilityServiceID != svc.ID {
		t.Fatalf("payment linked to the rule's service: %+v %v", tx, err)
	}
	if s, _ := f.svc.GetService(f.ctx, own, f.hh, svc.ID); s.Status.PaidThisMonthMinor != 70_000 {
		t.Fatalf("service paid: %+v", s.Status)
	}
	// Income rules cannot have a service.
	_, err = f.svc.CreateRule(f.ctx, own, f.hh, utility.RuleInput{Title: ptr("X"), Kind: ptr("income"), CategoryID: &f.sal,
		Frequency: ptr("monthly"), DayOfMonth: opt[int32](1), UtilityServiceID: opt(svc.ID)})
	field(t, "income rule with a service", err, "utilityServiceId", access.ReasonNotAllowed)
	list, _ := f.svc.ListRules(f.ctx, f.user["viewer"], f.hh, false)
	if len(list) != 2 || list[0].NextDueOn > list[1].NextDueOn {
		t.Fatalf("list order: %+v", list)
	}
}

func TestPaymentLinks(t *testing.T) {
	f := newFx(t)
	own := f.user["owner"]
	s := f.meterService(utility.ServiceInput{})
	tx := f.pay(s.ID, 100, f.now, f.cash)
	if tx.UtilityServiceID == nil || *tx.UtilityServiceID != s.ID || tx.CategoryID == nil || *tx.CategoryID != f.util {
		t.Fatalf("linked: %+v", tx)
	}
	// The category is always the client's (the service's is only a default).
	tx2, _, err := f.led.CreateTransaction(f.ctx, own, f.hh, ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 5,
		AccountID: f.cash, CategoryID: f.food, UtilityServiceID: s.ID})
	if err != nil || *tx2.CategoryID != f.food {
		t.Fatalf("own category: %+v %v", tx2, err)
	}
	_, _, err = f.led.CreateTransaction(f.ctx, own, f.hh, ledger.NewTransaction{Type: ledger.TypeIncome, AmountMinor: 5,
		AccountID: f.cash, CategoryID: f.sal, UtilityServiceID: s.ID})
	field(t, "income linked", err, "utilityServiceId", access.ReasonNotAllowed)
	// Unlink, relink, move.
	got, err := f.led.UpdateTransaction(f.ctx, f.user["proxy"], f.hh, tx.ID, ledger.TransactionPatch{UtilityServiceID: null[int64]()})
	if err != nil || got.UtilityServiceID != nil {
		t.Fatalf("unlink: %+v %v", got, err)
	}
	other := f.meterService(utility.ServiceInput{Name: ptr("Boshqa")})
	if got, err = f.led.UpdateTransaction(f.ctx, own, f.hh, tx.ID, ledger.TransactionPatch{UtilityServiceID: opt(other.ID)}); err != nil || *got.UtilityServiceID != other.ID {
		t.Fatalf("relink: %+v %v", got, err)
	}
	// Archived: an existing link stays editable, a new one is refused.
	if _, err := f.svc.UpdateService(f.ctx, own, f.hh, s.ID, utility.ServiceInput{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	_, err = f.led.UpdateTransaction(f.ctx, own, f.hh, tx.ID, ledger.TransactionPatch{UtilityServiceID: opt(s.ID)})
	is(t, "link to an archived service", err, access.ErrArchived)
	if _, err := f.led.UpdateTransaction(f.ctx, own, f.hh, tx2.ID, ledger.TransactionPatch{Note: ptr("eski")}); err != nil {
		t.Fatalf("edit a payment of an archived service: %v", err)
	}
	_, _, err = f.led.CreateTransaction(f.ctx, own, f.hh, ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 5,
		AccountID: f.cash, CategoryID: f.food, UtilityServiceID: s.ID})
	is(t, "new payment of an archived service", err, access.ErrArchived)
	page, _ := f.led.ListTransactions(f.ctx, own, f.hh, ledger.Filter{UtilityServiceID: other.ID})
	if len(page.Items) != 1 || page.Items[0].ID != tx.ID {
		t.Fatalf("filter by service: %+v", page.Items)
	}
}

func TestLimits(t *testing.T) {
	f := newFx(t)
	own := f.user["owner"]
	exec(t, f.st, "INSERT INTO properties (household_id, name) SELECT $1, 'P' || g FROM generate_series(1, 18) g", f.hh)
	_, err := f.svc.CreateProperty(f.ctx, own, f.hh, utility.PropertyInput{Name: ptr("Oxirgi")})
	is(t, "20th property", err, nil)
	_, err = f.svc.CreateProperty(f.ctx, own, f.hh, utility.PropertyInput{Name: ptr("Ortiqcha")})
	is(t, "21st property", err, access.ErrLimitReached)

	exec(t, f.st, `INSERT INTO utility_services (household_id, property_id, kind, name, currency)
		SELECT $1, $2, 'other', 'S' || g, 'UZS' FROM generate_series(1, 99) g`, f.hh, f.property)
	_, err = f.svc.CreateService(f.ctx, own, f.hh, utility.ServiceInput{PropertyID: &f.property, Kind: ptr("gas")})
	is(t, "100th service", err, nil)
	_, err = f.svc.CreateService(f.ctx, own, f.hh, utility.ServiceInput{PropertyID: &f.property, Kind: ptr("gas")})
	is(t, "101st service", err, access.ErrLimitReached)

	exec(t, f.st, `INSERT INTO recurring_rules (household_id, title, kind, currency, category_id, member_id, frequency,
		day_of_month, next_due_on, created_by)
		SELECT $1, 'R' || g, 'expense', 'UZS', $2, $3, 'monthly', 1, '2026-12-01', $3 FROM generate_series(1, 99) g`,
		f.hh, f.food, f.member["owner"])
	f.rule(utility.RuleInput{})
	_, err = f.svc.CreateRule(f.ctx, own, f.hh, utility.RuleInput{Title: ptr("X"), Kind: ptr("expense"), CategoryID: &f.food,
		Frequency: ptr("monthly"), DayOfMonth: opt[int32](1)})
	is(t, "101st rule", err, access.ErrLimitReached)
	var le *access.LimitError
	if !errors.As(err, &le) || le.Kind != "recurring_rules" || le.Max != 100 {
		t.Fatalf("limit error: %v", err)
	}
}

// TestRuleRolesDirectSQL: a proxy pays and skips (the due date moves through
// app_move_rule_due) but cannot edit, pause or archive a rule — not through
// the service, and not with SQL of its own as the application role either.
func TestRuleRolesDirectSQL(t *testing.T) {
	f := newFx(t)
	r := f.rule(utility.RuleInput{AmountMinor: opt[int64](100_000)}) // monthly on the 28th, due 2026-11-28
	asUser := func(role, sql string, args ...any) (int64, error) {
		t.Helper()
		var n int64
		err := f.st.WithUser(f.ctx, f.user[role], func(tx *store.Tx) error {
			tag, err := tx.Raw.Exec(f.ctx, sql, args...)
			n = tag.RowsAffected()
			return err
		})
		return n, err
	}
	move := func(role, expected, next string) *time.Time {
		t.Helper()
		var moved *time.Time
		err := f.st.WithUser(f.ctx, f.user[role], func(tx *store.Tx) error {
			return tx.Raw.QueryRow(f.ctx, "SELECT app_move_rule_due($1, $2::date, $3::date)", r.ID, expected, next).Scan(&moved)
		})
		if err != nil {
			t.Fatalf("%s moves %s → %s: %v", role, expected, next, err)
		}
		return moved
	}
	due := func() string {
		t.Helper()
		got, err := f.svc.GetRule(f.ctx, f.user["owner"], f.hh, r.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got.NextDueOn
	}

	// The service: a proxy edits, pauses or archives nothing.
	for name, in := range map[string]utility.RuleInput{
		"edit": {Title: ptr("x")}, "pause": {Paused: ptr(true)}, "archive": {Archived: ptr(true)}, "move": {NextDueOn: date("2026-12-28")},
	} {
		_, err := f.svc.UpdateRule(f.ctx, f.user["proxy"], f.hh, r.ID, in)
		is(t, "proxy "+name, err, access.ErrForbidden)
	}
	// Direct SQL as the application role: the UPDATE policy hides the rule.
	for _, sql := range []string{
		"UPDATE recurring_rules SET title = 'x' WHERE id = $1",
		"UPDATE recurring_rules SET paused_at = now() WHERE id = $1",
		"UPDATE recurring_rules SET archived_at = now() WHERE id = $1",
		"UPDATE recurring_rules SET next_due_on = '2030-01-28' WHERE id = $1",
		"UPDATE recurring_rules SET amount_minor = 1 WHERE id = $1",
	} {
		if n, err := asUser("proxy", sql, r.ID); err != nil || n != 0 {
			t.Fatalf("proxy %q: %d rows, %v", sql, n, err)
		}
	}
	if n, err := asUser("owner", "UPDATE recurring_rules SET title = 'Ijara' WHERE id = $1", r.ID); err != nil || n != 1 {
		t.Fatalf("owner edits: %d %v", n, err)
	}
	// A payment's rule link cannot be rewritten (to pay a date twice).
	tx, _, err := f.payRule(f.user["proxy"], r.ID, ledger.TypeExpense, 100_000, nil)
	if err != nil || due() != "2026-12-28" {
		t.Fatalf("proxy pays: %v, due %s", err, due())
	}
	for _, sql := range []string{
		"UPDATE transactions SET recurring_due_on = '2026-12-28' WHERE id = $1",
		"UPDATE transactions SET recurring_rule_id = NULL, recurring_due_on = NULL WHERE id = $1",
	} {
		if _, err := asUser("owner", sql, tx.ID); err == nil || !strings.Contains(err.Error(), "permission denied") {
			t.Fatalf("%q: %v", sql, err)
		}
	}

	// The function: one schedule step from the expected date, for those who may write transactions.
	if m := move("proxy", "2026-12-28", "2030-01-28"); m != nil || due() != "2026-12-28" {
		t.Fatalf("proxy moves the rule anywhere: %v", m)
	}
	if m := move("proxy", "2026-11-28", "2027-01-28"); m != nil || due() != "2026-12-28" {
		t.Fatalf("from a date the rule is not due on: %v", m)
	}
	if m := move("viewer", "2026-12-28", "2027-01-28"); m != nil || due() != "2026-12-28" {
		t.Fatalf("viewer moves: %v", m)
	}
	if m := move("child", "2026-12-28", "2027-01-28"); m != nil || due() != "2026-12-28" {
		t.Fatalf("child moves: %v", m)
	}
	if m := move("proxy", "2026-12-28", "2027-01-28"); m == nil || due() != "2027-01-28" {
		t.Fatalf("proxy skips a step: %v", m)
	}
	if m := move("proxy", "2027-01-28", "2026-12-28"); m == nil || due() != "2026-12-28" {
		t.Fatalf("proxy moves one step back: %v", m)
	}
	if m := move("proxy", "2026-12-28", "2026-10-28"); m != nil || due() != "2026-12-28" {
		t.Fatalf("two steps back: %v", m)
	}
	// Another household's member: nothing.
	other := newFx(t)
	var moved *time.Time
	if err := other.st.WithUser(f.ctx, other.user["owner"], func(tx *store.Tx) error {
		return tx.Raw.QueryRow(f.ctx, "SELECT app_move_rule_due($1, '2026-12-28', '2027-01-28')", r.ID).Scan(&moved)
	}); err != nil || moved != nil || due() != "2026-12-28" {
		t.Fatalf("another household: %v %v", moved, err)
	}
	// Skip through the service as a proxy, with the date shown (twice: once).
	dec := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	for range 2 {
		if got, err := f.svc.SkipRule(f.ctx, f.user["proxy"], f.hh, r.ID, &dec); err != nil || got.NextDueOn != "2027-01-28" {
			t.Fatalf("proxy skips: %+v %v", got, err)
		}
	}
}

// Regression: a payment is for a month (utility_period), not for the day it
// was made, and "record this bill once" re-checks at the moment of
// recording, serialised per service: of two members answering the same
// reminder at the same time only one records it.
func TestPaymentPeriodAndOnce(t *testing.T) {
	f := newFx(t)
	own := f.user["owner"]
	s := f.meterService(utility.ServiceInput{})
	// The default: the month of the date in the household's zone.
	tx := f.pay(s.ID, 100, time.Date(2026, 10, 31, 20, 0, 0, 0, time.UTC), f.cash) // 01:00 on 1 November
	if tx.UtilityPeriod == nil || *tx.UtilityPeriod != "2026-11" {
		t.Fatalf("default period: %+v", tx.UtilityPeriod)
	}
	// December's bill paid on 15 November does not count for November.
	dec := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	early, _, err := f.led.CreateTransaction(f.ctx, own, f.hh, ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 700,
		AccountID: f.cash, CategoryID: f.util, UtilityServiceID: s.ID, UtilityPeriod: &dec})
	if err != nil || *early.UtilityPeriod != "2026-12" {
		t.Fatalf("December's bill: %+v %v", early, err)
	}
	// October's bill paid late, in November, does not count for November either.
	oct := time.Date(2026, 10, 15, 0, 0, 0, 0, time.UTC) // any day of the month
	late, _, err := f.led.CreateTransaction(f.ctx, own, f.hh, ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 9_000,
		AccountID: f.cash, CategoryID: f.util, UtilityServiceID: s.ID, UtilityPeriod: &oct})
	if err != nil || *late.UtilityPeriod != "2026-10" {
		t.Fatalf("October's bill: %+v %v", late, err)
	}
	if got, _ := f.svc.GetService(f.ctx, own, f.hh, s.ID); got.Status.PaidThisMonthMinor != 100 {
		t.Fatalf("paid for November: %+v", got.Status)
	}
	_, _, err = f.led.CreateTransaction(f.ctx, own, f.hh, ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1,
		AccountID: f.cash, CategoryID: f.util, UtilityPeriod: &dec})
	field(t, "period without a service", err, "utilityPeriod", access.ReasonNotAllowed)
	// Editing: the period, and unlinking drops it; relinking takes the month of the date.
	got, err := f.led.UpdateTransaction(f.ctx, f.user["proxy"], f.hh, early.ID, ledger.TransactionPatch{UtilityPeriod: &oct})
	if err != nil || *got.UtilityPeriod != "2026-10" {
		t.Fatalf("edit period: %+v %v", got, err)
	}
	got, err = f.led.UpdateTransaction(f.ctx, own, f.hh, early.ID, ledger.TransactionPatch{UtilityServiceID: null[int64]()})
	if err != nil || got.UtilityServiceID != nil || got.UtilityPeriod != nil {
		t.Fatalf("unlink: %+v %v", got, err)
	}
	_, err = f.led.UpdateTransaction(f.ctx, own, f.hh, early.ID, ledger.TransactionPatch{UtilityPeriod: &oct})
	field(t, "period of an unlinked payment", err, "utilityPeriod", access.ReasonNotAllowed)
	got, err = f.led.UpdateTransaction(f.ctx, own, f.hh, early.ID, ledger.TransactionPatch{UtilityServiceID: opt(s.ID)})
	if err != nil || *got.UtilityPeriod != "2026-11" {
		t.Fatalf("relink: %+v %v", got, err)
	}
	// A rule linked to the service pays the bill of its due date's month.
	r := f.rule(utility.RuleInput{AmountMinor: opt[int64](5_000), UtilityServiceID: opt(s.ID), Frequency: ptr("monthly"), DayOfMonth: opt[int32](1), NextDueOn: date("2026-12-01")})
	rp, _, err := f.payRule(own, r.ID, ledger.TypeExpense, 5_000, nil)
	if err != nil || rp.UtilityPeriod == nil || *rp.UtilityPeriod != "2026-12" {
		t.Fatalf("rule payment: %+v %v", rp, err)
	}

	// Once: a second answer for January finds the first.
	jan := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	once := func(user int64, amount int64) (ledger.Transaction, bool, error) {
		return f.led.CreateTransaction(f.ctx, user, f.hh, ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: amount,
			AccountID: f.cash, CategoryID: f.util, UtilityServiceID: s.ID, UtilityPeriod: &jan, UtilityOnce: true, Source: ledger.SourceBot})
	}
	first, created, err := once(own, 11_000)
	if err != nil || !created {
		t.Fatalf("first answer: %v", err)
	}
	again, created, err := once(f.user["adult"], 12_000)
	if !errors.Is(err, ledger.ErrAlreadyPaid) || created || again.ID != first.ID || again.AmountMinor != 11_000 || again.CreatedBy != f.member["owner"] {
		t.Fatalf("second answer: %+v %v %v", again, created, err)
	}
	// A deliberate extra payment (not "once") is recorded.
	if _, created, err := f.led.CreateTransaction(f.ctx, own, f.hh, ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 1_000,
		AccountID: f.cash, CategoryID: f.util, UtilityServiceID: s.ID, UtilityPeriod: &jan}); err != nil || !created {
		t.Fatalf("extra payment: %v", err)
	}

	// Concurrently, for February: both queue on the service's lock (held here), one records.
	feb := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)
	jan = feb
	locker, err := f.st.Pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := locker.Exec(f.ctx, "SELECT pg_advisory_xact_lock($1::int, $2::int)", access.LockClassUtilityBill, int32(s.ID)); err != nil {
		t.Fatal(err)
	}
	type result struct {
		tx      ledger.Transaction
		created bool
		err     error
	}
	results := make([]result, 2)
	var wg sync.WaitGroup
	for i, who := range []string{"owner", "proxy"} {
		wg.Go(func() {
			tx, created, err := once(f.user[who], int64(20_000+i))
			results[i] = result{tx, created, err}
		})
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		n := scalar(t, f.st, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE '%pg_advisory_xact_lock%'`)
		if n >= 2 {
			break
		}
		if time.Now().After(deadline) {
			_ = locker.Rollback(f.ctx)
			t.Fatalf("answers did not queue on the service lock (%d waiting)", n)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := locker.Rollback(f.ctx); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	a, b := results[0], results[1]
	if a.created == b.created || a.tx.ID != b.tx.ID {
		t.Fatalf("concurrent answers: %+v / %+v", a, b)
	}
	for _, x := range results {
		if !x.created && !errors.Is(x.err, ledger.ErrAlreadyPaid) || x.created && x.err != nil {
			t.Fatalf("concurrent answer: %+v", x)
		}
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM transactions WHERE utility_service_id = $1 AND utility_period = '2027-02-01'", s.ID); n != 1 {
		t.Fatalf("February payments: %d", n)
	}
}
