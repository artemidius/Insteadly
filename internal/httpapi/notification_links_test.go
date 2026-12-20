package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/app"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/notifications"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func versionedHTTPPolicy(t *testing.T) notifications.Policy {
	t.Helper()
	policy, err := notifications.ParsePolicy([]byte(`{
      "version": "http-approved-1",
      "templates_version": "http-templates-1",
      "confirmation_catalog_version": "http-confirmations-1",
      "defaults": {"call_outcomes": {"email": true, "in_app": true}, "credit_expiry": {"email": true, "in_app": true}},
      "categories": {
        "call_outcome": {"classification": "optional_service", "template_version": "tpl-call", "channel_defaults": {"email": true, "in_app": true}},
        "credit_expiring": {"classification": "optional_service", "template_version": "tpl-credit", "channel_defaults": {"email": true, "in_app": true}},
        "credit_expired": {"classification": "optional_service", "template_version": "tpl-credit", "channel_defaults": {"email": true, "in_app": true}},
        "withdrawal_received": {"classification": "optional_service", "template_version": "tpl-received", "channel_defaults": {"email": true, "in_app": true}},
        "withdrawal_status": {"classification": "required_confirmation", "template_version": "tpl-status", "channel_defaults": {"email": true, "in_app": true}}
      },
      "templates": {
        "call_outcome": {"version": "tpl-call", "subject": "Synthetic call", "text": "Synthetic call {{app_origin}}/app/requests {{unsubscribe_url}}"},
        "credit_expiring": {"version": "tpl-credit", "subject": "Synthetic credit", "text": "Synthetic credit {{app_origin}}/app/credits {{unsubscribe_url}}"},
        "credit_expired": {"version": "tpl-credit", "subject": "Synthetic credit", "text": "Synthetic credit {{app_origin}}/app/credits {{unsubscribe_url}}"},
        "withdrawal_received": {"version": "tpl-received", "subject": "Synthetic receipt", "text": "Synthetic receipt {{unsubscribe_url}}"},
        "withdrawal_status": {"version": "tpl-status", "subject": "Synthetic status", "text": "Synthetic status wording."}
      },
      "confirmation_catalog": {"version": "http-confirmations-1", "confirmations": [
        {"trigger": "withdrawal_received", "kind": "withdrawal_received"},
        {"trigger": "withdrawal_status", "status": "refunded", "kind": "withdrawal_status"}
      ]}
    }`))
	if err != nil {
		t.Fatalf("ParsePolicy: %v", err)
	}
	return policy
}

func attachVersionedNotifications(t *testing.T, a *app.App, store *local.Store) *notifications.Service {
	t.Helper()
	svc := &notifications.Service{
		Store: store, Source: store, Auth: store, Policy: versionedHTTPPolicy(t),
		ReviewedLocales: []string{"en"}, DefaultLocale: "en", EmailFrom: "noreply@example.test",
		HashKey: "synthetic-http-hash-key", PublicOrigin: "https://app.example.test", Tick: time.Second,
	}
	a.Notifications = svc
	return svc
}

func TestUnsubscribeGETDoesNotChangeStateAndOneClickPOSTDoes(t *testing.T) {
	ts, a, provider, _, store := newFirebaseServer(t, nil)
	svc := attachVersionedNotifications(t, a, store)
	_, _ = signedInFirebase(t, ts, provider, "unsubscribe-uid", "unsubscribe@example.test")
	user, err := store.GetUserByEmail(t.Context(), "unsubscribe@example.test")
	if err != nil {
		t.Fatal(err)
	}
	token, err := svc.UnsubscribeToken(user.ID, domain.NotificationCallOutcome)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(token, string(user.ID)) || strings.Contains(token, "unsubscribe@example.test") {
		t.Fatal("token leaked a raw identifier")
	}
	path := "/unsubscribe?token=" + url.QueryEscape(token)
	resp := doWithCookie(t, ts, http.MethodGet, path, "", nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "text/html") {
		t.Fatalf("GET status=%d content-type=%q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("GET headers = %v", resp.Header)
	}
	if !strings.Contains(readBody(t, resp), `<form method="post" action="/unsubscribe">`) {
		t.Fatal("GET page has no POST confirmation form")
	}
	// GET must not change the stored preference.
	prefs, err := svc.Preferences(t.Context(), user.ID)
	if err != nil || !prefs.Preference.CallOutcomesEmail {
		t.Fatalf("GET changed preference: %+v err=%v", prefs, err)
	}

	req, err := http.NewRequest(http.MethodPost, ts.URL+path, strings.NewReader("List-Unsubscribe=One-Click"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err = ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("one-click POST status=%d: %s", resp.StatusCode, readBody(t, resp))
	}
	body := readBody(t, resp)
	if strings.Contains(body, token) || strings.Contains(body, "unsubscribe@example.test") {
		t.Fatal("one-click response leaked the token or address")
	}
	prefs, err = svc.Preferences(t.Context(), user.ID)
	if err != nil || prefs.Preference.CallOutcomesEmail {
		t.Fatalf("one-click did not turn email off: %+v err=%v", prefs, err)
	}
	// Invalid/tampered links are safe 400s.
	resp = doWithCookie(t, ts, http.MethodPost, "/unsubscribe?token=not-a-token", "List-Unsubscribe=One-Click", nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid token status = %d", resp.StatusCode)
	}
	resp = doWithCookie(t, ts, http.MethodGet, "/unsubscribe", "", nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing token status = %d", resp.StatusCode)
	}
}

func signResendFeedback(secret, id string, at time.Time, body []byte) http.Header {
	raw, _ := base64.StdEncoding.DecodeString(secret)
	mac := hmac.New(sha256.New, raw)
	ts := strconv.FormatInt(at.Unix(), 10)
	_, _ = mac.Write([]byte(id + "." + ts + "." + string(body)))
	headers := http.Header{}
	headers.Set("svix-id", id)
	headers.Set("svix-timestamp", ts)
	headers.Set("svix-signature", "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	headers.Set("Content-Type", "application/json")
	return headers
}

func TestSignedResendFeedbackWebhookSuppressesRecipient(t *testing.T) {
	secret := base64.StdEncoding.EncodeToString([]byte("synthetic-feedback-signing-secret"))
	whsec := "whsec_" + secret
	ts, a, provider, _, store := newFirebaseServer(t, func(cfg *config.Config) {
		cfg.Notifications.EmailProvider = "resend"
		cfg.Notifications.ResendWebhookSecret = whsec
	})
	svc := attachVersionedNotifications(t, a, store)
	_, _ = signedInFirebase(t, ts, provider, "feedback-uid", "feedback@example.test")
	user, err := store.GetUserByEmail(t.Context(), "feedback@example.test")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := store.EnqueueNotification(t.Context(), domain.NotificationEvent{
		ID: "feedback-event-1", UserID: user.ID, Kind: domain.NotificationCallOutcome,
		SubjectType: domain.NotificationSubjectCallRequest, SubjectID: "feedback-request",
		Outcome: domain.NotifyOutcomeBooked, OccurredAt: now, CreatedAt: now,
		DedupeKey: "call_outcome:feedback-request",
	}, ports.NotificationChannels{Email: true}); err != nil {
		t.Fatal(err)
	}
	claimed, err := store.ClaimEmailOutbox(t.Context(), now, now.Add(time.Minute), "test-worker", 10, 5)
	if err != nil || len(claimed) != 1 {
		t.Fatalf("claim = %d err=%v", len(claimed), err)
	}
	hash := svc.RecipientHash(user.Email)
	if err := store.MarkEmailSent(t.Context(), claimed[0].ID, "test-worker", "msg-provider-feedback-1", hash, now); err != nil {
		t.Fatal(err)
	}

	body := []byte(`{"type":"email.bounced","data":{"email_id":"msg-provider-feedback-1","to":["feedback@example.test"]}}`)
	headers := signResendFeedback(secret, "msg_feedback_1", time.Now(), body)
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/webhooks/email/resend", strings.NewReader(string(body)))
	if err != nil {
		t.Fatal(err)
	}
	for name, values := range headers {
		for _, value := range values {
			req.Header.Add(name, value)
		}
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("feedback webhook status=%d: %s", resp.StatusCode, readBody(t, resp))
	}
	if _, found, err := store.FindEmailSuppression(t.Context(), hash); err != nil || !found {
		t.Fatalf("signed bounce did not suppress: found=%v err=%v", found, err)
	}
	// A repeated signed event is idempotent.
	replay, _ := http.NewRequest(http.MethodPost, ts.URL+"/webhooks/email/resend", strings.NewReader(string(body)))
	for name, values := range headers {
		for _, value := range values {
			replay.Header.Add(name, value)
		}
	}
	replayResp, err := ts.Client().Do(replay)
	if err != nil {
		t.Fatal(err)
	}
	defer replayResp.Body.Close()
	if replayResp.StatusCode != http.StatusOK {
		t.Fatalf("signed replay status = %d", replayResp.StatusCode)
	}
	if _, found, err := store.FindEmailSuppression(t.Context(), hash); err != nil || !found {
		t.Fatalf("signed replay removed suppression: found=%v err=%v", found, err)
	}
	// An unsigned event changes nothing.
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/webhooks/email/resend", strings.NewReader(string(body)))
	req.Header.Set("Content-Type", "application/json")
	resp2, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusBadRequest {
		t.Fatalf("unsigned webhook status = %d", resp2.StatusCode)
	}
}

func TestNotificationPreferencesAreGenericAcrossPolicyCategories(t *testing.T) {
	ts, a, provider, _, store := newFirebaseServer(t, nil)
	attachVersionedNotifications(t, a, store)
	cookie, _ := signedInFirebase(t, ts, provider, "generic-pref-uid", "generic-pref@example.test")
	// The required confirmation ignores an attempted opt-out; the optional new category
	// is accepted and can be turned back on.
	update := `{"locale":"en","categories":[{"kind":"withdrawal_received","email":false,"in_app":true},{"kind":"withdrawal_status","email":false,"in_app":false}]}`
	resp := doWithCookie(t, ts, http.MethodPut, "/api/v1/account/notification-preferences", update, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("generic update status=%d: %s", resp.StatusCode, readBody(t, resp))
	}
	var prefs struct {
		Categories []struct {
			Kind           string `json:"kind"`
			Classification string `json:"classification"`
			Email          bool   `json:"email"`
			InApp          bool   `json:"in_app"`
		} `json:"categories"`
		CallOutcomesInApp bool `json:"call_outcomes_in_app"`
	}
	body := readBody(t, resp)
	if err := json.Unmarshal([]byte(body), &prefs); err != nil {
		t.Fatal(err)
	}
	byKind := map[string]struct {
		classification string
		email, inApp   bool
	}{}
	for _, category := range prefs.Categories {
		byKind[category.Kind] = struct {
			classification string
			email, inApp   bool
		}{category.Classification, category.Email, category.InApp}
	}
	if byKind["withdrawal_received"].classification != "optional_service" || byKind["withdrawal_received"].email {
		t.Fatalf("optional new category update = %+v", byKind["withdrawal_received"])
	}
	if byKind["withdrawal_status"].classification != "required_confirmation" || !byKind["withdrawal_status"].email || !byKind["withdrawal_status"].inApp {
		t.Fatalf("required new category was opted out = %+v", byKind["withdrawal_status"])
	}
	// Reverse the optional preference on the same generic endpoint.
	update = `{"locale":"en","categories":[{"kind":"withdrawal_received","email":true,"in_app":true}]}`
	resp = doWithCookie(t, ts, http.MethodPut, "/api/v1/account/notification-preferences", update, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("generic reversal status=%d: %s", resp.StatusCode, readBody(t, resp))
	}
	body = readBody(t, resp)
	if !strings.Contains(body, `"kind":"withdrawal_received"`) || !strings.Contains(body, `"email":true`) {
		t.Fatalf("generic reversal response = %s", body)
	}
	// Unknown categories are strict input errors.
	resp = doWithCookie(t, ts, http.MethodPut, "/api/v1/account/notification-preferences",
		`{"locale":"en","categories":[{"kind":"invented_category","email":true,"in_app":true}]}`, cookie)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown category status = %d", resp.StatusCode)
	}
}
