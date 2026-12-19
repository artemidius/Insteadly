package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/artemidius/insteadly/internal/core/catalogue"
	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const (
	maxDirectorySearchBytes = 8 << 10
	maxCallCardBodyBytes    = 32 << 10
	maxAssistantBodyBytes   = 16 << 10
	maxConfirmBodyBytes     = 16 << 10
)

type directorySearchRequest struct {
	MarketID      string `json:"market_id"`
	Query         string `json:"query"`
	SpecialtyCode string `json:"specialty_code"`
	City          string `json:"city"`
	District      string `json:"district"`
	Limit         *int   `json:"limit"`
	Cursor        string `json:"cursor"`
}

type directorySearchResponse struct {
	MarketID    string             `json:"market_id"`
	Practices   []domain.Practice  `json:"practices"`
	Specialties []domain.Specialty `json:"specialties"`
	NextCursor  string             `json:"next_cursor"`
}

// directorySearch is the authenticated search surface. Search text is accepted only in
// the JSON body, never in the URL, and is never logged.
func (a *API) directorySearch(w http.ResponseWriter, r *http.Request) {
	if a.app == nil || a.app.Directory == nil {
		writeError(w, http.StatusServiceUnavailable, "directory_unavailable", "directory search is not available")
		return
	}
	var req directorySearchRequest
	if !a.decodeStrictJSONMax(w, r, &req, maxDirectorySearchBytes) {
		return
	}
	q := directoryQueryFrom(req)
	page, err := a.app.Directory.Search(r.Context(), q)
	if err != nil {
		a.writeDirectoryError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, directorySearchResponse{
		MarketID:    q.MarketID,
		Practices:   page.Practices,
		Specialties: page.Specialties,
		NextCursor:  page.NextCursor,
	})
}

// directoryPractice returns one visible practice projection; unknown, unverified or
// synthetic (outside fixture composition) records are 404 not_found.
func (a *API) directoryPractice(w http.ResponseWriter, r *http.Request) {
	if a.app == nil || a.app.Directory == nil {
		writeError(w, http.StatusServiceUnavailable, "directory_unavailable", "directory search is not available")
		return
	}
	practice, err := a.app.Directory.GetPractice(r.Context(), domain.PracticeID(strings.TrimSpace(r.PathValue("id"))))
	if err != nil {
		a.writeDirectoryError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, practice)
}

func (a *API) writeDirectoryError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, directory.ErrInvalidQuery):
		writeError(w, http.StatusBadRequest, "bad_request", "invalid search parameters")
	case errors.Is(err, catalogue.ErrMarketUnavailable):
		writeError(w, http.StatusNotFound, "market_unavailable", "this market is not available")
	case errors.Is(err, ports.ErrDirectoryUnavailable):
		writeError(w, http.StatusServiceUnavailable, "directory_unavailable", "directory search is not available")
	case errors.Is(err, ports.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "requested practice was not found")
	default:
		if a.log != nil {
			a.log.Error("directory request failed",
				"method", r.Method, "path", r.URL.Path, "request_id", requestIDFrom(r.Context()))
		}
		writeError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

// decodeStrictJSONMax is the bounded strict JSON decoder for Stage 3A routes. It rejects
// non-JSON content types, unknown fields, trailing content and oversized bodies. Error
// messages never echo input values.
func (a *API) decodeStrictJSONMax(w http.ResponseWriter, r *http.Request, dst any, maxBytes int64) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusBadRequest, "bad_request", "Content-Type must be application/json")
		return false
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large", "request body is too large")
			return false
		}
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return false
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeError(w, http.StatusBadRequest, "bad_request", "invalid JSON body")
		return false
	}
	return true
}

func directoryQueryFrom(req directorySearchRequest) domain.DirectoryQuery {
	q := domain.DirectoryQuery{
		MarketID:      req.MarketID,
		Query:         req.Query,
		SpecialtyCode: req.SpecialtyCode,
		City:          req.City,
		District:      req.District,
		Cursor:        req.Cursor,
	}
	if req.Limit != nil {
		q.Limit = *req.Limit
	}
	return q
}
