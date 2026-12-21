-- Roʻzgʻor 0025: telefon bildirishnomalarini qoralama sifatida yuborish uchun shaxsiy tokenlar.
--
-- Model:
--   * Foydalanuvchi (owner, adult, proxy) xonadon ichida oʻzi uchun shaxsiy ingest token
--     yaratadi (koʻpi bilan 5 ta faol). Asl qiymat faqat yaratilganda bir marta koʻrinadi;
--     bazada faqat `sha256(secret)` (`token_hash`) va birinchi 10 belgi (`token_prefix`)
--     saqlanadi.
--   * Telefon (MacroDroid, Tasker, iOS Shortcuts) `POST /api/v1/ingest/bank` ga
--     `Authorization: Bearer <secret>` bilan bank bildirishnomasi matnini yuboradi.
--     Server hech qachon avtomatik amal yozmaydi va xom matnni saqlamaydi — faqat
--     foydalanuvchining Telegram botiga «Saqlash / Toifa / Hisob / Bekor qilish» tugmali
--     qoralama yuboradi.
--   * Izolyatsiya: `household_id` + `user_id` + RLS. Foydalanuvchi faqat OʻZ tokenlarini
--     koʻradi, yaratadi va bekor qiladi (`rozgor_app` ga `token_hash` ustida SELECT yoʻq;
--     tokenni tekshirish `WithSystem` orqali bajariladi).

CREATE TABLE ingest_tokens (
  id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id  BIGINT NOT NULL REFERENCES households (id) ON DELETE CASCADE,
  user_id       BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  label         TEXT NOT NULL CHECK (char_length(label) BETWEEN 1 AND 60),
  token_hash    BYTEA NOT NULL UNIQUE,
  token_prefix  TEXT NOT NULL CHECK (char_length(token_prefix) BETWEEN 4 AND 16),
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_used_at  TIMESTAMPTZ,
  revoked_at    TIMESTAMPTZ
);

CREATE INDEX ingest_tokens_user_hh_idx
  ON ingest_tokens (household_id, user_id)
  WHERE revoked_at IS NULL;

ALTER TABLE ingest_tokens ENABLE ROW LEVEL SECURITY;

CREATE POLICY ingest_tokens_select ON ingest_tokens FOR SELECT TO rozgor_app
  USING (user_id = app_user_id() AND household_id IN (SELECT app_ledger_write_household_ids()));
CREATE POLICY ingest_tokens_insert ON ingest_tokens FOR INSERT TO rozgor_app
  WITH CHECK (user_id = app_user_id() AND household_id IN (SELECT app_ledger_write_household_ids()));
CREATE POLICY ingest_tokens_update ON ingest_tokens FOR UPDATE TO rozgor_app
  USING (user_id = app_user_id() AND household_id IN (SELECT app_ledger_write_household_ids()))
  WITH CHECK (user_id = app_user_id() AND household_id IN (SELECT app_ledger_write_household_ids()));

GRANT SELECT (id, household_id, user_id, label, token_prefix, created_at, last_used_at, revoked_at)
  ON ingest_tokens TO rozgor_app;
GRANT INSERT (household_id, user_id, label, token_hash, token_prefix)
  ON ingest_tokens TO rozgor_app;
GRANT UPDATE (revoked_at)
  ON ingest_tokens TO rozgor_app;
