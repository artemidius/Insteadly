package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	cataloguefixture "github.com/artemidius/insteadly/internal/adapters/catalogue/fixture"
	paymentsstripe "github.com/artemidius/insteadly/internal/adapters/payments/stripe"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/credits"
	"github.com/artemidius/insteadly/internal/core/domain"
)

func cliEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("INSTEADLY_STORAGE_PROVIDER", "local")
	t.Setenv("INSTEADLY_STORAGE_LOCAL_DIR", dir)
	t.Setenv("INSTEADLY_AUTH_MODE", "off")
	t.Setenv("INSTEADLY_ENVIRONMENT", "development")
	t.Setenv("INSTEADLY_CALL_PACKS_MODE", "disabled")
	return dir
}

func runCLI(t *testing.T, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if err := run(args, &stdout, &stderr); err != nil {
		t.Fatalf("run %v: %v (stderr: %s)", args, err, stderr.String())
	}
	return stdout.String()
}

func TestCLIGrantInspectAdjustExpire(t *testing.T) {
	dir := cliEnv(t)
	user := "11111111111111111111111111111111"
	expiry := time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339)
	out := runCLI(t, "grant",
		"-user", user, "-credits", "3", "-market", "at-vienna", "-timezone", "Europe/Vienna",
		"-expires-at", expiry, "-actor", "op", "-reason", "pilot", "-idempotency-key", "cli-grant-1")
	if !strings.Contains(out, "granted lot") {
		t.Fatalf("grant output = %q", out)
	}
	store, err := local.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	svc := &credits.Service{Store: store, Catalogue: cat}
	balance, err := svc.Balance(context.Background(), domain.UserID(user))
	if err != nil || len(balance.Lots) != 1 || balance.Available != 3 {
		t.Fatalf("balance = %+v, err=%v", balance, err)
	}
	lotID := string(balance.Lots[0].Lot.ID)
	out = runCLI(t, "adjust", "-user", user, "-lot", lotID, "-credits", "2",
		"-actor", "op", "-reason", "support", "-idempotency-key", "cli-adjust-1")
	if !strings.Contains(out, "credits=2") {
		t.Fatalf("adjust output = %q", out)
	}
	out = runCLI(t, "inspect", "-user", user)
	if !strings.Contains(out, user) || !strings.Contains(out, lotID) {
		t.Fatalf("inspect output missing user/lot: %s", out)
	}
	out = runCLI(t, "expire", "-user", user, "-actor", "op", "-reason", "sweep")
	if !strings.Contains(out, "expired due lots") {
		t.Fatalf("expire output = %q", out)
	}
	// Idempotent repeated grant returns the same lot and does not add credits.
	out = runCLI(t, "grant",
		"-user", user, "-credits", "3", "-market", "at-vienna", "-timezone", "Europe/Vienna",
		"-expires-at", expiry, "-actor", "op", "-reason", "pilot", "-idempotency-key", "cli-grant-1")
	if !strings.Contains(out, "granted lot") {
		t.Fatalf("idempotent grant output = %q", out)
	}
	balance, _ = svc.Balance(context.Background(), domain.UserID(user))
	if balance.Available != 5 {
		t.Fatalf("idempotent grant balance = %+v", balance)
	}
}

func TestCLIRequiresAuditFlags(t *testing.T) {
	cliEnv(t)
	var stdout, stderr bytes.Buffer
	if err := run([]string{"grant", "-user", "u", "-credits", "1", "-market", "m", "-expires-at", time.Now().Add(time.Hour).Format(time.RFC3339)}, &stdout, &stderr); err == nil {
		t.Fatal("grant without actor/reason/idempotency succeeded")
	}
	stdout.Reset()
	if err := run([]string{"inspect"}, &stdout, &stderr); err == nil {
		t.Fatal("inspect without user succeeded")
	}
	if err := run([]string{"reconcile"}, &stdout, &stderr); err == nil {
		t.Fatal("reconcile without test mode succeeded")
	}
	// No HTTP admin surface is exposed by the CLI: unknown subcommands fail.
	if err := run([]string{"admin-grant"}, &stdout, &stderr); err == nil {
		t.Fatal("unknown subcommand succeeded")
	}
	_ = filepath.Join
}

func TestCLIReportIsReadOnlyAndPIIFree(t *testing.T) {
	cliEnv(t)
	user := "22222222222222222222222222222222"
	expiry := time.Now().UTC().Add(2 * time.Hour).Format(time.RFC3339)
	runCLI(t, "grant",
		"-user", user, "-credits", "4", "-market", "at-vienna", "-timezone", "Europe/Vienna",
		"-expires-at", expiry, "-actor", "synthetic-operator", "-reason", "synthetic reason",
		"-idempotency-key", "report-grant-1")
	out := runCLI(t, "report", "-horizon", "24h")
	for _, want := range []string{"lots_total=1", "lots_approaching_expiry=1", "ledger_grant_count=1 credits=4", "reconciliation_mismatches=0"} {
		if !strings.Contains(out, want) {
			t.Errorf("report missing %q: %s", want, out)
		}
	}
	for _, secret := range []string{user, "synthetic-operator", "synthetic reason"} {
		if strings.Contains(out, secret) {
			t.Errorf("report leaked %q: %s", secret, out)
		}
	}
}

func TestCLIOpenCatalogueUsesSelectedMode(t *testing.T) {
	shipping, err := openCatalogue("", config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	shippingSnapshot, err := shipping.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, market := range shippingSnapshot.Markets {
		if market.ID == "at-vienna" && market.Enabled {
			t.Fatal("default CLI catalogue must remain shipping/fail-closed")
		}
	}
	paymentTest, err := openCatalogue("payment_test", config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := paymentTest.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(snapshot.Version, "-payment-test") {
		t.Errorf("CLI payment-test version = %q", snapshot.Version)
	}
	if len(snapshot.Markets) != 1 || !snapshot.Markets[0].Enabled || len(snapshot.Markets[0].CallLanguages) != 1 || snapshot.Markets[0].CallLanguages[0] != "de" {
		t.Errorf("CLI payment-test market = %+v", snapshot.Markets)
	}
	if _, err := openCatalogue("bogus", config.Config{}); err == nil {
		t.Fatal("unknown CLI catalogue mode accepted")
	}
}

type cliFakePackPayments struct{}

func (cliFakePackPayments) CreatePackCheckout(_ context.Context, in domain.PackCheckoutInput) (domain.PackCheckoutSession, error) {
	return domain.PackCheckoutSession{
		URL: "https://checkout.stripe.test/" + string(in.Purchase.ID), SessionID: "cs_cli_" + string(in.Purchase.ID),
	}, nil
}

func (cliFakePackPayments) RetrievePackCheckout(_ context.Context, p domain.Purchase) (domain.PackCheckoutSession, error) {
	return domain.PackCheckoutSession{URL: "https://checkout.stripe.test/" + string(p.ID), SessionID: p.StripeCheckoutSessionID}, nil
}

func (cliFakePackPayments) HandleWebhook(context.Context, []byte, string) (domain.PackPaymentEvent, bool, error) {
	return domain.PackPaymentEvent{}, false, nil
}

func seedCLIReconcilePurchase(t *testing.T, dir string, mode domain.PaymentMode, key string) domain.Purchase {
	t.Helper()
	store, err := local.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := cataloguefixture.New()
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	svc := &credits.Service{
		Store: store, Catalogue: cat, Payments: cliFakePackPayments{}, Requests: store,
		Mode: mode, Now: func() time.Time { return now },
	}
	user := domain.UserID("33333333333333333333333333333333")
	checkout, err := svc.Checkout(context.Background(), credits.CheckoutInput{
		UserID: user, OfferID: "calls-5", MarketID: "at-vienna", IdempotencyKey: key,
	})
	if err != nil {
		t.Fatalf("Checkout: %v", err)
	}
	purchase, err := svc.Purchase(context.Background(), user, checkout.PurchaseID)
	if err != nil {
		t.Fatal(err)
	}
	subtotal, total := purchase.PriceMinor, purchase.PriceMinor
	tax := int64(0)
	ev := domain.PackPaymentEvent{
		EventID: "evt_" + key, Type: "checkout.session.completed", PurchaseID: &purchase.ID,
		SessionID: purchase.StripeCheckoutSessionID, PaymentIntentID: "pi_" + key, Paid: true,
		PaymentStatus: "paid", AmountSubtotalMinor: &subtotal, AmountTaxMinor: &tax,
		AmountTotalMinor: &total, Currency: "EUR", OccurredAt: now,
	}
	if err := svc.ApplyPaymentEvent(context.Background(), ev); err != nil {
		t.Fatalf("ApplyPaymentEvent: %v", err)
	}
	paid, err := svc.Purchase(context.Background(), user, purchase.ID)
	if err != nil {
		t.Fatal(err)
	}
	if paid.Status != domain.PurchasePaid || paid.StripePaymentIntentID == "" {
		t.Fatalf("seeded purchase not paid: %+v", paid)
	}
	return paid
}

func newCLIReconcileStripe(t *testing.T, live bool, purchase domain.Purchase) *httptest.Server {
	t.Helper()
	chargeID := "ch_" + string(purchase.ID)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/checkout/sessions/" + purchase.StripeCheckoutSessionID:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": purchase.StripeCheckoutSessionID, "object": "checkout.session", "livemode": live,
				"payment_status": "paid", "amount_total": purchase.PriceMinor, "currency": "eur",
				"payment_intent": purchase.StripePaymentIntentID,
			})
		case "/v1/payment_intents/" + purchase.StripePaymentIntentID:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": purchase.StripePaymentIntentID, "object": "payment_intent", "livemode": live,
				"latest_charge": chargeID,
			})
		case "/v1/charges/" + chargeID:
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": chargeID, "object": "charge", "livemode": live,
				"amount": purchase.PriceMinor, "amount_refunded": 0, "currency": "eur",
			})
		case "/v1/refunds":
			_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "has_more": false, "data": []any{}})
		default:
			http.Error(w, `{"error":{"message":"unexpected path"}}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func reconcileCLIForMode(t *testing.T, dir string, mode domain.PaymentMode, serverURL string) (string, error) {
	t.Helper()
	cfg := config.Config{
		Environment: "development",
		HTTP:        config.HTTP{PublicURL: "https://example.test"},
		Storage:     config.Storage{Provider: "local", Local: config.Local{Dir: dir}},
		Catalogue:   config.Catalogue{Mode: "shipping"},
		Payments:    config.Payments{Stripe: config.Stripe{SecretKey: "sk_test_cli"}},
		CallPacks: config.CallPacks{
			Mode:                       string(mode),
			StripeCreditsWebhookSecret: "whsec_cli_test",
		},
	}
	if mode == domain.PaymentModeLive {
		cfg.Environment = "production"
		cfg.Payments.Stripe.SecretKey = "sk_live_cli"
		cfg.CallPacks.StripeCreditsLiveWebhookSecret = "whsec_cli_live"
		cfg.CallPacks.TaxTreatment = "inclusive"
		cfg.CallPacks.StripeTax = "disabled"
		cfg.CallPacks.InvoiceCreation = "disabled"
		cfg.CallPacks.TaxDisplay = "Approved synthetic tax display"
	}
	deps := reconcileDependencies{
		loadConfig:  func() (config.Config, error) { return cfg, nil },
		openService: openService,
		buildAdapter: func(cfg config.Config) (*paymentsstripe.PackAdapter, error) {
			webhookSecret := cfg.CallPacks.StripeCreditsWebhookSecret
			if mode == domain.PaymentModeLive {
				webhookSecret = cfg.CallPacks.StripeCreditsLiveWebhookSecret
			}
			return paymentsstripe.NewPackAdapter(paymentsstripe.PackConfig{
				Mode: mode, SecretKey: cfg.Payments.Stripe.SecretKey, WebhookSecret: webhookSecret,
				PublicURL: cfg.HTTP.PublicURL, BaseURL: serverURL,
				TaxTreatment: domain.TaxTreatment(cfg.CallPacks.TaxTreatment),
			})
		},
	}
	var stdout, stderr bytes.Buffer
	err := runReconcileWithDependencies(nil, &stdout, &stderr, deps)
	return stdout.String(), err
}

func TestCLIReconcileTestAndLiveAgainstFakeStripe(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode domain.PaymentMode
	}{
		{name: "test", mode: domain.PaymentModeTest},
		{name: "live", mode: domain.PaymentModeLive},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			purchase := seedCLIReconcilePurchase(t, dir, tc.mode, "reconcile-"+tc.name)
			server := newCLIReconcileStripe(t, tc.mode == domain.PaymentModeLive, purchase)
			stateBefore, readErr := os.ReadFile(filepath.Join(dir, "credits", "state.json"))
			if readErr != nil {
				t.Fatal(readErr)
			}
			out, err := reconcileCLIForMode(t, dir, tc.mode, server.URL)
			if err != nil {
				t.Fatalf("reconcile: %v", err)
			}
			if !strings.Contains(out, "reconciled 1 purchases") || !strings.Contains(out, string(purchase.ID)) {
				t.Fatalf("reconcile output = %q", out)
			}
			if strings.Contains(out, "mismatches= ") {
				t.Fatalf("unexpected mismatches: %q", out)
			}
			stateAfter, readErr := os.ReadFile(filepath.Join(dir, "credits", "state.json"))
			if readErr != nil {
				t.Fatal(readErr)
			}
			if !bytes.Equal(stateBefore, stateAfter) {
				t.Error("reconcile mutated the local store")
			}
		})
	}
}

func TestCLIReconcileTestModeScopesReadsAndLiveModeGuardsTestStore(t *testing.T) {
	dir := t.TempDir()
	testPurchase := seedCLIReconcilePurchase(t, dir, domain.PaymentModeTest, "scope-test")
	_ = seedCLIReconcilePurchase(t, dir, domain.PaymentModeLive, "scope-live")
	server := newCLIReconcileStripe(t, false, testPurchase)
	out, err := reconcileCLIForMode(t, dir, domain.PaymentModeTest, server.URL)
	if err != nil {
		t.Fatalf("test reconcile: %v", err)
	}
	if !strings.Contains(out, "reconciled 1 purchases") {
		t.Fatalf("test reconcile did not scope to test purchases: %q", out)
	}
	if _, err := reconcileCLIForMode(t, dir, domain.PaymentModeLive, server.URL); err == nil || !strings.Contains(err.Error(), "test-mode purchase") {
		t.Fatalf("live reconcile over a test store err = %v", err)
	}
}

func TestCLIWithdrawalCommandsStayClosedWithoutTheLegalGate(t *testing.T) {
	cliEnv(t)
	var stdout, stderr bytes.Buffer
	err := run([]string{"withdrawal-inspect", "-user", "11111111111111111111111111111111"}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "withdrawals are not approved") {
		t.Fatalf("withdrawal-inspect err = %v", err)
	}
	err = run([]string{"withdrawal-approve", "-user", "11111111111111111111111111111111",
		"-request", "missing", "-actor", "op", "-reason", "test", "-idempotency-key", "k"}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "withdrawals are not approved") {
		t.Fatalf("withdrawal-approve err = %v", err)
	}
}

func TestCLIWithdrawalGateRefusesProvisionalEmbeddedPolicy(t *testing.T) {
	dir := cliEnv(t)
	approval := filepath.Join(dir, "withdrawal-approval.json")
	if err := os.WriteFile(approval, []byte(`{"policy_version":"phase7-provisional-1","terms_version":"phase7-provisional-1","calculation_version":"pro-rata-floor-v1","withdrawal_window_days":14,"approved_by":"synthetic","approved_at":"2026-12-20T10:00:00Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("INSTEADLY_WITHDRAWALS_ENABLED", "true")
	t.Setenv("INSTEADLY_WITHDRAWALS_APPROVAL_FILE", approval)
	var stdout, stderr bytes.Buffer
	err := run([]string{"withdrawal-inspect", "-user", "11111111111111111111111111111111"}, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "not final") {
		t.Fatalf("withdrawal-inspect err = %v", err)
	}
}
