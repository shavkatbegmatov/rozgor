# Roʻzgʻor — loyiha qoidalari

Oilaviy moliya tizimi: kundalik xarajatlar, oila aʼzolari oʻrtasidagi oldi-berdi, kommunal
toʻlovlar, bir nechta xonadon va oila doirasi. Toʻliq reja va bosqichlar: [docs/PLAN.md](docs/PLAN.md).
Hozirgi holat, sinalmagan joylar va navbatdagi ish: [docs/HOLAT.md](docs/HOLAT.md) — ishni
davom ettirishdan oldin oʻqiladi.

Asosiy cheklov: **eskiz.uz VPS'da RAM va CPU tejash.** Har bir texnik qaror shunga boʻysunadi.

## Tuzilma

```
rozgor-api/     Go backend: REST API + Telegram bot + rejalashtirgich + embed qilingan SPA (bitta binar)
  cmd/server/           main
  internal/             config, store, auth, household, bot, httpx, webui, ...
    ledger/             hisoblar, toifalar, amallar — pulga tegadigan yagona paket
    quickentry/         bot uchun matnni tahlil qilish (sof funksiyalar, bazasiz)
  migrations/           NNNN_nom.sql — faqat oldinga, binarga embed qilinadi
rozgor-web/     React 19 + Vite + TS + Tailwind: bitta SPA, ikki qobiq (Telegram Mini App va brauzer/PWA)
infra/coolify/  prod docker-compose (Coolify)
tools/tg-bridge/  egasining kompyuterida yuradigan Telegram koʻprigi: alohida Go moduli, prod'ga kirmaydi
docs/           PLAN.md, HOLAT.md (joriy holat), openapi.yaml (API shartnomasi)
Dockerfile      web build → go build (embed) → distroless
```

## Buyruqlar

```bash
docker compose -f docker-compose.dev.yml up -d   # dev PostgreSQL: 127.0.0.1:5439, rozgor / rozgor-dev

cd rozgor-api
go run ./cmd/server          # API :8080 (migratsiyalar startda qoʻllanadi)
go vet ./... && go test ./...

cd rozgor-web
npm run dev                  # Vite :5173, /api → :8080 proxy (boshqa port: ROZGOR_API_PORT)
npm run gen:api              # docs/openapi.yaml → src/api/schema.d.ts
npm run typecheck && npm run lint && npm test && npm run build

cd tools/tg-bridge
go vet ./... && go test ./...   # CI buni yurgizmaydi: koʻprik oʻzgarsa, qoʻlda
```

## Oʻzgarmas qoidalar

1. **Shartnoma avval.** API oʻzgarsa, avval `docs/openapi.yaml`, keyin backend va web. Web turlari
   qoʻlda yozilmaydi, `npm run gen:api` bilan olinadi.
2. **Pul — faqat `BIGINT`, eng kichik birlikda (tiyin, sent).** `float`/`numeric` bilan pul
   hisoblanmaydi. Har summaning valyutasi yonida turadi.
3. **Ikki yoqlama yozuv** (1-bosqichdan): har bir amalning yozuvlari yigʻindisi valyuta kesimida nol.
4. **Izolyatsiya.** Tenant jadvallarida `household_id` va RLS. Foydalanuvchi nomidan yuradigan
   har soʻrov `store.WithUser` ichida (`SET LOCAL ROLE rozgor_app` + `app.user_id`) bajariladi.
   `store.WithSystem` faqat auth, xonadon yaratish, taklifni qabul qilish va rejalashtirgich uchun.
   Har yangi endpoint uchun "boshqa xonadon maʼlumotiga kira olmaslik" testi yoziladi.
   Ilova bazaga **superuser bilan ulanmaydi**: `DB_ADMIN_PASSWORD` berilsa, ishga tushishda
   administrator bilan bir marta ulanib oʻz rolini cheklangan qilib tayyorlaydi (`store.Provision`),
   `APP_ENV=production` esa superuser bilan ishlashni rad etadi. Prod'da administrator paroli ilovaga
   faqat rolni tayyorlash kerak boʻlganda beriladi (Coolify: `DB_PROVISION_PASSWORD`, odatda boʻsh);
   parolsiz ishga tushishda ilova rol tayyorligini tekshiradi (`store.CheckProvisioned`). Testlar ham shunday rol bilan
   yuradi (`internal/testdb`), shuning uchun migratsiya yoki soʻrov superuser huquqini talab qilsa —
   test yiqiladi; yechim huquq berish emas, kodni tuzatish.
5. **Vaqt.** Bazada `timestamptz` (UTC). Koʻrsatishda xonadon vaqt mintaqasi (standart `Asia/Tashkent`).
6. **Sirlar bazada ochiq saqlanmaydi:** sessiya, taklif, kirish kodlari — faqat `sha256`.
   Karta raqami umuman saqlanmaydi, faqat oxirgi 4 raqam va nom.
7. **Xato formati:** `{"error": {"code", "message", "details?"}}`; begona resurs — `404`. Aʼzosi
   boʻlmagan xonadon yoki koʻrinmaydigan doira yoʻlida tana va parametrlar qanday boʻlishidan qatʼi
   nazar `404` (`app.foreignIs404`, test — `TestForeign*IsAlways404`, yangi marshrutlarni oʻzi qamraydi).
8. **Matnlar.** UI va bot matnlari oʻzbekcha (lotin), toʻgʻri imlo bilan: `oʻ`, `gʻ` (U+02BB),
   tutuq belgisi `ʼ` (U+02BC). Matnlar kodga sochilmaydi — lugʻat/kalit orqali (`uz`, keyin `uz-Cyrl`, `ru`).
   Kod identifikatorlari va izohlari inglizcha.

## Ledger (1-bosqichdan)

- `transactions` — amal sarlavhasi (tarix va filtrlar shundan); `postings` — ikki yoqlama yozuvlar.
  **Balans va toifa yigʻindilari faqat `postings`dan hisoblanadi.** Ishoralar jadvali
  `rozgor-api/migrations/0002_ledger.sql` boshida.
- Amal va yozuvlarni **faqat `internal/ledger` paketi** yozadi (API ham, bot ham shu orqali).
  Tahrirlash = sarlavhani yangilash + yozuvlarni almashtirish; oʻchirish = toʻliq nusxani
  `audit_log`ga yozib, amalni oʻchirish (soft-delete yoʻq, shuning uchun hisobotlarda filtr kerak emas).
- Baza commit paytida tekshiradi: yozuvlar valyuta kesimida nol, sarlavha yozuvlarga mos.
  Bu tekshiruv ishga tushsa — ilova kodida xato bor; uni "chetlab oʻtish" emas, sababini topish kerak.
- Valyutalar hech qachon qoʻshilmaydi: yigʻindilar har valyuta uchun alohida.
- Rollar: `owner`/`adult` — hammasi; `proxy` — amallarni yozadi; `viewer` — oʻqiydi; `child` —
  faqat oʻz hamyoni (6-bosqichdan, pastda). Ruxsatlar jadvali `docs/openapi.yaml` boshida; RLS ikkinchi himoya.
- Bot ham foydalanuvchi nomidan `store.WithUser` ichida ishlaydi.

## Qarzlar (2-bosqichdan)

- Model va ishoralar `rozgor-api/migrations/0003_debts.sql` boshida. Qarz qoldigʻi = shu qarzga
  bogʻlangan amallarning `debt_delta_minor` yigʻindisi — ikki tomon ham bitta raqamni koʻradi.
- Tashqi qarz (kontragent bilan) pulga taʼsir qiladi: `debt_out` / `debt_in` / `debt_charge`
  amallari va `debt` yozuvi. Ichki qarz (ikki aʼzo orasida) xonadon pulini oʻzgartirmaydi: oddiy
  `transfer` yoki `expense`ga bogʻlanadi. Qarz berish xarajat emas, qaytarib olish daromad emas.
- Tasdiqlash — ruxsat emas, xabardorlik: amal balansga darhol taʼsir qiladi; qabul qiluvchi
  tasdiqlaydi yoki rad etadi, rad etilgani muallifga koʻrinadi. Soʻralgan aʼzo xonadondan chiqsa yoki
  chiqarilsa, hal qilinmagan soʻrovlar shu tranzaksiyada bekor boʻladi (`ledger.MemberLeft`, `none`,
  audit `transaction.confirm_cancel`): ularni endi hech kim hal qila olmaydi. Aʼzoni tasdiqlovchi
  qilib tanlash (`confirmTarget`) va uning chiqishi aʼzo qulfi bilan tartiblanadi
  (`LockClassConfirmMember`) — qulfsiz soʻrov ketgan aʼzoda osilib qolardi.
- Xabarnomalar `notifications` navbati orqali: yozuv amal bilan bitta tranzaksiyada qoʻshiladi,
  yuborishni rejalashtirgich bajaradi (`SKIP LOCKED`, `dedupe_key`). Bot oʻchiq boʻlsa — kutadi.

## Kommunal va takrorlanuvchi toʻlovlar (3-bosqichdan)

- Model `rozgor-api/migrations/0004_utilities.sql` boshida: obyekt → xizmat → koʻrsatkichlar.
  Toʻlov — oddiy `expense`, `utility_service_id` bilan bogʻlangan; alohida "kommunal ledger" yoʻq.
- Hisoblagich koʻrsatkichi pul emas (`NUMERIC`); narx hisoblanganda natija baribir butun minor
  birlikka yaxlitlanadi va faqat koʻrsatish uchun — hech qachon ledgerga oʻzi yozilmaydi.
- Takrorlanuvchi qoida pulni oʻzi yozmaydi: eslatadi, foydalanuvchi tasdiqlagach amal yoziladi
  (bitta muddatga bitta amal — bazada noyob indeks).
- Rasmlar Telegram'da saqlanadi, bizda faqat `file_id`; koʻrsatish — botning oʻzi yuboradi.

## Rejalashtirish va tahlil (4-bosqichdan)

- Model `rozgor-api/migrations/0005_planning.sql` boshida. Byudjet sarfi va tahlil yigʻindilari
  yozuvlardan (`postings`) hisoblanadi; byudjet hech qachon amalni toʻxtatmaydi.
- Maqsadning taraqqiyoti — bogʻlangan hisobning balansi; alohida "maqsad puli" yoʻq.
- Kurslar (`exchange_rates`) Markaziy bankdan kuniga bir marta olinadi (`RATES_URL`; boʻsh boʻlsa
  oʻchiq). Faqat "≈ soʻmda" koʻrsatish uchun — ledger summalari qayta hisoblanmaydi.
- Guruh chatiga xabar (`notifications.chat_id`) faqat rejalashtirgich yaratadi.
- Eksport: CSV oqim bilan yoziladi (xotiraga toʻliq yigʻilmaydi), formula inyeksiyasidan himoyalangan.

## Oila doirasi (5-bosqichdan)

- Model `rozgor-api/migrations/0006_circles.sql` boshida. **Maxfiylik qoidasi:** doira orqali
  boshqa xonadonning ichki maʼlumoti (hisob, amal, qarz, aʼzolar roʻyxati) hech qachon
  koʻrinmaydi — faqat xonadonning doiradagi nomi va umumiy ishlar. Xonadon jadvallarining RLS
  siyosatlari doira uchun oʻzgartirilmaydi.
- Umumiy ish (`circle_pots`) — xonadonlar orasidagi majburiyatlar daftari; har xonadonning holati
  yozuvlardan hisoblanadi, yigʻindi doim nol. U xonadonlarning oʻz ledgeriga oʻzi yozmaydi:
  foydalanuvchi xohlasa, oʻz xonadoniga ham yozishni alohida belgilaydi (`record`).
- Har kim faqat oʻz xonadoni nomidan yozadi; oʻtkazmani qabul qiluvchi xonadon tasdiqlaydi.
- Doiraga oid xabarnomalar boshqa xonadon aʼzolariga boradi, shuning uchun faqat tizim yoʻlida
  navbatga qoʻyiladi: `store.Tx.AsSystem` — foydalanuvchi tranzaksiyasi ichidagi tor tizim qadami.
  Uning ichida faqat RLS ostida allaqachon tekshirilgan identifikator bilan ishlaydigan, aniq
  cheklangan soʻrov bajariladi; foydalanuvchi yoʻlidagi servis metodlari chaqirilmaydi.
- Doira yaratish va doiraga qoʻshilish ham tizim yoʻlida (aniq tekshiruvlar bilan); xonadonning
  doiradagi nomi standart holda xonadon nomi — boshligʻi uni oʻzgartira oladi.
- Ulushlar butun xarajatga joriy ulush ogʻirliklari bilan hisoblanadi, shuning uchun ochiq ishda
  yozuvi bor xonadon doiradan chiqa olmaydi (avval ish yopiladi). Doiraning istalgan ishida (yopiqda
  ham) unga atalgan tasdiqlanmagan oʻtkazma boʻlsa ham chiqa olmaydi (`unconfirmed_transfers`):
  chiqib ketgan xonadon uni koʻrmaydi, boshqa hech kim esa hal qila olmaydi.
- Toʻyona daftari (`gift_records`) — xonadon ichidagi oddiy tenant jadvali.

## Bolalar rejimi va aqlli kiritish (6-bosqichdan)

- Model `rozgor-api/migrations/0007_kids.sql` boshida. Bola (`child`) faqat oʻz hamyonini koʻradi:
  egasi oʻzi boʻlgan hisoblar, shularga tegadigan amallar, shularga bogʻlangan maqsad. Bu
  mavjud siyosatlarni oʻzgartirmaydi — bola uchun alohida `*_child_*` siyosatlari qoʻshilgan.
- Bola faqat oʻz hamyonidan oddiy amal yozadi va faqat oʻzi yozganini oʻzgartiradi; ota-ona bergan
  pulni koʻradi, lekin manba hisobni emas. Yangi endpoint bolaga ochilsa — shartnomadagi roʻyxatga
  qoʻshiladi va "bola begona hamyonni koʻrmasligi" testi yoziladi; aks holda bola uchun `403`.
- Bank xabari va chek QR kodi faqat **qoralama** beradi: hech narsa oʻzi yozilmaydi, xom matn
  saqlanmaydi va logga tushmaydi. Bank xabari va QR kodni tahlil qilishda tashqi tarmoqqa murojaat
  yoʻq (yagona istisno — pastda, "Chekdagi mahsulotlar"). Tahlil — sof funksiyalar
  (`internal/smartentry`), haqiqiy namunalar kelganda jadval testlariga qoʻshiladi.
- Bitta chek — bitta amal (`transactions.receipt_ref`, noyob indeks); bitta bank xabari — bitta
  amal (mazmundan hosil qilingan `clientId`).
- **Yoʻnalishi yozilmagan xabar taxmin qilinmaydi**, bitta istisno bilan: HUMO Card botining «Karta hisobi
  oʻzgardi» / «Hisobingiz oʻzgardi» xabari (`changedKeys`, `bank_tables.go`) — summa, karta va vaqt bor, ishora,
  yoʻnalish soʻzi va qoldiq yoʻq. U **kirim** deb olinadi (haqiqiy chat tarixida ikki yonidagi qoldiqlar solishtirib
  boʻladigan hamma joyda shuncha oshgan) va `directionAssumed` bilan belgilanadi: botdagi qoralama, roʻyxat va web
  formasi buni saqlashdan **oldin** aytadi. Xabarda ishora yoki yoʻnalish soʻzi boʻlsa, oʻsha hal qiladi. PDF chekka
  tegishli emas. Qoidaning web nusxasi — chat eksporti oʻquvchisi (`tools/files/telegram.ts`).
  - Bank bitta kirim haqida ikkita xabar yuborishi mumkin (➕ va «oʻzgardi»). Bot roʻyxatida shu karta va
    summadagi ➕ xabari ±2 daqiqa ichida boʻlsa, «oʻzgardi» xabari ⚠️ bilan turadi va «Hammasini yozish» uni
    yozmaydi (`isTwin`, `bank_lists.go`); alohida kelgani saqlashda oʻxshash amal tekshiruvidan oʻtadi.
- Birga forward qilingan bank xabarlari (`internal/bot/bank_collect.go`, `bank_lists.go`): har biri
  kelganda qoralamaga oʻqiladi (matn saqlanmaydi), 2 s jimlikdan keyin (birinchisidan koʻpi bilan
  10 s) bitta javob — bittasi odatdagi qoralama, bir nechtasi roʻyxat (koʻpi bilan 25 ta) «Hammasini
  yozish» va har xabarni alohida ochadigan raqamli tugmalar bilan. Yozish — har biri oʻz `clientId`
  bilan, bir marta; hisobi aniqlanmagani va oʻxshash amali bori (⚠️) yozilmaydi (alohida ochiladi). Oʻtkazmaning ikki
  xabari bitta oʻtkazma boʻlib yoziladi ("Bank xabari — oʻtkazma"). Javob berilmagan (hali
  yigʻilayotgan) xabarlar faqat xotirada: toʻxtashda (`Bot.Drain`) javob beriladi, avariyada yoʻqoladi
  (qayta forward qilinadi).
- Bank xabari qoralamasi va shunday xabarlar roʻyxati **bazada** (`bot_drafts`, model
  `rozgor-api/migrations/0026_bot_drafts.sql` boshida, kod — `internal/bot/draft_store.go`): 14 kun turadi,
  deploydan keyin ham tugmalari ishlaydi; foydalanuvchiga koʻpi bilan 500 qoralama va 20 roʻyxat (ortigʻi
  eskisini siqib chiqaradi). Saqlangan yoki bekor qilinganining qatori oʻchiriladi, muddati tugaganini
  rejalashtirgichning soatlik ishi oʻchiradi (`bot.PurgeDrafts`, tizim yoʻli).
  - Qatorda faqat xabardan oʻqilgan maydonlar va foydalanuvchi tanlagani (`storedBank`) — xom matn yoʻq.
    Uni faqat egasi koʻradi (RLS: `user_id`), xonadon boshligʻi ham emas; xonadondan chiqqan — koʻrmaydi.
  - **Boshqa turlar bazaga tushmaydi** (`storedKinds`): sirli xarajat, chek, yozilgan qatorlar roʻyxati, balans
    roʻyxati va xarid avvalgidek xotirada (`Drafts`: 30 daqiqa, 20 ta). Yangi tur faqat maxfiylik jihatdan
    oʻylab qoʻshiladi. Tokenlar ajratilgan: 500 000 000 dan boshlab — bazadagi, undan kichigi — xotiradagi.
  - Ikki turga ham tegadigan kod `openDraftOf`, `getDraft`, `putDraft`, `closeDraft` orqali ishlaydi. Baza xatosi
    «qoralama eskirgan» deb koʻrsatilmaydi: tugmalar qoladi, qayta bosish mumkin.
  - `smartDraft`ga maydon qoʻshilsa, u `storedBank`ga ham qoʻshiladi yoki testdagi «saqlanmaydi» roʻyxatiga
    yoziladi (`TestStoredDraftFields`). Maydon maʼnosi oʻzgarsa — `storedDraftVersion` oshiriladi: boshqa versiya
    yozgan qator «eskirgan» boʻladi, xato oʻqilmaydi.
  - Qoralama kunlar oʻtib saqlanishi mumkin: vaqti aytilmagan xabar **kelgan** vaqti bilan yoziladi (`arrived`),
    bosilgan vaqti bilan emas; «Bank aytgan qoldiq» satri faqat 1 soatdan yangi amalda chiqadi; hisob va keshbek
    hisobi va oʻxshash amal ham saqlashda qayta tekshiriladi.
- **Oʻxshash amal (ehtimoliy dublikat)** — qoida bitta joyda, `internal/ledger/duplicate.go` boshida: summasi va
  valyutasi bir xil; turi ham bir xil — yoki shu pulni qoralamaning oʻz hisobida shu yoʻnalishda oʻtkazma yoki qarz
  amali sifatida harakatlantirgan (yozilgan oʻtkazmaning ikkinchi xabari kirim boʻlib qoʻshilmasin); bogʻlangan komissiya yoki keshbek emas, vaqti ±5 daqiqa ichida **yoki** amal
  kuni boshidan (xonadon vaqtida) undan 24 soat keyingacha (qoʻlda yozilgani odatda kechroq vaqt bilan
  tushadi). Ikkinchi holatda bank aytgan boshqa qoldigʻi bor amal kirmaydi: u bankning boshqa amali (bir xil
  yoʻl haqi). Faqat ogohlantirish: hech narsa rad etilmaydi, qarorni foydalanuvchi qiladi.
  - Bot «Saqlash» bosilganda qayta qidiradi (qoralama kunlab kutadi, shu orada amal qoʻlda yozilgan boʻlishi
    mumkin). Topilsa yozmaydi: «Oʻxshash amalni koʻrish» va «Baribir saqlash» chiqadi. «Baribir saqlash»
    tugmasida koʻrsatilgan amal raqami turadi va faqat oʻsha ogohlantirishga javob — keyin yozilgan boshqa
    oʻxshash amal yana ogohlantiradi; eski «Saqlash» tugmasi uni chetlab oʻtmaydi.
  - Roʻyxatdagi «Hammasini yozish» ham avval hammasini qayta tekshiradi va oʻxshashi borini yozmaydi; roʻyxat
    oʻzi yozgan amallar hisobga olinmaydi (bir roʻyxatdagi ikki teng summa — ikki amal). Soliq cheki
    qoralamasi ham tekshiriladi (bank xabari bilan ikki marta yozilmasin).
- Bank botining balans roʻyxati (`smartentry.ParseBalances`: kartalar va qoldiqlar) shu kartali
  hisob bilan solishtiriladi (hisob tanlash qoidasi — bank xabaridagidek) va oʻzi hech narsa yozmaydi.
  «Bankdagidek qilish» — faqat owner/adult, roʻyxat bank yuborganidan 15 daqiqa ichida (forward vaqti;
  qoʻlda koʻchirilgan matnda vaqt nomaʼlum — faqat solishtirish) va hisob balansi koʻrsatilgandek
  turgan boʻlsa (`ledger.AdjustOptions.Expected`, aks holda `balance_changed` — roʻyxat qayta
  koʻrsatiladi); `adjustment`, manba `bot`.
- Soliq cheki QR kodida **summa yoʻq**: `t` — terminal, `r` — chek raqami, `c` — vaqt, `s` —
  fiskal belgi. Summani foydalanuvchi kiritadi yoki soʻrasa chekdan olinadi (pastda); chek
  havolasini faqat server tuzadi (`Transaction.receiptUrl`).
- Bank xabari matni URL'ga tushmaydi: PWA "ulashish" POST orqali, service worker ichida.
- PWA oflayn: service worker qoʻlda yozilgan (bogʻliqliksiz), faqat ilova qobigʻini keshlaydi —
  API javoblari (moliyaviy maʼlumot) keshga tushmaydi. Oflayn kiritilgan xarajat navbatda turadi
  va `clientId` bilan bir marta yoziladi; chiqishda (logout) navbat va kesh tozalanadi.
- **Server javob bermasa** (deploy, oʻchgan VPS, ishlamayotgan domen) ilova oflayndagidek ishlaydi, faqat matni boshqa:
  «Server bilan aloqa yoʻq». Holat bitta joyda — `rozgor-web/src/offline/server.ts` (qoidalari fayl boshida), ekranlar
  uni `online.ts` orqali oladi (`useConnection`: `online`, `offline`, `server`); `navigator.onLine` toʻgʻridan-toʻgʻri
  oʻqilmaydi — u faqat qurilmani biladi.
  - «Oʻchgan» deb faqat ikkinchi savol (`GET /api/v1/config`) ham javobsiz qolganda aytiladi: bitta yoʻqolgan soʻrov
    uzilish emas. Serverning har qanday oʻz javobi (401, 500 ham) holatni tugatadi. Proksi javobi — 502–504 va tanasi JSON
    emas (`ApiError` kodi `unavailable`); serverning oʻz 502/503 javobi doim JSON — yangi xato ham shunday yoziladi.
  - Javobsiz soʻrov faqat takrorlash xavfsiz boʻlsa uziladi: `GET`, Telegram orqali kirish va `clientId` li yangi amal
    (`abandonable`). Boshqa yozuvlar avvalgidek kutadi: natijasi nomaʼlum soʻrov jim qayta yuborilmaydi.
  - Tiklanganini ilova oʻzi biladi (5, 10, 20, keyin har 30 soniyada; yashirin oynada soʻramaydi): xato bilan qolgan
    soʻrovlar qayta olinadi, navbat yuboriladi. Ochiq ekran va toʻldirilayotgan forma fondagi xato tufayli yopilmaydi.

## Avto-yuborish: telefon tokenlari va Telegram koʻprigi

- Model `rozgor-api/migrations/0025_ingest_tokens.sql` boshida, server — `internal/ledger/ingest.go`, web —
  «Sozlamalar» → «Avto-yuborish» (`/settings/ingest`). Telefon ilovasi (MacroDroid, Tasker, iPhone
  Shortcuts) yoki koʻprik bank xabari matnini shaxsiy token bilan `POST /api/v1/ingest/bank` ga yuboradi,
  bot foydalanuvchining shaxsiy chatiga tugmali qoralama chiqaradi.
- **Bu yoʻl hech qachon amal yozmaydi** — faqat foydalanuvchi botda «Saqlash»ni bosganda yoziladi. Tahlil
  oddiy bank xabariniki (`DraftBankMessage`), alohida parser yoki yozish yoʻli qoʻshilmaydi. Xom matn va
  token saqlanmaydi, logga, xato matniga va javobga tushmaydi.
- Token (`rzi_…`) — parol kabi sir: qiymati faqat yaratilgandagi javobda, bazada `sha256` va birinchi 10
  belgi; `token_hash`ni ilova roli oʻqiy olmaydi (SELECT ustunlar boʻyicha — butun jadvalga berilmaydi).
  U faqat `Authorization` sarlavhasida yuradi — URL'da emas, va faqat shu bitta endpointni ochadi:
  boshqa yoʻllar uni qabul qilmaydi, sessiya oʻrnini bosmaydi.
- Token bitta foydalanuvchi va bitta xonadonniki; owner, adult, proxy oʻzinikini yaratadi, koʻradi va bekor
  qiladi (boshliq ham boshqanikini koʻrmaydi), koʻpi bilan 5 ta faol (`409 limit_reached`, `ingest_tokens`);
  bola va viewer — `403`. Tekshirish — tizim yoʻlida (`AuthenticateIngestToken`: auth, 4-qoida), har
  soʻrovda qaytadan: bekor qilingan token, bloklangan foydalanuvchi, tugagan aʼzolik, yozmaydigan rol yoki
  arxivlangan xonadon — hammasiga bir xil `401`, sababi aytilmaydi. Keyingi ish foydalanuvchi nomidan
  (`store.WithUser`). Chegara — har IP'ga daqiqasiga 60 ta (ketma-ket 20 ta), token tekshiruvidan oldin.
- Javob holati: `draft_sent`; `parsed` — oʻqildi, lekin chatga yetmadi (bot oʻchiq yoki hali tayyor emas —
  deploydan keyingi soniyalar — yoki Telegram xatosi): hech kim koʻrmagan qoralama bazada qoldirilmaydi
  (`PushBankDraft`), shu matnni qayta yuborish mumkin;
  `duplicate` — shu xabar allaqachon amal boʻlib yozilgan, qayta yuborilmaydi. Oʻqilmagan matn — `422`.
- **Koʻprik** (`tools/tg-bridge`) egasining *shaxsiy* Telegram akkauntiga MTProto bilan ulanadi va faqat
  `TG_SOURCE_BOTS`dagi botlardan kelgan xabarni ishlatadi: boshqa chatlarniki oqimda darhol tashlanadi,
  Telegram'da hech narsa yuborilmaydi va oʻzgartirilmaydi. Serverga faqat ingest endpointi orqali gapiradi.
  - Alohida modul: `gotd/td` va boshqa bogʻliqliklari `rozgor-api`ga kirmaydi, prod image va compose'da
    yoʻq. Lekin u `.md` emas: faqat koʻprik oʻzgargan PR ham birlashtirilganda prod'ni qayta deploy qiladi.
  - `.tg-session.json` — butun Telegram akkauntiga kirish; u, `.env` va `.tg-state.json` git'ga tushmaydi,
    Claude ularni ochmaydi va koʻchirmaydi. Kirish kodi va 2FA parolini faqat egasi terminalda kiritadi.
  - Xabardan diskka faqat raqami, logga faqat bot nomi, raqami, uzunligi va natijasi yoziladi; serverga
    yuborishdagi tarmoq xatosining matni ham chiqarilmaydi (`%T`). Yangi log qatori shundan chiqmaydi.
  - Prod manzili — `https://rozgor.noesis.uz`: `http://`da token ochiq ketadi (kod buni rad etmaydi).
  - Xabarlar har bot boʻyicha qatʼiy tartibda yetkaziladi (`lane.go`): kursor (`.tg-state.json`, bitta raqam)
    faqat xabar hal boʻlgandan keyin suriladi — keyingisi oldin ketsa, yetmagani abadiy yashirinardi. Server
    javob bermasa (ulanish yoʻq, `404`, `429`, `502–504` — deployda ham) navbat kutadi va 15 soniyadan 1
    daqiqagacha oraliq bilan cheksiz urinadi; kutayotgan matn faqat xotirada, qayta ishga tushganda
    Telegram'dan olinadi. Server xabarning oʻzini rad etsa (`500` va shu kabi) yoki qoralama chatga yetmasa
    (`parsed`), 30 urinishdan (~yarim soat) keyin u oʻtkazib yuboriladi va logda raqami yoziladi. Ishga tushganda va Telegram oqimi oraliqni tashlab
    ketganda (`OnTooLong`: kompyuter uzoq uxlagan) avval tarix oʻqiladi, jonli xabar undan keyin ketadi;
    bitta oʻqishda koʻpi bilan `TG_BACKFILL_LIMIT` ta — eskirogʻi yuborilmaydi (logda aytiladi).
- Maʼlum cheklov: sanasi ham, qoldigʻi ham, raqami ham yoʻq xabarning `clientId`si tasodifiy — qayta
  yuborilsa ikkinchi qoralama chiqadi. Birinchisi yozilgan boʻlsa, ikkinchisini saqlashda oʻxshash amal
  ogohlantirishi chiqadi.

## Tungi zaxira

- Model `rozgor-api/migrations/0008_backup.sql` boshida. Nusxani ilovaning oʻzi oladi
  (`internal/backup`): alohida konteyner ham, `pg_dump` ham yoʻq (distroless image).
- Nusxada faqat maʼlumot bor; sxema migratsiyalardan tiklanadi. Jadvallar roʻyxati kodga yozilmaydi —
  katalogdan olinadi. Yangi turdagi obyekt (boʻlaklangan jadval, materialized view) qoʻshilsa,
  nusxa olish xato bilan toʻxtaydi: jim tashlab ketilmaydi.
- Fayl har doim shifrlangan va faqat `BACKUP_CHAT_ID` ga (shaxsiy chat) ketadi: unda hamma
  xonadonlarning maʼlumoti bor. Maʼlumot logga va xato matniga tushmaydi, fayl serverda saqlanmaydi.
- Fayl standart vositalar bilan ochiladi (`openssl enc`, `gunzip`, `psql`); format oʻzgarsa,
  DEPLOY.md'dagi ochish va tiklash buyruqlari ham shu oʻzgarish bilan birga yangilanadi.
- Shifrlangan nusxa `MaxSize` (49 MB, Telegram bot 50 MB gacha qabul qiladi) dan katta boʻlsa,
  boʻlaklarda ketadi: `<fayl>.part01`, `.part02` … (koʻpi bilan `MaxParts` = 20), oxirgisidan keyin
  nechta boʻlak ekanini aytadigan xabar. Boʻlaklar oddiy kesimlar — `cat` bilan qoʻshilgach fayl
  odatdagidek ochiladi. Nusxa diskda va xotirada yigʻilmaydi: avval bitta fayl sifatida yuboriladi,
  chegaradan oshsa — bu yuklash oxiriga yetmasdan uziladi (hech narsa yetkazilmaydi) va nusxa boshidan
  boʻlaklab olinadi; oldingi tungi nusxa chegaradan katta boʻlgan boʻlsa — darhol boʻlaklab. Bir tunda
  20 boʻlakka sigʻmasa — `ErrTooLarge`, chatdagi boʻlaklar toʻliq emas deb ogohlantiriladi.
- CI har safar nusxani haqiqiy `psql` bilan boʻsh bazaga tiklab, hamma jadvalni solishtiradi va
  faylni haqiqiy `openssl` bilan ochadi. Bu test yiqilsa — zaxira ishonchsiz: sababi topiladi,
  test chetlab oʻtilmaydi.

## Amallar eksporti: CSV va Excel

- Ikki format bitta yoʻldan: sahifalash (`exportTransactions`) va qator modeli (`exportRow`)
  `internal/planning/export_csv.go`da; `export_xlsx.go` faqat Excel koʻrinishini yozadi. Ustunlar,
  oraliq (≤ 400 kun), ruxsat va izolyatsiya ikkalasida bir xil — yangi ustun ikkalasiga birga qoʻshiladi.
- `.xlsx` faqat stdlib bilan (`archive/zip`, `compress/flate`, qoʻlda yozilgan XML) va oqim bilan:
  varaq — oxirgi zip yozuvi, qatorlar sahifa-sahifa siqiladi, har sahifadan keyin sync flush.
  Umumiy matnlar jadvali (`sharedStrings`) ishlatilmaydi — faqat `inlineStr`; butun varaqni xotiraga
  yigʻadigan yoʻl qoʻshilmaydi.
- Katakchalar turlangan: sana — Excel seriya kuni (1900 tizimi), vaqt — kun ulushi, ikkalasi xonadon
  mintaqasida; summa — asosiy birlikdagi son (ikki kasr, `#,##0.00`), valyuta alohida ustunda.
  Bu faqat koʻrsatish: ledger summalari oʻzgarmaydi.
- Formula: inline matn hech qachon formula emas (`<f>` yozilmaydi); `=`, `+`, `-`, `@` bilan
  boshlangan matn qoʻshimcha `quotePrefix` uslubini oladi. XML 1.0 da yoʻq belgilar tashlanadi,
  Excelning `_xHHHH_` qochirishi qochiriladi; katakcha haqidagi qarorlar tozalangan matn boʻyicha.
- Varaq koʻpi bilan `MaxSheetRows` (1 048 575) amal sigʻdiradi: undan koʻpi — validatsiya xatosi
  (`to: out_of_range`), qatorlari kesilgan "toʻliq" fayl hech qachon chiqmaydi.
- Bot orqali: turi baribir `export_csv`, payloadda `format` (boʻsh — CSV, `xlsx` — Excel); har format
  uchun alohida pending kalit. Web'da standart — Excel, `?format=csv` — CSV.

## PWA ikonkalari

- Asl nusxa — SVG (`rozgor-web/public/icon.svg`, `icon-maskable.svg`). PNG'lar undan yasalgan nusxa:
  `icon-192.png`, `icon-512.png` (any), `icon-maskable-512.png` (maskable), `apple-touch-icon.png`
  (180 px, `icon.svg` burchaklari yumaloqlanmagan holda: iOS burchakni oʻzi yumaloqlaydi, shaffof
  joyni qora qiladi). SVG oʻzgarsa, PNG'lar shu PR'ning oʻzida qayta yasaladi.
- Yasash: headless brauzer (Edge/Chrome, `--default-background-color=00000000`) SVG'ni HTML sahifada
  aynan kerakli oʻlchamda chizadi, skrinshot oʻsha oʻlchamga qirqiladi va yoʻqotishsiz siqiladi.
  Natija koʻz bilan SVG bilan solishtiriladi; maskable belgisi markazdan 40% radiusli xavfsiz doiradan
  chiqmaydi.
- `scripts/build-sw.mjs` ikonkalar roʻyxatini qoʻlda yuritmaydi: manifest (`icons`, `shortcuts`) va
  `index.html` dagi `icon`/`apple-touch-icon` havolalaridan oladi va keshga qoʻshadi. Nomlangan fayl
  yoʻq boʻlsa yoki PNG oʻlchami `sizes` bilan mos kelmasa — build yiqiladi.

## Gap — navbatli jamgʻarma

- Model `rozgor-api/migrations/0009_gap.sql` boshida. Gap — `circle_pots` qatori (`kind = 'gap'`,
  gap raqami = ish raqami); sozlamalari `circle_gaps`da, navbat `circle_gap_rounds`da; toʻlov —
  oddiy `transfer` yozuvi `gap_round` bilan. Alohida "gap ledgeri" yoʻq: tasdiqlash, rad etish va
  xabarlar — umumiy ishdagidek (`internal/circle/gap.go`). Doira maxfiylik qoidasi oʻzgarmaydi.
- Badal xarajat emas, navbatda olingan pul daromad emas (qarz qoidasidagidek): gap toʻlovi hech
  qachon `expense`/`income` boʻlib yozilmaydi (gapni tasdiqlashda `record` — `422 not_allowed`).
- Xonadon xohlasa toʻlovni oʻz hisoblari orasidagi `transfer` qilib yozadi (model
  `rozgor-api/migrations/0017_gap_ledger.sql` boshida, kod — `internal/circle/gap_ledger.go`):
  toʻlovda `record` — tanlangan hisobdan xonadonning «Gap: nom» hisobiga, tasdiqlashda `gapRecord` —
  teskarisi. Gap hisobi (`circle_gap_accounts`: xonadon va gap juftiga bitta; turi `other`, umumiy,
  gap valyutasida) birinchi shunday yozuvda ish qulfi ostida ochiladi, nomi yozgan odamning tilida
  (`i18n.GapAccountPrefix`, gap nomi oʻgirilmaydi). Qoldigʻi — xonadonning gapdagi holati (musbat:
  bergani olganidan koʻp), hamma toʻlov yozilsa gap oxirida nol. Gap hisobini (istalgan gapnikini)
  tanlash — `422 gap_account`; arxivlangan gap hisobiga yozilmaydi (`422 archived`, maydon
  `record`/`gapRecord`). Bogʻlanish yoʻq: gap yozuvi keyin tuzatilsa, rad etilsa yoki oʻchirilsa,
  ledgerdagi oʻtkazma qoladi (umumiy ishdagi `record` kabi). `GapDetail.ledgerAccounts` — faqat
  foydalanuvchi ledgerini oʻqiy oladigan xonadonlarniki; doiradagi boshqa xonadon bu hisob borligini
  ham bilmaydi. Bot yozmaydi (faqat ilova).
- Navbat oluvchisi oʻziga badal bermaydi: navbatda n − 1 toʻlovchi. Badal, valyuta, davr va
  boshlanish sanasi keyin oʻzgarmaydi; ishtirokchilar toʻplami ham (faqat tartib).
- Navbat oʻzgarishi faqat kelgusiga: muddati kelgan (bugun yoki oʻtgan, `Asia/Tashkent`) yoki toʻlovi
  bor navbatning oluvchisi oʻzgarmaydi. Toʻlov navbat oluvchisiga va faqat badal summasida —
  buni baza ham tekshiradi (tashqi kalit, trigger); bir xonadonning bir navbatda bittadan ortiq rad
  etilmagan toʻlovi yoʻq. Toʻlovchi koʻrgan oluvchini yuboradi (`toHouseholdId`, botda tugma
  ichida): navbat oʻzgargan boʻlsa — `409 recipient_changed`; eslatmaning dedupe kaliti va
  yetkazishdagi tekshiruvi ham oluvchini oʻz ichiga oladi.
- Gap qarorlari (tasdiqlash) ish qulfi ostida — "navbat yigʻildi" bir vaqtdagi tasdiqlarda yoʻqolmaydi.
  Tugamagan gap faqat toʻlovsiz boʻlsa yopiladi (bekor qilish), aks holda `409 unfinished`.
  Haftalik gapda eslatma 6 kundan oldin emas.
- Gap umumiy ish ekranlari va roʻyxatlariga kirmaydi: `listPots` va bosh sahifa holatlari uni
  chiqarib tashlaydi; umumiy yozuv qoʻshish va ishni tahrirlash gapda — `409 gap`. Ochiq gap
  navbatidagi xonadon doiradan chiqa olmaydi (`409 gap`, birinchi sabab).
- Eslatma (`circle_gap_due`) — rejalashtirgich, toʻlamagan xonadonning owner/adult aʼzolariga;
  "navbat yigʻildi" (`circle_gap_paid`) — tasdiqlash tranzaksiyasining tor tizim qadami, oluvchi
  xonadonga. Hech biri pul yozmaydi.

## Sirli xarajat

- Model `rozgor-api/migrations/0010_secret_expense.sql` boshida. Yashirish oʻqishda emas,
  **yozishda** (muhrlash): ochilgunga qadar amalning toifasi va toifa yozuvi xonadonning
  "Sirli xarajat" tizim toifasida (`system_key = 'secret'`, arxivlangan), izohi boʻsh. Haqiqiy
  toifa va izoh `secret_expenses`da, uni RLS faqat muallifga (`created_by`) koʻrsatadi — boshliqqa
  ham emas. Shuning uchun amal yoki yozuvlarni oʻqiydigan har qanday yoʻl (yangisi ham) sirni
  oʻzi koʻrmaydi; yangi oʻqish yoʻlida maxsus shart yozilmaydi va `secret_expenses` qoʻshib
  oʻqilmaydi.
- Haqiqiy maʼlumotni muallifga faqat `internal/ledger` qaytaradi va faqat
  `ledger.ShowOwnSecrets` bilan belgilangan kontekstda (amal endpointlari: roʻyxat, bitta amal,
  yaratish, tahrirlash). Bot, eksport, xulosa, tahlil, byudjet, guruhga hisobot va xabarnomalar
  muallif uchun ham sirli holda qoladi: bu kontekst u yerlarga berilmaydi.
- Summa, sana, hisob, aʼzo va hisob balansi hammaga koʻrinadi; yigʻindilarda summa "Sirli
  xarajat" qatorida (toifa byudjeti hisoblamaydi, umumiy byudjet hisoblaydi).
- Sir faqat amal **yaratilganda** qoʻyiladi (keyin `secretUntil` — 422): hammaga koʻringan amal
  hisobot, eksport va oʻrganilgan iboralarga chiqib boʻlgan. Takroriy `clientId` sirlilik va sana
  bilan ham solishtiriladi (farq — 409). Sirli xarajat oflayn navbatga qoʻyilmaydi.
- Audit toʻliq: `before/after` — sirli hol, haqiqiy toifa, izoh va sana — `audit_log.hidden`da
  (`ledger.auditSecret`; yaratish, tahrirlash, oʻchirish, ochilish). Ilova roli `hidden`ni faqat
  yozadi, oʻqiy olmaydi: `audit_log`ga SELECT ustunlar boʻyicha berilgan. **Hech bir migratsiya
  `GRANT SELECT ON audit_log` (butun jadval) bermaydi**; audit jurnalini oʻqiydigan yangi yoʻl
  (API, eksport, bot) `hidden`ni oʻqimaydi va sirli amalni sirli holida koʻrsatadi.
- Ochilish — rejalashtirgich (`ledger.RevealSecrets`, har daqiqa): xonadon vaqtidagi sana
  `secret_until`ga yetganda toifa, toifa yozuvi va izoh joyiga qaytadi (audit:
  `transaction.reveal`). Pul harakatlanmaydi. Muallif sirni oʻzi ham olib tashlaydi.
- Ochilgunga qadar amalni faqat muallif oʻzgartiradi va oʻchiradi (403; bazada
  `transactions_guard_secret`). Faqat `expense`; chek, kommunal, takrorlanuvchi qoida, ichki qarz,
  tasdiqlash va komissiya bogʻlanishi bilan birga boʻlmaydi; bola sirli xarajat yozmaydi.
  Bazaning commit tekshiruvi (`secret_expense_shape`) ishga tushsa — ledger'da xato bor.
- "Sirli xarajat" toifasi ilova roli uchun oʻzgarmaydi (403, bazada trigger) va tanlash
  roʻyxatlariga tushmaydi (arxivlangan). Tungi zaxira (`internal/backup`) `secret_expenses`ni ham
  oladi — bu bazaning nusxasi, koʻrinish emas.
- Botda: `/sirli <yozuv>` (`internal/bot/secret.go`, faqat shaxsiy chatda; guruhda rad, bola — rad,
  viewer — rad, proxy — ledger ruxsat bergani uchun mumkin). Sir faqat yaratishda qoʻyilgani uchun
  sana tanlanmaguncha hech narsa yozilmaydi: matn tezkor yozuvdek tahlil qilinadi (`resolveEntry`),
  natija xotiradagi qoralamada (`Drafts`, `draftSecret`), sana — tugma yoki yozilgan sana
  (`askSecretDate`, xonadon vaqtida, ertadan 366 kungacha). Yozish — bitta `CreateTransaction`,
  `clientId` `/sirli` xabaridan (qayta bosish, qayta kelgan xabar bir marta yozadi). Oddiy yozuvning
  boshqa taʼsirlari yoʻq: ibora oʻrganilmaydi va ishlatilgani sanalmaydi (`PeekAlias`), kommunalga
  bogʻlanmaydi, byudjet satrlari, toʻyona tugmasi va tuzatish tugmalari yoʻq — faqat "Oʻchirish";
  muhrlangan amalning boshqa tugmalarini bot rad etadi (ilovada oʻzgartiriladi). Haqiqiy toifa va izoh
  faqat muallifning shaxsiy chatidagi qoralama va "yozildi" xabarida, qoralamaning oʻzidan; bot
  `ShowOwnSecrets` qoʻymaydi.

## Choʻntak puli

- Model `rozgor-api/migrations/0011_pocket_money.sql` boshida: `pocket_money_rules` (ota-onaning
  hisobidan bolaning hamyoniga haftalik yoki oylik summa) va `pocket_money_payments` (qaysi muddat
  qaysi oʻtkazma bilan berilgan). `recurring_rules` kengaytirilmagan — sababi migratsiya boshida;
  kalendar (`recur.Schedule`), xabarnoma navbati va ledger umumiy.
- Qoida pulni oʻzi oʻtkazmaydi: muddat kuni (va ikki kundan keyin bir marta) qoidani yaratgan
  aʼzoga, u endi owner/adult boʻlmasa — boshliqlarga eslatma (`pocket_due`, faqat rejalashtirgich).
  «Oʻtkazish» → `ledger.Service.PayPocketMoney`: bitta `transfer` (`purpose = allowance`), bogʻlanish
  va muddatni surish bitta tranzaksiyada, qoidaning qator qulfi ostida. Bitta muddat bir marta hal
  qilinadi (`pocket_money_payments` kaliti): toʻlangan — qayta bosish oʻsha oʻtkazmani qaytaradi;
  oʻtkazib yuborilgan yoki oʻtkazmasi oʻchirilgan (`transaction_id` NULL) — qaytadan toʻlanmaydi
  (`moved`), tahrir ham muddatni unga qaytarmaydi. Oʻtkazib yuborish ham toʻxtatilgan, arxivlangan va
  tugagan qoidani rad etadi.
- Toʻlashda ikkala hisob qayta tekshiriladi (faol; qabul qiluvchi — bolaniki, manba — bolaniki emas);
  toʻlab boʻlmaydigan qoidaga eslatma yuborilmaydi (navbatga qoʻyishda ham, yuborishdan oldin ham).
- Choʻntak puli oʻtkazmasi tasdiq kutmaydi (`confirm_status = none`): bolaga «Choʻntak puli keldi»
  (`pocket_money`) boradi — oʻtkazma bilan bitta tranzaksiyada, alohida tor `notifications` siyosati
  bilan; virtual aʼzoga hech narsa. Bola qoidalarni koʻrmaydi (API `403`, RLS ham): qoida manba
  hisobni nomlaydi.
- Ruxsat: oʻqish — owner, adult, proxy, viewer; yaratish, tahrirlash, oʻtkazish, oʻtkazib yuborish —
  faqat owner, adult. Qabul qiluvchi — faol bola aʼzoning hisobi (`toAccountId: not_child`), manba —
  bolaning hamyoni emas (`accountId: child_wallet`), ikkalasi bir valyutada.
- Oʻtgan davrlar uchun pul soʻralmaydi: birinchi muddat bugundan (va `startsOn`dan) keyingi mos
  sana; toʻxtatilgan, arxivlangan yoki tugagan qoida qayta faol boʻlganda ham shunday. Oʻtkazma
  oʻchirilsa faqat bogʻlanish uziladi, muddat ortga qaytmaydi. Eʼtiborsiz qolgan faol qoida esa eski
  muddatida turadi: «Oʻtkazish» bitta davrni toʻlaydi, avtomatik oʻtkazib yuborish yoʻq.
- Bir nechta muddat yigʻilsa (`dueCount` ≥ 2; bugungacha, `endsOn`gacha; oxirgisi — `latestDueOn`)
  «Faqat oxirgisini oʻtkazish» (`skipEarlier`, botda `/chontak` dagi `zr` tugmasi) oldingi muddatlarni
  oʻtkazib yuboradi (`transaction_id` NULL, audit `pocket_money_rule.skip`) va tanlanganini toʻlaydi —
  qator qulfi ostida, bitta tranzaksiyada: toʻlov rad etilsa hech narsa oʻtkazib yuborilmaydi.
  Bugundan keyingi muddat — `422 dueOn: out_of_range`, jadvalda yoʻq sana — `409 moved`. Eslatmalar
  oʻzgarmagan (eng eski toʻlanmagan muddat boʻyicha).

## Xonadonlararo kommunal

- Model `rozgor-api/migrations/0012_shared_utilities.sql` boshida, kod — `internal/circle/utilities.go`.
  Xonadon (owner/adult) oʻz xizmatlaridan birini oʻzi aʼzo boʻlgan doiraga ulashadi; doiradagi
  boshqa xonadon shu oyni (yoki oʻtgan oyni) toʻlaydi, xizmat egasi tasdiqlaydi yoki rad etadi.
- Doiraga faqat shular koʻrinadi (`SharedUtility`): xizmat turi va nomi, obyekt nomi, hisob
  raqamining oxirgi 4 belgisi (raqam 4 belgidan uzun boʻlsa), toʻlov kuni, joriy oy, kutilgan summa
  (egasi `show_amount` bilan yashira oladi — summa sarfni bildiradi) va oy toʻlanganmi. Ularni
  ilova tor tizim qadamida (`sharedDetails`) RLS ostida koʻrsatilgan ulashishlar boʻyicha oʻqiydi;
  koʻrsatkich va tarif qadamdan chiqmaydi (faqat hisoblangan summa). Yangi maydon qoʻshish — shu
  roʻyxatni kengaytirish, maxfiylik testlari bilan.
- Toʻlov toʻlovchi ledgerida oddiy `expense` (`internal/ledger` orqali; standart toifa
  "Ota-onaga yordam" — `parents_help`, birinchi toʻlovda `app_parents_help_category` bilan ochiladi)
  va doirada `circle_utility_payments` yozuvi (bitta xarajat — bitta yozuv; xizmat nomlari toʻlov
  paytidagidek nusxalanadi va xabarlar faqat shu nusxani koʻrsatadi). Xizmat egasining ledgeriga
  hech narsa yozilmaydi. Toʻlovchi `pending` toʻlovni qaytarib oladi (xarajat qoladi) yoki
  xarajatni oʻchiradi (yozuv kaskad bilan ketadi); bunday xarajatni faqat toʻlovchining owner/adult
  aʼzosi tahrirlaydi va oʻchiradi (`transactions_circle_payment_guard`). Yozuv oʻchsa A jurnalida
  iz qoladi, tasdiqlangani oʻchsa A ga xabar boradi (`circle_utility_payments_removed` trigger —
  tizim yoʻli). Summa tuzatilsa — yozuv oʻzgarmaydi.
- RLS: xom toʻlov qatorlarini faqat doiradagilar koʻradi; A ning viewer/proxy aʼzolari holat
  yigʻindisini `app_shared_utility_paid` orqali oladi. Yozish faqat faol ulashishga
  (`app_share_payable`).
- Tasdiqlangan toʻlov xizmat egasida oy hisobini yopadi: `UtilityStatus.sharedPaidThisMonthMinor`
  va bill eslatmasi (`notify.utilityBillOpen`). Kutayotgan yoki rad etilgani — yopmaydi.
- Xabarlar (`circle_utility_payment`, `..._rejected`, `..._removed`) faqat tizim yoʻlida navbatga
  qoʻyiladi (`utility_notices.go`, oʻchirilgani — trigger), payload faqat doirada koʻrinadigan
  narsalardan; botda tasdiqlash tugmalari.
- Ulashish toʻxtatilsa yoki xonadon doiradan chiqsa, xizmat darhol yashiriladi (`404`); qayta
  qoʻshilgan xonadonning eski ulashishlari qaytmaydi (`shared_at >= joined_at`).

## Chekdagi mahsulotlar (summa va qatorlar soliq tizimidan)

- Model `rozgor-api/migrations/0013_receipt_items.sql` boshida.
- **Ochiq aytilgan holat:** parser (`smartentry.ParseReceiptPayment`) faqat ochiq manbalar (rasmiy
  sahifaning ochiq JS kodi, ochiq loyihalardagi namunalar) asosida yozilgan va **haqiqiy chek bilan
  hech qachon sinalmagan**. Rasmiy sahifa (`ofd.soliq.uz/check` — maʼlumotsiz JavaScript ilovasi)
  maʼlumotni `POST https://new-ofd.soliq.uz/api/payment` dan oladi va bu soʻrovni oʻz kodiga
  tikilgan kalit bilan **imzolaydi**; biz imzo qoʻymaymiz va uni chetlab oʻtmaymiz, shuning uchun
  imzosiz soʻrovimizni manba **katta ehtimol bilan rad etadi**. Funksiya standart holda **oʻchiq**
  (`RECEIPT_FETCH_URL` boʻsh) va egasi haqiqiy chek bilan tekshirmaguncha oʻchiq qoladi. Rad
  etilsa — eski yoʻl: summani foydalanuvchi kiritadi.
- Bu ilovaning foydalanuvchi nomidan tashqi xizmatga yagona murojaati (`internal/receiptfetch`):
  faqat foydalanuvchi qoralamada tugmani bosganda (hech qachon fonda emas), faqat sozlangan bitta
  https manzilga, boshqa hostga yoki http'ga yoʻnaltirish rad etiladi, 10 s, javob ≤ 512 KB.
  Chegaralar: har foydalanuvchiga 10 ta ketma-ket va keyin daqiqasiga 1 ta; butun server boʻyicha
  bir vaqtda ≤ 4 ta va oʻrtacha soniyasiga 1 ta (bir zumda ≤ 5) — koʻp hisob birgalikda ham soliq
  tizimini server IP'sidan "bosib" yubora olmaydi. Server band yoki umumiy chegara toʻlgani uchun
  rad etilgan soʻrov foydalanuvchi ulushini sarflamaydi. Soʻrovda faqat chekning oʻz qismlari
  (terminal, raqam, vaqt, fiskal belgi). Javob matni, havola parametrlari va chek maʼlumoti logga
  yozilmaydi va saqlanmaydi — logda faqat xato turi ("status 403", "timeout").
- Natija yana **qoralama**: summa ochiq formaga qoʻshiladi (tanlangan toifa va hisob saqlanadi,
  boʻsh izohga doʻkon nomi), qatorlar koʻrsatiladi, foydalanuvchi tekshirib saqlaydi. Qaytarish
  cheki (`isRefund` rost yoki `refundPaymentId` bor) va avans/kredit cheki (`receiptType` ≠ 0) —
  qoralama emas. Matnlardan Unicode formatlash belgilari (Cf) olib tashlanadi. Testlar sintetik
  namunalar bilan; haqiqiy javob kelganda (shaxsiy maʼlumotsiz) qoʻshiladi.
- Qatorlar (`receipt_items`) amal bilan bitta tranzaksiyada `createTransaction.receiptItems`
  orqali, faqat `ledger` paketi yozadi. Ular pul emas: `postings`ga tegmaydi. Lekin yaratishda
  summani tushuntirishi shart: yigʻindisi summadan ≤ 1% (kamida 1 soʻm) farq qiladi
  (`lines_total`); matni birgalikda ≤ 64 KB; hisob chek valyutasida (UZS, `receipt_currency`).
  Mijozlar (web, bot) mos kelmagan qatorlarni yubormaydi — faqat summa yoziladi. Birlik narxini
  server hisoblaydi (summa ÷ miqdor, yarimdan yuqoriga). Qatorlar amal bilan birga oʻchadi (audit
  nusxasida qoladi), tahrirda tegilmaydi; qatorli amalni boshqa valyutadagi hisobga koʻchirib
  boʻlmaydi (`accountId: receipt_currency`) — qatorlar jim tashlab yuborilmaydi.
  `listReceiptItems` qatorlar saqlangan valyutani qaytaradi; mijoz uni faqat
  `Transaction.hasReceiptItems` rost boʻlsa chaqiradi.
- RLS: oʻqish — ledgerni oʻqiydiganlar, yozish — amal yozuvchilar; bola faqat oʻz hamyonidagi amal
  qatorlarini koʻradi va faqat oʻzi yozgan amalga qoʻshadi. Toʻgʻridan-toʻgʻri oʻzgartirish va
  oʻchirish huquqi yoʻq.
- Bot: `RECEIPT_FETCH_URL` berilgan boʻlsa summa soʻralgan xabarda "📥 Summani chekdan olish"
  tugmasi; doʻkon nomi izoh boʻladi, lekin ibora sifatida oʻrganilmaydi.
- Hali yoʻq: shaxsiy inflyatsiya hisobi (qatorlar — uning asosi; MXIK kodi va shtrix kod
  saqlanadi), qatorlarni tahrirlash, qaytarish va avans/kredit cheklari, imzoli soʻrov (egasining
  qarori bilan, rasmiy kirish orqali).

## Ekspert rejim (keng ekrandagi ish stoli)

- `/expert` (`rozgor-web/src/features/expert/`): tanlangan oraliqning (koʻpi bilan 400 kun) hamma
  amali bitta virtual jadvalda — bir-ikki oyni bittada ochib tartibga keltirish uchun. Faqat owner va
  adult (`expert` ruxsati; serverda `access.BatchTransactions`); 1100 px dan tor ekranda — tushuntirish.
  `AppLayout`dan tashqarida, alohida lazy chunk va oʻz matnlari (`strings.ts`, `strings.ru.ts`) bilan:
  boshlangʻich bundle'ga faqat marshrut, ruxsat va kirish havolalari tushadi. Boshlangʻich bundle
  import qiladigan fayllar (`entry.tsx`, `viewport.ts`, `data/logout.ts`) ish stolining oʻz modullarini
  import qilmaydi — aks holda qoralama modeli hamma foydalanuvchiga yuklanadi.
- Tuzilishi: `model/` — sof mantiq (qoralama, amallarga yigʻish, filtr/saralash/guruhlash, oraliq, TSV,
  klaviatura), React'siz va testlari bilan; `table/` — qoʻlda yozilgan virtual jadval (kutubxonasiz);
  `panels/`, `chrome/`, `tools/` — koʻrinish. Mantiq komponentga koʻchirilmaydi.
- Tuzatishlar **qoralamada** yigʻiladi (yamalar, oʻchirishlar, yangi qatorlar, undo/redo) va bittada
  saqlanadi. Server qiymatiga teng yama — oʻzgarish emas: qayta yuklangandan keyin qoralama shu tufayli
  oʻzi moslashadi; boshqa joyda oʻzgargan qator toʻqnashuv deb belgilanadi va hal qilinmaguncha
  saqlanmaydi. Boʻlish va birlashtirish — bogʻlam (`bundle`): toʻliq qoʻllanadi yoki toʻliq bekor
  boʻladi, bitta qatori alohida qaytarilmaydi (aks holda pul yoʻqoladi yoki ikki marta sanaladi).
- Qoralama va solishtirishdagi tekshiruv nuqtalari faqat xotirada (foydalanuvchi va xonadon kesimida),
  chiqishda tozalanadi. Brauzer xotirasiga (`rozgor.expert.view.v1`) faqat koʻrinish sozlamalari
  yoziladi — moliyaviy maʼlumot hech qachon. Qoralama foydalanuvchiga aytilmasdan tashlanmaydi.
- Koʻrinmaydigan narsa oʻzgarmaydi: tanlov har doim filtrlangan koʻrinishning ichida; koʻp qatorga
  tegadigan har harakat nechta qatorga tegishini koʻrsatadi va bitta undo qadami; oʻchirish bor yoki
  kamida 20 amalli saqlash tasdiq soʻraydi; saqlash ketayotganda qoralama oʻzgarmaydi. Begona muallifning muhrlangan sirli xarajati hamma
  yoʻlda (tahrir, ommaviy tahrir, qoʻyish, boʻlish, birlashtirish, dublikat, oʻchirish) faqat oʻqiladi.
- Saqlash — `applyTransactionBatch` (`internal/ledger/batch.go`): yaratish, tahrirlash va oʻchirish
  bitta tranzaksiyada. Har amal bitta amalli endpoint bilan **aynan bitta funksiyadan** oʻtadi
  (tekshiruv, audit, tasdiq soʻrovi, xabarnoma) — toʻplam uchun alohida yozish yoʻli yoʻq va
  qoʻshilmaydi (yagona istisno — boshlangʻich qoldiq, «Nazorat nuqtalari» boʻlimida). Boʻlish,
  birlashtirish, dublikatni oʻchirish va Excel'dan qoʻyish serverda alohida amal emas: mijoz ularni shu
  uch amaldan tuzadi.
- Toʻplam chegaralari (`batch.go` boshida): 500 amal, 2 MiB tana, 20 soniya, qulfni 5 soniyadan ortiq
  kutmaydi, xonadonda bir vaqtda bitta toʻplam (`LockClassBatch`). Sigʻmasa hech narsa yozilmaydi va
  `409 conflict`, `details.reason: retry` qaytadi; vaqt commit'dan oldin tekshiriladi — "qayta yuboring"
  deb javob berilgan toʻplam yozilgan boʻlmasligi shart. Chekli amal toʻplamda yaratilmaydi.
- 500 amaldan katta qoralama bitta «Saqlash» va bitta tasdiq bilan **qismlab** yoziladi (faqat mijozda: `splitParts` —
  `model/ops.ts`, ketma-ketlik — `data/saveParts.ts`, ikkalasi sof). Har qism — oddiy toʻplam, oʻzi toʻliq yoziladi
  yoki umuman yozilmaydi; hammasi birgalikda bitta tranzaksiya **emas**, buni tasdiq oynasi oldindan aytadi.
  - Tartib bitta toʻplamnikidek (qarz avval oshadi, keyin qaytariladi), qismlar shu tartibdan kesiladi. Birga
    boʻlishi shart qatorlar (bogʻlam, oʻtkazma va komissiyasi, xarajat va keshbegi) hech qachon ikki qismga tushmaydi;
    500 tadan katta bogʻlam saqlanmaydi va bu aytiladi.
  - Yozilmagan birinchi qismda toʻxtaydi: oldingilari yozilgan, qolgani qoralamada, xabar ikkalasining sonini aytadi.
    Server ulgurmasa (`retry`, kamida 100 amalli qism) shu va keyingi qismlar ikkiga boʻlinadi. Ekrandan chiqilsa,
    yoʻldagi qism hal boʻladi, keyingisi yuborilmaydi.
  - Har qism qoralamaning **oʻsha paytdagi** holatidan tuziladi (`flushSync` + `draftRef`); roʻyxat faqat oxirida bir
    marta yangilanadi.
- Bogʻlangan qator (`isLinkedRow`: oʻtkazma komissiyasi, xarajat keshbegi) asosiysi bilan birga oʻchirilsa, unga alohida
  `delete` yuborilmaydi — server oʻzi oʻchiradi, ikkinchi amal butun toʻplamni `404` bilan rad ettirardi. `isFeeRow`
  faqat komissiya: hisobi oʻtkazmaga ergashadi, keshbekniki esa oʻziniki.
- `expectedUpdatedAt` — `updatedAt`ning aynan nusxasi (mikrosekundgacha): mijoz uni satr holida
  saqlaydi va `Date` orqali qayta yasamaydi; farq — `409 transaction_changed`. Toʻplam javobi — har
  amalning toʻplam tugagandagi holati (oxirida qayta oʻqiladi), oʻchgani — `null`.
- Toʻplam ichida hisob balanslari xotirada kuzatiladi (har yozuvdan keyin butun tarixni qayta
  yigʻmaslik uchun) va commit'dan oldin haqiqiy yozuvlar bilan solishtiriladi — farq boʻlsa hammasi
  bekor. Shuning uchun yozuvlar (`postings`) faqat `writePostings` / `deletePostings` orqali yoziladi va
  oʻchiriladi; kaskadga yoki triggerga tayanib yozuv oʻzgartiradigan yoʻl qoʻshilmaydi.
- Qoldiqni solishtirish — `getAccountStatement` (`internal/ledger/statement.go`): har amaldan keyingi
  qoldiq yozuvlardan, SQL'da hisoblanadi (≤ 400 kun, ≤ 10 000 qator). Mijoz qoldiqni oʻzi yigʻmaydi;
  saqlanmagan qoralamaning taʼsiri "≈" bilan, taxminiy deb koʻrsatiladi. «Farqni toʻgʻrilash» mavjud
  `adjustAccountBalance`ni `expectedBalanceMinor` bilan chaqiradi: balans shu orada oʻzgargan boʻlsa —
  `409 balance_changed`, hech narsa yozilmaydi.
- Yigʻindilar: «Xulosa» paneli — serverdan (`getSummary`); pastki satr — koʻrsatilgan yoki tanlangan
  qatorlarning jadvalcha yigʻindisi, valyuta va tur kesimida (xarajat va daromad alohida; oʻtkazma, qarz
  harakati va balans amallari qoʻshilmaydi).
- Masshtab ildiz shrift oʻlchami orqali (ekspert rejimdan chiqishda tiklanadi); joylashuv pogʻonalari
  masshtablangandan keyingi kenglikka qarab: ixcham (< 1600), odatiy, keng (≥ 2400).
- Davr (`model/period.ts`, yorliqlari — `model/periodLabel.ts`): xonadon mintaqasidagi kun kalitlari,
  ikki cheti ham ichida, koʻpi bilan 400 kun. Tayyor davrlar (joriy, oʻtgan, oxirgi), kalendar (oy,
  chorak, yil), masshtab va ‹ › — sof funksiyalar; birlik chegarasi hech qachon brauzer mintaqasidan
  olinmaydi. Joriy birlik toʻliq olinadi (bugun keyinroq yozilgan qator yashirinmaydi); ‹ › kalendar
  birligini oʻz turi boʻyicha, boshqa oraliqni kunlar soni boʻyicha suradi va bugunni oʻz ichiga olgan
  birlikdan oldinga oʻtmaydi. Brauzer xotirasiga faqat tanlangan tayyor davrning nomi yoziladi
  (`periodPreset`), sana emas: ochilganda bugunga nisbatan qayta hisoblanadi. Ochilish tartibi:
  URL → saqlangan qoralamaning davri → eslab qolingan tayyor davr → standart.
- Bitta toʻplamdagi N ta oʻtkazma qabul qiluvchi aʼzoga N ta tasdiq soʻrovi yuboradi (mavjud qoida).
- Soxta server (`src/api/mockExpert.ts`) shartnomani aynan takrorlaydi (hammasi yoki hech narsa,
  versiya tekshiruvi, xato shakllari, chegaralar): shartnoma oʻzgarsa, u ham shu PR'da oʻzgaradi.

## Nazorat nuqtalari va tekshiruv belgisi

- Model `rozgor-api/migrations/0018_account_checkpoints.sql` boshida, kod — `internal/ledger/reconcile.go`.
  Nazorat nuqtasi (`account_checkpoints`) — "shu paytda (`at`) hisobda shuncha pul bor edi" degan
  daʼvo (bank ilovasi, koʻchirma, sanalgan naqd pul). Qoldiq `at`dan **qatʼiy oldingi** hamma amalga
  tegishli. Bitta hisobda bir paytga bitta nuqta (`409 checkpoint_exists`), koʻpi bilan 500 ta.
- Nuqtalar tarixni oraliqlarga boʻladi: `[oldingi.at, at)`, birinchisi — boshidan. Har oraliq oʻzicha
  isbotlanadi: ledgerdagi oʻzgarish (shu hisobga tushgan yozuvlar yigʻindisi) aytilgan oʻzgarishga
  (shu qoldiq − oldingi nuqta qoldigʻi) teng boʻlsa, oraliqda hech narsa tushib qolmagan. Shuning
  uchun eski oraliqdagi xato keyingi oraliqlarni "buzmaydi" — farq aynan qaysi oraliqda ekani koʻrinadi.
- Holat (`AccountCheckpointStatus`): `open` — farq bor; `balanced` — teng, hali belgilanmagan;
  `reconciled` — belgilangan va hamma belgi joyida; `broken` — belgilangan, lekin keyin nimadir
  oʻzgargan. Belgilash (`reconcileAccountCheckpoint`) faqat farq nol boʻlganda (`409 balance_mismatch`,
  `details`da uch raqam): oraliqdagi har amal uchun `reconciled_entries`ga belgi — amalning shu hisobga
  oʻsha paytdagi taʼsiri va vaqti. Bitta amal bitta hisobda bitta belgi oladi (oʻtkazma — ikki hisobda
  alohida).
- **Belgi holati oʻqishda hisoblanadi.** Yozish yoʻlida hech narsa belgilarni yangilamaydi — ledger
  kodi ham, trigger ham. Bitta qoida: belgi `ok` — amalning hisobga taʼsiri belgidagidek **va** amal
  hozir oʻzini belgilagan nuqtaning oraligʻida boʻlsa. `changed` — taʼsir boshqa (summa yoki hisob);
  `moved` — taʼsir oʻsha, lekin amal endi boshqa nuqtaning oraligʻida (vaqti oʻzgargan yoki chegara
  surilgan: orasiga yangi nuqta qoʻyilgan, oldingi nuqtaning vaqti oʻzgargan); `deleted` — amal
  oʻchirilgan (belgi iz boʻlib qoladi, `transaction_id` NULL — tashqi kalitning oʻz amali); belgisiz —
  oraliqqa keyin qoʻshilgan amal. Toifa, izoh va oraliq ichidagi vaqt oʻzgarishi belgiga taʼsir
  qilmaydi; qiymat joyiga qaytarilsa belgi yana `ok`. Bu qoida ikki soʻrovda yozilgan
  (`checkpointsCTE`, `transactionMarksSQL`) — biri oʻzgarsa, ikkinchisi ham. Yangi yozish yoʻli belgilar
  uchun hech narsa qilmaydi va "belgini tuzatib qoʻyadigan" kod qoʻshilmaydi: oraliqni faqat
  foydalanuvchi qayta belgilaydi (qayta belgilash belgilarni shu nuqtaga oʻtkazadi).
- Bitta belgilash koʻpi bilan 20 000 amalni qamraydi (`409 limit_reached`, `reconcile_transactions`):
  kattaroq oraliq yana bir nuqta bilan boʻlinadi. Belgilash oraliq qatorlarini hisobdan **oldin**
  qulflaydi (har ledger yozuvchisi kabi: qator, keyin hisob) — shu orada oraliqdagi amalni tahrirlash
  kutadi; tartib teskari qilinsa oʻzaro qulf (deadlock) chiqadi.
- Siyosat yumshoq (egasi qarori, 2026-12-08): tekshirilgan amal tahrirlanadi va oʻchiriladi, hech narsa
  qulflanmaydi — oraliq buzilgan deb koʻrinadi va aynan qaysi amal sababchi ekani aytiladi
  (`AccountCheckpointDetail.changes`, `unmarkedTransactionIds`; roʻyxatlar chegaralangan, `…Truncated`).
- Bu pul emas: `postings`ga tegmaydi, hech qanday amal yozmaydi. Farqni yopish — foydalanuvchining ishi
  (yetishmagan amalni kiritish, ortiqchasini oʻchirish yoki mavjud «Farqni toʻgʻrilash»).
- Nomlar: UI'da «Nazorat nuqtasi», «Tekshirilgan», «Tekshirildi deb belgilash», «Belgini olib tashlash»
  (ru: «Контрольная точка», «Сверено»). «Tasdiq» soʻzi ishlatilmaydi — u oʻtkazma va toʻlov tasdigʻi
  uchun band (`confirm_status`).
- Oʻqiladigan joylar: `Account.reconciledUntil` (belgilangan nuqtalarning eng kechi — buzilgani ham
  kiradi; oraliqlar uzluksiz ekanini bildirmaydi), `Transaction.reconciled` (har hisob uchun belgi va
  holati; sahifaga bitta soʻrov). Yangi oʻqish yoʻli
  belgilarni shu ikki maydon orqali oladi, jadvallarni oʻzi qoʻshib oʻqimaydi.
- Eski tarixni kiritish: hisobning boshlangʻich qoldigʻi amali (`opening`) keyingi hamma qoldiqni
  suradi, shuning uchun eski davr kiritilganda u tarixning boshiga, bank oʻsha paytda koʻrsatgan qoldiq
  bilan koʻchiriladi. Boshlangʻich qoldigʻi yoʻq hisobga uni faqat toʻplam yaratadi
  (`TransactionBatchOpening`, `type: opening`; bor boʻlsa — `422 accountId: opening_exists`);
  `createTransaction` bilan `opening` yaratilmaydi (`422 type: not_allowed`). Bu "toʻplam uchun alohida
  yozish yoʻli yoʻq" qoidasidan yagona istisno: boshlangʻich qoldiqning bitta amalli endpointi yoʻq,
  uning juftligi — hisob yaratish; ikkalasi ham bitta yozuvchidan oʻtadi (`recordOpening`).
- Ruxsat: oʻqish — owner, adult, proxy, viewer; yozish — owner, adult. Bola hech birini koʻrmaydi
  (yetti endpoint — `403`, `Transaction.reconciled` doim boʻsh, RLS'da bola siyosati yoʻq). Arxivlangan
  hisobda faqat yangi nuqta yaratish rad etiladi.

## Amaldan keyingi qoldiq va uning holati

- Model `rozgor-api/migrations/0022_transaction_balances.sql` boshida, kod —
  `internal/ledger/balances.go`. Har hisobga tegadigan amal javobda `Transaction.balances`
  massivini qaytaradi (saralash/tartib: `(occurred_at, id)`): hisob qoldigʻi
  (`balanceAfterMinor`, `postings` yigʻindisidan oʻqishda hisoblanadi), foydalanuvchi yoki bank
  aytgan qoldiq (`statedBalanceMinor`, `statedSource`: `manual` | `bank`), farq (`diffMinor`) va
  5 ta holatdan biri (`status`).
- Aytilgan qoldiq faqat **nazorat / maʼlumot** uchun — `postings`ni hech qachon jim oʻzgartirmaydi;
  farq chiqsa foydalanuvchi oʻzi koʻradi va hal qiladi.
- Holat ustunligi (oʻqishda hisoblanadi): `broken` («Buzilgan» — qator tekshiruvidan keyin yoki
  nazorat nuqtasi belgisi `changed`/`moved` boʻlganda hisob qoldigʻi siljigan) > `mismatch` («Farq bor»
  — `statedBalanceMinor !== balanceAfterMinor`) > `verified` («Tekshirilgan» — qator tekshiruvi yoki
  nazorat nuqtasi belgisi `ok`) > `matched` («Mos» — `statedBalanceMinor === balanceAfterMinor`) >
  `auto` («Avtomatik» — faqat ledger qoldigʻi).
- Alohida tekshirish endpointi: `PUT /api/v1/households/{householdId}/transactions/{transactionId}/balances/{accountId}`
  (`setTransactionBalance`). Qatorni `FOR KEY SHARE` bilan qulflaydi va `transactions.updated_at`ni
  oʻzgartirmaydi — shu bois `owner`/`adult` boshqa aʼzoning muhrlangan sirli xarajati balansini ham
  sir maydonlarini ochmasdan tekshirilgan qila oladi. `child` roli bu jadvalga va maydonlarga kira
  olmaydi (RLS va API'da ajratilgan).
- **Qarzga ishlamaydigan hisoblar (`Account.allowNegative`, migratsiya `0023`):** sukut boʻyicha `false`
  (bank koʻchirmasiz yoki yozuv yetishmaganda xatoni koʻrsatish uchun). `!allowNegative` hisobda
  `balanceAfterMinor < 0` boʻlsa, saqlash bloklanmaydi, lekin `/expert` (qizil katakcha, Inspektor
  eslatmasi va `negativeOnly` filtri), amal qatorlari va `/tx/new`/`/tx/:id` formalarida qizil
  ogohlantirish koʻrsatiladi.
- **PDF cheklar va bogʻlangan keshbek (PR #75, migratsiya `0024`):** Telegram bot (`.pdf` hujjat) hamda
  `POST /api/v1/households/{householdId}/bank-messages/parse-pdf` orqali sof Go PDF ajratuvchisi
  (`internal/smartentry/pdf.go`, tashqi qaramliksiz va log/saqlashsiz) matnni oʻqib `BankDraft` tuzadi;
  `existingTransactionId` (chek raqami / mazmuni boʻyicha aniq dublikat) va `possibleDuplicateId`
  (oʻxshash amal ogohlantirishi, qoidasi — "Bolalar rejimi va aqlli kiritish"da) qaytariladi. Yangi
  xarajatda `cashbackMinor` + `cashbackAccountId` berilsa, `cashback` (27-standart tizim toifasi)
  daromad amali `relatedId` bilan asosiy xarajatga bogʻlanadi va u bilan birga oʻchadi (`child` uchun
  `403`, `secretUntil` bilan `422`).
- **Chek — shakl, xabar emas** (`internal/smartentry/receiptform.go`): PDF chekda yoʻnalish soʻzi
  koʻpincha yoʻq yoki chalgʻitadi («Received date»), shuning uchun ikki kartani nomlagan oʻtkazma cheki
  tuzilishidan oʻqiladi: `Bank` — joʻnatuvchi tomoni (`expense`), `Bank.Transfer` — ikkinchi tomon.
  Belgi (➖/➕), «kelib tushdi» va qaytarish soʻzlari bundan ustun. Qaysi tomon foydalanuvchiniki ekanini
  parser emas, `ledger.bankDraft` hal qiladi: joʻnatuvchi karta hech bir koʻrinadigan hisobniki boʻlmasa va
  qabul qiluvchi aynan bittasiniki boʻlsa — `Bank.Received()` (`income`). `clientId` doim chekning oʻzidan
  (hisoblar oʻzgarsa ham oʻzgarmaydi); 12 belgidan qisqa operatsiya raqami bankning oʻz hisoblagichi —
  kalitga summa va vaqt ham kiradi. Tor ustunda ikki qatorga tushgan yorliq va qiymat `unwrapReceipt`da
  ulanadi. Yangi bank cheki — jadvallarga (`bank_tables.go`) qator va `receiptform_test.go`ga haqiqiy
  shakl; ism, karta, summa, sana va raqamlar oʻylab topilgan boʻladi.
- Avtomatik yigʻish: bank SMS (`BankEntryScreen`, Telegram bot `smart.go`/`bank_lists.go`) hamda
  ekspert rejimdagi CSV/XLSX koʻchirma importi (`tools/statement/plan.ts`) mavjud qoldiqni
  `statedBalanceSource: 'bank'` bilan saqlaydi. UI'da «Tekshirilgan» atamasi ishlatiladi («Tasdiq»
  `confirm_status` uchun band).

## Bank koʻchirmasi (ekspert rejimda)

- «Vositalar» → «Bank koʻchirmasi»: bitta hisobning koʻchirmasi (fayl yoki joylangan jadval) oʻqiladi, oʻz
  arifmetikasi tekshiriladi va yuklangan davrdagi amallar bilan **ikki tomonlama** solishtiriladi. Kod:
  `rozgor-web/src/features/expert/tools/statement/` (sof modullar: `layout`, `rows`, `chain`, `match`,
  `suggest`, `review`, `plan`, `rules`, `checkpoints`; komponentlar faqat chizadi) va `tools/files/`
  (oʻquvchilar). Koʻchirmaning oʻzi faqat web'da ishlanadi — serverga yuborilmaydi; serverda faqat izoh
  qoidalari saqlanadi (pastda). Dialog, oʻquvchilar va model — alohida lazy chunk, vosita ochilganda
  yuklanadi.
- Oʻquvchilar kutubxonasiz: `.csv`/`.tsv`/`.txt` (kodirovka — BOM, UTF-8, boʻlmasa windows-1251;
  ajratgich oʻzi aniqlanadi) va `.xlsx` (zip va XML qoʻlda: `DecompressionStream`, `DOMParser`).
  Chegaralar: fayl ≤ 10 MB, varaqda ≤ 20 000 qator va 64 ustun (ortigʻi kesiladi va aytiladi), ochilgan
  hajm ≤ 100 MiB. Eski `.xls`, parolli fayl, PDF, rasm va HTML aniq xato bilan rad etiladi — taxmin
  qilinmaydi. Son hech qachon `float` orqali oʻtmaydi (satr arifmetikasi; Excel'ning ikkilik saqlash
  qoldigʻi 15 raqamgacha yaxlitlanadi), sana — `YYYY-MM-DD` yoki `YYYY-MM-DD HH:MM:SS`.
- **Bank boti chatining Telegram eksporti** (`files/telegram.ts`): Telegram Desktop'dagi bitta chat eksportining
  JSON koʻrinishi (`result.json`, ≤ 50 MB) — HUMO Card boti xabarlaridan kanonik ustunli jadval yasaladi, har karta
  alohida varaq; keyingi hamma bosqich fayl koʻchirmasiniki, alohida yoʻl yoʻq. Bu Go'dagi `ParseBank`ning nusxasi
  **emas**: xabarlar serverga ketmasligi uchun web'da faqat bitta shakl oʻqiladi — belgilar (➖/➕ 📍 💳 🕓 💰)
  boʻyicha. Amal — aynan bitta ➖ yoki ➕ summasi bor xabar; vaqt va qoldiq xabarning oʻzidan, oʻqilmagani katakda
  yozilganicha qoladi (xato qator), eksport vaqtidan taxmin qilinmaydi.
  - Hech narsa jim tashlanmaydi: summa va karta bor, lekin shakli notanish xabarlar matni bilan roʻyxatda
    koʻrsatiladi, qolganlari (menyu, balans roʻyxati, kod, reklama, rad etilgan toʻlov) sanaladi. Yangi shakl —
    shu modulga va `telegram.test.ts`ga (raqam, karta va doʻkon oʻylab topilgan).
  - «Karta hisobi oʻzgardi» xabarida summa bor, yoʻnalish va qoldiq yoʻq: **kirim** deb olinadi (haqiqiy eksportda
    ikki yonidagi qoldiqlar solishtirib boʻladigan hamma joyda shuncha oshgan) va nechtaligi ekranda aytiladi.
    Boshqa yoʻnalishsiz xabar taxmin qilinmaydi — oʻqilmaganlar roʻyxatida. Shu summadagi ➕ xabari 2 daqiqa ichida
    ham bor boʻlsa, u takror (bittaga bitta). Hamma maydoni, qoldigʻi ham bir xil ikkinchi xabar ham takror;
    qoldiqsiz bir xil ikki xabar — ikki amal. Takrorlar soni ham ekranda.
  - Tartib — bankniki: xabar amaldan soatlab keyin kelishi mumkin va undagi qoldiq *kelgan* paytniki. Shuning
    uchun har kartada chat tartibi va vaqt tartibidan qaysi birida koʻproq qoldiq bir-biridan kelib chiqsa, oʻsha
    olinadi (`heldLinks`; teng boʻlsa — vaqt).
  - Tanlangan hisob kartasining (`cardLast4`) varagʻi oʻzi ochiladi, hisob almashsa — uniki; boshqa kartaning
    varagʻi qizil ogohlantirish bilan ochiladi (karta almashgan boʻlishi mumkin, shuning uchun toʻsilmaydi).
  - HTML eksport oʻqilmaydi (aniq maslahat bilan rad etiladi), butun akkaunt eksporti ham.
- Bank tartibi vaqt tartibidan farq qilsa (kech oʻtkazilgan amal, `chain.ts` `outOfTime`), shu qator va u kutgan
  paytdagi qatorlarga bank qoldigʻi (`statedBalanceMinor`) **yozilmaydi**: ilova vaqt boʻyicha hisoblaydi, ikkala
  raqam toʻgʻri boʻlsa ham «Farq bor» chiqardi. Nazorat nuqtasi ham faqat hamma qatorni toza ikkiga boʻladigan
  lahzaga taklif qilinadi (davrdan tashqaridagi qatorlar ham hisobga olinadi).
- Koʻchirma faqat xotirada (`data/statementMemory.ts`: foydalanuvchi va xonadon kesimida, chiqishda
  tozalanadi) — brauzer xotirasiga, URL'ga va logga tushmaydi.
- Ustunlar: sarlavha qatori birinchi 40 qatordan qidiriladi (bank fayllari sarlavha satrlari bilan
  boshlanadi) va qoʻlda oʻzgartiriladi. Maydonlar: sana, vaqt, summa (ishorali), chiqim, kirim, qoldiq
  (amaldan **keyingi**), izoh (bir nechta ustun boʻlishi mumkin), valyuta, yoʻnalish. Qoʻlda tuzilgan
  CSV uchun kanonik sarlavhalar: `sana; vaqt; summa; qoldiq; izoh` yoki
  `sana; vaqt; kirim; chiqim; qoldiq; izoh`. Sanasi ham, summasi ham oʻqilmagan qator va ulardan biri
  yoʻq jami yoki qoldiq satri («Итого», «Jami» …) — "maʼlumot emas" (sanaladi va koʻrsatiladi, jim
  tashlanmaydi); qolgan hollarda bittasi oʻqilmagani — xato qator: tuzatilmaguncha hech narsada
  qatnashmaydi. Qator raqami foydalanuvchiga fayldagidek koʻrsatiladi (`TableSheet.lines`: boʻsh
  qatorlar ham sanaladi).
- Sarlavha ustunni nomlaydi, kataklar esa unda nima borligini aytadi (`layout.ts`, `mappingFor` —
  oʻzi topilgan va qoʻlda tanlangan sarlavha qatori bitta yoʻldan oʻqiladi): sana ustuni nomlanmagan
  boʻlsa va «vaqt» deb nomlangan ustunning kataklari sana boʻlsa (`01.11.2026 01:14:34`) — u sana
  ustuni, vaqti va soniyasi bilan; izoh ustuni nomlanmagan boʻlsa, sarlavhasi hech narsani
  bildirmaydigan birinchi matnli ustun — izoh (sarlavhasi boʻyicha ataylab tashlangan «Статус», «Код»
  kabi ustun emas). «Operatsiya» / «Операция» / «Transaction» — kuchsiz soʻz: katakda boshqa maydon
  nomi boʻlmasagina izoh («Operatsiya turi» — yoʻnalish, «Операция санаси» — sana).
- Yoʻnalish soʻzlari (`rows.ts`: `directionOf`, `typeWords`): yoʻnalish ustuni boʻlsa, summa ishorasiz
  olinadi va yoʻnalishni soʻz hal qiladi. Soʻz bank iborasidan oʻzaklar boʻyicha oʻqiladi — yoʻnalishni
  aytgan birinchi soʻz («Покупка/Платеж (P2P отправка)» — chiqim, «Пополнение счета» — kirim);
  qaytarish soʻzi («Возврат», «Отмена») oʻzidan keyingi yoʻnalishni teskari qiladi («Возврат покупки» —
  kirim), yolgʻiz oʻzi — kirim. Bu taxmin, va u yashirin emas: ustundagi har xil qiymat «Yoʻnalish
  soʻzlari» roʻyxatida qatorlar soni bilan turadi (koʻpi bilan 24 ta, `TYPE_WORDS_MAX`), foydalanuvchi
  har soʻzga bir marta «Chiqim | Kirim» tanlaydi va tanlov taxmindan ustun. Yoʻnalishi aytilmagan soʻz
  («Перевод») va boʻsh katak (summasi minus bilan yozilmagan boʻlsa) tanlanmaguncha xato: hech bir
  qator jim holda ishora qoidasiga tushmaydi. Yangi bank lugʻati — oʻzaklar roʻyxatiga qoʻshimcha va
  jadval testi; toʻliq iboralar roʻyxati yuritilmaydi.
- Bank tartibi: qatorlar eskidan yangiga ishlanadi (yoʻnalish sanalardan, ular aytmasa qoldiq
  zanjiridan aniqlanadi). Bir daqiqadagi qatorlarga shu tartibda :00, :01 … soniya beriladi; vaqt
  ustuni yoʻq boʻlsa — kunning 12:00:00, 12:00:01 … lahzalari. Bu faqat tartibni saqlash uchun va
  UI'da aytiladi.
- Qoldiq zanjiri (`chain.ts`): `qoldiq[i] = qoldiq[i−1] + harakat[i]`. Uzilish turlari: `no_effect`
  (qoldiq oʻzgarmagan — rad etilgan yoki kutilayotgan toʻlov), `reversed` (yoʻnalish teskari oʻqilgan),
  `gap` (qator yetishmaydi yoki summa xato). Uzilishlar > max(3, 20 %) boʻlsa ustun zanjir emas va
  hech narsaga ishlatilmaydi.
- **Uzilish oʻrniga qator** (`fills.ts`, sof; qarori — `review.ts`): bank boti hamma amal haqida xabar yubormaydi,
  yetishmaganining summasi esa zanjirdan aniq.
  - Bir-birini yopadigan ikki uzilish (farqlari teskari, orasi ≤ 15 qator va ≤ 3 kun, kamida bittasi `gap`,
    `reversed` emas) — yetishmagan amal emas: xabar kech kelgan yoki pul ushlanib qaytgan. Ular oʻrniga hech narsa
    taklif qilinmaydi, oradagi qatorlarga bank qoldigʻi yozilmaydi, farqni `balanceAt` hisobga oladi (`Chain.pairs`).
  - Qolgan `gap` oʻrniga foydalanuvchi bosganda (`doc.filled`; bittalab yoki hammasiga) yasama qator qoʻyiladi:
    summasi — uzilish farqi (bir nechta amalning yigʻindisi boʻlishi mumkin), vaqti taxminiy — keyingi qatordan bir
    soniya oldin (ikkalasi ham ekranda aytiladi), bank qoldigʻi yoʻq, `source` manfiy. U keyingi hamma bosqichda oddiy
    qator — alohida yozish yoʻli yoʻq. Qamralgan kunlardan tashqariga tushadigani va `MAX_AMOUNT`dan kattasi taklif
    qilinmaydi.
  - Shunday amal ilovada bor boʻlsa (koʻchirma qatorlari solishtirilgach ortib qolganlardan, odatdagi moslik qoidasi
    bilan), qator oʻzi «Mos» boʻladi: qayta ochilgan koʻchirma uni ikkinchi marta taklif qilmaydi. Amal allaqachon oʻsha
    ikki qator orasida boʻlsa, vaqtiga tegilmaydi.
  - Izohi bizniki va hammasida bir xil, shuning uchun tarix ham, izoh qoidasi ham unga maqsad bermaydi va undan qoida
    saqlanmaydi (`planNewRow`): aloqasiz amallar bitta toifaga yoki oʻtkazmaga jim tushib qolmasin. Maqsad — faqat
    foydalanuvchi tanlovi yoki standart toifa.
- Solishtirish (`match.ts`) — multiset: bitta amal bitta koʻchirma qatoriga mos keladi. Taʼsir
  (`draftDelta`) aynan teng boʻlishi shart: 1) shu kun, eng yaqin vaqt; 2) ±N kun (0/1/3/5, standart 3);
  3) aynan bir lahzadagi ≥ 2 amal yigʻindisi (boʻlingan xarajat, oʻtkazma va komissiyasi). Faqat
  yuklangan davr ichidagi koʻchirma qatorlari qatnashadi, qolgani oylar boʻyicha sanab koʻrsatiladi.
  Qoralamadagi qatorlar ham "bor" hisoblanadi: vosita qayta yurgizilsa hech narsa ikki marta
  qoʻshilmaydi; oʻchirishga belgilangan qator hech narsaga mos kelmaydi. `opening` va `adjustment`
  solishtirilmaydi (bank ularni koʻrsatmaydi). «Faqat ilovada» — faqat koʻchirma qamragan kunlar
  ichidagi amallar. «Summasi farq qiladi» — mos kelish emas, taklif: har juftni foydalanuvchi hal qiladi.
- Hech narsa oʻzi yozilmaydi. Yangi qatorlar, vaqt va summa tuzatishlari qoralamaga bitta buyruq
  (bitta undo) boʻlib tushadi va odatdagi «Saqlash» bilan yoziladi; tuzatishlar oddiy katak tahriri
  qoidalaridan oʻtadi (`checkValue`) — muhrlangan sir, bogʻlam, toʻqnashuv va oʻchirishga belgilangan
  qator oʻtkazib yuboriladi va nechtaligi aytiladi. Darhol yoziladigan narsa ikkita, har biri mavjud
  endpoint orqali va alohida tasdiq bilan: nazorat nuqtalari va boshlangʻich qoldiq (pastda).
- Koʻchirmadan nazorat nuqtalari (`checkpoints.ts`): boshidagi, ixtiyoriy — har oy boshidagi va oxiridagi
  qoldiq; shu lahzada nuqta bor boʻlsa ustidan yozilmaydi (qoldigʻi boshqa boʻlsa — ziddiyat). Zanjirda
  uzilish boʻlsa ham taklif qilinadi (haqiqiy chat tarixida uzilishsiz karta deyarli yoʻq): uzilish faqat oʻzi
  turgan oraliqda farq beradi, qolganlari alohida isbotlanadi. Istalgan lahzadagi bank qoldigʻi bitta joydan —
  `balanceAt` (`chain.ts`): oʻrniga qator qoʻyilmagan `gap` uzilishining ichida u nomaʼlum (yetishmagan amal
  qaysi tomonda ekani bilinmaydi), faqat ikki cheti maʼlum — zanjirga mos kelmagan qatorning oʻzidan oldin va undan
  oldingi qatordan keyin.
- **Boshlangʻich qoldiq koʻchirma boshiga koʻchadi** (`opening.ts`, `OpeningMove.tsx`): hisob ilovada keyin ochilgan
  boʻlsa, uning `opening` amali eski qatorlardan keyin turadi va ular qoʻshilganda joriy qoldiq buziladi
  (boshlangʻich summada ular allaqachon bor). Bunday holatda «Natija» tepasida taklif chiqadi: davrdagi birinchi
  qator kunining 00:00 i va bankning shu qatordan oldingi qoldigʻi (vaqt boʻyicha: oldin boʻlib, kech oʻtkazilgan
  qatorlar qoʻshiladi) — bitta `opening` amali toʻplam orqali yangilanadi, yoʻq boʻlsa yaratiladi, bank nol
  koʻrsatsa oʻchiriladi. Hech qachon oʻzi yozilmaydi. Hisobda koʻchirma boshidan oldingi boshqa amal boʻlsa (serverda
  yoki qoralamada) yoki qoldiqni koʻchirma ayta olmasa — faqat aytiladi, qoʻlda koʻchiriladi; `opening` qoralamada
  oʻzgartirilgan boʻlsa — kutiladi. Har safar eskiroq davr ochilganda taklif yana chiqadi.
- Toifa taklifi tarixdan (`suggest.ts`): shu turdagi, izohi bir xil amallarning eng koʻp ishlatilgan
  toifasi. Arxivlangan toifa, «Sirli xarajat» va sirli amal hech qachon manba boʻlmaydi.
- Yangi qatorning maqsadi (`targets.ts`, `plan.ts`) — toifa (chiqim — `expense`, kirim — `income`) yoki
  xonadonning boshqa hisobi bilan **oʻtkazma**, yoʻnalishi koʻchirmadagidek: chiqim — shu hisobdan
  unga, kirim — undan shu hisobga. Oʻtkazma faqat faol, koʻchirma hisobi bilan bir valyutadagi boshqa
  hisob bilan (`isTransferPartner` — rejalovchi ham, tanlagich ham shu bitta qoidadan; valyutalararo
  oʻtkazma qoʻlda qoladi: koʻchirmada bitta summa bor). Oʻtkazma **faqat foydalanuvchi tanlaganda**
  qoʻyiladi — qatorga, «Shu izohli hammasiga» bilan yoki oʻzi saqlagan izoh qoidasi bilan; tarix va
  standart toifa hech qachon oʻtkazma taklif qilmaydi (bank izohi — xizmat nomi, qabul qiluvchi emas:
  xato taxmin pulni hisoblar orasida jim koʻchirardi). Tartib: qator tanlovi → izoh tanlovi → saqlangan
  qoida → tarix → standart; yaroqsiz boʻlib qolgani
  (arxivlangan hisob yoki toifa) oʻtkazib yuboriladi. Qabul qiluvchi hisob boshqa haqiqiy aʼzoniki
  boʻlsa, har oʻtkazma unga tasdiq soʻrovi yuboradi (mavjud qoida) — dialog buni qatorlar qoralamaga
  tushishidan **oldin**, nechta va kimga ekanini aytadi (kimdan soʻralishi bitta joyda:
  `model/confirmations.ts`, `confirmTarget`). Qoralamadagi oʻtkazma ikkala hisobning koʻchirmasida ham
  "bor" hisoblanadi: ikkinchi hisobning koʻchirmasida shu qator «Mos» boʻladi, ikki marta yozilmaydi.
  Tanlagich roʻyxatida qiymat — roʻyxatdagi oʻrin (`targetChoices`): toifa va hisob identifikatorlari
  toʻqnashishi mumkin, shuning uchun identifikator siljitib yoki manfiy qilib kodlanmaydi.
- **Oʻz kartalari orasidagi oʻtkazmalar** (`ownMoves.ts`, sof; `OwnMovesBar.tsx`): bank boti chatida hamma karta bor,
  shuning uchun bunday oʻtkazmaning ikkala tomoni ham bitta faylda. Izoh bu yerda hech narsani aytmaydi (bank bir xil
  xizmat nomini oddiy xarajatga ham yozadi), ikkinchi tomoni esa aytadi.
  - Juft (`src/lib/cardPairs.ts`): bir kartada chiqim, boshqasida aynan shu summada kirim, orasi ≤ 2 daqiqa. Bir-biriga juft boʻla oladigan
    qatorlar birga hal qilinadi: faqat ikki kartaniki va chiqim-kirim soni teng boʻlsa — juft; aks holda taklif yoʻq.
  - Karta hisobi — `cardLast4` boʻyicha yagona faol, bir valyutadagi hisob; topilmasa qatorlar karta boʻyicha sanaladi.
    Ikkinchi tomoni ilovada alohida amal boʻlib yozilgan (oʻsha kartaning oʻz solishtirishida mos keladigan) qator
    taklif qilinmaydi: oʻtkazma pulni u yerda ikki marta sanardi. Ikkinchi tomoni yuklangan davrdan tashqarida boʻlsa
    ham taklif yoʻq.
  - Bu faqat taklif: tugma bosilganda qatorlarga oddiy qator tanlovi (`rowPicks`) qoʻyiladi, oʻzi hech narsa oʻtkazma
    boʻlmaydi. Shunday belgilangan qator izohga bogʻliq emas: undan qoida ham, «Shu izohli hammasiga» ham chiqmaydi,
    izohga tanlangan maqsad va «Hammasi bir xil boʻlsin» uni oʻzgartirmaydi (`isMove`, `FreshList.tsx`).
- «Yangi» roʻyxatining ikki koʻrinishi (`FreshList.tsx`; mantiq — `freshGroups.ts`, sof): **izohlar boʻyicha** (bir
  yoʻnalish va bir `noteKey` — bitta satr, eng koʻp qatorlisi yuqorida) va qatorma-qator. Ikkalasi bitta tanlovni
  koʻrsatadi (`notePicks`, `rowPicks`) — guruh uchun alohida tanlov yoki yozish yoʻli yoʻq.
  - Guruhga tanlangan maqsad qoʻlda tanlangan qatorlarga tegmaydi (nechtaligi satrda, «Hammasi bir xil boʻlsin» ularni
    olib tashlaydi); hamma qatori qoʻlda tanlangan guruhda esa ularning oʻrnini bosadi. Tartib tanlovga bogʻliq emas:
    satr tanlanganda joyidan siljimaydi.
  - Kaliti yoʻq izohlar (boʻsh, faqat raqam) yoʻnalish boʻyicha bitta guruhda turadi va unga umumiy maqsad
    berilmaydi: bunday qatorlar bir-biriga aloqador emas.
  - «Aniq» — tanlov, qoida yoki tarixdan kelgan maqsad; standart toifa aniq hisoblanmaydi (`freshProgress`).
  - Koʻrinish tanlanmaguncha 40 qatordan boshlab va guruhlash qadamlarni kamida ikki baravar qisqartirsa — izohlar
    boʻyicha (`defaultView`); tanlov koʻchirma bilan xotirada (`freshView`).
- **Izoh qoidalari** — bir marta qilingan tanlovni keyingi davr, karta va koʻchirmalar uchun eslab
  qolish: «shu yoʻnalishdagi qatorning izohi shunday boʻlsa — shu toifa» yoki «shu hisob bilan oʻtkazma».
  Model `rozgor-api/migrations/0019_statement_rules.sql` boshida; server — `internal/statementrule`
  (`ledger`da emas: bu pul emas, sozlama), web — `tools/statement/rules.ts` (sof), `RuleManager.tsx`,
  `data/useStatementRules.ts`.
  - Server qoidani faqat saqlaydi va tekshiradi (`…/statement-rules`, faqat owner va adult; proxy,
    viewer va child — `403`, RLS'da ham ularga siyosat yoʻq). Koʻchirma qatorlari bilan solishtirish — mijozda:
    koʻchirma serverga bormaydi. Bank xabarida esa serverda (pastda). Qoida hech narsa yozmaydi — u qoralama qatoriga maqsad beradi, xolos. Qoida matni — bank
    izohining boʻlagi: logga, xato matniga va `audit_log`ga tushmaydi.
  - Moslik ikki tomonda ham `noteKey` orqali (registr, raqamlar va belgilar hisobga olinmaydi): `exact` —
    kalitlar teng; `contains` — qator kalitida qoida kaliti bor (kamida 3 belgi). Server faqat boʻshliqlarni
    tozalaydi va noyoblikni registrsiz tekshiradi; mijozning kaliti undan qoʻpolroq, shuning uchun
    takrorni mijoz oʻzi oldini oladi (`sameRule`: bor qoidaning maqsadi almashtiriladi, ikkinchisi ochilmaydi).
  - Qamrov: `accountId` — faqat shu hisobning koʻchirmasida, `null` — har qanday hisobda. Oʻtkazma
    qoidasi **doim bitta hisobga bogʻlangan** (ikkinchi tomon qaysi hisobning koʻchirmasi ekaniga bogʻliq)
    va faqat oʻsha hisobning koʻchirmasida qoʻllanadi; toifa qoidasi standart holda hamma hisobga.
  - Qoʻllash (`usableFor`): maqsad **hozir** tanlab boʻladigan boʻlsa — rejalovchining oʻz predikatlari
    bilan (`suggestable`, `isTransferPartner`); yaroqsiz qoida yoʻqdek oʻtkazib yuboriladi va boshqaruv
    oynasida sababi bilan koʻrsatiladi. Bir qatorga bir nechtasi mos kelsa bittasi yutadi: `exact` →
    shu hisobniki → uzunroq kalit → kichikroq `id`. Indeks qoidalar roʻyxatiga bir marta quriladi,
    qator esa har xil `yoʻnalish|kalit` uchun bir marta yechiladi (20 000 qator × 500 qoida).
  - Saqlash — foydalanuvchining ochiq harakati: «Qoida qilib saqlash» (qoʻlda tanlangan qator ostida)
    yoki boshqaruv oynasi («Izoh qoidalari»: roʻyxat, tahrir, oʻchirish, `contains` uchun jonli
    koʻrik — shu koʻchirmaning nechta yangi qatoriga mos). Tanlovlar oʻzi qoidaga aylanmaydi: bir
    martalik tanlov keyingi koʻchirmalarni ifloslamasin. Oʻtkazma qoidasi saqlashdan oldin ogohlantiradi;
    qoida bilan oʻtkazma boʻlgan qatorlar roʻyxat tepasida sanaladi va belgilanadi — qoida pulni hisoblar
    orasida hech qachon jim koʻchirmaydi.
  - Qoidalar faqat react-query xotirasida (brauzer xotirasiga yozilmaydi, chiqishda tozalanadi);
    birinchi yuklanish tugamaguncha qatorlar rejalanmaydi, yuklanmasa — ogohlantirish va qoidalarsiz davom.
  - Xonadonda koʻpi bilan 500 qoida. Koʻchirmadan tashqari ularni faqat bank xabari qoralamasi ishlatadi
    («Bank xabarining toifasi», pastda); qoʻlda yoziladigan matn, chek va xarid — yoʻq.
- Hali yoʻq (haqiqiy namunalar kelgach, alohida PR): bank ilovalari ekranidan tanilgan matnni va
  PDF'ni oʻqish, HTML koʻrinishidagi `.xls`. Qaysi haqiqiy bank
  fayllari bilan sinalgani — `docs/HOLAT.md`.

## Bank xabarining toifasi

- Bank xabari qoralamasi (bot, avto-yuborish, web «Bank xabaridan», PDF chek) savdo nuqtasi uchun toifani uch
  manbadan, birinchi topilganidan oladi (`BankDraft.categorySource`): `phrase` — qoʻlda tanlab eslab qolingan ibora;
  `rule` — xonadonning izoh qoidasi; `history` — oxirgi 180 kunda izohi aynan shunday amallarning (kamida 2 ta) yarmidan
  koʻpi shu toifada. Hech biri boʻlmasa — bot kalit soʻzlar jadvali, keyin «Boshqa». Qoida bitta joyda —
  `rozgor-api/internal/ledger/bankcategory.go` boshida; hamma yoʻl `bankDraft` orqali, alohida taxmin qoʻshilmaydi.
- Izoh qoidasining mosligi va ustunligi koʻchirma vositasinikidek (`rules.ts`): bir savol — bir javob. `noteKey` ikki
  tilda yozilgan (Go va TS), umumiy vektorlar — `internal/ledger/testdata/notekeys.json` (ikkala test toʻplami oʻqiydi,
  CI'ning web kirishlarida bor): biri oʻzgarsa, ikkinchisi va vektorlar ham. Yagona farq — Go `exact` solishtirishda chetdagi
  tinish belgilarini tashlaydi, chunki xabar parseri ularni olib tashlaydi.
- Oʻtkazma qoidasi toifa bermaydi — `ruleTransferAccountId` qaytadi, tarixdan toifa taklif qilinmaydi va qoralama
  oʻtkazma boʻlib ochiladi (keyingi boʻlim). Hisob qoʻlda almashtirilsa yoki ikkinchi hisob arxivlansa, qoida gapirmaydi.
- «Boshqa xarajat / daromad» va «Sirli xarajat» toifalari hech qachon taklif boʻlmaydi, lekin «Boshqa»dagi amallar
  sanaladi: hammaga ishlatiladigan toʻlov xizmati (Click, Payme) toifa taklif qilmasin.
- Qoidalarni faqat owner va adult qoralamasi koʻradi (kod va RLS); proxy — ibora va tarix; bola — hech biri. Qoidalar bir
  soʻrovga bir marta oʻqiladi. Soxta server (`mockSmart.ts`, `suggestBankCategory`) qoidani takrorlaydi: oʻzgarsa, u ham shu
  PR'da oʻzgaradi.

## Bank xabari — oʻtkazma

- Oʻz hisoblari orasidagi oʻtkazma haqida ikki xabar keladi: bir kartadan chiqim, boshqasiga kirim. Alohida yozilsa,
  qoldiqlar toʻgʻri, lekin oyning xarajati ham, daromadi ham shuncha shishadi. Shuning uchun bank xabari qoralamasi bitta
  `transfer` boʻlib yozilishi mumkin. Bot — `internal/bot/bank_moves.go` (qoidalari fayl boshida), web —
  `features/transactions/smartMove.ts` va `features/smart/model.ts` (`bankMove`, `batchPairs`).
- **Oʻtkazma deb faqat uch narsa aytadi:** xonadonning izoh qoidasi; ikkinchi hisobning xabari (shu summa, teskari
  yoʻnalish, ≤ 2 daqiqa: botda — saqlanishini kutayotgan qoralama yoki shu roʻyxatdagi xabar, webda — bir marta
  qoʻyilgan xabarlar orasida); foydalanuvchining oʻzi. Nomining «P2P» ekani — faqat maslahat. Bir nechta hisob ikkinchi
  tomon boʻla olsa, hech narsa aytilmaydi. Roʻyxatdagi juftlik qoidasi ikki tilda bir xil: `pairHalves` va
  `src/lib/cardPairs.ts` (koʻchirma vositasi ham shundan) — biri oʻzgarsa, ikkinchisi ham.
- Yoʻnalish xabardan: chiqim — xabar hisobidan, kirim — xabar hisobiga; bank aytgan qoldiq oʻz hisobida qoladi. Webda
  ikkinchi hisob nomaʼlum boʻlsa boʻsh turadi (standart hisob qoʻyilmaydi).
- Bosilmaguncha hech narsa yozilmaydi va qoralama bitta tugma bilan oddiy yozuvga qaytadi (botda shundan keyin qayta
  taklif qilinmaydi: `moveNot`). Botda tugma nima uchun chizilgan boʻlsa, faqat shuni yozadi: oʻtkazmaniki alohida amal
  (`sm`, ichida ikkinchi hisob raqami), oddiy yozuvniki — `ss`; qoralama oʻzgargan boʻlsa qayta koʻrsatiladi. «Baribir
  saqlash» (`sd`) raqami — amalniki: boshqa tugmaning raqami ogohlantirishni chetlab oʻtmaydi.
- Oʻtkazma bir marta, bosilgan xabarning `clientId`si bilan yoziladi. Ikkinchi xabar uni oʻxshash amal deb topadi va
  ogohlantirishsiz yozilmaydi. «Hammasini yozish» juftni bitta oʻtkazma qiladi; qoida boʻyicha oʻtkazmani esa faqat
  yozuvchining oʻz va umumiy hisoblari orasida: boshqa aʼzoning hisobi bilan boʻlsa, qator alohida ochiladi (egasidan
  tasdiq soʻralishi mumkin, qoralama buni aytadi).
- Faqat bir valyutadagi faol hisoblar bilan; komissiya, maqsad va keshbek oʻtkazma qoralamasida yoʻq (webda formada
  kiritiladi). Bola oʻtkazma yozmaydi.

## Muntazam toʻlovlarni tarixdan topish (ekspert rejimda)

- «Vositalar» → «Muntazam toʻlovlar»: yuklangan davrdagi amallardan har oy yoki har hafta taxminan
  bir kunda qaytariladigan xarajat va daromadni (ijara, internet, obuna, maosh) topadi va mavjud
  takrorlanuvchi qoidani (`createRecurringRule`, "Kommunal va takrorlanuvchi toʻlovlar") yaratishni
  taklif qiladi. **Faqat web**: server va shartnoma oʻzgarmaydi. Kod —
  `rozgor-web/src/features/expert/tools/recurringFind.ts` (sof, qoidalari fayl boshida) va
  `RecurringView.tsx` (alohida lazy chunk).
- Manba — jadvalning hozirgi qatorlari (qoralama ham; oʻchirishga belgilangani — yoʻq): faqat oddiy
  xarajat va daromad, summasi musbat, komissiya emas, toifasi hozir tanlab boʻladigan. **Sirli amal
  hech qachon** — muallifniki ham: qoida butun xonadonga koʻrinadi, nomi va toifasi sirni ochardi.
  Kommunal xizmatga, takrorlanuvchi qoidaga yoki qarzga bogʻlangan amal ham emas (birinchisi oʻzi
  eslatadi, ikkinchisi allaqachon qoida, qarz bogʻlanishi qoidaning toʻlovida yoʻqoladi).
- Seriya: avval izoh boʻyicha (tur, valyuta, toifa, `noteKey` — kamida 3 harf; summa har xil boʻlishi
  mumkin), qolgan qatorlardan summa boʻyicha (yaqin summalar, eng kattasi eng kichigidan ≤ 1,5 marta).
  Oylik: tayanch kun 30 kunlik aylanada; kamida 3 oy, birinchi va oxirgi oy orasidagi oylarning ≥ 75 %
  ida; ikki marta toʻlangan oylar ≤ max(1, ⌊M/4⌋) — doʻkon odati seriya emas; har oydagi eng yaqini
  tayanchdan ≤ 7 kun; oxirgisi ≤ 45 kun oldin (toʻxtagan obuna taklif qilinmaydi). Haftalik: kamida 4,
  oraliqlarning ≥ 75 % i 6–8 kun, oxirgisi ≤ 10 kun oldin. Yillik topilmaydi (≤ 400 kunlik oraliq
  hech narsani isbotlamaydi). Davr 89 kundan qisqa boʻlsa qidirilmaydi — «Oxirgi 12 oy» taklif qilinadi.
- Taklif qilingan qoida: summa — oxirgi ikki toʻlov teng boʻlsa belgilangan, aks holda «har safar har
  xil»; kun — tayanch kun (qoida kuni 1–28, shuning uchun 29–31 → 28); hisob, aʼzo, nom — tarixdan;
  birinchi muddat — bugundan va oxirgi toʻlovdan keyin (oylik +15, haftalik +4 kun) keladigan jadval
  sanasi: oldinroq toʻlangan davr qayta eslatilmaydi. Forma tekshiruvi va soʻrov tanasi «Muntazam
  toʻlovlar» sahifasining oʻz funksiyalari (`features/utilities/recurring.ts`) — ikkinchi yoʻl yoʻq.
- Mavjud qoida bilan solishtirish: arxivlanmagan, turi, toifasi, valyutasi va davriyligi bir xil,
  **kuni seriya kunida** (oylik — 30 kunlik aylanada ≤ 7 kun, haftalik — oʻsha hafta kuni) va summasi
  ochiq yoki ×1,5 ichida boʻlsa — karta «Bunday muntazam toʻlov bor» deydi va qoidaga havola beradi.
  Kunsiz bir toifadagi ikki xizmat (5-kuni internet, 15-kuni elektr) bitta deb koʻrinardi.
- Qoida faqat foydalanuvchining ochiq harakati bilan yoziladi (karta → forma → «Saqlash») va darhol —
  qoralama va umumiy «Saqlash» orqali emas; u pul yozmaydi, faqat eslatadi. Yaratish — owner va adult
  (`utilities.manage`); qoidalar roʻyxati yuklanmaguncha yoki yuklanmasa yaratish tugmalari koʻrinmaydi
  (aks holda mavjud qoida takrorlanardi). «Bu emas» faqat xotirada (`ToolMemory`, chiqishda tozalanadi).

## Odatdagidan koʻp (tahlil va oylik hisobot)

- Oyning har xarajat toifasidagi sarfi shu toifaning oldingi uch oydagi odatiy sarfi bilan solishtiriladi
  (`getUnusualSpending`). Qoida va chegaralar bitta joyda — `rozgor-api/internal/planning/unusual.go`
  boshida: hammasi yozuvlardan (`postings`), bitta SQL soʻrov, qoidaning oʻzi — sof funksiya
  (`pickUnusual`). Hech narsa yozmaydi; valyutalar alohida.
- Joriy oy kunma-kun solishtiriladi: bugun N-kun boʻlsa, joriy oyning ham, oldingi uch oyning ham faqat
  1–N kunlari (`throughDay`); oʻtgan oy — butun oylar. Valyuta faqat oldingi uch oyning (butun oyning)
  har birida shu valyutada xarajat boʻlsa solishtiriladi — tarixi chala kiritilgan davr hammasini
  "odatdagidan koʻp" qilib koʻrsatmasin. Toifa: oldingi oylarning kamida ikkitasida sarf boʻlgan,
  odatdagidan ≥ 30 % koʻp, ortiqchasi odatiy umumiy xarajatning ≥ 5 % i; valyutada koʻpi bilan 5 ta.
- «Sirli xarajat» tizim toifasi hech qachon roʻyxatga chiqmaydi (umumiy xarajatga va qamrovga kiradi).
- Hisob butun sonlarda (oraliq yigʻindi va koʻpaytmalar — 128 bitli, `float` yoʻq). `usualMinor` —
  aniq (minor birlikkacha yaxlitlangan uchdan bir); mijozlar uni faqat koʻrsatishda butun birlikka
  yaxlitlaydi (web `roundToWhole`, bot `roundWhole`), foiz — serverniki.
- Koʻrinadigan joylar: «Tahlil» ekrani (tanlangan oy; jami va kesim orasida; roʻyxat boʻsh boʻlsa
  boʻlim umuman yoʻq) va oylik hisobot (bot, guruh ham): har valyutada koʻpi bilan 3 qator; xabar
  sigʻmasa avval aʼzolar, byudjetlar va maqsadlar qisqaradi. Haftalik xulosada yoʻq.
- Ruxsat — tahlil kabi (bola — `403`). Soxta server (`rozgor-web/src/api/mockPlanning.ts`) qoidani
  takrorlaydi: chegara oʻzgarsa, u ham shu PR'da oʻzgaradi.

## Tez yozish (yangi xarajat formasida)

- Summa ostidagi «Tez yozish» qatori: aʼzoning **oʻzi yozgan** (`created_by`) oxirgi 90 kundagi
  xarajatlaridagi eng koʻp «toifa + hisob» juftlari (kamida 2 marta, koʻpi bilan 6 ta; tartib — soni,
  oxirgi ishlatilgani, id'lar). Bosish toifa va hisobni qoʻlda tanlashdagi setterlar orqali qoʻyadi
  (`pickCategory`, `pickAccount` — ularning yon taʼsirlari saqlanadi) va summa boʻsh boʻlsa kursorni
  unga oʻtkazadi. Summa va izoh taklif qilinmaydi va saqlanmaydi; hech narsa oʻzi yozilmaydi.
- Qoida bitta joyda — `rozgor-api/internal/ledger/frequent.go` boshida (`listFrequentExpenses`, bitta
  SQL soʻrov). Tugma boʻlmaydi: sirli xarajat (muallifniki ham, toifa kaliti boʻyicha), komissiya,
  kommunal xizmatga, takrorlanuvchi qoidaga yoki qarzga bogʻlangan xarajat, doira kommunal toʻlovi
  (`app_is_circle_payment_tx` — doiradan chiqqan xonadonda ham), `system` manbali amal, arxivlangan
  toifa yoki hisob. Har biri oʻz yoʻli bilan yoziladi; oddiy xarajat uni chetlab oʻtardi.
- Web (`features/transactions/quickEntry.ts` — sof, `QuickEntryStrip.tsx` — faqat chizadi) har juftni
  formaning oʻz roʻyxatlari bilan qayta tekshiradi: ishlatib boʻlmaydigan narsani toʻldiradigan tugma
  hech qachon chiqmaydi. Qator faqat yangi oddiy xarajatda: tahrirda, bank xabari va chek qoralamasida,
  kommunal xizmatdan ochilgan toʻlovda yoʻq; yuklanayotganda yoki xatoda ham yoʻq (u faqat tezlatadi).
  Maʼlumot faqat react-query xotirasida, kaliti ledger prefiksi ostida (amal yozilsa yangilanadi).
- Ruxsat: owner, adult, proxy va bola (faqat oʻz hamyoni); viewer — `403`. Soxta server
  (`src/api/mockFrequent.ts`) qoidani takrorlaydi: qoida oʻzgarsa, u ham shu PR'da oʻzgaradi.

## Byudjet taklifi (tarixdan)

- `listBudgetSuggestions` (`GET …/budgets/suggestions`): joriy oydan oldingi uch butun oyning sarfidan
  har valyutaga umumiy limit va yuqori darajadagi xarajat toifalariga limit taklif qiladi. Qoida va
  chegaralar bitta joyda — `rozgor-api/internal/planning/budget_suggest.go` boshida (bitta SQL soʻrov,
  qoidaning oʻzi — sof funksiya). Hech narsa yozmaydi; byudjetni foydalanuvchi tanlagandan keyin web
  odatdagi `createBudget` bilan yozadi (toʻplam uchun alohida yozish yoʻli yoʻq).
- Oy sarfi — shu byudjet oʻsha oyda koʻrsatgan boʻladigan sarf (`listBudgets`dagi qoida: toifa — oʻzi va
  ichki toifalari, arxivlanganlari ham; umumiy — hamma xarajat, «Sirli xarajat» ham), manfiy boʻlsa 0.
  Valyuta faqat uch oyning har birida xarajat boʻlsa taklif qilinadi. Toifa: uch oyning kamida ikkitasida
  sarf va uch oylik yigʻindisi umumiyning ≥ 3 % i; valyutada koʻpi bilan 10 ta. «Sirli xarajat» hech qachon
  taklif boʻlmaydi. Taklif — oʻrtacha (uchdan bir, yarmidan yuqoriga) ikki muhim raqamgacha yuqoriga
  yaxlitlangan; butun sonlarda, `float` yoʻq.
- Ruxsat — byudjet qoʻyish kabi (owner, adult); qolganlari, bola ham — `403`. Server mavjud byudjetlarni
  chiqarib tashlamaydi: web faol byudjeti bor kalitni (toifa yoki umumiy, valyuta) va forma saqlay olmaydigan
  toifa yoki valyutani taklif qilmaydi (`features/planning/budgetSuggest.ts`). Taklif faqat joriy oy koʻrinishida; yuklanayotganda yoki xatoda boʻlim yoʻq.
- Soxta server (`src/api/mockPlanning.ts`) qoidani takrorlaydi: qoida oʻzgarsa, u ham shu PR'da oʻzgaradi.

## Bir xabarda bir nechta yozuv (bot)

- Shaxsiy chatdagi xabarning kamida ikki qatorida summa boʻlsa (`quickentry.Lines`, sof funksiya: boʻsh va
  belgidan iborat qatorlar tashlanadi, koʻpi bilan `MaxLines` = 25 qator oʻqiladi, ortigʻi sanaladi), u bitta
  roʻyxat boʻlib javob oladi (`internal/bot/entry_lists.go`, `draftLines`): bank xabarlari roʻyxatidagidek
  «Hammasini yozish», har qatorni alohida qoralama qilib ochadigan raqamli tugmalar (`draftTyped`) va
  «Yopish» — tugmalar ham, saqlash ham umumiy (`batchView`, `saveBatch`). Summasi bitta qatorda boʻlgan
  xabar («150 ming bozor\nnaqd») avvalgidek bitta yozuv. Bosilmaguncha hech narsa yozilmaydi.
- Har qator oddiy tezkor yozuv qoidasi bilan hal qilinadi (`pickEntry`: toifa, hisob, «kecha», kommunal
  bogʻlanishi — `entryLink`, `record` bilan bitta qoida), faqat yozmasdan: roʻyxatlar xabarga bir marta
  olinadi, oʻrganilgan ibora faqat oʻqiladi (`PeekAlias`, ishlatilgani sanalmaydi). Bola — faqat oʻz
  hamyoni, iborasiz va bogʻlanishsiz; viewer — rad.
- Har qator bir marta yoziladi: `clientId` xabar va qator raqamidan (`lineClientID`; boʻsh qatorlar ham
  sanaladi, shuning uchun raqam boshqa qatorlarga bogʻliq emas) — qayta kelgan xabar, ikkinchi bosish yoki
  alohida ochib saqlangan qator topiladi, qayta yozilmaydi. Roʻyxat ibora oʻrgatmaydi; alohida ochilgan
  qatorda toifa qoʻlda tanlansa, izoh ibora boʻla olsa (1–3 soʻz) oʻrgatiladi (`RememberPhrase`).
- Oʻqilmagan qator koʻrsatiladi (24 belgigacha kesilgan nusxa, faqat xotirada), lekin raqam olmaydi va hech
  qachon yozilmaydi. Butun soʻmda 1000 dan kichik, raqam bilan yozilgan summa ⚠️ bilan belgilanadi.
  Roʻyxat bitta xabarga sigʻmasa izoh va nomlar bosqichma-bosqich qisqaradi (`listWidthSteps`).
- Roʻyxat javobida byudjet satrlari va toʻyona tugmasi yoʻq (rejalashtirgichning byudjet ogohlantirishlari
  baribir keladi). Bogʻlangan kommunal xizmat shu orada arxivlangan boʻlsa, qator bogʻlanishsiz yoziladi.

## Kechki eslatma

- Model `rozgor-api/migrations/0020_evening_reminder.sql` boshida, kod — `internal/notify/evening.go`
  (navbat va yuborishdan oldingi tekshiruv), `internal/bot/evening.go` (xabar, `/eslatma`, tugmalar).
  Foydalanuvchining oʻz sozlamasi (`users.evening_reminder_hour`, 0–23, oʻz `timezone`ida; NULL — oʻchiq,
  standart): shu kuni hech narsa yozmagan boʻlsa, bot shu soatda shaxsiy chatga bitta eslatma yuboradi.
  Hech kimga oʻzi yoqilmaydi. Eslatma pul yozmaydi.
- Yozish bitta yoʻldan: `household.SetPreferences` — ilova sozlamalari (`updateMe.eveningReminderHour`)
  ham, botdagi `/eslatma` va eslatmaning «🔕 Eslatmani oʻchirish» tugmasi ham. 0–23 dan tashqari — `422
  out_of_range`; butun son boʻlmagan qiymat — boshqa maydonlardagidek `400`.
- Navbat — rejalashtirgich (tizim yoʻli, xabarnoma navbati): soatdan boshlab `EveningWindow` (2 soat)
  ichida, kalit `evening:<mahalliy sana>` — kuniga bittadan ortiq emas; oʻtkazib yuborilgan oyna (uzilish)
  keyin yuborilmaydi, kun oxirida (yarim tun) kesiladi. Xonadon — bot yozadigan (`default_household_id`),
  u yaroqsiz boʻlsa yozish huquqi (`access.WriteWallet`) bor eng kichik aʼzolik; bunday aʼzoligi yoʻq
  (faqat viewer) foydalanuvchiga hech narsa bormaydi. Rollar SQL'ga `access.RolesWith` orqali — `Can` bilan
  bitta jadvaldan.
- «Hech narsa yozmagan» yuborish paytida, iloji boricha kech hal qilinadi (`eveningCurrent`, umumiy rol
  tekshiruvidan oldin — bola ham oladi): soat oʻzgarmagan, bloklanmagan, aʼzolik hali yozadigan, mahalliy
  sana va oyna hali oʻsha, va foydalanuvchi mahalliy yarim tundan beri hech bir xonadonda (chiqib ketganida
  ham) amal yaratmagan (`created_by`, `created_at`; `transactions_created_by_idx`). Tashlab yuborilgan qator
  kalitini band qiladi — shu kuni qayta navbatga qoʻyilmaydi.
- Botdagi tugmalar faqat bosgan odamning oʻz sozlamasini oʻzgartiradi (tugmadagi foydalanuvchi boshqa
  boʻlsa — eskirgan tugma). Web: «Sozlamalar» → «Kechki eslatma» (yoqilganda 21:00, soatlar 18–23, boshqa
  joyda tanlangan soat ham koʻrinadi), yozish rolisiz foydalanuvchiga koʻrsatilmaydi.

## Yil yakuni

- `getYearSummary` (`GET …/analytics/year?year=`): kalendar yilining jamlanmasi — har valyutada xarajat,
  daromad, jamgʻarilgani, 12 oy, eng katta toifalar (≤ 10; ichki toifa ota toifasiga qoʻshiladi), eng katta
  xarajatlar (≤ 5), aʼzolar, yozuvli kunlar va amallar soni. Qoida va chegaralar bitta joyda —
  `rozgor-api/internal/planning/year.go` boshida: toʻrt SQL soʻrov, hammasi yozuvlardan (`postings`), natijani
  sof funksiya (`buildYear`) yigʻadi. Hech narsa yozmaydi; valyutalar alohida; foizlar butun sonlarda.
- Davr — 1-yanvardan `throughDate`gacha (oʻtgan yil — 31-dekabr, joriy yil — bugun, xonadon vaqtida;
  ertangi sanali amal kirmaydi). Oʻtgan yil bilan solishtirish — oldingi yilning xuddi shu kunlari
  (29-fevral → 28-fevral): tugamagan yil toʻliq yil bilan solishtirilmaydi.
- **Chala yozilgan oʻtgan yil bilan solishtirilmaydi** (`prevRecorded`, qarori serverda): oldingi davrda xarajat
  boʻlishi va uning har **butun** oyida xarajat boʻlishi kerak (istalgan valyutada; davr toʻxtagan chala oy
  talab qilinmaydi). `false` boʻlsa web ham, bot ham oʻzgarish foizi va «yangi» belgisini koʻrsatmaydi, sababini
  bitta qatorda aytadi; `prev…` summalari javobda baribir bor. Ikki oyi kiritilgan yil bilan solishtirish «773%
  koʻp» deb koʻrsatardi.
- «Sirli xarajat»: summasi jami, oylar va aʼzolar yigʻindisiga kiradi; tizim toifasi hech qachon toifalar
  roʻyxatiga chiqmaydi, muhrlangan sirli xarajat eng katta xarajatlarga chiqmaydi (ochilgandan keyin —
  oddiy xarajat). `secret_expenses` oʻqilmaydi. Ruxsat — tahlil kabi (bola — `403`).
- «Jamgʻarildi» (yoki «xarajat daromaddan koʻp») faqat shu valyutada daromad boʻlsa koʻrsatiladi (web ham,
  bot ham): faqat sarflanadigan valyuta yoki daromadni yozmaydigan oila uchun bu raqam maʼnosiz.
- Bot: 1-yanvar 12:00 da (xonadon vaqti) oʻtgan yil hisoboti (`year_report`, `internal/bot/year.go`) —
  oylik hisobot boradigan joyga va uning sozlamasi bilan (guruh, aks holda boshliqlar; guruh ololmasa —
  boshliqlarga), xonadon va yilga bitta, amalsiz yilga yoʻq. `/yil` — shu yil bugungacha, `/yil 2025` —
  oʻsha yil. Amal izohi botda hech qachon chiqmaydi; guruhga bitta amallar (eng katta xarajatlar) chiqmaydi;
  guruhdagi `/yil` — `/hisobot` kabi faqat xonadon darajasi, 1-yanvar hisobotida — oylik hisobotdagidek
  aʼzolar ham.
- Web: `/analytics/year?year=` (`features/planning/YearScreen.tsx`, alohida lazy chunk; mantiq —
  `yearModel.ts`, sof). Ekran faqat server raqamlarini joylaydi (oʻzgarish foizi — bigint). Kirish —
  «Tahlil» tepasidagi qator va bosh sahifada 15-dekabrdan 31-yanvargacha kichik karta (dekabrda — joriy
  yil, yanvarda — tugagan yil); boshlangʻich bundle'ga faqat sana oynasi (`yearWindow.ts`) tushadi. Oy
  ustuni «Tahlil»ning oʻsha oyini ochadi (u koʻrsata oladigan 24 oy ichida), eng katta xarajat — amalni;
  toifa qatori havola emas (tarixda yil filtri yoʻq).
- Soxta server (`src/api/mockPlanning.ts`) qoidani takrorlaydi; dev mock'dagi `yearSeed` oʻtgan yilni
  toʻldiradi (solishtirish koʻrinsin). Qoida oʻzgarsa, u ham shu PR'da oʻzgaradi.

## Oy oxiri prognozi

- `getSpendingForecast` (`GET …/budgets/forecast`): joriy oyning har valyutasida oy oxirigacha xarajat
  ≈ sarflangani + qolgan kunlarga surʼat boʻyicha taxmin + oyning qolgan qismidagi maʼlum toʻlovlar. Qoida
  va chegaralar bitta joyda — `rozgor-api/internal/planning/forecast.go` boshida: hammasi yozuvlardan va
  mavjud qoidalardan, natijani sof funksiya (`buildForecast`) yigʻadi, butun sonlarda (`math/big`). Hech narsa
  yozmaydi; valyutalar alohida; byudjet amalni toʻxtatmaydi.
- Sarflangani (`spentMinor`) — umumiy limitning `spentMinor`i bilan aynan bir xil (test solishtiradi).
  Rejali xarajat (takrorlanuvchi qoida yoki kommunal xizmatga bogʻlangan) surʼatga hech qachon kirmaydi —
  qolgani «maʼlum toʻlov» boʻlib keladi; bir martalik katta xarajat (≥ 4 × p90, kamida 20 ta namunada)
  sarflanganda turadi, surʼatga kirmaydi. Surʼat: tarix (oldingi uch butun oy, valyutadagi birinchi xarajat
  kunidan) ≥ 14 kun boʻlsa `(V + 7·h) ÷ (t + 7)`, aks holda `V ÷ t` va faqat oyning 7-kunidan.
- Maʼlum toʻlovlar: faol takrorlanuvchi xarajat qoidasining oyning qolgan qismidagi har muddati (muddati
  oʻtgani ham) va ochiq kommunal hisob. Kommunal hisob «ochiq»mi — toʻlov eslatmasi bilan **bitta SQL**
  (`OpenUtilityBills`, `store/queries/utilities.sql`; doiradan tasdiqlangan toʻlov ham yopadi, foydalanuvchi
  yoʻlida `app_shared_utility_paid` orqali): eslatma va prognoz bir-biridan ajralmasin. Xizmatga faol qoida
  bogʻlangan boʻlsa — faqat qoida orqali. Summa: qoidaniki, boʻlmasa oxirgi bogʻlangan toʻlov; kommunalda —
  oxirgi hisob oyining bogʻlangan toʻlovlari; boʻlmasa nomaʼlum (yigʻindiga kirmaydi, alohida sanaladi):
  toʻlovni bogʻlamaydigan oila uchun ikki marta sanash boʻlmasin.
- Ruxsat — `listBudgets` kabi (bola — `403`). Faqat umumiy limit bilan solishtiriladi (toifa byudjetlari
  uchun prognoz yoʻq); botda yoʻq.
- Web: bosh sahifadagi byudjet kartasi (`features/home/BudgetCard.tsx`, boshlangʻich bundle — qoʻshimcha
  kichik: chiziqdagi xira davomi va «Oy oxiriga ≈ … · limitdan ≈ … oshadi/qoladi»; limit boʻlmasa ham
  prognoz qatori) va «Byudjet va limitlar»dagi «Oy oxiri prognozi» boʻlimi (`ForecastSection.tsx`, faqat
  joriy oyda; mantiq — `forecastModel.ts`, `forecastDetail.ts`, sof). Kesh kaliti ledger prefiksi ostida;
  byudjet, takrorlanuvchi qoida, kommunal xizmat va doira kommunal toʻlovi oʻzgarganda ham yangilanadi.
- Soxta server (`src/api/mockPlanning.ts`, `spendingForecast`) qoidani takrorlaydi: qoida oʻzgarsa, u ham
  shu PR'da oʻzgaradi.

## Oila boyligi

- `getNetWorth` (`GET …/analytics/net-worth?months=`, 1–24, standart 12): oxirgi `months` kalendar oyining
  (xonadon vaqtida) har birining oxiridagi holat, har valyutada alohida — hisoblar qoldigʻi + bergan qarzlar −
  olgan qarzlar. Qoida va chegaralar bitta joyda — `rozgor-api/internal/planning/networth.go` boshida: hammasi
  yozuvlardan (`postings`, `leg` — `account` va `debt`), ikki SQL soʻrov (`NetWorthMovements`,
  `NetWorthRates`), natijani sof funksiya (`buildNetWorth`) yigʻadi. Hech narsa yozmaydi; valyutalar
  qoʻshilmaydi.
- Oʻtgan oy nuqtasi — oyning oxirgi kuni oxiri, joriy oy — bugun oxiri; ertangi sanali amal hech bir nuqtaga
  kirmaydi. Oy chegaralari Go'da (xonadon mintaqasi) hisoblanadi va soʻrovga beriladi.
- Hisoblar — hammasi: arxivlangan, bola hamyoni, gap va maqsad hisoblari ham (`byType` — hisobning hozirgi
  turi boʻyicha). Qarzlar — faqat tashqi; qarz berish va qaytarib olish `netMinor`ni oʻzgartirmaydi (pul
  hisobdan talabga oʻtadi), nasiyaga xarid va eski qarzni kiritish oʻzgartiradi. Sirli xarajat — oddiy hisob
  yozuvi (summa hammaga koʻrinadi); toifa va `secret_expenses` oʻqilmaydi.
- «≈ soʻmda» — faqat koʻrsatish: har nuqtaga oʻsha kundan kech boʻlmagan oxirgi kurs kuni (`getRates`
  qoidasi), faqat shu nuqtada nol boʻlmagan, `UZS` dan boshqa valyutalar. Yigʻindini mijoz aniq arifmetika
  bilan chiqaradi (web `approxInSoum`).
- Ruxsat — tahlil kabi (bola — `403`). Bot: oylik hisobotda «Oila boyligi» qatori (oy oxiridagi holat va oy
  davomidagi oʻzgarish, koʻpi bilan 3 valyuta) — ochiq qarzlar qatori koʻrinadigan joyda (guruhda ham:
  faqat xonadon darajasi). Haftalik xulosada va yil hisobotida yoʻq.
- Web: «Tahlil» → «Oila boyligi» (`features/planning/NetWorthScreen.tsx`, alohida lazy chunk; mantiq —
  `netWorthModel.ts`, sof). Ekran faqat server raqamlarini joylaydi; davr faqat URL'da (`?months=`).
- Soxta server (`src/api/mockNetWorth.ts`) qoidani takrorlaydi: qoida oʻzgarsa, u ham shu PR'da oʻzgaradi.

## Yaqin toʻlovlar

- `listUpcomingPayments` (`GET …/upcoming?days=`, 1–62, standart 30): bugundan `days` kun ichida muddati
  keladigan va muddati oʻtib hal qilinmagan majburiyatlar bitta roʻyxatda — takrorlanuvchi qoida (xarajat
  ham, daromad ham), kommunal hisob, tashqi qarzning toʻlov rejasi yoki muddati, choʻntak puli, gap navbati.
  Qoida va chegaralar bitta joyda — `rozgor-api/internal/planning/upcoming.go` boshida: mavjud qoidalar va
  yozuvlardan, natijani sof funksiya yigʻadi. Hech narsa yozmaydi va toʻlamaydi — har qator oʻz ekranida
  hal qilinadi; valyutalar alohida.
- «Hal qilingan»lik har manbaning oʻz qoidasidan, yangi holat saqlanmaydi: takrorlanuvchi qoida va choʻntak
  puli — `nextDueOn`; kommunal — toʻlov eslatmasi va prognoz bilan bitta SQL (`OpenUtilityBills`); gap —
  rad etilmagan toʻlov (eslatma kabi). Qarz rejasining bunday belgisi yoʻq, shuning uchun toʻlovlar reja
  sanalariga eskisidan boshlab taqsimlanadi (oxirgi oʻtgan sana va undan keyingilari; shartnomadagi F va R
  qoidasi) — eslatma esa avvalgidek har oy keladi. Bir manbaning muddati oʻtgan bir nechta sanasi bitta
  qator (`count`); yigʻindilar — `amountMinor × count`.
- Choʻntak puli — `transfer` (pul xonadon ichida qoladi), chiqim va kirim yigʻindisiga qoʻshilmaydi. Gap
  qatorlari faqat owner/adult uchun (doiralar ularga ochiq); doira maxfiylik qoidasi oʻzgarmaydi — faqat
  shu xonadonning oʻz navbatlari va toʻlovlari. Doiraning umumiy jamgʻarmasi badali va doiradagi kommunal
  kirmaydi (oylik toʻlanganlik belgisi yoʻq).
- Ruxsat: owner, adult, proxy, viewer; bola — `403`. Botda yoʻq.
- Web: «Yaqin toʻlovlar» ekrani (`/upcoming?days=`, `features/planning/UpcomingScreen.tsx`, alohida lazy
  chunk; mantiq — `upcomingModel.ts`, sof) va bosh sahifadagi kichik karta (7 kun; boʻsh boʻlsa
  koʻrinmaydi). Qator oʻz ekraniga olib boradi (qoidalar, xizmat, qarz, choʻntak puli, gap). Kesh kaliti
  ledger prefiksi ostida; qoida, xizmat, qarz, choʻntak puli va gap oʻzgarganda ham yangilanadi.
- Soxta server (`src/api/mockUpcoming.ts`) qoidani takrorlaydi: qoida oʻzgarsa, u ham shu PR'da oʻzgaradi.

## Oilaviy xarid roʻyxati

- Model `rozgor-api/migrations/0021_shopping.sql` boshida, kod — `internal/shopping`. Xonadonning bitta
  umumiy roʻyxati (`shopping_items`); narsa uch holatda: olinadi, olindi (`bought_by`, `bought_at`) va
  tugagan (`done_at`: xarajat qilib yozilgan — `transaction_id` bilan, yoki yozilmasdan tozalangan).
  Tugagan narsa roʻyxatda koʻrinmaydi (unga murojaat — `404`) va faqat «tez-tez olinadi» takliflari
  uchun 90 kun saqlanadi; keyin uni rejalashtirgichning soatlik ishi oʻchiradi (tizim yoʻli, bir
  yurishda koʻpi bilan 1000 qator). Roʻyxat oʻzgarishlari `audit_log`ga yozilmaydi (pul emas).
- Roʻyxatning oʻzi pul emas: `postings`ga tegmaydi. Pul faqat «Xarajat qilib yozish»da
  (`recordShopping`) yoziladi — oddiy `expense`, `ledger.Service.CreateTransactionTx` orqali (hamma
  tekshiruv, audit va xato shakllari `createTransaction`niki), narsalar bilan bitta tranzaksiyada:
  avval narsalar qulflanadi, keyin ledger. Narsalardan biri shu orada roʻyxatdan ketgan boʻlsa — hech
  narsa yozilmaydi (`409 items_changed`, `details.itemIds`; amalning `422` tekshiruvlaridan oldin).
  Ledgerga kirish — `RecordTransactionTx` / `PriorTransactionTx` (`ledger/external.go`): yozish
  qilinganmi yoki kalit avval ishlatilganmi — shulardan. `clientId` majburiy: takror yuborilgan
  soʻrov oʻsha amalni `200` bilan qaytaradi va narsalarga tegmaydi. Amal keyin tahrirlansa yoki
  oʻchirilsa, narsalar tugaganligicha qoladi (`transaction_id` NULL boʻladi) — roʻyxatga qaytmaydi.
- Nom: chetlari kesiladi, ichki boʻshliqlar bittaga keltiriladi (≤ 80 belgi). Takrorlanmaslik kaliti
  (`title_key`) — kichik harflar, tutuq belgisining shakllari (`ʻ ʼ ‘ ’ ' \``) bitta deb; uni Go va web
  bir xil hisoblaydi (bazaning lokali emas). Roʻyxatda (tugamaganlar) bir kalit bitta — noyob indeks.
  Roʻyxatda koʻpi bilan 200 narsa (`409 limit_reached`, `shopping_items`).
- Ruxsat: oʻqish — `ReadLedger` (owner, adult, proxy, viewer), yozish — `WriteTransactions` (owner,
  adult, proxy); bola — `403`, RLS'da ham unga siyosat yoʻq. Yangi ruxsat qatori qoʻshilmagan.
- Bot (`internal/bot/shopping.go`): `/xarid` (`/shopping`) shaxsiy chatda va ulangan guruhda —
  roʻyxat va har narsa uchun belgilash tugmasi (koʻpi bilan 40 ta, qolgani matnda sanaladi);
  `/xarid non, sut` qoʻshadi (vergul, nuqtali vergul, yangi qator; raqamlar orasidagi vergul — yoʻq).
  Tugmani bosgan odam nomidan, uning ruxsati bilan; guruhda — faqat bosgan odam xonadon aʼzosi va
  guruh hozir aynan shu xonadonga ulangan boʻlsa. Guruhdagi tahrir tugmalarni saqlaydi. «🧾 Yozish» va
  «🧹 Tozalash» — faqat shaxsiy chatda va yozuvchi rollarga; tugmada koʻrsatilgan olinganlar soni
  turadi, bosilganda soni boshqa boʻlsa hech narsa qilinmaydi, roʻyxat qayta chiziladi. «Yozish» summani
  soʻraydi va mavjud qoralama ekranini ochadi (toifa: oxirgi xarid → `food` → tanlanadi; hisob:
  summa bilan yozilgan soʻz → oxirgi xarid → tezkor yozuv qoidasi); `clientId` qoralamadan — ikki
  bosish bir marta yozadi.
- Web: «Xarid roʻyxati» ekrani (`/shopping`, alohida lazy chunk) va bosh sahifadagi kichik karta. Ochiq
  ekran roʻyxatni 15 soniyada bir yangilaydi; boshqa ekranlarda soʻrov yoʻq. Yozish ledger keshini ham
  yangilaydi. Soxta server qoidalarni takrorlaydi: qoida oʻzgarsa, u ham shu PR'da oʻzgaradi.

## Mavzu (yorugʻ va qorongʻi)

- Ikki palitra `rozgor-web/src/index.css`da. Komponentlar faqat semantik utilitalarni ishlatadi
  (`bg-page`, `bg-surface`, `text-ink` …): Tailwind'ning `dark:` varianti va komponent ichidagi
  `prefers-color-scheme` ishlatilmaydi — ular qoʻlda tanlangan mavzuni koʻrmaydi.
- Tanlov qurilmaniki (`src/theme/theme.ts`): `localStorage`dagi `rozgor.theme` (`light` / `dark`;
  yoʻq boʻlsa — tizimdagidek). Serverga yozilmaydi, chiqishda oʻchmaydi (kirish ekrani ham shu mavzuda).
  Sahifada — `<html data-theme>`; "tizimdagidek"da atribut yoʻq va `prefers-color-scheme` hal qiladi.
  Qorongʻi palitra bir marta yozilgan (`@custom-variant dark-palette` uni ikki qoidaga yoyadi);
  `light-dark()` ishlatilmaydi (eski Telegram va Android webview'lari).
- Birinchi chizishdan oldin atributni `public/theme-boot.js` qoʻyadi: CSP inline skriptga yoʻl
  qoʻymaydi va shu uchun oʻzgartirilmaydi. Fayl `index.html`da kritik uslubdan oldin sinxron
  yuklanadi; `scripts/build-sw.mjs` uni `index.html`dan oʻzi topib (`type="module"`siz `<script src>`)
  service worker'ning core roʻyxatiga qoʻshadi, fayl yoʻq boʻlsa build yiqiladi. Kalit ikki joyda
  yozilgan (TS va shu fayl) — test solishtiradi. `index.html`dagi splash foni va `theme-color`
  ranglari palitraning `--page` rangiga teng boʻlishi ham testda.
- Telegram Mini App'da mavzu Telegram'niki: palitra qoidalari `data-shell='telegram'`ni chetlab oʻtadi,
  tanlagich koʻrsatilmaydi, qurilmada saqlangan tanlov sahifaga tushmaydi.
- Tanlagich ikki joyda, sozlama bitta: «Sozlamalar» → «Mavzu» va ekspert rejimning «Koʻrinish»
  menyusi. Mavzu almashganda rang animatsiyalari bir lahzaga oʻchiriladi (`data-theme-switching`),
  aks holda tugmalar sahifaning qolgan qismidan kechikib boʻyaladi.

## Tillar

- Uch til: `uz` (lotin) — manba, `ru` — qoʻlda tarjima, `uz-Cyrl` — **hech qayerda yozilmaydi**:
  `uz` dan transliteratsiya bilan hosil qilinadi (Go: `internal/i18n`, web: `src/i18n/translit.ts`).
  Yangi matn **`uz` va `ru` da** qoʻshiladi; kirillchasi oʻzi chiqadi. `ru` da boʻlmagan matn `uz` ga
  qaytadi, lekin testlar `ru` da har bir `uz` kaliti va bir xil oʻrin toʻldiruvchilar boʻlishini talab
  qiladi (web: `i18n/locales.test.ts`, bot: `catalog_ru_test.go`, eksport: `texts_internal_test.go`).
- Transliteratsiya xato chiqargan soʻz (ruscha oʻzlashma: `sentabr` → `сентябрь`, `obyekt` →
  `объект`; qisqartma: `QR`) **istisnolar jadvaliga** qoʻshiladi: `rozgor-api/internal/i18n/translit.json`
  va `src/i18n/translit.ts` dagi `EXCEPTIONS` — ikkalasi bir xil (testlar tekshiradi), shu fayldagi
  vektorlarga misol ham qoʻshiladi. Go va TS bitta qoidani bajaradi, vektorlarni ikkala test toʻplami oʻqiydi.
  Oʻzlashmalar faqat jadval orqali: `ts` doim `тс`, `ц` boʻlishi — faqat jadvaldagi oʻzak uchun
  (`litsenziya` → `лицензия`); `ь` faqat jadvaldagi soʻzning oʻz shaklida (`sentabr` → `сентябрь`),
  qoʻshimchadan oldin yozilmaydi (`паролни`, botdagi `%sgacha` → `ноябргача`: `beforeSuffix`).
- Oʻrin toʻldiruvchilar, `%s`, HTML, URL/domen, `/buyruq`, `@nom` transliteratsiya qilinmaydi;
  foydalanuvchi kiritgan nom va matnlar hech qachon oʻgirilmaydi.
- **Deploy hech kimning tilini oʻzi oʻzgartirmaydi.** Tillar ishga tushguncha saqlangan `ru`/`uz-Cyrl`
  taʼsirsiz edi, shuning uchun 0014 migratsiya hammani `uz` ga qaytargan; mavjud oʻzbek (lotin)
  foydalanuvchi uchun hech narsa oʻzgarmaydi, toki oʻzi boshqa til tanlamaguncha.
- Ruscha koʻplik: web `{count:запись|записи|записей}`, bot `{{N:день|дня|дней}}` (N — argument tartibi).
  Kun bilan oy: web `{month|gen}`, bot `monthAfterDay`/`dayMonth` ("15 ноября"). Ruschada odam
  nomi turlanmaydi: gap nom bosh kelishikda qoladigan qilib tuziladi (`{name|dat}` oʻrniga `{name}`).
- Til — foydalanuvchiniki (`users.locale`): ilova sozlamalari va botdagi `/til` bir maydonni yozadi.
  Yangi foydalanuvchi Telegram ilovasi tilida boshlaydi (ruscha → `ru`, boshqasi → `uz`); bot hali
  tanimagan odamga Telegram tilida javob beradi. Xabarnoma oluvchining tilida chiziladi.
- Baza oʻzi yaratadigan nomlar — standart toifalar, aʼzoning "Naqd pul" hamyoni, "Sirli xarajat",
  "Ota-onaga yordam" — shu qatorni yaratgan amalni bajargan odamning tilida yoziladi (0015,
  `internal/i18n/defaults.go`): xonadon ochgan, taklifni qabul qilgan (oʻz hamyoni), virtual aʼzo
  qoʻshgan, birinchi sirli xarajat yoki birinchi doira kommunal toʻlovini yozgan odam. Keyin bular
  oddiy maʼlumot: til oʻzgarsa qayta nomlanmaydi, mavjud xonadonlarga tegilmaydi. Baza yangi standart
  qator yaratsa, nomi `defaults.go` ga `uz` va `ru` da qoʻshiladi (`TestDefaultNamesCoverSeeds`).
- Bot buyruqlari roʻyxati global — faqat oʻzbekcha (Telegram'ning ilova tiliga qarab roʻyxati
  ishlatilmaydi: ruscha Telegram oʻzbek foydalanuvchining menyusini ruschaga aylantirmasin). Tili `uz`
  boʻlmagan foydalanuvchining shaxsiy chatiga `/start` va `/til` da oʻz tilidagi roʻyxat qoʻyiladi
  (`applyScope`), bolaga — qisqa roʻyxat uning tilida.
- Kirmagan holatdagi web (kirish, Telegram orqali kirish xatosi): shu qurilmada oxirgi kirgan
  foydalanuvchi tili (oflayn nusxada), boʻlmasa qurilma ruscha boʻlsa `ru`, aks holda `uz`.
- Guruhda: buyruqqa javob — yozgan odamning tilida; bot oʻzi yuboradigan xabar (xulosa, hisobot,
  byudjet ogohlantirishi) — xonadonning amaldagi boshligʻi (`ActingOwner`) tilida; guruhga qoʻshilgandagi
  salom — qoʻshgan odamning tilida. Operatorga ketadigan tungi zaxira xabari — `uz`.
- Web: boshlangʻich bundle'da faqat `uz`. `ru` paketi (`i18n/ru.ts`) va transliterator — tanlanganda
  yuklanadigan lazy chunk'lar; paket kelguncha splash turadi. Til nomlari har doim oʻz tilida
  ("Oʻzbekcha", "Ўзбекча", "Русский"). Soʻm nomi (`soʻm`/`сўм`/`сум`) `i18n/active.ts` orqali.

## Resurs byudjeti

| Narsa | Chegara |
|---|---|
| Go ilova RSS (boʻsh holatda) | ≤ 40 MB (`GOMEMLIMIT=64MiB`, konteyner limiti 96 MB) |
| PostgreSQL | ≤ 60 MB (`shared_buffers=32MB`, limit 160 MB) |
| Docker image | ≤ 30 MB |
| Web boshlangʻich JS | ≤ 150 KB gzip (build'da tekshiriladi) |
| API p95 | < 50 ms |

- Serverda Node, nginx, Redis, alohida bot jarayoni **yoʻq**. Navbat va eslatmalar — Postgres jadvali.
- Telegram prod'da **webhook**, long-polling faqat lokal ishlab chiqishda.
- Yangi bogʻliqlik qoʻshishdan oldin: stdlib yoki mavjud paket bilan hal boʻlmaydimi?
  Backend ruxsat etilganlar: `pgx/v5`, `go-telegram/bot`; `sqlc` faqat generator sifatida.
  Web ruxsat etilganlar: `react`, `react-dom`, `react-router`, `@tanstack/react-query`,
  `openapi-fetch`, `lucide-react`, Tailwind. UI kit, axios, i18next, moment — yoʻq.

## Muhit oʻzgaruvchilari (backend)

| Nomi | Standart | Izoh |
|---|---|---|
| `APP_ENV` | `development` | `production`: JSON log, Secure cookie, dev-login oʻchiq |
| `HTTP_ADDR` | `:8080` | |
| `PUBLIC_BASE_URL` | `http://localhost:5173` | Tashqi manzil: webhook URL, Mini App tugmasi, ruxsat etilgan origin |
| `DB_HOST` / `DB_PORT` | `127.0.0.1` / `5439` | |
| `DB_NAME` / `DB_USERNAME` / `DB_PASSWORD` | `rozgor` / `rozgor` / — | Lokal parol: `rozgor-dev`. Prod'da cheklangan rol (superuser emas) |
| `DB_ADMIN_USERNAME` / `DB_ADMIN_PASSWORD` | `postgres` / boʻsh | Baza administratori; parol berilsa ilova ishga tushishda `DB_USERNAME` rolini tayyorlaydi, boʻsh boʻlsa rol tayyorligini tekshiradi. Prod compose uni `DB_PROVISION_PASSWORD` dan oladi — faqat birinchi deployda va `DB_PASSWORD` almashtirilganda (DEPLOY.md); lokalda boʻsh |
| `DB_SSLMODE` | `disable` | |
| `DB_MAX_CONNS` | `5` | |
| `TELEGRAM_BOT_TOKEN` | boʻsh | Boʻsh boʻlsa bot oʻchiq, ilova baribir ishga tushadi |
| `TELEGRAM_MODE` | `polling` (dev), `webhook` (prod) | `off` ham mumkin |
| `TELEGRAM_WEBHOOK_SECRET` | — | `webhook` rejimida majburiy |
| `AUTH_DEV_LOGIN` | `false` | Faqat `APP_ENV=development` da kuchga kiradi |
| `SESSION_TTL_HOURS` | `720` | |
| `TRUST_PROXY_HEADERS` | `false` | Traefik ortida `true` (mijoz IP'si `X-Forwarded-For`dan) |
| `LOG_LEVEL` | `info` | |
| `RATES_URL` | boʻsh | Markaziy bank kurslari manzili (JSON); boʻsh boʻlsa kurslar olinmaydi. Prod: `https://cbu.uz/uz/arkhiv-kursov-valyut/json/` |
| `RECEIPT_FETCH_URL` | boʻsh | Chek summasi va mahsulotlarini soliq tizimidan olish manzili (faqat https); boʻsh boʻlsa oʻchiq. TEKSHIRILMAGAN — yoqilsa: `https://new-ofd.soliq.uz/api/payment` ("Chekdagi mahsulotlar") |
| `BACKUP_CHAT_ID` | boʻsh | Tungi zaxira yuboriladigan Telegram foydalanuvchi ID'si (musbat son — faqat shaxsiy chat). `BACKUP_PASSPHRASE` bilan birga beriladi; ikkalasi boʻsh boʻlsa zaxira oʻchiq |
| `BACKUP_PASSPHRASE` | boʻsh | Zaxira faylini shifrlash paroli: kamida 20 belgi, `$` belgisisiz (`openssl rand -base64 32`). Yoʻqolsa nusxalar ochilmaydi |

Boshqa belgilangan nuqtalar: HTTP port `8080`; webhook `POST /tg/webhook`
(`X-Telegram-Bot-Api-Secret-Token`); `server -healthcheck` — konteyner healthcheck'i uchun
(distroless'da shell yoʻq); SPA `rozgor-api/internal/webui/dist` dan embed qilinadi.

## Deploy

GitHub Actions (test + image) → `ghcr.io/shavkatbegmatov/rozgor` → Coolify webhook. Serverda build yoʻq.
`master` = prod. Compose servis nomlari noyob: `rozgor-db`, `rozgor-app` (Coolify umumiy tarmogʻida
`db`/`backend` nomlari boshqa loyihalar bilan toʻqnashadi). Batafsil: `DEPLOY.md`.

2026-11-16 dan prod ishlayapti: https://rozgor.noesis.uz, bot @rozgor_oila_bot, Coolify —
https://coolify.noesis.uz. **`master`ga har birlashtirish CI yashil boʻlsa avtomatik prod'ga deploy
qiladi** (har deployda ~20–40 soniya uzilish). Istisno (egasi 2026-12-16 da aytgan): endi tayyor
funksiyalar mahalliy tekshiruvlar va brauzer koʻrigi oʻtgach avtomatik commit, push, PR ochish,
CI kutish va `master`ga squash-merge bilan deploy qilinadi (`/healthz` bilan tekshirib). Boshqa istisno: faqat `.md` fayllar oʻzgargan PR'da CI umuman yurmaydi
(`paths-ignore`, Actions daqiqalarini tejash uchun) — u CI'siz birlashtiriladi va hech
narsa deploy qilmaydi (PR'da filtr butun PR farqiga qaraladi: kodli PR'ga keyin qoʻshilgan hujjat
commit'i CI'ni oʻchirmaydi). Prod holati va oʻlchovlar — `docs/HOLAT.md`, "Prod".

**Repozitoriy 2026-12-23 dan public** (egasining qarori): commit, PR matni, CI logi va hujjatlar hammaga va
butunlay koʻrinadi. Sir, shaxsiy maʼlumot, haqiqiy bank namunasi va boshqa loyihalarning ichki tafsiloti hech
biriga yozilmaydi. Begona fork PR'iga sir ochadigan narsa (`pull_request_target`) workflow'ga qoʻshilmaydi.

CI isrof boʻlmasligi uchun (repozitoriy private paytida daqiqalar cheklangan edi) test job'i avval
aynan shu kirish fayllari bilan oʻtgan-oʻtmaganini tekshiradi (`.github/ci-scope.sh`). Oʻtgan boʻlsa,
testlar yurmaydi: PR'da sinalgan kod `master`da qayta sinalmaydi, faqat Go oʻzgargan PR'da web testlari
yurmaydi va aksincha. Kirishlar roʻyxati `ci.yml` da har job yonida turadi. **Job oʻz papkasidan
tashqaridagi faylni oʻqiy boshlasa** (web testi `docs/openapi.yaml` ni, Go testi `rozgor-web` dagi
faylni), u fayl shu PR'ning oʻzida oʻsha roʻyxatga qoʻshiladi — aks holda faqat u fayl oʻzgarganda
job yurmaydi. Hammasini qayta sinash: Actions → CI/CD → Run workflow → `full`.

PR'lar faqat **Squash and merge** bilan birlashtiriladi (repozitoriy sozlamasi, 2026-11-17): har PR
`master`da bitta commit boʻladi. Shuning uchun yangi tarmoq har doim yangilangan `master`dan ochiladi,
birlashtirilgan lokal tarmoq esa `git branch -D` bilan oʻchiriladi (`-d` uni "birlashtirilmagan" deydi).

## Ish tartibi

- Loyiha bosqichma-bosqich yuradi (docs/PLAN.md); keyingi bosqichga egasi tasdiqlagandan keyin oʻtiladi.
  Istisnolar: 2-bosqichdan keyingi bosqichlar tasdiq kutmasdan ketma-ket bajariladi (2026-11-15);
  tugallangan va barcha mahalliy tekshiruvlardan oʻtgan ish esa kutmasdan avtomatik commit, push, PR,
  yashil CI dan keyin `master`ga squash-merge va prod deploy bilan yakunlanadi (egasi 2026-12-16 da aytgan).
- Orkestrator poydevor va shartnomani yozadi; ijro Opus 5.5 agentlariga boʻlinadi, har agent
  faqat oʻz papkasida ishlaydi (`rozgor-api`, `rozgor-web`, infra fayllari).
- Har yangi ish alohida tarmoqda (`feat/...` yoki `bosqich-N-...`) bajariladi; mahalliy barcha
  tekshiruvlar yashil boʻlgach PR ochilib, CI oʻtgandan soʻng `master`ga birlashtirilib deploy qilinadi.
- Bajarilgan deb aytishdan oldin: `go vet`, `go test`, `npm run typecheck/lint/test/build` oʻtgan boʻlsin.
- Web testlarida soxta serverning namunaviy xonadoni (`rozgor-web/src/api/mock.ts`) joriy sanaga
  nisbatan quriladi. Unga tayanadigan test soatni qotiradi
  (`vi.useFakeTimers({ toFake: ['Date'], now: NOW })`, namuna: `features/planning/Planning.test.tsx`)
  yoki kerakli qatorni filtr bilan aniq soʻraydi — "roʻyxatdagi birinchi qator" va "shu oyda nima
  bor" kunga qarab oʻzgaradi, test esa kalendar boʻyicha yiqiladi.
- Backend testlarida ham qoʻlda yozilgan sana bugungi sana bilan solishtirilmaydi (qarz muddati, eksport
  oraligʻi, "kelajakdagi" sana): sana bugundan hisoblanadi yoki servisga soat (`Now`) beriladi. Bunday
  toʻrtta test 2027–2030 yillarda yiqila boshlardi (HOLAT.md, "Testlar haqida").
- Xizmatning "hozir"i baza oʻzi qoʻygan vaqt (`now()`, ustun standarti, trigger) bilan solishtiriladigan
  testda (sessiya va kirish havolasi muddati; navbatning yetkazish, ijara va saqlash vaqti) xizmat va
  rejalashtirgichga `testdb.Clock` beriladi, bir martalik "hozir" — `testdb.Now`. Sanaga bogʻliq mantiq
  (muddat kuni, "kecha", gap navbati) Go soatida qoladi: kalendar tekshiruvi faqat Go soatini suradi.
- Holat oʻzgarganda (ish tugadi, deploy boʻldi, biror narsa haqiqiy muhitda sinaldi yoki keyinga
  qoldirildi) `docs/HOLAT.md` va PLAN.md'dagi holat ustuni shu oʻzgarish bilan birga yangilanadi.
