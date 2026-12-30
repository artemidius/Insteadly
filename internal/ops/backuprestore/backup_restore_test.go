//go:build backuprestore

// Package backuprestore runs the Stage 5B local restore drill against a synthetic
// Docker/testcontainers Postgres. It never touches production credentials or data.
package backuprestore

import (
	"bytes"
	"context"
	"fmt"
	"net/url"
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
	sourceDSN    string
	targetDSN    string
	encryptedDSN string
	repoRoot     string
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
	for _, database := range []string{"insteadly_restore", "insteadly_restore_encrypted"} {
		if _, err := admin.Exec(ctx, `CREATE DATABASE `+database); err != nil {
			fmt.Fprintf(os.Stderr, "backuprestore create target %s: %v\n", database, err)
			_ = admin.Close(ctx)
			_ = testcontainers.TerminateContainer(container)
			os.Exit(1)
		}
	}
	_ = admin.Close(ctx)
	targetDSN, err = databaseDSN(sourceDSN, "insteadly_restore")
	if err != nil {
		fmt.Fprintf(os.Stderr, "backuprestore target dsn: %v\n", err)
		_ = testcontainers.TerminateContainer(container)
		os.Exit(1)
	}
	encryptedDSN, err = databaseDSN(sourceDSN, "insteadly_restore_encrypted")
	if err != nil {
		fmt.Fprintf(os.Stderr, "backuprestore encrypted target dsn: %v\n", err)
		_ = testcontainers.TerminateContainer(container)
		os.Exit(1)
	}

	code := m.Run()
	if err := testcontainers.TerminateContainer(container); err != nil {
		fmt.Fprintf(os.Stderr, "backuprestore terminate: %v\n", err)
	}
	os.Exit(code)
}

func databaseDSN(source, database string) (string, error) {
	parsed, err := url.Parse(source)
	if err != nil {
		return "", err
	}
	parsed.Path = "/" + database
	return parsed.String(), nil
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

func requireBackupMarker(t *testing.T, path string) time.Time {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("backup marker missing: %v", err)
	}
	// The documented setup lets a root backup timer write the marker while the
	// unprivileged service user reads it; the non-secret timestamp is therefore 0644.
	if mode := info.Mode().Perm(); mode != 0o644 {
		t.Fatalf("backup marker mode = %04o, want 0644", mode)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("backup marker unreadable: %v", err)
	}
	ts, err := time.Parse(time.RFC3339, strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatalf("backup marker is not RFC3339: %q: %v", data, err)
	}
	if age := time.Since(ts); age < -time.Minute || age > time.Minute {
		t.Fatalf("backup marker timestamp = %s (age %s)", ts, age)
	}
	return ts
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
	marker := filepath.Join(t.TempDir(), "backup.marker")
	out, err := runScript(t, map[string]string{
		"INSTEADLY_TEST_BACKUP_DSN":    sourceDSN,
		"INSTEADLY_BACKUP_MARKER_FILE": marker,
	}, "pg-backup.sh", "--file", dump, "--dsn-env", "INSTEADLY_TEST_BACKUP_DSN")
	if err != nil {
		t.Fatalf("backup failed: %v: %s", err, out)
	}
	if strings.Contains(out, "synthetic-local-password") || strings.Contains(out, sourceDSN) {
		t.Fatalf("backup output leaked the DSN: %s", out)
	}
	if _, err := os.Stat(dump); err != nil {
		t.Fatalf("dump missing: %v", err)
	}
	requireBackupMarker(t, marker)

	// Missing env var fails closed and never prints a secret; it must not create a
	// success marker.
	failedMarker := filepath.Join(t.TempDir(), "failed.marker")
	out, err = runScript(t, map[string]string{
		"INSTEADLY_BACKUP_MARKER_FILE": failedMarker,
	}, "pg-backup.sh", "--file", filepath.Join(t.TempDir(), "x.dump"), "--dsn-env", "INSTEADLY_TEST_BACKUP_DSN")
	if err == nil {
		t.Fatalf("backup without DSN env succeeded: %s", out)
	}
	if strings.Contains(out, "synthetic-local-password") {
		t.Fatalf("missing-env output leaked a secret: %s", out)
	}
	if _, statErr := os.Stat(failedMarker); statErr == nil {
		t.Fatal("failed backup wrote a success marker")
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
	want := []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}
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
	wantTables, err := pgstore.ExpectedTableCount()
	if err != nil {
		t.Fatalf("expected table count: %v", err)
	}
	var tables int
	if err := target.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE'`).Scan(&tables); err != nil {
		t.Fatalf("target table count: %v", err)
	}
	if tables != wantTables || tables != 49 {
		t.Fatalf("restored tables = %d, want %d (compiled expected 49)", tables, wantTables)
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

func writeTestExecutable(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

// TestEncryptedOffsiteBackupRestoreDrill exercises the Stage 7E PR4 wrapper with
// synthetic owner-supplied commands: a private local plaintext dump, owner-selected
// encryption, an off-site fake destination and a fresh-target restore from the
// off-site encrypted artifact. The fake commands and key are local test fixtures only.
func TestEncryptedOffsiteBackupRestoreDrill(t *testing.T) {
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
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "synthetic-encrypted-drill@example.test", "synthetic-not-a-hash"); err != nil {
		t.Fatalf("insert synthetic user: %v", err)
	}
	_ = conn.Close(ctx)

	cryptCmd := writeTestExecutable(t, "fake-crypt.py", `#!/usr/bin/env python3
import hashlib
import hmac
import os
import subprocess
import sys

TAG = 32


def key():
    value = os.environ.get("INSTEADLY_TEST_BACKUP_KEY", "")
    if not value:
        print("fake-crypt: missing key", file=sys.stderr)
        sys.exit(2)
    return value.encode()


def mac(key_bytes, data):
    return hmac.new(key_bytes, data, hashlib.sha256).digest()


def verify(path, key_bytes):
    data = open(path, "rb").read()
    return len(data) > TAG and hmac.compare_digest(data[:TAG], mac(key_bytes, data[TAG:]))


mode = sys.argv[1]
key_bytes = key()
if mode == "encrypt":
    plain, out = sys.argv[2], sys.argv[3]
    cipher = out + ".cipher"
    subprocess.run(["openssl", "enc", "-aes-256-cbc", "-salt", "-pbkdf2",
                    "-pass", "env:INSTEADLY_TEST_BACKUP_KEY", "-in", plain, "-out", cipher], check=True)
    data = open(cipher, "rb").read()
    os.remove(cipher)
    with open(out, "wb") as handle:
        handle.write(mac(key_bytes, data) + data)
elif mode == "verify":
    sys.exit(0 if verify(sys.argv[2], key_bytes) else 1)
elif mode == "decrypt":
    source, out = sys.argv[2], sys.argv[3]
    if not verify(source, key_bytes):
        sys.exit(1)
    data = open(source, "rb").read()[TAG:]
    cipher = out + ".cipher"
    with open(cipher, "wb") as handle:
        handle.write(data)
    result = subprocess.run(["openssl", "enc", "-d", "-aes-256-cbc", "-pbkdf2",
                             "-pass", "env:INSTEADLY_TEST_BACKUP_KEY", "-in", cipher, "-out", out])
    os.remove(cipher)
    if result.returncode != 0:
        try:
            os.remove(out)
        except FileNotFoundError:
            pass
        sys.exit(1)
else:
    sys.exit(2)
`)
	offsiteCmd := writeTestExecutable(t, "fake-offsite.sh", `#!/usr/bin/env bash
set -euo pipefail
mode="$1"
dir="${INSTEADLY_TEST_OFFSITE_DIR:?}"
case "$mode" in
  put) cp "$2" "$dir/$3" ;;
  get) cp "$dir/$2" "$3" ;;
  *) echo "fake-offsite: unknown mode" >&2; exit 2 ;;
esac
`)
	offsiteDir := t.TempDir()
	label := "synthetic-phase7e-drill"
	key := "synthetic-local-backup-key"
	localEncrypted := filepath.Join(t.TempDir(), "insteadly.dump.enc")
	marker := filepath.Join(t.TempDir(), "encrypted-backup.marker")
	backupEnv := map[string]string{
		"INSTEADLY_TEST_BACKUP_DSN":    sourceDSN,
		"INSTEADLY_BACKUP_CRYPT_CMD":   cryptCmd,
		"INSTEADLY_BACKUP_OFFSITE_CMD": offsiteCmd,
		"INSTEADLY_TEST_OFFSITE_DIR":   offsiteDir,
		"INSTEADLY_TEST_BACKUP_KEY":    key,
		"INSTEADLY_BACKUP_MARKER_FILE": marker,
	}

	out, err := runScript(t, backupEnv, "pg-backup-encrypted.sh",
		"--file", localEncrypted, "--offsite-label", label, "--dsn-env", "INSTEADLY_TEST_BACKUP_DSN")
	if err != nil {
		t.Fatalf("encrypted backup failed: %v: %s", err, out)
	}
	if strings.Contains(out, sourceDSN) || strings.Contains(out, "synthetic-local-password") || strings.Contains(out, key) ||
		strings.Contains(out, marker) {
		t.Fatalf("encrypted backup output leaked a secret or marker path: %s", out)
	}
	requireBackupMarker(t, marker)

	// A failed off-site put must not update the success marker even though the inner
	// plain backup and encryption already succeeded.
	offsiteFailureMarker := filepath.Join(t.TempDir(), "offsite-failure.marker")
	offsiteFailureFile := filepath.Join(t.TempDir(), "offsite-failure.dump.enc")
	out, err = runScript(t, map[string]string{
		"INSTEADLY_TEST_BACKUP_DSN":    sourceDSN,
		"INSTEADLY_BACKUP_CRYPT_CMD":   cryptCmd,
		"INSTEADLY_BACKUP_OFFSITE_CMD": offsiteCmd,
		"INSTEADLY_TEST_OFFSITE_DIR":   filepath.Join(t.TempDir(), "missing-offsite"),
		"INSTEADLY_TEST_BACKUP_KEY":    key,
		"INSTEADLY_BACKUP_MARKER_FILE": offsiteFailureMarker,
	}, "pg-backup-encrypted.sh", "--file", offsiteFailureFile,
		"--offsite-label", label, "--dsn-env", "INSTEADLY_TEST_BACKUP_DSN")
	if err == nil {
		t.Fatalf("encrypted backup with a failed off-site put succeeded: %s", out)
	}
	if _, statErr := os.Stat(offsiteFailureMarker); statErr == nil {
		t.Fatal("failed off-site backup wrote a success marker")
	}
	encryptedBytes, err := os.ReadFile(localEncrypted)
	if err != nil {
		t.Fatalf("encrypted local backup missing: %v", err)
	}
	if len(encryptedBytes) == 0 || bytes.HasPrefix(encryptedBytes, []byte("PGDMP")) {
		t.Fatalf("local artifact does not look encrypted (len=%d)", len(encryptedBytes))
	}
	offsiteBytes, err := os.ReadFile(filepath.Join(offsiteDir, label))
	if err != nil {
		t.Fatalf("off-site artifact missing: %v", err)
	}
	if !bytes.Equal(encryptedBytes, offsiteBytes) {
		t.Fatal("off-site artifact differs from the local encrypted backup")
	}

	// The restore drill must fetch from the off-site copy, not from the local artifact.
	if err := os.Remove(localEncrypted); err != nil {
		t.Fatalf("remove local encrypted artifact: %v", err)
	}

	// Missing owner-supplied commands fail closed before writing anything.
	missingFile := filepath.Join(t.TempDir(), "missing.dump.enc")
	out, err = runScript(t, map[string]string{
		"INSTEADLY_TEST_BACKUP_DSN":    sourceDSN,
		"INSTEADLY_BACKUP_CRYPT_CMD":   "",
		"INSTEADLY_BACKUP_OFFSITE_CMD": offsiteCmd,
	}, "pg-backup-encrypted.sh", "--file", missingFile, "--offsite-label", label, "--dsn-env", "INSTEADLY_TEST_BACKUP_DSN")
	if err == nil {
		t.Fatalf("encrypted backup without an encryption command succeeded: %s", out)
	}
	if _, statErr := os.Stat(missingFile); statErr == nil {
		t.Fatal("failed encrypted backup left a file behind")
	}
	out, err = runScript(t, map[string]string{
		"INSTEADLY_TEST_BACKUP_DSN":  sourceDSN,
		"INSTEADLY_BACKUP_CRYPT_CMD": cryptCmd,
	}, "pg-backup-encrypted.sh", "--file", missingFile, "--offsite-label", label, "--dsn-env", "INSTEADLY_TEST_BACKUP_DSN")
	if err == nil {
		t.Fatalf("encrypted backup without an off-site command succeeded: %s", out)
	}
	if _, statErr := os.Stat(missingFile); statErr == nil {
		t.Fatal("failed off-site backup left a file behind")
	}
	out, err = runScript(t, map[string]string{
		"INSTEADLY_TEST_BACKUP_DSN":    sourceDSN,
		"INSTEADLY_BACKUP_CRYPT_CMD":   cryptCmd,
		"INSTEADLY_BACKUP_OFFSITE_CMD": offsiteCmd,
		"INSTEADLY_TEST_OFFSITE_DIR":   offsiteDir,
		"INSTEADLY_TEST_BACKUP_KEY":    "",
	}, "pg-backup-encrypted.sh", "--file", missingFile, "--offsite-label", label, "--dsn-env", "INSTEADLY_TEST_BACKUP_DSN")
	if err == nil {
		t.Fatalf("encrypted backup without a key succeeded: %s", out)
	}
	if _, statErr := os.Stat(missingFile); statErr == nil {
		t.Fatal("missing-key backup left a file behind")
	}

	restoreTmp := t.TempDir()
	restoreEnv := map[string]string{
		"INSTEADLY_TEST_RESTORE_DSN":   encryptedDSN,
		"INSTEADLY_BACKUP_CRYPT_CMD":   cryptCmd,
		"INSTEADLY_BACKUP_OFFSITE_CMD": offsiteCmd,
		"INSTEADLY_TEST_OFFSITE_DIR":   offsiteDir,
		"INSTEADLY_TEST_BACKUP_KEY":    key,
		"TMPDIR":                       restoreTmp,
	}
	out, err = runScript(t, restoreEnv, "pg-restore-encrypted.sh",
		"--offsite-label", label, "--dsn-env", "INSTEADLY_TEST_RESTORE_DSN")
	if err == nil {
		t.Fatalf("encrypted restore without --confirm succeeded: %s", out)
	}

	// Authenticated encryption must fail closed on tamper, wrong key and missing key:
	// no restore, no temporary plaintext left behind and no secret in output.
	offsiteFile := filepath.Join(offsiteDir, label)
	tampered := append([]byte(nil), encryptedBytes...)
	tampered[len(tampered)/2] ^= 0xff
	if err := os.WriteFile(offsiteFile, tampered, 0o600); err != nil {
		t.Fatalf("write tampered artifact: %v", err)
	}
	out, err = runScript(t, restoreEnv, "pg-restore-encrypted.sh",
		"--offsite-label", label, "--confirm", "--dsn-env", "INSTEADLY_TEST_RESTORE_DSN")
	if err == nil {
		t.Fatalf("encrypted restore accepted tampered ciphertext: %s", out)
	}
	assertRestoreRefused(t, ctx, encryptedDSN, restoreTmp, out, key, encryptedDSN)

	if err := os.WriteFile(offsiteFile, encryptedBytes, 0o600); err != nil {
		t.Fatalf("restore original artifact: %v", err)
	}
	out, err = runScript(t, map[string]string{
		"INSTEADLY_TEST_RESTORE_DSN":   encryptedDSN,
		"INSTEADLY_BACKUP_CRYPT_CMD":   cryptCmd,
		"INSTEADLY_BACKUP_OFFSITE_CMD": offsiteCmd,
		"INSTEADLY_TEST_OFFSITE_DIR":   offsiteDir,
		"INSTEADLY_TEST_BACKUP_KEY":    "synthetic-wrong-key",
		"TMPDIR":                       restoreTmp,
	}, "pg-restore-encrypted.sh", "--offsite-label", label, "--confirm", "--dsn-env", "INSTEADLY_TEST_RESTORE_DSN")
	if err == nil {
		t.Fatalf("encrypted restore accepted the wrong key: %s", out)
	}
	assertRestoreRefused(t, ctx, encryptedDSN, restoreTmp, out, "synthetic-wrong-key", encryptedDSN)

	out, err = runScript(t, map[string]string{
		"INSTEADLY_TEST_RESTORE_DSN":   encryptedDSN,
		"INSTEADLY_BACKUP_CRYPT_CMD":   cryptCmd,
		"INSTEADLY_BACKUP_OFFSITE_CMD": offsiteCmd,
		"INSTEADLY_TEST_OFFSITE_DIR":   offsiteDir,
		"INSTEADLY_TEST_BACKUP_KEY":    "",
		"TMPDIR":                       restoreTmp,
	}, "pg-restore-encrypted.sh", "--offsite-label", label, "--confirm", "--dsn-env", "INSTEADLY_TEST_RESTORE_DSN")
	if err == nil {
		t.Fatalf("encrypted restore without a key succeeded: %s", out)
	}
	assertRestoreRefused(t, ctx, encryptedDSN, restoreTmp, out, "", encryptedDSN)

	out, err = runScript(t, restoreEnv, "pg-restore-encrypted.sh",
		"--offsite-label", label, "--confirm", "--dsn-env", "INSTEADLY_TEST_RESTORE_DSN")
	if err != nil {
		t.Fatalf("encrypted restore failed: %v: %s", err, out)
	}
	if entries, err := os.ReadDir(restoreTmp); err != nil || len(entries) != 0 {
		t.Fatalf("successful restore left temp entries: %v, %v", entries, err)
	}
	if strings.Contains(out, encryptedDSN) || strings.Contains(out, "synthetic-local-password") || strings.Contains(out, key) {
		t.Fatalf("encrypted restore output leaked a secret: %s", out)
	}

	target, err := pgx.Connect(ctx, encryptedDSN)
	if err != nil {
		t.Fatalf("connect encrypted target: %v", err)
	}
	defer func() { _ = target.Close(ctx) }()
	rows, err := target.Query(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		t.Fatalf("encrypted target migrations: %v", err)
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
	want := []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}
	if !reflect.DeepEqual(versions, want) {
		t.Fatalf("encrypted restore migrations = %v, want %v", versions, want)
	}
	wantTables, err := pgstore.ExpectedTableCount()
	if err != nil {
		t.Fatalf("expected table count: %v", err)
	}
	var tables int
	if err := target.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE'`).Scan(&tables); err != nil {
		t.Fatalf("encrypted target table count: %v", err)
	}
	if tables != wantTables || tables != 49 {
		t.Fatalf("encrypted target tables = %d, want %d (compiled expected 49)", tables, wantTables)
	}
	var syntheticUser int
	if err := target.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = 'synthetic-encrypted-drill@example.test'`).Scan(&syntheticUser); err != nil {
		t.Fatalf("encrypted target synthetic user: %v", err)
	}
	if syntheticUser != 1 {
		t.Fatalf("restored synthetic user count = %d, want 1", syntheticUser)
	}

	// A second restore into the now non-empty target is refused by --require-empty
	// without changing data.
	var before int
	if err := target.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&before); err != nil {
		t.Fatal(err)
	}
	out, err = runScript(t, restoreEnv, "pg-restore-encrypted.sh",
		"--offsite-label", label, "--confirm", "--dsn-env", "INSTEADLY_TEST_RESTORE_DSN")
	if err == nil {
		t.Fatalf("encrypted restore into a non-empty target succeeded: %s", out)
	}
	var after int
	if err := target.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("refused encrypted restore changed users: %d -> %d", before, after)
	}
}

func assertRestoreRefused(t *testing.T, ctx context.Context, dsn, tmpDir, output, secret, targetDSN string) {
	t.Helper()
	var tables int
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect refused target: %v", err)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE'`).Scan(&tables); err != nil {
		_ = conn.Close(ctx)
		t.Fatalf("refused target table count: %v", err)
	}
	_ = conn.Close(ctx)
	if tables != 0 {
		t.Fatalf("failed restore changed the target: %d tables", tables)
	}
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		t.Fatalf("read restore temp dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("failed restore left temporary plaintext: %v", entries)
	}
	for _, forbidden := range []string{dsn, secret, targetDSN} {
		if forbidden != "" && strings.Contains(output, forbidden) {
			t.Fatalf("failed restore output leaked a secret: %s", output)
		}
	}
}
