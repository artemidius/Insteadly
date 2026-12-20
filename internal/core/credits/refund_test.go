package credits

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type fakeRefunder struct {
	mu      sync.Mutex
	calls   []domain.PackRefundInput
	results []domain.PackRefundResult
	errs    []error
}

func (f *fakeRefunder) CreatePackRefund(_ context.Context, in domain.PackRefundInput) (domain.PackRefundResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	index := len(f.calls)
	f.calls = append(f.calls, in)
	if index < len(f.errs) && f.errs[index] != nil {
		return domain.PackRefundResult{}, f.errs[index]
	}
	var result domain.PackRefundResult
	if index < len(f.results) {
		result = f.results[index]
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

func TestWithdrawalRefundFailureKeepsHoldAndAllowsExplicitRetry(t *testing.T) {
	f := newFixture(t, "at-vienna")
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "refund-failure")
	req := submitApprovedWithdrawal(t, f, purchase.ID, "refund-failure")
	refunder := &fakeRefunder{results: []domain.PackRefundResult{
		{RefundID: "re_attempt", Status: "failed"},
		{RefundID: "re_attempt", Status: "succeeded"},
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
	// An explicit retry (new operator key), again confirmed, may still succeed. The
	// adapter reuses the request-derived provider idempotency key for both attempts.
	settled, err := executeRefund(t, f, req.ID, "retry-succeeded")
	if err != nil || settled.Status != domain.WithdrawalRefunded {
		t.Fatalf("retry = %+v err=%v", settled, err)
	}
	if refunder.callCount() != 2 {
		t.Fatalf("provider calls = %d, want 2", refunder.callCount())
	}
	if refunds := refundsForRequest(t, f, req.ID); len(refunds) != 1 || refunds[0].ProviderRefundID != "re_attempt" || refunds[0].Status != "succeeded" {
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

func int64ptr(v int64) *int64 { return &v }
