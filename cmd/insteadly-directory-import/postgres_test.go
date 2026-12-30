//go:build postgres

package main

import (
	"context"
	"strings"
	"testing"

	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/testutil/pgtest"
)

// TestProductionDirectoryImportCLIDoesNotAutoMigrate proves the production directory
// import path verifies the compiled schema instead of applying pending migrations.
func TestProductionDirectoryImportCLIDoesNotAutoMigrate(t *testing.T) {
	admin := pgtest.Start(t)
	baseline := pgtest.CreateDatabase(t, admin, "directory_baseline")
	pgtest.ApplyBaselineThrough16(t, baseline)
	compiled := pgtest.CreateDatabase(t, admin, "directory_compiled")
	pgtest.MigrateCompiled(t, compiled)
	ctx := context.Background()

	cfg := config.Config{Environment: "production", Storage: config.Storage{Provider: "postgres", Postgres: config.Postgres{DSN: baseline}}}
	if _, _, err := openDirectoryStore(ctx, cfg); err == nil || !strings.Contains(err.Error(), "does not auto-migrate") {
		t.Fatalf("production directory import against baseline error = %v", err)
	}
	pgtest.AssertState(t, baseline, []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}, 44)

	cfg.Storage.Postgres.DSN = compiled
	_, closer, err := openDirectoryStore(ctx, cfg)
	if err != nil {
		t.Fatalf("production directory import on compiled store: %v", err)
	}
	_ = closer.Close()
	pgtest.AssertState(t, compiled, []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}, 49)
}
