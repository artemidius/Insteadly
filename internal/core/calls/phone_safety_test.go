package calls

import (
	"context"
	"testing"
	"time"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type noCallConsent struct{}

func (noCallConsent) RequiredCallConsentDocuments(context.Context, string) ([]domain.LegalDocumentVersion, error) {
	return nil, nil
}

type noCallResolver struct{}

func (noCallResolver) ResolveCallCandidates(context.Context, domain.CallCardTarget, string, string,
	[]domain.PracticeID, int) ([]domain.Practice, error) {
	return nil, nil
}

func (noCallResolver) ResolveCallPractice(context.Context, string, domain.PracticeID, string) (domain.Practice, error) {
	return domain.Practice{}, ports.ErrNotFound
}

// TestDialingGateRejectsTestVerifiedPhone proves the test-only marker never authorizes a
// real call: the runner still requires the provider-owned PhoneVerified state.
func TestDialingGateRejectsTestVerifiedPhone(t *testing.T) {
	store, err := local.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	catalogue, err := catalogueembedded.New()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	user, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "uid-call-safety", Email: "call-safety@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetTestPhoneVerified(ctx, user.ID, "+99900000002",
		time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	svc := &Service{
		Users: store, Cards: store, Consent: noCallConsent{},
		Catalogue: catalogue, Resolver: noCallResolver{},
	}
	req := domain.CallRequest{UserID: user.ID, MarketID: "at-vienna", CallLanguage: "en"}
	_, failure, transient := svc.dialingGate(ctx, req, domain.CallCard{})
	if failure != "phone_verification_required" || transient {
		t.Fatalf("test-verified phone reached the dialing gate: failure=%q transient=%v", failure, transient)
	}
	// The explicit demo allowance lets the marker pass only the phone check; the next
	// real gate (consent/market) still applies.
	svc.AllowTestPhone = true
	_, failure, _ = svc.dialingGate(ctx, req, domain.CallCard{})
	if failure == "phone_verification_required" {
		t.Fatal("demo allowance did not accept the test marker")
	}
}
