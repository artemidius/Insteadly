package credits

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/metrics"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/validity"
)

type fakePackPayments struct {
	mu       sync.Mutex
	sessions map[domain.PurchaseID]string
}

func (f *fakePackPayments) CreatePackCheckout(_ context.Context, in domain.PackCheckoutInput) (domain.PackCheckoutSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sessions == nil {
		f.sessions = map[domain.PurchaseID]string{}
	}
	session := f.sessions[in.Purchase.ID]
	if session == "" {
		session = "cs_test_" + string(in.Purchase.ID)
		f.sessions[in.Purchase.ID] = session
	}
	return domain.PackCheckoutSession{URL: "https://checkout.stripe.test/" + session, SessionID: session}, nil
}

func (f *fakePackPayments) RetrievePackCheckout(_ context.Context, purchase domain.Purchase) (domain.PackCheckoutSession, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	session := f.sessions[purchase.ID]
	if session == "" {
		return domain.PackCheckoutSession{}, fmt.Errorf("no session")
	}
	return domain.PackCheckoutSession{URL: "https://checkout.stripe.test/" + session, SessionID: session}, nil
}

func (f *fakePackPayments) HandleWebhook(context.Context, []byte, string) (domain.PackPaymentEvent, bool, error) {
	return domain.PackPaymentEvent{}, false, nil
}

type fakeRequests struct {
	requests map[domain.CallRequestID]domain.CallRequest
}

func (f *fakeRequests) CreateCallCard(context.Context, domain.CallCard) (domain.CallCard, error) {
	return domain.CallCard{}, errors.New("unused")
}
func (f *fakeRequests) GetCallCard(context.Context, domain.UserID, domain.CallCardID) (domain.CallCard, error) {
	return domain.CallCard{}, errors.New("unused")
}
func (f *fakeRequests) ListCallCards(context.Context, domain.UserID) ([]domain.CallCard, error) {
	return nil, errors.New("unused")
}
func (f *fakeRequests) UpdateCallCard(context.Context, domain.UserID, domain.CallCardID, int, func(*domain.CallCard) error) (domain.CallCard, error) {
	return domain.CallCard{}, errors.New("unused")
}
func (f *fakeRequests) ConfirmCallCard(context.Context, domain.UserID, domain.CallCardID, int, []domain.LegalAcceptance, time.Time, time.Time, func(domain.CallCard) (domain.CallRequest, error)) (domain.CallRequest, domain.CallCard, error) {
	return domain.CallRequest{}, domain.CallCard{}, errors.New("unused")
}
func (f *fakeRequests) GetCallRequest(_ context.Context, userID domain.UserID, id domain.CallRequestID) (domain.CallRequest, error) {
	req, ok := f.requests[id]
	if !ok || req.UserID != userID {
		return domain.CallRequest{}, ports.ErrNotFound
	}
	return req, nil
}
func (f *fakeRequests) ListCallRequests(context.Context, domain.UserID) ([]domain.CallRequest, error) {
	return nil, errors.New("unused")
}

type fakeReconciler struct {
	inspection domain.PackPaymentInspection
	err        error
}

func (f *fakeReconciler) InspectPackPayment(context.Context, domain.Purchase) (domain.PackPaymentInspection, error) {
	return f.inspection, f.err
}

type fixture struct {
	svc      *Service
	store    *local.Store
	requests *fakeRequests
	payments *fakePackPayments
	now      *time.Time
	user     domain.UserID
	other    domain.UserID
}

func newFixture(t *testing.T, market string) *fixture {
	t.Helper()
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	store, err := local.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cat, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	requests := &fakeRequests{requests: map[domain.CallRequestID]domain.CallRequest{}}
	payments := &fakePackPayments{sessions: map[domain.PurchaseID]string{}}
	svc := &Service{
		Store: store, Catalogue: cat, Payments: payments, Requests: requests,
		Mode: domain.PaymentModeTest, Now: func() time.Time { return now },
	}
	return &fixture{svc: svc, store: store, requests: requests, payments: payments, now: &now,
		user:  domain.UserID("11111111111111111111111111111111"),
		other: domain.UserID("22222222222222222222222222222222"),
	}
}

func (f *fixture) advance(d time.Duration) { *f.now = f.now.Add(d) }

func (f *fixture) checkout(t *testing.T, key string) domain.Purchase {
	t.Helper()
	res, err := f.svc.Checkout(context.Background(), CheckoutInput{
		UserID: f.user, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: key,
	})
	if err != nil {
		t.Fatalf("Checkout: %v", err)
	}
	purchase, err := f.svc.Purchase(context.Background(), f.user, res.PurchaseID)
	if err != nil {
		t.Fatal(err)
	}
	return purchase
}

func paidEvent(p domain.Purchase) domain.PackPaymentEvent {
	subtotal := p.PriceMinor
	tax := int64(0)
	total := p.PriceMinor
	return domain.PackPaymentEvent{
		EventID: "evt_paid_" + string(p.ID), Type: "checkout.session.completed",
		PurchaseID: &p.ID, SessionID: p.StripeCheckoutSessionID, PaymentIntentID: "pi_test_" + string(p.ID),
		Paid: true, PaymentStatus: "paid", AmountSubtotalMinor: &subtotal, AmountTaxMinor: &tax,
		AmountTotalMinor: &total, Currency: p.Currency,
		ReceiptURL: "https://receipt.stripe.test/" + string(p.ID), InvoiceID: "in_test_1",
		OccurredAt: p.CreatedAt.Add(5 * time.Minute),
	}
}

func (f *fixture) paidPurchase(t *testing.T, key string) domain.Purchase {
	t.Helper()
	purchase := f.checkout(t, key)
	if err := f.svc.ApplyPaymentEvent(context.Background(), paidEvent(purchase)); err != nil {
		t.Fatalf("ApplyPaymentEvent: %v", err)
	}
	paid, err := f.svc.Purchase(context.Background(), f.user, purchase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if paid.Status != domain.PurchasePaid {
		t.Fatalf("purchase status = %s, want paid", paid.Status)
	}
	return paid
}

func (f *fixture) addRequest(id string, market string) domain.CallRequestID {
	reqID := domain.CallRequestID(id)
	f.requests.requests[reqID] = domain.CallRequest{
		ID: reqID, UserID: f.user, MarketID: market, Status: "confirmed",
	}
	return reqID
}

func (f *fixture) reserve(t *testing.T, key, requestID string) domain.CreditReservation {
	t.Helper()
	res, err := f.svc.Reserve(context.Background(), ReserveInput{
		UserID: f.user, RequestID: domain.CallRequestID(requestID), Actor: "test", Reason: "test", IdempotencyKey: key,
	})
	if err != nil {
		t.Fatalf("Reserve: %v", err)
	}
	return res
}

func balanceFor(t *testing.T, svc *Service, user domain.UserID) domain.CreditBalance {
	t.Helper()
	balance, err := svc.Balance(context.Background(), user)
	if err != nil {
		t.Fatalf("Balance: %v", err)
	}
	return balance
}

func TestPacksAndCheckoutGate(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	packs, err := f.svc.Packs(ctx, "at-vienna")
	if err != nil {
		t.Fatalf("Packs: %v", err)
	}
	if !packs.TestMode || !packs.CheckoutAvailable || len(packs.Packs) != 3 {
		t.Fatalf("packs = %+v", packs)
	}
	for _, p := range packs.Packs {
		if p.OfferID == "" || p.PriceMinor <= 0 || p.Version == "" {
			t.Errorf("pack projection incomplete: %+v", p)
		}
	}
	// Disabled mode and unknown market fail closed.
	disabled := *f.svc
	disabled.Mode = domain.PaymentModeDisabled
	if _, err := disabled.Packs(ctx, "at-vienna"); !errors.Is(err, ports.ErrPaymentsUnavailable) {
		t.Errorf("disabled Packs err = %v", err)
	}
	if _, err := disabled.Checkout(ctx, CheckoutInput{UserID: f.user, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: "k"}); !errors.Is(err, ports.ErrPaymentsUnavailable) {
		t.Errorf("disabled Checkout err = %v", err)
	}
	if _, err := f.svc.Packs(ctx, "unknown"); err == nil {
		t.Error("unknown market succeeded")
	}
	if _, err := f.svc.Checkout(ctx, CheckoutInput{UserID: f.user, OfferID: "unknown", MarketID: "at-vienna", IdempotencyKey: "x"}); !errors.Is(err, ports.ErrNotPurchasable) {
		t.Errorf("unknown offer err = %v", err)
	}
}

func TestCheckoutIdempotencySnapshotAndConflict(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	first, err := f.svc.Checkout(ctx, CheckoutInput{UserID: f.user, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: "key-1"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.svc.Checkout(ctx, CheckoutInput{UserID: f.user, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: "key-1"})
	if err != nil {
		t.Fatal(err)
	}
	if first.PurchaseID != second.PurchaseID || first.URL == "" {
		t.Fatalf("idempotent checkout = %+v / %+v", first, second)
	}
	if _, err := f.svc.Checkout(ctx, CheckoutInput{UserID: f.user, OfferID: "calls-10", MarketID: "at-vienna", IdempotencyKey: "key-1"}); !errors.Is(err, ports.ErrConflict) {
		t.Errorf("reused key different offer err = %v", err)
	}
	purchase, err := f.svc.Purchase(ctx, f.user, first.PurchaseID)
	if err != nil {
		t.Fatal(err)
	}
	if purchase.Credits != 5 || purchase.PriceMinor != 399 || purchase.MarketTimezone != "Europe/Vienna" ||
		purchase.Status != domain.PurchaseCheckoutPending || purchase.StripeCheckoutSessionID == "" {
		t.Errorf("purchase snapshot = %+v", purchase)
	}
	if _, err := f.svc.Purchase(ctx, f.other, first.PurchaseID); !errors.Is(err, ports.ErrNotFound) {
		t.Errorf("cross-user purchase err = %v", err)
	}
}

func TestPaidEventGrantsOneLotAndReplayIsIdempotent(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	purchase := f.checkout(t, "paid-1")
	event := paidEvent(purchase)
	if err := f.svc.ApplyPaymentEvent(ctx, event); err != nil {
		t.Fatal(err)
	}
	paid, err := f.svc.Purchase(ctx, f.user, purchase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if paid.Status != domain.PurchasePaid || paid.PaidAt == nil || paid.StripeReceiptURL == "" || paid.StripeInvoiceID == "" {
		t.Fatalf("paid purchase = %+v", paid)
	}
	wantExpiry, err := validity.ExpiresAt(event.OccurredAt, "Europe/Vienna", purchase.ValidityMonths)
	if err != nil {
		t.Fatal(err)
	}
	balance := balanceFor(t, f.svc, f.user)
	if len(balance.Lots) != 1 || balance.Available != purchase.Credits || !balance.Lots[0].Lot.ExpiresAt.Equal(wantExpiry) {
		t.Fatalf("balance = %+v, want expiry %s", balance, wantExpiry)
	}
	// Replay the same event id and a different paid event for the same purchase: one lot.
	if err := f.svc.ApplyPaymentEvent(ctx, event); err != nil {
		t.Fatal(err)
	}
	second := event
	second.EventID = "evt_paid_second"
	second.PaymentIntentID = paid.StripePaymentIntentID
	if err := f.svc.ApplyPaymentEvent(ctx, second); err != nil {
		t.Fatal(err)
	}
	balance = balanceFor(t, f.svc, f.user)
	if len(balance.Lots) != 1 || balance.Available != purchase.Credits {
		t.Fatalf("replay granted again: %+v", balance)
	}
	if err := f.store.WithUserLock(ctx, f.user, func(tx ports.CreditTx) error {
		if _, ok, err := tx.FindLotByPurchaseID(purchase.ID); err != nil || !ok {
			return fmt.Errorf("lot missing")
		}
		return nil
	}); err != nil {
		t.Log(err)
	}
}

func TestMismatchNeedsReviewNeverGrants(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	purchase := f.checkout(t, "mismatch-1")
	event := paidEvent(purchase)
	wrongCurrency := "USD"
	event.Currency = wrongCurrency
	if err := f.svc.ApplyPaymentEvent(ctx, event); err != nil {
		t.Fatal(err)
	}
	review, err := f.svc.Purchase(ctx, f.user, purchase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if review.Status != domain.PurchaseNeedsReview {
		t.Fatalf("status = %s, want needs_review", review.Status)
	}
	if balance := balanceFor(t, f.svc, f.user); len(balance.Lots) != 0 || balance.Available != 0 {
		t.Fatalf("mismatch granted credits: %+v", balance)
	}
	// A later correct paid event still does not auto-grant from needs_review.
	correct := paidEvent(purchase)
	correct.EventID = "evt_correct"
	if err := f.svc.ApplyPaymentEvent(ctx, correct); err != nil {
		t.Fatal(err)
	}
	if balance := balanceFor(t, f.svc, f.user); balance.Available != 0 {
		t.Fatalf("needs_review auto-granted: %+v", balance)
	}
	// Amount mismatch too.
	f2 := newFixture(t, "at-vienna")
	p2 := f2.checkout(t, "amount")
	ev := paidEvent(p2)
	wrong := p2.PriceMinor + 1
	ev.AmountTotalMinor = &wrong
	if err := f2.svc.ApplyPaymentEvent(ctx, ev); err != nil {
		t.Fatal(err)
	}
	if got, _ := f2.svc.Purchase(ctx, f2.user, p2.ID); got.Status != domain.PurchaseNeedsReview {
		t.Errorf("amount mismatch status = %s", got.Status)
	}
	if balance := balanceFor(t, f2.svc, f2.user); balance.Available != 0 {
		t.Errorf("amount mismatch granted: %+v", balance)
	}
}

func TestAsyncFailureExpiryAndLatePaidWins(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	purchase := f.checkout(t, "late")
	failed := domain.PackPaymentEvent{EventID: "evt_fail", Type: "checkout.session.async_payment_failed",
		PurchaseID: &purchase.ID, SessionID: purchase.StripeCheckoutSessionID, PaymentStatus: "unpaid", OccurredAt: *f.now}
	if err := f.svc.ApplyPaymentEvent(ctx, failed); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.svc.Purchase(ctx, f.user, purchase.ID); got.Status != domain.PurchasePaymentFailed {
		t.Fatalf("status = %s, want payment_failed", got.Status)
	}
	expired := failed
	expired.EventID = "evt_expired"
	expired.Type = "checkout.session.expired"
	if err := f.svc.ApplyPaymentEvent(ctx, expired); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.svc.Purchase(ctx, f.user, purchase.ID); got.Status != domain.PurchaseExpired {
		t.Fatalf("status = %s, want expired", got.Status)
	}
	paid := paidEvent(purchase)
	if err := f.svc.ApplyPaymentEvent(ctx, paid); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.svc.Purchase(ctx, f.user, purchase.ID); got.Status != domain.PurchasePaid {
		t.Fatalf("late paid status = %s, want paid", got.Status)
	}
	if balance := balanceFor(t, f.svc, f.user); balance.Available != purchase.Credits {
		t.Fatalf("late paid did not grant: %+v", balance)
	}
	// A later expired event cannot move a paid purchase back to expired.
	lateExpired := expired
	lateExpired.EventID = "evt_expired_after_paid"
	if err := f.svc.ApplyPaymentEvent(ctx, lateExpired); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.svc.Purchase(ctx, f.user, purchase.ID); got.Status != domain.PurchasePaid {
		t.Fatalf("paid overwritten by expired: %s", got.Status)
	}
}

func TestPartialAndFullRefundRevokeAvailableOnly(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	purchase := f.paidPurchase(t, "refund")
	request := f.addRequest("request-refund", "at-vienna")
	reservation := f.reserve(t, "reserve-refund", string(request))
	// reserve consumed one; available should be credits-1.
	partialAmount := int64(100)
	partial := domain.PackPaymentEvent{EventID: "evt_partial", Type: "charge.refunded",
		PurchaseID: &purchase.ID, PaymentIntentID: purchase.StripePaymentIntentID,
		Currency: "EUR", AmountTotalMinor: &partialAmount, RefundedAmountMinor: &partialAmount,
		OccurredAt: *f.now}
	if err := f.svc.ApplyPaymentEvent(ctx, partial); err != nil {
		t.Fatal(err)
	}
	got, _ := f.svc.Purchase(ctx, f.user, purchase.ID)
	if got.Status != domain.PurchasePartiallyRefunded || got.RefundedAmountMinor != 100 {
		t.Fatalf("partial refund purchase = %+v", got)
	}
	balance := balanceFor(t, f.svc, f.user)
	if balance.Available != purchase.Credits-1 || balance.Reserved != 1 {
		t.Fatalf("partial refund changed credits: %+v", balance)
	}
	fullAmount := purchase.PriceMinor
	full := domain.PackPaymentEvent{EventID: "evt_full", Type: "charge.refunded",
		PurchaseID: &purchase.ID, PaymentIntentID: purchase.StripePaymentIntentID,
		Currency: "EUR", AmountTotalMinor: &fullAmount, RefundedAmountMinor: &fullAmount,
		OccurredAt: *f.now}
	if err := f.svc.ApplyPaymentEvent(ctx, full); err != nil {
		t.Fatal(err)
	}
	got, _ = f.svc.Purchase(ctx, f.user, purchase.ID)
	if got.Status != domain.PurchaseRefunded || got.RefundedAmountMinor != purchase.PriceMinor {
		t.Fatalf("full refund purchase = %+v", got)
	}
	balance = balanceFor(t, f.svc, f.user)
	if balance.Available != 0 || balance.Reserved != 1 || balance.Lots[0].State != "refunded" {
		t.Fatalf("full refund balance = %+v", balance)
	}
	// A reservation released after refund must not resurrect the credit.
	released, err := f.svc.Release(ctx, ReleaseInput{UserID: f.user, ReservationID: reservation.ID, Actor: "test", Reason: "refund", IdempotencyKey: "release"})
	if err != nil {
		t.Fatal(err)
	}
	if released.State != domain.ReservationReleased {
		t.Fatalf("release state = %s", released.State)
	}
	balance = balanceFor(t, f.svc, f.user)
	if balance.Available != 0 || balance.Reserved != 0 {
		t.Fatalf("release after refund resurrected credits: %+v", balance)
	}
}

func TestChargebackOpenAndLost(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	purchase := f.paidPurchase(t, "chargeback")
	created := domain.PackPaymentEvent{EventID: "evt_cb_created", Type: "charge.dispute.created",
		PurchaseID: &purchase.ID, PaymentIntentID: purchase.StripePaymentIntentID,
		DisputeID: "dp_1", DisputeStatus: "needs_response", AmountTotalMinor: &purchase.PriceMinor,
		Currency: "EUR", OccurredAt: *f.now}
	if err := f.svc.ApplyPaymentEvent(ctx, created); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.svc.Purchase(ctx, f.user, purchase.ID); got.Status != domain.PurchaseChargebackOpen {
		t.Fatalf("chargeback open status = %s", got.Status)
	}
	if balance := balanceFor(t, f.svc, f.user); balance.Available != purchase.Credits {
		t.Fatalf("chargeback open revoked credits: %+v", balance)
	}
	lost := created
	lost.EventID = "evt_cb_lost"
	lost.Type = "charge.dispute.closed"
	lost.DisputeStatus = "lost"
	if err := f.svc.ApplyPaymentEvent(ctx, lost); err != nil {
		t.Fatal(err)
	}
	if got, _ := f.svc.Purchase(ctx, f.user, purchase.ID); got.Status != domain.PurchaseChargebackLost {
		t.Fatalf("chargeback lost status = %s", got.Status)
	}
	if balance := balanceFor(t, f.svc, f.user); balance.Available != 0 || balance.Lots[0].State != "refunded" {
		t.Fatalf("chargeback lost balance = %+v", balance)
	}
}

func TestAdjustAndAdminGrantRules(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	expires := f.now.Add(48 * time.Hour)
	lot, err := f.svc.GrantAdmin(ctx, AdminGrantInput{
		UserID: f.user, Credits: 3, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna",
		ExpiresAt: expires, Actor: "op", Reason: "pilot", IdempotencyKey: "grant-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	again, err := f.svc.GrantAdmin(ctx, AdminGrantInput{
		UserID: f.user, Credits: 3, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna",
		ExpiresAt: expires, Actor: "op", Reason: "pilot", IdempotencyKey: "grant-1",
	})
	if err != nil || again.ID != lot.ID {
		t.Fatalf("idempotent grant = %+v, %v", again, err)
	}
	if balance := balanceFor(t, f.svc, f.user); balance.Available != 3 {
		t.Fatalf("grant balance = %+v", balance)
	}
	adjusted, err := f.svc.Adjust(ctx, AdjustInput{
		UserID: f.user, LotID: lot.ID, Credits: 2, Actor: "op", Reason: "support", IdempotencyKey: "adj-1",
	})
	if err != nil || adjusted.Credits != 2 {
		t.Fatalf("adjust = %+v, %v", adjusted, err)
	}
	if balance := balanceFor(t, f.svc, f.user); balance.Available != 5 {
		t.Fatalf("adjusted balance = %+v", balance)
	}
	if _, err := f.svc.Adjust(ctx, AdjustInput{UserID: f.user, LotID: lot.ID, Credits: -6, Actor: "op", Reason: "bad", IdempotencyKey: "adj-2"}); !errors.Is(err, ports.ErrInsufficientCredits) {
		t.Errorf("negative available adjust err = %v", err)
	}
	// Advance past expiry: adjust and reserve must refuse the dead lot.
	f.advance(72 * time.Hour)
	if _, err := f.svc.Adjust(ctx, AdjustInput{UserID: f.user, LotID: lot.ID, Credits: 1, Actor: "op", Reason: "revive", IdempotencyKey: "adj-3"}); !errors.Is(err, ports.ErrLotNotActive) {
		t.Errorf("revive expired lot err = %v", err)
	}
	balance := balanceFor(t, f.svc, f.user)
	if balance.Available != 0 || balance.Lots[0].State != "expired" {
		t.Fatalf("expired balance = %+v", balance)
	}
	ledger, _, err := f.svc.Ledger(ctx, f.user, 50, "")
	if err != nil {
		t.Fatal(err)
	}
	foundExpire := false
	for _, entry := range ledger {
		if entry.Kind == domain.CreditExpire && entry.Credits == 5 {
			foundExpire = true
		}
	}
	if !foundExpire {
		t.Errorf("expiry sweep did not append expire entry: %+v", ledger)
	}
}

func TestReserveEarliestExpiringConsumeAndRelease(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	earlyExpiry := f.now.Add(24 * time.Hour)
	lateExpiry := f.now.Add(72 * time.Hour)
	early, err := f.svc.GrantAdmin(ctx, AdminGrantInput{UserID: f.user, Credits: 1, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna", ExpiresAt: earlyExpiry, Actor: "op", Reason: "early", IdempotencyKey: "early"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.GrantAdmin(ctx, AdminGrantInput{UserID: f.user, Credits: 2, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna", ExpiresAt: lateExpiry, Actor: "op", Reason: "late", IdempotencyKey: "late"}); err != nil {
		t.Fatal(err)
	}
	request := f.addRequest("request-1", "at-vienna")
	reservation := f.reserve(t, "reserve-early", string(request))
	if reservation.LotID != early.ID {
		t.Errorf("reserved lot = %s, want earliest %s", reservation.LotID, early.ID)
	}
	// Idempotent reserve returns the same reservation.
	same := f.reserve(t, "reserve-early", string(request))
	if same.ID != reservation.ID {
		t.Errorf("reserve idempotency = %+v", same)
	}
	// Consume and repeat.
	consumed, err := f.svc.Consume(ctx, ConsumeInput{UserID: f.user, ReservationID: reservation.ID, Actor: "test", Reason: "call", IdempotencyKey: "consume-1"})
	if err != nil || consumed.State != domain.ReservationConsumed {
		t.Fatalf("consume = %+v, %v", consumed, err)
	}
	if _, err := f.svc.Consume(ctx, ConsumeInput{UserID: f.user, ReservationID: reservation.ID, Actor: "test", Reason: "call", IdempotencyKey: "consume-1"}); err != nil {
		t.Errorf("idempotent consume err = %v", err)
	}
	// Second request gets the late lot.
	request2 := f.addRequest("request-2", "at-vienna")
	reservation2 := f.reserve(t, "reserve-late", string(request2))
	if reservation2.LotID == early.ID {
		t.Errorf("consumed lot was reserved again")
	}
	if _, err := f.svc.Release(ctx, ReleaseInput{UserID: f.user, ReservationID: reservation2.ID, Actor: "test", Reason: "no call", IdempotencyKey: "release-1"}); err != nil {
		t.Fatal(err)
	}
	// Cross-market request cannot use the late lot.
	otherMarket := f.addRequest("request-market", "de-berlin")
	if _, err := f.svc.Reserve(ctx, ReserveInput{UserID: f.user, RequestID: otherMarket, Actor: "test", Reason: "market", IdempotencyKey: "reserve-market"}); !errors.Is(err, ports.ErrInsufficientCredits) {
		t.Errorf("cross-market reserve err = %v", err)
	}
}

func TestReservationBeforeExpiryConsumeAfterExpiryAndRelease(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	expiry := f.now.Add(2 * time.Hour)
	if _, err := f.svc.GrantAdmin(ctx, AdminGrantInput{UserID: f.user, Credits: 1, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna", ExpiresAt: expiry, Actor: "op", Reason: "soon", IdempotencyKey: "soon"}); err != nil {
		t.Fatal(err)
	}
	request := f.addRequest("request-exp", "at-vienna")
	reservation := f.reserve(t, "reserve-exp", string(request))
	f.advance(3 * time.Hour)
	// Expiry sweep must not expire the reserved credit.
	balance := balanceFor(t, f.svc, f.user)
	if balance.Available != 0 || balance.Reserved != 1 || balance.Lots[0].State != "expired" {
		t.Fatalf("reserved-after-expiry balance = %+v", balance)
	}
	if _, err := f.svc.Consume(ctx, ConsumeInput{UserID: f.user, ReservationID: reservation.ID, Actor: "test", Reason: "call", IdempotencyKey: "consume-exp"}); err != nil {
		t.Fatalf("consume after expiry: %v", err)
	}
	if balance := balanceFor(t, f.svc, f.user); balance.Reserved != 0 {
		t.Fatalf("consume after expiry balance = %+v", balance)
	}
	// Release after expiry adds release + expire and never restores availability.
	f2 := newFixture(t, "at-vienna")
	if _, err := f2.svc.GrantAdmin(ctx, AdminGrantInput{UserID: f2.user, Credits: 1, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna", ExpiresAt: f2.now.Add(time.Hour), Actor: "op", Reason: "soon", IdempotencyKey: "soon"}); err != nil {
		t.Fatal(err)
	}
	req2 := f2.addRequest("request-exp2", "at-vienna")
	res2 := f2.reserve(t, "reserve-exp2", string(req2))
	f2.advance(2 * time.Hour)
	if _, err := f2.svc.Release(ctx, ReleaseInput{UserID: f2.user, ReservationID: res2.ID, Actor: "test", Reason: "no call", IdempotencyKey: "release-exp"}); err != nil {
		t.Fatal(err)
	}
	if balance := balanceFor(t, f2.svc, f2.user); balance.Available != 0 || balance.Reserved != 0 {
		t.Fatalf("release after expiry balance = %+v", balance)
	}
	ledger, _, err := f2.svc.Ledger(ctx, f2.user, 50, "")
	if err != nil {
		t.Fatal(err)
	}
	released, expired := 0, 0
	for _, entry := range ledger {
		if entry.Kind == domain.CreditRelease {
			released++
		}
		if entry.Kind == domain.CreditExpire {
			expired++
		}
	}
	if released != 1 || expired == 0 {
		t.Errorf("release-after-expiry ledger kinds = release:%d expire:%d", released, expired)
	}
}

func TestConcurrentReserveNeverDoubleSpends(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	if _, err := f.svc.GrantAdmin(ctx, AdminGrantInput{UserID: f.user, Credits: 1, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna", ExpiresAt: f.now.Add(time.Hour), Actor: "op", Reason: "one", IdempotencyKey: "one"}); err != nil {
		t.Fatal(err)
	}
	requestA := f.addRequest("request-a", "at-vienna")
	requestB := f.addRequest("request-b", "at-vienna")
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i, req := range []domain.CallRequestID{requestA, requestB} {
		wg.Add(1)
		go func(i int, req domain.CallRequestID) {
			defer wg.Done()
			_, err := f.svc.Reserve(ctx, ReserveInput{UserID: f.user, RequestID: req, Actor: "test", Reason: "race", IdempotencyKey: fmt.Sprintf("race-%d", i)})
			results <- err
		}(i, req)
	}
	wg.Wait()
	close(results)
	success, insufficient := 0, 0
	for err := range results {
		switch {
		case err == nil:
			success++
		case errors.Is(err, ports.ErrInsufficientCredits):
			insufficient++
		default:
			t.Fatalf("unexpected reserve error: %v", err)
		}
	}
	if success != 1 || insufficient != 1 {
		t.Fatalf("success=%d insufficient=%d", success, insufficient)
	}
	if balance := balanceFor(t, f.svc, f.user); balance.Available != 0 || balance.Reserved != 1 {
		t.Fatalf("after race balance = %+v", balance)
	}
}

func TestOwnerIsolationAndLedgerPagination(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		if _, err := f.svc.GrantAdmin(ctx, AdminGrantInput{UserID: f.user, Credits: 1, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna", ExpiresAt: f.now.Add(time.Hour), Actor: "op", Reason: "grant", IdempotencyKey: fmt.Sprintf("grant-%d", i)}); err != nil {
			t.Fatal(err)
		}
	}
	if balance := balanceFor(t, f.svc, f.other); balance.Available != 0 || len(balance.Lots) != 0 {
		t.Fatalf("other user sees credits: %+v", balance)
	}
	first, cursor, err := f.svc.Ledger(ctx, f.user, 2, "")
	if err != nil || len(first) != 2 || cursor == "" {
		t.Fatalf("ledger page 1 = %d cursor=%q err=%v", len(first), cursor, err)
	}
	second, next, err := f.svc.Ledger(ctx, f.user, 2, cursor)
	if err != nil || len(second) != 1 || next != "" {
		t.Fatalf("ledger page 2 = %d cursor=%q err=%v", len(second), next, err)
	}
	if _, _, err := f.svc.Ledger(ctx, f.user, 2, "missing"); !errors.Is(err, ports.ErrInvalidInput) {
		t.Errorf("bad cursor err = %v", err)
	}
}

func TestWebhookSignatureErrorAndReconcileMismatch(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	bad := &fakePackPayments{}
	// Replace with an adapter whose HandleWebhook fails: a tiny wrapper.
	f.svc.Payments = &rejectingPackPayments{inner: bad}
	if err := f.svc.HandleWebhook(ctx, []byte(`{}`), "sig"); !errors.Is(err, ErrWebhookRejected) {
		t.Errorf("bad signature err = %v", err)
	}
	purchase := f.paidPurchase(t, "reconcile")
	f.svc.Reconciler = &fakeReconciler{inspection: domain.PackPaymentInspection{
		SessionID: purchase.StripeCheckoutSessionID, PaymentStatus: "paid",
		Currency: "USD", AmountTotalMinor: purchase.PriceMinor + 1,
		RefundedAmountMinor: 0, DisputeID: "dp_provider", DisputeStatus: "needs_response",
	}}
	items, err := f.svc.Reconcile(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || len(items[0].Mismatches) == 0 {
		t.Fatalf("reconcile = %+v", items)
	}
	foundCurrency, foundAmount, foundDispute, foundDisputeID := false, false, false, false
	for _, mismatch := range items[0].Mismatches {
		switch mismatch {
		case "currency":
			foundCurrency = true
		case "amount_total":
			foundAmount = true
		case "dispute_status":
			foundDispute = true
		case "dispute_id":
			foundDisputeID = true
		}
	}
	if !foundCurrency || !foundAmount || !foundDispute || !foundDisputeID {
		t.Errorf("mismatches = %v", items[0].Mismatches)
	}
}

type rejectingPackPayments struct{ inner ports.CallPackPayments }

func (r *rejectingPackPayments) CreatePackCheckout(ctx context.Context, in domain.PackCheckoutInput) (domain.PackCheckoutSession, error) {
	return r.inner.CreatePackCheckout(ctx, in)
}
func (r *rejectingPackPayments) RetrievePackCheckout(ctx context.Context, p domain.Purchase) (domain.PackCheckoutSession, error) {
	return r.inner.RetrievePackCheckout(ctx, p)
}
func (r *rejectingPackPayments) HandleWebhook(context.Context, []byte, string) (domain.PackPaymentEvent, bool, error) {
	return domain.PackPaymentEvent{}, false, errors.New("bad signature")
}

func TestStage4AReserveEligibilityCallLinkOutstandingAndMaxSpend(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	if _, err := f.svc.GrantAdmin(ctx, AdminGrantInput{UserID: f.user, Credits: 3, MarketID: "at-vienna",
		MarketTimezone: "Europe/Vienna", ExpiresAt: f.now.Add(48 * time.Hour), Actor: "op",
		Reason: "stage4a", IdempotencyKey: "stage4a-grant"}); err != nil {
		t.Fatal(err)
	}
	req := f.addRequest("request-stage4a", "at-vienna")
	// Only confirmed/needs_credits are reserve-eligible.
	rec := f.requests.requests[req]
	rec.Status = domain.RequestScheduled
	f.requests.requests[req] = rec
	if _, err := f.svc.Reserve(ctx, ReserveInput{UserID: f.user, RequestID: req, Actor: "test",
		Reason: "scheduled", IdempotencyKey: "scheduled"}); !errors.Is(err, ports.ErrInvalidInput) {
		t.Fatalf("scheduled reserve err = %v", err)
	}
	rec.Status = domain.RequestConfirmed
	rec.Target.MaxCreditSpend = 1
	f.requests.requests[req] = rec
	callID := domain.CallID("call-stage4a")
	first, err := f.svc.Reserve(ctx, ReserveInput{UserID: f.user, RequestID: req, CallID: &callID,
		Actor: "test", Reason: "first", IdempotencyKey: "first"})
	if err != nil {
		t.Fatalf("first reserve: %v", err)
	}
	if first.CallID == nil || *first.CallID != callID {
		t.Fatalf("call link = %v, want %s", first.CallID, callID)
	}
	usageReserved, usageConsumed, err := f.svc.RequestCreditUsage(ctx, f.user, req)
	if err != nil || usageReserved != 1 || usageConsumed != 0 {
		t.Fatalf("usage after reserve = %d/%d err=%v", usageReserved, usageConsumed, err)
	}
	// One outstanding reservation per request.
	secondCall := domain.CallID("call-stage4a-second")
	if _, err := f.svc.Reserve(ctx, ReserveInput{UserID: f.user, RequestID: req, CallID: &secondCall,
		Actor: "test", Reason: "second", IdempotencyKey: "second"}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("second outstanding reserve err = %v", err)
	}
	// Consume one, then max-spend blocks another reservation even in needs_credits.
	if _, err := f.svc.Consume(ctx, ConsumeInput{UserID: f.user, ReservationID: first.ID, CallID: &callID,
		Actor: "test", Reason: "connected", IdempotencyKey: "consume-stage4a"}); err != nil {
		t.Fatal(err)
	}
	rec.Status = domain.RequestNeedsCredits
	f.requests.requests[req] = rec
	if _, err := f.svc.Reserve(ctx, ReserveInput{UserID: f.user, RequestID: req, CallID: &secondCall,
		Actor: "test", Reason: "max", IdempotencyKey: "max"}); !errors.Is(err, ports.ErrInsufficientCredits) {
		t.Fatalf("max-spend reserve err = %v", err)
	}
	// The same call ID cannot be reused by another request, even after release.
	other := f.addRequest("request-stage4a-other", "at-vienna")
	recOther := f.requests.requests[other]
	recOther.Target.MaxCreditSpend = 1
	f.requests.requests[other] = recOther
	duplicateCall := callID
	if _, err := f.svc.Reserve(ctx, ReserveInput{UserID: f.user, RequestID: other, CallID: &duplicateCall,
		Actor: "test", Reason: "duplicate call", IdempotencyKey: "duplicate-call"}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("duplicate call-id reserve err = %v", err)
	}
	otherOwned := domain.CallRequest{ID: "other-owned", UserID: f.other, MarketID: "at-vienna", Status: domain.RequestConfirmed}
	f.requests.requests[otherOwned.ID] = otherOwned
	if _, err := f.svc.Reserve(ctx, ReserveInput{UserID: f.user, RequestID: otherOwned.ID,
		Actor: "test", Reason: "foreign", IdempotencyKey: "foreign"}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("foreign request reserve err = %v, want not found", err)
	}
	reserved, consumed, err := f.svc.RequestCreditUsage(ctx, f.user, req)
	if err != nil || reserved != 0 || consumed != 1 {
		t.Fatalf("usage after consume = %d/%d err=%v", reserved, consumed, err)
	}
}

func TestMetricsEmitPaymentEventsAndNeedsReviewGauge(t *testing.T) {
	ctx := context.Background()
	// Granted event.
	f := newFixture(t, "at-vienna")
	registry := metrics.NewRegistry()
	f.svc.Metrics = registry
	purchase := f.checkout(t, "metrics-grant")
	if err := f.svc.ApplyPaymentEvent(ctx, paidEvent(purchase)); err != nil {
		t.Fatal(err)
	}
	var buf strings.Builder
	registry.Render(&buf)
	out := buf.String()
	for _, want := range []string{
		`insteadly_payment_events_total{type="checkout.session.completed",result="granted"} 1`,
		"insteadly_purchases_needs_review 0",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("metrics missing %q: %s", want, out)
		}
	}
	// Needs-review event sets the gauge and carries fixed labels only.
	f2 := newFixture(t, "at-vienna")
	registry2 := metrics.NewRegistry()
	f2.svc.Metrics = registry2
	p2 := f2.checkout(t, "metrics-review")
	ev := paidEvent(p2)
	ev.Currency = "USD"
	if err := f2.svc.ApplyPaymentEvent(ctx, ev); err != nil {
		t.Fatal(err)
	}
	buf.Reset()
	registry2.Render(&buf)
	out = buf.String()
	for _, want := range []string{
		`insteadly_payment_events_total{type="checkout.session.completed",result="needs_review"} 1`,
		"insteadly_purchases_needs_review 1",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("metrics missing %q: %s", want, out)
		}
	}
	for _, forbidden := range []string{"metrics-grant", "metrics-review", "USD", "pi_test_"} {
		if strings.Contains(out, forbidden) {
			t.Errorf("metrics leaked %q: %s", forbidden, out)
		}
	}
}
