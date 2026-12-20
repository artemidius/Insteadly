package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/config"
	corecredits "github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
)

func payCreditsPurchase(t *testing.T, h *creditsStage, userID domain.UserID, key string) domain.Purchase {
	t.Helper()
	ctx := context.Background()
	checkout, err := h.credits.Checkout(ctx, corecredits.CheckoutInput{
		UserID: userID, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: key,
	})
	if err != nil {
		t.Fatalf("Checkout: %v", err)
	}
	purchase, err := h.credits.Purchase(ctx, userID, checkout.PurchaseID)
	if err != nil {
		t.Fatal(err)
	}
	subtotal, tax, total := purchase.PriceMinor, int64(0), purchase.PriceMinor
	ev := domain.PackPaymentEvent{
		EventID: "evt_http_paid_" + string(purchase.ID), Type: "checkout.session.completed",
		PurchaseID: &purchase.ID, SessionID: purchase.StripeCheckoutSessionID,
		PaymentIntentID: "pi_http_" + string(purchase.ID), Paid: true, PaymentStatus: "paid",
		AmountSubtotalMinor: &subtotal, AmountTaxMinor: &tax, AmountTotalMinor: &total,
		Currency: purchase.Currency, OccurredAt: time.Now().UTC(),
	}
	if err := h.credits.ApplyPaymentEvent(ctx, ev); err != nil {
		t.Fatalf("ApplyPaymentEvent: %v", err)
	}
	paid, err := h.credits.Purchase(ctx, userID, purchase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if paid.Status != domain.PurchasePaid {
		t.Fatalf("purchase not paid: %+v", paid)
	}
	return paid
}

func TestWithdrawalRoutesAreUnmountedWhileGateIsClosed(t *testing.T) {
	h := newCreditsStage(t, nil)
	cookie := signInCredits(t, h, "uid-withdrawal-closed", "withdrawal-closed@example.test", "+43123456789")
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/credits/withdrawal-requests", ""},
		{http.MethodPost, "/api/v1/credits/purchases/some-purchase/withdrawal-requests",
			`{"idempotency_key":"k","id_token":"fake-id-token-uid-withdrawal-closed"}`},
	} {
		resp := creditsRequest(t, h, tc.method, tc.path, tc.body, cookie)
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s %s status = %d, want 404", tc.method, tc.path, resp.StatusCode)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "application/json") {
			t.Errorf("%s %s content-type = %q, want JSON 404", tc.method, tc.path, ct)
		}
		_ = resp.Body.Close()
	}
}

func TestWithdrawalHTTPRequiresFreshReauthAndOwnership(t *testing.T) {
	h := newCreditsStage(t, func(cfg *config.Config) { cfg.Withdrawals.Enabled = true })
	cookie := signInCredits(t, h, "uid-withdrawal-owner", "withdrawal-owner@example.test", "+43123456789")
	ctx := context.Background()
	owner, err := h.store.GetUserByEmail(ctx, "withdrawal-owner@example.test")
	if err != nil {
		t.Fatal(err)
	}
	purchase := payCreditsPurchase(t, h, owner.ID, "withdrawal-http")
	path := "/api/v1/credits/purchases/" + string(purchase.ID) + "/withdrawal-requests"
	fresh := "fake-id-token-uid-withdrawal-owner"

	// Missing reauthentication is rejected before any request is created.
	resp := creditsRequest(t, h, http.MethodPost, path, `{"idempotency_key":"no-reauth"}`, cookie)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("missing reauth status = %d, want 401", resp.StatusCode)
	}
	_ = resp.Body.Close()
	// A stale provider token fails the shared fresh-reauth rule.
	stale := testIdentity("uid-withdrawal-owner", "withdrawal-owner@example.test", time.Now().Add(-20*time.Minute))
	h.provider.AddToken("stale-withdrawal-token", stale)
	resp = creditsRequest(t, h, http.MethodPost, path, `{"idempotency_key":"stale","id_token":"stale-withdrawal-token"}`, cookie)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("stale reauth status = %d, want 401", resp.StatusCode)
	}
	_ = resp.Body.Close()
	// Client-supplied amounts or identifiers are not accepted by strict JSON.
	resp = creditsRequest(t, h, http.MethodPost, path,
		`{"idempotency_key":"amount","id_token":"`+fresh+`","amount_minor":1}`, cookie)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("owner-supplied amount status = %d, want 400", resp.StatusCode)
	}
	_ = resp.Body.Close()

	resp = creditsRequest(t, h, http.MethodPost, path,
		`{"idempotency_key":"withdraw-1","id_token":"`+fresh+`"}`, cookie)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("first withdrawal status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("withdrawal response cache-control = %q", resp.Header.Get("Cache-Control"))
	}
	var first creditWithdrawalView
	decodeCreditsBody(t, resp, &first)
	if first.ReceiptReference == "" || first.Status != "received" {
		t.Fatalf("withdrawal receipt = %+v", first)
	}
	// Duplicate key/submission returns the same receipt.
	resp = creditsRequest(t, h, http.MethodPost, path,
		`{"idempotency_key":"withdraw-1","id_token":"`+fresh+`"}`, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("duplicate withdrawal status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var duplicate creditWithdrawalView
	decodeCreditsBody(t, resp, &duplicate)
	if duplicate.ID != first.ID || duplicate.ReceiptReference != first.ReceiptReference {
		t.Fatalf("duplicate receipt = %+v, want %+v", duplicate, first)
	}
	// Different key while active is a conflict.
	resp = creditsRequest(t, h, http.MethodPost, path,
		`{"idempotency_key":"withdraw-2","id_token":"`+fresh+`"}`, cookie)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("conflicting withdrawal status = %d, want 409", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Balance exposes the legal gate and the held credits separately.
	resp = creditsRequest(t, h, http.MethodGet, "/api/v1/credits/balance", "", cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("balance status = %d", resp.StatusCode)
	}
	var balance creditsBalanceResponse
	decodeCreditsBody(t, resp, &balance)
	if !balance.WithdrawalsAvailable || balance.Held != 5 || balance.Available != 0 || balance.Reserved != 0 {
		t.Fatalf("held balance = %+v", balance)
	}

	// Another account cannot see or withdraw the owner's purchase (IDOR -> not found).
	otherCookie := signInCredits(t, h, "uid-withdrawal-other", "withdrawal-other@example.test", "+43123456780")
	resp = creditsRequest(t, h, http.MethodPost, path,
		`{"idempotency_key":"other-idor","id_token":"fake-id-token-uid-withdrawal-other"}`, otherCookie)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("cross-user withdrawal status = %d, want 404", resp.StatusCode)
	}
	_ = resp.Body.Close()
	resp = creditsRequest(t, h, http.MethodGet, "/api/v1/credits/withdrawal-requests", "", otherCookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("other list status = %d", resp.StatusCode)
	}
	var otherList []creditWithdrawalView
	decodeCreditsBody(t, resp, &otherList)
	if len(otherList) != 0 {
		t.Fatalf("other account saw withdrawal requests: %+v", otherList)
	}
	resp = creditsRequest(t, h, http.MethodGet, "/api/v1/credits/withdrawal-requests", "", cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("owner list status = %d", resp.StatusCode)
	}
	var ownerList []creditWithdrawalView
	decodeCreditsBody(t, resp, &ownerList)
	if len(ownerList) != 1 || ownerList[0].ReceiptReference != first.ReceiptReference {
		t.Fatalf("owner list = %+v", ownerList)
	}
}

func TestWithdrawalClosedNoRefundRefusesDirectAPIReRequest(t *testing.T) {
	h := newCreditsStage(t, func(cfg *config.Config) { cfg.Withdrawals.Enabled = true })
	uid := "uid-withdrawal-closed"
	cookie := signInCredits(t, h, uid, "withdrawal-closed-final@example.test", "+43123456789")
	ctx := context.Background()
	user, err := h.store.GetUserByEmail(ctx, "withdrawal-closed-final@example.test")
	if err != nil {
		t.Fatal(err)
	}
	checkout, err := h.credits.Checkout(ctx, corecredits.CheckoutInput{
		UserID: user.ID, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: "closed-no-refund-http",
	})
	if err != nil {
		t.Fatal(err)
	}
	purchase, err := h.credits.Purchase(ctx, user.ID, checkout.PurchaseID)
	if err != nil {
		t.Fatal(err)
	}
	subtotal, tax, total := purchase.PriceMinor, int64(0), purchase.PriceMinor
	// A payment old enough that the included lot has already expired: approval then closes
	// the request with closed_no_refund and no provider refund.
	if err := h.credits.ApplyPaymentEvent(ctx, domain.PackPaymentEvent{
		EventID: "evt_http_closed_no_refund", Type: "checkout.session.completed",
		PurchaseID: &purchase.ID, SessionID: purchase.StripeCheckoutSessionID,
		PaymentIntentID: "pi_http_closed_no_refund", Paid: true, PaymentStatus: "paid",
		AmountSubtotalMinor: &subtotal, AmountTaxMinor: &tax, AmountTotalMinor: &total,
		Currency: "EUR", OccurredAt: time.Now().UTC().AddDate(0, -2, 0),
	}); err != nil {
		t.Fatal(err)
	}
	request, _, err := h.credits.SubmitWithdrawal(ctx, corecredits.WithdrawalRequestInput{
		UserID: user.ID, PurchaseID: purchase.ID, IdempotencyKey: "closed-no-refund-http-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	closed, err := h.credits.ApproveWithdrawal(ctx, corecredits.WithdrawalDecisionInput{
		UserID: user.ID, RequestID: request.ID, Actor: "operator-1", Reason: "expired lot",
		IdempotencyKey: "closed-no-refund-http-approve",
	})
	if err != nil {
		t.Fatal(err)
	}
	if closed.Status != domain.WithdrawalClosedNoRefund || closed.RefundAmountMinor != 0 {
		t.Fatalf("closed request = %+v", closed)
	}
	path := "/api/v1/credits/purchases/" + string(purchase.ID) + "/withdrawal-requests"
	resp := creditsRequest(t, h, http.MethodPost, path,
		`{"idempotency_key":"closed-no-refund-http-2","id_token":"fake-id-token-`+uid+`"}`, cookie)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("direct API re-request after closed_no_refund status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	_ = resp.Body.Close()
	resp = creditsRequest(t, h, http.MethodGet, "/api/v1/credits/withdrawal-requests", "", cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d", resp.StatusCode)
	}
	var list []creditWithdrawalView
	decodeCreditsBody(t, resp, &list)
	if len(list) != 1 || list[0].ReceiptReference != closed.ReceiptReference {
		t.Fatalf("closed_no_refund created a second receipt: %+v", list)
	}
}

func TestWithdrawalHTTPExposesProviderRefundStatus(t *testing.T) {
	h := newCreditsStage(t, func(cfg *config.Config) { cfg.Withdrawals.Enabled = true })
	uid := "uid-withdrawal-refund-status"
	cookie := signInCredits(t, h, uid, "withdrawal-refund-status@example.test", "+43123456789")
	ctx := context.Background()
	owner, err := h.store.GetUserByEmail(ctx, "withdrawal-refund-status@example.test")
	if err != nil {
		t.Fatal(err)
	}
	purchase := payCreditsPurchase(t, h, owner.ID, "withdrawal-refund-status")
	request, _, err := h.credits.SubmitWithdrawal(ctx, corecredits.WithdrawalRequestInput{
		UserID: owner.ID, PurchaseID: purchase.ID, IdempotencyKey: "withdrawal-refund-status-request",
	})
	if err != nil {
		t.Fatal(err)
	}
	approved, err := h.credits.ApproveWithdrawal(ctx, corecredits.WithdrawalDecisionInput{
		UserID: owner.ID, RequestID: request.ID, Actor: "operator-1", Reason: "approved",
		IdempotencyKey: "withdrawal-refund-status-approve",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.credits.RecordProviderRefund(ctx, corecredits.ProviderRefundInput{
		UserID: owner.ID, RequestID: request.ID, ProviderRefundID: "re_http_status",
		AmountMinor: approved.RefundAmountMinor, Currency: "EUR", Status: "pending",
		Actor: "operator-1", Reason: "submitted", IdempotencyKey: "withdrawal-refund-status-pending",
	}); err != nil {
		t.Fatal(err)
	}
	resp := creditsRequest(t, h, http.MethodGet, "/api/v1/credits/withdrawal-requests", "", cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d", resp.StatusCode)
	}
	var views []creditWithdrawalView
	decodeCreditsBody(t, resp, &views)
	if len(views) != 1 || views[0].Status != "approved" || views[0].ProviderRefundStatus != "pending" {
		t.Fatalf("pending views = %+v", views)
	}
	if strings.Contains(readBodyFromViews(t, views), "re_http_status") {
		t.Fatal("owner view leaked a provider refund id")
	}
	if _, err := h.credits.RecordProviderRefund(ctx, corecredits.ProviderRefundInput{
		UserID: owner.ID, RequestID: request.ID, ProviderRefundID: "re_http_status",
		AmountMinor: approved.RefundAmountMinor, Currency: "EUR", Status: "succeeded",
		Actor: "stripe", Reason: "provider confirmed", IdempotencyKey: "withdrawal-refund-status-succeeded",
	}); err != nil {
		t.Fatal(err)
	}
	resp = creditsRequest(t, h, http.MethodGet, "/api/v1/credits/withdrawal-requests", "", cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list status = %d", resp.StatusCode)
	}
	views = nil
	decodeCreditsBody(t, resp, &views)
	if len(views) != 1 || views[0].Status != "refunded" || views[0].ProviderRefundStatus != "succeeded" {
		t.Fatalf("succeeded views = %+v", views)
	}
}

func readBodyFromViews(t *testing.T, views []creditWithdrawalView) string {
	t.Helper()
	data, err := json.Marshal(views)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestWithdrawalHTTPProviderRefundStatusHandlesMultipleRows(t *testing.T) {
	h := newCreditsStage(t, func(cfg *config.Config) { cfg.Withdrawals.Enabled = true })
	uid := "uid-withdrawal-multi-status"
	cookie := signInCredits(t, h, uid, "withdrawal-multi-status@example.test", "+43123456789")
	ctx := context.Background()
	owner, err := h.store.GetUserByEmail(ctx, "withdrawal-multi-status@example.test")
	if err != nil {
		t.Fatal(err)
	}
	purchase := payCreditsPurchase(t, h, owner.ID, "withdrawal-multi-status")
	request, _, err := h.credits.SubmitWithdrawal(ctx, corecredits.WithdrawalRequestInput{
		UserID: owner.ID, PurchaseID: purchase.ID, IdempotencyKey: "withdrawal-multi-status-request",
	})
	if err != nil {
		t.Fatal(err)
	}
	approved, err := h.credits.ApproveWithdrawal(ctx, corecredits.WithdrawalDecisionInput{
		UserID: owner.ID, RequestID: request.ID, Actor: "operator-1", Reason: "approved",
		IdempotencyKey: "withdrawal-multi-status-approve",
	})
	if err != nil {
		t.Fatal(err)
	}
	record := func(providerID, status, key string) {
		t.Helper()
		if _, err := h.credits.RecordProviderRefund(ctx, corecredits.ProviderRefundInput{
			UserID: owner.ID, RequestID: request.ID, ProviderRefundID: providerID,
			AmountMinor: approved.RefundAmountMinor, Currency: "EUR", Status: status,
			Actor: "stripe", Reason: "multi-row status", IdempotencyKey: key,
		}); err != nil {
			t.Fatal(err)
		}
	}
	readStatus := func() string {
		t.Helper()
		resp := creditsRequest(t, h, http.MethodGet, "/api/v1/credits/withdrawal-requests", "", cookie)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("list status = %d", resp.StatusCode)
		}
		var views []creditWithdrawalView
		decodeCreditsBody(t, resp, &views)
		if len(views) != 1 {
			t.Fatalf("views = %+v", views)
		}
		return views[0].ProviderRefundStatus
	}
	record("re_multi_failed", "failed", "multi-status-failed")
	record("re_multi_pending", "pending", "multi-status-pending")
	if got := readStatus(); got != "pending" {
		t.Fatalf("pending should win over failed: %q", got)
	}
	record("re_multi_pending", "succeeded", "multi-status-succeeded")
	if got := readStatus(); got != "succeeded" {
		t.Fatalf("success should win: %q", got)
	}
	// A newer failed row for the same request must not hide the confirmed success.
	record("re_multi_failed_newer", "failed", "multi-status-failed-newer")
	if got := readStatus(); got != "succeeded" {
		t.Fatalf("newer failed row hid success: %q", got)
	}
}
