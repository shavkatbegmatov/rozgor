-- Roʻzgʻor 0006: oila doirasi (bir nechta xonadon), umumiy ishlar, toʻyona daftari.
--
-- Maxfiylik qoidasi: doira xonadonlarning ICHKI maʼlumotini (hisob, amal, qarz) hech qachon
-- koʻrsatmaydi. Doirada faqat doiraning oʻz jadvallari koʻrinadi: aʼzo xonadonlar roʻyxati
-- (nomi bilan) va umumiy ishlar. Xonadon jadvallarining RLS siyosatlari oʻzgarmaydi.
--
-- Model:
--   * `circles` — doira: xonadonlar ittifoqi (masalan aka-uka oilalari va ota-ona).
--   * `circle_households` — doiradagi xonadonlar. Doira nomidan faqat xonadonning owner/adult
--     aʼzolari harakat qiladi va uni koʻradi.
--   * `circle_pots` — umumiy ish: tadbir (toʻy, maʼraka, safar) yoki jamgʻarma (ota-onaga yordam).
--     Ishtirokchi xonadonlar va ularning ulushi (weight) `circle_pot_members`da.
--   * `circle_pot_entries` — yozuvlar:
--       expense  — xonadon umumiy ish uchun pul sarfladi (from_household toʻladi);
--       transfer — bir xonadon boshqasiga pul berdi (hisob-kitob yoki jamgʻarmaga badal).
--     Har xonadonning holati = toʻlagani + bergani − olgani − oʻz ulushi. Musbat — boshqalar
--     unga qarzdor; manfiy — u qarzdor. Yigʻindi har doim nol.
--   * Oʻtkazmani qabul qiluvchi xonadon tasdiqlaydi (xuddi xonadon ichidagi tasdiqlash kabi:
--     xabardorlik; rad etilsa yozuvni kiritgan tomon tuzatadi).
--   * `gift_records` — toʻyona daftari (xonadon ichida): kimga qancha berdik, bizga kim qancha
--     bergan. Doiraga bogʻliq emas.

-- ── Doiralar ────────────────────────────────────────────────────────────────
CREATE TABLE circles (
  id           BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  name         TEXT NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 80),
  created_by   BIGINT NOT NULL REFERENCES users(id),
  created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
  archived_at  TIMESTAMPTZ
);

CREATE TRIGGER circles_set_updated_at BEFORE UPDATE ON circles
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE circle_households (
  circle_id     BIGINT NOT NULL REFERENCES circles(id) ON DELETE CASCADE,
  household_id  BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  label         TEXT NOT NULL CHECK (char_length(btrim(label)) BETWEEN 1 AND 80),  -- doiradagi nomi
  is_admin      BOOLEAN NOT NULL DEFAULT false,
  joined_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  left_at       TIMESTAMPTZ,
  PRIMARY KEY (circle_id, household_id)
);

CREATE INDEX circle_households_household_idx ON circle_households (household_id) WHERE left_at IS NULL;

-- Foydalanuvchi doira nomidan harakat qila oladigan xonadonlari va shular orqali koʻradigan doiralari.
CREATE FUNCTION app_circle_ids() RETURNS SETOF BIGINT
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  SELECT ch.circle_id FROM circle_households ch
  WHERE ch.left_at IS NULL
    AND ch.household_id IN (
      SELECT household_id FROM memberships
      WHERE user_id = app_user_id() AND left_at IS NULL AND role IN ('owner', 'adult'))
$$;

CREATE FUNCTION app_admin_circle_ids() RETURNS SETOF BIGINT
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  SELECT ch.circle_id FROM circle_households ch
  WHERE ch.left_at IS NULL AND ch.is_admin
    AND ch.household_id IN (
      SELECT household_id FROM memberships
      WHERE user_id = app_user_id() AND left_at IS NULL AND role = 'owner')
$$;

-- Ilova roli uchun himoya (RLS ustunlarni ajrata olmaydi): admin belgisini faqat doira admini
-- oʻzgartiradi — oʻz xonadonining boshligʻi faqat nomini oʻzgartira va chiqib keta oladi; chiqib
-- ketgan xonadon qaytarilmaydi (qayta qoʻshilish faqat taklif orqali, oʻz roziligi bilan).
CREATE FUNCTION circle_households_guard() RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  IF current_user = 'rozgor_app' THEN
    IF NEW.is_admin IS DISTINCT FROM OLD.is_admin
       AND OLD.circle_id NOT IN (SELECT app_admin_circle_ids()) THEN
      RAISE EXCEPTION 'only a circle admin changes the admin flag'
        USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF OLD.left_at IS NOT NULL AND NEW.left_at IS NULL THEN
      RAISE EXCEPTION 'a household rejoins a circle only by invite'
        USING ERRCODE = 'insufficient_privilege';
    END IF;
  END IF;
  RETURN NEW;
END $$;

CREATE TRIGGER circle_households_guard BEFORE UPDATE ON circle_households
  FOR EACH ROW EXECUTE FUNCTION circle_households_guard();

-- Doiraga taklif: token faqat yaratilganda koʻrinadi, bazada sha256.
CREATE TABLE circle_invites (
  id            BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  circle_id     BIGINT NOT NULL REFERENCES circles(id) ON DELETE CASCADE,
  token_hash    BYTEA NOT NULL UNIQUE,
  created_by    BIGINT NOT NULL REFERENCES users(id),
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  expires_at    TIMESTAMPTZ NOT NULL,
  max_uses      INT NOT NULL DEFAULT 1 CHECK (max_uses BETWEEN 1 AND 20),
  used_count    INT NOT NULL DEFAULT 0 CHECK (used_count >= 0),
  revoked_at    TIMESTAMPTZ,
  CHECK (used_count <= max_uses)
);

CREATE INDEX circle_invites_circle_idx ON circle_invites (circle_id);

-- ── Umumiy ishlar ───────────────────────────────────────────────────────────
CREATE TABLE circle_pots (
  id                      BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  circle_id               BIGINT NOT NULL REFERENCES circles(id) ON DELETE CASCADE,
  kind                    TEXT NOT NULL CHECK (kind IN ('event', 'fund')),
  title                   TEXT NOT NULL CHECK (char_length(btrim(title)) BETWEEN 1 AND 80),
  currency                TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  note                    TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
  custodian_household_id  BIGINT,          -- jamgʻarmani kim saqlaydi (fund); tadbirda NULL
  monthly_minor           BIGINT CHECK (monthly_minor > 0),  -- jamgʻarmaga bir ulush uchun oylik badal
  starts_on               DATE NOT NULL DEFAULT CURRENT_DATE,
  created_by_household    BIGINT NOT NULL,
  created_by              BIGINT NOT NULL REFERENCES users(id),
  created_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at              TIMESTAMPTZ NOT NULL DEFAULT now(),
  closed_at               TIMESTAMPTZ,
  UNIQUE (id, circle_id),
  UNIQUE (id, currency),
  FOREIGN KEY (circle_id, custodian_household_id) REFERENCES circle_households (circle_id, household_id),
  FOREIGN KEY (circle_id, created_by_household)   REFERENCES circle_households (circle_id, household_id),
  CHECK (kind = 'fund' OR (custodian_household_id IS NULL AND monthly_minor IS NULL))
);

CREATE INDEX circle_pots_circle_idx ON circle_pots (circle_id);
CREATE TRIGGER circle_pots_set_updated_at BEFORE UPDATE ON circle_pots
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE circle_pot_members (
  pot_id        BIGINT NOT NULL,
  circle_id     BIGINT NOT NULL,
  household_id  BIGINT NOT NULL,
  weight        INT NOT NULL DEFAULT 1 CHECK (weight BETWEEN 0 AND 1000),  -- ulush; 0 = xarajatga sherik emas
  PRIMARY KEY (pot_id, household_id),
  FOREIGN KEY (pot_id, circle_id)       REFERENCES circle_pots (id, circle_id) ON DELETE CASCADE,
  FOREIGN KEY (circle_id, household_id) REFERENCES circle_households (circle_id, household_id)
);

CREATE TABLE circle_pot_entries (
  id                   BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  pot_id               BIGINT NOT NULL,
  circle_id            BIGINT NOT NULL,
  kind                 TEXT NOT NULL CHECK (kind IN ('expense', 'transfer')),
  from_household_id    BIGINT NOT NULL,     -- expense: kim toʻladi; transfer: kim berdi
  to_household_id      BIGINT,              -- faqat transfer: kim oldi
  amount_minor         BIGINT NOT NULL CHECK (amount_minor > 0 AND amount_minor <= 10000000000000),
  currency             TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  occurred_on          DATE NOT NULL DEFAULT CURRENT_DATE,
  note                 TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
  confirm_status       TEXT NOT NULL DEFAULT 'none'
                       CHECK (confirm_status IN ('none', 'pending', 'confirmed', 'rejected')),
  confirm_decided_at   TIMESTAMPTZ,
  client_id            UUID,
  created_by           BIGINT NOT NULL REFERENCES users(id),
  created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (pot_id, circle_id)            REFERENCES circle_pots (id, circle_id) ON DELETE CASCADE,
  FOREIGN KEY (pot_id, currency)             REFERENCES circle_pots (id, currency),
  FOREIGN KEY (pot_id, from_household_id)    REFERENCES circle_pot_members (pot_id, household_id),
  FOREIGN KEY (pot_id, to_household_id)      REFERENCES circle_pot_members (pot_id, household_id),
  CHECK (CASE kind
    WHEN 'expense'  THEN to_household_id IS NULL AND confirm_status = 'none'
    ELSE to_household_id IS NOT NULL AND to_household_id <> from_household_id
         AND confirm_status <> 'none'
  END)
);

CREATE INDEX circle_pot_entries_pot_idx ON circle_pot_entries (pot_id, occurred_on DESC, id DESC);
CREATE UNIQUE INDEX circle_pot_entries_client_uq ON circle_pot_entries (pot_id, created_by, client_id)
  WHERE client_id IS NOT NULL;
-- Bosh sahifa har ochilganda "tasdigʻimni kutayotgan oʻtkazmalar" soʻraladi.
CREATE INDEX circle_pot_entries_pending_idx ON circle_pot_entries (to_household_id)
  WHERE confirm_status = 'pending';
CREATE TRIGGER circle_pot_entries_set_updated_at BEFORE UPDATE ON circle_pot_entries
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Oʻtkazmani faqat qabul qiluvchi xonadonning owner/adult aʼzosi hal qiladi.
CREATE FUNCTION app_decide_pot_transfer(p_entry BIGINT, p_accept BOOLEAN, p_version TIMESTAMPTZ DEFAULT NULL)
RETURNS TEXT
LANGUAGE sql SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  UPDATE circle_pot_entries
  SET confirm_status = CASE WHEN p_accept THEN 'confirmed' ELSE 'rejected' END,
      confirm_decided_at = now()
  WHERE id = p_entry AND kind = 'transfer' AND confirm_status = 'pending'
    AND (p_version IS NULL OR updated_at = p_version)
    AND to_household_id IN (
      SELECT household_id FROM memberships
      WHERE user_id = app_user_id() AND left_at IS NULL AND role IN ('owner', 'adult'))
  RETURNING confirm_status
$$;

-- Ilova roli holatni faqat `pending`ga qaytara oladi (yozuv tahrirlanganda); qarorni funksiya beradi.
-- Oʻtkazmaning summasi yoki qabul qiluvchisi oʻzgarsa, holat `pending` boʻlishi shart — aks holda
-- beruvchi tasdiqlangan oʻtkazmaning summasini qabul qiluvchi bilmagan holda oʻzgartirib qoʻyardi.
CREATE FUNCTION circle_pot_entries_guard_confirmation() RETURNS trigger
LANGUAGE plpgsql
AS $$
BEGIN
  IF current_user <> 'rozgor_app' THEN
    RETURN NEW;
  END IF;
  IF NEW.confirm_status IN ('confirmed', 'rejected')
     AND (TG_OP = 'INSERT' OR OLD.confirm_status IS DISTINCT FROM NEW.confirm_status) THEN
    RAISE EXCEPTION 'a pot transfer is decided only by the receiving household'
      USING ERRCODE = 'insufficient_privilege';
  END IF;
  IF TG_OP = 'UPDATE' AND NEW.kind = 'transfer' AND NEW.confirm_status <> 'pending'
     AND (NEW.amount_minor IS DISTINCT FROM OLD.amount_minor
          OR NEW.to_household_id IS DISTINCT FROM OLD.to_household_id) THEN
    RAISE EXCEPTION 'a changed pot transfer must be confirmed again'
      USING ERRCODE = 'insufficient_privilege';
  END IF;
  RETURN NEW;
END $$;

CREATE TRIGGER circle_pot_entries_guard_confirmation BEFORE INSERT OR UPDATE ON circle_pot_entries
  FOR EACH ROW EXECUTE FUNCTION circle_pot_entries_guard_confirmation();

-- ── Toʻyona daftari (xonadon ichida) ────────────────────────────────────────
CREATE TABLE gift_records (
  id               BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id     BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  direction        TEXT NOT NULL CHECK (direction IN ('given', 'received')),
  counterparty_id  BIGINT NOT NULL,
  occasion         TEXT NOT NULL DEFAULT '' CHECK (char_length(occasion) <= 120),
  occurred_on      DATE NOT NULL,
  -- 10^12 (10 mlrd soʻm): 5000 yozuvning yigʻindisi ham JavaScript'da aniq butun son boʻlib qoladi.
  amount_minor     BIGINT NOT NULL CHECK (amount_minor > 0 AND amount_minor <= 1000000000000),
  currency         TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  note             TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
  transaction_id   BIGINT,              -- shu toʻyona yozilgan xarajat yoki daromad amali (ixtiyoriy)
  client_id        UUID,                -- mijoz bergan kalit: takroriy yuborishdan himoya
  created_by       BIGINT NOT NULL,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (counterparty_id, household_id) REFERENCES counterparties (id, household_id),
  FOREIGN KEY (transaction_id, household_id)  REFERENCES transactions (id, household_id) ON DELETE SET NULL (transaction_id),
  FOREIGN KEY (created_by, household_id)      REFERENCES memberships (id, household_id)
);

CREATE INDEX gift_records_household_idx ON gift_records (household_id, occurred_on DESC);
CREATE INDEX gift_records_counterparty_idx ON gift_records (counterparty_id);
CREATE UNIQUE INDEX gift_records_client_uq ON gift_records (household_id, created_by, client_id)
  WHERE client_id IS NOT NULL;
CREATE TRIGGER gift_records_set_updated_at BEFORE UPDATE ON gift_records
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- ── RLS va ruxsatlar ────────────────────────────────────────────────────────
-- Doira: aʼzo xonadonlarning owner/adult aʼzolari koʻradi; boshqaruv — admin xonadon boshligʻi.
-- Yaratish va qoʻshilish — tizim yoʻlida (aniq tekshiruvlar bilan).
ALTER TABLE circles ENABLE ROW LEVEL SECURITY;
CREATE POLICY circles_select ON circles FOR SELECT TO rozgor_app
  USING (id IN (SELECT app_circle_ids()));
CREATE POLICY circles_update ON circles FOR UPDATE TO rozgor_app
  USING (id IN (SELECT app_admin_circle_ids()))
  WITH CHECK (id IN (SELECT app_admin_circle_ids()));
GRANT SELECT ON circles TO rozgor_app;
GRANT UPDATE (name, archived_at) ON circles TO rozgor_app;

ALTER TABLE circle_households ENABLE ROW LEVEL SECURITY;
CREATE POLICY circle_households_select ON circle_households FOR SELECT TO rozgor_app
  USING (circle_id IN (SELECT app_circle_ids()));
-- Oʻz xonadonining nomini oʻzgartirish va chiqib ketish — shu xonadonning boshligʻi;
-- boshqa xonadonni chiqarish yoki admin qilish — doira admini.
CREATE POLICY circle_households_update ON circle_households FOR UPDATE TO rozgor_app
  USING (circle_id IN (SELECT app_admin_circle_ids())
         OR household_id IN (SELECT app_owned_household_ids()))
  WITH CHECK (circle_id IN (SELECT app_admin_circle_ids())
              OR household_id IN (SELECT app_owned_household_ids()));
GRANT SELECT ON circle_households TO rozgor_app;
GRANT UPDATE (label, is_admin, left_at) ON circle_households TO rozgor_app;

ALTER TABLE circle_invites ENABLE ROW LEVEL SECURITY;
CREATE POLICY circle_invites_select ON circle_invites FOR SELECT TO rozgor_app
  USING (circle_id IN (SELECT app_admin_circle_ids()));
CREATE POLICY circle_invites_insert ON circle_invites FOR INSERT TO rozgor_app
  WITH CHECK (circle_id IN (SELECT app_admin_circle_ids()) AND created_by = app_user_id());
CREATE POLICY circle_invites_update ON circle_invites FOR UPDATE TO rozgor_app
  USING (circle_id IN (SELECT app_admin_circle_ids()))
  WITH CHECK (circle_id IN (SELECT app_admin_circle_ids()));
GRANT SELECT (id, circle_id, created_by, created_at, expires_at, max_uses, used_count, revoked_at)
  ON circle_invites TO rozgor_app;
GRANT INSERT (circle_id, token_hash, created_by, expires_at, max_uses) ON circle_invites TO rozgor_app;
GRANT UPDATE (revoked_at) ON circle_invites TO rozgor_app;

-- Umumiy ishlar: doiradagilar koʻradi; yaratadi — doiradagi xonadon nomidan (oʻzi boshqaradigan
-- xonadon); tahrirlaydi va yopadi — yaratgan xonadon yoki doira admini.
ALTER TABLE circle_pots ENABLE ROW LEVEL SECURITY;
CREATE POLICY circle_pots_select ON circle_pots FOR SELECT TO rozgor_app
  USING (circle_id IN (SELECT app_circle_ids()));
CREATE POLICY circle_pots_insert ON circle_pots FOR INSERT TO rozgor_app
  WITH CHECK (circle_id IN (SELECT app_circle_ids())
              AND created_by_household IN (SELECT app_manage_household_ids())
              AND created_by = app_user_id());
CREATE POLICY circle_pots_update ON circle_pots FOR UPDATE TO rozgor_app
  USING (circle_id IN (SELECT app_admin_circle_ids())
         OR created_by_household IN (SELECT app_manage_household_ids()))
  WITH CHECK (circle_id IN (SELECT app_circle_ids()));
GRANT SELECT ON circle_pots TO rozgor_app;
GRANT INSERT (circle_id, kind, title, currency, note, custodian_household_id, monthly_minor, starts_on,
              created_by_household, created_by) ON circle_pots TO rozgor_app;
GRANT UPDATE (title, note, custodian_household_id, monthly_minor, closed_at) ON circle_pots TO rozgor_app;

ALTER TABLE circle_pot_members ENABLE ROW LEVEL SECURITY;
CREATE POLICY circle_pot_members_select ON circle_pot_members FOR SELECT TO rozgor_app
  USING (circle_id IN (SELECT app_circle_ids()));
CREATE POLICY circle_pot_members_write ON circle_pot_members FOR ALL TO rozgor_app
  USING (pot_id IN (SELECT id FROM circle_pots
                    WHERE circle_id IN (SELECT app_admin_circle_ids())
                       OR created_by_household IN (SELECT app_manage_household_ids())))
  WITH CHECK (circle_id IN (SELECT app_circle_ids())
              AND pot_id IN (SELECT id FROM circle_pots
                             WHERE circle_id IN (SELECT app_admin_circle_ids())
                                OR created_by_household IN (SELECT app_manage_household_ids())));
GRANT SELECT, INSERT, DELETE ON circle_pot_members TO rozgor_app;
GRANT UPDATE (weight) ON circle_pot_members TO rozgor_app;

-- Yozuv: faqat oʻz xonadoni nomidan (oʻzi toʻlagan xarajat yoki oʻzi bergan pul);
-- tahrirlash va oʻchirish — oʻsha xonadon.
ALTER TABLE circle_pot_entries ENABLE ROW LEVEL SECURITY;
CREATE POLICY circle_pot_entries_select ON circle_pot_entries FOR SELECT TO rozgor_app
  USING (circle_id IN (SELECT app_circle_ids()));
CREATE POLICY circle_pot_entries_insert ON circle_pot_entries FOR INSERT TO rozgor_app
  WITH CHECK (circle_id IN (SELECT app_circle_ids())
              AND from_household_id IN (SELECT app_manage_household_ids())
              AND created_by = app_user_id());
CREATE POLICY circle_pot_entries_update ON circle_pot_entries FOR UPDATE TO rozgor_app
  USING (circle_id IN (SELECT app_circle_ids())
         AND from_household_id IN (SELECT app_manage_household_ids()))
  WITH CHECK (circle_id IN (SELECT app_circle_ids())
              AND from_household_id IN (SELECT app_manage_household_ids()));
CREATE POLICY circle_pot_entries_delete ON circle_pot_entries FOR DELETE TO rozgor_app
  USING (circle_id IN (SELECT app_circle_ids())
         AND from_household_id IN (SELECT app_manage_household_ids()));
GRANT SELECT, DELETE ON circle_pot_entries TO rozgor_app;
GRANT INSERT (pot_id, circle_id, kind, from_household_id, to_household_id, amount_minor, currency,
              occurred_on, note, confirm_status, client_id, created_by) ON circle_pot_entries TO rozgor_app;
GRANT UPDATE (to_household_id, amount_minor, occurred_on, note, confirm_status, confirm_decided_at)
  ON circle_pot_entries TO rozgor_app;

-- Toʻyona daftari: xonadon ledgeri kabi.
ALTER TABLE gift_records ENABLE ROW LEVEL SECURITY;
CREATE POLICY gift_records_select ON gift_records FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY gift_records_insert ON gift_records FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_ledger_write_household_ids())
              AND created_by IN (SELECT app_member_ids()));
CREATE POLICY gift_records_update ON gift_records FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_ledger_write_household_ids()))
  WITH CHECK (household_id IN (SELECT app_ledger_write_household_ids()));
CREATE POLICY gift_records_delete ON gift_records FOR DELETE TO rozgor_app
  USING (household_id IN (SELECT app_ledger_write_household_ids()));
GRANT SELECT, DELETE ON gift_records TO rozgor_app;
GRANT INSERT (household_id, direction, counterparty_id, occasion, occurred_on, amount_minor, currency,
              note, transaction_id, client_id, created_by) ON gift_records TO rozgor_app;
GRANT UPDATE (direction, counterparty_id, occasion, occurred_on, amount_minor, currency, note, transaction_id)
  ON gift_records TO rozgor_app;

-- Doira xabarlari (yangi yozuv, tasdiqlash soʻrovi) ilova roli tomonidan boshqa xonadon
-- aʼzolariga yuboriladi, ular esa `app_visible_user_ids()`da yoʻq. Shuning uchun bu turlar
-- faqat tizim yoʻlida navbatga qoʻyiladi (siyosat oʻzgarmaydi).
