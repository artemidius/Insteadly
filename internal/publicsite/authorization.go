package publicsite

import (
	"fmt"
	"sort"
	"strings"

	"github.com/artemidius/insteadly/internal/core/launch"
)

// ValidateProductionLegalWithAuthorization is the read-only production gate variant
// for the Stage 7F temporary publication. It requires the strict 7A identity and content
// checks plus the exact version-pinned owner launch authorization for every legal page
// in every reviewed locale it covers. It never marks a page final and never changes the
// content model.
func (s *Site) ValidateProductionLegalWithAuthorization(auth *launch.Authorization) error {
	return s.validateTemporaryPublication(auth)
}

// EnableTemporaryPublication validates the same gate and stores the exact authorization
// for label-only rendering. It is only called by the production composition root after
// the gate succeeds; without it the provisional labels remain visible.
func (s *Site) EnableTemporaryPublication(auth *launch.Authorization) error {
	if err := s.validateTemporaryPublication(auth); err != nil {
		return err
	}
	s.temporaryPublication = auth
	return nil
}

func (s *Site) validateTemporaryPublication(auth *launch.Authorization) error {
	if s == nil || s.content == nil {
		return fmt.Errorf("temporary publication gate: content unavailable")
	}
	if auth == nil {
		return fmt.Errorf("temporary publication gate: owner launch authorization is required")
	}
	if err := auth.Validate(); err != nil {
		return fmt.Errorf("temporary publication gate: %w", err)
	}
	c := s.content
	var issues []string
	if err := c.Identity.IdentityComplete(); err != nil {
		issues = append(issues, err.Error())
	}
	if auth.OperatorIdentity.EntityName != c.Identity.EntityName ||
		auth.OperatorIdentity.RegisteredAddress != c.Identity.RegisteredAddress ||
		auth.OperatorIdentity.ContactEmail != c.Identity.ContactEmail {
		issues = append(issues, "operator identity does not match the current identity")
	}

	reviewedLocales := make([]string, 0)
	for _, loc := range c.Locales {
		if loc.Reviewed {
			reviewedLocales = append(reviewedLocales, loc.Code)
		}
	}
	sort.Strings(reviewedLocales)
	if !sameStringSet(reviewedLocales, auth.LaunchLocales) {
		issues = append(issues, "launch locales do not match the reviewed locale set")
	}

	authorizedPages := make(map[string]launch.LegalPage, len(auth.LegalPages))
	for _, page := range auth.LegalPages {
		authorizedPages[page.Locale+"/"+page.ID] = page
	}
	for _, locale := range reviewedLocales {
		pageIDs := make([]string, 0, len(c.Pages[locale]))
		for id, page := range c.Pages[locale] {
			if page != nil && page.Legal {
				pageIDs = append(pageIDs, id)
			}
		}
		sort.Strings(pageIDs)
		for _, id := range pageIDs {
			if _, ok := authorizedPages[locale+"/"+id]; !ok {
				issues = append(issues, fmt.Sprintf("%s/%s: legal page is not covered by the launch authorization", locale, id))
			}
		}
	}
	for _, authorized := range auth.LegalPages {
		page := c.PageByID(authorized.Locale, authorized.ID)
		if page == nil || !page.Legal {
			issues = append(issues, fmt.Sprintf("%s/%s: authorized page is not a published legal page", authorized.Locale, authorized.ID))
			continue
		}
		if strings.TrimSpace(page.Version) != authorized.Version {
			issues = append(issues, fmt.Sprintf("%s/%s: published version does not match the launch authorization", authorized.Locale, authorized.ID))
		}
		if strings.TrimSpace(page.EffectiveDate) != authorized.EffectiveDate {
			issues = append(issues, fmt.Sprintf("%s/%s: published effective date does not match the launch authorization", authorized.Locale, authorized.ID))
		}
		if issue := authorizedLegalPageIssue(page, c.Identity); issue != "" {
			issues = append(issues, fmt.Sprintf("%s/%s: %s", authorized.Locale, authorized.ID, issue))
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
				if _, ok := authorizedPages[locale+"/"+id]; !ok {
					issues = append(issues, fmt.Sprintf("%s %s/%s: page is not covered by the launch authorization", scope.name, locale, id))
				}
			}
		}
	}

	if auth.Withdrawal.Covered != nil && *auth.Withdrawal.Covered {
		policy := c.PageByID("en", "refund-and-withdrawal")
		switch {
		case policy == nil || policy.WithdrawalWindowDays <= 0:
			issues = append(issues, "published withdrawal window is missing")
		case auth.Withdrawal.WindowDays != policy.WithdrawalWindowDays:
			issues = append(issues, "withdrawal window does not match the published policy")
		}
	}
	issues = append(issues, s.temporaryCopyIssues(auth)...)
	if len(issues) > 0 {
		return fmt.Errorf("temporary publication gate: %s", strings.Join(issues, "; "))
	}
	return nil
}

func (s *Site) temporaryCopyIssues(auth *launch.Authorization) []string {
	if auth.TemporaryCopy == nil {
		return []string{"temporary copy inventory is missing"}
	}
	var issues []string
	for _, id := range launch.InventoryPageIDs() {
		page := s.content.PageByID("en", id)
		if page == nil {
			issues = append(issues, fmt.Sprintf("en/%s: temporary copy page is missing", id))
			continue
		}
		copyPage, ok := auth.TemporaryCopy.CoverageForPage("en", id)
		if !ok {
			issues = append(issues, fmt.Sprintf("en/%s: temporary copy resolution is missing", id))
			continue
		}
		resolutions := make(map[string]launch.NoteResolution, len(copyPage.Notes))
		for _, note := range copyPage.Notes {
			resolutions[note.Key] = note
		}
		joined := strings.Join(legalPageTexts(page), "\n")
		notes, _ := launch.InventoryNotes(id)
		for _, note := range notes {
			resolution, ok := resolutions[note.Key]
			if !ok {
				issues = append(issues, fmt.Sprintf("en/%s: note %q is not resolved", id, note.Key))
				continue
			}
			switch resolution.Action {
			case launch.ActionKeep:
				if !strings.Contains(joined, note.Caveat) {
					issues = append(issues, fmt.Sprintf("en/%s: required caveat %q is missing", id, note.Key))
				}
			case launch.ActionReplace:
				if strings.Contains(joined, note.Caveat) {
					issues = append(issues, fmt.Sprintf("en/%s: replaced caveat %q is still published", id, note.Key))
				}
				if !strings.Contains(joined, resolution.Replacement) {
					issues = append(issues, fmt.Sprintf("en/%s: approved replacement %q is missing", id, note.Key))
				}
			default:
				issues = append(issues, fmt.Sprintf("en/%s: note %q has an unsupported action", id, note.Key))
			}
		}
	}
	return issues
}

func sameStringSet(left, right []string) bool {
	leftSet := make(map[string]bool, len(left))
	for _, value := range left {
		leftSet[value] = true
	}
	rightSet := make(map[string]bool, len(right))
	for _, value := range right {
		rightSet[value] = true
	}
	if len(leftSet) != len(rightSet) {
		return false
	}
	for value := range leftSet {
		if !rightSet[value] {
			return false
		}
	}
	return true
}

// temporaryPublicationAuthorized reports whether the exact locale/page/version/date is
// covered by the gate-approved authorization. Presentation labels are hidden only for
// these pages; the internal page and finality records remain provisional.
func (s *Site) temporaryPublicationAuthorized(locale string, page *Page) bool {
	if s == nil || s.temporaryPublication == nil || page == nil {
		return false
	}
	authorized, ok := s.temporaryPublication.FindPage(locale, page.ID)
	if !ok {
		return false
	}
	return authorized.Version == strings.TrimSpace(page.Version) &&
		authorized.EffectiveDate == strings.TrimSpace(page.EffectiveDate)
}

func (s *Site) displayLegalTitle(locale string, page *Page) string {
	title := page.Title
	if s.temporaryPublicationAuthorized(locale, page) {
		title = strings.TrimSuffix(title, " (provisional)")
	}
	return title
}

func (s *Site) displayLegalDescription(locale string, page *Page) string {
	if !s.temporaryPublicationAuthorized(locale, page) {
		return page.Description
	}
	return stripProvisionalDescription(page.Description)
}

// stripProvisionalDescription removes only the provisional/counsel-pending description
// sentences. It keeps any substantive sentence and never touches in-body caveats.
func stripProvisionalDescription(text string) string {
	parts := strings.Split(text, ". ")
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		lower := strings.ToLower(strings.TrimSpace(part))
		if strings.HasPrefix(lower, "provisional ") ||
			strings.Contains(lower, "counsel review is still pending") ||
			strings.Contains(lower, "not final legal or compliance approval") {
			continue
		}
		kept = append(kept, part)
	}
	out := strings.Join(kept, ". ")
	if out != "" && strings.HasSuffix(strings.TrimSpace(text), ".") && !strings.HasSuffix(out, ".") {
		out += "."
	}
	return out
}
