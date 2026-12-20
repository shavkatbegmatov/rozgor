package bot

// 4-bosqich message keys: budgets, goals, digests and reports, exports and
// the linked group. The texts are in planningCatalog below and merged into
// catalog (the one catalogue the orthography test checks).
const (
	msgCommandBudget = "command_budget"
	msgCommandGoals  = "command_goals"
	msgCommandBackup = "command_backup"
	msgCommandReport = "command_report"
	msgCommandLink   = "command_link"
	msgCommandUnlink = "command_unlink"

	msgDetail           = "detail"
	msgBudgetGeneral    = "budget_general"
	msgBudgetUnknownCat = "budget_unknown_category"
	msgBudgetsTitle     = "budgets_title"
	msgBudgetsEmpty     = "budgets_empty"
	msgBudgetLine       = "budget_line"
	msgBudgetLeft       = "budget_left"
	msgBudgetUsedUp     = "budget_used_up"
	msgBudgetOver       = "budget_over"
	msgBudgetSafe       = "budget_safe"
	msgMoreBudgets      = "more_budgets"

	msgGoalsTitle        = "goals_title"
	msgGoalsEmpty        = "goals_empty"
	msgGoalLine          = "goal_line"
	msgGoalAchieved      = "goal_achieved"
	msgGoalNeed          = "goal_need"
	msgGoalAchievedShort = "goal_achieved_short"
	msgGoalNeedShort     = "goal_need_short"
	msgMoreGoals         = "more_goals"

	msgForbiddenBackup      = "forbidden_backup"
	msgExportLimited        = "export_limited"
	msgBackupCaption        = "backup_caption"
	msgBackupMonthlyCaption = "backup_monthly_caption"
	msgBackupQueued         = "backup_queued"
	msgBackupPending        = "backup_pending"
	msgCSVCaption           = "csv_caption"

	msgAfterSafe          = "after_safe"
	msgAfterGeneralOver   = "after_general_over"
	msgAfterGeneralUsedUp = "after_general_used_up"
	msgAfterCatAlert      = "after_cat_alert"
	msgAfterCatUsedUp     = "after_cat_used_up"
	msgAfterCatOver       = "after_cat_over"

	msgAlertTitle   = "alert_title"
	msgLimitTitle   = "limit_title"
	msgAlertSpent   = "alert_spent"
	msgAlertLeft    = "alert_left"
	msgAlertExact   = "alert_exact"
	msgAlertOver    = "alert_over"
	msgAlertDays    = "alert_days"
	msgAlertLastDay = "alert_last_day"
	msgAlertDaily   = "alert_daily"

	msgWeekTitle     = "week_title"
	msgVsWeekUp      = "vs_week_up"
	msgVsWeekDown    = "vs_week_down"
	msgVsWeekSame    = "vs_week_same"
	msgVsWeekNew     = "vs_week_new"
	msgDigestBudgets = "digest_budgets"

	msgReportTitle      = "report_title"
	msgApproxLine       = "approx_line"
	msgApproxExpense    = "approx_expense"
	msgApproxIncome     = "approx_income"
	msgApproxNote       = "approx_note"
	msgMembersTitle     = "members_title"
	msgMemberLine       = "member_line"
	msgMoreMembers      = "more_members"
	msgReportBudgets    = "report_budgets"
	msgReportBudgetKept = "report_budget_kept"
	msgReportBudgetOver = "report_budget_over"
	msgGoalsSection     = "goals_section"
	msgReportGoalLine   = "report_goal_line"
	msgReportDebts      = "report_debts"
	msgDebtsOwedPart    = "debts_owed_part"
	msgDebtsOwePart     = "debts_owe_part"
	msgReportNetWorth   = "report_net_worth"
	msgNetWorthPart     = "net_worth_part"
	msgUnusualTitle     = "unusual_title"
	msgUnusualLine      = "unusual_line"
	msgMoreUnusual      = "more_unusual"

	msgGroupWelcome          = "group_welcome"
	msgGroupHelp             = "group_help"
	msgGroupUnknownUser      = "group_unknown_user"
	msgGroupNotOwner         = "group_not_owner"
	msgGroupChoose           = "group_choose"
	msgGroupLinked           = "group_linked"
	msgGroupLinkToast        = "group_link_toast"
	msgGroupAlreadyLinked    = "group_already_linked"
	msgGroupLinkedOther      = "group_linked_other"
	msgGroupHouseholdHasChat = "group_household_has_chat"
	msgGroupLinkedElsewhere  = "group_linked_elsewhere"
	msgGroupUnlinked         = "group_unlinked"
	msgGroupUnlinkNotOwner   = "group_unlink_not_owner"
	msgGroupNotLinkedYours   = "group_not_linked_yours"
)

// planningCatalog: texts marked HTML are sent with Telegram's HTML parse
// mode; their %s arguments are escaped by the caller.
var planningCatalog = map[string]map[string]string{
	"uz": {
		msgCommandBudget: "Shu oy byudjeti",
		msgCommandGoals:  "Jamgʻarma maqsadlari",
		msgCommandBackup: "Xonadon nusxasi (fayl)",
		msgCommandReport: "Shu oy hisoboti",
		msgCommandLink:   "Guruhni xonadonga ulash",
		msgCommandUnlink: "Guruhni xonadondan uzish",

		msgDetail:           "└ %s",
		msgBudgetGeneral:    "Umumiy limit",
		msgBudgetUnknownCat: "Toifa",
		msgBudgetsTitle:     "💰 <b>Byudjet: %s</b> · «%s»", // HTML
		msgBudgetsEmpty: "Hali byudjet yoʻq. Ilovada oylik limit qoʻying — umumiy yoki toifa boʻyicha. " +
			"Sarf belgilangan foizga yetganda ogohlantiraman.",
		msgBudgetLine:   "%s %s: %s (%d%%)", // HTML
		msgBudgetLeft:   "qoldi %s",         // HTML
		msgBudgetUsedUp: "limit toʻliq ishlatildi",
		msgBudgetOver:   "<b>%s</b> oshdi",                      // HTML
		msgBudgetSafe:   "bugun yana <b>%s</b> sarflash mumkin", // HTML
		msgMoreBudgets:  "… va yana %d ta byudjet",

		msgGoalsTitle:        "🎯 <b>Maqsadlar</b> · «%s»", // HTML
		msgGoalsEmpty:        "Hali maqsad yoʻq. Ilovada jamgʻarma maqsadini qoʻying — taraqqiyotini shu yerda koʻrsataman.",
		msgGoalLine:          "• <b>%s</b>: %s (%d%%)", // HTML
		msgGoalAchieved:      "✅ maqsadga yetildi",
		msgGoalNeed:          "oyiga <b>%s</b> kerak · muddat %s", // HTML
		msgGoalAchievedShort: "✅ yetildi",
		msgGoalNeedShort:     "oyiga %s kerak (muddat %s)", // HTML
		msgMoreGoals:         "… va yana %d ta maqsad",

		msgForbiddenBackup: "«%s» xonadonida rolingiz — %s. Xonadon nusxasini faqat boshliq oladi.", // HTML
		msgExportLimited:   "Nusxa yaqinda yuborilgan. Bir necha daqiqadan keyin qayta soʻrang.",
		msgBackupCaption: "🗄 <b>«%s» xonadonining nusxasi</b> · %s\n\n" + // HTML
			"Faylda xonadonning barcha moliyaviy maʼlumotlari bor: hisoblar, amallar, qarzlar. " +
			"Uni xavfsiz joyda saqlang va begonalarga yubormang.",
		msgBackupMonthlyCaption: "🗄 <b>«%s» xonadonining oylik nusxasi</b> · %s\n\n" + // HTML
			"Faylda xonadonning barcha moliyaviy maʼlumotlari bor: hisoblar, amallar, qarzlar. " +
			"Uni xavfsiz joyda saqlang va begonalarga yubormang.",
		msgBackupQueued:  "🗄 Nusxa tayyorlanmoqda — bir-ikki daqiqada shu yerga fayl boʻlib keladi.",
		msgBackupPending: "🗄 Nusxa allaqachon tayyorlanmoqda — fayl tez orada keladi.",
		msgCSVCaption: "📄 <b>«%s» · amallar</b>\n%s – %s\n\n" + // HTML
			"Excel yoki Google Sheets bilan ochiladi. Faylda xonadonning moliyaviy maʼlumotlari bor — begonalarga yubormang.",

		msgAfterSafe:          "💡 Bugun yana <b>%s</b> sarflash mumkin (umumiy limit)", // HTML
		msgAfterGeneralOver:   "🛑 Oylik umumiy limit <b>%s</b> oshdi",                  // HTML
		msgAfterGeneralUsedUp: "🛑 Oylik umumiy limit toʻliq ishlatildi",
		msgAfterCatAlert:      "⚠️ «%s» byudjetining %d%% ishlatildi — qoldi %s", // HTML
		msgAfterCatUsedUp:     "🛑 «%s» byudjeti toʻliq ishlatildi",               // HTML
		msgAfterCatOver:       "🛑 «%s» byudjeti <b>%s</b> oshdi",                 // HTML

		msgAlertTitle:   "⚠️ <b>Byudjetning %d%% ishlatildi: %s</b> · «%s»", // HTML
		msgLimitTitle:   "🛑 <b>Byudjet limiti tugadi: %s</b> · «%s»",        // HTML
		msgAlertSpent:   "Sarflandi: <b>%s</b> / %s (%d%%)",                 // HTML
		msgAlertLeft:    "Qoldi: <b>%s</b>",                                 // HTML
		msgAlertExact:   "Limit toʻliq ishlatildi.",
		msgAlertOver:    "Limitdan <b>%s</b> oshdi.", // HTML
		msgAlertDays:    "📅 Oy tugashiga %d kun qoldi (bugun bilan).",
		msgAlertLastDay: "📅 Bugun oyning oxirgi kuni.",
		msgAlertDaily:   "💡 Kuniga oʻrtacha <b>%s</b> sarflash mumkin.", // HTML

		msgWeekTitle:     "🗓 <b>Haftalik xulosa: %s</b> · «%s»",                    // HTML
		msgVsWeekUp:      "📈 Xarajat oʻtgan haftadan %d%% koʻp (oʻtgan hafta: %s)", // HTML
		msgVsWeekDown:    "📉 Xarajat oʻtgan haftadan %d%% kam (oʻtgan hafta: %s)",  // HTML
		msgVsWeekSame:    "➖ Xarajat oʻtgan haftadagidek (%s)",                     // HTML
		msgVsWeekNew:     "📈 Oʻtgan hafta xarajat yoʻq edi (%s)",
		msgDigestBudgets: "<b>Byudjetlar · %s</b>", // HTML

		msgReportTitle:      "📊 <b>Oylik hisobot: %s</b> · «%s»",                                                 // HTML
		msgApproxLine:       "≈ Soʻmda: %s",                                                                      // HTML
		msgApproxExpense:    "xarajat <b>~%s</b>",                                                                // HTML
		msgApproxIncome:     "daromad <b>~%s</b>",                                                                // HTML
		msgApproxNote:       "<i>Markaziy bank kursi, %s; taxminiy hisob — summalar oʻz valyutasida qoladi.</i>", // HTML
		msgMembersTitle:     "<b>Kim qancha sarfladi</b>",                                                        // HTML
		msgMemberLine:       "• %s: %s",                                                                          // HTML
		msgMoreMembers:      "… va yana %d kishi",
		msgReportBudgets:    "<b>Byudjetlar</b> — %d tadan %d tasida limit saqlandi", // HTML
		msgReportBudgetKept: "✅ %s: %s (%d%%)",                                       // HTML
		msgReportBudgetOver: "🛑 %s: %s — %s oshdi",                                   // HTML
		msgGoalsSection:     "<b>Maqsadlar</b>",                                      // HTML
		msgReportGoalLine:   "🎯 %s: %s (%d%%)",                                       // HTML
		msgReportDebts:      "🤝 <b>Ochiq qarzlar:</b> %s",                            // HTML
		msgDebtsOwedPart:    "bizga qarzdor %s",                                      // HTML
		msgDebtsOwePart:     "biz qarzdormiz %s",                                     // HTML
		msgReportNetWorth:   "💼 <b>Oila boyligi:</b> %s",                             // HTML
		msgNetWorthPart:     "%s (oyda %s)",                                          // HTML
		msgUnusualTitle:     "<b>Odatdagidan koʻp</b>",                               // HTML
		msgUnusualLine:      "%d. %s — %s, odatda %s (+%d%%)",                        // HTML
		msgMoreUnusual:      "… va yana %d ta toifa",

		msgGroupWelcome: "Assalomu alaykum! Men Roʻzgʻor botiman.\n\n" + // HTML
			"Bu guruhni oilangiz xonadoniga ulash uchun xonadon boshligʻi shu yerda /ulash buyrugʻini yozsin. " +
			"Shundan keyin bu yerga haftalik xulosa (yakshanba kechqurun), oylik hisobot (har oyning 1-kuni) " +
			"va byudjet ogohlantirishlari keladi.\n\n" +
			"Xarajatlar guruhda emas, men bilan shaxsiy chatda yoziladi.",
		msgGroupHelp: "<b>Roʻzgʻor guruhda</b>\n\n" + // HTML
			"/hisobot — shu oy xarajat va daromadi\n" +
			"/xarid — xarid roʻyxati (/xarid non, sut — qoʻshish)\n" +
			"/yil — yil yakuni (/yil 2025 — oʻsha yil)\n" +
			"/byudjet — shu oy byudjetlari\n" +
			"/ulash — guruhni xonadonga ulash (boshliq)\n" +
			"/uzish — guruhni xonadondan uzish (boshliq)\n\n" +
			"Guruhda faqat xonadon boʻyicha umumiy raqamlar koʻrinadi, hisobotlarni faqat xonadon aʼzolari oladi. " +
			"Xarajat va daromadni men bilan shaxsiy chatda yozing.",
		msgGroupUnknownUser: "Sizni hali tanimayman. Avval men bilan shaxsiy chatda Roʻzgʻorni oching va xonadon yarating, " +
			"keyin shu yerda /ulash yozing.",
		msgGroupNotOwner: "Guruhni faqat xonadon boshligʻi ulay oladi — siz hech bir xonadonda boshliq emassiz.",
		msgGroupChoose:   "Bu guruhni qaysi xonadonga ulay?",
		msgGroupLinked: "✅ Guruh «%s» xonadoniga ulandi.\n\n" + // HTML
			"Endi bu yerga keladi:\n" +
			"• haftalik xulosa — yakshanba kechqurun;\n" +
			"• oylik hisobot — har oyning 1-kuni;\n" +
			"• yil yakuni — 1-yanvarda;\n" +
			"• byudjet ogohlantirishlari.\n\n" +
			"Xonadon aʼzolari bu yerda /hisobot, /yil va /byudjet buyruqlarini ishlata oladi. " +
			"Nimalar kelishini ilovadagi xonadon sozlamalarida oʻzgartirasiz; guruhni uzish — /uzish.",
		msgGroupLinkToast:     "Guruh ulandi",
		msgGroupAlreadyLinked: "Bu guruh allaqachon «%s» xonadoniga ulangan.",                                        // HTML
		msgGroupLinkedOther:   "Bu guruh «%s» xonadoniga ulangan. Uni faqat shu xonadon boshligʻi oʻzgartira oladi.", // HTML
		msgGroupHouseholdHasChat: "«%s» xonadoniga boshqa guruh ulangan. Avval oʻsha guruhda /uzish yozing " + // HTML
			"yoki ilovada guruhni uzing, keyin shu yerda yana /ulash yozing.",
		msgGroupLinkedElsewhere: "Bu guruh boshqa xonadonga ulangan. Avval oʻsha xonadon boshligʻi uni uzishi kerak.",
		msgGroupUnlinked:        "Guruh «%s» xonadonidan uzildi. Hisobotlar endi bu yerga kelmaydi.", // HTML
		msgGroupUnlinkNotOwner:  "Guruhni faqat «%s» xonadoni boshligʻi uza oladi.",                  // HTML
		msgGroupNotLinkedYours:  "Bu guruh siz aʼzo boʻlgan xonadonga ulanmagan.",
	},
}

func init() { mergeCatalog(planningCatalog[defaultLocale], ruPlanningMessages) }
