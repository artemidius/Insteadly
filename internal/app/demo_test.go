package app

import (
	"context"
	"strings"
	"testing"

	intakedemo "github.com/artemidius/insteadly/internal/adapters/intake/demo"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/domain"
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
	if !requirements.Legal.Ready || len(requirements.Legal.Required) != 2 {
		t.Fatalf("requirements = %+v, want two ready provisional call-consent documents", requirements.Legal)
	}
	ids := []string{requirements.Legal.Required[0].ID, requirements.Legal.Required[1].ID}
	if ids[0] != "call-consent" || ids[1] != "call-transcript-consent" {
		t.Errorf("call-consent ids = %v", ids)
	}
	if a.CallsRunner != nil || a.CallsAgent != nil || a.Config.Calls.Enabled {
		t.Error("Stage 6E1 demo composition must not construct or enable the call runner")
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
	if len(confirmed.ConsentSnapshot) != 2 {
		t.Fatalf("consent snapshot = %+v, want both documents", confirmed.ConsentSnapshot)
	}
	snapshotIDs := map[string]bool{}
	for _, doc := range confirmed.ConsentSnapshot {
		snapshotIDs[doc.DocumentID] = true
	}
	if !snapshotIDs["call-consent"] || !snapshotIDs["call-transcript-consent"] {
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
		"calls enabled":  func(cfg *config.Config) { cfg.Calls.Enabled = true },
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
