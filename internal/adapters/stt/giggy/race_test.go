package giggy

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// TestFeedCloseRaceNoLostAudio feeds concurrently with Close and asserts that every Feed
// which returned nil actually reached the provider before stop. This guards against the
// split-check-then-enqueue race (audio accepted but never sent).
func TestFeedCloseRaceNoLostAudio(t *testing.T) {
	const n = 16
	for iter := 0; iter < 10; iter++ {
		a, c := newRealtimeServer(t, defaultScript)
		stream, err := a.TranscribeStream(context.Background(), ports.StreamOptions{})
		if err != nil {
			t.Fatalf("TranscribeStream: %v", err)
		}
		go func() {
			for range stream.Results() {
			}
		}()

		var accepted atomic.Int64
		var feedWG, closeWG sync.WaitGroup

		closeWG.Add(1)
		go func() {
			defer closeWG.Done()
			_ = stream.Close(context.Background())
		}()

		for i := 0; i < n; i++ {
			feedWG.Add(1)
			go func(i int) {
				defer feedWG.Done()
				data := make([]byte, 640)
				binary.LittleEndian.PutUint16(data[0:2], uint16(i))
				err := stream.Feed(context.Background(), domain.AudioChunk{Data: data})
				switch {
				case err == nil:
					accepted.Add(1)
				case errors.Is(err, ErrStreamClosed):
					// Not accepted; must not reach the provider.
				default:
					t.Errorf("unexpected Feed error: %v", err)
				}
			}(i)
		}
		feedWG.Wait()
		closeWG.Wait()

		audio := c.audioData()
		if int64(len(audio)) != accepted.Load() {
			t.Fatalf("iteration %d: delivered %d chunks, accepted %d (audio lost or duplicated)", iter, len(audio), accepted.Load())
		}
	}
}

func TestRealtimeCloseContextDeadline(t *testing.T) {
	script := func(t *testing.T, conn *websocket.Conn, c *realtimeCapture) {
		if readStart(t, conn, c) == nil {
			return
		}
		wsWrite(t, conn, map[string]any{"type": "generation_created", "generation_uuid": testGenerationUUID})
		wsWrite(t, conn, map[string]any{"type": "ready", "generation_uuid": testGenerationUUID, "attempt": 1, "sampleRateHz": 16000})
		// Never send input_complete or final; Close must honor its context.
		waitForSocketClose(conn)
	}
	a, _ := newRealtimeServer(t, script)
	stream, err := a.TranscribeStream(context.Background(), ports.StreamOptions{})
	if err != nil {
		t.Fatalf("TranscribeStream: %v", err)
	}
	go func() {
		for range stream.Results() {
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	err = stream.Close(ctx)
	if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		t.Fatalf("Close = %v, want context deadline/canceled", err)
	}
}

func TestConcurrentClose(t *testing.T) {
	a, _ := newRealtimeServer(t, defaultScript)
	stream, err := a.TranscribeStream(context.Background(), ports.StreamOptions{})
	if err != nil {
		t.Fatalf("TranscribeStream: %v", err)
	}
	if err := stream.Feed(context.Background(), domain.AudioChunk{Data: make([]byte, 640)}); err != nil {
		t.Fatalf("Feed: %v", err)
	}
	go func() {
		for range stream.Results() {
		}
	}()

	const c = 8
	errs := make(chan error, c)
	var wg sync.WaitGroup
	for i := 0; i < c; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- stream.Close(context.Background())
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent Close = %v, want nil", err)
		}
	}
}

func TestRealtimeFinalDoesNotWaitForServerClose(t *testing.T) {
	script := func(t *testing.T, conn *websocket.Conn, c *realtimeCapture) {
		if readStart(t, conn, c) == nil {
			return
		}
		wsWrite(t, conn, map[string]any{"type": "generation_created", "generation_uuid": testGenerationUUID})
		wsWrite(t, conn, map[string]any{"type": "ready", "generation_uuid": testGenerationUUID, "attempt": 1, "sampleRateHz": 16000})
		for {
			typ, data, err := wsReadMessage(conn)
			if err != nil {
				return
			}
			if typ != websocket.MessageText {
				continue
			}
			var m map[string]any
			if json.Unmarshal(data, &m) != nil {
				return
			}
			if m["type"] == "stop" {
				wsWrite(t, conn, map[string]any{"type": "input_complete", "generation_uuid": testGenerationUUID, "sequence": 0})
				wsWrite(t, conn, map[string]any{
					"type": "transcription", "generation_uuid": testGenerationUUID, "attempt": 1,
					"sequence": 0, "is_final": true, "replace": true,
					"alternatives": []map[string]any{{"transcript": "ok"}},
				})
				// Keep the socket open: the reader must publish the final and return.
				waitForSocketClose(conn)
				return
			}
		}
	}
	a, _ := newRealtimeServer(t, script)
	stream, err := a.TranscribeStream(context.Background(), ports.StreamOptions{})
	if err != nil {
		t.Fatalf("TranscribeStream: %v", err)
	}
	results := drainResults(stream)
	closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	start := time.Now()
	if err := stream.Close(closeCtx); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Close took %v; the reader waited for a server close frame", elapsed)
	}
	events := <-results
	final := ""
	finals := 0
	for _, ev := range events {
		if ev.Final {
			finals++
			final = ev.Text
		}
	}
	if finals != 1 || final != "ok" {
		t.Fatalf("finals = %d %q, want exactly one ok", finals, final)
	}
}
