# Roʻzgʻor

Oilaviy moliya tizimi: kundalik xarajatlar, oila aʼzolari oʻrtasidagi oldi-berdi, kommunal
toʻlovlar, bir nechta xonadon va oila doirasi. Telegram bot, Telegram Mini App va brauzer orqali
ishlaydi.

Bitta Go binar (REST API, bot, rejalashtirgich va embed qilingan React SPA) va PostgreSQL.
Asosiy cheklov — kichik VPS'da RAM va CPU tejash.

## Lokal ishga tushirish

Kerak: Docker, Go 1.27, Node 24.

```bash
docker compose -f docker-compose.dev.yml up -d   # PostgreSQL: 127.0.0.1:5439

cd rozgor-api
go run ./cmd/server          # API :8080, migratsiyalar startda qoʻllanadi

cd rozgor-web
npm ci
npm run dev                  # http://localhost:5173, /api → :8080 (boshqa port: ROZGOR_API_PORT)
```

Muhit oʻzgaruvchilari: [.env.example](.env.example). Tekshiruvlar:

```bash
cd rozgor-api && go vet ./... && go test ./...
cd rozgor-web && npm run typecheck && npm run lint && npm test && npm run build
```

## Hujjatlar

- [docs/HOLAT.md](docs/HOLAT.md) — hozirgi holat, sinalmagan joylar, navbatdagi ish
- [docs/PLAN.md](docs/PLAN.md) — reja va bosqichlar
- [docs/openapi.yaml](docs/openapi.yaml) — API shartnomasi
- [DEPLOY.md](DEPLOY.md) — Coolify'ga deploy
- [CLAUDE.md](CLAUDE.md) — loyiha qoidalari
