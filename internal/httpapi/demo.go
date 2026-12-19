package httpapi

import (
	"errors"
	"net/http"

	"github.com/artemidius/insteadly/internal/app"
)

// demoSeed creates the owner-scoped first-run demo dataset through the real services.
// The route is registered only in demo.mode=mock and requires the account session plus
// the same verified-phone gate as call-card operations. Body and client ids/amounts are
// ignored; the seeder derives everything server-side.
func (a *API) demoSeed(w http.ResponseWriter, r *http.Request) {
	if a.app == nil || a.app.DemoSeeder == nil || a.cfg.Demo.Mode != "mock" {
		writeError(w, http.StatusNotFound, "not_found", "demo mode is not enabled")
		return
	}
	user, ok := currentUser(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "a valid session is required")
		return
	}
	result, err := a.app.DemoSeeder.Seed(r.Context(), user.ID)
	if err != nil {
		if errors.Is(err, app.ErrDemoSeedUnavailable) {
			writeError(w, http.StatusNotFound, "not_found", "demo mode is not enabled")
			return
		}
		a.log.Warn("demo seed failed", "error_class", "demo_seed_failed")
		writeError(w, http.StatusServiceUnavailable, "demo_seed_failed", "the demo data could not be prepared; try again")
		return
	}
	writeJSON(w, http.StatusOK, result)
}
