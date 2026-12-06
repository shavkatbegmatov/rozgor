# Roʻzgʻor — Coolify deploy qoʻllanmasi

> Oqim Protektor loyihasi bilan bir xil: `master`'ga push → **GitHub Actions** testlarni yurgizadi va
> Docker image'ni quradi → **ghcr.io/shavkatbegmatov/rozgor** ga push → **Coolify webhook** (POST,
> Bearer token) → server tayyor image'ni tortib, konteynerni qayta ishga tushiradi.
> **Serverda build YOʻQ** — VPS'ning RAM va CPU'si tejaladi.

## Arxitektura — bitta Compose resurs (`infra/coolify/docker-compose.yml`)

| Servis | Image | Port | Xotira limiti | Izoh |
|---|---|---|---|---|
| `rozgor-db` | `postgres:16-alpine` | 5432 (faqat ichki) | 160 MB | Siqilgan sozlama: `shared_buffers=32MB`, `max_connections=20` |
| `rozgor-app` | `ghcr.io/shavkatbegmatov/rozgor:latest` | 8080 | 96 MB | Bitta Go binar: REST API, bot webhook, rejalashtirgich, SPA. `GOMEMLIMIT=64MiB` |

Domen faqat `rozgor-app` ga, **8080** port bilan ulanadi. nginx, Node, Redis yoʻq. Migratsiyalar
ilova ishga tushganda avtomatik qoʻllanadi.

Ilova bazada **superuser bilan ishlamaydi**: birinchi deployda administrator (`postgres`) bilan bir
marta ulanib, oʻz rolini (`DB_USERNAME`) cheklangan qilib tayyorlaydi va faqat shu rol bilan
ishlaydi. Keyin administrator paroli ilova konteyneriga umuman berilmaydi. Batafsil: "Baza rollari"
boʻlimi.

Protektor'da oʻrganilgan qoidalar (compose shularni hisobga olgan):

- **Servis nomlari noyob** (`rozgor-db`, `rozgor-app`): Coolify umumiy tarmogʻida boshqa
  loyihalarda ham `db`/`backend` bor, Docker DNS nomni ulardan biriga hal qilib qoʻyadi.
- **`expose: ["8080"]`** compose'da yozilgan: busiz Coolify standart 3000 portni oladi va
  konteyner sogʻlom boʻlsa ham sayt **502** beradi.
- **Volume oddiy eʼlon qilinadi**: Coolify `external`/`name` ni eʼtiborsiz qoldiradi va volume'ni
  `<resurs-uuid>_<kalit>` deb nomlaydi.
- **Konteynerga faqat compose'da `rozgor-app.environment:` ostida eʼlon qilingan oʻzgaruvchilar
  yetib boradi.** Yangi env qoʻshilsa — Coolify UI'ga ham, compose'ga ham yoziladi.
- Har ikki servisda `restart: unless-stopped` va log aylanishi (10 MB × 3) — disk toʻlmasin.

---

## 1. GitHub sozlash

Repo → **Settings → Secrets and variables → Actions**.

**Secrets:**

| Secret | Qiymat |
|---|---|
| `COOLIFY_WEBHOOK_URL` | Coolify Compose resursining deploy webhook URL'i (3-boʻlim, 5-qadam) |
| `COOLIFY_API_TOKEN` | Coolify API token (Bearer): Keys & Tokens → API Tokens, Permissions **Deploy**, Access — faqat `rozgor / production / rozgor` resursi (token sizsa ham boshqa loyihalarga tegolmaydi). Settings → Advanced → API access yoqilgan boʻlsin |

**Variables:**

| Variable | Qiymat |
|---|---|
| `DEPLOY_ENABLED` | `true` — `Build, push & deploy` job'idagi `Deploy to Coolify` qadamini yoqadi. Boʻlmasa image baribir push qilinadi, deploy qadami esa skip boʻladi va run sahifasida ogohlantirish chiqadi |

`GITHUB_TOKEN` (avtomatik) ghcr'ga push uchun yetarli, alohida secret kerak emas.

> ⚠️ Deploy endpointi **POST** talab qiladi (GET → `405`). Qoʻlda sinash:
> ```bash
> curl -X POST -d '' -H "Authorization: Bearer $COOLIFY_API_TOKEN" "$COOLIFY_WEBHOOK_URL"
> ```

> ⚠️ `gh secret set <NOM> --repo shavkatbegmatov/rozgor` qiymatni soʻraydi va ekranda koʻrsatmaydi —
> joylashdan oldin buferda aynan kerakli qiymat turganini tekshiring (`--body` bilan bermang: PowerShell
> URL'dagi `&` ni ajratgich deb oladi, qiymat esa tarixda qoladi). 2026-11-16 da `COOLIFY_WEBHOOK_URL` ga
> token tushib qolgan va deploy `curl: (6) Could not resolve host: ***` bilan yiqilgan: GitHub butun secret
> qiymatini `***` bilan yashiradi, xost toʻliq yashirilgan boʻlsa — URL oʻrnida boshqa qiymat turibdi.

## 2. Server — bir martalik tayyorgarlik

GHCR image'i private boʻlgani uchun serverda **bir marta** login qilinadi (Coolify → Terminal):

```bash
docker login ghcr.io -u shavkatbegmatov
# Password soʻralganda PAT kiritiladi (buyruq qatoriga yozilmaydi — shell tarixida qolmasin)
```

PAT olish: GitHub → Settings → Developer settings → Personal access tokens (classic) → faqat
**read:packages** ruxsati bilan. Agar serverda Protektor uchun login allaqachon qilingan boʻlsa,
oʻsha PAT shu egadagi `rozgor` paketini ham oʻqiy oladi — qayta login shart emas (2026-11-16 da shunday
boʻldi: image birinchi deploydayoq tortildi).

## 3. Coolify — bir martalik setup

Coolify'ning oʻzi https://coolify.noesis.uz da (Settings → General → URL): webhook va API token
shu manzil orqali HTTPS'da yuradi. Quyidagi qadamlar Coolify 4.7.5 boʻyicha (2026-11-16).

1. **Project** `rozgor` → **+ New Resource** → **Git Repository (with GitHub App)** → App
   `coolify-eskiz` (boshqa loyihalar ham shu orqali ulangan) → repo `shavkatbegmatov/rozgor`, branch `master`.
2. **Build pack: `Docker Compose`**, Base directory `/`, Compose file `/infra/coolify/docker-compose.yml`.
   ⚠️ Coolify'ning "smart scan"i `Dockerfile` ni taklif qiladi — tanlamang: unda image serverda
   yigʻiladi. `.env.example` ni ham import qilmang ("Review" tugmasi): undagi lokal qiymatlar
   (`DB_PASSWORD=rozgor-dev`, `PUBLIC_BASE_URL=http://localhost:5173`) prod'ga tushib qoladi.
   "Relative paths resolve from the base directory" ogohlantirishi bu compose'ga taalluqli emas
   (unda nisbiy yoʻl va `build:` yoʻq).
3. **Environment Variables** (Coolify UI'da):

| ENV | Qiymat | Izoh |
|---|---|---|
| `DB_ADMIN_PASSWORD` | kuchli parol (`openssl rand -hex 24`) | **majburiy** — baza administratori (`postgres`) paroli, faqat baza konteyneri uchun. Faqat volume birinchi marta yaratilganda oʻrnatiladi; keyin UI'da oʻzgartirmang ("Baza rollari") |
| `DB_PROVISION_PASSWORD` | `DB_ADMIN_PASSWORD` bilan bir xil | **faqat birinchi deployda** va `DB_PASSWORD` almashtirilganda: ilova shu bilan oʻz rolini tayyorlaydi. Deploy muvaffaqiyatli boʻlgach **oʻchiring** — boʻsh boʻlsa administrator paroli ishlab turgan ilovaning muhitida boʻlmaydi ("Baza rollari") |
| `DB_PASSWORD` | boshqa kuchli parol (`openssl rand -hex 24`) | **majburiy** — ilova rolining paroli. Almashtirish — `DB_PROVISION_PASSWORD` bilan bitta deploy ("Baza rollari") |
| `PUBLIC_BASE_URL` | `https://<domen>` | **majburiy** — webhook URL, Mini App tugmasi va ruxsat etilgan origin shundan |
| `TELEGRAM_BOT_TOKEN` | @BotFather tokeni (4-boʻlim) | **majburiy** — kirish Telegram orqali |
| `TELEGRAM_WEBHOOK_SECRET` | `openssl rand -hex 32` (5-boʻlim) | **majburiy** |
| `DB_NAME` / `DB_USERNAME` | `rozgor` / `rozgor` | ixtiyoriy, standart qiymatlar bor. `DB_USERNAME` `postgres` boʻlishi mumkin emas |
| `DB_MAX_CONNS` | `5` | ixtiyoriy |
| `SESSION_TTL_HOURS` | `720` | ixtiyoriy |
| `LOG_LEVEL` | `info` | ixtiyoriy |
| `IMAGE_TAG` | `latest` | ixtiyoriy, faqat rollback uchun (pastda) |
| `BACKUP_CHAT_ID` / `BACKUP_PASSPHRASE` | Telegram ID / `openssl rand -base64 32` | tungi zaxira; boʻsh boʻlsa oʻchiq. Haqiqiy maʼlumot kiritilishidan oldin yoqing — "Zaxira nusxa" boʻlimi |
| `RECEIPT_FETCH_URL` | boʻsh (yoqish: `https://new-ofd.soliq.uz/api/payment`) | ixtiyoriy, **TEKSHIRILMAGAN**: chek summasi va mahsulotlarini soliq tizimidan olish (foydalanuvchi tugmani bosgandagina). Boʻsh — oʻchiq, summani foydalanuvchi kiritadi. Yoqilgach bitta haqiqiy chek bilan sinang: manba rad etsa, ilovada "olib boʻlmadi" chiqadi va logda `receipt fetch failed` (`reason=status …`) — CLAUDE.md, "Chekdagi mahsulotlar" |

   Compose'da qatʼiy yozilganlar (UI'da berish shart emas, bersangiz ham oʻzgarmaydi):
   `APP_ENV=production`, `TELEGRAM_MODE=webhook`, `TRUST_PROXY_HEADERS=true`, `AUTH_DEV_LOGIN=false`,
   `GOMEMLIMIT=64MiB`, `TZ=Asia/Tashkent`, `DB_HOST=rozgor-db`, `DB_PORT=5432`, `DB_SSLMODE=disable`,
   `DB_ADMIN_USERNAME=postgres`.

   Coolify compose'dagi `${...}` larni oʻzi roʻyxatga oladi (majburiylari "Required" belgisi bilan).
   Har bir sir uchun ⚙️ → Build time: **Not available during build**, Runtime: **Available in the
   container** (compose'da build yoʻq, sirlar build argumenti boʻlib yurmasin). "Environment values in
   logs: Hide all values" qolsin.

4. **Domen**: Domains → Add Domain → Service **`rozgor-app`**, Protocol `https`, Domain `<domen>`,
   **Port `8080`** — boʻsh qolsa Coolify `3000` ni oladi va sayt 502 beradi. SSL avtomatik
   (Traefik + Let's Encrypt). Coolify oʻzi `www.<domen>` ni ham qoʻshadi — DNS'da `www` boʻlmasa,
   uni oʻchiring: sertifikat olinmaydi, ilova esa faqat `PUBLIC_BASE_URL` dagi manzilni oʻziniki
   deb biladi. **Generate Domain** (sslip.io) kerak emas. `rozgor-db` ga domen ULANMAYDI.
5. **Advanced → Deployment → Auto deploy: `Manual deployments only`** — deploy'ni GitHub Actions
   boshqaradi, image tayyor boʻlgandan keyin (CI'ning webhook chaqiruvi bundan taʼsirlanmaydi).
   Advanced'dagi qolgan sozlamalar standart holida qoladi ("Managed by Coolify", "Isolated network
   only", "Generated name"). **Webhooks → Deploy webhook** URL'i → GitHub secret `COOLIFY_WEBHOOK_URL`;
   API token (1-boʻlim) → `COOLIFY_API_TOKEN`.
6. GitHub'da `DEPLOY_ENABLED=true` variable qoʻying → keyingi `master` push toʻliq avtomatik.

> ⚠️ *Tasdiqlash kerak:* MinTrans CI'dagi izohga koʻra Coolify ≥ 4.6 da deploy endpointi **Service**
> turidagi resurs uchun image'ni qayta tortmasligi mumkin. Compose'da `pull_policy: always` turibdi;
> birinchi deploy'dan keyin `/healthz` dagi `version` yangi commit SHA'siga teng ekanini albatta
> tekshiring (6-boʻlim). Teng boʻlmasa — Coolify'da "Pull latest and restart" bilan qayta deploy qiling
> va bu holatni shu faylga yozib qoʻying.
>
> 2026-11-16 (Coolify 4.7.5, resurs turi — Application, Docker Compose build pack): qoʻlda deploy ham,
> bir xil commit bilan webhook deploy ham `latest` ni tortdi. Yangi commit bilan birinchi webhook
> deploy natijasi — [docs/HOLAT.md](docs/HOLAT.md).

## 4. Telegram bot (@BotFather)

1. Telegram'da [@BotFather](https://t.me/BotFather) → `/newbot`.
2. Botning koʻrinadigan nomini yozing (masalan `Roʻzgʻor`), keyin username (`bot` bilan tugashi
   shart, masalan `rozgor_oila_bot`).
3. BotFather bergan **token**ni oling → Coolify'da `TELEGRAM_BOT_TOKEN`. Token botning toʻliq kaliti:
   uni chatga, repoga yoki skrinshotga qoʻymang. Sizib ketsa — BotFather → `/revoke`.

Webhook, buyruqlar roʻyxati va menyu tugmasi (Mini App) qoʻlda sozlanmaydi: **ilova ularni har
ishga tushishda oʻzi oʻrnatadi** (`PUBLIC_BASE_URL` + `/tg/webhook`, sir bilan).

## 5. `TELEGRAM_WEBHOOK_SECRET`

```bash
openssl rand -hex 32
```

Natija bir qatorda, faqat `0-9a-f` belgilaridan iborat (Telegram sirda faqat `A-Z a-z 0-9 _ -`
belgilarini qabul qiladi). Qiymatni Coolify'da `TELEGRAM_WEBHOOK_SECRET` ga qoʻying. Telegram har
soʻrovda uni `X-Telegram-Bot-Api-Secret-Token` sarlavhasida yuboradi; mos kelmagan soʻrov rad etiladi.
Webhook manzili ommaviy boʻlgani uchun sir — yagona toʻsiq. Almashtirilsa, ilovani qayta ishga
tushirish kifoya (webhook yangi sir bilan qayta oʻrnatiladi).

## 6. Birinchi deploy'dan keyin tekshiruv

- [ ] GitHub Actions: `API (Go)`, `Web (React)`, `Build, push & deploy` (oxirgi qadami —
      `Deploy to Coolify`) — hammasi yashil.
      ⚠️ CI qizil boʻlsa deploy SKIP boʻladi va eski image ishlashda davom etadi — har push'dan keyin
      Actions'ni koʻring. Faqat `.md` fayllar oʻzgargan push'da CI umuman yurmaydi (`paths-ignore`):
      deploy ham yoʻq, bu xato emas. Test job'ida "already passed" izohi boʻlsa, testlar oʻtkazib
      yuborilgan: aynan shu kod avval (odatda PR'da) sinalgan — bu ham xato emas.
- [ ] Coolify: ikkala konteyner **healthy**.
- [ ] Jonlilik:
      ```bash
      curl -fsS https://<domen>/healthz
      # {"status":"ok","version":"<commit SHA>"}
      ```
      `version` oxirgi `master` commit SHA'siga teng boʻlsin — aks holda eski image ishlayapti.
- [ ] `https://<domen>/` brauzerda ochiladi (SPA).
- [ ] Ilova cheklangan rol bilan ishlayapti: `rozgor-app` logida `database role ready` qatori bor
      (birinchi marta `changed` ichida `role created`, keyingi ishga tushishlarda boʻsh) va
      ```bash
      docker exec $(docker ps --format '{{.Names}}' | grep '^rozgor-db') psql -U postgres -d rozgor -Atc \
        "select rolname, rolsuper from pg_roles where rolname in ('postgres','rozgor')"
      # postgres|t
      # rozgor|f
      ```
- [ ] **RAM oʻlchash** (serverda, ilova bir necha daqiqa boʻsh turgandan keyin):
      ```bash
      docker stats --no-stream $(docker ps --format '{{.Names}}' | grep -E '^rozgor-(app|db)')
      ```
      Byudjet (CLAUDE.md): `rozgor-app` ≤ **40 MB**, `rozgor-db` ≤ **60 MB**. Natijani yozib qoʻying —
      0-bosqichning tayyor mezoni "RAM oʻlchangan".
- [ ] Image hajmi ≤ **30 MB**: `docker image ls ghcr.io/shavkatbegmatov/rozgor`
- [ ] Telegram webhook:
      ```bash
      read -rs TOKEN   # tokenni kiriting (ekranda va tarixda koʻrinmaydi)
      curl -s "https://api.telegram.org/bot${TOKEN}/getWebhookInfo"
      ```
      `url` = `https://<domen>/tg/webhook`, `last_error_message` yoʻq, `pending_update_count` 0 ga yaqin.
- [ ] Botga `/start` yozing → javob keladi; menyu tugmasi Mini App'ni ochadi.
- [ ] Ilova logida mijoz IP'si haqiqiy manzil (Traefik'ning `172.x` manzili emas) —
      `TRUST_PROXY_HEADERS=true` ishlayapti.
- [ ] Zaxira yoqilgan (`BACKUP_CHAT_ID`, `BACKUP_PASSPHRASE`): birinchi shifrlangan fayl Telegram'ga keldi
      va parol bilan ochildi ("Zaxira nusxa" boʻlimi).

Har deployda sayt taxminan 20–40 soniya `503` qaytaradi: Coolify compose resursida eski konteynerni
toʻxtatib, keyin yangisini ishga tushiradi. Telegram yetkaza olmagan yangilanishlarni keyin qayta yuboradi.

## Baza rollari

| Rol | Kim | Huquqi |
|---|---|---|
| `postgres` | administrator (`DB_ADMIN_PASSWORD`) | superuser. Ilova u bilan faqat `DB_PROVISION_PASSWORD` berilgan ishga tushishda, bir necha soʻrov uchun ulanadi va ulanishni yopadi |
| `DB_USERNAME` (`rozgor`) | ilova (`DB_PASSWORD`) | superuser emas; rol va baza yarata olmaydi, RLS'ni chetlab oʻtish huquqi yoʻq. Faqat `rozgor` bazasining va undagi jadvallarning egasi |
| `rozgor_app` | foydalanuvchi soʻrovlari | login qila olmaydi; ilova har foydalanuvchi tranzaksiyasida shunga oʻtadi, RLS shu rolga yozilgan |

Nega: superuser hech qanday ruxsat tekshiruvidan oʻtmaydi va baza konteynerida dastur ishga tushira
oladi (`COPY ... PROGRAM`), fayl oʻqiy oladi. Ilovada xato topilsa ham, zarar bitta baza bilan
chegaralanishi kerak. Shuning uchun `APP_ENV=production` da ilova superuser bilan ishlashni **rad
etadi** (logda `database role "..." is a superuser`).

Administrator paroli ilovaga faqat kerak boʻlganda beriladi: compose'da ilovaning
`DB_ADMIN_PASSWORD` i Coolify'dagi `DB_PROVISION_PASSWORD` dan olinadi, u odatda boʻsh. Shu bilan
ishlab turgan ilovaning muhitida superuser paroli yoʻq: ilovada xato topilsa ham, uni baza
administratoriga aylantirib boʻlmaydi.

`DB_PROVISION_PASSWORD` berilgan ishga tushishda ilova quyidagilarni tekshiradi va faqat farq
qilganini tuzatadi — oʻzgarish boʻlmasa bazaga hech narsa yozilmaydi:

1. `DB_USERNAME` roli bor, login qila oladi, ortiqcha huquqi yoʻq; paroli `DB_PASSWORD` ga teng.
   Parol bazaga ochiq matnda yuborilmaydi (SCRAM-SHA-256 koʻrinishida), shuning uchun logga tushmaydi.
2. `rozgor_app` roli bor va ilova roli unga oʻta oladi.
3. Baza egasi — ilova roli.
4. `public` sxemasida boshqa rolga tegishli obyekt yoʻq (boʻlsa, ilova toʻxtaydi va sababini yozadi).

Amaliy oqibatlar:

- **Birinchi deploy** (yangi server yoki yangi volume): `DB_PROVISION_PASSWORD` ga `DB_ADMIN_PASSWORD`
  qiymatini qoʻying → Deploy. Logda `database role ready` chiqqach `DB_PROVISION_PASSWORD` ni
  oʻchiring → Redeploy: shundan keyin ilova administrator parolisiz ishlaydi.
- **`DB_PASSWORD` ni almashtirish**: Coolify UI'da yangi `DB_PASSWORD` va vaqtincha
  `DB_PROVISION_PASSWORD` → Redeploy (logda `"changed":["password set"]`), keyin
  `DB_PROVISION_PASSWORD` ni oʻchiring → Redeploy. Faqat `DB_PASSWORD` oʻzgartirilsa, ilova
  ishga tushmaydi: xatoda `password authentication failed` va shu qadam koʻrsatiladi.
- **`DB_PROVISION_PASSWORD` boʻsh, rol esa tayyor emas** (masalan, volume qayta yaratilgan): ilova
  `database role is not prepared` xatosi bilan toʻxtaydi — yuqoridagi "Birinchi deploy" qadami.
- **`DB_ADMIN_PASSWORD` ni almashtirish**: PostgreSQL image parolni faqat volume birinchi marta
  yaratilganda oʻrnatadi. Avval bazada almashtiring, keyin UI'da:
  ```bash
  docker exec -it $(docker ps --format '{{.Names}}' | grep '^rozgor-db') psql -U postgres
  # psql ichida:  \password postgres
  ```
- **Eski volume**: bu compose'ning oldingi koʻrinishi bilan (administrator `rozgor` boʻlgan) yaratilgan
  volume'da `postgres` roli yoʻq — ilova `connect as administrator` xatosi bilan toʻxtaydi. Maʼlumot
  hali yoʻq boʻlsa, volume'ni oʻchirib qayta deploy qiling.
- Qoʻlda SQL kerak boʻlsa — yuqoridagi `docker exec ... psql -U postgres` (konteyner ichidan parolsiz).

> Bu tartib lokal PostgreSQL 17 va 18 da toʻliq sinalgan (yangi baza, qayta ishga tushish, parol
> almashtirish, rad etish holatlari), barcha backend testlari shu cheklangan rol bilan yuradi va
> 2026-11-16 da Coolify'dagi birinchi deployda (PostgreSQL 16) tasdiqlandi: `postgres|t`, `rozgor|f`.

## Orqaga qaytarish (rollback)

CI har commit'ni `:<sha>` tegi bilan ham push qiladi. Coolify → Environment Variables →
`IMAGE_TAG=<sha>` → Redeploy. Muammo tuzatilgach `IMAGE_TAG` ni oʻchiring → Redeploy.
Migratsiya bilan kelgan versiyadan orqaga qaytishda sxema eski koddan yangi boʻlib qoladi —
bunday holatda ehtiyot boʻling.

## Zaxira nusxa (backup)

Ilova har tun **03:00** da (Toshkent vaqti) butun bazaning maʼlumotini oʻqiydi, siqadi, shifrlaydi va
faylni bot orqali tizim egasining Telegram'iga yuboradi. Alohida konteyner ham, `pg_dump` ham yoʻq:
nusxani ilovaning oʻzi oladi (`internal/backup`). Fayl serverda saqlanmaydi — nusxalar faqat Telegram'da
turadi.

- Oʻtkazib yuborilgan tun (deploy, uzilish) ilova koʻtarilishi bilan toʻldiriladi; qayta ishga tushish
  nusxani takrorlamaydi (`backup_log` jadvali).
- Nusxada faqat maʼlumot bor. Sxema migratsiyalardan tiklanadi, shuning uchun tiklashda nusxa olingan
  paytdagi ilova versiyasi kerak — u fayl boshida yozilgan.
- Telegram bot orqali 50 MB gacha fayl qabul qiladi. Shifrlangan nusxa 49 MB dan katta boʻlsa, ilova
  uni **boʻlaklab** yuboradi: `rozgor-….sql.gz.enc.part01`, `.part02` … (har biri ≤ 49 MB, koʻpi bilan
  20 ta, ~1 GB), oxirida "N boʻlakda yuborildi" xabari keladi. Boʻlaklar ochishdan oldin bitta faylga
  qoʻshiladi (pastda, "Faylni ochish"). Bunga taxminan yarim million amalda yetiladi. Birinchi marta
  ilova bitta faylga sigʻmasligini yuklash paytida biladi: oʻsha yuklash oxiriga yetmasdan toʻxtatiladi
  (chatga hech narsa tushmaydi) va nusxa boshidan boʻlaklab olinadi; keyingi tunlar darhol boʻlaklab
  boshlanadi. 20 boʻlakka ham sigʻmasa — egasiga ogohlantirish, keyingi tungacha qayta urinilmaydi.
- Nusxa olinmasa (baza yoki tarmoq xatosi), ilova 1, 2, 4 … daqiqadan (koʻpi bilan soatiga bir marta)
  qayta urinadi va egasiga bir marta qisqa ogohlantirish yuboradi. Telegram chatni rad etsa
  (`BACKUP_CHAT_ID` notoʻgʻri yoki botga `/start` yozilmagan), keyingi tungacha kutadi.
  **Ertalab fayl kelmagan boʻlsa — zaxira ishlamayapti**: `rozgor-app` logida `backup` soʻzini qidiring.
- Bazada hali birorta foydalanuvchi boʻlmasa (yangi oʻrnatilgan yoki tiklash uchun tayyorlangan boʻsh
  baza), nusxa yuborilmaydi: boʻsh bazaning nusxasi chatdagi eng yangi fayl boʻlib qolmasin. Birinchi
  foydalanuvchi paydo boʻlgach, nusxa bir soat ichida yuboriladi.
- Nusxa olinayotganda jadvallar oʻqish uchun qulflanadi: oddiy yozuvlarga xalaqit bermaydi, lekin
  sxemani oʻzgartiradigan buyruq (migratsiya, `ALTER TABLE`, `TRUNCATE`) nusxa tugashini kutadi.

Bundan tashqari bot har oyning 1-kuni boshliqlarga oʻz xonadonining nusxasini (JSON) yuboradi va
`/nusxa` bilan istalgan payt beradi. U xonadon uchun; bazani tiklash vositasi emas.

### Yoqish

Coolify → Environment Variables (ikkalasi birga; boʻsh boʻlsa zaxira oʻchiq, faqat bittasi berilsa
ilova ishga tushmaydi):

| ENV | Qiymat | Izoh |
|---|---|---|
| `BACKUP_CHAT_ID` | Telegram raqamli ID'ingiz | Faqat shaxsiy chat (musbat son): faylda **hamma xonadonlar** maʼlumoti bor, guruhga yuborilmaydi. Shu hisobdan botga avval `/start` yozilgan boʻlsin |
| `BACKUP_PASSPHRASE` | `openssl rand -base64 32` | Kamida 20 belgi, `$` belgisisiz (Compose uni oʻzgaruvchi deb oʻqiydi). **Parol menejerida saqlang**: usiz nusxani hech kim ocha olmaydi, serverdagi qiymat esa server bilan birga yoʻqoladi |

Telegram ID'ni bazadan olish mumkin. Foydalanuvchi qatori botga `/start` yozilganda emas, ilovaga
**birinchi marta kirilganda** (Mini App yoki brauzerdan bot orqali) paydo boʻladi — avval bir marta kiring,
keyin serverda (Coolify → Terminal):

```bash
docker exec $(docker ps --format '{{.Names}}' | grep '^rozgor-db') psql -U postgres -d rozgor -Atc \
  "select telegram_id, first_name from users order by id"
```

Boshqa yoʻl — Telegram'da ID'ni koʻrsatadigan botlardan biri (masalan, @userinfobot): unga istalgan xabar
yozilsa, `Id` qatorida shu son keladi.

Parolni Windows'da `openssl`siz ham yaratish mumkin (PowerShell):

```powershell
$b = New-Object byte[] 32; [System.Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($b); [Convert]::ToBase64String($b)
```

Redeploy'dan keyin birinchi fayl bir-ikki daqiqada keladi (yoqilgandan keyingi birinchi nusxa 03:00 ni
kutmaydi). Bazada hali foydalanuvchi boʻlmasa (ilovaga hech kim kirmagan), nusxa yuborilmaydi va logda
`database backup skipped: the database has no users yet` chiqadi; birinchi kirishdan keyin fayl bir soat
ichida keladi. Boshqa holda kelmasa — `rozgor-app` logida `backup` soʻzini qidiring.

### Faylni ochish

Fayl nomi: `rozgor-YYYYMMDD-HHMM.sql.gz.enc`. Istalgan kompyuterda (Windows'da Git Bash):

```bash
openssl enc -d -aes-256-cbc -pbkdf2 -iter 600000 -md sha256 \
  -in rozgor-20261118-0300.sql.gz.enc -out rozgor.sql.gz    # parolni soʻraydi
gunzip rozgor.sql.gz
head -4 rozgor.sql      # olingan vaqt, ilova versiyasi (commit SHA), migratsiyalar roʻyxati
```

Windows PowerShell'da `openssl` va `gunzip` yoʻq — Git bilan kelganlari toʻliq yoʻli bilan chaqiriladi
(fayl turgan papkada, masalan `Downloads\Telegram Desktop`; eng yangi fayl olinadi):

```powershell
$f = Get-ChildItem rozgor-*.sql.gz.enc | Sort-Object Name | Select-Object -Last 1
& 'C:\Program Files\Git\mingw64\bin\openssl.exe' enc -d -aes-256-cbc -pbkdf2 -iter 600000 -md sha256 -in $f.FullName -out rozgor.sql.gz
& 'C:\Program Files\Git\usr\bin\gzip.exe' -d rozgor.sql.gz
Get-Content rozgor.sql -TotalCount 4 -Encoding UTF8
```

Parol notoʻgʻri boʻlsa `openssl` `bad decrypt` deydi yoki `gunzip` faylni tanimaydi. Parolni buyruq
qatoriga yozmang va ekranini hech kimga koʻrsatmang: `openssl` uni oʻzi soʻraydi.

**Nusxa boʻlaklarda kelgan boʻlsa** (`….sql.gz.enc.part01`, `.part02` …, oxirida "N boʻlakda yuborildi"
xabari): avval hamma boʻlakni bitta papkaga yuklab oling va soni xabardagiga tengligini tekshiring, keyin
ularni tartib bilan bitta faylga qoʻshing. Shundan keyin fayl yuqoridagidek ochiladi. Boʻlaklardan
birortasi yetishmasa yoki tartib buzilsa, `openssl` `bad decrypt` deydi.

```bash
cat rozgor-20271118-0300.sql.gz.enc.part* > rozgor-20271118-0300.sql.gz.enc   # nomlar tartib bilan saralanadi
```

PowerShell'da `>` va `Get-Content` binar faylni buzadi, shuning uchun .NET bilan:

```powershell
$base = 'rozgor-20271118-0300.sql.gz.enc'
$out = [IO.File]::Create((Join-Path $PWD $base))
Get-ChildItem "$base.part*" | Sort-Object Name | ForEach-Object { $in = [IO.File]::OpenRead($_.FullName); $in.CopyTo($out); $in.Close() }
$out.Close()
```

**Parolni almashtirish** (masalan, u biror joyda koʻrinib qolgan boʻlsa): yangi parol yarating, parol
menejeriga saqlang, Coolify'da `BACKUP_PASSPHRASE` ni almashtiring → Redeploy. Keyingi nusxalar yangi
parol bilan shifrlanadi; avvalgi fayllar faqat eski parol bilan ochiladi — ularni Telegram'dan oʻchiring
yoki eski parolni ham saqlab qoʻying.

### Tiklash

Tiklash mavjud maʼlumotni **oʻchirib**, oʻrniga nusxadagini yozadi. Hammasi bitta tranzaksiyada: xato
boʻlsa baza oʻzgarishsiz qoladi. Sxema versiyasi nusxadagidan farq qilsa, skript hech narsaga tegmasdan
toʻxtaydi.

1. **Sxemani tayyorlang.** Boʻsh bazada (yangi server yoki yangi volume) ilova bir marta ishga tushsa,
   sxema yaratiladi. Sxema nusxadagi bilan bir xil boʻlishi kerak:
   - nusxa hozirgi versiyada olingan boʻlsa — oddiy deploy yetarli;
   - nusxa eskiroq versiyada olingan boʻlsa — Coolify'da `IMAGE_TAG=<fayl boshidagi app version>` bilan
     deploy qiling (boʻsh volume'da), tiklang, keyin `IMAGE_TAG` ni olib tashlab qayta deploy qiling:
     ilova qolgan migratsiyalarni oʻzi qoʻllaydi.
2. **Ilovani toʻxtating**, yozuvlar aralashmasin:
   ```bash
   docker stop $(docker ps --format '{{.Names}}' | grep '^rozgor-app')
   ```
3. **Yuklang** (`rozgor.sql` serverga koʻchirilgan boʻlsin; administrator nomidan, chunki tiklash
   paytida triggerlar oʻchiriladi):
   ```bash
   docker exec -i $(docker ps --format '{{.Names}}' | grep '^rozgor-db') \
     psql -X -U postgres -d rozgor -v ON_ERROR_STOP=1 < rozgor.sql
   ```
   Oxirida `COMMIT` chiqsa — tiklandi. `schema mismatch` xatosi — sxema versiyasi boshqa: 1-qadamga
   qayting (xatoda nusxaga kerakli va bazadagi migratsiyalar roʻyxati yoziladi).
4. **Ilovani ishga tushiring** (Coolify'da Redeploy yoki `docker start <rozgor-app konteyneri>`) va
   tekshiring: `/healthz`, botda `/start`, hisoblar balansi.

Tiklangandan keyin: nusxa olingan paytda navbatda turgan xabarnomalar qayta yuborilishi mumkin;
nusxadan keyin kiritilgan amallar yoʻq — ularni qayta kiritish kerak.

`rozgor.sql` ichida ochiq moliyaviy maʼlumot bor: ish tugagach serverdan ham, kompyuterdan ham oʻchiring.

> Nusxa olish va tiklash CI'da har push'da sinaladi (nusxa → boʻsh bazaga `psql` bilan tiklash → hamma
> jadvalni solishtirish; faylni `openssl` bilan ochish). 2026-11-17 da shu boʻlimdagi buyruqlar lokal
> PostgreSQL 17 da qoʻlda ham oʻtkazildi: fayl ochildi, ilova yaratgan boʻsh bazaga tiklandi, jadvallar
> manba bilan bir xil chiqdi. Shu kuni zaxira prod'da yoqildi va birinchi fayl egasining Telegram'iga
> keldi. Haqiqiy faylni ochish va undan tiklash hali qilinmagan — uni bir marta ochib, lokal bazaga
> tiklab koʻrish tavsiya etiladi.
