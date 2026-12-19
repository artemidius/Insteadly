package app

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	callsdemo "github.com/artemidius/insteadly/internal/adapters/calls/demo"
	idfake "github.com/artemidius/insteadly/internal/adapters/identity/fake"
	intakedemo "github.com/artemidius/insteadly/internal/adapters/intake/demo"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func demoConfig(t *testing.T) config.Config {
	t.Helper()
	cfg := paymentTestConfig(t)
	cfg.Demo = config.Demo{Mode: "mock"}
	return cfg
}

func TestStage6EDemoCompositionWiresLabelledDataAndCallConsent(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t, demoConfig(t))
	if !a.Directory.AllowSynthetic || a.Directory.Reader == nil {
		t.Fatal("demo composition must allow the labelled synthetic demo directory")
	}
	page, err := a.Directory.Search(ctx, domain.DirectoryQuery{MarketID: "at-vienna"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Practices) == 0 {
		t.Fatal("demo directory search returned no practices")
	}
	for _, practice := range page.Practices {
		if !practice.IsSynthetic || !strings.HasPrefix(practice.Name, "Demo ") {
			t.Errorf("demo search returned an unlabelled practice: %+v", practice)
		}
	}
	if a.CallConsent == nil || a.CallCards.Legal == nil {
		t.Fatal("demo composition must wire the call-consent source")
	}
	if a.Calls.Consent == nil {
		t.Error("demo composition must wire the calls consent source (calls stay disabled)")
	}
	requirements, err := a.CallCards.Requirements(ctx, "en")
	if err != nil {
		t.Fatal(err)
	}
	if !requirements.Legal.Ready || len(requirements.Legal.Required) != 3 {
		t.Fatalf("requirements = %+v, want three ready provisional call-consent documents", requirements.Legal)
	}
	ids := []string{
		requirements.Legal.Required[0].ID,
		requirements.Legal.Required[1].ID,
		requirements.Legal.Required[2].ID,
	}
	if ids[0] != "call-consent" || ids[1] != "health-data-consent" || ids[2] != "call-transcript-consent" {
		t.Errorf("call-consent ids = %v", ids)
	}
	if a.CallsRunner != nil || a.CallsAgent != nil {
		t.Error("demo composition must not construct a real calls runner/agent")
	}
	if a.Calls == nil || a.Calls.Runner == nil || !a.Config.Calls.Enabled {
		t.Error("demo composition must force the mock runner and call scheduler")
	}
	demoRunner, ok := a.Calls.Runner.(*callsdemo.Runner)
	if !ok {
		t.Errorf("demo calls runner = %T, want the non-dialling mock runner", a.Calls.Runner)
	} else if demoRunner.Pacing() != callsdemo.DemoPacing || demoRunner.Pacing() <= 0 {
		t.Errorf("demo runner pacing = %v, want the shared positive %v", demoRunner.Pacing(), callsdemo.DemoPacing)
	}
	if a.Transcript == nil || a.Notifications == nil {
		t.Error("demo composition must force transcript and in-app notifications")
	}
	if _, ok := a.Assistant.Assistant.(*intakedemo.Assistant); !ok {
		t.Errorf("demo assistant = %T, want the deterministic demo assistant", a.Assistant.Assistant)
	}
	proposal, err := a.Assistant.Draft(ctx, domain.UserID("demo-user"), domain.IntakeDraftInput{
		Locale:   "en",
		MarketID: "at-vienna",
		Message:  "Haut Termin",
		Draft: domain.CallCard{
			Requester: domain.Requester{FullName: "Demo Requester", Relationship: "self"},
			Patient:   domain.CallCardPatient{FullName: "Demo Patient"},
			Reason:    "Demo reason",
		},
	})
	if err != nil {
		t.Fatalf("demo assistant: %v", err)
	}
	if proposal.Draft.Target.SpecialtyCode == nil || *proposal.Draft.Target.SpecialtyCode != "dermatology" ||
		proposal.Draft.Preferences.CallLanguage != "de" || proposal.Draft.Target.PracticeID != nil {
		t.Errorf("demo assistant proposal = %+v", proposal.Draft)
	}
	blocked, err := a.Assistant.Draft(ctx, domain.UserID("demo-user"), domain.IntakeDraftInput{
		Locale: "en", MarketID: "at-vienna", Message: "I have chest pain right now",
	})
	if err != nil {
		t.Fatalf("demo assistant safety: %v", err)
	}
	if !blocked.Safety.Blocked || !blocked.Safety.Emergency {
		t.Errorf("demo assistant safety = %+v, want the existing blocked response", blocked.Safety)
	}

	// The real confirmation transaction records both provisional call-consent documents.
	card, err := a.CallCards.Create(ctx, domain.UserID("demo-user"), domain.CallCard{
		MarketID: "at-vienna", Locale: "en",
		Target:      domain.CallCardTarget{Mode: domain.TargetAnySuitable, MaxCreditSpend: 1},
		Requester:   domain.Requester{FullName: "Demo Requester", Relationship: "self"},
		Patient:     domain.CallCardPatient{FullName: "Demo Patient"},
		Reason:      "Demo reason",
		Preferences: domain.CallCardPreferences{CallLanguage: "de"},
	})
	if err != nil {
		t.Fatalf("create demo card: %v", err)
	}
	accepted := make([]domain.LegalAcceptance, 0, len(requirements.Legal.Required))
	for _, doc := range requirements.Legal.Required {
		accepted = append(accepted, domain.LegalAcceptance{
			DocumentID: doc.ID, Version: doc.Version, EffectiveDate: doc.EffectiveDate, Locale: "en",
		})
	}
	request, confirmed, err := a.CallCards.Confirm(ctx, domain.UserID("demo-user"), card.ID, card.Revision, true, true, accepted, card.UpdatedAt)
	if err != nil {
		t.Fatalf("confirm demo card: %v", err)
	}
	if request.ID == "" || confirmed.Status != domain.CallCardConfirmed {
		t.Errorf("confirmed card/request = %+v / %+v", confirmed, request)
	}
	if len(confirmed.ConsentSnapshot) != 3 {
		t.Fatalf("consent snapshot = %+v, want all three documents", confirmed.ConsentSnapshot)
	}
	snapshotIDs := map[string]bool{}
	for _, doc := range confirmed.ConsentSnapshot {
		snapshotIDs[doc.DocumentID] = true
	}
	if !snapshotIDs["call-consent"] || !snapshotIDs["health-data-consent"] || !snapshotIDs["call-transcript-consent"] {
		t.Errorf("consent snapshot ids = %v", snapshotIDs)
	}
}

func TestStage6EShippingCompositionStaysFailClosed(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t, testConfig(t))
	if a.Directory.AllowSynthetic {
		t.Error("shipping composition must not allow synthetic directory records")
	}
	if a.CallCards.Legal != nil || a.CallConsent != nil || a.Calls.Consent != nil {
		t.Error("shipping composition must not wire a call-consent source")
	}
	if a.Assistant.Assistant != nil {
		t.Error("shipping composition must not wire an assistant provider")
	}
	requirements, err := a.CallCards.Requirements(ctx, "en")
	if err != nil {
		t.Fatal(err)
	}
	if requirements.Legal.Ready || len(requirements.Legal.Required) != 0 {
		t.Errorf("shipping call-card requirements = %+v, want fail-closed", requirements.Legal)
	}
	if a.CallsRunner != nil || a.CallsAgent != nil {
		t.Error("shipping composition must not construct the calls runner/agent")
	}
}

func TestStage6EDemoCompositionRefusesUnsafeConfigs(t *testing.T) {
	cases := map[string]func(*config.Config){
		"production": func(cfg *config.Config) { cfg.Environment = "production" },
		"shipping catalogue": func(cfg *config.Config) {
			cfg.Catalogue = config.Catalogue{Mode: "shipping"}
		},
		"real telephony": func(cfg *config.Config) { cfg.Telephony.Provider = "twilio" },
		"real stt":       func(cfg *config.Config) { cfg.STT.Provider = "giggy" },
		"real tts":       func(cfg *config.Config) { cfg.TTS.Provider = "giggy" },
		"real dialogue":  func(cfg *config.Config) { cfg.Dialogue.Provider = "deepseek" },
		"real translator": func(cfg *config.Config) {
			cfg.Translator.Provider = "deepseek"
		},
		"external assistant": func(cfg *config.Config) {
			cfg.IntakeAssistant.Provider = "openai"
		},
		"uncertified language": func(cfg *config.Config) {
			cfg.Calls.LanguageProfilesJSON = `[{"call_language":"en","prompt_pack":"de","stt_language":"en-US","tts_voice":""}]`
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := demoConfig(t)
			mutate(&cfg)
			if _, err := New(cfg); err == nil {
				t.Fatal("unsafe demo composition accepted")
			}
		})
	}
}

func TestStage6EDemoModeDoesNotEnableTestPhoneFallback(t *testing.T) {
	// 6C's phone gate stays the only verification predicate; demo mode adds no second
	// fallback and does not turn the isolated test-phone marker on by itself.
	a := newTestApp(t, demoConfig(t))
	if a.Config.Auth.TestPhoneFallback {
		t.Error("demo mode must not enable 6C's test-phone fallback implicitly")
	}
}

func TestStage6EDemoTestPhoneGateIsNarrow(t *testing.T) {
	base := demoConfig(t)
	base.Auth.Mode = "firebase"
	base.Auth.TestPhoneFallback = true
	if !demoAllowTestPhone(base) {
		t.Fatal("demo mode with 6C's test-phone fallback must allow the test marker in mock calls")
	}
	shipping := testConfig(t)
	shipping.Auth.Mode = "firebase"
	shipping.Auth.TestPhoneFallback = true
	if demoAllowTestPhone(shipping) {
		t.Error("the real call path must never accept the test-phone marker")
	}
	noFallback := base
	noFallback.Auth.TestPhoneFallback = false
	if demoAllowTestPhone(noFallback) {
		t.Error("demo mode must not enable the test-phone marker without 6C's flag")
	}
}

func TestStage6EDemoSeedCreatesLabelledDataIdempotently(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t, demoConfig(t))
	a.Start(ctx)
	store, ok := a.Calls.Users.(ports.IdentityStore)
	if !ok {
		t.Fatal("test storage does not implement the identity store")
	}
	user, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "demo-seed-user", Email: "demo-seed@example.test", EmailVerified: true,
		PhoneNumber: "+99900000009", PhoneVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if a.DemoSeeder == nil {
		t.Fatal("demo composition must wire the seeder")
	}
	first, err := a.DemoSeeder.Seed(ctx, user.ID)
	if err != nil {
		t.Fatalf("first seed: %v", err)
	}
	if first.RequestID == "" || first.AppointmentID == "" || first.CallID == "" || first.DraftCardID == "" {
		t.Fatalf("seed result incomplete: %+v", first)
	}
	second, err := a.DemoSeeder.Seed(ctx, user.ID)
	if err != nil {
		t.Fatalf("second seed: %v", err)
	}
	if !second.AlreadySeeded || second.RequestID != first.RequestID || second.DraftCardID != first.DraftCardID {
		t.Errorf("repeated seed was not idempotent: first=%+v second=%+v", first, second)
	}
	detail, err := a.Calls.GetRequestDetail(ctx, user.ID, domain.CallRequestID(first.RequestID))
	if err != nil {
		t.Fatal(err)
	}
	if detail.Request.Status != domain.RequestCompleted || detail.Request.Outcome == nil ||
		detail.Request.Outcome.Kind != domain.OutcomeBooked || detail.Appointment == nil {
		t.Fatalf("seeded request did not finalise: %+v", detail.Request)
	}
	if detail.Appointment.ConfirmationReference == "" || !strings.HasPrefix(detail.Appointment.ConfirmationReference, "DEMO-") {
		t.Errorf("appointment reference = %q, want a DEMO- reference", detail.Appointment.ConfirmationReference)
	}
	snap, err := a.Transcript.Read(ctx, user.ID, detail.Request.ID)
	if err != nil {
		t.Fatalf("transcript read: %v", err)
	}
	if len(snap.Segments) != 4 {
		t.Fatalf("transcript segments = %d, want 4", len(snap.Segments))
	}
	for _, seg := range snap.Segments {
		if seg.TranslationState != domain.TranslationReady || seg.TranslatedText == nil {
			t.Errorf("segment %d translation state = %s, want ready", seg.Seq, seg.TranslationState)
		}
	}
	balance, err := a.Credits.Balance(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if balance.Available != demoSeedCredits-1 {
		t.Errorf("available credits = %d, want %d (grant minus one consumed)", balance.Available, demoSeedCredits-1)
	}
	purchases, err := a.Credits.Purchases(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(purchases) != 0 {
		t.Errorf("demo seed created purchases: %+v", purchases)
	}
	cards, err := a.CallCards.List(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	drafts := 0
	for _, card := range cards {
		if card.Status == domain.CallCardDraft {
			drafts++
		}
	}
	if len(cards) != 2 || drafts != 1 {
		t.Errorf("seeded cards = %d (drafts %d), want one confirmed and one draft", len(cards), drafts)
	}
	notifications, err := a.Notifications.List(ctx, user.ID, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range notifications.Notifications {
		if item.SubjectID == first.RequestID {
			found = true
		}
	}
	if !found {
		t.Error("demo seed did not produce the in-app call-outcome notification")
	}
}

// TestStage6EDemoAppNewCompositionEndToEndWithTestIdentity uses the test-only identity
// provider seam to exercise the production app.New demo composition with Firebase auth
// and 6C's isolated test-phone fallback. It proves the documented demo recipe reaches a
// completed booked request, transcript, appointment and in-app notification without any
// real credential, provider or network call.
func TestStage6EDemoAppNewCompositionEndToEndWithTestIdentity(t *testing.T) {
	ctx := context.Background()
	provider := idfake.New()
	old := identityProviderBuilder
	identityProviderBuilder = func(context.Context, config.Firebase) (ports.IdentityProvider, error) {
		return provider, nil
	}
	t.Cleanup(func() { identityProviderBuilder = old })
	provider.SetTokenResolver(func(raw string) (domain.VerifiedIdentity, error) {
		if raw != "demo-identity-token" {
			return domain.VerifiedIdentity{}, ports.ErrIdentityTokenInvalid
		}
		now := time.Now()
		return domain.VerifiedIdentity{
			UID: "demo-app-new-uid", Email: "demo-app-new@example.test", EmailVerified: true,
			SignInProvider: "password", AuthTime: now, IssuedAt: now, ExpiresAt: now.Add(time.Hour),
		}, nil
	})
	cfg := demoConfig(t)
	cfg.Environment = "development"
	cfg.Auth = config.Auth{
		Mode: "firebase", SessionTTL: time.Hour, CookieName: "insteadly_session",
		BcryptCost: 12, Methods: []string{"password", "phone"}, TestPhoneFallback: true,
	}
	cfg.Firebase = config.Firebase{
		ProjectID: "demo-insteadly", APIKey: "public-test-key",
		AuthDomain: "demo-insteadly.firebaseapp.com", AppID: "1:123456:web:abcdef",
	}
	a := newTestApp(t, cfg)
	a.Start(ctx)
	if a.DemoSeeder == nil || a.Calls == nil || a.Calls.Runner == nil || a.Transcript == nil || a.Notifications == nil {
		t.Fatal("demo composition is incomplete")
	}
	if !a.Calls.AllowTestPhone {
		t.Fatal("demo mode with Firebase and 6C's fallback must allow the test marker")
	}
	docs, err := a.Legal.RequiredLegalDocuments(ctx, "en")
	if err != nil {
		t.Fatalf("account legal documents: %v", err)
	}
	accepted := make([]domain.LegalDocumentVersion, 0, len(docs))
	for _, doc := range docs {
		accepted = append(accepted, domain.LegalDocumentVersion{ID: doc.ID, Version: doc.Version})
	}
	user, _, _, err := a.Identity.Exchange(ctx, "demo-identity-token", accepted)
	if err != nil {
		t.Fatalf("identity exchange: %v", err)
	}
	if _, err := a.Identity.VerifyTestPhone(ctx, user.ID, "+99900000002"); err != nil {
		t.Fatalf("test phone marker: %v", err)
	}
	stored, err := a.Calls.Users.GetUser(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !stored.PhoneTestVerified || stored.PhoneVerified {
		t.Fatalf("test phone marker state = phone_verified:%v phone_test_verified:%v", stored.PhoneVerified, stored.PhoneTestVerified)
	}
	result, err := a.DemoSeeder.Seed(ctx, user.ID)
	if err != nil {
		t.Fatalf("seed through app.New demo composition: %v", err)
	}
	detail, err := a.Calls.GetRequestDetail(ctx, user.ID, domain.CallRequestID(result.RequestID))
	if err != nil {
		t.Fatal(err)
	}
	if detail.Request.Status != domain.RequestCompleted || detail.Request.Outcome == nil ||
		detail.Request.Outcome.Kind != domain.OutcomeBooked || detail.Appointment == nil {
		t.Fatalf("seeded request did not complete booked: %+v", detail.Request)
	}
	snap, err := a.Transcript.Read(ctx, user.ID, detail.Request.ID)
	if err != nil || len(snap.Segments) != 4 {
		t.Fatalf("transcript = %d segments, err=%v", len(snap.Segments), err)
	}
	notifications, err := a.Notifications.List(ctx, user.ID, 10, "")
	if err != nil || len(notifications.Notifications) == 0 {
		t.Fatalf("notification list = %+v, err=%v", notifications, err)
	}
}

func TestStage6ENonDemoCallCompositionNeverAllowsTestMarker(t *testing.T) {
	ctx := context.Background()
	provider := idfake.New()
	old := identityProviderBuilder
	identityProviderBuilder = func(context.Context, config.Firebase) (ports.IdentityProvider, error) {
		return provider, nil
	}
	t.Cleanup(func() { identityProviderBuilder = old })
	provider.SetTokenResolver(func(raw string) (domain.VerifiedIdentity, error) {
		if raw != "non-demo-identity-token" {
			return domain.VerifiedIdentity{}, ports.ErrIdentityTokenInvalid
		}
		now := time.Now()
		return domain.VerifiedIdentity{
			UID: "non-demo-uid", Email: "non-demo@example.test", EmailVerified: true,
			SignInProvider: "password", AuthTime: now, IssuedAt: now, ExpiresAt: now.Add(time.Hour),
		}, nil
	})
	cfg := firebaseAppConfig(t)
	cfg.Environment = "development"
	cfg.Auth.TestPhoneFallback = true
	cfg.Calls.Enabled = true
	a := newTestApp(t, cfg)
	if a.Calls.AllowTestPhone {
		t.Fatal("non-demo call composition must never allow the test marker")
	}
	if _, ok := a.Calls.Runner.(*callsdemo.Runner); ok {
		t.Fatal("non-demo call composition must not use the mock runner")
	}
	docs, err := a.Legal.RequiredLegalDocuments(ctx, "en")
	if err != nil {
		t.Fatal(err)
	}
	accepted := make([]domain.LegalDocumentVersion, 0, len(docs))
	for _, doc := range docs {
		accepted = append(accepted, domain.LegalDocumentVersion{ID: doc.ID, Version: doc.Version})
	}
	user, _, _, err := a.Identity.Exchange(ctx, "non-demo-identity-token", accepted)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Identity.VerifyTestPhone(ctx, user.ID, "+99900000002"); err != nil {
		t.Fatal(err)
	}
	stored, err := a.Calls.Users.GetUser(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !stored.PhoneTestVerified || stored.PhoneVerified {
		t.Fatalf("marker state = phone_verified:%v phone_test_verified:%v", stored.PhoneVerified, stored.PhoneTestVerified)
	}
}

func TestStage6EDemoSeedIsConcurrentSingleFlight(t *testing.T) {
	ctx := context.Background()
	a := newTestApp(t, demoConfig(t))
	a.Start(ctx)
	store, ok := a.Calls.Users.(ports.IdentityStore)
	if !ok {
		t.Fatal("test storage does not implement the identity store")
	}
	user, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "demo-concurrent-user", Email: "demo-concurrent@example.test", EmailVerified: true,
		PhoneNumber: "+99900000008", PhoneVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	results := make([]DemoSeedResult, 2)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], errs[i] = a.DemoSeeder.Seed(ctx, user.ID)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("concurrent seed %d: %v", i, err)
		}
	}
	if results[0].RequestID == "" || results[0].RequestID != results[1].RequestID ||
		results[0].DraftCardID != results[1].DraftCardID {
		t.Fatalf("concurrent seed results diverged: %+v / %+v", results[0], results[1])
	}
	cards, err := a.CallCards.List(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 2 {
		t.Errorf("concurrent seed cards = %d, want 2", len(cards))
	}
	requests, err := a.CallCards.ListRequests(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 1 {
		t.Errorf("concurrent seed requests = %d, want 1", len(requests))
	}
	balance, err := a.Credits.Balance(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if balance.Available != demoSeedCredits-1 {
		t.Errorf("concurrent seed available credits = %d, want %d", balance.Available, demoSeedCredits-1)
	}
}
