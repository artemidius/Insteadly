package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/app"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/support"
)

func attachSupport(t *testing.T, a *app.App, store *local.Store) *support.Service {
	t.Helper()
	svc := &support.Service{Store: store, Users: store, MaxGrantTTL: time.Hour}
	a.Support = svc
	return svc
}

func TestSupportRoutesDisabledAndNonStaff(t *testing.T) {
	ts, a, provider, _, store := newFirebaseServer(t, nil)
	cookie, _ := signedInFirebase(t, ts, provider, "support-nonstaff", "nonstaff@example.test")
	// Support is off by default: 404 with no-store/nosniff even for an authenticated user.
	resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/support/me", "", cookie)
	if resp.StatusCode != http.StatusNotFound || resp.Header.Get("Cache-Control") != "no-store" ||
		resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("disabled support = %d, headers %v", resp.StatusCode, resp.Header)
	}
	attachSupport(t, a, store)
	for _, path := range []string{"/api/v1/support/me", "/api/v1/support/grants", "/api/v1/support/audit"} {
		resp = doWithCookie(t, ts, http.MethodGet, path, "", cookie)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("non-staff %s = %d", path, resp.StatusCode)
		}
	}
	events, _, err := store.ListOperatorAudit(context.Background(), 100, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"support.me.read", "support.grants.read", "support.audit.read"} {
		found := false
		for _, event := range events {
			if event.Action == want && event.Outcome == "denied" {
				found = true
			}
		}
		if !found {
			t.Errorf("missing non-staff denial audit %s: %+v", want, events)
		}
	}
	// No staff-maintenance write route and no free-text user search route exist.
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/support/grants", `{}`, cookie)
	if resp.StatusCode != http.StatusMethodNotAllowed && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("support write route = %d", resp.StatusCode)
	}
	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/support/users?query=synthetic", "", cookie)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("support search route = %d", resp.StatusCode)
	}
}

func TestSupportHTTPSessionAllowlistGrantsAuditAndRoleSeparation(t *testing.T) {
	ts, a, provider, _, store := newFirebaseServer(t, nil)
	svc := attachSupport(t, a, store)
	adminCookie, _ := signedInFirebase(t, ts, provider, "support-admin", "support-admin@example.test")
	agentCookie, _ := signedInFirebase(t, ts, provider, "support-agent", "support-agent@example.test")
	ctx := context.Background()
	admin, err := store.GetUserByEmail(ctx, "support-admin@example.test")
	if err != nil {
		t.Fatal(err)
	}
	agent, err := store.GetUserByEmail(ctx, "support-agent@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AddOperator(ctx, support.OperatorInput{ActorID: admin.ID, TargetID: admin.ID,
		Role: domain.SupportRolePrivacyAdmin, Actor: string(admin.ID), Reason: "synthetic bootstrap", Bootstrap: true}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddOperator(ctx, support.OperatorInput{ActorID: admin.ID, TargetID: agent.ID,
		Role: domain.SupportRoleSupportAgent, Actor: string(admin.ID), Reason: "synthetic staff add"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateGrant(ctx, support.GrantInput{
		ActorID: admin.ID, OperatorID: agent.ID, SubjectType: domain.SupportSubjectCallRequest,
		SubjectID: "request-http-1", Scope: domain.SupportScopeMetadata, TicketRef: "ticket-1",
		Reason: "synthetic reason", ExpiresAt: time.Now().UTC().Add(30 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}

	resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/support/me", "", agentCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("agent me = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	meBody := readBody(t, resp)
	if !strings.Contains(meBody, `"role":"support_agent"`) ||
		!strings.Contains(meBody, `"subject_type":"call_request"`) {
		t.Fatalf("me = %s", meBody)
	}
	if strings.Contains(meBody, "operator_user_id") || strings.Contains(meBody, "created_by_user_id") ||
		strings.Contains(meBody, "ticket-1") || strings.Contains(meBody, "synthetic reason") {
		t.Fatalf("me leaked internal grant fields: %s", meBody)
	}
	if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("support headers = %v", resp.Header)
	}
	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/support/grants", "", agentCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("grants = %d", resp.StatusCode)
	}
	grantsBody := readBody(t, resp)
	if !strings.Contains(grantsBody, "request-http-1") || strings.Contains(grantsBody, "support-admin@example.test") {
		t.Fatalf("grants = %s", grantsBody)
	}

	// A support agent cannot paginate the privacy-admin audit list; the attempt is denied
	// and audited. The privacy admin can, and that read is itself audited.
	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/support/audit", "", agentCookie)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("agent audit = %d", resp.StatusCode)
	}
	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/support/audit", "", adminCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("admin audit = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	auditBody := readBody(t, resp)
	if !strings.Contains(auditBody, `"action":"support.audit.read"`) ||
		!strings.Contains(auditBody, `"outcome":"denied"`) ||
		!strings.Contains(auditBody, `"action":"support.me.read"`) ||
		!strings.Contains(auditBody, `"action":"support.grants.read"`) {
		t.Fatalf("audit = %s", auditBody)
	}
	if strings.Contains(auditBody, "support-admin@example.test") || strings.Contains(auditBody, "synthetic reason") {
		t.Fatalf("audit leaked identifiers/reason text: %s", auditBody)
	}
}
