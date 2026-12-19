package httpapi

import (
	"net/http"
	"strings"
	"testing"

	"github.com/artemidius/insteadly/internal/app"
	"github.com/artemidius/insteadly/internal/core/config"
)

func TestStage5CPrivateRoutesStayNoindexAndNeverCached(t *testing.T) {
	cfg := testConfig(t)
	cfg.PublicSite = config.PublicSite{Origin: "https://example.test", AnalyticsProvider: "off"}
	a, err := app.New(cfg)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	api := apiHandler(t, cfg, a)

	// Stage 5A/5B owner and staff surfaces live under the noindex /app boundary.
	privatePages := []string{
		"/app/notifications", "/app/appointments", "/app/support", "/app/account",
		"/app/credits", "/app/requests", "/app/call-cards", "/app/search",
	}
	for _, path := range privatePages {
		rec := serve(t, api, http.MethodGet, path, "example.test")
		if rec.Code != http.StatusOK {
			t.Errorf("%s status = %d, want 200", path, rec.Code)
			continue
		}
		if got := rec.Header().Get("X-Robots-Tag"); got != "noindex, nofollow" {
			t.Errorf("%s X-Robots-Tag = %q, want noindex, nofollow", path, got)
		}
		if !strings.Contains(rec.Body.String(), `content="noindex,nofollow"`) {
			t.Errorf("%s SPA shell has no noindex meta", path)
		}
	}

	// Owner/API/export responses are never cached, and the staff route also sends nosniff.
	apiRoutes := []struct {
		method, path string
		nosniff      bool
	}{
		{http.MethodGet, "/api/v1/notifications", false},
		{http.MethodGet, "/api/v1/appointments", false},
		{http.MethodGet, "/api/v1/account/notification-preferences", false},
		{http.MethodGet, "/api/v1/account/consents", false},
		{http.MethodPost, "/api/v1/account/exports", false},
		{http.MethodGet, "/api/v1/support/me", true},
		{http.MethodGet, "/api/v1/support/audit", true},
	}
	for _, route := range apiRoutes {
		rec := serve(t, api, route.method, route.path, "example.test")
		if rec.Code == http.StatusOK || rec.Code == http.StatusInternalServerError {
			t.Errorf("%s %s unexpectedly succeeded without auth: %d", route.method, route.path, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s %s Cache-Control = %q, want no-store", route.method, route.path, got)
		}
		if route.nosniff && rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s %s missing nosniff", route.method, route.path)
		}
		if strings.Contains(rec.Body.String(), "<html") {
			t.Errorf("%s %s fell through to the SPA/public HTML", route.method, route.path)
		}
	}

	robots := serve(t, api, http.MethodGet, "/robots.txt", "example.test")
	for _, needle := range []string{"Disallow: /api/", "Disallow: /webhooks/", "Disallow: /healthz"} {
		if !strings.Contains(robots.Body.String(), needle) {
			t.Errorf("robots missing %q", needle)
		}
	}
	if strings.Contains(robots.Body.String(), "/app/notifications") || strings.Contains(robots.Body.String(), "/app/appointments") ||
		strings.Contains(robots.Body.String(), "/app/support") || strings.Contains(robots.Body.String(), "/account/exports") {
		t.Error("robots explicitly advertises a private route")
	}
}
