package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/calls"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/transcript"
)

func (a *API) writeTranscriptError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, transcript.ErrUnavailable):
		writeError(w, http.StatusServiceUnavailable, "transcript_unavailable", "the transcript is not available")
	case errors.Is(err, transcript.ErrNotConsented):
		writeError(w, http.StatusForbidden, "transcript_not_consented", "transcript access requires recorded call/transcript consent")
	case errors.Is(err, ports.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
	default:
		a.writeStoreError(w, r, err)
	}
}

// getCallRequestTranscript returns the owner transcript snapshot. The route requires an
// account session and the server-verified phone; cross-user/unknown is 404.
func (a *API) getCallRequestTranscript(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	if a.app == nil || a.app.Transcript == nil {
		writeError(w, http.StatusServiceUnavailable, "transcript_unavailable", "the transcript is not available")
		return
	}
	id := domain.CallRequestID(strings.TrimSpace(r.PathValue("id")))
	snapshot, err := a.app.Transcript.Read(r.Context(), user.ID, id)
	if err != nil {
		a.writeTranscriptError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

// callRequestTranscriptEvents streams the owner transcript. Ownership, the feature gate
// and consent are checked before any stream header. Every connect/reconnect first sends
// a complete snapshot; Last-Event-ID is accepted (EventSource sends it) but advisory
// only — deltas are never replayed. Translation may update older segments, so a fresh
// snapshot on every connect is the recovery rule.
func (a *API) callRequestTranscriptEvents(w http.ResponseWriter, r *http.Request) {
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	if a.app == nil || a.app.Transcript == nil {
		writeError(w, http.StatusServiceUnavailable, "transcript_unavailable", "the transcript is not available")
		return
	}
	id := domain.CallRequestID(strings.TrimSpace(r.PathValue("id")))

	// Subscribe before the snapshot so an event published after the read is buffered
	// rather than lost. The client always merges by segment ID/seq, so an event that is
	// also present in the snapshot is harmless.
	events, unsubscribe, serr := a.app.Transcript.Subscribe(r.Context())
	if serr != nil {
		a.writeTranscriptError(w, r, serr)
		return
	}
	defer unsubscribe()

	snapshot, err := a.app.Transcript.Read(r.Context(), user.ID, id)
	if err != nil {
		a.writeTranscriptError(w, r, err)
		return
	}

	var (
		statusCh <-chan calls.RequestEvent
		unsubAll func()
	)
	if a.app.Calls != nil && a.app.Calls.Events != nil {
		if subscribed, unsubscribeCalls, serr := a.app.Calls.Events.Subscribe(r.Context()); serr == nil {
			statusCh, unsubAll = subscribed, unsubscribeCalls
			defer unsubAll()
		}
	}
	terminal, err := a.requestTerminal(r.Context(), user.ID, id)
	if err != nil {
		a.writeTranscriptError(w, r, err)
		return
	}

	header := w.Header()
	header.Set("Content-Type", "text/event-stream")
	header.Set("Cache-Control", "no-store")
	header.Set("Connection", "keep-alive")
	header.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	rc := http.NewResponseController(w)
	if _, err := fmt.Fprintf(w, "retry: %d\n\n", sseRetryMS); err != nil {
		return
	}
	if err := writeSSE(w, rc, "snapshot", snapshot); err != nil {
		return
	}
	if terminal {
		if err := writeSSE(w, rc, "end", map[string]string{"request_id": string(id)}); err != nil {
			return
		}
		_ = rc.Flush()
		return
	}

	heartbeat := a.heartbeat
	if heartbeat <= 0 {
		heartbeat = sseHeartbeat
	}
	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()

	for {
		select {
		case <-r.Context().Done():
			return
		case ev, open := <-events:
			if !open {
				_ = writeSSE(w, rc, "error", map[string]string{"code": "overrun"})
				return
			}
			if ev.RequestID != id || ev.UserID != user.ID {
				continue
			}
			var werr error
			switch ev.Kind {
			case transcript.EventSegment:
				werr = writeSSEWithID(w, rc, "segment", ev.Segment.Seq, ev.Segment)
			case transcript.EventTranslation:
				werr = writeSSEWithID(w, rc, "translation", ev.Translation.Seq, ev.Translation)
			}
			if werr != nil {
				return
			}
		case ev, open := <-statusCh:
			if !open {
				_ = writeSSE(w, rc, "error", map[string]string{"code": "overrun"})
				return
			}
			if ev.RequestID != id || ev.UserID != user.ID {
				continue
			}
			done, derr := a.requestTerminal(r.Context(), user.ID, id)
			if derr != nil {
				continue
			}
			if done {
				if err := writeSSE(w, rc, "end", map[string]string{"request_id": string(id)}); err != nil {
					return
				}
				_ = rc.Flush()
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

func (a *API) requestTerminal(ctx context.Context, userID domain.UserID, id domain.CallRequestID) (bool, error) {
	if a.app == nil || a.app.Calls == nil {
		return false, nil
	}
	detail, err := a.app.Calls.GetRequestDetail(ctx, userID, id)
	if err != nil {
		return false, err
	}
	switch detail.Request.Status {
	case domain.RequestCompleted, domain.RequestCancelled:
		return true, nil
	default:
		return false, nil
	}
}

// writeSSEWithID frames one event with an advisory sequence id and flushes it.
func writeSSEWithID(w io.Writer, rc *http.ResponseController, event string, id int64, data any) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", id, event, payload); err != nil {
		return err
	}
	return rc.Flush()
}
