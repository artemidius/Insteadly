//go:build live

package app_test

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"testing"
	"time"

	dialoguedeepseek "github.com/artemidius/insteadly/internal/adapters/dialogue/deepseek"
	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	sttgiggy "github.com/artemidius/insteadly/internal/adapters/stt/giggy"
	ttsgiggy "github.com/artemidius/insteadly/internal/adapters/tts/giggy"
	"github.com/artemidius/insteadly/internal/core/agent"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/runner"
)

// TestLiveM0NoPhone proves the real Giggy STT → DeepSeek dialogue → tool continuation →
// finish_call → Giggy TTS → canonical outbound chain with fake telephony. It deliberately
// makes no phone call and reads no Twilio configuration.
//
//	LIVE_GIGGY=1 LIVE_DEEPSEEK=1 GIGGY_API_KEY=... DEEPSEEK_API_KEY=... make live-test-m0
//
// The scripted receptionist authorizes the capture and ends the automated test; the test
// asserts the resulting capture/tool round, not model prose quality. A wrong or missing
// tool/outcome fails for investigation — there is no retry. No key, prompt, transcript,
// patient value, or audio is logged.
func TestLiveM0NoPhone(t *testing.T) {
	if os.Getenv("LIVE_GIGGY") != "1" {
		t.Skip("set LIVE_GIGGY=1 to allow real Giggy calls")
	}
	if os.Getenv("LIVE_DEEPSEEK") != "1" {
		t.Skip("set LIVE_DEEPSEEK=1 to allow real DeepSeek calls")
	}
	giggyKey := os.Getenv("GIGGY_API_KEY")
	if giggyKey == "" {
		t.Skip("GIGGY_API_KEY is not set")
	}
	deepSeekKey := os.Getenv("DEEPSEEK_API_KEY")
	if deepSeekKey == "" {
		t.Skip("DEEPSEEK_API_KEY is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelInfo}))

	tts, err := ttsgiggy.New(ttsgiggy.Config{APIKey: giggyKey, Logger: logger})
	if err != nil {
		t.Fatalf("tts New: %v", err)
	}
	stt, err := sttgiggy.New(sttgiggy.Config{APIKey: giggyKey, Logger: logger})
	if err != nil {
		t.Fatalf("stt New: %v", err)
	}
	dialogue, err := dialoguedeepseek.New(dialoguedeepseek.Config{APIKey: deepSeekKey, Logger: logger})
	if err != nil {
		t.Fatalf("dialogue New: %v", err)
	}

	// One real TTS synthesis creates the scripted receptionist utterance. It explicitly
	// asks to capture the reason and authorizes the automated abort.
	const scriptedUtterance = "Guten Tag. Bitte erfassen Sie den Grund des Anrufs. Der Grund lautet Kontrolle. Danach beenden Sie den Anruf und melden ihn als abgebrochen, denn dies ist ein automatischer Test."
	ttsCtx, ttsCancel := context.WithTimeout(ctx, 90*time.Second)
	speech, err := tts.Speak(ttsCtx, ports.SpeakOptions{})
	if err != nil {
		ttsCancel()
		t.Fatalf("tts Speak: %v", err)
	}
	if err := speech.FeedText(ttsCtx, scriptedUtterance); err != nil {
		ttsCancel()
		t.Fatalf("tts FeedText: %v", err)
	}
	var inboundFrames [][]byte
	audioDone := make(chan struct{})
	go func() {
		for chunk := range speech.Audio() {
			inboundFrames = append(inboundFrames, append([]byte(nil), chunk.Data...))
		}
		close(audioDone)
	}()
	if err := speech.Close(ttsCtx); err != nil {
		ttsCancel()
		t.Fatalf("tts Close: %v", err)
	}
	<-audioDone
	ttsCancel()
	if len(inboundFrames) == 0 {
		t.Fatal("scripted TTS produced no canonical frames")
	}
	// At least 700 ms of digital silence makes the M0 boundary deterministic.
	for i := 0; i < 35; i++ {
		inboundFrames = append(inboundFrames, make([]byte, domain.FrameBytes))
	}
	t.Logf("live no-phone: scripted utterance frames=%d", len(inboundFrames))

	storage, err := local.New(t.TempDir())
	if err != nil {
		t.Fatalf("storage New: %v", err)
	}
	order := domain.Order{
		Status: domain.OrderScheduled,
		Clinic: domain.Clinic{Name: "Ordination Live Test", Phone: "+430000000"},
		Patient: domain.Patient{
			FullName: "Synthetic Live Testpatient",
			Reason:   "Test",
		},
	}
	created, err := storage.Orders().Create(ctx, order)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := storage.Orders().Update(ctx, created.ID, func(o *domain.Order) error {
		if err := o.Transition(domain.OrderPaid); err != nil {
			return err
		}
		return o.Transition(domain.OrderScheduled)
	}); err != nil {
		t.Fatalf("seed scheduled: %v", err)
	}

	ag, err := agent.New(agent.Config{
		STT: stt, TTS: tts, Dialogue: dialogue, Orders: storage.Orders(), Logger: logger,
	})
	if err != nil {
		t.Fatalf("agent New: %v", err)
	}
	session := newIntegrationSession()
	run, err := runner.New(runner.Config{
		Telephony: &integrationTelephony{session: session},
		Orders:    storage.Orders(),
		Agent:     ag,
		Logger:    logger,
	})
	if err != nil {
		t.Fatalf("runner New: %v", err)
	}

	runDone := make(chan struct{})
	var final domain.Order
	var runErr error
	go func() {
		defer close(runDone)
		final, runErr = run.Run(ctx, created.ID)
	}()
	session.sendProgress()
	awaitGreetingMarks(t, session, runDone)
	feedPacedWhileRunning(t, session, inboundFrames, runDone)
	select {
	case <-runDone:
	case <-time.After(4 * time.Minute):
		t.Fatal("live M0 no-phone run did not finish")
	}
	if runErr != nil {
		t.Fatalf("live runner: %v (investigate; do not retry silently)", runErr)
	}
	if final.Outcome == nil {
		t.Fatal("live runner returned no outcome")
	}
	t.Logf("live no-phone: outcome=%s fail_reason=%q attempts=%d", final.Outcome.Kind, final.Outcome.FailReason, final.Attempts)

	if final.Patient.Reason != "Kontrolle" {
		t.Fatal("capture_info did not persist the expected reason (model/tool round failed; investigate, do not retry)")
	}
	if final.Outcome.Kind != domain.OutcomeAborted {
		t.Fatalf("outcome = %q, want aborted", final.Outcome.Kind)
	}
	if final.Attempts != 1 {
		t.Errorf("attempts = %d, want 1", final.Attempts)
	}

	session.mu.Lock()
	sent := append([][]byte(nil), session.sentAudio...)
	hangups := session.hangupCount
	session.mu.Unlock()
	if len(sent) == 0 {
		t.Fatal("no real outbound canonical audio")
	}
	nonZero := false
	for _, frame := range sent {
		if len(frame) != domain.FrameBytes {
			t.Fatalf("outbound frame length = %d, want %d", len(frame), domain.FrameBytes)
		}
		for _, b := range frame {
			if b != 0 {
				nonZero = true
				break
			}
		}
	}
	if !nonZero {
		t.Error("outbound canonical audio was silent")
	}
	if hangups != 1 {
		t.Errorf("hangups = %d, want 1", hangups)
	}
	t.Logf("live no-phone: outbound frames=%d hangups=%d", len(sent), hangups)

	for _, key := range []string{giggyKey, deepSeekKey} {
		if bytes.Contains(logs.Bytes(), []byte(key)) {
			t.Error("API key leaked into logs")
		}
	}
}

// awaitGreetingMarks waits until both fixed greeting segments were confirmed before the
// scripted caller speaks. Otherwise the utterance barges the still-synthesizing greeting,
// and the model ends the call without speaking. The bound only guards a broken runner; it
// is generous because the live greeting needs a real TTS round trip.
func awaitGreetingMarks(t *testing.T, session *integrationSession, runDone <-chan struct{}) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		session.mu.Lock()
		marks, ended := session.marksAcked, session.ended
		session.mu.Unlock()
		if marks >= 2 || ended {
			return
		}
		select {
		case <-runDone:
			return
		case <-time.After(2 * time.Millisecond):
		}
	}
	t.Fatal("greeting never confirmed")
}
