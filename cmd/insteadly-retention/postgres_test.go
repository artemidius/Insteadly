//go:build postgres

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/publicsite"
	"github.com/artemidius/insteadly/internal/testutil/pgtest"
)

// TestProductionRetentionCLIDoesNotAutoMigrate proves the production retention CLI
// verifies the compiled schema instead of applying pending migrations.
func TestProductionRetentionCLIDoesNotAutoMigrate(t *testing.T) {
	admin := pgtest.Start(t)
	baseline := pgtest.CreateDatabase(t, admin, "retention_baseline")
	pgtest.ApplyBaselineThrough16(t, baseline)
	compiled := pgtest.CreateDatabase(t, admin, "retention_compiled")
	pgtest.MigrateCompiled(t, compiled)

	policyPath := filepath.Join(t.TempDir(), "synthetic-retention-policy.json")
	policy := `{
	  "version": "synthetic-cli-postgres-1",
	  "retention": {
	    "transcript_segments": {"mode": "record_expiry"},
	    "call_health": {"period": "P30D"},
	    "notifications": {"period": "P30D"},
	    "email_suppressions": {"period": "P30D"},
	    "legal_acceptances": {"period": "P365D", "on_account_deletion": "delete"},
	    "data_rights_records": {"period": "P365D"},
	    "support_request": {"retain": true},
	    "support_audit": {"retain": true},
	    "financial_records": {"purge": false}
	  },
	  "export": {"include_support_audit_summaries": false, "include_support_requests": false, "include_third_party_speech": false}
	}`
	if err := os.WriteFile(policyPath, []byte(policy), 0o600); err != nil {
		t.Fatal(err)
	}
	approvalPath := filepath.Join(t.TempDir(), "synthetic-retention-approval.json")
	approval := `{
	  "policy_version": "synthetic-cli-postgres-1",
	  "terms_version": "synthetic-cli-terms-final-1",
	  "privacy_version": "synthetic-cli-privacy-final-1",
	  "deletion_confirmation": "none",
	  "approved_by": "synthetic-owner",
	  "approved_at": "2026-12-20T10:00:00Z"
	}`
	if err := os.WriteFile(approvalPath, []byte(approval), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{
		Environment: "production",
		Storage:     config.Storage{Provider: "postgres", Postgres: config.Postgres{DSN: baseline}},
		Retention: config.Retention{
			Enabled: true, PolicyFile: policyPath, ApprovalFile: approvalPath,
			Tick: 3600000000000, Batch: 10, AccountDeletionTick: 3600000000000,
		},
	}
	oldLoad := loadRetentionConfig
	loadRetentionConfig = func() (config.Config, error) { return cfg, nil }
	oldValidate := validateRetentionLegal
	validateRetentionLegal = func(*publicsite.Site) error { return nil }
	oldFinal := finalRetentionLegalDocument
	finalRetentionLegalDocument = func(_ *publicsite.Site, _ string, id string) publicsite.LegalDocumentStatus {
		version := "synthetic-cli-terms-final-1"
		if id == "privacy" {
			version = "synthetic-cli-privacy-final-1"
		}
		return publicsite.LegalDocumentStatus{ID: id, Version: version, Final: true}
	}
	t.Cleanup(func() {
		loadRetentionConfig = oldLoad
		validateRetentionLegal = oldValidate
		finalRetentionLegalDocument = oldFinal
	})

	var out, errBuf bytes.Buffer
	err := run([]string{"plan"}, &out, &errBuf)
	if err == nil || !strings.Contains(err.Error(), "does not auto-migrate") {
		t.Fatalf("production retention CLI against baseline error = %v", err)
	}
	pgtest.AssertState(t, baseline, []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}, 44)

	cfg.Storage.Postgres.DSN = compiled
	out.Reset()
	errBuf.Reset()
	if err := run([]string{"plan"}, &out, &errBuf); err != nil {
		t.Fatalf("production retention CLI on compiled store: %v", err)
	}
	pgtest.AssertState(t, compiled, []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}, 49)
}
