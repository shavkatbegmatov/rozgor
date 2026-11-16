package smartentry

import (
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/meter"
)

// ALL FIXTURES HERE ARE SYNTHETIC. They mirror the shape of the tax system's
// answer (POST …/api/payment, see receiptpage.go): the field names and their
// types — numbers printed the way Java prints doubles (5990.0, 641.79,
// 1.2345678E7), "dd.MM.yyyy HH:mm:ss" times, string product codes, the many
// null fields of extraInfo — as published in an open-source project's test
// fixture and read by the official web client. Merchants, terminals, codes and
// amounts are invented; no real receipt of anyone is copied. A real answer,
// when the owner provides one, is added here as a new case (without personal
// data).

// syntheticRef is the receipt the synthetic answers are about.
var syntheticRef = func() Receipt {
	r, ok := ParseRef("ZZ000000000001:123:20261114121540:100200300400")
	if !ok {
		panic("bad synthetic ref")
	}
	return r
}()

// syntheticFull: three lines — a piece, a weighed line with a tiny "other"
// deduction, a line with a discount — whose totals add up to card + cash.
const syntheticFull = `{
    "data": {
        "paymentId": "ZZ0000000000010000000000000123",
        "ns10Code": 26,
        "ns11Code": 9,
        "tin": 300000001,
        "terminalId": "ZZ000000000001",
        "paymentNo": "123",
        "paymentDate": "14.11.2026 12:15:40",
        "cashTotal": 0.0,
        "cardTotal": 216067.0,
        "vatTotal": 23149.57,
        "created": "14.11.2026 12:15:41",
        "updated": null,
        "fiscalSignHash": "00000000000000000000000000000000",
        "terminalStateId": 30,
        "isRefund": 0,
        "paymentDetails": [
            {
                "id": "ZZ0000000000010000000000000123-0",
                "name": "Ichimlik SINOV gazlangan, 0,25 l",
                "barcode": "4780000000001",
                "productCode": "02202002001010003",
                "productName": "Alkogolsiz ichimliklar",
                "labelErrorCode": "0111",
                "vatPercent": 12,
                "packageCode": "1218836",
                "packageName": "дона (алюмин банка)  0.25 литр",
                "voucher": 0,
                "refundPaymentId": "0",
                "comitentTin": 0,
                "productErrorCode": 0,
                "productGroup": 13,
                "price": 5990,
                "remains": 0,
                "vat": 641.79,
                "remainingVat": 0,
                "amount": 1,
                "discount": 0,
                "other": 0,
                "goodPrice": 0,
                "cardRatio": 1.0
            },
            {
                "id": "ZZ0000000000010000000000000123-1",
                "name": "Pishloq SINOV 45%, vazn",
                "barcode": "2064000",
                "productCode": "04060001001000000",
                "productName": "Pishloqlar",
                "vatPercent": 12,
                "packageName": "килограмм",
                "price": 23487.1,
                "vat": 2516.47,
                "amount": 0.29,
                "discount": 0,
                "other": 0.01
            },
            {
                "id": "ZZ0000000000010000000000000123-2",
                "name": "* Tagliklar SINOV 5*78",
                "barcode": null,
                "productCode": "09619002001000000",
                "productName": "Tagliklar",
                "vatPercent": 12,
                "packageName": null,
                "price": 219390.0,
                "vat": 19991.31,
                "amount": 1.0,
                "discount": 32800,
                "other": 0.09
            }
        ],
        "receiptType": 0,
        "refundPaymentId": "0",
        "extraInfo": {
            "fiscalSign": null,
            "companyName": "  \"SINOV SAVDO\"\tMAS` + "`" + `ULIYATI CHEKLANGAN JAMIYAT  ",
            "taxiInfoTin": null,
            "phoneNumber": null,
            "cardType": 2,
            "latitude": "41.30000000000000",
            "longitude": "69.20000000000000",
            "cardNumber": null,
            "address": "Toshkent shahri, Sinov tumani, 1-uy"
        },
        "labels": [],
        "kkmName": "POS2k",
        "kkmSerialNumber": "SINOV-0001"
    },
    "message": "Successfully",
    "status": 200,
    "success": true
}`

func TestParseReceiptPaymentFull(t *testing.T) {
	p, err := ParseReceiptPayment([]byte(syntheticFull), syntheticRef)
	if err != nil {
		t.Fatal(err)
	}
	if p.TotalMinor != 21_606_700 || p.Currency != "UZS" || p.VATMinor == nil || *p.VATMinor != 2_314_957 {
		t.Fatalf("totals: %+v", p)
	}
	if want := time.Date(2026, 11, 14, 7, 15, 40, 0, time.UTC); p.OccurredAt == nil || !p.OccurredAt.Equal(want) {
		t.Fatalf("time: %v", p.OccurredAt)
	}
	if p.Merchant != `"SINOV SAVDO" MAS`+"`"+`ULIYATI CHEKLANGAN JAMIYAT` {
		t.Fatalf("merchant %q", p.Merchant)
	}
	if len(p.Items) != 3 || p.ItemsTotalMinor() != p.TotalMinor {
		t.Fatalf("items %d, sum %d", len(p.Items), p.ItemsTotalMinor())
	}
	piece, weighed, discounted := p.Items[0], p.Items[1], p.Items[2]
	if piece.Name != "Ichimlik SINOV gazlangan, 0,25 l" || piece.Quantity != 1000 || piece.TotalMinor != 599_000 ||
		piece.DiscountMinor != 0 || piece.UnitPriceMinor() != 599_000 || piece.Unit != "дона (алюмин банка) 0.25 литр" ||
		*piece.VATMinor != 64_179 || *piece.VATPercent != 12 || piece.ProductCode != "02202002001010003" || piece.Barcode != "4780000000001" {
		t.Fatalf("piece: %+v", piece)
	}
	// 23 487.10 − 0.01 = 23 487.09 for 0.29 kg: 80 989.97 soʻm a kilogram.
	if weighed.Quantity != 290 || weighed.TotalMinor != 2_348_709 || weighed.DiscountMinor != 1 || weighed.UnitPriceMinor() != 8_098_997 ||
		weighed.Unit != "килограмм" {
		t.Fatalf("weighed: %+v", weighed)
	}
	// 219 390 − 32 800 − 0.09.
	if discounted.TotalMinor != 18_658_991 || discounted.DiscountMinor != 3_280_009 || discounted.Barcode != "" || discounted.Unit != "" ||
		discounted.Quantity.String() != "1" {
		t.Fatalf("discounted: %+v", discounted)
	}
}

// payment wraps lines in a minimal answer about syntheticRef.
func payment(total string, lines ...string) string {
	return `{"data":{"terminalId":"ZZ000000000001","paymentNo":"123","paymentDate":"14.11.2026 12:15:40",` +
		`"cashTotal":0.0,"cardTotal":` + total + `,"isRefund":0,"paymentDetails":[` + strings.Join(lines, ",") + `],` +
		`"extraInfo":{"companyName":"SINOV"}},"success":true}`
}

func TestParseReceiptPaymentCases(t *testing.T) {
	line := func(fields string) string {
		return `{"name":"Non","amount":1,"price":4000,"discount":0,"other":0` + fields + `}`
	}
	for _, c := range []struct {
		name  string
		body  string
		check func(p ReceiptPage) bool
	}{
		{"large total in Java's exponent form", payment("1.2345678E7", `{"name":"Televizor","amount":1,"price":1.2345678E7}`),
			func(p ReceiptPage) bool {
				return p.TotalMinor == 1_234_567_800 && p.Items[0].TotalMinor == 1_234_567_800
			}},
		{"numbers sent as strings", payment(`"4000.00"`, `{"name":"Non","amount":"2","price":"4000.00","vat":"428.57","vatPercent":"12"}`),
			func(p ReceiptPage) bool {
				l := p.Items[0]
				return p.TotalMinor == 400_000 && l.Quantity == 2000 && l.UnitPriceMinor() == 200_000 && *l.VATMinor == 42_857 && *l.VATPercent == 12
			}},
		{"cash and card add up", strings.Replace(payment("1500.5", line("")), `"cashTotal":0.0`, `"cashTotal":2499.5`, 1),
			func(p ReceiptPage) bool { return p.TotalMinor == 400_000 }},
		{"paymentNo as a number, terminal in other case", strings.Replace(strings.Replace(payment("4000", line("")), `"123"`, `123`, 1), "ZZ000000000001", "zz000000000001", 1),
			func(p ReceiptPage) bool { return len(p.Items) == 1 }},
		{"no lines", payment("4000"), func(p ReceiptPage) bool { return len(p.Items) == 0 && p.ItemsTotalMinor() == 0 }},
		{"name falls back to the product name", payment("4000", `{"name":"  ","productName":"Non mahsulotlari","amount":1,"price":4000}`),
			func(p ReceiptPage) bool { return p.Items[0].Name == "Non mahsulotlari" }},
		{"whitespace and control characters collapse", payment("4000", `{"name":"\tNon\u0000  \n  oq`+string(rune(0x200b))+` ","amount":1,"price":4000}`),
			func(p ReceiptPage) bool { return p.Items[0].Name == "Non oq" }},
		{"long name is cut", payment("4000", `{"name":"`+strings.Repeat("ш", 300)+`","amount":1,"price":4000}`),
			func(p ReceiptPage) bool { return utf8.RuneCountInString(p.Items[0].Name) == MaxItemNameRunes }},
		{"quantity rounds to thousandths", payment("4000", `{"name":"Ziravor","amount":0.0004,"price":10}`, `{"name":"Goʻsht","amount":1.23456,"price":3990}`),
			func(p ReceiptPage) bool { return p.Items[0].Quantity == 1 && p.Items[1].Quantity == 1235 }},
		{"odd VAT percent and bad codes are dropped", payment("4000", line(`,"vatPercent":12.5,"productCode":"ABC","barcode":"12 34"`)),
			func(p ReceiptPage) bool {
				return p.Items[0].VATPercent == nil && p.Items[0].ProductCode == "" && p.Items[0].Barcode == "" && p.Items[0].VATMinor == nil
			}},
		{"no time", strings.Replace(payment("4000", line("")), `"14.11.2026 12:15:40"`, `null`, 1),
			func(p ReceiptPage) bool { return p.OccurredAt == nil }},
		{"time without seconds", strings.Replace(payment("4000", line("")), `"14.11.2026 12:15:40"`, `"14.11.2026 12:15"`, 1),
			func(p ReceiptPage) bool {
				return p.OccurredAt != nil && p.OccurredAt.Equal(time.Date(2026, 11, 14, 7, 15, 0, 0, time.UTC))
			}},
		{"malformed time", strings.Replace(payment("4000", line("")), `"14.11.2026 12:15:40"`, `"2026-11-14T12:15:40"`, 1),
			func(p ReceiptPage) bool { return p.OccurredAt == nil }},
		{"no merchant", strings.Replace(payment("4000", line("")), `"extraInfo":{"companyName":"SINOV"}`, `"extraInfo":null`, 1),
			func(p ReceiptPage) bool { return p.Merchant == "" && p.VATMinor == nil }},
		{"missing terminal and number are not a mismatch", strings.Replace(strings.Replace(payment("4000", line("")), `"terminalId":"ZZ000000000001",`, ``, 1), `"paymentNo":"123",`, `"paymentNo":null,`, 1),
			func(p ReceiptPage) bool { return p.TotalMinor == 400_000 }},
	} {
		p, err := ParseReceiptPayment([]byte(c.body), syntheticRef)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !c.check(p) {
			t.Fatalf("%s: %+v", c.name, p)
		}
	}
}

func TestParseReceiptPaymentRejects(t *testing.T) {
	many := make([]string, MaxReceiptItems+1)
	for i := range many {
		many[i] = `{"name":"N","amount":1,"price":1}`
	}
	// 400 lines of 200 Cyrillic letters: ~160 KB of text, over MaxReceiptTextBytes.
	wordy := make([]string, 400)
	for i := range wordy {
		wordy[i] = `{"name":"` + strings.Repeat("ш", MaxItemNameRunes) + `","amount":1,"price":1}`
	}
	refund := func(from, to string) string { return strings.Replace(payment("4000"), from, to, 1) }
	for _, c := range []struct {
		name string
		body string
		want error
	}{
		{"the app's HTML shell", `<!doctype html><html lang="uz"><head><title>Soliq OFD</title></head><body><div id="root"></div></body></html>`, ErrPageUnreadable},
		{"empty", ``, ErrPageUnreadable},
		{"not found", `{"data":null,"message":"Chek topilmadi","status":404,"success":false}`, ErrPageUnreadable},
		{"success false with data", strings.Replace(payment("4000"), `"success":true`, `"success":false`, 1), ErrPageUnreadable},
		{"refund", refund(`"isRefund":0`, `"isRefund":1`), ErrPageRefund},
		{"refund as a boolean", refund(`"isRefund":0`, `"isRefund":true`), ErrPageRefund},
		{"refund as a string", refund(`"isRefund":0`, `"isRefund":"1"`), ErrPageRefund},
		{"refund of another kind of value", refund(`"isRefund":0`, `"isRefund":2`), ErrPageRefund},
		{"refund payment id", refund(`"isRefund":0`, `"isRefund":0,"refundPaymentId":"ZZ0000000000010000000000000099"`), ErrPageRefund},
		{"numeric refund payment id", refund(`"isRefund":0`, `"isRefund":0,"refundPaymentId":12`), ErrPageRefund},
		{"refund payment id in extraInfo", refund(`"companyName":"SINOV"`, `"companyName":"SINOV","refundPaymentId":"77"`), ErrPageRefund},
		{"refund payment id not text", refund(`"isRefund":0`, `"isRefund":0,"refundPaymentId":true`), ErrPageRefund},
		{"advance receipt", refund(`"isRefund":0`, `"isRefund":0,"receiptType":1`), ErrPageNotSale},
		{"credit receipt", refund(`"isRefund":0`, `"isRefund":0,"receiptType":2`), ErrPageNotSale},
		{"unknown receipt type", refund(`"isRefund":0`, `"isRefund":0,"receiptType":"x"`), ErrPageNotSale},
		{"negative other, positive discount", payment("4000", `{"name":"Non","amount":1,"price":4000,"discount":2,"other":-1}`), ErrPageUnreadable},
		{"negative discount, positive other", payment("4000", `{"name":"Non","amount":1,"price":4000,"discount":-1,"other":2}`), ErrPageUnreadable},
		{"lines' text over the limit", payment("4000", wordy...), ErrPageUnreadable},
		{"another terminal", strings.Replace(payment("4000"), "ZZ000000000001", "ZZ000000000002", 1), ErrPageMismatch},
		{"another number", strings.Replace(payment("4000"), `"123"`, `"124"`, 1), ErrPageMismatch},
		{"zero total", payment("0.0"), ErrPageUnreadable},
		{"negative total", payment("-5"), ErrPageUnreadable},
		{"total beyond the bound", payment("1.0E12"), ErrPageUnreadable},
		{"total not a number", payment(`"5 990"`), ErrPageUnreadable},
		{"huge exponent", payment("1E999999"), ErrPageUnreadable},
		{"line without quantity", payment("4000", `{"name":"Non","price":4000}`), ErrPageUnreadable},
		{"zero quantity", payment("4000", `{"name":"Non","amount":0,"price":4000}`), ErrPageUnreadable},
		{"negative price", payment("4000", `{"name":"Non","amount":1,"price":-4000}`), ErrPageUnreadable},
		{"discount above the price", payment("4000", `{"name":"Non","amount":1,"price":4000,"discount":5000}`), ErrPageUnreadable},
		{"negative deduction", payment("4000", `{"name":"Non","amount":1,"price":4000,"discount":-1}`), ErrPageUnreadable},
		{"nameless line", payment("4000", `{"name":"","amount":1,"price":4000}`), ErrPageUnreadable},
		{"too many lines", payment("4000", many...), ErrPageUnreadable},
		{"lines not an array", strings.Replace(payment("4000"), `"paymentDetails":[]`, `"paymentDetails":{}`, 1), ErrPageUnreadable},
	} {
		if _, err := ParseReceiptPayment([]byte(c.body), syntheticRef); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
	}
}

func TestUnitPrice(t *testing.T) {
	for _, c := range []struct {
		total int64
		q     meter.Quantity
		want  int64
	}{
		{599_000, 1000, 599_000}, {400_000, 2000, 200_000}, {100, 3000, 33}, {200, 3000, 67},
		{2_348_709, 290, 8_098_997}, {0, 1000, 0}, {5, 0, 0}, {MaxAmountMinor, 1, MaxAmountMinor},
	} {
		if got := UnitPrice(c.total, c.q); got != c.want {
			t.Errorf("UnitPrice(%d, %s) = %d, want %d", c.total, c.q, got, c.want)
		}
	}
}

// Values that still mean "a plain sale, not a refund".
func TestParseReceiptPaymentSaleMarkers(t *testing.T) {
	for name, body := range map[string]string{
		"isRefund false":              strings.Replace(payment("4000"), `"isRefund":0`, `"isRefund":false`, 1),
		"isRefund 0.0":                strings.Replace(payment("4000"), `"isRefund":0`, `"isRefund":0.0`, 1),
		"no isRefund":                 strings.Replace(payment("4000"), `"isRefund":0,`, ``, 1),
		"refund payment id zeros":     strings.Replace(payment("4000"), `"isRefund":0`, `"isRefund":0,"refundPaymentId":"000"`, 1),
		"refund payment id null":      strings.Replace(payment("4000"), `"isRefund":0`, `"isRefund":0,"refundPaymentId":null`, 1),
		"refund payment id empty":     strings.Replace(payment("4000"), `"isRefund":0`, `"isRefund":0,"refundPaymentId":""`, 1),
		"receiptType 0, null in info": strings.Replace(payment("4000"), `"companyName":"SINOV"`, `"companyName":"SINOV","refundPaymentId":null,"receiptType":null`, 1),
		"receiptType null":            strings.Replace(payment("4000"), `"isRefund":0`, `"isRefund":0,"receiptType":null`, 1),
	} {
		if _, err := ParseReceiptPayment([]byte(body), syntheticRef); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestLinesFit(t *testing.T) {
	for _, c := range []struct {
		amount, lines int64
		want          bool
	}{
		{21_606_700, 21_606_700, true}, {21_606_700, 21_606_700 - 216_067, true}, {21_606_700, 21_606_700 + 216_067, true},
		{21_606_700, 21_606_700 - 216_068, false}, {21_606_700, 21_606_700 + 216_068, false},
		{5_000, 5_100, true}, {5_000, 5_101, false}, {5_000, 0, false}, {100, 0, true},
	} {
		if got := LinesFit(c.amount, c.lines); got != c.want {
			t.Errorf("LinesFit(%d, %d) = %v", c.amount, c.lines, got)
		}
	}
}

func TestCleanText(t *testing.T) {
	rlo, zwj, shy := string(rune(0x202e)), string(rune(0x200d)), string(rune(0x00ad))
	for in, want := range map[string]string{
		"  a \t b\n\nc  ": "a b c", "\u0000x\u0007": "x", "": "", "\xff\xfe": "", "oʻgʻil": "oʻgʻil",
		"abc" + rlo + "fed": "abcfed", "a" + zwj + "b" + shy + "c": "abc", rlo + " x " + rlo: "x",
	} {
		if got := CleanText(in, 10); got != want {
			t.Errorf("CleanText(%q) = %q, want %q", in, got, want)
		}
	}
	if got := CleanText(strings.Repeat("ab ", 10), 5); got != "ab ab" {
		t.Errorf("cut: %q", got)
	}
}

// FuzzParseReceiptPayment: arbitrary input never panics, and a read answer
// stays within the bounds the database enforces.
func FuzzParseReceiptPayment(f *testing.F) {
	for _, s := range []string{syntheticFull, payment("1.2345678E7", `{"name":"x","amount":1E-30,"price":1E7}`), `{"data":{}}`, `[]`, `{"data":{"paymentDetails":[{}]}}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		p, err := ParseReceiptPayment([]byte(s), syntheticRef)
		if err != nil {
			return
		}
		if p.TotalMinor <= 0 || p.TotalMinor > MaxAmountMinor || len(p.Items) > MaxReceiptItems || utf8.RuneCountInString(p.Merchant) > MaxMerchantRunes {
			t.Fatalf("out of bounds: %+v", p)
		}
		for i, l := range p.Items {
			if l.Name == "" || utf8.RuneCountInString(l.Name) > MaxItemNameRunes || l.Quantity <= 0 || l.Quantity > meter.MaxQuantity ||
				l.TotalMinor < 0 || l.DiscountMinor < 0 || l.TotalMinor > MaxAmountMinor || utf8.RuneCountInString(l.Unit) > MaxItemUnitRunes {
				t.Fatalf("line %s out of bounds: %+v", strconv.Itoa(i), l)
			}
		}
	})
}
