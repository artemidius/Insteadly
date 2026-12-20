package catalogue

import (
	"context"
	"errors"
	"testing"

	"github.com/artemidius/insteadly/internal/core/domain"
)

func temporarySnapshot() domain.CatalogueSnapshot {
	from := at("2026-12-18T00:00:00Z")
	price := func(id string) *string { return &id }
	return domain.CatalogueSnapshot{
		Schema:  1,
		Version: "temporary-test.1",
		Packs: []domain.PackOffer{
			{OfferID: "calls-5", Credits: 5, PriceMinor: 399, Currency: "EUR", ValidityMonths: 1, TaxTreatment: domain.TaxTreatmentExclusive, Version: "temporary-test.1", EffectiveFrom: from, StripePriceID: price("price_live_5"), Enabled: true},
			{OfferID: "calls-10", Credits: 10, PriceMinor: 699, Currency: "EUR", ValidityMonths: 3, TaxTreatment: domain.TaxTreatmentExclusive, Version: "temporary-test.1", EffectiveFrom: from, StripePriceID: price("price_live_10"), Enabled: true},
			{OfferID: "calls-20", Credits: 20, PriceMinor: 1299, Currency: "EUR", ValidityMonths: 6, TaxTreatment: domain.TaxTreatmentExclusive, Version: "temporary-test.1", EffectiveFrom: from, StripePriceID: price("price_live_20"), Enabled: true},
		},
		Markets: []domain.Market{
			{ID: TemporaryCheckoutMarketID, CountryCode: "AT", City: "Vienna", CitySlug: "vienna", Timezone: "Europe/Vienna", PhoneCountryCode: "+43", Currency: "EUR", Enabled: false},
			{ID: "de-berlin", CountryCode: "DE", City: "Berlin", CitySlug: "berlin", Timezone: "Europe/Berlin", PhoneCountryCode: "+49", Currency: "EUR", Enabled: false},
		},
	}
}

func TestTemporaryCheckoutResolverPinsMarketAndOffers(t *testing.T) {
	snapshot := temporarySnapshot()
	market := snapshot.Markets[0]
	for _, pack := range snapshot.Packs {
		if !TemporaryCheckoutPurchasable(pack, market) {
			t.Errorf("pack %s must be purchasable through the scoped resolver", pack.OfferID)
		}
		if PackPurchasable(pack, market) {
			t.Errorf("pack %s must not be purchasable through the normal market-gate rule", pack.OfferID)
		}
	}
	svc := &Service{Source: staticSource{snapshot: snapshot}}
	if _, _, err := svc.ActivePacks(context.Background(), TemporaryCheckoutMarketID, at("2026-12-20T00:00:00Z")); !errors.Is(err, ErrMarketUnavailable) {
		t.Fatalf("normal resolver accepted disabled at-vienna: %v", err)
	}
	_, packs, err := svc.ActiveTemporaryCheckoutPacks(context.Background(), TemporaryCheckoutMarketID, at("2026-12-20T00:00:00Z"))
	if err != nil {
		t.Fatal(err)
	}
	if len(packs) != 3 {
		t.Fatalf("temporary packs = %d, want 3", len(packs))
	}
	if _, _, err := svc.ActiveTemporaryCheckoutPacks(context.Background(), "de-berlin", at("2026-12-20T00:00:00Z")); !errors.Is(err, ErrMarketUnavailable) {
		t.Fatalf("temporary resolver accepted another market: %v", err)
	}
	if _, _, err := svc.ActiveTemporaryCheckoutPacks(context.Background(), "", at("2026-12-20T00:00:00Z")); !errors.Is(err, ErrMarketUnavailable) {
		t.Fatalf("temporary resolver accepted empty market: %v", err)
	}
}

func TestTemporaryCheckoutResolverRejectsEveryChangedField(t *testing.T) {
	snapshot := temporarySnapshot()
	market := snapshot.Markets[0]
	base := snapshot.Packs[0]
	cases := map[string]func(*domain.PackOffer){
		"unknown offer":      func(p *domain.PackOffer) { p.OfferID = "calls-50" },
		"disabled offer":     func(p *domain.PackOffer) { p.Enabled = false },
		"pending tax":        func(p *domain.PackOffer) { p.TaxTreatment = domain.TaxTreatmentPending },
		"inclusive tax":      func(p *domain.PackOffer) { p.TaxTreatment = domain.TaxTreatmentInclusive },
		"credits":            func(p *domain.PackOffer) { p.Credits = 6 },
		"price":              func(p *domain.PackOffer) { p.PriceMinor = 400 },
		"currency":           func(p *domain.PackOffer) { p.Currency = "USD" },
		"validity":           func(p *domain.PackOffer) { p.ValidityMonths = 2 },
		"empty version":      func(p *domain.PackOffer) { p.Version = "" },
		"missing price id":   func(p *domain.PackOffer) { p.StripePriceID = nil },
		"empty price id":     func(p *domain.PackOffer) { empty := ""; p.StripePriceID = &empty },
		"non-price price id": func(p *domain.PackOffer) { wrong := "tok_live_5"; p.StripePriceID = &wrong },
		"padded price id":    func(p *domain.PackOffer) { wrong := " price_live_5"; p.StripePriceID = &wrong },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			pack := base
			mutate(&pack)
			if TemporaryCheckoutPurchasable(pack, market) {
				t.Fatal("changed pack accepted by the temporary resolver")
			}
		})
	}
	otherMarket := market
	otherMarket.ID = "at-graz"
	if TemporaryCheckoutPurchasable(base, otherMarket) {
		t.Fatal("another market accepted by the temporary resolver")
	}
	otherCurrency := market
	otherCurrency.Currency = "USD"
	if TemporaryCheckoutPurchasable(base, otherCurrency) {
		t.Fatal("non-EUR market accepted by the temporary resolver")
	}
}

func TestTemporaryCheckoutResolverOmitsUnpinnedOffers(t *testing.T) {
	snapshot := temporarySnapshot()
	price := "price_live_50"
	snapshot.Packs = append(snapshot.Packs, domain.PackOffer{
		OfferID: "calls-50", Credits: 50, PriceMinor: 2999, Currency: "EUR", ValidityMonths: 12,
		TaxTreatment: domain.TaxTreatmentExclusive, Version: "temporary-test.1",
		EffectiveFrom: at("2026-12-18T00:00:00Z"), StripePriceID: &price, Enabled: true,
	})
	svc := &Service{Source: staticSource{snapshot: snapshot}}
	_, packs, err := svc.ActiveTemporaryCheckoutPacks(context.Background(), TemporaryCheckoutMarketID, at("2026-12-20T00:00:00Z"))
	if err != nil {
		t.Fatal(err)
	}
	for _, pack := range packs {
		if pack.OfferID == "calls-50" {
			t.Fatal("unpinned offer leaked through the temporary resolver")
		}
	}
	if len(packs) != 3 {
		t.Fatalf("temporary packs = %d, want 3", len(packs))
	}
}
