# Roʻzgʻor — oilaviy moliya tizimi rejasi

Tasdiqlangan: 2026-11-14. Qoidalar va buyruqlar: [CLAUDE.md](../CLAUDE.md). API shartnomasi: [openapi.yaml](openapi.yaml).
Joriy holat va qolgan ishlar: [HOLAT.md](HOLAT.md).

## 1. Stek qarorlari

| Qatlam | Tanlov | Izoh |
|---|---|---|
| Backend | Go 1.27, stdlib `net/http`, `pgx/v5`, `sqlc` | ORM yoʻq; yukflow backend uslubi |
| Maʼlumotlar bazasi | PostgreSQL 16-alpine, siqilgan sozlama | Koʻp oilali izolyatsiya (RLS) uchun |
| Bot | Oʻsha binar ichida, prod'da webhook | Long-polling faqat lokalda |
| Web + Mini App | Bitta SPA: React 19, Vite, TS, Tailwind, TanStack Query | Telegram ichida va brauzerda (PWA) |
| Kirish | Telegram `initData` (HMAC); brauzerda bot orqali QR/havola | Parolsiz |
| CI/CD | GitHub Actions → ghcr.io → Coolify webhook | Serverda build yoʻq |

**Nega Go:** Spring Boot backendning oʻzi odatda 300–500 MB RAM oladi, Go binar 20–40 MB da ishlaydi
va boʻsh turganda CPU sarflamaydi.

**Nega React (toza TS emas):** frontend statik fayl, VPS resursiga taʼsir qilmaydi. 25+ ekran, formalar
va grafiklar uchun toza TS'da state va router'ni qoʻlda yozishga toʻgʻri keladi.

**Eng katta tejash:** API, bot, rejalashtirgich va SPA bitta Go jarayonda. nginx, Node, Redis va
alohida bot konteyneri yoʻq.

| Konteyner | RAM maqsadi | Docker limiti |
|---|---|---|
| Go ilova (`rozgor-app`) | 20–40 MB | 96 MB |
| PostgreSQL (`rozgor-db`) | 40–60 MB | 160 MB |

## 2. Arxitektura

```
Telegram (bot, oilaviy guruh) ──webhook──┐
Mini App (Telegram ichida) ──────────────┤              ┌ REST API /api/v1
Brauzer / PWA ───────────────────────────┴─► Traefik ──►│ Bot webhook
                                            (Coolify)   │ Rejalashtirgich (eslatma, kurs, backup)
                                                        └ SPA (embed)
                                                          bitta Go binar ──► PostgreSQL
```

- **Pul** faqat `BIGINT` tiyinda. Har hisobning oʻz valyutasi bor; kurs Markaziy bank API'sidan kuniga bir marta.
- **Ikki yoqlama yozuv:** har bir amal yigʻindisi nolga teng yozuvlardan iborat. Balans, oʻtkazma va
  qarzlar bir-biriga zid chiqmaydi.
- **Izolyatsiya:** har jadvalda `household_id`, ustiga Postgres RLS; CI'da "boshqa xonadon maʼlumotiga
  kira olmaslik" testi.
- **Navbat va eslatmalar** Postgres jadvalida (`SKIP LOCKED`).
- **Chek rasmlari** Telegram'da qoladi, bizda faqat `file_id`.
- **Backup:** har tun butun bazaning maʼlumoti shifrlanib, egasining Telegram'iga fayl boʻlib yuboriladi.
  Nusxani ilovaning oʻzi oladi (distroless image'da `pg_dump` yoʻq); fayl `openssl` va `psql` bilan
  ochiladi va tiklanadi ([DEPLOY.md](../DEPLOY.md), "Zaxira nusxa"). 49 MB dan katta nusxa boʻlaklarda
  keladi (`cat` bilan bitta faylga qoʻshiladi).

## 3. Oilalar modeli

- **Xonadon** — byudjet birligi: oʻz hisoblari, toifalari, kommunallari. Bir odam bir nechta xonadonda boʻla oladi.
- **Oila doirasi** — xonadonlar ittifoqi (oʻz oilangiz, ukangiz oilasi, ota-onangiz). Doirada faqat umumiy
  narsalar koʻrinadi, har xonadonning ichki xarajati yopiq.
- **Rollar:** boshliq (`owner`), toʻliq aʼzo (`adult`), bola (`child`, faqat oʻz hamyoni),
  kuzatuvchi (`viewer`), vakil (`proxy`).
- **Virtual aʼzo:** Telegram ishlatmaydigan ota-ona uchun yozuvlarni vakil kiritadi.
- **Hisoblar:** naqd, karta (faqat oxirgi 4 raqam), omonat, valyuta, elektron hamyon; shaxsiy yoki umumiy.

## 4. Funksiyalar

### Oldi-berdi (aʼzolar oʻrtasida)
Toʻrt xil amal, chunki ular hisobotga turlicha taʼsir qiladi:
- **Oʻtkazma:** roʻzgʻorga pul berish; xarajat ham, qarz ham emas.
- **Qarz:** muddat va eslatma bilan.
- **Sovgʻa yoki choʻntak puli:** qaytarilmaydi.
- **Birovning oʻrniga toʻlash:** avtomatik qarz yoki umumiy xarajat boʻladi.

Usul alohida belgilanadi: karta→karta (komissiya alohida xarajat), naqd→naqd, bankomatdan yechish.
Qabul qiluvchiga botda "Tasdiqlash / Rad etish" keladi. Tashqi qarzlar, doʻkon nasiyasi va kredit jadvali
ham shu boʻlimda.

### Kommunal
- Obyektlar (uy, kvartira, dala hovli, ota-ona uyi) va har birining shaxsiy hisob raqamlari.
- Hisoblagich koʻrsatkichlari rasm bilan; pogʻonali tarif boʻyicha kutilgan summa.
- Oldindan toʻlangan balans necha kunga yetishi, sarf grafigi, keskin oʻsish ogohlantirishi.
- Ota-onaning kommunalini farzand toʻlasa: unda "Ota-onaga yordam" xarajati, ota-onada toʻlangan hisob.

### Oilalararo
- **Umumiy jamgʻarma:** masalan ota-onaga yordam fondi, kim qancha qoʻshgani bilan.
- **Tadbirlar:** toʻy, maʼraka, safar xarajatini ulush boʻyicha boʻlish, eng kam oʻtkazma bilan hisob-kitob.
- **Toʻyona daftari:** kimga qancha berdik, bizga kim qancha bergan; taklif kelganda bot eslatadi.
- **Gap:** navbatli jamgʻarma, navbat va badal eslatmalari.

### Bot va kiritish
- Matn bilan: `150 ming bozor naqd`; tugmalar bilan tuzatish.
- Oilaviy guruhda kunlik va haftalik xulosa; byudjet 80% ga yetganda ogohlantirish.
- Bank xabarnomasini botga forward qilish → tayyor qoralama.
- Chekdagi soliq QR kodini Mini App'da skanerlash → mahsulotlar boʻyicha xarajat.

Bank xabarlari va soliq QR sahifasi rasmiy API emas: avval haqiqiy namunalarda tekshiriladi.

### Rejalashtirish va tahlil
- Toifa byudjetlari va "bugun yana qancha sarflash mumkin" koʻrsatkichi.
- Maqsadlar (mashina, toʻy, kontrakt), takrorlanuvchi toʻlovlar.
- Aʼzo, hisob, naqd/karta kesimida hisobotlar; Excel eksport.
- Bolalar hamyoni va jamgʻarish maqsadi.
- Shaxsiy inflyatsiya: cheklardan goʻsht, yogʻ, un narxi oʻzgarishi.
- "Sirli xarajat": sovgʻa belgilangan sanagacha boshqalardan yashirin turadi.
- Ekspert rejim (kompyuter ekrani uchun): bir-ikki oyning hamma amali bitta jadvalda — filtrlash,
  ommaviy tuzatish, dublikatlarni topish, boʻlish va birlashtirish, Excel'dan qoʻyish, qoldiqni bank
  koʻchirmasi bilan solishtirish; tuzatishlar qoralamada yigʻilib, bittada saqlanadi.
- Tarixni tartibga keltirish (ekspert rejimda): davrlar (hafta, oy, chorak, yil boshidan va h.k.),
  nazorat nuqtalari — bank koʻchirmasidagi qoldiq bilan oraliq arifmetikasi teng chiqsa qatorlarga
  «tekshirilgan» belgisi; karta tarixini import qilish — bank koʻchirmasini (Excel/CSV, joylangan
  jadval) oʻqib, ilova bilan ikki tomonlama solishtirish, bir marta qilingan tanlovni izoh qoidasi
  qilib saqlash (keyingi koʻchirmalarda toifa yoki oʻtkazma oʻzi toʻladi); keyin PDF matni, bank
  boti xabarlari va ilova ekranidan olingan matn.

## 5. Bosqichlar

| # | Bosqich | Tayyor mezoni | Holat |
|---|---|---|---|
| 0 | Poydevor: repo, sxema, OpenAPI, CI/CD, Telegram orqali kirish | VPS'da boʻsh ilova ochiladi, RAM oʻlchangan | **Tayyor** (2026-11-16): https://rozgor.noesis.uz da ishlayapti, `master`ga push avtomatik deploy qiladi; RAM: ilova 7,3 MiB, baza 24,7 MiB; image 20,1 MB |
| 1 | MVP: xonadon, aʼzolar, hisoblar, kirim/chiqim/oʻtkazma, bot orqali kiritish, tarix | Oila bir hafta real ishlatadi | `master`da (PR #1), prod'da ishlayapti (bot @rozgor_oila_bot); real ishlatish 2026-11-16 da boshlandi (egasi), bir haftalik mezon hali toʻlmagan |
| 2 | Oldi-berdi va qarzlar, tasdiqlash, eslatmalar | Qarz balansi ikki tomonda bir xil | `master`da (PR #2); mezon testlarda tekshirilgan; haqiqiy Telegram'da sinalmagan |
| 3 | Kommunal va takrorlanuvchi toʻlovlar | Bir oylik toʻlov sikli botda oʻtadi | `master`da (PR #3); haqiqiy Telegram'da sinalmagan |
| 4 | Byudjet, maqsadlar, tahlil, valyuta, eksport | Oylik hisobot guruhga keladi | `master`da (PR #4); haqiqiy Telegram'da sinalmagan |
| 5 | Oila doirasi: jamgʻarma, tadbirlar, toʻyona, gap, vakil | Uch xonadon birga hisob-kitob qiladi | `master`da (PR #5); lokal backendda uch xonadon bilan sinalgan, haqiqiy Telegram'da sinalmagan; "gap" (navbatli jamgʻarma) 2026-11-17 da yozildi (PR #24), badalni ledger'ga ixtiyoriy oʻtkazma qilib yozish — PR #41, xonadonlararo kommunal — PR #25; real ishlatishda sinalmagan |
| 6 | Aqlli kiritish (bank xabari, QR chek), bolalar rejimi, PWA oflayn | Namunalarda tekshirilgan | `master`da (PR #6); HUMO Card botining toʻlov xabari va balans roʻyxati haqiqiy namunalar shaklida testlarda (PR #42, koʻp xabarni birdaniga yozish va balansni solishtirish bilan), boshqa banklar va chek formatlari **haqiqiy namunalarda tekshirilmagan** (oʻylab topilgan namunalar bilan sinalgan); chekdan summa va mahsulotlar 2026-11-17 da yozildi (PR #22), lekin **standart holda oʻchiq** — soliq tizimi soʻrovlarni imzolaydi, haqiqiy chekda sinalmagan |

2026-11-15 da 0–6 bosqichlar kodi `master`ga birlashtirildi; shundan keyin ilova bazada superuser
bilan ishlamaydigan qilindi (PR #7, cheklangan egalik roli). Kod tayyor va CI yashil, lekin "tayyor
mezoni" ustunidagi shartlarning koʻpi (VPS'da ochilishi, oilaning real ishlatishi, haqiqiy namunalar)
deploy va real ishlatishni talab qiladi. 2026-11-16 da prod'ga deploy qilindi va 0-bosqich mezoni
bajarildi; shu kuni kechqurundan egasi ilovani real ishlata boshladi. 2026-11-17 da tungi zaxira
qoʻshildi va yoqildi (PR #16). Shu kechasi egasining topshirigʻi bilan rejadagi qolgan funksiyalar
ham yozildi — gap, sirli xarajat, choʻntak puli, xonadonlararo kommunal, chekdan summa va mahsulotlar,
kirill va rus tillari, `.xlsx` eksport, PNG ikonkalar (PR #19–#26, `master`ga birgalikda #27 bilan;
2026-11-17 dan prod'da, real ishlatishda hali sinalmagan); shaxsiy inflyatsiya
chek maʼlumoti yigʻilgach quriladi. 2026-12-08 da egasining topshirigʻi bilan bosqichlardan tashqari
ekspert rejim yozildi va shu kuni prod'ga chiqdi (PR #44: `/expert`, faqat boshliq va kattalar uchun;
qoidalari — CLAUDE.md, holati — HOLAT.md; real maʼlumotda hali sinalmagan); shu kuni mavzu tanlagich ham
chiqdi (PR #46: tizimdagidek, yorugʻ yoki qorongʻi — tanlov qurilmada saqlanadi). Shu kuni "tarixni
tartibga keltirish" boshlandi va 2026-12-09 da uch PR prod'ga chiqdi: davr tanlagich (PR #48), nazorat
nuqtalari va tekshiruv belgisi (PR #49), karta tarixini import qilishning namunalarga bogʻliq boʻlmagan
yarmi (PR #50: «Bank koʻchirmasi» vositasi — Excel/CSV va joylangan jadvalni oʻqish, ilova bilan ikki
tomonlama solishtirish). Birinchi haqiqiy bank fayli (2026-12-09) vositada oʻqilmadi — tuzatish shu
kuni prod'ga chiqdi (PR #52: sana-vaqt ustuni, yoʻnalish soʻzlari; HOLAT.md), egasi faylni prod'da
qayta ochdi (235 qator oʻqildi, hammasi «Yangi»); kartadan kartaga oʻtkazmalarni xarajat qilmaslik
uchun «Oʻtkazma → hisob» tanlovi yozildi va shu kuni prod'ga chiqdi (PR #54) — qatorlarni
qoralamaga qoʻshish va saqlash haqiqiy maʼlumotda hali koʻrilmagan; tanlovni keyingi koʻchirmalar
uchun eslab qoladigan izoh qoidalari yozildi va 2026-12-11 da prod'ga chiqdi (PR #56) — egasi hali
sinamagan; ekspert rejimdagi «Muntazam toʻlovlar» vositasi (tarixdan har oy yoki har hafta
qaytariladigan toʻlovlarni topib, takrorlanuvchi qoida qilishni taklif qiladi; faqat web) 2026-12-12 da
prod'ga chiqdi (PR #58) — egasi hali sinamagan; shu kuni «Odatdagidan koʻp» ham prod'ga chiqdi (toifaning
oylik sarfi oldingi uch oyning odatiy sarfi bilan solishtiriladi — «Tahlil» ekranida va oylik hisobotda;
PR #59) — egasi hali sinamagan; yangi xarajat formasidagi «Tez yozish» tugmalari (aʼzoning eng koʻp
«toifa + hisob» juftlari) 2026-12-13 da prod'ga chiqdi (PR #60) — egasi hali sinamagan; «Byudjet va
limitlar» ekranidagi oldingi uch oy sarfidan limit taklifi («Tarixdan taklif») shu kuni prod'ga chiqdi
(PR #61) — egasi hali sinamagan; botga bir xabarda bir nechta yozuv (har biri yangi qatorda, bitta
roʻyxat va «Hammasini yozish») 2026-12-14 da prod'ga chiqdi (PR #63) — egasi hali sinamagan; kechki
eslatma (shu kuni hech narsa yozmagan aʼzoga tanlagan soatida bot xabari, standart holda oʻchiq)
shu kuni prod'ga chiqdi (PR #64) — egasi hali sinamagan; «Yil yakuni» (yillik jamlanma: «Tahlil»
ichidagi ekran, botda `/yil` va 1-yanvardagi yil hisoboti) shu kuni prod'ga chiqdi (PR #66) — egasi
hali sinamagan, birinchi yil hisoboti 2027-yil 1-yanvarda; «Oy oxiri prognozi» (bosh sahifadagi byudjet
kartasi va «Byudjet va limitlar»da: sarflangani + surʼat + maʼlum toʻlovlar) shu kuni prod'ga chiqdi
(PR #68) — egasi hali sinamagan; «Oilaviy xarid roʻyxati» (umumiy roʻyxat ilovada va botda, guruhda
ham; olinganlar bitta xarajat boʻlib yoziladi) shu kuni prod'ga chiqdi (PR #69) — egasi hali sinamagan;
«Oila boyligi» (har oy oxiridagi holat: hisoblar + bergan qarzlar − olgan qarzlar; «Tahlil»da grafik, oylik
hisobotda qator) 2026-12-21 da prod'ga chiqdi (PR #78) — egasi hali sinamagan;
«Yaqin toʻlovlar» (bugundan 7/30/60 kun ichidagi va muddati oʻtgan majburiyatlar bitta roʻyxatda; bosh
sahifada 7 kunlik karta) 2026-12-21 da prod'ga chiqdi (PR #80) — egasi hali sinamagan;
PDF cheklarni oʻqish toʻrt bank ilovasining haqiqiy cheklariga moslandi (ikki kartali oʻtkazmada yoʻnalish
chek tuzilishidan) va 2026-12-22 da prod'ga chiqdi (PR #85) — egasi hali sinamagan;
botdagi bank xabari qoralamalari bazada (30 daqiqa oʻrniga 14 kun, deploydan keyin ham) 2026-12-23 da prod'ga
chiqdi (PR #89) — haqiqiy Telegram'da sinaldi (2026-12-24);
«Bank koʻchirmasi» HUMO Card boti chatining Telegram Desktop'dan olingan eksportini ham oʻqiydi (2026-12-24, PR #92, #93) —
egasining haqiqiy eksportiga moslandi, yangi qatorlar izohlar boʻyicha jamlab toifalanadi, boshlangʻich qoldiq
koʻchirma boshiga koʻchiriladi, uzilishli koʻchirmadan ham nazorat nuqtalari qoʻyiladi, koʻchirmada yoʻq amal
oʻrniga qator qoʻshiladi va oʻz kartalari orasidagi oʻtkazmalar oʻzi topiladi (2026-12-25), amallarni
ilovaga qoʻshish egasida; bot yoʻnalishi yozilmagan «Karta hisobi
oʻzgardi» xabarini ham kirim qoralamasi qilib oʻqiydi (2026-12-24, PR #94) — haqiqiy Telegram'da hali sinalmagan;
davr tanlagich va nazorat nuqtalari real maʼlumotda hali sinalmagan; bank ilovalari
matni va PDF koʻchirma haqiqiy namunalarni kutmoqda.
Qolgan mezonlar real ishlatishni kutmoqda. Sinalmagan joylar, rejada
bor, lekin yozilmagan funksiyalar va navbatdagi ish: [HOLAT.md](HOLAT.md).

## 6. Ish tartibi

- Poydevor (sxema, OpenAPI shartnomasi, `CLAUDE.md`) orkestrator tomonidan yoziladi.
- Har bosqichda 2–3 ta Opus 5.5 agent parallel ishlaydi: backend, web, bot+infra; fayllari kesishmaydi.
- Bosqich oxirida testlar, mustaqil kod-review va qisqa demo; keyingisiga egasi tasdiqlagach oʻtiladi.

## 7. Egasidan kerak boʻladiganlar

1. **Bot tokeni** — bor: @rozgor_oila_bot, token Coolify'da (2026-11-16).
2. **Domen va Coolify resursi** — bor: `rozgor.noesis.uz`, Coolify'da `rozgor` loyihasi, ikkita baza
   paroli bilan ([DEPLOY.md](../DEPLOY.md)).
3. **GitHub repozitoriy** `shavkatbegmatov/rozgor` — CI ishlayapti; Coolify sirlari va `DEPLOY_ENABLED`
   qoʻyilgan, `master`ga push avtomatik deploy qiladi.
4. **Doira:** boshida yopiq, faqat taklif havolasi bilan; arxitektura koʻp oilali.
5. **Haqiqiy namunalar:** bank xabarlari matni va soliq cheki — 6-bosqichni tekshirish uchun.
