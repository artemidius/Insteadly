// Package dataprivacy owns the Stage 5B fail-closed retention policy, holds, bounded
// retention/account-deletion jobs and the synchronous owner export. No legal or
// retention period is defined here: every period comes from a policy file. The only
// committed artifact is a clearly provisional, not-owner-reviewed export-enabling file
// (deploy/phase6c/retention-policy.provisional.json); the reviewed retention policy
// remains an owner/counsel gate.
package dataprivacy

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

// Policy is the reviewed owner/counsel policy. It carries no secrets.
type Policy struct {
	Version   string
	Retention RetentionPolicy
	Export    ExportPolicy
}

// RetentionPolicy is the parsed retention schedule. Durations come only from the file.
type RetentionPolicy struct {
	CallHealth                 time.Duration
	Notifications              time.Duration
	EmailSuppressions          time.Duration
	LegalAcceptances           time.Duration
	LegalAcceptancesOnDeletion string // retain | delete
	DataRightsRecords          time.Duration
	SupportRequestsRetain      bool
	SupportAuditRetain         bool
	FinancialPurge             bool
}

// ExportPolicy holds the explicit legal-review choices for export scope. Both values
// must be present in the reviewed file; the code has no defaults.
type ExportPolicy struct {
	IncludeSupportAuditSummaries bool
	IncludeSupportRequests       bool
	IncludeThirdPartySpeech      bool
}

var errInvalidPolicy = errors.New("dataprivacy: invalid policy")

type rawPolicy struct {
	Version   *string          `json:"version"`
	Retention *rawRetention    `json:"retention"`
	Export    *rawExportPolicy `json:"export"`
}

type rawRetention struct {
	TranscriptSegments *rawMode      `json:"transcript_segments"`
	CallHealth         *rawPeriod    `json:"call_health"`
	Notifications      *rawPeriod    `json:"notifications"`
	EmailSuppressions  *rawPeriod    `json:"email_suppressions"`
	LegalAcceptances   *rawLegal     `json:"legal_acceptances"`
	DataRightsRecords  *rawPeriod    `json:"data_rights_records"`
	SupportRequests    *rawRetain    `json:"support_request"`
	SupportAudit       *rawRetain    `json:"support_audit"`
	FinancialRecords   *rawFinancial `json:"financial_records"`
}

type rawMode struct {
	Mode *string `json:"mode"`
}

type rawPeriod struct {
	Period *string `json:"period"`
}

type rawLegal struct {
	Period            *string `json:"period"`
	OnAccountDeletion *string `json:"on_account_deletion"`
}

type rawRetain struct {
	Retain *bool `json:"retain"`
}

type rawFinancial struct {
	Purge *bool `json:"purge"`
}

type rawExportPolicy struct {
	IncludeSupportAuditSummaries *bool `json:"include_support_audit_summaries"`
	IncludeSupportRequests       *bool `json:"include_support_requests"`
	IncludeThirdPartySpeech      *bool `json:"include_third_party_speech"`
}

// LoadPolicy reads and validates the reviewed policy file. Missing/invalid/unknown
// shapes fail closed.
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
	if raw.Retention == nil {
		return Policy{}, fmt.Errorf("%w: retention is required", errInvalidPolicy)
	}
	if raw.Export == nil {
		return Policy{}, fmt.Errorf("%w: export scope choices are required", errInvalidPolicy)
	}
	if raw.Retention.TranscriptSegments == nil || raw.Retention.TranscriptSegments.Mode == nil ||
		*raw.Retention.TranscriptSegments.Mode != "record_expiry" {
		return Policy{}, fmt.Errorf("%w: transcript_segments.mode must be record_expiry", errInvalidPolicy)
	}
	policy := Policy{
		Version: strings.TrimSpace(*raw.Version),
		Retention: RetentionPolicy{
			SupportAuditRetain: true,
			FinancialPurge:     false,
		},
	}
	periods := []struct {
		name string
		raw  *rawPeriod
		dst  *time.Duration
	}{
		{"call_health", raw.Retention.CallHealth, &policy.Retention.CallHealth},
		{"notifications", raw.Retention.Notifications, &policy.Retention.Notifications},
		{"email_suppressions", raw.Retention.EmailSuppressions, &policy.Retention.EmailSuppressions},
		{"data_rights_records", raw.Retention.DataRightsRecords, &policy.Retention.DataRightsRecords},
	}
	for _, p := range periods {
		d, err := parsePeriod(p.name, p.raw)
		if err != nil {
			return Policy{}, err
		}
		*p.dst = d
	}
	if raw.Retention.LegalAcceptances == nil {
		return Policy{}, fmt.Errorf("%w: legal_acceptances is required", errInvalidPolicy)
	}
	legalPeriod, err := parsePeriod("legal_acceptances", &rawPeriod{Period: raw.Retention.LegalAcceptances.Period})
	if err != nil {
		return Policy{}, err
	}
	policy.Retention.LegalAcceptances = legalPeriod
	if raw.Retention.LegalAcceptances.OnAccountDeletion == nil {
		return Policy{}, fmt.Errorf("%w: legal_acceptances.on_account_deletion is required", errInvalidPolicy)
	}
	switch *raw.Retention.LegalAcceptances.OnAccountDeletion {
	case "retain", "delete":
		policy.Retention.LegalAcceptancesOnDeletion = *raw.Retention.LegalAcceptances.OnAccountDeletion
	default:
		return Policy{}, fmt.Errorf("%w: legal_acceptances.on_account_deletion must be retain or delete", errInvalidPolicy)
	}
	if raw.Retention.SupportRequests == nil || raw.Retention.SupportRequests.Retain == nil {
		return Policy{}, fmt.Errorf("%w: support_request.retain is required", errInvalidPolicy)
	}
	// The explicit bool is the account-deletion choice until a support-request period
	// is approved. false permits removal on account deletion; scheduled retention has
	// no period for this class. No default is supplied here.
	policy.Retention.SupportRequestsRetain = *raw.Retention.SupportRequests.Retain
	if raw.Retention.SupportAudit == nil || raw.Retention.SupportAudit.Retain == nil {
		return Policy{}, fmt.Errorf("%w: support_audit.retain is required", errInvalidPolicy)
	}
	if !*raw.Retention.SupportAudit.Retain {
		return Policy{}, fmt.Errorf("%w: support_audit is retained in this stage; retain must be true", errInvalidPolicy)
	}
	if raw.Retention.FinancialRecords == nil || raw.Retention.FinancialRecords.Purge == nil {
		return Policy{}, fmt.Errorf("%w: financial_records.purge is required", errInvalidPolicy)
	}
	if *raw.Retention.FinancialRecords.Purge {
		return Policy{}, fmt.Errorf("%w: financial_records purge is disabled in this stage", errInvalidPolicy)
	}
	if raw.Export.IncludeSupportAuditSummaries == nil || raw.Export.IncludeSupportRequests == nil ||
		raw.Export.IncludeThirdPartySpeech == nil {
		return Policy{}, fmt.Errorf("%w: export scope choices must be explicit", errInvalidPolicy)
	}
	policy.Export = ExportPolicy{
		IncludeSupportAuditSummaries: *raw.Export.IncludeSupportAuditSummaries,
		IncludeSupportRequests:       *raw.Export.IncludeSupportRequests,
		IncludeThirdPartySpeech:      *raw.Export.IncludeThirdPartySpeech,
	}
	return policy, nil
}

func parsePeriod(name string, raw *rawPeriod) (time.Duration, error) {
	if raw == nil || raw.Period == nil || strings.TrimSpace(*raw.Period) == "" {
		return 0, fmt.Errorf("%w: %s.period is required", errInvalidPolicy, name)
	}
	d, err := parseISODuration(strings.TrimSpace(*raw.Period))
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%w: %s.period must be a positive ISO-8601 duration", errInvalidPolicy, name)
	}
	return d, nil
}

var isoDurationPattern = regexp.MustCompile(`^P(?:(\d+)W)?(?:(\d+)D)?(?:T(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?)?$`)

// parseISODuration supports the reviewed week/day/hour/minute/second subset (P3D, PT24H,
// P1DT12H). Calendar month/year units are refused because they have no fixed duration;
// the runbook documents the supported subset.
func parseISODuration(value string) (time.Duration, error) {
	if value == "" {
		return 0, errors.New("invalid ISO-8601 duration")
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
