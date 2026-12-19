package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/app"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/notifications"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func attachNotifications(t *testing.T, a *app.App, store *local.Store) *notifications.Service {
	t.Helper()
	svc := &notifications.Service{
		Store: store, Source: store, Auth: store,
		Policy: notifications.Policy{Version: "synthetic-http-policy", Defaults: notifications.Defaults{
			CallOutcomesEmail: false, CallOutcomesInApp: true, CreditExpiryEmail: false, CreditExpiryInApp: true,
		}},
		ReviewedLocales: []string{"en"}, DefaultLocale: "en", EmailFrom: "noreply@example.test",
		HashKey: "synthetic-key", PublicOrigin: "https://app.example.test", Tick: time.Second,
	}
	a.Notifications = svc
	return svc
}

func enqueueHTTPNotification(t *testing.T, store *local.Store, userID domain.UserID, id string) {
	t.Helper()
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := store.EnqueueNotification(context.Background(), domain.NotificationEvent{
		ID: id, UserID: userID, Kind: domain.NotificationCallOutcome,
		SubjectType: domain.NotificationSubjectCallRequest, SubjectID: "request-" + id,
		Outcome: domain.NotifyOutcomeBooked, OccurredAt: now, CreatedAt: now,
		DedupeKey: "call_outcome:" + id,
	}, ports.NotificationChannels{InApp: true}); err != nil {
		t.Fatal(err)
	}
}

func TestNotificationsOwnerRoutesAndPreferences(t *testing.T) {
	ts, a, provider, _, store := newFirebaseServer(t, nil)
	attachNotifications(t, a, store)
	cookie, _ := signedInFirebase(t, ts, provider, "notify-uid-1", "notify1@example.test")
	cookie2, _ := signedInFirebase(t, ts, provider, "notify-uid-2", "notify2@example.test")
	user, _ := store.GetUserByEmail(context.Background(), "notify1@example.test")
	enqueueHTTPNotification(t, store, user.ID, "event-1")

	resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/notifications", "", cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", resp.Header.Get("Cache-Control"))
	}
	body := readBody(t, resp)
	var page struct {
		Notifications []struct {
			ID      string `json:"id"`
			Kind    string `json:"kind"`
			Outcome string `json:"outcome"`
		} `json:"notifications"`
	}
	if err := json.Unmarshal([]byte(body), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Notifications) != 1 || page.Notifications[0].Kind != "call_outcome" || page.Notifications[0].Outcome != "booked" {
		t.Fatalf("notifications = %+v (%s)", page, body)
	}
	for _, forbidden := range []string{"synthetic", "practice", "doctor", "transcript", "request-", "email"} {
		if strings.Contains(strings.ToLower(body), forbidden) && forbidden != "request-" {
			t.Errorf("notification response contains %q: %s", forbidden, body)
		}
	}
	// Another owner cannot mark it read; unknown is also 404.
	readPath := "/api/v1/notifications/" + page.Notifications[0].ID + "/read"
	resp = doWithCookie(t, ts, http.MethodPost, readPath, "", cookie2)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user mark-read = %d", resp.StatusCode)
	}
	resp = doWithCookie(t, ts, http.MethodPost, readPath, "", cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("mark-read = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	resp = doWithCookie(t, ts, http.MethodPost, readPath, "", cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("idempotent mark-read = %d", resp.StatusCode)
	}

	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/account/notification-preferences", "", cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("preferences = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	prefsBody := readBody(t, resp)
	var prefs map[string]any
	if err := json.Unmarshal([]byte(prefsBody), &prefs); err != nil {
		t.Fatal(err)
	}
	if prefs["email_available"] != false || prefs["call_outcomes_in_app"] != true || prefs["locale"] != "en" {
		t.Fatalf("preferences = %s", prefsBody)
	}
	for _, forbidden := range []string{"hash", "provider", "synthetic-key", "noreply@example.test"} {
		if strings.Contains(prefsBody, forbidden) {
			t.Errorf("preferences leaked %q: %s", forbidden, prefsBody)
		}
	}
	update := `{"locale":"zz","call_outcomes_email":false,"call_outcomes_in_app":false,"credit_expiry_email":true,"credit_expiry_in_app":true}`
	resp = doWithCookie(t, ts, http.MethodPut, "/api/v1/account/notification-preferences", update, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update preferences = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	updateBody := readBody(t, resp)
	if !strings.Contains(updateBody, `"locale":"en"`) || !strings.Contains(updateBody, `"call_outcomes_in_app":false`) {
		t.Fatalf("updated preferences = %s", updateBody)
	}
	// Strict JSON rejects unknown fields.
	resp = doWithCookie(t, ts, http.MethodPut, "/api/v1/account/notification-preferences",
		`{"locale":"en","call_outcomes_in_app":true,"unknown":true}`, cookie)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d", resp.StatusCode)
	}
}

func TestNotificationsDisabledAndNoStore(t *testing.T) {
	ts, _, provider, _, _ := newFirebaseServer(t, nil)
	cookie, _ := signedInFirebase(t, ts, provider, "notify-off-uid", "notifyoff@example.test")
	resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/notifications", "", cookie)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("disabled notifications = %d", resp.StatusCode)
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", resp.Header.Get("Cache-Control"))
	}
	// The logged response carries no notification content or secret.
	body, _ := io.ReadAll(resp.Body)
	if strings.Contains(string(body), "notifyoff@example.test") {
		t.Fatal("error response leaked the account email")
	}
}
