//go:build postgres

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	idfake "github.com/artemidius/insteadly/internal/adapters/identity/fake"
	legalfake "github.com/artemidius/insteadly/internal/adapters/legal/fake"
	pgstore "github.com/artemidius/insteadly/internal/adapters/storage/postgres"
	"github.com/artemidius/insteadly/internal/app"
	coreauth "github.com/artemidius/insteadly/internal/core/auth"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// TestPostgresSessionSurvivesHandlerRestart is the HTTP-layer Stage 7B durability proof:
// a production-config exchange opens a Postgres session, the handler and store are torn
// down, a fresh store/handler against the same DSN authenticates the same cookie through
// /api/v1/auth/me, and logout remains revoked across another reopen.
func TestPostgresSessionSurvivesHandlerRestart(t *testing.T) {
	ctx := context.Background()
	container, err := tcpostgres.Run(ctx, "postgres:16-alpine",
		tcpostgres.WithDatabase("insteadly"),
		tcpostgres.WithUsername("insteadly"),
		tcpostgres.WithPassword("insteadly"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(90*time.Second),
		),
	)
	if err != nil {
		t.Fatalf("postgres testcontainer: %v", err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(container) })
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("postgres connection string: %v", err)
	}

	openStore := func() *pgstore.Store {
		t.Helper()
		store, err := pgstore.New(ctx, pgstore.Config{DSN: dsn})
		if err != nil {
			t.Fatalf("pgstore.New: %v", err)
		}
		if err := store.Migrate(ctx); err != nil {
			_ = store.Close()
			t.Fatalf("Migrate: %v", err)
		}
		return store
	}
	buildServer := func(store *pgstore.Store, provider *idfake.Fake, legal *legalfake.Source) *httptest.Server {
		t.Helper()
		cfg := firebaseConfigForTest(t)
		cfg.Environment = "production"
		cfg.HTTP.PublicURL = "https://insteadly.example.test"
		cfg.Storage.Provider = "postgres"
		cfg.Storage.Postgres.DSN = dsn
		service := coreauth.NewFirebaseService(store, store, provider, legal, cfg.Auth.SessionTTL)
		a := &app.App{
			Config:   cfg,
			Identity: service,
			Legal:    legal,
			Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
		}
		ts := httptest.NewServer(New(cfg, a, "test").Handler)
		return ts
	}
	provider := idfake.New()
	legal := legalfake.New()

	store := openStore()
	ts := buildServer(store, provider, legal)
	provider.AddToken("pg-restart-token", testIdentity("pg-restart-uid", "pg-restart@example.test", time.Now()))
	resp := exchange(t, ts, "pg-restart-token", true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("exchange status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	cookie := findCookie(t, resp, "insteadly_session")
	if cookie == nil || !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("production cookie = %+v", cookie)
	}
	var envelope struct {
		User domain.User `json:"user"`
	}
	if err := json.Unmarshal([]byte(readBody(t, resp)), &envelope); err != nil {
		t.Fatalf("decode exchange: %v", err)
	}
	if envelope.User.ID == "" {
		t.Fatal("exchange returned no user id")
	}
	ts.Close()
	if err := store.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}

	reopened := openStore()
	ts2 := buildServer(reopened, provider, legal)
	me := doWithCookie(t, ts2, http.MethodGet, "/api/v1/auth/me", "", cookie)
	if me.StatusCode != http.StatusOK {
		t.Fatalf("me after handler restart status = %d: %s", me.StatusCode, readBody(t, me))
	}
	var meEnvelope struct {
		User domain.User `json:"user"`
	}
	if err := json.Unmarshal([]byte(readBody(t, me)), &meEnvelope); err != nil {
		t.Fatalf("decode me: %v", err)
	}
	if meEnvelope.User.ID != envelope.User.ID {
		t.Fatalf("me user = %s, want %s", meEnvelope.User.ID, envelope.User.ID)
	}
	logout := doWithCookie(t, ts2, http.MethodPost, "/api/v1/auth/logout", "", cookie)
	if logout.StatusCode != http.StatusNoContent {
		t.Fatalf("logout status = %d, want 204", logout.StatusCode)
	}
	cleared := findCookie(t, logout, "insteadly_session")
	if cleared == nil || cleared.MaxAge >= 0 || !cleared.Secure || !cleared.HttpOnly ||
		cleared.SameSite != http.SameSiteLaxMode {
		t.Fatalf("logout cookie = %+v", cleared)
	}
	if after := doWithCookie(t, ts2, http.MethodGet, "/api/v1/auth/me", "", cookie); after.StatusCode != http.StatusUnauthorized {
		t.Fatalf("me after logout status = %d, want 401", after.StatusCode)
	}
	ts2.Close()
	if err := reopened.Close(); err != nil {
		t.Fatalf("close reopened store: %v", err)
	}

	revokedStore := openStore()
	ts3 := buildServer(revokedStore, provider, legal)
	t.Cleanup(func() {
		ts3.Close()
		_ = revokedStore.Close()
	})
	if after := doWithCookie(t, ts3, http.MethodGet, "/api/v1/auth/me", "", cookie); after.StatusCode != http.StatusUnauthorized {
		t.Fatalf("me after logout/reopen status = %d, want 401", after.StatusCode)
	}
}

// TestPostgresSessionDrillServer is the optional local process-restart drill server from
// docs/runbooks/session-restart-drill.md. It is skipped unless INSTEADLY_POSTGRES_DRILL=1
// and uses an owner-supplied local Postgres DSN, the test-only identity/legal fixtures and
// an HTTP listener. It is not a production server, has no product switch and must not be
// pointed at production data.
func TestPostgresSessionDrillServer(t *testing.T) {
	if os.Getenv("INSTEADLY_POSTGRES_DRILL") != "1" {
		t.Skip("local session restart drill fixture; not part of the normal/postgres suite")
	}
	dsn := os.Getenv("INSTEADLY_POSTGRES_DSN")
	if dsn == "" {
		t.Fatal("INSTEADLY_POSTGRES_DSN is required for the local drill")
	}
	addr := os.Getenv("INSTEADLY_DRILL_ADDR")
	if addr == "" {
		addr = "127.0.0.1:18090"
	}
	ctx := context.Background()
	store, err := pgstore.New(ctx, pgstore.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("pgstore.New: %v", err)
	}
	if err := store.Migrate(ctx); err != nil {
		_ = store.Close()
		t.Fatalf("Migrate: %v", err)
	}
	defer func() { _ = store.Close() }()
	cfg := firebaseConfigForTest(t)
	cfg.Environment = "development"
	cfg.HTTP.Addr = addr
	cfg.HTTP.PublicURL = "http://" + addr
	cfg.Storage.Provider = "postgres"
	cfg.Storage.Postgres.DSN = dsn
	provider := idfake.New()
	provider.SetTokenResolver(func(raw string) (domain.VerifiedIdentity, error) {
		if !strings.HasPrefix(raw, "local-drill:") {
			return domain.VerifiedIdentity{}, ports.ErrIdentityTokenInvalid
		}
		uid := strings.TrimPrefix(raw, "local-drill:")
		if uid == "" {
			return domain.VerifiedIdentity{}, ports.ErrIdentityIncomplete
		}
		now := time.Now()
		return domain.VerifiedIdentity{
			UID:            uid,
			Email:          uid + "@example.test",
			EmailVerified:  true,
			SignInProvider: "password",
			AuthTime:       now,
			IssuedAt:       now,
			ExpiresAt:      now.Add(time.Hour),
		}, nil
	})
	legal := legalfake.New()
	service := coreauth.NewFirebaseService(store, store, provider, legal, cfg.Auth.SessionTTL)
	a := &app.App{
		Config:   cfg,
		Identity: service,
		Legal:    legal,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	fmt.Printf("local session drill listening on http://%s\n", addr)
	if err := http.ListenAndServe(addr, New(cfg, a, "local-drill").Handler); err != nil {
		t.Fatalf("drill server: %v", err)
	}
}
