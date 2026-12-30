package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	coreadmin "github.com/artemidius/insteadly/internal/core/admin"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// adminDisplayedCredits is the read-only balance projection for an admin. It lives in
// the HTTP read model only: reserved held lots and every real credit path keep the ledger.
const adminDisplayedCredits = 1000

type adminUsersResponse struct {
	Users      []domain.AdminUserSummary `json:"users"`
	NextCursor string                    `json:"next_cursor"`
}

type adminMutationResponse struct {
	Status string `json:"status"`
}

// requireAdminSession composes the account middleware with the admin re-check. Off and
// cookie modes fail closed exactly like the other account routes.
func (a *API) requireAdminSession(next http.HandlerFunc) http.HandlerFunc {
	return a.requireAccountSession(a.requireAdmin(next))
}

// requireAdmin re-checks the user loaded by requireAccountSession on every request, so a
// demotion or suspension takes effect on the next request even if the SPA still shows
// the old menu.
func (a *API) requireAdmin(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := currentUser(r)
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
			return
		}
		if user.Role.Normalized() != domain.UserRoleAdmin || user.Suspended() ||
			user.Status == domain.UserDeletionRequested {
			writeError(w, http.StatusForbidden, "admin_required", "admin access is required")
			return
		}
		next(w, r)
	}
}

func (a *API) adminUsers(w http.ResponseWriter, r *http.Request) {
	service := a.adminService(w)
	if service == nil {
		return
	}
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			writeError(w, http.StatusBadRequest, "bad_request", "limit must be between 1 and 100")
			return
		}
		limit = parsed
	}
	users, next, err := service.ListUsers(r.Context(), user.ID, limit, strings.TrimSpace(r.URL.Query().Get("cursor")))
	if err != nil {
		a.writeAdminError(w, r, err)
		return
	}
	if users == nil {
		users = []domain.AdminUserSummary{}
	}
	writeJSON(w, http.StatusOK, adminUsersResponse{Users: users, NextCursor: next})
}

func (a *API) adminPromote(w http.ResponseWriter, r *http.Request) {
	a.adminMutate(w, r, func(userID, targetID domain.UserID) error {
		return a.app.Admin.Promote(r.Context(), userID, targetID)
	})
}

func (a *API) adminDemote(w http.ResponseWriter, r *http.Request) {
	a.adminMutate(w, r, func(userID, targetID domain.UserID) error {
		return a.app.Admin.Demote(r.Context(), userID, targetID)
	})
}

func (a *API) adminSuspend(w http.ResponseWriter, r *http.Request) {
	a.adminMutate(w, r, func(userID, targetID domain.UserID) error {
		return a.app.Admin.Suspend(r.Context(), userID, targetID)
	})
}

func (a *API) adminUnsuspend(w http.ResponseWriter, r *http.Request) {
	a.adminMutate(w, r, func(userID, targetID domain.UserID) error {
		return a.app.Admin.Unsuspend(r.Context(), userID, targetID)
	})
}

func (a *API) adminMutate(w http.ResponseWriter, r *http.Request, action func(domain.UserID, domain.UserID) error) {
	if a.adminService(w) == nil {
		return
	}
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	targetID := strings.TrimSpace(r.PathValue("id"))
	if targetID == "" {
		writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
		return
	}
	if err := action(user.ID, domain.UserID(targetID)); err != nil {
		a.writeAdminError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, adminMutationResponse{Status: "ok"})
}

func (a *API) adminService(w http.ResponseWriter) *coreadmin.Service {
	if a.app == nil || a.app.Admin == nil {
		writeError(w, http.StatusNotImplemented, "not_implemented", "admin is not configured")
		return nil
	}
	return a.app.Admin
}

func (a *API) writeAdminError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ports.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
	case errors.Is(err, ports.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "bad_request", "invalid admin request")
	case errors.Is(err, ports.ErrAdminForbidden), errors.Is(err, ports.ErrAccountSuspended):
		writeError(w, http.StatusForbidden, "admin_required", "admin access is required")
	case errors.Is(err, ports.ErrSelfAction):
		writeError(w, http.StatusConflict, "self_action", "the signed-in admin cannot change their own role or suspension")
	case errors.Is(err, ports.ErrLastAdmin):
		writeError(w, http.StatusConflict, "last_admin", "the last eligible admin cannot be removed or suspended")
	default:
		a.writeStoreError(w, r, err)
	}
}
