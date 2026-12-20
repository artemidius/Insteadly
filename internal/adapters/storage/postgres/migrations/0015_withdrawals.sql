-- 0015_withdrawals.sql — Stage 7C PR2: owner-scoped withdrawal requests and durable
-- receipts, their append-only audit trail, and individual provider refund records.
-- Additive; no existing table is changed and no rows are seeded. No card or health data
-- is stored here. The request hold is a status-based availability flag, not a ledger
-- mutation; provider refund execution is PR3. This migration is unreleased (PR2 unmerged);
-- no durable store is known to have applied an earlier branch revision. If one is found,
-- add a follow-up migration instead of editing this file again.

CREATE TABLE withdrawal_requests (
    id                    text PRIMARY KEY,
    user_id               text NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    purchase_id           text NOT NULL REFERENCES purchases(id) ON DELETE RESTRICT,
    receipt_reference     text NOT NULL,
    source                text NOT NULL,
    source_evidence       text NOT NULL DEFAULT '',
    status                text NOT NULL,
    idempotency_key       text NOT NULL,
    policy_version        text NOT NULL,
    terms_version         text NOT NULL,
    calculation_version   text NOT NULL,
    currency              text NOT NULL,
    granted_credits       integer NOT NULL CHECK (granted_credits >= 0),
    unused_credits        integer NOT NULL DEFAULT 0 CHECK (unused_credits >= 0),
    consumed_credits      integer NOT NULL DEFAULT 0 CHECK (consumed_credits >= 0),
    expired_credits       integer NOT NULL DEFAULT 0 CHECK (expired_credits >= 0),
    captured_gross_minor  bigint NOT NULL DEFAULT 0 CHECK (captured_gross_minor >= 0),
    prior_refunded_minor  bigint NOT NULL DEFAULT 0 CHECK (prior_refunded_minor >= 0),
    refund_amount_minor   bigint NOT NULL DEFAULT 0 CHECK (refund_amount_minor >= 0),
    requested_at          timestamptz NOT NULL,
    approved_at           timestamptz,
    closed_at             timestamptz,
    last_actor            text NOT NULL DEFAULT '',
    last_reason           text NOT NULL DEFAULT '',
    created_at            timestamptz NOT NULL,
    updated_at            timestamptz NOT NULL,
    CONSTRAINT withdrawal_requests_source_check CHECK (source IN ('account', 'email', 'post')),
    CONSTRAINT withdrawal_requests_status_check CHECK (status IN (
        'received', 'under_review', 'manual_review', 'approved',
        'refunded', 'closed_no_refund', 'rejected'
    )),
    CONSTRAINT withdrawal_requests_currency_check CHECK (currency ~ '^[A-Z]{3}$'),
    CONSTRAINT withdrawal_requests_idempotency_unique UNIQUE (user_id, idempotency_key),
    CONSTRAINT withdrawal_requests_receipt_unique UNIQUE (receipt_reference)
);
CREATE INDEX withdrawal_requests_owner_idx ON withdrawal_requests (user_id, created_at DESC, id DESC);
CREATE INDEX withdrawal_requests_purchase_idx ON withdrawal_requests (purchase_id, created_at DESC);
CREATE UNIQUE INDEX withdrawal_requests_active_purchase_idx ON withdrawal_requests (purchase_id)
    WHERE status IN ('received', 'under_review', 'manual_review', 'approved');

CREATE TABLE withdrawal_request_events (
    id          text PRIMARY KEY,
    request_id  text NOT NULL REFERENCES withdrawal_requests(id) ON DELETE RESTRICT,
    user_id     text NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    actor       text NOT NULL,
    actor_kind  text NOT NULL,
    action      text NOT NULL,
    reason      text NOT NULL DEFAULT '',
    idempotency_key text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL,
    CONSTRAINT withdrawal_request_events_actor_kind_check CHECK (actor_kind IN ('owner', 'operator', 'system'))
);
CREATE INDEX withdrawal_request_events_request_idx ON withdrawal_request_events (request_id, created_at, id);
CREATE INDEX withdrawal_request_events_owner_idx ON withdrawal_request_events (user_id, created_at, id);
-- Operator approve/reject commands persist their idempotency key on the audit event.
-- A non-empty key is globally unique so a replay cannot be applied to another request/action.
CREATE UNIQUE INDEX withdrawal_request_events_idempotency_idx ON withdrawal_request_events (idempotency_key)
    WHERE idempotency_key <> '';

-- Financial audit events are immutable at the database level, like operator_audit_events.
CREATE OR REPLACE FUNCTION withdrawal_request_events_append_only() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'withdrawal_request_events is append-only';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER withdrawal_request_events_no_update_delete
    BEFORE UPDATE OR DELETE ON withdrawal_request_events
    FOR EACH ROW EXECUTE FUNCTION withdrawal_request_events_append_only();

-- Individual provider refunds, separate from purchases.refunded_amount_minor. PR2 writes
-- no provider refund; PR3 records provider-confirmed results through the service.
CREATE TABLE provider_refund_records (
    id                   text PRIMARY KEY,
    withdrawal_request_id text NOT NULL REFERENCES withdrawal_requests(id) ON DELETE RESTRICT,
    purchase_id          text NOT NULL REFERENCES purchases(id) ON DELETE RESTRICT,
    user_id              text NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    provider             text NOT NULL,
    provider_refund_id   text NOT NULL,
    amount_minor         bigint NOT NULL CHECK (amount_minor > 0),
    currency             text NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    status               text NOT NULL,
    provider_created_at  timestamptz,
    created_at           timestamptz NOT NULL,
    updated_at           timestamptz NOT NULL,
    CONSTRAINT provider_refund_records_status_check CHECK (status IN ('pending', 'succeeded', 'failed', 'canceled')),
    CONSTRAINT provider_refund_records_provider_unique UNIQUE (provider_refund_id)
);
CREATE INDEX provider_refund_records_request_idx ON provider_refund_records (withdrawal_request_id, created_at);
CREATE INDEX provider_refund_records_purchase_idx ON provider_refund_records (purchase_id, created_at);
CREATE INDEX provider_refund_records_owner_idx ON provider_refund_records (user_id, created_at);
