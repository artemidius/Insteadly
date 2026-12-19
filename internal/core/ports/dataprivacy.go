package ports

import (
	"context"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// AccountDeletionCalls is the narrow call-engine seam for account deletion. It reuses
// the existing owner-cancel semantics and never adds engine/scheduler rules.
type AccountDeletionCalls interface {
	// CancelForDeletion cancels every non-terminal call request for the user using the
	// existing owner-cancel/mark-cancel-requested operations. It returns how many
	// requests were transitioned.
	CancelForDeletion(ctx context.Context, userID domain.UserID) (int, error)
	// ActiveAttempts counts attempts still preparing/scheduled/dialing/ringing/in_call.
	ActiveAttempts(ctx context.Context, userID domain.UserID) (int, error)
}

// AccountRestrictionReader is the read-only abuse-restriction surface consumed by the
// call scheduler and credit checkout. The store is the single writer (operator CLI).
type AccountRestrictionReader interface {
	FindActiveAccountRestriction(ctx context.Context, userID domain.UserID, scope string, now time.Time) (domain.AccountRestriction, bool, error)
}

// AccountRestrictionStore is the audited, reversible per-user restriction state.
type AccountRestrictionStore interface {
	AccountRestrictionReader
	UpsertAccountRestriction(ctx context.Context, restriction domain.AccountRestriction) error
	ReleaseAccountRestriction(ctx context.Context, userID domain.UserID, scope, releasedBy string, at time.Time) error
	ListAccountRestrictions(ctx context.Context) ([]domain.AccountRestriction, error)
}

// DataPrivacyStore persists Stage 5B retention/deletion/export/hold state. It contains
// no content API: proof and audit rows are counts, states and safe codes only.
type DataPrivacyStore interface {
	AccountRestrictionStore

	// Holds
	CreateRetentionHold(ctx context.Context, hold domain.RetentionHold) error
	ListRetentionHolds(ctx context.Context, includeReleased bool) ([]domain.RetentionHold, error)
	ReleaseRetentionHold(ctx context.Context, id, releasedBy string, at time.Time) error
	ListActiveRetentionHoldsForUser(ctx context.Context, userID domain.UserID, now time.Time) ([]domain.RetentionHold, error)

	// Stage 2 account-deletion request extension and data-deletion state machine.
	GetAccountDeletionRequest(ctx context.Context, userID domain.UserID) (domain.AccountDeletionRequest, bool, error)
	ListDeletionRequestsAwaitingData(ctx context.Context, now time.Time, limit int) ([]domain.AccountDeletionRequest, error)
	ClaimDeletionRequest(ctx context.Context, userID domain.UserID, owner string, now, leaseUntil time.Time) (bool, error)
	UpdateDeletionState(ctx context.Context, userID domain.UserID, state, errorClass, policyVersion string, at time.Time) error
	CompleteDeletionData(ctx context.Context, userID domain.UserID, policyVersion string, at time.Time) error
	SaveDeletionStep(ctx context.Context, step domain.AccountDeletionStep) error
	ListDeletionSteps(ctx context.Context, userID domain.UserID) ([]domain.AccountDeletionStep, error)

	// Bounded retention operations. userID empty means all users. now is used to evaluate
	// active holds; cutoff is the policy cut-off. Held users/classes are never mutated.
	CountRetentionCandidates(ctx context.Context, class string, cutoff, now time.Time, userID domain.UserID) (int, error)
	DeleteRetentionBatch(ctx context.Context, class string, cutoff, now time.Time, userID domain.UserID, limit int) (int, error)
	// Per-user class deletion/count for the account-deletion job.
	CountUserClass(ctx context.Context, userID domain.UserID, class string) (int, error)
	DeleteUserClass(ctx context.Context, userID domain.UserID, class string) (int, error)

	// Retention runs and scheduler lease.
	CreateRetentionRun(ctx context.Context, run domain.RetentionRun) error
	FinishRetentionRun(ctx context.Context, id, state, errorClass string, counts map[string]int, at time.Time) error
	ListRetentionRuns(ctx context.Context, limit int) ([]domain.RetentionRun, error)
	ClaimRetentionLease(ctx context.Context, owner string, now, until time.Time) (bool, error)
	ReleaseRetentionLease(ctx context.Context, owner string) error

	// Synchronous export audit (no content).
	CreateAccountDataExport(ctx context.Context, export domain.AccountDataExport) error
	CompleteAccountDataExport(ctx context.Context, id, state, errorClass string, byteSize int64, counts map[string]int, at time.Time) error
	ListAccountDataExports(ctx context.Context, userID domain.UserID, limit int) ([]domain.AccountDataExport, error)
}

// DataPrivacyStoreFactory is implemented by storage adapters that own 5B state.
type DataPrivacyStoreFactory interface {
	DataPrivacyStore() DataPrivacyStore
}
