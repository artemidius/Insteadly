package stripe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stripe/stripe-go/v87/webhook"

	"github.com/artemidius/insteadly/internal/core/domain"
)

type capturedPackRequest struct {
	form   url.Values
	header http.Header
}

func newFakePackStripe(t *testing.T, sessionID string) (*httptest.Server, func() capturedPackRequest) {
	t.Helper()
	var (
		mu   sync.Mutex
		last capturedPackRequest
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/checkout/sessions":
			if err := r.ParseForm(); err != nil {
				http.Error(w, `{"error":{"message":"bad form"}}`, http.StatusBadRequest)
				return
			}
			mu.Lock()
			last = capturedPackRequest{form: r.PostForm, header: r.Header.Clone()}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": sessionID, "object": "checkout.session",
				"url": "https://checkout.stripe.test/pay/" + sessionID,
			})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/checkout/sessions/"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": sessionID, "object": "checkout.session",
				"url":            "https://checkout.stripe.test/pay/" + sessionID,
				"payment_status": "paid", "amount_total": 399, "currency": "eur",
				"payment_intent": "pi_test_1",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/payment_intents/pi_test_1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "pi_test_1", "object": "payment_intent", "latest_charge": "ch_test_1",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/charges/ch_test_1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "ch_test_1", "object": "charge", "amount": 399,
				"amount_refunded": 0, "receipt_url": "https://receipt.stripe.test/ch_test_1",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/refunds":
			_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "has_more": false, "data": []any{}})
		default:
			http.Error(w, `{"error":{"message":"unexpected path"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, func() capturedPackRequest {
		mu.Lock()
		defer mu.Unlock()
		return last
	}
}

func newPackAdapterForTest(t *testing.T, baseURL string) *PackAdapter {
	t.Helper()
	adapter, err := NewPackAdapter(PackConfig{
		Mode:      domain.PaymentModeTest,
		SecretKey: "sk_test_pack", WebhookSecret: "whsec_pack",
		PublicURL: "https://example.test", BaseURL: baseURL,
	})
	if err != nil {
		t.Fatalf("NewPackAdapter: %v", err)
	}
	return adapter
}

func TestPackAdapterRejectsLiveAndMissingConfig(t *testing.T) {
	if _, err := NewPackAdapter(PackConfig{SecretKey: "sk_live_123", PublicURL: "https://example.test"}); err == nil {
		t.Error("live key accepted")
	}
	if _, err := NewPackAdapter(PackConfig{Mode: domain.PaymentModeTest, SecretKey: "rk_test_123", WebhookSecret: "whsec", PublicURL: "https://example.test"}); err == nil {
		t.Error("restricted test key accepted for test mode")
	}
	if _, err := NewPackAdapter(PackConfig{SecretKey: "sk_test_123"}); err == nil {
		t.Error("missing public url accepted")
	}
}

func TestCreatePackCheckoutShapeAndIdempotency(t *testing.T) {
	sessionID := "cs_test_pack_1"
	srv, lastRequest := newFakePackStripe(t, sessionID)
	adapter := newPackAdapterForTest(t, srv.URL)
	purchase := domain.Purchase{
		ID: domain.NewPurchaseID(), OfferID: "calls-5", OfferVersion: "v1", MarketID: "at-vienna",
		Mode: domain.PaymentModeTest,
	}
	session, err := adapter.CreatePackCheckout(context.Background(), domain.PackCheckoutInput{
		Purchase: purchase, PriceID: "price_test_pack",
	})
	if err != nil {
		t.Fatalf("CreatePackCheckout: %v", err)
	}
	if session.SessionID != sessionID || session.URL == "" {
		t.Fatalf("session = %+v", session)
	}
	got := lastRequest()
	if got.header.Get("Idempotency-Key") == "" || !strings.Contains(got.header.Get("Idempotency-Key"), string(purchase.ID)) {
		t.Errorf("Idempotency-Key = %q", got.header.Get("Idempotency-Key"))
	}
	wants := map[string]string{
		"mode":                      "payment",
		"line_items[0][price]":      "price_test_pack",
		"line_items[0][quantity]":   "1",
		"metadata[purchase_id]":     string(purchase.ID),
		"metadata[offer_id]":        "calls-5",
		"metadata[offer_version]":   "v1",
		"metadata[market_id]":       "at-vienna",
		"client_reference_id":       string(purchase.ID),
		"managed_payments[enabled]": "false",
	}
	for field, want := range wants {
		if value := got.form.Get(field); value != want {
			t.Errorf("%s = %q, want %q", field, value, want)
		}
	}
	if got.form.Get("success_url") != "https://example.test/app/credits?checkout=success&purchase="+url.QueryEscape(string(purchase.ID)) {
		t.Errorf("success_url = %q", got.form.Get("success_url"))
	}
	if got.form.Get("cancel_url") != "https://example.test/app/credits?checkout=cancelled" {
		t.Errorf("cancel_url = %q", got.form.Get("cancel_url"))
	}
	for _, forbidden := range []string{"subscription", "coupon", "trial", "card", "payment_method_data"} {
		for key := range got.form {
			if strings.Contains(key, forbidden) {
				t.Errorf("checkout request contains forbidden %q field %q", forbidden, key)
			}
		}
	}
}

func TestRetrievePackCheckout(t *testing.T) {
	srv, _ := newFakePackStripe(t, "cs_test_pack_2")
	adapter := newPackAdapterForTest(t, srv.URL)
	session, err := adapter.RetrievePackCheckout(context.Background(), domain.Purchase{
		ID: domain.NewPurchaseID(), StripeCheckoutSessionID: "cs_test_pack_2", Mode: domain.PaymentModeTest,
	})
	if err != nil {
		t.Fatalf("RetrievePackCheckout: %v", err)
	}
	if session.URL == "" || session.SessionID != "cs_test_pack_2" {
		t.Errorf("session = %+v", session)
	}
	if _, err := adapter.RetrievePackCheckout(context.Background(), domain.Purchase{ID: domain.NewPurchaseID(), Mode: domain.PaymentModeTest}); err == nil {
		t.Error("purchase with no session succeeded")
	}
}

func signedPackEvent(t *testing.T, payload string) *webhook.SignedPayload {
	t.Helper()
	return webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{
		Payload: []byte(payload), Secret: "whsec_pack",
	})
}

func TestPackWebhookNormalizesPaidStatus(t *testing.T) {
	adapter := newPackAdapterForTest(t, "")
	payload := `{
		"id": "evt_pack_paid",
		"object": "event",
		"api_version": "2020-01-01.basil",
		"type": "checkout.session.completed",
		"created": 1760000000,
		"data": {"object": {
			"id": "cs_test_pack_3",
			"object": "checkout.session",
			"payment_status": "paid",
			"amount_subtotal": 399,
			"amount_total": 399,
			"total_details": {"amount_tax": 0},
			"currency": "eur",
			"metadata": {"purchase_id": "` + "0123456789abcdef0123456789abcdef" + `"},
			"payment_intent": {"id": "pi_test_3"},
			"invoice": {"id": "in_test_3"}
		}}
	}`
	signed := signedPackEvent(t, payload)
	event, ok, err := adapter.HandleWebhook(context.Background(), signed.Payload, signed.Header)
	if err != nil || !ok {
		t.Fatalf("HandleWebhook ok=%v err=%v", ok, err)
	}
	if event.EventID != "evt_pack_paid" || event.Type != "checkout.session.completed" ||
		event.PurchaseID == nil || *event.PurchaseID != "0123456789abcdef0123456789abcdef" ||
		event.SessionID != "cs_test_pack_3" || event.PaymentIntentID != "pi_test_3" ||
		!event.Paid || event.PaymentStatus != "paid" || event.Currency != "EUR" ||
		event.AmountTotalMinor == nil || *event.AmountTotalMinor != 399 ||
		event.InvoiceID != "in_test_3" || event.OccurredAt.Unix() != 1760000000 {
		t.Errorf("event = %+v", event)
	}
	// A completed-but-unpaid session is not marked paid.
	unpaid := strings.Replace(payload, `"payment_status": "paid"`, `"payment_status": "unpaid"`, 1)
	signed = signedPackEvent(t, unpaid)
	event, ok, err = adapter.HandleWebhook(context.Background(), signed.Payload, signed.Header)
	if err != nil || !ok || event.Paid {
		t.Errorf("unpaid event = %+v ok=%v err=%v", event, ok, err)
	}
	// A tampered payload and a wrong secret fail verification.
	tampered := append([]byte{}, []byte(payload)...)
	tampered[len(tampered)-2] ^= 0x01
	if _, _, err := adapter.HandleWebhook(context.Background(), tampered, signedPackEvent(t, payload).Header); err == nil {
		t.Error("tampered payload accepted")
	}
	wrong := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: []byte(payload), Secret: "whsec_wrong"})
	if _, _, err := adapter.HandleWebhook(context.Background(), wrong.Payload, wrong.Header); err == nil {
		t.Error("wrong secret accepted")
	}
}

func TestPackWebhookChargeSucceededCarriesReceiptMetadata(t *testing.T) {
	adapter := newPackAdapterForTest(t, "")
	payload := `{
		"id": "evt_pack_charge", "object": "event", "type": "charge.succeeded",
		"created": 1760000003,
		"data": {"object": {
			"id": "ch_test_charge", "object": "charge", "amount": 399, "amount_refunded": 0,
			"paid": true, "currency": "eur", "receipt_url": "https://receipt.test/ch_test_charge",
			"metadata": {"purchase_id": "0123456789abcdef0123456789abcdef"},
			"payment_intent": {"id": "pi_test_charge"}
		}}
	}`
	signed := signedPackEvent(t, payload)
	event, ok, err := adapter.HandleWebhook(context.Background(), signed.Payload, signed.Header)
	if err != nil || !ok || event.Type != "charge.succeeded" {
		t.Fatalf("charge event = %+v ok=%v err=%v", event, ok, err)
	}
	if event.PurchaseID == nil || *event.PurchaseID != "0123456789abcdef0123456789abcdef" ||
		event.PaymentIntentID != "pi_test_charge" || event.ReceiptURL != "https://receipt.test/ch_test_charge" ||
		event.AmountTotalMinor == nil || *event.AmountTotalMinor != 399 || !event.Paid {
		t.Errorf("charge event metadata = %+v", event)
	}
}

func TestPackWebhookRefundAndDisputeNormalization(t *testing.T) {
	adapter := newPackAdapterForTest(t, "")
	refund := `{
		"id": "evt_pack_refund", "object": "event", "type": "charge.refunded",
		"created": 1760000001,
		"data": {"object": {
			"id": "ch_test_1", "object": "charge", "amount": 399, "amount_refunded": 399,
			"paid": true, "currency": "eur", "receipt_url": "https://receipt.test/ch_test_1",
			"payment_intent": {"id": "pi_test_4"}
		}}
	}`
	signed := signedPackEvent(t, refund)
	event, ok, err := adapter.HandleWebhook(context.Background(), signed.Payload, signed.Header)
	if err != nil || !ok || event.Type != "charge.refunded" ||
		event.PaymentIntentID != "pi_test_4" || event.RefundedAmountMinor == nil ||
		*event.RefundedAmountMinor != 399 || event.Currency != "EUR" || event.ReceiptURL == "" {
		t.Fatalf("refund event = %+v ok=%v err=%v", event, ok, err)
	}
	dispute := `{
		"id": "evt_pack_dispute", "object": "event", "type": "charge.dispute.closed",
		"created": 1760000002,
		"data": {"object": {
			"id": "dp_test_1", "object": "dispute", "amount": 399, "currency": "eur",
			"status": "lost", "payment_intent": {"id": "pi_test_4"}
		}}
	}`
	signed = signedPackEvent(t, dispute)
	event, ok, err = adapter.HandleWebhook(context.Background(), signed.Payload, signed.Header)
	if err != nil || !ok || event.Type != "charge.dispute.closed" ||
		event.DisputeID != "dp_test_1" || event.DisputeStatus != "lost" || event.PaymentIntentID != "pi_test_4" {
		t.Fatalf("dispute event = %+v ok=%v err=%v", event, ok, err)
	}
	ignored := `{"id":"evt_other","object":"event","type":"customer.created","data":{"object":{"id":"cus_1"}}}`
	signed = signedPackEvent(t, ignored)
	if _, ok, err := adapter.HandleWebhook(context.Background(), signed.Payload, signed.Header); err != nil || ok {
		t.Errorf("ignored event ok=%v err=%v", ok, err)
	}
}

func TestInspectPackPayment(t *testing.T) {
	srv, _ := newFakePackStripe(t, "cs_test_pack_4")
	adapter := newPackAdapterForTest(t, srv.URL)
	inspection, err := adapter.InspectPackPayment(context.Background(), domain.Purchase{
		ID: domain.NewPurchaseID(), StripeCheckoutSessionID: "cs_test_pack_4", Mode: domain.PaymentModeTest,
	})
	if err != nil {
		t.Fatalf("InspectPackPayment: %v", err)
	}
	if inspection.SessionID != "cs_test_pack_4" || inspection.PaymentStatus != "paid" ||
		inspection.Currency != "EUR" || inspection.AmountTotalMinor != 399 || inspection.PaymentIntentID != "pi_test_1" {
		t.Errorf("inspection = %+v", inspection)
	}
}

func TestInspectPackPaymentReconcilesNonExpandedRefundReceiptAndDispute(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/checkout/sessions/cs_test_reconcile":
			if r.Method != http.MethodGet {
				http.Error(w, `{"error":{"message":"method"}}`, http.StatusMethodNotAllowed)
				return
			}
			// Non-expanded: payment_intent is an ID string, not a nested object.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "cs_test_reconcile", "object": "checkout.session",
				"payment_status": "paid", "amount_total": 399, "currency": "eur",
				"payment_intent": "pi_test_reconcile", "invoice": "in_test_reconcile",
			})
		case "/v1/payment_intents/pi_test_reconcile":
			// Non-expanded: latest_charge is an ID string, not a nested object.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "pi_test_reconcile", "object": "payment_intent",
				"latest_charge": "ch_test_reconcile",
			})
		case "/v1/charges/ch_test_reconcile":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "ch_test_reconcile", "object": "charge", "amount": 399,
				"amount_refunded": 150, "currency": "eur",
				"receipt_url": "https://receipt.stripe.test/ch_test_reconcile",
			})
		case "/v1/disputes/dp_test_reconcile":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "dp_test_reconcile", "object": "dispute", "amount": 399,
				"currency": "eur", "status": "under_review",
			})
		case "/v1/invoices/in_test_reconcile":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "in_test_reconcile", "object": "invoice", "livemode": false,
				"hosted_invoice_url": "https://invoice.stripe.test/in_test_reconcile",
			})
		case "/v1/refunds":
			_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "has_more": false, "data": []any{}})
		default:
			http.Error(w, `{"error":{"message":"unexpected path"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	adapter := newPackAdapterForTest(t, srv.URL)
	inspection, err := adapter.InspectPackPayment(context.Background(), domain.Purchase{
		ID: domain.NewPurchaseID(), StripeCheckoutSessionID: "cs_test_reconcile",
		StripeDisputeID: "dp_test_reconcile", Mode: domain.PaymentModeTest,
	})
	if err != nil {
		t.Fatalf("InspectPackPayment: %v", err)
	}
	if inspection.PaymentIntentID != "pi_test_reconcile" ||
		inspection.RefundedAmountMinor != 150 ||
		inspection.ReceiptURL != "https://receipt.stripe.test/ch_test_reconcile" ||
		inspection.DisputeStatus != "under_review" ||
		inspection.InvoiceID != "in_test_reconcile" {
		t.Errorf("inspection = %+v", inspection)
	}
}

func TestInspectPackPaymentDetectsProviderDisputeWithoutLocalID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/checkout/sessions/cs_test_disputed":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "cs_test_disputed", "object": "checkout.session",
				"payment_status": "paid", "amount_total": 399, "currency": "eur",
				"payment_intent": "pi_test_disputed",
			})
		case "/v1/payment_intents/pi_test_disputed":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "pi_test_disputed", "object": "payment_intent",
				"latest_charge": "ch_test_disputed",
			})
		case "/v1/charges/ch_test_disputed":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "ch_test_disputed", "object": "charge", "amount": 399,
				"amount_refunded": 0, "disputed": true,
				"receipt_url": "https://receipt.stripe.test/ch_test_disputed",
			})
		case "/v1/disputes":
			if r.URL.Query().Get("payment_intent") != "pi_test_disputed" {
				http.Error(w, `{"error":{"message":"missing payment_intent filter"}}`, http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"object": "list", "has_more": false,
				"data": []map[string]any{{
					"id": "dp_test_disputed", "object": "dispute", "amount": 399,
					"currency": "eur", "status": "needs_response", "created": 1700000000,
				}},
			})
		case "/v1/refunds":
			_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "has_more": false, "data": []any{}})
		default:
			http.Error(w, `{"error":{"message":"unexpected path"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	adapter := newPackAdapterForTest(t, srv.URL)
	inspection, err := adapter.InspectPackPayment(context.Background(), domain.Purchase{
		ID: domain.NewPurchaseID(), StripeCheckoutSessionID: "cs_test_disputed", Mode: domain.PaymentModeTest,
	})
	if err != nil {
		t.Fatalf("InspectPackPayment: %v", err)
	}
	if inspection.DisputeID != "dp_test_disputed" || inspection.DisputeStatus != "needs_response" {
		t.Errorf("inspection = %+v, want provider dispute surfaced without a local id", inspection)
	}
}

var _ = time.Second
