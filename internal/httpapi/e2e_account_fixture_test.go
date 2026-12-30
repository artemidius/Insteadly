package httpapi_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	directoryfixture "github.com/artemidius/insteadly/internal/adapters/directory/fixture"
	emailfake "github.com/artemidius/insteadly/internal/adapters/email/fake"
	idfake "github.com/artemidius/insteadly/internal/adapters/identity/fake"
	intakefake "github.com/artemidius/insteadly/internal/adapters/intake/fake"
	legalfake "github.com/artemidius/insteadly/internal/adapters/legal/fake"
	paymentsstripe "github.com/artemidius/insteadly/internal/adapters/payments/stripe"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	translatorfake "github.com/artemidius/insteadly/internal/adapters/translator/fake"
	"github.com/artemidius/insteadly/internal/app"
	coreadmin "github.com/artemidius/insteadly/internal/core/admin"
	coreauth "github.com/artemidius/insteadly/internal/core/auth"
	"github.com/artemidius/insteadly/internal/core/callcard"
	"github.com/artemidius/insteadly/internal/core/calls"
	"github.com/artemidius/insteadly/internal/core/config"
	corecredits "github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/dataprivacy"
	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/intake"
	"github.com/artemidius/insteadly/internal/core/notifications"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/support"
	"github.com/artemidius/insteadly/internal/core/transcript"
	"github.com/artemidius/insteadly/internal/httpapi"
	"github.com/artemidius/insteadly/internal/publicsite"
	"github.com/stripe/stripe-go/v87/webhook"
)

const e2ePhone = "+99900000000"

// e2eVerifyToken is the test-only resolver used by the fake provider. Tokens are
// base64url JSON claims prefixed with "e2e.". It exists only in this test process and
// makes no signature/revocation claims; no production config can select it.
type e2eClaims struct {
	UID           string `json:"uid"`
	Email         string `json:"email"`
	EmailVerified bool   `json:"email_verified"`
	Phone         string `json:"phone,omitempty"`
	SignProvider  string `json:"provider,omitempty"`
	Nonce         string `json:"nonce,omitempty"`
	AuthTime      int64  `json:"auth_time"`
	IssuedAt      int64  `json:"iat"`
	ExpiresAt     int64  `json:"exp"`
}

func makeE2EToken(claims e2eClaims) string {
	data, _ := json.Marshal(claims)
	return "e2e." + base64.RawURLEncoding.EncodeToString(data)
}

func e2eVerifyToken(raw string) (domain.VerifiedIdentity, error) {
	if !strings.HasPrefix(raw, "e2e.") {
		return domain.VerifiedIdentity{}, ports.ErrIdentityTokenInvalid
	}
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(raw, "e2e."))
	if err != nil {
		return domain.VerifiedIdentity{}, ports.ErrIdentityTokenInvalid
	}
	var claims e2eClaims
	if err := json.Unmarshal(data, &claims); err != nil {
		return domain.VerifiedIdentity{}, ports.ErrIdentityTokenInvalid
	}
	if claims.UID == "" || claims.Email == "" {
		return domain.VerifiedIdentity{}, ports.ErrIdentityIncomplete
	}
	expires := time.Unix(claims.ExpiresAt, 0)
	if !time.Now().Before(expires) {
		return domain.VerifiedIdentity{}, ports.ErrIdentityTokenInvalid
	}
	return domain.VerifiedIdentity{
		UID:            claims.UID,
		Email:          claims.Email,
		EmailVerified:  claims.EmailVerified,
		PhoneNumber:    claims.Phone,
		SignInProvider: claims.SignProvider,
		AuthTime:       time.Unix(claims.AuthTime, 0),
		IssuedAt:       time.Unix(claims.IssuedAt, 0),
		ExpiresAt:      expires,
	}, nil
}

// fixtureClock is the test-only mutable clock shared by the fixture services. The
// cached base is fixed; hooks may move the offset for the isolated pilot fixture.
type fixtureClock struct {
	base   time.Time
	offset atomic.Int64
}

func (c *fixtureClock) Now() time.Time {
	return c.base.Add(time.Duration(c.offset.Load()) * time.Second)
}

func (c *fixtureClock) SetOffset(seconds int64) { c.offset.Store(seconds) }

func (c *fixtureClock) Advance(seconds int64) { c.offset.Add(seconds) }

type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

type e2eCallsRunner struct {
	store      *local.Store
	now        func() time.Time
	transcript *transcript.Service
}

// Run advances the durable attempt through the engine states and returns a booked
// outcome. It is a fake runner for the browser fixture only; it never dials or uses a
// network/provider. The calls scheduler still performs its own credit/appointment
// validation and finalization after Run returns.
func (r *e2eCallsRunner) Run(ctx context.Context, id domain.OrderID) (domain.Order, error) {
	attemptID := domain.CallID(id)
	for _, status := range []domain.CallAttemptStatus{domain.AttemptDialing, domain.AttemptRinging, domain.AttemptInCall} {
		if _, err := r.store.CallStore().UpdateAttempt(ctx, attemptID, func(a *domain.CallAttempt) error {
			a.Status = status
			return nil
		}); err != nil {
			return domain.Order{}, err
		}
	}
	attempt, err := r.store.CallStore().GetAttempt(ctx, attemptID)
	if err != nil {
		return domain.Order{}, err
	}
	now := r.now()
	start := now.Add(2 * time.Hour)
	outcome := domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked", BookedSlot: &domain.BookedSlot{
		DateTime: start, EndsAt: func() *time.Time { v := start.Add(30 * time.Minute); return &v }(), Doctor: "Synthetic Doctor One",
		Practice: attempt.DialPractice.Name, ConfirmationCode: "E2E-SYNTHETIC",
	}}
	if r.transcript != nil {
		// Deterministic fake-runner utterances for the browser transcript journey. The
		// test-only fixture never records audio and the real agent is not used here.
		r.transcript.EmitTranscript(ports.TranscriptUtterance{
			CallID: attemptID, Speaker: domain.SpeakerAssistant,
			Text: "Guten Tag, ich bin der KI-Assistent.", At: now,
		})
		r.transcript.EmitTranscript(ports.TranscriptUtterance{
			CallID: attemptID, Speaker: domain.SpeakerPractice,
			Text: "Ich hätte gern einen Termin.", At: now,
		})
		r.transcript.EmitTranscript(ports.TranscriptUtterance{
			CallID: attemptID, Speaker: domain.SpeakerAssistant,
			Text: "Einen Moment bitte.", At: now,
		})
		// Let the browser fixture observe the calling state and live transcript while
		// the call is still in progress before the run finalizes.
		time.Sleep(250 * time.Millisecond)
	}
	if _, err := r.store.CallStore().UpdateAttempt(ctx, attemptID, func(a *domain.CallAttempt) error {
		a.Status = domain.AttemptFinished
		a.Outcome = &outcome
		return nil
	}); err != nil {
		return domain.Order{}, err
	}
	return domain.Order{ID: id, Status: domain.OrderFinished, Outcome: &outcome}, nil
}

func writeFixtureJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// TestE2EAccountFixtureServer is a test-only browser fixture. It serves the real embedded
// SPA/API with the fake legal source and an opaque-token test verifier, plus a
// test-only seeded app-session endpoint. It is skipped in normal test runs.
func TestE2EAccountFixtureServer(t *testing.T) {
	if os.Getenv("INSTEADLY_E2E_ACCOUNT_FIXTURE") != "1" {
		t.Skip("only started by the Playwright webServer fixture")
	}
	port := os.Getenv("INSTEADLY_E2E_ACCOUNT_PORT")
	if port == "" {
		port = "18082"
	}
	pilotMode := os.Getenv("INSTEADLY_E2E_PILOT") == "1"
	cfg := config.Config{
		Environment: "development",
		HTTP:        config.HTTP{Addr: "127.0.0.1:" + port, PublicURL: "http://127.0.0.1:" + port},
		Telephony:   config.Telephony{Provider: "stub"},
		STT:         config.STT{Provider: "stub"},
		TTS:         config.TTS{Provider: "stub"},
		Dialogue:    config.Dialogue{Provider: "stub"},
		Storage:     config.Storage{Provider: "local", Local: config.Local{Dir: t.TempDir()}},
		Auth: config.Auth{
			Mode:       "firebase",
			SessionTTL: time.Hour,
			CookieName: "insteadly_session",
			BcryptCost: 4,
			Methods:    []string{"password", "phone"},
		},
		Firebase: config.Firebase{
			ProjectID:  "demo-insteadly",
			APIKey:     "public-e2e-key",
			AuthDomain: "demo-insteadly.firebaseapp.com",
			AppID:      "1:123456:web:e2e",
		},
		PublicSite: config.PublicSite{Origin: "http://127.0.0.1:" + port, AnalyticsProvider: "off"},
		// Test-only test-mode pack composition. The keys are synthetic fixture values and
		// point at the in-process fake Stripe server below; no real Stripe call is made.
		Payments:  config.Payments{Provider: "stub", Stripe: config.Stripe{SecretKey: "sk_test_e2e_fixture"}},
		CallPacks: config.CallPacks{Mode: "test", StripeCreditsWebhookSecret: "whsec_e2e_fixture"},
		Log:       config.Log{Level: "error", Format: "text"},
	}
	store, err := local.New(cfg.Storage.Local.Dir)
	if err != nil {
		t.Fatalf("local.New: %v", err)
	}
	testCatalogue, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	site, err := publicsite.New(cfg.PublicSite, testCatalogue, publicsite.Options{
		CheckoutEnabled: cfg.CallPacks.Mode == "test",
	})
	if err != nil {
		t.Fatal(err)
	}
	legal := legalfake.New()
	provider := idfake.New()
	provider.SetTokenResolver(e2eVerifyToken)
	identity := coreauth.NewFirebaseService(store, store, provider, legal, cfg.Auth.SessionTTL)
	// Test-only 3A composition. The fixture uses the synthetic test dataset, fixture
	// catalogue and fake assistant with the test-only auth provider and local test DB.
	directoryReader, err := directoryfixture.New()
	if err != nil {
		t.Fatal(err)
	}
	var callConsent ports.CallConsentSource = legal
	directoryService := &directory.Service{Reader: directoryReader, Catalogue: testCatalogue, AllowSynthetic: true}
	callCardService := &callcard.Service{
		Store:           store,
		Directory:       directoryService,
		Catalogue:       testCatalogue,
		Legal:           callConsent,
		MaxCreditSpend:  1,
		ReviewedLocales: []string{"en"},
	}
	var assistantPort ports.IntakeAssistant = intakefake.New()
	assistantService := &intake.Service{
		Assistant:        assistantPort,
		Validator:        callCardService,
		RateLimitPerHour: 1000,
		Timeout:          2 * time.Second,
	}
	// The default browser fixture uses a loopback fake Stripe API server. When
	// INSTEADLY_E2E_REAL_STRIPE=1 is set for the separately gated §9.6 evidence run, the
	// same test-only fixture/seeded session uses the real test-mode PackAdapter with
	// env-supplied keys and no fake BaseURL. This selector exists only in this test
	// process; production config cannot select the fixture or this mode.
	realStripeMode := os.Getenv("INSTEADLY_E2E_REAL_STRIPE") == "1"
	base := "http://127.0.0.1:" + port
	var packAdapter *paymentsstripe.PackAdapter
	if realStripeMode {
		secretKey := strings.TrimSpace(os.Getenv("INSTEADLY_STRIPE_SECRET_KEY"))
		webhookSecret := strings.TrimSpace(os.Getenv("INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET"))
		if secretKey == "" || webhookSecret == "" {
			t.Fatal("real Stripe fixture mode requires INSTEADLY_STRIPE_SECRET_KEY and INSTEADLY_STRIPE_CREDITS_WEBHOOK_SECRET")
		}
		cfg.Payments.Stripe.SecretKey = secretKey
		cfg.CallPacks.StripeCreditsWebhookSecret = webhookSecret
		adapter, err := paymentsstripe.NewPackAdapter(paymentsstripe.PackConfig{
			Mode:      domain.PaymentModeTest,
			SecretKey: secretKey, WebhookSecret: webhookSecret, PublicURL: base,
		})
		if err != nil {
			t.Fatalf("real pack adapter: %v", err)
		}
		packAdapter = adapter
	} else {
		// The fake Stripe API server returns a loopback test-checkout page URL so the
		// browser journey stays loopback-only. No real Stripe network call is made.
		fakeStripe := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodPost && r.URL.Path == "/v1/checkout/sessions":
				if err := r.ParseForm(); err != nil {
					http.Error(w, `{"error":{"message":"bad form"}}`, http.StatusBadRequest)
					return
				}
				purchaseID := r.PostForm.Get("metadata[purchase_id]")
				sessionID := "cs_test_" + purchaseID
				checkoutURL := base + "/__e2e/fake-stripe/checkout?purchase=" + url.QueryEscape(purchaseID) + "&session=" + url.QueryEscape(sessionID)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id": sessionID, "object": "checkout.session", "url": checkoutURL,
				})
			case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/v1/checkout/sessions/"):
				sessionID := strings.TrimPrefix(r.URL.Path, "/v1/checkout/sessions/")
				purchaseID := strings.TrimPrefix(sessionID, "cs_test_")
				checkoutURL := base + "/__e2e/fake-stripe/checkout?purchase=" + url.QueryEscape(purchaseID) + "&session=" + url.QueryEscape(sessionID)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"id": sessionID, "object": "checkout.session", "url": checkoutURL,
				})
			default:
				http.Error(w, `{"error":{"message":"unexpected path"}}`, http.StatusNotFound)
			}
		}))
		adapter, err := paymentsstripe.NewPackAdapter(paymentsstripe.PackConfig{
			Mode:      domain.PaymentModeTest,
			SecretKey: "sk_test_e2e_fixture", WebhookSecret: "whsec_e2e_fixture",
			PublicURL: base, BaseURL: fakeStripe.URL,
		})
		if err != nil {
			t.Fatalf("pack adapter: %v", err)
		}
		packAdapter = adapter
	}
	creditsService := &corecredits.Service{
		Store: store, Catalogue: testCatalogue, Payments: packAdapter, Reconciler: packAdapter,
		Requests: store, Mode: domain.PaymentModeTest,
	}
	// Test-only Stage 4A composition. The browser fixture shares one clock with the local
	// call store, a loopback fake runner and the real scheduler/finalizer. No real
	// telephony, credits provider or LLM is contacted.
	callsNow := time.Date(2026, 12, 21, 9, 30, 0, 0, time.UTC)
	clock := &fixtureClock{base: callsNow}
	clockNow := clock.Now
	store.SetClock(clockNow)
	if pilotMode {
		creditsService.Now = clockNow
	}
	logBuf := &lockedBuffer{}
	logWriter := io.Discard
	if pilotMode {
		logWriter = logBuf
	}
	testLog := slog.New(slog.NewTextHandler(logWriter, nil))
	transcriptService := &transcript.Service{
		Store: store.TranscriptStore(), Consent: callConsent, Translator: translatorfake.New(),
		Events: transcript.NewHub(32), Clock: clockNow,
		Log: testLog,
		Config: transcript.Config{
			Enabled: true, Retention: 24 * time.Hour, QueueDepth: 32,
			PollInterval: 25 * time.Millisecond, TranslationBackoff: time.Second,
			MaxTranslationAttempts: 3,
		},
	}
	transcriptService.Start(context.Background())
	t.Cleanup(func() { _ = transcriptService.Close(context.Background()) })
	var callsRunner calls.Runner = &e2eCallsRunner{store: store, now: clockNow, transcript: transcriptService}
	callsService := &calls.Service{
		Store: store.CallStore(), Credits: creditsService, Resolver: directoryService,
		Catalogue: testCatalogue, Consent: callConsent, Users: store, Cards: store,
		Runner: callsRunner,
		Events: calls.NewStatusHub(32), Registry: calls.NewActiveRegistry(),
		Clock: clockNow, Profiles: calls.DefaultProfiles(),
		Config: calls.Config{Tick: 100 * time.Millisecond},
	}
	// Test-only Stage 5A composition. Both fixtures use an in-memory fake sender (no
	// network, never config-selectable), so the notification page reports email
	// available. The non-pilot fixture keeps the original email-off policy defaults.
	// The isolated pilot fixture uses a test-only policy with both channels enabled and
	// the credit expiry sweep, so the pilot journey can verify exact in-app/email
	// behaviour.
	notificationPolicy := notifications.Policy{Version: "synthetic-e2e-policy", Defaults: notifications.Defaults{
		CallOutcomesEmail: false, CallOutcomesInApp: true, CreditExpiryEmail: false, CreditExpiryInApp: true,
	}}
	emailSender := emailfake.New()
	emailSenderPort := ports.EmailSender(emailSender)
	var expiryExpirer notifications.ExpiryExpirer
	var expiryInterval time.Duration
	if pilotMode {
		notificationPolicy = notifications.Policy{Version: "synthetic-e2e-pilot-policy", Defaults: notifications.Defaults{
			CallOutcomesEmail: true, CallOutcomesInApp: true, CreditExpiryEmail: true, CreditExpiryInApp: true,
		}}
		expiryExpirer = creditsService
		expiryInterval = time.Minute
	}
	notificationService := &notifications.Service{
		Store: store, Source: store, Auth: store, Sender: emailSenderPort,
		Policy: notificationPolicy, EmailFrom: "pilot-no-reply@example.test", HashKey: "synthetic-e2e-hash-key",
		PublicOrigin: base, Expiry: expiryExpirer, ExpiryInterval: expiryInterval,
		ReviewedLocales: []string{"en"}, DefaultLocale: "en", Tick: time.Second,
		Now: clockNow, WorkerID: "e2e-notify", Log: testLog,
	}
	var supportService *support.Service
	var privacyService *dataprivacy.Service
	var pilotAdmin, pilotAgent domain.User
	if pilotMode {
		ctx := context.Background()
		var err error
		pilotAdmin, _, err = store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
			FirebaseUID: "pilot-privacy-admin-uid", Email: "pilot-privacy-admin@example.test", EmailVerified: true,
		})
		if err != nil {
			t.Fatalf("pilot admin user: %v", err)
		}
		pilotAgent, _, err = store.UpsertFirebaseUser(ctx, domain.FirebaseUserInput{
			FirebaseUID: "pilot-support-agent-uid", Email: "pilot-support-agent@example.test", EmailVerified: true,
		})
		if err != nil {
			t.Fatalf("pilot agent user: %v", err)
		}
		supportNotice, noticeErr := support.LoadNotice(filepath.Join("..", "..", "deploy", "phase7e", "support-notice.provisional.json"))
		if noticeErr != nil {
			t.Fatalf("pilot support notice: %v", noticeErr)
		}
		supportService = &support.Service{
			Store: store, Users: store, Calls: callsService.Store, Credits: creditsService,
			Transcript: transcriptService.Store, MaxGrantTTL: time.Hour, Now: clockNow, Log: testLog,
			Notice: &supportNotice,
		}
		if err := supportService.AddOperator(ctx, support.OperatorInput{
			ActorID: pilotAdmin.ID, TargetID: pilotAdmin.ID, Role: domain.SupportRolePrivacyAdmin,
			Actor: "e2e-fixture", Reason: "synthetic pilot bootstrap", Bootstrap: true,
		}); err != nil {
			t.Fatalf("pilot admin operator: %v", err)
		}
		if err := supportService.AddOperator(ctx, support.OperatorInput{
			ActorID: pilotAdmin.ID, TargetID: pilotAgent.ID, Role: domain.SupportRoleSupportAgent,
			Actor: "e2e-fixture", Reason: "synthetic pilot support agent",
		}); err != nil {
			t.Fatalf("pilot agent operator: %v", err)
		}
		privacyService = &dataprivacy.Service{
			Store: store, Policy: dataprivacy.Policy{
				Version: "synthetic-e2e-pilot-policy",
				Retention: dataprivacy.RetentionPolicy{
					CallHealth: 24 * time.Hour, Notifications: 24 * time.Hour, EmailSuppressions: 24 * time.Hour,
					LegalAcceptances: 24 * time.Hour, LegalAcceptancesOnDeletion: "delete",
					DataRightsRecords: 24 * time.Hour, SupportAuditRetain: true, FinancialPurge: false,
				},
				Export: dataprivacy.ExportPolicy{
					IncludeSupportAuditSummaries: false, IncludeThirdPartySpeech: false,
				},
			},
			Notifications: store, Calls: callsService, Support: store, Authorizer: supportService,
			Auth: store, Identity: store, CardStore: store, CallStore: callsService.Store,
			Transcript: transcriptService.Store, Credits: creditsService, Batch: 100, Log: testLog, Now: clockNow,
		}
	}
	application := &app.App{
		Config:        cfg,
		Storage:       store,
		Identity:      identity,
		Admin:         &coreadmin.Service{Store: store, Users: store},
		Legal:         legal,
		PublicSite:    site,
		Catalogue:     testCatalogue,
		Directory:     directoryService,
		CallCards:     callCardService,
		Assistant:     assistantService,
		CallConsent:   legal,
		Credits:       creditsService,
		Calls:         callsService,
		Transcript:    transcriptService,
		Notifications: notificationService,
		Support:       supportService,
		DataPrivacy:   privacyService,
		PackPayments:  packAdapter,
		Log:           testLog,
	}
	apiServer := httpapi.New(cfg, application, "e2e")

	mux := http.NewServeMux()
	// Test-only switches for the browser journeys: the call-consent shipping scope is
	// absent by default in production, so the fixture can simulate it becoming
	// unavailable, and the assistant can be switched off. No production route exists.
	mux.HandleFunc("/__e2e/notifications/run", func(w http.ResponseWriter, r *http.Request) {
		if err := notificationService.RunOnce(r.Context()); err != nil {
			http.Error(w, "fixture notification sweep failed", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__e2e/call-consent", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("mode") {
		case "unavailable":
			legal.CallDocs = nil
		default:
			legal.CallDocs = legalfake.New().CallDocs
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__e2e/calls/drive", func(w http.ResponseWriter, r *http.Request) {
		email := strings.TrimSpace(r.URL.Query().Get("email"))
		if email == "" {
			http.Error(w, "email is required", http.StatusBadRequest)
			return
		}
		user, err := store.GetUserByEmail(r.Context(), email)
		if err != nil {
			http.Error(w, "user not found", http.StatusNotFound)
			return
		}
		if _, err := creditsService.GrantAdmin(r.Context(), corecredits.AdminGrantInput{
			UserID: user.ID, Credits: 2, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna",
			ExpiresAt: clockNow().AddDate(0, 1, 0), Actor: "e2e", Reason: "synthetic fixture credits",
			IdempotencyKey: "e2e-calls-" + string(user.ID),
		}); err != nil {
			http.Error(w, "fixture credits failed", http.StatusInternalServerError)
			return
		}
		if err := store.CallStore().WriteCallControl(r.Context(), domain.CallControl{
			DialingEnabled: true, Actor: "e2e", Reason: "synthetic fixture", UpdatedAt: clockNow(),
		}); err != nil {
			http.Error(w, "fixture control failed", http.StatusInternalServerError)
			return
		}
		for i := 0; i < 2; i++ {
			if err := callsService.RunOnce(r.Context()); err != nil {
				http.Error(w, "fixture scheduler failed", http.StatusInternalServerError)
				return
			}
			waitCtx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
			err := callsService.Wait(waitCtx)
			cancel()
			if err != nil {
				http.Error(w, "fixture scheduler wait failed", http.StatusInternalServerError)
				return
			}
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__e2e/assistant", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("mode") {
		case "off":
			assistantService.Assistant = nil
		default:
			assistantService.Assistant = intakefake.New()
		}
		w.WriteHeader(http.StatusNoContent)
	})
	if !realStripeMode {
		mux.HandleFunc("/__e2e/fake-stripe/checkout", func(w http.ResponseWriter, r *http.Request) {
			purchaseID := r.URL.Query().Get("purchase")
			sessionID := r.URL.Query().Get("session")
			if purchaseID == "" || sessionID == "" {
				http.Error(w, "purchase and session are required", http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprintf(w, `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Fake Stripe test checkout</title></head><body>
	<h1>Fake Stripe test checkout</h1>
	<p>Test mode only. No real card data or live payment is used.</p>
	<p><a href="/__e2e/fake-stripe/complete?purchase=%s&session=%s">Pay (test)</a></p>
	<p><a href="/__e2e/fake-stripe/fail?purchase=%s&session=%s">Fail payment (test)</a></p>
	<p><a href="/app/credits?checkout=cancelled">Cancel</a></p>
	</body></html>`, url.QueryEscape(purchaseID), url.QueryEscape(sessionID), url.QueryEscape(purchaseID), url.QueryEscape(sessionID))
		})
		signAndPostPackEvent := func(payload string) error {
			signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{
				Payload: []byte(payload), Secret: cfg.CallPacks.StripeCreditsWebhookSecret,
			})
			req, err := http.NewRequest(http.MethodPost, base+"/webhooks/payments/stripe/credits", strings.NewReader(string(signed.Payload)))
			if err != nil {
				return err
			}
			req.Header.Set("Stripe-Signature", signed.Header)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return err
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("webhook status %d", resp.StatusCode)
			}
			return nil
		}
		mux.HandleFunc("/__e2e/fake-stripe/complete", func(w http.ResponseWriter, r *http.Request) {
			purchaseID := r.URL.Query().Get("purchase")
			sessionID := r.URL.Query().Get("session")
			purchase, err := creditsService.Store.GetPurchaseByID(r.Context(), domain.PurchaseID(purchaseID))
			if err != nil {
				http.Error(w, "purchase not found", http.StatusNotFound)
				return
			}
			paymentIntentID := "pi_e2e_" + string(purchase.ID)
			payload := fmt.Sprintf(`{
				"id": "evt_e2e_paid_%s", "object": "event", "type": "checkout.session.completed",
				"created": %d,
				"data": {"object": {
					"id": %q, "object": "checkout.session", "payment_status": "paid",
					"amount_subtotal": %d, "amount_total": %d, "total_details": {"amount_tax": 0},
					"currency": "eur", "metadata": {"purchase_id": %q},
					"payment_intent": {"id": %q},
					"invoice": {"id": "in_e2e_%s"}
				}}
			}`, purchase.ID, time.Now().Unix(), sessionID, purchase.PriceMinor, purchase.PriceMinor,
				purchase.ID, paymentIntentID, purchase.ID)
			if err := signAndPostPackEvent(payload); err != nil {
				http.Error(w, "fake webhook failed", http.StatusInternalServerError)
				return
			}
			// A separate charge.succeeded event carries the receipt metadata, matching the
			// event set the host test endpoint must subscribe to.
			chargePayload := fmt.Sprintf(`{
				"id": "evt_e2e_charge_%s", "object": "event", "type": "charge.succeeded",
				"created": %d,
				"data": {"object": {
					"id": "ch_e2e_%s", "object": "charge", "amount": %d, "amount_refunded": 0,
					"paid": true, "currency": "eur", "receipt_url": "https://receipt.e2e.test/%s",
					"metadata": {"purchase_id": %q},
					"payment_intent": {"id": %q}
				}}
			}`, purchase.ID, time.Now().Unix(), purchase.ID, purchase.PriceMinor,
				purchase.ID, purchase.ID, paymentIntentID)
			if err := signAndPostPackEvent(chargePayload); err != nil {
				http.Error(w, "fake webhook failed", http.StatusInternalServerError)
				return
			}
			http.Redirect(w, r, base+"/app/credits?checkout=success&purchase="+url.QueryEscape(string(purchase.ID)), http.StatusFound)
		})
		mux.HandleFunc("/__e2e/fake-stripe/fail", func(w http.ResponseWriter, r *http.Request) {
			purchase, err := creditsService.Store.GetPurchaseByID(r.Context(), domain.PurchaseID(r.URL.Query().Get("purchase")))
			if err != nil {
				http.Error(w, "purchase not found", http.StatusNotFound)
				return
			}
			payload := fmt.Sprintf(`{
				"id": "evt_e2e_fail_%s", "object": "event", "type": "checkout.session.async_payment_failed",
				"created": %d,
				"data": {"object": {
					"id": %q, "object": "checkout.session", "payment_status": "unpaid",
					"amount_subtotal": %d, "amount_total": %d,
					"currency": "eur", "metadata": {"purchase_id": %q}
				}}
			}`, purchase.ID, time.Now().Unix(), r.URL.Query().Get("session"), purchase.PriceMinor, purchase.PriceMinor, purchase.ID)
			if err := signAndPostPackEvent(payload); err != nil {
				http.Error(w, "fake webhook failed", http.StatusInternalServerError)
				return
			}
			http.Redirect(w, r, base+"/app/credits?checkout=success&purchase="+url.QueryEscape(string(purchase.ID)), http.StatusFound)
		})
		mux.HandleFunc("/__e2e/credits", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("mode") == "disabled" {
				creditsService.Mode = domain.PaymentModeDisabled
			} else {
				creditsService.Mode = domain.PaymentModeTest
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("/__e2e/fake-stripe/refund", func(w http.ResponseWriter, r *http.Request) {
			purchase, err := creditsService.Store.GetPurchaseByID(r.Context(), domain.PurchaseID(r.URL.Query().Get("purchase")))
			if err != nil {
				http.Error(w, "purchase not found", http.StatusNotFound)
				return
			}
			payload := fmt.Sprintf(`{
				"id": "evt_e2e_refund_%s", "object": "event", "type": "charge.refunded",
				"created": %d,
				"data": {"object": {
					"id": "ch_e2e_%s", "object": "charge", "amount": %d, "amount_refunded": %d,
					"paid": true, "currency": "eur", "metadata": {"purchase_id": %q},
					"payment_intent": {"id": %q}
				}}
			}`, purchase.ID, time.Now().Unix(), purchase.ID, purchase.PriceMinor, purchase.PriceMinor,
				purchase.ID, purchase.StripePaymentIntentID)
			if err := signAndPostPackEvent(payload); err != nil {
				http.Error(w, "fake webhook failed", http.StatusInternalServerError)
				return
			}
			http.Redirect(w, r, base+"/app/credits?checkout=success&purchase="+url.QueryEscape(string(purchase.ID)), http.StatusFound)
		})
	}
	mux.HandleFunc("/__e2e/promos/create", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		user, err := store.GetUserByEmail(r.Context(), strings.TrimSpace(q.Get("email")))
		if err != nil {
			http.Error(w, "user not found", http.StatusNotFound)
			return
		}
		if user.Role.Normalized() != domain.UserRoleAdmin {
			http.Error(w, "promo creator must be an admin", http.StatusForbidden)
			return
		}
		points := 250
		if raw := strings.TrimSpace(q.Get("points")); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed <= 0 {
				http.Error(w, "points must be a positive integer", http.StatusBadRequest)
				return
			}
			points = parsed
		}
		limit := 1
		if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed <= 0 {
				http.Error(w, "limit must be a positive integer", http.StatusBadRequest)
				return
			}
			limit = parsed
		}
		date := strings.TrimSpace(q.Get("activate_before"))
		if date == "" {
			date = "2035-01-01"
		}
		deadline, err := domain.ParsePromoActivateBefore(date)
		if err != nil {
			http.Error(w, "activate_before must be a YYYY-MM-DD UTC date", http.StatusBadRequest)
			return
		}
		for attempt := 0; attempt < 5; attempt++ {
			code, err := domain.NewPromoCode()
			if err != nil {
				http.Error(w, "promo generation failed", http.StatusInternalServerError)
				return
			}
			promo := domain.PromoCode{
				ID: domain.NewPromoCodeID(), Code: code, Points: points,
				ActivateBefore: deadline, ActivationLimit: limit, ActivationsUsed: 0,
				CreatedBy: user.ID, CreatedAt: clockNow().UTC(),
			}
			audit := domain.OperatorAuditEvent{
				ID: domain.NewOperatorAuditID(), OccurredAt: promo.CreatedAt, ActorKind: "admin",
				ActorUserID: user.ID, ActorRole: "admin", Action: domain.PromoActionCodeCreate,
				SubjectType: domain.PromoSubjectType, SubjectID: promo.ID,
				Outcome: "allowed", ReasonCode: domain.PromoReasonCodeCreated,
			}
			if err := store.CreatePromoCode(r.Context(), promo, audit); err != nil {
				if errors.Is(err, ports.ErrConflict) {
					continue
				}
				http.Error(w, "promo create failed", http.StatusInternalServerError)
				return
			}
			writeFixtureJSON(w, http.StatusOK, map[string]any{
				"id": promo.ID, "code": promo.Code, "points": promo.Points,
			})
			return
		}
		http.Error(w, "promo generation attempts exhausted", http.StatusInternalServerError)
	})
	if pilotMode {
		mux.HandleFunc("/__e2e/clock", func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			if q.Get("reset") == "1" {
				clock.SetOffset(0)
			}
			if raw := q.Get("offset_seconds"); raw != "" {
				seconds, err := strconv.ParseInt(raw, 10, 64)
				if err != nil {
					http.Error(w, "offset_seconds must be an integer", http.StatusBadRequest)
					return
				}
				clock.SetOffset(seconds)
			}
			if raw := q.Get("advance_seconds"); raw != "" {
				seconds, err := strconv.ParseInt(raw, 10, 64)
				if err != nil {
					http.Error(w, "advance_seconds must be an integer", http.StatusBadRequest)
					return
				}
				clock.Advance(seconds)
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("/__e2e/logs", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = io.WriteString(w, logBuf.String())
		})
		mux.HandleFunc("/__e2e/notifications/sweep", func(w http.ResponseWriter, r *http.Request) {
			if err := notificationService.SweepFacts(r.Context()); err != nil {
				http.Error(w, "fixture notification sweep failed", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("/__e2e/notifications/status", func(w http.ResponseWriter, r *http.Request) {
			status, err := notificationService.Status(r.Context())
			if err != nil {
				http.Error(w, "fixture notification status failed", http.StatusInternalServerError)
				return
			}
			counts := make(map[string]int, len(status.Email))
			for state, count := range status.Email {
				counts[string(state)] = count
			}
			writeFixtureJSON(w, http.StatusOK, map[string]any{"pending": status.Pending, "email": counts})
		})
		mux.HandleFunc("/__e2e/notifications/email", func(w http.ResponseWriter, _ *http.Request) {
			sent := emailSender.Sent()
			out := make([]map[string]any, 0, len(sent))
			for _, message := range sent {
				out = append(out, map[string]any{
					"provider_message_id": "fake:" + message.IdempotencyKey,
					"idempotency_key":     message.IdempotencyKey,
					"recipient":           message.Recipient,
					"subject":             message.Subject,
					"text":                message.Text,
					"html":                message.HTML,
				})
			}
			writeFixtureJSON(w, http.StatusOK, out)
		})
		mux.HandleFunc("/__e2e/notifications/bounce", func(w http.ResponseWriter, r *http.Request) {
			providerMessageID := strings.TrimSpace(r.URL.Query().Get("provider_message_id"))
			if providerMessageID == "" {
				http.Error(w, "provider_message_id is required", http.StatusBadRequest)
				return
			}
			kind := strings.TrimSpace(r.URL.Query().Get("kind"))
			if kind == "" {
				kind = "bounce"
			}
			if err := notificationService.ApplyEmailFeedback(r.Context(), providerMessageID, kind); err != nil {
				http.Error(w, "fixture feedback failed", http.StatusConflict)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("/__e2e/support/grant", func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			operatorEmail := strings.TrimSpace(q.Get("operator"))
			subjectID := strings.TrimSpace(q.Get("subject"))
			if operatorEmail == "" || subjectID == "" {
				http.Error(w, "operator and subject are required", http.StatusBadRequest)
				return
			}
			scope := strings.TrimSpace(q.Get("scope"))
			if scope == "" {
				scope = domain.SupportScopeMetadata
			}
			subjectType := strings.TrimSpace(q.Get("subject_type"))
			if subjectType == "" {
				subjectType = domain.SupportSubjectCallRequest
			}
			ttl := int64(300)
			if raw := q.Get("ttl_seconds"); raw != "" {
				parsed, err := strconv.ParseInt(raw, 10, 64)
				if err != nil || parsed <= 0 {
					http.Error(w, "ttl_seconds must be a positive integer", http.StatusBadRequest)
					return
				}
				ttl = parsed
			}
			operator, err := store.GetUserByEmail(r.Context(), operatorEmail)
			if err != nil {
				http.Error(w, "operator not found", http.StatusNotFound)
				return
			}
			grant, err := supportService.CreateGrant(r.Context(), support.GrantInput{
				ActorID: pilotAdmin.ID, OperatorID: operator.ID, SubjectType: subjectType,
				SubjectID: subjectID, Scope: scope, TicketRef: "E2E-TICKET",
				Reason:    "synthetic pilot support grant",
				ExpiresAt: clockNow().Add(time.Duration(ttl) * time.Second),
			})
			if err != nil {
				http.Error(w, "fixture grant failed", http.StatusBadRequest)
				return
			}
			writeFixtureJSON(w, http.StatusOK, map[string]any{"id": grant.ID, "expires_at": grant.ExpiresAt})
		})
		mux.HandleFunc("/__e2e/privacy/counts", func(w http.ResponseWriter, r *http.Request) {
			userID := domain.UserID(strings.TrimSpace(r.URL.Query().Get("user")))
			if userID == "" {
				http.Error(w, "user is required", http.StatusBadRequest)
				return
			}
			counts := make(map[string]int, len(domain.DataClasses))
			for _, class := range domain.DataClasses {
				count, err := privacyService.Store.CountUserClass(r.Context(), userID, class)
				if err != nil {
					http.Error(w, "fixture counts failed", http.StatusInternalServerError)
					return
				}
				counts[class] = count
			}
			if events, err := supportService.Store.ListOperatorAuditForUser(r.Context(), userID, 100000); err == nil {
				counts[domain.DataClassSupportAudit] = len(events)
			}
			writeFixtureJSON(w, http.StatusOK, counts)
		})
		mux.HandleFunc("/__e2e/privacy/deletion-status", func(w http.ResponseWriter, r *http.Request) {
			userID := domain.UserID(strings.TrimSpace(r.URL.Query().Get("user")))
			if userID == "" {
				http.Error(w, "user is required", http.StatusBadRequest)
				return
			}
			req, steps, err := privacyService.DeletionStatus(r.Context(), userID)
			if errors.Is(err, ports.ErrNotFound) {
				writeFixtureJSON(w, http.StatusOK, map[string]any{"found": false})
				return
			}
			if err != nil {
				http.Error(w, "fixture deletion status failed", http.StatusInternalServerError)
				return
			}
			stepViews := make([]map[string]any, 0, len(steps))
			for _, step := range steps {
				stepViews = append(stepViews, map[string]any{
					"data_class": step.DataClass, "state": step.State,
					"rows_deleted": step.RowsDeleted, "rows_retained": step.RowsRetained,
					"error_class": step.ErrorClass,
				})
			}
			writeFixtureJSON(w, http.StatusOK, map[string]any{
				"found": true, "data_state": req.DataState, "data_attempts": req.DataAttempts,
				"last_error_class": req.LastErrorClass, "policy_version": req.PolicyVersion,
				"data_completed_at": req.DataCompletedAt, "steps": stepViews,
			})
		})
		mux.HandleFunc("/__e2e/privacy/deletions/run", func(w http.ResponseWriter, r *http.Request) {
			processed, err := privacyService.ProcessDeletions(r.Context(), 100)
			if err != nil {
				http.Error(w, "fixture deletion worker failed", http.StatusInternalServerError)
				return
			}
			writeFixtureJSON(w, http.StatusOK, map[string]any{"processed": processed})
		})
		mux.HandleFunc("/__e2e/retention/run", func(w http.ResponseWriter, r *http.Request) {
			result, err := privacyService.RunRetention(r.Context(), "e2e-fixture", "synthetic pilot retention")
			if err != nil {
				http.Error(w, "fixture retention failed", http.StatusInternalServerError)
				return
			}
			writeFixtureJSON(w, http.StatusOK, map[string]any{
				"run_id": result.RunID, "claimed": result.Claimed, "counts": result.Counts,
			})
		})
		mux.HandleFunc("/__e2e/retention/last-run", func(w http.ResponseWriter, r *http.Request) {
			runs, err := privacyService.Store.ListRetentionRuns(r.Context(), 1)
			if err != nil {
				http.Error(w, "fixture retention runs failed", http.StatusInternalServerError)
				return
			}
			if len(runs) == 0 {
				writeFixtureJSON(w, http.StatusOK, map[string]any{"found": false})
				return
			}
			run := runs[0]
			writeFixtureJSON(w, http.StatusOK, map[string]any{
				"found": true, "run_id": run.ID, "policy_version": run.PolicyVersion,
				"state": run.State, "counts": run.Counts, "error_class": run.ErrorClass,
			})
		})
		mux.HandleFunc("/__e2e/retention/hold", func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			hold, err := privacyService.AddHold(r.Context(), dataprivacy.HoldInput{
				UserID: strings.TrimSpace(q.Get("user")), DataClass: strings.TrimSpace(q.Get("class")),
				ReasonCode: strings.TrimSpace(q.Get("reason_code")), TicketRef: strings.TrimSpace(q.Get("ticket")),
				Actor: string(pilotAdmin.ID),
			})
			if err != nil {
				http.Error(w, "fixture hold failed", http.StatusBadRequest)
				return
			}
			writeFixtureJSON(w, http.StatusOK, map[string]any{"id": hold.ID, "data_class": hold.DataClass})
		})
		mux.HandleFunc("/__e2e/retention/hold/release", func(w http.ResponseWriter, r *http.Request) {
			holdID := strings.TrimSpace(r.URL.Query().Get("id"))
			if holdID == "" {
				http.Error(w, "id is required", http.StatusBadRequest)
				return
			}
			if err := privacyService.ReleaseHold(r.Context(), holdID, string(pilotAdmin.ID), "synthetic pilot hold release"); err != nil {
				http.Error(w, "fixture hold release failed", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("/__e2e/identity/state", func(w http.ResponseWriter, r *http.Request) {
			uid := strings.TrimSpace(r.URL.Query().Get("uid"))
			deleted, calls := 0, 0
			for _, candidate := range provider.DeletedUIDs() {
				if candidate == uid {
					deleted++
				}
			}
			for _, candidate := range provider.DeleteCalls() {
				if candidate == uid {
					calls++
				}
			}
			writeFixtureJSON(w, http.StatusOK, map[string]any{"deleted": deleted, "calls": calls})
		})
		mux.HandleFunc("/__e2e/user/state", func(w http.ResponseWriter, r *http.Request) {
			user, err := store.GetUser(r.Context(), domain.UserID(strings.TrimSpace(r.URL.Query().Get("user"))))
			if err != nil {
				http.Error(w, "user not found", http.StatusNotFound)
				return
			}
			writeFixtureJSON(w, http.StatusOK, map[string]any{
				"status":           string(user.Status),
				"email_tombstoned": user.Email == domain.DeletionTombstoneEmail(user.ID),
				"phone_present":    user.PhoneNumber != "", "phone_verified": user.PhoneVerified,
			})
		})
		mux.HandleFunc("/__e2e/credits/grant", func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			creditsCount, err := strconv.Atoi(strings.TrimSpace(q.Get("credits")))
			if err != nil || creditsCount <= 0 {
				http.Error(w, "credits must be a positive integer", http.StatusBadRequest)
				return
			}
			expiresIn := int64(3600)
			if raw := q.Get("expires_in_seconds"); raw != "" {
				parsed, err := strconv.ParseInt(raw, 10, 64)
				if err != nil || parsed <= 0 {
					http.Error(w, "expires_in_seconds must be a positive integer", http.StatusBadRequest)
					return
				}
				expiresIn = parsed
			}
			user, err := store.GetUserByEmail(r.Context(), strings.TrimSpace(q.Get("email")))
			if err != nil {
				http.Error(w, "user not found", http.StatusNotFound)
				return
			}
			if _, err := creditsService.GrantAdmin(r.Context(), corecredits.AdminGrantInput{
				UserID: user.ID, Credits: creditsCount, MarketID: "at-vienna", MarketTimezone: "Europe/Vienna",
				ExpiresAt: clockNow().Add(time.Duration(expiresIn) * time.Second),
				Actor:     "e2e-fixture", Reason: "synthetic pilot credits",
				IdempotencyKey: fmt.Sprintf("e2e-credit-%s-%d", user.ID, time.Now().UnixNano()),
			}); err != nil {
				http.Error(w, "fixture credit grant failed", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("/__e2e/calls/scheduler", func(w http.ResponseWriter, r *http.Request) {
			if err := callsService.RunOnce(r.Context()); err != nil {
				http.Error(w, "fixture scheduler failed", http.StatusInternalServerError)
				return
			}
			waitCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
			defer cancel()
			if err := callsService.Wait(waitCtx); err != nil {
				http.Error(w, "fixture scheduler wait failed", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("/__e2e/calls/seed-active", func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			user, err := store.GetUserByEmail(r.Context(), strings.TrimSpace(q.Get("email")))
			if err != nil {
				http.Error(w, "user not found", http.StatusNotFound)
				return
			}
			request, err := store.CallStore().GetCallRequest(r.Context(), user.ID, domain.CallRequestID(strings.TrimSpace(q.Get("request"))))
			if err != nil {
				http.Error(w, "call request not found", http.StatusNotFound)
				return
			}
			if len(request.Candidates) == 0 {
				http.Error(w, "call request has no candidate", http.StatusBadRequest)
				return
			}
			candidate := request.Candidates[0]
			now := clockNow()
			attempt, err := store.CallStore().CreateAttempt(r.Context(), domain.CallAttempt{
				ID: domain.NewCallID(), RequestID: request.ID, UserID: user.ID, CandidateID: candidate.ID,
				PracticeID: candidate.PracticeID, AttemptNumber: request.Attempts + 1,
				Status: domain.AttemptPreparing, DialPractice: candidate.PracticeSnapshot,
				MarketTimezone: "Europe/Vienna", LanguagePack: "de", STTLanguage: "de-AT",
				ScheduledFor: now,
			})
			if err != nil {
				http.Error(w, "fixture active attempt failed", http.StatusBadRequest)
				return
			}
			for _, status := range []domain.CallAttemptStatus{domain.AttemptScheduled, domain.AttemptDialing, domain.AttemptRinging, domain.AttemptInCall} {
				_, err = store.CallStore().UpdateAttempt(r.Context(), attempt.ID, func(a *domain.CallAttempt) error {
					a.Status = status
					if status == domain.AttemptInCall {
						a.ConnectedAt = &now
						a.StartedAt = &now
					}
					return nil
				})
				if err != nil {
					http.Error(w, "fixture active attempt update failed", http.StatusInternalServerError)
					return
				}
			}
			writeFixtureJSON(w, http.StatusOK, map[string]any{"attempt_id": attempt.ID})
		})
		mux.HandleFunc("/__e2e/calls/finish-active", func(w http.ResponseWriter, r *http.Request) {
			attemptID := domain.CallID(strings.TrimSpace(r.URL.Query().Get("attempt")))
			if attemptID == "" {
				http.Error(w, "attempt is required", http.StatusBadRequest)
				return
			}
			now := clockNow()
			outcome := domain.Outcome{
				Kind: domain.OutcomeAborted, AbortSource: domain.AbortConsumer,
				Detail: "synthetic active call ended by fixture",
			}
			if _, err := store.CallStore().UpdateAttempt(r.Context(), attemptID, func(a *domain.CallAttempt) error {
				a.Status = domain.AttemptFinished
				a.Outcome = &outcome
				a.FinishedAt = &now
				return nil
			}); err != nil {
				http.Error(w, "fixture active attempt finish failed", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
		mux.HandleFunc("/__e2e/calls/switch", func(w http.ResponseWriter, r *http.Request) {
			q := r.URL.Query()
			actor := strings.TrimSpace(q.Get("actor"))
			reason := strings.TrimSpace(q.Get("reason"))
			if actor == "" || reason == "" {
				http.Error(w, "actor and reason are required", http.StatusBadRequest)
				return
			}
			control := domain.CallControl{Actor: actor, Reason: reason, UpdatedAt: clockNow()}
			switch q.Get("mode") {
			case "enable":
				control.DialingEnabled = true
			case "disable":
				control.DialingEnabled = false
			case "cancel-active":
				control.DialingEnabled = false
				control.CancelActive = true
			default:
				http.Error(w, "mode must be enable, disable or cancel-active", http.StatusBadRequest)
				return
			}
			if err := store.CallStore().WriteCallControl(r.Context(), control); err != nil {
				http.Error(w, "fixture call switch failed", http.StatusInternalServerError)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		})
	}
	mux.HandleFunc("/__e2e/seed-session", func(w http.ResponseWriter, r *http.Request) {
		query := r.URL.Query()
		email := strings.TrimSpace(query.Get("email"))
		uid := strings.TrimSpace(query.Get("uid"))
		if email == "" || uid == "" {
			http.Error(w, "email and uid are required", http.StatusBadRequest)
			return
		}
		now := time.Now().UTC()
		claims := e2eClaims{
			UID:           uid,
			Email:         email,
			EmailVerified: query.Get("unverified") != "1",
			SignProvider:  "password",
			Nonce:         fmt.Sprintf("%d", time.Now().UnixNano()),
			AuthTime:      now.Unix(),
			IssuedAt:      now.Unix(),
			ExpiresAt:     now.Add(10 * time.Minute).Unix(),
		}
		if query.Get("phone") == "verified" {
			claims.Phone = e2ePhone
		}
		docs, err := legal.RequiredLegalDocuments(r.Context(), "en")
		if err != nil {
			http.Error(w, "legal fixture unavailable", http.StatusInternalServerError)
			return
		}
		accepted := make([]domain.LegalDocumentVersion, 0, len(docs))
		for _, doc := range docs {
			accepted = append(accepted, domain.LegalDocumentVersion{ID: doc.ID, Version: doc.Version})
		}
		seedUser, session, _, err := identity.Exchange(r.Context(), makeE2EToken(claims), accepted)
		if err != nil {
			http.Error(w, "seed exchange failed: "+err.Error(), http.StatusInternalServerError)
			return
		}
		// Test-only admin fixture: no production route grants the first admin.
		if query.Get("admin") == "1" {
			if _, err := store.SetUserRole(r.Context(), seedUser.ID, seedUser.ID, domain.UserRoleAdmin, "operator", now); err != nil {
				http.Error(w, "seed admin failed: "+err.Error(), http.StatusInternalServerError)
				return
			}
			seedUser.Role = domain.UserRoleAdmin
		}
		http.SetCookie(w, &http.Cookie{
			Name:     cfg.Auth.CookieName,
			Value:    session,
			Path:     "/",
			MaxAge:   int(cfg.Auth.SessionTTL.Seconds()),
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
		})
		http.Redirect(w, r, "/app/account", http.StatusFound)
	})
	mux.Handle("/", apiServer.Handler)

	listener, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			t.Errorf("fixture server: %v", err)
		}
	}()
	t.Logf("account fixture listening on http://127.0.0.1:%s", port)
	select {}
}
