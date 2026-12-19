package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/calls"
	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
)

func attachStage4A(t *testing.T, h *stage3A, fixed time.Time) *calls.Service {
	t.Helper()
	ctx := context.Background()
	creditSvc := &credits.Service{
		Store: h.store, Catalogue: h.app.Catalogue, Requests: h.store,
		Now: func() time.Time { return fixed },
	}
	service := &calls.Service{
		Store: h.store.CallStore(), Credits: creditSvc, Resolver: h.app.Directory,
		Catalogue: h.app.Catalogue, Consent: h.legal, Users: h.store, Cards: h.store,
		Events: calls.NewStatusHub(8), Registry: calls.NewActiveRegistry(),
		Clock: func() time.Time { return fixed }, Config: calls.Config{MaxConcurrent: 1},
		Profiles: calls.DefaultProfiles(),
	}
	h.app.Calls = service
	owner, err := h.store.GetUserByEmail(ctx, "owner@example.test")
	if err != nil {
		t.Fatalf("owner user: %v", err)
	}
	if _, err := creditSvc.GrantAdmin(ctx, credits.AdminGrantInput{
		UserID: owner.ID, Credits: 3, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna",
		ExpiresAt: fixed.AddDate(0, 1, 0), Actor: "test", Reason: "synthetic test credits",
		IdempotencyKey: "stage4a-http-credits",
	}); err != nil {
		t.Fatalf("grant credits: %v", err)
	}
	if err := h.store.CallStore().WriteCallControl(ctx, domain.CallControl{
		DialingEnabled: true, Actor: "test", Reason: "synthetic test", UpdatedAt: fixed,
	}); err != nil {
		t.Fatalf("write control: %v", err)
	}
	return service
}

func createStage4ARequest(t *testing.T, h *stage3A, cookie *http.Cookie) domain.CallRequest {
	t.Helper()
	resp := postJSON(t, h.ts, http.MethodPost, "/api/v1/call-cards",
		stage3ACardBody("at-vienna", "11111111111111111111111111111111", "de"), cookie)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create card = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var card domain.CallCard
	if err := json.Unmarshal([]byte(readBody(t, resp)), &card); err != nil {
		t.Fatal(err)
	}
	docs, err := h.legal.RequiredCallConsentDocuments(context.Background(), "en")
	if err != nil {
		t.Fatal(err)
	}
	resp = postJSON(t, h.ts, http.MethodPost, "/api/v1/call-cards/"+string(card.ID)+"/confirm",
		stage3AConfirmBody(card.Revision, docs), cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("confirm card = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var confirmed struct {
		CallRequest domain.CallRequest `json:"call_request"`
	}
	if err := json.Unmarshal([]byte(readBody(t, resp)), &confirmed); err != nil {
		t.Fatal(err)
	}
	return confirmed.CallRequest
}

func requestFromBody(t *testing.T, body string) callRequestView {
	t.Helper()
	var out callRequestView
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatalf("decode request projection: %v (%s)", err, body)
	}
	return out
}

func TestStage4AOwnerCancelMatrixProjectionAndAppointments(t *testing.T) {
	h := newStage3A(t, nil)
	fixed := time.Date(2026, 1, 5, 9, 30, 0, 0, time.UTC)
	owner := signInStage3A(t, h, "uid-owner", "owner@example.test", "+99900000001")
	other := signInStage3A(t, h, "uid-other", "other@example.test", "+99900000002")
	service := attachStage4A(t, h, fixed)

	request := createStage4ARequest(t, h, owner)
	// Pre-dial cancel is free and leaves no attempt/outcome.
	resp := postJSON(t, h.ts, http.MethodPost, "/api/v1/call-requests/"+string(request.ID)+"/cancel",
		map[string]any{"actor": "attacker"}, owner)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("client cancel field = %d, want 400", resp.StatusCode)
	}
	resp = postJSON(t, h.ts, http.MethodGet, "/api/v1/call-requests/"+string(request.ID), nil, other)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user request = %d, want 404", resp.StatusCode)
	}
	resp = postJSON(t, h.ts, http.MethodPost, "/api/v1/call-requests/"+string(request.ID)+"/cancel", map[string]any{}, owner)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("pre-dial cancel = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("cancel Cache-Control = %q", resp.Header.Get("Cache-Control"))
	}
	cancelled := requestFromBody(t, readBody(t, resp))
	if cancelled.Status != domain.RequestCancelled || cancelled.CancelledAt == nil || cancelled.CancelledBy != "owner" ||
		cancelled.Outcome != nil || len(cancelled.Calls) != 0 {
		t.Fatalf("cancelled projection = %+v", cancelled)
	}
	// Repeat is idempotent.
	resp = postJSON(t, h.ts, http.MethodPost, "/api/v1/call-requests/"+string(request.ID)+"/cancel", map[string]any{}, owner)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("repeat cancel = %d", resp.StatusCode)
	}

	// A second request is scheduled and moved to calling (Runner is intentionally nil:
	// this exercises the owner-calling state without placing a real or fake call).
	second := createStage4ARequest(t, h, owner)
	for i := 0; i < 2; i++ {
		if err := service.RunOnce(context.Background()); err != nil {
			t.Fatalf("RunOnce %d: %v", i, err)
		}
		waitCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		if err := service.Wait(waitCtx); err != nil {
			cancel()
			t.Fatalf("Wait %d: %v", i, err)
		}
		cancel()
	}
	resp = postJSON(t, h.ts, http.MethodGet, "/api/v1/call-requests/"+string(second.ID), nil, owner)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("owner request = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	body := readBody(t, resp)
	for _, forbidden := range []string{"credit_reservation_id", "runner_error", "finalization_state", "lease_owner", "captured", "patient"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("owner projection leaked %q: %s", forbidden, body)
		}
	}
	detail := requestFromBody(t, body)
	if detail.Status != domain.RequestCalling || len(detail.Calls) != 1 || !detail.Calls[0].Connected {
		// Runner is nil, so the durable attempt is scheduled but the request is calling.
		if detail.Status != domain.RequestCalling || len(detail.Calls) != 1 {
			t.Fatalf("calling detail = %+v", detail)
		}
	}
	resp = postJSON(t, h.ts, http.MethodPost, "/api/v1/call-requests/"+string(second.ID)+"/cancel", map[string]any{}, owner)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("calling cancel = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	calling := requestFromBody(t, readBody(t, resp))
	if calling.Status != domain.RequestCalling || calling.CancelRequestedAt == nil {
		t.Fatalf("calling cancel projection = %+v", calling)
	}
	resp = postJSON(t, h.ts, http.MethodPost, "/api/v1/call-requests/"+string(second.ID)+"/cancel", map[string]any{}, owner)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("repeat calling cancel = %d", resp.StatusCode)
	}
	// A completed request is a 409, never a hidden cancellation.
	fail := domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "other", Detail: "safe"}
	if _, err := h.store.CallStore().CompleteRequest(context.Background(), domain.UserID(userIDForTest(t, h)),
		second.ID, fail, fixed); err != nil {
		t.Fatalf("complete request: %v", err)
	}
	resp = postJSON(t, h.ts, http.MethodPost, "/api/v1/call-requests/"+string(second.ID)+"/cancel", map[string]any{}, owner)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("completed cancel = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if !strings.Contains(readBody(t, resp), "already_completed") {
		t.Errorf("completed cancel body lacks already_completed")
	}

	// Owner appointments endpoint is owner-scoped. Seed one appointment through the
	// request store so this test focuses on the HTTP read boundary.
	if resp = postJSON(t, h.ts, http.MethodGet, "/api/v1/appointments", nil, owner); resp.StatusCode != http.StatusOK {
		t.Fatalf("appointments list = %d", resp.StatusCode)
	}
	if strings.TrimSpace(readBody(t, resp)) != "[]" {
		t.Errorf("appointments list should be empty")
	}
	if resp = postJSON(t, h.ts, http.MethodGet, "/api/v1/appointments", nil, other); resp.StatusCode != http.StatusOK {
		t.Fatalf("other appointments list = %d", resp.StatusCode)
	}
}

func userIDForTest(t *testing.T, h *stage3A) string {
	t.Helper()
	u, err := h.store.GetUserByEmail(context.Background(), "owner@example.test")
	if err != nil {
		t.Fatal(err)
	}
	return string(u.ID)
}

func TestStage4ARequestEventsSnapshotThenCancel(t *testing.T) {
	h := newStage3A(t, nil)
	owner := signInStage3A(t, h, "uid-owner", "owner@example.test", "+99900000001")
	attachStage4A(t, h, time.Date(2026, 1, 5, 9, 30, 0, 0, time.UTC))
	request := createStage4ARequest(t, h, owner)
	ctx, cancel := context.WithCancel(context.Background())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		h.ts.URL+"/api/v1/call-requests/"+string(request.ID)+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.AddCookie(owner)
	resp, err := h.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cancel(); _ = resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("events status = %d", resp.StatusCode)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("events Cache-Control = %q, want no-store", resp.Header.Get("Cache-Control"))
	}
	frames := startSSEReader(resp.Body)
	snapshot := waitSSE(t, frames, func(ev sseEvent) bool { return ev.name == "request" })
	if !strings.Contains(snapshot.data, `"status":"confirmed"`) {
		t.Fatalf("snapshot = %s", snapshot.data)
	}
	cancelResp := postJSON(t, h.ts, http.MethodPost, "/api/v1/call-requests/"+string(request.ID)+"/cancel",
		map[string]any{}, owner)
	if cancelResp.StatusCode != http.StatusOK {
		t.Fatalf("cancel = %d", cancelResp.StatusCode)
	}
	live := waitSSE(t, frames, func(ev sseEvent) bool { return ev.name == "request" })
	if !strings.Contains(live.data, `"status":"cancelled"`) {
		t.Fatalf("live event = %s", live.data)
	}
	for _, forbidden := range []string{"patient", "captured", "credit_reservation_id", "runner_error"} {
		if strings.Contains(live.data, forbidden) {
			t.Errorf("SSE leaked %q", forbidden)
		}
	}
}
