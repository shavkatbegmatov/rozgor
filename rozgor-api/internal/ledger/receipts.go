package ledger

import (
	"context"
	"errors"
	"math"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/access"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/receiptfetch"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/smartentry"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/store/db"
)

// ── Chekdagi mahsulotlar ────────────────────────────────────────────────────
//
// On the user's request a receipt's content (total, time, merchant, lines)
// is fetched from the tax system as a DRAFT (FetchReceipt; nothing is
// written). Saving the expense with ReceiptItems stores the lines the user
// saw in receipt_items, in the same database transaction. Lines are not
// money: they never touch postings, and their sum need not equal the amount.

// ReceiptSource fetches a receipt's content on the user's request
// (receiptfetch.Fetcher). Nil, or not Enabled: the user types the amount.
type ReceiptSource interface {
	Enabled() bool
	Fetch(ctx context.Context, userID int64, r smartentry.Receipt) (smartentry.ReceiptPage, error)
}

// ReceiptItem is the contract's ReceiptItem schema.
type ReceiptItem struct {
	Position       int            `json:"position"`
	Name           string         `json:"name"`
	Quantity       meter.Quantity `json:"quantity"`
	Unit           *string        `json:"unit"`
	UnitPriceMinor int64          `json:"unitPriceMinor"`
	TotalMinor     int64          `json:"totalMinor"`
	DiscountMinor  int64          `json:"discountMinor"`
	VATMinor       *int64         `json:"vatMinor"`
	VATPercent     *int           `json:"vatPercent"`
	ProductCode    *string        `json:"productCode"`
	Barcode        *string        `json:"barcode"`
}

// ReceiptItemInput is the contract's ReceiptItemInput schema.
type ReceiptItemInput struct {
	Name          string          `json:"name"`
	Quantity      *meter.Quantity `json:"quantity"`
	Unit          *string         `json:"unit"`
	TotalMinor    *int64          `json:"totalMinor"`
	DiscountMinor int64           `json:"discountMinor"`
	VATMinor      *int64          `json:"vatMinor"`
	VATPercent    *int            `json:"vatPercent"`
	ProductCode   *string         `json:"productCode"`
	Barcode       *string         `json:"barcode"`
}

// ReceiptContent is the contract's ReceiptContent schema.
type ReceiptContent struct {
	ReceiptRef      string        `json:"receiptRef"`
	TotalMinor      int64         `json:"totalMinor"`
	Currency        string        `json:"currency"`
	OccurredAt      time.Time     `json:"occurredAt"`
	Merchant        *string       `json:"merchant"`
	VATMinor        *int64        `json:"vatMinor"`
	ItemsTotalMinor int64         `json:"itemsTotalMinor"`
	Items           []ReceiptItem `json:"items"`
}

// ReceiptItemList is the contract's ReceiptItemList schema.
type ReceiptItemList struct {
	TransactionID int64         `json:"transactionId"`
	Currency      string        `json:"currency"`
	Items         []ReceiptItem `json:"items"`
}

// Inputs returns the lines as createTransaction's receiptItems.
func (c ReceiptContent) Inputs() []ReceiptItemInput {
	out := make([]ReceiptItemInput, len(c.Items))
	for i, it := range c.Items {
		q, total := it.Quantity, it.TotalMinor
		out[i] = ReceiptItemInput{Name: it.Name, Quantity: &q, Unit: it.Unit, TotalMinor: &total, DiscountMinor: it.DiscountMinor,
			VATMinor: it.VATMinor, VATPercent: it.VATPercent, ProductCode: it.ProductCode, Barcode: it.Barcode}
	}
	return out
}

func optText(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func itemOf(pos int, l smartentry.ReceiptLine) ReceiptItem {
	return ReceiptItem{
		Position: pos, Name: l.Name, Quantity: l.Quantity, Unit: optText(l.Unit), UnitPriceMinor: l.UnitPriceMinor(),
		TotalMinor: l.TotalMinor, DiscountMinor: l.DiscountMinor, VATMinor: l.VATMinor, VATPercent: l.VATPercent,
		ProductCode: optText(l.ProductCode), Barcode: optText(l.Barcode),
	}
}

// ReceiptFetchEnabled reports whether FetchReceipt can ask the tax system.
func (s *Service) ReceiptFetchEnabled() bool { return s.Receipts != nil && s.Receipts.Enabled() }

// FetchReceipt asks the tax system for the receipt ref on userID's request
// and returns its content as a draft; nothing is written. The caller must be
// able to record transactions in the household (a child too) — checked
// before anything leaves the server; no database connection is held while
// the tax system answers. Errors besides the access ones are the source's:
// receiptfetch.ErrDisabled, receiptfetch.ErrUnavailable, *receiptfetch.LimitError,
// smartentry.ErrPageUnreadable / ErrPageMismatch / ErrPageRefund.
func (s *Service) FetchReceipt(ctx context.Context, userID, householdID int64, ref string) (ReceiptContent, error) {
	r, ok := smartentry.ParseRef(ref)
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		if _, err := access.LoadFor(ctx, tx, userID, householdID, access.WriteWallet); err != nil {
			return err
		}
		switch {
		case ref == "":
			return access.Invalid("receiptRef", httpx.ReasonRequired)
		case !ok:
			return access.Invalid("receiptRef", httpx.ReasonInvalid)
		}
		return nil
	})
	if err != nil {
		return ReceiptContent{}, err
	}
	if !s.ReceiptFetchEnabled() {
		return ReceiptContent{}, receiptfetch.ErrDisabled
	}
	page, err := s.Receipts.Fetch(ctx, userID, r)
	if err != nil {
		return ReceiptContent{}, err
	}
	out := ReceiptContent{
		ReceiptRef: ref, TotalMinor: page.TotalMinor, Currency: page.Currency, OccurredAt: r.OccurredAt,
		Merchant: optText(page.Merchant), VATMinor: page.VATMinor, ItemsTotalMinor: page.ItemsTotalMinor(),
		Items: make([]ReceiptItem, len(page.Items)),
	}
	if page.OccurredAt != nil {
		out.OccurredAt = *page.OccurredAt
	}
	for i, l := range page.Items {
		out.Items[i] = itemOf(i+1, l)
	}
	return out, nil
}

// Validation reasons of receipt lines.
const (
	// ReasonReceiptCurrency: lines are in the receipt's currency (UZS); the
	// expense's account must be in it too — at creation, and when the
	// account of a transaction with lines is changed.
	ReasonReceiptCurrency = "receipt_currency"
	// ReasonLinesTotal: the lines' totals do not explain the amount
	// (smartentry.LinesFit: within 1%, at least one soʻm).
	ReasonLinesTotal = "lines_total"
)

// receiptLines checks a new transaction's receipt items (field names
// receiptItems.<index>.<field>); the text is cleaned like a receipt's. As
// a whole the lines must stay within smartentry.MaxReceiptTextBytes
// (receiptItems: too_long) and add up to amountMinor within
// smartentry.LinesFit (receiptItems: lines_total).
func receiptLines(f access.Fields, in []ReceiptItemInput, amountMinor int64) []smartentry.ReceiptLine {
	before := len(f)
	out := receiptLineFields(f, in)
	if len(f) != before {
		return out // the lines themselves are wrong: no totals to compare
	}
	var total int64
	for _, l := range out {
		total += l.TotalMinor
	}
	switch {
	case smartentry.LinesTextBytes(out) > smartentry.MaxReceiptTextBytes:
		f.Set("receiptItems", httpx.ReasonTooLong)
	case !smartentry.LinesFit(amountMinor, total):
		f.Set("receiptItems", ReasonLinesTotal)
	}
	return out
}

func receiptLineFields(f access.Fields, in []ReceiptItemInput) []smartentry.ReceiptLine {
	out := make([]smartentry.ReceiptLine, 0, len(in))
	for i, it := range in {
		key := func(field string) string { return "receiptItems." + strconv.Itoa(i) + "." + field }
		l := smartentry.ReceiptLine{Name: smartentry.CleanText(it.Name, math.MaxInt32)}
		switch n := utf8.RuneCountInString(l.Name); {
		case n == 0:
			f.Set(key("name"), httpx.ReasonRequired)
		case n > smartentry.MaxItemNameRunes:
			f.Set(key("name"), httpx.ReasonTooLong)
		}
		switch {
		case it.Quantity == nil:
			f.Set(key("quantity"), httpx.ReasonRequired)
		case *it.Quantity <= 0 || *it.Quantity > meter.MaxQuantity:
			f.Set(key("quantity"), access.ReasonOutOfRange)
		default:
			l.Quantity = *it.Quantity
		}
		if it.Unit != nil {
			l.Unit = smartentry.CleanText(*it.Unit, math.MaxInt32)
			if utf8.RuneCountInString(l.Unit) > smartentry.MaxItemUnitRunes {
				f.Set(key("unit"), httpx.ReasonTooLong)
			}
		}
		switch {
		case it.TotalMinor == nil:
			f.Set(key("totalMinor"), httpx.ReasonRequired)
		case *it.TotalMinor < 0 || *it.TotalMinor > MaxAmountMinor:
			f.Set(key("totalMinor"), access.ReasonOutOfRange)
		default:
			l.TotalMinor = *it.TotalMinor
		}
		if it.DiscountMinor < 0 || it.DiscountMinor > MaxAmountMinor {
			f.Set(key("discountMinor"), access.ReasonOutOfRange)
		}
		l.DiscountMinor = it.DiscountMinor
		if it.VATMinor != nil {
			if *it.VATMinor < 0 || *it.VATMinor > MaxAmountMinor {
				f.Set(key("vatMinor"), access.ReasonOutOfRange)
			}
			v := *it.VATMinor
			l.VATMinor = &v
		}
		if it.VATPercent != nil {
			if *it.VATPercent < 0 || *it.VATPercent > 100 {
				f.Set(key("vatPercent"), access.ReasonOutOfRange)
			}
			v := *it.VATPercent
			l.VATPercent = &v
		}
		if it.ProductCode != nil {
			if !smartentry.ValidProductCode(*it.ProductCode) {
				f.Set(key("productCode"), httpx.ReasonInvalid)
			}
			l.ProductCode = *it.ProductCode
		}
		if it.Barcode != nil {
			if !smartentry.ValidBarcode(*it.Barcode) {
				f.Set(key("barcode"), httpx.ReasonInvalid)
			}
			l.Barcode = *it.Barcode
		}
		out = append(out, l)
	}
	return out
}

// insertReceiptItems writes the lines of transaction txID in one statement
// (COPY is not allowed on a table with row-level security).
func insertReceiptItems(ctx context.Context, tx *store.Tx, householdID, txID int64, currency string, lines []smartentry.ReceiptLine) error {
	if len(lines) == 0 {
		return nil
	}
	n := len(lines)
	pos, quantity := make([]int16, n), make([]int64, n)
	names := make([]string, n)
	units, codes, barcodes := make([]*string, n), make([]*string, n), make([]*string, n)
	unitPrice, total, discount := make([]int64, n), make([]int64, n), make([]int64, n)
	vat, vatPct := make([]*int64, n), make([]*int16, n)
	for i, l := range lines {
		pos[i], names[i], quantity[i] = int16(i+1), l.Name, int64(l.Quantity)
		units[i], codes[i], barcodes[i] = optText(l.Unit), optText(l.ProductCode), optText(l.Barcode)
		unitPrice[i], total[i], discount[i], vat[i] = l.UnitPriceMinor(), l.TotalMinor, l.DiscountMinor, l.VATMinor
		if l.VATPercent != nil {
			p := int16(*l.VATPercent)
			vatPct[i] = &p
		}
	}
	_, err := tx.Raw.Exec(ctx, `
		INSERT INTO receipt_items (household_id, transaction_id, position, name, quantity, unit, unit_price_minor,
		                           total_minor, discount_minor, vat_minor, vat_percent, currency, product_code, barcode)
		SELECT $1, $2, u.pos, u.name, u.milli::numeric / 1000, u.unit, u.unit_price, u.total, u.discount, u.vat,
		       u.vat_pct, $3, u.code, u.barcode
		FROM unnest($4::smallint[], $5::text[], $6::bigint[], $7::text[], $8::bigint[], $9::bigint[], $10::bigint[],
		            $11::bigint[], $12::smallint[], $13::text[], $14::text[])
		     AS u(pos, name, milli, unit, unit_price, total, discount, vat, vat_pct, code, barcode)`,
		householdID, txID, currency, pos, names, quantity, units, unitPrice, total, discount, vat, vatPct, codes, barcodes)
	return err
}

// loadReceiptItems reads a transaction's lines in position order (under the
// caller's row-level security) and the currency they are stored in ("" when
// there are none).
func loadReceiptItems(ctx context.Context, tx *store.Tx, householdID, txID int64) ([]ReceiptItem, string, error) {
	rows, err := tx.Raw.Query(ctx, `
		SELECT position, name, (quantity * 1000)::bigint, unit, unit_price_minor, total_minor, discount_minor,
		       vat_minor, vat_percent, product_code, barcode, currency
		FROM receipt_items WHERE transaction_id = $1 AND household_id = $2 ORDER BY position`, txID, householdID)
	if err != nil {
		return nil, "", err
	}
	out := []ReceiptItem{}
	currency := ""
	for rows.Next() {
		var it ReceiptItem
		var pos int16
		var milli int64
		var pct *int16
		if err := rows.Scan(&pos, &it.Name, &milli, &it.Unit, &it.UnitPriceMinor, &it.TotalMinor, &it.DiscountMinor,
			&it.VATMinor, &pct, &it.ProductCode, &it.Barcode, &currency); err != nil {
			rows.Close()
			return nil, "", err
		}
		it.Position, it.Quantity = int(pos), meter.Quantity(milli)
		if pct != nil {
			p := int(*pct)
			it.VATPercent = &p
		}
		out = append(out, it)
	}
	return out, currency, rows.Err()
}

// keepReceiptCurrency refuses moving transaction txID to an account in
// currency when it has receipt lines stored in another currency (the lines'
// amounts are never reinterpreted in a new currency, and they are not
// dropped silently either).
func keepReceiptCurrency(ctx context.Context, tx *store.Tx, householdID, txID int64, currency string) error {
	var other bool
	if err := tx.Raw.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM receipt_items
		WHERE transaction_id = $1 AND household_id = $2 AND currency <> $3)`, txID, householdID, currency).Scan(&other); err != nil {
		return err
	}
	if other {
		return access.Invalid("accountId", ReasonReceiptCurrency)
	}
	return nil
}

// markReceiptItems sets HasReceiptItems for each receipt transaction of ts:
// whether lines are stored with it (as the caller sees them). Others keep it
// nil. One query however many there are (a batch).
func markReceiptItems(ctx context.Context, tx *store.Tx, householdID int64, ts ...*Transaction) error {
	var ids []int64
	for _, t := range ts {
		if t.ReceiptRef != nil {
			ids = append(ids, t.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := tx.Raw.Query(ctx, `SELECT DISTINCT transaction_id FROM receipt_items
		WHERE household_id = $1 AND transaction_id = ANY($2::bigint[])`, householdID, ids)
	if err != nil {
		return err
	}
	stored, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	has := make(map[int64]bool, len(stored))
	for _, id := range stored {
		has[id] = true
	}
	for _, t := range ts {
		if t.ReceiptRef != nil {
			v := has[t.ID]
			t.HasReceiptItems = &v
		}
	}
	return nil
}

// ListReceiptItems returns the receipt lines stored with a transaction the
// caller can see (as getTransaction: a child only within its wallet).
func (s *Service) ListReceiptItems(ctx context.Context, userID, householdID, id int64) (ReceiptItemList, error) {
	var out ReceiptItemList
	err := s.withUser(ctx, userID, func(tx *store.Tx) error {
		m, err := access.LoadFor(ctx, tx, userID, householdID, access.ReadWallet)
		if err != nil {
			return err
		}
		w, err := LoadWallet(ctx, tx, m)
		if err != nil {
			return err
		}
		row, err := tx.GetTransaction(ctx, db.GetTransactionParams{ID: id, HouseholdID: householdID})
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !w.touches(row)) {
			return access.ErrNotFound
		}
		if err != nil {
			return err
		}
		items, currency, err := loadReceiptItems(ctx, tx, householdID, id)
		if currency == "" {
			currency = row.Currency // no lines: the transaction's
		}
		out = ReceiptItemList{TransactionID: id, Currency: currency, Items: items}
		return err
	})
	return out, err
}

// withReceiptItems adds a receipt transaction's lines to its audit snapshot
// (the full copy kept when it is deleted).
func withReceiptItems(ctx context.Context, tx *store.Tx, row db.Transaction, snap snapshot) (any, error) {
	if row.ReceiptRef == nil {
		return snap, nil
	}
	items, _, err := loadReceiptItems(ctx, tx, row.HouseholdID, row.ID)
	if err != nil || len(items) == 0 {
		return snap, err
	}
	return receiptSnapshot{snap, items}, nil
}

// receiptSnapshot is the audit form of a receipt transaction with its lines.
type receiptSnapshot struct {
	snapshot
	ReceiptItems []ReceiptItem `json:"receiptItems"`
}

func linesSnapshot(lines []smartentry.ReceiptLine) []ReceiptItem {
	out := make([]ReceiptItem, len(lines))
	for i, l := range lines {
		out[i] = itemOf(i+1, l)
	}
	return out
}

// ── Handlers ────────────────────────────────────────────────────────────────

func (h *Handlers) fetchReceipt(w http.ResponseWriter, r *http.Request) {
	uid, hid, _, err := ids(r, "")
	if err != nil {
		fail(w, r, err)
		return
	}
	var in struct {
		ReceiptRef *string `json:"receiptRef"`
	}
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, httpx.BadRequest()) // without the decoder's cause
		return
	}
	ref := ""
	if in.ReceiptRef != nil {
		ref = *in.ReceiptRef
	}
	c, err := h.Service.FetchReceipt(r.Context(), uid, hid, ref)
	if err != nil {
		fail(w, r, receiptFetchHTTP(w, err))
		return
	}
	httpx.WriteJSON(w, http.StatusOK, c)
}

// receiptFetchHTTP maps the source's errors onto the contract (others pass
// through to access.HTTP). The cause is never attached: it is not logged.
func receiptFetchHTTP(w http.ResponseWriter, err error) error {
	var le *receiptfetch.LimitError
	failed := func(reason string) error {
		e := httpx.E(http.StatusBadGateway, httpx.CodeReceiptFetchFailed)
		e.Details = map[string]any{"reason": reason}
		return e
	}
	switch {
	case errors.As(err, &le):
		secs := int(math.Ceil(le.RetryAfter.Seconds()))
		w.Header().Set("Retry-After", strconv.Itoa(max(secs, 1)))
		return httpx.TooManyRequests()
	case errors.Is(err, receiptfetch.ErrDisabled):
		return httpx.E(http.StatusServiceUnavailable, httpx.CodeReceiptFetchDisabled)
	case errors.Is(err, receiptfetch.ErrUnavailable):
		return failed("unavailable")
	case errors.Is(err, smartentry.ErrPageRefund):
		return failed("refund")
	case errors.Is(err, smartentry.ErrPageNotSale):
		return failed("not_sale")
	case errors.Is(err, smartentry.ErrPageUnreadable), errors.Is(err, smartentry.ErrPageMismatch):
		return failed("unreadable")
	}
	return err
}

func (h *Handlers) listReceiptItems(w http.ResponseWriter, r *http.Request) {
	uid, hid, id, err := ids(r, "transactionId")
	if err != nil {
		fail(w, r, err)
		return
	}
	out, err := h.Service.ListReceiptItems(r.Context(), uid, hid, id)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}
