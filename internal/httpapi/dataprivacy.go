package httpapi

import (
	"errors"
	"net/http"
	"time"

	"github.com/artemidius/insteadly/internal/core/dataprivacy"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type exportRequest struct {
	Confirm bool   `json:"confirm"`
	IDToken string `json:"id_token"`
}

// accountExport is the synchronous owner-only data export. It requires a fresh
// identity token for the same UID plus explicit confirmation, streams the versioned
// JSON attachment with no-store/nosniff and never stores a server-side content copy.
func (a *API) accountExport(w http.ResponseWriter, r *http.Request) {
	if a.app == nil || a.app.DataPrivacy == nil || a.app.Identity == nil {
		writeError(w, http.StatusServiceUnavailable, "export_unavailable", "account export is not configured")
		return
	}
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	var req exportRequest
	if !a.decodeStrictJSON(w, r, &req) {
		return
	}
	if !req.Confirm {
		writeError(w, http.StatusBadRequest, "bad_request", "export requires confirm=true")
		return
	}
	if _, err := a.app.Identity.RequireFreshIdentity(r.Context(), user.ID, req.IDToken); err != nil {
		a.writeIdentityError(w, r, err)
		return
	}
	data, _, err := a.app.DataPrivacy.Export(r.Context(), user.ID)
	if err != nil {
		switch {
		case errors.Is(err, dataprivacy.ErrExportTooLarge):
			writeError(w, http.StatusRequestEntityTooLarge, "export_too_large", "the export exceeds the safe response bound")
		case errors.Is(err, dataprivacy.ErrUnavailable):
			writeError(w, http.StatusServiceUnavailable, "export_unavailable", "account export is not configured")
		case errors.Is(err, ports.ErrAccountDeletionPending):
			writeError(w, http.StatusForbidden, "account_deletion_pending", "account deletion is pending")
		case errors.Is(err, ports.ErrNotFound):
			writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		default:
			if a.log != nil {
				a.log.Error("account export failed", "request_id", requestIDFrom(r.Context()))
			}
			writeError(w, http.StatusServiceUnavailable, "export_unavailable", "account export is temporarily unavailable")
		}
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Content-Disposition", "attachment; filename=insteadly-export-"+time.Now().UTC().Format("20060102T150405Z")+".json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
