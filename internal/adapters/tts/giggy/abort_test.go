package giggy

import (
	"context"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/artemidius/insteadly/internal/core/ports"
)

// abortScript records client messages and reports non-empty text frames. It tolerates the
// client closing the socket during Abort.
func abortScript(t *testing.T, conn *websocket.Conn, c *ttsCapture, textSeen chan<- string) {
	t.Helper()
	for {
		m, err := readMap(conn)
		if err != nil {
			return
		}
		c.recordMessage(m)
		text, _ := m["text"].(string)
		if text != "" {
			select {
			case textSeen <- text:
			default:
			}
		}
	}
}

func TestAbortBeforeTextClosesAudioAndDoesNotFlush(t *testing.T) {
	textSeen := make(chan string, 4)
	a, c := newRealtimeServer(t, func(t *testing.T, conn *websocket.Conn, c *ttsCapture) {
		abortScript(t, conn, c, textSeen)
	})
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
	if c.finalSeen() {
		t.Error("Abort sent the terminal text frame")
	}
	if msgs := c.clientMessages(); len(msgs) != 0 {
		t.Errorf("Abort before text sent client messages: %v", msgs)
	}
}

func TestAbortDuringGenerationCancelsWithoutFlush(t *testing.T) {
	textSeen := make(chan string, 4)
	a, c := newRealtimeServer(t, func(t *testing.T, conn *websocket.Conn, c *ttsCapture) {
		abortScript(t, conn, c, textSeen)
	})
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	go func() {
		for range stream.Audio() {
		}
	}()
	if err := stream.FeedText(context.Background(), "Guten Tag."); err != nil {
		t.Fatalf("FeedText: %v", err)
	}
	select {
	case <-textSeen:
	case <-time.After(2 * time.Second):
		t.Fatal("server did not receive text")
	}
	if err := stream.Abort(context.Background()); err != nil {
		t.Fatalf("Abort: %v", err)
	}
	// A normal Close after Abort must not send queued text or the terminal frame.
	if err := stream.Close(context.Background()); err != nil {
		t.Errorf("Close after Abort: %v", err)
	}
	if c.finalSeen() {
		t.Error("Abort sent the terminal text frame")
	}
	if msgs := c.clientMessages(); len(msgs) != 1 {
		t.Errorf("client messages = %v, want only the pre-abort feed", msgs)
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
	if !c.finalSeen() {
		t.Error("Close did not send the terminal text frame")
	}
}
