package publicsite

import (
	"context"
	"net/http"
	"strings"
	"testing"

	cataloguelive "github.com/artemidius/insteadly/internal/adapters/catalogue/live"
	"github.com/artemidius/insteadly/internal/core/domain"
)

func TestTemporaryCheckoutRendersScopedBuyAndKeepsMarketCallUnavailable(t *testing.T) {
	source, err := cataloguelive.New(cataloguelive.Config{
		Prices: map[string]string{
			"calls-5": "price_live_5_synthetic", "calls-10": "price_live_10_synthetic",
			"calls-20": "price_live_20_synthetic",
		},
		TaxTreatment: domain.TaxTreatmentExclusive,
	})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := source.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	site := siteForOptions(t, embeddedFS, defaultCfg(), &snapshot, Options{
		CheckoutEnabled: true, TemporaryCheckout: true,
		PreCallNotice: "Synthetic owner-approved pre-call notice",
	})
	body := bodyOf(request(t, site, http.MethodGet, "/en/pricing", "example.test"))
	for _, offer := range []string{"calls-5", "calls-10", "calls-20"} {
		if !strings.Contains(body, `href="/app/credits?market=at-vienna&amp;pack=`+offer+`"`) &&
			!strings.Contains(body, `href="/app/credits?pack=`+offer+`&amp;market=at-vienna"`) {
			t.Errorf("temporary pricing missing scoped Buy entry for %s", offer)
		}
	}
	if !strings.Contains(body, "Synthetic owner-approved pre-call notice") {
		t.Error("temporary pricing missing the owner-approved pre-call notice")
	}
	if strings.Contains(body, "Test mode") || strings.Contains(body, "Test market") {
		t.Error("temporary pricing still renders a test-mode label")
	}
	markets := bodyOf(request(t, site, http.MethodGet, "/en/markets", "example.test"))
	if !strings.Contains(markets, "Not open for requests") && !strings.Contains(markets, "not open") {
		// The market table must not claim at-vienna is call-available.
		t.Error("temporary markets page no longer reports the market call-unavailable")
	}
	if strings.Contains(markets, "Open for requests") {
		t.Error("temporary markets page claims at-vienna is call-available")
	}
	if !strings.Contains(markets, "Synthetic owner-approved pre-call notice") {
		t.Error("temporary markets page missing the owner-approved pre-call notice")
	}
}

func TestTemporaryCheckoutWithoutNoticeDoesNotRenderBuy(t *testing.T) {
	source, err := cataloguelive.New(cataloguelive.Config{
		Prices: map[string]string{
			"calls-5": "price_live_5_synthetic", "calls-10": "price_live_10_synthetic",
			"calls-20": "price_live_20_synthetic",
		},
		TaxTreatment: domain.TaxTreatmentExclusive,
	})
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := source.Snapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	site := siteForOptions(t, embeddedFS, defaultCfg(), &snapshot, Options{
		CheckoutEnabled: true, TemporaryCheckout: true,
	})
	body := bodyOf(request(t, site, http.MethodGet, "/en/pricing", "example.test"))
	if strings.Contains(body, "?pack=") {
		t.Error("temporary pricing rendered Buy without an owner-approved notice")
	}
}
