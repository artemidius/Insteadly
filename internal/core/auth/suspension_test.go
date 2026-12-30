package auth

import (
	"context"
	"errors"
	"testing"

	"github.com/artemidius/insteadly/internal/core/ports"
)

func TestSuspendedAccountBlocksAuthenticateAndExchangeAndUnsuspendRestores(t *testing.T) {
	service, provider, _, store := newFirebaseServiceForTest(t)
	ctx := context.Background()
	provider.AddToken("login-token", identityFor("uid-suspended", "suspended@example.test"))
	user, session, _, err := service.Exchange(ctx, "login-token", acceptedFixture())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetUserSuspended(ctx, user.ID, user.ID, true, "admin", firebaseNow); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(ctx, session); !errors.Is(err, ports.ErrAccountSuspended) {
		t.Fatalf("authenticate suspended err = %v", err)
	}
	provider.AddToken("suspended-token", identityFor("uid-suspended", "suspended@example.test"))
	if _, _, _, err := service.Exchange(ctx, "suspended-token", acceptedFixture()); !errors.Is(err, ports.ErrAccountSuspended) {
		t.Fatalf("exchange suspended err = %v", err)
	}
	if _, err := store.SetUserSuspended(ctx, user.ID, user.ID, false, "admin", firebaseNow); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(ctx, session); err != nil {
		t.Fatalf("unexpired session after unsuspend: %v", err)
	}
	provider.AddToken("restored-token", identityFor("uid-suspended", "suspended@example.test"))
	if _, _, _, err := service.Exchange(ctx, "restored-token", acceptedFixture()); err != nil {
		t.Fatalf("exchange after unsuspend: %v", err)
	}
}

func TestDeletionStillWinsOverSuspension(t *testing.T) {
	service, provider, _, store := newFirebaseServiceForTest(t)
	ctx := context.Background()
	provider.AddToken("login-token", identityFor("uid-deleted-suspended", "deleted@example.test"))
	user, _, _, err := service.Exchange(ctx, "login-token", acceptedFixture())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetUserSuspended(ctx, user.ID, user.ID, true, "admin", firebaseNow); err != nil {
		t.Fatal(err)
	}
	provider.AddToken("delete-token", identityFor("uid-deleted-suspended", "deleted@example.test"))
	if err := service.RequestDeletion(ctx, user.ID, "delete-token"); err != nil {
		t.Fatalf("RequestDeletion: %v", err)
	}
	deleted, err := store.GetUser(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !deleted.Suspended() || deleted.Status != "deletion_requested" {
		t.Fatalf("deleted+suspended state = %+v", deleted)
	}
	provider.AddToken("after-delete", identityFor("uid-deleted-suspended", "deleted@example.test"))
	if _, _, _, err := service.Exchange(ctx, "after-delete", acceptedFixture()); !errors.Is(err, ports.ErrAccountDeletionPending) {
		t.Fatalf("exchange after deletion while suspended err = %v", err)
	}
}
