package bot

// Sirli xarajat from the bot (/sirli, secret.go) message keys. The texts are
// in secretCatalog below, merged into catalog (the catalogue the orthography
// test checks); the Russian ones are in secret_messages_ru.go.
const (
	msgCommandSecret = "command_secret"

	msgSecretUsage       = "secret_usage"
	msgSecretNotExpense  = "secret_not_expense"
	msgSecretGroup       = "secret_group"
	msgSecretTitle       = "secret_title"
	msgSecretCatFallback = "secret_cat_fallback"
	msgSecretSmall       = "secret_small"
	msgSecretDraftHint   = "secret_draft_hint"

	msgBtnSecretWeek     = "btn_secret_week"
	msgBtnSecret2Weeks   = "btn_secret_2weeks"
	msgBtnSecretMonth    = "btn_secret_month"
	msgBtnSecret3Months  = "btn_secret_3months"
	msgBtnSecretTypeDate = "btn_secret_type_date"

	msgSecretDatePrompt = "secret_date_prompt"
	msgSecretSummary    = "secret_summary"
	msgSecretPromptWarn = "secret_prompt_warn"
	msgSecretDateBad    = "secret_date_bad"
	msgSecretDateRange  = "secret_date_range"
	msgSecretPhoto      = "secret_photo"

	msgSecretSaved        = "secret_saved"
	msgSecretReveal       = "secret_reveal"
	msgSecretSavedToast   = "secret_saved_toast"
	msgSecretAlreadyToast = "secret_already_toast"
	msgSecretAlready      = "secret_already"
	msgSecretGone         = "secret_gone"
	msgSecretCancelled    = "secret_cancelled"
	msgSecretDraftStale   = "secret_draft_stale"
	msgSecretEditInApp    = "secret_edit_in_app"
)

// secretCatalog: texts marked HTML are sent in Telegram's HTML parse mode,
// their %s arguments escaped by the caller.
var secretCatalog = map[string]map[string]string{
	"uz": {
		msgCommandSecret: "Sirli xarajat (masalan, sovgʻa)",

		msgSecretUsage: "🤫 <b>Sirli xarajat</b> — masalan, oila aʼzosiga sovgʻa. Toifa va izoh siz tanlagan sanagacha " + // HTML
			"boshqalardan (boshliqdan ham) yashirin turadi; summa, hisob va sana hammaga koʻrinadi.\n\n" +
			"Xarajatni buyruq bilan birga yozing, masalan:\n<code>/sirli 250 ming velosiped Aliga</code>\n\n" +
			"Keyin ochilish sanasini tanlaysiz — ungacha hech narsa yozilmaydi.",
		msgSecretNotExpense:  "Sirli faqat xarajat boʻladi: daromad yoki oʻtkazmani sir qilib boʻlmaydi. Hech narsa yozilmadi.",
		msgSecretGroup:       "🤫 Sirli xarajat faqat men bilan shaxsiy chatda yoziladi — bu yerda hech narsa yozilmadi. Guruhdagi xabaringizni oʻchirib qoʻyishingiz mumkin.",
		msgSecretTitle:       "🤫 <b>Sirli xarajat</b> · «%s»",                                                   // HTML
		msgSecretCatFallback: "🏷 %s — toifa aniqlanmadi, keyin ilovada tanlash mumkin",                          // HTML
		msgSecretSmall:       "⚠️ Atigi %s. %s demoqchimidingiz? Unda «Bekor qilish»ni bosib, qaytadan yozing.", // HTML
		msgSecretDraftHint: "Qaysi sanagacha sir saqlansin? Ungacha boshqalar summa, hisob va sanani koʻradi, toifa va izoh " +
			"oʻrnida esa «Sirli xarajat» turadi. Sana tanlanmaguncha hech narsa yozilmaydi.",

		msgBtnSecretWeek:     "1 hafta",
		msgBtnSecret2Weeks:   "2 hafta",
		msgBtnSecretMonth:    "1 oy",
		msgBtnSecret3Months:  "3 oy",
		msgBtnSecretTypeDate: "📅 Sanani yozish",

		msgSecretDatePrompt: "💬 <b>Qaysi sanagacha sir saqlansin?</b> Sanani yozing, masalan: <i>%s</i>, <i>%s</i> yoki <i>%s</i>.\n" + // HTML
			"Eng erta — %s, eng kech — %s.",
		msgSecretSummary: "🤫 %s · %s · %s", // HTML
		msgSecretPromptWarn: "⚠️ Keyingi xabaringiz sana sifatida olinadi, xarajat sifatida emas. " +
			"Bekor qilish uchun pastdagi tugmani bosing yoki istalgan buyruqni yuboring.",
		msgSecretDateBad: "Sanani tushunmadim, hech narsa yozilmadi. Masalan: <i>%s</i>, <i>%s</i> yoki <i>%s</i>.", // HTML
		msgSecretDateRange: "Bu sana toʻgʻri kelmaydi, hech narsa yozilmadi: sir ertadan boshlab koʻpi bilan bir yilga qoʻyiladi. " +
			"Eng erta — %s, eng kech — %s.",
		msgSecretPhoto: "Hozir sanani kutyapman, rasm biriktirilmadi. Sanani yozing yoki savolni bekor qiling.",

		msgSecretSaved: "🤫 <b>Sirli xarajat yozildi</b> · «%s»", // HTML
		msgSecretReveal: "🔓 %s kuni hammaga ochiladi. Ungacha boshqalar uni «Sirli xarajat» deb koʻradi: summa, hisob va sana " +
			"koʻrinadi, toifa va izoh — yoʻq. Oʻzgartirish yoki sirni oldinroq ochish — ilovada.",
		msgSecretSavedToast:   "Sirli xarajat yozildi",
		msgSecretAlreadyToast: "Bu xarajat allaqachon yozilgan",
		msgSecretAlready:      "ℹ️ Bu xarajat avval yozilgan (boshqa sana bilan yoki keyin ilovada oʻzgartirilgan) — qayta yozilmadi.",
		msgSecretGone:         "Bu sirli xarajat qoralamasi eskirgan yoki yopilgan — hech narsa yozilmadi. /sirli bilan qaytadan yozing.",
		msgSecretCancelled:    "Sirli xarajat bekor qilindi — hech narsa yozilmadi.",
		msgSecretDraftStale:   "Qoralamadagi hisob yoki toifani endi ishlatib boʻlmaydi — hech narsa yozilmadi. /sirli bilan qaytadan yozing.",
		msgSecretEditInApp:    "Sirli xarajat ilovada oʻzgartiriladi.",
	},
}

func init() { mergeCatalog(secretCatalog[defaultLocale], ruSecretMessages) }
