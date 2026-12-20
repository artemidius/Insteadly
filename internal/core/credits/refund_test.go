package credits

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	paymentsstripe "github.com/artemidius/insteadly/internal/adapters/payments/stripe"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type fakeRefunder struct {
	mu      sync.Mutex
	calls   []domain.PackRefundInput
	results []domain.PackRefundResult
	errs    []error
	before  func(context.Context, domain.PackRefundInput) error
}

func (f *fakeRefunder) CreatePackRefund(ctx context.Context, in domain.PackRefundInput) (domain.PackRefundResult, error) {
	f.mu.Lock()
	index := len(f.calls)
	f.calls = append(f.calls, in)
	var result domain.PackRefundResult
	var callErr error
	if index < len(f.errs) {
		callErr = f.errs[index]
	}
	if index < len(f.results) {
		result = f.results[index]
	}
	before := f.before
	f.mu.Unlock()
	if before != nil {
		if err := before(ctx, in); err != nil {
			return domain.PackRefundResult{}, err
		}
	}
	if callErr != nil {
		return domain.PackRefundResult{}, callErr
	}
	if result.RefundID == "" {
		result.RefundID = fmt.Sprintf("re_fake_%d", index+1)
	}
	if result.AmountMinor == 0 {
		result.AmountMinor = in.AmountMinor
	}
	if result.Currency == "" {
		result.Currency = in.Currency
	}
	if result.Status == "" {
		result.Status = "succeeded"
	}
	return result, nil
}

func (f *fakeRefunder) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeRefunder) callsSnapshot() []domain.PackRefundInput {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]domain.PackRefundInput(nil), f.calls...)
}

func (f *fakeRefunder) lastCall(t *testing.T) domain.PackRefundInput {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		t.Fatal("refunder was not called")
	}
	return f.calls[len(f.calls)-1]
}

func submitApprovedWithdrawal(t *testing.T, f *fixture, purchaseID domain.PurchaseID, key string) domain.WithdrawalRequest {
	t.Helper()
	req := submitWithdrawal(t, f, purchaseID, key)
	return approveWithdrawal(t, f, req.ID)
}

func executeRefund(t *testing.T, f *fixture, requestID domain.WithdrawalRequestID, key string) (domain.WithdrawalRequest, error) {
	t.Helper()
	return f.svc.ExecuteWithdrawalRefund(context.Background(), WithdrawalRefundInput{
		UserID: f.user, RequestID: requestID, Actor: "operator-1", Reason: "approved withdrawal refund",
		IdempotencyKey: key, Confirm: true,
	})
}

func refundsForRequest(t *testing.T, f *fixture, requestID domain.WithdrawalRequestID) []domain.ProviderRefundRecord {
	t.Helper()
	refunds, err := f.svc.WithdrawalRefunds(context.Background(), f.user)
	if err != nil {
		t.Fatal(err)
	}
	var out []domain.ProviderRefundRecord
	for _, refund := range refunds {
		if refund.RequestID == requestID {
			out = append(out, refund)
		}
	}
	return out
}

func ledgerRefundsForPurchase(t *testing.T, f *fixture, purchaseID domain.PurchaseID) []domain.CreditLedgerEntry {
	t.Helper()
	var out []domain.CreditLedgerEntry
	for _, entry := range ledgerRefundEntries(t, f) {
		if entry.PurchaseID != nil && *entry.PurchaseID == purchaseID {
			out = append(out, entry)
		}
	}
	return out
}

func TestWithdrawalRefundExecutionRequiresConfirmAndIsSeparateFromApproval(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "refund-exec")
	req := submitApprovedWithdrawal(t, f, purchase.ID, "refund-exec")
	refunder := &fakeRefunder{}
	f.svc.Refunder = refunder

	// Approval alone never calls the provider and never cancels credits.
	if refunder.callCount() != 0 {
		t.Fatal("approval called the provider")
	}
	if got := balanceFor(t, f.svc, f.user); got.Held != 5 || got.Available != 0 {
		t.Fatalf("approved hold = %+v", got)
	}
	// The execution action requires an explicit confirmation.
	if _, err := f.svc.ExecuteWithdrawalRefund(ctx, WithdrawalRefundInput{
		UserID: f.user, RequestID: req.ID, Actor: "operator-1", Reason: "no confirm",
		IdempotencyKey: "no-confirm",
	}); !errors.Is(err, ports.ErrWithdrawalConfirm) {
		t.Fatalf("unconfirmed execution err = %v", err)
	}
	if refunder.callCount() != 0 {
		t.Fatal("unconfirmed execution called the provider")
	}

	executed, err := executeRefund(t, f, req.ID, "execute-1")
	if err != nil {
		t.Fatalf("ExecuteWithdrawalRefund: %v", err)
	}
	if executed.Status != domain.WithdrawalRefunded || executed.ClosedAt == nil {
		t.Fatalf("executed request = %+v", executed)
	}
	if refunder.callCount() != 1 {
		t.Fatalf("provider calls = %d", refunder.callCount())
	}
	call := refunder.lastCall(t)
	if call.Purchase.ID != purchase.ID || call.Purchase.StripePaymentIntentID != purchase.StripePaymentIntentID ||
		call.WithdrawalRequestID != req.ID || call.AmountMinor != executed.RefundAmountMinor || call.Currency != "EUR" {
		t.Fatalf("refund input = %+v", call)
	}
	refunds := refundsForRequest(t, f, req.ID)
	if len(refunds) != 1 || refunds[0].Status != "succeeded" || refunds[0].ProviderRefundID != "re_fake_1" {
		t.Fatalf("provider refunds = %+v", refunds)
	}
	if entries := ledgerRefundsForPurchase(t, f, purchase.ID); len(entries) != 1 || entries[0].Credits != 5 {
		t.Fatalf("refund ledger = %+v", entries)
	}
	if got := balanceFor(t, f.svc, f.user); got.Held != 0 || got.Available != 0 {
		t.Fatalf("settled balance = %+v", got)
	}
	// The same operator key replays the successful execution without a second provider call.
	replayed, err := executeRefund(t, f, req.ID, "execute-1")
	if err != nil || replayed.Status != domain.WithdrawalRefunded {
		t.Fatalf("replay = %+v err=%v", replayed, err)
	}
	if refunder.callCount() != 1 {
		t.Fatalf("replay called provider again: %d", refunder.callCount())
	}
	// A different execution key on an already-refunded request is a state conflict.
	if _, err := executeRefund(t, f, req.ID, "execute-2"); !errors.Is(err, ports.ErrWithdrawalState) {
		t.Fatalf("second execute err = %v", err)
	}
}

func TestWithdrawalRefundRealAdapterValidationFailureMarksAttemptFailed(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	var (
		mu            sync.Mutex
		wrongCurrency = true
		refundCalls   int
	)
	purchase := f.paidPurchase(t, "refund-real-validation")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/payment_intents/"+purchase.StripePaymentIntentID:
			mu.Lock()
			currency := "eur"
			if wrongCurrency {
				currency = "usd"
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": purchase.StripePaymentIntentID, "object": "payment_intent", "livemode": false,
				"currency": currency, "amount": purchase.PriceMinor, "amount_received": purchase.PriceMinor,
				"status": "succeeded",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/refunds":
			mu.Lock()
			refundCalls++
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "re_validation_success", "object": "refund", "amount": purchase.PriceMinor, "currency": "eur",
				"status": "succeeded", "payment_intent": purchase.StripePaymentIntentID, "created": 1760000700,
			})
		default:
			http.Error(w, `{"error":{"message":"unexpected path"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	adapter, err := paymentsstripe.NewPackAdapter(paymentsstripe.PackConfig{
		Mode: domain.PaymentModeTest, SecretKey: "sk_test_refund", WebhookSecret: "whsec_refund",
		PublicURL: "https://example.test", BaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("NewPackAdapter: %v", err)
	}
	f.svc.Refunder = adapter
	req := submitApprovedWithdrawal(t, f, purchase.ID, "refund-real-validation")
	if _, err := executeRefund(t, f, req.ID, "validation-failure"); err == nil || !strings.Contains(err.Error(), "currency") {
		t.Fatalf("validation failure err = %v", err)
	}
	attempts, err := f.svc.WithdrawalRefundAttempts(ctx, f.user)
	if err != nil || len(attempts) != 1 || attempts[0].State != domain.RefundAttemptFailed {
		t.Fatalf("validation failure attempt = %+v err=%v", attempts, err)
	}
	mu.Lock()
	callsBefore := refundCalls
	mu.Unlock()
	if callsBefore != 0 {
		t.Fatalf("definitive validation failure reached POST /v1/refunds: %d", callsBefore)
	}
	// After a definitive failure the operator can retry with a corrected request. The next
	// explicit attempt uses a new attempt/provider key and this time reaches the provider.
	mu.Lock()
	wrongCurrency = false
	mu.Unlock()
	settled, err := executeRefund(t, f, req.ID, "validation-retry")
	if err != nil || settled.Status != domain.WithdrawalRefunded {
		t.Fatalf("validation retry = %+v err=%v", settled, err)
	}
	attempts, err = f.svc.WithdrawalRefundAttempts(ctx, f.user)
	if err != nil || len(attempts) != 2 || attempts[0].State != domain.RefundAttemptFailed ||
		attempts[1].State != domain.RefundAttemptSucceeded || attempts[0].ProviderIdempotencyKey == attempts[1].ProviderIdempotencyKey {
		t.Fatalf("attempts after validation retry = %+v err=%v", attempts, err)
	}

	// A second approved request with the same definitive failure can be rejected/abandoned
	// (the attempt was marked failed, not left in progress).
	second := f.paidPurchase(t, "refund-real-validation-abandon")
	secondReq := submitApprovedWithdrawal(t, f, second.ID, "refund-real-validation-abandon")
	mu.Lock()
	wrongCurrency = true
	mu.Unlock()
	if _, err := executeRefund(t, f, secondReq.ID, "validation-abandon"); err == nil {
		t.Fatal("validation failure on second request was accepted")
	}
	if _, err := f.svc.RejectWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: secondReq.ID, Actor: "operator-1", Reason: "abandon after validation failure",
		IdempotencyKey: "validation-abandon-reject",
	}); err != nil {
		t.Fatalf("reject after definitive validation failure: %v", err)
	}
}

func TestWithdrawalRefundConcurrentRejectCannotAbandonInFlightCall(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "refund-concurrent-reject")
	req := submitApprovedWithdrawal(t, f, purchase.ID, "refund-concurrent-reject")
	started := make(chan struct{})
	release := make(chan struct{})
	refunder := &fakeRefunder{before: func(context.Context, domain.PackRefundInput) error {
		close(started)
		<-release
		return nil
	}}
	f.svc.Refunder = refunder
	execDone := make(chan error, 1)
	go func() {
		_, err := executeRefund(t, f, req.ID, "inflight-execute")
		execDone <- err
	}()
	<-started
	rejectDone := make(chan error, 1)
	go func() {
		_, err := f.svc.RejectWithdrawal(ctx, WithdrawalDecisionInput{
			UserID: f.user, RequestID: req.ID, Actor: "operator-2", Reason: "abandon in flight",
			IdempotencyKey: "reject-in-flight",
		})
		rejectDone <- err
	}()
	select {
	case err := <-rejectDone:
		t.Fatalf("reject completed while the provider call was in flight: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if err := <-execDone; err != nil {
		t.Fatalf("in-flight execution: %v", err)
	}
	if err := <-rejectDone; !errors.Is(err, ports.ErrWithdrawalState) {
		t.Fatalf("concurrent reject err = %v, want state conflict", err)
	}
	current, err := f.svc.WithdrawalRequest(ctx, f.user, req.ID)
	if err != nil || current.Status != domain.WithdrawalRefunded {
		t.Fatalf("request after concurrent reject = %+v err=%v", current, err)
	}
	if entries := ledgerRefundsForPurchase(t, f, purchase.ID); len(entries) != 1 || entries[0].Credits != 5 {
		t.Fatalf("refund ledger = %+v", entries)
	}
	attempts, err := f.svc.WithdrawalRefundAttempts(ctx, f.user)
	if err != nil || len(attempts) != 1 || attempts[0].State != domain.RefundAttemptSucceeded {
		t.Fatalf("attempt after success = %+v err=%v", attempts, err)
	}
}

func TestWithdrawalRefundAmbiguousProviderErrorBlocksRejectAndLaterSuccessSettles(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "refund-ambiguous")
	req := submitApprovedWithdrawal(t, f, purchase.ID, "refund-ambiguous")
	refunder := &fakeRefunder{errs: []error{errors.New("provider timeout")}}
	f.svc.Refunder = refunder
	if _, err := executeRefund(t, f, req.ID, "ambiguous-attempt"); err == nil || !strings.Contains(err.Error(), "provider timeout") {
		t.Fatalf("ambiguous provider error = %v", err)
	}
	current, err := f.svc.WithdrawalRequest(ctx, f.user, req.ID)
	if err != nil || current.Status != domain.WithdrawalApproved {
		t.Fatalf("request after ambiguous error = %+v err=%v", current, err)
	}
	attempts, err := f.svc.WithdrawalRefundAttempts(ctx, f.user)
	if err != nil || len(attempts) != 1 || attempts[0].State != domain.RefundAttemptInProgress {
		t.Fatalf("ambiguous attempt = %+v err=%v", attempts, err)
	}
	if refunds := refundsForRequest(t, f, req.ID); len(refunds) != 0 {
		t.Fatalf("ambiguous error created provider rows: %+v", refunds)
	}
	// An ambiguous call (money may have moved) blocks abandonment.
	if _, err := f.svc.RejectWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: req.ID, Actor: "operator-2", Reason: "abandon timeout",
		IdempotencyKey: "reject-after-timeout",
	}); !errors.Is(err, ports.ErrWithdrawalBlocked) {
		t.Fatalf("reject after ambiguous error err = %v", err)
	}
	if got := balanceFor(t, f.svc, f.user); got.Held != 5 || got.Available != 0 {
		t.Fatalf("ambiguous error released hold: %+v", got)
	}
	attempt := attempts[0]
	if attempt.OperatorIdempotencyKey != "ambiguous-attempt" {
		t.Fatalf("ambiguous attempt operator key = %q", attempt.OperatorIdempotencyKey)
	}
	// An uncertain retry must reuse the same operator key: a differing key is rejected
	// rather than silently left unrecorded if the retry later becomes terminal.
	if _, err := executeRefund(t, f, req.ID, "ambiguous-other-key"); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("uncertain retry with a different operator key err = %v", err)
	}
	if refunder.callCount() != 1 {
		t.Fatalf("different operator key reached provider: %d", refunder.callCount())
	}
	// Repeating the same operator key reuses the same attempt/provider key.
	refunder.mu.Lock()
	refunder.errs = nil
	refunder.mu.Unlock()
	if _, err := executeRefund(t, f, req.ID, "ambiguous-attempt"); err != nil {
		t.Fatalf("retry uncertain attempt: %v", err)
	}
	calls := refunder.callsSnapshot()
	if len(calls) != 2 || calls[0].AttemptID != calls[1].AttemptID || calls[0].ProviderIdempotencyKey != calls[1].ProviderIdempotencyKey {
		t.Fatalf("uncertain retry changed attempt/key: %+v", calls)
	}
	// The retry succeeded provider-side; verify a later signed success is idempotent too.
	event := providerRefundEvent(purchase, req.ID, "evt_ambiguous_success", "re_ambiguous", "succeeded", req.RefundAmountMinor, "EUR")
	event.WithdrawalRefundAttemptID = &attempt.ID
	if err := f.svc.ApplyPaymentEvent(ctx, event); err != nil {
		t.Fatalf("signed success after retry: %v", err)
	}
	if entries := ledgerRefundsForPurchase(t, f, purchase.ID); len(entries) != 1 {
		t.Fatalf("refund ledger = %+v", entries)
	}
}

func TestWithdrawalRefundReusedAmbiguousAttemptRetainsOnDefinitiveRetryFailure(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "refund-ambiguous-definitive")
	req := submitApprovedWithdrawal(t, f, purchase.ID, "refund-ambiguous-definitive")
	refunder := &fakeRefunder{errs: []error{
		errors.New("provider timeout"),
		fmt.Errorf("%w: retry validation rejected", ports.ErrRefundNotSubmitted),
	}}
	f.svc.Refunder = refunder
	if _, err := executeRefund(t, f, req.ID, "ambiguous-then-definitive"); err == nil ||
		!strings.Contains(err.Error(), "provider timeout") {
		t.Fatalf("first ambiguous error = %v", err)
	}
	attempts, err := f.svc.WithdrawalRefundAttempts(ctx, f.user)
	if err != nil || len(attempts) != 1 || attempts[0].State != domain.RefundAttemptInProgress {
		t.Fatalf("attempt after first ambiguous error = %+v err=%v", attempts, err)
	}
	attemptID := attempts[0].ID
	// The same attempt is reused, but this retry's definitive pre-create failure does NOT
	// prove the earlier timed-out call did not succeed. It must not mark the attempt failed.
	if _, err := executeRefund(t, f, req.ID, "ambiguous-then-definitive"); err == nil ||
		!errors.Is(err, ports.ErrRefundNotSubmitted) {
		t.Fatalf("retry definitive error = %v", err)
	}
	attempts, err = f.svc.WithdrawalRefundAttempts(ctx, f.user)
	if err != nil || len(attempts) != 1 || attempts[0].State != domain.RefundAttemptInProgress {
		t.Fatalf("reused attempt after definitive retry = %+v err=%v", attempts, err)
	}
	if _, err := f.svc.RejectWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: req.ID, Actor: "operator-2", Reason: "abandon unresolved retry",
		IdempotencyKey: "reject-unresolved-retry",
	}); !errors.Is(err, ports.ErrWithdrawalBlocked) {
		t.Fatalf("reject after unresolved retry err = %v", err)
	}
	if got := balanceFor(t, f.svc, f.user); got.Held != 5 || got.Available != 0 {
		t.Fatalf("unresolved retry released hold: %+v", got)
	}
	// A later signed provider success still resolves the attempt and cancels credits.
	event := providerRefundEvent(purchase, req.ID, "evt_reused_late_success", "re_reused_late_success", "succeeded", req.RefundAmountMinor, "EUR")
	event.WithdrawalRefundAttemptID = &attemptID
	if err := f.svc.ApplyPaymentEvent(ctx, event); err != nil {
		t.Fatalf("late signed success: %v", err)
	}
	current, err := f.svc.WithdrawalRequest(ctx, f.user, req.ID)
	if err != nil || current.Status != domain.WithdrawalRefunded {
		t.Fatalf("request after late signed success = %+v err=%v", current, err)
	}
	if entries := ledgerRefundsForPurchase(t, f, purchase.ID); len(entries) != 1 {
		t.Fatalf("late signed success ledger = %+v", entries)
	}
	attempts, err = f.svc.WithdrawalRefundAttempts(ctx, f.user)
	if err != nil || len(attempts) != 1 || attempts[0].State != domain.RefundAttemptSucceeded {
		t.Fatalf("attempt after late signed success = %+v err=%v", attempts, err)
	}
}

func TestWithdrawalRefundReusedAmbiguousAttemptRemainsOnBlockedRetry(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "refund-ambiguous-blocked")
	req := submitApprovedWithdrawal(t, f, purchase.ID, "refund-ambiguous-blocked")
	f.svc.Refunder = &fakeRefunder{errs: []error{errors.New("provider timeout")}}
	if _, err := executeRefund(t, f, req.ID, "ambiguous-blocked"); err == nil {
		t.Fatal("ambiguous provider error reported as success")
	}
	if err := f.svc.ApplyPaymentEvent(ctx, domain.PackPaymentEvent{
		EventID: "evt_ambiguous_blocked_dispute", Type: eventChargeDisputeCreated, PurchaseID: &purchase.ID,
		PaymentIntentID: purchase.StripePaymentIntentID, DisputeID: "dp_ambiguous_blocked",
		DisputeStatus: "needs_response", Currency: "EUR", OccurredAt: *f.now,
	}); err != nil {
		t.Fatalf("open dispute: %v", err)
	}
	if _, err := executeRefund(t, f, req.ID, "ambiguous-blocked"); !errors.Is(err, ports.ErrWithdrawalBlocked) {
		t.Fatalf("blocked reused retry err = %v", err)
	}
	attempts, err := f.svc.WithdrawalRefundAttempts(ctx, f.user)
	if err != nil || len(attempts) != 1 || attempts[0].State != domain.RefundAttemptInProgress {
		t.Fatalf("attempt after blocked reused retry = %+v err=%v", attempts, err)
	}
	if _, err := f.svc.RejectWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: req.ID, Actor: "operator-2", Reason: "abandon blocked reused retry",
		IdempotencyKey: "reject-blocked-reused-retry",
	}); !errors.Is(err, ports.ErrWithdrawalBlocked) {
		t.Fatalf("reject after blocked reused retry err = %v", err)
	}
}

func TestWithdrawalRefundAmbiguousErrorLaterSignedSuccessSettles(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "refund-ambiguous-event")
	req := submitApprovedWithdrawal(t, f, purchase.ID, "refund-ambiguous-event")
	refunder := &fakeRefunder{errs: []error{errors.New("network timeout")}}
	f.svc.Refunder = refunder
	if _, err := executeRefund(t, f, req.ID, "ambiguous-event"); err == nil {
		t.Fatal("ambiguous provider error was reported as success")
	}
	attempts, err := f.svc.WithdrawalRefundAttempts(ctx, f.user)
	if err != nil || len(attempts) != 1 {
		t.Fatalf("attempt = %+v err=%v", attempts, err)
	}
	attempt := attempts[0]
	event := providerRefundEvent(purchase, req.ID, "evt_late_success", "re_late_success", "succeeded", req.RefundAmountMinor, "EUR")
	event.WithdrawalRefundAttemptID = &attempt.ID
	if err := f.svc.ApplyPaymentEvent(ctx, event); err != nil {
		t.Fatalf("signed success event: %v", err)
	}
	current, err := f.svc.WithdrawalRequest(ctx, f.user, req.ID)
	if err != nil || current.Status != domain.WithdrawalRefunded {
		t.Fatalf("request after late success = %+v err=%v", current, err)
	}
	if entries := ledgerRefundsForPurchase(t, f, purchase.ID); len(entries) != 1 || entries[0].Credits != 5 {
		t.Fatalf("late success refund ledger = %+v", entries)
	}
	attempts, err = f.svc.WithdrawalRefundAttempts(ctx, f.user)
	if err != nil || len(attempts) != 1 || attempts[0].State != domain.RefundAttemptSucceeded ||
		attempts[0].ProviderRefundID != "re_late_success" {
		t.Fatalf("attempt after late success = %+v err=%v", attempts, err)
	}
	if _, err := f.svc.RejectWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: req.ID, Actor: "operator-2", Reason: "late reject",
		IdempotencyKey: "reject-after-late-success",
	}); !errors.Is(err, ports.ErrWithdrawalState) {
		t.Fatalf("reject after late success err = %v", err)
	}
}

func TestWithdrawalRefundPurchaseStateChangeCannotRacePastPrecheck(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "refund-state-race")
	req := submitApprovedWithdrawal(t, f, purchase.ID, "refund-state-race")
	started := make(chan struct{})
	release := make(chan struct{})
	refunder := &fakeRefunder{before: func(_ context.Context, in domain.PackRefundInput) error {
		if in.Purchase.Status != domain.PurchasePaid {
			return fmt.Errorf("provider reached with changed purchase state %s", in.Purchase.Status)
		}
		close(started)
		<-release
		return nil
	}}
	f.svc.Refunder = refunder
	execDone := make(chan error, 1)
	go func() {
		_, err := executeRefund(t, f, req.ID, "state-race")
		execDone <- err
	}()
	<-started
	disputeDone := make(chan error, 1)
	go func() {
		disputeDone <- f.svc.ApplyPaymentEvent(ctx, domain.PackPaymentEvent{
			EventID: "evt_state_race_dispute", Type: eventChargeDisputeCreated, PurchaseID: &purchase.ID,
			PaymentIntentID: purchase.StripePaymentIntentID, DisputeID: "dp_state_race",
			DisputeStatus: "needs_response", Currency: "EUR", OccurredAt: *f.now,
		})
	}()
	select {
	case err := <-disputeDone:
		t.Fatalf("purchase state changed while the provider call held the lock: %v", err)
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	if err := <-execDone; err != nil {
		t.Fatalf("execution: %v", err)
	}
	if err := <-disputeDone; err != nil {
		t.Fatalf("dispute event after provider call: %v", err)
	}
	if calls := refunder.callsSnapshot(); len(calls) != 1 || calls[0].Purchase.Status != domain.PurchasePaid {
		t.Fatalf("provider was reached with a changed purchase state: %+v", calls)
	}
}

func TestWithdrawalRefundFailureKeepsHoldAndAllowsExplicitRetry(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "refund-failure")
	req := submitApprovedWithdrawal(t, f, purchase.ID, "refund-failure")
	refunder := &fakeRefunder{results: []domain.PackRefundResult{
		{RefundID: "re_attempt_1", Status: "failed"},
		{RefundID: "re_attempt_2", Status: "succeeded"},
	}}
	f.svc.Refunder = refunder

	failed, err := executeRefund(t, f, req.ID, "retry-failed")
	if err != nil {
		t.Fatalf("failed provider result: %v", err)
	}
	if failed.Status != domain.WithdrawalApproved {
		t.Fatalf("failed result changed request = %+v", failed)
	}
	if got := balanceFor(t, f.svc, f.user); got.Held != 5 || got.Available != 0 {
		t.Fatalf("failed result released hold: %+v", got)
	}
	if entries := ledgerRefundsForPurchase(t, f, purchase.ID); len(entries) != 0 {
		t.Fatalf("failed result cancelled credits: %+v", entries)
	}
	if refunds := refundsForRequest(t, f, req.ID); len(refunds) != 1 || refunds[0].Status != "failed" {
		t.Fatalf("failed provider row = %+v", refunds)
	}
	attempts, err := f.svc.WithdrawalRefundAttempts(ctx, f.user)
	if err != nil || len(attempts) != 1 || attempts[0].State != domain.RefundAttemptFailed {
		t.Fatalf("failed attempt = %+v err=%v", attempts, err)
	}
	// Repeating the same operator idempotency key replays the terminal attempt outcome
	// without starting another provider attempt. A new attempt needs a new operator key.
	replayedFailed, err := executeRefund(t, f, req.ID, "retry-failed")
	if err != nil || replayedFailed.Status != domain.WithdrawalApproved {
		t.Fatalf("same-key replay = %+v err=%v", replayedFailed, err)
	}
	if refunder.callCount() != 1 {
		t.Fatalf("same operator key started another provider call: %d", refunder.callCount())
	}
	attempts, err = f.svc.WithdrawalRefundAttempts(ctx, f.user)
	if err != nil || len(attempts) != 1 || attempts[0].State != domain.RefundAttemptFailed {
		t.Fatalf("same-key replay changed attempts = %+v err=%v", attempts, err)
	}
	// An explicit retry after a terminal failed/canceled result is a NEW provider attempt:
	// it gets a new provider idempotency key (a reused key would only return the stored
	// failed Stripe refund). The uncertain-call retry path below reuses one key instead.
	settled, err := executeRefund(t, f, req.ID, "retry-succeeded")
	if err != nil || settled.Status != domain.WithdrawalRefunded {
		t.Fatalf("retry = %+v err=%v", settled, err)
	}
	if refunder.callCount() != 2 {
		t.Fatalf("provider calls = %d, want 2", refunder.callCount())
	}
	calls := refunder.callsSnapshot()
	if calls[0].ProviderIdempotencyKey == calls[1].ProviderIdempotencyKey ||
		calls[0].AttemptID == calls[1].AttemptID {
		t.Fatalf("retry reused attempt/key: %+v", calls)
	}
	attempts, err = f.svc.WithdrawalRefundAttempts(ctx, f.user)
	if err != nil || len(attempts) != 2 {
		t.Fatalf("retry attempts = %+v err=%v", attempts, err)
	}
	if attempts[0].State != domain.RefundAttemptFailed || attempts[1].State != domain.RefundAttemptSucceeded || attempts[1].AttemptNumber != 2 {
		t.Fatalf("attempt states = %+v", attempts)
	}
	refunds := refundsForRequest(t, f, req.ID)
	if len(refunds) != 2 {
		t.Fatalf("retry provider rows = %+v", refunds)
	}
	refundStatuses := map[string]string{}
	for _, refund := range refunds {
		refundStatuses[refund.ProviderRefundID] = refund.Status
	}
	if refundStatuses["re_attempt_1"] != "failed" || refundStatuses["re_attempt_2"] != "succeeded" {
		t.Fatalf("retry provider rows = %+v", refunds)
	}
	if entries := ledgerRefundsForPurchase(t, f, purchase.ID); len(entries) != 1 || entries[0].Credits != 5 {
		t.Fatalf("retry refund ledger = %+v", entries)
	}
}

func TestWithdrawalRefundProviderErrorKeepsHoldAndDoesNotConsumeKey(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "refund-error")
	req := submitApprovedWithdrawal(t, f, purchase.ID, "refund-error")
	refunder := &fakeRefunder{errs: []error{errors.New("provider declined the refund"), nil}}
	f.svc.Refunder = refunder

	if _, err := executeRefund(t, f, req.ID, "provider-error"); err == nil || !strings.Contains(err.Error(), "provider declined") {
		t.Fatalf("provider error = %v", err)
	}
	current, err := f.svc.WithdrawalRequest(ctx, f.user, req.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != domain.WithdrawalApproved {
		t.Fatalf("provider error changed request: %+v", current)
	}
	if got := balanceFor(t, f.svc, f.user); got.Held != 5 || got.Available != 0 {
		t.Fatalf("provider error released hold: %+v", got)
	}
	if refunds := refundsForRequest(t, f, req.ID); len(refunds) != 0 {
		t.Fatalf("provider error created a refund row: %+v", refunds)
	}
	events, err := f.svc.WithdrawalEvents(ctx, f.user)
	if err != nil {
		t.Fatal(err)
	}
	foundFailure := false
	for _, event := range events {
		if event.RequestID == req.ID && event.Action == "refund_execution_failed" {
			foundFailure = true
		}
	}
	if !foundFailure {
		t.Fatalf("provider error was not audited: %+v", events)
	}
	// The failed call did not consume the operator key; an explicit retry may reuse it.
	settled, err := executeRefund(t, f, req.ID, "provider-error")
	if err != nil || settled.Status != domain.WithdrawalRefunded {
		t.Fatalf("retry after provider error = %+v err=%v", settled, err)
	}
	if refunder.callCount() != 2 {
		t.Fatalf("provider calls = %d", refunder.callCount())
	}
}

func TestWithdrawalRefundCrossModeAndBlockedPurchase(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "refund-cross-mode")
	req := submitApprovedWithdrawal(t, f, purchase.ID, "refund-cross-mode")
	refunder := &fakeRefunder{}
	f.svc.Refunder = refunder

	live := *f.svc
	live.Mode = domain.PaymentModeLive
	if _, err := live.ExecuteWithdrawalRefund(ctx, WithdrawalRefundInput{
		UserID: f.user, RequestID: req.ID, Actor: "operator-1", Reason: "cross mode",
		IdempotencyKey: "cross-mode", Confirm: true,
	}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("cross-mode execution err = %v", err)
	}
	if refunder.callCount() != 0 {
		t.Fatal("cross-mode execution called the provider")
	}
	// A provider event for the other active mode is acknowledged without mutation.
	if err := live.ApplyPaymentEvent(ctx, domain.PackPaymentEvent{
		EventID: "evt_cross_mode_refund", Type: eventRefundUpdated, PurchaseID: &purchase.ID,
		PaymentIntentID: purchase.StripePaymentIntentID, ProviderRefundID: "re_cross_mode",
		ProviderRefundStatus: "succeeded", ProviderRefundAmountMinor: int64ptr(399),
		Currency: "EUR", WithdrawalRequestID: &req.ID, OccurredAt: *f.now,
	}); err != nil {
		t.Fatalf("cross-mode refund event: %v", err)
	}
	if refunds := refundsForRequest(t, f, req.ID); len(refunds) != 0 {
		t.Fatalf("cross-mode event created refund rows: %+v", refunds)
	}

	// An open dispute blocks the withdrawal refund path before any provider call.
	if err := f.svc.ApplyPaymentEvent(ctx, domain.PackPaymentEvent{
		EventID: "evt_dispute_open_refund", Type: eventChargeDisputeCreated, PurchaseID: &purchase.ID,
		PaymentIntentID: purchase.StripePaymentIntentID, DisputeID: "dp_refund_block",
		DisputeStatus: "needs_response", Currency: "EUR", OccurredAt: *f.now,
	}); err != nil {
		t.Fatalf("open dispute: %v", err)
	}
	if _, err := executeRefund(t, f, req.ID, "blocked-dispute"); !errors.Is(err, ports.ErrWithdrawalBlocked) {
		t.Fatalf("disputed execution err = %v", err)
	}
	if refunder.callCount() != 0 {
		t.Fatal("blocked execution called the provider")
	}
}

func providerRefundEvent(purchase domain.Purchase, requestID domain.WithdrawalRequestID, eventID, refundID, status string, amount int64, currency string) domain.PackPaymentEvent {
	ev := domain.PackPaymentEvent{
		EventID: eventID, Type: eventRefundUpdated, PurchaseID: &purchase.ID,
		PaymentIntentID: purchase.StripePaymentIntentID, ProviderRefundID: refundID,
		ProviderRefundStatus: status, ProviderRefundAmountMinor: &amount, Currency: currency,
		WithdrawalRequestID: &requestID, OccurredAt: purchase.CreatedAt.Add(10 * 60 * 1000000000),
	}
	return ev
}

func TestProviderRefundStatusSelectionIsDeterministicAndPrefersSettlement(t *testing.T) {
	requestID := domain.WithdrawalRequestID("wr-status")
	base := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	refunds := []domain.ProviderRefundRecord{
		{ProviderRefundID: "re_failed_old", RequestID: requestID, Status: "failed", UpdatedAt: base.Add(3 * time.Minute)},
		{ProviderRefundID: "re_canceled", RequestID: requestID, Status: "canceled", UpdatedAt: base.Add(4 * time.Minute)},
		{ProviderRefundID: "re_pending", RequestID: requestID, Status: "pending", UpdatedAt: base.Add(time.Minute)},
	}
	if got := WithdrawalRefundStatus(refunds, requestID); got != "pending" {
		t.Fatalf("pending status selection = %q", got)
	}
	refunds = append(refunds, domain.ProviderRefundRecord{
		ProviderRefundID: "re_succeeded_old", RequestID: requestID, Status: "succeeded", UpdatedAt: base,
	})
	if got := WithdrawalRefundStatus(refunds, requestID); got != "succeeded" {
		t.Fatalf("succeeded status selection = %q", got)
	}
	selected, ok := SelectProviderRefund(refunds, requestID)
	if !ok || selected.ProviderRefundID != "re_succeeded_old" {
		t.Fatalf("selected refund = %+v ok=%v", selected, ok)
	}
	// Without success/pending, the most recently updated failed/canceled row wins.
	terminalOnly := []domain.ProviderRefundRecord{
		{ProviderRefundID: "re_failed_old", RequestID: requestID, Status: "failed", UpdatedAt: base.Add(3 * time.Minute)},
		{ProviderRefundID: "re_canceled", RequestID: requestID, Status: "canceled", UpdatedAt: base.Add(4 * time.Minute)},
	}
	if got := WithdrawalRefundStatus(terminalOnly, requestID); got != "canceled" {
		t.Fatalf("terminal status selection = %q", got)
	}
	if got := WithdrawalRefundStatus(terminalOnly, "other"); got != "" {
		t.Fatalf("other request status = %q", got)
	}
}

func TestWithdrawalRefundWebhookEventsAreIdempotentAndOrdered(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "refund-webhook")
	req := submitApprovedWithdrawal(t, f, purchase.ID, "refund-webhook")

	pending := providerRefundEvent(purchase, req.ID, "evt_refund_pending", "re_webhook_1", "pending", req.RefundAmountMinor, "EUR")
	pending.Type = eventRefundCreated
	if err := f.svc.ApplyPaymentEvent(ctx, pending); err != nil {
		t.Fatalf("pending refund event: %v", err)
	}
	current, _ := f.svc.WithdrawalRequest(ctx, f.user, req.ID)
	if current.Status != domain.WithdrawalApproved {
		t.Fatalf("pending event changed request: %+v", current)
	}
	if refunds := refundsForRequest(t, f, req.ID); len(refunds) != 1 || refunds[0].Status != "pending" {
		t.Fatalf("pending row = %+v", refunds)
	}
	if entries := ledgerRefundsForPurchase(t, f, purchase.ID); len(entries) != 0 {
		t.Fatalf("pending event cancelled credits: %+v", entries)
	}

	succeeded := providerRefundEvent(purchase, req.ID, "evt_refund_succeeded", "re_webhook_1", "succeeded", req.RefundAmountMinor, "EUR")
	if err := f.svc.ApplyPaymentEvent(ctx, succeeded); err != nil {
		t.Fatalf("succeeded refund event: %v", err)
	}
	current, _ = f.svc.WithdrawalRequest(ctx, f.user, req.ID)
	if current.Status != domain.WithdrawalRefunded {
		t.Fatalf("succeeded event did not settle request: %+v", current)
	}
	if entries := ledgerRefundsForPurchase(t, f, purchase.ID); len(entries) != 1 {
		t.Fatalf("succeeded event refund ledger = %+v", entries)
	}
	// Duplicate event id is fenced.
	if err := f.svc.ApplyPaymentEvent(ctx, succeeded); err != nil {
		t.Fatalf("duplicate refund event: %v", err)
	}
	// A different event id for the same provider refund is also idempotent.
	duplicate := succeeded
	duplicate.EventID = "evt_refund_succeeded_again"
	if err := f.svc.ApplyPaymentEvent(ctx, duplicate); err != nil {
		t.Fatalf("duplicate provider refund event: %v", err)
	}
	if entries := ledgerRefundsForPurchase(t, f, purchase.ID); len(entries) != 1 {
		t.Fatalf("duplicate events appended refund ledger: %+v", entries)
	}
	// The later full-refund charge event must not append a second cancellation.
	applyRefundEvent(t, f, purchase, "evt_charge_refunded_after", 399)
	if entries := ledgerRefundsForPurchase(t, f, purchase.ID); len(entries) != 1 {
		t.Fatalf("charge.refunded after provider success appended ledger: %+v", entries)
	}
	updatedPurchase, _ := f.svc.Purchase(ctx, f.user, purchase.ID)
	if updatedPurchase.Status != domain.PurchaseRefunded {
		t.Fatalf("later full refund purchase = %+v", updatedPurchase)
	}
}

func TestWithdrawalRefundLatePendingEventCannotResurrectTerminalFailure(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "refund-late-pending")
	req := submitApprovedWithdrawal(t, f, purchase.ID, "refund-late-pending")
	refunder := &fakeRefunder{results: []domain.PackRefundResult{{
		RefundID: "re_terminal_failed", Status: "failed",
	}}}
	f.svc.Refunder = refunder
	if _, err := executeRefund(t, f, req.ID, "terminal-failure"); err != nil {
		t.Fatalf("terminal provider failure: %v", err)
	}
	attempts, err := f.svc.WithdrawalRefundAttempts(ctx, f.user)
	if err != nil || len(attempts) != 1 || attempts[0].State != domain.RefundAttemptFailed {
		t.Fatalf("terminal attempt = %+v err=%v", attempts, err)
	}
	if refunds := refundsForRequest(t, f, req.ID); len(refunds) != 1 || refunds[0].Status != "failed" {
		t.Fatalf("terminal provider row = %+v", refunds)
	}
	// Webhooks are not ordered: a stale refund.created/pending for the same terminal refund
	// arrives after refund.failed. It must not reopen either the attempt or the provider row.
	late := providerRefundEvent(purchase, req.ID, "evt_late_pending", "re_terminal_failed", "pending", req.RefundAmountMinor, "EUR")
	late.Type = eventRefundCreated
	late.WithdrawalRefundAttemptID = &attempts[0].ID
	if err := f.svc.ApplyPaymentEvent(ctx, late); err != nil {
		t.Fatalf("late pending event: %v", err)
	}
	attempts, err = f.svc.WithdrawalRefundAttempts(ctx, f.user)
	if err != nil || len(attempts) != 1 || attempts[0].State != domain.RefundAttemptFailed {
		t.Fatalf("attempt after late pending = %+v err=%v", attempts, err)
	}
	if refunds := refundsForRequest(t, f, req.ID); len(refunds) != 1 || refunds[0].Status != "failed" {
		t.Fatalf("provider row after late pending = %+v", refunds)
	}
	if got := balanceFor(t, f.svc, f.user); got.Held != 5 || got.Available != 0 {
		t.Fatalf("late pending released/changed hold: %+v", got)
	}
	if _, err := f.svc.RejectWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: req.ID, Actor: "operator-1", Reason: "abandon terminal failure",
		IdempotencyKey: "abandon-after-late-pending",
	}); err != nil {
		t.Fatalf("reject after late pending: %v", err)
	}
	if got := balanceFor(t, f.svc, f.user); got.Held != 0 || got.Available != 5 {
		t.Fatalf("abandoned hold = %+v", got)
	}
}

func TestWithdrawalRefundWebhookAmountCurrencyAndMalformedEventsDoNotMutate(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "refund-webhook-mismatch")
	req := submitApprovedWithdrawal(t, f, purchase.ID, "refund-webhook-mismatch")

	wrongAmount := providerRefundEvent(purchase, req.ID, "evt_refund_wrong_amount", "re_wrong_amount", "succeeded", req.RefundAmountMinor+1, "EUR")
	if err := f.svc.ApplyPaymentEvent(ctx, wrongAmount); err != nil {
		t.Fatalf("wrong amount event: %v", err)
	}
	wrongCurrency := providerRefundEvent(purchase, req.ID, "evt_refund_wrong_currency", "re_wrong_currency", "succeeded", req.RefundAmountMinor, "USD")
	if err := f.svc.ApplyPaymentEvent(ctx, wrongCurrency); err != nil {
		t.Fatalf("wrong currency event: %v", err)
	}
	noRequest := providerRefundEvent(purchase, req.ID, "evt_refund_no_request", "re_no_request", "succeeded", req.RefundAmountMinor, "EUR")
	noRequest.WithdrawalRequestID = nil
	if err := f.svc.ApplyPaymentEvent(ctx, noRequest); err != nil {
		t.Fatalf("no request event: %v", err)
	}
	if refunds := refundsForRequest(t, f, req.ID); len(refunds) != 0 {
		t.Fatalf("mismatched events created refund rows: %+v", refunds)
	}
	if entries := ledgerRefundsForPurchase(t, f, purchase.ID); len(entries) != 0 {
		t.Fatalf("mismatched events cancelled credits: %+v", entries)
	}
	current, _ := f.svc.WithdrawalRequest(ctx, f.user, req.ID)
	if current.Status != domain.WithdrawalApproved {
		t.Fatalf("mismatched events changed request: %+v", current)
	}
	if got := balanceFor(t, f.svc, f.user); got.Held != 5 || got.Available != 0 {
		t.Fatalf("mismatched events released hold: %+v", got)
	}
}

func TestReconcileWithdrawalRefundMismatches(t *testing.T) {
	ctx := context.Background()
	t.Run("matching local and provider refunds reconcile clean", func(t *testing.T) {
		f := newFixture(t, "at-vienna")
		openWithdrawalGate(f)
		purchase := f.paidPurchase(t, "reconcile-clean")
		req := submitApprovedWithdrawal(t, f, purchase.ID, "reconcile-clean")
		if _, err := f.svc.RecordProviderRefund(ctx, ProviderRefundInput{
			UserID: f.user, RequestID: req.ID, ProviderRefundID: "re_clean", AmountMinor: req.RefundAmountMinor,
			Currency: "EUR", Status: "succeeded", Actor: "stripe", Reason: "provider confirmed", IdempotencyKey: "clean-record",
		}); err != nil {
			t.Fatal(err)
		}
		var providerRequestID domain.WithdrawalRequestID = req.ID
		f.svc.Reconciler = &fakeReconciler{inspection: domain.PackPaymentInspection{
			PaymentStatus: "paid", Currency: "EUR", AmountTotalMinor: purchase.PriceMinor,
			Refunds: []domain.PackRefundInspection{{
				RefundID: "re_clean", WithdrawalRequestID: &providerRequestID,
				AmountMinor: req.RefundAmountMinor, Currency: "EUR", Status: "succeeded",
			}},
		}}
		items, err := f.svc.Reconcile(ctx, &f.user)
		if err != nil {
			t.Fatal(err)
		}
		if len(items) != 1 || len(items[0].Mismatches) != 0 {
			t.Fatalf("clean reconcile = %+v", items)
		}
		if len(items[0].LocalRefunds) != 1 || len(items[0].WithdrawalRequests) != 1 {
			t.Fatalf("reconcile details missing: %+v", items[0])
		}
	})

	t.Run("local refund missing at provider is reported", func(t *testing.T) {
		f := newFixture(t, "at-vienna")
		openWithdrawalGate(f)
		purchase := f.paidPurchase(t, "reconcile-missing-provider")
		req := submitApprovedWithdrawal(t, f, purchase.ID, "reconcile-missing-provider")
		if _, err := f.svc.RecordProviderRefund(ctx, ProviderRefundInput{
			UserID: f.user, RequestID: req.ID, ProviderRefundID: "re_local_only", AmountMinor: req.RefundAmountMinor,
			Currency: "EUR", Status: "succeeded", Actor: "stripe", Reason: "provider confirmed", IdempotencyKey: "missing-provider",
		}); err != nil {
			t.Fatal(err)
		}
		f.svc.Reconciler = &fakeReconciler{inspection: domain.PackPaymentInspection{
			PaymentStatus: "paid", Currency: "EUR", AmountTotalMinor: purchase.PriceMinor,
		}}
		items, err := f.svc.Reconcile(ctx, &f.user)
		if err != nil {
			t.Fatal(err)
		}
		join := strings.Join(items[0].Mismatches, ",")
		if !strings.Contains(join, "refund_missing_provider:re_local_only") {
			t.Fatalf("mismatches = %s", join)
		}
	})

	t.Run("provider success without local settlement is reported", func(t *testing.T) {
		f := newFixture(t, "at-vienna")
		openWithdrawalGate(f)
		purchase := f.paidPurchase(t, "reconcile-provider-success")
		req := submitApprovedWithdrawal(t, f, purchase.ID, "reconcile-provider-success")
		var providerRequestID domain.WithdrawalRequestID = req.ID
		f.svc.Reconciler = &fakeReconciler{inspection: domain.PackPaymentInspection{
			PaymentStatus: "paid", Currency: "EUR", AmountTotalMinor: purchase.PriceMinor,
			Refunds: []domain.PackRefundInspection{{
				RefundID: "re_provider_only", WithdrawalRequestID: &providerRequestID,
				AmountMinor: req.RefundAmountMinor, Currency: "EUR", Status: "succeeded",
			}},
		}}
		items, err := f.svc.Reconcile(ctx, &f.user)
		if err != nil {
			t.Fatal(err)
		}
		join := strings.Join(items[0].Mismatches, ",")
		for _, want := range []string{
			"provider_refund_missing_local:re_provider_only",
			"withdrawal_not_settled:" + string(req.ID),
			"withdrawal_provider_success_local_missing:" + string(req.ID),
		} {
			if !strings.Contains(join, want) {
				t.Errorf("mismatches %q missing %q", join, want)
			}
		}
	})

	t.Run("status amount and currency differences are reported", func(t *testing.T) {
		f := newFixture(t, "at-vienna")
		openWithdrawalGate(f)
		purchase := f.paidPurchase(t, "reconcile-mismatch")
		req := submitApprovedWithdrawal(t, f, purchase.ID, "reconcile-mismatch")
		if _, err := f.svc.RecordProviderRefund(ctx, ProviderRefundInput{
			UserID: f.user, RequestID: req.ID, ProviderRefundID: "re_pending_local", AmountMinor: req.RefundAmountMinor,
			Currency: "EUR", Status: "pending", Actor: "stripe", Reason: "provider pending", IdempotencyKey: "mismatch-record",
		}); err != nil {
			t.Fatal(err)
		}
		var providerRequestID domain.WithdrawalRequestID = req.ID
		f.svc.Reconciler = &fakeReconciler{inspection: domain.PackPaymentInspection{
			PaymentStatus: "paid", Currency: "EUR", AmountTotalMinor: purchase.PriceMinor,
			Refunds: []domain.PackRefundInspection{{
				RefundID: "re_pending_local", WithdrawalRequestID: &providerRequestID,
				AmountMinor: req.RefundAmountMinor + 1, Currency: "USD", Status: "succeeded",
			}},
		}}
		items, err := f.svc.Reconcile(ctx, &f.user)
		if err != nil {
			t.Fatal(err)
		}
		join := strings.Join(items[0].Mismatches, ",")
		for _, want := range []string{
			"refund_amount:re_pending_local", "refund_currency:re_pending_local", "refund_status:re_pending_local",
			"withdrawal_not_settled:" + string(req.ID), "withdrawal_provider_success_local_missing:" + string(req.ID),
		} {
			if !strings.Contains(join, want) {
				t.Errorf("mismatches %q missing %q", join, want)
			}
		}
	})
}

func TestReconcileReportsInProgressRefundAttempt(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "reconcile-attempt-in-progress")
	req := submitApprovedWithdrawal(t, f, purchase.ID, "reconcile-attempt-in-progress")
	f.svc.Refunder = &fakeRefunder{errs: []error{errors.New("provider timeout")}}
	if _, err := executeRefund(t, f, req.ID, "reconcile-attempt"); err == nil {
		t.Fatal("ambiguous provider error was reported as success")
	}
	attempts, err := f.svc.WithdrawalRefundAttempts(ctx, f.user)
	if err != nil || len(attempts) != 1 || attempts[0].State != domain.RefundAttemptInProgress {
		t.Fatalf("attempt = %+v err=%v", attempts, err)
	}
	f.svc.Reconciler = &fakeReconciler{inspection: domain.PackPaymentInspection{
		PaymentStatus: "paid", Currency: "EUR", AmountTotalMinor: purchase.PriceMinor,
	}}
	items, err := f.svc.Reconcile(ctx, &f.user)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || len(items[0].RefundAttempts) != 1 {
		t.Fatalf("reconcile attempts = %+v", items)
	}
	want := "withdrawal_refund_attempt_in_progress:" + string(attempts[0].ID)
	if !strings.Contains(strings.Join(items[0].Mismatches, ","), want) {
		t.Fatalf("mismatches = %v, want %q", items[0].Mismatches, want)
	}
}

func TestReconcileReportsSubmittedAttemptWithoutProviderRow(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "reconcile-attempt-submitted")
	req := submitApprovedWithdrawal(t, f, purchase.ID, "reconcile-attempt-submitted")
	attempt := domain.WithdrawalRefundAttempt{
		ID: domain.NewWithdrawalRefundAttemptID(), RequestID: req.ID, PurchaseID: purchase.ID,
		UserID: f.user, AttemptNumber: 1, ProviderIdempotencyKey: providerRefundIdempotencyKey(req.ID, 1),
		OperatorIdempotencyKey: "reconcile-submitted", State: domain.RefundAttemptSubmitted,
		ProviderRefundID: "re_missing_provider_row", Actor: "operator-1", Reason: "submitted test",
		CreatedAt: *f.now, UpdatedAt: *f.now,
	}
	if err := f.store.WithUserLock(ctx, f.user, func(tx ports.CreditTx) error {
		return tx.InsertWithdrawalRefundAttempt(attempt)
	}); err != nil {
		t.Fatal(err)
	}
	f.svc.Reconciler = &fakeReconciler{inspection: domain.PackPaymentInspection{
		PaymentStatus: "paid", Currency: "EUR", AmountTotalMinor: purchase.PriceMinor,
	}}
	items, err := f.svc.Reconcile(ctx, &f.user)
	if err != nil {
		t.Fatal(err)
	}
	want := "withdrawal_refund_attempt_provider_missing:" + string(attempt.ID)
	if len(items) != 1 || !strings.Contains(strings.Join(items[0].Mismatches, ","), want) {
		t.Fatalf("mismatches = %v, want %q", items, want)
	}
}

func int64ptr(v int64) *int64 { return &v }
