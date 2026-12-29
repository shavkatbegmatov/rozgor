package bot

var ruMoveMessages = map[string]string{
	msgDraftMove:          "↔️ Перевод: <b>%s</b>", // HTML
	msgDraftMoveWay:       "👛 %s → %s",             // HTML
	msgDraftMoveRule:      "ℹ️ По вашему правилу описаний это перевод.",
	msgDraftMoveHalf:      "ℹ️ По счёту «%s» в это же время пришло сообщение на ту же сумму: это один перевод. Поэтому запишется один перевод, а не расход и доход.", // HTML
	msgDraftMoveAsks:      "🤝 Попросим подтвердить: %s",                                                                                                              // HTML
	msgDraftChanged:       "Черновик изменился — проверьте и нажмите ещё раз",
	msgMoveFoundToast:     "Похоже на перевод — проверьте. Пока не записано",
	msgMoveSetToast:       "Перевод: %s → %s",
	msgPlainOutToast:      "Запишется как расход",
	msgPlainInToast:       "Запишется как доход",
	msgBtnDraftMove:       "↔️ Перевод",
	msgBtnMoveFrom:        "👛 Откуда",
	msgBtnMoveTo:          "👛 Куда",
	msgBtnPlainOut:        "➖ Это расход",
	msgBtnPlainIn:         "➕ Это доход",
	msgPickMoveTo:         "↔️ На какой счёт ушли деньги (%s)?",
	msgPickMoveFrom:       "↔️ С какого счёта пришли деньги (%s)?",
	msgRecordedMove:       "✅ Перевод записан",
	msgRecordedDebt:       "🤝 Записана операция по долгу",
	msgLineMoveBalance:    "💳 %s: <b>%s</b>",      // HTML
	msgLineMoveBalanceTag: "💳 %s: <b>%s</b> · %s", // HTML
	msgMoveWaits:          "🤝 Ждёт подтверждения: %s",
	msgConfirmDelMove:     "🗑 Удалить этот перевод?\n\n<b>%s</b> · %s → %s", // HTML
	msgDeletedMove:        "🗑 Перевод удалён: %s · %s → %s.",                // HTML
	msgBatchMoveWay:       "перевод: %s → %s",
	msgBatchHalf:          "один перевод с сообщением %d",
	msgBatchHintPair:      "↔️ Перевод между вашими счетами запишется одной операцией, а не расходом и доходом. Если это не перевод, нажмите на номер и запишите отдельно.",
}
