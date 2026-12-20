package httpapi

import (
	"errors"
	"html"
	"io"
	"net/http"
	"strings"

	emailresend "github.com/artemidius/insteadly/internal/adapters/email/resend"
	"github.com/artemidius/insteadly/internal/core/notifications"
)

// resendEmailWebhook accepts a signed Resend bounce/complaint event and maps the
// provider message id through the notification service's suppression seam. Unknown
// events are acknowledged without a side effect; malformed or unsigned requests change
// nothing. The raw payload, recipient, subject, provider id and secret are never logged.
func (a *API) resendEmailWebhook(w http.ResponseWriter, r *http.Request) {
	secret := strings.TrimSpace(a.cfg.Notifications.ResendWebhookSecret)
	if a.app == nil || a.app.Notifications == nil || a.cfg.Notifications.EmailProvider != "resend" || secret == "" {
		notFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxWebhookBodyBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds 64 KiB")
			return
		}
		writeError(w, http.StatusBadRequest, "bad_request", "could not read webhook body")
		return
	}
	now := a.now
	if now == nil {
		writeError(w, http.StatusServiceUnavailable, "notifications_unavailable", "notifications are not available")
		return
	}
	feedback, err := emailresend.VerifyFeedback(secret, r.Header, body, now())
	if err != nil {
		if a.log != nil {
			a.log.Warn("resend feedback rejected", "request_id", requestIDFrom(r.Context()))
		}
		writeError(w, http.StatusBadRequest, "bad_request", "invalid webhook signature or payload")
		return
	}
	if feedback.Unknown {
		w.WriteHeader(http.StatusOK)
		return
	}
	if err := a.app.Notifications.ApplyEmailFeedback(r.Context(), feedback.EmailID, feedback.Kind); err != nil {
		if a.log != nil {
			a.log.Error("resend feedback processing failed", "request_id", requestIDFrom(r.Context()))
		}
		writeError(w, http.StatusServiceUnavailable, "notifications_unavailable", "notifications are not available")
		return
	}
	w.WriteHeader(http.StatusOK)
}

func unsubscribeHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
}

func writeUnsubscribeHTML(w http.ResponseWriter, status int, body string) {
	unsubscribeHeaders(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, "<!doctype html><html lang=\"en\"><head><meta charset=\"utf-8\"><meta name=\"viewport\" content=\"width=device-width, initial-scale=1\"><meta name=\"robots\" content=\"noindex,nofollow\"><title>Notification preferences</title></head><body><main><h1>Notification preferences</h1>"+body+"</main></body></html>")
}

func unsubscribePage(w http.ResponseWriter, r *http.Request, a *API) {
	token := strings.TrimSpace(r.URL.Query().Get("token"))
	if token == "" {
		writeUnsubscribeHTML(w, http.StatusBadRequest, "<p>This link is not valid.</p>")
		return
	}
	if _, err := a.app.Notifications.UnsubscribeKind(token); err != nil {
		writeUnsubscribeHTML(w, http.StatusBadRequest, "<p>This link is not valid.</p>")
		return
	}
	writeUnsubscribeHTML(w, http.StatusOK,
		"<p>Confirm that you want to stop optional email for this notification category.</p>"+
			"<form method=\"post\" action=\"/unsubscribe\"><input type=\"hidden\" name=\"token\" value=\""+html.EscapeString(token)+"\"><button type=\"submit\">Unsubscribe</button></form>")
}

func (a *API) unsubscribeGET(w http.ResponseWriter, r *http.Request) {
	if a.app == nil || a.app.Notifications == nil {
		notFound(w, r)
		return
	}
	unsubscribePage(w, r, a)
}

func (a *API) unsubscribePOST(w http.ResponseWriter, r *http.Request) {
	if a.app == nil || a.app.Notifications == nil {
		notFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := r.ParseForm(); err != nil {
		writeUnsubscribeHTML(w, http.StatusBadRequest, "<p>This link is not valid.</p>")
		return
	}
	token := strings.TrimSpace(r.FormValue("token"))
	if token == "" {
		writeUnsubscribeHTML(w, http.StatusBadRequest, "<p>This link is not valid.</p>")
		return
	}
	if _, err := a.app.Notifications.Unsubscribe(r.Context(), token); err != nil {
		if errors.Is(err, notifications.ErrInvalidUnsubscribeToken) || errors.Is(err, notifications.ErrNotUnsubscribable) {
			writeUnsubscribeHTML(w, http.StatusBadRequest, "<p>This link is not valid.</p>")
			return
		}
		if a.log != nil {
			a.log.Error("notification unsubscribe failed", "request_id", requestIDFrom(r.Context()))
		}
		writeUnsubscribeHTML(w, http.StatusServiceUnavailable, "<p>The preference could not be changed. Try again later.</p>")
		return
	}
	writeUnsubscribeHTML(w, http.StatusOK, "<p>Optional email for this notification category is now off.</p>")
}
