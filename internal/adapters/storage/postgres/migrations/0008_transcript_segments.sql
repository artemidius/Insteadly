-- 0008_transcript_segments.sql — Stage 4B: owner-only live translated transcript.
-- Additive, depends on 0007, no seeds, no audio/BLOB columns, no version 3.

CREATE TABLE transcript_segments (
    id                      text PRIMARY KEY,
    request_id              text NOT NULL REFERENCES call_requests(id) ON DELETE RESTRICT,
    call_id                 text NOT NULL REFERENCES call_attempts(id) ON DELETE RESTRICT,
    user_id                 text NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    seq                     bigint NOT NULL CHECK (seq > 0),
    speaker                 text NOT NULL,
    original_text           text NOT NULL,
    original_language       text NOT NULL,
    target_language         text NOT NULL,
    translated_text         text,
    translated_language     text,
    translation_state       text NOT NULL,
    translation_attempts    integer NOT NULL DEFAULT 0 CHECK (translation_attempts >= 0),
    translation_lease_owner text NOT NULL DEFAULT '',
    translation_lease_until timestamptz,
    translated_at           timestamptz,
    occurred_at             timestamptz NOT NULL,
    created_at              timestamptz NOT NULL,
    retention_expires_at    timestamptz,
    CONSTRAINT transcript_segments_request_seq_unique UNIQUE (request_id, seq),
    CONSTRAINT transcript_segments_speaker_check CHECK (speaker IN ('assistant', 'practice')),
    CONSTRAINT transcript_segments_state_check CHECK (translation_state IN ('not_needed', 'pending', 'ready', 'failed', 'unavailable'))
);

CREATE INDEX transcript_segments_owner_request_idx
    ON transcript_segments (user_id, request_id, seq);
CREATE INDEX transcript_segments_call_idx ON transcript_segments (call_id, seq);
CREATE INDEX transcript_segments_pending_idx
    ON transcript_segments (translation_state, translation_lease_until, seq)
    WHERE translation_state = 'pending';

ALTER TABLE call_attempts
    ADD COLUMN transcript_incomplete boolean NOT NULL DEFAULT false;
