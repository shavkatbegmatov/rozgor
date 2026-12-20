package bot

// ruPlanningMessages holds the Russian texts of the keys in planning_messages.go (see catalog_ru_test.go).
var ruPlanningMessages = map[string]string{
	msgCommandBudget: "Бюджет на этот месяц",
	msgCommandGoals:  "Цели накоплений",
	msgCommandBackup: "Копия данных семьи (файл)",
	msgCommandReport: "Отчёт за этот месяц",
	msgCommandLink:   "Подключить группу к семье",
	msgCommandUnlink: "Отключить группу от семьи",

	msgDetail:           "└ %s",
	msgBudgetGeneral:    "Общий лимит",
	msgBudgetUnknownCat: "Категория",
	msgBudgetsTitle:     "💰 <b>Бюджет: %s</b> · «%s»", // HTML
	msgBudgetsEmpty: "Бюджетов пока нет. Задайте месячный лимит в приложении — общий или по категории. " +
		"Когда расходы дойдут до заданного процента, я предупрежу.",
	msgBudgetLine:   "%s %s: %s (%d%%)", // HTML
	msgBudgetLeft:   "осталось %s",      // HTML
	msgBudgetUsedUp: "лимит исчерпан",
	msgBudgetOver:   "превышен на <b>%s</b>",                 // HTML
	msgBudgetSafe:   "сегодня можно потратить ещё <b>%s</b>", // HTML
	msgMoreBudgets:  "… и ещё %d {{1:бюджет|бюджета|бюджетов}}",

	msgGoalsTitle:        "🎯 <b>Цели</b> · «%s»", // HTML
	msgGoalsEmpty:        "Целей пока нет. Задайте цель накоплений в приложении — её прогресс я буду показывать здесь.",
	msgGoalLine:          "• <b>%s</b>: %s (%d%%)", // HTML
	msgGoalAchieved:      "✅ цель достигнута",
	msgGoalNeed:          "нужно <b>%s</b> в месяц · срок — %s", // HTML
	msgGoalAchievedShort: "✅ достигнута",
	msgGoalNeedShort:     "нужно %s в месяц (срок — %s)", // HTML
	msgMoreGoals:         "… и ещё %d {{1:цель|цели|целей}}",

	msgForbiddenBackup: "Ваша роль в семье «%s» — %s. Копию данных семьи получает только глава.", // HTML
	msgExportLimited:   "Копия недавно уже отправлялась. Повторите запрос через несколько минут.",
	msgBackupCaption: "🗄 <b>Копия данных семьи «%s»</b> · %s\n\n" + // HTML
		"В файле все финансовые данные семьи: счета, операции, долги. " +
		"Храните его в надёжном месте и не пересылайте посторонним.",
	msgBackupMonthlyCaption: "🗄 <b>Ежемесячная копия данных семьи «%s»</b> · %s\n\n" + // HTML
		"В файле все финансовые данные семьи: счета, операции, долги. " +
		"Храните его в надёжном месте и не пересылайте посторонним.",
	msgBackupQueued:  "🗄 Готовлю копию — через минуту-другую она придёт сюда файлом.",
	msgBackupPending: "🗄 Копия уже готовится — файл скоро придёт.",
	msgCSVCaption: "📄 <b>«%s» · операции</b>\n%s – %s\n\n" + // HTML
		"Открывается в Excel или Google Sheets. В файле финансовые данные семьи — не пересылайте его посторонним.",

	msgAfterSafe:          "💡 Сегодня можно потратить ещё <b>%s</b> (общий лимит)", // HTML
	msgAfterGeneralOver:   "🛑 Общий месячный лимит превышен на <b>%s</b>",          // HTML
	msgAfterGeneralUsedUp: "🛑 Общий месячный лимит исчерпан",
	msgAfterCatAlert:      "⚠️ Бюджет «%s» использован на %d%% — осталось %s", // HTML
	msgAfterCatUsedUp:     "🛑 Бюджет «%s» исчерпан",                           // HTML
	msgAfterCatOver:       "🛑 Бюджет «%s» превышен на <b>%s</b>",              // HTML

	msgAlertTitle:   "⚠️ <b>Использовано %d%% бюджета: %s</b> · «%s»", // HTML
	msgLimitTitle:   "🛑 <b>Лимит бюджета исчерпан: %s</b> · «%s»",     // HTML
	msgAlertSpent:   "Потрачено: <b>%s</b> / %s (%d%%)",               // HTML
	msgAlertLeft:    "Осталось: <b>%s</b>",                            // HTML
	msgAlertExact:   "Лимит использован полностью.",
	msgAlertOver:    "Лимит превышен на <b>%s</b>.", // HTML
	msgAlertDays:    "📅 До конца месяца {{1:остался|осталось|осталось}} %d {{1:день|дня|дней}} (включая сегодня).",
	msgAlertLastDay: "📅 Сегодня последний день месяца.",
	msgAlertDaily:   "💡 В среднем можно тратить <b>%s</b> в день.", // HTML

	msgWeekTitle:     "🗓 <b>Итоги недели: %s</b> · «%s»",                            // HTML
	msgVsWeekUp:      "📈 Расходы на %d%% больше, чем на прошлой неделе (тогда: %s)", // HTML
	msgVsWeekDown:    "📉 Расходы на %d%% меньше, чем на прошлой неделе (тогда: %s)", // HTML
	msgVsWeekSame:    "➖ Расходы такие же, как на прошлой неделе (%s)",              // HTML
	msgVsWeekNew:     "📈 На прошлой неделе расходов не было (%s)",
	msgDigestBudgets: "<b>Бюджеты · %s</b>", // HTML

	msgReportTitle:      "📊 <b>Отчёт за месяц: %s</b> · «%s»",                                                            // HTML
	msgApproxLine:       "≈ В сумах: %s",                                                                                 // HTML
	msgApproxExpense:    "расход <b>~%s</b>",                                                                             // HTML
	msgApproxIncome:     "доход <b>~%s</b>",                                                                              // HTML
	msgApproxNote:       "<i>Курс Центрального банка на %s; расчёт приблизительный — суммы остаются в своей валюте.</i>", // HTML
	msgMembersTitle:     "<b>Кто сколько потратил</b>",                                                                   // HTML
	msgMemberLine:       "• %s: %s",                                                                                      // HTML
	msgMoreMembers:      "… и ещё %d {{1:человек|человека|человек}}",
	msgReportBudgets:    "<b>Бюджеты</b> — лимит соблюдён в %[2]d из %[1]d", // HTML
	msgReportBudgetKept: "✅ %s: %s (%d%%)",                                  // HTML
	msgReportBudgetOver: "🛑 %s: %s — превышен на %s",                        // HTML
	msgGoalsSection:     "<b>Цели</b>",                                      // HTML
	msgReportGoalLine:   "🎯 %s: %s (%d%%)",                                  // HTML
	msgReportDebts:      "🤝 <b>Открытые долги:</b> %s",                      // HTML
	msgDebtsOwedPart:    "нам должны %s",                                    // HTML
	msgDebtsOwePart:     "мы должны %s",                                     // HTML
	msgReportNetWorth:   "💼 <b>Капитал семьи:</b> %s",                       // HTML
	msgNetWorthPart:     "%s (за месяц %s)",                                 // HTML
	msgUnusualTitle:     "<b>Больше обычного</b>",                           // HTML
	msgUnusualLine:      "%d. %s — %s, обычно %s (+%d%%)",                   // HTML
	msgMoreUnusual:      "… и ещё %d {{1:категория|категории|категорий}}",

	msgGroupWelcome: "Здравствуйте! Я бот Roʻzgʻor.\n\n" + // HTML
		"Чтобы подключить эту группу к вашей семье, пусть глава семьи напишет здесь команду /ulash. " +
		"После этого сюда будут приходить итоги недели (в воскресенье вечером), отчёт за месяц (1-го числа каждого месяца) " +
		"и предупреждения о бюджете.\n\n" +
		"Расходы записываются не в группе, а в личном чате со мной.",
	msgGroupHelp: "<b>Roʻzgʻor в группе</b>\n\n" + // HTML
		"/hisobot — расходы и доходы за этот месяц\n" +
		"/xarid — список покупок (/xarid хлеб, молоко — добавить)\n" +
		"/yil — итоги года (/yil 2025 — за указанный год)\n" +
		"/byudjet — бюджеты на этот месяц\n" +
		"/ulash — подключить группу к семье (глава)\n" +
		"/uzish — отключить группу от семьи (глава)\n\n" +
		"В группе видны только общие цифры по семье, отчёты получают только члены семьи. " +
		"Расходы и доходы записывайте в личном чате со мной.",
	msgGroupUnknownUser: "Я вас пока не знаю. Сначала откройте Roʻzgʻor в личном чате со мной и создайте семью, " +
		"затем напишите здесь /ulash.",
	msgGroupNotOwner: "Подключить группу может только глава семьи — а вы не глава ни в одной семье.",
	msgGroupChoose:   "К какой семье подключить эту группу?",
	msgGroupLinked: "✅ Группа подключена к семье «%s».\n\n" + // HTML
		"Теперь сюда будут приходить:\n" +
		"• итоги недели — в воскресенье вечером;\n" +
		"• отчёт за месяц — 1-го числа каждого месяца;\n" +
		"• итоги года — 1 января;\n" +
		"• предупреждения о бюджете.\n\n" +
		"Члены семьи могут пользоваться здесь командами /hisobot, /yil и /byudjet. " +
		"Что сюда приходит, можно изменить в настройках семьи в приложении; отключить группу — /uzish.",
	msgGroupLinkToast:     "Группа подключена",
	msgGroupAlreadyLinked: "Эта группа уже подключена к семье «%s».",                                         // HTML
	msgGroupLinkedOther:   "Эта группа подключена к семье «%s». Изменить это может только глава этой семьи.", // HTML
	msgGroupHouseholdHasChat: "К семье «%s» подключена другая группа. Сначала напишите /uzish в той группе " + // HTML
		"или отключите группу в приложении, затем снова напишите здесь /ulash.",
	msgGroupLinkedElsewhere: "Эта группа подключена к другой семье. Сначала её должен отключить глава той семьи.",
	msgGroupUnlinked:        "Группа отключена от семьи «%s». Отчёты сюда больше приходить не будут.", // HTML
	msgGroupUnlinkNotOwner:  "Отключить группу может только глава семьи «%s».",                        // HTML
	msgGroupNotLinkedYours:  "Эта группа не подключена к семье, в которой вы состоите.",
}
