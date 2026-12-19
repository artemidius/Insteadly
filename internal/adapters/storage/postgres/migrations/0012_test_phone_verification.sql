-- 0012_test_phone_verification.sql — Stage 6C: additive marker for the isolated,
-- non-production test-only phone fallback. It is never set by the provider path and
-- never authorizes a real call. Remove with the fallback in a follow-up. No seeds.
ALTER TABLE users ADD COLUMN IF NOT EXISTS test_phone_verified_at timestamptz;
