package publicsite

import (
	"encoding/json"
	"fmt"
	"html/template"
	"sort"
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
	Variant string
	CtaID   string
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
	BuyHref  string
}

type marketRow struct {
	City         string
	Country      string
	Availability string
}

type cardView struct {
	Title  string
	Text   string
	Number int
}

type faqView struct {
	Question string
	Answer   string
}

type footerGroup struct {
	ID    string
	Title string
	Links []linkView
}

type blockView struct {
	Type    string
	Level   int
	Text    string
	Title   string
	Variant string
	Items   []string
	Ordered bool
	Headers []string
	Rows    [][]string
	Links   []linkView
	Actions []linkView
	Cards   []cardView
	Steps   []cardView
	FAQ     []faqView
	Packs   []packRow
	Markets []marketRow
}

// view is the template context for one rendered public response.
type view struct {
	SiteName            string
	Lang                string
	Dir                 string
	Title               string
	TitleAccent         string
	Eyebrow             string
	Lead                string
	Description         string
	DocumentTitle       string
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
	FooterGroups        []footerGroup
	Languages           []langOption
	Actions             []linkView
	Blocks              []blockView
	Draft               bool
	Provisional         bool
	Legal               bool
	Version             string
	EffectiveDate       string
	NotFound            bool
	Hero                bool
	AnalyticsConfigured bool
	Messages            map[string]string
}

// Msg returns the localized chrome string for key.
func (v view) Msg(key string) string { return v.Messages[key] }

func resolveLegalTokens(text string, identity LegalIdentity, draftToken string, final bool) string {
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
			if final {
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

	for _, navPage := range s.content.ReviewedPages(locale.Code) {
		item := linkView{Label: navPage.Nav.Label, Href: PagePath(locale.Code, navPage)}
		if page != nil && page.ID == navPage.ID {
			item.Current = true
		}
		v.Nav = append(v.Nav, item)
	}
	v.FooterGroups = s.footerGroups(locale.Code, messages, page)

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
	authorized := s.temporaryPublicationAuthorized(locale.Code, page)
	v.Title = resolveLegalTokens(s.displayLegalTitle(locale.Code, page), s.content.Identity, messages["draft_token"], page.Reviewed && !page.Provisional)
	v.TitleAccent = resolveLegalTokens(page.TitleAccent, s.content.Identity, messages["draft_token"], page.Reviewed && !page.Provisional)
	v.Eyebrow = resolveLegalTokens(page.Eyebrow, s.content.Identity, messages["draft_token"], page.Reviewed && !page.Provisional)
	v.Lead = resolveLegalTokens(page.Lead, s.content.Identity, messages["draft_token"], page.Reviewed && !page.Provisional)
	v.Description = resolveLegalTokens(s.displayLegalDescription(locale.Code, page), s.content.Identity, messages["draft_token"], page.Reviewed && !page.Provisional)
	v.DocumentTitle = v.Title
	if v.TitleAccent != "" {
		v.DocumentTitle += " " + v.TitleAccent
	}
	v.DocumentTitle += " | " + siteName
	v.Draft = !page.Reviewed
	v.NotFound = false
	v.Legal = page.Legal
	v.Provisional = page.Provisional && !authorized
	v.Version = page.Version
	v.EffectiveDate = page.EffectiveDate
	v.Hero = page.ID == "home"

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
	resolve := func(text string) string {
		return resolveLegalTokens(text, s.content.Identity, messages["draft_token"], page.Reviewed && !page.Provisional)
	}
	v.Actions = s.buildLinks(page.Locale, page.Actions, resolve)
	v.Blocks = s.buildBlocks(locale, page, opts, messages)
	v.ConfigJSON = s.configJSON(locale, page, opts, v.AnalyticsConfigured)
	return v, nil
}

func (s *Site) footerGroups(locale string, messages map[string]string, current *Page) []footerGroup {
	var groups []footerGroup
	productLinks := make([]linkView, 0)
	for _, navPage := range s.content.ReviewedPages(locale) {
		item := linkView{Label: navPage.Nav.Label, Href: PagePath(locale, navPage)}
		if current != nil && current.ID == navPage.ID {
			item.Current = true
		}
		productLinks = append(productLinks, item)
	}
	if len(productLinks) > 0 {
		groups = append(groups, footerGroup{ID: "footer-product", Title: messages["footer_product"], Links: productLinks})
	}

	companyPages := make([]*Page, 0)
	legalPages := make([]*Page, 0)
	for _, page := range s.content.Pages[locale] {
		if !page.Reviewed {
			continue
		}
		switch {
		case page.Legal:
			legalPages = append(legalPages, page)
		case page.Nav == nil:
			companyPages = append(companyPages, page)
		}
	}
	sort.Slice(companyPages, func(i, j int) bool { return companyPages[i].ID < companyPages[j].ID })
	if len(companyPages) > 0 {
		groups = append(groups, footerGroup{ID: "footer-company", Title: messages["footer_company"], Links: s.footerPageLinks(locale, companyPages, current)})
	}

	legalOrder := []string{"privacy", "terms", "refund-and-withdrawal", "cookies", "imprint", "subprocessors", "call-consent", "health-data-consent", "call-transcript-consent"}
	orderedLegal := make([]*Page, 0, len(legalPages))
	seen := make(map[string]bool, len(legalPages))
	for _, id := range legalOrder {
		for _, page := range legalPages {
			if page.ID == id {
				orderedLegal = append(orderedLegal, page)
				seen[id] = true
				break
			}
		}
	}
	extras := make([]*Page, 0)
	for _, page := range legalPages {
		if !seen[page.ID] {
			extras = append(extras, page)
		}
	}
	sort.Slice(extras, func(i, j int) bool { return extras[i].ID < extras[j].ID })
	orderedLegal = append(orderedLegal, extras...)
	if len(orderedLegal) > 0 {
		groups = append(groups, footerGroup{ID: "footer-legal", Title: messages["footer_legal"], Links: s.footerPageLinks(locale, orderedLegal, current)})
	}
	return groups
}

func (s *Site) footerPageLinks(locale string, pages []*Page, current *Page) []linkView {
	links := make([]linkView, 0, len(pages))
	for _, page := range pages {
		links = append(links, linkView{
			Label:   s.displayLegalTitle(locale, page),
			Href:    PagePath(locale, page),
			Current: current != nil && current.ID == page.ID,
		})
	}
	return links
}

type renderOptions struct {
	indexable        bool
	host             string
	nonce            string
	packs            []domain.PackOffer
	packBuyHrefs     map[string]string
	markets          []domain.Market
	catalogueVersion string
	notFound         bool
}

func (s *Site) buildLinks(locale string, links []BlockLink, resolve func(string) string) []linkView {
	views := make([]linkView, 0, len(links))
	for _, link := range links {
		href := link.Href
		if href == "" {
			href = PagePath(locale, s.content.PageByID(locale, link.Page))
		}
		views = append(views, linkView{
			Label:   resolve(link.Label),
			Href:    href,
			Variant: link.Variant,
			CtaID:   link.CtaID,
		})
	}
	return views
}

func (s *Site) buildBlocks(locale Locale, page *Page, opts renderOptions, messages map[string]string) []blockView {
	draftToken := messages["draft_token"]
	authorized := s.temporaryPublicationAuthorized(locale.Code, page)
	resolve := func(text string) string {
		return resolveLegalTokens(text, s.content.Identity, draftToken, page.Reviewed && !page.Provisional)
	}
	blocks := make([]blockView, 0, len(page.Blocks)+1)
	if page.ID == "pricing" && s.options.PaymentTest && !s.options.Live {
		blocks = append(blocks, blockView{
			Type:    "notice",
			Variant: "warning",
			Text:    messages["pricing_test_mode_notice"],
		})
	}
	for _, block := range page.Blocks {
		if authorized && block.Type == "provisional_notice" {
			continue
		}
		bv := blockView{
			Type:    block.Type,
			Level:   block.Level,
			Ordered: block.Ordered,
			Variant: block.Variant,
		}
		bv.Text = resolve(block.Text)
		bv.Title = resolve(block.Title)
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
		bv.Links = s.buildLinks(locale.Code, block.Links, resolve)
		bv.Actions = s.buildLinks(locale.Code, block.Actions, resolve)
		for _, card := range block.Cards {
			bv.Cards = append(bv.Cards, cardView{Title: resolve(card.Title), Text: resolve(card.Text)})
		}
		for i, step := range block.Steps {
			bv.Steps = append(bv.Steps, cardView{Title: resolve(step.Title), Text: resolve(step.Text), Number: i + 1})
		}
		for _, item := range block.FAQ {
			bv.FAQ = append(bv.FAQ, faqView{Question: resolve(item.Question), Answer: resolve(item.Answer)})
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
				row := packRow{
					Credits:  pack.Credits,
					Price:    formatPrice(locale.Code, pack.Currency, pack.PriceMinor),
					Validity: validity,
				}
				if href := opts.packBuyHrefs[pack.OfferID]; href != "" {
					row.BuyHref = href
				}
				bv.Packs = append(bv.Packs, row)
			}
			if s.options.Live && strings.TrimSpace(s.options.TaxDisplay) != "" {
				blocks = append(blocks, blockView{
					Type:    "notice",
					Variant: "info",
					Text:    s.options.TaxDisplay,
				})
			}
		case "market_table":
			for _, market := range opts.markets {
				availability := messages["market_unavailable"]
				if market.Enabled && market.Gates.All() {
					availability = messages["market_available"]
					if s.options.PaymentTest && !s.options.Live {
						availability = messages["market_test_label"]
					}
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
	return privacy != nil && privacy.Reviewed && !privacy.Provisional &&
		cookies != nil && cookies.Reviewed && !cookies.Provisional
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
