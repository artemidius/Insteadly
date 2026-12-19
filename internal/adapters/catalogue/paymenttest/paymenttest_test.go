package paymenttest_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	"github.com/artemidius/insteadly/internal/adapters/catalogue/paymenttest"
	"github.com/artemidius/insteadly/internal/core/domain"
)

func embeddedSnapshot(t *testing.T) domain.CatalogueSnapshot {
	t.Helper()
	source, err := catalogueembedded.New()
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := source.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}

func TestShippingSeedStaysFailClosed(t *testing.T) {
	snapshot := embeddedSnapshot(t)
	for _, pack := range snapshot.Packs {
		if pack.TaxTreatment != domain.TaxTreatmentPending {
			t.Errorf("shipping offer %s tax_treatment = %q, want pending_review", pack.OfferID, pack.TaxTreatment)
		}
	}
	for _, market := range snapshot.Markets {
		if market.ID == "at-vienna" {
			if market.Enabled || market.Gates.All() {
				t.Errorf("shipping at-vienna must stay disabled with gates false: %+v", market)
			}
		}
	}
}

func TestPaymentTestDerivesShippingFactsAndAppliesOnlyTheOverlay(t *testing.T) {
	shipping := embeddedSnapshot(t)
	source, err := paymenttest.New()
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := source.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Version != shipping.Version+"-payment-test" {
		t.Errorf("version = %q, want %q", snapshot.Version, shipping.Version+"-payment-test")
	}
	if len(snapshot.Packs) != len(shipping.Packs) {
		t.Fatalf("pack count = %d, want %d", len(snapshot.Packs), len(shipping.Packs))
	}
	for i := range shipping.Packs {
		want := shipping.Packs[i]
		got := snapshot.Packs[i]
		if got.TaxTreatment != domain.TaxTreatmentInclusive {
			t.Errorf("offer %s tax_treatment = %q, want inclusive", got.OfferID, got.TaxTreatment)
		}
		want.TaxTreatment = domain.TaxTreatmentInclusive
		if !reflect.DeepEqual(got, want) {
			t.Errorf("offer %s differs beyond tax treatment:\n got %+v\nwant %+v", got.OfferID, got, want)
		}
	}
	if len(snapshot.Markets) != 1 || snapshot.Markets[0].ID != "at-vienna" {
		t.Fatalf("markets = %+v", snapshot.Markets)
	}
	market := snapshot.Markets[0]
	if !market.Enabled || !market.Gates.All() {
		t.Errorf("payment-test market must be enabled with all gates: %+v", market)
	}
	if !reflect.DeepEqual(market.CallLanguages, []string{"de"}) {
		t.Errorf("call languages = %v, want only certified de", market.CallLanguages)
	}

	// The shipping source still reports the untouched seed.
	after := embeddedSnapshot(t)
	if !reflect.DeepEqual(after, shipping) {
		t.Error("payment-test overlay mutated the shipping seed")
	}
}

func TestPaymentTestRejectsMissingExpectedEntries(t *testing.T) {
	shipping := embeddedSnapshot(t)
	missingMarket := shipping
	missingMarket.Markets = nil
	if _, err := paymenttest.Overlay(missingMarket, []string{"de"}, "-payment-test"); err == nil || !strings.Contains(err.Error(), "market") {
		t.Errorf("missing market err = %v", err)
	}
	missingOffer := shipping
	missingOffer.Packs = shipping.Packs[1:]
	if _, err := paymenttest.Overlay(missingOffer, []string{"de"}, "-payment-test"); err == nil || !strings.Contains(err.Error(), "offer") {
		t.Errorf("missing offer err = %v", err)
	}
	disabledOffer := shipping
	disabledOffer.Packs = append([]domain.PackOffer(nil), shipping.Packs...)
	disabledOffer.Packs[0].Enabled = false
	if _, err := paymenttest.Overlay(disabledOffer, []string{"de"}, "-payment-test"); err == nil || !strings.Contains(err.Error(), "disabled") {
		t.Errorf("disabled offer err = %v", err)
	}
}

func TestFixtureSharesTheOverlayWithItsOwnMarkerAndLanguages(t *testing.T) {
	source, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := source.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	shipping := embeddedSnapshot(t)
	if snapshot.Version != shipping.Version+"-test-fixture" {
		t.Errorf("version = %q", snapshot.Version)
	}
	if !reflect.DeepEqual(snapshot.Markets[0].CallLanguages, []string{"de", "en"}) {
		t.Errorf("fixture languages = %v", snapshot.Markets[0].CallLanguages)
	}
	if snapshot.Packs[0].TaxTreatment != domain.TaxTreatmentInclusive {
		t.Errorf("fixture tax treatment = %q", snapshot.Packs[0].TaxTreatment)
	}
}
