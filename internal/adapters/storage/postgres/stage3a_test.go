//go:build postgres

package postgres_test

import (
	"context"
	"testing"
	"time"

	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	directoryfixture "github.com/artemidius/insteadly/internal/adapters/directory/fixture"
	legalfake "github.com/artemidius/insteadly/internal/adapters/legal/fake"
	"github.com/artemidius/insteadly/internal/core/callcard"
	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/jackc/pgx/v5"
)

func connectForTest(ctx context.Context) (*pgx.Conn, error) {
	return pgx.Connect(ctx, testDSN)
}

func TestStage3ADirectoryImportAndCallCardConfirm(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	user, err := store.CreateUser(ctx, "pg-stage3a@example.test", "not-a-real-hash")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	cat, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	fixture, err := directoryfixture.New()
	if err != nil {
		t.Fatal(err)
	}
	batch := fixture.Batch()
	for i := range batch.Practices {
		batch.Practices[i].VerificationStatus = domain.VerificationVerified
		batch.Practices[i].IsSynthetic = false
	}
	for i := range batch.Doctors {
		batch.Doctors[i].VerificationStatus = domain.VerificationVerified
		batch.Doctors[i].IsSynthetic = false
	}
	now := time.Now().UTC()
	run := domain.DirectoryImportRun{
		ID: domain.NewDirectoryImportRunID(), Operator: "test-operator",
		SourceName: "reviewed fixture", SourceURL: "https://example.invalid/source",
		SourceLicense: "test licence", FileSHA256: "hash", RecordCount: 4,
		StartedAt: now, CompletedAt: now,
	}
	if err := store.ImportDirectory(ctx, run, batch); err != nil {
		t.Fatalf("ImportDirectory: %v", err)
	}
	dirSvc := &directory.Service{Reader: store, Catalogue: cat}
	page, err := dirSvc.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(page.Practices) != 2 {
		t.Fatalf("visible practices = %d, want 2", len(page.Practices))
	}
	if len(page.Practices[0].Doctors) == 0 {
		t.Errorf("practice has no doctors: %+v", page.Practices[0])
	}

	legal := legalfake.New()
	cardSvc := &callcard.Service{
		Store: store, Directory: dirSvc, Catalogue: cat, Legal: legal,
		MaxCreditSpend: 1, ReviewedLocales: []string{"en"},
	}
	practice := domain.PracticeID("11111111111111111111111111111111")
	card, err := cardSvc.Create(ctx, user.ID, domain.CallCard{
		MarketID: "at-vienna", Locale: "en",
		Target:    domain.CallCardTarget{Mode: domain.TargetSpecificPractice, PracticeID: &practice, MaxCreditSpend: 1},
		Requester: domain.Requester{FullName: "Synthetic Requester", Relationship: domain.RelationshipSelf},
		Patient:   domain.CallCardPatient{FullName: "Synthetic Patient"},
		Reason:    "Synthetic reason",
		Preferences: domain.CallCardPreferences{
			CallLanguage: "en",
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	docs, err := legal.RequiredCallConsentDocuments(ctx, "en")
	if err != nil {
		t.Fatal(err)
	}
	accepted := make([]domain.LegalAcceptance, 0, len(docs))
	for _, doc := range docs {
		accepted = append(accepted, domain.LegalAcceptance{DocumentID: doc.ID, Version: doc.Version})
	}
	request, confirmed, err := cardSvc.Confirm(ctx, user.ID, card.ID, 1, true, true, accepted, now)
	if err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if confirmed.Status != domain.CallCardConfirmed || request.Status != "confirmed" {
		t.Fatalf("confirmed = %+v / %+v", confirmed, request)
	}
	if len(request.Candidates) != 1 || request.Candidates[0].PracticeSnapshot.Name != "Synthetic Practice One" {
		t.Errorf("candidates = %+v", request.Candidates)
	}
	if len(request.Consents) != 3 {
		t.Errorf("consents = %d, want 3", len(request.Consents))
	}
	again, _, err := cardSvc.Confirm(ctx, user.ID, card.ID, 1, true, true, accepted, now)
	if err != nil || again.ID != request.ID {
		t.Errorf("idempotent confirm = %+v, %v", again, err)
	}
	if _, _, err := cardSvc.Confirm(ctx, domain.UserID("other"), card.ID, 1, true, true, accepted, now); err == nil {
		t.Error("cross-user confirm succeeded")
	}
	// No appointment writer exists in 3A.
	conn, err := connectForTest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var appointments int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM appointments`).Scan(&appointments); err != nil {
		t.Fatal(err)
	}
	if appointments != 0 {
		t.Errorf("appointments = %d, want 0", appointments)
	}
	var orders int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM orders`).Scan(&orders); err != nil {
		t.Fatal(err)
	}
	if orders != 0 {
		t.Errorf("orders = %d, want 0", orders)
	}
}
