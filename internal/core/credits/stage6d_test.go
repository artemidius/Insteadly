package credits

import (
	"context"
	"errors"
	"testing"
	"time"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	"github.com/artemidius/insteadly/internal/adapters/catalogue/paymenttest"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/catalogue"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func newCatalogueFixture(t *testing.T, source ports.CatalogueSource) *fixture {
	t.Helper()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	store, err := local.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	requests := &fakeRequests{requests: map[domain.CallRequestID]domain.CallRequest{}}
	payments := &fakePackPayments{sessions: map[domain.PurchaseID]string{}}
	svc := &Service{
		Store: store, Catalogue: source, Payments: payments, Requests: requests,
		Mode: domain.PaymentModeTest, Now: func() time.Time { return now },
	}
	return &fixture{svc: svc, store: store, requests: requests, payments: payments, now: &now,
		user:  domain.UserID("11111111111111111111111111111111"),
		other: domain.UserID("22222222222222222222222222222222"),
	}
}

func TestPaymentTestCatalogueHappyPathOwnerProjectionAndReceipt(t *testing.T) {
	source, err := paymenttest.New()
	if err != nil {
		t.Fatal(err)
	}
	f := newCatalogueFixture(t, source)
	ctx := context.Background()

	packs, err := f.svc.Packs(ctx, "at-vienna")
	if err != nil {
		t.Fatal(err)
	}
	if !packs.TestMode || !packs.CheckoutAvailable || len(packs.Packs) != 3 {
		t.Fatalf("packs = %+v", packs)
	}
	for _, pack := range packs.Packs {
		if pack.TaxTreatment != string(domain.TaxTreatmentInclusive) {
			t.Errorf("offer %s tax treatment = %q", pack.OfferID, pack.TaxTreatment)
		}
	}

	purchase := f.checkout(t, "payment-test-1")
	if purchase.Status != domain.PurchaseCheckoutPending || purchase.Credits != 5 ||
		purchase.PriceMinor != 399 || purchase.ValidityMonths != 1 || purchase.MarketID != "at-vienna" {
		t.Fatalf("purchase snapshot = %+v", purchase)
	}
	if err := f.svc.ApplyPaymentEvent(ctx, paidEvent(purchase)); err != nil {
		t.Fatal(err)
	}
	paid, err := f.svc.Purchase(ctx, f.user, purchase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if paid.Status != domain.PurchasePaid || paid.StripeReceiptURL == "" || paid.PaidAt == nil ||
		paid.Credits != 5 || paid.ValidityMonths != 1 {
		t.Fatalf("paid purchase = %+v", paid)
	}
	history, err := f.svc.Purchases(ctx, f.user)
	if err != nil {
		t.Fatal(err)
	}
	if len(history) != 1 || history[0].ID != purchase.ID || history[0].StripeReceiptURL != paid.StripeReceiptURL {
		t.Fatalf("owner purchase history = %+v", history)
	}
	if _, err := f.svc.Purchase(ctx, f.other, purchase.ID); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("other owner purchase err = %v", err)
	}
	balance := balanceFor(t, f.svc, f.user)
	if len(balance.Lots) != 1 || balance.Available != 5 || balance.Lots[0].State != "active" {
		t.Fatalf("balance = %+v", balance)
	}
	if _, ok := marketCallLanguages(t, source); !ok {
		t.Error("payment-test source did not report only certified call language de")
	}
}

func marketCallLanguages(t *testing.T, source ports.CatalogueSource) ([]string, bool) {
	t.Helper()
	snapshot, err := source.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, market := range snapshot.Markets {
		if market.ID == "at-vienna" && len(market.CallLanguages) == 1 && market.CallLanguages[0] == "de" {
			return market.CallLanguages, true
		}
	}
	return nil, false
}

func TestShippingCatalogueRefusesPurchaseAndReportsNoCheckout(t *testing.T) {
	source, err := catalogueembedded.New()
	if err != nil {
		t.Fatal(err)
	}
	f := newCatalogueFixture(t, source)
	ctx := context.Background()

	packs, err := f.svc.Packs(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if !packs.TestMode || packs.CheckoutAvailable || len(packs.Packs) != 3 {
		t.Fatalf("shipping packs = %+v", packs)
	}
	for _, pack := range packs.Packs {
		if pack.TaxTreatment != string(domain.TaxTreatmentPending) {
			t.Errorf("shipping offer %s tax treatment = %q", pack.OfferID, pack.TaxTreatment)
		}
	}
	if _, err := f.svc.Packs(ctx, "at-vienna"); !errors.Is(err, catalogue.ErrMarketUnavailable) {
		t.Errorf("shipping disabled market packs err = %v", err)
	}
	_, err = f.svc.Checkout(ctx, CheckoutInput{
		UserID: f.user, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: "shipping-refused",
	})
	if !errors.Is(err, ports.ErrNotPurchasable) {
		t.Errorf("shipping checkout err = %v, want ErrNotPurchasable", err)
	}
}

func TestChargeSucceededAddsReceiptAndTaxWithoutSecondGrant(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	purchase := f.checkout(t, "charge-metadata")
	event := paidEvent(purchase)
	event.ReceiptURL = ""
	event.AmountSubtotalMinor = nil
	event.AmountTaxMinor = nil
	if err := f.svc.ApplyPaymentEvent(ctx, event); err != nil {
		t.Fatal(err)
	}
	before, err := f.svc.Purchase(ctx, f.user, purchase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if before.Status != domain.PurchasePaid || before.StripeReceiptURL != "" ||
		before.AmountTaxMinor != nil || before.AmountSubtotalMinor != nil {
		t.Fatalf("paid before charge metadata = %+v", before)
	}

	subtotal := purchase.PriceMinor - 30
	tax := int64(30)
	total := purchase.PriceMinor
	charge := domain.PackPaymentEvent{
		EventID: "evt_charge_metadata", Type: "charge.succeeded",
		PurchaseID: &purchase.ID, PaymentIntentID: before.StripePaymentIntentID,
		Currency: purchase.Currency, Paid: true, PaymentStatus: "paid",
		AmountSubtotalMinor: &subtotal, AmountTaxMinor: &tax, AmountTotalMinor: &total,
		ReceiptURL: "https://receipt.stripe.test/charge-" + string(purchase.ID),
		OccurredAt: *f.now,
	}
	if err := f.svc.ApplyPaymentEvent(ctx, charge); err != nil {
		t.Fatal(err)
	}
	after, err := f.svc.Purchase(ctx, f.user, purchase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != domain.PurchasePaid || after.StripeReceiptURL != charge.ReceiptURL ||
		after.AmountSubtotalMinor == nil || *after.AmountSubtotalMinor != subtotal ||
		after.AmountTaxMinor == nil || *after.AmountTaxMinor != tax ||
		after.AmountTotalMinor == nil || *after.AmountTotalMinor != total {
		t.Fatalf("purchase after charge metadata = %+v", after)
	}
	balance := balanceFor(t, f.svc, f.user)
	if balance.Available != purchase.Credits || len(balance.Lots) != 1 {
		t.Fatalf("charge metadata granted again: %+v", balance)
	}
	entries, _, err := f.svc.Ledger(ctx, f.user, 100, "")
	if err != nil {
		t.Fatal(err)
	}
	grants := 0
	for _, entry := range entries {
		if entry.Kind == domain.CreditGrant {
			grants++
		}
	}
	if grants != 1 {
		t.Fatalf("grant entries = %d, want 1", grants)
	}
}
