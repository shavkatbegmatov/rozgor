-- Roʻzgʻor 0001: identity va tenancy poydevori.
--
-- Qoidalar:
--   * Migratsiyalar faqat oldinga yuradi; har fayl bitta tranzaksiyada qoʻllanadi.
--   * Tenant maʼlumotiga tegadigan soʻrovlar `rozgor_app` roli ostida yuradi
--     (tranzaksiya ichida `SET LOCAL ROLE rozgor_app` + `app.user_id`), shuning
--     uchun RLS ulanish egasi jadval egasi boʻlsa ham ishlaydi.
--   * Auth jadvallariga (`sessions`, `login_requests`) `rozgor_app` umuman kira
--     olmaydi: ular bilan faqat tizim yoʻli (rol almashtirmagan tranzaksiya) ishlaydi.

-- ── Runtime roli ────────────────────────────────────────────────────────────
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'rozgor_app') THEN
    CREATE ROLE rozgor_app NOLOGIN;
  END IF;
END $$;

GRANT rozgor_app TO CURRENT_USER;
GRANT USAGE ON SCHEMA public TO rozgor_app;

-- ── Yordamchi funksiyalar ───────────────────────────────────────────────────
CREATE FUNCTION app_user_id() RETURNS BIGINT
LANGUAGE sql STABLE
AS $$ SELECT NULLIF(current_setting('app.user_id', true), '')::BIGINT $$;

CREATE FUNCTION set_updated_at() RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  NEW.updated_at := now();
  RETURN NEW;
END $$;

-- ── Foydalanuvchilar ────────────────────────────────────────────────────────
CREATE TABLE users (
  id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  telegram_id   BIGINT NOT NULL UNIQUE,
  first_name    TEXT   NOT NULL,
  last_name     TEXT,
  username      TEXT,
  photo_url     TEXT,
  locale        TEXT   NOT NULL DEFAULT 'uz' CHECK (locale IN ('uz', 'uz-Cyrl', 'ru')),
  timezone      TEXT   NOT NULL DEFAULT 'Asia/Tashkent',
  blocked_at    TIMESTAMPTZ,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_seen_at  TIMESTAMPTZ
);

-- Faqat profil haqiqatan oʻzgarganda: last_seen_at yangilanishi yoki har kirishdagi
-- bir xil qiymatli upsert updated_at'ni siljitmaydi.
CREATE TRIGGER users_set_updated_at BEFORE UPDATE ON users
  FOR EACH ROW
  WHEN ((OLD.first_name, OLD.last_name, OLD.username, OLD.photo_url, OLD.locale, OLD.timezone, OLD.blocked_at)
        IS DISTINCT FROM
        (NEW.first_name, NEW.last_name, NEW.username, NEW.photo_url, NEW.locale, NEW.timezone, NEW.blocked_at))
  EXECUTE FUNCTION set_updated_at();

-- ── Sessiyalar (opaque token; bazada faqat sha256) ──────────────────────────
CREATE TABLE sessions (
  id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  user_id       BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash    BYTEA  NOT NULL UNIQUE,
  kind          TEXT   NOT NULL CHECK (kind IN ('miniapp', 'browser', 'dev')),
  user_agent    TEXT,
  ip            INET,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  last_seen_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at    TIMESTAMPTZ NOT NULL,
  revoked_at    TIMESTAMPTZ
);

CREATE INDEX sessions_user_active_idx ON sessions (user_id) WHERE revoked_at IS NULL;
CREATE INDEX sessions_expires_idx ON sessions (expires_at);

-- ── Brauzerdan bot orqali kirish soʻrovlari ─────────────────────────────────
-- code       → t.me/<bot>?start=login_<code> ichida Telegram orqali oʻtadi
-- pollToken  → faqat soʻrovni boshlagan brauzerda qoladi
-- match_code → brauzer ekranida koʻrinadigan ikki xonali raqam; bot uni uchta
--              variant ichidan tanlatadi. Havolani birov yuborgan boʻlsa (fishing),
--              jabrlanuvchi brauzer ekranini koʻrmaydi va toʻgʻri raqamni bilmaydi.
--              Sir emas (past entropiya), shuning uchun ochiq saqlanadi.
CREATE TABLE login_requests (
  id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  code_hash   BYTEA NOT NULL UNIQUE,
  poll_hash   BYTEA NOT NULL UNIQUE,
  match_code  TEXT  NOT NULL CHECK (match_code ~ '^[0-9]{2}$'),
  status      TEXT  NOT NULL DEFAULT 'pending'
              CHECK (status IN ('pending', 'approved', 'rejected', 'consumed')),
  user_id     BIGINT REFERENCES users(id) ON DELETE CASCADE,
  user_agent  TEXT,
  ip          INET,
  created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at  TIMESTAMPTZ NOT NULL,
  decided_at  TIMESTAMPTZ,
  CHECK (status NOT IN ('approved', 'consumed') OR user_id IS NOT NULL)
);

CREATE INDEX login_requests_expires_idx ON login_requests (expires_at);

-- ── Xonadonlar ──────────────────────────────────────────────────────────────
CREATE TABLE households (
  id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name           TEXT NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 80),
  base_currency  TEXT NOT NULL DEFAULT 'UZS' CHECK (base_currency ~ '^[A-Z]{3}$'),
  timezone       TEXT NOT NULL DEFAULT 'Asia/Tashkent',
  created_by     BIGINT NOT NULL REFERENCES users(id),
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  archived_at    TIMESTAMPTZ
);

CREATE TRIGGER households_set_updated_at BEFORE UPDATE ON households
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ── Aʼzoliklar ──────────────────────────────────────────────────────────────
-- memberships.id — "aʼzo identifikatori": keyingi bosqichlarda hisob egasi,
-- qarz tomoni va h.k. shunga bogʻlanadi. user_id NULL = virtual aʼzo
-- (Telegram ishlatmaydigan oila aʼzosi, yozuvlarini vakil kiritadi).
CREATE TABLE memberships (
  id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id  BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  user_id       BIGINT REFERENCES users(id),
  role          TEXT NOT NULL CHECK (role IN ('owner', 'adult', 'child', 'viewer', 'proxy')),
  display_name  TEXT NOT NULL CHECK (char_length(btrim(display_name)) BETWEEN 1 AND 60),
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  left_at       TIMESTAMPTZ,
  -- Virtual aʼzo faqat oila aʼzosi boʻla oladi, boshqaruv roli emas.
  CHECK (user_id IS NOT NULL OR role IN ('adult', 'child'))
);

CREATE UNIQUE INDEX memberships_active_user_uq
  ON memberships (household_id, user_id)
  WHERE user_id IS NOT NULL AND left_at IS NULL;
CREATE INDEX memberships_user_active_idx ON memberships (user_id) WHERE left_at IS NULL;
CREATE INDEX memberships_household_idx ON memberships (household_id);

CREATE TRIGGER memberships_set_updated_at BEFORE UPDATE ON memberships
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Xonadon boshliqsiz qolmasin: oxirgi boshliq rolini tushira olmaydi va chiqib keta olmaydi.
-- DEFERRED: boshliqlikni bir tranzaksiyada boshqa aʼzoga oʻtkazish mumkin boʻlsin.
-- SECURITY DEFINER: chiqib ketgan aʼzo RLS ostida qolgan boshliqlarni koʻrmaydi.
CREATE FUNCTION memberships_keep_an_owner() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp
AS $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM memberships
    WHERE household_id = OLD.household_id AND role = 'owner' AND left_at IS NULL
  ) THEN
    RAISE EXCEPTION 'household % must keep at least one owner', OLD.household_id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'memberships_keep_an_owner';
  END IF;
  RETURN NULL;
END $$;

CREATE CONSTRAINT TRIGGER memberships_keep_an_owner
  AFTER UPDATE OF role, left_at ON memberships
  DEFERRABLE INITIALLY DEFERRED
  FOR EACH ROW
  WHEN (OLD.role = 'owner' AND OLD.left_at IS NULL
        AND (NEW.role <> 'owner' OR NEW.left_at IS NOT NULL))
  EXECUTE FUNCTION memberships_keep_an_owner();

-- ── RLS uchun koʻrinish funksiyalari ────────────────────────────────────────
-- SECURITY DEFINER: memberships'ning oʻz siyosatiga qayta kirib, cheksiz
-- rekursiya boʻlmasligi uchun jadval egasi nomidan oʻqiydi.
CREATE FUNCTION app_household_ids() RETURNS SETOF BIGINT
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  SELECT household_id FROM memberships
  WHERE user_id = app_user_id() AND left_at IS NULL
$$;

CREATE FUNCTION app_owned_household_ids() RETURNS SETOF BIGINT
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  SELECT household_id FROM memberships
  WHERE user_id = app_user_id() AND left_at IS NULL AND role = 'owner'
$$;

CREATE FUNCTION app_visible_user_ids() RETURNS SETOF BIGINT
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  SELECT app_user_id()
  UNION
  SELECT m.user_id FROM memberships m
  WHERE m.user_id IS NOT NULL
    AND m.left_at IS NULL
    AND m.household_id IN (
      SELECT household_id FROM memberships
      WHERE user_id = app_user_id() AND left_at IS NULL
    )
$$;

-- ── RLS siyosatlari va ruxsatlar ────────────────────────────────────────────
-- users: oʻzini va oʻz xonadonlaridagi aʼzolarni koʻradi; faqat oʻz sozlamasini oʻzgartiradi.
ALTER TABLE users ENABLE ROW LEVEL SECURITY;

CREATE POLICY users_select ON users FOR SELECT TO rozgor_app
  USING (id IN (SELECT app_visible_user_ids()));
CREATE POLICY users_update_self ON users FOR UPDATE TO rozgor_app
  USING (id = app_user_id())
  WITH CHECK (id = app_user_id());

GRANT SELECT ON users TO rozgor_app;
GRANT UPDATE (locale, timezone) ON users TO rozgor_app;

-- households: aʼzo koʻradi, boshliq oʻzgartiradi. Yaratish faqat tizim yoʻlida.
ALTER TABLE households ENABLE ROW LEVEL SECURITY;

CREATE POLICY households_select ON households FOR SELECT TO rozgor_app
  USING (id IN (SELECT app_household_ids()));
CREATE POLICY households_owner_update ON households FOR UPDATE TO rozgor_app
  USING (id IN (SELECT app_owned_household_ids()))
  WITH CHECK (id IN (SELECT app_owned_household_ids()));

GRANT SELECT ON households TO rozgor_app;
GRANT UPDATE (name, base_currency, timezone, archived_at) ON households TO rozgor_app;

-- memberships: aʼzolar bir-birini koʻradi; boshliq virtual aʼzo qoʻshadi va
-- aʼzolarni tahrirlaydi. Haqiqiy foydalanuvchi faqat taklif orqali (tizim yoʻli) qoʻshiladi.
ALTER TABLE memberships ENABLE ROW LEVEL SECURITY;

CREATE POLICY memberships_select ON memberships FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_household_ids()));
CREATE POLICY memberships_owner_insert_virtual ON memberships FOR INSERT TO rozgor_app
  WITH CHECK (user_id IS NULL AND household_id IN (SELECT app_owned_household_ids()));
-- Boshliq faqat amaldagi aʼzolarni tahrirlaydi:
--   * chiqib ketgan aʼzoning qatoriga tegib boʻlmaydi — aks holda left_at = NULL qilib,
--     odamni roziligisiz qayta qoʻshish mumkin boʻlardi (qayta qoʻshilish faqat taklif orqali);
--   * boshqa boshliqning qatorini oʻzgartirib boʻlmaydi; boshliq faqat oʻz rolini tushira oladi
--     yoki oʻzi chiqib keta oladi (oxirgi boshliq boʻlmasa — yuqoridagi trigger).
CREATE POLICY memberships_owner_update ON memberships FOR UPDATE TO rozgor_app
  USING (
    left_at IS NULL
    AND household_id IN (SELECT app_owned_household_ids())
    AND (role <> 'owner' OR user_id = app_user_id())
  )
  WITH CHECK (household_id IN (SELECT app_owned_household_ids()));

GRANT SELECT ON memberships TO rozgor_app;
GRANT INSERT (household_id, user_id, role, display_name) ON memberships TO rozgor_app;
GRANT UPDATE (role, display_name, left_at) ON memberships TO rozgor_app;
