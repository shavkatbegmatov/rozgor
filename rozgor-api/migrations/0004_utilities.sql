-- Roʻzgʻor 0004: kommunal xizmatlar, hisoblagich koʻrsatkichlari, takrorlanuvchi toʻlovlar.
--
-- Model:
--   * `properties` — obyekt: uy, kvartira, dala hovli. Xizmatlar obyektga bogʻlanadi.
--   * `utility_services` — bitta xizmat (elektr, gaz, suv, internet, ...): yetkazib beruvchi,
--     shaxsiy hisob raqami, oʻlchov birligi, pogʻonali tarif, toʻlov va koʻrsatkich kunlari.
--     tariff — JSON massiv: [{"upTo": 200, "priceMinor": 45000}, {"upTo": null, "priceMinor": 90000}]
--     (birlik narxi tiyinda, pogʻona chegarasi birlikda; oxirgi pogʻona chegarasiz).
--   * `meter_readings` — hisoblagich koʻrsatkichi (pul emas, shuning uchun NUMERIC), ixtiyoriy
--     rasm (Telegram file_id) va oldindan toʻlangan balans (yetkazib beruvchidagi qoldiq).
--   * Toʻlov — oddiy `expense` amali, `utility_service_id` bilan xizmatga bogʻlangan.
--   * `recurring_rules` — takrorlanuvchi toʻlov yoki daromad (ijara, bogʻcha, obuna, maosh):
--     jadval boʻyicha eslatma; pul oʻzi yozilmaydi — foydalanuvchi tasdiqlagach amal yoziladi
--     va `recurring_rule_id` bilan bogʻlanadi.

-- ── Obyektlar ───────────────────────────────────────────────────────────────
CREATE TABLE properties (
  id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id  BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  name          TEXT NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 60),
  kind          TEXT NOT NULL DEFAULT 'house' CHECK (kind IN ('house', 'apartment', 'dacha', 'other')),
  note          TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  archived_at   TIMESTAMPTZ,
  UNIQUE (id, household_id)
);

CREATE INDEX properties_household_idx ON properties (household_id);
CREATE TRIGGER properties_set_updated_at BEFORE UPDATE ON properties
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ── Kommunal xizmatlar ──────────────────────────────────────────────────────
CREATE TABLE utility_services (
  id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id    BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  property_id     BIGINT NOT NULL,
  kind            TEXT NOT NULL CHECK (kind IN (
                    'electricity', 'gas', 'cold_water', 'hot_water', 'heating', 'waste',
                    'internet', 'phone', 'tv', 'maintenance', 'tax', 'other')),
  name            TEXT NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 60),
  provider        TEXT NOT NULL DEFAULT '' CHECK (char_length(provider) <= 80),
  account_number  TEXT NOT NULL DEFAULT '' CHECK (char_length(account_number) <= 40),
  unit            TEXT NOT NULL DEFAULT 'none' CHECK (unit IN ('kwh', 'm3', 'gcal', 'none')),
  has_meter       BOOLEAN NOT NULL DEFAULT false,
  prepaid         BOOLEAN NOT NULL DEFAULT false,
  tariff          JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(tariff) = 'array'),
  currency        TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  category_id     BIGINT,                 -- toʻlov qaysi xarajat toifasiga yoziladi
  billing_day     INT CHECK (billing_day BETWEEN 1 AND 28),   -- har oy toʻlov eslatmasi
  reading_day     INT CHECK (reading_day BETWEEN 1 AND 28),   -- har oy koʻrsatkich eslatmasi
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  archived_at     TIMESTAMPTZ,
  UNIQUE (id, household_id),
  FOREIGN KEY (property_id, household_id) REFERENCES properties (id, household_id),
  FOREIGN KEY (category_id, household_id) REFERENCES categories (id, household_id),
  CHECK (has_meter OR reading_day IS NULL),
  CHECK (has_meter = (unit <> 'none'))
);

CREATE INDEX utility_services_household_idx ON utility_services (household_id);
CREATE TRIGGER utility_services_set_updated_at BEFORE UPDATE ON utility_services
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ── Hisoblagich koʻrsatkichlari ─────────────────────────────────────────────
CREATE TABLE meter_readings (
  id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id   BIGINT NOT NULL,
  service_id     BIGINT NOT NULL,
  reading_on     DATE NOT NULL,
  value          NUMERIC(14, 3) NOT NULL CHECK (value >= 0),
  is_reset       BOOLEAN NOT NULL DEFAULT false,   -- hisoblagich almashtirilgan: sarf shu qiymatdan
  balance_minor  BIGINT,                  -- yetkazib beruvchidagi qoldiq (oldindan toʻlov), ixtiyoriy
  photo_file_id  TEXT CHECK (char_length(photo_file_id) <= 200),
  note           TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
  created_by     BIGINT NOT NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (id, household_id),
  UNIQUE (service_id, reading_on),
  FOREIGN KEY (service_id, household_id) REFERENCES utility_services (id, household_id) ON DELETE CASCADE,
  FOREIGN KEY (created_by, household_id) REFERENCES memberships (id, household_id)
);

CREATE INDEX meter_readings_service_idx ON meter_readings (service_id, reading_on DESC);

-- ── Takrorlanuvchi toʻlovlar ────────────────────────────────────────────────
CREATE TABLE recurring_rules (
  id                  BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id        BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  title               TEXT NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 80),
  kind                TEXT NOT NULL CHECK (kind IN ('expense', 'income')),
  amount_minor        BIGINT CHECK (amount_minor > 0),   -- NULL = har safar har xil
  currency            TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  account_id          BIGINT,
  category_id         BIGINT NOT NULL,
  member_id           BIGINT NOT NULL,                    -- kimga eslatiladi va kim nomiga yoziladi
  frequency           TEXT NOT NULL CHECK (frequency IN ('weekly', 'monthly', 'yearly')),
  weekday             INT CHECK (weekday BETWEEN 1 AND 7),          -- 1 = dushanba
  day_of_month        INT CHECK (day_of_month BETWEEN 1 AND 28),
  month               INT CHECK (month BETWEEN 1 AND 12),
  next_due_on         DATE NOT NULL,
  remind_days_before  INT NOT NULL DEFAULT 1 CHECK (remind_days_before BETWEEN 0 AND 7),
  utility_service_id  BIGINT,
  paused_at           TIMESTAMPTZ,
  created_by          BIGINT NOT NULL,
  created_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at          TIMESTAMPTZ NOT NULL DEFAULT now(),
  archived_at         TIMESTAMPTZ,
  UNIQUE (id, household_id),
  FOREIGN KEY (account_id, household_id)         REFERENCES accounts (id, household_id),
  FOREIGN KEY (account_id, currency)             REFERENCES accounts (id, currency),
  FOREIGN KEY (category_id, household_id)        REFERENCES categories (id, household_id),
  FOREIGN KEY (member_id, household_id)          REFERENCES memberships (id, household_id),
  FOREIGN KEY (created_by, household_id)         REFERENCES memberships (id, household_id),
  FOREIGN KEY (utility_service_id, household_id) REFERENCES utility_services (id, household_id),
  CHECK (CASE frequency
    WHEN 'weekly'  THEN weekday IS NOT NULL AND day_of_month IS NULL AND month IS NULL
    WHEN 'monthly' THEN day_of_month IS NOT NULL AND weekday IS NULL AND month IS NULL
    ELSE day_of_month IS NOT NULL AND month IS NOT NULL AND weekday IS NULL
  END)
);

CREATE INDEX recurring_rules_household_idx ON recurring_rules (household_id);
CREATE INDEX recurring_rules_due_idx ON recurring_rules (next_due_on)
  WHERE archived_at IS NULL AND paused_at IS NULL;
CREATE TRIGGER recurring_rules_set_updated_at BEFORE UPDATE ON recurring_rules
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ── Amallarni xizmat va qoidaga bogʻlash ────────────────────────────────────
ALTER TABLE transactions
  ADD COLUMN utility_service_id BIGINT,
  ADD COLUMN utility_period     DATE,      -- toʻlov qaysi oy uchun (oyning birinchi kuni)
  ADD COLUMN recurring_rule_id  BIGINT,
  ADD COLUMN recurring_due_on   DATE;      -- qoidaning qaysi muddati uchun toʻlangan

-- utility_period: "toʻlangan" degan savol toʻlov qilingan kunga emas, toʻlov qaysi oyning hisobi
-- uchun ekaniga qarab hal qilinadi. Aks holda 1-kungi hisob 30-kuni toʻlansa, ertasiga yana
-- "toʻlanmagan" boʻlib chiqardi, kechikib toʻlangan hisob esa keyingi oy eslatmasini oʻchirardi.
ALTER TABLE transactions
  ADD FOREIGN KEY (utility_service_id, household_id) REFERENCES utility_services (id, household_id),
  ADD FOREIGN KEY (recurring_rule_id, household_id)  REFERENCES recurring_rules (id, household_id),
  ADD CHECK (utility_service_id IS NULL OR type = 'expense'),
  ADD CHECK ((utility_service_id IS NULL) = (utility_period IS NULL)),
  ADD CHECK (utility_period IS NULL OR EXTRACT(DAY FROM utility_period) = 1),
  ADD CHECK (recurring_rule_id IS NULL OR type IN ('expense', 'income')),
  ADD CHECK ((recurring_rule_id IS NULL) = (recurring_due_on IS NULL));

CREATE INDEX transactions_utility_idx ON transactions (utility_service_id, utility_period DESC)
  WHERE utility_service_id IS NOT NULL;
-- Bitta muddat uchun bitta toʻlov: "Toʻladim" tugmasi ikki marta bosilsa ham bitta amal.
CREATE UNIQUE INDEX transactions_recurring_once_uq ON transactions (recurring_rule_id, recurring_due_on)
  WHERE recurring_rule_id IS NOT NULL;

GRANT INSERT (utility_service_id, utility_period, recurring_rule_id, recurring_due_on) ON transactions TO rozgor_app;
-- Qoida bogʻlanishi yozilgandan keyin oʻzgarmaydi: aks holda mavjud toʻlovni boshqa muddatga
-- "koʻchirib", bitta muddatga bitta toʻlov qoidasini aylanib oʻtish mumkin boʻlardi.
GRANT UPDATE (utility_service_id, utility_period) ON transactions TO rozgor_app;

-- ── RLS va ruxsatlar ────────────────────────────────────────────────────────
-- Obyekt, xizmat va qoidalarni boshqarish — owner/adult; koʻrsatkich yozish — amal yozuvchilar
-- (proxy ham: ota-onasining hisoblagichini farzand yozadi); oʻqish — ledgerni oʻqiydiganlar.
ALTER TABLE properties ENABLE ROW LEVEL SECURITY;
CREATE POLICY properties_select ON properties FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY properties_insert ON properties FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_manage_household_ids()));
CREATE POLICY properties_update ON properties FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_manage_household_ids()))
  WITH CHECK (household_id IN (SELECT app_manage_household_ids()));
GRANT SELECT ON properties TO rozgor_app;
GRANT INSERT (household_id, name, kind, note) ON properties TO rozgor_app;
GRANT UPDATE (name, kind, note, archived_at) ON properties TO rozgor_app;

ALTER TABLE utility_services ENABLE ROW LEVEL SECURITY;
CREATE POLICY utility_services_select ON utility_services FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY utility_services_insert ON utility_services FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_manage_household_ids()));
CREATE POLICY utility_services_update ON utility_services FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_manage_household_ids()))
  WITH CHECK (household_id IN (SELECT app_manage_household_ids()));
GRANT SELECT ON utility_services TO rozgor_app;
GRANT INSERT (household_id, property_id, kind, name, provider, account_number, unit, has_meter, prepaid,
              tariff, currency, category_id, billing_day, reading_day) ON utility_services TO rozgor_app;
GRANT UPDATE (property_id, kind, name, provider, account_number, unit, has_meter, prepaid, tariff,
              category_id, billing_day, reading_day, archived_at) ON utility_services TO rozgor_app;

ALTER TABLE meter_readings ENABLE ROW LEVEL SECURITY;
CREATE POLICY meter_readings_select ON meter_readings FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY meter_readings_insert ON meter_readings FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_ledger_write_household_ids())
              AND created_by IN (SELECT app_member_ids()));
CREATE POLICY meter_readings_update ON meter_readings FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_ledger_write_household_ids()))
  WITH CHECK (household_id IN (SELECT app_ledger_write_household_ids()));
CREATE POLICY meter_readings_delete ON meter_readings FOR DELETE TO rozgor_app
  USING (household_id IN (SELECT app_ledger_write_household_ids()));
GRANT SELECT, DELETE ON meter_readings TO rozgor_app;
GRANT INSERT (household_id, service_id, reading_on, value, is_reset, balance_minor, photo_file_id, note, created_by)
  ON meter_readings TO rozgor_app;
GRANT UPDATE (reading_on, value, is_reset, balance_minor, photo_file_id, note) ON meter_readings TO rozgor_app;

ALTER TABLE recurring_rules ENABLE ROW LEVEL SECURITY;
CREATE POLICY recurring_rules_select ON recurring_rules FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY recurring_rules_insert ON recurring_rules FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_manage_household_ids())
              AND created_by IN (SELECT app_member_ids()));
-- Qoidani tahrirlash — faqat owner/adult. Amal yozuvchilar (proxy ham) toʻlov yozganda yoki
-- oʻtkazib yuborganda muddatni surishi kerak, lekin qoidaning oʻzini oʻzgartira olmasligi kerak —
-- shuning uchun muddat tor funksiya orqali suriladi (faqat kutilgan muddatdan, bir marta).
CREATE POLICY recurring_rules_update ON recurring_rules FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_manage_household_ids()))
  WITH CHECK (household_id IN (SELECT app_manage_household_ids()));

-- Jadvaldagi keyingi sana (recur.Schedule.Next bilan bir xil; d jadvalda turibdi deb olinadi).
CREATE FUNCTION app_rule_next_due(p_frequency TEXT, p_weekday INT, p_day INT, p_month INT, d DATE) RETURNS DATE
LANGUAGE sql IMMUTABLE
AS $$
  SELECT CASE p_frequency
    WHEN 'weekly'  THEN d + 7
    WHEN 'monthly' THEN (date_trunc('month', d::timestamp) + interval '1 month')::date + (p_day - 1)
    WHEN 'yearly'  THEN make_date(EXTRACT(YEAR FROM d)::int + 1, EXTRACT(MONTH FROM d)::int, p_day)
  END
$$;

-- Muddat faqat bir qadam suriladi: oldinga (toʻlov, oʻtkazib yuborish) yoki orqaga (qoidaning
-- oxirgi toʻlovi oʻchirilganda). Aks holda proxy shu funksiya orqali qoidaning sanasini
-- istalgan kunga koʻchirib, uni amalda tahrirlay olardi.
CREATE FUNCTION app_move_rule_due(p_rule BIGINT, p_expected DATE, p_next DATE) RETURNS DATE
LANGUAGE sql SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  UPDATE recurring_rules SET next_due_on = p_next
  WHERE id = p_rule AND next_due_on = p_expected
    AND household_id IN (SELECT app_ledger_write_household_ids())
    AND (p_next = app_rule_next_due(frequency, weekday, day_of_month, month, p_expected)
         OR p_expected = app_rule_next_due(frequency, weekday, day_of_month, month, p_next))
  RETURNING next_due_on
$$;
GRANT SELECT ON recurring_rules TO rozgor_app;
GRANT INSERT (household_id, title, kind, amount_minor, currency, account_id, category_id, member_id,
              frequency, weekday, day_of_month, month, next_due_on, remind_days_before,
              utility_service_id, created_by) ON recurring_rules TO rozgor_app;
GRANT UPDATE (title, amount_minor, account_id, category_id, member_id, frequency, weekday,
              day_of_month, month, next_due_on, remind_days_before, utility_service_id,
              paused_at, archived_at) ON recurring_rules TO rozgor_app;

-- ── Xabarnomalar: ilova roli qoʻsha oladigan turlar kengaydi ────────────────
-- reading_photo — koʻrsatkich rasmini soʻrovchining oʻziga yuborish;
-- utility_anomaly — yangi koʻrsatkich sarf keskin oshganini koʻrsatganda.
DROP POLICY notifications_insert ON notifications;
CREATE POLICY notifications_insert ON notifications FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_household_ids())
              AND user_id IN (SELECT app_visible_user_ids())
              AND kind IN ('confirm_request', 'confirm_rejected', 'reading_photo', 'utility_anomaly'));