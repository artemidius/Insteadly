package credits

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type restrictionReader struct {
	found bool
}

func (r restrictionReader) FindActiveAccountRestriction(_ context.Context, _ domain.UserID, _ string, _ time.Time) (domain.AccountRestriction, bool, error) {
	return domain.AccountRestriction{Scope: "checkout"}, r.found, nil
}

type nilCreditStore struct{ ports.CreditStore }
type nilPackPayments struct{ ports.CallPackPayments }

func TestCheckoutHonorsAuditedCheckoutRestriction(t *testing.T) {
	svc := &Service{
		Mode: domain.PaymentModeTest, Payments: nilPackPayments{}, Store: nilCreditStore{},
		Restrictions: restrictionReader{found: true},
	}
	_, err := svc.Checkout(context.Background(), CheckoutInput{
		UserID: "user-1", OfferID: "pack", MarketID: "at-vienna", IdempotencyKey: "key",
	})
	if !errors.Is(err, ports.ErrAccountRestricted) {
		t.Fatalf("err = %v, want account restricted", err)
	}
	svc.Restrictions = restrictionReader{found: false}
	if _, err := svc.Checkout(context.Background(), CheckoutInput{
		UserID: "user-1", OfferID: "pack", MarketID: "at-vienna", IdempotencyKey: "key",
	}); errors.Is(err, ports.ErrAccountRestricted) {
		t.Fatalf("inactive restriction still blocked: %v", err)
	}
}
