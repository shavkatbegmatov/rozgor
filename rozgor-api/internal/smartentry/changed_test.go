package smartentry

import (
	"strings"
	"testing"
	"time"
)

// The HUMO Card bot's "the account has changed" alert (real shape, seen
// 2026-12-24 in a chat export; the sums, cards and times are invented): no
// sign, no word for the direction, no balance.
const (
	changedCard    = "ℹ️ Karta hisobi o'zgardi\n💸 300.000,00 UZS\n💳 HUMO-CARD *1234\n🕘 11:05 15.11.2026"
	changedAccount = "ℹ️ Hisobingiz oʻzgardi\n💸 1.250.000,00 UZS\n💳 HUMO-CARD *5678\n🕘 09:40 16.11.2026"
)

func TestParseBankChanged(t *testing.T) {
	for _, c := range []struct {
		text   string
		amount int64
		card   string
		at     *time.Time
	}{
		{changedCard, 30_000_000, "1234", at(2026, 11, 15, 11, 5, 0)},
		{changedAccount, 125_000_000, "5678", at(2026, 11, 16, 9, 40, 0)},
		{"Карта ҳисоби ўзгарди\n300 000 сўм\nКарта *1234\n15.11.2026 11:05", 30_000_000, "1234", at(2026, 11, 15, 11, 5, 0)},
	} {
		b, ok := ParseBank(c.text, tashkentLoc)
		if !ok || b.Direction != Income || !b.DirectionAssumed || b.AmountMinor != c.amount || b.Currency != "UZS" ||
			b.CardLast4 != c.card || b.OccurredAt == nil || !b.OccurredAt.Equal(*c.at) || b.Merchant != "" || b.BalanceAfterMinor != nil {
			t.Errorf("%q: %+v ok=%v", c.text, b, ok)
		}
		if cards, ok := ParseBalances(c.text); ok {
			t.Errorf("%q is a balance list: %+v", c.text, cards)
		}
		if cards, ok := ParseBankBalances(c.text); ok {
			t.Errorf("%q is a balance summary: %+v", c.text, cards)
		}
	}
	// What the message does say outranks the assumption.
	for add, dir := range map[string]string{
		"\n➖ yechildi": Expense, "\nOplata": Expense, "\nKirim": Income, "\nOtmena": Income,
	} {
		if b, ok := ParseBank(changedCard+add, tashkentLoc); !ok || b.Direction != dir || b.DirectionAssumed {
			t.Errorf("%q: %+v ok=%v", add, b, ok)
		}
	}
	if b, ok := ParseBank(strings.Replace(changedCard, "💸 ", "➖ ", 1), tashkentLoc); !ok || b.Direction != Expense || b.DirectionAssumed {
		t.Errorf("with a minus: %+v ok=%v", b, ok)
	}
	// Anything short of that very message is not guessed about.
	for name, text := range map[string]string{
		"no title":     strings.Replace(changedCard, "o'zgardi", "", 1),
		"another word": strings.Replace(changedCard, "Karta hisobi", "Tarif", 1),
		"no card":      strings.Replace(changedCard, "💳 HUMO-CARD *1234\n", "", 1),
		"no time":      strings.Replace(changedCard, "🕘 11:05 15.11.2026", "", 1),
		"no sum":       strings.Replace(changedCard, "300.000,00 UZS", "", 1),
		"a balance":    changedCard + "\n💰 900.000,00 UZS",
		"both signs":   strings.Replace(changedCard, "💸 ", "➖➕ jami ", 1),
		"contradicts":  changedCard + "\nOplata, popolnenie",
		"declined":     changedCard + "\nRad etildi",
	} {
		if b, ok := ParseBank(text, tashkentLoc); ok {
			t.Errorf("%s: recognised %+v", name, b)
		}
	}
	// A receipt has a form of its own: nothing is assumed there.
	if b, ok := parseReceiptText(changedCard, tashkentLoc); ok {
		t.Errorf("a receipt: %+v", b)
	}
}

// The alert's 💸 line is its second one: it does not start another message.
func TestSplitBankMessagesChanged(t *testing.T) {
	pay := "💸 To'lov\n➖ 55.000,00 UZS\n📍 SHOP\n💳 HUMOCARD *1234\n🕒 09:32 26.11.2026"
	for name, in := range map[string][]string{
		"one":        {changedCard},
		"two":        {changedCard, changedAccount},
		"among some": {pay, changedCard, pay, changedAccount},
	} {
		for _, sep := range []string{"\n", "\n\n", "\n\nHUMO Card, [26.11.2026 12:26]\n"} {
			got := SplitBankMessages(strings.Join(in, sep))
			if len(got) != len(in) {
				t.Errorf("%s, %q: %d messages: %q", name, sep, len(got), got)
				continue
			}
			for i, m := range got {
				if m != in[i] {
					t.Errorf("%s, %q: message %d is %q", name, sep, i, m)
				}
			}
		}
	}
}
