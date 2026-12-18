package publicsite

import (
	"context"
	"fmt"
	"strings"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

var _ ports.LegalDocumentSource = (*Site)(nil)

// RequiredLegalDocuments returns the reviewed, versioned legal documents required for
// account creation in a locale. Missing, unreviewed, unversioned or undated required
// documents fail the whole set, never a partial list.
func (s *Site) RequiredLegalDocuments(_ context.Context, locale string) ([]domain.LegalDocumentVersion, error) {
	if s == nil || s.content == nil {
		return nil, ports.ErrLegalUnavailable
	}
	if strings.TrimSpace(locale) == "" {
		locale = s.content.DefaultLocale
	}
	ids := s.content.RequiredLegal[locale]
	if len(ids) == 0 {
		return nil, ports.ErrLegalUnavailable
	}
	docs := make([]domain.LegalDocumentVersion, 0, len(ids))
	for _, id := range ids {
		page := s.content.PageByID(locale, id)
		if page == nil || !page.Legal || !page.Reviewed ||
			strings.TrimSpace(page.Version) == "" || strings.TrimSpace(page.EffectiveDate) == "" {
			return nil, ports.ErrLegalUnavailable
		}
		docs = append(docs, domain.LegalDocumentVersion{
			ID:            page.ID,
			Version:       page.Version,
			EffectiveDate: page.EffectiveDate,
			Title:         page.Title,
			Path:          PagePath(locale, page),
		})
	}
	return docs, nil
}

// ReviewedLocales returns the reviewed locale registry entries in server order.
func (s *Site) ReviewedLocales() []Locale {
	if s == nil || s.content == nil {
		return nil
	}
	out := make([]Locale, 0, len(s.content.Locales))
	for _, loc := range s.content.Locales {
		if loc.Reviewed {
			out = append(out, loc)
		}
	}
	return out
}

// DefaultLocaleCode returns the validated default locale code.
func (s *Site) DefaultLocaleCode() string {
	if s == nil || s.content == nil {
		return "en"
	}
	return s.content.DefaultLocale
}

// AnalyticsBootstrap returns the public analytics configuration only when the Stage 1
// reviewed privacy + cookies gate is satisfied for the default locale.
func (s *Site) AnalyticsBootstrap() (provider, measurementID string) {
	if s == nil || s.content == nil {
		return "off", ""
	}
	if !s.analyticsAllowed(s.content.DefaultLocale) {
		return "off", ""
	}
	return "ga4", s.cfg.GA4MeasurementID
}

// LegalReady reports whether the current default-locale required set is reviewed.
func (s *Site) LegalReady() bool {
	_, err := s.RequiredLegalDocuments(context.Background(), s.DefaultLocaleCode())
	return err == nil
}

func (s *Site) String() string {
	if s == nil {
		return "publicsite<nil>"
	}
	return fmt.Sprintf("publicsite<%s>", s.content.DefaultLocale)
}
