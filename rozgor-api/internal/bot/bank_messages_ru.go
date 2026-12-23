package bot

// ruBankListMessages are the Russian texts of bankListCatalog (bank_messages.go).
var ruBankListMessages = map[string]string{
	msgBatchTitle:      "📥 <b>Сообщения банка</b> · «%s»: %d", // HTML
	msgBatchFound:      "уже записано",
	msgBatchNoAccount:  "счёт не выбран",
	msgBatchDone:       "✅ Записано: %d. Было записано раньше: %d.",
	msgBatchHint:       "«Записать все» запишет сообщения (%d) с указанными счётом и категорией.",
	msgBatchHintUnset:  "У сообщений с ❔ счёт не определён: нажмите на номер и выберите счёт.",
	msgBatchDup:        "есть похожая операция",
	msgBatchHintDup:    "Для сообщений с ⚠️ уже записана похожая операция, поэтому «Записать все» их не запишет: нажмите на номер и проверьте.",
	msgBatchTwin:       "второе сообщение о тех же деньгах",
	msgBatchHintTwin:   "Банк прислал об одном пополнении два сообщения: то, что с ⚠️, «Записать все» не запишет.",
	msgBatchAssumed:    "ℹ️ В сообщениях (%d) банк не указал, приход это или расход: как обычно, считаем приходом.",
	msgBatchHintOpen:   "Кнопка с номером открывает сообщение отдельно — чтобы проверить или исправить.",
	msgBatchDropped:    "В один список помещается не больше %d сообщений: остальные (%d) отправьте ещё раз позже.",
	msgBatchClosed:     "Список закрыт: из него больше ничего не будет записано. Записанное остаётся.",
	msgBatchSavedToast: "Записано: %d",
	msgBtnBatchSave:    "💾 Записать все (%d)",
	msgBtnBatchClose:   "✖️ Закрыть",

	msgBalancesTitle:     "🏦 <b>Баланс в банке</b> · «%s»",                              // HTML
	msgBalancesAt:        "🕓 Время банка: %s",                                           // HTML
	msgBalancesSame:      "✅ %s: <b>%s</b> — совпадает",                                 // HTML
	msgBalancesDiffer:    "⚠️ %s: в банке <b>%s</b>, в Roʻzgʻor %s (разница %s)",        // HTML
	msgBalancesNoAccount: "❔ Карта ••%s: %s — эта карта не привязана ни к одному счёту", // HTML
	msgBalancesAllSame:   "Всё совпадает ✅",
	msgBalancesDiffHint: "Разница обычно из-за ещё не записанных операций: отправьте их сообщения банка " +
		"(или запишите список), затем нажмите «Сравнить снова».",
	msgBalancesFixHint: "Оставшуюся разницу можно исправить кнопкой: баланс счёта станет как в банке, " +
		"разница будет записана как «Корректировка баланса».",
	msgBalancesFixStale:   "Чтобы скорректировать, ещё раз запросите баланс в боте банка и отправьте ответ сюда в течение %d минут.",
	msgBalancesLinkHint:   "Чтобы сравнивать карту, укажите в приложении в настройках счёта её последние 4 цифры.",
	msgBalancesStaleToast: "Этот баланс устарел: отправьте новый из бота банка",
	msgBtnBalanceFix:      "⚖️ %s — как в банке",
	msgBtnBalanceRefresh:  "🔄 Сравнить снова",
	msgBalanceFixNote:     "Скорректировано по балансу банка",
	msgBalanceFixed:       "Баланс скорректирован",
	msgBalanceChanged:     "Баланс изменился — посмотрите новое состояние",
}
