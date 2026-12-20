//go:build postgres

package app

import (
	"context"
	"net/http"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/artemidius/insteadly/internal/core/config"
)

func TestStage7EReadyzPostgresDBDownAndMigrationDrift(t *testing.T) {
	ctx := context.Background()
	container, err := tcpostgres.Run(ctx, "postgres:18-alpine",
		tcpostgres.WithDatabase("insteadly"),
		tcpostgres.WithUsername("insteadly"),
		tcpostgres.WithPassword("synthetic-local-password"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(90*time.Second),
		),
	)
	if err != nil {
		t.Fatalf("postgres container: %v", err)
	}
	t.Cleanup(func() { _ = testcontainers.TerminateContainer(container) })
	adminDSN, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("container dsn: %v", err)
	}
	dsn := createPostgresDatabase(t, adminDSN, "stage7e_readiness")
	marker := filepath.Join(t.TempDir(), "backup.marker")
	writeBackupMarkerFile(t, marker, time.Now().Add(-time.Minute))
	cfg := testConfig(t)
	cfg.Storage = config.Storage{
		Provider: "postgres",
		Local:    config.Local{Dir: t.TempDir()},
		Postgres: config.Postgres{DSN: dsn},
	}
	cfg.Metrics = config.Metrics{Enabled: true, Addr: "127.0.0.1:0"}
	cfg.Backup = config.Backup{MarkerFile: marker, MaxAge: time.Hour}
	a := startMetricsApp(t, cfg)
	url := "http://" + a.MetricsAddr + "/readyz"

	status, body := getReadiness(t, url)
	if status != http.StatusOK || body.Checks["storage"] != "ok" ||
		body.Checks["migrations"] != "ok" || body.Checks["backup"] != "ok" {
		t.Fatalf("healthy readiness = %d %+v", status, body)
	}

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect readiness store: %v", err)
	}
	if _, err := conn.Exec(ctx, `DELETE FROM schema_migrations WHERE version = 18`); err != nil {
		_ = conn.Close(ctx)
		t.Fatalf("remove migration 18: %v", err)
	}
	status, body = getReadiness(t, url)
	if status != http.StatusServiceUnavailable || body.Checks["storage"] != "ok" || body.Checks["migrations"] != "drift" {
		t.Fatalf("migration-drift readiness = %d %+v", status, body)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES (18)`); err != nil {
		_ = conn.Close(ctx)
		t.Fatalf("restore migration 18: %v", err)
	}
	_ = conn.Close(ctx)
	status, body = getReadiness(t, url)
	if status != http.StatusOK || body.Checks["migrations"] != "ok" {
		t.Fatalf("restored-migration readiness = %d %+v", status, body)
	}

	if err := a.CloseStorage(); err != nil {
		t.Fatalf("close storage pool: %v", err)
	}
	status, body = getReadiness(t, url)
	if status != http.StatusServiceUnavailable || body.Checks["storage"] != "unavailable" || body.Checks["migrations"] != "unchecked" {
		t.Fatalf("storage-down readiness = %d %+v", status, body)
	}
}
