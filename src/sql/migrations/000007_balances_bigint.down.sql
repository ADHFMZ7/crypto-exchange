-- balances_bigint.down.sql

ALTER TABLE balances
  ALTER COLUMN available TYPE NUMERIC,
  ALTER COLUMN locked    TYPE NUMERIC;
