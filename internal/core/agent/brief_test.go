package agent

import (
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

func TestAgentLabelsAbortedOutcomeOnlyOnCallRequestPath(t *testing.T) {
	a := &Agent{}
	legacy := domain.Outcome{Kind: domain.OutcomeAborted}
	a.labelAborted(domain.Order{}, &legacy)
	if legacy.AbortSource != "" {
		t.Fatalf("legacy abort source = %q, want empty", legacy.AbortSource)
	}
	requestOrder := domain.Order{Brief: &domain.CallBrief{CallLanguage: "de", LanguagePack: "de"}}
	requestAbort := domain.Outcome{Kind: domain.OutcomeAborted}
	a.labelAborted(requestOrder, &requestAbort)
	if requestAbort.AbortSource != domain.AbortAgent {
		t.Fatalf("call-request abort source = %q, want agent", requestAbort.AbortSource)
	}
	trusted := domain.Outcome{Kind: domain.OutcomeAborted, AbortSource: domain.AbortConsumer}
	a.labelAborted(requestOrder, &trusted)
	if trusted.AbortSource != domain.AbortConsumer {
		t.Fatalf("trusted source was overwritten: %q", trusted.AbortSource)
	}
}

func TestBriefSlotAllowedUsesWeeklyCardPreferences(t *testing.T) {
	brief := &domain.CallBrief{
		MarketTimezone:       "Europe/Vienna",
		PreferredDays:        []string{"mon"},
		PreferredTimeWindows: []domain.TimeWindow{{Start: "10:00", End: "11:00"}},
	}
	loc, err := time.LoadLocation("Europe/Vienna")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 1, 5, 10, 15, 0, 0, loc)
	if !briefSlotAllowed(brief, start, start.Add(30*time.Minute)) {
		t.Fatal("Monday 10:15 in the preferred window was rejected")
	}
	if briefSlotAllowed(brief, start.Add(24*time.Hour), start.Add(24*time.Hour+30*time.Minute)) {
		t.Fatal("Tuesday was accepted for a Monday-only preference")
	}
	if briefSlotAllowed(brief, start.Add(time.Hour), start.Add(time.Hour+30*time.Minute)) {
		t.Fatal("outside-window slot was accepted")
	}
}
