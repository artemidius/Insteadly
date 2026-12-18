package domain

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// TaxTreatment describes how a pack price relates to tax. Stage 1 keeps all offers at
// pending_review; the public page must not print a tax claim until the owner sets a final
// value.
type TaxTreatment string

const (
	TaxTreatmentPending   TaxTreatment = "pending_review"
	TaxTreatmentInclusive TaxTreatment = "inclusive"
	TaxTreatmentExclusive TaxTreatment = "exclusive"
)

// PackOffer is one versioned, effective-dated pack offer. StripePriceID is internal and
// must never appear in a public projection.
type PackOffer struct {
	OfferID        string       `json:"offer_id"`
	MarketID       *string      `json:"market_id"`
	Credits        int          `json:"credits"`
	PriceMinor     int64        `json:"price_minor"`
	Currency       string       `json:"currency"`
	ValidityMonths int          `json:"validity_months"`
	TaxTreatment   TaxTreatment `json:"tax_treatment"`
	StripePriceID  *string      `json:"stripe_price_id"`
	Version        string       `json:"version"`
	EffectiveFrom  time.Time    `json:"effective_from"`
	EffectiveUntil *time.Time   `json:"effective_until"`
	Enabled        bool         `json:"enabled"`
}

// MarketGates are the owner-controlled readiness gates. All must be true before a market
// may be enabled. They are never part of a public projection.
type MarketGates struct {
	DirectoryVerified     bool `json:"directory_verified"`
	CallLanguagesVerified bool `json:"call_languages_verified"`
	LegalConsentApproved  bool `json:"legal_consent_approved"`
	CallerIDReady         bool `json:"caller_id_ready"`
	DataResidencyApproved bool `json:"data_residency_approved"`
	PaymentTaxReady       bool `json:"payment_tax_ready"`
	ContentLocaleReviewed bool `json:"content_locale_reviewed"`
}

// All reports whether every market gate is true.
func (g MarketGates) All() bool {
	return g.DirectoryVerified && g.CallLanguagesVerified && g.LegalConsentApproved &&
		g.CallerIDReady && g.DataResidencyApproved && g.PaymentTaxReady &&
		g.ContentLocaleReviewed
}

// Market is one market/city configuration. Internal fields (gates, legal document
// versions, directory source, data region) never appear in a public projection.
type Market struct {
	ID                    string            `json:"id"`
	CountryCode           string            `json:"country_code"`
	City                  string            `json:"city"`
	CitySlug              string            `json:"city_slug"`
	Timezone              string            `json:"timezone"`
	PhoneCountryCode      string            `json:"phone_country_code"`
	CallLanguages         []string          `json:"call_languages"`
	Currency              string            `json:"currency"`
	LegalDocumentVersions map[string]string `json:"legal_document_versions"`
	DirectorySource       *string           `json:"directory_source"`
	DataRegion            *string           `json:"data_region"`
	Gates                 MarketGates       `json:"gates"`
	Enabled               bool              `json:"enabled"`
}

// CatalogueSnapshot is the immutable read-only catalogue version.
type CatalogueSnapshot struct {
	Schema  int         `json:"schema"`
	Version string      `json:"version"`
	Packs   []PackOffer `json:"packs"`
	Markets []Market    `json:"markets"`
}

// SupportedCatalogueSchema is the only snapshot schema Stage 1 understands.
const SupportedCatalogueSchema = 1

var (
	currencyPattern   = regexp.MustCompile(`^[A-Z]{3}$`)
	countryPattern    = regexp.MustCompile(`^[A-Z]{2}$`)
	e164PrefixPattern = regexp.MustCompile(`^\+[1-9][0-9]{0,3}$`)
)

func validTaxTreatment(t TaxTreatment) bool {
	switch t {
	case TaxTreatmentPending, TaxTreatmentInclusive, TaxTreatmentExclusive:
		return true
	default:
		return false
	}
}

// Validate enforces the catalogue data contract. It is called by the embedded adapter at
// load time and by the resolver so a bad snapshot fails closed.
func (s CatalogueSnapshot) Validate() error {
	if s.Schema != SupportedCatalogueSchema {
		return fmt.Errorf("catalogue: unsupported schema %d (want %d)", s.Schema, SupportedCatalogueSchema)
	}
	if strings.TrimSpace(s.Version) == "" {
		return fmt.Errorf("catalogue: version is required")
	}

	markets := make(map[string]Market, len(s.Markets))
	for i, m := range s.Markets {
		where := fmt.Sprintf("catalogue: markets[%d]", i)
		if strings.TrimSpace(m.ID) == "" {
			return fmt.Errorf("%s: id is required", where)
		}
		if _, ok := markets[m.ID]; ok {
			return fmt.Errorf("%s: duplicate market id %q", where, m.ID)
		}
		if !countryPattern.MatchString(m.CountryCode) {
			return fmt.Errorf("%s: country_code must be ISO 3166-1 alpha-2", where)
		}
		if strings.TrimSpace(m.City) == "" || strings.TrimSpace(m.CitySlug) == "" {
			return fmt.Errorf("%s: city and city_slug are required", where)
		}
		if strings.TrimSpace(m.Timezone) == "" {
			return fmt.Errorf("%s: timezone is required", where)
		}
		if !e164PrefixPattern.MatchString(m.PhoneCountryCode) {
			return fmt.Errorf("%s: phone_country_code must be an E.164 prefix like +43", where)
		}
		if !currencyPattern.MatchString(m.Currency) {
			return fmt.Errorf("%s: currency must be ISO 4217", where)
		}
		if m.Enabled && !m.Gates.All() {
			return fmt.Errorf("%s: enabled market %q requires all gates true", where, m.ID)
		}
		markets[m.ID] = m
	}

	type window struct {
		offerID, marketID, version string
		from                       time.Time
		until                      *time.Time
	}
	seenVersions := make(map[string]struct{}, len(s.Packs))
	windows := make([]window, 0, len(s.Packs))
	for i, p := range s.Packs {
		where := fmt.Sprintf("catalogue: packs[%d]", i)
		if strings.TrimSpace(p.OfferID) == "" || strings.TrimSpace(p.Version) == "" {
			return fmt.Errorf("%s: offer_id and version are required", where)
		}
		if p.Credits <= 0 || p.PriceMinor <= 0 || p.ValidityMonths <= 0 {
			return fmt.Errorf("%s: credits, price and validity_months must be positive", where)
		}
		if !currencyPattern.MatchString(p.Currency) {
			return fmt.Errorf("%s: currency must be ISO 4217", where)
		}
		if !validTaxTreatment(p.TaxTreatment) {
			return fmt.Errorf("%s: unknown tax_treatment %q", where, p.TaxTreatment)
		}
		if p.EffectiveFrom.IsZero() {
			return fmt.Errorf("%s: effective_from is required", where)
		}
		if p.EffectiveUntil != nil && !p.EffectiveUntil.After(p.EffectiveFrom) {
			return fmt.Errorf("%s: effective_until must be after effective_from", where)
		}
		scope := ""
		if p.MarketID != nil {
			m, ok := markets[*p.MarketID]
			if !ok {
				return fmt.Errorf("%s: unknown market_id %q", where, *p.MarketID)
			}
			if m.Currency != p.Currency {
				return fmt.Errorf("%s: currency %q does not match market %q currency %q", where, p.Currency, m.ID, m.Currency)
			}
			scope = *p.MarketID
		}
		key := p.OfferID + "\x00" + scope + "\x00" + p.Version
		if _, ok := seenVersions[key]; ok {
			return fmt.Errorf("%s: duplicate (offer_id, market_id, version) %q/%q/%q", where, p.OfferID, scope, p.Version)
		}
		seenVersions[key] = struct{}{}
		for _, w := range windows {
			if w.offerID != p.OfferID || w.marketID != scope {
				continue
			}
			if rangesOverlap(w.from, w.until, p.EffectiveFrom, p.EffectiveUntil) {
				return fmt.Errorf("%s: overlapping effective window for offer %q in scope %q", where, p.OfferID, scope)
			}
		}
		windows = append(windows, window{
			offerID: p.OfferID, marketID: scope, version: p.Version,
			from: p.EffectiveFrom, until: p.EffectiveUntil,
		})
	}
	for i, m := range s.Markets {
		if m.Enabled && !m.Gates.All() {
			return fmt.Errorf("catalogue: markets[%d]: enabled requires all gates true", i)
		}
	}
	return nil
}

func rangesOverlap(aFrom time.Time, aUntil *time.Time, bFrom time.Time, bUntil *time.Time) bool {
	return (aUntil == nil || aUntil.After(bFrom)) && (bUntil == nil || bUntil.After(aFrom))
}

// EffectiveAt reports whether the offer window contains at (inclusive start, exclusive
// end).
func (p PackOffer) EffectiveAt(at time.Time) bool {
	at = at.UTC()
	if at.Before(p.EffectiveFrom.UTC()) {
		return false
	}
	return p.EffectiveUntil == nil || at.Before(p.EffectiveUntil.UTC())
}
