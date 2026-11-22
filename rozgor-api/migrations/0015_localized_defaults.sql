-- Roʻzgʻor 0015: tizim oʻzi yaratadigan standart nomlar — yaratgan odamning tilida.
--
-- Model:
--   * Baza oʻzi yaratadigan qatorlar — xonadonning standart toifalari (`seed_household_defaults`),
--     aʼzoning shaxsiy "Naqd pul" hamyoni (`seed_member_defaults`), "Sirli xarajat"
--     (`app_secret_category`) va "Ota-onaga yordam" (`app_parents_help_category`) — oʻzbekcha (lotin)
--     nom bilan yoziladi. Ilova ularni shu qatorni yaratgan amalni bajargan foydalanuvchining tilida
--     yozadi: xonadon ochgan, taklifni qabul qilgan (oʻz hamyoni), virtual aʼzo qoʻshgan, birinchi
--     sirli xarajatni yoki birinchi kommunal toʻlovni yozgan odam (`internal/i18n/defaults.go`:
--     `uz` va `ru` yozilgan, `uz-Cyrl` transliteratsiya bilan hosil qilinadi).
--   * Keyin bular oddiy maʼlumot: xonadon ularni qayta nomlashi mumkin, foydalanuvchi tilini
--     oʻzgartirsa hech narsa qayta nomlanmaydi. Mavjud xonadonlarga tegilmaydi.
--   * Toifalar va hamyon yaratilgandan keyin oʻsha tranzaksiyada qayta nomlanadi (ilova roli `name`ni
--     oʻzgartira oladi). "Sirli xarajat"ni esa ilova roli oʻzgartira olmaydi (`categories_guard_secret`),
--     "Ota-onaga yordam" esa boshqa aʼzo yaratgan boʻlsa qayta nomlanmasligi kerak — shuning uchun bu
--     ikki funksiyaning nom qabul qiladigan varianti qoʻshiladi: nom faqat qator **yaratilayotganda**
--     ishlatiladi. Eski bir argumentli variantlar qoladi — deploy paytida ishlab turgan eski versiya
--     ularni chaqiradi.

-- Nom tekshiruvi: categories.name cheklovi bilan bir xil (1–60 belgi); boshqasi — oʻzbekcha standart.
CREATE FUNCTION app_default_name(p_name TEXT, p_fallback TEXT) RETURNS TEXT
LANGUAGE sql IMMUTABLE
AS $$
  SELECT CASE WHEN p_name IS NOT NULL AND char_length(btrim(p_name)) BETWEEN 1 AND 60
              THEN btrim(p_name) ELSE p_fallback END
$$;

CREATE FUNCTION app_secret_category(p_household BIGINT, p_name TEXT) RETURNS BIGINT
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp
AS $$
DECLARE
  v BIGINT;
BEGIN
  IF p_household IS NULL OR p_household NOT IN (SELECT app_ledger_write_household_ids()) THEN
    RAISE EXCEPTION 'not a ledger writer of household %', p_household
      USING ERRCODE = 'insufficient_privilege';
  END IF;
  INSERT INTO categories (household_id, kind, name, icon, system_key, sort_order, archived_at)
  VALUES (p_household, 'expense', app_default_name(p_name, 'Sirli xarajat'), 'lock', 'secret', 0, now())
  ON CONFLICT (household_id, system_key) WHERE system_key IS NOT NULL DO NOTHING;
  SELECT id INTO v FROM categories WHERE household_id = p_household AND system_key = 'secret';
  RETURN v;
END $$;

REVOKE ALL ON FUNCTION app_secret_category(BIGINT, TEXT) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_secret_category(BIGINT, TEXT) TO rozgor_app;

CREATE FUNCTION app_parents_help_category(p_household BIGINT, p_name TEXT) RETURNS BIGINT
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public, pg_temp
AS $$
DECLARE
  v_id BIGINT;
BEGIN
  IF p_household IS NULL OR p_household NOT IN (SELECT app_manage_household_ids()) THEN
    RETURN NULL;
  END IF;
  INSERT INTO categories (household_id, kind, name, icon, system_key, sort_order)
  VALUES (p_household, 'expense', app_default_name(p_name, 'Ota-onaga yordam'), 'charity', 'parents_help', 135)
  ON CONFLICT (household_id, system_key) WHERE system_key IS NOT NULL DO NOTHING
  RETURNING id INTO v_id;
  IF v_id IS NULL THEN
    SELECT id INTO v_id FROM categories WHERE household_id = p_household AND system_key = 'parents_help';
  END IF;
  RETURN v_id;
END $$;

REVOKE ALL ON FUNCTION app_parents_help_category(BIGINT, TEXT) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION app_parents_help_category(BIGINT, TEXT) TO rozgor_app;
