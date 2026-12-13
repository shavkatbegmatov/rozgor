-- Roʻzgʻor 0021: oilaviy xarid roʻyxati.
--
-- Model:
--   * `shopping_items` — xonadonning bitta umumiy roʻyxatidagi narsalar ("non", "sut"). Narsa uch
--     holatda: olinadi (`bought_at` NULL), olindi (`bought_by`/`bought_at` — kim va qachon olgani)
--     va tugagan (`done_by`/`done_at`): xarajat qilib yozilgan (`transaction_id` bor) yoki yozilmasdan
--     tozalangan. Tugagan narsa roʻyxatda koʻrinmaydi, oʻzgarmaydi va faqat «tez-tez olinadi»
--     takliflari uchun 90 kun turadi; keyin uni rejalashtirgich oʻchiradi (tizim yoʻli).
--   * Roʻyxat pul emas: `postings`ga tegmaydi. Pul faqat "xarajat qilib yozish"da yoziladi — oddiy
--     `expense`, `internal/ledger` orqali, narsalar bilan bitta tranzaksiyada. Amal keyin
--     tahrirlansa — narsalar oʻzgarmaydi; oʻchirilsa — `transaction_id` NULL boʻladi, narsa
--     tugaganligicha qoladi (`pocket_money_payments` kabi).
--   * `title` — chetlaridagi boʻshliqlarsiz, ichidagi ketma-ket boʻshliqlari bittaga keltirilgan
--     nom (1–80 belgi). `title_key` — solishtirish kaliti: kichik harflar, tutuq belgisining
--     shakllari (ʻ ʼ ‘ ’ ' `) bitta belgi. Uni ilova (Go, Unicode, harfma-harf — uzunligi nomniki
--     bilan bir xil) hisoblaydi — bazaning lokaliga bogʻliq boʻlmasin.
--   * Roʻyxatda (tugamagan narsalar orasida) bir kalit bitta (noyob qisman indeks): takror
--     qoʻshish yangi qator ochmaydi. Tugamagan narsalar xonadonda koʻpi bilan 200 ta (ilova
--     tekshiradi, qulf ostida).
--   * Vaqtlar (`created_at`, `bought_at`, `done_at`) ilova soatidan yoziladi — takliflar oynasi va
--     tozalash shu soat bilan solishtiriladi.
--
-- Izolyatsiya: `household_id` + RLS. Oʻqish — ledgerni oʻqiydiganlar (owner, adult, proxy,
-- viewer); yozish — amal yozuvchilar (owner, adult, proxy). Bola uchun siyosat yoʻq.

CREATE TABLE shopping_items (
  id              BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id    BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  title           TEXT NOT NULL CHECK (char_length(title) BETWEEN 1 AND 80),
  title_key       TEXT NOT NULL,
  CHECK (char_length(title_key) = char_length(title)),
  added_by        BIGINT NOT NULL,  -- aʼzolik (memberships.id)
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  bought_by       BIGINT,
  bought_at       TIMESTAMPTZ,
  done_by         BIGINT,
  done_at         TIMESTAMPTZ,
  transaction_id  BIGINT,           -- NULL: tozalangan yoki amali keyin oʻchirilgan
  CONSTRAINT shopping_items_bought CHECK ((bought_by IS NULL) = (bought_at IS NULL)),
  CONSTRAINT shopping_items_done CHECK ((done_by IS NULL) = (done_at IS NULL)),
  -- Tugagan narsa har doim olingan (yozishda olinmagani shu aʼzo nomidan olindi deb belgilanadi).
  CONSTRAINT shopping_items_done_bought CHECK (done_at IS NULL OR bought_at IS NOT NULL),
  CONSTRAINT shopping_items_transaction CHECK (transaction_id IS NULL OR done_at IS NOT NULL),
  FOREIGN KEY (added_by, household_id) REFERENCES memberships (id, household_id),
  FOREIGN KEY (bought_by, household_id) REFERENCES memberships (id, household_id),
  FOREIGN KEY (done_by, household_id) REFERENCES memberships (id, household_id),
  FOREIGN KEY (transaction_id, household_id) REFERENCES transactions (id, household_id)
    ON DELETE SET NULL (transaction_id)
);

-- Roʻyxatning kaliti; roʻyxatni oʻqish va chegarani sanash ham shu indeksdan.
CREATE UNIQUE INDEX shopping_items_open_key_uq ON shopping_items (household_id, title_key)
  WHERE done_at IS NULL;
-- Tugaganlar: takliflar (xonadon, oxirgi 90 kun), oxirgi yozuv va tozalash.
CREATE INDEX shopping_items_done_idx ON shopping_items (household_id, done_at)
  WHERE done_at IS NOT NULL;

ALTER TABLE shopping_items ENABLE ROW LEVEL SECURITY;
CREATE POLICY shopping_items_select ON shopping_items FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY shopping_items_insert ON shopping_items FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_ledger_write_household_ids())
              AND added_by IN (SELECT app_member_ids()));
CREATE POLICY shopping_items_update ON shopping_items FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_ledger_write_household_ids()))
  WITH CHECK (household_id IN (SELECT app_ledger_write_household_ids()));
CREATE POLICY shopping_items_delete ON shopping_items FOR DELETE TO rozgor_app
  USING (household_id IN (SELECT app_ledger_write_household_ids()));
GRANT SELECT, DELETE ON shopping_items TO rozgor_app;
GRANT INSERT (household_id, title, title_key, added_by, created_at) ON shopping_items TO rozgor_app;
-- `added_by` va `created_at` oʻzgarmaydi.
GRANT UPDATE (title, title_key, bought_by, bought_at, done_by, done_at, transaction_id) ON shopping_items TO rozgor_app;
