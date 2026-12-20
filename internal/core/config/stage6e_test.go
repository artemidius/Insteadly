package config

import (
	"strings"
	"testing"
)

func TestDemoModeIsRetiredFromProductionConfig(t *testing.T) {
	base := []string{
		"INSTEADLY_CATALOGUE_MODE=payment_test",
		"INSTEADLY_CALL_PACKS_MODE=test",
		"INSTEADLY_STRIPE_SECRET_KEY=sk_test_123",
		"INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET=whsec_test_123",
		"INSTEADLY_HTTP_PUBLIC_URL=https://example.test",
	}
	valid, err := load("", base)
	if err != nil {
		t.Fatalf("payment-test development config rejected: %v", err)
	}
	if _, ok := valid.Summary()["demo.mode"]; ok {
		t.Error("summary still exposes the retired demo.mode selector")
	}
	if _, err := load("", append(append([]string(nil), base...), "INSTEADLY_DEMO_MODE=mock")); err == nil {
		t.Fatal("retired INSTEADLY_DEMO_MODE was accepted")
	} else if !strings.Contains(err.Error(), "INSTEADLY_DEMO_MODE") {
		t.Errorf("retired demo env error = %v", err)
	}
	if _, err := load("", []string{"INSTEADLY_DEMO_MODE=off"}); err == nil {
		t.Fatal("retired INSTEADLY_DEMO_MODE=off was accepted")
	}
}

func TestPaymentTestCatalogueStillRefusesCallsWithoutDemoMode(t *testing.T) {
	_, err := load("", []string{
		"INSTEADLY_CATALOGUE_MODE=payment_test",
		"INSTEADLY_CALL_PACKS_MODE=test",
		"INSTEADLY_STRIPE_SECRET_KEY=sk_test_123",
		"INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET=whsec_test_123",
		"INSTEADLY_HTTP_PUBLIC_URL=https://example.test",
		"INSTEADLY_CALLS_ENABLED=true",
	})
	if err == nil || !strings.Contains(err.Error(), "calls are enabled") {
		t.Fatalf("payment-test catalogue with calls enabled err = %v", err)
	}
}
