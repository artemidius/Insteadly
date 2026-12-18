package local

import (
	"context"
	"errors"
	"testing"
	"time"

	directoryfixture "github.com/artemidius/insteadly/internal/adapters/directory/fixture"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func verifiedBatch(t *testing.T) domain.DirectoryBatch {
	t.Helper()
	store, err := directoryfixture.New()
	if err != nil {
		t.Fatal(err)
	}
	batch := store.Batch()
	for i := range batch.Practices {
		batch.Practices[i].VerificationStatus = domain.VerificationVerified
		batch.Practices[i].IsSynthetic = false
	}
	for i := range batch.Doctors {
		batch.Doctors[i].VerificationStatus = domain.VerificationVerified
		batch.Doctors[i].IsSynthetic = false
	}
	return batch
}

func importRun(now time.Time) domain.DirectoryImportRun {
	return domain.DirectoryImportRun{
		ID: domain.NewDirectoryImportRunID(), Operator: "operator",
		SourceName: "reviewed source", SourceURL: "https://example.invalid/source",
		SourceLicense: "reviewed licence", FileSHA256: "abc", RecordCount: 2,
		StartedAt: now, CompletedAt: now,
	}
}

func TestImportDirectoryValidatesAndRoundTrips(t *testing.T) {
	s, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UTC()
	batch := verifiedBatch(t)
	if err := s.ImportDirectory(ctx, importRun(now), batch); err != nil {
		t.Fatalf("ImportDirectory: %v", err)
	}
	got, err := s.GetPractice(ctx, batch.Practices[0].ID)
	if err != nil || got.Name != "Synthetic Practice One" || len(got.Doctors) != 1 {
		t.Fatalf("GetPractice = %+v, %v", got, err)
	}
	page, err := s.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna"})
	if err != nil || len(page.Practices) != 2 {
		t.Fatalf("Search = %d, %v", len(page.Practices), err)
	}
	specialties, err := s.Specialties(ctx, "at-vienna")
	if err != nil || len(specialties) != 3 {
		t.Fatalf("Specialties = %d, %v", len(specialties), err)
	}

	fixture, _ := directoryfixture.New()
	synthetic := fixture.Batch()
	if err := s.ImportDirectory(ctx, importRun(now), synthetic); err == nil {
		t.Fatal("synthetic fixture imported through the reviewed path")
	}
	// The previous call used a fresh random ID; record one and replay it.
	run := importRun(now)
	if err := s.ImportDirectory(ctx, run, batch); err != nil {
		t.Fatalf("second import: %v", err)
	}
	if err := s.ImportDirectory(ctx, run, batch); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("duplicate run err = %v", err)
	}
	got, err = s.GetPractice(ctx, batch.Practices[0].ID)
	if err != nil || got.Version != 2 {
		t.Errorf("upsert version = %d, err = %v", got.Version, err)
	}
	// A checked directory import sample must not create an order or mutate unrelated data.
	orders, err := s.List(ctx)
	if err != nil || len(orders) != 0 {
		t.Errorf("orders after directory import = %d, %v", len(orders), err)
	}
}
