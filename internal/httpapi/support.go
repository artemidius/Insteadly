package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/support"
)

const maxSupportRequestBodyBytes = 8 << 10

func noSniffNoStore(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next(w, r)
	}
}

func (a *API) supportReady(w http.ResponseWriter) bool {
	if a.app == nil || a.app.Support == nil {
		writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
		return false
	}
	return true
}

func (a *API) supportActor(w http.ResponseWriter, r *http.Request) (domain.UserID, bool) {
	if !a.supportReady(w) {
		return "", false
	}
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return "", false
	}
	return user.ID, true
}

func (a *API) writeSupportError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, support.ErrDenied), errors.Is(err, support.ErrUnavailable), errors.Is(err, ports.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
	case errors.Is(err, ports.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "bad_request", "invalid input")
	case errors.Is(err, ports.ErrConflict):
		writeError(w, http.StatusConflict, "support_conflict", "the support request state does not allow this action")
	default:
		// Audit/storage failures fail closed: no content is returned. Log only a safe
		// class and the request path; never operator-supplied reasons or content.
		a.log.Error("support request failed", "error_class", "support_error", "method", r.Method, "path", r.URL.Path, "request_id", requestIDFrom(r.Context()))
		writeError(w, http.StatusServiceUnavailable, "support_unavailable", "support is not available")
	}
}

type supportGrantView struct {
	ID          string     `json:"id"`
	SubjectType string     `json:"subject_type"`
	SubjectID   string     `json:"subject_id"`
	Scope       string     `json:"scope"`
	TicketRef   string     `json:"ticket_ref"`
	Reason      string     `json:"reason"`
	CreatedAt   time.Time  `json:"created_at"`
	ExpiresAt   time.Time  `json:"expires_at"`
	RevokedAt   *time.Time `json:"revoked_at,omitempty"`
	RevokedBy   string     `json:"revoked_by,omitempty"`
}

func supportGrantProjection(grants []domain.SupportGrant) []supportGrantView {
	out := make([]supportGrantView, 0, len(grants))
	for _, g := range grants {
		out = append(out, supportGrantView{
			ID: g.ID, SubjectType: g.SubjectType, SubjectID: g.SubjectID, Scope: g.Scope,
			CreatedAt: g.CreatedAt, ExpiresAt: g.ExpiresAt, RevokedAt: g.RevokedAt,
		})
	}
	return out
}

func (a *API) supportMe(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.supportActor(w, r)
	if !ok {
		return
	}
	me, err := a.app.Support.Me(r.Context(), actor)
	if err != nil {
		a.writeSupportError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"role": me.Role, "grants": supportGrantProjection(me.Grants)})
}

func (a *API) supportGrants(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.supportActor(w, r)
	if !ok {
		return
	}
	grants, err := a.app.Support.Grants(r.Context(), actor)
	if err != nil {
		a.writeSupportError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"grants": supportGrantProjection(grants)})
}

func (a *API) supportCallRequest(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.supportActor(w, r)
	if !ok {
		return
	}
	view, err := a.app.Support.CallRequestView(r.Context(), actor, strings.TrimSpace(r.PathValue("id")))
	if err != nil {
		a.writeSupportError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (a *API) supportCallRequestTranscript(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.supportActor(w, r)
	if !ok {
		return
	}
	segments, err := a.app.Support.CallRequestTranscript(r.Context(), actor, strings.TrimSpace(r.PathValue("id")))
	if err != nil {
		a.writeSupportError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"segments": segments})
}

func (a *API) supportPurchase(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.supportActor(w, r)
	if !ok {
		return
	}
	view, err := a.app.Support.PurchaseView(r.Context(), actor, strings.TrimSpace(r.PathValue("id")))
	if err != nil {
		a.writeSupportError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (a *API) supportCreditLot(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.supportActor(w, r)
	if !ok {
		return
	}
	lot, ledger, err := a.app.Support.CreditLotView(r.Context(), actor, strings.TrimSpace(r.PathValue("id")))
	if err != nil {
		a.writeSupportError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lot": lot, "ledger": ledger})
}

// supportPageLimit parses the bounded support list limit (1..100, default 50).
func (a *API) supportPageLimit(w http.ResponseWriter, r *http.Request) (int, bool) {
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 || n > 100 {
			writeError(w, http.StatusBadRequest, "bad_request", "limit must be between 1 and 100")
			return 0, false
		}
		limit = n
	}
	return limit, true
}

func (a *API) supportAudit(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.supportActor(w, r)
	if !ok {
		return
	}
	limit, ok := a.supportPageLimit(w, r)
	if !ok {
		return
	}
	events, next, err := a.app.Support.Audit(r.Context(), actor, limit, strings.TrimSpace(r.URL.Query().Get("cursor")))
	if err != nil {
		a.writeSupportError(w, r, err)
		return
	}
	views := make([]map[string]any, 0, len(events))
	for _, event := range events {
		views = append(views, map[string]any{
			"id": event.ID, "occurred_at": event.OccurredAt, "actor_kind": event.ActorKind,
			"actor_role": event.ActorRole, "action": event.Action, "subject_type": event.SubjectType,
			"subject_id": event.SubjectID, "grant_id": event.GrantID, "request_id": event.RequestID,
			"outcome": event.Outcome, "reason_code": event.ReasonCode, "metadata": event.Metadata,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": views, "next_cursor": next})
}

type supportRequestSubmitRequest struct {
	Category       string `json:"category"`
	Message        string `json:"message"`
	IdempotencyKey string `json:"idempotency_key"`
}

func (a *API) supportRequestSubmit(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.supportActor(w, r)
	if !ok {
		return
	}
	var body supportRequestSubmitRequest
	if !a.decodeStrictJSONMax(w, r, &body, maxSupportRequestBodyBytes) {
		return
	}
	view, duplicate, err := a.app.Support.SubmitRequest(r.Context(), support.RequestInput{
		UserID: actor, Category: strings.TrimSpace(body.Category), Message: body.Message,
		IdempotencyKey: strings.TrimSpace(body.IdempotencyKey),
	})
	if err != nil {
		a.writeSupportError(w, r, err)
		return
	}
	status := http.StatusCreated
	if duplicate {
		status = http.StatusOK
	}
	writeJSON(w, status, view)
}

func (a *API) supportRequests(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.supportActor(w, r)
	if !ok {
		return
	}
	requests, err := a.app.Support.Requests(r.Context(), actor)
	if err != nil {
		a.writeSupportError(w, r, err)
		return
	}
	body := map[string]any{"requests": requests}
	if notice := a.app.Support.IntakeNotice(); notice != nil {
		body["notice"] = notice
	}
	writeJSON(w, http.StatusOK, body)
}

func (a *API) supportQueue(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.supportActor(w, r)
	if !ok {
		return
	}
	limit, ok := a.supportPageLimit(w, r)
	if !ok {
		return
	}
	requests, next, err := a.app.Support.Queue(r.Context(), actor, limit, strings.TrimSpace(r.URL.Query().Get("cursor")))
	if err != nil {
		a.writeSupportError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": requests, "next_cursor": next})
}

func (a *API) supportQueueRequest(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.supportActor(w, r)
	if !ok {
		return
	}
	view, err := a.app.Support.QueueRequest(r.Context(), actor, strings.TrimSpace(r.PathValue("id")))
	if err != nil {
		a.writeSupportError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (a *API) supportQueueMessage(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.supportActor(w, r)
	if !ok {
		return
	}
	view, err := a.app.Support.QueueRequestMessage(r.Context(), actor, strings.TrimSpace(r.PathValue("id")))
	if err != nil {
		a.writeSupportError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

type supportRequestStatusRequest struct {
	Status     string `json:"status"`
	ReasonCode string `json:"reason_code"`
}

func (a *API) supportQueueStatus(w http.ResponseWriter, r *http.Request) {
	actor, ok := a.supportActor(w, r)
	if !ok {
		return
	}
	var body supportRequestStatusRequest
	if !a.decodeStrictJSONMax(w, r, &body, maxSupportRequestBodyBytes) {
		return
	}
	view, err := a.app.Support.UpdateRequestStatus(r.Context(), support.RequestStatusInput{
		ActorID: actor, RequestID: strings.TrimSpace(r.PathValue("id")),
		Status: strings.TrimSpace(body.Status), ReasonCode: strings.TrimSpace(body.ReasonCode),
	})
	if err != nil {
		a.writeSupportError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}
