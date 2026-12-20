package httpapi

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/app"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/metrics"
)

func TestRateLimitsDefaultOffAndClassesWithRetryAfter(t *testing.T) {
	// Default off: repeated auth posts are not limited.
	cfg := testConfig(t)
	a, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(New(cfg, a, "test").Handler)
	t.Cleanup(ts.Close)
	for i := 0; i < 3; i++ {
		resp := doRequest(t, ts, http.MethodPost, "/api/v1/auth/login", `{"email":"a@b.test","password":"x"}`)
		if resp.StatusCode == http.StatusTooManyRequests {
			t.Fatal("rate limiting was enabled by default")
		}
		resp.Body.Close()
	}

	cfg = testConfig(t)
	cfg.RateLimits = config.RateLimits{Enabled: true, JSON: `{"auth":{"requests":1,"window_seconds":60}}`}
	var logs bytes.Buffer
	a, err = app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	a.Log = slog.New(slog.NewTextHandler(&logs, nil))
	a.Metrics = metrics.NewRegistry()
	ts = httptest.NewServer(New(cfg, a, "test").Handler)
	t.Cleanup(ts.Close)
	first := doRequest(t, ts, http.MethodPost, "/api/v1/auth/login", `{"email":"a@b.test","password":"x"}`)
	first.Body.Close()
	second := doRequest(t, ts, http.MethodPost, "/api/v1/auth/login", `{"email":"a@b.test","password":"x"}`)
	if second.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want 429", second.StatusCode)
	}
	if second.Header.Get("Retry-After") == "" {
		t.Error("429 missing Retry-After")
	}
	if code := decodeErr(t, second).Error.Code; code != "rate_limited" {
		t.Errorf("code = %q", code)
	}
	if strings.Contains(logs.String(), "a@b.test") {
		t.Error("logs leaked the email")
	}
	var buf bytes.Buffer
	a.Metrics.Render(&buf)
	rendered := buf.String()
	if !strings.Contains(rendered, `insteadly_http_requests_total{class="auth",status_class="5xx"}`) {
		t.Errorf("metrics missing fixed HTTP series: %s", rendered)
	}
	if strings.Contains(rendered, "a@b.test") || strings.Contains(rendered, "/api/v1/auth/login") {
		t.Error("metrics leaked a high-cardinality value")
	}
}

func newRateLimitServer(t *testing.T, limits config.RateLimits) *httptest.Server {
	t.Helper()
	cfg := testConfig(t)
	cfg.RateLimits = limits
	a, err := app.New(cfg)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	ts := httptest.NewServer(New(cfg, a, "test").Handler)
	t.Cleanup(ts.Close)
	return ts
}

func doRequestWithForwardedFor(t *testing.T, ts *httptest.Server, xff string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/auth/login", strings.NewReader(`{"email":"a@b.test","password":"x"}`))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if xff != "" {
		req.Header.Set("X-Forwarded-For", xff)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("auth login: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestRateLimitsTrustedProxyUsesClientIPAndIgnoresSpoofedPrefix(t *testing.T) {
	ts := newRateLimitServer(t, config.RateLimits{
		Enabled:        true,
		JSON:           `{"auth":{"requests":1,"window_seconds":60}}`,
		TrustedProxies: "127.0.0.1/32",
	})
	first := doRequestWithForwardedFor(t, ts, "198.51.100.10")
	if first.StatusCode == http.StatusTooManyRequests {
		t.Fatal("first request for a client IP was limited")
	}
	second := doRequestWithForwardedFor(t, ts, "198.51.100.10")
	if second.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("same client IP status = %d, want 429", second.StatusCode)
	}
	if retry := second.Header.Get("Retry-After"); retry == "" || retry == "0" {
		t.Fatalf("429 Retry-After = %q", retry)
	}
	if code := decodeErr(t, second).Error.Code; code != "rate_limited" {
		t.Fatalf("429 code = %q", code)
	}
	other := doRequestWithForwardedFor(t, ts, "198.51.100.11")
	if other.StatusCode == http.StatusTooManyRequests {
		t.Fatal("a second client IP shared the first client's bucket")
	}
	spoofed := doRequestWithForwardedFor(t, ts, "203.0.113.99, 198.51.100.10")
	if spoofed.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("spoofed X-Forwarded-For prefix status = %d, want 429 for the rightmost client", spoofed.StatusCode)
	}
}

func TestRateLimitsIgnoredFromUntrustedPeer(t *testing.T) {
	ts := newRateLimitServer(t, config.RateLimits{
		Enabled:        true,
		JSON:           `{"auth":{"requests":1,"window_seconds":60}}`,
		TrustedProxies: "10.0.0.1/32",
	})
	first := doRequestWithForwardedFor(t, ts, "198.51.100.10")
	if first.StatusCode == http.StatusTooManyRequests {
		t.Fatal("first request was limited")
	}
	spoofed := doRequestWithForwardedFor(t, ts, "198.51.100.11")
	if spoofed.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("untrusted peer with changed X-Forwarded-For status = %d, want 429", spoofed.StatusCode)
	}
}

func TestRateLimitsSupportIPv6AndMalformedProxyHeaders(t *testing.T) {
	ts := newRateLimitServer(t, config.RateLimits{
		Enabled:        true,
		JSON:           `{"auth":{"requests":1,"window_seconds":60}}`,
		TrustedProxies: "127.0.0.1/32",
	})
	ipv6 := doRequestWithForwardedFor(t, ts, "2001:db8::1")
	if ipv6.StatusCode == http.StatusTooManyRequests {
		t.Fatal("first IPv6 client request was limited")
	}
	if again := doRequestWithForwardedFor(t, ts, "2001:db8::1"); again.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("same IPv6 client status = %d, want 429", again.StatusCode)
	}
	if other := doRequestWithForwardedFor(t, ts, "2001:db8::2"); other.StatusCode == http.StatusTooManyRequests {
		t.Fatal("a second IPv6 client shared the first client's bucket")
	}
	if malformed := doRequestWithForwardedFor(t, ts, "not-an-ip"); malformed.StatusCode == http.StatusTooManyRequests {
		t.Fatal("first malformed header fell into an already-used bucket")
	}
	if malformedAgain := doRequestWithForwardedFor(t, ts, "not-an-ip"); malformedAgain.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("malformed header state = %d, want 429 on the peer fallback bucket", malformedAgain.StatusCode)
	}
}

func TestRateLimiterBucketsAreBoundedAndExpire(t *testing.T) {
	rl := newRateLimiter(config.RateLimits{
		Enabled: true,
		JSON:    `{"general":{"requests":1000,"window_seconds":60}}`,
	})
	rl.maxBuckets = 8
	for i := 0; i < 200; i++ {
		principal := "ip:198.51.100." + strconv.Itoa(i)
		if allowed, _ := rl.allow("general", principal); !allowed {
			t.Fatalf("unique principal %d was limited", i)
		}
	}
	if len(rl.buckets) > rl.maxBuckets {
		t.Fatalf("buckets = %d, max = %d", len(rl.buckets), rl.maxBuckets)
	}

	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	expiring := newRateLimiter(config.RateLimits{
		Enabled: true,
		JSON:    `{"general":{"requests":10,"window_seconds":10}}`,
	})
	expiring.maxBuckets = 4
	expiring.now = func() time.Time { return now }
	for i := 0; i < 4; i++ {
		if allowed, _ := expiring.allow("general", "ip:203.0.113."+strconv.Itoa(i)); !allowed {
			t.Fatalf("expiring principal %d was limited", i)
		}
	}
	now = now.Add(20 * time.Second)
	if allowed, _ := expiring.allow("general", "ip:203.0.113.99"); !allowed {
		t.Fatal("new principal after expiry was limited")
	}
	if len(expiring.buckets) != 1 {
		t.Fatalf("expired buckets were not swept: %d", len(expiring.buckets))
	}
}
