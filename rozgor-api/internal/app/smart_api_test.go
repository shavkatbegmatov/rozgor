package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/config"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/httpx"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/ledger"
	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/testdb"
)

// ── 6-bosqich: aqlli kiritish ───────────────────────────────────────────────

// humoMsg is an invented Humo-bot notification for card last4.
func humoMsg(last4 string, amount, balance string) string {
	return "💸 Oplata ➖ " + amount + " UZS\n📍 KORZINKA CHILONZOR\n💳 HUMOCARD *" + last4 + "\n🕓 14:32 15.11.2026\n💰 " + balance + " UZS"
}

func simpleBankPDFBase64(lines ...string) string {
	var stream strings.Builder
	stream.WriteString("BT\n/F1 10 Tf\n")
	y := 740
	for _, line := range lines {
		if line == "" {
			continue
		}
		esc := strings.NewReplacer("\\", "\\\\", "(", "\\(", ")", "\\)").Replace(line)
		fmt.Fprintf(&stream, "1 0 0 1 50 %d Tm\n(%s) Tj\n", y, esc)
		y -= 20
	}
	stream.WriteString("ET\n")
	rawStream := stream.String()

	var pdf bytes.Buffer
	pdf.WriteString("%PDF-1.4\n")
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [3 0 R] /Count 1 >>",
		"<< /Type /Page /Parent 2 0 R /Resources << /Font << /F1 << /Type /Font /Subtype /Type1 /BaseFont /Helvetica >> >> >> /Contents 4 0 R >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(rawStream), rawStream),
	}
	for i, o := range objs {
		fmt.Fprintf(&pdf, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	pdf.WriteString("trailer\n<< /Size 5 /Root 1 0 R >>\n%%EOF\n")
	return base64.StdEncoding.EncodeToString(pdf.Bytes())
}

func fieldReason(r resp, field string) string {
	e, _ := r.body["error"].(map[string]any)
	d, _ := e["details"].(map[string]any)
	f, _ := d["fields"].(map[string]any)
	s, _ := f[field].(string)
	return s
}

func TestParseBankMessageAPI(t *testing.T) {
	w := newKidsWorld(t)
	o := w.owner
	p := w.pa + "/bank-messages/parse"
	s := func(v int64) string { return strconv.FormatInt(v, 10) }

	// The parent's card holds 7 727 700 tiyin; the message reports a 450.00 soʻm
	// purchase and a balance of 72 820.00 soʻm after it.
	text := humoMsg("1234", "450.00", "72 820.00")
	r := o.do("POST", p, map[string]any{"text": text}, nil)
	expect(t, "parse", r, 200, "")
	if r.body["type"] != "expense" || num(r, "amountMinor") != 45_000 || r.body["currency"] != "UZS" || r.body["cardLast4"] != "1234" ||
		num(r, "accountId") != w.parentCard || r.body["merchant"] != "KORZINKA CHILONZOR" || r.body["categoryId"] != nil ||
		num(r, "balanceAfterMinor") != 7_282_000 || r.body["existingTransactionId"] != nil || r.body["occurredAt"] != "2026-11-15T09:32:00Z" {
		t.Fatalf("draft: %s", r.raw)
	}
	// 7 282 000 − (7 727 700 − 45 000) = −400 700.
	if num(r, "balanceDiffMinor") != -400_700 {
		t.Fatalf("balance diff: %s", r.raw)
	}
	for _, k := range []string{"type", "amountMinor", "currency", "occurredAt", "cardLast4", "accountId", "merchant", "categoryId",
		"balanceAfterMinor", "balanceDiffMinor", "clientId", "existingTransactionId"} {
		if _, ok := r.body[k]; !ok {
			t.Fatalf("BankDraft lacks %s: %s", k, r.raw)
		}
	}
	clientID := r.body["clientId"].(string)
	if len(clientID) != 36 || clientID[14] != '5' {
		t.Fatalf("clientId %q", clientID)
	}
	// Deterministic: the same message (with other spacing) gives the same key;
	// another message or another household another one.
	if r2 := o.do("POST", p, map[string]any{"text": "  " + strings.ReplaceAll(text, " ", "  ") + "\n"}, nil); r2.body["clientId"] != clientID {
		t.Fatalf("same message, other key: %s", r2.raw)
	}
	if r2 := o.do("POST", p, map[string]any{"text": humoMsg("1234", "451.00", "72 820.00")}, nil); r2.body["clientId"] == clientID {
		t.Fatal("another message, same key")
	}
	rb := w.outsider.do("POST", w.pb+"/bank-messages/parse", map[string]any{"text": text}, nil)
	if rb.status != 200 || rb.body["clientId"] == clientID || rb.body["accountId"] != nil {
		t.Fatalf("B: %s", rb.raw)
	}

	// Learn the merchant, record with the draft's key: the next parse finds both.
	created := o.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 45_000, "accountId": w.parentCard,
		"categoryId": w.foodA, "clientId": clientID, "rememberPhrase": "Korzinka  chilonzor", "note": "KORZINKA CHILONZOR"}, nil)
	expect(t, "record the draft", created, 201, "")
	r = o.do("POST", p, map[string]any{"text": text}, nil)
	if num(r, "categoryId") != w.foodA || num(r, "existingTransactionId") != num(created, "id") || r.body["balanceDiffMinor"] != nil {
		t.Fatalf("after recording: %s", r.raw)
	}
	expect(t, "same key again", o.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 45_000, "accountId": w.parentCard,
		"categoryId": w.foodA, "clientId": clientID}, nil), 200, "")
	// existingTransactionId is the caller's own: the adult has not recorded it.
	if r = w.roles["adult"].do("POST", p, map[string]any{"text": text}, nil); r.body["existingTransactionId"] != nil || num(r, "categoryId") != w.foodA {
		t.Fatalf("adult's draft: %s", r.raw)
	}
	// The learned category is of the message's kind: an income message gets none.
	income := "🎉 Popolnenie ➕ 100.00 UZS\n📍 KORZINKA CHILONZOR\n💳 HUMOCARD *1234"
	if r = o.do("POST", p, map[string]any{"text": income}, nil); r.body["type"] != "income" || r.body["categoryId"] != nil {
		t.Fatalf("income draft: %s", r.raw)
	}

	// Account matching: currency must match; two candidates → none.
	if r = o.do("POST", p, map[string]any{"text": "Payment $9.99, card *1234"}, nil); r.status != 200 || r.body["accountId"] != nil {
		t.Fatalf("USD on a UZS card: %s", r.raw)
	}
	other := o.do("POST", w.pa+"/accounts", map[string]any{"name": "Ikkinchi", "type": "card", "cardLast4": "1234"}, nil)
	expect(t, "second 1234 card", other, 201, "")
	if r = o.do("POST", p, map[string]any{"text": text}, nil); r.body["accountId"] != nil || r.body["balanceDiffMinor"] != nil {
		t.Fatalf("two candidates: %s", r.raw)
	}
	expect(t, "archive it", o.do("PATCH", w.pa+"/accounts/"+s(num(other, "id")), map[string]any{"archived": true}, nil), 200, "")
	if r = o.do("POST", p, map[string]any{"text": text}, nil); num(r, "accountId") != w.parentCard {
		t.Fatalf("archived candidate counted: %s", r.raw)
	}

	// The kid: its own card matches (B's and the parent's never), no learned categories.
	kidMsg := humoMsg("5678", "70.00", "100.00")
	r = w.kid.do("POST", p, map[string]any{"text": kidMsg}, nil)
	if r.status != 200 || num(r, "accountId") != w.kidCard || r.body["categoryId"] != nil {
		t.Fatalf("kid's draft: %s", r.raw)
	}
	noLeak(t, "kid's draft", r)
	if r = w.kid.do("POST", p, map[string]any{"text": text}, nil); r.status != 200 || r.body["accountId"] != nil || r.body["balanceDiffMinor"] != nil {
		t.Fatalf("kid with the parent's card: %s", r.raw)
	}
	noLeak(t, "kid with the parent's card", r)
	if r = w.outsider.do("POST", w.pb+"/bank-messages/parse", map[string]any{"text": kidMsg}, nil); num(r, "accountId") != w.accountB2 {
		t.Fatalf("B's own 5678: %s", r.raw)
	}

	// Roles and errors. The text never comes back in an error.
	expect(t, "viewer", w.roles["viewer"].do("POST", p, map[string]any{"text": text}, nil), 403, httpx.CodeForbidden)
	expect(t, "proxy", w.roles["proxy"].do("POST", p, map[string]any{"text": text}, nil), 200, "")
	expect(t, "outsider on A", w.outsider.do("POST", p, map[string]any{"text": text}, nil), 404, httpx.CodeNotFound)
	secret := "Salom MAXFIYMATN 123"
	r = o.do("POST", p, map[string]any{"text": secret}, nil)
	if r.status != 422 || fieldReason(r, "text") != "unrecognized" || strings.Contains(r.raw, "MAXFIY") {
		t.Fatalf("unrecognized: %s", r.raw)
	}
	if r = o.do("POST", p, map[string]any{"text": strings.Repeat("MAXFIY ", 300)}, nil); r.status != 422 || fieldReason(r, "text") != "too_long" || strings.Contains(r.raw, "MAXFIY") {
		t.Fatalf("too long: %s", r.raw)
	}
	expect(t, "empty", o.do("POST", p, map[string]any{"text": ""}, nil), 422, httpx.CodeValidationFailed)
	expect(t, "missing", o.do("POST", p, map[string]any{}, nil), 422, httpx.CodeValidationFailed)
	if r = o.do("POST", p, `{"text": "MAXFIY", "x": 1}`, nil); r.status != 400 || strings.Contains(r.raw, "MAXFIY") {
		t.Fatalf("unknown field: %s", r.raw)
	}
	if r = o.do("POST", p, `{"text": MAXFIY}`, nil); r.status != 400 || strings.Contains(r.raw, "MAXFIY") {
		t.Fatalf("bad json: %s", r.raw)
	}
	// Nothing was written by parsing.
	if n := sqlID(t, w.st, "SELECT count(*) FROM transactions WHERE household_id = $1 AND client_id IS NOT NULL", w.a); n != 1 {
		t.Fatalf("parsing wrote: %d keyed transactions", n)
	}
	if n := sqlID(t, w.st, "SELECT hits FROM entry_aliases WHERE household_id = $1 AND phrase = 'korzinka chilonzor'", w.a); n != 1 {
		t.Fatalf("parsing counted the phrase: %d", n)
	}
}

func TestParseBankPDFAPI(t *testing.T) {
	w := newKidsWorld(t)
	o := w.owner
	p := w.pa + "/bank-messages/parse-pdf"

	// Synthetic receipt PDF with cashback, fee, reference, and card *1234.
	b64 := simpleBankPDFBase64(
		"Card *1234",
		"Transaction ID pdf-tx-00112233",
		"Summa otpravitel: 17,000.00 UZS",
		"Merchant: CITY BUS",
		"Date: 11.09.2024 18:43:03",
		"Fee: 100.00 UZS",
		"Cashback: 340.00 UZS",
	)
	r := o.do("POST", p, map[string]any{"pdfBase64": b64}, nil)
	expect(t, "parse pdf", r, 200, "")
	if r.body["type"] != "expense" || num(r, "amountMinor") != 1_700_000 || r.body["cardLast4"] != "1234" ||
		num(r, "accountId") != w.parentCard || r.body["merchant"] != "CITY BUS" ||
		num(r, "cashbackMinor") != 34_000 || num(r, "feeMinor") != 10_000 ||
		r.body["existingTransactionId"] != nil || r.body["possibleDuplicateId"] != nil {
		t.Fatalf("pdf draft: %s", r.raw)
	}

	// Recording a similar SMS transaction triggers soft possibleDuplicateId before the PDF reference is saved.
	smsTx := o.do("POST", w.pa+"/transactions", map[string]any{
		"type": "expense", "amountMinor": 1_700_000, "accountId": w.parentCard,
		"categoryId": w.foodA, "occurredAt": "2024-09-11T13:45:00Z", "note": "BUS SMS",
	}, nil)
	expect(t, "sms tx", smsTx, 201, "")
	smsID := num(smsTx, "id")
	r = o.do("POST", p, map[string]any{"pdfBase64": b64}, nil)
	expect(t, "soft dup", r, 200, "")
	if r.body["existingTransactionId"] != nil || num(r, "possibleDuplicateId") != smsID {
		t.Fatalf("expected possibleDuplicateId=%d, got %s", smsID, r.raw)
	}

	// Recording with PDF's clientId sets exact existingTransactionId (and takes precedence over possibleDuplicateId).
	pdfCreated := o.do("POST", w.pa+"/transactions", map[string]any{
		"type": "expense", "amountMinor": 1_700_000, "accountId": w.parentCard,
		"categoryId": w.foodA, "occurredAt": "2024-09-11T13:43:03Z", "note": "CITY BUS",
		"clientId": r.body["clientId"], "cashbackMinor": 34_000, "cashbackAccountId": w.parentCash,
	}, nil)
	expect(t, "pdf tx", pdfCreated, 201, "")
	r = o.do("POST", p, map[string]any{"pdfBase64": b64}, nil)
	expect(t, "exact dup", r, 200, "")
	if num(r, "existingTransactionId") != num(pdfCreated, "id") || r.body["possibleDuplicateId"] != nil {
		t.Fatalf("expected exact duplicate, got %s", r.raw)
	}

	// Child sees draft (200), cashbackMinor stays null.
	kr := w.kid.do("POST", p, map[string]any{"pdfBase64": simpleBankPDFBase64("Oplata 5 000 UZS *5678", "Cashback 250 UZS")}, nil)
	expect(t, "kid parse pdf", kr, 200, "")
	if kr.body["cashbackMinor"] != nil {
		t.Fatalf("kid cashbackMinor leaked: %s", kr.raw)
	}

	// Role / error checks.
	expect(t, "viewer", w.roles["viewer"].do("POST", p, map[string]any{"pdfBase64": b64}, nil), 403, httpx.CodeForbidden)
	expect(t, "outsider", w.outsider.do("POST", p, map[string]any{"pdfBase64": b64}, nil), 404, httpx.CodeNotFound)
	expect(t, "bad base64 foreign is 404", w.outsider.do("POST", p, map[string]any{"pdfBase64": "%%%"}, nil), 404, httpx.CodeNotFound)
	if br := o.do("POST", p, map[string]any{"pdfBase64": "not-pdf"}, nil); br.status != 422 || fieldReason(br, "file") != "invalid" {
		t.Fatalf("invalid base64: %s", br.raw)
	}
	if ur := o.do("POST", p, map[string]any{"pdfBase64": base64.StdEncoding.EncodeToString([]byte("%PDF-1.4\n%MAXFIY"))}, nil); ur.status != 422 || fieldReason(ur, "file") != "unrecognized" || strings.Contains(ur.raw, "MAXFIY") {
		t.Fatalf("unrecognized pdf: %s", ur.raw)
	}
}

// A card-to-card receipt names two cards: the draft is the sender's payment,
// or, when only the receiving card is an account the caller sees, an income.
func TestParseTransferReceiptAPI(t *testing.T) {
	w := newKidsWorld(t)
	o := w.owner
	p := w.pa + "/bank-messages/parse-pdf"
	receipt := func(from, to, id, sum string) map[string]any {
		return map[string]any{"pdfBase64": simpleBankPDFBase64(
			"Yuboruvchi FIO NAMUNAYEV D", "Yuboruvchi kartasi 986035** **** "+from,
			"Qabul qiluvchi FIO SOBIROVA M", "Qabul qiluvchi kartasi 860014** **** "+to,
			"Sanasi 15.09.2026 14:20", "Operatsiya ID "+id,
			"O'tkazma summasi "+sum+" UZS", "Komissiya 100.00 UZS",
		)}
	}
	parse := func(c actor, name string, body map[string]any) resp {
		t.Helper()
		r := c.do("POST", p, body, nil)
		expect(t, name, r, 200, "")
		if r.body["suggestedTransfer"] != true {
			t.Fatalf("%s: not a transfer: %s", name, r.raw)
		}
		return r
	}

	// The parent's card *1234 sent it.
	sent := parse(o, "sent", receipt("1234", "9999", "7001234", "10 000.00"))
	if sent.body["type"] != "expense" || num(sent, "amountMinor") != 1_000_000 || num(sent, "accountId") != w.parentCard ||
		sent.body["cardLast4"] != "1234" || sent.body["merchant"] != "SOBIROVA M" || num(sent, "feeMinor") != 10_000 {
		t.Fatalf("sent: %s", sent.raw)
	}
	// It received it: the sender's fee is not the parent's.
	in := parse(o, "received", receipt("9999", "1234", "7001235", "10 000.00"))
	if in.body["type"] != "income" || num(in, "amountMinor") != 1_000_000 || num(in, "accountId") != w.parentCard ||
		in.body["cardLast4"] != "1234" || in.body["merchant"] != "NAMUNAYEV D" || in.body["feeMinor"] != nil {
		t.Fatalf("received: %s", in.raw)
	}
	// Neither card is known: the sender's side, the account is chosen by hand.
	if r := parse(o, "unknown cards", receipt("9999", "8888", "7001236", "10 000.00")); r.body["type"] != "expense" ||
		r.body["accountId"] != nil || r.body["cardLast4"] != "9999" {
		t.Fatalf("unknown cards: %s", r.raw)
	}
	// Both are: still the sender's side (the hint offers a transfer). The kid
	// sees only its own wallet, so for the kid the same receipt is an income.
	both := receipt("1234", "5678", "7001237", "10 000.00")
	if r := parse(o, "both cards", both); r.body["type"] != "expense" || num(r, "accountId") != w.parentCard {
		t.Fatalf("both cards: %s", r.raw)
	}
	kid := parse(w.kid, "kid received", both)
	if kid.body["type"] != "income" || num(kid, "accountId") != w.kidCard || kid.body["cardLast4"] != "5678" {
		t.Fatalf("kid received: %s", kid.raw)
	}

	// The operation number finds the recorded receipt again, also after the
	// sender's card became an account (the draft turns, its key does not).
	rec := o.do("POST", w.pa+"/transactions", map[string]any{
		"type": "income", "amountMinor": 1_000_000, "accountId": w.parentCard, "categoryId": w.salaryA,
		"occurredAt": in.body["occurredAt"], "clientId": in.body["clientId"],
	}, nil)
	expect(t, "record received", rec, 201, "")
	expect(t, "sender's account", o.do("POST", w.pa+"/accounts", map[string]any{"name": "Yangi karta", "type": "card", "cardLast4": "9999"}, nil), 201, "")
	again := parse(o, "again", receipt("9999", "1234", "7001235", "10 000.00"))
	if again.body["type"] != "expense" || num(again, "existingTransactionId") != num(rec, "id") {
		t.Fatalf("again: %s", again.raw)
	}
	// Another bank's operation with the same number is not that one.
	if r := parse(o, "same number", receipt("9999", "1234", "7001235", "25 000.00")); r.body["existingTransactionId"] != nil {
		t.Fatalf("same number, another sum: %s", r.raw)
	}
}

func TestParseReceiptAPI(t *testing.T) {
	w := newKidsWorld(t)
	o := w.owner
	p := w.pa + "/receipts/parse"
	// The vendor documentation's example shape: s is the fiscal sign, no sum.
	link := "https://ofd.soliq.uz/check?t=UZ170703100597&r=2421&c=20261115143205&s=514343190161"
	r := o.do("POST", p, map[string]any{"text": link}, nil)
	expect(t, "parse receipt", r, 200, "")
	if r.body["receiptRef"] != "UZ170703100597:2421:20261115143205:514343190161" || r.body["amountMinor"] != nil || r.body["currency"] != "UZS" ||
		r.body["occurredAt"] != "2026-11-15T09:32:05Z" || r.body["url"] != link || r.body["duplicate"] != false || r.body["existingTransactionId"] != nil {
		t.Fatalf("receipt draft: %s", r.raw)
	}
	if _, ok := r.body["amountMinor"]; !ok {
		t.Fatalf("ReceiptDraft lacks amountMinor: %s", r.raw)
	}
	ref := r.body["receiptRef"].(string)
	epi := o.do("POST", p, map[string]any{"text": "https://ofd.soliq.uz/epi?t=EZ000000000102&r=2121&c=20220929013159&s=420808230750"}, nil)
	if epi.body["receiptRef"] != "EZ000000000102:2121:20220929013159:420808230750:epi" ||
		epi.body["url"] != "https://ofd.soliq.uz/epi?t=EZ000000000102&r=2121&c=20220929013159&s=420808230750" {
		t.Fatalf("epi draft: %s", epi.raw)
	}
	// A look-alike is refused; the URL in the draft is never the input.
	for _, bad := range []string{"https://ofd.soliq.uz.evil.example/check?t=UZ1&r=1&c=20261115143205&s=1", "http://ofd.soliq.uz/check?t=UZ1&r=1&c=20261115143205&s=1",
		"https://user@ofd.soliq.uz/check?t=UZ1&r=1&c=20261115143205&s=1", "https://ofd.soliq.uz/other?t=UZ1&r=1&c=20261115143205&s=1", "chek MAXFIY"} {
		if r := o.do("POST", p, map[string]any{"text": bad}, nil); r.status != 422 || fieldReason(r, "text") != "unrecognized" || strings.Contains(r.raw, "MAXFIY") {
			t.Fatalf("%s: %s", bad, r.raw)
		}
	}
	if r := o.do("POST", p, map[string]any{"text": "https://ofd.soliq.uz/check?s=1&c=20261115143205&r=1&t=UZ1&utm=x"}, nil); r.body["url"] != "https://ofd.soliq.uz/check?t=UZ1&r=1&c=20261115143205&s=1" {
		t.Fatalf("canonical url: %s", r.raw)
	}

	// The parent records it with the sum they read; receiptUrl is rebuilt by
	// the server. A second time is 409 duplicate_receipt with the id.
	body := map[string]any{"type": "expense", "amountMinor": 4_500_050, "accountId": w.parentCash, "categoryId": w.foodA, "receiptRef": ref}
	created := o.do("POST", w.pa+"/transactions", body, nil)
	if created.status != 201 || created.body["receiptRef"] != ref || created.body["receiptUrl"] != link {
		t.Fatalf("record receipt: %s", created.raw)
	}
	id := num(created, "id")
	if g := o.do("GET", w.pa+"/transactions/"+strconv.FormatInt(id, 10), nil, nil); g.body["receiptUrl"] != link {
		t.Fatalf("get receipt url: %s", g.raw)
	}
	if g := o.do("GET", w.pa+"/transactions/"+strconv.FormatInt(w.txParent, 10), nil, nil); g.body["receiptUrl"] != nil {
		t.Fatalf("no receipt, url: %s", g.raw)
	}
	r = o.do("POST", w.pa+"/transactions", body, nil)
	expect(t, "duplicate", r, 409, httpx.CodeDuplicateReceipt)
	if d, _ := r.body["error"].(map[string]any)["details"].(map[string]any); d == nil || int64(d["transactionId"].(float64)) != id {
		t.Fatalf("duplicate details: %s", r.raw)
	}
	r = o.do("POST", p, map[string]any{"text": link}, nil)
	if r.body["duplicate"] != true || num(r, "existingTransactionId") != id {
		t.Fatalf("parse after recording: %s", r.raw)
	}
	// The kid cannot see the parent's transaction: duplicate, but no id.
	r = w.kid.do("POST", p, map[string]any{"text": link}, nil)
	if r.status != 200 || r.body["duplicate"] != true || r.body["existingTransactionId"] != nil {
		t.Fatalf("kid's receipt draft: %s", r.raw)
	}
	r = w.kid.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 4_500_050, "accountId": w.kidCash, "categoryId": w.foodA, "receiptRef": ref}, nil)
	expect(t, "kid records a recorded receipt", r, 409, httpx.CodeDuplicateReceipt)
	if strings.Contains(r.raw, "transactionId") {
		t.Fatalf("the kid learns the parent's transaction: %s", r.raw)
	}
	// Another household is another book: B may record the same receipt.
	rb := w.outsider.do("POST", w.pb+"/receipts/parse", map[string]any{"text": link}, nil)
	if rb.body["duplicate"] != false {
		t.Fatalf("B sees A's receipt: %s", rb.raw)
	}
	expect(t, "B records it", w.outsider.do("POST", w.pb+"/transactions", map[string]any{"type": "expense", "amountMinor": 1, "accountId": w.cashB,
		"categoryId": w.foodB, "receiptRef": ref}, nil), 201, "")
	// Deleting the transaction frees the receipt.
	expect(t, "delete", o.do("DELETE", w.pa+"/transactions/"+strconv.FormatInt(id, 10), nil, nil), 204, "")
	if r = w.kid.do("POST", p, map[string]any{"text": link}, nil); r.body["duplicate"] != false {
		t.Fatalf("after delete: %s", r.raw)
	}

	// Concurrent creates of one receipt: exactly one is recorded.
	ref2 := "UZ170703100597:999:20261115143205:1"
	var wg sync.WaitGroup
	statuses := make([]int, 8)
	for i := range 8 {
		wg.Go(func() {
			r := o.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 100, "accountId": w.parentCash,
				"categoryId": w.foodA, "receiptRef": ref2}, nil)
			statuses[i] = r.status
			if r.status == 409 && r.errCode() != httpx.CodeDuplicateReceipt {
				t.Errorf("concurrent duplicate: %s", r.raw)
			}
		})
	}
	wg.Wait()
	ok := 0
	for _, st := range statuses {
		switch st {
		case 201:
			ok++
		case 409:
		default:
			t.Fatalf("concurrent statuses %v", statuses)
		}
	}
	if ok != 1 || sqlID(t, w.st, "SELECT count(*) FROM transactions WHERE household_id = $1 AND receipt_ref = $2", w.a, ref2) != 1 {
		t.Fatalf("concurrent receipt recorded %d times (%v)", ok, statuses)
	}

	// receiptRef: expense only, in its format.
	r = o.do("POST", w.pa+"/transactions", map[string]any{"type": "income", "amountMinor": 1, "accountId": w.parentCash, "categoryId": w.salaryA, "receiptRef": ref2}, nil)
	if r.status != 422 || fieldReason(r, "receiptRef") != "not_allowed" {
		t.Fatalf("income with a receipt: %s", r.raw)
	}
	for _, bad := range []string{"UZ1:1:20261115143205", "UZ1:1:20261115143205:1:check", "UZ1:1:2026:1"} {
		r = o.do("POST", w.pa+"/transactions", map[string]any{"type": "expense", "amountMinor": 1, "accountId": w.parentCash, "categoryId": w.foodA, "receiptRef": bad}, nil)
		if r.status != 422 || fieldReason(r, "receiptRef") != "invalid" {
			t.Fatalf("bad receipt ref %s: %s", bad, r.raw)
		}
	}
	expect(t, "viewer", w.roles["viewer"].do("POST", p, map[string]any{"text": link}, nil), 403, httpx.CodeForbidden)
	expect(t, "viewer, junk", w.roles["viewer"].do("POST", p, map[string]any{"text": "junk"}, nil), 403, httpx.CodeForbidden)
	expect(t, "outsider on A", w.outsider.do("POST", p, map[string]any{"text": link}, nil), 404, httpx.CodeNotFound)
	if r = o.do("POST", p, map[string]any{"text": strings.Repeat("x", 601)}, nil); fieldReason(r, "text") != "too_long" {
		t.Fatalf("receipt too long: %s", r.raw)
	}
}

func TestRememberPhrase(t *testing.T) {
	w := newWorld(t)
	o := w.owner
	tx := w.pa + "/transactions"
	cafe := sqlID(t, w.st, "SELECT id FROM categories WHERE household_id = $1 AND system_key = 'cafe'", w.a)
	expect(t, "teach", o.do("POST", tx, map[string]any{"type": "expense", "amountMinor": 1, "accountId": w.cashA, "categoryId": cafe, "rememberPhrase": "EVOS  Magic-City"}, nil), 201, "")
	if got := sqlID(t, w.st, "SELECT category_id FROM entry_aliases WHERE household_id = $1 AND phrase = 'evos magic city'", w.a); got != cafe {
		t.Fatalf("learned %d", got)
	}
	// Teaching again moves the phrase to the new category.
	expect(t, "reteach", o.do("POST", tx, map[string]any{"type": "expense", "amountMinor": 1, "accountId": w.cashA, "categoryId": w.foodA, "rememberPhrase": "Evos magic city"}, nil), 201, "")
	r := o.do("POST", w.pa+"/bank-messages/parse", map[string]any{"text": "Pokupka: EVOS MAGIC CITY, karta *0000. summa: 10 000 UZS"}, nil)
	if num(r, "categoryId") != w.foodA {
		t.Fatalf("parse after teaching: %s", r.raw)
	}
	// Only for expense and income, and a usable phrase.
	acc := w.freshAccount()
	for name, body := range map[string]map[string]any{
		"transfer": {"type": "transfer", "amountMinor": 1, "accountId": w.cashA, "toAccountId": acc, "rememberPhrase": "x"},
		"blank":    {"type": "expense", "amountMinor": 1, "accountId": w.cashA, "categoryId": cafe, "rememberPhrase": " !!! "},
		"control":  {"type": "expense", "amountMinor": 1, "accountId": w.cashA, "categoryId": cafe, "rememberPhrase": "a\u0007b"},
	} {
		expect(t, "rememberPhrase "+name, o.do("POST", tx, body, nil), 422, httpx.CodeValidationFailed)
	}
	if n := sqlID(t, w.st, "SELECT count(*) FROM entry_aliases WHERE household_id = $1", w.a); n != 1 {
		t.Fatalf("aliases: %d", n)
	}
	// Another household's alias never answers A.
	r = w.outsider.do("POST", w.pb+"/bank-messages/parse", map[string]any{"text": "Pokupka: EVOS MAGIC CITY, karta *0000. summa: 10 000 UZS"}, nil)
	if r.body["categoryId"] != nil {
		t.Fatalf("B gets A's phrase: %s", r.raw)
	}
}

// TestSmartEntryNotLogged: the text of a bank message or a receipt reaches
// neither the access log nor an error log, whatever the outcome.
func TestSmartEntryNotLogged(t *testing.T) {
	var buf bytes.Buffer
	var mu sync.Mutex
	logger := slog.New(slog.NewTextHandler(writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return buf.Write(p)
	}), &slog.HandlerOptions{Level: slog.LevelDebug}))
	prev := slog.Default()
	slog.SetDefault(logger)
	defer slog.SetDefault(prev)

	st := testdb.Store(t)
	cfg, err := config.Load(func(k string) string { return devEnv[k] })
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(New(Deps{Config: cfg, Store: st, Version: "test", Log: logger, Bot: fakeBot("rozgor_test_bot")}).Handler)
	defer srv.Close()
	o := signIn(t, srv, "Ota")
	r := o.do("POST", "/api/v1/households", map[string]any{"name": "Uy"}, nil)
	pa := "/api/v1/households/" + strconv.FormatInt(num(r, "id"), 10)
	for _, c := range []struct{ path, body string }{
		{pa + "/bank-messages/parse", `{"text": "Oplata ➖ 1 000 UZS MAXFIYDOKON karta *1234"}`},
		{pa + "/bank-messages/parse", `{"text": "MAXFIYMATN"}`},
		{pa + "/bank-messages/parse", `{"text": "MAXFIYMATN", "extra": "MAXFIY2"}`},
		{pa + "/bank-messages/parse", `{"text": MAXFIY3}`},
		{pa + "/bank-messages/parse-pdf", `{"pdfBase64": "` + base64.StdEncoding.EncodeToString([]byte("%PDF-1.4\nMAXFIYPDF")) + `"}`},
		{pa + "/receipts/parse", `{"text": "https://ofd.soliq.uz/check?t=MAXFIYT&r=1&c=20261115143205&s=1"}`},
		{pa + "/receipts/parse", `{"text": "https://evil.example/MAXFIYURL"}`},
		{"/api/v1/households/999999/receipts/parse", `{"text": "MAXFIY4"}`},
	} {
		o.do("POST", c.path, c.body, nil)
	}
	mu.Lock()
	defer mu.Unlock()
	if strings.Contains(buf.String(), "MAXFIY") {
		t.Fatalf("the text reached the log:\n%s", buf.String())
	}
	if !strings.Contains(buf.String(), "/bank-messages/parse") {
		t.Fatalf("no access log at all:\n%s", buf.String())
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

var _ io.Writer = writerFunc(nil)

// TestPWAStatic: through the whole handler chain, /sw.js and the manifest
// come from the build with no-cache and the CSP that allows the own worker;
// a missing worker is a 404, not the app.
func TestPWAStatic(t *testing.T) {
	st := testdb.Store(t)
	cfg, err := config.Load(func(k string) string { return devEnv[k] })
	if err != nil {
		t.Fatal(err)
	}
	ui := fstest.MapFS{
		"index.html":           {Data: []byte("<!doctype html><title>app</title>")},
		"sw.js":                {Data: []byte("self.addEventListener('install', () => {})")},
		"manifest.webmanifest": {Data: []byte(`{"name":"Roʻzgʻor"}`)},
	}
	for _, c := range []struct {
		fs                     fstest.MapFS
		path, status, ct, body string
	}{
		{ui, "/sw.js", "200", "text/javascript; charset=utf-8", "addEventListener"},
		{ui, "/manifest.webmanifest", "200", "application/manifest+json", "Roʻzgʻor"},
		{fstest.MapFS{"index.html": ui["index.html"]}, "/sw.js", "404", "", ""},
	} {
		srv := httptest.NewServer(New(Deps{Config: cfg, Store: st, Version: "test", Log: slog.New(slog.NewTextHandler(io.Discard, nil)), WebUI: c.fs}).Handler)
		r := newClient(t, srv).do("GET", c.path, nil, nil)
		srv.Close()
		if strconv.Itoa(r.status) != c.status || (c.ct != "" && r.header.Get("Content-Type") != c.ct) || !strings.Contains(r.raw, c.body) ||
			strings.Contains(r.raw, "<title>app</title>") {
			t.Fatalf("%s: %d %v %q", c.path, r.status, r.header, r.raw)
		}
		if c.status == "200" && r.header.Get("Cache-Control") != "no-cache" {
			t.Fatalf("%s cache: %v", c.path, r.header)
		}
		if csp := r.header.Get("Content-Security-Policy"); !strings.Contains(csp, "worker-src 'self'") || !strings.Contains(csp, "manifest-src 'self'") {
			t.Fatalf("%s csp: %q", c.path, csp)
		}
	}
}

func TestParseBankBatchAndBalancesAPI(t *testing.T) {
	w := newKidsWorld(t)
	o := w.owner

	batchText := "HUMO Card, [26.11.2026 09:32]\n" +
		"💸 To'lov\n➖ 55.000,00 UZS\n📍 CLICK KOMMUNAL>TASHK\n💳 HUMOCARD *1234\n🕒 09:32 26.11.2026\n💰 1.426.851,28 UZS\n\n" +
		"HUMO Card, [26.11.2026 19:46]\n" +
		"💸 Amaliyot\n➖ 100.500,00 UZS\n📍 BRB P2P HUMODAN HUMO\n💳 HUMOCARD *1234\n🕒 19:46 26.11.2026\n💰 1.311.276,28 UZS\n\n" +
		"Salom bu xabar emas"

	// Only the message that does not say the direction is marked.
	changed := "ℹ️ Karta hisobi o'zgardi\n💸 300.000,00 UZS\n💳 HUMO-CARD *1234\n🕘 11:05 15.11.2026"
	rc := o.do("POST", w.pa+"/bank-messages/parse", map[string]any{"text": changed}, nil)
	expect(t, "parse changed", rc, 200, "")
	if rc.body["type"] != "income" || rc.body["directionAssumed"] != true || num(rc, "amountMinor") != 30_000_000 || num(rc, "accountId") != w.parentCard {
		t.Fatalf("changed: %s", rc.raw)
	}

	r := o.do("POST", w.pa+"/bank-messages/parse-batch", map[string]any{"text": batchText}, nil)
	expect(t, "parse batch", r, 200, "")
	items, _ := r.body["items"].([]any)
	if len(items) != 2 || num(r, "unrecognized") != 1 {
		t.Fatalf("batch result: %s", r.raw)
	}
	first := items[0].(map[string]any)
	second := items[1].(map[string]any)
	if first["directionAssumed"] != false || first["suggestedTransfer"] != false || second["suggestedTransfer"] != true || int64(second["amountMinor"].(float64)) != 10_050_000 {
		t.Fatalf("batch items: %s", r.raw)
	}
	expect(t, "viewer batch", w.roles["viewer"].do("POST", w.pa+"/bank-messages/parse-batch", map[string]any{"text": batchText}, nil), 403, httpx.CodeForbidden)
	expect(t, "unrecognized batch", o.do("POST", w.pa+"/bank-messages/parse-batch", map[string]any{"text": "Oddiy matn"}, nil), 422, httpx.CodeValidationFailed)

	// Balance sync: parent card *1234 holds 7 727 700 tiyin; *9999 is not in Roʻzgʻor.
	balText := "🔹 HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI *1234\n💵 80'000.00 UZS\n\n" +
		"🔹 HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI *9999\n💵 13'216.89 UZS"
	r = o.do("POST", w.pa+"/bank-balances/parse", map[string]any{"text": balText}, nil)
	expect(t, "parse balances", r, 200, "")
	cards, _ := r.body["cards"].([]any)
	if len(cards) != 2 {
		t.Fatalf("cards: %s", r.raw)
	}
	c0 := cards[0].(map[string]any)
	c1 := cards[1].(map[string]any)
	if int64(c0["accountId"].(float64)) != w.parentCard || int64(c0["balanceMinor"].(float64)) != 8_000_000 ||
		int64(c0["diffMinor"].(float64)) != 8_000_000-7_727_700 {
		t.Fatalf("matched card: %s", r.raw)
	}
	if c1["cardLast4"] != "9999" || c1["accountId"] != nil || int64(c1["balanceMinor"].(float64)) != 1_321_689 {
		t.Fatalf("unmatched card: %s", r.raw)
	}
	// Child never sees parent's card account in balance sync.
	rk := w.kid.do("POST", w.pa+"/bank-balances/parse", map[string]any{"text": balText}, nil)
	expect(t, "kid balances", rk, 200, "")
	noLeak(t, "kid balances", rk)
	if kcards := rk.body["cards"].([]any); kcards[0].(map[string]any)["accountId"] != nil {
		t.Fatalf("kid matched parent card: %s", rk.raw)
	}
	expect(t, "viewer balances", w.roles["viewer"].do("POST", w.pa+"/bank-balances/parse", map[string]any{"text": balText}, nil), 403, httpx.CodeForbidden)
}

type fakeDeliverer struct {
	mu        sync.Mutex
	calls     int
	lastTG    int64
	lastDraft ledger.BankDraft
}

func (f *fakeDeliverer) DeliverBankDraft(_ context.Context, telegramID, _, _ int64, _ string, d ledger.BankDraft) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.lastTG = telegramID
	f.lastDraft = d
	return true, nil
}

func TestIngestTokensAndBankWebhookAPI(t *testing.T) {
	st := testdb.Store(t)
	cfg, err := config.Load(func(k string) string { return devEnv[k] })
	if err != nil {
		t.Fatal(err)
	}
	deliv := &fakeDeliverer{}
	srv := httptest.NewServer(New(Deps{
		Config: cfg, Store: st, Version: "test",
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Bot: fakeBot("rozgor_test_bot"),
		DraftDeliverer: deliv,
	}).Handler)
	defer srv.Close()

	o := signIn(t, srv, "Ota")
	h := o.do("POST", "/api/v1/households", map[string]any{"name": "Uy"}, nil)
	expect(t, "hh", h, 201, "")
	hid := num(h, "id")
	pa := "/api/v1/households/" + strconv.FormatInt(hid, 10)
	card := o.do("POST", pa+"/accounts", map[string]any{"name": "Humo", "type": "card", "cardLast4": "1234", "openingBalanceMinor": 500_000_00}, nil)
	expect(t, "card", card, 201, "")

	// Create token: secret returned once, only hash persisted.
	created := o.do("POST", pa+"/ingest-tokens", map[string]any{"label": "Android MacroDroid"}, nil)
	expect(t, "create ingest token", created, 201, "")
	secret, _ := created.body["secret"].(string)
	tokID := num(created, "id")
	if !strings.HasPrefix(secret, "rzi_") || created.body["tokenPrefix"] != secret[:10] {
		t.Fatalf("created token: %s", created.raw)
	}
	listed := o.do("GET", pa+"/ingest-tokens", nil, nil)
	expect(t, "list ingest tokens", listed, 200, "")
	if strings.Contains(listed.raw, secret) {
		t.Fatalf("list leaked secret: %s", listed.raw)
	}

	// Phone calls POST /api/v1/ingest/bank with Bearer secret (no session cookie).
	phone := newClient(t, srv)
	msg := "💸 To'lov\n➖ 55.000,00 UZS\n📍 CLICK KOMMUNAL>TASHK\n💳 HUMOCARD *1234\n🕒 09:32 26.11.2026\n💰 445.000,00 UZS"
	ing := phone.do("POST", "/api/v1/ingest/bank", map[string]any{"text": msg}, map[string]string{"Authorization": "Bearer " + secret})
	expect(t, "ingest bank", ing, 200, "")
	if ing.body["status"] != "draft_sent" || deliv.calls != 1 {
		t.Fatalf("ingest result (%d calls): %s", deliv.calls, ing.raw)
	}
	draft := ing.body["draft"].(map[string]any)
	if int64(draft["amountMinor"].(float64)) != 5_500_000 || int64(draft["accountId"].(float64)) != num(card, "id") {
		t.Fatalf("ingest draft: %s", ing.raw)
	}
	// Nothing was written to the ledger automatically!
	if n := sqlID(t, st, "SELECT count(*) FROM transactions WHERE household_id = $1 AND type = 'expense'", hid); n != 0 {
		t.Fatalf("ingest auto-wrote %d transactions", n)
	}
	// lastUsedAt is now populated.
	listed = o.do("GET", pa+"/ingest-tokens", nil, nil)
	if listed.body["items"].([]any)[0].(map[string]any)["lastUsedAt"] == nil {
		t.Fatalf("lastUsedAt not updated: %s", listed.raw)
	}

	// Missing/invalid token → 401; unrecognized text → 422 without leaking text.
	expect(t, "no auth", phone.do("POST", "/api/v1/ingest/bank", map[string]any{"text": msg}, nil), 401, httpx.CodeUnauthorized)
	expect(t, "bad token", phone.do("POST", "/api/v1/ingest/bank", map[string]any{"text": msg}, map[string]string{"Authorization": "Bearer rzi_wrongtoken1234567890"}), 401, httpx.CodeUnauthorized)
	bad := phone.do("POST", "/api/v1/ingest/bank", map[string]any{"text": "MAXFIY oddiy xabar"}, map[string]string{"Authorization": "Bearer " + secret})
	if bad.status != 422 || strings.Contains(bad.raw, "MAXFIY") {
		t.Fatalf("bad ingest text: %s", bad.raw)
	}

	// After recording with clientId, ingest reports duplicate and does NOT push again.
	cats := o.do("GET", pa+"/categories", nil, nil)
	var catID int64
	for _, it := range cats.body["items"].([]any) {
		m := it.(map[string]any)
		if m["kind"] == "expense" {
			catID = int64(m["id"].(float64))
			break
		}
	}
	expect(t, "record tx", o.do("POST", pa+"/transactions", map[string]any{
		"type": "expense", "amountMinor": 5_500_000, "accountId": num(card, "id"), "categoryId": catID, "clientId": draft["clientId"],
	}, nil), 201, "")
	dup := phone.do("POST", "/api/v1/ingest/bank", map[string]any{"text": msg}, map[string]string{"Authorization": "Bearer " + secret})
	expect(t, "duplicate ingest", dup, 200, "")
	if dup.body["status"] != "duplicate" || deliv.calls != 1 {
		t.Fatalf("duplicate ingest pushed again (%d): %s", deliv.calls, dup.raw)
	}

	// Revoking token immediately blocks further ingest calls.
	expect(t, "revoke", o.do("DELETE", pa+"/ingest-tokens/"+strconv.FormatInt(tokID, 10), nil, nil), 204, "")
	expect(t, "revoked token", phone.do("POST", "/api/v1/ingest/bank", map[string]any{"text": msg}, map[string]string{"Authorization": "Bearer " + secret}), 401, httpx.CodeUnauthorized)

	// Per-user limit (5 active tokens).
	for i := range ledger.MaxIngestTokens {
		expect(t, "token "+strconv.Itoa(i), o.do("POST", pa+"/ingest-tokens", map[string]any{"label": "Phone " + strconv.Itoa(i)}, nil), 201, "")
	}
	expect(t, "6th token limit", o.do("POST", pa+"/ingest-tokens", map[string]any{"label": "Overflow"}, nil), 409, httpx.CodeLimitReached)
}
