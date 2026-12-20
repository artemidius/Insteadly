-- 0017_notifications_production.sql — Stage 7E PR1: approved confirmation categories,
-- versioned notification policy support and per-category optional preferences.
-- Additive; depends on 0009 and 0015, no seeds, no recipient addresses, no message
-- content. The production enablement still requires explicit owner/counsel/batch
-- gates outside this schema change.

ALTER TABLE notification_preferences
    ADD COLUMN category_preferences text NOT NULL DEFAULT '{}';

CREATE TABLE email_feedback_pending (
    provider_message_id text PRIMARY KEY,
    kind                text NOT NULL,
    created_at          timestamptz NOT NULL,
    CONSTRAINT email_feedback_pending_kind_check CHECK (kind IN ('bounce', 'complaint'))
);

ALTER TABLE notification_events DROP CONSTRAINT notification_events_kind_check;
ALTER TABLE notification_events ADD CONSTRAINT notification_events_kind_check CHECK (kind IN (
    'call_outcome', 'credit_expiring', 'credit_expired',
    'withdrawal_received', 'withdrawal_status', 'withdrawal_refunded',
    'withdrawal_rejected', 'withdrawal_closed_no_refund'
));

ALTER TABLE notification_events DROP CONSTRAINT notification_events_subject_check;
ALTER TABLE notification_events ADD CONSTRAINT notification_events_subject_check CHECK (subject_type IN (
    'call_request', 'credit_lot', 'withdrawal_request'
));

ALTER TABLE notification_events DROP CONSTRAINT notification_events_call_check;
ALTER TABLE notification_events DROP CONSTRAINT notification_events_credit_check;
ALTER TABLE notification_events ADD CONSTRAINT notification_events_shape_check CHECK (
    (kind = 'call_outcome' AND subject_type = 'call_request' AND outcome <> '' AND credit_expires_at IS NULL) OR
    (kind IN ('credit_expiring', 'credit_expired') AND subject_type = 'credit_lot' AND outcome = '' AND credit_expires_at IS NOT NULL) OR
    (kind IN ('withdrawal_received', 'withdrawal_status', 'withdrawal_refunded',
              'withdrawal_rejected', 'withdrawal_closed_no_refund')
     AND subject_type = 'withdrawal_request' AND outcome = '' AND credit_expires_at IS NULL)
);

ALTER TABLE notification_email_outbox DROP CONSTRAINT notification_email_outbox_kind_check;
ALTER TABLE notification_email_outbox ADD CONSTRAINT notification_email_outbox_kind_check CHECK (kind IN (
    'call_outcome', 'credit_expiring', 'credit_expired',
    'withdrawal_received', 'withdrawal_status', 'withdrawal_refunded',
    'withdrawal_rejected', 'withdrawal_closed_no_refund'
));

CREATE INDEX withdrawal_requests_notification_received_idx
    ON withdrawal_requests (created_at, id);
CREATE INDEX withdrawal_requests_notification_closed_idx
    ON withdrawal_requests (closed_at, id)
    WHERE closed_at IS NOT NULL;
