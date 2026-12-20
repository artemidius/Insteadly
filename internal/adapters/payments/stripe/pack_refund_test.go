package stripe

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type refundStripeFixture struct {
	server        *httptest.Server
	mu            sync.Mutex
	refundCalls   int
	lastForm      url.Values
	lastHeader    http.Header
	paymentIntent map[string]any
	refund        map[string]any
}

func newRefundStripeFixture(t *testing.T, mutate func(*refundStripeFixture)) *refundStripeFixture {
	t.Helper()
	f := &refundStripeFixture{
		paymentIntent: map[string]any{
			"id": "pi_live_refund", "object": "payment_intent", "livemode": true,
			"currency": "eur", "amount": 399, "amount_received": 399, "status": "succeeded",
		},
		refund: map[string]any{
			"id": "re_live_1", "object": "refund", "amount": 239, "currency": "eur",
			"status": "succeeded", "payment_intent": "pi_live_refund", "created": 1760000300,
		},
	}
	if mutate != nil {
		mutate(f)
	}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		write := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v1/checkout/sessions/cs_live_refund":
			write(map[string]any{
				"id": "cs_live_refund", "object": "checkout.session", "livemode": true,
				"payment_status": "paid", "amount_total": 399, "currency": "eur",
				"payment_intent": "pi_live_refund",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/payment_intents/pi_live_refund":
			f.mu.Lock()
			pi := f.paymentIntent
			f.mu.Unlock()
			write(pi)
		case r.Method == http.MethodPost && r.URL.Path == "/v1/refunds":
			if err := r.ParseForm(); err != nil {
				http.Error(w, `{"error":{"message":"bad form"}}`, http.StatusBadRequest)
				return
			}
			f.mu.Lock()
			f.refundCalls++
			f.lastForm = r.PostForm
			f.lastHeader = r.Header.Clone()
			refund := f.refund
			f.mu.Unlock()
			write(refund)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/refunds":
			f.mu.Lock()
			refund := f.refund
			f.mu.Unlock()
			write(map[string]any{"object": "list", "has_more": false, "data": []any{refund}})
		default:
			http.Error(w, `{"error":{"message":"unexpected path"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func (f *refundStripeFixture) call(t *testing.T) (url.Values, http.Header) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.lastForm, f.lastHeader
}

func liveRefundPurchase() domain.Purchase {
	p := livePurchase()
	p.StripePaymentIntentID = "pi_live_refund"
	return p
}

func TestLivePackRefundTargetsStoredPaymentIntentWithStableIdempotencyAndMetadata(t *testing.T) {
	f := newRefundStripeFixture(t, nil)
	adapter := newLiveAdapter(t, f.server.URL, false, false, "")
	purchase := liveRefundPurchase()
	requestID := domain.WithdrawalRequestID("wr-refund-1")
	input := domain.PackRefundInput{
		Purchase: purchase, WithdrawalRequestID: requestID, AmountMinor: 239, Currency: "EUR",
	}
	result, err := adapter.CreatePackRefund(context.Background(), input)
	if err != nil {
		t.Fatalf("CreatePackRefund: %v", err)
	}
	if result.RefundID != "re_live_1" || result.Status != "succeeded" || result.AmountMinor != 239 ||
		result.Currency != "EUR" || result.CreatedAt == nil {
		t.Fatalf("result = %+v", result)
	}
	form, header := f.call(t)
	wants := map[string]string{
		"payment_intent":                  "pi_live_refund",
		"amount":                          "239",
		"metadata[purchase_id]":           string(purchase.ID),
		"metadata[withdrawal_request_id]": string(requestID),
	}
	for field, want := range wants {
		if got := form.Get(field); got != want {
			t.Errorf("%s = %q, want %q", field, got, want)
		}
	}
	if form.Get("charge") != "" || form.Get("payment_method") != "" || form.Get("destination") != "" {
		t.Errorf("refund used an alternative target: %v", form)
	}
	for _, forbidden := range []string{"card", "payment_method_data", "token"} {
		for key := range form {
			if strings.Contains(key, forbidden) {
				t.Errorf("refund contains forbidden %q field %q", forbidden, key)
			}
		}
	}
	key := header.Get("Idempotency-Key")
	if key != "pack-refund:wr-refund-1" {
		t.Errorf("Idempotency-Key = %q", key)
	}
	// A retry of the same approved request sends the same idempotency key: the provider
	// resolves it to the same refund rather than creating another.
	if _, err := adapter.CreatePackRefund(context.Background(), input); err != nil {
		t.Fatalf("retry CreatePackRefund: %v", err)
	}
	_, retryHeader := f.call(t)
	if retryHeader.Get("Idempotency-Key") != key {
		t.Errorf("retry Idempotency-Key = %q, want %q", retryHeader.Get("Idempotency-Key"), key)
	}
	f.mu.Lock()
	calls := f.refundCalls
	f.mu.Unlock()
	if calls != 2 {
		t.Errorf("provider refund calls = %d", calls)
	}
}

func TestLivePackRefundUsesExplicitAttemptKeyAndAttemptMetadata(t *testing.T) {
	f := newRefundStripeFixture(t, nil)
	adapter := newLiveAdapter(t, f.server.URL, false, false, "")
	purchase := liveRefundPurchase()
	attemptID := domain.WithdrawalRefundAttemptID("attempt-2")
	result, err := adapter.CreatePackRefund(context.Background(), domain.PackRefundInput{
		Purchase: purchase, WithdrawalRequestID: "wr-refund-attempt", AttemptID: attemptID,
		ProviderIdempotencyKey: "pack-refund:wr-refund-attempt:2",
		AmountMinor:            239, Currency: "EUR",
	})
	if err != nil {
		t.Fatalf("CreatePackRefund: %v", err)
	}
	if result.RefundID != "re_live_1" {
		t.Fatalf("result = %+v", result)
	}
	form, header := f.call(t)
	if got := header.Get("Idempotency-Key"); got != "pack-refund:wr-refund-attempt:2" {
		t.Errorf("Idempotency-Key = %q", got)
	}
	if got := form.Get("metadata[withdrawal_refund_attempt_id]"); got != string(attemptID) {
		t.Errorf("refund attempt metadata = %q", got)
	}
}

func TestLivePackRefundValidatesModePaymentIntentAmountCurrencyAndResponse(t *testing.T) {
	cases := []struct {
		name       string
		mutate     func(*refundStripeFixture)
		expectCall int
	}{
		{"payment intent not live", func(f *refundStripeFixture) { f.paymentIntent["livemode"] = false }, 0},
		{"payment intent wrong currency", func(f *refundStripeFixture) { f.paymentIntent["currency"] = "usd" }, 0},
		{"payment intent not succeeded", func(f *refundStripeFixture) { f.paymentIntent["status"] = "requires_payment_method" }, 0},
		{"payment intent no captured amount", func(f *refundStripeFixture) { f.paymentIntent["amount_received"] = 0 }, 0},
		{"refund amount exceeds captured amount", func(f *refundStripeFixture) { f.paymentIntent["amount_received"] = 100 }, 0},
		{"refund response wrong amount", func(f *refundStripeFixture) { f.refund["amount"] = 1 }, 1},
		{"refund response wrong currency", func(f *refundStripeFixture) { f.refund["currency"] = "usd" }, 1},
		{"refund response missing intent", func(f *refundStripeFixture) { delete(f.refund, "payment_intent") }, 1},
		{"refund response wrong intent", func(f *refundStripeFixture) { f.refund["payment_intent"] = "pi_other" }, 1},
		{"refund response unsupported status", func(f *refundStripeFixture) { f.refund["status"] = "weird" }, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newRefundStripeFixture(t, tc.mutate)
			adapter := newLiveAdapter(t, f.server.URL, false, false, "")
			_, refundErr := adapter.CreatePackRefund(context.Background(), domain.PackRefundInput{
				Purchase: liveRefundPurchase(), WithdrawalRequestID: "wr-refund-bad",
				AmountMinor: 239, Currency: "EUR",
			})
			if refundErr == nil {
				t.Fatal("invalid refund was accepted")
			}
			if got := errors.Is(refundErr, ports.ErrRefundNotSubmitted); got != (tc.expectCall == 0) {
				t.Errorf("ErrRefundNotSubmitted = %v, want %v (err=%v)", got, tc.expectCall == 0, refundErr)
			}
			f.mu.Lock()
			calls := f.refundCalls
			f.mu.Unlock()
			if calls != tc.expectCall {
				t.Errorf("provider refund calls = %d, want %d", calls, tc.expectCall)
			}
		})
	}

	// A wrong-mode purchase and a missing stored PaymentIntent never call the provider.
	f := newRefundStripeFixture(t, nil)
	adapter := newLiveAdapter(t, f.server.URL, false, false, "")
	testPurchase := liveRefundPurchase()
	testPurchase.Mode = domain.PaymentModeTest
	if _, err := adapter.CreatePackRefund(context.Background(), domain.PackRefundInput{
		Purchase: testPurchase, WithdrawalRequestID: "wrong-mode", AmountMinor: 239, Currency: "EUR",
	}); err == nil {
		t.Error("test-mode purchase accepted by live refund adapter")
	}
	noIntent := liveRefundPurchase()
	noIntent.StripePaymentIntentID = ""
	if _, err := adapter.CreatePackRefund(context.Background(), domain.PackRefundInput{
		Purchase: noIntent, WithdrawalRequestID: "no-intent", AmountMinor: 239, Currency: "EUR",
	}); err == nil {
		t.Error("purchase without a stored payment intent accepted")
	}
	f.mu.Lock()
	calls := f.refundCalls
	f.mu.Unlock()
	if calls != 0 {
		t.Errorf("invalid requests reached the provider: %d", calls)
	}
	// The test adapter rejects a live refund against a test-mode purchase but keeps the
	// same request validation (no live key can be used to select test mode).
	testAdapter := newPackAdapterForTest(t, f.server.URL)
	if _, err := testAdapter.CreatePackRefund(context.Background(), domain.PackRefundInput{
		Purchase: liveRefundPurchase(), WithdrawalRequestID: "test-adapter-live", AmountMinor: 239, Currency: "EUR",
	}); err == nil {
		t.Error("live purchase accepted by test refund adapter")
	}
}

func TestLivePackRefundClassifiesProviderRejectionAndServerErrors(t *testing.T) {
	cases := []struct {
		name          string
		status        int
		wantSubmitted bool
	}{
		{"permission rejected before create", http.StatusUnauthorized, true},
		{"invalid request rejected before create", http.StatusBadRequest, true},
		{"provider server error is ambiguous", http.StatusInternalServerError, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/payment_intents/"):
					_ = json.NewEncoder(w).Encode(map[string]any{
						"id": "pi_live_refund", "object": "payment_intent", "livemode": true,
						"currency": "eur", "amount": 399, "amount_received": 399, "status": "succeeded",
					})
				case r.Method == http.MethodPost && r.URL.Path == "/v1/refunds":
					w.WriteHeader(tc.status)
					_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "rejected", "type": "invalid_request_error"}})
				default:
					http.Error(w, `{"error":{"message":"unexpected path"}}`, http.StatusNotFound)
				}
			}))
			t.Cleanup(srv.Close)
			adapter := newLiveAdapter(t, srv.URL, false, false, "")
			_, err := adapter.CreatePackRefund(context.Background(), domain.PackRefundInput{
				Purchase: liveRefundPurchase(), WithdrawalRequestID: "wr-refund-post-error",
				AmountMinor: 239, Currency: "EUR",
			})
			if err == nil {
				t.Fatal("provider error was accepted")
			}
			if got := errors.Is(err, ports.ErrRefundNotSubmitted); got != tc.wantSubmitted {
				t.Fatalf("ErrRefundNotSubmitted = %v, want %v (err=%v)", got, tc.wantSubmitted, err)
			}
		})
	}
}

func TestPackWebhookNormalizesRefundEventsAndRejectsWrongLivemode(t *testing.T) {
	adapter := newLiveAdapter(t, "", false, false, "")
	payload := `{
		"id": "evt_live_refund_updated", "object": "event", "livemode": true,
		"type": "refund.updated", "created": 1760000400,
		"data": {"object": {
			"id": "re_live_event", "object": "refund", "amount": 239, "currency": "eur",
			"status": "succeeded", "created": 1760000399,
			"payment_intent": "pi_live_refund",
			"metadata": {"purchase_id": "0123456789abcdef0123456789abcdef", "withdrawal_request_id": "wr-refund-event"}
		}}
	}`
	signed := liveSignedEvent(payload, "whsec_live_pack")
	event, ok, err := adapter.HandleWebhook(context.Background(), signed.Payload, signed.Header)
	if err != nil || !ok {
		t.Fatalf("live refund webhook ok=%v err=%v", ok, err)
	}
	if event.EventID != "evt_live_refund_updated" || event.Type != "refund.updated" ||
		event.PurchaseID == nil || *event.PurchaseID != "0123456789abcdef0123456789abcdef" ||
		event.ProviderRefundID != "re_live_event" || event.ProviderRefundStatus != "succeeded" ||
		event.ProviderRefundAmountMinor == nil || *event.ProviderRefundAmountMinor != 239 ||
		event.Currency != "EUR" || event.PaymentIntentID != "pi_live_refund" ||
		event.WithdrawalRequestID == nil || *event.WithdrawalRequestID != "wr-refund-event" {
		t.Errorf("refund event = %+v", event)
	}
	// Missing/false event livemode is rejected.
	noLive := strings.Replace(payload, `"object": "event", "livemode": true`, `"object": "event"`, 1)
	signed = liveSignedEvent(noLive, "whsec_live_pack")
	if _, _, err := adapter.HandleWebhook(context.Background(), signed.Payload, signed.Header); err == nil {
		t.Error("live refund event without livemode accepted")
	}
	// A refund.failed event maps to the failed status.
	failed := strings.Replace(payload, `"refund.updated"`, `"refund.failed"`, 1)
	failed = strings.Replace(failed, `"status": "succeeded"`, `"status": "failed"`, 1)
	signed = liveSignedEvent(failed, "whsec_live_pack")
	event, ok, err = adapter.HandleWebhook(context.Background(), signed.Payload, signed.Header)
	if err != nil || !ok || event.ProviderRefundStatus != "failed" {
		t.Errorf("failed refund event = %+v ok=%v err=%v", event, ok, err)
	}
	// The test adapter rejects a live refund event.
	testAdapter := newPackAdapterForTest(t, "")
	signed = liveSignedEvent(payload, "whsec_pack")
	if _, _, err := testAdapter.HandleWebhook(context.Background(), signed.Payload, signed.Header); err == nil {
		t.Error("live refund event accepted by test adapter")
	}
}

func TestInspectPackPaymentListsProviderRefunds(t *testing.T) {
	f := newRefundStripeFixture(t, nil)
	adapter := newLiveAdapter(t, f.server.URL, false, false, "")
	purchase := liveRefundPurchase()
	purchase.StripeCheckoutSessionID = "cs_live_refund"
	inspection, err := adapter.InspectPackPayment(context.Background(), purchase)
	if err != nil {
		t.Fatalf("InspectPackPayment: %v", err)
	}
	if len(inspection.Refunds) != 1 {
		t.Fatalf("refunds = %+v", inspection.Refunds)
	}
	refund := inspection.Refunds[0]
	if refund.RefundID != "re_live_1" || refund.AmountMinor != 239 || refund.Currency != "EUR" ||
		refund.Status != "succeeded" || refund.WithdrawalRequestID != nil {
		t.Errorf("refund inspection = %+v", refund)
	}
	// A purchase with only the stored PaymentIntent (no Checkout Session id) still lists
	// its provider refunds for reconciliation.
	piOnly := liveRefundPurchase()
	piOnly.StripeCheckoutSessionID = ""
	piInspection, err := adapter.InspectPackPayment(context.Background(), piOnly)
	if err != nil {
		t.Fatalf("PaymentIntent-only InspectPackPayment: %v", err)
	}
	if piInspection.PaymentIntentID != "pi_live_refund" || len(piInspection.Refunds) != 1 {
		t.Errorf("PaymentIntent-only inspection = %+v", piInspection)
	}
}
