# Roʻzgʻor — hozirgi holat va davom ettirish

Yangilangan: 2026-11-16.

Bu fayl ishni boshqa kompyuterda yoki yangi Claude Code sessiyasida davom ettirish uchun: nima
tayyor, nima sinalmagan, navbatda nima turibdi. Qoidalar — [CLAUDE.md](../CLAUDE.md), reja —
[PLAN.md](PLAN.md), deploy — [DEPLOY.md](../DEPLOY.md). Holat oʻzgarganda shu fayl yangilanadi.

## Qisqacha

- 0–6 bosqichlar va baza uchun cheklangan rol `master`da (PR #1–#7, hammasi birlashtirilgan).
  Keyin faqat hujjatlar va testlar: PR #8, #10 — shu fayl; PR #9, #11, #12 — beqaror va sanaga
  bogʻliq testlar tuzatildi (qoidalar — CLAUDE.md va pastdagi "Testlar haqida").
- CI: backend testlari PostgreSQL 16 da, web testlari; `master`ga har push image'ni
  `ghcr.io/shavkatbegmatov/rozgor` ga yuklaydi (`latest` va `<commit sha>`). `master` CI'si yashil
  (oxirgi tekshiruv: `855ab10`, PR #10 dan keyin).
- **Deploy qilinmagan.** GitHub'da `DEPLOY_ENABLED` va Coolify sirlari yoʻq, shuning uchun `master`ga
  har push faqat image yigʻadi, serverga hech narsa bormaydi.
- **Haqiqiy muhitda hech narsa sinalmagan:** Coolify, Telegram bot, bank xabarlari, soliq cheki,
  telefondagi PWA. Kod lokal testlar va lokal backendda qoʻlda sinov bilan tekshirilgan.

## Navbatdagi ish: birinchi deploy

Toʻliq qoʻllanma — [DEPLOY.md](../DEPLOY.md). Egasidan kerak:

1. Coolify'da Docker Compose resursi (`infra/coolify/docker-compose.yml`) va domen
   (`rozgor-app` servisi, port 8080).
2. Coolify muhit oʻzgaruvchilari: `PUBLIC_BASE_URL`, `DB_ADMIN_PASSWORD`, `DB_PASSWORD` (ikkisi har
   xil boʻlsin), `TELEGRAM_BOT_TOKEN`, `TELEGRAM_WEBHOOK_SECRET`.
3. Serverda bir marta `docker login ghcr.io` (image yopiq).
4. GitHub → Settings → Secrets and variables → Actions: `COOLIFY_WEBHOOK_URL`, `COOLIFY_API_TOKEN`
   sirlari va `DEPLOY_ENABLED=true` oʻzgaruvchisi.

Sirlar (bot tokeni, parollar) chatga ham, repozitoriyga ham yozilmaydi — toʻgʻridan-toʻgʻri Coolify
va GitHub'ga kiritiladi.

Deploydan keyin DEPLOY.md 6-boʻlimidagi roʻyxat bajariladi. Birinchi marta alohida qaraladiganlar:

- ilova logida `database role ready`; `psql` bilan rollar: `postgres|t`, `rozgor|f` (ilova superuser emas);
- konteynerlar RAM'i (maqsad: ilova ≤ 40 MB, PostgreSQL ≤ 60 MB) — 0-bosqichning tayyor mezoni;
- webhook oʻrnatilgani, botda `/start`, Mini App ochilishi, brauzerda bot orqali kirish.

## Haqiqiy muhitda sinalmagan

| Nima | Hozirgacha qanday tekshirilgan | Qachon tekshiriladi |
|---|---|---|
| Coolify'da ishga tushish va cheklangan baza roli | rol mantigʻi lokal PostgreSQL 17 (uy), 18 (ishxona) va CI'dagi 16 da; prod compose faqat YAML sifatida | birinchi deployda |
| Telegram bot: webhook, Mini App `initData`, guruh xabarlari, rasm, tasdiqlash tugmalari | faqat testlarda (soxta Telegram), bot tokeni boʻlmagan | token kiritilgach |
| Bank xabarlarini tahlil qilish | oʻylab topilgan namunalar bilan | haqiqiy xabar matnlari kelganda — `internal/smartentry` jadval testlariga qoʻshiladi |
| Soliq cheki QR kodi | hujjatlar boʻyicha, haqiqiy chek skanerlanmagan | haqiqiy chek bilan |
| PWA: oʻrnatish, oflayn navbat, "ulashish" | kompyuter brauzerida | telefonda |
| VPS'dagi RAM va API p95 | lokalda (ilova boʻsh holatda ≈ 17 MB) | deploydan keyin |

## Rejada bor, lekin yozilmagan

- **Gap** (navbatli jamgʻarma) — 5-bosqichdan qoldirilgan.
- **Chekdan summa va mahsulotlar roʻyxati.** QR kodda summa yoʻq, soliq sahifasining rasmiy API'si
  yoʻq; egasi qaror qilgach va haqiqiy namunalar bilan. **Shaxsiy inflyatsiya** shunga bogʻliq.
- **Sirli xarajat** (sovgʻa belgilangan sanagacha boshqalardan yashirin).
- **Takrorlanuvchi choʻntak puli** — hozir ota-ona har safar oʻzi oʻtkazadi.
- **Butun bazaning tungi nusxasi** (`pg_dump`). Distroless image'da `pg_dump` yoʻq, alohida yechim
  kerak. Hozir bori: bot har oyning 1-kuni boshliqlarga xonadon nusxasini (JSON) fayl qilib yuboradi,
  `/nusxa` bilan istalgan payt olinadi — bu bazani tiklash vositasi emas.
- **Xonadonlararo kommunal:** farzand ota-ona kommunalini toʻlasa, ikki xonadonda ham aks etishi.
- **`uz-Cyrl` va `ru` lugʻatlari** — hozir faqat `uz` (lotin).
- **`.xlsx` eksport** — hozir CSV (Excel ochadi).
- **PWA ikonkalari PNG'da** — hozir faqat SVG; ayrim qurilmalarga PNG kerak boʻlishi mumkin
  (telefonda sinalganda aniqlanadi).

## Maʼlum kamchiliklar va murosalar

- Baza administratori paroli (`DB_ADMIN_PASSWORD`) ilova konteynerining muhitida turadi: ilova rolni
  ishga tushishda oʻzi tayyorlaydi. Keyin buni bir martalik konteynerga ajratish mumkin —
  `store.Provision` oʻzgarmaydi. Sababi va tafsiloti: DEPLOY.md, "Baza rollari".
- `GET /households/{id}/summary` begona xonadon uchun majburiy query parametrlarisiz chaqirilsa
  `404` emas, `422` qaytaradi (validatsiya ruxsat tekshiruvidan oldin; maʼlumot sizmaydi).
- Doiradan chiqib ketgan xonadon qabul qiluvchi boʻlgan tasdiqlanmagan oʻtkazmalar yopiq ishda
  qolib ketadi — ularni tasdiqlash hech kimga taklif qilinmaydi.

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

Windows'da `postgres.exe` administrator huquqli oynadan ishlamaydi — `pg_ctl` orqali ishga
tushiriladi. **5432-portdagi PostgreSQL boshqa loyihalarniki: unga tegilmaydi.** Bunday klaster
Windows xizmati emas: kompyuter qayta yoqilgach, yuqoridagi `pg_ctl ... start` qaytadan beriladi.

### Kompyuterlar

| | Uy | Ishxona |
|---|---|---|
| Repozitoriy | (yozilmagan) | `D:\PROJECTS\rozgor` |
| Baza (5439) | alohida klaster, PostgreSQL 17 | alohida klaster, PostgreSQL 18: `D:\PROJECTS\rozgor-pgdata`, `C:\Program Files\PostgreSQL\18\bin` |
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
- `npm run lint` va `npm run build` oʻtadi, faqat sekin (bir necha daqiqa).

### Testlar haqida

- Web testlaridagi soxta server (`src/api/mock.ts`) maʼlumotlarini **joriy vaqtga nisbatan** yaratadi:
  tarixdagi birinchi qator kun va soatga qarab oʻzgaradi (masalan, dushanba 13:00 gacha — haftalik
  oʻtkazma, soʻngra — boshqa amal). Test "birinchi qator"ning turiga tayanmasin: kerak boʻlsa
  `?type=` filtri bilan aniq turni oladi. PR #9 dagi yiqilish shundan edi.
- Kutishni "qandaydir soʻrov keldi" bilan emas, natija bilan qiling (masalan, roʻyxatda qator
  paydo boʻldi yoki yoʻqoldi): bir ekran bir xil yoʻlga bir nechta soʻrov yuborishi mumkin.

## Claude Code bilan davom ettirish

- `CLAUDE.md` avtomatik oʻqiladi. "Ish tartibi" amalda: har ish alohida tarmoqda va PR orqali;
  `master`ga birlashtirish va deploy — faqat egasi aytganda (`master` = prod).
- Claude Code xotirasi va sessiya tarixi kompyuterdan kompyuterga oʻtmaydi. Kerakli hamma narsa
  shu faylda va repozitoriyda; yangi sessiyani "docs/HOLAT.md ni oʻqi" deb boshlash yetarli.
- `.claude/launch.json` — preview serverlari: `rozgor-api` (:8080, dev-kirish yoqilgan) va
  `rozgor-web` (:5173). `rozgor-api` buyrugʻi PowerShell orqali yozilgan (Windows).
- **Ikki kompyuterdan ishlash** (uy va ishxona, bir vaqtda ham). Sessiyalar bir-birini koʻrmaydi, shuning
  uchun:
  - bitta vazifa — bitta sessiya; bir xil taklifni ikki joyda tasdiqlamang (PR #9 dagi testni ikki
    sessiya bir vaqtda tuzata boshlagan edi);
  - yangi ishdan oldin `git fetch` va `gh pr list` — boshqa joyda nima ochiq ekanini koʻrish uchun;
  - ish tugagach holat shu faylga yoziladi va `master`ga tushadi.

## Repozitoriy holati

- PR #1–#12 birlashtirilgan, ochiq PR yoʻq (shu faylni yangilagan PR'dan tashqari).
- Birlashtirilgan tarmoqlar oʻchiriladi: 2026-11-16 da hammasi oʻchirildi, GitHub'da faqat `master`
  turadi (kerak boʻlsa, PR sahifasidagi "Restore branch" bilan qaytariladi). Boshqa kompyuterda eski
  lokal tarmoqlar qolgan boʻlsa: `git switch master && git pull && git fetch --prune`, keyin
  `git branch -d <nom>`.
