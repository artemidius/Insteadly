-- 0013_drop_test_phone_verification.sql — Stage 7B PR 1: remove the isolated test-only
-- phone fallback marker. Clear only test-only phone numbers that never had provider
-- verification, then drop the marker column. Irreversible data removal: back up and
-- review before a production apply. No seeds.
UPDATE users
SET phone_number = NULL
WHERE test_phone_verified_at IS NOT NULL AND phone_verified_at IS NULL;

ALTER TABLE users DROP COLUMN IF EXISTS test_phone_verified_at;
