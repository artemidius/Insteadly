// Package fixture is a test-only catalogue source. It derives from the embedded seed and
// enables the at-vienna market with every gate true so tests and the test-only browser
// fixture can exercise directory/call-card flows. It exists only in test/fixture
// composition: production config cannot select it and internal/app never imports it.
package fixture

import (
	"context"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// Source implements ports.CatalogueSource over a fixture snapshot.
type Source struct {
	snapshot domain.CatalogueSnapshot
}

var _ ports.CatalogueSource = (*Source)(nil)

// New returns the fixture snapshot: the embedded catalogue with the at-vienna market
// enabled for tests, all gates true and test call languages.
func New() (*Source, error) {
	embedded, err := catalogueembedded.New()
	if err != nil {
		return nil, err
	}
	snapshot, err := embedded.Snapshot(context.Background())
	if err != nil {
		return nil, err
	}
	// Test-only final tax treatment: the shipping seed stays pending_review and its
	// market disabled, so production checkout remains unavailable.
	for i := range snapshot.Packs {
		snapshot.Packs[i].TaxTreatment = domain.TaxTreatmentInclusive
	}
	for i := range snapshot.Markets {
		if snapshot.Markets[i].ID == "at-vienna" {
			snapshot.Markets[i].Enabled = true
			snapshot.Markets[i].CallLanguages = []string{"de", "en"}
			snapshot.Markets[i].Gates = domain.MarketGates{
				DirectoryVerified:     true,
				CallLanguagesVerified: true,
				LegalConsentApproved:  true,
				CallerIDReady:         true,
				DataResidencyApproved: true,
				PaymentTaxReady:       true,
				ContentLocaleReviewed: true,
			}
		}
	}
	snapshot.Version = snapshot.Version + "-test-fixture"
	return &Source{snapshot: snapshot}, nil
}

// Snapshot returns a copy of the fixture catalogue.
func (s *Source) Snapshot(_ context.Context) (domain.CatalogueSnapshot, error) {
	out := s.snapshot
	out.Packs = append([]domain.PackOffer(nil), s.snapshot.Packs...)
	out.Markets = append([]domain.Market(nil), s.snapshot.Markets...)
	return out, nil
}
