package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/config"
)

func writeSyntheticPolicy(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "synthetic-notification-policy.json")
	body := `{"version":"synthetic-test-policy-1","defaults":{"call_outcomes":{"email":false,"in_app":true},"credit_expiry":{"email":false,"in_app":true}},"credit_expiry_reminder_lead":"P1D"}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestStage5ADefaultsAreOffAndPolicyIsRequired(t *testing.T) {
	cfg := testConfig(t)
	a, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if a.Notifications != nil || a.Support != nil {
		t.Fatal("notifications/support must be nil by default")
	}
	cfg.Notifications = config.Notifications{
		Enabled: true, PolicyFile: "", Tick: time.Second, EmailProvider: "off",
	}
	if _, err := New(cfg); err == nil {
		t.Fatal("notifications enabled without a policy file must fail closed")
	}
	cfg.Notifications.PolicyFile = filepath.Join(t.TempDir(), "missing.json")
	if _, err := New(cfg); err == nil {
		t.Fatal("missing policy file must fail closed")
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte(`{"version":"v1","defaults":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.Notifications.PolicyFile = bad
	if _, err := New(cfg); err == nil {
		t.Fatal("invalid policy must fail closed")
	}
}

func TestStage5AWiresNotificationsWithoutLiveEmailAndRequiresProductionGate(t *testing.T) {
	cfg := testConfig(t)
	cfg.Notifications = config.Notifications{
		Enabled: true, PolicyFile: writeSyntheticPolicy(t), Tick: time.Second, EmailProvider: "off",
	}
	a, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if a.Notifications == nil || a.Notifications.Sender != nil {
		t.Fatalf("notifications=%v sender=%v", a.Notifications, a.Notifications.Sender)
	}
	if a.Notifications.EmailAvailable() {
		t.Fatal("email must be off with provider off")
	}
	// The log sender is no-network and only wired when explicitly configured.
	cfg.Notifications.EmailProvider = "log"
	cfg.Notifications.EmailFrom = "noreply@example.test"
	cfg.Notifications.EmailHashKey = "synthetic-secret-key"
	cfg.PublicSite.Origin = "https://app.example.test"
	a, err = New(cfg)
	if err != nil {
		t.Fatalf("New with log email: %v", err)
	}
	if a.Notifications == nil || a.Notifications.Sender == nil || !a.Notifications.EmailAvailable() {
		t.Fatal("log sender was not wired")
	}
	// The fake provider is never config-selectable.
	cfg.Notifications.EmailProvider = "fake"
	if _, err := New(cfg); err == nil {
		t.Fatal("fake provider must not be config-selectable")
	}
	// Production keeps the Stage 5A notification path fail-closed without its explicit
	// approval/legal inputs; support remains refused in production.
	cfg.Environment = "production"
	cfg.Notifications.EmailProvider = "off"
	if _, err := New(cfg); err == nil {
		t.Fatal("production notifications must remain gated/refused without approved inputs")
	}
	cfg.Notifications = config.Notifications{}
	cfg.Support = config.Support{Enabled: true, MaxGrantTTL: time.Hour}
	cfg.Auth.Mode = "firebase"
	if _, err := New(cfg); err == nil {
		t.Fatal("production support must be refused")
	}
}
