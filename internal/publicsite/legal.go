package publicsite

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

var (
	_ ports.LegalDocumentSource = (*Site)(nil)
	_ ports.CallConsentSource   = (*Site)(nil)
)

// RequiredLegalDocuments returns the reviewed, versioned, dated legal documents required
// for account creation in a locale. Provisional documents are allowed so 6C can use the
// reviewed placeholder set; optional analytics still refuses them. Missing, unreviewed,
// unversioned or undated required documents fail the whole set, never a partial list.
func (s *Site) RequiredLegalDocuments(_ context.Context, locale string) ([]domain.LegalDocumentVersion, error) {
	return s.requiredDocuments(locale, false)
}

// RequiredCallConsentDocuments returns the separate call/transcript consent scope. It is
// never the account-creation scope: the call-card, scheduler and transcript gates use
// this method only. Missing, draft, unversioned, non-legal or duplicate documents fail
// the whole scope.
func (s *Site) RequiredCallConsentDocuments(_ context.Context, locale string) ([]domain.LegalDocumentVersion, error) {
	return s.requiredDocuments(locale, true)
}

func (s *Site) requiredDocuments(locale string, callConsent bool) ([]domain.LegalDocumentVersion, error) {
	if s == nil || s.content == nil {
		return nil, ports.ErrLegalUnavailable
	}
	if strings.TrimSpace(locale) == "" {
		locale = s.content.DefaultLocale
	}
	var ids []string
	if callConsent {
		ids = s.content.CallConsentRequired[locale]
	} else {
		ids = s.content.RequiredLegal[locale]
	}
	if len(ids) == 0 {
		return nil, ports.ErrLegalUnavailable
	}
	docs := make([]domain.LegalDocumentVersion, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if seen[id] {
			return nil, ports.ErrLegalUnavailable
		}
		seen[id] = true
		page := s.content.PageByID(locale, id)
		if page == nil || !page.Legal || !page.Reviewed ||
			strings.TrimSpace(page.Version) == "" || strings.TrimSpace(page.EffectiveDate) == "" {
			return nil, ports.ErrLegalUnavailable
		}
		docs = append(docs, domain.LegalDocumentVersion{
			ID:            page.ID,
			Version:       page.Version,
			EffectiveDate: page.EffectiveDate,
			Title:         s.displayLegalTitle(locale, page),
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

// AnalyticsBootstrap returns the public analytics configuration only when the reviewed
// privacy + cookies pages are final (not provisional) for the default locale.
func (s *Site) AnalyticsBootstrap() (provider, measurementID string) {
	if s == nil || s.content == nil {
		return "off", ""
	}
	if !s.analyticsAllowed(s.content.DefaultLocale) {
		return "off", ""
	}
	return "ga4", s.cfg.GA4MeasurementID
}

// LegalReady reports whether the current default-locale required set is reviewed,
// versioned and dated; provisional documents are accepted.
func (s *Site) LegalReady() bool {
	_, err := s.RequiredLegalDocuments(context.Background(), s.DefaultLocaleCode())
	return err == nil
}

// ValidateProductionLegal is the strict, read-only production startup gate. It requires
// the complete legal identity (name, address and contact per the owner's 2026-12-20
// decision) and every legal page in every reviewed locale to be final:
// reviewed, versioned, effective-dated, not provisional and free of unresolved tokens.
// The account-creation and call-consent required sets must contain only such pages.
// Development and demo content may remain provisional; this method is not called there.
func (s *Site) ValidateProductionLegal() error {
	if s == nil || s.content == nil {
		return fmt.Errorf("production legal gate: content unavailable")
	}
	c := s.content
	var issues []string
	if err := c.Identity.IdentityComplete(); err != nil {
		issues = append(issues, err.Error())
	}
	for _, loc := range c.Locales {
		if !loc.Reviewed {
			continue
		}
		for _, id := range sortedPageIDs(c.Pages[loc.Code]) {
			page := c.Pages[loc.Code][id]
			if page == nil || !page.Legal {
				continue
			}
			if issue := finalLegalPageIssue(page, c.Identity); issue != "" {
				issues = append(issues, fmt.Sprintf("%s/%s: %s", loc.Code, id, issue))
			}
		}
	}
	for _, scope := range []struct {
		name string
		docs map[string][]string
	}{
		{"account-creation required set", c.RequiredLegal},
		{"call-consent required set", c.CallConsentRequired},
	} {
		locales := make([]string, 0, len(scope.docs))
		for locale := range scope.docs {
			locales = append(locales, locale)
		}
		sort.Strings(locales)
		for _, locale := range locales {
			for _, id := range scope.docs[locale] {
				page := c.Pages[locale][id]
				if page == nil {
					issues = append(issues, fmt.Sprintf("%s %s/%s: unknown page", scope.name, locale, id))
					continue
				}
				if issue := finalLegalPageIssue(page, c.Identity); issue != "" {
					issues = append(issues, fmt.Sprintf("%s %s/%s: %s", scope.name, locale, id, issue))
				}
			}
		}
	}
	if len(issues) > 0 {
		return fmt.Errorf("production legal gate: %s", strings.Join(issues, "; "))
	}
	return nil
}

func sortedPageIDs(pages map[string]*Page) []string {
	ids := make([]string, 0, len(pages))
	for id := range pages {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func finalLegalPageIssue(page *Page, identity LegalIdentity) string {
	if !page.Legal {
		return "not a legal page"
	}
	if page.Provisional {
		return "provisional"
	}
	return authorizedLegalPageIssue(page, identity)
}

// authorizedLegalPageIssue checks the reviewed/versioned/dated/token-free content shape
// used by both the final gate and the temporary owner-authorization gate. The caller
// decides whether provisional status is allowed; this helper never changes it.
func authorizedLegalPageIssue(page *Page, identity LegalIdentity) string {
	if !page.Legal {
		return "not a legal page"
	}
	if !page.Reviewed {
		return "not reviewed"
	}
	if strings.TrimSpace(page.Version) == "" {
		return "missing version"
	}
	if strings.TrimSpace(page.EffectiveDate) == "" {
		return "missing effective date"
	}
	content := &Content{Identity: identity}
	final := &Page{Legal: true, Reviewed: true, Provisional: false}
	for _, text := range legalPageTexts(page) {
		if err := validateTokens(text, final, content); err != nil {
			return err.Error()
		}
	}
	return ""
}

func legalPageTexts(page *Page) []string {
	texts := []string{page.Title, page.TitleAccent, page.Eyebrow, page.Lead, page.Description}
	for _, action := range page.Actions {
		texts = append(texts, action.Label)
	}
	for _, block := range page.Blocks {
		texts = append(texts, blockTexts(block)...)
	}
	return texts
}

func (s *Site) String() string {
	if s == nil {
		return "publicsite<nil>"
	}
	return fmt.Sprintf("publicsite<%s>", s.content.DefaultLocale)
}

// WithdrawalPolicyStatus reports the published refund/withdrawal policy and terms
// versions and whether both are final. It is read-only: the caller must still have an
// explicit owner/counsel approval record. Provisional, unreviewed, undated or
// placeholder text is never final.
type WithdrawalPolicyStatus struct {
	PolicyVersion string
	TermsVersion  string
	PolicyFinal   bool
	TermsFinal    bool
	// WindowDays is the structured withdrawal_window_days from the published
	// refund-and-withdrawal page. It is not an approval value.
	WindowDays int
	Issue      string
}

// WithdrawalPolicyStatus returns the default policy facts used to validate the
// withdrawal legal gate. Missing pages or non-final content yield a non-empty Issue.
func (s *Site) WithdrawalPolicyStatus(locale string) WithdrawalPolicyStatus {
	var status WithdrawalPolicyStatus
	if s == nil || s.content == nil {
		status.Issue = "content unavailable"
		return status
	}
	if strings.TrimSpace(locale) == "" {
		locale = s.content.DefaultLocale
	}
	policy := s.content.PageByID(locale, "refund-and-withdrawal")
	terms := s.content.PageByID(locale, "terms")
	if policy == nil {
		status.Issue = "refund-and-withdrawal page missing"
		return status
	}
	if terms == nil {
		status.Issue = "terms page missing"
		return status
	}
	status.PolicyVersion = strings.TrimSpace(policy.Version)
	status.TermsVersion = strings.TrimSpace(terms.Version)
	status.WindowDays = policy.WithdrawalWindowDays
	policyIssue := finalLegalPageIssue(policy, s.content.Identity)
	termsIssue := finalLegalPageIssue(terms, s.content.Identity)
	status.PolicyFinal = policyIssue == ""
	status.TermsFinal = termsIssue == ""
	switch {
	case policyIssue != "":
		status.Issue = "refund-and-withdrawal: " + policyIssue
	case termsIssue != "":
		status.Issue = "terms: " + termsIssue
	}
	return status
}

// LegalDocumentStatus is the read-only finality/version record for one published legal
// page. It is used by startup gates that must match an explicit approval record against
// a final document without re-deriving legal content in the caller.
type LegalDocumentStatus struct {
	ID      string
	Version string
	Final   bool
	Issue   string
}

// FinalLegalDocument reports whether one page is final (reviewed, versioned, dated,
// non-provisional and free of unresolved tokens) and its version. Missing pages are not
// final. It never changes the 7A production legal gate.
func (s *Site) FinalLegalDocument(locale, id string) LegalDocumentStatus {
	status := LegalDocumentStatus{ID: id}
	if s == nil || s.content == nil {
		status.Issue = "content unavailable"
		return status
	}
	if strings.TrimSpace(locale) == "" {
		locale = s.content.DefaultLocale
	}
	page := s.content.PageByID(locale, id)
	if page == nil {
		status.Issue = "page missing"
		return status
	}
	status.Version = strings.TrimSpace(page.Version)
	if issue := finalLegalPageIssue(page, s.content.Identity); issue != "" {
		status.Issue = issue
		return status
	}
	status.Final = true
	return status
}
