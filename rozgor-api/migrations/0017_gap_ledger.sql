-- Roʻzgʻor 0017: gap toʻlovi xonadon ledgerida — ixtiyoriy, oʻz hisoblari orasidagi oʻtkazma sifatida.
--
-- Model:
--   * Badal xarajat emas, navbatda olingan pul daromad emas (0009 dagi qoida oʻzgarmaydi): gap
--     toʻlovi hech qachon `expense` yoki `income` boʻlib yozilmaydi.
--   * Xohlagan xonadon uchun gap — oʻz hisobi: «Gap: nom» (turi `other`, gap valyutasida). Toʻlov
--     `record` bilan yozilsa — badal tanlangan hisobdan shu hisobga oddiy `transfer`; tasdiqlash
--     `gapRecord` bilan bajarilsa — olingan summa shu hisobdan tanlangan hisobga. Hisob qoldigʻi —
--     xonadonning gapdagi holati (musbat: bergani olganidan koʻp), hamma toʻlov yozilsa gap
--     tugaganda nol. Alohida "gap ledgeri" yoʻq: amallarni faqat `internal/ledger` yozadi.
--   * `circle_gap_accounts` — xonadon va gap juftiga bitta hisob. Hisob shu xonadonda birinchi
--     shunday yozuvda ochiladi (ilova, gap ishining qulfi ostida); keyin oddiy hisob: nomini
--     oʻzgartirish va arxivlash xonadon ishi, arxivlangan gap hisobiga ilova yozmaydi.
--   * Bogʻlanish yoʻq: gap yozuvi keyin tuzatilsa, rad etilsa yoki oʻchirilsa, ledgerdagi oʻtkazma
--     oʻzgarmaydi — umumiy ishdagi `record` kabi, uni xonadon oʻzi tuzatadi.
--
-- Maxfiylik: jadval xonadonniki (tenant). Uni faqat shu xonadonning ledgerini oʻqiydiganlar
-- koʻradi; doiradagi boshqa xonadonlar bu hisob borligini ham bilmaydi. Doira siyosatlari
-- oʻzgarmaydi.

CREATE TABLE circle_gap_accounts (
  household_id  BIGINT NOT NULL REFERENCES households (id) ON DELETE CASCADE,
  pot_id        BIGINT NOT NULL REFERENCES circle_gaps (pot_id) ON DELETE CASCADE,
  account_id    BIGINT NOT NULL UNIQUE,
  created_by    BIGINT NOT NULL,  -- aʼzolik (memberships.id)
  created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (household_id, pot_id),
  FOREIGN KEY (account_id, household_id) REFERENCES accounts (id, household_id),
  FOREIGN KEY (created_by, household_id) REFERENCES memberships (id, household_id)
);

CREATE INDEX circle_gap_accounts_pot_idx ON circle_gap_accounts (pot_id);

ALTER TABLE circle_gap_accounts ENABLE ROW LEVEL SECURITY;
CREATE POLICY circle_gap_accounts_select ON circle_gap_accounts FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY circle_gap_accounts_insert ON circle_gap_accounts FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_manage_household_ids())
              AND created_by IN (SELECT app_member_ids()));
GRANT SELECT ON circle_gap_accounts TO rozgor_app;
GRANT INSERT (household_id, pot_id, account_id, created_by) ON circle_gap_accounts TO rozgor_app;
