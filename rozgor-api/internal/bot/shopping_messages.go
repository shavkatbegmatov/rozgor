package bot

// Xarid roʻyxati (migrations/0021_shopping.sql) message keys: /xarid, the
// list's buttons and «🧾 Yozish». The texts are in shoppingCatalog below,
// merged into catalog (the catalogue the orthography test checks).
const (
	msgCommandShopping = "command_shopping"

	// The list.
	msgShopTitle       = "shop_title"
	msgShopAdded       = "shop_added"
	msgShopEmpty       = "shop_empty"
	msgShopCounts      = "shop_counts"
	msgShopMoreInApp   = "shop_more_in_app"
	msgShopHowTo       = "shop_how_to"
	msgShopAddHint     = "shop_add_hint"
	msgShopGroupRecord = "shop_group_record"
	msgShopBoughtHead  = "shop_bought_head"
	msgShopBoughtLine  = "shop_bought_line"
	msgShopMoreBought  = "shop_more_bought"
	msgBtnShopRefresh  = "btn_shop_refresh"
	msgBtnShopRecord   = "btn_shop_record"
	msgBtnShopClear    = "btn_shop_clear"

	// Adding.
	msgShopTooMany      = "shop_too_many"
	msgShopTitleLong    = "shop_title_long"
	msgShopTitleInvalid = "shop_title_invalid"
	msgShopAddInvalid   = "shop_add_invalid"
	msgShopListFull     = "shop_list_full"

	// Buttons.
	msgShopGroupNotMember = "shop_group_not_member"
	msgShopRefreshed      = "shop_refreshed"
	msgShopItemGone       = "shop_item_gone"
	msgShopBoughtToast    = "shop_bought_toast"
	msgShopUnboughtToast  = "shop_unbought_toast"
	msgShopChanged        = "shop_changed"
	msgShopNothingBought  = "shop_nothing_bought"
	msgShopClearAsk       = "shop_clear_ask"
	msgBtnShopClearYes    = "btn_shop_clear_yes"
	msgShopClearedToast   = "shop_cleared_toast"

	// «🧾 Yozish».
	msgShopAskAmount         = "shop_ask_amount"
	msgShopDraftTitle        = "shop_draft_title"
	msgShopDraftItems        = "shop_draft_items"
	msgShopDraftNoCategory   = "shop_draft_no_category"
	msgShopDraftHintCategory = "shop_draft_hint_category"
	msgShopPickCategory      = "shop_pick_category"
	msgShopRecorded          = "shop_recorded"
	msgShopAlready           = "shop_already"
	msgShopRecordChanged     = "shop_record_changed"
)

var shoppingCatalog = map[string]map[string]string{
	defaultLocale: {
		msgCommandShopping: "Xarid roʻyxati",

		msgShopTitle:       "🛒 <b>Xarid roʻyxati</b> · «%s»", // HTML
		msgShopAdded:       "➕ Qoʻshildi: %s",                // HTML
		msgShopEmpty:       "Roʻyxat boʻsh.",
		msgShopCounts:      "Olish kerak: <b>%d</b> · Olindi: <b>%d</b>", // HTML
		msgShopMoreInApp:   "Yana %d ta narsa tugmasiz — ularni ilovada koʻrasiz.",
		msgShopHowTo:       "Narsani bosing — olindi deb belgilanadi, yana bossangiz — belgi olinadi.",
		msgShopAddHint:     "Qoʻshish: <code>/xarid non, sut, tuxum</code>", // HTML
		msgShopGroupRecord: "Xarajat guruhda emas, men bilan shaxsiy chatda yoziladi: /xarid → «🧾 Yozish».",
		msgShopBoughtHead:  "✅ <b>Olindi</b>", // HTML
		msgShopBoughtLine:  "• %s — %s",       // HTML
		msgShopMoreBought:  "… va yana %d ta",
		msgBtnShopRefresh:  "🔄",
		msgBtnShopRecord:   "🧾 Yozish (%d)",
		msgBtnShopClear:    "🧹 Tozalash",

		msgShopTooMany:      "Bir martada koʻpi bilan %d ta narsa qoʻshiladi — roʻyxatni boʻlib yuboring. Hech narsa qoʻshilmadi.",
		msgShopTitleLong:    "«%s» — nomi juda uzun (koʻpi bilan %d belgi). Hech narsa qoʻshilmadi.", // HTML
		msgShopTitleInvalid: "«%s» — nomida ruxsat etilmagan belgi bor. Hech narsa qoʻshilmadi.",     // HTML
		msgShopAddInvalid:   "Roʻyxatga qoʻshib boʻlmadi: har bir narsa nomi %d belgigacha, bir martada koʻpi bilan %d ta.",
		msgShopListFull:     "Roʻyxatda koʻpi bilan %d ta narsa boʻladi. Olinganlarini yozing yoki tozalang, keyin qoʻshing.",

		msgShopGroupNotMember: "Roʻyxatni faqat guruh ulangan xonadon aʼzolari belgilaydi",
		msgShopRefreshed:      "Yangilandi",
		msgShopItemGone:       "Bu narsa roʻyxatda endi yoʻq",
		msgShopBoughtToast:    "✅ Olindi: %s",
		msgShopUnboughtToast:  "⬜ Yana olinadi: %s",
		msgShopChanged:        "Roʻyxat oʻzgardi — tekshirib, qaytadan bosing",
		msgShopNothingBought:  "Hali hech narsa olindi deb belgilanmagan",
		msgShopClearAsk: "🧹 «%s» roʻyxatidan olingan %d ta narsani olib tashlaymi?\n\n%s\n\n" + // HTML
			"Pul yozilmaydi. Xarajatni yozish kerak boʻlsa — «🧾 Yozish».",
		msgBtnShopClearYes:  "🧹 Ha, olib tashlash",
		msgShopClearedToast: "🧹 Olib tashlandi: %d ta",

		msgShopAskAmount: "🧾 <b>Xaridni yozish</b> · «%s»\n\nOlingan %d ta narsa: %s\n\n" + // HTML
			"Hammasiga qancha toʻladingiz? Summani yozing, masalan: <i>85 000</i> yoki <i>85 000 karta</i>.",
		msgShopDraftTitle:        "🧾 <b>Xarid</b> · «%s»", // HTML
		msgShopDraftItems:        "🛒 %d ta narsa: %s",     // HTML
		msgShopDraftNoCategory:   "🏷 Toifa tanlanmagan",
		msgShopDraftHintCategory: "Toifani tanlang — keyin «Saqlash» chiqadi.",
		msgShopPickCategory:      "Avval toifani tanlang",
		msgShopRecorded:          "🧾 Xarid yozildi, roʻyxatdan %d ta narsa olindi.",
		msgShopAlready:           "ℹ️ Bu xarid allaqachon yozilgan — ikkinchi marta yozilmadi.",
		msgShopRecordChanged: "⚠️ Hech narsa yozilmadi: roʻyxat siz koʻrganingizdan keyin oʻzgardi. " +
			"Tekshirib, «🧾 Yozish»ni qaytadan bosing.",
	},
}

func init() { mergeCatalog(shoppingCatalog[defaultLocale], ruShoppingMessages) }
