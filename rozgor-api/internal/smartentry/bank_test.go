package smartentry

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// Most samples below are INVENTED: realistic shapes of Uzcard and Humo
// notifications (bank bots and SMS), not copies of real messages. A real
// sample, when one arrives, is added here as a case (and, if needed, as a row
// of bank_tables.go) — with its card digits, sums and personal details
// changed. Real shapes so far: the HUMO Card bot (@HUMOcardbot) payment
// notification and balance list (balances_test.go), seen 2026-12-06; the
// emoji were read off a screenshot.

var tashkentLoc = time.FixedZone("UTC+5", 5*3600)

func at(y int, m time.Month, d, h, mi, s int) *time.Time {
	t := time.Date(y, m, d, h, mi, s, 0, tashkentLoc).UTC()
	return &t
}

func i64(v int64) *int64 { return &v }

func TestParseBankRecognised(t *testing.T) {
	cases := []struct {
		name string
		text string
		want Bank
	}{
		{
			name: "humo bot, emoji lines",
			text: "💸 Oplata ➖ 45 000.00 UZS\n📍 KORZINKA CHILONZOR\n💳 HUMOCARD *1234\n🕓 14:32 15.11.2026\n💰 1 234 567.89 UZS",
			want: Bank{Direction: Expense, AmountMinor: 4_500_000, Currency: "UZS", CardLast4: "1234", Merchant: "KORZINKA CHILONZOR",
				OccurredAt: at(2026, 11, 15, 14, 32, 0), BalanceAfterMinor: i64(123_456_789)},
		},
		{
			name: "humo bot, top-up with plus",
			text: "🎉 Popolnenie ➕ 500 000,00 UZS\n💳 HUMOCARD *9876\n🕓 09:05 01.11.2026\n💰 612 345,10 UZS",
			want: Bank{Direction: Income, AmountMinor: 50_000_000, Currency: "UZS", CardLast4: "9876",
				OccurredAt: at(2026, 11, 1, 9, 5, 0), BalanceAfterMinor: i64(61_234_510)},
		},
		{
			// Real shape (HUMO Card bot): the title on its own line, the amount
			// on a ➖ line, thousands with dots and the tiyin after a comma.
			name: "humo card bot, real shape",
			text: "💸 To'lov\n➖ 23.400,00 UZS\n📍 OCTOBANK YANDEX DELI\n💳 HUMOCARD *4417\n🕓 18:37 06.12.2026\n💰 51.276,28 UZS",
			want: Bank{Direction: Expense, AmountMinor: 2_340_000, Currency: "UZS", CardLast4: "4417", Merchant: "OCTOBANK YANDEX DELI",
				OccurredAt: at(2026, 12, 6, 18, 37, 0), BalanceAfterMinor: i64(5_127_628)},
		},
		{
			name: "humo card bot, real shape, millions and a small sum",
			text: "💸 To'lov\n➖ 11.000.000,00 UZS\n📍 SQB MOBILE HUMO KK W\n💳 HUMOCARD *8812\n🕓 23:10 05.12.2026\n💰 301.150,01 UZS",
			want: Bank{Direction: Expense, AmountMinor: 1_100_000_000, Currency: "UZS", CardLast4: "8812", Merchant: "SQB MOBILE HUMO KK W",
				OccurredAt: at(2026, 12, 5, 23, 10, 0), BalanceAfterMinor: i64(30_115_001)},
		},
		{
			name: "humo card bot, real shape, under one thousand",
			text: "💸 Toʻlov\n➖ 500,00 UZS\n📍 OCTOBANK YANDEX DELI\n💳 HUMOCARD *4417\n🕓 19:18 06.12.2026\n💰 50.776,28 UZS",
			want: Bank{Direction: Expense, AmountMinor: 50_000, Currency: "UZS", CardLast4: "4417", Merchant: "OCTOBANK YANDEX DELI",
				OccurredAt: at(2026, 12, 6, 19, 18, 0), BalanceAfterMinor: i64(5_077_628)},
		},
		{
			name: "uzcard sms, one line, latin russian",
			text: "Pokupka: KORZINKA SUPERMARKET, UZ 15.11.26 14:32, karta ***1234. summa:45000.00 UZS, balans:1234567.89 UZS",
			want: Bank{Direction: Expense, AmountMinor: 4_500_000, Currency: "UZS", CardLast4: "1234", Merchant: "KORZINKA SUPERMARKET",
				OccurredAt: at(2026, 11, 15, 14, 32, 0), BalanceAfterMinor: i64(123_456_789)},
		},
		{
			name: "russian cyrillic sms",
			text: "Покупка 45 000,00 сум\nКарта: 8600 **** **** 1234\nМесто: EVOS MAGIC CITY\n15.11.2026 20:15:07\nОстаток: 1 000 000,00 сум",
			want: Bank{Direction: Expense, AmountMinor: 4_500_000, Currency: "UZS", CardLast4: "1234", Merchant: "EVOS MAGIC CITY",
				OccurredAt: at(2026, 11, 15, 20, 15, 7), BalanceAfterMinor: i64(100_000_000)},
		},
		{
			name: "uzbek latin, so'm with apostrophe",
			text: "Xarid: 125 500 so'm\nKarta: 8600 12** **** 4321\nSavdo nuqtasi: MAKRO YUNUSOBOD\nVaqt: 2026-11-14 18:40\nQoldiq: 2 345 000 so'm",
			want: Bank{Direction: Expense, AmountMinor: 12_550_000, Currency: "UZS", CardLast4: "4321", Merchant: "MAKRO YUNUSOBOD",
				OccurredAt: at(2026, 11, 14, 18, 40, 0), BalanceAfterMinor: i64(234_500_000)},
		},
		{
			name: "uzbek cyrillic",
			text: "Тўлов: 30 000 сўм\nКарта *5555\nҚолдиқ: 70 000 сўм",
			want: Bank{Direction: Expense, AmountMinor: 3_000_000, Currency: "UZS", CardLast4: "5555", BalanceAfterMinor: i64(7_000_000)},
		},
		{
			name: "incoming transfer outranks transfer",
			text: "Oʻtkazma kelib tushdi: +1 500 000 UZS\nKimdan: ALIYEV VALI\nKarta: *0001\n15.11.2026 10:00",
			want: Bank{Direction: Income, AmountMinor: 150_000_000, Currency: "UZS", CardLast4: "0001", Merchant: "ALIYEV VALI",
				OccurredAt: at(2026, 11, 15, 10, 0, 0)},
		},
		{
			name: "outgoing transfer",
			text: "Perevod s karty *1234 na kartu *5678: 200 000.00 UZS. Ostatok: 50 000.00 UZS",
			want: Bank{Direction: Expense, AmountMinor: 20_000_000, Currency: "UZS", CardLast4: "1234", BalanceAfterMinor: i64(5_000_000)},
		},
		{
			name: "cash withdrawal",
			text: "Снятие наличных: 1 000 000 UZS, ATM HAMKORBANK, карта *7777, доступно 3 000 000 UZS",
			want: Bank{Direction: Expense, AmountMinor: 100_000_000, Currency: "UZS", CardLast4: "7777", BalanceAfterMinor: i64(300_000_000)},
		},
		{
			name: "refund of a purchase is income",
			text: "Otmena pokupki: 45 000.00 UZS, KORZINKA, karta *1234",
			want: Bank{Direction: Income, AmountMinor: 4_500_000, Currency: "UZS", CardLast4: "1234"},
		},
		{
			name: "russian refund",
			text: "Возврат 12 000 сум. Карта *2468",
			want: Bank{Direction: Income, AmountMinor: 1_200_000, Currency: "UZS", CardLast4: "2468"},
		},
		{
			name: "english usd card",
			text: "Purchase USD 12.50 at AMAZON MKTPLACE, card *4444, 15/11/2026 08:01. Available balance USD 1,020.75",
			want: Bank{Direction: Expense, AmountMinor: 1_250, Currency: "USD", CardLast4: "4444",
				OccurredAt: at(2026, 11, 15, 8, 1, 0), BalanceAfterMinor: i64(102_075)},
		},
		{
			name: "dollar sign and euro",
			text: "Payment $9.99, card xx1122",
			want: Bank{Direction: Expense, AmountMinor: 999, Currency: "USD", CardLast4: "1122"},
		},
		{
			name: "euro thousands with dots, decimal comma",
			text: "Spisanie 1.234,56 EUR, karta *3333",
			want: Bank{Direction: Expense, AmountMinor: 123_456, Currency: "EUR", CardLast4: "3333"},
		},
		{
			name: "rubles",
			text: "Зачисление 15 000 руб. Карта *8888",
			want: Bank{Direction: Income, AmountMinor: 1_500_000, Currency: "RUB", CardLast4: "8888"},
		},
		{
			name: "no-break spaces and amount first",
			text: "45 000 UZS spisano s karty *1234. Ostatok 100 000 UZS",
			want: Bank{Direction: Expense, AmountMinor: 4_500_000, Currency: "UZS", CardLast4: "1234", BalanceAfterMinor: i64(10_000_000)},
		},
		{
			name: "doubled spaces and tabs",
			text: "Oplata  45  000.00\tUZS,  karta  *1234",
			want: Bank{Direction: Expense, AmountMinor: 4_500_000, Currency: "UZS", CardLast4: "1234"},
		},
		{
			name: "card emoji without a mask",
			text: "➖ 20 000 UZS\n💳 1234\n📍 YANDEX GO",
			want: Bank{Direction: Expense, AmountMinor: 2_000_000, Currency: "UZS", CardLast4: "1234", Merchant: "YANDEX GO"},
		},
		{
			name: "commas as thousands",
			text: "Toʻlov 1,250,000 UZS, karta *1010",
			want: Bank{Direction: Expense, AmountMinor: 125_000_000, Currency: "UZS", CardLast4: "1010"},
		},
		{
			name: "negative balance",
			text: "Oplata 10 000 UZS, karta *1234, balans: -5 000 UZS",
			want: Bank{Direction: Expense, AmountMinor: 1_000_000, Currency: "UZS", CardLast4: "1234", BalanceAfterMinor: i64(-500_000)},
		},
		{
			name: "balance in another currency is dropped",
			text: "Oplata 10.00 USD, karta *1234, balans 1 000 000 UZS",
			want: Bank{Direction: Expense, AmountMinor: 1_000, Currency: "USD", CardLast4: "1234"},
		},
		{
			name: "tabular receipt with cashback, fee, and sender name ignored",
			text: "Отправителя 986006******4321\nИмя отправителя ANVAR ALIMOV\n№ транзакции 99aabbcc-1122-3344-5566-77889900aabb\nДата транзакции 15.09.2024 14:20:05\nКомиссия отправителя 500.00 UZS\nСумма отправителя 25,000.00 UZS\nНазвание CAFE BAXOR\nКешбэк 1,250.00 UZS",
			want: Bank{Direction: Expense, AmountMinor: 2_500_000, Currency: "UZS", CardLast4: "4321",
				Merchant: "CAFE BAXOR", OccurredAt: at(2024, 9, 15, 14, 20, 5),
				CashbackMinor: i64(125_000), FeeMinor: i64(50_000), Reference: "99aabbcc-1122-3344-5566-77889900aabb"},
		},
		{
			name: "card number does not become the amount",
			text: "Xarid *1234 500 UZS",
			want: Bank{Direction: Expense, AmountMinor: 50_000, Currency: "UZS", CardLast4: "1234"},
		},
		{
			name: "time digits do not become the amount",
			text: "Oplata 14:32 234 500 UZS",
			want: Bank{Direction: Expense, AmountMinor: 23_450_000, Currency: "UZS"},
		},
		{
			name: "date before the amount",
			text: "Kirim 15.11.26 234 500 UZS",
			want: Bank{Direction: Income, AmountMinor: 23_450_000, Currency: "UZS", OccurredAt: at(2026, 11, 15, 0, 0, 0)},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := ParseBank(c.text, tashkentLoc)
			if !ok {
				t.Fatalf("not recognised: %q", c.text)
			}
			if got.Direction != c.want.Direction || got.AmountMinor != c.want.AmountMinor || got.Currency != c.want.Currency ||
				got.CardLast4 != c.want.CardLast4 || got.Merchant != c.want.Merchant {
				t.Fatalf("got %+v\nwant %+v", got, c.want)
			}
			if (got.OccurredAt == nil) != (c.want.OccurredAt == nil) || (got.OccurredAt != nil && !got.OccurredAt.Equal(*c.want.OccurredAt)) {
				t.Fatalf("occurredAt %v, want %v", got.OccurredAt, c.want.OccurredAt)
			}
			if (got.BalanceAfterMinor == nil) != (c.want.BalanceAfterMinor == nil) ||
				(got.BalanceAfterMinor != nil && *got.BalanceAfterMinor != *c.want.BalanceAfterMinor) {
				t.Fatalf("balance %v, want %v", deref(got.BalanceAfterMinor), deref(c.want.BalanceAfterMinor))
			}
			if (got.CashbackMinor == nil) != (c.want.CashbackMinor == nil) ||
				(got.CashbackMinor != nil && *got.CashbackMinor != *c.want.CashbackMinor) {
				t.Fatalf("cashback %v, want %v", deref(got.CashbackMinor), deref(c.want.CashbackMinor))
			}
			if (got.FeeMinor == nil) != (c.want.FeeMinor == nil) ||
				(got.FeeMinor != nil && *got.FeeMinor != *c.want.FeeMinor) {
				t.Fatalf("fee %v, want %v", deref(got.FeeMinor), deref(c.want.FeeMinor))
			}
			if got.Reference != c.want.Reference {
				t.Fatalf("reference %q, want %q", got.Reference, c.want.Reference)
			}
		})
	}
}

func deref(p *int64) any {
	if p == nil {
		return nil
	}
	return *p
}

func TestParseBankUnrecognised(t *testing.T) {
	for name, text := range map[string]string{
		"empty":                     "",
		"plain chat":                "Salom, ertaga uchrashamizmi?",
		"quick entry, no currency":  "non 5000",
		"amount without direction":  "45 000 UZS",
		"direction without amount":  "Pokupka KORZINKA karta *1234",
		"amount without a currency": "Pokupka 45000 karta *1234",
		"only a balance":            "Balans: 1 000 000 UZS",
		"contradicting keywords":    "Oplata 10 000 UZS, popolnenie",
		"sign against keyword":      "Popolnenie ➖ 10 000 UZS",
		"malformed groups":          "Oplata 1.2345 UZS",
		"date-like number":          "Oplata 15.11.26 UZS",
		"over the limit":            "Oplata 100 000 000 000 UZS",
		"zero":                      "Oplata 0 UZS",
		"invalid utf8":              "Oplata \xff 10 UZS",
	} {
		if got, ok := ParseBank(text, tashkentLoc); ok {
			t.Errorf("%s: recognised %+v", name, got)
		}
	}
	long := make([]byte, MaxBankText+1)
	for i := range long {
		long[i] = 'a'
	}
	if _, ok := ParseBank("Oplata 10 UZS "+string(long), nil); ok {
		t.Error("over-long text recognised")
	}
}

func TestParseBankDeterministicAndBounded(t *testing.T) {
	text := "Xarid: 125 500 so'm\nKarta: *4321\nSavdo nuqtasi: " + string(make([]rune, 0)) +
		"ОЧЕНЬ ДЛИННОЕ НАЗВАНИЕ МАГАЗИНА КОТОРОЕ НЕ ПОМЕЩАЕТСЯ В ВОСЕМЬДЕСЯТ СИМВОЛОВ НИКАК НИКАК НИКАК"
	a, ok1 := ParseBank(text, tashkentLoc)
	b, ok2 := ParseBank(text, tashkentLoc)
	if !ok1 || !ok2 || a.Merchant != b.Merchant || a.AmountMinor != b.AmountMinor {
		t.Fatalf("not deterministic: %+v %+v", a, b)
	}
	if n := len([]rune(a.Merchant)); n == 0 || n > MaxMerchantRunes {
		t.Fatalf("merchant length %d: %q", n, a.Merchant)
	}
}

// Messages that move no money are never drafts (fix round, reviewer's
// samples first).
func TestParseBankNotATransaction(t *testing.T) {
	for _, text := range []string{
		"Pokupka otklonena: 50 000 UZS. Nedostatochno sredstv. Karta *1234",
		"Операция отклонена. Покупка 50 000 UZS",
		"Kod podtverzhdeniya 123456 dlya oplaty 50 000 UZS",
		"Tasdiqlash kodi: 4821. Toʻlov 150 000 soʻm",
		"Aksiya! Pokupka ot 100 000 UZS",
		"Отказ. Оплата 10 000 UZS, карта *1234",
		"Оплата 10 000 UZS отказано",
		"Недостаточно средств. Списание 10 000 UZS",
		"Toʻlov rad etildi: 25 000 soʻm, karta *1234",
		"Toʻlov amalga oshmadi: 25 000 soʻm",
		"Muvaffaqiyatsiz toʻlov 25 000 soʻm",
		"Xarid bekor qilindi va rad etildi: 25 000 soʻm",
		"Purchase declined: 12.50 USD, card *4444",
		"Payment failed 12.50 USD",
		"Код подтверждения: 4821. Никому не сообщайте. Оплата 50 000 UZS",
		"SMS kod: 4821. Hech kimga aytmang. Toʻlov 50 000 soʻm",
		"Parol: 9911. Oplata 1 000 UZS",
		"Your OTP is 123456 for payment of 50.00 USD",
		"Chegirma 20%! Xarid 100 000 soʻmdan boshlab",
		"Скидка 10% при покупке от 100 000 сум",
		"Акция! Оплата 50 000 UZS — кешбэк",
	} {
		if got, ok := ParseBank(text, tashkentLoc); ok {
			t.Errorf("%q recognised: %+v", text, got)
		}
	}
	// A genuine reversal stays income; a transfer word that starts like a
	// reject word ("Oʻtkazma", "Otpravitel") is not one.
	for text, dir := range map[string]string{
		"Xarid bekor qilindi: 25 000 soʻm qaytarildi, karta *1234": Income,
		"Otmena operacii: 45 000 UZS, karta *1234":                 Income,
		"Oʻtkazma: 100 000 UZS, karta *1234":                       Expense,
		"Zachislenie 100 000 UZS. Otpravitel: ALIYEV VALI":         Income,
	} {
		if got, ok := ParseBank(text, tashkentLoc); !ok || got.Direction != dir {
			t.Errorf("%q: %+v %v, want %s", text, got, ok, dir)
		}
	}
}

// A fee is never the main amount; several currencies need one debited amount.
func TestParseBankAmountChoice(t *testing.T) {
	for _, c := range []struct {
		text   string
		amount int64
		cur    string
	}{
		{"Komissiya: 1 000 UZS\nPerevod: 100 000 UZS", 10_000_000, "UZS"},
		{"Perevod 100 000 UZS, komissiya 1 000 UZS, karta *1234", 10_000_000, "UZS"},
		{"Перевод 100 000 сум. Комиссия: 1 000 сум. Остаток: 5 000 сум", 10_000_000, "UZS"},
		{"Payment 50.00 USD, fee 1.00 USD", 5_000, "USD"},
		{"Toʻlov 30 000 soʻm, xizmat haqi 300 soʻm", 3_000_000, "UZS"},
		{"➖ 126 500.00 UZS\nOplata 10.00 USD, karta *1234", 12_650_000, "UZS"},
		{"Oplata 10.00 USD\n➖ 126 500.00 UZS", 12_650_000, "UZS"},
		{"Oplata 10 000 UZS, summa 10 000 UZS", 1_000_000, "UZS"},
	} {
		got, ok := ParseBank(c.text, tashkentLoc)
		if !ok || got.AmountMinor != c.amount || got.Currency != c.cur {
			t.Errorf("%q: %+v %v", c.text, got, ok)
		}
	}
	for _, text := range []string{
		"Oplata 10.00 USD (126 500.00 UZS), karta *1234",
		"➖ 10.00 USD\n➖ 126 500.00 UZS",
		"Komissiya: 1 000 UZS",
	} {
		if got, ok := ParseBank(text, tashkentLoc); ok {
			t.Errorf("%q recognised: %+v", text, got)
		}
	}
}

// The parser is linear: a 2000-character adversarial input costs about four
// times a 500-character one, never sixteen (the bound is loose for slow
// machines; a quadratic parser fails it by far).
func TestParseBankLinear(t *testing.T) {
	inputs := map[string]string{
		"dollar ones":      "1$ ",
		"bare numbers":     "1 ",
		"thousands chain":  "000 ",
		"balance labels":   "Balans 1 UZS ",
		"fee labels":       "Komissiya 1 UZS ",
		"masks":            "*1 ",
		"apostrophes":      "o'",
		"decimal dates":    "1.2.",
		"segments":         "1 UZS, ",
		"mixed currencies": "➖ 1 USD 2 UZS ",
		"words":            "pokupka ",
		"receiver fees":    "Receiver fee 1 UZS ",
		"sender rows":      "Sender *1234\n",
		"wrapped labels":   "Сумма 1 UZS\nотправителя\n",
		"service labels":   "A\nНазвание сервиса\nB\n",
	}
	// One run is shorter than a tick of the Windows clock (0.5–1 ms): a sample
	// is several of them, else a small input reads as 0s.
	const runs = 10
	cost := func(s string) time.Duration {
		best := time.Hour
		for range 4 {
			start := time.Now()
			for range runs {
				ParseBank(s, nil)
				parseReceiptText(s, nil)
			}
			best = min(best, time.Since(start)/runs)
		}
		return best
	}
	repeat := func(unit string, n int) string {
		var b strings.Builder
		for utf8.RuneCountInString(b.String())+utf8.RuneCountInString(unit) <= n {
			b.WriteString(unit)
		}
		return b.String()
	}
	for name, unit := range inputs {
		var small, large time.Duration
		linear := false
		for range 3 { // a busy machine may spoil one measurement, never three in a row
			small, large = cost(repeat(unit, 500)), cost(repeat(unit, MaxBankText))
			if linear = large <= 8*small+2*time.Millisecond && large <= 20*time.Millisecond; linear {
				break
			}
		}
		if !linear {
			t.Errorf("%s: %v for 2000 characters, %v for 500", name, large, small)
		}
	}
}
