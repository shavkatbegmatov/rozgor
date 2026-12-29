package bot

// Bank list message keys (bank_lists.go): several forwarded bank messages as
// one list, and a bank's balance list compared with the accounts. The texts
// are in bankListCatalog below, merged into catalog (the catalogue the
// orthography test checks).
const (
	msgBatchTitle      = "batch_title"
	msgBatchFound      = "batch_found"
	msgBatchNoAccount  = "batch_no_account"
	msgBatchDone       = "batch_done"
	msgBatchHint       = "batch_hint"
	msgBatchHintUnset  = "batch_hint_unset"
	msgBatchDup        = "batch_dup"
	msgBatchHintDup    = "batch_hint_dup"
	msgBatchTwin       = "batch_twin"
	msgBatchHintTwin   = "batch_hint_twin"
	msgBatchMove       = "batch_transfer"
	msgBatchHintMove   = "batch_hint_transfer"
	msgBatchAssumed    = "batch_assumed"
	msgBatchHintOpen   = "batch_hint_open"
	msgBatchDropped    = "batch_dropped"
	msgBatchClosed     = "batch_closed"
	msgBatchSavedToast = "batch_saved_toast"
	msgBtnBatchSave    = "btn_batch_save"
	msgBtnBatchClose   = "btn_batch_close"

	msgBalancesTitle      = "balances_title"
	msgBalancesAt         = "balances_at"
	msgBalancesSame       = "balances_same"
	msgBalancesDiffer     = "balances_differ"
	msgBalancesNoAccount  = "balances_no_account"
	msgBalancesAllSame    = "balances_all_same"
	msgBalancesDiffHint   = "balances_diff_hint"
	msgBalancesFixHint    = "balances_fix_hint"
	msgBalancesFixStale   = "balances_fix_stale"
	msgBalancesLinkHint   = "balances_link_hint"
	msgBalancesStaleToast = "balances_stale_toast"
	msgBtnBalanceFix      = "btn_balance_fix"
	msgBtnBalanceRefresh  = "btn_balance_refresh"
	msgBalanceFixNote     = "balance_fix_note"
	msgBalanceFixed       = "balance_fixed"
	msgBalanceChanged     = "balance_changed"
)

var bankListCatalog = map[string]map[string]string{
	"uz": {
		msgBatchTitle:      "📥 <b>Bank xabarlari</b> · «%s»: %d ta", // HTML
		msgBatchFound:      "oldin yozilgan",
		msgBatchNoAccount:  "hisob tanlanmagan",
		msgBatchDone:       "✅ Yozildi: %d ta. Oldin yozilgani: %d ta.",
		msgBatchHint:       "«Hammasini yozish» %d ta xabarni koʻrsatilgan hisob va toifa bilan yozadi.",
		msgBatchHintUnset:  "❔ belgili xabarning hisobi aniqlanmadi: raqamini bosib, hisobni tanlang.",
		msgBatchDup:        "oʻxshash amal bor",
		msgBatchHintDup:    "⚠️ belgili xabarga oʻxshash amal allaqachon yozilgan, shuning uchun u «Hammasini yozish» bilan yozilmaydi: raqamini bosib, tekshiring.",
		msgBatchTwin:       "shu pulning ikkinchi xabari",
		msgBatchHintTwin:   "Bank bitta kirim haqida ikkita xabar yuborgan: ⚠️ belgilisi «Hammasini yozish» bilan yozilmaydi.",
		msgBatchMove:       "oʻtkazma (izoh qoidasi)",
		msgBatchHintMove:   "↔️ belgili xabar izoh qoidangiz boʻyicha oʻz hisoblaringiz orasidagi oʻtkazma: «Hammasini yozish» uni xarajat yoki daromad qilib yozmaydi. Ilovada «Oʻtkazma» qilib yozing.",
		msgBatchAssumed:    "ℹ️ %d ta xabarda bank kirim yoki chiqim ekanini yozmagan: odatdagidek kirim deb olindi.",
		msgBatchHintOpen:   "Raqam tugmasi xabarni alohida ochadi — tekshirish va tuzatish uchun.",
		msgBatchDropped:    "Bitta roʻyxatga koʻpi bilan %d ta xabar sigʻadi: qolgan %d tasini keyin qayta yuboring.",
		msgBatchClosed:     "Roʻyxat yopildi: undan boshqa hech narsa yozilmaydi. Yozilganlari joyida qoladi.",
		msgBatchSavedToast: "Yozildi: %d",
		msgBtnBatchSave:    "💾 Hammasini yozish (%d)",
		msgBtnBatchClose:   "✖️ Yopish",

		msgBalancesTitle:     "🏦 <b>Bank balansi</b> · «%s»",                              // HTML
		msgBalancesAt:        "🕓 Bank yuborgan vaqt: %s",                                  // HTML
		msgBalancesSame:      "✅ %s: <b>%s</b> — mos",                                     // HTML
		msgBalancesDiffer:    "⚠️ %s: bankda <b>%s</b>, Roʻzgʻorda %s (farq %s)",          // HTML
		msgBalancesNoAccount: "❔ Karta ••%s: %s — bu karta hech bir hisobga bogʻlanmagan", // HTML
		msgBalancesAllSame:   "Hammasi mos ✅",
		msgBalancesDiffHint: "Farq koʻpincha hali yozilmagan amallardan boʻladi: ularning bank xabarlarini yuboring " +
			"(yoki roʻyxatdagilarni yozing), keyin «Qayta solishtirish»ni bosing.",
		msgBalancesFixHint: "Qolgan farqni tugma bilan toʻgʻrilash mumkin: hisob bankdagi summaga tenglashadi, " +
			"farq «Balans toʻgʻrilandi» amali boʻlib yoziladi.",
		msgBalancesFixStale:   "Toʻgʻrilash uchun bank botidan balansni qayta soʻrang va javobini %d daqiqa ichida shu yerga yuboring.",
		msgBalancesLinkHint:   "Kartani solishtirish uchun ilovada hisob sozlamalariga uning oxirgi 4 raqamini yozing.",
		msgBalancesStaleToast: "Bu balans eskirgan: bank botidan yangisini yuboring",
		msgBtnBalanceFix:      "⚖️ %s — bankdagidek qilish",
		msgBtnBalanceRefresh:  "🔄 Qayta solishtirish",
		msgBalanceFixNote:     "Bank balansi boʻyicha toʻgʻrilandi",
		msgBalanceFixed:       "Balans toʻgʻrilandi",
		msgBalanceChanged:     "Balans oʻzgargan — yangi holatni koʻring",
	},
}

func init() { mergeCatalog(bankListCatalog[defaultLocale], ruBankListMessages) }
