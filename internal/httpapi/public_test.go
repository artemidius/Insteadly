package httpapi

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/app"
	"github.com/artemidius/insteadly/internal/core/config"
)

func apiHandler(t *testing.T, cfg config.Config, a *app.App) *API {
	t.Helper()
	api := newAPI(cfg, a, "test")
	return api
}

func decodeRecErr(t *testing.T, rec *httptest.ResponseRecorder) errEnvelope {
	t.Helper()
	var e errEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &e); err != nil {
		t.Fatalf("decode error envelope: %v: %s", err, rec.Body.String())
	}
	return e
}

func serve(t *testing.T, api *API, method, target, host string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	if host != "" {
		req.Host = host
	}
	rec := httptest.NewRecorder()
	api.routes().ServeHTTP(rec, req)
	return rec
}

func TestPublicCatalogueContract(t *testing.T) {
	cfg := testConfig(t)
	a, err := app.New(cfg)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	api := apiHandler(t, cfg, a)
	rec := serve(t, api, http.MethodGet, "/api/v1/public/catalogue", "example.test")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("content-type = %q", ct)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("cache-control = %q, want no-store", got)
	}
	var body struct {
		CatalogueVersion string  `json:"catalogue_version"`
		Market           *string `json:"market"`
		Packs            []struct {
			OfferID string `json:"offer_id"`
			Credits int    `json:"credits"`
			Price   struct {
				AmountMinor int64  `json:"amount_minor"`
				Currency    string `json:"currency"`
			} `json:"price"`
			ValidityMonths int     `json:"validity_months"`
			TaxTreatment   string  `json:"tax_treatment"`
			Version        string  `json:"version"`
			EffectiveFrom  string  `json:"effective_from"`
			EffectiveUntil *string `json:"effective_until"`
		} `json:"packs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.CatalogueVersion != "2026-12-18.1" || body.Market != nil {
		t.Errorf("version/market = %q/%v", body.CatalogueVersion, body.Market)
	}
	want := []struct {
		id       string
		credits  int
		minor    int64
		validity int
	}{
		{"calls-5", 5, 399, 1}, {"calls-10", 10, 699, 3}, {"calls-20", 20, 1299, 6},
	}
	if len(body.Packs) != len(want) {
		t.Fatalf("packs = %d: %s", len(body.Packs), rec.Body.String())
	}
	for i, w := range want {
		p := body.Packs[i]
		if p.OfferID != w.id || p.Credits != w.credits || p.Price.AmountMinor != w.minor ||
			p.Price.Currency != "EUR" || p.ValidityMonths != w.validity {
			t.Errorf("pack[%d] = %+v", i, p)
		}
		if p.TaxTreatment != "pending_review" || p.Version != "2026-12-18.1" {
			t.Errorf("pack[%d] tax/version = %q/%q", i, p.TaxTreatment, p.Version)
		}
		if p.EffectiveFrom != "2026-12-18T00:00:00Z" || p.EffectiveUntil != nil {
			t.Errorf("pack[%d] effective = %s/%v", i, p.EffectiveFrom, p.EffectiveUntil)
		}
	}
	raw := rec.Body.String()
	for _, forbidden := range []string{
		"stripe_price_id", "market_id", "enabled", "gates", "legal_document_versions",
		"directory_source", "data_region", "stripe", "pending_review_", "call_languages",
	} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("public catalogue leaks %q: %s", forbidden, raw)
		}
	}
}

func TestPublicCatalogueMarketQuery(t *testing.T) {
	cfg := testConfig(t)
	a, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	api := apiHandler(t, cfg, a)
	for _, market := range []string{"at-vienna", "unknown"} {
		rec := serve(t, api, http.MethodGet, "/api/v1/public/catalogue?market="+market, "example.test")
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s status = %d, want 404", market, rec.Code)
		}
		if code := decodeRecErr(t, rec).Error.Code; code != "not_found" {
			t.Errorf("%s code = %q", market, code)
		}
	}
}

func TestPublicCatalogueClockInjectionAndEmptyProjection(t *testing.T) {
	cfg := testConfig(t)
	a, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	api := apiHandler(t, cfg, a)
	api.now = func() time.Time { return time.Date(2026, 12, 17, 23, 59, 59, 0, time.UTC) }
	rec := serve(t, api, http.MethodGet, "/api/v1/public/catalogue", "example.test")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body struct {
		Packs []json.RawMessage `json:"packs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Packs == nil || len(body.Packs) != 0 {
		t.Errorf("packs before effective window = %v, want explicit empty array", body.Packs)
	}
	if !strings.Contains(rec.Body.String(), `"packs":[]`) {
		t.Errorf("empty projection is not []: %s", rec.Body.String())
	}
	api.now = func() time.Time { return time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC) }
	rec = serve(t, api, http.MethodGet, "/api/v1/public/catalogue", "example.test")
	var at struct {
		Packs []json.RawMessage `json:"packs"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &at); err != nil {
		t.Fatal(err)
	}
	if len(at.Packs) != 3 {
		t.Errorf("packs at effective_from = %d, want 3", len(at.Packs))
	}
}

func TestPublicMarketsContract(t *testing.T) {
	cfg := testConfig(t)
	a, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	api := apiHandler(t, cfg, a)
	rec := serve(t, api, http.MethodGet, "/api/v1/public/markets", "example.test")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("cache-control = %q", rec.Header().Get("Cache-Control"))
	}
	var body struct {
		Markets []struct {
			ID               string   `json:"id"`
			CountryCode      string   `json:"country_code"`
			City             string   `json:"city"`
			CitySlug         string   `json:"city_slug"`
			Timezone         string   `json:"timezone"`
			PhoneCountryCode string   `json:"phone_country_code"`
			Currency         string   `json:"currency"`
			CallLanguages    []string `json:"call_languages"`
			Available        bool     `json:"available"`
		} `json:"markets"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Markets) != 1 {
		t.Fatalf("markets = %d", len(body.Markets))
	}
	m := body.Markets[0]
	if m.ID != "at-vienna" || m.CountryCode != "AT" || m.City != "Vienna" || m.CitySlug != "vienna" ||
		m.Timezone != "Europe/Vienna" || m.PhoneCountryCode != "+43" || m.Currency != "EUR" ||
		m.Available || m.CallLanguages == nil || len(m.CallLanguages) != 0 {
		t.Errorf("market projection = %+v", m)
	}
	raw := rec.Body.String()
	for _, forbidden := range []string{"gates", "legal_document_versions", "directory_source", "data_region", "enabled", "stripe"} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("public markets leaks %q: %s", forbidden, raw)
		}
	}
}

func TestPublicEndpointsMethodAndNilTolerance(t *testing.T) {
	cfg := testConfig(t)
	a := &app.App{Config: cfg, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	api := apiHandler(t, cfg, a)
	for _, path := range []string{"/api/v1/public/catalogue", "/api/v1/public/markets"} {
		if got := serve(t, api, http.MethodPost, path, "example.test").Code; got != http.StatusMethodNotAllowed {
			t.Errorf("POST %s status = %d, want 405", path, got)
		}
		if got := serve(t, api, http.MethodHead, path, "example.test").Code; got != http.StatusServiceUnavailable {
			t.Errorf("HEAD %s status = %d, want 503 for a nil catalogue", path, got)
		}
	}
	for _, path := range []string{"/api/v1/public/catalogue", "/api/v1/public/markets"} {
		rec := serve(t, api, http.MethodGet, path, "example.test")
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("nil catalogue %s status = %d, want 503", path, rec.Code)
		}
		if code := decodeRecErr(t, rec).Error.Code; code != "catalogue_unavailable" {
			t.Errorf("nil catalogue code = %q", code)
		}
	}
}

func TestPublicSiteRoutingBoundaries(t *testing.T) {
	cfg := testConfig(t)
	cfg.PublicSite = config.PublicSite{Origin: "https://example.test", AnalyticsProvider: "off"}
	a, err := app.New(cfg)
	if err != nil {
		t.Fatalf("app.New: %v", err)
	}
	api := apiHandler(t, cfg, a)

	root := serve(t, api, http.MethodGet, "/", "example.test")
	if root.Code != http.StatusFound || root.Header().Get("Location") != "/en/" {
		t.Errorf("root = %d %q, want 302 /en/", root.Code, root.Header().Get("Location"))
	}

	page := serve(t, api, http.MethodGet, "/en/pricing", "example.test")
	if page.Code != http.StatusOK {
		t.Fatalf("public page status = %d", page.Code)
	}
	if !strings.Contains(page.Body.String(), `<meta name="robots" content="index,follow">`) {
		t.Error("matching host public page is not indexable")
	}
	if !strings.Contains(page.Body.String(), "€ 3.99") {
		t.Error("SSR pricing missing catalogue fact")
	}

	// App entry and legacy checkout return paths stay on the SPA and are noindex.
	for _, path := range []string{"/app", "/app/", "/app/orders", "/dashboard", "/orders", "/assets/app.js"} {
		rec := serve(t, api, http.MethodGet, path, "example.test")
		if rec.Code != http.StatusOK {
			t.Errorf("%s status = %d", path, rec.Code)
			continue
		}
		if rec.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
			t.Errorf("%s X-Robots-Tag = %q", path, rec.Header().Get("X-Robots-Tag"))
		}
	}
	app := serve(t, api, http.MethodGet, "/app/", "example.test")
	if !strings.Contains(app.Body.String(), `content="noindex,nofollow"`) {
		t.Error("app placeholder/index is missing the noindex meta tag")
	}

	// API/webhook misses keep the JSON envelope; public misses are HTML 404.
	for _, path := range []string{"/api/v1/does-not-exist", "/webhooks/does-not-exist"} {
		rec := serve(t, api, http.MethodGet, path, "example.test")
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s status = %d, want 404", path, rec.Code)
		}
		var env struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || env.Error.Code != "not_found" {
			t.Errorf("%s is not the JSON error envelope: %s", path, rec.Body.String())
		}
	}
	missing := serve(t, api, http.MethodGet, "/en/does-not-exist", "example.test")
	if missing.Code != http.StatusNotFound {
		t.Fatalf("public missing page status = %d", missing.Code)
	}
	if !strings.Contains(missing.Body.String(), "<html") ||
		!strings.Contains(missing.Body.String(), `<meta name="robots" content="noindex,nofollow">`) {
		t.Error("public 404 is not the noindex HTML page")
	}

	// Unknown API methods still get 405, not public HTML.
	if got := serve(t, api, http.MethodDelete, "/api/v1/public/catalogue", "example.test").Code; got != http.StatusMethodNotAllowed {
		t.Errorf("DELETE public catalogue status = %d, want 405", got)
	}
}

func TestPublicCatalogueUsesMatchingHostForCanonical(t *testing.T) {
	cfg := testConfig(t)
	cfg.PublicSite = config.PublicSite{Origin: "https://example.test"}
	a, err := app.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	api := apiHandler(t, cfg, a)
	match := serve(t, api, http.MethodGet, "/en/safety", "example.test")
	if !strings.Contains(match.Body.String(), `rel="canonical" href="https://example.test/en/safety"`) {
		t.Error("matching host has no canonical")
	}
	preview := serve(t, api, http.MethodGet, "/en/safety", "preview.example.test")
	if strings.Contains(preview.Body.String(), `rel="canonical"`) {
		t.Error("preview host has a canonical")
	}
	if preview.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
		t.Errorf("preview X-Robots-Tag = %q", preview.Header().Get("X-Robots-Tag"))
	}
}
