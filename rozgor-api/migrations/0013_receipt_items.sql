-- Roʻzgʻor 0013: chekdagi mahsulotlar (soliq sahifasidan olingan summa va qatorlar).
--
-- Model:
--   * Foydalanuvchi chek QR kodini skanerlab, "Chekdan olish" tugmasini bossa, server soliq
--     tizimidan chek maʼlumotini (jami summa, vaqt, sotuvchi, mahsulot qatorlari) bir marta
--     oladi va QORALAMA qaytaradi — hech narsa oʻzi yozilmaydi. Amal saqlanganda (oddiy
--     `expense`, `receipt_ref` bilan) foydalanuvchi koʻrgan qatorlar shu jadvalga yoziladi.
--   * `receipt_items` — amalga bogʻlangan chek qatorlari: nomi, miqdori, birlik narxi va qator
--     summasi (minor birlikda), chegirma, QQS (boʻlsa), MXIK (IKPU) kodi va shtrix kod. Bu
--     kelajakdagi "shaxsiy inflyatsiya" uchun asos: bir mahsulotning narxi vaqt boʻyicha.
--   * Qatorlar PUL EMAS: ular ledgerga hech qachon taʼsir qilmaydi, balans va yigʻindilar
--     faqat `postings`dan. Amal summasi (foydalanuvchi tasdiqlagan) qatorlar yigʻindisiga teng
--     boʻlishi shart emas — u chekning "Jami toʻlov"i, qatorlar esa maʼlumot uchun.
--   * Miqdor — hisoblagich koʻrsatkichi kabi `NUMERIC(14,3)` (kg, litr, dona); birlik narxi
--     qator summasi ÷ miqdor, yarimdan yuqoriga yaxlitlangan butun minor birlik.
--   * Xom sahifa (javob matni) hech qayerda saqlanmaydi — faqat ajratib olingan maydonlar.
--   * Qatorlar amal bilan birga oʻchadi (`ON DELETE CASCADE`); amal tahrirlanganda tegilmaydi.
--
-- Izolyatsiya: `household_id` + RLS. Oʻqish — ledgerni oʻqiydigan rollar; yozish — amal
-- yozuvchilar. Bola (`child`) faqat oʻz hamyonidagi amalning qatorlarini koʻradi va faqat oʻzi
-- yozgan amalga qator qoʻshadi (0007 dagi funksiyalar). Oʻchirish faqat kaskad orqali.

CREATE TABLE receipt_items (
  id                BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id      BIGINT NOT NULL,
  transaction_id    BIGINT NOT NULL,
  position          SMALLINT NOT NULL CHECK (position BETWEEN 1 AND 500),
  name              TEXT NOT NULL CHECK (char_length(name) BETWEEN 1 AND 200),
  quantity          NUMERIC(14, 3) NOT NULL CHECK (quantity > 0),
  unit              TEXT CHECK (unit IS NULL OR char_length(unit) BETWEEN 1 AND 80),
  unit_price_minor  BIGINT NOT NULL CHECK (unit_price_minor BETWEEN 0 AND 10000000000000),
  total_minor       BIGINT NOT NULL CHECK (total_minor BETWEEN 0 AND 10000000000000),
  discount_minor    BIGINT NOT NULL DEFAULT 0 CHECK (discount_minor BETWEEN 0 AND 10000000000000),
  vat_minor         BIGINT CHECK (vat_minor IS NULL OR vat_minor BETWEEN 0 AND 10000000000000),
  vat_percent       SMALLINT CHECK (vat_percent IS NULL OR vat_percent BETWEEN 0 AND 100),
  currency          TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  product_code      TEXT CHECK (product_code ~ '^[0-9]{1,20}$'),
  barcode           TEXT CHECK (barcode ~ '^[0-9A-Za-z]{1,40}$'),
  FOREIGN KEY (transaction_id, household_id) REFERENCES transactions (id, household_id) ON DELETE CASCADE,
  UNIQUE (transaction_id, position)
);

ALTER TABLE receipt_items ENABLE ROW LEVEL SECURITY;

CREATE POLICY receipt_items_select ON receipt_items FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY receipt_items_insert ON receipt_items FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_ledger_write_household_ids()));

-- Bola: oʻz hamyoni ichidagi amalning qatorlari; yozish — faqat oʻzi yozgan oddiy amalga.
CREATE POLICY receipt_items_child_select ON receipt_items FOR SELECT TO rozgor_app
  USING (transaction_id IN (SELECT app_child_tx_ids()));
CREATE POLICY receipt_items_child_insert ON receipt_items FOR INSERT TO rozgor_app
  WITH CHECK (transaction_id IN (SELECT app_child_own_tx_ids()));

GRANT SELECT ON receipt_items TO rozgor_app;
GRANT INSERT (household_id, transaction_id, position, name, quantity, unit, unit_price_minor, total_minor,
              discount_minor, vat_minor, vat_percent, currency, product_code, barcode)
  ON receipt_items TO rozgor_app;
