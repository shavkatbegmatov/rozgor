-- Roʻzgʻor 0014: tillar ishga tushganda saqlangan tillarni `uz` ga qaytarish.
--
-- Nega:
--   * Shu migratsiyadan oldin sozlamalarda "Русский" yoki "Ўзбекча" ni tanlab saqlash mumkin edi,
--     lekin ilova ham, bot ham baribir oʻzbekcha (lotin) gapirardi — sozlamada "toʻliq tarjima faqat
--     oʻzbek (lotin) tilida" deb yozilgan edi. Taʼsiri boʻlmagan paytda qilingan tanlov haqiqiy tanlov
--     emas: deploydan keyin bunday foydalanuvchiga hamma narsa birdan boshqa tilda ochilib qolmasin.
--   * Qoida: deploy hech kimning tilini oʻzgartirmaydi. Hamma mavjud foydalanuvchi `uz` da qoladi;
--     boshqa tilni xohlagan odam deploydan keyin uni qaytadan tanlaydi (sozlamalar yoki botda `/til`).
--   * Faqat shu migratsiya paytida mavjud boʻlgan qatorlarga tegadi. Keyin roʻyxatdan oʻtgan
--     foydalanuvchi Telegram ilovasi tilida boshlaydi (`auth.UpsertTelegramUser`).
--   * Sxema oʻzgarmaydi, yangi jadval yoʻq.

UPDATE users SET locale = 'uz' WHERE locale <> 'uz';
