package bot

// ruEveningMessages are the Russian texts of eveningCatalog (evening_messages.go).
var ruEveningMessages = map[string]string{
	msgCommandEvening: "Вечернее напоминание",

	msgEveningNoticeTitle: "🌙 <b>Сегодня вы ещё ничего не записали</b>",
	msgEveningNoticeHow:   "Запишите сегодняшние расходы прямо здесь, например: <code>хлеб 5000</code>",
	msgEveningNoticeMany:  "Можно отправить и несколько в одном сообщении — каждый с новой строки.",
	msgEveningNoticeHint:  "Время напоминания меняется командой /eslatma.",
	msgBtnEveningStop:     "🔕 Выключить напоминание",
	msgEveningStopped:     "🔕 Вечернее напоминание выключено. Включить снова — /eslatma.",

	msgEveningTitle: "🌙 <b>Вечернее напоминание</b>",
	msgEveningOn:    "🔔 Включено: каждый день в <b>%s</b>.",
	msgEveningOff:   "🔕 Выключено.",
	msgEveningAbout: "Если к этому часу вы сегодня ничего не записали, я пришлю сюда одно короткое напоминание.",
	msgEveningNoHousehold: "⚠️ Пока напоминание не придёт: оно приходит участнику семьи, который может делать записи. " +
		"Время всё равно можно выбрать заранее.",
	msgEveningPick:     "Выберите время:",
	msgBtnEveningOff:   "🔕 Выключить",
	msgEveningSetToast: "Напоминание: каждый день в %s",
	msgEveningOffToast: "Напоминание выключено",
}
