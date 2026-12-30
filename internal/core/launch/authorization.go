// Package launch holds the strict, production-only owner launch authorization for the
// Stage 7F temporary launch. It has no adapter imports and no defaults: the composition
// root supplies an explicit file and the behavior without it remains fail-closed.
package launch

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

const (
	// SchemaVersion is the only authorization document shape understood by this code.
	SchemaVersion = "launch-authorization-v1"
	// EnvironmentProduction is the only environment a launch authorization can cover.
	EnvironmentProduction = "production"
	// ScopeTemporaryCheckoutOnly is the authorized temporary checkout launch scope.
	ScopeTemporaryCheckoutOnly = "temporary-checkout-only"
	// ScopeArrangeCalls is the authorized arrange-calls launch scope. It keeps the
	// temporary checkout/legal publication surface and adds the arrangement flow.
	ScopeArrangeCalls = "arrange-calls"
	// SupportedWithdrawalCalculationVersion is the one deterministic withdrawal
	// calculation the temporary gate may use. It is shared with the final gate.
	SupportedWithdrawalCalculationVersion = "pro-rata-floor-v1"
	// ActionKeep keeps the published in-body caveat; ActionReplace requires the
	// owner/legal replacement text, source and date and removes the old caveat.
	ActionKeep    = "keep"
	ActionReplace = "replace"
)

var (
	// RequiredLaunchLocales is the English-only temporary launch locale set.
	RequiredLaunchLocales = []string{"en"}
	// RequiredMarketIDs is the exact temporary market pin from the plan.
	RequiredMarketIDs = []string{"at-vienna"}
	// RequiredOfferIDs is the exact temporary offer pin from the plan.
	RequiredOfferIDs = []string{"calls-5", "calls-10", "calls-20"}
	// RequiredDeferredControls lists the controls the owner must explicitly accept as
	// deferred for the temporary launch. It is the 7E/security gap list from the plan;
	// the final legal exit itself remains blocked by the shared finality checks.
	RequiredDeferredControls = []string{
		"production_notifications",
		"staffed_support",
		"retention_export_deletion",
		"encrypted_offsite_backups",
		"production_restore_drill",
		"alerting",
		"production_monitoring",
		"ga4_analytics",
		"final_locales",
	}
)

// Authorization is the version-pinned owner record that bridges only the temporary
// publication gate. It never marks content final and never replaces a config gate.
type Authorization struct {
	SchemaVersion    string              `json:"schema_version"`
	Environment      string              `json:"environment"`
	Scope            string              `json:"scope"`
	Owner            string              `json:"owner"`
	AuthorizedAt     string              `json:"authorized_at"`
	CounselReviewed  *bool               `json:"counsel_reviewed"`
	OperatorIdentity OperatorIdentity    `json:"operator_identity"`
	LaunchLocales    []string            `json:"launch_locales"`
	LegalPages       []LegalPage         `json:"legal_pages"`
	MarketIDs        []string            `json:"market_ids"`
	OfferIDs         []string            `json:"offer_ids"`
	Withdrawal       *WithdrawalCoverage `json:"withdrawal"`
	TemporaryCopy    *TemporaryCopy      `json:"temporary_copy"`
	DeferredControls []string            `json:"deferred_controls"`
}

// OperatorIdentity is the current owner-confirmed three-field identity. No other
// registration or tax field is modelled or accepted here.
type OperatorIdentity struct {
	EntityName        string `json:"entity_name"`
	RegisteredAddress string `json:"registered_address"`
	ContactEmail      string `json:"contact_email"`
}

// LegalPage pins one published legal page version and effective date.
type LegalPage struct {
	Locale        string `json:"locale"`
	ID            string `json:"id"`
	Version       string `json:"version"`
	EffectiveDate string `json:"effective_date"`
}

// WithdrawalCoverage is the explicit owner decision about the temporary withdrawal
// path. The section itself is required; covered:false is explicit no-coverage.
type WithdrawalCoverage struct {
	Covered            *bool  `json:"covered"`
	PolicyVersion      string `json:"policy_version,omitempty"`
	TermsVersion       string `json:"terms_version,omitempty"`
	CalculationVersion string `json:"calculation_version,omitempty"`
	WindowDays         int    `json:"withdrawal_window_days,omitempty"`
	CounselReviewed    *bool  `json:"counsel_reviewed,omitempty"`
}

// TemporaryCopy is the page-by-page resolution of the §4.1 note inventory.
type TemporaryCopy struct {
	Pages []TemporaryCopyPage `json:"pages"`
}

// TemporaryCopyPage resolves every inventory note for one legal page. Pages without
// in-body notes still appear with an empty notes list.
type TemporaryCopyPage struct {
	Locale string           `json:"locale"`
	ID     string           `json:"id"`
	Notes  []NoteResolution `json:"notes"`
}

// NoteResolution records either "keep" (the caveat remains published) or "replace"
// (the approved replacement text, its owner/legal source and date).
type NoteResolution struct {
	Key         string `json:"key"`
	Action      string `json:"action"`
	Replacement string `json:"replacement,omitempty"`
	Source      string `json:"source,omitempty"`
	Date        string `json:"date,omitempty"`
}

// LoadAuthorization reads the explicit launch authorization with strict JSON. Unknown
// fields, trailing content, missing files and malformed values fail closed.
func LoadAuthorization(path string) (Authorization, error) {
	if strings.TrimSpace(path) == "" {
		return Authorization{}, errors.New("launch authorization file is required")
	}
	f, err := os.Open(path)
	if err != nil {
		return Authorization{}, fmt.Errorf("launch authorization file: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 256<<10))
	if err != nil {
		return Authorization{}, fmt.Errorf("launch authorization file: %w", err)
	}
	if len(data) == 0 {
		return Authorization{}, errors.New("launch authorization file is empty")
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var authorization Authorization
	if err := dec.Decode(&authorization); err != nil {
		return Authorization{}, fmt.Errorf("launch authorization file: %w", err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return Authorization{}, errors.New("launch authorization file has trailing content")
	}
	normalize(&authorization)
	if err := authorization.Validate(); err != nil {
		return Authorization{}, err
	}
	return authorization, nil
}

func normalize(a *Authorization) {
	a.SchemaVersion = strings.TrimSpace(a.SchemaVersion)
	a.Environment = strings.TrimSpace(a.Environment)
	a.Scope = strings.TrimSpace(a.Scope)
	a.Owner = strings.TrimSpace(a.Owner)
	a.AuthorizedAt = strings.TrimSpace(a.AuthorizedAt)
	a.OperatorIdentity.EntityName = strings.TrimSpace(a.OperatorIdentity.EntityName)
	a.OperatorIdentity.RegisteredAddress = strings.TrimSpace(a.OperatorIdentity.RegisteredAddress)
	a.OperatorIdentity.ContactEmail = strings.TrimSpace(a.OperatorIdentity.ContactEmail)
	a.LaunchLocales = trimStrings(a.LaunchLocales)
	a.MarketIDs = trimStrings(a.MarketIDs)
	a.OfferIDs = trimStrings(a.OfferIDs)
	a.DeferredControls = trimStrings(a.DeferredControls)
	for i := range a.LegalPages {
		a.LegalPages[i].Locale = strings.TrimSpace(a.LegalPages[i].Locale)
		a.LegalPages[i].ID = strings.TrimSpace(a.LegalPages[i].ID)
		a.LegalPages[i].Version = strings.TrimSpace(a.LegalPages[i].Version)
		a.LegalPages[i].EffectiveDate = strings.TrimSpace(a.LegalPages[i].EffectiveDate)
	}
	if a.Withdrawal != nil {
		a.Withdrawal.PolicyVersion = strings.TrimSpace(a.Withdrawal.PolicyVersion)
		a.Withdrawal.TermsVersion = strings.TrimSpace(a.Withdrawal.TermsVersion)
		a.Withdrawal.CalculationVersion = strings.TrimSpace(a.Withdrawal.CalculationVersion)
	}
	if a.TemporaryCopy != nil {
		for i := range a.TemporaryCopy.Pages {
			page := &a.TemporaryCopy.Pages[i]
			page.Locale = strings.TrimSpace(page.Locale)
			page.ID = strings.TrimSpace(page.ID)
			for j := range page.Notes {
				note := &page.Notes[j]
				note.Key = strings.TrimSpace(note.Key)
				note.Action = strings.TrimSpace(note.Action)
				note.Replacement = strings.TrimSpace(note.Replacement)
				note.Source = strings.TrimSpace(note.Source)
				note.Date = strings.TrimSpace(note.Date)
			}
		}
	}
}

func trimStrings(in []string) []string {
	out := make([]string, len(in))
	for i, value := range in {
		out[i] = strings.TrimSpace(value)
	}
	return out
}

// Validate checks the authorization document shape and its internal consistency. The
// content gate separately proves that the named pages and caveats are the published
// ones; this function never reads content or config.
func (a Authorization) Validate() error {
	if a.SchemaVersion != SchemaVersion {
		return fmt.Errorf("launch authorization: unsupported schema_version %q", a.SchemaVersion)
	}
	if a.Environment != EnvironmentProduction {
		return fmt.Errorf("launch authorization: environment must be %q", EnvironmentProduction)
	}
	switch a.Scope {
	case ScopeTemporaryCheckoutOnly, ScopeArrangeCalls:
	default:
		return fmt.Errorf("launch authorization: scope must be one of %q or %q", ScopeTemporaryCheckoutOnly, ScopeArrangeCalls)
	}
	if strings.TrimSpace(a.Owner) == "" {
		return errors.New("launch authorization: owner is required")
	}
	if _, err := time.Parse(time.RFC3339, strings.TrimSpace(a.AuthorizedAt)); err != nil {
		return errors.New("launch authorization: authorized_at must be an RFC3339 instant")
	}
	if a.CounselReviewed == nil {
		return errors.New("launch authorization: counsel_reviewed is required")
	}
	if *a.CounselReviewed {
		return errors.New("launch authorization: counsel_reviewed must be false; temporary launch is not counsel approval")
	}
	if err := validateOperatorIdentity(a.OperatorIdentity); err != nil {
		return err
	}
	if err := requireExactSet("launch_locales", a.LaunchLocales, RequiredLaunchLocales); err != nil {
		return err
	}
	pages, err := validateLegalPages(a.LegalPages)
	if err != nil {
		return err
	}
	if err := requireExactSet("market_ids", a.MarketIDs, RequiredMarketIDs); err != nil {
		return err
	}
	if err := requireExactSet("offer_ids", a.OfferIDs, RequiredOfferIDs); err != nil {
		return err
	}
	if a.Withdrawal == nil {
		return errors.New("launch authorization: withdrawal section is required; use covered:false when not covered")
	}
	if err := a.Withdrawal.validate(pages); err != nil {
		return err
	}
	if a.TemporaryCopy == nil {
		return errors.New("launch authorization: temporary_copy section is required")
	}
	if err := a.TemporaryCopy.validate(a.LegalPages); err != nil {
		return err
	}
	if err := requireExactSet("deferred_controls", a.DeferredControls, RequiredDeferredControls); err != nil {
		return err
	}
	return nil
}

func validateOperatorIdentity(identity OperatorIdentity) error {
	for _, field := range []struct {
		name  string
		value string
	}{
		{"entity_name", identity.EntityName},
		{"registered_address", identity.RegisteredAddress},
		{"contact_email", identity.ContactEmail},
	} {
		value := strings.TrimSpace(field.value)
		if value == "" {
			return fmt.Errorf("launch authorization: operator_identity.%s is required", field.name)
		}
		if strings.ContainsAny(value, "[]{}") {
			return fmt.Errorf("launch authorization: operator_identity.%s contains an unresolved placeholder", field.name)
		}
		if strings.Contains(strings.ToLower(value), "to be provided") ||
			strings.Contains(strings.ToLower(value), "to be confirmed") ||
			strings.Contains(strings.ToLower(value), "placeholder") {
			return fmt.Errorf("launch authorization: operator_identity.%s contains an unresolved placeholder", field.name)
		}
	}
	return nil
}

func validateLegalPages(input []LegalPage) (map[string]LegalPage, error) {
	if len(input) == 0 {
		return nil, errors.New("launch authorization: legal_pages must list every legal page")
	}
	byID := make(map[string]LegalPage, len(input))
	for _, page := range input {
		if page.Locale != "en" {
			return nil, fmt.Errorf("launch authorization: unsupported legal page locale %q", page.Locale)
		}
		if _, ok := InventoryPages[page.ID]; !ok {
			return nil, fmt.Errorf("launch authorization: extra legal page %q is not in the inventory", page.ID)
		}
		if _, duplicate := byID[page.ID]; duplicate {
			return nil, fmt.Errorf("launch authorization: duplicate legal page %q", page.ID)
		}
		if strings.TrimSpace(page.Version) == "" {
			return nil, fmt.Errorf("launch authorization: legal page %q requires a version", page.ID)
		}
		if strings.HasPrefix(page.Version, "phase7-final-") {
			return nil, fmt.Errorf("launch authorization: legal page %q must not claim a final version", page.ID)
		}
		if _, err := time.Parse("2006-01-02", page.EffectiveDate); err != nil {
			return nil, fmt.Errorf("launch authorization: legal page %q effective_date must be YYYY-MM-DD", page.ID)
		}
		byID[page.ID] = page
	}
	for _, id := range InventoryPageIDs() {
		if _, ok := byID[id]; !ok {
			return nil, fmt.Errorf("launch authorization: legal_pages is missing %q", id)
		}
	}
	return byID, nil
}

func (w *WithdrawalCoverage) validate(pages map[string]LegalPage) error {
	if w.Covered == nil {
		return errors.New("launch authorization: withdrawal.covered is required")
	}
	if !*w.Covered {
		if strings.TrimSpace(w.PolicyVersion) != "" || strings.TrimSpace(w.TermsVersion) != "" ||
			strings.TrimSpace(w.CalculationVersion) != "" || w.WindowDays != 0 || w.CounselReviewed != nil {
			return errors.New("launch authorization: withdrawal coverage is false but carries coverage fields")
		}
		return nil
	}
	if w.CounselReviewed == nil {
		return errors.New("launch authorization: withdrawal.counsel_reviewed is required")
	}
	if *w.CounselReviewed {
		return errors.New("launch authorization: withdrawal.counsel_reviewed must be false")
	}
	if strings.TrimSpace(w.PolicyVersion) == "" || strings.TrimSpace(w.TermsVersion) == "" {
		return errors.New("launch authorization: withdrawal requires policy_version and terms_version")
	}
	if w.CalculationVersion != SupportedWithdrawalCalculationVersion {
		return fmt.Errorf("launch authorization: withdrawal.calculation_version must be %q", SupportedWithdrawalCalculationVersion)
	}
	if w.WindowDays <= 0 {
		return errors.New("launch authorization: withdrawal.withdrawal_window_days must be positive")
	}
	policy, ok := pages["refund-and-withdrawal"]
	if !ok || policy.Version != w.PolicyVersion {
		return errors.New("launch authorization: withdrawal.policy_version does not match the authorized refund-and-withdrawal page")
	}
	terms, ok := pages["terms"]
	if !ok || terms.Version != w.TermsVersion {
		return errors.New("launch authorization: withdrawal.terms_version does not match the authorized terms page")
	}
	return nil
}

func (t *TemporaryCopy) validate(pages []LegalPage) error {
	authorizedPages := make(map[string]LegalPage, len(pages))
	for _, page := range pages {
		authorizedPages[page.Locale+"/"+page.ID] = page
	}
	resolvedPages := make(map[string]TemporaryCopyPage, len(t.Pages))
	for _, page := range t.Pages {
		key := page.Locale + "/" + page.ID
		if _, ok := authorizedPages[key]; !ok {
			return fmt.Errorf("launch authorization: temporary_copy contains unauthorized page %s", key)
		}
		if _, duplicate := resolvedPages[key]; duplicate {
			return fmt.Errorf("launch authorization: duplicate temporary_copy page %s", key)
		}
		resolvedPages[key] = page
	}
	for key := range authorizedPages {
		if _, ok := resolvedPages[key]; !ok {
			return fmt.Errorf("launch authorization: temporary_copy is missing page %s", key)
		}
	}
	for _, page := range t.Pages {
		if page.Locale != "en" {
			return fmt.Errorf("launch authorization: temporary_copy page %s has an unsupported locale", page.ID)
		}
		inventory, ok := InventoryNotes(page.ID)
		if !ok {
			return fmt.Errorf("launch authorization: temporary_copy page %q is not in the note inventory", page.ID)
		}
		expected := make(map[string]InventoryNote, len(inventory))
		for _, note := range inventory {
			expected[note.Key] = note
		}
		resolved := make(map[string]NoteResolution, len(page.Notes))
		for _, note := range page.Notes {
			if _, ok := expected[note.Key]; !ok {
				return fmt.Errorf("launch authorization: temporary_copy page %q has an unknown note %q", page.ID, note.Key)
			}
			if _, duplicate := resolved[note.Key]; duplicate {
				return fmt.Errorf("launch authorization: temporary_copy page %q has a duplicate note %q", page.ID, note.Key)
			}
			resolved[note.Key] = note
		}
		for _, note := range inventory {
			resolution, ok := resolved[note.Key]
			if !ok {
				return fmt.Errorf("launch authorization: temporary_copy page %q is missing note %q", page.ID, note.Key)
			}
			if note.Requirement == ReplaceRequired && resolution.Action != ActionReplace {
				return fmt.Errorf("launch authorization: note %q on %q must be replaced with owner/legal text", note.Key, page.ID)
			}
			switch resolution.Action {
			case ActionKeep:
				if resolution.Replacement != "" || resolution.Source != "" || resolution.Date != "" {
					return fmt.Errorf("launch authorization: kept note %q on %q must not carry replacement fields", note.Key, page.ID)
				}
			case ActionReplace:
				if strings.TrimSpace(resolution.Replacement) == "" {
					return fmt.Errorf("launch authorization: replaced note %q on %q requires replacement text", note.Key, page.ID)
				}
				if strings.TrimSpace(resolution.Source) == "" {
					return fmt.Errorf("launch authorization: replaced note %q on %q requires an owner/legal source", note.Key, page.ID)
				}
				if _, err := time.Parse("2006-01-02", resolution.Date); err != nil {
					return fmt.Errorf("launch authorization: replaced note %q on %q requires a YYYY-MM-DD date", note.Key, page.ID)
				}
				if resolution.Replacement == note.Caveat {
					return fmt.Errorf("launch authorization: replaced note %q on %q repeats the caveat it replaces", note.Key, page.ID)
				}
			default:
				return fmt.Errorf("launch authorization: note %q on %q has unsupported action %q", note.Key, page.ID, resolution.Action)
			}
		}
	}
	return nil
}

func requireExactSet(name string, got, want []string) error {
	gotSet := make(map[string]bool, len(got))
	for _, value := range got {
		value = strings.TrimSpace(value)
		if value == "" {
			return fmt.Errorf("launch authorization: %s contains an empty value", name)
		}
		if gotSet[value] {
			return fmt.Errorf("launch authorization: %s contains duplicate %q", name, value)
		}
		gotSet[value] = true
	}
	wantSet := make(map[string]bool, len(want))
	for _, value := range want {
		wantSet[value] = true
		if !gotSet[value] {
			return fmt.Errorf("launch authorization: %s is missing %q", name, value)
		}
	}
	for value := range gotSet {
		if !wantSet[value] {
			return fmt.Errorf("launch authorization: %s contains unauthorized %q", name, value)
		}
	}
	return nil
}

// CheckoutOnly reports the temporary checkout-only scope.
func (a Authorization) CheckoutOnly() bool {
	return a.Scope == ScopeTemporaryCheckoutOnly
}

// ArrangeCalls reports the arrange-calls scope.
func (a Authorization) ArrangeCalls() bool {
	return a.Scope == ScopeArrangeCalls
}

// FindPage returns the authorized page for a locale and ID.
func (a Authorization) FindPage(locale, id string) (LegalPage, bool) {
	for _, page := range a.LegalPages {
		if page.Locale == locale && page.ID == id {
			return page, true
		}
	}
	return LegalPage{}, false
}

// CoverageForPage returns the note resolutions for one page.
func (t TemporaryCopy) CoverageForPage(locale, id string) (TemporaryCopyPage, bool) {
	if t.Pages == nil {
		return TemporaryCopyPage{}, false
	}
	for _, page := range t.Pages {
		if page.Locale == locale && page.ID == id {
			return page, true
		}
	}
	return TemporaryCopyPage{}, false
}
