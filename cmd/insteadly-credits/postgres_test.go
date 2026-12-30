//go:build postgres

package main

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/testutil/pgtest"
)

// TestProductionCreditsCLIDoesNotAutoMigrate proves the production credits CLI verifies
// the compiled schema instead of applying pending migrations.
func TestProductionCreditsCLIDoesNotAutoMigrate(t *testing.T) {
	admin := pgtest.Start(t)
	baseline := pgtest.CreateDatabase(t, admin, "credits_baseline")
	pgtest.ApplyBaselineThrough16(t, baseline)
	compiled := pgtest.CreateDatabase(t, admin, "credits_compiled")
	pgtest.MigrateCompiled(t, compiled)

	cfg := config.Config{
		Environment: "production",
		Storage:     config.Storage{Provider: "postgres", Postgres: config.Postgres{DSN: baseline}},
	}
	if _, err := openService(cfg); err == nil || !strings.Contains(err.Error(), "does not auto-migrate") {
		t.Fatalf("production credits CLI against baseline error = %v", err)
	}
	pgtest.AssertState(t, baseline, []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}, 44)

	cfg.Storage.Postgres.DSN = compiled
	svc, err := openService(cfg)
	if err != nil {
		t.Fatalf("production credits CLI on compiled store: %v", err)
	}
	if closer, ok := svc.Store.(io.Closer); ok {
		_ = closer.Close()
	}
	pgtest.AssertState(t, compiled, []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}, 49)

	// The report command is a separate Postgres open path; it must refuse the old
	// baseline without applying migrations too.
	pgtest.SetProductionEnv(t, baseline)
	var out, errBuf bytes.Buffer
	if err := run([]string{"report"}, &out, &errBuf); err == nil || !strings.Contains(err.Error(), "does not auto-migrate") {
		t.Fatalf("production credits report against baseline error = %v", err)
	}
	pgtest.AssertState(t, baseline, []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}, 44)
}
