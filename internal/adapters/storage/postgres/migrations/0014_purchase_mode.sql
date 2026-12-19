-- 0014_purchase_mode.sql — Stage 7C PR1: stamp every purchase with its payment mode and
-- persist the provider-hosted invoice URL. All rows predating live mode are test rows:
-- test was the only checkout mode that existed. New inserts must supply mode explicitly.
-- Additive; existing purchases/lots/ledger rows are kept.

ALTER TABLE purchases ADD COLUMN mode text;
UPDATE purchases SET mode = 'test' WHERE mode IS NULL;
ALTER TABLE purchases ALTER COLUMN mode SET NOT NULL;
ALTER TABLE purchases ADD CONSTRAINT purchases_mode_check CHECK (mode IN ('test', 'live'));

ALTER TABLE purchases ADD COLUMN stripe_invoice_url text NOT NULL DEFAULT '';

CREATE INDEX purchases_owner_mode_idx ON purchases (user_id, mode, created_at DESC, id DESC);
