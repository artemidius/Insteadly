// Package fake is a test-only ports.LegalDocumentSource. Its version strings are visibly
// fixture data and cannot be selected by production configuration.
package fake

import (
	"context"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// Source returns a reviewed fixture privacy + terms set and, separately, a fixture
// call/health-data/transcript consent set. The call-consent documents are clearly named
// fixture versions and exist only in this test fake; the shipping call-consent scope is
// absent.
type Source struct {
	Docs     []domain.LegalDocumentVersion
	CallDocs []domain.LegalDocumentVersion
	Err      error
}

// New returns the standard fixture set.
func New() *Source {
	return &Source{Docs: []domain.LegalDocumentVersion{
		{
			ID:            "privacy",
			Version:       "fixture-privacy-1",
			EffectiveDate: "2026-12-18",
			Title:         "Fixture privacy notice",
			Path:          "/en/legal/privacy",
		},
		{
			ID:            "terms",
			Version:       "fixture-terms-1",
			EffectiveDate: "2026-12-18",
			Title:         "Fixture account terms",
			Path:          "/en/legal/terms",
		},
	}, CallDocs: []domain.LegalDocumentVersion{
		{
			ID:            "call-consent",
			Version:       "fixture-call-consent-1",
			EffectiveDate: "2026-12-18",
			Title:         "Fixture call consent",
			Path:          "/en/legal/call-consent",
		},
		{
			ID:            "health-data-consent",
			Version:       "fixture-health-data-consent-1",
			EffectiveDate: "2026-12-18",
			Title:         "Fixture health data consent",
			Path:          "/en/legal/health-data-consent",
		},
		{
			ID:            "call-transcript-consent",
			Version:       "fixture-call-transcript-consent-1",
			EffectiveDate: "2026-12-18",
			Title:         "Fixture call and transcript consent",
			Path:          "/en/legal/call-transcript-consent",
		},
	}}
}

// RequiredLegalDocuments returns the fixture only when no error is configured.
func (s *Source) RequiredLegalDocuments(_ context.Context, _ string) ([]domain.LegalDocumentVersion, error) {
	if s == nil || s.Err != nil {
		if s != nil {
			return nil, s.Err
		}
		return nil, nil
	}
	return append([]domain.LegalDocumentVersion(nil), s.Docs...), nil
}

// RequiredCallConsentDocuments returns the fixture call/transcript consent scope. A
// configured error fails the whole set (no partial list). This method is not
// implemented by the shipping legal source, so production confirmation stays
// fail-closed with legal_unavailable.
func (s *Source) RequiredCallConsentDocuments(_ context.Context, _ string) ([]domain.LegalDocumentVersion, error) {
	if s == nil {
		return nil, nil
	}
	if s.Err != nil {
		return nil, s.Err
	}
	return append([]domain.LegalDocumentVersion(nil), s.CallDocs...), nil
}
