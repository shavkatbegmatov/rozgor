package bot

import (
	"fmt"

	"github.com/shavkatbegmatov/rozgor/rozgor-api/internal/i18n"
)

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

	// /til: the user's language (users.locale), for the bot and the app.
	msgCommandLanguage = "command_language"
	msgLanguagePrompt  = "language_prompt"
	msgLanguageChanged = "language_changed"
	msgLanguageToast   = "language_toast"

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
	msgArchivedAccount   = "archived_account"
	msgArchivedCategory  = "archived_category"
	msgArchivedDebt      = "archived_debt"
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

	// 2-bosqich: debts, confirmations, reminders.
	msgCommandDebts      = "command_debts"
	msgDebtsTitle        = "debts_title"
	msgDebtsEmpty        = "debts_empty"
	msgDebtsOwedToUs     = "debts_owed_to_us"
	msgDebtsWeOwe        = "debts_we_owe"
	msgDebtsFamily       = "debts_family"
	msgDebtLine          = "debt_line"
	msgDebtTitled        = "debt_titled"
	msgDebtDue           = "debt_due"
	msgDebtDueToday      = "debt_due_today"
	msgDebtOverdue       = "debt_overdue"
	msgDebtPlan          = "debt_plan"
	msgDebtsTotal        = "debts_total"
	msgFamilyOwesMe      = "family_owes_me"
	msgFamilyIOwe        = "family_i_owe"
	msgFamilyOwes        = "family_owes"
	msgFamilySettled     = "family_settled"
	msgCardOwesMe        = "card_owes_me"
	msgCardIOwe          = "card_i_owe"
	msgCardOwes          = "card_owes"
	msgCardSettled       = "card_settled"
	msgSomeMember        = "some_member"
	msgTodayDebtsTitle   = "today_debts_title"
	msgTodayDebtLine     = "today_debt_line"
	msgDebtLent          = "debt_lent"
	msgDebtRepaidByUs    = "debt_repaid_by_us"
	msgDebtRepaidToUs    = "debt_repaid_to_us"
	msgDebtBorrowed      = "debt_borrowed"
	msgDebtOpened        = "debt_opened"
	msgDebtChargeSuffix  = "debt_charge_suffix"
	msgConfirmNewTitle   = "confirm_new_title"
	msgConfirmNewLead    = "confirm_new_lead"
	msgConfirmChgTitle   = "confirm_changed_title"
	msgConfirmChgLead    = "confirm_changed_lead"
	msgConfirmExplain    = "confirm_explain"
	msgConfirmCardTitle  = "confirm_card_title"
	msgRejectedTitle     = "rejected_title"
	msgRejectedLead      = "rejected_lead"
	msgRejectedHint      = "rejected_hint"
	msgLineTransfer      = "line_transfer"
	msgLineExpense       = "line_expense"
	msgLineFrom          = "line_from"
	msgLineTo            = "line_to"
	msgLineForWhom       = "line_for_whom"
	msgLinePurpose       = "line_purpose"
	msgLineFamilyDebt    = "line_family_debt"
	msgAccountMine       = "account_mine"
	msgAccountShared     = "account_shared"
	msgAccountOf         = "account_of"
	msgYou               = "you"
	msgPurposeHousehold  = "purpose_household"
	msgPurposeAllowance  = "purpose_allowance"
	msgPurposeGift       = "purpose_gift"
	msgPurposeOther      = "purpose_other"
	msgBtnAccept         = "btn_accept"
	msgBtnReject         = "btn_reject"
	msgAccepted          = "accepted"
	msgAcceptedToast     = "accepted_toast"
	msgRejected          = "rejected"
	msgRejectedToast     = "rejected_toast"
	msgAlreadyConfirmed  = "already_confirmed"
	msgAlreadyRejected   = "already_rejected"
	msgConfirmChanged    = "confirm_changed"
	msgConfirmChangedTst = "confirm_changed_toast"
	msgConfirmNotNeeded  = "confirm_not_needed"
	msgConfirmDeleted    = "confirm_deleted"
	msgConfirmNotYours   = "confirm_not_yours"
	msgDueBeforeTitle    = "due_before_title"
	msgDueTodayTitle     = "due_today_title"
	msgDueOverdueTitle   = "due_overdue_title"
	msgDueWhoLent        = "due_who_lent"
	msgDueWhoBorrowed    = "due_who_borrowed"
	msgDueDateLeft       = "due_date_left"
	msgDueDate           = "due_date"
	msgDueDateToday      = "due_date_today"
	msgDueDateOverdue    = "due_date_overdue"
	msgDueHintLent       = "due_hint_lent"
	msgDueHintBorrowed   = "due_hint_borrowed"
	msgPlanBeforeTitle   = "plan_before_title"
	msgPlanDayTitle      = "plan_day_title"
	msgPlanAmount        = "plan_amount"
	msgPlanHintLent      = "plan_hint_lent"
	msgPlanHintBorrowed  = "plan_hint_borrowed"

	// 3-bosqich: utilities, readings, recurring payments.
	msgCommandUtilities     = "command_utilities"
	msgCommandPayments      = "command_payments"
	msgUnitKwh              = "unit_kwh"
	msgUnitM3               = "unit_m3"
	msgUnitGcal             = "unit_gcal"
	msgTomorrow             = "tomorrow"
	msgBillBeforeTitle      = "bill_before_title"
	msgBillDayTitle         = "bill_day_title"
	msgLineProperty         = "line_property"
	msgLineProvider         = "line_provider"
	msgLineAccountNumber    = "line_account_number"
	msgBillDate             = "bill_date"
	msgLastPaid             = "last_paid"
	msgLastPaidNone         = "last_paid_none"
	msgExpectedCost         = "expected_cost"
	msgPrepaidBalance       = "prepaid_balance"
	msgPrepaidDays          = "prepaid_days"
	msgBillHint             = "bill_hint"
	msgViewerHint           = "viewer_hint"
	msgBtnBillPaid          = "btn_bill_paid"
	msgReadingTitle         = "reading_title"
	msgLastReading          = "last_reading"
	msgNoReadingYet         = "no_reading_yet"
	msgReadingHint          = "reading_hint"
	msgBtnReading           = "btn_reading"
	msgRuleBeforeTitle      = "rule_before_title"
	msgRuleDueTitle         = "rule_due_title"
	msgRuleOverdueTitle     = "rule_overdue_title"
	msgIncBeforeTitle       = "inc_before_title"
	msgIncDueTitle          = "inc_due_title"
	msgIncOverdueTitle      = "inc_overdue_title"
	msgRuleAmount           = "rule_amount"
	msgRuleAmountAsk        = "rule_amount_ask"
	msgIncAmountAsk         = "inc_amount_ask"
	msgRuleDate             = "rule_date"
	msgRuleDateLeft         = "rule_date_left"
	msgRuleDateToday        = "rule_date_today"
	msgRuleDateOverdue      = "rule_date_overdue"
	msgRuleHintFixed        = "rule_hint_fixed"
	msgRuleHintAsk          = "rule_hint_ask"
	msgIncHintFixed         = "inc_hint_fixed"
	msgIncHintAsk           = "inc_hint_ask"
	msgBtnPaid              = "btn_paid"
	msgBtnReceived          = "btn_received"
	msgBtnSkip              = "btn_skip"
	msgRuleRecorded         = "rule_recorded"
	msgIncRecorded          = "inc_recorded"
	msgRuleAlready          = "rule_already"
	msgIncAlready           = "inc_already"
	msgRulePrompt           = "rule_prompt"
	msgIncPrompt            = "inc_prompt"
	msgRulePromptWarn       = "rule_prompt_warn"
	msgIncPromptWarn        = "inc_prompt_warn"
	msgRuleAnswered         = "rule_answered"
	msgIncAnswered          = "inc_answered"
	msgRuleArchived         = "rule_archived"
	msgRulePaused           = "rule_paused"
	msgRuleMoved            = "rule_moved"
	msgNextDue              = "next_due"
	msgRuleDuePaid          = "rule_due_paid"
	msgRuleSkipped          = "rule_skipped"
	msgRuleClosedToast      = "rule_closed_toast"
	msgRecordedToast        = "recorded_toast"
	msgSkippedToast         = "skipped_toast"
	msgAnomalyTitle         = "anomaly_title"
	msgAnomalyLead          = "anomaly_lead"
	msgAnomalyTotal         = "anomaly_total"
	msgAnomalyCost          = "anomaly_cost"
	msgAnomalyBy            = "anomaly_by"
	msgAnomalyHint          = "anomaly_hint"
	msgPhotoCaptionTitle    = "photo_caption_title"
	msgPhotoCaptionValue    = "photo_caption_value"
	msgItemGone             = "item_gone"
	msgBtnCancelAsk         = "btn_cancel_ask"
	msgDialogsFull          = "dialogs_full"
	msgBillAlreadyPaid      = "bill_already_paid"
	msgBillAlreadyPaidToast = "bill_already_paid_toast"
	msgBillPaidBy           = "bill_paid_by"
	msgReadingSavedNumber   = "reading_saved_number"
	msgBillPrompt           = "bill_prompt"
	msgAmountExample        = "amount_example"
	msgBillPromptWarn       = "bill_prompt_warn"
	msgCancelHint           = "cancel_hint"
	msgAskToast             = "ask_toast"
	msgAnswerCurrency       = "answer_currency"
	msgBillRecorded         = "bill_recorded"
	msgAnsweredBill         = "answered_bill"
	msgLinkedService        = "linked_service"
	msgNoMeter              = "no_meter"
	msgReadingToday         = "reading_today"
	msgReadingTodayToast    = "reading_today_toast"
	msgReadingPrompt        = "reading_prompt"
	msgReadingExample       = "reading_example"
	msgReadingPromptWarn    = "reading_prompt_warn"
	msgResetPrompt          = "reset_prompt"
	msgBtnResetYes          = "btn_reset_yes"
	msgBtnResetNo           = "btn_reset_no"
	msgAskClosed            = "ask_closed"
	msgReadingTodayShort    = "reading_today_short"
	msgReadingRefused       = "reading_refused"
	msgReadingValue         = "reading_value"
	msgReadingNewMeter      = "reading_new_meter"
	msgReadingRecorded      = "reading_recorded"
	msgAnsweredReading      = "answered_reading"
	msgFirstReading         = "first_reading"
	msgReadingPrev          = "reading_prev"
	msgReadingUsed          = "reading_used"
	msgReadingDaily         = "reading_daily"
	msgReadingCost          = "reading_cost"
	msgTierLine             = "tier_line"
	msgNoTariff             = "no_tariff"
	msgReadingAnomaly       = "reading_anomaly"
	msgPhotoInvite          = "photo_invite"
	msgStillOpen            = "still_open"
	msgAnswerBadAmount      = "answer_bad_amount"
	msgAnswerExtraWords     = "answer_extra_words"
	msgAnswerBadReading     = "answer_bad_reading"
	msgAskCancelled         = "ask_cancelled"
	msgAskCancelledByCmd    = "ask_cancelled_by_cmd"
	msgAskExpired           = "ask_expired"
	msgPromptMark           = "prompt_mark"
	msgNothingToCancel      = "nothing_to_cancel"
	msgPhotoBeforeValue     = "photo_before_value"
	msgPhotoDuringAmount    = "photo_during_amount"
	msgPhotoUnknown         = "photo_unknown"
	msgPhotoAttached        = "photo_attached"
	msgLinkedTo             = "linked_to"
	msgUtilitiesTitle       = "utilities_title"
	msgUtilitiesEmpty       = "utilities_empty"
	msgPropertyHead         = "property_head"
	msgMoreServices         = "more_services"
	msgSvcHead              = "svc_head"
	msgSvcDetail            = "svc_detail"
	msgSvcPaid              = "svc_paid"
	msgSvcOverdue           = "svc_overdue"
	msgSvcDueToday          = "svc_due_today"
	msgSvcDueTomorrow       = "svc_due_tomorrow"
	msgSvcDueOn             = "svc_due_on"
	msgSvcNotPaid           = "svc_not_paid"
	msgSvcReading           = "svc_reading"
	msgSvcNoReading         = "svc_no_reading"
	msgSvcReadingDue        = "svc_reading_due"
	msgSvcExpected          = "svc_expected"
	msgSvcPrepaid           = "svc_prepaid"
	msgSvcAnomaly           = "svc_anomaly"
	msgBtnReadingOf         = "btn_reading_of"
	msgBtnPayOf             = "btn_pay_of"
	msgPaymentsTitle        = "payments_title"
	msgPaymentsEmpty        = "payments_empty"
	msgPaymentsOverdue      = "payments_overdue"
	msgPaymentsUpcoming     = "payments_upcoming"
	msgDueLine              = "due_line"
	msgDueServiceName       = "due_service_name"
	msgDueAmountUnknown     = "due_amount_unknown"
	msgDueAmountExpected    = "due_amount_expected"
	msgDueAmountVaries      = "due_amount_varies"
	msgDueIncomeVaries      = "due_income_varies"
	msgDueIncome            = "due_income"
	msgBtnListPay           = "btn_list_pay"
	msgBtnListSkip          = "btn_list_skip"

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

// catalog is keyed by locale, then message key. "uz" (Latin) is the source,
// written here and in each area's catalog (planning_messages.go, …); "ru" is
// translated by hand in the *_ru.go files (every uz key, the same fmt
// arguments: catalog_ru_test.go); "uz-Cyrl" is never written: T generates it
// from "uz" (i18n.Translit), so a new uz text is in Cyrillic at once.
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

		msgCommandLanguage: "Tilni tanlash",
		msgLanguagePrompt:  "🌐 Tilni tanlang. Tanlov botdagi xabarlarga ham, ilovaga ham qoʻllanadi.",
		msgLanguageChanged: "✅ Endi bot va ilova shu tilda.",
		msgLanguageToast:   "Til saqlandi",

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
			"«150 ming bozor naqd» yoki «+5 mln oylik». Bank xabarini yoki chekdagi QR havolani yuborsangiz, " +
			"qoralama tayyorlayman.\n\n" +
			"/hamyon — shaxsiy hisoblaringiz\n" +
			"/balans — hisoblar qoldigʻi\n" +
			"/bugun — bugungi yozuvlar\n" +
			"/oy — shu oy hisoboti\n" +
			"/yil — yil yakuni\n" +
			"/xarid — xarid roʻyxati\n" +
			"/sirli — sirli xarajat (masalan, sovgʻa)\n" +
			"/qarz — ochiq qarzlar\n" +
			"/kommunal — kommunal xizmatlar holati\n" +
			"/tolovlar — yaqin ikki haftadagi toʻlovlar\n" +
			"/byudjet — shu oy byudjeti\n" +
			"/maqsad — jamgʻarma maqsadlari\n" +
			"/nusxa — xonadon nusxasi (boshliq uchun)\n" +
			"/doira — oila doiralari: kim kimga qancha berishi kerak\n" +
			"/gap — gaplar: navbat kimda, kim toʻladi\n" +
			"/toyona — kim bilan qancha toʻyona oldi-berdi boʻlgan\n" +
			"/eslatma — kechki eslatma\n" +
			"/til — tilni tanlash\n" +
			"/yordam — misollar\n\n" +
			"Oila guruhiga meni qoʻshib, u yerda /ulash yozsangiz, haftalik xulosa va oylik hisobot guruhga keladi.",
		msgHelp: "✍️ <b>Qanday yoziladi</b>\n\n" + // HTML
			"Xarajat yoki daromadni oddiy xabar bilan yuboring:\n" +
			"• 150 ming bozor naqd\n" +
			"• taksi 25000 karta\n" +
			"• +5 mln oylik\n" +
			"• kecha dorixona 85 000\n" +
			"• 100$ sovgʻa\n\n" +
			"Summa oldida «+» boʻlsa yoki «oylik», «maosh» kabi soʻz boʻlsa — daromad, qolgani — xarajat. " +
			"«naqd» yoki «karta» hisobni, «kecha» kunni bildiradi. Lotin, kirill va rus yozuvida yozish mumkin.\n\n" +
			"Bir nechta yozuvni bitta xabarda, har birini yangi qatordan yuborish mumkin: roʻyxat boʻlib keladi va " +
			"«Hammasini yozish»ni bosmaguningizcha hech narsa yozilmaydi.\n\n" +
			"Yozuvdan keyingi tugmalar bilan toifa va hisobni tuzatish yoki yozuvni oʻchirish mumkin. " +
			"Tuzatgan toifangiz eslab qolinadi.\n\n" +
			"<b>Bank xabari va chek</b>\n" +
			"Bank kartangiz haqidagi SMS yoki bank botining xabarini shu yerga yuboring (forward qiling), " +
			"yoki soliq chekidagi QR havolani (ofd.soliq.uz) joʻnating: summa, hisob, savdo nuqtasi va vaqtni " +
			"qoralama qilib koʻrsataman. «Saqlash»ni bosmaguningizcha hech narsa yozilmaydi; bitta xabar yoki chek " +
			"faqat bir marta yoziladi. Tanlagan toifangiz shu savdo nuqtasi uchun eslab qolinadi. " +
			"Bank botidan bir nechta xabarni birdaniga forward qilsangiz, ular bitta roʻyxat boʻlib keladi " +
			"(«Hammasini yozish»); bank botining balans javobini yuborsangiz, kartalarni hisoblar bilan solishtiraman.\n\n" +
			"<b>Buyruqlar</b>\n" +
			"/hamyon — shaxsiy hisoblaringiz, maqsadlar va oxirgi yozuvlar\n" +
			"/balans — hisoblar qoldigʻi\n" +
			"/bugun — bugungi yozuvlar\n" +
			"/oy — shu oy hisoboti\n" +
			"/yil — yil yakuni: jamgʻarilgani, eng koʻp xarajat, oʻtgan yil bilan solishtirish; /yil 2025 — oʻsha yil\n" +
			"/xarid non, sut — xarid roʻyxati: qoʻshish, olinganini belgilash va bitta xarajat qilib yozish\n" +
			"/sirli 250 ming velosiped — sirli xarajat: toifa va izoh siz tanlagan sanagacha boshqalardan yashirin\n" +
			"/qarz — ochiq qarzlar: kim kimga qarzdor\n" +
			"/kommunal — kommunal xizmatlar: toʻlov, koʻrsatkich, kutilayotgan summa\n" +
			"/tolovlar — yaqin ikki haftadagi toʻlovlar\n" +
			"/byudjet — shu oy byudjeti: qancha qoldi, bugun yana qancha sarflash mumkin\n" +
			"/maqsad — jamgʻarma maqsadlari va oyiga qancha kerakligi\n" +
			"/nusxa — xonadonning toʻliq nusxasi fayl boʻlib (boshliq uchun)\n" +
			"/doira — oila doiralari: umumiy ishlarda kim kimga qancha berishi kerak\n" +
			"/gap — gaplar: joriy navbat, kim toʻladi, sizdan nima kutilmoqda\n" +
			"/toyona Akmal — toʻyga borishdan oldin: Akmal bilan qancha toʻyona oldi-berdi boʻlgan\n" +
			"/eslatma — kechki eslatma: bugun hech narsa yozmagan boʻlsangiz, tanlagan soatingizda eslataman\n" +
			"/xonadon — xonadonni almashtirish\n" +
			"/til — tilni tanlash: oʻzbekcha (lotin yoki kirill) yoki ruscha\n" +
			"/bekor — ochiq savolni bekor qilish\n" +
			"/yordam — shu yordam\n\n" +
			"Oila aʼzosi sizga pul oʻtkazganini yoki siz uchun toʻlaganini yozsa, bot tasdiqlashni soʻraydi. " +
			"Qarz muddati va oylik toʻlov kunini ham eslatib turadi.\n\n" +
			"<b>Kommunal va doimiy toʻlovlar</b>\n" +
			"Toʻlov va koʻrsatkich kunlari, ijara yoki bogʻcha kabi doimiy toʻlovlar haqida eslataman. " +
			"Eslatmadagi tugma bilan toʻlovni yoki hisoblagich koʻrsatkichini shu yerda yozasiz; " +
			"koʻrsatkichdan keyin hisoblagich rasmini yuborsangiz, unga biriktiraman. " +
			"Bot savol bersa, keyingi xabaringiz oʻsha savolga javob boʻladi — buni bot alohida aytadi. " +
			"«svet 120 000» kabi yozuv xonadondagi yagona elektr xizmatiga oʻzi bogʻlanadi.\n\n" +
			"<b>Byudjet va oila guruhi</b>\n" +
			"Byudjet qoʻyilgan boʻlsa, xarajatdan keyin bugun yana qancha sarflash mumkinligini aytaman, " +
			"limitga yaqinlashganda ogohlantiraman. Meni oila guruhiga qoʻshib, u yerda /ulash yozsangiz, " +
			"haftalik xulosa, oylik hisobot va byudjet ogohlantirishlari guruhga keladi. Har oyning 1-kuni " +
			"boshliqlarga xonadon nusxasini fayl qilib yuboraman.\n\n" +
			"<b>Oila doirasi va toʻyona</b>\n" +
			"Bir nechta xonadon (aka-uka oilalari, ota-ona) toʻy yoki jamgʻarma kabi umumiy ishlarni doirada yuritadi. " +
			"Doirada faqat umumiy ishlar koʻrinadi — hisob va xarajatlaringiz koʻrinmaydi. Boshqa xonadon sizga pul " +
			"berganini yozsa, tasdiqlashni soʻrayman; jamgʻarma va gap badali kunini eslataman. Toʻy yoki sovgʻa xarajatidan " +
			"keyin uni toʻyona daftariga yozish tugmasi chiqadi.",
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
		msgArchivedAccount:   "Bu hisob arxivlangan, boshqasini tanlang.",
		msgArchivedCategory:  "Bu toifa arxivlangan, boshqasini tanlang.",
		msgArchivedDebt:      "Bu qarz yopilgan: uning harakatlarini oʻzgartirib boʻlmaydi. Kerak boʻlsa, ilovada qarzni qayta oching.",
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

		// 2-bosqich. Texts marked HTML: %s arguments are escaped by the caller.
		msgCommandDebts:  "Ochiq qarzlar",
		msgDebtsTitle:    "🤝 <b>Qarzlar</b> · «%s»", // HTML
		msgDebtsEmpty:    "Ochiq qarz yoʻq. Qarz berganingiz yoki olganingizni ilovada yozib boring — muddati kelganda eslatib turaman.",
		msgDebtsOwedToUs: "<b>Bizga qarzdor</b>",  // HTML
		msgDebtsWeOwe:    "<b>Biz qarzdormiz</b>", // HTML
		msgDebtsFamily:   "<b>Oila ichida</b>",    // HTML
		msgDebtLine:      "• %s: <b>%s</b>",       // HTML
		msgDebtTitled:    "%s (%s)",               // HTML
		msgDebtDue:       "muddat %s",
		msgDebtDueToday:  "⏰ muddat bugun",
		msgDebtOverdue:   "⚠️ muddati oʻtgan (%s)",
		msgDebtPlan:      "oyiga %s, har oyning %d-kuni",          // HTML
		msgDebtsTotal:    "Jami: <b>%s</b>",                       // HTML
		msgFamilyOwesMe:  "• %s sizga qarzdor: <b>%s</b>",         // HTML
		msgFamilyIOwe:    "• Siz %s oldida qarzdorsiz: <b>%s</b>", // HTML
		msgFamilyOwes:    "• %s %s oldida qarzdor: <b>%s</b>",     // HTML
		msgFamilySettled: "oʻzaro qarz qolmadi",
		msgCardOwesMe:    "Endi %s sizga %s qarzdor.",         // HTML
		msgCardIOwe:      "Endi siz %s oldida %s qarzdorsiz.", // HTML
		msgCardOwes:      "Endi %s %s oldida %s qarzdor.",     // HTML
		msgCardSettled:   "Endi oʻzaro qarz qolmadi.",
		msgSomeMember:    "oila aʼzosi",

		msgTodayDebtsTitle:  "<b>Qarz harakatlari</b> (xarajat ham, daromad ham emas)", // HTML
		msgTodayDebtLine:    "🤝 %s · %s · %s",                                          // HTML
		msgDebtLent:         "qarz berildi",
		msgDebtRepaidByUs:   "qarz qaytarildi",
		msgDebtRepaidToUs:   "qarz qaytarib olindi",
		msgDebtBorrowed:     "qarz olindi",
		msgDebtOpened:       "eski qarz yozildi",
		msgDebtChargeSuffix: "🤝 %s", // HTML

		msgConfirmNewTitle:  "🔔 <b>Tasdiqlash soʻrovi</b> · «%s»",                                     // HTML
		msgConfirmNewLead:   "<b>%s</b> sizga tegishli amal yozdi:",                                   // HTML
		msgConfirmChgTitle:  "✏️ <b>Amal oʻzgartirildi</b> · «%s»",                                    // HTML
		msgConfirmChgLead:   "<b>%s</b> sizga tegishli amalni oʻzgartirdi — qaytadan koʻrib chiqing:", // HTML
		msgConfirmCardTitle: "<b>%s</b> yozgan amal · «%s»",                                           // HTML
		msgConfirmExplain: "ℹ️ Bu — xabardorlik uchun: amal balansga allaqachon kiritilgan. " + // HTML
			"Hammasi toʻgʻri boʻlsa — tasdiqlang. Xato boʻlsa — rad eting: %s uni tuzatadi yoki oʻchiradi.",
		msgRejectedTitle: "❌ <b>Amal rad etildi</b> · «%s»",       // HTML
		msgRejectedLead:  "<b>%s</b> siz yozgan amalni rad etdi:", // HTML
		msgRejectedHint: "Amal hali ham balansda turibdi. Ilovada tekshirib, tuzating yoki oʻchiring — " +
			"tuzatsangiz, tasdiq yana soʻraladi.",
		msgLineTransfer:      "💸 Oʻtkazma: <b>%s</b>",                      // HTML
		msgLineExpense:       "🛒 Xarajat: <b>%s</b>",                       // HTML
		msgLineFrom:          "↗️ Qayerdan: %s",                            // HTML
		msgLineTo:            "↘️ Qayerga: %s",                             // HTML
		msgLineForWhom:       "👤 Kim uchun: %s",                            // HTML
		msgLinePurpose:       "🎯 Maqsad: %s",                               // HTML
		msgLineFamilyDebt:    "🤝 Oila ichidagi qarz sifatida yozilgan. %s", // HTML
		msgAccountMine:       "%s (sizniki)",                               // HTML
		msgAccountShared:     "%s (umumiy)",                                // HTML
		msgAccountOf:         "%s (%s)",                                    // HTML
		msgYou:               "siz",
		msgPurposeHousehold:  "roʻzgʻorga",
		msgPurposeAllowance:  "choʻntak puli",
		msgPurposeGift:       "sovgʻa",
		msgPurposeOther:      "boshqa",
		msgBtnAccept:         "✅ Tasdiqlash",
		msgBtnReject:         "❌ Rad etish",
		msgAccepted:          "✅ Siz tasdiqladingiz. Rahmat!",
		msgAcceptedToast:     "Tasdiqlandi",
		msgRejected:          "❌ Siz rad etdingiz. %s xabar oladi va amalni tuzatadi yoki oʻchiradi.", // HTML
		msgRejectedToast:     "Rad etildi",
		msgAlreadyConfirmed:  "✅ Bu amal allaqachon tasdiqlangan — boshqa hech narsa qilish shart emas.",
		msgAlreadyRejected:   "❌ Bu amal allaqachon rad etilgan. Muallif uni tuzatsa, tasdiq yana soʻraladi.",
		msgConfirmChanged:    "✏️ Bu amal siz koʻrganingizdan keyin oʻzgartirildi. Yangi holatini koʻrib, qaytadan tanlang:",
		msgConfirmChangedTst: "Amal oʻzgartirilgan — yangi holatini koʻring",
		msgConfirmNotNeeded:  "Bu amal oʻzgartirildi va endi sizdan tasdiq talab qilinmaydi.",
		msgConfirmDeleted:    "🗑 Bu amal oʻchirilgan — tasdiqlash shart emas.",
		msgConfirmNotYours:   "Bu amalni tasdiqlash sizdan soʻralmagan.",

		msgDueBeforeTitle:   "⏰ <b>Qarz muddati yaqinlashmoqda</b> · «%s»",              // HTML
		msgDueTodayTitle:    "⏰ <b>Bugun qarzni qaytarish kuni</b> · «%s»",              // HTML
		msgDueOverdueTitle:  "⚠️ <b>Qarz muddati oʻtdi</b> · «%s»",                      // HTML
		msgDueWhoLent:       "<b>%s</b> bizga qarzdor. Qolgan qarz: <b>%s</b>.",         // HTML
		msgDueWhoBorrowed:   "Biz <b>%s</b> oldida qarzdormiz. Qolgan qarz: <b>%s</b>.", // HTML
		msgDueDateLeft:      "Qaytarish muddati: <b>%s</b> (%d kun qoldi).",             // HTML
		msgDueDate:          "Qaytarish muddati: <b>%s</b>.",                            // HTML
		msgDueDateToday:     "Qaytarish muddati: <b>bugun, %s</b>.",                     // HTML
		msgDueDateOverdue:   "Qaytarish muddati <b>%s</b> edi — %d hafta oʻtdi.",        // HTML
		msgDueHintLent:      "Eslatib qoʻyishingiz mumkin. Qaytarilganda ilovada yozib qoʻying.",
		msgDueHintBorrowed:  "Toʻlovni rejalashtiring. Qaytarganingizda ilovada yozib qoʻying.",
		msgPlanBeforeTitle:  "📅 <b>Ertaga oylik toʻlov kuni</b> · «%s»",   // HTML
		msgPlanDayTitle:     "📅 <b>Bugun oylik toʻlov kuni</b> · «%s»",    // HTML
		msgPlanAmount:       "Oylik toʻlov: <b>%s</b> · toʻlov kuni: %s.", // HTML
		msgPlanHintLent:     "Toʻlov kelganda ilovada yozib qoʻying.",
		msgPlanHintBorrowed: "Toʻlaganingizdan keyin ilovada yozib qoʻying.",

		// 3-bosqich. Texts marked HTML: %s arguments are escaped by the caller.
		// Every question prompt starts with msgPromptMark: a reply to one is
		// recognised even after the bot forgot the question.
		msgCommandUtilities: "Kommunal xizmatlar holati",
		msgCommandPayments:  "Yaqin toʻlovlar",
		msgUnitKwh:          "kVt·soat",
		msgUnitM3:           "m³",
		msgUnitGcal:         "Gkal",
		msgTomorrow:         "ertaga",

		msgBillBeforeTitle:   "🧾 <b>Ertaga toʻlov kuni: %s</b> · «%s»",  // HTML
		msgBillDayTitle:      "🧾 <b>Bugun toʻlov kuni: %s</b> · «%s»",   // HTML
		msgLineProperty:      "🏠 %s",                                    // HTML
		msgLineProvider:      "🏢 Taʼminotchi: %s",                       // HTML
		msgLineAccountNumber: "🔢 Shaxsiy hisob raqami: <code>%s</code>", // HTML
		msgBillDate:          "📅 Toʻlov kuni: %s",
		msgLastPaid:          "💳 Oxirgi toʻlov: %s (%s)", // HTML
		msgLastPaidNone:      "💳 Oxirgi toʻlov: hali yozilmagan",
		msgExpectedCost:      "📈 Koʻrsatkichlar boʻyicha taxminan: <b>%s</b> (%s uchun)", // HTML
		msgPrepaidBalance:    "🔋 Taxminiy qoldiq: %s",                                    // HTML
		msgPrepaidDays:       "(~%d kunga yetadi)",
		msgBillHint:          "Toʻlaganingizdan keyin «💳 Toʻladim» tugmasini bosing va summani yozing — toʻlov shu xizmatga bogʻlanadi.",
		msgViewerHint:        "ℹ️ Rolingiz toʻlov va koʻrsatkichni yozishga ruxsat bermaydi — bu xabar maʼlumot uchun.",
		msgBtnBillPaid:       "💳 Toʻladim",
		msgReadingTitle:      "📟 <b>Bugun koʻrsatkich kuni: %s</b> · «%s»", // HTML
		msgLastReading:       "Oxirgi koʻrsatkich: <b>%s</b> (%s).",        // HTML
		msgNoReadingYet:      "Hali koʻrsatkich yozilmagan.",
		msgReadingHint: "Hisoblagichdagi raqamni yozish uchun pastdagi tugmani bosing. " +
			"Keyin hisoblagich rasmini yuborsangiz, koʻrsatkichga biriktiraman.",
		msgBtnReading: "📟 Koʻrsatkichni yozish",

		msgRuleBeforeTitle:  "🔁 <b>Yaqinlashayotgan toʻlov: %s</b> · «%s»", // HTML
		msgRuleDueTitle:     "🔁 <b>Bugun toʻlov kuni: %s</b> · «%s»",       // HTML
		msgRuleOverdueTitle: "⚠️ <b>Toʻlov muddati oʻtdi: %s</b> · «%s»",   // HTML
		msgIncBeforeTitle:   "🔁 <b>Yaqinlashayotgan tushum: %s</b> · «%s»", // HTML
		msgIncDueTitle:      "🔁 <b>Bugun tushum kuni: %s</b> · «%s»",       // HTML
		msgIncOverdueTitle:  "⚠️ <b>Tushum kechikmoqda: %s</b> · «%s»",     // HTML
		msgRuleAmount:       "💵 Summa: <b>%s</b>",                          // HTML
		msgRuleAmountAsk:    "💵 Summa: har safar har xil — toʻlaganingizda yozasiz.",
		msgIncAmountAsk:     "💵 Summa: har safar har xil — pul tushganda yozasiz.",
		msgRuleDate:         "📅 Muddat: <b>%s</b>",
		msgRuleDateLeft:     "📅 Muddat: <b>%s</b> (%d kun qoldi)",
		msgRuleDateToday:    "📅 Muddat: <b>bugun, %s</b>",
		msgRuleDateOverdue:  "📅 Muddat <b>%s</b> edi (%d kun oldin)",
		msgRuleHintFixed: "Toʻlaganingizdan keyin «✅ Toʻladim»ni bosing — toʻlov shu summada oʻzi yoziladi. " +
			"Bu safar toʻlanmasa — «⏭ Oʻtkazib yuborish».",
		msgRuleHintAsk: "Toʻlaganingizdan keyin «✅ Toʻladim»ni bosing va summani yozing. " +
			"Bu safar toʻlanmasa — «⏭ Oʻtkazib yuborish».",
		msgIncHintFixed: "Pul tushgach «✅ Oldim»ni bosing — tushum shu summada oʻzi yoziladi. " +
			"Bu safar tushmasa — «⏭ Oʻtkazib yuborish».",
		msgIncHintAsk: "Pul tushgach «✅ Oldim»ni bosing va summani yozing. " +
			"Bu safar tushmasa — «⏭ Oʻtkazib yuborish».",
		msgBtnPaid:         "✅ Toʻladim",
		msgBtnReceived:     "✅ Oldim",
		msgBtnSkip:         "⏭ Oʻtkazib yuborish",
		msgRuleRecorded:    "✅ <b>%s</b>: toʻlov yozildi",                                                                          // HTML
		msgIncRecorded:     "✅ <b>%s</b>: tushum yozildi",                                                                          // HTML
		msgRuleAlready:     "ℹ️ <b>%s</b>: %s muddati uchun toʻlov allaqachon yozilgan (%s). Qayta yozilmadi.",                     // HTML
		msgIncAlready:      "ℹ️ <b>%s</b>: %s muddati uchun tushum allaqachon yozilgan (%s). Qayta yozilmadi.",                     // HTML
		msgRulePrompt:      "💬 <b>%s</b> — %s muddati uchun qancha toʻladingiz?",                                                   // HTML
		msgIncPrompt:       "💬 <b>%s</b> — %s muddati uchun qancha pul tushdi?",                                                    // HTML
		msgRulePromptWarn:  "⚠️ Keyingi xabaringizdagi summa <b>%s</b> toʻlovi sifatida yoziladi — alohida xarajat sifatida emas.", // HTML
		msgIncPromptWarn:   "⚠️ Keyingi xabaringizdagi summa <b>%s</b> tushumi sifatida yoziladi — alohida yozuv sifatida emas.",   // HTML
		msgRuleAnswered:    "↩️ Xabaringiz savolga javob sifatida qabul qilindi: bu — <b>%s</b> toʻlovi, alohida xarajat emas.",    // HTML
		msgIncAnswered:     "↩️ Xabaringiz savolga javob sifatida qabul qilindi: bu — <b>%s</b> tushumi.",                          // HTML
		msgRuleArchived:    "<b>%s</b> qoidasi arxivlangan — hech narsa yozilmadi.",                                                // HTML
		msgRulePaused:      "<b>%s</b> qoidasi toʻxtatilgan — hech narsa yozilmadi. Ilovada qayta yoqish mumkin.",                  // HTML
		msgRuleMoved:       "ℹ️ <b>%s</b>: %s muddati oʻtkazib yuborilgan yoki qoida oʻzgartirilgan — hech narsa yozilmadi.",       // HTML
		msgNextDue:         "⏭ Keyingi muddat: <b>%s</b>",
		msgRuleDuePaid:     "📅 Muddat: %s",
		msgRuleSkipped:     "⏭ <b>%s</b>: %s muddati oʻtkazib yuborildi, hech narsa yozilmadi.", // HTML
		msgRuleClosedToast: "Bu muddat allaqachon yopilgan",
		msgRecordedToast:   "Yozildi",
		msgSkippedToast:    "Oʻtkazib yuborildi",

		msgAnomalyTitle: "📈 <b>Isteʼmol oshdi: %s</b> · «%s»", // HTML
		msgAnomalyLead: "%sgacha boʻlgan %d kunda kuniga oʻrtacha <b>%s</b> sarflandi — " + // HTML
			"oldingi davrdagidan (%s) <b>%d%%</b> koʻp.",
		msgAnomalyTotal:      "Jami sarf: %s.",                                               // HTML
		msgAnomalyCost:       "💸 Tarif boʻyicha taxminan <b>%s</b> ortiqcha toʻlov chiqadi.", // HTML
		msgAnomalyBy:         "✍️ Koʻrsatkichni yozgan: %s",                                  // HTML
		msgAnomalyHint:       "Hisoblagich va uskunalarni tekshirib koʻring. Koʻrsatkich xato yozilgan boʻlsa, ilovada tuzating.",
		msgPhotoCaptionTitle: "📷 <b>%s</b> · %s", // HTML
		msgPhotoCaptionValue: "📅 %s: <b>%s</b>",  // HTML

		msgItemGone:             "Bu xizmat yoki qoida topilmadi: u arxivlangan, oʻchirilgan yoki sizga koʻrinmaydi.",
		msgBtnCancelAsk:         "✖️ Bekor qilish",
		msgDialogsFull:          "Hozir ochiq savollar juda koʻp. Birozdan keyin qayta urinib koʻring yoki ilovada yozing.",
		msgBillAlreadyPaid:      "✅ <b>%s</b>: %s oyi uchun toʻlov allaqachon yozilgan — %s (%s). Yana toʻlov boʻlsa, ilovada yozing.", // HTML
		msgBillAlreadyPaidToast: "Bu oy uchun toʻlov yozilgan",
		msgBillPaidBy: "✅ <b>%s</b>: %s oyi uchun toʻlovni %s allaqachon yozgan — %s (%s). " + // HTML
			"Sizning javobingiz yozilmadi, ikki marta hisoblanmaydi.\n\n" +
			"Bu qoʻshimcha toʻlov boʻlsa, ilovada shu xizmatga bogʻlab kiriting yoki summani izoh bilan yozing, " +
			"masalan: <i>50 000 qoʻshimcha toʻlov</i>.",
		msgReadingSavedNumber: "📟 <b>%s</b>: koʻrsatkich allaqachon saqlangan (%s). Bu raqam qayta yozilmadi " + // HTML
			"va xarajat sifatida ham yozilmadi.\n\n" +
			"Xarajat boʻlsa — nima uchunligini ham yozing, masalan: <i>150 ming bozor</i>. " +
			"Koʻrsatkichni tuzatish kerak boʻlsa — ilovada oʻzgartiring.",
		msgBillPrompt: "💬 <b>%s</b> (%s) uchun qancha toʻladingiz?", // HTML
		msgAmountExample: "Summani yozing, masalan: <i>285 000</i> yoki <i>1,2 mln</i>. " + // HTML
			"Kartadan toʻlagan boʻlsangiz, «karta» deb qoʻshing.",
		msgBillPromptWarn: "⚠️ Keyingi xabaringizdagi summa <b>%s</b> toʻlovi sifatida yoziladi va shu xizmatga bogʻlanadi — " + // HTML
			"alohida xarajat sifatida emas.",
		msgCancelHint:        "Bekor qilish uchun pastdagi tugmani bosing yoki istalgan buyruqni yuboring.",
		msgAskToast:          "Javobingizni kutyapman",
		msgAnswerCurrency:    "Bu toʻlov %s hisobida yuritiladi — summani shu valyutada yozing. Hech narsa yozilmadi.",
		msgBillRecorded:      "✅ <b>%s</b> toʻlovi yozildi",                                                 // HTML
		msgAnsweredBill:      "↩️ Xabaringiz savolga javob sifatida qabul qilindi: bu — <b>%s</b> toʻlovi.", // HTML
		msgLinkedService:     "🔗 Xizmat: %s (%s)",                                                           // HTML
		msgNoMeter:           "Bu xizmatda hisoblagich yoʻq.",
		msgReadingToday:      "ℹ️ <b>%s</b>: bugungi koʻrsatkich allaqachon yozilgan — %s. Tuzatish kerak boʻlsa, ilovada oʻzgartiring.", // HTML
		msgReadingTodayToast: "Bugungi koʻrsatkich yozilgan",
		msgReadingPrompt:     "💬 <b>%s</b> (%s) — hisoblagich koʻrsatkichini yozing", // HTML
		msgReadingExample:    "Hisoblagichdagi raqamni yozing, masalan: <i>12 580</i> yoki <i>12 580,5</i>.",
		msgReadingPromptWarn: "⚠️ Keyingi xabaringizdagi raqam <b>koʻrsatkich</b> sifatida yoziladi — xarajat sifatida emas.",
		msgResetPrompt: "💬 ⚠️ <b>%s</b> oldingi koʻrsatkichdan (<b>%s</b>, %s) kichik. Hozircha hech narsa yozilmadi.\n\n" + // HTML
			"Hisoblagich almashtirildimi? Unda bu raqamni yangi hisoblagichning koʻrsatkichi sifatida yozaman.\n" +
			"Raqamni xato yozgan boʻlsangiz, «Qayta yozaman»ni bosing yoki toʻgʻrisini yuboring.",
		msgBtnResetYes:       "✅ Ha, yangi hisoblagich",
		msgBtnResetNo:        "✏️ Qayta yozaman",
		msgAskClosed:         "Bu savol allaqachon yopilgan — hech narsa oʻzgarmadi.",
		msgReadingTodayShort: "ℹ️ <b>%s</b>: bugungi koʻrsatkich allaqachon yozilgan. Tuzatish kerak boʻlsa, ilovada oʻzgartiring.", // HTML
		msgReadingRefused:    "Bu koʻrsatkichni yozib boʻlmadi: u boshqa koʻrsatkichlarga mos kelmaydi. Ilovada tekshiring.",
		msgReadingValue:      "📟 <b>%s</b> (%s)", // HTML
		msgReadingNewMeter:   "— yangi hisoblagich",
		msgReadingRecorded:   "✅ Koʻrsatkich yozildi: <b>%s</b> · %s", // HTML
		msgAnsweredReading:   "↩️ Xabaringiz savolga javob sifatida qabul qilindi: bu — hisoblagich koʻrsatkichi, xarajat emas.",
		msgFirstReading:      "Bu birinchi koʻrsatkich: sarf keyingi koʻrsatkichdan keyin hisoblanadi.",
		msgReadingPrev:       "Oldingi: %s (%s)",                // HTML
		msgReadingUsed:       "Sarf: <b>%s</b>, %d kunda",       // HTML
		msgReadingDaily:      "Kuniga oʻrtacha: %s",             // HTML
		msgReadingCost:       "💰 Kutilayotgan summa: <b>%s</b>", // HTML
		msgTierLine:          "  • %s × %s = %s",                // HTML
		msgNoTariff:          "Tarif kiritilmagan — ilovada narxni qoʻshsangiz, summani hisoblab beraman.",
		msgReadingAnomaly:    "⚠️ Kunlik sarf oldingi davrdan %d%% koʻp.",
		msgPhotoInvite:       "📷 Hisoblagich rasmini hozir yuborsangiz, shu koʻrsatkichga biriktiraman.",
		msgStillOpen:         "Savol hali ochiq: javobni yozing yoki bekor qiling.",
		msgAnswerBadAmount:   "Summani tushunmadim, hech narsa yozilmadi. Faqat summani yozing, masalan: <i>285 000</i>.", // HTML
		msgAnswerExtraWords: "Javobda summadan boshqa soʻzlar bor («%s»), shuning uchun hech narsa yozilmadi. " + // HTML
			"Faqat summani yozing, masalan: <i>285 000</i>.",
		msgAnswerBadReading: "Koʻrsatkichni tushunmadim, hech narsa yozilmadi. " + // HTML
			"Faqat raqamni yozing, masalan: <i>12 580</i> yoki <i>12 580,5</i>.",
		msgAskCancelled:      "✖️ Savol bekor qilindi, hech narsa yozilmadi.",
		msgAskCancelledByCmd: "✖️ Ochiq savol bekor qilindi, hech narsa yozilmadi.",
		msgAskExpired: "⌛ Bu xabarni javob sifatida qabul qila olmayman: savolning vaqti oʻtgan yoki bot qayta ishga tushgan. " + // HTML
			"Hech narsa yozilmadi.\n\n" +
			"Toʻlov yoki koʻrsatkich boʻlsa — tugmani qayta bosing (/tolovlar yoki /kommunal). " +
			"Xarajat boʻlsa — nima uchunligini ham yozing, masalan: <i>150 ming bozor</i>.",
		msgPromptMark:        "💬",
		msgNothingToCancel:   "Ochiq savol yoʻq.",
		msgPhotoBeforeValue:  "Avval koʻrsatkich raqamini yozing — rasmni undan keyin yuborsangiz, koʻrsatkichga biriktiraman.",
		msgPhotoDuringAmount: "Hozir summani kutyapman, rasm biriktirilmadi. Summani yozing yoki savolni bekor qiling.",
		msgPhotoUnknown: "📷 Rasmni nimaga biriktirishni bilmayman. Avval koʻrsatkichni yozing " +
			"(eslatmadagi tugma yoki /kommunal), keyin rasmni yuboring.",
		msgPhotoAttached: "📷 Rasm <b>%s</b> koʻrsatkichiga biriktirildi (%s, %s).", // HTML
		msgLinkedTo:      "🔗 <b>%s</b> toʻlovi sifatida bogʻlandi",                 // HTML

		msgUtilitiesTitle: "🏠 <b>Kommunal</b> · «%s» · %s", // HTML
		msgUtilitiesEmpty: "Hali kommunal xizmat qoʻshilmagan. Ilovada obyekt va xizmatlarni qoʻshing — " +
			"toʻlov va koʻrsatkich kunlarida eslatib turaman.",
		msgPropertyHead:   "<b>%s</b>", // HTML
		msgMoreServices:   "… va yana %d ta xizmat",
		msgSvcHead:        "%s <b>%s</b> — %s", // HTML
		msgSvcDetail:      "└ %s",              // HTML
		msgSvcPaid:        "toʻlangan: %s",     // HTML
		msgSvcOverdue:     "toʻlanmagan, toʻlov kuni %s edi",
		msgSvcDueToday:    "bugun toʻlov kuni",
		msgSvcDueTomorrow: "ertaga toʻlov kuni",
		msgSvcDueOn:       "toʻlov kuni %s",
		msgSvcNotPaid:     "bu oy toʻlov yozilmagan",
		msgSvcReading:     "📟 %s (%s)", // HTML
		msgSvcNoReading:   "📟 koʻrsatkich yoʻq",
		msgSvcReadingDue:  "⏰ koʻrsatkich kutilmoqda (%s)",
		msgSvcExpected:    "💰 ~%s", // HTML
		msgSvcPrepaid:     "🔋 %s",  // HTML
		msgSvcAnomaly:     "📈 sarf +%d%%",
		msgBtnReadingOf:   "📟 %s",
		msgBtnPayOf:       "💳 %s",

		msgPaymentsTitle:     "📋 <b>Toʻlovlar</b> · «%s» · %s – %s", // HTML
		msgPaymentsEmpty:     "Keyingi ikki haftada kutilayotgan toʻlov yoʻq. Takrorlanuvchi toʻlovlar va kommunal xizmatlarni ilovada qoʻshish mumkin.",
		msgPaymentsOverdue:   "⚠️ <b>Muddati oʻtgan</b>",  // HTML
		msgPaymentsUpcoming:  "📅 <b>Yaqin ikki hafta</b>", // HTML
		msgDueLine:           "• %s · %s — %s",            // HTML
		msgDueServiceName:    "<b>%s</b> (%s)",            // HTML
		msgDueAmountUnknown:  "summani toʻlaganda yozasiz",
		msgDueAmountExpected: "~%s", // HTML
		msgDueAmountVaries:   "summa har safar har xil",
		msgDueIncomeVaries:   "➕ tushum, summa har xil",
		msgDueIncome:         "➕ tushum %s", // HTML
		msgBtnListPay:        "%s: %s",
		msgBtnListSkip:       "⏭",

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

const defaultLocale = i18n.Default

func init() { mergeCatalog(nil, ruMessages) }

// mergeCatalog adds an area's texts to catalog: its uz source and its ru
// translation. A key may be defined only once.
func mergeCatalog(uz, ru map[string]string) {
	for locale, msgs := range map[string]map[string]string{i18n.UZ: uz, i18n.RU: ru} {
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

// T returns the text for key in locale, formatted with args: the locale's
// own text, for uz-Cyrl the transliterated uz text, else the uz text. Plural
// markers ({{n:one|few|many}}, Russian) are resolved against args first.
func T(locale, key string, args ...any) string {
	s, _ := i18n.Lookup(catalog, locale, key)
	s = i18n.Plurals(s, args)
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}
