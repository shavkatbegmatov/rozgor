-- Roʻzgʻor 0022: amaldan keyingi nazorat qoldigʻi va qator tekshiruvi (`transaction_balances`).
--
-- Model:
--   * Har (transaction_id, account_id) juftligi uchun foydalanuvchi qoʻlda kiritgan yoki bank
--     koʻchirmasidan/SMS'dan olingan kuzatilgan qoldiq (`stated_balance_minor`, manbasi
--     `stated_source`: 'manual' | 'bank') va/yoki qator darajasidagi tekshiruv (`verified_at`,
--     `verified_by`, `verified_balance_minor`) saqlanadi.
--   * Bu pul emas: `postings` hech qachon oʻzgarmaydi. Ledger qoldigʻi oʻqishda `postings`dan
--     hisoblanadi; holat (`auto`, `matched`, `verified`, `mismatch`, `broken`) oʻqishda
--     `transaction_balances` + `reconciled_entries` (`Transaction.reconciled`) bilan solishtirib
--     chiqariladi.
--   * Qator oʻchirilsa yoki hisob oʻchirilsa ON DELETE CASCADE bilan tozalanadi. Amal boshqa hisobga
--     koʻchirilganda eski (transaction_id, old_account_id) yozuvi ilova tomonidan oʻchiriladi.
--
-- Izolyatsiya: `household_id` + RLS. Oʻqish — ledgerni oʻqiydiganlar (owner, adult, proxy,
-- viewer); yozish — ledgerga yozadiganlar (owner, adult, proxy; qatorni tekshirish va
-- `opening`/`adjustment` uchun faqat owner, adult — Go qatlamida tekshiriladi). Bola uchun
-- siyosat yoʻq: u faqat oʻz hamyoni uchun hisoblangan `auto` qoldiqni koʻradi.

CREATE TABLE transaction_balances (
  transaction_id         BIGINT      NOT NULL,
  account_id             BIGINT      NOT NULL,
  household_id           BIGINT      NOT NULL,
  stated_balance_minor   BIGINT      CHECK (stated_balance_minor BETWEEN -9000000000000000 AND 9000000000000000),
  stated_source          TEXT        CHECK (stated_source IN ('manual', 'bank')),
  verified_at            TIMESTAMPTZ,
  verified_by            BIGINT,     -- aʼzolik (memberships.id)
  verified_balance_minor BIGINT      CHECK (verified_balance_minor BETWEEN -9000000000000000 AND 9000000000000000),
  updated_by             BIGINT,     -- aʼzolik (memberships.id)
  updated_at             TIMESTAMPTZ NOT NULL DEFAULT now(),
  PRIMARY KEY (transaction_id, account_id),
  CHECK ((stated_balance_minor IS NULL) = (stated_source IS NULL)),
  CHECK ((verified_at IS NULL) = (verified_by IS NULL)),
  CHECK ((verified_at IS NULL) = (verified_balance_minor IS NULL)),
  CHECK (stated_balance_minor IS NOT NULL OR verified_at IS NOT NULL),
  FOREIGN KEY (household_id) REFERENCES households (id) ON DELETE CASCADE,
  FOREIGN KEY (transaction_id, household_id) REFERENCES transactions (id, household_id) ON DELETE CASCADE,
  FOREIGN KEY (account_id, household_id) REFERENCES accounts (id, household_id) ON DELETE CASCADE,
  FOREIGN KEY (verified_by, household_id) REFERENCES memberships (id, household_id),
  FOREIGN KEY (updated_by, household_id) REFERENCES memberships (id, household_id)
);

CREATE INDEX transaction_balances_household_account_idx
  ON transaction_balances (household_id, account_id);

-- Oʻtkazmalarda `to_account_id` boʻyicha davr boshi (`occurred_at >= min_at`) tezkor qidiruvi.
CREATE INDEX transactions_to_account_occurred_idx
  ON transactions (to_account_id, occurred_at DESC)
  WHERE to_account_id IS NOT NULL;

ALTER TABLE transaction_balances ENABLE ROW LEVEL SECURITY;

CREATE POLICY transaction_balances_select ON transaction_balances FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY transaction_balances_insert ON transaction_balances FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_ledger_write_household_ids()));
CREATE POLICY transaction_balances_update ON transaction_balances FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_ledger_write_household_ids()))
  WITH CHECK (household_id IN (SELECT app_ledger_write_household_ids()));
CREATE POLICY transaction_balances_delete ON transaction_balances FOR DELETE TO rozgor_app
  USING (household_id IN (SELECT app_ledger_write_household_ids()));

GRANT SELECT, DELETE ON transaction_balances TO rozgor_app;
GRANT INSERT (
  transaction_id, account_id, household_id,
  stated_balance_minor, stated_source,
  verified_at, verified_by, verified_balance_minor,
  updated_by, updated_at
) ON transaction_balances TO rozgor_app;
GRANT UPDATE (
  stated_balance_minor, stated_source,
  verified_at, verified_by, verified_balance_minor,
  updated_by, updated_at
) ON transaction_balances TO rozgor_app;
