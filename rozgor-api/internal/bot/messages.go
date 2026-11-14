package bot

import "fmt"

// Message keys. All bot texts live in the catalog below; code refers to keys only.
const (
	msgGreeting        = "greeting"
	msgOpenAppButton   = "open_app_button"
	msgOpenInBrowser   = "open_in_browser"
	msgLoginPrompt     = "login_prompt"
	msgRejectButton    = "reject_button"
	msgLoginApproved   = "login_approved"
	msgLoginRejected   = "login_rejected"
	msgLoginNotPending = "login_not_pending"
	msgLoginMismatch   = "login_mismatch"
	msgUnknownIP       = "unknown_ip"
	msgUserBlocked     = "user_blocked"
	msgUnknownDevice   = "unknown_device"
	msgInternalError   = "internal_error"
	msgCommandStart    = "command_start"
	msgMenuButton      = "menu_button"
)

// catalog is keyed by locale, then message key. Only "uz" (Latin) exists in
// phase 0; "uz-Cyrl" and "ru" are added as sibling maps and picked by T.
// Orthography: oʻ/gʻ use U+02BB, the tutuq belgisi is U+02BC.
var catalog = map[string]map[string]string{
	"uz": {
		msgGreeting: "Assalomu alaykum, %s!\n\n" +
			"Roʻzgʻor — oilaviy moliya yordamchisi: kundalik xarajatlar, oila aʼzolari " +
			"oʻrtasidagi oldi-berdi va kommunal toʻlovlar bir joyda.",
		msgOpenAppButton: "Roʻzgʻorni ochish",
		msgOpenInBrowser: "Ilovani brauzerda oching: %s",
		msgLoginPrompt: "Brauzerdan Roʻzgʻorga kirish soʻraldi.\n\n" +
			"Qurilma: %s\n" +
			"IP manzil: %s\n\n" +
			"Brauzer ekraningizda koʻrsatilgan raqamni tanlang.\n\n" +
			"⚠️ Agar bu havolani sizga boshqa birov yuborgan boʻlsa yoki kirishni hozir " +
			"oʻzingiz boshlamagan boʻlsangiz, davom etmang va «Bekor qilish»ni bosing: " +
			"aks holda u hisobingizga kirib oladi.",
		msgRejectButton:    "Bekor qilish",
		msgLoginApproved:   "✅ Kirish tasdiqlandi. Brauzerga qayting.",
		msgLoginRejected:   "❌ Kirish bekor qilindi.",
		msgLoginNotPending: "Bu kirish soʻrovi eskirgan yoki allaqachon koʻrib chiqilgan. Brauzerda qaytadan urinib koʻring.",
		msgUserBlocked:     "Hisobingiz bloklangan.",
		msgUnknownDevice:   "nomaʼlum qurilma",
		msgUnknownIP:       "nomaʼlum",
		msgLoginMismatch: "Tanlangan raqam brauzerdagi raqamga mos kelmadi, shuning uchun kirish " +
			"soʻrovi bekor qilindi. Kirishni oʻzingiz boshlagan boʻlsangiz, brauzerda qaytadan urinib koʻring.",
		msgInternalError: "Xatolik yuz berdi. Birozdan keyin qayta urinib koʻring.",
		msgCommandStart:  "Boshlash",
		msgMenuButton:    "Roʻzgʻor",
	},
}

const defaultLocale = "uz"

// localeFor maps a Telegram language_code to a catalog locale.
func localeFor(languageCode string) string {
	switch languageCode {
	case "ru":
		return "ru"
	}
	return defaultLocale
}

// T returns the text for key in locale (falling back to uz), formatted with args.
func T(locale, key string, args ...any) string {
	s, ok := catalog[locale][key]
	if !ok {
		s = catalog[defaultLocale][key]
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}
