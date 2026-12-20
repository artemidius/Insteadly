package config

import (
	"strings"
	"testing"
)

func livePackEnv() []string {
	return []string{
		"INSTEADLY_ENVIRONMENT=production",
		"INSTEADLY_WITHDRAWALS_ENABLED=true",
		"INSTEADLY_WITHDRAWALS_APPROVAL_FILE=/synthetic/withdrawals-approval.json",
		"INSTEADLY_STORAGE_PROVIDER=postgres",
		"INSTEADLY_POSTGRES_DSN=postgres://user:pass@example.test/db",
		"INSTEADLY_CALL_PACKS_MODE=live",
		"INSTEADLY_CATALOGUE_MODE=live",
		"INSTEADLY_STRIPE_SECRET_KEY=sk_live_synthetic",
		"INSTEADLY_STRIPE_CREDITS_LIVE_WEBHOOK_SECRET=whsec_live_synthetic",
		"INSTEADLY_HTTP_PUBLIC_URL=https://example.test",
		"INSTEADLY_AUTH_MODE=firebase",
		"INSTEADLY_FIREBASE_PROJECT_ID=demo-insteadly",
		"INSTEADLY_FIREBASE_API_KEY=public-test-key",
		"INSTEADLY_FIREBASE_AUTH_DOMAIN=demo-insteadly.firebaseapp.com",
		"INSTEADLY_FIREBASE_APP_ID=1:123456:web:abcdef",
		"INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_5=price_live_5_synthetic",
		"INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_10=price_live_10_synthetic",
		"INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_20=price_live_20_synthetic",
		"INSTEADLY_CALL_PACKS_TAX_TREATMENT=inclusive",
		"INSTEADLY_CALL_PACKS_STRIPE_TAX=disabled",
		"INSTEADLY_CALL_PACKS_INVOICE_CREATION=disabled",
		"INSTEADLY_CALL_PACKS_TAX_DISPLAY=Approved synthetic tax display for tests",
	}
}

func setTestEnv(env []string, name, value string) []string {
	out := make([]string, 0, len(env)+1)
	replaced := false
	for _, entry := range env {
		if strings.HasPrefix(entry, name+"=") {
			out = append(out, name+"="+value)
			replaced = true
			continue
		}
		out = append(out, entry)
	}
	if !replaced {
		out = append(out, name+"="+value)
	}
	return out
}

func withoutEnv(env []string, name string) []string {
	out := make([]string, 0, len(env))
	for _, entry := range env {
		if !strings.HasPrefix(entry, name+"=") {
			out = append(out, entry)
		}
	}
	return out
}

func TestLivePackConfigAcceptsOnlyExplicitProductionCombination(t *testing.T) {
	cfg, err := load("", livePackEnv())
	if err != nil {
		t.Fatalf("valid live config rejected: %v", err)
	}
	if cfg.CallPacks.Mode != "live" || cfg.Catalogue.Mode != "live" {
		t.Fatalf("live modes = %q/%q", cfg.CallPacks.Mode, cfg.Catalogue.Mode)
	}
	if got := cfg.CallPacks.LivePriceIDs()["calls-20"]; got != "price_live_20_synthetic" {
		t.Errorf("live price binding = %q", got)
	}
	// Accounting for live tax remains explicit: Stripe Tax enabled needs a product code,
	// and the receipt/invoice choice has an explicit value.
	withTax := setTestEnv(livePackEnv(), "INSTEADLY_CALL_PACKS_STRIPE_TAX", "enabled")
	if _, err := load("", withTax); err == nil {
		t.Fatal("Stripe Tax enabled without an approved product tax code was accepted")
	}
	withTax = append(withTax, "INSTEADLY_CALL_PACKS_PRODUCT_TAX_CODE=txcd_synthetic")
	withTax = setTestEnv(withTax, "INSTEADLY_CALL_PACKS_INVOICE_CREATION", "enabled")
	if _, err := load("", withTax); err != nil {
		t.Fatalf("explicit enabled tax/invoice inputs rejected: %v", err)
	}

	// A restricted live key is accepted for live mode (least privilege) and is redacted
	// like any other secret; it never selects live mode by itself.
	restricted, err := load("", setTestEnv(livePackEnv(), "INSTEADLY_STRIPE_SECRET_KEY", "rk_live_synthetic"))
	if err != nil {
		t.Fatalf("restricted live key rejected: %v", err)
	}
	if strings.Contains(toJSON(restricted.Summary()), "rk_live_synthetic") {
		t.Error("summary leaked the restricted live key")
	}

	summary := cfg.Summary()
	if summary["call_packs.mode"] != "live" || summary["call_packs.live_prices_configured"] != true {
		t.Errorf("summary = %v", summary)
	}
	if summary["call_packs.live_webhook_secret"] != "<redacted>" {
		t.Errorf("live webhook summary = %v", summary["call_packs.live_webhook_secret"])
	}
	text := toJSON(summary)
	for _, secret := range []string{"sk_live_synthetic", "whsec_live_synthetic", "price_live_5_synthetic", "price_live_10_synthetic", "price_live_20_synthetic"} {
		if strings.Contains(text, secret) {
			t.Errorf("summary leaked %q", secret)
		}
	}
}

func TestLivePackConfigRejectsInvalidCrossCombinations(t *testing.T) {
	base := livePackEnv()
	cases := map[string][]string{
		"live in development":                setTestEnv(base, "INSTEADLY_ENVIRONMENT", "development"),
		"test mode in production":            setTestEnv(base, "INSTEADLY_CALL_PACKS_MODE", "test"),
		"test catalogue with live":           setTestEnv(base, "INSTEADLY_CATALOGUE_MODE", "payment_test"),
		"live catalogue without packs":       setTestEnv(base, "INSTEADLY_CALL_PACKS_MODE", "disabled"),
		"live packs without catalogue":       setTestEnv(base, "INSTEADLY_CATALOGUE_MODE", "shipping"),
		"test key with live mode":            setTestEnv(base, "INSTEADLY_STRIPE_SECRET_KEY", "sk_test_synthetic"),
		"restricted test key with live mode": setTestEnv(base, "INSTEADLY_STRIPE_SECRET_KEY", "rk_test_synthetic"),
		"live key with test mode":            setTestEnv(setTestEnv(base, "INSTEADLY_ENVIRONMENT", "development"), "INSTEADLY_STRIPE_SECRET_KEY", "sk_live_synthetic"),
		"missing live webhook":               withoutEnv(base, "INSTEADLY_STRIPE_CREDITS_LIVE_WEBHOOK_SECRET"),
		"same test/live webhook":             append(base, "INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET=whsec_live_synthetic"),
		"http public url":                    setTestEnv(base, "INSTEADLY_HTTP_PUBLIC_URL", "http://example.test"),
		"missing price 5":                    withoutEnv(base, "INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_5"),
		"missing price 10":                   withoutEnv(base, "INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_10"),
		"missing price 20":                   withoutEnv(base, "INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_20"),
		"duplicate prices":                   setTestEnv(base, "INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_10", "price_live_5_synthetic"),
		"embedded test price":                setTestEnv(base, "INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_5", "price_1UoBN4V05U9fZyxlPgkSbUXB"),
		"price without prefix":               setTestEnv(base, "INSTEADLY_CALL_PACKS_LIVE_PRICE_CALLS_5", "tok_live_5"),
		"missing tax treatment":              withoutEnv(base, "INSTEADLY_CALL_PACKS_TAX_TREATMENT"),
		"pending tax treatment":              setTestEnv(base, "INSTEADLY_CALL_PACKS_TAX_TREATMENT", "pending_review"),
		"missing stripe tax choice":          withoutEnv(base, "INSTEADLY_CALL_PACKS_STRIPE_TAX"),
		"unknown stripe tax choice":          setTestEnv(base, "INSTEADLY_CALL_PACKS_STRIPE_TAX", "auto"),
		"missing invoice choice":             withoutEnv(base, "INSTEADLY_CALL_PACKS_INVOICE_CREATION"),
		"unknown invoice choice":             setTestEnv(base, "INSTEADLY_CALL_PACKS_INVOICE_CREATION", "true"),
		"missing tax display":                withoutEnv(base, "INSTEADLY_CALL_PACKS_TAX_DISPLAY"),
		"test mode with live inputs":         setTestEnv(setTestEnv(base, "INSTEADLY_ENVIRONMENT", "development"), "INSTEADLY_CALL_PACKS_MODE", "test"),
		"disabled with live inputs":          setTestEnv(base, "INSTEADLY_CALL_PACKS_MODE", "disabled"),
		"live without withdrawal gate":       withoutEnv(base, "INSTEADLY_WITHDRAWALS_ENABLED"),
	}
	for name, env := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := load("", env); err == nil {
				t.Fatalf("invalid live config accepted: %v", env)
			}
		})
	}
	// The existing test/disabled/demo combinations keep passing.
	if _, err := load("", []string{
		"INSTEADLY_CALL_PACKS_MODE=test",
		"INSTEADLY_STRIPE_SECRET_KEY=sk_test_123",
		"INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET=whsec_test_123",
		"INSTEADLY_HTTP_PUBLIC_URL=https://example.test",
	}); err != nil {
		t.Fatalf("test-mode config regressed: %v", err)
	}
	// Withdrawals are fail-closed: enabling requires an approval record, and an
	// approval path without enablement is refused rather than silently ignored.
	if _, err := load("", []string{"INSTEADLY_WITHDRAWALS_ENABLED=true"}); err == nil {
		t.Fatal("withdrawals enabled without an approval file was accepted")
	}
	if _, err := load("", []string{"INSTEADLY_WITHDRAWALS_APPROVAL_FILE=/tmp/approval.json"}); err == nil {
		t.Fatal("withdrawal approval file without enablement was accepted")
	}
	if _, err := load("", []string{
		"INSTEADLY_WITHDRAWALS_ENABLED=true",
		"INSTEADLY_WITHDRAWALS_APPROVAL_FILE=/synthetic/withdrawals-approval.json",
	}); err != nil {
		t.Fatalf("valid disabled-checkout withdrawal config rejected: %v", err)
	}
	if _, err := load("", []string{
		"INSTEADLY_CATALOGUE_MODE=payment_test",
		"INSTEADLY_CALL_PACKS_MODE=test",
		"INSTEADLY_STRIPE_SECRET_KEY=sk_test_123",
		"INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET=whsec_test_123",
		"INSTEADLY_HTTP_PUBLIC_URL=https://example.test",
	}); err != nil {
		t.Fatalf("payment-test config regressed: %v", err)
	}
}
