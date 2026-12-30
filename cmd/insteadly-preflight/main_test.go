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
	corecredits "github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

const notificationPolicyJSON = `{
  "version": "synthetic-preflight-notify-1",
  "defaults": {
    "call_outcomes": {"email": false, "in_app": true},
    "credit_expiry": {"email": false, "in_app": true}
  }
}`

const retentionApprovalJSON = `{
  "policy_version": "synthetic-preflight-retention-1",
  "terms_version": "synthetic-preflight-terms-final-1",
  "privacy_version": "synthetic-preflight-privacy-final-1",
  "deletion_confirmation": "none",
  "approved_by": "synthetic-owner",
  "approved_at": "2026-12-20T10:00:00Z"
}`

const retentionPolicyJSON = `{
  "version": "synthetic-preflight-retention-1",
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

func writePolicy(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func runPreflight(t *testing.T) (string, error) {
	t.Helper()
	var out, errBuf bytes.Buffer
	err := run(nil, &out, &errBuf)
	return out.String(), err
}

func parseLines(t *testing.T, output string) map[string]string {
	t.Helper()
	lines := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("malformed preflight line %q", line)
		}
		lines[key] = value
	}
	return lines
}

func TestPreflightEmptyLocalStoreIsReadOnlyAndSafe(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", dir)
	output, err := runPreflight(t)
	if err != nil {
		t.Fatalf("preflight: %v\n%s", err, output)
	}
	lines := parseLines(t, output)
	want := map[string]string{
		"storage.provider":                       "local",
		"storage.reachable":                      "true",
		"migrations.expected":                    "1,2,4,5,6,7,8,9,10,11,12,13,14,15,16,17,18,19,20",
		"migrations.expected_tables":             "49",
		"migrations.applied":                     "not-applicable-local",
		"migrations.tables":                      "not-applicable-local",
		"migrations.version3_present":            "false",
		"clean_store.clean":                      "not-applicable-local",
		"notifications.enabled":                  "false",
		"notifications.email_provider":           "off",
		"notifications.email_key_configured":     "false",
		"retention.enabled":                      "false",
		"retention.approval_file_configured":     "false",
		"retention.approval_policy_version":      "none",
		"support.enabled":                        "false",
		"backup.marker_file_configured":          "false",
		"backup.max_age":                         "0s",
		"rate_limits.trusted_proxies_configured": "false",
		"owner_gate.signoff":                     "required",
		"pilot_status":                           "preflight_only_not_launched",
		"local_preflight":                        "ok",
	}
	for key, value := range want {
		if got := lines[key]; got != value {
			t.Errorf("%s = %q, want %q", key, got, value)
		}
	}
	if lines["calls.dialing_enabled"] != "false" || lines["calls.cancel_active"] != "false" {
		t.Errorf("call switch = %q/%q, want fail-closed off", lines["calls.dialing_enabled"], lines["calls.cancel_active"])
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("preflight mutated the local directory: %v", entries)
	}
}

func TestPreflightReportsSeededCountsPoliciesAndGates(t *testing.T) {
	dir := t.TempDir()
	store, err := local.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now().UTC()
	user, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "preflight-user", Email: "preflight-user@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	admin, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "preflight-admin", Email: "preflight-admin@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	agent, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "preflight-agent", Email: "preflight-agent@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range []domain.SupportOperator{
		{UserID: admin.ID, Role: domain.SupportRolePrivacyAdmin, Status: domain.SupportStatusActive, CreatedAt: now, CreatedBy: "test"},
		{UserID: agent.ID, Role: domain.SupportRoleSupportAgent, Status: domain.SupportStatusActive, CreatedAt: now, CreatedBy: "test"},
	} {
		if err := store.UpsertSupportOperator(ctx, op); err != nil {
			t.Fatal(err)
		}
	}
	activeGrant := domain.SupportGrant{
		ID: domain.NewSupportGrantID(), OperatorUserID: agent.ID, SubjectType: domain.SupportSubjectCallRequest,
		SubjectID: "synthetic-request-1", Scope: domain.SupportScopeMetadata, TicketRef: "T-1",
		Reason: "synthetic preflight", CreatedByUserID: admin.ID, CreatedAt: now, ExpiresAt: now.Add(time.Hour),
	}
	expiredGrant := domain.SupportGrant{
		ID: domain.NewSupportGrantID(), OperatorUserID: agent.ID, SubjectType: domain.SupportSubjectCallRequest,
		SubjectID: "synthetic-request-2", Scope: domain.SupportScopeMetadata, TicketRef: "T-2",
		Reason: "synthetic preflight", CreatedByUserID: admin.ID, CreatedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(-time.Hour),
	}
	for _, grant := range []domain.SupportGrant{activeGrant, expiredGrant} {
		if err := store.CreateSupportGrant(ctx, grant); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := store.EnqueueNotification(ctx, domain.NotificationEvent{
		ID: domain.NewNotificationEventID(), UserID: user.ID, Kind: domain.NotificationCallOutcome,
		SubjectType: domain.NotificationSubjectCallRequest, SubjectID: "synthetic-request-1",
		Outcome: domain.NotifyOutcomeBooked, OccurredAt: now, CreatedAt: now,
		DedupeKey: "preflight-pending-event",
	}, ports.NotificationChannels{Email: true}); err != nil {
		t.Fatal(err)
	}
	pastClock := now.Add(-2 * time.Hour)
	credits := &corecredits.Service{Store: store, Now: func() time.Time { return pastClock }}
	if _, err := credits.GrantAdmin(ctx, corecredits.AdminGrantInput{
		UserID: user.ID, Credits: 1, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna",
		ExpiresAt: now.Add(-45 * time.Minute), Actor: "test", Reason: "synthetic preflight",
		IdempotencyKey: "preflight-due-lot",
	}); err != nil {
		t.Fatal(err)
	}
	completed := now
	if err := store.CreateRetentionRun(ctx, domain.RetentionRun{
		ID: domain.NewRetentionRunID(), PolicyVersion: "synthetic-preflight-retention-1",
		StartedAt: now.Add(-time.Minute), CompletedAt: &completed, State: domain.RetentionRunCompleted,
		Actor: "test",
	}); err != nil {
		t.Fatal(err)
	}
	hold := domain.RetentionHold{
		ID: domain.NewRetentionHoldID(), UserID: string(user.ID), DataClass: domain.DataClassCallHealth,
		ReasonCode: "synthetic_hold", TicketRef: "T-3", Actor: "test", PlacedAt: now,
	}
	if err := store.CreateRetentionHold(ctx, hold); err != nil {
		t.Fatal(err)
	}
	blocked, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "preflight-blocked", Email: "preflight-blocked@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateOrGetDeletionRequest(ctx, blocked.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteIdentityDeletion(ctx, blocked.ID, now); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateDeletionState(ctx, blocked.ID, domain.DeletionDataBlocked, "legal_hold", "synthetic-preflight-retention-1", now); err != nil {
		t.Fatal(err)
	}

	t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", dir)
	t.Setenv("INSTEADLY_NOTIFICATIONS_POLICY_FILE", writePolicy(t, "notifications.json", notificationPolicyJSON))
	t.Setenv("INSTEADLY_RETENTION_POLICY_FILE", writePolicy(t, "retention.json", retentionPolicyJSON))
	t.Setenv("INSTEADLY_RETENTION_APPROVAL_FILE", writePolicy(t, "retention-approval.json", retentionApprovalJSON))
	t.Setenv("INSTEADLY_CREDIT_EXPIRY_INTERVAL", "30s")
	t.Setenv("INSTEADLY_METRICS_ENABLED", "true")
	t.Setenv("INSTEADLY_METRICS_ADDR", "127.0.0.1:19090")
	marker := filepath.Join(t.TempDir(), "backup.marker")
	t.Setenv("INSTEADLY_BACKUP_MARKER_FILE", marker)
	t.Setenv("INSTEADLY_BACKUP_MAX_AGE", "24h")
	t.Setenv("INSTEADLY_RATE_LIMITS_TRUSTED_PROXIES", "127.0.0.1/32")
	output, err := runPreflight(t)
	if err != nil {
		t.Fatalf("preflight: %v\n%s", err, output)
	}
	lines := parseLines(t, output)
	want := map[string]string{
		"notifications.policy_version":           "synthetic-preflight-notify-1",
		"notifications.credit_expiry_interval":   "30s",
		"notifications.outbox.pending":           "1",
		"notifications.outbox.state.pending":     "1",
		"credits.due_lot_users":                  "1",
		"retention.policy_version":               "synthetic-preflight-retention-1",
		"retention.approval_file_configured":     "true",
		"retention.approval_policy_version":      "synthetic-preflight-retention-1",
		"retention.last_run_state":               "completed",
		"retention.last_run_policy_version":      "synthetic-preflight-retention-1",
		"retention.active_holds":                 "1",
		"retention.deletions.blocked":            "1",
		"support.operators.active":               "2",
		"support.grants.active":                  "1",
		"support.grants.expired":                 "1",
		"metrics.enabled":                        "true",
		"metrics.addr":                           "127.0.0.1:19090",
		"backup.marker_file_configured":          "true",
		"backup.max_age":                         "24h0m0s",
		"rate_limits.trusted_proxies_configured": "true",
		"local_preflight":                        "ok",
	}
	for key, value := range want {
		if got := lines[key]; got != value {
			t.Errorf("%s = %q, want %q", key, got, value)
		}
	}
	if lines["notifications.outbox.oldest_pending"] == "none" {
		t.Error("pending outbox has no oldest time")
	}
	for _, forbidden := range []string{"preflight-user@example.test", "synthetic preflight", "notifications.json", "retention.json"} {
		if strings.Contains(output, forbidden) {
			t.Errorf("preflight output leaks %q", forbidden)
		}
	}
}

func TestPreflightReportsResendProviderPresenceOnly(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", dir)
	t.Setenv("INSTEADLY_NOTIFICATIONS_ENABLED", "true")
	t.Setenv("INSTEADLY_NOTIFICATIONS_POLICY_FILE", writePolicy(t, "notifications.json", notificationPolicyJSON))
	t.Setenv("INSTEADLY_NOTIFICATIONS_EMAIL_PROVIDER", "resend")
	t.Setenv("INSTEADLY_NOTIFICATIONS_EMAIL_FROM", "contact@insteadly.org")
	t.Setenv("INSTEADLY_NOTIFICATIONS_EMAIL_HASH_KEY", "sentinel-hash-key")
	t.Setenv("INSTEADLY_RESEND_API_KEY", "sentinel-resend-key")
	t.Setenv("INSTEADLY_PUBLIC_SITE_ORIGIN", "https://insteadly.org")
	output, err := runPreflight(t)
	if err != nil {
		t.Fatalf("preflight: %v\n%s", err, output)
	}
	lines := parseLines(t, output)
	if lines["notifications.email_provider"] != "resend" || lines["notifications.email_key_configured"] != "true" {
		t.Errorf("resend presence = %q / %q", lines["notifications.email_provider"], lines["notifications.email_key_configured"])
	}
	for _, forbidden := range []string{"sentinel-resend-key", "sentinel-hash-key"} {
		if strings.Contains(output, forbidden) {
			t.Errorf("preflight output leaked %q", forbidden)
		}
	}
}

func TestPreflightFailsClosedOnMissingOrInvalidLocalPrerequisites(t *testing.T) {
	t.Run("missing storage directory", func(t *testing.T) {
		t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", filepath.Join(t.TempDir(), "absent"))
		if _, err := runPreflight(t); err == nil {
			t.Fatal("missing local storage was accepted")
		}
	})
	t.Run("invalid notification policy", func(t *testing.T) {
		t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", t.TempDir())
		t.Setenv("INSTEADLY_NOTIFICATIONS_POLICY_FILE", writePolicy(t, "bad.json", `{"version":"v1"}`))
		if _, err := runPreflight(t); err == nil {
			t.Fatal("invalid notification policy was accepted")
		}
	})
	t.Run("invalid retention policy", func(t *testing.T) {
		t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", t.TempDir())
		t.Setenv("INSTEADLY_RETENTION_POLICY_FILE", writePolicy(t, "bad.json", `{"version":"v1","retention":{}}`))
		if _, err := runPreflight(t); err == nil {
			t.Fatal("invalid retention policy was accepted")
		}
	})
	t.Run("invalid retention approval", func(t *testing.T) {
		t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", t.TempDir())
		t.Setenv("INSTEADLY_RETENTION_POLICY_FILE", writePolicy(t, "retention.json", retentionPolicyJSON))
		t.Setenv("INSTEADLY_RETENTION_APPROVAL_FILE", writePolicy(t, "bad-approval.json", `{"policy_version":"x"}`))
		if _, err := runPreflight(t); err == nil || !strings.Contains(err.Error(), "retention approval") {
			t.Fatalf("invalid retention approval error = %v", err)
		}
	})
	t.Run("notifications enabled without policy", func(t *testing.T) {
		t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", t.TempDir())
		t.Setenv("INSTEADLY_NOTIFICATIONS_ENABLED", "true")
		if _, err := runPreflight(t); err == nil {
			t.Fatal("notifications without a policy file were accepted")
		}
	})
}

func TestCheckTableCountRequiresExactCompiledCount(t *testing.T) {
	if err := checkTableCount(49, 49); err != nil {
		t.Fatalf("exact table count rejected: %v", err)
	}
	for _, actual := range []int{0, 44, 46, 48} {
		if err := checkTableCount(49, actual); err == nil {
			t.Fatalf("table count %d was accepted for expected 49", actual)
		}
	}
}

func TestCheckMigrationSetRejectsGapMismatchAndVersion3(t *testing.T) {
	expected := []int{1, 2, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20}
	if err := checkMigrationSet(expected, expected); err != nil {
		t.Fatalf("exact expected set rejected: %v", err)
	}
	if err := checkMigrationSet(expected, []int{1, 2, 4, 5, 6, 7, 8, 9, 10}); err == nil {
		t.Fatal("missing migration was accepted")
	}
	if err := checkMigrationSet(expected, []int{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14}); err == nil {
		t.Fatal("reserved version 3 was accepted")
	}
	if err := checkMigrationSet(expected, append(append([]int{}, expected...), 21)); err == nil {
		t.Fatal("extra applied migration was accepted")
	}
	if err := checkMigrationSet([]int{1, 2, 3}, []int{1, 2, 3}); err == nil {
		t.Fatal("reserved version 3 in the compiled set was accepted")
	}
}
