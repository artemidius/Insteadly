package giggy

import (
	"context"
	"testing"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func TestRealtimeIntegrationArbitraryChunks(t *testing.T) {
	a, _ := newRealtimeServer(t, defaultScript)
	stream, err := a.TranscribeStream(context.Background(), ports.StreamOptions{})
	if err != nil {
		t.Fatalf("TranscribeStream: %v", err)
	}
	// Arbitrary even-length canonical chunks (not necessarily 640 bytes).
	sizes := []int{640, 128, 320, 960, 64}
	for _, size := range sizes {
		data := make([]byte, size)
		for i := range data {
			data[i] = byte(i)
		}
		if err := stream.Feed(context.Background(), domain.AudioChunk{Data: data}); err != nil {
			t.Fatalf("Feed(%d): %v", size, err)
		}
	}
	results := drainResults(stream)
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	events := <-results
	if len(events) == 0 || !events[len(events)-1].Final || events[len(events)-1].Text != "Guten Tag." {
		t.Fatalf("events = %+v", events)
	}
}

func TestStreamGoroutinesExit(t *testing.T) {
	a, _ := newRealtimeServer(t, defaultScript)
	for i := 0; i < 5; i++ {
		stream, err := a.TranscribeStream(context.Background(), ports.StreamOptions{})
		if err != nil {
			t.Fatalf("TranscribeStream: %v", err)
		}
		ts := stream.(*transcriptionStream)
		go func() {
			for range stream.Results() {
			}
		}()
		if err := stream.Close(context.Background()); err != nil {
			t.Fatalf("Close: %v", err)
		}
		select {
		case <-ts.writerDone:
		default:
			t.Fatal("writer goroutine did not exit")
		}
		select {
		case <-ts.readerDone:
		default:
			t.Fatal("reader goroutine did not exit")
		}
	}
}
