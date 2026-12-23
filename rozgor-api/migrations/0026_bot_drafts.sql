-- Roʻzgʻor 0026: botdagi bank xabari qoralamalari bazada.
--
-- Model:
--   * Bank xabari (forward, telefon yoki koʻprik yuborgani, PDF chek) botda tugmali qoralama
--     boʻladi. Avval u faqat xotirada edi: 30 daqiqadan keyin yoki deployda yoʻqolardi va kech
--     bosilgan «Saqlash» ishlamasdi. Endi qoralama shu jadvalda, muddati (`expires_at`) tugaguncha
--     turadi. `kind`: `bank` — bitta xabar, `bank_list` — birga forward qilingan xabarlar roʻyxati.
--   * Bu amal emas: `postings`ga tegmaydi, hech qanday yigʻindiga kirmaydi. Amal faqat foydalanuvchi
--     «Saqlash»ni bosganda, `ledger` orqali va oʻz `clientId`si bilan yoziladi — qoralama saqlangach
--     yoki bekor qilingach qatori oʻchiriladi. Summalar `body` ichida ham butun minor birlikda.
--   * `body` — faqat xabardan oʻqilgan maydonlar (summa, valyuta, vaqt, kartaning oxirgi 4 raqami,
--     savdo nuqtasi, qoldiq) va foydalanuvchi tanlagani (hisob, toifa). Xabarning xom matni YOʻQ.
--     Shaklini faqat bot biladi (`internal/bot/draft_store.go`), versiyasi `body.v`.
--   * Boshqa qoralamalar bazaga TUSHMAYDI va avvalgidek xotirada: sirli xarajat (haqiqiy toifa va
--     izoh faqat `secret_expenses`da turadi), chek (QR parametrlari saqlanmaydi), qoʻlda yozilgan
--     qatorlar roʻyxati, balans roʻyxati, xarid.
--   * Izolyatsiya: qoralama faqat uni yuborgan foydalanuvchiniki — xonadon boshligʻi ham koʻrmaydi.
--     Xonadondan chiqqan foydalanuvchi uni koʻrmaydi. Viewer yarata olmaydi; bola — oʻzinikini.
--   * Token — tugmadagi tasodifiy raqam, sir emas: u faqat egasining qatorlari ichida qidiriladi.
--     500 000 000 dan boshlanadi: undan kichigi xotiradagi qoralamalarniki.
--   * Tozalash — rejalashtirgichning soatlik ishi (tizim yoʻli).

CREATE TABLE bot_drafts (
  user_id       BIGINT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  token         BIGINT NOT NULL CHECK (token BETWEEN 500000000 AND 999999999),
  household_id  BIGINT NOT NULL REFERENCES households (id) ON DELETE CASCADE,
  kind          TEXT NOT NULL CHECK (kind IN ('bank', 'bank_list')),
  body          JSONB NOT NULL CHECK (jsonb_typeof(body) = 'object' AND octet_length(body::text) <= 131072),
  created_at    TIMESTAMPTZ NOT NULL,
  expires_at    TIMESTAMPTZ NOT NULL CHECK (expires_at > created_at),
  PRIMARY KEY (user_id, token)
);

-- Tozalash; egasining qatorlari (tugma, chegara) birlamchi kalitdan.
CREATE INDEX bot_drafts_expires_idx ON bot_drafts (expires_at);

ALTER TABLE bot_drafts ENABLE ROW LEVEL SECURITY;

CREATE POLICY bot_drafts_select ON bot_drafts FOR SELECT TO rozgor_app
  USING (user_id = app_user_id() AND household_id IN (SELECT app_household_ids()));
CREATE POLICY bot_drafts_insert ON bot_drafts FOR INSERT TO rozgor_app
  WITH CHECK (user_id = app_user_id()
              AND household_id IN (SELECT app_ledger_write_household_ids()
                                   UNION ALL SELECT app_child_household_ids()));
CREATE POLICY bot_drafts_update ON bot_drafts FOR UPDATE TO rozgor_app
  USING (user_id = app_user_id() AND household_id IN (SELECT app_household_ids()))
  WITH CHECK (user_id = app_user_id()
              AND household_id IN (SELECT app_ledger_write_household_ids()
                                   UNION ALL SELECT app_child_household_ids()));
CREATE POLICY bot_drafts_delete ON bot_drafts FOR DELETE TO rozgor_app
  USING (user_id = app_user_id() AND household_id IN (SELECT app_household_ids()));

GRANT SELECT, INSERT, DELETE ON bot_drafts TO rozgor_app;
-- Tuzatishda faqat mazmuni almashadi: egasi, xonadoni va muddati oʻzgarmaydi.
GRANT UPDATE (body) ON bot_drafts TO rozgor_app;
