package httpapi_test

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	directoryfixture "github.com/artemidius/insteadly/internal/adapters/directory/fixture"
	idfake "github.com/artemidius/insteadly/internal/adapters/identity/fake"
	intakefake "github.com/artemidius/insteadly/internal/adapters/intake/fake"
	legalfake "github.com/artemidius/insteadly/internal/adapters/legal/fake"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/app"
	coreauth "github.com/artemidius/insteadly/internal/core/auth"
	"github.com/artemidius/insteadly/internal/core/callcard"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/intake"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/httpapi"
	"github.com/artemidius/insteadly/internal/publicsite"
)

const e2ePhone = "+99900000000"

// e2eVerifyToken is the test-only resolver used by the fake provider. Tokens are
// base64url JSON claims prefixed with "e2e.". It exists only in this test process and
// makes no signature/revocation claims; no production config can select it.
type e2eClaims struct {
	UID           string `json:"uid"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Phone         string `json:"phone,omitempty"`
	SignProvider  string `json:"provider,omitempty"`
	AuthTime      int64  `json:"auth_time"`
	IssuedAt      int64  `json:"iat"`
	ExpiresAt     int64  `json:"exp"`
}

func makeE2EToken(claims e2eClaims) string {
	data, _ := json.Marshal(claims)
	return "e2e." + base64.RawURLEncoding.EncodeToString(data)
}

func e2eVerifyToken(raw string) (domain.VerifiedIdentity, error) {
	if !strings.HasPrefix(raw, "e2e.") {
		return domain.VerifiedIdentity{}, ports.ErrIdentityTokenInvalid
	}
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(raw, "e2e."))
	if err != nil {
		return domain.VerifiedIdentity{}, ports.ErrIdentityTokenInvalid
	}
	var claims e2eClaims
	if err := json.Unmarshal(data, &claims); err != nil {
		return domain.VerifiedIdentity{}, ports.ErrIdentityTokenInvalid
	}
	if claims.UID == "" || claims.Email == "" {
		return domain.VerifiedIdentity{}, ports.ErrIdentityIncomplete
	}
	expires := time.Unix(claims.ExpiresAt, 0)
	if !time.Now().Before(expires) {
		return domain.VerifiedIdentity{}, ports.ErrIdentityTokenInvalid
	}
	return domain.VerifiedIdentity{
		UID:            claims.UID,
		Email:          claims.Email,
		EmailVerified:  claims.EmailVerified,
		PhoneNumber:    claims.Phone,
		SignInProvider: claims.SignProvider,
		AuthTime:       time.Unix(claims.AuthTime, 0),
		IssuedAt:       time.Unix(claims.IssuedAt, 0),
		ExpiresAt:      expires,
	}, nil
}

// TestE2EAccountFixtureServer is a test-only browser fixture. It serves the real embedded
// SPA/API with the fake legal source and an opaque-token test verifier, plus a
// test-only seeded app-session endpoint. It is skipped in normal test runs.
func TestE2EAccountFixtureServer(t *testing.T) {
	if os.Getenv("INSTEADLY_E2E_ACCOUNT_FIXTURE") != "1" {
		t.Skip("only started by the Playwright webServer fixture")
	}
	port := os.Getenv("INSTEADLY_E2E_ACCOUNT_PORT")
	if port == "" {
		port = "18082"
	}
	cfg := config.Config{
		Environment: "development",
		HTTP:        config.HTTP{Addr: "127.0.0.1:" + port, PublicURL: "http://127.0.0.1:" + port},
		Telephony:   config.Telephony{Provider: "stub"},
		STT:         config.STT{Provider: "stub"},
		TTS:         config.TTS{Provider: "stub"},
		Dialogue:    config.Dialogue{Provider: "stub"},
		Storage:     config.Storage{Provider: "local", Local: config.Local{Dir: t.TempDir()}},
		Auth: config.Auth{
			Mode:       "firebase",
			SessionTTL: time.Hour,
			CookieName: "insteadly_session",
			BcryptCost: 4,
			Methods:    []string{"password", "phone"},
		},
		Firebase: config.Firebase{
			ProjectID:  "demo-insteadly",
			APIKey:     "public-e2e-key",
			AuthDomain: "demo-insteadly.firebaseapp.com",
			AppID:      "1:123456:web:e2e",
		},
		PublicSite: config.PublicSite{Origin: "http://127.0.0.1:" + port, AnalyticsProvider: "off"},
		Log:        config.Log{Level: "error", Format: "text"},
	}
	store, err := local.New(cfg.Storage.Local.Dir)
	if err != nil {
		t.Fatalf("local.New: %v", err)
	}
	testCatalogue, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	site, err := publicsite.New(cfg.PublicSite, testCatalogue)
	if err != nil {
		t.Fatal(err)
	}
	legal := legalfake.New()
	provider := idfake.New()
	provider.SetTokenResolver(e2eVerifyToken)
	identity := coreauth.NewFirebaseService(store, store, provider, legal, cfg.Auth.SessionTTL)
	// Test-only 3A composition: synthetic directory fixture, enabled fixture market and
	// deterministic assistant. No environment switch can select any of these.
	syntheticDirectory, err := directoryfixture.New()
	if err != nil {
		t.Fatal(err)
	}
	directoryService := &directory.Service{Reader: syntheticDirectory, Catalogue: testCatalogue, AllowSynthetic: true}
	callCardService := &callcard.Service{
		Store:           store,
		Directory:       directoryService,
		Catalogue:       testCatalogue,
		Legal:           legal,
		MaxCreditSpend:  1,
		ReviewedLocales: []string{"en"},
	}
	assistantService := &intake.Service{
		Assistant:        intakefake.New(),
		Validator:        callCardService,
		RateLimitPerHour: 1000,
		Timeout:          2 * time.Second,
	}
	application := &app.App{
		Config:      cfg,
		Storage:     store,
		Identity:    identity,
		Legal:       legal,
		PublicSite:  site,
		Catalogue:   testCatalogue,
		Directory:   directoryService,
		CallCards:   callCardService,
		Assistant:   assistantService,
		CallConsent: legal,
		Log:         slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	apiServer := httpapi.New(cfg, application, "e2e")

	mux := http.NewServeMux()
	// Test-only switches for the browser journeys: the call-consent shipping scope is
	// absent by default in production, so the fixture can simulate it becoming
	// unavailable, and the assistant can be switched off. No production route exists.
	mux.HandleFunc("/__e2e/call-consent", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("mode") {
		case "unavailable":
			legal.CallDocs = nil
		default:
			legal.CallDocs = legalfake.New().CallDocs
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__e2e/assistant", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("mode") {
		case "off":
			assistantService.Assistant = nil
		default:
			assistantService.Assistant = intakefake.New()
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__e2e/seed-session", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		email := strings.TrimSpace(query.Get("email"))
		uid := strings.TrimSpace(query.Get("uid"))
		if email == "" || uid == "" {
			http.Error(w, "email and uid are required", http.StatusBadRequest)
			return
		}
		now := time.Now().UTC()
		claims := e2eClaims{
			UID:           uid,
			Email:         email,
			EmailVerified: true,
			SignProvider:  "password",
			AuthTime:      now.Unix(),
			IssuedAt:      now.Unix(),
			ExpiresAt:     now.Add(10 * time.Minute).Unix(),
		}
		if query.Get("phone") == "verified" {
			claims.Phone = e2ePhone
		}
		docs, err := legal.RequiredLegalDocuments(r.Context(), "en")
		if err != nil {
			http.Error(w, "legal fixture unavailable", http.StatusInternalServerError)
			return
		}
		accepted := make([]domain.LegalDocumentVersion, 0, len(docs))
		for _, doc := range docs {
			accepted = append(accepted, domain.LegalDocumentVersion{ID: doc.ID, Version: doc.Version})
		}
		_, session, _, err := identity.Exchange(r.Context(), makeE2EToken(claims), accepted)
		if err != nil {
			http.Error(w, "seed exchange failed: "+err.Error(), http.StatusInternalServerError)
			return
		}
		http.SetCookie(w, &http.Cookie{
			Name:     cfg.Auth.CookieName,
			Value:    session,
			Path:     "/",
			MaxAge:   int(cfg.Auth.SessionTTL.Seconds()),
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
		})
		http.Redirect(w, r, "/app/account", http.StatusFound)
	})
	mux.Handle("/", apiServer.Handler)

	listener, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			t.Errorf("fixture server: %v", err)
		}
	}()
	t.Logf("account fixture listening on http://127.0.0.1:%s", port)
	select {}
}
