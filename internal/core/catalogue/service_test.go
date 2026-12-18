package catalogue

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

type staticSource struct {
	snapshot domain.CatalogueSnapshot
	err      error
}

func (s staticSource) Snapshot(context.Context) (domain.CatalogueSnapshot, error) {
	return s.snapshot, s.err
}

func ptr[T any](v T) *T { return &v }

func at(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return t
}

func baseSnapshot() domain.CatalogueSnapshot {
	from := at("2026-12-18T00:00:00Z")
	until := at("2027-01-01T00:00:00Z")
	return domain.CatalogueSnapshot{
		Schema:  1,
		Version: "test.1",
		Packs: []domain.PackOffer{
			{OfferID: "calls-5", Credits: 5, PriceMinor: 399, Currency: "EUR", ValidityMonths: 1, TaxTreatment: domain.TaxTreatmentPending, Version: "test.1", EffectiveFrom: from, EffectiveUntil: &until, Enabled: true},
		},
		Markets: []domain.Market{
			{ID: "m1", CountryCode: "AT", City: "Testville", CitySlug: "testville", Timezone: "Europe/Vienna", PhoneCountryCode: "+43", Currency: "EUR", Gates: domain.MarketGates{DirectoryVerified: true, CallLanguagesVerified: true, LegalConsentApproved: true, CallerIDReady: true, DataResidencyApproved: true, PaymentTaxReady: true, ContentLocaleReviewed: true}, Enabled: true},
			{ID: "m2", CountryCode: "AT", City: "Other", CitySlug: "other", Timezone: "Europe/Vienna", PhoneCountryCode: "+43", Currency: "EUR", Enabled: false},
		},
	}
}

func TestActivePacksEffectiveWindowBoundaries(t *testing.T) {
	svc := &Service{Source: staticSource{snapshot: baseSnapshot()}}
	cases := []struct {
		name string
		at   time.Time
		want int
	}{
		{"before from", at("2026-12-17T23:59:59Z"), 0},
		{"at from", at("2026-12-18T00:00:00Z"), 1},
		{"before until", at("2026-12-31T23:59:59Z"), 1},
		{"at until", at("2027-01-01T00:00:00Z"), 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, packs, err := svc.ActivePacks(context.Background(), "", tc.at)
			if err != nil {
				t.Fatal(err)
			}
			if len(packs) != tc.want {
				t.Fatalf("packs = %d, want %d", len(packs), tc.want)
			}
		})
	}
}

func TestActivePacksEmptyIsExplicit(t *testing.T) {
	snap := baseSnapshot()
	snap.Packs = nil
	svc := &Service{Source: staticSource{snapshot: snap}}
	_, packs, err := svc.ActivePacks(context.Background(), "", at("2026-12-20T00:00:00Z"))
	if err != nil {
		t.Fatal(err)
	}
	if len(packs) != 0 {
		t.Fatalf("packs = %+v, want empty", packs)
	}
}

func TestActivePacksDisabledMarket(t *testing.T) {
	svc := &Service{Source: staticSource{snapshot: baseSnapshot()}}
	if _, _, err := svc.ActivePacks(context.Background(), "m2", at("2026-12-20T00:00:00Z")); !errors.Is(err, ErrMarketUnavailable) {
		t.Fatalf("disabled market err = %v, want ErrMarketUnavailable", err)
	}
	if _, _, err := svc.ActivePacks(context.Background(), "missing", at("2026-12-20T00:00:00Z")); !errors.Is(err, ErrMarketUnavailable) {
		t.Fatalf("unknown market err = %v, want ErrMarketUnavailable", err)
	}
}

func TestActivePacksMarketSpecificOverrideAndDisabledSuppression(t *testing.T) {
	snap := baseSnapshot()
	from := at("2026-12-18T00:00:00Z")
	// A market-specific offer overrides the market-agnostic one for m1.
	snap.Packs = append(snap.Packs, domain.PackOffer{
		OfferID: "calls-5", MarketID: ptr("m1"), Credits: 5, PriceMinor: 499, Currency: "EUR",
		ValidityMonths: 1, TaxTreatment: domain.TaxTreatmentPending, Version: "v2", EffectiveFrom: from, Enabled: true,
	})
	svc := &Service{Source: staticSource{snapshot: snap}}
	_, packs, err := svc.ActivePacks(context.Background(), "m1", at("2026-12-20T00:00:00Z"))
	if err != nil {
		t.Fatal(err)
	}
	if len(packs) != 1 || packs[0].PriceMinor != 499 || packs[0].MarketID == nil || *packs[0].MarketID != "m1" {
		t.Fatalf("market-specific override = %+v", packs)
	}
	// No market query stays market-agnostic.
	_, defaults, err := svc.ActivePacks(context.Background(), "", at("2026-12-20T00:00:00Z"))
	if err != nil {
		t.Fatal(err)
	}
	if len(defaults) != 1 || defaults[0].PriceMinor != 399 {
		t.Fatalf("default = %+v", defaults)
	}

	// An active but disabled market-specific offer suppresses the family (no fallback).
	snap.Packs[len(snap.Packs)-1].Enabled = false
	svc = &Service{Source: staticSource{snapshot: snap}}
	_, packs, err = svc.ActivePacks(context.Background(), "m1", at("2026-12-20T00:00:00Z"))
	if err != nil {
		t.Fatal(err)
	}
	if len(packs) != 0 {
		t.Fatalf("disabled winner should suppress family, got %+v", packs)
	}
}

func TestActivePacksDisabledOfferOmitted(t *testing.T) {
	snap := baseSnapshot()
	snap.Packs[0].Enabled = false
	svc := &Service{Source: staticSource{snapshot: snap}}
	_, packs, err := svc.ActivePacks(context.Background(), "", at("2026-12-20T00:00:00Z"))
	if err != nil {
		t.Fatal(err)
	}
	if len(packs) != 0 {
		t.Fatalf("disabled offer returned: %+v", packs)
	}
}

func TestActivePacksNilSource(t *testing.T) {
	svc := &Service{}
	if _, _, err := svc.ActivePacks(context.Background(), "", time.Now()); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
}

func TestPublicMarketsIncludesUnavailableCandidate(t *testing.T) {
	svc := &Service{Source: staticSource{snapshot: baseSnapshot()}}
	_, markets, err := svc.PublicMarkets(context.Background(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(markets) != 2 {
		t.Fatalf("markets = %d, want 2", len(markets))
	}
	if markets[0].ID != "m1" || markets[1].ID != "m2" {
		t.Fatalf("markets not sorted: %+v", markets)
	}
}

func TestInvalidSnapshotFails(t *testing.T) {
	snap := baseSnapshot()
	snap.Schema = 2
	svc := &Service{Source: staticSource{snapshot: snap}}
	if _, _, err := svc.ActivePacks(context.Background(), "", time.Now()); err == nil {
		t.Fatal("schema 2 snapshot accepted")
	}
}
