// Package demo is the deterministic Stage 6E demo intake assistant. It is retained only
// as a test fixture; production composition no longer selects it and it is never
// configured by a provider name. It has no network, no LLM, no API key and no health-data
// approval: it derives a bounded proposal from the current draft and the user's message.
// It never persists, confirms,
// selects a practice or returns a practice id or server-owned field.
package demo

import (
	"context"
	"strings"
	"unicode"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// demoCallLanguage is the only certified call language in the 6D payment_test market.
const demoCallLanguage = "de"

// maxReasonLength matches the call-card reason field bound.
const maxReasonLength = 1000

// Assistant implements ports.IntakeAssistant with deterministic keyword proposals.
type Assistant struct{}

var _ ports.IntakeAssistant = (*Assistant)(nil)

// New returns the deterministic demo assistant.
func New() *Assistant { return &Assistant{} }

// specialtyKeywords maps a short, bounded set of specialty words to market specialty
// codes. Order is the deterministic tie-break when several words appear.
var specialtyKeywords = []struct {
	code  string
	words []string
}{
	{"dermatology", []string{"haut", "skin", "dermatolog", "akne", "derma"}},
	{"pediatrics", []string{"kinder", "child", "pediatr", "baby"}},
	{"general_medicine", []string{"general", "hausarzt", "hausärzt", "allgemein", "gp"}},
}

// Draft returns a deterministic proposal on the current draft. Requester, patient and
// reason are preserved when the form already has them; the reason falls back to the
// bounded message. There is no practice id or server-owned field in the result.
func (a *Assistant) Draft(ctx context.Context, in domain.IntakeDraftInput) (domain.IntakeDraftProposal, error) {
	if err := ctx.Err(); err != nil {
		return domain.IntakeDraftProposal{}, err
	}
	message := strings.TrimSpace(in.Message)
	reason := strings.TrimSpace(in.Draft.Reason)
	if reason == "" {
		reason = bound(message, maxReasonLength)
	}
	target := domain.CallCardTarget{
		Mode:           domain.TargetAnySuitable,
		MaxCreditSpend: in.Draft.Target.MaxCreditSpend,
	}
	if target.MaxCreditSpend < 1 {
		target.MaxCreditSpend = 1
	}
	if code := chooseSpecialty(message, in.AllowedSpecialties); code != "" {
		target.SpecialtyCode = &code
	} else if in.Draft.Target.SpecialtyCode != nil && allowed(*in.Draft.Target.SpecialtyCode, in.AllowedSpecialties) {
		code := *in.Draft.Target.SpecialtyCode
		target.SpecialtyCode = &code
	}
	preferences := in.Draft.Preferences
	// Practice ids are never assistant suggestions, including user-entered exclusions.
	preferences.ExcludedPracticeIDs = nil
	preferences.CallLanguage = demoCallLanguage
	draft := domain.CallCard{
		MarketID:    in.MarketID,
		Locale:      in.Locale,
		Target:      target,
		Requester:   in.Draft.Requester,
		Patient:     in.Draft.Patient,
		Reason:      reason,
		Preferences: preferences,
	}
	followUps := []string{}
	if in.Draft.Patient.DateOfBirth == nil || strings.TrimSpace(*in.Draft.Patient.DateOfBirth) == "" {
		followUps = append(followUps, "Is a date of birth available for the patient?")
	}
	return domain.IntakeDraftProposal{
		Draft:             draft,
		FollowUpQuestions: followUps,
		Safety:            domain.SafetyAssessment{},
	}, nil
}

func chooseSpecialty(message string, allowedSpecialties []string) string {
	tokens := messageTokens(message)
	for _, entry := range specialtyKeywords {
		if !allowed(entry.code, allowedSpecialties) {
			continue
		}
		for _, word := range entry.words {
			for _, token := range tokens {
				if keywordMatches(token, word) {
					return entry.code
				}
			}
		}
	}
	return ""
}

func keywordMatches(token, keyword string) bool {
	if keyword == "gp" {
		return token == keyword
	}
	return strings.HasPrefix(token, keyword)
}

func messageTokens(message string) []string {
	fields := strings.FieldsFunc(strings.ToLower(message), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		if field != "" {
			out = append(out, field)
		}
	}
	return out
}

func allowed(code string, allowedSpecialties []string) bool {
	for _, allowed := range allowedSpecialties {
		if allowed == code {
			return true
		}
	}
	return false
}

func bound(value string, limit int) string {
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit])
}
