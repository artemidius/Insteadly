package auth

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// FirebaseService owns the server-side identity exchange and account operations. It
// imports only core ports/domain and standard library; provider SDKs stay in adapters.
type FirebaseService struct {
	sessions ports.AuthStore
	identity ports.IdentityStore
	provider ports.IdentityProvider
	legal    ports.LegalDocumentSource
	ttl      time.Duration
	now      func() time.Time
	locale   string
	// testPhoneFallback and environment drive the isolated, non-production test-only
	// phone marker. They are configured by ConfigureTestPhoneFallback.
	testPhoneFallback bool
	environment       string
}

// NewFirebaseService builds the service. A non-positive TTL falls back to 24h.
func NewFirebaseService(sessions ports.AuthStore, identity ports.IdentityStore,
	provider ports.IdentityProvider, legal ports.LegalDocumentSource, ttl time.Duration) *FirebaseService {
	if ttl <= 0 {
		ttl = defaultTTL
	}
	return &FirebaseService{
		sessions: sessions,
		identity: identity,
		provider: provider,
		legal:    legal,
		ttl:      ttl,
		now:      time.Now,
		locale:   "en",
	}
}

// SessionTTL exposes the effective session lifetime.
func (s *FirebaseService) SessionTTL() time.Duration { return s.ttl }

var phonePattern = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

// Exchange verifies an ID token, checks legal acceptance, consumes the one-time token
// hash, upserts the internal user by UID and opens the existing opaque app session.
func (s *FirebaseService) Exchange(ctx context.Context, idToken string,
	accepted []domain.LegalDocumentVersion) (user domain.User, rawSession string, created bool, err error) {
	identity, err := s.verify(ctx, idToken)
	if err != nil {
		return domain.User{}, "", false, err
	}
	required, err := s.requiredLegal(ctx)
	if err != nil {
		return domain.User{}, "", false, err
	}
	existing, found, err := s.userByFirebaseUID(ctx, identity.UID)
	if err != nil {
		return domain.User{}, "", false, err
	}
	var existingAcceptances []domain.LegalAcceptance
	if found {
		if existing.Status == domain.UserDeletionRequested {
			return domain.User{}, "", false, ports.ErrAccountDeletionPending
		}
		if existing.AuthSource != domain.AuthSourceFirebase {
			return domain.User{}, "", false, ports.ErrAccountConflict
		}
		existingAcceptances, err = s.identity.ListLegalAcceptances(ctx, existing.ID)
		if err != nil {
			return domain.User{}, "", false, fmt.Errorf("list legal acceptances: %w", err)
		}
	}
	missingExisting := missingAcceptances(required, existingAcceptances, nil)
	if len(missingAcceptances(required, existingAcceptances, accepted)) > 0 {
		return domain.User{}, "", false, ports.ErrConsentRequired
	}
	if err := s.consumeToken(ctx, idToken, identity); err != nil {
		return domain.User{}, "", false, err
	}
	user, created, err = s.identity.UpsertFirebaseUser(ctx, firebaseInput(identity, s.now()))
	if err != nil {
		if errors.Is(err, ports.ErrConflict) {
			err = ports.ErrAccountConflict
		}
		return domain.User{}, "", false, err
	}
	for _, doc := range missingExisting {
		if err := s.identity.RecordLegalAcceptance(ctx, user.ID, doc, s.locale, s.now()); err != nil {
			return domain.User{}, "", false, fmt.Errorf("record legal acceptance: %w", err)
		}
	}
	token, err := s.openSession(ctx, user.ID)
	if err != nil {
		return domain.User{}, "", false, err
	}
	return user, token, created, nil
}

// Authenticate resolves the raw app-session cookie to the user, rejecting a deleted user.
func (s *FirebaseService) Authenticate(ctx context.Context, rawSession string) (domain.User, error) {
	if strings.TrimSpace(rawSession) == "" {
		return domain.User{}, ErrUnauthenticated
	}
	session, err := s.sessions.GetSession(ctx, TokenHash(rawSession))
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return domain.User{}, ErrUnauthenticated
		}
		return domain.User{}, fmt.Errorf("get session: %w", err)
	}
	if !s.now().Before(session.ExpiresAt) {
		return domain.User{}, ErrUnauthenticated
	}
	user, err := s.sessions.GetUser(ctx, session.UserID)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return domain.User{}, ErrUnauthenticated
		}
		return domain.User{}, fmt.Errorf("get user: %w", err)
	}
	if user.Status == domain.UserDeletionRequested {
		return domain.User{}, ports.ErrAccountDeletionPending
	}
	return user, nil
}

// Logout revokes only the current app session.
func (s *FirebaseService) Logout(ctx context.Context, rawSession string) error {
	if strings.TrimSpace(rawSession) == "" {
		return nil
	}
	if err := s.sessions.DeleteSession(ctx, TokenHash(rawSession)); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// SyncIdentity updates only the signed-in user from verified claims. It never creates a
// user or changes the app session.
func (s *FirebaseService) SyncIdentity(ctx context.Context, userID domain.UserID,
	idToken string) (domain.User, error) {
	identity, err := s.verify(ctx, idToken)
	if err != nil {
		return domain.User{}, err
	}
	user, err := s.sessions.GetUser(ctx, userID)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return domain.User{}, ErrUnauthenticated
		}
		return domain.User{}, fmt.Errorf("get user: %w", err)
	}
	if user.FirebaseUID == "" || identity.UID != user.FirebaseUID {
		return domain.User{}, ports.ErrIdentityMismatch
	}
	if err := s.consumeToken(ctx, idToken, identity); err != nil {
		return domain.User{}, err
	}
	updated, err := s.identity.UpdateFirebaseIdentity(ctx, userID, firebaseInput(identity, s.now()))
	if err != nil {
		if errors.Is(err, ports.ErrConflict) {
			err = ports.ErrAccountConflict
		}
		return domain.User{}, err
	}
	return updated, nil
}

// Consents returns the current required documents and this user's acceptances.
func (s *FirebaseService) Consents(ctx context.Context, userID domain.UserID,
	locale string) (required []domain.LegalDocumentVersion, accepted []domain.LegalAcceptance, err error) {
	if strings.TrimSpace(locale) == "" {
		locale = s.locale
	}
	required, err = s.legalFor(ctx, locale)
	if err != nil {
		return nil, nil, err
	}
	accepted, err = s.identity.ListLegalAcceptances(ctx, userID)
	if err != nil {
		return nil, nil, fmt.Errorf("list legal acceptances: %w", err)
	}
	if accepted == nil {
		accepted = []domain.LegalAcceptance{}
	}
	return required, accepted, nil
}

// AcceptLegal validates every request entry against the current reviewed versions and
// records the current required set. Old acceptance rows are never deleted.
func (s *FirebaseService) AcceptLegal(ctx context.Context, userID domain.UserID,
	accepted []domain.LegalDocumentVersion, locale string) error {
	if strings.TrimSpace(locale) == "" {
		locale = s.locale
	}
	required, err := s.legalFor(ctx, locale)
	if err != nil {
		return err
	}
	current := make(map[string]string, len(required))
	for _, doc := range required {
		current[doc.ID] = doc.Version
	}
	if len(accepted) == 0 {
		return ports.ErrConsentRequired
	}
	seen := make(map[string]string, len(accepted))
	for _, entry := range accepted {
		want, ok := current[entry.ID]
		if !ok || entry.Version != want {
			return ports.ErrConsentRequired
		}
		if prev, dup := seen[entry.ID]; dup && prev != entry.Version {
			return ports.ErrConsentRequired
		}
		seen[entry.ID] = entry.Version
	}
	for id := range current {
		if _, ok := seen[id]; !ok {
			return ports.ErrConsentRequired
		}
	}
	now := s.now()
	for _, doc := range required {
		if err := s.identity.RecordLegalAcceptance(ctx, userID, doc, locale, now); err != nil {
			return fmt.Errorf("record legal acceptance: %w", err)
		}
	}
	return nil
}

// RequireFreshIdentity verifies a fresh (<=10 minute) provider token for the same
// Firebase UID and returns the verified identity. It is the shared reauth rule for
// account deletion and the synchronous owner export; it never deletes anything.
func (s *FirebaseService) RequireFreshIdentity(ctx context.Context, userID domain.UserID, idToken string) (domain.VerifiedIdentity, error) {
	identity, err := s.verify(ctx, idToken)
	if err != nil {
		return domain.VerifiedIdentity{}, err
	}
	user, err := s.sessions.GetUser(ctx, userID)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return domain.VerifiedIdentity{}, ErrUnauthenticated
		}
		return domain.VerifiedIdentity{}, fmt.Errorf("get user: %w", err)
	}
	if user.FirebaseUID == "" || identity.UID != user.FirebaseUID {
		return domain.VerifiedIdentity{}, ports.ErrIdentityMismatch
	}
	if user.Status == domain.UserDeletionRequested {
		return domain.VerifiedIdentity{}, ports.ErrAccountDeletionPending
	}
	now := s.now()
	if identity.AuthTime.IsZero() || now.Sub(identity.AuthTime) > 10*time.Minute || now.Before(identity.AuthTime) {
		return domain.VerifiedIdentity{}, ports.ErrReauthRequired
	}
	return identity, nil
}

// RequestDeletion requires a fresh token for the same UID, deletes the provider identity
// first, then atomically scrubs and revokes local state. It never deletes orders/calls.
func (s *FirebaseService) RequestDeletion(ctx context.Context, userID domain.UserID, idToken string) error {
	identity, err := s.RequireFreshIdentity(ctx, userID, idToken)
	if err != nil {
		return err
	}
	now := s.now()
	if _, err := s.identity.CreateOrGetDeletionRequest(ctx, userID, now); err != nil {
		return err
	}
	if err := s.provider.DeleteUser(ctx, identity.UID); err != nil {
		if errors.Is(err, ports.ErrIdentityProviderUnavailable) {
			return err
		}
		return ports.ErrIdentityProviderUnavailable
	}
	if err := s.identity.CompleteIdentityDeletion(ctx, userID, now); err != nil {
		return err
	}
	return nil
}

// RequireVerifiedPhone is the pure-core enforcement seam for later phone-protected
// routes. Accepts the server's authoritative provider PhoneVerified state, or the
// separate test-only marker only while the non-production test fallback is enabled.
func (s *FirebaseService) RequireVerifiedPhone(user domain.User) error {
	if user.PhoneVerified {
		return nil
	}
	if s.testPhoneFallbackAllowed() && user.PhoneTestVerified && strings.TrimSpace(user.PhoneNumber) != "" {
		return nil
	}
	return ports.ErrPhoneVerificationRequired
}

// UpToDate reports whether every current required document/version has been accepted.
func UpToDate(required []domain.LegalDocumentVersion, accepted []domain.LegalAcceptance) bool {
	for _, doc := range required {
		found := false
		for _, record := range accepted {
			if record.DocumentID == doc.ID && record.Version == doc.Version {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return len(required) > 0
}

func (s *FirebaseService) verify(ctx context.Context, rawIDToken string) (domain.VerifiedIdentity, error) {
	if strings.TrimSpace(rawIDToken) == "" {
		return domain.VerifiedIdentity{}, ports.ErrIdentityTokenInvalid
	}
	if s.provider == nil {
		return domain.VerifiedIdentity{}, ports.ErrIdentityProviderUnavailable
	}
	identity, err := s.provider.VerifyIDToken(ctx, rawIDToken)
	if err != nil {
		switch {
		case errors.Is(err, ports.ErrIdentityTokenInvalid), errors.Is(err, ports.ErrIdentityIncomplete),
			errors.Is(err, ports.ErrIdentityProviderUnavailable):
			return domain.VerifiedIdentity{}, err
		default:
			return domain.VerifiedIdentity{}, ports.ErrIdentityProviderUnavailable
		}
	}
	if err := validateIdentity(identity); err != nil {
		return domain.VerifiedIdentity{}, err
	}
	if identity.ExpiresAt.IsZero() || !s.now().Before(identity.ExpiresAt) {
		return domain.VerifiedIdentity{}, ports.ErrIdentityTokenInvalid
	}
	return identity, nil
}

func validateIdentity(identity domain.VerifiedIdentity) error {
	if strings.TrimSpace(identity.UID) == "" || strings.TrimSpace(identity.Email) == "" {
		return ports.ErrIdentityIncomplete
	}
	if strings.ContainsAny(identity.Email, " \t\r\n") || !strings.Contains(identity.Email, "@") {
		return ports.ErrIdentityIncomplete
	}
	if identity.PhoneNumber != "" && !phonePattern.MatchString(identity.PhoneNumber) {
		return ports.ErrIdentityIncomplete
	}
	return nil
}

func (s *FirebaseService) requiredLegal(ctx context.Context) ([]domain.LegalDocumentVersion, error) {
	return s.legalFor(ctx, s.locale)
}

func (s *FirebaseService) legalFor(ctx context.Context, locale string) ([]domain.LegalDocumentVersion, error) {
	if s.legal == nil {
		return nil, ports.ErrLegalUnavailable
	}
	docs, err := s.legal.RequiredLegalDocuments(ctx, locale)
	if err != nil {
		if errors.Is(err, ports.ErrLegalUnavailable) {
			return nil, ports.ErrLegalUnavailable
		}
		return nil, ports.ErrLegalUnavailable
	}
	if len(docs) == 0 {
		return nil, ports.ErrLegalUnavailable
	}
	for _, doc := range docs {
		if strings.TrimSpace(doc.ID) == "" || strings.TrimSpace(doc.Version) == "" ||
			strings.TrimSpace(doc.EffectiveDate) == "" {
			return nil, ports.ErrLegalUnavailable
		}
	}
	return docs, nil
}

func (s *FirebaseService) userByFirebaseUID(ctx context.Context, uid string) (domain.User, bool, error) {
	user, err := s.identity.GetUserByFirebaseUID(ctx, uid)
	if err != nil {
		if errors.Is(err, ports.ErrNotFound) {
			return domain.User{}, false, nil
		}
		return domain.User{}, false, fmt.Errorf("get firebase user: %w", err)
	}
	return user, true, nil
}

func (s *FirebaseService) consumeToken(ctx context.Context, rawIDToken string, identity domain.VerifiedIdentity) error {
	err := s.identity.ConsumeIdentityToken(ctx, TokenHash(rawIDToken), identity.ExpiresAt, s.now())
	if err != nil {
		if errors.Is(err, ports.ErrIdentityTokenReused) || errors.Is(err, ports.ErrConflict) {
			return ports.ErrIdentityTokenReused
		}
		return fmt.Errorf("consume identity token: %w", err)
	}
	return nil
}

func (s *FirebaseService) openSession(ctx context.Context, userID domain.UserID) (string, error) {
	token, err := newToken()
	if err != nil {
		return "", err
	}
	now := s.now()
	session := domain.Session{
		TokenHash: TokenHash(token),
		UserID:    userID,
		ExpiresAt: now.Add(s.ttl),
		CreatedAt: now,
	}
	if err := s.sessions.CreateSession(ctx, session); err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}
	return token, nil
}

func missingAcceptances(required []domain.LegalDocumentVersion, existing []domain.LegalAcceptance,
	requested []domain.LegalDocumentVersion) []domain.LegalDocumentVersion {
	want := make(map[string]string, len(requested))
	for _, doc := range requested {
		want[doc.ID] = doc.Version
	}
	var missing []domain.LegalDocumentVersion
	for _, doc := range required {
		satisfied := false
		for _, record := range existing {
			if record.DocumentID == doc.ID && record.Version == doc.Version {
				satisfied = true
				break
			}
		}
		if !satisfied {
			if version, ok := want[doc.ID]; !ok || version != doc.Version {
				missing = append(missing, doc)
			}
		}
	}
	return missing
}

func firebaseInput(identity domain.VerifiedIdentity, now time.Time) domain.FirebaseUserInput {
	phoneAt := (*time.Time)(nil)
	if identity.PhoneNumber != "" {
		at := now.UTC()
		phoneAt = &at
	}
	return domain.FirebaseUserInput{
		FirebaseUID:     identity.UID,
		Email:           strings.ToLower(strings.TrimSpace(identity.Email)),
		EmailVerified:   identity.EmailVerified,
		PhoneNumber:     identity.PhoneNumber,
		PhoneVerified:   identity.PhoneNumber != "",
		PhoneVerifiedAt: phoneAt,
	}
}
