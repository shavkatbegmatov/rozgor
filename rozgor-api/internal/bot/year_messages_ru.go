package bot

// ruYearMessages are the Russian texts of yearCatalog (year_messages.go).
var ruYearMessages = map[string]string{
	msgCommandYear: "Итоги года",

	msgYearTitle:         "🎆 <b>Итоги %d года</b> · «%s»", // HTML
	msgYearSoFarTitle:    "📅 <b>%d год: %s</b> · «%s»",    // HTML
	msgYearEmpty:         "За этот период нет ни расходов, ни доходов.",
	msgYearSaved:         "💰 Сбережено: <b>%s</b> — %d%% доходов",                 // HTML
	msgYearOverspent:     "🔻 Расходы превысили доходы на <b>%s</b>",               // HTML
	msgYearVsUp:          "📈 Расходы на %[2]d%% больше, чем в %[1]d году (%[3]s)", // HTML
	msgYearVsDown:        "📉 Расходы на %[2]d%% меньше, чем в %[1]d году (%[3]s)", // HTML
	msgYearVsSame:        "➖ Расходы такие же, как в %d году (%s)",                // HTML
	msgYearVsNone:        "📈 В %d году расходов не было (%s)",
	msgYearVsPartial:     "ℹ️ %d год записан не полностью, поэтому сравнения нет",
	msgYearPartVsUp:      "📈 Расходы на %[2]d%% больше, чем за тот же период %[1]d года (%[3]s)", // HTML
	msgYearPartVsDown:    "📉 Расходы на %[2]d%% меньше, чем за тот же период %[1]d года (%[3]s)", // HTML
	msgYearPartVsSame:    "➖ Расходы такие же, как за тот же период %d года (%s)",                // HTML
	msgYearPartVsNone:    "📈 За тот же период %d года расходов не было (%s)",
	msgYearPartVsPartial: "ℹ️ Тот же период %d года записан не полностью, поэтому сравнения нет",
	msgYearBusiestMonth:  "📅 Самый затратный месяц: %s — %s",                                        // HTML
	msgYearTopTitle:      "<b>Крупнейшие расходы (%s)</b> · по сравнению с %d годом",                // HTML
	msgYearPartTopTitle:  "<b>Крупнейшие расходы (%s)</b> · по сравнению с тем же периодом %d года", // HTML
	msgYearTopLine:       "%d. %s — %s (%d%%) · %s",                                                 // HTML
	msgYearNew:           "впервые",
	msgYearBiggestTitle:  "<b>Самые крупные разовые траты (%s)</b>", // HTML
	msgYearBiggestLine:   "• %s — %s, %s",                           // HTML
	msgYearFooter:        "✍️ Дней с записями: %s · операций: %s",
	msgYearNewYear:       "С Новым годом! 🎄",
	msgYearUsage:         "Итоги года: /yil — этот год, /yil 2025 — указанный год (с 2000 по %d).",
}
