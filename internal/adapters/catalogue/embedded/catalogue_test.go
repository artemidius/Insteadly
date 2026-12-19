package embedded

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestSeedFacts(t *testing.T) {
	src, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	snapshot, err := src.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Schema != 1 || snapshot.Version != "2026-12-18.1" {
		t.Fatalf("schema/version = %d/%q", snapshot.Schema, snapshot.Version)
	}
	want := []struct {
		id       string
		credits  int
		price    int64
		currency string
		validity int
	}{
		{"calls-5", 5, 399, "EUR", 1},
		{"calls-10", 10, 699, "EUR", 3},
		{"calls-20", 20, 1299, "EUR", 6},
	}
	if len(snapshot.Packs) != len(want) {
		t.Fatalf("packs = %d, want %d", len(snapshot.Packs), len(want))
	}
	from := time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)
	for i, w := range want {
		p := snapshot.Packs[i]
		if p.OfferID != w.id || p.Credits != w.credits || p.PriceMinor != w.price ||
			p.Currency != w.currency || p.ValidityMonths != w.validity {
			t.Errorf("pack[%d] = %+v, want %+v", i, p, w)
		}
		if p.MarketID != nil || p.EffectiveUntil != nil {
			t.Errorf("pack[%d] should be market-agnostic and open-ended: %+v", i, p)
		}
		if p.StripePriceID == nil || !strings.HasPrefix(*p.StripePriceID, "price_") {
			t.Errorf("pack[%d] should carry a server-side test Price ID: %+v", i, p)
		}
		if p.TaxTreatment != "pending_review" {
			t.Errorf("pack[%d] tax = %q", i, p.TaxTreatment)
		}
		if p.Version != "2026-12-18.1" {
			t.Errorf("pack[%d] version = %q", i, p.Version)
		}
		if !p.EffectiveFrom.Equal(from) {
			t.Errorf("pack[%d] effective_from = %s, want %s", i, p.EffectiveFrom, from)
		}
		if !p.Enabled {
			t.Errorf("pack[%d] should be enabled", i)
		}
	}
}

func TestSeedMarketIsDisabledCandidate(t *testing.T) {
	src, err := New()
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	snapshot, _ := src.Snapshot(context.Background())
	if len(snapshot.Markets) != 1 {
		t.Fatalf("markets = %d, want 1", len(snapshot.Markets))
	}
	m := snapshot.Markets[0]
	if m.ID != "at-vienna" || m.CountryCode != "AT" || m.City != "Vienna" ||
		m.CitySlug != "vienna" || m.Timezone != "Europe/Vienna" ||
		m.PhoneCountryCode != "+43" || m.Currency != "EUR" {
		t.Errorf("market = %+v", m)
	}
	if m.Enabled {
		t.Error("candidate market must not be enabled")
	}
	if len(m.CallLanguages) != 0 || len(m.LegalDocumentVersions) != 0 ||
		m.DirectorySource != nil || m.DataRegion != nil {
		t.Errorf("candidate market must have empty/unset internal fields: %+v", m)
	}
	if m.Gates.All() {
		t.Error("candidate market must not pass all gates")
	}
}

func TestDecodeRejectsUnknownFieldAndBadData(t *testing.T) {
	good := []byte(`{"schema":1,"version":"v1","packs":[],"markets":[]}`)
	if _, err := decode(good); err != nil {
		t.Fatalf("valid fixture rejected: %v", err)
	}
	if _, err := decode([]byte(`{"schema":1,"version":"v1","packs":[],"markets":[],"extra":1}`)); err == nil {
		t.Fatal("unknown field accepted")
	}
	if _, err := decode([]byte(`{"schema":1,"version":"v1","packs":[],"markets":[]} trailing`)); err == nil {
		t.Fatal("trailing data accepted")
	}
	if _, err := decode([]byte(`{"schema":2,"version":"v1","packs":[],"markets":[]}`)); err == nil || !strings.Contains(err.Error(), "schema") {
		t.Fatalf("bad schema err = %v", err)
	}
}
