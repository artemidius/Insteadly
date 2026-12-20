package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	"github.com/artemidius/insteadly/internal/adapters/catalogue/paymenttest"
	idfake "github.com/artemidius/insteadly/internal/adapters/identity/fake"
	paymentsstripe "github.com/artemidius/insteadly/internal/adapters/payments/stripe"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/app"
	"github.com/artemidius/insteadly/internal/core/config"
	corecredits "github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/stripe/stripe-go/v87/webhook"
)

type creditsStage struct {
	ts         *httptest.Server
	app        *app.App
	provider   *idfake.Fake
	cfg        config.Config
	store      *local.Store
	credits    *corecredits.Service
	packServer *httptest.Server
}

func newFakePackStripeForHTTPMode(t *testing.T, live bool, taxBehavior ...string) *httptest.Server {
	t.Helper()
	tax := "inclusive"
	if len(taxBehavior) > 0 && taxBehavior[0] != "" {
		tax = taxBehavior[0]
	}
	var mu sync.Mutex
	sessions := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1/checkout/sessions":
			if err := r.ParseForm(); err != nil {
				http.Error(w, `{"error":{"message":"bad form"}}`, http.StatusBadRequest)
				return
			}
			purchaseID := r.PostForm.Get("metadata[purchase_id]")
			sessionID := "cs_test_" + purchaseID
			mu.Lock()
			sessions[sessionID] = "https://checkout.stripe.test/pay/" + sessionID
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": sessionID, "object": "checkout.session", "livemode": live,
				"url": "https://checkout.stripe.test/pay/" + sessionID,
			})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/checkout/sessions/"):
			sessionID := strings.TrimPrefix(r.URL.Path, "/v1/checkout/sessions/")
			mu.Lock()
			url := sessions[sessionID]
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": sessionID, "object": "checkout.session", "livemode": live, "url": url,
			})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/prices/"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": strings.TrimPrefix(r.URL.Path, "/v1/prices/"), "object": "price", "livemode": live,
				"active": true, "type": "one_time", "billing_scheme": "per_unit",
				"currency": "eur", "unit_amount": 399, "tax_behavior": tax,
				"product": "prod_http_live",
			})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/products/"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "prod_http_live", "object": "product", "livemode": live, "active": true,
			})
		default:
			http.Error(w, `{"error":{"message":"unexpected path"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newCreditsStage(t *testing.T, mutate func(*config.Config)) *creditsStage {
	t.Helper()
	return newCreditsStageWithCatalogue(t, mutate, nil)
}

func newCreditsStageWithCatalogue(t *testing.T, mutate func(*config.Config), source ports.CatalogueSource) *creditsStage {
	t.Helper()
	cfg := firebaseConfigForTest(t)
	cfg.HTTP.PublicURL = "https://example.test"
	cfg.CallPacks = config.CallPacks{Mode: "test", StripeCreditsWebhookSecret: "whsec_test_pack"}
	cfg.Payments.Stripe.SecretKey = "sk_test_http"
	if mutate != nil {
		mutate(&cfg)
	}
	a, provider, _, store := firebaseAppForTest(t, cfg)
	cat := source
	if cat == nil {
		var err error
		switch cfg.Catalogue.Mode {
		case "payment_test":
			cat, err = paymenttest.New()
		case "shipping":
			cat, err = catalogueembedded.New()
		default:
			cat, err = cataloguefixture.New()
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	a.Catalogue = cat
	packServer := newFakePackStripeForHTTPMode(t, cfg.CallPacks.Mode == "live", cfg.CallPacks.TaxTreatment)
	adapterMode := domain.PaymentMode(cfg.CallPacks.Mode)
	if !adapterMode.CheckoutEnabled() {
		adapterMode = domain.PaymentModeTest
	}
	webhookSecret := cfg.CallPacks.StripeCreditsWebhookSecret
	if adapterMode == domain.PaymentModeLive {
		webhookSecret = cfg.CallPacks.StripeCreditsLiveWebhookSecret
	}
	adapter, err := paymentsstripe.NewPackAdapter(paymentsstripe.PackConfig{
		Mode:      adapterMode,
		SecretKey: cfg.Payments.Stripe.SecretKey, WebhookSecret: webhookSecret,
		PublicURL: "https://example.test", BaseURL: packServer.URL,
		AutomaticTax:    cfg.CallPacks.StripeTax == "enabled",
		InvoiceCreation: cfg.CallPacks.InvoiceCreation == "enabled",
		ProductTaxCode:  cfg.CallPacks.ProductTaxCode,
		TaxTreatment:    domain.TaxTreatment(cfg.CallPacks.TaxTreatment),
	})
	if err != nil {
		t.Fatal(err)
	}
	svc := &corecredits.Service{
		Store: store, Catalogue: cat, Payments: adapter, Reconciler: adapter,
		Requests: store, Mode: domain.PaymentMode(cfg.CallPacks.Mode), TaxDisplay: cfg.CallPacks.TaxDisplay,
	}
	if cfg.Withdrawals.Enabled {
		svc.Withdrawals = &corecredits.WithdrawalGate{
			PolicyVersion: "policy-test", TermsVersion: "terms-test", WindowDays: 14,
			CalculationVersion: corecredits.WithdrawalCalculationVersion,
		}
	}
	a.Credits = svc
	if cfg.CallPacks.Mode == "test" || cfg.CallPacks.Mode == "live" {
		a.PackPayments = adapter
	}
	a.Log = slog.New(slog.NewTextHandler(io.Discard, nil))
	ts := httptest.NewServer(New(cfg, a, "test-version").Handler)
	t.Cleanup(ts.Close)
	return &creditsStage{ts: ts, app: a, provider: provider, cfg: cfg, store: store, credits: svc, packServer: packServer}
}

func signInCredits(t *testing.T, h *creditsStage, uid, email, phone string) *http.Cookie {
	t.Helper()
	token := "fake-id-token-" + uid
	identity := testIdentity(uid, email, time.Now())
	identity.PhoneNumber = phone
	h.provider.AddToken(token, identity)
	resp := exchange(t, h.ts, token, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("exchange status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	cookie := findCookie(t, resp, "insteadly_session")
	if cookie == nil {
		t.Fatal("exchange did not set session cookie")
	}
	return cookie
}

func creditsRequest(t *testing.T, h *creditsStage, method, path, body string, cookie *http.Cookie) *http.Response {
	t.Helper()
	return doWithCookie(t, h.ts, method, path, body, cookie)
}

func decodeCreditsBody(t *testing.T, resp *http.Response, dst any) {
	t.Helper()
	data := readBody(t, resp)
	if err := json.Unmarshal([]byte(data), dst); err != nil {
		t.Fatalf("decode %s: %v", data, err)
	}
}

func packEventPayload(eventID, eventType string, purchase domain.Purchase, sessionID string, refunded int64) string {
	pi := "pi_test_" + string(purchase.ID)
	return fmt.Sprintf(`{
		"id": %q, "object": "event", "api_version": "2020-01-01.basil",
		"type": %q, "created": %d,
		"data": {"object": {
			"id": %q, "object": "checkout.session", "payment_status": "paid",
			"amount_subtotal": %d, "amount_total": %d,
			"total_details": {"amount_tax": 0}, "currency": "eur",
			"metadata": {"purchase_id": %q},
			"payment_intent": {"id": %q, "latest_charge": {"receipt_url": "https://receipt.stripe.test/%s"}},
			"invoice": {"id": "in_test_1"}
		}}
	}`, eventID, eventType, purchase.CreatedAt.Unix(), sessionID, purchase.PriceMinor, purchase.PriceMinor,
		string(purchase.ID), pi, string(purchase.ID))
}

func postSignedPackEvent(t *testing.T, h *creditsStage, payload, secret string) *http.Response {
	t.Helper()
	signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: []byte(payload), Secret: secret})
	req, err := http.NewRequest(http.MethodPost, h.ts.URL+"/webhooks/payments/stripe/credits", strings.NewReader(string(signed.Payload)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Stripe-Signature", signed.Header)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestCreditsRoutesAuthMatrix(t *testing.T) {
	// Firebase mode: routes exist and a missing session is 401.
	h := newCreditsStage(t, nil)
	for _, path := range []string{"/api/v1/credits/packs", "/api/v1/credits/balance", "/api/v1/credits/ledger", "/api/v1/credits/purchases"} {
		resp := creditsRequest(t, h, http.MethodGet, path, "", nil)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("GET %s status = %d, want 401", path, resp.StatusCode)
		}
		_ = resp.Body.Close()
	}
	// Cookie and off modes fail closed: 404 and 501, never the legacy order passthrough.
	for _, tc := range []struct {
		mode string
		want int
	}{{"cookie", http.StatusNotFound}, {"off", http.StatusNotImplemented}} {
		h2 := newCreditsStage(t, func(cfg *config.Config) { cfg.Auth.Mode = tc.mode })
		resp := creditsRequest(t, h2, http.MethodGet, "/api/v1/credits/balance", "", nil)
		if resp.StatusCode != tc.want {
			t.Errorf("mode %s status = %d, want %d", tc.mode, resp.StatusCode, tc.want)
		}
		_ = resp.Body.Close()
	}
}

func TestCreditsPacksCheckoutWebhookAndOwnerViews(t *testing.T) {
	h := newCreditsStage(t, nil)
	cookie := signInCredits(t, h, "uid-credits-1", "credits1@example.test", "+43123456789")
	unverified := signInCredits(t, h, "uid-credits-2", "credits2@example.test", "")

	// Server-sourced packs, no Stripe Price ID or internal gates.
	resp := creditsRequest(t, h, http.MethodGet, "/api/v1/credits/packs?market_id=at-vienna", "", cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("packs status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	raw := readBody(t, resp)
	for _, forbidden := range []string{"stripe_price_id", "price_1", "gates", "tax_treatment\":\"pending_review"} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("packs leaks %q: %s", forbidden, raw)
		}
	}
	var packs corecredits.PacksResult
	if err := json.Unmarshal([]byte(raw), &packs); err != nil {
		t.Fatal(err)
	}
	if !packs.TestMode || !packs.CheckoutAvailable || len(packs.Packs) != 3 {
		t.Fatalf("packs = %+v", packs)
	}

	// Strict body: unknown fields and wrong content type are rejected.
	bad := `{"offer_id":"calls-5","market_id":"at-vienna","idempotency_key":"k","amount":1}`
	resp = creditsRequest(t, h, http.MethodPost, "/api/v1/credits/checkout", bad, cookie)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unknown field status = %d", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Checkout requires a verified phone.
	body := `{"offer_id":"calls-5","market_id":"at-vienna","idempotency_key":"checkout-key-1"}`
	resp = creditsRequest(t, h, http.MethodPost, "/api/v1/credits/checkout", body, unverified)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("unverified checkout status = %d, want 403", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Verified checkout is idempotent and returns the server-derived redirect.
	resp = creditsRequest(t, h, http.MethodPost, "/api/v1/credits/checkout", body, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("checkout status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var checkout creditsCheckoutResponse
	decodeCreditsBody(t, resp, &checkout)
	if checkout.PurchaseID == "" || !strings.Contains(checkout.RedirectURL, "checkout.stripe.test") {
		t.Fatalf("checkout = %+v", checkout)
	}
	resp = creditsRequest(t, h, http.MethodPost, "/api/v1/credits/checkout", body, cookie)
	var again creditsCheckoutResponse
	decodeCreditsBody(t, resp, &again)
	if again.PurchaseID != checkout.PurchaseID {
		t.Errorf("idempotent checkout changed purchase: %q vs %q", again.PurchaseID, checkout.PurchaseID)
	}
	conflict := `{"offer_id":"calls-10","market_id":"at-vienna","idempotency_key":"checkout-key-1"}`
	resp = creditsRequest(t, h, http.MethodPost, "/api/v1/credits/checkout", conflict, cookie)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("idempotency conflict status = %d", resp.StatusCode)
	}
	var conflictBody struct {
		Error struct{ Code string } `json:"error"`
	}
	decodeCreditsBody(t, resp, &conflictBody)
	if conflictBody.Error.Code != "idempotency_conflict" {
		t.Errorf("conflict code = %q", conflictBody.Error.Code)
	}

	user, err := h.store.GetUserByEmail(context.Background(), "credits1@example.test")
	if err != nil {
		t.Fatal(err)
	}
	purchase, err := h.credits.Purchase(context.Background(), user.ID, domain.PurchaseID(checkout.PurchaseID))
	if err != nil {
		t.Fatal(err)
	}
	if purchase.StripeCheckoutSessionID == "" || purchase.Status != domain.PurchaseCheckoutPending {
		t.Fatalf("purchase = %+v", purchase)
	}

	// Bad signature is rejected and never grants.
	payload := packEventPayload("evt_paid_1", "checkout.session.completed", purchase, purchase.StripeCheckoutSessionID, 0)
	if resp := postSignedPackEvent(t, h, payload, "whsec_wrong"); resp.StatusCode != http.StatusBadRequest {
		t.Errorf("bad signature status = %d, want 400", resp.StatusCode)
	}
	_ = resp.Body.Close()
	if balance, _ := h.credits.Balance(context.Background(), user.ID); balance.Available != 0 {
		t.Fatalf("bad signature granted: %+v", balance)
	}

	// Valid signed paid event grants exactly one lot; replay and a second paid event are safe.
	for _, payload := range []string{payload, payload, strings.Replace(payload, "evt_paid_1", "evt_paid_2", 1)} {
		resp = postSignedPackEvent(t, h, payload, "whsec_test_pack")
		if resp.StatusCode != http.StatusOK {
			t.Errorf("webhook status = %d: %s", resp.StatusCode, readBody(t, resp))
		}
		_ = resp.Body.Close()
	}
	balance, err := h.credits.Balance(context.Background(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if balance.Available != purchase.Credits || len(balance.Lots) != 1 || balance.Reserved != 0 {
		t.Fatalf("balance after webhook = %+v", balance)
	}
	paidPurchase, err := h.credits.Purchase(context.Background(), user.ID, purchase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if paidPurchase.StripePaymentIntentID == "" || paidPurchase.StripeReceiptURL == "" {
		t.Fatalf("paid purchase missing provider references: %+v", paidPurchase)
	}
	purchase = paidPurchase

	// Owner views: no internal audit/Stripe fields; cross-user is 404.
	resp = creditsRequest(t, h, http.MethodGet, "/api/v1/credits/balance", "", cookie)
	raw = readBody(t, resp)
	for _, forbidden := range []string{"granted_by", "grant_reason", "stripe_price_id", "stripe_checkout_session_id", "stripe_payment_intent_id", "idempotency_key"} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("balance leaks %q: %s", forbidden, raw)
		}
	}
	var balanceResp creditsBalanceResponse
	if err := json.Unmarshal([]byte(raw), &balanceResp); err != nil {
		t.Fatal(err)
	}
	if balanceResp.Available != purchase.Credits || len(balanceResp.Lots) != 1 || balanceResp.Lots[0].State != "active" {
		t.Errorf("balance response = %+v", balanceResp)
	}
	resp = creditsRequest(t, h, http.MethodGet, "/api/v1/credits/ledger", "", cookie)
	raw = readBody(t, resp)
	for _, forbidden := range []string{`"actor"`, `"reason"`, "idempotency_key", "stripe_"} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("ledger leaks %q: %s", forbidden, raw)
		}
	}
	var ledgerResp creditsLedgerResponse
	if err := json.Unmarshal([]byte(raw), &ledgerResp); err != nil {
		t.Fatal(err)
	}
	if len(ledgerResp.Entries) == 0 || ledgerResp.Entries[0].Kind != "grant" {
		t.Errorf("ledger response = %+v", ledgerResp)
	}
	resp = creditsRequest(t, h, http.MethodGet, "/api/v1/credits/purchases", "", cookie)
	raw = readBody(t, resp)
	for _, forbidden := range []string{"stripe_price_id", "stripe_checkout_session_id", "stripe_payment_intent_id", "idempotency_key"} {
		if strings.Contains(raw, forbidden) {
			t.Errorf("purchases leak %q: %s", forbidden, raw)
		}
	}
	var purchases []creditPurchaseView
	if err := json.Unmarshal([]byte(raw), &purchases); err != nil {
		t.Fatal(err)
	}
	if len(purchases) != 1 || purchases[0].Status != "paid" || purchases[0].ReceiptURL == "" {
		t.Errorf("purchases = %+v", purchases)
	}
	resp = creditsRequest(t, h, http.MethodGet, "/api/v1/credits/purchases/"+checkout.PurchaseID, "", cookie)
	if resp.StatusCode != http.StatusOK {
		t.Errorf("owner purchase status = %d", resp.StatusCode)
	}
	_ = resp.Body.Close()
	otherCookie := signInCredits(t, h, "uid-credits-3", "credits3@example.test", "+43999999999")
	resp = creditsRequest(t, h, http.MethodGet, "/api/v1/credits/purchases/"+checkout.PurchaseID, "", otherCookie)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("cross-user purchase status = %d, want 404", resp.StatusCode)
	}
	_ = resp.Body.Close()

	// Full refund webhook revokes available credits and records the status.
	refund := fmt.Sprintf(`{
		"id": "evt_refund_1", "object": "event", "type": "charge.refunded", "created": %d,
		"data": {"object": {
			"id": "ch_test_1", "object": "charge", "amount": %d, "amount_refunded": %d,
			"paid": true, "currency": "eur", "receipt_url": "https://receipt.stripe.test/%s",
			"payment_intent": {"id": %q}
		}}
	}`, purchase.CreatedAt.Unix(), purchase.PriceMinor, purchase.PriceMinor, string(purchase.ID), purchase.StripePaymentIntentID)
	resp = postSignedPackEvent(t, h, refund, "whsec_test_pack")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("refund webhook status = %d", resp.StatusCode)
	}
	_ = resp.Body.Close()
	refunded, err := h.credits.Purchase(context.Background(), user.ID, purchase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if refunded.Status != domain.PurchaseRefunded || refunded.RefundedAmountMinor != purchase.PriceMinor {
		t.Errorf("refunded purchase = %+v", refunded)
	}
	if balance, _ := h.credits.Balance(context.Background(), user.ID); balance.Available != 0 || balance.Lots[0].State != "refunded" {
		t.Errorf("refunded balance = %+v", balance)
	}

	// Credits never touch the legacy Order payment path.
	orders, err := h.store.Orders().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(orders) != 0 {
		t.Errorf("credit flow created %d orders", len(orders))
	}
}

func TestCreditsPaymentTestCatalogueAndShippingRefusalRoutes(t *testing.T) {
	h := newCreditsStage(t, func(cfg *config.Config) { cfg.Catalogue.Mode = "payment_test" })
	cookie := signInCredits(t, h, "uid-credits-payment-test", "credits-payment-test@example.test", "+43123450001")
	resp := creditsRequest(t, h, http.MethodGet, "/api/v1/credits/packs?market_id=at-vienna", "", cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("packs status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var packs corecredits.PacksResult
	decodeCreditsBody(t, resp, &packs)
	if !packs.TestMode || !packs.CheckoutAvailable || len(packs.Packs) != 3 {
		t.Fatalf("payment-test packs = %+v", packs)
	}
	for _, pack := range packs.Packs {
		if pack.TaxTreatment != string(domain.TaxTreatmentInclusive) {
			t.Errorf("payment-test offer %s tax treatment = %q", pack.OfferID, pack.TaxTreatment)
		}
	}
	body := `{"offer_id":"calls-5","market_id":"at-vienna","idempotency_key":"payment-test-route-1"}`
	resp = creditsRequest(t, h, http.MethodPost, "/api/v1/credits/checkout", body, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("checkout status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var checkout creditsCheckoutResponse
	decodeCreditsBody(t, resp, &checkout)
	user, err := h.store.GetUserByEmail(context.Background(), "credits-payment-test@example.test")
	if err != nil {
		t.Fatal(err)
	}
	purchase, err := h.credits.Purchase(context.Background(), user.ID, domain.PurchaseID(checkout.PurchaseID))
	if err != nil {
		t.Fatal(err)
	}
	paidPayload := packEventPayload("evt_payment_test_paid", "checkout.session.completed", purchase, purchase.StripeCheckoutSessionID, 0)
	resp = postSignedPackEvent(t, h, paidPayload, "whsec_test_pack")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("paid webhook status = %d", resp.StatusCode)
	}
	_ = resp.Body.Close()
	paid, err := h.credits.Purchase(context.Background(), user.ID, purchase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if paid.Status != domain.PurchasePaid || paid.StripeReceiptURL == "" {
		t.Fatalf("paid purchase = %+v", paid)
	}
	chargePayload := fmt.Sprintf(`{
		"id": "evt_payment_test_charge", "object": "event", "type": "charge.succeeded",
		"created": %d,
		"data": {"object": {
			"id": "ch_payment_test", "object": "charge", "amount": %d, "amount_refunded": 0,
			"paid": true, "currency": "eur", "receipt_url": "https://receipt.charge.test/%s",
			"metadata": {"purchase_id": %q},
			"payment_intent": {"id": %q}
		}}
	}`, purchase.CreatedAt.Unix(), purchase.PriceMinor, purchase.ID, purchase.ID, paid.StripePaymentIntentID)
	resp = postSignedPackEvent(t, h, chargePayload, "whsec_test_pack")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("charge webhook status = %d", resp.StatusCode)
	}
	_ = resp.Body.Close()
	withReceipt, err := h.credits.Purchase(context.Background(), user.ID, purchase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if withReceipt.StripeReceiptURL != "https://receipt.charge.test/"+string(purchase.ID) {
		t.Errorf("receipt after charge event = %q", withReceipt.StripeReceiptURL)
	}
	balance, err := h.credits.Balance(context.Background(), user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if balance.Available != purchase.Credits || len(balance.Lots) != 1 {
		t.Fatalf("charge event granted again: %+v", balance)
	}
	resp = creditsRequest(t, h, http.MethodGet, "/api/v1/credits/purchases", "", cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("purchases status = %d", resp.StatusCode)
	}
	var purchases []creditPurchaseView
	decodeCreditsBody(t, resp, &purchases)
	if len(purchases) != 1 || purchases[0].Status != "paid" || purchases[0].ReceiptURL == "" ||
		purchases[0].Credits != 5 || purchases[0].ValidityMonths != 1 {
		t.Fatalf("owner purchase history = %+v", purchases)
	}

	shipping := newCreditsStage(t, func(cfg *config.Config) { cfg.Catalogue.Mode = "shipping" })
	shippingCookie := signInCredits(t, shipping, "uid-credits-shipping", "credits-shipping@example.test", "+43123450002")
	resp = creditsRequest(t, shipping, http.MethodGet, "/api/v1/credits/packs?market_id=at-vienna", "", shippingCookie)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("shipping packs status = %d, want 404", resp.StatusCode)
	}
	_ = resp.Body.Close()
	resp = creditsRequest(t, shipping, http.MethodPost, "/api/v1/credits/checkout",
		`{"offer_id":"calls-5","market_id":"at-vienna","idempotency_key":"shipping-refused"}`, shippingCookie)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("shipping checkout status = %d, want 409", resp.StatusCode)
	}
	_ = resp.Body.Close()
}

func TestCreditsWebhookRouteOnlyInTestMode(t *testing.T) {
	h := newCreditsStage(t, func(cfg *config.Config) { cfg.CallPacks.Mode = "disabled" })
	resp := postSignedPackEvent(t, h, `{"id":"evt","type":"checkout.session.completed","data":{"object":{}}}`, "whsec_test_pack")
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("disabled-mode webhook status = %d, want 404", resp.StatusCode)
	}
	_ = resp.Body.Close()
	cookie := signInCredits(t, h, "uid-credits-disabled", "disabled@example.test", "+43123456789")
	resp = creditsRequest(t, h, http.MethodGet, "/api/v1/credits/packs?market_id=at-vienna", "", cookie)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("disabled-mode packs status = %d, want 503", resp.StatusCode)
	}
	_ = resp.Body.Close()
}

func TestCreditsLiveModeUsesLiveProjectionAndSignedLiveWebhook(t *testing.T) {
	h := newCreditsStage(t, func(cfg *config.Config) {
		cfg.CallPacks.Mode = "live"
		cfg.CallPacks.StripeCreditsLiveWebhookSecret = "whsec_live_http"
		cfg.CallPacks.TaxTreatment = "inclusive"
		cfg.CallPacks.StripeTax = "disabled"
		cfg.CallPacks.InvoiceCreation = "disabled"
		cfg.CallPacks.TaxDisplay = "Approved synthetic live tax display"
		cfg.Catalogue.Mode = "live"
		cfg.Payments.Stripe.SecretKey = "sk_live_http"
	})
	cookie := signInCredits(t, h, "uid-credits-live", "credits-live@example.test", "+43123450009")
	resp := creditsRequest(t, h, http.MethodGet, "/api/v1/credits/packs?market_id=at-vienna", "", cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("live packs status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var packs corecredits.PacksResult
	decodeCreditsBody(t, resp, &packs)
	if packs.TestMode || packs.TaxDisplay != "Approved synthetic live tax display" || !packs.CheckoutAvailable || len(packs.Packs) != 3 {
		t.Fatalf("live packs = %+v", packs)
	}
	body := `{"offer_id":"calls-5","market_id":"at-vienna","idempotency_key":"live-route-1"}`
	resp = creditsRequest(t, h, http.MethodPost, "/api/v1/credits/checkout", body, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("live checkout status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var checkout creditsCheckoutResponse
	decodeCreditsBody(t, resp, &checkout)
	user, err := h.store.GetUserByEmail(context.Background(), "credits-live@example.test")
	if err != nil {
		t.Fatal(err)
	}
	purchase, err := h.credits.Purchase(context.Background(), user.ID, domain.PurchaseID(checkout.PurchaseID))
	if err != nil {
		t.Fatal(err)
	}
	if purchase.Mode != domain.PaymentModeLive {
		t.Fatalf("live purchase mode = %q", purchase.Mode)
	}
	payload := packEventPayload("evt_live_http_paid", "checkout.session.completed", purchase, purchase.StripeCheckoutSessionID, 0)
	payload = strings.Replace(payload, `"object": "event",`, `"object": "event", "livemode": true,`, 1)
	payload = strings.Replace(payload, `"object": "checkout.session",`, `"object": "checkout.session", "livemode": true,`, 1)
	resp = postSignedPackEvent(t, h, payload, "whsec_live_http")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("live webhook status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	_ = resp.Body.Close()
	paid, err := h.credits.Purchase(context.Background(), user.ID, purchase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if paid.Status != domain.PurchasePaid {
		t.Fatalf("live purchase not paid: %+v", paid)
	}
	// The live route is mounted with the live secret; a test-signed event is rejected.
	resp = postSignedPackEvent(t, h, payload, "whsec_test_pack")
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("test-signed event on live endpoint status = %d, want 400", resp.StatusCode)
	}
	_ = resp.Body.Close()
}
