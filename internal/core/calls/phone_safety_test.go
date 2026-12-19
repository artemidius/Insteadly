package calls

import (
	"context"
	"testing"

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

// TestDialingGateRequiresVerifiedProviderPhone proves the call scheduler requires the
// provider-owned PhoneVerified state; there is no product test marker.
func TestDialingGateRequiresVerifiedProviderPhone(t *testing.T) {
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
	svc := &Service{
		Users: store, Cards: store, Consent: noCallConsent{},
		Catalogue: catalogue, Resolver: noCallResolver{},
	}
	req := domain.CallRequest{UserID: user.ID, MarketID: "at-vienna", CallLanguage: "en"}
	_, failure, transient := svc.dialingGate(ctx, req, domain.CallCard{})
	if failure != "phone_verification_required" || transient {
		t.Fatalf("unverified phone reached the dialing gate: failure=%q transient=%v", failure, transient)
	}
	verified, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "uid-call-safety", Email: "call-safety@example.test", EmailVerified: true,
		PhoneNumber: "+99900000000", PhoneVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !verified.PhoneVerified {
		t.Fatalf("provider phone was not recorded verified: %+v", verified)
	}
	_, failure, _ = svc.dialingGate(ctx, req, domain.CallCard{})
	if failure == "phone_verification_required" {
		t.Fatal("provider-verified phone did not pass the phone gate")
	}
}
