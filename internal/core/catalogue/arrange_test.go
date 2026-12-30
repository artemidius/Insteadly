package catalogue

import (
	"context"
	"strings"
	"testing"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	"github.com/artemidius/insteadly/internal/core/domain"
)

func arrangeMarket(t *testing.T, snapshot domain.CatalogueSnapshot) domain.Market {
	t.Helper()
	for _, market := range snapshot.Markets {
		if market.ID == arrangeMarketID {
			return market
		}
	}
	t.Fatalf("market %q is absent", arrangeMarketID)
	return domain.Market{}
}

func TestWithArrangeMarketOverlaysOnlyListedFields(t *testing.T) {
	source, err := catalogueembedded.New()
	if err != nil {
		t.Fatal(err)
	}
	before, err := source.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	beforeMarket := arrangeMarket(t, before)
	if beforeMarket.Enabled || beforeMarket.Gates.All() || len(beforeMarket.CallLanguages) != 0 {
		t.Fatalf("seed market unexpectedly ready: %+v", beforeMarket)
	}

	overlaid, err := WithArrangeMarket(source).Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	market := arrangeMarket(t, overlaid)
	if !market.Enabled || !market.Gates.DirectoryVerified || !market.Gates.CallLanguagesVerified {
		t.Fatalf("arrange market not enabled for arrangement: %+v", market)
	}
	if len(market.CallLanguages) != 1 || market.CallLanguages[0] != "de" {
		t.Fatalf("arrange call languages = %v", market.CallLanguages)
	}
	if market.Gates.All() {
		t.Fatal("arrange market must not claim every gate")
	}
	if market.Gates.LegalConsentApproved || market.Gates.CallerIDReady || market.Gates.DataResidencyApproved ||
		market.Gates.PaymentTaxReady || market.Gates.ContentLocaleReviewed {
		t.Fatalf("arrange market flipped unrelated gates: %+v", market.Gates)
	}
	if overlaid.Version != before.Version || len(overlaid.Packs) != len(before.Packs) {
		t.Fatal("arrange overlay changed version or packs")
	}
	for i := range before.Packs {
		if overlaid.Packs[i].OfferID != before.Packs[i].OfferID ||
			overlaid.Packs[i].PriceMinor != before.Packs[i].PriceMinor ||
			overlaid.Packs[i].TaxTreatment != before.Packs[i].TaxTreatment {
			t.Fatalf("arrange overlay changed pack %d: %+v", i, overlaid.Packs[i])
		}
	}

	after, err := source.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	afterMarket := arrangeMarket(t, after)
	if afterMarket.Enabled || afterMarket.Gates.DirectoryVerified || afterMarket.Gates.CallLanguagesVerified ||
		len(afterMarket.CallLanguages) != 0 {
		t.Fatalf("arrange overlay mutated the wrapped source: %+v", afterMarket)
	}
}

func TestWithArrangeMarketRequiresAtVienna(t *testing.T) {
	source := staticSource{snapshot: baseSnapshot()}
	_, err := WithArrangeMarket(source).Snapshot(context.Background())
	if err == nil || !strings.Contains(err.Error(), "at-vienna") {
		t.Fatalf("missing at-vienna err = %v", err)
	}
}

func TestArrangeSnapshotServesThePublicProjection(t *testing.T) {
	source, err := catalogueembedded.New()
	if err != nil {
		t.Fatal(err)
	}
	service := &Service{Source: WithArrangeMarket(source)}
	_, markets, err := service.PublicMarkets(context.Background(), at("2026-12-20T00:00:00Z"))
	if err != nil {
		t.Fatalf("arrange public markets rejected: %v", err)
	}
	for _, market := range markets {
		if market.ID == arrangeMarketID && (market.Enabled && market.Gates.All()) {
			t.Fatal("arrange market claimed full availability")
		}
	}
}
