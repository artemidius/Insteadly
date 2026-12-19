-- 0009_notifications.sql — Stage 5A: durable notification events, preferences, in-app
-- read model, email outbox, keyed suppressions and source watermarks.
-- Additive, depends on 0008, no seeds, no recipient addresses, no health/card/transcript
-- content, no version 3.

CREATE TABLE notification_events (
    id                text PRIMARY KEY,
    user_id           text NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    kind              text NOT NULL,
    subject_type      text NOT NULL,
    subject_id        text NOT NULL,
    outcome           text NOT NULL DEFAULT '',
    credit_expires_at timestamptz,
    occurred_at       timestamptz NOT NULL,
    created_at        timestamptz NOT NULL,
    dedupe_key        text NOT NULL UNIQUE,
    CONSTRAINT notification_events_kind_check CHECK (kind IN ('call_outcome', 'credit_expiring', 'credit_expired')),
    CONSTRAINT notification_events_subject_check CHECK (subject_type IN ('call_request', 'credit_lot')),
    CONSTRAINT notification_events_outcome_check CHECK (outcome IN ('', 'booked', 'callback_needed', 'failed', 'aborted')),
    CONSTRAINT notification_events_call_check CHECK (
        kind <> 'call_outcome' OR (subject_type = 'call_request' AND outcome <> '' AND credit_expires_at IS NULL)),
    CONSTRAINT notification_events_credit_check CHECK (
        kind = 'call_outcome' OR (subject_type = 'credit_lot' AND outcome = '' AND credit_expires_at IS NOT NULL))
);
CREATE INDEX notification_events_owner_idx ON notification_events (user_id, created_at DESC, id DESC);

CREATE TABLE notification_preferences (
    user_id               text PRIMARY KEY REFERENCES users(id) ON DELETE RESTRICT,
    locale                text NOT NULL DEFAULT '',
    call_outcomes_email   boolean NOT NULL,
    call_outcomes_in_app  boolean NOT NULL,
    credit_expiry_email   boolean NOT NULL,
    credit_expiry_in_app  boolean NOT NULL,
    updated_at            timestamptz NOT NULL
);

CREATE TABLE in_app_notifications (
    id                text PRIMARY KEY,
    event_id          text NOT NULL UNIQUE REFERENCES notification_events(id) ON DELETE RESTRICT,
    user_id           text NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    kind              text NOT NULL,
    outcome           text NOT NULL DEFAULT '',
    subject_type      text NOT NULL,
    subject_id        text NOT NULL,
    credit_expires_at timestamptz,
    created_at        timestamptz NOT NULL,
    read_at           timestamptz
);
CREATE INDEX in_app_notifications_owner_idx
    ON in_app_notifications (user_id, created_at DESC, id DESC);

CREATE TABLE notification_email_outbox (
    id                  text PRIMARY KEY,
    event_id            text NOT NULL UNIQUE REFERENCES notification_events(id) ON DELETE RESTRICT,
    user_id             text NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    kind                text NOT NULL,
    state               text NOT NULL DEFAULT 'pending',
    attempts            integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at     timestamptz NOT NULL,
    lease_owner         text NOT NULL DEFAULT '',
    lease_until         timestamptz,
    last_error_class    text NOT NULL DEFAULT '',
    provider_message_id text NOT NULL DEFAULT '',
    recipient_hash      text NOT NULL DEFAULT '',
    created_at          timestamptz NOT NULL,
    updated_at          timestamptz NOT NULL,
    sent_at             timestamptz,
    CONSTRAINT notification_email_outbox_state_check
        CHECK (state IN ('pending', 'sending', 'retry', 'sent', 'failed', 'suppressed', 'cancelled')),
    CONSTRAINT notification_email_outbox_kind_check
        CHECK (kind IN ('call_outcome', 'credit_expiring', 'credit_expired'))
);
CREATE INDEX notification_email_outbox_due_idx
    ON notification_email_outbox (state, next_attempt_at, id);
CREATE INDEX notification_email_outbox_lease_idx
    ON notification_email_outbox (lease_until)
    WHERE state = 'sending';
CREATE INDEX notification_email_outbox_provider_idx
    ON notification_email_outbox (provider_message_id)
    WHERE provider_message_id <> '';
CREATE INDEX notification_email_outbox_user_idx
    ON notification_email_outbox (user_id, state);

CREATE TABLE email_suppressions (
    recipient_hash text PRIMARY KEY,
    reason         text NOT NULL,
    source         text NOT NULL,
    created_at     timestamptz NOT NULL,
    CONSTRAINT email_suppressions_reason_check CHECK (reason IN ('bounce', 'complaint'))
);

CREATE TABLE notification_source_state (
    source       text PRIMARY KEY,
    watermark_at timestamptz NOT NULL,
    watermark_id text NOT NULL DEFAULT '',
    updated_at   timestamptz NOT NULL
);

CREATE TABLE notification_dispatch_lease (
    id         text PRIMARY KEY,
    owner      text NOT NULL,
    lease_until timestamptz NOT NULL,
    updated_at timestamptz NOT NULL,
    CONSTRAINT notification_dispatch_lease_singleton CHECK (id = 'dispatcher')
);

-- Scan indexes on committed Stage 4 source tables; no column/constraint changes.
CREATE INDEX call_requests_completed_scan_idx
    ON call_requests (completed_at, id)
    WHERE status = 'completed';
CREATE INDEX credit_ledger_entries_expire_scan_idx
    ON credit_ledger_entries (created_at, id)
    WHERE kind = 'expire';
CREATE INDEX credit_lots_expiry_scan_idx
    ON credit_lots (expires_at, id);
