//go:build postgres

package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
)

// TestStage7EControlledMigrationApplyAndCleanStoreRefusal runs the operator command
// against a synthetic Postgres 18 database seeded with the production 1-16/44 baseline.
// It proves the explicit apply moves only to the exact 1-20/49 compiled set and that a
// synthetic demo/test row makes the read-only and apply checks refuse. No production
// credentials or data are used.
func TestStage7EControlledMigrationApplyAndCleanStoreRefusal(t *testing.T) {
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
	dsn, err := container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("container dsn: %v", err)
	}
	applyBaselineThrough16(t, ctx, dsn)

	t.Setenv("INSTEADLY_STORAGE_PROVIDER", "postgres")
	t.Setenv("INSTEADLY_POSTGRES_DSN", dsn)

	var out, errBuf bytes.Buffer
	if err := run([]string{"--apply"}, &out, &errBuf); err != nil {
		t.Fatalf("controlled apply from baseline: %v\n%s", err, out.String())
	}
	got := out.String()
	for _, want := range []string{
		"migrations.applied_before=1,2,4,5,6,7,8,9,10,11,12,13,14,15,16",
		"migrations.tables_before=44",
		"migrations.applied_after=1,2,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20",
		"migrations.tables_after=49",
		"migration_apply=complete",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("apply output missing %q:\n%s", want, got)
		}
	}
	out.Reset()
	if err := run([]string{"--check"}, &out, &errBuf); err != nil {
		t.Fatalf("final check: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "migration_check=ok") {
		t.Fatalf("final check missing ok:\n%s", out.String())
	}

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect seeded store: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, `INSERT INTO users (id, email, password_hash, created_at)
		VALUES ('demo-clean-user', 'demo-seed@example.test', 'synthetic-not-a-hash', now())`); err != nil {
		t.Fatalf("seed demo/test user: %v", err)
	}

	out.Reset()
	if err := run([]string{"--clean-store"}, &out, &errBuf); err == nil {
		t.Fatalf("clean-store accepted a demo/test account:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "clean_store.clean=false") {
		t.Fatalf("clean-store refusal did not report the counters:\n%s", out.String())
	}
	out.Reset()
	if err := run([]string{"--check"}, &out, &errBuf); err == nil {
		t.Fatalf("check accepted a demo/test account:\n%s", out.String())
	}
	out.Reset()
	if err := run([]string{"--apply"}, &out, &errBuf); err == nil {
		t.Fatalf("apply accepted a dirty store:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "clean_store.before.clean=false") {
		t.Fatalf("apply did not report the dirty pre-state:\n%s", out.String())
	}
}

func applyBaselineThrough16(t *testing.T, ctx context.Context, dsn string) {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", ".."))
	files, err := filepath.Glob(filepath.Join(repoRoot, "internal", "adapters", "storage", "postgres", "migrations", "*.sql"))
	if err != nil {
		t.Fatalf("glob migrations: %v", err)
	}
	sort.Strings(files)
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect baseline database: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	for _, path := range files {
		base := filepath.Base(path)
		prefix, _, ok := strings.Cut(base, "_")
		if !ok {
			t.Fatalf("migration %q has no version prefix", base)
		}
		version, err := strconv.Atoi(prefix)
		if err != nil {
			t.Fatalf("migration %q version: %v", base, err)
		}
		if version > 16 {
			continue
		}
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read migration %s: %v", base, err)
		}
		if _, err := conn.Exec(ctx, string(body)); err != nil {
			t.Fatalf("apply baseline migration %s: %v", base, err)
		}
	}
	if _, err := conn.Exec(ctx, `CREATE TABLE schema_migrations (
		version integer PRIMARY KEY,
		applied_at timestamptz NOT NULL DEFAULT now()
	)`); err != nil {
		t.Fatalf("create schema_migrations: %v", err)
	}
	for _, version := range []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16} {
		if _, err := conn.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, version); err != nil {
			t.Fatalf("record baseline version %d: %v", version, err)
		}
	}
	var tables int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE'`).Scan(&tables); err != nil {
		t.Fatalf("baseline table count: %v", err)
	}
	if tables != 44 {
		t.Fatalf("baseline table count = %d, want 44", tables)
	}
}
