package stripe

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/stripe/stripe-go/v87/webhook"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type stripeRequest struct {
	method string
	path   string
	form   url.Values
	idem   string
	auth   string
}

type stripeResponse struct {
	status int
	body   string
}

func newStripeRoutes(t *testing.T, routes map[string]stripeResponse) (*httptest.Server, func() []stripeRequest) {
	t.Helper()
	var (
		mu   sync.Mutex
		seen []stripeRequest
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		key := r.Method + " " + r.URL.Path
		mu.Lock()
		seen = append(seen, stripeRequest{
			method: r.Method,
			path:   r.URL.Path,
			form:   r.PostForm,
			idem:   r.Header.Get("Idempotency-Key"),
			auth:   r.Header.Get("Authorization"),
		})
		mu.Unlock()
		resp, ok := routes[key]
		if !ok {
			http.Error(w, `{"error":{"message":"unexpected path"}}`, http.StatusNotFound)
			return
		}
		if resp.status == 0 {
			resp.status = http.StatusOK
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(resp.status)
		_, _ = w.Write([]byte(resp.body))
	}))
	t.Cleanup(srv.Close)
	return srv, func() []stripeRequest {
		mu.Lock()
		defer mu.Unlock()
		return append([]stripeRequest(nil), seen...)
	}
}

func newBillingAdapter(t *testing.T, baseURL string) *Adapter {
	t.Helper()
	adapter, err := New(Config{
		SecretKey:           testSecretKey,
		WebhookSecret:       testWebhookSecret,
		PriceID:             testPriceID,
		SubscriptionPriceID: "price_subscription_123",
		SuccessURL:          "https://example.test/dashboard",
		CancelURL:           "https://example.test/orders",
		BaseURL:             baseURL,
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return adapter
}

func requestAt(requests []stripeRequest, method, path string) stripeRequest {
	for _, request := range requests {
		if request.method == method && request.path == path {
			return request
		}
	}
	return stripeRequest{}
}

func TestCreateSubscriptionCheckout(t *testing.T) {
	srv, requests := newStripeRoutes(t, map[string]stripeResponse{
		"POST /v1/checkout/sessions": {body: `{"id":"cs_sub_1","object":"checkout.session","url":"https://checkout.stripe.test/sub_1"}`},
	})
	adapter := newBillingAdapter(t, srv.URL)
	user := domain.User{ID: domain.NewUserID(), Email: "clinic@example.test"}

	redirect, err := adapter.CreateSubscriptionCheckout(context.Background(), user, "checkout-key")
	if err != nil {
		t.Fatalf("CreateSubscriptionCheckout: %v", err)
	}
	if redirect != "https://checkout.stripe.test/sub_1" {
		t.Errorf("redirect = %q", redirect)
	}
	got := requestAt(requests(), "POST", "/v1/checkout/sessions")
	wants := map[string]string{
		"mode":                                 "subscription",
		"success_url":                          "https://example.test/dashboard?billing=success",
		"cancel_url":                           "https://example.test/dashboard",
		"client_reference_id":                  string(user.ID),
		"customer_email":                       user.Email,
		"line_items[0][price]":                 "price_subscription_123",
		"line_items[0][quantity]":              "1",
		"metadata[user_id]":                    string(user.ID),
		"subscription_data[metadata][user_id]": string(user.ID),
		"integration_identifier":               billingCheckoutIntegrationIdentifier,
	}
	for field, want := range wants {
		if got.form.Get(field) != want {
			t.Errorf("%s = %q, want %q", field, got.form.Get(field), want)
		}
	}
	if got.form.Get("customer") != "" {
		t.Errorf("customer = %q, want empty when no Stripe customer exists", got.form.Get("customer"))
	}
	if !strings.Contains(got.auth, testSecretKey) {
		t.Errorf("Authorization = %q", got.auth)
	}
	if !strings.Contains(got.idem, string(user.ID)) || !strings.Contains(got.idem, "checkout-key") {
		t.Errorf("Idempotency-Key = %q, want user-scoped checkout key", got.idem)
	}
}

func TestCreateSubscriptionCheckoutUsesExistingCustomer(t *testing.T) {
	srv, requests := newStripeRoutes(t, map[string]stripeResponse{
		"POST /v1/checkout/sessions": {body: `{"id":"cs_sub_1","object":"checkout.session","url":"https://checkout.stripe.test/sub_1"}`},
	})
	adapter := newBillingAdapter(t, srv.URL)
	user := domain.User{
		ID:      domain.NewUserID(),
		Email:   "clinic@example.test",
		Billing: &domain.BillingInfo{CustomerID: "cus_existing"},
	}
	if _, err := adapter.CreateSubscriptionCheckout(context.Background(), user, ""); err != nil {
		t.Fatalf("CreateSubscriptionCheckout: %v", err)
	}
	got := requestAt(requests(), "POST", "/v1/checkout/sessions")
	if got.form.Get("customer") != "cus_existing" {
		t.Errorf("customer = %q, want cus_existing", got.form.Get("customer"))
	}
	if got.form.Get("customer_email") != "" {
		t.Errorf("customer_email = %q, want empty with an existing customer", got.form.Get("customer_email"))
	}
}

func TestCreatePortalSession(t *testing.T) {
	srv, requests := newStripeRoutes(t, map[string]stripeResponse{
		"POST /v1/billing_portal/sessions": {body: `{"id":"bps_1","object":"billing_portal.session","url":"https://billing.stripe.test/session"}`},
	})
	adapter := newBillingAdapter(t, srv.URL)
	user := domain.User{
		ID:      domain.NewUserID(),
		Email:   "clinic@example.test",
		Billing: &domain.BillingInfo{CustomerID: "cus_existing"},
	}

	redirect, err := adapter.CreatePortalSession(context.Background(), user, "portal-key")
	if err != nil {
		t.Fatalf("CreatePortalSession: %v", err)
	}
	if redirect != "https://billing.stripe.test/session" {
		t.Errorf("redirect = %q", redirect)
	}
	got := requestAt(requests(), "POST", "/v1/billing_portal/sessions")
	if got.form.Get("customer") != "cus_existing" {
		t.Errorf("customer = %q", got.form.Get("customer"))
	}
	if got.form.Get("return_url") != "https://example.test/dashboard" {
		t.Errorf("return_url = %q", got.form.Get("return_url"))
	}
	if !strings.Contains(got.idem, string(user.ID)) || !strings.Contains(got.idem, "portal-key") {
		t.Errorf("Idempotency-Key = %q", got.idem)
	}
}

func TestCreatePortalSessionRequiresCustomer(t *testing.T) {
	adapter := newBillingAdapter(t, "")
	user := domain.User{ID: domain.NewUserID(), Email: "clinic@example.test"}
	if _, err := adapter.CreatePortalSession(context.Background(), user, ""); !errors.Is(err, ports.ErrNotFound) {
		t.Fatalf("CreatePortalSession error = %v, want ErrNotFound", err)
	}
}

func TestCreateInvoice(t *testing.T) {
	srv, requests := newStripeRoutes(t, map[string]stripeResponse{
		"POST /v1/customers": {
			body: `{"id":"cus_new","object":"customer"}`,
		},
		"POST /v1/invoiceitems": {
			body: `{"id":"ii_1","object":"invoiceitem"}`,
		},
		"POST /v1/invoices": {
			body: `{"id":"in_1","object":"invoice","status":"draft"}`,
		},
		"POST /v1/invoices/in_1/finalize": {
			body: `{"id":"in_1","object":"invoice","status":"open","hosted_invoice_url":"https://invoice.stripe.test/i/in_1"}`,
		},
		"POST /v1/invoices/in_1/send": {
			body: `{"id":"in_1","object":"invoice","status":"open","hosted_invoice_url":"https://invoice.stripe.test/i/in_1"}`,
		},
	})
	adapter := newBillingAdapter(t, srv.URL)
	user := domain.User{ID: domain.NewUserID(), Email: "clinic@example.test"}

	result, err := adapter.CreateInvoice(context.Background(), user, domain.InvoiceRequest{
		Description:  "Clinic pilot",
		AmountCents:  4900,
		Currency:     "EUR",
		DaysUntilDue: 30,
	}, "invoice-key")
	if err != nil {
		t.Fatalf("CreateInvoice: %v", err)
	}
	if result.CustomerID != "cus_new" || result.InvoiceID != "in_1" || result.Status != "open" ||
		result.HostedInvoiceURL != "https://invoice.stripe.test/i/in_1" {
		t.Errorf("result = %+v", result)
	}

	all := requests()
	if got := requestAt(all, "POST", "/v1/customers"); got.form.Get("email") != user.Email ||
		got.form.Get("metadata[user_id]") != string(user.ID) {
		t.Errorf("customer request = %+v", got.form)
	}
	if got := requestAt(all, "POST", "/v1/invoiceitems"); got.form.Get("amount") != "4900" ||
		got.form.Get("currency") != "eur" || got.form.Get("customer") != "cus_new" ||
		got.form.Get("description") != "Clinic pilot" {
		t.Errorf("invoice item request = %+v", got.form)
	}
	if got := requestAt(all, "POST", "/v1/invoices"); got.form.Get("customer") != "cus_new" ||
		got.form.Get("collection_method") != "send_invoice" ||
		got.form.Get("days_until_due") != "30" ||
		got.form.Get("pending_invoice_items_behavior") != "include" ||
		got.form.Get("metadata[user_id]") != string(user.ID) {
		t.Errorf("invoice request = %+v", got.form)
	}
	if got := requestAt(all, "POST", "/v1/invoices/in_1/finalize"); got.idem == "" {
		t.Error("finalize request has no idempotency key")
	}
	if got := requestAt(all, "POST", "/v1/invoices/in_1/send"); got.idem == "" {
		t.Error("send request has no idempotency key")
	}
	for _, request := range all {
		if !strings.Contains(request.idem, string(user.ID)) || !strings.Contains(request.idem, "invoice-key") {
			t.Errorf("%s %s Idempotency-Key = %q", request.method, request.path, request.idem)
		}
	}
}

func TestCreateInvoiceUsesExistingCustomer(t *testing.T) {
	srv, requests := newStripeRoutes(t, map[string]stripeResponse{
		"POST /v1/invoiceitems": {body: `{"id":"ii_1","object":"invoiceitem"}`},
		"POST /v1/invoices":     {body: `{"id":"in_1","object":"invoice","status":"open"}`},
		"POST /v1/invoices/in_1/send": {
			body: `{"id":"in_1","object":"invoice","status":"open"}`,
		},
	})
	adapter := newBillingAdapter(t, srv.URL)
	user := domain.User{
		ID:      domain.NewUserID(),
		Email:   "clinic@example.test",
		Billing: &domain.BillingInfo{CustomerID: "cus_existing"},
	}
	if _, err := adapter.CreateInvoice(context.Background(), user, domain.InvoiceRequest{
		Description: "Clinic pilot", AmountCents: 4900, Currency: "eur", DaysUntilDue: 14,
	}, "existing-key"); err != nil {
		t.Fatalf("CreateInvoice: %v", err)
	}
	for _, request := range requests() {
		if request.path == "/v1/customers" {
			t.Fatal("existing customer was recreated")
		}
	}
}

func TestCreateInvoiceValidates(t *testing.T) {
	adapter := newBillingAdapter(t, "")
	user := domain.User{ID: domain.NewUserID(), Email: "clinic@example.test"}
	valid := domain.InvoiceRequest{Description: "Clinic", AmountCents: 100, Currency: "eur", DaysUntilDue: 14}
	cases := map[string]struct {
		mutate func(*domain.InvoiceRequest)
		key    string
	}{
		"missing idempotency": {mutate: func(*domain.InvoiceRequest) {}, key: ""},
		"missing description": {mutate: func(r *domain.InvoiceRequest) { r.Description = " " }, key: "key"},
		"zero amount":         {mutate: func(r *domain.InvoiceRequest) { r.AmountCents = 0 }, key: "key"},
		"bad currency":        {mutate: func(r *domain.InvoiceRequest) { r.Currency = "euro" }, key: "key"},
		"zero due days":       {mutate: func(r *domain.InvoiceRequest) { r.DaysUntilDue = 0 }, key: "key"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			req := valid
			tc.mutate(&req)
			if _, err := adapter.CreateInvoice(context.Background(), user, req, tc.key); err == nil {
				t.Fatal("CreateInvoice succeeded, want rejection")
			}
		})
	}
}

func billingSignedPayload(t *testing.T, eventType, object string) *webhook.SignedPayload {
	t.Helper()
	payload := fmt.Sprintf(`{"id":"evt_billing_1","object":"event","api_version":"2020-01-01.basil",
		"type":%q,"data":{"object":%s}}`, eventType, object)
	return webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{
		Payload: []byte(payload), Secret: testWebhookSecret,
	})
}

func TestHandleBillingWebhookSubscription(t *testing.T) {
	srv, _ := newStripeRoutes(t, map[string]stripeResponse{
		"GET /v1/subscriptions/sub_1": {body: `{
			"id":"sub_1","object":"subscription","status":"active",
			"customer":{"id":"cus_1","object":"customer"},
			"metadata":{"user_id":"user_1"},
			"items":{"object":"list","data":[{"id":"si_1","object":"subscription_item","current_period_end":1893456000}]}
		}`},
	})
	adapter := newBillingAdapter(t, srv.URL)
	signed := billingSignedPayload(t, "customer.subscription.updated",
		`{"id":"sub_1","object":"subscription","metadata":{"user_id":"user_1"}}`)

	event, err := adapter.HandleBillingWebhook(context.Background(), signed.Payload, signed.Header)
	if err != nil {
		t.Fatalf("HandleBillingWebhook: %v", err)
	}
	if event.UserID != "user_1" || event.CustomerID != "cus_1" || event.SubscriptionID != "sub_1" ||
		event.SubscriptionStatus != "active" || event.CurrentPeriodEnd == nil {
		t.Errorf("event = %+v", event)
	}
}

func TestHandleBillingWebhookCheckoutCompleted(t *testing.T) {
	srv, _ := newStripeRoutes(t, map[string]stripeResponse{
		"GET /v1/subscriptions/sub_1": {body: `{
			"id":"sub_1","object":"subscription","status":"trialing",
			"customer":{"id":"cus_1","object":"customer"},
			"metadata":{"user_id":"user_1"},
			"items":{"object":"list","data":[{"id":"si_1","object":"subscription_item","current_period_end":1893456000}]}
		}`},
	})
	adapter := newBillingAdapter(t, srv.URL)
	signed := billingSignedPayload(t, "checkout.session.completed", `{
		"id":"cs_1","object":"checkout.session","mode":"subscription",
		"client_reference_id":"user_1","metadata":{"user_id":"user_1"},
		"customer":{"id":"cus_1","object":"customer"},
		"subscription":{"id":"sub_1","object":"subscription"},
		"invoice":{"id":"in_1","object":"invoice","status":"open","hosted_invoice_url":"https://invoice.stripe.test/i/in_1"}
	}`)

	event, err := adapter.HandleBillingWebhook(context.Background(), signed.Payload, signed.Header)
	if err != nil {
		t.Fatalf("HandleBillingWebhook: %v", err)
	}
	if event.UserID != "user_1" || event.SubscriptionStatus != "trialing" ||
		event.CustomerID != "cus_1" || event.InvoiceID != "in_1" ||
		event.InvoiceStatus != "open" || event.InvoiceURL == "" {
		t.Errorf("event = %+v", event)
	}
}

func TestHandleBillingWebhookInvoice(t *testing.T) {
	srv, _ := newStripeRoutes(t, map[string]stripeResponse{
		"GET /v1/invoices/in_1": {body: `{
			"id":"in_1","object":"invoice","status":"paid",
			"customer":{"id":"cus_1","object":"customer"},
			"hosted_invoice_url":"https://invoice.stripe.test/i/in_1",
			"parent":{"type":"subscription_details","subscription_details":{
				"metadata":{"user_id":"user_1"},"subscription":{"id":"sub_1","object":"subscription"}}}
		}`},
	})
	adapter := newBillingAdapter(t, srv.URL)
	signed := billingSignedPayload(t, "invoice.paid", `{"id":"in_1","object":"invoice"}`)

	event, err := adapter.HandleBillingWebhook(context.Background(), signed.Payload, signed.Header)
	if err != nil {
		t.Fatalf("HandleBillingWebhook: %v", err)
	}
	if event.UserID != "user_1" || event.InvoiceID != "in_1" || event.InvoiceStatus != "paid" ||
		event.InvoiceURL != "https://invoice.stripe.test/i/in_1" || event.SubscriptionID != "sub_1" {
		t.Errorf("event = %+v", event)
	}
}

func TestHandleBillingWebhookRejectsBadSignature(t *testing.T) {
	adapter := newBillingAdapter(t, "")
	signed := billingSignedPayload(t, "invoice.paid", `{"id":"in_1","object":"invoice"}`)
	if _, err := adapter.HandleBillingWebhook(context.Background(), signed.Payload, "bad-signature"); !errors.Is(err, ports.ErrInvalidWebhookSignature) {
		t.Fatalf("error = %v, want ErrInvalidWebhookSignature", err)
	}
}

func TestPaymentWebhookIgnoresUnpaidAndSubscriptionSessions(t *testing.T) {
	adapter := newAdapter(t, "")
	cases := map[string]string{
		"unpaid": `{"id":"cs_1","object":"checkout.session","mode":"payment","payment_status":"unpaid",
			"client_reference_id":"order_1","metadata":{"order_id":"order_1"}}`,
		"subscription": `{"id":"cs_1","object":"checkout.session","mode":"subscription","payment_status":"paid",
			"client_reference_id":"user_1","metadata":{"user_id":"user_1"}}`,
	}
	for name, object := range cases {
		t.Run(name, func(t *testing.T) {
			signed := billingSignedPayload(t, "checkout.session.completed", object)
			event, err := adapter.HandleWebhook(context.Background(), signed.Payload, signed.Header)
			if err != nil {
				t.Fatalf("HandleWebhook: %v", err)
			}
			if event.Paid || event.OrderID != "" {
				t.Errorf("event = %+v, want ignored session", event)
			}
		})
	}
}
