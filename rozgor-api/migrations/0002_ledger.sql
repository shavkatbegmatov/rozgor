-- Roʻzgʻor 0002: hisoblar, toifalar, amallar (ikki yoqlama yozuv), takliflar, audit.
--
-- Model:
--   * `transactions` — amalning "sarlavhasi": turi, summasi, hisobi, toifasi. Tarix va
--     filtrlar shundan oʻqiladi.
--   * `postings` — shu amalning ikki yoqlama yozuvlari. Balans va toifa yigʻindilari
--     FAQAT shundan hisoblanadi. Har amalning yozuvlari valyuta kesimida nolga teng.
--   * Sarlavha va yozuvlar bir-biriga mosligini baza commit paytida tekshiradi
--     (`ledger_check_transaction`), yaʼni tarixda koʻringan summa bilan balans hech
--     qachon ajralib ketmaydi — ilova kodida xato boʻlsa ham.
--
-- Yozuv ishoralari (amount_minor):
--   expense     hisob −S,           toifa +S
--   income      hisob +S,           toifa −S
--   transfer    hisob −S,           qabul qiluvchi hisob +T   (valyuta har xil boʻlsa:
--               trading +S [S valyutasida], trading −T [T valyutasida])
--   opening /   hisob +S (S ishorali),  equity −S
--   adjustment
--
-- Rollar (1-bosqich): owner/adult — hammasi; proxy — amallarni yozadi, hisob va
-- toifalarni boshqarmaydi; viewer — faqat oʻqiydi; child — ledgerga kira olmaydi
-- (bolalar rejimi keyingi bosqichda alohida siyosat bilan keladi).

-- ── Rollar boʻyicha koʻrinish funksiyalari ──────────────────────────────────
CREATE FUNCTION app_member_ids() RETURNS SETOF BIGINT
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  SELECT id FROM memberships
  WHERE user_id = app_user_id() AND left_at IS NULL
$$;

CREATE FUNCTION app_ledger_read_household_ids() RETURNS SETOF BIGINT
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  SELECT household_id FROM memberships
  WHERE user_id = app_user_id() AND left_at IS NULL
    AND role IN ('owner', 'adult', 'proxy', 'viewer')
$$;

CREATE FUNCTION app_ledger_write_household_ids() RETURNS SETOF BIGINT
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  SELECT household_id FROM memberships
  WHERE user_id = app_user_id() AND left_at IS NULL
    AND role IN ('owner', 'adult', 'proxy')
$$;

CREATE FUNCTION app_manage_household_ids() RETURNS SETOF BIGINT
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  SELECT household_id FROM memberships
  WHERE user_id = app_user_id() AND left_at IS NULL
    AND role IN ('owner', 'adult')
$$;

-- ── Mavjud jadvallarga qoʻshimchalar ────────────────────────────────────────
-- Kompozit tashqi kalitlar uchun: (aʼzo, xonadon) juftligi bazada kafolatlanadi.
ALTER TABLE memberships ADD CONSTRAINT memberships_id_household_uq UNIQUE (id, household_id);

-- Bot qaysi xonadonga yozishini biladi (bir nechta xonadoni bor foydalanuvchi uchun).
ALTER TABLE users ADD COLUMN default_household_id BIGINT REFERENCES households(id) ON DELETE SET NULL;
GRANT UPDATE (default_household_id) ON users TO rozgor_app;

-- Oddiy aʼzo oʻzi chiqib keta olishi uchun. RLS UPDATE siyosati faqat boshliqqa ruxsat
-- beradi (aks holda aʼzo oʻz rolini oʻzgartira olardi), shuning uchun tor funksiya.
-- Oxirgi boshliq chiqa olmaydi: `memberships_keep_an_owner` triggeri commit'da toʻxtatadi.
CREATE FUNCTION app_leave_household(p_household BIGINT) RETURNS BIGINT
LANGUAGE sql SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  UPDATE memberships SET left_at = now()
  WHERE household_id = p_household AND user_id = app_user_id() AND left_at IS NULL
  RETURNING id
$$;

-- ── Hisoblar (hamyonlar) ────────────────────────────────────────────────────
CREATE TABLE accounts (
  id               BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id     BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  name             TEXT NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 60),
  type             TEXT NOT NULL CHECK (type IN ('cash', 'card', 'deposit', 'ewallet', 'other')),
  currency         TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  owner_member_id  BIGINT,                -- NULL = umumiy (xonadonniki)
  card_last4       TEXT CHECK (card_last4 ~ '^[0-9]{4}$'),
  sort_order       INT NOT NULL DEFAULT 0,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  archived_at      TIMESTAMPTZ,
  UNIQUE (id, household_id),
  -- Yozuvlar (id, currency) ga bogʻlanadi: yozuv valyutasi hisobnikidan farq qila olmaydi
  -- va yozuvi bor hisobning valyutasini oʻzgartirib boʻlmaydi.
  UNIQUE (id, currency),
  FOREIGN KEY (owner_member_id, household_id) REFERENCES memberships (id, household_id),
  CHECK (card_last4 IS NULL OR type = 'card')
);

CREATE INDEX accounts_household_idx ON accounts (household_id);

CREATE TRIGGER accounts_set_updated_at BEFORE UPDATE ON accounts
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ── Toifalar ────────────────────────────────────────────────────────────────
-- icon — bizning kalitimiz (basket, bus, ...), ikonka kutubxonasi nomi emas: web oʻzi moslaydi.
-- system_key — standart toifalarning barqaror kaliti (bot kalit soʻzlari shunga bogʻlanadi).
CREATE TABLE categories (
  id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id  BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  kind          TEXT NOT NULL CHECK (kind IN ('expense', 'income')),
  parent_id     BIGINT,
  name          TEXT NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 60),
  icon          TEXT NOT NULL DEFAULT 'tag' CHECK (icon ~ '^[a-z0-9-]{1,40}$'),
  system_key    TEXT CHECK (system_key ~ '^[a-z_]{1,40}$'),
  sort_order    INT NOT NULL DEFAULT 0,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  archived_at   TIMESTAMPTZ,
  UNIQUE (id, household_id),
  FOREIGN KEY (parent_id, household_id) REFERENCES categories (id, household_id),
  CHECK (parent_id IS NULL OR parent_id <> id)
);

CREATE INDEX categories_household_idx ON categories (household_id);
CREATE UNIQUE INDEX categories_system_key_uq ON categories (household_id, system_key)
  WHERE system_key IS NOT NULL;

CREATE TRIGGER categories_set_updated_at BEFORE UPDATE ON categories
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ── Amallar ─────────────────────────────────────────────────────────────────
CREATE TABLE transactions (
  id               BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id     BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  type             TEXT NOT NULL CHECK (type IN ('expense', 'income', 'transfer', 'opening', 'adjustment')),
  occurred_at      TIMESTAMPTZ NOT NULL,
  amount_minor     BIGINT NOT NULL,       -- opening/adjustment'da ishorali, qolganlarida musbat
  currency         TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  account_id       BIGINT NOT NULL,       -- transfer'da: qayerdan
  to_account_id    BIGINT,                -- faqat transfer: qayerga
  to_amount_minor  BIGINT,                -- faqat transfer: qancha tushdi (valyuta bir xil boʻlsa = amount_minor)
  to_currency      TEXT,
  category_id      BIGINT,
  member_id        BIGINT NOT NULL,       -- amal kimga tegishli (kim sarfladi, kim oldi)
  note             TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 500),
  source           TEXT NOT NULL DEFAULT 'app' CHECK (source IN ('app', 'bot', 'system')),
  client_id        UUID,                  -- mijoz bergan kalit: takroriy yuborishdan himoya
  created_by       BIGINT NOT NULL,       -- kim kiritdi (aʼzolik)
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (id, household_id),
  FOREIGN KEY (account_id, household_id)    REFERENCES accounts (id, household_id),
  FOREIGN KEY (account_id, currency)        REFERENCES accounts (id, currency),
  FOREIGN KEY (to_account_id, household_id) REFERENCES accounts (id, household_id),
  FOREIGN KEY (to_account_id, to_currency)  REFERENCES accounts (id, currency),
  FOREIGN KEY (category_id, household_id)   REFERENCES categories (id, household_id),
  FOREIGN KEY (member_id, household_id)     REFERENCES memberships (id, household_id),
  FOREIGN KEY (created_by, household_id)    REFERENCES memberships (id, household_id),
  CHECK (CASE type
    WHEN 'expense'  THEN amount_minor > 0 AND category_id IS NOT NULL AND to_account_id IS NULL
    WHEN 'income'   THEN amount_minor > 0 AND category_id IS NOT NULL AND to_account_id IS NULL
    WHEN 'transfer' THEN amount_minor > 0 AND category_id IS NULL
                         AND to_account_id IS NOT NULL AND to_account_id <> account_id
    ELSE amount_minor <> 0 AND category_id IS NULL AND to_account_id IS NULL
  END),
  CHECK ((to_account_id IS NULL) = (to_amount_minor IS NULL)
     AND (to_account_id IS NULL) = (to_currency IS NULL)),
  CHECK (to_amount_minor IS NULL OR to_amount_minor > 0),
  CHECK (to_currency IS NULL OR to_currency <> currency OR to_amount_minor = amount_minor)
);

CREATE INDEX transactions_history_idx ON transactions (household_id, occurred_at DESC, id DESC);
CREATE INDEX transactions_account_idx ON transactions (account_id, occurred_at DESC);
CREATE INDEX transactions_to_account_idx ON transactions (to_account_id) WHERE to_account_id IS NOT NULL;
-- Kalit muallif doirasida noyob: bir aʼzo boshqasining kalitini oldindan "egallab", uning
-- yozuvini yutib yubora olmaydi (bot kaliti chat va xabar raqamidan hosil boʻladi, taxmin qilsa boʻladi).
CREATE UNIQUE INDEX transactions_client_id_uq ON transactions (household_id, created_by, client_id)
  WHERE client_id IS NOT NULL;

CREATE TRIGGER transactions_set_updated_at BEFORE UPDATE ON transactions
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ── Yozuvlar ────────────────────────────────────────────────────────────────
CREATE TABLE postings (
  id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id    BIGINT NOT NULL,
  transaction_id  BIGINT NOT NULL,
  leg             TEXT NOT NULL CHECK (leg IN ('account', 'category', 'equity', 'trading')),
  account_id      BIGINT,
  category_id     BIGINT,
  amount_minor    BIGINT NOT NULL CHECK (amount_minor <> 0),
  currency        TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  FOREIGN KEY (transaction_id, household_id) REFERENCES transactions (id, household_id) ON DELETE CASCADE,
  FOREIGN KEY (account_id, household_id)     REFERENCES accounts (id, household_id),
  FOREIGN KEY (account_id, currency)         REFERENCES accounts (id, currency),
  FOREIGN KEY (category_id, household_id)    REFERENCES categories (id, household_id),
  CHECK (CASE leg
    WHEN 'account'  THEN account_id IS NOT NULL AND category_id IS NULL
    WHEN 'category' THEN category_id IS NOT NULL AND account_id IS NULL
    ELSE account_id IS NULL AND category_id IS NULL
  END)
);

CREATE INDEX postings_transaction_idx ON postings (transaction_id);
CREATE INDEX postings_account_idx ON postings (account_id) INCLUDE (amount_minor)
  WHERE account_id IS NOT NULL;
CREATE INDEX postings_category_idx ON postings (household_id, category_id)
  WHERE category_id IS NOT NULL;

-- ── Ledger invariantlari (commit paytida tekshiriladi) ──────────────────────
CREATE FUNCTION ledger_check_transaction(p_tx BIGINT) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp
AS $$
DECLARE
  t           transactions%ROWTYPE;
  bad         TEXT;
  got         BIGINT;
  n_all       INT;
  n_account   INT;
  n_category  INT;
  n_equity    INT;
  n_trading   INT;
  shape_ok    BOOLEAN;
BEGIN
  -- 1) Har valyutada yozuvlar yigʻindisi nol.
  SELECT currency INTO bad FROM postings
  WHERE transaction_id = p_tx
  GROUP BY currency HAVING SUM(amount_minor) <> 0
  LIMIT 1;
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'postings of transaction % do not balance in %', p_tx, bad
      USING ERRCODE = 'check_violation', CONSTRAINT = 'ledger_postings_balance';
  END IF;

  SELECT * INTO t FROM transactions WHERE id = p_tx;
  IF NOT FOUND THEN
    RETURN;  -- amal shu tranzaksiyada oʻchirilgan; yozuvlari cascade bilan ketgan
  END IF;

  -- 2) Asosiy hisobdagi yozuv sarlavhadagi summaga teng.
  SELECT COALESCE(SUM(amount_minor), 0) INTO got FROM postings
  WHERE transaction_id = p_tx AND leg = 'account' AND account_id = t.account_id;
  -- (CASE qavs ichida: PL/pgSQL IF ning THEN soʻzini CASE ichidagisi bilan adashtirmasin.)
  IF got <> (CASE WHEN t.type IN ('expense', 'transfer') THEN -t.amount_minor ELSE t.amount_minor END) THEN
    RAISE EXCEPTION 'transaction % header does not match its account posting', p_tx
      USING ERRCODE = 'check_violation', CONSTRAINT = 'ledger_header_matches_postings';
  END IF;

  -- 3) Oʻtkazmada qabul qiluvchi hisobga sarlavhadagi summa tushgan.
  IF t.type = 'transfer' THEN
    SELECT COALESCE(SUM(amount_minor), 0) INTO got FROM postings
    WHERE transaction_id = p_tx AND leg = 'account' AND account_id = t.to_account_id;
    IF got <> t.to_amount_minor THEN
      RAISE EXCEPTION 'transaction % header does not match its destination posting', p_tx
        USING ERRCODE = 'check_violation', CONSTRAINT = 'ledger_header_matches_postings';
    END IF;
  END IF;

  -- 4) Toifali amalda toifa yozuvi sarlavhadagi toifaga tushgan.
  IF t.type IN ('expense', 'income') THEN
    SELECT COALESCE(SUM(amount_minor), 0) INTO got FROM postings
    WHERE transaction_id = p_tx AND leg = 'category' AND category_id = t.category_id;
    IF got <> (CASE WHEN t.type = 'expense' THEN t.amount_minor ELSE -t.amount_minor END) THEN
      RAISE EXCEPTION 'transaction % header does not match its category posting', p_tx
        USING ERRCODE = 'check_violation', CONSTRAINT = 'ledger_header_matches_postings';
    END IF;
  END IF;

  -- 5) Ortiqcha yozuv yoʻq: har tur uchun yozuvlar tarkibi aniq. Busiz amalga muvozanatli
  --    qoʻshimcha juftlik (masalan boshqa hisob +X, equity −X) yashirincha qoʻshilib, tarixda
  --    koʻrinmaydigan balans oʻzgarishi paydo boʻlishi mumkin edi. Yuqoridagi 2–4 tekshiruvlar
  --    bilan birga bu yozuvlar aynan sarlavhadagi hisob va toifaga tushganini kafolatlaydi.
  SELECT count(*),
         count(*) FILTER (WHERE leg = 'account'),
         count(*) FILTER (WHERE leg = 'category'),
         count(*) FILTER (WHERE leg = 'equity'),
         count(*) FILTER (WHERE leg = 'trading')
    INTO n_all, n_account, n_category, n_equity, n_trading
  FROM postings WHERE transaction_id = p_tx;

  shape_ok := CASE
    WHEN t.type IN ('expense', 'income')
      THEN n_all = 2 AND n_account = 1 AND n_category = 1
    WHEN t.type = 'transfer' AND t.to_currency = t.currency
      THEN n_all = 2 AND n_account = 2
    WHEN t.type = 'transfer'
      THEN n_all = 4 AND n_account = 2 AND n_trading = 2
    ELSE n_all = 2 AND n_account = 1 AND n_equity = 1
  END;
  IF NOT shape_ok THEN
    RAISE EXCEPTION 'transaction % (%) has an unexpected set of postings', p_tx, t.type
      USING ERRCODE = 'check_violation', CONSTRAINT = 'ledger_posting_shape';
  END IF;
END $$;

CREATE FUNCTION postings_check_ledger() RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  IF TG_OP <> 'INSERT' THEN
    PERFORM ledger_check_transaction(OLD.transaction_id);
  END IF;
  IF TG_OP <> 'DELETE' THEN
    PERFORM ledger_check_transaction(NEW.transaction_id);
  END IF;
  RETURN NULL;
END $$;

CREATE FUNCTION transactions_check_ledger() RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  PERFORM ledger_check_transaction(NEW.id);
  RETURN NULL;
END $$;

CREATE CONSTRAINT TRIGGER postings_check_ledger
  AFTER INSERT OR UPDATE OR DELETE ON postings
  DEFERRABLE INITIALLY DEFERRED
  FOR EACH ROW EXECUTE FUNCTION postings_check_ledger();

CREATE CONSTRAINT TRIGGER transactions_check_ledger
  AFTER INSERT OR UPDATE ON transactions
  DEFERRABLE INITIALLY DEFERRED
  FOR EACH ROW EXECUTE FUNCTION transactions_check_ledger();

-- ── Audit jurnali (faqat qoʻshiladi) ────────────────────────────────────────
CREATE TABLE audit_log (
  id               BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id     BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  actor_member_id  BIGINT,               -- NULL = tizim
  action           TEXT NOT NULL CHECK (action ~ '^[a-z_]+\.[a-z_]+$'),  -- masalan transaction.delete
  entity_id        BIGINT,
  before           JSONB,
  after            JSONB,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  -- Muallif shu xonadonning aʼzosi boʻlishi shart (boshqa xonadondagi aʼzoligiga yozib boʻlmaydi).
  FOREIGN KEY (actor_member_id, household_id) REFERENCES memberships (id, household_id)
);

CREATE INDEX audit_log_household_idx ON audit_log (household_id, created_at DESC);

-- ── Takliflar ───────────────────────────────────────────────────────────────
-- Token faqat yaratilganda bir marta koʻrsatiladi; bazada sha256.
-- member_id berilsa, taklif shu virtual aʼzoning oʻrnini egallash uchun.
CREATE TABLE household_invites (
  id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id  BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  token_hash    BYTEA NOT NULL UNIQUE,
  role          TEXT NOT NULL CHECK (role IN ('adult', 'viewer', 'proxy')),
  member_id     BIGINT,
  created_by    BIGINT NOT NULL,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at    TIMESTAMPTZ NOT NULL,
  max_uses      INT NOT NULL DEFAULT 1 CHECK (max_uses BETWEEN 1 AND 20),
  used_count    INT NOT NULL DEFAULT 0 CHECK (used_count >= 0),
  revoked_at    TIMESTAMPTZ,
  FOREIGN KEY (member_id, household_id)  REFERENCES memberships (id, household_id),
  FOREIGN KEY (created_by, household_id) REFERENCES memberships (id, household_id),
  CHECK (used_count <= max_uses),
  CHECK (member_id IS NULL OR max_uses = 1)
);

CREATE INDEX household_invites_household_idx ON household_invites (household_id);

-- ── Bot oʻrgangan iboralar ──────────────────────────────────────────────────
-- Foydalanuvchi botda toifani tuzatsa, ibora shu xonadon uchun eslab qolinadi.
CREATE TABLE entry_aliases (
  household_id  BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  phrase        TEXT NOT NULL CHECK (char_length(phrase) BETWEEN 1 AND 60),  -- normallashtirilgan
  category_id   BIGINT NOT NULL,
  hits          INT NOT NULL DEFAULT 1,
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (household_id, phrase),
  FOREIGN KEY (category_id, household_id) REFERENCES categories (id, household_id) ON DELETE CASCADE
);

-- ── RLS siyosatlari va ruxsatlar ────────────────────────────────────────────
ALTER TABLE accounts ENABLE ROW LEVEL SECURITY;
CREATE POLICY accounts_select ON accounts FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY accounts_insert ON accounts FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_manage_household_ids()));
CREATE POLICY accounts_update ON accounts FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_manage_household_ids()))
  WITH CHECK (household_id IN (SELECT app_manage_household_ids()));
GRANT SELECT ON accounts TO rozgor_app;
GRANT INSERT (household_id, name, type, currency, owner_member_id, card_last4, sort_order) ON accounts TO rozgor_app;
GRANT UPDATE (name, owner_member_id, card_last4, sort_order, archived_at) ON accounts TO rozgor_app;

ALTER TABLE categories ENABLE ROW LEVEL SECURITY;
CREATE POLICY categories_select ON categories FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY categories_insert ON categories FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_manage_household_ids()));
CREATE POLICY categories_update ON categories FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_manage_household_ids()))
  WITH CHECK (household_id IN (SELECT app_manage_household_ids()));
GRANT SELECT ON categories TO rozgor_app;
GRANT INSERT (household_id, kind, parent_id, name, icon, sort_order) ON categories TO rozgor_app;
GRANT UPDATE (parent_id, name, icon, sort_order, archived_at) ON categories TO rozgor_app;

-- Amalni yozuvchi oʻz aʼzoligi nomidan yozadi (created_by soxtalashtirilmaydi).
-- Boshlangʻich qoldiq va balansni toʻgʻrilash — hisobni boshqarish amali: ularni faqat
-- owner/adult yozadi, tahrirlaydi va oʻchiradi (proxy oddiy amallar bilan cheklanadi).
ALTER TABLE transactions ENABLE ROW LEVEL SECURITY;
CREATE POLICY transactions_select ON transactions FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY transactions_insert ON transactions FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_ledger_write_household_ids())
              AND created_by IN (SELECT app_member_ids())
              AND (type NOT IN ('opening', 'adjustment')
                   OR household_id IN (SELECT app_manage_household_ids())));
CREATE POLICY transactions_update ON transactions FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_ledger_write_household_ids())
         AND (type NOT IN ('opening', 'adjustment')
              OR household_id IN (SELECT app_manage_household_ids())))
  WITH CHECK (household_id IN (SELECT app_ledger_write_household_ids()));
CREATE POLICY transactions_delete ON transactions FOR DELETE TO rozgor_app
  USING (household_id IN (SELECT app_ledger_write_household_ids())
         AND (type NOT IN ('opening', 'adjustment')
              OR household_id IN (SELECT app_manage_household_ids())));
GRANT SELECT, DELETE ON transactions TO rozgor_app;
GRANT INSERT (household_id, type, occurred_at, amount_minor, currency, account_id, to_account_id,
              to_amount_minor, to_currency, category_id, member_id, note, source, client_id, created_by)
  ON transactions TO rozgor_app;
GRANT UPDATE (occurred_at, amount_minor, currency, account_id, to_account_id, to_amount_minor,
              to_currency, category_id, member_id, note)
  ON transactions TO rozgor_app;

-- Yozuvlar tahrirlanmaydi: amal oʻzgarsa, eskilari oʻchirilib yangisi yoziladi.
ALTER TABLE postings ENABLE ROW LEVEL SECURITY;
CREATE POLICY postings_select ON postings FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY postings_insert ON postings FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_ledger_write_household_ids()));
CREATE POLICY postings_delete ON postings FOR DELETE TO rozgor_app
  USING (household_id IN (SELECT app_ledger_write_household_ids()));
GRANT SELECT, DELETE ON postings TO rozgor_app;
GRANT INSERT (household_id, transaction_id, leg, account_id, category_id, amount_minor, currency)
  ON postings TO rozgor_app;

-- Audit: aʼzo oʻz nomidan qoʻshadi; oʻzgartirish va oʻchirish yoʻq.
ALTER TABLE audit_log ENABLE ROW LEVEL SECURITY;
CREATE POLICY audit_log_select ON audit_log FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_manage_household_ids()));
CREATE POLICY audit_log_insert ON audit_log FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_household_ids())
              AND actor_member_id IN (SELECT app_member_ids()));
GRANT SELECT ON audit_log TO rozgor_app;
GRANT INSERT (household_id, actor_member_id, action, entity_id, before, after) ON audit_log TO rozgor_app;

-- Takliflar: faqat boshliq. token_hash oʻqishga berilmaydi.
ALTER TABLE household_invites ENABLE ROW LEVEL SECURITY;
CREATE POLICY household_invites_select ON household_invites FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_owned_household_ids()));
CREATE POLICY household_invites_insert ON household_invites FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_owned_household_ids())
              AND created_by IN (SELECT app_member_ids()));
CREATE POLICY household_invites_update ON household_invites FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_owned_household_ids()))
  WITH CHECK (household_id IN (SELECT app_owned_household_ids()));
GRANT SELECT (id, household_id, role, member_id, created_by, created_at, expires_at, max_uses, used_count, revoked_at)
  ON household_invites TO rozgor_app;
GRANT INSERT (household_id, token_hash, role, member_id, created_by, expires_at, max_uses)
  ON household_invites TO rozgor_app;
GRANT UPDATE (revoked_at) ON household_invites TO rozgor_app;

ALTER TABLE entry_aliases ENABLE ROW LEVEL SECURITY;
CREATE POLICY entry_aliases_select ON entry_aliases FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY entry_aliases_insert ON entry_aliases FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_ledger_write_household_ids()));
CREATE POLICY entry_aliases_update ON entry_aliases FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_ledger_write_household_ids()))
  WITH CHECK (household_id IN (SELECT app_ledger_write_household_ids()));
CREATE POLICY entry_aliases_delete ON entry_aliases FOR DELETE TO rozgor_app
  USING (household_id IN (SELECT app_ledger_write_household_ids()));
GRANT SELECT, INSERT, UPDATE, DELETE ON entry_aliases TO rozgor_app;

-- ── Standart maʼlumotlar ────────────────────────────────────────────────────
-- Har haqiqiy yoki virtual aʼzoga shaxsiy naqd hamyon (hali hisobi boʻlmasa).
-- SECURITY DEFINER emas: chaqiruvchining huquqi va RLS bilan ishlaydi.
CREATE FUNCTION seed_member_defaults(p_household BIGINT, p_member BIGINT) RETURNS void
LANGUAGE sql
AS $$
  INSERT INTO accounts (household_id, name, type, currency, owner_member_id)
  SELECT h.id, 'Naqd pul', 'cash', h.base_currency, p_member
  FROM households h
  WHERE h.id = p_household
    AND NOT EXISTS (
      SELECT 1 FROM accounts a
      WHERE a.household_id = p_household AND a.owner_member_id = p_member
    )
$$;

-- Yangi xonadon uchun standart toifalar va yaratuvchining naqd hamyoni.
-- Faqat tizim yoʻlidan chaqiriladi (system_key ustuni ilova roliga berilmagan).
CREATE FUNCTION seed_household_defaults(p_household BIGINT, p_member BIGINT) RETURNS void
LANGUAGE plpgsql
AS $$
BEGIN
  INSERT INTO categories (household_id, kind, name, icon, system_key, sort_order)
  SELECT p_household, v.kind, v.name, v.icon, v.system_key, v.sort_order
  FROM (VALUES
    ('expense', 'Oziq-ovqat',               'basket',     'food',          10),
    ('expense', 'Kafe va restoran',         'restaurant', 'cafe',          20),
    ('expense', 'Transport',                'bus',        'transport',     30),
    ('expense', 'Avtomobil',                'car',        'car',           40),
    ('expense', 'Kommunal toʻlovlar',       'bolt',       'utilities',     50),
    ('expense', 'Aloqa va internet',        'wifi',       'telecom',       60),
    ('expense', 'Uy-roʻzgʻor',              'home',       'household',     70),
    ('expense', 'Kiyim-kechak',             'shirt',      'clothes',       80),
    ('expense', 'Sogʻliq va dori',          'health',     'health',        90),
    ('expense', 'Bolalar',                  'baby',       'kids',         100),
    ('expense', 'Taʼlim',                   'education',  'education',    110),
    ('expense', 'Toʻy va maʼrakalar',       'party',      'celebration',  120),
    ('expense', 'Sovgʻalar',                'gift',       'gifts',        130),
    ('expense', 'Ehson va sadaqa',          'charity',    'charity',      140),
    ('expense', 'Koʻngilochar',             'fun',        'leisure',      150),
    ('expense', 'Shaxsiy parvarish',        'beauty',     'beauty',       160),
    ('expense', 'Kredit va nasiya toʻlovi', 'credit',     'loan_payment', 170),
    ('expense', 'Komissiya va xizmat haqi', 'bank',       'fees',         180),
    ('expense', 'Boshqa xarajatlar',        'more',       'other_expense', 990),
    ('income',  'Maosh',                    'salary',     'salary',        10),
    ('income',  'Biznes daromadi',          'business',   'business',      20),
    ('income',  'Pensiya va nafaqa',        'pension',    'pension',       30),
    ('income',  'Sovgʻa va yordam',         'gift',       'support',       40),
    ('income',  'Boshqa daromad',           'more',       'other_income', 990)
  ) AS v(kind, name, icon, system_key, sort_order)
  ON CONFLICT (household_id, system_key) WHERE system_key IS NOT NULL DO NOTHING;

  PERFORM seed_member_defaults(p_household, p_member);
END $$;

REVOKE ALL ON FUNCTION seed_household_defaults(BIGINT, BIGINT) FROM PUBLIC;

-- Mavjud xonadonlarga ham standartlarni qoʻshamiz (har biriga birinchi faol boshliq nomidan).
SELECT seed_household_defaults(h.id, m.id)
FROM households h
JOIN LATERAL (
  SELECT id FROM memberships
  WHERE household_id = h.id AND role = 'owner' AND left_at IS NULL
  ORDER BY id LIMIT 1
) m ON true;
