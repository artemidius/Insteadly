package postgres

import (
	"reflect"
	"testing"
)

func TestExpectedMigrationSetAndTableCounts(t *testing.T) {
	versions, err := ExpectedMigrationVersions()
	if err != nil {
		t.Fatalf("ExpectedMigrationVersions: %v", err)
	}
	want := []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}
	if !reflect.DeepEqual(versions, want) {
		t.Fatalf("compiled migration set = %v, want %v", versions, want)
	}
	for _, version := range versions {
		if version == 3 {
			t.Fatal("reserved version 3 is present in the compiled set")
		}
	}
	tables, err := ExpectedTableCount()
	if err != nil {
		t.Fatalf("ExpectedTableCount: %v", err)
	}
	if tables != 49 {
		t.Fatalf("compiled table count = %d, want 49 (including schema_migrations)", tables)
	}
	for _, tc := range []struct {
		versions []int
		tables   int
	}{
		{versions: nil, tables: 0},
		{versions: want[:15], tables: 44}, // production 1-16 baseline
		{versions: want[:16], tables: 45},
		{versions: want[:17], tables: 47},
		{versions: want[:18], tables: 47},
		{versions: want, tables: 49},
	} {
		got, ok := ExpectedTableCountForVersions(tc.versions)
		if !ok || got != tc.tables {
			t.Errorf("ExpectedTableCountForVersions(%v) = %d, %v; want %d, true", tc.versions, got, ok, tc.tables)
		}
	}
	if _, ok := ExpectedTableCountForVersions([]int{1, 2, 3}); ok {
		t.Fatal("reserved version 3 got a recorded table count")
	}
	if _, ok := ExpectedTableCountForVersions([]int{1, 2, 4, 5}); ok {
		t.Fatal("unrecorded migration prefix got a recorded table count")
	}
}

func TestCleanStoreCountsRequireEveryCounterZero(t *testing.T) {
	if !(CleanStoreCounts{}).Clean() {
		t.Fatal("empty clean-store report is not clean")
	}
	nonzero := []CleanStoreCounts{
		{DemoTestAccounts: 1},
		{TestModePurchases: 1},
		{DemoSeededCreditLots: 1},
		{DemoSeededCreditLedger: 1},
		{DemoSeededCallCards: 1},
		{DemoSeededCallRequests: 1},
		{DemoSeededAppointments: 1},
		{DemoSeededNotifications: 1},
		{SyntheticDirectoryPractices: 1},
		{SyntheticDirectoryDoctors: 1},
	}
	for i, counts := range nonzero {
		if counts.Clean() {
			t.Errorf("clean-store report with counter %d set was accepted", i)
		}
	}
}
