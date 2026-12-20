package config

import (
	"strings"
	"testing"
)

func resendNotificationEnv() []string {
	return []string{
		"INSTEADLY_NOTIFICATIONS_ENABLED=true",
		"INSTEADLY_NOTIFICATIONS_POLICY_FILE=/tmp/provisional-notifications-policy.json",
		"INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER=resend",
		"INSTEADLY_NOTIFICATIONS_EMAIL_FROM=contact@insteadly.org",
		"INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY=synthetic-hash-key",
		"INSTEADLY_RESEND_API_KEY=re_synthetic_secret_key",
		"INSTEADLY_PUBLIC_SITE_ORIGIN=https://insteadly.org",
	}
}

func TestResendProviderAcceptedWithSecretKeyOnly(t *testing.T) {
	cfg, err := load("", append(resendNotificationEnv(), "INSTEADLY_RESEND_API_KEY=  re_trimmed_key  "))
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Notifications.EmailProvider != "resend" || cfg.Notifications.ResendAPIKey != "re_trimmed_key" {
		t.Fatalf("notifications = %+v", cfg.Notifications)
	}
	if cfg.Notifications.EmailFrom != "contact@insteadly.org" {
		t.Errorf("email from = %q", cfg.Notifications.EmailFrom)
	}
	if !registry["INSTEADLY_RESEND_API_KEY"].secret {
		t.Error("INSTEADLY_RESEND_API_KEY must be registered as a secret")
	}
	summary := cfg.Summary()
	if summary["notifications.email_provider"] != "resend" ||
		summary["notifications.email_from"] != "contact@insteadly.org" ||
		summary["notifications.email_key_configured"] != true {
		t.Errorf("summary notification fields = %+v", summary)
	}
	if strings.Contains(toJSON(summary), "re_trimmed_key") {
		t.Error("summary leaked the Resend API key")
	}
}

func TestResendKeyValidationIsSafeAndRequired(t *testing.T) {
	missing := make([]string, 0, len(resendNotificationEnv()))
	for _, kv := range resendNotificationEnv() {
		if !strings.HasPrefix(kv, "INSTEADLY_RESEND_API_KEY=") {
			missing = append(missing, kv)
		}
	}
	_, err := load("", missing)
	if err == nil || !strings.Contains(err.Error(), "config: notifications.resend_api_key: required when notifications.email_provider=resend") {
		t.Fatalf("missing key error = %v", err)
	}
	for name, key := range map[string]string{
		"space":   "re_sentinel key",
		"tab":     "re_sentinel\tkey",
		"control": "re_sentinel\x01key",
	} {
		t.Run(name, func(t *testing.T) {
			env := missing
			env = append(append([]string{}, env...), "INSTEADLY_RESEND_API_KEY="+key)
			_, err := load("", env)
			if err == nil || !strings.Contains(err.Error(), "must not contain whitespace or control characters") {
				t.Fatalf("malformed key error = %v", err)
			}
			if strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "re_sentinel") {
				t.Errorf("error leaked the key: %v", err)
			}
		})
	}
}

func TestResendStillRequiresEnabledSenderHashAndOrigin(t *testing.T) {
	drop := func(prefix string) []string {
		out := make([]string, 0, len(resendNotificationEnv()))
		for _, kv := range resendNotificationEnv() {
			if !strings.HasPrefix(kv, prefix+"=") {
				out = append(out, kv)
			}
		}
		return out
	}
	for name, env := range map[string][]string{
		"notifications disabled": drop("INSTEADLY_NOTIFICATIONS_ENABLED"),
		"policy file":            drop("INSTEADLY_NOTIFICATIONS_POLICY_FILE"),
		"from":                   drop("INSTEADLY_NOTIFICATIONS_EMAIL_FROM"),
		"hash key":               drop("INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY"),
		"public origin":          drop("INSTEADLY_PUBLIC_SITE_ORIGIN"),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := load("", env); err == nil {
				t.Fatalf("invalid resend config accepted without %s", name)
			}
		})
	}
}

func TestResendProviderSelectorsAndProductionRefusal(t *testing.T) {
	for _, provider := range []string{"fake", "smtp", "RESEND"} {
		env := resendNotificationEnv()
		for i, kv := range env {
			if strings.HasPrefix(kv, "INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER=") {
				env[i] = "INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER=" + provider
			}
		}
		if _, err := load("", env); err == nil {
			t.Errorf("provider %q was accepted", provider)
		}
	}
	env := append(resendNotificationEnv(),
		"INSTEADLY_ENVIRONMENT=production",
		"INSTEADLY_AUTH_MODE=firebase",
		"INSTEADLY_FIREBASE_PROJECT_ID=demo",
		"INSTEADLY_FIREBASE_API_KEY=public-key",
		"INSTEADLY_FIREBASE_AUTH_DOMAIN=demo.example.test",
		"INSTEADLY_FIREBASE_APP_ID=app-id",
	)
	if _, err := load("", env); err == nil || !strings.Contains(err.Error(), "notifications.approval_file") {
		t.Fatalf("production resend error = %v", err)
	}
}

func TestEmailSenderAllowsDisplayNameButNotInjection(t *testing.T) {
	valid := []string{
		"contact@insteadly.org",
		"Insteadly <contact@insteadly.org>",
		"\"Insteadly, Inc.\" <contact@insteadly.org>",
	}
	for _, sender := range valid {
		env := resendNotificationEnv()
		for i, kv := range env {
			if strings.HasPrefix(kv, "INSTEADLY_NOTIFICATIONS_EMAIL_FROM=") {
				env[i] = "INSTEADLY_NOTIFICATIONS_EMAIL_FROM=" + sender
			}
		}
		cfg, err := load("", env)
		if err != nil {
			t.Errorf("sender %q rejected: %v", sender, err)
			continue
		}
		if cfg.Notifications.EmailFrom != sender {
			t.Errorf("sender %q normalized to %q", sender, cfg.Notifications.EmailFrom)
		}
	}
	invalid := []string{
		"contact@insteadly.org\r\nBcc: other@example.test",
		"contact @insteadly.org",
		"contact",
		"Insteadly <>",
		"",
	}
	for _, sender := range invalid {
		env := resendNotificationEnv()
		for i, kv := range env {
			if strings.HasPrefix(kv, "INSTEADLY_NOTIFICATIONS_EMAIL_FROM=") {
				env[i] = "INSTEADLY_NOTIFICATIONS_EMAIL_FROM=" + sender
			}
		}
		if _, err := load("", env); err == nil {
			t.Errorf("sender %q was accepted", sender)
		}
	}
}

func TestProductionNotificationsRequireApprovalAndFeedbackSecret(t *testing.T) {
	production := append(append([]string{}, resendNotificationEnv()...),
		"INSTEADLY_ENVIRONMENT=production",
		"INSTEADLY_AUTH_MODE=firebase",
		"INSTEADLY_FIREBASE_PROJECT_ID=demo",
		"INSTEADLY_FIREBASE_API_KEY=public-key",
		"INSTEADLY_FIREBASE_AUTH_DOMAIN=demo.example.test",
		"INSTEADLY_FIREBASE_APP_ID=app-id",
		"INSTEADLY_STORAGE_PROVIDER=postgres",
		"INSTEADLY_POSTGRES_DSN=postgres://synthetic:secret@127.0.0.1:5432/insteadly?sslmode=disable",
		"INSTEADLY_HTTP_PUBLIC_URL=https://app.example.test",
	)
	if _, err := load("", production); err == nil || !strings.Contains(err.Error(), "notifications.approval_file") {
		t.Fatalf("production without approval error = %v", err)
	}
	withApproval := append(append([]string{}, production...),
		"INSTEADLY_NOTIFICATIONS_APPROVAL_FILE=/synthetic/notifications-approval.json")
	if _, err := load("", withApproval); err == nil || !strings.Contains(err.Error(), "notifications.resend_webhook_secret") {
		t.Fatalf("production without webhook secret error = %v", err)
	}
	withSecret := append(append([]string{}, withApproval...),
		"INSTEADLY_RESEND_WEBHOOK_SECRET=whsec_synthetic_secret")
	// The notification-specific config gates are satisfied; startup still loads and
	// matches the policy, approval record and 7A legal gate before enabling anything.
	if _, err := load("", withSecret); err != nil {
		t.Fatalf("notification-enabled production config rejected: %v", err)
	}
	if _, err := load("", []string{"INSTEADLY_NOTIFICATIONS_APPROVAL_FILE=/synthetic/notifications-approval.json"}); err == nil ||
		!strings.Contains(err.Error(), "notifications.approval_file requires notifications.enabled") {
		t.Fatalf("approval without enabled error = %v", err)
	}
	if _, err := load("", []string{"INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER=log", "INSTEADLY_RESEND_WEBHOOK_SECRET=whsec_synthetic"}); err == nil {
		t.Fatal("webhook secret without resend accepted")
	}
}
