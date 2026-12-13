package bot

// Kechki eslatma (migrations/0020_evening_reminder.sql) message keys: the
// reminder itself, /eslatma and its buttons. The texts are in eveningCatalog
// below, merged into catalog (the catalogue the orthography test checks).
const (
	msgCommandEvening = "command_evening"

	// The reminder (evening_reminder).
	msgEveningNoticeTitle = "evening_notice_title"
	msgEveningNoticeHow   = "evening_notice_how"
	msgEveningNoticeMany  = "evening_notice_many"
	msgEveningNoticeHint  = "evening_notice_hint"
	msgBtnEveningStop     = "btn_evening_stop"
	msgEveningStopped     = "evening_stopped"

	// /eslatma.
	msgEveningTitle       = "evening_title"
	msgEveningOn          = "evening_on"
	msgEveningOff         = "evening_off"
	msgEveningAbout       = "evening_about"
	msgEveningNoHousehold = "evening_no_household"
	msgEveningPick        = "evening_pick"
	msgBtnEveningOff      = "btn_evening_off"
	msgEveningSetToast    = "evening_set_toast"
	msgEveningOffToast    = "evening_off_toast"
)

var eveningCatalog = map[string]map[string]string{
	defaultLocale: {
		msgCommandEvening: "Kechki eslatma",

		msgEveningNoticeTitle: "🌙 <b>Bugun hali hech narsa yozmadingiz</b>",                            // HTML
		msgEveningNoticeHow:   "Bugungi xarajatlarni shu yerga yozing, masalan: <code>non 5000</code>", // HTML
		msgEveningNoticeMany:  "Bir nechtasini bitta xabarda yuborsa ham boʻladi — har birini alohida qatorda.",
		msgEveningNoticeHint:  "Eslatma vaqtini /eslatma bilan oʻzgartirasiz.",
		msgBtnEveningStop:     "🔕 Eslatmani oʻchirish",
		msgEveningStopped:     "🔕 Kechki eslatma oʻchirildi. Qayta yoqish — /eslatma.",

		msgEveningTitle: "🌙 <b>Kechki eslatma</b>",              // HTML
		msgEveningOn:    "🔔 Yoqilgan: har kuni soat <b>%s</b>.", // HTML
		msgEveningOff:   "🔕 Oʻchiq.",
		msgEveningAbout: "Shu soatgacha bugun hech narsa yozmagan boʻlsangiz, shu yerga bitta qisqa eslatma yuboraman.",
		msgEveningNoHousehold: "⚠️ Hozircha eslatma kelmaydi: u yozuv qila oladigan xonadon aʼzosiga yuboriladi. " +
			"Soatni baribir tanlab qoʻyish mumkin.",
		msgEveningPick:     "Soatni tanlang:",
		msgBtnEveningOff:   "🔕 Oʻchirish",
		msgEveningSetToast: "Eslatma: har kuni soat %s",
		msgEveningOffToast: "Eslatma oʻchirildi",
	},
}

func init() { mergeCatalog(eveningCatalog[defaultLocale], ruEveningMessages) }
