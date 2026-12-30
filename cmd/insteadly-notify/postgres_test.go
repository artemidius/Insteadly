//go:build postgres

package main

import (
	"strings"
	"testing"

	"github.com/artemidius/insteadly/internal/testutil/pgtest"
)

// TestProductionNotifyCLIDoesNotAutoMigrate proves the production notifications CLI
// verifies the compiled schema instead of applying pending migrations.
func TestProductionNotifyCLIDoesNotAutoMigrate(t *testing.T) {
	admin := pgtest.Start(t)
	baseline := pgtest.CreateDatabase(t, admin, "notify_baseline")
	pgtest.ApplyBaselineThrough16(t, baseline)
	compiled := pgtest.CreateDatabase(t, admin, "notify_compiled")
	pgtest.MigrateCompiled(t, compiled)

	pgtest.SetProductionEnv(t, baseline)
	if _, _, _, err := openStore(); err == nil || !strings.Contains(err.Error(), "does not auto-migrate") {
		t.Fatalf("production notify CLI against baseline error = %v", err)
	}
	pgtest.AssertState(t, baseline, []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}, 44)

	pgtest.SetProductionEnv(t, compiled)
	_, _, closer, err := openStore()
	if err != nil {
		t.Fatalf("production notify CLI on compiled store: %v", err)
	}
	_ = closer.Close()
	pgtest.AssertState(t, compiled, []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}, 49)
}
