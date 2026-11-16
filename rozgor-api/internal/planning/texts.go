package planning

// texts are the export's human-readable strings per locale. Only "uz"
// (Latin) exists yet; "uz-Cyrl" and "ru" are added as sibling maps.
// Orthography: oʻ/gʻ use U+02BB, the tutuq belgisi is U+02BC.
var texts = map[string]map[string]string{
	"uz": {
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
		"file.transactions": "rozgor-amallar",
		"file.household":    "rozgor-nusxa",
	},
}

// text returns the default-locale string for key, or the key itself.
func text(key string) string {
	if s, ok := texts["uz"][key]; ok {
		return s
	}
	return key
}
