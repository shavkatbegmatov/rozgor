package bot

// Message keys of a bank message written as a transfer (bank_moves.go). The
// texts are in moveCatalog below, merged into catalog (the catalogue the
// orthography test checks).
const (
	msgDraftMove          = "draft_move"
	msgDraftMoveWay       = "draft_move_way"
	msgDraftMoveRule      = "draft_move_rule"
	msgDraftMoveHalf      = "draft_move_half"
	msgDraftMoveAsks      = "draft_move_asks"
	msgDraftChanged       = "draft_changed_toast"
	msgMoveFoundToast     = "move_found_toast"
	msgMoveSetToast       = "move_set_toast"
	msgPlainOutToast      = "plain_out_toast"
	msgPlainInToast       = "plain_in_toast"
	msgBtnDraftMove       = "btn_draft_move"
	msgBtnMoveFrom        = "btn_move_from"
	msgBtnMoveTo          = "btn_move_to"
	msgBtnPlainOut        = "btn_plain_out"
	msgBtnPlainIn         = "btn_plain_in"
	msgPickMoveTo         = "pick_move_to"
	msgPickMoveFrom       = "pick_move_from"
	msgRecordedMove       = "recorded_move"
	msgRecordedDebt       = "recorded_debt"
	msgLineMoveBalance    = "line_move_balance"
	msgLineMoveBalanceTag = "line_move_balance_tag"
	msgMoveWaits          = "move_waits"
	msgConfirmDelMove     = "confirm_delete_move"
	msgDeletedMove        = "deleted_move"
	msgBatchMoveWay       = "batch_move_way"
	msgBatchHalf          = "batch_half"
	msgBatchHintPair      = "batch_hint_pair"
)

var moveCatalog = map[string]map[string]string{
	"uz": {
		msgDraftMove:          "↔️ Oʻtkazma: <b>%s</b>", // HTML
		msgDraftMoveWay:       "👛 %s → %s",              // HTML
		msgDraftMoveRule:      "ℹ️ Izoh qoidangiz boʻyicha bu — oʻtkazma.",
		msgDraftMoveHalf:      "ℹ️ «%s» hisobidan ham shu paytda shu summa haqida xabar keldi: bu — bitta oʻtkazma. Shuning uchun xarajat va daromad emas, bitta oʻtkazma yoziladi.", // HTML
		msgDraftMoveAsks:      "🤝 Tasdiqlashi soʻraladi: %s",                                                                                                                         // HTML
		msgDraftChanged:       "Qoralama oʻzgargan — tekshirib, qayta bosing",
		msgMoveFoundToast:     "Oʻtkazmaga oʻxshaydi — tekshiring. Hali yozilmadi",
		msgMoveSetToast:       "Oʻtkazma: %s → %s",
		msgPlainOutToast:      "Xarajat qilib yoziladi",
		msgPlainInToast:       "Daromad qilib yoziladi",
		msgBtnDraftMove:       "↔️ Oʻtkazma",
		msgBtnMoveFrom:        "👛 Qayerdan",
		msgBtnMoveTo:          "👛 Qayerga",
		msgBtnPlainOut:        "➖ Bu xarajat",
		msgBtnPlainIn:         "➕ Bu daromad",
		msgPickMoveTo:         "↔️ %s qaysi hisobga oʻtdi?",
		msgPickMoveFrom:       "↔️ %s qaysi hisobdan keldi?",
		msgRecordedMove:       "✅ Oʻtkazma yozildi",
		msgRecordedDebt:       "🤝 Qarz amali yozilgan",
		msgLineMoveBalance:    "💳 %s: <b>%s</b>",      // HTML
		msgLineMoveBalanceTag: "💳 %s: <b>%s</b> · %s", // HTML
		msgMoveWaits:          "🤝 Tasdiqlashi kutilmoqda: %s",
		msgConfirmDelMove:     "🗑 Shu oʻtkazma oʻchirilsinmi?\n\n<b>%s</b> · %s → %s", // HTML
		msgDeletedMove:        "🗑 Oʻtkazma oʻchirildi: %s · %s → %s.",                 // HTML
		msgBatchMoveWay:       "oʻtkazma: %s → %s",
		msgBatchHalf:          "%d-xabar bilan bitta oʻtkazma",
		msgBatchHintPair:      "↔️ Hisoblaringiz orasidagi oʻtkazma bitta amal boʻlib yoziladi, xarajat va daromad emas. Oʻtkazma boʻlmasa, raqamini bosib, alohida yozing.",
	},
}

func init() { mergeCatalog(moveCatalog[defaultLocale], ruMoveMessages) }
