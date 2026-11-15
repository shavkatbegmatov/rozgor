package bot

// 5-bosqich message keys: family circles (joining, the four circle
// notifications, /doira) and the gift ledger (/toyona, the quick-entry
// hint). The texts are in circleCatalog below and merged into catalog (the
// one catalogue the orthography test checks).
const (
	msgCommandCircles = "command_circles"
	msgCommandGifts   = "command_gifts"

	msgCircleInvitePrompt   = "circle_invite_prompt"
	msgCircleJoinOne        = "circle_join_one"
	msgCircleJoinPick       = "circle_join_pick"
	msgCircleJoined         = "circle_joined"
	msgCircleJoinedToast    = "circle_joined_toast"
	msgCircleNotOwner       = "circle_not_owner"
	msgCircleNotOwnerOf     = "circle_not_owner_of"
	msgCircleRegisterFirst  = "circle_register_first"
	msgCircleInviteNotFound = "circle_invite_not_found"
	msgCircleInviteExpired  = "circle_invite_expired"
	msgCircleInviteRevoked  = "circle_invite_revoked"
	msgCircleInviteUsedUp   = "circle_invite_used_up"
	msgCircleAlreadyIn      = "circle_already_in"
	msgCircleHouseholdLimit = "circle_household_limit"
	msgCircleFull           = "circle_full"
	msgBtnOpenCircle        = "btn_open_circle"
	msgBtnOpenPot           = "btn_open_pot"
	msgBtnNewCircle         = "btn_new_circle"
	msgBtnFundPaid          = "btn_fund_paid"

	msgCircleHead             = "circle_head"
	msgCircleExpenseBy        = "circle_expense_by"
	msgCircleExpense          = "circle_expense"
	msgCircleTransferBy       = "circle_transfer_by"
	msgCircleTransfer         = "circle_transfer"
	msgCircleEntryHint        = "circle_entry_hint"
	msgCircleRequestTitle     = "circle_request_title"
	msgCircleChangedTitle     = "circle_changed_title"
	msgCircleRequestLead      = "circle_request_lead"
	msgCircleChangedLead      = "circle_changed_lead"
	msgCircleRequestHint      = "circle_request_hint"
	msgCircleWrittenBy        = "circle_written_by"
	msgCircleOn               = "circle_on"
	msgCircleNote             = "circle_note"
	msgCircleRejectedTitle    = "circle_rejected_title"
	msgCircleRejectedLead     = "circle_rejected_lead"
	msgCircleRejectedHint     = "circle_rejected_hint"
	msgFundTitle              = "fund_title"
	msgFundAmount             = "fund_amount"
	msgFundShares             = "fund_shares"
	msgFundKeeper             = "fund_keeper"
	msgFundDue                = "fund_due"
	msgFundHint               = "fund_hint"
	msgFundNoKeeper           = "fund_no_keeper"
	msgCircleAccepted         = "circle_accepted"
	msgCircleAcceptedToast    = "circle_accepted_toast"
	msgCircleRejectedDone     = "circle_rejected_done"
	msgCircleRejectedToast    = "circle_rejected_toast"
	msgCircleChangedSince     = "circle_changed_since"
	msgCircleChangedToast     = "circle_changed_toast"
	msgCircleDecided          = "circle_decided"
	msgCircleEntryGone        = "circle_entry_gone"
	msgCircleNotYours         = "circle_not_yours"
	msgCircleClosed           = "circle_closed"
	msgFundRecorded           = "fund_recorded"
	msgFundRecordedToast      = "fund_recorded_toast"
	msgFundAlready            = "fund_already"
	msgFundNothing            = "fund_nothing"
	msgCirclesNone            = "circles_none"
	msgCirclesAdultsOnly      = "circles_adults_only"
	msgCirclesTitle           = "circles_title"
	msgCircleName             = "circle_name"
	msgCircleArchivedLine     = "circle_archived_line"
	msgPotOwedToMe            = "pot_owed_to_me"
	msgPotIOwe                = "pot_i_owe"
	msgCircleTotalOwedToMe    = "circle_total_owed_to_me"
	msgCircleTotalIOwe        = "circle_total_i_owe"
	msgCircleSettled          = "circle_settled"
	msgCirclesAwaiting        = "circles_awaiting"
	msgAwaitingLine           = "awaiting_line"
	msgAwaitingMore           = "awaiting_more"
	msgGiftsUsage             = "gifts_usage"
	msgGiftsNone              = "gifts_none"
	msgGiftsPerson            = "gifts_person"
	msgGiftsWeGave            = "gifts_we_gave"
	msgGiftsTheyGave          = "gifts_they_gave"
	msgGiftsZero              = "gifts_zero"
	msgGiftsLast              = "gifts_last"
	msgGiftLineGiven          = "gift_line_given"
	msgGiftLineReceived       = "gift_line_received"
	msgGiftsMore              = "gifts_more"
	msgBtnGiftLedger          = "btn_gift_ledger"
	msgBtnGiftAdd             = "btn_gift_add"
	msgBtnGiftNew             = "btn_gift_new"
	msgBtnGiftHint            = "btn_gift_hint"
	msgGiftsForbidden         = "gifts_forbidden"
	msgCircleInvalidForButton = "circle_invalid_for_button"
	msgCircleRemovedTitle     = "circle_removed_title"
	msgCircleRemovedDeleted   = "circle_removed_deleted"
	msgCircleRemovedMoved     = "circle_removed_moved"
	msgCircleRemovedHint      = "circle_removed_hint"
	msgCircleExpenseMore      = "circle_expense_more"
)

// circleCatalog: texts marked HTML are sent with Telegram's HTML parse mode;
// their %s arguments are escaped by the caller. The outcomes of a press
// (accepted, changed, recorded …) are plain text: they are appended to the
// pressed message, which keeps its own formatting.
var circleCatalog = map[string]map[string]string{
	"uz": {
		msgCommandCircles: "Oila doiralari",
		msgCommandGifts:   "Toʻyona daftari",

		msgCircleInvitePrompt: "👥 Sizni «%s» oila doirasiga taklif qilishdi.\n\n" + // HTML
			"Doiradagi boshqa xonadonlar faqat umumiy ishlarni (toʻy, maʼraka, jamgʻarma) va ularga yozilganlarni koʻradi. " +
			"Hisoblaringiz, xarajatlaringiz va qarzlaringiz faqat oʻz xonadoningizda qoladi.",
		msgCircleJoinOne:  "«%s» xonadoni nomidan qoʻshilasizmi?", // HTML
		msgCircleJoinPick: "Qaysi xonadoningiz nomidan qoʻshilasiz?",
		msgCircleJoined: "✅ Xonadoningiz «%s» doirasiga qoʻshildi. Doirada u «%s» nomi bilan koʻrinadi — " + // HTML
			"nomni ilovada oʻzgartirish mumkin.",
		msgCircleJoinedToast: "Doiraga qoʻshildingiz",
		msgCircleNotOwner: "Doiraga xonadonni faqat uning boshligʻi qoʻsha oladi, siz esa hech bir xonadonda boshliq emassiz. " +
			"Bu havolani xonadoningiz boshligʻiga yuboring.",
		msgCircleNotOwnerOf: "Bu xonadonni doiraga faqat uning boshligʻi qoʻsha oladi.",
		msgCircleRegisterFirst: "Doiraga qoʻshilish uchun avval Roʻzgʻorni oching va xonadoningizni yarating — " +
			"roʻyxatdan oʻtish bir daqiqa oladi. Keyin shu taklif havolasini qayta oching.",
		msgCircleInviteNotFound: "Bu doira taklifi topilmadi yoki notoʻgʻri.",
		msgCircleInviteExpired:  "Bu taklifning muddati tugagan. Doira adminidan yangi havola soʻrang.",
		msgCircleInviteRevoked:  "Bu taklif bekor qilingan yoki endi amal qilmaydi.",
		msgCircleInviteUsedUp:   "Bu taklif allaqachon ishlatib boʻlingan. Doira adminidan yangi havola soʻrang.",
		msgCircleAlreadyIn:      "Xonadoningiz bu doirada allaqachon bor.",
		msgCircleHouseholdLimit: "Bu xonadon allaqachon 10 ta doirada — undan koʻp boʻlmaydi. Keraksiz doiradan chiqib, qayta urinib koʻring.",
		msgCircleFull:           "Bu doirada xonadonlar soni chegarasiga yetilgan (koʻpi bilan 30 ta). Doira adminiga murojaat qiling.",
		msgBtnOpenCircle:        "Doirani ochish",
		msgBtnOpenPot:           "Umumiy ishni ochish",
		msgBtnNewCircle:         "Doira yaratish",
		msgBtnFundPaid:          "Berdim",

		msgCircleHead:         "👥 <b>%s</b> · «%s»",                                            // HTML
		msgCircleExpenseBy:    "%s («%s» xonadoni) xarajat yozdi: <b>%s</b>.",                  // HTML
		msgCircleExpense:      "«%s» xonadoni xarajat yozdi: <b>%s</b>.",                       // HTML
		msgCircleTransferBy:   "%s («%s» xonadoni) «%s» xonadoniga <b>%s</b> berganini yozdi.", // HTML
		msgCircleTransfer:     "«%s» xonadoni «%s» xonadoniga <b>%s</b> berganini yozdi.",      // HTML
		msgCircleEntryHint:    "Kim kimga qancha berishi kerakligi umumiy ishda koʻrinadi.",
		msgCircleRequestTitle: "🤝 <b>Oʻtkazmani tasdiqlang</b>",
		msgCircleChangedTitle: "✏️ <b>Oʻtkazma tuzatildi — qayta tasdiqlang</b>",
		msgCircleRequestLead:  "«%s» xonadoni sizga («%s») <b>%s</b> berganini yozdi.",          // HTML
		msgCircleChangedLead:  "«%s» xonadoni oʻtkazmani tuzatdi: endi sizga («%s») <b>%s</b>.", // HTML
		msgCircleRequestHint: "Pul sizga yetib kelgan boʻlsa — tasdiqlang, aks holda rad eting. " +
			"Yozuv umumiy ishda darhol hisobga olinadi.",
		msgCircleWrittenBy:      "✍️ Yozgan: %s", // HTML
		msgCircleOn:             "📅 %s",
		msgCircleNote:           "📝 %s", // HTML
		msgCircleRejectedTitle:  "❌ <b>Oʻtkazma rad etildi</b>",
		msgCircleRejectedLead:   "«%s» xonadoni «%s» xonadoni yozgan <b>%s</b> oʻtkazmani rad etdi.", // HTML
		msgCircleRejectedHint:   "Yozuvni ilovada tuzating yoki oʻchiring.",
		msgCircleRemovedTitle:   "🗑 <b>Oʻtkazma olib tashlandi</b>",
		msgCircleRemovedDeleted: "«%s» xonadoni «%s» xonadoniga yozgan <b>%s</b> oʻtkazmani oʻchirdi.",                  // HTML
		msgCircleRemovedMoved:   "«%s» xonadoni «%s» xonadoniga yozgan <b>%s</b> oʻtkazmani boshqa xonadonga oʻtkazdi.", // HTML
		msgCircleRemovedHint:    "Uni endi tasdiqlash shart emas. Holatlar umumiy ishda yangilangan.",
		msgCircleExpenseMore:    "Bu ishga yana yozuvlar qoʻshilgan boʻlishi mumkin. Hammasini ilovada koʻring.",
		msgFundTitle:            "🗓 <b>Oylik badal: %s</b> · «%s»",     // HTML
		msgFundAmount:           "«%s» xonadonining badali: <b>%s</b>", // HTML
		msgFundShares:           "(%d ulush × %s)",                     // HTML
		msgFundKeeper:           "Jamgʻarmani saqlaydi: «%s»",          // HTML
		msgFundDue:              "Muddat: %s",
		msgFundHint: "Badalni berganingizdan keyin «Berdim»ni bosing — «%s» xonadoniga oʻtkazma yoziladi, " + // HTML
			"ular tasdiqlaydi.",
		msgFundNoKeeper:        "Jamgʻarmani saqlovchi xonadon belgilanmagan — badalni ilovada yozing.",
		msgCircleAccepted:      "✅ Tasdiqlandi.",
		msgCircleAcceptedToast: "Tasdiqlandi",
		msgCircleRejectedDone:  "❌ Rad etildi. Yozgan xonadonga xabar boradi — ular yozuvni tuzatadi yoki oʻchiradi.",
		msgCircleRejectedToast: "Rad etildi",
		msgCircleChangedSince: "⚠️ Bu oʻtkazma xabar yuborilgandan keyin oʻzgartirilgan, shuning uchun hech narsa qilinmadi. " +
			"Hozirgi holatini umumiy ishda koʻring va oʻsha yerda hal qiling.",
		msgCircleChangedToast:     "Oʻtkazma oʻzgargan",
		msgCircleDecided:          "Bu oʻtkazma allaqachon koʻrib chiqilgan.",
		msgCircleEntryGone:        "Bu yozuv topilmadi — u oʻchirilgan yoki siz endi bu doirada emassiz.",
		msgCircleNotYours:         "Bu tugma sizga emas.",
		msgCircleClosed:           "Bu umumiy ish yopilgan yoki doira arxivda — hech narsa yozilmadi.",
		msgFundRecorded:           "✅ Saqlovchi xonadonga %s oʻtkazma yozildi. Ular tasdiqlagach holat yangilanadi.",
		msgFundRecordedToast:      "Yozildi",
		msgFundAlready:            "Bu muddatning badali allaqachon yozilgan.",
		msgFundNothing:            "Bu jamgʻarma endi xonadoningizdan badal kutmaydi.",
		msgCircleInvalidForButton: "Tugmadagi maʼlumot notoʻgʻri — hech narsa yozilmadi. Ilovada yozing.",

		msgCirclesNone: "👥 <b>Oila doirasi</b>\n\n" +
			"Doira — bir nechta xonadon (masalan aka-uka oilalari va ota-ona) birga qiladigan ishlar uchun: " +
			"toʻy, maʼraka, ota-onaga yordam jamgʻarmasi. Kim qancha sarflagani va kim kimga qancha berishi " +
			"kerakligi oʻzi hisoblanadi. Doirada faqat umumiy ishlar koʻrinadi — xonadonlarning hisoblari, " +
			"xarajatlari va qarzlari koʻrinmaydi.\n\n" +
			"Doirani xonadon boshligʻi ilovada yaratadi va boshqa xonadonlarni havola orqali taklif qiladi.",
		msgCirclesAdultsOnly: "Oila doiralari xonadonning kattalari — boshliq va toʻliq aʼzolar uchun. " +
			"Sizning rolingizda doiralar koʻrinmaydi.",
		msgCirclesTitle:        "👥 <b>Oila doiralari</b>",
		msgCircleName:          "<b>«%s»</b>",                            // HTML
		msgCircleArchivedLine:  "<b>«%s»</b> — arxivda",                  // HTML
		msgPotOwedToMe:         "• %s — Sizga <b>%s</b> qaytishi kerak",  // HTML
		msgPotIOwe:             "• %s — Siz <b>%s</b> berishingiz kerak", // HTML
		msgCircleTotalOwedToMe: "Jami: sizga <b>%s</b> qaytishi kerak",   // HTML
		msgCircleTotalIOwe:     "Jami: siz <b>%s</b> berishingiz kerak",  // HTML
		msgCircleSettled:       "Hammasi teng — hech kim hech kimga qarzdor emas.",
		msgCirclesAwaiting:     "⏳ <b>Tasdiqlashingizni kutmoqda</b>",
		msgAwaitingLine:        "• «%s» → %s · %s («%s»)", // HTML
		msgAwaitingMore:        "… va yana %d ta",

		msgGiftsUsage:       "Toʻyga borishdan oldin kim bilan qancha oldi-berdi boʻlganini koʻring: ismini yozing, masalan /toyona Akmal",
		msgGiftsNone:        "«%s» boʻyicha toʻyona yozuvi topilmadi.", // HTML
		msgGiftsPerson:      "🎁 <b>%s</b>",                             // HTML
		msgGiftsWeGave:      "Biz berganmiz: %s",                       // HTML
		msgGiftsTheyGave:    "Ular berishgan: %s",                      // HTML
		msgGiftsZero:        "hali yoʻq",
		msgGiftsLast:        "Oxirgi yozuvlar:",
		msgGiftLineGiven:    "• %s — biz berdik %s", // HTML
		msgGiftLineReceived: "• %s — ular berdi %s", // HTML
		msgGiftsMore:        "… bu ismga mos yana odamlar bor. Ismni toʻliqroq yozing.",
		msgBtnGiftLedger:    "Toʻyona daftari",
		msgBtnGiftAdd:       "➕ Yozish",
		msgBtnGiftNew:       "➕ Yangi yozuv",
		msgBtnGiftHint:      "Toʻyona daftariga yozish",
		msgGiftsForbidden: "«%s» xonadonida rolingiz — %s. " + // HTML
			"Bu rol toʻyona daftarini koʻrishga ruxsat bermaydi.",
	},
}

func init() {
	for locale, msgs := range circleCatalog {
		if catalog[locale] == nil {
			catalog[locale] = map[string]string{}
		}
		for k, v := range msgs {
			if _, dup := catalog[locale][k]; dup {
				panic("bot: duplicate message key " + k)
			}
			catalog[locale][k] = v
		}
	}
}
