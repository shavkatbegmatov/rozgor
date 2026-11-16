-- Roʻzgʻor 0008: butun bazaning tungi zaxira nusxasi.
--
-- Model:
--   * Ilova har tun (03:00, Asia/Tashkent) bazadagi hamma jadvalning maʼlumotini oʻqiydi, siqadi,
--     shifrlaydi va faylni Telegram orqali tizim egasiga yuboradi (`internal/backup`). Fayl serverda
--     saqlanmaydi. Sxema nusxaga kirmaydi: u migratsiyalardan tiklanadi.
--   * `backup_log` — yuborilgan nusxalar jurnali: Telegram qabul qilgan har bir fayl — bitta qator.
--     Navbatdagi nusxa oxirgi `sent_at` eng soʻnggi 03:00 chegarasidan eski boʻlsa olinadi. Shuning
--     uchun qayta ishga tushish (deploy) nusxani takrorlamaydi, oʻtkazib yuborilgan tun esa ilova
--     koʻtarilishi bilan toʻldiriladi.
--   * Tizim jadvali, tenant emas: `rozgor_app` unga umuman kira olmaydi (GRANT yoʻq) — u bilan
--     faqat tizim yoʻli (rol almashtirmagan tranzaksiya) ishlaydi.
--   * Vaqtlarni ilova oʻz soati boʻyicha yozadi (standart qiymat yoʻq): navbat ham shu soat bilan
--     hisoblanadi.

CREATE TABLE backup_log (
  id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  taken_at     TIMESTAMPTZ NOT NULL,                    -- nusxa olingan payt
  sent_at      TIMESTAMPTZ NOT NULL,                    -- Telegram faylni qabul qilgan payt
  size_bytes   BIGINT NOT NULL CHECK (size_bytes > 0),  -- shifrlangan fayl hajmi
  table_count  INT    NOT NULL CHECK (table_count > 0),
  row_count    BIGINT NOT NULL CHECK (row_count >= 0)
);

CREATE INDEX backup_log_sent_idx ON backup_log (sent_at DESC);
