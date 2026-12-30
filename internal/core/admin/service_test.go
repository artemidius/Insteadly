package admin

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

var adminTestNow = time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)

func newAdminTest(t *testing.T) (*Service, *local.Store) {
	t.Helper()
	store, err := local.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	service := &Service{Store: store, Users: store, Now: func() time.Time { return adminTestNow }}
	return service, store
}

func addUser(t *testing.T, store *local.Store, uid, email string, at time.Time) domain.User {
	t.Helper()
	user, _, err := store.UpsertFirebaseUser(context.Background(), domain.FirebaseUserInput{
		FirebaseUID: uid, Email: email, EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	return user
}

func TestRoleDefaultsAndBootstrapAudit(t *testing.T) {
	service, store := newAdminTest(t)
	ctx := context.Background()
	owner := addUser(t, store, "uid-owner", "owner@example.test", adminTestNow)
	if owner.Role != domain.UserRoleUser {
		t.Fatalf("new user role = %q, want user", owner.Role)
	}
	if err := service.GrantFromCLI(ctx, owner.ID, "", "operator-label", "initial grant", true); err != nil {
		t.Fatalf("bootstrap: %v", err)
	}
	updated, err := store.GetUser(ctx, owner.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Role != domain.UserRoleAdmin {
		t.Fatalf("bootstrap role = %q", updated.Role)
	}
	// A second bootstrap is refused once an eligible admin exists.
	other := addUser(t, store, "uid-other", "other@example.test", adminTestNow)
	if err := service.GrantFromCLI(ctx, other.ID, "", "operator-label", "late bootstrap", true); !errors.Is(err, ports.ErrAdminForbidden) {
		t.Fatalf("late bootstrap err = %v", err)
	}
	// Non-bootstrap grants require an active admin actor.
	if err := service.GrantFromCLI(ctx, other.ID, domain.UserID("missing"), "operator", "grant", false); !errors.Is(err, ports.ErrAdminForbidden) {
		t.Fatalf("missing actor err = %v", err)
	}
	if err := service.GrantFromCLI(ctx, other.ID, owner.ID, "owner", "grant", false); err != nil {
		t.Fatalf("admin grant: %v", err)
	}
	events, _, err := store.ListOperatorAudit(ctx, 20, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("audit rows = %d, want 2", len(events))
	}
	for _, event := range events {
		if event.SubjectType != "user" || event.Action != domain.AdminActionRolePromote {
			t.Errorf("audit event = %+v", event)
		}
	}
}

func TestPromoteDemoteSuspendIdempotentSelfAndAudit(t *testing.T) {
	service, store := newAdminTest(t)
	ctx := context.Background()
	adminUser := addUser(t, store, "uid-admin", "admin@example.test", adminTestNow.Add(-time.Hour))
	if _, err := store.BootstrapAdmin(ctx, "operator", "bootstrap", adminUser.ID, adminTestNow); err != nil {
		t.Fatal(err)
	}
	target := addUser(t, store, "uid-target", "target@example.test", adminTestNow)

	if err := service.Promote(ctx, adminUser.ID, target.ID); err != nil {
		t.Fatalf("promote: %v", err)
	}
	if err := service.Promote(ctx, adminUser.ID, target.ID); err != nil {
		t.Fatalf("idempotent promote: %v", err)
	}
	if err := service.Suspend(ctx, adminUser.ID, target.ID); err != nil {
		t.Fatalf("suspend: %v", err)
	}
	if err := service.Suspend(ctx, adminUser.ID, target.ID); err != nil {
		t.Fatalf("idempotent suspend: %v", err)
	}
	if err := service.Unsuspend(ctx, adminUser.ID, target.ID); err != nil {
		t.Fatalf("unsuspend: %v", err)
	}
	if err := service.Unsuspend(ctx, adminUser.ID, target.ID); err != nil {
		t.Fatalf("idempotent unsuspend: %v", err)
	}
	if err := service.Demote(ctx, adminUser.ID, target.ID); err != nil {
		t.Fatalf("demote: %v", err)
	}
	if err := service.Demote(ctx, adminUser.ID, target.ID); err != nil {
		t.Fatalf("idempotent demote: %v", err)
	}
	if err := service.Demote(ctx, adminUser.ID, adminUser.ID); !errors.Is(err, ports.ErrSelfAction) {
		t.Fatalf("self demote err = %v", err)
	}
	if err := service.Suspend(ctx, adminUser.ID, adminUser.ID); !errors.Is(err, ports.ErrSelfAction) {
		t.Fatalf("self suspend err = %v", err)
	}
	if err := service.Promote(ctx, adminUser.ID, adminUser.ID); err != nil {
		t.Fatalf("self promote no-op: %v", err)
	}
	// Effective changes only: bootstrap, promote, suspend, unsuspend, demote = 5 rows.
	events, _, err := store.ListOperatorAudit(ctx, 50, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 5 {
		t.Fatalf("audit rows = %d, want 5", len(events))
	}
	for _, event := range events {
		if event.ActorKind != "operator" && event.ActorKind != "admin" {
			t.Errorf("actor kind = %q", event.ActorKind)
		}
		if event.SubjectType != "user" || event.Outcome != "allowed" {
			t.Errorf("audit event = %+v", event)
		}
	}
}

func TestListExcludesDeletedIncludesSuspendedAndPages(t *testing.T) {
	service, store := newAdminTest(t)
	ctx := context.Background()
	adminUser := addUser(t, store, "uid-admin", "admin@example.test", adminTestNow.Add(-3*time.Hour))
	if _, err := store.BootstrapAdmin(ctx, "operator", "bootstrap", adminUser.ID, adminTestNow); err != nil {
		t.Fatal(err)
	}
	suspended := addUser(t, store, "uid-suspended", "suspended@example.test", adminTestNow.Add(-2*time.Hour))
	if err := service.Suspend(ctx, adminUser.ID, suspended.ID); err != nil {
		t.Fatal(err)
	}
	deleted := addUser(t, store, "uid-deleted", "deleted@example.test", adminTestNow.Add(-time.Hour))
	if _, err := store.CreateOrGetDeletionRequest(ctx, deleted.ID, adminTestNow); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteIdentityDeletion(ctx, deleted.ID, adminTestNow); err != nil {
		t.Fatal(err)
	}
	first, next, err := service.ListUsers(ctx, adminUser.ID, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 || next == "" || first[0].ID != suspended.ID {
		t.Fatalf("first page = %+v next=%q", first, next)
	}
	if !first[0].Suspended {
		t.Error("suspended user not marked suspended")
	}
	second, next2, err := service.ListUsers(ctx, adminUser.ID, 1, next)
	if err != nil {
		t.Fatal(err)
	}
	if len(second) != 1 || second[0].ID != adminUser.ID || next2 != "" {
		t.Fatalf("second page = %+v next=%q", second, next2)
	}
}

func TestConcurrentDemotionsKeepOneEligibleAdmin(t *testing.T) {
	_, store := newAdminTest(t)
	ctx := context.Background()
	first := addUser(t, store, "uid-first", "first@example.test", adminTestNow.Add(-2*time.Hour))
	second := addUser(t, store, "uid-second", "second@example.test", adminTestNow.Add(-time.Hour))
	if _, err := store.BootstrapAdmin(ctx, "operator", "bootstrap", first.ID, adminTestNow); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetUserRole(ctx, first.ID, second.ID, domain.UserRoleAdmin, "operator", adminTestNow); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, pair := range [][2]domain.UserID{{first.ID, second.ID}, {second.ID, first.ID}} {
		wg.Add(1)
		go func(i int, actor, target domain.UserID) {
			defer wg.Done()
			_, errs[i] = store.SetUserRole(ctx, actor, target, domain.UserRoleUser, "admin", adminTestNow)
		}(i, pair[0], pair[1])
	}
	wg.Wait()
	count, err := store.CountEligibleAdmins(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("eligible admins = %d, want 1", count)
	}
	success, lastAdmin := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ports.ErrLastAdmin):
			lastAdmin++
		default:
			t.Fatalf("unexpected concurrent error: %v", err)
		}
	}
	if success != 1 || lastAdmin != 1 {
		t.Fatalf("success=%d lastAdmin=%d, errs=%v", success, lastAdmin, errs)
	}
}

func TestConcurrentSuspensionsKeepOneEligibleAdmin(t *testing.T) {
	_, store := newAdminTest(t)
	ctx := context.Background()
	first := addUser(t, store, "uid-suspend-first", "suspend-first@example.test", adminTestNow.Add(-2*time.Hour))
	second := addUser(t, store, "uid-suspend-second", "suspend-second@example.test", adminTestNow.Add(-time.Hour))
	if _, err := store.BootstrapAdmin(ctx, "operator", "bootstrap", first.ID, adminTestNow); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetUserRole(ctx, first.ID, second.ID, domain.UserRoleAdmin, "admin", adminTestNow); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, pair := range [][2]domain.UserID{{first.ID, second.ID}, {second.ID, first.ID}} {
		wg.Add(1)
		go func(i int, actor, target domain.UserID) {
			defer wg.Done()
			_, errs[i] = store.SetUserSuspended(ctx, actor, target, true, "admin", adminTestNow)
		}(i, pair[0], pair[1])
	}
	wg.Wait()
	count, err := store.CountEligibleAdmins(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("eligible admins = %d, want 1", count)
	}
	success, lastAdmin := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ports.ErrLastAdmin):
			lastAdmin++
		default:
			t.Fatalf("unexpected concurrent suspension error: %v", err)
		}
	}
	if success != 1 || lastAdmin != 1 {
		t.Fatalf("success=%d lastAdmin=%d, errs=%v", success, lastAdmin, errs)
	}
}
