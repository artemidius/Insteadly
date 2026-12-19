package config

import (
	"strings"
	"testing"
)

func TestCatalogueModeDefaultsAndPaymentTestGate(t *testing.T) {
	cfg, err := load("", nil)
	if err != nil {
		t.Fatalf("load defaults: %v", err)
	}
	if cfg.Catalogue.Mode != "shipping" {
		t.Fatalf("default catalogue.mode = %q, want shipping", cfg.Catalogue.Mode)
	}
	if got := cfg.Summary()["catalogue.mode"]; got != "shipping" {
		t.Errorf("default summary catalogue.mode = %v", got)
	}

	base := []string{
		"INSTEADLY_CATALOGUE_MODE=payment_test",
		"INSTEADLY_CALL_PACKS_MODE=test",
		"INSTEADLY_STRIPE_SECRET_KEY=sk_test_123",
		"INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET=whsec_test_123",
		"INSTEADLY_HTTP_PUBLIC_URL=https://example.test",
	}
	valid, err := load("", base)
	if err != nil {
		t.Fatalf("valid payment-test config rejected: %v", err)
	}
	if valid.Catalogue.Mode != "payment_test" {
		t.Errorf("catalogue.mode = %q", valid.Catalogue.Mode)
	}
	summary := valid.Summary()
	if summary["catalogue.mode"] != "payment_test" {
		t.Errorf("summary catalogue.mode = %v", summary["catalogue.mode"])
	}
	if strings.Contains(toJSON(summary), "sk_test_123") || strings.Contains(toJSON(summary), "whsec_test_123") {
		t.Error("summary leaks payment-test secrets")
	}

	replace := func(name, value string) []string {
		out := make([]string, 0, len(base))
		for _, env := range base {
			if strings.HasPrefix(env, name+"=") {
				continue
			}
			out = append(out, env)
		}
		return append(out, name+"="+value)
	}
	without := func(name string) []string {
		out := make([]string, 0, len(base))
		for _, env := range base {
			if !strings.HasPrefix(env, name+"=") {
				out = append(out, env)
			}
		}
		return out
	}
	cases := map[string][]string{
		"production":        append(append([]string{}, base...), "INSTEADLY_ENVIRONMENT=production"),
		"live key":          replace("INSTEADLY_STRIPE_SECRET_KEY", "sk_live_123"),
		"restricted key":    replace("INSTEADLY_STRIPE_SECRET_KEY", "rk_test_123"),
		"call packs off":    without("INSTEADLY_CALL_PACKS_MODE"),
		"missing webhook":   without("INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET"),
		"missing publicURL": without("INSTEADLY_HTTP_PUBLIC_URL"),
		"calls enabled":     append(append([]string{}, base...), "INSTEADLY_CALLS_ENABLED=true"),
		"unknown mode":      replace("INSTEADLY_CATALOGUE_MODE", "fixture"),
	}
	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := load("", env); err == nil {
				t.Fatalf("invalid catalogue config accepted: %v", env)
			}
		})
	}
}
