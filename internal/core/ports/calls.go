package ports

import (
	"context"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// CallAttemptStore is the narrow engine-facing seam. Get/Update project one row of
// call_attempts into the existing engine DTO; no legacy Order row is read or written.
// Create/List are deliberately unsupported through this seam.
type CallAttemptStore interface {
	OrderStore
	CallAttemptBackend
}

// CallAttemptBackend is the lower-level attempt persistence used by the calls
// scheduler and by the engine projection adapter.
type CallAttemptBackend interface {
	GetAttempt(ctx context.Context, id domain.CallID) (domain.CallAttempt, error)
	UpdateAttempt(ctx context.Context, id domain.CallID, fn func(*domain.CallAttempt) error) (domain.CallAttempt, error)
}

// CandidateResolver resolves specific or any-suitable call candidates under the
// directory visibility rule and market/language gates.
type CandidateResolver interface {
	ResolveCallCandidates(ctx context.Context, target domain.CallCardTarget, marketID, callLanguage string,
		excluded []domain.PracticeID, limit int) ([]domain.Practice, error)
	ResolveCallPractice(ctx context.Context, marketID string, id domain.PracticeID,
		callLanguage string) (domain.Practice, error)
}

// CallStore is the persistence surface for call-request orchestration, owner
// cancellation, attempts, appointments and the durable dialing switch.
type CallStore interface {
	CallAttemptBackend

	// ListDueRequests returns confirmed/needs_credits requests needing preparation and
	// scheduled requests whose next_attempt_at is due, with no active lease.
	ListDueRequests(ctx context.Context, now time.Time, limit int) ([]domain.CallRequest, error)
	ClaimRequest(ctx context.Context, id domain.CallRequestID, owner string, until time.Time) (domain.CallRequest, error)
	ReleaseRequestLease(ctx context.Context, id domain.CallRequestID, owner string) error
	RenewRequestLease(ctx context.Context, id domain.CallRequestID, owner string, until time.Time) error

	CreateAttempt(ctx context.Context, a domain.CallAttempt) (domain.CallAttempt, error)
	ListCandidates(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID) ([]domain.CallRequestCandidate, error)
	SaveCandidates(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, practices []domain.Practice) ([]domain.CallRequestCandidate, error)
	UpdateCandidateStatus(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, candidateID, status string) error
	ScheduleAttempt(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, attemptID domain.CallID,
		reservationID domain.CreditReservationID, scheduledFor, now time.Time) (domain.CallRequest, error)
	MarkCalling(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, now time.Time) (domain.CallRequest, error)
	FinalizeAttempt(ctx context.Context, in domain.AttemptFinalization) (domain.CallRequest, error)
	DeferRequest(ctx context.Context, userID domain.UserID, id domain.CallRequestID, next time.Time,
		blockedReason string, now time.Time) (domain.CallRequest, error)
	CompleteRequest(ctx context.Context, userID domain.UserID, id domain.CallRequestID,
		outcome domain.Outcome, now time.Time) (domain.CallRequest, error)

	CancelRequestPreDial(ctx context.Context, userID domain.UserID, id domain.CallRequestID,
		actor string, now time.Time) (domain.CallRequest, *domain.CreditReservationID, error)
	MarkCancelRequested(ctx context.Context, userID domain.UserID, id domain.CallRequestID,
		now time.Time) (domain.CallRequest, error)

	ReadCallControl(ctx context.Context) (domain.CallControl, error)
	WriteCallControl(ctx context.Context, control domain.CallControl) error
	ListActiveAttempts(ctx context.Context) ([]domain.CallAttempt, error)
	ListPendingFinalizationAttempts(ctx context.Context) ([]domain.CallAttempt, error)
	ListAttemptsByRequest(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID) ([]domain.CallAttempt, error)
	ListAttemptsForLimits(ctx context.Context, since time.Time) ([]domain.CallAttempt, error)

	GetCallRequest(ctx context.Context, userID domain.UserID, id domain.CallRequestID) (domain.CallRequest, error)
	ListCallRequests(ctx context.Context, userID domain.UserID) ([]domain.CallRequest, error)
	ListAppointments(ctx context.Context, userID domain.UserID) ([]domain.Appointment, error)
	GetAppointment(ctx context.Context, userID domain.UserID, id domain.AppointmentID) (domain.Appointment, error)
}

// CallStoreFactory is implemented by the storage adapters so the composition root can
// obtain the call store and the engine attempt seam from one concrete store.
type CallStoreFactory interface {
	CallStore() CallStore
	CallAttemptStore() CallAttemptStore
}
