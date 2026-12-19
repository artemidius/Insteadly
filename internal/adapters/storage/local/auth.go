package local

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// The local store also implements ports.AuthStore and ports.IdentityStore for
// development: users are persisted in one JSON file, sessions and one-time token hashes
// live in memory (a restart logs everyone out, documented).
var (
	_ ports.AuthStore     = (*Store)(nil)
	_ ports.IdentityStore = (*Store)(nil)
)

// localUser is the on-disk user record. domain.User excludes internal fields from JSON,
// so the adapter uses its own record to persist hashes/identity state without exposing
// them on the API. Old files without the Stage 2 fields load with zero values.
type localUser struct {
	ID                  string                   `json:"id"`
	Email               string                   `json:"email"`
	PasswordHash        string                   `json:"password_hash,omitempty"`
	CreatedAt           time.Time                `json:"created_at"`
	EmailVerified       bool                     `json:"email_verified,omitempty"`
	PhoneNumber         string                   `json:"phone_number,omitempty"`
	PhoneVerifiedAt     *time.Time               `json:"phone_verified_at,omitempty"`
	TestPhoneVerifiedAt *time.Time               `json:"test_phone_verified_at,omitempty"`
	FirebaseUID         string                   `json:"firebase_uid,omitempty"`
	AuthSource          domain.AuthSource        `json:"auth_source,omitempty"`
	Status              domain.UserStatus        `json:"status,omitempty"`
	UpdatedAt           time.Time                `json:"updated_at,omitempty"`
	LegalAcceptances    []domain.LegalAcceptance `json:"legal_acceptances,omitempty"`
	DeletionRequestedAt *time.Time               `json:"deletion_requested_at,omitempty"`
	IdentityDeletedAt   *time.Time               `json:"identity_deleted_at,omitempty"`
}

func (s *Store) usersPath() string { return filepath.Join(s.dir, "auth", "users.json") }

// CreateUser persists a user with an already-hashed password, assigning an ID and
// timestamp. Duplicate (case-insensitive) emails return ports.ErrConflict.
func (s *Store) CreateUser(ctx context.Context, email, passwordHash string) (domain.User, error) {
	if err := ctx.Err(); err != nil {
		return domain.User{}, err
	}
	email = normalizeEmail(email)
	if email == "" {
		return domain.User{}, fmt.Errorf("local auth: email is required")
	}
	s.authMu.Lock()
	defer s.authMu.Unlock()

	users, err := s.readUsersLocked()
	if err != nil {
		return domain.User{}, err
	}
	if _, taken := users[email]; taken {
		return domain.User{}, fmt.Errorf("local auth: user %s: %w", email, ports.ErrConflict)
	}
	now := time.Now()
	user := domain.User{
		ID:           domain.NewUserID(),
		Email:        email,
		PasswordHash: passwordHash,
		AuthSource:   domain.AuthSourceLegacyPassword,
		Status:       domain.UserActive,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	record := localUser{
		ID:           string(user.ID),
		Email:        user.Email,
		PasswordHash: user.PasswordHash,
		CreatedAt:    user.CreatedAt,
		AuthSource:   user.AuthSource,
		Status:       user.Status,
		UpdatedAt:    now,
	}
	users[email] = record
	if err := s.writeUsersLocked(users); err != nil {
		return domain.User{}, err
	}
	return record.user(), nil
}

// GetUserByEmail returns the user or an error wrapping ports.ErrNotFound. The comparison
// is case-insensitive.
func (s *Store) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	if err := ctx.Err(); err != nil {
		return domain.User{}, err
	}
	s.authMu.RLock()
	defer s.authMu.RUnlock()

	users, err := s.readUsersLocked()
	if err != nil {
		return domain.User{}, err
	}
	record, ok := users[normalizeEmail(email)]
	if !ok {
		return domain.User{}, fmt.Errorf("local auth: user %s: %w", normalizeEmail(email), ports.ErrNotFound)
	}
	return record.user(), nil
}

// GetUser returns the user by ID or an error wrapping ports.ErrNotFound.
func (s *Store) GetUser(ctx context.Context, id domain.UserID) (domain.User, error) {
	if err := ctx.Err(); err != nil {
		return domain.User{}, err
	}
	s.authMu.RLock()
	defer s.authMu.RUnlock()

	users, err := s.readUsersLocked()
	if err != nil {
		return domain.User{}, err
	}
	for _, record := range users {
		if record.ID == string(id) {
			return record.user(), nil
		}
	}
	return domain.User{}, fmt.Errorf("local auth: user %s: %w", id, ports.ErrNotFound)
}

// GetUserByFirebaseUID resolves the UID-only mapping.
func (s *Store) GetUserByFirebaseUID(ctx context.Context, uid string) (domain.User, error) {
	if err := ctx.Err(); err != nil {
		return domain.User{}, err
	}
	if strings.TrimSpace(uid) == "" {
		return domain.User{}, fmt.Errorf("local auth: firebase uid is required")
	}
	s.authMu.RLock()
	defer s.authMu.RUnlock()
	users, err := s.readUsersLocked()
	if err != nil {
		return domain.User{}, err
	}
	for _, record := range users {
		if record.FirebaseUID == uid {
			return record.user(), nil
		}
	}
	return domain.User{}, fmt.Errorf("local auth: firebase user: %w", ports.ErrNotFound)
}

// UpsertFirebaseUser creates or synchronises by Firebase UID. Email conflicts never
// merge accounts.
func (s *Store) UpsertFirebaseUser(ctx context.Context, in domain.FirebaseUserInput) (domain.User, bool, error) {
	if err := ctx.Err(); err != nil {
		return domain.User{}, false, err
	}
	in.Email = normalizeEmail(in.Email)
	if strings.TrimSpace(in.FirebaseUID) == "" || in.Email == "" {
		return domain.User{}, false, fmt.Errorf("local auth: firebase uid and email are required")
	}
	s.authMu.Lock()
	defer s.authMu.Unlock()
	users, err := s.readUsersLocked()
	if err != nil {
		return domain.User{}, false, err
	}
	now := time.Now()
	phoneAt := phoneVerifiedAt(in, now)
	for key, record := range users {
		if record.FirebaseUID != in.FirebaseUID {
			continue
		}
		if other, ok := users[in.Email]; ok && other.ID != record.ID {
			return domain.User{}, false, fmt.Errorf("local auth: email conflict: %w", ports.ErrAccountConflict)
		}
		updated := applyFirebase(record, in, phoneAt, now)
		delete(users, key)
		users[updated.Email] = updated
		if err := s.writeUsersLocked(users); err != nil {
			return domain.User{}, false, err
		}
		return updated.user(), false, nil
	}
	if _, taken := users[in.Email]; taken {
		return domain.User{}, false, fmt.Errorf("local auth: email conflict: %w", ports.ErrAccountConflict)
	}
	id := domain.NewUserID()
	record := localUser{
		ID:          string(id),
		Email:       in.Email,
		CreatedAt:   now,
		AuthSource:  domain.AuthSourceFirebase,
		Status:      domain.UserActive,
		UpdatedAt:   now,
		FirebaseUID: in.FirebaseUID,
	}
	record = applyFirebase(record, in, phoneAt, now)
	users[in.Email] = record
	if err := s.writeUsersLocked(users); err != nil {
		return domain.User{}, false, err
	}
	return record.user(), true, nil
}

// UpdateFirebaseIdentity updates an existing UID-mapped user only.
func (s *Store) UpdateFirebaseIdentity(ctx context.Context, userID domain.UserID, in domain.FirebaseUserInput) (domain.User, error) {
	if err := ctx.Err(); err != nil {
		return domain.User{}, err
	}
	in.Email = normalizeEmail(in.Email)
	if strings.TrimSpace(in.FirebaseUID) == "" || in.Email == "" {
		return domain.User{}, fmt.Errorf("local auth: firebase uid and email are required")
	}
	s.authMu.Lock()
	defer s.authMu.Unlock()
	users, err := s.readUsersLocked()
	if err != nil {
		return domain.User{}, err
	}
	now := time.Now()
	for key, record := range users {
		if record.ID != string(userID) || record.AuthSource != domain.AuthSourceFirebase {
			continue
		}
		if record.FirebaseUID != in.FirebaseUID {
			return domain.User{}, fmt.Errorf("local auth: identity mismatch: %w", ports.ErrIdentityMismatch)
		}
		if other, ok := users[in.Email]; ok && other.ID != record.ID {
			return domain.User{}, fmt.Errorf("local auth: email conflict: %w", ports.ErrAccountConflict)
		}
		updated := applyFirebase(record, in, phoneVerifiedAt(in, now), now)
		delete(users, key)
		users[updated.Email] = updated
		if err := s.writeUsersLocked(users); err != nil {
			return domain.User{}, err
		}
		return updated.user(), nil
	}
	return domain.User{}, fmt.Errorf("local auth: user %s: %w", userID, ports.ErrNotFound)
}

// SetTestPhoneVerified records the phone and the separate test-only marker. It never
// changes PhoneVerifiedAt, so the provider state remains authoritative.
func (s *Store) SetTestPhoneVerified(ctx context.Context, userID domain.UserID, phone string, at time.Time) (domain.User, error) {
	if err := ctx.Err(); err != nil {
		return domain.User{}, err
	}
	phone = strings.TrimSpace(phone)
	if phone == "" {
		return domain.User{}, fmt.Errorf("local auth: phone is required")
	}
	s.authMu.Lock()
	defer s.authMu.Unlock()
	users, err := s.readUsersLocked()
	if err != nil {
		return domain.User{}, err
	}
	at = at.UTC()
	for key, record := range users {
		if record.ID != string(userID) {
			continue
		}
		record.PhoneNumber = phone
		record.TestPhoneVerifiedAt = &at
		record.UpdatedAt = at
		users[key] = record
		if err := s.writeUsersLocked(users); err != nil {
			return domain.User{}, err
		}
		return record.user(), nil
	}
	return domain.User{}, fmt.Errorf("local auth: user %s: %w", userID, ports.ErrNotFound)
}

// RecordLegalAcceptance appends an acceptance; an existing exact version is a no-op.
func (s *Store) RecordLegalAcceptance(ctx context.Context, userID domain.UserID, doc domain.LegalDocumentVersion, locale string, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.authMu.Lock()
	defer s.authMu.Unlock()
	users, err := s.readUsersLocked()
	if err != nil {
		return err
	}
	for key, record := range users {
		if record.ID != string(userID) {
			continue
		}
		for _, existing := range record.LegalAcceptances {
			if existing.DocumentID == doc.ID && existing.Version == doc.Version {
				return nil
			}
		}
		record.LegalAcceptances = append(record.LegalAcceptances, domain.LegalAcceptance{
			DocumentID:    doc.ID,
			Version:       doc.Version,
			EffectiveDate: doc.EffectiveDate,
			Locale:        locale,
			AcceptedAt:    at.UTC(),
		})
		users[key] = record
		return s.writeUsersLocked(users)
	}
	return fmt.Errorf("local auth: user %s: %w", userID, ports.ErrNotFound)
}

// ListLegalAcceptances returns acceptances in append order.
func (s *Store) ListLegalAcceptances(ctx context.Context, userID domain.UserID) ([]domain.LegalAcceptance, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.authMu.RLock()
	defer s.authMu.RUnlock()
	users, err := s.readUsersLocked()
	if err != nil {
		return nil, err
	}
	for _, record := range users {
		if record.ID == string(userID) {
			out := append([]domain.LegalAcceptance(nil), record.LegalAcceptances...)
			if out == nil {
				out = []domain.LegalAcceptance{}
			}
			return out, nil
		}
	}
	return nil, fmt.Errorf("local auth: user %s: %w", userID, ports.ErrNotFound)
}

// ConsumeIdentityToken records the hash once. Expired hashes are pruned opportunistically.
func (s *Store) ConsumeIdentityToken(ctx context.Context, tokenHash string, expiresAt, now time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(tokenHash) == "" {
		return fmt.Errorf("local auth: identity token hash is required")
	}
	s.authMu.Lock()
	defer s.authMu.Unlock()
	if s.tokenUses == nil {
		s.tokenUses = make(map[string]time.Time)
	}
	for hash, exp := range s.tokenUses {
		if !now.Before(exp) {
			delete(s.tokenUses, hash)
		}
	}
	if _, used := s.tokenUses[tokenHash]; used {
		return ports.ErrIdentityTokenReused
	}
	s.tokenUses[tokenHash] = expiresAt
	return nil
}

// CreateOrGetDeletionRequest creates the durable request once and returns it thereafter.
func (s *Store) CreateOrGetDeletionRequest(ctx context.Context, userID domain.UserID, at time.Time) (domain.AccountDeletionRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.AccountDeletionRequest{}, err
	}
	s.authMu.Lock()
	defer s.authMu.Unlock()
	users, err := s.readUsersLocked()
	if err != nil {
		return domain.AccountDeletionRequest{}, err
	}
	for key, record := range users {
		if record.ID != string(userID) {
			continue
		}
		if record.DeletionRequestedAt == nil {
			at = at.UTC()
			record.DeletionRequestedAt = &at
			record.UpdatedAt = at
			users[key] = record
			if err := s.writeUsersLocked(users); err != nil {
				return domain.AccountDeletionRequest{}, err
			}
		}
		return deletionRequest(record), nil
	}
	return domain.AccountDeletionRequest{}, fmt.Errorf("local auth: user %s: %w", userID, ports.ErrNotFound)
}

// CompleteIdentityDeletion marks the request, scrubs email/phone, releases the email
// through a tombstone and revokes every session for the user.
func (s *Store) CompleteIdentityDeletion(ctx context.Context, userID domain.UserID, at time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.authMu.Lock()
	defer s.authMu.Unlock()
	users, err := s.readUsersLocked()
	if err != nil {
		return err
	}
	at = at.UTC()
	for key, record := range users {
		if record.ID != string(userID) {
			continue
		}
		delete(users, key)
		record.Email = domain.DeletionTombstoneEmail(userID)
		record.EmailVerified = false
		record.PhoneNumber = ""
		record.PhoneVerifiedAt = nil
		record.TestPhoneVerifiedAt = nil
		record.PasswordHash = ""
		record.Status = domain.UserDeletionRequested
		record.UpdatedAt = at
		if record.AuthSource == "" {
			record.AuthSource = domain.AuthSourceLegacyPassword
		}
		if record.DeletionRequestedAt == nil {
			record.DeletionRequestedAt = &at
		}
		deletedAt := at
		record.IdentityDeletedAt = &deletedAt
		users[record.Email] = record
		for hash, session := range s.sessions {
			if session.UserID == userID {
				delete(s.sessions, hash)
			}
		}
		return s.writeUsersLocked(users)
	}
	return fmt.Errorf("local auth: user %s: %w", userID, ports.ErrNotFound)
}

// CountLegacyPasswordUsers counts rows still holding a legacy password hash.
func (s *Store) CountLegacyPasswordUsers(ctx context.Context) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	s.authMu.RLock()
	defer s.authMu.RUnlock()
	users, err := s.readUsersLocked()
	if err != nil {
		return 0, err
	}
	count := 0
	for _, record := range users {
		if strings.TrimSpace(record.PasswordHash) != "" {
			count++
		}
	}
	return count, nil
}

// CreateSession stores a login session in memory, keyed by the token hash.
func (s *Store) CreateSession(ctx context.Context, session domain.Session) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(session.TokenHash) == "" {
		return fmt.Errorf("local auth: session token hash is required")
	}
	s.authMu.Lock()
	defer s.authMu.Unlock()
	if s.sessions == nil {
		s.sessions = make(map[string]domain.Session)
	}
	s.sessions[session.TokenHash] = session
	return nil
}

// GetSession returns the session by token hash, or ports.ErrNotFound when it is missing
// or expired.
func (s *Store) GetSession(ctx context.Context, tokenHash string) (domain.Session, error) {
	if err := ctx.Err(); err != nil {
		return domain.Session{}, err
	}
	s.authMu.RLock()
	defer s.authMu.RUnlock()
	session, ok := s.sessions[tokenHash]
	if !ok || !time.Now().Before(session.ExpiresAt) {
		return domain.Session{}, fmt.Errorf("local auth: session: %w", ports.ErrNotFound)
	}
	return session, nil
}

// DeleteSession revokes a session. Deleting a missing session is not an error.
func (s *Store) DeleteSession(ctx context.Context, tokenHash string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.authMu.Lock()
	defer s.authMu.Unlock()
	delete(s.sessions, tokenHash)
	return nil
}

// readUsersLocked decodes the users file. A missing file is an empty store. The caller
// must hold authMu (read or write).
func (s *Store) readUsersLocked() (map[string]localUser, error) {
	path := s.usersPath()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return make(map[string]localUser), nil
		}
		return nil, fmt.Errorf("local auth: read users: %w", err)
	}
	users := make(map[string]localUser)
	if err := json.Unmarshal(data, &users); err != nil {
		return nil, fmt.Errorf("local auth: decode users: %w", err)
	}
	if users == nil {
		users = make(map[string]localUser)
	}
	return users, nil
}

// writeUsersLocked atomically replaces the users file (0600, parent 0750). The caller must
// hold authMu for writing.
func (s *Store) writeUsersLocked(users map[string]localUser) error {
	path := s.usersPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return fmt.Errorf("local auth: create users dir: %w", err)
	}
	data, err := json.MarshalIndent(users, "", "  ")
	if err != nil {
		return fmt.Errorf("local auth: encode users: %w", err)
	}
	if err := writeAtomic(path, 0o600, func(w io.Writer) error {
		_, err := w.Write(data)
		return err
	}); err != nil {
		return fmt.Errorf("local auth: %w", err)
	}
	return nil
}

func (r localUser) user() domain.User {
	source := r.AuthSource
	if source == "" {
		source = domain.AuthSourceLegacyPassword
	}
	status := r.Status
	if status == "" {
		status = domain.UserActive
	}
	updated := r.UpdatedAt
	if updated.IsZero() {
		updated = r.CreatedAt
	}
	return domain.User{
		ID:                  domain.UserID(r.ID),
		Email:               r.Email,
		EmailVerified:       r.EmailVerified,
		PhoneNumber:         r.PhoneNumber,
		PhoneVerified:       r.PhoneVerifiedAt != nil,
		PhoneVerifiedAt:     r.PhoneVerifiedAt,
		PhoneTestVerified:   r.TestPhoneVerifiedAt != nil,
		PhoneTestVerifiedAt: r.TestPhoneVerifiedAt,
		FirebaseUID:         r.FirebaseUID,
		PasswordHash:        r.PasswordHash,
		AuthSource:          source,
		Status:              status,
		CreatedAt:           r.CreatedAt,
		UpdatedAt:           updated,
	}
}

func applyFirebase(record localUser, in domain.FirebaseUserInput, phoneAt *time.Time, now time.Time) localUser {
	record.Email = in.Email
	record.EmailVerified = in.EmailVerified
	if strings.TrimSpace(in.PhoneNumber) != "" {
		// A real provider phone replaces provider state and the test-only marker.
		record.PhoneNumber = in.PhoneNumber
		record.PhoneVerifiedAt = phoneAt
		record.TestPhoneVerifiedAt = nil
	} else {
		// An absent provider phone clears the provider-authoritative verification. Only
		// the separate test-only marker (and its phone) survives when present.
		record.PhoneVerifiedAt = nil
		if record.TestPhoneVerifiedAt == nil {
			record.PhoneNumber = ""
		}
	}
	record.FirebaseUID = in.FirebaseUID
	record.PasswordHash = ""
	record.AuthSource = domain.AuthSourceFirebase
	record.Status = domain.UserActive
	record.UpdatedAt = now
	return record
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

func deletionRequest(record localUser) domain.AccountDeletionRequest {
	var requested time.Time
	if record.DeletionRequestedAt != nil {
		requested = *record.DeletionRequestedAt
	}
	return domain.AccountDeletionRequest{
		UserID:            domain.UserID(record.ID),
		RequestedAt:       requested,
		IdentityDeletedAt: record.IdentityDeletedAt,
	}
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}
