package bot

// Message keys of several entries in one message (entry_lists.go): the list
// of typed lines and a line opened as a draft. The texts the list shares
// with a list of bank messages (states, buttons, «Yopish») are the bank
// list's (bank_messages.go). The texts are in entryListCatalog below, merged
// into catalog (the catalogue the orthography test checks).
const (
	msgLinesTitle     = "lines_title"
	msgLinesHint      = "lines_hint"
	msgLinesHintUnset = "lines_hint_unset"
	msgLinesHintOpen  = "lines_hint_open"
	msgLinesDropped   = "lines_dropped"
	msgLinesUnread    = "lines_unread"
	msgLinesSmall     = "lines_small"

	msgTypedTitle   = "typed_title"
	msgTypedSmall   = "typed_small"
	msgTypedLink    = "typed_link"
	msgTypedAlready = "typed_already"
)

var entryListCatalog = map[string]map[string]string{
	"uz": {
		msgLinesTitle:     "✍️ <b>%d ta yozuv</b> · «%s»", // HTML
		msgLinesHint:      "«Hammasini yozish» %d ta yozuvni koʻrsatilgan hisob va toifa bilan yozadi.",
		msgLinesHintUnset: "❔ belgili yozuvning hisobi aniqlanmadi: raqamini bosib, hisobni tanlang.",
		msgLinesHintOpen:  "Raqam tugmasi yozuvni alohida ochadi — tekshirish va tuzatish uchun.",
		msgLinesDropped:   "Bitta xabardan koʻpi bilan %d ta yozuv oʻqiladi: qolgan %d qatorni alohida yuboring.",
		msgLinesUnread:    "❗ Oʻqilmadi — alohida yuboring: %s",                                                // HTML
		msgLinesSmall:     "⚠️ belgili summa %sdan kam: «ming» tushib qolmaganmi? Raqamini bosib, tekshiring.", // HTML

		msgTypedTitle:   "✍️ <b>Yozuv</b> · «%s»",                                                                      // HTML
		msgTypedSmall:   "⚠️ Atigi %s. %s demoqchimidingiz? Saqlagandan keyin buni bitta tugma bilan tuzatish mumkin.", // HTML
		msgTypedLink:    "🔗 <b>%s</b> toʻlovi sifatida bogʻlanadi",                                                     // HTML
		msgTypedAlready: "ℹ️ Bu yozuv allaqachon yozilgan — ikkinchi marta yozilmadi.",
	},
}

func init() { mergeCatalog(entryListCatalog[defaultLocale], ruEntryListMessages) }
