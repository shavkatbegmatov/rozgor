package bot

// ruSharedUtilityMessages are the Russian texts of sharedUtilityCatalog
// (shared_utility_notices.go).
var ruSharedUtilityMessages = map[string]string{
	msgSharedPayTitle: "🧾 <b>Подтвердите коммунальный платёж</b>",
	// payer label, service name, property name, period, amount
	msgSharedPayLead: "Семья «%s» записала, что оплатила «%s» (%s) за %s: <b>%s</b>.",
	msgSharedPayHint: "Если деньги поступили поставщику — подтвердите: счёт за этот месяц будет считаться оплаченным, " +
		"и напоминание не придёт. На ваши счета ничего не записывается.",
	msgSharedRejectedTitle: "❌ <b>Коммунальный платёж отклонён</b>",
	// service household label, service name, property name, period, amount
	msgSharedRejectedLead: "Семья «%s» отклонила платёж за «%s» (%s) за %s: <b>%s</b>.",
	msgSharedRejectedHint: "Поговорите с ними. Если платёж записан по ошибке, удалите расход из истории — " +
		"запись в круге тоже удалится.",
	msgSharedPaidOn:        "📅 Оплачено: %s",
	msgSharedAccepted:      "✅ Подтверждено. Счёт за этот месяц оплачен.",
	msgSharedAcceptedToast: "Подтверждено",
	msgSharedRejectedDone:  "❌ Отклонено. Оплатившей семье придёт сообщение.",
	msgSharedDecided:       "Этот платёж уже рассмотрен.",
	msgSharedGone:          "Платёж не найден — его удалили или вы больше не в этом круге.",
	msgSharedArchived:      "Круг в архиве — ничего не изменилось.",
	msgSharedRemovedTitle:  "🗑 <b>Подтверждённый коммунальный платёж удалён</b>",
	// payer label, service name, property name, period, amount
	msgSharedRemovedLead: "Семья «%s» удалила свой платёж за «%s» (%s) за %s: <b>%s</b>.",
	msgSharedRemovedHint: "Счёт за этот месяц снова считается неоплаченным. Если платёж нужен, поговорите с ними " +
		"или оплатите сами.",
}
