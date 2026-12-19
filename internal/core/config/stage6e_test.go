package config

import (
	"strings"
	"testing"
)

func paymentTestEnv() []string {
	return []string{
		"INSTEADLY_CATALOGUE_MODE=payment_test",
		"INSTEADLY_CALL_PACKS_MODE=test",
		"INSTEADLY_STRIPE_SECRET_KEY=sk_test_123",
		"INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET=whsec_test_123",
		"INSTEADLY_HTTP_PUBLIC_URL=https://example.test",
	}
}

func TestDemoModeDefaultsAndParses(t *testing.T) {
	cfg, err := load("", nil)
	if err != nil {
		t.Fatalf("load defaults: %v", err)
	}
	if cfg.Demo.Mode != "off" {
		t.Errorf("default demo.mode = %q, want off", cfg.Demo.Mode)
	}
	if got := cfg.Summary()["demo.mode"]; got != "off" {
		t.Errorf("summary demo.mode = %v, want off", got)
	}

	valid, err := load("", append(paymentTestEnv(), "INSTEADLY_DEMO_MODE=mock"))
	if err != nil {
		t.Fatalf("valid demo config rejected: %v", err)
	}
	if valid.Demo.Mode != "mock" {
		t.Errorf("demo.mode = %q, want mock", valid.Demo.Mode)
	}
	if valid.Summary()["demo.mode"] != "mock" {
		t.Errorf("summary demo.mode = %v", valid.Summary()["demo.mode"])
	}

	if _, err := load("", append(paymentTestEnv(), "INSTEADLY_DEMO_MODE=mock", "INSTEADLY_CALLS_ENABLED=true")); err != nil {
		t.Fatalf("demo mode must allow calls.enabled (the mock runner is forced): %v", err)
	}
	for name, env := range map[string][]string{
		"unknown mode":         {"INSTEADLY_DEMO_MODE=on"},
		"no payment catalogue": {"INSTEADLY_DEMO_MODE=mock"},
		"production":           append(paymentTestEnv(), "INSTEADLY_DEMO_MODE=mock", "INSTEADLY_ENVIRONMENT=production"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := load("", env); err == nil {
				t.Fatalf("invalid demo config accepted: %v", env)
			}
		})
	}
}

func TestDemoModeRefusesRealProviders(t *testing.T) {
	cases := map[string]func(*Config){
		"telephony": func(c *Config) { c.Telephony.Provider = "twilio" },
		"stt":       func(c *Config) { c.STT.Provider = "giggy" },
		"tts":       func(c *Config) { c.TTS.Provider = "giggy" },
		"dialogue":  func(c *Config) { c.Dialogue.Provider = "deepseek" },
		"translator": func(c *Config) {
			c.Translator.Provider = "deepseek"
		},
		"intake assistant": func(c *Config) {
			c.IntakeAssistant.Provider = "openai"
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := defaults()
			cfg.Catalogue.Mode = "payment_test"
			cfg.CallPacks.Mode = "test"
			cfg.Payments.Stripe.SecretKey = "sk_test_123"
			cfg.CallPacks.StripeCreditsWebhookSecret = "whsec_test_123"
			cfg.HTTP.PublicURL = "https://example.test"
			cfg.Demo.Mode = "mock"
			mutate(&cfg)
			err := cfg.validateDemo()
			if err == nil {
				t.Fatal("demo mode accepted a real provider")
			}
			if !strings.Contains(err.Error(), "demo.mode=mock") {
				t.Errorf("error = %v, want the demo-mode refusal context", err)
			}
		})
	}
}
