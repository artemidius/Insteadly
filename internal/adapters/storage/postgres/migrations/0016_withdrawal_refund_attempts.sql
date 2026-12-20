-- 0016_withdrawal_refund_attempts.sql — Stage 7C PR3: durable explicit provider refund
-- attempts for an approved withdrawal. The attempt is inserted under the user lock before
-- any provider call so an in-flight call or ambiguous API error can block abandonment and
-- a later provider result still settles the request. New attempts (and new provider
-- idempotency keys) are created only after a terminal failed/canceled attempt; retries of
-- an uncertain attempt reuse the same row/key. No card or health data is stored here.
-- Additive; no existing table is changed and no rows are seeded.

CREATE TABLE withdrawal_refund_attempts (
    id                       text PRIMARY KEY,
    withdrawal_request_id    text NOT NULL REFERENCES withdrawal_requests(id) ON DELETE RESTRICT,
    purchase_id              text NOT NULL REFERENCES purchases(id) ON DELETE RESTRICT,
    user_id                  text NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    attempt_number           integer NOT NULL CHECK (attempt_number > 0),
    provider_idempotency_key text NOT NULL,
    operator_idempotency_key text NOT NULL DEFAULT '',
    state                    text NOT NULL,
    provider_refund_id       text NOT NULL DEFAULT '',
    actor                    text NOT NULL DEFAULT '',
    reason                   text NOT NULL DEFAULT '',
    created_at               timestamptz NOT NULL,
    updated_at               timestamptz NOT NULL,
    CONSTRAINT withdrawal_refund_attempts_state_check CHECK (state IN (
        'in_progress', 'submitted', 'failed', 'canceled', 'succeeded'
    )),
    CONSTRAINT withdrawal_refund_attempts_number_unique UNIQUE (withdrawal_request_id, attempt_number),
    CONSTRAINT withdrawal_refund_attempts_provider_key_unique UNIQUE (provider_idempotency_key)
);
CREATE INDEX withdrawal_refund_attempts_request_idx ON withdrawal_refund_attempts (withdrawal_request_id, attempt_number);
CREATE INDEX withdrawal_refund_attempts_purchase_idx ON withdrawal_refund_attempts (purchase_id, created_at);
CREATE INDEX withdrawal_refund_attempts_owner_idx ON withdrawal_refund_attempts (user_id, created_at);
CREATE INDEX withdrawal_refund_attempts_provider_refund_idx ON withdrawal_refund_attempts (provider_refund_id)
    WHERE provider_refund_id <> '';
-- A new explicit provider attempt carries its operator idempotency key. Reusing the same
-- operator key replays/conflicts instead of starting a second provider attempt.
CREATE UNIQUE INDEX withdrawal_refund_attempts_operator_key_idx ON withdrawal_refund_attempts (operator_idempotency_key)
    WHERE operator_idempotency_key <> '';
