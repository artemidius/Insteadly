package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	cataloguelive "github.com/artemidius/insteadly/internal/adapters/catalogue/live"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/domain"
)

func TestStage7FTemporaryScopeShutsDownCallAndDirectorySurfaces(t *testing.T) {
	h := newStage3A(t, nil)
	const uid = "uid-temporary-scope"
	cookie := signInStage3A(t, h, uid, "temporary-scope@example.test", "+99900000000")
	h.app.TemporaryCheckoutOnly = true
	ts := httptest.NewServer(New(h.cfg, h.app, "test").Handler)
	t.Cleanup(ts.Close)

	const id = "11111111111111111111111111111111"
	cardBody, _ := json.Marshal(stage3ACardBody("at-vienna", id, "en"))
	confirmBody, _ := json.Marshal(stage3AConfirmBody(1, nil))
	routes := []struct {
		method, path string
		body         string
	}{
		{http.MethodGet, "/api/v1/call-cards/requirements?locale=en", ""},
		{http.MethodPost, "/api/v1/call-cards", string(cardBody)},
		{http.MethodGet, "/api/v1/call-cards", ""},
		{http.MethodGet, "/api/v1/call-cards/" + id, ""},
		{http.MethodPut, "/api/v1/call-cards/" + id, string(cardBody)},
		{http.MethodPost, "/api/v1/call-cards/" + id + "/confirm", string(confirmBody)},
		{http.MethodPost, "/api/v1/intake/assistant/drafts", `{"market_id":"at-vienna","locale":"en","message":"Haut Termin"}`},
		{http.MethodGet, "/api/v1/call-requests", ""},
		{http.MethodGet, "/api/v1/call-requests/" + id, ""},
		{http.MethodPost, "/api/v1/call-requests/" + id + "/cancel", `{"idempotency_key":"temporary-cancel"}`},
		{http.MethodGet, "/api/v1/call-requests/" + id + "/events", ""},
		{http.MethodGet, "/api/v1/call-requests/" + id + "/transcript", ""},
		{http.MethodGet, "/api/v1/call-requests/" + id + "/transcript/stream", ""},
		{http.MethodGet, "/api/v1/appointments", ""},
		{http.MethodGet, "/api/v1/appointments/" + id, ""},
		{http.MethodPost, "/api/v1/directory/search", `{"market_id":"at-vienna"}`},
		{http.MethodGet, "/api/v1/directory/practices/" + id, ""},
		{http.MethodGet, "/api/v1/support/call-requests/" + id, ""},
		{http.MethodGet, "/api/v1/support/call-requests/" + id + "/transcript", ""},
	}
	for _, route := range routes {
		resp := doWithCookie(t, ts, route.method, route.path, route.body, cookie)
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s %s = %d, want 404", route.method, route.path, resp.StatusCode)
		}
	}
	// The legacy place-call endpoint is call-surface too.
	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/orders/"+id+"/call", `{}`, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("legacy place-call = %d, want 404", resp.StatusCode)
	}

	ctx := context.Background()
	user, err := h.store.GetUserByFirebaseUID(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	cards, err := h.store.ListCallCards(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	requests, err := h.store.ListCallRequests(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	appointments, err := h.store.CallStore().ListAppointments(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	segments, err := h.store.TranscriptStore().ListTranscriptSegments(ctx, user.ID, domain.CallRequestID(id), time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 0 || len(requests) != 0 || len(appointments) != 0 || len(segments) != 0 {
		t.Fatalf("temporary shutdown still produced rows: cards=%d requests=%d appointments=%d transcripts=%d",
			len(cards), len(requests), len(appointments), len(segments))
	}
}

func TestStage7FFullModeCallAndDirectorySurfacesStillWork(t *testing.T) {
	h := newStage3A(t, nil)
	cookie := signInStage3A(t, h, "uid-full-mode", "full-mode@example.test", "+99900000000")
	if resp := doWithCookie(t, h.ts, http.MethodGet, "/api/v1/call-cards", "", cookie); resp.StatusCode != http.StatusOK {
		t.Errorf("full-mode list call cards = %d, want 200", resp.StatusCode)
	}
	if resp := doWithCookie(t, h.ts, http.MethodPost, "/api/v1/directory/search", `{"market_id":"at-vienna"}`, cookie); resp.StatusCode != http.StatusOK {
		t.Errorf("full-mode directory search = %d, want 200", resp.StatusCode)
	}
}

func TestStage7FTemporaryCheckoutWorksWithoutPhoneAndKeepsMarketUnavailable(t *testing.T) {
	source, err := cataloguelive.New(cataloguelive.Config{
		Prices: map[string]string{
			"calls-5": "price_live_5_synthetic", "calls-10": "price_live_10_synthetic",
			"calls-20": "price_live_20_synthetic",
		},
		TaxTreatment: domain.TaxTreatmentExclusive,
	})
	if err != nil {
		t.Fatal(err)
	}
	h := newCreditsStageWithCatalogue(t, func(cfg *config.Config) {
		cfg.Environment = "development"
		cfg.Payments.Stripe.SecretKey = "sk_live_synthetic"
		cfg.Catalogue.Mode = "live"
		cfg.CallPacks = config.CallPacks{
			Mode: "live", StripeCreditsLiveWebhookSecret: "whsec_live_synthetic",
			LivePriceCalls5: "price_live_5_synthetic", LivePriceCalls10: "price_live_10_synthetic",
			LivePriceCalls20: "price_live_20_synthetic", TaxTreatment: "exclusive",
			StripeTax: "disabled", InvoiceCreation: "disabled",
			TaxDisplay: "Approved synthetic tax display", PreCallNotice: "Synthetic owner-approved pre-call notice",
		}
	}, source)
	h.app.TemporaryCheckoutOnly = true
	h.credits.TemporaryCheckout = true
	h.credits.PreCallNotice = "Synthetic owner-approved pre-call notice"
	ts := httptest.NewServer(New(h.cfg, h.app, "test").Handler)
	t.Cleanup(ts.Close)

	cookie := signInCredits(t, h, "uid-temp-checkout", "temp-checkout@example.test", "")
	marketsResp := doWithCookie(t, ts, http.MethodGet, "/api/v1/public/markets", "", nil)
	if marketsResp.StatusCode != http.StatusOK {
		t.Fatalf("public markets = %d", marketsResp.StatusCode)
	}
	var markets struct {
		Markets []struct {
			ID                string `json:"id"`
			Available         bool   `json:"available"`
			CheckoutAvailable bool   `json:"checkout_available"`
		} `json:"markets"`
	}
	if err := json.NewDecoder(marketsResp.Body).Decode(&markets); err != nil {
		t.Fatal(err)
	}
	if len(markets.Markets) != 1 || markets.Markets[0].ID != "at-vienna" ||
		markets.Markets[0].Available || !markets.Markets[0].CheckoutAvailable {
		t.Fatalf("temporary public market = %+v", markets.Markets)
	}
	if resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/public/catalogue?market=at-vienna", "", nil); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("temporary public catalogue claimed call-market availability: %d", resp.StatusCode)
	}
	packsResp := doWithCookie(t, ts, http.MethodGet, "/api/v1/credits/packs?market_id=at-vienna", "", cookie)
	if packsResp.StatusCode != http.StatusOK {
		t.Fatalf("temporary packs = %d: %s", packsResp.StatusCode, readBody(t, packsResp))
	}
	var packs struct {
		Packs             []any  `json:"packs"`
		CheckoutAvailable bool   `json:"checkout_available"`
		PreCallNotice     string `json:"pre_call_notice"`
	}
	if err := json.NewDecoder(packsResp.Body).Decode(&packs); err != nil {
		t.Fatal(err)
	}
	if len(packs.Packs) != 3 || !packs.CheckoutAvailable || packs.PreCallNotice == "" {
		t.Fatalf("temporary packs = %+v", packs)
	}
	checkoutResp := doWithCookie(t, ts, http.MethodPost, "/api/v1/credits/checkout",
		`{"offer_id":"calls-5","market_id":"at-vienna","idempotency_key":"temporary-checkout-api"}`, cookie)
	if checkoutResp.StatusCode != http.StatusOK {
		t.Fatalf("temporary checkout without phone = %d: %s", checkoutResp.StatusCode, readBody(t, checkoutResp))
	}
	// Another market stays unavailable for checkout.
	otherResp := doWithCookie(t, ts, http.MethodPost, "/api/v1/credits/checkout",
		`{"offer_id":"calls-5","market_id":"de-berlin","idempotency_key":"temporary-checkout-other"}`, cookie)
	if otherResp.StatusCode == http.StatusOK {
		t.Fatal("temporary checkout accepted another market")
	}
}
