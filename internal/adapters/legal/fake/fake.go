// Package fake is a test-only ports.LegalDocumentSource. Its version strings are visibly
// fixture data and cannot be selected by production configuration.
package fake

import (
	"context"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// Source returns a reviewed fixture privacy + terms set.
type Source struct {
	Docs []domain.LegalDocumentVersion
	Err  error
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
