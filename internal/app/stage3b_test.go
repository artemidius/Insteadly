package app

import (
	"context"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/domain"
)

func TestStage3BCreditsWiredDisabledByDefault(t *testing.T) {
	a, err := New(testConfig(t))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = a.Close(ctx)
		_ = a.CloseStorage()
	})
	if a.Credits == nil || a.Credits.Store == nil || a.Credits.Catalogue == nil || a.Credits.Requests == nil {
		t.Fatal("credits service is not wired")
	}
	if a.Credits.Mode != domain.PaymentModeDisabled || a.Credits.Payments != nil || a.PackPayments != nil {
		t.Error("pack payments must be disabled by default")
	}
}

func TestStage3BTestModeRequiresGatesAndPriceBindings(t *testing.T) {
	base := func() config.Config {
		cfg := testConfig(t)
		cfg.Environment = "development"
		cfg.HTTP.PublicURL = "https://example.test"
		cfg.Payments.Stripe.SecretKey = "sk_test_123"
		cfg.CallPacks = config.CallPacks{Mode: "test", StripeCreditsWebhookSecret: "whsec_test"}
		return cfg
	}
	a, err := New(base())
	if err != nil {
		t.Fatalf("test-mode New: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = a.Close(ctx)
		_ = a.CloseStorage()
	})
	if a.Credits.Mode != domain.PaymentModeTest || a.Credits.Payments == nil || a.PackPayments == nil || a.Credits.Reconciler == nil {
		t.Error("test-mode pack payments are not wired")
	}
	live := base()
	live.Payments.Stripe.SecretKey = "sk_live_123"
	if _, err := New(live); err == nil {
		t.Error("live key accepted in test pack mode")
	}
	production := base()
	production.Environment = "production"
	if _, err := New(production); err == nil {
		t.Error("production accepted test pack mode")
	}
}
