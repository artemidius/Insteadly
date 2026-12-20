package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	emailresend "github.com/artemidius/insteadly/internal/adapters/email/resend"
	"github.com/artemidius/insteadly/internal/core/config"
)

func TestStage6FWiresResendAndFailsSafelyWithoutKey(t *testing.T) {
	cfg := testConfig(t)
	cfg.Notifications = config.Notifications{
		Enabled: true, PolicyFile: writeSyntheticPolicy(t), Tick: time.Second,
		EmailProvider: "resend", EmailFrom: "contact@insteadly.org",
		EmailHashKey: "synthetic-hash-key", ResendAPIKey: "re_synthetic_secret_key",
	}
	cfg.PublicSite.Origin = "https://insteadly.org"
	a, err := New(cfg)
	if err != nil {
		t.Fatalf("New with resend: %v", err)
	}
	if a.Notifications == nil || a.Notifications.Sender == nil || !a.Notifications.EmailAvailable() {
		t.Fatal("resend sender was not wired")
	}
	if _, ok := a.Notifications.Sender.(*emailresend.Sender); !ok {
		t.Fatalf("sender type = %T, want *resend.Sender", a.Notifications.Sender)
	}

	// A hand-built config with the provider selected but no key must fail startup,
	// without echoing the hash key or any other configured secret.
	cfg.Notifications.ResendAPIKey = ""
	_, err = New(cfg)
	if err == nil {
		t.Fatal("resend without a key must fail startup")
	}
	if !strings.Contains(err.Error(), "resend: api key is required") {
		t.Fatalf("missing key error = %v", err)
	}
	if strings.Contains(err.Error(), "synthetic-hash-key") {
		t.Fatalf("startup error leaked a secret: %v", err)
	}

	// Production still fails closed: a development policy/approval cannot open the
	// production gate, and the production store/legal prerequisites are unchanged.
	cfg.Environment = "production"
	cfg.Notifications.ResendAPIKey = "re_synthetic_secret_key"
	if _, err := New(cfg); err == nil {
		t.Fatal("production notifications must fail closed without the approved gate and store")
	}
}

func TestProductionNotificationCompositionFailsFastWithoutApprovedInputs(t *testing.T) {
	cfg := testConfig(t)
	cfg.Environment = "production"
	cfg.Notifications = config.Notifications{
		Enabled: true, PolicyFile: writeSyntheticPolicy(t), Tick: time.Second,
		EmailProvider: "resend", EmailFrom: "contact@insteadly.org",
		EmailHashKey: "synthetic-hash-key", ResendAPIKey: "re_synthetic_secret_key",
	}
	cfg.PublicSite.Origin = "https://insteadly.org"
	if _, err := New(cfg); err == nil || !strings.Contains(err.Error(), "approval file is required") {
		t.Fatalf("production without approval error = %v", err)
	}
	cfg.Notifications.ApprovalFile = filepath.Join(t.TempDir(), "notifications-approval.json")
	if _, err := New(cfg); err == nil || !strings.Contains(err.Error(), "webhook signing secret") {
		t.Fatalf("production without feedback secret error = %v", err)
	}
	cfg.Notifications.ResendWebhookSecret = "whsec_synthetic_secret"
	// The early notification gate is satisfied; the unchanged production store gate
	// still refuses this local development composition.
	if _, err := New(cfg); err == nil || !strings.Contains(err.Error(), "production requires storage.provider=postgres") {
		t.Fatalf("production store gate error = %v", err)
	}
}
