package publicsite

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/catalogue"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/launch"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const consentVersion = 1

// Site is the public SSR handler: content, templates, SEO/indexability and assets.
type Site struct {
	content   *Content
	templates *template.Template
	assets    fs.FS
	cfg       config.PublicSite
	service   *catalogue.Service
	now       func() time.Time
	origin    *url.URL
	options   Options

	// temporaryPublication is set only after the exact owner launch authorization has
	// passed the production content gate. It affects presentation labels only; content
	// remains internally provisional and finality checks never consult it.
	temporaryPublication *launch.Authorization
}

// Options is the app's payment state passed into the public renderer. It is a small
// composition option, not another environment variable read by templates.
type Options struct {
	CheckoutEnabled bool
	// Live selects live-mode rendering.
	Live bool
	// TaxDisplay is the owner/counsel-approved live tax display. It has no default and is
	// rendered only when explicitly supplied.
	TaxDisplay string
	// TemporaryCheckout enables the scoped at-vienna/three-offer Buy path without
	// claiming the market is call-available.
	TemporaryCheckout bool
	// PreCallNotice is the owner-approved temporary notice for the pre-call credit sale.
	// It is never synthesized or defaulted.
	PreCallNotice string
}

// New loads the embedded content and templates. It fails fast on invalid content.
func New(cfg config.PublicSite, source ports.CatalogueSource, options ...Options) (*Site, error) {
	return newSite(cfg, source, embeddedFS, time.Now, options...)
}

func newSite(cfg config.PublicSite, source ports.CatalogueSource, fsys fs.FS, now func() time.Time, options ...Options) (*Site, error) {
	var opts Options
	if len(options) > 0 {
		opts = options[0]
	}
	content, err := Load(fsys)
	if err != nil {
		return nil, err
	}
	templates, err := template.New("site").ParseFS(fsys, "templates/*.html")
	if err != nil {
		return nil, fmt.Errorf("publicsite: parse templates: %w", err)
	}
	assets, err := fs.Sub(fsys, "assets")
	if err != nil {
		return nil, fmt.Errorf("publicsite: assets: %w", err)
	}
	cfg.Origin = strings.TrimRight(strings.TrimSpace(cfg.Origin), "/")
	cfg.AnalyticsProvider = strings.TrimSpace(cfg.AnalyticsProvider)
	if cfg.AnalyticsProvider == "" {
		cfg.AnalyticsProvider = "off"
	}
	s := &Site{
		content:   content,
		templates: templates,
		assets:    assets,
		cfg:       cfg,
		service:   &catalogue.Service{Source: source},
		now:       now,
		options:   opts,
	}
	if cfg.Origin != "" {
		origin, err := url.Parse(cfg.Origin)
		if err != nil {
			return nil, fmt.Errorf("publicsite: origin: %w", err)
		}
		s.origin = origin
	}
	if s.now == nil {
		s.now = time.Now
	}
	return s, nil
}

// Handler serves every public route the mux does not claim first (locale pages, root
// redirect, robots, sitemaps, assets and the public 404).
func (s *Site) Handler() http.Handler {
	return http.HandlerFunc(s.serveHTTP)
}

func (s *Site) serveHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path

	switch {
	case path == "/":
		w.Header().Set("Cache-Control", "no-cache")
		http.Redirect(w, r, "/"+s.content.DefaultLocale+"/", http.StatusFound)
		return
	case path == "/robots.txt":
		s.serveRobots(w, r)
		return
	case path == "/sitemap.xml":
		s.serveSitemapIndex(w, r)
		return
	case strings.HasPrefix(path, "/sitemaps/"):
		s.serveSitemap(w, r)
		return
	case strings.HasPrefix(path, "/site/assets/"):
		s.serveAsset(w, r)
		return
	case path == "/api" || strings.HasPrefix(path, "/api/"):
		writeJSONError(w, http.StatusNotFound, "not_found", "requested resource was not found")
		return
	case path == "/webhooks" || strings.HasPrefix(path, "/webhooks/"):
		writeJSONError(w, http.StatusNotFound, "not_found", "requested resource was not found")
		return
	}
	s.serveLocale(w, r)
}

func (s *Site) serveLocale(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	trimmed := strings.TrimPrefix(path, "/")
	trailing := strings.HasSuffix(trimmed, "/")
	if trailing {
		trimmed = strings.TrimSuffix(trimmed, "/")
	}
	segments := strings.Split(trimmed, "/")
	if len(segments) == 0 || segments[0] == "" {
		s.serveNotFound(w, r)
		return
	}
	for _, seg := range segments {
		if seg == "" || seg == "." || seg == ".." {
			s.serveNotFound(w, r)
			return
		}
	}
	locale, ok := s.content.LocaleByCode(segments[0])
	if !ok {
		s.serveNotFound(w, r)
		return
	}
	if len(segments) == 1 {
		if !trailing {
			w.Header().Set("Cache-Control", "no-cache")
			http.Redirect(w, r, "/"+locale.Code+"/", http.StatusMovedPermanently)
			return
		}
		page := s.content.PageBySlug(locale.Code, "")
		if page == nil {
			s.serveNotFound(w, r)
			return
		}
		s.servePage(w, r, locale, page)
		return
	}
	slug := strings.Join(segments[1:], "/")
	if trailing {
		w.Header().Set("Cache-Control", "no-cache")
		http.Redirect(w, r, "/"+locale.Code+"/"+slug, http.StatusMovedPermanently)
		return
	}
	page := s.content.PageBySlug(locale.Code, slug)
	if page == nil {
		s.serveNotFound(w, r)
		return
	}
	s.servePage(w, r, locale, page)
}

func (s *Site) servePage(w http.ResponseWriter, r *http.Request, locale Locale, page *Page) {
	nonce := newNonce()
	opts := renderOptions{host: r.Host, nonce: nonce}
	switch page.ID {
	case "pricing":
		snapshot, packs, err := s.service.ActivePacks(r.Context(), "", s.now())
		if err == nil {
			opts.packs = packs
			opts.catalogueVersion = snapshot.Version
			opts.packBuyHrefs = s.packBuyHrefs(r.Context(), snapshot, packs, s.now())
		}
	case "markets":
		_, markets, err := s.service.PublicMarkets(r.Context(), s.now())
		if err == nil {
			opts.markets = markets
		}
	}
	indexable := s.indexable(locale, page, r.Host)
	opts.indexable = indexable
	v, err := s.buildView(locale, page, opts)
	if err != nil {
		writePlainError(w, http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := s.templates.ExecuteTemplate(&buf, "layout", v); err != nil {
		writePlainError(w, http.StatusInternalServerError)
		return
	}
	setPageHeaders(w, nonce, indexable, v.AnalyticsConfigured)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(buf.Bytes())
}

// packBuyHrefs builds the server-generated /app/credits entry for each pack whose
// checkout the shared purchasability rule would accept. It returns no entry otherwise so
// pricing never renders a dead Buy action.
func (s *Site) packBuyHrefs(ctx context.Context, snapshot domain.CatalogueSnapshot, packs []domain.PackOffer, at time.Time) map[string]string {
	if !s.options.CheckoutEnabled {
		return nil
	}
	if s.options.TemporaryCheckout {
		if strings.TrimSpace(s.options.PreCallNotice) == "" {
			return nil
		}
		return s.temporaryPackBuyHrefs(ctx, at)
	}
	hrefs := make(map[string]string)
	for _, pack := range packs {
		chosenMarket := ""
		multiple := false
		for _, market := range snapshot.Markets {
			if !market.Enabled || !market.Gates.All() {
				continue
			}
			_, marketPacks, err := s.service.ActivePacks(ctx, market.ID, at)
			if err != nil {
				continue
			}
			purchasable := false
			for _, candidate := range marketPacks {
				if candidate.OfferID == pack.OfferID && catalogue.PackPurchasable(candidate, market) {
					purchasable = true
					break
				}
			}
			if !purchasable {
				continue
			}
			if chosenMarket == "" {
				chosenMarket = market.ID
			} else {
				multiple = true
				break
			}
		}
		if chosenMarket == "" {
			continue
		}
		marketID := ""
		if multiple {
			marketID = chosenMarket
		}
		href, ok := pricingEntryHref(pack.OfferID, marketID)
		if !ok {
			continue
		}
		hrefs[pack.OfferID] = href
	}
	return hrefs
}

// temporaryPackBuyHrefs uses only the dedicated scoped resolver: every link points at
// the exact at-vienna market while the market table still reports calls unavailable.
func (s *Site) temporaryPackBuyHrefs(ctx context.Context, at time.Time) map[string]string {
	_, packs, err := s.service.ActiveTemporaryCheckoutPacks(ctx, catalogue.TemporaryCheckoutMarketID, at)
	if err != nil {
		return nil
	}
	hrefs := make(map[string]string, len(packs))
	for _, pack := range packs {
		href, ok := pricingEntryHref(pack.OfferID, catalogue.TemporaryCheckoutMarketID)
		if !ok {
			continue
		}
		hrefs[pack.OfferID] = href
	}
	return hrefs
}

func (s *Site) serveNotFound(w http.ResponseWriter, r *http.Request) {
	locale := s.defaultLocale()
	trimmed := strings.TrimPrefix(r.URL.Path, "/")
	if first, _, _ := strings.Cut(trimmed, "/"); first != "" {
		if loc, ok := s.content.LocaleByCode(first); ok {
			locale = loc
		}
	}
	nonce := newNonce()
	v, err := s.buildView(locale, nil, renderOptions{notFound: true, nonce: nonce, host: r.Host})
	if err != nil {
		writePlainError(w, http.StatusInternalServerError)
		return
	}
	var buf bytes.Buffer
	if err := s.templates.ExecuteTemplate(&buf, "layout", v); err != nil {
		writePlainError(w, http.StatusInternalServerError)
		return
	}
	setPageHeaders(w, nonce, false, v.AnalyticsConfigured)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.WriteHeader(http.StatusNotFound)
	_, _ = w.Write(buf.Bytes())
}

func (s *Site) defaultLocale() Locale {
	loc, _ := s.content.LocaleByCode(s.content.DefaultLocale)
	return loc
}

func (s *Site) serveRobots(w http.ResponseWriter, r *http.Request) {
	failClosed := s.origin == nil || !sameHost(r.Host, s.origin)
	body := robotsPolicy(s.content.Crawler, s.originBase(), failClosed)
	setStaticHeaders(w, "text/plain; charset=utf-8", true)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}

func (s *Site) serveSitemapIndex(w http.ResponseWriter, r *http.Request) {
	if s.origin == nil || !sameHost(r.Host, s.origin) {
		s.serveNotFound(w, r)
		return
	}
	data, err := s.sitemapIndexXML()
	if err != nil {
		writePlainError(w, http.StatusInternalServerError)
		return
	}
	setStaticHeaders(w, "application/xml; charset=utf-8", true)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Site) serveSitemap(w http.ResponseWriter, r *http.Request) {
	if s.origin == nil || !sameHost(r.Host, s.origin) {
		s.serveNotFound(w, r)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/sitemaps/")
	if !strings.HasSuffix(name, ".xml") || strings.Contains(name, "/") {
		s.serveNotFound(w, r)
		return
	}
	code := strings.TrimSuffix(name, ".xml")
	locale, ok := s.content.LocaleByCode(code)
	if !ok || !locale.Reviewed {
		s.serveNotFound(w, r)
		return
	}
	data, err := s.sitemapXML(locale)
	if err != nil {
		writePlainError(w, http.StatusInternalServerError)
		return
	}
	setStaticHeaders(w, "application/xml; charset=utf-8", true)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func (s *Site) serveAsset(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/site/assets/")
	if name == "" || !fs.ValidPath(name) {
		s.serveNotFound(w, r)
		return
	}
	data, err := fs.ReadFile(s.assets, name)
	if err != nil {
		s.serveNotFound(w, r)
		return
	}
	sum := sha256.Sum256(data)
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	if ct := mime.TypeByExtension("." + strings.TrimPrefix(fileExt(name), ".")); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func fileExt(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[i:]
	}
	return ""
}

func setStaticHeaders(w http.ResponseWriter, contentType string, nosniff bool) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-cache")
	if nosniff {
		w.Header().Set("X-Content-Type-Options", "nosniff")
	}
}

func setPageHeaders(w http.ResponseWriter, nonce string, indexable bool, analyticsConfigured bool) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	w.Header().Set("X-Frame-Options", "DENY")
	if !indexable {
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	}
	script := "script-src 'self' 'nonce-" + nonce + "'"
	style := "style-src 'self'"
	connect := "connect-src 'self'"
	img := "img-src 'self' data:"
	if analyticsConfigured {
		script += " https://www.googletagmanager.com"
		connect += " https://www.google-analytics.com https://region1.google-analytics.com"
		img += " https://www.google-analytics.com https://region1.google-analytics.com"
	}
	csp := "default-src 'self'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'; object-src 'none'; " +
		img + "; " + style + "; " + script + "; " + connect
	w.Header().Set("Content-Security-Policy", csp)
}

func newNonce() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

func writePlainError(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = w.Write([]byte("internal error\n"))
}

func writeJSONError(w http.ResponseWriter, status int, code, message string) {
	type apiError struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	data, _ := json.Marshal(map[string]any{"error": apiError{Code: code, Message: message}})
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(append(data, '\n'))
}
