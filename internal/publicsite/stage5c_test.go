package publicsite

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
)

// unreviewedRTLFixtureFS copies the reviewed English documents to an unreviewed Arabic
// fixture locale. It is test-only content and never a shipped/published locale.
func unreviewedRTLFixtureFS(t *testing.T) fstest.MapFS {
	t.Helper()
	fsys := embeddedMap(t)
	for name, file := range fsys {
		if !strings.HasPrefix(name, "content/en/") {
			continue
		}
		target := "content/ar/" + strings.TrimPrefix(name, "content/en/")
		data := file.Data
		if strings.HasPrefix(name, "content/en/pages/") || strings.HasPrefix(name, "content/en/legal/") {
			var doc map[string]any
			if err := json.Unmarshal(data, &doc); err != nil {
				t.Fatal(err)
			}
			doc["locale"] = "ar"
			encoded, err := json.Marshal(doc)
			if err != nil {
				t.Fatal(err)
			}
			data = encoded
		}
		fsys[target] = &fstest.MapFile{Data: data}
	}
	locales := readMapJSON(t, fsys, "content/locales.json")
	locales["locales"] = append(locales["locales"].([]any), map[string]any{
		"code": "ar", "name": "Arabic (test)", "dir": "rtl", "reviewed": false,
	})
	writeMapJSON(t, fsys, "content/locales.json", locales)
	return fsys
}

func TestStage5CPrivateRoutesStayOutOfPublicSearchOutputs(t *testing.T) {
	site := siteFor(t, embeddedFS, defaultCfg(), nil)
	privateHrefs := []string{
		`href="/app/notifications`, `href="/app/appointments`, `href="/app/support`,
		`href="/api/`, `href="/webhooks/`, `href="/dashboard`, `href="/orders`,
		`"url":"https://example.test/app/notifications`, `"url":"https://example.test/app/appointments`,
		`"url":"https://example.test/app/support`, `"url":"https://example.test/api/`,
		`"url":"https://example.test/dashboard`, `"url":"https://example.test/orders`,
	}
	for _, path := range []string{"/en/", "/en/how-it-works", "/en/pricing", "/en/markets", "/en/safety", "/en/help", "/en/about"} {
		rec := request(t, site, http.MethodGet, path, "example.test")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s status = %d", path, rec.Code)
		}
		body := bodyOf(rec)
		if !strings.Contains(body, `<meta name="robots" content="index,follow">`) {
			t.Errorf("%s reviewed page is not indexable", path)
		}
		for _, needle := range privateHrefs {
			if strings.Contains(body, needle) {
				t.Errorf("%s leaks private/public-boundary reference %q", path, needle)
			}
		}
		if strings.Contains(body, `hreflang="ar"`) || strings.Contains(body, `/ar/`) {
			t.Errorf("%s links an unreviewed locale", path)
		}
	}

	// Host-root robots keeps the API/webhook/health disallow and never explicitly allows
	// the noindex app/legacy SPA paths. It only advertises the reviewed English sitemap.
	robots := bodyOf(request(t, site, http.MethodGet, "/robots.txt", "example.test"))
	for _, needle := range []string{"Disallow: /api/", "Disallow: /webhooks/", "Disallow: /healthz", "Sitemap: https://example.test/sitemap.xml"} {
		if !strings.Contains(robots, needle) {
			t.Errorf("robots missing %q", needle)
		}
	}
	for _, forbidden := range []string{"Allow: /app", "Allow: /dashboard", "Allow: /orders", "Allow: /api", "/sitemaps/ar.xml", "notifications", "appointments", "/support", "exports"} {
		if strings.Contains(robots, forbidden) {
			t.Errorf("robots exposes private metadata %q", forbidden)
		}
	}

	// Sitemap index and per-locale sitemaps contain only reviewed English pages.
	index := bodyOf(request(t, site, http.MethodGet, "/sitemap.xml", "example.test"))
	if strings.Count(index, "<loc>") != 1 || !strings.Contains(index, "https://example.test/sitemaps/en.xml") {
		t.Errorf("sitemap index is not English-only: %s", index)
	}
	sitemap := bodyOf(request(t, site, http.MethodGet, "/sitemaps/en.xml", "example.test"))
	for _, forbidden := range []string{"/app", "/api/", "/webhooks/", "/healthz", "/dashboard", "/orders", "notifications", "appointments", "/support", "export", "legal"} {
		if strings.Contains(sitemap, forbidden) {
			t.Errorf("sitemap exposes %q", forbidden)
		}
	}
}

func TestStage5CUnreviewedLocaleStaysNoindexAndUnlisted(t *testing.T) {
	site := siteFor(t, unreviewedRTLFixtureFS(t), defaultCfg(), nil)
	rec := request(t, site, http.MethodGet, "/ar/", "example.test")
	if rec.Code != http.StatusOK {
		t.Fatalf("unreviewed fixture locale status = %d", rec.Code)
	}
	body := bodyOf(rec)
	if !strings.Contains(body, `<meta name="robots" content="noindex,nofollow">`) {
		t.Error("unreviewed locale is indexable")
	}
	if strings.Contains(body, `rel="canonical"`) || strings.Contains(body, `hreflang=`) {
		t.Error("unreviewed locale emitted canonical/hreflang")
	}
	if rec.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
		t.Errorf("unreviewed locale X-Robots-Tag = %q", rec.Header().Get("X-Robots-Tag"))
	}
	if got := request(t, site, http.MethodGet, "/sitemaps/ar.xml", "example.test").Code; got != http.StatusNotFound {
		t.Errorf("unreviewed locale sitemap status = %d, want 404", got)
	}
	index := bodyOf(request(t, site, http.MethodGet, "/sitemap.xml", "example.test"))
	if strings.Contains(index, "/sitemaps/ar.xml") {
		t.Error("sitemap index lists the unreviewed locale")
	}
	en := bodyOf(request(t, site, http.MethodGet, "/en/", "example.test"))
	if strings.Contains(en, `href="/ar/`) || strings.Contains(en, `hreflang="ar"`) {
		t.Error("reviewed English page links the unreviewed locale")
	}
}

func TestStage5CIndexabilityGateFailsClosedWithoutOriginOrMatchingHost(t *testing.T) {
	t.Run("origin unset", func(t *testing.T) {
		cfg := defaultCfg()
		cfg.Origin = ""
		site := siteFor(t, embeddedFS, cfg, nil)
		rec := request(t, site, http.MethodGet, "/en/pricing", "example.test")
		body := bodyOf(rec)
		if !strings.Contains(body, `<meta name="robots" content="noindex,nofollow">`) ||
			strings.Contains(body, `rel="canonical"`) || strings.Contains(body, `hreflang=`) {
			t.Error("origin-less page is not fail-closed noindex")
		}
		if rec.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
			t.Errorf("X-Robots-Tag = %q", rec.Header().Get("X-Robots-Tag"))
		}
		robots := bodyOf(request(t, site, http.MethodGet, "/robots.txt", "example.test"))
		if !strings.Contains(robots, "Disallow: /") || strings.Contains(robots, "Sitemap:") {
			t.Errorf("origin-less robots is not fail-closed: %s", robots)
		}
		if got := request(t, site, http.MethodGet, "/sitemap.xml", "example.test").Code; got != http.StatusNotFound {
			t.Errorf("origin-less sitemap status = %d, want 404", got)
		}
	})
	t.Run("host mismatch", func(t *testing.T) {
		site := siteFor(t, embeddedFS, defaultCfg(), nil)
		rec := request(t, site, http.MethodGet, "/en/", "preview.example.test")
		body := bodyOf(rec)
		if !strings.Contains(body, `<meta name="robots" content="noindex,nofollow">`) ||
			strings.Contains(body, `rel="canonical"`) || strings.Contains(body, `hreflang=`) {
			t.Error("host-mismatched page is not fail-closed noindex")
		}
		if got := request(t, site, http.MethodGet, "/sitemaps/en.xml", "preview.example.test").Code; got != http.StatusNotFound {
			t.Errorf("host-mismatched sitemap status = %d, want 404", got)
		}
		robots := bodyOf(request(t, site, http.MethodGet, "/robots.txt", "preview.example.test"))
		if !strings.Contains(robots, "Disallow: /") || strings.Contains(robots, "Sitemap:") {
			t.Errorf("host-mismatched robots is not fail-closed: %s", robots)
		}
	})
}
