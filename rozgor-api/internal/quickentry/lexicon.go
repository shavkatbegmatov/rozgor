package quickentry

import (
	"fmt"
	"sort"
	"strings"
)

type class uint8

const (
	cCategory   class = iota + 1 // value: system_key
	cMultiplier                  // exp: power of ten
	cCurrency                    // value: ISO code
	cUnit                        // quantity unit: the number before it is not money
	cAccount                     // value: AccountCash / AccountCard
	cDay                         // n: days ago
	cIncome                      // generic income verb without a category
)

type entry struct {
	class      class
	value      string
	exp        int
	n          int
	attachOnly bool // multiplier only when written without a space ("100k")
	noStem     bool // match the exact word only
}

// systemKeys lists the default category keys in the order of the
// seed_household_defaults migration.
var systemKeys = []string{
	"food", "cafe", "transport", "car", "utilities", "telecom", "household",
	"clothes", "health", "kids", "education", "celebration", "gifts", "charity",
	"leisure", "beauty", "loan_payment", "fees", "other_expense",
	"salary", "business", "pension", "support", "cashback", "other_income",
}

var incomeKeys = map[string]bool{
	"salary": true, "business": true, "pension": true, "support": true, "cashback": true, "other_income": true,
}

// categoryWords is the keyword table. Words are written as people type them
// (Uzbek Latin, Uzbek Cyrillic, Russian); they are normalized at init, so
// script and apostrophe variants of one word collapse into one entry.
// Two-word phrases are matched as adjacent words and win over single words.
var categoryWords = []struct {
	key   string
	words []string
}{
	{"food", []string{
		"bozor", "базар", "bazar", "рынок", "rinok", "rynok", "oziq-ovqat", "oziq", "ovqat",
		"produkt", "produkti", "produkty", "продукт", "продукты", "mahsulot", "maxsulot",
		"supermarket", "супермаркет", "market", "маркет", "magazin", "магазин",
		"do'kon", "дўкон", "dukon", "gastronom", "гастроном", "korzinka", "корзинка", "makro", "макро",
		"havas", "хавас", "carrefour", "karrefur",
		"non", "нон", "xleb", "hleb", "хлеб", "лепешка", "lepyoshka", "patir", "патир",
		"go'sht", "гўшт", "мясо", "myaso", "qiyma", "қийма", "фарш", "farsh",
		"tovuq", "товуқ", "курица", "kuritsa", "baliq", "балиқ", "рыба", "riba",
		"sut", "сут", "молоко", "moloko", "qatiq", "қатиқ", "катык", "kefir", "кефир",
		"smetana", "сметана", "qaymoq", "қаймоқ", "tvorog", "творог", "suzma", "сузма",
		"pishloq", "пишлоқ", "сыр", "sariyog'", "сариёғ", "yog'", "ёғ",
		"guruch", "гуруч", "рис", "un", "ун", "мука", "muka", "shakar", "шакар", "сахар", "saxar", "sahar",
		"tuz", "туз", "choy", "чой", "чай", "meva", "мева", "фрукты", "frukti", "frukt",
		"sabzavot", "сабзавот", "овощи", "ovoshi", "kartoshka", "картошка", "картофель",
		"piyoz", "пиёз", "лук", "sabzi", "сабзи", "морковь", "pomidor", "помидор",
		"bodring", "бодринг", "огурцы", "olma", "олма", "яблоки", "banan", "банан",
		"uzum", "узум", "tarvuz", "тарвуз", "qovun", "қовун", "tuxum", "тухум", "яйца", "yaytsa",
		"makaron", "макароны", "kolbasa", "колбаса", "sosiska", "сосиски",
		"konfet", "конфеты", "shirinlik", "ширинлик", "pechenye", "печенье", "yogurt", "йогурт",
		"ichimlik", "ичимлик", "sharbat", "шарбат", "сок", "limonad", "лимонад",
	}},
	{"cafe", []string{
		"kafe", "кафе", "cafe", "restoran", "ресторан", "restaurant",
		"oshxona", "ошхона", "oshhona", "choyxona", "чойхона", "чайхана",
		"lavash", "лаваш", "shaurma", "шаурма", "shaverma", "burger", "бургер", "gamburger",
		"pitsa", "pizza", "пицца", "somsa", "сомса", "самса", "samsa",
		"kofe", "кофе", "coffee", "tushlik", "тушлик", "обед", "obed",
		"nonushta", "нонушта", "завтрак", "zavtrak", "ужин", "ujin",
		"evos", "эвос", "kfc", "maxway", "max way", "bellissimo", "oqtepa", "lesailes", "les ailes",
		"wolt", "express24", "yandex eda", "yandex eats", "fastfood", "fast food", "фастфуд",
		"столовая", "stolovaya", "shashlik", "шашлик", "шашлык", "kabob", "кабоб",
	}},
	{"transport", []string{
		"taksi", "такси", "taxi", "yandex go", "yandex taxi", "mytaxi",
		"avtobus", "автобус", "metro", "метро", "marshrutka", "маршрутка", "damas", "дамас",
		"yo'l kira", "yo'lkira", "йўлкира", "yo'l haqi", "проезд", "proezd", "proyezd",
		"poyezd", "поезд", "poezd", "afrosiyob", "афросиёб", "vokzal", "вокзал", "avtovokzal",
		"aviabilet", "авиабилет", "samolyot", "самолет", "самолёт", "samolet", "aeroport", "аэропорт",
		"transport", "транспорт", "atto", "атто", "проездной", "proezdnoy", "elektrichka", "электричка",
	}},
	{"car", []string{
		"benzin", "бензин", "propan", "пропан", "metan", "метан", "zapravka", "заправка",
		"yoqilg'i", "ёқилғи", "toplivo", "топливо", "avtomobil", "автомобиль", "mashina", "машина",
		"moyka", "мойка", "avtomoyka", "автомойка", "shina", "шина", "vulkanizatsiya", "вулканизация",
		"avtoservis", "автосервис", "zapchast", "запчасть", "запчасти", "ehtiyot qism",
		"motor moyi", "jarima", "жарима", "штраф", "shtraf", "texosmotr", "техосмотр",
		"osago", "осаго", "parkovka", "парковка", "stoyanka", "стоянка", "avto", "авто",
		"akkumulyator", "аккумулятор", "antifriz", "антифриз", "tonirovka", "тонировка",
	}},
	{"utilities", []string{
		"kommunal", "коммунал", "kommunalka", "коммуналка", "svet", "свет",
		"elektr", "электр", "elektroenergiya", "электроэнергия", "электричество", "elektrichestvo",
		"tok", "ток", "gaz", "газ", "suv", "сув", "вода", "voda", "issiqlik", "иссиқлик",
		"otopleniye", "otoplenie", "отопление", "isitish", "chiqindi", "чиқинди", "musor", "мусор",
		"kvartplata", "квартплата", "kanalizatsiya", "канализация", "hududgaz", "худудгаз",
		"domofon", "домофон",
	}},
	{"telecom", []string{
		"aloqa", "алоқа", "internet", "интернет", "mobil", "мобил", "telefon", "телефон",
		"balans", "баланс", "paynet", "пайнет", "beeline", "билайн", "bilayn",
		"ucell", "юселл", "ucel", "uzmobile", "узмобайл", "mobiuz", "мобиуз", "ums",
		"perfectum", "humans", "uztelecom", "узтелеком", "uztelekom", "sarkor", "comnet", "tps",
		"wifi", "wi-fi", "вайфай", "vayfay", "iptv", "tv", "тв",
		"связь", "svyaz", "uyali aloqa", "sim karta", "simkarta", "симкарта", "tarif", "тариф",
	}},
	{"household", []string{
		"uy-ro'zg'or", "ro'zg'or", "рўзғор", "xo'jalik", "хўжалик", "хозтовары", "xoztovar",
		"poroshok", "порошок", "sovun", "совун", "мыло", "milo", "kir yuvish",
		"idish", "идиш", "posuda", "посуда", "mebel", "мебель", "gilam", "гилам", "ковер",
		"parda", "парда", "шторы", "lampochka", "лампочка", "remont", "ремонт",
		"ta'mir", "таъмир", "santexnik", "сантехник", "elektrik", "электрик",
		"qurilish", "қурилиш", "stroyka", "стройка", "kraska", "краска",
		"ijara", "ижара", "аренда", "arenda", "kvartira", "квартира", "tozalash", "тозалаш", "уборка",
		"salfetka", "салфетки", "tualet qog'oz", "туалетная бумага",
		"muzlatgich", "музлатгич", "холодильник", "xolodilnik", "konditsioner", "кондиционер",
		"changyutgich", "чангютгич", "пылесос", "pilesos", "dazmol", "дазмол",
		"kir mashina", "stiralka", "стиралка", "texnika", "техника",
	}},
	{"clothes", []string{
		"kiyim", "кийим", "odejda", "одежда", "kiyim-kechak", "poyabzal", "пойабзал", "обувь", "obuv",
		"oyoq kiyim", "krossovka", "кроссовки", "krasovka", "tufli", "туфли", "etik", "этик",
		"ko'ylak", "кўйлак", "shim", "шим", "брюки", "bryuki", "kurtka", "куртка", "palto", "пальто",
		"futbolka", "футболка", "jinsi", "джинсы", "djinsi", "paypoq", "пайпоқ", "noski", "носки",
		"do'ppi", "дўппи", "ro'mol", "рўмол", "sumka", "сумка", "kostyum", "костюм", "libos", "либос",
		"mato", "мато", "tkan", "ткань", "atelye", "ателье", "tikuvchi", "тикувчи",
		"shapka", "шапка", "sharf", "шарф", "platye", "платье", "forma", "форма",
	}},
	{"health", []string{
		"dori", "дори", "лекарство", "lekarstvo", "dorixona", "дорихона", "dorihona", "apteka", "аптека",
		"shifokor", "шифокор", "vrach", "врач", "doktor", "доктор", "klinika", "клиника",
		"kasalxona", "касалхона", "больница", "bolnitsa", "poliklinika", "поликлиника",
		"stomatolog", "стоматолог", "tish", "тиш", "analiz", "анализ", "uzi", "узи",
		"massaj", "массаж", "vitamin", "витамин", "ukol", "укол", "sog'liq", "соғлиқ",
		"tibbiy", "тиббий", "optika", "оптика", "ko'zoynak", "кўзойнак", "очки", "ochki",
		"rentgen", "рентген", "mrt", "мрт", "operatsiya", "операция", "davolanish", "даволаниш",
		"lechenie", "лечение", "sanatoriy", "санаторий", "tabletka", "таблетка",
	}},
	{"kids", []string{
		"bolalar", "болалар", "bola", "бола", "детсад", "detsad", "детский сад",
		"bog'cha", "боғча", "pampers", "памперс", "taglik", "таглик", "podguzniki", "подгузники",
		"o'yinchoq", "ўйинчоқ", "igrushka", "игрушка", "игрушки", "chaqaloq", "чақалоқ",
		"smes", "смесь", "kolyaska", "коляска", "nyanya", "няня", "enaga", "энага",
		"ребенок", "ребёнок", "deti", "дети",
	}},
	{"education", []string{
		"maktab", "мактаб", "школа", "shkola", "kontrakt", "контракт", "universitet", "университет",
		"institut", "институт", "o'qish", "ўқиш", "kurs", "курс", "kurslar", "курсы",
		"repetitor", "репетитор", "darslik", "дарслик", "учебник", "uchebnik",
		"kitob", "китоб", "книга", "kniga", "daftar", "дафтар", "tetrad", "тетрадь",
		"kanselyariya", "канцелярия", "kanstovar", "канцтовары", "imtihon", "имтиҳон", "экзамен", "ekzamen",
		"ta'lim", "таълим", "o'quv", "ўқув", "litsey", "лицей", "kollej", "колледж",
		"o'qituvchi", "ўқитувчи", "учитель", "uchitel", "ielts", "ruchka", "ручка",
	}},
	{"celebration", []string{
		"to'y", "тўй", "той", "свадьба", "svadba", "ma'raka", "маърака", "marosim", "маросим",
		"nikoh", "никоҳ", "sunnat", "суннат", "tug'ilgan kun", "туғилган кун", "день рождения",
		"yubiley", "юбилей", "aqiqa", "ақиқа", "xatm", "хатм", "hayit", "ҳайит",
		"bazm", "базм", "banket", "банкет", "ziyofat", "зиёфат", "праздник", "prazdnik",
		"bayram", "байрам", "tadbir", "тадбир", "to'yxona", "тўйхона", "nahor", "наҳор",
		"iftor", "ифтор", "iftorlik",
	}},
	{"gifts", []string{
		"sovg'a", "совға", "подарок", "podarok", "подарки", "gul", "гул", "цветы", "tsveti",
		"buket", "букет", "tuhfa", "туҳфа", "to'yona", "тўёна", "suyunchi", "суюнчи",
	}},
	{"charity", []string{
		"sadaqa", "садақа", "садака", "ehson", "эҳсон", "exson", "xayriya", "хайрия",
		"благотворительность", "blagotvoritelnost", "zakot", "закот", "zakat", "закят",
		"fitr", "фитр", "fidya", "фидя", "masjid", "масжид", "мечеть", "mechet",
		"nazr", "назр", "xudoyi", "худойи", "hudoyi",
	}},
	{"leisure", []string{
		"kino", "кино", "kinoteatr", "кинотеатр", "teatr", "театр", "konsert", "концерт",
		"dam olish", "отдых", "otdix", "otdyx", "sayohat", "саёҳат", "путешествие",
		"mehmonxona", "меҳмонхона", "гостиница", "gostinitsa", "otel", "отель", "hotel",
		"attraksion", "аттракцион", "playstation", "netflix", "spotify", "obuna", "обуна",
		"подписка", "podpiska", "sport", "спорт", "fitnes", "фитнес", "fitness",
		"basseyn", "бассейн", "bilyard", "бильярд", "bouling", "боулинг",
		"akvapark", "аквапарк", "zoopark", "зоопарк", "hayvonot", "piknik", "пикник",
		"hordiq", "ҳордиқ", "baliq ovi", "рыбалка", "ekskursiya", "экскурсия", "turizm", "туризм",
	}},
	{"beauty", []string{
		"sartarosh", "сартарош", "парикмахер", "parikmaxer", "parikmaher", "парикмахерская",
		"barber", "barbershop", "барбер", "salon", "салон", "go'zallik", "гўзаллик",
		"manikyur", "маникюр", "pedikyur", "педикюр", "kosmetika", "косметика", "pomada", "помада",
		"atir", "атир", "духи", "duxi", "parfyum", "парфюм", "shampun", "шампунь", "krem", "крем",
		"soch", "соч", "kosmetolog", "косметолог", "epilyatsiya", "эпиляция", "spa", "спа",
		"tirnoq", "тирноқ", "pardoz", "пардоз",
	}},
	{"loan_payment", []string{
		"kredit", "кредит", "nasiya", "насия", "rassrochka", "рассрочка", "ipoteka", "ипотека",
		"qarz", "қарз", "долг", "dolg", "lizing", "лизинг", "mikroqarz", "микрозайм", "mikrozaym",
		"zaym", "займ", "oylik to'lov",
	}},
	{"fees", []string{
		"komissiya", "комиссия", "xizmat haqi", "хизмат ҳақи", "обслуживание", "obsluzhivanie",
		"notarius", "нотариус", "poshlina", "пошлина", "boj", "бож", "bojxona", "божхона",
		"таможня", "tamojnya", "soliq", "солиқ", "налог", "nalog", "pochta", "почта", "sms",
	}},
	{"other_expense", []string{
		"boshqa", "бошқа", "другое", "drugoe", "прочее", "prochee", "разное", "raznoe",
	}},
	{"salary", []string{
		"maosh", "маош", "oylik", "ойлик", "ish haqi", "иш ҳақи", "зарплата", "zarplata", "зп", "zp",
		"avans", "аванс", "bonus", "бонус", "premiya", "премия", "stipendiya", "стипендия",
		"gonorar", "гонорар",
	}},
	{"business", []string{
		"biznes", "бизнес", "savdo", "савдо", "tushum", "тушум", "foyda", "фойда",
		"прибыль", "pribil", "выручка", "viruchka", "vyruchka", "sotuv", "сотув",
		"продажа", "prodaja", "prodazha", "sotdim", "сотдим",
	}},
	{"pension", []string{
		"pensiya", "пенсия", "nafaqa", "нафақа", "пособие", "posobie", "dekret", "декрет", "декретные",
	}},
	{"support", []string{
		"moddiy yordam", "моддий ёрдам", "материальная помощь", "yordam puli",
	}},
	{"cashback", []string{
		"keshbek", "кешбэк", "кэшбэк", "cashback", "keshbak",
	}},
	{"other_income", []string{
		"daromad", "даромад", "доход", "doxod", "dohod", "kirim", "кирим",
		"dividend", "дивиденд", "vozvrat", "возврат", "yutuq", "ютуқ",
	}},
}

var (
	multiplierWords = []struct {
		exp        int
		attachOnly bool
		words      []string
	}{
		{3, false, []string{"ming", "минг", "тыс", "tis", "tys", "тысяч", "tisyach", "тысяча"}},
		{3, true, []string{"k", "к"}},
		{6, false, []string{"mln", "млн", "million", "миллион", "millon", "milyon", "лям", "lyam"}},
		{6, true, []string{"m"}},
		{9, false, []string{"mlrd", "млрд", "milliard", "миллиард", "milliyard"}},
	}
	currencyWords = []struct {
		code  string
		words []string
	}{
		{CurrencyUZS, []string{"so'm", "сўм", "сум", "sum", "som", "сом", "uzs"}},
		{CurrencyUSD, []string{"usd", "dollar", "доллар", "dollor", "doll", "долл", "бакс", "baks", "у.е."}},
		{CurrencyEUR, []string{"eur", "euro", "evro", "yevro", "евро"}},
		{CurrencyRUB, []string{"rub", "руб", "rubl", "рубль"}},
	}
	unitWords = []string{
		"kg", "кг", "kilo", "кило", "kilogramm", "килограмм", "gr", "гр", "g", "г", "gramm", "грамм",
		"l", "л", "litr", "литр", "ml", "мл", "ta", "та", "dona", "дона", "шт", "штук", "штуки",
		"pachka", "пачка", "quti", "қути", "korobka", "коробка", "xalta", "халта", "qop", "қоп",
		"metr", "метр", "km", "км", "sm", "см", "mm", "мм", "kv", "кв", "kvt", "квт", "kub", "куб",
		"kun", "кун", "день", "дней", "дня", "oy", "ой", "месяц", "мес", "yil", "йил", "год", "лет",
		"soat", "соат", "час", "daqiqa", "дақиқа", "минут", "min", "nafar", "нафар", "kishi", "киши",
		"человек", "porsiya", "порция", "marta", "марта", "raz", "раз", "yosh", "ёш",
		"sotix", "сотих", "сотка", "butilka", "бутылка", "banka", "банка", "paket", "пакет",
		"qadoq", "қадоқ", "bo'lak", "бўлак", "kusok", "кусок", "juft", "жуфт", "пара",
		"rulon", "рулон", "chi", "nchi", "inchi", "чи", "нчи", "инчи",
	}
	accountWords = []struct {
		hint  AccountHint
		words []string
	}{
		{AccountCash, []string{
			"naqd", "нақд", "naqt", "naxt", "nakd", "наличка", "nalichka", "наличные", "наличными",
			"nalichnie", "nalichnye", "нал", "nal", "налом", "nalik", "cash", "кэш", "kesh",
		}},
		{AccountCard, []string{
			"karta", "карта", "kartochka", "карточка", "plastik", "пластик", "uzcard", "узкард",
			"humo", "хумо", "visa", "виза", "mastercard", "мастеркард", "click", "клик",
			"payme", "пейми", "пэйми",
		}},
	}
	dayWords = []struct {
		n     int
		words []string
	}{
		{0, []string{"bugun", "бугун", "bugungi", "бугунги", "сегодня", "segodnya"}},
		{1, []string{"kecha", "кеча", "kechagi", "кечаги", "вчера", "vchera"}},
		{2, []string{"позавчера", "pozavchera"}},
	}
	incomeWords = []string{
		"keldi", "келди", "tushdi", "тушди", "пришло", "пришла", "пришли", "поступило",
		"поступление", "получил", "получила", "получили", "зачисление", "зачислено",
	}
)

var (
	lexicon            = map[string]entry{}
	lexiconConflicts   []string
	categoryKeywordSet = map[string]string{} // normalized keyword -> system_key
)

func addWord(word string, e entry) {
	k := Normalize(word)
	if strings.Contains(word, ".") {
		k = wordKey(word) // dotted abbreviation: "у.е." -> "ue"
	}
	if k == "" {
		lexiconConflicts = append(lexiconConflicts, fmt.Sprintf("%q normalizes to empty", word))
		return
	}
	if old, ok := lexicon[k]; ok {
		if old.class != e.class || old.value != e.value || old.exp != e.exp || old.n != e.n {
			lexiconConflicts = append(lexiconConflicts, fmt.Sprintf("%q (%s) used by two entries", word, k))
		}
		return
	}
	lexicon[k] = e
	if e.class == cCategory {
		categoryKeywordSet[k] = e.value
	}
}

func init() {
	for _, g := range categoryWords {
		for _, w := range g.words {
			addWord(w, entry{class: cCategory, value: g.key})
		}
	}
	for _, g := range multiplierWords {
		for _, w := range g.words {
			addWord(w, entry{class: cMultiplier, exp: g.exp, attachOnly: g.attachOnly, noStem: g.attachOnly})
		}
	}
	for _, g := range currencyWords {
		for _, w := range g.words {
			addWord(w, entry{class: cCurrency, value: g.code})
		}
	}
	for _, w := range unitWords {
		addWord(w, entry{class: cUnit})
	}
	for _, g := range accountWords {
		for _, w := range g.words {
			addWord(w, entry{class: cAccount, value: string(g.hint)})
		}
	}
	for _, g := range dayWords {
		for _, w := range g.words {
			addWord(w, entry{class: cDay, n: g.n, noStem: true})
		}
	}
	for _, w := range incomeWords {
		addWord(w, entry{class: cIncome})
	}
}

// suffixes are Uzbek case/possessive/plural endings and Russian inflections
// (in normalized Latin form), longest first. A word that is not in the lexicon
// is retried with one of them removed.
var suffixes = func() []string {
	s := []string{
		// Uzbek
		"lardan", "larga", "larni", "larda", "lari", "lar", "ning", "imga", "imdan", "imni",
		"dagi", "dan", "ga", "ka", "qa", "da", "ni", "im", "ing", "si", "lik", "gi", "i",
		// Russian
		"ami", "ov", "ev", "ey", "oy", "om", "am", "ax", "yu", "ya", "a", "u", "e", "o",
	}
	seen := map[string]bool{}
	var out []string
	for _, x := range s {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}()

// lookupKey finds the lexicon entry for a normalized single word: exact match
// first, then the word with one inflection suffix removed (stem of at least
// three letters, optionally completed with a, i or o for Russian nouns).
func lookupKey(key string) (entry, bool) {
	if e, ok := lexicon[key]; ok {
		return e, true
	}
	for _, suf := range suffixes {
		if !strings.HasSuffix(key, suf) || len(key)-len(suf) < 3 {
			continue
		}
		rest := key[:len(key)-len(suf)]
		for _, c := range [...]string{rest, rest + "a", rest + "i", rest + "o"} {
			if e, ok := lexicon[c]; ok && !e.noStem {
				return e, true
			}
		}
	}
	return entry{}, false
}

func lookupToken(t token) (entry, bool) {
	if t.kind != tWord {
		return entry{}, false
	}
	return lookupKey(t.key)
}

// lookupPair matches a two-word phrase; the second word may be inflected.
func lookupPair(first, second string) (entry, bool) {
	if e, ok := lexicon[first+" "+second]; ok {
		return e, true
	}
	for _, suf := range suffixes {
		if !strings.HasSuffix(second, suf) || len(second)-len(suf) < 2 {
			continue
		}
		rest := second[:len(second)-len(suf)]
		if e, ok := lexicon[first+" "+rest]; ok && !e.noStem {
			return e, true
		}
	}
	return entry{}, false
}

func currencyOf(t token) string {
	switch t.kind {
	case tSym:
		switch t.key {
		case "$":
			return CurrencyUSD
		case "€":
			return CurrencyEUR
		case "₽":
			return CurrencyRUB
		}
	case tWord:
		if e, ok := lookupToken(t); ok && e.class == cCurrency {
			return e.value
		}
	}
	return ""
}

// SystemKeys returns the 24 default category system_keys in display order.
func SystemKeys() []string {
	return append([]string(nil), systemKeys...)
}

// IsIncomeCategory reports whether key is one of the income category keys
// (salary, business, pension, support, other_income).
func IsIncomeCategory(key string) bool { return incomeKeys[key] }

// Keywords returns a copy of the built-in keyword table: normalized keyword
// or two-word phrase -> system_key.
func Keywords() map[string]string {
	m := make(map[string]string, len(categoryKeywordSet))
	for k, v := range categoryKeywordSet {
		m[k] = v
	}
	return m
}

// CategoryFor returns the system_key that a word or two-word phrase suggests
// according to the built-in tables ("bozorga" -> "food", "ish haqi" ->
// "salary", "такси" -> "transport"). Inflected forms are recognized. It does
// not know phrases a household has taught the bot; look those up by
// Normalize(phrase) first.
func CategoryFor(phrase string) (key string, ok bool) {
	k := Normalize(phrase)
	if e, found := lexicon[k]; found {
		if e.class == cCategory {
			return e.value, true
		}
		return "", false
	}
	parts := strings.Split(k, " ")
	var e entry
	switch len(parts) {
	case 1:
		e, ok = lookupKey(strings.ReplaceAll(k, " ", ""))
	case 2:
		e, ok = lookupPair(parts[0], parts[1])
	}
	if !ok || e.class != cCategory {
		return "", false
	}
	return e.value, true
}
