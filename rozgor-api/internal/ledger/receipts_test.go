package ledger_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/receiptfetch"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/smartentry"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
)

// ── Chekdagi mahsulotlar: storing the lines, isolation, fetching ────────────

const itemsRef = "ZZ000000000001:123:20261114121540:100200300400"

func q(milli int64) *meter.Quantity { v := meter.Quantity(milli); return &v }
func str(s string) *string          { return &s }

// sampleLines: a piece, a weighed line and a discounted line (synthetic).
func sampleLines() []ledger.ReceiptItemInput {
	pct := 12
	return []ledger.ReceiptItemInput{
		{Name: "Non", Quantity: q(2000), TotalMinor: i64(800_000), Unit: str("dona"), VATMinor: i64(85_714), VATPercent: &pct,
			ProductCode: str("01905001001000000"), Barcode: str("4780000000001")},
		{Name: "  Pishloq\t45%  ", Quantity: q(290), TotalMinor: i64(2_348_709), DiscountMinor: 1, Unit: str("kg")},
		{Name: "Tagliklar", Quantity: q(1000), TotalMinor: i64(18_658_991), DiscountMinor: 3_280_009},
	}
}

func (f *fx) receiptExpense(ref string, items []ledger.ReceiptItemInput) ledger.Transaction {
	f.t.Helper()
	return f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 21_807_700, AccountID: f.cash,
		CategoryID: f.cats["food"], ReceiptRef: ref, ReceiptItems: items})
}

func TestReceiptItemsStored(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	before := f.balances()[f.cash]
	tr := f.receiptExpense(itemsRef, sampleLines())
	// Lines are not money: only the amount moved.
	if got := f.balances()[f.cash]; got != before-21_807_700 {
		t.Fatalf("balance %d, want %d", got, before-21_807_700)
	}
	list, err := f.svc.ListReceiptItems(ctx, f.user, f.hh, tr.ID)
	if err != nil {
		t.Fatal(err)
	}
	if list.TransactionID != tr.ID || list.Currency != "UZS" || len(list.Items) != 3 {
		t.Fatalf("list %+v", list)
	}
	a, b, c := list.Items[0], list.Items[1], list.Items[2]
	if a.Position != 1 || a.Name != "Non" || a.Quantity != 2000 || a.UnitPriceMinor != 400_000 || *a.Unit != "dona" ||
		*a.VATMinor != 85_714 || *a.VATPercent != 12 || *a.ProductCode != "01905001001000000" || *a.Barcode != "4780000000001" {
		t.Fatalf("line 1 %+v", a)
	}
	// The name is cleaned like a receipt's; the unit price is total ÷ quantity.
	if b.Position != 2 || b.Name != "Pishloq 45%" || b.Quantity != 290 || b.UnitPriceMinor != 8_098_997 || b.DiscountMinor != 1 ||
		b.VATMinor != nil || b.VATPercent != nil || b.ProductCode != nil || b.Barcode != nil {
		t.Fatalf("line 2 %+v", b)
	}
	if c.Position != 3 || c.TotalMinor != 18_658_991 || c.DiscountMinor != 3_280_009 || c.Unit != nil {
		t.Fatalf("line 3 %+v", c)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM receipt_items WHERE transaction_id = $1 AND household_id = $2 AND currency = 'UZS'", tr.ID, f.hh); n != 3 {
		t.Fatalf("rows %d", n)
	}
	// The audit row of the creation carries the lines.
	var after string
	if err := f.st.Pool.QueryRow(ctx, "SELECT after::text FROM audit_log WHERE action = 'transaction.create' AND entity_id = $1", tr.ID).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(after, `"receiptItems"`) || !strings.Contains(after, "Pishloq 45%") {
		t.Fatalf("audit: %s", after)
	}

	// A plain expense has none (an empty list, not an error).
	plain := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 100, AccountID: f.cash, CategoryID: f.cats["food"]})
	if l, err := f.svc.ListReceiptItems(ctx, f.user, f.hh, plain.ID); err != nil || len(l.Items) != 0 || l.Items == nil {
		t.Fatalf("plain: %+v %v", l, err)
	}

	// Editing the transaction keeps its lines.
	f.update(tr.ID, ledger.TransactionPatch{AmountMinor: i64(21_000_000), Note: str("Korzinka")})
	if l, _ := f.svc.ListReceiptItems(ctx, f.user, f.hh, tr.ID); len(l.Items) != 3 {
		t.Fatalf("after edit: %d lines", len(l.Items))
	}

	// Deleting it keeps a full copy (lines included) in the audit log and
	// removes the lines with it.
	if err := f.svc.DeleteTransaction(ctx, f.user, f.hh, tr.ID); err != nil {
		t.Fatal(err)
	}
	var snap struct {
		Transaction  map[string]any       `json:"transaction"`
		ReceiptItems []ledger.ReceiptItem `json:"receiptItems"`
	}
	var raw []byte
	if err := f.st.Pool.QueryRow(ctx, "SELECT before FROM audit_log WHERE action = 'transaction.delete' AND entity_id = $1", tr.ID).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &snap); err != nil || len(snap.ReceiptItems) != 3 || snap.ReceiptItems[1].Quantity != 290 || snap.Transaction["receiptRef"] != itemsRef {
		t.Fatalf("delete snapshot: %s %v", raw, err)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM receipt_items WHERE transaction_id = $1", tr.ID); n != 0 {
		t.Fatalf("%d lines left after delete", n)
	}
	if _, err := f.svc.ListReceiptItems(ctx, f.user, f.hh, tr.ID); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("deleted: %v", err)
	}
}

func TestReceiptItemsRules(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	fields := func(in ledger.NewTransaction) map[string]string {
		t.Helper()
		_, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, in)
		var ve *access.ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("want a validation error, got %v", err)
		}
		return ve.Fields
	}
	base := ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 100, AccountID: f.cash, CategoryID: f.cats["food"]}

	in := base
	in.ReceiptItems = sampleLines()
	if r := fields(in)["receiptItems"]; r != access.ReasonNotAllowed {
		t.Fatalf("without a receipt: %q", r)
	}
	in.ReceiptRef = itemsRef
	in.ReceiptItems = make([]ledger.ReceiptItemInput, smartentry.MaxReceiptItems+1)
	if r := fields(in)["receiptItems"]; r != access.ReasonOutOfRange {
		t.Fatalf("too many: %q", r)
	}
	pct := 101
	in.ReceiptItems = []ledger.ReceiptItemInput{
		{Name: " \t ", Quantity: q(1000), TotalMinor: i64(1)},
		{Name: strings.Repeat("я", 201), Quantity: q(0), TotalMinor: i64(-1)},
		{Name: "X", TotalMinor: i64(ledger.MaxAmountMinor + 1), DiscountMinor: -1, VATMinor: i64(-1), VATPercent: &pct,
			ProductCode: str("12A"), Barcode: str("12 34"), Unit: str(strings.Repeat("u", 81))},
		{Name: "Y", Quantity: q(1000)},
	}
	got := fields(in)
	want := map[string]string{
		"receiptItems.0.name": "required", "receiptItems.1.name": "too_long", "receiptItems.1.quantity": "out_of_range",
		"receiptItems.1.totalMinor": "out_of_range", "receiptItems.2.quantity": "required", "receiptItems.2.totalMinor": "out_of_range",
		"receiptItems.2.discountMinor": "out_of_range", "receiptItems.2.vatMinor": "out_of_range", "receiptItems.2.vatPercent": "out_of_range",
		"receiptItems.2.productCode": "invalid", "receiptItems.2.barcode": "invalid", "receiptItems.2.unit": "too_long",
		"receiptItems.3.totalMinor": "required",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: got %q, want %q (all: %v)", k, got[k], v, got)
		}
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM transactions WHERE household_id = $1 AND receipt_ref IS NOT NULL", f.hh); n != 0 {
		t.Fatalf("something was written: %d", n)
	}

	// The same clientId again writes no second set of lines.
	in = base
	in.ReceiptRef, in.ReceiptItems, in.ClientID, in.AmountMinor = itemsRef, sampleLines(), "6f1d3c0e-1b2a-4c3d-8e4f-5a6b7c8d9e0f", 21_807_700
	first := f.create(in)
	again, created, err := f.svc.CreateTransaction(ctx, f.user, f.hh, in)
	if err != nil || created || again.ID != first.ID {
		t.Fatalf("repeat: %v %v %d", err, created, again.ID)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM receipt_items WHERE transaction_id = $1", first.ID); n != 3 {
		t.Fatalf("lines after the repeat: %d", n)
	}
}

// Another household never reaches the lines; viewers read them; a child
// reads and writes only its own wallet's.
func TestReceiptItemsIsolation(t *testing.T) {
	f, kidUser, kid, wallet := childFx(t)
	ctx := context.Background()
	tr := f.receiptExpense(itemsRef, sampleLines())

	g := newFixture(t, "UZS") // another household
	if _, err := f.svc.ListReceiptItems(ctx, g.user, f.hh, tr.ID); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("outsider on A: %v", err)
	}
	if _, err := f.svc.ListReceiptItems(ctx, g.user, g.hh, tr.ID); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("outsider via own household: %v", err)
	}
	// Under row-level security the outsider sees no line and cannot add one
	// to A's transaction.
	err := f.st.WithUser(ctx, g.user, func(tx *store.Tx) error {
		var n int64
		if err := tx.Raw.QueryRow(ctx, "SELECT count(*) FROM receipt_items").Scan(&n); err != nil || n != 0 {
			t.Fatalf("outsider sees %d lines (%v)", n, err)
		}
		_, err := tx.Raw.Exec(ctx, `INSERT INTO receipt_items (household_id, transaction_id, position, name, quantity, unit_price_minor, total_minor, currency)
			VALUES ($1, $2, 9, 'x', 1, 1, 1, 'UZS')`, f.hh, tr.ID)
		return err
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("outsider insert: %v", err)
	}
	// Nor can A's owner delete or change a line directly (only with the transaction).
	err = f.st.WithUser(ctx, f.user, func(tx *store.Tx) error {
		_, err := tx.Raw.Exec(ctx, "UPDATE receipt_items SET total_minor = 0 WHERE transaction_id = $1", tr.ID)
		return err
	})
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("owner update: %v", err)
	}

	viewerUser := newUser(t, f.st)
	f.addMember(viewerUser, "viewer")
	if l, err := f.svc.ListReceiptItems(ctx, viewerUser, f.hh, tr.ID); err != nil || len(l.Items) != 3 {
		t.Fatalf("viewer: %+v %v", l, err)
	}

	// The child: the parent's receipt is not in its wallet.
	if _, err := f.svc.ListReceiptItems(ctx, kidUser, f.hh, tr.ID); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("kid on the parent's receipt: %v", err)
	}
	err = f.st.WithUser(ctx, kidUser, func(tx *store.Tx) error {
		var n int64
		err := tx.Raw.QueryRow(ctx, "SELECT count(*) FROM receipt_items").Scan(&n)
		if err == nil && n != 0 {
			t.Fatalf("kid sees %d lines", n)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// Its own receipt from its wallet, with lines.
	own, created, err := f.svc.CreateTransaction(ctx, kidUser, f.hh, ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 500,
		AccountID: wallet, CategoryID: f.cats["food"], ReceiptRef: "ZZ000000000001:124:20261114121540:100200300401",
		ReceiptItems: []ledger.ReceiptItemInput{{Name: "Muzqaymoq", Quantity: q(1000), TotalMinor: i64(500)}}})
	if err != nil || !created || own.MemberID != kid {
		t.Fatalf("kid's receipt: %v", err)
	}
	if l, err := f.svc.ListReceiptItems(ctx, kidUser, f.hh, own.ID); err != nil || len(l.Items) != 1 || l.Items[0].Name != "Muzqaymoq" {
		t.Fatalf("kid's lines: %+v %v", l, err)
	}
	// The parent sees the child's lines too.
	if l, err := f.svc.ListReceiptItems(ctx, f.user, f.hh, own.ID); err != nil || len(l.Items) != 1 {
		t.Fatalf("parent on the kid's lines: %+v %v", l, err)
	}
	// The child cannot slip a line into the parent's transaction.
	err = f.st.WithUser(ctx, kidUser, func(tx *store.Tx) error {
		_, err := tx.Raw.Exec(ctx, `INSERT INTO receipt_items (household_id, transaction_id, position, name, quantity, unit_price_minor, total_minor, currency)
			VALUES ($1, $2, 9, 'x', 1, 1, 1, 'UZS')`, f.hh, tr.ID)
		return err
	})
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("kid insert into the parent's: %v", err)
	}
}

// fakeSource is a ReceiptSource for the ledger's tests (no network).
type fakeSource struct {
	calls atomic.Int64
	page  smartentry.ReceiptPage
	err   error
}

func (s *fakeSource) Enabled() bool { return true }
func (s *fakeSource) Fetch(_ context.Context, _ int64, r smartentry.Receipt) (smartentry.ReceiptPage, error) {
	s.calls.Add(1)
	if r.Ref() != itemsRef {
		return smartentry.ReceiptPage{}, smartentry.ErrPageMismatch
	}
	return s.page, s.err
}

func TestFetchReceipt(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	if f.svc.ReceiptFetchEnabled() {
		t.Fatal("enabled without a source")
	}
	if _, err := f.svc.FetchReceipt(ctx, f.user, f.hh, itemsRef); !errors.Is(err, receiptfetch.ErrDisabled) {
		t.Fatalf("disabled: %v", err)
	}
	d, err := f.svc.DraftReceipt(ctx, f.user, f.hh, "https://ofd.soliq.uz/check?t=ZZ000000000001&r=123&c=20261114121540&s=100200300400")
	if err != nil || d.FetchAvailable {
		t.Fatalf("draft without a source: %+v %v", d, err)
	}

	at := time.Date(2026, 11, 14, 7, 15, 40, 0, time.UTC)
	vat := int64(64_179)
	src := &fakeSource{page: smartentry.ReceiptPage{TotalMinor: 21_606_700, Currency: "UZS", OccurredAt: &at, Merchant: "SINOV SAVDO", VATMinor: &vat,
		Items: []smartentry.ReceiptLine{
			{Name: "Ichimlik", Quantity: 1000, TotalMinor: 599_000, Unit: "dona", ProductCode: "02202002001010003"},
			{Name: "Pishloq", Quantity: 290, TotalMinor: 2_348_709, DiscountMinor: 1},
			{Name: "Tagliklar", Quantity: 1000, TotalMinor: 18_658_991, DiscountMinor: 3_280_009},
		}}}
	f.svc.Receipts = src
	d, err = f.svc.DraftReceipt(ctx, f.user, f.hh, "https://ofd.soliq.uz/check?t=ZZ000000000001&r=123&c=20261114121540&s=100200300400")
	if err != nil || !d.FetchAvailable || src.calls.Load() != 0 {
		t.Fatalf("parsing a link never fetches: %+v %v %d", d, err, src.calls.Load())
	}
	c, err := f.svc.FetchReceipt(ctx, f.user, f.hh, itemsRef)
	if err != nil {
		t.Fatal(err)
	}
	if c.ReceiptRef != itemsRef || c.TotalMinor != 21_606_700 || c.Currency != "UZS" || !c.OccurredAt.Equal(at) || *c.Merchant != "SINOV SAVDO" ||
		*c.VATMinor != 64_179 || c.ItemsTotalMinor != 21_606_700 || len(c.Items) != 3 || c.Items[1].Position != 2 || c.Items[1].UnitPriceMinor != 8_098_997 {
		t.Fatalf("content %+v", c)
	}
	// What the draft brings back saves as the transaction's lines.
	tr := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: c.TotalMinor, AccountID: f.cash, CategoryID: f.cats["food"],
		ReceiptRef: c.ReceiptRef, ReceiptItems: c.Inputs()})
	if l, err := f.svc.ListReceiptItems(ctx, f.user, f.hh, tr.ID); err != nil || len(l.Items) != 3 || l.Items[0].ProductCode == nil || *l.Items[0].ProductCode != "02202002001010003" {
		t.Fatalf("saved: %+v %v", l, err)
	}

	// Without a time on the page the QR code's is used; without a merchant, null.
	src.page.OccurredAt, src.page.Merchant, src.page.VATMinor = nil, "", nil
	if c, err = f.svc.FetchReceipt(ctx, f.user, f.hh, itemsRef); err != nil || !c.OccurredAt.Equal(at) || c.Merchant != nil || c.VATMinor != nil {
		t.Fatalf("bare page: %+v %v", c, err)
	}
	// The source's error comes through.
	src.err = receiptfetch.ErrUnavailable
	if _, err := f.svc.FetchReceipt(ctx, f.user, f.hh, itemsRef); !errors.Is(err, receiptfetch.ErrUnavailable) {
		t.Fatalf("unavailable: %v", err)
	}

	// Who may ask is checked before anything leaves the server.
	calls := src.calls.Load()
	viewer := newUser(t, f.st)
	f.addMember(viewer, "viewer")
	g := newFixture(t, "UZS")
	for name, c := range map[string]struct {
		user int64
		ref  string
		want func(error) bool
	}{
		"viewer":   {viewer, itemsRef, func(err error) bool { return errors.Is(err, access.ErrForbidden) }},
		"outsider": {g.user, itemsRef, func(err error) bool { return errors.Is(err, access.ErrNotFound) }},
		"bad ref": {f.user, "ZZ1:1:2026:1", func(err error) bool {
			var ve *access.ValidationError
			return errors.As(err, &ve) && ve.Fields["receiptRef"] == "invalid"
		}},
		"no ref": {f.user, "", func(err error) bool {
			var ve *access.ValidationError
			return errors.As(err, &ve) && ve.Fields["receiptRef"] == "required"
		}},
	} {
		if _, err := f.svc.FetchReceipt(ctx, c.user, f.hh, c.ref); !c.want(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if src.calls.Load() != calls {
		t.Fatalf("refused callers reached the source: %d calls", src.calls.Load()-calls)
	}
}

// The lines must explain the amount (within 1%, at least one soʻm) and stay
// within the text limit; checked at creation only.
func TestReceiptItemsTotalsAndText(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	reason := func(in ledger.NewTransaction) string {
		t.Helper()
		_, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, in)
		if err == nil {
			return ""
		}
		var ve *access.ValidationError
		if !errors.As(err, &ve) {
			t.Fatalf("want a validation error, got %v", err)
		}
		return ve.Fields["receiptItems"]
	}
	in := ledger.NewTransaction{Type: ledger.TypeExpense, AccountID: f.cash, CategoryID: f.cats["food"], ReceiptItems: sampleLines()}
	// sampleLines add up to 21 807 700; 1% of the amount is the tolerance.
	for i, c := range []struct {
		amount int64
		want   string
	}{
		{21_807_700 + 300_000, ledger.ReasonLinesTotal}, {21_807_700 - 300_000, ledger.ReasonLinesTotal}, {500, ledger.ReasonLinesTotal},
		{21_807_700 + 200_000, ""}, {21_807_700 - 200_000, ""},
	} {
		in.AmountMinor, in.ReceiptRef = c.amount, "ZZ000000000001:"+strconv.Itoa(200+i)+":20261114121540:100200300400"
		if got := reason(in); got != c.want {
			t.Errorf("amount %d: %q, want %q", c.amount, got, c.want)
		}
	}
	// 400 lines of 200 Cyrillic letters: about 160 KB of text.
	wordy := make([]ledger.ReceiptItemInput, 400)
	for i := range wordy {
		wordy[i] = ledger.ReceiptItemInput{Name: strings.Repeat("ш", smartentry.MaxItemNameRunes), Quantity: q(1000), TotalMinor: i64(100)}
	}
	in.ReceiptItems, in.AmountMinor, in.ReceiptRef = wordy, 40_000, "ZZ000000000001:300:20261114121540:100200300400"
	if got := reason(in); got != "too_long" {
		t.Fatalf("too much text: %q", got)
	}
	if n := scalar(t, f.st, "SELECT count(*) FROM receipt_items WHERE household_id = $1", f.hh); n != 6 {
		t.Fatalf("%d lines stored, want the two accepted receipts' 6", n)
	}
}

// Lines are in the receipt's currency (UZS): never on an account in another
// one, and their transaction cannot be moved to one; what is listed is the
// stored currency.
func TestReceiptItemsCurrency(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	usd := f.account("Dollar", "cash", "USD", 0)
	card := f.account("Karta", "card", "UZS", 0)
	_, _, err := f.svc.CreateTransaction(ctx, f.user, f.hh, ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 21_807_700,
		AccountID: usd.ID, CategoryID: f.cats["food"], ReceiptRef: itemsRef, ReceiptItems: sampleLines()})
	var ve *access.ValidationError
	if !errors.As(err, &ve) || ve.Fields["receiptItems"] != ledger.ReasonReceiptCurrency {
		t.Fatalf("lines on a USD account: %v", err)
	}
	tr := f.receiptExpense(itemsRef, sampleLines())
	_, err = f.svc.UpdateTransaction(ctx, f.user, f.hh, tr.ID, ledger.TransactionPatch{AccountID: &usd.ID, AmountMinor: i64(1_000)})
	if !errors.As(err, &ve) || ve.Fields["accountId"] != ledger.ReasonReceiptCurrency {
		t.Fatalf("moving a receipt with lines to USD: %v", err)
	}
	// Another account in the same currency is fine.
	if moved := f.update(tr.ID, ledger.TransactionPatch{AccountID: &card.ID}); moved.Currency != "UZS" {
		t.Fatalf("moved: %+v", moved)
	}
	// A receipt without lines may still move (nothing to reinterpret).
	bare := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 100, AccountID: f.cash, CategoryID: f.cats["food"],
		ReceiptRef: "ZZ000000000001:400:20261114121540:100200300400"})
	if moved := f.update(bare.ID, ledger.TransactionPatch{AccountID: &usd.ID, AmountMinor: i64(1)}); moved.Currency != "USD" {
		t.Fatalf("bare receipt: %+v", moved)
	}
	// The list reports the lines' own currency, not the transaction's.
	if _, err := f.st.Pool.Exec(ctx, "UPDATE receipt_items SET currency = 'EUR' WHERE transaction_id = $1", tr.ID); err != nil {
		t.Fatal(err)
	}
	if l, err := f.svc.ListReceiptItems(ctx, f.user, f.hh, tr.ID); err != nil || l.Currency != "EUR" {
		t.Fatalf("currency: %+v %v", l, err)
	}
	if l, err := f.svc.ListReceiptItems(ctx, f.user, f.hh, bare.ID); err != nil || l.Currency != "USD" || len(l.Items) != 0 {
		t.Fatalf("no lines: the transaction's currency: %+v %v", l, err)
	}
}

// hasReceiptItems tells the client whether listReceiptItems is worth calling.
func TestHasReceiptItems(t *testing.T) {
	f := newFixture(t, "UZS")
	ctx := context.Background()
	with := f.receiptExpense(itemsRef, sampleLines())
	if with.HasReceiptItems == nil || !*with.HasReceiptItems {
		t.Fatalf("create: %v", with.HasReceiptItems)
	}
	bare := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 100, AccountID: f.cash, CategoryID: f.cats["food"],
		ReceiptRef: "ZZ000000000001:401:20261114121540:100200300400"})
	plain := f.create(ledger.NewTransaction{Type: ledger.TypeExpense, AmountMinor: 100, AccountID: f.cash, CategoryID: f.cats["food"]})
	for id, want := range map[int64]*bool{with.ID: ptr(true), bare.ID: ptr(false), plain.ID: nil} {
		got, err := f.svc.GetTransaction(ctx, f.user, f.hh, id)
		if err != nil || (got.HasReceiptItems == nil) != (want == nil) || (want != nil && *got.HasReceiptItems != *want) {
			t.Fatalf("get %d: %v %v", id, got.HasReceiptItems, err)
		}
	}
	if u := f.update(with.ID, ledger.TransactionPatch{Note: str("x")}); u.HasReceiptItems == nil || !*u.HasReceiptItems {
		t.Fatalf("update: %v", u.HasReceiptItems)
	}
	raw, _ := json.Marshal(plain)
	if strings.Contains(string(raw), "hasReceiptItems") {
		t.Fatalf("a plain transaction carries the flag: %s", raw)
	}
}
