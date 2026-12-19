package credits

import (
	"context"
	"errors"
	"testing"
	"time"

	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type modeFixture struct {
	store    *local.Store
	requests *fakeRequests
	payments *fakePackPayments
	now      *time.Time
	user     domain.UserID
}

func newModeFixture(t *testing.T, now time.Time) *modeFixture {
	t.Helper()
	store, err := local.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &modeFixture{
		store: store, requests: &fakeRequests{requests: map[domain.CallRequestID]domain.CallRequest{}},
		payments: &fakePackPayments{sessions: map[domain.PurchaseID]string{}},
		now:      &now, user: domain.UserID("11111111111111111111111111111111"),
	}
}

func (f *modeFixture) service(t *testing.T, mode domain.PaymentMode) *Service {
	t.Helper()
	cat, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	return &Service{
		Store: f.store, Catalogue: cat, Payments: f.payments, Requests: f.requests,
		Mode: mode, TaxDisplay: "Approved synthetic live tax display",
		Now: func() time.Time { return *f.now },
	}
}

func TestPurchaseModeStampedAndOwnerReadsIsolated(t *testing.T) {
	f := newModeFixture(t, time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC))
	ctx := context.Background()
	testSvc := f.service(t, domain.PaymentModeTest)
	liveSvc := f.service(t, domain.PaymentModeLive)

	packs, err := testSvc.Packs(ctx, "at-vienna")
	if err != nil {
		t.Fatal(err)
	}
	if !packs.TestMode || packs.TaxDisplay != "" {
		t.Fatalf("test packs = %+v", packs)
	}
	livePacks, err := liveSvc.Packs(ctx, "at-vienna")
	if err != nil {
		t.Fatal(err)
	}
	if livePacks.TestMode || livePacks.TaxDisplay == "" {
		t.Fatalf("live packs = %+v", livePacks)
	}

	testCheckout, err := testSvc.Checkout(ctx, CheckoutInput{UserID: f.user, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: "mode-test"})
	if err != nil {
		t.Fatal(err)
	}
	testPurchase, err := testSvc.Purchase(ctx, f.user, testCheckout.PurchaseID)
	if err != nil {
		t.Fatal(err)
	}
	if testPurchase.Mode != domain.PaymentModeTest {
		t.Fatalf("test purchase mode = %q", testPurchase.Mode)
	}
	liveCheckout, err := liveSvc.Checkout(ctx, CheckoutInput{UserID: f.user, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: "mode-live"})
	if err != nil {
		t.Fatal(err)
	}
	livePurchase, err := liveSvc.Purchase(ctx, f.user, liveCheckout.PurchaseID)
	if err != nil {
		t.Fatal(err)
	}
	if livePurchase.Mode != domain.PaymentModeLive {
		t.Fatalf("live purchase mode = %q", livePurchase.Mode)
	}
	testList, err := testSvc.Purchases(ctx, f.user)
	if err != nil {
		t.Fatal(err)
	}
	if len(testList) != 1 || testList[0].ID != testPurchase.ID {
		t.Fatalf("test owner purchases = %+v", testList)
	}
	liveList, err := liveSvc.Purchases(ctx, f.user)
	if err != nil {
		t.Fatal(err)
	}
	if len(liveList) != 1 || liveList[0].ID != livePurchase.ID {
		t.Fatalf("live owner purchases = %+v", liveList)
	}
	if _, err := liveSvc.Purchase(ctx, f.user, testPurchase.ID); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("live read of test purchase err = %v", err)
	}
	if _, err := testSvc.Purchase(ctx, f.user, livePurchase.ID); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("test read of live purchase err = %v", err)
	}
}

func TestCrossModeEventsNeverMutatePurchases(t *testing.T) {
	f := newModeFixture(t, time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC))
	ctx := context.Background()
	testSvc := f.service(t, domain.PaymentModeTest)
	liveSvc := f.service(t, domain.PaymentModeLive)
	checkout, err := testSvc.Checkout(ctx, CheckoutInput{UserID: f.user, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: "cross-mode"})
	if err != nil {
		t.Fatal(err)
	}
	purchase, err := testSvc.Purchase(ctx, f.user, checkout.PurchaseID)
	if err != nil {
		t.Fatal(err)
	}
	subtotal, total := purchase.PriceMinor, purchase.PriceMinor
	tax := int64(0)
	ev := domain.PackPaymentEvent{
		EventID: "evt_cross_mode", Type: "checkout.session.completed", PurchaseID: &purchase.ID,
		SessionID: purchase.StripeCheckoutSessionID, PaymentIntentID: "pi_cross_mode", Paid: true,
		PaymentStatus: "paid", AmountSubtotalMinor: &subtotal, AmountTaxMinor: &tax,
		AmountTotalMinor: &total, Currency: "EUR", OccurredAt: *f.now,
	}
	if err := liveSvc.ApplyPaymentEvent(ctx, ev); err != nil {
		t.Fatal(err)
	}
	after, err := testSvc.Purchase(ctx, f.user, purchase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != domain.PurchaseCheckoutPending {
		t.Fatalf("live event mutated a test purchase: %+v", after)
	}
	if err := testSvc.ApplyPaymentEvent(ctx, ev); err != nil {
		t.Fatal(err)
	}
	paid, err := testSvc.Purchase(ctx, f.user, purchase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if paid.Status != domain.PurchasePaid {
		t.Fatalf("test event did not apply: %+v", paid)
	}
	// A test-mode event for a live purchase is likewise ignored.
	liveCheckout, err := liveSvc.Checkout(ctx, CheckoutInput{UserID: f.user, OfferID: "calls-10", MarketID: "at-vienna", IdempotencyKey: "cross-live"})
	if err != nil {
		t.Fatal(err)
	}
	livePurchase, err := liveSvc.Purchase(ctx, f.user, liveCheckout.PurchaseID)
	if err != nil {
		t.Fatal(err)
	}
	liveEv := ev
	liveEv.EventID = "evt_cross_live"
	liveEv.PurchaseID = &livePurchase.ID
	liveEv.SessionID = livePurchase.StripeCheckoutSessionID
	liveEv.PaymentIntentID = "pi_cross_live"
	liveEv.AmountSubtotalMinor = &livePurchase.PriceMinor
	liveEv.AmountTotalMinor = &livePurchase.PriceMinor
	if err := testSvc.ApplyPaymentEvent(ctx, liveEv); err != nil {
		t.Fatal(err)
	}
	afterLive, err := liveSvc.Purchase(ctx, f.user, livePurchase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if afterLive.Status != domain.PurchaseCheckoutPending {
		t.Fatalf("test event mutated a live purchase: %+v", afterLive)
	}
}

func TestValidateLiveStoreRefusesTestPurchases(t *testing.T) {
	f := newModeFixture(t, time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC))
	ctx := context.Background()
	testSvc := f.service(t, domain.PaymentModeTest)
	if _, err := testSvc.Checkout(ctx, CheckoutInput{UserID: f.user, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: "live-guard-test"}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateLiveStore(ctx, f.store); err == nil {
		t.Fatal("live store guard accepted a store with a test purchase")
	}

	clean := newModeFixture(t, time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC))
	liveSvc := clean.service(t, domain.PaymentModeLive)
	if _, err := liveSvc.Checkout(ctx, CheckoutInput{UserID: clean.user, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: "live-guard-live"}); err != nil {
		t.Fatal(err)
	}
	if err := ValidateLiveStore(ctx, clean.store); err != nil {
		t.Fatalf("live store guard refused live purchases: %v", err)
	}
}
