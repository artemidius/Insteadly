//go:build postgres

package postgres_test

import (
	"context"
	"fmt"
	"net/url"
	"reflect"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	pgstore "github.com/artemidius/insteadly/internal/adapters/storage/postgres"
)

// TestStage7ECleanStoreAndTableCount runs the controlled production checks against a
// fresh synthetic database, then seeds the exact demo/test markers and proves every
// clean-store counter refuses it. No production credentials or data are used.
func TestStage7ECleanStoreAndTableCount(t *testing.T) {
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, testDSN)
	if err != nil {
		t.Fatalf("connect admin: %v", err)
	}
	dbName := fmt.Sprintf("stage7e_clean_%d", time.Now().UnixNano())
	quotedDB := pgx.Identifier{dbName}.Sanitize()
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+quotedDB); err != nil {
		_ = admin.Close(ctx)
		t.Fatalf("create clean-store database: %v", err)
	}
	t.Cleanup(func() {
		conn, err := pgx.Connect(context.Background(), testDSN)
		if err != nil {
			return
		}
		defer func() { _ = conn.Close(context.Background()) }()
		_, _ = conn.Exec(context.Background(), "DROP DATABASE IF EXISTS "+quotedDB+" WITH (FORCE)")
	})
	_ = admin.Close(ctx)

	parsed, err := url.Parse(testDSN)
	if err != nil {
		t.Fatalf("parse test dsn: %v", err)
	}
	parsed.Path = "/" + dbName
	dsn := parsed.String()
	store, err := pgstore.New(ctx, pgstore.Config{DSN: dsn})
	if err != nil {
		t.Fatalf("open clean-store database: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if err := store.Migrate(ctx); err != nil {
		t.Fatalf("migrate clean-store database: %v", err)
	}

	wantVersions, err := pgstore.ExpectedMigrationVersions()
	if err != nil {
		t.Fatalf("expected versions: %v", err)
	}
	versions, err := store.AppliedMigrationVersions(ctx)
	if err != nil {
		t.Fatalf("applied versions: %v", err)
	}
	if !reflect.DeepEqual(versions, wantVersions) {
		t.Fatalf("applied versions = %v, want %v", versions, wantVersions)
	}
	wantTables, err := pgstore.ExpectedTableCount()
	if err != nil {
		t.Fatalf("expected table count: %v", err)
	}
	tables, err := store.TableCount(ctx)
	if err != nil {
		t.Fatalf("table count: %v", err)
	}
	if tables != wantTables || tables != 47 {
		t.Fatalf("table count = %d, want %d (compiled expected 47)", tables, wantTables)
	}
	counts, err := store.CleanStoreCounts(ctx)
	if err != nil {
		t.Fatalf("clean-store counts: %v", err)
	}
	if !counts.Clean() {
		t.Fatalf("fresh migrated store is not clean: %+v", counts)
	}

	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("connect clean-store database: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	seed := []string{
		`INSERT INTO users (id, email, password_hash, created_at)
			VALUES ('demo-clean-user', 'demo-seed@example.test', 'synthetic-not-a-hash', now())`,
		`INSERT INTO purchases
			(id, user_id, offer_id, offer_version, market_id, market_timezone, credits, validity_months,
			 price_minor, currency, tax_treatment, stripe_price_id, status, idempotency_key, created_at, updated_at, mode)
			VALUES ('demo-clean-purchase', 'demo-clean-user', 'calls-5', 'v1', 'at-vienna', 'Europe/Vienna', 5, 1,
			 399, 'EUR', 'inclusive', 'price_test_demo', 'checkout_pending', 'clean-demo-key', now(), now(), 'test')`,
		`INSERT INTO credit_lots
			(id, user_id, source, offer_id, offer_version, market_id, market_timezone, credits_granted,
			 expires_at, granted_by, grant_reason, created_at)
			VALUES ('demo-clean-lot', 'demo-clean-user', 'admin_grant', 'demo-grant', 'demo-provisional-1',
			 'at-vienna', 'Europe/Vienna', 5, now() + interval '30 days', 'demo-seeder',
			 'demo.mode=mock demo grant — not a purchase', now())`,
		`INSERT INTO credit_ledger_entries
			(id, user_id, lot_id, kind, credits, actor, reason, idempotency_key, created_at)
			VALUES ('demo-clean-ledger', 'demo-clean-user', 'demo-clean-lot', 'grant', 5, 'demo-seeder',
			 'demo.mode=mock demo grant — not a purchase', 'demo-seed:demo-clean-user', now())`,
		`INSERT INTO call_cards
			(id, user_id, market_id, locale, status, revision, target_mode, target_max_credit_spend,
			 card, created_at, updated_at)
			VALUES ('demo-clean-card', 'demo-clean-user', 'at-vienna', 'en', 'draft', 1, 'any_suitable', 1,
			 '{"reason":"Demo draft request — sample data only","preferences":{"notes":"demo-seed:demo-clean-user"}}'::jsonb,
			 now(), now())`,
		`INSERT INTO call_requests
			(id, card_id, user_id, market_id, target_mode, target_max_credit_spend, call_language,
			 authorization_attested, authorized_at, status, confirmed_at, created_at, updated_at)
			VALUES ('demo-clean-request', 'demo-clean-card', 'demo-clean-user', 'at-vienna', 'any_suitable', 1,
			 'de', true, now(), 'confirmed', now(), now(), now())`,
		`INSERT INTO appointments
			(id, user_id, request_id, practice_id, starts_at, ends_at, timezone, confirmation_reference,
			 status, created_at, updated_at)
			VALUES ('demo-clean-appointment', 'demo-clean-user', 'demo-clean-request', 'demo-practice',
			 now(), now() + interval '30 minutes', 'Europe/Vienna', 'DEMO-CLEAN', 'confirmed', now(), now())`,
		`INSERT INTO notification_events
			(id, user_id, kind, subject_type, subject_id, outcome, occurred_at, created_at, dedupe_key)
			VALUES ('demo-clean-notification', 'demo-clean-user', 'call_outcome', 'call_request',
			 'demo-clean-request', 'booked', now(), now(), 'demo-clean-dedupe')`,
		`INSERT INTO directory_practices
			(id, market_id, name, phone_e164, address_line1, postal_code, city, country_code,
			 languages, specialty_codes, opening_hours, source_name, source_url, source_license,
			 last_verified_at, verification_status, is_synthetic)
			VALUES ('demo-clean-practice', 'at-vienna', 'Demo Practice', '+43000000000', 'Demo Street 1',
			 '1010', 'Vienna', 'AT', ARRAY['de'], ARRAY['general'], '{}'::jsonb, 'fixture',
			 'https://example.test', 'fixture', now(), 'synthetic_fixture', true)`,
		`INSERT INTO directory_doctors
			(id, practice_id, display_name, specialty_codes, languages, source_name, source_url,
			 source_license, last_verified_at, verification_status, is_synthetic)
			VALUES ('demo-clean-doctor', 'demo-clean-practice', 'Demo Doctor', ARRAY['general'], ARRAY['de'],
			 'fixture', 'https://example.test', 'fixture', now(), 'synthetic_fixture', true)`,
	}
	for i, statement := range seed {
		if _, err := conn.Exec(ctx, statement); err != nil {
			t.Fatalf("seed clean-store marker %d: %v", i, err)
		}
	}
	counts, err = store.CleanStoreCounts(ctx)
	if err != nil {
		t.Fatalf("clean-store counts after seed: %v", err)
	}
	want := pgstore.CleanStoreCounts{
		DemoTestAccounts:            1,
		TestModePurchases:           1,
		DemoSeededCreditLots:        1,
		DemoSeededCreditLedger:      1,
		DemoSeededCallCards:         1,
		DemoSeededCallRequests:      1,
		DemoSeededAppointments:      1,
		DemoSeededNotifications:     1,
		SyntheticDirectoryPractices: 1,
		SyntheticDirectoryDoctors:   1,
	}
	if counts != want {
		t.Fatalf("clean-store counts = %+v, want %+v", counts, want)
	}
	if counts.Clean() {
		t.Fatal("seeded demo/test store was reported clean")
	}
}
