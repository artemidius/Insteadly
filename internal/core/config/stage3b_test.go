package config

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestCallPacksDefaultsAndTestModeGate(t *testing.T) {
	cfg, err := load("", nil)
	if err != nil {
		t.Fatalf("load defaults: %v", err)
	}
	if cfg.CallPacks.Mode != "disabled" {
		t.Fatalf("default call_packs.mode = %q, want disabled", cfg.CallPacks.Mode)
	}
	if cfg.CallPacks.StripeCreditsWebhookSecret != "" {
		t.Error("default pack webhook secret must be empty")
	}
	base := []string{
		"INSTEADLY_CALL_PACKS_MODE=test",
		"INSTEADLY_STRIPE_SECRET_KEY=sk_test_123",
		"INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET=whsec_test_123",
		"INSTEADLY_HTTP_PUBLIC_URL=https://example.test",
	}
	if _, err := load("", base); err != nil {
		t.Fatalf("valid test-mode config rejected: %v", err)
	}
	for name, env := range map[string][]string{
		"missing key":       {"INSTEADLY_CALL_PACKS_MODE=test", "INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET=whsec", "INSTEADLY_HTTP_PUBLIC_URL=https://example.test"},
		"live key":          {"INSTEADLY_CALL_PACKS_MODE=test", "INSTEADLY_STRIPE_SECRET_KEY=sk_live_123", "INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET=whsec", "INSTEADLY_HTTP_PUBLIC_URL=https://example.test"},
		"restricted key":    {"INSTEADLY_CALL_PACKS_MODE=test", "INSTEADLY_STRIPE_SECRET_KEY=rk_test_123", "INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET=whsec", "INSTEADLY_HTTP_PUBLIC_URL=https://example.test"},
		"missing webhook":   {"INSTEADLY_CALL_PACKS_MODE=test", "INSTEADLY_STRIPE_SECRET_KEY=sk_test_123", "INSTEADLY_HTTP_PUBLIC_URL=https://example.test"},
		"missing publicURL": {"INSTEADLY_CALL_PACKS_MODE=test", "INSTEADLY_STRIPE_SECRET_KEY=sk_test_123", "INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET=whsec"},
		"production":        append(append([]string{}, base...), "INSTEADLY_ENVIRONMENT=production"),
		"live mode":         {"INSTEADLY_CALL_PACKS_MODE=live"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := load("", env); err == nil {
				t.Fatalf("invalid config accepted: %v", env)
			}
		})
	}
	// The legacy order Stripe settings remain independent and are not required for pack
	// mode; the new secret is redacted in the summary.
	summary := cfg.Summary()
	if summary["call_packs.mode"] != "disabled" {
		t.Errorf("summary mode = %v", summary["call_packs.mode"])
	}
	testCfg, err := load("", []string{
		"INSTEADLY_CALL_PACKS_MODE=test",
		"INSTEADLY_STRIPE_SECRET_KEY=sk_test_123",
		"INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET=whsec_super_secret",
		"INSTEADLY_HTTP_PUBLIC_URL=https://example.test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := testCfg.Summary()["stripe.credits_webhook_secret"]; got != "<redacted>" {
		t.Errorf("summary pack webhook secret = %v, want <redacted>", got)
	}
	if strings.Contains(toJSON(testCfg.Summary()), "whsec_super_secret") {
		t.Error("summary leaks the pack webhook secret")
	}
}

func toJSON(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
