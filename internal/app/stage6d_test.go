package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func paymentTestConfig(t *testing.T) config.Config {
	t.Helper()
	cfg := testConfig(t)
	cfg.Environment = "development"
	cfg.HTTP.PublicURL = "https://example.test"
	cfg.Payments.Stripe.SecretKey = "sk_test_payment_test"
	cfg.CallPacks = config.CallPacks{Mode: "test", StripeCreditsWebhookSecret: "whsec_payment_test"}
	cfg.Catalogue = config.Catalogue{Mode: "payment_test"}
	return cfg
}

func newTestApp(t *testing.T, cfg config.Config) *App {
	t.Helper()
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
	return a
}

func TestStage6DDefaultShippingCompositionStaysFailClosed(t *testing.T) {
	a := newTestApp(t, testConfig(t))
	snapshot, err := a.Catalogue.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, pack := range snapshot.Packs {
		if pack.TaxTreatment != domain.TaxTreatmentPending {
			t.Errorf("shipping offer %s tax_treatment = %q", pack.OfferID, pack.TaxTreatment)
		}
	}
	for _, market := range snapshot.Markets {
		if market.ID == "at-vienna" && (market.Enabled || market.Gates.All()) {
			t.Errorf("shipping at-vienna must stay disabled: %+v", market)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/en/pricing", nil)
	req.Host = "example.test"
	rec := httptest.NewRecorder()
	a.PublicSite.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("pricing status = %d", rec.Code)
	}
	body := rec.Body.String()
	if strings.Contains(body, `data-cta-id="pricing-pack-cta"`) || strings.Contains(body, "?pack=") {
		t.Error("shipping composition rendered a Buy action")
	}
	if strings.Contains(body, "pricing_test_mode_notice") || strings.Contains(body, "Test mode: pricing") {
		t.Error("shipping composition rendered a payment-test notice")
	}
}

func TestStage6DPaymentTestWiresTestCatalogueAndBuyEntries(t *testing.T) {
	a := newTestApp(t, paymentTestConfig(t))
	if a.Credits.Mode != domain.PaymentModeTest || a.Credits.Payments == nil || a.PackPayments == nil {
		t.Fatal("payment-test pack payments are not wired")
	}
	snapshot, err := a.Catalogue.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(snapshot.Version, "-payment-test") {
		t.Errorf("catalogue version = %q", snapshot.Version)
	}
	if len(snapshot.Markets) != 1 || !snapshot.Markets[0].Enabled || !snapshot.Markets[0].Gates.All() {
		t.Errorf("test market = %+v", snapshot.Markets)
	}
	if snapshot.Markets[0].CallLanguages == nil || len(snapshot.Markets[0].CallLanguages) != 1 || snapshot.Markets[0].CallLanguages[0] != "de" {
		t.Errorf("call languages = %v", snapshot.Markets[0].CallLanguages)
	}
	for _, pack := range snapshot.Packs {
		if pack.TaxTreatment != domain.TaxTreatmentInclusive {
			t.Errorf("offer %s tax_treatment = %q", pack.OfferID, pack.TaxTreatment)
		}
	}

	req := httptest.NewRequest(http.MethodGet, "/en/pricing", nil)
	req.Host = "example.test"
	rec := httptest.NewRecorder()
	a.PublicSite.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("pricing status = %d", rec.Code)
	}
	body := rec.Body.String()
	for _, offer := range []string{"calls-5", "calls-10", "calls-20"} {
		if !strings.Contains(body, `href="/app/credits?pack=`+offer+`"`) {
			t.Errorf("pricing missing Buy entry for %s", offer)
		}
	}
	if strings.Contains(body, "Test mode") || strings.Contains(body, "Test market") {
		t.Error("payment-test pricing still renders a test-mode label")
	}
	if strings.Contains(body, `"@type":"Product"`) || strings.Contains(body, `"@type":"Offer"`) {
		t.Error("payment-test pricing emits Product/Offer JSON-LD")
	}
}

func TestStage6DCompositionRefusesPaymentTestGuards(t *testing.T) {
	cases := map[string]func(*config.Config){
		"production": func(cfg *config.Config) { cfg.Environment = "production" },
		"call packs disabled": func(cfg *config.Config) {
			cfg.CallPacks = config.CallPacks{Mode: "disabled"}
		},
		"live key": func(cfg *config.Config) { cfg.Payments.Stripe.SecretKey = "sk_live_123" },
		"missing webhook": func(cfg *config.Config) {
			cfg.CallPacks.StripeCreditsWebhookSecret = ""
		},
		"missing public URL": func(cfg *config.Config) { cfg.HTTP.PublicURL = "" },
		"calls enabled":      func(cfg *config.Config) { cfg.Calls.Enabled = true },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			cfg := paymentTestConfig(t)
			mutate(&cfg)
			if _, err := New(cfg); err == nil {
				t.Fatal("invalid payment-test composition accepted")
			}
		})
	}
	liveCallPacks := paymentTestConfig(t)
	liveCallPacks.Environment = "production"
	liveCallPacks.Catalogue = config.Catalogue{Mode: "shipping"}
	if _, err := New(liveCallPacks); err == nil {
		t.Fatal("production accepted call_packs.mode=test")
	}
}

type staticCatalogueSource struct {
	snapshot domain.CatalogueSnapshot
}

var _ ports.CatalogueSource = staticCatalogueSource{}

func (s staticCatalogueSource) Snapshot(context.Context) (domain.CatalogueSnapshot, error) {
	return s.snapshot, nil
}

func TestStage6DPackPriceBindingStillRequiresTestPriceIDs(t *testing.T) {
	source, err := buildCatalogue("payment_test", config.Config{})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := source.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if err := validatePackPriceBindings(staticCatalogueSource{snapshot: snapshot}, domain.PaymentModeTest); err != nil {
		t.Fatalf("valid payment-test bindings rejected: %v", err)
	}
	missing := snapshot
	missing.Packs = append([]domain.PackOffer(nil), snapshot.Packs...)
	missing.Packs[0].StripePriceID = nil
	err = validatePackPriceBindings(staticCatalogueSource{snapshot: missing}, domain.PaymentModeTest)
	if err == nil || !strings.Contains(err.Error(), "has no test-mode Stripe Price ID") {
		t.Fatalf("missing Price ID err = %v", err)
	}
}
