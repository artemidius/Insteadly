-- 0011_retention_deletion.sql — Stage 5B: retention policy state, holds, bounded runs,
-- account-deletion data state/proof, synchronous export audit, audited abuse
-- restrictions and detached financial request references. Additive, depends on 0010,
-- no seeds, no legal/retention periods, no version 3.

-- Financial records stay for reconciliation; deleting a health call request must not
-- cascade into purchases/credit state. Only the request reference detaches.
ALTER TABLE credit_reservations ALTER COLUMN request_id DROP NOT NULL;
ALTER TABLE credit_reservations DROP CONSTRAINT IF EXISTS credit_reservations_request_id_fkey;
ALTER TABLE credit_reservations ADD CONSTRAINT credit_reservations_request_id_fkey
    FOREIGN KEY (request_id) REFERENCES call_requests(id) ON DELETE SET NULL;
ALTER TABLE credit_ledger_entries DROP CONSTRAINT IF EXISTS credit_ledger_entries_request_id_fkey;
ALTER TABLE credit_ledger_entries ADD CONSTRAINT credit_ledger_entries_request_id_fkey
    FOREIGN KEY (request_id) REFERENCES call_requests(id) ON DELETE SET NULL;

-- Extend the Stage 2 request with the data-deletion job state. Existing rows default to
-- pending; only rows with identity_deleted_at are eligible for the job.
ALTER TABLE account_deletion_requests
    ADD COLUMN data_state text NOT NULL DEFAULT 'pending',
    ADD COLUMN data_attempts integer NOT NULL DEFAULT 0 CHECK (data_attempts >= 0),
    ADD COLUMN last_error_class text NOT NULL DEFAULT '',
    ADD COLUMN policy_version text NOT NULL DEFAULT '',
    ADD COLUMN data_completed_at timestamptz,
    ADD COLUMN data_lease_owner text NOT NULL DEFAULT '',
    ADD COLUMN data_lease_until timestamptz;
ALTER TABLE account_deletion_requests ADD CONSTRAINT account_deletion_requests_data_state_check
    CHECK (data_state IN ('pending', 'running', 'blocked', 'completed'));
CREATE INDEX account_deletion_requests_data_state_idx
    ON account_deletion_requests (data_state, data_lease_until, requested_at);

CREATE TABLE account_deletion_steps (
    user_id       text NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    data_class    text NOT NULL,
    state         text NOT NULL,
    rows_deleted  integer NOT NULL DEFAULT 0 CHECK (rows_deleted >= 0),
    rows_retained integer NOT NULL DEFAULT 0 CHECK (rows_retained >= 0),
    error_class   text NOT NULL DEFAULT '',
    updated_at    timestamptz NOT NULL,
    PRIMARY KEY (user_id, data_class),
    CONSTRAINT account_deletion_steps_state_check
        CHECK (state IN ('pending', 'running', 'done', 'blocked', 'retained', 'failed'))
);

CREATE TABLE retention_runs (
    id             text PRIMARY KEY,
    policy_version text NOT NULL,
    started_at     timestamptz NOT NULL,
    completed_at   timestamptz,
    dry_run        boolean NOT NULL,
    state          text NOT NULL,
    counts         jsonb NOT NULL DEFAULT '{}'::jsonb,
    error_class    text NOT NULL DEFAULT '',
    actor          text NOT NULL DEFAULT '',
    reason         text NOT NULL DEFAULT '',
    CONSTRAINT retention_runs_state_check CHECK (state IN ('running', 'completed', 'failed'))
);
CREATE INDEX retention_runs_started_idx ON retention_runs (started_at DESC, id DESC);

-- user_id may be '*' for an all-user hold. No FK so the wildcard row is representable;
-- holds are operator state, not user content.
CREATE TABLE retention_holds (
    id          text PRIMARY KEY,
    user_id     text NOT NULL,
    data_class  text NOT NULL,
    reason_code text NOT NULL,
    ticket_ref  text NOT NULL,
    actor       text NOT NULL,
    placed_at   timestamptz NOT NULL,
    expires_at  timestamptz,
    released_at timestamptz,
    released_by text NOT NULL DEFAULT ''
);
CREATE INDEX retention_holds_active_idx
    ON retention_holds (data_class, user_id, released_at, expires_at);

CREATE TABLE account_data_exports (
    id             text PRIMARY KEY,
    user_id        text NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    format_version text NOT NULL,
    requested_at   timestamptz NOT NULL,
    completed_at   timestamptz,
    byte_size      bigint NOT NULL DEFAULT 0 CHECK (byte_size >= 0),
    state          text NOT NULL,
    error_class    text NOT NULL DEFAULT '',
    counts         jsonb NOT NULL DEFAULT '{}'::jsonb,
    CONSTRAINT account_data_exports_state_check CHECK (state IN ('pending', 'completed', 'failed'))
);
CREATE INDEX account_data_exports_owner_idx ON account_data_exports (user_id, requested_at DESC, id DESC);

CREATE TABLE account_restrictions (
    user_id     text NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    scope       text NOT NULL,
    reason_code text NOT NULL,
    ticket_ref  text NOT NULL,
    actor       text NOT NULL,
    created_at  timestamptz NOT NULL,
    expires_at  timestamptz,
    released_at timestamptz,
    released_by text NOT NULL DEFAULT '',
    PRIMARY KEY (user_id, scope),
    CONSTRAINT account_restrictions_scope_check CHECK (scope IN ('calls', 'checkout'))
);
CREATE INDEX account_restrictions_active_idx
    ON account_restrictions (scope, released_at, expires_at);

CREATE TABLE retention_scheduler_lease (
    id          text PRIMARY KEY,
    owner       text NOT NULL,
    lease_until timestamptz NOT NULL,
    updated_at  timestamptz NOT NULL,
    CONSTRAINT retention_scheduler_lease_singleton CHECK (id = 'retention')
);

-- Scan indexes for retention batches.
CREATE INDEX transcript_segments_retention_idx
    ON transcript_segments (retention_expires_at, id)
    WHERE retention_expires_at IS NOT NULL;
CREATE INDEX call_requests_terminal_scan_idx
    ON call_requests (status, completed_at, cancelled_at, updated_at)
    WHERE status IN ('completed', 'cancelled');
CREATE INDEX notification_events_created_idx ON notification_events (created_at, id);
CREATE INDEX notification_email_outbox_created_idx ON notification_email_outbox (created_at, id);
CREATE INDEX in_app_notifications_created_idx ON in_app_notifications (created_at, id);
CREATE INDEX email_suppressions_created_idx ON email_suppressions (created_at);
CREATE INDEX legal_acceptances_accepted_idx ON legal_acceptances (accepted_at);
