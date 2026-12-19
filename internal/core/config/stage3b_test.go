package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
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

func TestE2ERealStripeFixtureEnvIsNotAProductionSetting(t *testing.T) {
	// The gated real-Stripe browser fixture selector lives in a *_test.go fixture only.
	// The strict production env registry must not accept it, so production cannot select
	// the fixture or its real-mode switch through configuration.
	for _, env := range [][]string{
		{"INSTEADLY_E2E_REAL_STRIPE=1"},
		{"INSTEADLY_ENVIRONMENT=production", "INSTEADLY_E2E_REAL_STRIPE=1"},
	} {
		_, err := load("", env)
		if err == nil || !strings.Contains(err.Error(), "unknown variable") {
			t.Fatalf("load(%v) err = %v, want unknown-variable rejection", env, err)
		}
	}
}

func TestRealStripeFixtureSelectorExistsOnlyInTestCode(t *testing.T) {
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test file")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(thisFile), "..", "..", ".."))
	fixture := filepath.Join(root, "internal", "httpapi", "e2e_account_fixture_test.go")
	data, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if !strings.Contains(string(data), "INSTEADLY_E2E_REAL_STRIPE") {
		t.Fatal("test-only fixture does not read the real-mode selector")
	}
	err = filepath.WalkDir(root, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			if entry.Name() == ".git" || entry.Name() == "node_modules" || entry.Name() == "data" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(content), "INSTEADLY_E2E_REAL_STRIPE") {
			t.Errorf("non-test production Go file references the fixture selector: %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("scan production Go files: %v", err)
	}
}
