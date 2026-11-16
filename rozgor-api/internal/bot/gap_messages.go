package bot

// Gap message keys (migrations/0009_gap.sql): /gap, the two gap
// notifications and the "Toʻladim" button. The texts are in gapCatalog below
// and merged into catalog (the one catalogue the orthography test checks).
const (
	msgCommandGaps = "command_gaps"

	msgGapsNone         = "gaps_none"
	msgGapsTitle        = "gaps_title"
	msgGapHead          = "gap_head"
	msgGapTerms         = "gap_terms"
	msgGapRoundLine     = "gap_round_line"
	msgGapProgress      = "gap_progress"
	msgGapMineReceives  = "gap_mine_receives"
	msgGapMineNone      = "gap_mine_none"
	msgGapMinePending   = "gap_mine_pending"
	msgGapMineConfirmed = "gap_mine_confirmed"
	msgGapMineRejected  = "gap_mine_rejected"
	msgGapOverdue       = "gap_overdue"
	msgGapAllDue        = "gap_all_due"
	msgGapFinished      = "gap_finished"
	msgGapAwaiting      = "gap_awaiting"
	msgGapsMore         = "gaps_more"
	msgPeriodMonthly    = "period_monthly"
	msgPeriodWeekly     = "period_weekly"
	msgBtnGapPaid       = "btn_gap_paid"
	msgBtnOpenGap       = "btn_open_gap"

	msgGapDueTitleBefore = "gap_due_title_before"
	msgGapDueTitleDay    = "gap_due_title_day"
	msgGapDueLead        = "gap_due_lead"
	msgGapDueWhen        = "gap_due_when"
	msgGapDueHint        = "gap_due_hint"
	msgGapPaidTitle      = "gap_paid_title"
	msgGapPaidLead       = "gap_paid_lead"
	msgGapPaidHint       = "gap_paid_hint"
	msgGapPaidLast       = "gap_paid_last"

	msgGapRecorded      = "gap_recorded"
	msgGapRecordedToast = "gap_recorded_toast"
	msgGapAlready       = "gap_already"
	msgGapNotYours      = "gap_not_yours"

	msgGapRecipientChanged = "gap_recipient_changed"
)

// gapCatalog: texts marked HTML are sent with Telegram's HTML parse mode;
// their %s arguments are escaped by the caller. The outcomes of a press are
// plain text (appended to the pressed message).
var gapCatalog = map[string]map[string]string{
	"uz": {
		msgCommandGaps: "Gaplar: navbat va badallar",

		msgGapsNone: "🔄 <b>Gap</b>\n\n" +
			"Gap — navbatli jamgʻarma: doiradagi xonadonlar har oy (yoki har hafta) belgilangan badalni " +
			"navbatdagi xonadonga beradi, hamma bir martadan olgach gap tugaydi. Hozir ochiq gapingiz yoʻq.\n\n" +
			"Gapni doira ichida ilovada ochish mumkin: ishtirokchilar, badal, kun va navbat tartibi belgilanadi.",
		msgGapsTitle:        "🔄 <b>Gaplar</b>",
		msgGapHead:          "<b>%s</b> · «%s»",                                      // HTML
		msgGapTerms:         "Badal: %s, %s · har navbatda oluvchiga %s",             // HTML
		msgGapRoundLine:     "<b>%d-navbat</b> (jami %d) · muddat %s · oluvchi «%s»", // HTML
		msgGapProgress:      "Tasdiqlangan: %d / %d toʻlov, kutilmoqda: %d",
		msgGapMineReceives:  "• «%s» bu navbatda oladi: %s",  // HTML
		msgGapMineNone:      "• «%s»: hali toʻlanmagan — %s", // HTML
		msgGapMinePending:   "• «%s»: toʻlangan, oluvchi tasdigʻini kutmoqda",
		msgGapMineConfirmed: "• «%s»: toʻlangan va tasdiqlangan ✅",
		msgGapMineRejected:  "• «%s»: toʻlov rad etilgan — qayta yozing",
		msgGapOverdue:       "⚠️ %d-navbat (%s, oluvchi «%s»): «%s» hali toʻlamagan", // HTML
		msgGapAllDue:        "Hamma navbatlarning muddati oʻtgan.",
		msgGapFinished:      "✅ Hamma navbat yigʻilgan — gapni ilovada yopish mumkin.",
		msgGapAwaiting:      "⏳ Sizning tasdigʻingizni kutayotgan toʻlovlar: %d ta — ilovada yoki xabardagi tugma bilan hal qiling.",
		msgGapsMore:         "… va yana %d ta gap — hammasi ilovada.",
		msgPeriodMonthly:    "har oy",
		msgPeriodWeekly:     "har hafta",
		msgBtnGapPaid:       "Toʻladim: «%s», %d-navbat",
		msgBtnOpenGap:       "Gapni ochish",

		msgGapDueTitleBefore: "🔄 <b>Gap badali yaqinlashdi</b>",
		msgGapDueTitleDay:    "🔄 <b>Bugun gap badali kuni</b>",
		msgGapDueLead:        "«%s» xonadoni «%s» xonadoniga <b>%s</b> beradi (%d-navbat, jami %d).", // HTML
		msgGapDueWhen:        "Muddat: %s",
		msgGapDueHint: "Badalni berganingizdan keyin «Toʻladim»ni bosing — «%s» xonadoniga oʻtkazma yoziladi, " + // HTML
			"ular tasdiqlaydi. Hech narsa oʻzi yozilmaydi.",
		msgGapPaidTitle: "🎉 <b>Navbatingiz yigʻildi</b>",
		msgGapPaidLead:  "«%s» xonadoni %d-navbatda <b>%s</b> oldi — %d ta toʻlovning hammasi tasdiqlangan.", // HTML
		msgGapPaidHint:  "Navbat holati gapda koʻrinadi.",
		msgGapPaidLast:  "Bu gapning oxirgi navbati edi. Hamma navbat yigʻilgan boʻlsa, gapni ilovada yopish mumkin.",

		msgGapRecorded:      "✅ Navbat oluvchisiga %s oʻtkazma yozildi. Ular tasdiqlagach navbat holati yangilanadi.",
		msgGapRecordedToast: "Yozildi",
		msgGapAlready:       "Bu navbat uchun toʻlovingiz allaqachon yozilgan.",
		msgGapNotYours:      "Bu navbatda xonadoningizdan toʻlov kutilmaydi.",
		msgGapRecipientChanged: "⚠️ Bu navbatning oluvchisi xabar yuborilgandan keyin oʻzgargan — hech narsa yozilmadi. " +
			"Hozirgi navbatni gapda yoki /gap bilan koʻring.",
	},
}

func init() {
	for locale, msgs := range gapCatalog {
		if catalog[locale] == nil {
			catalog[locale] = map[string]string{}
		}
		for k, v := range msgs {
			if _, dup := catalog[locale][k]; dup {
				panic("bot: duplicate message key " + k)
			}
			catalog[locale][k] = v
		}
	}
}
