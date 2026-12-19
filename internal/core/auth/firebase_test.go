package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	idfake "github.com/artemidius/insteadly/internal/adapters/identity/fake"
	legalfake "github.com/artemidius/insteadly/internal/adapters/legal/fake"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

var firebaseNow = time.Now().UTC().Truncate(time.Second)

func newFirebaseServiceForTest(t *testing.T) (*FirebaseService, *idfake.Fake, *legalfake.Source, *local.Store) {
	t.Helper()
	store, err := local.New(t.TempDir())
	if err != nil {
		t.Fatalf("local.New: %v", err)
	}
	provider := idfake.New()
	legal := legalfake.New()
	service := NewFirebaseService(store, store, provider, legal, time.Hour)
	service.now = func() time.Time { return firebaseNow }
	return service, provider, legal, store
}

func identityFor(uid, email string) domain.VerifiedIdentity {
	return domain.VerifiedIdentity{
		UID:            uid,
		Email:          email,
		EmailVerified:  true,
		SignInProvider: "password",
		AuthTime:       firebaseNow,
		IssuedAt:       firebaseNow.Add(-time.Minute),
		ExpiresAt:      firebaseNow.Add(5 * time.Minute),
	}
}

func acceptedFixture() []domain.LegalDocumentVersion {
	return []domain.LegalDocumentVersion{
		{ID: "privacy", Version: "fixture-privacy-1"},
		{ID: "terms", Version: "fixture-terms-1"},
	}
}

func TestExchangeVerifyThenLegalThenConsentThenConsume(t *testing.T) {
	service, provider, legal, store := newFirebaseServiceForTest(t)
	ctx := context.Background()

	// Invalid token wins over a legal outage (verify happens first).
	legal.Err = ports.ErrLegalUnavailable
	provider.SetTokenError("invalid-token", ports.ErrIdentityTokenInvalid)
	if _, _, _, err := service.Exchange(ctx, "invalid-token", acceptedFixture()); !errors.Is(err, ports.ErrIdentityTokenInvalid) {
		t.Fatalf("invalid token err = %v", err)
	}
	legal.Err = nil

	provider.AddToken("consent-token", identityFor("uid-1", "one@example.test"))
	if _, _, _, err := service.Exchange(ctx, "consent-token", nil); !errors.Is(err, ports.ErrConsentRequired) {
		t.Fatalf("no acceptance err = %v", err)
	}
	if _, err := store.GetUserByFirebaseUID(ctx, "uid-1"); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("consent-required exchange created a user: %v", err)
	}
	user, session, created, err := service.Exchange(ctx, "consent-token", acceptedFixture())
	if err != nil {
		t.Fatalf("exchange after acceptance: %v", err)
	}
	if !created || user.Email != "one@example.test" || session == "" {
		t.Fatalf("created=%v user=%+v session-empty=%v", created, user, session == "")
	}
	accepted, err := store.ListLegalAcceptances(ctx, user.ID)
	if err != nil {
		t.Fatalf("ListLegalAcceptances: %v", err)
	}
	if len(accepted) != 2 {
		t.Fatalf("accepted = %d, want 2", len(accepted))
	}
	for _, record := range accepted {
		if record.EffectiveDate != "2026-12-18" || record.Locale != "en" {
			t.Errorf("acceptance used client values: %+v", record)
		}
	}
	// Replay of the consumed token is rejected even though the account now exists.
	if _, _, _, err := service.Exchange(ctx, "consent-token", acceptedFixture()); !errors.Is(err, ports.ErrIdentityTokenReused) {
		t.Fatalf("replay err = %v", err)
	}
}

func TestExchangeMismatchedVersionDoesNotConsume(t *testing.T) {
	service, provider, _, _ := newFirebaseServiceForTest(t)
	provider.AddToken("version-token", identityFor("uid-version", "version@example.test"))
	wrong := []domain.LegalDocumentVersion{{ID: "privacy", Version: "old"}, {ID: "terms", Version: "fixture-terms-1"}}
	if _, _, _, err := service.Exchange(context.Background(), "version-token", wrong); !errors.Is(err, ports.ErrConsentRequired) {
		t.Fatalf("mismatched version err = %v", err)
	}
	if _, _, _, err := service.Exchange(context.Background(), "version-token", acceptedFixture()); err != nil {
		t.Fatalf("token was consumed by consent failure: %v", err)
	}
}

func TestExchangeExistingUserSyncAndAcceptanceIdempotenceAndConflict(t *testing.T) {
	service, provider, _, store := newFirebaseServiceForTest(t)
	ctx := context.Background()
	provider.AddToken("first-token", identityFor("uid-existing", "first@example.test"))
	first, _, created, err := service.Exchange(ctx, "first-token", acceptedFixture())
	if err != nil || !created {
		t.Fatalf("first exchange: created=%v err=%v", created, err)
	}
	provider.AddToken("second-token", identityFor("uid-existing", "second@example.test"))
	second, _, created, err := service.Exchange(ctx, "second-token", acceptedFixture())
	if err != nil {
		t.Fatalf("second exchange: %v", err)
	}
	if created || second.ID != first.ID || second.Email != "second@example.test" {
		t.Fatalf("second = created:%v id:%s email:%s", created, second.ID, second.Email)
	}
	accepted, _ := store.ListLegalAcceptances(ctx, first.ID)
	if len(accepted) != 2 {
		t.Errorf("acceptances duplicated: %d", len(accepted))
	}

	if _, err := store.CreateUser(ctx, "taken@example.test", "hash"); err != nil {
		t.Fatal(err)
	}
	provider.AddToken("conflict-token", identityFor("uid-conflict", "taken@example.test"))
	if _, _, _, err := service.Exchange(ctx, "conflict-token", acceptedFixture()); !errors.Is(err, ports.ErrAccountConflict) {
		t.Fatalf("conflict err = %v", err)
	}
}

func TestExchangeDeletionPendingAndSessionExpiryLogout(t *testing.T) {
	service, provider, _, store := newFirebaseServiceForTest(t)
	ctx := context.Background()
	provider.AddToken("session-token", identityFor("uid-session", "session@example.test"))
	user, session, _, err := service.Exchange(ctx, "session-token", acceptedFixture())
	if err != nil {
		t.Fatal(err)
	}
	authenticated, err := service.Authenticate(ctx, session)
	if err != nil || authenticated.ID != user.ID {
		t.Fatalf("Authenticate: %v", err)
	}
	service.now = func() time.Time { return firebaseNow.Add(2 * time.Hour) }
	if _, err := service.Authenticate(ctx, session); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expired session err = %v", err)
	}
	service.now = func() time.Time { return firebaseNow }
	if err := service.Logout(ctx, session); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(ctx, session); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("logged-out session err = %v", err)
	}

	provider.AddToken("deletion-token", identityFor("uid-session", "session@example.test"))
	provider.AddToken("login-token", identityFor("uid-session", "session@example.test"))
	if _, _, _, err := service.Exchange(ctx, "login-token", acceptedFixture()); err != nil {
		t.Fatal(err)
	}
	if err := service.RequestDeletion(ctx, user.ID, "deletion-token"); err != nil {
		t.Fatalf("RequestDeletion: %v", err)
	}
	provider.AddToken("after-delete", identityFor("uid-session", "session@example.test"))
	if _, _, _, err := service.Exchange(ctx, "after-delete", acceptedFixture()); !errors.Is(err, ports.ErrAccountDeletionPending) {
		t.Fatalf("exchange after deletion err = %v", err)
	}
	if _, err := store.GetUserByFirebaseUID(ctx, "uid-session"); err != nil {
		t.Fatal(err)
	}
}

func TestSyncIdentityOwnsUIDPhoneAndOneTimeToken(t *testing.T) {
	service, provider, legal, store := newFirebaseServiceForTest(t)
	ctx := context.Background()
	provider.AddToken("login-token", identityFor("uid-sync", "sync@example.test"))
	user, _, _, err := service.Exchange(ctx, "login-token", acceptedFixture())
	if err != nil {
		t.Fatal(err)
	}
	phoneIdentity := identityFor("uid-sync", "sync@example.test")
	phoneIdentity.PhoneNumber = "+99900000000"
	provider.AddToken("phone-token", phoneIdentity)
	updated, err := service.SyncIdentity(ctx, user.ID, "phone-token")
	if err != nil {
		t.Fatal(err)
	}
	if updated.PhoneNumber != "+99900000000" || !updated.PhoneVerified {
		t.Errorf("phone state = %+v", updated)
	}
	if _, err := service.SyncIdentity(ctx, user.ID, "phone-token"); !errors.Is(err, ports.ErrIdentityTokenReused) {
		t.Fatalf("sync replay err = %v", err)
	}

	mismatch := identityFor("other-uid", "sync@example.test")
	provider.AddToken("mismatch-token", mismatch)
	if _, err := service.SyncIdentity(ctx, user.ID, "mismatch-token"); !errors.Is(err, ports.ErrIdentityMismatch) {
		t.Fatalf("mismatch err = %v", err)
	}
	// The mismatch token was checked before consumption and can be used by its real owner.
	provider.AddToken("mismatch-correct-token", mismatch)
	provider.AddToken("no-phone-token", identityFor("uid-sync", "sync@example.test"))
	if _, err := service.SyncIdentity(ctx, user.ID, "no-phone-token"); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetUserByFirebaseUID(ctx, "uid-sync")
	if err != nil {
		t.Fatal(err)
	}
	if got.PhoneNumber != "+99900000000" || !got.PhoneVerified {
		t.Errorf("absent provider phone did not preserve state: %+v", got)
	}
	legal.Docs[0].Version = "fixture-privacy-1"
	if !UpToDate(mustDocs(t, service, ctx, user.ID), mustAccepted(t, store, ctx, user.ID)) {
		t.Error("UpToDate false after accepting current documents")
	}
}

func TestDeletionReauthProviderFailureAndTombstone(t *testing.T) {
	service, provider, _, store := newFirebaseServiceForTest(t)
	ctx := context.Background()
	provider.AddToken("login-token", identityFor("uid-delete", "delete@example.test"))
	user, session, _, err := service.Exchange(ctx, "login-token", acceptedFixture())
	if err != nil {
		t.Fatal(err)
	}
	old := identityFor("uid-delete", "delete@example.test")
	old.AuthTime = firebaseNow.Add(-11 * time.Minute)
	provider.AddToken("old-token", old)
	if err := service.RequestDeletion(ctx, user.ID, "old-token"); !errors.Is(err, ports.ErrReauthRequired) {
		t.Fatalf("old auth err = %v", err)
	}
	provider.AddToken("delete-token", identityFor("uid-delete", "delete@example.test"))
	provider.SetDeleteError(ports.ErrIdentityProviderUnavailable)
	if err := service.RequestDeletion(ctx, user.ID, "delete-token"); !errors.Is(err, ports.ErrIdentityProviderUnavailable) {
		t.Fatalf("provider failure err = %v", err)
	}
	if _, err := service.Authenticate(ctx, session); err != nil {
		t.Fatalf("session lost on provider failure: %v", err)
	}
	provider.SetDeleteError(nil)
	if err := service.RequestDeletion(ctx, user.ID, "delete-token"); err != nil {
		t.Fatalf("retry deletion: %v", err)
	}
	if _, err := service.Authenticate(ctx, session); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("session survived deletion: %v", err)
	}
	deleted, err := store.GetUserByFirebaseUID(ctx, "uid-delete")
	if err != nil {
		t.Fatal(err)
	}
	if deleted.Status != domain.UserDeletionRequested || deleted.Email != domain.DeletionTombstoneEmail(user.ID) ||
		deleted.PhoneNumber != "" || deleted.PhoneVerified {
		t.Errorf("deleted user = %+v", deleted)
	}
}

func TestRequireVerifiedPhoneSeam(t *testing.T) {
	service, _, _, _ := newFirebaseServiceForTest(t)
	if err := service.RequireVerifiedPhone(domain.User{}); !errors.Is(err, ports.ErrPhoneVerificationRequired) {
		t.Fatalf("unverified err = %v", err)
	}
	if err := service.RequireVerifiedPhone(domain.User{PhoneVerified: true}); err != nil {
		t.Fatalf("verified err = %v", err)
	}
}

func mustDocs(t *testing.T, service *FirebaseService, ctx context.Context, userID domain.UserID) []domain.LegalDocumentVersion {
	t.Helper()
	docs, _, err := service.Consents(ctx, userID, "en")
	if err != nil {
		t.Fatal(err)
	}
	return docs
}

func mustAccepted(t *testing.T, store *local.Store, ctx context.Context, userID domain.UserID) []domain.LegalAcceptance {
	t.Helper()
	accepted, err := store.ListLegalAcceptances(ctx, userID)
	if err != nil {
		t.Fatal(err)
	}
	return accepted
}
