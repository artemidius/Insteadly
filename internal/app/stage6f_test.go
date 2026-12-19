package app

import (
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

	// Production refuses notifications even when the development Resend sender is
	// fully configured; the production refusal is unchanged by Stage 6F.
	cfg.Environment = "production"
	cfg.Notifications.ResendAPIKey = "re_synthetic_secret_key"
	if _, err := New(cfg); err == nil || !strings.Contains(err.Error(), "refused in production") {
		t.Fatalf("production resend error = %v", err)
	}
}
