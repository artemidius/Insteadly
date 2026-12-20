package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/support"
)

const httpRequestSentinel = "HTTP_SENTINEL_SUPPORT_MESSAGE"

func TestSupportRequestIntakeStrictJSONAndOwnership(t *testing.T) {
	ts, a, provider, _, store := newFirebaseServer(t, nil)
	ownerCookie, _ := signedInFirebase(t, ts, provider, "support-request-owner", "request-owner@example.test")
	otherCookie, _ := signedInFirebase(t, ts, provider, "support-request-other", "request-other@example.test")

	// Support is disabled by default: no route leaks an existence signal.
	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/support/requests", `{}`, ownerCookie)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("disabled intake status = %d", resp.StatusCode)
	}
	attachSupport(t, a, store)

	body := `{"category":"call","message":"` + httpRequestSentinel + `","idempotency_key":"http-request-1"}`
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/support/requests", body, ownerCookie)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("intake status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("intake headers = %v", resp.Header)
	}
	var created support.RequestView
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || !strings.HasPrefix(created.ReceiptReference, "SR-") ||
		created.Message != httpRequestSentinel || !created.HasMessage {
		t.Fatalf("created request = %+v", created)
	}
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/support/requests", body, ownerCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("duplicate intake status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var duplicate support.RequestView
	if err := json.NewDecoder(resp.Body).Decode(&duplicate); err != nil {
		t.Fatal(err)
	}
	if duplicate.ID != created.ID || duplicate.ReceiptReference != created.ReceiptReference {
		t.Fatalf("duplicate receipt = %+v", duplicate)
	}

	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/support/requests", "", ownerCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("owner list status = %d", resp.StatusCode)
	}
	listBody := readBody(t, resp)
	if !strings.Contains(listBody, created.ID) || !strings.Contains(listBody, httpRequestSentinel) {
		t.Fatalf("owner list = %s", listBody)
	}
	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/support/requests", "", otherCookie)
	otherBody := readBody(t, resp)
	if strings.Contains(otherBody, created.ID) || strings.Contains(otherBody, httpRequestSentinel) {
		t.Fatalf("other user saw the request: %s", otherBody)
	}

	for name, bad := range map[string]string{
		"unknown field":    `{"category":"call","message":"x","idempotency_key":"k","user_id":"other"}`,
		"trailing content": `{"category":"call","idempotency_key":"k"} {}`,
		"bad category":     `{"category":"health","idempotency_key":"k"}`,
		"too long message": `{"category":"call","message":"` + strings.Repeat("a", domain.SupportMessageMaxRunes+1) + `","idempotency_key":"k"}`,
		"missing key":      `{"category":"call","message":"x"}`,
	} {
		resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/support/requests", bad, ownerCookie)
		if resp.StatusCode != http.StatusBadRequest {
			t.Errorf("%s status = %d, want 400", name, resp.StatusCode)
		}
	}
	oversized := `{"category":"call","message":"` + strings.Repeat("a", 9000) + `","idempotency_key":"big"}`
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/support/requests", oversized, ownerCookie)
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized intake status = %d", resp.StatusCode)
	}
}

func TestSupportQueueGrantAuditAndStatus(t *testing.T) {
	cfg := firebaseConfigForTest(t)
	var logs strings.Builder
	a, provider, _, store := firebaseAppForTest(t, cfg)
	a.Log = slog.New(slog.NewTextHandler(&logs, nil))
	ts := httptest.NewServer(New(cfg, a, "test-version").Handler)
	t.Cleanup(ts.Close)
	svc := attachSupport(t, a, store)

	adminCookie, _ := signedInFirebase(t, ts, provider, "support-req-admin", "support-req-admin@example.test")
	agentCookie, _ := signedInFirebase(t, ts, provider, "support-req-agent", "support-req-agent@example.test")
	ownerCookie, _ := signedInFirebase(t, ts, provider, "support-req-owner", "support-req-owner@example.test")
	ctx := context.Background()
	admin, err := store.GetUserByEmail(ctx, "support-req-admin@example.test")
	if err != nil {
		t.Fatal(err)
	}
	agent, err := store.GetUserByEmail(ctx, "support-req-agent@example.test")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.AddOperator(ctx, support.OperatorInput{ActorID: admin.ID, TargetID: admin.ID,
		Role: domain.SupportRolePrivacyAdmin, Actor: string(admin.ID), Reason: "synthetic bootstrap", Bootstrap: true}); err != nil {
		t.Fatal(err)
	}
	if err := svc.AddOperator(ctx, support.OperatorInput{ActorID: admin.ID, TargetID: agent.ID,
		Role: domain.SupportRoleSupportAgent, Actor: string(admin.ID), Reason: "synthetic staff"}); err != nil {
		t.Fatal(err)
	}

	body := `{"category":"privacy","message":"` + httpRequestSentinel + `","idempotency_key":"http-queue-1"}`
	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/support/requests", body, ownerCookie)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("intake status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var created support.RequestView
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}

	// Queue metadata is available with an active operator role and has no content.
	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/support/queue", "", agentCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("queue status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	queueBody := readBody(t, resp)
	if !strings.Contains(queueBody, created.ID) || strings.Contains(queueBody, httpRequestSentinel) {
		t.Fatalf("queue body = %s", queueBody)
	}
	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/support/queue/"+created.ID, "", agentCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("queue request status = %d", resp.StatusCode)
	}
	metadataBody := readBody(t, resp)
	if !strings.Contains(metadataBody, `"has_message":true`) || strings.Contains(metadataBody, httpRequestSentinel) {
		t.Fatalf("metadata body = %s", metadataBody)
	}
	// A non-staff owner cannot use the staff queue even for their own request.
	for _, path := range []string{"/api/v1/support/queue", "/api/v1/support/queue/" + created.ID,
		"/api/v1/support/queue/" + created.ID + "/message"} {
		resp = doWithCookie(t, ts, http.MethodGet, path, "", ownerCookie)
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("owner staff route %s status = %d", path, resp.StatusCode)
		}
	}

	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/support/queue/"+created.ID+"/message", "", agentCookie)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("message without grant status = %d", resp.StatusCode)
	}
	if _, err := svc.CreateGrant(ctx, support.GrantInput{
		ActorID: admin.ID, OperatorID: agent.ID, SubjectType: domain.SupportSubjectSupportRequest,
		SubjectID: created.ID, Scope: domain.SupportScopeMessage, TicketRef: "ticket-1",
		Reason: "synthetic support message grant", ExpiresAt: time.Now().UTC().Add(30 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/support/queue/"+created.ID+"/message", "", agentCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("granted message status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	messageBody := readBody(t, resp)
	if !strings.Contains(messageBody, httpRequestSentinel) {
		t.Fatalf("message body = %s", messageBody)
	}

	// Status actions are fixed-code, allowlist-only and audited.
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/support/queue/"+created.ID+"/status",
		`{"status":"under_review","reason_code":"triage"}`, agentCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status action = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/support/queue/"+created.ID+"/status",
		`{"status":"closed","reason_code":"free text"}`, agentCookie)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unsafe reason status = %d", resp.StatusCode)
	}
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/support/queue/"+created.ID+"/status",
		`{"status":"resolved","reason_code":"handled"}`, ownerCookie)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("owner status action = %d", resp.StatusCode)
	}
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/support/queue/"+created.ID+"/status",
		`{"status":"resolved","reason_code":"handled"}`, agentCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("resolve action = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/support/queue/"+created.ID+"/status",
		`{"status":"under_review","reason_code":"triage"}`, agentCookie)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("invalid transition status = %d", resp.StatusCode)
	}
	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/support/requests", "", ownerCookie)
	ownerList := readBody(t, resp)
	if !strings.Contains(ownerList, `"status":"resolved"`) || !strings.Contains(ownerList, httpRequestSentinel) {
		t.Fatalf("owner list after status = %s", ownerList)
	}

	// The admin audit has allowed/denied rows but no message content.
	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/support/audit?limit=100", "", adminCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("audit status = %d", resp.StatusCode)
	}
	audit := readBody(t, resp)
	for _, action := range []string{"support.request.message.read", "support.request.status", "support.request.queue.read"} {
		if !strings.Contains(audit, action) {
			t.Errorf("audit missing %s", action)
		}
	}
	if strings.Contains(audit, httpRequestSentinel) {
		t.Fatal("audit leaked support message content")
	}
	if strings.Contains(logs.String(), httpRequestSentinel) || strings.Contains(logs.String(), "synthetic support message grant") {
		t.Fatal("logs leaked request content or grant reason")
	}
}

func TestSupportRequestIntakeRateLimitedNoContentLogs(t *testing.T) {
	cfg := firebaseConfigForTest(t)
	cfg.RateLimits = config.RateLimits{Enabled: true, JSON: `{"support_intake":{"requests":1,"window_seconds":3600}}`}
	a, provider, _, store := firebaseAppForTest(t, cfg)
	var logs strings.Builder
	a.Log = slog.New(slog.NewTextHandler(&logs, nil))
	ts := httptest.NewServer(New(cfg, a, "test-version").Handler)
	t.Cleanup(ts.Close)
	attachSupport(t, a, store)
	cookie, _ := signedInFirebase(t, ts, provider, "support-rate-owner", "support-rate@example.test")
	body := `{"category":"technical","message":"` + httpRequestSentinel + `","idempotency_key":"rate-1"}`
	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/support/requests", body, cookie)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("first intake = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/support/requests",
		`{"category":"technical","message":"second","idempotency_key":"rate-2"}`, cookie)
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("second intake status = %d, Retry-After = %q", resp.StatusCode, resp.Header.Get("Retry-After"))
	}
	if code := decodeErr(t, resp).Error.Code; code != "rate_limited" {
		t.Fatalf("rate-limit code = %q", code)
	}
	if strings.Contains(logs.String(), httpRequestSentinel) || strings.Contains(logs.String(), "support-rate@example.test") {
		t.Fatal("logs leaked request content or email")
	}
}
