package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	paymentsstripe "github.com/artemidius/insteadly/internal/adapters/payments/stripe"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
)

func openCLIWithdrawalGate(svc *credits.Service) {
	svc.Withdrawals = &credits.WithdrawalGate{
		PolicyVersion: "policy-final-1", TermsVersion: "terms-final-1",
		WindowDays: 14, CalculationVersion: credits.WithdrawalCalculationVersion,
	}
}

// seedCLIApprovedWithdrawal seeds a paid test-mode purchase and an approved request in a
// local store, returning the service (with the gate open) for the command's openService.
func seedCLIApprovedWithdrawal(t *testing.T, dir, key string) (*credits.Service, domain.Purchase, domain.WithdrawalRequest) {
	t.Helper()
	store, err := local.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	svc := &credits.Service{
		Store: store, Catalogue: cat, Payments: cliFakePackPayments{}, Requests: store,
		Mode: domain.PaymentModeTest, Now: func() time.Time { return now },
	}
	openCLIWithdrawalGate(svc)
	user := domain.UserID("44444444444444444444444444444444")
	checkout, err := svc.Checkout(context.Background(), credits.CheckoutInput{
		UserID: user, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: key,
	})
	if err != nil {
		t.Fatalf("Checkout: %v", err)
	}
	purchase, err := svc.Purchase(context.Background(), user, checkout.PurchaseID)
	if err != nil {
		t.Fatal(err)
	}
	subtotal, total := purchase.PriceMinor, purchase.PriceMinor
	tax := int64(0)
	if err := svc.ApplyPaymentEvent(context.Background(), domain.PackPaymentEvent{
		EventID: "evt_cli_" + key, Type: "checkout.session.completed", PurchaseID: &purchase.ID,
		SessionID: purchase.StripeCheckoutSessionID, PaymentIntentID: "pi_cli_" + string(purchase.ID),
		Paid: true, PaymentStatus: "paid", AmountSubtotalMinor: &subtotal, AmountTaxMinor: &tax,
		AmountTotalMinor: &total, Currency: "EUR", OccurredAt: now,
	}); err != nil {
		t.Fatalf("ApplyPaymentEvent: %v", err)
	}
	paid, err := svc.Purchase(context.Background(), user, purchase.ID)
	if err != nil {
		t.Fatal(err)
	}
	request, _, err := svc.SubmitWithdrawal(context.Background(), credits.WithdrawalRequestInput{
		UserID: user, PurchaseID: paid.ID, IdempotencyKey: key + "-request",
	})
	if err != nil {
		t.Fatalf("SubmitWithdrawal: %v", err)
	}
	approved, err := svc.ApproveWithdrawal(context.Background(), credits.WithdrawalDecisionInput{
		UserID: user, RequestID: request.ID, Actor: "operator-1", Reason: "approved for cli test",
		IdempotencyKey: key + "-approve",
	})
	if err != nil {
		t.Fatalf("ApproveWithdrawal: %v", err)
	}
	if approved.Status != domain.WithdrawalApproved || approved.RefundAmountMinor <= 0 {
		t.Fatalf("approved request = %+v", approved)
	}
	return svc, paid, approved
}

type cliRefundCapture struct {
	mu     sync.Mutex
	calls  int
	header http.Header
	form   url.Values
}

func newCLIWithdrawalRefundStripe(t *testing.T, purchase domain.Purchase, status string) (*httptest.Server, *cliRefundCapture) {
	t.Helper()
	capture := &cliRefundCapture{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/payment_intents/"+purchase.StripePaymentIntentID:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": purchase.StripePaymentIntentID, "object": "payment_intent", "livemode": false,
				"currency": "eur", "amount": purchase.PriceMinor, "amount_received": purchase.PriceMinor,
				"status": "succeeded",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/refunds":
			if err := r.ParseForm(); err != nil {
				http.Error(w, `{"error":{"message":"bad form"}}`, http.StatusBadRequest)
				return
			}
			var amount int64
			for _, value := range r.PostForm["amount"] {
				for _, ch := range value {
					amount = amount*10 + int64(ch-'0')
				}
			}
			capture.mu.Lock()
			capture.calls++
			capture.header = r.Header.Clone()
			capture.form = r.PostForm
			capture.mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "re_cli_1", "object": "refund", "amount": amount, "currency": "eur",
				"status": status, "payment_intent": purchase.StripePaymentIntentID,
				"created": 1760000500,
			})
		default:
			http.Error(w, `{"error":{"message":"unexpected path"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, capture
}

func refundCLIDeps(t *testing.T, svc *credits.Service, dir string, serverURL string) (config.Config, withdrawalRefundDependencies) {
	t.Helper()
	cfg := config.Config{
		Environment: "development",
		HTTP:        config.HTTP{PublicURL: "https://example.test"},
		Storage:     config.Storage{Provider: "local", Local: config.Local{Dir: dir}},
		Catalogue:   config.Catalogue{Mode: "shipping"},
		Payments:    config.Payments{Stripe: config.Stripe{SecretKey: "sk_test_cli"}},
		CallPacks: config.CallPacks{
			Mode: "test", StripeCreditsWebhookSecret: "whsec_cli_test",
		},
	}
	deps := withdrawalRefundDependencies{
		loadConfig:  func() (config.Config, error) { return cfg, nil },
		openService: func(config.Config) (*credits.Service, error) { return svc, nil },
		buildAdapter: func(cfg config.Config) (*paymentsstripe.PackAdapter, error) {
			return paymentsstripe.NewPackAdapter(paymentsstripe.PackConfig{
				Mode: domain.PaymentModeTest, SecretKey: cfg.Payments.Stripe.SecretKey,
				WebhookSecret: cfg.CallPacks.StripeCreditsWebhookSecret, PublicURL: cfg.HTTP.PublicURL,
				BaseURL: serverURL,
			})
		},
	}
	return cfg, deps
}

func TestCLIWithdrawalRefundRequiresConfirmAndExecutesExplicitly(t *testing.T) {
	dir := t.TempDir()
	svc, purchase, request := seedCLIApprovedWithdrawal(t, dir, "cli-refund")
	server, capture := newCLIWithdrawalRefundStripe(t, purchase, "succeeded")
	_, deps := refundCLIDeps(t, svc, dir, server.URL)
	baseArgs := []string{
		"-user", string(purchase.UserID), "-request", string(request.ID),
		"-actor", "operator-1", "-reason", "explicit cli refund", "-idempotency-key", "cli-refund-execute",
	}

	var stdout, stderr bytes.Buffer
	if err := runWithdrawalRefundWithDependencies(baseArgs, &stdout, &stderr, deps); err == nil ||
		!strings.Contains(err.Error(), "-confirm") {
		t.Fatalf("missing confirmation err = %v", err)
	}
	capture.mu.Lock()
	calls := capture.calls
	capture.mu.Unlock()
	if calls != 0 {
		t.Fatal("unconfirmed CLI refund reached the provider")
	}

	stdout.Reset()
	stderr.Reset()
	if err := runWithdrawalRefundWithDependencies(append(baseArgs, "-confirm"), &stdout, &stderr, deps); err != nil {
		t.Fatalf("withdrawal-refund: %v (stderr %s)", err, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"request=" + string(request.ID), "purchase=" + string(purchase.ID),
		"amount=399 EUR", "target=original_payment_method",
		"payment_intent=" + purchase.StripePaymentIntentID, "provider_status=succeeded",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("withdrawal-refund output missing %q: %s", want, out)
		}
	}
	capture.mu.Lock()
	key := capture.header.Get("Idempotency-Key")
	form := capture.form
	capture.mu.Unlock()
	if key != "pack-refund:"+string(request.ID) {
		t.Errorf("Idempotency-Key = %q", key)
	}
	if form.Get("payment_intent") != purchase.StripePaymentIntentID ||
		form.Get("metadata[withdrawal_request_id]") != string(request.ID) ||
		form.Get("metadata[purchase_id]") != string(purchase.ID) ||
		form.Get("metadata[withdrawal_refund_attempt_id]") == "" {
		t.Errorf("refund form = %v", form)
	}
	// Same operator key replays without another provider call.
	_, deps2 := refundCLIDeps(t, svc, dir, server.URL)
	stdout.Reset()
	if err := runWithdrawalRefundWithDependencies(append(baseArgs, "-confirm"), &stdout, &stderr, deps2); err != nil {
		t.Fatalf("replay: %v", err)
	}
	capture.mu.Lock()
	calls = capture.calls
	capture.mu.Unlock()
	if calls != 1 {
		t.Fatalf("provider refund calls = %d, want 1", calls)
	}
	current, err := svc.WithdrawalRequest(context.Background(), purchase.UserID, request.ID)
	if err != nil || current.Status != domain.WithdrawalRefunded {
		t.Fatalf("request after CLI refund = %+v err=%v", current, err)
	}
}

type cliRefundRetryCapture struct {
	mu        sync.Mutex
	keys      []string
	calls     int
	responses map[string]map[string]any
	next      int
}

// newCLIWithdrawalRefundStripeIdempotent behaves like Stripe: a reused provider
// idempotency key returns the stored response (for example the failed Refund), while a new
// key creates the next refund attempt.
func newCLIWithdrawalRefundStripeIdempotent(t *testing.T, purchase domain.Purchase, statuses []string) (*httptest.Server, *cliRefundRetryCapture) {
	t.Helper()
	capture := &cliRefundRetryCapture{responses: map[string]map[string]any{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/payment_intents/"+purchase.StripePaymentIntentID:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": purchase.StripePaymentIntentID, "object": "payment_intent", "livemode": false,
				"currency": "eur", "amount": purchase.PriceMinor, "amount_received": purchase.PriceMinor,
				"status": "succeeded",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/refunds":
			if err := r.ParseForm(); err != nil {
				http.Error(w, `{"error":{"message":"bad form"}}`, http.StatusBadRequest)
				return
			}
			key := r.Header.Get("Idempotency-Key")
			capture.mu.Lock()
			capture.calls++
			capture.keys = append(capture.keys, key)
			if response, ok := capture.responses[key]; ok {
				capture.mu.Unlock()
				_ = json.NewEncoder(w).Encode(response)
				return
			}
			status := "succeeded"
			if capture.next < len(statuses) {
				status = statuses[capture.next]
				capture.next++
			}
			var amount int64
			for _, value := range r.PostForm["amount"] {
				for _, ch := range value {
					amount = amount*10 + int64(ch-'0')
				}
			}
			refundID := fmt.Sprintf("re_cli_attempt_%d", capture.next)
			response := map[string]any{
				"id": refundID, "object": "refund", "amount": amount, "currency": "eur",
				"status": status, "payment_intent": purchase.StripePaymentIntentID,
				"created": 1760000600,
			}
			capture.responses[key] = response
			capture.mu.Unlock()
			_ = json.NewEncoder(w).Encode(response)
		default:
			http.Error(w, `{"error":{"message":"unexpected path"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, capture
}

func TestCLIWithdrawalRefundRetryAfterFailedUsesNewProviderKey(t *testing.T) {
	dir := t.TempDir()
	svc, purchase, request := seedCLIApprovedWithdrawal(t, dir, "cli-refund-retry")
	server, capture := newCLIWithdrawalRefundStripeIdempotent(t, purchase, []string{"failed", "succeeded"})
	_, deps := refundCLIDeps(t, svc, dir, server.URL)
	args := []string{
		"-user", string(purchase.UserID), "-request", string(request.ID),
		"-actor", "operator-1", "-reason", "retry after provider failure",
		"-idempotency-key", "cli-refund-retry-1", "-confirm",
	}
	var stdout, stderr bytes.Buffer
	if err := runWithdrawalRefundWithDependencies(args, &stdout, &stderr, deps); err == nil ||
		!strings.Contains(err.Error(), "hold is retained") {
		t.Fatalf("first failed refund err = %v", err)
	}
	attempts, err := svc.WithdrawalRefundAttempts(context.Background(), purchase.UserID)
	if err != nil || len(attempts) != 1 || attempts[0].State != domain.RefundAttemptFailed {
		t.Fatalf("first attempt = %+v err=%v", attempts, err)
	}
	firstKey := attempts[0].ProviderIdempotencyKey
	// Repeating the same operator idempotency key replays the terminal failed outcome and
	// does not start another provider attempt.
	stdout.Reset()
	stderr.Reset()
	if err := runWithdrawalRefundWithDependencies(args, &stdout, &stderr, deps); err == nil ||
		!strings.Contains(err.Error(), "hold is retained") {
		t.Fatalf("same-key replay err = %v", err)
	}
	capture.mu.Lock()
	replayCalls := capture.calls
	capture.mu.Unlock()
	if replayCalls != 1 {
		t.Fatalf("same operator key called provider again: %d", replayCalls)
	}
	attempts, err = svc.WithdrawalRefundAttempts(context.Background(), purchase.UserID)
	if err != nil || len(attempts) != 1 || attempts[0].State != domain.RefundAttemptFailed {
		t.Fatalf("same-key replay changed attempts = %+v err=%v", attempts, err)
	}
	// New explicit operator action after the terminal failed attempt must mint a new
	// provider attempt/key; reusing the cached failed key would not create a new refund.
	args[9] = "cli-refund-retry-2"
	stdout.Reset()
	stderr.Reset()
	retryErr := runWithdrawalRefundWithDependencies(args, &stdout, &stderr, deps)
	capture.mu.Lock()
	keys := append([]string(nil), capture.keys...)
	calls := capture.calls
	capture.mu.Unlock()
	retryAttempts, _ := svc.WithdrawalRefundAttempts(context.Background(), purchase.UserID)
	if retryErr != nil {
		t.Fatalf("retry withdrawal-refund: %v (stderr %s) keys=%v attempted=%+v", retryErr, stderr.String(), keys, retryAttempts)
	}
	if calls != 2 || len(keys) != 2 || keys[0] != firstKey || keys[1] == keys[0] {
		t.Fatalf("provider attempt keys = %v calls=%d", keys, calls)
	}
	attempts, err = svc.WithdrawalRefundAttempts(context.Background(), purchase.UserID)
	if err != nil || len(attempts) != 2 ||
		attempts[0].State != domain.RefundAttemptFailed || attempts[1].State != domain.RefundAttemptSucceeded {
		t.Fatalf("attempts after retry = %+v err=%v", attempts, err)
	}
	current, err := svc.WithdrawalRequest(context.Background(), purchase.UserID, request.ID)
	if err != nil || current.Status != domain.WithdrawalRefunded {
		t.Fatalf("request after retry = %+v err=%v", current, err)
	}
}

func TestCLIWithdrawalRefundFailedProviderKeepsHold(t *testing.T) {
	dir := t.TempDir()
	svc, purchase, request := seedCLIApprovedWithdrawal(t, dir, "cli-refund-failed")
	server, _ := newCLIWithdrawalRefundStripe(t, purchase, "failed")
	_, deps := refundCLIDeps(t, svc, dir, server.URL)
	var stdout, stderr bytes.Buffer
	err := runWithdrawalRefundWithDependencies([]string{
		"-user", string(purchase.UserID), "-request", string(request.ID),
		"-actor", "operator-1", "-reason", "explicit cli refund", "-idempotency-key", "cli-refund-failed-execute",
		"-confirm",
	}, &stdout, &stderr, deps)
	if err == nil || !strings.Contains(err.Error(), "hold is retained") {
		t.Fatalf("failed refund CLI err = %v", err)
	}
	current, err := svc.WithdrawalRequest(context.Background(), purchase.UserID, request.ID)
	if err != nil || current.Status != domain.WithdrawalApproved {
		t.Fatalf("failed provider result changed request = %+v err=%v", current, err)
	}
	refunds, err := svc.WithdrawalRefunds(context.Background(), purchase.UserID)
	if err != nil || len(refunds) != 1 || refunds[0].Status != "failed" {
		t.Fatalf("failed provider rows = %+v err=%v", refunds, err)
	}
}

func TestCLIReconcileReportsWithdrawalRefunds(t *testing.T) {
	dir := t.TempDir()
	// Seed a clean test purchase and a finished withdrawal refund.
	svc, purchase, request := seedCLIApprovedWithdrawal(t, dir, "cli-reconcile-withdrawal")
	ctx := context.Background()
	if _, err := svc.RecordProviderRefund(ctx, credits.ProviderRefundInput{
		UserID: purchase.UserID, RequestID: request.ID, ProviderRefundID: "re_cli_reconcile",
		AmountMinor: request.RefundAmountMinor, Currency: "EUR", Status: "succeeded",
		Actor: "stripe", Reason: "provider confirmed", IdempotencyKey: "cli-reconcile-provider",
	}); err != nil {
		t.Fatal(err)
	}
	server := newCLIReconcileStripeWithRefund(t, purchase, request.RefundAmountMinor)
	cfg := config.Config{
		Environment: "development",
		HTTP:        config.HTTP{PublicURL: "https://example.test"},
		Storage:     config.Storage{Provider: "local", Local: config.Local{Dir: dir}},
		Catalogue:   config.Catalogue{Mode: "shipping"},
		Payments:    config.Payments{Stripe: config.Stripe{SecretKey: "sk_test_cli"}},
		CallPacks:   config.CallPacks{Mode: "test", StripeCreditsWebhookSecret: "whsec_cli_test"},
	}
	deps := reconcileDependencies{
		loadConfig:  func() (config.Config, error) { return cfg, nil },
		openService: func(config.Config) (*credits.Service, error) { return svc, nil },
		buildAdapter: func(cfg config.Config) (*paymentsstripe.PackAdapter, error) {
			return paymentsstripe.NewPackAdapter(paymentsstripe.PackConfig{
				Mode: domain.PaymentModeTest, SecretKey: cfg.Payments.Stripe.SecretKey,
				WebhookSecret: cfg.CallPacks.StripeCreditsWebhookSecret, PublicURL: cfg.HTTP.PublicURL,
				BaseURL: server.URL,
			})
		},
	}
	var stdout, stderr bytes.Buffer
	if err := runReconcileWithDependencies(nil, &stdout, &stderr, deps); err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	out := stdout.String()
	for _, want := range []string{
		"withdrawal request=" + string(request.ID), "provider_refund id=re_cli_reconcile",
		"provider_status=succeeded", "withdrawal_requests=1 provider_refunds=1 mismatched_requests=0",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("reconcile output missing %q: %s", want, out)
		}
	}
}

func newCLIReconcileStripeWithRefund(t *testing.T, purchase domain.Purchase, refundAmount int64) *httptest.Server {
	t.Helper()
	chargeID := "ch_" + string(purchase.ID)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/checkout/sessions/" + purchase.StripeCheckoutSessionID:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": purchase.StripeCheckoutSessionID, "object": "checkout.session", "livemode": false,
				"payment_status": "paid", "amount_total": purchase.PriceMinor, "currency": "eur",
				"payment_intent": purchase.StripePaymentIntentID,
			})
		case "/v1/payment_intents/" + purchase.StripePaymentIntentID:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": purchase.StripePaymentIntentID, "object": "payment_intent", "livemode": false,
				"latest_charge": chargeID,
			})
		case "/v1/charges/" + chargeID:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": chargeID, "object": "charge", "livemode": false,
				"amount": purchase.PriceMinor, "amount_refunded": refundAmount, "currency": "eur",
			})
		case "/v1/refunds":
			_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "has_more": false, "data": []any{
				map[string]any{
					"id": "re_cli_reconcile", "object": "refund", "amount": refundAmount,
					"currency": "eur", "status": "succeeded",
					"payment_intent": purchase.StripePaymentIntentID,
					"metadata":       map[string]any{"purchase_id": string(purchase.ID)},
				},
			}})
		default:
			http.Error(w, `{"error":{"message":"unexpected path"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestCLIWithdrawalRefundCommandHasBoundedProviderTimeout(t *testing.T) {
	dir := t.TempDir()
	svc, purchase, request := seedCLIApprovedWithdrawal(t, dir, "cli-refund-timeout")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/payment_intents/"+purchase.StripePaymentIntentID:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": purchase.StripePaymentIntentID, "object": "payment_intent", "livemode": false,
				"currency": "eur", "amount": purchase.PriceMinor, "amount_received": purchase.PriceMinor,
				"status": "succeeded",
			})
		case r.Method == http.MethodPost && r.URL.Path == "/v1/refunds":
			select {
			case <-r.Context().Done():
			case <-time.After(300 * time.Millisecond):
			}
		default:
			http.Error(w, `{"error":{"message":"unexpected path"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	_, deps := refundCLIDeps(t, svc, dir, srv.URL)
	previous := withdrawalRefundCommandTimeout
	withdrawalRefundCommandTimeout = 100 * time.Millisecond
	t.Cleanup(func() { withdrawalRefundCommandTimeout = previous })
	var stdout, stderr bytes.Buffer
	started := time.Now()
	err := runWithdrawalRefundWithDependencies([]string{
		"-user", string(purchase.UserID), "-request", string(request.ID),
		"-actor", "operator-1", "-reason", "timeout test",
		"-idempotency-key", "cli-refund-timeout", "-confirm",
	}, &stdout, &stderr, deps)
	if err == nil {
		t.Fatal("hung provider call returned success")
	}
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("provider timeout was not bounded: %s", elapsed)
	}
	current, _ := svc.WithdrawalRequest(context.Background(), purchase.UserID, request.ID)
	if current.Status != domain.WithdrawalApproved {
		t.Fatalf("timeout changed request = %+v", current)
	}
	attempts, err := svc.WithdrawalRefundAttempts(context.Background(), purchase.UserID)
	if err != nil || len(attempts) != 1 || attempts[0].State != domain.RefundAttemptInProgress {
		t.Fatalf("timeout attempt = %+v err=%v", attempts, err)
	}
	if _, err := svc.RejectWithdrawal(context.Background(), credits.WithdrawalDecisionInput{
		UserID: purchase.UserID, RequestID: request.ID, Actor: "operator-2", Reason: "abandon timeout",
		IdempotencyKey: "cli-refund-timeout-reject",
	}); err == nil || !strings.Contains(err.Error(), "withdrawal blocked") {
		t.Fatalf("reject after timeout err = %v", err)
	}
}
