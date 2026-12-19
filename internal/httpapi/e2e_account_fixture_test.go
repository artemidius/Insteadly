package httpapi_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	directoryfixture "github.com/artemidius/insteadly/internal/adapters/directory/fixture"
	idfake "github.com/artemidius/insteadly/internal/adapters/identity/fake"
	intakefake "github.com/artemidius/insteadly/internal/adapters/intake/fake"
	legalfake "github.com/artemidius/insteadly/internal/adapters/legal/fake"
	paymentsstripe "github.com/artemidius/insteadly/internal/adapters/payments/stripe"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	translatorfake "github.com/artemidius/insteadly/internal/adapters/translator/fake"
	"github.com/artemidius/insteadly/internal/app"
	coreauth "github.com/artemidius/insteadly/internal/core/auth"
	"github.com/artemidius/insteadly/internal/core/callcard"
	"github.com/artemidius/insteadly/internal/core/calls"
	"github.com/artemidius/insteadly/internal/core/config"
	corecredits "github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/intake"
	"github.com/artemidius/insteadly/internal/core/notifications"
	"github.com/artemidius/insteadly/internal/core/ports"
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

type e2eCallsRunner struct {
	store      *local.Store
	now        time.Time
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
	start := r.now.Add(2 * time.Hour)
	outcome := domain.Outcome{Kind: domain.OutcomeBooked, Detail: "booked", BookedSlot: &domain.BookedSlot{
		DateTime: start, EndsAt: func() *time.Time { v := start.Add(30 * time.Minute); return &v }(), Doctor: "Synthetic Doctor One",
		Practice: attempt.DialPractice.Name, ConfirmationCode: "E2E-SYNTHETIC",
	}}
	if r.transcript != nil {
		// Deterministic fake-runner utterances for the browser transcript journey. The
		// test-only fixture never records audio and the real agent is not used here.
		r.transcript.EmitTranscript(ports.TranscriptUtterance{
			CallID: attemptID, Speaker: domain.SpeakerAssistant,
			Text: "Guten Tag, ich bin der KI-Assistent.", At: r.now,
		})
		r.transcript.EmitTranscript(ports.TranscriptUtterance{
			CallID: attemptID, Speaker: domain.SpeakerPractice,
			Text: "Ich hätte gern einen Termin.", At: r.now,
		})
		r.transcript.EmitTranscript(ports.TranscriptUtterance{
			CallID: attemptID, Speaker: domain.SpeakerAssistant,
			Text: "Einen Moment bitte.", At: r.now,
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
	site, err := publicsite.New(cfg.PublicSite, testCatalogue)
	if err != nil {
		t.Fatal(err)
	}
	legal := legalfake.New()
	provider := idfake.New()
	provider.SetTokenResolver(e2eVerifyToken)
	identity := coreauth.NewFirebaseService(store, store, provider, legal, cfg.Auth.SessionTTL)
	// Test-only 3A composition: synthetic directory fixture, enabled fixture market and
	// deterministic assistant. No environment switch can select any of these.
	syntheticDirectory, err := directoryfixture.New()
	if err != nil {
		t.Fatal(err)
	}
	directoryService := &directory.Service{Reader: syntheticDirectory, Catalogue: testCatalogue, AllowSynthetic: true}
	callCardService := &callcard.Service{
		Store:           store,
		Directory:       directoryService,
		Catalogue:       testCatalogue,
		Legal:           legal,
		MaxCreditSpend:  1,
		ReviewedLocales: []string{"en"},
	}
	assistantService := &intake.Service{
		Assistant:        intakefake.New(),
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
		Requests: store, TestMode: true,
	}
	// Test-only Stage 4A composition. The browser fixture shares one fixed clock with
	// the local call store, a loopback fake runner and the real scheduler/finalizer. No
	// real telephony, credits provider or LLM is contacted.
	callsNow := time.Date(2026, 12, 21, 9, 30, 0, 0, time.UTC)
	store.SetClock(func() time.Time { return callsNow })
	transcriptService := &transcript.Service{
		Store: store.TranscriptStore(), Consent: legal, Translator: translatorfake.New(),
		Events: transcript.NewHub(32), Clock: func() time.Time { return callsNow },
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		Config: transcript.Config{
			Enabled: true, Retention: 24 * time.Hour, QueueDepth: 32,
			PollInterval: 25 * time.Millisecond, TranslationBackoff: time.Second,
			MaxTranslationAttempts: 3,
		},
	}
	transcriptService.Start(context.Background())
	t.Cleanup(func() { _ = transcriptService.Close(context.Background()) })
	callsService := &calls.Service{
		Store: store.CallStore(), Credits: creditsService, Resolver: directoryService,
		Catalogue: testCatalogue, Consent: legal, Users: store, Cards: store,
		Runner: &e2eCallsRunner{store: store, now: callsNow, transcript: transcriptService},
		Events: calls.NewStatusHub(32), Registry: calls.NewActiveRegistry(),
		Clock: func() time.Time { return callsNow }, Profiles: calls.DefaultProfiles(),
	}
	// Test-only Stage 5A composition: synthetic policy defaults, no email sender (off), no
	// network. The browser test drives the idempotent sweep explicitly after a call.
	notificationService := &notifications.Service{
		Store: store, Source: store, Auth: store,
		Policy: notifications.Policy{Version: "synthetic-e2e-policy", Defaults: notifications.Defaults{
			CallOutcomesEmail: false, CallOutcomesInApp: true, CreditExpiryEmail: false, CreditExpiryInApp: true,
		}},
		ReviewedLocales: []string{"en"}, DefaultLocale: "en", Tick: time.Second,
		Now: func() time.Time { return callsNow }, WorkerID: "e2e-notify",
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	application := &app.App{
		Config:        cfg,
		Storage:       store,
		Identity:      identity,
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
		PackPayments:  packAdapter,
		Log:           slog.New(slog.NewTextHandler(io.Discard, nil)),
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
			ExpiresAt: callsNow.AddDate(0, 1, 0), Actor: "e2e", Reason: "synthetic fixture credits",
			IdempotencyKey: "e2e-calls-" + string(user.ID),
		}); err != nil {
			http.Error(w, "fixture credits failed", http.StatusInternalServerError)
			return
		}
		if err := store.CallStore().WriteCallControl(r.Context(), domain.CallControl{
			DialingEnabled: true, Actor: "e2e", Reason: "synthetic fixture", UpdatedAt: callsNow,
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
			payload := fmt.Sprintf(`{
				"id": "evt_e2e_paid_%s", "object": "event", "type": "checkout.session.completed",
				"created": %d,
				"data": {"object": {
					"id": %q, "object": "checkout.session", "payment_status": "paid",
					"amount_subtotal": %d, "amount_total": %d, "total_details": {"amount_tax": 0},
					"currency": "eur", "metadata": {"purchase_id": %q},
					"payment_intent": {"id": %q, "latest_charge": {"receipt_url": "https://receipt.e2e.test/%s"}},
					"invoice": {"id": "in_e2e_%s"}
				}}
			}`, purchase.ID, time.Now().Unix(), sessionID, purchase.PriceMinor, purchase.PriceMinor,
				purchase.ID, "pi_e2e_"+string(purchase.ID), purchase.ID, purchase.ID)
			if err := signAndPostPackEvent(payload); err != nil {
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
			creditsService.TestMode = r.URL.Query().Get("mode") != "disabled"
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
			EmailVerified: true,
			SignProvider:  "password",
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
		_, session, _, err := identity.Exchange(r.Context(), makeE2EToken(claims), accepted)
		if err != nil {
			http.Error(w, "seed exchange failed: "+err.Error(), http.StatusInternalServerError)
			return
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
