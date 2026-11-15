package smartentry

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// FuzzParseBank: arbitrary input never panics, and a recognised message
// always carries a positive amount within MaxAmountMinor, a known currency,
// a direction, a four-digit card or none, a bounded merchant and balance.
func FuzzParseBank(f *testing.F) {
	for _, s := range []string{
		"💸 Oplata ➖ 45 000.00 UZS\n📍 KORZINKA\n💳 HUMOCARD *1234\n🕓 14:32 15.11.2026\n💰 1 234 567.89 UZS",
		"Pokupka: KORZINKA, UZ 15.11.26 14:32, karta ***1234. summa:45000.00 UZS, balans:1234567.89 UZS",
		"Покупка 45 000,00 сум\nКарта: 8600 **** **** 1234\nОстаток: 1 000 000,00 сум",
		"Purchase USD 12.50 at X, card *4444, 15/11/2026 08:01. Available balance USD 1,020.75",
		"Otmena pokupki: 45 000.00 UZS", "+99999999999.99 UZS kirim", "1.234.567,89 EUR spisanie",
		"", "➖", "*", "xx", "15.11.26", "14:32:", "9999999999999999999999 UZS oplata",
	} {
		f.Add(s)
	}
	cur := map[string]bool{"UZS": true, "USD": true, "EUR": true, "RUB": true}
	f.Fuzz(func(t *testing.T, s string) {
		b, ok := ParseBank(s, time.UTC)
		if !ok {
			return
		}
		if b.AmountMinor <= 0 || b.AmountMinor > MaxAmountMinor {
			t.Fatalf("amount %d out of range for %q", b.AmountMinor, s)
		}
		if !cur[b.Currency] || (b.Direction != Expense && b.Direction != Income) {
			t.Fatalf("currency %q direction %q for %q", b.Currency, b.Direction, s)
		}
		if b.CardLast4 != "" && (len(b.CardLast4) != 4 || strings.Trim(b.CardLast4, "0123456789") != "") {
			t.Fatalf("card %q for %q", b.CardLast4, s)
		}
		if !utf8.ValidString(b.Merchant) || utf8.RuneCountInString(b.Merchant) > MaxMerchantRunes {
			t.Fatalf("merchant %q for %q", b.Merchant, s)
		}
		if v := b.BalanceAfterMinor; v != nil && (*v > MaxBalanceMinor || *v < -MaxBalanceMinor) {
			t.Fatalf("balance %d for %q", *v, s)
		}
	})
}

// FuzzParseReceipt: never panics; an accepted link always has a valid
// reference and a canonical ofd.soliq.uz URL that parses back to the same
// receipt and equals the URL rebuilt from the reference.
func FuzzParseReceipt(f *testing.F) {
	for _, s := range []string{
		"https://ofd.soliq.uz/check?t=UZ170703100597&r=2421&c=20230104121801&s=514343190161",
		"https://ofd.soliq.uz/epi?t=EZ000000000102&r=2121&c=20220929013159&s=420808230750",
		"https://ofd.soliq.uz@evil/check?t=A&r=1&c=20261115143205&s=1", "", "https://", "%",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		r, ok := ParseReceipt(s)
		if !ok {
			return
		}
		if r.Currency != "UZS" || !strings.HasPrefix(r.URL, "https://"+ReceiptHost+"/") {
			t.Fatalf("receipt %+v for %q", r, s)
		}
		again, ok := ParseReceipt(r.URL)
		if u, ok2 := ReceiptURL(r.Ref()); !ok || !ok2 || again.Ref() != r.Ref() || again.URL != r.URL || u != r.URL {
			t.Fatalf("canonical url %q does not round-trip (%q)", r.URL, s)
		}
	})
}
