//go:build postgres

package main

import (
	"context"
	"strings"
	"testing"

	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/testutil/pgtest"
)

// TestProductionCallsCLIDoesNotAutoMigrate proves the production calls CLI verifies the
// compiled schema instead of applying pending migrations.
func TestProductionCallsCLIDoesNotAutoMigrate(t *testing.T) {
	admin := pgtest.Start(t)
	baseline := pgtest.CreateDatabase(t, admin, "calls_baseline")
	pgtest.ApplyBaselineThrough16(t, baseline)
	compiled := pgtest.CreateDatabase(t, admin, "calls_compiled")
	pgtest.MigrateCompiled(t, compiled)
	ctx := context.Background()

	cfg := config.Config{Environment: "production", Storage: config.Storage{Provider: "postgres", Postgres: config.Postgres{DSN: baseline}}}
	if _, _, err := openStore(ctx, cfg); err == nil || !strings.Contains(err.Error(), "does not auto-migrate") {
		t.Fatalf("production calls CLI against baseline error = %v", err)
	}
	pgtest.AssertState(t, baseline, []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}, 44)

	cfg.Storage.Postgres.DSN = compiled
	_, closer, err := openStore(ctx, cfg)
	if err != nil {
		t.Fatalf("production calls CLI on compiled store: %v", err)
	}
	_ = closer.Close()
	pgtest.AssertState(t, compiled, []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}, 49)
}
