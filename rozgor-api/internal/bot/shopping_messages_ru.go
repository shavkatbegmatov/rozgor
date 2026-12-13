package bot

// ruShoppingMessages are the Russian texts of shoppingCatalog (shopping_messages.go).
var ruShoppingMessages = map[string]string{
	msgCommandShopping: "Список покупок",

	msgShopTitle:       "🛒 <b>Список покупок</b> · «%s»",
	msgShopAdded:       "➕ Добавлено: %s",
	msgShopEmpty:       "Список пуст.",
	msgShopCounts:      "Купить: <b>%d</b> · Куплено: <b>%d</b>",
	msgShopMoreInApp:   "Ещё %d {{1:пункт|пункта|пунктов}} без кнопок — их видно в приложении.",
	msgShopHowTo:       "Нажмите на пункт — он отметится купленным, нажмите ещё раз — отметка снимется.",
	msgShopAddHint:     "Добавить: <code>/xarid хлеб, молоко, яйца</code>",
	msgShopGroupRecord: "Расход записывается не в группе, а в личном чате со мной: /xarid → «🧾 Записать».",
	msgShopBoughtHead:  "✅ <b>Куплено</b>",
	msgShopBoughtLine:  "• %s — %s",
	msgShopMoreBought:  "… и ещё %d",
	msgBtnShopRefresh:  "🔄",
	msgBtnShopRecord:   "🧾 Записать (%d)",
	msgBtnShopClear:    "🧹 Очистить",

	msgShopTooMany:      "За один раз можно добавить не больше %d пунктов — разбейте список. Ничего не добавлено.",
	msgShopTitleLong:    "«%s» — слишком длинное название (не больше %d символов). Ничего не добавлено.",
	msgShopTitleInvalid: "«%s» — в названии есть недопустимый символ. Ничего не добавлено.",
	msgShopAddInvalid:   "Не удалось добавить в список: название — до %d символов, за один раз — не больше %d пунктов.",
	msgShopListFull:     "В списке может быть не больше %d пунктов. Запишите или уберите купленное, затем добавляйте.",

	msgShopGroupNotMember: "Отмечать пункты могут только члены семьи, к которой подключена группа",
	msgShopRefreshed:      "Обновлено",
	msgShopItemGone:       "Этого пункта в списке уже нет",
	msgShopBoughtToast:    "✅ Куплено: %s",
	msgShopUnboughtToast:  "⬜ Снова купить: %s",
	msgShopChanged:        "Список изменился — проверьте и нажмите снова",
	msgShopNothingBought:  "Пока ничего не отмечено купленным",
	msgShopClearAsk: "🧹 Убрать из списка «%s» купленное — %d {{2:пункт|пункта|пунктов}}?\n\n%s\n\n" +
		"Деньги не записываются. Если нужно записать расход — «🧾 Записать».",
	msgBtnShopClearYes:  "🧹 Да, убрать",
	msgShopClearedToast: "🧹 Убрано: %d",

	msgShopAskAmount: "🧾 <b>Записать покупку</b> · «%s»\n\nКуплено %d {{2:пункт|пункта|пунктов}}: %s\n\n" +
		"Сколько вы заплатили за всё? Напишите сумму, например: <i>85 000</i> или <i>85 000 карта</i>.",
	msgShopDraftTitle:        "🧾 <b>Покупка</b> · «%s»",
	msgShopDraftItems:        "🛒 %d {{1:пункт|пункта|пунктов}}: %s",
	msgShopDraftNoCategory:   "🏷 Категория не выбрана",
	msgShopDraftHintCategory: "Выберите категорию — затем появится «Сохранить».",
	msgShopPickCategory:      "Сначала выберите категорию",
	msgShopRecorded:          "🧾 Покупка записана, убрано из списка: %d.",
	msgShopAlready:           "ℹ️ Эта покупка уже записана — второй раз не записывается.",
	msgShopRecordChanged: "⚠️ Ничего не записано: список изменился после того, как вы его открыли. " +
		"Проверьте и нажмите «🧾 Записать» ещё раз.",
}
