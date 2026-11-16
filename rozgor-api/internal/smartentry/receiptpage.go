package smartentry

import (
	"bytes"
	"encoding/json"
	"errors"
	"math/big"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
)

// ── The receipt's content from the tax system ───────────────────────────────
//
// UNVERIFIED. The tax committee publishes no API for reading a receipt. In
// November 2026 the page a receipt's QR link opens (https://ofd.soliq.uz/check
// or /epi) is a JavaScript application whose HTML carries no data: the browser
// asks POST https://new-ofd.soliq.uz/api/payment with the link's parts as JSON
// and renders the JSON answer. ParseReceiptPayment reads that answer. Its shape
// is taken from public sources, not from a document of the tax committee:
//
//   - the official web client's bundle (which fields it shows, and that "Jami
//     to'lov" is cashTotal + cardTotal and each line's "Narxi" is `price`);
//   - one real answer published as a test fixture of an open-source project;
//   - earlier, server-rendered versions of the same page (2021–2023 fixtures
//     of other open-source parsers) with the same columns: a line's price is
//     the line total before "Chegirma/Boshqa" (discount/other), and the lines
//     after those deductions add up to the receipt's total.
//
// The tests use synthetic answers in that shape. When a real answer reaches
// us, it replaces them (without the household's data). Everything here is a
// pure function: no network, no logging, and the answer is never stored —
// only the fields below are kept.

// Receipt content limits.
const (
	MaxReceiptItems  = 500 // lines of one receipt (draft and stored)
	MaxItemNameRunes = 200
	MaxItemUnitRunes = 80
	// MaxReceiptTextBytes bounds the text of one receipt's lines together
	// (names, units, codes; LinesTextBytes): about 500 ordinary lines.
	MaxReceiptTextBytes = 64 << 10
)

// LinesTextBytes is the text of the lines that counts against MaxReceiptTextBytes.
func LinesTextBytes(lines []ReceiptLine) int {
	n := 0
	for _, l := range lines {
		n += len(l.Name) + len(l.Unit) + len(l.ProductCode) + len(l.Barcode)
	}
	return n
}

// LinesFit reports whether lines adding up to linesTotalMinor describe an
// amount of amountMinor: they may differ by at most 1% of the amount, and
// at least by one soʻm (100 minor units) for rounding — so lines are never
// stored with an amount they do not explain.
func LinesFit(amountMinor, linesTotalMinor int64) bool {
	diff := amountMinor - linesTotalMinor
	if diff < 0 {
		diff = -diff
	}
	return diff <= max(amountMinor/100, 100)
}

// Errors of ParseReceiptPayment. None of them carries the answer's text.
var (
	// ErrPageUnreadable: not an answer of the expected shape, a receipt the
	// system does not know, or a value out of range.
	ErrPageUnreadable = errors.New("smartentry: receipt answer unreadable")
	// ErrPageMismatch: the answer is about another receipt (terminal or
	// number differ from the request).
	ErrPageMismatch = errors.New("smartentry: receipt answer is another receipt's")
	// ErrPageRefund: a refund ("Qaytarish") receipt — not an expense
	// (isRefund set, or a refund payment id present).
	ErrPageRefund = errors.New("smartentry: refund receipt")
	// ErrPageNotSale: an advance ("Avans cheki", receiptType 1), credit
	// ("Kredit cheki", 2) or unknown kind of receipt — only plain sales
	// (receiptType 0 or absent) are drafted.
	ErrPageNotSale = errors.New("smartentry: not a sale receipt")
)

// ReceiptPage is what a receipt's answer gives a draft.
type ReceiptPage struct {
	TotalMinor int64      // "Jami to'lov": cash + card, > 0
	Currency   string     // always UZS
	OccurredAt *time.Time // the receipt's time; nil when the answer has none
	Merchant   string     // "" when none; at most MaxMerchantRunes
	VATMinor   *int64     // the receipt's VAT; nil when none
	Items      []ReceiptLine
}

// ItemsTotalMinor is the sum of the lines' totals.
func (p ReceiptPage) ItemsTotalMinor() int64 {
	var s int64
	for _, l := range p.Items {
		s += l.TotalMinor
	}
	return s
}

// ReceiptLine is one line of a receipt. Amounts are minor units of the
// receipt's currency; the quantity is not money (thousandths of a unit).
type ReceiptLine struct {
	Name          string         // 1..MaxItemNameRunes
	Quantity      meter.Quantity // > 0
	Unit          string         // "" when none; at most MaxItemUnitRunes
	TotalMinor    int64          // paid for the line: price − discount − other, >= 0
	DiscountMinor int64          // discount + other, >= 0
	VATMinor      *int64
	VATPercent    *int
	ProductCode   string // MXIK (IKPU) code, digits; "" when none
	Barcode       string // "" when none
}

// UnitPriceMinor is the line's total divided by its quantity, rounded half
// up to a minor unit (exact for a quantity of one).
func (l ReceiptLine) UnitPriceMinor() int64 { return UnitPrice(l.TotalMinor, l.Quantity) }

// UnitPrice is total ÷ quantity rounded half up (0 for a non-positive quantity).
func UnitPrice(totalMinor int64, q meter.Quantity) int64 {
	if q <= 0 || totalMinor <= 0 {
		return 0
	}
	n := new(big.Int).Mul(big.NewInt(totalMinor), big.NewInt(2*meter.Scale))
	n.Add(n, big.NewInt(int64(q)))
	n.Quo(n, big.NewInt(2*int64(q))) // floor(total·1000/q + ½)
	if !n.IsInt64() || n.Int64() > MaxAmountMinor {
		return MaxAmountMinor
	}
	return n.Int64()
}

// The answer of POST …/api/payment (only the fields read).
type paymentAnswer struct {
	Success *bool        `json:"success"`
	Data    *paymentData `json:"data"`
}

type paymentData struct {
	TerminalID  json.RawMessage `json:"terminalId"`
	PaymentNo   json.RawMessage `json:"paymentNo"`
	PaymentDate json.RawMessage `json:"paymentDate"`
	CashTotal   json.RawMessage `json:"cashTotal"`
	CardTotal   json.RawMessage `json:"cardTotal"`
	VATTotal    json.RawMessage `json:"vatTotal"`
	IsRefund    json.RawMessage `json:"isRefund"`
	ReceiptType json.RawMessage `json:"receiptType"`
	RefundID    json.RawMessage `json:"refundPaymentId"`
	Details     []paymentLine   `json:"paymentDetails"`
	ExtraInfo   *struct {
		CompanyName json.RawMessage `json:"companyName"`
		RefundID    json.RawMessage `json:"refundPaymentId"`
	} `json:"extraInfo"`
}

// refund reports whether the answer says the receipt is a refund: isRefund
// true / non-zero (any other value than false, 0, "0" or absent), or a
// refund payment id that is not empty and not all zeros.
func (d *paymentData) refund() bool {
	switch s := strings.TrimSpace(string(d.IsRefund)); s {
	case "", "null", "false", "0", `"0"`, `"false"`, `""`:
	default:
		if v, ok := rawInt(d.IsRefund); !ok || v != 0 {
			return true
		}
	}
	ids := []json.RawMessage{d.RefundID}
	if d.ExtraInfo != nil {
		ids = append(ids, d.ExtraInfo.RefundID)
	}
	for _, raw := range ids {
		if present(raw) && strings.Trim(rawText(raw), "0") != "" {
			return true
		}
		if s := strings.TrimSpace(string(raw)); present(raw) && rawText(raw) == "" && s != `""` {
			return true // a value that is neither text nor a number (true, an object)
		}
	}
	return false
}

// sale reports whether receiptType is a plain sale: absent, null or 0.
func (d *paymentData) sale() bool {
	if !present(d.ReceiptType) {
		return true
	}
	v, ok := rawInt(d.ReceiptType)
	return ok && v == 0
}

type paymentLine struct {
	Name        json.RawMessage `json:"name"`
	ProductName json.RawMessage `json:"productName"`
	Barcode     json.RawMessage `json:"barcode"`
	ProductCode json.RawMessage `json:"productCode"`
	PackageName json.RawMessage `json:"packageName"`
	VATPercent  json.RawMessage `json:"vatPercent"`
	Price       json.RawMessage `json:"price"`
	VAT         json.RawMessage `json:"vat"`
	Amount      json.RawMessage `json:"amount"`
	Discount    json.RawMessage `json:"discount"`
	Other       json.RawMessage `json:"other"`
}

// ParseReceiptPayment reads the tax system's JSON answer for receipt r. The
// total is cash + card; each line's total is its price less discount and
// other deductions. A line that cannot be read makes the whole answer
// unreadable (no partial list is offered). The receipt's time is the
// answer's paymentDate (dd.MM.yyyy HH:mm:ss, Tashkent), nil when absent.
func ParseReceiptPayment(body []byte, r Receipt) (ReceiptPage, error) {
	var a paymentAnswer
	dec := json.NewDecoder(bytes.NewReader(body))
	if err := dec.Decode(&a); err != nil || a.Data == nil || (a.Success != nil && !*a.Success) {
		return ReceiptPage{}, ErrPageUnreadable
	}
	d := a.Data
	if t := rawText(d.TerminalID); t != "" && !strings.EqualFold(t, r.Terminal) {
		return ReceiptPage{}, ErrPageMismatch
	}
	if n := rawText(d.PaymentNo); n != "" && strings.TrimLeft(n, "0") != strings.TrimLeft(r.Number, "0") {
		return ReceiptPage{}, ErrPageMismatch
	}
	if d.refund() {
		return ReceiptPage{}, ErrPageRefund
	}
	if !d.sale() {
		return ReceiptPage{}, ErrPageNotSale
	}
	cash, ok1 := optMinor(d.CashTotal)
	card, ok2 := optMinor(d.CardTotal)
	if !ok1 || !ok2 || cash < 0 || card < 0 || cash+card <= 0 || cash+card > MaxAmountMinor {
		return ReceiptPage{}, ErrPageUnreadable
	}
	out := ReceiptPage{TotalMinor: cash + card, Currency: "UZS"}
	if at, ok := paymentTime(rawText(d.PaymentDate)); ok {
		out.OccurredAt = &at
	}
	if d.ExtraInfo != nil {
		out.Merchant = CleanText(rawText(d.ExtraInfo.CompanyName), MaxMerchantRunes)
	}
	if v, ok := optMinor(d.VATTotal); ok && v >= 0 && v <= MaxAmountMinor && present(d.VATTotal) {
		out.VATMinor = &v
	}
	if len(d.Details) > MaxReceiptItems {
		return ReceiptPage{}, ErrPageUnreadable
	}
	out.Items = make([]ReceiptLine, 0, len(d.Details))
	for _, pl := range d.Details {
		l, ok := paymentItem(pl)
		if !ok {
			return ReceiptPage{}, ErrPageUnreadable
		}
		out.Items = append(out.Items, l)
	}
	if LinesTextBytes(out.Items) > MaxReceiptTextBytes {
		return ReceiptPage{}, ErrPageUnreadable
	}
	return out, nil
}

func paymentItem(pl paymentLine) (ReceiptLine, bool) {
	name := CleanText(rawText(pl.Name), MaxItemNameRunes)
	if name == "" {
		name = CleanText(rawText(pl.ProductName), MaxItemNameRunes)
	}
	if name == "" {
		return ReceiptLine{}, false
	}
	q, ok := quantityOf(rawNumber(pl.Amount))
	if !ok {
		return ReceiptLine{}, false
	}
	price, ok := minorOf(rawNumber(pl.Price))
	if !ok || price < 0 || price > MaxAmountMinor {
		return ReceiptLine{}, false
	}
	discount, ok1 := optMinor(pl.Discount)
	other, ok2 := optMinor(pl.Other)
	if !ok1 || !ok2 || discount < 0 || other < 0 {
		return ReceiptLine{}, false
	}
	off := discount + other
	if off > price {
		return ReceiptLine{}, false
	}
	l := ReceiptLine{
		Name: name, Quantity: q, Unit: CleanText(rawText(pl.PackageName), MaxItemUnitRunes),
		TotalMinor: price - off, DiscountMinor: off,
	}
	if present(pl.VAT) {
		if v, ok := minorOf(rawNumber(pl.VAT)); ok && v >= 0 && v <= MaxAmountMinor {
			l.VATMinor = &v
		}
	}
	if v, ok := rawInt(pl.VATPercent); ok && v >= 0 && v <= 100 && present(pl.VATPercent) {
		p := int(v)
		l.VATPercent = &p
	}
	if c := rawText(pl.ProductCode); ValidProductCode(c) {
		l.ProductCode = c
	}
	if b := rawText(pl.Barcode); ValidBarcode(b) {
		l.Barcode = b
	}
	return l, true
}

// ValidProductCode reports whether s is a MXIK (IKPU) code: 1–20 digits.
func ValidProductCode(s string) bool { return allASCII(s, 1, 20, isDigitByte) }

// ValidBarcode reports whether s is a barcode: 1–40 letters and digits.
func ValidBarcode(s string) bool { return allASCII(s, 1, 40, isAlnumByte) }

// CleanText trims s, drops Unicode format characters (category Cf), turns
// every run of whitespace and control characters into one space and cuts it
// to max runes; invalid UTF-8 gives "".
func CleanText(s string, max int) string {
	if !utf8.ValidString(s) {
		return ""
	}
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.Is(unicode.Cf, r) {
			// Format characters are dropped: zero-width spaces and joiners,
			// the byte order mark, bidi controls (U+202E would reverse the
			// text shown around a name), the soft hyphen.
			continue
		}
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			space = b.Len() > 0
			continue
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	out := b.String()
	if utf8.RuneCountInString(out) > max {
		out = strings.TrimSpace(string([]rune(out)[:max]))
	}
	return out
}

// present reports whether a raw JSON value is there and not null.
func present(raw json.RawMessage) bool {
	s := strings.TrimSpace(string(raw))
	return s != "" && s != "null"
}

// rawText is a JSON string or number as text ("" for null, absent or other).
func rawText(raw json.RawMessage) string {
	s := strings.TrimSpace(string(raw))
	switch {
	case s == "" || s == "null":
		return ""
	case s[0] == '"':
		var v string
		if json.Unmarshal(raw, &v) != nil {
			return ""
		}
		return strings.TrimSpace(v)
	case s[0] == '-' || (s[0] >= '0' && s[0] <= '9'):
		return s
	}
	return ""
}

// rawNumber is a number literal, also when sent as a string; decimalRat
// refuses anything else.
func rawNumber(raw json.RawMessage) string { return rawText(raw) }

func rawInt(raw json.RawMessage) (int64, bool) {
	r, ok := decimalRat(rawNumber(raw))
	if !ok || !r.IsInt() || !r.Num().IsInt64() {
		return 0, false
	}
	return r.Num().Int64(), true
}

// optMinor reads an optional amount: absent or null is 0.
func optMinor(raw json.RawMessage) (int64, bool) {
	if !present(raw) {
		return 0, true
	}
	return minorOf(rawNumber(raw))
}

// minorOf reads a soʻm amount (a JSON number such as 5990, 5990.0, 641.79 or
// 1.2345678E7 — Java prints large doubles that way) as tiyin, rounded half
// up (away from zero) to a whole tiyin.
func minorOf(s string) (int64, bool) { return scaled(s, 100) }

// quantityOf reads a positive quantity rounded half up to a thousandth (a
// positive quantity below that becomes one thousandth).
func quantityOf(s string) (meter.Quantity, bool) {
	v, ok := scaled(s, meter.Scale)
	if !ok {
		return 0, false
	}
	if v <= 0 {
		r, _ := decimalRat(s)
		if r == nil || r.Sign() <= 0 {
			return 0, false
		}
		v = 1
	}
	if meter.Quantity(v) > meter.MaxQuantity {
		return 0, false
	}
	return meter.Quantity(v), true
}

// scaled is s × unit rounded half away from zero, when it fits in int64.
func scaled(s string, unit int64) (int64, bool) {
	r, ok := decimalRat(s)
	if !ok {
		return 0, false
	}
	r.Mul(r, new(big.Rat).SetInt64(unit))
	num, den := new(big.Int).Abs(r.Num()), r.Denom()
	n := new(big.Int).Mul(num, big.NewInt(2))
	n.Add(n, den)
	n.Quo(n, new(big.Int).Mul(den, big.NewInt(2)))
	if r.Sign() < 0 {
		n.Neg(n)
	}
	if !n.IsInt64() {
		return 0, false
	}
	return n.Int64(), true
}

// decimalRat reads a JSON number literal exactly; a huge exponent or a long
// literal is refused (big.Rat would allocate without bound).
func decimalRat(s string) (*big.Rat, bool) {
	if s == "" || len(s) > 40 || strings.Trim(s, "0123456789.-+eE") != "" {
		return nil, false
	}
	if i := strings.IndexAny(s, "eE"); i >= 0 {
		e, err := strconv.Atoi(s[i+1:])
		if err != nil || e < -30 || e > 30 {
			return nil, false
		}
	}
	r, ok := new(big.Rat).SetString(s)
	return r, ok
}

// paymentTime reads "dd.MM.yyyy HH:mm:ss" (seconds optional) in Tashkent time.
func paymentTime(s string) (time.Time, bool) {
	for _, layout := range []string{"02.01.2006 15:04:05", "02.01.2006 15:04"} {
		if t, err := time.ParseInLocation(layout, s, tashkent); err == nil {
			return t.UTC(), true
		}
	}
	return time.Time{}, false
}
