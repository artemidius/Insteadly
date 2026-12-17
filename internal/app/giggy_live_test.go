//go:build live

package app_test

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	sttgiggy "github.com/artemidius/insteadly/internal/adapters/stt/giggy"
	ttsgiggy "github.com/artemidius/insteadly/internal/adapters/tts/giggy"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// TestLiveGiggy runs one short, sequential, idempotent smoke against the real Giggy API:
// TTS -> canonical frames -> live STT final -> batch transcription of the same PCM. It is
// excluded from normal builds and never runs in CI or make verify.
//
//	go test -tags live -count=1 -run '^TestLiveGiggy$' -v ./internal/app
//
// Required: LIVE_GIGGY=1 and GIGGY_API_KEY (read directly, never via app config).
// The key, transcripts, and raw audio are never logged.
func TestLiveGiggy(t *testing.T) {
	if os.Getenv("LIVE_GIGGY") != "1" {
		t.Skip("set LIVE_GIGGY=1 to run the live Giggy smoke test")
	}
	key := os.Getenv("GIGGY_API_KEY")
	if key == "" {
		t.Skip("GIGGY_API_KEY is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	// --- TTS, both modes ---
	var fastFrames [][]byte
	for _, mode := range []string{"fast", "streaming"} {
		t.Run("tts-"+mode, func(t *testing.T) {
			tts, err := ttsgiggy.New(ttsgiggy.Config{APIKey: key, Mode: mode})
			if err != nil {
				t.Fatalf("tts New: %v", err)
			}
			ttsStream, err := tts.Speak(ctx, ports.SpeakOptions{})
			if err != nil {
				t.Fatalf("tts Speak: %v", err)
			}
			// Giggy needs a 4+ word request; shorter text can clip, rush, or fail.
			if err := ttsStream.FeedText(ctx, "Guten Tag. Ich möchte bitte einen Termin vereinbaren."); err != nil {
				t.Fatalf("tts FeedText: %v", err)
			}
			audioDone := make(chan struct{})
			var frames [][]byte
			go func() {
				for chunk := range ttsStream.Audio() {
					frames = append(frames, chunk.Data)
				}
				close(audioDone)
			}()
			if err := ttsStream.Close(ctx); err != nil {
				t.Fatalf("tts Close: %v", err)
			}
			<-audioDone
			if len(frames) == 0 {
				t.Fatal("TTS produced no canonical frames")
			}
			for _, frame := range frames {
				if len(frame) != domain.FrameBytes {
					t.Fatalf("TTS frame length = %d, want %d", len(frame), domain.FrameBytes)
				}
			}
			t.Logf("live TTS %s produced %d canonical frames", mode, len(frames))
			if mode == "fast" {
				fastFrames = frames
			}
		})
	}
	if len(fastFrames) == 0 {
		t.Fatal("live fast TTS produced no canonical frames")
	}

	// --- Live STT ---
	stt, err := sttgiggy.New(sttgiggy.Config{APIKey: key})
	if err != nil {
		t.Fatalf("stt New: %v", err)
	}
	sttStream, err := stt.TranscribeStream(ctx, ports.StreamOptions{Language: "de"})
	if err != nil {
		t.Fatalf("stt TranscribeStream: %v", err)
	}
	resDone := make(chan []ports.TranscriptionEvent, 1)
	go func() {
		var events []ports.TranscriptionEvent
		for ev := range sttStream.Results() {
			events = append(events, ev)
		}
		resDone <- events
	}()
	for _, frame := range fastFrames {
		if err := sttStream.Feed(ctx, domain.AudioChunk{Data: frame}); err != nil {
			t.Fatalf("stt Feed: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := sttStream.Close(ctx); err != nil {
		t.Fatalf("stt Close: %v", err)
	}
	var final string
	for _, ev := range <-resDone {
		if ev.Final {
			final = ev.Text
		}
	}
	if !strings.Contains(strings.ToLower(final), "guten") {
		t.Fatal("live STT final transcript does not contain the synthesized word")
	}

	// --- Batch ---
	var pcm bytes.Buffer
	for _, frame := range fastFrames {
		pcm.Write(frame)
	}
	transcript, err := stt.TranscribeFile(ctx, bytes.NewReader(pcm.Bytes()), ports.BatchOptions{Language: "de"})
	if err != nil {
		t.Fatalf("stt TranscribeFile: %v", err)
	}
	if strings.TrimSpace(transcript.Text) == "" {
		t.Fatal("live batch transcript is empty")
	}
	if !strings.Contains(strings.ToLower(transcript.Text), "guten") {
		t.Fatal("live batch transcript does not contain the synthesized word")
	}
}
