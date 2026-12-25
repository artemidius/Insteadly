-- Standalone doctors/facilities landing schema. This deliberately does not alter
-- the server's public schema_migrations sequence or its directory tables.
CREATE SCHEMA IF NOT EXISTS doctors_data;

CREATE TABLE doctors_data.import_runs (
    id              text PRIMARY KEY,
    source_key      text NOT NULL,
    source_name     text NOT NULL,
    source_url      text NOT NULL,
    source_license  text NOT NULL,
    file_sha256     text NOT NULL,
    source_row_count integer NOT NULL CHECK (source_row_count >= 0),
    facility_count  integer NOT NULL CHECK (facility_count >= 0),
    doctor_count    integer NOT NULL CHECK (doctor_count >= 0),
    started_at      timestamptz NOT NULL,
    completed_at    timestamptz NOT NULL,
    CONSTRAINT import_runs_time_check CHECK (completed_at >= started_at)
);

CREATE TABLE doctors_data.facilities (
    id                  text PRIMARY KEY,
    import_run_id       text NOT NULL REFERENCES doctors_data.import_runs(id) ON DELETE RESTRICT,
    source_key          text NOT NULL,
    source_record_id    text NOT NULL,
    record_type         text NOT NULL,
    country_code        text NOT NULL DEFAULT '',
    region              text NOT NULL DEFAULT '',
    name                text NOT NULL,
    phone               text NOT NULL DEFAULT '',
    website             text NOT NULL DEFAULT '',
    address             jsonb NOT NULL,
    specialties         jsonb NOT NULL DEFAULT '[]'::jsonb,
    payload             jsonb NOT NULL,
    source_geometry     text,
    verification_status text NOT NULL DEFAULT 'unverified',
    is_synthetic        boolean NOT NULL DEFAULT false,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT facilities_source_unique UNIQUE (source_key, source_record_id),
    CONSTRAINT facilities_record_type_check CHECK (record_type IN
        ('hospital', 'outpatient_clinic', 'doctor_practice')),
    CONSTRAINT facilities_verification_check CHECK (verification_status IN
        ('unverified', 'verified', 'stale', 'rejected')),
    CONSTRAINT facilities_not_synthetic CHECK (is_synthetic = false)
);

CREATE INDEX facilities_region_idx
    ON doctors_data.facilities (country_code, region);
CREATE INDEX facilities_verification_idx
    ON doctors_data.facilities (verification_status);

CREATE TABLE doctors_data.doctor_profiles (
    id                  text PRIMARY KEY,
    import_run_id       text NOT NULL REFERENCES doctors_data.import_runs(id) ON DELETE RESTRICT,
    facility_id         text REFERENCES doctors_data.facilities(id) ON DELETE SET NULL,
    source_key          text NOT NULL,
    source_record_id    text NOT NULL,
    display_name        text NOT NULL,
    specialty           text NOT NULL DEFAULT '',
    phone               text NOT NULL DEFAULT '',
    website             text NOT NULL DEFAULT '',
    address             jsonb NOT NULL,
    payload             jsonb NOT NULL,
    source_geometry     text,
    verification_status text NOT NULL DEFAULT 'unverified',
    is_synthetic        boolean NOT NULL DEFAULT false,
    created_at          timestamptz NOT NULL DEFAULT now(),
    updated_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT doctor_profiles_source_unique UNIQUE (source_key, source_record_id),
    CONSTRAINT doctor_profiles_verification_check CHECK (verification_status IN
        ('unverified', 'verified', 'stale', 'rejected')),
    CONSTRAINT doctor_profiles_not_synthetic CHECK (is_synthetic = false)
);

CREATE INDEX doctor_profiles_facility_idx
    ON doctors_data.doctor_profiles (facility_id);
CREATE INDEX doctor_profiles_verification_idx
    ON doctors_data.doctor_profiles (verification_status);
