package circle

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/notify"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/planning"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/utility"
)

// shared is the xonadonlararo kommunal fixture: households A (the parents,
// owner of the services), B (the child's family) in one circle, and C
// outside it. A has two services, Gaz (shared) and Elektr (never shared),
// and two readings of Gaz. The clock is fixed on 5 November (Gaz's billing
// day) after the reminder hour.
type shared struct {
	*fam
	circle     int64
	gas, power int64
	util       *utility.Service
	memberA    int64
	clock      time.Time
	periodNov  time.Time
	periodOct  time.Time
	periodSept time.Time
	cashB      int64
}

func newShared(t *testing.T) *shared {
	t.Helper()
	f := newFam(t, "A", "B", "C")
	loc, err := time.LoadLocation("Asia/Tashkent")
	if err != nil {
		t.Fatal(err)
	}
	s := &shared{fam: f, clock: time.Date(2026, 11, 5, 9, 30, 0, 0, loc)}
	now := func() time.Time { return s.clock }
	f.svc.Now = now
	s.util = &utility.Service{Store: f.st, Now: now}
	s.circle = f.circle("A", "B")
	a := f.hh["A"]
	s.memberA = q(t, f.st, "SELECT id FROM memberships WHERE household_id = $1 AND user_id = $2", a, f.owner["A"])
	prop := q(t, f.st, "INSERT INTO properties (household_id, name, kind) VALUES ($1, 'Hovli', 'house') RETURNING id", a)
	s.gas = q(t, f.st, `INSERT INTO utility_services (household_id, property_id, kind, name, provider, account_number, unit, has_meter,
		tariff, currency, billing_day) VALUES ($1, $2, 'gas', 'Gaz', 'Hududgaz', '12 3456-7890', 'm3', true,
		'[{"upTo": null, "priceMinor": 100000}]', 'UZS', 5) RETURNING id`, a, prop)
	s.power = q(t, f.st, `INSERT INTO utility_services (household_id, property_id, kind, name, account_number, unit, has_meter,
		currency, billing_day) VALUES ($1, $2, 'electricity', 'Elektr', '555', 'kwh', true, 'UZS', 5) RETURNING id`, a, prop)
	for _, r := range []struct {
		on    string
		value string
	}{{"2026-10-01", "100"}, {"2026-11-01", "130.5"}} {
		q(t, f.st, `INSERT INTO meter_readings (household_id, service_id, reading_on, value, photo_file_id, created_by)
			VALUES ($1, $2, $3, $4, 'AgACsecretphoto', $5) RETURNING id`, a, s.gas, r.on, r.value, s.memberA)
	}
	s.periodNov = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	s.periodOct = s.periodNov.AddDate(0, -1, 0)
	s.periodSept = s.periodNov.AddDate(0, -2, 0)
	s.cashB = cashOf(t, f.st, f.hh["B"])
	return s
}

// parentsHelp counts household's «Ota-onaga yordam» categories (and returns the id of one).
func (s *shared) parentsHelp(household int64) (n, id int64) {
	s.t.Helper()
	if err := s.st.Pool.QueryRow(context.Background(), `SELECT count(*), COALESCE(max(id), 0) FROM categories
		WHERE household_id = $1 AND system_key = $2 AND name = 'Ota-onaga yordam' AND kind = 'expense'`,
		household, ParentsHelpKey).Scan(&n, &id); err != nil {
		s.t.Fatal(err)
	}
	return n, id
}

func (s *shared) share(service int64) ServiceShare {
	s.t.Helper()
	out, err := s.svc.ShareService(context.Background(), s.owner["A"], s.hh["A"], service, s.circle, nil)
	if err != nil {
		s.t.Fatalf("share: %v", err)
	}
	return out
}

func (s *shared) list(user int64) []SharedUtility {
	s.t.Helper()
	return s.listAll(user).Items
}

func (s *shared) listAll(user int64) SharedUtilities {
	s.t.Helper()
	out, err := s.svc.ListSharedUtilities(context.Background(), user, s.circle)
	if err != nil {
		s.t.Fatalf("list: %v", err)
	}
	return out
}

func (s *shared) pay(shareID, amount int64) UtilityPayment {
	s.t.Helper()
	p, created, err := s.svc.PaySharedUtility(context.Background(), s.owner["B"], s.circle, shareID, UtilityPaymentCreate{
		FromHouseholdID: s.hh["B"], AmountMinor: amount, AccountID: s.cashB, Note: "noyabr uchun",
	})
	if err != nil || !created {
		s.t.Fatalf("pay: %v (created %v)", err, created)
	}
	return p
}

func (s *shared) decide(p UtilityPayment, accept bool) (UtilityPayment, error) {
	v := p.UpdatedAt
	return s.svc.ConfirmUtilityPayment(context.Background(), s.owner["A"], s.circle, p.ID, UtilityDecision{Accept: accept, Version: &v})
}

func (s *shared) status() utility.UtilityStatus {
	s.t.Helper()
	svc, err := s.util.GetService(context.Background(), s.owner["A"], s.hh["A"], s.gas)
	if err != nil {
		s.t.Fatalf("get service: %v", err)
	}
	return svc.Status
}

// TestSharedUtilityFlow: A shares Gaz, B sees only what the contract allows,
// pays November — one expense in B's ledger, nothing in A's — A confirms and
// the month counts as paid in A's status and in the circle.
func TestSharedUtilityFlow(t *testing.T) {
	s := newShared(t)
	ctx := context.Background()
	if got := s.list(s.owner["B"]); len(got) != 0 {
		t.Fatalf("nothing shared yet: %+v", got)
	}
	sh := s.share(s.gas)
	if !sh.Shared || sh.ShareID == nil || sh.CircleID != s.circle || sh.Label != "Oila A" || len(sh.Payments) != 0 {
		t.Fatalf("share: %+v", sh)
	}
	if again := s.share(s.gas); again.ShareID == nil || *again.ShareID != *sh.ShareID {
		t.Fatalf("sharing twice: %+v vs %+v", again, sh)
	}

	items := s.list(s.owner["B"])
	if len(items) != 1 {
		t.Fatalf("B sees %d shared services, want 1 (Elektr is not shared): %+v", len(items), items)
	}
	g := items[0]
	if g.ID != *sh.ShareID || g.HouseholdID != s.hh["A"] || g.HouseholdLabel != "Oila A" || g.IsMine || g.Kind != "gas" ||
		g.Name != "Gaz" || g.PropertyName != "Hovli" || g.AccountLast4 == nil || *g.AccountLast4 != "7890" ||
		g.Currency != "UZS" || g.BillingDay == nil || *g.BillingDay != 5 || g.Period != "2026-11" || g.PeriodPaid {
		t.Fatalf("shared service: %+v", g)
	}
	// 30.5 m³ over 31 days at 1 000 soʻm (100 000 tiyin) a unit.
	if g.ExpectedCostMinor == nil || *g.ExpectedCostMinor != 3_050_000 {
		t.Fatalf("expected cost: %v", g.ExpectedCostMinor)
	}
	// Exactly the contract's fields: no readings, photos, tariff, provider,
	// full account number, the household's own name or members.
	b, _ := json.Marshal(g)
	var keys map[string]any
	if err := json.Unmarshal(b, &keys); err != nil {
		t.Fatal(err)
	}
	var names []string
	for k := range keys {
		names = append(names, k)
	}
	slices.Sort(names)
	want := []string{"accountLast4", "billingDay", "currency", "expectedCostMinor", "householdId", "householdLabel", "id",
		"isMine", "kind", "name", "payments", "period", "periodPaid", "propertyName"}
	if !slices.Equal(names, want) {
		t.Fatalf("fields %v, want %v", names, want)
	}
	for _, leak := range []string{"maxfiy", "Hududgaz", "3456", "AgAC", "130.5", "Elektr", "Ega"} {
		if strings.Contains(string(b), leak) {
			t.Fatalf("the circle sees %q: %s", leak, b)
		}
	}
	// A sees its own share as its own.
	if mine := s.list(s.owner["A"]); len(mine) != 1 || !mine[0].IsMine {
		t.Fatalf("A's view: %+v", mine)
	}

	// «Ota-onaga yordam» is opened in B on its first payment, not before.
	if n, _ := s.parentsHelp(s.hh["B"]); n != 0 {
		t.Fatalf("B has %d «Ota-onaga yordam» before paying", n)
	}
	p := s.pay(g.ID, 3_050_000)
	n, categoryB := s.parentsHelp(s.hh["B"])
	if n != 1 {
		t.Fatalf("B has %d «Ota-onaga yordam» after paying", n)
	}
	if p.ConfirmStatus != StatusPending || p.PayerHouseholdID != s.hh["B"] || p.PayerLabel != "Oila B" || !p.IsMine ||
		p.TransactionID == nil || p.Period != "2026-11" || p.PaidOn.Format(time.DateOnly) != "2026-11-05" ||
		p.CreatedByName != "Ega" || p.CanConfirm || p.Note != "noyabr uchun" {
		t.Fatalf("payment: %+v", p)
	}
	// One expense in B's ledger, under «Ota-onaga yordam»; nothing in A's.
	if n := count(t, s.st, "SELECT count(*) FROM transactions WHERE household_id = $1", s.hh["B"]); n != 1 {
		t.Fatalf("B has %d transactions, want 1", n)
	}
	var typ, note string
	var cat, amount int64
	if err := s.st.Pool.QueryRow(ctx, `SELECT type, category_id, amount_minor, note FROM transactions WHERE id = $1`, *p.TransactionID).
		Scan(&typ, &cat, &amount, &note); err != nil {
		t.Fatal(err)
	}
	if typ != ledger.TypeExpense || cat != categoryB || amount != 3_050_000 || note != "Gaz · Oila A: noyabr uchun" {
		t.Fatalf("B's expense: %s %d %d %q", typ, cat, amount, note)
	}
	if n := count(t, s.st, "SELECT count(*) FROM transactions WHERE household_id = $1", s.hh["A"]); n != 0 {
		t.Fatalf("A's ledger was written: %d transactions", n)
	}
	// A is asked to confirm (through the system step), B is not told anything.
	var hh, user int64
	var payload []byte
	if n := count(t, s.st, `SELECT count(*) FROM notifications WHERE (payload->>'paymentId')::bigint = $1`, p.ID); n != 1 {
		t.Fatalf("%d notices about the payment, want 1 (A's owner)", n)
	}
	if err := s.st.Pool.QueryRow(ctx, `SELECT household_id, user_id, payload FROM notifications
		WHERE kind = $1 AND (payload->>'paymentId')::bigint = $2`,
		notify.KindCircleUtilityPayment, p.ID).Scan(&hh, &user, &payload); err != nil {
		t.Fatal(err)
	}
	if hh != s.hh["A"] || user != s.owner["A"] {
		t.Fatalf("request went to household %d user %d", hh, user)
	}
	var pl notify.CircleUtilityPaymentPayload
	if err := json.Unmarshal(payload, &pl); err != nil {
		t.Fatal(err)
	}
	if pl.PaymentID != p.ID || pl.ServiceName != "Gaz" || pl.PayerLabel != "Oila B" || pl.RecipientLabel != "Oila A" ||
		pl.Period != "2026-11" || pl.AmountMinor != 3_050_000 || pl.Version != p.Version() || pl.CreatedByName != "Ega" {
		t.Fatalf("payload: %+v", pl)
	}
	if strings.Contains(string(payload), "maxfiy") {
		t.Fatalf("the payload names a household: %s", payload)
	}
	// Pending: A's month is not paid yet.
	if st := s.status(); st.SharedPaidThisMonthMinor != 0 || st.PaidThisMonthMinor != 0 {
		t.Fatalf("pending counted: %+v", st)
	}

	// A sees it on the service, can confirm; B cannot.
	shares, err := s.svc.ListServiceShares(ctx, s.owner["A"], s.hh["A"], s.gas)
	if err != nil {
		t.Fatal(err)
	}
	if len(shares) != 1 || len(shares[0].Payments) != 1 || !shares[0].Payments[0].CanConfirm || shares[0].Payments[0].IsMine ||
		shares[0].Payments[0].TransactionID != nil || shares[0].Payments[0].PayerLabel != "Oila B" {
		t.Fatalf("A's service shares: %+v", shares)
	}
	v := p.UpdatedAt
	_, err = s.svc.ConfirmUtilityPayment(ctx, s.owner["B"], s.circle, p.ID, UtilityDecision{Accept: true, Version: &v})
	wantErr(t, "the payer confirms", err, access.ErrForbidden)
	stale := p.UpdatedAt.Add(-time.Second)
	_, err = s.svc.ConfirmUtilityPayment(ctx, s.owner["A"], s.circle, p.ID, UtilityDecision{Accept: true, Version: &stale})
	wantErr(t, "a stale version", err, access.ErrConflict)

	done, err := s.decide(p, true)
	if err != nil || done.ConfirmStatus != StatusConfirmed || done.CanConfirm {
		t.Fatalf("confirm: %+v %v", done, err)
	}
	_, err = s.decide(p, false)
	wantErr(t, "deciding twice", err, access.ErrConflict)
	if st := s.status(); st.SharedPaidThisMonthMinor != 3_050_000 || st.PaidThisMonthMinor != 0 {
		t.Fatalf("A's status after confirming: %+v", st)
	}
	if n := count(t, s.st, "SELECT count(*) FROM transactions WHERE household_id = $1", s.hh["A"]); n != 0 {
		t.Fatalf("confirming wrote A's ledger: %d", n)
	}
	items = s.list(s.owner["B"])
	if !items[0].PeriodPaid || len(items[0].Payments) != 1 || items[0].Payments[0].ConfirmStatus != StatusConfirmed {
		t.Fatalf("B's view after confirming: %+v", items[0])
	}
	// The rejection notice kind was not used.
	if n := count(t, s.st, "SELECT count(*) FROM notifications WHERE kind = $1 AND (payload->>'paymentId')::bigint = $2",
		notify.KindCircleUtilityPaymentRejected, p.ID); n != 0 {
		t.Fatalf("%d rejection notices", n)
	}
}

// TestSharedUtilityPrivacy: outside the circle, after unsharing, for another
// household's ids and for the roles without circles everything is 404 (403 on
// the service household's own settings).
func TestSharedUtilityPrivacy(t *testing.T) {
	s := newShared(t)
	ctx := context.Background()
	sh := s.share(s.gas)
	shareID := *sh.ShareID
	p := s.pay(shareID, 100_000)

	// C is in no circle with A.
	_, err := s.svc.ListSharedUtilities(ctx, s.owner["C"], s.circle)
	wantErr(t, "outsider lists", err, access.ErrNotFound)
	_, _, err = s.svc.PaySharedUtility(ctx, s.owner["C"], s.circle, shareID, UtilityPaymentCreate{
		FromHouseholdID: s.hh["C"], AmountMinor: 1, AccountID: cashOf(t, s.st, s.hh["C"]),
	})
	wantErr(t, "outsider pays", err, access.ErrNotFound)
	v := p.UpdatedAt
	_, err = s.svc.ConfirmUtilityPayment(ctx, s.owner["C"], s.circle, p.ID, UtilityDecision{Accept: true, Version: &v})
	wantErr(t, "outsider confirms", err, access.ErrNotFound)

	// B reaches nothing of A's household directly.
	_, err = s.util.GetService(ctx, s.owner["B"], s.hh["A"], s.gas)
	wantErr(t, "B reads A's service", err, access.ErrNotFound)
	_, err = s.util.ListReadings(ctx, s.owner["B"], s.hh["A"], s.gas, 10)
	wantErr(t, "B reads A's readings", err, access.ErrNotFound)
	_, err = s.svc.ListServiceShares(ctx, s.owner["B"], s.hh["A"], s.gas)
	wantErr(t, "B reads A's sharing", err, access.ErrNotFound)
	_, err = s.svc.ShareService(ctx, s.owner["B"], s.hh["A"], s.power, s.circle, nil)
	wantErr(t, "B shares A's service", err, access.ErrNotFound)
	err = s.svc.UnshareService(ctx, s.owner["B"], s.hh["A"], s.gas, s.circle)
	wantErr(t, "B unshares A's service", err, access.ErrNotFound)
	// A cannot share another household's service through its own id.
	bProp := q(t, s.st, "INSERT INTO properties (household_id, name) VALUES ($1, 'Kvartira') RETURNING id", s.hh["B"])
	bSvc := q(t, s.st, `INSERT INTO utility_services (household_id, property_id, kind, name, currency) VALUES ($1, $2, 'internet', 'Internet', 'UZS') RETURNING id`, s.hh["B"], bProp)
	_, err = s.svc.ShareService(ctx, s.owner["A"], s.hh["A"], bSvc, s.circle, nil)
	wantErr(t, "A shares B's service", err, access.ErrNotFound)
	// A cannot share with a circle it is not in.
	other, err := s.svc.Create(ctx, s.owner["C"], CreateInput{Name: "Boshqa", HouseholdID: s.hh["C"]})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.svc.ShareService(ctx, s.owner["A"], s.hh["A"], s.gas, other.ID, nil)
	wantErr(t, "a circle A is not in", err, access.ErrNotFound)
	// A share id of this circle under another circle: not found.
	_, _, err = s.svc.PaySharedUtility(ctx, s.owner["C"], other.ID, shareID, UtilityPaymentCreate{
		FromHouseholdID: s.hh["C"], AmountMinor: 1, AccountID: cashOf(t, s.st, s.hh["C"]),
	})
	wantErr(t, "a share of another circle", err, access.ErrNotFound)

	// Roles: B's viewer, proxy and child have no circle; A's viewer and proxy
	// cannot manage sharing (403) but see the confirmed amount in the status.
	for _, role := range []string{access.RoleViewer, access.RoleProxy, access.RoleChild} {
		u := newUser(t, s.st, "B "+role)
		addMember(t, s.st, s.hh["B"], u, role, role)
		_, err := s.svc.ListSharedUtilities(ctx, u, s.circle)
		wantErr(t, role+" lists", err, access.ErrNotFound)
		_, _, err = s.svc.PaySharedUtility(ctx, u, s.circle, shareID, UtilityPaymentCreate{
			FromHouseholdID: s.hh["B"], AmountMinor: 1, AccountID: s.cashB,
		})
		wantErr(t, role+" pays", err, access.ErrNotFound)

		ua := newUser(t, s.st, "A "+role)
		addMember(t, s.st, s.hh["A"], ua, role, role)
		_, err = s.svc.ListServiceShares(ctx, ua, s.hh["A"], s.gas)
		wantErr(t, "A's "+role+" reads sharing", err, access.ErrForbidden)
		_, err = s.svc.ShareService(ctx, ua, s.hh["A"], s.gas, s.circle, nil)
		wantErr(t, "A's "+role+" shares", err, access.ErrForbidden)
		err = s.svc.UnshareService(ctx, ua, s.hh["A"], s.gas, s.circle)
		wantErr(t, "A's "+role+" unshares", err, access.ErrForbidden)
		_, err = s.svc.ConfirmUtilityPayment(ctx, ua, s.circle, p.ID, UtilityDecision{Accept: true})
		wantErr(t, "A's "+role+" confirms", err, access.ErrNotFound)
	}
	// An adult of B pays; an adult of A confirms.
	adultB := newUser(t, s.st, "B adult")
	addMember(t, s.st, s.hh["B"], adultB, access.RoleAdult, "Kelin")
	p2, _, err := s.svc.PaySharedUtility(ctx, adultB, s.circle, shareID, UtilityPaymentCreate{
		FromHouseholdID: s.hh["B"], AmountMinor: 50_000, AccountID: s.cashB,
	})
	if err != nil || p2.CreatedByName != "Kelin" {
		t.Fatalf("adult pays: %+v %v", p2, err)
	}
	adultA := newUser(t, s.st, "A adult")
	addMember(t, s.st, s.hh["A"], adultA, access.RoleAdult, "Ona")
	if _, err := s.svc.ConfirmUtilityPayment(ctx, adultA, s.circle, p2.ID, UtilityDecision{Accept: true}); err != nil {
		t.Fatalf("adult confirms: %v", err)
	}
	viewerA := q(t, s.st, "SELECT user_id FROM memberships WHERE household_id = $1 AND role = 'viewer'", s.hh["A"])
	svc, err := s.util.GetService(ctx, viewerA, s.hh["A"], s.gas)
	if err != nil || svc.Status.SharedPaidThisMonthMinor != 50_000 {
		t.Fatalf("A's viewer status: %+v %v", svc.Status, err)
	}

	// Unsharing hides it at once; the history stays with A.
	if err := s.svc.UnshareService(ctx, s.owner["A"], s.hh["A"], s.gas, s.circle); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.UnshareService(ctx, s.owner["A"], s.hh["A"], s.gas, s.circle); err != nil {
		t.Fatalf("unsharing twice: %v", err)
	}
	if got := s.list(s.owner["B"]); len(got) != 0 {
		t.Fatalf("visible after unsharing: %+v", got)
	}
	_, _, err = s.svc.PaySharedUtility(ctx, s.owner["B"], s.circle, shareID, UtilityPaymentCreate{
		FromHouseholdID: s.hh["B"], AmountMinor: 1, AccountID: s.cashB,
	})
	wantErr(t, "pay after unsharing", err, access.ErrNotFound)
	shares, err := s.svc.ListServiceShares(ctx, s.owner["A"], s.hh["A"], s.gas)
	if err != nil || len(shares) != 1 || shares[0].Shared || len(shares[0].Payments) != 2 {
		t.Fatalf("A after unsharing: %+v %v", shares, err)
	}
	// The pending one can still be decided by A.
	if _, err := s.decide(p, false); err != nil {
		t.Fatalf("deciding after unsharing: %v", err)
	}
	// Sharing again shows it again.
	if again := s.share(s.gas); !again.Shared || *again.ShareID != shareID {
		t.Fatalf("share again: %+v", again)
	}
	if got := s.list(s.owner["B"]); len(got) != 1 {
		t.Fatalf("after sharing again: %+v", got)
	}

	// A household that leaves hides its shares; coming back does not bring
	// them back (they were made in its earlier membership).
	yes := true
	if _, err := s.svc.UpdateHousehold(ctx, s.owner["A"], s.circle, s.hh["B"], HouseholdPatch{IsAdmin: &yes}); err != nil {
		t.Fatal(err)
	}
	if err := s.svc.Leave(ctx, s.owner["A"], s.circle, s.hh["A"]); err != nil {
		t.Fatal(err)
	}
	if got := s.list(s.owner["B"]); len(got) != 0 {
		t.Fatalf("visible after A left: %+v", got)
	}
	s.admin[s.circle] = "B"
	s.join(s.circle, "A")
	if got := s.list(s.owner["B"]); len(got) != 0 {
		t.Fatalf("an old share came back with A: %+v", got)
	}
	shares, err = s.svc.ListServiceShares(ctx, s.owner["A"], s.hh["A"], s.gas)
	if err != nil || len(shares) != 1 || shares[0].Shared {
		t.Fatalf("A after rejoining: %+v %v", shares, err)
	}
}

// TestSharedUtilityRejectAndLimits: a rejection reaches the payer and leaves
// A's month unpaid; validation, the pending limit, idempotency, archived
// services, and the payer deleting its expense.
func TestSharedUtilityRejectAndLimits(t *testing.T) {
	s := newShared(t)
	ctx := context.Background()
	shareID := *s.share(s.gas).ShareID
	p := s.pay(shareID, 200_000)
	got, err := s.decide(p, false)
	if err != nil || got.ConfirmStatus != StatusRejected {
		t.Fatalf("reject: %+v %v", got, err)
	}
	// The rejection goes to B's owner only (the package's tests share the database).
	var hh, user int64
	if err := s.st.Pool.QueryRow(ctx, `SELECT household_id, user_id FROM notifications
		WHERE kind = $1 AND (payload->>'paymentId')::bigint = $2`,
		notify.KindCircleUtilityPaymentRejected, p.ID).Scan(&hh, &user); err != nil {
		t.Fatal(err)
	}
	if hh != s.hh["B"] || user != s.owner["B"] {
		t.Fatalf("rejection went to %d/%d", hh, user)
	}
	if st := s.status(); st.SharedPaidThisMonthMinor != 0 {
		t.Fatalf("a rejected payment counts: %+v", st)
	}
	// The expense stays in B's ledger (B corrects it): the record rule of circles.
	if n := count(t, s.st, "SELECT count(*) FROM transactions WHERE household_id = $1", s.hh["B"]); n != 1 {
		t.Fatalf("B's ledger: %d", n)
	}

	pay := func(in UtilityPaymentCreate) (UtilityPayment, bool, error) {
		if in.FromHouseholdID == 0 {
			in.FromHouseholdID = s.hh["B"]
		}
		if in.AccountID == 0 {
			in.AccountID = s.cashB
		}
		if in.AmountMinor == 0 {
			in.AmountMinor = 1000
		}
		return s.svc.PaySharedUtility(ctx, s.owner["B"], s.circle, shareID, in)
	}
	// Validation.
	_, _, err = s.svc.PaySharedUtility(ctx, s.owner["A"], s.circle, shareID, UtilityPaymentCreate{
		FromHouseholdID: s.hh["A"], AmountMinor: 1000, AccountID: cashOf(t, s.st, s.hh["A"]),
	})
	wantField(t, "own service", err, "fromHouseholdId", ReasonSame)
	_, _, err = pay(UtilityPaymentCreate{FromHouseholdID: s.hh["A"]})
	wantErr(t, "for a household B does not manage", err, access.ErrForbidden)
	_, _, err = pay(UtilityPaymentCreate{Period: &s.periodSept})
	wantField(t, "two months back", err, "period", access.ReasonOutOfRange)
	dec := s.periodNov.AddDate(0, 1, 0)
	_, _, err = pay(UtilityPaymentCreate{Period: &dec})
	wantField(t, "next month", err, "period", access.ReasonOutOfRange)
	tomorrow := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	_, _, err = pay(UtilityPaymentCreate{PaidOn: &tomorrow})
	wantField(t, "paid tomorrow", err, "paidOn", ReasonInFuture)
	_, _, err = pay(UtilityPaymentCreate{AmountMinor: -5})
	wantField(t, "negative amount", err, "amountMinor", access.ReasonOutOfRange)
	_, _, err = pay(UtilityPaymentCreate{AccountID: cashOf(t, s.st, s.hh["A"])})
	wantErr(t, "A's account", err, access.ErrNotFound)
	usd := q(t, s.st, "INSERT INTO accounts (household_id, name, type, currency) VALUES ($1, 'Dollar', 'cash', 'USD') RETURNING id", s.hh["B"])
	_, _, err = pay(UtilityPaymentCreate{AccountID: usd})
	wantErr(t, "a USD account", err, access.ErrCurrencyMismatch)
	foreignCat := categoryOf(t, s.st, s.hh["A"], "food")
	_, _, err = pay(UtilityPaymentCreate{CategoryID: &foreignCat})
	wantErr(t, "A's category", err, access.ErrNotFound)
	if n := count(t, s.st, "SELECT count(*) FROM transactions WHERE household_id = $1", s.hh["B"]); n != 1 {
		t.Fatalf("a refused payment wrote B's ledger: %d", n)
	}

	// October's bill, with B's own category, and idempotent by clientId.
	utilities := categoryOf(t, s.st, s.hh["B"], "utilities")
	key := "6f1c2a4e-8b7d-4c3a-9e5f-0a1b2c3d4e5f"
	oct, created, err := pay(UtilityPaymentCreate{Period: &s.periodOct, CategoryID: &utilities, ClientID: key, AmountMinor: 77_000})
	if err != nil || !created || oct.Period != "2026-10" {
		t.Fatalf("October: %+v %v %v", oct, created, err)
	}
	again, created, err := pay(UtilityPaymentCreate{Period: &s.periodOct, CategoryID: &utilities, ClientID: key, AmountMinor: 77_000})
	if err != nil || created || again.ID != oct.ID {
		t.Fatalf("replay: %+v %v %v", again, created, err)
	}
	_, _, err = pay(UtilityPaymentCreate{ClientID: key, AmountMinor: 78_000})
	wantErr(t, "same key, other amount", err, access.ErrConflict)
	if c := q(t, s.st, "SELECT category_id FROM transactions WHERE id = $1", *oct.TransactionID); c != utilities {
		t.Fatalf("category %d, want %d", c, utilities)
	}

	// B archived «Ota-onaga yordam»: the default is «Kommunal toʻlovlar», and
	// the archived one is not opened again.
	_, help := s.parentsHelp(s.hh["B"])
	if _, err := s.st.Pool.Exec(ctx, "UPDATE categories SET archived_at = now() WHERE id = $1", help); err != nil {
		t.Fatal(err)
	}
	p4, _, err := pay(UtilityPaymentCreate{})
	if err != nil {
		t.Fatal(err)
	}
	if c := q(t, s.st, "SELECT category_id FROM transactions WHERE id = $1", *p4.TransactionID); c != utilities {
		t.Fatalf("default with «Ota-onaga yordam» archived: category %d, want %d", c, utilities)
	}
	if n, _ := s.parentsHelp(s.hh["B"]); n != 1 {
		t.Fatalf("«Ota-onaga yordam» opened again: %d", n)
	}

	// At most MaxPendingUtilityPayments pending from one household (October and p4 are pending).
	for range MaxPendingUtilityPayments - 2 {
		if _, _, err := pay(UtilityPaymentCreate{}); err != nil {
			t.Fatal(err)
		}
	}
	_, _, err = pay(UtilityPaymentCreate{})
	var le *access.LimitError
	if !errors.As(err, &le) || le.Kind != LimitUtilityPaymentsPending {
		t.Fatalf("pending limit: %v", err)
	}

	// The payer deletes its expense: the circle record goes with it.
	l := &ledger.Service{Store: s.st}
	if err := l.DeleteTransaction(ctx, s.owner["B"], s.hh["B"], *oct.TransactionID); err != nil {
		t.Fatal(err)
	}
	if n := count(t, s.st, "SELECT count(*) FROM circle_utility_payments WHERE id = $1", oct.ID); n != 0 {
		t.Fatal("the payment outlived its expense")
	}
	_, err = s.svc.ConfirmUtilityPayment(ctx, s.owner["A"], s.circle, oct.ID, UtilityDecision{Accept: true})
	wantErr(t, "confirming a deleted payment", err, access.ErrNotFound)

	// An archived service disappears from the circle and cannot be paid or shared.
	if _, err := s.st.Pool.Exec(ctx, "UPDATE utility_services SET archived_at = now() WHERE id = $1", s.gas); err != nil {
		t.Fatal(err)
	}
	if got := s.list(s.owner["B"]); len(got) != 0 {
		t.Fatalf("archived service visible: %+v", got)
	}
	_, _, err = pay(UtilityPaymentCreate{})
	wantErr(t, "pay an archived service", err, access.ErrNotFound)
	_, err = s.svc.ShareService(ctx, s.owner["A"], s.hh["A"], s.gas, s.circle, nil)
	var ae *access.ArchivedError
	if !errors.As(err, &ae) || ae.Field != "serviceId" {
		t.Fatalf("share an archived service: %v", err)
	}
}

// TestSharedUtilityReminders: a confirmed payment silences the bill reminder
// of that month; a pending one does not. The scheduler delivers the request
// to A and drops it once decided.
func TestSharedUtilityReminders(t *testing.T) {
	s := newShared(t)
	ctx := context.Background()
	gasShare := *s.share(s.gas).ShareID
	s.share(s.power)
	p := s.pay(gasShare, 1000)
	if _, err := s.decide(p, true); err != nil {
		t.Fatal(err)
	}
	// Elektr: paid by B but still pending.
	var powerShare int64
	for _, it := range s.list(s.owner["B"]) {
		if it.Name == "Elektr" {
			powerShare = it.ID
		}
	}
	s.pay(powerShare, 1000)

	sched := &notify.Scheduler{Store: s.st, Now: func() time.Time { return s.clock }}
	if _, err := sched.EnqueueReminders(ctx); err != nil {
		t.Fatal(err)
	}
	var services []int64
	rows, err := s.st.Pool.Query(ctx, `SELECT (payload->>'serviceId')::bigint FROM notifications WHERE kind = $1 AND household_id = $2`,
		notify.KindUtilityBill, s.hh["A"])
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		services = append(services, id)
	}
	if rows.Err() != nil {
		t.Fatal(rows.Err())
	}
	if !slices.Equal(services, []int64{s.power}) {
		t.Fatalf("bill reminders for %v, want only Elektr %d (Gaz is paid by the circle)", services, s.power)
	}

	// Delivery: the pending Elektr request goes to A's owner; decided, it is dropped.
	rec := &kindRecorder{}
	sched.Notifier = rec
	// Drain everything due (the package's other tests share the database).
	drain := func() {
		t.Helper()
		for range 50 {
			sent, failed, err := sched.Deliver(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if sent+failed == 0 {
				return
			}
		}
	}
	drain()
	if !slices.Contains(rec.kinds, notify.KindCircleUtilityPayment) {
		t.Fatalf("delivered %v", rec.kinds)
	}
	p3 := s.pay(powerShare, 2000)
	if _, err := s.decide(p3, false); err != nil {
		t.Fatal(err)
	}
	rec.kinds = nil
	drain()
	if slices.Contains(rec.kinds, notify.KindCircleUtilityPayment) || !slices.Contains(rec.kinds, notify.KindCircleUtilityPaymentRejected) {
		t.Fatalf("after rejecting delivered %v", rec.kinds)
	}
}

// TestSharedUtilityForecast: the spending forecast reads the bill reminder's
// rule on the user path — a confirmed circle payment closes A's bill for every
// role that reads A's ledger (a viewer sees no raw circle rows), a pending one
// does not.
func TestSharedUtilityForecast(t *testing.T) {
	s := newShared(t)
	ctx := context.Background()
	// From the 7th the month basis gives A (no history) a forecast.
	s.clock = time.Date(2026, 11, 10, 12, 0, 0, 0, s.clock.Location())
	viewer := newUser(t, s.st, "Kuzatuvchi")
	addMember(t, s.st, s.hh["A"], viewer, "viewer", "Kuzatuvchi")
	plan := &planning.Service{Store: s.st, Now: func() time.Time { return s.clock }}
	bills := func(user int64) []int64 {
		t.Helper()
		f, err := plan.Forecast(ctx, user, s.hh["A"])
		if err != nil {
			t.Fatal(err)
		}
		var ids []int64
		for _, c := range f.Currencies {
			for _, p := range c.Upcoming {
				if p.Kind != planning.PaymentUtility || p.DueOn != "2026-11-05" || p.AmountMinor != nil {
					t.Fatalf("payment %+v", p)
				}
				ids = append(ids, p.ID)
			}
		}
		return ids
	}

	p := s.pay(*s.share(s.gas).ShareID, 1000)
	for _, user := range []int64{s.owner["A"], viewer} {
		if got := bills(user); !slices.Equal(got, []int64{s.gas, s.power}) {
			t.Fatalf("pending, user %d: bills %v, want Gaz %d and Elektr %d", user, got, s.gas, s.power)
		}
	}
	if _, err := s.decide(p, true); err != nil {
		t.Fatal(err)
	}
	for _, user := range []int64{s.owner["A"], viewer} {
		if got := bills(user); !slices.Equal(got, []int64{s.power}) {
			t.Fatalf("confirmed, user %d: bills %v, want only Elektr %d", user, got, s.power)
		}
	}
}

type kindRecorder struct{ kinds []string }

func (r *kindRecorder) Enabled() bool { return true }

func (r *kindRecorder) Notify(_ context.Context, n notify.Notification) error {
	r.kinds = append(r.kinds, n.Kind)
	return nil
}

// «Ota-onaga yordam» is opened in the payer's language; once it exists, a
// payer with another language does not rename it.
func TestParentsHelpInPayersLanguage(t *testing.T) {
	s := newShared(t)
	ctx := context.Background()
	if _, err := s.st.Pool.Exec(ctx, "UPDATE users SET locale = 'ru' WHERE id = $1", s.owner["B"]); err != nil {
		t.Fatal(err)
	}
	s.share(s.gas)
	g := s.list(s.owner["B"])[0]
	s.pay(g.ID, 3_050_000)
	name := func() string {
		var n string
		if err := s.st.Pool.QueryRow(ctx, "SELECT name FROM categories WHERE household_id = $1 AND system_key = $2",
			s.hh["B"], ParentsHelpKey).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if got := name(); got != "Помощь родителям" {
		t.Fatalf("opened as %q", got)
	}
	if _, err := s.st.Pool.Exec(ctx, "UPDATE users SET locale = 'uz' WHERE id = $1", s.owner["B"]); err != nil {
		t.Fatal(err)
	}
	s.pay(g.ID, 1_000)
	if got := name(); got != "Помощь родителям" {
		t.Fatalf("renamed by a later payment: %q", got)
	}
}
