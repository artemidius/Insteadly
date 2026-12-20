package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// CleanStoreCounts is the content-free clean-store report for a production database.
// Every counter must be zero before launch. Queries count only; they never select or
// return row data and never mutate the store.
type CleanStoreCounts struct {
	DemoTestAccounts            int `json:"demo_test_accounts"`
	TestModePurchases           int `json:"test_mode_purchases"`
	DemoSeededCreditLots        int `json:"demo_seeded_credit_lots"`
	DemoSeededCreditLedger      int `json:"demo_seeded_credit_ledger"`
	DemoSeededCallCards         int `json:"demo_seeded_call_cards"`
	DemoSeededCallRequests      int `json:"demo_seeded_call_requests"`
	DemoSeededAppointments      int `json:"demo_seeded_appointments"`
	DemoSeededNotifications     int `json:"demo_seeded_notifications"`
	SyntheticDirectoryPractices int `json:"synthetic_directory_practices"`
	SyntheticDirectoryDoctors   int `json:"synthetic_directory_doctors"`
}

// Clean reports whether every clean-store counter is zero.
func (c CleanStoreCounts) Clean() bool {
	return c.DemoTestAccounts == 0 &&
		c.TestModePurchases == 0 &&
		c.DemoSeededCreditLots == 0 &&
		c.DemoSeededCreditLedger == 0 &&
		c.DemoSeededCallCards == 0 &&
		c.DemoSeededCallRequests == 0 &&
		c.DemoSeededAppointments == 0 &&
		c.DemoSeededNotifications == 0 &&
		c.SyntheticDirectoryPractices == 0 &&
		c.SyntheticDirectoryDoctors == 0
}

const demoTestAccountPredicate = `(lower(u.email) LIKE '%@example.test'
	OR lower(u.email) LIKE '%+insteadly-phase6@%'
	OR u.firebase_uid = 'demo-seed-user')`

// CleanStoreCounts runs the read-only production clean-store check. Markers match the
// Stage 6E demo seeder and the documented synthetic Phase 6 test identity; synthetic
// directory fixtures are included because a production store must not contain them.
func (s *Store) CleanStoreCounts(ctx context.Context) (CleanStoreCounts, error) {
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{AccessMode: pgx.ReadOnly})
	if err != nil {
		return CleanStoreCounts{}, fmt.Errorf("postgres: begin clean-store check: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var counts CleanStoreCounts
	err = tx.QueryRow(ctx, `
		SELECT
			(SELECT count(*) FROM users u WHERE `+demoTestAccountPredicate+`),
			(SELECT count(*) FROM purchases WHERE mode = 'test'),
			(SELECT count(*) FROM credit_lots
				WHERE granted_by = 'demo-seeder'
				   OR grant_reason = 'demo.mode=mock demo grant — not a purchase'
				   OR offer_id = 'demo-grant'),
			(SELECT count(*) FROM credit_ledger_entries
				WHERE actor = 'demo-seeder'
				   OR reason = 'demo.mode=mock demo grant — not a purchase'),
			(SELECT count(*) FROM call_cards
				WHERE card->'preferences'->>'notes' LIKE 'demo-seed:%'
				   OR card->>'reason' LIKE 'Demo %'),
			(SELECT count(*) FROM call_requests r
				JOIN call_cards c ON c.id = r.card_id
				WHERE c.card->'preferences'->>'notes' LIKE 'demo-seed:%'
				   OR c.card->>'reason' LIKE 'Demo %'),
			(SELECT count(*) FROM appointments a
				WHERE a.confirmation_reference LIKE 'DEMO-%'
				   OR EXISTS (
					SELECT 1 FROM call_requests r
					JOIN call_cards c ON c.id = r.card_id
					WHERE r.id = a.request_id
					  AND (c.card->'preferences'->>'notes' LIKE 'demo-seed:%'
					       OR c.card->>'reason' LIKE 'Demo %'))),
			(SELECT count(*) FROM notification_events n
				WHERE EXISTS (SELECT 1 FROM users u WHERE u.id = n.user_id AND `+demoTestAccountPredicate+`)
				   OR (n.subject_type = 'call_request' AND EXISTS (
					SELECT 1 FROM call_requests r
					JOIN call_cards c ON c.id = r.card_id
					WHERE r.id = n.subject_id
					  AND (c.card->'preferences'->>'notes' LIKE 'demo-seed:%'
					       OR c.card->>'reason' LIKE 'Demo %')))
				   OR (n.subject_type = 'credit_lot' AND EXISTS (
					SELECT 1 FROM credit_lots l
					WHERE l.id = n.subject_id
					  AND (l.granted_by = 'demo-seeder'
					       OR l.grant_reason = 'demo.mode=mock demo grant — not a purchase'
					       OR l.offer_id = 'demo-grant')))),
			(SELECT count(*) FROM directory_practices WHERE is_synthetic),
			(SELECT count(*) FROM directory_doctors WHERE is_synthetic)
	`).Scan(
		&counts.DemoTestAccounts,
		&counts.TestModePurchases,
		&counts.DemoSeededCreditLots,
		&counts.DemoSeededCreditLedger,
		&counts.DemoSeededCallCards,
		&counts.DemoSeededCallRequests,
		&counts.DemoSeededAppointments,
		&counts.DemoSeededNotifications,
		&counts.SyntheticDirectoryPractices,
		&counts.SyntheticDirectoryDoctors,
	)
	if err != nil {
		return CleanStoreCounts{}, fmt.Errorf("postgres: clean-store counts: %w", err)
	}
	return counts, nil
}

// Ping is the read-only readiness probe used by the loopback /readyz endpoint. It
// selects no rows and never migrates.
func (s *Store) Ping(ctx context.Context) error {
	if err := s.pool.Ping(ctx); err != nil {
		return fmt.Errorf("postgres: unreachable")
	}
	return nil
}

// MigrationSetMatches reports whether the applied migration set is exactly the compiled
// set. It reads schema_migrations only; the startup gate separately requires the exact
// table count and clean-store state.
func (s *Store) MigrationSetMatches(ctx context.Context) error {
	expected, err := ExpectedMigrationVersions()
	if err != nil {
		return fmt.Errorf("postgres: expected migrations: %w", err)
	}
	applied, err := s.AppliedMigrationVersions(ctx)
	if err != nil {
		return fmt.Errorf("migrations: schema_migrations is missing or unreadable")
	}
	if migrationSetKey(applied) != migrationSetKey(expected) {
		return fmt.Errorf("migrations: applied set %s does not match compiled set %s", migrationSetKey(applied), migrationSetKey(expected))
	}
	return nil
}

// VerifyProductionReady enforces the controlled production migration contract without
// mutating the database. Production startup and operator CLIs call it instead of
// Migrate: pending migrations are applied only by cmd/insteadly-migrate --apply after
// an approved backup, baseline confirmation and clean-store check.
func (s *Store) VerifyProductionReady(ctx context.Context) error {
	expected, err := ExpectedMigrationVersions()
	if err != nil {
		return fmt.Errorf("postgres: expected migrations: %w", err)
	}
	expectedTables, err := ExpectedTableCount()
	if err != nil {
		return fmt.Errorf("postgres: expected table count: %w", err)
	}
	applied, err := s.AppliedMigrationVersions(ctx)
	if err != nil {
		return fmt.Errorf("migrations: schema_migrations is missing or unreadable; production startup does not auto-migrate; use insteadly-migrate --apply after an approved backup")
	}
	if migrationSetKey(applied) != migrationSetKey(expected) {
		return fmt.Errorf("migrations: applied set %s does not match compiled set %s; production startup does not auto-migrate; use insteadly-migrate --apply after an approved backup", migrationSetKey(applied), migrationSetKey(expected))
	}
	tables, err := s.TableCount(ctx)
	if err != nil {
		return fmt.Errorf("migrations: table count is unreadable: %w", err)
	}
	if tables != expectedTables {
		return fmt.Errorf("migrations: table count %d does not match expected compiled count %d; production startup does not migrate", tables, expectedTables)
	}
	counts, err := s.CleanStoreCounts(ctx)
	if err != nil {
		return fmt.Errorf("clean-store: counts are unreadable: %w", err)
	}
	if !counts.Clean() {
		return fmt.Errorf("clean-store: production store contains demo/test data; stop and let the owner decide")
	}
	return nil
}

// TableCount returns the number of public base tables, including schema_migrations.
func (s *Store) TableCount(ctx context.Context) (int, error) {
	var count int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables
		WHERE table_schema = current_schema() AND table_type = 'BASE TABLE'`).Scan(&count); err != nil {
		return 0, fmt.Errorf("postgres: table count: %w", err)
	}
	return count, nil
}
