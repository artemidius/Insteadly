package giggy

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/ports"
)

func TestAbortBeforeTextClosesAudioAndDoesNotPost(t *testing.T) {
	a, c := newRealtimeServer(t, defaultScript)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	audioClosed := make(chan struct{})
	go func() {
		for range stream.Audio() {
		}
		close(audioClosed)
	}()
	if err := stream.Abort(context.Background()); err != nil {
		t.Fatalf("Abort: %v", err)
	}
	select {
	case <-audioClosed:
	case <-time.After(2 * time.Second):
		t.Fatal("Abort did not close Audio")
	}
	if err := stream.FeedText(context.Background(), "late"); err == nil {
		t.Error("FeedText after Abort succeeded")
	}
	if err := stream.Close(context.Background()); err != nil {
		t.Errorf("Close after Abort: %v", err)
	}
	if err := stream.Abort(context.Background()); err != nil {
		t.Errorf("second Abort: %v", err)
	}
	if c.requestCount() != 0 {
		t.Errorf("requests = %d, want none: Abort before Close must not POST", c.requestCount())
	}
}

func TestAbortDuringBodyCancelsWithoutFlush(t *testing.T) {
	started := make(chan struct{})
	a, c := newRealtimeServer(t, func(t *testing.T, w http.ResponseWriter, r *http.Request, c *ttsCapture) {
		w.Header().Set("Content-Type", "audio/pcm;rate=24000;channels=1;bits=16")
		w.WriteHeader(http.StatusOK)
		writeAudio(w, []byte{1, 2, 3, 4}) // sub-frame: no canonical output yet
		close(started)
		<-r.Context().Done()
	})
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	var frames [][]byte
	audioDone := make(chan struct{})
	go func() {
		for chunk := range stream.Audio() {
			frames = append(frames, chunk.Data)
		}
		close(audioDone)
	}()
	if err := stream.FeedText(context.Background(), "Guten Tag."); err != nil {
		t.Fatalf("FeedText: %v", err)
	}
	closeErr := make(chan error, 1)
	go func() { closeErr <- stream.Close(context.Background()) }()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("synthesis request did not reach the server")
	}
	if err := stream.Abort(context.Background()); err != nil {
		t.Fatalf("Abort: %v", err)
	}
	<-audioDone
	select {
	case err := <-closeErr:
		if err != nil {
			t.Errorf("Close racing Abort: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return after Abort")
	}
	if len(frames) != 0 {
		t.Errorf("Abort flushed partial audio: %d frames", len(frames))
	}
	if err := stream.Close(context.Background()); err != nil {
		t.Errorf("Close after Abort: %v", err)
	}
	if c.requestCount() != 1 {
		t.Errorf("requests = %d, want exactly the one aborted POST", c.requestCount())
	}
}

func TestAbortAfterCloseIsSafe(t *testing.T) {
	a, c := newRealtimeServer(t, defaultScript)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	drained := drainAudio(stream)
	if err := stream.FeedText(context.Background(), "Guten Tag."); err != nil {
		t.Fatalf("FeedText: %v", err)
	}
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-drained
	if err := stream.Abort(context.Background()); err != nil {
		t.Errorf("Abort after Close: %v", err)
	}
	if err := stream.Close(context.Background()); err != nil {
		t.Errorf("second Close after Abort: %v", err)
	}
	if c.requestCount() != 1 {
		t.Errorf("requests = %d, want 1", c.requestCount())
	}
}
