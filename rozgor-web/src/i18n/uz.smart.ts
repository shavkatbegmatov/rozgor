/**
 * Uzbek (Latin) strings of smart entry (phase 6): a draft from a bank message or a receipt QR code.
 * They ship with those lazy screens (i18n/smart.ts adds them). Orthography as in uz.core.ts.
 */
export const uzSmart = {
  'smart.noCurrency': 'Sizda {currency} valyutasidagi hisob yoʻq. Bir xil raqamni boshqa valyutada yozib boʻlmaydi — amalni qoʻlda kiriting.',
  'smart.bank.title': 'Bank xabaridan',
  'smart.bank.label': 'Bank xabari matni',
  'smart.bank.placeholder': 'SMS yoki bank botidagi xabarni nusxalab, shu yerga qoʻying',
  'smart.bank.privacy': 'Matn faqat tahlil qilish uchun yuboriladi va hech qayerda saqlanmaydi.',
  'smart.bank.paste': 'Joylash',
  'smart.bank.parse': 'Tahlil qilish',
  'smart.bank.unrecognized':
    'Bu xabarni taniy olmadik — bank yozish shakli bizga hali tanish emas. Hech narsa yoʻqolmadi: summani pastdagi shaklga oʻzingiz kiriting.',
  'smart.bank.showText': 'Xabar matnini koʻrish',
  'smart.bank.editText': 'Matnni tuzatib, qayta tekshirish',
  'smart.bank.already': 'Bu xabar boʻyicha amal allaqachon yozilgan — ikkinchi marta yozilmaydi.',
  'smart.bank.another': 'Boshqa xabar',
  'smart.bank.cardHint': 'Xabardagi karta: •••• {last4}. Qaysi hisobga tegishli ekanini tanlang.',
  'smart.bank.balanceMore': 'Bankdagi qoldiq Roʻzgʻordagidan {amount} koʻp.',
  'smart.bank.balanceLess': 'Bankdagi qoldiq Roʻzgʻordagidan {amount} kam.',
  'smart.bank.openAccount': 'Hisobni ochish',
  'smart.bank.conflictRecorded': 'Bu xabar boʻyicha amal avval boshqa maʼlumot bilan yozilgan. Uni oching va kerak boʻlsa oʻsha yerda tuzating.',
  'smart.bank.conflictNew': 'Bu xabar avval boshqacha yozilgan edi. Endi saqlasangiz, u yangi amal boʻlib yoziladi.',

  'smart.receipt.title': 'Chekni skanerlash',
  'smart.receipt.scan': 'QR kodni skanerlash',
  'smart.receipt.camera': 'Kamera bilan skanerlash',
  'smart.receipt.scanText': 'Chekdagi QR kodni ramkaga keltiring',
  'smart.receipt.noScanner': 'Bu qurilmada skaner yoʻq. Chekdagi havolani pastga joylashtiring.',
  'smart.receipt.pasteTitle': 'Havolani joylashtirish',
  'smart.receipt.link': 'Chek havolasi',
  'smart.receipt.linkHint': 'QR koddagi ofd.soliq.uz havolasi',
  'smart.receipt.check': 'Tekshirish',
  'smart.receipt.unrecognized': 'Bu soliq cheki havolasiga oʻxshamaydi. Chekdagi QR kodni qayta skanerlang yoki xarajatni qoʻlda kiriting.',
  'smart.receipt.manual': 'Qoʻlda kiritish',
  'smart.receipt.found': 'Chek: {date}. QR kodda summa yoʻq — uni chekdan qarab kiriting.',
  'smart.receipt.open': 'Chekni soliq saytida ochish',
  'smart.receipt.duplicate': 'Bu chek allaqachon yozilgan — bitta chek bir marta yoziladi.',
  'smart.receipt.duplicateHidden': 'Bu chekni xonadonda kimdir allaqachon yozgan — bitta chek bir marta yoziladi.',
  'smart.receipt.another': 'Boshqa chek',

  'smart.camera.view': 'Kamera',
  'smart.camera.hint': 'QR kodni ramkaga keltiring',
  'smart.camera.notReceipt': 'Bu chek QR kodi emas. Chekdagi soliq QR kodini topib, ramkaga keltiring.',
  'smart.camera.denied': 'Kameraga ruxsat berilmadi. Chekdagi havolani pastga joylashtirishingiz mumkin.',
  'smart.camera.failed': 'Kamerani ochib boʻlmadi. Chekdagi havolani pastga joylashtiring.',
} as const;
