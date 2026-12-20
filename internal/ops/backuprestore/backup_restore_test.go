//go:build backuprestore

// Package backuprestore runs the Stage 5B local restore drill against a synthetic
// Docker/testcontainers Postgres. It never touches production credentials or data.
package backuprestore

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	pgstore "github.com/artemidius/insteadly/internal/adapters/storage/postgres"
)

var (
	sourceDSN string
	targetDSN string
	repoRoot  string
)

func TestMain(m *testing.M) {
	ctx := context.Background()
	container, err := tcpostgres.Run(ctx, "postgres:16-alpine",
		tcpostgres.WithDatabase("insteadly"),
		tcpostgres.WithUsername("insteadly"),
		tcpostgres.WithPassword("synthetic-local-password"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).WithStartupTimeout(90*time.Second),
		),
	)
	if err != nil {
		fmt.Fprintf(os.Stderr, "backuprestore container: %v\n", err)
		os.Exit(1)
	}
	sourceDSN, err = container.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		fmt.Fprintf(os.Stderr, "backuprestore dsn: %v\n", err)
		_ = testcontainers.TerminateContainer(container)
		os.Exit(1)
	}
	_, file, _, _ := runtime.Caller(0)
	repoRoot = filepath.Clean(filepath.Join(filepath.Dir(file), "..", "..", ".."))

	admin, err := pgx.Connect(ctx, sourceDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "backuprestore admin connect: %v\n", err)
		_ = testcontainers.TerminateContainer(container)
		os.Exit(1)
	}
	if _, err := admin.Exec(ctx, `CREATE DATABASE insteadly_restore`); err != nil {
		fmt.Fprintf(os.Stderr, "backuprestore create target: %v\n", err)
		_ = admin.Close(ctx)
		_ = testcontainers.TerminateContainer(container)
		os.Exit(1)
	}
	_ = admin.Close(ctx)
	cfg, err := pgx.ParseConfig(sourceDSN)
	if err != nil {
		fmt.Fprintf(os.Stderr, "backuprestore parse: %v\n", err)
		_ = testcontainers.TerminateContainer(container)
		os.Exit(1)
	}
	targetCfg := cfg.Copy()
	targetCfg.Database = "insteadly_restore"
	targetDSN = targetCfg.ConnString()

	code := m.Run()
	if err := testcontainers.TerminateContainer(container); err != nil {
		fmt.Fprintf(os.Stderr, "backuprestore terminate: %v\n", err)
	}
	os.Exit(code)
}

func runScript(t *testing.T, env map[string]string, script string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command("bash", append([]string{filepath.Join(repoRoot, "scripts", "ops", script)}, args...)...)
	cmd.Env = append(os.Environ(), "PATH="+os.Getenv("PATH"))
	for key, value := range env {
		cmd.Env = append(cmd.Env, key+"="+value)
	}
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestBackupRestoreLocalDrill(t *testing.T) {
	ctx := context.Background()
	store, err := pgstore.New(ctx, pgstore.Config{DSN: sourceDSN})
	if err != nil {
		t.Fatalf("source store: %v", err)
	}
	if err := store.Migrate(ctx); err != nil {
		t.Fatalf("migrate source: %v", err)
	}
	_ = store.Close()

	conn, err := pgx.Connect(ctx, sourceDSN)
	if err != nil {
		t.Fatalf("connect source: %v", err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO users (id, email, password_hash, created_at)
		VALUES ($1, $2, $3, now())`,
		"0123456789abcdef0123456789abcdef", "synthetic-drill@example.test", "synthetic-not-a-hash"); err != nil {
		t.Fatalf("insert synthetic user: %v", err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO users (id, email, password_hash, created_at)
		VALUES ($1, $2, $3, now())`,
		"fedcba9876543210fedcba9876543210", "synthetic-drill-2@example.test", "synthetic-not-a-hash"); err != nil {
		t.Fatalf("insert synthetic user 2: %v", err)
	}
	_ = conn.Close(ctx)

	dump := filepath.Join(t.TempDir(), "insteadly.dump")
	out, err := runScript(t, map[string]string{"INSTEADLY_TEST_BACKUP_DSN": sourceDSN},
		"pg-backup.sh", "--file", dump, "--dsn-env", "INSTEADLY_TEST_BACKUP_DSN")
	if err != nil {
		t.Fatalf("backup failed: %v: %s", err, out)
	}
	if strings.Contains(out, "synthetic-local-password") || strings.Contains(out, sourceDSN) {
		t.Fatalf("backup output leaked the DSN: %s", out)
	}
	if _, err := os.Stat(dump); err != nil {
		t.Fatalf("dump missing: %v", err)
	}

	// Missing env var fails closed and never prints a secret.
	out, err = runScript(t, map[string]string{}, "pg-backup.sh", "--file", filepath.Join(t.TempDir(), "x.dump"), "--dsn-env", "INSTEADLY_TEST_BACKUP_DSN")
	if err == nil {
		t.Fatalf("backup without DSN env succeeded: %s", out)
	}
	if strings.Contains(out, "synthetic-local-password") {
		t.Fatalf("missing-env output leaked a secret: %s", out)
	}

	// Restore without --confirm must be refused.
	out, err = runScript(t, map[string]string{"INSTEADLY_TEST_RESTORE_DSN": targetDSN},
		"pg-restore.sh", "--file", dump, "--dsn-env", "INSTEADLY_TEST_RESTORE_DSN")
	if err == nil {
		t.Fatalf("restore without --confirm succeeded: %s", out)
	}

	// Fresh target restore with explicit confirmation.
	out, err = runScript(t, map[string]string{"INSTEADLY_TEST_RESTORE_DSN": targetDSN},
		"pg-restore.sh", "--file", dump, "--confirm", "--dsn-env", "INSTEADLY_TEST_RESTORE_DSN")
	if err != nil {
		t.Fatalf("restore failed: %v: %s", err, out)
	}
	if strings.Contains(out, "synthetic-local-password") || strings.Contains(out, targetDSN) {
		t.Fatalf("restore output leaked the DSN: %s", out)
	}

	target, err := pgx.Connect(ctx, targetDSN)
	if err != nil {
		t.Fatalf("connect target: %v", err)
	}
	defer func() { _ = target.Close(ctx) }()
	rows, err := target.Query(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("target migrations: %v", err)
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
	want := []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18}
	if !reflect.DeepEqual(versions, want) {
		t.Fatalf("restored migrations = %v, want %v", versions, want)
	}
	var count int
	var email string
	if err := target.QueryRow(ctx, `SELECT count(*), min(email) FROM users`).Scan(&count, &email); err != nil {
		t.Fatalf("target users: %v", err)
	}
	if count != 2 || email != "synthetic-drill-2@example.test" {
		t.Fatalf("restored users = %d, %q", count, email)
	}

	// A second restore into the now non-empty target without --confirm is refused and
	// leaves the target unchanged.
	out, err = runScript(t, map[string]string{"INSTEADLY_TEST_RESTORE_DSN": targetDSN},
		"pg-restore.sh", "--file", dump, "--dsn-env", "INSTEADLY_TEST_RESTORE_DSN")
	if err == nil {
		t.Fatalf("non-empty target restored without --confirm: %s", out)
	}
	var after int
	if err := target.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != count {
		t.Fatalf("refused restore changed users: %d -> %d", count, after)
	}
}
