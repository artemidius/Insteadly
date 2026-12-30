package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

func adminUserFor(t *testing.T, store interface {
	GetUserByFirebaseUID(context.Context, string) (domain.User, error)
}, uid string) domain.User {
	t.Helper()
	user, err := store.GetUserByFirebaseUID(context.Background(), uid)
	if err != nil {
		t.Fatalf("GetUserByFirebaseUID: %v", err)
	}
	return user
}

func TestAdminRoutesRequireAdminAndMutateWithAudit(t *testing.T) {
	ts, _, provider, _, store := newFirebaseServer(t, nil)
	adminCookie, _ := signedInFirebase(t, ts, provider, "uid-admin", "admin@example.test")
	targetCookie, _ := signedInFirebase(t, ts, provider, "uid-target", "target@example.test")
	plainCookie, _ := signedInFirebase(t, ts, provider, "uid-plain", "plain@example.test")
	admin := adminUserFor(t, store, "uid-admin")
	target := adminUserFor(t, store, "uid-target")
	if _, err := store.BootstrapAdmin(context.Background(), "operator", "bootstrap", admin.ID, time.Now()); err != nil {
		t.Fatal(err)
	}

	resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/admin/users", "", nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated admin list status = %d, want 401", resp.StatusCode)
	}
	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/admin/users", "", targetCookie)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin admin list status = %d, want 403", resp.StatusCode)
	}
	if code := decodeErr(t, resp).Error.Code; code != "admin_required" {
		t.Errorf("non-admin code = %q", code)
	}
	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/admin/users", "", adminCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin list status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var list adminUsersResponse
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list.Users) != 3 {
		t.Fatalf("users = %+v, want 3", list.Users)
	}

	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/admin/users/"+string(target.ID)+"/promote", "", adminCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("promote status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/auth/me", "", targetCookie)
	var me userEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&me); err != nil {
		t.Fatal(err)
	}
	if me.User.Role != domain.UserRoleAdmin {
		t.Fatalf("/me role = %q, want admin", me.User.Role)
	}
	// Promoting the same target again is a no-op success without a second audit row.
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/admin/users/"+string(target.ID)+"/promote", "", adminCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("idempotent promote status = %d", resp.StatusCode)
	}
	// Self-demotion is a conflict and does not mutate.
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/admin/users/"+string(admin.ID)+"/demote", "", adminCookie)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("self demote status = %d, want 409", resp.StatusCode)
	}
	if code := decodeErr(t, resp).Error.Code; code != "self_action" {
		t.Errorf("self demote code = %q", code)
	}
	// Every admin route fails closed without admin access and before any mutation.
	for _, path := range []string{"demote", "suspend", "unsuspend"} {
		resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/admin/users/"+string(target.ID)+"/"+path, "", plainCookie)
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("%s by non-admin status = %d, want 403", path, resp.StatusCode)
		}
	}
	events, _, err := store.ListOperatorAudit(context.Background(), 50, "")
	if err != nil {
		t.Fatal(err)
	}
	// bootstrap + promote = 2 effective audit rows; the no-op and denials add none.
	if len(events) != 2 {
		t.Fatalf("audit rows = %d, want 2: %+v", len(events), events)
	}
}

func TestSuspensionBlocksExchangeAndExistingSessionAndUnsuspendRestores(t *testing.T) {
	ts, _, provider, _, store := newFirebaseServer(t, nil)
	adminCookie, _ := signedInFirebase(t, ts, provider, "uid-admin", "admin@example.test")
	targetCookie, _ := signedInFirebase(t, ts, provider, "uid-target", "target@example.test")
	admin := adminUserFor(t, store, "uid-admin")
	target := adminUserFor(t, store, "uid-target")
	if _, err := store.BootstrapAdmin(context.Background(), "operator", "bootstrap", admin.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/admin/users/"+string(target.ID)+"/suspend", "", adminCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("suspend status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	for _, path := range []string{
		"/api/v1/auth/me", "/api/v1/credits/balance", "/api/v1/notifications",
		"/api/v1/support/requests", "/api/v1/account/consents",
	} {
		resp = doWithCookie(t, ts, http.MethodGet, path, "", targetCookie)
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("suspended %s status = %d, want 403", path, resp.StatusCode)
		}
		if code := decodeErr(t, resp).Error.Code; code != "account_suspended" {
			t.Errorf("suspended %s code = %q", path, code)
		}
	}
	provider.AddToken("suspended-exchange", testIdentity("uid-target", "target@example.test", time.Now()))
	resp = exchange(t, ts, "suspended-exchange", true)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("suspended exchange status = %d, want 403", resp.StatusCode)
	}
	// Suspended admin loses admin access until unsuspended.
	store.BootstrapAdmin(context.Background(), "operator", "bootstrap", target.ID, time.Now())
	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/admin/users", "", targetCookie)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("suspended admin list status = %d, want 403", resp.StatusCode)
	}
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/admin/users/"+string(target.ID)+"/unsuspend", "", adminCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unsuspend status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/auth/me", "", targetCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("restored session status = %d, want 200", resp.StatusCode)
	}
}

func TestAdminDisplayedBalanceIs1000WhileRealBalanceStaysZero(t *testing.T) {
	stage := newCreditsStage(t, nil)
	adminCookie, _ := signedInFirebase(t, stage.ts, stage.provider, "uid-admin", "admin@example.test")
	admin := adminUserFor(t, stage.store, "uid-admin")
	if _, err := stage.store.BootstrapAdmin(context.Background(), "operator", "bootstrap", admin.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	resp := doWithCookie(t, stage.ts, http.MethodGet, "/api/v1/credits/balance", "", adminCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("balance status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var shown creditsBalanceResponse
	if err := json.NewDecoder(resp.Body).Decode(&shown); err != nil {
		t.Fatal(err)
	}
	if shown.Available != 1000 {
		t.Fatalf("admin displayed available = %d, want 1000", shown.Available)
	}
	real, err := stage.credits.Balance(context.Background(), admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	if real.Available != 0 || len(real.Lots) != 0 {
		t.Fatalf("real admin balance = %+v, want 0 with no lots", real)
	}
	ledger, _, err := stage.credits.Ledger(context.Background(), admin.ID, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(ledger) != 0 {
		t.Fatalf("admin ledger = %+v, want empty", ledger)
	}
}

func TestAdminListInvalidLimitIsBadRequest(t *testing.T) {
	ts, _, provider, _, store := newFirebaseServer(t, nil)
	adminCookie, _ := signedInFirebase(t, ts, provider, "uid-admin", "admin@example.test")
	admin := adminUserFor(t, store, "uid-admin")
	if _, err := store.BootstrapAdmin(context.Background(), "operator", "bootstrap", admin.ID, time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, limit := range []string{"0", "101", "abc"} {
		resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/admin/users?limit="+limit, "", adminCookie)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("limit %s status = %d, want 400", limit, resp.StatusCode)
		}
	}
	// The missing user route is 404, not a mutation.
	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/admin/users/does-not-exist/promote", "", adminCookie)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing target promotion status = %d, want 404", resp.StatusCode)
	}
}
