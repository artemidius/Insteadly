package publicsite

import (
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	catalogueembedded "github.com/artemidius/insteadly/internal/adapters/catalogue/embedded"
	"github.com/artemidius/insteadly/internal/core/config"
)

// TestE2EGA4FixtureServer is a test-only HTTP fixture for the Playwright GA4 consent
// suite. It is skipped in normal test runs and never wired into the production binary.
// It uses the real site handler and real consent/analytics assets with a reviewed-legal
// content fixture so the runtime's production refusal (drafts) stays intact.
func TestE2EGA4FixtureServer(t *testing.T) {
	if os.Getenv("INSTEADLY_E2E_GA4_FIXTURE") != "1" {
		t.Skip("only started by the Playwright webServer fixture")
	}
	port := os.Getenv("INSTEADLY_E2E_GA4_PORT")
	if port == "" {
		port = "18081"
	}

	fsys := embeddedMap(t)
	identity := readMapJSON(t, fsys, "content/legal-identity.json")
	identity["entity_name"] = "Example Operator GmbH"
	identity["registered_address"] = "Example Street 1, 1010 Vienna"
	identity["contact_email"] = "contact@example.test"
	writeMapJSON(t, fsys, "content/legal-identity.json", identity)
	for _, id := range []string{"privacy", "cookies"} {
		name := "content/en/legal/" + id + ".json"
		page := readMapJSON(t, fsys, name)
		page["reviewed"] = true
		page["provisional"] = false
		page["version"] = "2026-12-18.e2e-fixture"
		page["effective_date"] = "2026-12-18"
		writeMapJSON(t, fsys, name, page)
	}

	source, err := catalogueembedded.New()
	if err != nil {
		t.Fatalf("embedded catalogue: %v", err)
	}
	cfg := config.PublicSite{
		Origin:            "http://127.0.0.1:" + port,
		AnalyticsProvider: "ga4",
		GA4MeasurementID:  "G-E2ETEST",
	}
	site, err := newSite(cfg, source, fsys, time.Now)
	if err != nil {
		t.Fatalf("newSite: %v", err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	server := &http.Server{Handler: site.Handler()}
	go func() {
		if err := server.Serve(listener); err != nil && err != http.ErrServerClosed {
			t.Errorf("fixture server: %v", err)
		}
	}()
	t.Logf("GA4 consent fixture listening on http://127.0.0.1:%s", port)
	select {}
}
