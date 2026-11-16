-- Roʻzgʻor 0010: sirli xarajat — sovgʻa belgilangan sanagacha boshqalardan yashirin turadi.
--
-- Model ("muhrlash"):
--   * Sirli xarajat — oddiy `expense` amali. Summa, sana, hisob, aʼzo va hisob yozuvi hammaga
--     avvalgidek koʻrinadi: balanslar muallif uchun ham, boshqalar uchun ham bir xil.
--   * Nima sotib olingani amalning oʻzida turmaydi. Ochilish sanasigacha amalning toifasi
--     (`transactions.category_id` va toifa yozuvi) xonadonning tizim toifasi "Sirli xarajat"ga
--     (`system_key = 'secret'`) tushadi, izohi (`note`) boʻsh. Haqiqiy toifa va izoh
--     `secret_expenses` jadvalida turadi va uni RLS FAQAT muallifga (amalni kiritgan aʼzoga,
--     `transactions.created_by`) koʻrsatadi — xonadon boshligʻiga ham emas.
--   * Shuning uchun amal va yozuvlarni oʻqiydigan har qanday yoʻl (tarix, xulosa, tahlil,
--     byudjet, eksport, bot, guruhga hisobot, xabarnoma) haqiqiy toifani umuman koʻrmaydi:
--     summa "Sirli xarajat" toifasida turadi. Toifa byudjeti uni hisobga olmaydi, umumiy byudjet
--     oladi. Yangi oʻqish yoʻli ham shunday boʻladi — yashirish undan alohida harakat talab
--     qilmaydi. Haqiqiy maʼlumotni muallifga faqat ilova (`internal/ledger`) koʻrsatadi.
--   * Ochilish: xonadon vaqt mintaqasidagi sana `secret_until`ga yetganda rejalashtirgich
--     (`ledger.RevealSecrets`) haqiqiy toifa va izohni amalga qaytaradi, toifa yozuvini
--     almashtiradi va `secret_expenses` qatorini oʻchiradi (audit: `transaction.reveal`). Summa
--     va hisob oʻzgarmaydi — pul harakatlanmaydi. Muallif sirni oʻzi ham olib tashlay oladi.
--   * Ochilgunga qadar amalni faqat muallif tahrirlaydi va oʻchiradi (boshqalar — 403;
--     bazada ham `transactions_guard_secret`). Sirli xarajatda qarz, kommunal, takrorlanuvchi
--     qoida, chek va tasdiqlash bogʻlanishi boʻlmaydi. Bola sirli xarajat yoza olmaydi.
--     Sir faqat amal yaratilganda qoʻyiladi: hammaga koʻringan amalni keyin sirli qilib
--     boʻlmaydi (uning maʼlumoti allaqachon hisobot va xabarlarga chiqqan).
--   * Audit toʻliq qoladi, lekin ochilmaydi: `audit_log.before/after` sirli holni yozadi, haqiqiy
--     toifa, izoh va sana esa yangi `audit_log.hidden` ustuniga tushadi. Ilova roli bu ustunga
--     faqat yozadi, uni oʻqiy olmaydi (ustun darajasidagi GRANT) — uni faqat baza egasi va tungi
--     zaxira koʻradi. Shu tufayli sirli xarajat oʻchirilsa ham uning toʻliq nusxasi saqlanadi.
--
-- "Sirli xarajat" toifasi arxivlangan holda yaratiladi: tanlash roʻyxatlariga tushmaydi,
-- oddiy amal bilan unga yozib boʻlmaydi (422 archived), uni oʻzgartirib ham boʻlmaydi.
-- Mavjud xonadonlarga shu yerda qoʻshiladi, yangilariga birinchi sirli xarajatda
-- (`app_secret_category`).

-- ── "Sirli xarajat" tizim toifasi ───────────────────────────────────────────
-- sort_order = 0: arxivdagi toifa yangi toifalarning tartib raqamiga taʼsir qilmasin.
INSERT INTO categories (household_id, kind, name, icon, system_key, sort_order, archived_at)
SELECT h.id, 'expense', 'Sirli xarajat', 'lock', 'secret', 0, now()
FROM households h
ON CONFLICT (household_id, system_key) WHERE system_key IS NOT NULL DO NOTHING;

-- Xonadonning "Sirli xarajat" toifasi (yoʻq boʻlsa yaratiladi). Faqat shu xonadonga amal
-- yoza oladigan aʼzo uchun (system_key ustuni ilova roliga berilmagan).
CREATE FUNCTION app_secret_category(p_household BIGINT) RETURNS BIGINT
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp
AS $$
DECLARE
  v BIGINT;
BEGIN
  IF p_household IS NULL OR p_household NOT IN (SELECT app_ledger_write_household_ids()) THEN
    RAISE EXCEPTION 'not a ledger writer of household %', p_household
      USING ERRCODE = 'insufficient_privilege';
  END IF;
  INSERT INTO categories (household_id, kind, name, icon, system_key, sort_order, archived_at)
  VALUES (p_household, 'expense', 'Sirli xarajat', 'lock', 'secret', 0, now())
  ON CONFLICT (household_id, system_key) WHERE system_key IS NOT NULL DO NOTHING;
  SELECT id INTO v FROM categories WHERE household_id = p_household AND system_key = 'secret';
  RETURN v;
END $$;

-- Toifaning oʻzi ilova roli uchun oʻzgarmaydi (arxivdan chiqarish, nomi, ota toifasi).
CREATE FUNCTION categories_guard_secret() RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  IF current_user = 'rozgor_app' AND OLD.system_key = 'secret' THEN
    RAISE EXCEPTION 'the secret category is managed by the system'
      USING ERRCODE = 'insufficient_privilege';
  END IF;
  RETURN NEW;
END $$;

CREATE TRIGGER categories_guard_secret BEFORE UPDATE ON categories
  FOR EACH ROW EXECUTE FUNCTION categories_guard_secret();

-- ── Sirli xarajatning haqiqiy maʼlumoti ─────────────────────────────────────
CREATE TABLE secret_expenses (
  transaction_id    BIGINT PRIMARY KEY,
  household_id      BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  author_member_id  BIGINT NOT NULL,       -- = transactions.created_by
  secret_until      DATE NOT NULL,         -- shu sanada (xonadon vaqtida) hammaga ochiladi
  category_id       BIGINT NOT NULL,       -- haqiqiy toifa
  note              TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 500),
  created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (transaction_id, household_id)   REFERENCES transactions (id, household_id) ON DELETE CASCADE,
  FOREIGN KEY (author_member_id, household_id) REFERENCES memberships (id, household_id),
  FOREIGN KEY (category_id, household_id)      REFERENCES categories (id, household_id)
);

CREATE INDEX secret_expenses_until_idx ON secret_expenses (secret_until);
CREATE INDEX secret_expenses_household_idx ON secret_expenses (household_id);

CREATE TRIGGER secret_expenses_set_updated_at BEFORE UPDATE ON secret_expenses
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ── Invariant (commit paytida tekshiriladi) ─────────────────────────────────
-- Sirli toifadagi amalning maʼlumot qatori bor va aksincha; muhrlangan amal — bogʻlanishsiz,
-- izohsiz `expense`, muallifi qator muallifi; haqiqiy toifa — "Sirli xarajat" emas, xarajat
-- toifasi. Ishga tushsa — `internal/ledger`da xato bor.
CREATE FUNCTION secret_check_transaction(p_tx BIGINT) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp
AS $$
DECLARE
  t           transactions%ROWTYPE;
  s           secret_expenses%ROWTYPE;
  secret_cat  BIGINT;
  real_kind   TEXT;
  real_key    TEXT;
BEGIN
  SELECT * INTO t FROM transactions WHERE id = p_tx;
  IF NOT FOUND THEN
    RETURN;  -- amal shu tranzaksiyada oʻchirilgan (maʼlumot qatori cascade bilan ketgan)
  END IF;
  SELECT id INTO secret_cat FROM categories WHERE household_id = t.household_id AND system_key = 'secret';
  SELECT * INTO s FROM secret_expenses WHERE transaction_id = p_tx;
  IF NOT FOUND THEN
    IF secret_cat IS NOT NULL AND t.category_id = secret_cat THEN
      RAISE EXCEPTION 'transaction % is in the secret category without its details', p_tx
        USING ERRCODE = 'check_violation', CONSTRAINT = 'secret_expense_shape';
    END IF;
    RETURN;
  END IF;
  SELECT kind, system_key INTO real_kind, real_key FROM categories WHERE id = s.category_id;
  IF t.type <> 'expense' OR secret_cat IS NULL OR t.category_id IS DISTINCT FROM secret_cat
     OR t.note <> '' OR s.author_member_id <> t.created_by
     OR t.debt_id IS NOT NULL OR t.related_id IS NOT NULL OR t.utility_service_id IS NOT NULL
     OR t.recurring_rule_id IS NOT NULL OR t.receipt_ref IS NOT NULL OR t.confirm_member_id IS NOT NULL
     OR real_kind IS DISTINCT FROM 'expense' OR real_key IS NOT DISTINCT FROM 'secret' THEN
    RAISE EXCEPTION 'secret expense % has an unexpected shape', p_tx
      USING ERRCODE = 'check_violation', CONSTRAINT = 'secret_expense_shape';
  END IF;
END $$;

CREATE FUNCTION secret_expenses_check() RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  IF TG_OP <> 'INSERT' THEN
    PERFORM secret_check_transaction(OLD.transaction_id);
  END IF;
  IF TG_OP <> 'DELETE' THEN
    PERFORM secret_check_transaction(NEW.transaction_id);
  END IF;
  RETURN NULL;
END $$;

CREATE FUNCTION transactions_check_secret() RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  PERFORM secret_check_transaction(NEW.id);
  RETURN NULL;
END $$;

CREATE CONSTRAINT TRIGGER secret_expenses_check
  AFTER INSERT OR UPDATE OR DELETE ON secret_expenses
  DEFERRABLE INITIALLY DEFERRED
  FOR EACH ROW EXECUTE FUNCTION secret_expenses_check();

CREATE CONSTRAINT TRIGGER transactions_check_secret
  AFTER INSERT OR UPDATE ON transactions
  DEFERRABLE INITIALLY DEFERRED
  FOR EACH ROW EXECUTE FUNCTION transactions_check_secret();

-- ── Ochilgunga qadar faqat muallif oʻzgartiradi ─────────────────────────────
-- Ilova buni 403 bilan oldinroq toʻxtatadi; bu — ikkinchi himoya. Soʻrovchining xonadonidagi
-- amal uchun gina javob beradi (begona xonadon amalining mavjudligini oshkor qilmaydi).
CREATE FUNCTION app_secret_locked(p_tx BIGINT) RETURNS BOOLEAN
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  SELECT EXISTS (
    SELECT 1 FROM secret_expenses s
    WHERE s.transaction_id = p_tx
      AND s.household_id IN (SELECT app_household_ids())
      AND s.author_member_id NOT IN (SELECT app_member_ids())
  )
$$;

CREATE FUNCTION transactions_guard_secret() RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  IF current_user = 'rozgor_app' AND app_secret_locked(OLD.id) THEN
    RAISE EXCEPTION 'transaction % is a secret expense of another member', OLD.id
      USING ERRCODE = 'insufficient_privilege';
  END IF;
  IF TG_OP = 'DELETE' THEN
    RETURN OLD;
  END IF;
  RETURN NEW;
END $$;

CREATE TRIGGER transactions_guard_secret BEFORE UPDATE OR DELETE ON transactions
  FOR EACH ROW EXECUTE FUNCTION transactions_guard_secret();

-- ── RLS va ruxsatlar ────────────────────────────────────────────────────────
-- Faqat muallif: oʻqiydi, yozadi, oʻzgartiradi, oʻchiradi. Xonadon darajasidagi siyosat emas —
-- boshliq ham koʻrmaydi. Tizim yoʻli (rejalashtirgich) RLS'siz ishlaydi.
ALTER TABLE secret_expenses ENABLE ROW LEVEL SECURITY;
CREATE POLICY secret_expenses_select ON secret_expenses FOR SELECT TO rozgor_app
  USING (author_member_id IN (SELECT app_member_ids()));
CREATE POLICY secret_expenses_insert ON secret_expenses FOR INSERT TO rozgor_app
  WITH CHECK (author_member_id IN (SELECT app_member_ids())
              AND household_id IN (SELECT app_ledger_write_household_ids()));
CREATE POLICY secret_expenses_update ON secret_expenses FOR UPDATE TO rozgor_app
  USING (author_member_id IN (SELECT app_member_ids())
         AND household_id IN (SELECT app_ledger_write_household_ids()))
  WITH CHECK (author_member_id IN (SELECT app_member_ids())
              AND household_id IN (SELECT app_ledger_write_household_ids()));
CREATE POLICY secret_expenses_delete ON secret_expenses FOR DELETE TO rozgor_app
  USING (author_member_id IN (SELECT app_member_ids())
         AND household_id IN (SELECT app_ledger_write_household_ids()));
GRANT SELECT, DELETE ON secret_expenses TO rozgor_app;
GRANT INSERT (transaction_id, household_id, author_member_id, secret_until, category_id, note)
  ON secret_expenses TO rozgor_app;
GRANT UPDATE (secret_until, category_id, note) ON secret_expenses TO rozgor_app;

-- ── Audit: sirli maʼlumot yoziladi, lekin ilovaga oʻqilmaydi ────────────────
-- hidden: {"before": {...} | null, "after": {...} | null} — sirli xarajatning shu amal oldidan va
-- keyingi haqiqiy toifasi, izohi va ochilish sanasi. Jadvalga SELECT endi ustunlar boʻyicha
-- beriladi: `hidden` roʻyxatda yoʻq. Keyingi migratsiya `GRANT SELECT ON audit_log` (butun
-- jadval) bermasin — bu ustunni ochib yuboradi.
ALTER TABLE audit_log ADD COLUMN hidden JSONB;
REVOKE SELECT ON audit_log FROM rozgor_app;
GRANT SELECT (id, household_id, actor_member_id, action, entity_id, before, after, created_at)
  ON audit_log TO rozgor_app;
GRANT INSERT (hidden) ON audit_log TO rozgor_app;
