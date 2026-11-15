-- Roʻzgʻor 0005: byudjet, maqsadlar, valyuta kurslari, guruh chati.
--
-- Model:
--   * `budgets` — oylik limit: bitta xarajat toifasi uchun yoki (category_id NULL) barcha
--     xarajatlar uchun. Har oy qaytadan boshlanadi; sarf yozuvlardan hisoblanadi (toifa va
--     uning ichki toifalari). Limitlar pulni cheklamaydi — faqat koʻrsatadi va ogohlantiradi.
--   * `goals` — jamgʻarma maqsadi. Pul aniq bir hisobda yigʻiladi; taraqqiyot = shu hisob
--     balansi. Bitta hisob — bitta faol maqsad.
--   * `exchange_rates` — Markaziy bank kurslari (1 birlik uchun soʻm). Umumiy maʼlumot, tenant
--     emas. Faqat koʻrsatish uchun ("≈ soʻmda"): ledgerdagi summalar hech qachon qayta hisoblanmaydi.
--   * `household_chats` — xonadonga ulangan Telegram guruhi: haftalik va oylik hisobot shu yerga.
--   * `notifications` endi guruh chatiga ham yuborilishi mumkin (chat_id).

-- ── Byudjetlar ──────────────────────────────────────────────────────────────
CREATE TABLE budgets (
  id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id   BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  category_id    BIGINT,                  -- NULL = umumiy oylik limit
  currency       TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  amount_minor   BIGINT NOT NULL CHECK (amount_minor > 0),
  alert_percent  INT NOT NULL DEFAULT 80 CHECK (alert_percent BETWEEN 50 AND 99),
  created_by     BIGINT NOT NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  archived_at    TIMESTAMPTZ,
  UNIQUE (id, household_id),
  FOREIGN KEY (category_id, household_id) REFERENCES categories (id, household_id),
  FOREIGN KEY (created_by, household_id)  REFERENCES memberships (id, household_id)
);

CREATE INDEX budgets_household_idx ON budgets (household_id);
-- Bitta toifa (yoki umumiy limit) va valyuta uchun bitta faol byudjet.
CREATE UNIQUE INDEX budgets_active_uq ON budgets (household_id, COALESCE(category_id, 0), currency)
  WHERE archived_at IS NULL;
CREATE TRIGGER budgets_set_updated_at BEFORE UPDATE ON budgets
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ── Maqsadlar ───────────────────────────────────────────────────────────────
CREATE TABLE goals (
  id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id  BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  title         TEXT NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 80),
  icon          TEXT NOT NULL DEFAULT 'coins' CHECK (icon ~ '^[a-z0-9-]{1,40}$'),
  target_minor  BIGINT NOT NULL CHECK (target_minor > 0),
  currency      TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  account_id    BIGINT NOT NULL,          -- jamgʻarma shu hisobda yigʻiladi
  member_id     BIGINT,                   -- kimning maqsadi; NULL = umumiy
  target_on     DATE,
  created_by    BIGINT NOT NULL,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  achieved_at   TIMESTAMPTZ,
  archived_at   TIMESTAMPTZ,
  UNIQUE (id, household_id),
  FOREIGN KEY (account_id, household_id) REFERENCES accounts (id, household_id),
  FOREIGN KEY (account_id, currency)     REFERENCES accounts (id, currency),
  FOREIGN KEY (member_id, household_id)  REFERENCES memberships (id, household_id),
  FOREIGN KEY (created_by, household_id) REFERENCES memberships (id, household_id)
);

CREATE INDEX goals_household_idx ON goals (household_id);
CREATE UNIQUE INDEX goals_account_uq ON goals (account_id) WHERE archived_at IS NULL;
CREATE TRIGGER goals_set_updated_at BEFORE UPDATE ON goals
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ── Valyuta kurslari ────────────────────────────────────────────────────────
CREATE TABLE exchange_rates (
  rate_on       DATE NOT NULL,
  currency      TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$' AND currency <> 'UZS'),
  uzs_per_unit  NUMERIC(18, 4) NOT NULL CHECK (uzs_per_unit > 0),
  fetched_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (rate_on, currency)
);

GRANT SELECT ON exchange_rates TO rozgor_app;   -- ochiq maʼlumot; yozish faqat tizim yoʻlida

-- ── Guruh chati ─────────────────────────────────────────────────────────────
CREATE TABLE household_chats (
  id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id    BIGINT NOT NULL UNIQUE REFERENCES households(id) ON DELETE CASCADE,
  chat_id         BIGINT NOT NULL UNIQUE,
  title           TEXT NOT NULL DEFAULT '' CHECK (char_length(title) <= 120),
  weekly_digest   BOOLEAN NOT NULL DEFAULT true,
  monthly_report  BOOLEAN NOT NULL DEFAULT true,
  linked_by       BIGINT NOT NULL,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (linked_by, household_id) REFERENCES memberships (id, household_id)
);

-- ── Xabarnomalar: guruh chatiga ham ─────────────────────────────────────────
ALTER TABLE notifications
  ALTER COLUMN user_id DROP NOT NULL,
  ADD COLUMN chat_id BIGINT,
  ADD CHECK ((user_id IS NULL) <> (chat_id IS NULL));
CREATE UNIQUE INDEX notifications_chat_dedupe_uq ON notifications (chat_id, dedupe_key)
  WHERE chat_id IS NOT NULL;
-- Ilova roli faqat odamga (user_id) yozadi; guruhga yuborish — faqat rejalashtirgich
-- (mavjud siyosat user_id ni tekshiradi, NULL boʻlsa oʻtmaydi; chat_id ga INSERT huquqi berilmagan).
-- Yangi tur: export_csv — foydalanuvchi oʻziga CSV faylni botda yuborishni soʻraydi (telefondagi
-- Telegram ichida fayl yuklab boʻlmaydi).
DROP POLICY notifications_insert ON notifications;
CREATE POLICY notifications_insert ON notifications FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_household_ids())
              AND user_id IN (SELECT app_visible_user_ids())
              AND kind IN ('confirm_request', 'confirm_rejected', 'reading_photo', 'utility_anomaly',
                           'export_csv', 'household_backup'));
-- household_backup: boshliq botda /nusxa deb soʻraganda navbatga qoʻyiladi (yuborish paytida
-- qabul qiluvchi boshliq ekani qayta tekshiriladi, shuning uchun boshqa rol uni ololmaydi).

-- ── RLS va ruxsatlar ────────────────────────────────────────────────────────
-- Byudjet va maqsadlarni boshqarish — owner/adult; oʻqish — ledgerni oʻqiydiganlar.
ALTER TABLE budgets ENABLE ROW LEVEL SECURITY;
CREATE POLICY budgets_select ON budgets FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY budgets_insert ON budgets FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_manage_household_ids())
              AND created_by IN (SELECT app_member_ids()));
CREATE POLICY budgets_update ON budgets FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_manage_household_ids()))
  WITH CHECK (household_id IN (SELECT app_manage_household_ids()));
GRANT SELECT ON budgets TO rozgor_app;
GRANT INSERT (household_id, category_id, currency, amount_minor, alert_percent, created_by) ON budgets TO rozgor_app;
GRANT UPDATE (amount_minor, alert_percent, archived_at) ON budgets TO rozgor_app;

ALTER TABLE goals ENABLE ROW LEVEL SECURITY;
CREATE POLICY goals_select ON goals FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY goals_insert ON goals FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_manage_household_ids())
              AND created_by IN (SELECT app_member_ids()));
CREATE POLICY goals_update ON goals FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_manage_household_ids()))
  WITH CHECK (household_id IN (SELECT app_manage_household_ids()));
GRANT SELECT ON goals TO rozgor_app;
GRANT INSERT (household_id, title, icon, target_minor, currency, account_id, member_id, target_on, created_by)
  ON goals TO rozgor_app;
GRANT UPDATE (title, icon, target_minor, account_id, member_id, target_on, achieved_at, archived_at)
  ON goals TO rozgor_app;

-- Guruhni ulash va uzish — boshliq; koʻrish — barcha aʼzolar.
ALTER TABLE household_chats ENABLE ROW LEVEL SECURITY;
CREATE POLICY household_chats_select ON household_chats FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_household_ids()));
-- Ulash — faqat tizim yoʻlida (bot): chat_id Telegram'ning oʻzidan olinadi va ulayotgan odam
-- oʻsha guruhda ekani tekshiriladi. Ilova roliga INSERT berilmagan — aks holda boshliq
-- toʻgʻridan-toʻgʻri SQL bilan begona guruh raqamini yozib, hisobotlarni oʻsha yerga yoʻnaltirardi.
CREATE POLICY household_chats_update ON household_chats FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_owned_household_ids()))
  WITH CHECK (household_id IN (SELECT app_owned_household_ids()));
CREATE POLICY household_chats_delete ON household_chats FOR DELETE TO rozgor_app
  USING (household_id IN (SELECT app_owned_household_ids()));
GRANT SELECT, DELETE ON household_chats TO rozgor_app;
GRANT UPDATE (title, weekly_digest, monthly_report) ON household_chats TO rozgor_app;
