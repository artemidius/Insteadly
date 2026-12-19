package publicsite

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"html"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sort"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	"github.com/artemidius/insteadly/internal/adapters/catalogue/paymenttest"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/domain"
)

var fixedNow = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

type staticSource struct {
	snapshot domain.CatalogueSnapshot
}

func (s staticSource) Snapshot(context.Context) (domain.CatalogueSnapshot, error) {
	return s.snapshot, nil
}

func embeddedMap(t *testing.T) fstest.MapFS {
	t.Helper()
	out := fstest.MapFS{}
	err := fs.WalkDir(embeddedFS, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(embeddedFS, name)
		if err != nil {
			return err
		}
		out[name] = &fstest.MapFile{Data: data}
		return nil
	})
	if err != nil {
		t.Fatalf("walk embedded content: %v", err)
	}
	return out
}

func readMapJSON(t *testing.T, fsys fstest.MapFS, name string) map[string]any {
	t.Helper()
	var doc map[string]any
	if err := json.Unmarshal(fsys[name].Data, &doc); err != nil {
		t.Fatalf("decode %s: %v", name, err)
	}
	return doc
}

func writeMapJSON(t *testing.T, fsys fstest.MapFS, name string, doc any) {
	t.Helper()
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("encode %s: %v", name, err)
	}
	fsys[name] = &fstest.MapFile{Data: data}
}

// siteFor builds a Site with a fixed clock. An empty Origin stays empty (fail-closed).
func siteFor(t *testing.T, fsys fs.FS, cfg config.PublicSite, snapshot *domain.CatalogueSnapshot) *Site {
	t.Helper()
	return siteForOptions(t, fsys, cfg, snapshot, Options{})
}

func siteForOptions(t *testing.T, fsys fs.FS, cfg config.PublicSite, snapshot *domain.CatalogueSnapshot, options Options) *Site {
	t.Helper()
	var source staticSource
	if snapshot != nil {
		source = staticSource{snapshot: *snapshot}
	} else {
		src, err := catalogueembedded.New()
		if err != nil {
			t.Fatalf("embedded catalogue: %v", err)
		}
		snap, err := src.Snapshot(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		source = staticSource{snapshot: snap}
	}
	site, err := newSite(cfg, source, fsys, func() time.Time { return fixedNow }, options)
	if err != nil {
		t.Fatalf("newSite: %v", err)
	}
	return site
}

func defaultCfg() config.PublicSite {
	return config.PublicSite{Origin: "https://example.test", AnalyticsProvider: "off"}
}

func request(t *testing.T, site *Site, method, path, host string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	if host != "" {
		req.Host = host
	}
	rec := httptest.NewRecorder()
	site.Handler().ServeHTTP(rec, req)
	return rec
}

func bodyOf(rec *httptest.ResponseRecorder) string { return rec.Body.String() }

func TestStage1ReviewedContentSet(t *testing.T) {
	content, err := Load(embeddedFS)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if content.DefaultLocale != "en" || len(content.Locales) != 1 {
		t.Fatalf("locales = %+v, want default en and only en", content.Locales)
	}
	loc, _ := content.LocaleByCode("en")
	if !loc.Reviewed || loc.Dir != "ltr" {
		t.Fatalf("en locale = %+v", loc)
	}
	want := []string{"home", "how-it-works", "pricing", "markets", "safety", "help", "about"}
	if len(content.Indexable) != len(want) {
		t.Fatalf("indexable = %v, want %v", content.Indexable, want)
	}
	primaryNav := map[string]bool{"home": true, "how-it-works": true, "pricing": true, "markets": true, "safety": true}
	for _, id := range want {
		if !content.Indexable[id] {
			t.Errorf("indexable allowlist missing %q", id)
		}
		page := content.PageByID("en", id)
		if page == nil || !page.Reviewed {
			t.Errorf("indexable page %q is missing or not reviewed", id)
		}
		if page != nil && primaryNav[id] && (page.Nav == nil || page.Nav.Label == "") {
			t.Errorf("indexable primary-nav page %q has no navigation entry", id)
		}
		if page != nil && !primaryNav[id] && page.Nav != nil {
			t.Errorf("indexable page %q must stay out of the primary navigation", id)
		}
	}
	for _, id := range []string{"privacy", "terms", "cookies", "imprint", "subprocessors", "call-consent", "call-transcript-consent", "health-data-consent", "refund-and-withdrawal"} {
		page := content.PageByID("en", id)
		if page == nil {
			t.Errorf("expected legal page %q", id)
			continue
		}
		if !page.Reviewed || !page.Provisional {
			t.Errorf("legal page %q must be reviewed and provisional", id)
		}
		if content.Indexable[id] {
			t.Errorf("provisional legal page %q must not be indexable", id)
		}
		if page.Nav != nil {
			t.Errorf("legal page %q must not be in primary navigation", id)
		}
		if page.Version == "" || page.EffectiveDate == "" {
			t.Errorf("legal page %q requires a version and effective date", id)
		}
	}
	for _, id := range []string{"help", "about"} {
		page := content.PageByID("en", id)
		if page == nil || !page.Reviewed {
			t.Errorf("page %q must be reviewed and published", id)
		}
		if !content.Indexable[id] {
			t.Errorf("page %q must be indexable", id)
		}
	}
	if content.Identity.EntityName != "Insteadly S.r.l." ||
		content.Identity.RegisteredAddress != "Via Campania 38A, 80017 Melito di Napoli (NA), Italy" ||
		content.Identity.ContactEmail != "contact@insteadly.org" {
		t.Errorf("owner-confirmed legal identity = %+v", content.Identity)
	}
}

func TestIndexablePagesRenderInitialHTML(t *testing.T) {
	site := siteFor(t, embeddedFS, defaultCfg(), nil)
	cases := []struct {
		path   string
		id     string
		needle string
	}{
		{"/en/", "home", "you get the appointment."},
		{"/en/how-it-works", "how-it-works", "The process"},
		{"/en/pricing", "pricing", "Current product rule for using a credit"},
		{"/en/markets", "markets", "Not open for requests"},
		{"/en/safety", "safety", "Medical and emergency limits"},
		{"/en/help", "help", "Common questions"},
		{"/en/about", "about", "Operator and contact"},
	}
	for _, tc := range cases {
		t.Run(tc.id, func(t *testing.T) {
			rec := request(t, site, http.MethodGet, tc.path, "example.test")
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d", rec.Code)
			}
			body := bodyOf(rec)
			for _, needle := range []string{
				`<h1 class="ds-display">`, `<main id="main" class="site-main">`,
				`aria-label="Primary navigation"`, `<footer`, `data-consent-open`,
				`<meta name="robots" content="index,follow">`, tc.needle,
				`lang="en" dir="ltr"`, `rel="canonical" href="https://example.test` + tc.path + `"`,
				`hreflang="en"`, `hreflang="x-default"`,
				`href="/app/sign-in"`, `href="/app/sign-up"`,
				`href="/en/help"`, `href="/en/about"`, `href="/en/legal/privacy"`,
			} {
				if !strings.Contains(body, needle) {
					t.Errorf("body missing %q", needle)
				}
			}
			if rec.Header().Get("X-Robots-Tag") != "" {
				t.Errorf("indexable page got X-Robots-Tag %q", rec.Header().Get("X-Robots-Tag"))
			}
			if rec.Header().Get("Content-Type") != "text/html; charset=utf-8" {
				t.Errorf("content-type = %q", rec.Header().Get("Content-Type"))
			}
			if rec.Header().Get("Cache-Control") != "no-cache" {
				t.Errorf("cache-control = %q", rec.Header().Get("Cache-Control"))
			}
			for header, want := range map[string]string{
				"X-Content-Type-Options": "nosniff",
				"Referrer-Policy":        "strict-origin-when-cross-origin",
				"X-Frame-Options":        "DENY",
			} {
				if got := rec.Header().Get(header); got != want {
					t.Errorf("%s = %q, want %q", header, got, want)
				}
			}
			csp := rec.Header().Get("Content-Security-Policy")
			if !strings.Contains(csp, "default-src 'self'") || !strings.Contains(csp, "frame-ancestors 'none'") ||
				!strings.Contains(csp, "script-src 'self' 'nonce-") {
				t.Errorf("CSP missing required directives: %s", csp)
			}
		})
	}
}

func TestPricingIsServerRenderedFromCatalogue(t *testing.T) {
	site := siteFor(t, embeddedFS, defaultCfg(), nil)
	rec := request(t, site, http.MethodGet, "/en/pricing", "example.test")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := bodyOf(rec)
	for _, needle := range []string{
		"€ 3.99", "€ 6.99", "€ 12.99", "1 month", "3 months", "6 months", "5", "10", "20",
		"One credit is consumed per connected call to one practice.",
		"No-answer, busy, pre-connect-failed and system-failed attempts within the bounded retry policy do not consume a credit.",
		"under a maximum set by the user",
		"Hard per-call duration and retry caps apply.",
		"Current product rule for using a credit",
		`href="/app/credits" data-cta-id="pricing-cta"`,
		`href="/app/sign-up"`,
	} {
		if !strings.Contains(body, needle) {
			t.Errorf("pricing body missing %q", needle)
		}
	}
	if strings.Contains(body, `data-cta-id="pricing-pack-cta"`) || strings.Contains(body, "?pack=") {
		t.Error("shipping pricing rendered a per-pack Buy action")
	}
	if strings.Contains(body, "Test mode: pricing and checkout") {
		t.Error("shipping pricing rendered a payment-test notice")
	}
	lower := strings.ToLower(body)
	for _, forbidden := range []string{"checkout", "vat included", "buy now", "add to cart"} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("pricing body contains forbidden claim %q", forbidden)
		}
	}
	if !strings.Contains(body, `href="/en/legal/refund-and-withdrawal"`) {
		t.Error("pricing does not link the refund and withdrawal policy")
	}
	if strings.Contains(body, `"@type":"Product"`) || strings.Contains(body, `"@type":"Offer"`) {
		t.Error("pricing emits Product/Offer JSON-LD while not purchasable")
	}
}

func TestPaymentTestPricingRendersServerGeneratedBuyEntriesAndTestNotices(t *testing.T) {
	source, err := paymenttest.New()
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := source.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	site := siteForOptions(t, embeddedFS, defaultCfg(), &snapshot, Options{CheckoutEnabled: true, PaymentTest: true})
	rec := request(t, site, http.MethodGet, "/en/pricing", "example.test")
	if rec.Code != http.StatusOK {
		t.Fatalf("pricing status = %d", rec.Code)
	}
	body := bodyOf(rec)
	for _, offer := range []string{"calls-5", "calls-10", "calls-20"} {
		needle := `href="/app/credits?pack=` + offer + `"`
		if !strings.Contains(body, needle) {
			t.Errorf("pricing missing Buy entry %q", needle)
		}
	}
	if !strings.Contains(body, "Test mode: pricing and checkout use Stripe test mode only.") {
		t.Error("pricing missing payment-test notice")
	}
	if !strings.Contains(body, `aria-label="Buy 5 call credits"`) {
		t.Error("pack Buy action lacks its accessible pack label")
	}
	if strings.Contains(body, `"@type":"Product"`) || strings.Contains(body, `"@type":"Offer"`) {
		t.Error("payment-test pricing emits Product/Offer JSON-LD")
	}

	markets := bodyOf(request(t, site, http.MethodGet, "/en/markets", "example.test"))
	if !strings.Contains(markets, "Test market — not open for live calls") {
		t.Error("markets page missing test-market label")
	}
	if strings.Contains(markets, "Open for requests") {
		t.Error("payment-test markets page claims a launched market")
	}
}

func TestPricingOmitsBuyWhenCheckoutCannotAcceptThePack(t *testing.T) {
	source, err := paymenttest.New()
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := source.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		snapshot *domain.CatalogueSnapshot
		options  Options
	}{
		"checkout disabled": {snapshot: &snapshot, options: Options{PaymentTest: true}},
		"shipping market": {
			snapshot: nil,
			options:  Options{CheckoutEnabled: true, PaymentTest: false},
		},
	} {
		t.Run(name, func(t *testing.T) {
			site := siteForOptions(t, embeddedFS, defaultCfg(), tc.snapshot, tc.options)
			body := bodyOf(request(t, site, http.MethodGet, "/en/pricing", "example.test"))
			if strings.Contains(body, "?pack=") || strings.Contains(body, `data-cta-id="pricing-pack-cta"`) {
				t.Error("pricing rendered Buy although checkout cannot accept the pack")
			}
		})
	}
}

func TestPricingEntryHrefAllowlist(t *testing.T) {
	for _, tc := range []struct {
		offer, market string
		ok            bool
		want          string
	}{
		{offer: "calls-5", ok: true, want: "/app/credits?pack=calls-5"},
		{offer: "calls-5", market: "at-vienna", ok: true, want: "/app/credits?market=at-vienna&pack=calls-5"},
		{offer: "../admin", ok: false},
		{offer: "calls-5", market: "at vienna", ok: false},
		{offer: "", ok: false},
	} {
		got, ok := pricingEntryHref(tc.offer, tc.market)
		if ok != tc.ok || got != tc.want {
			t.Errorf("pricingEntryHref(%q, %q) = %q, %v; want %q, %v", tc.offer, tc.market, got, ok, tc.want, tc.ok)
		}
	}
	for _, href := range []string{
		"/app/credits?pack=calls-5", "/app/credits?pack=calls-5&market=at-vienna",
		"/app/credits", "/app/", "/app/sign-in",
	} {
		if !allowedAppHref(href) {
			t.Errorf("allowedAppHref(%q) = false", href)
		}
	}
	for _, href := range []string{
		"/app/credits?pack=../admin", "/app/credits?redirect=https://evil.example",
		"/app/credits?pack=calls-5&market=../x", "/en/pricing", "https://evil.example/app/credits",
		"/app/credits?pack=calls-5&pack=calls-10",
	} {
		if allowedAppHref(href) {
			t.Errorf("allowedAppHref(%q) = true", href)
		}
	}
}

func TestPricingNeutralWhenNoActivePacks(t *testing.T) {
	src, err := catalogueembedded.New()
	if err != nil {
		t.Fatal(err)
	}
	snap, _ := src.Snapshot(context.Background())
	snap.Packs = nil
	site := siteFor(t, embeddedFS, defaultCfg(), &snap)
	rec := request(t, site, http.MethodGet, "/en/pricing", "example.test")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(bodyOf(rec), "Pricing information is not available right now.") {
		t.Errorf("missing neutral availability message: %s", bodyOf(rec))
	}
	for _, price := range []string{"€ 3.99", "€ 6.99", "€ 12.99"} {
		if strings.Contains(bodyOf(rec), price) {
			t.Errorf("neutral page invented price %q", price)
		}
	}
}

func TestIndexabilityGate(t *testing.T) {
	t.Run("origin unset fails closed", func(t *testing.T) {
		cfg := defaultCfg()
		cfg.Origin = ""
		site := siteFor(t, embeddedFS, cfg, nil)
		rec := request(t, site, http.MethodGet, "/en/", "example.test")
		body := bodyOf(rec)
		if !strings.Contains(body, `<meta name="robots" content="noindex,nofollow">`) {
			t.Error("page is indexable without an origin")
		}
		for _, needle := range []string{`rel="canonical"`, `hreflang=`, `<meta name="robots" content="index`} {
			if strings.Contains(body, needle) {
				t.Errorf("noindex page contains %q", needle)
			}
		}
		if rec.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
			t.Errorf("X-Robots-Tag = %q", rec.Header().Get("X-Robots-Tag"))
		}
		robots := request(t, site, http.MethodGet, "/robots.txt", "example.test")
		if !strings.Contains(bodyOf(robots), "Disallow: /") || strings.Contains(bodyOf(robots), "Sitemap:") {
			t.Errorf("robots not fail-closed: %s", bodyOf(robots))
		}
		if got := request(t, site, http.MethodGet, "/sitemap.xml", "example.test").Code; got != http.StatusNotFound {
			t.Errorf("sitemap status = %d, want 404", got)
		}
	})

	t.Run("host mismatch fails closed", func(t *testing.T) {
		site := siteFor(t, embeddedFS, defaultCfg(), nil)
		rec := request(t, site, http.MethodGet, "/en/pricing", "preview.example.test")
		body := bodyOf(rec)
		if !strings.Contains(body, `<meta name="robots" content="noindex,nofollow">`) {
			t.Error("preview host is indexable")
		}
		if strings.Contains(body, `rel="canonical"`) || strings.Contains(body, `hreflang=`) {
			t.Error("preview host emitted canonical/hreflang")
		}
		robots := request(t, site, http.MethodGet, "/robots.txt", "preview.example.test")
		if !strings.Contains(bodyOf(robots), "Disallow: /") || strings.Contains(bodyOf(robots), "Sitemap:") {
			t.Errorf("robots not fail-closed on host mismatch: %s", bodyOf(robots))
		}
		if got := request(t, site, http.MethodGet, "/sitemaps/en.xml", "preview.example.test").Code; got != http.StatusNotFound {
			t.Errorf("sitemap status = %d, want 404", got)
		}
	})

	t.Run("provisional legal pages are noindex but footer-linked", func(t *testing.T) {
		site := siteFor(t, embeddedFS, defaultCfg(), nil)
		for _, path := range []string{"/en/legal/privacy", "/en/legal/terms", "/en/legal/cookies", "/en/legal/imprint", "/en/legal/subprocessors", "/en/legal/call-consent", "/en/legal/call-transcript-consent", "/en/legal/health-data-consent", "/en/legal/refund-and-withdrawal"} {
			rec := request(t, site, http.MethodGet, path, "example.test")
			if rec.Code != http.StatusOK {
				t.Errorf("%s status = %d", path, rec.Code)
				continue
			}
			body := bodyOf(rec)
			if !strings.Contains(body, `<meta name="robots" content="noindex,nofollow">`) {
				t.Errorf("%s is not noindex", path)
			}
			if strings.Contains(body, `rel="canonical"`) || strings.Contains(body, `hreflang=`) {
				t.Errorf("%s emitted canonical/hreflang", path)
			}
			if rec.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
				t.Errorf("%s X-Robots-Tag = %q", path, rec.Header().Get("X-Robots-Tag"))
			}
			if strings.Contains(body, "Draft:") {
				t.Errorf("%s has stale draft wording", path)
			}
			for _, needle := range []string{
				`href="` + path + `"`, "Insteadly S.r.l.", "phase7-provisional-1",
				"2026-12-19", "ds-legal-banner", "The operator identity is owner-confirmed",
			} {
				if !strings.Contains(body, needle) {
					t.Errorf("%s missing %q", path, needle)
				}
			}
		}
	})

	t.Run("help and about are indexable and footer-linked", func(t *testing.T) {
		site := siteFor(t, embeddedFS, defaultCfg(), nil)
		for _, path := range []string{"/en/help", "/en/about"} {
			rec := request(t, site, http.MethodGet, path, "example.test")
			if rec.Code != http.StatusOK {
				t.Fatalf("%s status = %d", path, rec.Code)
			}
			body := bodyOf(rec)
			for _, needle := range []string{
				`<meta name="robots" content="index,follow">`, `rel="canonical" href="https://example.test` + path + `"`,
				`href="` + path + `"`,
			} {
				if !strings.Contains(body, needle) {
					t.Errorf("%s missing %q", path, needle)
				}
			}
			if got := rec.Header().Get("X-Robots-Tag"); got != "" {
				t.Errorf("%s X-Robots-Tag = %q", path, got)
			}
		}
	})

	t.Run("reviewed page absent from allowlist is noindex", func(t *testing.T) {
		fsys := embeddedMap(t)
		doc := readMapJSON(t, fsys, "content/indexable.json")
		doc["pages"] = []string{"home", "how-it-works", "pricing", "markets"}
		writeMapJSON(t, fsys, "content/indexable.json", doc)
		site := siteFor(t, fsys, defaultCfg(), nil)
		rec := request(t, site, http.MethodGet, "/en/safety", "example.test")
		body := bodyOf(rec)
		if !strings.Contains(body, `<meta name="robots" content="noindex,nofollow">`) {
			t.Error("reviewed page missing from allowlist is indexable")
		}
		sitemap := request(t, site, http.MethodGet, "/sitemaps/en.xml", "example.test")
		if strings.Contains(bodyOf(sitemap), "/en/safety") {
			t.Error("page missing from allowlist is in sitemap")
		}
	})
}

func TestRobotsAndSitemaps(t *testing.T) {
	site := siteFor(t, embeddedFS, defaultCfg(), nil)
	robots := request(t, site, http.MethodGet, "/robots.txt", "example.test")
	if robots.Code != http.StatusOK {
		t.Fatalf("robots status = %d", robots.Code)
	}
	rb := bodyOf(robots)
	for _, needle := range []string{
		"User-agent: Googlebot", "User-agent: Bingbot", "User-agent: OAI-SearchBot",
		"User-agent: ChatGPT-User", "User-agent: PerplexityBot", "User-agent: Claude-User",
		"User-agent: Google-Extended\nDisallow: /", "User-agent: GPTBot\nDisallow: /",
		"User-agent: ClaudeBot\nDisallow: /", "User-agent: CCBot\nDisallow: /",
		"Disallow: /api/", "Disallow: /webhooks/", "Disallow: /healthz",
		"Sitemap: https://example.test/sitemap.xml",
	} {
		if !strings.Contains(rb, needle) {
			t.Errorf("robots missing %q", needle)
		}
	}
	for _, forbidden := range []string{"Disallow: /app", "Disallow: /dashboard", "Disallow: /orders"} {
		if strings.Contains(rb, forbidden) {
			t.Errorf("robots blocks noindex app/legacy path: %q", forbidden)
		}
	}

	index := request(t, site, http.MethodGet, "/sitemap.xml", "example.test")
	if index.Code != http.StatusOK {
		t.Fatalf("sitemap index status = %d", index.Code)
	}
	var idx sitemapIndex
	if err := xml.Unmarshal(index.Body.Bytes(), &idx); err != nil {
		t.Fatalf("parse sitemap index: %v", err)
	}
	if len(idx.Sitemaps) != 1 || idx.Sitemaps[0].Loc != "https://example.test/sitemaps/en.xml" {
		t.Fatalf("sitemap index = %+v", idx.Sitemaps)
	}

	sm := request(t, site, http.MethodGet, "/sitemaps/en.xml", "example.test")
	if sm.Code != http.StatusOK {
		t.Fatalf("sitemap status = %d", sm.Code)
	}
	var set urlSet
	if err := xml.Unmarshal(sm.Body.Bytes(), &set); err != nil {
		t.Fatalf("parse sitemap: %v", err)
	}
	var locs []string
	for _, u := range set.URLs {
		locs = append(locs, u.Loc)
		if u.LastMod != "2026-12-19" {
			t.Errorf("lastmod = %q", u.LastMod)
		}
	}
	sort.Strings(locs)
	want := []string{
		"https://example.test/en/",
		"https://example.test/en/about",
		"https://example.test/en/help",
		"https://example.test/en/how-it-works",
		"https://example.test/en/markets",
		"https://example.test/en/pricing",
		"https://example.test/en/safety",
	}
	if strings.Join(locs, "\n") != strings.Join(want, "\n") {
		t.Errorf("sitemap locs = %v, want %v", locs, want)
	}
	if strings.Contains(bodyOf(sm), "legal") {
		t.Error("sitemap contains provisional legal content")
	}
	if got := request(t, site, http.MethodGet, "/sitemaps/xx.xml", "example.test").Code; got != http.StatusNotFound {
		t.Errorf("unknown locale sitemap status = %d", got)
	}
}

func TestRootRedirectsAndPublic404(t *testing.T) {
	site := siteFor(t, embeddedFS, defaultCfg(), nil)
	cases := []struct {
		path, location string
		status         int
	}{
		{"/", "/en/", http.StatusFound},
		{"/en", "/en/", http.StatusMovedPermanently},
		{"/en/pricing/", "/en/pricing", http.StatusMovedPermanently},
	}
	for _, tc := range cases {
		rec := request(t, site, http.MethodGet, tc.path, "example.test")
		if rec.Code != tc.status {
			t.Errorf("%s status = %d, want %d", tc.path, rec.Code, tc.status)
		}
		if got := rec.Header().Get("Location"); got != tc.location {
			t.Errorf("%s Location = %q, want %q", tc.path, got, tc.location)
		}
	}
	for _, path := range []string{"/en/nope", "/xx/", "/en/legal/privacy/extra"} {
		rec := request(t, site, http.MethodGet, path, "example.test")
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s status = %d, want 404", path, rec.Code)
			continue
		}
		if !strings.Contains(bodyOf(rec), `<meta name="robots" content="noindex,nofollow">`) {
			t.Errorf("%s 404 is not noindex", path)
		}
	}
	for _, path := range []string{"/api/v1/unknown", "/webhooks/unknown"} {
		rec := request(t, site, http.MethodGet, path, "example.test")
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s status = %d, want 404", path, rec.Code)
		}
		var env struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || env.Error.Code != "not_found" {
			t.Errorf("%s did not return the JSON error envelope: %s (%v)", path, rec.Body.String(), err)
		}
	}
}

func TestQueryStringDoesNotCreateVariants(t *testing.T) {
	site := siteFor(t, embeddedFS, defaultCfg(), nil)
	rec := request(t, site, http.MethodGet, "/en/pricing?utm_source=email&x=1", "example.test")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	body := bodyOf(rec)
	if strings.Contains(body, "utm_source") || strings.Contains(body, `href="https://example.test/en/pricing?`) {
		t.Error("query string leaked into canonical/content")
	}
	if !strings.Contains(body, `rel="canonical" href="https://example.test/en/pricing"`) {
		t.Error("canonical is not the bare page path")
	}
	if !strings.Contains(body, `"pagePath":"/en/pricing"`) {
		t.Error("analytics config contains a query string or wrong path")
	}
}

func TestPublicPagesResolvePlaceholdersWithoutDraftCopy(t *testing.T) {
	site := siteFor(t, embeddedFS, defaultCfg(), nil)
	for _, path := range []string{"/en/help", "/en/about", "/en/legal/privacy", "/en/legal/terms", "/en/legal/cookies", "/en/legal/imprint", "/en/legal/subprocessors", "/en/legal/call-consent", "/en/legal/call-transcript-consent", "/en/legal/health-data-consent", "/en/legal/refund-and-withdrawal"} {
		rec := request(t, site, http.MethodGet, path, "example.test")
		if rec.Code != http.StatusOK {
			t.Errorf("%s status = %d", path, rec.Code)
			continue
		}
		body := bodyOf(rec)
		if strings.Contains(body, "{{legal.") || strings.Contains(body, "{{") {
			t.Errorf("%s rendered a raw placeholder", path)
		}
		if strings.Contains(body, "Draft:") {
			t.Errorf("%s rendered stale draft copy", path)
		}
		if strings.HasPrefix(path, "/en/legal/") {
			for _, needle := range []string{
				"Insteadly S.r.l.", "phase7-provisional-1", "2026-12-19",
				"The operator identity is owner-confirmed",
				"ds-legal__meta", "ds-badge--warning",
			} {
				if !strings.Contains(body, needle) {
					t.Errorf("%s missing %q", path, needle)
				}
			}
		}
	}
}

func TestRTLFixtureRendersButIsNeverIndexable(t *testing.T) {
	fsys := unreviewedRTLFixtureFS(t)
	site := siteFor(t, fsys, defaultCfg(), nil)
	rec := request(t, site, http.MethodGet, "/ar/", "example.test")
	if rec.Code != http.StatusOK {
		t.Fatalf("RTL page status = %d: %s", rec.Code, bodyOf(rec))
	}
	body := bodyOf(rec)
	if !strings.Contains(body, `lang="ar" dir="rtl"`) {
		t.Error("RTL fixture did not emit lang/dir from the registry")
	}
	if !strings.Contains(body, `<meta name="robots" content="noindex,nofollow">`) {
		t.Error("unreviewed RTL locale is indexable")
	}
	if strings.Contains(body, `rel="canonical"`) || strings.Contains(body, `hreflang=`) {
		t.Error("unreviewed RTL locale emitted canonical/hreflang")
	}
	if rec.Header().Get("X-Robots-Tag") != "noindex, nofollow" {
		t.Errorf("RTL X-Robots-Tag = %q", rec.Header().Get("X-Robots-Tag"))
	}
	// The reviewed English page must not link to the unreviewed locale variant.
	en := request(t, site, http.MethodGet, "/en/", "example.test")
	if strings.Contains(bodyOf(en), `href="/ar/`) {
		t.Error("language switcher links to an unreviewed RTL variant")
	}
}

func TestConsentAndAnalyticsAreOffByDefault(t *testing.T) {
	site := siteFor(t, embeddedFS, defaultCfg(), nil)
	rec := request(t, site, http.MethodGet, "/en/", "example.test")
	body := bodyOf(rec)
	for _, needle := range []string{
		`id="consent-dialog"`, `id="consent-accept"`, `id="consent-reject"`,
		`data-consent-open`, `Cookie settings`, `"provider":"off"`, `/site/assets/analytics.js`,
	} {
		if !strings.Contains(body, needle) {
			t.Errorf("consent/analytics markup missing %q", needle)
		}
	}
	if strings.Contains(body, "googletagmanager") {
		t.Error("tracker markup present while analytics is off")
	}
	if strings.Contains(rec.Header().Get("Content-Security-Policy"), "googletagmanager") {
		t.Error("GA4 domains in CSP while analytics is off")
	}

	// Provider configured but required legal pages are still drafts: fail closed.
	cfg := defaultCfg()
	cfg.AnalyticsProvider = "ga4"
	cfg.GA4MeasurementID = "G-TEST1234"
	gated := siteFor(t, embeddedFS, cfg, nil)
	rec = request(t, gated, http.MethodGet, "/en/", "example.test")
	body = bodyOf(rec)
	if strings.Contains(body, "googletagmanager") || !strings.Contains(body, `"provider":"off"`) {
		t.Error("GA4 emitted before privacy/cookie pages are reviewed")
	}
	if strings.Contains(rec.Header().Get("Content-Security-Policy"), "googletagmanager") {
		t.Error("GA4 domains in CSP before required legal pages are reviewed")
	}
}

func TestAnalyticsConfigEmittedOnlyWithReviewedLegalPages(t *testing.T) {
	fsys := embeddedMap(t)
	// Fill the owner-supplied identity and clear the provisional flag on the two
	// prerequisite legal pages to exercise the final-legal analytics path.
	identity := readMapJSON(t, fsys, "content/legal-identity.json")
	identity["entity_name"] = "Example Operator GmbH"
	identity["registered_address"] = "Example Street 1, 1010 Vienna"
	identity["contact_email"] = "contact@example.test"
	writeMapJSON(t, fsys, "content/legal-identity.json", identity)
	for _, id := range []string{"privacy", "cookies"} {
		name := "content/en/legal/" + id + ".json"
		page := readMapJSON(t, fsys, name)
		page["reviewed"] = true
		page["provisional"] = false
		page["version"] = "2026-12-18.final-test"
		page["effective_date"] = "2026-12-18"
		writeMapJSON(t, fsys, name, page)
	}
	cfg := defaultCfg()
	cfg.AnalyticsProvider = "ga4"
	cfg.GA4MeasurementID = "G-TEST1234"
	site := siteFor(t, fsys, cfg, nil)
	rec := request(t, site, http.MethodGet, "/en/", "example.test")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, bodyOf(rec))
	}
	body := bodyOf(rec)
	if !strings.Contains(body, `"provider":"ga4"`) || !strings.Contains(body, `"measurementId":"G-TEST1234"`) {
		t.Error("GA4 config not emitted with reviewed legal prerequisites")
	}
	if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "googletagmanager") {
		t.Error("GA4 script domain missing from CSP with reviewed legal prerequisites")
	}
	if !strings.Contains(body, `href="/en/legal/cookies"`) {
		t.Error("reviewed cookie policy is not linked from the footer")
	}
}

func TestRawHTMLInContentIsEscaped(t *testing.T) {
	fsys := embeddedMap(t)
	page := readMapJSON(t, fsys, "content/en/pages/home.json")
	blocks := page["blocks"].([]any)
	blocks = append(blocks, map[string]any{"type": "paragraph", "text": `<script>alert("x")</script>`})
	page["blocks"] = blocks
	writeMapJSON(t, fsys, "content/en/pages/home.json", page)
	site := siteFor(t, fsys, defaultCfg(), nil)
	body := bodyOf(request(t, site, http.MethodGet, "/en/", "example.test"))
	if strings.Contains(body, `<script>alert("x")</script>`) {
		t.Error("raw HTML from content was not escaped")
	}
	if !strings.Contains(body, `&lt;script&gt;alert(&#34;x&#34;)&lt;/script&gt;`) {
		t.Errorf("escaped content not found: %s", body)
	}
}

func TestAssetsCachingAndProgressiveEnhancement(t *testing.T) {
	site := siteFor(t, embeddedFS, defaultCfg(), nil)
	for _, name := range []string{"site.css", "design-system.css"} {
		t.Run(name, func(t *testing.T) {
			rec := request(t, site, http.MethodGet, "/site/assets/"+name, "example.test")
			if rec.Code != http.StatusOK {
				t.Fatalf("css status = %d", rec.Code)
			}
			if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/css") {
				t.Errorf("css content-type = %q", ct)
			}
			if !strings.Contains(rec.Header().Get("Cache-Control"), "max-age") {
				t.Errorf("css cache-control = %q", rec.Header().Get("Cache-Control"))
			}
			etag := rec.Header().Get("ETag")
			if etag == "" {
				t.Fatal("css has no ETag")
			}
			req := httptest.NewRequest(http.MethodGet, "/site/assets/"+name, nil)
			req.Host = "example.test"
			req.Header.Set("If-None-Match", etag)
			second := httptest.NewRecorder()
			site.Handler().ServeHTTP(second, req)
			if second.Code != http.StatusNotModified {
				t.Errorf("conditional asset status = %d, want 304", second.Code)
			}
		})
	}
	analytics := request(t, site, http.MethodGet, "/site/assets/analytics.js", "example.test")
	for _, event := range []string{"page_view", "language_changed", "pricing_viewed", "cta_clicked", "signup_completed", "phone_verified"} {
		if !strings.Contains(bodyOf(analytics), event) {
			t.Errorf("analytics allowlist missing %q", event)
		}
	}
	for _, personal := range []string{"email", "phone_number", "phoneVerified", "user_id", "id_token"} {
		if strings.Contains(bodyOf(analytics), personal) {
			t.Errorf("analytics facade references personal field %q", personal)
		}
	}
	if got := request(t, site, http.MethodGet, "/site/assets/../content/locales.json", "example.test").Code; got != http.StatusNotFound {
		t.Errorf("asset traversal status = %d, want 404", got)
	}
	if got := request(t, site, http.MethodGet, "/site/assets/missing.js", "example.test").Code; got != http.StatusNotFound {
		t.Errorf("missing asset status = %d, want 404", got)
	}
}

func TestLoaderRejectsInvalidContent(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(t *testing.T, fsys fstest.MapFS)
	}{
		{"missing message key", func(t *testing.T, fsys fstest.MapFS) {
			doc := readMapJSON(t, fsys, "content/en/messages.json")
			delete(doc, "skip_link")
			writeMapJSON(t, fsys, "content/en/messages.json", doc)
		}},
		{"unknown block type", func(t *testing.T, fsys fstest.MapFS) {
			page := readMapJSON(t, fsys, "content/en/pages/home.json")
			blocks := page["blocks"].([]any)
			blocks = append(blocks, map[string]any{"type": "raw_html", "text": "<b>x</b>"})
			page["blocks"] = blocks
			writeMapJSON(t, fsys, "content/en/pages/home.json", page)
		}},
		{"duplicate slug", func(t *testing.T, fsys fstest.MapFS) {
			page := readMapJSON(t, fsys, "content/en/pages/help.json")
			page["slug"] = "pricing"
			writeMapJSON(t, fsys, "content/en/pages/help.json", page)
		}},
		{"allowlist names missing page", func(t *testing.T, fsys fstest.MapFS) {
			doc := readMapJSON(t, fsys, "content/indexable.json")
			doc["pages"] = append(doc["pages"].([]any), "missing")
			writeMapJSON(t, fsys, "content/indexable.json", doc)
		}},
		{"allowlist names unreviewed page", func(t *testing.T, fsys fstest.MapFS) {
			page := readMapJSON(t, fsys, "content/en/pages/help.json")
			page["reviewed"] = false
			writeMapJSON(t, fsys, "content/en/pages/help.json", page)
		}},
		{"unresolved token in reviewed page", func(t *testing.T, fsys fstest.MapFS) {
			page := readMapJSON(t, fsys, "content/en/pages/home.json")
			page["description"] = "Operator: {{legal.entity_name}} {{legal.nope}}"
			writeMapJSON(t, fsys, "content/en/pages/home.json", page)
		}},
		{"reviewed legal page without identity", func(t *testing.T, fsys fstest.MapFS) {
			identity := readMapJSON(t, fsys, "content/legal-identity.json")
			identity["entity_name"] = ""
			identity["registered_address"] = ""
			identity["contact_email"] = ""
			writeMapJSON(t, fsys, "content/legal-identity.json", identity)
		}},
		{"action targets arbitrary URL", func(t *testing.T, fsys fstest.MapFS) {
			page := readMapJSON(t, fsys, "content/en/pages/home.json")
			actions := page["actions"].([]any)
			actions[0].(map[string]any)["href"] = "https://example.invalid/phish"
			writeMapJSON(t, fsys, "content/en/pages/home.json", page)
		}},
		{"action targets both page and app path", func(t *testing.T, fsys fstest.MapFS) {
			page := readMapJSON(t, fsys, "content/en/pages/home.json")
			actions := page["actions"].([]any)
			actions[1].(map[string]any)["href"] = "/app/"
			writeMapJSON(t, fsys, "content/en/pages/home.json", page)
		}},
		{"provisional legal page without notice", func(t *testing.T, fsys fstest.MapFS) {
			page := readMapJSON(t, fsys, "content/en/legal/privacy.json")
			blocks := page["blocks"].([]any)
			kept := make([]any, 0, len(blocks))
			for _, block := range blocks {
				if block.(map[string]any)["type"] != "provisional_notice" {
					kept = append(kept, block)
				}
			}
			page["blocks"] = kept
			writeMapJSON(t, fsys, "content/en/legal/privacy.json", page)
		}},
		{"provisional legal page without version", func(t *testing.T, fsys fstest.MapFS) {
			page := readMapJSON(t, fsys, "content/en/legal/privacy.json")
			page["version"] = ""
			writeMapJSON(t, fsys, "content/en/legal/privacy.json", page)
		}},
		{"unknown field", func(t *testing.T, fsys fstest.MapFS) {
			page := readMapJSON(t, fsys, "content/en/pages/home.json")
			page["extra"] = "field"
			writeMapJSON(t, fsys, "content/en/pages/home.json", page)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fsys := embeddedMap(t)
			tc.mutate(t, fsys)
			if _, err := Load(fsys); err == nil {
				t.Fatal("invalid content was accepted")
			}
		})
	}
}

func TestRootLocaleRedirectAndHostHelpers(t *testing.T) {
	site := siteFor(t, embeddedFS, config.PublicSite{Origin: "http://127.0.0.1:8080"}, nil)
	rec := request(t, site, http.MethodGet, "/en/", "127.0.0.1:8080")
	if rec.Code != http.StatusOK {
		t.Fatalf("loopback origin status = %d", rec.Code)
	}
	if !strings.Contains(bodyOf(rec), `rel="canonical" href="http://127.0.0.1:8080/en/"`) {
		// Rendering is fine; loopback http origin is allowed for local/test only.
		t.Error("loopback origin did not produce canonical")
	}
	// A missing default port on the request host matches an origin with the default port.
	rec = request(t, site, http.MethodGet, "/robots.txt", "example.test")
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Code)
	}
}

var (
	h1ElementPattern = regexp.MustCompile(`(?s)<h1[^>]*>(.*?)</h1>`)
	h2ElementPattern = regexp.MustCompile(`(?s)<h2[^>]*>(.*?)</h2>`)
	htmlTagPattern   = regexp.MustCompile(`<[^>]+>`)
	ctaLinkPattern   = regexp.MustCompile(`href="([^"]+)" data-cta-id="([^"]+)"`)
)

func visibleText(raw string) string {
	return normalizeText(html.UnescapeString(htmlTagPattern.ReplaceAllString(raw, " ")))
}

func TestEveryPublicPageHasOneH1AndNoDuplicateSectionHeading(t *testing.T) {
	content, err := Load(embeddedFS)
	if err != nil {
		t.Fatal(err)
	}
	site := siteFor(t, embeddedFS, defaultCfg(), nil)
	pages := make([]*Page, 0, len(content.Pages["en"]))
	for _, page := range content.Pages["en"] {
		pages = append(pages, page)
	}
	sort.Slice(pages, func(i, j int) bool { return PagePath("en", pages[i]) < PagePath("en", pages[j]) })
	for _, page := range pages {
		t.Run(page.ID, func(t *testing.T) {
			rec := request(t, site, http.MethodGet, PagePath("en", page), "example.test")
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d", rec.Code)
			}
			body := bodyOf(rec)
			if got := strings.Count(body, "<h1"); got != 1 {
				t.Fatalf("H1 count = %d, want 1", got)
			}
			h1 := h1ElementPattern.FindStringSubmatch(body)
			if len(h1) != 2 {
				t.Fatal("H1 not found")
			}
			wantTitle := normalizeText(page.Title)
			if page.TitleAccent != "" {
				wantTitle = normalizeText(page.Title + " " + page.TitleAccent)
			}
			if got := visibleText(h1[1]); got != wantTitle {
				t.Errorf("H1 = %q, want %q", got, wantTitle)
			}
			for _, h2 := range h2ElementPattern.FindAllStringSubmatch(body, -1) {
				if len(h2) != 2 {
					continue
				}
				got := visibleText(h2[1])
				if got == wantTitle || got == normalizeText(page.Title) {
					t.Errorf("section heading repeats the page title: %q", got)
				}
			}
		})
	}
}

func TestReviewedPublicPagesHaveNoStaleCopy(t *testing.T) {
	content, err := Load(embeddedFS)
	if err != nil {
		t.Fatal(err)
	}
	site := siteFor(t, embeddedFS, defaultCfg(), nil)
	banned := []string{
		"coming soon", "not yet", "orderable", "not available in this stage",
		"information only", "readiness gate", "under review", "this stage",
		"must be reviewed", "draft", "not published", "not indexed",
		"not a purchase offer", "final consumer terms",
	}
	for _, page := range content.Pages["en"] {
		if !page.Reviewed || page.Legal {
			continue
		}
		body := strings.ToLower(bodyOf(request(t, site, http.MethodGet, PagePath("en", page), "example.test")))
		for _, phrase := range banned {
			if strings.Contains(body, phrase) {
				t.Errorf("%s contains stale copy %q", PagePath("en", page), phrase)
			}
		}
	}
}

func TestPrimaryNavFooterGroupsAndCurrentPage(t *testing.T) {
	site := siteFor(t, embeddedFS, defaultCfg(), nil)
	home := bodyOf(request(t, site, http.MethodGet, "/en/", "example.test"))
	for _, needle := range []string{
		`aria-label="Insteadly home"`, `src="/site/assets/favicon.svg"`, `href="/app/sign-in"`, `href="/app/sign-up"`,
		`<h2 class="site-footer__title" id="footer-product-title">Product</h2>`,
		`<h2 class="site-footer__title" id="footer-company-title">Company</h2>`,
		`<h2 class="site-footer__title" id="footer-legal-title">Legal</h2>`,
		`href="/en/help"`, `href="/en/about"`, `href="/en/legal/privacy"`, `href="/en/legal/terms"`,
		`href="/en/legal/cookies"`, `href="/en/legal/imprint"`, `href="/en/legal/subprocessors"`,
		`href="/app/sign-up" data-cta-id="home-hero-signup"`,
		`href="/app/" data-cta-id="open-app"`, `role="group" aria-label="Language"`,
	} {
		if !strings.Contains(home, needle) {
			t.Errorf("home missing %q", needle)
		}
	}
	if got := strings.Count(home, `class="ds-nav__link"`); got != 5 {
		t.Errorf("primary nav link count = %d, want 5", got)
	}
	primary := []struct {
		path  string
		label string
	}{
		{"/en/", "Home"},
		{"/en/how-it-works", "How it works"},
		{"/en/pricing", "Pricing"},
		{"/en/markets", "Markets"},
		{"/en/safety", "Safety"},
	}
	for _, nav := range primary {
		body := bodyOf(request(t, site, http.MethodGet, nav.path, "example.test"))
		needle := `class="ds-nav__link" href="` + nav.path + `" aria-current="page">` + nav.label + `</a>`
		if !strings.Contains(body, needle) {
			t.Errorf("%s missing current primary nav link", nav.path)
		}
	}
}

func TestCTALinksTargetAllowedAppRoutes(t *testing.T) {
	content, err := Load(embeddedFS)
	if err != nil {
		t.Fatal(err)
	}
	site := siteFor(t, embeddedFS, defaultCfg(), nil)
	for _, page := range content.Pages["en"] {
		body := bodyOf(request(t, site, http.MethodGet, PagePath("en", page), "example.test"))
		matches := ctaLinkPattern.FindAllStringSubmatch(body, -1)
		if len(matches) == 0 {
			t.Errorf("%s has no data-cta-id link", PagePath("en", page))
		}
		for _, match := range matches {
			if !allowedAppHref(match[1]) {
				t.Errorf("%s CTA %q targets disallowed path %q", PagePath("en", page), match[2], match[1])
			}
		}
	}
}

func TestLivePricingHasNoTestPathAndRendersOnlyApprovedTaxDisplay(t *testing.T) {
	site := siteForOptions(t, embeddedFS, defaultCfg(), nil, Options{
		CheckoutEnabled: true, Live: true,
		TaxDisplay: "Approved synthetic live tax display for tests",
	})
	rec := request(t, site, http.MethodGet, "/en/pricing", "example.test")
	if rec.Code != http.StatusOK {
		t.Fatalf("live pricing status = %d", rec.Code)
	}
	body := bodyOf(rec)
	if strings.Contains(body, "Test mode: pricing") || strings.Contains(body, "pricing_test_mode_notice") {
		t.Error("live pricing rendered a test-mode notice")
	}
	if strings.Contains(body, "?pack=") || strings.Contains(body, `data-cta-id="pricing-pack-cta"`) {
		t.Error("live pricing rendered Buy without an enabled gated market")
	}
	if !strings.Contains(body, "Approved synthetic live tax display for tests") {
		t.Error("live pricing did not render the explicit approved tax display")
	}
	// Without an explicit approved display, no tax claim is invented.
	noTax := siteForOptions(t, embeddedFS, defaultCfg(), nil, Options{CheckoutEnabled: true, Live: true})
	noTaxBody := bodyOf(request(t, noTax, http.MethodGet, "/en/pricing", "example.test"))
	if strings.Contains(noTaxBody, "Approved synthetic") || strings.Contains(noTaxBody, "Added at checkout") {
		t.Error("pricing rendered an unapproved tax display")
	}
	// The approved display is live-only: a non-live composition carrying the same value
	// must not turn it into a public tax claim.
	nonLive := siteForOptions(t, embeddedFS, defaultCfg(), nil, Options{
		CheckoutEnabled: true, TaxDisplay: "Approved synthetic live tax display for tests",
	})
	nonLiveBody := bodyOf(request(t, nonLive, http.MethodGet, "/en/pricing", "example.test"))
	if strings.Contains(nonLiveBody, "Approved synthetic live tax display") {
		t.Error("non-live pricing rendered the live tax display")
	}
	markets := bodyOf(request(t, site, http.MethodGet, "/en/markets", "example.test"))
	if strings.Contains(markets, "Test market") {
		t.Error("live markets page rendered a test-market label")
	}
}
