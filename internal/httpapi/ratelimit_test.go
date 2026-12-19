package httpapi

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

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
