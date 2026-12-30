package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	coreauth "github.com/artemidius/insteadly/internal/core/auth"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const (
	maxAuthBodyBytes = 16 << 10
	defaultCookieTTL = 24 * time.Hour
	fallbackCookie   = "insteadly_session"
)

type credentialsRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type userEnvelope struct {
	User domain.User `json:"user"`
}

// register creates an account and opens a session. Available only in cookie mode.
func (a *API) register(w http.ResponseWriter, r *http.Request) {
	if !a.requireLegacyPassword(w, r) {
		return
	}
	var req credentialsRequest
	if !decodeCredentials(w, r, &req) {
		return
	}
	user, token, err := a.app.Auth.Register(r.Context(), req.Email, req.Password)
	if err != nil {
		var validation *coreauth.ValidationError
		switch {
		case errors.As(err, &validation):
			writeError(w, http.StatusBadRequest, "bad_request", validation.Error())
		case errors.Is(err, ports.ErrConflict):
			writeError(w, http.StatusConflict, "conflict", "email is already registered")
		default:
			a.writeAuthError(w, r, err)
		}
		return
	}
	a.setSessionCookie(w, token)
	writeJSON(w, http.StatusCreated, userEnvelope{User: user})
}

// login verifies credentials and opens a session. Unknown email and wrong password are
// deliberately indistinguishable.
func (a *API) login(w http.ResponseWriter, r *http.Request) {
	if !a.requireLegacyPassword(w, r) {
		return
	}
	var req credentialsRequest
	if !decodeCredentials(w, r, &req) {
		return
	}
	user, token, err := a.app.Auth.Login(r.Context(), req.Email, req.Password)
	if err != nil {
		if errors.Is(err, coreauth.ErrBadCredentials) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "invalid email or password")
			return
		}
		a.writeAuthError(w, r, err)
		return
	}
	a.setSessionCookie(w, token)
	writeJSON(w, http.StatusOK, userEnvelope{User: user})
}

// logout revokes the current session and clears the cookie. It is idempotent.
func (a *API) logout(w http.ResponseWriter, r *http.Request) {
	if !a.requireAuthConfigured(w) {
		return
	}
	var err error
	switch a.authMode() {
	case "firebase":
		if a.app.Identity == nil {
			writeError(w, http.StatusNotImplemented, "not_implemented", "user auth is not configured")
			return
		}
		err = a.app.Identity.Logout(r.Context(), sessionToken(r, a.cookieName()))
	default:
		if a.app.Auth == nil {
			writeError(w, http.StatusNotImplemented, "not_implemented", "user auth is not configured")
			return
		}
		err = a.app.Auth.Logout(r.Context(), sessionToken(r, a.cookieName()))
	}
	if err != nil {
		a.writeAuthError(w, r, err)
		return
	}
	a.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// me bootstraps the SPA session; it is wrapped by sessionAuth.
func (a *API) me(w http.ResponseWriter, r *http.Request) {
	if !a.requireAuthConfigured(w) {
		return
	}
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	writeJSON(w, http.StatusOK, userEnvelope{User: user})
}

// sessionAuth wraps user-facing order routes and /me/logout. In auth.mode=off it is a
// passthrough, preserving the C5 unauthenticated API; cookie and firebase modes resolve
// the opaque session cookie to a user and store it in the request context.
func (a *API) sessionAuth(next http.HandlerFunc) http.HandlerFunc {
	switch a.authMode() {
	case "firebase":
		return func(w http.ResponseWriter, r *http.Request) {
			if a.app.Identity == nil {
				writeError(w, http.StatusNotImplemented, "not_implemented", "user auth is not configured")
				return
			}
			user, err := a.app.Identity.Authenticate(r.Context(), sessionToken(r, a.cookieName()))
			if err != nil {
				a.writeSessionAuthError(w, r, err)
				return
			}
			next(w, r.WithContext(context.WithValue(r.Context(), userKey, user)))
		}
	case "cookie":
		return func(w http.ResponseWriter, r *http.Request) {
			if a.app.Auth == nil {
				writeError(w, http.StatusNotImplemented, "not_implemented", "user auth is not configured")
				return
			}
			user, err := a.app.Auth.Authenticate(r.Context(), sessionToken(r, a.cookieName()))
			if err != nil {
				a.writeSessionAuthError(w, r, err)
				return
			}
			next(w, r.WithContext(context.WithValue(r.Context(), userKey, user)))
		}
	default:
		return next
	}
}

// writeSessionAuthError maps a missing/invalid app session to 401 without exposing
// whether an account exists. Store/provider failures remain a logged 500.
func (a *API) writeSessionAuthError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, coreauth.ErrUnauthenticated) || errors.Is(err, ports.ErrAccountDeletionPending) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	a.writeIdentityError(w, r, err)
}

// requireAuthConfigured rejects user-auth routes when auth is off or its service is
// not wired. Both legacy cookie and firebase modes satisfy it.
func (a *API) requireAuthConfigured(w http.ResponseWriter) bool {
	switch a.authMode() {
	case "cookie":
		if a.app.Auth != nil {
			return true
		}
	case "firebase":
		if a.app.Identity != nil {
			return true
		}
	}
	writeError(w, http.StatusNotImplemented, "not_implemented", "user auth is disabled; configure auth.mode")
	return false
}

// requireLegacyPassword guards the password routes: off is 501, cookie is active,
// firebase is 404 (no password service is wired in firebase mode).
func (a *API) requireLegacyPassword(w http.ResponseWriter, r *http.Request) bool {
	switch a.authMode() {
	case "cookie":
		if a.app.Auth == nil {
			writeError(w, http.StatusNotImplemented, "not_implemented", "user auth is not configured")
			return false
		}
		return true
	case "firebase":
		writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
		return false
	default:
		writeError(w, http.StatusNotImplemented, "not_implemented",
			"user auth is disabled; set INSTEADLY_AUTH_MODE=cookie")
		return false
	}
}

func (a *API) authMode() string {
	switch a.cfg.Auth.Mode {
	case "cookie", "firebase":
		return a.cfg.Auth.Mode
	default:
		return "off"
	}
}

// serveUserAuthMode reports whether the order/payment routes are scoped to a session.
func (a *API) serveUserAuthMode() bool {
	mode := a.authMode()
	return mode == "cookie" || mode == "firebase"
}

func (a *API) writeAuthError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, ports.ErrAccountSuspended) || errors.Is(err, ports.ErrAccountDeletionPending) {
		a.writeIdentityError(w, r, err)
		return
	}
	a.log.Error("auth request failed",
		"error", err,
		"method", r.Method,
		"path", r.URL.Path,
		"request_id", requestIDFrom(r.Context()),
	)
	writeError(w, http.StatusInternalServerError, "internal", "internal error")
}

func decodeCredentials(w http.ResponseWriter, r *http.Request, dst *credentialsRequest) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds 16 KiB")
			return false
		}
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

// userKey is the context key for the authenticated user.
type userCtxKey struct{}

var userKey userCtxKey

func currentUser(r *http.Request) (domain.User, bool) {
	user, ok := r.Context().Value(userKey).(domain.User)
	return user, ok
}

func sessionToken(r *http.Request, cookieName string) string {
	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(cookie.Value)
}

func (a *API) cookieName() string {
	if name := strings.TrimSpace(a.cfg.Auth.CookieName); name != "" {
		return name
	}
	return fallbackCookie
}

func (a *API) sessionTTL() time.Duration {
	if a.app.Identity != nil && a.authMode() == "firebase" {
		return a.app.Identity.SessionTTL()
	}
	if a.app.Auth != nil {
		return a.app.Auth.SessionTTL()
	}
	if ttl := a.cfg.Auth.SessionTTL; ttl > 0 {
		return ttl
	}
	return defaultCookieTTL
}

// secureCookies tracks whether the browser reaches this process over https. Dev over
// http://127.0.0.1 must still be able to set the cookie.
func (a *API) secureCookies() bool {
	return strings.HasPrefix(a.cfg.HTTP.PublicURL, "https://")
}

func (a *API) setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     a.cookieName(),
		Value:    token,
		Path:     "/",
		MaxAge:   int(a.sessionTTL().Seconds()),
		HttpOnly: true,
		Secure:   a.secureCookies(),
		SameSite: http.SameSiteLaxMode,
	})
}

func (a *API) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     a.cookieName(),
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
		HttpOnly: true,
		Secure:   a.secureCookies(),
		SameSite: http.SameSiteLaxMode,
	})
}

// ownsOrder enforces user scoping in cookie mode. Auth-off mode keeps the C5 behavior.
func (a *API) ownsOrder(r *http.Request, order domain.Order) bool {
	if !a.serveUserAuthMode() {
		return true
	}
	user, ok := currentUser(r)
	if !ok {
		return false
	}
	return order.UserID != "" && order.UserID == user.ID
}
