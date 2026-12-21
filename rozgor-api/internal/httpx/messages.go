package httpx

// messages holds the human-readable error texts per locale. Only "uz"
// (Latin) exists in phase 0; "uz-Cyrl" and "ru" are added as sibling maps.
// Orthography: oʻ/gʻ use U+02BB, the tutuq belgisi is U+02BC.
var messages = map[string]map[string]string{
	"uz": {
		CodeBadRequest:            "Soʻrov notoʻgʻri tuzilgan",
		CodeUnauthorized:          "Tizimga kirish talab qilinadi",
		CodeForbidden:             "Bu amalga ruxsat yoʻq",
		CodeUserBlocked:           "Foydalanuvchi bloklangan",
		CodeNotFound:              "Topilmadi",
		CodeConflict:              "Maʼlumotlar ziddiyati",
		CodeHouseholdLimit:        "Xonadonlar soni chegarasiga yetdingiz (koʻpi bilan 10 ta)",
		CodeValidationFailed:      "Maʼlumotlar tekshiruvdan oʻtmadi",
		CodeRateLimited:           "Soʻrovlar juda koʻp, birozdan keyin qayta urinib koʻring",
		CodeInvalidInitData:       "Telegram maʼlumotlari yaroqsiz yoki eskirgan",
		CodeTelegramNotConfigured: "Telegram bot sozlanmagan",
		CodeInternal:              "Ichki xatolik yuz berdi",
		CodeLastOwner:             "Xonadonda kamida bitta boshliq qolishi kerak",
		CodeCurrencyMismatch:      "Hisoblar valyutasi har xil: qabul qiluvchi hisobga tushgan summani kiriting",
		CodeArchived:              "Arxivlangan hisob, toifa yoki kontragent, yopilgan qarz bilan amal yozib boʻlmaydi",
		CodeLimitReached:          "Xonadon chegarasiga yetildi",
		CodeDuplicateReceipt:      "Bu chek allaqachon yozilgan",
		CodeReceiptFetchDisabled:  "Chekni soliq tizimidan olish yoqilmagan — summani qoʻlda kiriting",
		CodeReceiptFetchFailed:    "Chek maʼlumotini soliq tizimidan olib boʻlmadi — summani qoʻlda kiriting",
		CodeTransactionChanged:    "Amal siz koʻrganingizdan keyin oʻzgargan — roʻyxatni yangilab, qaytadan urinib koʻring",
		CodeBalanceChanged:        "Hisob balansi siz koʻrganingizdan keyin oʻzgargan — maʼlumotni yangilab, farqni qaytadan koʻring",
		CodeCheckpointExists:      "Bu hisobda shu paytga nazorat nuqtasi allaqachon qoʻyilgan",
		CodeBalanceMismatch:       "Oraliq hisob-kitobi mos kelmadi: amallar yigʻindisi aytilgan qoldiqqa teng emas — yetishmagan amallarni kiritib, qayta urinib koʻring",
		CodeRuleExists:            "Shunday qoida allaqachon bor: hisobi, yoʻnalishi, solishtirish usuli va matni bir xil",
		CodeItemsChanged:          "Roʻyxat siz koʻrganingizdan keyin oʻzgargan — uni yangilab, qaytadan urinib koʻring",
		"method_not_allowed":      "Bu HTTP usuli qoʻllab-quvvatlanmaydi",
		"database_unavailable":    "Maʼlumotlar bazasi bilan aloqa yoʻq",

		// Per-limit texts of limit_reached (key: code + "." + kind).
		CodeLimitReached + ".accounts":         "Xonadonda koʻpi bilan 100 ta hisob boʻlishi mumkin",
		CodeLimitReached + ".categories":       "Xonadonda koʻpi bilan 300 ta toifa boʻlishi mumkin",
		CodeLimitReached + ".members":          "Xonadonda koʻpi bilan 50 ta aʼzo boʻlishi mumkin",
		CodeLimitReached + ".invites":          "Bir vaqtda koʻpi bilan 20 ta amaldagi taklif boʻlishi mumkin",
		CodeLimitReached + ".debts":            "Xonadonda koʻpi bilan 300 ta qarz boʻlishi mumkin",
		CodeLimitReached + ".counterparties":   "Xonadonda koʻpi bilan 300 ta kontragent boʻlishi mumkin",
		CodeLimitReached + ".properties":       "Xonadonda koʻpi bilan 20 ta obyekt boʻlishi mumkin",
		CodeLimitReached + ".utility_services": "Xonadonda koʻpi bilan 100 ta kommunal xizmat boʻlishi mumkin",
		CodeLimitReached + ".recurring_rules":  "Xonadonda koʻpi bilan 100 ta takrorlanuvchi toʻlov boʻlishi mumkin",
		CodeLimitReached + ".budgets":          "Xonadonda koʻpi bilan 100 ta faol byudjet boʻlishi mumkin",
		CodeLimitReached + ".goals":            "Xonadonda koʻpi bilan 50 ta faol maqsad boʻlishi mumkin",
		// Per account, not per household.
		CodeLimitReached + ".account_checkpoints": "Bitta hisobda koʻpi bilan 500 ta nazorat nuqtasi boʻlishi mumkin",
		// Per reconciliation (ledger.MaxReconcileTransactions).
		CodeLimitReached + ".reconcile_transactions": "Oraliqda amallar juda koʻp (koʻpi bilan 20 000 ta): uni yana bitta nazorat nuqtasi bilan boʻling",
		// Statement note rules, per household.
		CodeLimitReached + ".statement_rules": "Xonadonda koʻpi bilan 500 ta izoh qoidasi boʻlishi mumkin",
		// Shopping list, per household (done items do not count).
		CodeLimitReached + ".shopping_items": "Xarid roʻyxatida koʻpi bilan 200 ta narsa boʻlishi mumkin",
		// Phone notification ingest tokens, per user per household.
		CodeLimitReached + ".ingest_tokens": "Bir xonadonda koʻpi bilan 5 ta faol telefon tokeni boʻlishi mumkin",
		// 5-bosqich.
		CodeLimitReached + ".circles":           "Xonadon koʻpi bilan 10 ta oila doirasida boʻlishi mumkin",
		CodeLimitReached + ".circle_households": "Doirada koʻpi bilan 30 ta xonadon boʻlishi mumkin",
		CodeLimitReached + ".pots":              "Doirada koʻpi bilan 100 ta ochiq umumiy ish boʻlishi mumkin",
		CodeLimitReached + ".circle_invites":    "Doiraga bir vaqtda koʻpi bilan 20 ta amaldagi taklif boʻlishi mumkin",
		CodeLimitReached + ".gifts":             "Toʻyona daftarida koʻpi bilan 5000 ta yozuv boʻlishi mumkin",
		CodeLimitReached + ".pot_entries":       "Bitta umumiy ishda koʻpi bilan 2000 ta yozuv boʻlishi mumkin",
		CodeLimitReached + ".pending_transfers": "Bitta ishda bir xonadondan koʻpi bilan 20 ta tasdiq kutayotgan oʻtkazma boʻlishi mumkin",
	},
}

// Field-level validation reasons (details.fields values).
const (
	ReasonRequired = "required"
	ReasonTooLong  = "too_long"
	ReasonTooShort = "too_short"
	ReasonInvalid  = "invalid"
)

// Message returns the default-locale text for key, or the key itself.
func Message(key string) string {
	if m, ok := messages["uz"][key]; ok {
		return m
	}
	return key
}
