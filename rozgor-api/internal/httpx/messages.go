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
		"method_not_allowed":      "Bu HTTP usuli qoʻllab-quvvatlanmaydi",
		"database_unavailable":    "Maʼlumotlar bazasi bilan aloqa yoʻq",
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
