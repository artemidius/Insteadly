package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	idfake "github.com/artemidius/insteadly/internal/adapters/identity/fake"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/dataprivacy"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func writeSyntheticRetentionPolicy(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "synthetic-retention-policy.json")
	body := `{
	  "version": "synthetic-app-test-1",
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
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestStage5BDefaultsAreOffAndPolicyIsRequired(t *testing.T) {
	cfg := testConfig(t)
	a, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if a.DataPrivacy != nil || a.Metrics != nil {
		t.Fatal("retention/export/metrics must be off by default")
	}
	cfg.Retention = config.Retention{Enabled: true, PolicyFile: ""}
	if _, err := New(cfg); err == nil {
		t.Fatal("retention enabled without a policy file must fail closed")
	}
	cfg.Retention = config.Retention{Enabled: true, PolicyFile: filepath.Join(t.TempDir(), "missing.json")}
	if _, err := New(cfg); err == nil {
		t.Fatal("missing policy file must fail closed")
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte(`{"version":"v1","retention":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.Retention = config.Retention{Enabled: true, PolicyFile: bad}
	if _, err := New(cfg); err == nil {
		t.Fatal("invalid policy must fail closed")
	}
	cfg.Retention = config.Retention{Enabled: false, PolicyFile: writeSyntheticRetentionPolicy(t), Tick: time.Hour, Batch: 10, AccountDeletionTick: time.Hour}
	a, err = New(cfg)
	if err != nil {
		t.Fatalf("New with export policy only: %v", err)
	}
	if a.DataPrivacy == nil {
		t.Fatal("export policy did not wire the privacy service")
	}
	cfg.Metrics = config.Metrics{Enabled: true, Addr: "0.0.0.0:9090"}
	if _, err := New(cfg); err == nil {
		t.Fatal("non-loopback metrics address was accepted")
	}
	cfg.Metrics = config.Metrics{}
	cfg.Environment = "production"
	cfg.Retention.Enabled = true
	if _, err := New(cfg); err == nil ||
		!strings.Contains(err.Error(), "retention: an approved approval file is required in production") {
		t.Fatalf("production retention without approval error = %v", err)
	}
}

func TestProvisionalRetentionPolicyWiresExportWithoutRetentionWorker(t *testing.T) {
	path := filepath.Join("..", "..", "deploy", "phase6c", "retention-policy.provisional.json")
	policy, err := dataprivacy.LoadPolicy(path)
	if err != nil {
		t.Fatalf("provisional policy is not schema-valid: %v", err)
	}
	if !strings.Contains(policy.Version, "provisional") || !strings.Contains(policy.Version, "not-owner-reviewed") {
		t.Fatalf("provisional policy version is not marked: %q", policy.Version)
	}
	if policy.Export.IncludeSupportAuditSummaries || policy.Export.IncludeThirdPartySpeech {
		t.Fatalf("export choices must be explicit and conservative: %+v", policy.Export)
	}
	cfg := testConfig(t)
	cfg.Retention = config.Retention{
		Enabled: false, PolicyFile: path, Tick: time.Hour, Batch: 10, AccountDeletionTick: time.Hour,
	}
	a, err := New(cfg)
	if err != nil {
		t.Fatalf("New with export-only policy: %v", err)
	}
	if a.DataPrivacy == nil {
		t.Fatal("policy file did not wire DataPrivacy/export while the retention worker is off")
	}
	if a.Config.Retention.Enabled {
		t.Fatal("retention worker must stay off for the provisional export-only policy")
	}
	if a.DataPrivacy.Policy.Version != policy.Version {
		t.Fatalf("wired policy version = %q, want %q", a.DataPrivacy.Policy.Version, policy.Version)
	}
}

func TestStage5BDeletionWorkerIsWiredAndNeverCallsProvider(t *testing.T) {
	provider := idfake.New()
	old := identityProviderBuilder
	identityProviderBuilder = func(context.Context, config.Firebase) (ports.IdentityProvider, error) {
		return provider, nil
	}
	t.Cleanup(func() { identityProviderBuilder = old })

	cfg := firebaseAppConfig(t)
	cfg.Retention = config.Retention{
		Enabled: true, PolicyFile: writeSyntheticRetentionPolicy(t),
		Tick: time.Hour, Batch: 10, AccountDeletionTick: 5 * time.Millisecond,
	}
	a, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = a.Close(ctx)
		_ = a.CloseStorage()
	})
	if a.DataPrivacy == nil {
		t.Fatal("privacy service not wired")
	}
	// Seed the Stage 2 end state directly (the Stage 2 HTTP/provider path is tested
	// elsewhere); the data worker must advance it without any provider dependency.
	store, err := local.New(cfg.Storage.Local.Dir)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	user, _, err := store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
		FirebaseUID: "uid-worker", Email: "worker@example.test", EmailVerified: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateOrGetDeletionRequest(ctx, user.ID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteIdentityDeletion(ctx, user.ID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	a.Start(ctx)
	deadline := time.Now().Add(2 * time.Second)
	var req domain.AccountDeletionRequest
	for {
		req, _, err = store.GetAccountDeletionRequest(ctx, user.ID)
		if err == nil && req.DataState == domain.DeletionDataCompleted {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("deletion worker did not complete: state=%q err=%v", req.DataState, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := len(provider.DeletedUIDs()); got != 0 {
		t.Fatalf("data deletion worker called the identity provider %d times", got)
	}
	if userAfter, err := store.GetUser(ctx, user.ID); err != nil || userAfter.Status != domain.UserDeletionRequested {
		t.Fatalf("tombstoned user = %+v, %v", userAfter, err)
	}
}

func TestStage5BMetricsListenerIsLoopbackAndOptIn(t *testing.T) {
	cfg := testConfig(t)
	cfg.Metrics = config.Metrics{Enabled: true, Addr: "127.0.0.1:0"}
	a, err := New(cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if a.Metrics == nil {
		t.Fatal("metrics registry not wired")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.Start(ctx)
	if a.MetricsAddr == "" || !strings.HasPrefix(a.MetricsAddr, "127.0.0.1:") {
		t.Fatalf("metrics addr = %q", a.MetricsAddr)
	}
	closeCtx, closeCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer closeCancel()
	if err := a.Close(closeCtx); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
