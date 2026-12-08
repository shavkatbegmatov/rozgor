-- Roʻzgʻor 0018: hisob qoldigʻining nazorat nuqtalari va tasdiq belgilari.
--
-- Model:
--   * Uzoq tarix kiritib boʻlingach, hech narsa tushib qolmaganini isbotlash: "shu paytda hisobda
--     shuncha pul bor edi". `account_checkpoints` — hisobning nazorat nuqtasi: vaqt (`at`) va
--     aytilgan qoldiq (`balance_minor`, hisob valyutasida, ishorali). Qoldiq `at`dan QATʼIY OLDINGI
--     hamma narsaga tegishli: ledgerdagi qoldiq — hisobning `occurred_at < at` boʻlgan amallari
--     yozuvlari yigʻindisi. Hisobda bir paytda bitta nuqta, koʻpi bilan 500 ta (ilova tekshiradi).
--   * Nuqtalar tarixni oraliqlarga boʻladi: `[oldingi.at, at)`, birinchisi — birinchi nuqtagacha
--     hammasi. Oraliqning ledgerdagi oʻzgarishi (amallar taʼsiri yigʻindisi) aytilgan oʻzgarishga
--     (shu qoldiq − oldingi qoldiq) teng boʻlsa — oraliqda hech narsa yetishmaydi. Oraliq
--     arifmetikasi oldingi oraliqlardagi xatoga bogʻliq emas.
--   * Tasdiqlash (`reconciled_at`, `reconciled_by`) faqat farq nol boʻlganda: oraliqdagi har amal
--     uchun `reconciled_entries`ga belgi yoziladi — amalning shu hisobga oʻsha paytdagi taʼsiri
--     (`amount_minor`) va vaqti (`occurred_at`). Bitta amal bitta hisobda bitta belgi oladi.
--   * Tasdiqlangan amal baribir oʻzgartiriladi va oʻchiriladi. Belgilarni yozish yoʻlida hech narsa
--     yangilamaydi: holat (`ok`, `changed`, `moved`, `deleted`, belgisiz) oʻqishda belgi bilan
--     amalning hozirgi taʼsiri va vaqtini solishtirib hisoblanadi. `ok` — taʼsiri belgidagidek va
--     amal belgini qoʻygan nuqtaning (`checkpoint_id`) oraligʻida; taʼsiri oʻsha, lekin oraliq
--     boshqa (vaqti oʻzgargan yoki oraliq chegarasi surilgan: yangi nuqta qoʻshilgan, oldingi nuqta
--     vaqti oʻzgargan) — `moved`; taʼsiri boshqa — `changed`. Amal oʻchirilsa belgisi iz
--     boʻlib qoladi (`transaction_id` NULL) — oraliq buzilgan koʻrinadi, toki qayta tasdiqlanmaguncha.
--   * Bu pul emas: `postings`ga tegmaydi, ledger summalari oʻzgarmaydi.
--
-- Izolyatsiya: `household_id` + RLS. Oʻqish — ledgerni oʻqiydiganlar (owner, adult, proxy,
-- viewer); yozish — hisoblarni boshqaradiganlar (owner, adult). Bola uchun siyosat yoʻq: u nuqta
-- va belgilarni koʻrmaydi. Amal oʻchganda belgini izga aylantirish — tashqi kalitning oʻz amali
-- (jadval egasi nomidan), shuning uchun belgini oʻzgartira olmaydigan proxy ham amalni oʻchiradi.

CREATE TABLE account_checkpoints (
  id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id   BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  account_id     BIGINT NOT NULL,
  at             TIMESTAMPTZ NOT NULL,
  balance_minor  BIGINT NOT NULL CHECK (balance_minor BETWEEN -9000000000000000 AND 9000000000000000),
  note           TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 200),
  created_by     BIGINT NOT NULL,  -- aʼzolik (memberships.id)
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  reconciled_at  TIMESTAMPTZ,
  reconciled_by  BIGINT,           -- aʼzolik (memberships.id)
  CONSTRAINT account_checkpoints_at_uq UNIQUE (account_id, at),
  UNIQUE (id, account_id, household_id),
  CHECK ((reconciled_at IS NULL) = (reconciled_by IS NULL)),
  FOREIGN KEY (account_id, household_id) REFERENCES accounts (id, household_id),
  FOREIGN KEY (created_by, household_id) REFERENCES memberships (id, household_id),
  FOREIGN KEY (reconciled_by, household_id) REFERENCES memberships (id, household_id)
);

CREATE TABLE reconciled_entries (
  id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id    BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  checkpoint_id   BIGINT NOT NULL,
  account_id      BIGINT NOT NULL,
  transaction_id  BIGINT,          -- NULL: amal oʻchirilgan (iz)
  amount_minor    BIGINT NOT NULL CHECK (amount_minor <> 0),
  occurred_at     TIMESTAMPTZ NOT NULL,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  FOREIGN KEY (checkpoint_id, account_id, household_id)
    REFERENCES account_checkpoints (id, account_id, household_id) ON DELETE CASCADE,
  FOREIGN KEY (transaction_id, household_id)
    REFERENCES transactions (id, household_id) ON DELETE SET NULL (transaction_id)
);

-- Amal boʻyicha qidiruv (Transaction.reconciled, tashqi kalitning SET NULL amali) va
-- "bitta amal bitta hisobda bitta belgi".
CREATE UNIQUE INDEX reconciled_entries_transaction_uq ON reconciled_entries (transaction_id, account_id)
  WHERE transaction_id IS NOT NULL;
CREATE INDEX reconciled_entries_checkpoint_idx ON reconciled_entries (checkpoint_id);
CREATE INDEX reconciled_entries_account_idx ON reconciled_entries (account_id);

ALTER TABLE account_checkpoints ENABLE ROW LEVEL SECURITY;
CREATE POLICY account_checkpoints_select ON account_checkpoints FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY account_checkpoints_insert ON account_checkpoints FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_manage_household_ids())
              AND created_by IN (SELECT app_member_ids()));
-- `reconciled_by` bu yerda tekshirilmaydi: WITH CHECK faqat yangi qatorni koʻradi va boshqa aʼzo
-- tasdiqlagan nuqtaning izohini oʻzgartirishni ham rad etardi. Uni faqat ledger paketi
-- chaqiruvchining aʼzoligidan qoʻyadi; shu xonadon aʼzosi ekanini tashqi kalit taʼminlaydi.
CREATE POLICY account_checkpoints_update ON account_checkpoints FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_manage_household_ids()))
  WITH CHECK (household_id IN (SELECT app_manage_household_ids()));
CREATE POLICY account_checkpoints_delete ON account_checkpoints FOR DELETE TO rozgor_app
  USING (household_id IN (SELECT app_manage_household_ids()));
GRANT SELECT, DELETE ON account_checkpoints TO rozgor_app;
GRANT INSERT (household_id, account_id, at, balance_minor, note, created_by) ON account_checkpoints TO rozgor_app;
GRANT UPDATE (at, balance_minor, note, reconciled_at, reconciled_by) ON account_checkpoints TO rozgor_app;

ALTER TABLE reconciled_entries ENABLE ROW LEVEL SECURITY;
CREATE POLICY reconciled_entries_select ON reconciled_entries FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY reconciled_entries_insert ON reconciled_entries FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_manage_household_ids()));
CREATE POLICY reconciled_entries_update ON reconciled_entries FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_manage_household_ids()))
  WITH CHECK (household_id IN (SELECT app_manage_household_ids()));
CREATE POLICY reconciled_entries_delete ON reconciled_entries FOR DELETE TO rozgor_app
  USING (household_id IN (SELECT app_manage_household_ids()));
GRANT SELECT, DELETE ON reconciled_entries TO rozgor_app;
GRANT INSERT (household_id, checkpoint_id, account_id, transaction_id, amount_minor, occurred_at)
  ON reconciled_entries TO rozgor_app;
GRANT UPDATE (checkpoint_id, amount_minor, occurred_at) ON reconciled_entries TO rozgor_app;
