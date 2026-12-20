// Command insteadly-preflight is the Stage 5C read-only local readiness report. It opens
// the configured store without creating directories or running migrations, reads status
// counts and reports external owner gates as open. It never calls a provider, mutates
// data or prints secrets or health content.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/adapters/storage/postgres"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/dataprivacy"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/notifications"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "insteadly-preflight:", err)
		os.Exit(1)
	}
}

var emailStates = []domain.EmailOutboxState{
	domain.EmailPending, domain.EmailSending, domain.EmailRetry, domain.EmailSent,
	domain.EmailFailed, domain.EmailSuppressed, domain.EmailCancelled,
}

func versionList(versions []int) string {
	if len(versions) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(versions))
	for _, v := range versions {
		parts = append(parts, fmt.Sprintf("%d", v))
	}
	return strings.Join(parts, ",")
}

// checkMigrationSet requires the exact compiled set, rejects the reserved version-3 gap
// and rejects drift in either direction.
func checkMigrationSet(expected, applied []int) error {
	for _, v := range expected {
		if v == 3 {
			return errors.New("migrations: reserved version 3 is present in the compiled set")
		}
	}
	for _, v := range applied {
		if v == 3 {
			return errors.New("migrations: reserved version 3 is present in schema_migrations")
		}
	}
	if strings.TrimSpace(versionList(expected)) != strings.TrimSpace(versionList(applied)) {
		return fmt.Errorf("migrations: applied set %s does not match expected set %s", versionList(applied), versionList(expected))
	}
	return nil
}

// checkTableCount requires the exact compiled base-table count, including schema_migrations.
func checkTableCount(expected, actual int) error {
	if expected != actual {
		return fmt.Errorf("migrations: table count %d does not match expected compiled count %d", actual, expected)
	}
	return nil
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) != 0 {
		return errors.New("usage: insteadly-preflight (no flags; read-only local readiness report)")
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}

	var notificationPolicyVersion, notificationTemplatesVersion, notificationCatalogVersion string
	if strings.TrimSpace(cfg.Notifications.PolicyFile) != "" {
		policy, err := notifications.LoadPolicy(cfg.Notifications.PolicyFile)
		if err != nil {
			return fmt.Errorf("notifications policy: %w", err)
		}
		notificationPolicyVersion = policy.Version
		notificationTemplatesVersion = policy.TemplatesVersion
		notificationCatalogVersion = policy.ConfirmationCatalogVersion
	}
	var notificationApprovalPolicyVersion string
	if strings.TrimSpace(cfg.Notifications.ApprovalFile) != "" {
		approval, err := notifications.LoadApproval(cfg.Notifications.ApprovalFile)
		if err != nil {
			return fmt.Errorf("notifications approval: %w", err)
		}
		notificationApprovalPolicyVersion = approval.PolicyVersion
	}
	var retentionPolicyVersion string
	if strings.TrimSpace(cfg.Retention.PolicyFile) != "" {
		policy, err := dataprivacy.LoadPolicy(cfg.Retention.PolicyFile)
		if err != nil {
			return fmt.Errorf("retention policy: %w", err)
		}
		retentionPolicyVersion = policy.Version
	}
	var retentionApprovalPolicyVersion string
	if strings.TrimSpace(cfg.Retention.ApprovalFile) != "" {
		approval, err := dataprivacy.LoadApproval(cfg.Retention.ApprovalFile)
		if err != nil {
			return fmt.Errorf("retention approval: %w", err)
		}
		retentionApprovalPolicyVersion = approval.PolicyVersion
	}

	expected, err := postgres.ExpectedMigrationVersions()
	if err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	expectedTables, err := postgres.ExpectedTableCount()
	if err != nil {
		return fmt.Errorf("migrations: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	now := time.Now().UTC()

	var (
		callsStore   ports.CallStore
		notifyStore  ports.NotificationStore
		supportStore ports.SupportStore
		privacyStore ports.DataPrivacyStore
		creditsStore ports.CreditStore
		applied      []int
		tableCount   int
		cleanCounts  postgres.CleanStoreCounts
		closer       io.Closer
	)
	switch cfg.Storage.Provider {
	case "local":
		store, err := local.OpenReadOnly(cfg.Storage.Local.Dir)
		if err != nil {
			return errors.New("storage: local directory is missing or unreadable")
		}
		callsStore = store.CallStore()
		notifyStore = store.NotificationStore()
		supportStore = store.SupportStore()
		privacyStore = store.DataPrivacyStore()
		credits, ok := any(store).(ports.CreditStore)
		if !ok {
			return errors.New("storage: local store has no credit projection")
		}
		creditsStore = credits
	case "postgres":
		store, err := postgres.New(ctx, postgres.Config{DSN: cfg.Storage.Postgres.DSN})
		if err != nil {
			return errors.New("storage: postgres is unreachable")
		}
		closer = store
		callsStore = store.CallStore()
		notifyStore = store.NotificationStore()
		supportStore = store.SupportStore()
		privacyStore = store.DataPrivacyStore()
		credits, ok := any(store).(ports.CreditStore)
		if !ok {
			_ = closer.Close()
			return errors.New("storage: postgres store has no credit projection")
		}
		creditsStore = credits
		applied, err = store.AppliedMigrationVersions(ctx)
		if err != nil {
			_ = closer.Close()
			return errors.New("migrations: schema_migrations is missing or unreadable")
		}
		tableCount, err = store.TableCount(ctx)
		if err != nil {
			_ = closer.Close()
			return errors.New("storage: table count is unreadable")
		}
		cleanCounts, err = store.CleanStoreCounts(ctx)
		if err != nil {
			_ = closer.Close()
			return errors.New("clean-store: counts are unreadable")
		}
	default:
		return fmt.Errorf("storage: unsupported provider %q", cfg.Storage.Provider)
	}
	if closer != nil {
		defer func() { _ = closer.Close() }()
	}

	migrationErr := checkMigrationSet(expected, expected)
	if cfg.Storage.Provider == "postgres" {
		migrationErr = checkMigrationSet(expected, applied)
		if migrationErr == nil {
			migrationErr = checkTableCount(expectedTables, tableCount)
		}
		if migrationErr == nil && !cleanCounts.Clean() {
			migrationErr = errors.New("clean-store: production store contains demo/test data; stop and let the owner decide")
		}
	}
	version3 := false
	for _, v := range applied {
		if v == 3 {
			version3 = true
		}
	}

	control, err := callsStore.ReadCallControl(ctx)
	if err != nil {
		return errors.New("calls: call control is unreadable")
	}
	notificationStatus, err := (&notifications.Service{Store: notifyStore}).Status(ctx)
	if err != nil {
		return errors.New("notifications: outbox status is unreadable")
	}
	operators, err := supportStore.ListSupportOperators(ctx)
	if err != nil {
		return errors.New("support: operator state is unreadable")
	}
	grants, err := supportStore.ListSupportGrants(ctx)
	if err != nil {
		return errors.New("support: grant state is unreadable")
	}
	retentionRuns, err := privacyStore.ListRetentionRuns(ctx, 1)
	if err != nil {
		return errors.New("retention: run state is unreadable")
	}
	holds, err := privacyStore.ListRetentionHolds(ctx, false)
	if err != nil {
		return errors.New("retention: hold state is unreadable")
	}
	awaiting, err := privacyStore.ListDeletionRequestsAwaitingData(ctx, now, 100000)
	if err != nil {
		return errors.New("retention: deletion state is unreadable")
	}
	dueUsers, err := creditsStore.ListUserIDsWithDueLots(ctx, now)
	if err != nil {
		return errors.New("credits: due-lot state is unreadable")
	}

	var activeOperators, revokedOperators, activeGrants, expiredGrants, revokedGrants int
	for _, op := range operators {
		if op.Status == domain.SupportStatusActive {
			activeOperators++
		} else {
			revokedOperators++
		}
	}
	for _, grant := range grants {
		switch {
		case grant.RevokedAt != nil:
			revokedGrants++
		case !grant.ExpiresAt.After(now):
			expiredGrants++
		default:
			activeGrants++
		}
	}
	var pendingDeletions, blockedDeletions, runningDeletions int
	for _, req := range awaiting {
		switch req.DataState {
		case domain.DeletionDataBlocked:
			blockedDeletions++
		case domain.DeletionDataRunning:
			runningDeletions++
		default:
			pendingDeletions++
		}
	}

	fmt.Fprintf(stdout, "environment=%s\n", cfg.Environment)
	fmt.Fprintf(stdout, "storage.provider=%s\n", cfg.Storage.Provider)
	fmt.Fprintln(stdout, "storage.reachable=true")
	fmt.Fprintf(stdout, "migrations.expected=%s\n", versionList(expected))
	fmt.Fprintf(stdout, "migrations.expected_tables=%d\n", expectedTables)
	if cfg.Storage.Provider == "local" {
		fmt.Fprintln(stdout, "migrations.applied=not-applicable-local")
		fmt.Fprintln(stdout, "migrations.tables=not-applicable-local")
		fmt.Fprintln(stdout, "migrations.version3_present=false")
		fmt.Fprintln(stdout, "clean_store.clean=not-applicable-local")
	} else {
		fmt.Fprintf(stdout, "migrations.applied=%s\n", versionList(applied))
		fmt.Fprintf(stdout, "migrations.tables=%d\n", tableCount)
		fmt.Fprintf(stdout, "migrations.version3_present=%t\n", version3)
		fmt.Fprintf(stdout, "clean_store.clean=%t\n", cleanCounts.Clean())
		fmt.Fprintf(stdout, "clean_store.demo_test_accounts=%d\n", cleanCounts.DemoTestAccounts)
		fmt.Fprintf(stdout, "clean_store.test_mode_purchases=%d\n", cleanCounts.TestModePurchases)
		fmt.Fprintf(stdout, "clean_store.demo_seeded_credit_lots=%d\n", cleanCounts.DemoSeededCreditLots)
		fmt.Fprintf(stdout, "clean_store.demo_seeded_credit_ledger=%d\n", cleanCounts.DemoSeededCreditLedger)
		fmt.Fprintf(stdout, "clean_store.demo_seeded_call_cards=%d\n", cleanCounts.DemoSeededCallCards)
		fmt.Fprintf(stdout, "clean_store.demo_seeded_call_requests=%d\n", cleanCounts.DemoSeededCallRequests)
		fmt.Fprintf(stdout, "clean_store.demo_seeded_appointments=%d\n", cleanCounts.DemoSeededAppointments)
		fmt.Fprintf(stdout, "clean_store.demo_seeded_notifications=%d\n", cleanCounts.DemoSeededNotifications)
		fmt.Fprintf(stdout, "clean_store.synthetic_directory_practices=%d\n", cleanCounts.SyntheticDirectoryPractices)
		fmt.Fprintf(stdout, "clean_store.synthetic_directory_doctors=%d\n", cleanCounts.SyntheticDirectoryDoctors)
	}
	fmt.Fprintf(stdout, "calls.dialing_enabled=%t\n", control.DialingEnabled)
	fmt.Fprintf(stdout, "calls.cancel_active=%t\n", control.CancelActive)
	fmt.Fprintf(stdout, "calls.control_updated_at=%s\n", control.UpdatedAt.UTC().Format(time.RFC3339))
	fmt.Fprintf(stdout, "notifications.enabled=%t\n", cfg.Notifications.Enabled)
	fmt.Fprintf(stdout, "notifications.policy_file_configured=%t\n", strings.TrimSpace(cfg.Notifications.PolicyFile) != "")
	fmt.Fprintf(stdout, "notifications.policy_version=%s\n", valueOrNone(notificationPolicyVersion))
	fmt.Fprintf(stdout, "notifications.templates_version=%s\n", valueOrNone(notificationTemplatesVersion))
	fmt.Fprintf(stdout, "notifications.confirmation_catalog_version=%s\n", valueOrNone(notificationCatalogVersion))
	fmt.Fprintf(stdout, "notifications.approval_file_configured=%t\n", strings.TrimSpace(cfg.Notifications.ApprovalFile) != "")
	fmt.Fprintf(stdout, "notifications.approval_policy_version=%s\n", valueOrNone(notificationApprovalPolicyVersion))
	fmt.Fprintf(stdout, "notifications.email_provider=%s\n", cfg.Notifications.EmailProvider)
	fmt.Fprintf(stdout, "notifications.email_key_configured=%t\n", strings.TrimSpace(cfg.Notifications.ResendAPIKey) != "")
	fmt.Fprintf(stdout, "notifications.webhook_secret_configured=%t\n", strings.TrimSpace(cfg.Notifications.ResendWebhookSecret) != "")
	fmt.Fprintf(stdout, "notifications.credit_expiry_interval=%s\n", cfg.Notifications.CreditExpiryInterval.String())
	fmt.Fprintf(stdout, "notifications.outbox.pending=%d\n", notificationStatus.Pending)
	for _, state := range emailStates {
		fmt.Fprintf(stdout, "notifications.outbox.state.%s=%d\n", state, notificationStatus.Email[state])
	}
	oldestPending := ""
	for _, state := range []domain.EmailOutboxState{domain.EmailPending, domain.EmailSending, domain.EmailRetry} {
		at, ok := notificationStatus.Oldest[state]
		if !ok || at.IsZero() {
			continue
		}
		if oldestPending == "" || at.UTC().Format(time.RFC3339) < oldestPending {
			oldestPending = at.UTC().Format(time.RFC3339)
		}
	}
	fmt.Fprintf(stdout, "notifications.outbox.oldest_pending=%s\n", valueOrNone(oldestPending))
	fmt.Fprintf(stdout, "credits.due_lot_users=%d\n", len(dueUsers))
	fmt.Fprintf(stdout, "retention.enabled=%t\n", cfg.Retention.Enabled)
	fmt.Fprintf(stdout, "retention.policy_file_configured=%t\n", strings.TrimSpace(cfg.Retention.PolicyFile) != "")
	fmt.Fprintf(stdout, "retention.policy_version=%s\n", valueOrNone(retentionPolicyVersion))
	fmt.Fprintf(stdout, "retention.approval_file_configured=%t\n", strings.TrimSpace(cfg.Retention.ApprovalFile) != "")
	fmt.Fprintf(stdout, "retention.approval_policy_version=%s\n", valueOrNone(retentionApprovalPolicyVersion))
	if len(retentionRuns) == 0 {
		fmt.Fprintln(stdout, "retention.last_run_state=none")
		fmt.Fprintln(stdout, "retention.last_run_policy_version=none")
		fmt.Fprintln(stdout, "retention.last_run_completed_at=none")
	} else {
		run := retentionRuns[0]
		fmt.Fprintf(stdout, "retention.last_run_state=%s\n", valueOrNone(run.State))
		fmt.Fprintf(stdout, "retention.last_run_policy_version=%s\n", valueOrNone(run.PolicyVersion))
		completed := "none"
		if run.CompletedAt != nil {
			completed = run.CompletedAt.UTC().Format(time.RFC3339)
		}
		fmt.Fprintf(stdout, "retention.last_run_completed_at=%s\n", completed)
	}
	fmt.Fprintf(stdout, "retention.active_holds=%d\n", len(holds))
	fmt.Fprintf(stdout, "retention.deletions.awaiting=%d\n", len(awaiting))
	fmt.Fprintf(stdout, "retention.deletions.pending=%d\n", pendingDeletions)
	fmt.Fprintf(stdout, "retention.deletions.running=%d\n", runningDeletions)
	fmt.Fprintf(stdout, "retention.deletions.blocked=%d\n", blockedDeletions)
	fmt.Fprintf(stdout, "support.enabled=%t\n", cfg.Support.Enabled)
	fmt.Fprintf(stdout, "support.operators.active=%d\n", activeOperators)
	fmt.Fprintf(stdout, "support.operators.revoked=%d\n", revokedOperators)
	fmt.Fprintf(stdout, "support.grants.active=%d\n", activeGrants)
	fmt.Fprintf(stdout, "support.grants.expired=%d\n", expiredGrants)
	fmt.Fprintf(stdout, "support.grants.revoked=%d\n", revokedGrants)
	fmt.Fprintf(stdout, "metrics.enabled=%t\n", cfg.Metrics.Enabled)
	fmt.Fprintf(stdout, "metrics.addr=%s\n", cfg.Metrics.Addr)
	fmt.Fprintf(stdout, "backup.marker_file_configured=%t\n", strings.TrimSpace(cfg.Backup.MarkerFile) != "")
	fmt.Fprintf(stdout, "backup.max_age=%s\n", cfg.Backup.MaxAge.String())
	fmt.Fprintf(stdout, "rate_limits.enabled=%t\n", cfg.RateLimits.Enabled)
	fmt.Fprintf(stdout, "rate_limits.overrides_configured=%t\n", strings.TrimSpace(cfg.RateLimits.JSON) != "")
	fmt.Fprintf(stdout, "rate_limits.trusted_proxies_configured=%t\n", strings.TrimSpace(cfg.RateLimits.TrustedProxies) != "")
	fmt.Fprintf(stdout, "public_site.origin_configured=%t\n", strings.TrimSpace(cfg.PublicSite.Origin) != "")
	fmt.Fprintf(stdout, "public_site.google_verification_configured=%t\n", strings.TrimSpace(cfg.PublicSite.GoogleSiteVerification) != "")
	fmt.Fprintf(stdout, "public_site.bing_verification_configured=%t\n", strings.TrimSpace(cfg.PublicSite.BingSiteVerification) != "")
	fmt.Fprintf(stdout, "public_site.analytics_provider=%s\n", cfg.PublicSite.AnalyticsProvider)

	gates := []string{
		"live_email", "legal_privacy", "support_credentials", "operations_backup_monitoring",
		"payments_stripe", "seo_measurement", "content_locales", "telephony_providers", "pilot_cohort",
	}
	sort.Strings(gates)
	for _, gate := range gates {
		fmt.Fprintf(stdout, "owner_gate.%s=open\n", gate)
	}
	fmt.Fprintln(stdout, "owner_gate.signoff=required")
	fmt.Fprintln(stdout, "pilot_status=preflight_only_not_launched")

	if migrationErr != nil {
		fmt.Fprintln(stdout, "local_preflight=failed")
		return migrationErr
	}
	fmt.Fprintln(stdout, "local_preflight=ok")
	return nil
}

func valueOrNone(value string) string {
	if strings.TrimSpace(value) == "" {
		return "none"
	}
	return value
}
