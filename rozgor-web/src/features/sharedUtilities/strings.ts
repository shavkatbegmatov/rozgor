/**
 * Uzbek (Latin) strings of xonadonlararo kommunal (a household's utility shared with a family circle
 * and paid by another household). They ship in this area's lazy chunks; useSt() merges them over the
 * main dictionary. Same orthography rules as src/i18n/uz.ts: oʻ / gʻ with U+02BB, the tutuq belgisi
 * with U+02BC, no ASCII apostrophes.
 */
export const uzShared = {
  // The circle's list
  'su.title': 'Ulashilgan kommunal',
  'su.footer': 'Xonadon oʻz kommunal xizmatini doiraga ulashadi — boshqalar uni toʻlab bera oladi. Koʻrsatkichlar va xonadonning hisoblari koʻrinmaydi.',
  'su.empty': 'Hali hech kim kommunal ulashmagan. Ulashish uchun: Kommunal toʻlovlar → xizmat → «Doiraga ulashish».',
  'su.mine': 'Sizniki',
  'su.account': 'Hisob raqami: …{last4}',
  'su.billingDay': 'Toʻlov kuni: har oyning {day}-sanasi',
  'su.expected': 'Taxminan {amount}',
  'su.periodPaid': '{month} toʻlangan',
  'su.periodUnpaid': '{month} hali toʻlanmagan',
  'su.pay': 'Toʻlash',
  'su.payFor': '{name}: toʻlash',
  'su.status.pending': 'kutmoqda',
  'su.status.confirmed': 'tasdiqlangan',
  'su.status.rejected': 'rad etilgan',
  'su.payment.by': 'Toʻladi: {label}, {status}',
  'su.payment.meta': '{month} uchun · {date}',
  'su.payment.author': 'Yozgan: {name}',
  'su.confirm': 'Tasdiqlash',
  'su.reject': 'Rad etish',
  'su.confirmHint': 'Pul yetkazib beruvchiga tushgan boʻlsa — tasdiqlang: shu oy hisobi toʻlangan hisoblanadi. Sizning hisoblaringizga hech narsa yozilmaydi.',
  'su.openExpense': 'Xarajatni ochish',
  'su.rejectedHint': 'Rad etildi. Xato yozilgan boʻlsa, xarajatni tarixdan oʻchiring — doiradagi yozuv ham oʻchadi.',
  'su.withdraw': 'Qaytarib olish',
  'su.withdrawHint': 'Faqat doiradagi yozuv oʻchadi — xarajat hisobingizda qoladi (uni tarixdan alohida oʻchirasiz).',
  'su.otherPending': 'Kutayotgan boshqa toʻlovlaringiz',
  'su.otherPendingHint': 'Bu xizmatlar endi doirada koʻrinmaydi. Toʻlovni qaytarib olishingiz mumkin.',
  'su.paymentFor': '{name} ({property})',

  // Paying
  'su.pay.title': 'Kommunalni toʻlash',
  'su.pay.from': 'Qaysi xonadoningiz nomidan',
  'su.pay.amount': 'Summa',
  'su.pay.expectedHint': 'Xizmat egasi ilovasi hisoblagan taxminiy summa: {amount}',
  'su.pay.period': 'Qaysi oy hisobi',
  'su.pay.account': 'Qaysi hisobdan',
  'su.pay.category': 'Toifa',
  'su.pay.categoryNew': 'Ota-onaga yordam (yangi toifa)',
  'su.pay.paidOn': 'Toʻlangan sana',
  'su.pay.note': 'Izoh',
  'su.pay.notePlaceholder': 'Masalan, Click orqali',
  'su.pay.privacy':
    'Toʻlov sizning hisobingizdan xarajat boʻlib yoziladi. «{label}» xonadoni faqat summa, oy va izohni koʻradi va tasdiqlaydi; ularning hisobiga hech narsa yozilmaydi.',
  'su.pay.submit': 'Toʻladim',
  'su.pay.noAccounts': '{currency} valyutasidagi hisob yoʻq.',
  'su.pay.notFound': 'Xizmat topilmadi yoki endi ulashilmagan.',
  'su.pay.nobody': 'Bu xizmatni toʻlash uchun doirada sizning boshqa xonadoningiz boʻlishi kerak.',

  // The service's own screen
  'su.service.title': 'Doiraga ulashish',
  'su.service.footer':
    'Doiradagilar faqat xizmat nomi, obyekt nomi, hisob raqamining oxirgi 4 belgisi, toʻlov kuni va shu oy toʻlangan-toʻlanmaganini koʻradi. Koʻrsatkichlar, tarif va boshqa xizmatlar koʻrinmaydi.',
  'su.service.share': '«{circle}» doirasiga ulashish',
  'su.service.shareHint': 'Doirada «{label}» xonadonining xizmati boʻlib koʻrinadi',
  'su.service.archivedCircle': 'Doira arxivlangan',
  'su.service.showAmount': 'Taxminiy summani koʻrsatish',
  'su.service.showAmountHint': 'Summa va tarifdan sarfni (va koʻrsatkich yozilganini) chamalash mumkin. Oʻchirsangiz, doira faqat oy toʻlanganmi — shuni koʻradi.',

  // Errors
  'su.err.generic': 'Saqlab boʻlmadi. Qayta urinib koʻring.',
  'su.err.decided': 'Bu toʻlov allaqachon hal qilingan — roʻyxat yangilandi.',
  'su.err.gone': 'Topilmadi: ulashish toʻxtatilgan yoki toʻlov oʻchirilgan.',
  'su.err.forbidden': 'Bunga ruxsatingiz yoʻq.',
  'su.err.pending': 'Bu xizmat uchun tasdiq kutayotgan toʻlovlaringiz juda koʻp (5 ta). Avval ular hal qilinsin.',
  'su.err.sharedLimit': 'Bitta doiraga koʻpi bilan 20 ta xizmat ulashiladi.',
  'su.err.currency': 'Hisob valyutasi xizmat valyutasidan boshqa.',
  'su.err.archived': 'Doira yoki xizmat arxivlangan.',
  'su.err.amount': 'Summani toʻgʻri kiriting.',
  'su.err.account': 'Hisobni tanlang.',
  'su.err.future': 'Kelajakdagi sana boʻlmaydi.',
  'su.err.paidOn': 'Sana kelajakda yoki toʻlanayotgan oydan bir oy oldingidan ham erta boʻlmasin.',
  'su.err.period': 'Faqat shu yoki oʻtgan oyni toʻlash mumkin.',
} as const;
