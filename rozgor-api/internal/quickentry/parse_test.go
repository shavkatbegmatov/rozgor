package quickentry

import (
	"errors"
	"slices"
	"testing"
)

const som = 100 // minor units per major unit

func s(v string) *string { return &v }

type parseCase struct {
	in     string
	amount int64
	cur    string
	kind   Kind // "" means Expense
	cat    string
	acc    AccountHint
	days   int
	note   *string // nil: not checked
	err    error
}

var parseCases = []parseCase{
	// --- The examples from the brief.
	{in: "150 ming bozor naqd", amount: 150_000 * som, cat: "food", acc: AccountCash, note: s("bozor")},
	{in: "bozor 150 ming", amount: 150_000 * som, cat: "food", note: s("bozor")},
	{in: "150 ming bozor", amount: 150_000 * som, cat: "food", note: s("bozor")},
	{in: "taksi 25000 karta", amount: 25_000 * som, cat: "transport", acc: AccountCard, note: s("taksi")},
	{in: "такси 25 минг", amount: 25_000 * som, cat: "transport", note: s("такси")},
	{in: "продукты 180 тыс наличка", amount: 180_000 * som, cat: "food", acc: AccountCash, note: s("продукты")},
	{in: "+5 mln oylik", amount: 5_000_000 * som, kind: Income, cat: "salary", note: s("oylik")},
	{in: "kecha dorixona 85 000", amount: 85_000 * som, cat: "health", days: 1, note: s("dorixona")},
	{in: "2 kg go'sht 180 ming", amount: 180_000 * som, cat: "food", note: s("2 kg go'sht")},
	{in: "benzin 100k", amount: 100_000 * som, cat: "car", note: s("benzin")},
	{in: "1.5 mln ijara", amount: 1_500_000 * som, cat: "household", note: s("ijara")},
	{in: "2 mln 300 ming kontrakt", amount: 2_300_000 * som, cat: "education", note: s("kontrakt")},
	{in: "100$ sovg'a", amount: 100 * 100, cur: CurrencyUSD, cat: "gifts", note: s("sovg'a")},
	{in: "3 ta non 12000", amount: 12_000 * som, cat: "food", note: s("3 ta non")},
	{in: "5-maktab kontrakt 2 mln", amount: 2_000_000 * som, cat: "education", note: s("5-maktab kontrakt")},

	// --- Plain digits and separators.
	{in: "bozor 150", amount: 150 * som, cat: "food"},
	{in: "150000 bozor", amount: 150_000 * som, cat: "food"},
	{in: "150 000 bozor", amount: 150_000 * som, cat: "food"},
	{in: "150 000 bozor", amount: 150_000 * som, cat: "food"},
	{in: "150 000 bozor", amount: 150_000 * som, cat: "food"},
	{in: "150 000 bozor", amount: 150_000 * som, cat: "food"},
	{in: "1 500 000 so'm kvartira", amount: 1_500_000 * som, cur: CurrencyUZS, cat: "household", note: s("kvartira")},
	{in: "1.500.000 sum", amount: 1_500_000 * som, cur: CurrencyUZS},
	{in: "1,500,000 сум", amount: 1_500_000 * som, cur: CurrencyUZS},
	{in: "1.500 bozor", amount: 1_500 * som, cat: "food"},
	{in: "1,500 bozor", amount: 1_500 * som, cat: "food"},
	{in: "kofe 25.000", amount: 25_000 * som, cat: "cafe"},
	{in: "1.5 bozor", amount: 150, cat: "food"},
	{in: "1,5", amount: 150},
	{in: "0,05", amount: 5},
	{in: "12.50$ kofe", amount: 1250, cur: CurrencyUSD, cat: "cafe"},
	{in: "1,234.56$", amount: 123456, cur: CurrencyUSD},
	{in: "1.234,56 €", amount: 123456, cur: CurrencyEUR},
	{in: "1 000 000,50", amount: 100_000_050},
	{in: "5 000 000 so'm mashina", amount: 5_000_000 * som, cur: CurrencyUZS, cat: "car"},
	{in: "taxi 25 000 сум", amount: 25_000 * som, cur: CurrencyUZS, cat: "transport"},
	{in: "такси 25 000 karta", amount: 25_000 * som, cat: "transport", acc: AccountCard},
	{in: "taksi25000", amount: 25_000 * som, cat: "transport"},
	{in: "Bozor150ming", amount: 150_000 * som, cat: "food", note: s("Bozor")},

	// --- Multipliers.
	{in: "150ming bozor", amount: 150_000 * som, cat: "food"},
	{in: "150 мингга бозордан", amount: 150_000 * som, cat: "food"},
	{in: "150 mingga oldim go'sht", amount: 150_000 * som, cat: "food", note: s("oldim go'sht")},
	{in: "100к хлеб", amount: 100_000 * som, cat: "food"},
	{in: "1,5 млн аренда", amount: 1_500_000 * som, cat: "household"},
	{in: "45.5 ming taksi", amount: 45_500 * som, cat: "transport"},
	{in: "1.25 mln", amount: 1_250_000 * som},
	{in: "0.5 mln", amount: 500_000 * som},
	{in: "1.2345678 mln", amount: 123_456_780},
	{in: "1.23456789 mln", amount: 123_456_789},
	{in: "1.5m", amount: 1_500_000 * som},
	{in: "2 лям", amount: 2_000_000 * som},
	{in: "2 тысячи хлеб", amount: 2_000 * som, cat: "food"},
	{in: "1 mlrd 200 mln", amount: 1_200_000_000 * som},
	{in: "1 млрд уй", amount: 1_000_000_000 * som},
	{in: "gilam 2 mln 500 ming", amount: 2_500_000 * som, cat: "household"},
	{in: "2mln300ming", amount: 2_300_000 * som},
	{in: "2 mln 300 ming so'm", amount: 2_300_000 * som, cur: CurrencyUZS},
	{in: "5 mlnga mashina", amount: 5_000_000 * som, cat: "car"},
	{in: "BOZOR 150 MING", amount: 150_000 * som, cat: "food"},
	{in: "pensiya 1.2 mln", amount: 1_200_000 * som, kind: Income, cat: "pension"},
	{in: "кредит 1,2 млн", amount: 1_200_000 * som, cat: "loan_payment"},

	// --- Currencies.
	{in: "$12 taxi", amount: 1200, cur: CurrencyUSD, cat: "transport", note: s("taxi")},
	{in: "usd 100 sovg'a", amount: 10000, cur: CurrencyUSD, cat: "gifts", note: s("sovg'a")},
	{in: "100 dollar", amount: 10000, cur: CurrencyUSD},
	{in: "100 USD", amount: 10000, cur: CurrencyUSD},
	{in: "100 долларов", amount: 10000, cur: CurrencyUSD},
	{in: "100 dollarga telefon", amount: 10000, cur: CurrencyUSD, cat: "telecom"},
	{in: "100 у.е. ремонт", amount: 10000, cur: CurrencyUSD, cat: "household", note: s("ремонт")},
	{in: "50 евро", amount: 5000, cur: CurrencyEUR},
	{in: "50 euro", amount: 5000, cur: CurrencyEUR},
	{in: "20€", amount: 2000, cur: CurrencyEUR},
	{in: "500 руб", amount: 50000, cur: CurrencyRUB},
	{in: "500₽", amount: 50000, cur: CurrencyRUB},
	{in: "₽500 продукты", amount: 50000, cur: CurrencyRUB, cat: "food"},
	{in: "1000 рублей", amount: 100000, cur: CurrencyRUB},
	{in: "150 000 сўм бозор", amount: 150_000 * som, cur: CurrencyUZS, cat: "food"},
	{in: "150 ming so'm", amount: 150_000 * som, cur: CurrencyUZS},
	{in: "150 ming soʻm", amount: 150_000 * som, cur: CurrencyUZS},
	{in: "150 ming so`m", amount: 150_000 * som, cur: CurrencyUZS},
	{in: "150 ming сум", amount: 150_000 * som, cur: CurrencyUZS},
	{in: "150 ming uzs", amount: 150_000 * som, cur: CurrencyUZS},
	{in: "dollar sotib oldim 12 mln", amount: 12_000_000 * som, note: s("dollar sotib oldim")},
	{in: "+$100 sovg'a", amount: 10000, cur: CurrencyUSD, kind: Income, cat: "support"},

	// --- Kind.
	{in: "+2 mln avans", amount: 2_000_000 * som, kind: Income, cat: "salary"},
	{in: "+ 5 mln", amount: 5_000_000 * som, kind: Income},
	{in: "oylik +5 mln", amount: 5_000_000 * som, kind: Income, cat: "salary", note: s("oylik")},
	{in: "oylik keldi 5 mln", amount: 5_000_000 * som, kind: Income, cat: "salary", note: s("oylik keldi")},
	{in: "zarplata 5 mln", amount: 5_000_000 * som, kind: Income, cat: "salary"},
	{in: "зарплата 5 млн карта", amount: 5_000_000 * som, kind: Income, cat: "salary", acc: AccountCard},
	{in: "maosh 6 mln kartaga", amount: 6_000_000 * som, kind: Income, cat: "salary", acc: AccountCard},
	{in: "ish haqi 4 mln", amount: 4_000_000 * som, kind: Income, cat: "salary"},
	{in: "иш ҳақи 4 млн", amount: 4_000_000 * som, kind: Income, cat: "salary"},
	{in: "+300 ming", amount: 300_000 * som, kind: Income},
	{in: "300 ming keldi", amount: 300_000 * som, kind: Income},
	{in: "sovg'a keldi 100$", amount: 10000, cur: CurrencyUSD, kind: Income, cat: "support"},
	{in: "+50 ming taksi", amount: 50_000 * som, kind: Income, note: s("taksi")},
	{in: "-50 ming taksi", amount: 50_000 * som, kind: Expense, cat: "transport", note: s("taksi")},
	{in: "keshbek 15 ming", amount: 15_000 * som, kind: Income, cat: "other_income"},
	{in: "кешбэк 12 тыс", amount: 12_000 * som, kind: Income, cat: "other_income"},
	{in: "dekret 2 mln", amount: 2_000_000 * som, kind: Income, cat: "pension"},
	{in: "moddiy yordam 1 mln", amount: 1_000_000 * som, kind: Income, cat: "support"},
	{in: "biznes daromadi 10 mln", amount: 10_000_000 * som, kind: Income, cat: "business"},
	{in: "пришло 2 млн", amount: 2_000_000 * som, kind: Income},
	{in: "oylik to'lov 800 ming", amount: 800_000 * som, cat: "loan_payment"},
	{in: "internet oylik 100 ming", amount: 100_000 * som, cat: "telecom"},
	{in: "taksi keldi 20 ming", amount: 20_000 * som, cat: "transport"},

	// --- Day hints.
	{in: "bugun bozor 200 ming", amount: 200_000 * som, cat: "food", note: s("bozor")},
	{in: "вчера такси 30 тыс", amount: 30_000 * som, cat: "transport", days: 1, note: s("такси")},
	{in: "позавчера кафе 80 тыс", amount: 80_000 * som, cat: "cafe", days: 2},
	{in: "kecha kafe 120 ming kartadan", amount: 120_000 * som, cat: "cafe", acc: AccountCard, days: 1, note: s("kafe")},
	{in: "Kеcha kafe 120 ming", amount: 120_000 * som, cat: "cafe", days: 1}, // Cyrillic е inside a Latin word
	{in: "кеча бозор 90 минг", amount: 90_000 * som, cat: "food", days: 1},
	{in: "kecha kechqurun kafe 90 ming", amount: 90_000 * som, cat: "cafe", days: 1, note: s("kechqurun kafe")},
	{in: "kecha bugun 50 ming", amount: 50_000 * som, days: 0, note: s("kecha bugun")},

	// --- Accounts.
	{in: "kafe 50 ming naqd", amount: 50_000 * som, cat: "cafe", acc: AccountCash},
	{in: "plastik 50 ming kafe", amount: 50_000 * som, cat: "cafe", acc: AccountCard},
	{in: "uzcard 50 ming", amount: 50_000 * som, acc: AccountCard},
	{in: "humo 100 ming bozor", amount: 100_000 * som, cat: "food", acc: AccountCard},
	{in: "хумо 100 минг бозор", amount: 100_000 * som, cat: "food", acc: AccountCard},
	{in: "click 50 ming internet", amount: 50_000 * som, cat: "telecom", acc: AccountCard},
	{in: "payme 30000 svet", amount: 30_000 * som, cat: "utilities", acc: AccountCard},
	{in: "наличными 200 тыс продукты", amount: 200_000 * som, cat: "food", acc: AccountCash},
	{in: "нақд 70 минг таксига", amount: 70_000 * som, cat: "transport", acc: AccountCash},
	{in: "naqd 100 ming karta", amount: 100_000 * som, acc: AccountNone, note: s("naqd karta")},
	{in: "sim karta 30 ming", amount: 30_000 * som, cat: "telecom", acc: AccountNone},

	// --- Categories across scripts.
	{in: "go`sht 50 ming", amount: 50_000 * som, cat: "food"},
	{in: "goʻsht 50 ming", amount: 50_000 * som, cat: "food"},
	{in: "go’sht 50 ming", amount: 50_000 * som, cat: "food"},
	{in: "gosht 50 ming", amount: 50_000 * som, cat: "food"},
	{in: "гўшт 120 минг", amount: 120_000 * som, cat: "food"},
	{in: "мясо 120 тыс", amount: 120_000 * som, cat: "food"},
	{in: "bozorga 150 ming", amount: 150_000 * som, cat: "food"},
	{in: "Korzinka 230 ming", amount: 230_000 * som, cat: "food"},
	{in: "svet 150 ming", amount: 150_000 * som, cat: "utilities"},
	{in: "свет 150 тыс", amount: 150_000 * som, cat: "utilities"},
	{in: "gaz 80 ming", amount: 80_000 * som, cat: "utilities"},
	{in: "suv 30 ming", amount: 30_000 * som, cat: "utilities"},
	{in: "kommunal 400 ming", amount: 400_000 * som, cat: "utilities"},
	{in: "elektr 120 ming", amount: 120_000 * som, cat: "utilities"},
	{in: "beeline 50 ming", amount: 50_000 * som, cat: "telecom"},
	{in: "ucell 30 ming", amount: 30_000 * som, cat: "telecom"},
	{in: "uzmobile 25 ming", amount: 25_000 * som, cat: "telecom"},
	{in: "mobiuz 40 ming", amount: 40_000 * som, cat: "telecom"},
	{in: "telefonga 20 ming", amount: 20_000 * som, cat: "telecom"},
	{in: "wi-fi 100 ming", amount: 100_000 * som, cat: "telecom"},
	{in: "yandex go 35 ming", amount: 35_000 * som, cat: "transport"},
	{in: "metro 2000", amount: 2_000 * som, cat: "transport"},
	{in: "kiyim 300 ming", amount: 300_000 * som, cat: "clothes"},
	{in: "kiyim-kechak 500 ming", amount: 500_000 * som, cat: "clothes"},
	{in: "krossovka 450 ming", amount: 450_000 * som, cat: "clothes"},
	{in: "куртка 600 тыс", amount: 600_000 * som, cat: "clothes"},
	{in: "dori 85 ming", amount: 85_000 * som, cat: "health"},
	{in: "аптека 45 тыс", amount: 45_000 * som, cat: "health"},
	{in: "в аптеку 45 тыс", amount: 45_000 * som, cat: "health"},
	{in: "pampers 120 ming", amount: 120_000 * som, cat: "kids"},
	{in: "bog'cha 500 ming", amount: 500_000 * som, cat: "kids"},
	{in: "детский сад 600 тыс", amount: 600_000 * som, cat: "kids"},
	{in: "репетитор 400 тыс", amount: 400_000 * som, cat: "education"},
	{in: "to'y 2 mln", amount: 2_000_000 * som, cat: "celebration"},
	{in: "тўй 1 млн", amount: 1_000_000 * som, cat: "celebration"},
	{in: "свадьба 3 млн", amount: 3_000_000 * som, cat: "celebration"},
	{in: "tug'ilgan kun 300 ming", amount: 300_000 * som, cat: "celebration"},
	{in: "день рождения 500 тыс", amount: 500_000 * som, cat: "celebration"},
	{in: "8 марта гуллар 200 тыс", amount: 200_000 * som, cat: "gifts"},
	{in: "sadaqa 50 ming", amount: 50_000 * som, cat: "charity"},
	{in: "ehson 100 ming", amount: 100_000 * som, cat: "charity"},
	{in: "zakot 1 mln", amount: 1_000_000 * som, cat: "charity"},
	{in: "kino 80 ming", amount: 80_000 * som, cat: "leisure"},
	{in: "sartarosh 50 ming", amount: 50_000 * som, cat: "beauty"},
	{in: "маникюр 150 тыс", amount: 150_000 * som, cat: "beauty"},
	{in: "kredit 2 mln", amount: 2_000_000 * som, cat: "loan_payment"},
	{in: "nasiya 1.2 mln", amount: 1_200_000 * som, cat: "loan_payment"},
	{in: "500 ming qarz", amount: 500_000 * som, cat: "loan_payment"},
	{in: "komissiya 5 ming", amount: 5_000 * som, cat: "fees"},
	{in: "комиссия 3 тыс", amount: 3_000 * som, cat: "fees"},
	{in: "soliq 300 ming", amount: 300_000 * som, cat: "fees"},
	{in: "boshqa 10 ming", amount: 10_000 * som, cat: "other_expense"},
	{in: "штраф 340 тыс", amount: 340_000 * som, cat: "car"},
	{in: "ijaraga 3 mln", amount: 3_000_000 * som, cat: "household"},
	{in: "uyga mebel 4.5 mln", amount: 4_500_000 * som, cat: "household"},
	{in: "beshik to'y 5 mln", amount: 5_000_000 * som, cat: "celebration"},
	{in: "abcxyz 10 ming", amount: 10_000 * som, cat: "", note: s("abcxyz")},

	// --- Several numbers.
	{in: "uy 3 kvartira 150 ming", amount: 150_000 * som, cat: "household"},
	{in: "go'sht 2 kilodan 180 ming", amount: 180_000 * som, cat: "food"},
	{in: "non 5 dona 4000", amount: 4_000 * som, cat: "food"},
	{in: "3 шт хлеб 12000", amount: 12_000 * som, cat: "food"},
	{in: "12:30 taksi 25 ming", amount: 25_000 * som, cat: "transport", note: s("12:30 taksi")},
	{in: "20% chegirma 50 ming", amount: 50_000 * som},
	{in: "№5 maktab 300 ming", amount: 300_000 * som, cat: "education"},
	{in: "ai-92 benzin 200 ming", amount: 200_000 * som, cat: "car"},
	{in: "2026 yil kontrakt 12 mln", amount: 12_000_000 * som, cat: "education"},
	{in: "15.11.2026 bozor 50 ming", amount: 50_000 * som, cat: "food"},
	{in: "+998901234567 paynet 50 ming", amount: 50_000 * som, kind: Expense, cat: "telecom"},
	{in: "gazlama 3м 45 ming", amount: 45_000 * som},
	{in: "300 ming so'm 2 kg go'sht", amount: 300_000 * som, cur: CurrencyUZS, cat: "food"},

	// --- Note clean-up.
	{in: "bozor, 150 ming, naqd", amount: 150_000 * som, cat: "food", acc: AccountCash, note: s("bozor")},
	{in: "150 ming - bozor", amount: 150_000 * som, cat: "food", note: s("bozor")},
	{in: "  Bozor   150 ming!  ", amount: 150_000 * som, cat: "food", note: s("Bozor")},

	// --- Errors.
	{in: "", err: ErrEmpty},
	{in: "   ", err: ErrEmpty},
	{in: "!!! ...", err: ErrEmpty},
	{in: "bozor", err: ErrNoAmount, cat: "food", note: s("bozor")},
	{in: "asdfgh qwerty", err: ErrNoAmount},
	{in: "3 kg go'sht", err: ErrNoAmount, cat: "food"},
	{in: "3 non 12000", err: ErrAmbiguousAmount, cat: "food"},
	{in: "150 ming 200 ming", err: ErrAmbiguousAmount},
	{in: "100$ 200$", err: ErrAmbiguousAmount},
	{in: "100 usd 50 ming", err: ErrAmbiguousAmount},
	{in: "2 mln 300", err: ErrAmbiguousAmount},
	{in: "1 ming 500", err: ErrAmbiguousAmount},
	{in: "1 mln 1500 ming", err: ErrAmbiguousAmount},
	{in: "2.5 mln 300 ming", err: ErrAmbiguousAmount},
	{in: "5 mln so'm 300 ming", err: ErrAmbiguousAmount},
	{in: "1.500 mln", err: ErrAmbiguousAmount},
	{in: "1 500 ming", err: ErrAmbiguousAmount},
	{in: "45 150 ming", err: ErrAmbiguousAmount},
	{in: "100-150 ming", err: ErrAmbiguousAmount},
	{in: "100 k bozor", err: ErrAmbiguousAmount, cat: "food"},
	{in: "1.5 m", err: ErrAmbiguousAmount},
	{in: "taksi 25000 15 ming", err: ErrAmbiguousAmount},
	{in: "0 so'm", err: ErrInvalidAmount},
	{in: "0", err: ErrInvalidAmount},
	{in: "1.2345 bozor", err: ErrInvalidAmount},
	{in: "100.000.00", err: ErrInvalidAmount},
	{in: ".5 mln", err: ErrInvalidAmount},
	{in: "1.234567891 mln", err: ErrInvalidAmount},
	{in: "1,500.000", err: ErrInvalidAmount},
	{in: "200 mlrd", err: ErrTooLarge},
	{in: "1 000 000 000 000 so'm", err: ErrTooLarge},
	{in: "999999999999999999 mlrd", err: ErrTooLarge},
	{in: "18446744073709551616", err: ErrTooLarge},
	{in: "99999999999999999999999", err: ErrTooLarge},
	{in: "3м мато", err: ErrNoAmount, cat: "clothes"},
}

func TestParse(t *testing.T) {
	if len(parseCases) < 150 {
		t.Fatalf("only %d cases", len(parseCases))
	}
	seen := map[string]bool{}
	for _, tc := range parseCases {
		if seen[tc.in] {
			t.Errorf("duplicate case %q", tc.in)
		}
		seen[tc.in] = true
		t.Run(tc.in, func(t *testing.T) {
			d, err := Parse(tc.in)
			if tc.err != nil {
				if !errors.Is(err, tc.err) {
					t.Fatalf("err = %v, want %v (draft %+v)", err, tc.err, d)
				}
				if d.Amount != 0 {
					t.Errorf("amount %d with error", d.Amount)
				}
			} else {
				if err != nil {
					t.Fatalf("unexpected err %v (draft %+v)", err, d)
				}
				if d.Amount != tc.amount {
					t.Errorf("amount = %d, want %d", d.Amount, tc.amount)
				}
				if d.Currency != tc.cur {
					t.Errorf("currency = %q, want %q", d.Currency, tc.cur)
				}
				wantKind := tc.kind
				if wantKind == "" {
					wantKind = Expense
				}
				if d.Kind != wantKind {
					t.Errorf("kind = %q, want %q", d.Kind, wantKind)
				}
				if d.Account != tc.acc {
					t.Errorf("account = %q, want %q", d.Account, tc.acc)
				}
				if d.DaysAgo != tc.days {
					t.Errorf("days = %d, want %d", d.DaysAgo, tc.days)
				}
			}
			if d.Category != tc.cat && (tc.err == nil || tc.cat != "") {
				t.Errorf("category = %q, want %q (words %q)", d.Category, tc.cat, d.CategoryWords)
			}
			if tc.note != nil && d.Note != *tc.note {
				t.Errorf("note = %q, want %q", d.Note, *tc.note)
			}
		})
	}
}

func TestCategoryConfidence(t *testing.T) {
	cases := []struct {
		in        string
		cat       string
		confident bool
		words     []string
	}{
		{"bozor 150 ming", "food", true, []string{"bozor"}},
		{"bozor non go'sht 150 ming", "food", true, []string{"bozor", "non", "go'sht"}},
		{"5 mlnga mashina ta'mir", "car", false, []string{"mashina"}},
		{"internet oylik 100 ming", "telecom", false, []string{"internet"}},
		{"taksi keldi 20 ming", "transport", false, []string{"taksi"}},
		{"+50 ming taksi", "", false, nil},
		{"sovg'a keldi 100$", "support", true, []string{"sovg'a"}},
		{"ish haqi 4 mln", "salary", true, []string{"ish haqi"}},
		{"kafe dori 100 ming dorixona", "health", false, []string{"dori", "dorixona"}},
		{"10 ming", "", false, nil},
	}
	for _, c := range cases {
		d, _ := Parse(c.in)
		if d.Category != c.cat || d.CategoryConfident != c.confident || !slices.Equal(d.CategoryWords, c.words) {
			t.Errorf("%q: got %q confident=%v words=%q, want %q %v %q",
				c.in, d.Category, d.CategoryConfident, d.CategoryWords, c.cat, c.confident, c.words)
		}
	}
}

func TestParseTooLong(t *testing.T) {
	long := make([]byte, MaxInputLen+1)
	for i := range long {
		long[i] = 'a'
	}
	if _, err := Parse(string(long)); !errors.Is(err, ErrTooLong) {
		t.Fatalf("err = %v", err)
	}
}

func TestParseLiteral(t *testing.T) {
	cases := []struct {
		raw   string
		mant  string
		scale int
		amb3  bool
		bad   bool
	}{
		{"150", "150", 0, false, false},
		{"1.500", "1500", 0, true, false},
		{"1,500", "1500", 0, true, false},
		{"1.5", "15", 1, false, false},
		{"1,25", "125", 2, false, false},
		{"0.500", "0500", 3, false, false},
		{"1.2345", "12345", 4, false, false},
		{"1,500,000", "1500000", 0, false, false},
		{"1.500.000", "1500000", 0, false, false},
		{"1,500,000.50", "150000050", 2, false, false},
		{"1.500.000,50", "150000050", 2, false, false},
		{"1500.000", "", 0, false, true},
		{"1.50.000", "", 0, false, true},
		{"1,5,0", "", 0, false, true},
		{"1.500,000", "", 0, false, true},
		{"1,500.123", "", 0, false, true},
		{"1.5,5", "", 0, false, true},
	}
	for _, c := range cases {
		l := parseLiteral(c.raw)
		if c.bad {
			if l.err == nil {
				t.Errorf("%q: want error, got %+v", c.raw, l)
			}
			continue
		}
		if l.err != nil || l.mant != c.mant || l.scale != c.scale || l.amb3 != c.amb3 {
			t.Errorf("%q: got %+v", c.raw, l)
		}
	}
}

func TestFormatAmount(t *testing.T) {
	cases := map[int64]string{
		1:                 "0,01",
		5:                 "0,05",
		150:               "1,50",
		100:               "1",
		15_000_000:        "150 000",
		100_000_050:       "1 000 000,50",
		123_456_789:       "1 234 567,89",
		MaxAmount:         "100 000 000 000",
		-15_000_000:       "-150 000",
		0:                 "0",
		999:               "9,99",
		100_000:           "1 000",
		1_000_000_000_000: "10 000 000 000",
	}
	for v, want := range cases {
		if got := FormatAmount(v); got != want {
			t.Errorf("FormatAmount(%d) = %q, want %q", v, got, want)
		}
	}
	_ = FormatAmount(-1 << 63) // must not panic
}
