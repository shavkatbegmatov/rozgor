/**
 * Uzbek (Latin) strings of «Oilaviy xarid roʻyxati» (the shopping list screen and its record sheet).
 * They ship in the screen's lazy chunk; useShopT() merges them over the main dictionary. Home's card
 * has its few strings in the core dictionary (`home.shopping.*`). Same orthography rules as
 * src/i18n/uz.ts: oʻ / gʻ with U+02BB, the tutuq belgisi with U+02BC, no ASCII apostrophes.
 */
export const uzShop = {
  'shop.title': 'Xarid roʻyxati',
  'shop.shared': 'Roʻyxat butun oilaga umumiy: kim nima qoʻshgani va kim olgani hammaga koʻrinadi.',
  'shop.readOnly': 'Siz roʻyxatni faqat koʻra olasiz.',

  // Adding
  'shop.add.label': 'Roʻyxatga qoʻshish',
  'shop.add.placeholder': 'Nima olish kerak? Masalan: non, sut, tuxum',
  'shop.add.submit': 'Qoʻshish',
  'shop.add.hint': 'Bir nechta narsani vergul bilan yoki har birini yangi qatorda yozing.',
  'shop.add.existed': 'Roʻyxatda bor edi: {titles}',
  'shop.add.err.tooMany': 'Bir martada koʻpi bilan 50 ta narsa qoʻshiladi, siz {count} ta yozdingiz.',
  'shop.add.err.tooLong': '«{title}» juda uzun: nom 80 belgidan oshmasin.',
  'shop.add.err.invalid': '«{title}» nomida yozib boʻlmaydigan belgi bor.',
  'shop.add.err.limit': 'Roʻyxatda koʻpi bilan 200 ta narsa boʻladi. Olinganlarini yozing yoki tozalang.',
  'shop.frequent': 'Tez-tez olinadi',
  'shop.frequent.add': 'Roʻyxatga qoʻshish: {title}',

  // The list
  'shop.open': 'Olinadi',
  'shop.bought': 'Olindi',
  'shop.addedBy': '{name} qoʻshdi',
  'shop.boughtBy': '{name} oldi',
  'shop.rename': 'Nomini oʻzgartirish: {title}',
  'shop.renameLabel': 'Yangi nom',
  'shop.delete': 'Oʻchirish: {title}',
  'shop.empty.title': 'Roʻyxat boʻsh',
  'shop.empty.body': 'Nima olish kerakligini yozing — oiladagi hamma shu roʻyxatni koʻradi va doʻkonda olganini belgilab boradi.',
  'shop.empty.readOnly': 'Hozircha hech narsa olish kerak emas.',
  'shop.allBought': 'Hammasi olindi.',
  'shop.err.titleRequired': 'Nomini yozing.',
  'shop.err.titleTooLong': 'Nom 80 belgidan oshmasin.',
  'shop.err.titleInvalid': 'Nomda yozib boʻlmaydigan belgi bor.',
  'shop.err.duplicate': 'Roʻyxatda bunday narsa allaqachon bor.',
  'shop.err.gone': 'Bu narsa roʻyxatdan ketgan: uni boshqa aʼzo yozgan, tozalagan yoki oʻchirgan.',

  // The action bar and clearing
  'shop.record.open': 'Xarajat qilib yozish · {count}',
  'shop.clear.open': 'Yozmasdan tozalash',
  'shop.clear.title': 'Xarajat yozmasdan tozalansinmi?',
  'shop.clear.body':
    'Olingan {count} ta narsa roʻyxatdan olib tashlanadi, hech qanday xarajat yozilmaydi. Xarid boshqa yoʻl bilan yozilgan (bank xabari, chek) yoki uni boshqa birov toʻlagan boʻlsa shunday qiling.',
  'shop.clear.confirm': 'Tozalash',
  'shop.clear.done': 'Olinganlar roʻyxatdan olib tashlandi.',
  'shop.clear.changed': 'Roʻyxat shu orada oʻzgardi va yangilandi. Tekshirib, qayta urinib koʻring.',

  // The record sheet
  'shop.record.title': 'Xarajat qilib yozish',
  'shop.record.items': 'Nimalar olindi',
  'shop.record.itemsHint': 'Bu xarajatga kirmaydiganini bosib olib tashlang.',
  'shop.record.itemsRequired': 'Kamida bitta narsani tanlang.',
  'shop.record.amount': 'Qancha toʻlandi',
  'shop.record.noAccounts': 'Faol hisob yoʻq: avval hisob qoʻshing.',
  'shop.record.submit': 'Yozish',
  'shop.record.changed':
    'Roʻyxat shu orada oʻzgardi: {count} ta narsani boshqa aʼzo yozgan, tozalagan yoki oʻchirgan. Ular olib tashlandi — tekshirib, qayta yozing.',
  'shop.record.allGone': 'Bu narsalarning hammasini boshqa aʼzo allaqachon yozgan yoki tozalagan. Oynani yoping.',
  'shop.record.done': 'Xarajat yozildi: {amount}.',
  'shop.record.openTx': 'Amalni ochish',
} as const;
