package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// Store implements ports.AuthStore and ports.IdentityStore on Postgres. Users and
// sessions are durable, so a login survives a process restart.
var (
	_ ports.AuthStore     = (*Store)(nil)
	_ ports.IdentityStore = (*Store)(nil)
)

const userColumns = `id, email, password_hash, created_at, email_verified, phone_number,
	phone_verified_at, firebase_uid, auth_source, status, updated_at, test_phone_verified_at`

// CreateUser inserts a user with an already-hashed password. A duplicate email
// (case-insensitive because the stored form is normalized) returns ports.ErrConflict.
func (s *Store) CreateUser(ctx context.Context, email, passwordHash string) (domain.User, error) {
	if err := ctx.Err(); err != nil {
		return domain.User{}, err
	}
	email = normalizeEmail(email)
	if email == "" {
		return domain.User{}, fmt.Errorf("postgres: auth: email is required")
	}
	now := time.Now().UTC()
	user := domain.User{
		ID:           domain.NewUserID(),
		Email:        email,
		PasswordHash: passwordHash,
		AuthSource:   domain.AuthSourceLegacyPassword,
		Status:       domain.UserActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	tag, err := s.pool.Exec(ctx,
		`INSERT INTO users (id, email, password_hash, created_at, auth_source, status, updated_at)
		 VALUES ($1,$2,$3,$4,'legacy_password','active',$4)
		 ON CONFLICT (email) DO NOTHING`,
		string(user.ID), user.Email, user.PasswordHash, user.CreatedAt)
	if err != nil {
		return domain.User{}, fmt.Errorf("postgres: create user %s: %w", email, err)
	}
	if tag.RowsAffected() == 0 {
		return domain.User{}, fmt.Errorf("postgres: user %s: %w", email, ports.ErrConflict)
	}
	return user, nil
}

// GetUserByEmail returns the user or an error wrapping ports.ErrNotFound. The comparison
// is case-insensitive.
func (s *Store) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	if err := ctx.Err(); err != nil {
		return domain.User{}, err
	}
	user, err := scanUser(s.pool.QueryRow(ctx,
		`SELECT `+userColumns+` FROM users WHERE lower(email) = lower($1)`,
		normalizeEmail(email)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, fmt.Errorf("postgres: user %s: %w", email, ports.ErrNotFound)
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("postgres: get user by email: %w", err)
	}
	return user, nil
}

// GetUser returns the user by ID or an error wrapping ports.ErrNotFound.
func (s *Store) GetUser(ctx context.Context, id domain.UserID) (domain.User, error) {
	if err := ctx.Err(); err != nil {
		return domain.User{}, err
	}
	user, err := scanUser(s.pool.QueryRow(ctx,
		`SELECT `+userColumns+` FROM users WHERE id = $1`, string(id)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, fmt.Errorf("postgres: user %s: %w", id, ports.ErrNotFound)
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("postgres: get user %s: %w", id, err)
	}
	return user, nil
}

// GetUserByFirebaseUID resolves the UID-only mapping.
func (s *Store) GetUserByFirebaseUID(ctx context.Context, uid string) (domain.User, error) {
	if err := ctx.Err(); err != nil {
		return domain.User{}, err
	}
	if strings.TrimSpace(uid) == "" {
		return domain.User{}, fmt.Errorf("postgres: firebase uid is required")
	}
	user, err := scanUser(s.pool.QueryRow(ctx,
		`SELECT `+userColumns+` FROM users WHERE firebase_uid = $1`, uid))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, fmt.Errorf("postgres: firebase user: %w", ports.ErrNotFound)
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("postgres: get user by firebase uid: %w", err)
	}
	return user, nil
}

// CreateSession stores a login session keyed by the token hash.
func (s *Store) CreateSession(ctx context.Context, session domain.Session) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(session.TokenHash) == "" {
		return fmt.Errorf("postgres: auth: session token hash is required")
	}
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO sessions (token_hash, user_id, expires_at, created_at)
		 VALUES ($1,$2,$3,$4)`,
		session.TokenHash, string(session.UserID), session.ExpiresAt, session.CreatedAt); err != nil {
		return fmt.Errorf("postgres: create session: %w", err)
	}
	return nil
}

// GetSession returns the session by token hash, or ports.ErrNotFound when it is missing
// or expired (expiry is filtered in SQL).
func (s *Store) GetSession(ctx context.Context, tokenHash string) (domain.Session, error) {
	if err := ctx.Err(); err != nil {
		return domain.Session{}, err
	}
	var (
		session domain.Session
		userID  string
	)
	err := s.pool.QueryRow(ctx,
		`SELECT token_hash, user_id, expires_at, created_at
		 FROM sessions WHERE token_hash = $1 AND expires_at > now()`, tokenHash,
	).Scan(&session.TokenHash, &userID, &session.ExpiresAt, &session.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Session{}, fmt.Errorf("postgres: session: %w", ports.ErrNotFound)
	}
	if err != nil {
		return domain.Session{}, fmt.Errorf("postgres: get session: %w", err)
	}
	session.UserID = domain.UserID(userID)
	return session, nil
}

// DeleteSession revokes a session. Deleting a missing session is not an error.
func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, tokenHash); err != nil {
		return fmt.Errorf("postgres: delete session: %w", err)
	}
	return nil
}

// UpsertFirebaseUser creates or synchronises by Firebase UID. Email conflicts never merge.
func (s *Store) UpsertFirebaseUser(ctx context.Context, in domain.FirebaseUserInput) (domain.User, bool, error) {
	if err := ctx.Err(); err != nil {
		return domain.User{}, false, err
	}
	in.Email = normalizeEmail(in.Email)
	if strings.TrimSpace(in.FirebaseUID) == "" || in.Email == "" {
		return domain.User{}, false, fmt.Errorf("postgres: firebase uid and email are required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.User{}, false, fmt.Errorf("postgres: begin upsert: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	now := time.Now().UTC()
	phoneAt := phoneVerifiedAt(in, now)

	existing, err := scanUser(tx.QueryRow(ctx,
		`SELECT `+userColumns+` FROM users WHERE firebase_uid = $1 FOR UPDATE`, in.FirebaseUID))
	if err == nil {
		user, err := updateFirebaseUserTx(ctx, tx, existing, in, phoneAt, now)
		if err != nil {
			return domain.User{}, false, err
		}
		if err := tx.Commit(ctx); err != nil {
			return domain.User{}, false, fmt.Errorf("postgres: commit upsert: %w", err)
		}
		return user, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, false, fmt.Errorf("postgres: lookup firebase user: %w", err)
	}

	var ownerID string
	err = tx.QueryRow(ctx,
		`SELECT id FROM users WHERE lower(email) = lower($1) FOR UPDATE`, in.Email).Scan(&ownerID)
	if err == nil {
		return domain.User{}, false, fmt.Errorf("postgres: email conflict: %w", ports.ErrAccountConflict)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, false, fmt.Errorf("postgres: lookup email owner: %w", err)
	}

	user := domain.User{
		ID:              domain.NewUserID(),
		Email:           in.Email,
		EmailVerified:   in.EmailVerified,
		PhoneNumber:     in.PhoneNumber,
		PhoneVerified:   phoneAt != nil,
		PhoneVerifiedAt: phoneAt,
		FirebaseUID:     in.FirebaseUID,
		AuthSource:      domain.AuthSourceFirebase,
		Status:          domain.UserActive,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	_, err = tx.Exec(ctx,
		`INSERT INTO users (id, email, password_hash, created_at, email_verified, phone_number,
			phone_verified_at, firebase_uid, auth_source, status, updated_at)
		 VALUES ($1,$2,NULL,$3,$4,$5,$6,$7,'firebase','active',$3)`,
		string(user.ID), user.Email, user.CreatedAt, user.EmailVerified, nullString(user.PhoneNumber),
		user.PhoneVerifiedAt, user.FirebaseUID)
	if err != nil {
		if strings.Contains(err.Error(), "users_email_key") || strings.Contains(err.Error(), "users_email") {
			return domain.User{}, false, fmt.Errorf("postgres: email conflict: %w", ports.ErrAccountConflict)
		}
		return domain.User{}, false, fmt.Errorf("postgres: create firebase user: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, false, fmt.Errorf("postgres: commit upsert: %w", err)
	}
	return user, true, nil
}

// UpdateFirebaseIdentity updates an existing UID-mapped user only.
func (s *Store) UpdateFirebaseIdentity(ctx context.Context, userID domain.UserID, in domain.FirebaseUserInput) (domain.User, error) {
	if err := ctx.Err(); err != nil {
		return domain.User{}, err
	}
	in.Email = normalizeEmail(in.Email)
	if strings.TrimSpace(in.FirebaseUID) == "" || in.Email == "" {
		return domain.User{}, fmt.Errorf("postgres: firebase uid and email are required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.User{}, fmt.Errorf("postgres: begin update: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	existing, err := scanUser(tx.QueryRow(ctx,
		`SELECT `+userColumns+` FROM users WHERE id = $1 FOR UPDATE`, string(userID)))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, fmt.Errorf("postgres: user %s: %w", userID, ports.ErrNotFound)
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("postgres: lookup user: %w", err)
	}
	if existing.AuthSource != domain.AuthSourceFirebase || existing.FirebaseUID != in.FirebaseUID {
		return domain.User{}, fmt.Errorf("postgres: identity mismatch: %w", ports.ErrIdentityMismatch)
	}
	now := time.Now().UTC()
	user, err := updateFirebaseUserTx(ctx, tx, existing, in, phoneVerifiedAt(in, now), now)
	if err != nil {
		return domain.User{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.User{}, fmt.Errorf("postgres: commit update: %w", err)
	}
	return user, nil
}

func updateFirebaseUserTx(ctx context.Context, tx pgx.Tx, existing domain.User, in domain.FirebaseUserInput, phoneAt *time.Time, now time.Time) (domain.User, error) {
	var ownerID string
	err := tx.QueryRow(ctx,
		`SELECT id FROM users WHERE lower(email) = lower($1) AND id <> $2`,
		in.Email, string(existing.ID)).Scan(&ownerID)
	if err == nil {
		return domain.User{}, fmt.Errorf("postgres: email conflict: %w", ports.ErrAccountConflict)
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, fmt.Errorf("postgres: lookup email owner: %w", err)
	}
	_, err = tx.Exec(ctx,
		`UPDATE users SET email=$2, email_verified=$3,
			phone_number = CASE WHEN $4::text IS NOT NULL THEN $4::text
				WHEN test_phone_verified_at IS NOT NULL THEN phone_number ELSE NULL END,
			phone_verified_at = CASE WHEN $4::text IS NOT NULL THEN $5::timestamptz ELSE NULL END,
			test_phone_verified_at = CASE WHEN $4::text IS NOT NULL THEN NULL ELSE test_phone_verified_at END,
			firebase_uid=$6, password_hash=NULL, auth_source='firebase', status='active', updated_at=$7
		 WHERE id=$1`,
		string(existing.ID), in.Email, in.EmailVerified, nullString(in.PhoneNumber), phoneAt,
		in.FirebaseUID, now)
	if err != nil {
		if strings.Contains(err.Error(), "users_email_key") || strings.Contains(err.Error(), "users_email") {
			return domain.User{}, fmt.Errorf("postgres: email conflict: %w", ports.ErrAccountConflict)
		}
		return domain.User{}, fmt.Errorf("postgres: update firebase user: %w", err)
	}
	existing.Email = in.Email
	existing.EmailVerified = in.EmailVerified
	if strings.TrimSpace(in.PhoneNumber) != "" {
		// A real provider phone replaces provider state and the test-only marker.
		existing.PhoneNumber = in.PhoneNumber
		existing.PhoneVerified = phoneAt != nil
		existing.PhoneVerifiedAt = phoneAt
		existing.PhoneTestVerified = false
		existing.PhoneTestVerifiedAt = nil
	} else {
		// An absent provider phone clears the provider-authoritative verification. Only
		// the separate test-only marker (and its phone) survives when present.
		existing.PhoneVerified = false
		existing.PhoneVerifiedAt = nil
		if existing.PhoneTestVerifiedAt == nil {
			existing.PhoneNumber = ""
		}
	}
	existing.FirebaseUID = in.FirebaseUID
	existing.PasswordHash = ""
	existing.AuthSource = domain.AuthSourceFirebase
	existing.Status = domain.UserActive
	existing.UpdatedAt = now
	return existing, nil
}

// RecordLegalAcceptance appends an acceptance; an existing exact version is a no-op.
func (s *Store) RecordLegalAcceptance(ctx context.Context, userID domain.UserID, doc domain.LegalDocumentVersion, locale string, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO legal_acceptances
			(user_id, document_id, document_version, effective_date, locale, accepted_at)
		 VALUES ($1,$2,$3,$4::date,$5,$6)
		 ON CONFLICT (user_id, document_id, document_version) DO NOTHING`,
		string(userID), doc.ID, doc.Version, doc.EffectiveDate, locale, at.UTC())
	if err != nil {
		return fmt.Errorf("postgres: record legal acceptance: %w", err)
	}
	return nil
}

// ListLegalAcceptances returns acceptances for the owner only.
func (s *Store) ListLegalAcceptances(ctx context.Context, userID domain.UserID) ([]domain.LegalAcceptance, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx,
		`SELECT document_id, document_version, effective_date, locale, accepted_at
		 FROM legal_acceptances WHERE user_id=$1 ORDER BY accepted_at, document_id`, string(userID))
	if err != nil {
		return nil, fmt.Errorf("postgres: list legal acceptances: %w", err)
	}
	defer rows.Close()
	out := make([]domain.LegalAcceptance, 0)
	for rows.Next() {
		var (
			a       domain.LegalAcceptance
			effDate time.Time
		)
		if err := rows.Scan(&a.DocumentID, &a.Version, &effDate, &a.Locale, &a.AcceptedAt); err != nil {
			return nil, fmt.Errorf("postgres: scan legal acceptance: %w", err)
		}
		a.EffectiveDate = effDate.Format("2006-01-02")
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: list legal acceptances: %w", err)
	}
	return out, nil
}

// ConsumeIdentityToken records a hash once and prunes expired hashes opportunistically.
func (s *Store) ConsumeIdentityToken(ctx context.Context, tokenHash string, expiresAt, now time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(tokenHash) == "" {
		return fmt.Errorf("postgres: identity token hash is required")
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin token use: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM identity_token_uses WHERE expires_at < $1`, now); err != nil {
		return fmt.Errorf("postgres: prune identity token uses: %w", err)
	}
	tag, err := tx.Exec(ctx,
		`INSERT INTO identity_token_uses (token_hash, expires_at, created_at)
		 VALUES ($1,$2,$3) ON CONFLICT (token_hash) DO NOTHING`,
		tokenHash, expiresAt.UTC(), now.UTC())
	if err != nil {
		return fmt.Errorf("postgres: consume identity token: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ports.ErrIdentityTokenReused
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit token use: %w", err)
	}
	return nil
}

// CreateOrGetDeletionRequest creates the durable row once and returns it thereafter.
func (s *Store) CreateOrGetDeletionRequest(ctx context.Context, userID domain.UserID, at time.Time) (domain.AccountDeletionRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.AccountDeletionRequest{}, err
	}
	at = at.UTC()
	if _, err := s.pool.Exec(ctx,
		`INSERT INTO account_deletion_requests (user_id, requested_at, updated_at)
		 VALUES ($1,$2,$2) ON CONFLICT (user_id) DO NOTHING`,
		string(userID), at); err != nil {
		return domain.AccountDeletionRequest{}, fmt.Errorf("postgres: create deletion request: %w", err)
	}
	var (
		requested time.Time
		deletedAt sql.NullTime
		request   domain.AccountDeletionRequest
	)
	err := s.pool.QueryRow(ctx,
		`SELECT requested_at, identity_deleted_at FROM account_deletion_requests WHERE user_id=$1`,
		string(userID)).Scan(&requested, &deletedAt)
	if err != nil {
		return domain.AccountDeletionRequest{}, fmt.Errorf("postgres: get deletion request: %w", err)
	}
	request.UserID = userID
	request.RequestedAt = requested
	if deletedAt.Valid {
		t := deletedAt.Time
		request.IdentityDeletedAt = &t
	}
	return request, nil
}

// SetTestPhoneVerified records the phone and the separate test-only marker. It never
// changes phone_verified_at, so the provider state remains authoritative.
func (s *Store) SetTestPhoneVerified(ctx context.Context, userID domain.UserID, phone string, at time.Time) (domain.User, error) {
	if err := ctx.Err(); err != nil {
		return domain.User{}, err
	}
	phone = strings.TrimSpace(phone)
	if phone == "" {
		return domain.User{}, fmt.Errorf("postgres: phone is required")
	}
	user, err := scanUser(s.pool.QueryRow(ctx,
		`UPDATE users SET phone_number=$2, test_phone_verified_at=$3, updated_at=$3
		 WHERE id=$1 RETURNING `+userColumns,
		string(userID), phone, at.UTC()))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, fmt.Errorf("postgres: user %s: %w", userID, ports.ErrNotFound)
	}
	if err != nil {
		return domain.User{}, fmt.Errorf("postgres: set test phone: %w", err)
	}
	return user, nil
}

// CompleteIdentityDeletion scrubs identity fields, releases the email via a tombstone,
// revokes every session and marks the request atomically.
func (s *Store) CompleteIdentityDeletion(ctx context.Context, userID domain.UserID, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin deletion: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	at = at.UTC()
	tag, err := tx.Exec(ctx,
		`UPDATE users SET email=$2, email_verified=false, phone_number=NULL, phone_verified_at=NULL,
			test_phone_verified_at=NULL, password_hash=NULL, status='deletion_requested', updated_at=$3
		 WHERE id=$1`,
		string(userID), domain.DeletionTombstoneEmail(userID), at)
	if err != nil {
		return fmt.Errorf("postgres: scrub user identity: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("postgres: user %s: %w", userID, ports.ErrNotFound)
	}
	if _, err := tx.Exec(ctx,
		`UPDATE account_deletion_requests SET identity_deleted_at=$2, updated_at=$2
		 WHERE user_id=$1`, string(userID), at); err != nil {
		return fmt.Errorf("postgres: mark identity deleted: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, string(userID)); err != nil {
		return fmt.Errorf("postgres: revoke sessions: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit deletion: %w", err)
	}
	return nil
}

// CountLegacyPasswordUsers counts rows still holding a legacy password hash.
func (s *Store) CountLegacyPasswordUsers(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	var count int
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM users WHERE password_hash IS NOT NULL AND btrim(password_hash) <> ''`,
	).Scan(&count); err != nil {
		return 0, fmt.Errorf("postgres: count legacy password users: %w", err)
	}
	return count, nil
}

func scanUser(row rowScanner) (domain.User, error) {
	var (
		user        domain.User
		id          string
		email       string
		hash        sql.NullString
		createdAt   time.Time
		emailVerify bool
		phone       sql.NullString
		phoneAt     sql.NullTime
		uid         sql.NullString
		source      string
		status      string
		updatedAt   time.Time
		testPhoneAt sql.NullTime
	)
	if err := row.Scan(&id, &email, &hash, &createdAt, &emailVerify, &phone, &phoneAt,
		&uid, &source, &status, &updatedAt, &testPhoneAt); err != nil {
		return domain.User{}, err
	}
	user.ID = domain.UserID(id)
	user.Email = email
	user.PasswordHash = hash.String
	user.CreatedAt = createdAt
	user.EmailVerified = emailVerify
	user.PhoneNumber = phone.String
	user.PhoneVerifiedAt = nil
	if phoneAt.Valid {
		t := phoneAt.Time
		user.PhoneVerifiedAt = &t
		user.PhoneVerified = true
	}
	if testPhoneAt.Valid {
		t := testPhoneAt.Time
		user.PhoneTestVerifiedAt = &t
		user.PhoneTestVerified = true
	}
	user.FirebaseUID = uid.String
	user.AuthSource = domain.AuthSource(source)
	user.Status = domain.UserStatus(status)
	user.UpdatedAt = updatedAt
	return user, nil
}

func phoneVerifiedAt(in domain.FirebaseUserInput, now time.Time) *time.Time {
	if !in.PhoneVerified || strings.TrimSpace(in.PhoneNumber) == "" {
		return nil
	}
	if in.PhoneVerifiedAt != nil {
		at := in.PhoneVerifiedAt.UTC()
		return &at
	}
	at := now.UTC()
	return &at
}

func nullString(value string) *string {
	if strings.TrimSpace(value) == "" {
		return nil
	}
	return &value
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
