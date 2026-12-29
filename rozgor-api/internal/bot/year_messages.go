package bot

// Yil yakuni (planning.Service.Year) message keys: the 1 January year report
// (notify.KindYearReport) and /yil. The texts are in yearCatalog below,
// merged into catalog (the catalogue the orthography test checks).
const (
	msgCommandYear = "command_year"

	msgYearTitle         = "year_title"
	msgYearSoFarTitle    = "year_so_far_title"
	msgYearEmpty         = "year_empty"
	msgYearSaved         = "year_saved"
	msgYearOverspent     = "year_overspent"
	msgYearVsUp          = "year_vs_up"
	msgYearVsDown        = "year_vs_down"
	msgYearVsSame        = "year_vs_same"
	msgYearVsNone        = "year_vs_none"
	msgYearVsPartial     = "year_vs_partial"
	msgYearPartVsUp      = "year_part_vs_up"
	msgYearPartVsDown    = "year_part_vs_down"
	msgYearPartVsSame    = "year_part_vs_same"
	msgYearPartVsNone    = "year_part_vs_none"
	msgYearPartVsPartial = "year_part_vs_partial"
	msgYearBusiestMonth  = "year_busiest_month"
	msgYearTopTitle      = "year_top_title"
	msgYearPartTopTitle  = "year_part_top_title"
	msgYearTopLine       = "year_top_line"
	msgYearNew           = "year_new"
	msgYearBiggestTitle  = "year_biggest_title"
	msgYearBiggestLine   = "year_biggest_line"
	msgYearFooter        = "year_footer"
	msgYearNewYear       = "year_new_year"
	msgYearUsage         = "year_usage"
)

// yearCatalog: texts marked HTML are sent with Telegram's HTML parse mode;
// their %s arguments are escaped by the caller. "Part" texts are for a year
// that is not over: it is compared with the same days of the year before.
var yearCatalog = map[string]map[string]string{
	defaultLocale: {
		msgCommandYear: "Yil yakuni",

		msgYearTitle:         "🎆 <b>%d-yil yakuni</b> · «%s»", // HTML
		msgYearSoFarTitle:    "📅 <b>%d-yil: %s</b> · «%s»",    // HTML
		msgYearEmpty:         "Bu davrda xarajat ham, daromad ham yozilmagan.",
		msgYearSaved:         "💰 Jamgʻarildi: <b>%s</b> — daromadning %d%%", // HTML
		msgYearOverspent:     "🔻 Xarajat daromaddan <b>%s</b> koʻp",         // HTML
		msgYearVsUp:          "📈 Xarajat %d-yildagidan %d%% koʻp (%s)",      // HTML
		msgYearVsDown:        "📉 Xarajat %d-yildagidan %d%% kam (%s)",       // HTML
		msgYearVsSame:        "➖ Xarajat %d-yildagidek (%s)",                // HTML
		msgYearVsNone:        "📈 %d-yilda xarajat yozilmagan edi (%s)",
		msgYearVsPartial:     "ℹ️ %d-yil toʻliq yozilmagan, shuning uchun solishtirilmadi",
		msgYearPartVsUp:      "📈 Xarajat %d-yilning shu davridagidan %d%% koʻp (%s)", // HTML
		msgYearPartVsDown:    "📉 Xarajat %d-yilning shu davridagidan %d%% kam (%s)",  // HTML
		msgYearPartVsSame:    "➖ Xarajat %d-yilning shu davridagidek (%s)",           // HTML
		msgYearPartVsNone:    "📈 %d-yilning shu davrida xarajat yozilmagan edi (%s)",
		msgYearPartVsPartial: "ℹ️ %d-yilning shu davri toʻliq yozilmagan, shuning uchun solishtirilmadi",
		msgYearBusiestMonth:  "📅 Eng koʻp sarflangan oy: %s — %s",                              // HTML
		msgYearTopTitle:      "<b>Eng koʻp xarajat (%s)</b> · %d-yilga nisbatan",               // HTML
		msgYearPartTopTitle:  "<b>Eng koʻp xarajat (%s)</b> · %d-yilning shu davriga nisbatan", // HTML
		msgYearTopLine:       "%d. %s — %s (%d%%) · %s",                                        // HTML
		msgYearNew:           "yangi",
		msgYearBiggestTitle:  "<b>Eng katta bir martalik xarajatlar (%s)</b>", // HTML
		msgYearBiggestLine:   "• %s — %s, %s",                                 // HTML
		msgYearFooter:        "✍️ %s kunda yozuv · %s ta amal",
		msgYearNewYear:       "Yangi yil muborak! 🎄",
		msgYearUsage:         "Yil yakuni: /yil — shu yil, /yil 2025 — oʻsha yil (2000-yildan %d-yilgacha).",
	},
}

func init() { mergeCatalog(yearCatalog[defaultLocale], ruYearMessages) }
