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

	"github.com/stripe/stripe-go/v87/webhook"

	"github.com/artemidius/insteadly/internal/core/domain"
)

type liveStripeFixture struct {
	server        *httptest.Server
	mu            sync.Mutex
	checkoutCalls int
	priceCalls    int
	productCalls  int
	lastForm      url.Values
	price         map[string]any
	product       map[string]any
	webhook       map[string]any
	account       map[string]any
}

func defaultLivePrice() map[string]any {
	return map[string]any{
		"id": "price_live_5", "object": "price", "livemode": true, "active": true,
		"type": "one_time", "billing_scheme": "per_unit", "currency": "eur",
		"unit_amount": 399, "tax_behavior": "inclusive", "product": "prod_live_5",
	}
}

func defaultLiveProduct() map[string]any {
	return map[string]any{
		"id": "prod_live_5", "object": "product", "livemode": true, "active": true,
		"tax_code": map[string]any{"id": "txcd_approved", "object": "tax_code"},
	}
}

func newFakeLiveStripe(t *testing.T, mutate func(*liveStripeFixture)) *liveStripeFixture {
	t.Helper()
	f := &liveStripeFixture{
		price:   defaultLivePrice(),
		product: defaultLiveProduct(),
		webhook: map[string]any{
			"id": "we_live_pack", "object": "webhook_endpoint", "livemode": true,
			"status": "enabled", "url": "https://example.test/webhooks/payments/stripe/credits",
			"enabled_events": []string{
				"checkout.session.completed", "checkout.session.async_payment_succeeded",
				"checkout.session.async_payment_failed", "checkout.session.expired",
				"charge.succeeded", "charge.refunded", "charge.dispute.created", "charge.dispute.closed",
				"refund.created", "refund.updated", "refund.failed",
			},
		},
		account: map[string]any{
			"id": "acct_live", "object": "account", "country": "IT", "default_currency": "eur",
			"charges_enabled": true, "payouts_enabled": true, "details_submitted": true,
			"settings": map[string]any{"invoices": map[string]any{"hosted_payment_method_save": "offer", "default_account_tax_ids": []any{}}},
		},
	}
	if mutate != nil {
		mutate(f)
	}
	f.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		write := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/checkout/sessions":
			if err := r.ParseForm(); err != nil {
				http.Error(w, `{"error":{"message":"bad form"}}`, http.StatusBadRequest)
				return
			}
			f.mu.Lock()
			f.checkoutCalls++
			f.lastForm = r.PostForm
			f.mu.Unlock()
			write(map[string]any{
				"id": "cs_live_1", "object": "checkout.session", "livemode": true,
				"url": "https://checkout.stripe.test/pay/cs_live_1",
			})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/prices/"):
			f.mu.Lock()
			f.priceCalls++
			price := f.price
			f.mu.Unlock()
			write(price)
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/products/"):
			f.mu.Lock()
			f.productCalls++
			product := f.product
			f.mu.Unlock()
			write(product)
		case r.Method == http.MethodGet && r.URL.Path == "/v1/webhook_endpoints":
			write(map[string]any{"object": "list", "has_more": false, "data": []any{f.webhook}})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/tax/settings":
			write(map[string]any{
				"object": "tax.settings", "livemode": true, "status": "active",
				"defaults":    map[string]any{"provider": "stripe", "tax_behavior": "inclusive", "tax_code": "txcd_approved"},
				"head_office": map[string]any{"address": map[string]any{"country": "IT"}},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/tax/registrations":
			write(map[string]any{"object": "list", "has_more": false, "data": []any{
				map[string]any{"id": "taxreg_1", "object": "tax.registration", "livemode": true, "country": "IT", "status": "active"},
			}})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/account":
			write(f.account)
		default:
			http.Error(w, `{"error":{"message":"unexpected path"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(f.server.Close)
	return f
}

func newLiveAdapter(t *testing.T, baseURL string, automaticTax, invoiceCreation bool, taxCode string) *PackAdapter {
	t.Helper()
	adapter, err := NewPackAdapter(PackConfig{
		Mode: domain.PaymentModeLive, SecretKey: "sk_live_synthetic", WebhookSecret: "whsec_live_pack",
		PublicURL: "https://example.test", BaseURL: baseURL,
		AutomaticTax: automaticTax, InvoiceCreation: invoiceCreation, ProductTaxCode: taxCode,
		TaxTreatment: domain.TaxTreatmentInclusive,
	})
	if err != nil {
		t.Fatalf("NewPackAdapter: %v", err)
	}
	return adapter
}

func livePurchase() domain.Purchase {
	return domain.Purchase{
		ID: domain.NewPurchaseID(), OfferID: "calls-5", OfferVersion: "v1", MarketID: "at-vienna",
		Mode: domain.PaymentModeLive, Credits: 5, PriceMinor: 399, Currency: "EUR",
		TaxTreatment: domain.TaxTreatmentInclusive, StripePriceID: "price_live_5",
	}
}

func TestLivePackAdapterAcceptsRestrictedLiveKeyForTheApp(t *testing.T) {
	f := newFakeLiveStripe(t, nil)
	adapter, err := NewPackAdapter(PackConfig{
		Mode: domain.PaymentModeLive, SecretKey: "rk_live_synthetic", WebhookSecret: "whsec_live_pack",
		PublicURL: "https://example.test", BaseURL: f.server.URL,
		TaxTreatment: domain.TaxTreatmentInclusive,
	})
	if err != nil {
		t.Fatalf("restricted live key rejected: %v", err)
	}
	if _, err := adapter.CreatePackCheckout(context.Background(), domain.PackCheckoutInput{
		Purchase: livePurchase(), PriceID: "price_live_5",
	}); err != nil {
		t.Fatalf("restricted live key could not create live checkout: %v", err)
	}
}

func TestLivePackAdapterCheckoutShapeTaxAndInvoice(t *testing.T) {
	f := newFakeLiveStripe(t, nil)
	adapter := newLiveAdapter(t, f.server.URL, true, true, "txcd_approved")
	purchase := livePurchase()
	session, err := adapter.CreatePackCheckout(context.Background(), domain.PackCheckoutInput{
		Purchase: purchase, PriceID: "price_live_5",
	})
	if err != nil {
		t.Fatalf("CreatePackCheckout: %v", err)
	}
	if session.SessionID != "cs_live_1" {
		t.Fatalf("session = %+v", session)
	}
	f.mu.Lock()
	form := f.lastForm
	f.mu.Unlock()
	for field, want := range map[string]string{
		"mode":                       "payment",
		"line_items[0][price]":       "price_live_5",
		"line_items[0][quantity]":    "1",
		"automatic_tax[enabled]":     "true",
		"billing_address_collection": "required",
		"invoice_creation[enabled]":  "true",
		"metadata[purchase_id]":      string(purchase.ID),
		"client_reference_id":        string(purchase.ID),
		"managed_payments[enabled]":  "",
	} {
		if got := form.Get(field); got != want {
			t.Errorf("%s = %q, want %q", field, got, want)
		}
	}
	for _, forbidden := range []string{"subscription", "coupon", "trial", "card", "payment_method_data"} {
		for key := range form {
			if strings.Contains(key, forbidden) {
				t.Errorf("live checkout contains forbidden %q field %q", forbidden, key)
			}
		}
	}
	if form.Get("automatic_tax[enabled]") != "true" || form.Get("invoice_creation[enabled]") != "true" {
		t.Error("explicit live tax/invoice choices were not sent")
	}
}

func TestLivePackAdapterRefusesTaxOrInvoiceWithoutExplicitOwnerInputs(t *testing.T) {
	f := newFakeLiveStripe(t, nil)
	adapter := newLiveAdapter(t, f.server.URL, false, false, "")
	if _, err := adapter.CreatePackCheckout(context.Background(), domain.PackCheckoutInput{
		Purchase: livePurchase(), PriceID: "price_live_5",
	}); err != nil {
		t.Fatalf("checkout without automatic tax: %v", err)
	}
	f.mu.Lock()
	form := f.lastForm
	f.mu.Unlock()
	if form.Get("automatic_tax[enabled]") != "" || form.Get("invoice_creation[enabled]") != "" {
		t.Error("unconfigured live tax/invoice settings were sent")
	}
	if form.Get("managed_payments[enabled]") != "" {
		t.Error("test-only Managed Payments workaround leaked into live")
	}
}

func TestLivePackAdapterValidatesPriceFactsBeforeCharging(t *testing.T) {
	cases := map[string]func(*liveStripeFixture){
		"wrong amount":       func(f *liveStripeFixture) { f.price["unit_amount"] = 398 },
		"wrong currency":     func(f *liveStripeFixture) { f.price["currency"] = "usd" },
		"recurring price":    func(f *liveStripeFixture) { f.price["type"] = "recurring" },
		"inactive price":     func(f *liveStripeFixture) { f.price["active"] = false },
		"test price":         func(f *liveStripeFixture) { f.price["livemode"] = false },
		"wrong tax behavior": func(f *liveStripeFixture) { f.price["tax_behavior"] = "exclusive" },
		"wrong tax code":     func(f *liveStripeFixture) { f.product["tax_code"] = map[string]any{"id": "txcd_other"} },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFakeLiveStripe(t, mutate)
			adapter := newLiveAdapter(t, f.server.URL, true, true, "txcd_approved")
			if _, err := adapter.CreatePackCheckout(context.Background(), domain.PackCheckoutInput{
				Purchase: livePurchase(), PriceID: "price_live_5",
			}); err == nil {
				t.Fatal("mismatched live Price was accepted")
			}
			f.mu.Lock()
			calls := f.checkoutCalls
			f.mu.Unlock()
			if calls != 0 {
				t.Errorf("checkout was created despite Price mismatch: %d", calls)
			}
		})
	}
}

func TestLivePackAdapterRejectsWrongModeKeysAndObjects(t *testing.T) {
	if _, err := NewPackAdapter(PackConfig{
		Mode: domain.PaymentModeLive, SecretKey: "sk_test_123", WebhookSecret: "whsec",
		PublicURL: "https://example.test", TaxTreatment: domain.TaxTreatmentInclusive,
	}); err == nil {
		t.Error("test key accepted for live adapter")
	}
	if _, err := NewPackAdapter(PackConfig{
		Mode: domain.PaymentModeTest, SecretKey: "sk_live_123", WebhookSecret: "whsec",
		PublicURL: "https://example.test",
	}); err == nil {
		t.Error("live key accepted for test adapter")
	}
	if _, err := NewPackAdapter(PackConfig{
		Mode: domain.PaymentModeTest, SecretKey: "rk_test_123", WebhookSecret: "whsec",
		PublicURL: "https://example.test",
	}); err == nil {
		t.Error("restricted test key accepted for test mode")
	}
	// A restricted live key is accepted in live mode; the explicit mode and livemode
	// checks still gate every provider object.
	restrictedLive, err := NewPackAdapter(PackConfig{
		Mode: domain.PaymentModeLive, SecretKey: "rk_live_123", WebhookSecret: "whsec",
		PublicURL: "https://example.test", TaxTreatment: domain.TaxTreatmentInclusive,
	})
	if err != nil || restrictedLive == nil {
		t.Fatalf("restricted live key rejected: %v", err)
	}
	if _, err := NewPackAdapter(PackConfig{
		Mode: domain.PaymentModeLive, SecretKey: "sk_live_123", WebhookSecret: "whsec",
		PublicURL: "http://example.test", TaxTreatment: domain.TaxTreatmentInclusive,
	}); err == nil {
		t.Error("http public URL accepted in live mode")
	}
	if _, err := NewPackAdapter(PackConfig{
		Mode: domain.PaymentModeLive, SecretKey: "sk_live_123", WebhookSecret: "whsec",
		PublicURL: "https://example.test", AutomaticTax: true,
		TaxTreatment: domain.TaxTreatmentInclusive,
	}); err == nil {
		t.Error("live automatic tax without approved tax code accepted")
	}

	// A live adapter must reject a session returned in test mode. A small dedicated
	// server returns a test-mode Checkout Session while still exposing live Prices.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/v1/prices/"):
			_ = json.NewEncoder(w).Encode(defaultLivePrice())
		case strings.HasPrefix(r.URL.Path, "/v1/products/"):
			_ = json.NewEncoder(w).Encode(defaultLiveProduct())
		case r.URL.Path == "/v1/checkout/sessions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "cs_wrong_mode", "object": "checkout.session", "livemode": false,
				"url": "https://checkout.stripe.test/pay/cs_wrong_mode",
			})
		default:
			http.Error(w, `{"error":{"message":"unexpected"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	adapter := newLiveAdapter(t, srv.URL, false, false, "")
	if _, err := adapter.CreatePackCheckout(context.Background(), domain.PackCheckoutInput{
		Purchase: livePurchase(), PriceID: "price_live_5",
	}); err == nil {
		t.Error("test-mode checkout session accepted by live adapter")
	}

	testServer, _ := newFakePackStripe(t, "cs_test_live_guard")
	testAdapter := newPackAdapterForTest(t, testServer.URL)
	if _, err := testAdapter.CreatePackCheckout(context.Background(), domain.PackCheckoutInput{
		Purchase: domain.Purchase{ID: domain.NewPurchaseID(), Mode: domain.PaymentModeTest,
			OfferID: "calls-5", OfferVersion: "v1", MarketID: "at-vienna", PriceMinor: 399,
			Currency: "EUR", TaxTreatment: domain.TaxTreatmentInclusive, StripePriceID: "price_test_pack"},
		PriceID: "price_test_pack",
	}); err != nil {
		t.Fatalf("test adapter rejected test checkout: %v", err)
	}
}

func liveSignedEvent(payload string, secret string) *webhook.SignedPayload {
	return webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: []byte(payload), Secret: secret})
}

func TestLivePackWebhookRequiresSignedLivemodeEvents(t *testing.T) {
	adapter := newLiveAdapter(t, "", false, false, "")
	payload := `{
		"id": "evt_live_paid", "object": "event", "livemode": true, "type": "checkout.session.completed",
		"created": 1760000100,
		"data": {"object": {
			"id": "cs_live_paid", "object": "checkout.session", "livemode": true,
			"payment_status": "paid", "amount_subtotal": 399, "amount_total": 399,
			"total_details": {"amount_tax": 0}, "currency": "eur",
			"metadata": {"purchase_id": "0123456789abcdef0123456789abcdef"},
			"payment_intent": {"id": "pi_live_paid"},
			"invoice": {"id": "in_live_paid", "hosted_invoice_url": "https://invoice.stripe.test/in_live_paid"}
		}}
	}`
	signed := liveSignedEvent(payload, "whsec_live_pack")
	event, ok, err := adapter.HandleWebhook(context.Background(), signed.Payload, signed.Header)
	if err != nil || !ok {
		t.Fatalf("live webhook ok=%v err=%v", ok, err)
	}
	if event.SessionID != "cs_live_paid" || event.InvoiceID != "in_live_paid" ||
		event.InvoiceURL != "https://invoice.stripe.test/in_live_paid" || !event.Paid {
		t.Errorf("live event = %+v", event)
	}

	// Missing/false event livemode, a test-mode object, and a test-adapter event are all
	// rejected rather than acknowledged as a valid live webhook.
	noLive := strings.Replace(payload, `"object": "event", "livemode": true`, `"object": "event"`, 1)
	if _, _, err := adapter.HandleWebhook(context.Background(), liveSignedEvent(noLive, "whsec_live_pack").Payload, liveSignedEvent(noLive, "whsec_live_pack").Header); err == nil {
		t.Error("live event without livemode accepted")
	}
	testObject := strings.Replace(payload, `"object": "checkout.session", "livemode": true`, `"object": "checkout.session", "livemode": false`, 1)
	signed = liveSignedEvent(testObject, "whsec_live_pack")
	if _, _, err := adapter.HandleWebhook(context.Background(), signed.Payload, signed.Header); err == nil {
		t.Error("test-mode checkout object accepted by live adapter")
	}
	testAdapter := newPackAdapterForTest(t, "")
	if _, _, err := testAdapter.HandleWebhook(context.Background(), liveSignedEvent(payload, "whsec_pack").Payload, liveSignedEvent(payload, "whsec_pack").Header); err == nil {
		t.Error("live event accepted by test adapter")
	}
}

func TestLiveReadinessReportsProviderStateForTheAccountant(t *testing.T) {
	f := newFakeLiveStripe(t, nil)
	adapter := newLiveAdapter(t, f.server.URL, true, true, "txcd_approved")
	packs := []domain.PackOffer{
		{OfferID: "calls-5", Credits: 5, PriceMinor: 399, Currency: "EUR", TaxTreatment: domain.TaxTreatmentInclusive, StripePriceID: strptr("price_live_5")},
		{OfferID: "calls-10", Credits: 10, PriceMinor: 399, Currency: "EUR", TaxTreatment: domain.TaxTreatmentInclusive, StripePriceID: strptr("price_live_10")},
		{OfferID: "calls-20", Credits: 20, PriceMinor: 399, Currency: "EUR", TaxTreatment: domain.TaxTreatmentInclusive, StripePriceID: strptr("price_live_20")},
	}
	report, err := adapter.CheckLiveReadiness(context.Background(), packs)
	if err != nil {
		t.Fatalf("CheckLiveReadiness: %v", err)
	}
	if !report.Ready || !report.KeyLiveModeVerified || len(report.Prices) != 3 || !report.Prices[0].OK {
		t.Fatalf("readiness report = %+v", report)
	}
	if !report.Webhook.Found || !report.Webhook.LiveMode || !report.Webhook.EventsOK || report.Webhook.Status != "enabled" {
		t.Errorf("webhook readiness = %+v", report.Webhook)
	}
	if !report.Tax.Checked || !report.Tax.LiveMode || report.Tax.Status != "active" || len(report.Tax.Registrations) != 1 {
		t.Errorf("tax readiness = %+v", report.Tax)
	}
	if !report.Receipts.Checked || !report.Receipts.ChargesEnabled || report.Receipts.InvoiceHostedPaymentMethodSet != "offer" {
		t.Errorf("receipt readiness = %+v", report.Receipts)
	}
}

func TestLiveReadinessDetectsMissingWebhookEventsAndPriceMismatch(t *testing.T) {
	f := newFakeLiveStripe(t, func(f *liveStripeFixture) {
		f.webhook["enabled_events"] = []string{"checkout.session.completed"}
		f.price["unit_amount"] = 1
	})
	adapter := newLiveAdapter(t, f.server.URL, true, true, "txcd_approved")
	report, err := adapter.CheckLiveReadiness(context.Background(), []domain.PackOffer{
		{OfferID: "calls-5", Credits: 5, PriceMinor: 399, Currency: "EUR", TaxTreatment: domain.TaxTreatmentInclusive, StripePriceID: strptr("price_live_5")},
		{OfferID: "calls-10", Credits: 10, PriceMinor: 399, Currency: "EUR", TaxTreatment: domain.TaxTreatmentInclusive, StripePriceID: strptr("price_live_10")},
		{OfferID: "calls-20", Credits: 20, PriceMinor: 399, Currency: "EUR", TaxTreatment: domain.TaxTreatmentInclusive, StripePriceID: strptr("price_live_20")},
	})
	if err != nil {
		t.Fatalf("CheckLiveReadiness: %v", err)
	}
	if report.Ready {
		t.Fatal("readiness reported ready with missing events and wrong amount")
	}
	if report.Prices[0].OK {
		t.Error("wrong amount Price reported OK")
	}
	if report.Webhook.EventsOK || len(report.Webhook.MissingEvents) == 0 {
		t.Errorf("missing webhook events not reported: %+v", report.Webhook)
	}
	if len(report.Issues) == 0 {
		t.Error("no issues reported")
	}
}

func strptr(s string) *string { return &s }

func TestLivePackWebhookRejectsWrongObjectLivemode(t *testing.T) {
	adapter := newLiveAdapter(t, "", false, false, "")
	cases := map[string]string{
		"charge":  `{"id":"evt_live_charge","object":"event","livemode":true,"type":"charge.succeeded","created":1760000200,"data":{"object":{"id":"ch_live","object":"charge","livemode":false,"amount":399,"amount_refunded":0,"paid":true,"currency":"eur","metadata":{"purchase_id":"0123456789abcdef0123456789abcdef"}}}}`,
		"dispute": `{"id":"evt_live_dispute","object":"event","livemode":true,"type":"charge.dispute.created","created":1760000201,"data":{"object":{"id":"dp_live","object":"dispute","livemode":false,"amount":399,"currency":"eur","status":"needs_response","payment_intent":{"id":"pi_live"}}}}`,
	}
	for name, payload := range cases {
		t.Run(name, func(t *testing.T) {
			signed := liveSignedEvent(payload, "whsec_live_pack")
			if _, _, err := adapter.HandleWebhook(context.Background(), signed.Payload, signed.Header); err == nil {
				t.Fatal("wrong-livemode object accepted in live webhook")
			}
		})
	}
}

func TestLiveInspectRejectsWrongObjectLivemode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/checkout/sessions/cs_live_inspect":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "cs_live_inspect", "object": "checkout.session", "livemode": true,
				"payment_status": "paid", "amount_total": 399, "currency": "eur",
				"payment_intent": "pi_live_inspect",
			})
		case "/v1/payment_intents/pi_live_inspect":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "pi_live_inspect", "object": "payment_intent", "livemode": true,
				"latest_charge": "ch_live_inspect",
			})
		case "/v1/charges/ch_live_inspect":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "ch_live_inspect", "object": "charge", "livemode": false,
				"amount": 399, "amount_refunded": 0,
			})
		default:
			http.Error(w, `{"error":{"message":"unexpected"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	adapter := newLiveAdapter(t, srv.URL, false, false, "")
	if _, err := adapter.InspectPackPayment(context.Background(), domain.Purchase{
		ID: domain.NewPurchaseID(), Mode: domain.PaymentModeLive,
		StripeCheckoutSessionID: "cs_live_inspect",
	}); err == nil {
		t.Error("wrong-livemode charge accepted during inspection")
	}
}
