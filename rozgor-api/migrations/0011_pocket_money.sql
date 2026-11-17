-- Roʻzgʻor 0011: takrorlanuvchi choʻntak puli.
--
-- Model:
--   * `pocket_money_rules` — ota-onaning hisobidan (`account_id`) bola aʼzoning hamyoniga
--     (`to_account_id`) jadval boʻyicha oʻtkaziladigan summa: haftalik (`weekday`, 1 = dushanba)
--     yoki oylik (`day_of_month`, 1–28 — har oyda bor, shuning uchun sana surilmaydi). Ikkala hisob
--     va summa bitta valyutada (kompozit tashqi kalitlar). `starts_on` — boshlanish, `ends_on` —
--     ixtiyoriy oxiri: `next_due_on` undan keyin boʻlsa qoida tugagan (eslatma ham, oʻtkazma ham yoʻq).
--   * Qoida pulni oʻzi oʻtkazmaydi. `next_due_on` — navbatdagi oʻtkazilmagan muddat: shu kuni
--     rejalashtirgich qoidani yaratgan aʼzoga (u endi owner/adult boʻlmasa — boshliqlarga) eslatma
--     yuboradi; foydalanuvchi «Oʻtkazish»ni bosgach ledger oddiy `transfer` yozadi
--     (`purpose = 'allowance'`) va muddat bir davr suriladi, «Oʻtkazib yuborish» esa faqat suradi.
--   * `pocket_money_payments` — hal qilingan muddatlar: kalit (qoida, muddat), bitta muddat bir
--     marta hal qilinadi. `transaction_id` — oʻsha muddatning oʻtkazmasi; NULL — muddat oʻtkazib
--     yuborilgan yoki oʻtkazmasi keyin oʻchirilgan. Hal qilingan muddat hech qachon qaytadan
--     toʻlanmaydi: «Oʻtkazish» ikki marta bosilsa oʻsha oʻtkazma qaytadi, oʻtkazmasi yoʻq muddat
--     esa rad etiladi (`moved`); qoidani tahrirlash ham muddatni hal qilingan sanaga qaytarmaydi.
--     Oʻtkazma oʻchirilsa muddat ortga qaytmaydi (yozuv qoladi, faqat bogʻlanish uziladi).
--   * Nega `recurring_rules` kengaytirilmadi: u qoidalarda toifa majburiy (`category_id NOT NULL`,
--     generatsiya qilingan kod ham shunday oʻqiydi), ularni proxy ham toʻlaydi va oʻtkazib yuboradi,
--     eslatma qoidaning aʼzosiga boradi. Choʻntak pulida toifa yoʻq, ruxsat faqat owner/adult,
--     qabul qiluvchi — bolaning hamyoni, bola esa manba hisobni koʻrmasligi kerak. Kalendar
--     hisobi (`recur.Schedule`), xabarnoma navbati va ledger umumiy.
--
-- Ruxsatlar: oʻqish — ledgerni oʻqiydiganlar (owner, adult, proxy, viewer); yaratish, tahrirlash,
-- oʻtkazish va oʻtkazib yuborish — owner, adult. Bola qoidalarni koʻrmaydi (RLS ham).

CREATE TABLE pocket_money_rules (
  id             BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
  household_id   BIGINT NOT NULL REFERENCES households(id) ON DELETE CASCADE,
  account_id     BIGINT NOT NULL,                 -- manba: ota-onaning (yoki xonadonning) hisobi
  to_account_id  BIGINT NOT NULL,                 -- bolaning hamyoni
  amount_minor   BIGINT NOT NULL CHECK (amount_minor > 0 AND amount_minor <= 10000000000000),
  currency       TEXT NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  frequency      TEXT NOT NULL CHECK (frequency IN ('weekly', 'monthly')),
  weekday        INT CHECK (weekday BETWEEN 1 AND 7),           -- 1 = dushanba
  day_of_month   INT CHECK (day_of_month BETWEEN 1 AND 28),
  starts_on      DATE NOT NULL,
  ends_on        DATE,
  next_due_on    DATE NOT NULL,
  note           TEXT NOT NULL DEFAULT '' CHECK (char_length(note) <= 300),
  paused_at      TIMESTAMPTZ,
  created_by     BIGINT NOT NULL,
  created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  updated_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
  archived_at    TIMESTAMPTZ,
  UNIQUE (id, household_id),
  FOREIGN KEY (account_id, household_id)    REFERENCES accounts (id, household_id),
  FOREIGN KEY (account_id, currency)        REFERENCES accounts (id, currency),
  FOREIGN KEY (to_account_id, household_id) REFERENCES accounts (id, household_id),
  FOREIGN KEY (to_account_id, currency)     REFERENCES accounts (id, currency),
  FOREIGN KEY (created_by, household_id)    REFERENCES memberships (id, household_id),
  CHECK (account_id <> to_account_id),
  CHECK (ends_on IS NULL OR ends_on >= starts_on),
  CHECK (next_due_on >= starts_on),
  CHECK (CASE frequency
    WHEN 'weekly' THEN weekday IS NOT NULL AND day_of_month IS NULL
    ELSE day_of_month IS NOT NULL AND weekday IS NULL
  END)
);

CREATE INDEX pocket_money_rules_household_idx ON pocket_money_rules (household_id);
CREATE INDEX pocket_money_rules_due_idx ON pocket_money_rules (next_due_on)
  WHERE archived_at IS NULL AND paused_at IS NULL;
CREATE TRIGGER pocket_money_rules_set_updated_at BEFORE UPDATE ON pocket_money_rules
  FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE TABLE pocket_money_payments (
  household_id    BIGINT NOT NULL,
  rule_id         BIGINT NOT NULL,
  due_on          DATE NOT NULL,
  transaction_id  BIGINT,                          -- NULL: oʻtkazib yuborilgan yoki oʻtkazmasi oʻchirilgan
  created_by      BIGINT NOT NULL,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT now(),
  -- Bitta muddat bir marta hal qilinadi: «Oʻtkazish» ikki marta bosilsa ham bitta amal.
  PRIMARY KEY (rule_id, due_on),
  UNIQUE (transaction_id),
  FOREIGN KEY (rule_id, household_id)        REFERENCES pocket_money_rules (id, household_id) ON DELETE CASCADE,
  -- Oʻtkazma oʻchirilsa faqat bogʻlanish uziladi: muddat hal qilingan boʻlib qoladi.
  FOREIGN KEY (transaction_id, household_id) REFERENCES transactions (id, household_id) ON DELETE SET NULL (transaction_id),
  FOREIGN KEY (created_by, household_id)     REFERENCES memberships (id, household_id)
);

-- ── RLS va ruxsatlar ────────────────────────────────────────────────────────
ALTER TABLE pocket_money_rules ENABLE ROW LEVEL SECURITY;
CREATE POLICY pocket_money_rules_select ON pocket_money_rules FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY pocket_money_rules_insert ON pocket_money_rules FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_manage_household_ids())
              AND created_by IN (SELECT app_member_ids()));
CREATE POLICY pocket_money_rules_update ON pocket_money_rules FOR UPDATE TO rozgor_app
  USING (household_id IN (SELECT app_manage_household_ids()))
  WITH CHECK (household_id IN (SELECT app_manage_household_ids()));
GRANT SELECT ON pocket_money_rules TO rozgor_app;
GRANT INSERT (household_id, account_id, to_account_id, amount_minor, currency, frequency, weekday,
              day_of_month, starts_on, ends_on, next_due_on, note, created_by) ON pocket_money_rules TO rozgor_app;
-- Valyuta va muallif oʻzgarmaydi.
GRANT UPDATE (account_id, to_account_id, amount_minor, frequency, weekday, day_of_month, starts_on,
              ends_on, next_due_on, note, paused_at, archived_at) ON pocket_money_rules TO rozgor_app;

ALTER TABLE pocket_money_payments ENABLE ROW LEVEL SECURITY;
CREATE POLICY pocket_money_payments_select ON pocket_money_payments FOR SELECT TO rozgor_app
  USING (household_id IN (SELECT app_ledger_read_household_ids()));
CREATE POLICY pocket_money_payments_insert ON pocket_money_payments FOR INSERT TO rozgor_app
  WITH CHECK (household_id IN (SELECT app_manage_household_ids())
              AND created_by IN (SELECT app_member_ids()));
-- Yangilash va oʻchirish yoʻq: oʻtkazma oʻchirilganda bogʻlanishni baza oʻzi uzadi (ON DELETE SET NULL).
GRANT SELECT ON pocket_money_payments TO rozgor_app;
GRANT INSERT (household_id, rule_id, due_on, transaction_id, created_by) ON pocket_money_payments TO rozgor_app;

-- ── Xabarnomalar ────────────────────────────────────────────────────────────
-- `pocket_money` («Choʻntak puli keldi») oʻtkazma bilan bitta tranzaksiyada, oʻtkazgan ota-ona
-- nomidan (foydalanuvchi yoʻlida) bolaga navbatga qoʻyiladi. Mavjud `notifications_insert`
-- siyosati qayta yozilmaydi (boshqa migratsiyalar ham uni kengaytiradi): permissive siyosatlar
-- OR bilan birlashadi, shuning uchun alohida, tor siyosat qoʻshiladi: faqat shu tur, faqat
-- owner/adult nomidan va faqat shu xonadonning faol bola aʼzosiga. `pocket_due` eslatmasini
-- faqat rejalashtirgich (tizim yoʻli) yaratadi.
CREATE POLICY notifications_insert_pocket_money ON notifications FOR INSERT TO rozgor_app
  WITH CHECK (kind = 'pocket_money'
              AND household_id IN (SELECT app_manage_household_ids())
              AND user_id IN (SELECT m.user_id FROM memberships m
                              WHERE m.household_id = notifications.household_id AND m.role = 'child'
                                AND m.left_at IS NULL AND m.user_id IS NOT NULL));
