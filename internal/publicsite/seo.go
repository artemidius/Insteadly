package publicsite

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html/template"
	"net"
	"net/url"
	"sort"
	"strings"

	"golang.org/x/text/currency"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

// indexable applies the server-side double gate: reviewed locale, reviewed page, release
// allowlist, configured absolute origin and a matching request host.
func (s *Site) indexable(locale Locale, page *Page, host string) bool {
	if !locale.Reviewed || page == nil || !page.Reviewed || !s.content.Indexable[page.ID] {
		return false
	}
	if s.origin == nil || !sameHost(host, s.origin) {
		return false
	}
	return true
}

func (s *Site) seoFor(locale Locale, page *Page, host string, requested bool) (canonical string, alternates []hreflangLink, robotsMeta string) {
	if !requested || !s.indexable(locale, page, host) {
		return "", nil, "noindex,nofollow"
	}
	base := s.originBase()
	canonical = base + PagePath(locale.Code, page)
	for _, alt := range s.content.Locales {
		if !alt.Reviewed {
			continue
		}
		variant := s.content.PageByID(alt.Code, page.ID)
		if variant == nil || !variant.Reviewed || !s.content.Indexable[page.ID] {
			continue
		}
		alternates = append(alternates, hreflangLink{Code: alt.Code, Href: base + PagePath(alt.Code, variant)})
	}
	if def, ok := s.content.LocaleByCode(s.content.DefaultLocale); ok && def.Reviewed {
		if variant := s.content.PageByID(def.Code, page.ID); variant != nil && variant.Reviewed && s.content.Indexable[page.ID] {
			alternates = append(alternates, hreflangLink{Code: "x-default", Href: base + PagePath(def.Code, variant)})
		}
	}
	return canonical, alternates, "index,follow"
}

func (s *Site) jsonLD(locale Locale, page *Page, indexable bool, canonical string) template.JS {
	if !indexable || page == nil || canonical == "" || s.origin == nil {
		return ""
	}
	base := s.originBase()
	siteName := s.content.Messages[locale.Code]["site_name"]
	graph := []any{
		map[string]any{
			"@type": "WebSite", "name": siteName, "url": base + "/" + s.content.DefaultLocale + "/",
			"inLanguage": locale.Code,
		},
	}
	if page.ID != "home" {
		home := s.content.PageByID(locale.Code, "home")
		if home != nil && home.Reviewed {
			if homePage := home; homePage != nil {
				items := []any{
					map[string]any{"@type": "ListItem", "position": 1, "name": siteName, "item": base + PagePath(locale.Code, homePage)},
					map[string]any{"@type": "ListItem", "position": 2, "name": s.displayLegalTitle(locale.Code, page), "item": canonical},
				}
				graph = append(graph, map[string]any{"@type": "BreadcrumbList", "itemListElement": items})
			}
		}
	}
	if s.content.Identity.EntityName != "" {
		org := map[string]any{"@type": "Organization", "name": s.content.Identity.EntityName}
		if s.content.Identity.RegisteredAddress != "" {
			org["address"] = s.content.Identity.RegisteredAddress
		}
		if s.content.Identity.ContactEmail != "" {
			org["email"] = s.content.Identity.ContactEmail
		}
		graph = append(graph, org)
	}
	if page.ID == "home" || page.ID == "how-it-works" {
		service := map[string]any{
			"@type":       "Service",
			"name":        "Insteadly appointment call requests",
			"description": "An AI voice assistant that calls medical practices to request appointments on behalf of the user.",
		}
		if s.content.Identity.EntityName != "" {
			service["provider"] = map[string]any{"@type": "Organization", "name": s.content.Identity.EntityName}
		}
		graph = append(graph, service)
	}
	data, err := json.Marshal(map[string]any{"@context": "https://schema.org", "@graph": graph})
	if err != nil {
		return ""
	}
	return template.JS(data)
}

func (s *Site) originBase() string {
	if s.origin == nil {
		return ""
	}
	return s.origin.Scheme + "://" + s.origin.Host
}

func sameHost(requestHost string, origin *url.URL) bool {
	if origin == nil || requestHost == "" {
		return false
	}
	reqName, reqPort, err := net.SplitHostPort(requestHost)
	if err != nil {
		reqName = strings.Trim(requestHost, "[]")
		reqPort = ""
	}
	reqName = strings.Trim(reqName, "[]")
	if !strings.EqualFold(reqName, origin.Hostname()) {
		return false
	}
	originPort := origin.Port()
	if originPort == "" {
		if origin.Scheme == "https" {
			originPort = "443"
		} else {
			originPort = "80"
		}
	}
	if reqPort == "" {
		reqPort = "443"
	}
	return reqPort == originPort
}

// formatPrice formats an integer minor-unit amount in the given locale/currency.
func formatPrice(localeCode, currencyCode string, minor int64) string {
	unit, err := currency.ParseISO(currencyCode)
	if err == nil {
		tag, tagErr := language.Parse(localeCode)
		if tagErr == nil {
			printer := message.NewPrinter(tag)
			return printer.Sprintf("%v", currency.Symbol(unit.Amount(float64(minor)/100)))
		}
	}
	return fmt.Sprintf("%s %.2f", currencyCode, float64(minor)/100)
}

type sitemapIndex struct {
	XMLName  xml.Name     `xml:"sitemapindex"`
	Xmlns    string       `xml:"xmlns,attr"`
	Sitemaps []sitemapRef `xml:"sitemap"`
}

type sitemapRef struct {
	Loc string `xml:"loc"`
}

type urlSet struct {
	XMLName xml.Name   `xml:"urlset"`
	Xmlns   string     `xml:"xmlns,attr"`
	URLs    []urlEntry `xml:"url"`
}

type urlEntry struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

func (s *Site) indexablePages(locale string) []*Page {
	pages := make([]*Page, 0)
	for _, page := range s.content.Pages[locale] {
		if page.Reviewed && s.content.Indexable[page.ID] {
			pages = append(pages, page)
		}
	}
	sort.Slice(pages, func(i, j int) bool { return PagePath(locale, pages[i]) < PagePath(locale, pages[j]) })
	return pages
}

func (s *Site) sitemapIndexXML() ([]byte, error) {
	base := s.originBase()
	index := sitemapIndex{Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	for _, loc := range s.content.Locales {
		if !loc.Reviewed || len(s.indexablePages(loc.Code)) == 0 {
			continue
		}
		index.Sitemaps = append(index.Sitemaps, sitemapRef{Loc: base + "/sitemaps/" + loc.Code + ".xml"})
	}
	return marshalXML(index)
}

func (s *Site) sitemapXML(locale Locale) ([]byte, error) {
	base := s.originBase()
	set := urlSet{Xmlns: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	for _, page := range s.indexablePages(locale.Code) {
		set.URLs = append(set.URLs, urlEntry{Loc: base + PagePath(locale.Code, page), LastMod: page.Updated})
	}
	return marshalXML(set)
}

func marshalXML(v any) ([]byte, error) {
	data, err := xml.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), data...), nil
}

// robotsPolicy renders the host-root robots policy. A failClosed policy disallows all
// crawl access (no origin or a host mismatch).
func robotsPolicy(crawler CrawlerPolicy, origin string, failClosed bool) string {
	var b strings.Builder
	if failClosed {
		b.WriteString("User-agent: *\nDisallow: /\n")
		return b.String()
	}
	for _, agent := range crawler.Allow {
		b.WriteString("User-agent: " + agent + "\nAllow: /\n")
		for _, rule := range crawler.Disallow {
			b.WriteString("Disallow: " + rule + "\n")
		}
		b.WriteString("\n")
	}
	for _, agent := range crawler.TrainingDisallowed {
		b.WriteString("User-agent: " + agent + "\nDisallow: /\n\n")
	}
	b.WriteString("User-agent: *\nAllow: /\n")
	for _, rule := range crawler.Disallow {
		b.WriteString("Disallow: " + rule + "\n")
	}
	b.WriteString("\nSitemap: " + origin + "/sitemap.xml\n")
	return b.String()
}
