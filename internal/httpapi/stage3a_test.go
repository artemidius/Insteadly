package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	directoryfixture "github.com/artemidius/insteadly/internal/adapters/directory/fixture"
	intakefake "github.com/artemidius/insteadly/internal/adapters/intake/fake"
	legalfake "github.com/artemidius/insteadly/internal/adapters/legal/fake"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/app"
	"github.com/artemidius/insteadly/internal/core/callcard"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/intake"
	"github.com/artemidius/insteadly/internal/publicsite"
)

type stage3A struct {
	ts       *httptest.Server
	app      *app.App
	provider interface {
		AddToken(token string, identity domain.VerifiedIdentity)
	}
	legal *legalfake.Source
	cfg   config.Config
	store *local.Store
}

func newStage3A(t *testing.T, logWriter io.Writer) *stage3A {
	t.Helper()
	cfg := firebaseConfigForTest(t)
	a, provider, legal, store := firebaseAppForTest(t, cfg)
	testCatalogue, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	site, err := publicsite.New(cfg.PublicSite, testCatalogue)
	if err != nil {
		t.Fatal(err)
	}
	dirStore, err := directoryfixture.New()
	if err != nil {
		t.Fatal(err)
	}
	dirSvc := &directory.Service{Reader: dirStore, Catalogue: testCatalogue, AllowSynthetic: true}
	cardSvc := &callcard.Service{
		Store: store, Directory: dirSvc, Catalogue: testCatalogue, Legal: legal,
		MaxCreditSpend: 1, ReviewedLocales: []string{"en"},
	}
	assistant := &intake.Service{
		Assistant: intakefake.New(), Validator: cardSvc, RateLimitPerHour: 100, Timeout: time.Second,
	}
	a.PublicSite = site
	a.Catalogue = testCatalogue
	a.Directory = dirSvc
	a.CallCards = cardSvc
	a.Assistant = assistant
	a.CallConsent = legal
	if logWriter != nil {
		a.Log = slog.New(slog.NewTextHandler(logWriter, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	ts := httptest.NewServer(New(cfg, a, "test-version").Handler)
	t.Cleanup(ts.Close)
	return &stage3A{ts: ts, app: a, provider: provider, legal: legal, cfg: cfg, store: store}
}

func signInStage3A(t *testing.T, h *stage3A, uid, email, phone string) *http.Cookie {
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

func stage3ACardBody(market, practiceID, language string) map[string]any {
	return map[string]any{
		"market_id": market,
		"locale":    "en",
		"target": map[string]any{
			"mode": "specific_practice", "practice_id": practiceID, "max_credit_spend": 1,
		},
		"requester": map[string]any{"full_name": "Synthetic Requester", "relationship": "self"},
		"patient":   map[string]any{"full_name": "Synthetic Patient"},
		"reason":    "Synthetic reason",
		"preferences": map[string]any{
			"call_language": language,
		},
	}
}

func stage3AConfirmBody(revision int, legalDocs []domain.LegalDocumentVersion) map[string]any {
	accepted := make([]map[string]string, 0, len(legalDocs))
	for _, doc := range legalDocs {
		accepted = append(accepted, map[string]string{"document_id": doc.ID, "version": doc.Version})
	}
	return map[string]any{
		"expected_revision": revision, "reviewed": true, "authorized_to_book": true,
		"accepted_consent": accepted,
	}
}

func postJSON(t *testing.T, ts *httptest.Server, method, path string, body any, cookie *http.Cookie) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, ts.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestStage3AAuthModeMatrix(t *testing.T) {
	// off mode: new routes fail closed with 501.
	off := newTestServer(t)
	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/directory/search", `{"market_id":"at-vienna"}`},
		{http.MethodGet, "/api/v1/call-cards", ""},
		{http.MethodPost, "/api/v1/intake/assistant/drafts", `{}`},
		{http.MethodGet, "/api/v1/call-requests", ""},
	} {
		resp := doWithCookie(t, off, tc.method, tc.path, tc.body, nil)
		if resp.StatusCode != http.StatusNotImplemented {
			t.Errorf("off %s %s = %d, want 501", tc.method, tc.path, resp.StatusCode)
		}
	}
	// cookie mode: new routes are 404, never the legacy order passthrough.
	cookieTS, _ := newCookieServer(t)
	for _, path := range []string{"/api/v1/call-cards", "/api/v1/call-requests", "/api/v1/directory/practices/nope"} {
		resp := doWithCookie(t, cookieTS, http.MethodGet, path, "", nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Errorf("cookie GET %s = %d, want 404", path, resp.StatusCode)
		}
	}
	// firebase without a session: 401.
	h := newStage3A(t, nil)
	resp := postJSON(t, h.ts, http.MethodPost, "/api/v1/directory/search", map[string]string{"market_id": "at-vienna"}, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("firebase no session = %d, want 401", resp.StatusCode)
	}
	// firebase mode with no identity service: 501.
	a, _, _, _ := firebaseAppForTest(t, firebaseConfigForTest(t))
	a.Identity = nil
	ts := httptest.NewServer(New(a.Config, a, "test").Handler)
	t.Cleanup(ts.Close)
	resp = postJSON(t, ts, http.MethodPost, "/api/v1/directory/search", map[string]string{"market_id": "at-vienna"}, nil)
	if resp.StatusCode != http.StatusNotImplemented {
		t.Errorf("missing identity service = %d, want 501", resp.StatusCode)
	}
}

func TestStage3ADirectorySearchAndPhoneGate(t *testing.T) {
	h := newStage3A(t, nil)
	unverified := signInStage3A(t, h, "uid-unverified", "unverified@example.test", "")
	resp := postJSON(t, h.ts, http.MethodPost, "/api/v1/directory/search", map[string]any{"market_id": "at-vienna"}, unverified)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("unverified phone search = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("search Cache-Control = %q", resp.Header.Get("Cache-Control"))
	}
	var page struct {
		MarketID    string             `json:"market_id"`
		Practices   []domain.Practice  `json:"practices"`
		Specialties []domain.Specialty `json:"specialties"`
	}
	if err := json.Unmarshal([]byte(readBody(t, resp)), &page); err != nil {
		t.Fatal(err)
	}
	if page.MarketID != "at-vienna" || len(page.Practices) != 2 || len(page.Specialties) != 3 {
		t.Errorf("search page = %+v", page)
	}
	if page.Practices[0].VerificationStatus != domain.VerificationSyntheticFixture || !page.Practices[0].IsSynthetic {
		t.Errorf("synthetic record not labelled: %+v", page.Practices[0])
	}

	// The call-card surface requires the server-verified phone.
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/call-cards"},
		{http.MethodGet, "/api/v1/call-cards/requirements?locale=en"},
		{http.MethodGet, "/api/v1/call-requests"},
	} {
		resp := postJSON(t, h.ts, tc.method, tc.path, nil, unverified)
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("unverified %s = %d, want 403", tc.path, resp.StatusCode)
		}
	}
	resp = postJSON(t, h.ts, http.MethodPost, "/api/v1/call-cards", stage3ACardBody("at-vienna", "11111111111111111111111111111111", "en"), unverified)
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("unverified create = %d, want 403", resp.StatusCode)
	}

	// Strict JSON, application/json and body limit.
	verified := signInStage3A(t, h, "uid-strict", "strict@example.test", "+99900000000")
	resp = postJSON(t, h.ts, http.MethodPost, "/api/v1/directory/search", map[string]any{"market_id": "at-vienna", "unknown": true}, verified)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("unknown field = %d, want 400", resp.StatusCode)
	}
	big := map[string]string{"market_id": "at-vienna", "query": strings.Repeat("x", maxDirectorySearchBytes+100)}
	resp = postJSON(t, h.ts, http.MethodPost, "/api/v1/directory/search", big, verified)
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("oversized search = %d, want 413", resp.StatusCode)
	}
	req, _ := http.NewRequest(http.MethodPost, h.ts.URL+"/api/v1/directory/search", strings.NewReader(`{"market_id":"at-vienna"}`))
	req.AddCookie(verified)
	plain, err := h.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Body.Close()
	if plain.StatusCode != http.StatusBadRequest {
		t.Errorf("missing content type = %d, want 400", plain.StatusCode)
	}
}

func TestStage3ACallCardJourneyOwnerIsolationAndNoContentLogs(t *testing.T) {
	var logs bytes.Buffer
	h := newStage3A(t, &logs)
	owner := signInStage3A(t, h, "uid-owner", "owner@example.test", "+99900000001")
	other := signInStage3A(t, h, "uid-other", "other@example.test", "+99900000002")

	resp := postJSON(t, h.ts, http.MethodPost, "/api/v1/call-cards", stage3ACardBody("at-vienna", "11111111111111111111111111111111", "en"), owner)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create card = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var card domain.CallCard
	if err := json.Unmarshal([]byte(readBody(t, resp)), &card); err != nil {
		t.Fatal(err)
	}
	if card.Status != domain.CallCardDraft || card.Revision != 1 || card.ID == "" {
		t.Fatalf("created card = %+v", card)
	}
	// Server-owned input fields are unknown and rejected.
	withStatus := stage3ACardBody("at-vienna", "11111111111111111111111111111111", "en")
	withStatus["status"] = "confirmed"
	resp = postJSON(t, h.ts, http.MethodPost, "/api/v1/call-cards", withStatus, owner)
	if resp.StatusCode != http.StatusBadRequest {
		t.Errorf("client status field = %d, want 400", resp.StatusCode)
	}

	update := stage3ACardBody("at-vienna", "11111111111111111111111111111111", "en")
	update["reason"] = "SENSITIVE_REASON_MARKER"
	update["expected_revision"] = 1
	resp = postJSON(t, h.ts, http.MethodPut, "/api/v1/call-cards/"+string(card.ID), update, owner)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update card = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var updated domain.CallCard
	if err := json.Unmarshal([]byte(readBody(t, resp)), &updated); err != nil {
		t.Fatal(err)
	}
	if updated.Revision != 2 {
		t.Fatalf("updated revision = %d", updated.Revision)
	}
	// Cross-user reads are 404 and lists are owner-scoped.
	if resp = postJSON(t, h.ts, http.MethodGet, "/api/v1/call-cards/"+string(card.ID), nil, other); resp.StatusCode != http.StatusNotFound {
		t.Errorf("cross-user card = %d, want 404", resp.StatusCode)
	}
	if resp = postJSON(t, h.ts, http.MethodGet, "/api/v1/call-cards", nil, other); resp.StatusCode != http.StatusOK {
		t.Errorf("other list = %d", resp.StatusCode)
	} else if body := readBody(t, resp); strings.TrimSpace(body) != "[]" {
		t.Errorf("other list = %s, want []", body)
	}

	docs, err := h.legal.RequiredCallConsentDocuments(context.Background(), "en")
	if err != nil {
		t.Fatal(err)
	}
	// Cross-user/unknown confirmation is 404 before the review/authorization gate.
	falseConfirm := map[string]any{
		"expected_revision": 2, "reviewed": false, "authorized_to_book": false,
		"accepted_consent": []any{},
	}
	if resp = postJSON(t, h.ts, http.MethodPost, "/api/v1/call-cards/"+string(card.ID)+"/confirm", falseConfirm, other); resp.StatusCode != http.StatusNotFound {
		t.Errorf("cross-user false-flag confirm = %d, want 404", resp.StatusCode)
	}
	if resp = postJSON(t, h.ts, http.MethodPost, "/api/v1/call-cards/00000000000000000000000000000000/confirm", falseConfirm, owner); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown card false-flag confirm = %d, want 404", resp.StatusCode)
	}
	// Missing review/consent fails closed.
	badConfirm := stage3AConfirmBody(2, docs)
	badConfirm["reviewed"] = false
	resp = postJSON(t, h.ts, http.MethodPost, "/api/v1/call-cards/"+string(card.ID)+"/confirm", badConfirm, owner)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("unreviewed confirm = %d, want 409", resp.StatusCode)
	}
	// Stale revision fails closed.
	resp = postJSON(t, h.ts, http.MethodPost, "/api/v1/call-cards/"+string(card.ID)+"/confirm", stage3AConfirmBody(1, docs), owner)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("stale confirm = %d, want 409", resp.StatusCode)
	}
	resp = postJSON(t, h.ts, http.MethodPost, "/api/v1/call-cards/"+string(card.ID)+"/confirm", stage3AConfirmBody(2, docs), owner)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("confirm = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var confirmed struct {
		CallRequest domain.CallRequest `json:"call_request"`
		CallCard    domain.CallCard    `json:"call_card"`
	}
	if err := json.Unmarshal([]byte(readBody(t, resp)), &confirmed); err != nil {
		t.Fatal(err)
	}
	if confirmed.CallRequest.Status != "confirmed" || confirmed.CallCard.Status != domain.CallCardConfirmed {
		t.Fatalf("confirm response = %+v", confirmed)
	}
	if len(confirmed.CallRequest.Candidates) != 1 || confirmed.CallRequest.Candidates[0].PracticeSnapshot.Name != "Synthetic Practice One" {
		t.Errorf("candidate snapshot = %+v", confirmed.CallRequest.Candidates)
	}
	firstRequestID := confirmed.CallRequest.ID
	// Idempotent retry returns the same request.
	resp = postJSON(t, h.ts, http.MethodPost, "/api/v1/call-cards/"+string(card.ID)+"/confirm", stage3AConfirmBody(2, docs), owner)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("idempotent confirm = %d", resp.StatusCode)
	}
	var again struct {
		CallRequest domain.CallRequest `json:"call_request"`
	}
	if err := json.Unmarshal([]byte(readBody(t, resp)), &again); err != nil {
		t.Fatal(err)
	}
	if again.CallRequest.ID != firstRequestID {
		t.Errorf("idempotent confirm created %s, want %s", again.CallRequest.ID, firstRequestID)
	}
	// Owner reads the request; another user gets 404.
	if resp = postJSON(t, h.ts, http.MethodGet, "/api/v1/call-requests/"+string(firstRequestID), nil, owner); resp.StatusCode != http.StatusOK {
		t.Errorf("owner request = %d", resp.StatusCode)
	}
	if resp = postJSON(t, h.ts, http.MethodGet, "/api/v1/call-requests/"+string(firstRequestID), nil, other); resp.StatusCode != http.StatusNotFound {
		t.Errorf("cross-user request = %d, want 404", resp.StatusCode)
	}
	// Confirmed cards are immutable over HTTP.
	resp = postJSON(t, h.ts, http.MethodPut, "/api/v1/call-cards/"+string(card.ID), update, owner)
	if resp.StatusCode != http.StatusConflict {
		t.Errorf("update confirmed card = %d, want 409", resp.StatusCode)
	}

	if strings.Contains(logs.String(), "SENSITIVE_REASON_MARKER") {
		t.Errorf("sensitive card free text reached logs")
	}
}

func TestStage3AAssistantEndpointIsValidatedProposalOnly(t *testing.T) {
	h := newStage3A(t, nil)
	verified := signInStage3A(t, h, "uid-assistant", "assistant@example.test", "+99900000003")
	body := map[string]any{
		"locale": "en", "market_id": "at-vienna", "message": "Synthetic appointment",
		"draft": map[string]any{},
	}
	resp := postJSON(t, h.ts, http.MethodPost, "/api/v1/intake/assistant/drafts", body, verified)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("assistant = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("assistant Cache-Control = %q", resp.Header.Get("Cache-Control"))
	}
	var proposal struct {
		Draft             CallCardFields          `json:"draft"`
		FollowUpQuestions []string                `json:"follow_up_questions"`
		Safety            domain.SafetyAssessment `json:"safety"`
	}
	if err := json.Unmarshal([]byte(readBody(t, resp)), &proposal); err != nil {
		t.Fatal(err)
	}
	if proposal.Draft.Reason != "Synthetic appointment" || proposal.Draft.Target.PracticeID != nil {
		t.Errorf("proposal = %+v", proposal.Draft)
	}
	if proposal.Safety.Blocked {
		t.Errorf("safe message blocked: %+v", proposal.Safety)
	}
	// The assistant never persists a card.
	resp = postJSON(t, h.ts, http.MethodGet, "/api/v1/call-cards", nil, verified)
	if body := strings.TrimSpace(readBody(t, resp)); body != "[]" {
		t.Errorf("assistant persisted cards: %s", body)
	}
	// Emergency messages return a blocked proposal with no usable suggestions.
	body["message"] = "I have chest pain and cannot breathe"
	resp = postJSON(t, h.ts, http.MethodPost, "/api/v1/intake/assistant/drafts", body, verified)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("emergency assistant = %d", resp.StatusCode)
	}
	if err := json.Unmarshal([]byte(readBody(t, resp)), &proposal); err != nil {
		t.Fatal(err)
	}
	if !proposal.Safety.Blocked || !proposal.Safety.Emergency || proposal.Draft.Reason != "" || len(proposal.FollowUpQuestions) != 0 {
		t.Errorf("blocked proposal = %+v", proposal)
	}
	// Provider off returns a safe unavailable state.
	h.app.Assistant.Assistant = nil
	resp = postJSON(t, h.ts, http.MethodPost, "/api/v1/intake/assistant/drafts", body, verified)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("assistant off = %d, want 503", resp.StatusCode)
	}
}
