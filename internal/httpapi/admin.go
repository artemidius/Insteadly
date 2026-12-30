package httpapi

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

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

type adminPromoCodeResponse struct {
	ID              string    `json:"id"`
	Code            string    `json:"code"`
	Points          int       `json:"points"`
	ActivateBefore  string    `json:"activate_before"`
	ActivationLimit int       `json:"activation_limit"`
	ActivationsUsed int       `json:"activations_used"`
	CreatedAt       time.Time `json:"created_at"`
}

type adminPromotionsResponse struct {
	PromoCodes []adminPromoCodeResponse `json:"promo_codes"`
	NextCursor string                   `json:"next_cursor"`
}

const maxAdminPromoBodyBytes = 4 << 10

// adminPromoCodeCreateRequest deliberately has no code/id/creator/used fields. Unknown
// fields are rejected by the strict decoder, and an explicit null activation_limit is
// invalid rather than the omitted default.
type adminPromoCodeCreateRequest struct {
	Points          *int            `json:"points"`
	ActivateBefore  *string         `json:"activate_before"`
	ActivationLimit optionalJSONInt `json:"activation_limit"`
}

type optionalJSONInt struct {
	Set   bool
	Value int
}

func (o *optionalJSONInt) UnmarshalJSON(data []byte) error {
	o.Set = true
	if string(data) == "null" {
		return errors.New("null is not a positive integer")
	}
	var value int
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	o.Value = value
	return nil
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

func (a *API) adminPromotions(w http.ResponseWriter, r *http.Request) {
	service := a.adminService(w)
	if service == nil {
		return
	}
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	limit := 25
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 100 {
			writeError(w, http.StatusBadRequest, "bad_request", "limit must be between 1 and 100")
			return
		}
		limit = parsed
	}
	promos, next, err := service.ListPromoCodes(r.Context(), user.ID, limit, strings.TrimSpace(r.URL.Query().Get("cursor")))
	if err != nil {
		a.writeAdminError(w, r, err)
		return
	}
	views := make([]adminPromoCodeResponse, 0, len(promos))
	for _, promo := range promos {
		views = append(views, promoCodeView(promo))
	}
	writeJSON(w, http.StatusOK, adminPromotionsResponse{PromoCodes: views, NextCursor: next})
}

func (a *API) adminCreatePromoCode(w http.ResponseWriter, r *http.Request) {
	service := a.adminService(w)
	if service == nil {
		return
	}
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	var req adminPromoCodeCreateRequest
	if !a.decodeStrictJSONMax(w, r, &req, maxAdminPromoBodyBytes) {
		return
	}
	if req.Points == nil || req.ActivateBefore == nil {
		writeError(w, http.StatusBadRequest, "bad_request", "points and activate_before are required")
		return
	}
	input := coreadmin.CreatePromoInput{Points: *req.Points, ActivateBefore: *req.ActivateBefore}
	if req.ActivationLimit.Set {
		value := req.ActivationLimit.Value
		input.ActivationLimit = &value
	}
	promo, err := service.CreatePromoCode(r.Context(), user.ID, input)
	if err != nil {
		a.writeAdminError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, promoCodeView(promo))
}

func promoCodeView(promo domain.PromoCode) adminPromoCodeResponse {
	return adminPromoCodeResponse{
		ID:              promo.ID,
		Code:            promo.Code,
		Points:          promo.Points,
		ActivateBefore:  domain.FormatPromoActivateBefore(promo.ActivateBefore),
		ActivationLimit: promo.ActivationLimit,
		ActivationsUsed: promo.ActivationsUsed,
		CreatedAt:       promo.CreatedAt.UTC(),
	}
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
