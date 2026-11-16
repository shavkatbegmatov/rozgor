package planning

import "github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"

// texts are the export's human-readable strings per locale: "uz" (Latin) is
// the source, "ru" is translated (texts_ru.go) and "uz-Cyrl" is generated
// from "uz" (i18n.Lookup). A missing key falls back to "uz".
// Orthography: oʻ/gʻ use U+02BB, the tutuq belgisi is U+02BC.
var texts = map[string]map[string]string{
	i18n.UZ: {
		// CSV column headers (csvColumns order).
		"csv.date":          "Sana",
		"csv.time":          "Vaqt",
		"csv.type":          "Turi",
		"csv.amount":        "Summa",
		"csv.currency":      "Valyuta",
		"csv.account":       "Hisob",
		"csv.toAccount":     "Qabul qiluvchi hisob",
		"csv.toAmount":      "Tushgan summa",
		"csv.toCurrency":    "Tushgan valyuta",
		"csv.category":      "Toifa",
		"csv.member":        "Aʼzo",
		"csv.counterparty":  "Kontragent yoki qarz",
		"csv.service":       "Kommunal xizmat",
		"csv.note":          "Izoh",
		"csv.createdBy":     "Kiritgan",
		"csv.id":            "ID",
		"type.expense":      "Xarajat",
		"type.income":       "Daromad",
		"type.transfer":     "Oʻtkazma",
		"type.opening":      "Boshlangʻich qoldiq",
		"type.adjustment":   "Qoldiqni tuzatish",
		"type.debt_out":     "Qarz: pul berildi",
		"type.debt_in":      "Qarz: pul olindi",
		"type.debt_charge":  "Qarz: hisobsiz",
		"type.debt_opening": "Qarz: boshlangʻich qoldiq",
		"xlsx.sheet":        "Amallar", // the xlsx export's sheet (≤ 31 characters, none of []:*?/\)
	},
	i18n.RU: ruTexts,
}

// Download names stay ASCII in every locale (file systems, mail clients).
const (
	fileTransactions = "rozgor-amallar"
	fileHousehold    = "rozgor-nusxa"
)

// text returns key's string in locale (falling back to uz), or the key itself.
func text(locale, key string) string {
	if s, ok := i18n.Lookup(texts, locale, key); ok {
		return s
	}
	return key
}
