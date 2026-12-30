package postgres

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

// migrationLockID is a fixed advisory-lock key that serializes concurrent migrators
// (for example two instances starting at once). Any stable int64 is fine.
const migrationLockID int64 = 0x1dea_1157

// Migrate applies every embedded migration in filename order inside one transaction,
// guarded by schema_migrations. It is idempotent and safe to run on every startup.
func (s *Store) Migrate(ctx context.Context) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin migration: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, migrationLockID); err != nil {
		return fmt.Errorf("postgres: migration lock: %w", err)
	}
	if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version integer PRIMARY KEY,
		applied_at timestamptz NOT NULL DEFAULT now()
	)`); err != nil {
		return fmt.Errorf("postgres: create schema_migrations: %w", err)
	}

	if err := applyMigrations(ctx, tx, migrationFS, s.log); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit migrations: %w", err)
	}
	return nil
}

// applyMigrations applies each not-yet-applied file independently. Versions need not be
// contiguous: a later reviewed version 3 applies after an existing 4.
func applyMigrations(ctx context.Context, tx pgx.Tx, fsys fs.FS, log *slog.Logger) error {
	names, err := migrationNames(fsys)
	if err != nil {
		return err
	}
	for _, name := range names {
		version, err := migrationVersion(name)
		if err != nil {
			return err
		}
		var applied bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, version,
		).Scan(&applied); err != nil {
			return fmt.Errorf("postgres: check migration %d: %w", version, err)
		}
		if applied {
			continue
		}
		body, err := fs.ReadFile(fsys, "migrations/"+name)
		if err != nil {
			return fmt.Errorf("postgres: read migration %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx, string(body)); err != nil {
			return fmt.Errorf("postgres: apply migration %s: %w", name, err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO schema_migrations (version) VALUES ($1)`, version,
		); err != nil {
			return fmt.Errorf("postgres: record migration %d: %w", version, err)
		}
		if log != nil {
			log.Info("postgres: migration applied", "version", version, "file", name)
		}
	}
	return nil
}

// migrationNames returns the .sql files in fsys/migrations sorted by version prefix.
func migrationNames(fsys fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(fsys, "migrations")
	if err != nil {
		return nil, fmt.Errorf("postgres: list migrations: %w", err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		names = append(names, entry.Name())
	}
	if len(names) == 0 {
		return nil, fmt.Errorf("postgres: no embedded migrations")
	}
	sort.Slice(names, func(i, j int) bool {
		a, _ := migrationVersion(names[i])
		b, _ := migrationVersion(names[j])
		return a < b
	})
	return names, nil
}

// migrationVersion parses the leading integer of "0001_orders.sql".
func migrationVersion(name string) (int, error) {
	prefix, _, ok := strings.Cut(name, "_")
	if !ok {
		return 0, fmt.Errorf("postgres: migration %q has no version prefix", name)
	}
	version, err := strconv.Atoi(prefix)
	if err != nil || version <= 0 {
		return 0, fmt.Errorf("postgres: migration %q has an invalid version prefix", name)
	}
	return version, nil
}

// ExpectedMigrationVersions returns the sorted migration versions embedded in this
// binary without opening a database. Preflight uses it to compare with the schema state.
func ExpectedMigrationVersions() ([]int, error) {
	names, err := migrationNames(migrationFS)
	if err != nil {
		return nil, err
	}
	versions := make([]int, 0, len(names))
	for _, name := range names {
		version, err := migrationVersion(name)
		if err != nil {
			return nil, err
		}
		versions = append(versions, version)
	}
	sort.Ints(versions)
	return versions, nil
}

// expectedTableCounts maps a compiled or production migration set to the exact number
// of public base tables (including schema_migrations) that set produces. The production
// baseline 1-16 created 44 tables; 0017 adds one, 0018 adds two. 0019 only adds columns to
// users, so the 47-table count is unchanged. 0020 adds promo_codes and
// promo_code_activations, taking the compiled count to 49. Keep this table and the
// embedded migrations in lockstep; the migration tests fail when they drift.
var expectedTableCounts = []struct {
	versions []int
	tables   int
}{
	{versions: []int{}, tables: 0},
	{versions: []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}, tables: 44},
	{versions: []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17}, tables: 45},
	{versions: []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18}, tables: 47},
	{versions: []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19}, tables: 47},
	{versions: []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}, tables: 49},
}

func migrationSetKey(versions []int) string {
	if len(versions) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(versions))
	for _, version := range versions {
		parts = append(parts, strconv.Itoa(version))
	}
	return strings.Join(parts, ",")
}

// ExpectedTableCountForVersions returns the exact base-table count for a known
// migration set. The second result is false for an unrecorded set, which controlled
// migration checks treat as drift rather than guessing.
func ExpectedTableCountForVersions(versions []int) (int, bool) {
	key := migrationSetKey(versions)
	for _, entry := range expectedTableCounts {
		if migrationSetKey(entry.versions) == key {
			return entry.tables, true
		}
	}
	return 0, false
}

// ExpectedTableCount returns the exact base-table count for the compiled migration set.
func ExpectedTableCount() (int, error) {
	versions, err := ExpectedMigrationVersions()
	if err != nil {
		return 0, err
	}
	tables, ok := ExpectedTableCountForVersions(versions)
	if !ok {
		return 0, fmt.Errorf("postgres: no expected table count for compiled migration set %s", migrationSetKey(versions))
	}
	return tables, nil
}

// AppliedMigrationVersions reads the recorded schema_migrations versions without
// creating, migrating or otherwise mutating the database.
func (s *Store) AppliedMigrationVersions(ctx context.Context) ([]int, error) {
	rows, err := s.pool.Query(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		return nil, fmt.Errorf("postgres: read schema_migrations: %w", err)
	}
	defer rows.Close()
	versions := make([]int, 0)
	for rows.Next() {
		var version int
		if err := rows.Scan(&version); err != nil {
			return nil, fmt.Errorf("postgres: scan schema_migrations: %w", err)
		}
		versions = append(versions, version)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: read schema_migrations: %w", err)
	}
	sort.Ints(versions)
	return versions, nil
}
