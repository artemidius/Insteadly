// Package paymenttest is the development-only payment-test catalogue source. It derives
// every pack fact from the embedded shipping seed and applies only the payment-test
// overlay: final inclusive tax treatment, the at-vienna test market with all gates true
// and only certified call languages. It is selected only by startup configuration
// (catalogue.mode=payment_test) and refused in production.
package paymenttest

import (
	"context"
	"fmt"
	"strings"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// The shipping seed's active offers and market are the expected payment-test entries.
// A seed that loses one fails startup instead of silently enabling nothing.
var (
	requiredOfferIDs = []string{"calls-5", "calls-10", "calls-20"}
	requiredMarketID = "at-vienna"
)

// CertifiedCallLanguages returns the call language set with a certified profile for the
// payment-test composition. The retired Stage 6E demo composition also required this set.
func CertifiedCallLanguages() []string {
	return []string{"de"}
}

// Source implements ports.CatalogueSource over the payment-test snapshot.
type Source struct {
	snapshot domain.CatalogueSnapshot
}

var _ ports.CatalogueSource = (*Source)(nil)

// New returns the payment-test snapshot derived from the embedded shipping seed.
func New() (*Source, error) {
	embedded, err := catalogueembedded.New()
	if err != nil {
		return nil, err
	}
	snapshot, err := embedded.Snapshot(context.Background())
	if err != nil {
		return nil, err
	}
	out, err := Overlay(snapshot, CertifiedCallLanguages(), "-payment-test")
	if err != nil {
		return nil, err
	}
	return &Source{snapshot: out}, nil
}

// Overlay applies the shared payment-test transform to a shipping-seed snapshot. The
// test-only fixture calls it with its broader language list and its own version marker so
// the two compositions cannot drift. The caller's snapshot is never mutated.
func Overlay(snapshot domain.CatalogueSnapshot, callLanguages []string, versionSuffix string) (domain.CatalogueSnapshot, error) {
	if len(callLanguages) == 0 {
		return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue payment test: call languages are required")
	}
	if strings.TrimSpace(versionSuffix) == "" {
		return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue payment test: version suffix is required")
	}
	out := clone(snapshot)
	marketIndex := -1
	for i := range out.Markets {
		if out.Markets[i].ID == requiredMarketID {
			marketIndex = i
			break
		}
	}
	if marketIndex < 0 {
		return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue payment test: expected market %q is absent", requiredMarketID)
	}
	for _, offerID := range requiredOfferIDs {
		found := false
		for i := range out.Packs {
			if out.Packs[i].OfferID == offerID {
				if !out.Packs[i].Enabled {
					return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue payment test: expected offer %q is disabled", offerID)
				}
				found = true
				break
			}
		}
		if !found {
			return domain.CatalogueSnapshot{}, fmt.Errorf("catalogue payment test: expected offer %q is absent", offerID)
		}
	}
	// Test-only final tax treatment: the shipping seed stays pending_review and its
	// market disabled, so production checkout remains unavailable.
	for i := range out.Packs {
		out.Packs[i].TaxTreatment = domain.TaxTreatmentInclusive
	}
	out.Markets[marketIndex].Enabled = true
	out.Markets[marketIndex].CallLanguages = append([]string(nil), callLanguages...)
	out.Markets[marketIndex].Gates = domain.MarketGates{
		DirectoryVerified:     true,
		CallLanguagesVerified: true,
		LegalConsentApproved:  true,
		CallerIDReady:         true,
		DataResidencyApproved: true,
		PaymentTaxReady:       true,
		ContentLocaleReviewed: true,
	}
	out.Version = snapshot.Version + versionSuffix
	return out, nil
}

// Snapshot returns a copy of the payment-test catalogue.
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
