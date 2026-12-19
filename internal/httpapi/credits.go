package httpapi

import (
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/catalogue"
	corecredits "github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const (
	maxCreditsBodyBytes = 8 << 10
)

type creditsCheckoutRequest struct {
	OfferID        string `json:"offer_id"`
	MarketID       string `json:"market_id"`
	IdempotencyKey string `json:"idempotency_key"`
}

type creditsCheckoutResponse struct {
	RedirectURL string `json:"redirect_url"`
	PurchaseID  string `json:"purchase_id"`
}

type creditLotView struct {
	ID             string    `json:"id"`
	PurchaseID     *string   `json:"purchase_id,omitempty"`
	Source         string    `json:"source"`
	OfferID        string    `json:"offer_id,omitempty"`
	OfferVersion   string    `json:"offer_version,omitempty"`
	MarketID       string    `json:"market_id"`
	MarketTimezone string    `json:"market_timezone"`
	CreditsGranted int       `json:"credits_granted"`
	Available      int       `json:"available"`
	Reserved       int       `json:"reserved"`
	ExpiresAt      time.Time `json:"expires_at"`
	State          string    `json:"state"`
	CreatedAt      time.Time `json:"created_at"`
}

type creditsBalanceResponse struct {
	Available int             `json:"available"`
	Reserved  int             `json:"reserved"`
	Lots      []creditLotView `json:"lots"`
}

type creditLedgerView struct {
	ID            string    `json:"id"`
	LotID         string    `json:"lot_id"`
	PurchaseID    *string   `json:"purchase_id,omitempty"`
	ReservationID *string   `json:"reservation_id,omitempty"`
	RequestID     *string   `json:"request_id,omitempty"`
	CallID        *string   `json:"call_id,omitempty"`
	Kind          string    `json:"kind"`
	Credits       int       `json:"credits"`
	CreatedAt     time.Time `json:"created_at"`
}

type creditsLedgerResponse struct {
	Entries    []creditLedgerView `json:"entries"`
	NextCursor string             `json:"next_cursor"`
}

type creditPurchaseView struct {
	ID                  string     `json:"id"`
	Status              string     `json:"status"`
	OfferID             string     `json:"offer_id"`
	OfferVersion        string     `json:"offer_version"`
	MarketID            string     `json:"market_id"`
	MarketTimezone      string     `json:"market_timezone"`
	Credits             int        `json:"credits"`
	ValidityMonths      int        `json:"validity_months"`
	PriceMinor          int64      `json:"price_minor"`
	Currency            string     `json:"currency"`
	TaxTreatment        string     `json:"tax_treatment"`
	AmountSubtotalMinor *int64     `json:"amount_subtotal_minor,omitempty"`
	AmountTaxMinor      *int64     `json:"amount_tax_minor,omitempty"`
	AmountTotalMinor    *int64     `json:"amount_total_minor,omitempty"`
	RefundedAmountMinor int64      `json:"refunded_amount_minor"`
	ReceiptURL          string     `json:"receipt_url,omitempty"`
	InvoiceURL          string     `json:"invoice_url,omitempty"`
	DisputeStatus       string     `json:"dispute_status,omitempty"`
	PaidAt              *time.Time `json:"paid_at,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

func (a *API) creditsPacks(w http.ResponseWriter, r *http.Request) {
	if a.app == nil || a.app.Credits == nil {
		writeError(w, http.StatusServiceUnavailable, "payments_unavailable", "pack payments are not available")
		return
	}
	result, err := a.app.Credits.Packs(r.Context(), strings.TrimSpace(r.URL.Query().Get("market_id")))
	if err != nil {
		a.writeCreditsError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) creditsCheckout(w http.ResponseWriter, r *http.Request) {
	if a.app == nil || a.app.Credits == nil {
		writeError(w, http.StatusServiceUnavailable, "payments_unavailable", "pack payments are not available")
		return
	}
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	var req creditsCheckoutRequest
	if !a.decodeStrictJSONMax(w, r, &req, maxCreditsBodyBytes) {
		return
	}
	result, err := a.app.Credits.Checkout(r.Context(), corecredits.CheckoutInput{
		UserID: user.ID, OfferID: req.OfferID, MarketID: req.MarketID,
		IdempotencyKey: req.IdempotencyKey,
	})
	if err != nil {
		a.writeCreditsError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, creditsCheckoutResponse{
		RedirectURL: result.URL, PurchaseID: string(result.PurchaseID),
	})
}

func (a *API) creditsBalance(w http.ResponseWriter, r *http.Request) {
	user, credits := a.creditsForRequest(w, r)
	if credits == nil {
		return
	}
	balance, err := credits.Balance(r.Context(), user.ID)
	if err != nil {
		a.writeCreditsError(w, r, err)
		return
	}
	resp := creditsBalanceResponse{
		Available: balance.Available, Reserved: balance.Reserved,
		Lots: make([]creditLotView, 0, len(balance.Lots)),
	}
	for _, lot := range balance.Lots {
		view := creditLotView{
			ID: string(lot.Lot.ID), Source: string(lot.Lot.Source),
			OfferID: lot.Lot.OfferID, OfferVersion: lot.Lot.OfferVersion,
			MarketID: lot.Lot.MarketID, MarketTimezone: lot.Lot.MarketTimezone,
			CreditsGranted: lot.CreditsGranted, Available: lot.Available,
			Reserved: lot.Reserved, ExpiresAt: lot.Lot.ExpiresAt,
			State: lot.State, CreatedAt: lot.Lot.CreatedAt,
		}
		if lot.Lot.PurchaseID != nil {
			v := string(*lot.Lot.PurchaseID)
			view.PurchaseID = &v
		}
		resp.Lots = append(resp.Lots, view)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *API) creditsLedger(w http.ResponseWriter, r *http.Request) {
	user, credits := a.creditsForRequest(w, r)
	if credits == nil {
		return
	}
	limit := 0
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 {
			writeError(w, http.StatusBadRequest, "bad_request", "limit must be a positive integer")
			return
		}
		limit = parsed
	}
	entries, next, err := credits.Ledger(r.Context(), user.ID, limit, strings.TrimSpace(r.URL.Query().Get("cursor")))
	if err != nil {
		a.writeCreditsError(w, r, err)
		return
	}
	resp := creditsLedgerResponse{Entries: make([]creditLedgerView, 0, len(entries)), NextCursor: next}
	for _, entry := range entries {
		view := creditLedgerView{
			ID: string(entry.ID), LotID: string(entry.LotID), Kind: string(entry.Kind),
			Credits: entry.Credits, CreatedAt: entry.CreatedAt,
		}
		if entry.PurchaseID != nil {
			v := string(*entry.PurchaseID)
			view.PurchaseID = &v
		}
		if entry.ReservationID != nil {
			v := string(*entry.ReservationID)
			view.ReservationID = &v
		}
		if entry.RequestID != nil {
			v := string(*entry.RequestID)
			view.RequestID = &v
		}
		if entry.CallID != nil {
			v := string(*entry.CallID)
			view.CallID = &v
		}
		resp.Entries = append(resp.Entries, view)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *API) creditsPurchases(w http.ResponseWriter, r *http.Request) {
	user, credits := a.creditsForRequest(w, r)
	if credits == nil {
		return
	}
	purchases, err := credits.Purchases(r.Context(), user.ID)
	if err != nil {
		a.writeCreditsError(w, r, err)
		return
	}
	views := make([]creditPurchaseView, 0, len(purchases))
	for _, purchase := range purchases {
		views = append(views, purchaseView(purchase))
	}
	writeJSON(w, http.StatusOK, views)
}

func (a *API) creditsPurchase(w http.ResponseWriter, r *http.Request) {
	user, credits := a.creditsForRequest(w, r)
	if credits == nil {
		return
	}
	purchase, err := credits.Purchase(r.Context(), user.ID, domain.PurchaseID(strings.TrimSpace(r.PathValue("id"))))
	if err != nil {
		a.writeCreditsError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, purchaseView(purchase))
}

func (a *API) creditsForRequest(w http.ResponseWriter, r *http.Request) (domain.User, *corecredits.Service) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return domain.User{}, nil
	}
	if a.app == nil || a.app.Credits == nil {
		writeError(w, http.StatusServiceUnavailable, "payments_unavailable", "credits are not available")
		return domain.User{}, nil
	}
	return user, a.app.Credits
}

func purchaseView(p domain.Purchase) creditPurchaseView {
	return creditPurchaseView{
		ID: string(p.ID), Status: string(p.Status), OfferID: p.OfferID,
		OfferVersion: p.OfferVersion, MarketID: p.MarketID, MarketTimezone: p.MarketTimezone,
		Credits: p.Credits, ValidityMonths: p.ValidityMonths, PriceMinor: p.PriceMinor,
		Currency: p.Currency, TaxTreatment: string(p.TaxTreatment),
		AmountSubtotalMinor: p.AmountSubtotalMinor, AmountTaxMinor: p.AmountTaxMinor,
		AmountTotalMinor: p.AmountTotalMinor, RefundedAmountMinor: p.RefundedAmountMinor,
		ReceiptURL: p.StripeReceiptURL, InvoiceURL: p.StripeInvoiceURL, DisputeStatus: p.StripeDisputeStatus,
		PaidAt: p.PaidAt, CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}

func (a *API) writeCreditsError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, catalogue.ErrMarketUnavailable):
		writeError(w, http.StatusNotFound, "market_unavailable", "this market is not available")
	case errors.Is(err, ports.ErrPaymentsUnavailable):
		writeError(w, http.StatusServiceUnavailable, "payments_unavailable", "pack payments are not available")
	case errors.Is(err, ports.ErrNotPurchasable):
		writeError(w, http.StatusConflict, "not_purchasable", "this pack is not purchasable")
	case errors.Is(err, ports.ErrConflict):
		writeError(w, http.StatusConflict, "idempotency_conflict", "idempotency key was reused with a different pack")
	case errors.Is(err, ports.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
	case errors.Is(err, ports.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "bad_request", "invalid request")
	case errors.Is(err, ports.ErrAccountRestricted):
		writeError(w, http.StatusForbidden, "account_restricted", "this account is restricted for new checkouts")
	case errors.Is(err, ports.ErrInsufficientCredits):
		writeError(w, http.StatusConflict, "insufficient_credits", "no eligible credit is available")
	case errors.Is(err, ports.ErrReservationState):
		writeError(w, http.StatusConflict, "reservation_state_conflict", "the reservation is not in the required state")
	case errors.Is(err, ports.ErrLotNotActive):
		writeError(w, http.StatusConflict, "lot_not_active", "the credit lot is not active")
	default:
		if a.log != nil {
			a.log.Error("credits request failed",
				"method", r.Method, "path", r.URL.Path,
				"request_id", requestIDFrom(r.Context()))
		}
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

// creditsWebhook is the separate signed pack endpoint. It is mounted only when pack
// checkout is in an active test or live mode; it never touches Order/payment state.
func (a *API) creditsWebhook(w http.ResponseWriter, r *http.Request) {
	if a.app == nil || a.app.Credits == nil || !a.app.Credits.Mode.CheckoutEnabled() || a.app.PackPayments == nil {
		writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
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
	if err := a.app.Credits.HandleWebhook(r.Context(), body, r.Header.Get("Stripe-Signature")); err != nil {
		if errors.Is(err, corecredits.ErrWebhookRejected) {
			if a.log != nil {
				a.log.Warn("credits webhook rejected", "request_id", requestIDFrom(r.Context()))
			}
			writeError(w, http.StatusBadRequest, "bad_request", "invalid webhook signature")
			return
		}
		if errors.Is(err, ports.ErrPaymentsUnavailable) {
			writeError(w, http.StatusServiceUnavailable, "payments_unavailable", "pack payments are not available")
			return
		}
		if a.log != nil {
			a.log.Error("credits webhook failed", "request_id", requestIDFrom(r.Context()))
		}
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
		return
	}
	w.WriteHeader(http.StatusOK)
}
