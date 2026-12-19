//go:build postgres

package postgres_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func pgFirebaseInput(uid, email string) domain.FirebaseUserInput {
	at := time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC)
	return domain.FirebaseUserInput{
		FirebaseUID:     uid,
		Email:           email,
		EmailVerified:   true,
		PhoneNumber:     "+99900000000",
		PhoneVerified:   true,
		PhoneVerifiedAt: &at,
	}
}

func TestIdentityRoundTripUpsertAndConflict(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	created, isNew, err := store.UpsertFirebaseUser(ctx, pgFirebaseInput("uid-1", "one@example.test"))
	if err != nil || !isNew {
		t.Fatalf("Upsert: new=%v err=%v", isNew, err)
	}
	if created.AuthSource != domain.AuthSourceFirebase || created.PasswordHash != "" ||
		created.FirebaseUID != "uid-1" || !created.EmailVerified || created.PhoneNumber != "+99900000000" ||
		!created.PhoneVerified || created.PhoneVerifiedAt == nil {
		t.Errorf("created = %+v", created)
	}
	got, err := store.GetUserByFirebaseUID(ctx, "uid-1")
	if err != nil || got.ID != created.ID {
		t.Fatalf("GetUserByFirebaseUID = %+v, %v", got, err)
	}
	changed := pgFirebaseInput("uid-1", "new@example.test")
	changed.PhoneNumber = ""
	changed.PhoneVerified = false
	changed.PhoneVerifiedAt = nil
	updated, isNew, err := store.UpsertFirebaseUser(ctx, changed)
	if err != nil || isNew {
		t.Fatalf("update upsert: new=%v err=%v", isNew, err)
	}
	if updated.ID != created.ID || updated.Email != "new@example.test" || updated.PhoneNumber != "" ||
		updated.PhoneVerified {
		t.Errorf("absent provider phone did not clear provider state: %+v", updated)
	}
	if _, err := store.GetUserByEmail(ctx, "one@example.test"); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("old email still resolves: %v", err)
	}

	if _, err := store.CreateUser(ctx, "legacy@example.test", "hash"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.UpsertFirebaseUser(ctx, pgFirebaseInput("uid-2", "LEGACY@example.test")); !errors.Is(err, ports.ErrAccountConflict) {
		t.Fatalf("email conflict err = %v", err)
	}
	if _, err := store.UpdateFirebaseIdentity(ctx, domain.NewUserID(), pgFirebaseInput("uid-1", "new@example.test")); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("update missing err = %v", err)
	}
	if _, err := store.UpdateFirebaseIdentity(ctx, created.ID, pgFirebaseInput("other-uid", "new@example.test")); !errors.Is(err, ports.ErrIdentityMismatch) {
		t.Fatalf("update mismatch err = %v", err)
	}

	// Nullable password is enforced for firebase rows.
	conn, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, `UPDATE users SET password_hash='should-fail' WHERE id=$1`, string(created.ID)); err == nil {
		t.Error("firebase user accepted a password hash")
	}
}

func TestIdentityAcceptancesAndOneTimeTokenConcurrency(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	user, _, err := store.UpsertFirebaseUser(ctx, pgFirebaseInput("uid-legal", "legal@example.test"))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	doc := domain.LegalDocumentVersion{ID: "privacy", Version: "v1", EffectiveDate: "2026-12-18"}
	if err := store.RecordLegalAcceptance(ctx, user.ID, doc, "en", at); err != nil {
		t.Fatal(err)
	}
	if err := store.RecordLegalAcceptance(ctx, user.ID, doc, "en", at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	accepted, err := store.ListLegalAcceptances(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(accepted) != 1 || accepted[0].DocumentID != "privacy" || accepted[0].Version != "v1" ||
		accepted[0].EffectiveDate != "2026-12-18" || accepted[0].Locale != "en" {
		t.Errorf("accepted = %+v", accepted)
	}
	doc2 := domain.LegalDocumentVersion{ID: "privacy", Version: "v2", EffectiveDate: "2026-12-19"}
	if err := store.RecordLegalAcceptance(ctx, user.ID, doc2, "en", at); err != nil {
		t.Fatal(err)
	}
	accepted, _ = store.ListLegalAcceptances(ctx, user.ID)
	if len(accepted) != 2 {
		t.Errorf("new version did not append: %d", len(accepted))
	}

	const workers = 8
	hash := strings.Repeat("d", 64)
	now := time.Now().UTC()
	start := make(chan struct{})
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- store.ConsumeIdentityToken(ctx, hash, now.Add(time.Minute), now)
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	successes := 0
	for err := range errs {
		if err == nil {
			successes++
		} else if !errors.Is(err, ports.ErrIdentityTokenReused) {
			t.Errorf("unexpected consume err = %v", err)
		}
	}
	if successes != 1 {
		t.Errorf("successful token consumes = %d, want 1", successes)
	}
}

func TestTestPhoneMarkerSurvivesAbsentProviderPhoneAndRealPhoneReplacesIt(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	user, _, err := store.UpsertFirebaseUser(ctx, pgFirebaseInput("uid-test-phone", "test-phone@example.test"))
	if err != nil {
		t.Fatal(err)
	}
	if !user.PhoneVerified {
		t.Fatalf("provider phone not initially verified: %+v", user)
	}
	at := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	marked, err := store.SetTestPhoneVerified(ctx, user.ID, "+99900000002", at)
	if err != nil {
		t.Fatal(err)
	}
	if !marked.PhoneTestVerified || marked.PhoneNumber != "+99900000002" || !marked.PhoneVerified {
		t.Fatalf("marker state = %+v", marked)
	}
	noPhone := pgFirebaseInput("uid-test-phone", "test-phone@example.test")
	noPhone.PhoneNumber = ""
	noPhone.PhoneVerified = false
	noPhone.PhoneVerifiedAt = nil
	preserved, err := store.UpdateFirebaseIdentity(ctx, user.ID, noPhone)
	if err != nil {
		t.Fatal(err)
	}
	if !preserved.PhoneTestVerified || preserved.PhoneTestVerifiedAt == nil ||
		preserved.PhoneNumber != "+99900000002" || preserved.PhoneVerified || preserved.PhoneVerifiedAt != nil {
		t.Fatalf("absent provider phone did not clear provider state while preserving marker: %+v", preserved)
	}
	real := pgFirebaseInput("uid-test-phone", "test-phone@example.test")
	replaced, err := store.UpdateFirebaseIdentity(ctx, user.ID, real)
	if err != nil {
		t.Fatal(err)
	}
	if replaced.PhoneTestVerified || replaced.PhoneTestVerifiedAt != nil || !replaced.PhoneVerified ||
		replaced.PhoneNumber != "+99900000000" {
		t.Fatalf("real provider phone did not replace marker: %+v", replaced)
	}
}

func TestIdentityDeletionRevokesSessionsAndReleasesEmail(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	user, _, err := store.UpsertFirebaseUser(ctx, pgFirebaseInput("uid-delete", "delete@example.test"))
	if err != nil {
		t.Fatal(err)
	}
	session := domain.Session{
		TokenHash: strings.Repeat("e", 64),
		UserID:    user.ID,
		ExpiresAt: time.Now().Add(time.Hour).UTC(),
		CreatedAt: time.Now().UTC(),
	}
	if err := store.CreateSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	requested := time.Date(2026, 12, 18, 11, 0, 0, 0, time.UTC)
	first, err := store.CreateOrGetDeletionRequest(ctx, user.ID, requested)
	if err != nil || !first.RequestedAt.Equal(requested) {
		t.Fatalf("request = %+v, %v", first, err)
	}
	second, err := store.CreateOrGetDeletionRequest(ctx, user.ID, requested.Add(time.Hour))
	if err != nil || !second.RequestedAt.Equal(requested) {
		t.Fatalf("idempotent request = %+v, %v", second, err)
	}
	if _, err := store.SetTestPhoneVerified(ctx, user.ID, "+99900000002", requested.Add(90*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteIdentityDeletion(ctx, user.ID, requested.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetSession(ctx, session.TokenHash); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("session survived deletion: %v", err)
	}
	deleted, err := store.GetUserByFirebaseUID(ctx, "uid-delete")
	if err != nil {
		t.Fatal(err)
	}
	if deleted.Status != domain.UserDeletionRequested || deleted.Email != domain.DeletionTombstoneEmail(user.ID) ||
		deleted.PhoneNumber != "" || deleted.PhoneVerified || deleted.PhoneTestVerified ||
		deleted.PhoneTestVerifiedAt != nil || deleted.PasswordHash != "" {
		t.Errorf("deleted = %+v", deleted)
	}
	again, err := store.CreateOrGetDeletionRequest(ctx, user.ID, requested.Add(3*time.Hour))
	if err != nil || again.IdentityDeletedAt == nil {
		t.Errorf("deletion request not marked: %+v, %v", again, err)
	}
	if _, err := store.CreateUser(ctx, "delete@example.test", "new-hash"); err != nil {
		t.Errorf("tombstone did not release email: %v", err)
	}
	count, err := store.CountLegacyPasswordUsers(ctx)
	if err != nil || count != 1 {
		t.Errorf("legacy count = %d, %v, want 1", count, err)
	}
}

func TestCountLegacyPasswordUsersAndNullablePassword(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	count, err := store.CountLegacyPasswordUsers(ctx)
	if err != nil || count != 0 {
		t.Fatalf("initial count = %d, %v", count, err)
	}
	if _, err := store.CreateUser(ctx, "legacy@example.test", "hash"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.UpsertFirebaseUser(ctx, pgFirebaseInput("uid-count", "firebase@example.test")); err != nil {
		t.Fatal(err)
	}
	count, err = store.CountLegacyPasswordUsers(ctx)
	if err != nil || count != 1 {
		t.Fatalf("count = %d, %v, want 1", count, err)
	}
}
