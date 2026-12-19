package demo_test

import (
	"context"
	"errors"
	"testing"
	"time"

	intakedemo "github.com/artemidius/insteadly/internal/adapters/intake/demo"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/intake"
)

type stubValidator struct{}

func (stubValidator) ValidateAssistantDraft(context.Context, domain.CallCard, string, string) error {
	return nil
}

func (stubValidator) ValidateAssistantProposal(context.Context, domain.CallCard, string, string, []string) error {
	return nil
}

func (stubValidator) AllowedSpecialties(context.Context, string) ([]string, error) {
	return []string{"general_medicine", "pediatrics", "dermatology"}, nil
}

func input(message string) domain.IntakeDraftInput {
	return domain.IntakeDraftInput{
		Locale:   "en",
		MarketID: "at-vienna",
		Message:  message,
		Draft: domain.CallCard{
			Requester: domain.Requester{FullName: "Demo Requester", Relationship: "self"},
			Patient:   domain.CallCardPatient{FullName: "Demo Patient"},
			Reason:    "Demo reason",
		},
		AllowedSpecialties: []string{"general_medicine", "pediatrics", "dermatology"},
	}
}

func TestDemoAssistantIsDeterministicAndPreservesTheDraft(t *testing.T) {
	assistant := intakedemo.New()
	proposal, err := assistant.Draft(context.Background(), input("Ich brauche einen Hautarzt Termin"))
	if err != nil {
		t.Fatalf("Draft: %v", err)
	}
	draft := proposal.Draft
	if draft.Target.Mode != domain.TargetAnySuitable || draft.Target.PracticeID != nil || draft.Target.MaxCreditSpend != 1 {
		t.Errorf("target = %+v", draft.Target)
	}
	if draft.Target.SpecialtyCode == nil || *draft.Target.SpecialtyCode != "dermatology" {
		t.Errorf("specialty = %v, want dermatology", draft.Target.SpecialtyCode)
	}
	if draft.Preferences.CallLanguage != "de" {
		t.Errorf("call language = %q, want de", draft.Preferences.CallLanguage)
	}
	if draft.Requester.FullName != "Demo Requester" || draft.Patient.FullName != "Demo Patient" || draft.Reason != "Demo reason" {
		t.Errorf("draft fields not preserved: %+v", draft)
	}
	if draft.ID != "" || draft.UserID != "" || draft.Status != "" || draft.Revision != 0 ||
		draft.ConsentSnapshot != nil || draft.ConfirmedAt != nil || !draft.CreatedAt.IsZero() || !draft.UpdatedAt.IsZero() {
		t.Errorf("proposal carries server-owned fields: %+v", draft)
	}
	if len(proposal.FollowUpQuestions) != 1 {
		t.Errorf("follow-ups = %v, want the DOB question", proposal.FollowUpQuestions)
	}
	if len(draft.Preferences.ExcludedPracticeIDs) != 0 {
		t.Errorf("proposal contains practice ids: %+v", draft.Preferences.ExcludedPracticeIDs)
	}
}

func TestDemoAssistantSpecialtyWordsAndFallbacks(t *testing.T) {
	assistant := intakedemo.New()
	cases := map[string]string{
		"skin appointment":        "dermatology",
		"Haut Termin":             "dermatology",
		"Kinderarzt":              "pediatrics",
		"child appointment":       "pediatrics",
		"general checkup":         "general_medicine",
		"GP appointment":          "general_medicine",
		"Ein Termin beim Arzt":    "",
		"gps navigation question": "",
	}
	for message, want := range cases {
		proposal, err := assistant.Draft(context.Background(), input(message))
		if err != nil {
			t.Fatalf("Draft(%q): %v", message, err)
		}
		got := ""
		if proposal.Draft.Target.SpecialtyCode != nil {
			got = *proposal.Draft.Target.SpecialtyCode
		}
		if got != want {
			t.Errorf("Draft(%q) specialty = %q, want %q", message, got, want)
		}
	}
	noAllowed := input("skin appointment")
	noAllowed.AllowedSpecialties = []string{"general_medicine"}
	proposal, err := assistant.Draft(context.Background(), noAllowed)
	if err != nil {
		t.Fatal(err)
	}
	if proposal.Draft.Target.SpecialtyCode != nil {
		t.Errorf("specialty outside the allowlist was proposed: %q", *proposal.Draft.Target.SpecialtyCode)
	}
	dob := "1980-01-02"
	withDOB := input("skin appointment")
	withDOB.Draft.Patient.DateOfBirth = &dob
	proposal, err = assistant.Draft(context.Background(), withDOB)
	if err != nil {
		t.Fatal(err)
	}
	if len(proposal.FollowUpQuestions) != 0 {
		t.Errorf("follow-ups with a DOB = %v, want none", proposal.FollowUpQuestions)
	}
	check := input("routine appointment")
	check.Draft.Patient.DateOfBirth = nil
	check.Draft.Requester.FullName = ""
	check.Draft.Patient.FullName = ""
	check.Draft.Reason = ""
	proposal, err = assistant.Draft(context.Background(), check)
	if err != nil {
		t.Fatal(err)
	}
	if proposal.Draft.Reason != "routine appointment" {
		t.Errorf("empty reason fallback = %q", proposal.Draft.Reason)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := assistant.Draft(cancelled, input("skin")); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled err = %v, want context.Canceled", err)
	}
}

func TestDemoAssistantKeepsSafetyAndNeverSelectsAPractice(t *testing.T) {
	svc := &intake.Service{
		Assistant:        intakedemo.New(),
		Validator:        stubValidator{},
		RateLimitPerHour: 100,
		Timeout:          time.Second,
	}
	proposal, err := svc.Draft(context.Background(), domain.UserID("user-1"), input("I have chest pain right now"))
	if err != nil {
		t.Fatalf("Draft: %v", err)
	}
	if !proposal.Safety.Blocked || !proposal.Safety.Emergency || proposal.Safety.ReasonCode != "emergency_not_supported" {
		t.Errorf("safety = %+v", proposal.Safety)
	}
	if proposal.Draft.Reason != "" || len(proposal.FollowUpQuestions) != 0 {
		t.Errorf("blocked proposal has usable suggestions: %+v", proposal)
	}
	practice := domain.PracticeID("demo-practice")
	in := input("skin appointment")
	in.Draft.Target = domain.CallCardTarget{Mode: domain.TargetSpecificPractice, PracticeID: &practice, MaxCreditSpend: 1}
	in.Draft.Preferences.ExcludedPracticeIDs = []domain.PracticeID{practice}
	proposal, err = svc.Draft(context.Background(), domain.UserID("user-2"), in)
	if err != nil {
		t.Fatalf("Draft: %v", err)
	}
	if proposal.Draft.Target.Mode != domain.TargetAnySuitable || proposal.Draft.Target.PracticeID != nil ||
		len(proposal.Draft.Preferences.ExcludedPracticeIDs) != 0 {
		t.Errorf("proposal selected a practice: %+v", proposal.Draft)
	}
}
