-- Roʻzgʻor 0009: gap — navbatli jamgʻarma (oila doirasida).
--
-- Gap: doiradagi bir nechta xonadon belgilangan badal va davr (oylik yoki haftalik) boʻyicha
-- kelishadi; har navbatda toʻlovchi xonadonlar badalni navbatdagi xonadonga beradi, hamma bir
-- martadan olgach gap tugaydi.
--
-- Model — 0006 dagi umumiy ish mexanizmining davomi, alohida "gap ledgeri" yoʻq:
--   * Gap — `circle_pots` qatori, `kind = 'gap'` (nomi, valyutasi, izohi, boshlanishi, kim
--     ochgani, yopilgani shu yerda). Ishtirokchi xonadonlar — `circle_pot_members` (ulush 1:
--     gapda xarajat yoʻq, ulush faqat shakl uchun).
--   * `circle_gaps` — gapning oʻz sozlamalari: bir toʻlovchining bir navbatdagi badali, davr va
--     eslatma necha kun oldin borishi. Badal, davr va boshlanish sanasi ochilgandan keyin
--     oʻzgarmaydi (tenglik buzilmasin).
--   * `circle_gap_rounds` — navbatlar: k-navbatning oluvchisi va muddati. 1-navbat muddati —
--     `circle_pots.starts_on`; oylik gapda har oy shu kuni (kun 1–28), haftalikda har 7 kunda.
--     Har xonadon bir marta oladi. Navbat oʻzgarishi faqat kelgusi navbatlarga taʼsir qiladi:
--     ilova muddati kelmagan va toʻlovi yoʻq navbatlarni oʻchirib, yangi tartibda qayta yozadi;
--     toʻlovi bor navbatni oʻchirishga baza yoʻl qoʻymaydi (toʻlovdan navbatga tashqi kalit).
--   * Toʻlov — oddiy `circle_pot_entries` oʻtkazmasi (`transfer`), `gap_round` bilan: toʻlovchi
--     xonadondan navbat oluvchisiga, summasi — badal. Tasdiqlash, rad etish, tuzatish, oʻchirish
--     va xabarlar — umumiy ishdagidek. Xonadon ledgeriga yozilmaydi (`record` yoʻq): badal xarajat
--     emas, navbatda olingan pul daromad emas (qarz qoidasidagidek). Baza tekshiradi:
--     toʻlov aynan shu navbat oluvchisiga (tashqi kalit), gap ishiga faqat navbat toʻlovi va
--     faqat badal summasida (trigger), bir xonadonning bir navbatda bittadan ortiq rad etilmagan
--     toʻlovi yoʻq (noyob indeks). Rad etilgan toʻlov tarixda qoladi, oʻrniga yangisi yoziladi.
--   * Navbat oluvchisi oʻzi oʻziga badal bermaydi: navbatda n − 1 toʻlovchi, oluvchi jami
--     badal × (n − 1) oladi. Gapning umumiy ish holatlari (yuborgan − olgan) gap tugaganda nolga
--     qaytadi; oraliqda ular "kim kimga qarzdor" emas, shuning uchun gap bosh sahifadagi doira
--     holatlariga kirmaydi.
--   * Ochiq gap navbatidagi xonadon doiradan chiqa olmaydi (avval gap yopiladi). Tugamagan gap
--     faqat hech bir navbatga toʻlov yozilmagan boʻlsa yopiladi (bekor qilish) — aks holda erta
--     olganlarning majburiyati yoʻqolib ketardi.
--   * Hech narsa oʻzi yozilmaydi: eslatmalar (`circle_gap_due`) faqat eslatadi, "navbat toʻliq
--     yigʻildi" xabari (`circle_gap_paid`) faqat xabar beradi.
--
-- Maxfiylik 0006 dagidek: gapda faqat xonadonlarning doiradagi nomi (label) va gap yozuvlari
-- koʻrinadi; xonadon jadvallarining RLS siyosatlari oʻzgarmaydi.

ALTER TABLE circle_pots DROP CONSTRAINT circle_pots_kind_check;
ALTER TABLE circle_pots ADD CONSTRAINT circle_pots_kind_check CHECK (kind IN ('event', 'fund', 'gap'));

CREATE TABLE circle_gaps (
  pot_id              BIGINT PRIMARY KEY,
  circle_id           BIGINT NOT NULL,
  -- 10^13 = bitta yozuvning chegarasi; gapning jami (badal × n × (n − 1)) ilovada 9·10^13 bilan cheklanadi.
  contribution_minor  BIGINT NOT NULL CHECK (contribution_minor > 0 AND contribution_minor <= 10000000000000),
  period              TEXT NOT NULL CHECK (period IN ('monthly', 'weekly')),
  remind_days_before  INT NOT NULL DEFAULT 3 CHECK (remind_days_before BETWEEN 0 AND 14),
  FOREIGN KEY (pot_id, circle_id) REFERENCES circle_pots (id, circle_id) ON DELETE CASCADE
);

CREATE INDEX circle_gaps_circle_idx ON circle_gaps (circle_id);

CREATE TABLE circle_gap_rounds (
  pot_id        BIGINT NOT NULL REFERENCES circle_gaps (pot_id) ON DELETE CASCADE,
  circle_id     BIGINT NOT NULL,
  round_no      INT NOT NULL CHECK (round_no BETWEEN 1 AND 30),
  household_id  BIGINT NOT NULL,   -- shu navbatning oluvchisi
  due_on        DATE NOT NULL,
  PRIMARY KEY (pot_id, round_no),
  UNIQUE (pot_id, household_id),
  UNIQUE (pot_id, round_no, household_id),
  FOREIGN KEY (pot_id, circle_id)    REFERENCES circle_pots (id, circle_id) ON DELETE CASCADE,
  FOREIGN KEY (pot_id, household_id) REFERENCES circle_pot_members (pot_id, household_id)
);

-- Rejalashtirgich eslatmalari muddat boʻyicha qidiradi.
CREATE INDEX circle_gap_rounds_due_idx ON circle_gap_rounds (due_on);

ALTER TABLE circle_pot_entries ADD COLUMN gap_round INT;
ALTER TABLE circle_pot_entries
  ADD CONSTRAINT circle_pot_entries_gap_shape
    CHECK (gap_round IS NULL OR (kind = 'transfer' AND to_household_id IS NOT NULL)),
  ADD CONSTRAINT circle_pot_entries_gap_round_fk
    FOREIGN KEY (pot_id, gap_round, to_household_id) REFERENCES circle_gap_rounds (pot_id, round_no, household_id);

CREATE UNIQUE INDEX circle_pot_entries_gap_payment_uq ON circle_pot_entries (pot_id, gap_round, from_household_id)
  WHERE gap_round IS NOT NULL AND confirm_status <> 'rejected';

-- Gap ishiga faqat navbat toʻlovi va faqat badal summasida yoziladi (ilova ham tekshiradi; bu
-- ishga tushsa — ilova kodida xato). Faqat shu ishning badalini oʻqiydi.
CREATE FUNCTION circle_pot_entries_gap_guard() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp
AS $$
DECLARE
  contribution BIGINT;
BEGIN
  SELECT g.contribution_minor INTO contribution FROM circle_gaps g WHERE g.pot_id = NEW.pot_id;
  IF FOUND AND (NEW.gap_round IS NULL OR NEW.amount_minor <> contribution) THEN
    RAISE EXCEPTION 'a gap takes only round payments of its contribution'
      USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$;

CREATE TRIGGER circle_pot_entries_gap_guard BEFORE INSERT OR UPDATE OF amount_minor, gap_round ON circle_pot_entries
  FOR EACH ROW EXECUTE FUNCTION circle_pot_entries_gap_guard();

-- ── RLS va ruxsatlar ────────────────────────────────────────────────────────
-- Umumiy ishlar kabi: doiradagilar koʻradi; yaratadi — gapni ochgan xonadon nomidan; sozlama va
-- navbatni oʻzgartiradi — ochgan xonadon yoki doira admini.
ALTER TABLE circle_gaps ENABLE ROW LEVEL SECURITY;
CREATE POLICY circle_gaps_select ON circle_gaps FOR SELECT TO rozgor_app
  USING (circle_id IN (SELECT app_circle_ids()));
CREATE POLICY circle_gaps_insert ON circle_gaps FOR INSERT TO rozgor_app
  WITH CHECK (circle_id IN (SELECT app_circle_ids())
              AND pot_id IN (SELECT id FROM circle_pots
                             WHERE kind = 'gap' AND created_by_household IN (SELECT app_manage_household_ids())));
CREATE POLICY circle_gaps_update ON circle_gaps FOR UPDATE TO rozgor_app
  USING (pot_id IN (SELECT id FROM circle_pots
                    WHERE circle_id IN (SELECT app_admin_circle_ids())
                       OR created_by_household IN (SELECT app_manage_household_ids())))
  WITH CHECK (circle_id IN (SELECT app_circle_ids()));
GRANT SELECT ON circle_gaps TO rozgor_app;
GRANT INSERT (pot_id, circle_id, contribution_minor, period, remind_days_before) ON circle_gaps TO rozgor_app;
GRANT UPDATE (remind_days_before) ON circle_gaps TO rozgor_app;

ALTER TABLE circle_gap_rounds ENABLE ROW LEVEL SECURITY;
CREATE POLICY circle_gap_rounds_select ON circle_gap_rounds FOR SELECT TO rozgor_app
  USING (circle_id IN (SELECT app_circle_ids()));
CREATE POLICY circle_gap_rounds_write ON circle_gap_rounds FOR ALL TO rozgor_app
  USING (pot_id IN (SELECT id FROM circle_pots
                    WHERE circle_id IN (SELECT app_admin_circle_ids())
                       OR created_by_household IN (SELECT app_manage_household_ids())))
  WITH CHECK (circle_id IN (SELECT app_circle_ids())
              AND pot_id IN (SELECT id FROM circle_pots
                             WHERE circle_id IN (SELECT app_admin_circle_ids())
                                OR created_by_household IN (SELECT app_manage_household_ids())));
GRANT SELECT, INSERT, DELETE ON circle_gap_rounds TO rozgor_app;

-- Toʻlov yozuvi navbat raqamini oladi (keyin oʻzgarmaydi: UPDATE huquqi yoʻq).
GRANT INSERT (gap_round) ON circle_pot_entries TO rozgor_app;

-- Gap xabarlari (eslatma — rejalashtirgich, "navbat yigʻildi" — tasdiqlash tranzaksiyasining tor
-- tizim qadami) 0006 dagi doira xabarlari kabi faqat tizim yoʻlida navbatga qoʻyiladi.
