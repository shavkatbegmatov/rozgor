-- Roʻzgʻor 0003: qarzlar, kontragentlar, tasdiqlash, eslatmalar.
--
-- Qarz modeli:
--   * `debts` — bitta qarz munosabati. Ikki xil:
--       external — xonadon va tashqi kontragent (odam, doʻkon, bank) orasida.
--                  direction = 'lent' (biz berganmiz, ular qarzdor) yoki 'borrowed' (biz qarzdormiz).
--       internal — xonadonning ikki aʼzosi orasida. Juftlik va valyuta uchun bitta qator
--                  (member_a_id < member_b_id); qoldiq > 0 boʻlsa B aʼzo A ga qarzdor.
--   * Qarz qoldigʻi = shu qarzga bogʻlangan amallarning `debt_delta_minor` yigʻindisi.
--     Bitta raqam — ikki tomon ham aynan shuni koʻradi.
--       external: delta > 0 — qarz oshdi (yana berildi / yana olindi / nasiyaga xarid),
--                 delta < 0 — kamaydi (qaytarildi / kechildi).
--       internal: delta > 0 — B ning A oldidagi qarzi oshdi; delta < 0 — kamaydi.
--   * Tashqi qarz pulga taʼsir qiladi, shuning uchun uning yozuvi ham bor (leg = 'debt'):
--       debt_out     hisob −S, qarz +S   (qarz berdik yoki oʻz qarzimizni qaytardik)
--       debt_in      hisob +S, qarz −S   (qarz oldik yoki bizga qaytarishdi)
--       debt_charge  toifa ±S, qarz ∓S   (hisobsiz: nasiyaga xarid, qarzdan kechish)
--       debt_opening qarz ±S, equity ∓S  (hisobsiz va toifasiz: ilovadan oldingi eski qarz —
--                                         pul harakatisiz boshlangʻich qoldiq; delta = +S)
--     'lent' qarzda qarz yozuvi = delta, 'borrowed' qarzda = −delta (majburiyat manfiy).
--   * Ichki qarz xonadonning umumiy pulini oʻzgartirmaydi: u oddiy `transfer` yoki `expense`
--     amaliga bogʻlanadi (aʼzolar orasida pul oʻtdi yoki biri ikkinchisi uchun toʻladi),
--     qoʻshimcha yozuvsiz.

-- ── Kontragentlar ───────────────────────────────────────────────────────────
CREATE TABLE counterparties (
  id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id  BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  name          TEXT NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 80),
  kind          TEXT NOT NULL DEFAULT 'person' CHECK (kind IN ('person', 'shop', 'bank', 'other')),
  phone         TEXT CHECK (phone ~ '^\+?[0-9]{7,15}$'),
  note          TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  archived_at   TIMESTAMPTZ,
  UNIQUE (id, household_id)
);

CREATE INDEX counterparties_household_idx ON counterparties (household_id);
CREATE TRIGGER counterparties_set_updated_at BEFORE UPDATE ON counterparties
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ── Qarzlar ─────────────────────────────────────────────────────────────────
CREATE TABLE debts (
  id                 BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id       BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  kind               TEXT NOT NULL CHECK (kind IN ('external', 'internal')),
  direction          TEXT CHECK (direction IN ('lent', 'borrowed')),
  counterparty_id    BIGINT,
  member_id          BIGINT,              -- external: bizning tomondan masʼul aʼzo
  member_a_id        BIGINT,              -- internal: juftlik (a < b)
  member_b_id        BIGINT,
  currency           TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  title              TEXT NOT NULL DEFAULT '' CHECK (char_length(title) <= 120),
  opened_on          DATE NOT NULL DEFAULT CURRENT_DATE,
  due_on             DATE,
  plan_amount_minor  BIGINT CHECK (plan_amount_minor > 0),   -- oylik toʻlov rejasi (kredit, nasiya)
  plan_day           INT CHECK (plan_day BETWEEN 1 AND 28),
  closed_at          TIMESTAMPTZ,
  client_id          UUID,                -- mijoz kaliti: qarz ochish takror yuborilsa ikkinchisi yaratilmaydi
  created_by         BIGINT NOT NULL,
  created_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at         TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (id, household_id),
  UNIQUE (id, currency),        -- amal va yozuv valyutasi qarznikidan farq qila olmaydi
  FOREIGN KEY (counterparty_id, household_id) REFERENCES counterparties (id, household_id),
  FOREIGN KEY (member_id, household_id)       REFERENCES memberships (id, household_id),
  FOREIGN KEY (member_a_id, household_id)     REFERENCES memberships (id, household_id),
  FOREIGN KEY (member_b_id, household_id)     REFERENCES memberships (id, household_id),
  FOREIGN KEY (created_by, household_id)      REFERENCES memberships (id, household_id),
  CHECK (CASE kind
    WHEN 'external' THEN direction IS NOT NULL AND counterparty_id IS NOT NULL AND member_id IS NOT NULL
                         AND member_a_id IS NULL AND member_b_id IS NULL
    ELSE direction IS NULL AND counterparty_id IS NULL AND member_id IS NULL
         AND member_a_id IS NOT NULL AND member_b_id IS NOT NULL AND member_a_id < member_b_id
         AND plan_amount_minor IS NULL AND plan_day IS NULL
  END),
  CHECK ((plan_amount_minor IS NULL) = (plan_day IS NULL))
);

CREATE INDEX debts_household_idx ON debts (household_id);
CREATE INDEX debts_due_idx ON debts (due_on) WHERE closed_at IS NULL AND due_on IS NOT NULL;
CREATE UNIQUE INDEX debts_internal_pair_uq
  ON debts (household_id, member_a_id, member_b_id, currency) WHERE kind = 'internal';
CREATE UNIQUE INDEX debts_client_id_uq
  ON debts (household_id, created_by, client_id) WHERE client_id IS NOT NULL;

CREATE TRIGGER debts_set_updated_at BEFORE UPDATE ON debts
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ── Amallar: qarz, tasdiqlash, bogʻliq amal, oʻtkazma maqsadi ───────────────
ALTER TABLE transactions
  ADD COLUMN debt_id             BIGINT,
  ADD COLUMN debt_delta_minor    BIGINT,
  ADD COLUMN related_id          BIGINT,   -- masalan komissiya xarajati → oʻz oʻtkazmasi
  ADD COLUMN purpose             TEXT CHECK (purpose IN ('household', 'allowance', 'gift', 'other')),
  ADD COLUMN confirm_status      TEXT NOT NULL DEFAULT 'none'
                                 CHECK (confirm_status IN ('none', 'pending', 'confirmed', 'rejected')),
  ADD COLUMN confirm_member_id   BIGINT,   -- kim tasdiqlashi kerak (qabul qiluvchi aʼzo)
  ADD COLUMN confirm_decided_at  TIMESTAMPTZ,
  ALTER COLUMN account_id DROP NOT NULL;   -- debt_charge hisobsiz

ALTER TABLE transactions
  ADD FOREIGN KEY (debt_id, household_id)           REFERENCES debts (id, household_id),
  ADD FOREIGN KEY (debt_id, currency)               REFERENCES debts (id, currency),
  ADD FOREIGN KEY (related_id, household_id)        REFERENCES transactions (id, household_id) ON DELETE CASCADE,
  ADD FOREIGN KEY (confirm_member_id, household_id) REFERENCES memberships (id, household_id),
  ADD CHECK ((debt_id IS NULL) = (debt_delta_minor IS NULL)),
  ADD CHECK (debt_delta_minor IS NULL OR debt_delta_minor <> 0),
  ADD CHECK ((confirm_status = 'none') = (confirm_member_id IS NULL)),
  ADD CHECK (purpose IS NULL OR type = 'transfer');

ALTER TABLE transactions DROP CONSTRAINT transactions_type_check;
ALTER TABLE transactions ADD CONSTRAINT transactions_type_check CHECK (type IN (
  'expense', 'income', 'transfer', 'opening', 'adjustment',
  'debt_out', 'debt_in', 'debt_charge', 'debt_opening'));

ALTER TABLE transactions DROP CONSTRAINT transactions_check;
ALTER TABLE transactions ADD CONSTRAINT transactions_shape_check CHECK (CASE type
  WHEN 'expense'     THEN amount_minor > 0 AND account_id IS NOT NULL AND category_id IS NOT NULL
                          AND to_account_id IS NULL
  WHEN 'income'      THEN amount_minor > 0 AND account_id IS NOT NULL AND category_id IS NOT NULL
                          AND to_account_id IS NULL AND debt_id IS NULL
  WHEN 'transfer'    THEN amount_minor > 0 AND account_id IS NOT NULL AND category_id IS NULL
                          AND to_account_id IS NOT NULL AND to_account_id <> account_id
  WHEN 'debt_out'    THEN amount_minor > 0 AND account_id IS NOT NULL AND category_id IS NULL
                          AND to_account_id IS NULL AND debt_id IS NOT NULL
  WHEN 'debt_in'     THEN amount_minor > 0 AND account_id IS NOT NULL AND category_id IS NULL
                          AND to_account_id IS NULL AND debt_id IS NOT NULL
  WHEN 'debt_charge' THEN amount_minor > 0 AND account_id IS NULL AND category_id IS NOT NULL
                          AND to_account_id IS NULL AND debt_id IS NOT NULL
  WHEN 'debt_opening' THEN amount_minor > 0 AND account_id IS NULL AND category_id IS NULL
                           AND to_account_id IS NULL AND debt_id IS NOT NULL
  ELSE amount_minor <> 0 AND account_id IS NOT NULL AND category_id IS NULL
       AND to_account_id IS NULL AND debt_id IS NULL
END);

CREATE INDEX transactions_debt_idx ON transactions (debt_id) WHERE debt_id IS NOT NULL;
CREATE INDEX transactions_related_idx ON transactions (related_id) WHERE related_id IS NOT NULL;
CREATE INDEX transactions_confirm_idx ON transactions (confirm_member_id)
  WHERE confirm_status = 'pending';

GRANT INSERT (debt_id, debt_delta_minor, related_id, purpose, confirm_status, confirm_member_id)
  ON transactions TO rozgor_app;
GRANT UPDATE (debt_id, debt_delta_minor, purpose, confirm_status, confirm_member_id, confirm_decided_at)
  ON transactions TO rozgor_app;

-- Tasdiqlashni faqat koʻrsatilgan aʼzoning oʻzi hal qiladi — roli yozishga ruxsat bermasa ham
-- (masalan kuzatuvchi), shuning uchun tor SECURITY DEFINER funksiya.
-- p_version (amalning updated_at qiymati) berilsa, qaror faqat foydalanuvchi koʻrgan holatga
-- qoʻllanadi: orada muallif summani oʻzgartirgan boʻlsa, hech narsa yangilanmaydi. Tekshiruv
-- UPDATE ning oʻz shartida — qator qulfdan keyin qayta tekshirilganda ham ishlaydi.
CREATE FUNCTION app_decide_confirmation(p_tx BIGINT, p_accept BOOLEAN, p_version TIMESTAMPTZ DEFAULT NULL)
RETURNS TEXT
LANGUAGE sql SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  UPDATE transactions
  SET confirm_status = CASE WHEN p_accept THEN 'confirmed' ELSE 'rejected' END,
      confirm_decided_at = now()
  WHERE id = p_tx AND confirm_status = 'pending'
    AND confirm_member_id IN (SELECT app_member_ids())
    AND (p_version IS NULL OR updated_at = p_version)
  RETURNING confirm_status
$$;

-- Ilova roli tasdiqlash holatini `pending`ga qaytara oladi (amal tahrirlanganda), lekin
-- `confirmed` / `rejected` qilib qoʻya olmaydi — bundan faqat tasdiqlashi kerak boʻlgan aʼzoning
-- oʻzi mustasno. Aks holda muallif oʻz yozuvini toʻgʻridan-toʻgʻri SQL bilan "tasdiqlab" qoʻyardi.
CREATE FUNCTION transactions_guard_confirmation() RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  IF current_user = 'rozgor_app'
     AND NEW.confirm_status IN ('confirmed', 'rejected')
     AND (TG_OP = 'INSERT'
          OR OLD.confirm_status IS DISTINCT FROM NEW.confirm_status
          OR OLD.confirm_member_id IS DISTINCT FROM NEW.confirm_member_id)
     AND NEW.confirm_member_id NOT IN (SELECT app_member_ids()) THEN
    RAISE EXCEPTION 'only the named member may decide a confirmation'
      USING ERRCODE = 'insufficient_privilege';
  END IF;
  RETURN NEW;
END $$;

CREATE TRIGGER transactions_guard_confirmation BEFORE INSERT OR UPDATE ON transactions
  FOR EACH ROW EXECUTE FUNCTION transactions_guard_confirmation();

-- ── Yozuvlar: qarz tomoni ───────────────────────────────────────────────────
ALTER TABLE postings ADD COLUMN debt_id BIGINT;
ALTER TABLE postings
  ADD FOREIGN KEY (debt_id, household_id) REFERENCES debts (id, household_id),
  ADD FOREIGN KEY (debt_id, currency)     REFERENCES debts (id, currency);

ALTER TABLE postings DROP CONSTRAINT postings_leg_check;
ALTER TABLE postings ADD CONSTRAINT postings_leg_check
  CHECK (leg IN ('account', 'category', 'equity', 'trading', 'debt'));

ALTER TABLE postings DROP CONSTRAINT postings_check;
ALTER TABLE postings ADD CONSTRAINT postings_ref_check CHECK (CASE leg
  WHEN 'account'  THEN account_id IS NOT NULL AND category_id IS NULL AND debt_id IS NULL
  WHEN 'category' THEN category_id IS NOT NULL AND account_id IS NULL AND debt_id IS NULL
  WHEN 'debt'     THEN debt_id IS NOT NULL AND account_id IS NULL AND category_id IS NULL
  ELSE account_id IS NULL AND category_id IS NULL AND debt_id IS NULL
END);

CREATE INDEX postings_debt_idx ON postings (debt_id) WHERE debt_id IS NOT NULL;
GRANT INSERT (debt_id) ON postings TO rozgor_app;

-- ── Ledger invariantlari (yangi turlar bilan) ───────────────────────────────
CREATE OR REPLACE FUNCTION ledger_check_transaction(p_tx BIGINT) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp
AS $$
DECLARE
  t           transactions%ROWTYPE;
  d           debts%ROWTYPE;
  bad         TEXT;
  got         BIGINT;
  cat_kind    TEXT;
  n_all       INT;
  n_account   INT;
  n_category  INT;
  n_equity    INT;
  n_trading   INT;
  n_debt      INT;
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

  -- 2) Asosiy hisobdagi yozuv sarlavhadagi summaga teng (hisobsiz debt_charge bundan mustasno).
  IF t.account_id IS NOT NULL THEN
    SELECT COALESCE(SUM(amount_minor), 0) INTO got FROM postings
    WHERE transaction_id = p_tx AND leg = 'account' AND account_id = t.account_id;
    IF got <> (CASE WHEN t.type IN ('expense', 'transfer', 'debt_out') THEN -t.amount_minor ELSE t.amount_minor END) THEN
      RAISE EXCEPTION 'transaction % header does not match its account posting', p_tx
        USING ERRCODE = 'check_violation', CONSTRAINT = 'ledger_header_matches_postings';
    END IF;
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

  -- 4) Toifa yozuvi sarlavhadagi toifaga tushgan; ishorasi toifa turidan kelib chiqadi
  --    (xarajat toifasi +S, daromad toifasi −S). Xarajat amaliga daromad toifasi yozilsa,
  --    yozuvlar muvozanatdan chiqadi yoki shu tekshiruv toʻxtatadi.
  IF t.category_id IS NOT NULL THEN
    SELECT kind INTO cat_kind FROM categories WHERE id = t.category_id;
    SELECT COALESCE(SUM(amount_minor), 0) INTO got FROM postings
    WHERE transaction_id = p_tx AND leg = 'category' AND category_id = t.category_id;
    IF got <> (CASE WHEN cat_kind = 'expense' THEN t.amount_minor ELSE -t.amount_minor END)
       OR (t.type = 'expense' AND cat_kind <> 'expense')
       OR (t.type = 'income' AND cat_kind <> 'income') THEN
      RAISE EXCEPTION 'transaction % header does not match its category posting', p_tx
        USING ERRCODE = 'check_violation', CONSTRAINT = 'ledger_header_matches_postings';
    END IF;
  END IF;

  -- 5) Ortiqcha yozuv yoʻq: har tur uchun yozuvlar tarkibi aniq.
  SELECT count(*),
         count(*) FILTER (WHERE leg = 'account'),
         count(*) FILTER (WHERE leg = 'category'),
         count(*) FILTER (WHERE leg = 'equity'),
         count(*) FILTER (WHERE leg = 'trading'),
         count(*) FILTER (WHERE leg = 'debt')
    INTO n_all, n_account, n_category, n_equity, n_trading, n_debt
  FROM postings WHERE transaction_id = p_tx;

  shape_ok := CASE
    WHEN t.type IN ('expense', 'income')
      THEN n_all = 2 AND n_account = 1 AND n_category = 1
    WHEN t.type = 'transfer' AND t.to_currency = t.currency
      THEN n_all = 2 AND n_account = 2
    WHEN t.type = 'transfer'
      THEN n_all = 4 AND n_account = 2 AND n_trading = 2
    WHEN t.type IN ('debt_out', 'debt_in')
      THEN n_all = 2 AND n_account = 1 AND n_debt = 1
    WHEN t.type = 'debt_charge'
      THEN n_all = 2 AND n_category = 1 AND n_debt = 1
    WHEN t.type = 'debt_opening'
      THEN n_all = 2 AND n_debt = 1 AND n_equity = 1
    ELSE n_all = 2 AND n_account = 1 AND n_equity = 1
  END;
  IF NOT shape_ok THEN
    RAISE EXCEPTION 'transaction % (%) has an unexpected set of postings', p_tx, t.type
      USING ERRCODE = 'check_violation', CONSTRAINT = 'ledger_posting_shape';
  END IF;

  -- 6) Qarzga bogʻlangan amal: qoldiqqa taʼsiri (debt_delta_minor) yozuvga mos.
  IF t.debt_id IS NOT NULL THEN
    SELECT * INTO d FROM debts WHERE id = t.debt_id;
    IF d.kind = 'external' THEN
      SELECT COALESCE(SUM(amount_minor), 0) INTO got FROM postings
      WHERE transaction_id = p_tx AND leg = 'debt' AND debt_id = t.debt_id;
      IF t.type NOT IN ('debt_out', 'debt_in', 'debt_charge', 'debt_opening')
         OR (t.type = 'debt_opening' AND t.debt_delta_minor <> t.amount_minor)
         OR t.debt_delta_minor <> (CASE WHEN d.direction = 'lent' THEN got ELSE -got END) THEN
        RAISE EXCEPTION 'transaction % does not match its debt %', p_tx, t.debt_id
          USING ERRCODE = 'check_violation', CONSTRAINT = 'ledger_debt_link';
      END IF;
    ELSIF t.type NOT IN ('transfer', 'expense') OR abs(t.debt_delta_minor) <> t.amount_minor THEN
      RAISE EXCEPTION 'transaction % does not match its internal debt %', p_tx, t.debt_id
        USING ERRCODE = 'check_violation', CONSTRAINT = 'ledger_debt_link';
    END IF;
  END IF;
END $$;

-- ── Xabarnomalar navbati (outbox) ───────────────────────────────────────────
-- Bot yuboradigan xabarlar: tasdiqlash soʻrovi, qarz muddati, toʻlov rejasi eslatmasi.
-- Yozuv amal bilan bitta tranzaksiyada qoʻshiladi; yuborishni rejalashtirgich bajaradi
-- (FOR UPDATE SKIP LOCKED). dedupe_key bir xabar ikki marta yuborilmasligini kafolatlaydi.
CREATE TABLE notifications (
  id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id  BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  user_id       BIGINT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  kind          TEXT NOT NULL CHECK (kind ~ '^[a-z_]{1,40}$'),
  payload       JSONB NOT NULL DEFAULT '{}',
  dedupe_key    TEXT NOT NULL CHECK (char_length(dedupe_key) BETWEEN 1 AND 120),
  send_after    TIMESTAMPTZ NOT NULL DEFAULT now(),
  sent_at       TIMESTAMPTZ,
  attempts      INT NOT NULL DEFAULT 0,
  last_error    TEXT,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  UNIQUE (user_id, dedupe_key)
);

CREATE INDEX notifications_pending_idx ON notifications (send_after) WHERE sent_at IS NULL;

-- ── RLS va ruxsatlar ────────────────────────────────────────────────────────
ALTER TABLE counterparties ENABLE ROW LEVEL SECURITY;
CREATE POLICY counterparties_select ON counterparties FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY counterparties_insert ON counterparties FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_ledger_write_household_ids()));
CREATE POLICY counterparties_update ON counterparties FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_ledger_write_household_ids()))
  WITH CHECK (household_id IN (SELECT app_ledger_write_household_ids()));
GRANT SELECT ON counterparties TO rozgor_app;
GRANT INSERT (household_id, name, kind, phone, note) ON counterparties TO rozgor_app;
GRANT UPDATE (name, kind, phone, note, archived_at) ON counterparties TO rozgor_app;

ALTER TABLE debts ENABLE ROW LEVEL SECURITY;
CREATE POLICY debts_select ON debts FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY debts_insert ON debts FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_ledger_write_household_ids())
              AND created_by IN (SELECT app_member_ids()));
CREATE POLICY debts_update ON debts FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_ledger_write_household_ids()))
  WITH CHECK (household_id IN (SELECT app_ledger_write_household_ids()));
GRANT SELECT ON debts TO rozgor_app;
GRANT INSERT (household_id, kind, direction, counterparty_id, member_id, member_a_id, member_b_id,
              currency, title, opened_on, due_on, plan_amount_minor, plan_day, client_id, created_by)
  ON debts TO rozgor_app;
GRANT UPDATE (member_id, title, due_on, plan_amount_minor, plan_day, closed_at) ON debts TO rozgor_app;

-- Xabarnomani ilova roli faqat qoʻsha oladi, faqat oʻz xonadonidagi odamga; oʻqish va
-- oʻzgartirish — tizim yoʻlida (rejalashtirgich).
ALTER TABLE notifications ENABLE ROW LEVEL SECURITY;
-- Ilova roli faqat amal bilan birga tugʻiladigan xabarlarni qoʻsha oladi; eslatmalarni
-- (debt_due, debt_plan) faqat rejalashtirgich yaratadi — aʼzo ularni soxtalashtira olmaydi.
CREATE POLICY notifications_insert ON notifications FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_household_ids())
              AND user_id IN (SELECT app_visible_user_ids())
              AND kind IN ('confirm_request', 'confirm_rejected'));
GRANT INSERT (household_id, user_id, kind, payload, dedupe_key, send_after) ON notifications TO rozgor_app;

-- ── Standart toifalar: qarzdan kechish ──────────────────────────────────────
ALTER FUNCTION seed_household_defaults(BIGINT, BIGINT) RENAME TO seed_household_defaults_v1;

-- OR REPLACE: the name is free after the rename above; sqlc's catalog does not
-- apply ALTER FUNCTION … RENAME and would otherwise see a duplicate.
CREATE OR REPLACE FUNCTION seed_household_defaults(p_household BIGINT, p_member BIGINT) RETURNS void
LANGUAGE plpgsql
AS $$
BEGIN
  PERFORM seed_household_defaults_v1(p_household, p_member);
  INSERT INTO categories (household_id, kind, name, icon, system_key, sort_order)
  VALUES
    (p_household, 'expense', 'Qarzdan kechish', 'credit', 'debt_writeoff', 980),
    (p_household, 'income',  'Kechilgan qarz',  'credit', 'debt_forgiven', 980)
  ON CONFLICT (household_id, system_key) WHERE system_key IS NOT NULL DO NOTHING;
END $$;

REVOKE ALL ON FUNCTION seed_household_defaults(BIGINT, BIGINT) FROM PUBLIC;
REVOKE ALL ON FUNCTION seed_household_defaults_v1(BIGINT, BIGINT) FROM PUBLIC;

INSERT INTO categories (household_id, kind, name, icon, system_key, sort_order)
SELECT h.id, v.kind, v.name, 'credit', v.system_key, 980
FROM households h
CROSS JOIN (VALUES
  ('expense', 'Qarzdan kechish', 'debt_writeoff'),
  ('income',  'Kechilgan qarz',  'debt_forgiven')
) AS v(kind, name, system_key)
ON CONFLICT (household_id, system_key) WHERE system_key IS NOT NULL DO NOTHING;
