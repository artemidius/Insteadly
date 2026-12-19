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

	AppendOperatorAudit(ctx context.Context, event domain.OperatorAuditEvent) error
	ListOperatorAudit(ctx context.Context, limit int, cursor string) ([]domain.OperatorAuditEvent, string, error)
}

// SupportStoreFactory is implemented by storage adapters that own support/audit state.
type SupportStoreFactory interface {
	SupportStore() SupportStore
}
