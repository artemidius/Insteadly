package notifications

import (
	"path/filepath"
	"testing"
	"time"
)

func TestParsePolicyValidSyntheticFixture(t *testing.T) {
	policy, err := ParsePolicy([]byte(`{
		"version": "synthetic-test-policy-1",
		"defaults": {
			"call_outcomes": {"email": false, "in_app": true},
			"credit_expiry": {"email": true, "in_app": false}
		},
		"credit_expiry_reminder_lead": "P3D"
	}`))
	if err != nil {
		t.Fatalf("ParsePolicy: %v", err)
	}
	if policy.Version != "synthetic-test-policy-1" || policy.ReminderLead != 72*time.Hour {
		t.Fatalf("policy = %+v", policy)
	}
	if policy.Defaults.CallOutcomesEmail || !policy.Defaults.CallOutcomesInApp ||
		!policy.Defaults.CreditExpiryEmail || policy.Defaults.CreditExpiryInApp {
		t.Fatalf("defaults = %+v", policy.Defaults)
	}
}

func TestParsePolicyFailsClosed(t *testing.T) {
	cases := map[string]string{
		"missing version":     `{"defaults":{"call_outcomes":{"email":false,"in_app":true},"credit_expiry":{"email":false,"in_app":true}}}`,
		"missing defaults":    `{"version":"v1"}`,
		"missing one default": `{"version":"v1","defaults":{"call_outcomes":{"email":false},"credit_expiry":{"email":false,"in_app":true}}}`,
		"unknown field":       `{"version":"v1","defaults":{"call_outcomes":{"email":false,"in_app":true},"credit_expiry":{"email":false,"in_app":true}},"extra":true}`,
		"bad lead":            `{"version":"v1","defaults":{"call_outcomes":{"email":false,"in_app":true},"credit_expiry":{"email":false,"in_app":true}},"credit_expiry_reminder_lead":"forever"}`,
		"negative lead":       `{"version":"v1","defaults":{"call_outcomes":{"email":false,"in_app":true},"credit_expiry":{"email":false,"in_app":true}},"credit_expiry_reminder_lead":"-P1D"}`,
		"trailing":            `{"version":"v1","defaults":{"call_outcomes":{"email":false,"in_app":true},"credit_expiry":{"email":false,"in_app":true}}} {}`,
	}
	for name, body := range cases {
		if _, err := ParsePolicy([]byte(body)); err == nil {
			t.Errorf("%s: expected validation failure", name)
		}
	}
	if _, err := LoadPolicy(""); err == nil {
		t.Error("empty policy path should fail")
	}
	if _, err := LoadPolicy("/nonexistent/insteadly-policy.json"); err == nil {
		t.Error("missing policy file should fail")
	}
}

func TestCheckedInProvisionalPhase6FPolicyIsClearlyUnreviewed(t *testing.T) {
	path := filepath.Join("..", "..", "..", "deploy", "phase6f", "notifications-policy.provisional.json")
	policy, err := LoadPolicy(path)
	if err != nil {
		t.Fatalf("LoadPolicy: %v", err)
	}
	if policy.Version != "PROVISIONAL-phase6f-2026-12-19-not-owner-reviewed" {
		t.Errorf("version = %q", policy.Version)
	}
	if !policy.Defaults.CallOutcomesInApp || policy.Defaults.CallOutcomesEmail ||
		!policy.Defaults.CreditExpiryInApp || policy.Defaults.CreditExpiryEmail {
		t.Errorf("defaults = %+v", policy.Defaults)
	}
}
