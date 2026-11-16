package planning

// ruTexts are the Russian export texts (the keys of texts["uz"]).
var ruTexts = map[string]string{
	// CSV column headers (csvColumns order).
	"csv.date":          "Дата",
	"csv.time":          "Время",
	"csv.type":          "Тип",
	"csv.amount":        "Сумма",
	"csv.currency":      "Валюта",
	"csv.account":       "Счёт",
	"csv.toAccount":     "Счёт получателя",
	"csv.toAmount":      "Сумма зачисления",
	"csv.toCurrency":    "Валюта зачисления",
	"csv.category":      "Категория",
	"csv.member":        "Участник",
	"csv.counterparty":  "Контрагент или долг",
	"csv.service":       "Коммунальная услуга",
	"csv.note":          "Комментарий",
	"csv.createdBy":     "Автор записи",
	"csv.id":            "ID",
	"type.expense":      "Расход",
	"type.income":       "Доход",
	"type.transfer":     "Перевод",
	"type.opening":      "Начальный остаток",
	"type.adjustment":   "Корректировка остатка",
	"type.debt_out":     "Долг: деньги выданы",
	"type.debt_in":      "Долг: деньги получены",
	"type.debt_charge":  "Долг: без счёта",
	"type.debt_opening": "Долг: начальный остаток",
	"xlsx.sheet":        "Операции", // ≤ 31 characters, none of []:*?/\
}
