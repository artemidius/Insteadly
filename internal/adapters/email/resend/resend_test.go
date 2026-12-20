package resend

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/ports"
)

const (
	testKey       = "re_sentinel_secret_api_key"
	testRecipient = "SENTINEL_RECIPIENT@example.test"
	testSubject   = "SENTINEL_SUBJECT"
	testText      = "SENTINEL_BODY"
	testHTML      = "<p>SENTINEL_HTML</p>"
	testProvider  = "SENTINEL_PROVIDER_BODY"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func newTestSender(t *testing.T, baseURL string, logBuf *bytes.Buffer) *Sender {
	t.Helper()
	logger := slog.New(slog.NewJSONHandler(logBuf, nil))
	sender, err := New(Config{APIKey: testKey, From: "Insteadly <contact@insteadly.org>", BaseURL: baseURL, Logger: logger})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return sender
}

func testMessage() ports.EmailMessage {
	return ports.EmailMessage{
		IdempotencyKey: "outbox-stable-key", Recipient: testRecipient,
		Subject: testSubject, Text: testText, HTML: testHTML,
	}
}

func assertSafe(t *testing.T, values []string) {
	t.Helper()
	for _, value := range values {
		for _, forbidden := range []string{testKey, testRecipient, testSubject, testText, testHTML, testProvider} {
			if strings.Contains(value, forbidden) {
				t.Errorf("sensitive value %q leaked in %q", forbidden, value)
			}
		}
	}
}

func TestSendSuccessRequestShapeAndID(t *testing.T) {
	var gotMethod, gotPath, gotAuth, gotContentType, gotIdempotency string
	var gotBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotContentType = r.Header.Get("Content-Type")
		gotIdempotency = r.Header.Get("Idempotency-Key")
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"msg_123"}`)
	}))
	defer server.Close()

	var logBuf bytes.Buffer
	sender := newTestSender(t, server.URL, &logBuf)
	id, err := sender.Send(context.Background(), testMessage())
	if err != nil {
		t.Fatalf("Send: %v", err)
	}
	if id != "msg_123" {
		t.Fatalf("id = %q", id)
	}
	if gotMethod != http.MethodPost || gotPath != "/emails" {
		t.Errorf("request = %s %s", gotMethod, gotPath)
	}
	if gotAuth != "Bearer "+testKey {
		t.Errorf("authorization header mismatch")
	}
	if gotContentType != "application/json" {
		t.Errorf("content-type = %q", gotContentType)
	}
	if gotIdempotency != "outbox-stable-key" {
		t.Errorf("idempotency key = %q", gotIdempotency)
	}
	var payload map[string]any
	if err := json.Unmarshal(gotBody, &payload); err != nil {
		t.Fatalf("request body: %v", err)
	}
	if payload["from"] != "Insteadly <contact@insteadly.org>" || payload["subject"] != testSubject ||
		payload["text"] != testText || payload["html"] != testHTML {
		t.Errorf("payload = %+v", payload)
	}
	to, ok := payload["to"].([]any)
	if !ok || len(to) != 1 || to[0] != testRecipient {
		t.Errorf("to = %+v", payload["to"])
	}
	if len(gotBody) > maxRequestBytes {
		t.Errorf("request body not bounded: %d", len(gotBody))
	}
	assertSafe(t, []string{logBuf.String()})
	if !strings.Contains(logBuf.String(), `"class":"sent"`) {
		t.Errorf("safe success log missing: %s", logBuf.String())
	}
}

func TestSendWithoutHTMLOmitsHTML(t *testing.T) {
	var gotBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"id":"msg_456"}`)
	}))
	defer server.Close()
	var logBuf bytes.Buffer
	sender := newTestSender(t, server.URL, &logBuf)
	msg := testMessage()
	msg.HTML = ""
	if _, err := sender.Send(context.Background(), msg); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if bytes.Contains(gotBody, []byte(`"html"`)) {
		t.Errorf("empty HTML field was sent: %s", gotBody)
	}
}

func TestSendStatusClassificationAndSafeErrors(t *testing.T) {
	cases := []struct {
		name      string
		status    int
		body      string
		class     string
		permanent bool
	}{
		{"400", http.StatusBadRequest, `{"error":"` + testProvider + `"}`, "invalid_request", true},
		{"422", http.StatusUnprocessableEntity, `{"error":"` + testProvider + `"}`, "invalid_request", true},
		{"401", http.StatusUnauthorized, `{"error":"` + testProvider + `"}`, "auth_failed", true},
		{"403", http.StatusForbidden, `{"error":"` + testProvider + `"}`, "auth_failed", true},
		{"404", http.StatusNotFound, `{"error":"` + testProvider + `"}`, "provider_rejected", true},
		{"409", http.StatusConflict, `{"error":"` + testProvider + `"}`, "provider_rejected", true},
		{"408", http.StatusRequestTimeout, `{"error":"` + testProvider + `"}`, "timeout", false},
		{"429", http.StatusTooManyRequests, `{"error":"` + testProvider + `"}`, "rate_limited", false},
		{"500", http.StatusInternalServerError, `{"error":"` + testProvider + `"}`, "provider_unavailable", false},
		{"503", http.StatusServiceUnavailable, `{"error":"` + testProvider + `"}`, "provider_unavailable", false},
		{"malformed JSON", http.StatusOK, `{"id":`, "invalid_response", false},
		{"missing ID", http.StatusOK, `{}`, "invalid_response", false},
		{"empty ID", http.StatusOK, `{"id":"   "}`, "invalid_response", false},
		{"not JSON", http.StatusOK, testProvider, "invalid_response", false},
		{"oversized response", http.StatusOK, `{"id":"` + strings.Repeat("x", maxResponseBytes) + `"}`, "invalid_response", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			defer server.Close()
			var logBuf bytes.Buffer
			sender := newTestSender(t, server.URL, &logBuf)
			id, err := sender.Send(context.Background(), testMessage())
			if id != "" {
				t.Errorf("id = %q on failure", id)
			}
			if err == nil {
				t.Fatal("expected an error")
			}
			if got := ports.EmailErrorClass(err); got != tc.class {
				t.Errorf("class = %q, want %q", got, tc.class)
			}
			if got := ports.IsPermanentEmailError(err); got != tc.permanent {
				t.Errorf("permanent = %v, want %v", got, tc.permanent)
			}
			assertSafe(t, []string{err.Error(), logBuf.String()})
		})
	}
}

func TestSendRedirectIsNotFollowed(t *testing.T) {
	var followed atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		followed.Add(1)
		_, _ = io.WriteString(w, `{"id":"redirected"}`)
	}))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/emails", http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	var logBuf bytes.Buffer
	sender := newTestSender(t, server.URL, &logBuf)
	id, err := sender.Send(context.Background(), testMessage())
	if err == nil || id != "" {
		t.Fatalf("redirect send = %q, %v", id, err)
	}
	if got := ports.EmailErrorClass(err); got != "provider_rejected" {
		t.Errorf("class = %q", got)
	}
	if !ports.IsPermanentEmailError(err) {
		t.Error("unfollowed redirect must be terminal")
	}
	if followed.Load() != 0 {
		t.Fatal("redirect was followed")
	}
	assertSafe(t, []string{err.Error(), logBuf.String()})
}

func TestSendNetworkAndContextErrorsAreSafeAndRetryable(t *testing.T) {
	t.Run("network", func(t *testing.T) {
		var logBuf bytes.Buffer
		sender, err := New(Config{
			APIKey: testKey, From: "Insteadly <contact@insteadly.org>", BaseURL: "http://127.0.0.1:1",
			HTTPClient: &http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
				return nil, errors.New(testProvider)
			})}, Logger: slog.New(slog.NewJSONHandler(&logBuf, nil)),
		})
		if err != nil {
			t.Fatal(err)
		}
		_, sendErr := sender.Send(context.Background(), testMessage())
		if sendErr == nil || ports.EmailErrorClass(sendErr) != "network" || ports.IsPermanentEmailError(sendErr) {
			t.Fatalf("network err = %v", sendErr)
		}
		assertSafe(t, []string{sendErr.Error(), logBuf.String()})
	})
	t.Run("context timeout", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// The client timeout fires while the handler is still waiting.
			time.Sleep(200 * time.Millisecond)
		}))
		defer server.Close()
		var logBuf bytes.Buffer
		sender := newTestSender(t, server.URL, &logBuf)
		ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
		defer cancel()
		_, err := sender.Send(ctx, testMessage())
		if err == nil || ports.EmailErrorClass(err) != "timeout" || ports.IsPermanentEmailError(err) {
			t.Fatalf("context timeout err = %v", err)
		}
		assertSafe(t, []string{err.Error(), logBuf.String()})
	})
	t.Run("cancelled context", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(200 * time.Millisecond)
		}))
		defer server.Close()
		var logBuf bytes.Buffer
		sender := newTestSender(t, server.URL, &logBuf)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := sender.Send(ctx, testMessage())
		if err == nil || ports.EmailErrorClass(err) != "network" || ports.IsPermanentEmailError(err) {
			t.Fatalf("cancelled err = %v", err)
		}
		assertSafe(t, []string{err.Error(), logBuf.String()})
	})
}

func TestSendRejectsOversizedMessageWithoutNetwork(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = io.WriteString(w, `{"id":"unexpected"}`)
	}))
	defer server.Close()
	var logBuf bytes.Buffer
	sender := newTestSender(t, server.URL, &logBuf)
	msg := testMessage()
	msg.Text = strings.Repeat("x", maxRequestBytes)
	_, err := sender.Send(context.Background(), msg)
	if err == nil || ports.EmailErrorClass(err) != "invalid_request" || !ports.IsPermanentEmailError(err) {
		t.Fatalf("oversized err = %v", err)
	}
	if calls.Load() != 0 {
		t.Fatal("oversized message reached the provider")
	}
	assertSafe(t, []string{err.Error(), logBuf.String()})
}

func TestNewValidatesKeyAndSenderSafely(t *testing.T) {
	cases := []Config{
		{APIKey: "", From: "Insteadly <contact@insteadly.org>"},
		{APIKey: "  ", From: "Insteadly <contact@insteadly.org>"},
		{APIKey: "bad key", From: "Insteadly <contact@insteadly.org>"},
		{APIKey: "bad\nkey", From: "Insteadly <contact@insteadly.org>"},
		{APIKey: testKey, From: ""},
	}
	for _, cfg := range cases {
		if _, err := New(cfg); err == nil {
			t.Errorf("New accepted invalid config %+v", cfg)
		} else if strings.Contains(err.Error(), testKey) || strings.Contains(err.Error(), "bad key") {
			t.Errorf("New error leaked a key: %v", err)
		}
	}
	sender, err := New(Config{APIKey: "  " + testKey + "  ", From: " Insteadly <contact@insteadly.org> "})
	if err != nil {
		t.Fatalf("trimmed key/sender rejected: %v", err)
	}
	if sender.apiKey != testKey || sender.from != "Insteadly <contact@insteadly.org>" {
		t.Errorf("trimmed values not used")
	}
	if sender.baseURL != DefaultBaseURL {
		t.Errorf("default base URL = %q", sender.baseURL)
	}
}

func TestSendUnsubscribeHeadersAreForwardedAndUnsafeHeadersRejected(t *testing.T) {
	var gotBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"id":"msg_headers"}`)
	}))
	defer server.Close()
	var logBuf bytes.Buffer
	sender := newTestSender(t, server.URL, &logBuf)
	msg := testMessage()
	msg.Headers = map[string]string{
		"List-Unsubscribe":      "<https://app.example.test/unsubscribe?token=opaque>",
		"List-Unsubscribe-Post": "List-Unsubscribe=One-Click",
	}
	if _, err := sender.Send(context.Background(), msg); err != nil {
		t.Fatalf("Send with unsubscribe headers: %v", err)
	}
	var payload struct {
		Headers map[string]string `json:"headers"`
	}
	if err := json.Unmarshal(gotBody, &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Headers["List-Unsubscribe"] != msg.Headers["List-Unsubscribe"] ||
		payload.Headers["List-Unsubscribe-Post"] != "List-Unsubscribe=One-Click" {
		t.Fatalf("forwarded headers = %+v", payload.Headers)
	}
	for name, headers := range map[string]map[string]string{
		"unknown header": {"Bcc": "other@example.test"},
		"line break":     {"List-Unsubscribe": "<https://app.example.test/unsubscribe>\r\nBcc: other@example.test"},
	} {
		msg.Headers = headers
		if _, err := sender.Send(context.Background(), msg); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
