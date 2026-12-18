-- 0004_firebase_identity.sql — Stage 2: Firebase identity, legal acceptance records,
-- one-time identity-token hashes and account-deletion requests. Additive migration.
ALTER TABLE users ALTER COLUMN password_hash DROP NOT NULL;
ALTER TABLE users
    ADD COLUMN firebase_uid       text,
    ADD COLUMN email_verified     boolean NOT NULL DEFAULT false,
    ADD COLUMN phone_number       text,
    ADD COLUMN phone_verified_at  timestamptz,
    ADD COLUMN auth_source        text NOT NULL DEFAULT 'legacy_password',
    ADD COLUMN status             text NOT NULL DEFAULT 'active',
    ADD COLUMN updated_at         timestamptz NOT NULL DEFAULT now();

ALTER TABLE users ADD CONSTRAINT users_auth_source_check
    CHECK (auth_source IN ('legacy_password', 'firebase'));
ALTER TABLE users ADD CONSTRAINT users_status_check
    CHECK (status IN ('active', 'deletion_requested'));
ALTER TABLE users ADD CONSTRAINT users_firebase_password_check
    CHECK (auth_source <> 'firebase' OR password_hash IS NULL);
ALTER TABLE users ADD CONSTRAINT users_firebase_uid_required
    CHECK (auth_source <> 'firebase' OR firebase_uid IS NOT NULL);
ALTER TABLE users ADD CONSTRAINT users_phone_verified_check
    CHECK (phone_verified_at IS NULL OR phone_number IS NOT NULL);
CREATE UNIQUE INDEX users_firebase_uid_uniq ON users (firebase_uid)
    WHERE firebase_uid IS NOT NULL;

CREATE TABLE legal_acceptances (
    user_id          text NOT NULL REFERENCES users(id),
    document_id      text NOT NULL,
    document_version text NOT NULL,
    effective_date   date NOT NULL,
    locale           text NOT NULL,
    accepted_at      timestamptz NOT NULL,
    PRIMARY KEY (user_id, document_id, document_version)
);

CREATE TABLE identity_token_uses (
    token_hash  text PRIMARY KEY,
    expires_at  timestamptz NOT NULL,
    created_at  timestamptz NOT NULL
);
CREATE INDEX identity_token_uses_expires_idx ON identity_token_uses (expires_at);

CREATE TABLE account_deletion_requests (
    user_id             text PRIMARY KEY REFERENCES users(id),
    requested_at        timestamptz NOT NULL,
    identity_deleted_at timestamptz,
    updated_at          timestamptz NOT NULL
);
