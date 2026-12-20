//go:build postgres

package postgres_test

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func TestStage7CWithdrawalRecordsHoldsAndProviderResultParity(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	user, err := store.CreateUser(ctx, "pg-withdrawal@example.test", "not-a-real-hash")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	cat, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	svc := &credits.Service{
		Store: store, Catalogue: cat, Payments: pgFakePackPayments{}, Requests: store,
		Mode: domain.PaymentModeTest, Now: func() time.Time { return now },
		Withdrawals: &credits.WithdrawalGate{
			PolicyVersion: "policy-final-1", TermsVersion: "terms-final-1",
			WindowDays: 14, CalculationVersion: credits.WithdrawalCalculationVersion,
		},
	}
	checkout, err := svc.Checkout(ctx, credits.CheckoutInput{
		UserID: user.ID, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: "pg-withdrawal-checkout",
	})
	if err != nil {
		t.Fatalf("Checkout: %v", err)
	}
	purchase, err := svc.Purchase(ctx, user.ID, checkout.PurchaseID)
	if err != nil {
		t.Fatal(err)
	}
	subtotal, tax, total := purchase.PriceMinor, int64(0), purchase.PriceMinor
	if err := svc.ApplyPaymentEvent(ctx, domain.PackPaymentEvent{
		EventID: "evt_pg_withdrawal_paid", Type: "checkout.session.completed", PurchaseID: &purchase.ID,
		SessionID: purchase.StripeCheckoutSessionID, PaymentIntentID: "pi_pg_withdrawal", Paid: true,
		PaymentStatus: "paid", AmountSubtotalMinor: &subtotal, AmountTaxMinor: &tax,
		AmountTotalMinor: &total, Currency: "EUR", OccurredAt: now,
	}); err != nil {
		t.Fatalf("ApplyPaymentEvent: %v", err)
	}
	req, duplicate, err := svc.SubmitWithdrawal(ctx, credits.WithdrawalRequestInput{
		UserID: user.ID, PurchaseID: purchase.ID, IdempotencyKey: "pg-withdrawal-1",
	})
	if err != nil || duplicate {
		t.Fatalf("SubmitWithdrawal = %+v duplicate=%v err=%v", req, duplicate, err)
	}
	again, duplicate, err := svc.SubmitWithdrawal(ctx, credits.WithdrawalRequestInput{
		UserID: user.ID, PurchaseID: purchase.ID, IdempotencyKey: "pg-withdrawal-1",
	})
	if err != nil || !duplicate || again.ID != req.ID || again.ReceiptReference != req.ReceiptReference {
		t.Fatalf("duplicate = %+v duplicate=%v err=%v", again, duplicate, err)
	}
	if _, _, err := svc.SubmitWithdrawal(ctx, credits.WithdrawalRequestInput{
		UserID: user.ID, PurchaseID: purchase.ID, IdempotencyKey: "pg-withdrawal-2",
	}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("conflicting request err = %v", err)
	}
	balance, err := svc.Balance(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if balance.Held != 5 || balance.Available != 0 {
		t.Fatalf("held balance = %+v", balance)
	}
	approved, err := svc.ApproveWithdrawal(ctx, credits.WithdrawalDecisionInput{
		UserID: user.ID, RequestID: req.ID, Actor: "pg-operator", Reason: "approved",
		IdempotencyKey: "pg-approve",
	})
	if err != nil {
		t.Fatalf("ApproveWithdrawal: %v", err)
	}
	if approved.Status != domain.WithdrawalApproved || approved.RefundAmountMinor != 399 {
		t.Fatalf("approved = %+v", approved)
	}
	// The operator idempotency key is stored on the Postgres audit event: the same key
	// replays the approval, while reuse for another action or request conflicts.
	replayed, err := svc.ApproveWithdrawal(ctx, credits.WithdrawalDecisionInput{
		UserID: user.ID, RequestID: req.ID, Actor: "pg-operator", Reason: "approved",
		IdempotencyKey: "pg-approve",
	})
	if err != nil || replayed.ID != approved.ID || replayed.Status != approved.Status {
		t.Fatalf("approve replay = %+v err=%v", replayed, err)
	}
	if _, err := svc.RejectWithdrawal(ctx, credits.WithdrawalDecisionInput{
		UserID: user.ID, RequestID: req.ID, Actor: "pg-operator", Reason: "wrong action",
		IdempotencyKey: "pg-approve",
	}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("same key for reject err = %v", err)
	}
	secondCheckout, err := svc.Checkout(ctx, credits.CheckoutInput{
		UserID: user.ID, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: "pg-withdrawal-second",
	})
	if err != nil {
		t.Fatalf("second Checkout: %v", err)
	}
	secondPurchase, err := svc.Purchase(ctx, user.ID, secondCheckout.PurchaseID)
	if err != nil {
		t.Fatal(err)
	}
	secondSubtotal, secondTax, secondTotal := secondPurchase.PriceMinor, int64(0), secondPurchase.PriceMinor
	if err := svc.ApplyPaymentEvent(ctx, domain.PackPaymentEvent{
		EventID: "evt_pg_withdrawal_second_paid", Type: "checkout.session.completed",
		PurchaseID: &secondPurchase.ID, SessionID: secondPurchase.StripeCheckoutSessionID,
		PaymentIntentID: "pi_pg_withdrawal_second", Paid: true, PaymentStatus: "paid",
		AmountSubtotalMinor: &secondSubtotal, AmountTaxMinor: &secondTax,
		AmountTotalMinor: &secondTotal, Currency: "EUR", OccurredAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	secondReq, _, err := svc.SubmitWithdrawal(ctx, credits.WithdrawalRequestInput{
		UserID: user.ID, PurchaseID: secondPurchase.ID, IdempotencyKey: "pg-withdrawal-second-request",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApproveWithdrawal(ctx, credits.WithdrawalDecisionInput{
		UserID: user.ID, RequestID: secondReq.ID, Actor: "pg-operator", Reason: "wrong request",
		IdempotencyKey: "pg-approve",
	}); !errors.Is(err, ports.ErrConflict) {
		t.Fatalf("same key for another request err = %v", err)
	}
	settled, err := svc.RecordProviderRefund(ctx, credits.ProviderRefundInput{
		UserID: user.ID, RequestID: req.ID, ProviderRefundID: "re_pg_1", AmountMinor: 399,
		Currency: "EUR", Status: "succeeded", Actor: "pg-operator", Reason: "provider confirmed",
		IdempotencyKey: "pg-refund",
	})
	if err != nil || settled.Status != domain.WithdrawalRefunded {
		t.Fatalf("RecordProviderRefund = %+v err=%v", settled, err)
	}
	if _, err := svc.RecordProviderRefund(ctx, credits.ProviderRefundInput{
		UserID: user.ID, RequestID: req.ID, ProviderRefundID: "re_pg_1", AmountMinor: 399,
		Currency: "EUR", Status: "succeeded", Actor: "pg-operator", Reason: "provider confirmed",
		IdempotencyKey: "pg-refund",
	}); err != nil {
		t.Fatalf("replay RecordProviderRefund: %v", err)
	}
	ledger, _, err := svc.Ledger(ctx, user.ID, 100, "")
	if err != nil {
		t.Fatal(err)
	}
	refunds := 0
	for _, entry := range ledger {
		if entry.Kind == domain.CreditRefund && entry.IdempotencyKey == "withdrawal_refund:"+string(req.ID) {
			refunds++
		}
	}
	if refunds != 1 {
		t.Fatalf("withdrawal credit cancellations = %d, want 1", refunds)
	}
	events, err := svc.WithdrawalEvents(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	firstEvents := 0
	actions := map[string]int{}
	for _, event := range events {
		if event.RequestID != req.ID {
			continue
		}
		firstEvents++
		actions[event.Action]++
	}
	if firstEvents != 4 {
		t.Fatalf("first request events = %+v, want requested/approved/provider result/refunded", events)
	}
	if actions["requested"] != 1 || actions["approved"] != 1 || actions["provider_refund_recorded"] != 1 || actions["refunded"] != 1 {
		t.Fatalf("event actions = %+v", actions)
	}
	requests, err := svc.WithdrawalRequests(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(requests) != 2 {
		t.Fatalf("requests = %+v, want the refunded request and the second active request", requests)
	}
	foundRefunded := false
	for _, request := range requests {
		if request.ID == req.ID {
			foundRefunded = request.Status == domain.WithdrawalRefunded
		}
	}
	if !foundRefunded {
		t.Fatalf("requests = %+v, want first refunded", requests)
	}

	// Durable refund attempt: an ambiguous provider error blocks abandonment until a
	// signed success settles the second request and its attempt is persisted as succeeded.
	approvedSecond, err := svc.ApproveWithdrawal(ctx, credits.WithdrawalDecisionInput{
		UserID: user.ID, RequestID: secondReq.ID, Actor: "pg-operator", Reason: "approve second",
		IdempotencyKey: "pg-approve-second",
	})
	if err != nil {
		t.Fatalf("approve second request: %v", err)
	}
	svc.Refunder = pgFailingRefunder{}
	if _, err := svc.ExecuteWithdrawalRefund(ctx, credits.WithdrawalRefundInput{
		UserID: user.ID, RequestID: secondReq.ID, Actor: "pg-operator", Reason: "ambiguous call",
		IdempotencyKey: "pg-attempt-1", Confirm: true,
	}); err == nil {
		t.Fatal("ambiguous provider error reported as success")
	}
	attempts, err := svc.WithdrawalRefundAttempts(ctx, user.ID)
	if err != nil || len(attempts) != 1 || attempts[0].RequestID != secondReq.ID ||
		attempts[0].State != domain.RefundAttemptInProgress ||
		attempts[0].OperatorIdempotencyKey != "pg-attempt-1" {
		t.Fatalf("attempt after ambiguous error = %+v err=%v", attempts, err)
	}
	if _, err := svc.RejectWithdrawal(ctx, credits.WithdrawalDecisionInput{
		UserID: user.ID, RequestID: secondReq.ID, Actor: "pg-operator", Reason: "abandon in flight",
		IdempotencyKey: "pg-reject-attempt",
	}); !errors.Is(err, ports.ErrWithdrawalBlocked) {
		t.Fatalf("reject with in-progress attempt err = %v", err)
	}
	secondAmount := approvedSecond.RefundAmountMinor
	attemptID := attempts[0].ID
	if err := svc.ApplyPaymentEvent(ctx, domain.PackPaymentEvent{
		EventID: "evt_pg_second_signed_success", Type: "refund.updated", PurchaseID: &secondPurchase.ID,
		PaymentIntentID: secondPurchase.StripePaymentIntentID, ProviderRefundID: "re_pg_second",
		ProviderRefundStatus: "succeeded", ProviderRefundAmountMinor: &secondAmount, Currency: "EUR",
		WithdrawalRequestID: &secondReq.ID, WithdrawalRefundAttemptID: &attemptID,
		OccurredAt: now,
	}); err != nil {
		t.Fatalf("signed success after ambiguous attempt: %v", err)
	}
	attempts, err = svc.WithdrawalRefundAttempts(ctx, user.ID)
	if err != nil || len(attempts) != 1 || attempts[0].State != domain.RefundAttemptSucceeded ||
		attempts[0].ProviderRefundID != "re_pg_second" {
		t.Fatalf("attempt after signed success = %+v err=%v", attempts, err)
	}
	secondRequest, err := svc.WithdrawalRequest(ctx, user.ID, secondReq.ID)
	if err != nil || secondRequest.Status != domain.WithdrawalRefunded {
		t.Fatalf("second request after signed success = %+v err=%v", secondRequest, err)
	}

	// The financial audit trail is append-only at the database level, not just by
	// application convention.
	conn, err := connectForTest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var eventID string
	if err := conn.QueryRow(ctx, `SELECT id FROM withdrawal_request_events
		WHERE request_id=$1 AND action='requested'`, string(req.ID)).Scan(&eventID); err != nil {
		t.Fatalf("select withdrawal event: %v", err)
	}
	if _, err := conn.Exec(ctx, `UPDATE withdrawal_request_events SET reason='tampered' WHERE id=$1`, eventID); err == nil {
		t.Fatal("withdrawal event update succeeded; trigger missing")
	}
	if _, err := conn.Exec(ctx, `DELETE FROM withdrawal_request_events WHERE id=$1`, eventID); err == nil {
		t.Fatal("withdrawal event delete succeeded; trigger missing")
	}
	var eventCount int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM withdrawal_request_events WHERE request_id=$1`, string(req.ID)).Scan(&eventCount); err != nil {
		t.Fatal(err)
	}
	if eventCount != 4 {
		t.Fatalf("withdrawal events after rejected mutation = %d, want 4", eventCount)
	}
}

type pgFailingRefunder struct{}

func (pgFailingRefunder) CreatePackRefund(context.Context, domain.PackRefundInput) (domain.PackRefundResult, error) {
	return domain.PackRefundResult{}, errors.New("provider timeout")
}

func TestPostgresRefundTransactionTimeoutsAreNotBelowTheCommandTimeout(t *testing.T) {
	ctx := context.Background()
	conn, err := connectForTest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	for _, setting := range []string{"statement_timeout", "idle_in_transaction_session_timeout"} {
		var raw string
		if err := conn.QueryRow(ctx, `SELECT setting FROM pg_settings WHERE name = $1`, setting).Scan(&raw); err != nil {
			t.Fatalf("read %s: %v", setting, err)
		}
		ms, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			t.Fatalf("%s setting %q: %v", setting, raw, err)
		}
		// The explicit refund provider call holds the per-user transaction up to the CLI's
		// 30s command timeout. 0 disables the timeout; otherwise it must exceed 30s.
		if ms != 0 && ms <= 30000 {
			t.Fatalf("Postgres %s = %dms; must be disabled (0) or above the 30s refund command timeout", setting, ms)
		}
	}
}
