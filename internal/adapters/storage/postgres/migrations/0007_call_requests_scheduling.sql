-- 0007_call_requests_scheduling.sql — Stage 4A: call-request scheduling, durable call
-- attempts, structured outcomes, appointments and the operator dialing switch.
-- Additive, depends on 0005/0006, no seeds, no version 3.

ALTER TABLE call_requests
    ADD COLUMN locale text NOT NULL DEFAULT '',
    ADD COLUMN outcome jsonb,
    ADD COLUMN next_attempt_at timestamptz,
    ADD COLUMN attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0),
    ADD COLUMN blocked_reason text NOT NULL DEFAULT '',
    ADD COLUMN lease_owner text NOT NULL DEFAULT '',
    ADD COLUMN lease_until timestamptz,
    ADD COLUMN completed_at timestamptz,
    ADD COLUMN cancel_requested_at timestamptz,
    ADD COLUMN cancelled_at timestamptz,
    ADD COLUMN cancelled_by text NOT NULL DEFAULT '';

UPDATE call_requests r
SET locale = c.locale
FROM call_cards c
WHERE c.id = r.card_id AND r.locale = '';

ALTER TABLE call_requests DROP CONSTRAINT call_requests_status_check;
ALTER TABLE call_requests ADD CONSTRAINT call_requests_status_check
    CHECK (status IN ('confirmed', 'needs_credits', 'scheduled', 'calling', 'completed', 'cancelled'));
ALTER TABLE call_requests ADD CONSTRAINT call_requests_completed_check
    CHECK (status <> 'completed' OR (outcome IS NOT NULL AND completed_at IS NOT NULL));
ALTER TABLE call_requests ADD CONSTRAINT call_requests_cancelled_check
    CHECK (status <> 'cancelled' OR (cancelled_at IS NOT NULL AND cancelled_by = 'owner'));
CREATE INDEX call_requests_due_idx ON call_requests (status, next_attempt_at, id)
    WHERE status IN ('confirmed', 'needs_credits', 'scheduled');
CREATE INDEX call_requests_lease_idx ON call_requests (lease_until)
    WHERE lease_until IS NOT NULL;

ALTER TABLE call_request_candidates
    ADD COLUMN position integer NOT NULL DEFAULT 1 CHECK (position >= 1),
    ADD COLUMN attempt_count integer NOT NULL DEFAULT 0 CHECK (attempt_count >= 0);
ALTER TABLE call_request_candidates ADD CONSTRAINT call_request_candidates_status_check
    CHECK (status IN ('selected', 'active', 'exhausted', 'booked', 'callback', 'skipped'));
ALTER TABLE call_request_candidates ADD CONSTRAINT call_request_candidates_position_unique
    UNIQUE (request_id, position);
CREATE INDEX call_request_candidates_position_idx ON call_request_candidates (request_id, position);

CREATE TABLE call_attempts (
    id                   text PRIMARY KEY,
    request_id           text NOT NULL REFERENCES call_requests(id) ON DELETE RESTRICT,
    user_id              text NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    candidate_id         text NOT NULL REFERENCES call_request_candidates(id) ON DELETE RESTRICT,
    practice_id          text NOT NULL REFERENCES directory_practices(id) ON DELETE RESTRICT,
    attempt_number       integer NOT NULL CHECK (attempt_number >= 1),
    status               text NOT NULL,
    outcome              jsonb,
    dial_practice        jsonb NOT NULL,
    language_pack        text NOT NULL DEFAULT '',
    stt_language         text NOT NULL DEFAULT '',
    tts_voice            text NOT NULL DEFAULT '',
    market_timezone      text NOT NULL DEFAULT '',
    connected_at         timestamptz,
    runner_error         boolean NOT NULL DEFAULT false,
    credit_reservation_id text REFERENCES credit_reservations(id) ON DELETE RESTRICT,
    finalization_state   text NOT NULL DEFAULT 'pending',
    finalization_plan    jsonb,
    scheduled_for        timestamptz NOT NULL,
    started_at           timestamptz,
    finished_at          timestamptz,
    captured             jsonb NOT NULL DEFAULT '{}'::jsonb,
    created_at           timestamptz NOT NULL,
    updated_at           timestamptz NOT NULL,
    CONSTRAINT call_attempts_status_check
        CHECK (status IN ('preparing', 'scheduled', 'dialing', 'ringing', 'in_call', 'finished', 'cancelled')),
    CONSTRAINT call_attempts_finalization_check CHECK (finalization_state IN ('pending', 'crediting', 'finalized')),
    CONSTRAINT call_attempts_request_number_unique UNIQUE (request_id, attempt_number)
);
CREATE UNIQUE INDEX call_attempts_one_active_request_idx
    ON call_attempts (request_id)
    WHERE status IN ('preparing', 'scheduled', 'dialing', 'ringing', 'in_call');
CREATE UNIQUE INDEX call_attempts_one_reservation_idx
    ON call_attempts (credit_reservation_id)
    WHERE credit_reservation_id IS NOT NULL;
CREATE INDEX call_attempts_active_idx ON call_attempts (status)
    WHERE status IN ('dialing', 'ringing', 'in_call');
CREATE INDEX call_attempts_owner_idx ON call_attempts (user_id, created_at DESC, id DESC);
CREATE INDEX call_attempts_request_idx ON call_attempts (request_id, attempt_number, id);
CREATE INDEX call_attempts_practice_idx ON call_attempts (practice_id, created_at DESC);
CREATE INDEX call_attempts_recovery_idx ON call_attempts (status, updated_at);

ALTER TABLE appointments
    ADD COLUMN candidate_id text REFERENCES call_request_candidates(id) ON DELETE RESTRICT,
    ADD COLUMN doctor_name text NOT NULL DEFAULT '';
CREATE UNIQUE INDEX appointments_one_confirmed_request_idx
    ON appointments (request_id) WHERE status = 'confirmed';
CREATE UNIQUE INDEX appointments_source_call_idx
    ON appointments (source_call_id) WHERE source_call_id IS NOT NULL;
CREATE INDEX appointments_source_call_lookup_idx ON appointments (source_call_id);

CREATE UNIQUE INDEX credit_reservations_one_outstanding_request_idx
    ON credit_reservations (request_id) WHERE state = 'reserved';
CREATE UNIQUE INDEX credit_reservations_call_idx
    ON credit_reservations (call_id) WHERE call_id IS NOT NULL;

CREATE TABLE call_control (
    id              text PRIMARY KEY,
    dialing_enabled boolean NOT NULL DEFAULT false,
    cancel_active   boolean NOT NULL DEFAULT false,
    actor           text NOT NULL,
    reason          text NOT NULL,
    updated_at      timestamptz NOT NULL,
    CONSTRAINT call_control_singleton_check CHECK (id = 'global')
);
