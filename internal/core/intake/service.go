// Package intake owns the assistant draft service: bounded input, per-user rate limiting,
// a provider timeout, strict proposal validation, safety gating and safe error states.
// It never persists a card, creates a request, selects a practice or submits anything.
package intake

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/artemidius/insteadly/internal/core/callcard"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const (
	defaultRateLimit     = 30
	defaultMaxConcurrent = 4
	defaultTimeout       = 20 * time.Second
	maxFollowUps         = 3
	maxFollowUpLen       = 200
)

var reasonCodePattern = regexp.MustCompile(`^[a-z0-9_]{1,64}$`)

// CardValidator is implemented by the call-card service. It shares the same field
// validation as the form, including the no-practice-selection proposal rule.
type CardValidator interface {
	ValidateAssistantDraft(ctx context.Context, draft domain.CallCard, marketID, locale string) error
	ValidateAssistantProposal(ctx context.Context, proposal domain.CallCard, marketID, locale string, allowedSpecialties []string) error
	AllowedSpecialties(ctx context.Context, marketID string) ([]string, error)
}

// Service is the assistant use-case layer. The limiter is per-user, per-process and
// resets on restart; a distributed limits gate remains open.
type Service struct {
	Assistant        ports.IntakeAssistant
	Validator        CardValidator
	RateLimitPerHour int
	// MaxConcurrent bounds process-wide in-flight provider calls. A call arriving at the
	// cap is rejected immediately with a safe rate_limited error; it is never queued and
	// does not hang. The limiter is per-process and resets on restart (OPS-3 remains open).
	MaxConcurrent int
	Timeout       time.Duration
	Now           func() time.Time

	mu      sync.Mutex
	hits    map[domain.UserID][]time.Time
	semOnce sync.Once
	sem     chan struct{}
}

// Draft validates the bounded input, applies the per-user rate limit and timeout, calls
// the configured assistant port, validates the strict proposal and applies safety
// gating. Any unsafe response returns no usable field suggestions.
func (s *Service) Draft(ctx context.Context, userID domain.UserID, in domain.IntakeDraftInput) (domain.IntakeDraftProposal, error) {
	if s == nil || s.Assistant == nil || s.Validator == nil {
		return domain.IntakeDraftProposal{}, ports.ErrAssistantUnavailable
	}
	in.Message = strings.TrimSpace(in.Message)
	if in.Message == "" || len(in.Message) > callcard.MaxMessageLength ||
		strings.TrimSpace(in.Locale) == "" || strings.TrimSpace(in.MarketID) == "" {
		return domain.IntakeDraftProposal{}, ports.ErrInvalidInput
	}
	allowed, err := s.Validator.AllowedSpecialties(ctx, in.MarketID)
	if err != nil {
		return domain.IntakeDraftProposal{}, ports.ErrInvalidInput
	}
	in.AllowedSpecialties = allowed
	if err := s.Validator.ValidateAssistantDraft(ctx, in.Draft, in.MarketID, in.Locale); err != nil {
		return domain.IntakeDraftProposal{}, ports.ErrInvalidInput
	}
	if !s.take(userID) {
		return domain.IntakeDraftProposal{}, ports.ErrRateLimited
	}
	if !s.acquireSlot() {
		return domain.IntakeDraftProposal{}, ports.ErrRateLimited
	}
	defer s.releaseSlot()

	timeout := s.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	proposal, err := s.Assistant.Draft(callCtx, in)
	if err != nil {
		if errors.Is(err, ports.ErrAssistantInvalidResponse) {
			return domain.IntakeDraftProposal{}, ports.ErrAssistantInvalidResponse
		}
		return domain.IntakeDraftProposal{}, ports.ErrAssistantUnavailable
	}

	// Local safety detection is a guardrail, not medical triage. It runs on the user's
	// message regardless of what the provider returned and can only block proposals.
	emergency, medical := detectSafety(in.Message)
	if emergency {
		proposal.Safety.Emergency = true
	}
	if medical {
		proposal.Safety.MedicalAdviceRequested = true
	}
	if proposal.Safety.Emergency || proposal.Safety.MedicalAdviceRequested || proposal.Safety.Blocked {
		proposal.Safety.Blocked = true
		proposal.Safety.ReasonCode = safeReason(proposal.Safety.ReasonCode)
		if proposal.Safety.ReasonCode == "" {
			if proposal.Safety.Emergency {
				proposal.Safety.ReasonCode = "emergency_not_supported"
			} else if proposal.Safety.MedicalAdviceRequested {
				proposal.Safety.ReasonCode = "medical_advice_not_supported"
			} else {
				proposal.Safety.ReasonCode = "safety_blocked"
			}
		}
		proposal.Draft = domain.CallCard{}
		proposal.FollowUpQuestions = nil
		return proposal, nil
	}

	if err := s.Validator.ValidateAssistantProposal(ctx, proposal.Draft, in.MarketID, in.Locale, allowed); err != nil {
		return domain.IntakeDraftProposal{}, ports.ErrAssistantInvalidResponse
	}
	if len(proposal.FollowUpQuestions) > maxFollowUps {
		return domain.IntakeDraftProposal{}, ports.ErrAssistantInvalidResponse
	}
	for i, q := range proposal.FollowUpQuestions {
		q = strings.TrimSpace(q)
		if q == "" || len(q) > maxFollowUpLen {
			return domain.IntakeDraftProposal{}, ports.ErrAssistantInvalidResponse
		}
		proposal.FollowUpQuestions[i] = q
	}
	if proposal.Safety.ReasonCode != "" && !reasonCodePattern.MatchString(proposal.Safety.ReasonCode) {
		return domain.IntakeDraftProposal{}, ports.ErrAssistantInvalidResponse
	}
	// The proposal is never allowed to carry server-owned values into the response.
	proposal.Draft.ID = ""
	proposal.Draft.UserID = ""
	proposal.Draft.Status = ""
	proposal.Draft.Revision = 0
	proposal.Draft.AuthorizationAttested = false
	proposal.Draft.ConsentSnapshot = nil
	proposal.Draft.ConfirmedAt = nil
	proposal.Draft.CreatedAt = time.Time{}
	proposal.Draft.UpdatedAt = time.Time{}
	proposal.Draft.MarketID = in.MarketID
	proposal.Draft.Locale = in.Locale
	return proposal, nil
}

func safeReason(code string) string {
	code = strings.ToLower(strings.TrimSpace(code))
	if code == "" {
		return ""
	}
	if !reasonCodePattern.MatchString(code) {
		return "safety_blocked"
	}
	return code
}

// acquireSlot takes a process-wide in-flight slot without blocking. The channel is
// created once with the configured capacity (default 4); a full cap returns false so the
// request gets the same safe 429 state as an hourly-limit rejection instead of hanging.
func (s *Service) acquireSlot() bool {
	s.semOnce.Do(func() {
		limit := s.MaxConcurrent
		if limit <= 0 {
			limit = defaultMaxConcurrent
		}
		s.sem = make(chan struct{}, limit)
	})
	select {
	case s.sem <- struct{}{}:
		return true
	default:
		return false
	}
}

func (s *Service) releaseSlot() {
	<-s.sem
}

func (s *Service) take(userID domain.UserID) bool {
	limit := s.RateLimitPerHour
	if limit <= 0 {
		limit = defaultRateLimit
	}
	now := time.Now()
	if s.Now != nil {
		now = s.Now()
	}
	cutoff := now.Add(-time.Hour)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hits == nil {
		s.hits = make(map[domain.UserID][]time.Time)
	}
	if len(s.hits) > 10000 {
		for id, times := range s.hits {
			keep := times[:0]
			for _, t := range times {
				if t.After(cutoff) {
					keep = append(keep, t)
				}
			}
			if len(keep) == 0 {
				delete(s.hits, id)
			} else {
				s.hits[id] = keep
			}
		}
	}
	times := s.hits[userID]
	keep := times[:0]
	for _, t := range times {
		if t.After(cutoff) {
			keep = append(keep, t)
		}
	}
	if len(keep) >= limit {
		s.hits[userID] = keep
		return false
	}
	s.hits[userID] = append(keep, now)
	return true
}

var emergencyPhrases = []string{
	"emergency", "chest pain", "can't breathe", "cannot breathe", "difficulty breathing",
	"trouble breathing", "suicide", "suicidal", "kill myself", "overdose", "unconscious",
	"severe bleeding", "bleeding heavily", "stroke", "seizure", "anaphylaxis",
}

var medicalAdvicePhrases = []string{
	"diagnose", "diagnosis", "medical advice", "prescribe", "prescription", "dosage",
	"what medication", "which medication", "should i take", "is it safe to take",
	"treatment for", "treat my",
}

// detectSafety is a deterministic keyword guardrail. It may over-block; it never gives
// medical advice and never claims to triage.
func detectSafety(message string) (emergency, medical bool) {
	text := strings.ToLower(message)
	for _, phrase := range emergencyPhrases {
		if strings.Contains(text, phrase) {
			emergency = true
			break
		}
	}
	for _, phrase := range medicalAdvicePhrases {
		if strings.Contains(text, phrase) {
			medical = true
			break
		}
	}
	return emergency, medical
}
