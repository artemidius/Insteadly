package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/config"
)

func writeBackupMarkerFile(t *testing.T, path string, at time.Time) {
	t.Helper()
	if err := os.WriteFile(path, []byte(at.UTC().Format(time.RFC3339)+"\n"), 0o644); err != nil {
		t.Fatalf("write backup marker: %v", err)
	}
}

func startMetricsApp(t *testing.T, cfg config.Config) *App {
	t.Helper()
	a, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	a.Start(ctx)
	if a.MetricsAddr == "" {
		t.Fatal("metrics listener did not start")
	}
	t.Cleanup(func() {
		closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer closeCancel()
		_ = a.Close(closeCtx)
		_ = a.CloseStorage()
	})
	return a
}

func getReadiness(t *testing.T, url string) (int, readinessResponse) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatalf("GET %s: %v", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	var body readinessResponse
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode readiness: %v", err)
	}
	return resp.StatusCode, body
}

func TestStage7EReadyzReportsLocalStoreAndBackupAge(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "backup.marker")
	writeBackupMarkerFile(t, marker, time.Now().Add(-30*time.Minute))
	cfg := testConfig(t)
	cfg.Metrics = config.Metrics{Enabled: true, Addr: "127.0.0.1:0"}
	cfg.Backup = config.Backup{MarkerFile: marker, MaxAge: 2 * time.Hour}
	a := startMetricsApp(t, cfg)

	status, body := getReadiness(t, "http://"+a.MetricsAddr+"/readyz")
	if status != http.StatusOK || body.Status != "ok" {
		t.Fatalf("readyz = %d %+v", status, body)
	}
	wantChecks := map[string]string{"storage": "ok", "migrations": "not_applicable", "backup": "ok"}
	for name, want := range wantChecks {
		if body.Checks[name] != want {
			t.Errorf("readyz check %s = %q, want %q", name, body.Checks[name], want)
		}
	}
	if body.BackupAgeSeconds == nil || *body.BackupAgeSeconds < 1790 || *body.BackupAgeSeconds > 1810 {
		t.Fatalf("backup age = %v", body.BackupAgeSeconds)
	}

	metricsResp, err := http.Get("http://" + a.MetricsAddr + "/metrics")
	if err != nil {
		t.Fatalf("GET metrics: %v", err)
	}
	metricsBody, err := io.ReadAll(metricsResp.Body)
	_ = metricsResp.Body.Close()
	if err != nil {
		t.Fatalf("read metrics: %v", err)
	}
	rendered := string(metricsBody)
	for _, want := range []string{
		"insteadly_backup_last_success_timestamp_seconds ",
		"insteadly_backup_age_seconds ",
	} {
		if !strings.Contains(rendered, want) {
			t.Errorf("metrics missing %q: %s", want, rendered)
		}
	}
	if strings.Contains(rendered, marker) || strings.Contains(rendered, "a@b.test") {
		t.Fatalf("metrics leaked a path or principal: %s", rendered)
	}

	writeBackupMarkerFile(t, marker, time.Now().Add(-3*time.Hour))
	status, body = getReadiness(t, "http://"+a.MetricsAddr+"/readyz")
	if status != http.StatusServiceUnavailable || body.Status != "unavailable" || body.Checks["backup"] != "stale" {
		t.Fatalf("stale backup readyz = %d %+v", status, body)
	}
	if body.BackupAgeSeconds == nil || *body.BackupAgeSeconds < 10790 || *body.BackupAgeSeconds > 10810 {
		t.Fatalf("stale backup age = %v", body.BackupAgeSeconds)
	}

	if err := os.Remove(marker); err != nil {
		t.Fatalf("remove marker: %v", err)
	}
	status, body = getReadiness(t, "http://"+a.MetricsAddr+"/readyz")
	if status != http.StatusServiceUnavailable || body.Checks["backup"] != "missing" {
		t.Fatalf("missing backup marker readyz = %d %+v", status, body)
	}
	metricsResp, err = http.Get("http://" + a.MetricsAddr + "/metrics")
	if err != nil {
		t.Fatalf("GET metrics after marker removal: %v", err)
	}
	metricsBody, err = io.ReadAll(metricsResp.Body)
	_ = metricsResp.Body.Close()
	if err != nil {
		t.Fatalf("read metrics after marker removal: %v", err)
	}
	rendered = string(metricsBody)
	if !strings.Contains(rendered, "insteadly_backup_last_success_timestamp_seconds 0") ||
		!strings.Contains(rendered, "insteadly_backup_age_seconds NaN") {
		t.Fatalf("missing-marker metrics = %s", rendered)
	}
}

type readinessProbeFunc struct {
	pingErr      error
	migrationErr error
}

func (f readinessProbeFunc) Ping(context.Context) error                { return f.pingErr }
func (f readinessProbeFunc) MigrationSetMatches(context.Context) error { return f.migrationErr }

func readinessBody(t *testing.T, a *App) (int, readinessResponse) {
	t.Helper()
	rec := httptest.NewRecorder()
	a.readyz(rec, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	var body readinessResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode readiness: %v: %s", err, rec.Body.String())
	}
	return rec.Code, body
}

func TestStage7EReadyzMigrationDriftAndStoreFailure(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "backup.marker")
	writeBackupMarkerFile(t, marker, time.Now())
	postgres := func(probe storageReadiness) *App {
		return &App{
			Config: config.Config{
				Storage: config.Storage{Provider: "postgres"},
				Backup:  config.Backup{MarkerFile: marker, MaxAge: time.Hour},
			},
			readiness: probe,
		}
	}
	status, body := readinessBody(t, postgres(readinessProbeFunc{pingErr: errors.New("down")}))
	if status != http.StatusServiceUnavailable || body.Checks["storage"] != "unavailable" || body.Checks["migrations"] != "unchecked" {
		t.Fatalf("storage-down readiness = %d %+v", status, body)
	}
	status, body = readinessBody(t, postgres(readinessProbeFunc{migrationErr: errors.New("drift")}))
	if status != http.StatusServiceUnavailable || body.Checks["storage"] != "ok" || body.Checks["migrations"] != "drift" {
		t.Fatalf("migration-drift readiness = %d %+v", status, body)
	}
	status, body = readinessBody(t, postgres(readinessProbeFunc{}))
	if status != http.StatusOK || body.Checks["storage"] != "ok" || body.Checks["migrations"] != "ok" {
		t.Fatalf("healthy readiness = %d %+v", status, body)
	}
	local := &App{
		Config: config.Config{
			Storage: config.Storage{Provider: "local"},
			Backup:  config.Backup{MarkerFile: marker, MaxAge: time.Hour},
		},
		readiness: readinessProbeFunc{pingErr: errors.New("down")},
	}
	status, body = readinessBody(t, local)
	if status != http.StatusServiceUnavailable || body.Checks["storage"] != "unavailable" || body.Checks["migrations"] != "not_applicable" {
		t.Fatalf("local storage-down readiness = %d %+v", status, body)
	}
}

func TestStage7EReadyzBackupNotConfiguredIsNotReady(t *testing.T) {
	a := &App{
		Config:    config.Config{Storage: config.Storage{Provider: "local"}},
		readiness: readinessProbeFunc{},
	}
	status, body := readinessBody(t, a)
	if status != http.StatusServiceUnavailable || body.Status != "unavailable" ||
		body.Checks["storage"] != "ok" || body.Checks["migrations"] != "not_applicable" ||
		body.Checks["backup"] != "not_configured" {
		t.Fatalf("backup-not-configured readiness = %d %+v", status, body)
	}
}
