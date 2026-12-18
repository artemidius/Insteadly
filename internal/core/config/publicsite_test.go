package config

import (
	"strings"
	"testing"
)

func TestPublicSiteDefaults(t *testing.T) {
	cfg, err := load("", nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.PublicSite.Origin != "" {
		t.Errorf("origin default = %q, want empty (fail-closed)", cfg.PublicSite.Origin)
	}
	if cfg.PublicSite.AnalyticsProvider != "off" {
		t.Errorf("analytics provider default = %q, want off", cfg.PublicSite.AnalyticsProvider)
	}
	if cfg.PublicSite.GA4MeasurementID != "" {
		t.Errorf("ga4 id default = %q", cfg.PublicSite.GA4MeasurementID)
	}
}

func TestPublicSiteEnvApplied(t *testing.T) {
	cfg, err := load("", []string{
		"INSTEADLY_PUBLIC_SITE_ORIGIN=https://example.test/",
		"INSTEADLY_GOOGLE_SITE_VERIFICATION=google-token",
		"INSTEADLY_BING_SITE_VERIFICATION=bing-token",
		"INSTEADLY_PUBLIC_ANALYTICS_PROVIDER=ga4",
		"INSTEADLY_PUBLIC_GA4_MEASUREMENT_ID=G-TEST1234",
	})
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.PublicSite.Origin != "https://example.test" {
		t.Errorf("origin = %q", cfg.PublicSite.Origin)
	}
	if cfg.PublicSite.GoogleSiteVerification != "google-token" ||
		cfg.PublicSite.BingSiteVerification != "bing-token" {
		t.Errorf("verification tokens = %+v", cfg.PublicSite)
	}
	if cfg.PublicSite.AnalyticsProvider != "ga4" || cfg.PublicSite.GA4MeasurementID != "G-TEST1234" {
		t.Errorf("analytics = %+v", cfg.PublicSite)
	}
}

func TestPublicSiteOriginValidation(t *testing.T) {
	valid := []string{
		"",
		"https://example.org",
		"https://preview.example.org",
		"http://localhost:8080",
		"http://127.0.0.1:8080",
		"http://[::1]:8080",
	}
	for _, origin := range valid {
		t.Run("valid/"+origin, func(t *testing.T) {
			cfg, err := load("", []string{"INSTEADLY_PUBLIC_SITE_ORIGIN=" + origin})
			if err != nil {
				t.Fatalf("load(%q): %v", origin, err)
			}
			_ = cfg
		})
	}
	invalid := []string{
		"http://example.org",
		"https://example.org/path",
		"https://example.org?x=1",
		"https://example.org#frag",
		"https://user:pass@example.org",
		"ftp://example.org",
		"example.org",
		"https://",
	}
	for _, origin := range invalid {
		t.Run("invalid/"+origin, func(t *testing.T) {
			if _, err := load("", []string{"INSTEADLY_PUBLIC_SITE_ORIGIN=" + origin}); err == nil {
				t.Fatalf("load(%q) accepted invalid origin", origin)
			}
		})
	}
}

func TestPublicSiteAnalyticsValidation(t *testing.T) {
	if _, err := load("", []string{"INSTEADLY_PUBLIC_ANALYTICS_PROVIDER=other"}); err == nil {
		t.Fatal("unknown analytics provider accepted")
	}
	if _, err := load("", []string{"INSTEADLY_PUBLIC_ANALYTICS_PROVIDER=ga4"}); err == nil ||
		!strings.Contains(err.Error(), "ga4_measurement_id") {
		t.Fatalf("ga4 without id err = %v", err)
	}
	if _, err := load("", []string{
		"INSTEADLY_PUBLIC_ANALYTICS_PROVIDER=ga4",
		"INSTEADLY_PUBLIC_GA4_MEASUREMENT_ID=bad id",
	}); err == nil {
		t.Fatal("invalid measurement id accepted")
	}
}

func TestPublicSiteUnknownEnvStillFails(t *testing.T) {
	if _, err := load("", []string{"INSTEADLY_PUBLIC_SITE_ORIGIN_TYPO=https://example.org"}); err == nil {
		t.Fatal("unknown public-site env accepted")
	}
}

func TestPublicSiteSummaryIsNonSecret(t *testing.T) {
	cfg, err := load("", []string{
		"INSTEADLY_PUBLIC_SITE_ORIGIN=https://example.test",
		"INSTEADLY_PUBLIC_ANALYTICS_PROVIDER=ga4",
		"INSTEADLY_PUBLIC_GA4_MEASUREMENT_ID=G-TEST1234",
	})
	if err != nil {
		t.Fatal(err)
	}
	summary := cfg.Summary()
	if summary["public_site.origin"] != "https://example.test" {
		t.Errorf("origin summary = %v", summary["public_site.origin"])
	}
	if summary["public_site.analytics_provider"] != "ga4" {
		t.Errorf("provider summary = %v", summary["public_site.analytics_provider"])
	}
}
