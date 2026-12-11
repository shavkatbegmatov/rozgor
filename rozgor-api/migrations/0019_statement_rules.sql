-- Roʻzgʻor 0019: bank koʻchirmasining izoh qoidalari.
--
-- Model:
--   * Ekspert rejimdagi «Bank koʻchirmasi» vositasida foydalanuvchi bir marta tanlaydi: "chiqim
--     (kirim) qatorining izohi shunday boʻlsa — shu toifa" yoki "shu hisob bilan oʻtkazma".
--     `statement_rules` — xonadonning shunday qoidalari. Koʻchirma serverga kelmaydi: qoidalarni
--     qatorlarga mijoz qoʻllaydi va natija baribir qoralama. Qoida hech qachon amal yozmaydi va
--     `postings`ga tegmaydi — bu pul emas, sozlama.
--   * `kind` — qator yoʻnalishi (`expense` — chiqim, `income` — kirim); `match` — `exact` (izoh
--     matnga teng) yoki `contains` (izohda matn bor, matn kamida 3 belgi). `text` — chetlaridagi
--     boʻshliqlarsiz, ichidagi ketma-ket boʻshliqlari bittaga keltirilgan matn (koʻpi bilan 200
--     belgi). `text_key` — uning kichik harfli shakli, solishtirish kaliti: uni ilova (Go, Unicode,
--     harfma-harf — uzunligi matnniki bilan bir xil) hisoblaydi — bazaning lokaliga bogʻliq boʻlmasin.
--   * `account_id` — qoida faqat shu hisobning koʻchirmasida ishlaydi; NULL — har qanday hisobda.
--   * Maqsad aynan bitta: `category_id` (toifa qoidasi; toifa turi `kind`ga teng va "Sirli
--     xarajat" emas — ilova tekshiradi) yoki `transfer_account_id` (shu hisob bilan oʻtkazma:
--     `expense` — `account_id`dan unga, `income` — undan `account_id`ga). Oʻtkazma qoidasida
--     `account_id` bor va undan farq qiladi; ikki hisob bir valyutada (ilova tekshiradi; hisob
--     valyutasi keyin oʻzgarmaydi).
--   * Bir xil (`account_id`, `kind`, `match`, `text_key`) qoida xonadonda bitta, NULL hisob ham
--     bitta qiymat (noyob indeks): saqlash yangi qator ochmaydi, mavjud qoidaning maqsadini
--     almashtiradi. Xonadonda koʻpi bilan 500 qoida (ilova tekshiradi, qulf ostida).
--   * Toifa yoki hisob arxivlansa qoida qoladi (mijoz uni yaroqsiz deb koʻrsatadi). Ilova toifa
--     va hisobni oʻchirmaydi; qator baribir oʻchsa — unga tayangan qoida kaskad bilan ketadi.
--
-- Izolyatsiya: `household_id` + RLS. Oʻqish va yozish — faqat owner va adult; proxy, viewer va
-- bola uchun siyosat yoʻq (ular qoidalarni koʻrmaydi ham).

CREATE TABLE statement_rules (
  id                   BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id         BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  account_id           BIGINT,           -- NULL: har qanday hisobning koʻchirmasi
  kind                 TEXT NOT NULL CHECK (kind IN ('expense', 'income')),
  match                TEXT NOT NULL CHECK (match IN ('exact', 'contains')),
  text                 TEXT NOT NULL CHECK (char_length(text) BETWEEN 1 AND 200),
  text_key             TEXT NOT NULL,
  CHECK (char_length(text_key) = char_length(text)),
  category_id          BIGINT,
  transfer_account_id  BIGINT,
  created_by           BIGINT NOT NULL,  -- aʼzolik (memberships.id)
  created_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at           TIMESTAMPTZ NOT NULL DEFAULT now(),
  CHECK (match <> 'contains' OR char_length(text) >= 3),
  CONSTRAINT statement_rules_one_target CHECK ((category_id IS NULL) <> (transfer_account_id IS NULL)),
  CONSTRAINT statement_rules_transfer_accounts CHECK (
    transfer_account_id IS NULL OR (account_id IS NOT NULL AND account_id <> transfer_account_id)),
  FOREIGN KEY (account_id, household_id) REFERENCES accounts (id, household_id) ON DELETE CASCADE,
  FOREIGN KEY (transfer_account_id, household_id) REFERENCES accounts (id, household_id) ON DELETE CASCADE,
  FOREIGN KEY (category_id, household_id) REFERENCES categories (id, household_id) ON DELETE CASCADE,
  FOREIGN KEY (created_by, household_id) REFERENCES memberships (id, household_id)
);

-- Saqlashning kaliti; xonadon boʻyicha oʻqish (roʻyxat, chegara) ham shu indeksdan.
CREATE UNIQUE INDEX statement_rules_key_uq ON statement_rules (household_id, account_id, kind, match, text_key)
  NULLS NOT DISTINCT;

CREATE TRIGGER statement_rules_set_updated_at BEFORE UPDATE ON statement_rules
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

ALTER TABLE statement_rules ENABLE ROW LEVEL SECURITY;
CREATE POLICY statement_rules_select ON statement_rules FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_manage_household_ids()));
CREATE POLICY statement_rules_insert ON statement_rules FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_manage_household_ids())
              AND created_by IN (SELECT app_member_ids()));
CREATE POLICY statement_rules_update ON statement_rules FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_manage_household_ids()))
  WITH CHECK (household_id IN (SELECT app_manage_household_ids()));
CREATE POLICY statement_rules_delete ON statement_rules FOR DELETE TO rozgor_app
  USING (household_id IN (SELECT app_manage_household_ids()));
GRANT SELECT, DELETE ON statement_rules TO rozgor_app;
GRANT INSERT (household_id, account_id, kind, match, text, text_key, category_id, transfer_account_id, created_by)
  ON statement_rules TO rozgor_app;
-- `kind` oʻzgarmaydi (boshqa yoʻnalish — boshqa qoida); `updated_at`ni trigger qoʻyadi.
GRANT UPDATE (account_id, match, text, text_key, category_id, transfer_account_id) ON statement_rules TO rozgor_app;
