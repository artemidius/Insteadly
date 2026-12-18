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
