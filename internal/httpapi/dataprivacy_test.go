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

	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/app"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/dataprivacy"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/support"
)

const httpTestRetentionPolicy = `{
  "version": "synthetic-http-test-1",
  "retention": {
    "transcript_segments": {"mode": "record_expiry"},
    "call_health": {"period": "P30D"},
    "notifications": {"period": "P30D"},
    "email_suppressions": {"period": "P30D"},
    "legal_acceptances": {"period": "P365D", "on_account_deletion": "delete"},
    "data_rights_records": {"period": "P365D"},
    "support_request": {"retain": true},
    "support_audit": {"retain": true},
    "financial_records": {"purge": false}
  },
  "export": {"include_support_audit_summaries": false, "include_support_requests": false, "include_third_party_speech": false}
}`

func wirePrivacyService(t *testing.T, a *app.App, store *local.Store) {
	t.Helper()
	policy, err := dataprivacy.ParsePolicy([]byte(httpTestRetentionPolicy))
	if err != nil {
		t.Fatal(err)
	}
	a.DataPrivacy = &dataprivacy.Service{
		Store: store, Policy: policy, Notifications: store.NotificationStore(),
		Auth: store, Identity: store, CardStore: store, CallStore: store.CallStore(),
		Transcript: store.TranscriptStore(), Credits: &credits.Service{Store: store}, Support: store,
	}
}

func TestAccountExportRequiresFreshReauthAndConfirm(t *testing.T) {
	ts, a, provider, _, store := newFirebaseServer(t, nil)
	wirePrivacyService(t, a, store)
	cookie, _ := signedInFirebase(t, ts, provider, "uid-export", "export@example.test")
	user, err := store.GetUserByFirebaseUID(context.Background(), "uid-export")
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := store.UpsertFirebaseUser(context.Background(), domain.FirebaseUserInput{
		FirebaseUID: "uid-other-export", Email: "other-export@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.EnqueueNotification(context.Background(), domain.NotificationEvent{
		ID: domain.NewNotificationEventID(), UserID: user.ID, Kind: domain.NotificationCallOutcome,
		SubjectType: domain.NotificationSubjectCallRequest, SubjectID: "request-export",
		Outcome: domain.NotifyOutcomeBooked, OccurredAt: time.Now().UTC(), CreatedAt: time.Now().UTC(),
		DedupeKey: "export-event",
	}, ports.NotificationChannels{InApp: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.EnqueueNotification(context.Background(), domain.NotificationEvent{
		ID: domain.NewNotificationEventID(), UserID: other.ID, Kind: domain.NotificationCallOutcome,
		SubjectType: domain.NotificationSubjectCallRequest, SubjectID: "request-other",
		Outcome: domain.NotifyOutcomeBooked, OccurredAt: time.Now().UTC(), CreatedAt: time.Now().UTC(),
		DedupeKey: "other-export-event",
	}, ports.NotificationChannels{InApp: true}); err != nil {
		t.Fatal(err)
	}

	// confirm must be explicit; a token is not accepted without it.
	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/account/exports", `{"confirm":false,"id_token":"x"}`, cookie)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing confirm status = %d", resp.StatusCode)
	}
	// Missing/old token is rejected by the shared fresh-reauth rule.
	provider.AddToken("old-export", testIdentity("uid-export", "export@example.test", time.Now().Add(-11*time.Minute)))
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/account/exports", `{"confirm":true,"id_token":"old-export"}`, cookie)
	if resp.StatusCode != http.StatusUnauthorized || decodeErr(t, resp).Error.Code != "reauth_required" {
		t.Fatalf("old token status = %d", resp.StatusCode)
	}
	provider.AddToken("fresh-export", testIdentity("uid-export", "export@example.test", time.Now()))
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/account/exports", `{"confirm":true,"id_token":"fresh-export"}`, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("export status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("cache-control = %q", got)
	}
	if got := resp.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("nosniff = %q", got)
	}
	if got := resp.Header.Get("Content-Disposition"); !strings.HasPrefix(got, "attachment; filename=insteadly-export-") {
		t.Errorf("content-disposition = %q", got)
	}
	body := readBody(t, resp)
	if !strings.Contains(body, `"format_version": "3"`) || !strings.Contains(body, "export@example.test") {
		t.Fatalf("export body = %s", body)
	}
	for _, forbidden := range []string{"other-export@example.test", "request-other", "fresh-export", "uid-export"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("export leaked %q", forbidden)
		}
	}
	// Question-string/user parameters cannot change the owner scope.
	provider.AddToken("fresh-export-2", testIdentity("uid-export", "export@example.test", time.Now()))
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/account/exports?user="+string(other.ID), `{"confirm":true,"id_token":"fresh-export-2"}`, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("export with query status = %d", resp.StatusCode)
	}
	body = readBody(t, resp)
	if strings.Contains(body, "other-export@example.test") || strings.Contains(body, "request-other") {
		t.Error("query parameter changed export owner scope")
	}
	exports, err := store.ListAccountDataExports(context.Background(), user.ID, 10)
	if err != nil || len(exports) != 2 {
		t.Fatalf("export audit = %d, %v", len(exports), err)
	}
	for _, export := range exports {
		if export.State != "completed" || export.ByteSize == 0 {
			t.Errorf("export audit row = %+v", export)
		}
	}
	// After the Stage 2 deletion boundary the session is gone and export is impossible.
	provider.AddToken("delete-export-user", testIdentity("uid-export", "export@example.test", time.Now()))
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/account/deletion-requests",
		`{"confirm":true,"id_token":"delete-export-user"}`, cookie)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("deletion status = %d", resp.StatusCode)
	}
	provider.AddToken("fresh-after-delete", testIdentity("uid-export", "export@example.test", time.Now()))
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/account/exports",
		`{"confirm":true,"id_token":"fresh-after-delete"}`, cookie)
	if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden {
		t.Fatalf("deleted-account export status = %d, want 401/403", resp.StatusCode)
	}
}

func TestAccountExportIsRateLimitedAndLogsNoContent(t *testing.T) {
	var logs strings.Builder
	cfg := firebaseConfigForTest(t)
	cfg.RateLimits = config.RateLimits{Enabled: true, JSON: `{"export":{"requests":1,"window_seconds":3600}}`}
	a, provider, _, store := firebaseAppForTest(t, cfg)
	a.Log = slog.New(slog.NewTextHandler(&logs, nil))
	wirePrivacyService(t, a, store)
	ts := httptest.NewServer(New(cfg, a, "test-version").Handler)
	t.Cleanup(ts.Close)
	cookie, _ := signedInFirebase(t, ts, provider, "uid-export-limit", "limit@example.test")
	provider.AddToken("fresh-limit-1", testIdentity("uid-export-limit", "limit@example.test", time.Now()))
	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/account/exports", `{"confirm":true,"id_token":"fresh-limit-1"}`, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("first export status = %d", resp.StatusCode)
	}
	provider.AddToken("fresh-limit-2", testIdentity("uid-export-limit", "limit@example.test", time.Now()))
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/account/exports", `{"confirm":true,"id_token":"fresh-limit-2"}`, cookie)
	if resp.StatusCode != http.StatusTooManyRequests || decodeErr(t, resp).Error.Code != "rate_limited" {
		t.Fatalf("second export status = %d", resp.StatusCode)
	}
	if resp.Header.Get("Retry-After") == "" {
		t.Error("429 missing Retry-After")
	}
	if strings.Contains(logs.String(), "fresh-limit") || strings.Contains(logs.String(), "limit@example.test") {
		t.Error("logs leaked token or email")
	}
}

func TestClientConfigReportsConfiguredAccountOperations(t *testing.T) {
	ts, a, _, _, store := newFirebaseServer(t, nil)
	decode := func() clientOperationsConfig {
		t.Helper()
		resp, err := ts.Client().Get(ts.URL + "/api/v1/public/client-config")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("client-config status = %d", resp.StatusCode)
		}
		var body clientConfigResponse
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		return body.Operations
	}
	operations := decode()
	if operations.AccountExport || !operations.AccountDeletion || operations.SupportIntake {
		t.Fatalf("default operations = %+v, want export/support unavailable and provider-first deletion configured", operations)
	}
	wirePrivacyService(t, a, store)
	if operations = decode(); !operations.AccountExport {
		t.Fatalf("configured privacy service did not enable export: %+v", operations)
	}
	a.Support = &support.Service{Store: store, Users: store, MaxGrantTTL: time.Hour}
	if operations = decode(); !operations.SupportIntake {
		t.Fatalf("configured support service did not enable intake: %+v", operations)
	}
}

func TestProviderFirstDeletionRequestRemainsAvailableWithoutPrivacyGate(t *testing.T) {
	ts, a, provider, _, store := newFirebaseServer(t, nil)
	if a.DataPrivacy != nil {
		t.Fatal("default fixture unexpectedly wired the privacy gate")
	}
	resp, err := ts.Client().Get(ts.URL + "/api/v1/public/client-config")
	if err != nil {
		t.Fatal(err)
	}
	var config clientConfigResponse
	if err := json.NewDecoder(resp.Body).Decode(&config); err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if !config.Operations.AccountDeletion || config.Operations.AccountExport {
		t.Fatalf("operations = %+v, want provider-first deletion available and export gated", config.Operations)
	}
	cookie, _ := signedInFirebase(t, ts, provider, "uid-delete-no-privacy", "delete-no-privacy@example.test")
	provider.AddToken("fresh-delete-no-privacy", testIdentity("uid-delete-no-privacy", "delete-no-privacy@example.test", time.Now()))
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/account/deletion-requests",
		`{"confirm":true,"id_token":"fresh-delete-no-privacy"}`, cookie)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("provider-first deletion status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	user, err := store.GetUserByFirebaseUID(context.Background(), "uid-delete-no-privacy")
	if err != nil {
		t.Fatal(err)
	}
	req, found, err := store.GetAccountDeletionRequest(context.Background(), user.ID)
	if err != nil || !found {
		t.Fatalf("deletion request after provider-first request = %+v found=%v err=%v", req, found, err)
	}
	if req.DataState != domain.DeletionDataPending {
		t.Fatalf("deletion data state without privacy gate = %q, want pending", req.DataState)
	}
}
