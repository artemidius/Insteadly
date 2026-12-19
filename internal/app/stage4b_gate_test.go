package app_test

import (
	"strings"
	"testing"

	"github.com/artemidius/insteadly/internal/app"
	"github.com/artemidius/insteadly/internal/core/config"
)

func TestProductionCallsRequireTranscriptCaptureAndRetention(t *testing.T) {
	_, err := app.New(config.Config{
		Environment: "production",
		Calls:       config.Calls{Enabled: true},
	})
	if err == nil || !strings.Contains(err.Error(), "transcript capture") {
		t.Fatalf("production calls without transcript err = %v", err)
	}
}
