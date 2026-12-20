-- 0018_support_requests.sql — Stage 7E PR2: authenticated owner-scoped support requests
-- with a durable receipt, optional bounded message, operator email/post intake and an
-- append-only request event history. Additive; no rows are seeded. Staff metadata reads
-- and message reads reuse the existing allowlist/JIT-grant/append-only audit tables.
-- No health/card data, no attachments, no free-text search and no mail sending live here.

CREATE TABLE support_requests (
    id               text PRIMARY KEY,
    user_id          text NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    receipt_reference text NOT NULL,
    category         text NOT NULL,
    message          text NOT NULL DEFAULT '',
    source           text NOT NULL,
    source_evidence  text NOT NULL DEFAULT '',
    status           text NOT NULL,
    idempotency_key  text NOT NULL,
    created_at       timestamptz NOT NULL,
    updated_at       timestamptz NOT NULL,
    closed_at        timestamptz,
    last_actor       text NOT NULL DEFAULT '',
    last_reason_code text NOT NULL DEFAULT '',
    CONSTRAINT support_requests_source_check CHECK (source IN ('account', 'email', 'post')),
    CONSTRAINT support_requests_category_check CHECK (category IN (
        'account', 'call', 'credits', 'technical', 'privacy', 'other'
    )),
    CONSTRAINT support_requests_status_check CHECK (status IN (
        'received', 'under_review', 'resolved', 'closed'
    )),
    CONSTRAINT support_requests_message_length_check CHECK (char_length(message) <= 2000),
    CONSTRAINT support_requests_evidence_length_check CHECK (char_length(source_evidence) <= 500),
    CONSTRAINT support_requests_reason_check CHECK (last_reason_code IN (
        '', 'owner_request', 'operator_intake', 'triage', 'handled',
        'duplicate', 'withdrawn', 'no_response', 'spam'
    )),
    CONSTRAINT support_requests_receipt_unique UNIQUE (receipt_reference),
    CONSTRAINT support_requests_idempotency_unique UNIQUE (user_id, idempotency_key)
);
CREATE INDEX support_requests_owner_idx ON support_requests (user_id, created_at DESC, id DESC);
CREATE INDEX support_requests_queue_idx ON support_requests (created_at DESC, id DESC);

-- request_id is intentionally not a foreign key: the append-only event history is
-- classified as retained support audit and must survive a later approved deletion of the
-- request row (mirroring operator_audit_events, which has no subject FK).
CREATE TABLE support_request_events (
    id          text PRIMARY KEY,
    request_id  text NOT NULL,
    user_id     text NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    actor       text NOT NULL,
    actor_kind  text NOT NULL,
    action      text NOT NULL,
    reason_code text NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL,
    CONSTRAINT support_request_events_actor_kind_check CHECK (actor_kind IN ('owner', 'operator', 'system')),
    CONSTRAINT support_request_events_action_check CHECK (action IN ('submitted', 'recorded', 'status_changed')),
    CONSTRAINT support_request_events_reason_check CHECK (reason_code IN (
        'owner_request', 'operator_intake', 'triage', 'handled',
        'duplicate', 'withdrawn', 'no_response', 'spam'
    ))
);
CREATE INDEX support_request_events_request_idx ON support_request_events (request_id, created_at, id);
CREATE INDEX support_request_events_owner_idx ON support_request_events (user_id, created_at, id);

-- The request event history is immutable at the database level.
CREATE OR REPLACE FUNCTION support_request_events_append_only() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'support_request_events is append-only';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER support_request_events_no_update_delete
    BEFORE UPDATE OR DELETE ON support_request_events
    FOR EACH ROW EXECUTE FUNCTION support_request_events_append_only();

-- Support-request metadata access uses the existing allowlist; message content is a new
-- JIT subject/scope pair. Existing grants remain unchanged.
ALTER TABLE support_access_grants DROP CONSTRAINT support_access_grants_subject_check;
ALTER TABLE support_access_grants ADD CONSTRAINT support_access_grants_subject_check
    CHECK (subject_type IN ('call_request', 'purchase', 'credit_lot', 'support_request'));
ALTER TABLE support_access_grants DROP CONSTRAINT support_access_grants_scope_check;
ALTER TABLE support_access_grants ADD CONSTRAINT support_access_grants_scope_check
    CHECK (scope IN ('metadata', 'transcript', 'credits', 'message'));
ALTER TABLE support_access_grants ADD CONSTRAINT support_access_grants_support_request_scope_check
    CHECK (subject_type <> 'support_request' OR scope = 'message');
ALTER TABLE support_access_grants ADD CONSTRAINT support_access_grants_message_subject_check
    CHECK (scope <> 'message' OR subject_type = 'support_request');
