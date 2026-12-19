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
)

// Policy is the notification policy. No default value or period is hard-coded in code or
// SQL: the file supplies every default and the optional credit-expiry reminder lead. The
// only committed file (deploy/phase6f/notifications-policy.provisional.json) is an
// explicitly provisional, not owner/counsel reviewed development fixture; no reviewed or
// production policy is committed.
type Policy struct {
	Version      string
	Defaults     Defaults
	ReminderLead time.Duration
}

type Defaults struct {
	CallOutcomesEmail bool
	CallOutcomesInApp bool
	CreditExpiryEmail bool
	CreditExpiryInApp bool
}

type rawPolicy struct {
	Version  *string `json:"version"`
	Defaults *struct {
		CallOutcomes *struct {
			Email *bool `json:"email"`
			InApp *bool `json:"in_app"`
		} `json:"call_outcomes"`
		CreditExpiry *struct {
			Email *bool `json:"email"`
			InApp *bool `json:"in_app"`
		} `json:"credit_expiry"`
	} `json:"defaults"`
	CreditExpiryReminderLead *string `json:"credit_expiry_reminder_lead,omitempty"`
}

var errInvalidPolicy = errors.New("notifications: invalid policy")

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

// ParsePolicy validates a policy JSON document.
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
	return policy, nil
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
