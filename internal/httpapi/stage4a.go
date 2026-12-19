package httpapi

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/calls"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type callOutcomeView struct {
	Kind        string     `json:"kind"`
	FailReason  string     `json:"fail_reason,omitempty"`
	CallbackAt  *time.Time `json:"callback_at,omitempty"`
	AbortSource string     `json:"abort_source,omitempty"`
}

type callAttemptView struct {
	ID           domain.CallID            `json:"id"`
	CandidateID  string                   `json:"candidate_id"`
	PracticeID   domain.PracticeID        `json:"practice_id"`
	Number       int                      `json:"number"`
	Status       domain.CallAttemptStatus `json:"status"`
	Outcome      *callOutcomeView         `json:"outcome,omitempty"`
	Connected    bool                     `json:"connected"`
	StartedAt    *time.Time               `json:"started_at,omitempty"`
	FinishedAt   *time.Time               `json:"finished_at,omitempty"`
	DialPractice domain.Practice          `json:"dial_practice"`
}

type callRequestView struct {
	ID                  domain.CallRequestID          `json:"id"`
	CardID              domain.CallCardID             `json:"card_id"`
	MarketID            string                        `json:"market_id"`
	Locale              string                        `json:"locale"`
	Target              domain.CallCardTarget         `json:"target"`
	CallLanguage        string                        `json:"call_language"`
	ExcludedPracticeIDs []domain.PracticeID           `json:"excluded_practice_ids,omitempty"`
	Status              string                        `json:"status"`
	Outcome             *callOutcomeView              `json:"outcome,omitempty"`
	NextAttemptAt       *time.Time                    `json:"next_attempt_at,omitempty"`
	AttemptCount        int                           `json:"attempt_count"`
	BlockedReason       string                        `json:"blocked_reason,omitempty"`
	ConfirmedAt         time.Time                     `json:"confirmed_at"`
	CompletedAt         *time.Time                    `json:"completed_at,omitempty"`
	CancelRequestedAt   *time.Time                    `json:"cancel_requested_at,omitempty"`
	CancelledAt         *time.Time                    `json:"cancelled_at,omitempty"`
	CancelledBy         string                        `json:"cancelled_by,omitempty"`
	CreatedAt           time.Time                     `json:"created_at"`
	UpdatedAt           time.Time                     `json:"updated_at"`
	Candidates          []domain.CallRequestCandidate `json:"candidates,omitempty"`
	Consents            []domain.LegalAcceptance      `json:"consents,omitempty"`
	Calls               []callAttemptView             `json:"calls,omitempty"`
	Appointment         *appointmentView              `json:"appointment,omitempty"`
}

type appointmentView struct {
	ID                    domain.AppointmentID `json:"id"`
	RequestID             domain.CallRequestID `json:"request_id"`
	CandidateID           *string              `json:"candidate_id,omitempty"`
	PracticeID            domain.PracticeID    `json:"practice_id"`
	PracticeName          string               `json:"practice_name,omitempty"`
	DoctorName            string               `json:"doctor_name,omitempty"`
	StartsAt              time.Time            `json:"starts_at"`
	EndsAt                time.Time            `json:"ends_at"`
	Timezone              string               `json:"timezone"`
	ConfirmationReference string               `json:"confirmation_reference,omitempty"`
	SourceCallID          *domain.CallID       `json:"source_call_id,omitempty"`
	Status                string               `json:"status"`
	CreatedAt             time.Time            `json:"created_at"`
	UpdatedAt             time.Time            `json:"updated_at"`
}

func outcomeView(out *domain.Outcome) *callOutcomeView {
	if out == nil {
		return nil
	}
	view := &callOutcomeView{Kind: string(out.Kind), FailReason: out.FailReason, CallbackAt: out.CallbackAt}
	if out.Kind == domain.OutcomeAborted {
		view.AbortSource = safeAbortSource(out.AbortSource)
	}
	return view
}

func safeAbortSource(source domain.AbortSource) string {
	switch source {
	case domain.AbortConsumer:
		return "consumer"
	case domain.AbortFarEnd:
		return "practice"
	case domain.AbortAgent:
		return "agent"
	case domain.AbortSystem:
		return "system"
	case domain.AbortOperator:
		return "operator"
	case domain.AbortRunnerShutdown:
		return "runner_shutdown"
	case domain.AbortKillSwitch:
		return "kill_switch"
	default:
		return "unknown"
	}
}

func appointmentProjection(a *domain.Appointment) *appointmentView {
	if a == nil {
		return nil
	}
	return &appointmentView{
		ID: a.ID, RequestID: a.RequestID, CandidateID: a.CandidateID, PracticeID: a.PracticeID,
		PracticeName: a.PracticeName, DoctorName: a.DoctorName, StartsAt: a.StartsAt,
		EndsAt: a.EndsAt, Timezone: a.Timezone, ConfirmationReference: a.ConfirmationReference,
		SourceCallID: a.SourceCallID, Status: a.Status, CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
}

func callAttemptProjection(a domain.CallAttempt) callAttemptView {
	return callAttemptView{
		ID: a.ID, CandidateID: a.CandidateID, PracticeID: a.PracticeID,
		Number: a.AttemptNumber, Status: a.Status, Outcome: outcomeView(a.Outcome),
		Connected: a.ConnectedAt != nil, StartedAt: a.StartedAt, FinishedAt: a.FinishedAt,
		DialPractice: a.DialPractice,
	}
}

func callRequestProjection(detail calls.RequestDetail) callRequestView {
	req := detail.Request
	out := callRequestView{
		ID: req.ID, CardID: req.CardID, MarketID: req.MarketID, Locale: req.Locale,
		Target: req.Target, CallLanguage: req.CallLanguage,
		ExcludedPracticeIDs: req.ExcludedPracticeIDs, Status: req.Status,
		Outcome: outcomeView(req.Outcome), NextAttemptAt: req.NextAttemptAt,
		AttemptCount: req.Attempts, BlockedReason: req.BlockedReason,
		ConfirmedAt: req.ConfirmedAt, CompletedAt: req.CompletedAt,
		CancelRequestedAt: req.CancelRequestedAt, CancelledAt: req.CancelledAt,
		CancelledBy: req.CancelledBy, CreatedAt: req.CreatedAt, UpdatedAt: req.UpdatedAt,
		Candidates:  append([]domain.CallRequestCandidate(nil), req.Candidates...),
		Consents:    append([]domain.LegalAcceptance(nil), req.Consents...),
		Appointment: appointmentProjection(detail.Appointment),
	}
	for _, a := range detail.Attempts {
		out.Calls = append(out.Calls, callAttemptProjection(a))
	}
	return out
}

func rawRequestProjection(req domain.CallRequest) callRequestView {
	return callRequestProjection(calls.RequestDetail{Request: req})
}

func (a *API) cancelCallRequest(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	if a.app == nil || a.app.Calls == nil {
		writeError(w, http.StatusServiceUnavailable, "calls_unavailable", "call requests are not available")
		return
	}
	var body struct{}
	if !a.decodeStrictJSONMax(w, r, &body, 1024) {
		return
	}
	id := domain.CallRequestID(strings.TrimSpace(r.PathValue("id")))
	_, outcome, err := a.app.Calls.Cancel(r.Context(), user.ID, id)
	switch {
	case err == nil:
	case errors.Is(err, calls.ErrAlreadyCompleted):
		writeError(w, http.StatusConflict, "already_completed", "a completed call request cannot be cancelled")
		return
	case errors.Is(err, ports.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
		return
	case errors.Is(err, ports.ErrNotEligible), errors.Is(err, ports.ErrConflict):
		// The state changed during several atomic retry rounds. Report the authoritative
		// terminal state; never answer 200 without a durable cancel effect.
		detail, derr := a.app.Calls.GetRequestDetail(r.Context(), user.ID, id)
		if derr != nil {
			a.writeStoreError(w, r, derr)
			return
		}
		switch detail.Request.Status {
		case domain.RequestCompleted:
			writeError(w, http.StatusConflict, "already_completed", "a completed call request cannot be cancelled")
		case domain.RequestCancelled:
			writeJSON(w, http.StatusOK, callRequestProjection(detail))
		default:
			writeError(w, http.StatusConflict, "cancel_conflict", "the call request changed while cancelling; retry")
		}
		return
	default:
		a.writeStoreError(w, r, err)
		return
	}
	detail, err := a.app.Calls.GetRequestDetail(r.Context(), user.ID, id)
	if err != nil {
		a.writeStoreError(w, r, err)
		return
	}
	status := http.StatusOK
	if outcome == calls.CancelCalling {
		status = http.StatusAccepted
	}
	writeJSON(w, status, callRequestProjection(detail))
}

// callRequestEvents streams status snapshots. It never carries transcript, captured
// health fields, phone numbers or internal attempt/credit fields.
func (a *API) callRequestEvents(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	if a.app == nil || a.app.Calls == nil {
		writeError(w, http.StatusServiceUnavailable, "calls_unavailable", "call requests are not available")
		return
	}
	id := domain.CallRequestID(strings.TrimSpace(r.PathValue("id")))
	// Authorize and snapshot before any stream headers are written.
	detail, err := a.app.Calls.GetRequestDetail(r.Context(), user.ID, id)
	if err != nil {
		a.writeStoreError(w, r, err)
		return
	}
	var (
		ch    <-chan calls.RequestEvent
		unsub func()
	)
	if a.app.Calls.Events != nil {
		if subscribed, unsubscribe, serr := a.app.Calls.Events.Subscribe(r.Context()); serr == nil {
			ch, unsub = subscribed, unsubscribe
			defer unsub()
		}
	}
	header := w.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-store")
	header.Set("Connection", "keep-alive")
	header.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	if _, err := io.WriteString(w, "retry: 3000\n\n"); err != nil {
		return
	}
	if err := writeSSE(w, rc, "request", callRequestProjection(detail)); err != nil {
		return
	}
	if ch == nil {
		return
	}
	heartbeat := a.heartbeat
	if heartbeat <= 0 {
		heartbeat = 15 * time.Second
	}
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-ch:
			if !open {
				_ = writeSSE(w, rc, "error", map[string]string{"code": "overrun"})
				return
			}
			if ev.RequestID != id || ev.UserID != user.ID {
				continue
			}
			detail, derr := a.app.Calls.GetRequestDetail(r.Context(), user.ID, id)
			if derr != nil {
				continue
			}
			if err := writeSSE(w, rc, "request", callRequestProjection(detail)); err != nil {
				return
			}
		case <-ticker.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
		}
	}
}

func (a *API) listAppointments(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	if a.app == nil || a.app.Calls == nil {
		writeError(w, http.StatusServiceUnavailable, "calls_unavailable", "appointments are not available")
		return
	}
	items, err := a.app.Calls.ListAppointments(r.Context(), user.ID)
	if err != nil {
		a.writeStoreError(w, r, err)
		return
	}
	out := make([]appointmentView, 0, len(items))
	for i := range items {
		out = append(out, *appointmentProjection(&items[i]))
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *API) getAppointment(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	if a.app == nil || a.app.Calls == nil {
		writeError(w, http.StatusServiceUnavailable, "calls_unavailable", "appointments are not available")
		return
	}
	item, err := a.app.Calls.GetAppointment(r.Context(), user.ID, domain.AppointmentID(strings.TrimSpace(r.PathValue("id"))))
	if err != nil {
		a.writeStoreError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, appointmentProjection(&item))
}
