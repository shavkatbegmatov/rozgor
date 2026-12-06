package smartentry

import (
	"reflect"
	"strings"
	"testing"
)

// The HUMO Card bot's answer to "Balans" (real shape, 2026-12-06; card
// digits and sums changed): every card on its own line with the bank's name,
// its balance on the next, a blank line between cards.
const humoBalances = "🔷 HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI *8015\n💵 301'150.01 UZS\n\n" +
	"🔷 HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI *7831\n💵 1'201'150.01 UZS\n\n" +
	"🔷 HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI *4417\n💵 50'776.28 UZS"

func TestParseBalances(t *testing.T) {
	cases := []struct {
		name string
		text string
		want []CardBalance
	}{
		{
			name: "humo card bot, real shape",
			text: humoBalances,
			want: []CardBalance{
				{CardLast4: "8015", AmountMinor: 30_115_001, Currency: "UZS"},
				{CardLast4: "7831", AmountMinor: 120_115_001, Currency: "UZS"},
				{CardLast4: "4417", AmountMinor: 5_077_628, Currency: "UZS"},
			},
		},
		{
			name: "one card on a money line",
			text: "🔷 HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI *4417\n💵 50'776.28 UZS",
			want: []CardBalance{{CardLast4: "4417", AmountMinor: 5_077_628, Currency: "UZS"}},
		},
		{
			name: "one card, labelled",
			text: "Karta 8600 **** **** 1234\nBalans: 1 500 000,00 soʻm",
			want: []CardBalance{{CardLast4: "1234", AmountMinor: 150_000_000, Currency: "UZS"}},
		},
		{
			name: "cards in two currencies",
			text: "💳 *1111\n💵 12 000.00 UZS\n💳 *2222\n💵 150.25 USD",
			want: []CardBalance{
				{CardLast4: "1111", AmountMinor: 1_200_000, Currency: "UZS"},
				{CardLast4: "2222", AmountMinor: 15_025, Currency: "USD"},
			},
		},
		{
			name: "russian, cyrillic",
			text: "Карта *5555\nОстаток: 2 000,00 сум\nКарта *6666\nОстаток: 0,00 сум",
			want: []CardBalance{
				{CardLast4: "5555", AmountMinor: 200_000, Currency: "UZS"},
				{CardLast4: "6666", AmountMinor: 0, Currency: "UZS"},
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := ParseBalances(c.text)
			if !ok {
				t.Fatalf("not recognised: %q", c.text)
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("got %+v\nwant %+v", got, c.want)
			}
		})
	}
}

func TestParseBalancesRefused(t *testing.T) {
	for name, text := range map[string]string{
		"a signed amount (a payment)": "💳 *1111\n💵 -12 000.00 UZS\n💳 *2222\n💵 150.25 USD",
		"a payment (ParseBank's)":     "💸 To'lov\n➖ 23.400,00 UZS\n📍 OCTOBANK YANDEX DELI\n💳 HUMOCARD *4417\n🕓 18:37 06.12.2026\n💰 51.276,28 UZS",
		"no card":                     "💵 301'150.01 UZS",
		"a card without its amount":   "🔷 HUMOCARD *8015\n💵 301'150.01 UZS\n\n🔷 HUMOCARD *7831",
		"an amount before the card":   "💵 100 UZS\n🔷 HUMOCARD *8015\n💵 301'150.01 UZS",
		"two amounts for one card":    "🔷 HUMOCARD *8015\n💵 301'150.01 UZS\n💵 12.00 USD",
		"the same card twice":         "🔷 *8015\n💵 1 UZS\n🔷 *8015\n💵 2 UZS",
		"one card, amount in words":   "Karta *8015: siz 50 000 soʻm yutib oldingiz",
		"a confirmation code":         "SMS kod: 4821. Hech kimga aytmang. Karta *8015\n💵 50 000 UZS",
		"not text":                    "\xff\xfe *8015 💵 1 UZS",
		"too long":                    strings.Repeat("🔷 *8015\n💵 1 UZS\n", 200),
	} {
		t.Run(name, func(t *testing.T) {
			if got, ok := ParseBalances(text); ok {
				t.Fatalf("recognised %q as %+v", text, got)
			}
		})
	}
	// More cards than MaxBalanceCards.
	var b strings.Builder
	for i := range MaxBalanceCards + 1 {
		b.WriteString("🔷 *" + string(rune('0'+i/10%10)) + "1" + string(rune('0'+i%10)) + "9\n💵 1 UZS\n")
	}
	if got, ok := ParseBalances(b.String()); ok {
		t.Fatalf("recognised %d cards", len(got))
	}
}
