-- Roʻzgʻor 0016: xonadondan ketgan aʼzoga atalgan, hal qilinmagan tasdiqlar bekor qilinadi.
--
-- Nega:
--   * Amal tasdiqni bitta aniq aʼzodan soʻraydi (`confirm_member_id`) va uni faqat oʻsha aʼzo hal
--     qiladi (`app_decide_confirmation`). Aʼzo xonadondan chiqsa yoki chiqarilsa, u xonadonni
--     endi koʻrmaydi, boshqa hech kim esa hal qila olmaydi — amal abadiy "kutilmoqda" boʻlib qolardi.
--   * Shu migratsiyadan boshlab ilova buni chiqish paytida oʻzi qiladi (`ledger.MemberLeft`): aʼzo
--     ketgan tranzaksiyaning oʻzida unga atalgan `pending` tasdiqlar `none` boʻladi va har biriga
--     `transaction.confirm_cancel` audit yozuvi qoʻshiladi. Bu migratsiya oʻsha qoidani
--     oldinroq ketgan aʼzolarga bir marta qoʻllaydi. Audit muallifi — tizim (`actor_member_id` NULL).
--   * Pul harakatlanmaydi: tasdiq hech qachon balansni toʻxtatmagan; yozuvlar (`postings`) va
--     summalarga tegilmaydi. Tasdiqlangan va rad etilganlar oʻz holicha qoladi.
--   * Sxema oʻzgarmaydi, yangi jadval yoʻq.

WITH cancelled AS (
  UPDATE transactions t
  SET confirm_status = 'none', confirm_member_id = NULL, confirm_decided_at = NULL
  FROM memberships m
  WHERE m.id = t.confirm_member_id AND m.household_id = t.household_id
    AND t.confirm_status = 'pending' AND m.left_at IS NOT NULL
  RETURNING t.id, t.household_id, m.id AS member_id
)
INSERT INTO audit_log (household_id, actor_member_id, action, entity_id, before, after)
SELECT household_id, NULL, 'transaction.confirm_cancel', id,
       jsonb_build_object('confirmStatus', 'pending', 'confirmMemberId', member_id),
       jsonb_build_object('confirmStatus', 'none')
FROM cancelled;
