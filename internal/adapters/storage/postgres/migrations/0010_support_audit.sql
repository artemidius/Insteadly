-- 0010_support_audit.sql — Stage 5A: staff allowlist, just-in-time grants and the
-- append-only, content-free operator audit. Additive, depends on 0009, no seeds, no
-- staff accounts/credentials, no version 3, no audit retention period.

CREATE TABLE support_operators (
    user_id    text PRIMARY KEY REFERENCES users(id) ON DELETE RESTRICT,
    role       text NOT NULL,
    status     text NOT NULL,
    created_at timestamptz NOT NULL,
    created_by text NOT NULL,
    revoked_at timestamptz,
    revoked_by text NOT NULL DEFAULT '',
    CONSTRAINT support_operators_role_check CHECK (role IN ('support_agent', 'privacy_admin')),
    CONSTRAINT support_operators_status_check CHECK (status IN ('active', 'revoked'))
);

CREATE TABLE support_access_grants (
    id                 text PRIMARY KEY,
    operator_user_id   text NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    subject_type       text NOT NULL,
    subject_id         text NOT NULL,
    scope              text NOT NULL,
    ticket_ref         text NOT NULL,
    reason             text NOT NULL,
    created_by_user_id text NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at         timestamptz NOT NULL,
    expires_at         timestamptz NOT NULL,
    revoked_at         timestamptz,
    revoked_by         text NOT NULL DEFAULT '',
    CONSTRAINT support_access_grants_subject_check CHECK (subject_type IN ('call_request', 'purchase', 'credit_lot')),
    CONSTRAINT support_access_grants_scope_check CHECK (scope IN ('metadata', 'transcript', 'credits')),
    CONSTRAINT support_access_grants_expiry_check CHECK (expires_at > created_at)
);
CREATE INDEX support_access_grants_operator_idx
    ON support_access_grants (operator_user_id, revoked_at, expires_at);
CREATE INDEX support_access_grants_subject_idx
    ON support_access_grants (subject_type, subject_id, revoked_at, expires_at);

-- No FK to subjects or users: audit survives account deletion. The core/storage port
-- is insert/list only; the trigger rejects UPDATE and DELETE.
CREATE TABLE operator_audit_events (
    id            text PRIMARY KEY,
    occurred_at   timestamptz NOT NULL,
    actor_kind    text NOT NULL,
    actor_user_id text NOT NULL DEFAULT '',
    actor_role    text NOT NULL DEFAULT '',
    action        text NOT NULL,
    subject_type  text NOT NULL DEFAULT '',
    subject_id    text NOT NULL DEFAULT '',
    grant_id      text NOT NULL DEFAULT '',
    request_id    text NOT NULL DEFAULT '',
    outcome       text NOT NULL,
    reason_code   text NOT NULL,
    metadata      jsonb NOT NULL DEFAULT '{}'::jsonb
);
CREATE INDEX operator_audit_events_scan_idx ON operator_audit_events (occurred_at DESC, id DESC);
CREATE INDEX operator_audit_events_subject_idx ON operator_audit_events (subject_type, subject_id);

CREATE OR REPLACE FUNCTION operator_audit_events_append_only() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'operator_audit_events is append-only';
END;
$$ LANGUAGE plpgsql;

CREATE TRIGGER operator_audit_events_no_update_delete
    BEFORE UPDATE OR DELETE ON operator_audit_events
    FOR EACH ROW EXECUTE FUNCTION operator_audit_events_append_only();
