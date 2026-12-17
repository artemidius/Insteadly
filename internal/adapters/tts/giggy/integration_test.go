package giggy

import (
	"context"
	"testing"

	"github.com/artemidius/insteadly/internal/core/ports"
)

func TestRealtimeIntegration(t *testing.T) {
	a, c := newRealtimeServer(t, defaultScript)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	for _, word := range []string{"Guten ", "Tag, ", "wie ", "kann ", "ich ", "helfen?"} {
		if err := stream.FeedText(context.Background(), word); err != nil {
			t.Fatalf("FeedText(%q): %v", word, err)
		}
	}
	var total int
	done := make(chan struct{})
	go func() {
		for c := range stream.Audio() {
			total += len(c.Data)
		}
		close(done)
	}()
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-done
	if total == 0 || total%640 != 0 {
		t.Errorf("canonical output = %d bytes, want a positive multiple of 640", total)
	}
	bodies := c.bodiesJSON()
	if len(bodies) != 1 || bodies[0]["text"] != "Guten Tag, wie kann ich helfen?" {
		t.Errorf("request bodies = %v, want one full concatenated text", bodies)
	}
}

func TestRealtimeStreamGoroutinesExit(t *testing.T) {
	a, c := newRealtimeServer(t, defaultScript)
	for i := 0; i < 5; i++ {
		stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
		if err != nil {
			t.Fatalf("Speak: %v", err)
		}
		rs := stream.(*realtimeStream)
		_ = stream.FeedText(context.Background(), "hi")
		go func() {
			for range stream.Audio() {
			}
		}()
		if err := stream.Close(context.Background()); err != nil {
			t.Fatalf("Close: %v", err)
		}
		select {
		case <-rs.readerDone:
		default:
			t.Fatal("reader goroutine did not exit")
		}
	}
	if c.requestCount() != 5 {
		t.Errorf("requests = %d, want 5", c.requestCount())
	}
}
