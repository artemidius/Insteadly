package dataprivacy

import (
	"strings"
	"testing"
)

const validPolicyJSON = `{
  "version": "synthetic-test-5b-1",
  "retention": {
    "transcript_segments": {"mode": "record_expiry"},
    "call_health": {"period": "P30D"},
    "notifications": {"period": "P30D"},
    "email_suppressions": {"period": "P30D"},
    "legal_acceptances": {"period": "P365D", "on_account_deletion": "delete"},
    "data_rights_records": {"period": "P365D"},
    "support_request": {"retain": true},
    "support_audit": {"retain": true},
    "financial_records": {"purge": false}
  },
  "export": {"include_support_audit_summaries": false, "include_support_requests": false, "include_third_party_speech": false}
}`

func TestParsePolicyAcceptsExplicitSupportRequestAccountDeletionChoice(t *testing.T) {
	policy, err := ParsePolicy([]byte(strings.Replace(validPolicyJSON, `"support_request": {"retain": true}`, `"support_request": {"retain": false}`, 1)))
	if err != nil {
		t.Fatalf("ParsePolicy: %v", err)
	}
	if policy.Retention.SupportRequestsRetain {
		t.Fatal("explicit support_request.retain=false was not preserved")
	}
}

func TestParsePolicyValid(t *testing.T) {
	policy, err := ParsePolicy([]byte(validPolicyJSON))
	if err != nil {
		t.Fatalf("ParsePolicy: %v", err)
	}
	if policy.Version != "synthetic-test-5b-1" || policy.Retention.CallHealth.Hours() != 720 ||
		policy.Retention.LegalAcceptancesOnDeletion != "delete" || policy.Export.IncludeThirdPartySpeech ||
		!policy.Retention.SupportRequestsRetain || policy.Export.IncludeSupportRequests {
		t.Fatalf("policy = %+v", policy)
	}
}

func TestParsePolicyFailsClosed(t *testing.T) {
	mutations := map[string]func(string) string{
		"missing version": func(s string) string { return strings.Replace(s, `"version": "synthetic-test-5b-1",`, "", 1) },
		"unknown key":     func(s string) string { return strings.Replace(s, `"version"`, `"unknown": true, "version"`, 1) },
		"missing period":  func(s string) string { return strings.Replace(s, `"call_health": {"period": "P30D"},`, "", 1) },
		"zero period":     func(s string) string { return strings.Replace(s, `"P30D"`, `"P0D"`, 1) },
		"bad duration":    func(s string) string { return strings.Replace(s, `"P30D"`, `"30 days"`, 1) },
		"bad mode":        func(s string) string { return strings.Replace(s, `"record_expiry"`, `"delete_now"`, 1) },
		"bad deletion":    func(s string) string { return strings.Replace(s, `"delete"`, `"maybe"`, 1) },
		"financial purge": func(s string) string { return strings.Replace(s, `"purge": false`, `"purge": true`, 1) },
		"support requests missing retain": func(s string) string {
			return strings.Replace(s, `"support_request": {"retain": true}`, `"support_request": {}`, 1)
		},
		"missing support requests": func(s string) string {
			return strings.Replace(s, "    \"support_request\": {\"retain\": true},\n", "", 1)
		},
		"audit delete": func(s string) string {
			return strings.Replace(s, `"support_audit": {"retain": true}`, `"support_audit": {"retain": false}`, 1)
		},
		"missing support requests export": func(s string) string {
			return strings.Replace(s, `, "include_support_requests": false`, "", 1)
		},
		"missing export": func(s string) string {
			return strings.Replace(s, `"export": {"include_support_audit_summaries": false, "include_support_requests": false, "include_third_party_speech": false}`, `"export": {"include_support_audit_summaries": false}`, 1)
		},
		"calendar month": func(s string) string { return strings.Replace(s, `"P30D"`, `"P1M"`, 1) },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			body := mutate(validPolicyJSON)
			if body == validPolicyJSON {
				t.Fatalf("mutation %q did not change the fixture", name)
			}
			if _, err := ParsePolicy([]byte(body)); err == nil {
				t.Fatalf("mutation %q was accepted", name)
			}
		})
	}
	if _, err := LoadPolicy(""); err == nil {
		t.Fatal("empty policy path accepted")
	}
}
