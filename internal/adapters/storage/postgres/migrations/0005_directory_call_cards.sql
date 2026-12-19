-- 0005_directory_call_cards.sql — Stage 3A: reviewed directory data, call cards,
-- confirmed call requests, candidate snapshots, call-consent snapshots and the
-- appointment seam. Additive; no existing table is changed. No rows are seeded here:
-- synthetic fixture data is test-only and must never enter a production database.

CREATE TABLE directory_specialties (
    market_id  text NOT NULL,
    code       text NOT NULL,
    label      text NOT NULL,
    version    text NOT NULL,
    active     boolean NOT NULL DEFAULT true,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (market_id, code)
);

CREATE TABLE directory_practices (
    id                  text PRIMARY KEY,
    market_id           text NOT NULL,
    name                text NOT NULL,
    phone_e164          text NOT NULL,
    address_line1       text NOT NULL,
    address_line2       text NOT NULL DEFAULT '',
    postal_code         text NOT NULL,
    city                text NOT NULL,
    district            text NOT NULL DEFAULT '',
    country_code        text NOT NULL,
    languages           text[] NOT NULL,
    specialty_codes     text[] NOT NULL,
    opening_hours       jsonb NOT NULL,
    source_name         text NOT NULL,
    source_url          text NOT NULL,
    source_license      text NOT NULL,
    source_record_id    text NOT NULL DEFAULT '',
    last_verified_at    timestamptz NOT NULL,
    verification_status text NOT NULL,
    is_synthetic        boolean NOT NULL,
    version             integer NOT NULL DEFAULT 1,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT directory_practices_status_check
        CHECK (verification_status IN ('synthetic_fixture', 'unverified', 'verified', 'stale', 'rejected')),
    CONSTRAINT directory_practices_synthetic_check
        CHECK ((verification_status = 'synthetic_fixture') = is_synthetic),
    CONSTRAINT directory_practices_languages_check CHECK (cardinality(languages) > 0),
    CONSTRAINT directory_practices_specialties_check CHECK (cardinality(specialty_codes) > 0)
);
CREATE INDEX directory_practices_market_visibility_idx
    ON directory_practices (market_id, verification_status, is_synthetic);
CREATE INDEX directory_practices_specialty_codes_idx
    ON directory_practices USING gin (specialty_codes);

CREATE TABLE directory_doctors (
    id                  text PRIMARY KEY,
    practice_id         text NOT NULL REFERENCES directory_practices(id) ON DELETE RESTRICT,
    display_name        text NOT NULL,
    specialty_codes     text[] NOT NULL,
    languages           text[] NOT NULL,
    source_name         text NOT NULL,
    source_url          text NOT NULL,
    source_license      text NOT NULL,
    source_record_id    text NOT NULL DEFAULT '',
    last_verified_at    timestamptz NOT NULL,
    verification_status text NOT NULL,
    is_synthetic        boolean NOT NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT directory_doctors_status_check
        CHECK (verification_status IN ('synthetic_fixture', 'unverified', 'verified', 'stale', 'rejected')),
    CONSTRAINT directory_doctors_synthetic_check
        CHECK ((verification_status = 'synthetic_fixture') = is_synthetic),
    CONSTRAINT directory_doctors_languages_check CHECK (cardinality(languages) > 0),
    CONSTRAINT directory_doctors_specialties_check CHECK (cardinality(specialty_codes) > 0)
);
CREATE INDEX directory_doctors_practice_idx ON directory_doctors (practice_id);

CREATE TABLE directory_import_runs (
    id             text PRIMARY KEY,
    operator       text NOT NULL,
    source_name    text NOT NULL,
    source_url     text NOT NULL,
    source_license text NOT NULL,
    file_sha256    text NOT NULL,
    record_count   integer NOT NULL CHECK (record_count >= 0),
    started_at     timestamptz NOT NULL,
    completed_at   timestamptz NOT NULL
);

CREATE TABLE call_cards (
    id                        text PRIMARY KEY,
    user_id                   text NOT NULL REFERENCES users(id),
    market_id                 text NOT NULL,
    locale                    text NOT NULL,
    status                    text NOT NULL,
    revision                  integer NOT NULL CHECK (revision >= 1),
    target_mode               text NOT NULL,
    target_practice_id        text,
    target_specialty_code     text,
    target_max_credit_spend   integer NOT NULL CHECK (target_max_credit_spend >= 1),
    card                      jsonb NOT NULL,
    confirmed_at              timestamptz,
    created_at                timestamptz NOT NULL,
    updated_at                timestamptz NOT NULL,
    CONSTRAINT call_cards_status_check CHECK (status IN ('draft', 'confirmed')),
    CONSTRAINT call_cards_target_mode_check CHECK (target_mode IN ('specific_practice', 'any_suitable')),
    CONSTRAINT call_cards_target_shape_check CHECK (
        (target_mode = 'specific_practice' AND target_practice_id IS NOT NULL) OR
        (target_mode = 'any_suitable' AND target_practice_id IS NULL)
    ),
    CONSTRAINT call_cards_specific_spend_check CHECK (
        target_mode <> 'specific_practice' OR target_max_credit_spend = 1
    ),
    CONSTRAINT call_cards_confirmed_check CHECK (status <> 'confirmed' OR confirmed_at IS NOT NULL)
);
CREATE INDEX call_cards_owner_idx ON call_cards (user_id, created_at DESC, id DESC);

CREATE TABLE call_requests (
    id                      text PRIMARY KEY,
    card_id                 text NOT NULL UNIQUE REFERENCES call_cards(id),
    user_id                 text NOT NULL REFERENCES users(id),
    market_id               text NOT NULL,
    target_mode             text NOT NULL,
    target_practice_id      text,
    target_specialty_code   text,
    target_max_credit_spend integer NOT NULL CHECK (target_max_credit_spend >= 1),
    call_language           text NOT NULL,
    excluded_practice_ids   text[] NOT NULL DEFAULT '{}',
    authorization_attested  boolean NOT NULL,
    authorized_at           timestamptz NOT NULL,
    status                  text NOT NULL,
    confirmed_at            timestamptz NOT NULL,
    created_at              timestamptz NOT NULL,
    updated_at              timestamptz NOT NULL,
    CONSTRAINT call_requests_status_check CHECK (status IN ('confirmed', 'cancelled')),
    CONSTRAINT call_requests_target_mode_check CHECK (target_mode IN ('specific_practice', 'any_suitable')),
    CONSTRAINT call_requests_target_shape_check CHECK (
        (target_mode = 'specific_practice' AND target_practice_id IS NOT NULL) OR
        (target_mode = 'any_suitable' AND target_practice_id IS NULL)
    ),
    CONSTRAINT call_requests_specific_spend_check CHECK (
        target_mode <> 'specific_practice' OR target_max_credit_spend = 1
    )
);
CREATE INDEX call_requests_owner_idx ON call_requests (user_id, confirmed_at DESC, id DESC);

CREATE TABLE call_request_candidates (
    id                text PRIMARY KEY,
    request_id        text NOT NULL REFERENCES call_requests(id) ON DELETE RESTRICT,
    practice_id       text NOT NULL,
    practice_snapshot jsonb NOT NULL,
    status            text NOT NULL,
    created_at        timestamptz NOT NULL,
    CONSTRAINT call_request_candidates_unique UNIQUE (request_id, practice_id)
);
CREATE INDEX call_request_candidates_request_idx ON call_request_candidates (request_id);

CREATE TABLE call_request_consents (
    request_id       text NOT NULL REFERENCES call_requests(id) ON DELETE RESTRICT,
    document_id      text NOT NULL,
    document_version text NOT NULL,
    effective_date   date NOT NULL,
    locale           text NOT NULL,
    accepted_at      timestamptz NOT NULL,
    PRIMARY KEY (request_id, document_id, document_version)
);

-- Appointment is a domain/table seam only in Stage 3A. No 3A/3B writer creates rows;
-- Phase 3 owns tool-confirmed appointment creation and idempotency.
CREATE TABLE appointments (
    id                     text PRIMARY KEY,
    user_id                text NOT NULL REFERENCES users(id),
    request_id             text NOT NULL REFERENCES call_requests(id),
    practice_id            text NOT NULL,
    doctor_id              text,
    starts_at              timestamptz NOT NULL,
    ends_at                timestamptz NOT NULL,
    timezone               text NOT NULL,
    confirmation_reference text NOT NULL DEFAULT '',
    source_call_id         text,
    status                 text NOT NULL,
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT appointments_status_check CHECK (status IN ('confirmed', 'cancelled')),
    CONSTRAINT appointments_range_check CHECK (ends_at > starts_at)
);
CREATE INDEX appointments_owner_idx ON appointments (user_id, created_at DESC);
CREATE INDEX appointments_request_idx ON appointments (request_id);
