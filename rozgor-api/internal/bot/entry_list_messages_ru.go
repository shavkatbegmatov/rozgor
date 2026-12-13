package bot

// ruEntryListMessages are the Russian texts of entryListCatalog (entry_list_messages.go).
var ruEntryListMessages = map[string]string{
	msgLinesTitle:     "✍️ <b>%d {{1:запись|записи|записей}}</b> · «%s»", // HTML
	msgLinesHint:      "«Записать все» запишет %d {{1:строку|строки|строк}} с указанными счётом и категорией.",
	msgLinesHintUnset: "У строк с ❔ счёт не определён: нажмите на номер и выберите счёт.",
	msgLinesHintOpen:  "Кнопка с номером открывает строку отдельно — чтобы проверить или исправить.",
	msgLinesDropped:   "Из одного сообщения читается не больше %d строк: остальные (%d) отправьте отдельно.",
	msgLinesUnread:    "❗ Не прочитано — отправьте отдельно: %s",                                       // HTML
	msgLinesSmall:     "Сумма с ⚠️ меньше %s: может, пропущено «тысяч»? Нажмите на номер и проверьте.", // HTML

	msgTypedTitle:   "✍️ <b>Запись</b> · «%s»",                                                                     // HTML
	msgTypedSmall:   "⚠️ Всего %s. Может, вы имели в виду %s? После сохранения это можно исправить одной кнопкой.", // HTML
	msgTypedLink:    "🔗 Будет привязано как платёж за <b>%s</b>",                                                   // HTML
	msgTypedAlready: "ℹ️ Эта запись уже сохранена — повторно не записываю.",
}
