package domain

import (
	"strings"
	"testing"
	"time"
)

func validSnapshot() CatalogueSnapshot {
	from := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	until := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	all := MarketGates{true, true, true, true, true, true, true}
	return CatalogueSnapshot{
		Schema:  1,
		Version: "v1",
		Packs: []PackOffer{
			{OfferID: "calls-5", Credits: 5, PriceMinor: 399, Currency: "EUR", ValidityMonths: 1, TaxTreatment: TaxTreatmentPending, Version: "v1", EffectiveFrom: from, EffectiveUntil: &until, Enabled: true},
		},
		Markets: []Market{
			{ID: "at-vienna", CountryCode: "AT", City: "Vienna", CitySlug: "vienna", Timezone: "Europe/Vienna", PhoneCountryCode: "+43", Currency: "EUR", Gates: all, Enabled: true},
		},
	}
}

func TestCatalogueSnapshotValidate(t *testing.T) {
	if err := validSnapshot().Validate(); err != nil {
		t.Fatalf("valid snapshot rejected: %v", err)
	}
}

func TestCatalogueSnapshotValidateRejects(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*CatalogueSnapshot)
	}{
		{"schema", func(s *CatalogueSnapshot) { s.Schema = 2 }},
		{"version", func(s *CatalogueSnapshot) { s.Version = "" }},
		{"credits", func(s *CatalogueSnapshot) { s.Packs[0].Credits = 0 }},
		{"price", func(s *CatalogueSnapshot) { s.Packs[0].PriceMinor = 0 }},
		{"validity", func(s *CatalogueSnapshot) { s.Packs[0].ValidityMonths = 0 }},
		{"currency", func(s *CatalogueSnapshot) { s.Packs[0].Currency = "eur" }},
		{"tax", func(s *CatalogueSnapshot) { s.Packs[0].TaxTreatment = "other" }},
		{"until before from", func(s *CatalogueSnapshot) { s.Packs[0].EffectiveUntil = &s.Packs[0].EffectiveFrom }},
		{"unknown market", func(s *CatalogueSnapshot) { s.Packs[0].MarketID = strptr("missing") }},
		{"currency mismatch", func(s *CatalogueSnapshot) { s.Packs[0].MarketID = strptr("at-vienna"); s.Packs[0].Currency = "USD" }},
		{"duplicate market", func(s *CatalogueSnapshot) { s.Markets = append(s.Markets, s.Markets[0]) }},
		{"gates", func(s *CatalogueSnapshot) { s.Markets[0].Gates.CallerIDReady = false }},
		{"country", func(s *CatalogueSnapshot) { s.Markets[0].CountryCode = "AUT" }},
		{"phone", func(s *CatalogueSnapshot) { s.Markets[0].PhoneCountryCode = "43" }},
		{"duplicate version", func(s *CatalogueSnapshot) {
			p := s.Packs[0]
			p.EffectiveUntil = nil
			p.EffectiveFrom = s.Packs[0].EffectiveUntil.AddDate(0, 0, 1)
			s.Packs = append(s.Packs, p)
		}},
		{"overlap", func(s *CatalogueSnapshot) {
			p := s.Packs[0]
			p.Version = "v2"
			p.EffectiveFrom = s.Packs[0].EffectiveFrom.AddDate(0, 0, 1)
			p.EffectiveUntil = nil
			s.Packs = append(s.Packs, p)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := validSnapshot()
			tc.mutate(&s)
			if err := s.Validate(); err == nil {
				t.Fatal("invalid snapshot accepted")
			}
		})
	}
}

func TestPackOfferEffectiveAtBoundaries(t *testing.T) {
	from := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	until := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	p := PackOffer{EffectiveFrom: from, EffectiveUntil: &until}
	if p.EffectiveAt(from.Add(-time.Nanosecond)) {
		t.Error("before start should not be effective")
	}
	if !p.EffectiveAt(from) {
		t.Error("start should be inclusive")
	}
	if p.EffectiveAt(until) {
		t.Error("until should be exclusive")
	}
}

func TestCatalogueSnapshotValidateErrorIsReadable(t *testing.T) {
	s := validSnapshot()
	s.Packs[0].Currency = "eur"
	if err := s.Validate(); err == nil || !strings.Contains(err.Error(), "currency") {
		t.Fatalf("err = %v", err)
	}
}

func strptr(v string) *string { return &v }
