package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/launch"
	"github.com/artemidius/insteadly/internal/publicsite"
)

func launchAuthorization(t *testing.T, covered bool) *launch.Authorization {
	t.Helper()
	pages := []launch.LegalPage{}
	for _, id := range launch.InventoryPageIDs() {
		pages = append(pages, launch.LegalPage{
			Locale: "en", ID: id, Version: "test-temporary-1", EffectiveDate: "2026-12-31",
		})
	}
	copyPages := make([]launch.TemporaryCopyPage, 0, len(launch.InventoryPageIDs()))
	for _, id := range launch.InventoryPageIDs() {
		notes, _ := launch.InventoryNotes(id)
		resolutions := make([]launch.NoteResolution, 0, len(notes))
		for _, note := range notes {
			resolution := launch.NoteResolution{Key: note.Key, Action: launch.ActionKeep}
			if note.Requirement == launch.ReplaceRequired {
				resolution = launch.NoteResolution{
					Key: note.Key, Action: launch.ActionReplace,
					Replacement: "Synthetic app test owner/legal replacement for " + note.Key + ".",
					Source:      "synthetic app owner/legal fixture", Date: "2026-12-31",
				}
			}
			resolutions = append(resolutions, resolution)
		}
		copyPages = append(copyPages, launch.TemporaryCopyPage{Locale: "en", ID: id, Notes: resolutions})
	}
	withdrawal := &launch.WithdrawalCoverage{Covered: &covered}
	if covered {
		withdrawal.PolicyVersion = "test-temporary-1"
		withdrawal.TermsVersion = "test-temporary-1"
		withdrawal.CalculationVersion = launch.SupportedWithdrawalCalculationVersion
		withdrawal.WindowDays = 14
		reviewed := false
		withdrawal.CounselReviewed = &reviewed
	}
	counselReviewed := false
	return &launch.Authorization{
		SchemaVersion:   launch.SchemaVersion,
		Environment:     launch.EnvironmentProduction,
		Scope:           launch.ScopeTemporaryCheckoutOnly,
		Owner:           "synthetic-owner",
		AuthorizedAt:    "2026-12-20T10:00:00Z",
		CounselReviewed: &counselReviewed,
		OperatorIdentity: launch.OperatorIdentity{
			EntityName:        "Insteadly S.r.l.",
			RegisteredAddress: "Via Campania 38A, 80017 Melito di Napoli (NA), Italy",
			ContactEmail:      "contact@insteadly.org",
		},
		LaunchLocales:    append([]string(nil), launch.RequiredLaunchLocales...),
		LegalPages:       pages,
		MarketIDs:        append([]string(nil), launch.RequiredMarketIDs...),
		OfferIDs:         append([]string(nil), launch.RequiredOfferIDs...),
		Withdrawal:       withdrawal,
		TemporaryCopy:    &launch.TemporaryCopy{Pages: copyPages},
		DeferredControls: append([]string(nil), launch.RequiredDeferredControls...),
	}
}

func writeLaunchAuthorization(t *testing.T, covered bool) string {
	t.Helper()
	return writeLaunchAuthorizationValue(t, launchAuthorization(t, covered))
}

func writeLaunchAuthorizationWithWindow(t *testing.T, covered bool, window int) string {
	t.Helper()
	authorization := launchAuthorization(t, covered)
	if authorization.Withdrawal != nil {
		authorization.Withdrawal.WindowDays = window
	}
	return writeLaunchAuthorizationValue(t, authorization)
}

func writeLaunchAuthorizationValue(t *testing.T, authorization *launch.Authorization) string {
	t.Helper()
	data, err := json.Marshal(authorization)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "synthetic-launch-authorization.json")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// withSyntheticTemporaryPublication substitutes the content gate and production store
// gate so the app composition can be exercised with the shipped provisional content. The
// concrete legal content and publication gate keep their own tests.
// launchArrangeAuthorization is the otherwise-valid temporary record under the
// arrange-calls scope.
func launchArrangeAuthorization(t *testing.T, covered bool) *launch.Authorization {
	t.Helper()
	authorization := launchAuthorization(t, covered)
	authorization.Scope = launch.ScopeArrangeCalls
	return authorization
}

func writeArrangeLaunchAuthorization(t *testing.T, covered bool) string {
	t.Helper()
	return writeLaunchAuthorizationValue(t, launchArrangeAuthorization(t, covered))
}

func withSyntheticTemporaryPublication(t *testing.T) {
	t.Helper()
	oldApply := applyTemporaryPublication
	oldStatus := withdrawalPolicyStatus
	oldGates := validateProductionGates
	applyTemporaryPublication = func(*publicsite.Site, *launch.Authorization) error { return nil }
	withdrawalPolicyStatus = func(*publicsite.Site, string) publicsite.WithdrawalPolicyStatus {
		return publicsite.WithdrawalPolicyStatus{
			PolicyVersion: "test-temporary-1", TermsVersion: "test-temporary-1", WindowDays: 14,
		}
	}
	validateProductionGates = func(config.Config) error { return nil }
	t.Cleanup(func() {
		applyTemporaryPublication = oldApply
		withdrawalPolicyStatus = oldStatus
		validateProductionGates = oldGates
	})
}

func TestStage7FProductionStillRefusesWithoutLaunchAuthorization(t *testing.T) {
	oldGates := validateProductionGates
	validateProductionGates = func(config.Config) error { return nil }
	t.Cleanup(func() { validateProductionGates = oldGates })
	cfg := firebaseAppConfig(t)
	cfg.Environment = "production"
	cfg.HTTP.PublicURL = "https://example.test"
	_, err := New(cfg)
	if err == nil || !strings.Contains(err.Error(), "production legal gate") {
		t.Fatalf("production without launch authorization err = %v, want the strict 7A legal gate", err)
	}

	cfg.Launch.AuthorizationFile = writeLaunchAuthorization(t, true)
	cfg.Environment = "development"
	if _, err := New(cfg); err == nil || !strings.Contains(err.Error(), "production-only") {
		t.Fatalf("non-production launch authorization err = %v", err)
	}
}

func TestStage7FTemporaryWithdrawalGateWiresFromAuthorization(t *testing.T) {
	withSyntheticTemporaryPublication(t)
	stubIdentityBuilder(t)
	cfg := firebaseAppConfig(t)
	cfg.Environment = "production"
	cfg.HTTP.PublicURL = "https://example.test"
	cfg.Launch.AuthorizationFile = writeLaunchAuthorization(t, true)
	a, err := New(cfg)
	if err != nil {
		t.Fatalf("New with synthetic temporary authorization: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = a.Close(ctx)
		_ = a.CloseStorage()
	})
	if a.Credits == nil || !a.Credits.WithdrawalsOpen() {
		t.Fatal("temporary withdrawal gate did not open")
	}
	gate := a.Credits.Withdrawals
	if !gate.Temporary || gate.CounselReviewed || gate.PolicyVersion != "test-temporary-1" {
		t.Fatalf("temporary gate = %+v", gate)
	}
	// The final gate stays separate: a final approval record is not satisfied by the
	// temporary path, and the shared legal finality check remains closed.
	if a.PublicSite.FinalLegalDocument("en", "terms").Final ||
		a.PublicSite.FinalLegalDocument("en", "refund-and-withdrawal").Final {
		t.Fatal("temporary authorization marked legal documents final")
	}
}

func TestStage7FTemporaryAuthorizationDoesNotOpenRetentionGate(t *testing.T) {
	withSyntheticTemporaryPublication(t)
	stubIdentityBuilder(t)
	cfg := firebaseAppConfig(t)
	cfg.Environment = "production"
	cfg.HTTP.PublicURL = "https://example.test"
	cfg.Launch.AuthorizationFile = writeLaunchAuthorization(t, true)
	cfg.Retention = config.Retention{
		Enabled: true, PolicyFile: writeApprovedRetentionPolicy(t),
		ApprovalFile: writeApprovedRetentionApproval(t, appRetentionApprovalJSON),
		Tick:         time.Hour, Batch: 10, AccountDeletionTick: time.Hour,
	}
	_, err := New(cfg)
	if err == nil || !strings.Contains(err.Error(), "retention") || !strings.Contains(err.Error(), "not final") {
		t.Fatalf("temporary authorization opened retention err = %v", err)
	}
}

func TestStage7FLiveCheckoutRefusesUncoveredTemporaryWithdrawal(t *testing.T) {
	withSyntheticTemporaryPublication(t)
	stubIdentityBuilder(t)
	cfg := firebaseAppConfig(t)
	cfg.Environment = "production"
	cfg.HTTP.PublicURL = "https://example.test"
	cfg.Payments.Stripe.SecretKey = "sk_live_synthetic"
	cfg.Catalogue.Mode = "live"
	cfg.CallPacks = liveCatalogueConfig().CallPacks
	cfg.Launch.AuthorizationFile = writeLaunchAuthorization(t, false)
	_, err := New(cfg)
	if err == nil || !strings.Contains(err.Error(), "call_packs mode live requires an approved withdrawal gate") {
		t.Fatalf("uncovered temporary withdrawal err = %v", err)
	}
}

const appNotificationPolicyJSON = `{
  "version": "policy-synthetic-1",
  "templates_version": "templates-synthetic-1",
  "confirmation_catalog_version": "confirmations-synthetic-1",
  "defaults": {
    "call_outcomes": {"email": true, "in_app": true},
    "credit_expiry": {"email": true, "in_app": true}
  },
  "categories": {
    "call_outcome": {"classification": "optional_service", "template_version": "tpl-call-1", "channel_defaults": {"email": true, "in_app": true}},
    "credit_expiring": {"classification": "optional_service", "template_version": "tpl-credit-1", "channel_defaults": {"email": true, "in_app": true}},
    "credit_expired": {"classification": "optional_service", "template_version": "tpl-credit-1", "channel_defaults": {"email": true, "in_app": true}},
    "withdrawal_received": {"classification": "required_confirmation", "template_version": "tpl-withdrawal-1", "channel_defaults": {"email": true, "in_app": true}},
    "withdrawal_status": {"classification": "required_confirmation", "template_version": "tpl-withdrawal-1", "channel_defaults": {"email": true, "in_app": true}}
  },
  "templates": {
    "call_outcome": {"version": "tpl-call-1", "subject": "Synthetic call update", "text": "Synthetic approved call wording {{app_origin}}/app/requests {{unsubscribe_url}}"},
    "credit_expiring": {"version": "tpl-credit-1", "subject": "Synthetic credit reminder", "text": "Synthetic approved credit wording {{app_origin}}/app/credits {{unsubscribe_url}}"},
    "credit_expired": {"version": "tpl-credit-1", "subject": "Synthetic credit expired", "text": "Synthetic approved credit wording {{app_origin}}/app/credits {{unsubscribe_url}}"},
    "withdrawal_received": {"version": "tpl-withdrawal-1", "subject": "Synthetic withdrawal received", "text": "Synthetic approved withdrawal receipt wording."},
    "withdrawal_status": {"version": "tpl-withdrawal-1", "subject": "Synthetic withdrawal status", "text": "Synthetic approved withdrawal status wording."}
  },
  "confirmation_catalog": {
    "version": "confirmations-synthetic-1",
    "confirmations": [
      {"trigger": "withdrawal_received", "kind": "withdrawal_received"},
      {"trigger": "withdrawal_status", "status": "refunded", "kind": "withdrawal_status"},
      {"trigger": "withdrawal_status", "status": "rejected", "kind": "withdrawal_status"},
      {"trigger": "withdrawal_status", "status": "closed_no_refund", "kind": "withdrawal_status"}
    ]
  }
}`

const appNotificationApprovalJSON = `{
  "policy_version": "policy-synthetic-1",
  "templates_version": "templates-synthetic-1",
  "confirmation_catalog_version": "confirmations-synthetic-1",
  "terms_version": "test-temporary-1",
  "privacy_version": "test-temporary-1",
  "approved_by": "synthetic-owner",
  "approved_at": "2026-12-20T10:00:00Z"
}`

func writeAppNotificationFiles(t *testing.T) (string, string) {
	t.Helper()
	dir := t.TempDir()
	policy := filepath.Join(dir, "synthetic-notifications-policy.json")
	if err := os.WriteFile(policy, []byte(appNotificationPolicyJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	approval := filepath.Join(dir, "synthetic-notifications-approval.json")
	if err := os.WriteFile(approval, []byte(appNotificationApprovalJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	return policy, approval
}

func TestStage7FTemporaryAuthorizationDoesNotOpenNotificationGate(t *testing.T) {
	withSyntheticTemporaryPublication(t)
	stubIdentityBuilder(t)
	cfg := firebaseAppConfig(t)
	cfg.Environment = "production"
	cfg.HTTP.PublicURL = "https://example.test"
	cfg.Launch.AuthorizationFile = writeLaunchAuthorization(t, true)
	policy, approval := writeAppNotificationFiles(t)
	cfg.PublicSite.Origin = "https://insteadly.org"
	cfg.Notifications = config.Notifications{
		Enabled: true, PolicyFile: policy, ApprovalFile: approval, Tick: time.Second,
		EmailProvider: "resend", EmailFrom: "contact@insteadly.org",
		EmailHashKey: "synthetic-hash-key", ResendAPIKey: "re_synthetic_secret_key",
		ResendWebhookSecret: "whsec_synthetic_secret",
	}
	_, err := New(cfg)
	if err == nil || !strings.Contains(err.Error(), "notifications") || !strings.Contains(err.Error(), "not final") {
		t.Fatalf("temporary authorization opened notifications err = %v", err)
	}
}

func TestStage7FTemporaryWithdrawalWindowMustMatchPublishedPolicy(t *testing.T) {
	withSyntheticTemporaryPublication(t)
	stubIdentityBuilder(t)
	cfg := firebaseAppConfig(t)
	cfg.Environment = "production"
	cfg.HTTP.PublicURL = "https://example.test"
	cfg.Launch.AuthorizationFile = writeLaunchAuthorizationWithWindow(t, true, 7)
	_, err := New(cfg)
	if err == nil || !strings.Contains(err.Error(), "withdrawal") || !strings.Contains(err.Error(), "window") {
		t.Fatalf("temporary withdrawal window mismatch err = %v", err)
	}
}

func TestStage7FFinalWithdrawalFlagDoesNotFallBackToTemporaryGate(t *testing.T) {
	withSyntheticTemporaryPublication(t)
	stubIdentityBuilder(t)
	cfg := firebaseAppConfig(t)
	cfg.Environment = "production"
	cfg.HTTP.PublicURL = "https://example.test"
	cfg.Launch.AuthorizationFile = writeLaunchAuthorization(t, true)
	approval := filepath.Join(t.TempDir(), "synthetic-withdrawal-approval.json")
	if err := os.WriteFile(approval, []byte(`{"policy_version":"test-temporary-1","terms_version":"test-temporary-1","calculation_version":"pro-rata-floor-v1","withdrawal_window_days":14,"approved_by":"synthetic-owner","approved_at":"2026-12-20T10:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg.Withdrawals = config.Withdrawals{Enabled: true, ApprovalFile: approval}
	_, err := New(cfg)
	if err == nil || !strings.Contains(err.Error(), "withdrawals") || !strings.Contains(err.Error(), "not final") {
		t.Fatalf("final withdrawal flag fell through to the temporary gate: %v", err)
	}
}

func TestStage7FTemporaryScopeRefusesActiveCallComposition(t *testing.T) {
	withSyntheticTemporaryPublication(t)
	stubIdentityBuilder(t)
	cases := map[string]func(*config.Config){
		"calls": func(cfg *config.Config) {
			cfg.Calls.Enabled = true
			cfg.Transcript.Enabled = true
			cfg.Transcript.Retention = time.Hour
		},
		"scheduler": func(cfg *config.Config) { cfg.Scheduler.Enabled = true },
		"transcript": func(cfg *config.Config) {
			cfg.Transcript.Enabled = true
			cfg.Transcript.Retention = time.Hour
		},
		"telephony": func(cfg *config.Config) { cfg.Telephony.Provider = "twilio" },
		"speech":    func(cfg *config.Config) { cfg.STT.Provider = "giggy" },
		"dialogue":  func(cfg *config.Config) { cfg.Dialogue.Provider = "deepseek" },
		"intake assistant": func(cfg *config.Config) {
			cfg.IntakeAssistant.Provider = "openai"
		},
		"translator": func(cfg *config.Config) { cfg.Translator.Provider = "openai" },
		"ga4":        func(cfg *config.Config) { cfg.PublicSite.AnalyticsProvider = "ga4" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := firebaseAppConfig(t)
			cfg.Environment = "production"
			cfg.HTTP.PublicURL = "https://example.test"
			cfg.Launch.AuthorizationFile = writeLaunchAuthorization(t, true)
			mutate(&cfg)
			if _, err := New(cfg); err == nil || !strings.Contains(err.Error(), "temporary checkout launch refuses") {
				t.Fatalf("temporary composition accepted %s: %v", name, err)
			}
		})
	}
}

func TestStage7FTemporaryScopeSetsNoCallWorkersAndNeedsPreCallNoticeForLive(t *testing.T) {
	withSyntheticTemporaryPublication(t)
	stubIdentityBuilder(t)
	cfg := firebaseAppConfig(t)
	cfg.Environment = "production"
	cfg.HTTP.PublicURL = "https://example.test"
	cfg.Launch.AuthorizationFile = writeLaunchAuthorization(t, true)
	a, err := New(cfg)
	if err != nil {
		t.Fatalf("New temporary scope: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = a.Close(ctx)
		_ = a.CloseStorage()
	})
	if !a.CheckoutOnly || a.CallsRunner != nil || a.CallsAgent != nil || a.Transcript != nil {
		t.Fatalf("temporary scope workers: flag=%v runner=%v agent=%v transcript=%v",
			a.CheckoutOnly, a.CallsRunner, a.CallsAgent, a.Transcript)
	}
	if a.Calls != nil && a.Calls.Runner != nil {
		t.Fatal("temporary scope constructed a call runner")
	}
	if a.CallConsent != nil {
		t.Fatal("temporary scope wired a call-consent source")
	}
	if a.CallCards != nil && a.CallCards.Legal != nil {
		t.Fatal("checkout-only wired a call-card consent source")
	}
	if a.Calls != nil && a.Calls.Consent != nil {
		t.Fatal("checkout-only wired a call-service consent source")
	}

	live := liveCatalogueConfig()
	live.Auth = cfg.Auth
	live.Firebase = cfg.Firebase
	live.Storage = cfg.Storage
	live.Log = cfg.Log
	live.Telephony = cfg.Telephony
	live.STT = cfg.STT
	live.TTS = cfg.TTS
	live.Dialogue = cfg.Dialogue
	live.IntakeAssistant = cfg.IntakeAssistant
	live.Translator = cfg.Translator
	live.PublicSite = cfg.PublicSite
	live.Launch.AuthorizationFile = writeLaunchAuthorization(t, true)
	if _, err := New(live); err == nil || !strings.Contains(err.Error(), "pre-call notice") {
		t.Fatalf("live temporary checkout without a pre-call notice err = %v", err)
	}
	live.CallPacks.PreCallNotice = "Synthetic owner-approved pre-call notice"
	liveApp, err := New(live)
	if err != nil {
		t.Fatalf("live temporary checkout with pre-call notice rejected: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = liveApp.Close(ctx)
		_ = liveApp.CloseStorage()
	})
	if liveApp.PublicSite == nil || !liveApp.CheckoutOnly {
		t.Fatal("live temporary checkout was not marked temporary")
	}
}

func TestStage7FArrangeScopeWiresConsentAndWrappedMarketWithoutWorkers(t *testing.T) {
	withSyntheticTemporaryPublication(t)
	stubIdentityBuilder(t)
	cfg := firebaseAppConfig(t)
	cfg.Environment = "production"
	cfg.HTTP.PublicURL = "https://example.test"
	cfg.Launch.AuthorizationFile = writeArrangeLaunchAuthorization(t, true)
	a, err := New(cfg)
	if err != nil {
		t.Fatalf("New arrange scope: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = a.Close(ctx)
		_ = a.CloseStorage()
	})
	if a.CheckoutOnly || !a.ArrangeCalls {
		t.Fatalf("arrange scope flags: checkoutOnly=%v arrangeCalls=%v", a.CheckoutOnly, a.ArrangeCalls)
	}
	if a.CallsRunner != nil || a.CallsAgent != nil || a.Transcript != nil {
		t.Fatalf("arrange scope built call workers: runner=%v agent=%v transcript=%v",
			a.CallsRunner, a.CallsAgent, a.Transcript)
	}
	if a.CallConsent == nil || a.CallConsent != a.PublicSite {
		t.Fatal("arrange scope did not wire the public site as call consent")
	}
	if a.CallCards == nil || a.CallCards.Legal != a.CallConsent {
		t.Fatal("arrange scope did not give the call-card service its consent source")
	}
	if a.Calls == nil || a.Calls.Consent != a.CallConsent {
		t.Fatal("arrange scope did not keep the consent source on the call service")
	}

	// The arrange composition uses the wrapped source, while the embedded seed stays
	// disabled when read directly.
	snapshot, err := a.Catalogue.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	arranged := false
	for _, market := range snapshot.Markets {
		if market.ID != "at-vienna" {
			continue
		}
		arranged = market.Enabled && market.Gates.DirectoryVerified && market.Gates.CallLanguagesVerified
		if market.Gates.All() {
			t.Fatal("arrange market claimed every gate")
		}
	}
	if !arranged {
		t.Fatal("arrange composition does not use the wrapped at-vienna market")
	}
	seed, err := catalogueembedded.New()
	if err != nil {
		t.Fatal(err)
	}
	seedSnapshot, err := seed.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, market := range seedSnapshot.Markets {
		if market.ID == "at-vienna" && (market.Enabled || market.Gates.DirectoryVerified) {
			t.Fatal("arrange wrapping mutated the embedded seed")
		}
	}
}

func TestStage7FArrangeScopeRefusesActiveCallComposition(t *testing.T) {
	withSyntheticTemporaryPublication(t)
	stubIdentityBuilder(t)
	cases := map[string]func(*config.Config){
		"calls": func(cfg *config.Config) {
			cfg.Calls.Enabled = true
			cfg.Transcript.Enabled = true
			cfg.Transcript.Retention = time.Hour
		},
		"scheduler": func(cfg *config.Config) { cfg.Scheduler.Enabled = true },
		"telephony": func(cfg *config.Config) { cfg.Telephony.Provider = "twilio" },
		"speech":    func(cfg *config.Config) { cfg.STT.Provider = "giggy" },
		"dialogue":  func(cfg *config.Config) { cfg.Dialogue.Provider = "deepseek" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := firebaseAppConfig(t)
			cfg.Environment = "production"
			cfg.HTTP.PublicURL = "https://example.test"
			cfg.Launch.AuthorizationFile = writeArrangeLaunchAuthorization(t, true)
			mutate(&cfg)
			if _, err := New(cfg); err == nil || !strings.Contains(err.Error(), "temporary checkout launch refuses") {
				t.Fatalf("arrange composition accepted %s: %v", name, err)
			}
		})
	}
}

func TestStage7FArrangeScopeAdmitsExplicitPhoneMethodInProduction(t *testing.T) {
	withSyntheticTemporaryPublication(t)
	stubIdentityBuilder(t)
	cfg := firebaseAppConfig(t)
	cfg.Environment = "production"
	cfg.HTTP.PublicURL = "https://example.test"
	cfg.Auth.Methods = []string{"password", "phone", "google"}
	cfg.Launch.AuthorizationFile = writeArrangeLaunchAuthorization(t, true)
	a, err := New(cfg)
	if err != nil {
		t.Fatalf("production arrange composition with explicit phone method rejected: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = a.Close(ctx)
		_ = a.CloseStorage()
	})

	rejected := firebaseAppConfig(t)
	rejected.Environment = "production"
	rejected.HTTP.PublicURL = "https://example.test"
	rejected.Auth.Methods = []string{"password", "apple"}
	rejected.Launch.AuthorizationFile = writeArrangeLaunchAuthorization(t, true)
	if _, err := New(rejected); err == nil || !strings.Contains(err.Error(), "production only admits") {
		t.Fatalf("production arrange composition accepted apple: %v", err)
	}
}
