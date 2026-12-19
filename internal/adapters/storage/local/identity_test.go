package local

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func firebaseInput(uid, email string) domain.FirebaseUserInput {
	at := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	return domain.FirebaseUserInput{
		FirebaseUID:     uid,
		Email:           email,
		EmailVerified:   true,
		PhoneNumber:     "+99900000000",
		PhoneVerified:   true,
		PhoneVerifiedAt: &at,
	}
}

func TestIdentityUpsertUpdateAndEmailConflict(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	created, isNew, err := s.UpsertFirebaseUser(ctx, firebaseInput("uid-1", "one@example.test"))
	if err != nil || !isNew {
		t.Fatalf("Upsert: created=%v err=%v", isNew, err)
	}
	if created.FirebaseUID != "uid-1" || created.AuthSource != domain.AuthSourceFirebase ||
		created.PasswordHash != "" || created.EmailVerified != true || created.PhoneNumber != "+99900000000" ||
		!created.PhoneVerified || created.PhoneVerifiedAt == nil {
		t.Errorf("created = %+v", created)
	}
	got, err := s.GetUserByFirebaseUID(ctx, "uid-1")
	if err != nil || got.ID != created.ID {
		t.Fatalf("GetUserByFirebaseUID: %+v, %v", got, err)
	}
	changed := firebaseInput("uid-1", "new@example.test")
	changed.PhoneVerified = false
	changed.PhoneVerifiedAt = nil
	changed.PhoneNumber = ""
	updated, isNew, err := s.UpsertFirebaseUser(ctx, changed)
	if err != nil || isNew {
		t.Fatalf("update upsert: created=%v err=%v", isNew, err)
	}
	if updated.ID != created.ID || updated.Email != "new@example.test" || updated.PhoneNumber != "" ||
		updated.PhoneVerified {
		t.Errorf("absent provider phone did not clear provider state: %+v", updated)
	}
	if _, err := s.GetUserByEmail(ctx, "one@example.test"); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("old email still mapped: %v", err)
	}

	if _, err := s.CreateUser(ctx, "legacy@example.test", "hash"); err != nil {
		t.Fatal(err)
	}
	_, _, err = s.UpsertFirebaseUser(ctx, firebaseInput("uid-2", "LEGACY@example.test"))
	if !errors.Is(err, ports.ErrAccountConflict) {
		t.Fatalf("legacy email conflict err = %v", err)
	}

	if _, err := s.UpdateFirebaseIdentity(ctx, domain.UserID("missing"), firebaseInput("uid-1", "new@example.test")); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("update missing err = %v", err)
	}
	mismatch := firebaseInput("uid-other", "new@example.test")
	if _, err := s.UpdateFirebaseIdentity(ctx, created.ID, mismatch); !errors.Is(err, ports.ErrIdentityMismatch) {
		t.Fatalf("update mismatch err = %v", err)
	}
}

func TestIdentityLegalAcceptancesAppendOnly(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user, _, err := s.UpsertFirebaseUser(ctx, firebaseInput("uid-legal", "legal@example.test"))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	doc := domain.LegalDocumentVersion{ID: "privacy", Version: "v1", EffectiveDate: "2026-12-18"}
	if err := s.RecordLegalAcceptance(ctx, user.ID, doc, "en", at); err != nil {
		t.Fatal(err)
	}
	if err := s.RecordLegalAcceptance(ctx, user.ID, doc, "en", at.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	accepted, err := s.ListLegalAcceptances(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(accepted) != 1 || accepted[0].Version != "v1" || accepted[0].EffectiveDate != "2026-12-18" ||
		accepted[0].Locale != "en" {
		t.Errorf("accepted = %+v", accepted)
	}
	doc2 := domain.LegalDocumentVersion{ID: "privacy", Version: "v2", EffectiveDate: "2026-12-19"}
	if err := s.RecordLegalAcceptance(ctx, user.ID, doc2, "en", at); err != nil {
		t.Fatal(err)
	}
	accepted, _ = s.ListLegalAcceptances(ctx, user.ID)
	if len(accepted) != 2 {
		t.Errorf("new version should append, got %d", len(accepted))
	}
}

func TestIdentityTokenOneTimeUse(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	now := time.Now().UTC()
	hash := strings.Repeat("a", 64)
	if err := s.ConsumeIdentityToken(ctx, hash, now.Add(time.Minute), now); err != nil {
		t.Fatalf("first consume: %v", err)
	}
	if err := s.ConsumeIdentityToken(ctx, hash, now.Add(time.Minute), now); !errors.Is(err, ports.ErrIdentityTokenReused) {
		t.Fatalf("replay err = %v", err)
	}
	other := strings.Repeat("b", 64)
	if err := s.ConsumeIdentityToken(ctx, other, now.Add(time.Minute), now); err != nil {
		t.Fatalf("other token: %v", err)
	}
}

func TestTestPhoneMarkerSurvivesAbsentProviderPhoneAndRealPhoneReplacesIt(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	user, _, err := s.UpsertFirebaseUser(ctx, firebaseInput("uid-test-phone", "test-phone@example.test"))
	if err != nil {
		t.Fatal(err)
	}
	if !user.PhoneVerified {
		t.Fatalf("provider phone not initially verified: %+v", user)
	}
	at := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	marked, err := s.SetTestPhoneVerified(ctx, user.ID, "+99900000002", at)
	if err != nil {
		t.Fatal(err)
	}
	if !marked.PhoneTestVerified || marked.PhoneNumber != "+99900000002" || !marked.PhoneVerified {
		t.Fatalf("marker state = %+v", marked)
	}
	noPhone := firebaseInput("uid-test-phone", "test-phone@example.test")
	noPhone.PhoneNumber = ""
	noPhone.PhoneVerified = false
	noPhone.PhoneVerifiedAt = nil
	preserved, err := s.UpdateFirebaseIdentity(ctx, user.ID, noPhone)
	if err != nil {
		t.Fatal(err)
	}
	if !preserved.PhoneTestVerified || preserved.PhoneTestVerifiedAt == nil ||
		preserved.PhoneNumber != "+99900000002" || preserved.PhoneVerified || preserved.PhoneVerifiedAt != nil {
		t.Fatalf("absent provider phone did not clear provider state while preserving marker: %+v", preserved)
	}
	real := firebaseInput("uid-test-phone", "test-phone@example.test")
	replaced, err := s.UpdateFirebaseIdentity(ctx, user.ID, real)
	if err != nil {
		t.Fatal(err)
	}
	if replaced.PhoneTestVerified || replaced.PhoneTestVerifiedAt != nil || !replaced.PhoneVerified ||
		replaced.PhoneNumber != "+99900000000" {
		t.Fatalf("real provider phone did not replace marker: %+v", replaced)
	}
}

func TestIdentitySyncPhoneClearAndDeletion(t *testing.T) {
	dir := t.TempDir()
	s, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	user, _, err := s.UpsertFirebaseUser(ctx, firebaseInput("uid-delete", "delete@example.test"))
	if err != nil {
		t.Fatal(err)
	}
	noPhone := firebaseInput("uid-delete", "delete@example.test")
	noPhone.PhoneNumber = ""
	noPhone.PhoneVerified = false
	noPhone.PhoneVerifiedAt = nil
	updated, err := s.UpdateFirebaseIdentity(ctx, user.ID, noPhone)
	if err != nil {
		t.Fatal(err)
	}
	if updated.PhoneNumber != "" || updated.PhoneVerified || updated.PhoneVerifiedAt != nil {
		t.Errorf("absent provider phone did not clear provider state: %+v", updated)
	}
	markerAt := time.Date(2026, 12, 18, 10, 30, 0, 0, time.UTC)
	withMarker, err := s.SetTestPhoneVerified(ctx, user.ID, "+99900000001", markerAt)
	if err != nil {
		t.Fatal(err)
	}
	if !withMarker.PhoneTestVerified || withMarker.PhoneTestVerifiedAt == nil {
		t.Fatalf("test marker not recorded: %+v", withMarker)
	}

	session := domain.Session{
		TokenHash: strings.Repeat("c", 64),
		UserID:    user.ID,
		ExpiresAt: time.Now().Add(time.Hour),
		CreatedAt: time.Now(),
	}
	if err := s.CreateSession(ctx, session); err != nil {
		t.Fatal(err)
	}
	requested := time.Date(2026, 12, 18, 11, 0, 0, 0, time.UTC)
	first, err := s.CreateOrGetDeletionRequest(ctx, user.ID, requested)
	if err != nil || first.RequestedAt != requested {
		t.Fatalf("deletion request = %+v, %v", first, err)
	}
	second, err := s.CreateOrGetDeletionRequest(ctx, user.ID, requested.Add(time.Hour))
	if err != nil || second.RequestedAt != requested {
		t.Fatalf("idempotent request = %+v, %v", second, err)
	}
	if err := s.CompleteIdentityDeletion(ctx, user.ID, requested.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetSession(ctx, session.TokenHash); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("session survived deletion: %v", err)
	}
	deleted, err := s.GetUserByFirebaseUID(ctx, "uid-delete")
	if err != nil {
		t.Fatal(err)
	}
	if deleted.Status != domain.UserDeletionRequested || deleted.Email != domain.DeletionTombstoneEmail(user.ID) ||
		deleted.PhoneNumber != "" || deleted.PhoneVerified || deleted.PhoneTestVerified ||
		deleted.PhoneTestVerifiedAt != nil || deleted.PasswordHash != "" {
		t.Errorf("deleted = %+v", deleted)
	}
	if _, err := s.GetUserByEmail(ctx, "delete@example.test"); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("deleted email remained mapped: %v", err)
	}
	if _, err := s.CreateUser(ctx, "delete@example.test", "new-hash"); err != nil {
		t.Errorf("tombstone did not release email: %v", err)
	}

	// Persisted deletion state survives reopen.
	reopened, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	deleted, err = reopened.GetUserByFirebaseUID(ctx, "uid-delete")
	if err != nil || deleted.Status != domain.UserDeletionRequested {
		t.Errorf("reopened deleted = %+v, %v", deleted, err)
	}
}

func TestCountLegacyPasswordUsers(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	count, err := s.CountLegacyPasswordUsers(ctx)
	if err != nil || count != 0 {
		t.Fatalf("initial count = %d, %v", count, err)
	}
	if _, err := s.CreateUser(ctx, "a@example.test", "hash-a"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateUser(ctx, "b@example.test", "hash-b"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.UpsertFirebaseUser(ctx, firebaseInput("uid-count", "firebase@example.test")); err != nil {
		t.Fatal(err)
	}
	count, err = s.CountLegacyPasswordUsers(ctx)
	if err != nil || count != 2 {
		t.Fatalf("count = %d, %v, want 2", count, err)
	}
}
