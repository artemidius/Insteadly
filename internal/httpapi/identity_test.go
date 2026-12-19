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

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	idfake "github.com/artemidius/insteadly/internal/adapters/identity/fake"
	legalfake "github.com/artemidius/insteadly/internal/adapters/legal/fake"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/app"
	coreauth "github.com/artemidius/insteadly/internal/core/auth"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/publicsite"
)

func firebaseConfigForTest(t *testing.T) config.Config {
	t.Helper()
	cfg := testConfig(t)
	cfg.Environment = "development"
	cfg.Auth = config.Auth{
		Mode:       "firebase",
		SessionTTL: time.Hour,
		CookieName: "insteadly_session",
		BcryptCost: 4,
		Methods:    []string{"password", "phone"},
	}
	cfg.Firebase = config.Firebase{
		ProjectID:  "demo-insteadly",
		APIKey:     "public-test-key",
		AuthDomain: "demo-insteadly.firebaseapp.com",
		AppID:      "1:123456:web:abcdef",
	}
	cfg.PublicSite = config.PublicSite{AnalyticsProvider: "off"}
	return cfg
}

func firebaseAppForTest(t *testing.T, cfg config.Config) (*app.App, *idfake.Fake, *legalfake.Source, *local.Store) {
	t.Helper()
	store, err := local.New(t.TempDir())
	if err != nil {
		t.Fatalf("local.New: %v", err)
	}
	source, err := catalogueembedded.New()
	if err != nil {
		t.Fatalf("catalogue: %v", err)
	}
	site, err := publicsite.New(cfg.PublicSite, source)
	if err != nil {
		t.Fatalf("publicsite.New: %v", err)
	}
	provider := idfake.New()
	legal := legalfake.New()
	service := coreauth.NewFirebaseService(store, store, provider, legal, cfg.Auth.SessionTTL)
	service.ConfigureTestPhoneFallback(cfg.Auth.TestPhoneFallback, cfg.Environment)
	a := &app.App{
		Config:     cfg,
		Storage:    store,
		Identity:   service,
		Legal:      legal,
		PublicSite: site,
		Log:        slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	return a, provider, legal, store
}

func newFirebaseServer(t *testing.T, mutate func(*config.Config)) (*httptest.Server, *app.App, *idfake.Fake, *legalfake.Source, *local.Store) {
	t.Helper()
	cfg := firebaseConfigForTest(t)
	if mutate != nil {
		mutate(&cfg)
	}
	a, provider, legal, store := firebaseAppForTest(t, cfg)
	ts := httptest.NewServer(New(cfg, a, "test-version").Handler)
	t.Cleanup(ts.Close)
	return ts, a, provider, legal, store
}

func testIdentity(uid, email string, authTime time.Time) domain.VerifiedIdentity {
	return domain.VerifiedIdentity{
		UID:            uid,
		Email:          email,
		EmailVerified:  true,
		SignInProvider: "password",
		AuthTime:       authTime,
		IssuedAt:       time.Now().Add(-time.Minute),
		ExpiresAt:      time.Now().Add(10 * time.Minute),
	}
}

func exchangeBody(token string, accepted bool) string {
	body := map[string]any{"id_token": token}
	if accepted {
		body["accepted_legal"] = []map[string]string{
			{"document_id": "privacy", "version": "fixture-privacy-1"},
			{"document_id": "terms", "version": "fixture-terms-1"},
		}
	}
	data, _ := json.Marshal(body)
	return string(data)
}

func exchange(t *testing.T, ts *httptest.Server, token string, accepted bool) *http.Response {
	t.Helper()
	return doWithCookie(t, ts, http.MethodPost, "/api/v1/auth/firebase/exchange", exchangeBody(token, accepted), nil)
}

func signedInFirebase(t *testing.T, ts *httptest.Server, provider *idfake.Fake, uid, email string) (*http.Cookie, string) {
	t.Helper()
	token := "fake-id-token-" + uid
	provider.AddToken(token, testIdentity(uid, email, time.Now()))
	resp := exchange(t, ts, token, true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("exchange status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	cookie := findCookie(t, resp, "insteadly_session")
	if cookie == nil {
		t.Fatal("exchange did not set the session cookie")
	}
	return cookie, token
}

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	return string(data)
}

func TestFirebaseExchangeSetsSessionAndReturnsUserEnvelope(t *testing.T) {
	ts, _, provider, _, _ := newFirebaseServer(t, nil)
	provider.AddToken("fake-id-token-1", testIdentity("firebase-uid-1", "User@Example.TEST", time.Now()))
	resp := exchange(t, ts, "fake-id-token-1", true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	cookie := findCookie(t, resp, "insteadly_session")
	if cookie == nil || cookie.Value == "" || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("cookie = %+v", cookie)
	}
	body := readBody(t, resp)
	if strings.Contains(body, "fake-id-token-1") {
		t.Error("response returns the ID token")
	}
	for _, forbidden := range []string{"password_hash", "firebase_uid", "auth_source", "status", "fake-id-token"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("response leaks %q: %s", forbidden, body)
		}
	}
	var envelope struct {
		User    domain.User `json:"user"`
		Created bool        `json:"created"`
	}
	if err := json.Unmarshal([]byte(body), &envelope); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if envelope.User.Email != "user@example.test" || !envelope.User.EmailVerified || !envelope.Created {
		t.Errorf("envelope = %+v", envelope)
	}

	me := doWithCookie(t, ts, http.MethodGet, "/api/v1/auth/me", "", cookie)
	if me.StatusCode != http.StatusOK {
		t.Fatalf("me status = %d", me.StatusCode)
	}
	if got := me.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("me Cache-Control = %q, want no-store", got)
	}
}

func TestFirebaseExchangeConsentRequiredDoesNotConsumeToken(t *testing.T) {
	ts, _, provider, _, _ := newFirebaseServer(t, nil)
	provider.AddToken("fake-consent-token", testIdentity("uid-consent", "consent@example.test", time.Now()))
	resp := exchange(t, ts, "fake-consent-token", false)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("status = %d, want 409", resp.StatusCode)
	}
	if code := decodeErr(t, resp).Error.Code; code != "consent_required" {
		t.Errorf("code = %q", code)
	}
	// The same token still works after acceptance because no exchange consumed it.
	resp = exchange(t, ts, "fake-consent-token", true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("retry status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
}

func TestFirebaseExchangeReplayAndEmailConflict(t *testing.T) {
	ts, _, provider, _, store := newFirebaseServer(t, nil)
	provider.AddToken("fake-replay-token", testIdentity("uid-replay", "replay@example.test", time.Now()))
	if resp := exchange(t, ts, "fake-replay-token", true); resp.StatusCode != http.StatusOK {
		t.Fatalf("first exchange = %d", resp.StatusCode)
	}
	resp := exchange(t, ts, "fake-replay-token", true)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("replay status = %d, want 409", resp.StatusCode)
	}
	if code := decodeErr(t, resp).Error.Code; code != "identity_token_reused" {
		t.Errorf("replay code = %q", code)
	}

	if _, err := store.CreateUser(context.Background(), "legacy@example.test", "hash"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	provider.AddToken("fake-conflict-token", testIdentity("uid-conflict", "legacy@example.test", time.Now()))
	resp = exchange(t, ts, "fake-conflict-token", true)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("conflict status = %d, want 409", resp.StatusCode)
	}
	if code := decodeErr(t, resp).Error.Code; code != "account_conflict" {
		t.Errorf("conflict code = %q", code)
	}
}

func TestFirebaseExchangeLegalUnavailableAndInvalidToken(t *testing.T) {
	ts, _, provider, legal, _ := newFirebaseServer(t, nil)
	provider.AddToken("fake-legal-token", testIdentity("uid-legal", "legal@example.test", time.Now()))
	legal.Err = ports.ErrLegalUnavailable
	resp := exchange(t, ts, "fake-legal-token", true)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("legal status = %d, want 503", resp.StatusCode)
	}
	if code := decodeErr(t, resp).Error.Code; code != "legal_unavailable" {
		t.Errorf("code = %q", code)
	}
	resp = exchange(t, ts, "unknown-token", true)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid status = %d, want 401", resp.StatusCode)
	}
	if code := decodeErr(t, resp).Error.Code; code != "identity_token_invalid" {
		t.Errorf("code = %q", code)
	}
	provider.SetTokenError("revoked-token", ports.ErrIdentityTokenInvalid)
	resp = exchange(t, ts, "revoked-token", true)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("revoked status = %d", resp.StatusCode)
	}
}

func TestFirebaseExchangeValidationContentTypeAndBodyLimit(t *testing.T) {
	ts, _, provider, _, _ := newFirebaseServer(t, nil)
	provider.AddToken("fake-validation-token", testIdentity("uid-validation", "validation@example.test", time.Now()))
	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/auth/firebase/exchange",
		`{"id_token":"fake-validation-token","bogus":1}`, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("unknown field status = %d", resp.StatusCode)
	}
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/auth/firebase/exchange", strings.NewReader(exchangeBody("fake-validation-token", true)))
	req.Header.Set("Content-Type", "text/plain")
	raw, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Body.Close()
	if raw.StatusCode != http.StatusBadRequest {
		t.Fatalf("non-JSON content-type status = %d", raw.StatusCode)
	}
	big := `{"id_token":"` + strings.Repeat("a", 17<<10) + `"}`
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/auth/firebase/exchange", big, nil)
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("large body status = %d, want 413", resp.StatusCode)
	}
}

func TestIdentitySyncUpdatesPhoneAndRejectsMismatch(t *testing.T) {
	ts, _, provider, _, store := newFirebaseServer(t, nil)
	cookie, _ := signedInFirebase(t, ts, provider, "uid-sync", "sync@example.test")
	provider.AddToken("fake-sync-token", domain.VerifiedIdentity{
		UID: "uid-sync", Email: "sync@example.test", EmailVerified: true,
		PhoneNumber: "+99900000000", SignInProvider: "password",
		AuthTime: time.Now(), IssuedAt: time.Now(), ExpiresAt: time.Now().Add(5 * time.Minute),
	})
	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/account/identity-sync",
		`{"id_token":"fake-sync-token"}`, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("sync status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var envelope userEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		t.Fatal(err)
	}
	if envelope.User.PhoneNumber != "+99900000000" || !envelope.User.PhoneVerified {
		t.Errorf("phone state = %+v", envelope.User)
	}

	provider.AddToken("fake-mismatch-token", domain.VerifiedIdentity{
		UID: "another-uid", Email: "other@example.test", EmailVerified: true,
		ExpiresAt: time.Now().Add(5 * time.Minute),
	})
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/account/identity-sync",
		`{"id_token":"fake-mismatch-token"}`, cookie)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("mismatch status = %d, want 409", resp.StatusCode)
	}
	if code := decodeErr(t, resp).Error.Code; code != "identity_mismatch" {
		t.Errorf("code = %q", code)
	}
	user, err := store.GetUserByFirebaseUID(context.Background(), "uid-sync")
	if err != nil {
		t.Fatal(err)
	}
	if user.PhoneNumber != "+99900000000" {
		t.Errorf("mismatch changed phone: %+v", user)
	}
}

func TestAccountConsentsAndAcceptance(t *testing.T) {
	ts, _, provider, legal, _ := newFirebaseServer(t, nil)
	cookie, _ := signedInFirebase(t, ts, provider, "uid-consents", "consents@example.test")
	resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/account/consents", "", cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("consents status = %d", resp.StatusCode)
	}
	var body consentsResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if !body.Ready || !body.UpToDate || len(body.Current) != 2 || len(body.Accepted) != 2 {
		t.Errorf("consents = %+v", body)
	}

	legal.Docs[0].Version = "fixture-privacy-2"
	resp = doWithCookie(t, ts, http.MethodGet, "/api/v1/account/consents", "", cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("consents after version change = %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.UpToDate {
		t.Error("stale acceptance reported as up to date")
	}
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/account/legal-acceptances",
		`{"accepted_legal":[{"document_id":"privacy","version":"fixture-privacy-1"},{"document_id":"terms","version":"fixture-terms-1"}]}`, cookie)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("stale acceptance status = %d, want 409", resp.StatusCode)
	}
	if code := decodeErr(t, resp).Error.Code; code != "consent_required" {
		t.Errorf("stale acceptance code = %q", code)
	}
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/account/legal-acceptances",
		`{"accepted_legal":[{"document_id":"privacy","version":"fixture-privacy-2"},{"document_id":"terms","version":"fixture-terms-1"}]}`, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("acceptance status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if !body.UpToDate || len(body.Accepted) != 3 {
		t.Errorf("after acceptance = %+v", body)
	}
}

func TestAccountModeMatrixAndNoPassthrough(t *testing.T) {
	t.Run("off is 501", func(t *testing.T) {
		ts, _ := newTestServerWithApp(t, nil)
		resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/account/identity-sync", `{"id_token":"x"}`, nil)
		if resp.StatusCode != http.StatusNotImplemented {
			t.Fatalf("status = %d, want 501", resp.StatusCode)
		}
	})
	t.Run("cookie is 404", func(t *testing.T) {
		ts, _ := newCookieServer(t)
		resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/account/consents", "", nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", resp.StatusCode)
		}
	})
	t.Run("firebase without session is 401", func(t *testing.T) {
		ts, _, _, _, _ := newFirebaseServer(t, nil)
		resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/account/consents", "", nil)
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("status = %d, want 401", resp.StatusCode)
		}
	})
	t.Run("firebase without identity is 501", func(t *testing.T) {
		ts, a, _, _, _ := newFirebaseServer(t, nil)
		a.Identity = nil
		resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/account/consents", "", nil)
		if resp.StatusCode != http.StatusNotImplemented {
			t.Fatalf("status = %d, want 501", resp.StatusCode)
		}
	})
	t.Run("middleware does not call the handler", func(t *testing.T) {
		cfg := firebaseConfigForTest(t)
		a, _, _, _ := firebaseAppForTest(t, cfg)
		api := newAPI(cfg, a, "test")
		called := false
		handler := api.requireAccountSession(func(http.ResponseWriter, *http.Request) { called = true })
		for _, tc := range []struct {
			mode string
			want int
		}{{"off", http.StatusNotImplemented}, {"cookie", http.StatusNotFound}} {
			cfg.Auth.Mode = tc.mode
			api.cfg.Auth.Mode = tc.mode
			rec := httptest.NewRecorder()
			handler(rec, httptest.NewRequest(http.MethodGet, "/api/v1/account/consents", nil))
			if rec.Code != tc.want {
				t.Errorf("%s status = %d, want %d", tc.mode, rec.Code, tc.want)
			}
		}
		if called {
			t.Error("fail-closed middleware reached the handler")
		}
	})
}

func TestFirebaseDeletionBoundaryAndReauth(t *testing.T) {
	ts, _, provider, _, store := newFirebaseServer(t, nil)
	cookie, _ := signedInFirebase(t, ts, provider, "uid-delete", "delete@example.test")

	provider.AddToken("fake-old-auth", testIdentity("uid-delete", "delete@example.test", time.Now().Add(-11*time.Minute)))
	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/account/deletion-requests",
		`{"confirm":true,"id_token":"fake-old-auth"}`, cookie)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("old auth status = %d, want 401", resp.StatusCode)
	}
	if code := decodeErr(t, resp).Error.Code; code != "reauth_required" {
		t.Errorf("old auth code = %q", code)
	}

	provider.SetDeleteError(ports.ErrIdentityProviderUnavailable)
	provider.AddToken("fake-delete-token", testIdentity("uid-delete", "delete@example.test", time.Now()))
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/account/deletion-requests",
		`{"confirm":true,"id_token":"fake-delete-token"}`, cookie)
	if resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("provider failure status = %d, want 503", resp.StatusCode)
	}
	provider.SetDeleteError(nil)
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/account/deletion-requests",
		`{"confirm":true,"id_token":"fake-delete-token"}`, cookie)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("delete status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	if got := len(provider.DeletedUIDs()); got != 1 {
		t.Errorf("provider deletes = %d, want 1", got)
	}
	me := doWithCookie(t, ts, http.MethodGet, "/api/v1/auth/me", "", cookie)
	if me.StatusCode != http.StatusUnauthorized {
		t.Fatalf("me after deletion status = %d, want 401", me.StatusCode)
	}
	user, err := store.GetUserByFirebaseUID(context.Background(), "uid-delete")
	if err != nil {
		t.Fatal(err)
	}
	if user.Status != domain.UserDeletionRequested || user.Email == "delete@example.test" ||
		!strings.Contains(user.Email, "deleted.invalid") || user.PhoneNumber != "" {
		t.Errorf("deleted user = %+v", user)
	}
}

func TestClientConfigShapeAndNilSite(t *testing.T) {
	ts, _, _, _, _ := newFirebaseServer(t, nil)
	resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/public/client-config", "", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Cache-Control"); got != "no-store" {
		t.Errorf("cache-control = %q", got)
	}
	var body clientConfigResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if !body.Auth.Available || body.Auth.Mode != "firebase" || body.Auth.Firebase == nil ||
		body.Auth.Firebase.ProjectID != "demo-insteadly" ||
		body.Auth.Firebase.APIKey != "public-test-key" ||
		!body.Legal.Ready || len(body.Legal.Required) != 2 ||
		len(body.Locales) != 1 || body.DefaultLocale != "en" {
		t.Errorf("config = %+v", body)
	}
	raw := readBody(t, resp)
	for _, forbidden := range []string{"credentials", "private_key", "service_account"} {
		if strings.Contains(strings.ToLower(raw), forbidden) {
			t.Errorf("client-config leaks %q", forbidden)
		}
	}

	cfg := firebaseConfigForTest(t)
	a := &app.App{Config: cfg, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	api := newAPI(cfg, a, "test")
	rec := httptest.NewRecorder()
	api.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/public/client-config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("nil site status = %d", rec.Code)
	}
	var nilSite clientConfigResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &nilSite); err != nil {
		t.Fatal(err)
	}
	if nilSite.Auth.Available || nilSite.Legal.Ready || nilSite.Auth.Firebase != nil {
		t.Errorf("nil site config should be unavailable: %+v", nilSite)
	}
}

func TestClientConfigExposesTestPhoneFallbackOnlyWhenEnabled(t *testing.T) {
	ts, _, _, _, _ := newFirebaseServer(t, func(cfg *config.Config) {
		cfg.Auth.TestPhoneFallback = true
	})
	raw := readBody(t, doWithCookie(t, ts, http.MethodGet, "/api/v1/public/client-config", "", nil))
	if !strings.Contains(raw, `"test_phone_fallback":true`) {
		t.Fatalf("enabled fallback not exposed: %s", raw)
	}
	disabled, _, _, _, _ := newFirebaseServer(t, nil)
	raw = readBody(t, doWithCookie(t, disabled, http.MethodGet, "/api/v1/public/client-config", "", nil))
	if strings.Contains(raw, "test_phone_fallback") {
		t.Fatalf("disabled fallback exposed: %s", raw)
	}
	production, _, _, _, _ := newFirebaseServer(t, func(cfg *config.Config) {
		cfg.Auth.TestPhoneFallback = true
		cfg.Environment = "production"
	})
	raw = readBody(t, doWithCookie(t, production, http.MethodGet, "/api/v1/public/client-config", "", nil))
	if strings.Contains(raw, "test_phone_fallback") {
		t.Fatalf("production fallback exposed: %s", raw)
	}
}

func TestTestPhoneVerificationEndpoint(t *testing.T) {
	disabled, _, provider, _, _ := newFirebaseServer(t, nil)
	cookie, _ := signedInFirebase(t, disabled, provider, "uid-test-phone-off", "test-phone-off@example.test")
	resp := doWithCookie(t, disabled, http.MethodPost, "/api/v1/account/test-phone-verification",
		`{"phone":"+99900000002"}`, cookie)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("disabled endpoint status = %d, want 404", resp.StatusCode)
	}

	ts, _, provider, _, store := newFirebaseServer(t, func(cfg *config.Config) {
		cfg.Auth.TestPhoneFallback = true
	})
	cookie, _ = signedInFirebase(t, ts, provider, "uid-test-phone", "test-phone@example.test")
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/account/test-phone-verification", `{"bogus":1}`, cookie)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("strict JSON status = %d, want 400", resp.StatusCode)
	}
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/account/test-phone-verification", `{"phone":"123"}`, cookie)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid phone status = %d, want 400", resp.StatusCode)
	}
	resp = doWithCookie(t, ts, http.MethodPost, "/api/v1/account/test-phone-verification",
		`{"phone":"+99900000002"}`, cookie)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enabled endpoint status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var envelope userEnvelope
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		t.Fatal(err)
	}
	if !envelope.User.PhoneTestVerified || envelope.User.PhoneVerified || envelope.User.PhoneNumber != "+99900000002" {
		t.Errorf("test phone user = %+v", envelope.User)
	}
	stored, err := store.GetUserByFirebaseUID(context.Background(), "uid-test-phone")
	if err != nil || !stored.PhoneTestVerified || stored.PhoneVerified || stored.PhoneVerifiedAt != nil {
		t.Fatalf("stored test phone = %+v, %v", stored, err)
	}
}

func TestIdentityLogsDoNotContainTokenEmailOrPhone(t *testing.T) {
	var logs bytes.Buffer
	cfg := firebaseConfigForTest(t)
	a, provider, legal, store := firebaseAppForTest(t, cfg)
	_ = legal
	_ = store
	a.Log = slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	identity := testIdentity("uid-log", "log@example.test", time.Now())
	identity.PhoneNumber = "+99900000000"
	provider.AddToken("sensitive-id-token-value", identity)
	ts := httptest.NewServer(New(cfg, a, "test-version").Handler)
	t.Cleanup(ts.Close)
	resp := exchange(t, ts, "sensitive-id-token-value", true)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("exchange status = %d", resp.StatusCode)
	}
	resp = exchange(t, ts, "sensitive-id-token-value", true)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("replay status = %d", resp.StatusCode)
	}
	resp = exchange(t, ts, "another-sensitive-token", true)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("invalid status = %d", resp.StatusCode)
	}
	out := logs.String()
	for _, secret := range []string{"sensitive-id-token-value", "another-sensitive-token", "log@example.test", "+99900000000"} {
		if strings.Contains(out, secret) {
			t.Errorf("logs leak %q: %s", secret, out)
		}
	}
}

func TestAccountRoutesRequireContentTypeAndOwnerSession(t *testing.T) {
	ts, _, provider, _, _ := newFirebaseServer(t, nil)
	cookie, _ := signedInFirebase(t, ts, provider, "uid-owner", "owner@example.test")
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/account/identity-sync", strings.NewReader(`{"id_token":"x"}`))
	req.AddCookie(cookie)
	raw, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Body.Close()
	if raw.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing content-type status = %d, want 400", raw.StatusCode)
	}
}

func TestFirebaseLegacyPasswordRoutesAre404(t *testing.T) {
	ts, a, _, _, _ := newFirebaseServer(t, nil)
	for _, path := range []string{"/api/v1/auth/register", "/api/v1/auth/login"} {
		resp := doWithCookie(t, ts, http.MethodPost, path, `{"email":"a@example.test","password":"password123"}`, nil)
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s status = %d, want 404", path, resp.StatusCode)
		}
		if code := decodeErr(t, resp).Error.Code; code != "not_found" {
			t.Errorf("%s code = %q", path, code)
		}
	}
	if a.Auth != nil {
		t.Error("firebase app exposed a legacy auth service")
	}
}

func TestFirebaseOrderOwnershipUsesSessionUser(t *testing.T) {
	ts, _, provider, _, _ := newFirebaseServer(t, nil)
	cookieA, _ := signedInFirebase(t, ts, provider, "uid-order-a", "a@example.test")
	resp := doWithCookie(t, ts, http.MethodPost, "/api/v1/orders", validOrderJSON, cookieA)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create order status = %d: %s", resp.StatusCode, readBody(t, resp))
	}
	var order domain.Order
	if err := json.NewDecoder(resp.Body).Decode(&order); err != nil {
		t.Fatal(err)
	}
	if order.UserID == "" {
		t.Error("firebase order was not scoped to the session user")
	}
	list := doWithCookie(t, ts, http.MethodGet, "/api/v1/orders", "", cookieA)
	var owned []domain.Order
	if err := json.NewDecoder(list.Body).Decode(&owned); err != nil || len(owned) != 1 {
		t.Fatalf("owner list = %v, %v", owned, err)
	}

	cookieB, _ := signedInFirebase(t, ts, provider, "uid-order-b", "b@example.test")
	list = doWithCookie(t, ts, http.MethodGet, "/api/v1/orders", "", cookieB)
	var other []domain.Order
	if err := json.NewDecoder(list.Body).Decode(&other); err != nil || len(other) != 0 {
		t.Fatalf("other user saw orders: %v, %v", other, err)
	}
	get := doWithCookie(t, ts, http.MethodGet, "/api/v1/orders/"+string(order.ID), "", cookieB)
	if get.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user order status = %d, want 404", get.StatusCode)
	}
}

func TestRequireVerifiedPhoneSeam(t *testing.T) {
	cfg := firebaseConfigForTest(t)
	a, _, _, _ := firebaseAppForTest(t, cfg)
	api := newAPI(cfg, a, "test")
	called := false
	protected := api.requireVerifiedPhone(func(http.ResponseWriter, *http.Request) { called = true })

	for _, tc := range []struct {
		user domain.User
		want int
	}{{domain.User{}, http.StatusForbidden}, {domain.User{PhoneVerified: true}, http.StatusOK}} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/future-protected", nil)
		req = req.WithContext(context.WithValue(req.Context(), userKey, tc.user))
		protected(rec, req)
		if rec.Code != tc.want {
			t.Errorf("verified=%v status = %d, want %d", tc.user.PhoneVerified, rec.Code, tc.want)
		}
	}
	if !called {
		t.Error("verified phone did not reach the protected handler")
	}
}

func TestClientConfigUnavailableWhenLegalFailsAndEmulatorGating(t *testing.T) {
	ts, _, _, legal, _ := newFirebaseServer(t, nil)
	legal.Err = ports.ErrLegalUnavailable
	resp := doWithCookie(t, ts, http.MethodGet, "/api/v1/public/client-config", "", nil)
	var body clientConfigResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Auth.Available || body.Auth.Firebase != nil || body.Legal.Ready {
		t.Errorf("unavailable legal exposed auth config: %+v", body)
	}

	cfg := firebaseConfigForTest(t)
	cfg.Firebase.EmulatorHost = "127.0.0.1:9099"
	a, _, _, _ := firebaseAppForTest(t, cfg)
	api := newAPI(cfg, a, "test")
	rec := httptest.NewRecorder()
	api.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/public/client-config", nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Auth.Firebase == nil || body.Auth.Firebase.EmulatorHost == nil {
		t.Errorf("development emulator not exposed: %+v", body.Auth.Firebase)
	}
	cfg.Environment = "production"
	api = newAPI(cfg, a, "test")
	rec = httptest.NewRecorder()
	api.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/public/client-config", nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Auth.Firebase == nil || body.Auth.Firebase.EmulatorHost != nil {
		t.Errorf("production exposed emulator host: %+v", body.Auth.Firebase)
	}
}

func TestClientConfigExposesDemoModeButNeverInProduction(t *testing.T) {
	cfg := firebaseConfigForTest(t)
	cfg.Demo.Mode = "mock"
	a := &app.App{Config: cfg, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	api := newAPI(cfg, a, "test")
	rec := httptest.NewRecorder()
	api.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/public/client-config", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	var body clientConfigResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Demo.Mode != "mock" {
		t.Errorf("demo mode = %q, want mock", body.Demo.Mode)
	}
	if strings.Contains(rec.Body.String(), "demo_practices") {
		t.Error("client-config exposed demo data")
	}

	production := cfg
	production.Environment = "production"
	api = newAPI(production, &app.App{Config: production, Log: a.Log}, "test")
	rec = httptest.NewRecorder()
	api.routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/public/client-config", nil))
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Demo.Mode != "off" {
		t.Errorf("production demo mode = %q, want off", body.Demo.Mode)
	}
}
