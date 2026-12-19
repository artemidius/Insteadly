// Package live is the production-only live catalogue source. It derives every pack and
// market fact from the embedded shipping seed and replaces only the three Stripe Price
// bindings and the live tax treatment with explicit owner inputs. It never enables a
// market, adds an offer or changes credits, prices, currency, validity or effective
// windows.
package live

import (
	"context"
	"fmt"
	"strings"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// The shipping seed's three offers are the only live pack bindings. A seed that changes
// the offer set fails startup instead of silently mixing the shipping test Price IDs.
var requiredOfferIDs = []string{"calls-5", "calls-10", "calls-20"}

// Config is the explicit owner live binding. Prices must supply exactly the three known
// offers; TaxTreatment must be a final value (never pending_review).
type Config struct {
	Prices       map[string]string
	TaxTreatment domain.TaxTreatment
}

// Source implements ports.CatalogueSource over the live snapshot.
type Source struct {
	snapshot domain.CatalogueSnapshot
}

var _ ports.CatalogueSource = (*Source)(nil)

// New returns the live snapshot derived from the embedded shipping seed.
func New(cfg Config) (*Source, error) {
	embedded, err := catalogueembedded.New()
	if err != nil {
		return nil, err
	}
	snapshot, err := embedded.Snapshot(context.Background())
	if err != nil {
		return nil, err
	}
	out, err := Overlay(snapshot, cfg)
	if err != nil {
		return nil, err
	}
	return &Source{snapshot: out}, nil
}

// Overlay replaces only the three Price bindings and the live tax treatment. The caller's
// snapshot is never mutated and no market is enabled.
func Overlay(snapshot domain.CatalogueSnapshot, cfg Config) (domain.CatalogueSnapshot, error) {
	if err := snapshot.Validate(); err != nil {
		return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue live: invalid shipping seed: %w", err)
	}
	if cfg.TaxTreatment != domain.TaxTreatmentInclusive && cfg.TaxTreatment != domain.TaxTreatmentExclusive {
		return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue live: explicit inclusive or exclusive tax treatment is required")
	}
	present := make(map[string]domain.PackOffer, len(snapshot.Packs))
	for _, offer := range snapshot.Packs {
		present[offer.OfferID] = offer
	}
	if len(present) != len(requiredOfferIDs) {
		return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue live: expected exactly the three call-pack offers")
	}
	used := make(map[string]string, len(requiredOfferIDs))
	seedPrices := make(map[string]bool, len(snapshot.Packs))
	for _, offer := range snapshot.Packs {
		if offer.StripePriceID != nil && strings.TrimSpace(*offer.StripePriceID) != "" {
			seedPrices[*offer.StripePriceID] = true
		}
	}
	for _, offerID := range requiredOfferIDs {
		offer, ok := present[offerID]
		if !ok {
			return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue live: expected offer %q is absent", offerID)
		}
		if !offer.Enabled {
			return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue live: expected offer %q is disabled", offerID)
		}
		priceID := strings.TrimSpace(cfg.Prices[offerID])
		if priceID == "" {
			return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue live: live Price ID for %q is required", offerID)
		}
		if !strings.HasPrefix(priceID, "price_") || strings.ContainsAny(priceID, " \t\r\n") {
			return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue live: live Price ID for %q must start with price_", offerID)
		}
		if seedPrices[priceID] {
			return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue live: live Price ID for %q must not reuse an embedded test Price ID", offerID)
		}
		if other, dup := used[priceID]; dup {
			return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue live: live Price IDs for %q and %q must be distinct", other, offerID)
		}
		used[priceID] = offerID
	}
	for offerID := range cfg.Prices {
		if _, ok := present[offerID]; !ok {
			return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue live: unexpected live Price binding %q", offerID)
		}
	}
	out := clone(snapshot)
	for i := range out.Packs {
		offerID := out.Packs[i].OfferID
		priceID := strings.TrimSpace(cfg.Prices[offerID])
		out.Packs[i].StripePriceID = &priceID
		out.Packs[i].TaxTreatment = cfg.TaxTreatment
	}
	return out, nil
}

// Snapshot returns a copy of the live catalogue.
func (s *Source) Snapshot(_ context.Context) (domain.CatalogueSnapshot, error) {
	return clone(s.snapshot), nil
}

func clone(snapshot domain.CatalogueSnapshot) domain.CatalogueSnapshot {
	out := snapshot
	out.Packs = append([]domain.PackOffer(nil), snapshot.Packs...)
	out.Markets = make([]domain.Market, len(snapshot.Markets))
	for i, market := range snapshot.Markets {
		out.Markets[i] = market
		out.Markets[i].CallLanguages = append([]string(nil), market.CallLanguages...)
		if market.LegalDocumentVersions != nil {
			out.Markets[i].LegalDocumentVersions = make(map[string]string, len(market.LegalDocumentVersions))
			for k, v := range market.LegalDocumentVersions {
				out.Markets[i].LegalDocumentVersions[k] = v
			}
		}
	}
	return out
}
