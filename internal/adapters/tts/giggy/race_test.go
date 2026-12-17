package giggy

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/artemidius/insteadly/internal/core/ports"
)

// TestFeedTextCloseRaceNoLostText feeds text concurrently with Close and asserts every
// FeedText that returned nil reached the provider before the terminal frame.
func TestFeedTextCloseRaceNoLostText(t *testing.T) {
	const n = 16
	for iter := 0; iter < 10; iter++ {
		a, c := newRealtimeServer(t, defaultScript)
		stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
		if err != nil {
			t.Fatalf("Speak: %v", err)
		}
		go func() {
			for range stream.Audio() {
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
			go func() {
				defer feedWG.Done()
				err := stream.FeedText(context.Background(), "word")
				switch {
				case err == nil:
					accepted.Add(1)
				case errors.Is(err, ErrStreamClosed):
					// Not accepted; must not reach the provider.
				default:
					t.Errorf("unexpected FeedText error: %v", err)
				}
			}()
		}
		feedWG.Wait()
		closeWG.Wait()

		delivered := 0
		for _, m := range c.clientMessages() {
			if text, _ := m["text"].(string); text != "" {
				delivered++
			}
		}
		if int64(delivered) != accepted.Load() {
			t.Fatalf("iteration %d: delivered %d texts, accepted %d (text lost or duplicated)", iter, delivered, accepted.Load())
		}
	}
}

func TestAbortCloseFeedRace(t *testing.T) {
	for iter := 0; iter < 10; iter++ {
		// Abort closes the socket under the server, so the terminal reply may fail.
		tolerant := func(t *testing.T, conn *websocket.Conn, c *ttsCapture) {
			for {
				m, err := readMap(conn)
				if err != nil {
					return
				}
				c.recordMessage(m)
				if text, ok := m["text"].(string); ok && text == "" {
					ctx, cancel := context.WithTimeout(context.Background(), time.Second)
					_ = wsjson.Write(ctx, conn, map[string]any{"isFinal": true})
					cancel()
					return
				}
			}
		}
		a, _ := newRealtimeServer(t, tolerant)
		stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
		if err != nil {
			t.Fatalf("Speak: %v", err)
		}
		rs := stream.(*realtimeStream)
		go func() {
			for range stream.Audio() {
			}
		}()

		start := make(chan struct{})
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_ = stream.FeedText(context.Background(), "word")
			}()
		}
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_ = stream.Close(context.Background())
		}()
		go func() {
			defer wg.Done()
			<-start
			_ = stream.Abort(context.Background())
		}()
		close(start)
		wg.Wait()

		for name, ch := range map[string]chan struct{}{"writer": rs.writerDone, "reader": rs.readerDone} {
			select {
			case <-ch:
			case <-time.After(3 * time.Second):
				t.Fatalf("iteration %d: %s goroutine did not exit", iter, name)
			}
		}
	}
}

// TestConcurrentClose ensures repeated concurrent Close calls share one result.
func TestConcurrentClose(t *testing.T) {
	a, _ := newRealtimeServer(t, defaultScript)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	_ = stream.FeedText(context.Background(), "hi")
	go func() {
		for range stream.Audio() {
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
