package app

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	directorydemo "github.com/artemidius/insteadly/internal/adapters/directory/demo"
	"github.com/artemidius/insteadly/internal/core/config"
	"github.com/artemidius/insteadly/internal/core/directory"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// demoModeMock is the single dev-only mock customer-flow selector.
const demoModeMock = "mock"

func demoModeEnabled(cfg config.Config) bool {
	return strings.TrimSpace(cfg.Demo.Mode) == demoModeMock
}

// validateDemoComposition independently refuses an unsafe demo composition. It is
// defence in depth for hand-built configs: config.Validate applies the same rules. The
// mode requires 6D's payment_test catalogue and refuses production and every real
// provider, so a misplaced credential cannot produce real egress. Calls are forced onto
// the mock runner by the composition rather than refused.
func validateDemoComposition(cfg config.Config) error {
	mode := strings.TrimSpace(cfg.Demo.Mode)
	switch mode {
	case "", "off":
		return nil
	case demoModeMock:
	default:
		return fmt.Errorf("demo.mode: unknown value %q (want off, mock)", mode)
	}
	environment := cfg.Environment
	if environment == "" {
		environment = "development"
	}
	if environment == "production" {
		return fmt.Errorf("demo.mode=mock is refused in production")
	}
	if strings.TrimSpace(cfg.Catalogue.Mode) != "payment_test" {
		return fmt.Errorf("demo.mode=mock requires catalogue.mode=payment_test (Stage 6D payment-test catalogue)")
	}
	for _, provider := range []struct {
		name  string
		value string
	}{
		{"telephony", cfg.Telephony.Provider},
		{"stt", cfg.STT.Provider},
		{"tts", cfg.TTS.Provider},
		{"dialogue", cfg.Dialogue.Provider},
	} {
		if provider.value != "stub" {
			return fmt.Errorf("demo.mode=mock refuses a real %s provider %q (use stub)", provider.name, provider.value)
		}
	}
	if cfg.Translator.Provider != "" && cfg.Translator.Provider != "off" {
		return fmt.Errorf("demo.mode=mock refuses the real translator provider %q", cfg.Translator.Provider)
	}
	if cfg.IntakeAssistant.Provider != "" && cfg.IntakeAssistant.Provider != "off" {
		return fmt.Errorf("demo.mode=mock refuses the external intake provider %q (the deterministic demo assistant is used)", cfg.IntakeAssistant.Provider)
	}
	return nil
}

// demoTranscriptRetention is the short, demo-only transcript retention. It is not a
// production retention policy and is discarded with the demo data store.
const demoTranscriptRetention = 24 * time.Hour

// applyDemoRuntimeConfig forces the mock call composition. The mode, not a growing set
// of switches, selects the mock runner, real scheduler, transcript capture with the demo
// retention and the in-app notification service.
func applyDemoRuntimeConfig(cfg config.Config) config.Config {
	cfg.Calls.Enabled = true
	if cfg.Calls.Tick <= 0 || cfg.Calls.Tick > time.Second {
		cfg.Calls.Tick = time.Second
	}
	cfg.Transcript.Enabled = true
	if cfg.Transcript.Retention <= 0 || cfg.Transcript.Retention > demoTranscriptRetention {
		cfg.Transcript.Retention = demoTranscriptRetention
	}
	if !cfg.Notifications.Enabled {
		cfg.Notifications.Enabled = true
	}
	return cfg
}

// demoAllowTestPhone is the explicit "test-verified phone may use mock calls, never real
// calls" rule. The isolated marker is accepted by the call scheduler only when demo mode
// is on, 6C's non-production fallback flag is on and Firebase auth owns the marker.
func demoAllowTestPhone(cfg config.Config) bool {
	return demoModeEnabled(cfg) && cfg.Auth.TestPhoneFallback && cfg.Auth.Mode == "firebase" &&
		cfg.Environment != "production"
}

// newDemoDirectory builds the labelled demo directory reader. AllowSynthetic is set by
// this composition only; the shipping composition keeps it false and never imports the
// demo dataset.
func newDemoDirectory(source ports.CatalogueSource) (*directory.Service, error) {
	reader, err := directorydemo.New()
	if err != nil {
		return nil, fmt.Errorf("demo directory: %w", err)
	}
	return &directory.Service{Reader: reader, Catalogue: source, AllowSynthetic: true}, nil
}

// validateDemoCatalogue refuses a catalogue that advertises a call language without a
// certified call profile. The demo flow must not offer a language that can only fail
// later; 6D's payment_test overlay advertises only "de".
func validateDemoCatalogue(source ports.CatalogueSource, cfg config.Config) error {
	snapshot, err := source.Snapshot(context.Background())
	if err != nil {
		return fmt.Errorf("demo.mode=mock: catalogue snapshot: %w", err)
	}
	if err := snapshot.Validate(); err != nil {
		return fmt.Errorf("demo.mode=mock: catalogue snapshot: %w", err)
	}
	profiles := parseCallProfiles(cfg.Calls.LanguageProfilesJSON)
	certified := make([]string, 0, len(profiles))
	for language := range profiles {
		certified = append(certified, language)
	}
	sort.Strings(certified)
	for _, market := range snapshot.Markets {
		for _, language := range market.CallLanguages {
			if _, ok := profiles[strings.ToLower(strings.TrimSpace(language))]; !ok {
				return fmt.Errorf("demo.mode=mock: catalogue market %s advertises uncertified call language %q (certified: %s)",
					market.ID, language, strings.Join(certified, ", "))
			}
		}
	}
	return nil
}
