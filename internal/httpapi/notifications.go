package httpapi

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/core/notifications"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const maxNotificationBodyBytes = 8 << 10

type notificationView struct {
	ID              string     `json:"id"`
	Kind            string     `json:"kind"`
	Outcome         string     `json:"outcome,omitempty"`
	SubjectType     string     `json:"subject_type"`
	SubjectID       string     `json:"subject_id"`
	CreditExpiresAt *time.Time `json:"credit_expires_at,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
	ReadAt          *time.Time `json:"read_at,omitempty"`
}

type notificationsResponse struct {
	Notifications []notificationView `json:"notifications"`
	NextCursor    string             `json:"next_cursor,omitempty"`
}

type notificationCategoryView struct {
	Kind           string `json:"kind"`
	Classification string `json:"classification"`
	Email          bool   `json:"email"`
	InApp          bool   `json:"in_app"`
}

type notificationPreferenceView struct {
	Locale            string                     `json:"locale"`
	CallOutcomesEmail bool                       `json:"call_outcomes_email"`
	CallOutcomesInApp bool                       `json:"call_outcomes_in_app"`
	CreditExpiryEmail bool                       `json:"credit_expiry_email"`
	CreditExpiryInApp bool                       `json:"credit_expiry_in_app"`
	EmailAvailable    bool                       `json:"email_available"`
	ReviewedLocales   []string                   `json:"reviewed_locales,omitempty"`
	Categories        []notificationCategoryView `json:"categories,omitempty"`
	UpdatedAt         *time.Time                 `json:"updated_at,omitempty"`
}

func categoryViews(categories []notifications.CategoryPreference) []notificationCategoryView {
	if len(categories) == 0 {
		return nil
	}
	out := make([]notificationCategoryView, 0, len(categories))
	for _, category := range categories {
		out = append(out, notificationCategoryView{
			Kind: category.Kind, Classification: category.Classification,
			Email: category.Email, InApp: category.InApp,
		})
	}
	return out
}

type notificationCategoryUpdate struct {
	Kind           string `json:"kind"`
	Classification string `json:"classification,omitempty"`
	Email          bool   `json:"email"`
	InApp          bool   `json:"in_app"`
}

type notificationPreferenceUpdate struct {
	Locale            string                       `json:"locale"`
	CallOutcomesEmail bool                         `json:"call_outcomes_email"`
	CallOutcomesInApp bool                         `json:"call_outcomes_in_app"`
	CreditExpiryEmail bool                         `json:"credit_expiry_email"`
	CreditExpiryInApp bool                         `json:"credit_expiry_in_app"`
	Categories        []notificationCategoryUpdate `json:"categories,omitempty"`
}

func (a *API) notificationsForRequest(w http.ResponseWriter, r *http.Request) bool {
	if a.app == nil || a.app.Notifications == nil {
		writeError(w, http.StatusServiceUnavailable, "notifications_unavailable", "notifications are not available")
		return false
	}
	if _, ok := currentUser(r); !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return false
	}
	return true
}

func (a *API) listNotifications(w http.ResponseWriter, r *http.Request) {
	if !a.notificationsForRequest(w, r) {
		return
	}
	user, _ := currentUser(r)
	limit := 50
	if raw := strings.TrimSpace(r.URL.Query().Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 || n > 100 {
			writeError(w, http.StatusBadRequest, "bad_request", "limit must be between 1 and 100")
			return
		}
		limit = n
	}
	page, err := a.app.Notifications.List(r.Context(), user.ID, limit, strings.TrimSpace(r.URL.Query().Get("cursor")))
	if err != nil {
		a.writeNotificationsError(w, r, err)
		return
	}
	resp := notificationsResponse{Notifications: make([]notificationView, 0, len(page.Notifications)), NextCursor: page.NextCursor}
	for _, item := range page.Notifications {
		resp.Notifications = append(resp.Notifications, notificationView{
			ID: item.ID, Kind: string(item.Kind), Outcome: string(item.Outcome),
			SubjectType: string(item.SubjectType), SubjectID: item.SubjectID,
			CreditExpiresAt: item.CreditExpiresAt, CreatedAt: item.CreatedAt, ReadAt: item.ReadAt,
		})
	}
	writeJSON(w, http.StatusOK, resp)
}

func (a *API) markNotificationRead(w http.ResponseWriter, r *http.Request) {
	if !a.notificationsForRequest(w, r) {
		return
	}
	user, _ := currentUser(r)
	item, err := a.app.Notifications.MarkRead(r.Context(), user.ID, r.PathValue("id"))
	if err != nil {
		a.writeNotificationsError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, notificationView{
		ID: item.ID, Kind: string(item.Kind), Outcome: string(item.Outcome),
		SubjectType: string(item.SubjectType), SubjectID: item.SubjectID,
		CreditExpiresAt: item.CreditExpiresAt, CreatedAt: item.CreatedAt, ReadAt: item.ReadAt,
	})
}

func (a *API) getNotificationPreferences(w http.ResponseWriter, r *http.Request) {
	if !a.notificationsForRequest(w, r) {
		return
	}
	user, _ := currentUser(r)
	result, err := a.app.Notifications.Preferences(r.Context(), user.ID)
	if err != nil {
		a.writeNotificationsError(w, r, err)
		return
	}
	updated := result.Preference.UpdatedAt
	var updatedPtr *time.Time
	if !updated.IsZero() {
		updatedPtr = &updated
	}
	writeJSON(w, http.StatusOK, notificationPreferenceView{
		Locale:            result.Preference.Locale,
		CallOutcomesEmail: result.Preference.CallOutcomesEmail,
		CallOutcomesInApp: result.Preference.CallOutcomesInApp,
		CreditExpiryEmail: result.Preference.CreditExpiryEmail,
		CreditExpiryInApp: result.Preference.CreditExpiryInApp,
		EmailAvailable:    result.EmailAvailable, ReviewedLocales: result.ReviewedLocales,
		Categories: categoryViews(result.Categories), UpdatedAt: updatedPtr,
	})
}

func (a *API) updateNotificationPreferences(w http.ResponseWriter, r *http.Request) {
	if !a.notificationsForRequest(w, r) {
		return
	}
	user, _ := currentUser(r)
	var req notificationPreferenceUpdate
	if !a.decodeStrictJSONMax(w, r, &req, maxNotificationBodyBytes) {
		return
	}
	categories := make([]notifications.CategoryPreferenceInput, 0, len(req.Categories))
	for _, category := range req.Categories {
		categories = append(categories, notifications.CategoryPreferenceInput{
			Kind: category.Kind, Email: category.Email, InApp: category.InApp,
		})
	}
	pref, err := a.app.Notifications.SavePreference(r.Context(), user.ID, notifications.SavePreferenceInput{
		Locale: req.Locale, CallOutcomesEmail: req.CallOutcomesEmail, CallOutcomesInApp: req.CallOutcomesInApp,
		CreditExpiryEmail: req.CreditExpiryEmail, CreditExpiryInApp: req.CreditExpiryInApp,
		Categories: categories,
	})
	if err != nil {
		a.writeNotificationsError(w, r, err)
		return
	}
	result, err := a.app.Notifications.Preferences(r.Context(), user.ID)
	if err != nil {
		a.writeNotificationsError(w, r, err)
		return
	}
	updated := pref.UpdatedAt
	writeJSON(w, http.StatusOK, notificationPreferenceView{
		Locale: pref.Locale, CallOutcomesEmail: pref.CallOutcomesEmail,
		CallOutcomesInApp: pref.CallOutcomesInApp, CreditExpiryEmail: pref.CreditExpiryEmail,
		CreditExpiryInApp: pref.CreditExpiryInApp, EmailAvailable: result.EmailAvailable,
		ReviewedLocales: result.ReviewedLocales, Categories: categoryViews(result.Categories), UpdatedAt: &updated,
	})
}

func (a *API) writeNotificationsError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ports.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "requested resource was not found")
	case errors.Is(err, ports.ErrInvalidInput):
		writeError(w, http.StatusBadRequest, "bad_request", "invalid input")
	default:
		a.log.Error("notification request failed", "error_class", "store_error", "method", r.Method, "path", r.URL.Path, "request_id", requestIDFrom(r.Context()))
		writeError(w, http.StatusServiceUnavailable, "notifications_unavailable", "notifications are not available")
	}
}
