// Package publicsite implements the server-rendered public site: embedded structured
// content, html/template rendering, metadata, SEO artifacts, the indexability gate and
// the consent-gated public analytics facade.
package publicsite

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"time"
)

// embeddedFS carries the public site content, templates and assets into the binary.
//
//go:embed all:content all:templates all:assets
var embeddedFS embed.FS

// Locale is one entry in the locale registry.
type Locale struct {
	Code     string `json:"code"`
	Name     string `json:"name"`
	Dir      string `json:"dir"`
	Reviewed bool   `json:"reviewed"`
}

// NavLink marks a page as a navigation entry and gives its label and order.
type NavLink struct {
	Label string `json:"label"`
	Order int    `json:"order"`
}

// BlockLink is an internal link to another page id in the same locale.
type BlockLink struct {
	Label string `json:"label"`
	Page  string `json:"page"`
}

// Block is one typed content block. Unknown types and unknown fields are rejected.
type Block struct {
	Type    string      `json:"type"`
	Level   int         `json:"level,omitempty"`
	Text    string      `json:"text,omitempty"`
	Items   []string    `json:"items,omitempty"`
	Ordered bool        `json:"ordered,omitempty"`
	Headers []string    `json:"headers,omitempty"`
	Rows    [][]string  `json:"rows,omitempty"`
	Links   []BlockLink `json:"links,omitempty"`
}

// Page is one localized content document.
type Page struct {
	ID            string   `json:"id"`
	Slug          string   `json:"slug"`
	Locale        string   `json:"locale"`
	Title         string   `json:"title"`
	Description   string   `json:"description"`
	Reviewed      bool     `json:"reviewed"`
	Updated       string   `json:"updated"`
	Nav           *NavLink `json:"nav,omitempty"`
	Blocks        []Block  `json:"blocks"`
	Version       string   `json:"version,omitempty"`
	EffectiveDate string   `json:"effective_date,omitempty"`

	// Legal is derived from the source directory, never from the JSON document.
	Legal bool `json:"-"`
}

// LegalIdentity is the owner-supplied legal identity. Empty fields are intentional until
// the owner and counsel approve them.
type LegalIdentity struct {
	EntityName        string `json:"entity_name"`
	RegisteredAddress string `json:"registered_address"`
	ContactEmail      string `json:"contact_email"`
}

// CrawlerPolicy is the data-driven robots policy.
type CrawlerPolicy struct {
	Version            string   `json:"version"`
	Allow              []string `json:"allow"`
	TrainingDisallowed []string `json:"training_disallowed"`
	Disallow           []string `json:"disallow"`
}

// Content is the validated public-site content model.
type Content struct {
	DefaultLocale string
	Locales       []Locale
	Pages         map[string]map[string]*Page // locale -> page id -> page
	Indexable     map[string]bool
	Identity      LegalIdentity
	Crawler       CrawlerPolicy
	Messages      map[string]map[string]string // locale -> key -> text
	// RequiredLegal maps a locale to the ordered legal page IDs that must be
	// accepted before account creation. Page content remains the single source.
	RequiredLegal map[string][]string

	localeByCode map[string]Locale
}

var (
	localeCodePattern = regexp.MustCompile(`^[a-z]{2,3}(-[a-z0-9]{2,8})*$`)
	pageSlugPattern   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*(/[a-z0-9]+(-[a-z0-9]+)*)*$`)
	legalTokenPattern = regexp.MustCompile(`\{\{legal\.([a-z_]+)\}\}`)
	messageKeyPattern = regexp.MustCompile(`^[a-z0-9_]+$`)
	pageIDPattern     = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

var legalTokenFields = map[string]func(LegalIdentity) string{
	"entity_name":        func(l LegalIdentity) string { return l.EntityName },
	"registered_address": func(l LegalIdentity) string { return l.RegisteredAddress },
	"contact_email":      func(l LegalIdentity) string { return l.ContactEmail },
}

var requiredMessageKeys = []string{
	"site_name", "skip_link", "nav_label", "footer_label", "language_label", "app_link",
	"cookie_settings", "consent_title", "consent_body", "consent_accept", "consent_reject",
	"consent_close", "consent_off", "consent_accepted", "consent_rejected",
	"consent_privacy_note", "draft_notice", "draft_token", "pricing_unavailable",
	"pricing_title", "credit_rule_title", "markets_title", "market_available",
	"market_unavailable", "market_none", "pack_credits", "pack_price", "pack_validity",
	"validity_month_one", "validity_month_other", "tax_pending_note", "service_not_orderable",
	"not_found_title", "not_found_body", "not_found_home", "footer_note",
	"market_city", "market_country", "market_availability", "credits_cta",
}

func readJSON(fsys fs.FS, name string, dst any) error {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return fmt.Errorf("publicsite: read %s: %w", name, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return fmt.Errorf("publicsite: decode %s: %w", name, err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return fmt.Errorf("publicsite: %s: trailing data", name)
	}
	return nil
}

// Load reads, validates and returns the content model from fsys. It is exported so tests
// and future authoring tools can validate the same content the binary embeds.
func Load(fsys fs.FS) (*Content, error) {
	c := &Content{
		Pages:         make(map[string]map[string]*Page),
		Indexable:     make(map[string]bool),
		Messages:      make(map[string]map[string]string),
		RequiredLegal: make(map[string][]string),
		localeByCode:  make(map[string]Locale),
	}

	var localesFile struct {
		Default string   `json:"default"`
		Locales []Locale `json:"locales"`
	}
	if err := readJSON(fsys, "content/locales.json", &localesFile); err != nil {
		return nil, err
	}
	if len(localesFile.Locales) == 0 {
		return nil, fmt.Errorf("publicsite: locales: at least one locale is required")
	}
	for i, loc := range localesFile.Locales {
		where := fmt.Sprintf("publicsite: locales[%d]", i)
		if !localeCodePattern.MatchString(loc.Code) {
			return nil, fmt.Errorf("%s: code %q must be a lowercase BCP 47 tag", where, loc.Code)
		}
		if _, ok := c.localeByCode[loc.Code]; ok {
			return nil, fmt.Errorf("%s: duplicate locale %q", where, loc.Code)
		}
		if loc.Dir != "ltr" && loc.Dir != "rtl" {
			return nil, fmt.Errorf("%s: dir must be ltr or rtl", where)
		}
		if strings.TrimSpace(loc.Name) == "" {
			return nil, fmt.Errorf("%s: name is required", where)
		}
		c.localeByCode[loc.Code] = loc
		c.Locales = append(c.Locales, loc)
	}
	if _, ok := c.localeByCode[localesFile.Default]; !ok {
		return nil, fmt.Errorf("publicsite: default locale %q is not in the registry", localesFile.Default)
	}
	c.DefaultLocale = localesFile.Default

	if err := readJSON(fsys, "content/legal-identity.json", &c.Identity); err != nil {
		return nil, err
	}
	if err := readJSON(fsys, "content/crawler-policy.json", &c.Crawler); err != nil {
		return nil, err
	}
	if err := validateCrawlerPolicy(c.Crawler); err != nil {
		return nil, err
	}

	for _, loc := range c.Locales {
		messages := make(map[string]string)
		if err := readJSON(fsys, "content/"+loc.Code+"/messages.json", &messages); err != nil {
			return nil, err
		}
		for _, key := range requiredMessageKeys {
			if strings.TrimSpace(messages[key]) == "" {
				return nil, fmt.Errorf("publicsite: %s messages: missing or empty key %q", loc.Code, key)
			}
		}
		for key := range messages {
			if !messageKeyPattern.MatchString(key) {
				return nil, fmt.Errorf("publicsite: %s messages: invalid key %q", loc.Code, key)
			}
		}
		c.Messages[loc.Code] = messages

		pages := make(map[string]*Page)
		slugs := make(map[string]string)
		for _, dir := range []struct {
			kind string
			path string
		}{{"pages", "content/" + loc.Code + "/pages/*.json"}, {"legal", "content/" + loc.Code + "/legal/*.json"}} {
			files, err := fs.Glob(fsys, dir.path)
			if err != nil {
				return nil, fmt.Errorf("publicsite: glob %s: %w", dir.path, err)
			}
			sort.Strings(files)
			if dir.kind == "pages" && len(files) == 0 {
				return nil, fmt.Errorf("publicsite: %s: no page documents", loc.Code)
			}
			for _, name := range files {
				var page Page
				if err := readJSON(fsys, name, &page); err != nil {
					return nil, err
				}
				page.Legal = dir.kind == "legal"
				if err := validatePage(&page, loc, c); err != nil {
					return nil, fmt.Errorf("publicsite: %s: %w", name, err)
				}
				if _, ok := pages[page.ID]; ok {
					return nil, fmt.Errorf("publicsite: %s: duplicate page id %q", loc.Code, page.ID)
				}
				if other, ok := slugs[page.Slug]; ok {
					return nil, fmt.Errorf("publicsite: %s: duplicate slug %q (%s and %s)", loc.Code, page.Slug, other, page.ID)
				}
				pages[page.ID] = &page
				slugs[page.Slug] = page.ID
			}
		}
		c.Pages[loc.Code] = pages
		for _, page := range pages {
			if err := validatePageLinks(page, c); err != nil {
				return nil, fmt.Errorf("publicsite: %s: %s: %w", loc.Code, page.ID, err)
			}
		}
	}

	if err := validateLocaleCompleteness(c); err != nil {
		return nil, err
	}
	if err := loadRequiredLegal(c, fsys); err != nil {
		return nil, err
	}

	var indexable struct {
		Pages []string `json:"pages"`
	}
	if err := readJSON(fsys, "content/indexable.json", &indexable); err != nil {
		return nil, err
	}
	for _, id := range indexable.Pages {
		if c.Indexable[id] {
			return nil, fmt.Errorf("publicsite: indexable: duplicate page id %q", id)
		}
		page := c.Pages[c.DefaultLocale][id]
		if page == nil {
			return nil, fmt.Errorf("publicsite: indexable: unknown page id %q", id)
		}
		if !page.Reviewed {
			return nil, fmt.Errorf("publicsite: indexable: page %q is not reviewed", id)
		}
		c.Indexable[id] = true
	}
	return c, nil
}

// loadRequiredLegal validates the consent-required manifest. Required documents may
// remain drafts: the fail-closed state has to be representable without inventing a
// reviewed version. Every listed ID must be a known legal page in that locale.
func loadRequiredLegal(c *Content, fsys fs.FS) error {
	var manifest struct {
		Schema  int                 `json:"schema"`
		Locales map[string][]string `json:"locales"`
	}
	if err := readJSON(fsys, "content/consent-required.json", &manifest); err != nil {
		return err
	}
	if manifest.Schema != 1 {
		return fmt.Errorf("publicsite: consent-required: schema must be 1")
	}
	if len(manifest.Locales) == 0 {
		return fmt.Errorf("publicsite: consent-required: at least one locale is required")
	}
	for locale, ids := range manifest.Locales {
		if _, ok := c.localeByCode[locale]; !ok {
			return fmt.Errorf("publicsite: consent-required: unknown locale %q", locale)
		}
		if len(ids) == 0 {
			return fmt.Errorf("publicsite: consent-required: %s has no required documents", locale)
		}
		seen := make(map[string]struct{}, len(ids))
		for _, id := range ids {
			if _, dup := seen[id]; dup {
				return fmt.Errorf("publicsite: consent-required: %s: duplicate document %q", locale, id)
			}
			seen[id] = struct{}{}
			page := c.Pages[locale][id]
			if page == nil {
				return fmt.Errorf("publicsite: consent-required: %s: unknown legal page %q", locale, id)
			}
			if !page.Legal {
				return fmt.Errorf("publicsite: consent-required: %s: %q is not a legal page", locale, id)
			}
		}
		c.RequiredLegal[locale] = append([]string(nil), ids...)
	}
	return nil
}

func validateLocaleCompleteness(c *Content) error {
	reference := c.Pages[c.DefaultLocale]
	ids := make([]string, 0, len(reference))
	for id := range reference {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, loc := range c.Locales {
		pages := c.Pages[loc.Code]
		if len(pages) != len(reference) {
			return fmt.Errorf("publicsite: locale %s: has %d pages, want %d", loc.Code, len(pages), len(reference))
		}
		for _, id := range ids {
			ref := reference[id]
			got := pages[id]
			if got == nil {
				return fmt.Errorf("publicsite: locale %s: missing page %q", loc.Code, id)
			}
			if got.Slug != ref.Slug {
				return fmt.Errorf("publicsite: locale %s: page %q slug %q differs from default %q", loc.Code, id, got.Slug, ref.Slug)
			}
		}
	}
	return nil
}

func validatePage(page *Page, loc Locale, c *Content) error {
	where := fmt.Sprintf("page %q", page.ID)
	if strings.TrimSpace(page.ID) == "" {
		return fmt.Errorf("%s: id is required", where)
	}
	if !pageIDPattern.MatchString(page.ID) {
		return fmt.Errorf("%s: id must be lowercase letters, digits and hyphens", where)
	}
	if page.Locale != loc.Code {
		return fmt.Errorf("%s: locale %q does not match directory %q", where, page.Locale, loc.Code)
	}
	if strings.TrimSpace(page.Title) == "" || strings.TrimSpace(page.Description) == "" {
		return fmt.Errorf("%s: title and description are required", where)
	}
	if _, err := time.Parse("2006-01-02", page.Updated); err != nil {
		return fmt.Errorf("%s: updated must be YYYY-MM-DD", where)
	}
	if page.Slug == "" {
		if page.ID != "home" {
			return fmt.Errorf("%s: only home may have an empty slug", where)
		}
	} else {
		if !pageSlugPattern.MatchString(page.Slug) {
			return fmt.Errorf("%s: slug %q must be lowercase, hyphenated and slash-separated", where, page.Slug)
		}
		if page.ID == "home" {
			return fmt.Errorf("%s: home must have an empty slug", where)
		}
	}
	if page.Legal {
		if !strings.HasPrefix(page.Slug, "legal/") {
			return fmt.Errorf("%s: legal pages must live under legal/", where)
		}
	} else if strings.HasPrefix(page.Slug, "legal/") {
		return fmt.Errorf("%s: non-legal page must not use the legal/ prefix", where)
	}
	if page.Nav != nil {
		if strings.TrimSpace(page.Nav.Label) == "" || page.Nav.Order <= 0 {
			return fmt.Errorf("%s: nav requires a label and positive order", where)
		}
	}
	if len(page.Blocks) == 0 {
		return fmt.Errorf("%s: at least one block is required", where)
	}
	texts := []string{page.Title, page.Description}
	if page.Nav != nil {
		texts = append(texts, page.Nav.Label)
	}
	for i, block := range page.Blocks {
		if err := validateBlock(block, page, c); err != nil {
			return fmt.Errorf("%s: block[%d]: %w", where, i, err)
		}
		texts = append(texts, blockTexts(block)...)
	}
	for _, text := range texts {
		if err := validateTokens(text, page, c); err != nil {
			return fmt.Errorf("%s: %w", where, err)
		}
	}
	if page.Legal && page.Reviewed {
		for field, value := range map[string]string{
			"entity_name": c.Identity.EntityName, "registered_address": c.Identity.RegisteredAddress,
			"contact_email": c.Identity.ContactEmail,
		} {
			if strings.TrimSpace(value) == "" {
				return fmt.Errorf("%s: reviewed legal page requires legal identity %s", where, field)
			}
		}
		if strings.TrimSpace(page.Version) == "" || strings.TrimSpace(page.EffectiveDate) == "" {
			return fmt.Errorf("%s: reviewed legal page requires version and effective_date", where)
		}
	}
	if page.EffectiveDate != "" {
		if _, err := time.Parse("2006-01-02", page.EffectiveDate); err != nil {
			return fmt.Errorf("%s: effective_date must be YYYY-MM-DD", where)
		}
	}
	return nil
}

func validateBlock(block Block, page *Page, c *Content) error {
	switch block.Type {
	case "heading":
		if block.Level < 2 || block.Level > 4 {
			return fmt.Errorf("heading level must be 2-4 (the page supplies the single H1)")
		}
		if strings.TrimSpace(block.Text) == "" {
			return fmt.Errorf("heading text is required")
		}
	case "paragraph", "note":
		if strings.TrimSpace(block.Text) == "" {
			return fmt.Errorf("%s text is required", block.Type)
		}
	case "list":
		if len(block.Items) == 0 {
			return fmt.Errorf("list items are required")
		}
		for _, item := range block.Items {
			if strings.TrimSpace(item) == "" {
				return fmt.Errorf("list items must not be empty")
			}
		}
	case "table":
		if len(block.Headers) == 0 {
			return fmt.Errorf("table headers are required")
		}
		for _, row := range block.Rows {
			if len(row) != len(block.Headers) {
				return fmt.Errorf("table row has %d cells, want %d", len(row), len(block.Headers))
			}
		}
	case "links":
		if len(block.Links) == 0 {
			return fmt.Errorf("links are required")
		}
		for _, link := range block.Links {
			if strings.TrimSpace(link.Label) == "" {
				return fmt.Errorf("link label is required")
			}
		}
	case "pack_table":
		if page.ID != "pricing" {
			return fmt.Errorf("pack_table is only allowed on the pricing page")
		}
	case "market_table":
		if page.ID != "markets" {
			return fmt.Errorf("market_table is only allowed on the markets page")
		}
	case "credits_cta":
		if page.ID != "pricing" {
			return fmt.Errorf("credits_cta is only allowed on the pricing page")
		}
	default:
		return fmt.Errorf("unknown block type %q", block.Type)
	}
	return nil
}

func validatePageLinks(page *Page, c *Content) error {
	for _, block := range page.Blocks {
		if block.Type != "links" {
			continue
		}
		for _, link := range block.Links {
			if strings.TrimSpace(link.Label) == "" {
				return fmt.Errorf("link label is required")
			}
			target := c.Pages[page.Locale][link.Page]
			if target == nil {
				return fmt.Errorf("link target %q does not exist", link.Page)
			}
			if page.Reviewed && !target.Reviewed {
				return fmt.Errorf("reviewed page links to unreviewed page %q", link.Page)
			}
		}
	}
	return nil
}

func blockTexts(block Block) []string {
	texts := []string{block.Text}
	texts = append(texts, block.Items...)
	texts = append(texts, block.Headers...)
	for _, row := range block.Rows {
		texts = append(texts, row...)
	}
	for _, link := range block.Links {
		texts = append(texts, link.Label)
	}
	return texts
}

func validateTokens(text string, page *Page, c *Content) error {
	if !strings.Contains(text, "{{") {
		return nil
	}
	for _, match := range legalTokenPattern.FindAllStringSubmatch(text, -1) {
		field, ok := legalTokenFields[match[1]]
		if !ok {
			return fmt.Errorf("unknown legal token %q", match[0])
		}
		if page.Reviewed && strings.TrimSpace(field(c.Identity)) == "" {
			return fmt.Errorf("unresolved legal token %q in a reviewed page", match[0])
		}
	}
	// Any remaining mustache is an unresolved placeholder.
	rest := legalTokenPattern.ReplaceAllString(text, "")
	if strings.Contains(rest, "{{") || strings.Contains(rest, "}}") {
		return fmt.Errorf("unresolved placeholder in content")
	}
	return nil
}

func validateCrawlerPolicy(p CrawlerPolicy) error {
	if strings.TrimSpace(p.Version) == "" {
		return fmt.Errorf("publicsite: crawler policy: version is required")
	}
	if len(p.Allow) == 0 {
		return fmt.Errorf("publicsite: crawler policy: at least one allowed agent is required")
	}
	if len(p.Disallow) == 0 {
		return fmt.Errorf("publicsite: crawler policy: disallow paths are required")
	}
	seen := make(map[string]string)
	for _, group := range []struct {
		name   string
		agents []string
	}{{"allow", p.Allow}, {"training_disallowed", p.TrainingDisallowed}} {
		for _, agent := range group.agents {
			if strings.TrimSpace(agent) == "" || strings.ContainsAny(agent, "\r\n") {
				return fmt.Errorf("publicsite: crawler policy: invalid agent in %s", group.name)
			}
			if other, ok := seen[agent]; ok {
				return fmt.Errorf("publicsite: crawler policy: agent %q is in both %s and %s", agent, other, group.name)
			}
			seen[agent] = group.name
		}
	}
	for _, rule := range p.Disallow {
		if !strings.HasPrefix(rule, "/") {
			return fmt.Errorf("publicsite: crawler policy: disallow path %q must start with /", rule)
		}
	}
	return nil
}

// LocaleByCode returns the registry entry for code.
func (c *Content) LocaleByCode(code string) (Locale, bool) {
	loc, ok := c.localeByCode[code]
	return loc, ok
}

// PageBySlug returns the page for locale and slug.
func (c *Content) PageBySlug(locale, slug string) *Page {
	for _, page := range c.Pages[locale] {
		if page.Slug == slug {
			return page
		}
	}
	return nil
}

// PageByID returns the page for locale and id.
func (c *Content) PageByID(locale, id string) *Page {
	return c.Pages[locale][id]
}

// ReviewedPages returns the reviewed pages with navigation, sorted by nav order.
func (c *Content) ReviewedPages(locale string) []*Page {
	pages := make([]*Page, 0)
	for _, page := range c.Pages[locale] {
		if page.Reviewed && page.Nav != nil {
			pages = append(pages, page)
		}
	}
	sort.Slice(pages, func(i, j int) bool {
		if pages[i].Nav.Order != pages[j].Nav.Order {
			return pages[i].Nav.Order < pages[j].Nav.Order
		}
		return pages[i].ID < pages[j].ID
	})
	return pages
}

// PagePath returns the canonical URL path for a page in a locale.
func PagePath(locale string, page *Page) string {
	if page == nil {
		return "/" + locale + "/"
	}
	if page.Slug == "" {
		return "/" + locale + "/"
	}
	return "/" + locale + "/" + page.Slug
}
