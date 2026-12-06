package circle

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

func TestLast4NeverShowsAShortNumber(t *testing.T) {
	for in, want := range map[string]string{"": "", "1234": "", "12-34": "", " 123 ": "", "12345": "2345", "UZ-889012": "9012", "12 3456-7890": "7890"} {
		got := last4(in)
		switch {
		case want == "" && got != nil:
			t.Errorf("last4(%q) = %q, want nothing", in, *got)
		case want != "" && (got == nil || *got != want):
			t.Errorf("last4(%q) = %v, want %q", in, got, want)
		}
	}
}

// TestSharedUtilityNamesAreSnapshots: notices show the service's names as
// they were when B paid — a rename after unsharing never reaches B.
func TestSharedUtilityNamesAreSnapshots(t *testing.T) {
	s := newShared(t)
	ctx := context.Background()
	p := s.pay(*s.share(s.gas).ShareID, 100_000)
	if p.ServiceName != "Gaz" || p.PropertyName != "Hovli" {
		t.Fatalf("snapshot: %+v", p)
	}
	if err := s.svc.UnshareService(ctx, s.owner["A"], s.hh["A"], s.gas, s.circle); err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.Pool.Exec(ctx, "UPDATE utility_services SET name = 'Maxfiy nom' WHERE id = $1", s.gas); err != nil {
		t.Fatal(err)
	}
	if _, err := s.st.Pool.Exec(ctx, "UPDATE properties SET name = 'Maxfiy koʻcha, 7-uy' WHERE household_id = $1", s.hh["A"]); err != nil {
		t.Fatal(err)
	}
	if _, err := s.decide(p, false); err != nil {
		t.Fatal(err)
	}
	var payload []byte
	if err := s.st.Pool.QueryRow(ctx, `SELECT payload FROM notifications WHERE kind = $1 AND (payload->>'paymentId')::bigint = $2`,
		notify.KindCircleUtilityPaymentRejected, p.ID).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), "Maxfiy") || !strings.Contains(string(payload), `"serviceName": "Gaz"`) && !strings.Contains(string(payload), `"serviceName":"Gaz"`) {
		t.Fatalf("the rejection shows the renamed service: %s", payload)
	}
	// B's own record (myOtherPending is for pending ones; the rejected one is in no list of B's now).
	shares, err := s.svc.ListServiceShares(ctx, s.owner["A"], s.hh["A"], s.gas)
	if err != nil || shares[0].Payments[0].ServiceName != "Gaz" {
		t.Fatalf("A's list: %+v %v", shares, err)
	}
}

// TestSharedUtilityExpenseGuard: a proxy of B cannot change or delete the
// expense behind a circle payment; an owner can, and A hears of a confirmed
// payment that disappears and keeps a trace.
func TestSharedUtilityExpenseGuard(t *testing.T) {
	s := newShared(t)
	ctx := context.Background()
	l := &ledger.Service{Store: s.st, Now: func() time.Time { return s.clock }}
	shareID := *s.share(s.gas).ShareID
	p := s.pay(shareID, 300_000)
	if _, err := s.decide(p, true); err != nil {
		t.Fatal(err)
	}
	proxy := newUser(t, s.st, "B proxy")
	addMember(t, s.st, s.hh["B"], proxy, access.RoleProxy, "Yordamchi")
	note := "boshqa"
	_, err := l.UpdateTransaction(ctx, proxy, s.hh["B"], *p.TransactionID, ledger.TransactionPatch{Note: &note})
	wantErr(t, "proxy edits the expense", err, access.ErrForbidden)
	err = l.DeleteTransaction(ctx, proxy, s.hh["B"], *p.TransactionID)
	wantErr(t, "proxy deletes the expense", err, access.ErrForbidden)
	// An unlinked expense of B: the proxy may, as before.
	plain, _, err := l.CreateTransaction(ctx, s.owner["B"], s.hh["B"], ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 500, AccountID: s.cashB, CategoryID: categoryOf(t, s.st, s.hh["B"], "food"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := l.DeleteTransaction(ctx, proxy, s.hh["B"], plain.ID); err != nil {
		t.Fatalf("proxy deletes a plain expense: %v", err)
	}
	if st := s.status(); st.SharedPaidThisMonthMinor != 300_000 {
		t.Fatalf("status before: %+v", st)
	}

	// B's owner deletes it: the payment goes, A is told and keeps a trace.
	if err := l.DeleteTransaction(ctx, s.owner["B"], s.hh["B"], *p.TransactionID); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s.st, "SELECT count(*) FROM circle_utility_payments WHERE id = $1", p.ID); n != 0 {
		t.Fatal("the payment outlived its expense")
	}
	if st := s.status(); st.SharedPaidThisMonthMinor != 0 {
		t.Fatalf("status after: %+v", st)
	}
	var hh, user int64
	var payload []byte
	if err := s.st.Pool.QueryRow(ctx, `SELECT household_id, user_id, payload FROM notifications
		WHERE kind = $1 AND (payload->>'paymentId')::bigint = $2`, notify.KindCircleUtilityPaymentRemoved, p.ID).Scan(&hh, &user, &payload); err != nil {
		t.Fatal(err)
	}
	var pl notify.CircleUtilityPaymentPayload
	if err := json.Unmarshal(payload, &pl); err != nil {
		t.Fatal(err)
	}
	if hh != s.hh["A"] || user != s.owner["A"] || pl.RecipientHouseholdID != s.hh["A"] || pl.PayerLabel != "Oila B" ||
		pl.ServiceName != "Gaz" || pl.Period != "2026-11" || pl.AmountMinor != 300_000 || pl.CircleID != s.circle {
		t.Fatalf("removal notice to %d/%d: %+v", hh, user, pl)
	}
	if strings.Contains(string(payload), "maxfiy") {
		t.Fatalf("the notice names a household: %s", payload)
	}
	if n := count(t, s.st, `SELECT count(*) FROM audit_log WHERE household_id = $1 AND action = 'circle_utility_payment.delete'
		AND entity_id = $2 AND actor_member_id IS NULL`, s.hh["A"], p.ID); n != 1 {
		t.Fatalf("%d traces in A's journal", n)
	}
	// The scheduler delivers it while the payment stays gone. The removal notice is queued by a
	// trigger at the database's own now(), not at the test clock (fixed in November): deliver late
	// enough for both, or the notice is "not due yet" once the real date passes clock + 30 days.
	rec := &kindRecorder{}
	deliverAt := s.clock.Add(time.Hour * 24 * 30)
	if real := testdb.Now(t, s.st).Add(time.Hour); real.After(deliverAt) {
		deliverAt = real
	}
	sched := &notify.Scheduler{Store: s.st, Notifier: rec, Now: func() time.Time { return deliverAt }}
	for range 50 {
		sent, failed, err := sched.Deliver(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if sent+failed == 0 {
			break
		}
	}
	if !slices.Contains(rec.kinds, notify.KindCircleUtilityPaymentRemoved) {
		t.Fatalf("delivered %v", rec.kinds)
	}
}

// TestSharedUtilityOwnPendingAndWithdraw: B sees every pending payment of its
// own (any month, and of shares no longer shown), may withdraw it, and a
// retry after unsharing returns its own record.
func TestSharedUtilityOwnPendingAndWithdraw(t *testing.T) {
	s := newShared(t)
	ctx := context.Background()
	shareID := *s.share(s.gas).ShareID
	key := "7a1c2a4e-8b7d-4c3a-9e5f-0a1b2c3d4e5f"
	octIn := UtilityPaymentCreate{FromHouseholdID: s.hh["B"], AmountMinor: 70_000, AccountID: s.cashB, Period: &s.periodOct, ClientID: key}
	oct, _, err := s.svc.PaySharedUtility(ctx, s.owner["B"], s.circle, shareID, octIn)
	if err != nil {
		t.Fatal(err)
	}
	// Two months later October is neither the current nor the previous month: still listed for B.
	s.clock = s.clock.AddDate(0, 2, 0)
	items := s.list(s.owner["B"])
	if len(items) != 1 || len(items[0].Payments) != 1 || items[0].Payments[0].ID != oct.ID || items[0].Period != "2027-01" {
		t.Fatalf("B's list two months later: %+v", items)
	}
	// …but not for A's circle view (not A's own pending payment).
	if a := s.list(s.owner["A"]); len(a[0].Payments) != 0 {
		t.Fatalf("A's circle view: %+v", a[0].Payments)
	}
	// Withdrawing: not A's, not a decided one.
	err = s.svc.WithdrawUtilityPayment(ctx, s.owner["A"], s.circle, oct.ID)
	wantErr(t, "A withdraws B's payment", err, access.ErrForbidden)

	// A stops sharing: B's pending payment moves to myOtherPending, and B can still withdraw it.
	if err := s.svc.UnshareService(ctx, s.owner["A"], s.hh["A"], s.gas, s.circle); err != nil {
		t.Fatal(err)
	}
	all := s.listAll(s.owner["B"])
	if len(all.Items) != 0 || len(all.MyOtherPending) != 1 || all.MyOtherPending[0].ID != oct.ID || all.MyOtherPending[0].ServiceName != "Gaz" {
		t.Fatalf("B after unsharing: %+v", all)
	}
	if a := s.listAll(s.owner["A"]); len(a.MyOtherPending) != 0 {
		t.Fatalf("A sees B's pending as its own: %+v", a.MyOtherPending)
	}
	// A retry of the same request returns B's own record, not 404.
	again, created, err := s.svc.PaySharedUtility(ctx, s.owner["B"], s.circle, shareID, octIn)
	if err != nil || created || again.ID != oct.ID {
		t.Fatalf("retry after unsharing: %+v %v %v", again, created, err)
	}
	// The same key with another note, account or month is a conflict.
	for what, change := range map[string]func(*UtilityPaymentCreate){
		"note":    func(in *UtilityPaymentCreate) { in.Note = "boshqa" },
		"period":  func(in *UtilityPaymentCreate) { in.Period = &s.periodNov },
		"account": func(in *UtilityPaymentCreate) { in.AccountID = cashOf(t, s.st, s.hh["A"]) },
		"paidOn":  func(in *UtilityPaymentCreate) { d := s.periodOct; in.PaidOn = &d },
	} {
		in := octIn
		change(&in)
		_, _, err := s.svc.PaySharedUtility(ctx, s.owner["B"], s.circle, shareID, in)
		wantErr(t, "same key, other "+what, err, access.ErrConflict)
	}
	if err := s.svc.WithdrawUtilityPayment(ctx, s.owner["B"], s.circle, oct.ID); err != nil {
		t.Fatalf("withdraw: %v", err)
	}
	if all := s.listAll(s.owner["B"]); len(all.MyOtherPending) != 0 {
		t.Fatalf("still pending: %+v", all.MyOtherPending)
	}
	err = s.svc.WithdrawUtilityPayment(ctx, s.owner["B"], s.circle, oct.ID)
	wantErr(t, "withdraw twice", err, access.ErrNotFound)
	// B's expense stays (only the circle record went); A keeps a trace.
	if n := count(t, s.st, "SELECT count(*) FROM transactions WHERE id = $1", *oct.TransactionID); n != 1 {
		t.Fatal("withdrawing deleted B's expense")
	}
	if n := count(t, s.st, `SELECT count(*) FROM audit_log WHERE household_id = $1 AND action = 'circle_utility_payment.delete' AND entity_id = $2`,
		s.hh["A"], oct.ID); n != 1 {
		t.Fatalf("%d traces", n)
	}
	// No removal notice for a payment that was never confirmed.
	if n := count(t, s.st, "SELECT count(*) FROM notifications WHERE kind = $1 AND (payload->>'paymentId')::bigint = $2",
		notify.KindCircleUtilityPaymentRemoved, oct.ID); n != 0 {
		t.Fatalf("%d removal notices for a pending payment", n)
	}

	// A decided one cannot be withdrawn.
	if again := s.share(s.gas); !again.Shared {
		t.Fatal("share again")
	}
	p := s.pay(shareID, 1000)
	if _, err := s.decide(p, true); err != nil {
		t.Fatal(err)
	}
	err = s.svc.WithdrawUtilityPayment(ctx, s.owner["B"], s.circle, p.ID)
	wantErr(t, "withdraw a confirmed one", err, access.ErrConflict)
}

// TestSharedUtilityPaidOnBounds: not in the future, not long before the month it pays.
func TestSharedUtilityPaidOnBounds(t *testing.T) {
	s := newShared(t)
	ctx := context.Background()
	shareID := *s.share(s.gas).ShareID
	pay := func(period, paidOn time.Time) error {
		_, _, err := s.svc.PaySharedUtility(ctx, s.owner["B"], s.circle, shareID, UtilityPaymentCreate{
			FromHouseholdID: s.hh["B"], AmountMinor: 1000, AccountID: s.cashB, Period: &period, PaidOn: &paidOn,
		})
		return err
	}
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }
	wantField(t, "a year ago", pay(s.periodNov, day(2025, 11, 5)), "paidOn", access.ReasonOutOfRange)
	wantField(t, "before October for November", pay(s.periodNov, day(2026, 9, 30)), "paidOn", access.ReasonOutOfRange)
	wantField(t, "before September for October", pay(s.periodOct, day(2026, 8, 31)), "paidOn", access.ReasonOutOfRange)
	wantField(t, "tomorrow", pay(s.periodNov, day(2026, 11, 6)), "paidOn", ReasonInFuture)
	for _, ok := range []struct{ period, on time.Time }{{s.periodNov, day(2026, 10, 1)}, {s.periodOct, day(2026, 9, 1)}, {s.periodOct, day(2026, 11, 5)}} {
		if err := pay(ok.period, ok.on); err != nil {
			t.Fatalf("%v paid on %v: %v", ok.period, ok.on, err)
		}
	}
}

// TestSharedUtilityShowAmount: the owner may keep the expected amount from the circle.
func TestSharedUtilityShowAmount(t *testing.T) {
	s := newShared(t)
	ctx := context.Background()
	no, yes := false, true
	sh, err := s.svc.ShareService(ctx, s.owner["A"], s.hh["A"], s.gas, s.circle, &no)
	if err != nil || !sh.Shared || sh.ShowAmount {
		t.Fatalf("share without the amount: %+v %v", sh, err)
	}
	if items := s.list(s.owner["B"]); items[0].ExpectedCostMinor != nil {
		t.Fatalf("hidden amount shown: %v", *items[0].ExpectedCostMinor)
	}
	if sh, err = s.svc.ShareService(ctx, s.owner["A"], s.hh["A"], s.gas, s.circle, &yes); err != nil || !sh.ShowAmount {
		t.Fatalf("show the amount: %+v %v", sh, err)
	}
	if items := s.list(s.owner["B"]); items[0].ExpectedCostMinor == nil || *items[0].ExpectedCostMinor != 3_050_000 {
		t.Fatalf("amount: %+v", items[0])
	}
	// Sharing again without showAmount keeps it.
	if sh = s.share(s.gas); !sh.ShowAmount {
		t.Fatalf("share again: %+v", sh)
	}
}

// asApp runs sql as the application role for user (what RLS lets through).
func asApp(t *testing.T, st *store.Store, user int64, sql string, args ...any) (int64, error) {
	t.Helper()
	var n int64
	err := st.WithUser(context.Background(), user, func(tx *store.Tx) error {
		tag, err := tx.Raw.Exec(context.Background(), sql, args...)
		n = tag.RowsAffected()
		return err
	})
	return n, err
}

func pgCode(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code
	}
	return ""
}

// TestSharedUtilityPolicies: the database alone, as rozgor_app, keeps the
// rules the API keeps.
func TestSharedUtilityPolicies(t *testing.T) {
	s := newShared(t)
	ctx := context.Background()
	shareID := *s.share(s.gas).ShareID
	p := s.pay(shareID, 1000)

	// B cannot decide its own payment, nor delete a decided one.
	if n, err := asApp(t, s.st, s.owner["B"], "UPDATE circle_utility_payments SET confirm_status = 'confirmed' WHERE id = $1", p.ID); err != nil || n != 0 {
		t.Fatalf("B self-confirms: %d %v", n, err)
	}
	if _, err := s.decide(p, true); err != nil {
		t.Fatal(err)
	}
	if n, err := asApp(t, s.st, s.owner["B"], "DELETE FROM circle_utility_payments WHERE id = $1", p.ID); err != nil || n != 0 {
		t.Fatalf("B deletes a confirmed payment: %d %v", n, err)
	}
	// A cannot decide twice.
	if _, err := asApp(t, s.st, s.owner["A"], "UPDATE circle_utility_payments SET confirm_status = 'rejected' WHERE id = $1", p.ID); pgCode(err) != "42501" {
		t.Fatalf("A re-decides: %v", err)
	}
	// A's viewer reads no raw payment, only the status sum.
	viewer := newUser(t, s.st, "A viewer")
	addMember(t, s.st, s.hh["A"], viewer, access.RoleViewer, "Koʻruvchi")
	var raw int64
	if err := s.st.WithUser(ctx, viewer, func(tx *store.Tx) error {
		return tx.Raw.QueryRow(ctx, "SELECT count(*) FROM circle_utility_payments").Scan(&raw)
	}); err != nil || raw != 0 {
		t.Fatalf("A's viewer reads %d raw payments: %v", raw, err)
	}
	if st, err := s.util.GetService(ctx, viewer, s.hh["A"], s.gas); err != nil || st.Status.SharedPaidThisMonthMinor != 1000 {
		t.Fatalf("A's viewer status: %+v %v", st.Status, err)
	}

	// No payment to a stopped share, even straight into the table.
	if err := s.svc.UnshareService(ctx, s.owner["A"], s.hh["A"], s.gas, s.circle); err != nil {
		t.Fatal(err)
	}
	other, _, err := (&ledger.Service{Store: s.st}).CreateTransaction(ctx, s.owner["B"], s.hh["B"], ledger.NewTransaction{
		Type: ledger.TypeExpense, AmountMinor: 700, AccountID: s.cashB, CategoryID: categoryOf(t, s.st, s.hh["B"], "food"),
	})
	if err != nil {
		t.Fatal(err)
	}
	insert := `INSERT INTO circle_utility_payments (share_id, circle_id, service_household_id, service_id, service_kind,
		service_name, property_name, payer_household_id, period, paid_on, amount_minor, currency, transaction_id, created_by)
		VALUES ($1, $2, $3, $4, 'gas', 'Gaz', 'Hovli', $5, '2026-11-01', '2026-11-05', 700, 'UZS', $6, $7)`
	if _, err := asApp(t, s.st, s.owner["B"], insert, shareID, s.circle, s.hh["A"], s.gas, s.hh["B"], other.ID, s.owner["B"]); pgCode(err) != "42501" {
		t.Fatalf("insert into a stopped share: %v", err)
	}
	// One expense, one payment.
	if _, err := s.st.Pool.Exec(ctx, insert, shareID, s.circle, s.hh["A"], s.gas, s.hh["B"], *p.TransactionID, s.owner["B"]); pgCode(err) != "23505" {
		t.Fatalf("a second payment on one expense: %v", err)
	}
}

// TestSharedUtilityRecipients: notices reach real owners and adults of the
// other household only — not its proxy, viewer or child, not one who left.
func TestSharedUtilityRecipients(t *testing.T) {
	s := newShared(t)
	ctx := context.Background()
	want := []int64{s.owner["A"]}
	for _, role := range []string{access.RoleAdult, access.RoleProxy, access.RoleViewer, access.RoleChild, "left"} {
		u := newUser(t, s.st, "A "+role)
		r := role
		if role == "left" {
			r = access.RoleAdult
		}
		m := addMember(t, s.st, s.hh["A"], u, r, role)
		switch role {
		case access.RoleAdult:
			want = append(want, u)
		case "left":
			if _, err := s.st.Pool.Exec(ctx, "UPDATE memberships SET left_at = now() WHERE id = $1", m); err != nil {
				t.Fatal(err)
			}
		}
	}
	p := s.pay(*s.share(s.gas).ShareID, 1000)
	rows, err := s.st.Pool.Query(ctx, `SELECT user_id FROM notifications WHERE kind = $1 AND (payload->>'paymentId')::bigint = $2 ORDER BY user_id`,
		notify.KindCircleUtilityPayment, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got []int64
	for rows.Next() {
		var u int64
		if err := rows.Scan(&u); err != nil {
			t.Fatal(err)
		}
		got = append(got, u)
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("recipients %v, want %v (owner and the active adult)", got, want)
	}
}
