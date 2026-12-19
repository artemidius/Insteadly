package app_test

import (
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/metrics"
)

func TestStage5BCallFinalizationMetrics(t *testing.T) {
	start := time.Now().UTC().Add(24 * time.Hour)
	outcome := domain.Outcome{
		Kind: domain.OutcomeBooked, Detail: "booked",
		BookedSlot: &domain.BookedSlot{
			DateTime: start, EndsAt: func() *time.Time { v := start.Add(30 * time.Minute); return &v }(),
			Doctor: "Dr Synthetic", Practice: "Synthetic Practice One", ConfirmationCode: "CONF-SYNTHETIC",
		},
	}
	h := newStage4aHarness(t, outcome)
	registry := metrics.NewRegistry()
	h.service.Metrics = registry
	h.credits.Metrics = registry
	h.drive(t)
	var buf strings.Builder
	registry.Render(&buf)
	out := buf.String()
	for _, want := range []string{
		`insteadly_call_attempts_total{status="finished"} 1`,
		`insteadly_call_requests_completed_total{outcome="booked"} 1`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("metrics missing %q: %s", want, out)
		}
	}
	for _, forbidden := range []string{"Synthetic Practice", "CONF-SYNTHETIC", "calls-uid", "calls@example.test"} {
		if strings.Contains(out, forbidden) {
			t.Errorf("metrics leaked %q", forbidden)
		}
	}
}
