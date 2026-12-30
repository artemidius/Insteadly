//go:build postgres

package app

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
	"github.com/artemidius/insteadly/internal/core/config"
)

// TestStage7EProductionStartupDoesNotAutoMigrate proves production startup verifies the
// controlled migration state instead of mutating it. It uses synthetic containers only.
func TestStage7EProductionStartupDoesNotAutoMigrate(t *testing.T) {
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

	t.Run("old 1-16 baseline refuses without applying", func(t *testing.T) {
		dsn := createPostgresDatabase(t, adminDSN, "stage7e_baseline")
		applyBaselineThrough16(t, ctx, dsn)
		withSyntheticFinalLegal(t)
		stubIdentityBuilder(t)
		cfg := productionPostgresConfig(t, dsn)
		if _, err := New(cfg); err == nil || !strings.Contains(err.Error(), "does not auto-migrate") {
			t.Fatalf("production startup against 1-16 error = %v", err)
		}
		assertStoreState(t, ctx, dsn, []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}, 44)
	})

	t.Run("legal gate runs before storage verification", func(t *testing.T) {
		dsn := createPostgresDatabase(t, adminDSN, "stage7e_legal")
		applyBaselineThrough16(t, ctx, dsn)
		cfg := productionPostgresConfig(t, dsn)
		if _, err := New(cfg); err == nil || !strings.Contains(err.Error(), "production legal gate") {
			t.Fatalf("production startup legal gate error = %v", err)
		}
		assertStoreState(t, ctx, dsn, []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}, 44)
	})

	t.Run("clean compiled store starts", func(t *testing.T) {
		dsn := createPostgresDatabase(t, adminDSN, "stage7e_clean")
		migrateCompiledStore(t, ctx, dsn)
		withSyntheticFinalLegal(t)
		stubIdentityBuilder(t)
		cfg := productionPostgresConfig(t, dsn)
		a, err := New(cfg)
		if err != nil {
			t.Fatalf("production startup on the compiled store: %v", err)
		}
		ctxClose, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = a.Close(ctxClose)
		cancel()
		_ = a.CloseStorage()
		assertStoreState(t, ctx, dsn, []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}, 49)
	})

	t.Run("dirty compiled store refuses", func(t *testing.T) {
		dsn := createPostgresDatabase(t, adminDSN, "stage7e_dirty")
		migrateCompiledStore(t, ctx, dsn)
		conn, err := pgx.Connect(ctx, dsn)
		if err != nil {
			t.Fatalf("connect dirty store: %v", err)
		}
		if _, err := conn.Exec(ctx, `INSERT INTO users (id, email, password_hash, created_at)
			VALUES ('demo-clean-user', 'demo-seed@example.test', 'synthetic-not-a-hash', now())`); err != nil {
			_ = conn.Close(ctx)
			t.Fatalf("seed demo/test user: %v", err)
		}
		_ = conn.Close(ctx)
		withSyntheticFinalLegal(t)
		stubIdentityBuilder(t)
		cfg := productionPostgresConfig(t, dsn)
		if _, err := New(cfg); err == nil || !strings.Contains(err.Error(), "clean-store") {
			t.Fatalf("production startup on dirty store error = %v", err)
		}
		assertStoreState(t, ctx, dsn, []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}, 49)
	})

	t.Run("table count drift refuses", func(t *testing.T) {
		dsn := createPostgresDatabase(t, adminDSN, "stage7e_drift")
		migrateCompiledStore(t, ctx, dsn)
		conn, err := pgx.Connect(ctx, dsn)
		if err != nil {
			t.Fatalf("connect drift store: %v", err)
		}
		if _, err := conn.Exec(ctx, `CREATE TABLE unexpected_extra (id integer)`); err != nil {
			_ = conn.Close(ctx)
			t.Fatalf("add unexpected table: %v", err)
		}
		_ = conn.Close(ctx)
		withSyntheticFinalLegal(t)
		stubIdentityBuilder(t)
		cfg := productionPostgresConfig(t, dsn)
		if _, err := New(cfg); err == nil || !strings.Contains(err.Error(), "table count") {
			t.Fatalf("production startup on table-count drift error = %v", err)
		}
		assertStoreState(t, ctx, dsn, []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}, 50)
	})
}

func productionPostgresConfig(t *testing.T, dsn string) config.Config {
	t.Helper()
	cfg := firebaseAppConfig(t)
	cfg.Environment = "production"
	cfg.HTTP.PublicURL = "https://app.example.test"
	cfg.Storage = config.Storage{
		Provider: "postgres",
		Local:    config.Local{Dir: t.TempDir()},
		Postgres: config.Postgres{DSN: dsn},
	}
	return cfg
}

func createPostgresDatabase(t *testing.T, adminDSN, name string) string {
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

func migrateCompiledStore(t *testing.T, ctx context.Context, dsn string) {
	t.Helper()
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
}

func assertStoreState(t *testing.T, ctx context.Context, dsn string, wantVersions []int, wantTables int) {
	t.Helper()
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
