package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	idfake "github.com/artemidius/insteadly/internal/adapters/identity/fake"
	legalfake "github.com/artemidius/insteadly/internal/adapters/legal/fake"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/publicsite"
)

func firebaseAppConfig(t *testing.T) config.Config {
	t.Helper()
	cfg := testConfig(t)
	cfg.Auth = config.Auth{
		Mode:       "firebase",
		SessionTTL: time.Hour,
		CookieName: "insteadly_session",
		BcryptCost: 3, // invalid for bcrypt: proves firebase mode builds no hasher
		Methods:    []string{"password", "google"},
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
	source, err := catalogueembedded.New()
	if err != nil {
		t.Fatal(err)
	}
	site, err := publicsite.New(cfg.PublicSite, source)
	if err != nil {
		t.Fatal(err)
	}
	// Production startup now refuses local storage and a missing HTTPS origin before the
	// legal gate. The normal suite has no database, so exercise the production legal gate
	// directly with the shipped provisional content.
	err = site.ValidateProductionLegal()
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

func TestProductionAppRefusesLocalStorageAndMissingHTTPSOrigin(t *testing.T) {
	cfg := firebaseAppConfig(t)
	cfg.Environment = "production"
	_, err := New(cfg)
	if err == nil || !strings.Contains(err.Error(), "production requires storage.provider=postgres") {
		t.Fatalf("production local storage err = %v", err)
	}
	t.Logf("production startup refused: %v", err)

	cfg = firebaseAppConfig(t)
	cfg.Environment = "production"
	cfg.Storage.Provider = "postgres"
	cfg.Storage.Postgres.DSN = "postgres://insteadly:test@127.0.0.1:5432/insteadly?sslmode=disable"
	_, err = New(cfg)
	if err == nil || !strings.Contains(err.Error(), "production requires http.public_url") {
		t.Fatalf("production missing HTTPS origin err = %v", err)
	}
	t.Logf("production startup refused: %v", err)
}

func TestProductionFirebaseAdminCredentialsGate(t *testing.T) {
	cfg := firebaseAppConfig(t)
	cfg.Environment = "production"
	legal := legalfake.New()
	store, err := local.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := validateFirebaseStartupWithLegal(cfg, legal, "en", store); err != nil {
		t.Fatalf("production with readable/ADC Admin credentials: %v", err)
	}

	cfg.Firebase.CredentialsFile = filepath.Join(t.TempDir(), "missing-service-account.json")
	if err := validateFirebaseStartupWithLegal(cfg, legal, "en", store); err == nil ||
		!strings.Contains(err.Error(), "firebase admin credentials file is not readable") {
		t.Fatalf("production unreadable credentials err = %v", err)
	}

	path := filepath.Join(t.TempDir(), "service-account.json")
	if err := os.WriteFile(path, []byte(`{"type":"service_account"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.Firebase.CredentialsFile = path
	if err := validateFirebaseStartupWithLegal(cfg, legal, "en", store); err != nil {
		t.Fatalf("production readable credentials: %v", err)
	}
	// Empty credentials deliberately select ADC; the mandatory Admin initialization below
	// still aborts startup when ADC is unavailable.
	cfg.Firebase.CredentialsFile = ""
	if err := validateFirebaseStartupWithLegal(cfg, legal, "en", store); err != nil {
		t.Fatalf("production ADC selection: %v", err)
	}
}

func TestFirebaseAdminInitializationFailureAbortsStartup(t *testing.T) {
	old := identityProviderBuilder
	identityProviderBuilder = func(context.Context, config.Firebase) (ports.IdentityProvider, error) {
		return nil, errors.New("synthetic admin init failure")
	}
	t.Cleanup(func() { identityProviderBuilder = old })
	if _, err := New(firebaseAppConfig(t)); err == nil ||
		!strings.Contains(err.Error(), "identity provider: synthetic admin init failure") {
		t.Fatalf("Admin initialization failure err = %v", err)
	}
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
}
