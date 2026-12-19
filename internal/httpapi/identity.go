package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	coreauth "github.com/artemidius/insteadly/internal/core/auth"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type clientLocale struct {
	Code     string `json:"code"`
	Dir      string `json:"dir"`
	Reviewed bool   `json:"reviewed"`
}

type clientFirebaseConfig struct {
	ProjectID    string  `json:"project_id"`
	APIKey       string  `json:"api_key"`
	AuthDomain   string  `json:"auth_domain"`
	AppID        string  `json:"app_id"`
	EmulatorHost *string `json:"emulator_host"`
}

type clientAuthConfig struct {
	Mode              string                `json:"mode"`
	Available         bool                  `json:"available"`
	Methods           []string              `json:"methods"`
	Firebase          *clientFirebaseConfig `json:"firebase,omitempty"`
	TestPhoneFallback bool                  `json:"test_phone_fallback,omitempty"`
}

type clientLegalConfig struct {
	Ready    bool                          `json:"ready"`
	Required []domain.LegalDocumentVersion `json:"required"`
}

type clientAnalyticsConfig struct {
	Provider      string `json:"provider"`
	MeasurementID string `json:"measurement_id"`
}

// clientDemoConfig tells the 6C shell/dashboard to render the persistent Demo data notice.
// Only the mode name is exposed; there is no demo data, auth bypass or toggle here.
type clientDemoConfig struct {
	Mode string `json:"mode"`
}

type clientConfigResponse struct {
	Locales       []clientLocale        `json:"locales"`
	DefaultLocale string                `json:"default_locale"`
	Auth          clientAuthConfig      `json:"auth"`
	Legal         clientLegalConfig     `json:"legal"`
	Analytics     clientAnalyticsConfig `json:"analytics"`
	Demo          clientDemoConfig      `json:"demo"`
}

type exchangeRequest struct {
	IDToken       string              `json:"id_token"`
	AcceptedLegal []legalVersionInput `json:"accepted_legal"`
}

type legalVersionInput struct {
	DocumentID string `json:"document_id"`
	Version    string `json:"version"`
}

type exchangeResponse struct {
	User    domain.User `json:"user"`
	Created bool        `json:"created"`
}

type syncRequest struct {
	IDToken string `json:"id_token"`
}

type legalAcceptanceRequest struct {
	AcceptedLegal []legalVersionInput `json:"accepted_legal"`
}

type deletionRequest struct {
	Confirm bool   `json:"confirm"`
	IDToken string `json:"id_token"`
}

type consentsResponse struct {
	Ready    bool                          `json:"ready"`
	Current  []domain.LegalDocumentVersion `json:"current"`
	Accepted []domain.LegalAcceptance      `json:"accepted"`
	UpToDate bool                          `json:"up_to_date"`
}

type deletionResponse struct {
	Deletion struct {
		Status string `json:"status"`
	} `json:"deletion"`
}

// clientConfig is the single unauthenticated runtime bootstrap for the SPA. It never
// returns server credentials or legal text beyond reviewed titles/paths.
func (a *API) clientConfig(w http.ResponseWriter, r *http.Request) {
	_ = r
	cfg := a.cfg
	config := clientConfigResponse{
		Locales:       []clientLocale{},
		DefaultLocale: a.defaultLocale(),
		Auth: clientAuthConfig{
			Mode:      a.authMode(),
			Available: false,
			Methods:   []string{},
		},
		Legal:     clientLegalConfig{Ready: false, Required: []domain.LegalDocumentVersion{}},
		Analytics: clientAnalyticsConfig{Provider: "off", MeasurementID: ""},
		Demo:      clientDemoConfig{Mode: "off"},
	}
	if cfg.Demo.Mode == "mock" && cfg.Environment != "production" {
		config.Demo = clientDemoConfig{Mode: "mock"}
	}
	if site := a.app.PublicSite; site != nil {
		for _, loc := range site.ReviewedLocales() {
			config.Locales = append(config.Locales, clientLocale{Code: loc.Code, Dir: loc.Dir, Reviewed: loc.Reviewed})
		}
		provider, measurementID := site.AnalyticsBootstrap()
		config.Analytics = clientAnalyticsConfig{Provider: provider, MeasurementID: measurementID}
	}
	legal := a.legalSource()
	if legal != nil {
		if docs, err := legal.RequiredLegalDocuments(r.Context(), config.DefaultLocale); err == nil && len(docs) > 0 {
			config.Legal = clientLegalConfig{Ready: true, Required: docs}
		}
	}
	switch cfg.Auth.Mode {
	case "firebase":
		config.Auth.Methods = append([]string(nil), cfg.Auth.Methods...)
		if config.Auth.Methods == nil {
			config.Auth.Methods = []string{}
		}
		if a.firebaseConfigReady() {
			fb := &clientFirebaseConfig{
				ProjectID:  cfg.Firebase.ProjectID,
				APIKey:     cfg.Firebase.APIKey,
				AuthDomain: cfg.Firebase.AuthDomain,
				AppID:      cfg.Firebase.AppID,
			}
			if cfg.Environment != "production" && strings.TrimSpace(cfg.Firebase.EmulatorHost) != "" {
				host := cfg.Firebase.EmulatorHost
				fb.EmulatorHost = &host
			}
			config.Auth.Available = true
			config.Auth.Firebase = fb
			if cfg.Auth.TestPhoneFallback && cfg.Environment != "production" {
				config.Auth.TestPhoneFallback = true
			}
		}
	case "cookie":
		config.Auth.Available = a.app != nil && a.app.Auth != nil
	}
	writeJSON(w, http.StatusOK, config)
}

func (a *API) firebaseConfigReady() bool {
	cfg := a.cfg
	if a.app == nil || a.app.Identity == nil {
		return false
	}
	if len(cfg.Auth.Methods) == 0 || strings.TrimSpace(cfg.Firebase.ProjectID) == "" ||
		strings.TrimSpace(cfg.Firebase.APIKey) == "" || strings.TrimSpace(cfg.Firebase.AuthDomain) == "" ||
		strings.TrimSpace(cfg.Firebase.AppID) == "" {
		return false
	}
	legal := a.legalSource()
	if legal == nil {
		return false
	}
	_, err := legal.RequiredLegalDocuments(context.Background(), a.defaultLocale())
	return err == nil
}

func (a *API) defaultLocale() string {
	if a.app != nil && a.app.PublicSite != nil {
		return a.app.PublicSite.DefaultLocaleCode()
	}
	return "en"
}

func (a *API) legalSource() ports.LegalDocumentSource {
	if a.app != nil && a.app.Legal != nil {
		return a.app.Legal
	}
	if a.app != nil && a.app.PublicSite != nil {
		return a.app.PublicSite
	}
	return nil
}

func (a *API) firebaseExchange(w http.ResponseWriter, r *http.Request) {
	switch a.authMode() {
	case "off":
		writeError(w, http.StatusNotImplemented, "not_implemented", "user auth is disabled")
		return
	case "cookie":
		writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
		return
	}
	if a.app == nil || a.app.Identity == nil {
		writeError(w, http.StatusNotImplemented, "not_implemented", "firebase auth is not configured")
		return
	}
	var req exchangeRequest
	if !a.decodeStrictJSON(w, r, &req) {
		return
	}
	accepted := make([]domain.LegalDocumentVersion, 0, len(req.AcceptedLegal))
	for _, entry := range req.AcceptedLegal {
		accepted = append(accepted, domain.LegalDocumentVersion{ID: entry.DocumentID, Version: entry.Version})
	}
	user, rawSession, created, err := a.app.Identity.Exchange(r.Context(), req.IDToken, accepted)
	if err != nil {
		a.writeIdentityError(w, r, err)
		return
	}
	a.setSessionCookie(w, rawSession)
	writeJSON(w, http.StatusOK, exchangeResponse{User: user, Created: created})
}

func (a *API) identitySync(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	var req syncRequest
	if !a.decodeStrictJSON(w, r, &req) {
		return
	}
	updated, err := a.app.Identity.SyncIdentity(r.Context(), user.ID, req.IDToken)
	if err != nil {
		a.writeIdentityError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, userEnvelope{User: updated})
}

type testPhoneVerificationRequest struct {
	Phone string `json:"phone"`
}

// testPhoneFallbackEnabled reports whether the isolated, non-production test-only phone
// fallback may be used. The endpoint is otherwise an ordinary 404.
func (a *API) testPhoneFallbackEnabled() bool {
	return a.authMode() == "firebase" && a.cfg.Auth.TestPhoneFallback &&
		a.cfg.Environment != "production" && a.app != nil && a.app.Identity != nil
}

// requireTestPhoneFallback hides the endpoint entirely unless the test-only fallback is
// enabled and auth mode is Firebase.
func (a *API) requireTestPhoneFallback(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.testPhoneFallbackEnabled() {
			writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
			return
		}
		next(w, r)
	}
}

// accountTestPhoneVerification records a test-only phone marker. It is isolated from the
// provider path and never sets phone_verified.
func (a *API) accountTestPhoneVerification(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	if !a.testPhoneFallbackEnabled() {
		writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
		return
	}
	var req testPhoneVerificationRequest
	if !a.decodeStrictJSON(w, r, &req) {
		return
	}
	updated, err := a.app.Identity.VerifyTestPhone(r.Context(), user.ID, req.Phone)
	if err != nil {
		var validation *coreauth.ValidationError
		if errors.As(err, &validation) {
			writeError(w, http.StatusBadRequest, "bad_request", validation.Error())
			return
		}
		a.writeIdentityError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, userEnvelope{User: updated})
}

func (a *API) accountConsents(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	response, err := a.consentsFor(r.Context(), user.ID)
	if err != nil {
		a.writeIdentityError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (a *API) accountLegalAcceptances(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	var req legalAcceptanceRequest
	if !a.decodeStrictJSON(w, r, &req) {
		return
	}
	accepted := make([]domain.LegalDocumentVersion, 0, len(req.AcceptedLegal))
	for _, entry := range req.AcceptedLegal {
		accepted = append(accepted, domain.LegalDocumentVersion{ID: entry.DocumentID, Version: entry.Version})
	}
	if err := a.app.Identity.AcceptLegal(r.Context(), user.ID, accepted, a.defaultLocale()); err != nil {
		a.writeIdentityError(w, r, err)
		return
	}
	response, err := a.consentsFor(r.Context(), user.ID)
	if err != nil {
		a.writeIdentityError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, response)
}

func (a *API) consentsFor(ctx context.Context, userID domain.UserID) (consentsResponse, error) {
	required, accepted, err := a.app.Identity.Consents(ctx, userID, a.defaultLocale())
	if err != nil {
		return consentsResponse{}, err
	}
	return consentsResponse{
		Ready:    true,
		Current:  required,
		Accepted: accepted,
		UpToDate: coreauth.UpToDate(required, accepted),
	}, nil
}

func (a *API) accountDeletionRequest(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	var req deletionRequest
	if !a.decodeStrictJSON(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeError(w, http.StatusBadRequest, "bad_request", "deletion requires confirm=true")
		return
	}
	if strings.TrimSpace(req.IDToken) == "" {
		writeError(w, http.StatusUnauthorized, "reauth_required", "recent authentication is required")
		return
	}
	if err := a.app.Identity.RequestDeletion(r.Context(), user.ID, req.IDToken); err != nil {
		a.writeIdentityError(w, r, err)
		return
	}
	a.clearSessionCookie(w)
	response := deletionResponse{}
	response.Deletion.Status = "requested"
	writeJSON(w, http.StatusAccepted, response)
}

// requireAccountSession is the dedicated fail-closed wrapper for the Stage 2 account
// API. It never uses the legacy off-mode order passthrough.
func (a *API) requireAccountSession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch a.authMode() {
		case "off":
			writeError(w, http.StatusNotImplemented, "not_implemented", "user auth is disabled")
			return
		case "cookie":
			writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
			return
		}
		if a.app == nil || a.app.Identity == nil {
			writeError(w, http.StatusNotImplemented, "not_implemented", "firebase auth is not configured")
			return
		}
		user, err := a.app.Identity.Authenticate(r.Context(), sessionToken(r, a.cookieName()))
		if err != nil {
			a.writeSessionAuthError(w, r, err)
			return
		}
		next(w, r.WithContext(context.WithValue(r.Context(), userKey, user)))
	}
}

// accountWithVerifiedPhone composes the account-session and verified-phone middleware
// in that order. Call-card/request/assistant routes use it; directory search does not.
func (a *API) accountWithVerifiedPhone(next http.HandlerFunc) http.HandlerFunc {
	return a.requireAccountSession(a.requireVerifiedPhone(next))
}

// requireVerifiedPhone is the future call-request enforcement seam. It trusts only the
// server's PhoneVerified state on the session user.
func (a *API) requireVerifiedPhone(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.app == nil || a.app.Identity == nil {
			writeError(w, http.StatusNotImplemented, "not_implemented", "firebase auth is not configured")
			return
		}
		user, ok := currentUser(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
			return
		}
		if err := a.app.Identity.RequireVerifiedPhone(user); err != nil {
			a.writeIdentityError(w, r, err)
			return
		}
		next(w, r)
	}
}

func (a *API) writeIdentityError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, message := http.StatusInternalServerError, "internal", "internal error"
	switch {
	case errors.Is(err, coreauth.ErrUnauthenticated):
		status, code, message = http.StatusUnauthorized, "unauthorized", "a valid session is required"
	case errors.Is(err, ports.ErrIdentityTokenInvalid):
		status, code, message = http.StatusUnauthorized, "identity_token_invalid", "identity token is invalid"
	case errors.Is(err, ports.ErrIdentityIncomplete):
		status, code, message = http.StatusBadRequest, "identity_incomplete", "identity is missing required claims"
	case errors.Is(err, ports.ErrReauthRequired):
		status, code, message = http.StatusUnauthorized, "reauth_required", "recent authentication is required"
	case errors.Is(err, ports.ErrIdentityTokenReused):
		status, code, message = http.StatusConflict, "identity_token_reused", "identity token was already used"
	case errors.Is(err, ports.ErrConsentRequired):
		status, code, message = http.StatusConflict, "consent_required", "current legal terms must be accepted"
	case errors.Is(err, ports.ErrAccountConflict):
		status, code, message = http.StatusConflict, "account_conflict", "an account with this email already exists"
	case errors.Is(err, ports.ErrIdentityMismatch):
		status, code, message = http.StatusConflict, "identity_mismatch", "identity does not match the signed-in account"
	case errors.Is(err, ports.ErrAccountDeletionPending):
		status, code, message = http.StatusForbidden, "account_deletion_pending", "account deletion is pending"
	case errors.Is(err, ports.ErrLegalUnavailable):
		status, code, message = http.StatusServiceUnavailable, "legal_unavailable", "legal documents are not available"
	case errors.Is(err, ports.ErrIdentityProviderUnavailable):
		status, code, message = http.StatusServiceUnavailable, "identity_provider_unavailable", "identity provider is unavailable"
	case errors.Is(err, ports.ErrPhoneVerificationRequired):
		status, code, message = http.StatusForbidden, "phone_verification_required", "phone verification is required"
	}
	if status == http.StatusInternalServerError && a.log != nil {
		a.log.Error("identity request failed",
			"error_code", code,
			"method", r.Method,
			"path", r.URL.Path,
			"request_id", requestIDFrom(r.Context()),
		)
	}
	writeError(w, status, code, message)
}

func (a *API) decodeStrictJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusBadRequest, "bad_request", "Content-Type must be application/json")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds 16 KiB")
			return false
		}
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return false
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return false
	}
	return true
}
