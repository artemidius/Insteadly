// Package app is the composition root: the only place that knows both the core ports
// and the concrete adapters. Everything else depends on interfaces (DESIGN.md §1.2).
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	cataloguelive "github.com/artemidius/insteadly/internal/adapters/catalogue/live"
	"github.com/artemidius/insteadly/internal/adapters/catalogue/paymenttest"
	coreadmin "github.com/artemidius/insteadly/internal/core/admin"
	"github.com/artemidius/insteadly/internal/core/agent"
	coreauth "github.com/artemidius/insteadly/internal/core/auth"
	"github.com/artemidius/insteadly/internal/core/callcard"
	"github.com/artemidius/insteadly/internal/core/calls"
	"github.com/artemidius/insteadly/internal/core/catalogue"
	"github.com/artemidius/insteadly/internal/core/config"
	corecredits "github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/dataprivacy"
	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/events"
	"github.com/artemidius/insteadly/internal/core/intake"
	"github.com/artemidius/insteadly/internal/core/launch"
	"github.com/artemidius/insteadly/internal/core/metrics"
	"github.com/artemidius/insteadly/internal/core/notifications"
	corenotify "github.com/artemidius/insteadly/internal/core/notify"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/runner"
	"github.com/artemidius/insteadly/internal/core/scheduler"
	"github.com/artemidius/insteadly/internal/core/support"
	coretranscript "github.com/artemidius/insteadly/internal/core/transcript"
	"github.com/artemidius/insteadly/internal/publicsite"
)

// Test seams for the composition root. Production always uses the concrete 7A legal
// gate and production config gate; tests may substitute a synthetic final legal state or
// a local-store production composition to exercise the approved retention gate wiring.
var (
	validateProductionGates   = func(c config.Config) error { return c.ValidateProductionGates() }
	validateProductionLegal   = func(site *publicsite.Site) error { return site.ValidateProductionLegal() }
	applyTemporaryPublication = func(site *publicsite.Site, auth *launch.Authorization) error {
		return site.EnableTemporaryPublication(auth)
	}
	withdrawalPolicyStatus = func(site *publicsite.Site, locale string) publicsite.WithdrawalPolicyStatus {
		return site.WithdrawalPolicyStatus(locale)
	}
	finalLegalDocument = func(site *publicsite.Site, locale, id string) publicsite.LegalDocumentStatus {
		return site.FinalLegalDocument(locale, id)
	}
)

// App is the fully wired object graph. It is the ONLY type that knows concrete
// adapters (dependency inversion, DESIGN.md §1.2).
type App struct {
	Config    config.Config
	Storage   ports.Storage
	Telephony ports.Telephony
	STT       ports.SpeechToText
	TTS       ports.TextToSpeech
	Dialogue  ports.Dialogue
	Payments  ports.Payments            // stub or stripe (C6)
	Auth      *coreauth.Service         // legacy cookie sessions; nil in firebase mode
	Identity  *coreauth.FirebaseService // Firebase exchange/session/account service
	Admin     *coreadmin.Service        // account role/suspension and Users-tab service
	Legal     ports.LegalDocumentSource // reviewed required legal versions
	Notify    ports.Notifier            // nil when notify.provider=off (the default)
	Log       *slog.Logger

	// Agent is the stateless answered-call loop; Runner owns one call attempt.
	Agent  *agent.Agent
	Runner *runner.Runner

	// Calls is the Stage 4A request scheduler/use-case service. It is wired even when
	// disabled so owner cancel and reads work; Runner/CallsAgent are built only when
	// calls.enabled is true.
	Calls       *calls.Service
	CallsAgent  *agent.Agent
	CallsRunner *runner.Runner

	// Transcript is the Stage 4B owner-only transcript service. It is nil unless
	// transcript.enabled is true with a reviewed retention value; the shipping
	// composition leaves it off.
	Transcript *coretranscript.Service

	// Notifications is the Stage 5A durable notification service. It is nil unless
	// notifications.enabled is true with a valid owner-reviewed policy (default off).
	Notifications *notifications.Service

	// Support is the Stage 5A audited read path. It is nil unless support.enabled is true
	// (default off). Production staff/credentials remain an owner gate.
	Support *support.Service

	// DataPrivacy is the Stage 5B retention/account-deletion/export service. It is nil
	// unless a valid owner/counsel policy file is configured; jobs additionally require
	// retention.enabled. Production export and the data worker require the approval gate;
	// the Stage 2 provider-first deletion request is separate and remains available.
	DataPrivacy *dataprivacy.Service

	// Metrics is the optional in-repo low-cardinality registry (nil unless enabled).
	Metrics *metrics.Registry
	// MetricsAddr is the actual loopback listener address after Start (for tests/ops).
	MetricsAddr string
	// readiness is the configured store's read-only ping probe for the loopback /readyz
	// check. It is set from the concrete storage adapter and is nil for hand-built Apps.
	readiness storageReadiness

	// Scheduler drives due orders through Runner.Run and owns retries/requeues.
	// App.Start starts it; App.Close stops it before the runner.
	Scheduler *scheduler.Scheduler

	// Events is the in-process order-status hub. The runner/scheduler publish; the SSE
	// endpoint and the notify worker subscribe. App.Close closes it after the runner,
	// scheduler, and notify worker stop.
	Events *events.Hub

	// Webhooks is the provider-facing HTTP surface (Twilio webhooks/Media Streams).
	// Nil when the selected provider has none. internal/httpapi mounts it; the core
	// never sees it.
	Webhooks http.Handler

	// Catalogue is the read-only pack/market source (embedded seed in Stage 1).
	Catalogue ports.CatalogueSource

	// Stage 3A services. Directory is fail-closed: it serves only a market whose
	// catalogue gate is enabled and verified records; the shipping market stays disabled.
	// CallCards has no shipping call-consent source, so confirmation fails closed until
	// counsel supplies the reviewed scope. Assistant is off unless explicitly gated.
	Directory   *directory.Service
	CallCards   *callcard.Service
	Assistant   *intake.Service
	CallConsent ports.CallConsentSource

	// Stage 3B credits. Credits reads balances/lots/ledger/purchases and owns the
	// checkout/webhook service; PackPayments is nil unless call_packs.mode=test in
	// development with the test-mode gate satisfied.
	Credits      *corecredits.Service
	PackPayments ports.CallPackPayments

	// PublicSite is the server-rendered public site (nil for hand-built test Apps).
	PublicSite *publicsite.Site

	// CheckoutOnly is true only after a valid production launch authorization names the
	// temporary-checkout-only scope. It unmounts every call/directory/intake surface and
	// keeps the scoped checkout path while the market gates stay false. ArrangeCalls is
	// the arrange-calls scope: it keeps the same publication surface, mounts the
	// arrangement subset and refuses dialing. Neither is set without a valid
	// production launch authorization.
	CheckoutOnly bool
	ArrangeCalls bool

	// notifyWorker turns terminal outcomes into outbound notifications. It is nil when
	// notifications are off (the default). Start/Close own its lifecycle.
	notifyWorker *corenotify.Worker
	notifyCancel context.CancelFunc
	notifyDone   chan struct{}

	// Stage 5B background workers and the separate metrics listener.
	privacyCancel   context.CancelFunc
	privacyDone     chan struct{}
	metricsServer   *http.Server
	metricsListener net.Listener

	// startOnce makes Start idempotent across the scheduler and the notify worker.
	startOnce sync.Once

	// storageCloser releases the storage handle (the Postgres pool); it is closed last,
	// after the scheduler, runner, and HTTP server are done.
	storageCloser io.Closer
}

// New relies on config.Load for most validation but still refuses the payment-test
// catalogue boundary and fails when a configured provider has no adapter yet: a clear
// "not implemented" beats a half-wired binary.
func New(cfg config.Config) (*App, error) {
	if strings.TrimSpace(cfg.Launch.AuthorizationFile) != "" && cfg.Environment != "production" {
		return nil, fmt.Errorf("launch authorization: production-only")
	}
	if cfg.Environment == "production" {
		for _, method := range cfg.Auth.Methods {
			if method != "password" && method != "phone" && method != "google" {
				return nil, fmt.Errorf("auth: production only admits live-verified password, phone and google methods")
			}
		}
	}
	var launchAuthorization *launch.Authorization
	checkoutOnly, arrangeCalls := false, false
	if cfg.Environment == "production" && strings.TrimSpace(cfg.Launch.AuthorizationFile) != "" {
		auth, err := launch.LoadAuthorization(cfg.Launch.AuthorizationFile)
		if err != nil {
			return nil, err
		}
		if err := validateTemporaryLaunchComposition(cfg); err != nil {
			return nil, err
		}
		checkoutOnly = auth.CheckoutOnly()
		arrangeCalls = auth.ArrangeCalls()
		launchAuthorization = &auth
	}
	catalogueMode, err := validateCatalogueComposition(cfg)
	if err != nil {
		return nil, err
	}
	packMode := normaliseCallPackMode(cfg.CallPacks.Mode)
	if cfg.Environment == "production" && cfg.Calls.Enabled && (!cfg.Transcript.Enabled || cfg.Transcript.Retention <= 0) {
		return nil, fmt.Errorf("calls: production call execution requires transcript capture with a reviewed retention policy")
	}
	if cfg.Environment == "production" && cfg.Support.Enabled {
		return nil, fmt.Errorf("stage 5A support is refused in production; owner gates remain open")
	}
	var supportNotice *support.Notice
	if strings.TrimSpace(cfg.Support.NoticeFile) != "" {
		notice, err := support.LoadNotice(cfg.Support.NoticeFile)
		if err != nil {
			return nil, fmt.Errorf("support notice: %w", err)
		}
		if cfg.Environment == "production" && !notice.ProductionApproved() {
			return nil, fmt.Errorf("support notice: an approved support notice is required in production")
		}
		supportNotice = &notice
	}
	if !cfg.Notifications.Enabled && strings.TrimSpace(cfg.Notifications.ApprovalFile) != "" {
		return nil, fmt.Errorf("notifications: approval_file requires notifications.enabled")
	}
	if cfg.Environment == "production" && cfg.Notifications.Enabled {
		if strings.TrimSpace(cfg.Notifications.ApprovalFile) == "" {
			return nil, fmt.Errorf("notifications: an approved approval file is required in production")
		}
		if cfg.Notifications.EmailProvider != "resend" {
			return nil, fmt.Errorf("notifications: production requires the resend email provider")
		}
		if strings.TrimSpace(cfg.Notifications.ResendWebhookSecret) == "" {
			return nil, fmt.Errorf("notifications: the Resend webhook signing secret is required in production")
		}
	}
	if cfg.Support.Enabled && cfg.Auth.Mode != "firebase" {
		return nil, fmt.Errorf("support: auth.mode=firebase is required")
	}
	if strings.TrimSpace(cfg.Retention.ApprovalFile) != "" && strings.TrimSpace(cfg.Retention.PolicyFile) == "" {
		return nil, fmt.Errorf("retention: approval_file requires retention.policy_file")
	}
	if cfg.Environment == "production" && (cfg.Retention.Enabled || strings.TrimSpace(cfg.Retention.PolicyFile) != "") &&
		strings.TrimSpace(cfg.Retention.ApprovalFile) == "" {
		return nil, fmt.Errorf("retention: an approved approval file is required in production")
	}
	if cfg.Metrics.Enabled && !loopbackAddr(cfg.Metrics.Addr) {
		return nil, fmt.Errorf("metrics: loopback address is required")
	}
	if err := cfg.ValidateMonitoring(); err != nil {
		return nil, err
	}
	if cfg.Notifications.Enabled && cfg.Notifications.EmailProvider != "" && cfg.Notifications.EmailProvider != "off" {
		if cfg.Notifications.EmailFrom == "" || cfg.Notifications.EmailHashKey == "" || cfg.PublicSite.Origin == "" {
			return nil, fmt.Errorf("notifications: email requires sender address, hash key and public site origin")
		}
	}
	if err := validateProductionGates(cfg); err != nil {
		return nil, err
	}
	log := newLogger(cfg.Log)
	var metricsRegistry *metrics.Registry
	if cfg.Metrics.Enabled {
		metricsRegistry = metrics.NewRegistry()
	}
	hub := events.NewHub(events.DefaultBuffer)

	telephony, webhooks, err := buildTelephony(cfg.Telephony, cfg.HTTP.PublicURL, log)
	if err != nil {
		return nil, fmt.Errorf("telephony: %w", err)
	}
	stt, err := buildSTT(cfg.STT, cfg.Giggy, log)
	if err != nil {
		return nil, fmt.Errorf("stt: %w", err)
	}
	tts, err := buildTTS(cfg.TTS, cfg.Giggy, log)
	if err != nil {
		return nil, fmt.Errorf("tts: %w", err)
	}
	dialogue, err := buildDialogue(cfg.Dialogue, cfg.OpenAI, cfg.DeepSeek, log)
	if err != nil {
		return nil, fmt.Errorf("dialogue: %w", err)
	}

	payments, err := buildPayments(cfg.Payments, cfg.HTTP.PublicURL, log)
	if err != nil {
		return nil, fmt.Errorf("payments: %w", err)
	}
	translatorPort, err := buildTranslator(cfg.Translator, cfg.OpenAI, cfg.DeepSeek)
	if err != nil {
		return nil, fmt.Errorf("translator: %w", err)
	}

	catalogueSource, err := buildCatalogue(catalogueMode, cfg)
	if err != nil {
		return nil, fmt.Errorf("catalogue: %w", err)
	}
	// The arrange scope opens only at-vienna with the minimum gates the directory and
	// call-card flow needs. The overlay wraps the configured source (shipping or live),
	// so the live Price/tax facts survive.
	if arrangeCalls {
		catalogueSource = catalogue.WithArrangeMarket(catalogueSource)
	}
	publicSite, err := publicsite.New(cfg.PublicSite, catalogueSource, publicsite.Options{
		CheckoutEnabled:   packMode == "test" || packMode == "live",
		Live:              packMode == "live",
		TaxDisplay:        cfg.CallPacks.TaxDisplay,
		TemporaryCheckout: checkoutOnly || arrangeCalls,
		PreCallNotice:     cfg.CallPacks.PreCallNotice,
	})
	if err != nil {
		return nil, fmt.Errorf("public site: %w", err)
	}
	// The production legal gate reads the loaded content and is independent of the
	// Firebase branch: another auth composition cannot bypass it. Development
	// content stays provisional and keeps its explicit legal-unavailable states.
	if cfg.Environment == "production" {
		if checkoutOnly || arrangeCalls {
			if err := applyTemporaryPublication(publicSite, launchAuthorization); err != nil {
				return nil, err
			}
		} else if err := validateProductionLegal(publicSite); err != nil {
			return nil, err
		}
	}
	// Open storage only after the production legal gate. Production never auto-migrates:
	// buildStorage verifies the exact compiled migration set, table count and clean-store
	// state and refuses otherwise. Pending migrations belong to the controlled
	// insteadly-migrate --apply path after an approved backup. Development keeps the
	// startup migration behavior.
	storage, schedulerStore, authStore, identityStore, directoryStore, callCardStore, creditStore, callFactory, storageCloser, err := buildStorage(context.Background(), cfg.Storage, log, cfg.Environment == "production")
	if err != nil {
		return nil, fmt.Errorf("storage: %w", err)
	}
	var storeReadiness storageReadiness
	if probe, ok := callFactory.(storageReadiness); ok {
		storeReadiness = probe
	}
	var notificationStore ports.NotificationStore
	var notificationSource ports.NotificationSource
	if factory, ok := callFactory.(ports.NotificationStoreFactory); ok {
		notificationStore = factory.NotificationStore()
		notificationSource = factory.NotificationSource()
	}
	var supportStore ports.SupportStore
	if factory, ok := callFactory.(ports.SupportStoreFactory); ok {
		supportStore = factory.SupportStore()
	}
	var privacyStore ports.DataPrivacyStore
	if factory, ok := callFactory.(ports.DataPrivacyStoreFactory); ok {
		privacyStore = factory.DataPrivacyStore()
	}
	// Production notifications require the final versioned policy, an explicit
	// owner/counsel approval record and final legal versions. The 7A legal gate above
	// has already run; this gate never replaces or bypasses it. Development/test
	// fixtures keep their previous behavior and no approval record is invented.
	var productionNotificationPolicy notifications.Policy
	var notificationGate *notifications.ProductionGate
	if cfg.Environment == "production" && cfg.Notifications.Enabled {
		if strings.TrimSpace(cfg.Notifications.ApprovalFile) == "" {
			if storageCloser != nil {
				_ = storageCloser.Close()
			}
			return nil, fmt.Errorf("notifications: an approved approval file is required in production")
		}
		policy, err := notifications.LoadPolicy(cfg.Notifications.PolicyFile)
		if err != nil {
			if storageCloser != nil {
				_ = storageCloser.Close()
			}
			return nil, fmt.Errorf("notifications: %w", err)
		}
		approval, err := notifications.LoadApproval(cfg.Notifications.ApprovalFile)
		if err != nil {
			if storageCloser != nil {
				_ = storageCloser.Close()
			}
			return nil, fmt.Errorf("notifications: %w", err)
		}
		locale := publicSite.DefaultLocaleCode()
		terms := finalLegalDocument(publicSite, locale, "terms")
		privacy := finalLegalDocument(publicSite, locale, "privacy")
		gate, err := notifications.NewProductionGate(policy, approval, notifications.LegalStatus{
			TermsVersion: terms.Version, PrivacyVersion: privacy.Version,
			TermsFinal: terms.Final, PrivacyFinal: privacy.Final,
		})
		if err != nil {
			if storageCloser != nil {
				_ = storageCloser.Close()
			}
			return nil, fmt.Errorf("notifications: %w", err)
		}
		productionNotificationPolicy = policy
		notificationGate = gate
	}
	// The consumer withdrawal function has its own legal gate: an explicit approval
	// record matched against the final published policy and terms. The disabled default
	// leaves the route, UI and operator workflow closed; a live composition without the
	// approved gate is refused so a live key/Price setup alone cannot expose checkout.
	var withdrawalGate *corecredits.WithdrawalGate
	if cfg.Withdrawals.Enabled {
		approval, err := corecredits.LoadWithdrawalApproval(cfg.Withdrawals.ApprovalFile)
		if err != nil {
			if storageCloser != nil {
				_ = storageCloser.Close()
			}
			return nil, fmt.Errorf("withdrawals: %w", err)
		}
		status := withdrawalPolicyStatus(publicSite, publicSite.DefaultLocaleCode())
		gate, err := corecredits.NewWithdrawalGate(approval, status.PolicyVersion, status.TermsVersion, status.PolicyFinal, status.TermsFinal)
		if err != nil {
			if storageCloser != nil {
				_ = storageCloser.Close()
			}
			return nil, fmt.Errorf("withdrawals: %w", err)
		}
		withdrawalGate = gate
	} else if (checkoutOnly || arrangeCalls) && launchAuthorization.Withdrawal != nil &&
		launchAuthorization.Withdrawal.Covered != nil && *launchAuthorization.Withdrawal.Covered {
		coverage := launchAuthorization.Withdrawal
		status := withdrawalPolicyStatus(publicSite, publicSite.DefaultLocaleCode())
		gate, err := corecredits.NewTemporaryWithdrawalGate(corecredits.TemporaryWithdrawalApproval{
			PolicyVersion: coverage.PolicyVersion, TermsVersion: coverage.TermsVersion,
			CalculationVersion: coverage.CalculationVersion, WindowDays: coverage.WindowDays,
			ApprovedBy: launchAuthorization.Owner, ApprovedAt: launchAuthorization.AuthorizedAt,
			CounselReviewed: coverage.CounselReviewed != nil && *coverage.CounselReviewed,
		}, status.PolicyVersion, status.TermsVersion, status.WindowDays, status.PolicyFinal, status.TermsFinal)
		if err != nil {
			if storageCloser != nil {
				_ = storageCloser.Close()
			}
			return nil, fmt.Errorf("withdrawals: %w", err)
		}
		withdrawalGate = gate
	}
	if packMode == "live" && withdrawalGate == nil {
		if storageCloser != nil {
			_ = storageCloser.Close()
		}
		return nil, fmt.Errorf("call_packs mode live requires an approved withdrawal gate")
	}
	if (checkoutOnly || arrangeCalls) && packMode == "live" && strings.TrimSpace(cfg.CallPacks.PreCallNotice) == "" {
		if storageCloser != nil {
			_ = storageCloser.Close()
		}
		return nil, fmt.Errorf("temporary checkout requires an owner-approved pre-call notice")
	}
	reviewedLocales := []string{"en"}
	if site := publicSite; site != nil {
		locales := site.ReviewedLocales()
		if len(locales) > 0 {
			reviewedLocales = make([]string, 0, len(locales))
			for _, l := range locales {
				reviewedLocales = append(reviewedLocales, l.Code)
			}
		}
	}
	directoryService := &directory.Service{Reader: directoryStore, Catalogue: catalogueSource}
	// The arrange scope wires the published call-consent source so call-card requirements
	// and confirmation work. Checkout-only and the shipping composition keep it nil and
	// fail closed.
	var callConsent ports.CallConsentSource
	if arrangeCalls {
		callConsent = publicSite
	}
	callCardService := &callcard.Service{
		Store:           callCardStore,
		Directory:       directoryService,
		Catalogue:       catalogueSource,
		Legal:           callConsent,
		MaxCreditSpend:  cfg.CallCards.MaxCreditSpend,
		ReviewedLocales: reviewedLocales,
	}
	assistantPort, err := buildIntakeAssistant(cfg.IntakeAssistant, cfg.OpenAI, cfg.DeepSeek)
	if err != nil {
		return nil, fmt.Errorf("intake assistant: %w", err)
	}
	assistantService := &intake.Service{
		Assistant:        assistantPort,
		Validator:        callCardService,
		RateLimitPerHour: cfg.IntakeAssistant.RateLimitPerHour,
		MaxConcurrent:    cfg.IntakeAssistant.MaxConcurrent,
		Timeout:          cfg.IntakeAssistant.Timeout,
	}
	creditsService := &corecredits.Service{
		Store: creditStore, Catalogue: catalogueSource, Requests: callCardStore,
		Mode: domain.PaymentMode(packMode), TaxDisplay: cfg.CallPacks.TaxDisplay,
		Withdrawals:       withdrawalGate,
		TemporaryCheckout: checkoutOnly || arrangeCalls,
		PreCallNotice:     cfg.CallPacks.PreCallNotice,
	}
	if privacyStore != nil {
		creditsService.Restrictions = privacyStore
	}
	if packMode == "live" {
		// A live composition must not start over a recycled demo/test store.
		if err := creditsService.ValidateLiveStore(context.Background()); err != nil {
			if storageCloser != nil {
				_ = storageCloser.Close()
			}
			return nil, err
		}
	}
	var packPayments ports.CallPackPayments
	if packMode == "test" || packMode == "live" {
		if packMode == "test" && cfg.Environment == "production" {
			return nil, fmt.Errorf("call_packs mode test is refused in production")
		}
		if packMode == "live" && cfg.Environment != "production" {
			return nil, fmt.Errorf("call_packs mode live is refused outside production")
		}
		if err := validatePackPriceBindings(catalogueSource, domain.PaymentMode(packMode)); err != nil {
			return nil, err
		}
		packAdapter, err := buildPackPayments(cfg, domain.PaymentMode(packMode), log)
		if err != nil {
			return nil, fmt.Errorf("pack payments: %w", err)
		}
		packPayments = packAdapter
		creditsService.Payments = packAdapter
		creditsService.Reconciler = packAdapter
	}

	var (
		hasher       ports.PasswordHasher
		authService  *coreauth.Service
		firebaseAuth *coreauth.FirebaseService
		identityProv ports.IdentityProvider
	)
	if cfg.Auth.Mode == "firebase" {
		if err := validateFirebaseStartup(cfg, publicSite, identityStore); err != nil {
			return nil, err
		}
		identityProv, err = buildIdentityProvider(context.Background(), cfg.Firebase)
		if err != nil {
			return nil, fmt.Errorf("identity provider: %w", err)
		}
		firebaseAuth = coreauth.NewFirebaseService(authStore, identityStore, identityProv, publicSite, cfg.Auth.SessionTTL)
	} else {
		if cfg.Environment == "production" {
			return nil, fmt.Errorf("production requires auth.mode=firebase")
		}
		hasher, err = buildPasswordHasher(cfg.Auth, log)
		if err != nil {
			return nil, fmt.Errorf("auth hasher: %w", err)
		}
		authService = coreauth.New(authStore, hasher, cfg.Auth.SessionTTL)
	}

	notifier, err := buildNotifier(cfg.Notify, log)
	if err != nil {
		return nil, fmt.Errorf("notify: %w", err)
	}
	var notifyWorker *corenotify.Worker
	if notifier != nil {
		notifyWorker, err = corenotify.New(corenotify.Config{
			Events:   hub,
			Orders:   storage.Orders(),
			Users:    authStore,
			Notifier: notifier,
			Logger:   log,
		})
		if err != nil {
			return nil, fmt.Errorf("notify worker: %w", err)
		}
	}

	ag, err := agent.New(agent.Config{
		STT:      stt,
		TTS:      tts,
		Dialogue: dialogue,
		Orders:   storage.Orders(),
		Logger:   log,
	})
	if err != nil {
		return nil, fmt.Errorf("agent: %w", err)
	}
	run, err := runner.New(runner.Config{
		Telephony: telephony,
		Orders:    storage.Orders(),
		Agent:     ag,
		Logger:    log,
		Events:    hub,
		Recorder:  buildRecorder(cfg.Recording, stt, storage.Blobs(), log),
	})
	if err != nil {
		return nil, fmt.Errorf("runner: %w", err)
	}

	// Stage 4B owner transcript. It composes only when the feature is enabled with a
	// reviewed retention value; the consent source is deliberately absent in the
	// shipping composition, so capture/read stay fail-closed until legal supplies it.
	var transcriptStore ports.TranscriptStore
	if factory, ok := callFactory.(ports.TranscriptStoreFactory); ok {
		transcriptStore = factory.TranscriptStore()
	}
	var transcriptService *coretranscript.Service
	if cfg.Transcript.Enabled {
		if cfg.Transcript.Retention <= 0 {
			return nil, fmt.Errorf("transcript: a reviewed retention value is required when transcript capture is enabled")
		}
		if transcriptStore == nil {
			return nil, fmt.Errorf("transcript: storage has no transcript store")
		}
		transcriptService = &coretranscript.Service{
			Store:      transcriptStore,
			Translator: translatorPort,
			Consent:    callConsent,
			Log:        log,
			Config: coretranscript.Config{
				Enabled:                true,
				Retention:              cfg.Transcript.Retention,
				TranslatorTimeout:      cfg.Translator.Timeout,
				MaxTranslationAttempts: cfg.Translator.MaxAttempts,
			},
		}
	}
	if cfg.Environment == "production" && cfg.Calls.Enabled && transcriptService == nil {
		return nil, fmt.Errorf("calls: production call execution requires transcript capture with a reviewed retention policy")
	}

	// Stage 4A second engine composition: a separate agent and runner over the
	// call_attempts OrderStore. The legacy runner/agent/scheduler stay untouched.
	callsService := &calls.Service{
		Store:     callFactory.CallStore(),
		Credits:   creditsService,
		Resolver:  directoryService,
		Catalogue: catalogueSource,
		Consent:   callConsent, // nil unless a test fixture wires one; shipping stays fail-closed
		Users:     authStore,
		Cards:     callCardStore,
		Events:    calls.NewStatusHub(32),
		Registry:  calls.NewActiveRegistry(),
		Config: calls.Config{
			Tick: cfg.Calls.Tick, MaxConcurrent: cfg.Calls.MaxConcurrent,
			MaxCandidates:           cfg.Calls.MaxCandidates,
			MaxAttemptsPerCandidate: cfg.Calls.MaxAttemptsPerCandidate,
			MaxAttemptsPerRequest:   cfg.Calls.MaxAttemptsPerRequest,
			Lease:                   cfg.Calls.Lease, BusyBackoff: cfg.Calls.BusyBackoff,
			NoAnswerBackoff: cfg.Calls.NoAnswerBackoff, ErrorBackoff: cfg.Calls.ErrorBackoff,
			MaxActivePerUser:              cfg.Calls.MaxActivePerUser,
			MaxActivePerPractice:          cfg.Calls.MaxActivePerPractice,
			MaxAttemptsPerUser24h:         cfg.Calls.MaxAttemptsPerUser24h,
			MaxAttemptsPerUserPractice24h: cfg.Calls.MaxAttemptsPerUserPractice24h,
			MaxAttemptsPerPractice24h:     cfg.Calls.MaxAttemptsPerPractice24h,
			WindowHorizonDays:             cfg.Calls.WindowHorizonDays,
			CreditRetry:                   cfg.Calls.CreditRetry,
			IgnoreCallWindows:             false,
		},
		Profiles: parseCallProfiles(cfg.Calls.LanguageProfilesJSON),
		Log:      log,
	}
	if privacyStore != nil {
		callsService.Restrictions = privacyStore
	}
	var callsAgent *agent.Agent
	var callsRunner *runner.Runner
	if cfg.Calls.Enabled {
		attemptStore := callFactory.CallAttemptStore()
		var transcriptSink ports.TranscriptSink
		if transcriptService != nil {
			transcriptSink = transcriptService
		}
		callsAgent, err = agent.New(agent.Config{
			STT: stt, TTS: tts, Dialogue: dialogue, Orders: attemptStore, Logger: log,
			TranscriptSink: transcriptSink,
		})
		if err != nil {
			return nil, fmt.Errorf("calls agent: %w", err)
		}
		callsRunner, err = runner.New(runner.Config{
			Telephony: telephony, Orders: attemptStore, Agent: callsAgent, Logger: log,
			// Recorder is deliberately nil: call-request audio stays off.
		})
		if err != nil {
			return nil, fmt.Errorf("calls runner: %w", err)
		}
		callsService.Runner = callsRunner
	}

	windowsJSON := cfg.Scheduler.WindowsJSON
	if strings.TrimSpace(windowsJSON) == "" {
		// config.Load supplies the default; a hand-built Config (tests, embedders) should
		// still get a working scheduler rather than an unparsable empty window set.
		windowsJSON = config.DefaultSchedulerWindows
	}
	windows, err := scheduler.ParseWindows(windowsJSON)
	if err != nil {
		return nil, err
	}
	sched, err := scheduler.New(scheduler.Config{
		Store:           schedulerStore,
		Orders:          storage.Orders(),
		Runner:          run,
		Events:          hub,
		Windows:         windows,
		Tick:            cfg.Scheduler.Tick,
		MaxAttempts:     cfg.Scheduler.MaxAttempts,
		MaxConcurrent:   cfg.Scheduler.MaxConcurrent,
		Lease:           cfg.Scheduler.Lease,
		BusyBackoff:     cfg.Scheduler.BusyBackoff,
		NoAnswerBackoff: cfg.Scheduler.NoAnswerBackoff,
		ErrorBackoff:    cfg.Scheduler.ErrorBackoff,
		Logger:          log,
	})
	if err != nil {
		return nil, fmt.Errorf("scheduler: %w", err)
	}

	var notificationsService *notifications.Service
	if cfg.Notifications.Enabled {
		policy := productionNotificationPolicy
		if policy.Version == "" {
			policy, err = notifications.LoadPolicy(cfg.Notifications.PolicyFile)
			if err != nil {
				return nil, fmt.Errorf("notifications: %w", err)
			}
		}
		if notificationStore == nil || notificationSource == nil {
			return nil, fmt.Errorf("notifications: storage has no notification store")
		}
		sender, err := buildEmailSender(cfg.Notifications, log)
		if err != nil {
			return nil, fmt.Errorf("notifications email: %w", err)
		}
		defaultLocale := "en"
		if publicSite != nil {
			defaultLocale = publicSite.DefaultLocaleCode()
		}
		notificationsService = &notifications.Service{
			Store: notificationStore, Source: notificationSource, Auth: authStore, Sender: sender,
			Policy: policy, EmailFrom: cfg.Notifications.EmailFrom, HashKey: cfg.Notifications.EmailHashKey,
			PublicOrigin: cfg.PublicSite.Origin, ReviewedLocales: reviewedLocales, DefaultLocale: defaultLocale,
			Expiry: creditsService, ExpiryInterval: cfg.Notifications.CreditExpiryInterval,
			Tick: cfg.Notifications.Tick, Log: log, Gate: notificationGate,
		}
	}
	var supportService *support.Service
	if cfg.Support.Enabled {
		if supportStore == nil {
			return nil, fmt.Errorf("support: storage has no support store")
		}
		var transcriptStore ports.TranscriptStore
		if transcriptService != nil {
			transcriptStore = transcriptService.Store
		}
		supportService = &support.Service{
			Store: supportStore, Users: authStore, Calls: callsService.Store,
			Credits: creditsService, Transcript: transcriptStore,
			MaxGrantTTL: cfg.Support.MaxGrantTTL, Log: log, Notice: supportNotice,
		}
		if privacyStore != nil {
			supportService.Restrictions = privacyStore
		}
	}
	var privacyPolicy dataprivacy.Policy
	if strings.TrimSpace(cfg.Retention.PolicyFile) != "" {
		privacyPolicy, err = dataprivacy.LoadPolicy(cfg.Retention.PolicyFile)
		if err != nil {
			return nil, fmt.Errorf("retention: %w", err)
		}
	} else if cfg.Retention.Enabled {
		return nil, fmt.Errorf("retention: policy file is required when enabled")
	}
	// Production export and retention/deletion require the final versioned policy, an
	// explicit approval record matched to the final 7A legal versions and an explicit
	// deletion-confirmation decision. The 7A legal gate above has already run; this
	// gate never replaces or bypasses it. Development/test fixtures keep their
	// previous behavior and no approval record is invented.
	var retentionGate *dataprivacy.ProductionGate
	if cfg.Environment == "production" && privacyPolicy.Version != "" {
		if strings.TrimSpace(cfg.Retention.ApprovalFile) == "" {
			if storageCloser != nil {
				_ = storageCloser.Close()
			}
			return nil, fmt.Errorf("retention: an approved approval file is required in production")
		}
		approval, err := dataprivacy.LoadApproval(cfg.Retention.ApprovalFile)
		if err != nil {
			if storageCloser != nil {
				_ = storageCloser.Close()
			}
			return nil, fmt.Errorf("retention: %w", err)
		}
		locale := publicSite.DefaultLocaleCode()
		terms := finalLegalDocument(publicSite, locale, "terms")
		privacy := finalLegalDocument(publicSite, locale, "privacy")
		gate, err := dataprivacy.NewProductionGate(privacyPolicy, approval, dataprivacy.LegalStatus{
			TermsVersion: terms.Version, PrivacyVersion: privacy.Version,
			TermsFinal: terms.Final, PrivacyFinal: privacy.Final,
		})
		if err != nil {
			if storageCloser != nil {
				_ = storageCloser.Close()
			}
			return nil, fmt.Errorf("retention: %w", err)
		}
		retentionGate = gate
	}
	var privacyAuthorizer dataprivacy.PrivacyAdminAuthorizer
	if supportService != nil {
		privacyAuthorizer = supportService
	} else if supportStore != nil && authStore != nil {
		// Hold management must still require an active allowlisted privacy_admin even when
		// the HTTP support read path is disabled.
		privacyAuthorizer = &support.Service{Store: supportStore, Users: authStore}
	}
	var dataPrivacy *dataprivacy.Service
	if privacyStore != nil && privacyPolicy.Version != "" {
		dataPrivacy = &dataprivacy.Service{
			Store: privacyStore, Policy: privacyPolicy, Gate: retentionGate, Notifications: notificationStore,
			Calls: callsService, Support: supportStore, Authorizer: privacyAuthorizer,
			Auth: authStore, Identity: identityStore,
			CardStore: callCardStore, CallStore: callsService.Store, Transcript: transcriptStore,
			Credits: creditsService, Batch: cfg.Retention.Batch, Log: log,
		}
	}
	if metricsRegistry != nil {
		creditsService.Metrics = metricsRegistry
		callsService.Metrics = metricsRegistry
		if transcriptService != nil {
			transcriptService.Metrics = metricsRegistry
		}
		if notificationsService != nil {
			notificationsService.Metrics = metricsRegistry
		}
		if supportService != nil {
			supportService.Metrics = metricsRegistry
		}
	}
	var adminService *coreadmin.Service
	if adminStore, ok := authStore.(ports.AdminStore); ok {
		adminService = &coreadmin.Service{Store: adminStore, Users: authStore}
	}
	application := &App{
		Config:        cfg,
		Storage:       storage,
		Telephony:     telephony,
		STT:           stt,
		TTS:           tts,
		Dialogue:      dialogue,
		Payments:      payments,
		Auth:          authService,
		Identity:      firebaseAuth,
		Admin:         adminService,
		Legal:         publicSite,
		Notify:        notifier,
		Log:           log,
		Agent:         ag,
		Runner:        run,
		Scheduler:     sched,
		Calls:         callsService,
		CallsAgent:    callsAgent,
		CallsRunner:   callsRunner,
		Transcript:    transcriptService,
		Notifications: notificationsService,
		Support:       supportService,
		DataPrivacy:   dataPrivacy,
		Metrics:       metricsRegistry,
		readiness:     storeReadiness,
		Events:        hub,
		Webhooks:      webhooks,
		Catalogue:     catalogueSource,
		Directory:     directoryService,
		CallCards:     callCardService,
		Assistant:     assistantService,
		CallConsent:   callConsent,
		Credits:       creditsService,
		PackPayments:  packPayments,
		PublicSite:    publicSite,
		notifyWorker:  notifyWorker,
		storageCloser: storageCloser,
		CheckoutOnly:  checkoutOnly,
		ArrangeCalls:  arrangeCalls,
	}
	return application, nil
}

// Start begins the notify worker (when configured) and the scheduler (when enabled). It
// is idempotent. The notify worker must subscribe before the scheduler/runner can publish
// the first terminal event, so it starts first.
func (a *App) Start(ctx context.Context) {
	if a == nil {
		return
	}
	a.startOnce.Do(func() {
		if a.notifyWorker != nil {
			wctx, cancel := context.WithCancel(ctx)
			a.notifyCancel = cancel
			a.notifyDone = make(chan struct{})
			go func() {
				defer close(a.notifyDone)
				if err := a.notifyWorker.Run(wctx); err != nil && wctx.Err() == nil && a.Log != nil {
					a.Log.Warn("notify worker stopped", "error", err)
				}
			}()
		}
		if a.Transcript != nil {
			a.Transcript.Start(ctx)
		}
		if a.Notifications != nil {
			a.Notifications.Start(ctx)
		}
		if a.Calls != nil && a.Config.Calls.Enabled {
			a.Calls.Start(ctx)
		}
		if a.Scheduler != nil && a.Config.Scheduler.Enabled {
			a.Scheduler.Start(ctx)
		}
		if a.DataPrivacy != nil && a.Config.Retention.Enabled {
			wctx, cancel := context.WithCancel(ctx)
			a.privacyCancel = cancel
			a.privacyDone = make(chan struct{})
			go a.privacyLoop(wctx)
		}
		if a.Metrics != nil && a.Config.Metrics.Enabled {
			addr := a.Config.Metrics.Addr
			if strings.TrimSpace(addr) == "" {
				addr = "127.0.0.1:9090"
			}
			if ln, err := net.Listen("tcp", addr); err != nil {
				if a.Log != nil {
					a.Log.Warn("metrics listener failed", "error_class", "listen_failed")
				}
			} else {
				a.metricsListener = ln
				a.MetricsAddr = ln.Addr().String()
				mux := http.NewServeMux()
				mux.Handle("/metrics", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					a.refreshBackupMetrics(time.Now())
					a.Metrics.Handler().ServeHTTP(w, r)
				}))
				mux.HandleFunc("GET /readyz", a.readyz)
				a.metricsServer = &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
				go func() {
					if err := a.metricsServer.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) && a.Log != nil {
						a.Log.Warn("metrics server stopped", "error_class", "serve_failed")
					}
				}()
			}
		}
	})
}

// Close drains the scheduler, then active calls, then the notify worker, then the event
// hub, so the worker can still deliver any final finished event. The HTTP server must be
// shut down after this and the storage pool last (CloseStorage), so a persisting runner
// or scheduler never touches a closed pool. It is idempotent.
func (a *App) Close(ctx context.Context) error {
	if a == nil {
		return nil
	}
	var errs []error
	if a.Calls != nil {
		if err := a.Calls.Close(ctx); err != nil {
			errs = append(errs, fmt.Errorf("calls scheduler: %w", err))
		}
	}
	if a.CallsRunner != nil {
		if err := a.CallsRunner.Close(ctx); err != nil {
			errs = append(errs, fmt.Errorf("calls runner: %w", err))
		}
	}
	if a.Transcript != nil {
		if err := a.Transcript.Close(ctx); err != nil {
			errs = append(errs, fmt.Errorf("transcript: %w", err))
		}
	}
	if a.Notifications != nil {
		if err := a.Notifications.Close(ctx); err != nil {
			errs = append(errs, fmt.Errorf("notifications: %w", err))
		}
	}
	if a.Scheduler != nil {
		if err := a.Scheduler.Close(ctx); err != nil {
			errs = append(errs, fmt.Errorf("scheduler: %w", err))
		}
	}
	if a.Runner != nil {
		if err := a.Runner.Close(ctx); err != nil {
			errs = append(errs, fmt.Errorf("runner: %w", err))
		}
	}
	if a.notifyCancel != nil {
		a.notifyCancel()
		select {
		case <-a.notifyDone:
		case <-ctx.Done():
			errs = append(errs, fmt.Errorf("notify worker: %w", ctx.Err()))
		}
	}
	if a.privacyCancel != nil {
		a.privacyCancel()
		select {
		case <-a.privacyDone:
		case <-ctx.Done():
			errs = append(errs, fmt.Errorf("privacy workers: %w", ctx.Err()))
		}
	}
	if a.metricsServer != nil {
		if err := a.metricsServer.Shutdown(ctx); err != nil {
			errs = append(errs, fmt.Errorf("metrics server: %w", err))
		}
	} else if a.metricsListener != nil {
		_ = a.metricsListener.Close()
	}
	if a.Events != nil {
		if err := a.Events.Close(); err != nil {
			errs = append(errs, fmt.Errorf("events: %w", err))
		}
	}
	return errors.Join(errs...)
}

// privacyLoop runs the fail-closed retention and account-deletion workers on their
// configured ticks. Both are in-process and durable-leased; no destructive default.
func (a *App) privacyLoop(ctx context.Context) {
	defer close(a.privacyDone)
	retentionTick := time.NewTicker(a.Config.Retention.Tick)
	deletionTick := time.NewTicker(a.Config.Retention.AccountDeletionTick)
	defer retentionTick.Stop()
	defer deletionTick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-retentionTick.C:
			if a.DataPrivacy == nil {
				continue
			}
			result, err := a.DataPrivacy.RunRetention(ctx, "system", "scheduled retention tick")
			if err != nil && ctx.Err() == nil && a.Log != nil {
				a.Log.Warn("retention run failed", "error_class", "run_failed")
				if a.Metrics != nil {
					a.Metrics.Inc("insteadly_retention_jobs_total", map[string]string{"result": "failed"})
				}
				continue
			}
			if a.Metrics != nil && result.Claimed {
				a.Metrics.Inc("insteadly_retention_jobs_total", map[string]string{"result": "completed"})
			}
		case <-deletionTick.C:
			if a.DataPrivacy == nil {
				continue
			}
			processed, err := a.DataPrivacy.ProcessDeletions(ctx, 0)
			if a.Metrics != nil {
				if err != nil {
					a.Metrics.Inc("insteadly_deletion_jobs_total", map[string]string{"result": "failed"})
				} else if processed > 0 {
					a.Metrics.Inc("insteadly_deletion_jobs_total", map[string]string{"result": "processed"})
				}
			}
			if err != nil && ctx.Err() == nil && a.Log != nil {
				a.Log.Warn("account deletion pass failed", "error_class", "pass_failed")
			}
		}
	}
}

// CloseStorage releases the storage handle (the Postgres pool). It must be called last,
// after Close and HTTP shutdown. It is idempotent.
func (a *App) CloseStorage() error {
	if a == nil || a.storageCloser == nil {
		return nil
	}
	closer := a.storageCloser
	a.storageCloser = nil
	return closer.Close()
}

// storageOpenTimeout bounds pool creation and migration during startup.
const storageOpenTimeout = 30 * time.Second

// validateFirebaseStartup enforces the fail-closed production gates that depend on
// storage/content rather than only environment values. Development starts with an
// explicit legal-unavailable state instead.
func validateFirebaseStartup(cfg config.Config, site *publicsite.Site, store ports.IdentityStore) error {
	locale := "en"
	if site != nil {
		locale = site.DefaultLocaleCode()
	}
	return validateFirebaseStartupWithLegal(cfg, site, locale, store)
}

func validateFirebaseStartupWithLegal(cfg config.Config, legal ports.LegalDocumentSource, locale string, store ports.IdentityStore) error {
	if strings.TrimSpace(cfg.Auth.Mode) != "firebase" {
		return fmt.Errorf("production requires auth.mode=firebase")
	}
	if strings.TrimSpace(cfg.Firebase.ProjectID) == "" ||
		strings.TrimSpace(cfg.Firebase.APIKey) == "" ||
		strings.TrimSpace(cfg.Firebase.AuthDomain) == "" ||
		strings.TrimSpace(cfg.Firebase.AppID) == "" ||
		len(cfg.Auth.Methods) == 0 {
		return fmt.Errorf("firebase auth requires project id, api key, auth domain, app id and methods")
	}
	if cfg.Environment == "production" && strings.TrimSpace(cfg.Firebase.EmulatorHost) != "" {
		return fmt.Errorf("firebase auth emulator is refused in production")
	}
	if cfg.Environment == "production" {
		if err := validateFirebaseAdminCredentials(cfg.Firebase); err != nil {
			return err
		}
	}
	if cfg.Environment != "production" {
		return nil
	}
	if legal == nil {
		return fmt.Errorf("legal gate: required reviewed legal versions are unavailable")
	}
	if _, err := legal.RequiredLegalDocuments(context.Background(), locale); err != nil {
		return fmt.Errorf("legal gate: required reviewed legal versions are unavailable")
	}
	count, err := store.CountLegacyPasswordUsers(context.Background())
	if err != nil {
		return fmt.Errorf("legacy password user check: %w", err)
	}
	if count > 0 {
		return fmt.Errorf("auth gate: legacy password users remain; resolve them before enabling firebase mode")
	}
	return nil
}

func parseCallProfiles(raw string) map[string]calls.Profile {
	var decoded []struct {
		CallLanguage string `json:"call_language"`
		PromptPack   string `json:"prompt_pack"`
		STTLanguage  string `json:"stt_language"`
		TTSVoice     string `json:"tts_voice"`
	}
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return calls.DefaultProfiles()
	}
	out := make(map[string]calls.Profile, len(decoded))
	for _, p := range decoded {
		out[p.CallLanguage] = calls.Profile{CallLanguage: p.CallLanguage, PromptPack: p.PromptPack,
			STTLanguage: p.STTLanguage, TTSVoice: p.TTSVoice}
	}
	return out
}

func normaliseCatalogueMode(mode string) string {
	mode = strings.TrimSpace(mode)
	if mode == "" {
		return "shipping"
	}
	return mode
}

func normaliseCallPackMode(mode string) string {
	mode = strings.TrimSpace(mode)
	if mode == "" {
		return "disabled"
	}
	return mode
}

// validateTemporaryLaunchComposition is the server-side shutdown for both temporary
// launch scopes (checkout-only and arrange-calls). Calls, the scheduler, transcript
// capture, call providers and the intake/translator providers must be off before either
// restricted path may start. There is no config flag that can bypass this check.
func validateTemporaryLaunchComposition(cfg config.Config) error {
	if cfg.Calls.Enabled {
		return fmt.Errorf("temporary checkout launch refuses calls.enabled")
	}
	if cfg.Scheduler.Enabled {
		return fmt.Errorf("temporary checkout launch refuses scheduler.enabled")
	}
	if cfg.Transcript.Enabled {
		return fmt.Errorf("temporary checkout launch refuses call_transcript.enabled")
	}
	if cfg.Telephony.Provider != "stub" {
		return fmt.Errorf("temporary checkout launch refuses an active telephony provider")
	}
	if cfg.STT.Provider != "stub" || cfg.TTS.Provider != "stub" || cfg.Dialogue.Provider != "stub" {
		return fmt.Errorf("temporary checkout launch refuses active speech/dialogue providers")
	}
	if cfg.IntakeAssistant.Provider != "" && cfg.IntakeAssistant.Provider != "off" {
		return fmt.Errorf("temporary checkout launch refuses an active intake assistant provider")
	}
	if cfg.Translator.Provider != "" && cfg.Translator.Provider != "off" {
		return fmt.Errorf("temporary checkout launch refuses an active translator provider")
	}
	if cfg.PublicSite.AnalyticsProvider == "ga4" {
		return fmt.Errorf("temporary checkout launch refuses GA4 analytics")
	}
	return nil
}

// validateCatalogueComposition independently refuses the payment-test and live
// catalogue boundaries. The config loader applies the same rules; this is defence in
// depth for hand-built configs.
func validateCatalogueComposition(cfg config.Config) (string, error) {
	mode := normaliseCatalogueMode(cfg.Catalogue.Mode)
	environment := cfg.Environment
	if environment == "" {
		environment = "development"
	}
	switch mode {
	case "shipping":
		return mode, nil
	case "payment_test":
		if environment == "production" {
			return "", fmt.Errorf("catalogue mode payment_test is refused in production")
		}
		if normaliseCallPackMode(cfg.CallPacks.Mode) != "test" {
			return "", fmt.Errorf("catalogue mode payment_test requires call_packs mode test")
		}
		if !strings.HasPrefix(strings.TrimSpace(cfg.Payments.Stripe.SecretKey), "sk_test_") {
			return "", fmt.Errorf("catalogue mode payment_test requires a test-mode stripe secret key")
		}
		if strings.TrimSpace(cfg.CallPacks.StripeCreditsWebhookSecret) == "" {
			return "", fmt.Errorf("catalogue mode payment_test requires a pack webhook secret")
		}
		if strings.TrimSpace(cfg.HTTP.PublicURL) == "" {
			return "", fmt.Errorf("catalogue mode payment_test requires http.public_url")
		}
		if cfg.Calls.Enabled {
			return "", fmt.Errorf("catalogue mode payment_test is refused while calls are enabled")
		}
		return mode, nil
	case "live":
		if environment != "production" {
			return "", fmt.Errorf("catalogue mode live is allowed only in production")
		}
		if normaliseCallPackMode(cfg.CallPacks.Mode) != "live" {
			return "", fmt.Errorf("catalogue mode live requires call_packs mode live")
		}
		if key := strings.TrimSpace(cfg.Payments.Stripe.SecretKey); !strings.HasPrefix(key, "sk_live_") && !strings.HasPrefix(key, "rk_live_") {
			return "", fmt.Errorf("catalogue mode live requires a live-mode stripe secret key (sk_live_ or rk_live_)")
		}
		if strings.TrimSpace(cfg.CallPacks.StripeCreditsLiveWebhookSecret) == "" {
			return "", fmt.Errorf("catalogue mode live requires a live pack webhook secret")
		}
		if !strings.HasPrefix(strings.TrimSpace(cfg.HTTP.PublicURL), "https://") {
			return "", fmt.Errorf("catalogue mode live requires an https http.public_url")
		}
		return mode, nil
	default:
		return "", fmt.Errorf("unknown catalogue mode %q", mode)
	}
}

func buildCatalogue(mode string, cfg config.Config) (ports.CatalogueSource, error) {
	switch mode {
	case "shipping":
		return catalogueembedded.New()
	case "payment_test":
		return paymenttest.New()
	case "live":
		return cataloguelive.New(cataloguelive.Config{
			Prices: cfg.CallPacks.LivePriceIDs(), TaxTreatment: domain.TaxTreatment(cfg.CallPacks.TaxTreatment),
		})
	default:
		return nil, fmt.Errorf("unknown catalogue mode %q", mode)
	}
}

// validatePackPriceBindings fails startup when pack checkout is enabled but the server
// catalogue has an enabled offer without a Price binding for that mode. Live bindings
// must additionally not reuse an embedded test Price ID.
func validatePackPriceBindings(source ports.CatalogueSource, mode domain.PaymentMode) error {
	snapshot, err := source.Snapshot(context.Background())
	if err != nil {
		return fmt.Errorf("pack price binding: %w", err)
	}
	for _, pack := range snapshot.Packs {
		if !pack.Enabled {
			continue
		}
		if pack.StripePriceID == nil || strings.TrimSpace(*pack.StripePriceID) == "" {
			return fmt.Errorf("pack price binding: offer %s has no %s-mode Stripe Price ID", pack.OfferID, mode)
		}
		if mode == domain.PaymentModeLive && !strings.HasPrefix(strings.TrimSpace(*pack.StripePriceID), "price_") {
			return fmt.Errorf("pack price binding: offer %s live Price ID must start with price_", pack.OfferID)
		}
	}
	return nil
}

// loopbackAddr reports whether a host:port metrics address is loopback-only.
func loopbackAddr(addr string) bool {
	host, port, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil || port == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
