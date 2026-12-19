package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"github.com/artemidius/insteadly/internal/core/callcard"
	"github.com/artemidius/insteadly/internal/core/catalogue"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// CallCardFields is the client-editable call-card shape. It deliberately excludes every
// server-owned field (id, owner, status, revision, confirmed_at, consent, phone state).
type CallCardFields struct {
	MarketID    string               `json:"market_id"`
	Locale      string               `json:"locale"`
	Target      callCardTargetInput  `json:"target"`
	Requester   callCardRequester    `json:"requester"`
	Patient     callCardPatientInput `json:"patient"`
	Reason      string               `json:"reason"`
	Preferences callCardPreferences  `json:"preferences"`
}

type callCardTargetInput struct {
	Mode           string  `json:"mode"`
	PracticeID     *string `json:"practice_id"`
	SpecialtyCode  *string `json:"specialty_code"`
	MaxCreditSpend int     `json:"max_credit_spend"`
}

type callCardRequester struct {
	FullName     string `json:"full_name"`
	Relationship string `json:"relationship"`
}

type callCardPatientInput struct {
	FullName    string  `json:"full_name"`
	DateOfBirth *string `json:"date_of_birth"`
}

type callCardTimeWindow struct {
	Start string `json:"start"`
	End   string `json:"end"`
}

type callCardPreferences struct {
	PreferredDays        []string             `json:"preferred_days"`
	PreferredTimeWindows []callCardTimeWindow `json:"preferred_time_windows"`
	CallLanguage         string               `json:"call_language"`
	ExcludedPracticeIDs  []string             `json:"excluded_practice_ids"`
	Exclusions           string               `json:"exclusions"`
	Notes                string               `json:"notes"`
}

type callCardUpdateRequest struct {
	ExpectedRevision int `json:"expected_revision"`
	CallCardFields
}

type callCardConfirmRequest struct {
	ExpectedRevision int                 `json:"expected_revision"`
	Reviewed         bool                `json:"reviewed"`
	AuthorizedToBook bool                `json:"authorized_to_book"`
	AcceptedConsent  []legalVersionInput `json:"accepted_consent"`
}

type callCardConfirmResponse struct {
	CallRequest callRequestView `json:"call_request"`
	CallCard    domain.CallCard `json:"call_card"`
}

func (f CallCardFields) toDomain() domain.CallCard {
	card := domain.CallCard{
		MarketID: f.MarketID,
		Locale:   f.Locale,
		Target: domain.CallCardTarget{
			Mode:           domain.TargetMode(f.Target.Mode),
			SpecialtyCode:  f.Target.SpecialtyCode,
			MaxCreditSpend: f.Target.MaxCreditSpend,
		},
		Requester: domain.Requester{FullName: f.Requester.FullName, Relationship: f.Requester.Relationship},
		Patient:   domain.CallCardPatient{FullName: f.Patient.FullName, DateOfBirth: f.Patient.DateOfBirth},
		Reason:    f.Reason,
		Preferences: domain.CallCardPreferences{
			PreferredDays:        append([]string(nil), f.Preferences.PreferredDays...),
			PreferredTimeWindows: make([]domain.TimeWindow, 0, len(f.Preferences.PreferredTimeWindows)),
			CallLanguage:         f.Preferences.CallLanguage,
			Exclusions:           f.Preferences.Exclusions,
			Notes:                f.Preferences.Notes,
		},
	}
	if f.Target.PracticeID != nil && *f.Target.PracticeID != "" {
		id := domain.PracticeID(*f.Target.PracticeID)
		card.Target.PracticeID = &id
	}
	for _, w := range f.Preferences.PreferredTimeWindows {
		card.Preferences.PreferredTimeWindows = append(card.Preferences.PreferredTimeWindows,
			domain.TimeWindow{Start: w.Start, End: w.End})
	}
	for _, id := range f.Preferences.ExcludedPracticeIDs {
		if strings.TrimSpace(id) != "" {
			card.Preferences.ExcludedPracticeIDs = append(card.Preferences.ExcludedPracticeIDs, domain.PracticeID(id))
		}
	}
	return card
}

func cardFieldsFromDomain(card domain.CallCard) CallCardFields {
	f := CallCardFields{
		MarketID: card.MarketID,
		Locale:   card.Locale,
		Target: callCardTargetInput{
			Mode:           string(card.Target.Mode),
			SpecialtyCode:  card.Target.SpecialtyCode,
			MaxCreditSpend: card.Target.MaxCreditSpend,
		},
		Requester: callCardRequester{FullName: card.Requester.FullName, Relationship: card.Requester.Relationship},
		Patient:   callCardPatientInput{FullName: card.Patient.FullName, DateOfBirth: card.Patient.DateOfBirth},
		Reason:    card.Reason,
		Preferences: callCardPreferences{
			PreferredDays:       append([]string(nil), card.Preferences.PreferredDays...),
			CallLanguage:        card.Preferences.CallLanguage,
			ExcludedPracticeIDs: make([]string, 0, len(card.Preferences.ExcludedPracticeIDs)),
			Exclusions:          card.Preferences.Exclusions,
			Notes:               card.Preferences.Notes,
		},
	}
	if card.Target.PracticeID != nil {
		id := string(*card.Target.PracticeID)
		f.Target.PracticeID = &id
	}
	for _, w := range card.Preferences.PreferredTimeWindows {
		f.Preferences.PreferredTimeWindows = append(f.Preferences.PreferredTimeWindows,
			callCardTimeWindow{Start: w.Start, End: w.End})
	}
	for _, id := range card.Preferences.ExcludedPracticeIDs {
		f.Preferences.ExcludedPracticeIDs = append(f.Preferences.ExcludedPracticeIDs, string(id))
	}
	return f
}

// callCardRequirements returns the reviewed locale/spend/consent readiness projection.
// Phone is required for the call-card surface even for the read-only requirements.
func (a *API) callCardRequirements(w http.ResponseWriter, r *http.Request) {
	if a.app == nil || a.app.CallCards == nil {
		writeError(w, http.StatusServiceUnavailable, "call_cards_unavailable", "call cards are not available")
		return
	}
	req, err := a.app.CallCards.Requirements(r.Context(), strings.TrimSpace(r.URL.Query().Get("locale")))
	if err != nil {
		a.writeCallCardError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, req)
}

func (a *API) createCallCard(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	if a.app == nil || a.app.CallCards == nil {
		writeError(w, http.StatusServiceUnavailable, "call_cards_unavailable", "call cards are not available")
		return
	}
	var req CallCardFields
	if !a.decodeStrictJSONMax(w, r, &req, maxCallCardBodyBytes) {
		return
	}
	card, err := a.app.CallCards.Create(r.Context(), user.ID, req.toDomain())
	if err != nil {
		a.writeCallCardError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, card)
}

func (a *API) listCallCards(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	if a.app == nil || a.app.CallCards == nil {
		writeError(w, http.StatusServiceUnavailable, "call_cards_unavailable", "call cards are not available")
		return
	}
	cards, err := a.app.CallCards.List(r.Context(), user.ID)
	if err != nil {
		a.writeCallCardError(w, r, err)
		return
	}
	if cards == nil {
		cards = []domain.CallCard{}
	}
	writeJSON(w, http.StatusOK, cards)
}

func (a *API) getCallCard(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	if a.app == nil || a.app.CallCards == nil {
		writeError(w, http.StatusServiceUnavailable, "call_cards_unavailable", "call cards are not available")
		return
	}
	card, err := a.app.CallCards.Get(r.Context(), user.ID, domain.CallCardID(strings.TrimSpace(r.PathValue("id"))))
	if err != nil {
		a.writeCallCardError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, card)
}

func (a *API) updateCallCard(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	if a.app == nil || a.app.CallCards == nil {
		writeError(w, http.StatusServiceUnavailable, "call_cards_unavailable", "call cards are not available")
		return
	}
	var req callCardUpdateRequest
	if !a.decodeStrictJSONMax(w, r, &req, maxCallCardBodyBytes) {
		return
	}
	card, err := a.app.CallCards.Update(r.Context(), user.ID,
		domain.CallCardID(strings.TrimSpace(r.PathValue("id"))), req.ExpectedRevision, req.toDomain())
	if err != nil {
		a.writeCallCardError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, card)
}

func (a *API) confirmCallCard(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	if a.app == nil || a.app.CallCards == nil {
		writeError(w, http.StatusServiceUnavailable, "call_cards_unavailable", "call cards are not available")
		return
	}
	var req callCardConfirmRequest
	if !a.decodeStrictJSONMax(w, r, &req, maxConfirmBodyBytes) {
		return
	}
	accepted := make([]domain.LegalAcceptance, 0, len(req.AcceptedConsent))
	for _, entry := range req.AcceptedConsent {
		accepted = append(accepted, domain.LegalAcceptance{DocumentID: entry.DocumentID, Version: entry.Version})
	}
	request, card, err := a.app.CallCards.Confirm(r.Context(), user.ID,
		domain.CallCardID(strings.TrimSpace(r.PathValue("id"))), req.ExpectedRevision,
		req.Reviewed, req.AuthorizedToBook, accepted, a.now())
	if err != nil {
		a.writeCallCardError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, callCardConfirmResponse{CallRequest: rawRequestProjection(request), CallCard: card})
}

// listCallRequests and getCallRequest expose only confirmed owner requests. No credits,
// calls or appointments are implied by these read-only endpoints.
func (a *API) listCallRequests(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	if a.app == nil || a.app.CallCards == nil {
		writeError(w, http.StatusServiceUnavailable, "call_cards_unavailable", "call cards are not available")
		return
	}
	var out []callRequestView
	if a.app.Calls != nil {
		details, err := a.app.Calls.ListRequestDetails(r.Context(), user.ID)
		if err != nil {
			a.writeStoreError(w, r, err)
			return
		}
		for _, detail := range details {
			out = append(out, callRequestProjection(detail))
		}
	} else {
		requests, err := a.app.CallCards.ListRequests(r.Context(), user.ID)
		if err != nil {
			a.writeCallCardError(w, r, err)
			return
		}
		for _, req := range requests {
			out = append(out, rawRequestProjection(req))
		}
	}
	if out == nil {
		out = []callRequestView{}
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) getCallRequest(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	if a.app == nil || a.app.CallCards == nil {
		writeError(w, http.StatusServiceUnavailable, "call_cards_unavailable", "call cards are not available")
		return
	}
	var out callRequestView
	if a.app.Calls != nil {
		detail, err := a.app.Calls.GetRequestDetail(r.Context(), user.ID,
			domain.CallRequestID(strings.TrimSpace(r.PathValue("id"))))
		if err != nil {
			a.writeStoreError(w, r, err)
			return
		}
		out = callRequestProjection(detail)
	} else {
		request, err := a.app.CallCards.GetRequest(r.Context(), user.ID,
			domain.CallRequestID(strings.TrimSpace(r.PathValue("id"))))
		if err != nil {
			a.writeCallCardError(w, r, err)
			return
		}
		out = rawRequestProjection(request)
	}
	writeJSON(w, http.StatusOK, out)
}

// writeCallCardError maps 3A sentinels onto stable codes and never logs field values.
func (a *API) writeCallCardError(w http.ResponseWriter, r *http.Request, err error) {
	var fieldErr *callcard.FieldError
	switch {
	case errors.As(err, &fieldErr):
		writeError(w, http.StatusBadRequest, "invalid_card", fieldErr.Error())
	case errors.Is(err, ports.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
	case errors.Is(err, ports.ErrCardChanged):
		writeError(w, http.StatusConflict, "card_changed", "the call card changed; review the current revision")
	case errors.Is(err, ports.ErrCardConfirmed):
		writeError(w, http.StatusConflict, "card_confirmed", "a confirmed call card cannot be changed")
	case errors.Is(err, ports.ErrConsentRequired):
		writeError(w, http.StatusConflict, "consent_required", "explicit review, authorization and current consent are required")
	case errors.Is(err, ports.ErrLegalUnavailable):
		writeError(w, http.StatusServiceUnavailable, "legal_unavailable", "call consent documents are not available")
	case errors.Is(err, ports.ErrRateLimited):
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many requests; try again later")
	case errors.Is(err, ports.ErrAssistantUnavailable):
		writeError(w, http.StatusServiceUnavailable, "assistant_unavailable", "the assistant is not available")
	case errors.Is(err, ports.ErrAssistantInvalidResponse):
		writeError(w, http.StatusBadGateway, "assistant_invalid_response", "the assistant returned an unusable response")
	case errors.Is(err, ports.ErrDirectoryUnavailable):
		writeError(w, http.StatusServiceUnavailable, "directory_unavailable", "directory search is not available")
	case errors.Is(err, catalogue.ErrMarketUnavailable):
		writeError(w, http.StatusBadRequest, "invalid_card", "invalid field: market_id")
	case errors.Is(err, ports.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "bad_request", "invalid input")
	default:
		if a.log != nil {
			a.log.Error("call-card request failed",
				"method", r.Method, "path", r.URL.Path, "request_id", requestIDFrom(r.Context()))
		}
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}
