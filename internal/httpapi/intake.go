package httpapi

import (
	"net/http"

	"github.com/artemidius/insteadly/internal/core/domain"
)

type assistantDraftRequest struct {
	Locale   string         `json:"locale"`
	MarketID string         `json:"market_id"`
	Message  string         `json:"message"`
	Draft    CallCardFields `json:"draft"`
}

type assistantDraftResponse struct {
	Draft             CallCardFields          `json:"draft"`
	FollowUpQuestions []string                `json:"follow_up_questions"`
	Safety            domain.SafetyAssessment `json:"safety"`
}

// assistantDraft returns a validated proposal only. It never persists, confirms or
// submits a card, and it never selects a practice. The provider is off by default; the
// test-only fake/loopback fixtures are compile-time composition, never env-selected.
func (a *API) assistantDraft(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	if a.app == nil || a.app.Assistant == nil {
		writeError(w, http.StatusServiceUnavailable, "assistant_unavailable", "the assistant is not available")
		return
	}
	var req assistantDraftRequest
	if !a.decodeStrictJSONMax(w, r, &req, maxAssistantBodyBytes) {
		return
	}
	input := domain.IntakeDraftInput{
		Locale:   req.Locale,
		MarketID: req.MarketID,
		Message:  req.Message,
		Draft:    req.Draft.toDomain(),
	}
	proposal, err := a.app.Assistant.Draft(r.Context(), user.ID, input)
	if err != nil {
		a.writeCallCardError(w, r, err)
		return
	}
	draft := cardFieldsFromDomain(proposal.Draft)
	draft.MarketID = req.MarketID
	draft.Locale = req.Locale
	followUps := proposal.FollowUpQuestions
	if followUps == nil {
		followUps = []string{}
	}
	writeJSON(w, http.StatusOK, assistantDraftResponse{
		Draft:             draft,
		FollowUpQuestions: followUps,
		Safety:            proposal.Safety,
	})
}
