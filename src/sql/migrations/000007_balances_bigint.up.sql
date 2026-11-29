-- balances_bigint.up.sql
--
-- Amounts are integer minor units, and orders and trades already store them as
-- BIGINT. balances was left NUMERIC, which accepts fractional values that no
-- minor-unit amount can have.
--
-- A NUMERIC to BIGINT cast rounds, so a fraction would be quietly rounded away.
-- Refuse instead, and leave it for a person to look at.
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM balances
             WHERE available <> trunc(available) OR locked <> trunc(locked)) THEN
    RAISE EXCEPTION 'balances holds fractional amounts; fix them before converting to BIGINT';
  END IF;
END $$;

ALTER TABLE balances
  ALTER COLUMN available TYPE BIGINT USING available::BIGINT,
  ALTER COLUMN locked    TYPE BIGINT USING locked::BIGINT;
