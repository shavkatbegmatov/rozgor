# Roʻzgʻor — shaxsiy Telegram (MTProto) → HUMO koʻprigi

Bu kichik, mustaqil Go dasturi sizning **shaxsiy Telegram akkauntingizda faqat tanlangan bank botlarini** (masalan, `@HUMOcardbot`) **faqat oʻqish (read-only)** rejimida tinglaydi va yangi toʻlov/amaliyot xabarini darhol Roʻzgʻorning `POST /api/v1/ingest/bank` manziliga yuboradi.

- **Hech narsa avtomatik yozilmaydi:** Roʻzgʻor faqat Telegram botingizga **«💾 Saqlash / 🏷 Toifa / 👛 Hisob / ✖️ Bekor qilish»** tugmali qoralama chiqaradi.
- **Maxfiylik:** boshqa chat va guruhlar umuman oʻqilmaydi; bank xabari matni, karta raqami va summalar hech qachon logga yoki diskka yozilmaydi.
- **Uzilishda yoʻqolmaydi:** Roʻzgʻor javob bermasa (masalan, yangilanayotganda), xabarlar navbatda kutadi va tartibi bilan qayta yuboriladi. Bot qoralamani chatga yetkaza olmasa ham (yangilanishdan keyingi soniyalar, Telegram xatosi) shu xabar yarim soatgacha qayta yuboriladi. Koʻprik oʻzi toʻxtab qolsa ham, keyingi ishga tushganda oxirgi yetkazilgan xabardan davom etadi.
- **Takroriy himoya:** ham lokal `.tg-state.json` (oxirgi `message_id`), ham Roʻzgʻorning `clientId` kaliti bitta xabarni ikki marta yubormaslikni kafolatlaydi.

> ⚠️ **Xavfsizlik:** `.tg-session.json` — sizning Telegram sessiyangiz. Uni **faqat oʻz shaxsiy kompyuteringizda yoki shaxsiy serveringizda** saqlang va hech kimga bermang.

---

## 1-qadam: Telegram API kalitini olish (1 daqiqa)

1. [https://my.telegram.org](https://my.telegram.org) ga telefon raqamingiz bilan kiring.
2. **API development tools** boʻlimida yangi ilova yarating (nomi ixtiyoriy, masalan `rozgor-humo`, platforma `Desktop`).
3. `App api_id` (`TG_API_ID`) va `App api_hash` (`TG_API_HASH`) qiymatlarini nusxalab oling.

## 2-qadam: Roʻzgʻordan shaxsiy ingest token olish

1. Roʻzgʻorda **Sozlamalar → Avto-yuborish** (`/settings/ingest`) ga kiring.
2. Qurilma nomi (masalan `HUMO Telegram Bridge`) yozib **«Token yaratish»** ni bosing.
3. Chiqqan `rzi_...` tokenini nusxalang.

## 3-qadam: Sozlash va ishga tushirish

```powershell
cd tools\tg-bridge
Copy-Item .env.example .env
# .env faylida TG_API_ID, TG_API_HASH, ROZGOR_BASE_URL va ROZGOR_INGEST_TOKEN ni toʻldiring
```

### Birinchi sinov (hech narsa yubormasdan — `-dry-run`)

```powershell
go run . -backfill-days 3 -once -dry-run
```

Birinchi marta ishga tushganda terminalda Telegram tasdiqlash kodi (va agar 2FA yoqilgan boʻlsa, parolingiz) soʻraladi. Sessiya `.tg-session.json` fayliga saqlanadi — keyingi safar qayta login soʻramaydi.

### Oxirgi 7 kunlik HUMO xabarlarini bir martada qoralama qilib yuborish

```powershell
go run . -backfill-days 7 -once
```

Qoralamalar botda 14 kun kutadi (koʻpi bilan 500 ta, ortigʻi eskisini siqib chiqaradi): hammasini shu zahoti saqlash shart emas.

### Doimiy (24/7 real vaqt) rejimda ishlatish

```powershell
go run .
# yoki bitta exe yigʻib ishlatish:
go build -o tg-bridge.exe .
.\tg-bridge.exe
```

## Docker (shaxsiy VPS uchun)

Konteyner oddiy foydalanuvchi (65532) nomidan yuradi, shuning uchun `tg-bridge-data` papkasi oʻshaniki boʻlishi kerak. Birinchi marta `docker run -it --rm …` bilan ishga tushirib Telegram'ga kiring (sessiya shu papkada qoladi), soʻng doimiy ishga tushiring:

```bash
docker build -t rozgor-tg-bridge ./tools/tg-bridge
mkdir -p tg-bridge-data && sudo chown 65532:65532 tg-bridge-data
docker run -d --name rozgor-tg-bridge --restart unless-stopped \
  --env-file ./tools/tg-bridge/.env \
  -v $(pwd)/tg-bridge-data:/data \
  rozgor-tg-bridge
```
