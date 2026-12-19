//go:build postgres

package postgres_test

import (
	"context"
	"reflect"
	"testing"

	pgstore "github.com/artemidius/insteadly/internal/adapters/storage/postgres"
)

func TestStage5CReadOnlyMigrationState(t *testing.T) {
	store := newTestStore(t)
	ctx := context.Background()
	applied, err := store.AppliedMigrationVersions(ctx)
	if err != nil {
		t.Fatalf("AppliedMigrationVersions: %v", err)
	}
	want, err := pgstore.ExpectedMigrationVersions()
	if err != nil {
		t.Fatalf("ExpectedMigrationVersions: %v", err)
	}
	if !reflect.DeepEqual(applied, want) {
		t.Fatalf("applied migration versions = %v, want %v", applied, want)
	}
	for _, v := range applied {
		if v == 3 {
			t.Fatal("reserved version 3 is unexpectedly applied")
		}
	}
	// A second read must not mutate anything (no migration/table creation).
	again, err := store.AppliedMigrationVersions(ctx)
	if err != nil {
		t.Fatalf("second AppliedMigrationVersions: %v", err)
	}
	if !reflect.DeepEqual(again, applied) {
		t.Fatalf("migration state changed between reads: %v -> %v", applied, again)
	}
}
