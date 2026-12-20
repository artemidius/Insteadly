package credits

import (
	"context"
	"errors"
	"testing"
	"time"

	cataloguelive "github.com/artemidius/insteadly/internal/adapters/catalogue/live"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/catalogue"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func temporaryLiveSource(t *testing.T) ports.CatalogueSource {
	t.Helper()
	source, err := cataloguelive.New(cataloguelive.Config{
		Prices: map[string]string{
			"calls-5": "price_live_5_synthetic", "calls-10": "price_live_10_synthetic",
			"calls-20": "price_live_20_synthetic",
		},
		TaxTreatment: domain.TaxTreatmentExclusive,
	})
	if err != nil {
		t.Fatal(err)
	}
	return source
}

func TestTemporaryCheckoutPacksAndCheckoutUseOnlyScopedResolver(t *testing.T) {
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	store, err := local.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	payments := &fakePackPayments{sessions: map[domain.PurchaseID]string{}}
	svc := &Service{
		Store: store, Catalogue: temporaryLiveSource(t), Payments: payments,
		Requests: &fakeRequests{requests: map[domain.CallRequestID]domain.CallRequest{}},
		Mode:     domain.PaymentModeLive, TaxDisplay: "Approved synthetic live tax display",
		TemporaryCheckout: true, PreCallNotice: "Synthetic owner-approved pre-call notice",
		Now: func() time.Time { return now },
	}
	ctx := context.Background()
	user := domain.UserID("11111111111111111111111111111111")

	packs, err := svc.Packs(ctx, "at-vienna")
	if err != nil {
		t.Fatalf("temporary Packs: %v", err)
	}
	if !packs.CheckoutAvailable || len(packs.Packs) != 3 || packs.PreCallNotice == "" || packs.TaxDisplay == "" {
		t.Fatalf("temporary packs = %+v", packs)
	}
	if _, err := svc.Packs(ctx, "de-berlin"); !errors.Is(err, catalogue.ErrMarketUnavailable) {
		t.Fatalf("another market accepted: %v", err)
	}
	if _, err := svc.Checkout(ctx, CheckoutInput{UserID: user, OfferID: "calls-5", MarketID: "de-berlin", IdempotencyKey: "scope-other-market"}); !errors.Is(err, ports.ErrNotPurchasable) {
		t.Fatalf("checkout for another market err = %v", err)
	}
	if _, err := svc.Checkout(ctx, CheckoutInput{UserID: user, OfferID: "calls-50", MarketID: "at-vienna", IdempotencyKey: "scope-other-offer"}); !errors.Is(err, ports.ErrNotPurchasable) {
		t.Fatalf("checkout for another offer err = %v", err)
	}
	checkout, err := svc.Checkout(ctx, CheckoutInput{UserID: user, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: "scope-at-vienna"})
	if err != nil {
		t.Fatalf("scoped checkout: %v", err)
	}
	purchase, err := svc.Purchase(ctx, user, checkout.PurchaseID)
	if err != nil {
		t.Fatal(err)
	}
	if purchase.MarketID != "at-vienna" || purchase.OfferID != "calls-5" || purchase.Mode != domain.PaymentModeLive ||
		purchase.Credits != 5 || purchase.PriceMinor != 399 || purchase.ValidityMonths != 1 {
		t.Fatalf("purchase = %+v", purchase)
	}

	withoutNotice := *svc
	withoutNotice.PreCallNotice = ""
	if _, err := withoutNotice.Packs(ctx, "at-vienna"); !errors.Is(err, ports.ErrPaymentsUnavailable) {
		t.Fatalf("temporary checkout without a pre-call notice err = %v", err)
	}
	if _, err := withoutNotice.Checkout(ctx, CheckoutInput{UserID: user, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: "no-notice"}); !errors.Is(err, ports.ErrPaymentsUnavailable) {
		t.Fatalf("temporary checkout without a pre-call notice was accepted: %v", err)
	}

	normal := *svc
	normal.TemporaryCheckout = false
	if _, err := normal.Packs(ctx, "at-vienna"); !errors.Is(err, catalogue.ErrMarketUnavailable) {
		t.Fatalf("normal resolver accepted disabled at-vienna: %v", err)
	}
	if _, err := normal.Checkout(ctx, CheckoutInput{UserID: user, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: "normal-at-vienna"}); !errors.Is(err, ports.ErrNotPurchasable) {
		t.Fatalf("normal checkout accepted disabled at-vienna: %v", err)
	}
}
