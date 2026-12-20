package notifications

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testVersionedPolicyJSON = `{
  "version": "policy-approved-1",
  "templates_version": "templates-approved-1",
  "confirmation_catalog_version": "confirmations-approved-1",
  "defaults": {
    "call_outcomes": {"email": true, "in_app": true},
    "credit_expiry": {"email": true, "in_app": true}
  },
  "categories": {
    "call_outcome": {"classification": "optional_service", "template_version": "tpl-call-1", "channel_defaults": {"email": true, "in_app": true}},
    "credit_expiring": {"classification": "optional_service", "template_version": "tpl-credit-1", "channel_defaults": {"email": true, "in_app": true}},
    "credit_expired": {"classification": "optional_service", "template_version": "tpl-credit-1", "channel_defaults": {"email": true, "in_app": true}},
    "withdrawal_received": {"classification": "required_confirmation", "template_version": "tpl-withdrawal-1", "channel_defaults": {"email": true, "in_app": true}},
    "withdrawal_status": {"classification": "required_confirmation", "template_version": "tpl-withdrawal-1", "channel_defaults": {"email": true, "in_app": true}}
  },
  "templates": {
    "call_outcome": {"version": "tpl-call-1", "subject": "Synthetic call update", "text": "Synthetic approved call wording {{app_origin}}/app/requests {{unsubscribe_url}}"},
    "credit_expiring": {"version": "tpl-credit-1", "subject": "Synthetic credit reminder", "text": "Synthetic approved credit wording {{app_origin}}/app/credits {{unsubscribe_url}}"},
    "credit_expired": {"version": "tpl-credit-1", "subject": "Synthetic credit expired", "text": "Synthetic approved credit wording {{app_origin}}/app/credits {{unsubscribe_url}}"},
    "withdrawal_received": {"version": "tpl-withdrawal-1", "subject": "Synthetic withdrawal received", "text": "Synthetic approved withdrawal receipt wording."},
    "withdrawal_status": {"version": "tpl-withdrawal-1", "subject": "Synthetic withdrawal status", "text": "Synthetic approved withdrawal status wording."}
  }
}`

func TestVersionedPolicyRequiresExplicitClassificationAndApprovedTemplates(t *testing.T) {
	policy, err := ParsePolicy([]byte(testVersionedPolicyJSON))
	if err != nil {
		t.Fatalf("ParsePolicy: %v", err)
	}
	if !policy.Versioned() || policy.TemplatesVersion != "templates-approved-1" ||
		policy.ConfirmationCatalogVersion != "confirmations-approved-1" {
		t.Fatalf("versioned policy = %+v", policy)
	}
	call, ok := policy.Category("call_outcome")
	if !ok || call.Classification != OptionalService || call.TemplateVersion != "tpl-call-1" {
		t.Fatalf("call category = %+v", call)
	}
	withdrawal, ok := policy.Category("withdrawal_received")
	if !ok || withdrawal.Classification != RequiredConfirmation {
		t.Fatalf("withdrawal category = %+v", withdrawal)
	}
	if _, ok := policy.Category("unknown"); ok {
		t.Fatal("unknown category returned")
	}

	invalid := map[string]string{
		"unknown category": strings.Replace(testVersionedPolicyJSON,
			`"withdrawal_status": {"classification"`, `"invented_category": {"classification"`, 1),
		"missing template": strings.Replace(testVersionedPolicyJSON,
			`"call_outcome": {"version": "tpl-call-1", "subject": "Synthetic call update", "text": "Synthetic approved call wording {{app_origin}}/app/requests {{unsubscribe_url}}"},`, "", 1),
		"optional without unsubscribe": strings.Replace(testVersionedPolicyJSON,
			`Synthetic approved call wording {{app_origin}}/app/requests {{unsubscribe_url}}`,
			`Synthetic approved call wording {{app_origin}}/app/requests`, 1),
		"required with unsubscribe": strings.Replace(testVersionedPolicyJSON,
			`Synthetic approved withdrawal receipt wording.`,
			`Synthetic approved withdrawal receipt wording. {{unsubscribe_url}}`, 1),
		"template version mismatch": strings.Replace(testVersionedPolicyJSON,
			`"call_outcome": {"version": "tpl-call-1"`, `"call_outcome": {"version": "tpl-call-2"`, 1),
		"unknown classification": strings.Replace(testVersionedPolicyJSON,
			`"withdrawal_received": {"classification": "required_confirmation"`,
			`"withdrawal_received": {"classification": "transactional"`, 1),
		"unknown placeholder": strings.Replace(testVersionedPolicyJSON,
			`Synthetic approved withdrawal receipt wording.`,
			`Synthetic approved withdrawal receipt wording {{user_id}}.`, 1),
		"missing catalog version": strings.Replace(testVersionedPolicyJSON,
			`"confirmation_catalog_version": "confirmations-approved-1",`, "", 1),
	}
	for name, body := range invalid {
		if _, err := ParsePolicy([]byte(body)); err == nil {
			t.Errorf("%s: invalid policy accepted", name)
		}
	}
}

func TestProductionGateMatchesApprovalPolicyTemplatesAndFinalLegal(t *testing.T) {
	policy, err := ParsePolicy([]byte(testVersionedPolicyJSON))
	if err != nil {
		t.Fatal(err)
	}
	approval := Approval{
		PolicyVersion: "policy-approved-1", TemplatesVersion: "templates-approved-1",
		ConfirmationCatalogVersion: "confirmations-approved-1",
		TermsVersion:               "terms-final-1", PrivacyVersion: "privacy-final-1",
		ApprovedBy: "owner-counsel", ApprovedAt: "2026-12-20T10:00:00Z",
	}
	legal := LegalStatus{
		TermsVersion: "terms-final-1", PrivacyVersion: "privacy-final-1",
		TermsFinal: true, PrivacyFinal: true,
	}
	gate, err := NewProductionGate(policy, approval, legal)
	if err != nil || !gate.Valid() {
		t.Fatalf("valid gate = %+v, err=%v", gate, err)
	}
	cases := []struct {
		name   string
		mutate func(*Approval, *LegalStatus, *Policy)
	}{
		{"policy version", func(a *Approval, _ *LegalStatus, _ *Policy) { a.PolicyVersion = "other" }},
		{"templates version", func(a *Approval, _ *LegalStatus, _ *Policy) { a.TemplatesVersion = "other" }},
		{"catalog version", func(a *Approval, _ *LegalStatus, _ *Policy) { a.ConfirmationCatalogVersion = "other" }},
		{"terms not final", func(a *Approval, l *LegalStatus, _ *Policy) { l.TermsFinal = false }},
		{"privacy not final", func(a *Approval, l *LegalStatus, _ *Policy) { l.PrivacyFinal = false }},
		{"terms version", func(a *Approval, _ *LegalStatus, _ *Policy) { a.TermsVersion = "other" }},
		{"privacy version", func(a *Approval, _ *LegalStatus, _ *Policy) { a.PrivacyVersion = "other" }},
		{"provisional policy", func(a *Approval, _ *LegalStatus, p *Policy) { p.Version = "provisional-1" }},
		{"legacy policy shape", func(_ *Approval, _ *LegalStatus, p *Policy) {
			*p = Policy{Version: "x", Defaults: Defaults{}}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a := approval
			l := legal
			p := policy
			tc.mutate(&a, &l, &p)
			if _, err := NewProductionGate(p, a, l); err == nil {
				t.Fatal("invalid gate accepted")
			}
		})
	}
}

func TestApprovalFileIsStrictAndExplicit(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	valid := `{"policy_version":"p1","templates_version":"t1","confirmation_catalog_version":"c1","terms_version":"terms1","privacy_version":"privacy1","approved_by":"owner","approved_at":"2026-12-20T10:00:00Z"}`
	if _, err := LoadApproval(write("valid.json", valid)); err != nil {
		t.Fatalf("valid approval rejected: %v", err)
	}
	if _, err := LoadApproval(write("unknown.json", strings.TrimSuffix(valid, "}")+`,"extra":true}`)); err == nil {
		t.Fatal("unknown approval field accepted")
	}
	if _, err := LoadApproval(write("missing.json", `{"policy_version":"p1","templates_version":"t1","confirmation_catalog_version":"c1","terms_version":"terms1","privacy_version":"privacy1","approved_at":"2026-12-20T10:00:00Z"}`)); err == nil {
		t.Fatal("approval without approved_by accepted")
	}
	if _, err := LoadApproval(write("time.json", strings.Replace(valid, "2026-12-20T10:00:00Z", "yesterday", 1))); err == nil {
		t.Fatal("approval without an RFC3339 instant accepted")
	}
	if _, err := LoadApproval(""); err == nil {
		t.Fatal("empty approval path accepted")
	}
}
