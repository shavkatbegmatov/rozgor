-- Roʻzgʻor 0007: bolalar rejimi va chek havolasi.
--
-- Bolalar rejimi:
--   * `child` roli endi haqiqiy foydalanuvchiga ham beriladi (taklif orqali). Bola faqat OʻZ
--     hamyonini koʻradi: egasi oʻzi boʻlgan hisoblar, shu hisoblarga tegadigan amallar va shu
--     hisoblarga bogʻlangan maqsadlar. Xonadonning boshqa hisoblari, amallari, qarzlari,
--     kommunali, byudjeti, tahlili, doirasi va toʻyona daftari unga yopiq.
--   * Mavjud siyosatlar oʻzgarmaydi: bola uchun alohida, qoʻshimcha (permissive) siyosatlar
--     yoziladi. Ular faqat `child` roli boʻlgan aʼzolikka taʼsir qiladi — boshqa rollar uchun
--     quyidagi funksiyalar boʻsh toʻplam qaytaradi.
--   * Bola faqat oʻz hamyonidan xarajat/kirim yozadi va oʻz hisoblari orasida oʻtkazadi; faqat
--     oʻzi yozgan amalni tahrirlaydi yoki oʻchiradi. Ota-ona bergan pul (oʻtkazma) unga
--     koʻrinadi, lekin manba hisobning nomi va balansi koʻrinmaydi: oʻtkazmaning faqat oʻz
--     hisobiga tushgan yozuvi oʻqiladi.
--   * Toifalarni oʻqiydi (xarajat yozish uchun), boshqarmaydi. Hisob ochmaydi va oʻzgartirmaydi.
--
-- Chek havolasi:
--   * `transactions.receipt_ref` — soliq chekining QR kodidagi identifikator:
--     `<terminal>:<chek raqami>:<vaqt>:<fiskal belgi>` (havola `/epi` koʻrinishida boʻlsa oxirida
--     `:epi`). QR kodda SUMMA YOʻQ (`s` — fiskal belgi): summani foydalanuvchi kiritadi; chek
--     havolasi shu identifikatordan qayta tuziladi. Bitta chek xonadonda bir marta yoziladi.
--
-- Bola endi haqiqiy foydalanuvchi boʻla olgani uchun, barcha aʼzolarga (`app_household_ids()`)
-- ochiq boʻlgan eski siyosatlar ham toraytiriladi: xabarnoma navbati, audit jurnali, guruh chati.

-- ── Bola uchun koʻrinish funksiyalari ───────────────────────────────────────
CREATE FUNCTION app_child_member_ids() RETURNS SETOF BIGINT
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  SELECT id FROM memberships
  WHERE user_id = app_user_id() AND left_at IS NULL AND role = 'child'
$$;

CREATE FUNCTION app_child_household_ids() RETURNS SETOF BIGINT
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  SELECT household_id FROM memberships
  WHERE user_id = app_user_id() AND left_at IS NULL AND role = 'child'
$$;

-- Bolaning oʻz hisoblari: egasi shu bolaning aʼzoligi boʻlgan hisoblar.
CREATE FUNCTION app_child_account_ids() RETURNS SETOF BIGINT
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  SELECT a.id FROM accounts a
  JOIN memberships m ON m.id = a.owner_member_id
  WHERE m.user_id = app_user_id() AND m.left_at IS NULL AND m.role = 'child'
$$;

-- Toʻliq bolaning hamyoni ichidagi amallar (barcha yozuvlari oʻqiladi): hisobi oʻziniki va
-- oʻtkazma boʻlsa, qabul qiluvchi hisob ham oʻziniki. Qarz amallari kirmaydi.
CREATE FUNCTION app_child_tx_ids() RETURNS SETOF BIGINT
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  SELECT t.id FROM transactions t
  WHERE t.type IN ('expense', 'income', 'transfer', 'opening', 'adjustment')
    AND t.account_id IN (SELECT app_child_account_ids())
    AND (t.to_account_id IS NULL OR t.to_account_id IN (SELECT app_child_account_ids()))
$$;

-- Bola oʻzgartira oladigan amallar: yuqoridagilardan faqat oʻzi yozgan oddiy amallar.
CREATE FUNCTION app_child_own_tx_ids() RETURNS SETOF BIGINT
LANGUAGE sql STABLE SECURITY DEFINER SET search_path = public, pg_temp
AS $$
  SELECT t.id FROM transactions t
  WHERE t.type IN ('expense', 'income', 'transfer')
    AND t.created_by IN (SELECT app_child_member_ids())
    AND t.account_id IN (SELECT app_child_account_ids())
    AND (t.to_account_id IS NULL OR t.to_account_id IN (SELECT app_child_account_ids()))
$$;

-- ── Hisoblar va toifalar: faqat oʻqish ──────────────────────────────────────
CREATE POLICY accounts_child_select ON accounts FOR SELECT TO rozgor_app
  USING (id IN (SELECT app_child_account_ids()));

CREATE POLICY categories_child_select ON categories FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_child_household_ids()));

-- ── Amallar ─────────────────────────────────────────────────────────────────
-- Koʻrish: oʻz hisobiga tegadigan har qanday amal (ota-ona bergan pul ham).
CREATE POLICY transactions_child_select ON transactions FOR SELECT TO rozgor_app
  USING (account_id IN (SELECT app_child_account_ids())
         OR to_account_id IN (SELECT app_child_account_ids()));

-- Yozish: oʻz nomidan, oʻz hisobidan, oddiy amal. Qarz, kommunal, takrorlanuvchi qoida,
-- bogʻliq amal va tasdiqlash soʻrovi — bola uchun yoʻq.
CREATE POLICY transactions_child_insert ON transactions FOR INSERT TO rozgor_app
  WITH CHECK (created_by IN (SELECT app_child_member_ids())
              AND member_id = created_by
              AND type IN ('expense', 'income', 'transfer')
              AND account_id IN (SELECT app_child_account_ids())
              AND (to_account_id IS NULL OR to_account_id IN (SELECT app_child_account_ids()))
              AND debt_id IS NULL AND related_id IS NULL
              AND utility_service_id IS NULL AND recurring_rule_id IS NULL
              AND confirm_status = 'none');

CREATE POLICY transactions_child_update ON transactions FOR UPDATE TO rozgor_app
  USING (created_by IN (SELECT app_child_member_ids())
         AND type IN ('expense', 'income', 'transfer')
         AND account_id IN (SELECT app_child_account_ids())
         AND (to_account_id IS NULL OR to_account_id IN (SELECT app_child_account_ids())))
  WITH CHECK (member_id = created_by
              AND account_id IN (SELECT app_child_account_ids())
              AND (to_account_id IS NULL OR to_account_id IN (SELECT app_child_account_ids()))
              AND debt_id IS NULL AND utility_service_id IS NULL
              AND confirm_status = 'none');

CREATE POLICY transactions_child_delete ON transactions FOR DELETE TO rozgor_app
  USING (created_by IN (SELECT app_child_member_ids())
         AND type IN ('expense', 'income', 'transfer')
         AND account_id IN (SELECT app_child_account_ids())
         AND (to_account_id IS NULL OR to_account_id IN (SELECT app_child_account_ids())));

-- ── Yozuvlar ────────────────────────────────────────────────────────────────
-- Oʻz hisobidagi har bir yozuv (balans shundan) va toʻliq oʻz hamyoni ichidagi amallarning
-- barcha yozuvlari. Ota-onaning hisobidagi yozuv hech qachon koʻrinmaydi.
CREATE POLICY postings_child_select ON postings FOR SELECT TO rozgor_app
  USING (account_id IN (SELECT app_child_account_ids())
         OR transaction_id IN (SELECT app_child_tx_ids()));

CREATE POLICY postings_child_insert ON postings FOR INSERT TO rozgor_app
  WITH CHECK (transaction_id IN (SELECT app_child_own_tx_ids())
              AND debt_id IS NULL
              AND (account_id IS NULL OR account_id IN (SELECT app_child_account_ids())));

CREATE POLICY postings_child_delete ON postings FOR DELETE TO rozgor_app
  USING (transaction_id IN (SELECT app_child_own_tx_ids()));

-- ── Maqsadlar: oʻz hisobiga bogʻlangan maqsad ───────────────────────────────
CREATE POLICY goals_child_select ON goals FOR SELECT TO rozgor_app
  USING (account_id IN (SELECT app_child_account_ids()));

CREATE POLICY goals_child_insert ON goals FOR INSERT TO rozgor_app
  WITH CHECK (account_id IN (SELECT app_child_account_ids())
              AND created_by IN (SELECT app_child_member_ids())
              AND member_id = created_by);

CREATE POLICY goals_child_update ON goals FOR UPDATE TO rozgor_app
  USING (account_id IN (SELECT app_child_account_ids()))
  WITH CHECK (account_id IN (SELECT app_child_account_ids())
              AND member_id IN (SELECT app_child_member_ids()));

-- ── Taklif: bola roli bilan ─────────────────────────────────────────────────
ALTER TABLE household_invites DROP CONSTRAINT household_invites_role_check;
ALTER TABLE household_invites ADD CONSTRAINT household_invites_role_check
  CHECK (role IN ('adult', 'viewer', 'proxy', 'child'));

-- ── Chek havolasi ───────────────────────────────────────────────────────────
ALTER TABLE transactions
  ADD COLUMN receipt_ref TEXT CHECK (receipt_ref ~ '^[A-Za-z0-9]{1,40}:[0-9]{1,20}:[0-9]{14}:[0-9]{1,20}(:epi)?$'),
  ADD CONSTRAINT transactions_receipt_expense_check CHECK (receipt_ref IS NULL OR type = 'expense');

-- Bitta chek — bitta amal: QR ikki marta skanerlansa ham xarajat ikkilanmaydi.
CREATE UNIQUE INDEX transactions_receipt_uq ON transactions (household_id, receipt_ref)
  WHERE receipt_ref IS NOT NULL;

GRANT INSERT (receipt_ref) ON transactions TO rozgor_app;

-- ── Eski siyosatlarni bola uchun toraytirish ────────────────────────────────
-- Xabarnoma navbati: bola faqat oʻziga kelgan oʻtkazmani rad etgani haqidagi xabarni
-- (`confirm_rejected`) navbatga qoʻya oladi. Boshqa turlar — ledgerni oʻqiydigan rollar uchun.
DROP POLICY notifications_insert ON notifications;
CREATE POLICY notifications_insert ON notifications FOR INSERT TO rozgor_app
  WITH CHECK (user_id IN (SELECT app_visible_user_ids())
              AND ((household_id IN (SELECT app_ledger_read_household_ids())
                    AND kind IN ('confirm_request', 'confirm_rejected', 'reading_photo', 'utility_anomaly',
                                 'export_csv', 'household_backup'))
                   OR (household_id IN (SELECT app_child_household_ids())
                       AND kind = 'confirm_rejected')));

-- Audit: bola faqat oʻz amali, maqsadi va chiqib ketishi haqida yozadi.
DROP POLICY audit_log_insert ON audit_log;
CREATE POLICY audit_log_insert ON audit_log FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_household_ids())
              AND actor_member_id IN (SELECT app_member_ids())
              AND (actor_member_id NOT IN (SELECT app_child_member_ids())
                   OR action ~ '^(transaction\.|goal\.|member\.leave$)'));

-- Guruh chati sozlamasi bolaga koʻrinmaydi.
DROP POLICY household_chats_select ON household_chats;
CREATE POLICY household_chats_select ON household_chats FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
