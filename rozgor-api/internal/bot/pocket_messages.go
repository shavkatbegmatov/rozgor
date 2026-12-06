package bot

// Choʻntak puli (migrations/0011_pocket_money.sql) message keys: the parents'
// reminder with its buttons, the outcomes, /chontak, and the child's notice.
// The texts are in pocketCatalog below, merged into catalog (the catalogue
// the orthography test checks).
const (
	msgCommandPocket = "command_pocket"

	msgPocketTitle      = "pocket_title"
	msgPocketDueToday   = "pocket_due_today"
	msgPocketDueOverdue = "pocket_due_overdue"
	msgPocketAmount     = "pocket_amount"
	msgPocketRoute      = "pocket_route"
	msgPocketWeekly     = "pocket_weekly"
	msgPocketMonthly    = "pocket_monthly"
	msgPocketNote       = "pocket_note"
	msgPocketHint       = "pocket_hint"
	msgPocketViewerHint = "pocket_viewer_hint"
	msgBtnPocketPay     = "btn_pocket_pay"
	msgBtnPocketSkip    = "btn_pocket_skip"
	msgBtnPocketPayOf   = "btn_pocket_pay_of"
	// msgBtnPocketPayLatest: /chontak, a rule behind by several periods.
	msgBtnPocketPayLatest = "btn_pocket_pay_latest"

	msgPocketPaid        = "pocket_paid"
	msgPocketPaidLine    = "pocket_paid_line"
	msgPocketDuePaid     = "pocket_due_paid"
	msgPocketNext        = "pocket_next"
	msgPocketNoNext      = "pocket_no_next"
	msgPocketAlready     = "pocket_already"
	msgPocketMoved       = "pocket_moved"
	msgPocketPaused      = "pocket_paused"
	msgPocketArchived    = "pocket_archived"
	msgPocketEnded       = "pocket_ended"
	msgPocketNotChild    = "pocket_not_child"
	msgPocketSourceChild = "pocket_source_child"
	msgPocketSkipped     = "pocket_skipped"
	// msgPocketSkippedEarlier: «Faqat oxirgisi» skipped that many due dates.
	msgPocketSkippedEarlier = "pocket_skipped_earlier"
	msgPocketPaidToast      = "pocket_paid_toast"
	msgPocketClosedToast    = "pocket_closed_toast"

	msgPocketListTitle  = "pocket_list_title"
	msgPocketListLine   = "pocket_list_line"
	msgPocketListNext   = "pocket_list_next"
	msgPocketListDue    = "pocket_list_due"
	msgPocketListLate   = "pocket_list_late"
	msgPocketListBehind = "pocket_list_behind"
	msgPocketListPaused = "pocket_list_paused"
	msgPocketListEnded  = "pocket_list_ended"
	msgPocketListNone   = "pocket_list_none"
	msgPocketListHint   = "pocket_list_hint"
	msgPocketNoChild    = "pocket_no_child"

	msgPocketKidTitle   = "pocket_kid_title"
	msgPocketKidLead    = "pocket_kid_lead"
	msgPocketKidTo      = "pocket_kid_to"
	msgPocketKidBalance = "pocket_kid_balance"

	msgWeekday1 = "weekday_1"
	msgWeekday2 = "weekday_2"
	msgWeekday3 = "weekday_3"
	msgWeekday4 = "weekday_4"
	msgWeekday5 = "weekday_5"
	msgWeekday6 = "weekday_6"
	msgWeekday7 = "weekday_7"
)

var weekdayKeys = [7]string{msgWeekday1, msgWeekday2, msgWeekday3, msgWeekday4, msgWeekday5, msgWeekday6, msgWeekday7}

var pocketCatalog = map[string]map[string]string{
	"uz": {
		msgCommandPocket: "Choʻntak puli jadvali",

		msgPocketTitle:      "👛 <b>Choʻntak puli</b> · «%s»",                // HTML
		msgPocketDueToday:   "<b>%s</b> uchun — bugun (%s)",                 // HTML
		msgPocketDueOverdue: "<b>%s</b> uchun — %s kuni edi (%d kun oldin)", // HTML
		msgPocketAmount:     "💰 Summa: <b>%s</b>",                           // HTML
		msgPocketRoute:      "➡️ %s → %s",                                   // HTML
		msgPocketWeekly:     "🗓 Har hafta, %s",
		msgPocketMonthly:    "🗓 Har oy, %d-sanada",
		msgPocketNote:       "📝 %s", // HTML
		msgPocketHint: "«Oʻtkazish» — pul shu zahoti bolaning hamyoniga oʻtadi. " +
			"«Oʻtkazib yuborish» — bu safar berilmaydi. Pul oʻzi hech qachon oʻtmaydi.",
		msgPocketViewerHint:   "Oʻtkazishni xonadon boshligʻi yoki katta aʼzo qiladi.",
		msgBtnPocketPay:       "💸 Oʻtkazish",
		msgBtnPocketSkip:      "⏭ Oʻtkazib yuborish",
		msgBtnPocketPayOf:     "💸 %s",
		msgBtnPocketPayLatest: "⏩ %s: faqat oxirgisi (%s)",

		msgPocketPaid:     "✅ <b>Choʻntak puli oʻtkazildi</b>",                                                    // HTML
		msgPocketPaidLine: "<b>%s</b>: %s → %s",                                                                   // HTML
		msgPocketDuePaid:  "📅 Muddat: %s",                                                                         // HTML
		msgPocketNext:     "Keyingisi: %s.",                                                                       // HTML
		msgPocketNoNext:   "Bu qoidaning keyingi muddati yoʻq.",                                                   //
		msgPocketAlready:  "ℹ️ %s uchun choʻntak puli allaqachon oʻtkazilgan (%s) — ikkinchi marta oʻtkazilmadi.", // HTML
		msgPocketMoved: "ℹ️ %s muddati yopilgan (oʻtkazib yuborilgan, oʻtkazmasi oʻchirilgan yoki qoida oʻzgargan) — " + // HTML
			"pul oʻtkazilmadi.",
		msgPocketPaused:         "⏸ Bu qoida toʻxtatib qoʻyilgan — pul oʻtkazilmadi.",
		msgPocketArchived:       "Bu qoida arxivlangan — pul oʻtkazilmadi.",
		msgPocketEnded:          "Bu qoidaning muddati tugagan — pul oʻtkazilmadi.",
		msgPocketNotChild:       "Bu hamyon endi bolaniki emas — pul oʻtkazilmadi. Qoidani ilovada tuzating.",
		msgPocketSourceChild:    "Pul olinadigan hisob endi bolaning hamyoni — pul oʻtkazilmadi. Qoidani ilovada tuzating.",
		msgPocketSkipped:        "⏭ %s choʻntak puli oʻtkazib yuborildi — pul oʻtkazilmadi.", // HTML
		msgPocketSkippedEarlier: "⏭ Oldingi %d ta muddat oʻtkazib yuborildi — ular uchun pul soʻralmaydi.",
		msgPocketPaidToast:      "Oʻtkazildi",
		msgPocketClosedToast:    "Bu muddat allaqachon yopilgan",

		msgPocketListTitle:  "👛 <b>Choʻntak puli</b> · «%s»", // HTML
		msgPocketListLine:   "• <b>%s</b>: %s, %s",           // HTML
		msgPocketListNext:   "   Keyingisi: %s",              // HTML
		msgPocketListDue:    "   💸 Bugun berilishi kerak",
		msgPocketListLate:   "   ⏰ %s kuni berilishi kerak edi",              // HTML
		msgPocketListBehind: "   ⏰ %d ta muddat berilmagan, birinchisi — %s", // HTML
		msgPocketListPaused: "   ⏸ Toʻxtatib qoʻyilgan",
		msgPocketListEnded:  "   Tugagan",
		msgPocketListNone: "Choʻntak puli qoidalari hali yoʻq. Ilovada «Bolalar» boʻlimida bolaning hamyoniga " +
			"haftalik yoki oylik choʻntak puli belgilash mumkin.",
		msgPocketListHint: "Qoida qoʻshish va tahrirlash — ilovada. Muddat kuni men eslataman. " +
			"Bir necha muddat kechikkan boʻlsa, «⏩ faqat oxirgisi» oldingilarini oʻtkazib yuborib, oxirgisini oʻtkazadi.",
		msgPocketNoChild: "hamyon bolaniki emas",

		msgPocketKidTitle:   "💰 <b>Choʻntak puli keldi!</b>",                  // HTML
		msgPocketKidLead:    "<b>%s</b> sizga <b>%s</b> choʻntak puli berdi.", // HTML
		msgPocketKidTo:      "👛 Qayerga: %s",                                  // HTML
		msgPocketKidBalance: "Hamyoningizda endi: <b>%s</b>",                  // HTML

		msgWeekday1: "dushanba",
		msgWeekday2: "seshanba",
		msgWeekday3: "chorshanba",
		msgWeekday4: "payshanba",
		msgWeekday5: "juma",
		msgWeekday6: "shanba",
		msgWeekday7: "yakshanba",
	},
}

func init() { mergeCatalog(pocketCatalog[defaultLocale], ruPocketMessages) }
