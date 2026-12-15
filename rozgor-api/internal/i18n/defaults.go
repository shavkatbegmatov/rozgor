package i18n

// Default names of the rows the database creates by itself: the household's
// default categories (by system_key) and a member's personal cash wallet.
// The migrations insert them in Uzbek (Latin); when the person whose action
// creates them uses another language, the application writes them in that
// language instead (household creation, joining, a virtual member, the first
// secret expense, the first shared-utility payment). They are ordinary data
// afterwards: renaming one is the household's choice, and changing one's own
// language later does not rename anything.
//
// As everywhere: uz and ru are written here, uz-Cyrl is generated (Cyrl).
// TestDefaultNamesCoverSeeds checks that every system_key the migrations
// seed is listed, with the same Uzbek text.

// CashWallet is the key of a member's personal cash wallet ("Naqd pul").
const CashWallet = "cash_wallet"

type defaultName struct{ uz, ru string }

var defaultNames = map[string]defaultName{
	// seed_household_defaults (0002_ledger.sql)
	"food":          {"Oziq-ovqat", "Продукты"},
	"cafe":          {"Kafe va restoran", "Кафе и рестораны"},
	"transport":     {"Transport", "Транспорт"},
	"car":           {"Avtomobil", "Автомобиль"},
	"utilities":     {"Kommunal toʻlovlar", "Коммунальные платежи"},
	"telecom":       {"Aloqa va internet", "Связь и интернет"},
	"household":     {"Uy-roʻzgʻor", "Дом и быт"},
	"clothes":       {"Kiyim-kechak", "Одежда и обувь"},
	"health":        {"Sogʻliq va dori", "Здоровье и лекарства"},
	"kids":          {"Bolalar", "Дети"},
	"education":     {"Taʼlim", "Образование"},
	"celebration":   {"Toʻy va maʼrakalar", "Свадьбы и торжества"},
	"gifts":         {"Sovgʻalar", "Подарки"},
	"charity":       {"Ehson va sadaqa", "Благотворительность"},
	"leisure":       {"Koʻngilochar", "Развлечения"},
	"beauty":        {"Shaxsiy parvarish", "Уход за собой"},
	"loan_payment":  {"Kredit va nasiya toʻlovi", "Кредиты и рассрочка"},
	"fees":          {"Komissiya va xizmat haqi", "Комиссии и сборы"},
	"other_expense": {"Boshqa xarajatlar", "Прочие расходы"},
	"salary":        {"Maosh", "Зарплата"},
	"business":      {"Biznes daromadi", "Доход от бизнеса"},
	"pension":       {"Pensiya va nafaqa", "Пенсия и пособия"},
	"support":       {"Sovgʻa va yordam", "Подарки и помощь"},
	"cashback":      {"Keshbek", "Кешбэк"},
	"other_income":  {"Boshqa daromad", "Прочие доходы"},
	// seed_household_defaults (0003_debts.sql)
	"debt_writeoff": {"Qarzdan kechish", "Прощение долга"},
	"debt_forgiven": {"Kechilgan qarz", "Прощённый долг"},
	// created on first use: app_secret_category (0010), app_parents_help_category (0012)
	"secret":       {"Sirli xarajat", "Секретный расход"},
	"parents_help": {"Ota-onaga yordam", "Помощь родителям"},
	// seed_member_defaults (0002_ledger.sql)
	CashWallet: {"Naqd pul", "Наличные"},
}

// DefaultName returns the default name of key in locale, and false for an
// unknown key.
func DefaultName(locale, key string) (string, bool) {
	n, ok := defaultNames[key]
	if !ok {
		return "", false
	}
	switch Normalize(locale) {
	case RU:
		return n.ru, true
	case UZCyrl:
		return Cyrl(n.uz), true
	}
	return n.uz, true
}

// DefaultUZ returns the Uzbek (Latin) default name of key: the text the
// migrations insert.
func DefaultUZ(key string) (string, bool) {
	n, ok := defaultNames[key]
	return n.uz, ok
}

// DefaultKeys returns every key with a default name.
func DefaultKeys() []string {
	out := make([]string, 0, len(defaultNames))
	for k := range defaultNames {
		out = append(out, k)
	}
	return out
}

// GapAccountPrefix is the start of the name of a gap account, which the
// application opens on a gap payment's first recording (circle.gapAccount,
// 0017_gap_ledger.sql) in the language of the person recording it:
// «Gap: <title>». The gap's title that follows is never translated.
func GapAccountPrefix(locale string) string {
	switch Normalize(locale) {
	case RU:
		return "Гап: "
	case UZCyrl:
		return Cyrl("Gap") + ": "
	}
	return "Gap: "
}
