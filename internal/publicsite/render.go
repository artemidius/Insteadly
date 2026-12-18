package publicsite

import (
	"encoding/json"
	"fmt"
	"html/template"
	"strconv"
	"strings"

	"github.com/artemidius/insteadly/internal/core/domain"
)

type hreflangLink struct {
	Code string
	Href string
}

type linkView struct {
	Label   string
	Href    string
	Current bool
}

type langOption struct {
	Code    string
	Name    string
	Href    string
	Current bool
}

type packRow struct {
	Credits  int
	Price    string
	Validity string
}

type marketRow struct {
	City         string
	Country      string
	Availability string
}

type blockView struct {
	Type    string
	Level   int
	Text    string
	Items   []string
	Ordered bool
	Headers []string
	Rows    [][]string
	Links   []linkView
	Packs   []packRow
	Markets []marketRow
}

// view is the template context for one rendered public response.
type view struct {
	SiteName            string
	Lang                string
	Dir                 string
	Title               string
	DocumentTitle       string
	Description         string
	RobotsMeta          string
	Canonical           string
	Hreflangs           []hreflangLink
	GoogleVerification  string
	BingVerification    string
	JSONLD              template.JS
	ConfigJSON          template.JS
	Nonce               string
	HomeHref            string
	Nav                 []linkView
	Footer              []linkView
	Languages           []langOption
	Blocks              []blockView
	Draft               bool
	NotFound            bool
	AnalyticsConfigured bool
	Messages            map[string]string
}

// Msg returns the localized chrome string for key.
func (v view) Msg(key string) string { return v.Messages[key] }

func resolveLegalTokens(text string, identity LegalIdentity, draftToken string, reviewed bool) string {
	if !strings.Contains(text, "{{") {
		return text
	}
	return legalTokenPattern.ReplaceAllStringFunc(text, func(token string) string {
		match := legalTokenPattern.FindStringSubmatch(token)
		if len(match) != 2 {
			return token
		}
		field, ok := legalTokenFields[match[1]]
		if !ok {
			return token
		}
		value := strings.TrimSpace(field(identity))
		if value == "" {
			if reviewed {
				return token // validation catches this; render nothing silently
			}
			return draftToken
		}
		return value
	})
}

func (s *Site) buildView(locale Locale, page *Page, opts renderOptions) (view, error) {
	messages := s.content.Messages[locale.Code]
	siteName := messages["site_name"]
	v := view{
		SiteName:            siteName,
		Lang:                locale.Code,
		Dir:                 locale.Dir,
		RobotsMeta:          "noindex,nofollow",
		Nonce:               opts.nonce,
		GoogleVerification:  s.cfg.GoogleSiteVerification,
		BingVerification:    s.cfg.BingSiteVerification,
		Messages:            messages,
		HomeHref:            "/" + locale.Code + "/",
		NotFound:            opts.notFound,
		AnalyticsConfigured: s.analyticsAllowed(locale.Code),
	}

	// Navigation and footer only ever contain reviewed pages.
	for _, navPage := range s.content.ReviewedPages(locale.Code) {
		href := PagePath(locale.Code, navPage)
		label := navPage.Nav.Label
		item := linkView{Label: label, Href: href}
		if page != nil && page.ID == navPage.ID {
			item.Current = true
		}
		v.Nav = append(v.Nav, item)
		v.Footer = append(v.Footer, linkView{Label: label, Href: href})
	}
	for _, p := range s.content.Pages[locale.Code] {
		if p.Reviewed && p.Legal {
			v.Footer = append(v.Footer, linkView{Label: p.Title, Href: PagePath(locale.Code, p)})
		}
	}

	if opts.notFound {
		v.Title = messages["not_found_title"]
		v.DocumentTitle = v.Title + " | " + siteName
		v.Description = messages["not_found_body"]
		v.NotFound = true
		for _, loc := range s.content.Locales {
			v.Languages = append(v.Languages, langOption{Code: loc.Code, Name: loc.Name, Current: loc.Code == locale.Code})
		}
		v.JSONLD = ""
		v.ConfigJSON = s.configJSON(locale, nil, opts, v.AnalyticsConfigured)
		return v, nil
	}
	if page == nil {
		return view{}, fmt.Errorf("publicsite: render without page or not-found marker")
	}
	v.Title = resolveLegalTokens(page.Title, s.content.Identity, messages["draft_token"], page.Reviewed)
	v.Description = resolveLegalTokens(page.Description, s.content.Identity, messages["draft_token"], page.Reviewed)
	v.DocumentTitle = v.Title + " | " + siteName
	v.Draft = !page.Reviewed
	v.NotFound = false

	for _, loc := range s.content.Locales {
		option := langOption{Code: loc.Code, Name: loc.Name, Current: loc.Code == locale.Code}
		if loc.Reviewed {
			if variant := s.content.PageByID(loc.Code, page.ID); variant != nil && variant.Reviewed && s.content.Indexable[page.ID] {
				option.Href = PagePath(loc.Code, variant)
			}
		}
		v.Languages = append(v.Languages, option)
	}

	v.Canonical, v.Hreflangs, v.RobotsMeta = s.seoFor(locale, page, opts.host, opts.indexable)
	v.JSONLD = s.jsonLD(locale, page, opts.indexable, v.Canonical)
	v.Blocks = s.buildBlocks(locale, page, opts, messages)
	v.ConfigJSON = s.configJSON(locale, page, opts, v.AnalyticsConfigured)
	return v, nil
}

type renderOptions struct {
	indexable        bool
	host             string
	nonce            string
	packs            []domain.PackOffer
	markets          []domain.Market
	catalogueVersion string
	notFound         bool
}

func (s *Site) buildBlocks(locale Locale, page *Page, opts renderOptions, messages map[string]string) []blockView {
	draftToken := messages["draft_token"]
	resolve := func(text string) string {
		return resolveLegalTokens(text, s.content.Identity, draftToken, page.Reviewed)
	}
	blocks := make([]blockView, 0, len(page.Blocks))
	for _, block := range page.Blocks {
		bv := blockView{Type: block.Type, Level: block.Level, Ordered: block.Ordered}
		bv.Text = resolve(block.Text)
		for _, item := range block.Items {
			bv.Items = append(bv.Items, resolve(item))
		}
		for _, header := range block.Headers {
			bv.Headers = append(bv.Headers, resolve(header))
		}
		for _, row := range block.Rows {
			out := make([]string, 0, len(row))
			for _, cell := range row {
				out = append(out, resolve(cell))
			}
			bv.Rows = append(bv.Rows, out)
		}
		for _, link := range block.Links {
			target := s.content.PageByID(locale.Code, link.Page)
			bv.Links = append(bv.Links, linkView{Label: resolve(link.Label), Href: PagePath(locale.Code, target)})
		}
		switch block.Type {
		case "pack_table":
			for _, pack := range opts.packs {
				validity := strconv.Itoa(pack.ValidityMonths) + " "
				if pack.ValidityMonths == 1 {
					validity += messages["validity_month_one"]
				} else {
					validity += messages["validity_month_other"]
				}
				bv.Packs = append(bv.Packs, packRow{
					Credits:  pack.Credits,
					Price:    formatPrice(locale.Code, pack.Currency, pack.PriceMinor),
					Validity: validity,
				})
			}
		case "market_table":
			for _, market := range opts.markets {
				available := market.Enabled && market.Gates.All()
				availability := messages["market_unavailable"]
				if available {
					availability = messages["market_available"]
				}
				bv.Markets = append(bv.Markets, marketRow{
					City:         market.City,
					Country:      market.CountryCode,
					Availability: availability,
				})
			}
		}
		blocks = append(blocks, bv)
	}
	return blocks
}

func (s *Site) analyticsAllowed(locale string) bool {
	if s.cfg.AnalyticsProvider != "ga4" || strings.TrimSpace(s.cfg.GA4MeasurementID) == "" {
		return false
	}
	privacy := s.content.PageByID(locale, "privacy")
	cookies := s.content.PageByID(locale, "cookies")
	return privacy != nil && privacy.Reviewed && cookies != nil && cookies.Reviewed
}

func (s *Site) configJSON(locale Locale, page *Page, opts renderOptions, analyticsConfigured bool) template.JS {
	type analyticsConfig struct {
		Provider      string `json:"provider"`
		MeasurementID string `json:"measurementId,omitempty"`
	}
	type config struct {
		ConsentVersion   int             `json:"consentVersion"`
		Locale           string          `json:"locale"`
		PageID           string          `json:"pageId,omitempty"`
		PagePath         string          `json:"pagePath"`
		CatalogueVersion string          `json:"catalogueVersion,omitempty"`
		Analytics        analyticsConfig `json:"analytics"`
	}
	cfg := config{
		ConsentVersion: consentVersion,
		Locale:         locale.Code,
		PagePath:       "/",
		Analytics:      analyticsConfig{Provider: "off"},
	}
	if page != nil {
		cfg.PageID = page.ID
		cfg.PagePath = PagePath(locale.Code, page)
	}
	if page != nil && page.ID == "pricing" {
		cfg.CatalogueVersion = opts.catalogueVersion
	}
	if analyticsConfigured {
		cfg.Analytics = analyticsConfig{Provider: "ga4", MeasurementID: s.cfg.GA4MeasurementID}
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		return template.JS(`{"consentVersion":1,"analytics":{"provider":"off"}}`)
	}
	return template.JS(data)
}
