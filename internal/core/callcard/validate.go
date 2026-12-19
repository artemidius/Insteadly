package callcard

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// Bounded field lengths. The HTTP layer also bounds the raw body; these limits are the
// domain-level contract and are enforced for drafts and assistant proposals alike.
const (
	MaxNameLength       = 200
	MaxReasonLength     = 1000
	MaxExclusionsLength = 1000
	MaxNotesLength      = 2000
	MaxExcludedIDs      = 20
	MaxTimeWindows      = 10
	MaxMessageLength    = 2000
)

var (
	callLanguagePattern = regexp.MustCompile(`^[A-Za-z]{2,3}(-[A-Za-z0-9]{2,8})*$`)
	datePattern         = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
)

// FieldError names the invalid field only. Values are never echoed, so free text from a
// form cannot leak through an error message.
type FieldError struct {
	Field string
}

func (e *FieldError) Error() string { return "invalid field: " + e.Field }

func fieldError(field string) error { return &FieldError{Field: field} }

// Constraints is the server-resolved context for card validation. Practice is present
// only for a specific-practice target and has already passed directory visibility.
type Constraints struct {
	Market         domain.Market
	Specialties    []domain.Specialty
	Practice       *domain.Practice
	MaxCreditSpend int
	Now            time.Time
}

// ValidateCard validates a complete draft or confirm target. The caller has already
// checked ownership and revision; this function checks the card fields.
func ValidateCard(card domain.CallCard, c Constraints) error {
	return validate(card, c, true)
}

// ValidatePartialCard validates only the fields present. It is used for the assistant
// input draft and the assistant's returned proposal; it never requires a complete form.
func ValidatePartialCard(card domain.CallCard, c Constraints) error {
	return validate(card, c, false)
}

func validate(card domain.CallCard, c Constraints, complete bool) error {
	if complete {
		if strings.TrimSpace(card.MarketID) == "" {
			return fieldError("market_id")
		}
		if strings.TrimSpace(card.Locale) == "" {
			return fieldError("locale")
		}
	}
	if strings.TrimSpace(card.MarketID) != "" && card.MarketID != c.Market.ID {
		return fieldError("market_id")
	}

	if err := validateTarget(card.Target, c, complete); err != nil {
		return err
	}
	if err := validateRequester(card.Requester, complete); err != nil {
		return err
	}
	if err := validatePatient(card.Patient, c, complete); err != nil {
		return err
	}
	if complete {
		if strings.TrimSpace(card.Reason) == "" {
			return fieldError("reason")
		}
	}
	if strings.TrimSpace(card.Reason) == "" && !complete {
		// Optional in a partial form.
	} else if len(card.Reason) > MaxReasonLength {
		return fieldError("reason")
	}
	if err := validatePreferences(card.Preferences, card.Target, c, complete); err != nil {
		return err
	}
	return nil
}

func validateTarget(t domain.CallCardTarget, c Constraints, complete bool) error {
	if t.Mode == "" {
		if complete {
			return fieldError("target.mode")
		}
	} else if t.Mode != domain.TargetSpecificPractice && t.Mode != domain.TargetAnySuitable {
		return fieldError("target.mode")
	}
	switch t.Mode {
	case domain.TargetSpecificPractice:
		if complete && (t.PracticeID == nil || *t.PracticeID == "") {
			return fieldError("target.practice_id")
		}
		if t.PracticeID != nil && *t.PracticeID != "" {
			if c.Practice == nil || c.Practice.ID != *t.PracticeID || c.Practice.MarketID != c.Market.ID {
				return fieldError("target.practice_id")
			}
		}
		if t.MaxCreditSpend != 0 && t.MaxCreditSpend != 1 {
			return fieldError("target.max_credit_spend")
		}
		if complete && t.MaxCreditSpend != 1 {
			return fieldError("target.max_credit_spend")
		}
	case domain.TargetAnySuitable:
		if t.PracticeID != nil && *t.PracticeID != "" {
			return fieldError("target.practice_id")
		}
		cap := c.MaxCreditSpend
		if cap < 1 {
			cap = 1
		}
		if complete {
			if t.MaxCreditSpend < 1 || t.MaxCreditSpend > cap {
				return fieldError("target.max_credit_spend")
			}
		} else if t.MaxCreditSpend < 0 || t.MaxCreditSpend > cap {
			return fieldError("target.max_credit_spend")
		}
	}
	if t.SpecialtyCode != nil && strings.TrimSpace(*t.SpecialtyCode) != "" {
		code := strings.TrimSpace(*t.SpecialtyCode)
		active := false
		for _, sp := range c.Specialties {
			if sp.MarketID == c.Market.ID && sp.Active && sp.Code == code {
				active = true
				break
			}
		}
		if !active {
			return fieldError("target.specialty_code")
		}
		if t.Mode == domain.TargetSpecificPractice && c.Practice != nil {
			if !contains(c.Practice.SpecialtyCodes, code) {
				return fieldError("target.specialty_code")
			}
		}
	}
	return nil
}

func validateRequester(r domain.Requester, complete bool) error {
	name := strings.TrimSpace(r.FullName)
	if complete && name == "" {
		return fieldError("requester.full_name")
	}
	if len(r.FullName) > MaxNameLength {
		return fieldError("requester.full_name")
	}
	if r.Relationship == "" {
		if complete {
			return fieldError("requester.relationship")
		}
		return nil
	}
	switch r.Relationship {
	case domain.RelationshipSelf, domain.RelationshipParentGuardian,
		domain.RelationshipCaregiver, domain.RelationshipOtherAuthorized:
	default:
		return fieldError("requester.relationship")
	}
	return nil
}

func validatePatient(p domain.CallCardPatient, c Constraints, complete bool) error {
	name := strings.TrimSpace(p.FullName)
	if complete && name == "" {
		return fieldError("patient.full_name")
	}
	if len(p.FullName) > MaxNameLength {
		return fieldError("patient.full_name")
	}
	if p.DateOfBirth != nil && *p.DateOfBirth != "" {
		dob := *p.DateOfBirth
		if !datePattern.MatchString(dob) {
			return fieldError("patient.date_of_birth")
		}
		parsed, err := time.Parse("2006-01-02", dob)
		if err != nil {
			return fieldError("patient.date_of_birth")
		}
		loc, err := time.LoadLocation(c.Market.Timezone)
		if err != nil {
			loc = time.UTC
		}
		now := c.Now
		if now.IsZero() {
			now = time.Now()
		}
		today := now.In(loc).Format("2006-01-02")
		if parsed.Format("2006-01-02") > today {
			return fieldError("patient.date_of_birth")
		}
	}
	return nil
}

func validatePreferences(p domain.CallCardPreferences, target domain.CallCardTarget, c Constraints, complete bool) error {
	seenDays := map[string]bool{}
	if len(p.PreferredDays) > 7 {
		return fieldError("preferences.preferred_days")
	}
	for _, day := range p.PreferredDays {
		key := strings.ToLower(strings.TrimSpace(day))
		if _, ok := domain.ValidWeekday(key); !ok || seenDays[key] {
			return fieldError("preferences.preferred_days")
		}
		seenDays[key] = true
	}
	if len(p.PreferredTimeWindows) > MaxTimeWindows {
		return fieldError("preferences.preferred_time_windows")
	}
	for _, w := range p.PreferredTimeWindows {
		if !domain.ValidClock(w.Start) || !domain.ValidClock(w.End) || w.Start >= w.End {
			return fieldError("preferences.preferred_time_windows")
		}
	}
	if p.CallLanguage == "" {
		if complete {
			return fieldError("preferences.call_language")
		}
	} else {
		if !callLanguagePattern.MatchString(p.CallLanguage) {
			return fieldError("preferences.call_language")
		}
		allowed := callLanguagesFor(target.Mode, c)
		if !containsFold(allowed, p.CallLanguage) {
			return fieldError("preferences.call_language")
		}
	}
	if len(p.ExcludedPracticeIDs) > MaxExcludedIDs {
		return fieldError("preferences.excluded_practice_ids")
	}
	seenExcluded := map[domain.PracticeID]bool{}
	for _, id := range p.ExcludedPracticeIDs {
		if strings.TrimSpace(string(id)) == "" || seenExcluded[id] {
			return fieldError("preferences.excluded_practice_ids")
		}
		seenExcluded[id] = true
		if target.Mode == domain.TargetSpecificPractice && target.PracticeID != nil && *target.PracticeID == id {
			return fieldError("preferences.excluded_practice_ids")
		}
	}
	if len(p.Exclusions) > MaxExclusionsLength {
		return fieldError("preferences.exclusions")
	}
	if len(p.Notes) > MaxNotesLength {
		return fieldError("preferences.notes")
	}
	return nil
}

func callLanguagesFor(mode domain.TargetMode, c Constraints) []string {
	if mode == domain.TargetSpecificPractice {
		allowed := make([]string, 0, len(c.Market.CallLanguages))
		for _, lang := range c.Market.CallLanguages {
			if c.Practice != nil && containsFold(c.Practice.Languages, lang) {
				allowed = append(allowed, lang)
			}
		}
		return allowed
	}
	return c.Market.CallLanguages
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}

func containsFold(values []string, want string) bool {
	for _, v := range values {
		if strings.EqualFold(strings.TrimSpace(v), strings.TrimSpace(want)) {
			return true
		}
	}
	return false
}

// ValidateProposalFields rejects server-owned fields and practice IDs in an assistant
// proposal. It is the untrusted-output gate before ValidatePartialCard.
func ValidateProposalFields(draft domain.CallCard) error {
	if draft.ID != "" || draft.UserID != "" || draft.Status != "" || draft.Revision != 0 ||
		draft.AuthorizationAttested || len(draft.ConsentSnapshot) > 0 || draft.ConfirmedAt != nil ||
		!draft.CreatedAt.IsZero() || !draft.UpdatedAt.IsZero() {
		return fmt.Errorf("assistant proposal contains server fields")
	}
	if draft.Target.PracticeID != nil && *draft.Target.PracticeID != "" {
		return fmt.Errorf("assistant proposal must not select a practice")
	}
	if len(draft.Preferences.ExcludedPracticeIDs) > 0 {
		return fmt.Errorf("assistant proposal must not contain practice ids")
	}
	if draft.Target.Mode == domain.TargetSpecificPractice {
		return fmt.Errorf("assistant proposal must not select a specific practice")
	}
	return nil
}
