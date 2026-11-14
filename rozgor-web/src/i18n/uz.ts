/**
 * Uzbek (Latin) — the source dictionary. Every key the app uses lives here; other locales fall back to it.
 * Orthography (CLAUDE.md rule 8): oʻ / gʻ use U+02BB, the tutuq belgisi is U+02BC. No ASCII apostrophes.
 * Placeholders: `{name}`.
 */
export const uz = {
  'app.name': 'Roʻzgʻor',
  'app.tagline': 'Oilaviy moliya — xotirjam va ochiq',

  'common.retry': 'Qayta urinish',
  'common.back': 'Orqaga',
  'common.loading': 'Yuklanmoqda…',


  'error.generic': 'Nimadir notoʻgʻri ketdi. Birozdan keyin qayta urinib koʻring.',
  'error.network': 'Server bilan aloqa yoʻq. Internetni tekshirib, qayta urinib koʻring.',
  'error.rate_limited': 'Juda koʻp urinish. Bir daqiqadan keyin qayta urinib koʻring.',
  'error.household_limit': 'Koʻpi bilan 10 ta xonadon ochish mumkin.',
  'error.validation_failed': 'Maʼlumotlarni tekshiring.',
  'error.not_found': 'Topilmadi yoki sizda bu sahifaga ruxsat yoʻq.',
  'error.telegram_not_configured': 'Telegram bot hali sozlanmagan.',
  'error.user_blocked': 'Hisobingiz bloklangan.',

  'auth.failedTitle': 'Kirib boʻlmadi',
  'auth.failedBody': 'Telegram maʼlumotlarini tekshirib boʻlmadi. Ilovani yopib, bot orqali qayta oching.',
  'auth.close': 'Ilovani yopish',

  'login.title': 'Telegram orqali kirish',
  'login.subtitle': 'Parol kerak emas. Kirishni Telegram botimizda tasdiqlaysiz.',
  'login.start': 'Telegram orqali kirish',
  'login.creating': 'Havola tayyorlanmoqda…',
  'login.scanTitle': 'Telefoningiz kamerasi bilan skanerlang',
  'login.scanHint': 'Telegram ochiladi va bot uchta raqamdan birini tanlashni soʻraydi.',
  'login.openTelegram': 'Telegramʼda ochish',
  'login.sameDeviceHint': 'Telegram shu qurilmada boʻlsa, tugmani bosing.',
  'login.showQr': 'QR kodni koʻrsatish',
  'login.matchCodeLabel': 'Tasdiqlash raqami:',
  'login.matchHint': 'Shu raqamni eslab qoling va botda aynan uni tanlang.',
  'login.waiting': 'Tasdiqlash kutilmoqda',
  'login.expiresIn': 'Havola amal qiladi: {time}',
  'login.approved': 'Tasdiqlandi. Kirilmoqda…',
  'login.rejected': 'Kirish tasdiqlanmadi.',
  'login.rejectedHint':
    'Soʻrov Telegramʼda bekor qilingan yoki tanlangan raqam mos kelmagan. Yangi havola yangi raqam bilan keladi.',
  'login.expired': 'Havolaning muddati tugadi.',
  'login.expiredHint': 'Yangi havola oling — u yangi raqam bilan keladi.',
  'login.again': 'Yangi havola olish',
  'login.botMissingTitle': 'Kirish hozircha mavjud emas',
  'login.botMissingBody': 'Telegram bot hali sozlanmagan. Administrator uni ulagach, shu yerdan kirishingiz mumkin boʻladi.',
  'login.qrAlt': 'Kirish uchun QR kod',

  'dev.title': 'Dev kirish',
  'dev.badge': 'Faqat ishlab chiqish uchun',
  'dev.telegramId': 'Telegram ID',
  'dev.firstName': 'Ism',
  'dev.submit': 'Kirish',

  'onboarding.title': 'Xonadoningizni oching',
  'onboarding.body': 'Xonadon — oilaning umumiy byudjeti. Keyin unga oila aʼzolarini taklif qilasiz.',
  'household.new.title': 'Yangi xonadon',
  'household.form.name': 'Xonadon nomi',
  'household.form.namePlaceholder': 'Masalan: Karimovlar oilasi',
  'household.form.displayName': 'Sizning ismingiz',
  'household.form.displayNameHint': 'Xonadon aʼzolari sizni shu ism bilan koʻradi.',
  'household.form.nameRequired': 'Xonadon nomini kiriting.',
  'household.form.nameTooLong': 'Nom 80 belgidan oshmasin.',
  'household.form.displayNameTooLong': 'Ism 60 belgidan oshmasin.',
  'household.form.submit': 'Xonadonni ochish',
  'household.form.submitting': 'Ochilmoqda…',

  'home.greeting': 'Assalomu alaykum, {name}',
  'home.current': 'Joriy xonadon',
  'home.members': '{count} aʼzo',
  'home.yourRole': 'Rolingiz: {role}',
  'home.openHousehold': 'Aʼzolarni koʻrish',
  'home.switch': 'Boshqa xonadonlar',
  'home.select': '{name} xonadoniga oʻtish',
  'home.create': 'Yangi xonadon ochish',
  'home.nextPhase': 'Hisoblar, kirim va chiqimlar keyingi bosqichda shu yerda paydo boʻladi.',

  'household.title': 'Xonadon',
  'household.members': 'Aʼzolar',
  'household.me': 'siz',
  'household.virtual': 'virtual',
  'household.currency': 'Asosiy valyuta: {currency}',
  'household.timezone': 'Vaqt mintaqasi: {tz}',

  'role.owner': 'Boshliq',
  'role.adult': 'Toʻliq aʼzo',
  'role.child': 'Bola',
  'role.viewer': 'Kuzatuvchi',
  'role.proxy': 'Vakil',

  'nav.settings': 'Sozlamalar',

  'settings.title': 'Sozlamalar',
  'settings.profile': 'Profil',
  'settings.language': 'Til',
  'settings.languageHint': 'Hozircha toʻliq tarjima faqat oʻzbek (lotin) tilida.',
  'settings.timezone': 'Vaqt mintaqasi',
  'settings.timezoneDevice': 'Qurilmadagi: {tz}',
  'settings.logout': 'Chiqish',
  'settings.version': 'Versiya {version}',

  'locale.uz': 'Oʻzbekcha',
  'locale.uz-Cyrl': 'Ўзбекча',
  'locale.ru': 'Русский',

  'notFound.title': 'Sahifa topilmadi',
  'notFound.home': 'Bosh sahifaga qaytish',
} as const;
