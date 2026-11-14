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
| `COOLIFY_API_TOKEN` | Coolify API token (Bearer), deploy ruxsati bilan |

**Variables:**

| Variable | Qiymat |
|---|---|
| `DEPLOY_ENABLED` | `true` — deploy job'ni yoqadi. Boʻlmasa image baribir push qilinadi, deploy esa skip boʻladi va run sahifasida ogohlantirish chiqadi |

`GITHUB_TOKEN` (avtomatik) ghcr'ga push uchun yetarli, alohida secret kerak emas.

> ⚠️ Deploy endpointi **POST** talab qiladi (GET → `405`). Qoʻlda sinash:
> ```bash
> curl -X POST -d '' -H "Authorization: Bearer $COOLIFY_API_TOKEN" "$COOLIFY_WEBHOOK_URL"
> ```

## 2. Server — bir martalik tayyorgarlik

GHCR image'i private boʻlgani uchun serverda **bir marta** login qilinadi (Coolify → Terminal):

```bash
docker login ghcr.io -u shavkatbegmatov
# Password soʻralganda PAT kiritiladi (buyruq qatoriga yozilmaydi — shell tarixida qolmasin)
```

PAT olish: GitHub → Settings → Developer settings → Personal access tokens (classic) → faqat
**read:packages** ruxsati bilan. Agar serverda Protektor uchun login allaqachon qilingan boʻlsa,
oʻsha PAT shu egadagi `rozgor` paketini ham oʻqiy oladi — qayta login shart emas.

## 3. Coolify — bir martalik setup

1. **Project** yarating (masalan "Roʻzgʻor") → **+ New Resource** → **Docker Compose** →
   repo `https://github.com/shavkatbegmatov/rozgor`, branch `master`.
   ⚠️ *Tasdiqlash kerak:* repo private boʻlsa Coolify unga qanday kirishi (GitHub App yoki deploy
   key) Protektor qoʻllanmasida yozilmagan — Protektor resursi qanday ulanganini koʻrib, xuddi
   shunday qiling.
2. **Docker Compose location**: `infra/coolify/docker-compose.yml`
3. **Environment Variables** (Coolify UI'da):

| ENV | Qiymat | Izoh |
|---|---|---|
| `DB_PASSWORD` | kuchli parol (`openssl rand -hex 24`) | **majburiy** — boʻlmasa compose ishga tushmaydi |
| `PUBLIC_BASE_URL` | `https://<domen>` | **majburiy** — webhook URL, Mini App tugmasi va ruxsat etilgan origin shundan |
| `TELEGRAM_BOT_TOKEN` | @BotFather tokeni (4-boʻlim) | **majburiy** — kirish Telegram orqali |
| `TELEGRAM_WEBHOOK_SECRET` | `openssl rand -hex 32` (5-boʻlim) | **majburiy** |
| `DB_NAME` / `DB_USERNAME` | `rozgor` / `rozgor` | ixtiyoriy, standart qiymatlar bor |
| `DB_MAX_CONNS` | `5` | ixtiyoriy |
| `SESSION_TTL_HOURS` | `720` | ixtiyoriy |
| `LOG_LEVEL` | `info` | ixtiyoriy |
| `IMAGE_TAG` | `latest` | ixtiyoriy, faqat rollback uchun (pastda) |

   Compose'da qatʼiy yozilganlar (UI'da berish shart emas, bersangiz ham oʻzgarmaydi):
   `APP_ENV=production`, `TELEGRAM_MODE=webhook`, `TRUST_PROXY_HEADERS=true`, `AUTH_DEV_LOGIN=false`,
   `GOMEMLIMIT=64MiB`, `TZ=Asia/Tashkent`, `DB_HOST=rozgor-db`, `DB_PORT=5432`, `DB_SSLMODE=disable`.

4. **Domen**: Domains → Add → servis **`rozgor-app`**, `https://<domen>`, **Port 8080**. SSL avtomatik
   (Traefik + Let's Encrypt). `rozgor-db` ga domen ULANMAYDI.
   Domenni `https://<domen>:8080` koʻrinishida yozish ham ishlaydi, lekin compose'dagi
   `expose: ["8080"]` UI'dan mustaqil ravishda portni aytib turadi.
5. **Auto Deploy'ni OʻCHIRING** (resurs sozlamalarida) — deploy'ni GitHub Actions boshqaradi, image
   tayyor boʻlgandan keyin. **Deploy webhook** URL'ini oling → GitHub secret `COOLIFY_WEBHOOK_URL`;
   API token → `COOLIFY_API_TOKEN`.
6. GitHub'da `DEPLOY_ENABLED=true` variable qoʻying → keyingi `master` push toʻliq avtomatik.

> ⚠️ *Tasdiqlash kerak:* MinTrans CI'dagi izohga koʻra Coolify ≥ 4.6 da deploy endpointi **Service**
> turidagi resurs uchun image'ni qayta tortmasligi mumkin. Compose'da `pull_policy: always` turibdi;
> birinchi deploy'dan keyin `/healthz` dagi `version` yangi commit SHA'siga teng ekanini albatta
> tekshiring (6-boʻlim). Teng boʻlmasa — Coolify'da "Pull latest and restart" bilan qayta deploy qiling
> va bu holatni shu faylga yozib qoʻying.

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

- [ ] GitHub Actions: `API (Go)`, `Web (React)`, `Build & push image`, `Deploy to Coolify` — hammasi yashil.
      ⚠️ CI qizil boʻlsa deploy SKIP boʻladi va eski image ishlashda davom etadi — har push'dan keyin
      Actions'ni koʻring.
- [ ] Coolify: ikkala konteyner **healthy**.
- [ ] Jonlilik:
      ```bash
      curl -fsS https://<domen>/healthz
      # {"status":"ok","version":"<commit SHA>"}
      ```
      `version` oxirgi `master` commit SHA'siga teng boʻlsin — aks holda eski image ishlayapti.
- [ ] `https://<domen>/` brauzerda ochiladi (SPA).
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

## Orqaga qaytarish (rollback)

CI har commit'ni `:<sha>` tegi bilan ham push qiladi. Coolify → Environment Variables →
`IMAGE_TAG=<sha>` → Redeploy. Muammo tuzatilgach `IMAGE_TAG` ni oʻchiring → Redeploy.
Migratsiya bilan kelgan versiyadan orqaga qaytishda sxema eski koddan yangi boʻlib qoladi —
bunday holatda ehtiyot boʻling.

## Zaxira nusxa (backup)

Avtomatik backup keyingi bosqichda qoʻshiladi (docs/PLAN.md); hozircha u **yoʻq**.
