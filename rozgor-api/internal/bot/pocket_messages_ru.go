package bot

// ruPocketMessages are the Russian texts of pocketCatalog (pocket_messages.go).
var ruPocketMessages = map[string]string{
	msgCommandPocket: "График карманных денег",

	msgPocketTitle:      "👛 <b>Карманные деньги</b> · «%s»",
	msgPocketDueToday:   "<b>%s</b> — сегодня (%s)",
	msgPocketDueOverdue: "<b>%s</b> — срок был %s (%d {{3:день|дня|дней}} назад)",
	msgPocketAmount:     "💰 Сумма: <b>%s</b>",
	msgPocketRoute:      "➡️ %s → %s",
	msgPocketWeekly:     "🗓 Каждую неделю: %s",
	msgPocketMonthly:    "🗓 Каждый месяц, %d-го числа",
	msgPocketNote:       "📝 %s",
	msgPocketHint: "«Перевести» — деньги сразу перейдут в кошелёк ребёнка. " +
		"«Пропустить» — в этот раз не даются. Сами деньги никогда не переводятся.",
	msgPocketViewerHint:   "Переводит глава семьи или полноправный участник.",
	msgBtnPocketPay:       "💸 Перевести",
	msgBtnPocketSkip:      "⏭ Пропустить",
	msgBtnPocketPayOf:     "💸 %s",
	msgBtnPocketPayLatest: "⏩ %s: только последний (%s)",

	msgPocketPaid:           "✅ <b>Карманные деньги переведены</b>",
	msgPocketPaidLine:       "<b>%s</b>: %s → %s",
	msgPocketDuePaid:        "📅 Срок: %s",
	msgPocketNext:           "Следующий: %s.",
	msgPocketNoNext:         "У этого правила больше нет сроков.",
	msgPocketAlready:        "ℹ️ Карманные деньги за %s уже переведены (%s) — второй раз не переводились.",
	msgPocketMoved:          "ℹ️ Срок %s закрыт (пропущен, перевод удалён или правило изменилось) — деньги не переведены.",
	msgPocketPaused:         "⏸ Это правило приостановлено — деньги не переведены.",
	msgPocketArchived:       "Это правило в архиве — деньги не переведены.",
	msgPocketEnded:          "Срок действия этого правила закончился — деньги не переведены.",
	msgPocketNotChild:       "Этот кошелёк больше не принадлежит ребёнку — деньги не переведены. Исправьте правило в приложении.",
	msgPocketSourceChild:    "Счёт, с которого берутся деньги, теперь кошелёк ребёнка — деньги не переведены. Исправьте правило в приложении.",
	msgPocketSkipped:        "⏭ Карманные деньги за %s пропущены — деньги не переведены.",
	msgPocketSkippedEarlier: "⏭ Пропущено предыдущих сроков: %d — за них деньги не попросят.",
	msgPocketPaidToast:      "Переведено",
	msgPocketClosedToast:    "Этот срок уже закрыт",

	msgPocketListTitle:  "👛 <b>Карманные деньги</b> · «%s»",
	msgPocketListLine:   "• <b>%s</b>: %s, %s",
	msgPocketListNext:   "   Следующий: %s",
	msgPocketListDue:    "   💸 Нужно дать сегодня",
	msgPocketListLate:   "   ⏰ Нужно было дать %s",
	msgPocketListBehind: "   ⏰ Не выдано: %d {{1:срок|срока|сроков}}, первый — %s",
	msgPocketListPaused: "   ⏸ Приостановлено",
	msgPocketListEnded:  "   Завершено",
	msgPocketListNone: "Правил карманных денег пока нет. В приложении в разделе «Дети» можно назначить " +
		"еженедельные или ежемесячные карманные деньги на кошелёк ребёнка.",
	msgPocketListHint: "Правила добавляются и меняются в приложении. В назначенный день я напомню. " +
		"Если пропущено несколько сроков, «⏩ только последний» пропустит предыдущие и переведёт последний.",
	msgPocketNoChild: "кошелёк не принадлежит ребёнку",

	msgPocketKidTitle:   "💰 <b>Пришли карманные деньги!</b>",
	msgPocketKidLead:    "<b>%s</b> даёт вам <b>%s</b> на карманные расходы.",
	msgPocketKidTo:      "👛 Куда: %s",
	msgPocketKidBalance: "Теперь в кошельке: <b>%s</b>",

	msgWeekday1: "понедельник",
	msgWeekday2: "вторник",
	msgWeekday3: "среда",
	msgWeekday4: "четверг",
	msgWeekday5: "пятница",
	msgWeekday6: "суббота",
	msgWeekday7: "воскресенье",
}
