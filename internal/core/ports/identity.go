package ports

import (
	"context"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// IdentityProvider verifies provider ID tokens and deletes provider identities. It
// never returns a raw token on error.
type IdentityProvider interface {
	// VerifyIDToken verifies signature, issuer, audience, expiry and provider
	// revocation/disabled state.
	VerifyIDToken(ctx context.Context, rawIDToken string) (domain.VerifiedIdentity, error)
	// DeleteUser deletes the provider identity. A missing user is success.
	DeleteUser(ctx context.Context, uid string) error
}

// IdentityStore persists Firebase identity mappings, legal acceptances, one-time token
// hashes and deletion requests. Implementations are the local and Postgres stores.
type IdentityStore interface {
	GetUserByFirebaseUID(ctx context.Context, uid string) (domain.User, error)
	// UpsertFirebaseUser creates a user (created=true) or synchronises an existing one
	// by UID. An email conflict is ErrAccountConflict; there is no email auto-link.
	UpsertFirebaseUser(ctx context.Context, in domain.FirebaseUserInput) (domain.User, bool, error)
	// UpdateFirebaseIdentity updates an existing user only; it never creates one.
	UpdateFirebaseIdentity(ctx context.Context, userID domain.UserID, in domain.FirebaseUserInput) (domain.User, error)
	// SetTestPhoneVerified records the phone and the separate test-only marker. It never
	// sets the provider-owned PhoneVerifiedAt state.
	SetTestPhoneVerified(ctx context.Context, userID domain.UserID, phone string, at time.Time) (domain.User, error)
	// RecordLegalAcceptance is append-only and idempotent for user/doc/version.
	RecordLegalAcceptance(ctx context.Context, userID domain.UserID, doc domain.LegalDocumentVersion, locale string, at time.Time) error
	ListLegalAcceptances(ctx context.Context, userID domain.UserID) ([]domain.LegalAcceptance, error)
	// ConsumeIdentityToken inserts the sha256 hash; ErrIdentityTokenReused means replay.
	ConsumeIdentityToken(ctx context.Context, tokenHash string, expiresAt, now time.Time) error
	// CompleteIdentityDeletion atomically marks the request, scrubs identity fields,
	// sets the user status and revokes all sessions.
	CompleteIdentityDeletion(ctx context.Context, userID domain.UserID, at time.Time) error
	CreateOrGetDeletionRequest(ctx context.Context, userID domain.UserID, at time.Time) (domain.AccountDeletionRequest, error)
	CountLegacyPasswordUsers(ctx context.Context) (int, error)
}

// LegalDocumentSource returns only reviewed, versioned required documents. A missing,
// unreviewed or unversioned required document returns ErrLegalUnavailable for the whole
// set, never a partial list.
type LegalDocumentSource interface {
	RequiredLegalDocuments(ctx context.Context, locale string) ([]domain.LegalDocumentVersion, error)
}
