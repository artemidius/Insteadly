package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/stripe/stripe-go/v87/webhook"

	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type fakeBilling struct {
	mu             sync.Mutex
	checkoutURL    string
	portalURL      string
	invoiceResult  domain.InvoiceResult
	webhookEvent   domain.BillingEvent
	lastUser       domain.User
	lastInvoiceReq domain.InvoiceRequest
	lastKey        string
}

func (f *fakeBilling) CreateSubscriptionCheckout(_ context.Context, user domain.User, key string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastUser, f.lastKey = user, key
	return f.checkoutURL, nil
}

func (f *fakeBilling) CreatePortalSession(_ context.Context, user domain.User, key string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastUser, f.lastKey = user, key
	if user.Billing == nil || user.Billing.CustomerID == "" {
		return "", ports.ErrNotFound
	}
	return f.portalURL, nil
}

func (f *fakeBilling) CreateInvoice(_ context.Context, user domain.User, req domain.InvoiceRequest, key string) (domain.InvoiceResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lastUser, f.lastInvoiceReq, f.lastKey = user, req, key
	return f.invoiceResult, nil
}

func (f *fakeBilling) HandleBillingWebhook(context.Context, []byte, string) (domain.BillingEvent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.webhookEvent, nil
}

func TestBillingCheckoutStartsHostedSubscription(t *testing.T) {
	ts, a := newTestServerWithApp(t, cookieAuthConfig)
	billing := &fakeBilling{checkoutURL: "https://checkout.stripe.test/sub_1"}
	a.Billing = billing
	cookie, user := registerUser(t, ts, "billing-checkout@example.test", "password123")

	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/billing/checkout", "", cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var body billingRedirectResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.RedirectURL != billing.checkoutURL {
		t.Errorf("redirect_url = %q", body.RedirectURL)
	}
	if billing.lastUser.ID != user.ID {
		t.Errorf("user = %q, want %q", billing.lastUser.ID, user.ID)
	}
}

func TestBillingCheckoutRejectsActiveSubscription(t *testing.T) {
	ts, a := newTestServerWithApp(t, cookieAuthConfig)
	a.Billing = &fakeBilling{checkoutURL: "https://checkout.stripe.test/sub_1"}
	cookie, user := registerUser(t, ts, "billing-active@example.test", "password123")
	if _, err := a.Auth.UpdateBilling(context.Background(), user.ID, func(b *domain.BillingInfo) error {
		b.SubscriptionStatus = "active"
		return nil
	}); err != nil {
		t.Fatalf("UpdateBilling: %v", err)
	}
	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/billing/checkout", "", cookie)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want 409", resp.StatusCode)
	}
}

func TestBillingPortalRequiresCustomer(t *testing.T) {
	ts, a := newTestServerWithApp(t, cookieAuthConfig)
	a.Billing = &fakeBilling{portalURL: "https://billing.stripe.test/session"}
	cookie, _ := registerUser(t, ts, "billing-portal@example.test", "password123")

	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/billing/portal", "", cookie)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want 409", resp.StatusCode)
	}
}

func TestBillingPortalOpensStripePortal(t *testing.T) {
	ts, a := newTestServerWithApp(t, cookieAuthConfig)
	a.Billing = &fakeBilling{portalURL: "https://billing.stripe.test/session"}
	cookie, user := registerUser(t, ts, "billing-portal-ok@example.test", "password123")
	if _, err := a.Auth.UpdateBilling(context.Background(), user.ID, func(b *domain.BillingInfo) error {
		b.CustomerID = "cus_1"
		return nil
	}); err != nil {
		t.Fatalf("UpdateBilling: %v", err)
	}
	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/billing/portal", "", cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var body billingRedirectResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.RedirectURL != "https://billing.stripe.test/session" {
		t.Errorf("redirect_url = %q", body.RedirectURL)
	}
}

func TestBillingInvoiceCreatesAndPersistsState(t *testing.T) {
	const apiKey = "invoice-api-key"
	ts, a := newTestServerWithApp(t, func(c *config.Config) {
		cookieAuthConfig(c)
		c.API.Key = apiKey
	})
	billing := &fakeBilling{invoiceResult: domain.InvoiceResult{
		CustomerID: "cus_1", InvoiceID: "in_1", Status: "open",
		HostedInvoiceURL: "https://invoice.stripe.test/i/in_1",
	}}
	a.Billing = billing
	_, user := registerUser(t, ts, "invoice-owner@example.test", "password123")

	resp := doJSON(t, ts, http.MethodPost, "/api/v1/billing/invoices",
		fmt.Sprintf(`{"user_id":%q,"description":"Clinic pilot","amount_cents":4900,"currency":"eur","days_until_due":30}`, user.ID),
		map[string]string{"Authorization": "Bearer " + apiKey, "Idempotency-Key": "invoice-key"})
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201", resp.StatusCode)
	}
	if billing.lastInvoiceReq.AmountCents != 4900 || billing.lastUser.ID != user.ID {
		t.Errorf("request = %+v user = %q", billing.lastInvoiceReq, billing.lastUser.ID)
	}
	got, err := a.Auth.GetUser(context.Background(), user.ID)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if got.Billing == nil || got.Billing.CustomerID != "cus_1" || got.Billing.LatestInvoiceID != "in_1" {
		t.Fatalf("billing = %+v", got.Billing)
	}
}

func TestBillingInvoiceRequiresAPIKeyAndIdempotencyKey(t *testing.T) {
	ts, a := newTestServerWithApp(t, cookieAuthConfig)
	a.Billing = &fakeBilling{invoiceResult: domain.InvoiceResult{InvoiceID: "in_1"}}
	_, user := registerUser(t, ts, "invoice-keys@example.test", "password123")
	body := fmt.Sprintf(`{"user_id":%q,"description":"Clinic pilot","amount_cents":4900}`, user.ID)

	resp := doJSON(t, ts, http.MethodPost, "/api/v1/billing/invoices", body, nil)
	if resp.StatusCode != http.StatusNotImplemented {
		t.Fatalf("no api key status = %d, want 501", resp.StatusCode)
	}

	ts2, a2 := newTestServerWithApp(t, func(c *config.Config) {
		cookieAuthConfig(c)
		c.API.Key = "invoice-api-key"
	})
	a2.Billing = &fakeBilling{invoiceResult: domain.InvoiceResult{InvoiceID: "in_1"}}
	_, user2 := registerUser(t, ts2, "invoice-no-key@example.test", "password123")
	body = fmt.Sprintf(`{"user_id":%q,"description":"Clinic pilot","amount_cents":4900}`, user2.ID)
	resp = doJSON(t, ts2, http.MethodPost, "/api/v1/billing/invoices", body,
		map[string]string{"Authorization": "Bearer invoice-api-key"})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing idempotency status = %d, want 400", resp.StatusCode)
	}
}

func billingWebhookSignedPayload(t *testing.T, eventType, object string) *webhook.SignedPayload {
	t.Helper()
	payload := fmt.Sprintf(`{"id":"evt_billing_http","object":"event","api_version":"2020-01-01.basil",
		"type":%q,"data":{"object":%s}}`, eventType, object)
	return webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{
		Payload: []byte(payload), Secret: httpWebhookSecret,
	})
}

func postStripeWebhookAt(t *testing.T, ts *httptest.Server, payload []byte, signature string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, ts.URL+"/webhooks/payments/stripe", strings.NewReader(string(payload)))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Stripe-Signature", signature)
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("post webhook: %v", err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestBillingWebhookAppliesSubscriptionState(t *testing.T) {
	ts, a := newTestServerWithApp(t, stripeServerConfig)
	cookie, user := registerUser(t, ts, "billing-webhook@example.test", "password123")
	a.Billing = &fakeBilling{webhookEvent: domain.BillingEvent{
		UserID: user.ID, CustomerID: "cus_1", SubscriptionID: "sub_1",
		SubscriptionStatus: "active", InvoiceID: "in_1", InvoiceStatus: "paid",
	}}
	signed := billingWebhookSignedPayload(t, "customer.subscription.updated",
		`{"id":"sub_1","object":"subscription"}`)
	resp := postStripeWebhookAt(t, ts, signed.Payload, signed.Header)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("webhook status = %d, want 200", resp.StatusCode)
	}
	got, err := a.Auth.GetUser(context.Background(), user.ID)
	if err != nil {
		t.Fatalf("GetUser: %v", err)
	}
	if got.Billing == nil || got.Billing.CustomerID != "cus_1" || got.Billing.SubscriptionStatus != "active" {
		t.Fatalf("billing = %+v", got.Billing)
	}
	me := doWithCookie(t, ts, http.MethodGet, "/api/v1/auth/me", "", cookie)
	if me.StatusCode != http.StatusOK {
		t.Fatalf("me status = %d", me.StatusCode)
	}
	var envelope userEnvelope
	if err := json.NewDecoder(me.Body).Decode(&envelope); err != nil {
		t.Fatalf("decode me: %v", err)
	}
	if envelope.User.Billing == nil || envelope.User.Billing.SubscriptionID != "sub_1" {
		t.Errorf("me billing = %+v", envelope.User.Billing)
	}
}

func TestBillingWebhookRejectsBadSignature(t *testing.T) {
	ts, a := newTestServerWithApp(t, stripeServerConfig)
	a.Billing = &fakeBilling{webhookEvent: domain.BillingEvent{UserID: domain.NewUserID()}}
	signed := billingWebhookSignedPayload(t, "customer.subscription.updated",
		`{"id":"sub_1","object":"subscription"}`)
	tampered := append([]byte{}, signed.Payload...)
	tampered[len(tampered)-2] ^= 0x01
	resp := postStripeWebhookAt(t, ts, tampered, signed.Header)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", resp.StatusCode)
	}
}
