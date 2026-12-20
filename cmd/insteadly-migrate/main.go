// Command insteadly-migrate is the Stage 7E controlled operator migration path for the
// production Postgres store. It is read-only by default (--check or --clean-store) and
// only the explicit --apply flag mutates the store. It prints safe versions and counts
// only: never row data, DSNs or secrets.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/adapters/storage/postgres"
	"github.com/artemidius/insteadly/internal/core/config"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "insteadly-migrate:", err)
		os.Exit(1)
	}
}

type options struct {
	check      bool
	cleanStore bool
	apply      bool
}

func parseArgs(args []string) (options, error) {
	fs := flag.NewFlagSet("insteadly-migrate", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	var opts options
	fs.BoolVar(&opts.check, "check", false, "read-only exact migration-set, table-count and clean-store check")
	fs.BoolVar(&opts.cleanStore, "clean-store", false, "read-only clean-store counts only")
	fs.BoolVar(&opts.apply, "apply", false, "apply pending compiled migrations after verifying a known clean baseline")
	if err := fs.Parse(args); err != nil {
		return options{}, err
	}
	if fs.NArg() != 0 {
		return options{}, errors.New("usage: insteadly-migrate <--check|--clean-store|--apply>")
	}
	actions := 0
	for _, enabled := range []bool{opts.check, opts.cleanStore, opts.apply} {
		if enabled {
			actions++
		}
	}
	if actions != 1 {
		return options{}, errors.New("usage: insteadly-migrate <--check|--clean-store|--apply> (exactly one action)")
	}
	return opts, nil
}

func versionList(versions []int) string {
	if len(versions) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(versions))
	for _, version := range versions {
		parts = append(parts, fmt.Sprintf("%d", version))
	}
	return strings.Join(parts, ",")
}

func printCleanStore(w io.Writer, counts postgres.CleanStoreCounts, prefix string) {
	fmt.Fprintf(w, "%sclean=%t\n", prefix, counts.Clean())
	fmt.Fprintf(w, "%sdemo_test_accounts=%d\n", prefix, counts.DemoTestAccounts)
	fmt.Fprintf(w, "%stest_mode_purchases=%d\n", prefix, counts.TestModePurchases)
	fmt.Fprintf(w, "%sdemo_seeded_credit_lots=%d\n", prefix, counts.DemoSeededCreditLots)
	fmt.Fprintf(w, "%sdemo_seeded_credit_ledger=%d\n", prefix, counts.DemoSeededCreditLedger)
	fmt.Fprintf(w, "%sdemo_seeded_call_cards=%d\n", prefix, counts.DemoSeededCallCards)
	fmt.Fprintf(w, "%sdemo_seeded_call_requests=%d\n", prefix, counts.DemoSeededCallRequests)
	fmt.Fprintf(w, "%sdemo_seeded_appointments=%d\n", prefix, counts.DemoSeededAppointments)
	fmt.Fprintf(w, "%sdemo_seeded_notifications=%d\n", prefix, counts.DemoSeededNotifications)
	fmt.Fprintf(w, "%ssynthetic_directory_practices=%d\n", prefix, counts.SyntheticDirectoryPractices)
	fmt.Fprintf(w, "%ssynthetic_directory_doctors=%d\n", prefix, counts.SyntheticDirectoryDoctors)
}

func sameVersions(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func isSubset(applied, expected []int) bool {
	expectedSet := make(map[int]bool, len(expected))
	for _, version := range expected {
		expectedSet[version] = true
	}
	for _, version := range applied {
		if !expectedSet[version] {
			return false
		}
	}
	return true
}

func run(args []string, stdout, stderr io.Writer) error {
	opts, err := parseArgs(args)
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	if cfg.Storage.Provider != "postgres" {
		return errors.New("storage: insteadly-migrate requires storage.provider=postgres")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	store, err := postgres.New(ctx, postgres.Config{DSN: cfg.Storage.Postgres.DSN})
	if err != nil {
		return errors.New("storage: postgres is unreachable")
	}
	defer func() { _ = store.Close() }()

	expected, err := postgres.ExpectedMigrationVersions()
	if err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	expectedTables, err := postgres.ExpectedTableCount()
	if err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	tables, err := store.TableCount(ctx)
	if err != nil {
		return errors.New("storage: table count is unreadable")
	}

	if opts.cleanStore {
		if tables == 0 {
			return errors.New("clean-store: the store has no schema")
		}
		counts, err := store.CleanStoreCounts(ctx)
		if err != nil {
			return errors.New("clean-store: counts are unreadable")
		}
		fmt.Fprintln(stdout, "mode=clean-store")
		fmt.Fprintf(stdout, "migrations.expected=%s\n", versionList(expected))
		fmt.Fprintf(stdout, "migrations.expected_tables=%d\n", expectedTables)
		fmt.Fprintf(stdout, "migrations.tables=%d\n", tables)
		printCleanStore(stdout, counts, "clean_store.")
		if !counts.Clean() {
			return errors.New("clean-store: the store is not clean; stop and let the owner decide, do not delete data")
		}
		fmt.Fprintln(stdout, "clean_store_check=ok")
		return nil
	}

	if opts.check {
		applied, appliedErr := store.AppliedMigrationVersions(ctx)
		counts, countsErr := store.CleanStoreCounts(ctx)
		fmt.Fprintln(stdout, "mode=check")
		fmt.Fprintf(stdout, "migrations.expected=%s\n", versionList(expected))
		fmt.Fprintf(stdout, "migrations.expected_tables=%d\n", expectedTables)
		fmt.Fprintf(stdout, "migrations.tables=%d\n", tables)
		if appliedErr != nil {
			fmt.Fprintln(stdout, "migrations.applied=unreadable")
			return errors.New("migrations: schema_migrations is missing or unreadable")
		}
		fmt.Fprintf(stdout, "migrations.applied=%s\n", versionList(applied))
		if countsErr != nil {
			return errors.New("clean-store: counts are unreadable")
		}
		printCleanStore(stdout, counts, "clean_store.")
		if !sameVersions(applied, expected) {
			return fmt.Errorf("migrations: applied set %s does not match compiled set %s", versionList(applied), versionList(expected))
		}
		if tables != expectedTables {
			return fmt.Errorf("migrations: table count %d does not match compiled set count %d", tables, expectedTables)
		}
		if !counts.Clean() {
			return errors.New("clean-store: the store is not clean; stop and let the owner decide, do not delete data")
		}
		fmt.Fprintln(stdout, "migration_check=ok")
		return nil
	}

	// Explicit --apply: require a known, exact baseline state (or the compiled state)
	// before mutating, and verify the exact final set/table count/clean-store after.
	applied, err := store.AppliedMigrationVersions(ctx)
	if tables == 0 {
		applied = []int{}
	} else if err != nil {
		return errors.New("migrations: schema_migrations is missing or unreadable")
	}
	fmt.Fprintln(stdout, "mode=apply")
	fmt.Fprintf(stdout, "migrations.expected=%s\n", versionList(expected))
	fmt.Fprintf(stdout, "migrations.expected_tables=%d\n", expectedTables)
	fmt.Fprintf(stdout, "migrations.applied_before=%s\n", versionList(applied))
	fmt.Fprintf(stdout, "migrations.tables_before=%d\n", tables)
	if !isSubset(applied, expected) {
		return fmt.Errorf("migrations: applied set %s contains versions outside the compiled set", versionList(applied))
	}
	beforeTables, known := postgres.ExpectedTableCountForVersions(applied)
	if !known {
		return fmt.Errorf("migrations: applied set %s is not a recorded baseline; stop for owner review", versionList(applied))
	}
	if tables != beforeTables {
		return fmt.Errorf("migrations: table count %d for applied set %s is not the expected baseline %d", tables, versionList(applied), beforeTables)
	}
	if tables > 0 {
		counts, err := store.CleanStoreCounts(ctx)
		if err != nil {
			return errors.New("clean-store: counts are unreadable")
		}
		printCleanStore(stdout, counts, "clean_store.before.")
		if !counts.Clean() {
			return errors.New("clean-store: the store is not clean before migration; stop and let the owner decide")
		}
	}
	if sameVersions(applied, expected) {
		fmt.Fprintln(stdout, "migrations.pending=none")
		fmt.Fprintln(stdout, "migration_apply=already-current")
		return nil
	}
	if err := store.Migrate(ctx); err != nil {
		return fmt.Errorf("migrations: apply failed: %w", err)
	}
	appliedAfter, err := store.AppliedMigrationVersions(ctx)
	if err != nil {
		return errors.New("migrations: post-apply migration state is unreadable")
	}
	tablesAfter, err := store.TableCount(ctx)
	if err != nil {
		return errors.New("storage: post-apply table count is unreadable")
	}
	countsAfter, err := store.CleanStoreCounts(ctx)
	if err != nil {
		return errors.New("clean-store: post-apply counts are unreadable")
	}
	fmt.Fprintf(stdout, "migrations.applied_after=%s\n", versionList(appliedAfter))
	fmt.Fprintf(stdout, "migrations.tables_after=%d\n", tablesAfter)
	printCleanStore(stdout, countsAfter, "clean_store.after.")
	if !sameVersions(appliedAfter, expected) {
		return fmt.Errorf("migrations: post-apply set %s does not match compiled set %s", versionList(appliedAfter), versionList(expected))
	}
	if tablesAfter != expectedTables {
		return fmt.Errorf("migrations: post-apply table count %d does not match compiled set count %d", tablesAfter, expectedTables)
	}
	if !countsAfter.Clean() {
		return errors.New("clean-store: the store is not clean after migration; stop for owner review")
	}
	fmt.Fprintln(stdout, "migration_apply=complete")
	return nil
}
