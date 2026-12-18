package ports

import (
	"context"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// CallConsentSource is the server-owned reviewed call/transcript consent manifest. It
// is deliberately separate from the Stage 2 account legal source. Absent, unreviewed,
// unversioned or missing documents must fail the whole set with ErrLegalUnavailable.
type CallConsentSource interface {
	RequiredCallConsentDocuments(ctx context.Context, locale string) ([]domain.LegalDocumentVersion, error)
}

// IntakeAssistant is the provider-agnostic draft proposal port. Implementations never
// persist, confirm or submit anything.
type IntakeAssistant interface {
	Draft(ctx context.Context, in domain.IntakeDraftInput) (domain.IntakeDraftProposal, error)
}

// CallCardStore persists owner-scoped call cards and the confirmed request transaction.
type CallCardStore interface {
	CreateCallCard(ctx context.Context, card domain.CallCard) (domain.CallCard, error)
	GetCallCard(ctx context.Context, userID domain.UserID, id domain.CallCardID) (domain.CallCard, error)
	ListCallCards(ctx context.Context, userID domain.UserID) ([]domain.CallCard, error)
	UpdateCallCard(ctx context.Context, userID domain.UserID, id domain.CallCardID,
		expectedRevision int, apply func(*domain.CallCard) error) (domain.CallCard, error)
	// ConfirmCallCard atomically marks the card confirmed, inserts the request,
	// the specific candidate snapshot when applicable, and the consent snapshot.
	ConfirmCallCard(ctx context.Context, userID domain.UserID, id domain.CallCardID,
		expectedRevision int, docs []domain.LegalAcceptance, authorizedAt, now time.Time,
		makeRequest func(domain.CallCard) (domain.CallRequest, error)) (domain.CallRequest, domain.CallCard, error)
	GetCallRequest(ctx context.Context, userID domain.UserID, id domain.CallRequestID) (domain.CallRequest, error)
	ListCallRequests(ctx context.Context, userID domain.UserID) ([]domain.CallRequest, error)
}
