package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/publicsite"
)

func setupRetentionCLI(t *testing.T) (*local.Store, domain.User, domain.User, time.Time) {
	t.Helper()
	dir := t.TempDir()
	policyPath := filepath.Join(t.TempDir(), "synthetic-retention-policy.json")
	body := `{
	  "version": "synthetic-cli-test-1",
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
	if err := os.WriteFile(policyPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", dir)
	t.Setenv("INSTEADLY_RETENTION_POLICY_FILE", policyPath)
	store, err := local.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UTC()
	user, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "cli-retention", Email: "cli-retention@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.EnqueueNotification(ctx, domain.NotificationEvent{
		ID: domain.NewNotificationEventID(), UserID: user.ID, Kind: domain.NotificationCallOutcome,
		SubjectType: domain.NotificationSubjectCallRequest, SubjectID: "request-cli",
		Outcome: domain.NotifyOutcomeBooked, OccurredAt: now.AddDate(0, -3, 0),
		CreatedAt: now.AddDate(0, -3, 0), DedupeKey: "cli-old-event",
	}, ports.NotificationChannels{InApp: true}); err != nil {
		t.Fatal(err)
	}
	admin, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "cli-retention-admin", Email: "cli-retention-admin@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSupportOperator(ctx, domain.SupportOperator{
		UserID: admin.ID, Role: domain.SupportRolePrivacyAdmin, Status: domain.SupportStatusActive,
		CreatedAt: now, CreatedBy: "synthetic-test",
	}); err != nil {
		t.Fatal(err)
	}
	return store, user, admin, now
}

func TestRetentionCLIPlanApplyHoldsAndDeletionStatus(t *testing.T) {
	store, user, admin, _ := setupRetentionCLI(t)
	actor := string(admin.ID)
	var out, errBuf bytes.Buffer
	if err := run([]string{"plan", "-user", string(user.ID)}, &out, &errBuf); err != nil {
		t.Fatalf("plan: %v", err)
	}
	if !strings.Contains(out.String(), "dry_run=true") || !strings.Contains(out.String(), "class=notifications action=delete candidates=1") {
		t.Fatalf("plan output = %q", out.String())
	}
	if err := run([]string{"run", "-actor", "op", "-reason", "synthetic"}, &out, &errBuf); err == nil {
		t.Fatal("run without --apply succeeded")
	}
	out.Reset()
	if err := run([]string{"hold", "add", "-user", string(user.ID), "-class", "notifications",
		"-reason-code", "legal_matter", "-ticket", "ticket-1", "-actor", "op", "-reason", "synthetic"}, &out, &errBuf); err == nil {
		t.Fatal("self-asserted hold actor succeeded")
	}
	if err := run([]string{"hold", "add", "-user", string(user.ID), "-class", "notifications",
		"-reason-code", "legal_matter", "-ticket", "ticket-1", "-actor", actor, "-reason", "synthetic"}, &out, &errBuf); err != nil {
		t.Fatalf("hold add: %v", err)
	}
	holdID := strings.TrimPrefix(strings.Fields(out.String())[0], "hold=")
	if err := run([]string{"run", "--apply", "-actor", actor, "-reason", "synthetic"}, &out, &errBuf); err != nil {
		t.Fatalf("run apply: %v", err)
	}
	events, err := store.ListNotificationEventsForUser(context.Background(), user.ID, 10)
	if err != nil || len(events) != 1 {
		t.Fatalf("held notification deleted: %d, %v", len(events), err)
	}
	if err := run([]string{"hold", "release", "-id", holdID, "-actor", actor, "-reason", "closed"}, &out, &errBuf); err != nil {
		t.Fatalf("hold release: %v", err)
	}
	if err := run([]string{"run", "--apply", "-actor", actor, "-reason", "synthetic"}, &out, &errBuf); err != nil {
		t.Fatalf("run apply after release: %v", err)
	}
	events, _ = store.ListNotificationEventsForUser(context.Background(), user.ID, 10)
	if len(events) != 0 {
		t.Fatalf("notifications remain after release: %d", len(events))
	}
	if err := run([]string{"hold", "list", "-all", "-actor", actor}, &out, &errBuf); err != nil {
		t.Fatalf("hold list: %v", err)
	}
	if !strings.Contains(out.String(), "status=released") {
		t.Fatalf("hold list = %q", out.String())
	}
	// Deletion status is safe proof only.
	ctx := context.Background()
	if _, err := store.CreateOrGetDeletionRequest(ctx, user.ID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteIdentityDeletion(ctx, user.ID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := run([]string{"deletion", "status", "-user", string(user.ID)}, &out, &errBuf); err != nil {
		t.Fatalf("deletion status: %v", err)
	}
	if !strings.Contains(out.String(), "user="+string(user.ID)) || !strings.Contains(out.String(), "data_state=") {
		t.Fatalf("deletion status output = %q", out.String())
	}
}

func TestRetentionCLIRequiresPolicy(t *testing.T) {
	var out, errBuf bytes.Buffer
	t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", t.TempDir())
	t.Setenv("INSTEADLY_RETENTION_POLICY_FILE", "")
	if err := run([]string{"plan"}, &out, &errBuf); err == nil {
		t.Fatal("plan without a policy file succeeded")
	}
}

func TestRetentionHoldRequiresActiveAllowlistedPrivacyAdminAndNotSelf(t *testing.T) {
	store, user, admin, now := setupRetentionCLI(t)
	ctx := context.Background()
	agent, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "cli-retention-agent", Email: "cli-retention-agent@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpsertSupportOperator(ctx, domain.SupportOperator{
		UserID: agent.ID, Role: domain.SupportRoleSupportAgent, Status: domain.SupportStatusActive,
		CreatedAt: now, CreatedBy: "synthetic-test",
	}); err != nil {
		t.Fatal(err)
	}
	revoked, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "cli-retention-revoked", Email: "cli-retention-revoked@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	tRevoked := now.Add(-time.Hour)
	if err := store.UpsertSupportOperator(ctx, domain.SupportOperator{
		UserID: revoked.ID, Role: domain.SupportRolePrivacyAdmin, Status: domain.SupportStatusRevoked,
		CreatedAt: now.Add(-2 * time.Hour), CreatedBy: "synthetic-test", RevokedAt: &tRevoked, RevokedBy: "synthetic-test",
	}); err != nil {
		t.Fatal(err)
	}
	var out, errBuf bytes.Buffer
	base := []string{"hold", "add", "-user", string(user.ID), "-class", "notifications",
		"-reason-code", "legal_matter", "-ticket", "ticket-1", "-reason", "synthetic"}
	for name, actor := range map[string]string{
		"missing":       "",
		"unallowlisted": "not-an-operator",
		"support":       string(agent.ID),
		"revoked":       string(revoked.ID),
	} {
		args := append(append([]string{}, base...), "-actor", actor)
		if err := run(args, &out, &errBuf); err == nil {
			t.Fatalf("%s actor was accepted for hold add", name)
		}
	}
	// Self actors are refused even when the actor is a privacy admin.
	if err := run(append(append([]string{}, base...), "-user", string(admin.ID), "-actor", string(admin.ID)), &out, &errBuf); err == nil {
		t.Fatal("self hold actor was accepted")
	}
	// A valid admin can add and list; release still requires an allowlisted admin.
	if err := run(append(append([]string{}, base...), "-actor", string(admin.ID)), &out, &errBuf); err != nil {
		t.Fatalf("admin hold add: %v", err)
	}
	holdID := strings.TrimPrefix(strings.Fields(out.String())[0], "hold=")
	if err := run([]string{"hold", "list", "-actor", string(agent.ID)}, &out, &errBuf); err == nil {
		t.Fatal("non-privacy-admin hold list succeeded")
	}
	if err := run([]string{"hold", "release", "-id", holdID, "-actor", string(agent.ID), "-reason", "closed"}, &out, &errBuf); err == nil {
		t.Fatal("non-privacy-admin hold release succeeded")
	}
	if err := run([]string{"hold", "release", "-id", holdID, "-actor", string(admin.ID), "-reason", "closed"}, &out, &errBuf); err != nil {
		t.Fatalf("admin hold release: %v", err)
	}
}

func TestRetentionCLIRequiresProductionApproval(t *testing.T) {
	policyPath := filepath.Join(t.TempDir(), "synthetic-retention-policy.json")
	body := `{
	  "version": "synthetic-cli-production-1",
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
	if err := os.WriteFile(policyPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("INSTEADLY_ENVIRONMENT", "production")
	t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", t.TempDir())
	t.Setenv("INSTEADLY_RETENTION_POLICY_FILE", policyPath)
	t.Setenv("INSTEADLY_RETENTION_APPROVAL_FILE", "")
	t.Setenv("INSTEADLY_AUTH_MODE", "firebase")
	t.Setenv("INSTEADLY_FIREBASE_PROJECT_ID", "demo")
	t.Setenv("INSTEADLY_FIREBASE_API_KEY", "public-test-key")
	t.Setenv("INSTEADLY_FIREBASE_AUTH_DOMAIN", "demo.example.test")
	t.Setenv("INSTEADLY_FIREBASE_APP_ID", "app-id")
	t.Setenv("INSTEADLY_STORAGE_PROVIDER", "postgres")
	t.Setenv("INSTEADLY_POSTGRES_DSN", "postgres://synthetic:synthetic@127.0.0.1:5432/insteadly?sslmode=disable")
	t.Setenv("INSTEADLY_HTTP_PUBLIC_URL", "https://app.example.test")
	var out, errBuf bytes.Buffer
	err := run([]string{"plan"}, &out, &errBuf)
	if err == nil || !strings.Contains(err.Error(), "retention.approval_file") {
		t.Fatalf("production CLI without approval error = %v", err)
	}
}

func TestRetentionCLIApprovedProductionGateAllowsPlanAndRun(t *testing.T) {
	dir := t.TempDir()
	policyPath := filepath.Join(t.TempDir(), "synthetic-approved-cli-policy.json")
	policy := `{
	  "version": "synthetic-cli-approved-1",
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
	approvalPath := filepath.Join(t.TempDir(), "synthetic-approved-cli-approval.json")
	approval := `{
	  "policy_version": "synthetic-cli-approved-1",
	  "terms_version": "synthetic-cli-terms-final-1",
	  "privacy_version": "synthetic-cli-privacy-final-1",
	  "deletion_confirmation": "none",
	  "approved_by": "synthetic-owner",
	  "approved_at": "2026-12-20T10:00:00Z"
	}`
	if err := os.WriteFile(approvalPath, []byte(approval), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := local.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UTC()
	user, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "cli-approved-user", Email: "cli-approved@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.EnqueueNotification(ctx, domain.NotificationEvent{
		ID: domain.NewNotificationEventID(), UserID: user.ID, Kind: domain.NotificationCallOutcome,
		SubjectType: domain.NotificationSubjectCallRequest, SubjectID: "request-cli-approved",
		Outcome: domain.NotifyOutcomeBooked, OccurredAt: now.AddDate(0, -3, 0),
		CreatedAt: now.AddDate(0, -3, 0), DedupeKey: "cli-approved-old-event",
	}, ports.NotificationChannels{InApp: true}); err != nil {
		t.Fatal(err)
	}

	cfg := config.Config{
		Environment: "production",
		Storage:     config.Storage{Provider: "local", Local: config.Local{Dir: dir}},
		Retention: config.Retention{
			Enabled: true, PolicyFile: policyPath, ApprovalFile: approvalPath,
			Tick: time.Hour, Batch: 10, AccountDeletionTick: time.Hour,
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
	if err := run([]string{"plan"}, &out, &errBuf); err != nil {
		t.Fatalf("approved CLI plan: %v (stderr %s)", err, errBuf.String())
	}
	if !strings.Contains(out.String(), "policy_version=synthetic-cli-approved-1") {
		t.Fatalf("approved CLI plan output = %s", out.String())
	}
	out.Reset()
	errBuf.Reset()
	if err := run([]string{"run", "--apply", "--actor", "synthetic-operator", "--reason", "synthetic approved gate"}, &out, &errBuf); err != nil {
		t.Fatalf("approved CLI run: %v (stderr %s)", err, errBuf.String())
	}
	if !strings.Contains(out.String(), "claimed=true") || !strings.Contains(out.String(), "class=notifications deleted=1") {
		t.Fatalf("approved CLI run output = %s", out.String())
	}
}
