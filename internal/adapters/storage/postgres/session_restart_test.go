//go:build postgres

package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	idfake "github.com/artemidius/insteadly/internal/adapters/identity/fake"
	legalfake "github.com/artemidius/insteadly/internal/adapters/legal/fake"
	pgstore "github.com/artemidius/insteadly/internal/adapters/storage/postgres"
	coreauth "github.com/artemidius/insteadly/internal/core/auth"
	"github.com/artemidius/insteadly/internal/core/domain"
)

// TestFirebaseSessionSurvivesStoreReopen proves the Stage 7B durable session contract at
// the Firebase service boundary: the opaque app session (its sha256 hash) is stored in
// Postgres, survives closing and reopening the store, and remains revoked after logout.
func TestFirebaseSessionSurvivesStoreReopen(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	provider := idfake.New()
	now := time.Now()
	provider.AddToken("restart-id-token", domain.VerifiedIdentity{
		UID:            "restart-uid",
		Email:          "restart@example.test",
		EmailVerified:  true,
		SignInProvider: "password",
		AuthTime:       now,
		IssuedAt:       now,
		ExpiresAt:      now.Add(10 * time.Minute),
	})
	legal := legalfake.New()
	service := coreauth.NewFirebaseService(store, store, provider, legal, time.Hour)
	user, rawSession, created, err := service.Exchange(ctx, "restart-id-token", legal.Docs)
	if err != nil || !created || rawSession == "" {
		t.Fatalf("Exchange: created=%v session=%q err=%v", created, rawSession, err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}

	reopened, err := pgstore.New(ctx, pgstore.Config{DSN: testDSN})
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	service2 := coreauth.NewFirebaseService(reopened, reopened, provider, legal, time.Hour)
	got, err := service2.Authenticate(ctx, rawSession)
	if err != nil {
		t.Fatalf("Authenticate after reopen: %v", err)
	}
	if got.ID != user.ID || got.Email != user.Email {
		t.Fatalf("authenticated user = %s/%s, want %s/%s", got.ID, got.Email, user.ID, user.Email)
	}
	if err := service2.Logout(ctx, rawSession); err != nil {
		t.Fatalf("Logout after reopen: %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatalf("close reopened store: %v", err)
	}

	finalStore, err := pgstore.New(ctx, pgstore.Config{DSN: testDSN})
	if err != nil {
		t.Fatalf("open final store: %v", err)
	}
	t.Cleanup(func() { _ = finalStore.Close() })
	service3 := coreauth.NewFirebaseService(finalStore, finalStore, provider, legal, time.Hour)
	if _, err := service3.Authenticate(ctx, rawSession); !errors.Is(err, coreauth.ErrUnauthenticated) {
		t.Fatalf("Authenticate after logout/reopen err = %v, want ErrUnauthenticated", err)
	}
}
