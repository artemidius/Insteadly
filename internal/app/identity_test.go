package app

import (
	"context"
	"strings"
	"testing"
	"time"

	idfake "github.com/artemidius/insteadly/internal/adapters/identity/fake"
	legalfake "github.com/artemidius/insteadly/internal/adapters/legal/fake"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func firebaseAppConfig(t *testing.T) config.Config {
	t.Helper()
	cfg := testConfig(t)
	cfg.Auth = config.Auth{
		Mode:       "firebase",
		SessionTTL: time.Hour,
		CookieName: "insteadly_session",
		BcryptCost: 3, // invalid for bcrypt: proves firebase mode builds no hasher
		Methods:    []string{"password", "phone"},
	}
	cfg.Firebase = config.Firebase{
		ProjectID:  "demo-insteadly",
		APIKey:     "public-test-key",
		AuthDomain: "demo-insteadly.firebaseapp.com",
		AppID:      "1:123456:web:abcdef",
	}
	return cfg
}

func stubIdentityBuilder(t *testing.T) {
	t.Helper()
	old := identityProviderBuilder
	identityProviderBuilder = func(context.Context, config.Firebase) (ports.IdentityProvider, error) {
		return idfake.New(), nil
	}
	t.Cleanup(func() { identityProviderBuilder = old })
}

func TestFirebaseAppWiresIdentityWithoutPasswordHasher(t *testing.T) {
	stubIdentityBuilder(t)
	cfg := firebaseAppConfig(t)
	a, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = a.Close(ctx)
		_ = a.CloseStorage()
	})
	if a.Auth != nil {
		t.Error("firebase mode must leave the legacy password service nil")
	}
	if a.Identity == nil {
		t.Fatal("firebase identity service is nil")
	}
	if a.Auth == nil && a.Identity.SessionTTL() != time.Hour {
		t.Errorf("session ttl = %v", a.Identity.SessionTTL())
	}
	if a.Legal == nil {
		t.Error("legal source is not wired")
	}
}

func TestProductionAppRefusesUnsupportedModes(t *testing.T) {
	stubIdentityBuilder(t)
	store, err := local.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	legal := legalfake.New()
	cfg := firebaseAppConfig(t)
	cfg.Environment = "production"
	cfg.Firebase.EmulatorHost = "127.0.0.1:9099"
	if err := validateFirebaseStartupWithLegal(cfg, legal, "en", store); err == nil || !strings.Contains(err.Error(), "emulator") {
		t.Fatalf("production emulator err = %v", err)
	}

	cfg = testConfig(t)
	cfg.Environment = "production"
	cfg.Auth = config.Auth{Mode: "cookie", SessionTTL: time.Hour, CookieName: "insteadly_session", BcryptCost: 4}
	if err := validateFirebaseStartupWithLegal(cfg, legal, "en", store); err == nil || !strings.Contains(err.Error(), "firebase") {
		t.Fatalf("production cookie err = %v", err)
	}
}

func TestProductionAppFailsClosedOnProvisionalLegalContent(t *testing.T) {
	stubIdentityBuilder(t)
	cfg := firebaseAppConfig(t)
	cfg.Environment = "production"
	_, err := New(cfg)
	if err == nil || !strings.Contains(err.Error(), "production legal gate") {
		t.Fatalf("production legal gate err = %v", err)
	}
	t.Logf("production startup refused: %v", err)
	a, err := New(firebaseAppConfig(t))
	if err != nil {
		t.Fatalf("development fixture content must still start: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = a.Close(ctx)
		_ = a.CloseStorage()
	})
}

func TestProductionRequiresReviewedLegalAndNoLegacyPasswords(t *testing.T) {
	cfg := firebaseAppConfig(t)
	cfg.Environment = "production"
	store, err := local.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	legal := legalfake.New()
	if err := validateFirebaseStartupWithLegal(cfg, legal, "en", store); err != nil {
		t.Fatalf("production with reviewed fixture legal: %v", err)
	}
	if _, err := store.CreateUser(context.Background(), "legacy@example.test", "hash"); err != nil {
		t.Fatal(err)
	}
	if err := validateFirebaseStartupWithLegal(cfg, legal, "en", store); err == nil ||
		!strings.Contains(err.Error(), "legacy password") {
		t.Fatalf("legacy password guard err = %v", err)
	}
	legal.Err = ports.ErrLegalUnavailable
	if err := validateFirebaseStartupWithLegal(cfg, legal, "en", store); err == nil ||
		!strings.Contains(err.Error(), "legal gate") {
		t.Fatalf("legal guard err = %v", err)
	}
	cfg.Auth.TestPhoneFallback = true
	if err := validateFirebaseStartupWithLegal(cfg, legal, "en", store); err == nil ||
		!strings.Contains(err.Error(), "test phone fallback") {
		t.Fatalf("production test phone fallback err = %v", err)
	}
}
