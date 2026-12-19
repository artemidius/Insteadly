package notifications_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	emailresend "github.com/artemidius/insteadly/internal/adapters/email/resend"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func resendSenderFor(t *testing.T, server *httptest.Server) ports.EmailSender {
	t.Helper()
	sender, err := emailresend.New(emailresend.Config{
		APIKey: "re_synthetic_secret", From: "Insteadly <contact@insteadly.org>",
		BaseURL: server.URL, HTTPClient: server.Client(),
	})
	if err != nil {
		t.Fatalf("resend sender: %v", err)
	}
	return sender
}

func TestResendAdapterOutboxPermanentFailureAndRetry(t *testing.T) {
	t.Run("401 auth failure is terminal after one attempt", func(t *testing.T) {
		var mu sync.Mutex
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			calls++
			mu.Unlock()
			_, _ = io.Copy(io.Discard, r.Body)
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"message":"synthetic"}`)
		}))
		defer server.Close()
		h := newHarness(t, resendSenderFor(t, server), 0)
		user := h.verifiedUser("uid-resend-auth", "synthetic-resend-auth@example.test")
		h.setPreference(user.ID, true, true, true, true)
		ctx := context.Background()
		if err := h.svc.RunOnce(ctx); err != nil { // initialize the watermark
			t.Fatal(err)
		}
		h.source.addCall(domain.CallOutcomeFact{RequestID: "request-resend-auth", UserID: user.ID,
			CompletedAt: h.now.Add(time.Second), Outcome: domain.NotifyOutcomeBooked})
		h.now = h.now.Add(2 * time.Second)
		if err := h.svc.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		status, err := h.svc.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if status.Email[domain.EmailFailed] != 1 || status.Email[domain.EmailRetry] != 0 || status.Email[domain.EmailSent] != 0 {
			t.Fatalf("status after auth failure = %+v", status.Email)
		}
		mu.Lock()
		first := calls
		mu.Unlock()
		if first != 1 {
			t.Fatalf("auth failure attempts = %d, want 1", first)
		}
		h.now = h.now.Add(2 * time.Minute)
		if err := h.svc.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		mu.Lock()
		defer mu.Unlock()
		if calls != 1 {
			t.Fatalf("auth-failed row retried: calls=%d", calls)
		}
	})

	t.Run("503 retries with the same idempotency key then sends", func(t *testing.T) {
		var mu sync.Mutex
		calls := 0
		var keys []string
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			mu.Lock()
			calls++
			call := calls
			keys = append(keys, r.Header.Get("Idempotency-Key"))
			mu.Unlock()
			_, _ = io.Copy(io.Discard, r.Body)
			if call == 1 {
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = io.WriteString(w, `{"message":"synthetic"}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"msg_retry_ok"}`)
		}))
		defer server.Close()
		h := newHarness(t, resendSenderFor(t, server), 0)
		user := h.verifiedUser("uid-resend-retry", "synthetic-resend-retry@example.test")
		h.setPreference(user.ID, true, true, true, true)
		ctx := context.Background()
		if err := h.svc.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		h.source.addCall(domain.CallOutcomeFact{RequestID: "request-resend-retry", UserID: user.ID,
			CompletedAt: h.now.Add(time.Second), Outcome: domain.NotifyOutcomeBooked})
		h.now = h.now.Add(2 * time.Second)
		if err := h.svc.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		status, err := h.svc.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if status.Email[domain.EmailRetry] != 1 || status.Email[domain.EmailSent] != 0 {
			t.Fatalf("status after 503 = %+v", status.Email)
		}
		h.now = h.now.Add(2 * time.Minute)
		if err := h.svc.RunOnce(ctx); err != nil {
			t.Fatal(err)
		}
		status, err = h.svc.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if status.Email[domain.EmailSent] != 1 || status.Email[domain.EmailRetry] != 0 {
			t.Fatalf("status after retry = %+v", status.Email)
		}
		mu.Lock()
		defer mu.Unlock()
		if len(keys) != 2 || keys[0] == "" || keys[0] != keys[1] {
			t.Fatalf("idempotency keys = %q", keys)
		}
	})
}
