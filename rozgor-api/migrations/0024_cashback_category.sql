-- Roʻzgʻor 0024: «Keshbek» daromad toifasi (standart tizim toifasi).
--
-- Bogʻlangan keshbek (`cashbackMinor` bilan xarajat yozilganda) shu toifaga
-- alohida daromad amali boʻlib tushadi va asosiy xarajat oʻchirilganda u bilan birga oʻchadi.

ALTER FUNCTION seed_household_defaults(BIGINT, BIGINT) RENAME TO seed_household_defaults_v2;

CREATE OR REPLACE FUNCTION seed_household_defaults(p_household BIGINT, p_member BIGINT) RETURNS void
LANGUAGE plpgsql
AS $$
BEGIN
  PERFORM seed_household_defaults_v2(p_household, p_member);
  INSERT INTO categories (household_id, kind, name, icon, system_key, sort_order)
  VALUES (p_household, 'income', 'Keshbek', 'gift', 'cashback', 45)
  ON CONFLICT (household_id, system_key) WHERE system_key IS NOT NULL DO NOTHING;
END $$;

REVOKE ALL ON FUNCTION seed_household_defaults(BIGINT, BIGINT) FROM PUBLIC;
REVOKE ALL ON FUNCTION seed_household_defaults_v2(BIGINT, BIGINT) FROM PUBLIC;

INSERT INTO categories (household_id, kind, name, icon, system_key, sort_order)
SELECT h.id, 'income', 'Keshbek', 'gift', 'cashback', 45
FROM households h
ON CONFLICT (household_id, system_key) WHERE system_key IS NOT NULL DO NOTHING;
