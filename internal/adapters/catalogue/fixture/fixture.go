// Package fixture is a test-only catalogue source. It derives from the embedded seed and
// enables the at-vienna market with every gate true so tests and the test-only browser
// fixture can exercise directory/call-card flows. It exists only in test/fixture
// composition: production config cannot select it and internal/app never imports it.
package fixture

import (
	"context"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	"github.com/artemidius/insteadly/internal/adapters/catalogue/paymenttest"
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
	// The test-only fixture keeps its broader language list and version marker but
	// shares the payment-test overlay so the two compositions cannot drift.
	snapshot, err = paymenttest.Overlay(snapshot, []string{"de", "en"}, "-test-fixture")
	if err != nil {
		return nil, err
	}
	return &Source{snapshot: snapshot}, nil
}

// Snapshot returns a copy of the fixture catalogue.
func (s *Source) Snapshot(_ context.Context) (domain.CatalogueSnapshot, error) {
	out := s.snapshot
	out.Packs = append([]domain.PackOffer(nil), s.snapshot.Packs...)
	out.Markets = append([]domain.Market(nil), s.snapshot.Markets...)
	return out, nil
}
