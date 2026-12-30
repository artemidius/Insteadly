package catalogue

import (
	"context"
	"fmt"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// arrangeMarketID is the single temporary market the arrange-calls scope opens.
const arrangeMarketID = "at-vienna"

// arrangeCallLanguage is the certified call language of the temporary launch.
var arrangeCallLanguage = "de"

// WithArrangeMarket decorates a catalogue source with the minimum market facts the
// arrange-calls flow needs. It enables at-vienna and marks only the directory and
// call-language gates, leaving every other gate false so the public projection still
// reports available:false while dialing stays refused. Packs, prices, tax treatment and
// version are untouched, and the wrapped source is never mutated.
func WithArrangeMarket(source ports.CatalogueSource) ports.CatalogueSource {
	return arrangeMarketSource{source: source}
}

type arrangeMarketSource struct {
	source ports.CatalogueSource
}

// arrangeOverlay marks the source whose snapshot is validated before the partial-gate
// overlay is applied, so the service does not re-reject the intentional partial gates.
func (arrangeMarketSource) arrangeOverlay() {}

// Snapshot returns a cloned snapshot with only the arrange market overlay applied.
func (s arrangeMarketSource) Snapshot(ctx context.Context) (domain.CatalogueSnapshot, error) {
	snapshot, err := s.source.Snapshot(ctx)
	if err != nil {
		return domain.CatalogueSnapshot{}, err
	}
	// The overlay intentionally leaves the market with only two gates, so the result
	// would fail the enabled-market gate invariant. Validate the wrapped source here
	// instead; the wrapper is the only source allowed past the service's own check.
	if err := snapshot.Validate(); err != nil {
		return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue arrange: invalid source snapshot: %w", err)
	}
	out := cloneSnapshot(snapshot)
	found := false
	for i := range out.Markets {
		if out.Markets[i].ID != arrangeMarketID {
			continue
		}
		found = true
		out.Markets[i].Enabled = true
		out.Markets[i].Gates.DirectoryVerified = true
		out.Markets[i].Gates.CallLanguagesVerified = true
		out.Markets[i].CallLanguages = []string{arrangeCallLanguage}
	}
	if !found {
		return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue arrange: market %q is absent", arrangeMarketID)
	}
	return out, nil
}

// cloneSnapshot copies the snapshot and its nested slices/maps so an overlay never
// mutates the source's snapshot or the embedded seed.
func cloneSnapshot(snapshot domain.CatalogueSnapshot) domain.CatalogueSnapshot {
	out := snapshot
	out.Packs = make([]domain.PackOffer, len(snapshot.Packs))
	for i, offer := range snapshot.Packs {
		cloned := offer
		if offer.MarketID != nil {
			value := *offer.MarketID
			cloned.MarketID = &value
		}
		if offer.StripePriceID != nil {
			value := *offer.StripePriceID
			cloned.StripePriceID = &value
		}
		if offer.EffectiveUntil != nil {
			value := *offer.EffectiveUntil
			cloned.EffectiveUntil = &value
		}
		out.Packs[i] = cloned
	}
	out.Markets = make([]domain.Market, len(snapshot.Markets))
	for i, market := range snapshot.Markets {
		cloned := market
		if market.CallLanguages != nil {
			cloned.CallLanguages = append([]string(nil), market.CallLanguages...)
		}
		if market.LegalDocumentVersions != nil {
			cloned.LegalDocumentVersions = make(map[string]string, len(market.LegalDocumentVersions))
			for key, value := range market.LegalDocumentVersions {
				cloned.LegalDocumentVersions[key] = value
			}
		}
		if market.DirectorySource != nil {
			value := *market.DirectorySource
			cloned.DirectorySource = &value
		}
		if market.DataRegion != nil {
			value := *market.DataRegion
			cloned.DataRegion = &value
		}
		out.Markets[i] = cloned
	}
	return out
}
