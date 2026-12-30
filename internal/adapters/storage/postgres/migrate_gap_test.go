//go:build postgres

package postgres

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
)

// TestMigrationRunnerHandlesVersionGap starts from the Stage 1 schema, applies 4, 5 and 6
// while 3 is absent, then adds a synthetic 3 and proves only 3 is newly applied.
func TestMigrationRunnerHandlesVersionGap(t *testing.T) {
	dsn := os.Getenv("INSTEADLY_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("postgres test DSN is only set by the package TestMain")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("pgx.Connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	schema := fmt.Sprintf("stage2_gap_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+quoted+" CASCADE")
	})

	full, err := migrationMap(migrationFS)
	if err != nil {
		t.Fatal(err)
	}
	stage1 := full
	for _, name := range []string{
		"0004_firebase_identity.sql", "0005_directory_call_cards.sql", "0006_purchases_credits.sql",
		"0007_call_requests_scheduling.sql", "0008_transcript_segments.sql",
		"0009_notifications.sql", "0010_support_audit.sql", "0011_retention_deletion.sql",
		"0012_test_phone_verification.sql", "0013_drop_test_phone_verification.sql",
		"0014_purchase_mode.sql", "0015_withdrawals.sql", "0016_withdrawal_refund_attempts.sql",
		"0017_notifications_production.sql", "0018_support_requests.sql", "0019_account_roles.sql",
		"0020_promo_codes.sql",
	} {
		stage1 = withoutMigration(stage1, name)
	}

	run := func(fsys fs.FS) {
		t.Helper()
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, "SET LOCAL search_path TO "+quoted); err != nil {
			t.Fatalf("set search_path: %v", err)
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
			version integer PRIMARY KEY,
			applied_at timestamptz NOT NULL DEFAULT now()
		)`); err != nil {
			t.Fatalf("create schema_migrations: %v", err)
		}
		if err := applyMigrations(ctx, tx, fsys, nil); err != nil {
			t.Fatalf("applyMigrations: %v", err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("commit: %v", err)
		}
	}
	versions := func() []int {
		t.Helper()
		rows, err := conn.Query(ctx, "SELECT version FROM schema_migrations ORDER BY version")
		if err != nil {
			t.Fatalf("list migrations: %v", err)
		}
		defer rows.Close()
		var got []int
		for rows.Next() {
			var version int
			if err := rows.Scan(&version); err != nil {
				t.Fatal(err)
			}
			got = append(got, version)
		}
		return got
	}

	// Apply only the Stage 1 migrations (1,2) into an empty schema.
	if _, err := conn.Exec(ctx, "SET search_path TO "+quoted); err != nil {
		t.Fatal(err)
	}
	run(stage1)
	if got := versions(); !reflect.DeepEqual(got, []int{1, 2}) {
		t.Fatalf("after stage 1 = %v, want [1 2]", got)
	}
	stage5a := withoutMigration(withoutMigration(withoutMigration(withoutMigration(withoutMigration(withoutMigration(withoutMigration(withoutMigration(withoutMigration(withoutMigration(full, "0011_retention_deletion.sql"), "0012_test_phone_verification.sql"), "0013_drop_test_phone_verification.sql"), "0014_purchase_mode.sql"), "0015_withdrawals.sql"), "0016_withdrawal_refund_attempts.sql"), "0017_notifications_production.sql"), "0018_support_requests.sql"), "0019_account_roles.sql"), "0020_promo_codes.sql")
	run(stage5a)
	if got := versions(); !reflect.DeepEqual(got, []int{1, 2, 4, 5, 6, 7, 8, 9, 10}) {
		t.Fatalf("after Stage 5A = %v, want [1 2 4 5 6 7 8 9 10]", got)
	}
	// Applying 5B's 0011, 6C's 0012 and 7B's 0013 changes only new state; 4 keeps its applied_at.
	run(full)
	if got := versions(); !reflect.DeepEqual(got, []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}) {
		t.Fatalf("after Stage 5B/6C/7B = %v, want [1 2 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20]", got)
	}
	var appliedAt4 time.Time
	if err := conn.QueryRow(ctx, "SELECT applied_at FROM schema_migrations WHERE version = 4").Scan(&appliedAt4); err != nil {
		t.Fatalf("read applied_at 4: %v", err)
	}

	// A later reviewed version 3 applies after 4 and leaves 4 alone.
	withSynthetic := withoutMigration(full, "")
	withSynthetic["migrations/0003_reserved_synthetic.sql"] = &fstest.MapFile{
		Data: []byte("CREATE TABLE synthetic_three (id integer);"),
	}
	run(withSynthetic)
	if got := versions(); !reflect.DeepEqual(got, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}) {
		t.Fatalf("after synthetic 3 = %v, want [1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20]", got)
	}
	var after time.Time
	if err := conn.QueryRow(ctx, "SELECT applied_at FROM schema_migrations WHERE version = 4").Scan(&after); err != nil {
		t.Fatal(err)
	}
	if !after.Equal(appliedAt4) {
		t.Errorf("version 4 was re-applied: applied_at changed from %v to %v", appliedAt4, after)
	}
	var syntheticExists bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM information_schema.tables
		WHERE table_schema=$1 AND table_name='synthetic_three')`, schema).Scan(&syntheticExists); err != nil {
		t.Fatal(err)
	}
	if !syntheticExists {
		t.Error("synthetic version 3 SQL was not applied")
	}
}

// TestMigration0013ClearsTestOnlyPhonesAndDropsColumn applies the schema through 0012,
// seeds provider and test-only phone rows, then applies 0013 alone. It proves the
// test-only phone number is cleared before the marker column is dropped while provider
// verification and its phone survive.
func TestMigration0013ClearsTestOnlyPhonesAndDropsColumn(t *testing.T) {
	dsn := os.Getenv("INSTEADLY_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("postgres test DSN is only set by the package TestMain")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("pgx.Connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	schema := fmt.Sprintf("stage7b_0013_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+quoted+" CASCADE")
	})

	full, err := migrationMap(migrationFS)
	if err != nil {
		t.Fatal(err)
	}
	before0013 := withoutMigration(full, "0013_drop_test_phone_verification.sql")
	run := func(fsys fs.FS) {
		t.Helper()
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, "SET LOCAL search_path TO "+quoted); err != nil {
			t.Fatalf("set search_path: %v", err)
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
			version integer PRIMARY KEY,
			applied_at timestamptz NOT NULL DEFAULT now()
		)`); err != nil {
			t.Fatalf("create schema_migrations: %v", err)
		}
		if err := applyMigrations(ctx, tx, fsys, nil); err != nil {
			t.Fatalf("applyMigrations: %v", err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("commit: %v", err)
		}
	}
	run(before0013)
	if _, err := conn.Exec(ctx, "SET search_path TO "+quoted); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO users
		(id, email, created_at, firebase_uid, auth_source, status, email_verified, phone_number, phone_verified_at, test_phone_verified_at)
		VALUES
		('testonly', 'test-only@example.test', now(), 'uid-testonly', 'firebase', 'active', true, '+99900000002', NULL, now()),
		('verified', 'verified@example.test', now(), 'uid-verified', 'firebase', 'active', true, '+43000000001', now(), now()),
		('unmarked', 'unmarked@example.test', now(), 'uid-unmarked', 'firebase', 'active', true, '+43000000002', NULL, NULL)`); err != nil {
		t.Fatalf("seed users: %v", err)
	}
	run(full)

	var markerColumnExists bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_schema=$1 AND table_name='users' AND column_name='test_phone_verified_at')`, schema).Scan(&markerColumnExists); err != nil {
		t.Fatal(err)
	}
	if markerColumnExists {
		t.Error("test_phone_verified_at column still exists after 0013")
	}
	rows, err := conn.Query(ctx, `SELECT id, phone_number, phone_verified_at IS NOT NULL FROM users ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]struct {
		phone    string
		verified bool
	}{}
	for rows.Next() {
		var id string
		var phone *string
		var verified bool
		if err := rows.Scan(&id, &phone, &verified); err != nil {
			t.Fatal(err)
		}
		value := ""
		if phone != nil {
			value = *phone
		}
		got[id] = struct {
			phone    string
			verified bool
		}{phone: value, verified: verified}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if entry := got["testonly"]; entry.phone != "" || entry.verified {
		t.Errorf("test-only phone survived 0013: %+v", entry)
	}
	if entry := got["verified"]; entry.phone != "+43000000001" || !entry.verified {
		t.Errorf("provider-verified phone changed by 0013: %+v", entry)
	}
	if entry := got["unmarked"]; entry.phone != "+43000000002" || entry.verified {
		t.Errorf("unmarked row changed by 0013: %+v", entry)
	}
}

func migrationMap(fsys fs.FS) (fstest.MapFS, error) {
	out := fstest.MapFS{}
	names, err := fs.Glob(fsys, "migrations/*.sql")
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		data, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		out[name] = &fstest.MapFile{Data: data}
	}
	return out, nil
}

func withoutMigration(fsys fstest.MapFS, name string) fstest.MapFS {
	out := fstest.MapFS{}
	for path, file := range fsys {
		if name != "" && strings.HasSuffix(path, name) {
			continue
		}
		out[path] = file
	}
	return out
}

// TestMigration0014BackfillsPurchaseMode proves existing purchases become test rows,
// the mode column is required with no default for new inserts, and live is accepted.
func TestMigration0014BackfillsPurchaseMode(t *testing.T) {
	dsn := os.Getenv("INSTEADLY_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("postgres test DSN is only set by the package TestMain")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("pgx.Connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	schema := fmt.Sprintf("stage7c_0014_%d", time.Now().UnixNano())
	quoted := pgx.Identifier{schema}.Sanitize()
	if _, err := conn.Exec(ctx, "CREATE SCHEMA "+quoted); err != nil {
		t.Fatalf("create schema: %v", err)
	}
	t.Cleanup(func() {
		_, _ = conn.Exec(context.Background(), "DROP SCHEMA IF EXISTS "+quoted+" CASCADE")
	})
	full, err := migrationMap(migrationFS)
	if err != nil {
		t.Fatal(err)
	}
	before0014 := withoutMigration(withoutMigration(withoutMigration(withoutMigration(withoutMigration(withoutMigration(withoutMigration(full, "0014_purchase_mode.sql"), "0015_withdrawals.sql"), "0016_withdrawal_refund_attempts.sql"), "0017_notifications_production.sql"), "0018_support_requests.sql"), "0019_account_roles.sql"), "0020_promo_codes.sql")
	run := func(fsys fs.FS) {
		t.Helper()
		tx, err := conn.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, "SET LOCAL search_path TO "+quoted); err != nil {
			t.Fatalf("set search_path: %v", err)
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
			version integer PRIMARY KEY,
			applied_at timestamptz NOT NULL DEFAULT now()
		)`); err != nil {
			t.Fatalf("create schema_migrations: %v", err)
		}
		if err := applyMigrations(ctx, tx, fsys, nil); err != nil {
			t.Fatalf("applyMigrations: %v", err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("commit: %v", err)
		}
	}
	run(before0014)
	if _, err := conn.Exec(ctx, "SET search_path TO "+quoted); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO users
		(id, email, created_at, firebase_uid, auth_source, status, email_verified)
		VALUES ('legacy-owner', 'legacy@example.test', now(), 'uid-legacy', 'firebase', 'active', true)`); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO purchases
		(id, user_id, offer_id, offer_version, market_id, market_timezone, credits, validity_months,
		 price_minor, currency, tax_treatment, stripe_price_id, status, idempotency_key, created_at, updated_at)
		VALUES ('legacy-purchase', 'legacy-owner', 'calls-5', 'v1', 'at-vienna', 'Europe/Vienna', 5, 1,
		 399, 'EUR', 'inclusive', 'price_test_legacy', 'checkout_pending', 'legacy-key', now(), now())`); err != nil {
		t.Fatalf("seed purchase: %v", err)
	}
	run(full)

	var mode, invoiceURL string
	if err := conn.QueryRow(ctx, `SELECT mode, stripe_invoice_url FROM purchases WHERE id = 'legacy-purchase'`).Scan(&mode, &invoiceURL); err != nil {
		t.Fatalf("read migrated purchase: %v", err)
	}
	if mode != "test" {
		t.Errorf("legacy purchase mode = %q, want test", mode)
	}
	if invoiceURL != "" {
		t.Errorf("legacy purchase invoice_url = %q, want empty", invoiceURL)
	}
	var nullable string
	var defaultValue *string
	if err := conn.QueryRow(ctx, `SELECT is_nullable, column_default FROM information_schema.columns
		WHERE table_schema=$1 AND table_name='purchases' AND column_name='mode'`, schema).Scan(&nullable, &defaultValue); err != nil {
		t.Fatal(err)
	}
	if nullable != "NO" || defaultValue != nil {
		t.Errorf("mode column nullable=%q default=%v, want required with no default", nullable, defaultValue)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO purchases
		(id, user_id, offer_id, offer_version, market_id, market_timezone, credits, validity_months,
		 price_minor, currency, tax_treatment, stripe_price_id, status, idempotency_key, created_at, updated_at)
		VALUES ('no-mode', 'legacy-owner', 'calls-5', 'v1', 'at-vienna', 'Europe/Vienna', 5, 1,
		 399, 'EUR', 'inclusive', 'price_test_legacy', 'checkout_pending', 'no-mode-key', now(), now())`); err == nil {
		t.Error("purchase insert without mode succeeded after 0014")
	}
	if _, err := conn.Exec(ctx, `INSERT INTO purchases
		(id, user_id, offer_id, offer_version, market_id, market_timezone, credits, validity_months,
		 price_minor, currency, tax_treatment, stripe_price_id, status, idempotency_key, created_at, updated_at, mode)
		VALUES ('live-purchase', 'legacy-owner', 'calls-5', 'v1', 'at-vienna', 'Europe/Vienna', 5, 1,
		 399, 'EUR', 'inclusive', 'price_live_legacy', 'checkout_pending', 'live-key', now(), now(), 'live')`); err != nil {
		t.Fatalf("live purchase insert failed: %v", err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO purchases
		(id, user_id, offer_id, offer_version, market_id, market_timezone, credits, validity_months,
		 price_minor, currency, tax_treatment, stripe_price_id, status, idempotency_key, created_at, updated_at, mode)
		VALUES ('bad-mode', 'legacy-owner', 'calls-5', 'v1', 'at-vienna', 'Europe/Vienna', 5, 1,
		 399, 'EUR', 'inclusive', 'price_live_legacy', 'checkout_pending', 'bad-key', now(), now(), 'demo')`); err == nil {
		t.Error("invalid purchase mode insert succeeded after 0014")
	}
}
