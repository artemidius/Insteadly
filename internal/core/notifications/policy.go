package notifications

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// Classification is the owner/counsel-supplied role of a notification category. The
// code never decides that a category is transactional or unsubscribable on its own:
// production policies must name a classification for every category.
type Classification string

const (
	// OptionalService is preference-controlled and may be unsubscribed from.
	OptionalService Classification = "optional_service"
	// RequiredConfirmation is a fixed approved confirmation category.
	RequiredConfirmation Classification = "required_confirmation"
)

// Category is the approved per-category classification, template version and channel
// defaults. A category that is absent from an extended policy is not enabled.
type Category struct {
	Classification  Classification
	TemplateVersion string
	Email           bool
	InApp           bool
}

// Template is the approved email wording. It is supplied only by an owner/counsel
// artifact; production code contains no default final copy.
type Template struct {
	Version string
	Subject string
	Text    string
}

// Policy is the notification policy. No default value or period is hard-coded in code or
// SQL: the file supplies every default and the optional credit-expiry reminder lead. The
// only committed file (deploy/phase6f/notifications-policy.provisional.json) is an
// explicitly provisional, not owner/counsel reviewed development fixture; no reviewed or
// production policy is committed.
type Policy struct {
	Version                    string
	TemplatesVersion           string
	ConfirmationCatalogVersion string
	Defaults                   Defaults
	ReminderLead               time.Duration
	Categories                 map[domain.NotificationKind]Category
	Templates                  map[domain.NotificationKind]Template
	// Confirmations is the validated approved confirmation catalog. A nil slice means
	// the legacy development/test shape; an empty non-nil slice is a versioned catalog
	// that approves no confirmation triggers.
	Confirmations []Confirmation
}

// Confirmation trigger names are fixed by the implemented withdrawal state source.
const (
	ConfirmationTriggerWithdrawalReceived = "withdrawal_received"
	ConfirmationTriggerWithdrawalStatus   = "withdrawal_status"
)

// Confirmation is one approved catalog entry: a fixed trigger, optional terminal
// status, the approved category/template to use, and the minimum delay after the
// committed occurrence before the confirmation may be enqueued.
type Confirmation struct {
	Trigger string
	Status  string
	Kind    domain.NotificationKind
	Delay   time.Duration
}

type Defaults struct {
	CallOutcomesEmail bool
	CallOutcomesInApp bool
	CreditExpiryEmail bool
	CreditExpiryInApp bool
}

type rawPolicy struct {
	Version                    *string `json:"version"`
	TemplatesVersion           *string `json:"templates_version,omitempty"`
	ConfirmationCatalogVersion *string `json:"confirmation_catalog_version,omitempty"`
	Defaults                   *struct {
		CallOutcomes *struct {
			Email *bool `json:"email"`
			InApp *bool `json:"in_app"`
		} `json:"call_outcomes"`
		CreditExpiry *struct {
			Email *bool `json:"email"`
			InApp *bool `json:"in_app"`
		} `json:"credit_expiry"`
	} `json:"defaults"`
	CreditExpiryReminderLead *string                 `json:"credit_expiry_reminder_lead,omitempty"`
	Categories               map[string]rawCategory  `json:"categories,omitempty"`
	Templates                map[string]rawTemplate  `json:"templates,omitempty"`
	ConfirmationCatalog      *rawConfirmationCatalog `json:"confirmation_catalog,omitempty"`
}

type rawConfirmationCatalog struct {
	Version       *string            `json:"version"`
	Confirmations *[]rawConfirmation `json:"confirmations"`
}

type rawConfirmation struct {
	Trigger *string `json:"trigger"`
	Status  *string `json:"status,omitempty"`
	Kind    *string `json:"kind"`
	Delay   *string `json:"delay,omitempty"`
}

type rawCategory struct {
	Classification  *string `json:"classification"`
	TemplateVersion *string `json:"template_version"`
	ChannelDefaults *struct {
		Email *bool `json:"email"`
		InApp *bool `json:"in_app"`
	} `json:"channel_defaults"`
}

type rawTemplate struct {
	Version *string `json:"version"`
	Subject *string `json:"subject"`
	Text    *string `json:"text"`
}

var errInvalidPolicy = errors.New("notifications: invalid policy")

// knownKinds is the fixed implemented event set. A policy may omit a confirmation
// category to keep that trigger disabled, but may not name an unknown category.
var knownKinds = []domain.NotificationKind{
	domain.NotificationCallOutcome,
	domain.NotificationCreditExpiring,
	domain.NotificationCreditExpired,
	domain.NotificationWithdrawalReceived,
	domain.NotificationWithdrawalStatus,
	domain.NotificationWithdrawalRefunded,
	domain.NotificationWithdrawalRejected,
	domain.NotificationWithdrawalClosedNoRefund,
}

// NotificationKinds returns a copy of the fixed implemented event set.
func NotificationKinds() []domain.NotificationKind {
	return append([]domain.NotificationKind(nil), knownKinds...)
}

func isKnownKind(kind domain.NotificationKind) bool {
	for _, k := range knownKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// LoadPolicy reads and validates the policy file. Missing/invalid/unknown shapes fail
// closed. No reviewed or production policy file is committed to the repository; the
// Stage 6F development fixture is provisional and not owner/counsel reviewed.
func LoadPolicy(path string) (Policy, error) {
	if strings.TrimSpace(path) == "" {
		return Policy{}, fmt.Errorf("%w: policy file is required", errInvalidPolicy)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Policy{}, fmt.Errorf("%w: read policy", errInvalidPolicy)
	}
	return ParsePolicy(data)
}

// ParsePolicy validates a policy JSON document. The legacy defaults shape remains valid
// for development/test fixtures; the versioned categories/templates shape is required
// before the production gate can open.
func ParsePolicy(data []byte) (Policy, error) {
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	var raw rawPolicy
	if err := dec.Decode(&raw); err != nil {
		return Policy{}, fmt.Errorf("%w: malformed JSON", errInvalidPolicy)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return Policy{}, fmt.Errorf("%w: trailing content", errInvalidPolicy)
	}
	if raw.Version == nil || strings.TrimSpace(*raw.Version) == "" {
		return Policy{}, fmt.Errorf("%w: version is required", errInvalidPolicy)
	}
	if raw.Defaults == nil || raw.Defaults.CallOutcomes == nil || raw.Defaults.CreditExpiry == nil ||
		raw.Defaults.CallOutcomes.Email == nil || raw.Defaults.CallOutcomes.InApp == nil ||
		raw.Defaults.CreditExpiry.Email == nil || raw.Defaults.CreditExpiry.InApp == nil {
		return Policy{}, fmt.Errorf("%w: defaults for every category/channel are required", errInvalidPolicy)
	}
	policy := Policy{
		Version: strings.TrimSpace(*raw.Version),
		Defaults: Defaults{
			CallOutcomesEmail: *raw.Defaults.CallOutcomes.Email,
			CallOutcomesInApp: *raw.Defaults.CallOutcomes.InApp,
			CreditExpiryEmail: *raw.Defaults.CreditExpiry.Email,
			CreditExpiryInApp: *raw.Defaults.CreditExpiry.InApp,
		},
	}
	if raw.CreditExpiryReminderLead != nil && strings.TrimSpace(*raw.CreditExpiryReminderLead) != "" {
		lead, err := parseISODuration(strings.TrimSpace(*raw.CreditExpiryReminderLead))
		if err != nil || lead < 0 {
			return Policy{}, fmt.Errorf("%w: credit_expiry_reminder_lead must be an ISO-8601 duration", errInvalidPolicy)
		}
		policy.ReminderLead = lead
	}
	if raw.TemplatesVersion != nil {
		policy.TemplatesVersion = strings.TrimSpace(*raw.TemplatesVersion)
	}
	if raw.ConfirmationCatalogVersion != nil {
		policy.ConfirmationCatalogVersion = strings.TrimSpace(*raw.ConfirmationCatalogVersion)
	}
	extended := raw.Categories != nil || raw.Templates != nil || raw.TemplatesVersion != nil ||
		raw.ConfirmationCatalogVersion != nil || raw.ConfirmationCatalog != nil
	if !extended {
		return policy, nil
	}
	if raw.Categories == nil || raw.Templates == nil {
		return Policy{}, fmt.Errorf("%w: categories and templates are required in a versioned policy", errInvalidPolicy)
	}
	if raw.ConfirmationCatalog == nil {
		return Policy{}, fmt.Errorf("%w: confirmation_catalog is required in a versioned policy", errInvalidPolicy)
	}
	if policy.TemplatesVersion == "" {
		return Policy{}, fmt.Errorf("%w: templates_version is required in a versioned policy", errInvalidPolicy)
	}
	if policy.ConfirmationCatalogVersion == "" {
		return Policy{}, fmt.Errorf("%w: confirmation_catalog_version is required in a versioned policy", errInvalidPolicy)
	}
	for _, legacy := range []domain.NotificationKind{
		domain.NotificationCallOutcome, domain.NotificationCreditExpiring, domain.NotificationCreditExpired,
	} {
		if _, ok := raw.Categories[string(legacy)]; !ok {
			return Policy{}, fmt.Errorf("%w: category %s is required in a versioned policy", errInvalidPolicy, legacy)
		}
	}
	policy.Categories = make(map[domain.NotificationKind]Category, len(raw.Categories))
	for name, rawCategory := range raw.Categories {
		kind := domain.NotificationKind(name)
		if !isKnownKind(kind) {
			return Policy{}, fmt.Errorf("%w: unknown category %q", errInvalidPolicy, name)
		}
		if rawCategory.Classification == nil || rawCategory.TemplateVersion == nil || rawCategory.ChannelDefaults == nil ||
			rawCategory.ChannelDefaults.Email == nil || rawCategory.ChannelDefaults.InApp == nil {
			return Policy{}, fmt.Errorf("%w: category %s requires classification, template_version and channel_defaults", errInvalidPolicy, name)
		}
		classification := Classification(strings.TrimSpace(*rawCategory.Classification))
		if classification != OptionalService && classification != RequiredConfirmation {
			return Policy{}, fmt.Errorf("%w: category %s has unknown classification %q", errInvalidPolicy, name, *rawCategory.Classification)
		}
		if strings.TrimSpace(*rawCategory.TemplateVersion) == "" {
			return Policy{}, fmt.Errorf("%w: category %s template_version is required", errInvalidPolicy, name)
		}
		policy.Categories[kind] = Category{
			Classification:  classification,
			TemplateVersion: strings.TrimSpace(*rawCategory.TemplateVersion),
			Email:           *rawCategory.ChannelDefaults.Email,
			InApp:           *rawCategory.ChannelDefaults.InApp,
		}
	}
	policy.Templates = make(map[domain.NotificationKind]Template, len(raw.Templates))
	for name, rawTemplate := range raw.Templates {
		kind := domain.NotificationKind(name)
		if !isKnownKind(kind) {
			return Policy{}, fmt.Errorf("%w: unknown template category %q", errInvalidPolicy, name)
		}
		category, ok := policy.Categories[kind]
		if !ok {
			return Policy{}, fmt.Errorf("%w: template %s has no category", errInvalidPolicy, name)
		}
		if rawTemplate.Version == nil || rawTemplate.Subject == nil || rawTemplate.Text == nil {
			return Policy{}, fmt.Errorf("%w: template %s requires version, subject and text", errInvalidPolicy, name)
		}
		version := strings.TrimSpace(*rawTemplate.Version)
		if version == "" || version != category.TemplateVersion {
			return Policy{}, fmt.Errorf("%w: template %s version does not match its category", errInvalidPolicy, name)
		}
		subject := strings.TrimSpace(*rawTemplate.Subject)
		text := *rawTemplate.Text
		if subject == "" || strings.TrimSpace(text) == "" {
			return Policy{}, fmt.Errorf("%w: template %s subject and text are required", errInvalidPolicy, name)
		}
		if hasControl(subject, false) {
			return Policy{}, fmt.Errorf("%w: template %s subject contains control characters", errInvalidPolicy, name)
		}
		if hasControl(text, true) {
			return Policy{}, fmt.Errorf("%w: template %s text contains invalid control characters", errInvalidPolicy, name)
		}
		if err := validateTemplatePlaceholders(text); err != nil {
			return Policy{}, fmt.Errorf("%w: template %s %v", errInvalidPolicy, name, err)
		}
		if category.Classification == OptionalService && !strings.Contains(text, "{{unsubscribe_url}}") {
			return Policy{}, fmt.Errorf("%w: optional template %s must include {{unsubscribe_url}}", errInvalidPolicy, name)
		}
		if category.Classification == RequiredConfirmation && strings.Contains(text, "{{unsubscribe_url}}") {
			return Policy{}, fmt.Errorf("%w: required template %s must not include an unsubscribe link", errInvalidPolicy, name)
		}
		policy.Templates[kind] = Template{Version: version, Subject: subject, Text: text}
	}
	for kind := range policy.Categories {
		if _, ok := policy.Templates[kind]; !ok {
			return Policy{}, fmt.Errorf("%w: template for category %s is required", errInvalidPolicy, kind)
		}
	}
	catalog := raw.ConfirmationCatalog
	if catalog.Version == nil || strings.TrimSpace(*catalog.Version) == "" ||
		strings.TrimSpace(*catalog.Version) != policy.ConfirmationCatalogVersion {
		return Policy{}, fmt.Errorf("%w: confirmation_catalog.version must match confirmation_catalog_version", errInvalidPolicy)
	}
	if catalog.Confirmations == nil {
		return Policy{}, fmt.Errorf("%w: confirmation_catalog.confirmations is required", errInvalidPolicy)
	}
	policy.Confirmations = make([]Confirmation, 0, len(*catalog.Confirmations))
	for _, rawEntry := range *catalog.Confirmations {
		if rawEntry.Trigger == nil || rawEntry.Kind == nil {
			return Policy{}, fmt.Errorf("%w: confirmation entry requires trigger and kind", errInvalidPolicy)
		}
		entry := Confirmation{
			Trigger: strings.TrimSpace(*rawEntry.Trigger),
			Kind:    domain.NotificationKind(strings.TrimSpace(*rawEntry.Kind)),
		}
		if rawEntry.Status != nil {
			entry.Status = strings.TrimSpace(*rawEntry.Status)
		}
		if rawEntry.Delay != nil && strings.TrimSpace(*rawEntry.Delay) != "" {
			delay, err := parseISODuration(strings.TrimSpace(*rawEntry.Delay))
			if err != nil || delay < 0 {
				return Policy{}, fmt.Errorf("%w: confirmation delay must be an ISO-8601 duration", errInvalidPolicy)
			}
			entry.Delay = delay
		}
		policy.Confirmations = append(policy.Confirmations, entry)
	}
	if err := policy.ValidateConfirmations(); err != nil {
		return Policy{}, err
	}
	return policy, nil
}

// ValidateConfirmations validates the approved confirmation catalog against the fixed
// implemented triggers, allowed status-specific categories and the policy's own
// categories/templates. Trigger selection, status selection, timing and copy therefore
// all come from the approved artifact instead of being hardcoded to every terminal
// status.
func (p Policy) ValidateConfirmations() error {
	seen := map[string]bool{}
	var statusDelay *time.Duration
	for _, entry := range p.Confirmations {
		key := entry.Trigger + ":" + entry.Status
		if seen[key] {
			return fmt.Errorf("%w: duplicate confirmation trigger %s", errInvalidPolicy, key)
		}
		seen[key] = true
		switch entry.Trigger {
		case ConfirmationTriggerWithdrawalReceived:
			if entry.Status != "" {
				return fmt.Errorf("%w: %s does not take a status", errInvalidPolicy, entry.Trigger)
			}
			if entry.Kind != domain.NotificationWithdrawalReceived {
				return fmt.Errorf("%w: %s must use kind withdrawal_received", errInvalidPolicy, entry.Trigger)
			}
		case ConfirmationTriggerWithdrawalStatus:
			allowedKind := domain.NotificationWithdrawalStatus
			switch domain.WithdrawalStatus(entry.Status) {
			case domain.WithdrawalRefunded:
				allowedKind = domain.NotificationWithdrawalRefunded
			case domain.WithdrawalRejected:
				allowedKind = domain.NotificationWithdrawalRejected
			case domain.WithdrawalClosedNoRefund:
				allowedKind = domain.NotificationWithdrawalClosedNoRefund
			default:
				return fmt.Errorf("%w: withdrawal_status entry has unknown status %q", errInvalidPolicy, entry.Status)
			}
			if entry.Kind != domain.NotificationWithdrawalStatus && entry.Kind != allowedKind {
				return fmt.Errorf("%w: withdrawal_status %s must use kind %s or withdrawal_status", errInvalidPolicy, entry.Status, allowedKind)
			}
			// The status source has one ordered cursor. Status-specific delays would let
			// a later shorter-delay status be blocked by an earlier longer-delay fact, so
			// every approved status shares one delay (status-specific kind/copy remains).
			if statusDelay == nil {
				delay := entry.Delay
				statusDelay = &delay
			} else if *statusDelay != entry.Delay {
				return fmt.Errorf("%w: withdrawal_status confirmations must share one delay", errInvalidPolicy)
			}
		default:
			return fmt.Errorf("%w: unknown confirmation trigger %q", errInvalidPolicy, entry.Trigger)
		}
		if entry.Delay < 0 {
			return fmt.Errorf("%w: confirmation delay must not be negative", errInvalidPolicy)
		}
		if _, ok := p.Categories[entry.Kind]; !ok {
			return fmt.Errorf("%w: confirmation trigger %s requires an approved category and template for %s", errInvalidPolicy, entry.Trigger, entry.Kind)
		}
		if _, ok := p.Templates[entry.Kind]; !ok {
			return fmt.Errorf("%w: confirmation trigger %s requires an approved template for %s", errInvalidPolicy, entry.Trigger, entry.Kind)
		}
	}
	return nil
}

// ConfirmationFor returns the approved catalog entry for a trigger/status. An empty
// status matches the receipt trigger; terminal statuses require an exact entry.
func (p Policy) ConfirmationFor(trigger, status string) (Confirmation, bool) {
	for _, entry := range p.Confirmations {
		if entry.Trigger == trigger && entry.Status == status {
			return entry, true
		}
	}
	return Confirmation{}, false
}

// HasConfirmationTrigger reports whether the approved catalog enables a trigger.
func (p Policy) HasConfirmationTrigger(trigger string) bool {
	for _, entry := range p.Confirmations {
		if entry.Trigger == trigger {
			return true
		}
	}
	return false
}

func hasControl(value string, allowWhitespace bool) bool {
	for _, r := range value {
		if allowWhitespace && (r == '\n' || r == '\r' || r == '\t') {
			continue
		}
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

var templatePlaceholderPattern = regexp.MustCompile(`\{\{[^}]*\}\}`)

// validateTemplatePlaceholders allows only the fixed server variables. Approved wording
// may not inject arbitrary identifiers or content.
func validateTemplatePlaceholders(text string) error {
	for _, placeholder := range templatePlaceholderPattern.FindAllString(text, -1) {
		if placeholder != "{{unsubscribe_url}}" && placeholder != "{{app_origin}}" {
			return fmt.Errorf("has unknown placeholder %s", placeholder)
		}
	}
	if strings.Contains(text, "{{") && !strings.Contains(text, "}}") {
		return errors.New("has an unterminated placeholder")
	}
	return nil
}

// Category returns the approved category. In the legacy development/test shape the
// three original categories keep their previous optional-service behavior. An absent
// category in a versioned policy is disabled.
func (p Policy) Category(kind domain.NotificationKind) (Category, bool) {
	if len(p.Categories) > 0 {
		category, ok := p.Categories[kind]
		return category, ok
	}
	switch kind {
	case domain.NotificationCallOutcome:
		return Category{
			Classification: OptionalService, TemplateVersion: "legacy",
			Email: p.Defaults.CallOutcomesEmail, InApp: p.Defaults.CallOutcomesInApp,
		}, true
	case domain.NotificationCreditExpiring, domain.NotificationCreditExpired:
		return Category{
			Classification: OptionalService, TemplateVersion: "legacy",
			Email: p.Defaults.CreditExpiryEmail, InApp: p.Defaults.CreditExpiryInApp,
		}, true
	default:
		return Category{}, false
	}
}

// Template returns the approved template for a category. Legacy development/test
// policies use the fixed non-production server templates.
func (p Policy) Template(kind domain.NotificationKind) (Template, bool) {
	if len(p.Templates) > 0 {
		template, ok := p.Templates[kind]
		return template, ok
	}
	subject, text, ok := messageFor(kind, "{{app_origin}}")
	if !ok {
		return Template{}, false
	}
	return Template{Version: "legacy", Subject: subject, Text: text}, true
}

// Versioned reports whether the policy has the owner-approved versioned shape required
// for the production gate.
func (p Policy) Versioned() bool {
	return p.TemplatesVersion != "" && p.ConfirmationCatalogVersion != "" &&
		len(p.Categories) > 0 && len(p.Templates) > 0 && p.Confirmations != nil
}

var isoDurationPattern = regexp.MustCompile(`^P(?:(\d+)W)?(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$`)

// parseISODuration supports the reviewed day/hour/minute/second subset (for example
// P3D, PT24H, P1DT12H). It is used only for policy/configuration values.
func parseISODuration(value string) (time.Duration, error) {
	if value == "" {
		return 0, nil
	}
	m := isoDurationPattern.FindStringSubmatch(value)
	if m == nil {
		return 0, errors.New("invalid ISO-8601 duration")
	}
	units := []time.Duration{7 * 24 * time.Hour, 24 * time.Hour, time.Hour, time.Minute, time.Second}
	var total time.Duration
	any := false
	for i, raw := range m[1:] {
		if raw == "" {
			continue
		}
		any = true
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n < 0 {
			return 0, errors.New("invalid ISO-8601 duration")
		}
		total += time.Duration(n) * units[i]
	}
	if !any {
		return 0, errors.New("invalid ISO-8601 duration")
	}
	return total, nil
}
