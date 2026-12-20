package app

import (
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
	"github.com/artemidius/insteadly/internal/core/support"
	"github.com/artemidius/insteadly/internal/publicsite"
)

const appRetentionApprovalJSON = `{
  "policy_version": "synthetic-app-approved-retention-1",
  "terms_version": "synthetic-app-terms-final-1",
  "privacy_version": "synthetic-app-privacy-final-1",
  "deletion_confirmation": "none",
  "approved_by": "synthetic-owner",
  "approved_at": "2026-12-20T10:00:00Z"
}`

func writeApprovedRetentionPolicy(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "synthetic-approved-retention-policy.json")
	body := `{
	  "version": "synthetic-app-approved-retention-1",
	  "retention": {
	    "transcript_segments": {"mode": "record_expiry"},
	    "call_health": {"period": "P30D"},
	    "notifications": {"period": "P30D"},
	    "email_suppressions": {"period": "P30D"},
	    "legal_acceptances": {"period": "P365D", "on_account_deletion": "delete"},
	    "data_rights_records": {"period": "P365D"},
	    "support_request": {"retain": false},
	    "support_audit": {"retain": true},
	    "financial_records": {"purge": false}
	  },
	  "export": {"include_support_audit_summaries": true, "include_support_requests": false, "include_third_party_speech": false}
	}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeApprovedRetentionApproval(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "synthetic-retention-approval.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// withSyntheticFinalLegal substitutes the 7A legal gate and final legal status so a
// production composition can be exercised with a synthetic final fixture. The concrete
// legal content and gate keep their own tests; this seam only proves app wiring.
func withSyntheticFinalLegal(t *testing.T) {
	t.Helper()
	oldValidateGates := validateProductionGates
	oldValidateLegal := validateProductionLegal
	oldFinal := finalLegalDocument
	validateProductionGates = func(config.Config) error { return nil }
	validateProductionLegal = func(*publicsite.Site) error { return nil }
	finalLegalDocument = func(_ *publicsite.Site, _ string, id string) publicsite.LegalDocumentStatus {
		version := "synthetic-app-terms-final-1"
		if id == "privacy" {
			version = "synthetic-app-privacy-final-1"
		}
		return publicsite.LegalDocumentStatus{ID: id, Version: version, Final: true}
	}
	t.Cleanup(func() {
		validateProductionGates = oldValidateGates
		validateProductionLegal = oldValidateLegal
		finalLegalDocument = oldFinal
	})
}

func TestApprovedProductionRetentionGateWiresExportWorkersAndSupportDeletion(t *testing.T) {
	withSyntheticFinalLegal(t)
	stubIdentityBuilder(t)
	cfg := firebaseAppConfig(t)
	cfg.Environment = "production"
	cfg.Retention = config.Retention{
		Enabled: true, PolicyFile: writeApprovedRetentionPolicy(t),
		ApprovalFile: writeApprovedRetentionApproval(t, appRetentionApprovalJSON),
		Tick:         time.Hour, Batch: 10, AccountDeletionTick: time.Hour,
	}
	a, err := New(cfg)
	if err != nil {
		t.Fatalf("New with synthetic approved retention gate: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = a.Close(ctx)
		_ = a.CloseStorage()
	})
	if a.DataPrivacy == nil || a.DataPrivacy.Gate == nil || !a.DataPrivacy.Gate.Valid() {
		t.Fatalf("DataPrivacy gate not open: %+v", a.DataPrivacy)
	}

	store, err := local.New(cfg.Storage.Local.Dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UTC()
	old := now.AddDate(0, -3, 0)
	user, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "approved-retention-user", Email: "approved-retention@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.EnqueueNotification(ctx, domain.NotificationEvent{
		ID: domain.NewNotificationEventID(), UserID: user.ID, Kind: domain.NotificationCallOutcome,
		SubjectType: domain.NotificationSubjectCallRequest, SubjectID: "synthetic-approved-retention",
		Outcome: domain.NotifyOutcomeBooked, OccurredAt: old, CreatedAt: old,
		DedupeKey: "synthetic-approved-retention-event",
	}, ports.NotificationChannels{InApp: true}); err != nil {
		t.Fatal(err)
	}
	requests := &support.Service{Store: store, Users: store, MaxGrantTTL: time.Hour}
	_, _, err = requests.SubmitRequest(ctx, support.RequestInput{
		UserID: user.ID, Category: domain.SupportCategoryPrivacy,
		Message: "SYNTHETIC_APPROVED_RETENTION_SUPPORT", IdempotencyKey: "approved-retention-support",
	})
	if err != nil {
		t.Fatal(err)
	}

	data, _, err := a.DataPrivacy.Export(ctx, user.ID)
	if err != nil {
		t.Fatalf("approved export: %v", err)
	}
	if !strings.Contains(string(data), `"format_version": "3"`) ||
		!strings.Contains(string(data), `"include_support_audit_summaries": true`) {
		t.Fatalf("approved export document = %s", data)
	}

	run, err := a.DataPrivacy.RunRetention(ctx, "synthetic-operator", "synthetic approved gate")
	if err != nil {
		t.Fatalf("approved RunRetention: %v", err)
	}
	if run.Counts[domain.DataClassNotifications] == 0 {
		t.Fatalf("approved retention did not delete the old notification: %+v", run.Counts)
	}

	if _, err := store.CreateOrGetDeletionRequest(ctx, user.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteIdentityDeletion(ctx, user.ID, now); err != nil {
		t.Fatal(err)
	}
	processed, err := a.DataPrivacy.ProcessDeletions(ctx, 10)
	if err != nil || processed != 1 {
		t.Fatalf("approved ProcessDeletions = %d, %v", processed, err)
	}
	req, steps, err := a.DataPrivacy.DeletionStatus(ctx, user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if req.DataState != domain.DeletionDataCompleted {
		t.Fatalf("deletion state = %s", req.DataState)
	}
	supportDeleted, supportAuditRetained := false, false
	for _, step := range steps {
		if step.DataClass == domain.DataClassSupportRequests {
			supportDeleted = step.State == domain.DeletionStepDone && step.RowsDeleted == 1
		}
		if step.DataClass == domain.DataClassSupportAudit {
			supportAuditRetained = step.State == domain.DeletionStepRetained && step.RowsRetained > 0
		}
	}
	if !supportDeleted || !supportAuditRetained {
		t.Fatalf("approved support deletion proof = %+v deleted=%v audit=%v", steps, supportDeleted, supportAuditRetained)
	}
	if n, err := store.CountUserClass(ctx, user.ID, domain.DataClassSupportRequests); err != nil || n != 0 {
		t.Fatalf("support requests after approved deletion = %d, %v", n, err)
	}
	if rows, err := store.ListSupportRequestEventsForUser(ctx, user.ID, 10); err != nil || len(rows) == 0 {
		t.Fatalf("support request events lost after approved deletion: %d, %v", len(rows), err)
	}
}

func TestProductionRetentionGateRejectsMismatchedApprovalInComposition(t *testing.T) {
	withSyntheticFinalLegal(t)
	stubIdentityBuilder(t)
	cfg := firebaseAppConfig(t)
	cfg.Environment = "production"
	body := strings.Replace(appRetentionApprovalJSON, "synthetic-app-privacy-final-1", "different-privacy-version", 1)
	cfg.Retention = config.Retention{
		Enabled: true, PolicyFile: writeApprovedRetentionPolicy(t),
		ApprovalFile: writeApprovedRetentionApproval(t, body),
		Tick:         time.Hour, Batch: 10, AccountDeletionTick: time.Hour,
	}
	if _, err := New(cfg); err == nil || !strings.Contains(err.Error(), "privacy_version does not match") {
		t.Fatalf("mismatched approved composition error = %v", err)
	}
}
