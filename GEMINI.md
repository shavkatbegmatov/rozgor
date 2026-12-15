# Roʻzgʻor — Gemini uchun kirish

Bu fayl faqat koʻrsatkich. Loyiha qoidalari va holati quyidagi ikki faylda — ishni boshlashdan oldin
ikkalasi toʻliq oʻqiladi:

1. [CLAUDE.md](CLAUDE.md) — loyiha qoidalari. Nomiga qaramay, har qanday yordamchi uchun majburiy
   (pastda import qilingan).
2. [docs/HOLAT.md](docs/HOLAT.md) — joriy holat: nima prod'da, nima sinalmagan, navbatda nima. Avval
   "Navbatdagi ish" boshidagi «Hozirgi nuqta», keyin "Kompyuterlar" (shu kompyuterdagi baza va test
   buyruqlari).

Qoidalar manbai — `CLAUDE.md`; bu yerga qoida yozilmaydi. Quyidagi uchtasi faqat eslatma, chunki xatosi
qimmat:

- `master` = prod: `master`ga har birlashtirish CI yashil boʻlsa darhol deploy qiladi. Egasining
  koʻrsatmasi (2026-12-16): ish tayyor boʻlib, barcha mahalliy tekshiruvlar oʻtgach avtomatik commit,
  push, PR, yashil CI dan keyin `master`ga birlashtirib prod'ga deploy qilinadi (`CLAUDE.md`).
- 5432-portdagi (ishxonada 5433 ham) PostgreSQL boshqa loyihalarniki — tegilmaydi. Loyiha bazasi: 5439.
- Haqiqiy bank fayllari va xabarlari repozitoriyga tushmaydi; testlardagi hamma namuna oʻylab topilgan.

@./CLAUDE.md
