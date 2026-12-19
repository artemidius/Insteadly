package httpapi

import (
	"net/http"
	"testing"

	"github.com/artemidius/insteadly/internal/core/config"
)

// TestDemoSeedRouteOnlyExistsInDemoMode proves the route is not registered in the
// shipping configuration and stays behind the account/phone middleware in demo mode.
func TestDemoSeedRouteOnlyExistsInDemoMode(t *testing.T) {
	ts, _ := newTestServerWithApp(t, nil)
	off := doJSON(t, ts, http.MethodPost, "/api/v1/demo/seed", "", nil)
	if off.StatusCode != http.StatusNotFound {
		t.Fatalf("shipping demo seed status = %d, want 404", off.StatusCode)
	}

	demo, _ := newTestServerWithApp(t, func(cfg *config.Config) {
		cfg.Environment = "development"
		cfg.HTTP.PublicURL = "https://example.test"
		cfg.Payments.Stripe.SecretKey = "sk_test_payment_test"
		cfg.CallPacks = config.CallPacks{Mode: "test", StripeCreditsWebhookSecret: "whsec_payment_test"}
		cfg.Catalogue = config.Catalogue{Mode: "payment_test"}
		cfg.Demo = config.Demo{Mode: "mock"}
	})
	on := doJSON(t, demo, http.MethodPost, "/api/v1/demo/seed", "", nil)
	if on.StatusCode != http.StatusNotImplemented {
		t.Fatalf("demo seed without auth status = %d, want 501 from the account middleware", on.StatusCode)
	}
}
