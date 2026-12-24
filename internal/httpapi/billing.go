package httpapi

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const maxBillingBodyBytes = 16 << 10

type billingRedirectResponse struct {
	RedirectURL string `json:"redirect_url"`
}

type invoiceRequest struct {
	UserID       string `json:"user_id"`
	Description  string `json:"description"`
	AmountCents  int64  `json:"amount_cents"`
	Currency     string `json:"currency"`
	DaysUntilDue int64  `json:"days_until_due"`
}

// billingCheckout starts a recurring subscription Checkout for the signed-in account.
func (a *API) billingCheckout(w http.ResponseWriter, r *http.Request) {
	if !a.requireAuthConfigured(w) {
		return
	}
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	if a.app.Billing == nil {
		writeError(w, http.StatusNotImplemented, "not_implemented", "Stripe Billing is not configured")
		return
	}
	if user.Billing.BillingActive() {
		writeError(w, http.StatusConflict, "conflict", "a subscription is already active; use the billing portal")
		return
	}
	key, ok := requestIdempotencyKey(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("Idempotency-Key must be at most %d characters", maxIdempotencyKey))
		return
	}
	redirect, err := a.app.Billing.CreateSubscriptionCheckout(r.Context(), user, key)
	if err != nil {
		a.writeBillingError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, billingRedirectResponse{RedirectURL: redirect})
}

// billingPortal opens Stripe's Customer Portal for the signed-in account.
func (a *API) billingPortal(w http.ResponseWriter, r *http.Request) {
	if !a.requireAuthConfigured(w) {
		return
	}
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	if a.app.Billing == nil {
		writeError(w, http.StatusNotImplemented, "not_implemented", "Stripe Billing is not configured")
		return
	}
	key, ok := requestIdempotencyKey(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("Idempotency-Key must be at most %d characters", maxIdempotencyKey))
		return
	}
	redirect, err := a.app.Billing.CreatePortalSession(r.Context(), user, key)
	if err != nil {
		a.writeBillingError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, billingRedirectResponse{RedirectURL: redirect})
}

// createInvoice is the API-key-gated Invoicing API. It creates and sends a standalone
// net-terms invoice for one account. An Idempotency-Key header is required because
// creating an invoice has money-side effects and must survive retries.
func (a *API) createInvoice(w http.ResponseWriter, r *http.Request) {
	if strings.TrimSpace(a.cfg.API.Key) == "" {
		writeError(w, http.StatusNotImplemented, "not_implemented", "api.key is required for invoice creation")
		return
	}
	if a.app.Billing == nil {
		writeError(w, http.StatusNotImplemented, "not_implemented", "Stripe Invoicing is not configured")
		return
	}
	key, ok := requestIdempotencyKey(r)
	if !ok || key == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "Idempotency-Key header is required for invoice creation")
		return
	}
	var req invoiceRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxBillingBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body exceeds 16 KiB")
			return
		}
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body: "+err.Error())
		return
	}
	req.UserID = strings.TrimSpace(req.UserID)
	req.Description = strings.TrimSpace(req.Description)
	if req.Currency == "" {
		req.Currency = "eur"
	}
	if req.DaysUntilDue == 0 {
		req.DaysUntilDue = 14
	}
	switch {
	case req.UserID == "":
		writeError(w, http.StatusBadRequest, "bad_request", "user_id is required")
		return
	case req.Description == "":
		writeError(w, http.StatusBadRequest, "bad_request", "description is required")
		return
	case req.AmountCents <= 0:
		writeError(w, http.StatusBadRequest, "bad_request", "amount_cents must be positive")
		return
	case req.DaysUntilDue < 1 || req.DaysUntilDue > 365:
		writeError(w, http.StatusBadRequest, "bad_request", "days_until_due must be between 1 and 365")
		return
	}
	user, err := a.app.Auth.GetUser(r.Context(), domain.UserID(req.UserID))
	if err != nil {
		a.writeStoreError(w, r, err)
		return
	}
	result, err := a.app.Billing.CreateInvoice(r.Context(), user, domain.InvoiceRequest{
		Description:  req.Description,
		AmountCents:  req.AmountCents,
		Currency:     req.Currency,
		DaysUntilDue: req.DaysUntilDue,
	}, key)
	if err != nil {
		a.writeBillingError(w, r, err)
		return
	}
	if _, err := a.app.Auth.UpdateBilling(r.Context(), user.ID, func(billing *domain.BillingInfo) error {
		if result.CustomerID != "" {
			billing.CustomerID = result.CustomerID
		}
		billing.LatestInvoiceID = result.InvoiceID
		billing.LatestInvoiceStatus = result.Status
		billing.LatestInvoiceURL = result.HostedInvoiceURL
		return nil
	}); err != nil {
		a.log.Error("persist invoice state failed",
			"error", err, "user_id", user.ID, "invoice_id", result.InvoiceID,
			"request_id", requestIDFrom(r.Context()))
		writeError(w, http.StatusInternalServerError, "internal", "invoice created but local state could not be saved")
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

func (a *API) writeBillingError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ports.ErrNotImplemented):
		writeError(w, http.StatusNotImplemented, "not_implemented", "Stripe Billing is not configured")
	case errors.Is(err, ports.ErrNotFound):
		writeError(w, http.StatusConflict, "conflict", "no Stripe customer exists for this account")
	default:
		a.log.Error("billing request failed",
			"error", err, "method", r.Method, "path", r.URL.Path,
			"request_id", requestIDFrom(r.Context()))
		writeError(w, http.StatusInternalServerError, "internal", "could not complete billing request")
	}
}
