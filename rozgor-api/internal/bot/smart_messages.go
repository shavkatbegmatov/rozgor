package bot

// 6-bosqich message keys: smart entry (bank notifications and fiscal
// receipts, drafts) and children's mode (/hamyon, the child's help, join and
// confirmation wording). The texts are in smartCatalog below and merged into
// catalog (the one catalogue the orthography test checks).
const (
	msgCommandWallet = "command_wallet"

	// Smart entry: drafts.
	msgBankTitle          = "bank_title"
	msgReceiptTitle       = "receipt_title"
	msgDraftExpense       = "draft_expense"
	msgDraftIncome        = "draft_income"
	msgDraftCardAccount   = "draft_card_account"
	msgDraftCardChoose    = "draft_card_choose"
	msgDraftAccount       = "draft_account"
	msgDraftChooseAccount = "draft_choose_account"
	msgDraftMerchant      = "draft_merchant"
	msgDraftCategory      = "draft_category"
	msgDraftCategoryNone  = "draft_category_none"
	msgDraftCategoryLearn = "draft_category_learned"
	msgDraftCategoryRule  = "draft_category_rule"
	msgDraftCategoryUsual = "draft_category_usual"
	msgDraftRuleMoveOut   = "draft_rule_transfer_out"
	msgDraftRuleMoveIn    = "draft_rule_transfer_in"
	msgDraftTime          = "draft_time"
	msgDraftHint          = "draft_hint"
	msgDraftHintAccount   = "draft_hint_account"
	msgBtnSave            = "btn_save"
	msgBtnDraftCategory   = "btn_draft_category"
	msgBtnDraftAccount    = "btn_draft_account"
	msgBtnDraftCancel     = "btn_draft_cancel"
	msgBtnOpenReceipt     = "btn_open_receipt"
	msgDraftGone          = "draft_gone"
	msgDraftCancelled     = "draft_cancelled"
	msgDraftCancelToast   = "draft_cancel_toast"
	msgDraftSavedToast    = "draft_saved_toast"
	msgDraftChooseFirst   = "draft_choose_first"
	msgDraftFull          = "draft_full"
	msgDraftRemembered    = "draft_remembered"
	msgDraftP2PHint       = "draft_p2p_hint"
	msgDraftAssumed       = "draft_assumed"

	// Smart entry: outcomes.
	msgBankUnreadable     = "bank_unreadable"
	msgPDFTooLarge        = "pdf_too_large"
	msgPDFUnreadable      = "pdf_unreadable"
	msgReceiptUnreadable  = "receipt_unreadable"
	msgBankAlready        = "bank_already"
	msgDraftPossibleDup   = "draft_possible_dup"
	msgDraftHintDup       = "draft_hint_dup"
	msgBtnSaveAnyway      = "btn_save_anyway"
	msgBtnDraftSimilar    = "btn_draft_similar"
	msgDraftSimilarLead   = "draft_similar_lead"
	msgDraftSimilarGone   = "draft_similar_gone"
	msgDraftSimilarToast  = "draft_similar_toast"
	msgDraftCashback      = "draft_cashback"
	msgDraftCashbackSkip  = "draft_cashback_skip"
	msgBtnDraftCashback   = "btn_draft_cashback"
	msgPickCashbackAcc    = "pick_cashback_account"
	msgCashbackAccChanged = "cashback_account_changed"
	msgCashbackSkipped    = "cashback_skipped_toast"
	msgReceiptAlready     = "receipt_already"
	msgReceiptAlreadyElse = "receipt_already_else"
	msgBankNoAccount      = "bank_no_account"
	msgBalanceDiff        = "balance_diff"
	msgLineBalanceAfter   = "line_balance_after"
	msgLineBalanceStatus  = "line_balance_status"
	msgBalanceTagMatched  = "balance_tag_matched"
	msgBalanceTagVerified = "balance_tag_verified"
	msgBalanceTagMismatch = "balance_tag_mismatch"
	msgBalanceTagBroken   = "balance_tag_broken"
	msgReceiptAskAmount   = "receipt_ask_amount"
	msgReceiptNeedAmount  = "receipt_need_amount"
	msgLinkNotEntry       = "link_not_entry"
	// Chekdagi mahsulotlar.
	msgBtnFetchReceipt    = "btn_fetch_receipt"
	msgReceiptFetched     = "receipt_fetched"
	msgReceiptFetchFailed = "receipt_fetch_failed"
	msgReceiptFetchBusy   = "receipt_fetch_busy"
	msgDraftItems         = "draft_items"

	// Children's mode.
	msgWalletTitle      = "wallet_title"
	msgWalletTitleChild = "wallet_title_child"
	msgWalletLine       = "wallet_line"
	msgWalletEmpty      = "wallet_empty"
	msgWalletEmptyChild = "wallet_empty_child"
	msgWalletGoal       = "wallet_goal"
	msgWalletGoalLeft   = "wallet_goal_left"
	msgWalletGoalDone   = "wallet_goal_done"
	msgWalletNoGoal     = "wallet_no_goal"
	msgWalletRecent     = "wallet_recent"
	msgWalletNoRecent   = "wallet_no_recent"
	msgWalletOut        = "wallet_out"
	msgWalletIn         = "wallet_in"
	msgWalletGift       = "wallet_gift"
	msgWalletMove       = "wallet_move"
	msgWalletMoveOut    = "wallet_move_out"
	msgWalletHint       = "wallet_hint"
	msgChildNotForYou   = "child_not_for_you"
	msgChildNoAccount   = "child_no_account"
	msgStartChild       = "start_child"
	msgHelpChild        = "help_child"
	msgJoinPromptChild  = "join_prompt_child"
	msgJoinPromptChildM = "join_prompt_child_member"
	msgJoinWelcomeChild = "join_welcome_child"
	msgKidGiftTitle     = "kid_gift_title"
	msgKidGiftChanged   = "kid_gift_changed"
	msgKidGiftCard      = "kid_gift_card"
	msgKidGiftTo        = "kid_gift_to"
	msgKidGiftFor       = "kid_gift_for"
	msgKidGiftAsk       = "kid_gift_ask"
	msgBtnKidAccept     = "btn_kid_accept"
	msgBtnKidReject     = "btn_kid_reject"
	msgKidAccepted      = "kid_accepted"
	msgKidRejected      = "kid_rejected"
)

var smartCatalog = map[string]map[string]string{
	"uz": {
		msgCommandWallet: "Mening hamyonim",

		msgBankTitle:          "🏦 <b>Bank xabari</b> · «%s»",                // HTML
		msgReceiptTitle:       "🧾 <b>Soliq cheki</b> · «%s»",                // HTML
		msgDraftExpense:       "➖ Chiqim: <b>%s</b>",                        // HTML
		msgDraftIncome:        "➕ Kirim: <b>%s</b>",                         // HTML
		msgDraftCardAccount:   "💳 Karta ••%s → %s",                          // HTML
		msgDraftCardChoose:    "💳 Karta ••%s — hisobni tanlang",             // HTML
		msgDraftAccount:       "👛 %s",                                       // HTML
		msgDraftChooseAccount: "👛 Hisobni tanlang",                          // HTML
		msgDraftMerchant:      "🏪 %s",                                       // HTML
		msgDraftCategory:      "🏷 %s",                                       // HTML
		msgDraftCategoryNone:  "🏷 Toifa tanlanmagan — «%s» boʻlib yoziladi", // HTML
		msgDraftCategoryLearn: "🏷 %s (oldingi safar shunday tanlagansiz)",   // HTML
		msgDraftTime:          "🕓 %s",                                       // HTML
		msgDraftHint:          "Hammasi toʻgʻrimi? «Saqlash»ni bosing — shundagina yoziladi.",
		msgDraftHintAccount:   "Qaysi hisobdan? Hisobni tanlang — keyin «Saqlash» chiqadi.",
		msgBtnSave:            "💾 Saqlash",
		msgBtnDraftCategory:   "🏷 Toifa",
		msgBtnDraftAccount:    "👛 Hisob",
		msgBtnDraftCancel:     "✖️ Bekor qilish",
		msgBtnOpenReceipt:     "🧾 Chekni ochish",
		msgDraftGone:          "Bu qoralama eskirgan yoki yopilgan. Xabarni qaytadan yuboring.",
		msgDraftCancelled:     "Qoralama bekor qilindi — hech narsa yozilmadi.",
		msgDraftCancelToast:   "Bekor qilindi",
		msgDraftSavedToast:    "Saqlandi",
		msgDraftChooseFirst:   "Avval hisobni tanlang.",
		msgDraftFull:          "Ochiq qoralamalar juda koʻp. Birozdan keyin qayta yuboring yoki qoʻlda yozing.",
		msgDraftRemembered:    "🧠 «%s» bundan keyin «%s» toifasiga tushadi.", // HTML
		msgDraftAssumed:       "ℹ️ Bank bu xabarda kirim yoki chiqim ekanini yozmagan. Bunday xabar odatda kirim — saqlashdan oldin tekshiring.",
		msgDraftCategoryRule:  "🏷 %s (izoh qoidangiz boʻyicha)",                                                                                                                 // HTML
		msgDraftCategoryUsual: "🏷 %s (bu nom bilan odatda shunday yozilgan)",                                                                                                    // HTML
		msgDraftRuleMoveOut:   "↔️ Izoh qoidangiz boʻyicha bu — «%s» hisobiga oʻtkazma. «Saqlash» uni xarajat qilib yozadi: oʻtkazma boʻlsa, ilovada «Oʻtkazma» qilib yozing.",  // HTML
		msgDraftRuleMoveIn:    "↔️ Izoh qoidangiz boʻyicha bu — «%s» hisobidan oʻtkazma. «Saqlash» uni daromad qilib yozadi: oʻtkazma boʻlsa, ilovada «Oʻtkazma» qilib yozing.", // HTML
		msgDraftP2PHint:       "↔️ Kartadan kartaga (P2P) oʻtkazmaga oʻxshaydi — oʻz kartalaringiz orasida boʻlsa, ilovada «Oʻtkazma» qilib yozing.",

		msgBankUnreadable: "Bu bank xabariga oʻxshaydi, lekin uni oʻqiy olmadim — hech narsa yozilmadi. " + // HTML
			"Qoʻlda yozing, masalan: <i>45000 korzinka karta</i>.",
		msgPDFTooLarge: "📄 Bu PDF fayl juda katta (2 MB dan katta) — oʻqilmadi.",
		msgPDFUnreadable: "📄 Bu PDF chekni oʻqiy olmadim (parollangan, skaner rasm yoki notanish shakl) — hech narsa yozilmadi. " +
			"Ilovada qoʻlda kiriting.",
		msgReceiptUnreadable: "Bu soliq cheki havolasiga oʻxshaydi, lekin uni oʻqiy olmadim — hech narsa yozilmadi. " + // HTML
			"QR koddagi havolani toʻliq yuboring yoki xarajatni qoʻlda yozing.",
		msgBankAlready:        "ℹ️ Bu xabar allaqachon yozilgan — ikkinchi marta yozilmadi.",
		msgDraftPossibleDup:   "⚠️ Shu summadagi oʻxshash amal allaqachon yozilgan. Bitta amal ikki marta tushmasligi uchun avval uni koʻring.",
		msgDraftHintDup:       "Bu boshqa amal boʻlsa — «Baribir saqlash». Oʻsha amalning oʻzi boʻlsa — «Bekor qilish».",
		msgBtnSaveAnyway:      "💾 Baribir saqlash",
		msgBtnDraftSimilar:    "🔎 Oʻxshash amalni koʻrish",
		msgDraftSimilarLead:   "🔎 Oldin yozilgan oʻxshash amal:",
		msgDraftSimilarGone:   "Oʻxshash amal endi yoʻq",
		msgDraftSimilarToast:  "Oʻxshash amal bor — hali yozilmadi",
		msgDraftCashback:      "🎁 Keshbek: <b>+%s</b> → %s", // HTML
		msgDraftCashbackSkip:  "yozilmasin",
		msgBtnDraftCashback:   "🎁 Keshbek hisobi",
		msgPickCashbackAcc:    "🎁 Keshbek (%s) qaysi hisobga tushsin?",
		msgCashbackAccChanged: "Keshbek hisobi: %s",
		msgCashbackSkipped:    "Keshbek yozilmaydi",
		msgReceiptAskAmount: "🧾 <b>Soliq cheki</b> · «%s»\n\n" + // HTML
			"QR kodda summa yoʻq. Chekdagi summani yozing, masalan: <i>45 000</i>.\n" +
			"Summani chekning oʻzidan yoki «Chekni ochish» tugmasi bilan soliq saytidan koʻrishingiz mumkin.",
		msgReceiptNeedAmount:  "Avval chekdagi summani yozing.",
		msgBtnFetchReceipt:    "📥 Summani chekdan olish",
		msgReceiptFetched:     "Chekdan olindi — tekshirib, saqlang",
		msgReceiptFetchFailed: "Chekni soliq tizimidan olib boʻlmadi — summani oʻzingiz yozing.",
		msgReceiptFetchBusy:   "Soʻrovlar juda koʻp — birozdan keyin urinib koʻring yoki summani yozing.",
		msgDraftItems:         "🛒 Chekda %d ta mahsulot — amal bilan birga saqlanadi",
		msgLinkNotEntry:       "Havola xarajat emas — hech narsa yozilmadi. Xarajatni yozing, masalan: «non 5000».",
		msgReceiptAlready:     "ℹ️ Bu chek allaqachon yozilgan — ikkinchi marta yozilmadi.",
		msgReceiptAlreadyElse: "ℹ️ Bu chek xonadoningizda allaqachon yozilgan — ikkinchi marta yozilmadi.",
		msgBankNoAccount: "«%s» xonadonida sizniki yoki umumiy %s hisobi yoʻq, shuning uchun hech narsa yozilmadi. " + // HTML
			"Avval ilovada hisob oching.",
		msgBalanceDiff: "ℹ️ Bank aytgan qoldiq: %s, Roʻzgʻorda: %s (farq %s). Kerak boʻlsa, ilovada hisobni oching → " + // HTML
			"«Balansni toʻgʻrilash».",
		msgLineBalanceAfter:   "💳 Qoldiq: <b>%s</b>",      // HTML
		msgLineBalanceStatus:  "💳 Qoldiq: <b>%s</b> · %s", // HTML
		msgBalanceTagMatched:  "✓ mos",
		msgBalanceTagVerified: "✅ tekshirilgan",
		msgBalanceTagMismatch: "⚠️ farq bor",
		msgBalanceTagBroken:   "⚠️ buzilgan",

		msgWalletTitle:      "👛 <b>Mening hisoblarim</b> · «%s»", // HTML
		msgWalletTitleChild: "👛 <b>Hamyonim</b>",                 // HTML
		msgWalletLine:       "• %s: <b>%s</b>",                   // HTML
		msgWalletEmpty: "«%s» xonadonida shaxsiy hisobingiz yoʻq. Ilovada hisob ochib, egasini oʻzingiz qilib qoʻysangiz, " + // HTML
			"u shu yerda koʻrinadi.",
		msgWalletEmptyChild: "Hamyoningiz hali ochilmagan. Ota-onangizdan ilovada sizga hisob ochib berishini soʻrang.",
		msgWalletGoal:       "🎯 <b>%s</b>: %s (%d%%)", // HTML
		msgWalletGoalLeft:   "   Yana %s kerak",       // HTML
		msgWalletGoalDone:   "   ✅ Maqsadga yetdingiz!",
		msgWalletNoGoal:     "🎯 Maqsad hali yoʻq — ilovada qoʻyish mumkin.",
		msgWalletRecent:     "<b>Oxirgi yozuvlar</b>", // HTML
		msgWalletNoRecent:   "Hali yozuv yoʻq.",
		msgWalletOut:        "%s · ➖ %s · %s",        // HTML
		msgWalletIn:         "%s · ➕ %s · %s",        // HTML
		msgWalletGift:       "%s · ➕ %s · %s berdi",  // HTML
		msgWalletMove:       "%s · ↔️ %s · oʻtkazma", // HTML
		msgWalletMoveOut:    "oʻtkazma",
		msgWalletHint: "Sarflasangiz, shunchaki yozing: <i>muzqaymoq 8000</i>. " + // HTML
			"Pul tushsa: <i>+20 000 choʻntak puli</i>.",
		msgChildNotForYou: "Bu buyruq kattalar uchun 🙂 Siz uchun: /hamyon — hamyoningiz, /bugun — bugungi yozuvlar, /oy — shu oy. " +
			"Xarajatni shunchaki yozing, masalan: «muzqaymoq 8000».",
		msgChildNoAccount: "Hamyoningizda hali hisob yoʻq, shuning uchun hech narsa yozilmadi. " +
			"Ota-onangizdan ilovada sizga hisob ochib berishini soʻrang.",
		msgStartChild: "Men sizning hamyoningizni yuritaman 👛\n\n" +
			"✍️ Pul sarflasangiz, shunchaki yozing: «muzqaymoq 8000» yoki «daftar 12 ming».\n" +
			"➕ Pul tushsa: «+20 000 choʻntak puli».\n" +
			"🏦 Bank kartangizdan xabar kelsa, uni menga yuboring — men qoralama tayyorlayman.\n\n" +
			"/hamyon — qancha pulingiz bor va maqsadingiz\n" +
			"/bugun — bugungi yozuvlar\n" +
			"/oy — shu oy hisobotingiz\n" +
			"/eslatma — kechki eslatma\n" +
			"/yordam — misollar",
		msgHelpChild: "👛 <b>Hamyoningiz</b>\n\n" + // HTML
			"Pul sarflasangiz, oddiy xabar bilan yozing:\n" +
			"• muzqaymoq 8000\n" +
			"• daftar 12 ming\n" +
			"• kecha taksi 15 000\n\n" +
			"Pul tushsa, oldiga «+» qoʻying: <i>+20 000 choʻntak puli</i>. " +
			"Yozuvdan keyingi tugmalar bilan toifani tuzatish yoki yozuvni oʻchirish mumkin.\n\n" +
			"Ota-onangiz sizga pul bersa, men xabar beraman — «Oldim» yoki «Olmadim» tugmasini bosasiz.\n" +
			"Bank kartangizdan kelgan xabarni yoki chekdagi QR havolani yuborsangiz, qoralama tayyorlayman: " +
			"«Saqlash»ni bosmaguningizcha hech narsa yozilmaydi.\n\n" +
			"<b>Buyruqlar</b>\n" +
			"/hamyon — hamyoningiz, maqsadingiz va oxirgi yozuvlar\n" +
			"/bugun — bugungi yozuvlar\n" +
			"/oy — shu oydagi xarajat va kirimlaringiz\n" +
			"/eslatma — kechki eslatma: bugun hech narsa yozmagan boʻlsangiz, eslataman\n" +
			"/til — tilni tanlash\n" +
			"/bekor — ochiq savolni bekor qilish\n" +
			"/yordam — shu yordam",
		msgJoinPromptChild: "Sizni «%s» xonadoniga taklif qilishdi 👋\n\n" +
			"Siz bu yerda bola sifatida boʻlasiz: oʻz hamyoningizni — choʻntak pulingiz, xarajatlaringiz va " +
			"maqsadingizni koʻrasiz. Oilaning boshqa hisoblari va xarajatlari sizga koʻrinmaydi.\n\n" +
			"Qoʻshilasizmi?",
		msgJoinPromptChildM: "Sizni «%s» xonadoniga taklif qilishdi 👋\n\n" +
			"Siz bu yerda bola sifatida boʻlasiz: «%s» hamyoni sizga oʻtadi — choʻntak pulingiz, xarajatlaringiz va " +
			"maqsadingizni koʻrasiz. Oilaning boshqa hisoblari va xarajatlari sizga koʻrinmaydi.\n\n" +
			"Qoʻshilasizmi?",
		msgJoinWelcomeChild: "🎉 Xush kelibsiz! Siz «%s» xonadoniga qoʻshildingiz.\n\n" +
			"👛 Sizning hamyoningiz bor: unda choʻntak pulingiz va xarajatlaringiz turadi. " +
			"Qancha pulingiz borligini /hamyon koʻrsatadi.\n" +
			"✍️ Pul sarflasangiz, shunchaki yozing: «muzqaymoq 8000».\n" +
			"🎁 Ota-onangiz pul bersa, men soʻrayman — «Oldim» tugmasini bosasiz.",
		msgKidGiftTitle:   "🎁 <b>%s</b> sizga <b>%s</b> berdi",                // HTML
		msgKidGiftChanged: "✏️ <b>%s</b> bergan pul oʻzgartirildi: <b>%s</b>", // HTML
		msgKidGiftCard:    "🎁 <b>%s</b> bergan pul: <b>%s</b>",                // HTML
		msgKidGiftTo:      "👛 Qayerga: %s",                                    // HTML
		msgKidGiftFor:     "📌 Nima uchun: %s",                                 // HTML
		msgKidGiftAsk:     "Pulni oldingizmi?",
		msgBtnKidAccept:   "✅ Oldim",
		msgBtnKidReject:   "❌ Olmadim",
		msgKidAccepted:    "✅ Rahmat! Pul hamyoningizda.",
		msgKidRejected:    "❌ «Olmadim» dedingiz — %s buni koʻradi.", // HTML
	},
}

func init() { mergeCatalog(smartCatalog[defaultLocale], ruSmartMessages) }
