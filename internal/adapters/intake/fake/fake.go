// Package fake is the deterministic, test-only ports.IntakeAssistant. It is selected only
// by tests and the test-only browser fixture composition; no production configuration can
// select it. It never persists, confirms, submits or selects a practice.
package fake

import (
	"context"
	"strings"
	"sync"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// Fake returns a deterministic proposal derived only from the bounded input. Err and
// Proposal are test seams for unavailable/invalid-response cases.
type Fake struct {
	mu       sync.Mutex
	Calls    int
	Err      error
	Proposal *domain.IntakeDraftProposal
}

var _ ports.IntakeAssistant = (*Fake)(nil)

// New returns the standard deterministic fake.
func New() *Fake { return &Fake{} }

// Draft returns a proposal that never contains a practice id or server-owned field.
func (f *Fake) Draft(ctx context.Context, in domain.IntakeDraftInput) (domain.IntakeDraftProposal, error) {
	if err := ctx.Err(); err != nil {
		return domain.IntakeDraftProposal{}, err
	}
	f.mu.Lock()
	f.Calls++
	proposal := f.Proposal
	err := f.Err
	f.mu.Unlock()
	if err != nil {
		return domain.IntakeDraftProposal{}, err
	}
	if proposal != nil {
		return *proposal, nil
	}
	reason := strings.TrimSpace(in.Message)
	if len(reason) > 200 {
		reason = reason[:200]
	}
	draft := domain.CallCard{
		MarketID: in.MarketID,
		Locale:   in.Locale,
		Target: domain.CallCardTarget{
			Mode:           domain.TargetAnySuitable,
			MaxCreditSpend: 1,
		},
		Requester: in.Draft.Requester,
		Patient:   in.Draft.Patient,
		Reason:    reason,
		Preferences: domain.CallCardPreferences{
			CallLanguage: in.Draft.Preferences.CallLanguage,
		},
	}
	followUps := []string{}
	if in.Draft.Patient.DateOfBirth == nil {
		followUps = append(followUps, "Is a date of birth available for the patient?")
	}
	return domain.IntakeDraftProposal{
		Draft:             draft,
		FollowUpQuestions: followUps,
		Safety:            domain.SafetyAssessment{},
	}, nil
}
