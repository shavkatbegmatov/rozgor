-- Roʻzgʻor 0020: kechki eslatma.
--
-- Model:
--   * `users.evening_reminder_hour` — foydalanuvchi oʻzi tanlagan soat (0–23, oʻz `timezone`ida).
--     Shu kuni hech qanday amal yozmagan boʻlsa, bot shu soatda shaxsiy chatga bitta eslatma
--     yuboradi. NULL — oʻchiq (standart): migratsiya hech kimga yoqmaydi, faqat foydalanuvchining
--     oʻzi (ilova sozlamalari, botdagi /eslatma — ikkalasi bitta servis funksiyasi orqali).
--   * Yozish — mavjud `users_update_self` siyosati ostida, faqat oʻz qatori (ustun boʻyicha ruxsat:
--     `users`ga UPDATE faqat aniq ustunlarga beriladi). `users_set_updated_at` triggeri oʻzgarmaydi:
--     soat profil maʼlumoti emas, `updated_at`ga hech narsa tayanmaydi.
--   * Eslatmani rejalashtirgich (`internal/notify/evening.go`, tizim yoʻli) soatdan boshlab ikki soat
--     ichida navbatga qoʻyadi (`evening_reminder`, kalit `evening:<mahalliy sana>` — kuniga bittadan
--     ortiq emas); oʻtkazib yuborilgan oyna (uzilish) ertasi kuni yuborilmaydi. Xonadon — bot
--     yozadigan (`default_household_id`), u tanlanmagan yoki u yerda yozish huquqi boʻlmasa — yozish
--     huquqi bor eng kichik aʼzolik (owner, adult, proxy, child; arxivlanmagan xonadonda); bunday
--     aʼzoligi yoʻq foydalanuvchiga hech narsa bormaydi.
--     Yuborishdan oldin qayta tekshiriladi: soat oʻzgarmagan, aʼzolik hali yozadigan, mahalliy sana
--     hali oʻsha va foydalanuvchi bugun (oʻz mintaqasidagi yarim tundan beri) hech bir xonadonda
--     amal yozmagan. Eslatma pul yozmaydi.
--   * `transactions_created_by_idx` — shu oxirgi tekshiruv uchun: "aʼzoliklarim yozgan, `created_at`
--     shu lahzadan keyin" — har aʼzolik uchun indeksda bitta qidiruv, xonadon tarixini oʻqimasdan.

ALTER TABLE users ADD COLUMN evening_reminder_hour SMALLINT
  CHECK (evening_reminder_hour BETWEEN 0 AND 23);

GRANT UPDATE (evening_reminder_hour) ON users TO rozgor_app;

CREATE INDEX transactions_created_by_idx ON transactions (created_by, created_at);
