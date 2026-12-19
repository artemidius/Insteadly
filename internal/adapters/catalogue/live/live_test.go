package live

import (
	"context"
	"strings"
	"testing"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	"github.com/artemidius/insteadly/internal/core/domain"
)

func livePrices() map[string]string {
	return map[string]string{
		"calls-5":  "price_live_5_never_used",
		"calls-10": "price_live_10_never_used",
		"calls-20": "price_live_20_never_used",
	}
}

func TestLiveOverlayPreservesOffersAndKeepsMarketsDisabled(t *testing.T) {
	embedded, err := catalogueembedded.New()
	if err != nil {
		t.Fatal(err)
	}
	before, err := embedded.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out, err := Overlay(before, Config{Prices: livePrices(), TaxTreatment: domain.TaxTreatmentInclusive})
	if err != nil {
		t.Fatalf("Overlay: %v", err)
	}
	if len(out.Packs) != len(before.Packs) {
		t.Fatalf("packs = %d, want %d", len(out.Packs), len(before.Packs))
	}
	for i := range out.Packs {
		if out.Packs[i].OfferID != before.Packs[i].OfferID ||
			out.Packs[i].Credits != before.Packs[i].Credits ||
			out.Packs[i].PriceMinor != before.Packs[i].PriceMinor ||
			out.Packs[i].Currency != before.Packs[i].Currency ||
			out.Packs[i].ValidityMonths != before.Packs[i].ValidityMonths ||
			!out.Packs[i].EffectiveFrom.Equal(before.Packs[i].EffectiveFrom) ||
			out.Packs[i].Enabled != before.Packs[i].Enabled ||
			out.Packs[i].Version != before.Packs[i].Version {
			t.Errorf("live overlay changed offer facts: before=%+v after=%+v", before.Packs[i], out.Packs[i])
		}
		if out.Packs[i].StripePriceID == nil || *out.Packs[i].StripePriceID != livePrices()[out.Packs[i].OfferID] {
			t.Errorf("offer %s price binding = %v", out.Packs[i].OfferID, out.Packs[i].StripePriceID)
		}
		if out.Packs[i].TaxTreatment != domain.TaxTreatmentInclusive {
			t.Errorf("offer %s tax = %q", out.Packs[i].OfferID, out.Packs[i].TaxTreatment)
		}
	}
	for i := range out.Markets {
		if out.Markets[i].Enabled || out.Markets[i].Gates.All() {
			t.Errorf("live catalogue enabled a market: %+v", out.Markets[i])
		}
		if out.Markets[i].ID != before.Markets[i].ID || len(out.Markets[i].CallLanguages) != len(before.Markets[i].CallLanguages) {
			t.Errorf("live catalogue changed market %+v", out.Markets[i])
		}
	}
	if before.Packs[0].TaxTreatment != domain.TaxTreatmentPending {
		t.Error("test mutated the caller snapshot")
	}
	// The shipping seed's pending review tax and market gates stay unchanged on disk.
	if out.Version != before.Version {
		t.Errorf("version changed: %q -> %q", before.Version, out.Version)
	}
}

func TestLiveOverlayRejectsIncompleteOrUnsafeBindings(t *testing.T) {
	embedded, err := catalogueembedded.New()
	if err != nil {
		t.Fatal(err)
	}
	before, err := embedded.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	price5 := "price_1UoBN4V05U9fZyxlPgkSbUXB"
	cases := map[string]Config{
		"no prices":           {TaxTreatment: domain.TaxTreatmentInclusive},
		"missing one price":   {Prices: map[string]string{"calls-5": "price_live_5", "calls-10": "price_live_10"}, TaxTreatment: domain.TaxTreatmentInclusive},
		"extra price":         {Prices: map[string]string{"calls-5": "price_live_5", "calls-10": "price_live_10", "calls-20": "price_live_20", "calls-50": "price_live_50"}, TaxTreatment: domain.TaxTreatmentInclusive},
		"pending tax":         {Prices: livePrices(), TaxTreatment: domain.TaxTreatmentPending},
		"empty tax":           {Prices: livePrices()},
		"duplicate price":     {Prices: map[string]string{"calls-5": "price_live_5", "calls-10": "price_live_5", "calls-20": "price_live_20"}, TaxTreatment: domain.TaxTreatmentInclusive},
		"embedded test price": {Prices: map[string]string{"calls-5": price5, "calls-10": "price_live_10", "calls-20": "price_live_20"}, TaxTreatment: domain.TaxTreatmentInclusive},
		"wrong prefix":        {Prices: map[string]string{"calls-5": "tok_live_5", "calls-10": "price_live_10", "calls-20": "price_live_20"}, TaxTreatment: domain.TaxTreatmentInclusive},
	}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := Overlay(before, cfg); err == nil {
				t.Fatal("invalid live binding accepted")
			}
		})
	}

	bad := before
	bad.Packs = before.Packs[:2]
	if _, err := Overlay(bad, Config{Prices: livePrices(), TaxTreatment: domain.TaxTreatmentInclusive}); err == nil {
		t.Fatal("missing expected offer accepted")
	}
	extra := before
	extra.Packs = append(append([]domain.PackOffer(nil), before.Packs...), before.Packs[0])
	if _, err := Overlay(extra, Config{Prices: livePrices(), TaxTreatment: domain.TaxTreatmentInclusive}); err == nil || !strings.Contains(err.Error(), "duplicate") && !strings.Contains(err.Error(), "exactly") {
		t.Fatalf("duplicate/extra offer err = %v", err)
	}
}

func TestLiveSourceSnapshotIsIndependent(t *testing.T) {
	source, err := New(Config{Prices: livePrices(), TaxTreatment: domain.TaxTreatmentExclusive})
	if err != nil {
		t.Fatal(err)
	}
	first, err := source.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	first.Markets[0].Enabled = true
	second, err := source.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if second.Markets[0].Enabled {
		t.Error("snapshot mutation leaked into the live source")
	}
}
