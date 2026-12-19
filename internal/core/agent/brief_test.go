package agent

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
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

func TestCallBriefSTTAndVoiceReachProviders(t *testing.T) {
	order := testOrder()
	order.Brief = &domain.CallBrief{
		CallLanguage: "de", LanguagePack: "de", STTLanguage: "de-XX", TTSVoice: "voice-configured",
		MarketTimezone: "Europe/Berlin", PracticeTimezone: "Europe/Vienna",
	}
	store := newFakeStore(order)
	stt := &fakeSTT{script: fakeSTTScript{finals: []string{"Guten Tag, hier ist die Ordination."}}}
	tts := &fakeTTS{}
	dlg := textOnlyDialogue("Einen Moment bitte.")
	cfg := testConfig(store)
	cfg.STT, cfg.TTS, cfg.Dialogue = stt, tts, dlg
	a := fastAgent(t, cfg)
	call := newFakeCall()
	ended := make(chan domain.CallEvent)
	done := startAgent(t, a, order, call, ended)
	waitFor(t, "greeting confirmed", func() bool {
		call.mu.Lock()
		defer call.mu.Unlock()
		return len(call.marks) >= 2
	})
	call.push(utteranceAudio()...)
	waitFor(t, "reply fed to TTS", func() bool {
		tts.mu.Lock()
		defer tts.mu.Unlock()
		return strings.Contains(strings.Join(tts.texts, ""), "Einen Moment")
	})
	close(ended)
	if _, err := resultOf(t, done); !errors.Is(err, ErrCallEnded) {
		t.Fatalf("err = %v, want ErrCallEnded", err)
	}
	tts.mu.Lock()
	var voices []string
	for _, opt := range tts.opts {
		voices = append(voices, opt.Voice)
	}
	tts.mu.Unlock()
	if len(voices) == 0 || voices[0] != "voice-configured" {
		t.Fatalf("TTS voices = %v, want configured voice", voices)
	}
	stt.mu.Lock()
	opts := append([]ports.StreamOptions(nil), stt.opts...)
	stt.mu.Unlock()
	if len(opts) == 0 || opts[0].Language != "de-XX" {
		t.Fatalf("STT options = %+v, want configured language", opts)
	}
	dlg.mu.Lock()
	requests := append([]ports.SessionRequest(nil), dlg.requests...)
	dlg.mu.Unlock()
	if len(requests) == 0 || !strings.Contains(requests[0].SystemPrompt, `"time_zone":"Europe/Berlin"`) {
		t.Fatalf("prompt did not use the market timezone: %+v", requests)
	}
}
