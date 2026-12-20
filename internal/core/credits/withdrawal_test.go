package credits

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func openWithdrawalGate(f *fixture) {
	f.svc.Withdrawals = &WithdrawalGate{
		PolicyVersion: "policy-final-1", TermsVersion: "terms-final-1",
		WindowDays: 14, CalculationVersion: WithdrawalCalculationVersion,
	}
}

func submitWithdrawal(t *testing.T, f *fixture, purchaseID domain.PurchaseID, key string) domain.WithdrawalRequest {
	t.Helper()
	req, duplicate, err := f.svc.SubmitWithdrawal(context.Background(), WithdrawalRequestInput{
		UserID: f.user, PurchaseID: purchaseID, IdempotencyKey: key,
	})
	if err != nil {
		t.Fatalf("SubmitWithdrawal: %v", err)
	}
	if duplicate {
		t.Fatalf("unexpected duplicate for %s", key)
	}
	return req
}

func approveWithdrawal(t *testing.T, f *fixture, requestID domain.WithdrawalRequestID) domain.WithdrawalRequest {
	t.Helper()
	req, err := f.svc.ApproveWithdrawal(context.Background(), WithdrawalDecisionInput{
		UserID: f.user, RequestID: requestID, Actor: "operator-1", Reason: "approved test",
		IdempotencyKey: "approve-" + string(requestID),
	})
	if err != nil {
		t.Fatalf("ApproveWithdrawal: %v", err)
	}
	return req
}

func applyRefundEvent(t *testing.T, f *fixture, p domain.Purchase, eventID string, refunded int64) {
	t.Helper()
	ev := domain.PackPaymentEvent{
		EventID: eventID, Type: "charge.refunded", PurchaseID: &p.ID,
		PaymentIntentID: p.StripePaymentIntentID, RefundedAmountMinor: &refunded,
		OccurredAt: *f.now,
	}
	if err := f.svc.ApplyPaymentEvent(context.Background(), ev); err != nil {
		t.Fatalf("ApplyPaymentEvent refund: %v", err)
	}
}

func ledgerRefundEntries(t *testing.T, f *fixture) []domain.CreditLedgerEntry {
	t.Helper()
	var out []domain.CreditLedgerEntry
	err := f.svc.Store.WithUserLock(context.Background(), f.user, func(tx ports.CreditTx) error {
		entries, err := tx.ListLedger(f.user)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Kind == domain.CreditRefund {
				out = append(out, entry)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestWithdrawalGateClosedLeavesNoRouteOrRecords(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	purchase := f.paidPurchase(t, "gate-closed")
	if _, _, err := f.svc.SubmitWithdrawal(ctx, WithdrawalRequestInput{
		UserID: f.user, PurchaseID: purchase.ID, IdempotencyKey: "closed",
	}); !errors.Is(err, ports.ErrWithdrawalsClosed) {
		t.Fatalf("closed gate submit err = %v", err)
	}
	if _, err := f.svc.WithdrawalRequests(ctx, f.user); !errors.Is(err, ports.ErrWithdrawalsClosed) {
		t.Fatalf("closed gate list err = %v", err)
	}
	all, err := f.store.ListAllWithdrawalRequests(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 0 {
		t.Fatalf("closed gate created records: %+v", all)
	}
}

func TestWithdrawalOwnershipIdempotencyAndConflictingRequest(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "owner-idem")
	req := submitWithdrawal(t, f, purchase.ID, "idem-1")

	// A cross-user purchase id is not found, never leaked.
	if _, _, err := f.svc.SubmitWithdrawal(ctx, WithdrawalRequestInput{
		UserID: f.other, PurchaseID: purchase.ID, IdempotencyKey: "other",
	}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("cross-user submit err = %v", err)
	}
	// The same client key returns the same request/receipt without a second receipt.
	again, duplicate, err := f.svc.SubmitWithdrawal(ctx, WithdrawalRequestInput{
		UserID: f.user, PurchaseID: purchase.ID, IdempotencyKey: "idem-1",
	})
	if err != nil || !duplicate || again.ID != req.ID || again.ReceiptReference != req.ReceiptReference {
		t.Fatalf("duplicate submit = %+v duplicate=%v err=%v", again, duplicate, err)
	}
	// A different key while the first request is active is a conflict.
	if _, _, err := f.svc.SubmitWithdrawal(ctx, WithdrawalRequestInput{
		UserID: f.user, PurchaseID: purchase.ID, IdempotencyKey: "idem-2",
	}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("conflicting active submit err = %v", err)
	}
	list, err := f.svc.WithdrawalRequests(ctx, f.user)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ReceiptReference != req.ReceiptReference {
		t.Fatalf("owner requests = %+v", list)
	}
	events, err := f.svc.WithdrawalEvents(ctx, f.user)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Action != "requested" || events[0].ActorKind != "owner" {
		t.Fatalf("events = %+v", events)
	}
	// Another user's request read is not found.
	if _, err := f.svc.WithdrawalRequest(ctx, f.other, req.ID); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("cross-user request read err = %v", err)
	}
}

func TestWithdrawalHoldBlocksReservationsAndWaitsForSettlement(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "hold")
	requestID := f.addRequest("req-hold", "at-vienna")
	reservation := f.reserve(t, "reserve-before-request", string(requestID))

	req := submitWithdrawal(t, f, purchase.ID, "hold-1")
	// No new reservation may use the held lot.
	if _, err := f.svc.Reserve(ctx, ReserveInput{
		UserID: f.user, RequestID: requestID, Actor: "test", Reason: "test", IdempotencyKey: "reserve-during-hold",
	}); err == nil {
		t.Fatal("reservation during withdrawal hold succeeded")
	}
	balance := balanceFor(t, f.svc, f.user)
	if balance.Reserved != 1 || balance.Available != 0 || balance.Held != 4 {
		t.Fatalf("held balance = %+v", balance)
	}
	if _, err := f.svc.ApproveWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: req.ID, Actor: "operator-1", Reason: "approve", IdempotencyKey: "approve-blocked",
	}); !errors.Is(err, ports.ErrWithdrawalBlocked) {
		t.Fatalf("approval with open reservation err = %v", err)
	}
	if _, err := f.svc.Consume(ctx, ConsumeInput{
		UserID: f.user, ReservationID: reservation.ID, Actor: "system", Reason: "call connected",
		IdempotencyKey: "consume-hold",
	}); err != nil {
		t.Fatal(err)
	}
	approved := approveWithdrawal(t, f, req.ID)
	if approved.Status != domain.WithdrawalApproved || approved.UnusedCredits != 4 ||
		approved.ConsumedCredits != 1 || approved.RefundAmountMinor != 319 ||
		approved.CalculationVersion != WithdrawalCalculationVersion {
		t.Fatalf("approved = %+v", approved)
	}
	// Approval never refunds or cancels credits by itself.
	if refunds, err := f.svc.WithdrawalRefunds(ctx, f.user); err != nil || len(refunds) != 0 {
		t.Fatalf("approval created provider refunds: %+v err=%v", refunds, err)
	}
	if got := ledgerRefundEntries(t, f); len(got) != 0 {
		t.Fatalf("approval cancelled credits: %+v", got)
	}
	if got := balanceFor(t, f.svc, f.user); got.Held != 4 || got.Available != 0 {
		t.Fatalf("hold not kept after approval: %+v", got)
	}
	// A provider-confirmed success is the only path that cancels the unused credits.
	settled, err := f.svc.RecordProviderRefund(ctx, ProviderRefundInput{
		UserID: f.user, RequestID: req.ID, ProviderRefundID: "re_hold_1", AmountMinor: 319,
		Currency: "EUR", Status: "succeeded", Actor: "operator-1", Reason: "provider confirmed",
		IdempotencyKey: "refund-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if settled.Status != domain.WithdrawalRefunded {
		t.Fatalf("settled = %+v", settled)
	}
	refunds := ledgerRefundEntries(t, f)
	if len(refunds) != 1 || refunds[0].Credits != 4 || refunds[0].IdempotencyKey != "withdrawal_refund:"+string(req.ID) {
		t.Fatalf("credit cancellation = %+v", refunds)
	}
	if got := balanceFor(t, f.svc, f.user); got.Available != 0 || got.Held != 0 {
		t.Fatalf("balance after cancellation = %+v", got)
	}
	// Replaying the provider result does not append a second cancellation or event.
	if _, err := f.svc.RecordProviderRefund(ctx, ProviderRefundInput{
		UserID: f.user, RequestID: req.ID, ProviderRefundID: "re_hold_1", AmountMinor: 319,
		Currency: "EUR", Status: "succeeded", Actor: "operator-1", Reason: "provider confirmed",
		IdempotencyKey: "refund-1",
	}); err != nil {
		t.Fatal(err)
	}
	if got := ledgerRefundEntries(t, f); len(got) != 1 {
		t.Fatalf("duplicate provider result appended cancellation: %+v", got)
	}
}

func TestWithdrawalCalculationBoundaries(t *testing.T) {
	t.Run("partial use rounds down", func(t *testing.T) {
		f := newFixture(t, "at-vienna")
		ctx := context.Background()
		openWithdrawalGate(f)
		purchase := f.paidPurchase(t, "partial-use")
		requestID := f.addRequest("req-partial", "at-vienna")
		res := f.reserve(t, "reserve-a", string(requestID))
		if _, err := f.svc.Consume(ctx, ConsumeInput{
			UserID: f.user, ReservationID: res.ID, Actor: "system", Reason: "connected", IdempotencyKey: "consume-a",
		}); err != nil {
			t.Fatal(err)
		}
		res2 := f.reserve(t, "reserve-b", string(requestID))
		if _, err := f.svc.Consume(ctx, ConsumeInput{
			UserID: f.user, ReservationID: res2.ID, Actor: "system", Reason: "connected", IdempotencyKey: "consume-b",
		}); err != nil {
			t.Fatal(err)
		}
		req := submitWithdrawal(t, f, purchase.ID, "partial")
		approved := approveWithdrawal(t, f, req.ID)
		// 399 * 3 / 5 = 239.4, floor 239.
		if approved.UnusedCredits != 3 || approved.ConsumedCredits != 2 || approved.RefundAmountMinor != 239 {
			t.Fatalf("partial calculation = %+v", approved)
		}
	})

	t.Run("expired credits are not refundable", func(t *testing.T) {
		f := newFixture(t, "at-vienna")
		openWithdrawalGate(f)
		purchase := f.paidPurchase(t, "expired")
		req := submitWithdrawal(t, f, purchase.ID, "expired-1")
		f.advance(40 * 24 * time.Hour)
		approved := approveWithdrawal(t, f, req.ID)
		if approved.Status != domain.WithdrawalClosedNoRefund || approved.RefundAmountMinor != 0 ||
			approved.UnusedCredits != 0 || approved.ExpiredCredits != 5 {
			t.Fatalf("expired calculation = %+v", approved)
		}
		if got := ledgerRefundEntries(t, f); len(got) != 0 {
			t.Fatalf("no-refund close cancelled credits: %+v", got)
		}
	})

	t.Run("prior refund caps and tax gross is used", func(t *testing.T) {
		f := newFixture(t, "at-vienna")
		openWithdrawalGate(f)
		purchase := f.paidPurchase(t, "prior-refund")
		applyRefundEvent(t, f, purchase, "evt_partial_refund", 100)
		req := submitWithdrawal(t, f, purchase.ID, "prior-refund")
		approved := approveWithdrawal(t, f, req.ID)
		// 399 unused share capped by remaining 399 - 100 = 299.
		if approved.PriorRefundedMinor != 100 || approved.CapturedGrossMinor != 399 ||
			approved.RefundAmountMinor != 299 {
			t.Fatalf("prior refund calculation = %+v", approved)
		}
	})

	t.Run("captured gross includes tax", func(t *testing.T) {
		f := newFixture(t, "at-vienna")
		openWithdrawalGate(f)
		purchase := f.paidPurchase(t, "tax-gross")
		subtotal := purchase.PriceMinor
		tax := int64(101)
		total := subtotal + tax
		if err := f.svc.ApplyPaymentEvent(context.Background(), domain.PackPaymentEvent{
			EventID: "evt_charge_tax", Type: "charge.succeeded", PurchaseID: &purchase.ID,
			PaymentIntentID: purchase.StripePaymentIntentID, AmountSubtotalMinor: &subtotal,
			AmountTaxMinor: &tax, AmountTotalMinor: &total, Currency: "EUR", OccurredAt: *f.now,
		}); err != nil {
			t.Fatal(err)
		}
		req := submitWithdrawal(t, f, purchase.ID, "tax-gross")
		approved := approveWithdrawal(t, f, req.ID)
		if approved.CapturedGrossMinor != 500 || approved.RefundAmountMinor != 500 {
			t.Fatalf("tax gross calculation = %+v", approved)
		}
	})
}

func TestWithdrawalManualReviewAndBlockedPurchase(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "outside-window")
	f.advance(15 * 24 * time.Hour)
	req := submitWithdrawal(t, f, purchase.ID, "outside-window")
	if req.Status != domain.WithdrawalManualReview || !req.Status.Active() {
		t.Fatalf("outside-window request = %+v", req)
	}
	// A purchase in needs_review routes to manual review and blocks approval.
	blocked := f.paidPurchase(t, "needs-review")
	if err := f.svc.Store.WithUserLock(ctx, f.user, func(tx ports.CreditTx) error {
		p, err := tx.GetPurchase(blocked.ID)
		if err != nil {
			return err
		}
		p.Status = domain.PurchaseNeedsReview
		return tx.UpdatePurchase(p)
	}); err != nil {
		t.Fatal(err)
	}
	blockedReq := submitWithdrawal(t, f, blocked.ID, "needs-review")
	if blockedReq.Status != domain.WithdrawalManualReview {
		t.Fatalf("needs_review request = %+v", blockedReq)
	}
	if _, err := f.svc.ApproveWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: blockedReq.ID, Actor: "operator-1", Reason: "approve", IdempotencyKey: "approve-needs-review",
	}); !errors.Is(err, ports.ErrWithdrawalBlocked) {
		t.Fatalf("needs_review approval err = %v", err)
	}
	// Rejection releases the hold without touching the ledger.
	rejected, err := f.svc.RejectWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: blockedReq.ID, Actor: "operator-1", Reason: "reviewed", IdempotencyKey: "reject-needs-review",
	})
	if err != nil || rejected.Status != domain.WithdrawalRejected {
		t.Fatalf("reject = %+v err=%v", rejected, err)
	}
	if got := ledgerRefundEntries(t, f); len(got) != 0 {
		t.Fatalf("rejection touched ledger: %+v", got)
	}
}

func TestWithdrawalFailedProviderResultKeepsHoldUntilClosed(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "failed-refund")
	req := submitWithdrawal(t, f, purchase.ID, "failed-refund")
	approveWithdrawal(t, f, req.ID)
	if _, err := f.svc.RecordProviderRefund(ctx, ProviderRefundInput{
		UserID: f.user, RequestID: req.ID, ProviderRefundID: "re_failed_1", AmountMinor: 399,
		Currency: "EUR", Status: "failed", Actor: "operator-1", Reason: "declined",
		IdempotencyKey: "refund-failed",
	}); err != nil {
		t.Fatal(err)
	}
	current, err := f.svc.WithdrawalRequest(ctx, f.user, req.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != domain.WithdrawalApproved {
		t.Fatalf("failed result changed request state: %+v", current)
	}
	if got := balanceFor(t, f.svc, f.user); got.Held != 5 || got.Available != 0 {
		t.Fatalf("failed result released hold: %+v", got)
	}
	if got := ledgerRefundEntries(t, f); len(got) != 0 {
		t.Fatalf("failed result cancelled credits: %+v", got)
	}
	if _, err := f.svc.RejectWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: req.ID, Actor: "operator-1", Reason: "abandoned after failure",
		IdempotencyKey: "reject-failed",
	}); err != nil {
		t.Fatal(err)
	}
	if got := balanceFor(t, f.svc, f.user); got.Held != 0 || got.Available != 5 {
		t.Fatalf("abandoned hold not released: %+v", got)
	}
}

func TestWithdrawalFullRefundWebhookAndProviderSuccessAreIdempotent(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "ordering")
	req := submitWithdrawal(t, f, purchase.ID, "ordering")
	approveWithdrawal(t, f, req.ID)
	// The full-refund webhook arrives first and revokes the available credits.
	applyRefundEvent(t, f, purchase, "evt_full_refund", 399)
	if got := ledgerRefundEntries(t, f); len(got) != 1 {
		t.Fatalf("webhook refund entries = %+v", got)
	}
	// The provider success arrives afterwards; it must not append a second cancellation.
	settled, err := f.svc.RecordProviderRefund(ctx, ProviderRefundInput{
		UserID: f.user, RequestID: req.ID, ProviderRefundID: "re_ordering", AmountMinor: 399,
		Currency: "EUR", Status: "succeeded", Actor: "stripe", Reason: "provider confirmed",
		IdempotencyKey: "refund-ordering",
	})
	if err != nil {
		t.Fatal(err)
	}
	if settled.Status != domain.WithdrawalRefunded {
		t.Fatalf("settled = %+v", settled)
	}
	if got := ledgerRefundEntries(t, f); len(got) != 1 {
		t.Fatalf("ordering appended a second cancellation: %+v", got)
	}
	// A provider result with a different amount is refused.
	other := f.paidPurchase(t, "amount-mismatch")
	req2 := submitWithdrawal(t, f, other.ID, "amount-mismatch")
	approveWithdrawal(t, f, req2.ID)
	if _, err := f.svc.RecordProviderRefund(ctx, ProviderRefundInput{
		UserID: f.user, RequestID: req2.ID, ProviderRefundID: "re_wrong", AmountMinor: 1,
		Currency: "EUR", Status: "succeeded", Actor: "operator-1", Reason: "wrong", IdempotencyKey: "wrong",
	}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("amount mismatch err = %v", err)
	}
}

func TestWithdrawalOperatorEmailIntakeAndAuditTrail(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "email-intake")
	if _, _, err := f.svc.RecordOperatorWithdrawal(ctx, OperatorWithdrawalInput{
		UserID: f.user, PurchaseID: purchase.ID, Source: domain.WithdrawalSourceEmail,
		Actor: "operator-1", Reason: "email received", IdempotencyKey: "email-1",
	}); !errors.Is(err, ports.ErrInvalidInput) {
		t.Fatalf("missing evidence err = %v", err)
	}
	if _, _, err := f.svc.RecordOperatorWithdrawal(ctx, OperatorWithdrawalInput{
		UserID: f.user, PurchaseID: purchase.ID, Source: domain.WithdrawalSourceAccount,
		Evidence: "mail", Actor: "operator-1", Reason: "email received", IdempotencyKey: "email-2",
	}); !errors.Is(err, ports.ErrInvalidInput) {
		t.Fatalf("account source from operator err = %v", err)
	}
	req, duplicate, err := f.svc.RecordOperatorWithdrawal(ctx, OperatorWithdrawalInput{
		UserID: f.user, PurchaseID: purchase.ID, Source: domain.WithdrawalSourceEmail,
		Evidence: "email message id <withdrawal@example.test>", Actor: "operator-1",
		Reason: "email received", IdempotencyKey: "email-1",
	})
	if err != nil || duplicate {
		t.Fatalf("operator intake = %+v duplicate=%v err=%v", req, duplicate, err)
	}
	if req.Source != domain.WithdrawalSourceEmail || req.SourceEvidence == "" {
		t.Fatalf("operator source record = %+v", req)
	}
	approveWithdrawal(t, f, req.ID)
	events, err := f.svc.WithdrawalEvents(ctx, f.user)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 {
		t.Fatalf("audit trail = %+v", events)
	}
	actions := map[string]bool{}
	for _, event := range events {
		if event.ActorKind != "operator" {
			t.Fatalf("audit actor kind = %+v", event)
		}
		actions[event.Action] = true
	}
	if !actions["requested"] || !actions["approved"] {
		t.Fatalf("audit trail = %+v", events)
	}
	if req.PolicyVersion != "policy-final-1" || req.TermsVersion != "terms-final-1" {
		t.Fatalf("policy snapshot = %+v", req)
	}
}

func TestWithdrawalCrossModePurchaseIsNotFound(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "cross-mode")
	req := submitWithdrawal(t, f, purchase.ID, "cross-mode-1")
	approved := approveWithdrawal(t, f, req.ID)
	live := *f.svc
	live.Mode = domain.PaymentModeLive

	if _, _, err := live.SubmitWithdrawal(ctx, WithdrawalRequestInput{
		UserID: f.user, PurchaseID: purchase.ID, IdempotencyKey: "live-cross",
	}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("live submit against test purchase err = %v", err)
	}
	// Already-approved early returns must still enforce the active payment mode.
	if _, err := live.ApproveWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: req.ID, Actor: "operator-1", Reason: "cross-mode approve",
		IdempotencyKey: "live-approve-cross",
	}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("live approve against test purchase err = %v", err)
	}
	if _, err := live.RejectWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: req.ID, Actor: "operator-1", Reason: "cross-mode reject",
		IdempotencyKey: "live-reject-cross",
	}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("live reject against test purchase err = %v", err)
	}
	if _, err := live.RecordProviderRefund(ctx, ProviderRefundInput{
		UserID: f.user, RequestID: req.ID, ProviderRefundID: "re_cross_mode", AmountMinor: 399,
		Currency: "EUR", Status: "succeeded", Actor: "stripe", Reason: "cross-mode success",
		IdempotencyKey: "live-refund-cross",
	}); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("live provider result against test purchase err = %v", err)
	}
	if _, err := live.WithdrawalRequest(ctx, f.user, req.ID); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("live read of test withdrawal err = %v", err)
	}
	current, err := f.svc.WithdrawalRequest(ctx, f.user, req.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != approved.Status || current.Status != domain.WithdrawalApproved {
		t.Fatalf("cross-mode operator call changed test request: %+v", current)
	}
	if refunds, err := f.svc.WithdrawalRefunds(ctx, f.user); err != nil || len(refunds) != 0 {
		t.Fatalf("cross-mode provider result created refunds: %+v err=%v", refunds, err)
	}
	if got := ledgerRefundEntries(t, f); len(got) != 0 {
		t.Fatalf("cross-mode provider result cancelled credits: %+v", got)
	}
}

func TestWithdrawalPendingProviderRefundBlocksAbandonment(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "pending-refund")
	req := submitWithdrawal(t, f, purchase.ID, "pending-refund")
	approveWithdrawal(t, f, req.ID)
	if _, err := f.svc.RecordProviderRefund(ctx, ProviderRefundInput{
		UserID: f.user, RequestID: req.ID, ProviderRefundID: "re_pending_1", AmountMinor: 399,
		Currency: "EUR", Status: "pending", Actor: "operator-1", Reason: "submitted",
		IdempotencyKey: "pending-refund",
	}); err != nil {
		t.Fatal(err)
	}
	// Pending refunds keep the hold: the request cannot be abandoned while money may move.
	if _, err := f.svc.RejectWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: req.ID, Actor: "operator-1", Reason: "abandon pending",
		IdempotencyKey: "reject-pending",
	}); !errors.Is(err, ports.ErrWithdrawalBlocked) {
		t.Fatalf("reject with pending provider refund err = %v", err)
	}
	current, err := f.svc.WithdrawalRequest(ctx, f.user, req.ID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Status != domain.WithdrawalApproved {
		t.Fatalf("pending rejection changed state: %+v", current)
	}
	if got := balanceFor(t, f.svc, f.user); got.Held != 5 || got.Available != 0 {
		t.Fatalf("pending rejection released hold: %+v", got)
	}
	if got := ledgerRefundEntries(t, f); len(got) != 0 {
		t.Fatalf("pending rejection cancelled credits: %+v", got)
	}
	// The later provider success must still be accepted and cancel the unused credits.
	settled, err := f.svc.RecordProviderRefund(ctx, ProviderRefundInput{
		UserID: f.user, RequestID: req.ID, ProviderRefundID: "re_pending_1", AmountMinor: 399,
		Currency: "EUR", Status: "succeeded", Actor: "operator-1", Reason: "provider confirmed",
		IdempotencyKey: "pending-refund-success",
	})
	if err != nil || settled.Status != domain.WithdrawalRefunded {
		t.Fatalf("pending->success = %+v err=%v", settled, err)
	}
	if got := ledgerRefundEntries(t, f); len(got) != 1 {
		t.Fatalf("pending->success cancellations = %+v", got)
	}
	if _, err := f.svc.RejectWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: req.ID, Actor: "operator-1", Reason: "reject refunded",
		IdempotencyKey: "reject-refunded",
	}); !errors.Is(err, ports.ErrWithdrawalState) {
		t.Fatalf("reject after provider success err = %v", err)
	}

	// Pending then failed is the explicit abandon path.
	second := f.paidPurchase(t, "pending-failed")
	secondReq := submitWithdrawal(t, f, second.ID, "pending-failed")
	approveWithdrawal(t, f, secondReq.ID)
	if _, err := f.svc.RecordProviderRefund(ctx, ProviderRefundInput{
		UserID: f.user, RequestID: secondReq.ID, ProviderRefundID: "re_pending_failed", AmountMinor: 399,
		Currency: "EUR", Status: "pending", Actor: "operator-1", Reason: "submitted",
		IdempotencyKey: "pending-failed",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.RecordProviderRefund(ctx, ProviderRefundInput{
		UserID: f.user, RequestID: secondReq.ID, ProviderRefundID: "re_pending_failed", AmountMinor: 399,
		Currency: "EUR", Status: "failed", Actor: "operator-1", Reason: "declined",
		IdempotencyKey: "pending-failed-result",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.RejectWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: secondReq.ID, Actor: "operator-1", Reason: "abandon after failure",
		IdempotencyKey: "reject-after-failure",
	}); err != nil {
		t.Fatalf("reject after failed provider refund: %v", err)
	}
	if got := balanceFor(t, f.svc, f.user); got.Held != 0 || got.Available != 5 {
		t.Fatalf("failed refund hold not released correctly: %+v", got)
	}
}

func TestWithdrawalClosedNoRefundIsFinalAndRejectedCanBeReRequested(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	expired := f.paidPurchase(t, "closed-no-refund")
	req := submitWithdrawal(t, f, expired.ID, "closed-no-refund")
	f.advance(40 * 24 * time.Hour)
	closed := approveWithdrawal(t, f, req.ID)
	if closed.Status != domain.WithdrawalClosedNoRefund {
		t.Fatalf("expired request status = %q, want closed_no_refund", closed.Status)
	}
	if _, _, err := f.svc.SubmitWithdrawal(ctx, WithdrawalRequestInput{
		UserID: f.user, PurchaseID: expired.ID, IdempotencyKey: "closed-no-refund-new-key",
	}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("new request after closed_no_refund err = %v", err)
	}
	requests, err := f.svc.WithdrawalRequests(ctx, f.user)
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 1 || requests[0].ID != req.ID {
		t.Fatalf("closed_no_refund created a second receipt: %+v", requests)
	}

	// A rejected request is the documented re-requestable terminal case.
	rejectedPurchase := f.paidPurchase(t, "rejected-re-request")
	rejectedReq := submitWithdrawal(t, f, rejectedPurchase.ID, "rejected-re-request")
	if _, err := f.svc.RejectWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: rejectedReq.ID, Actor: "operator-1", Reason: "rejected",
		IdempotencyKey: "reject-re-request",
	}); err != nil {
		t.Fatal(err)
	}
	again, duplicate, err := f.svc.SubmitWithdrawal(ctx, WithdrawalRequestInput{
		UserID: f.user, PurchaseID: rejectedPurchase.ID, IdempotencyKey: "rejected-re-request-new-key",
	})
	if err != nil || duplicate || again.ID == rejectedReq.ID {
		t.Fatalf("re-request after rejected = %+v duplicate=%v err=%v", again, duplicate, err)
	}
}

func TestWithdrawalOperatorDecisionIdempotencyIsDurableAndAuditable(t *testing.T) {
	f := newFixture(t, "at-vienna")
	ctx := context.Background()
	openWithdrawalGate(f)
	purchase := f.paidPurchase(t, "operator-idempotency")
	req := submitWithdrawal(t, f, purchase.ID, "operator-idempotency")
	key := "approve-key-1"
	first, err := f.svc.ApproveWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: req.ID, Actor: "operator-1", Reason: "approved",
		IdempotencyKey: key,
	})
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := f.svc.ApproveWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: req.ID, Actor: "operator-1", Reason: "approved",
		IdempotencyKey: key,
	})
	if err != nil || replayed.ID != first.ID || replayed.Status != first.Status {
		t.Fatalf("approve replay = %+v err=%v", replayed, err)
	}
	// The same key cannot be reused for a different action.
	if _, err := f.svc.RejectWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: req.ID, Actor: "operator-1", Reason: "reject with approve key",
		IdempotencyKey: key,
	}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("same key for reject err = %v", err)
	}
	// A successful no-op approve on an already-approved request still consumes its key.
	if _, err := f.svc.ApproveWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: req.ID, Actor: "operator-1", Reason: "no-op approve",
		IdempotencyKey: "approve-noop-key",
	}); err != nil {
		t.Fatalf("no-op approve: %v", err)
	}
	// The same key cannot be applied to another request.
	other := f.paidPurchase(t, "operator-idempotency-other")
	otherReq := submitWithdrawal(t, f, other.ID, "operator-idempotency-other")
	if _, err := f.svc.ApproveWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: otherReq.ID, Actor: "operator-1", Reason: "approved",
		IdempotencyKey: key,
	}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("same key for another request err = %v", err)
	}
	if _, err := f.svc.RejectWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: otherReq.ID, Actor: "operator-1", Reason: "no-op key reuse",
		IdempotencyKey: "approve-noop-key",
	}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("no-op key reused on another request err = %v", err)
	}
	if _, err := f.svc.RejectWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: otherReq.ID, Actor: "operator-1", Reason: "rejected",
		IdempotencyKey: "reject-key-1",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.RejectWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: otherReq.ID, Actor: "operator-1", Reason: "rejected",
		IdempotencyKey: "reject-key-1",
	}); err != nil {
		t.Fatalf("reject replay: %v", err)
	}
	// A successful no-op reject also consumes its key.
	if _, err := f.svc.RejectWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: otherReq.ID, Actor: "operator-1", Reason: "no-op reject",
		IdempotencyKey: "reject-noop-key",
	}); err != nil {
		t.Fatalf("no-op reject: %v", err)
	}
	if _, err := f.svc.ApproveWithdrawal(ctx, WithdrawalDecisionInput{
		UserID: f.user, RequestID: req.ID, Actor: "operator-1", Reason: "no-op reject key reuse",
		IdempotencyKey: "reject-noop-key",
	}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("no-op reject key reused on another request err = %v", err)
	}
	events, err := f.svc.WithdrawalEvents(ctx, f.user)
	if err != nil {
		t.Fatal(err)
	}
	approvedEvents, rejectedEvents := 0, 0
	for _, event := range events {
		if event.Action == "approved" && event.RequestID == req.ID {
			approvedEvents++
			if event.IdempotencyKey != key {
				t.Fatalf("approved event idempotency key = %q", event.IdempotencyKey)
			}
		}
		if event.Action == "rejected" && event.RequestID == otherReq.ID {
			rejectedEvents++
		}
	}
	if approvedEvents != 1 || rejectedEvents != 1 {
		t.Fatalf("operator events approved=%d rejected=%d, want 1/1", approvedEvents, rejectedEvents)
	}
}
