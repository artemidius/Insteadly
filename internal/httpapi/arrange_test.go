package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/artemidius/insteadly/internal/core/calls"
	"github.com/artemidius/insteadly/internal/core/domain"
)

// arrangeCallCredits implements only the credit calls Cancel needs for a pre-dial
// cancellation; the embedded interface covers the rest and is never invoked here.
type arrangeCallCredits struct{ calls.CreditAPI }

func (arrangeCallCredits) WithUserLock(_ context.Context, _ domain.UserID, fn func() error) error {
	return fn()
}

func (arrangeCallCredits) ReleaseOutstandingForRequest(context.Context, domain.UserID, domain.CallRequestID, string, string) error {
	return nil
}

func TestArrangeScopeServesTheArrangementFlowAndKeepsEngineRoutesOff(t *testing.T) {
	h := newStage3A(t, nil)
	h.app.CheckoutOnly = false
	h.app.ArrangeCalls = true
	h.app.Calls = &calls.Service{Store: h.store.CallStore(), Credits: arrangeCallCredits{}}
	ts := httptest.NewServer(New(h.cfg, h.app, "test").Handler)
	t.Cleanup(ts.Close)

	owner := signInStage3A(t, h, "uid-arrange", "arrange@example.test", "+99900000004")
	const practiceID = "11111111111111111111111111111111"

	if resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/directory/search", `{"market_id":"at-vienna"}`, owner); resp.StatusCode != http.StatusOK {
		t.Fatalf("arrange directory search = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/directory/practices/"+practiceID, "", owner); resp.StatusCode != http.StatusOK {
		t.Fatalf("arrange practice detail = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/call-cards/requirements?locale=en", "", owner); resp.StatusCode != http.StatusOK {
		t.Fatalf("arrange call-card requirements = %d: %s", resp.StatusCode, readBody(t, resp))
	}

	createBody, _ := json.Marshal(stage3ACardBody("at-vienna", practiceID, "en"))
	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/call-cards", string(createBody), owner)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("arrange create card = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var card domain.CallCard
	if err := json.NewDecoder(resp.Body).Decode(&card); err != nil {
		t.Fatal(err)
	}
	if card.Status != domain.CallCardDraft {
		t.Fatalf("arrange created card = %+v", card)
	}
	if resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/call-cards", "", owner); resp.StatusCode != http.StatusOK {
		t.Fatalf("arrange list cards = %d", resp.StatusCode)
	}
	if resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/call-cards/"+string(card.ID), "", owner); resp.StatusCode != http.StatusOK {
		t.Fatalf("arrange get card = %d", resp.StatusCode)
	}
	updateBody, _ := json.Marshal(func() map[string]any {
		body := stage3ACardBody("at-vienna", practiceID, "en")
		body["expected_revision"] = card.Revision
		return body
	}())
	if resp := doWithCookie(t, ts, http.MethodPut, "/api/v1/call-cards/"+string(card.ID), string(updateBody), owner); resp.StatusCode != http.StatusOK {
		t.Fatalf("arrange update card = %d: %s", resp.StatusCode, readBody(t, resp))
	}

	docs, err := h.legal.RequiredCallConsentDocuments(context.Background(), "en")
	if err != nil {
		t.Fatal(err)
	}
	confirmBody, _ := json.Marshal(stage3AConfirmBody(card.Revision+1, docs))
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/call-cards/"+string(card.ID)+"/confirm", string(confirmBody), owner)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("arrange confirm = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var confirmed struct {
		CallRequest domain.CallRequest `json:"call_request"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&confirmed); err != nil {
		t.Fatal(err)
	}
	if confirmed.CallRequest.Status != "confirmed" {
		t.Fatalf("arrange confirm request status = %q", confirmed.CallRequest.Status)
	}
	requestID := string(confirmed.CallRequest.ID)

	if resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/call-requests", "", owner); resp.StatusCode != http.StatusOK {
		t.Fatalf("arrange list requests = %d", resp.StatusCode)
	}
	if resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/call-requests/"+requestID, "", owner); resp.StatusCode != http.StatusOK {
		t.Fatalf("arrange get request = %d", resp.StatusCode)
	}
	if resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/call-requests/"+requestID+"/cancel", `{}`, owner); resp.StatusCode != http.StatusOK {
		t.Fatalf("arrange cancel request = %d: %s", resp.StatusCode, readBody(t, resp))
	}

	for _, route := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/intake/assistant/drafts", `{"market_id":"at-vienna","locale":"en","message":"Haut Termin"}`},
		{http.MethodGet, "/api/v1/call-requests/" + requestID + "/events", ""},
		{http.MethodGet, "/api/v1/call-requests/" + requestID + "/transcript", ""},
		{http.MethodGet, "/api/v1/call-requests/" + requestID + "/transcript/stream", ""},
		{http.MethodGet, "/api/v1/appointments", ""},
		{http.MethodGet, "/api/v1/appointments/" + practiceID, ""},
		{http.MethodGet, "/api/v1/support/call-requests/" + requestID, ""},
		{http.MethodGet, "/api/v1/support/call-requests/" + requestID + "/transcript", ""},
		{http.MethodPost, "/api/v1/orders/" + requestID + "/call", `{}`},
	} {
		if resp := doWithCookie(t, ts, route.method, route.path, route.body, owner); resp.StatusCode != http.StatusNotFound {
			t.Errorf("arrange %s %s = %d, want 404", route.method, route.path, resp.StatusCode)
		}
	}

	configResp := doWithCookie(t, ts, http.MethodGet, "/api/v1/public/client-config", "", nil)
	if configResp.StatusCode != http.StatusOK {
		t.Fatalf("arrange client config = %d", configResp.StatusCode)
	}
	var config struct {
		Operations struct {
			CallsAvailable        bool `json:"calls_available"`
			TemporaryCheckoutOnly bool `json:"temporary_checkout_only"`
		} `json:"operations"`
	}
	if err := json.NewDecoder(configResp.Body).Decode(&config); err != nil {
		t.Fatal(err)
	}
	if !config.Operations.CallsAvailable || config.Operations.TemporaryCheckoutOnly {
		t.Fatalf("arrange client operations = %+v", config.Operations)
	}
}
