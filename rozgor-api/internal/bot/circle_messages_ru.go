package bot

// ruCircleMessages holds the Russian texts of the keys in circle_messages.go (see catalog_ru_test.go).
var ruCircleMessages = map[string]string{
	msgCommandCircles: "Семейные круги",
	msgCommandGifts:   "Книга туёны",

	msgCircleInvitePrompt: "👥 Вас пригласили в семейный круг «%s».\n\n" + // HTML
		"Другие семьи в круге видят только общие дела (свадьба, церемонии, накопления) и записи в них. " +
		"Ваши счета, расходы и долги остаются только в вашей семье.",
	msgCircleJoinOne:  "Присоединиться от имени семьи «%s»?", // HTML
	msgCircleJoinPick: "От имени какой из ваших семей присоединиться?",
	msgCircleJoined: "✅ Ваша семья присоединилась к кругу «%s». В круге она видна под названием «%s» — " + // HTML
		"его можно изменить в приложении.",
	msgCircleJoinedToast: "Вы присоединились к кругу",
	msgCircleNotOwner: "Добавить семью в круг может только её глава, а вы не глава ни в одной семье. " +
		"Отправьте эту ссылку главе своей семьи.",
	msgCircleNotOwnerOf: "Добавить эту семью в круг может только её глава.",
	msgCircleRegisterFirst: "Чтобы присоединиться к кругу, сначала откройте Roʻzgʻor и создайте свою семью — " +
		"регистрация займёт минуту. Затем снова откройте эту ссылку-приглашение.",
	msgCircleInviteNotFound: "Это приглашение в круг не найдено или неверно.",
	msgCircleInviteExpired:  "Срок этого приглашения истёк. Попросите у администратора круга новую ссылку.",
	msgCircleInviteRevoked:  "Это приглашение отменено или больше не действует.",
	msgCircleInviteUsedUp:   "Это приглашение уже использовано. Попросите у администратора круга новую ссылку.",
	msgCircleAlreadyIn:      "Ваша семья уже есть в этом круге.",
	msgCircleHouseholdLimit: "Эта семья уже состоит в 10 кругах — больше нельзя. Выйдите из ненужного круга и попробуйте снова.",
	msgCircleFull:           "В этом круге достигнут предел числа семей (не больше 30). Обратитесь к администратору круга.",
	msgBtnOpenCircle:        "Открыть круг",
	msgBtnOpenPot:           "Открыть общее дело",
	msgBtnNewCircle:         "Создать круг",
	msgBtnFundPaid:          "Взнос внесён",

	msgCircleHead:         "👥 <b>%s</b> · «%s»",                                       // HTML
	msgCircleExpenseBy:    "%s (семья «%s») — новый расход: <b>%s</b>.",               // HTML
	msgCircleExpense:      "Семья «%s» записала расход: <b>%s</b>.",                   // HTML
	msgCircleTransferBy:   "%s (семья «%s») — записан перевод семье «%s»: <b>%s</b>.", // HTML
	msgCircleTransfer:     "Семья «%s» записала перевод семье «%s»: <b>%s</b>.",       // HTML
	msgCircleEntryHint:    "Кто кому сколько должен — видно в общем деле.",
	msgCircleRequestTitle: "🤝 <b>Подтвердите перевод</b>",
	msgCircleChangedTitle: "✏️ <b>Перевод исправлен — подтвердите снова</b>",
	msgCircleRequestLead:  "Семья «%s» записала, что передала вам («%s») <b>%s</b>.",    // HTML
	msgCircleChangedLead:  "Семья «%s» исправила перевод: теперь вам («%s») <b>%s</b>.", // HTML
	msgCircleRequestHint: "Если деньги до вас дошли — подтвердите, иначе отклоните. " +
		"Запись сразу учитывается в общем деле.",
	msgCircleWrittenBy:      "✍️ Автор записи: %s", // HTML
	msgCircleOn:             "📅 %s",
	msgCircleNote:           "📝 %s", // HTML
	msgCircleRejectedTitle:  "❌ <b>Перевод отклонён</b>",
	msgCircleRejectedLead:   "Семья «%s» отклонила записанный семьёй «%s» перевод на <b>%s</b>.", // HTML
	msgCircleRejectedHint:   "Исправьте или удалите запись в приложении.",
	msgCircleRemovedTitle:   "🗑 <b>Перевод отозван</b>",
	msgCircleRemovedDeleted: "Семья «%s» удалила записанный ею перевод семье «%s» на <b>%s</b>.",                                     // HTML
	msgCircleRemovedMoved:   "Перевод на <b>%[3]s</b>, который семья «%[1]s» записала семье «%[2]s», теперь адресован другой семье.", // HTML
	msgCircleRemovedHint:    "Подтверждать его больше не нужно. Расчёты в общем деле обновлены.",
	msgCircleExpenseMore:    "Возможно, в это дело добавлены и другие записи. Все они — в приложении.",
	msgFundTitle:            "🗓 <b>Ежемесячный взнос: %s</b> · «%s»", // HTML
	msgFundAmount:           "Взнос семьи «%s»: <b>%s</b>",           // HTML
	msgFundShares:           "(%d {{1:доля|доли|долей}} × %s)",       // HTML
	msgFundKeeper:           "Накопления хранит: «%s»",               // HTML
	msgFundDue:              "Срок: %s",
	msgFundHint: "Когда отдадите взнос, нажмите «Взнос внесён» — будет записан перевод семье «%s», " + // HTML
		"а она его подтвердит.",
	msgFundNoKeeper:        "Семья, которая хранит накопления, не назначена — запишите взнос в приложении.",
	msgCircleAccepted:      "✅ Подтверждено.",
	msgCircleAcceptedToast: "Подтверждено",
	msgCircleRejectedDone:  "❌ Отклонено. Семья, сделавшая запись, получит уведомление — она исправит или удалит запись.",
	msgCircleRejectedToast: "Отклонено",
	msgCircleChangedSince: "⚠️ Этот перевод изменили после отправки уведомления, поэтому ничего не сделано. " +
		"Посмотрите, каков он сейчас, в общем деле и решите вопрос там.",
	msgCircleChangedToast:     "Перевод изменён",
	msgCircleDecided:          "Этот перевод уже рассмотрен.",
	msgCircleEntryGone:        "Запись не найдена — её удалили, или вы больше не состоите в этом круге.",
	msgCircleNotYours:         "Эта кнопка не для вас.",
	msgCircleClosed:           "Это общее дело закрыто или круг в архиве — ничего не записано.",
	msgFundRecorded:           "✅ Перевод %s семье-хранителю записан. Когда она подтвердит, состояние обновится.",
	msgFundRecordedToast:      "Записано",
	msgFundAlready:            "Взнос за этот срок уже записан.",
	msgFundNothing:            "Эти накопления больше не ждут взноса от вашей семьи.",
	msgCircleInvalidForButton: "Данные кнопки неверны — ничего не записано. Запишите в приложении.",

	msgCirclesNone: "👥 <b>Семейный круг</b>\n\n" +
		"Круг — для дел, которые ведут вместе несколько семей (например, семьи братьев и родители): " +
		"свадьба, церемонии, накопления на помощь родителям. Кто сколько потратил и кто кому сколько " +
		"должен — считается автоматически. В круге видны только общие дела — счета, " +
		"расходы и долги семей не видны.\n\n" +
		"Круг создаёт глава семьи в приложении и приглашает другие семьи по ссылке.",
	msgCirclesAdultsOnly: "Семейные круги — для взрослых членов семьи: главы и полноправных участников. " +
		"В вашей роли круги не видны.",
	msgCirclesTitle:        "👥 <b>Семейные круги</b>",
	msgCircleName:          "<b>«%s»</b>",                         // HTML
	msgCircleArchivedLine:  "<b>«%s»</b> — в архиве",              // HTML
	msgPotOwedToMe:         "• %s — вам должны вернуть <b>%s</b>", // HTML
	msgPotIOwe:             "• %s — вы должны отдать <b>%s</b>",   // HTML
	msgCircleTotalOwedToMe: "Итого: вам должны вернуть <b>%s</b>", // HTML
	msgCircleTotalIOwe:     "Итого: вы должны отдать <b>%s</b>",   // HTML
	msgCircleSettled:       "Всё ровно — никто никому не должен.",
	msgCirclesAwaiting:     "⏳ <b>Ждут вашего подтверждения</b>",
	msgAwaitingLine:        "• «%s» → %s · %s («%s»)", // HTML
	msgAwaitingMore:        "… и ещё %d",

	msgGiftsUsage:       "Перед свадьбой посмотрите, сколько вы и этот человек дарили друг другу: напишите имя, например /toyona Akmal",
	msgGiftsNone:        "Записей туёны по запросу «%s» не найдено.", // HTML
	msgGiftsPerson:      "🎁 <b>%s</b>",                               // HTML
	msgGiftsWeGave:      "Мы дарили: %s",                             // HTML
	msgGiftsTheyGave:    "Они дарили: %s",                            // HTML
	msgGiftsZero:        "пока нет",
	msgGiftsLast:        "Последние записи:",
	msgGiftLineGiven:    "• %s — мы подарили %s",  // HTML
	msgGiftLineReceived: "• %s — они подарили %s", // HTML
	msgGiftsMore:        "… под это имя подходят и другие люди. Напишите имя полнее.",
	msgBtnGiftLedger:    "Книга туёны",
	msgBtnGiftAdd:       "➕ Записать",
	msgBtnGiftNew:       "➕ Новая запись",
	msgBtnGiftHint:      "Записать в книгу туёны",
	msgGiftsForbidden: "Ваша роль в семье «%s» — %s. " + // HTML
		"Эта роль не даёт доступа к книге туёны.",
}
