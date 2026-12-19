package agent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

type captureSink struct {
	mu    sync.Mutex
	items []ports.TranscriptUtterance
}

func (s *captureSink) EmitTranscript(u ports.TranscriptUtterance) {
	s.mu.Lock()
	s.items = append(s.items, u)
	s.mu.Unlock()
}

func (s *captureSink) snapshot() []ports.TranscriptUtterance {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]ports.TranscriptUtterance(nil), s.items...)
}

func TestTranscriptSinkReceivesOnlyFinalPracticeAndConfirmedAssistantText(t *testing.T) {
	store := newFakeStore(testOrder())
	outcome := domain.Outcome{Kind: domain.OutcomeFailed, FailReason: "other", Detail: "synthetic end"}
	dlg := &fakeDialogue{scripts: []turnScript{{
		chunks: []string{"Einen Moment bitte."}, result: ports.TurnResult{Outcome: &outcome},
	}}}
	cfg := testConfig(store)
	cfg.STT = &fakeSTT{script: fakeSTTScript{
		partials: []string{"partieller Text"},
		finals:   []string{"Am 15. Jänner um 9 Uhr ist möglich."},
	}}
	cfg.Dialogue = dlg
	sink := &captureSink{}
	cfg.TranscriptSink = sink
	c := startConversation(t, cfg)
	c.call.push(utteranceAudio()...)
	if _, err := resultOf(t, c.done); err != nil {
		t.Fatalf("Run: %v", err)
	}
	items := sink.snapshot()
	if len(items) == 0 {
		t.Fatal("no transcript utterances captured")
	}
	var assistant, practice []string
	callID := items[0].CallID
	for _, item := range items {
		if item.CallID == "" || item.CallID != callID {
			t.Errorf("utterance call id = %q, want %q", item.CallID, callID)
		}
		if item.At.IsZero() {
			t.Errorf("utterance has zero timestamp: %+v", item)
		}
		if item.Speaker == domain.SpeakerAssistant {
			assistant = append(assistant, item.Text)
		}
		if item.Speaker == domain.SpeakerPractice {
			practice = append(practice, item.Text)
		}
	}
	if len(practice) != 1 || practice[0] != "Am 15. Jänner um 9 Uhr ist möglich." {
		t.Fatalf("practice utterances = %q", practice)
	}
	if strings.Contains(strings.Join(assistant, " "), "partieller Text") {
		t.Fatal("partial STT text reached the transcript sink")
	}
	foundDialogue := false
	for _, text := range assistant {
		if text == "Einen Moment bitte." {
			foundDialogue = true
		}
	}
	if !foundDialogue {
		t.Fatalf("confirmed assistant dialogue missing from %q", assistant)
	}
	if len(assistant) < 3 {
		t.Fatalf("assistant utterances = %q, want greeting segments plus the dialogue", assistant)
	}
}

func TestTranscriptSinkOmitsPreConfirmationBargedSegment(t *testing.T) {
	store := newFakeStore(testOrder())
	never := make(chan struct{})
	dlg := &fakeDialogue{scripts: []turnScript{
		{chunks: []string{"Erster Satz. Zweiter Satz."}, waitCtx: never, waitErr: context.Canceled},
		{chunks: []string{"ok"}},
	}}
	tts := &fakeTTS{}
	tts.feedHook = func(text string) {
		if strings.HasPrefix(text, "Zweiter") {
			time.Sleep(400 * time.Millisecond)
		}
	}
	cfg := testConfig(store)
	cfg.STT = &fakeSTT{scripts: []fakeSTTScript{{finals: []string{"frage"}}, {finals: []string{"warte"}}}}
	cfg.Dialogue, cfg.TTS = dlg, tts
	sink := &captureSink{}
	cfg.TranscriptSink = sink
	c := startConversation(t, cfg)
	c.call.push(utteranceAudio()...)
	waitFor(t, "first segment marked", func() bool { return len(c.call.markIDs()) >= 3 })
	c.call.push(utteranceAudio()...)
	waitFor(t, "interrupt", func() bool {
		dlg.mu.Lock()
		defer dlg.mu.Unlock()
		return len(dlg.interrupts) == 1
	})
	close(c.ended)
	if _, err := resultOf(t, c.done); !errors.Is(err, ErrCallEnded) {
		t.Fatalf("err = %v, want ErrCallEnded", err)
	}
	items := sink.snapshot()
	joined := make([]string, 0, len(items))
	for _, item := range items {
		joined = append(joined, item.Text)
	}
	all := strings.Join(joined, "\n")
	if strings.Contains(all, "Zweiter Satz.") {
		t.Fatalf("unconfirmed assistant text was emitted: %q", all)
	}
	if !strings.Contains(all, "Erster Satz.") {
		t.Fatalf("confirmed assistant text missing: %q", all)
	}
}
