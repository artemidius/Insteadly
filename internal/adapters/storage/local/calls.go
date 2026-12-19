package local

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type localCallStore struct{ s *Store }

type localAttemptStore struct{ s *Store }

var _ ports.CallStore = (*localCallStore)(nil)
var _ ports.CallAttemptStore = (*localAttemptStore)(nil)
var _ ports.CallAttemptBackend = (*localCallStore)(nil)

// CallStore returns the Stage 4A orchestration store view.
func (s *Store) CallStore() ports.CallStore { return &localCallStore{s: s} }

// CallAttemptStore returns the engine OrderStore projection over call_attempts.
func (s *Store) CallAttemptStore() ports.CallAttemptStore { return &localAttemptStore{s: s} }

func (s *Store) loadCallsLocked() (callCardState, error) {
	state, err := s.readCallCardLocked()
	if err != nil {
		return callCardState{}, err
	}
	return state, nil
}

func requestTransitionAllowed(from, to string) bool {
	switch from {
	case domain.RequestConfirmed:
		return to == domain.RequestScheduled || to == domain.RequestNeedsCredits ||
			to == domain.RequestCompleted || to == domain.RequestCancelled
	case domain.RequestNeedsCredits:
		return to == domain.RequestScheduled || to == domain.RequestCompleted ||
			to == domain.RequestCancelled
	case domain.RequestScheduled:
		return to == domain.RequestCalling || to == domain.RequestNeedsCredits ||
			to == domain.RequestCompleted || to == domain.RequestCancelled
	case domain.RequestCalling:
		return to == domain.RequestNeedsCredits || to == domain.RequestCompleted
	default:
		return false
	}
}

func attemptTransitionAllowed(from, to domain.CallAttemptStatus) bool {
	if from == to {
		return true
	}
	switch from {
	case domain.AttemptPreparing:
		return to == domain.AttemptScheduled || to == domain.AttemptCancelled
	case domain.AttemptScheduled:
		return to == domain.AttemptDialing || to == domain.AttemptCancelled || to == domain.AttemptFinished
	case domain.AttemptDialing:
		return to == domain.AttemptRinging || to == domain.AttemptFinished || to == domain.AttemptCancelled
	case domain.AttemptRinging:
		return to == domain.AttemptInCall || to == domain.AttemptFinished
	case domain.AttemptInCall:
		return to == domain.AttemptFinished
	default:
		return false
	}
}

func (c *localCallStore) GetAttempt(ctx context.Context, id domain.CallID) (domain.CallAttempt, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallAttempt{}, err
	}
	c.s.callcardMu.RLock()
	defer c.s.callcardMu.RUnlock()
	state, err := c.s.readCallCardLocked()
	if err != nil {
		return domain.CallAttempt{}, err
	}
	a, ok := state.Attempts[string(id)]
	if !ok {
		return domain.CallAttempt{}, fmt.Errorf("local calls: attempt %s: %w", id, ports.ErrNotFound)
	}
	return cloneAttempt(a), nil
}

func cloneAttempt(a domain.CallAttempt) domain.CallAttempt {
	a.Captured = cloneStringMap(a.Captured)
	return a
}

func cloneStringMap(in map[string]string) map[string]string {
	if in == nil {
		return nil
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (c *localCallStore) UpdateAttempt(ctx context.Context, id domain.CallID, fn func(*domain.CallAttempt) error) (domain.CallAttempt, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallAttempt{}, err
	}
	c.s.callcardMu.Lock()
	defer c.s.callcardMu.Unlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return domain.CallAttempt{}, err
	}
	a, ok := state.Attempts[string(id)]
	if !ok {
		return domain.CallAttempt{}, fmt.Errorf("local calls: attempt %s: %w", id, ports.ErrNotFound)
	}
	before := a
	if err := fn(&a); err != nil {
		return domain.CallAttempt{}, err
	}
	if a.ID != id {
		return domain.CallAttempt{}, fmt.Errorf("local calls: attempt id changed")
	}
	if !attemptTransitionAllowed(before.Status, a.Status) {
		return domain.CallAttempt{}, fmt.Errorf("local calls: attempt %s: %w: %s -> %s", id, domain.ErrInvalidTransition, before.Status, a.Status)
	}
	if a.Status != before.Status && a.Status != domain.AttemptCancelled {
		for oid, other := range state.Attempts {
			if oid == string(id) || other.RequestID != a.RequestID {
				continue
			}
			if attemptActive(other.Status) {
				return domain.CallAttempt{}, fmt.Errorf("local calls: active attempt exists for request: %w", ports.ErrConflict)
			}
		}
	}
	// One durable reservation per attempt and per request.
	if a.CreditReservationID != nil {
		for oid, other := range state.Attempts {
			if oid != string(id) && other.CreditReservationID != nil && *other.CreditReservationID == *a.CreditReservationID {
				return domain.CallAttempt{}, fmt.Errorf("local calls: reservation already linked: %w", ports.ErrConflict)
			}
		}
	}
	if before.Status == domain.AttemptScheduled && a.Status == domain.AttemptDialing && a.StartedAt == nil {
		now := c.s.now()
		a.StartedAt = &now
		if req, ok := state.Requests[string(a.RequestID)]; ok {
			req.Request.Attempts++
			req.Request.UpdatedAt = now
			state.Requests[string(a.RequestID)] = req
			for i := range req.Request.Candidates {
				if req.Request.Candidates[i].ID == a.CandidateID {
					req.Request.Candidates[i].AttemptCount++
				}
			}
			state.Requests[string(a.RequestID)] = req
		}
	}
	if a.Status == domain.AttemptInCall && a.ConnectedAt == nil {
		now := c.s.now()
		a.ConnectedAt = &now
	}
	if a.Status == domain.AttemptFinished && a.FinishedAt == nil {
		now := c.s.now()
		a.FinishedAt = &now
	}
	a.UpdatedAt = c.s.now()
	state.Attempts[string(id)] = a
	if err := c.s.writeCallCardLocked(state); err != nil {
		return domain.CallAttempt{}, err
	}
	return cloneAttempt(a), nil
}

func attemptActive(status domain.CallAttemptStatus) bool {
	switch status {
	case domain.AttemptPreparing, domain.AttemptScheduled, domain.AttemptDialing, domain.AttemptRinging, domain.AttemptInCall:
		return true
	default:
		return false
	}
}

func (c *localCallStore) ListDueRequests(ctx context.Context, now time.Time, limit int) ([]domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 50
	}
	c.s.callcardMu.RLock()
	defer c.s.callcardMu.RUnlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return nil, err
	}
	var out []domain.CallRequest
	for _, record := range state.Requests {
		req := record.Request
		req.UserID = domain.UserID(record.UserID)
		switch req.Status {
		case domain.RequestConfirmed:
			// confirmed requests are immediately eligible unless explicitly deferred.
			if req.NextAttemptAt != nil && req.NextAttemptAt.After(now) {
				continue
			}
		case domain.RequestNeedsCredits, domain.RequestScheduled:
			if req.NextAttemptAt != nil && req.NextAttemptAt.After(now) {
				continue
			}
		default:
			continue
		}
		if req.LeaseUntil != nil && req.LeaseUntil.After(now) {
			continue
		}
		out = append(out, req)
	}
	sort.Slice(out, func(i, j int) bool {
		ai, aj := out[i].NextAttemptAt, out[j].NextAttemptAt
		switch {
		case ai == nil && aj == nil:
			if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
				return out[i].CreatedAt.Before(out[j].CreatedAt)
			}
			return out[i].ID < out[j].ID
		case ai == nil:
			return true
		case aj == nil:
			return false
		case !ai.Equal(*aj):
			return ai.Before(*aj)
		default:
			return out[i].ID < out[j].ID
		}
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func requestDueForClaim(req domain.CallRequest, now time.Time) bool {
	if req.LeaseUntil != nil && req.LeaseUntil.After(now) {
		return false
	}
	switch req.Status {
	case domain.RequestConfirmed, domain.RequestNeedsCredits, domain.RequestScheduled:
		return req.NextAttemptAt == nil || !req.NextAttemptAt.After(now)
	default:
		return false
	}
}

func (c *localCallStore) ClaimRequest(ctx context.Context, id domain.CallRequestID, owner string, until time.Time) (domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, err
	}
	if strings.TrimSpace(owner) == "" {
		return domain.CallRequest{}, ports.ErrInvalidInput
	}
	c.s.callcardMu.Lock()
	defer c.s.callcardMu.Unlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return domain.CallRequest{}, err
	}
	record, ok := state.Requests[string(id)]
	if !ok {
		return domain.CallRequest{}, fmt.Errorf("local calls: request %s: %w", id, ports.ErrNotFound)
	}
	now := c.s.now()
	if !requestDueForClaim(record.Request, now) {
		return domain.CallRequest{}, ports.ErrNotEligible
	}
	record.Request.LeaseOwner = owner
	record.Request.LeaseUntil = &until
	record.Request.UpdatedAt = now
	state.Requests[string(id)] = record
	if err := c.s.writeCallCardLocked(state); err != nil {
		return domain.CallRequest{}, err
	}
	req := record.Request
	req.UserID = domain.UserID(record.UserID)
	return req, nil
}

func (c *localCallStore) ReleaseRequestLease(ctx context.Context, id domain.CallRequestID, owner string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.s.callcardMu.Lock()
	defer c.s.callcardMu.Unlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return err
	}
	record, ok := state.Requests[string(id)]
	if !ok {
		return nil
	}
	if record.Request.LeaseOwner != owner {
		return nil
	}
	record.Request.LeaseOwner = ""
	record.Request.LeaseUntil = nil
	record.Request.UpdatedAt = c.s.now()
	state.Requests[string(id)] = record
	return c.s.writeCallCardLocked(state)
}

func (c *localCallStore) RenewRequestLease(ctx context.Context, id domain.CallRequestID, owner string, until time.Time) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	c.s.callcardMu.Lock()
	defer c.s.callcardMu.Unlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return err
	}
	record, ok := state.Requests[string(id)]
	if !ok {
		return fmt.Errorf("local calls: request %s: %w", id, ports.ErrNotFound)
	}
	if record.Request.LeaseOwner != owner {
		return ports.ErrNotEligible
	}
	record.Request.LeaseUntil = &until
	record.Request.UpdatedAt = c.s.now()
	state.Requests[string(id)] = record
	return c.s.writeCallCardLocked(state)
}

func (c *localCallStore) CreateAttempt(ctx context.Context, a domain.CallAttempt) (domain.CallAttempt, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallAttempt{}, err
	}
	if a.ID == "" || a.RequestID == "" || a.UserID == "" || a.CandidateID == "" || a.AttemptNumber < 1 {
		return domain.CallAttempt{}, ports.ErrInvalidInput
	}
	c.s.callcardMu.Lock()
	defer c.s.callcardMu.Unlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return domain.CallAttempt{}, err
	}
	record, ok := state.Requests[string(a.RequestID)]
	if !ok || record.UserID != string(a.UserID) {
		return domain.CallAttempt{}, fmt.Errorf("local calls: request %s: %w", a.RequestID, ports.ErrNotFound)
	}
	if _, exists := state.Attempts[string(a.ID)]; exists {
		return domain.CallAttempt{}, fmt.Errorf("local calls: attempt %s: %w", a.ID, ports.ErrConflict)
	}
	for _, other := range state.Attempts {
		if other.RequestID != a.RequestID {
			continue
		}
		if other.AttemptNumber == a.AttemptNumber {
			return domain.CallAttempt{}, fmt.Errorf("local calls: attempt number exists: %w", ports.ErrConflict)
		}
		if attemptActive(other.Status) {
			return domain.CallAttempt{}, fmt.Errorf("local calls: active attempt exists: %w", ports.ErrConflict)
		}
	}
	foundCandidate := false
	for _, candidate := range record.Request.Candidates {
		if candidate.ID == a.CandidateID {
			foundCandidate = true
			break
		}
	}
	if !foundCandidate {
		return domain.CallAttempt{}, ports.ErrInvalidInput
	}
	if a.Status == "" {
		a.Status = domain.AttemptPreparing
	}
	if a.Status != domain.AttemptPreparing {
		return domain.CallAttempt{}, ports.ErrInvalidInput
	}
	a.FinalizationState = "pending"
	a.CreatedAt = c.s.now()
	a.UpdatedAt = a.CreatedAt
	state.Attempts[string(a.ID)] = a
	if err := c.s.writeCallCardLocked(state); err != nil {
		return domain.CallAttempt{}, err
	}
	return cloneAttempt(a), nil
}

func (c *localCallStore) ListCandidates(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID) ([]domain.CallRequestCandidate, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.s.callcardMu.RLock()
	defer c.s.callcardMu.RUnlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return nil, err
	}
	record, ok := state.Requests[string(requestID)]
	if !ok || record.UserID != string(userID) {
		return nil, fmt.Errorf("local calls: request %s: %w", requestID, ports.ErrNotFound)
	}
	out := append([]domain.CallRequestCandidate(nil), record.Request.Candidates...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Position != out[j].Position {
			return out[i].Position < out[j].Position
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (c *localCallStore) SaveCandidates(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, practices []domain.Practice) ([]domain.CallRequestCandidate, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.s.callcardMu.Lock()
	defer c.s.callcardMu.Unlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return nil, err
	}
	record, ok := state.Requests[string(requestID)]
	if !ok || record.UserID != string(userID) {
		return nil, fmt.Errorf("local calls: request %s: %w", requestID, ports.ErrNotFound)
	}
	if len(record.Request.Candidates) > 0 {
		return append([]domain.CallRequestCandidate(nil), record.Request.Candidates...), nil
	}
	now := c.s.now()
	out := make([]domain.CallRequestCandidate, 0, len(practices))
	for i, p := range practices {
		c := domain.CallRequestCandidate{
			ID: domain.NewCallRequestCandidateID(), RequestID: requestID,
			PracticeID: p.ID, PracticeSnapshot: p, Status: domain.CandidateSelected,
			Position: i + 1, CreatedAt: now,
		}
		out = append(out, c)
	}
	record.Request.Candidates = out
	record.Request.UpdatedAt = now
	state.Requests[string(requestID)] = record
	if err := c.s.writeCallCardLocked(state); err != nil {
		return nil, err
	}
	return append([]domain.CallRequestCandidate(nil), out...), nil
}

func (c *localCallStore) UpdateCandidateStatus(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, candidateID, status string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if status != domain.CandidateSelected && status != domain.CandidateActive && status != domain.CandidateExhausted &&
		status != domain.CandidateBooked && status != domain.CandidateCallback && status != domain.CandidateSkipped {
		return ports.ErrInvalidInput
	}
	c.s.callcardMu.Lock()
	defer c.s.callcardMu.Unlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return err
	}
	record, ok := state.Requests[string(requestID)]
	if !ok || record.UserID != string(userID) {
		return fmt.Errorf("local calls: request %s: %w", requestID, ports.ErrNotFound)
	}
	found := false
	for i := range record.Request.Candidates {
		if record.Request.Candidates[i].ID == candidateID {
			record.Request.Candidates[i].Status = status
			found = true
			break
		}
	}
	if !found {
		return ports.ErrNotFound
	}
	record.Request.UpdatedAt = c.s.now()
	state.Requests[string(requestID)] = record
	return c.s.writeCallCardLocked(state)
}

func (c *localCallStore) ScheduleAttempt(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, attemptID domain.CallID, reservationID domain.CreditReservationID, scheduledFor, now time.Time) (domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, err
	}
	c.s.callcardMu.Lock()
	defer c.s.callcardMu.Unlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return domain.CallRequest{}, err
	}
	record, ok := state.Requests[string(requestID)]
	if !ok || record.UserID != string(userID) {
		return domain.CallRequest{}, fmt.Errorf("local calls: request %s: %w", requestID, ports.ErrNotFound)
	}
	if record.Request.Status != domain.RequestConfirmed && record.Request.Status != domain.RequestNeedsCredits {
		return domain.CallRequest{}, fmt.Errorf("local calls: request status %q: %w", record.Request.Status, ports.ErrInvalidInput)
	}
	if record.Request.CancelRequestedAt != nil {
		return domain.CallRequest{}, ports.ErrNotEligible
	}
	attempt, ok := state.Attempts[string(attemptID)]
	if !ok || attempt.RequestID != requestID || attempt.UserID != userID {
		return domain.CallRequest{}, fmt.Errorf("local calls: attempt %s: %w", attemptID, ports.ErrNotFound)
	}
	if attempt.Status != domain.AttemptPreparing {
		return domain.CallRequest{}, ports.ErrNotEligible
	}
	if reservationID == "" {
		return domain.CallRequest{}, ports.ErrInvalidInput
	}
	for oid, other := range state.Attempts {
		if oid != string(attemptID) && other.CreditReservationID != nil && *other.CreditReservationID == reservationID {
			return domain.CallRequest{}, ports.ErrConflict
		}
	}
	attempt.Status = domain.AttemptScheduled
	attempt.CreditReservationID = &reservationID
	attempt.ScheduledFor = scheduledFor
	attempt.UpdatedAt = now
	state.Attempts[string(attemptID)] = attempt
	record.Request.Status = domain.RequestScheduled
	record.Request.NextAttemptAt = &scheduledFor
	record.Request.BlockedReason = ""
	record.Request.UpdatedAt = now
	state.Requests[string(requestID)] = record
	if err := c.s.writeCallCardLocked(state); err != nil {
		return domain.CallRequest{}, err
	}
	req := record.Request
	req.UserID = userID
	return req, nil
}

func (c *localCallStore) MarkCalling(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID, now time.Time) (domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, err
	}
	c.s.callcardMu.Lock()
	defer c.s.callcardMu.Unlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return domain.CallRequest{}, err
	}
	record, ok := state.Requests[string(requestID)]
	if !ok || record.UserID != string(userID) {
		return domain.CallRequest{}, fmt.Errorf("local calls: request %s: %w", requestID, ports.ErrNotFound)
	}
	if record.Request.Status != domain.RequestScheduled || record.Request.CancelRequestedAt != nil {
		return domain.CallRequest{}, ports.ErrNotEligible
	}
	// A scheduled attempt with a committed reservation is the only thing allowed to call.
	var active *domain.CallAttempt
	for k, a := range state.Attempts {
		if a.RequestID == requestID && a.Status == domain.AttemptScheduled {
			copy := a
			active = &copy
			state.Attempts[k] = a
			break
		}
	}
	if active == nil || active.CreditReservationID == nil {
		return domain.CallRequest{}, ports.ErrNotEligible
	}
	record.Request.Status = domain.RequestCalling
	record.Request.UpdatedAt = now
	state.Requests[string(requestID)] = record
	if err := c.s.writeCallCardLocked(state); err != nil {
		return domain.CallRequest{}, err
	}
	req := record.Request
	req.UserID = userID
	return req, nil
}

func (c *localCallStore) DeferRequest(ctx context.Context, userID domain.UserID, id domain.CallRequestID, next time.Time, blockedReason string, now time.Time) (domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, err
	}
	c.s.callcardMu.Lock()
	defer c.s.callcardMu.Unlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return domain.CallRequest{}, err
	}
	record, ok := state.Requests[string(id)]
	if !ok || record.UserID != string(userID) {
		return domain.CallRequest{}, fmt.Errorf("local calls: request %s: %w", id, ports.ErrNotFound)
	}
	switch record.Request.Status {
	case domain.RequestConfirmed, domain.RequestNeedsCredits, domain.RequestScheduled:
	default:
		return domain.CallRequest{}, ports.ErrNotEligible
	}
	record.Request.NextAttemptAt = &next
	record.Request.BlockedReason = blockedReason
	record.Request.UpdatedAt = now
	state.Requests[string(id)] = record
	if err := c.s.writeCallCardLocked(state); err != nil {
		return domain.CallRequest{}, err
	}
	req := record.Request
	req.UserID = userID
	return req, nil
}

func (c *localCallStore) CompleteRequest(ctx context.Context, userID domain.UserID, id domain.CallRequestID, outcome domain.Outcome, now time.Time) (domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, err
	}
	c.s.callcardMu.Lock()
	defer c.s.callcardMu.Unlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return domain.CallRequest{}, err
	}
	record, ok := state.Requests[string(id)]
	if !ok || record.UserID != string(userID) {
		return domain.CallRequest{}, fmt.Errorf("local calls: request %s: %w", id, ports.ErrNotFound)
	}
	if !requestTransitionAllowed(record.Request.Status, domain.RequestCompleted) {
		return domain.CallRequest{}, ports.ErrNotEligible
	}
	record.Request.Status = domain.RequestCompleted
	record.Request.Outcome = &outcome
	record.Request.CompletedAt = &now
	record.Request.NextAttemptAt = nil
	record.Request.BlockedReason = ""
	record.Request.CancelRequestedAt = nil
	record.Request.UpdatedAt = now
	state.Requests[string(id)] = record
	if err := c.s.writeCallCardLocked(state); err != nil {
		return domain.CallRequest{}, err
	}
	req := record.Request
	req.UserID = userID
	return req, nil
}

func (c *localCallStore) FinalizeAttempt(ctx context.Context, in domain.AttemptFinalization) (domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, err
	}
	if in.AttemptID == "" || in.RequestID == "" || in.UserID == "" {
		return domain.CallRequest{}, ports.ErrInvalidInput
	}
	if in.Now.IsZero() {
		in.Now = c.s.now()
	}
	c.s.callcardMu.Lock()
	defer c.s.callcardMu.Unlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return domain.CallRequest{}, err
	}
	record, ok := state.Requests[string(in.RequestID)]
	if !ok || record.UserID != string(in.UserID) {
		return domain.CallRequest{}, fmt.Errorf("local calls: request %s: %w", in.RequestID, ports.ErrNotFound)
	}
	attempt, ok := state.Attempts[string(in.AttemptID)]
	if !ok || attempt.RequestID != in.RequestID || attempt.UserID != in.UserID {
		return domain.CallRequest{}, fmt.Errorf("local calls: attempt %s: %w", in.AttemptID, ports.ErrNotFound)
	}
	if attempt.FinalizationState == "finalized" {
		req := record.Request
		req.UserID = in.UserID
		return req, nil
	}
	if in.CandidateID != "" && in.CandidateID != attempt.CandidateID {
		return domain.CallRequest{}, ports.ErrInvalidInput
	}
	if record.Request.CancelRequestedAt != nil {
		terminalBooked := in.RequestStatus == domain.RequestCompleted && in.RequestOutcome != nil &&
			(in.RequestOutcome.Kind == domain.OutcomeBooked || in.RequestOutcome.Kind == domain.OutcomeCallbackNeeded)
		if !terminalBooked && (in.RequestStatus == domain.RequestNeedsCredits ||
			in.RequestStatus == domain.RequestCompleted ||
			(in.RequestStatus == "" && record.Request.Status == domain.RequestCalling)) {
			// A durable owner cancel wins over a retry or a non-booked completion. The
			// caller's credit step must already have applied the connected-call rule; the
			// store's fence ensures the request can never be requeued after cancel committed.
			in.RequestStatus = domain.RequestCompleted
			in.RequestOutcome = &domain.Outcome{Kind: domain.OutcomeAborted, Detail: "the call was aborted", AbortSource: domain.AbortConsumer}
			in.Appointment = nil
			in.NextAttemptAt = nil
			in.BlockedReason = ""
			in.CandidateStatus = domain.CandidateExhausted
		}
	}
	if in.RequestStatus != "" && !requestTransitionAllowed(record.Request.Status, in.RequestStatus) {
		return domain.CallRequest{}, fmt.Errorf("local calls: request transition %s -> %s: %w", record.Request.Status, in.RequestStatus, domain.ErrInvalidTransition)
	}
	if in.Appointment != nil {
		if record.Request.Status != domain.RequestCalling && record.Request.Status != domain.RequestScheduled {
			return domain.CallRequest{}, ports.ErrNotEligible
		}
		if in.Appointment.RequestID != in.RequestID || in.Appointment.UserID != in.UserID {
			return domain.CallRequest{}, ports.ErrInvalidInput
		}
		for _, existing := range state.Appointments {
			if existing.RequestID == in.RequestID && existing.Status == "confirmed" {
				return domain.CallRequest{}, fmt.Errorf("local calls: appointment exists: %w", ports.ErrConflict)
			}
			if existing.SourceCallID != nil && *existing.SourceCallID == in.AttemptID {
				return domain.CallRequest{}, fmt.Errorf("local calls: appointment source call exists: %w", ports.ErrConflict)
			}
		}
		if in.Appointment.ID == "" {
			in.Appointment.ID = domain.NewAppointmentID()
		}
		in.Appointment.CreatedAt = in.Now
		in.Appointment.UpdatedAt = in.Now
		if in.Appointment.Status == "" {
			in.Appointment.Status = "confirmed"
		}
		state.Appointments[string(in.Appointment.ID)] = *in.Appointment
	}
	if in.CandidateStatus != "" {
		for i := range record.Request.Candidates {
			if record.Request.Candidates[i].ID == attempt.CandidateID {
				record.Request.Candidates[i].Status = in.CandidateStatus
				break
			}
		}
	}
	switch in.RequestStatus {
	case domain.RequestNeedsCredits:
		record.Request.Status = domain.RequestNeedsCredits
		record.Request.Outcome = nil
		record.Request.NextAttemptAt = in.NextAttemptAt
		record.Request.BlockedReason = in.BlockedReason
		record.Request.CompletedAt = nil
	case domain.RequestCompleted:
		if in.RequestOutcome == nil {
			return domain.CallRequest{}, ports.ErrInvalidInput
		}
		record.Request.Status = domain.RequestCompleted
		record.Request.Outcome = in.RequestOutcome
		record.Request.CompletedAt = &in.Now
		record.Request.NextAttemptAt = nil
		record.Request.BlockedReason = ""
		record.Request.CancelRequestedAt = nil
	}
	if in.PostAttempts > record.Request.Attempts {
		record.Request.Attempts = in.PostAttempts
	}
	record.Request.UpdatedAt = in.Now
	// A pre-dial attempt is cancelled; a finished engine attempt stays finished.
	switch attempt.Status {
	case domain.AttemptPreparing, domain.AttemptScheduled:
		attempt.Status = domain.AttemptCancelled
	case domain.AttemptDialing, domain.AttemptRinging, domain.AttemptInCall:
		attempt.Status = domain.AttemptFinished
		attempt.FinishedAt = &in.Now
	}
	attempt.FinalizationState = "finalized"
	attempt.UpdatedAt = in.Now
	state.Attempts[string(in.AttemptID)] = attempt
	state.Requests[string(in.RequestID)] = record
	if err := c.s.writeCallCardLocked(state); err != nil {
		return domain.CallRequest{}, err
	}
	req := record.Request
	req.UserID = in.UserID
	return req, nil
}

func (c *localCallStore) CancelRequestPreDial(ctx context.Context, userID domain.UserID, id domain.CallRequestID, actor string, now time.Time) (domain.CallRequest, *domain.CreditReservationID, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, nil, err
	}
	c.s.callcardMu.Lock()
	defer c.s.callcardMu.Unlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return domain.CallRequest{}, nil, err
	}
	record, ok := state.Requests[string(id)]
	if !ok || record.UserID != string(userID) {
		return domain.CallRequest{}, nil, fmt.Errorf("local calls: request %s: %w", id, ports.ErrNotFound)
	}
	if record.Request.Status == domain.RequestCancelled {
		req := record.Request
		req.UserID = userID
		return req, nil, nil
	}
	if record.Request.Status == domain.RequestCompleted {
		return domain.CallRequest{}, nil, ports.ErrConflict
	}
	if record.Request.Status == domain.RequestCalling {
		return domain.CallRequest{}, nil, ports.ErrNotEligible
	}
	var reservationID *domain.CreditReservationID
	for k, attempt := range state.Attempts {
		if attempt.RequestID != id || !attemptActive(attempt.Status) {
			continue
		}
		if attempt.Status != domain.AttemptPreparing && attempt.Status != domain.AttemptScheduled {
			return domain.CallRequest{}, nil, ports.ErrNotEligible
		}
		if attempt.CreditReservationID != nil {
			v := *attempt.CreditReservationID
			reservationID = &v
		}
		attempt.Status = domain.AttemptCancelled
		attempt.UpdatedAt = now
		state.Attempts[k] = attempt
	}
	record.Request.Status = domain.RequestCancelled
	record.Request.CancelledAt = &now
	record.Request.CancelledBy = "owner"
	record.Request.NextAttemptAt = nil
	record.Request.BlockedReason = ""
	record.Request.LeaseOwner = ""
	record.Request.LeaseUntil = nil
	record.Request.UpdatedAt = now
	state.Requests[string(id)] = record
	if err := c.s.writeCallCardLocked(state); err != nil {
		return domain.CallRequest{}, nil, err
	}
	req := record.Request
	req.UserID = userID
	return req, reservationID, nil
}

func (c *localCallStore) MarkCancelRequested(ctx context.Context, userID domain.UserID, id domain.CallRequestID, now time.Time) (domain.CallRequest, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallRequest{}, err
	}
	c.s.callcardMu.Lock()
	defer c.s.callcardMu.Unlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return domain.CallRequest{}, err
	}
	record, ok := state.Requests[string(id)]
	if !ok || record.UserID != string(userID) {
		return domain.CallRequest{}, fmt.Errorf("local calls: request %s: %w", id, ports.ErrNotFound)
	}
	if record.Request.Status == domain.RequestCompleted {
		return domain.CallRequest{}, ports.ErrConflict
	}
	if record.Request.Status != domain.RequestCalling {
		return domain.CallRequest{}, ports.ErrNotEligible
	}
	if record.Request.CancelRequestedAt == nil {
		record.Request.CancelRequestedAt = &now
		record.Request.UpdatedAt = now
		state.Requests[string(id)] = record
		if err := c.s.writeCallCardLocked(state); err != nil {
			return domain.CallRequest{}, err
		}
	}
	req := record.Request
	req.UserID = userID
	return req, nil
}

func (c *localCallStore) ReadCallControl(ctx context.Context) (domain.CallControl, error) {
	if err := ctx.Err(); err != nil {
		return domain.CallControl{}, err
	}
	c.s.callcardMu.RLock()
	defer c.s.callcardMu.RUnlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return domain.CallControl{}, err
	}
	if state.Control == nil {
		return domain.CallControl{DialingEnabled: false}, nil
	}
	return *state.Control, nil
}

func (c *localCallStore) WriteCallControl(ctx context.Context, control domain.CallControl) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if strings.TrimSpace(control.Actor) == "" || strings.TrimSpace(control.Reason) == "" {
		return ports.ErrInvalidInput
	}
	if control.UpdatedAt.IsZero() {
		control.UpdatedAt = c.s.now()
	}
	c.s.callcardMu.Lock()
	defer c.s.callcardMu.Unlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return err
	}
	state.Control = &control
	return c.s.writeCallCardLocked(state)
}

func (c *localCallStore) ListActiveAttempts(ctx context.Context) ([]domain.CallAttempt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.s.callcardMu.RLock()
	defer c.s.callcardMu.RUnlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return nil, err
	}
	var out []domain.CallAttempt
	for _, a := range state.Attempts {
		if attemptActive(a.Status) {
			out = append(out, cloneAttempt(a))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (c *localCallStore) ListPendingFinalizationAttempts(ctx context.Context) ([]domain.CallAttempt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.s.callcardMu.RLock()
	defer c.s.callcardMu.RUnlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return nil, err
	}
	var out []domain.CallAttempt
	for _, a := range state.Attempts {
		if a.FinalizationState != "finalized" {
			out = append(out, cloneAttempt(a))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (c *localCallStore) ListAttemptsByRequest(ctx context.Context, userID domain.UserID, requestID domain.CallRequestID) ([]domain.CallAttempt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.s.callcardMu.RLock()
	defer c.s.callcardMu.RUnlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return nil, err
	}
	record, ok := state.Requests[string(requestID)]
	if !ok || record.UserID != string(userID) {
		return nil, fmt.Errorf("local calls: request %s: %w", requestID, ports.ErrNotFound)
	}
	var out []domain.CallAttempt
	for _, a := range state.Attempts {
		if a.RequestID == requestID && a.UserID == userID {
			out = append(out, cloneAttempt(a))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].AttemptNumber != out[j].AttemptNumber {
			return out[i].AttemptNumber < out[j].AttemptNumber
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (c *localCallStore) ListAttemptsForLimits(ctx context.Context, since time.Time) ([]domain.CallAttempt, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.s.callcardMu.RLock()
	defer c.s.callcardMu.RUnlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return nil, err
	}
	var out []domain.CallAttempt
	for _, a := range state.Attempts {
		if a.StartedAt != nil && !a.StartedAt.Before(since) {
			out = append(out, cloneAttempt(a))
		}
	}
	return out, nil
}

func (c *localCallStore) GetCallRequest(ctx context.Context, userID domain.UserID, id domain.CallRequestID) (domain.CallRequest, error) {
	c.s.callcardMu.RLock()
	defer c.s.callcardMu.RUnlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return domain.CallRequest{}, err
	}
	record, ok := state.Requests[string(id)]
	if !ok || record.UserID != string(userID) {
		return domain.CallRequest{}, fmt.Errorf("local calls: request %s: %w", id, ports.ErrNotFound)
	}
	req := record.Request
	req.UserID = userID
	return req, nil
}

func (c *localCallStore) ListCallRequests(ctx context.Context, userID domain.UserID) ([]domain.CallRequest, error) {
	c.s.callcardMu.RLock()
	defer c.s.callcardMu.RUnlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return nil, err
	}
	var out []domain.CallRequest
	for _, record := range state.Requests {
		if record.UserID != string(userID) {
			continue
		}
		req := record.Request
		req.UserID = userID
		out = append(out, req)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ConfirmedAt.Equal(out[j].ConfirmedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].ConfirmedAt.After(out[j].ConfirmedAt)
	})
	return out, nil
}

func (c *localCallStore) ListAppointments(ctx context.Context, userID domain.UserID) ([]domain.Appointment, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	c.s.callcardMu.RLock()
	defer c.s.callcardMu.RUnlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return nil, err
	}
	var out []domain.Appointment
	for _, a := range state.Appointments {
		if a.UserID == userID {
			out = append(out, a)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].ID > out[j].ID
		}
		return out[i].CreatedAt.After(out[j].CreatedAt)
	})
	return out, nil
}

func (c *localCallStore) GetAppointment(ctx context.Context, userID domain.UserID, id domain.AppointmentID) (domain.Appointment, error) {
	if err := ctx.Err(); err != nil {
		return domain.Appointment{}, err
	}
	c.s.callcardMu.RLock()
	defer c.s.callcardMu.RUnlock()
	state, err := c.s.loadCallsLocked()
	if err != nil {
		return domain.Appointment{}, err
	}
	a, ok := state.Appointments[string(id)]
	if !ok || a.UserID != userID {
		return domain.Appointment{}, fmt.Errorf("local calls: appointment %s: %w", id, ports.ErrNotFound)
	}
	return a, nil
}

// --- engine OrderStore over call_attempts -------------------------------------

func (e *localAttemptStore) Create(context.Context, domain.Order) (domain.Order, error) {
	return domain.Order{}, ports.ErrNotImplemented
}

func (e *localAttemptStore) List(context.Context) ([]domain.Order, error) {
	return nil, ports.ErrNotImplemented
}

func (e *localAttemptStore) GetAttempt(ctx context.Context, id domain.CallID) (domain.CallAttempt, error) {
	return e.s.callStore().GetAttempt(ctx, id)
}

func (e *localAttemptStore) UpdateAttempt(ctx context.Context, id domain.CallID, fn func(*domain.CallAttempt) error) (domain.CallAttempt, error) {
	return e.s.callStore().UpdateAttempt(ctx, id, fn)
}

func (e *localAttemptStore) Get(ctx context.Context, id domain.OrderID) (domain.Order, error) {
	return e.s.projectAttempt(ctx, domain.CallID(id))
}

func (e *localAttemptStore) Update(ctx context.Context, id domain.OrderID, fn func(*domain.Order) error) (domain.Order, error) {
	attempt, err := e.s.projectAttempt(ctx, domain.CallID(id))
	if err != nil {
		return domain.Order{}, err
	}
	if err := fn(&attempt); err != nil {
		return domain.Order{}, err
	}
	callID := domain.CallID(id)
	_, err = e.s.callStore().UpdateAttempt(ctx, callID, func(a *domain.CallAttempt) error {
		switch attempt.Status {
		case domain.OrderDialing:
			a.Status = domain.AttemptDialing
		case domain.OrderRinging:
			a.Status = domain.AttemptRinging
		case domain.OrderInCall:
			a.Status = domain.AttemptInCall
		case domain.OrderFinished:
			a.Status = domain.AttemptFinished
			if attempt.Outcome != nil {
				out := *attempt.Outcome
				a.Outcome = &out
			}
		}
		if attempt.Patient.FullName != "" || attempt.Patient.Phone != "" || attempt.Patient.BirthDate != "" ||
			attempt.Patient.InsuranceNumber != "" || attempt.Patient.Reason != "" {
			if a.Captured == nil {
				a.Captured = map[string]string{}
			}
			for key, value := range map[string]string{
				"full_name": attempt.Patient.FullName, "phone": attempt.Patient.Phone,
				"birth_date": attempt.Patient.BirthDate, "insurance_number": attempt.Patient.InsuranceNumber,
				"reason": attempt.Patient.Reason,
			} {
				if value != "" {
					a.Captured[key] = value
				}
			}
		}
		return nil
	})
	if err != nil {
		return domain.Order{}, err
	}
	return e.s.projectAttempt(ctx, callID)
}

func (s *Store) callStore() *localCallStore { return &localCallStore{s: s} }

func (s *Store) projectAttempt(ctx context.Context, id domain.CallID) (domain.Order, error) {
	attempt, err := s.callStore().GetAttempt(ctx, id)
	if err != nil {
		return domain.Order{}, err
	}
	req, err := s.CallStore().GetCallRequest(ctx, attempt.UserID, attempt.RequestID)
	if err != nil {
		return domain.Order{}, err
	}
	card, err := s.GetCallCard(ctx, attempt.UserID, req.CardID)
	if err != nil {
		return domain.Order{}, err
	}
	user, err := s.GetUser(ctx, attempt.UserID)
	if err != nil {
		return domain.Order{}, err
	}
	order := domain.Order{
		ID:        domain.OrderID(attempt.ID),
		Clinic:    domain.Clinic{Name: attempt.DialPractice.Name, Phone: attempt.DialPractice.PhoneE164},
		Patient:   domain.Patient{FullName: card.Patient.FullName, Phone: user.PhoneNumber, Reason: card.Reason},
		Outcome:   attempt.Outcome,
		Attempts:  req.Attempts,
		CreatedAt: attempt.CreatedAt,
		UpdatedAt: attempt.UpdatedAt,
	}
	if card.Patient.DateOfBirth != nil {
		order.Patient.BirthDate = *card.Patient.DateOfBirth
	}
	if user.PhoneNumber != "" {
		order.Patient.Phone = user.PhoneNumber
	}
	if captured := attempt.Captured; captured != nil {
		if v := captured["full_name"]; v != "" {
			order.Patient.FullName = v
		}
		if v := captured["phone"]; v != "" {
			order.Patient.Phone = v
		}
		if v := captured["birth_date"]; v != "" {
			order.Patient.BirthDate = v
		}
		if v := captured["insurance_number"]; v != "" {
			order.Patient.InsuranceNumber = v
		}
		if v := captured["reason"]; v != "" {
			order.Patient.Reason = v
		}
	}
	switch attempt.Status {
	case domain.AttemptPreparing, domain.AttemptScheduled:
		order.Status = domain.OrderScheduled
	case domain.AttemptDialing:
		order.Status = domain.OrderDialing
	case domain.AttemptRinging:
		order.Status = domain.OrderRinging
	case domain.AttemptInCall:
		order.Status = domain.OrderInCall
	case domain.AttemptFinished:
		order.Status = domain.OrderFinished
	default:
		order.Status = domain.OrderScheduled
	}
	tz := attempt.DialPractice.OpeningHours.Timezone
	if tz == "" {
		tz = "Europe/Vienna"
	}
	marketTZ := attempt.MarketTimezone
	if marketTZ == "" {
		marketTZ = tz
	}
	order.Brief = &domain.CallBrief{
		CallLanguage:         req.CallLanguage,
		LanguagePack:         attempt.LanguagePack,
		STTLanguage:          attempt.STTLanguage,
		TTSVoice:             attempt.TTSVoice,
		PracticeTimezone:     tz,
		MarketTimezone:       marketTZ,
		PreferredDays:        append([]string(nil), card.Preferences.PreferredDays...),
		PreferredTimeWindows: append([]domain.TimeWindow(nil), card.Preferences.PreferredTimeWindows...),
		Exclusions:           card.Preferences.Exclusions,
		Notes:                card.Preferences.Notes,
		Requester:            card.Requester,
	}
	return order, nil
}
