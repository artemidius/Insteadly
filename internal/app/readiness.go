package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"os"
	"strings"
	"time"
)

const readinessTimeout = 3 * time.Second

// storageReadiness is the read-only store probe used by the loopback readiness check.
// The Postgres adapter also implements migrationReadiness when its schema is managed.
type storageReadiness interface {
	Ping(context.Context) error
}

type migrationReadiness interface {
	MigrationSetMatches(context.Context) error
}

type readinessResponse struct {
	Status           string            `json:"status"`
	Checks           map[string]string `json:"checks"`
	BackupAgeSeconds *int64            `json:"backup_age_seconds,omitempty"`
}

// readyz is served only on the loopback metrics listener. It reports fixed check codes
// and a backup age; it never returns row data, emails, tokens, paths or secrets.
func (a *App) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), readinessTimeout)
	defer cancel()
	now := time.Now()
	checks := map[string]string{}
	status := "ok"
	fail := func(name, code string) {
		checks[name] = code
		status = "unavailable"
	}

	switch {
	case a.readiness == nil:
		fail("storage", "unavailable")
	case a.readiness.Ping(ctx) != nil:
		fail("storage", "unavailable")
	default:
		checks["storage"] = "ok"
	}

	if a.Config.Storage.Provider == "postgres" {
		switch {
		case checks["storage"] != "ok":
			checks["migrations"] = "unchecked"
		default:
			migrations, ok := a.readiness.(migrationReadiness)
			if !ok {
				fail("migrations", "unavailable")
			} else if migrations.MigrationSetMatches(ctx) != nil {
				fail("migrations", "drift")
			} else {
				checks["migrations"] = "ok"
			}
		}
	} else {
		checks["migrations"] = "not_applicable"
	}

	var backupAge *int64
	marker := strings.TrimSpace(a.Config.Backup.MarkerFile)
	if marker == "" {
		// Green readiness must assert configured backup freshness; an unconfigured
		// backup monitor is not a ready production state.
		fail("backup", "not_configured")
	} else if ts, err := readBackupMarker(marker); err != nil {
		fail("backup", "missing")
	} else {
		age := now.Sub(ts)
		if age < 0 {
			age = 0
		}
		seconds := int64(age / time.Second)
		backupAge = &seconds
		switch {
		case a.Config.Backup.MaxAge <= 0:
			fail("backup", "unconfigured")
		case age > a.Config.Backup.MaxAge:
			fail("backup", "stale")
		default:
			checks["backup"] = "ok"
		}
	}
	a.refreshBackupMetrics(now)

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if status != "ok" {
		w.WriteHeader(http.StatusServiceUnavailable)
	} else {
		w.WriteHeader(http.StatusOK)
	}
	_ = json.NewEncoder(w).Encode(readinessResponse{
		Status:           status,
		Checks:           checks,
		BackupAgeSeconds: backupAge,
	})
}

// refreshBackupMetrics exposes the owner-supplied success marker as fixed gauges. A
// missing or unreadable marker sets the timestamp to 0 and the age to NaN.
func (a *App) refreshBackupMetrics(now time.Time) {
	if a.Metrics == nil {
		return
	}
	marker := strings.TrimSpace(a.Config.Backup.MarkerFile)
	if marker == "" {
		return
	}
	ts, err := readBackupMarker(marker)
	if err != nil {
		a.Metrics.Set("insteadly_backup_last_success_timestamp_seconds", nil, 0)
		a.Metrics.Set("insteadly_backup_age_seconds", nil, math.NaN())
		return
	}
	a.Metrics.Set("insteadly_backup_last_success_timestamp_seconds", nil, float64(ts.Unix()))
	age := now.Sub(ts).Seconds()
	if age < 0 {
		age = 0
	}
	a.Metrics.Set("insteadly_backup_age_seconds", nil, age)
}

func readBackupMarker(path string) (time.Time, error) {
	file, err := os.Open(path)
	if err != nil {
		return time.Time{}, err
	}
	defer func() { _ = file.Close() }()
	data, err := io.ReadAll(io.LimitReader(file, 64))
	if err != nil {
		return time.Time{}, err
	}
	value := strings.TrimSpace(string(data))
	if value == "" {
		return time.Time{}, errors.New("backup marker: empty")
	}
	ts, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return time.Time{}, errors.New("backup marker: malformed")
	}
	return ts.UTC(), nil
}
