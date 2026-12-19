package callcard_test

import (
	"context"
	"errors"
	"testing"
	"time"

	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	directoryfixture "github.com/artemidius/insteadly/internal/adapters/directory/fixture"
	legalfake "github.com/artemidius/insteadly/internal/adapters/legal/fake"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/callcard"
	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const practiceOne = domain.PracticeID("11111111111111111111111111111111")

type harness struct {
	svc   *callcard.Service
	store *local.Store
	legal *legalfake.Source
}

func newHarness(t *testing.T, withLegal bool) harness {
	t.Helper()
	store, err := local.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cat, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	dirStore, err := directoryfixture.New()
	if err != nil {
		t.Fatal(err)
	}
	dirSvc := &directory.Service{Reader: dirStore, Catalogue: cat, AllowSynthetic: true}
	legal := legalfake.New()
	var legalSource ports.CallConsentSource
	if withLegal {
		legalSource = legal
	}
	svc := &callcard.Service{
		Store: store, Directory: dirSvc, Catalogue: cat, Legal: legalSource,
		MaxCreditSpend: 1, ReviewedLocales: []string{"en"},
		Now: func() time.Time { return time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC) },
	}
	return harness{svc: svc, store: store, legal: legal}
}

func specificCard(market, language string) domain.CallCard {
	practice := practiceOne
	return domain.CallCard{
		MarketID: market, Locale: "en",
		Target:    domain.CallCardTarget{Mode: domain.TargetSpecificPractice, PracticeID: &practice, MaxCreditSpend: 1},
		Requester: domain.Requester{FullName: "Synthetic Requester", Relationship: domain.RelationshipSelf},
		Patient:   domain.CallCardPatient{FullName: "Synthetic Patient"},
		Reason:    "Synthetic reason",
		Preferences: domain.CallCardPreferences{
			CallLanguage: language,
		},
	}
}

func anyCard(market, language string) domain.CallCard {
	card := specificCard(market, language)
	card.Target = domain.CallCardTarget{Mode: domain.TargetAnySuitable, MaxCreditSpend: 1}
	return card
}

func acceptAll(t *testing.T, legal *legalfake.Source) []domain.LegalAcceptance {
	t.Helper()
	docs, err := legal.RequiredCallConsentDocuments(context.Background(), "en")
	if err != nil {
		t.Fatal(err)
	}
	out := make([]domain.LegalAcceptance, 0, len(docs))
	for _, doc := range docs {
		out = append(out, domain.LegalAcceptance{DocumentID: doc.ID, Version: doc.Version})
	}
	return out
}

func TestDraftUpdateConfirmAndIdempotency(t *testing.T) {
	h := newHarness(t, true)
	ctx := context.Background()
	user := domain.UserID("user-one")

	created, err := h.svc.Create(ctx, user, specificCard("at-vienna", "en"))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.Status != domain.CallCardDraft || created.Revision != 1 || created.ID == "" {
		t.Fatalf("created = %+v", created)
	}
	if created.UserID != user || created.AuthorizationAttested {
		t.Errorf("server-owned fields wrong: %+v", created)
	}

	changed := specificCard("at-vienna", "en")
	changed.Reason = "Updated reason"
	updated, err := h.svc.Update(ctx, user, created.ID, 1, changed)
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.Revision != 2 || updated.Reason != "Updated reason" {
		t.Fatalf("updated = %+v", updated)
	}
	if _, err := h.svc.Update(ctx, user, created.ID, 1, changed); !errors.Is(err, ports.ErrCardChanged) {
		t.Errorf("stale revision err = %v", err)
	}
	if _, err := h.svc.Get(ctx, domain.UserID("user-two"), created.ID); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("cross-user err = %v", err)
	}

	accepted := acceptAll(t, h.legal)
	request, card, err := h.svc.Confirm(ctx, user, created.ID, 2, true, true, accepted, time.Now().UTC())
	if err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if request.Status != "confirmed" || request.CardID != created.ID || request.MarketID != "at-vienna" {
		t.Errorf("request = %+v", request)
	}
	if request.CallLanguage != "en" || request.Target.Mode != domain.TargetSpecificPractice {
		t.Errorf("request policy = %+v", request)
	}
	if len(request.Candidates) != 1 || request.Candidates[0].PracticeSnapshot.Name != "Synthetic Practice One" {
		t.Fatalf("candidates = %+v", request.Candidates)
	}
	if card.Status != domain.CallCardConfirmed || !card.AuthorizationAttested || len(card.ConsentSnapshot) != 3 {
		t.Errorf("confirmed card = %+v", card)
	}
	wantSnapshot := map[string]string{
		"call-consent":            "fixture-call-consent-1",
		"health-data-consent":     "fixture-health-data-consent-1",
		"call-transcript-consent": "fixture-call-transcript-consent-1",
	}
	for _, doc := range card.ConsentSnapshot {
		if wantSnapshot[doc.DocumentID] == "" || doc.Version != wantSnapshot[doc.DocumentID] {
			t.Errorf("consent snapshot doc = %+v", doc)
		}
		if doc.EffectiveDate != "2026-12-18" || doc.Locale != "en" || doc.AcceptedAt.IsZero() {
			t.Errorf("consent snapshot metadata = %+v", doc)
		}
	}
	if len(request.Consents) != 4 || request.Consents[0].DocumentID != domain.AuthorizationConsentDocumentID {
		t.Errorf("consents = %+v", request.Consents)
	}
	for _, doc := range request.Consents {
		if doc.DocumentID == domain.AuthorizationConsentDocumentID {
			continue
		}
		if wantSnapshot[doc.DocumentID] == "" || doc.Version != wantSnapshot[doc.DocumentID] ||
			doc.EffectiveDate != "2026-12-18" || doc.Locale != "en" || doc.AcceptedAt.IsZero() {
			t.Errorf("request consent doc = %+v", doc)
		}
	}

	again, againCard, err := h.svc.Confirm(ctx, user, created.ID, 2, true, true, accepted, time.Now().UTC())
	if err != nil {
		t.Fatalf("idempotent Confirm: %v", err)
	}
	if again.ID != request.ID || againCard.Status != domain.CallCardConfirmed {
		t.Errorf("idempotent confirm created a second request: %+v", again)
	}
	if _, err := h.svc.Update(ctx, user, created.ID, 2, changed); !errors.Is(err, ports.ErrCardConfirmed) {
		t.Errorf("confirmed update err = %v", err)
	}
	requests, err := h.svc.ListRequests(ctx, user)
	if err != nil || len(requests) != 1 {
		t.Errorf("ListRequests = %d, %v", len(requests), err)
	}
	orders, err := h.store.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(orders) != 0 {
		t.Errorf("confirmation created legacy orders: %d", len(orders))
	}
}

func TestAnySuitableStoresPolicyWithoutCandidate(t *testing.T) {
	h := newHarness(t, true)
	ctx := context.Background()
	user := domain.UserID("user-any")
	card, err := h.svc.Create(ctx, user, anyCard("at-vienna", "de"))
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	request, confirmed, err := h.svc.Confirm(ctx, user, card.ID, 1, true, true, acceptAll(t, h.legal), time.Now().UTC())
	if err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	if len(request.Candidates) != 0 {
		t.Errorf("any-suitable froze candidates: %+v", request.Candidates)
	}
	if request.Target.Mode != domain.TargetAnySuitable || request.Target.MaxCreditSpend != 1 ||
		request.CallLanguage != "de" || confirmed.Status != domain.CallCardConfirmed {
		t.Errorf("policy not stored: %+v", request)
	}
}

func TestConfirmationFailsClosedOnConsentLegalAndValidation(t *testing.T) {
	h := newHarness(t, true)
	ctx := context.Background()
	user := domain.UserID("user-fail")
	card, err := h.svc.Create(ctx, user, specificCard("at-vienna", "en"))
	if err != nil {
		t.Fatal(err)
	}
	accepted := acceptAll(t, h.legal)
	if _, _, err := h.svc.Confirm(ctx, user, card.ID, 1, true, true, accepted[:1], time.Now().UTC()); !errors.Is(err, ports.ErrConsentRequired) {
		t.Errorf("partial consent err = %v", err)
	}
	for i, missing := range accepted {
		others := make([]domain.LegalAcceptance, 0, len(accepted)-1)
		others = append(others, accepted[:i]...)
		others = append(others, accepted[i+1:]...)
		if _, _, err := h.svc.Confirm(ctx, user, card.ID, 1, true, true, others, time.Now().UTC()); !errors.Is(err, ports.ErrConsentRequired) {
			t.Errorf("missing %s consent err = %v", missing.DocumentID, err)
		}
	}
	stale := append([]domain.LegalAcceptance(nil), accepted...)
	for i := range stale {
		if stale[i].DocumentID == "health-data-consent" {
			stale[i].Version = "fixture-health-data-consent-old"
		}
	}
	if _, _, err := h.svc.Confirm(ctx, user, card.ID, 1, true, true, stale, time.Now().UTC()); !errors.Is(err, ports.ErrConsentRequired) {
		t.Errorf("stale health consent err = %v", err)
	}
	if _, _, err := h.svc.Confirm(ctx, user, card.ID, 1, false, true, accepted, time.Now().UTC()); !errors.Is(err, ports.ErrConsentRequired) {
		t.Errorf("unreviewed err = %v", err)
	}
	if _, _, err := h.svc.Confirm(ctx, user, card.ID, 1, true, false, accepted, time.Now().UTC()); !errors.Is(err, ports.ErrConsentRequired) {
		t.Errorf("unauthorized err = %v", err)
	}
	if _, _, err := h.svc.Confirm(ctx, user, card.ID, 9, true, true, accepted, time.Now().UTC()); !errors.Is(err, ports.ErrCardChanged) {
		t.Errorf("stale card err = %v", err)
	}
	if got, err := h.svc.Get(ctx, user, card.ID); err != nil || got.Status != domain.CallCardDraft {
		t.Errorf("failed confirmation mutated the card: %+v, %v", got, err)
	}

	noLegal := harness{svc: h.svc}
	noLegal.svc = &callcard.Service{Store: h.store, Directory: h.svc.Directory, Catalogue: h.svc.Catalogue,
		MaxCreditSpend: 1, ReviewedLocales: []string{"en"}}
	if _, _, err := noLegal.svc.Confirm(ctx, user, card.ID, 1, true, true, accepted, time.Now().UTC()); !errors.Is(err, ports.ErrLegalUnavailable) {
		t.Errorf("missing shipping legal scope err = %v", err)
	}
	requirements, err := noLegal.svc.Requirements(ctx, "en")
	if err != nil {
		t.Fatal(err)
	}
	if requirements.Legal.Ready || len(requirements.Legal.Required) != 0 || requirements.MaxCreditSpendCap != 1 {
		t.Errorf("unavailable requirements = %+v", requirements)
	}
}

func TestOldConsentSnapshotRemainsHistoricalAndNewConfirmationRequiresCurrentThree(t *testing.T) {
	h := newHarness(t, true)
	ctx := context.Background()
	user := domain.UserID("user-old-consent")
	oldDocs := []domain.LegalDocumentVersion{
		{ID: "call-consent", Version: "fixture-call-consent-1", EffectiveDate: "2026-12-18", Title: "Fixture call consent", Path: "/en/legal/call-consent"},
		{ID: "call-transcript-consent", Version: "fixture-call-transcript-consent-1", EffectiveDate: "2026-12-18", Title: "Fixture call and transcript consent", Path: "/en/legal/call-transcript-consent"},
	}
	h.legal.CallDocs = oldDocs
	card, err := h.svc.Create(ctx, user, specificCard("at-vienna", "en"))
	if err != nil {
		t.Fatal(err)
	}
	accepted := acceptAll(t, h.legal)
	if len(accepted) != 2 {
		t.Fatalf("old acceptances = %d, want the historical two", len(accepted))
	}
	request, confirmed, err := h.svc.Confirm(ctx, user, card.ID, 1, true, true, accepted, time.Now().UTC())
	if err != nil {
		t.Fatalf("historical Confirm: %v", err)
	}
	if len(confirmed.ConsentSnapshot) != 2 || len(request.Consents) != 3 {
		t.Fatalf("historical snapshot/card consents = %d/%d, want 2/3", len(confirmed.ConsentSnapshot), len(request.Consents))
	}
	// The current manifest now has three documents. The old saved snapshot is not
	// backfilled or rewritten; a new confirmation must accept all three.
	h.legal.CallDocs = legalfake.New().CallDocs
	stored, err := h.svc.Get(ctx, user, card.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(stored.ConsentSnapshot) != 2 {
		t.Fatalf("old snapshot was backfilled: %+v", stored.ConsentSnapshot)
	}
	requests, err := h.svc.ListRequests(ctx, user)
	if err != nil || len(requests) != 1 || len(requests[0].Consents) != 3 {
		t.Fatalf("old request snapshot = %+v, %v", requests, err)
	}
	next, err := h.svc.Create(ctx, user, specificCard("at-vienna", "en"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := h.svc.Confirm(ctx, user, next.ID, 1, true, true, accepted, time.Now().UTC()); !errors.Is(err, ports.ErrConsentRequired) {
		t.Errorf("new confirmation with old two-document acceptances err = %v", err)
	}
}

func TestCreateValidationRejectsUnsafeInput(t *testing.T) {
	h := newHarness(t, true)
	ctx := context.Background()
	user := domain.UserID("user-validation")
	cases := []struct {
		name   string
		mutate func(*domain.CallCard)
	}{
		{"specific spend", func(c *domain.CallCard) { c.Target.MaxCreditSpend = 2 }},
		{"any spend", func(c *domain.CallCard) {
			c.Target = domain.CallCardTarget{Mode: domain.TargetAnySuitable, MaxCreditSpend: 2}
		}},
		{"not offered language", func(c *domain.CallCard) { c.Preferences.CallLanguage = "fr" }},
		{"future dob", func(c *domain.CallCard) { dob := "2999-01-01"; c.Patient.DateOfBirth = &dob }},
		{"too many exclusions", func(c *domain.CallCard) {
			for i := 0; i < 21; i++ {
				c.Preferences.ExcludedPracticeIDs = append(c.Preferences.ExcludedPracticeIDs, domain.PracticeID("excluded"))
			}
		}},
		{"excluded target", func(c *domain.CallCard) {
			c.Preferences.ExcludedPracticeIDs = []domain.PracticeID{practiceOne}
		}},
		{"missing reason", func(c *domain.CallCard) { c.Reason = "" }},
		{"missing requester", func(c *domain.CallCard) { c.Requester.FullName = "" }},
		{"bad relationship", func(c *domain.CallCard) { c.Requester.Relationship = "stranger" }},
		{"bad time window", func(c *domain.CallCard) {
			c.Preferences.PreferredTimeWindows = []domain.TimeWindow{{Start: "12:00", End: "09:00"}}
		}},
		{"bad day", func(c *domain.CallCard) { c.Preferences.PreferredDays = []string{"funday"} }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			card := specificCard("at-vienna", "en")
			tc.mutate(&card)
			_, err := h.svc.Create(ctx, user, card)
			var fieldErr *callcard.FieldError
			if !errors.As(err, &fieldErr) {
				t.Errorf("err = %v, want FieldError", err)
			}
		})
	}
}

func TestOwnerScopedStoreReads(t *testing.T) {
	h := newHarness(t, true)
	ctx := context.Background()
	user := domain.UserID("owner")
	other := domain.UserID("other")
	card, err := h.svc.Create(ctx, user, specificCard("at-vienna", "en"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.store.GetCallCard(ctx, other, card.ID); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("cross-user card read err = %v", err)
	}
	if cards, err := h.svc.List(ctx, other); err != nil || len(cards) != 0 {
		t.Errorf("cross-user list = %+v, %v", cards, err)
	}
	if cards, err := h.svc.List(ctx, user); err != nil || len(cards) != 1 || cards[0].ID != card.ID {
		t.Errorf("owner list = %+v, %v", cards, err)
	}
}

type missingPracticeDirectory struct {
	fallback callcard.Directory
}

func (d missingPracticeDirectory) GetPractice(context.Context, domain.PracticeID) (domain.Practice, error) {
	return domain.Practice{}, ports.ErrNotFound
}

func (d missingPracticeDirectory) Specialties(ctx context.Context, marketID string) ([]domain.Specialty, error) {
	return d.fallback.Specialties(ctx, marketID)
}

func TestConfirmLoadsOwnerCardBeforeReviewAndTargetRevalidation(t *testing.T) {
	h := newHarness(t, true)
	ctx := context.Background()
	owner := domain.UserID("owner")
	other := domain.UserID("other")
	card, err := h.svc.Create(ctx, owner, specificCard("at-vienna", "en"))
	if err != nil {
		t.Fatal(err)
	}
	// Unknown/cross-user cards are 404 even with false review/authorization flags.
	if _, _, err := h.svc.Confirm(ctx, other, card.ID, 1, false, false, nil, time.Now().UTC()); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("cross-user false-flag confirm err = %v, want not found", err)
	}
	if _, _, err := h.svc.Confirm(ctx, owner, domain.CallCardID("missing"), 1, false, false, nil, time.Now().UTC()); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("unknown card false-flag confirm err = %v, want not found", err)
	}
	// A vanished/invisible target at confirmation fails closed without creating a request.
	h.svc.Directory = missingPracticeDirectory{fallback: h.svc.Directory}
	if _, _, err := h.svc.Confirm(ctx, owner, card.ID, 1, true, true, acceptAll(t, h.legal), time.Now().UTC()); !errors.Is(err, ports.ErrCardChanged) {
		t.Errorf("vanished target confirm err = %v, want card changed", err)
	}
	stored, err := h.svc.Get(ctx, owner, card.ID)
	if err != nil || stored.Status != domain.CallCardDraft {
		t.Errorf("target-disappearance mutated card: %+v, %v", stored, err)
	}
	requests, err := h.svc.ListRequests(ctx, owner)
	if err != nil || len(requests) != 0 {
		t.Errorf("target-disappearance created requests: %+v, %v", requests, err)
	}
}
