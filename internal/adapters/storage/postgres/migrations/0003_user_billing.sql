-- 0003_user_billing.sql — Stripe Billing/Invoicing state mirrored onto an account.
-- Stripe remains the source of truth; this is the minimal customer/subscription/invoice
-- link used by the authenticated API and Billing webhooks.
ALTER TABLE users
    ADD COLUMN IF NOT EXISTS billing jsonb;
