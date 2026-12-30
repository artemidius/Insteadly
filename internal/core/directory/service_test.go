package directory_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	directoryfixture "github.com/artemidius/insteadly/internal/adapters/directory/fixture"
	"github.com/artemidius/insteadly/internal/core/catalogue"
	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func fixtureService(t *testing.T, allowSynthetic bool) *directory.Service {
	t.Helper()
	cat, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	store, err := directoryfixture.New()
	if err != nil {
		t.Fatal(err)
	}
	return &directory.Service{Reader: store, Catalogue: cat, AllowSynthetic: allowSynthetic}
}

func TestSearchIsDeterministicFilteredAndPaginated(t *testing.T) {
	svc := fixtureService(t, true)
	ctx := context.Background()
	page, err := svc.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(page.Practices) != 2 {
		t.Fatalf("practices = %d, want 2", len(page.Practices))
	}
	if page.Practices[0].Name != "Synthetic Practice One" || page.Practices[1].Name != "Synthetic Practice Two" {
		t.Errorf("order = %q, %q", page.Practices[0].Name, page.Practices[1].Name)
	}
	for _, p := range page.Practices {
		if !p.IsSynthetic || p.VerificationStatus != domain.VerificationSyntheticFixture {
			t.Errorf("practice not synthetic: %+v", p)
		}
		if len(p.SpecialtyLabels) == 0 || len(p.SupportedCallLanguages) == 0 {
			t.Errorf("practice projection not enriched: %+v", p)
		}
	}
	if len(page.Specialties) != 3 {
		t.Errorf("specialties = %d, want 3", len(page.Specialties))
	}

	first, err := svc.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Practices) != 1 || first.NextCursor == "" {
		t.Fatalf("page 1 = %+v", first)
	}
	second, err := svc.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna", Limit: 1, Cursor: first.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Practices) != 1 || second.Practices[0].ID == first.Practices[0].ID || second.NextCursor != "" {
		t.Fatalf("page 2 = %+v", second)
	}

	query, err := svc.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna", Query: "Doctor Two"})
	if err != nil {
		t.Fatal(err)
	}
	if len(query.Practices) != 1 || query.Practices[0].Name != "Synthetic Practice Two" {
		t.Errorf("doctor query = %+v", query.Practices)
	}
	specialty, err := svc.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna", SpecialtyCode: "dermatology"})
	if err != nil {
		t.Fatal(err)
	}
	if len(specialty.Practices) != 1 || specialty.Practices[0].Name != "Synthetic Practice Two" {
		t.Errorf("specialty query = %+v", specialty.Practices)
	}
	if _, err := svc.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna", Limit: 51}); !errors.Is(err, directory.ErrInvalidQuery) {
		t.Errorf("limit 51 err = %v", err)
	}
	if _, err := svc.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna", Cursor: "not-a-cursor"}); !errors.Is(err, directory.ErrInvalidQuery) {
		t.Errorf("bad cursor err = %v", err)
	}
}

func TestProductionVisibilityHidesSyntheticRecords(t *testing.T) {
	svc := fixtureService(t, false)
	ctx := context.Background()
	page, err := svc.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Practices) != 0 {
		t.Fatalf("production composition exposed synthetic records: %+v", page.Practices)
	}
	if _, err := svc.GetPractice(ctx, domain.PracticeID("11111111111111111111111111111111")); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("synthetic practice err = %v, want not found", err)
	}
}

func TestSearchFailsClosedWithoutGatedMarketOrReader(t *testing.T) {
	ctx := context.Background()
	embedded, err := catalogueembedded.New()
	if err != nil {
		t.Fatal(err)
	}
	store, err := directoryfixture.New()
	if err != nil {
		t.Fatal(err)
	}
	svc := &directory.Service{Reader: store, Catalogue: embedded, AllowSynthetic: true}
	if _, err := svc.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna"}); !errors.Is(err, catalogue.ErrMarketUnavailable) {
		t.Errorf("disabled market err = %v", err)
	}
	cat, _ := cataloguefixture.New()
	noReader := &directory.Service{Catalogue: cat}
	if _, err := noReader.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna"}); !errors.Is(err, ports.ErrDirectoryUnavailable) {
		t.Errorf("no reader err = %v", err)
	}
}

func TestSearchWorksWithArrangeOverlayMarket(t *testing.T) {
	ctx := context.Background()
	embedded, err := catalogueembedded.New()
	if err != nil {
		t.Fatal(err)
	}
	overlaid := catalogue.WithArrangeMarket(embedded)
	store, err := directoryfixture.New()
	if err != nil {
		t.Fatal(err)
	}
	svc := &directory.Service{Reader: store, Catalogue: overlaid, AllowSynthetic: true}
	page, err := svc.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna"})
	if err != nil {
		t.Fatalf("arrange overlay search: %v", err)
	}
	if len(page.Practices) == 0 {
		t.Fatal("arrange overlay market returned no practices")
	}
	if _, err := svc.Specialties(ctx, "at-vienna"); err != nil {
		t.Fatalf("arrange overlay specialties: %v", err)
	}
}

func TestImportValidationRejectsSyntheticAndIncompleteRecords(t *testing.T) {
	store, err := directoryfixture.New()
	if err != nil {
		t.Fatal(err)
	}
	synthetic := store.Batch()
	if err := directory.ValidateImportBatch(synthetic); err == nil {
		t.Fatal("synthetic fixture passed the reviewed import validator")
	}
	verified := store.Batch()
	for i := range verified.Practices {
		verified.Practices[i].VerificationStatus = domain.VerificationVerified
		verified.Practices[i].IsSynthetic = false
	}
	for i := range verified.Doctors {
		verified.Doctors[i].VerificationStatus = domain.VerificationVerified
		verified.Doctors[i].IsSynthetic = false
	}
	if err := directory.ValidateImportBatch(verified); err != nil {
		t.Fatalf("valid reviewed batch rejected: %v", err)
	}
	verified.Practices[0].Provenance.SourceLicense = ""
	if err := directory.ValidateImportBatch(verified); err == nil || !strings.Contains(err.Error(), "license") {
		t.Errorf("missing license err = %v", err)
	}
	run := domain.DirectoryImportRun{
		ID: domain.NewDirectoryImportRunID(), Operator: "operator",
		SourceName: "license", SourceURL: "https://example.invalid/source", SourceLicense: "reviewed",
		FileSHA256: strings.Repeat("a", 64), RecordCount: 1,
		StartedAt: domainTime(),
	}
	if err := directory.ValidateImportRun(run); err != nil {
		t.Errorf("valid run rejected: %v", err)
	}
	run.SourceLicense = ""
	if err := directory.ValidateImportRun(run); err == nil {
		t.Error("run without licence accepted")
	}
}

func domainTime() time.Time { return time.Now().UTC() }

// doctorReader is a test DirectoryReader that mimics a store's raw matching: query text
// can match any doctor row, including invisible ones. The core service must filter both
// the returned doctor lists and the match decision.
type doctorReader struct {
	practices   []domain.Practice
	doctors     map[domain.PracticeID][]domain.Doctor
	specialties []domain.Specialty
}

func (r *doctorReader) Search(_ context.Context, q domain.DirectoryQuery) (domain.DirectoryPage, error) {
	labels := map[string]string{}
	for _, sp := range r.specialties {
		if sp.MarketID == q.MarketID && sp.Active {
			labels[sp.Code] = sp.Label
		}
	}
	query := strings.ToLower(strings.TrimSpace(q.Query))
	matched := make([]domain.Practice, 0, len(r.practices))
	for _, p := range r.practices {
		if p.MarketID != q.MarketID {
			continue
		}
		cp := p
		cp.Doctors = append([]domain.Doctor(nil), r.doctors[p.ID]...)
		if query != "" {
			hit := strings.Contains(strings.ToLower(p.Name), query) ||
				strings.Contains(strings.ToLower(p.Address.City), query) ||
				strings.Contains(strings.ToLower(p.Address.District), query)
			for _, code := range p.SpecialtyCodes {
				if strings.Contains(strings.ToLower(labels[code]), query) {
					hit = true
				}
			}
			for _, d := range cp.Doctors {
				if strings.Contains(strings.ToLower(d.DisplayName), query) {
					hit = true
				}
			}
			if !hit {
				continue
			}
		}
		matched = append(matched, cp)
	}
	return domain.DirectoryPage{Practices: matched, Specialties: r.specialties}, nil
}

func (r *doctorReader) GetPractice(_ context.Context, id domain.PracticeID) (domain.Practice, error) {
	for _, p := range r.practices {
		if p.ID == id {
			cp := p
			cp.Doctors = append([]domain.Doctor(nil), r.doctors[p.ID]...)
			return cp, nil
		}
	}
	return domain.Practice{}, ports.ErrNotFound
}

func (r *doctorReader) Specialties(_ context.Context, marketID string) ([]domain.Specialty, error) {
	out := make([]domain.Specialty, 0)
	for _, sp := range r.specialties {
		if sp.MarketID == marketID {
			out = append(out, sp)
		}
	}
	return out, nil
}

func verifiedDoctor(practiceID domain.PracticeID, id, name string) domain.Doctor {
	return domain.Doctor{
		ID: domain.DoctorID(id), PracticeID: practiceID, DisplayName: name,
		SpecialtyCodes: []string{"general_medicine"}, Languages: []string{"en"},
		Provenance: domain.Provenance{
			SourceName: "reviewed source", SourceURL: "https://example.invalid/source",
			SourceLicense: "reviewed licence", SourceRecordID: "record", LastVerifiedAt: time.Date(2026, 12, 18, 9, 0, 0, 0, time.UTC),
		},
		VerificationStatus: domain.VerificationVerified,
	}
}

func verifiedPractice(id domain.PracticeID, name string, doctors []domain.Doctor) domain.Practice {
	return domain.Practice{
		ID: id, MarketID: "at-vienna", Name: name, PhoneE164: "+99900000009",
		Address:   domain.Address{Line1: "1 Review Street", PostalCode: "1010", City: "Test City", District: "Test District", CountryCode: "AT"},
		Languages: []string{"en"}, SpecialtyCodes: []string{"general_medicine"},
		OpeningHours:       domain.OpeningHours{Timezone: "Europe/Vienna", Days: []domain.OpeningDay{{Day: 1, Ranges: []domain.OpeningRange{{Open: "09:00", Close: "12:00"}}}}},
		Provenance:         doctors[0].Provenance,
		VerificationStatus: domain.VerificationVerified,
		Doctors:            doctors,
	}
}

func TestDoctorVisibilityFiltersResponseAndSearchMatching(t *testing.T) {
	cat, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := directoryfixture.New()
	if err != nil {
		t.Fatal(err)
	}
	specialties := fixture.SpecialtiesFor("at-vienna")
	alphaID := domain.PracticeID("33333333333333333333333333333333")
	betaID := domain.PracticeID("44444444444444444444444444444444")
	visibleDoctor := verifiedDoctor(alphaID, "cccccccccccccccccccccccccccccccc", "Visible Doctor One")
	invisibleDoctor := verifiedDoctor(alphaID, "dddddddddddddddddddddddddddddddd", "Invisible Doctor One")
	invisibleDoctor.VerificationStatus = domain.VerificationUnverified
	ghostDoctor := verifiedDoctor(betaID, "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", "Ghost Doctor Two")
	ghostDoctor.VerificationStatus = domain.VerificationStale
	alpha := verifiedPractice(alphaID, "Alpha Visible Practice", []domain.Doctor{visibleDoctor, invisibleDoctor})
	beta := verifiedPractice(betaID, "Beta Practice", []domain.Doctor{ghostDoctor})
	reader := &doctorReader{
		practices:   []domain.Practice{alpha, beta},
		doctors:     map[domain.PracticeID][]domain.Doctor{alphaID: {visibleDoctor, invisibleDoctor}, betaID: {ghostDoctor}},
		specialties: specialties,
	}
	svc := &directory.Service{Reader: reader, Catalogue: cat}

	page, err := svc.Search(context.Background(), domain.DirectoryQuery{MarketID: "at-vienna"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Practices) != 2 {
		t.Fatalf("practices = %d, want 2", len(page.Practices))
	}
	for _, p := range page.Practices {
		if p.ID == alphaID && (len(p.Doctors) != 1 || p.Doctors[0].DisplayName != "Visible Doctor One") {
			t.Errorf("mixed practice returned doctors = %+v", p.Doctors)
		}
		if p.ID == betaID && len(p.Doctors) != 0 {
			t.Errorf("invisible-only practice returned doctors = %+v", p.Doctors)
		}
	}
	// A practice that matches only through an invisible doctor must not be surfaced.
	for _, query := range []string{"Invisible Doctor One", "Ghost Doctor Two"} {
		result, err := svc.Search(context.Background(), domain.DirectoryQuery{MarketID: "at-vienna", Query: query})
		if err != nil {
			t.Fatal(err)
		}
		if len(result.Practices) != 0 {
			t.Errorf("query %q surfaced invisible doctors: %+v", query, result.Practices)
		}
	}
	// A visible doctor still matches and is returned.
	result, err := svc.Search(context.Background(), domain.DirectoryQuery{MarketID: "at-vienna", Query: "Visible Doctor One"})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Practices) != 1 || result.Practices[0].ID != alphaID || len(result.Practices[0].Doctors) != 1 {
		t.Errorf("visible doctor query = %+v", result.Practices)
	}
	// GetPractice applies the same doctor filter.
	got, err := svc.GetPractice(context.Background(), alphaID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Doctors) != 1 || got.Doctors[0].DisplayName != "Visible Doctor One" {
		t.Errorf("GetPractice doctors = %+v", got.Doctors)
	}
	hidden, err := svc.GetPractice(context.Background(), betaID)
	if err != nil {
		t.Fatal(err)
	}
	if len(hidden.Doctors) != 0 {
		t.Errorf("GetPractice invisible-only doctors = %+v", hidden.Doctors)
	}
}

func TestDoctorVisibilityStatusVariantsAndFixtureComposition(t *testing.T) {
	cat, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := directoryfixture.New()
	if err != nil {
		t.Fatal(err)
	}
	id := domain.PracticeID("55555555555555555555555555555555")
	for _, tc := range []struct {
		name       string
		status     domain.VerificationStatus
		synthetic  bool
		allow      bool
		wantHidden bool
	}{
		{"unverified hidden", domain.VerificationUnverified, false, false, true},
		{"stale hidden", domain.VerificationStale, false, false, true},
		{"rejected hidden", domain.VerificationRejected, false, false, true},
		{"synthetic hidden in production", domain.VerificationSyntheticFixture, true, false, true},
		{"synthetic visible in fixture composition", domain.VerificationSyntheticFixture, true, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			visible := verifiedDoctor(id, "ffffffffffffffffffffffffffffffff", "Visible Doctor")
			hidden := verifiedDoctor(id, "abababababababababababababababab", "Variant Doctor")
			hidden.VerificationStatus = tc.status
			hidden.IsSynthetic = tc.synthetic
			practice := verifiedPractice(id, "Variant Practice", []domain.Doctor{visible, hidden})
			reader := &doctorReader{
				practices:   []domain.Practice{practice},
				doctors:     map[domain.PracticeID][]domain.Doctor{id: {visible, hidden}},
				specialties: fixture.SpecialtiesFor("at-vienna"),
			}
			svc := &directory.Service{Reader: reader, Catalogue: cat, AllowSynthetic: tc.allow}
			page, err := svc.Search(context.Background(), domain.DirectoryQuery{MarketID: "at-vienna", Query: "Variant Doctor"})
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantHidden && len(page.Practices) != 0 {
				t.Errorf("invisible doctor matched query: %+v", page.Practices)
			}
			if !tc.wantHidden && (len(page.Practices) != 1 || len(page.Practices[0].Doctors) != 2) {
				t.Errorf("fixture composition doctor visibility = %+v", page.Practices)
			}
			got, err := svc.GetPractice(context.Background(), id)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantHidden && len(got.Doctors) != 1 {
				t.Errorf("GetPractice doctors = %+v", got.Doctors)
			}
			if !tc.wantHidden && len(got.Doctors) != 2 {
				t.Errorf("GetPractice fixture doctors = %+v", got.Doctors)
			}
		})
	}
}
