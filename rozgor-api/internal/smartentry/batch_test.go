package smartentry

import (
	"testing"
	"time"
)

func TestParseBankHumoBotFormats(t *testing.T) {
	bal := func(v int64) *int64 { return &v }
	at := func(y, mo, d, h, mi int) *time.Time {
		tm := time.Date(y, time.Month(mo), d, h, mi, 0, 0, tashkentLoc).UTC()
		return &tm
	}
	cases := []struct {
		name string
		text string
		want Bank
	}{
		{
			name: "humo tolov click kommunal",
			text: "💸 To'lov\n➖ 55.000,00 UZS\n📍 CLICK KOMMUNAL>TASHK\n💳 HUMOCARD *1234\n🕒 09:32 26.11.2026\n💰 1.426.851,28 UZS",
			want: Bank{
				Direction: Expense, AmountMinor: 5_500_000, Currency: "UZS", CardLast4: "1234",
				Merchant: "CLICK KOMMUNAL>TASHK", OccurredAt: at(2026, 11, 26, 9, 32), BalanceAfterMinor: bal(142_685_128),
				SuggestedTransfer: false,
			},
		},
		{
			name: "humo tolov tez qr",
			text: "💸 To'lov\n➖ 19.000,00 UZS\n📍 CLICK TEZ QR>Tashken\n💳 HUMOCARD *5678\n🕒 12:26 26.11.2026\n💰 13.216,89 UZS",
			want: Bank{
				Direction: Expense, AmountMinor: 1_900_000, Currency: "UZS", CardLast4: "5678",
				Merchant: "CLICK TEZ QR>Tashken", OccurredAt: at(2026, 11, 26, 12, 26), BalanceAfterMinor: bal(1_321_689),
				SuggestedTransfer: false,
			},
		},
		{
			name: "humo tolov p2p uzcard",
			text: "💸 To'lov\n➖ 15.075,00 UZS\n📍 BRB P2P HUMODAN UZCA\n💳 HUMOCARD *1234\n🕒 14:17 26.11.2026\n💰 1.411.776,28 UZS",
			want: Bank{
				Direction: Expense, AmountMinor: 1_507_500, Currency: "UZS", CardLast4: "1234",
				Merchant: "BRB P2P HUMODAN UZCA", OccurredAt: at(2026, 11, 26, 14, 17), BalanceAfterMinor: bal(141_177_628),
				SuggestedTransfer: true,
			},
		},
		{
			name: "humo amaliyot p2p humo",
			text: "💸 Amaliyot\n➖ 100.500,00 UZS\n📍 BRB P2P HUMODAN HUMO\n💳 HUMOCARD *1234\n🕒 19:46 26.11.2026\n💰 1.311.276,28 UZS",
			want: Bank{
				Direction: Expense, AmountMinor: 10_050_000, Currency: "UZS", CardLast4: "1234",
				Merchant: "BRB P2P HUMODAN HUMO", OccurredAt: at(2026, 11, 26, 19, 46), BalanceAfterMinor: bal(131_127_628),
				SuggestedTransfer: true,
			},
		},
		{
			name: "humo amaliyot income",
			text: "💸 Amaliyot\n➕ 500.000,00 UZS\n📍 BRB P2P UZCARDDAN HUMO\n💳 HUMOCARD *1234\n🕒 20:05 26.11.2026\n💰 1.811.276,28 UZS",
			want: Bank{
				Direction: Income, AmountMinor: 50_000_000, Currency: "UZS", CardLast4: "1234",
				Merchant: "BRB P2P UZCARDDAN HUMO", OccurredAt: at(2026, 11, 26, 20, 5), BalanceAfterMinor: bal(181_127_628),
				SuggestedTransfer: true,
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseBank(tc.text, tashkentLoc)
			if !ok {
				t.Fatalf("not recognised: %q", tc.text)
			}
			if got.Direction != tc.want.Direction || got.AmountMinor != tc.want.AmountMinor || got.Currency != tc.want.Currency ||
				got.CardLast4 != tc.want.CardLast4 || got.Merchant != tc.want.Merchant || got.SuggestedTransfer != tc.want.SuggestedTransfer {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
			if !eqTimePtr(got.OccurredAt, tc.want.OccurredAt) || !eqIntPtr(got.BalanceAfterMinor, tc.want.BalanceAfterMinor) {
				t.Fatalf("time/balance got (%v, %v), want (%v, %v)", got.OccurredAt, got.BalanceAfterMinor, tc.want.OccurredAt, tc.want.BalanceAfterMinor)
			}
		})
	}

	// Blocked card notice moves no money and must be rejected.
	blocked := "💳 HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI *2345\n\n🔒 Sizning kartangiz bank tomonidan bloklangan. Batafsil ma'lumot olish uchun bankingiz bilan bog'laning"
	if got, ok := ParseBank(blocked, tashkentLoc); ok {
		t.Fatalf("blocked card recognised as tx: %+v", got)
	}
}

func eqTimePtr(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}

func eqIntPtr(a, b *int64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func TestSplitBankMessages(t *testing.T) {
	m1 := "💸 To'lov\n➖ 55.000,00 UZS\n📍 CLICK KOMMUNAL>TASHK\n💳 HUMOCARD *1234\n🕒 09:32 26.11.2026\n💰 1.426.851,28 UZS"
	m2 := "💸 To'lov\n➖ 19.000,00 UZS\n📍 CLICK TEZ QR>Tashken\n💳 HUMOCARD *5678\n🕒 12:26 26.11.2026\n💰 13.216,89 UZS"
	m3 := "💸 Amaliyot\n➖ 100.500,00 UZS\n📍 BRB P2P HUMODAN HUMO\n💳 HUMOCARD *1234\n🕒 19:46 26.11.2026\n💰 1.311.276,28 UZS"

	// Blank-line separated.
	if got := SplitBankMessages(m1 + "\n\n" + m2 + "\n\n" + m3); len(got) != 3 {
		t.Fatalf("blank-line split: got %d (%v)", len(got), got)
	}
	// Telegram Desktop multi-copy format.
	tgCopy := "HUMO Card, [26.11.2026 09:32]\n" + m1 + "\n\nHUMO Card, [26.11.2026 12:26]\n" + m2
	if got := SplitBankMessages(tgCopy); len(got) != 2 {
		t.Fatalf("telegram copy split: got %d (%v)", len(got), got)
	} else {
		for i, chunk := range got {
			if _, ok := ParseBank(chunk, tashkentLoc); !ok {
				t.Fatalf("chunk %d failed ParseBank: %q", i, chunk)
			}
		}
	}
	// Stacked without blank lines.
	if got := SplitBankMessages(m1 + "\n" + m2); len(got) != 2 {
		t.Fatalf("stacked split: got %d (%v)", len(got), got)
	}
	// Single message with an internal blank line stays intact.
	withGap := "💸 To'lov\n➖ 55.000,00 UZS\n\n💳 HUMOCARD *1234\n🕒 09:32 26.11.2026"
	if got := SplitBankMessages(withGap); len(got) != 1 {
		t.Fatalf("single message with gap split into %d: %v", len(got), got)
	}
}

func TestParseBankBalances(t *testing.T) {
	humoMulti := "🔹 HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI *1111\n" +
		"💵 13'216.89 UZS\n\n" +
		"🔹 HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI *2222\n" +
		"💵 0.00 UZS\n\n" +
		"🔹 HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI *3333\n" +
		"💵 1'311'276.28 UZS"

	cards, ok := ParseBankBalances(humoMulti)
	if !ok || len(cards) != 3 {
		t.Fatalf("humo multi: ok=%v len=%d (%+v)", ok, len(cards), cards)
	}
	want := []BankCardBalance{
		{CardName: "HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI", CardLast4: "1111", BalanceMinor: 1_321_689, Currency: "UZS"},
		{CardName: "HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI", CardLast4: "2222", BalanceMinor: 0, Currency: "UZS"},
		{CardName: "HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI", CardLast4: "3333", BalanceMinor: 131_127_628, Currency: "UZS"},
	}
	for i := range want {
		if cards[i] != want[i] {
			t.Errorf("card[%d]: got %+v, want %+v", i, cards[i], want[i])
		}
	}

	// Single-card balance reply and single-line shape.
	single := "🔹 HUMOCARD MY BANK *4444\n💵 250.50 USD"
	if got, ok := ParseBankBalances(single); !ok || len(got) != 1 || got[0].CardLast4 != "4444" || got[0].BalanceMinor != 25_050 || got[0].Currency != "USD" {
		t.Fatalf("single card: ok=%v got=%+v", ok, got)
	}
	oneLine := "💳 UZCARD *5555 — 450 000,00 UZS"
	if got, ok := ParseBankBalances(oneLine); !ok || len(got) != 1 || got[0].CardLast4 != "5555" || got[0].BalanceMinor != 45_000_000 || got[0].CardName != "UZCARD" {
		t.Fatalf("one-line: ok=%v got=%+v", ok, got)
	}

	// Must NOT recognise transaction alerts, blocked cards, or promos.
	for _, bad := range []string{
		"💸 To'lov\n➖ 55.000,00 UZS\n📍 CLICK KOMMUNAL>TASHK\n💳 HUMOCARD *1234\n🕒 09:32 26.11.2026\n💰 1.426.851,28 UZS",
		"💸 Amaliyot\n➕ 50.000,00 UZS\n💳 HUMOCARD *1234\n💰 100.000,00 UZS",
		"💳 HUMOCARD BIZNESNI RIVOJLANTIRISH BANKI *2345\n🔒 Sizning kartangiz bank tomonidan bloklangan.",
		"AKSIYA! HUMOCARD *1234\n💵 100 000 UZS keshbek!",
		"Salom, bugun kechki ovqatga nima qilamiz?",
	} {
		if got, ok := ParseBankBalances(bad); ok {
			t.Errorf("should not recognise as balances: %q → %+v", bad, got)
		}
	}
}
