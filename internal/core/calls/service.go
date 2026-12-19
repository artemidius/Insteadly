// Package calls owns the Stage 4A call-request lifecycle: scheduling, candidates,
// durable attempts, credit integration, structured outcomes, appointments, owner
// cancellation, recovery and the durable dialing switch. It reuses the existing runner
// and agent through a second composition over call_attempts.
package calls

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/metrics"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// ErrAlreadyCompleted is returned by the owner-cancel endpoint for a completed request.
var ErrAlreadyCompleted = errors.New("calls: request already completed")

// CancelOutcome is the owner-cancel API outcome class.
type CancelOutcome string

const (
	CancelPreDial CancelOutcome = "cancelled"
	CancelCalling CancelOutcome = "calling"
	CancelAlready CancelOutcome = "already_cancelled"
)

// CreditAPI is the narrow credit service surface the calls package uses. It is
// implemented by *credits.Service, the sole ledger writer.
type CreditAPI interface {
	Reserve(ctx context.Context, in credits.ReserveInput) (domain.CreditReservation, error)
	Consume(ctx context.Context, in credits.ConsumeInput) (domain.CreditReservation, error)
	Release(ctx context.Context, in credits.ReleaseInput) (domain.CreditReservation, error)
	RequestCreditUsage(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID) (reserved, consumed int, err error)
	RequestCreditUsageTx(tx ports.CreditTx, userID domain.UserID, requestID domain.CallRequestID) (reserved, consumed int, err error)
	WithUserLock(ctx context.Context, userID domain.UserID, fn func() error) error
	WithCreditTx(ctx context.Context, userID domain.UserID, fn func(ports.CreditTx) error) error
	ConsumeTx(ctx context.Context, tx ports.CreditTx, in credits.ConsumeInput) (domain.CreditReservation, error)
	ReleaseTx(ctx context.Context, tx ports.CreditTx, in credits.ReleaseInput) (domain.CreditReservation, error)
	ReleaseOutstandingForRequest(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, actor, reason string) error
}

// Runner is the slice of runner.Runner this package invokes for one attempt.
type Runner interface {
	Run(ctx context.Context, id domain.OrderID) (domain.Order, error)
}

// Service is the calls use-case layer, shared by the scheduler, the owner-cancel API
// and the owner reads.
type Service struct {
	Store        ports.CallStore
	Credits      CreditAPI
	Resolver     ports.CandidateResolver
	Catalogue    ports.CatalogueSource
	Consent      ports.CallConsentSource
	Users        ports.AuthStore
	Cards        ports.CallCardStore
	Runner       Runner
	Restrictions ports.AccountRestrictionReader
	Metrics      *metrics.Registry
	// AllowTestPhone accepts 6C's isolated test-only phone marker. Only the demo
	// composition sets it, and only when 6C's fallback flag is enabled. The real call
	// path leaves it false, so the test marker can never authorize a real call.
	AllowTestPhone bool

	Events   *StatusHub
	Registry *ActiveRegistry
	Clock    func() time.Time
	Config   Config
	Profiles map[string]Profile

	WorkerID string
	Log      *slog.Logger

	prepOnce sync.Once
	schedMu  sync.Mutex
	started  bool
	closed   bool
	cancel   context.CancelFunc
	loopDone chan struct{}
	inflight int
	wg       sync.WaitGroup
}

// RequestDetail is the owner detail projection source: request, owner attempts and the
// optional appointment. HTTP projects only safe fields from these types.
type RequestDetail struct {
	Request     domain.CallRequest
	Attempts    []domain.CallAttempt
	Appointment *domain.Appointment
}

func (s *Service) now() time.Time {
	if s != nil && s.Clock != nil {
		return s.Clock().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) log() *slog.Logger {
	if s != nil && s.Log != nil {
		return s.Log
	}
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func (s *Service) profile(language string) (Profile, bool) {
	profiles := s.Profiles
	if len(profiles) == 0 {
		profiles = defaultProfiles
	}
	p, ok := profiles[strings.ToLower(strings.TrimSpace(language))]
	return p, ok && p.PromptPack == "de"
}

func (s *Service) prepare() {
	s.prepOnce.Do(func() {
		s.Config = s.Config.ApplyDefaults()
		if s.Clock == nil {
			s.Clock = time.Now
		}
		if s.Log == nil {
			s.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
		}
		if s.Events == nil {
			s.Events = NewStatusHub(32)
		}
		if s.Registry == nil {
			s.Registry = NewActiveRegistry()
		}
		if s.WorkerID == "" {
			s.WorkerID = "insteadly-calls"
		}
		if s.Profiles == nil {
			s.Profiles = DefaultProfiles()
		}
	})
}

// GetRequestDetail returns the owner request plus its attempts and appointment.
func (s *Service) GetRequestDetail(ctx context.Context, userID domain.UserID, id domain.CallRequestID) (RequestDetail, error) {
	req, err := s.Store.GetCallRequest(ctx, userID, id)
	if err != nil {
		return RequestDetail{}, err
	}
	attempts, err := s.Store.ListAttemptsByRequest(ctx, userID, id)
	if err != nil {
		return RequestDetail{}, err
	}
	detail := RequestDetail{Request: req, Attempts: attempts}
	appointments, err := s.Store.ListAppointments(ctx, userID)
	if err != nil {
		return RequestDetail{}, err
	}
	for i := range appointments {
		if appointments[i].RequestID == id {
			a := appointments[i]
			s.enrichAppointment(&a, req)
			detail.Appointment = &a
			break
		}
	}
	return detail, nil
}

// ListRequestDetails returns owner requests newest first with attempts/appointments.
func (s *Service) ListRequestDetails(ctx context.Context, userID domain.UserID) ([]RequestDetail, error) {
	requests, err := s.Store.ListCallRequests(ctx, userID)
	if err != nil {
		return nil, err
	}
	appointments, err := s.Store.ListAppointments(ctx, userID)
	if err != nil {
		return nil, err
	}
	out := make([]RequestDetail, 0, len(requests))
	for _, req := range requests {
		attempts, err := s.Store.ListAttemptsByRequest(ctx, userID, req.ID)
		if err != nil {
			return nil, err
		}
		detail := RequestDetail{Request: req, Attempts: attempts}
		for i := range appointments {
			if appointments[i].RequestID == req.ID {
				a := appointments[i]
				s.enrichAppointment(&a, req)
				detail.Appointment = &a
				break
			}
		}
		out = append(out, detail)
	}
	return out, nil
}

func (s *Service) enrichAppointment(a *domain.Appointment, req domain.CallRequest) {
	if a.PracticeName != "" {
		return
	}
	for _, c := range req.Candidates {
		if a.CandidateID != nil && c.ID == *a.CandidateID {
			a.PracticeName = c.PracticeSnapshot.Name
			return
		}
		if c.PracticeID == a.PracticeID {
			a.PracticeName = c.PracticeSnapshot.Name
			return
		}
	}
}

// ListAppointments returns owner appointments newest first.
func (s *Service) ListAppointments(ctx context.Context, userID domain.UserID) ([]domain.Appointment, error) {
	items, err := s.Store.ListAppointments(ctx, userID)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].PracticeName == "" {
			req, err := s.Store.GetCallRequest(ctx, userID, items[i].RequestID)
			if err == nil {
				s.enrichAppointment(&items[i], req)
			}
		}
	}
	return items, nil
}

// GetAppointment returns one owner appointment.
func (s *Service) GetAppointment(ctx context.Context, userID domain.UserID, id domain.AppointmentID) (domain.Appointment, error) {
	a, err := s.Store.GetAppointment(ctx, userID, id)
	if err != nil {
		return domain.Appointment{}, err
	}
	if a.PracticeName == "" {
		if req, err := s.Store.GetCallRequest(ctx, userID, a.RequestID); err == nil {
			s.enrichAppointment(&a, req)
		}
	}
	return a, nil
}

// Cancel is the owner+verified-phone cancellation operation. It never accepts a user,
// attempt, reservation or abort source from the client.
func (s *Service) Cancel(ctx context.Context, userID domain.UserID, id domain.CallRequestID) (domain.CallRequest, CancelOutcome, error) {
	now := s.now()
	// Serialize through the store's atomic state transitions. If an operation loses a
	// race, re-read the authoritative state and apply the matching action; never return a
	// success status without a durable effect.
	for round := 0; round < 4; round++ {
		req, err := s.Store.GetCallRequest(ctx, userID, id)
		if err != nil {
			return domain.CallRequest{}, "", err
		}
		switch req.Status {
		case domain.RequestCompleted:
			return req, "", ErrAlreadyCompleted
		case domain.RequestCancelled:
			return req, CancelAlready, nil
		case domain.RequestCalling:
			var updated domain.CallRequest
			err := s.Credits.WithUserLock(ctx, userID, func() error {
				var cerr error
				updated, cerr = s.Store.MarkCancelRequested(ctx, userID, id, now)
				return cerr
			})
			if err == nil {
				s.cancelActiveAttempt(ctx, userID, id, domain.ErrAbortConsumer)
				s.publish(updated)
				return updated, CancelCalling, nil
			}
			if errors.Is(err, ports.ErrConflict) || errors.Is(err, ports.ErrNotEligible) {
				continue
			}
			return domain.CallRequest{}, "", err
		case domain.RequestConfirmed, domain.RequestNeedsCredits, domain.RequestScheduled:
			var (
				updated       domain.CallRequest
				reservationID *domain.CreditReservationID
			)
			err := s.Credits.WithUserLock(ctx, userID, func() error {
				var cerr error
				updated, reservationID, cerr = s.Store.CancelRequestPreDial(ctx, userID, id, "owner", now)
				return cerr
			})
			if err == nil {
				// Release any outstanding reservation for this request, including one that
				// won a concurrent Reserve before this cancel acquired the user lock.
				if rerr := s.Credits.ReleaseOutstandingForRequest(ctx, userID, id, "owner",
					"owner cancelled call request before dial"); rerr != nil {
					s.log().Warn("calls: pre-dial cancel reservation release deferred", "request_id", id)
				}
				_ = reservationID
				s.publish(updated)
				return updated, CancelPreDial, nil
			}
			if errors.Is(err, ports.ErrConflict) || errors.Is(err, ports.ErrNotEligible) {
				continue
			}
			return domain.CallRequest{}, "", err
		default:
			return domain.CallRequest{}, "", ports.ErrInvalidInput
		}
	}
	// The store kept changing for several atomic rounds. Return an error rather than
	// claiming a cancel that did not commit; a true terminal state is handled above.
	return domain.CallRequest{}, "", ports.ErrNotEligible
}

func (s *Service) cancelActiveAttempt(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, cause error) {
	attempts, err := s.Store.ListAttemptsByRequest(ctx, userID, requestID)
	if err != nil {
		return
	}
	for _, a := range attempts {
		if a.Status == domain.AttemptPreparing || a.Status == domain.AttemptScheduled ||
			a.Status == domain.AttemptDialing || a.Status == domain.AttemptRinging ||
			a.Status == domain.AttemptInCall {
			if s.Registry != nil {
				s.Registry.Cancel(a.ID, cause)
			}
			return
		}
	}
}

func (s *Service) publish(req domain.CallRequest) {
	if s.Events == nil {
		return
	}
	s.Events.Publish(RequestEvent{RequestID: req.ID, UserID: req.UserID, Status: req.Status, At: s.now()})
}

// ShouldConsumeCredit applies the exact Stage 4A credit predicate. The attempt must have
// durable connection evidence. Unknown/empty connected abort sources release (system
// failure); only trusted connected consumer/far_end/agent aborts consume, along with
// booked/callback and connected non-system failures.
func ShouldConsumeCredit(attempt domain.CallAttempt, outcome *domain.Outcome, runnerError bool) bool {
	if attempt.ConnectedAt == nil || runnerError || outcome == nil {
		return false
	}
	switch outcome.Kind {
	case domain.OutcomeBooked, domain.OutcomeCallbackNeeded:
		return true
	case domain.OutcomeFailed:
		switch outcome.FailReason {
		case "error", "timeout", "attempt_abandoned":
			return false
		default:
			return true
		}
	case domain.OutcomeAborted:
		switch outcome.AbortSource {
		case domain.AbortConsumer, domain.AbortFarEnd, domain.AbortAgent:
			return true
		default:
			return false
		}
	default:
		return false
	}
}

// appointmentFromAttempt validates a tool-confirmed booked outcome and builds the one
// Appointment. It never invents a doctor, time, confirmation code or practice.
func appointmentFromAttempt(req domain.CallRequest, attempt domain.CallAttempt, out *domain.Outcome) (*domain.Appointment, bool) {
	if out == nil || out.Kind != domain.OutcomeBooked || out.BookedSlot == nil || attempt.ConnectedAt == nil {
		return nil, false
	}
	slot := out.BookedSlot
	if slot.DateTime.IsZero() || slot.EndsAt == nil || slot.EndsAt.IsZero() || !slot.EndsAt.After(slot.DateTime) {
		return nil, false
	}
	if attempt.StartedAt == nil || !slot.DateTime.After(*attempt.StartedAt) {
		return nil, false
	}
	if strings.TrimSpace(slot.Practice) != "" &&
		!strings.EqualFold(strings.TrimSpace(slot.Practice), strings.TrimSpace(attempt.DialPractice.Name)) {
		return nil, false
	}
	tz := strings.TrimSpace(attempt.DialPractice.OpeningHours.Timezone)
	if tz == "" {
		tz = "UTC"
	}
	candidateID := attempt.CandidateID
	a := &domain.Appointment{
		ID: domain.NewAppointmentID(), UserID: req.UserID, RequestID: req.ID,
		CandidateID: &candidateID, PracticeID: attempt.PracticeID, DoctorID: nil,
		DoctorName: strings.TrimSpace(slot.Doctor), StartsAt: slot.DateTime.UTC(),
		EndsAt: slot.EndsAt.UTC(), Timezone: tz,
		ConfirmationReference: strings.TrimSpace(slot.ConfirmationCode),
		SourceCallID:          &attempt.ID, Status: "confirmed",
	}
	return a, true
}

// finalizeAttempt applies the exact credit rule and the request/candidate terminal or
// retry transaction. It is idempotent across crash/retry through deterministic keys.
func (s *Service) finalizeAttempt(ctx context.Context, attempt domain.CallAttempt) error {
	var plan *domain.AttemptFinalization
	err := s.Credits.WithCreditTx(ctx, attempt.UserID, func(tx ports.CreditTx) error {
		latest, err := s.Store.GetAttempt(ctx, attempt.ID)
		if err != nil {
			return err
		}
		switch latest.FinalizationState {
		case "finalized":
			return nil
		case "crediting":
			if latest.FinalizationPlan == nil {
				return fmt.Errorf("calls: attempt %s has no finalization plan", attempt.ID)
			}
			p := *latest.FinalizationPlan
			plan = &p
			return s.applyFinalizationCredit(ctx, tx, latest, p, p.RequestOutcome, latest.ConnectedAt != nil)
		}
		// The caller's snapshot may be stale after a concurrent worker/recovery pass. The
		// re-read above happens under the credit user lock; only a still-pending attempt may
		// enter the crediting transition.
		attempt = latest
		runnerError := latest.RunnerError
		req, err := s.Store.GetCallRequest(ctx, attempt.UserID, attempt.RequestID)
		if err != nil {
			return err
		}
		outcome := attempt.Outcome
		if outcome == nil {
			safe := domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "error", Detail: "the call did not return a usable outcome"}
			outcome = &safe
		}
		appointmentInvalid := false
		var appointment *domain.Appointment
		if outcome.Kind == domain.OutcomeBooked {
			var ok bool
			appointment, ok = appointmentFromAttempt(req, attempt, outcome)
			if !ok {
				appointmentInvalid = true
				outcome = &domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "appointment_invalid", Detail: "the confirmed booking could not be validated"}
			}
		}
		if outcome.Kind == domain.OutcomeCallbackNeeded && outcome.CallbackAt == nil {
			outcome = &domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "error", Detail: "the callback time was missing"}
		}
		if appointmentInvalid {
			runnerError = false
		}
		connected := attempt.ConnectedAt != nil
		consume := !appointmentInvalid && ShouldConsumeCredit(attempt, outcome, runnerError)
		candidates, err := s.Store.ListCandidates(ctx, attempt.UserID, attempt.RequestID)
		if err != nil {
			return err
		}
		// Decide whether the engine outcome is already terminal before considering a late
		// owner cancel. Only a retryable/non-terminal result may be converted to
		// completed/aborted/consumer; terminal booked/callback/aborted/failed/invalid
		// outcomes keep their own source and credit treatment.
		terminal := terminalOutcome(outcome)
		terminalByRetry := false
		var retryStatus, retryCandidateStatus string
		var retryNext time.Time
		if !terminal {
			_, used, err := s.Credits.RequestCreditUsageTx(tx, attempt.UserID, attempt.RequestID)
			if err != nil {
				return err
			}
			if consume {
				used++
			}
			var done bool
			retryStatus, retryNext, retryCandidateStatus, done, err = s.retryDecision(req, attempt, outcome, candidates, runnerError, consume, used)
			if err != nil {
				return err
			}
			if done {
				terminal = true
				terminalByRetry = true
			}
		}
		if req.CancelRequestedAt != nil && !terminal {
			outcome = &domain.Outcome{Kind: domain.OutcomeAborted, Detail: "the call was aborted", AbortSource: domain.AbortConsumer}
			appointment = nil
			runnerError = false
			consume = ShouldConsumeCredit(attempt, outcome, false)
			terminal = true
			terminalByRetry = false
		}
		if terminalByRetry {
			outcome = &domain.Outcome{Kind: domain.OutcomeFailed, FailReason: retryStatus, Detail: "no further call attempt is allowed"}
		}
		p := domain.AttemptFinalization{
			AttemptID: attempt.ID, RequestID: attempt.RequestID, UserID: attempt.UserID,
			CandidateID: attempt.CandidateID, Now: s.now(), ConsumeCredit: consume,
		}
		if terminal {
			candidateStatus := domain.CandidateExhausted
			switch outcome.Kind {
			case domain.OutcomeBooked:
				candidateStatus = domain.CandidateBooked
			case domain.OutcomeCallbackNeeded:
				candidateStatus = domain.CandidateCallback
			}
			if terminalByRetry && retryCandidateStatus != "" {
				candidateStatus = retryCandidateStatus
			}
			if appointment != nil {
				appointment.CandidateID = &attempt.CandidateID
			}
			p.CandidateStatus = candidateStatus
			p.RequestStatus = domain.RequestCompleted
			p.RequestOutcome = outcome
			p.Appointment = appointment
		} else {
			p.CandidateStatus = retryCandidateStatus
			p.RequestStatus = domain.RequestNeedsCredits
			p.NextAttemptAt = &retryNext
			p.BlockedReason = retryStatus
		}
		// Persist the decision and credit choice before touching the ledger. A crash from
		// here on leaves a durable crediting plan for recovery to finish.
		planCopy := p
		if _, err := s.Store.UpdateAttempt(ctx, attempt.ID, func(a *domain.CallAttempt) error {
			if a.FinalizationState != "pending" && a.FinalizationState != "" {
				return ports.ErrConflict
			}
			a.Outcome = outcome
			a.RunnerError = runnerError
			a.FinalizationPlan = &planCopy
			a.FinalizationState = "crediting"
			return nil
		}); err != nil {
			return err
		}
		plan = &p
		return s.applyFinalizationCredit(ctx, tx, attempt, p, outcome, connected)
	})
	if err != nil {
		return err
	}
	if plan == nil {
		return nil
	}
	// The credit transaction has committed. Only now may the request/attempt be
	// finalized. If this write fails, the crediting plan stays recoverable and the
	// idempotent credit keys prevent a second consume/release.
	updated, err := s.Store.FinalizeAttempt(ctx, *plan)
	if err != nil {
		return err
	}
	if s.Metrics != nil {
		if plan.RequestStatus == domain.RequestCompleted && plan.RequestOutcome != nil {
			s.Metrics.Inc("insteadly_call_requests_completed_total",
				map[string]string{"outcome": string(plan.RequestOutcome.Kind)})
		}
		if final, err := s.Store.GetAttempt(ctx, attempt.ID); err == nil {
			s.Metrics.Inc("insteadly_call_attempts_total", map[string]string{"status": string(final.Status)})
		}
	}
	s.publish(updated)
	return nil
}

func (s *Service) applyFinalizationCredit(ctx context.Context, tx ports.CreditTx, attempt domain.CallAttempt,
	plan domain.AttemptFinalization, outcome *domain.Outcome, connected bool) error {
	if attempt.CreditReservationID == nil {
		return nil
	}
	if plan.ConsumeCredit {
		_, err := s.Credits.ConsumeTx(ctx, tx, credits.ConsumeInput{
			UserID: attempt.UserID, ReservationID: *attempt.CreditReservationID, CallID: &attempt.ID,
			Actor: "calls", Reason: "connected call completed",
			IdempotencyKey: "call-consume:" + string(attempt.ID),
		})
		return err
	}
	if outcome == nil {
		outcome = attempt.Outcome
	}
	_, err := s.Credits.ReleaseTx(ctx, tx, credits.ReleaseInput{
		UserID: attempt.UserID, ReservationID: *attempt.CreditReservationID,
		Actor: "calls", Reason: safeReleaseReason(outcome, attempt.RunnerError, connected),
		IdempotencyKey: "call-release:" + string(attempt.ID),
	})
	return err
}

func safeReleaseReason(outcome *domain.Outcome, runnerError, connected bool) string {
	if !connected {
		return "call did not connect"
	}
	if runnerError {
		return "system failed attempt"
	}
	if outcome == nil {
		return "system failed attempt"
	}
	if outcome.Kind == domain.OutcomeAborted {
		switch outcome.AbortSource {
		case "", domain.AbortSystem, domain.AbortOperator, domain.AbortRunnerShutdown, domain.AbortKillSwitch:
			return "unattributed or system aborted call"
		}
	}
	if outcome.Kind == domain.OutcomeFailed && (outcome.FailReason == "error" || outcome.FailReason == "timeout" || outcome.FailReason == "attempt_abandoned") {
		return "system failed call"
	}
	return "attempt not chargeable"
}

func terminalOutcome(out *domain.Outcome) bool {
	switch out.Kind {
	case domain.OutcomeBooked, domain.OutcomeCallbackNeeded, domain.OutcomeAborted:
		return true
	case domain.OutcomeFailed:
		return out.FailReason == "appointment_invalid" || out.FailReason == "attempt_abandoned"
	}
	return false
}

// retryDecision returns (blockedReason, nextAt, candidateStatus, terminal, error).
// terminal=true means the caller must complete the request with a safe synthesized
// failure reason. terminal=false means a new attempt is needed after nextAt.
func (s *Service) retryDecision(req domain.CallRequest, attempt domain.CallAttempt,
	outcome *domain.Outcome, candidates []domain.CallRequestCandidate, runnerError, consumed bool, consumedCredits int) (string, time.Time, string, bool, error) {
	now := s.now()
	maxCand := s.Config.MaxAttemptsPerCandidate
	maxReq := s.Config.MaxAttemptsPerRequest
	if maxCand <= 0 {
		maxCand = 3
	}
	if maxReq <= 0 {
		maxReq = 6
	}
	if req.Attempts >= maxReq {
		return "attempts_exhausted", now, domain.CandidateExhausted, true, nil
	}
	connected := attempt.ConnectedAt != nil
	systemFailure := runnerError || (outcome.Kind == domain.OutcomeFailed &&
		(outcome.FailReason == "error" || outcome.FailReason == "timeout" || outcome.FailReason == "attempt_abandoned"))
	retrySame := !connected || systemFailure
	// Connected non-system failures are never retried on the same candidate.
	if connected && !systemFailure && !consumed {
		// Unattributed connected abort or system-classified abort: terminal request.
		return "system_failed", now, domain.CandidateExhausted, true, nil
	}
	if connected && !systemFailure && consumed {
		// Connected conversational failure: advance for any-suitable, terminal for specific.
		if req.Target.Mode != domain.TargetAnySuitable {
			reason := outcome.FailReason
			if reason == "" {
				reason = "other"
			}
			return reason, now, domain.CandidateExhausted, true, nil
		}
	}
	if retrySame {
		// Candidate attempt count is incremented when the engine dials; read it from the
		// candidate snapshot rather than guessing from the request total.
		candidateAttempts := 0
		for _, c := range candidates {
			if c.ID == attempt.CandidateID {
				candidateAttempts = c.AttemptCount
				break
			}
		}
		if candidateAttempts < maxCand {
			next := s.nextAttempt(outcome, req.Attempts, now)
			return "retry_backoff", next, domain.CandidateActive, false, nil
		}
	}
	// This candidate is exhausted; advance only for any-suitable with budget remaining.
	candidateStatus := domain.CandidateExhausted
	if req.Target.Mode == domain.TargetAnySuitable && !consumed {
		// A connected system failure or pre-connect failure did not consume; advance.
	} else if req.Target.Mode == domain.TargetAnySuitable && consumed {
		// Consumed connected failure: advance if budget allows.
		if req.Target.MaxCreditSpend > 0 && consumedCredits >= req.Target.MaxCreditSpend {
			return "spend_limit", now, candidateStatus, true, nil
		}
	} else {
		return "attempts_exhausted", now, candidateStatus, true, nil
	}
	hasNext := false
	for _, c := range candidates {
		if c.ID == attempt.CandidateID {
			continue
		}
		if positionOf(candidates, c.ID) > positionOf(candidates, attempt.CandidateID) &&
			c.Status != domain.CandidateExhausted && c.Status != domain.CandidateBooked && c.Status != domain.CandidateCallback {
			hasNext = true
			break
		}
	}
	if !hasNext {
		return "candidates_exhausted", now, candidateStatus, true, nil
	}
	next := s.nextAttempt(outcome, req.Attempts, now)
	return "retry_backoff", next, candidateStatus, false, nil
}

func positionOf(candidates []domain.CallRequestCandidate, id string) int {
	for _, c := range candidates {
		if c.ID == id {
			return c.Position
		}
	}
	return 1 << 30
}

func (s *Service) nextAttempt(outcome *domain.Outcome, attempts int, now time.Time) time.Time {
	base := s.Config.ErrorBackoff
	if base <= 0 {
		base = 5 * time.Minute
	}
	switch outcome.Kind {
	case domain.OutcomeFailed:
		switch outcome.FailReason {
		case "busy":
			base = s.Config.BusyBackoff
		case "no_answer", "ivr_dead_end":
			base = s.Config.NoAnswerBackoff
		}
	}
	if attempts < 1 {
		attempts = 1
	}
	return now.Add(base * time.Duration(attempts))
}

// CancelForDeletion cancels every non-terminal call request for a user through the
// existing owner-cancel/mark-cancel-requested semantics. It never places a call and
// does not add new engine rules.
func (s *Service) CancelForDeletion(ctx context.Context, userID domain.UserID) (int, error) {
	if s == nil || s.Store == nil {
		return 0, nil
	}
	requests, err := s.Store.ListCallRequests(ctx, userID)
	if err != nil {
		return 0, err
	}
	cancelled := 0
	for _, req := range requests {
		if req.Status == domain.RequestCompleted || req.Status == domain.RequestCancelled {
			continue
		}
		_, outcome, err := s.Cancel(ctx, userID, req.ID)
		if err != nil {
			if errors.Is(err, ErrAlreadyCompleted) || errors.Is(err, ports.ErrNotEligible) ||
				errors.Is(err, ports.ErrNotFound) {
				continue
			}
			return cancelled, err
		}
		if outcome != CancelAlready {
			cancelled++
		}
	}
	return cancelled, nil
}

// ActiveAttempts counts attempts for a user that are still preparing/scheduled/dialing/
// ringing/in_call. The account-deletion worker waits until this reaches zero.
func (s *Service) ActiveAttempts(ctx context.Context, userID domain.UserID) (int, error) {
	if s == nil || s.Store == nil {
		return 0, nil
	}
	attempts, err := s.Store.ListActiveAttempts(ctx)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, a := range attempts {
		if a.UserID != userID {
			continue
		}
		switch a.Status {
		case domain.AttemptPreparing, domain.AttemptScheduled, domain.AttemptDialing,
			domain.AttemptRinging, domain.AttemptInCall:
			count++
		}
	}
	return count, nil
}
