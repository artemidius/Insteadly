package ports

import (
	"context"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// SupportStore persists the staff allowlist, just-in-time grants and the append-only
// operator audit. It has insert/list methods for audit only; there is no update or
// delete path.
type SupportStore interface {
	GetSupportOperator(ctx context.Context, userID domain.UserID) (domain.SupportOperator, error)
	UpsertSupportOperator(ctx context.Context, operator domain.SupportOperator) error
	ListSupportOperators(ctx context.Context) ([]domain.SupportOperator, error)

	CreateSupportGrant(ctx context.Context, grant domain.SupportGrant) error
	GetSupportGrant(ctx context.Context, id string) (domain.SupportGrant, error)
	RevokeSupportGrant(ctx context.Context, id string, revokedBy string, at time.Time) error
	ListSupportGrantsForOperator(ctx context.Context, operatorID domain.UserID) ([]domain.SupportGrant, error)
	ListSupportGrants(ctx context.Context) ([]domain.SupportGrant, error)
	FindActiveSupportGrant(ctx context.Context, operatorID domain.UserID, subjectType, subjectID string, scopes []string, now time.Time) (domain.SupportGrant, bool, error)

	ResolveSupportSubjectOwner(ctx context.Context, subjectType, subjectID string) (domain.UserID, error)

	// Support request intake, queue and message reads. Metadata methods never return the
	// message or operator evidence; GetSupportRequestMessage is the only content read.
	CreateSupportRequest(ctx context.Context, request domain.SupportRequest, event domain.SupportRequestEvent) (domain.SupportRequest, bool, error)
	// CreateSupportRequestWithAudit writes the request/event (or returns the existing
	// idempotent request) and the content-free operator audit row atomically. audit.SubjectID
	// is set to the saved request id; duplicate retries still write an audit row.
	CreateSupportRequestWithAudit(ctx context.Context, request domain.SupportRequest, event domain.SupportRequestEvent, audit domain.OperatorAuditEvent) (domain.SupportRequest, bool, error)
	ListSupportRequestsForUser(ctx context.Context, userID domain.UserID, limit int) ([]domain.SupportRequest, error)
	ListSupportRequestMetadata(ctx context.Context, limit int, cursor string) ([]domain.SupportRequestMetadata, string, error)
	GetSupportRequestMetadata(ctx context.Context, id string) (domain.SupportRequestMetadata, error)
	GetSupportRequestMessage(ctx context.Context, id string) (string, error)
	TransitionSupportRequest(ctx context.Context, id string, fromStatuses []string, toStatus, reasonCode, actor string, at time.Time, closedAt *time.Time, event domain.SupportRequestEvent) error
	// TransitionSupportRequestWithAudit applies the status transition and writes the
	// operator audit row in the same transaction; audit.SubjectID is set to the request id.
	TransitionSupportRequestWithAudit(ctx context.Context, id string, fromStatuses []string, toStatus, reasonCode, actor string, at time.Time, closedAt *time.Time, event domain.SupportRequestEvent, audit domain.OperatorAuditEvent) error
	ListSupportRequestEventsForUser(ctx context.Context, userID domain.UserID, limit int) ([]domain.SupportRequestEvent, error)

	AppendOperatorAudit(ctx context.Context, event domain.OperatorAuditEvent) error
	ListOperatorAudit(ctx context.Context, limit int, cursor string) ([]domain.OperatorAuditEvent, string, error)
	// ListOperatorAuditForUser returns content-free audit summaries whose subject is
	// owned by userID. Used by the owner data export; actor identifiers are reduced by
	// the export projection, not by this read.
	ListOperatorAuditForUser(ctx context.Context, userID domain.UserID, limit int) ([]domain.OperatorAuditEvent, error)
}

// SupportStoreFactory is implemented by storage adapters that own support/audit state.
type SupportStoreFactory interface {
	SupportStore() SupportStore
}
