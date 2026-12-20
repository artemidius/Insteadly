//go:build postgres

// Package pgtest provides synthetic Postgres 18 fixtures for tagged operator tests.
// It uses only local testcontainers and synthetic credentials; it never reads production
// configuration, credentials or data.
package pgtest

import (
	"context"
	"fmt"
	"net/url"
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

	pgstore "github.com/artemidius/insteadly/internal/adapters/storage/postgres"
)

// Start runs a synthetic Postgres 18 container and returns its admin DSN.
func Start(t *testing.T) string {
	t.Helper()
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
	return dsn
}

// CreateDatabase creates an isolated database from the admin DSN and returns its DSN.
func CreateDatabase(t *testing.T, adminDSN, name string) string {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, adminDSN)
	if err != nil {
		t.Fatalf("connect admin: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatalf("create database %s: %v", name, err)
	}
	t.Cleanup(func() {
		cleanup, err := pgx.Connect(context.Background(), adminDSN)
		if err != nil {
			return
		}
		defer func() { _ = cleanup.Close(context.Background()) }()
		_, _ = cleanup.Exec(context.Background(), "DROP DATABASE IF EXISTS "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
	})
	parsed, err := url.Parse(adminDSN)
	if err != nil {
		t.Fatalf("parse admin dsn: %v", err)
	}
	parsed.Path = "/" + name
	return parsed.String()
}

// MigrateCompiled applies every compiled migration to a fresh test database.
func MigrateCompiled(t *testing.T, dsn string) {
	t.Helper()
	ctx := context.Background()
	store, err := pgstore.New(ctx, pgstore.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("open compiled store: %v", err)
	}
	if err := store.Migrate(ctx); err != nil {
		_ = store.Close()
		t.Fatalf("migrate compiled store: %v", err)
	}
	_ = store.Close()
}

// ApplyBaselineThrough16 builds the verified production 1-16/44-table baseline directly
// from the migration files without migrating pending 7E migrations.
func ApplyBaselineThrough16(t *testing.T, dsn string) {
	t.Helper()
	ctx := context.Background()
	_, file, _, _ := runtime.Caller(0)
	repoRoot := filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))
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
}

// SetProductionEnv configures the non-secret production environment expected by
// operator CLIs. It points at the synthetic test database only.
func SetProductionEnv(t *testing.T, dsn string) {
	t.Helper()
	t.Setenv("INSTEADLY_ENVIRONMENT", "production")
	t.Setenv("INSTEADLY_STORAGE_PROVIDER", "postgres")
	t.Setenv("INSTEADLY_POSTGRES_DSN", dsn)
	t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", t.TempDir())
	t.Setenv("INSTEADLY_HTTP_PUBLIC_URL", "https://app.example.test")
	t.Setenv("INSTEADLY_AUTH_MODE", "firebase")
	t.Setenv("INSTEADLY_AUTH_METHODS", "password")
	t.Setenv("INSTEADLY_FIREBASE_PROJECT_ID", "demo-insteadly")
	t.Setenv("INSTEADLY_FIREBASE_API_KEY", "public-test-key")
	t.Setenv("INSTEADLY_FIREBASE_AUTH_DOMAIN", "demo-insteadly.firebaseapp.com")
	t.Setenv("INSTEADLY_FIREBASE_APP_ID", "1:123456:web:abcdef")
}

// AssertState checks the exact migration set and public base-table count.
func AssertState(t *testing.T, dsn string, wantVersions []int, wantTables int) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect state store: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	rows, err := conn.Query(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	var versions []int
	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			t.Fatal(err)
		}
		versions = append(versions, version)
	}
	rows.Close()
	if fmt.Sprint(versions) != fmt.Sprint(wantVersions) {
		t.Fatalf("store migrations = %v, want %v", versions, wantVersions)
	}
	var tables int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE'`).Scan(&tables); err != nil {
		t.Fatalf("read table count: %v", err)
	}
	if tables != wantTables {
		t.Fatalf("store tables = %d, want %d", tables, wantTables)
	}
}
