package intake_test

import (
	"context"
	"errors"
	"testing"
	"time"

	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	directoryfixture "github.com/artemidius/insteadly/internal/adapters/directory/fixture"
	intakefake "github.com/artemidius/insteadly/internal/adapters/intake/fake"
	legalfake "github.com/artemidius/insteadly/internal/adapters/legal/fake"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/callcard"
	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/intake"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func newValidator(t *testing.T) *callcard.Service {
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
	return &callcard.Service{
		Store: store, Directory: dirSvc, Catalogue: cat, Legal: legalfake.New(),
		MaxCreditSpend: 1, ReviewedLocales: []string{"en"},
	}
}

func input(message string) domain.IntakeDraftInput {
	return domain.IntakeDraftInput{Locale: "en", MarketID: "at-vienna", Message: message}
}

func TestDeterministicProposalIsProposalOnly(t *testing.T) {
	fake := intakefake.New()
	svc := &intake.Service{Assistant: fake, Validator: newValidator(t), RateLimitPerHour: 10, Timeout: time.Second}
	proposal, err := svc.Draft(context.Background(), domain.UserID("user-1"), input("Synthetic knee appointment"))
	if err != nil {
		t.Fatalf("Draft: %v", err)
	}
	if proposal.Draft.Reason != "Synthetic knee appointment" || proposal.Draft.Target.PracticeID != nil {
		t.Errorf("proposal = %+v", proposal.Draft)
	}
	if proposal.Draft.Status != "" || proposal.Draft.ID != "" || proposal.Draft.Revision != 0 {
		t.Errorf("proposal carries server fields: %+v", proposal.Draft)
	}
	if fake.Calls != 1 {
		t.Errorf("assistant calls = %d", fake.Calls)
	}
	if len(proposal.FollowUpQuestions) != 1 {
		t.Errorf("follow ups = %v", proposal.FollowUpQuestions)
	}
}

func TestSafetyAndRateLimitStates(t *testing.T) {
	fake := intakefake.New()
	svc := &intake.Service{Assistant: fake, Validator: newValidator(t), RateLimitPerHour: 100, Timeout: time.Second}
	for _, tc := range []struct {
		message   string
		emergency bool
		medical   bool
	}{
		{"I have chest pain right now", true, false},
		{"Can you diagnose my rash?", false, true},
	} {
		proposal, err := svc.Draft(context.Background(), domain.UserID("user-safe"), input(tc.message))
		if err != nil {
			t.Fatalf("Draft(%q): %v", tc.message, err)
		}
		if !proposal.Safety.Blocked || !proposal.Safety.Emergency == tc.emergency ||
			!proposal.Safety.MedicalAdviceRequested == tc.medical {
			t.Errorf("safety(%q) = %+v", tc.message, proposal.Safety)
		}
		if proposal.Draft.Reason != "" || proposal.Draft.Requester.FullName != "" || len(proposal.FollowUpQuestions) != 0 {
			t.Errorf("blocked proposal has usable suggestions: %+v", proposal)
		}
	}

	limited := &intake.Service{Assistant: fake, Validator: newValidator(t), RateLimitPerHour: 1, Timeout: time.Second}
	if _, err := limited.Draft(context.Background(), domain.UserID("user-limit"), input("Synthetic first")); err != nil {
		t.Fatal(err)
	}
	if _, err := limited.Draft(context.Background(), domain.UserID("user-limit"), input("Synthetic second")); !errors.Is(err, ports.ErrRateLimited) {
		t.Errorf("second call err = %v, want rate limited", err)
	}
	if _, err := limited.Draft(context.Background(), domain.UserID("other-user"), input("Synthetic first")); err != nil {
		t.Errorf("rate limit leaked across users: %v", err)
	}
}

func TestInvalidAndUnavailableAssistantStates(t *testing.T) {
	fake := intakefake.New()
	svc := &intake.Service{Assistant: fake, Validator: newValidator(t), RateLimitPerHour: 100, Timeout: time.Second}
	if _, err := svc.Draft(context.Background(), domain.UserID("user"), input("")); !errors.Is(err, ports.ErrInvalidInput) {
		t.Errorf("empty message err = %v", err)
	}
	practice := domain.PracticeID("11111111111111111111111111111111")
	bad := domain.IntakeDraftProposal{Draft: domain.CallCard{
		Reason: "Synthetic", Target: domain.CallCardTarget{Mode: domain.TargetSpecificPractice, PracticeID: &practice},
	}}
	fake.Proposal = &bad
	if _, err := svc.Draft(context.Background(), domain.UserID("user"), input("Synthetic")); !errors.Is(err, ports.ErrAssistantInvalidResponse) {
		t.Errorf("practice-id proposal err = %v", err)
	}
	fake.Proposal = nil
	fake.Err = errors.New("provider body with sensitive text")
	if _, err := svc.Draft(context.Background(), domain.UserID("user"), input("Synthetic")); !errors.Is(err, ports.ErrAssistantUnavailable) {
		t.Errorf("provider error err = %v", err)
	}
	off := &intake.Service{Validator: newValidator(t)}
	if _, err := off.Draft(context.Background(), domain.UserID("user"), input("Synthetic")); !errors.Is(err, ports.ErrAssistantUnavailable) {
		t.Errorf("off err = %v", err)
	}
}

type blockingAssistant struct{}

func (blockingAssistant) Draft(ctx context.Context, _ domain.IntakeDraftInput) (domain.IntakeDraftProposal, error) {
	<-ctx.Done()
	return domain.IntakeDraftProposal{}, ctx.Err()
}

func TestTimeoutReturnsSafeUnavailable(t *testing.T) {
	svc := &intake.Service{Assistant: blockingAssistant{}, Validator: newValidator(t), RateLimitPerHour: 10, Timeout: 10 * time.Millisecond}
	if _, err := svc.Draft(context.Background(), domain.UserID("user"), input("Synthetic")); !errors.Is(err, ports.ErrAssistantUnavailable) {
		t.Errorf("timeout err = %v", err)
	}
}

type gatedAssistant struct {
	started chan struct{}
	release chan struct{}
}

func (g *gatedAssistant) Draft(ctx context.Context, _ domain.IntakeDraftInput) (domain.IntakeDraftProposal, error) {
	select {
	case g.started <- struct{}{}:
	default:
	}
	select {
	case <-g.release:
		return domain.IntakeDraftProposal{}, nil
	case <-ctx.Done():
		return domain.IntakeDraftProposal{}, ctx.Err()
	}
}

func TestMaxConcurrentIsBoundedWithSafeError(t *testing.T) {
	assistant := &gatedAssistant{started: make(chan struct{}, 1), release: make(chan struct{})}
	svc := &intake.Service{
		Assistant: assistant, Validator: newValidator(t),
		RateLimitPerHour: 100, MaxConcurrent: 1, Timeout: 2 * time.Second,
	}
	done := make(chan error, 1)
	go func() {
		_, err := svc.Draft(context.Background(), domain.UserID("user-one"), input("Synthetic first"))
		done <- err
	}()
	select {
	case <-assistant.started:
	case <-time.After(time.Second):
		t.Fatal("first provider call did not start")
	}
	// The second provider call must not queue or hang: it gets the safe rate-limit state.
	startedAt := time.Now()
	if _, err := svc.Draft(context.Background(), domain.UserID("user-two"), input("Synthetic second")); !errors.Is(err, ports.ErrRateLimited) {
		t.Errorf("second concurrent call err = %v, want rate limited", err)
	}
	if elapsed := time.Since(startedAt); elapsed > time.Second {
		t.Errorf("concurrency rejection blocked for %v", elapsed)
	}
	close(assistant.release)
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("first call err = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("first call did not finish after release")
	}
}
