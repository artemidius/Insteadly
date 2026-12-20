package config

import (
	"strings"
	"testing"
	"time"
)

func TestStage5ADefaultsAreOff(t *testing.T) {
	cfg, err := load("", nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Notifications.Enabled || cfg.Notifications.EmailProvider != "off" ||
		cfg.Notifications.Tick != 30*time.Second || cfg.Notifications.CreditExpiryInterval != 0 {
		t.Fatalf("notification defaults = %+v", cfg.Notifications)
	}
	if cfg.Support.Enabled || cfg.Support.MaxGrantTTL != time.Hour {
		t.Fatalf("support defaults = %+v", cfg.Support)
	}
}

func TestStage5AEnvParsingAndValidation(t *testing.T) {
	cfg, err := load("", []string{
		"INSTEADLY_NOTIFICATIONS_ENABLED=true",
		"INSTEADLY_NOTIFICATIONS_POLICY_FILE=/tmp/synthetic-policy.json",
		"INSTEADLY_NOTIFICATIONS_TICK=10s",
		"INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER=log",
		"INSTEADLY_NOTIFICATIONS_EMAIL_FROM=noreply@example.test",
		"INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY=synthetic-secret",
		"INSTEADLY_CREDIT_EXPIRY_INTERVAL=5m",
		"INSTEADLY_SUPPORT_ENABLED=true",
		"INSTEADLY_SUPPORT_MAX_GRANT_TTL=30m",
		"INSTEADLY_SUPPORT_NOTICE_FILE=/tmp/synthetic-support-notice.json",
		"INSTEADLY_AUTH_MODE=firebase",
		"INSTEADLY_FIREBASE_PROJECT_ID=demo",
		"INSTEADLY_FIREBASE_API_KEY=public-key",
		"INSTEADLY_FIREBASE_AUTH_DOMAIN=demo.example.test",
		"INSTEADLY_FIREBASE_APP_ID=app-id",
		"INSTEADLY_PUBLIC_SITE_ORIGIN=https://app.example.test",
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if !cfg.Notifications.Enabled || cfg.Notifications.EmailProvider != "log" ||
		cfg.Notifications.CreditExpiryInterval != 5*time.Minute || !cfg.Support.Enabled ||
		cfg.Support.MaxGrantTTL != 30*time.Minute ||
		cfg.Support.NoticeFile != "/tmp/synthetic-support-notice.json" {
		t.Fatalf("config = %+v / %+v", cfg.Notifications, cfg.Support)
	}
}

func TestStage5AFailClosedValidation(t *testing.T) {
	base := []string{
		"INSTEADLY_NOTIFICATIONS_ENABLED=true",
		"INSTEADLY_NOTIFICATIONS_POLICY_FILE=/tmp/synthetic-policy.json",
		"INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER=log",
		"INSTEADLY_NOTIFICATIONS_EMAIL_FROM=noreply@example.test",
		"INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY=synthetic-secret",
		"INSTEADLY_AUTH_MODE=firebase",
		"INSTEADLY_FIREBASE_PROJECT_ID=demo",
		"INSTEADLY_FIREBASE_API_KEY=public-key",
		"INSTEADLY_FIREBASE_AUTH_DOMAIN=demo.example.test",
		"INSTEADLY_FIREBASE_APP_ID=app-id",
		"INSTEADLY_PUBLIC_SITE_ORIGIN=https://app.example.test",
		"INSTEADLY_SUPPORT_ENABLED=true",
	}
	cases := map[string][]string{
		"notifications without policy":              {"INSTEADLY_NOTIFICATIONS_ENABLED=true"},
		"fake provider selector":                    {"INSTEADLY_NOTIFICATIONS_ENABLED=true", "INSTEADLY_NOTIFICATIONS_POLICY_FILE=/tmp/p.json", "INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER=fake"},
		"email without from":                        {"INSTEADLY_NOTIFICATIONS_ENABLED=true", "INSTEADLY_NOTIFICATIONS_POLICY_FILE=/tmp/p.json", "INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER=log", "INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY=k", "INSTEADLY_PUBLIC_SITE_ORIGIN=https://app.example.test"},
		"email without hash key":                    {"INSTEADLY_NOTIFICATIONS_ENABLED=true", "INSTEADLY_NOTIFICATIONS_POLICY_FILE=/tmp/p.json", "INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER=log", "INSTEADLY_NOTIFICATIONS_EMAIL_FROM=noreply@example.test", "INSTEADLY_PUBLIC_SITE_ORIGIN=https://app.example.test"},
		"email without origin":                      {"INSTEADLY_NOTIFICATIONS_ENABLED=true", "INSTEADLY_NOTIFICATIONS_POLICY_FILE=/tmp/p.json", "INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER=log", "INSTEADLY_NOTIFICATIONS_EMAIL_FROM=noreply@example.test", "INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY=k"},
		"email without notifications":               {"INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER=log", "INSTEADLY_NOTIFICATIONS_POLICY_FILE=/tmp/p.json", "INSTEADLY_NOTIFICATIONS_EMAIL_FROM=noreply@example.test", "INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY=k"},
		"support without firebase":                  {"INSTEADLY_SUPPORT_ENABLED=true"},
		"support ttl too large":                     {"INSTEADLY_SUPPORT_ENABLED=true", "INSTEADLY_AUTH_MODE=firebase", "INSTEADLY_SUPPORT_MAX_GRANT_TTL=25h"},
		"support ttl not positive":                  {"INSTEADLY_SUPPORT_ENABLED=true", "INSTEADLY_AUTH_MODE=firebase", "INSTEADLY_SUPPORT_MAX_GRANT_TTL=0s"},
		"negative expiry interval":                  {"INSTEADLY_CREDIT_EXPIRY_INTERVAL=-1m"},
		"zero tick":                                 {"INSTEADLY_NOTIFICATIONS_TICK=0s"},
		"production notifications without approval": append(append([]string{}, base...), "INSTEADLY_ENVIRONMENT=production"),
	}
	for name, environ := range cases {
		if _, err := load("", environ); err == nil {
			t.Errorf("%s: expected validation failure", name)
		}
	}
	// The explicit failure must not echo a secret value.
	_, err := load("", []string{
		"INSTEADLY_NOTIFICATIONS_ENABLED=true", "INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER=log",
		"INSTEADLY_NOTIFICATIONS_EMAIL_FROM=noreply@example.test",
		"INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY=super-secret-value",
	})
	if err == nil || strings.Contains(err.Error(), "super-secret-value") {
		t.Fatalf("error leaked secret or did not fail: %v", err)
	}
}
