-- Roʻzgʻor 0012: xonadonlararo kommunal — ota-onaning kommunalini farzand toʻlaydi.
--
-- Model:
--   * `circle_shared_services` — xonadon (A) oʻz kommunal xizmatlaridan BIRINI oʻzi aʼzo boʻlgan
--     doiraga ulashadi (owner/adult). Ulashish doiraga faqat shuni ochadi: xizmat turi va nomi,
--     obyekt nomi, shaxsiy hisob raqamining oxirgi 4 belgisi, toʻlov kuni, joriy oy, kutilgan
--     summa (A ilovasi hisoblagan boʻlsa) va shu oyning toʻlangan-toʻlanmaganligi. Koʻrsatkichlar,
--     rasmlar, tarif, boshqa xizmatlar, A ledgeri va aʼzolari hech qachon koʻrinmaydi. Bu
--     maʼlumotni doira aʼzolari uchun ilova tizim qadamida (store.Tx.AsSystem) shu jadval qatori
--     orqali, aniq cheklangan soʻrov bilan oʻqiydi — xonadon jadvallarining RLS siyosatlari
--     oʻzgarmaydi. `unshared_at` — ulashish toʻxtatilgan (darhol yashiriladi; qator toʻlovlar
--     tarixi uchun qoladi, qayta ulashilganda yana ochiladi). Xonadon doiradan chiqib qayta
--     qoʻshilsa, eski ulashishlar koʻrinmaydi: faqat `shared_at >= joined_at` boʻlganlari.
--   * `circle_utility_payments` — doiradagi boshqa xonadon (B) shu xizmatning bir oyini toʻladi.
--     Toʻlov B ledgerida oddiy `expense` (internal/ledger orqali, B tanlagan hisob va toifa,
--     standart — "Ota-onaga yordam", B birinchi marta toʻlaganda ochiladi: pastda,
--     `app_parents_help_category`), bu jadvalda esa doira darajasidagi yozuv: qaysi xizmat,
--     qaysi oy (`period`, oyning 1-kuni), summa, valyuta, izoh va B xarajatiga havola. A ledgeriga
--     hech narsa yozilmaydi (A pul sarflamadi).
--   * A tasdiqlaydi yoki rad etadi (xabardorlik, doira oʻtkazmalari kabi). Tasdiqlangan toʻlov
--     shu oy hisobini A da "toʻlangan" qiladi: holatda va eslatmalarda.
--   * B xarajatni oʻchirsa, doiradagi yozuv ham oʻchadi (ON DELETE CASCADE): pul toʻlanmagan
--     boʻlsa, daʼvo ham yoʻq. Xarajat summasi keyin tuzatilsa, yozuv oʻzgarmaydi.
--   * Xabarlar (A ga tasdiqlash soʻrovi, B ga rad etilgani) boshqa xonadon aʼzolariga boradi,
--     shuning uchun faqat tizim qadamida navbatga qoʻyiladi.

-- ── Ulashilgan xizmatlar ────────────────────────────────────────────────────
CREATE TABLE circle_shared_services (
  id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  circle_id     BIGINT NOT NULL REFERENCES circles(id) ON DELETE CASCADE,
  household_id  BIGINT NOT NULL,      -- xizmat egasi (A)
  service_id    BIGINT NOT NULL,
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
  payer_household_id    BIGINT NOT NULL,   -- B: toʻlagan xonadon
  period                DATE NOT NULL CHECK (EXTRACT(DAY FROM period) = 1),   -- qaysi oy hisobi
  paid_on               DATE NOT NULL,     -- B pulni qachon toʻlagan (B vaqt mintaqasida)
  amount_minor          BIGINT NOT NULL CHECK (amount_minor > 0 AND amount_minor <= 10000000000000),
  currency              TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  note                  TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
  transaction_id        BIGINT NOT NULL,   -- B ledgeridagi xarajat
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
CREATE INDEX circle_utility_payments_pending_idx ON circle_utility_payments (service_household_id)
  WHERE confirm_status = 'pending';
CREATE INDEX circle_utility_payments_transaction_idx ON circle_utility_payments (transaction_id);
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
GRANT INSERT (circle_id, household_id, service_id, shared_by) ON circle_shared_services TO rozgor_app;
GRANT UPDATE (shared_by, shared_at, unshared_at) ON circle_shared_services TO rozgor_app;

-- Toʻlov: doiradagilar koʻradi; A ning ledgerini oʻqiydiganlar (viewer, proxy ham) faqat oʻz
-- xizmatlariga kelgan toʻlovlarni koʻradi — holatdagi "doiradan toʻlangan" yigʻindisi uchun.
-- Yozadi — toʻlovchi xonadon nomidan (oʻzi boshqaradigan xonadon); hal qiladi — A.
-- Oʻchirish yoʻq: B xarajatini oʻchirsa, yozuv kaskad bilan ketadi.
ALTER TABLE circle_utility_payments ENABLE ROW LEVEL SECURITY;
CREATE POLICY circle_utility_payments_select ON circle_utility_payments FOR SELECT TO rozgor_app
  USING (circle_id IN (SELECT app_circle_ids())
         OR service_household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY circle_utility_payments_insert ON circle_utility_payments FOR INSERT TO rozgor_app
  WITH CHECK (circle_id IN (SELECT app_circle_ids())
              AND payer_household_id IN (SELECT app_manage_household_ids())
              AND created_by = app_user_id());
CREATE POLICY circle_utility_payments_update ON circle_utility_payments FOR UPDATE TO rozgor_app
  USING (circle_id IN (SELECT app_circle_ids()) AND service_household_id IN (SELECT app_manage_household_ids()))
  WITH CHECK (circle_id IN (SELECT app_circle_ids()) AND service_household_id IN (SELECT app_manage_household_ids()));
GRANT SELECT ON circle_utility_payments TO rozgor_app;
GRANT INSERT (share_id, circle_id, service_household_id, service_id, payer_household_id, period, paid_on,
              amount_minor, currency, note, transaction_id, client_id, created_by) ON circle_utility_payments TO rozgor_app;
GRANT UPDATE (confirm_status, confirm_decided_at) ON circle_utility_payments TO rozgor_app;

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
