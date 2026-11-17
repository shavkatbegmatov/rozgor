-- Roʻzgʻor 0012: xonadonlararo kommunal — ota-onaning kommunalini farzand toʻlaydi.
--
-- Model:
--   * `circle_shared_services` — xonadon (A) oʻz kommunal xizmatlaridan BIRINI oʻzi aʼzo boʻlgan
--     doiraga ulashadi (owner/adult). Ulashish doiraga faqat shuni ochadi: xizmat turi va nomi,
--     obyekt nomi, shaxsiy hisob raqamining oxirgi 4 belgisi, toʻlov kuni, joriy oy, kutilgan
--     summa (A ilovasi hisoblagan boʻlsa va `show_amount` yoqilgan boʻlsa) va shu oyning
--     toʻlangan-toʻlanmaganligi. Koʻrsatkichlar, rasmlar, tarif, boshqa xizmatlar, A ledgeri va
--     aʼzolari hech qachon koʻrinmaydi. Bu maʼlumotni doira aʼzolari uchun ilova tizim qadamida
--     (store.Tx.AsSystem) shu jadval qatori orqali, aniq cheklangan soʻrov bilan oʻqiydi —
--     xonadon jadvallarining RLS siyosatlari oʻzgarmaydi. `unshared_at` — ulashish toʻxtatilgan
--     (darhol yashiriladi; qator toʻlovlar tarixi uchun qoladi, qayta ulashilganda yana ochiladi).
--     Xonadon doiradan chiqib qayta qoʻshilsa, eski ulashishlar koʻrinmaydi: faqat
--     `shared_at >= joined_at` boʻlganlari.
--   * `circle_utility_payments` — doiradagi boshqa xonadon (B) shu xizmatning bir oyini toʻladi.
--     Toʻlov B ledgerida oddiy `expense` (internal/ledger orqali, B tanlagan hisob va toifa,
--     standart — "Ota-onaga yordam", B birinchi marta toʻlaganda ochiladi: pastda,
--     `app_parents_help_category`), bu jadvalda esa doira darajasidagi yozuv: qaysi xizmat,
--     qaysi oy (`period`, oyning 1-kuni), summa, valyuta, izoh va B xarajatiga havola (bitta
--     xarajat — bitta toʻlov). Xizmat turi, nomi va obyekt nomi toʻlov paytidagidek nusxalanadi
--     (`service_*`, `property_name`): keyingi xabarlar faqat shu nusxani koʻrsatadi, ulashish
--     toʻxtatilgandan keyin A nomlarni oʻzgartirsa ham B ga yangisi bormaydi. A ledgeriga hech
--     narsa yozilmaydi (A pul sarflamadi).
--   * A tasdiqlaydi yoki rad etadi (xabardorlik, doira oʻtkazmalari kabi). Tasdiqlangan toʻlov
--     shu oy hisobini A da "toʻlangan" qiladi: holatda va eslatmalarda.
--   * B tasdiq kutayotgan toʻlovini qaytarib olishi mumkin (faqat doiradagi yozuv oʻchadi, B
--     xarajati qoladi). B xarajatni oʻchirsa, doiradagi yozuv ham oʻchadi (ON DELETE CASCADE): pul
--     toʻlanmagan boʻlsa, daʼvo ham yoʻq. Bunday xarajatni faqat B ning owner/adult aʼzosi
--     oʻzgartiradi va oʻchiradi (proxy emas). Yozuv har qanday yoʻl bilan oʻchsa, A jurnalida iz
--     qoladi; tasdiqlangan boʻlsa A ga xabar boradi (oy yana toʻlanmagan). Xarajat summasi keyin
--     tuzatilsa, yozuv oʻzgarmaydi.
--   * Xabarlar (A ga tasdiqlash soʻrovi, B ga rad etilgani, A ga oʻchirilgani) boshqa xonadon
--     aʼzolariga boradi, shuning uchun faqat tizim yoʻlida navbatga qoʻyiladi: ilovaning tizim
--     qadamida yoki (oʻchirilgani) shu yerdagi SECURITY DEFINER trigger orqali.

-- ── Ulashilgan xizmatlar ────────────────────────────────────────────────────
CREATE TABLE circle_shared_services (
  id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  circle_id     BIGINT NOT NULL REFERENCES circles(id) ON DELETE CASCADE,
  household_id  BIGINT NOT NULL,      -- xizmat egasi (A)
  service_id    BIGINT NOT NULL,
  show_amount   BOOLEAN NOT NULL DEFAULT true,   -- kutilgan summa doiraga koʻrinadimi
  shared_by     BIGINT NOT NULL REFERENCES users(id),
  shared_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  unshared_at   TIMESTAMPTZ,
  UNIQUE (circle_id, service_id),
  UNIQUE (id, circle_id, household_id, service_id),
  FOREIGN KEY (circle_id, household_id) REFERENCES circle_households (circle_id, household_id) ON DELETE CASCADE,
  FOREIGN KEY (service_id, household_id) REFERENCES utility_services (id, household_id) ON DELETE CASCADE
);

CREATE INDEX circle_shared_services_household_idx ON circle_shared_services (household_id, service_id);

-- ── Doiradagi kommunal toʻlovlar ────────────────────────────────────────────
CREATE TABLE circle_utility_payments (
  id                    BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  share_id              BIGINT NOT NULL,
  circle_id             BIGINT NOT NULL,
  service_household_id  BIGINT NOT NULL,   -- A: xizmat egasi, tasdiqlaydi
  service_id            BIGINT NOT NULL,
  service_kind          TEXT NOT NULL CHECK (char_length(service_kind) BETWEEN 1 AND 40),  -- toʻlov paytidagi nusxa
  service_name          TEXT NOT NULL CHECK (char_length(service_name) BETWEEN 1 AND 60),
  property_name         TEXT NOT NULL CHECK (char_length(property_name) <= 60),
  payer_household_id    BIGINT NOT NULL,   -- B: toʻlagan xonadon
  period                DATE NOT NULL CHECK (EXTRACT(DAY FROM period) = 1),   -- qaysi oy hisobi
  paid_on               DATE NOT NULL,     -- B pulni qachon toʻlagan (B vaqt mintaqasida)
  amount_minor          BIGINT NOT NULL CHECK (amount_minor > 0 AND amount_minor <= 10000000000000),
  currency              TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  note                  TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
  transaction_id        BIGINT NOT NULL UNIQUE,   -- B ledgeridagi xarajat (bittasi — bitta toʻlov)
  confirm_status        TEXT NOT NULL DEFAULT 'pending'
                        CHECK (confirm_status IN ('pending', 'confirmed', 'rejected')),
  confirm_decided_at    TIMESTAMPTZ,
  client_id             UUID,
  created_by            BIGINT NOT NULL REFERENCES users(id),
  created_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at            TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (share_id, circle_id, service_household_id, service_id)
    REFERENCES circle_shared_services (id, circle_id, household_id, service_id) ON DELETE CASCADE,
  FOREIGN KEY (circle_id, payer_household_id) REFERENCES circle_households (circle_id, household_id) ON DELETE CASCADE,
  FOREIGN KEY (transaction_id, payer_household_id) REFERENCES transactions (id, household_id) ON DELETE CASCADE,
  CHECK (payer_household_id <> service_household_id)
);

CREATE INDEX circle_utility_payments_share_idx ON circle_utility_payments (share_id, period DESC, id DESC);
-- A holati va eslatmalari: "shu oy tasdiqlangan toʻlov bormi".
CREATE INDEX circle_utility_payments_service_idx ON circle_utility_payments (service_id, period)
  WHERE confirm_status = 'confirmed';
CREATE INDEX circle_utility_payments_pending_idx ON circle_utility_payments (payer_household_id)
  WHERE confirm_status = 'pending';
CREATE UNIQUE INDEX circle_utility_payments_client_uq ON circle_utility_payments (share_id, created_by, client_id)
  WHERE client_id IS NOT NULL;
CREATE TRIGGER circle_utility_payments_set_updated_at BEFORE UPDATE ON circle_utility_payments
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Ilova roli faqat `pending` toʻlovni hal qiladi (bir marta) va yangi toʻlovni faqat `pending`
-- holatda yozadi: toʻlovchi oʻz toʻlovini oʻzi "tasdiqlay" olmaydi (UPDATE siyosati ham faqat A ga).
CREATE FUNCTION circle_utility_payments_guard() RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  IF current_user <> 'rozgor_app' THEN
    RETURN NEW;
  END IF;
  IF TG_OP = 'INSERT' AND NEW.confirm_status <> 'pending' THEN
    RAISE EXCEPTION 'a shared utility payment starts pending'
      USING ERRCODE = 'insufficient_privilege';
  END IF;
  IF TG_OP = 'UPDATE' AND OLD.confirm_status <> 'pending' THEN
    RAISE EXCEPTION 'a shared utility payment is decided once'
      USING ERRCODE = 'insufficient_privilege';
  END IF;
  RETURN NEW;
END $$;

CREATE TRIGGER circle_utility_payments_guard BEFORE INSERT OR UPDATE ON circle_utility_payments
  FOR EACH ROW EXECUTE FUNCTION circle_utility_payments_guard();

-- Toʻlov yozuvi qaysi yoʻl bilan oʻchmasin (B qaytarib oldi, B xarajatini oʻchirdi): A jurnalida
-- iz qoladi (muallif — tizim, faqat doirada koʻrinadigan maydonlar). Tasdiqlangan boʻlsa, A ning
-- owner/adult aʼzolariga xabar boradi — oy hisobi yana toʻlanmagan. Boshqa xonadon aʼzolariga
-- yozilgani uchun SECURITY DEFINER (tizim yoʻli); xonadonning oʻzi oʻchirilayotgan boʻlsa — jim.
CREATE FUNCTION circle_utility_payments_removed() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp
AS $$
DECLARE
  v_circle  TEXT;
  v_payer   TEXT;
  v_trace   JSONB;
  r         RECORD;
BEGIN
  IF NOT EXISTS (SELECT 1 FROM households WHERE id = OLD.service_household_id) THEN
    RETURN OLD;
  END IF;
  SELECT name INTO v_circle FROM circles WHERE id = OLD.circle_id;
  SELECT label INTO v_payer FROM circle_households
  WHERE circle_id = OLD.circle_id AND household_id = OLD.payer_household_id;
  v_trace := jsonb_build_object(
    'circleId', OLD.circle_id, 'shareId', OLD.share_id, 'paymentId', OLD.id,
    'serviceId', OLD.service_id, 'serviceName', OLD.service_name, 'payerLabel', COALESCE(v_payer, ''),
    'period', to_char(OLD.period, 'YYYY-MM'), 'paidOn', to_char(OLD.paid_on, 'YYYY-MM-DD'),
    'amountMinor', OLD.amount_minor, 'currency', OLD.currency, 'confirmStatus', OLD.confirm_status);
  INSERT INTO audit_log (household_id, actor_member_id, action, entity_id, before, after)
  VALUES (OLD.service_household_id, NULL, 'circle_utility_payment.delete', OLD.id, v_trace, NULL);
  IF OLD.confirm_status <> 'confirmed' THEN
    RETURN OLD;
  END IF;
  FOR r IN
    SELECT DISTINCT ON (m.user_id) m.user_id, ch.label
    FROM circle_households ch
    JOIN households h ON h.id = ch.household_id AND h.archived_at IS NULL
    JOIN memberships m ON m.household_id = ch.household_id AND m.left_at IS NULL AND m.user_id IS NOT NULL
                      AND m.role IN ('owner', 'adult')
    JOIN circles c ON c.id = ch.circle_id AND c.archived_at IS NULL
    WHERE ch.circle_id = OLD.circle_id AND ch.household_id = OLD.service_household_id AND ch.left_at IS NULL
    ORDER BY m.user_id
  LOOP
    INSERT INTO notifications (household_id, user_id, kind, payload, dedupe_key, send_after)
    VALUES (OLD.service_household_id, r.user_id, 'circle_utility_payment_removed',
            jsonb_build_object(
              'circleId', OLD.circle_id, 'circleName', COALESCE(v_circle, ''), 'shareId', OLD.share_id,
              'paymentId', OLD.id, 'serviceKind', OLD.service_kind, 'serviceName', OLD.service_name,
              'propertyName', OLD.property_name, 'serviceHouseholdId', OLD.service_household_id,
              'serviceLabel', r.label, 'payerHouseholdId', OLD.payer_household_id,
              'payerLabel', COALESCE(v_payer, ''), 'period', to_char(OLD.period, 'YYYY-MM'),
              'paidOn', to_char(OLD.paid_on, 'YYYY-MM-DD'), 'amountMinor', OLD.amount_minor,
              'currency', OLD.currency, 'note', OLD.note, 'createdByName', '',
              'recipientHouseholdId', OLD.service_household_id, 'recipientLabel', r.label,
              'version', (extract(epoch FROM OLD.updated_at) * 1000000)::bigint),
            'circle_utility_payment_removed:' || OLD.id, now())
    ON CONFLICT (user_id, dedupe_key) DO NOTHING;
  END LOOP;
  RETURN OLD;
END $$;

REVOKE ALL ON FUNCTION circle_utility_payments_removed() FROM PUBLIC;
CREATE TRIGGER circle_utility_payments_removed AFTER DELETE ON circle_utility_payments
  FOR EACH ROW EXECUTE FUNCTION circle_utility_payments_removed();

-- Doira toʻlovi yozilgan xarajatni faqat toʻlovchi xonadonning owner/adult aʼzosi oʻzgartiradi va
-- oʻchiradi: proxy uni oʻchirib, A ning tasdiqlangan oyini bilintirmay "toʻlanmagan" qila
-- olmasin. Tekshiruv ilova rolida (current_user) ishlaydi; bogʻlanganini RLS'siz bilish uchun
-- tor SECURITY DEFINER yordamchi.
CREATE FUNCTION app_is_circle_payment_tx(p_tx BIGINT) RETURNS BOOLEAN
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  SELECT EXISTS (SELECT 1 FROM circle_utility_payments WHERE transaction_id = p_tx)
$$;

CREATE FUNCTION transactions_circle_payment_guard() RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  IF current_user = 'rozgor_app' AND app_is_circle_payment_tx(OLD.id)
     AND OLD.household_id NOT IN (SELECT app_manage_household_ids()) THEN
    RAISE EXCEPTION 'the expense of a circle utility payment is changed only by an owner or adult'
      USING ERRCODE = 'insufficient_privilege';
  END IF;
  IF TG_OP = 'DELETE' THEN
    RETURN OLD;
  END IF;
  RETURN NEW;
END $$;

CREATE TRIGGER transactions_circle_payment_guard BEFORE UPDATE OR DELETE ON transactions
  FOR EACH ROW EXECUTE FUNCTION transactions_circle_payment_guard();

-- ── RLS va ruxsatlar ────────────────────────────────────────────────────────
-- Ulashish: doiradagilar koʻradi (tafsilotlarni ilova tizim qadamida oʻqiydi); ulashadi va
-- toʻxtatadi — xizmat egasi xonadonning owner/adult aʼzosi.
ALTER TABLE circle_shared_services ENABLE ROW LEVEL SECURITY;
CREATE POLICY circle_shared_services_select ON circle_shared_services FOR SELECT TO rozgor_app
  USING (circle_id IN (SELECT app_circle_ids()));
CREATE POLICY circle_shared_services_insert ON circle_shared_services FOR INSERT TO rozgor_app
  WITH CHECK (circle_id IN (SELECT app_circle_ids())
              AND household_id IN (SELECT app_manage_household_ids())
              AND shared_by = app_user_id());
CREATE POLICY circle_shared_services_update ON circle_shared_services FOR UPDATE TO rozgor_app
  USING (circle_id IN (SELECT app_circle_ids()) AND household_id IN (SELECT app_manage_household_ids()))
  WITH CHECK (circle_id IN (SELECT app_circle_ids()) AND household_id IN (SELECT app_manage_household_ids()));
GRANT SELECT ON circle_shared_services TO rozgor_app;
GRANT INSERT (circle_id, household_id, service_id, show_amount, shared_by) ON circle_shared_services TO rozgor_app;
GRANT UPDATE (show_amount, shared_by, shared_at, unshared_at) ON circle_shared_services TO rozgor_app;

-- Shu ulashishga shu xonadon nomidan toʻlash mumkinmi: ulashish faol (toʻxtatilmagan, egasi
-- doirada, ulashish uning hozirgi aʼzoligida qilingan) va toʻlovchi ham shu doirada turibdi.
CREATE FUNCTION app_share_payable(p_share BIGINT, p_payer BIGINT) RETURNS BOOLEAN
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  SELECT EXISTS (
    SELECT 1 FROM circle_shared_services s
    JOIN circle_households ch ON ch.circle_id = s.circle_id AND ch.household_id = s.household_id AND ch.left_at IS NULL
    JOIN circle_households payer ON payer.circle_id = s.circle_id AND payer.household_id = p_payer AND payer.left_at IS NULL
    WHERE s.id = p_share AND s.unshared_at IS NULL AND s.shared_at >= ch.joined_at)
$$;

-- Toʻlov: faqat doiradagilar (owner/adult) xom qatorni koʻradi; A ning viewer/proxy aʼzolari
-- holatdagi yigʻindini `app_shared_utility_paid` orqali oladi (faqat tasdiqlangan summa va sana).
-- Yozadi — toʻlovchi xonadon nomidan (oʻzi boshqaradigan, doirada turgan xonadon), faqat faol
-- ulashishga; hal qiladi — A; qaytarib oladi (oʻchiradi) — toʻlovchi, faqat `pending`.
ALTER TABLE circle_utility_payments ENABLE ROW LEVEL SECURITY;
CREATE POLICY circle_utility_payments_select ON circle_utility_payments FOR SELECT TO rozgor_app
  USING (circle_id IN (SELECT app_circle_ids()));
CREATE POLICY circle_utility_payments_insert ON circle_utility_payments FOR INSERT TO rozgor_app
  WITH CHECK (circle_id IN (SELECT app_circle_ids())
              AND payer_household_id IN (SELECT app_manage_household_ids())
              AND app_share_payable(share_id, payer_household_id)
              AND created_by = app_user_id());
CREATE POLICY circle_utility_payments_update ON circle_utility_payments FOR UPDATE TO rozgor_app
  USING (circle_id IN (SELECT app_circle_ids()) AND service_household_id IN (SELECT app_manage_household_ids()))
  WITH CHECK (circle_id IN (SELECT app_circle_ids()) AND service_household_id IN (SELECT app_manage_household_ids()));
CREATE POLICY circle_utility_payments_delete ON circle_utility_payments FOR DELETE TO rozgor_app
  USING (circle_id IN (SELECT app_circle_ids()) AND payer_household_id IN (SELECT app_manage_household_ids())
         AND confirm_status = 'pending');
GRANT SELECT, DELETE ON circle_utility_payments TO rozgor_app;
GRANT INSERT (share_id, circle_id, service_household_id, service_id, service_kind, service_name, property_name,
              payer_household_id, period, paid_on, amount_minor, currency, note, transaction_id, client_id,
              created_by) ON circle_utility_payments TO rozgor_app;
GRANT UPDATE (confirm_status, confirm_decided_at) ON circle_utility_payments TO rozgor_app;

-- Xizmat egasi xonadonning holati uchun (har qanday ledger oʻquvchisi): tasdiqlangan doira
-- toʻlovlarining summasi va sanasi — xom qatorsiz (toʻlovchi, muallif, izoh, xarajat yoʻq).
CREATE FUNCTION app_shared_utility_paid(p_household BIGINT, p_services BIGINT[], p_period DATE, p_since DATE)
RETURNS TABLE (service_id BIGINT, period DATE, paid_on DATE, amount_minor BIGINT, currency TEXT)
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  SELECT p.service_id, p.period, p.paid_on, p.amount_minor, p.currency
  FROM circle_utility_payments p
  WHERE p.service_household_id = p_household
    AND p_household IN (SELECT app_ledger_read_household_ids())
    AND p.service_id = ANY(p_services) AND p.confirm_status = 'confirmed'
    AND (p.period = p_period OR (p_since IS NOT NULL AND p.paid_on > p_since))
$$;

-- ── "Ota-onaga yordam" toifasi ──────────────────────────────────────────────
-- Toʻlovchi toifa tanlamasa, xarajat shu toifaga yoziladi. U hamma xonadonga oldindan
-- qoʻshilmaydi: faqat doiradan birinchi marta kommunal toʻlagan xonadonda, shu paytda ochiladi
-- (system_key ilova roliga berilmagan, shuning uchun tor SECURITY DEFINER funksiya orqali).
-- Faqat soʻrovchi owner/adult boʻlgan xonadon uchun; boshqasiga NULL. Toifalar chegarasini
-- ilova oldindan tekshiradi (access.LimitCategories).
CREATE FUNCTION app_parents_help_category(p_household BIGINT) RETURNS BIGINT
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp
AS $$
DECLARE
  v_id BIGINT;
BEGIN
  IF p_household IS NULL OR p_household NOT IN (SELECT app_manage_household_ids()) THEN
    RETURN NULL;
  END IF;
  INSERT INTO categories (household_id, kind, name, icon, system_key, sort_order)
  VALUES (p_household, 'expense', 'Ota-onaga yordam', 'charity', 'parents_help', 135)
  ON CONFLICT (household_id, system_key) WHERE system_key IS NOT NULL DO NOTHING
  RETURNING id INTO v_id;
  IF v_id IS NULL THEN
    SELECT id INTO v_id FROM categories WHERE household_id = p_household AND system_key = 'parents_help';
  END IF;
  RETURN v_id;
END $$;

REVOKE ALL ON FUNCTION app_parents_help_category(BIGINT) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_parents_help_category(BIGINT) TO rozgor_app;
