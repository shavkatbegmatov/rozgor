package smartentry

// The tables below drive ParseBank. Words are matched in the form
// quickentry.Normalize gives them (lower case, Uzbek Latin without
// apostrophes, Cyrillic transliterated: "Покупка" → "pokupka", "Toʻlov" →
// "tolov", "Пополнение" → "popolnenie", "Қолдиқ" → "qoldiq"), and every
// word of a key is a prefix of the message's word ("pokupk" matches
// "pokupka" and "pokupki").
//
// To support a new message shape: add its keywords to the right table (one
// row) and its text to the table test in bank_test.go (one case).

// dirKey is one keyword of a direction. Higher prio wins: a reversal or a
// refund ("Otmena pokupki", "Возврат") is income even though it names the
// purchase; an incoming transfer ("Oʻtkazma kelib tushdi") is income even
// though it says "transfer". Keys of the same top priority that disagree
// make the message ambiguous (unrecognised).
type dirKey struct {
	words []string
	dir   string
	prio  int
}

// signPrio outranks every keyword (doc.direction): the amount has a sign.
const signPrio = 4

var directionKeys = []dirKey{
	// Purchases, payments, withdrawals, transfers out.
	{words: []string{"pokupk"}, dir: Expense, prio: 1},  // Покупка
	{words: []string{"oplat"}, dir: Expense, prio: 1},   // Оплата, Оплачено
	{words: []string{"spisan"}, dir: Expense, prio: 1},  // Списание, Списано
	{words: []string{"snyat"}, dir: Expense, prio: 1},   // Снятие наличных
	{words: []string{"vidach"}, dir: Expense, prio: 1},  // Выдача наличных
	{words: []string{"platej"}, dir: Expense, prio: 1},  // Платеж
	{words: []string{"platyoj"}, dir: Expense, prio: 1}, // Платёж
	{words: []string{"perevod"}, dir: Expense, prio: 1}, // Перевод (с карты)
	{words: []string{"xarid"}, dir: Expense, prio: 1},   // Xarid, Харид
	{words: []string{"tolov"}, dir: Expense, prio: 1},   // Toʻlov, Тўлов
	{words: []string{"tolan"}, dir: Expense, prio: 1},   // Toʻlandi
	{words: []string{"chiqim"}, dir: Expense, prio: 1},  // Chiqim, Чиқим
	{words: []string{"yechil"}, dir: Expense, prio: 1},  // Yechildi
	{words: []string{"yechib"}, dir: Expense, prio: 1},  // Yechib olindi
	{words: []string{"yechish"}, dir: Expense, prio: 1}, // Naqd pul yechish
	{words: []string{"otkazma"}, dir: Expense, prio: 1}, // Oʻtkazma, Ўтказма
	{words: []string{"otkazil"}, dir: Expense, prio: 1}, // Oʻtkazildi
	{words: []string{"purchase"}, dir: Expense, prio: 1},
	{words: []string{"payment"}, dir: Expense, prio: 1},
	{words: []string{"withdraw"}, dir: Expense, prio: 1},
	{words: []string{"debited"}, dir: Expense, prio: 1},
	{words: []string{"spent"}, dir: Expense, prio: 1},
	{words: []string{"transfer"}, dir: Expense, prio: 1},
	{words: []string{"summa", "otpravitel"}, dir: Expense, prio: 1}, // Сумма отправителя
	{words: []string{"summa", "platej"}, dir: Expense, prio: 1},     // Сумма платежа
	{words: []string{"summa", "platyoj"}, dir: Expense, prio: 1},    // Сумма платёжа
	{words: []string{"k", "oplate"}, dir: Expense, prio: 1},         // К оплате

	// Top-ups and incoming transfers.
	{words: []string{"popolnen"}, dir: Income, prio: 1},  // Пополнение
	{words: []string{"postuplen"}, dir: Income, prio: 1}, // Поступление
	{words: []string{"zachislen"}, dir: Income, prio: 1}, // Зачисление
	{words: []string{"kirim"}, dir: Income, prio: 1},     // Kirim, Кирим
	{words: []string{"tushum"}, dir: Income, prio: 1},    // Tushum
	{words: []string{"toldir"}, dir: Income, prio: 1},    // Toʻldirish, Toʻldirildi
	{words: []string{"credited"}, dir: Income, prio: 1},
	{words: []string{"received"}, dir: Income, prio: 1},
	{words: []string{"incoming"}, dir: Income, prio: 1},
	{words: []string{"topup"}, dir: Income, prio: 1},
	{words: []string{"top", "up"}, dir: Income, prio: 1},
	{words: []string{"refill"}, dir: Income, prio: 1},
	// An incoming transfer names the transfer too: these outrank it.
	{words: []string{"vxodyash"}, dir: Income, prio: 2},      // Входящий перевод
	{words: []string{"kelib", "tush"}, dir: Income, prio: 2}, // kelib tushdi
	{words: []string{"tushdi"}, dir: Income, prio: 2},        // hisobga tushdi
	{words: []string{"qabul", "qilin"}, dir: Income, prio: 2},

	// Refunds and reversals: money comes back, whatever was bought.
	{words: []string{"vozvrat"}, dir: Income, prio: 3}, // Возврат
	{words: []string{"otmen"}, dir: Income, prio: 3},   // Отмена
	{words: []string{"qaytar"}, dir: Income, prio: 3},  // Qaytarildi, Қайтариш
	{words: []string{"bekor"}, dir: Income, prio: 3},   // Bekor qilindi
	{words: []string{"refund"}, dir: Income, prio: 3},
	{words: []string{"revers"}, dir: Income, prio: 3},
	{words: []string{"cancel"}, dir: Income, prio: 3},
}

// changedKeys: "Karta hisobi oʻzgardi" / "Hisobingiz oʻzgardi" (HUMO Card bot),
// a sum with neither a sign, a word for the direction nor a balance. In a real
// history of several years every one of them that lies between two balances is
// money that came in, so such a message is read as income and marked
// (Bank.DirectionAssumed). It needs a card and a time, and any word or sign for
// the direction outranks it.
var changedKeys = [][]string{
	{"hisob", "ozgar"},
}

// balanceKeys mark the amount that follows them as the balance after the
// operation ("Balans", "Остаток", "Qoldiq", "Доступно", "Available").
var balanceKeys = [][]string{
	{"balans"}, {"ostatok"}, {"qoldiq"}, {"dostupn"}, {"balance"}, {"available"}, {"mavjud"},
}

// amountKeys label the operation's own amount ("Summa", "Сумма", "Amount");
// they end a balance label's reach in the same segment.
var amountKeys = [][]string{
	{"summa"}, {"amount"}, {"miqdor"},
}

// feeKeys label a fee or commission: such an amount is never the main one
// ("Komissiya: 1 000 UZS", "Комиссия", "Fee", "Xizmat haqi").
var feeKeys = [][]string{
	{"komiss"}, {"commission"}, {"fee"}, {"fees"}, {"xizmat", "haq"},
}

// cashbackKeys label a cashback amount ("Кешбэк 340.00 UZS", "Cashback").
// Such an amount is extracted separately and is never the main amount.
var cashbackKeys = [][]string{
	{"keshbek"}, {"keshbak"}, {"cashback"},
}

// rejectKeys mark a message that moves no money and is never a draft: a
// declined, failed or rejected operation (a refund with such a marker too:
// "bekor qilindi … rad etildi"), a confirmation code or password, a
// promotion. "ot" / "от" right before a number ("от 100 000") is checked in
// code (notATransaction): alone it is too common a prefix.
var rejectKeys = [][]string{
	// Declined, failed, insufficient funds.
	{"otklon"},            // Отклонена, Otklonena
	{"otkazan"},           // Отказано (bare "otkaz" is in rejectWords: "otkazma" is a transfer)
	{"nedostatochn"},      // Недостаточно средств
	{"neuspesh"},          // Неуспешно
	{"rad", "etil"},       // Rad etildi
	{"amalga", "oshmadi"}, // Amalga oshmadi
	{"muvaffaqiyatsiz"},   // Muvaffaqiyatsiz
	{"mablag", "yetarli"}, // Mablagʻ yetarli emas
	{"yetarli", "emas"},   // … yetarli emas
	{"declin"},            // Declined
	{"failed"},            // Failed
	{"failure"},           // Failure
	{"rejected"},          // Rejected
	{"insufficient"},      // Insufficient funds
	{"unsuccessful"},      // Unsuccessful
	// Confirmation codes and passwords.
	{"podtver"},           // Код подтверждения, kod podtverzhdeniya
	{"tasdiqlash", "kod"}, // Tasdiqlash kodi
	{"sms", "kod"},        // SMS kod
	{"parol"},             // Parol, Пароль
	{"password"},          // Password
	{"passcode"},          // Passcode
	{"verification"},      // Verification code
	{"one", "time"},       // One-time code
	{"nikomu"},            // Никому не сообщайте
	{"hech", "kimga"},     // Hech kimga aytmang
	// Blocked / frozen cards (move no money).
	{"bloklangan"},   // Kartangiz bloklangan
	{"zablokirovan"}, // Карта заблокирована
	{"blocked"},      // Card is blocked
	// Promotions.
	{"aksiya"},   // Aksiya, Акция
	{"aktsiya"},  // Aktsiya
	{"chegirma"}, // Chegirma
	{"skidk"},    // Скидка
	{"boshlab"},  // … dan boshlab
	{"promo"},    // Promo, промокод
	{"reklama"},  // Reklama, Реклама
}

// p2pKeys mark a card-to-card P2P transfer so the UI and bot can suggest
// recording it as a transfer when the counterpart card is also in Roʻzgʻor.
var p2pKeys = [][]string{
	{"p2p"},
	{"c2c"},
	{"humodan", "humo"},
	{"humodan", "uzca"},
	{"uzcarddan", "humo"},
	{"uzcarddan", "uzca"},
	{"kartadan", "kartaga"},
	{"card", "to", "card"},
	{"s", "karti", "na", "kartu"},
	{"perevod", "na", "kartu"},
}

// merchantLabels are the labels of the merchant / payee / service, and
// senderLabels name the sender (only treated as counterpart on income). The
// first key that matches wins, so a longer label stands before its shorter
// form ("Qabul qiluvchi FIO" before "Qabul qiluvchi").
var payeeLabels = [][]string{
	{"qabul", "qiluvchi", "fio"}, {"receiver", "name"}, {"nazvan", "servis"},
	{"savdo", "nuqta"}, {"merchant"}, {"mesto"}, {"torgov"}, {"tochka"}, {"magazin"}, {"dokon"},
	{"poluchatel"}, {"qabul", "qiluvchi"}, {"kimga"}, {"payee"}, {"recipient"}, {"shop"}, {"store"},
	{"nazvan"}, {"nomi"}, {"servis"}, {"uslug"}, {"postavsh"}, {"xizmat"}, {"tashkilot"},
}

var senderLabels = [][]string{
	{"imy", "otpravitel"}, {"imya", "otpravitel"}, {"otpravitel"},
	{"yuboruvchi", "fio"}, {"yuboruvchi"}, {"sender", "name"},
	{"jonatuvchi"}, {"kimdan"}, {"sender"},
}

// fromLabels and toLabels start a receipt's rows about the sender and the
// receiver: with a masked card on the row it is that side's card.
var fromLabels = [][]string{
	{"karta", "otpravitel"}, {"imya", "otpravitel"}, {"otpravitel"}, {"otkuda"},
	{"yuboruvchi"}, {"sender"},
}

var toLabels = [][]string{
	{"karta", "poluchatel"}, {"poluchatel"}, {"kuda"}, {"qabul", "qiluvchi"}, {"receiver"},
}

// sentAmountLabels name the amount charged to the sender's card when the
// receipt shows the receiver's amount as well.
var sentAmountLabels = [][]string{
	{"summa", "otpravitel"}, {"sender", "amount"},
}

// A receipt's rows a narrow page breaks (unwrapReceipt): the first words of
// two-word labels, the second words that fall to the next row, and the labels
// that stand in the middle of a two-row value.
var (
	labelHeads     = [][]string{{"imya"}, {"data"}, {"komiss"}, {"summa"}, {"karta"}}
	labelTails     = [][]string{{"otpravitel"}, {"poluchatel"}, {"tranzakts"}}
	receiptNoLabel = []string{"kvitants"} // № квитанции
	serviceLabel   = []string{"nazvan", "servis"}
)

var ruMonths = map[string]int{
	"января": 1, "февраля": 2, "марта": 3, "апреля": 4, "мая": 5, "июня": 6,
	"июля": 7, "августа": 8, "сентября": 9, "октября": 10, "ноября": 11, "декабря": 12,
}

// refLabels mark a unique transaction or receipt identifier in PDF receipts.
var refLabels = [][]string{
	{"tranzakts"}, {"tranzaks"}, {"transaction", "id"}, {"id", "tranzakts"}, {"id", "tranzaks"},
	{"nomer", "tranzakts"}, {"nomer", "tranzaks"}, {"chek"}, {"rrn"},
	{"operatsiya", "id"}, {"id", "operats"}, {"kvitants"},
}

// cardLabels are the labels of a card ("Karta: 1234" without a mask).
var cardLabels = [][]string{
	{"karta"}, {"card"}, {"kartochk"}, {"humocard"}, {"uzcard"},
}

// Line markers used by bank bots.
var (
	merchantEmoji = []rune{'📍', '🏪', '🛒', '🏬', '🏢'}
	cardEmoji     = []rune{'💳'}
	balanceEmoji  = []rune{'💰'}
	minusMarks    = []rune{'➖', '-', '−', '🔻'}
	plusMarks     = []rune{'➕', '+', '🔺'}
	// maskRunes hide the middle digits of a card number ("8600 **** **** 1234").
	// Latin x / X count only next to another mask character ("xx1234").
	maskRunes = []rune{'*', '•', '·', '●', '∗', '…'}
)

// currencyWords maps a currency word or symbol (lower case, apostrophes
// removed, a trailing dot dropped) to its ISO code.
var currencyWords = map[string]string{
	"uzs": "UZS", "sum": "UZS", "som": "UZS", "soum": "UZS", "сум": "UZS", "сўм": "UZS",
	"usd": "USD", "$": "USD", "dollar": "USD", "долл": "USD",
	"eur": "EUR", "€": "EUR", "euro": "EUR", "евро": "EUR",
	"rub": "RUB", "₽": "RUB", "руб": "RUB", "rubl": "RUB",
}

// currencyPrefixes may also stand before the number ("UZS 45 000", "$12.50").
var currencyPrefixes = map[string]bool{"uzs": true, "usd": true, "eur": true, "rub": true, "$": true, "€": true, "₽": true}

// rejectWords are whole words that mark a message that moves no money; as
// prefixes they would catch real operations ("otkaz" → "otkazma", a
// transfer; "otp" → "otpravitel", a sender).
var rejectWords = map[string]bool{"otkaz": true, "otp": true}
