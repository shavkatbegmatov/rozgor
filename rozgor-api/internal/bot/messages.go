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

	msgJoinPrompt       = "join_prompt"
	msgJoinPromptMember = "join_prompt_member"
	msgJoinButton       = "join_button"
	msgJoinAccepted     = "join_accepted"
	msgJoinDeclined     = "join_declined"
	msgInviteNotFound   = "invite_not_found"
	msgInviteExpired    = "invite_expired"
	msgInviteRevoked    = "invite_revoked"
	msgInviteUsedUp     = "invite_used_up"
	msgAlreadyMember    = "already_member"
	msgHouseholdFull    = "household_full"
	msgRoleAdult        = "role_adult"
	msgRoleViewer       = "role_viewer"
	msgRoleProxy        = "role_proxy"
	msgRoleOwner        = "role_owner"
	msgRoleChild        = "role_child"

	// Ledger: commands and help.
	msgStartHowTo       = "start_how_to"
	msgHelp             = "help"
	msgCommandBalance   = "command_balance"
	msgCommandToday     = "command_today"
	msgCommandMonth     = "command_month"
	msgCommandHousehold = "command_household"
	msgCommandHelp      = "command_help"

	// Ledger: who and where.
	msgUnknownUser      = "unknown_user"
	msgNoHousehold      = "no_household"
	msgChooseHousehold  = "choose_household"
	msgCurrentHousehold = "current_household"
	msgOnlyHousehold    = "only_household"
	msgHouseholdChosen  = "household_chosen"
	msgHouseholdGone    = "household_gone"
	msgForbiddenWrite   = "forbidden_write"
	msgForbiddenRead    = "forbidden_read"
	msgForbiddenShort   = "forbidden_short"
	msgRateLimited      = "rate_limited"

	// Ledger: parse errors.
	msgNoAmount        = "no_amount"
	msgAmbiguousAmount = "ambiguous_amount"
	msgInvalidAmount   = "invalid_amount"
	msgTooLarge        = "too_large"
	msgTooLong         = "too_long"

	// Ledger: recording.
	msgNoAccount            = "no_account"
	msgNoCurrencyAccount    = "no_currency_account"
	msgNoCategory           = "no_category"
	msgRecordedExpense      = "recorded_expense"
	msgRecordedIncome       = "recorded_income"
	msgLineAmount           = "line_amount"
	msgSmallAmount          = "small_amount"
	msgLineCategory         = "line_category"
	msgLineCategoryFallback = "line_category_fallback"
	msgLineAccount          = "line_account"
	msgLineDay              = "line_day"
	msgLineNote             = "line_note"
	msgTodayExpense         = "today_expense"
	msgTodayIncome          = "today_income"
	msgToday                = "today"
	msgYesterday            = "yesterday"
	msgCurrencyUZS          = "currency_uzs"

	// Ledger: buttons and corrections.
	msgBtnCategory       = "btn_category"
	msgBtnChooseCategory = "btn_choose_category"
	msgBtnAccount        = "btn_account"
	msgBtnDelete         = "btn_delete"
	msgBtnMultiply       = "btn_multiply"
	msgBtnBack           = "btn_back"
	msgBtnPrev           = "btn_prev"
	msgBtnNext           = "btn_next"
	msgBtnConfirmDelete  = "btn_confirm_delete"
	msgBtnKeep           = "btn_keep"
	msgPickCategory      = "pick_category"
	msgPickCategoryPage  = "pick_category_page"
	msgPickAccount       = "pick_account"
	msgNoOtherAccount    = "no_other_account"
	msgCategoryChanged   = "category_changed"
	msgCategoryTaught    = "category_taught"
	msgAccountChanged    = "account_changed"
	msgMultiplied        = "multiplied"
	msgAlreadyMultiplied = "already_multiplied"
	msgConfirmDelete     = "confirm_delete"
	msgDeleted           = "deleted"
	msgDeletedToast      = "deleted_toast"
	msgTxNotFound        = "tx_not_found"
	msgStaleButton       = "stale_button"
	msgArchived          = "archived"
	msgOutOfRange        = "out_of_range"

	// Ledger: reports.
	msgBalanceTitle   = "balance_title"
	msgOwnAccounts    = "own_accounts"
	msgSharedAccounts = "shared_accounts"
	msgAccountLine    = "account_line"
	msgTotals         = "totals"
	msgTotalLine      = "total_line"
	msgNoAccounts     = "no_accounts"
	msgTodayTitle     = "today_title"
	msgTodayEmpty     = "today_empty"
	msgEntryExpense   = "entry_expense"
	msgEntryIncome    = "entry_income"
	msgMoreEntries    = "more_entries"
	msgExpenseTotal   = "expense_total"
	msgIncomeTotal    = "income_total"
	msgMonthTitle     = "month_title"
	msgMonthPeriod    = "month_period"
	msgMonthEmpty     = "month_empty"
	msgTopExpenses    = "top_expenses"
	msgTopExpenseLine = "top_expense_line"

	msgMonth01 = "month_01"
	msgMonth02 = "month_02"
	msgMonth03 = "month_03"
	msgMonth04 = "month_04"
	msgMonth05 = "month_05"
	msgMonth06 = "month_06"
	msgMonth07 = "month_07"
	msgMonth08 = "month_08"
	msgMonth09 = "month_09"
	msgMonth10 = "month_10"
	msgMonth11 = "month_11"
	msgMonth12 = "month_12"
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

		msgJoinPrompt: "Sizni «%s» xonadoniga taklif qilishdi.\n\n" +
			"Rolingiz: %s.\n\n" +
			"Qoʻshilasizmi?",
		msgJoinPromptMember: "Sizni «%s» xonadoniga taklif qilishdi.\n\n" +
			"Rolingiz: %s.\n" +
			"Siz «%s» aʼzosining oʻrnini egallaysiz: uning hisoblari va yozuvlari sizga oʻtadi.\n\n" +
			"Qoʻshilasizmi?",
		msgJoinButton:     "Qoʻshilish",
		msgJoinAccepted:   "✅ Siz «%s» xonadoniga qoʻshildingiz. Roʻzgʻorni ochib, hisoblaringizni koʻring.",
		msgJoinDeclined:   "Taklif qabul qilinmadi.",
		msgInviteNotFound: "Bu taklif havolasi topilmadi yoki notoʻgʻri.",
		msgInviteExpired:  "Bu taklifning muddati tugagan. Xonadon boshligʻidan yangi havola soʻrang.",
		msgInviteRevoked:  "Bu taklif bekor qilingan yoki endi amal qilmaydi.",
		msgInviteUsedUp:   "Bu taklif allaqachon ishlatib boʻlingan. Xonadon boshligʻidan yangi havola soʻrang.",
		msgAlreadyMember:  "Siz bu xonadonning aʼzosisiz.",
		msgHouseholdFull:  "Bu xonadonda aʼzolar soni chegarasiga yetilgan (koʻpi bilan 50 ta). Xonadon boshligʻiga murojaat qiling.",
		msgRoleAdult:      "toʻliq aʼzo",
		msgRoleViewer:     "kuzatuvchi (faqat koʻradi)",
		msgRoleProxy:      "vakil (boshqalar nomidan yozadi)",
		msgRoleOwner:      "boshliq",
		msgRoleChild:      "bola",

		// Ledger texts marked HTML are sent with Telegram's HTML parse mode;
		// their %s arguments are escaped by the caller.
		msgStartHowTo: "Xarajat yoki daromadni oddiy xabar bilan yozing, masalan: " +
			"«150 ming bozor naqd» yoki «+5 mln oylik».\n\n" +
			"/balans — hisoblar qoldigʻi\n" +
			"/bugun — bugungi yozuvlar\n" +
			"/oy — shu oy hisoboti\n" +
			"/yordam — misollar",
		msgHelp: "✍️ <b>Qanday yoziladi</b>\n\n" + // HTML
			"Xarajat yoki daromadni oddiy xabar bilan yuboring:\n" +
			"• 150 ming bozor naqd\n" +
			"• taksi 25000 karta\n" +
			"• +5 mln oylik\n" +
			"• kecha dorixona 85 000\n" +
			"• 100$ sovgʻa\n\n" +
			"Summa oldida «+» boʻlsa yoki «oylik», «maosh» kabi soʻz boʻlsa — daromad, qolgani — xarajat. " +
			"«naqd» yoki «karta» hisobni, «kecha» kunni bildiradi. Lotin, kirill va rus yozuvida yozish mumkin.\n\n" +
			"Yozuvdan keyingi tugmalar bilan toifa va hisobni tuzatish yoki yozuvni oʻchirish mumkin. " +
			"Tuzatgan toifangiz eslab qolinadi.\n\n" +
			"<b>Buyruqlar</b>\n" +
			"/balans — hisoblar qoldigʻi\n" +
			"/bugun — bugungi yozuvlar\n" +
			"/oy — shu oy hisoboti\n" +
			"/xonadon — xonadonni almashtirish\n" +
			"/yordam — shu yordam",
		msgCommandBalance:   "Hisoblar qoldigʻi",
		msgCommandToday:     "Bugungi yozuvlar",
		msgCommandMonth:     "Shu oy hisoboti",
		msgCommandHousehold: "Xonadonni tanlash",
		msgCommandHelp:      "Yordam va misollar",

		msgUnknownUser: "Sizni hali tanimayman. Avval Roʻzgʻorni oching — roʻyxatdan oʻtish bir daqiqa oladi. " +
			"Keyin xarajatlarni shu yerga yozishingiz mumkin.",
		msgNoHousehold: "Sizda hali xonadon yoʻq. Roʻzgʻorni ochib, xonadon yarating yoki taklif havolasi orqali qoʻshiling.",
		msgChooseHousehold: "Qaysi xonadonga yozay? Tanlovingiz eslab qolinadi, " + // HTML
			"keyin /xonadon bilan almashtirish mumkin.",
		msgCurrentHousehold: "Hozirgi xonadon: «%s».",                                        // HTML
		msgOnlyHousehold:    "Sizda bitta xonadon bor: «%s». Hamma yozuvlar shunga tushadi.", // HTML
		msgHouseholdChosen:  "✅ Endi yozuvlar «%s» xonadoniga tushadi.",                      // HTML
		msgHouseholdGone:    "Bu xonadon topilmadi yoki siz endi uning aʼzosi emassiz.",
		msgForbiddenWrite: "«%s» xonadonida rolingiz — %s. " + // HTML
			"Bu rol yozuv qoʻshish va oʻzgartirishga ruxsat bermaydi.",
		msgForbiddenRead: "«%s» xonadonida rolingiz — %s. " + // HTML
			"Bu rol hisobotlarni koʻrishga ruxsat bermaydi.",
		msgForbiddenShort: "Rolingiz bu amalga ruxsat bermaydi.",
		msgRateLimited:    "Qisqa vaqtda juda koʻp yozuv. Bir-ikki daqiqadan keyin davom eting.",

		msgNoAmount: "Summani topa olmadim, hech narsa yozilmadi.\n\n" + // HTML
			"Masalan: <i>150 ming bozor</i> yoki <i>taksi 25000 karta</i>. Batafsil: /yordam",
		msgAmbiguousAmount: "Xabarda bir nechta summa bor, qaysi biri ekanini aniqlay olmadim. Hech narsa yozilmadi.\n\n" + // HTML
			"Bitta summa yozing, masalan: <i>150 ming bozor</i>.",
		msgInvalidAmount: "Summani tushuna olmadim, hech narsa yozilmadi.\n\n" + // HTML
			"Masalan: <i>150 000</i>, <i>25 ming</i> yoki <i>1,5 mln</i>.",
		msgTooLarge: "Summa juda katta, hech narsa yozilmadi. Tekshirib, qayta yozing, " + // HTML
			"masalan: <i>2 mln 300 ming</i>.",
		msgTooLong: "Xabar juda uzun, hech narsa yozilmadi. Qisqaroq yozing, " + // HTML
			"masalan: <i>150 ming bozor naqd</i>.",

		msgNoAccount: "«%s» xonadonida sizniki yoki umumiy hisob yoʻq, shuning uchun hech narsa yozilmadi. " + // HTML
			"Avval ilovada hisob oching.",
		msgNoCurrencyAccount: "«%s» xonadonida sizniki yoki umumiy %s hisobi yoʻq, shuning uchun hech narsa yozilmadi. " + // HTML
			"Avval ilovada %s hisob oching.",
		msgNoCategory:           "Bu turdagi toifa yoʻq, hech narsa yozilmadi. Ilovada toifa qoʻshing.",
		msgRecordedExpense:      "✅ Xarajat yozildi",
		msgRecordedIncome:       "✅ Daromad yozildi",
		msgLineAmount:           "💵 <b>%s</b>",                                                             // HTML
		msgSmallAmount:          "⚠️ Atigi %s yozildi. %s demoqchimidingiz? Unda pastdagi tugmani bosing.", // HTML
		msgLineCategory:         "🏷 %s",                                                                    // HTML
		msgLineCategoryFallback: "🏷 %s — toifa aniqlanmadi, pastdagi tugma bilan tanlang",                  // HTML
		msgLineAccount:          "👛 %s",                                                                    // HTML
		msgLineDay:              "📅 %s",                                                                    // HTML
		msgLineNote:             "📝 %s",                                                                    // HTML
		msgTodayExpense:         "Bugun jami xarajat: %s",                                                  // HTML
		msgTodayIncome:          "Bugun jami daromad: %s",                                                  // HTML
		msgToday:                "bugun",
		msgYesterday:            "kecha",
		msgCurrencyUZS:          "soʻm",

		msgBtnCategory:       "🏷 Toifa",
		msgBtnChooseCategory: "🏷 Toifani tanlash",
		msgBtnAccount:        "👛 Hisob",
		msgBtnDelete:         "🗑 Oʻchirish",
		msgBtnMultiply:       "✖️ 1000: %s qilish",
		msgBtnBack:           "↩️ Orqaga",
		msgBtnPrev:           "◀️ Oldingi",
		msgBtnNext:           "Keyingi ▶️",
		msgBtnConfirmDelete:  "Ha, oʻchirilsin",
		msgBtnKeep:           "Yoʻq, qolsin",
		msgPickCategory:      "🏷 Toifani tanlang:",
		msgPickCategoryPage:  "🏷 Toifani tanlang (%d/%d):",
		msgPickAccount:       "👛 Hisobni tanlang (%s):",
		msgNoOtherAccount:    "Bu valyutada (%s) boshqa hisob yoʻq.",
		msgCategoryChanged:   "Toifa: %s",
		msgCategoryTaught:    "Toifa: %[2]s. Eslab qoldim: «%[1]s» endi shu toifaga yoziladi.",
		msgAccountChanged:    "Hisob: %s",
		msgMultiplied:        "Summa: %s",
		msgAlreadyMultiplied: "Summa allaqachon oʻzgartirilgan.",
		msgConfirmDelete:     "🗑 Shu yozuv oʻchirilsinmi?\n\n<b>%s</b> · %s · %s", // HTML
		msgDeleted:           "🗑 Yozuv oʻchirildi: %s · %s.",                      // HTML
		msgDeletedToast:      "Oʻchirildi",
		msgTxNotFound:        "Bu yozuv topilmadi: u oʻchirilgan yoki sizga koʻrinmaydi.",
		msgStaleButton:       "Bu tugma eskirgan. Yozuvni ilovada tekshiring.",
		msgArchived:          "Bu hisob yoki toifa arxivlangan, boshqasini tanlang.",
		msgOutOfRange:        "Hisob qoldigʻi ruxsat etilgan chegaradan chiqib ketadi, hech narsa oʻzgarmadi.",

		msgBalanceTitle:   "💰 <b>Balans</b> · «%s»",   // HTML
		msgOwnAccounts:    "<b>Mening hisoblarim</b>", // HTML
		msgSharedAccounts: "<b>Umumiy hisoblar</b>",   // HTML
		msgAccountLine:    "• %s: %s",                 // HTML
		msgTotals:         "<b>Jami</b>",              // HTML
		msgTotalLine:      "<b>%s</b>",                // HTML
		msgNoAccounts:     "Hali hisob yoʻq. Ilovada hisob oching.",
		msgTodayTitle:     "📅 <b>Bugun, %s</b> · «%s»",                                         // HTML
		msgTodayEmpty:     "Bugun hali yozuv yoʻq. Masalan, <i>150 ming bozor</i> deb yozing.", // HTML
		msgEntryExpense:   "➖ %s · %s",                                                         // HTML
		msgEntryIncome:    "➕ %s · %s",                                                         // HTML
		msgMoreEntries:    "… va yana %s ta yozuv",
		msgExpenseTotal:   "Xarajat: <b>%s</b>",         // HTML
		msgIncomeTotal:    "Daromad: <b>%s</b>",         // HTML
		msgMonthTitle:     "📊 <b>Shu oy: %s</b> · «%s»", // HTML
		msgMonthPeriod:    "1–%d-%s",
		msgMonthEmpty:     "Bu oy hali xarajat ham, daromad ham yozilmagan.",
		msgTopExpenses:    "<b>Eng koʻp xarajat (%s)</b>", // HTML
		msgTopExpenseLine: "%d. %s — %s (%d%%)",           // HTML

		msgMonth01: "yanvar",
		msgMonth02: "fevral",
		msgMonth03: "mart",
		msgMonth04: "aprel",
		msgMonth05: "may",
		msgMonth06: "iyun",
		msgMonth07: "iyul",
		msgMonth08: "avgust",
		msgMonth09: "sentyabr",
		msgMonth10: "oktyabr",
		msgMonth11: "noyabr",
		msgMonth12: "dekabr",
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
