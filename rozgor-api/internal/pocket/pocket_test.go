package pocket_test

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/pocket"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

func TestCreateValidation(t *testing.T) {
	f := newFx(t)
	o := f.user["owner"]
	create := func(edit func(*pocket.Input)) error {
		in := f.weekly(3)
		edit(&in)
		_, err := f.svc.Create(f.ctx, o, f.hh, in)
		return err
	}
	for _, c := range []struct {
		name, field, reason string
		edit                func(*pocket.Input)
	}{
		{"no account", "accountId", httpx.ReasonRequired, func(in *pocket.Input) { in.AccountID = nil }},
		{"no wallet", "toAccountId", httpx.ReasonRequired, func(in *pocket.Input) { in.ToAccountID = nil }},
		{"no amount", "amountMinor", httpx.ReasonRequired, func(in *pocket.Input) { in.AmountMinor = nil }},
		{"zero amount", "amountMinor", httpx.ReasonInvalid, func(in *pocket.Input) { in.AmountMinor = ptr(int64(0)) }},
		{"huge amount", "amountMinor", access.ReasonOutOfRange, func(in *pocket.Input) { in.AmountMinor = ptr(ledger.MaxAmountMinor + 1) }},
		{"no frequency", "frequency", httpx.ReasonRequired, func(in *pocket.Input) { in.Frequency = nil }},
		{"yearly", "frequency", httpx.ReasonInvalid, func(in *pocket.Input) { in.Frequency = ptr("yearly") }},
		{"weekday 8", "weekday", access.ReasonOutOfRange, func(in *pocket.Input) { in.Weekday = opt(int32(8)) }},
		{"weekday missing", "weekday", httpx.ReasonRequired, func(in *pocket.Input) { in.Weekday = null[int32]() }},
		{"day for weekly", "dayOfMonth", access.ReasonNotAllowed, func(in *pocket.Input) { in.DayOfMonth = opt(int32(5)) }},
		{"day 29", "dayOfMonth", access.ReasonOutOfRange, func(in *pocket.Input) {
			in.Frequency, in.Weekday, in.DayOfMonth = ptr("monthly"), httpx.Optional[int32]{}, opt(int32(29))
		}},
		{"monthly without day", "dayOfMonth", httpx.ReasonRequired, func(in *pocket.Input) {
			in.Frequency, in.Weekday = ptr("monthly"), httpx.Optional[int32]{}
		}},
		{"ends before start", "endsOn", pocket.ReasonBeforeStart, func(in *pocket.Input) {
			in.StartsOn, in.EndsOn = date("2026-12-01"), opt(*date("2026-11-30"))
		}},
		{"start out of range", "startsOn", access.ReasonOutOfRange, func(in *pocket.Input) { in.StartsOn = date("1999-12-31") }},
		{"long note", "note", httpx.ReasonTooLong, func(in *pocket.Input) { in.Note = ptr(strings.Repeat("a", 301)) }},
		{"same account", "toAccountId", pocket.ReasonSameAccount, func(in *pocket.Input) { in.ToAccountID = &f.card }},
		{"shared account as wallet", "toAccountId", pocket.ReasonNotChild, func(in *pocket.Input) { in.ToAccountID = &f.cash }},
		{"adult's account as wallet", "toAccountId", pocket.ReasonNotChild, func(in *pocket.Input) { in.ToAccountID = &f.adultCash }},
		{"child's wallet as source", "accountId", pocket.ReasonChildWallet, func(in *pocket.Input) { in.AccountID = &f.virtualCash }},
	} {
		field(t, c.name, create(c.edit), c.field, c.reason)
	}
	is(t, "currencies differ", create(func(in *pocket.Input) { in.AccountID = &f.usd }), access.ErrCurrencyMismatch)
	is(t, "foreign source", create(func(in *pocket.Input) { in.AccountID = &f.otherCash }), access.ErrNotFound)
	is(t, "foreign wallet", create(func(in *pocket.Input) { in.ToAccountID = &f.otherCash }), access.ErrNotFound)
	is(t, "unknown wallet", create(func(in *pocket.Input) { in.ToAccountID = ptr(int64(1 << 40)) }), access.ErrNotFound)
	exec(t, f.st, "UPDATE accounts SET archived_at = now() WHERE id = $1", f.usd)
	exec(t, f.st, "UPDATE accounts SET archived_at = now() WHERE id = $1", f.kidUSD)
	var ae *access.ArchivedError
	err := create(func(in *pocket.Input) { in.AccountID, in.ToAccountID = &f.usd, &f.kidUSD })
	if !errors.As(err, &ae) || ae.Field != "accountId" {
		t.Fatalf("archived accounts: %v", err)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM pocket_money_rules"); n != 0 {
		t.Fatalf("%d rules written by failed creates", n)
	}

	// A USD rule between USD accounts is fine; the currency is the accounts'.
	exec(t, f.st, "UPDATE accounts SET archived_at = NULL WHERE id IN ($1, $2)", f.usd, f.kidUSD)
	r := f.create(pocket.Input{AccountID: &f.usd, ToAccountID: &f.kidUSD, AmountMinor: ptr(int64(5_00)), Frequency: ptr("monthly"),
		DayOfMonth: opt(int32(1)), Note: ptr("  dollar  ")})
	if r.Currency != "USD" || r.Note != "dollar" || r.ChildMemberID == nil || *r.ChildMemberID != f.member["child"] || r.CreatedBy != f.member["owner"] {
		t.Fatalf("usd rule: %+v", r)
	}
}

func TestCreateFirstDueDate(t *testing.T) {
	f := newFx(t) // Wednesday, 18 November 2026
	for _, c := range []struct {
		name string
		in   func() pocket.Input
		want string
	}{
		{"weekly, today's weekday", func() pocket.Input { return f.weekly(3) }, "2026-11-18"},
		{"weekly, Monday", func() pocket.Input { return f.weekly(1) }, "2026-11-23"},
		{"weekly, Sunday", func() pocket.Input { return f.weekly(7) }, "2026-11-22"},
		{"monthly, past day", func() pocket.Input { return f.monthly(5) }, "2026-12-05"},
		{"monthly, today", func() pocket.Input { return f.monthly(18) }, "2026-11-18"},
		{"monthly, 28th", func() pocket.Input { return f.monthly(28) }, "2026-11-28"},
		{"start in the past: from today", func() pocket.Input {
			in := f.weekly(1)
			in.StartsOn = date("2026-10-01")
			return in
		}, "2026-11-23"},
		{"start in the future", func() pocket.Input {
			in := f.monthly(5)
			in.StartsOn = date("2026-12-10")
			return in
		}, "2027-01-05"},
		{"start in December, 28th", func() pocket.Input {
			in := f.monthly(28)
			in.StartsOn = date("2026-12-29")
			return in
		}, "2027-01-28"},
	} {
		r := f.create(c.in())
		if r.NextDueOn != c.want || r.Ended || r.Paused || r.Archived || r.LastPaidOn != nil {
			t.Errorf("%s: %+v, want next %s", c.name, r, c.want)
		}
	}
	// An end before the first due date: created, but ended at once.
	in := f.weekly(1)
	in.EndsOn = opt(*date("2026-11-20"))
	if r := f.create(in); !r.Ended || r.EndsOn == nil || *r.EndsOn != "2026-11-20" {
		t.Fatalf("ended rule: %+v", r)
	}
	// Listing: nearest due first; archived only on request.
	rules, err := f.svc.List(f.ctx, f.user["viewer"], f.hh, false)
	if err != nil || len(rules) != 10 || rules[0].NextDueOn != "2026-11-18" || rules[len(rules)-1].NextDueOn != "2027-01-28" {
		t.Fatalf("list: %v %+v", err, rules)
	}
}

func TestPermissionsAndIsolation(t *testing.T) {
	f := newFx(t)
	r := f.create(f.weekly(3))
	for _, role := range []string{"adult"} {
		if _, err := f.svc.Create(f.ctx, f.user[role], f.hh, f.weekly(1)); err != nil {
			t.Fatalf("%s create: %v", role, err)
		}
	}
	for _, role := range []string{"proxy", "viewer", "child"} {
		u := f.user[role]
		_, err := f.svc.Create(f.ctx, u, f.hh, f.weekly(1))
		is(t, role+" create", err, access.ErrForbidden)
		_, err = f.svc.Update(f.ctx, u, f.hh, r.ID, pocket.Input{Paused: ptr(true)})
		is(t, role+" update", err, access.ErrForbidden)
		_, err = f.svc.Pay(f.ctx, u, f.hh, r.ID, day(r.NextDueOn), ledger.SourceApp)
		is(t, role+" pay", err, access.ErrForbidden)
		_, err = f.svc.Skip(f.ctx, u, f.hh, r.ID, day(r.NextDueOn))
		is(t, role+" skip", err, access.ErrForbidden)
	}
	for _, role := range []string{"proxy", "viewer"} {
		got, err := f.svc.Get(f.ctx, f.user[role], f.hh, r.ID)
		if err != nil || got.AccountID != f.card {
			t.Fatalf("%s get: %v %+v", role, err, got)
		}
	}
	// A child reads nothing: not through the service, not through the
	// database (RLS), so the source account never reaches it.
	_, err := f.svc.List(f.ctx, f.user["child"], f.hh, true)
	is(t, "child list", err, access.ErrForbidden)
	_, err = f.svc.Get(f.ctx, f.user["child"], f.hh, r.ID)
	is(t, "child get", err, access.ErrForbidden)
	var n int64
	if err := f.st.WithUser(f.ctx, f.user["child"], func(tx *store.Tx) error {
		return tx.Raw.QueryRow(f.ctx, "SELECT (SELECT count(*) FROM pocket_money_rules) + (SELECT count(*) FROM pocket_money_payments)").Scan(&n)
	}); err != nil || n != 0 {
		t.Fatalf("child sees %d rows (%v)", n, err)
	}
	if n := f.notices("pocket_due") + f.transfers(f.kidCash); n != 0 {
		t.Fatalf("refused writes left %d rows", n)
	}

	// Another household: the rule does not exist for it.
	o := f.otherUser
	_, err = f.svc.Get(f.ctx, o, f.otherHH, r.ID)
	is(t, "foreign get", err, access.ErrNotFound)
	_, err = f.svc.Update(f.ctx, o, f.otherHH, r.ID, pocket.Input{Paused: ptr(true)})
	is(t, "foreign update", err, access.ErrNotFound)
	_, err = f.svc.Pay(f.ctx, o, f.otherHH, r.ID, day(r.NextDueOn), ledger.SourceApp)
	is(t, "foreign pay", err, access.ErrNotFound)
	_, err = f.svc.Skip(f.ctx, o, f.otherHH, r.ID, day(r.NextDueOn))
	is(t, "foreign skip", err, access.ErrNotFound)
	_, err = f.svc.List(f.ctx, o, f.hh, false)
	is(t, "list of a household one is not in", err, access.ErrNotFound)
	if got := f.get(r.ID); got.NextDueOn != "2026-11-18" || got.Paused {
		t.Fatalf("rule changed by refused writes: %+v", got)
	}
	// The outsider's own accounts cannot become a rule of A, nor A's of B.
	in := f.weekly(1)
	in.AccountID = &f.otherCash
	_, err = f.svc.Create(f.ctx, f.user["owner"], f.hh, in)
	is(t, "B's source in A", err, access.ErrNotFound)
	_, err = f.svc.Create(f.ctx, o, f.otherHH, pocket.Input{AccountID: &f.otherCash, ToAccountID: &f.kidCash,
		AmountMinor: ptr(int64(1)), Frequency: ptr("weekly"), Weekday: opt(int32(1))})
	is(t, "A's wallet in B", err, access.ErrNotFound)
}

func TestPayOncePerDueDate(t *testing.T) {
	f := newFx(t)
	r := f.create(func() pocket.Input { in := f.weekly(3); in.Note = ptr("haftalik"); return in }())
	p := f.pay(r.ID, "2026-11-18")
	tx := p.Transaction
	if !p.Created || tx.Type != ledger.TypeTransfer || tx.AmountMinor != 5_000_000 || tx.Account() != f.card ||
		tx.ToAccountID == nil || *tx.ToAccountID != f.kidCash || tx.Purpose == nil || *tx.Purpose != "allowance" ||
		tx.ConfirmStatus != ledger.ConfirmNone || tx.ConfirmMemberID != nil || tx.MemberID != f.member["owner"] || tx.Note != "haftalik" {
		t.Fatalf("transfer: %+v", p)
	}
	if p.Rule.NextDueOn != "2026-11-25" || p.Rule.LastPaidOn == nil || *p.Rule.LastPaidOn != "2026-11-18" {
		t.Fatalf("rule after pay: %+v", p.Rule)
	}
	// The child is told (it has Telegram), not asked to confirm.
	if f.notices("pocket_money") != 1 || f.notices("confirm_request") != 0 {
		t.Fatalf("notices: pocket_money %d, confirm_request %d", f.notices("pocket_money"), f.notices("confirm_request"))
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM notifications WHERE kind = 'pocket_money' AND user_id = $1 AND (payload->>'transactionId')::bigint = $2",
		f.user["child"], tx.ID); n != 1 {
		t.Fatal("notice not for the child or not about that transfer")
	}
	// The same due date again (a second tap, a stale reminder): the same transfer.
	again := f.pay(r.ID, "2026-11-18")
	if again.Created || again.Transaction.ID != tx.ID || again.Rule.NextDueOn != "2026-11-25" || f.transfers(f.kidCash) != 1 || f.notices("pocket_money") != 1 {
		t.Fatalf("second pay: %+v (transfers %d)", again, f.transfers(f.kidCash))
	}
	// The next one may be paid early; a date the rule is not on is refused.
	_, err := f.svc.Pay(f.ctx, f.user["owner"], f.hh, r.ID, day("2026-12-02"), ledger.SourceApp)
	conflict(t, "a later date", err, ledger.PocketMoved)
	if p := f.pay(r.ID, "2026-11-25"); !p.Created || p.Rule.NextDueOn != "2026-12-02" {
		t.Fatalf("early pay: %+v", p)
	}
	// Balances: the card paid twice, the wallet received twice (double entry).
	if n := scalar(t, f.st, "SELECT COALESCE(SUM(amount_minor), 0) FROM postings WHERE account_id = $1", f.kidCash); n != 10_000_000 {
		t.Fatalf("wallet balance %d", n)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM pocket_money_payments WHERE rule_id = $1", r.ID); n != 2 {
		t.Fatalf("payments %d", n)
	}

	// Concurrent taps on the same due date: one transfer.
	var wg sync.WaitGroup
	results := make([]pocket.Payment, 4)
	errs := make([]error, 4)
	for i := range 4 {
		wg.Go(func() {
			results[i], errs[i] = f.svc.Pay(context.Background(), f.user["owner"], f.hh, r.ID, day("2026-12-02"), ledger.SourceBot)
		})
	}
	wg.Wait()
	created := 0
	for i := range 4 {
		if errs[i] != nil {
			t.Fatalf("concurrent pay %d: %v", i, errs[i])
		}
		if results[i].Created {
			created++
		}
		if results[i].Transaction.ID != results[0].Transaction.ID {
			t.Fatalf("different transfers: %+v", results)
		}
	}
	if created != 1 || f.transfers(f.kidCash) != 3 {
		t.Fatalf("concurrent: created %d, transfers %d", created, f.transfers(f.kidCash))
	}

	// Deleting a transfer cuts its link, but the date stays handled: the rule
	// does not move back and the date cannot be paid again.
	if err := f.led.DeleteTransaction(f.ctx, f.user["owner"], f.hh, tx.ID); err != nil {
		t.Fatal(err)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM pocket_money_payments WHERE transaction_id = $1", tx.ID); n != 0 {
		t.Fatal("link of a deleted transfer kept")
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM pocket_money_payments WHERE rule_id = $1 AND due_on = '2026-11-18' AND transaction_id IS NULL", r.ID); n != 1 {
		t.Fatal("the handled date of a deleted transfer was forgotten")
	}
	if got := f.get(r.ID); got.NextDueOn != "2026-12-09" {
		t.Fatalf("rule after delete: %+v", got)
	}
	_, err = f.svc.Pay(f.ctx, f.user["owner"], f.hh, r.ID, day("2026-11-18"), ledger.SourceApp)
	conflict(t, "the date of a deleted transfer", err, ledger.PocketMoved)
}

// A handled date (paid, its transfer deleted, or skipped) is handled for
// every operation: an edit never moves the rule back onto it, and paying it
// is refused.
func TestHandledDatesStayHandled(t *testing.T) {
	f := newFx(t) // Wednesday 18 November
	o := f.user["owner"]
	// Paid, then the transfer deleted; then to monthly on the 18th: today is
	// that date, but it is handled — the next month.
	r := f.create(f.weekly(3))
	p := f.pay(r.ID, "2026-11-18")
	if err := f.led.DeleteTransaction(f.ctx, o, f.hh, p.Transaction.ID); err != nil {
		t.Fatal(err)
	}
	if got := f.get(r.ID); got.LastPaidOn != nil {
		t.Fatalf("lastPaidOn of a deleted transfer: %+v", got)
	}
	got, err := f.svc.Update(f.ctx, o, f.hh, r.ID, pocket.Input{Frequency: ptr("monthly"), DayOfMonth: opt(int32(18))})
	if err != nil || got.NextDueOn != "2026-12-18" {
		t.Fatalf("edit after a deleted transfer: %v %+v", err, got)
	}
	// Skipped; then to weekly on Wednesday: today is skipped — the next week.
	s := f.create(f.monthly(18))
	if _, err := f.svc.Skip(f.ctx, o, f.hh, s.ID, day("2026-11-18")); err != nil {
		t.Fatal(err)
	}
	got, err = f.svc.Update(f.ctx, o, f.hh, s.ID, pocket.Input{Frequency: ptr("weekly"), Weekday: opt(int32(3)), DayOfMonth: null[int32]()})
	if err != nil || got.NextDueOn != "2026-11-25" {
		t.Fatalf("edit after a skip: %v %+v", err, got)
	}
	_, err = f.svc.Pay(f.ctx, o, f.hh, s.ID, day("2026-11-18"), ledger.SourceApp)
	conflict(t, "a skipped date", err, ledger.PocketMoved)
	if f.transfers(f.kidCash) != 0 {
		t.Fatalf("transfers: %d", f.transfers(f.kidCash))
	}
}

// Extending an ended rule does not ask for the periods between its old due
// date and today.
func TestExtendedRuleNoBackPay(t *testing.T) {
	f := newFx(t)
	o := f.user["owner"]
	in := f.weekly(3)
	in.EndsOn = opt(*date("2026-11-20"))
	r := f.create(in)
	f.pay(r.ID, "2026-11-18")
	if got := f.get(r.ID); !got.Ended || got.NextDueOn != "2026-11-25" {
		t.Fatalf("ended: %+v", got)
	}
	f.now = f.now.AddDate(0, 0, 90) // Tuesday 16 February 2027
	got, err := f.svc.Update(f.ctx, o, f.hh, r.ID, pocket.Input{EndsOn: opt(*date("2027-12-31"))})
	if err != nil || got.Ended || got.NextDueOn != "2027-02-17" {
		t.Fatalf("extended: %v %+v", err, got)
	}
	// Clearing the end of another ended rule: the same.
	in = f.weekly(1)
	in.StartsOn, in.EndsOn = date("2026-11-23"), opt(*date("2026-11-23"))
	f.now = wednesday
	e := f.create(in)
	f.pay(e.ID, "2026-11-23")
	f.now = wednesday.AddDate(0, 0, 90)
	got, err = f.svc.Update(f.ctx, o, f.hh, e.ID, pocket.Input{EndsOn: null[utility.Date]()})
	if err != nil || got.Ended || got.NextDueOn != "2027-02-22" {
		t.Fatalf("end cleared: %v %+v", err, got)
	}
	if f.transfers(f.kidCash) != 2 {
		t.Fatalf("transfers: %d", f.transfers(f.kidCash))
	}
}

// The source account is checked again when paying: it may have become a
// child's wallet (its owner turned into a child) or been archived.
func TestPaySourceRechecked(t *testing.T) {
	f := newFx(t)
	o := f.user["owner"]
	proxyCash := f.account(ledgerCard("Proksi kartasi", f.member["proxy"]))
	r := f.create(pocket.Input{AccountID: &proxyCash, ToAccountID: &f.kidCash, AmountMinor: ptr(int64(1_000)),
		Frequency: ptr("weekly"), Weekday: opt(int32(3))})
	if r.Blocked {
		t.Fatalf("blocked at once: %+v", r)
	}
	exec(t, f.st, "UPDATE memberships SET role = 'child' WHERE id = $1", f.member["proxy"])
	_, err := f.svc.Pay(f.ctx, o, f.hh, r.ID, day("2026-11-18"), ledger.SourceApp)
	field(t, "source became a child's wallet", err, "accountId", ledger.ReasonChildWallet)
	if got := f.get(r.ID); !got.Blocked || got.NextDueOn != "2026-11-18" {
		t.Fatalf("rule: %+v", got)
	}
	exec(t, f.st, "UPDATE memberships SET role = 'proxy' WHERE id = $1", f.member["proxy"])
	exec(t, f.st, "UPDATE accounts SET archived_at = now() WHERE id = $1", proxyCash)
	_, err = f.svc.Pay(f.ctx, o, f.hh, r.ID, day("2026-11-18"), ledger.SourceApp)
	is(t, "archived source", err, access.ErrArchived)
	if got := f.get(r.ID); !got.Blocked {
		t.Fatalf("archived source not blocked: %+v", got)
	}
	if f.transfers(f.kidCash) != 0 {
		t.Fatal("a refused source paid")
	}
}

// The "pocket money arrived" notice can be queued by an owner or adult only
// for an active child member of the same household.
func TestPocketNoticePolicy(t *testing.T) {
	f := newFx(t)
	n := 0
	insert := func(as, to int64, kind string) error {
		n++
		return f.st.WithUser(f.ctx, as, func(tx *store.Tx) error {
			_, err := tx.Raw.Exec(f.ctx, `INSERT INTO notifications (household_id, user_id, kind, payload, dedupe_key)
				VALUES ($1, $2, $3, '{}', $4)`, f.hh, to, kind, "policy-"+strconv.Itoa(n))
			return err
		})
	}
	if err := insert(f.user["owner"], f.user["child"], "pocket_money"); err != nil {
		t.Fatalf("owner → child: %v", err)
	}
	for name, c := range map[string]struct {
		as, to int64
		kind   string
	}{
		"owner → adult":           {f.user["owner"], f.user["adult"], "pocket_money"},
		"owner → outsider":        {f.user["owner"], f.otherUser, "pocket_money"},
		"proxy → child":           {f.user["proxy"], f.user["child"], "pocket_money"},
		"child → itself":          {f.user["child"], f.user["child"], "pocket_money"},
		"owner → child, reminder": {f.user["owner"], f.user["child"], "pocket_due"},
	} {
		if err := insert(c.as, c.to, c.kind); err == nil {
			t.Errorf("%s: inserted", name)
		}
	}
}

func TestPayRefusals(t *testing.T) {
	f := newFx(t)
	o := f.user["owner"]
	r := f.create(f.weekly(3))
	pay := func(id int64, due string) error {
		_, err := f.svc.Pay(f.ctx, o, f.hh, id, day(due), ledger.SourceApp)
		return err
	}
	// Skipped: the old date is moved, not paid.
	if s, err := f.svc.Skip(f.ctx, o, f.hh, r.ID, day("2026-11-18")); err != nil || s.NextDueOn != "2026-11-25" {
		t.Fatalf("skip: %v %+v", err, s)
	}
	conflict(t, "skipped date", pay(r.ID, "2026-11-18"), ledger.PocketMoved)
	// Paused, archived.
	if _, err := f.svc.Update(f.ctx, o, f.hh, r.ID, pocket.Input{Paused: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	conflict(t, "paused", pay(r.ID, "2026-11-25"), ledger.PocketPaused)
	if _, err := f.svc.Update(f.ctx, o, f.hh, r.ID, pocket.Input{Paused: ptr(false), Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	conflict(t, "archived", pay(r.ID, "2026-11-25"), ledger.PocketArchived)
	_, err := f.svc.Skip(f.ctx, o, f.hh, r.ID, day("2026-11-25"))
	conflict(t, "skip archived", err, ledger.PocketArchived)
	if _, err := f.svc.Update(f.ctx, o, f.hh, r.ID, pocket.Input{Archived: ptr(false), Paused: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	_, err = f.svc.Skip(f.ctx, o, f.hh, r.ID, day("2026-11-25"))
	conflict(t, "skip paused", err, ledger.PocketPaused)
	// Ended: the next date is after the end.
	in := f.weekly(3)
	in.EndsOn = opt(*date("2026-11-20"))
	e := f.create(in)
	f.pay(e.ID, "2026-11-18")
	if got := f.get(e.ID); !got.Ended || got.NextDueOn != "2026-11-25" {
		t.Fatalf("ended: %+v", got)
	}
	conflict(t, "ended", pay(e.ID, "2026-11-25"), ledger.PocketEnded)
	_, err = f.svc.Skip(f.ctx, o, f.hh, e.ID, day("2026-11-25"))
	conflict(t, "skip ended", err, ledger.PocketEnded)
	// The wallet is no longer a child's (the owner gave it to an adult).
	w := f.create(f.weekly(3))
	exec(t, f.st, "UPDATE accounts SET owner_member_id = $1 WHERE id = $2", f.member["adult"], f.kidCash)
	field(t, "not a child's", pay(w.ID, "2026-11-18"), "toAccountId", ledger.ReasonNotChild)
	if got := f.get(w.ID); got.ChildMemberID != nil {
		t.Fatalf("childMemberId of an adult's wallet: %+v", got)
	}
	exec(t, f.st, "UPDATE accounts SET owner_member_id = $1 WHERE id = $2", f.member["child"], f.kidCash)
	// An archived wallet: the ledger refuses.
	exec(t, f.st, "UPDATE accounts SET archived_at = now() WHERE id = $1", f.kidCash)
	is(t, "archived wallet", pay(w.ID, "2026-11-18"), access.ErrArchived)
	exec(t, f.st, "UPDATE accounts SET archived_at = NULL WHERE id = $1", f.kidCash)
	if n := f.transfers(f.kidCash); n != 1 {
		t.Fatalf("refusals wrote transfers: %d", n)
	}
	// A virtual child: paid, but nobody to tell.
	v := f.create(pocket.Input{AccountID: &f.cash, ToAccountID: &f.virtualCash, AmountMinor: ptr(int64(100)), Frequency: ptr("weekly"), Weekday: opt(int32(3))})
	before := f.notices("pocket_money")
	if p := f.pay(v.ID, "2026-11-18"); !p.Created {
		t.Fatalf("virtual pay: %+v", p)
	}
	if f.notices("pocket_money") != before {
		t.Fatal("a virtual child was notified")
	}
}

func TestSkipIsIdempotent(t *testing.T) {
	f := newFx(t)
	o := f.user["owner"]
	r := f.create(f.monthly(18))
	for range 3 {
		s, err := f.svc.Skip(f.ctx, o, f.hh, r.ID, day("2026-11-18"))
		if err != nil || s.NextDueOn != "2026-12-18" {
			t.Fatalf("skip: %v %+v", err, s)
		}
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM audit_log WHERE action = 'pocket_money_rule.skip' AND entity_id = $1", r.ID); n != 1 {
		t.Fatalf("skip audited %d times", n)
	}
	if f.transfers(f.kidCash) != 0 {
		t.Fatal("skip wrote a transfer")
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM pocket_money_payments WHERE rule_id = $1 AND due_on = '2026-11-18' AND transaction_id IS NULL", r.ID); n != 1 {
		t.Fatal("the skipped date is not recorded as handled")
	}
}

// Monthly due dates across month lengths: the day is 1..28, so it exists in
// every month and never drifts (February of a common and a leap year).
func TestMonthlyAcrossMonthLengths(t *testing.T) {
	f := newFx(t)
	r := f.create(f.monthly(28))
	want := []string{"2026-11-28", "2026-12-28", "2027-01-28", "2027-02-28", "2027-03-28", "2027-04-28"}
	for i, due := range want[:len(want)-1] {
		p := f.pay(r.ID, due)
		if p.Rule.NextDueOn != want[i+1] {
			t.Fatalf("after %s: %+v", due, p.Rule)
		}
	}
	// Day 1 starting on the 31st of a month: the 1st of the next.
	f.now = time.Date(2027, 12, 31, 5, 0, 0, 0, time.UTC)
	m := f.create(f.monthly(1))
	if m.NextDueOn != "2028-01-01" {
		t.Fatalf("day 1 from 31 December: %+v", m)
	}
	// Leap February.
	f.now = time.Date(2028, 2, 27, 5, 0, 0, 0, time.UTC)
	l := f.create(f.monthly(28))
	if p := f.pay(l.ID, "2028-02-28"); p.Rule.NextDueOn != "2028-03-28" {
		t.Fatalf("leap: %+v", p.Rule)
	}
}

func TestUpdateMovesDueDate(t *testing.T) {
	f := newFx(t)
	o := f.user["owner"]
	upd := func(id int64, in pocket.Input) pocket.Rule {
		t.Helper()
		r, err := f.svc.Update(f.ctx, o, f.hh, id, in)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	// Weekly Wednesday, paid today: moving to Friday keeps this week paid.
	r := f.create(f.weekly(3))
	f.pay(r.ID, "2026-11-18")
	if got := upd(r.ID, pocket.Input{Weekday: opt(int32(5))}); got.NextDueOn != "2026-11-27" {
		t.Fatalf("to Friday after paying: %+v", got)
	}
	// Unpaid, to Monday: within its own week — but this week's Monday is
	// before the rule started (today), so the next Monday.
	u := f.create(f.weekly(5)) // Friday 20th
	if got := upd(u.ID, pocket.Input{Weekday: opt(int32(1))}); got.NextDueOn != "2026-11-23" {
		t.Fatalf("to Monday: %+v", got)
	}
	// A rule that started earlier moves within its week, into the past: due now.
	b := func() pocket.Input { in := f.weekly(5); in.StartsOn = date("2026-11-01"); return in }()
	bb := f.create(b)
	if got := upd(bb.ID, pocket.Input{Weekday: opt(int32(1))}); got.NextDueOn != "2026-11-16" {
		t.Fatalf("to Monday, started earlier: %+v", got)
	}
	// Another frequency: the first date on or after today.
	if got := upd(u.ID, pocket.Input{Frequency: ptr("monthly"), DayOfMonth: opt(int32(10))}); got.NextDueOn != "2026-12-10" || got.Weekday != nil {
		t.Fatalf("to monthly: %+v", got)
	}
	// An edit never lands on a date already paid.
	p := f.create(f.monthly(18))
	f.pay(p.ID, "2026-11-18") // next 2026-12-18
	if got := upd(p.ID, pocket.Input{Frequency: ptr("weekly"), Weekday: opt(int32(3))}); got.NextDueOn != "2026-11-25" {
		t.Fatalf("weekly after a monthly payment today: %+v", got)
	}
	// Resumed after a long pause: the stopped periods are not asked for.
	z := f.create(f.weekly(3))
	upd(z.ID, pocket.Input{Paused: ptr(true)})
	f.now = f.now.AddDate(0, 0, 30) // Friday 18 December
	if got := upd(z.ID, pocket.Input{Paused: ptr(false)}); got.Paused || got.NextDueOn != "2026-12-23" {
		t.Fatalf("resumed: %+v", got)
	}
	// Amount, note, end and the accounts change; the currency cannot.
	got := upd(z.ID, pocket.Input{AmountMinor: ptr(int64(7_000_000)), Note: ptr("koʻpaydi"), EndsOn: opt(*date("2027-06-01")), AccountID: &f.cash})
	if got.AmountMinor != 7_000_000 || got.Note != "koʻpaydi" || got.EndsOn == nil || got.AccountID != f.cash {
		t.Fatalf("edit: %+v", got)
	}
	if got := upd(z.ID, pocket.Input{EndsOn: null[utility.Date]()}); got.EndsOn != nil {
		t.Fatalf("end cleared: %+v", got)
	}
	_, err := f.svc.Update(f.ctx, o, f.hh, z.ID, pocket.Input{ToAccountID: &f.kidUSD})
	is(t, "another currency", err, access.ErrCurrencyMismatch)
	_, err = f.svc.Update(f.ctx, o, f.hh, z.ID, pocket.Input{ToAccountID: &f.adultCash})
	field(t, "adult's wallet", err, "toAccountId", pocket.ReasonNotChild)
	_, err = f.svc.Update(f.ctx, o, f.hh, z.ID, pocket.Input{AccountID: &f.kidCash})
	field(t, "wallet to itself", err, "toAccountId", pocket.ReasonSameAccount)
	_, err = f.svc.Update(f.ctx, o, f.hh, z.ID, pocket.Input{Weekday: opt(int32(0))})
	field(t, "weekday 0", err, "weekday", access.ReasonOutOfRange)
	if n := scalar(t, f.st, "SELECT count(*) FROM audit_log WHERE action = 'pocket_money_rule.update' AND entity_id = $1", z.ID); n != 4 {
		t.Fatalf("updates audited %d times", n)
	}
}

// A rule left alone stays on its old due date; «Faqat oxirgisini oʻtkazish»
// pays only the latest date up to today and skips the earlier ones, in one
// transaction.
func TestPayLatest(t *testing.T) {
	f := newFx(t) // Wednesday 18 November
	o := f.user["owner"]
	r := f.create(f.weekly(3))
	if r.DueCount != 1 || r.LatestDueOn == nil || *r.LatestDueOn != "2026-11-18" {
		t.Fatalf("due today: %+v", r)
	}
	if up := f.create(f.weekly(5)); up.DueCount != 0 || up.LatestDueOn != nil {
		t.Fatalf("not due yet: %+v", up)
	}
	f.now = wednesday.AddDate(0, 0, 21) // Wednesday 9 December, nothing paid
	got := f.get(r.ID)
	if got.NextDueOn != "2026-11-18" || got.DueCount != 4 || got.LatestDueOn == nil || *got.LatestDueOn != "2026-12-09" {
		t.Fatalf("behind: %+v", got)
	}
	list, err := f.svc.List(f.ctx, f.user["viewer"], f.hh, false)
	if err != nil || len(list) != 2 || list[0].ID != r.ID || list[0].DueCount != 4 {
		t.Fatalf("list: %v %+v", err, list)
	}

	// Without the flag a later date is refused, as before.
	_, err = f.svc.Pay(f.ctx, o, f.hh, r.ID, day("2026-12-09"), ledger.SourceApp)
	conflict(t, "a later date without skipEarlier", err, ledger.PocketMoved)
	// Not after today; only a date of the schedule; owner and adult only.
	_, err = f.svc.PayLatest(f.ctx, o, f.hh, r.ID, day("2026-12-16"), ledger.SourceApp)
	field(t, "a future date", err, "dueOn", access.ReasonOutOfRange)
	_, err = f.svc.PayLatest(f.ctx, o, f.hh, r.ID, day("2026-12-08"), ledger.SourceApp)
	conflict(t, "a date off the schedule", err, ledger.PocketMoved)
	for _, role := range []string{"proxy", "viewer", "child"} {
		_, err = f.svc.PayLatest(f.ctx, f.user[role], f.hh, r.ID, day("2026-12-09"), ledger.SourceApp)
		is(t, role, err, access.ErrForbidden)
	}
	_, err = f.svc.PayLatest(f.ctx, f.otherUser, f.hh, r.ID, day("2026-12-09"), ledger.SourceApp)
	is(t, "another household", err, access.ErrNotFound)
	// A payment the ledger refuses skips nothing.
	exec(t, f.st, "UPDATE accounts SET archived_at = now() WHERE id = $1", f.card)
	_, err = f.svc.PayLatest(f.ctx, o, f.hh, r.ID, day("2026-12-09"), ledger.SourceApp)
	is(t, "archived source", err, access.ErrArchived)
	if n := scalar(t, f.st, "SELECT count(*) FROM pocket_money_payments WHERE rule_id = $1", r.ID); n != 0 || f.get(r.ID).NextDueOn != "2026-11-18" {
		t.Fatalf("a refused payment skipped: %d handled", n)
	}
	exec(t, f.st, "UPDATE accounts SET archived_at = NULL WHERE id = $1", f.card)

	p, err := f.svc.PayLatest(f.ctx, o, f.hh, r.ID, day("2026-12-09"), ledger.SourceBot)
	if err != nil || !p.Created || p.Skipped != 3 || p.Rule.NextDueOn != "2026-12-16" || p.Rule.DueCount != 0 ||
		p.Rule.LatestDueOn != nil || p.Rule.LastPaidOn == nil || *p.Rule.LastPaidOn != "2026-12-09" || p.Transaction.AmountMinor != 5_000_000 {
		t.Fatalf("pay latest: %v %+v", err, p)
	}
	if f.transfers(f.kidCash) != 1 || f.notices("pocket_money") != 1 {
		t.Fatalf("transfers %d, notices %d", f.transfers(f.kidCash), f.notices("pocket_money"))
	}
	if n := scalar(t, f.st, `SELECT count(*) FROM pocket_money_payments WHERE rule_id = $1 AND transaction_id IS NULL
		AND due_on IN ('2026-11-18', '2026-11-25', '2026-12-02')`, r.ID); n != 3 {
		t.Fatalf("skipped dates: %d", n)
	}
	if n := scalar(t, f.st, `SELECT count(*) FROM audit_log WHERE household_id = $1 AND action = 'pocket_money_rule.skip' AND entity_id = $2
		AND before->>'nextDueOn' = '2026-11-18' AND after->>'nextDueOn' = '2026-12-09' AND (after->>'skipped')::int = 3`, f.hh, r.ID); n != 1 {
		t.Fatal("the skip is not audited")
	}
	// A second tap: the same transfer, nothing skipped; a skipped date stays closed.
	again, err := f.svc.PayLatest(f.ctx, o, f.hh, r.ID, day("2026-12-09"), ledger.SourceApp)
	if err != nil || again.Created || again.Skipped != 0 || again.Transaction.ID != p.Transaction.ID || f.transfers(f.kidCash) != 1 {
		t.Fatalf("again: %v %+v", err, again)
	}
	_, err = f.svc.Pay(f.ctx, o, f.hh, r.ID, day("2026-11-25"), ledger.SourceApp)
	conflict(t, "a skipped date", err, ledger.PocketMoved)
	// The flag on the rule's own due date pays just it.
	f.now = wednesday.AddDate(0, 0, 28)
	if p := f.must(f.svc.PayLatest(f.ctx, o, f.hh, r.ID, day("2026-12-16"), ledger.SourceApp)); !p.Created || p.Skipped != 0 {
		t.Fatalf("on the due date: %+v", p)
	}
}

// An ending rule counts and pays no date after its end; a paused one counts
// none and pays none.
func TestPayLatestEndsAndPauses(t *testing.T) {
	f := newFx(t)
	o := f.user["owner"]
	in := f.weekly(3)
	in.EndsOn = opt(*date("2026-12-01"))
	r := f.create(in)
	paused := f.create(f.monthly(18))
	if _, err := f.svc.Update(f.ctx, o, f.hh, paused.ID, pocket.Input{Paused: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	f.now = wednesday.AddDate(0, 0, 21)
	if got := f.get(r.ID); got.DueCount != 2 || got.LatestDueOn == nil || *got.LatestDueOn != "2026-11-25" {
		t.Fatalf("ending rule: %+v", got)
	}
	_, err := f.svc.PayLatest(f.ctx, o, f.hh, r.ID, day("2026-12-02"), ledger.SourceApp)
	conflict(t, "after the end", err, ledger.PocketEnded)
	p := f.must(f.svc.PayLatest(f.ctx, o, f.hh, r.ID, day("2026-11-25"), ledger.SourceApp))
	if p.Skipped != 1 || !p.Rule.Ended || p.Rule.DueCount != 0 {
		t.Fatalf("last before the end: %+v", p)
	}
	if got := f.get(paused.ID); got.DueCount != 0 || got.LatestDueOn != nil {
		t.Fatalf("paused: %+v", got)
	}
	_, err = f.svc.PayLatest(f.ctx, o, f.hh, paused.ID, day("2026-12-18"), ledger.SourceApp)
	conflict(t, "paused", err, ledger.PocketPaused)
}
