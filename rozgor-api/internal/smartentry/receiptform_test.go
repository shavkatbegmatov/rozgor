package smartentry

import (
	"strings"
	"testing"
)

// The layouts below are REAL: the rows ExtractPDFText gives for transfer and
// payment receipts of four banking apps (seen 2026-12-22), including labels
// and values the page breaks over two rows. Every name, card, sum, date and
// identifier in them is INVENTED.

const (
	// BRB mobile: "Operatsiya ID", labels in Uzbek, the total under "Jami".
	brbReceipt = "✓\n250 000.00 UZS\nMuvaffaqiyatli\nYuboruvchi FIO NAMUNAYEV D\nYuboruvchi kartasi 986035** **** 4321\n" +
		"Qabul qiluvchi FIO SOBIROVA M\nQabul qiluvchi kartasi 860014** **** 8765\nBiznesni rivojlantirish banki\n" +
		"Sanasi 15.09.2026 • 14:20\nATxKB MATBUOT XIZMATI\nmobilesupport@example.uz\nOperatsiya ID 7001234\nTel: 1234\n" +
		"O'tkazma summasi 250 000.00 UZS\nKomissiya 1 250.00 UZS\nJami\n251 250.00 UZS"

	// "ID операции", the sum in сум with a decimal comma.
	chequeReceipt = "ID операции 8005678\nОтправитель NAMUNAYEV DILSHOD\nКарта отправителя 986035******4321\n" +
		"Получатель SOBIROVA MALIKA\nКарта получателя 860014******8765\nДата 15.09.2026 14:20:05\n" +
		"Тип операции Перевод на карту\nСумма 75 500,50 сум"

	// "Откуда" / "Куда", the month in words, no direction word; the receipt
	// number stands above and below its label.
	kvitReceipt = "Успешная транзакция\n320 000.00 UZS\nКомиссия: 0.00 UZS\n1a2b3c4d-1111-2222-3333-4d\n№ квитанции\n5e6f708192\n" +
		"Дата 12 марта 2026 09:07\nОтправитель NAMUNAYEV DILSHOD\nОткуда 986035******4321\nПолучатель SOBIROVA MALIKA\nКуда 860014******8765"

	// The same app, a service instead of a receiver: its name wraps too.
	kvitServiceReceipt = "Успешная транзакция\n64 000.00 UZS\nДата 3 августа 2026 21:45\nОтправитель NAMUNAYEV DILSHOD\n" +
		"Откуда 986035******4321\nBRB P2P HUMODAN\nНазвание сервиса\nUZCARDGA"

	// "Sender" / "Receiver" in English. "Received date" is not an income.
	senderReceipt = "Sender 986035******4321\nSender name NAMUNAYEV DILSHOD\nReceiver 860014******8765\nReceiver name SOBIROVA MALIKA\n" +
		"Transaction ID 0a1b2c3d-4444-5555-6666-777788889999\nTransaction date 15.09.2026 14:20:05\nReceived date 15.09.2026 14:20:09\n" +
		"Receiver fee 10.00 UZS\nReceiver amount 499,990.00 UZS\nSender fee 2,500.00 UZS\nSender amount 500,000.00 UZS"

	// The Russian labels of the same app in a narrow column: the second word
	// of a label falls to the next row.
	narrowReceipt = "Отправителя 986035******4321\nИмя NAMUNAYEV DILSHOD\nотправителя\n№ транзакции 0a1b2c3d-4444-5555-6666-777788889999\n" +
		"Дата 15.09.2026 14:20:05\nтранзакции\nКомиссия 0.00 UZS\nотправителя\nСумма 48,300.00 UZS\nотправителя\nНазвание SHAHAR APTEKA\n" +
		"Информация orderId : 99998888-aaaa-4bbb-8ccc-111122223333 invoice :"
)

func TestParseReceiptForms(t *testing.T) {
	cases := []struct {
		name, text string
		want       Bank
	}{
		{"brb", brbReceipt, Bank{Direction: Expense, AmountMinor: 25_000_000, Currency: "UZS", CardLast4: "4321", Merchant: "SOBIROVA M",
			OccurredAt: at(2026, 9, 15, 14, 20, 0), FeeMinor: i64(125_000), Reference: "7001234", SuggestedTransfer: true,
			Transfer: &CardTransfer{ToCardLast4: "8765", FromName: "NAMUNAYEV D"}}},
		{"cheque", chequeReceipt, Bank{Direction: Expense, AmountMinor: 7_550_050, Currency: "UZS", CardLast4: "4321", Merchant: "SOBIROVA MALIKA",
			OccurredAt: at(2026, 9, 15, 14, 20, 5), Reference: "8005678", SuggestedTransfer: true,
			Transfer: &CardTransfer{ToCardLast4: "8765", FromName: "NAMUNAYEV DILSHOD"}}},
		{"kvitansiya", kvitReceipt, Bank{Direction: Expense, AmountMinor: 32_000_000, Currency: "UZS", CardLast4: "4321", Merchant: "SOBIROVA MALIKA",
			OccurredAt: at(2026, 3, 12, 9, 7, 0), Reference: "1a2b3c4d-1111-2222-3333-4d5e6f708192", SuggestedTransfer: true,
			Transfer: &CardTransfer{ToCardLast4: "8765", FromName: "NAMUNAYEV DILSHOD"}}},
		{"kvitansiya, service", kvitServiceReceipt, Bank{Direction: Expense, AmountMinor: 6_400_000, Currency: "UZS", CardLast4: "4321",
			Merchant: "BRB P2P HUMODAN UZCARDGA", OccurredAt: at(2026, 8, 3, 21, 45, 0), SuggestedTransfer: true}},
		{"sender and receiver", senderReceipt, Bank{Direction: Expense, AmountMinor: 50_000_000, Currency: "UZS", CardLast4: "4321", Merchant: "SOBIROVA MALIKA",
			OccurredAt: at(2026, 9, 15, 14, 20, 5), FeeMinor: i64(250_000), Reference: "0a1b2c3d-4444-5555-6666-777788889999", SuggestedTransfer: true,
			Transfer: &CardTransfer{ToCardLast4: "8765", FromName: "NAMUNAYEV DILSHOD"}}},
		{"narrow labels", narrowReceipt, Bank{Direction: Expense, AmountMinor: 4_830_000, Currency: "UZS", CardLast4: "4321", Merchant: "SHAHAR APTEKA",
			OccurredAt: at(2026, 9, 15, 14, 20, 5), Reference: "0a1b2c3d-4444-5555-6666-777788889999"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := parseReceiptText(tc.text, tashkentLoc)
			if !ok {
				t.Fatal("not recognised")
			}
			checkBank(t, got, tc.want)
		})
	}
}

// The receiving side of a transfer receipt.
func TestBankReceived(t *testing.T) {
	b, ok := parseReceiptText(senderReceipt, tashkentLoc)
	if !ok {
		t.Fatal("not recognised")
	}
	b.BalanceAfterMinor, b.CashbackMinor = i64(100), i64(5)
	got := b.Received()
	checkBank(t, got, Bank{Direction: Income, AmountMinor: 50_000_000, Currency: "UZS", CardLast4: "8765", Merchant: "NAMUNAYEV DILSHOD",
		OccurredAt: at(2026, 9, 15, 14, 20, 5), Reference: "0a1b2c3d-4444-5555-6666-777788889999", SuggestedTransfer: true})
	if b.Direction != Expense || b.Transfer == nil {
		t.Fatalf("Received changed its receiver: %+v", b)
	}
	single := Bank{Direction: Expense, AmountMinor: 100, Currency: "UZS", CardLast4: "4321"}
	checkBank(t, single.Received(), single) // names no second card
}

// What the layout rules must not do.
func TestParseReceiptFormsBounds(t *testing.T) {
	// A failed transfer is no transaction, whatever cards it names.
	for _, status := range []string{"Muvaffaqiyatsiz", "Rad etildi"} {
		if b, ok := parseReceiptText(strings.Replace(brbReceipt, "Muvaffaqiyatli", status, 1), tashkentLoc); ok {
			t.Errorf("%s: %+v", status, b)
		}
	}
	if b, ok := parseReceiptText(strings.Replace(kvitReceipt, "Успешная", "Неуспешная", 1), tashkentLoc); ok {
		t.Errorf("неуспешная: %+v", b)
	}
	// A returned transfer is money back: the keywords decide, not the cards.
	if b, ok := parseReceiptText(strings.Replace(chequeReceipt, "Перевод на карту", "Возврат перевода", 1), tashkentLoc); !ok || b.Direction != Income || b.Transfer != nil {
		t.Errorf("returned: ok=%v %+v", ok, b)
	}
	// An incoming notification that names the sender's card stays an income.
	in, ok := ParseBank("Входящий перевод\nОтправитель: 986035******4321\nСумма: 100 000 UZS\n15.09.2026 14:20", tashkentLoc)
	if !ok || in.Direction != Income || in.Transfer != nil {
		t.Errorf("incoming: ok=%v %+v", ok, in)
	}
	in, ok = ParseBank("Зачисление\nОтправитель: 986035******4321\nСумма: 100 000 UZS\n15.09.2026 14:20", tashkentLoc)
	if !ok || in.Direction != Income {
		t.Errorf("credited: ok=%v %+v", ok, in)
	}
	// A notification that names only a sender and no direction is not guessed.
	if b, ok := ParseBank("Отправитель: 986035******4321\n100 000 UZS\n15.09.2026 14:20", tashkentLoc); ok {
		t.Errorf("sender only: %+v", b)
	}
	// Rows around a label are joined only when they are one value: not a
	// labelled neighbour, and a receipt number only when it is a whole UUID.
	for _, tc := range []struct{ in, want string }{
		{"Откуда 1\nНазвание сервиса\nUZCARDGA", "Откуда 1\nНазвание сервиса\nUZCARDGA"},
		{"BRB P2P\nНазвание сервиса\nДата 1 мая 2026", "BRB P2P\nНазвание сервиса\nДата 1 мая 2026"},
		{"Комиссия: 0.00 UZS\n№ квитанции\nДата 1 мая 2026", "Комиссия: 0.00 UZS\n№ квитанции\nДата 1 мая 2026"},
		{"1a2b3c4d-1111-2222-3333-4d\n№ квитанции\nzz", "1a2b3c4d-1111-2222-3333-4d\n№ квитанции\nzz"},
		{"отправителя\nСумма 1 UZS", "отправителя\nСумма 1 UZS"},
		{"SHAHAR APTEKA\nотправителя", "SHAHAR APTEKA\nотправителя"},
		{"Сумма 1 UZS\nотправителя\nотправителя", "Сумма отправителя 1 UZS\nотправителя"},
		{"№ квитанции", "№ квитанции"},
		{"", ""},
	} {
		if got := unwrapReceipt(tc.in); got != tc.want {
			t.Errorf("unwrapReceipt(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestFindTimeMonthNames(t *testing.T) {
	for in, want := range map[string]*Civil{
		"12 марта 2026 09:07":       {2026, 3, 12, 9, 7, 0},
		"Дата 1 мая 2026":           {2026, 5, 1, 0, 0, 0},
		"31 декабря 2025 23:59:58":  {2025, 12, 31, 23, 59, 58},
		"30 февраля 2026":           nil,
		"112 марта 2026":            nil,
		"12 мартини 2026":           nil,
		"12 марта 20261":            nil,
		"05.06.2026, не 1 мая 2020": {2026, 6, 5, 0, 0, 0},
	} {
		got := findTime(in)
		if (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Errorf("findTime(%q) = %v, want %v", in, got, want)
		}
	}
}

func checkBank(t *testing.T, got, want Bank) {
	t.Helper()
	num := func(p *int64) int64 {
		if p == nil {
			return -1
		}
		return *p
	}
	if got.Direction != want.Direction || got.AmountMinor != want.AmountMinor || got.Currency != want.Currency ||
		got.CardLast4 != want.CardLast4 || got.Merchant != want.Merchant || got.Reference != want.Reference ||
		got.SuggestedTransfer != want.SuggestedTransfer {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
	if num(got.FeeMinor) != num(want.FeeMinor) || num(got.CashbackMinor) != num(want.CashbackMinor) || num(got.BalanceAfterMinor) != num(want.BalanceAfterMinor) {
		t.Errorf("fee %d, cashback %d, balance %d; want %d, %d, %d", num(got.FeeMinor), num(got.CashbackMinor), num(got.BalanceAfterMinor),
			num(want.FeeMinor), num(want.CashbackMinor), num(want.BalanceAfterMinor))
	}
	if (got.OccurredAt == nil) != (want.OccurredAt == nil) || (got.OccurredAt != nil && !got.OccurredAt.Equal(*want.OccurredAt)) {
		t.Errorf("occurredAt %v, want %v", got.OccurredAt, want.OccurredAt)
	}
	if (got.Transfer == nil) != (want.Transfer == nil) || (got.Transfer != nil && *got.Transfer != *want.Transfer) {
		t.Errorf("transfer %+v, want %+v", got.Transfer, want.Transfer)
	}
}
