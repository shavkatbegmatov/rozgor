# Roʻzgʻor — hozirgi holat va davom ettirish

Yangilangan: 2026-12-29.

Bu fayl ishni boshqa kompyuterda yoki yangi sessiyada (Claude Code, Gemini) davom ettirish uchun: nima
tayyor, nima sinalmagan, navbatda nima turibdi — eng qisqasi "Navbatdagi ish" boshidagi «Hozirgi nuqta». Qoidalar — [CLAUDE.md](../CLAUDE.md), reja —
[PLAN.md](PLAN.md), deploy — [DEPLOY.md](../DEPLOY.md). Holat oʻzgarganda shu fayl yangilanadi.

## Qisqacha

- 0–6 bosqichlar va baza uchun cheklangan rol `master`da (PR #1–#7, hammasi birlashtirilgan).
  Keyin hujjatlar va testlar (PR #8–#15), tungi zaxira (#16, #17) va 2026-11-17 kechasi yozilgan
  funksiyalar (#27, pastda).
- CI: backend testlari PostgreSQL 16 da, web testlari; `master`ga har push image'ni
  `ghcr.io/shavkatbegmatov/rozgor` ga yuklaydi (`latest` va `<commit sha>`) va prod'ga deploy qiladi.
  `master` CI'si yashil: 2026-12-06 da #35 (`ca2e9ef`) va undan keyin #34 deploy bilan (zaxira testlari
  PostgreSQL 16 va Ubuntu'dagi `psql`/`openssl` bilan oʻtadi). PR'da oʻtgan testlar `master`da qayta
  yurmaydi, faqat hujjat oʻzgargan commit'da CI umuman yurmaydi ("Repozitoriy holati").
- **GitHub Actions 2026-11-22 dan 1-dekabrgacha bloklangan edi** (hamma run runner'siz, bir zumda
  yiqilardi — PR CI ham, deploy ham yoʻq). 1-dekabrdan keyin (oylik kvota yangilangach) qayta ishladi
  (2026-12-06 da tekshirildi); shu kuni #35 (CI daqiqalarini tejash) va #34 (administrator paroli
  ilova muhitida turmaydi) birlashtirildi. Tafsilot — "Repozitoriy holati".
- **Prod'da ishlayapti** (2026-11-16 dan): https://rozgor.noesis.uz, bot **@rozgor_oila_bot**.
  `master`ga har push: testlar → image → Coolify deploy, toʻliq avtomatik (pastda, "Prod").
- **Tungi zaxira prod'da ishlayapti** (PR #16, 2026-11-17, versiya `6eb9816`): ilova har tun 03:00 da
  butun bazaning shifrlangan nusxasini egasining Telegram'iga yuboradi (`internal/backup`, migratsiya
  0008). `BACKUP_CHAT_ID` va `BACKUP_PASSPHRASE` Coolify'ga kiritildi va birinchi fayl egasiga yetib
  keldi (2026-11-17). Shu fayl parol bilan ochildi va lokal PostgreSQL 17 dagi boʻsh bazaga (sxema —
  ilovaning oʻsha versiyasidan) `psql` bilan toʻliq tiklandi: 31 jadval, har birida qatorlar soni fayl
  bilan bir xil; ikki yoqlama yozuv, 89 tashqi kalit va 27 ketma-ketlik toʻgʻri; hisob balanslari
  ilovada koʻringanlari bilan bir xil. Vaqtinchalik baza va ochiq fayl oʻchirildi. 49 MB dan katta
  nusxa boʻlaklarda keladi (PR #39; DEPLOY.md, "Nusxa boʻlaklarda kelgan boʻlsa") — haqiqiy
  Telegram'da hali bunday hajm boʻlmagan.
- **Real ishlatish boshlandi** (2026-11-16 kechqurundan): egasi brauzerdan bot orqali kirdi, xonadon
  ochdi, hisoblar va amallar kiritdi. Bazada endi haqiqiy maʼlumot bor.
- **2026-11-17 kechasi yozilgan funksiyalar prod'da** (2026-11-17 dan, versiya `1d8cabc`): gap
  (migratsiya 0009), sirli xarajat (0010), takrorlanuvchi choʻntak puli (0011), xonadonlararo kommunal
  (0012), chekdan summa va mahsulotlar (0013 — **standart holda oʻchiq**, haqiqiy chekda sinalmagan),
  oʻzbek kirill va rus tillari (0014 — mavjud foydalanuvchilar tili `uz` ga qaytarilgan), `.xlsx`
  eksport, PNG ikonkalar. Har biri alohida PR'da yozilib (#19–#26), mustaqil review'dan oʻtgan;
  `master`ga hammasi birga integratsiya PR #27 bilan bitta commit boʻlib kirgan. Deploydan keyin ilova
  ishga tushdi — 0009–0014 migratsiyalari prod bazasiga xatosiz qoʻllangan; sayt, manifest va PNG
  ikonkalar javob berdi. Real ishlatishda, haqiqiy Telegram'da va telefonda hech biri hali
  sinalmagan. Mahsulot qarorlari #19–#26 tavsiflarining "Egasi koʻrib chiqadi" boʻlimida (PR'lar
  yopilgan, tavsiflari GitHub'da turadi).
- **Standart nomlar yaratgan odamning tilida** (PR #29, migratsiya 0015) va **botdan sirli xarajat**
  (`/sirli 250 ming velosiped Aliga`, PR #30) 2026-11-22 kechasi prod'ga chiqdi (versiya `70aaeeb`). `/sirli` da
  matn tezkor yozuvdek tahlil qilinadi, lekin hech narsa yozilmaydi — xotiradagi qoralama va ochilish
  sanasi tugmalari ("1 hafta", "2 hafta", "1 oy", "3 oy", "Sanani yozish"); sana tanlanganda bitta
  muhrlangan xarajat yoziladi. Haqiqiy Telegram'da hali sinalmagan.
- **Unumdorlik lokalda oʻlchandi** (2026-11-23, pastda "Unumdorlik"): real hajmda byudjet katta zaxira
  bilan bajariladi; agregat hisobotlar tarix bilan sekinlashadi, lekin chegaraga yillar bor — kod
  oʻzgartirilmadi.
- **Ekspert rejim prod'da** (2026-12-08 dan, PR #44, versiya `7001a7f`): `/expert` — kompyuter
  ekrani uchun ish stoli, faqat boshliq va kattalarga. Tanlangan oraliqning
  (standart — oxirgi ikki oy, koʻpi bilan 400 kun) hamma amali bitta jadvalda: filtr, qidiruv,
  saralash, guruhlash, katakchada tahrir, ommaviy tuzatish, Excel'dan qoʻyish, dublikatlarni topish,
  boʻlish va birlashtirish, hisob qoldigʻini bank koʻchirmasi bilan solishtirish. Tuzatishlar
  qoralamada yigʻiladi (undo/redo) va bitta soʻrov bilan saqlanadi — hammasi yoki hech narsa.
  Serverda ikkita yangi endpoint (`applyTransactionBatch`, `getAccountStatement`) va
  `adjustAccountBalance`da `expectedBalanceMinor`; migratsiya yoʻq. Backend va web alohida mustaqil
  review'dan oʻtgan, topilmalari tuzatilgan; lokalda haqiqiy backend bilan brauzerda sinalgan
  (pastdagi jadval). Deploydan keyin tashqaridan tekshirildi: `/healthz` versiyasi, `/expert`
  sahifasi va ekspert rejim chunk'i yuklanadi. Kirgan holatda va real maʼlumotda hali sinalmagan.
  Qoidalar — CLAUDE.md, "Ekspert rejim".
- **Mavzu tanlagich prod'da** (2026-12-08 dan, PR #46, versiya `ace707d`): «Tizimdagidek /
  Yorugʻ / Qorongʻi» — «Sozlamalar» → «Mavzu» va ekspert rejimning «Koʻrinish» menyusida. Shu paytgacha
  ilova faqat tizim mavzusiga ergashardi: qorongʻi Windows'da yorugʻ koʻrinishni tanlab boʻlmasdi.
  Tanlov faqat shu qurilmada (`localStorage`, `rozgor.theme`), serverga yozilmaydi, chiqishda oʻchmaydi;
  Telegram Mini App'da oʻzgarish yoʻq (mavzu Telegram'niki, tanlagich koʻrinmaydi). Faqat web: API,
  migratsiya va backend oʻzgarishi yoʻq. Deploydan keyin tashqaridan tekshirildi: `/healthz` versiyasi,
  `/theme-boot.js` beriladi va service worker roʻyxatida, `index.html` uni chaqiradi, CSP oʻzgarmagan.
  Kirgan holatda, haqiqiy brauzer va telefonda hali koʻrilmagan (koʻrinmasa — `Ctrl+Shift+R`).
  Qoidalar — CLAUDE.md, "Mavzu".
- **Ekspert rejim: davr tanlagich prod'da** (2026-12-09 dan, PR #48, versiya `bf560ab`): tayyor
  davrlar (joriy, oʻtgan, oxirgi), ikki yillik kalendar (oy, chorak, butun yil), masshtab (kun / hafta /
  oy / chorak / yil), davr turiga qarab yuradigan ‹ ›, klaviatura (`Alt+P`, `Alt+PageUp` /
  `Alt+PageDown`). Faqat web. Deploydan keyin tashqaridan tekshirildi: `/healthz` versiyasi, `/` va
  `/expert` ochiladi. Kirgan holatda prod'da hali koʻrilmagan (koʻrinmasa — `Ctrl+Shift+R`). Bu —
  "tarixni tartibga keltirish" ishining birinchi qismi ("Navbatdagi ish", 3-band).
- **Nazorat nuqtalari va tekshiruv belgisi prod'da** (2026-12-09 dan, PR #49, versiya `6a565d9`): hisobga «shu
  paytda bankda shuncha edi» degan nuqta qoʻyiladi, ikki nuqta orasi alohida isbotlanadi (ilovadagi
  oʻzgarish = bankdagi oʻzgarish); teng chiqsa oraliq «Tekshirildi» deb belgilanadi va har qatorga ✓
  tushadi. Tekshirilgan qator baribir tahrirlanadi — oraliq «Buzilgan» boʻladi va aynan qaysi qator
  sababchi ekani koʻrsatiladi; qiymat joyiga qaytarilsa belgi oʻzi tiklanadi. Eski tarixni kiritish
  uchun boshlangʻich qoldiq ham shu yerdan koʻchiriladi. Backend (migratsiya 0018, yetti endpoint) va
  ekspert rejimdagi web. Deploydan keyin tashqaridan tekshirildi: `/healthz` versiyasi (ilova
  migratsiya 0018 bilan ishga tushdi), yangi endpoint joyida (kirmasdan `401`, yoʻq yoʻl — `404`).
  Kirgan holatda prod'da hali sinalmagan ("Haqiqiy muhitda sinalmagan").
  Qoidalar — CLAUDE.md, "Nazorat nuqtalari va tekshiruv belgisi". Ikkinchi qism.
- **Bank koʻchirmasi vositasi prod'da** (2026-12-09 dan, PR #50, versiya `83608b3`): ekspert rejimda
  bitta hisobning koʻchirmasi (Excel `.xlsx`, CSV yoki joylangan
  jadval) oʻqiladi, oʻz arifmetikasi tekshiriladi (qoldiq zanjiri) va ilovadagi amallar bilan ikki
  tomonlama solishtiriladi: «Mos», «Yangi», «Faqat ilovada», «Summasi farq qiladi». Yetishmagan
  qatorlar va vaqt/summa tuzatishlari qoralamaga tushadi, koʻchirmadagi qoldiqlardan nazorat nuqtalari
  taklif qilinadi. Faqat web: server va shartnoma oʻzgarmagan, yangi bogʻliqlik yoʻq. Bu — uchinchi
  qismning namunalarga bogʻliq boʻlmagan yarmi. Deploydan keyin tashqaridan tekshirildi: `/healthz`
  versiyasi, `/` va `/expert` ochiladi, koʻchirma dialogining boʻlagi beriladi va service worker
  roʻyxatida turibdi (ilovada koʻrinmasa — `Ctrl+Shift+R`). Qoidalar — CLAUDE.md, "Bank koʻchirmasi".
- **Birinchi haqiqiy bank fayli oʻqilmadi — tuzatish prod'da** (2026-12-09, PR #52, versiya
  `57a9b4e`). Fayl — egasining karta tarixi: `.xlsx`, toʻrt ustun — «Operatsiya turi · Summa · Xizmat ·
  Vaqt», 235 qator, yangisidan eskisiga, qoldiq ustunisiz; #50 versiyasida «Ustunlar» bosqichida hamma
  qator xato edi. Sabablar: sana va vaqt «Vaqt» nomli bitta ustunda (sarlavha nomiga qarab faqat vaqt
  deb olingan — sana ustuni topilmagan); yoʻnalish bank iboralarida («Покупка/Платеж (P2P отправка)»,
  «Пополнение счета» …), vosita esa faqat bir soʻzli qiymatlarni bilardi; «Xizmat» izoh deb
  tanilmagan. Tuzatilgan kod shu faylni lokalda toʻliq oʻqidi. Deploydan keyin tashqaridan tekshirildi:
  `/healthz` versiyasi, `/` va `/expert` ochiladi, koʻchirma dialogining yangi boʻlagi beriladi, service
  worker roʻyxatida turibdi va «Yoʻnalish soʻzlari» boʻlimini oʻz ichiga oladi. Egasi shu faylni prod'da
  qayta ochdi (2026-12-09): 235 qator oʻqildi va «Tekshiruv»ga yetdi — hammasi «Yangi» (shu davrda bu
  hisobning amallari ilovada yoʻq). Qoralamaga qoʻshilmadi: kamida 116 qator — kartadan kartaga P2P
  (qaysilari oʻz hisoblari orasida ekanini egasi biladi), vosita esa har qatorni xarajat yoki daromad
  qilardi (keyingi band).
- **Koʻchirma qatorini oʻtkazma qilib yozish — prod'da** (2026-12-09, PR #54, versiya `705740c`).
  Deploydan keyin tashqaridan tekshirildi: `/healthz` versiyasi, `/` va `/expert` ochiladi, koʻchirma
  dialogi va ekspert rejimning yangi boʻlaklari beriladi, service worker roʻyxatida turibdi va yangi
  matnlarni («Hisoblar orasida») oʻz ichiga oladi. Egasi hali prod'da sinamagan (ilovada eski koʻrinish
  chiqsa — `Ctrl+Shift+R`). «Yangi» roʻyxatidagi tanlagichda toifalardan
  oldin «Hisoblar orasida» guruhi: «Oʻtkazma → hisob» (chiqim) yoki «Oʻtkazma ← hisob» (kirim) — faol,
  koʻchirma hisobi bilan bir valyutadagi boshqa hisoblar. Faqat foydalanuvchi tanlaganda (qatorga yoki
  «Shu izohli hammasiga»), tarix va standart toifa oʻtkazma taklif qilmaydi. Qabul qiluvchi hisob
  boshqa aʼzoniki boʻlsa, nechta tasdiq soʻrovi kimga ketishi qatorlar qoralamaga tushishidan oldin
  aytiladi. Shu ishda: dialogning pastki paneli ostidan roʻyxat qatorlari koʻrinib turishi tuzatildi
  (egasining prod skrinshotida koʻringan). Qoidalar — CLAUDE.md, "Bank koʻchirmasi". Qarz berish va
  qaytarish (`debt_out` / `debt_in`) koʻchirmadan hali yozilmaydi — jadvalda qoʻlda.
- **Izoh qoidalari — prod'da** (2026-12-11, PR #56, versiya `bc6a166`). Deploydan keyin tashqaridan
  tekshirildi: `/healthz` versiyasi (ilova yangi versiyada sogʻlom koʻtarildi — migratsiyalar startda
  qoʻllanadi, demak 0019 ham), `/` va `/expert` ochiladi, `…/statement-rules` kirmasdan `401` beradi
  (deploydan oldin `404` edi), koʻchirma dialogi boʻlagi service worker roʻyxatida va yangi matnlar
  («Izoh qoidalari») ekspert rejim boʻlagida. Egasi hali prod'da sinamagan (ilovada eski koʻrinish
  chiqsa — `Ctrl+Shift+R`). Koʻchirmada bir marta qilingan tanlov («shu izohli chiqim — shu toifa» yoki
  «shu hisob bilan oʻtkazma») serverda xonadon kesimida saqlanadi va keyingi davr, karta va
  koʻchirmalarda oʻzi qoʻllanadi — uyda ham, ishxonada ham. Yaratish: qoʻlda tanlangan qator ostidagi
  «Qoida qilib saqlash» yoki «Izoh qoidalari» oynasi (roʻyxat, tahrir, oʻchirish; «aynan shu izoh» va
  «izohda bor» — ikkinchisi yozilayotganda shu koʻchirmaning nechta qatoriga mos kelishini koʻrsatadi).
  Qoida hech narsa yozmaydi: qatorlar baribir qoralamaga egasi bosganda tushadi. Oʻtkazma qoidasi bitta
  hisobning koʻchirmasiga bogʻlanadi, saqlashdan oldin ogohlantiradi va u bilan oʻtkazma boʻlgan qatorlar
  roʻyxat tepasida sanaladi. Birinchi marta server ham oʻzgardi: migratsiya 0019, toʻrtta endpoint
  (`…/statement-rules`, faqat boshliq va kattalar). Qoidalar — CLAUDE.md, "Bank koʻchirmasi".
- **Muntazam toʻlovlarni tarixdan topish — prod'da** (2026-12-12, PR #58, versiya `bbddb3c`). Deploydan
  keyin tashqaridan tekshirildi: `/healthz` versiyasi, `/expert` ochiladi, vositaning boʻlagi
  (`RecurringView`) service worker roʻyxatida va yangi matnlar ekspert rejim boʻlagida. Egasi hali
  prod'da sinamagan (ilovada eski koʻrinish chiqsa — `Ctrl+Shift+R`). Ekspert rejimda yangi vosita
  «Muntazam toʻlovlar»: yuklangan davrdan har oy yoki
  har hafta bir kunda qaytariladigan xarajat va daromadni (ijara, internet, obuna, maosh) topadi va
  bir bosishda takrorlanuvchi qoida («Muntazam toʻlovlar» sahifasidagi eslatma) yaratishni taklif
  qiladi: nom, summa (belgilangan yoki «har safar har xil»), kun, hisob, aʼzo, birinchi muddat —
  tarixdan, foydalanuvchi oʻzgartirib saqlaydi. Qoida pul yozmaydi, faqat eslatadi. Faqat web — server
  va shartnoma oʻzgarmagan. Sirli amal, kommunalga, qoidaga yoki qarzga bogʻlangan amal manba
  boʻlmaydi; yillik toʻlovlar topilmaydi. Qoidalar — CLAUDE.md, "Muntazam toʻlovlarni tarixdan topish".
- **Odatdagidan koʻp — prod'da** (2026-12-12, PR #59, versiya `e80ab53`). Deploydan keyin tashqaridan
  tekshirildi: `/healthz` versiyasi, `…/analytics/unusual` kirmasdan `401` beradi (deploydan oldin `404`),
  «Tahlil» boʻlagida yangi kalitlar, matn til boʻlagida. Egasi hali sinamagan. Oyning
  har xarajat toifasidagi sarfi oldingi uch oyning odatiy sarfi bilan solishtiriladi: «Tahlil» ekranida
  tanlangan oy uchun «Odatdagidan koʻp» boʻlimi (summa, «odatda …», «+44%», bosilsa — shu toifa va oy
  tarixi) va oylik hisobotda (bot, guruh ham) shu nomli boʻlim. Joriy oy kunma-kun (1–N kunlar)
  solishtiriladi; tarixi chala valyuta, bir martalik xarid va kichik summalar chiqmaydi, «Sirli xarajat»
  hech qachon. Shartnoma: yangi `GET …/analytics/unusual` (oʻqish — tahlil kabi, bola — `403`); hech
  narsa yozmaydi. Qoidalar — CLAUDE.md, "Odatdagidan koʻp".
- **Tez yozish — prod'da** (2026-12-13, PR #60, versiya `84ae088`). Deploydan keyin tashqaridan
  tekshirildi: `/healthz` versiyasi, `…/frequent-expenses` kirmasdan `401` beradi, forma boʻlagida
  endpoint va kalitlar, matn til boʻlagida. Egasi hali sinamagan. Yangi xarajat
  formasida summa ostida «Tez yozish» qatori: aʼzoning oʻzi oxirgi 90 kunda eng koʻp yozgan «toifa +
  hisob» juftlari (kamida 2 marta, koʻpi bilan 6 ta). Bosilsa toifa va hisob toʻladi, kursor summaga
  oʻtadi — faqat summa yoziladi. Summa va izoh taklif qilinmaydi. Tahrirda, bank xabari va chek
  qoralamasida, kommunal xizmatdan ochilgan toʻlovda, daromad va oʻtkazmada — yoʻq. Sirli xarajat,
  komissiya, kommunalga, takrorlanuvchi qoidaga, qarzga bogʻlangan va doira kommunal toʻlovi xarajati
  tugma boʻlmaydi. Shartnoma: yangi `GET …/frequent-expenses` (owner, adult, proxy va bola — oʻz
  hamyoni; viewer — `403`); hech narsa yozmaydi. Qoidalar — CLAUDE.md, "Tez yozish".
- **Byudjet taklifi (tarixdan) — prod'da** (2026-12-13, PR #61, versiya `af70589`). Deploydan keyin
  tashqaridan tekshirildi: `/healthz` versiyasi, `…/budgets/suggestions` kirmasdan `401` beradi, byudjet
  ekrani boʻlagida kalitlar, endpoint `api` boʻlagida, matn til boʻlagida. Egasi hali sinamagan. «Byudjet va limitlar» ekranida (joriy oy, owner va adult) «Tarixdan taklif» boʻlimi: oldingi
  uch butun oyning sarfidan har valyutaga umumiy limit va asosiy xarajat toifalariga limit — oʻrtacha,
  ikki muhim raqamgacha yuqoriga yaxlitlangan (3 352 000 → 3 400 000). Har qatorda belgi, uch oylik
  kichik ustunlar, «oʻrtacha …»; «Tanlanganlarni qoʻyish (N)» belgilanganlarini odatdagi `createBudget`
  bilan birma-bir yozadi, qalam — taklif bilan toʻldirilgan forma. Byudjet formasida ham «Oldingi 3 oyda
  oʻrtacha …» va «Taklif: …» tugmasi. Byudjeti bor kalit, tarixi chala valyuta, bir martalik va
  kichik (umumiyning < 3 %) toifa va «Sirli xarajat» taklif qilinmaydi. Shartnoma: yangi
  `GET …/budgets/suggestions` (owner, adult; qolganlari — `403`); hech narsa yozmaydi. Qoidalar —
  CLAUDE.md, "Byudjet taklifi (tarixdan)".
- **Bir xabarda bir nechta yozuv (bot) — prod'da** (2026-12-14, PR #63, versiya `0391db1`). Deploydan
  keyin tashqaridan tekshirildi: `/healthz` versiyasi. Egasi hali sinamagan (haqiqiy Telegram'da hali
  hech kim sinamagan). Shaxsiy chatga «non 5000 / sut 12000 / taksi 20000» kabi har biri yangi qatorda yozilgan
  xabar bitta roʻyxat boʻlib keladi: har qatorda summa, izoh, toifa (hisob — hammasida bir xil boʻlsa
  sarlavha ostida), «kecha», kommunal bogʻlanishi; «Hammasini yozish (N)», qatorni alohida ochib tuzatish
  uchun raqamli tugmalar va «Yopish» — bank xabarlari roʻyxati bilan bir xil. Bosilmaguncha hech narsa
  yozilmaydi, har qator bir marta yoziladi; oʻqilmagan qator koʻrsatiladi va yozilmaydi; bitta xabarda
  koʻpi bilan 25 qator. Server, shartnoma, baza va web oʻzgarmagan (faqat bot). Qoidalar — CLAUDE.md,
  "Bir xabarda bir nechta yozuv (bot)".
- **Kechki eslatma — prod'da** (2026-12-14, PR #64, versiya `cb8e072`). Deploydan keyin tashqaridan
  tekshirildi: `/healthz` versiyasi (ilova migratsiya 0020 bilan ishga tushdi), `/api/v1/me` kirmasdan
  `401` (GET va PATCH), sozlamalar boʻlagida `eveningReminderHour`, matnlar uz va ru boʻlaklarida.
  Egasi hali sinamagan; haqiqiy Telegram'da eslatma hali hech kimga kelmagan (hech kimda yoqilmagan). Aʼzo
  oʻzi tanlagan soatda (oʻz vaqt mintaqasida) shu kuni hech narsa yozmagan boʻlsa, bot shaxsiy chatga bitta
  qisqa eslatma yuboradi: qanday yozish, bir xabarda bir nechta yozuv, «🔕 Eslatmani oʻchirish» va ilovani
  ochish tugmalari. Standart holda oʻchiq. Yoqish — «Sozlamalar» → «Kechki eslatma» (soat 18–23) yoki botda
  `/eslatma` (`/reminder`). Shartnoma: `User.eveningReminderHour`, `updateMe` da shu maydon; migratsiya 0020
  (ustun va `transactions(created_by, created_at)` indeksi). Qoidalar — CLAUDE.md, "Kechki eslatma".
- **Yil yakuni — prod'da** (2026-12-14, PR #66, versiya `871097f`). Deploydan keyin tashqaridan
  tekshirildi: `/healthz` versiyasi, `…/analytics/year` kirmasdan `401` (yoʻq marshrut — `404`, yaʼni
  marshrut bor), asosiy bundle `YearScreen` boʻlagiga lokal build'dagi xesh bilan havola qiladi. Egasi
  hali sinamagan; birinchi yil hisoboti 2027-yil 1-yanvar 12:00 da keladi. «Tahlil» → «2026-yil
  yakuni» (bosh sahifada 15-dekabrdan 31-yanvargacha karta ham): har valyutada daromad, xarajat,
  jamgʻarilgani, oʻtgan yilning shu kunlari bilan solishtirish, 12 oylik diagramma, eng katta toifalar va
  xarajatlar, kim qancha. Botda `/yil` va `/yil 2025`; 1-yanvar 12:00 da oʻtgan yil hisoboti oylik hisobot
  boradigan joyga (guruh yoki boshliqlar). Shartnoma: `getYearSummary`; migratsiya yoʻq, yangi sozlama
  yoʻq. Qoidalar — CLAUDE.md, "Yil yakuni".
- **Oy oxiri prognozi — prod'da** (2026-12-14, PR #68, versiya `ff7ae2f`). Deploydan keyin tashqaridan
  tekshirildi: `/healthz` versiyasi, `…/budgets/forecast` kirmasdan `401`, asosiy bundle va
  `BudgetsScreen` boʻlagi lokal build'dagi xesh bilan bir xil. Egasi hali sinamagan. Bosh sahifadagi
  byudjet kartasida «Oy oxiriga ≈ X · limitdan ≈ Y oshadi / qoladi» va chiziqda prognozning xira davomi
  (limit boʻlmasa ham prognoz qatori); «Byudjet va limitlar»da «Oy oxiri prognozi» boʻlimi: sarflangani,
  surʼat boʻyicha qolgan kunlar, maʼlum toʻlovlar roʻyxati (takrorlanuvchi qoidalar va ochiq kommunal
  hisoblar, muddati oʻtgani belgilangan), bir martalik katta xarajatlar va surʼat qanday hisoblangani.
  Shartnoma: `getSpendingForecast`; migratsiya va yangi sozlama yoʻq. Kommunal toʻlov eslatmasining «hisob
  ochiqmi» soʻrovi prognoz bilan bitta SQL'ga (`OpenUtilityBills`) koʻchirildi — eslatma xulqi oʻzgarmagan
  (testlar). Qoidalar — CLAUDE.md, "Oy oxiri prognozi".
- **Oilaviy xarid roʻyxati — prod'da** (2026-12-14, PR #69, versiya `b428045`). Deploydan keyin
  tashqaridan tekshirildi: `/healthz` versiyasi, `…/shopping`, `…/shopping/items`, `…/shopping/record` va
  `…/shopping/clear` kirmasdan `401`, `/shopping` sahifasi `200`, asosiy bundle va `ShoppingScreen`
  boʻlagi lokal build'dagi xesh bilan bir xil. Egasi hali sinamagan. Xonadonning bitta umumiy roʻyxati: kim nima qoʻshgani, kim nimani olgani. «non, sut, tuxum» bitta
  yozuvda — uch narsa; bir xil narsa ikki marta qoʻshilmaydi (registr va tutuq belgisining shakli
  farqsiz). Olinganlar bitta bosishda bitta oddiy xarajat boʻlib yoziladi (summa, hisob, toifa — oxirgi
  xariddagidek yoki «Oziq-ovqat»; izoh — narsalar nomi) yoki xarajatsiz tozalanadi (bank xabari yoki chek
  bilan allaqachon yozilgan boʻlsa). «Tez-tez olinadi» takliflari — oxirgi 90 kundan. Web: «Xarid
  roʻyxati» ekrani (ochiq turganda 15 soniyada yangilanadi) va bosh sahifadagi karta. Bot: `/xarid`
  shaxsiy chatda va ulangan guruhda (belgilash tugmalari; yozish va tozalash — shaxsiy chatda).
  Shartnoma: `getShoppingList`, `addShoppingItems`, `updateShoppingItem`, `deleteShoppingItem`,
  `recordShopping`, `clearShoppingItems`; migratsiya 0021; yangi sozlama yoʻq. Qoidalar — CLAUDE.md,
  "Oilaviy xarid roʻyxati".
- **Amaldan keyingi qoldiq va uning holati — prod'da** (2026-12-16, PR #73, versiya `7b6278a`).
  Deploydan keyin tashqaridan tekshirildi: `/healthz` versiyasi `7b6278ae7e5a695b208242015fcafce7e8a8eda6`
  (`HTTP 200`), `PUT …/transactions/1/balances/1` kirmasdan `401`, yoʻq yoʻl `404`, `/expert` `200`.
  Har operatsiyadan keyin hisob qoldigʻi (`Transaction.balances`), avtomatik (`postings`dan hisoblash,
  bank SMS va CSV/XLSX koʻchirma `qoldiq` ustunidan `bank` manbasi bilan olish) yoki qoʻlda qoldiq
  kiritish, nazorat nuqtalari bilan uygʻun 1-bosishda tekshirish (`PUT …/balances/{accountId}`) va
  5 xil holat (`auto`, `matched`, `verified`, `mismatch`, `broken`).
  Web: `/expert` jadvalida doimiy «Qoldiq» ustuni (katakchada tahrirlash, Inspector kartasi va «Qoldiq holati»
  filtri), mobil `/history`, `/tx/new`, `/tx/:id` va `BankEntryScreen`; bot (`smart.go`, `bank_lists.go`);
  migratsiya `0022_transaction_balances.sql`.
  Mahalliy tekshiruvlar: `rozgor-api` (`go vet`, `go test -p 1 ./...`), `rozgor-web` (`typecheck`, `lint`,
  2018 ta test, boshlangʻich JS 144.7 KB gzip ≤ 150 KB) hamda yorugʻ va qorongʻi mavzularda brauzerda
  (`desktop` va `mobile`) koʻzdan kechirish oʻtgan. Real muhitda egasi hali sinamagan. Qoidalar —
  CLAUDE.md, "Amaldan keyingi qoldiq va uning holati".
- **Qarzga ishlamaydigan hisoblarda manfiy qoldiq ogohlantirishi (`Account.allowNegative`) — prod'da**
  (2026-12-16, PR #74, versiya `dbb71e0`). Deploydan keyin tashqaridan tekshirildi: `/healthz` versiyasi
  `dbb71e0cdec61f545f1f413e427ec80ed5841f32` (`HTTP 200`, migratsiya `0023_account_allow_negative.sql`
  bilan). `accounts.allow_negative` (standart `false` — «Qarzga ishlashi mumkin» / «Overdraft» belgisi
  `AccountCreate`/`AccountUpdate`/`Account` da). `!allowNegative` hisoblarda operatsiyadan keyingi qoldiq
  `< 0` boʻlsa saqlash bloklanmaydi, lekin qizil ogohlantirish chiqadi: `/expert` jadvalining «Qoldiq»
  ustunida va Inspektorda, tarix/bosh sahifadagi amal qatorlarida, hamda `/tx/new` va `/tx/:id`
  formalarida jonli overdraft ogohlantirishi. Ekspert rejimiga «Faqat manfiy qoldiq» (`negativeOnly`)
  filtri va faset sanogʻi qoʻshildi. Mahalliy tekshiruvlar: `rozgor-api` (`go vet`, `go test -p 1 ./...`,
  jumladan `TestAccountAllowNegativeLifecycle`), `rozgor-web` (`typecheck`, `lint`, 2021 ta test,
  `build` + `check-bundle` ≤ 150 KB gzip). Qoidalar — CLAUDE.md, "Amaldan keyingi qoldiq va uning holati".
- **PDF cheklarni oʻqish va bogʻlangan keshbek — prod'da** (2026-12-16, PR #75, versiya `2319f22`).
  Deploydan keyin tashqaridan tekshirildi: `/healthz` versiyasi `2319f221b5803bfd8d5f940a2872647e5e9581b1`
  (`HTTP 200`, migratsiya `0024_cashback_category.sql` bilan) va kirmasdan `POST .../bank-messages/parse-pdf`
  → `HTTP 401`. Telegram botga `.pdf` chek yuborilganda yoki veb-ilovada «Bank xabaridan» → «PDF chek yuklash»
  orqali sof Go PDF ajratuvchisi (`internal/smartentry/pdf.go`: `FlateDecode`, `ObjStm`, `ToUnicode`,
  jadval koordinatalari; ≤ 2 MiB, 20 bet, 4 MiB ochilgan oqim) matnni oʻqiydi va saqlamasdan qoralama tuzadi;
  ikki bosqichli dublikat tekshiruvi (`existingTransactionId` chek raqami boʻyicha + `possibleDuplicateId`
  ±5 daqiqa bir xil summa boʻyicha) ishlaydi. Xarajatda `cashbackMinor` + `cashbackAccountId` berilganda
  alohida «Keshbek» (`cashback`, 27-standart toifa) daromad amali `relatedId` bilan bogʻlanib yoziladi va
  asosiy xarajat oʻchirilsa birga oʻchadi (`child` uchun `403`, `secretUntil` da `422`). Mahalliy tekshiruvlar:
  `rozgor-api` (`go vet`, `go test -p 1 ./...`), `rozgor-web` (`typecheck`, `lint`, 2024 ta test, `build` +
  `check-bundle` ≤ 150 KB gzip).
- **PDF cheklar haqiqiy namunalarga moslandi — prod'da** (2026-12-22, PR #85, versiya `66c6c8d`; deploydan keyin
  tashqaridan: `/healthz` versiyasi, `parse-pdf` kirmasdan `401`). Egasining telefon yuklamalaridagi (repozitoriydan
  tashqarida) 89 ta chek lokalda oʻqib koʻrildi — toʻrtta bank ilovasining shakllari. Eski oʻquvchi 4 tasini
  oʻqimadi («Квитанция» shakli va yorligʻi ikki qatorga boʻlingan chek), 7 tasini teskari oʻqidi («Received
  date» soʻzi tufayli egasi joʻnatgan pul «daromad» boʻlib chiqardi), 63 tasida qabul qiluvchi oldida «FIO»
  qolardi va operatsiya raqami olinmasdi. Endi matni bor 86 tasining hammasi toʻgʻri: yoʻnalish, ikkala
  karta, ism, sana; raqami yozilganida operatsiya raqami ham (ikkitasi boʻsh fayl, bittasi rasm — matnsiz).
  Kartadan kartaga oʻtkazma chekida faqat qabul qiluvchi karta ilovadagi hisobniki boʻlsa — qoralama
  daromad boʻladi. Testlarda shakllar haqiqiy, maʼlumot oʻylab topilgan. Qoidalar — CLAUDE.md, "Amaldan
  keyingi qoldiq va uning holati" → «Chek — shakl, xabar emas». Botda va prod'da haqiqiy chek yuborib
  koʻrish egasining navbatida.
- **Oila boyligi — prod'da** (2026-12-21, PR #78, versiya `fa275f5`). Deploydan keyin tashqaridan
  tekshirildi: `/healthz` versiyasi, `…/analytics/net-worth` kirmasdan `401`, `/analytics/net-worth` sahifasi
  `200`. Egasi hali sinamagan. Har oy oxiridagi umumiy holat, har valyutada alohida: hisoblar qoldigʻi + bergan qarzlar −
  olgan qarzlar (arxivlangan, bola, gap va maqsad hisoblari ham; ichki qarzlar va ertangi sanali amallar
  kirmaydi). Web: «Tahlil» → «Oila boyligi» — bugungi holat va oʻzgarish (oʻtgan oy oxiriga va oynaning
  birinchi oyiga nisbatan), «≈ soʻmda» (oʻsha kungi Markaziy bank kursi), 6/12/24 oylik grafik, tanlangan
  oyning tarkibi (hisob turlari, bizga qaytariladigan va bizning qarzlarimiz). Bot: oylik hisobotda
  «💼 Oila boyligi» qatori (oy oxiridagi holat va oy davomidagi oʻzgarish, ochiq qarzlar qatori yonida).
  Shartnoma: `getNetWorth` va `NetWorth`, `NetWorthMonth`, `NetWorthPosition`; migratsiya va yangi sozlama
  yoʻq. Qoidalar — CLAUDE.md, "Oila boyligi".
- **Yaqin toʻlovlar — prod'da** (2026-12-21, PR #80, versiya `dd4931f`). Deploydan keyin tashqaridan
  tekshirildi: `/healthz` versiyasi, `…/upcoming` kirmasdan `401`, `/upcoming` sahifasi `200`. Egasi hali
  sinamagan. Bugundan 7 / 30 / 60 kun ichida
  muddati keladigan va muddati oʻtib hal qilinmagan majburiyatlar bitta roʻyxatda: takrorlanuvchi qoida (xarajat
  ham, daromad ham), kommunal hisob, tashqi qarzning toʻlov rejasi yoki muddati, choʻntak puli («ichki»), gap
  navbati (faqat owner, adult). Hech narsa yozmaydi — har qator oʻz ekraniga olib boradi. Web: bosh sahifadagi
  7 kunlik karta (eski «Yaqin toʻlovlar» boʻlimi oʻrnida) va «Yaqin toʻlovlar» ekrani (bosh sahifadan yoki
  «Sozlamalar» → «Rejalashtirish»). Shartnoma: `listUpcomingPayments` va `UpcomingPayments`, `UpcomingPayment`,
  `UpcomingCurrency`; migratsiya va yangi sozlama yoʻq; botda yoʻq. Qoidalar — CLAUDE.md, "Yaqin toʻlovlar".
- Haqiqiy muhitda tekshirilgani: deploy zanjiri, cheklangan baza roli, Telegram webhook va `/start`,
  RAM va image hajmi, brauzerdan bot orqali kirish, xonadon ochish va amal kiritish, zaxira faylining
  Telegram'ga yetib borishi, uni ochish va undan tiklash. Hali sinalmagani: Mini App, guruhlar, bank
  xabarlari, soliq cheki, telefondagi PWA — pastdagi jadval.

## Prod

Toʻliq qoʻllanma — [DEPLOY.md](../DEPLOY.md).

| Narsa | Qiymat |
|---|---|
| Sayt | https://rozgor.noesis.uz (Let's Encrypt, Traefik oʻzi yangilaydi) |
| Bot | @rozgor_oila_bot (egasining Telegram hisobida) |
| Coolify | https://coolify.noesis.uz — loyiha `rozgor` → `production` → resurs `rozgor` (Docker Compose, `infra/coolify/docker-compose.yml`). Server — Protektor va boshqa loyihalar bilan bir xil VPS (`170.168.6.82`) |
| DNS | Eskiz, `noesis.uz` zonasi: `rozgor` va `coolify` → A `170.168.6.82` |
| Deploy | CI `COOLIFY_WEBHOOK_URL` ni `COOLIFY_API_TOKEN` bilan chaqiradi; token faqat `deploy` huquqli va faqat `rozgor / production / rozgor` resursiga. Coolify'da Auto deploy: "Manual deployments only" |
| Sirlar | Coolify'da 7 ta (`DB_ADMIN_PASSWORD` — faqat baza konteyneri uchun, `DB_PASSWORD`, `TELEGRAM_BOT_TOKEN`, `TELEGRAM_WEBHOOK_SECRET`, `BACKUP_PASSPHRASE`; `PUBLIC_BASE_URL` va `BACKUP_CHAT_ID` sir emas), GitHub'da 2 ta secret va `DEPLOY_ENABLED=true`. Chatga ham, repoga ham yozilmagan; `DB_ADMIN_PASSWORD` va `BACKUP_PASSPHRASE` egasining parol menejerida turishi kerak — ikkinchisisiz zaxira nusxalari ochilmaydi |

Birinchi deploydagi oʻlchovlar (2026-11-16, ilova ishga tushganidan bir necha daqiqa keyin):

- RAM: `rozgor-app` **7,3 MiB** (limit 96), `rozgor-db` **24,7 MiB** (limit 160) — byudjet ichida;
- image **20,1 MB** (≤ 30 MB);
- rollar: `postgres|t`, `rozgor|f` — ilova superuser emas;
- `/healthz` versiyasi `master` commit'iga teng; bot `/start` ga javob berdi (webhook va uning siri ishlaydi);
- yangi commit bilan birinchi avtomatik deploy (PR #14): `/healthz` dagi `version` `d360720` → `c81ca28`
  ga oʻzgardi — Coolify 4.7.5 webhook orqali yangi image'ni tortadi (DEPLOY.md'dagi Coolify ≥ 4.6
  ogohlantirishi bu resurs uchun yopildi). Uzilish ~20 soniya.

Bilish kerak:

- Har deployda sayt taxminan 20–40 soniya `503` qaytaradi: Coolify compose resursida eski konteynerni
  toʻxtatib, keyin yangisini ishga tushiradi. Telegram yetkaza olmagan yangilanishlarni keyin qayta yuboradi.
- Coolify'ning eski manzili `http://170.168.6.82:8000` hali ochiq: boshqa loyihalarning GitHub App
  webhook'i va CI secret'lari unga qaraydi. Uni yopish — alohida ish: avval ularni
  `https://coolify.noesis.uz` ga oʻtkazish kerak.
- Coolify'da server "Attention required" holatida koʻrinadi, sababi hali koʻrilmagan; Roʻzgʻor
  deployiga taʼsir qilmadi.
- **GitHub Actions toʻxtashi mumkin** (2026-11-22 dan 1-dekabrgacha shunday boʻldi; 2026-12-12 da
  yana — PR #60, ertasi kuni egasi tuzatdi): joblar
  runner'siz, bir zumda, birorta qadamsiz `failure` boʻladi, annotatsiyada "recent account payments
  have failed or your spending limit needs to be increased". Kod xatosi emas — GitHub → Settings →
  Billing & plans (Actions daqiqalari yoki toʻlov). Shu paytda PR CI ham, deploy ham ishlamaydi; prod
  oxirgi deploy qilingan versiyada qoladi. Tuzatilgach run'ni qayta ishga tushirish: `gh run rerun <id>`.
- **Administrator paroli ilova konteynerida yoʻq:** compose uni faqat `DB_PROVISION_PASSWORD` dan
  beradi, u Coolify'da qoʻyilmagan. Prod roli 2026-11-16 dagi birinchi deploydan beri tayyor (har
  ishga tushishda tekshirilib kelgan), shuning uchun qoʻshimcha qadam kerak emas; ilova parolsiz ishga
  tushishda buni oʻzi tekshiradi (DEPLOY.md, "Baza rollari").

## Navbatdagi ish

Har kompyuterda boshlashdan oldin: `git switch master && git pull && git fetch --prune`, `gh pr list`
(boshqa joyda nima ochiq ekanini koʻrish uchun), kerak boʻlsa lokal bazani ishga tushirish (pastda,
"Yangi kompyuterda boshlash").

**Hozirgi nuqta** (2026-12-24). **Bot qoralamalari bazada — prod'da** (PR #89, versiya `189df7b`, migratsiya
`0026`): bank xabari qoralamasi 30 daqiqa oʻrniga 14 kun turadi va deploydan keyin ham saqlanadi. **Haqiqiy
Telegram'da sinaldi** (2026-12-24): forward qilingan xabarning «Saqlash» tugmasi uch soat va bir necha deploydan keyin
bosildi — bitta xarajat yozildi, xabarning oʻz vaqti bilan, tugma yoʻqoldi, tarixda ham bitta.
23-dekabrda egasining qarori bilan **repozitoriy public qilindi** (sabab va oqibatlari — "Repozitoriy
holati"): CI yana ishlayapti.

**2026-12-29: bank xabaridan oʻtkazma** (PR #108, prod'da — `b5bcbae`; migratsiya yoʻq). Shu paytgacha bot oʻtkazma yoza
olmasdi, oʻz kartalari orasidagi oʻtkazmaning ikki xabari esa bitta xarajat va bitta daromad boʻlib tushardi. Endi qoralama
bitta oʻtkazma boʻlib yoziladi: izoh qoidasi aytsa, ikkinchi kartaning xabari ham kelgan boʻlsa (shu summa, ≤ 2 daqiqa)
yoki «↔️ Oʻtkazma» bosilsa. «Hammasini yozish» juftni bitta amal qiladi; keyin kelgan ikkinchi xabar yozilgan oʻtkazmani
oʻxshash amal deb topadi. Web «Bank xabaridan» ham shunday ochiladi va turi almashtirilganda xabarning hisobi, yoʻnalishi va
bank qoldigʻi saqlanadi. Qoidalar — CLAUDE.md, "Bank xabari — oʻtkazma". Lokalda tekshirildi: Go testlari haqiqiy baza bilan,
web testlari va headless Edge soxta server bilan. Koʻrilmagan: haqiqiy Telegram va haqiqiy ikki kartaning xabarlari.

**2026-12-29: bank xabarining toifasi izoh qoidalari va tarixdan** (PR #106, prod'da — `c4d4672`; migratsiya yoʻq). Shu paytgacha bot va web
bank xabarida toifani faqat qoʻlda tanlab eslab qolingan ibora boʻyicha bilardi: koʻchirma vositasida saqlangan izoh
qoidalari va yozilgan amallar hisobga olinmasdi, «Hammasini yozish» esa notanish nomlarni «Boshqa xarajat»ga yozardi. Endi
tartib: ibora → izoh qoidasi → shu izohli oldingi amallar → kalit soʻzlar; qayerdan olingani qoralamada yoziladi. Qoida
bu oʻtkazma desa, bot va web hisob nomi bilan aytadi va «Hammasini yozish» uni xarajat qilib yozmaydi. Qoidalar —
CLAUDE.md, "Bank xabarining toifasi". Lokalda tekshirildi: Go testlari haqiqiy baza bilan (moslik, ustunlik, rollar, boshqa
xonadon, roʻyxatni yozish), web testlari va headless Edge soxta server bilan (yorugʻ va qorongʻi). Koʻrilmagan: haqiqiy
Telegram va egasining oʻz qoidalari hamda izohlarida taklif qanchalik toʻgʻri chiqishi.

**2026-12-29: yangi yil chegarasi mashq qilindi** (PR #104, prod'da — `9c06718`; migratsiya yoʻq). Birinchi yil hisoboti 2027-yil 1-yanvar 12:00 da
keladi, shuning uchun 30-dekabr – 4-yanvar oldindan yurgizildi: bot va rejalashtirgich yarim soatlik qadamlar bilan (shaxsiy
chat va guruh, uz va ru), Go va web testlarining hammasi 31-dekabr va 1-yanvarga surilgan soatda, web ekranlari ham
(headless Edge, soxta server). Tartib toʻgʻri: 09:00 oylik hisobot, 10:00 xonadon nusxasi, 12:00 yil yakuni — har biri bir
marta va toʻgʻri davr bilan. Sanaga bogʻliq xato topilmadi, ikkita kamchilik tuzatildi:
- oʻtgan yil faqat qisman kiritilgan boʻlsa (tarix hali toʻldirilyapti), hisobot «773% koʻp» derdi. Endi bunday yil bilan
  solishtirilmaydi va sababi aytiladi (`YearSummary.prevRecorded`; CLAUDE.md, "Yil yakuni");
- 1-yanvarda yil sahifasidagi davr «1-yanvar – 1-yanvar» edi, endi «1-yanvar».

1-yanvar tartibi doimiy test boʻlib qoldi (`TestDBNewYearsDay`). Prod'da tekshiriladigani: 1-yanvarda shu uchta xabar kelishi.

**2026-12-29: Eskiz uzilishi.** Ertalab Eskiz'ning DNS'i va VPS'i ishlamadi: sayt ochilmadi, PR #100 birlashtirildi, lekin
deploy qadami serverni topa olmay yiqildi (image ghcr'ga yuklangan edi). 11:44 da hammasi oʻzi tiklandi; yiqilgan run qayta
yurgizildi (`gh run rerun <id> --failed`) va prod `fdb0488` ga oʻtdi. Shunday holatda kodga tegilmaydi: server qaytishi
kutiladi, keyin shu buyruq.

**2026-12-29: server javob bermaganda ilova ishlayveradi** (PR #101, prod'da — `33a2607`; faqat web, migratsiya yoʻq). Uzilish koʻrsatgan kamchilik: ilova
faqat qurilmada internet yoʻqligini bilardi. Server oʻchganda qurilma "onlayn" boʻlib turadi, shuning uchun deploy paytida
(20–40 soniya, har safar) «Nimadir notoʻgʻri ketdi» chiqardi, oʻchgan VPS'da esa boʻsh ekran turardi va server qaytgach ham
oʻzi ochilmasdi. Endi «Server bilan aloqa yoʻq» sahifasi chiqadi, xarajat va daromad navbatga yoziladi, aloqa tiklangach
hammasi oʻzi davom etadi. Haqiqiy server, baza va service worker bilan (Edge) uch xil uzilishda oʻlchandi:

| Uzilish | Oldin | Endi |
|---|---|---|
| proksi `503` (deploy) | «Nimadir notoʻgʻri ketdi», oʻzi tiklanmaydi | sahifa 1 soniya ichida, server qaytgach 5–15 soniyada oʻzi ochiladi |
| server umuman jim (oʻchgan VPS) | boʻsh ekran, oʻzi tiklanmaydi | sahifa 8–14 soniyada, tiklanishi — yuqoridagidek |
| ulanish rad etiladi (domen, port) | «Internet yoʻq», oʻzi tiklanmaydi | toʻgʻri matn, tiklanishi — yuqoridagidek |

Uchalasida ham uzilish paytida yozilgan xarajat server qaytgach 2–4 soniyada, hech narsa bosmasdan, bir marta yozildi.
Oʻlchovdagi uzilish yarim daqiqadan qisqa edi; uzoq uzilishdan keyin ilova 30 soniyagacha kechikib sezadi (ekran qayta
ochilsa — darhol).
Shu PR'ning oʻz deployida prod ~15 soniya `503 text/html` (Coolify sahifasi) qaytardi — kod aynan shunday javobni uzilish
deb taniydi. Ilovaning oʻzi telefonda va haqiqiy deploy paytida hali koʻrilmagan. Qoidalar — CLAUDE.md, "Bolalar rejimi va aqlli kiritish" (PWA oflayn).

**2026-12-25: katta qoralama bitta «Saqlash» bilan yoziladi** (PR #100, prod'da 2026-12-29 dan — `fdb0488`; faqat web, migratsiya yoʻq). Bir yillik karta tarixi bir necha
yuzdan ikki mingtagacha qator beradi, bitta toʻplamga esa 500 tasi sigʻadi: shu paytgacha har 500 tasini «Keyingi qism»
bilan qoʻlda tanlab saqlash kerak edi. Endi bitta tasdiqdan keyin qismlar ketma-ket oʻzi yoziladi, tugmada nechtasi
yozilgani koʻrinadi; biror qism yozilmasa shu yerda toʻxtaydi, qolgani qoralamada qoladi. Yoʻl-yoʻlakay ikki xato
tuzatildi: xarajat va uning bogʻlangan keshbegi birga oʻchirilsa, server butun saqlashni rad etardi; yozuv uzunroq
boʻlganda yuqori paneldagi «Yangi qator» tugmasi qidiruv maydoni ostida qolardi. Lokalda haqiqiy server va baza bilan
sinaldi (oʻylab topilgan 1400 qator): yaratish, tahrirlash va oʻchirish har biri 3 qismda, har amal bir marta; 500 amalli
qism ~2 soniya (lokal kompyuterda; prod'da sekinroq boʻlishi mumkin, sigʻmasa qism ikkiga boʻlinadi). Qoidalar —
CLAUDE.md, "Ekspert rejim".

**2026-12-25: oʻz kartalari orasidagi oʻtkazmalar oʻzi topiladi** (PR #99, prod'da — `61b7a97`; faqat web, migratsiya yoʻq). Bank boti chatida hamma
karta bor, demak kartadan kartaga oʻtkazmaning ikkala tomoni ham bitta faylda. «Yangi» roʻyxati tepasida endi shunday
qatorlar soni va qaysi hisob bilan ekani chiqadi, bitta tugma ularni oʻtkazma deb belgilaydi. Izoh qoidasi bu ishni
qila olmasdi: bank bir xil xizmat nomini oddiy xarajatga ham yozadi. Egasining haqiqiy eksportida lokalda oʻlchandi
(faqat sonlar, hech narsa yozilmadi): hamma karta istalgan tartibda ketma-ket kiritilganda har yillik davrda har
oʻtkazma bir marta yozildi va har hisobning oʻzgarishi eksportdagi bilan teng chiqdi. Lokalda haqiqiy server va baza
bilan ham sinaldi (oʻylab topilgan uch kartali chat): birinchi karta saqlangach, ikkinchisida oʻsha qatorlar «Mos».
**Maʼlum cheklov:** komissiyasi summadan ushlangan oʻtkazmada ikki tomonning summasi har xil — u topilmaydi, qoʻlda
tanlanadi. Kartalarning oxirgi 4 raqami hisob sozlamasida yozilgan boʻlishi kerak.

**2026-12-25: koʻchirmada yoʻq amal oʻrniga qator qoʻshiladi** (PR #98, prod'da — `7faca22`; faqat web, migratsiya yoʻq). Bank boti hamma amal
haqida xabar yubormaydi; yetishmaganining summasi qoldiq zanjiridan aniq. Endi «Qoldiq zanjiri»da har shunday uzilish
yonida «Qator qoʻshish» (va hammasiga birdan) bor: qator «Yangi» roʻyxatiga tushadi, toifasini foydalanuvchi tanlaydi.
Bir-birini yopadigan ikki uzilish (kech kelgan xabar, qaytarilgan toʻlov) alohida taniladi va tegilmaydi. Egasining
haqiqiy eksportida lokalda oʻlchandi (faqat sonlar, hech narsa yozilmadi): uzilishlar oʻrniga qator qoʻyilib, qolgan
belgilar («chiqarish», «almashtirish») bosilganda har karta va har yillik davrda ilovaga yoziladigan hamma bank
qoldigʻi va hamma nazorat nuqtasi hisoblangani bilan teng chiqdi. Lokalda haqiqiy server va baza bilan ham sinaldi (oʻylab topilgan 50
qator): bitta yetishmagan amal qoʻshilgach «Farq bor»lar yoʻqoldi, joriy qoldiq bankdagidek. **Maʼlum cheklov:** bunday
qatorning vaqti taxminiy, summasi esa bir nechta amalning yigʻindisi boʻlishi mumkin.

**2026-12-25: eski tarix kiritilganda joriy qoldiq buzilmaydi** (PR #97, prod'da — `ee4f194`; faqat web, migratsiya yoʻq). Ikki toʻsiq haqiqiy
eksportda oʻlchab topildi: hisob ilovada tarixdan keyin ochilgani uchun eski qatorlar joriy qoldiqni ikki marta
suradi, zanjirda bitta uzilish boʻlsa nazorat nuqtalari umuman taklif qilinmas edi (uzilish esa deyarli har kartada
bor). Endi «Bank koʻchirmasi» boshlangʻich qoldiqni koʻchirma boshiga, bankning oʻsha paytdagi qoldigʻi bilan
koʻchirishni taklif qiladi, nazorat nuqtalari esa uzilishli koʻchirmada ham qoʻyiladi — uzilish faqat oʻz oraligʻida
farq koʻrsatadi. Lokalda haqiqiy server va baza bilan sinaldi (oʻylab topilgan 50 qator, bitta amal ataylab
tushirib qoldirilgan): uning oraligʻida aynan oʻsha summa farq chiqdi, keyingi oy teng.

**2026-12-25: koʻchirmaning yangi qatorlari izohlar boʻyicha jamlanadi** (PR #96, prod'da — `c4bf7fd`; faqat web, migratsiya yoʻq): «Yangi» roʻyxati
endi 40 qatordan boshlab izohlar boʻyicha ochiladi — har izoh bitta satr (nechta qator, jami, sanalar), bitta tanlov
hamma qatoriga toifa yoki oʻtkazma beradi, satrni ochib alohida qatorni oʻzgartirish mumkin, qoida ham shu yerdan
saqlanadi. Sabab — egasining haqiqiy eksportidagi oʻlchov (lokalda, faqat sonlar): bir yillik tarixda har xil izohlar
qatorlardan bir necha barobar kam, eng koʻp uchragan 40 tasi har kartada qatorlarning 80 foizidan koʻpini qamraydi.
Lokal tekshiruvlar va brauzer (soxta server, oʻylab topilgan 151 qator; yorugʻ va qorongʻi mavzu) oʻtdi. Qoidalar —
CLAUDE.md, "Bank koʻchirmasi". Haqiqiy tarixni qoʻshish hali egasida.

**2026-12-24: «Bank koʻchirmasi» HUMO Card boti chatining butun tarixini oʻqiydi** (PR #92 va #93, prod'da — `c5ef293`;
faqat web, migratsiya yoʻq): Telegram Desktop'dan chat JSON qilib eksport qilinadi va `result.json` vositada ochiladi.
Har karta alohida varaq, hisobning kartasi oʻzi tanlanadi, qolgani fayl koʻchirmasidagidek (zanjir, solishtirish,
qoralama). Shu kuni **egasining haqiqiy eksporti bilan sinaldi** (bir necha yillik, bir necha karta) va shunga
moslandi: yoʻnalishsiz «Karta hisobi oʻzgardi» xabari kirim boʻldi, ikki marta kelgan xabar bir marta olinadi, kech
kelgan xabarlar tartibi qoldiqlardan aniqlanadi. Oʻqilmagan xabarlar 254 tadan 7 taga (5 tasi — kunlik jamlanma, 2 tasi — eski
SMS shakli), zanjir uzilishlari 3,7 marta kamaydi; qolganlari — bot xabar yubormagan amallar. **Navbat egasida:**
`/expert` da shu faylni ochib, amallarni davrma-davr (≤ 400 kun) qoʻshish. Maqsad — 1-yanvardagi yil hisoboti,
prognoz va taklif toʻliqroq tarixga tayansin.

**2026-12-24: bot ham «Karta hisobi oʻzgardi» xabarini oʻqiydi** (PR #94, prod'da — `9a77c2e`; migratsiya yoʻq): shu paytgacha bunday xabar
forward qilinsa yoki koʻprikdan kelsa, qoralama chiqmasdi. Endi kirim qoralamasi chiqadi va unda yoʻnalishni bank
yozmagani aytiladi; ilovadagi «Bank xabaridan» ham shunday. Bank bitta kirim haqida ikkita xabar yuborgan boʻlsa,
roʻyxat bittasini yozadi. Egasining haqiqiy eksportidagi 247 ta shunday xabarning hammasi oʻqildi, boshqa birorta
xabar taxminga tushmadi (lokalda, faqat sonlar). Haqiqiy Telegram'da hali sinalmagan.

**2026-12-24: bitta xarajat ikki marta tushmasligi uchun himoya kuchaytirildi** (PR #91, prod'da — `f8e0832`; migratsiya yoʻq). Oʻxshash amal avval faqat
±5 daqiqa ichida qidirilardi va qoʻlda (odatda keyinroq) yozilgan xarajatni topmasdi, saqlashda esa qayta
qaralmasdi; «Hammasini yozish» roʻyxatida ogohlantirish umuman koʻrinmasdi. Endi amal kuni boshidan keyingi
24 soatgacha qidiriladi, botda «Saqlash» bosilganda qayta tekshiriladi, roʻyxatda bunday xabar ⚠️ bilan turadi va
oʻzi yozilmaydi (qoida — `internal/ledger/duplicate.go`). Koʻprik (`tools/tg-bridge`): bot hali tayyor
boʻlmaganda (deploydan keyingi soniyalar) kelgan xabar yoʻqolmaydi, qayta yuboriladi — koʻprik yangi kod bilan
qayta yigʻilishi kerak.

Undan oldin server va web kodi PR #85 dagidek edi; oraliqda faqat koʻprik (`tools/tg-bridge`, prod'ga kirmaydi) tuzatildi: server uzilganda bank xabari yoʻqolmaydi, `Dockerfile` Go 1.27 da. (PR #85 — PDF cheklar haqiqiy namunalarga moslandi; undan oldin eski `ui-ux-prototip` branch'idagi barcha qolgan funksiyalar 3 ta PR bilan toza koʻchirildi va `ui-ux-prototip` oʻchirildi: PR #84 `6e594b4` — HUMO batch/balans solishtirish, P2P oʻtkazma belgisi, shaxsiy ingest tokenlari `0025`, Telegram `DeliverBankDraft` va `tools/tg-bridge` MTProto koʻprik; PR #83 `da113e5` — 2 ustunli bosh sahifa, lazy `DesktopSidebar`, klaviatura yorliqlari, maxfiylik rejimi, rangli toifa belgilari, SVG donut, tarix tezkor filtrlari, skeleton yuklanish va sozlamalar plitka setkasi; PR #82 `a1786e3` — Soliq chek sahifasi matnini joylash, forma kalkulyatori, «Saqlash + Yana», nusxa olish va toast xabarnomalari; undan oldin #80 «Yaqin toʻlovlar», #78 «Oila boyligi», #77 texnik tozalash,
#75 «PDF cheklarni oʻqish va bogʻlangan keshbek», #74 «Account.allowNegative va manfiy qoldiq ogohlantirishlari», #73 «Amaldan keyingi qoldiq va uning holati», #70 «sqlc kodi
soʻrovlarga moslandi», #69 «Oilaviy xarid roʻyxati», #68 «Oy oxiri prognozi», #66 «Yil yakuni»). Boshqa ochiq PR yoʻq
(#43 — boshqa banklar rejasi — 2026-12-21 da yopildi, reja — shu boʻlimning 8-bandida). Ilgari taklif qilingan qulayliklarning hammasi prod'da (#56, #58, #59, #60, #61, #63, #64, #66, #68, #69, #78, #80);
egasi hech birini hali real sinamagan. Egasining koʻrsatmasi (2026-12-16): tayyor ishlar mahalliy
tekshiruvlardan keyin alohida soʻramasdan ham avtomatik commit, push, PR va `master`ga deploy
qilinadi (`CLAUDE.md`, "Deploy" va "Ish tartibi").

Navbat egasida —
3-banddagi real sinov: karta koʻchirmasini prod'da ochib, oʻz hisoblari
orasidagi qatorlarni «Oʻtkazma → hisob» qilib belgilash, takrorlanadigan izohlarni «Qoida qilib
saqlash» bilan eslab qoldirish, qoralamaga qoʻshish va saqlash; keyingi oy yoki boshqa kartaning
koʻchirmasida qoidalar oʻzi qoʻllanganini koʻrish.
Yordamchining keyingi ishi egasi nima olib kelishiga bogʻliq:

- real sinovda xato yoki noqulaylik chiqsa — avval shu holat oʻylab topilgan maʼlumot bilan testga
  aylantiriladi, keyin tuzatiladi (alohida tarmoq, PR);
- yangi bank fayli yoki matni kelsa — 3-bandning "namunalarga bogʻliq yarmi";
- PR #54 tavsifidagi "Egasi koʻrib chiqadi" qarorlari (N ta oʻtkazma — N ta tasdiq soʻrovi; gap hisobi
  ham sherik hisob boʻla olishi; valyutalararo oʻtkazma va qarz amallari koʻchirmadan yozilmasligi;
  izoh boʻyicha tanlovlar varaq almashganda qolishi) — egasi eʼtiroz bildirsagina oʻzgartiriladi.

Egasining haqiqiy koʻchirma fayli faqat uydagi kompyuterda (repozitoriyda yoʻq va boʻlmaydi): ishxonada
kerak boʻlsa, egasi uni bank ilovasidan qayta oladi. Kod faqat oʻylab topilgan namunalar bilan sinaladi.

1. **Zaxira parolini almashtirish:** 2026-11-17 da u ekran rasmida koʻrinib qolgan (DEPLOY.md, "Zaxira
   nusxa" → "Parolni almashtirish"). Yangi parol faqat egasining parol menejerida turadi — usiz nusxalar
   ochilmaydi. Har ertalab botdan yangi fayl kelayotganiga qarab turish.
2. **Ekspert rejim** (PR #44, prod'da 2026-12-08 dan): kompyuterdan bir marta oʻtkazish —
   «Sozlamalar» yoki «Tarix»dagi havola orqali (koʻrinmasa — `Ctrl+Shift+R`: PWA eski qobiqni
   keshlagan boʻlishi mumkin); haqiqiy bir-ikki oyni ochish, bir nechta amalni tuzatib saqlash,
   bitta kartani bank koʻchirmasi bilan solishtirish, bank jadvalidan nusxalangan qatorlarni qoʻyish.
   Birinchi katta saqlashdan oldin oʻsha kungi zaxira fayli kelganiga qarash: toʻplam bitta
   tranzaksiya va har oʻzgarish `audit_log`da turadi, lekin u koʻp amalni birdan oʻzgartiradi.
   Shu yerning oʻzida mavzu tanlagichni (PR #46) ham bir marta koʻrish: «Sozlamalar» → «Mavzu» va
   ekspert rejimning «Koʻrinish» menyusi — kompyuterda va telefon brauzerida (sahifa ochilganda
   miltillamasligi, telefonda brauzer panelining rangi).
3. **Tarixni tartibga keltirish — kodi prod'da, real sinov va importning ikkinchi yarmi qoldi**
   (egasining topshirigʻi, 2026-12-08; uch qism, har biri oʻz PR'ida). Egasi kompyuterdan bir marta
   oʻtkazadi (`/expert`, koʻrinmasa — `Ctrl+Shift+R`): davrni almashtirish; bitta kartaga bankdagi
   qoldiq bilan nazorat nuqtasi qoʻyish; birinchi haqiqiy koʻchirmani «Vositalar» → «Bank koʻchirmasi»
   orqali ochish. Birinchi katta saqlashdan oldin oʻsha kungi zaxira fayli kelganiga qarash. Qismlar:
   - *Davrlar* — prod'da 2026-12-09 dan, PR #48 (pastda, "Repozitoriy holati").
   - *Nazorat nuqtalari va tekshiruv belgisi* — prod'da 2026-12-09 dan, PR #49 (pastda, "Repozitoriy
     holati"). Model: hisob uchun «shu lahzada haqiqiy qoldiq shuncha edi» degan nuqta; ikki nuqta orasi
     alohida isbotlanadi (boshlangʻich + harakatlar = yakuniy), teng chiqsa oraliq qatorlariga belgi
     qoʻyiladi. Egasining tanlovi — yumshoq qoida: tekshirilgan qatorni oʻzgartirish mumkin, lekin
     summasi oʻzgarsa yoki u boshqa oraliqqa oʻtsa belgi oʻsha qatordan tushadi va davr «buzilgan»
     boʻladi; toifa va izoh belgiga taʼsir qilmaydi. Belgining holati yozishda emas, oʻqishda
     hisoblanadi (saqlangan nusxa × joriy maʼlumot). Ilovada «tasdiq» soʻzi oʻtkazmani qabul qilish
     uchun band — bu belgi «tekshirilgan» deb ataladi. Egasi koʻrib chiqadigan qaror: boshlangʻich
     qoldiqni keyin qoʻshish faqat toʻplam orqali — "toʻplam uchun alohida yozish yoʻli yoʻq"
     qoidasidan yagona istisno (CLAUDE.md).
   - *Karta tarixini import qilish* — ikki yarimga boʻlingan. Manbalar (egasining roʻyxati): Excel/CSV,
     PDF va ilova ekranidan nusxalangan matn, bank boti chatining Telegram eksporti, telefon ilovalari
     (Click, Payme, SQB, BRB, Uzum) skrinshotlari; hajmi — bir yildan koʻp tarix.
     - *Namunalarga bogʻliq boʻlmagan yarmi — prod'da 2026-12-09 dan*, PR #50 (pastda, "Repozitoriy
       holati"): «Bank koʻchirmasi» vositasi — `.xlsx`, CSV va joylangan jadvalni oʻqiydi, ustunlarni
       oʻzi taniydi (qoʻlda oʻzgartiriladi), koʻchirmaning oʻz arifmetikasini tekshiradi va ilova bilan
       ikki tomonlama solishtiradi; natija qoralamaga tushadi, qoldiqlardan nazorat nuqtalari taklif
       qilinadi. Bir yillik tarix — davrma-davr: vosita yuklangan davr ichidagi qatorlarni solishtiradi,
       qolganini oylar boʻyicha sanab koʻrsatadi va oʻsha davrga oʻtishni taklif qiladi (koʻchirma
       xotirada qoladi). Birinchi haqiqiy fayl 2026-12-09 da sinaldi va oʻqilmadi (yuqorida): tuzatish
       shu kuni prod'ga chiqdi (PR #52), faylning shakli (oʻylab topilgan maʼlumot bilan) testlarga
       qoʻshildi. Egasi shu faylni prod'da qayta ochdi: 235 qator oʻqildi, hammasi «Yangi». Kartadan
       kartaga oʻtkazmalarni xarajat qilmaslik uchun «Oʻtkazma → hisob» tanlovi yozildi va shu kuni
       prod'ga chiqdi (PR #54). **Navbat egasida:** oʻz hisoblari orasidagi qatorlarni oʻtkazma qilib
       belgilaydi («Izohlar boʻyicha» koʻrinishida, bitta tanlov bilan), qolganiga toifa tanlaydi, qoralamaga qoʻshib saqlaydi,
       keyin ikkinchi kartaning koʻchirmasida shu oʻtkazmalar «Mos» chiqishini koʻradi. Qabul qiluvchi
       hisob boshqa aʼzoniki boʻlsa, har oʻtkazma unga Telegram'da tasdiq soʻrovi yuboradi — dialog
       nechtaligini oldindan aytadi. Bu faylda qoldiq ustuni
       yoʻq — qoldiq zanjiri va nazorat nuqtasi takliflari qoldiqli koʻchirma (bank ilovasidagi toʻliq
       koʻchirma) kelganda sinaladi. Keyingi bank fayli kutilgandek oʻqilmasa — u ham namuna boʻladi.
     - *Bank boti chatining Telegram eksporti — yozildi va haqiqiy eksportga moslandi (2026-12-24;
       yuqorida, "Hozirgi nuqta").* Yoʻnalishsiz «Karta hisobi oʻzgardi» xabarini bot ham oʻqiydi.
     - *Qolgan manbalar — boshlanmagan*, haqiqiy namunalarni kutadi (egasi
       `D:\Projects\ROZGOR\namunalar` ga tashlaydi; repozitoriyga tushmaydi): har bank ilovasi ekranidan
       tanilgan matnni oʻqish, PDF koʻchirma (bitta amalli PDF *cheklar* 2026-12-22 da haqiqiy
       namunalarga moslandi — yuqorida), HTML koʻrinishidagi `.xls` (mahalliy banklar
       shunday saqlashi mumkin — hozir aniq xato bilan rad etiladi). Skrinshotlar boʻyicha egasining
       qarori: ilova rasmni oʻzi oʻqimaydi (OCR kutubxonasi ham, tashqi xizmat ham qoʻshilmaydi) — matn
       qurilmada tanib olinib, ilovaga qoʻyiladi; eski skrinshotlarni bir marta Claude Code oʻqib, CSV
       qilib beradi (kanonik sarlavhalar — CLAUDE.md, "Bank koʻchirmasi": shu CSV vositaga
       toʻgʻridan-toʻgʻri tushadi).
4. **Yangi funksiyalarni koʻrib chiqish va real sinash** (prod'da, PR #19–#26 tavsiflari): har PR'ning
   "Egasi koʻrib chiqadi" qarorlarini tasdiqlash yoki oʻzgartirish; har birini telefonda va haqiqiy
   Telegram'da bir marta oʻtkazish (gap — ikki xonadon bilan, kommunal — doiradagi ikki xonadon bilan,
   choʻntak puli — bola aʼzo bilan). Rus tarjimasini rus tilini biladigan kishi bir marta koʻrib chiqsin.
5. **Chek funksiyasi** (#22): soliq tizimi soʻrovlarni imzolaydi, imzosiz soʻrov rad etilishi kutiladi.
   Yoqishdan oldin bitta haqiqiy chek bilan sinash (`RECEIPT_FETCH_URL`, DEPLOY.md) yoki soliq
   qoʻmitasidan rasmiy ruxsat soʻrash; boʻlmasa oʻchiq qoladi.
6. Mini App'ni (botdagi menyu tugmasi) sinash; brauzerdan bot orqali kirish 2026-11-17 da ishladi.
7. Xonadon ochish, oila aʼzolarini taklif qilish, guruhga ulash — 1-bosqichning "oila bir hafta real
   ishlatadi" mezoni. Guruh ulangan boʻlsa, 1-dekabr 09:00 da birinchi oylik hisobot guruhga kelishi,
   10:00 da boshliqlarga xonadon nusxasi (JSON) kelishi kerak edi (4-bosqich mezoni) — kelganmi, egasi
   koʻrib shu faylga yozadi.
8. Bank xabarlari va soliq cheki haqiqiy namunalari (6-bosqich). HUMO Card boti shakllari #42 da
   qoʻshildi; endi uni haqiqiy Telegram'da sinash: bir nechta xabarni birdaniga forward qilish
   (bitta roʻyxat kelishi kerak) va bank botining balans javobini 15 daqiqa ichida yuborish. Boshqa
   banklar (Uzcard, Click, Payme …) va soliq cheki namunalari hali yoʻq — faqat PDF cheklar shakllari
   bor (2026-12-22, yuqorida). Boshqa banklar ishi
   (egasining tanlovi, 2026-12-07; avval qoralama PR #43 da turgan reja) namunalar kelganda yangi
   `master`dan ochiladigan tarmoqda:
   - Egasi Uzcard, Click, Payme va bank SMS'larining haqiqiy matnlarini yuboradi (ilovadan nusxa yoki
     skrinshot): xarid, tushum, oʻtkazma, bankomatdan yechish, rad etilgan amal, balans — har birining
     yonida qaysi bank yoki botdan ekani.
   - Har namuna `smartentry.ParseBank` (balans roʻyxati — `ParseBalances`) dan oʻtkaziladi va
     `bank_test.go` (`balances_test.go`) ga haqiqiy shakl sifatida qoʻshiladi, HUMO namunalari kabi.
     **Karta raqami, summa, ism, doʻkon va boshqa shaxsiy maʼlumot commit'dan oldin oʻzgartiriladi**;
     xom matn repoga ham, logga ham tushmaydi.
   - Oʻqilmagan shakl uchun qoidalar kengaytiriladi (`bank.go`, `bank_tables.go`); rad etilgan yoki
     bajarilmagan amal xabari — "amal emas" testlariga.
   - Keyin shu band, "Haqiqiy muhitda sinalmagan" jadvalidagi bank qatori va PLAN.md 6-qatori
     yangilanadi; toʻliq `go vet` va `go test`, PR.
9. Ixtiyoriy: Coolify'dagi server "Attention required" sababini koʻrish; eski `http://170.168.6.82:8000`
   manzilini yopish (avval boshqa loyihalarning GitHub App webhook'i va CI secret'larini
   `https://coolify.noesis.uz` ga oʻtkazib).

## Haqiqiy muhitda sinalmagan

| Nima | Hozirgacha qanday tekshirilgan | Qachon tekshiriladi |
|---|---|---|
| Telegram bot: Mini App `initData`, guruh xabarlari, rasm, tasdiqlash tugmalari | webhook va `/start` prod'da ishladi; qolgani faqat testlarda (soxta Telegram) | real ishlatishda |
| Bank xabarlarini tahlil qilish | HUMO Card botining toʻlov xabari va balans roʻyxati — haqiqiy xabar shaklida (2026-12-06, raqamlar oʻzgartirilgan, #42); boshqa banklar — oʻylab topilgan namunalar bilan. Koʻp xabarni birdaniga forward qilish va balansni solishtirish — haqiqiy baza bilan, soxta Telegram'da (webhook orqali) | haqiqiy Telegram'da forward qilib; boshqa banklarning xabar matnlari kelganda — `internal/smartentry` jadval testlariga qoʻshiladi |
| Bank PDF cheklari | toʻrt bank ilovasining 86 ta haqiqiy cheki lokalda oʻqildi (2026-12-22: yoʻnalish, ikkala karta, ism, sana toʻgʻri); testlarda shu shakllar oʻylab topilgan maʼlumot bilan, haqiqiy baza bilan — API va bot (soxta Telegram: joʻnatilgan pul «Chiqim», kelgani «Kirim») orqali; oddiy bank xabarlari (688 ta namuna) eski va yangi kodda bir xil oʻqilgan. Prod'da 2026-12-22 dan (PR #85) | botga yoki prod'dagi «PDF chek yuklash»ga haqiqiy chek yuborib |
| Bank boti chatining Telegram eksporti (2026-12-24) | egasining haqiqiy eksporti (15 MB) lokalda, faqat oʻquvchi va hisob-kitob modullari bilan: JSON tuzilishi, 2022-yildan beri hamma xabar shakli, qoldiq zanjiri; amalga yoziladigan hamma bank qoldigʻi ilovaning vaqt boʻyicha hisobiga teng (farqi 0 ta). Oʻylab topilgan eksport bilan — testlar va soxta server bilan brauzerda: varaq tanlash, solishtirish, ogohlantirishlar | prod'da haqiqiy fayl bilan: ilovadagi amallar bilan solishtirish, qoralamaga qoʻshish va saqlash; boshqa bank botlarining chati |
| Soliq cheki QR kodi | hujjatlar boʻyicha, haqiqiy chek skanerlanmagan | haqiqiy chek bilan |
| Bot qoralamalari bazada (`bot_drafts`, 2026-12-23) | lokalda: haqiqiy baza, soxta Telegram (webhook orqali) — xotira tozalangandan (qayta ishga tushish) va bir necha kundan keyin saqlash, ikki marta va bir vaqtda bosish, muddat, chegara, izolyatsiya (boshliq, boshqa aʼzo, begona xonadon, chiqib ketgan aʼzo), baza xatosi, arxivlangan hisob; migratsiya mavjud dev bazaga qoʻllandi. CI (PostgreSQL 16) yashil; prod'da 2026-12-23 dan (PR #89). **Haqiqiy Telegram'da** (2026-12-24): bitta xabar, uch soat va bir necha deploydan keyin «Saqlash» — bitta amal, vaqti toʻgʻri | bir nechta xabarning «Hammasini yozish» roʻyxati, bir necha kunlik qoralama, oʻxshash amal ogohlantirishi, «Karta hisobi oʻzgardi» xabari — real ishlatishda |
| Oʻxshash amal ogohlantirishi (2026-12-24) | haqiqiy baza, soxta Telegram: qoʻlda yozilgan xarajat keyinroq vaqt bilan, qoralama kutayotganda yozilgan amal, roʻyxat, soliq cheki, bir xil yoʻl haqi, izolyatsiya; web — soxta server bilan brauzerda | prod'da: xarajatni qoʻlda yozib, keyin shu toʻlovning bank xabarini forward qilib |
| Avto-yuborish: telefon tokeni va `tools/tg-bridge` koʻprigi | server prod'da (PR #84, 2026-12-21), egasi hali sinamagan. Koʻprik haqiqiy Telegram akkaunti bilan hech qachon yurgizilmagan: testlarda — soxta Telegram va soxta server, jonli oqim `gotd`ning oʻz boshqaruvchisi orqali (uzilishda tartib, qayta ishga tushish, oqim tashlab ketgan oraliq, rad etilgan xabar, bekor qilingan token). Docker image bu kompyuterda yigʻilmagan (Docker ishlamaydi); shu buyruq bilan Linux uchun yigʻilgan fayl WSL'da ishga tushdi | egasi koʻprikni oʻz akkaunti bilan ishga tushirganda |
| PWA: oʻrnatish, oflayn navbat, "ulashish" | kompyuter brauzerida | telefonda |
| Server javob bermaganda ishlash (2026-12-29) | lokalda: haqiqiy server, baza va service worker, uch xil uzilish (Edge) | telefonda, Telegram Mini App'da va prod'dagi deploy paytida |
| API p95 va yuklama ostidagi RAM | lokalda oʻlchangan (2026-11-23, pastda "Unumdorlik"): 3 yillik tarixda hamma endpoint p95 ≤ 18 ms, ilova xotirasi ≤ 31 MB; prod'da — faqat boʻsh holatdagi RAM (yuqorida) | prod'da, real ishlatishda |
| Gap, sirli xarajat, choʻntak puli, xonadonlararo kommunal (2026-11-17) | prod'da 2026-11-17 dan; lokal va CI testlarida (bot — soxta Telegram bilan), har biri mustaqil review'dan oʻtgan, birgalikda integratsiya PR #27 da sinalgan | real ishlatishda |
| Botdan sirli xarajat (`/sirli`) | prod'da 2026-11-23 dan (PR #30); lokal testlarda: haqiqiy baza va ledger, soxta Telegram (webhook orqali); qoralama, tugmalar, yozilgan sana, Toshkent yarim tunida sana, guruh ogohlantirishi va oylik hisobotda muhr | haqiqiy Telegram'da |
| Kirill va rus tillari | Go va TS transliteratsiyasi umumiy test vektorlari bilan, rus matnlari toʻliqligi testda; ona tilida soʻzlashuvchi koʻrmagan; `/til` va buyruqlar menyusi haqiqiy Telegram'da sinalmagan | real ishlatishda |
| Chekdan summa va mahsulotlar | faqat ochiq manbalardan tuzilgan oʻylab topilgan namunalar va soxta server bilan; haqiqiy soliq tizimiga birorta soʻrov yuborilmagan | yoqishdan oldin, haqiqiy chek bilan |
| `.xlsx` eksport, PNG ikonkalar | fayl shu kompyuterdagi Excel'da xatosiz ochildi; ikonkalar SVG bilan solishtirilgan | Google Sheets, telefon, iPhone'da "Uy ekraniga qoʻshish" |
| Ekspert rejim (`/expert`) | prod'da 2026-12-08 dan (tashqaridan: versiya, sahifa va chunk yuklanishi); qolgani lokalda. Go testlari haqiqiy baza bilan: toʻplam hammasi yoki hech narsa, versiya toʻqnashuvi, rollar va izolyatsiya, bir vaqtdagi toʻplamlar, vaqt va qulf chegarasi, hisob koʻchirmasi. Web testlari soxta server bilan. Haqiqiy backend bilan brauzerda (410 amalli sinov xonadoni): yuklash ~0,7 s, 371 amalli saqlash ~1,9 s, ikkinchi oynadan toʻqnashuv, boʻlish va birlashtirish, dublikatlar, jadvaldan qoʻyish, solishtirish va «Farqni toʻgʻrilash» (balans shu orada oʻzgarganda ham). Joylashuv 1280, 1920, 2560 va 3840 px kenglikda koʻrilgan — brauzer emulyatsiyasida, haqiqiy 2K/4K monitorda emas | prod'da, egasining haqiqiy maʼlumoti va monitorida. Faqat Chromium'da koʻrilgan: Firefox, Safari va ekran oʻquvchi bilan sinalmagan; prod VPS'da katta toʻplam vaqti oʻlchanmagan |
| Ekspert rejim: davr tanlagich | prod'da 2026-12-09 dan (tashqaridan: versiya, `/` va `/expert` ochilishi); qolgani lokalda: web testlari (birlik chegaralari, hafta dushanbadan, kabisa yili, UTC'dan farq qiladigan mintaqa, ‹ › va masshtab, eslab qolingan davr, yorliqlar uch tilda) va soxta server bilan brauzerda — tanlagich, kalendardan oʻtgan yil oyi, klaviatura, yorugʻ va qorongʻi mavzu. Ruscha va kirillcha yorliqlar brauzerda koʻrilmagan | real ishlatishda: egasining haqiqiy maʼlumoti bilan |
| Nazorat nuqtalari va tekshiruv belgisi | prod'da 2026-12-09 dan (tashqaridan: versiya, ilova migratsiya 0018 bilan ishga tushgani, yangi endpoint kirmasdan `401`); qolgani lokalda. Go testlari haqiqiy baza bilan: oraliq arifmetikasi, belgi holatlari (oʻzgargan, boshqa oraliqqa oʻtgan, oʻchirilgan, belgisiz; qaytarilganda tiklanishi), oraliqni yangi nuqta bilan boʻlish, rollar va izolyatsiya (bola hech narsa koʻrmaydi), qulf tartibi va bir vaqtdagi yozuvchilar, 20 000 amal chegarasi, boshlangʻich qoldiqni toʻplam bilan yaratish; mustaqil review'dan oʻtgan. Web testlari va soxta server bilan brauzerda: nuqta qoʻyish, «Teng», belgilash, tahrirdan keyin ogohlantirish, «Buzilgan» va sababchi qator, qaytarilganda tiklanish, oraliqni boʻlish, boshlangʻich qoldiq oynasi; yorugʻ va qorongʻi. Haqiqiy backend bilan brauzerda (yangi baza, 11 amalli sinov hisobi): migratsiya 0018 boʻsh bazaga qoʻllandi, nuqta qoʻyish, «Teng», belgilash, `Transaction.reconciled` va `Account.reconciledUntil`, boshlangʻich qoldiqni toʻplam bilan yaratish va shundan keyin «Buzilgan»; soʻrovlar 2–17 ms. Haqiqiy backendda koʻrilmagan: tahrirdan keyingi sababchi qator roʻyxati, oraliqni boʻlish, 20 000 chegarasi va `retry` (faqat testlarda va soxta serverda). Ruscha va kirillcha matnlar brauzerda koʻrilmagan; katta hisobda (oʻn minglab amal) oʻqish vaqti oʻlchanmagan — har oʻqishda hisobning butun tarixi SQL'da qayta yigʻiladi | prod'da, egasining haqiqiy koʻchirmasi bilan |
| Bank koʻchirmasi vositasi | prod'da 2026-12-09 dan (tashqaridan: versiya, `/` va `/expert` ochilishi, dialog boʻlagining berilishi); qolgani lokalda. **Haqiqiy bank fayli bilan — bitta** (2026-12-09, egasining karta tarixi `.xlsx`: toʻrt ustun, 235 qator, qoldiq ustunisiz): #50 versiyasi uni oʻqiy olmadi; tuzatilgan kod (PR #52, prod'da 2026-12-09 dan — tashqaridan: versiya, yangi dialog boʻlagining berilishi) uni lokalda toʻliq oʻqidi — 235 qator xatosiz, ustunlar oʻzi tanildi, tartib sanalardan aniqlandi, soniyalar saqlandi, olti xil operatsiya turining yoʻnalishi toʻgʻri (222 chiqim, 13 kirim); egasi uni prod'da ham ochdi (235 qator, hammasi «Yangi»); qoralamaga qoʻshish va saqlash haqiqiy maʼlumotda hali koʻrilmagan. Oʻtkazma tanlovi (PR #54, prod'da 2026-12-09 dan — tashqaridan: versiya, yangi boʻlaklar va matnlarning berilishi) — haqiqiy maʼlumotda sinalmagan: faqat lokalda, testlar va soxta server bilan brauzerda; haqiqiy serverda toʻplam bilan saqlash va tasdiq soʻrovlarining Telegram'ga yetishi koʻrilmagan. Izoh qoidalari — prod'da 2026-12-11 dan (PR #56; tashqaridan: versiya, marshrut borligi, boʻlaklar), egasi hali sinamagan; lokalda: Go testlari haqiqiy baza bilan (saqlash va qayta saqlash, bir vaqtdagi bir xil soʻrovlar, tekshiruvlar jadvali, rollar, izolyatsiya, RLS toʻgʻridan-toʻgʻri SQL bilan, chegara, zaxira nusxasi), web testlari soxta server bilan va haqiqiy backend bilan brauzerda (Chromium, yorugʻ va qorongʻi): toifa qoidasini qatordan saqlash, oʻtkazma qoidasi ogohlantirishi bilan, «izohda bor»ga tahrir va jonli koʻrik, oʻchirish, sahifa qayta yuklangach boshqa koʻchirmada qoidalarning oʻzi qoʻllanishi. PostgreSQL 16 da migratsiya 0019 va Go testlari CI'da oʻtdi (lokal — 17). Koʻrilmagan: prod'da kirgan holda qoida saqlash va qoʻllash, ruscha va kirillcha matnlar brauzerda, yuzlab qoidali xonadon, egasining haqiqiy izohlarida `noteKey` qanchalik toʻgʻri guruhlashi. Testlardagi hamma namuna oʻylab topilgan. Web testlari: oʻquvchilar (kodirovka, ajratgich, qoʻshtirnoq, `.xlsx` ichki tuzilishi, sana va son formatlari, chegaralar, buzilgan va rad etiladigan fayllar), sarlavha va ustunlarni tanish, qatorlarni oʻqish, qoldiq zanjiri, solishtirishning uch bosqichi, toifa taklifi, nazorat nuqtasi takliflari, dialog. Soxta server bilan brauzerda (Chromium): joylangan ruscha sarlavhali jadval — sarlavha qatori, zanjirdagi taʼsirsiz qator, «Mos» (oʻtkazma va komissiyasi guruhi bilan), «Yangi» va qoralamaga qoʻshish, vaqt va summa tuzatishi (jurnaldan ortga qaytarish bilan), ikki nazorat nuqtasi, saqlashdan keyin oraliq «Teng», fayldagi qator raqamlari (boʻsh qator bilan), «qamragan kunlar»; yorugʻ va qorongʻi mavzu; shu kompyuterdagi Excel (ruscha) yasagan haqiqiy `.xlsx` (ikki varaq, sana-vaqt katakchalari, formula qatori, ikkilik qoldiqli son) va windows-1251 kodirovkali `;` ajratgichli CSV fayl tanlash orqali oʻqildi. Koʻrilmagan: haqiqiy backend (oʻzgarish faqat web'da, yangi soʻrov yoʻq), Firefox va Safari (`DecompressionStream` yangi brauzerlarni talab qiladi), 20 000 qatorli fayl tezligi, davr almashganda dialogning qayta ochilishi (faqat testda), LibreOffice va Google Sheets saqlagan `.xlsx` | egasining birinchi haqiqiy koʻchirmasi bilan; bank fayli kutilgandek oʻqilmasa — namunasi `namunalar` papkasiga |
| Ekspert rejim: «Muntazam toʻlovlar» (tarixdan topish) | prod'da (PR #58, `bbddb3c`, 2026-12-12; tashqaridan: `/healthz` versiyasi, `/expert`, `RecurringView` boʻlagi service worker roʻyxatida), egasi hali sinamagan. Web testlari: aniqlash qoidalari jadval testlarida (oylik va haftalik seriya, oy oxiri va boshi, kech yoki oldin toʻlangan oy, doʻkon odati seriya emasligi, toʻxtagan obuna, sirli va bogʻlangan amallar chetda qolishi, mavjud qoida — kun boʻyicha ham, 20 000 qator), ilovaning oʻzida ikki test (forma → aniq soʻrov tanasi, mavjud qoida, «Bu emas», qisqa davr, qoidalar yuklanmasa). Haqiqiy backend bilan brauzerda (lokal baza, sinov xonadoni): oʻylab topilgan 45 qatorli koʻchirma koʻchirma vositasi orqali yozildi, vosita beshta seriya topdi — oylik ijara (1-kun), internet (5-kun, belgilangan summa), elektr (15-kun, «har safar har xil»), obuna (30/31-kunlar → «~1-kuni»), haftalik sport zal (dushanba); 2–3 martadan toʻlangan doʻkon xaridlari chiqmadi. Internet uchun qoida yaratildi (`POST …/recurring` → `201`, birinchi muddat 2027-01-05 — dekabr allaqachon toʻlangan), karta «Bunday muntazam toʻlov bor»ga oʻtdi; shu sinovda mavjud qoida kunsiz solishtirilgani uchun elektr kartasi ham «bor» deb koʻringan edi — tuzatildi va test qoʻshildi. «Qatorlarni koʻrsatish», «Bu emas», qisqa davr → «Oxirgi 12 oy», qorongʻi mavzu. Sinalmagan: haqiqiy oilaning tarixi (chegaralar — 3 oy, 75 %, ±7 kun, ×1,5 — faqat oʻylab topilgan maʼlumotda tanlangan) | real ishlatishda: egasining bir necha oylik tarixida — notoʻgʻri topilgan yoki topilmagan seriyalar chegaralarni tuzatish uchun |
| «Tez yozish» (yangi xarajat formasidagi tugmalar) | prod'da (PR #60, `84ae088`, 2026-12-13; tashqaridan: `/healthz`, endpoint `401`, forma boʻlagi va matnlar), egasi hali sinamagan. Go: qoida, oyna, tartib, har istisno (doira kommunal toʻlovi — doira paketida, doiradan chiqqandan keyin ham), ruxsatlar, bola, sirli xarajat; web: soxta server qoidasi, sof model, forma testlari. Haqiqiy backend bilan brauzerda (375 px, yorugʻ va qorongʻi): sinov xonadonida ikki tugma chiqdi, bosilganda toifa va hisob tanlandi, kursor summaga oʻtdi, saqlangach soni yangilandi, «Daromad»da boʻlim yoʻqoldi; sinovda lokal bazaga 45 000 soʻmlik sintetik xarajat qoʻshildi | koʻp tugmali gorizontal aylantirish (sinov xonadonida ikkitasi bor edi), Telegram Mini App, haqiqiy telefonda klaviaturaning ochilishi — egasi prod'da telefonidan xarajat yozganda |
| «Tarixdan taklif» (byudjet takliflari) | prod'da (PR #61, `af70589`, 2026-12-13; tashqaridan: `/healthz`, endpoint `401`, boʻlaklar va matn), egasi hali sinamagan. Go: qoida jadval testlarida (qamrov, uch oydan ikkitasi, 3 % chegarasi aynan va pastroq, valyutada 10 ta, tartib, manfiy oy, yaxlitlash — [0, 10^13] boʻylab ham, 10^13 dan oshgani), bazali testlar (ota va bola toifa birga, arxivlangan bola toifa sanaladi, arxivlangan asosiy toifa — taklif emas, lekin umumiyda; sirli xarajat faqat umumiyda; ikki valyuta; joriy oy va undan oldingilar oʻqilmaydi; Toshkent yarim tuni chegarasi; har oy qiymati haqiqiy byudjetning `spentMinor`iga teng), API (ruxsatlar, bola — `403`, sirli toifa hech kimga chiqmasligi). Web: model, soxta server qoidasi, ekran (boʻlim, oʻtgan oy, viewer, mavjud byudjet, belgisini olish va qoʻyish, `409 conflict` — oʻtkazib yuborish, `limit_reached` — toʻxtash, toʻldirilgan forma, formadagi tugma). Haqiqiy backend bilan brauzerda (lokal baza, sinov xonadoni, 375 px va keng ekran, yorugʻ va qorongʻi): boʻsh holatda uch taklif (umumiy 3 400 000, «Uy-roʻzgʻor» 3 100 000, «Oziq-ovqat» 300 000), qalam — toʻldirilgan forma, summa oʻzgartirilganda «Taklif: …» tugmasi, umumiy limitga oʻtganda maslahat almashdi; «Uy-roʻzgʻor» belgisi olinib ikkitasi qoʻyildi — aynan ikki `POST` (201) va bitta roʻyxat yangilanishi, «2 ta byudjet qoʻyildi»; oʻtgan oyda boʻlim yoʻq. Shu sinovda 375 px da nom va summa bir qatorda sigʻmasligi koʻrindi — summa nom ostiga oʻtkazildi; sinovda lokal bazaga ikkita byudjet qoʻshildi | haqiqiy oila tarixi (chegaralar — 3 oy, 2 oy, 3 %, 10 ta, yaxlitlash — faqat oʻylab topilgan maʼlumotda tanlangan), Telegram Mini App — egasi prod'da oʻz tarixi bilan «Byudjet va limitlar»ni ochganda |
| Kechki eslatma | prod'da (PR #64, `cb8e072`, 2026-12-14; tashqaridan: `/healthz`, migratsiya 0020, `/api/v1/me` `401`, boʻlaklar va matnlar), egasi hali sinamagan; qolgani lokalda. Go: `EveningFire` jadvali (oyna boshi va oxiri, yarim tunda kesilish, boshqa mintaqa); navbat va yuborish haqiqiy baza bilan — soat kelmaguncha yoʻq, oynada bitta, qayta yurganda ikkinchisi yoʻq, oyna oʻtgach yoʻq; navbatga qoʻyilgandan keyin yozgan (shu yoki boshqa xonadonda) — tashlanadi, faqat kecha yozgan — oladi; soat oʻzgartirilsa yoki oʻchirilsa, bloklansa, aʼzolik viewer boʻlsa yoki chiqib ketsa, oyna oʻtib kun tugasa — tashlanadi; bola oladi; standart xonadon va zaxira tanlovi (viewer, arxivlangan xonadon, xonadonsiz — hech narsa); boshqa mintaqa (Nyu-York); API — 0, 23, null, `422` (−1, 24), `400` (matn, kasr), hamma rol, faqat oʻz qatori (RLS); baza −1 va 24 ni rad etadi; bot — xabar uch tilda, `/eslatma` koʻrinishi va tugmalari, begona yoki buzilgan tugma, eslatmadan oʻchirish; zaxira nusxasi yangi ustun bilan. Web testlari va soxta server bilan brauzerda (yorugʻ va qorongʻi, uz va ru): yoqish → 21:00, soat almashtirish, oʻchirish | haqiqiy Telegram'da: egasi oʻziga soat qoʻyib, oʻsha kuni hech narsa yozmaganda eslatma kelishi va yozganda kelmasligi; prod'da indeks qoʻshilgandan keyin rejalashtirgich soʻrovining vaqti |
| Oila boyligi | prod'da (PR #78, `fa275f5`, 2026-12-21; tashqaridan: `/healthz`, endpoint `401`, sahifa `200`), egasi hali sinamagan; qolgani lokalda. **Haqiqiy backend bilan sinaldi** (lokal baza): 8 oylik sinov xonadoni — daromad, xarajat, hisoblar orasidagi oʻtkazma, dollar hisobi, bergan qarz (hisobdan, 3 mln) va eski olgan qarz (5 mln): oʻtkazma va qarz berish umumiy holatni oʻzgartirmadi (pul hisobdan talabga oʻtdi), eski qarz kamaytirdi, joriy nuqta hisoblar roʻyxatidagi qoldiqqa teng; ekran shu maʼlumot bilan brauzerda ochildi (`…/analytics/net-worth?months=12` `200`). Go: sof qoida (oyna, oy chegaralari, oynadan oldingi tarix, valyuta tartibi va nol valyutani tashlash, `byType` yigʻindisi, ortiqcha qaytarilgan qarz, 1 va 24 oy, kurslar), bazali testlar (oʻtkazma va valyutalararo oʻtkazma, `debt_out`/`debt_in`/`debt_charge`/`debt_opening`, arxivlangan hisob, bola hamyoni, sirli xarajat, ertangi sana, Toshkent vaqtida oy oxiri 23:30 va keyingi kun 00:30, kurs kuni, rollar — viewer va proxy `200`, bola `403`, begona `404`, `months` validatsiyasi); bot — hisobot qatori uz va ru, oʻzgarish ishorasi, valyutasiz holat. Tezlik (lokal, 60 ming amalli xonadon): 12 oy — p95 ≈ 28 ms, 24 oy — 46–50 ms. Web: model, soxta server va ekran testlari; soxta server bilan brauzerda keng va tor ekran, yorugʻ va qorongʻi, 6/12/24 oy, oy tanlash. Bot Telegram'da sinalmagan; «≈ soʻmda» lokalda kurssiz (faqat testlarda) | prod'da: egasining haqiqiy hisoblari va qarzlari bilan — joriy holat hisoblar roʻyxati va qarzlar bilan mosmi; 1-yanvardagi oylik hisobotdagi qator |
| Yaqin toʻlovlar | prod'da (PR #80, `dd4931f`, 2026-12-21; tashqaridan: `/healthz`, endpoint `401`, sahifa `200`), egasi hali sinamagan; qolgani lokalda. Go: sof qoida (oyna 1/30/62 kun va toʻrt oy, sanalar sonini yopiq formula bilan sanash — 1900-yilgacha, takrorlanuvchi qoida, kommunal, qarz rejasining 14 holati: erta, kech va qisman toʻlov, oxirgi kichik toʻlov, reja sanasi bugun, ertangi sanali toʻlov, `lent`; faqat muddatli qarz, choʻntak puli, gap, tartib, 200 qator va `more`, yigʻindilar), bazali `TestUpcoming` (hamma manba haqiqiy qatorlarda; owner va adult gap qatorlarini koʻradi, viewer va proxy — yoʻq; bola `403`, begona `404`, `days` validatsiyasi). Tezlik (lokal; 32 ming amal, 50 qoida, 20 xizmat, 30 qarz, 3 gap): 30 kun p95 ≈ 20 ms, 62 kun ≈ 22 ms. Web: model, soxta server, ekran va karta testlari; soxta server bilan brauzerda bosh sahifa kartasi, 7/30/60 kun, keng va 375 px, yorugʻ va qorongʻi, qator havolalari (gap ekrani ham). Haqiqiy backend bilan brauzerda koʻrilmagan (HTTP testlari bor) | prod'da: egasining haqiqiy qoidalari, kommunal xizmatlari va qarzlari bilan — roʻyxat toʻgʻrimi, toʻlangan narsa chiqib qolmayaptimi (ayniqsa qarz rejasi) |
| Oilaviy xarid roʻyxati | prod'da (PR #69, `b428045`, 2026-12-14; tashqaridan: `/healthz`, toʻrt endpoint `401`, `/shopping` `200`, bundle xeshlari), egasi hali sinamagan; qolgani lokalda. **Haqiqiy backend bilan brauzerda sinaldi** (lokal baza, migratsiya 0021 ishga tushishda qoʻllandi): qoʻshish («non, sut 2,5%; tuxum / yogʻ, Non» — 4 ta narsa, «Non» takror emas, «2,5» boʻlinmadi), ikkitasini «olindi» deb belgilash, «Xarajat qilib yozish» — 38 000 soʻmlik `expense` (toifa «Oziq-ovqat», izoh «non, tuxum», hisob standart), narsalar roʻyxatdan ketdi; bosh sahifa kartasi. Go: normallash va takror, 200 chegarasi, belgilash (birinchi olgan qoladi), nomni oʻzgartirish takrori, tugagan narsaga `404`, yozish (maydonlar, izoh va uning 500 belgilik kesimi, olinmaganni olindi qilish), ledger tekshiruvlari (arxivlangan hisob, daromad toifasi, begona hisob), `items_changed` (boshqa aʼzo yozgan, tozalagan, oʻchirgan), `clientId` takrori `200`, amal oʻchirilsa narsa tugaganicha qoladi, tozalash, takliflar (chegara, 90 kun, tartib, 12 ta), tozalovchi, rollar (viewer faqat oʻqiydi, proxy yozadi, bola — oltita amalda `403`, begona — `404`), bir paytdagi ikki yozishdan bittasi; bot — fake va bazali testlar (shaxsiy chat, guruh, tugmalar, qoralama). Web: model, soxta server va ekran testlari; soxta server bilan brauzerda keng va tor ekran, yorugʻ va qorongʻi (web agenti). Bot Telegram'da sinalmagan, haqiqiy backend bilan ekranning koʻrinishi koʻz bilan koʻrilmagan (ilova oynasi yopiq edi — faqat sahifa matni va soʻrovlar) | prod'da: egasi oilasi bilan bitta roʻyxatni ikki telefondan ishlatganda — bir-birining belgisi 15 soniyada koʻrinishi; botda `/xarid` shaxsiy chatda va guruhda, «🧾 Yozish» qoralamasi |
| Oy oxiri prognozi | prod'da (PR #68, `ff7ae2f`, 2026-12-14; tashqaridan: `/healthz`, `…/budgets/forecast` `401`, bundle xeshlari), egasi hali sinamagan; qolgani lokalda. Go: sof qoida (tarix va oy asosi, 13/14 kunlik va 6/7-kun chegaralari, 19/20 namunada p90, bir martalik, rejali va kelgusi sanali xarajat, yaxlitlash, oyning oxirgi kuni, juda katta summalar, toʻlovlar tartibi va 10 ta chegarasi, valyutalar), bazada: `spentMinor` umumiy limitnikiga teng (muhrlangan sirli va kelgusi sanali xarajat bilan), haftalik, muddati oʻtgan, toʻlangan, toʻxtatilgan va arxivlangan qoidalar, summasiz qoida, kommunal hisobning ochiq, toʻlangan, doiradan tasdiqlangan va qoida bogʻlangan holatlari, vaqt mintaqasi chegaralari, ruxsatlar (viewer, proxy `200`, bola `403`, begona `404`); kommunal eslatma testlari umumiy soʻrov bilan. Web testlari va soxta server bilan brauzerda (keng ekran va 375 px, yorugʻ va qorongʻi, uz va ru): bosh sahifa qatori va chiziq, byudjet ekranidagi boʻlim; shu sinovda tuzatildi — byudjet ekranida chiziqning sarflangan qismi prognoz oshganda ham qizil boʻlardi (endi faqat sarflanganning oʻzi limitdan oshsa), tor ekranda «limitdan ≈ … oshadi» summa ichidan boʻlinardi. Haqiqiy backend bilan brauzerda koʻrilmagan (faqat Go API testlari) | prod'da: egasi oʻz maʼlumoti bilan bosh sahifa va «Byudjet va limitlar»ni ochganda — prognoz oy oxirida haqiqiy sarfga qanchalik yaqin chiqqani (1-yanvarda dekabr bilan solishtirish) |
| Yil yakuni | prod'da (PR #66, `871097f`, 2026-12-14; tashqaridan: `/healthz`, `…/analytics/year` `401`, ekran boʻlagi), egasi hali sinamagan; qolgani lokalda. Go: davr va oʻtgan yilning shu kunlari (29-fevral), oylar har doim 12 ta, ichki toifaning ota toifasiga qoʻshilishi, sirli xarajat (jamida bor, toifa va eng katta xarajatlarda yoʻq, ochilgach oddiy), valyutalar alohida, ertangi sanali amal kirmasligi, tartib va chegaralar, `422` (kelajakdagi yil, 1999, son emas), ruxsatlar (bola — `403`, viewer va proxy — `200`, begona xonadon — `404`); rejalashtirgich — 1-yanvar 12:00 oynasi, guruh yoki boshliqlar, guruh ololmasa boshliqlarga, amalsiz yil, bir martalik kalit; bot — `/yil` shaxsiy chatda va guruhda, `/yil 2025`, notoʻgʻri yil, bola, xabar uch tilda va bitta xabarga sigʻishi. Web testlari va soxta server bilan brauzerda (keng ekran va 375 px, yorugʻ va qorongʻi, uz va ru): yil tanlagich (2025 ga oʻtish), jami va jamgʻarma, oʻzgarish belgilari, 12 oy, toifalar, eng katta xarajatlar, aʼzolar; shu sinovda daromadsiz valyutada «+0 $» va «Xarajat daromaddan koʻp» chiqqani koʻrindi — botdagidek, daromadi yoʻq valyutada jamgʻarma qatori koʻrsatilmaydigan qilindi; oy nomi gap ichida kichik harf bilan. Haqiqiy backend bilan brauzerda koʻrilmagan (faqat Go API testlari), bosh sahifa kartasi brauzerda koʻrilmagan (sinov kuni 14-dekabr — karta 15-dekabrdan; testda tekshirilgan) | prod'da: egasi «Tahlil» → «2026-yil yakuni»ni oʻz maʼlumoti bilan ochganda; 2027-yil 1-yanvar 12:00 da guruhga (yoki boshliqlarga) kelgan yil hisoboti |
| Bir xabarda bir nechta yozuv (bot) | prod'da (PR #63, `0391db1`, 2026-12-14; tashqaridan: `/healthz` versiyasi), egasi hali sinamagan; qolgani lokalda. Go: qatorlarga ajratish jadval va fuzz testlarida (CRLF, boʻsh va belgili qatorlar, bitta summali qator + izoh qatori — bitta yozuv, oʻqilmagan qator, 25 dan ortigʻi, daromad, «kecha»); bot — soxta ledger va haqiqiy baza bilan: uch qatorli xabar → bitta roʻyxat, hech narsa yozilmagan; «Hammasini yozish» — aynan uchta amal, har biri oʻz `clientId`si, izohi, toifasi va hisobi bilan; ikkinchi bosish va qayta kelgan xabar — yangi yozuv yoʻq; oʻqilmagan qator yozilmaydi; viewer — rad; bola — faqat oʻz hamyoni, iborasiz va bogʻlanishsiz; kommunal bogʻlanishi bitta yozuvdagidek; qatorni ochib toifani almashtirib saqlash — ibora oʻrganiladi, roʻyxat keyin uni «avval yozilgan» deydi; eng uzun roʻyxat bitta xabarga sigʻadi (uch tilda); izoh matni logga tushmaydi; bank roʻyxati chiqishi oʻzgarmagan | haqiqiy Telegram'da: egasi botga bir nechta qatorli xabar yuborganda (Telegram ilovasida qator tashlash — Shift+Enter yoki telefonda yangi qator) |
| «Odatdagidan koʻp» (tahlil ekrani va oylik hisobot) | prod'da (PR #59, `e80ab53`, 2026-12-12; tashqaridan: `/healthz`, endpoint `401`, boʻlak va matnlar), egasi hali sinamagan. Go: qoida jadval testlarida (30 % va 5 % chegarasi, uch oydan ikkitasi, qamrov, yaxlitlash, valyutada 5 tadan ortigʻi, toʻlib ketish), bazali testlar (oʻtgan va joriy oy, kelajakdagi oy, bola toifa, arxivlangan toifa, ikki valyuta, sirli toifa), API (ruxsatlar, bola — `403`, notoʻgʻri va kelajakdagi oy — `422`, sirli toifa hech kimga chiqmasligi), bot (uz va ru, boʻsh boʻlim, xabar sigʻmaganda qisqarish, haftalik xulosa oʻzgarmagani). Web: model, soxta server, ekran (oʻtgan va joriy oy, boʻsh roʻyxat, xato). Haqiqiy backend bilan brauzerda (lokal baza, sinov xonadoni): bir tekis sintetik tarixda dekabr va noyabr — roʻyxat boʻsh (toʻgʻri); dekabrga 1 200 000 soʻmlik sintetik «Uy-roʻzgʻor» xarajati qoʻshilgach — «Uy-roʻzgʻor −3 961 000 soʻm, odatda 2 745 333 soʻm · +44%», «1–12-kunlar» izohi, qator bosilsa shu toifa va oy tarixi; telefon oʻlchami va qorongʻi mavzu. Shu sinovda oʻrtacha summa tiyinlari bilan chiqqani («2 745 333,33») koʻrindi — koʻrsatish butun birlikka yaxlitlandi (web va bot). Sinalmagan: haqiqiy oila tarixi (chegaralar — 3 oy, 2 oy, 30 %, 5 % — faqat oʻylab topilgan maʼlumotda tanlangan), Telegram'dagi oylik hisobot | real ishlatishda: bir necha oylik haqiqiy tarix bilan «Tahlil» ekranida va 1-yanvardagi oylik hisobotda — keraksiz yoki yetishmagan qatorlar chegaralarni tuzatish uchun |
| Mavzu tanlagich (yorugʻ / qorongʻi) | prod'da 2026-12-08 dan (tashqaridan: versiya, `/theme-boot.js` va uning service worker roʻyxatida turishi, `index.html`dagi havola, CSP); qolgani lokalda: web testlari (tanlov, saqlash, boshqa oynadagi oʻzgarish, Telegram qobigʻi, yuklash skripti, palitra va `index.html` ranglarining mosligi) va soxta server bilan brauzerda, tizim mavzusi emulyatsiya qilinib — qorongʻi tizimda «Yorugʻ», yorugʻ tizimda «Qorongʻi», «Tizimdagidek»ka qaytish, qayta yuklashda kirish ekrani tanlangan mavzuda, ekspert rejim menyusi. Go serverning oʻzi (`internal/webui`) yigʻilgan `dist`dan `/theme-boot.js` ni `text/javascript`, `no-cache` bilan beradi (bir martalik tekshiruv). Sinalmagan: haqiqiy brauzerda birinchi chizishda miltillash yoʻqligi, telefon brauzeri panelining rangi (`theme-color`), oʻrnatilgan PWA, haqiqiy Telegram Mini App (oʻzgarmasligi kerak) | real ishlatishda: kompyuter va telefonda |
| Tungi zaxira: serverning oʻzida tiklash, Telegram'ning aniq hajm chegarasi, boʻlaklab yuborish | prod'da yoqilgan, birinchi fayl keldi, parol bilan ochildi va lokal PostgreSQL 17 ga toʻliq tiklandi (2026-11-17, yuqorida); testlarda: nusxa → `psql` bilan boʻsh bazaga tiklash → hamma jadvalni solishtirish, `openssl` bilan ochish (CI'da PostgreSQL 16 da ham); boʻlaklar ham shunday — kichik chegara bilan koʻp boʻlakka boʻlinib, `cat` tartibida qoʻshiladi, haqiqiy `openssl` bilan ochilib, `psql` bilan tiklanadi; DEPLOY.md'dagi PowerShell qoʻshish buyrugʻi Windows PowerShell 5.1 da sinalgan; nusxa paytidagi xotira lokalda oʻlchangan — baza hajmidan qatʼi nazar +1 MB atrofida (2026-11-23, "Unumdorlik") | kerak boʻlganda (boʻlaklar — nusxa 49 MB dan oshganda) |

## Unumdorlik

2026-11-23 da lokalda oʻlchandi: uy kompyuteri (Windows), PostgreSQL 17, ilova prod sozlamalari bilan
(`GOMEMLIMIT=64MiB`, `DB_MAX_CONNS=5`, cheklangan rol va RLS), soʻrovlar shu kompyuterning oʻzidan.
Vosita — `rozgor-api/cmd/loadtest` (faqat stdlib, dev-kirish bilan va faqat shu kompyuterdagi
serverga): `seed` API orqali sintetik tarix yozadi (kuniga 8–16 xarajat, oyiga ikki daromad, har uch
kunda oʻtkazma, har oʻn kunda dollar xarajati), `bench` 24 ta oʻqish endpointini 100 martadan
(eksportlarni 10 martadan) va ikkitasini 8 ta parallel mijoz bilan chaqiradi. Buyruqlar vositaning
boshida; server alohida bazada (`DB_NAME=rozgor_perf`) ishga tushiriladi, katta `seed`dan keyin `ANALYZE`.

Ikki hajm: **3 yil, 12 019 amal** (kuniga ~11 — faol oila uchun ham koʻp) va zoʻriqtirish uchun
**10 yil, 52 050 amal** (oxirgi 3 yili ikki baravar zich — kuniga ~22: ikki `seed` ustma-ust tushgan).
Ikkinchisi ikki marta oʻlchandi, farq — kompyuterning boshqa yuklamasi.

| p95 | 3 yil | 10 yil |
|---|---|---|
| amallar tarixi: sahifa, tur, toifa, hisob, oy boʻyicha | ≤ 10 ms¹ | ≤ 3 ms |
| matn boʻyicha qidiruv | 7 ms | 13–17 ms |
| hisoblar (balans — hisobning butun tarixidan) | 7 ms | 14–28 ms |
| xulosa: oy / yil | 12 / 18 ms | 33–46 / 48–57 ms |
| tahlil: 12 oy / aʼzolar boʻyicha yil | 10 / 12 ms | 24–59 / 30–52 ms |
| oylik taqsimot (toifa, kun), byudjetlar | ≤ 6 ms | 17–30 ms |
| `me`, xonadon, toifalar, qarzlar, maqsadlar, kommunal, choʻntak puli, doiralar | ≤ 3 ms | ≤ 3,5 ms |
| oylik xulosa, 8 ta parallel mijoz | 19 ms | 72–86 ms |
| yillik eksport CSV / xlsx (50 ms byudjetiga kirmaydi) | 57 / 40 ms | 70–94 / 91–123 ms |

¹ 3 yillik oʻlchov katta yozuvdan keyin `ANALYZE`siz qilingan; tarix sahifasi u yerda shuning uchun
sekinroq chiqqan boʻlishi mumkin.

- **Xotira:** ilova jarayonining Windows'dagi ish toʻplami (working set) 27–31 MB, `bench` paytidagi
  choʻqqisi (eksportlar bilan) 29 MB, private 58–60 MB; 2 daqiqa boʻsh turganda CPU ~0. Bu Linux'dagi
  RSS emas: prod'da boʻsh holatda `rozgor-app` 7,3 MiB koʻringan. Prod'da yuklama ostida oʻlchanmagan;
  PostgreSQL xotirasi lokalda oʻlchanmagan (klaster cheklanmagan).
- **Real hajmda** hamma endpoint byudjet ichida katta zaxira bilan (eng sekini — yillik xulosa, 18 ms).
- **Zoʻriqtirishda** bir oʻlchovda hammasi 50 ms ichida, ikkinchisida uchtasi biroz oshgan: yillik
  xulosa 57, 12 oylik tahlil 59, aʼzolar boʻyicha yillik taqsimot 52 ms.
- **Tungi zaxira** (2026-11-23, oʻsha ikki hajmda; `master` `f17fc3e`). Haqiqiy `backup.Job` va bot
  yuboruvchisi, soxta Telegram serveri (faylni oʻqib tashlaydi), `GOMEMLIMIT=64MiB`; xotira `runtime`
  oʻlchovlaridan har 2 ms da, uch martadan:

  | | 12 019 amal (baza 33 MB) | 52 050 amal, 208 ming qator (baza 106 MB) |
  |---|---|---|
  | vaqt | 0,3 s | 0,75 s |
  | shifrlangan fayl | 1,1 MB | 4,9 MB |
  | heap: oldin → choʻqqi | 2,9 → 4,7 MB | 2,9 → 4,6 MB |
  | OS'dan olingan xotira (`Sys`) oshishi | +0,5–0,8 MB | +0,5–1,0 MB |
  | yugurish davomida jami ajratilgan | 1,8 MB | 2,0 MB |

  Xotira baza hajmiga bogʻliq emas: nusxa oqim bilan (COPY → gzip → shifr → multipart) yoziladi, fayl
  xotirada ham, diskda ham yigʻilmaydi. 96 MB limitli konteynerga xavf yoʻq. Fayl hajmi amallar
  soniga chiziqli (~93 bayt/amal): 49 MB chegarasi taxminan yarim million amalda. Undan kattasi
  boʻlaklarda ketadi (PR #39): 20 boʻlak × 49 MB — taxminan 10 million amal. Boʻlaklash xotirani
  oshirmaydi (oʻqish buferi 32 KB), lekin nusxa tranzaksiyasi boʻlaklar yuklanguncha ochiq turadi.
  PostgreSQL tomonidagi xotira oʻlchanmagan.

Sekinlashish sababi (`EXPLAIN ANALYZE`, ilova roli bilan, 52 ming amalda):

- Xulosa, tahlil va byudjet sarfi yozuvlardan (`postings`) amallarga bogʻlab yigʻiladi. Qisqa oraliqda
  (oy) PostgreSQL xonadonning **butun tarixdagi** toifa yozuvlarini oʻqiydi (`postings_category_idx`,
  ~50 ming qator), keyin oraliqdagi ~500 amal bilan hash join qiladi: oylik soʻrov oraliqqa emas, tarix
  uzunligiga qarab oʻsadi (~23 ms). Baholashlar aniq; `random_page_cost` (1,1–4) va qoplovchi indeks
  `postings (transaction_id) INCLUDE (…)` rejani oʻzgartirmadi (indeks superuser bilan ishladi — 16,5 →
  1,0 ms, ilova roli bilan RLS ostida — yoʻq).
- Yillik oraliqda vaqt oraliqdagi amallar soniga bogʻliq (yilda ~8 ming amal → soʻrov ~32 ms).
- Hisob balansi — hisobning hamma yozuvlari yigʻindisi (indeks bilan), u ham tarix bilan oʻsadi.

Sinab koʻrilgan tuzatish — soʻrovni amallardan boshlash: `transactions` sana boʻyicha, har amalning
yozuvlari `CROSS JOIN LATERAL (… OFFSET 0)` bilan `postings_transaction_idx` orqali. Natija uchala
oraliqda (oy, yil, butun tarix) eskisi bilan bir xil — qatorlar va yigʻindilar solishtirildi. Vaqt: oy
23 → 3,5 ms, lekin yil 32 → 35 ms, butun tarix 92 → 117 ms — faqat qisqa oraliqqa foydali.

**Xulosa (2026-11-23): hozircha kod oʻzgartirilmaydi.** Kuniga ~10 amal surʼatida 50 ming amalga 10 yildan koʻp
vaqt bor, real hajmda zaxira katta. Kerak boʻlganda: qisqa oraliq (bir necha oy) uchun yuqoridagi soʻrov
shakli, uzun oraliq uchun — hozirgisi. Tegadigan soʻrovlar: `SummaryByCategory`, `SummaryByMember`
(`ledger.sql`), `ListBudgetsWithSpent`, `MonthlyAnalytics`, `BreakdownAnalytics` (`planning.sql`),
`ListBudgetAlertCandidates`, `BudgetAlertCurrent` (`notify.sql`) va `planning/digest.go`; soʻrov
fayli oʻzgarsa, Go kodi sqlc v1.31.1 bilan qayta yasaladi (`rozgor-api/` ichida `sqlc generate`). Qayta oʻlchash — agregat soʻrovlar oʻzgarganda yoki prod
xonadonidagi amallar 30 mingdan oshganda.

## Rejada bor, lekin yozilmagan

Rejadagi funksiyalarning deyarli hammasi 2026-11-17 da yozildi (yuqorida, "Qisqacha"). Qolgani:

- **Shaxsiy inflyatsiya** (goʻsht, yogʻ, un narxining oʻzgarishi): chek mahsulotlari endi `receipt_items`
  jadvalida saqlanadi (#22), lekin chek funksiyasi yoqilib, maʼlumot yigʻilgandan keyin quriladi.

## Maʼlum kamchiliklar va murosalar

- `DB_PASSWORD` ni almashtirish endi ikki deploy: vaqtincha `DB_PROVISION_PASSWORD` bilan, keyin
  usiz (administrator paroli ishlab turgan ilovaning muhitida turmasligi uchun; DEPLOY.md, "Baza rollari").
- Standart hisob va toifa nomlari ("Naqd pul", "Oziq-ovqat", "Sirli xarajat" …) bazada saqlanadigan
  maʼlumot. 0015 migratsiyadan beri ular yaratgan odamning tilida yoziladi (xonadon ochgan, qoʻshilgan
  aʼzoning hamyoni va h.k.); undan oldin ochilgan xonadonlarda oʻzbek lotinida qoladi, ularni
  xonadonning oʻzi qayta nomlashi mumkin. Aralash tilli xonadonda toifalar ochgan odamning tilida.
- Xulosa, tahlil va byudjet soʻrovlari xonadon tarixi uzaygan sari sekinlashadi (oylik xulosa 3 yillik
  tarixda 12 ms, 10 yillikda 33–46 ms); real hajmda chegaraga yillar bor ("Unumdorlik").
- Xonadonlararo kommunalda kutilgan summa koʻrsatilsa, ochiq tarif boʻyicha isteʼmolni hisoblab
  topish mumkin; har ulashishda "summani koʻrsatish" tugmasi bor (standart holda yoqiq).
- Sirli xarajat yozish paytida muhrlanadi: ochilish sanasigacha toifa va izoh hammaga (muallifga
  hisobotlarda ham) "Sirli xarajat" boʻlib koʻrinadi, haqiqiysi faqat muallifga ilovadagi roʻyxat va
  amal sahifasida (botda — faqat `/sirli` qoralamasi va "yozildi" xabarida, muallifning shaxsiy
  chatida); sana kelganda ilova oʻzi ochadi. Haqiqiy qiymatlar `audit_log.hidden` ustunida —
  ilova roli uni oʻqiy olmaydi (CLAUDE.md). Botda yozilgan sirli xarajatni bot faqat oʻchiradi;
  toifa, hisob va summani oʻzgartirish — ilovada.
- Gap toʻlovining ledgerdagi oʻtkazmasi gap yozuviga bogʻlanmaydi (#41): toʻlov rad etilsa yoki
  oʻchirilsa, yozilgan oʻtkazmani xonadon oʻzi oʻchiradi yoki tuzatadi — gap hisobi qoldigʻi shunda
  holatga qaytadi. Hisob tanlash roʻyxatidan faqat shu gapning gap hisoblari chiqariladi: boshqa gapning
  hisobi tanlansa server rad etadi (`gap_account`, tushunarli xabar bilan).
- Forward qilingan bank xabariga bot endi ~2 soniyadan keyin javob beradi (#42): shu vaqt ichida
  kelgan boshqa xabarlar bilan bitta roʻyxat boʻlishi uchun. Kutayotgan xabarlar faqat xotirada —
  deployda javob beriladi, avariyada yoʻqoladi (qayta forward qilinadi). Bir roʻyxatga 25 ta xabar
  sigʻadi, ortigʻi qayta yuboriladi.
- Bank balansi roʻyxatidan hisobni toʻgʻrilash faqat roʻyxat bank yuborganidan 15 daqiqa ichida
  (forward vaqti boʻyicha) va faqat owner/adult uchun. Qoʻlda koʻchirilgan (forward qilinmagan)
  roʻyxatning vaqti nomaʼlum — u faqat solishtiriladi.
- Ekspert rejim (2026-12-08):
  - faqat keng ekranda (1100 px dan boshlab) va faqat boshliq va kattalar uchun; telefonda — tushuntirish;
  - saqlanmagan qoralama faqat shu brauzer oynasining xotirasida: sahifa qayta yuklansa yoki oyna
    yopilsa yoʻqoladi (brauzer oldindan ogohlantiradi). Moliyaviy maʼlumot brauzer xotirasiga
    yozilmasligi uchun shunday qilingan;
  - bitta toʻplamga 500 amal sigʻadi; undan katta qoralama qismlab, ketma-ket yoziladi. Hammasi birgalikda bitta
    tranzaksiya emas: biror qism yozilmasa, oldingilari yozilganicha, qolgani qoralamada qoladi (ilova aytadi);
  - bitta saqlashdagi har oʻtkazma qabul qiluvchi aʼzoga alohida tasdiq soʻrovi yuboradi (mavjud
    qoida): 50 ta oʻtkazma tuzatilsa — botda 50 ta xabar;
  - toʻplam band boʻlsa (xonadonda boshqa toʻplam yurgan, qulf 5 soniyadan ortiq kutilgan yoki 20
    soniyaga sigʻmagan) hech narsa yozilmaydi va "qayta urinib koʻring" chiqadi. 20 soniyaga baza
    ulanishini kutish vaqti ham kiradi (`DB_MAX_CONNS=5`);
  - toʻplamda chekli amal yaratilmaydi (chek — faqat oddiy forma orqali); chekli amalni tahrirlash
    va oʻchirish mumkin;
  - bitta amalli endpointlar (yaratish, tahrirlash, oʻchirish) deadlock qurboni boʻlsa hamon `500`
    qaytaradi (avvaldan shunday, juda kam uchraydi); toʻplam va aʼzoni chiqarish — qayta urinsa
    boʻladigan `409`;
  - API xato matnlari (`transaction_changed`, `balance_changed`) faqat oʻzbekcha — boshqa xato
    matnlari kabi; ekspert rejim oʻz matnlarini (uz, ru) kod boʻyicha oʻzi koʻrsatadi.

## Yangi kompyuterda boshlash

Kerak: Git, Go 1.27, Node 24, PostgreSQL 16 yoki yangiroq (Docker bilan yoki oʻrnatilgan; 17 va 18
da ham testlar oʻtadi).

```bash
git clone https://github.com/shavkatbegmatov/rozgor.git
cd rozgor
docker compose -f docker-compose.dev.yml up -d   # PostgreSQL: 127.0.0.1:5439, rozgor / rozgor-dev

cd rozgor-web
npm ci
npm run typecheck && npm run lint && npm test && npm run build

cd ../rozgor-api
go vet ./... && go test ./...
```

- **Testlar bazasiz jim oʻtib ketadi:** baza topilmasa, bazaga bogʻliq testlar `skip` boʻladi.
  Ular haqiqatan yurganiga ishonch uchun `CI=true go test ./...` — bunda baza yoʻqligi xato.
  Boshqa server uchun: `TEST_DATABASE_URL`.
- **Ishga tushirish:** `go run ./cmd/server` (:8080) va `npm run dev` (http://localhost:5173).
  Lokal standartlar yetarli, `.env` shart emas. Parolsiz kirish uchun `AUTH_DEV_LOGIN=true`
  (faqat `APP_ENV=development` da ishlaydi) — kirish ekranida dev forma chiqadi.
- **8080 band boʻlsa:** API `HTTP_ADDR=127.0.0.1:8081` bilan, web `ROZGOR_API_PORT=8081` bilan ishga tushiriladi —
  terminalda yoki doimiy qilib `rozgor-web/.env.local` faylida (git'ga tushmaydi; terminaldagisi ustun).
- **Bitta binar ichida koʻrish** (SPA embed): `rozgor-web/dist` ni
  `rozgor-api/internal/webui/dist` ga nusxalab, serverni qayta ishga tushiring. U papka git'ga kirmaydi.
- **Bot bilan lokal sinov:** `TELEGRAM_BOT_TOKEN` berilsa, lokalda long-polling ishlaydi. Prod
  tokenini lokalda ishlatmang — alohida sinov boti oching.

Docker boʻlmasa (uydagi kompyuterda Docker Desktop ishlamaydi), oʻrnatilgan PostgreSQL'dan alohida
klaster ochiladi:

```bash
initdb -D <papka> -U rozgor --pwfile=<parol yozilgan fayl> -A scram-sha-256 -E UTF8
pg_ctl -D <papka> -l <papka>/server.log -o "-p 5439 -c listen_addresses=127.0.0.1" start
createdb -h 127.0.0.1 -p 5439 -U rozgor rozgor
```

Klaster xabarlari inglizcha boʻlsin: toʻrtta test (`TestChildSQL`, `TestChildTightenedPolicies`,
`TestChatLinkingSystemPath`, `TestRuleRolesDirectSQL`) baza xatosidan "permission denied" matnini
qidiradi va ruscha Windows'da ochilgan klasterda yiqiladi. `initdb` ga `--lc-messages=C` qoʻshiladi
yoki tayyor klasterda bir marta: `ALTER SYSTEM SET lc_messages = 'C'; SELECT pg_reload_conf();`
(2026-12-08 da uydagi yangi klasterda shunday boʻldi).

Windows'da `postgres.exe` administrator huquqli oynadan ishlamaydi — `pg_ctl` orqali ishga
tushiriladi. **5432-portdagi PostgreSQL boshqa loyihalarniki: unga tegilmaydi.** Bunday klaster
Windows xizmati emas: kompyuter qayta yoqilgach, yuqoridagi `pg_ctl ... start` qaytadan beriladi.

### Kompyuterlar

| | Uy | Ishxona |
|---|---|---|
| Repozitoriy | `D:\Projects\ROZGOR\rozgor` | `D:\PROJECTS\rozgor` |
| Baza (5439) | alohida klaster, PostgreSQL 17 (`C:\Program Files\PostgreSQL\17\bin`); papkasi vaqtinchalik — yoʻqolgan boʻlsa `initdb` bilan qaytadan ochiladi | alohida klaster, PostgreSQL 18: `D:\PROJECTS\rozgor-pgdata`, `C:\Program Files\PostgreSQL\18\bin` |
| Docker | Docker Desktop ishlamaydi | oʻrnatilmagan |
| Tegilmaydigan bazalar | 5432 | 5432, 5433 (boshqa loyihalar) |

Ishxona kompyuterida yangi jarayon juda sekin ishga tushadi, shuning uchun standart buyruqlar vaqt
chegarasiga uriladi:

- `go test ./...` — paketlar parallel baza yaratib, 60 soniyalik ulanish chegarasidan oshadi.
  Yechim: `CI=true go test -p 1 ./...` (paketlar ketma-ket).
- `npm test` — vitest `Timeout starting forks runner` bilan toʻxtaydi. Yechim:
  `npx vitest run --pool=threads`. Shunda ham `Utilities.test.tsx` dagi bitta test 5 soniyalik
  chegaradan oshishi mumkin; alohida yurgizilsa oʻtadi, CI'da ham oʻtadi:
  `npx vitest run src/features/utilities/Utilities.test.tsx --pool=threads --testTimeout=30000`.
  Kompyuter band boʻlsa boshqa ogʻir testlar ham (ayniqsa `Expert.test.tsx`) shu chegaradan oshadi — `master`da ham
  (2026-12-29 da solishtirildi). Butun toʻplam uchun: `--testTimeout=30000 --maxWorkers=4`.
- `npm run lint` va `npm run build` oʻtadi, faqat sekin (bir necha daqiqa).

### Testlar haqida

- Web testlaridagi soxta server (`src/api/mock.ts`) maʼlumotlarini **joriy vaqtga nisbatan** yaratadi:
  tarixdagi birinchi qator kun va soatga qarab oʻzgaradi (masalan, dushanba 13:00 gacha — haftalik
  oʻtkazma, soʻngra — boshqa amal). Test "birinchi qator"ning turiga tayanmasin: kerak boʻlsa
  `?type=` filtri bilan aniq turni oladi. PR #9 dagi yiqilish shundan edi.
- Xuddi shu sabab bilan hisobot testlari (`Screens.test.tsx`, `ReviewFixes.test.tsx`) har oyning
  19-sanasidan oy oxirigacha yiqilardi: namunadagi dollar xarajati joriy oyga tushib, hisobotda ikkinchi
  valyuta boʻlimi paydo boʻlardi. PR #11 bu testlarda soatni qotirdi (`vi.useFakeTimers`, keyingi
  bosqich testlaridagi qolip), qoida — CLAUDE.md "Ish tartibi". Butun web toʻplami dekabrning har kuni
  uchun ertalab va kechqurun yurgizib tekshirilgan (62 marta, hammasi oʻtgan).
- Go testlaridagi soxta Telegram server (`formAPI`) oxirigacha kelmagan multipart yuklashni yozmaydi:
  bot voz kechgan yuklashning handler'i kechikib tugashi mumkin, uning yozuvi keyingi tekshiruvga
  tushib qolardi (PR #12, `TestSendDocumentStreams`).
- Bitta Go paketining testlari bitta bazada yuradi: rejalashtirgichni sinaydigan test boshqa testlar ochgan
  xonadonlarning xabar va hujjatlarini ham yuboradi. Shuning uchun navbat boʻshaguncha yuritiladi
  (`drainQueue`), sanoqli marta emas: 40 ta aylanish bilan cheklangan test paketga yangi testlar qoʻshilganda
  yiqildi (2026-12-24).
- Zaxira testlari (`internal/backup`) nusxani haqiqiy `psql` bilan tiklaydi va faylni haqiqiy `openssl`
  bilan ochadi: ikkalasi `PATH`da boʻlishi kerak (`psql` — PostgreSQL'ning `bin` papkasida, `openssl` —
  Git Bash'da bor). Topilmasa bu testlar `skip` boʻladi, `CI=true` bilan esa yiqiladi. Tiklash qadami
  baza administratori nomidan yuradi (`session_replication_role` superuser talab qiladi), qolgan
  hammasi — cheklangan rol bilan.
- Zaxira testi har jadvalda kamida bitta qator boʻlishini talab qiladi: yangi migratsiya jadval qoʻshsa,
  `dump_db_test.go` dagi `fill` ga shu jadval uchun qator qoʻshiladi — aks holda test yiqiladi.
- `TestParseBankLinear` (smartentry) Windows'da yiqilardi (2026-12-29): soat qadami bitta oʻlchovdan katta, 500 belgili
  matn `0s` chiqardi. Endi bitta namuna — 10 ta yurish, chegaradan oshsa oʻlchov uch martagacha takrorlanadi. Parser
  oʻzgarmagan: 4 baravar uzun matn 3–6 baravar koʻp vaqt oladi.
- Web testlarida `findBy…` / `waitFor` 1 emas, 3 soniya kutadi (`src/test/setup.ts`, 2026-12-29). Band kompyuterda 9 tagacha
  test yiqilardi, «Ctrl+S» testi esa doim: xabar 0,2–0,35 soniyada chiqadi, lekin har muvaffaqiyatsiz urinish butun sahifani
  matnga aylantirib vaqtni yeydi. Ilovada xato yoʻq edi.
- **Backend testlari sanaga tekshirildi** (2026-11-17). Go'ning devor soati `go test -overlay` bilan
  surildi: GOROOT'dagi `time/time.go` ning nusxasida `Now()` `FAKE_NOW_UNIX` muhit oʻzgaruvchisidagi
  vaqtdan boshlanadi, monoton soat (taymerlar, `time.Since`) oʻzgarmaydi; nusxa repozitoriyga kirmaydi.
  Butun toʻplam 16 ta xatarli vaqtda yurgizildi (19-sana, oy oxiri/boshi, Toshkent yarim tuni — UTC'da
  hali kecha, yil almashishi, 29-fevral, yakshanba kechqurun, 03:00 va 09:00 oldi, +1 va +2 yil) va
  tuzatishdan keyin 2027–2033 yillarda. Topilgan va tuzatilgan toʻrtta "vaqt bombasi" — qoʻlda yozilgan
  sana bugungi sana bilan solishtirilgan: `TestPlanningAPIContract` (eksport oraligʻi 2026-yil —
  2027-01-01 dan yiqilardi), `TestDebtBorrowFlow` (qarz muddati 2027-06-01 — ochilish sanasi bugun),
  `TestDebtAPIContract` va `TestRolesAndIsolationEveryEndpoint` (muddat 2030-yil). Qoida — CLAUDE.md.
- Bu usul PostgreSQL'ning `now()` ini surmaydi. Shuning uchun 2026-12-06 gacha Go va baza soatlari
  ajralganda yetti test faqat shu farqdan yiqilardi va kalendar tekshiruvining natijasini "shovqin"
  bilan toʻldirardi: `TestSessionLifecycle`, `TestSessionExpiryAndSliding` (auth), `TestNotices`,
  `TestTransferRemovedAndEditNotices` (circle), `TestDocumentsDoNotDelayMessages`, `TestCleanup`,
  `TestExportCSVOnePending` (notify). Sabab — xizmatga Go soati berilgan, uning vaqti esa baza `now()`
  bilan yozgan qator bilan solishtiriladi (sessiya muddati, navbatning saqlash muddati: Go soati bir yil
  oldinda boʻlsa, `Cleanup` hozirgina yozilgan xabarlarni "eski" deb oʻchirardi). Go soati orqada
  qolganda yana oʻnta shunday test chiqardi (auth'dagi kirish havolasi va bloklangan foydalanuvchi
  testlari, notify'dan ikkita, circle'dan `TestSharedUtilityExpenseGuard`). Prod'da ilova va baza bir xil soatda — bu xato emas, faqat testning oʻzida ikki soat aralashgan.
  PR #38 da bunday testlar baza soatiga oʻtkazildi (`testdb.Clock`, `testdb.Now`); kalendarga bogʻliq
  mantiq (muddat kuni, "kecha", gap navbati) Go soatida qoldi. Qoida — CLAUDE.md, "Ish tartibi".
  Shundan keyin butun backend toʻplami toʻqqizta xatarli vaqtda yurgizildi (2026-12-19; Toshkentda
  yangi yil, UTC'da hali eski; 31-yanvar yarim tunidan bir daqiqa oldin; 1-mart 00:30; yakshanba
  kechqurun; +1 yil; 2028-02-29 09:00 dan bir daqiqa oldin; 2029-yil boshi; 2030-iyul boshi) — har
  birida 22/22 paket oʻtdi, birorta yiqilish yoki `skip` yoʻq. Endi kalendar tekshiruvida istalgan
  yiqilish haqiqiy xato.
- **Yana bir vaqt bombasi topildi va tuzatildi** (2026-12-06, PR #35 CI'sida): `TestSharedUtilityExpenseGuard`
  (circle) 2026-12-05 dan yiqila boshladi. Test soati 5-noyabrga qotirilgan, rejalashtirgichga
  "soat + 30 kun" berilgan edi, oʻchirilganlik xabarini esa baza triggeri bazaning haqiqiy `now()` i
  bilan navbatga qoʻyadi — haqiqiy sana 5-dekabrdan oʻtgach xabar "hali vaqti kelmagan" boʻlib qoldi.
  Endi rejalashtirgich vaqti — ikkalasidan kechrogʻi. Qoida: trigger yozadigan qatorni tekshiradigan
  testda rejalashtirgich soati haqiqiy vaqtdan oldin boʻlmasin.
- Kutishni "qandaydir soʻrov keldi" bilan emas, natija bilan qiling (masalan, roʻyxatda qator
  paydo boʻldi yoki yoʻqoldi): bir ekran bir xil yoʻlga bir nechta soʻrov yuborishi mumkin.

## Claude Code yoki Gemini bilan davom ettirish

- Claude Code `CLAUDE.md` ni avtomatik oʻqiydi. "Ish tartibi" amalda: har ish alohida tarmoqda va PR
  orqali; `master`ga birlashtirish va deploy — faqat egasi aytganda (`master` = prod).
- Gemini CLI `CLAUDE.md` ni oʻzi oʻqimaydi: repozitoriy ildizidagi `GEMINI.md` uni import qiladi va shu
  faylni koʻrsatadi. Qoidalar manbai bitta — `CLAUDE.md`; `GEMINI.md` da faqat koʻrsatkich va xatosi
  qimmat uch qoidaning eslatmasi bor (ikki nusxa bir-biridan uzoqlashmasin). Gemini bilan hali bironta
  ish qilinmagan: birinchi sessiyada u `CLAUDE.md` ni haqiqatan oʻqiganini soʻrab koʻrish kerak.
- Claude Code xotirasi va sessiya tarixi kompyuterdan kompyuterga oʻtmaydi. Kerakli hamma narsa
  shu faylda va repozitoriyda; yangi sessiyani "docs/HOLAT.md ni oʻqi" deb boshlash yetarli.
- `.claude/launch.json` — preview serverlari: `rozgor-api` (:8080, dev-kirish yoqilgan),
  `rozgor-web` (:5173) va `rozgor-web-mock` (:5173, backendsiz — soxta server bilan; sahifa qayta
  yuklansa kirish qaytadan soʻraladi). `rozgor-api` buyrugʻi PowerShell orqali yozilgan (Windows).
- **Ikki kompyuterdan ishlash** (uy va ishxona, bir vaqtda ham). Sessiyalar bir-birini koʻrmaydi, shuning
  uchun:
  - bitta vazifa — bitta sessiya; bir xil taklifni ikki joyda tasdiqlamang (PR #9 dagi testni ikki
    sessiya bir vaqtda tuzata boshlagan edi);
  - yangi ishdan oldin `git fetch` va `gh pr list` — boshqa joyda nima ochiq ekanini koʻrish uchun;
  - ish tugagach holat shu faylga yoziladi va `master`ga tushadi.

## Repozitoriy holati

- PR #1–#17 birlashtirilgan (PR #16 — tungi zaxira, #17 — uning hujjatlari, 2026-11-17).
- #28–#30 birlashtirilgan (2026-11-22): HOLAT yangilanishi, standart nomlar yaratgan odamning tilida,
  botdan `/sirli`.
- #31–#33 birlashtirilgan (2026-11-23, Toshkent vaqti): unumdorlik oʻlchovi va `cmd/loadtest`; begona
  xonadon va doira yoʻlida har doim `404`; zaxira paytidagi xotira oʻlchovi (#33, faqat hujjat — uning
  `master` run'i Actions bloklangani uchun yiqilgan, deploy qilinmagan, keragi ham yoʻq).
- #35 va #34 birlashtirilgan (2026-12-06, Actions tiklangach): CI daqiqalarini tejash (uyda
  boshlangan, ishxonada kengaytirilgan; #35 ning CI'sida topilgan vaqt bombasi —
  `TestSharedUtilityExpenseGuard` — shu PR'da tuzatilgan, "Testlar haqida") va administrator paroli
  ishlab turgan ilova muhitida turmasligi (#34, `master` ustiga merge bilan olingan).
- #36 (2026-12-06, birlashtirilgan, prod `9f3f97e`): doiradan chiqish unga atalgan tasdiqlanmagan oʻtkazma bor ekan rad etiladi
  (`409 unconfirmed_transfers`, yopilgan ish va gapda ham). Avval yopiq ishda shunday oʻtkazma bor
  xonadon chiqib keta olardi va oʻtkazma abadiy "kutilmoqda"da qolardi — uni hech kim hal qila
  olmasdi ("Maʼlum kamchiliklar"dan olib tashlandi). Shu oʻzgarishdan oldin chiqib ketgan xonadonlarga
  atalgan bunday oʻtkazmalar (agar prod'da boʻlsa) oʻz holicha qoladi.
- #37 (2026-12-06, birlashtirilgan, prod `0dd7cfe`, 0016 migratsiyasi xatosiz qoʻllandi): xonadondan
  ketgan aʼzoga atalgan amal tasdiqlari. Avval aʼzo chiqsa yoki
  chiqarilsa, undan soʻralgan tasdiq abadiy "kutilmoqda" boʻlib qolardi. Endi chiqish paytida ular
  bekor boʻladi (`none`, audit `transaction.confirm_cancel`), pul oʻzgarmaydi (egasining qarori,
  2026-12-06). Oldin ketganlarniki — 0016 migratsiyasi bilan bir marta (audit muallifi — tizim).
  Tasdiqlovchini tanlash bilan chiqish orasidagi poyga aʼzo qulfi bilan yopildi: qulfsiz holatda test
  deyarli har safar ketgan aʼzoda osilib qolgan soʻrovni topgan.
- #38 (2026-12-06, birlashtirilgan, prod `6a4c290`): soatga bogʻliq testlar baza soatiga oʻtkazildi
  ("Testlar haqida"). Faqat test kodi; prod kodi oʻzgarmagan.
- #39 (2026-12-06, birlashtirilgan, prod `4e43508`, deploydan keyin `/healthz` tekshirildi): 49 MB dan
  katta zaxira nusxasi boʻlaklarda yuboriladi (`.part01` …, koʻpi bilan
  20 ta, oxirida nechta boʻlak ekani haqida xabar). Avval bunday nusxa umuman yuborilmasdi — faqat
  ogohlantirish kelardi ("Rejada bor"dan olib tashlandi). Ochish — boʻlaklarni `cat` bilan qoʻshib,
  keyin odatdagidek (DEPLOY.md). Migratsiya yoʻq; bitta fayl formati oʻzgarmagan.
- #40 (2026-12-06, birlashtirilgan, prod `a0fcf94`, deploydan keyin `/healthz` tekshirildi): choʻntak puli — «Faqat oxirgisini oʻtkazish». Bir necha davr berilmay qolgan
  qoidada (`dueCount` ≥ 2) oldingi muddatlar oʻtkazib yuboriladi va oxirgisi (bugungacha) toʻlanadi —
  bitta soʻrovda, bitta tranzaksiyada (`skipEarlier`; web'da tasdiq dialogi, botda `/chontak` dagi
  «⏩ … faqat oxirgisi» tugmasi). Avval har bosish bitta davrni toʻlardi va yigʻilgan muddatlarni
  birma-bir oʻtkazib yuborish kerak edi ("Rejada bor"dan olib tashlandi). Avtomatik oʻtkazib yuborish
  yoʻq — qarorni ota-ona qiladi. Migratsiya yoʻq. Lokal brauzerda (ilovaga embed qilingan SPA)
  3 hafta orqada qolgan qoida bilan tekshirildi; haqiqiy Telegram'da bot tugmasi hali sinalmagan.
- #41 (2026-12-06, birlashtirilgan, prod `283c619`, deploydan keyin `/healthz` tekshirildi): gap toʻlovi xonadon ledgerida — ixtiyoriy (egasining tanlovi: "Gap hisobi,
  ixtiyoriy"). Badal hamon xarajat emas, olingan pul daromad emas; «Toʻladim» oynasida va tasdiqlashda
  (gap ekrani va bosh sahifa) "oʻtkazma qilib ham yozish" belgisi: badal tanlangan hisobdan xonadonning
  «Gap: nom» hisobiga, olingan pul undan tanlangan hisobga oʻtadi. Gap hisobi birinchi yozuvda ochiladi,
  qoldigʻi — gapdagi holat (gap ekranidagi «Gap hisobingiz» boʻlimi), oxirida nol. Migratsiya 0017
  (`circle_gap_accounts`, RLS — faqat oʻz xonadoni). Bot yozmaydi. Lokal brauzerda soxta server bilan
  (toʻlov → gap hisobi → hisob sahifasi) koʻrildi; haqiqiy backend bilan brauzerda va telefonda
  sinalmagan ("Rejada bor"dan olib tashlandi).
- #42 (2026-12-07, birlashtirilgan, prod `43bbd25`, deploydan keyin `/healthz` tekshirildi): HUMO Card boti xabarlari (egasining tanlovi: uchalasi — "Balans xabari bilan
  solishtirish", "Koʻp xabar birdaniga", "Faqat haqiqiy namunalar"). Bot @HUMOcardbot chatini oʻzi
  oʻqiy olmaydi (Telegram bunga yoʻl qoʻymaydi, userbot tavsiya etilmaydi) — xabarlar forward
  qilinadi. Birga forward qilingan xabarlar bitta roʻyxat boʻlib keladi: «Hammasini yozish» tayyorlarini
  bir marta yozadi (oldin yozilgani belgilanadi, hisobi aniqlanmagani alohida ochiladi). Bank botining
  balans roʻyxati kartali hisoblar bilan solishtiriladi; farqni owner/adult 15 daqiqa ichida tugma
  bilan toʻgʻrilaydi (`adjustment`, manba `bot`, koʻrsatilgan balans oʻzgarmagan boʻlsagina —
  `ledger.AdjustAccountWith`). Haqiqiy HUMO shakllari (toʻlov xabari, balans roʻyxati; raqamlari
  oʻzgartirilgan) tahlil testlarida, balans roʻyxati uchun fuzz testi. Migratsiya va API oʻzgarishi
  yoʻq. Haqiqiy Telegram'da sinalmagan.
- #44 (2026-12-08, birlashtirilgan, prod `7001a7f`, deploydan keyin `/healthz` tekshirildi): ekspert
  rejim. Egasining tanlovi:
  toʻrtala vosita birinchi versiyada ("Dublikatlarni topish", "Boʻlish va birlashtirish", "Qoldiqni
  solishtirish", "Excel'dan qoʻyish"), saqlash — "Qoralama, bittada saqlash", kirish — "Boshliq va
  kattalar". Server tomoni ataylab kichik: bitta umumiy atomik toʻplam endpointi va hisob koʻchirmasi;
  boʻlish, birlashtirish, dublikat va qoʻyish — mijozda, shu toʻplamdan tuziladi. Tahrirlash va
  oʻchirish yoʻllari tranzaksiya ichida ishlaydigan funksiyalarga ajratildi — bitta amalli endpoint ham,
  toʻplam ham aynan shulardan oʻtadi. Yoʻl-yoʻlakay: aʼzoni chiqarish tasdiq soʻrovi bilan toʻqnashsa
  endi `500` emas, qayta urinsa boʻladigan `409` (`access.RetryIfAborted`); `TestBotBalanceList`
  toza `master`da ham olti martadan birida yiqilardi (test tugmaning notoʻgʻri maydonini almashtirardi) —
  tuzatildi, 60 marta ketma-ket oʻtdi. Boshlangʻich JS 140,8 KB gzip (chegara 150), ekspert rejim —
  alohida ~79 KB gzip chunk, faqat ochilganda yuklanadi. Migratsiya yoʻq. Lokal brauzerda haqiqiy
  backend bilan sinalgan ("Haqiqiy muhitda sinalmagan"); real maʼlumotda sinalmagan.
- #46 (2026-12-08, birlashtirilgan, prod `ace707d`, deploydan keyin tashqaridan tekshirildi): mavzu
  tanlagich. Qorongʻi palitra bir marta
  yozilgan va ikki holatda qoʻllanadi (tizim qorongʻi va "yorugʻ" tanlanmagan; yoki "qorongʻi"
  tanlangan). Birinchi chizishdan oldin atributni alohida kichik fayl (`public/theme-boot.js`, ~0,9 KB)
  qoʻyadi — CSP inline skriptni taqiqlaydi va oʻzgartirilmadi; service worker uni qobiq bilan birga
  keshlaydi. Boshlangʻich JS 141,3 KB gzip (chegara 150). Lokal brauzerda sinalgan ("Haqiqiy muhitda
  sinalmagan").
- #48 (2026-12-09, birlashtirilgan, prod `bf560ab`, deploydan keyin tashqaridan tekshirildi): ekspert rejimning davr tanlagichi. Mantiq —
  `model/period.ts` (sof funksiyalar: birlik, tayyor davr, qadam, masshtab) va `model/periodLabel.ts`
  (yorliqlar; ruschada kun bilan oy qaratqich kelishigida). Masshtab asboblar paneliga sigʻmagani uchun
  tanlagich ichida; kalendar ikki yilni yonma-yon koʻrsatadi. Brauzer xotirasiga faqat tanlangan tayyor
  davrning nomi yoziladi. Boshlangʻich JS oʻzgarmadi (141,3 KB), ekspert rejim boʻlagi 82,2 KB gzip.
- #49 (2026-12-09, birlashtirilgan, prod `6a565d9`, deploydan keyin tashqaridan tekshirildi): nazorat nuqtalari va tekshiruv belgisi. Migratsiya 0018 (`account_checkpoints`, `reconciled_entries`), `internal/ledger/reconcile.go`,
  yetti endpoint, `Account.reconciledUntil`, `Transaction.reconciled`, toʻplamda `type: opening`.
  Belgining holati oʻqishda hisoblanadi — yozish yoʻlida hech narsa belgilarni yuritmaydi. Web: belgi
  ustuni va filtri, «Hisobni solishtirish» ichida nazorat nuqtalari va boshlangʻich qoldiq, saqlashdan
  oldin ogohlantirish. Boshlangʻich JS oʻzgarmadi (141,3 KB), ekspert rejim boʻlagi 92,4 KB gzip.
- #50 (2026-12-09, birlashtirilgan, prod `83608b3`, deploydan keyin tashqaridan tekshirildi): «Bank koʻchirmasi» vositasi. Faqat `rozgor-web/src/features/expert/`: `tools/files/`
  (kutubxonasiz oʻquvchilar: zip, `.xlsx`, CSV, son va sana), `tools/statement/` (sof model va dialog),
  `data/statementMemory.ts`. Server, shartnoma, migratsiya va bogʻliqliklar oʻzgarmagan. Dialog —
  alohida lazy chunk (24,5 KB gzip), faqat vosita ochilganda yuklanadi; ekspert rejim boʻlagi 96,9 KB
  gzip (92,4 edi: vosita kartasi, matnlar, davr almashganda qayta ochish). Boshlangʻich JS 142,0 KB
  gzip (chegara 150; 141,3 edi): boshlangʻich bundle'ga ish stoli kodi tushmagan — yangi lazy chunk
  tufayli yigʻuvchi umumiy boʻlaklarni boshqacha boʻldi (16 oʻrniga 19 fayl), farq — fayllar ustamasi.
  Yoʻl-yoʻlakay: `Choice` (radio guruh) endi bitta Tab toʻxtami va strelkalar bilan yuradi, dialogning
  fokus tuzogʻi Tab tartibidan chiqarilgan elementlarni hisobga olmaydi (`ui/Dialog.tsx`).
- #52 (2026-12-09, birlashtirilgan, prod `57a9b4e`, deploydan keyin tashqaridan tekshirildi): birinchi haqiqiy
  bank fayli oʻqilmagani uchun tuzatish. Faqat `rozgor-web/src/features/expert/tools/statement/` va
  matnlar: sarlavhani kataklar aniqlashtiradi (`layout.ts`: `mappingFor`, `headerClass`; «vaqt» nomli
  ustunda sana boʻlsa — sana, nomi tanilmagan matnli ustun — izoh, «operatsiya» — kuchsiz soʻz),
  yoʻnalish bank iboralaridan oʻzaklar boʻyicha oʻqiladi va har soʻzga bir marta tanlanadi (`rows.ts`:
  `directionOf`, `typeWords`; «Ustunlar» bosqichida «Yoʻnalish soʻzlari» boʻlimi), boʻsh yoʻnalish
  katagi endi jim holda ishora qoidasiga tushmaydi, tartib aniqlanmaganda notoʻgʻri izoh chiqmaydi.
  Server, shartnoma va bogʻliqliklar oʻzgarmagan. Lokal: `typecheck`, `lint`, 114 fayl / 1639 test,
  `build`; boshlangʻich JS 142,0 KB gzip (oʻzgarmadi), dialog boʻlagi 25,9 KB (24,5 edi), ekspert rejim
  boʻlagi 97,1 KB (96,9 edi). Soxta server bilan brauzerda: shu shakldagi joylangan jadval — ustunlar
  oʻzi tanildi, notanish soʻz («Перевод») bitta tanlov bilan hal boʻldi, tekshiruv bosqichi ochildi.
- #54 (2026-12-09, birlashtirilgan, prod `705740c`, deploydan keyin tashqaridan tekshirildi): koʻchirmaning
  yangi qatorini oʻtkazma qilib yozish. Faqat `rozgor-web/src/features/expert/`: `tools/statement/targets.ts`
  (yangi: maqsad turi, `isTransferPartner`, tanlagich roʻyxati), `plan.ts` (qator va izoh tanlovlari —
  maqsad; oʻtkazma qiymatlari), `ReviewStep.tsx`, `ResultPanel.tsx` (tasdiq soʻrovlari ogohlantirishi),
  `model/confirmations.ts` (`confirmTarget`, `newRowRequests`, `confirmNoticeText` — kimdan soʻralishi
  bitta joyda), `ui/Combobox.tsx` va `ui/choices.ts` (roʻyxatda guruh sarlavhalari), `parts.tsx` (pastki
  panel `-bottom-4`), matnlar (uz, ru). Server, shartnoma va bogʻliqliklar oʻzgarmagan. Lokal:
  `typecheck`, `lint`, 116 fayl / 1658 test, `build`; boshlangʻich JS 142,0 KB gzip (oʻzgarmadi), dialog
  boʻlagi 26,6 KB (25,9 edi), ekspert rejim boʻlagi 97,6 KB (97,1 edi). Soxta server bilan brauzerda
  (yorugʻ va qorongʻi mavzu): oʻylab topilgan 26 qatorli jadval — bitta qatorga oʻtkazma, «Shu izohli
  hammasiga (10)», bitta qatorga boshqa aʼzoning hisobi (ogohlantirish chiqdi), qoralamaga qoʻshish
  (jadvalda oʻtkazma qatorlari, vosita qayta hisoblaganda hammasi «Mos»), dialogdan ortga qaytarish;
  pastki panel ostida qatorlar koʻrinmaydi. Haqiqiy maʼlumotda sinalmagan.
- #56 (2026-12-11, birlashtirilgan, prod `bc6a166`, deploydan keyin tashqaridan tekshirildi; CI — API va
  Web yashil, PostgreSQL 16): izoh qoidalari. Shartnoma:
  `…/statement-rules` (roʻyxat, saqlash — bor boʻlsa maqsadini almashtiradi, tahrir, oʻchirish),
  `StatementRule*` sxemalari, `rule_exists`. Server (`rozgor-api`): migratsiya `0019_statement_rules.sql`
  (jadval, cheklovlar, noyob indeks `NULLS NOT DISTINCT` — PostgreSQL 15+, RLS faqat owner va adult),
  yangi paket `internal/statementrule`, `access` (ruxsat, chegara, `RuleExistsError`), `httpx` (xato
  kodi va matnlari), `app` (marshrutlar; bola uchun toʻrttasi ham `403`), zaxira testiga yangi jadval
  qatorlari. Web (`rozgor-web`): `tools/statement/rules.ts` (sof: moslik, ustunlik, indeks, takrorni
  topish, koʻrik), `plan.ts` (tartibga «saqlangan qoida»), `RuleManager.tsx`, `ruleView.ts`,
  `ReviewStep.tsx`, `data/useStatementRules.ts`, soxta server, matnlar (uz, ru — 74 tadan kalit);
  `StatementResume` va `StatementTransfers` testlariga 30 s chegara (yolgʻiz ~3 s, butun toʻplam parallel
  yurganda shu kompyuterda 5 s dan oshardi — `master`da ham). Yangi bogʻliqlik yoʻq. Lokal: `go vet`,
  `go test ./...` (hamma paket, PostgreSQL 17); `typecheck`, `lint`, 119 fayl / 1695 test, `build`;
  boshlangʻich JS 142,0 KB gzip (oʻzgarmadi), dialog boʻlagi 32,7 KB (26,6 edi), ekspert rejim boʻlagi
  98,9 KB (97,6 edi), `ru` boʻlagi 55,0 KB. Haqiqiy backend bilan brauzerda — "Haqiqiy muhitda
  sinalmagan" jadvalida. Egasi koʻrib chiqadigan qarorlar: oʻtkazma qoidasi ham saqlanadi (bitta hisobga
  bogʻlangan, ogohlantirish bilan); toifa qoidasi standart holda hamma hisobga; qoidalarni faqat boshliq
  va kattalar koʻradi; tanlov oʻzi qoidaga aylanmaydi — faqat «Qoida qilib saqlash» bosilganda; bot
  qoidalarni ishlatmaydi.
- #58 (2026-12-12, birlashtirilgan, prod `bbddb3c`, deploydan keyin tashqaridan tekshirildi; CI — Web
  yashil, Go oʻzgarmagani uchun oldingi natija bilan): «Muntazam toʻlovlar» vositasi. Faqat
  `rozgor-web/src/features/expert/`: `tools/recurringFind.ts` (yangi, sof: qator tanlash, ikki bosqichli
  guruhlash, oylik va haftalik ritm, qoida shakli, mavjud qoida), `tools/RecurringView.tsx` (yangi, lazy
  chunk: kartalar, ichki forma, `useCreateRule`), `ExpertScreen.tsx` (vosita koʻrinishi, qatorlarni
  koʻrsatish, «Bu emas»), `tools/ToolsHome.tsx`, `data/draftMemory.ts` (`recurDismissed` — xotirada),
  matnlar (uz, ru — 34 tadan kalit); testlar — `recurringFind.test.ts`, `RecurringFind.test.tsx`.
  Server, shartnoma va bogʻliqliklar oʻzgarmagan; qoida mavjud `createRecurringRule` bilan yaratiladi.
  Lokal: `typecheck`, `lint`, 121 fayl / 1735 test, `build`; boshlangʻich JS 142,3 KB gzip (142,0 edi —
  ekspert kodi emas: `errorMessage` endi lazy boʻlak bilan umumiy boʻlgani uchun alohida boʻlakka
  chiqdi), yangi `RecurringView` boʻlagi 6,5 KB, ekspert rejim boʻlagi 87,9 KB (98,9 edi — jadval
  katakchalari endi `RecurringView` bilan umumiy alohida boʻlakda). Haqiqiy backend bilan brauzerda —
  "Haqiqiy muhitda sinalmagan" jadvalida. Egasi koʻrib chiqadigan qarorlar: sirli amal (muallifniki
  ham) manba boʻlmaydi; kommunal, qoida yoki qarzga bogʻlangan amal manba boʻlmaydi; yillik toʻlovlar
  topilmaydi; mavjud qoida boʻlsa ham yaratish ikkinchi darajali tugma boʻlib qoladi; «Toʻlovda
  tanlanadi» (hisobsiz qoida) faqat xonadonning asosiy valyutasida.
- #59 (2026-12-12, birlashtirilgan, prod `e80ab53`, deploydan keyin tashqaridan tekshirildi; CI — API va
  Web yashil): «Odatdagidan koʻp». Shartnoma:
  `getUnusualSpending` (`GET …/analytics/unusual?month=`), `UnusualSpending`, `UnusualCategory`. Server
  (`rozgor-api`): `internal/planning/unusual.go` (yangi: qoida va chegaralar, bitta SQL soʻrov,
  `pickUnusual` — sof, 128 bitli butun arifmetika), `handlers.go` (marshrut), bot (`planning.go` —
  `unusualLines`, `roundWhole`; `planning_notices.go` — oylik hisobotda boʻlim, `fitLines` bilan
  qisqarish; matnlar uz va ru), testlar (`unusual_internal_test.go`, `unusual_test.go`, app — ruxsatlar,
  bola, validatsiya, sirli toifa; bot). Web (`rozgor-web`): `schema.d.ts` (`gen:api`), `api/planning.ts`
  (kalit `plan` ostida — amal oʻzgarsa yangilanadi), `features/planning/api.ts`, `analyticsModel.ts`
  (`unusualBlocks`, `unusualBasis`), `AnalyticsScreen.tsx` (boʻlim; kategoriya belgisi umumiy
  `CategoryChip`ga chiqarildi), `lib/money.ts` (`roundToWhole`), soxta server `mockPlanning.ts` (qoida
  takrori, `mockPlanning.test.ts`), matnlar (uz, ru — 8 tadan kalit). Yangi bogʻliqlik yoʻq. Lokal:
  `gofmt`, `go vet`, `go test ./...` (24 paket; `planning`, `bot`, `app` keshsiz ham); `typecheck`,
  `lint`, 122 fayl / 1759 test, `build`; boshlangʻich JS 142,3 KB gzip (oʻzgarmadi), «Tahlil» boʻlagi
  5,1 KB. Haqiqiy backend bilan brauzerda — "Haqiqiy muhitda sinalmagan" jadvalida. Egasi koʻrib
  chiqadigan qarorlar: chegaralar (3 oy, kamida 2 oyda sarf, ≥ 30 %, ortiqchasi umumiyning ≥ 5 %,
  valyutada 5 ta, hisobotda 3 ta); joriy oy kunma-kun solishtiriladi; boʻlim faqat roʻyxat boʻsh
  boʻlmaganda chiqadi; foiz `+44%` (boʻshliqsiz, ekrandagi boshqa foizlar kabi); haftalik xulosada yoʻq;
  «Odatdagidan kam» koʻrsatilmaydi.
- #60 (2026-12-13, birlashtirilgan, prod `84ae088`, deploydan keyin tashqaridan tekshirildi; CI — API va
  Web yashil, birinchi urinishda GitHub billing sababli joblar ishga tushmagan, tuzatilgach qayta
  yurgizildi): «Tez yozish». Shartnoma: `listFrequentExpenses`
  (`GET …/frequent-expenses`), `FrequentExpense`; bolaga ochiq roʻyxatga qoʻshildi. Server (`rozgor-api`):
  `internal/ledger/frequent.go` (yangi: qoida, chegaralar, bitta SQL soʻrov; doira toʻlovi
  `app_is_circle_payment_tx` bilan — RLS'siz, doiradan chiqqan xonadonda ham), `handlers.go`, testlar
  (`ledger/frequent_test.go`, `circle/frequent_test.go`, app — ruxsatlar, bola, sirli xarajat). Web
  (`rozgor-web`): `schema.d.ts` (`gen:api`), `features/transactions/api.ts` (kalit ledger prefiksi
  ostida, 30 daqiqa xotirada), `quickEntry.ts` (sof: filtr, nomlar, bosilgan holat), `QuickEntryStrip.tsx`,
  `TransactionFormScreen.tsx` (`pickCategory` ajratildi, tugma shu setterlardan oʻtadi), `ui/controls.tsx`
  (`AmountInput.inputRef`), soxta server `mockFrequent.ts` (+ doira toʻlovlari `mockSharedUtilities`dan),
  matnlar (uz, ru — 3 tadan kalit). Yangi bogʻliqlik yoʻq. Lokal: `gofmt`, `go vet`, keshsiz
  `go test ./...` (24 paket); web — `typecheck`, `lint`, 125 fayl / 1806 test, `build`; boshlangʻich JS
  142,4 KB gzip (+0,1 KB: `AmountInput.inputRef`), forma boʻlagi 10,4 KB. Egasi koʻrib chiqadigan qarorlar: 90 kun, kamida 2 marta,
  koʻpi bilan 6 ta; faqat oʻzi yozgani (boshqa aʼzoning odati emas); summa va izoh taklif qilinmaydi;
  kelajak sanali xarajat vaqti kelgach sanaladi; bolaning alohida kiritish ekranida (`ChildEntry`) tugma
  yoʻq (endpoint bolaga ochiq); soxta serverda Dilnozaning tugmalari boshqa aʼzolarning hisoblarini ham
  oʻz ichiga oladi (namuna hamma kundalik xarajatni uning nomidan yozgan; namunani oʻzgartirish ekspert
  rejim raqamlarini siljitardi).
- #61 (2026-12-13, birlashtirilgan, prod `af70589`, deploydan keyin tashqaridan tekshirildi; CI — API va
  Web yashil): «Byudjet taklifi (tarixdan)». Shartnoma:
  `listBudgetSuggestions` (`GET …/budgets/suggestions`), `BudgetSuggestions`, `BudgetSuggestion`;
  ruxsatlar jadvaliga qator. Server (`rozgor-api`): `internal/planning/budget_suggest.go` (yangi: qoida va
  chegaralar fayl boshida, bitta SQL soʻrov, `pickBudgetSuggestions` va `roundUpTwoSignificant` — sof,
  128 bitli butun arifmetika, manfiy oylar uchun `s128`), `handlers.go`, testlar
  (`budget_suggest_internal_test.go`, `budget_suggest_test.go`, app — ruxsatlar va izolyatsiya, bola,
  sirli xarajat, shartnoma). Web (`rozgor-web`): `schema.d.ts` (`gen:api`), `api/planning.ts` (kalit `plan`
  ostida — amal yozilsa yangilanadi; `budgetLists`), `features/planning/api.ts` (`useBudgetSuggestions`,
  `useBudgetWriter` — toʻplamda har byudjetdan keyin emas, oxirida bir marta yangilaydi),
  `budgetSuggest.ts` (sof: nimani taklif qilish, nomlar, ustunlar, ketma-ket yozish), `BudgetSuggestions.tsx`,
  `BudgetsScreen.tsx` (boʻlim, toʻldirilgan forma, formadagi maslahat), soxta server `mockPlanning.ts`
  (qoida takrori), matnlar (uz, ru). Yangi bogʻliqlik yoʻq. Lokal: `gofmt`, `go vet`, keshsiz `go test ./...`
  (24 paket); web — `typecheck`, `lint`, 127 fayl / 1845 test, `build`; boshlangʻich JS 142,4 KB gzip
  (oʻzgarmadi), byudjet ekrani boʻlagi 6,3 KB. Egasi koʻrib chiqadigan qarorlar: chegaralar (oldingi 3 butun
  oy, toifa — 3 oydan 2 tasida sarf va umumiyning ≥ 3 % i, valyutada 10 ta toifa); taklif — oʻrtacha
  ikki muhim raqamgacha **yuqoriga** yaxlitlangan (oʻrtacha oy limitdan oshmasin; koʻpi bilan ~10 %
  qoʻshimcha); faqat yuqori darajadagi toifalar (ichki toifaga taklif yoʻq); hamma taklif boshida
  belgilangan; toʻplamda ogohlantirish chegarasi 80 %; taklif faqat joriy oy koʻrinishida; bot taklif
  qilmaydi.
- #63 (2026-12-14, birlashtirilgan, prod `0391db1`, deploydan keyin tashqaridan tekshirildi; CI — API
  yashil, Web oʻzgarmagani uchun oʻtkazib yuborildi): «Bir xabarda bir nechta yozuv (bot)». Faqat
  `rozgor-api/internal`: `quickentry/lines.go` (yangi, sof: qatorlarga ajratish, `MaxLines` = 25, fuzz
  testi bilan), `bot/entry_lists.go` (yangi: roʻyxatni tuzish, qator `clientId`si, sigʻmasa qisqartirish),
  `entry_list_messages*.go` (matnlar, uz va ru), `money.go` (`entry` avval qatorlarni soʻraydi;
  `resolveEntry` roʻyxat olish va `pickEntry`ga boʻlindi, oxirgi bot hisobi xabarga bir marta oʻqiladi),
  `utilitylink.go` (xizmatlar xabarga bir marta oʻqiladi; `entryLink` — `record` va roʻyxat uchun bitta
  qoida), `dialog.go` (`draftLines`, `draftTyped`), `bank_lists.go` (roʻyxat koʻrinishi va saqlash ikki tur
  uchun; bank roʻyxatining chiqishi oʻzgarmagan — eski testlar tegilmasdan oʻtadi), `smart.go` (ochilgan
  qator: sarlavha, izoh, 🔗, kichik summa ogohlantirishi, ibora oʻrgatish), yordam matni, testlar (soxta
  ledger va haqiqiy baza, xabar uzunligi). Shartnoma, migratsiya va web oʻzgarmagan, yangi bogʻliqlik yoʻq.
  Egasi koʻrib chiqadigan qarorlar: roʻyxat — summasi bor kamida ikki qator boʻlganda; 25 qator chegarasi;
  oʻqilmagan qator raqam olmaydi va yozilmaydi; roʻyxat ibora oʻrgatmaydi va byudjet satrlarini
  koʻrsatmaydi; hech bir hisob yoʻq boʻlsa butun xabarga bitta yozuvdagidek javob. Haqiqiy Telegram'da
  sinalmagan (faqat testlar). Lokal: `gofmt`, `go vet`, keshsiz `go test ./...` (24 paket, `quickentry`
  fuzz testi ~1 mln kirish bilan).
- #64 (2026-12-14, birlashtirilgan, prod `cb8e072`, deploydan keyin tashqaridan tekshirildi; CI — API
  yashil, Web oldingi commit'da toʻliq yurib yashil, master bilan birlashtirish uni oʻzgartirmagan):
  «Kechki eslatma». Shartnoma: `User.eveningReminderHour` (majburiy, `null` — oʻchiq), `updateMe` da shu
  maydon. Server (`rozgor-api`): migratsiya `0020_evening_reminder.sql` (ustun, 0–23 tekshiruvi, ustun
  boʻyicha UPDATE huquqi, `transactions_created_by_idx`), `notify/evening.go` (yangi: navbat, oyna,
  yuborishdan oldingi tekshiruv), `scheduler.go` (ulash, umumiy rol tekshiruvidan oldin),
  `household/members.go` (`Preferences`, `SetPreferences` — API va bot uchun bitta yoʻl, 0–23 ni oʻzi
  tekshiradi), `handlers.go`, `auth/handlers.go`, `access.RolesWith`, `store/queries/users.sql` va sqlc
  kodi (faqat foydalanuvchi qismi qayta yasalgan — qolgan generatsiya qilingan kod soʻrovlardan oldinroq
  ajralib qolgan ekan, unga tegilmadi), `bot/evening.go` (yangi: xabar, `/eslatma`, `eh`/`eo` tugmalari),
  matnlar (uz, ru), yordam va buyruqlar roʻyxatlari, testlar (notify, app, store, bot, access, zaxira).
  Web (`rozgor-web`): `schema.d.ts` (`gen:api`), `EveningReminderSection.tsx` (yangi), `SettingsScreen.tsx`,
  `permissions.ts` (`recordsTransactions`), `queries.ts`, soxta server, matnlar (uz, ru), testlar. Yangi
  bogʻliqlik yoʻq. Lokal: `gofmt`, `go vet`, keshsiz `go test ./...` (24 paket); web — `typecheck`, `lint`,
  128 fayl / 1854 test, `build` (boshlangʻich JS 142,4 KB gzip). Egasi koʻrib chiqadigan qarorlar: standart holda oʻchiq; oyna 2 soat va oʻtkazib
  yuborilgani keyin kelmaydi; «yozgan» — foydalanuvchi oʻzi yaratgan har qanday amal, har qanday
  xonadonda (boshlangʻich qoldiq va bot yozuvi ham); kuniga bitta va tashlangani ham shu kunning kalitini
  band qiladi (shu kungi eslatma navbatga tushgandan keyin soat almashtirilsa, shu kuni boshqa kelmaydi); joriy soatga yoqilgan eslatma darhol kelishi
  mumkin; ilova 18–23 ni taklif qiladi, API 0–23 ni qabul qiladi; faqat viewer boʻlgan foydalanuvchiga
  botda ogohlantirish (soatni baribir tanlash mumkin), web'da boʻlim yoʻq; butun son boʻlmagan qiymat —
  `400` (loyiha qoidasi), shartnomada alohida aytilmagan. Haqiqiy Telegram'da sinalmagan.
- #66 (2026-12-14, birlashtirilgan, prod `871097f`, deploydan keyin tashqaridan tekshirildi; CI — PR'da
  API va Web toʻliq yurib yashil, `master`da shu kirishlar bilan oʻtgani uchun testlar qayta yurmadi):
  «Yil yakuni». Shartnoma: `getYearSummary` va
  `YearSummary`, `YearCurrency`, `YearCategory`, `YearExpense`. Server (`rozgor-api`): `planning/year.go`
  (yangi: qoida, toʻrt soʻrov, sof `buildYear`), `planning/handlers.go`, `store/queries/planning.sql` va
  `notify.sql` (`ChatRecipientCurrent` yil hisobotini ham oylik hisobot sozlamasi bilan tekshiradi) va
  ularning sqlc kodi (faqat shu ikki fayl; `models.go` va `circles.sql.go` dagi eski farqqa tegilmadi),
  `notify/planning.go` (`year_report`, 1-yanvar 12:00, `groupFallback`), `bot/year.go` (yangi: xabar va
  `/yil`), `year_messages*.go`, `planning_notices.go`, `groups.go`, `money.go`, buyruqlar roʻyxati va yordam
  matnlari, testlar (planning, notify, app, bot). Web (`rozgor-web`): `YearScreen.tsx`, `yearModel.ts`,
  `yearWindow.ts` (yangi), marshrut, «Tahlil» qatori, bosh sahifa kartasi, `CategoryChip` `parts.tsx`ga
  koʻchdi, soxta server (`yearSummary`, `yearSeed`), matnlar (uz, ru), testlar. Migratsiya va yangi
  bogʻliqlik yoʻq. Lokal: `gofmt`, `go vet`, keshsiz `go test ./...` (24 paket); web — `typecheck`, `lint`,
  test, `build` (boshlangʻich JS 142,8 KB gzip, ekran — 4,6 KB lazy chunk). Egasi koʻrib chiqadigan
  qarorlar: hisobot 1-yanvar 12:00 da (09:00 dagi dekabr hisoboti bilan bir paytda emas) va oylik hisobot
  sozlamasiga boʻysunadi; guruhga bitta amallar chiqmaydi, botda amal izohi umuman yoʻq; daromadi yoʻq
  valyutada jamgʻarma koʻrsatilmaydi; `complete` 31-dekabrning oʻzida ham `true` (davr butun yilni
  qamraydi); bosh sahifa kartasi 15-dekabrdan 31-yanvargacha.
- #68 (2026-12-14, birlashtirilgan, prod `ff7ae2f`, deploydan keyin tashqaridan tekshirildi; CI — PR'da
  API va Web toʻliq yurib yashil, `master`da shu kirishlar bilan oʻtgani uchun testlar qayta yurmadi):
  «Oy oxiri prognozi». Shartnoma: `getSpendingForecast` va
  `SpendingForecast`, `ForecastCurrency`, `ForecastPayment`. Server (`rozgor-api`): `planning/forecast.go`
  (yangi: qoida, sof `buildForecast`), `planning/handlers.go`, `store/queries/planning.sql` (`ForecastExpenses`,
  `ExpenseCurrenciesBefore`, `ForecastRecurringRules`, `ActiveGeneralBudgets`), `utilities.sql`
  (`OpenUtilityBills` — eslatma va prognozning umumiy «hisob ochiq» qoidasi, `LatestUtilityBillAmounts`),
  `notify.sql` (`UtilityBillOpen` olib tashlandi), `notify/shared_utilities.go` va `utilities.go` (eslatma
  endi `OpenUtilityBills`dan), sqlc kodi (`models.go` va `circles.sql.go` dagi eski farqqa tegilmadi), testlar
  (planning, circle, app). `EXPLAIN ANALYZE` (22 ming amalli sintetik xonadon): asosiy soʻrov ~5 ms, eng
  yomon holat ~25 ms. Web (`rozgor-web`): `ForecastSection.tsx`, `forecastModel.ts`, `forecastDetail.ts`
  (yangi), `BudgetCard.tsx`, `BudgetsScreen.tsx`, `useSpendingForecast` va kesh yangilanishi, soxta server
  (`spendingForecast`), matnlar (uz, ru), testlar. Migratsiya va yangi bogʻliqlik yoʻq. Lokal: `gofmt`,
  `go vet`, keshsiz `go test ./...` (24 paket); web — `typecheck`, `lint`, 132 fayl / 1951 test, `build`
  (boshlangʻich JS 143,6 KB gzip). Egasi koʻrib chiqadigan qarorlar: bir martalik chegarasi 4 × p90; tarix
  bir haftalik kuzatuvdek tortiladi; kommunal hisob summasi faqat bogʻlangan toʻlovdan (hisoblagich
  boʻyicha taxmin ishlatilmaydi — bosh sahifadagi «Yaqin toʻlovlar» uni koʻrsatsa ham, prognozda «summa
  nomaʼlum»); toifa byudjetlari uchun prognoz yoʻq; botda yoʻq.
- #69 (2026-12-14, birlashtirilgan, prod `b428045`, deploydan keyin tashqaridan tekshirildi; CI — PR'da
  API va Web toʻliq yurib yashil, `master`da shu kirishlar bilan oʻtgani uchun testlar qayta yurmadi):
  «Oilaviy xarid roʻyxati». Shartnoma: `getShoppingList`, `addShoppingItems`, `updateShoppingItem`,
  `deleteShoppingItem`, `recordShopping`, `clearShoppingItems` va `ShoppingList`, `ShoppingItem`, `ShoppingItemsInput`,
  `ShoppingItemUpdate`, `ShoppingRecordInput`; xato kodi `items_changed`. Server (`rozgor-api`): migratsiya 0021, `internal/shopping`
  (yangi), `store/queries/shopping.sql` va sqlc kodi (`models.go`ga faqat `ShoppingItem` — undagi eski farqqa tegilmadi),
  `ledger/external.go` (`RecordTransactionTx`, `PriorTransactionTx`), `access` (`ItemsChangedError`, `shopping_items` chegarasi),
  `httpx`, `app` (marshrutlar, soatlik tozalovchi), bot (`shopping.go` va matnlari, guruhdagi tahrir tugmalarni saqlaydi,
  guruh buyrugʻining argumenti keyingi qatordan ham), testlar (shopping, app, bot, backup). Web (`rozgor-web`): `features/shopping/`
  (ekran, yozish oynasi, model), `features/home/ShoppingCard.tsx`, `api/shopping.ts`, soxta server (`mockShopping.ts`),
  marshrut, matnlar (uz, ru), testlar. Yangi bogʻliqlik yoʻq. Lokal: `gofmt`, `go vet`, keshsiz `go test ./...` (25 paket);
  web — `typecheck`, `lint`, 135 fayl / 2011 test, `build` (boshlangʻich JS 144,2 KB gzip, ekran — 8,7 KB lazy chunk).
  Egasi koʻrib chiqadigan qarorlar: viewer faqat koʻradi, bola roʻyxatni umuman koʻrmaydi; narsada miqdor va narx
  maydoni yoʻq (nomga yoziladi: «sut 2 l»); tugagan narsalar 90 kun saqlanadi; xarajat oʻchirilsa narsalar roʻyxatga
  qaytmaydi; roʻyxat oʻzgarishi haqida xabarnoma yoʻq; xarajat botda faqat shaxsiy chatda yoziladi.
- #70 (2026-12-14, birlashtirilgan, prod `ac2edc8`, deploydan keyin tashqaridan tekshirildi; CI — PR'da
  API toʻliq yurib yashil, Web kirishlari oʻzgarmagani uchun qayta yurmadi, `master`da shu kirishlar
  bilan oʻtgani uchun testlar qayta yurmadi): sqlc kodi soʻrovlarga moslandi — `rozgor-api/`
  ichida `sqlc generate` (v1.31.1) endi `git status`ni toza qoldiradi. Avval `store/db/models.go` da
  0008–0019 migratsiyalaridagi jadvallarning modellari (`AccountCheckpoint`, `BackupLog`, `CircleGap*`,
  `CircleSharedService`, `CircleUtilityPayment`, `PocketMoney*`, `ReceiptItem`, `ReconciledEntry`,
  `SecretExpense`, `StatementRule`) va `AuditLog.Hidden`, `CirclePotEntry.GapRound` maydonlari yoʻq edi,
  `circles.sql.go` dagi `SELECT *`/`RETURNING *` soʻrovlari esa `gap_round`ni oʻqimasdi — har yangi
  soʻrovdan keyin bu farqni qoʻlda qaytarish kerak edi. Xulq oʻzgarmagan: yangi modellar faqat tur
  (ularni hech bir soʻrov qaytarmaydi); `audit_log` boʻyicha yagona soʻrov hamon `INSERT` — `hidden`
  oʻqilmaydi; pot yozuvi soʻrovlari `gap_round`ni ham oʻqiydi (jadvalga `SELECT` butun jadval boʻyicha
  berilgan), kod uni ishlatmaydi. Endi sqlc kodi qoʻlda tuzatilmasdan qayta yasaladi.
- #77 (2026-12-21, tarmoq `tozalash-delete-postings`): texnik tozalash. Ishlatilmagan `DeletePostings`
  soʻrovi olib tashlandi (toʻplam yozuvlarni `deletePostings` — `tx.Raw` orqali oʻchiradi). #73–#75 da
  sqlc kodi yana qoʻlda yozilgan edi — `sqlc generate` bilan generator chiqaradiganiga moslandi
  (`Account.AllowNegative` jadval tartibida, `UpdateAccountParams` tartibi, `TransactionBalance` modeli);
  chaqiruvchilar maydonlarni nomi bilan beradi, xulq oʻzgarmaydi. Formatlanmay qolgan oltita Go fayli
  `gofmt` qilindi (CI `gofmt`ni tekshirmaydi). Soʻrov fayli oʻzgarsa — `rozgor-api/` ichida
  `sqlc generate` va natija oʻzgartirilmasdan commit qilinadi.
- #78 (2026-12-21, birlashtirilgan, prod `fa275f5`, deploydan keyin tashqaridan tekshirildi; CI — PR'da API va
  Web toʻliq yurib yashil): «Oila boyligi». Shartnoma: `getNetWorth` va `NetWorth`, `NetWorthMonth`,
  `NetWorthPosition`. Server (`rozgor-api`): `planning/networth.go` (qoida, sof `buildNetWorth`), marshrut, `store/queries/
  planning.sql` (`NetWorthMovements` — `width_bucket` bilan bitta soʻrov, oynadan oldingi tarix — hisob va qarzning butun
  yigʻindisi minus oyna; `NetWorthRates` — hamma nuqtaning kurs kuni bittada) va sqlc kodi, bot (`Planning.NetWorth`,
  oylik hisobotdagi qator va matnlari), testlar (planning, app, bot). Web (`rozgor-web`): `features/planning/
  NetWorthScreen.tsx` (lazy chunk 5,8 KB gzip), `netWorthModel.ts`, «Tahlil»dagi kirish qatori, `useNetWorth` (kalit ledger
  prefiksi ostida), soxta server (`api/mockNetWorth.ts`, dev'da 24 oylik namunaviy tarix), matnlar (uz, ru), testlar.
  Yangi bogʻliqlik yoʻq. Lokal: `gofmt`, `go vet`, keshsiz `go test ./...` (25 paket); web — `typecheck`, `lint`,
  140 fayl / 2068 test, `build` (boshlangʻich JS 144,9 KB gzip). Egasi koʻrib chiqadigan qarorlar: arxivlangan, bola, gap
  va maqsad hisoblari ham kiradi; joriy nuqta ertangi sanali amallarni sanamaydi (hisoblar roʻyxatidan farq qilishi
  mumkin); bot qatori guruhga ham boradi (faqat xonadon jami, ochiq qarzlar qatori kabi); oʻzgarish foizi faqat oldingi
  qiymat musbat va oʻzgarish ≥ 1 % boʻlsa.
- #80 (2026-12-21, birlashtirilgan, prod `dd4931f`, deploydan keyin tashqaridan tekshirildi; CI — PR'da API va
  Web toʻliq yurib yashil): «Yaqin toʻlovlar». Shartnoma: `listUpcomingPayments` va `UpcomingPayments`,
  `UpcomingPayment`, `UpcomingCurrency`. Server (`rozgor-api`): `planning/upcoming.go` (qoida, sof `buildUpcoming`),
  marshrut, `store/queries` (`ActiveRecurringRules` — avvalgi `ForecastRecurringRules`, endi ikkala tur; prognoz
  daromad qoidalarini Go'da tashlaydi; `UpcomingDebts`, `UpcomingDebtReductions`, `UpcomingGapRounds`,
  `UtilityPropertyNames`; `OpenUtilityBills` oʻzgarmagan) va sqlc kodi; choʻntak puli eslatmasining shartlari
  `notify.PocketPayableSQL` / `PocketActiveSQL` qilib eksport qilindi (ikkala yoʻl bitta shartdan), testlar
  (planning, app). Web (`rozgor-web`): `features/planning/UpcomingScreen.tsx` (lazy chunk 2,8 KB gzip),
  `upcomingModel.ts`, `upcomingRow.ts`, `features/home/UpcomingCard.tsx` (eski mijozdagi `upcomingDue` oʻrniga),
  «Sozlamalar»dagi kirish, `useUpcomingPayments` (kalit ledger prefiksi ostida; kommunal, choʻntak puli, doira va
  doira kommunali oʻzgarganda ham yangilanadi), soxta server (`api/mockUpcoming.ts`), matnlar (uz, ru), testlar;
  `TransactionForm` keshbek testida kutish 5 soniya (toʻliq parallel yurishda 1 soniyaga sigʻmasdi, #75 dan).
  Yangi bogʻliqlik yoʻq. Lokal: `gofmt`, `go vet`, toʻliq `go test`; web — `typecheck`, `lint`, 144 fayl / 2120 test,
  `build` (boshlangʻich JS 144,9 KB gzip). Egasi koʻrib chiqadigan qarorlar: qarz rejasida toʻlovlar sanalarga
  eskisidan taqsimlanadi (oxirgi oʻtgan sanadan oldingisi qaralmaydi); muddati oʻtgan bir nechta sana — bitta qator;
  umumiy jamgʻarma badali va doiradagi kommunal kirmaydi; bosh sahifadagi boʻlim 14 kundan 7 kunga oʻtdi va boʻsh
  haftada faqat boshqaruvchilarga koʻrinadi; kommunal summasi — oxirgi hisob oyining bogʻlangan toʻlovlaridan
  (prognoz qoidasi): eski boʻlim koʻrsatgan hisoblagich boʻyicha taxmin endi yoʻq, toʻlov bogʻlanmagan xizmatda
  «summa nomaʼlum».
- #48–#50 bir-birining ustiga qurilgan tarmoqlar edi (har biri `master`ga qaratilgan). Squash commit
  boshqa xeshga ega boʻlgani uchun har birlashtirishdan keyin keyingi tarmoq `master` bilan ziddiyat
  berdi. Yechim: squash commit'ning daraxti birlashtirilgan tarmoq uchi bilan aynan bir xil ekani
  tekshiriladi (`git diff --quiet <tarmoq uchi> origin/master`), keyin `master` keyingi tarmoqqa uning
  daraxtini oʻzgartirmaydigan merge bilan qoʻshiladi (`git merge -s ours`) — rebase va force-push'siz.
  Daraxtlar farq qilsa bu usul yaramaydi: `master`dagi oʻzgarish yoʻqoladi. Deploylar ketma-ket
  qilindi: keyingi PR oldingisining deploy'i tasdiqlangach birlashtirildi.
- 2026-11-17: egasining qarori bilan #18 (sanaga bogʻliq testlar) va #19–#26 (funksiyalar) alohida
  birlashtirilmadi — hammasi integratsiya PR #27 orqali bitta squash commit (`1d8cabc`) boʻlib kirdi.
  Toʻqnashuvlar va oʻzaro moslashuvlar (rus matnlari, eksport tili, sirli xarajat × chek) #27 da hal
  qilingan, roʻyxati uning tavsifida. #18–#26 "#27 orqali kirdi" izohi bilan yopilgan.
- Birlashtirilgan va yopilgan PR'larning tarmoqlari oʻchiriladi: GitHub'da faqat `master` turadi
  (kerak boʻlsa, PR sahifasidagi "Restore branch" bilan qaytariladi). Uy kompyuterida ham faqat
  `master` va agentlarning vaqtinchalik worktree'lari tozalangan (2026-11-17). Ochiq PR'lar `gh pr list` da.
- 2026-11-17 dan PR'lar faqat **Squash and merge** bilan birlashtiriladi (GitHub'da merge commit va
  rebase oʻchirilgan): har PR `master`da bitta commit. Squash qilingan lokal tarmoqni `git branch -d`
  "birlashtirilmagan" deydi — `git switch master && git pull && git fetch --prune`, keyin
  `git branch -D <nom>`. Yangi tarmoq har doim yangilangan `master`dan ochiladi: squash qilingan tarmoq
  ustiga qurilgan tarmoq `master` bilan toʻqnashadi.
- **2026-12-23 dan repozitoriy public** (egasining qarori): private repozitoriylarda Actions hisob toʻlovi sabab
  toʻxtagan edi, public repozitoriyda esa standart runner'lar bepul va ishlayapti (#89 ning CI'si shu
  oʻzgarishdan keyin yashil boʻldi). Ochishdan oldin butun git tarixi (hamma PR commit'lari bilan), PR matnlari
  va 163 ta CI logi tekshirildi: haqiqiy sir topilmadi. Endi:
  - bu yerga yozilgan har narsa — commit, PR matni, CI logi, hujjat — hammaga va butunlay koʻrinadi. Sir, shaxsiy
    maʼlumot, haqiqiy bank namunasi, boshqa loyihalarning ichki tafsiloti yozilmaydi; keyin oʻchirish tarixdan
    oʻchirmaydi;
  - Actions sirlari begona fork PR'lariga berilmaydi; `pull_request_target` ishlatilmaydi. Yangi hissa
    qoʻshuvchining birinchi PR'ida CI egasi ruxsat bergandan keyin yuradi.
- 2026-12-06 dan (PR #35): faqat `.md` fayllar oʻzgargan push va PR'da CI yurmaydi
  (`.github/workflows/ci.yml`, `paths-ignore`). Sabab: 2026-11-23 da
  GitHub Actions toʻxtadi ("recent account payments have failed or your spending limit needs to be
  increased" — joblar runner'siz, bir zumda yiqiladi). Oylik
  daqiqalar `shavkatbegmatov` hisobidagi hamma private repozitoriylar (49 ta) uchun umumiy; noyabrda
  job davomiyligidan hisoblanganda rozgor ~500, mintrans-auto ~770, faktoring-servis ~130 daqiqa
  ishlatgan. Noyabrda faqat hujjat oʻzgargan PR'lar (#28, #33 kabi) CI'da ~20 daqiqadan sarflagan.
  Actions 1-dekabrdan keyin qayta ishladi (oylik kvota yangilangan); yana
  toʻxtasa — Billing (toʻlov usuli yoki byudjet) yoki oy almashishi; toʻxtagan run'lar
  `gh run rerun <id>` bilan qayta yurgiziladi.
- Billing tekshirildi (2026-11-26, egasi bilan, ekran rasmlari va billing API orqali):
  - noyabrdagi private daqiqalar ~1 510–1 560 — kvota (Free, 2 000) tugamagan, hisob $0;
  - hisobdagi beshala byudjet $0 va "Usage blocked" holatida. Aniq sababi topilmadi.

  Yoʻllar — egasining qarori, Claude Billing sozlamalariga tegmaydi:
  - 1-dekabrda kvota yangilanishini kutish;
  - yoki Actions byudjetini oshirish: masalan $5 ≈ 830 qoʻshimcha daqiqa ($0,006/daq. Linux), pul faqat
    kvotadan oshganda olinadi.

  Billing API uchun `gh` ga `user` huquqi kerak: `gh auth refresh -h github.com -s user` (ishxonada
  berilgan).
- 2026-11-26: CI daqiqalarini yana kamaytirish oʻsha PR #35 ga qoʻshildi (2026-12-06 dan amalda).
  14-noyabrdan beri 69 run 475 daqiqa
  sarflagan (har job yuqoriga, butun daqiqagacha yaxlitlanadi): web 262, Go 155, image 39, deploy
  job'lari 19. Eng katta isrof — PR'da oʻtgan testlarning `master`da xuddi shu kod uchun qayta yurishi
  (134 daqiqa). PR #35 da:
  - test job'i aynan shu kirishlar bilan avval oʻtgan boʻlsa testlarni yurgizmaydi
    (`.github/ci-scope.sh`; belgi — 14 kunlik `verified-<job>-<fingerprint>` artifact; qoida CLAUDE.md,
    "Deploy");
  - deploy — image job'ining qadami;
  - `node_modules` keshlanadi;
  - har job'ga vaqt chegarasi qoʻyilgan.

  Tarixdagi 13 PR ustida hisoblanganda `master`dagi qayta test hammasida oʻtkazib yuborilgan boʻlardi,
  faqat Go oʻzgargan 4 PR'da web testlari yurmasdi. Kutilgan sarf — shu davr uchun ~200 daqiqa atrofida.

  Haqiqiy GitHub'da tasdiqlandi (2026-12-06): #35 ning PR run'ida Web 9 soniyada oʻtdi (kirishlari
  oldingi urinishda oʻtgan), Go testlari toʻliq yurdi; birlashtirilgandan keyingi `master` run'ida
  `go test` va web testlari/build oʻtkazib yuborildi (`go vet` yurdi), image va deploy qadami 2 daqiqa
  24 soniya — prod `/healthz` `ca2e9ef` ni qaytardi.
