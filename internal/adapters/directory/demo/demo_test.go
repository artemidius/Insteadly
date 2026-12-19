package demo_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/artemidius/insteadly/internal/adapters/catalogue/paymenttest"
	"github.com/artemidius/insteadly/internal/adapters/directory/demo"
	"github.com/artemidius/insteadly/internal/core/catalogue"
	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func newService(t *testing.T, allowSynthetic bool) *directory.Service {
	t.Helper()
	cat, err := paymenttest.New()
	if err != nil {
		t.Fatal(err)
	}
	store, err := demo.New()
	if err != nil {
		t.Fatal(err)
	}
	return &directory.Service{Reader: store, Catalogue: cat, AllowSynthetic: allowSynthetic}
}

func TestDemoDatasetIsClearlyLabelledAndBounded(t *testing.T) {
	store, err := demo.New()
	if err != nil {
		t.Fatal(err)
	}
	batch := store.Batch()
	if len(batch.Practices) < 6 || len(batch.Practices) > 8 {
		t.Fatalf("practices = %d, want 6–8", len(batch.Practices))
	}
	perSpecialty := map[string]int{}
	for _, sp := range batch.Specialties {
		if sp.MarketID != "at-vienna" || !sp.Active {
			t.Errorf("specialty %+v must be active in at-vienna", sp)
		}
		if strings.TrimSpace(sp.Version) == "" || !strings.Contains(sp.Version, "demo") {
			t.Errorf("specialty version = %q, want a demo dataset version", sp.Version)
		}
	}
	for _, p := range batch.Practices {
		if p.MarketID != "at-vienna" || !p.IsSynthetic || p.VerificationStatus != domain.VerificationSyntheticFixture {
			t.Errorf("practice %s is not a labelled at-vienna synthetic record", p.ID)
		}
		if !strings.HasPrefix(p.Name, "Demo ") {
			t.Errorf("practice name %q must be obviously demo data", p.Name)
		}
		if !strings.HasPrefix(p.PhoneE164, "+9990000") {
			t.Errorf("practice %s phone %q is not in the reserved dummy block", p.ID, p.PhoneE164)
		}
		if !strings.Contains(p.Provenance.SourceName, "demo") ||
			!strings.Contains(p.Provenance.SourceURL, ".invalid") ||
			!strings.Contains(p.Provenance.SourceLicense, "not a real directory") {
			t.Errorf("practice %s provenance = %+v", p.ID, p.Provenance)
		}
		if p.Provenance.LastVerifiedAt.IsZero() {
			t.Errorf("practice %s has no fixed verification date", p.ID)
		}
		if !contains(p.Languages, "de") || !contains(p.Languages, "en") {
			t.Errorf("practice %s languages = %v, want de and en", p.ID, p.Languages)
		}
		if len(p.Doctors) != 0 {
			t.Errorf("raw practice %s carries doctors", p.ID)
		}
		for _, sp := range p.SpecialtyCodes {
			perSpecialty[sp]++
		}
	}
	for _, code := range []string{"general_medicine", "pediatrics", "dermatology"} {
		if perSpecialty[code] < 2 {
			t.Errorf("specialty %s has %d practices, want at least 2", code, perSpecialty[code])
		}
	}
	perPractice := map[domain.PracticeID]int{}
	for _, d := range batch.Doctors {
		if !d.IsSynthetic || d.VerificationStatus != domain.VerificationSyntheticFixture {
			t.Errorf("doctor %s is not labelled synthetic", d.ID)
		}
		if !strings.HasPrefix(d.DisplayName, "Demo Doctor ") {
			t.Errorf("doctor name %q must be obviously demo data", d.DisplayName)
		}
		if !contains(d.Languages, "de") {
			t.Errorf("doctor %s languages = %v, want de", d.ID, d.Languages)
		}
		if !strings.Contains(d.Provenance.SourceName, "demo") || !strings.Contains(d.Provenance.SourceURL, ".invalid") {
			t.Errorf("doctor %s provenance = %+v", d.ID, d.Provenance)
		}
		perPractice[d.PracticeID]++
	}
	for _, p := range batch.Practices {
		if perPractice[p.ID] != 2 {
			t.Errorf("practice %s has %d doctors, want 2", p.ID, perPractice[p.ID])
		}
	}
}

func TestDemoSearchUsesTheSharedVisibilityAndPaging(t *testing.T) {
	ctx := context.Background()
	svc := newService(t, true)
	page, err := svc.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna", Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Practices) != 2 || page.NextCursor == "" {
		t.Fatalf("first page = %d practices, next cursor %q", len(page.Practices), page.NextCursor)
	}
	for _, p := range page.Practices {
		if len(p.Doctors) != 2 || len(p.SpecialtyLabels) == 0 {
			t.Errorf("practice %s lacks doctors/labels: %+v", p.ID, p)
		}
		if !contains(p.SupportedCallLanguages, "de") {
			t.Errorf("practice %s supported call languages = %v, want de", p.ID, p.SupportedCallLanguages)
		}
	}
	second, err := svc.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna", Limit: 2, Cursor: page.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Practices) != 2 || second.Practices[0].ID == page.Practices[0].ID {
		t.Errorf("second page = %+v", second.Practices)
	}
	skin, err := svc.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna", SpecialtyCode: "dermatology"})
	if err != nil {
		t.Fatal(err)
	}
	if len(skin.Practices) != 2 || !strings.Contains(skin.Practices[0].Name, "Dermatology") {
		t.Errorf("dermatology search = %+v", skin.Practices)
	}
	doctor, err := svc.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna", Query: "Demo Doctor One"})
	if err != nil {
		t.Fatal(err)
	}
	if len(doctor.Practices) != 1 {
		t.Errorf("doctor search = %d practices, want 1", len(doctor.Practices))
	}
}

func TestDemoDataIsHiddenWithoutAllowSynthetic(t *testing.T) {
	ctx := context.Background()
	svc := newService(t, false)
	page, err := svc.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Practices) != 0 {
		t.Errorf("production-visibility service returned synthetic practices: %+v", page.Practices)
	}
	store, err := demo.New()
	if err != nil {
		t.Fatal(err)
	}
	sample := store.Batch().Practices[0].ID
	if _, err := svc.GetPractice(ctx, sample); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("GetPractice err = %v, want not found", err)
	}
}

func TestDemoAnySuitableResolutionFiltersAndExcludes(t *testing.T) {
	ctx := context.Background()
	svc := newService(t, true)
	candidates, err := svc.ResolveCallCandidates(ctx, domain.CallCardTarget{Mode: domain.TargetAnySuitable}, "at-vienna", "de", nil, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(candidates) != 6 {
		t.Errorf("any-suitable candidates = %d, want 6", len(candidates))
	}
	pediatrics := "pediatrics"
	specialty, err := svc.ResolveCallCandidates(ctx, domain.CallCardTarget{Mode: domain.TargetAnySuitable, SpecialtyCode: &pediatrics}, "at-vienna", "de", nil, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(specialty) != 2 {
		t.Errorf("pediatrics candidates = %d, want 2", len(specialty))
	}
	excluded, err := svc.ResolveCallCandidates(ctx, domain.CallCardTarget{Mode: domain.TargetAnySuitable}, "at-vienna", "de", []domain.PracticeID{candidates[0].ID}, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(excluded) != 5 || excluded[0].ID == candidates[0].ID {
		t.Errorf("excluded candidates = %d", len(excluded))
	}
	allIDs := make([]domain.PracticeID, 0, len(candidates))
	for _, p := range candidates {
		allIDs = append(allIDs, p.ID)
	}
	none, err := svc.ResolveCallCandidates(ctx, domain.CallCardTarget{Mode: domain.TargetAnySuitable}, "at-vienna", "de", allIDs, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(none) != 0 {
		t.Errorf("all-excluded candidates = %+v, want none", none)
	}
	if _, err := svc.ResolveCallCandidates(ctx, domain.CallCardTarget{Mode: domain.TargetAnySuitable}, "at-vienna", "en", nil, 20); !errors.Is(err, catalogue.ErrMarketUnavailable) {
		t.Errorf("uncertified call language err = %v, want market unavailable", err)
	}
	specific, err := svc.ResolveCallPractice(ctx, "at-vienna", candidates[0].ID, "de")
	if err != nil || specific.ID != candidates[0].ID || len(specific.Doctors) != 2 {
		t.Errorf("specific practice = %+v, err %v", specific, err)
	}
}

func contains(values []string, want string) bool {
	for _, v := range values {
		if v == want {
			return true
		}
	}
	return false
}
