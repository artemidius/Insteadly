package app

import (
	"context"
	"strings"
	"testing"

	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/domain"
)

func liveCatalogueConfig() config.Config {
	return config.Config{
		Environment: "production",
		HTTP:        config.HTTP{PublicURL: "https://example.test"},
		Payments:    config.Payments{Stripe: config.Stripe{SecretKey: "sk_live_synthetic"}},
		Catalogue:   config.Catalogue{Mode: "live"},
		CallPacks: config.CallPacks{
			Mode: "live", StripeCreditsLiveWebhookSecret: "whsec_live_synthetic",
			LivePriceCalls5: "price_live_5_synthetic", LivePriceCalls10: "price_live_10_synthetic",
			LivePriceCalls20: "price_live_20_synthetic", TaxTreatment: "inclusive",
			StripeTax: "disabled", InvoiceCreation: "disabled", TaxDisplay: "Approved synthetic tax display",
		},
	}
}

func TestStage7CLiveCatalogueCompositionUsesLiveBindingsWithoutEnablingMarkets(t *testing.T) {
	cfg := liveCatalogueConfig()
	mode, err := validateCatalogueComposition(cfg)
	if err != nil || mode != "live" {
		t.Fatalf("validateCatalogueComposition = %q, %v", mode, err)
	}
	source, err := buildCatalogue(mode, cfg)
	if err != nil {
		t.Fatalf("buildCatalogue: %v", err)
	}
	if err := validatePackPriceBindings(source, domain.PaymentModeLive); err != nil {
		t.Fatalf("validatePackPriceBindings: %v", err)
	}
	snapshot, err := source.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, pack := range snapshot.Packs {
		if pack.StripePriceID == nil || !strings.HasPrefix(*pack.StripePriceID, "price_live_") {
			t.Errorf("pack %s binding = %v", pack.OfferID, pack.StripePriceID)
		}
		if pack.TaxTreatment != domain.TaxTreatmentInclusive {
			t.Errorf("pack %s tax = %q", pack.OfferID, pack.TaxTreatment)
		}
	}
	for _, market := range snapshot.Markets {
		if market.Enabled || market.Gates.All() {
			t.Errorf("live catalogue enabled a market: %+v", market)
		}
	}

	// The existing test and shipping compositions stay unchanged.
	if _, err := buildCatalogue("shipping", config.Config{}); err != nil {
		t.Fatal(err)
	}
	if _, err := buildCatalogue("payment_test", config.Config{}); err != nil {
		t.Fatal(err)
	}
	// Live configuration is refused outside production or with the wrong catalogue.
	cfg.Environment = "development"
	if _, err := validateCatalogueComposition(cfg); err == nil {
		t.Error("live catalogue accepted in development")
	}
	cfg = liveCatalogueConfig()
	cfg.CallPacks.Mode = "disabled"
	if _, err := validateCatalogueComposition(cfg); err == nil {
		t.Error("live catalogue accepted without live pack mode")
	}
}
