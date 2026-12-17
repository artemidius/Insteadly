package giggy

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/ports"
)

// TestFeedTextCloseRaceNoLostText feeds text concurrently with Close and asserts every
// FeedText that returned nil reached the provider in the request body.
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

		bodies := c.bodiesJSON()
		if len(bodies) != 1 {
			t.Fatalf("iteration %d: requests = %d, want 1", iter, len(bodies))
		}
		text, _ := bodies[0]["text"].(string)
		if got := int64(strings.Count(text, "word")); got != accepted.Load() {
			t.Fatalf("iteration %d: delivered %d texts, accepted %d (text lost or duplicated)", iter, got, accepted.Load())
		}
	}
}

func TestAbortCloseFeedRace(t *testing.T) {
	for iter := 0; iter < 10; iter++ {
		a, _ := newRealtimeServer(t, defaultScript)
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

		select {
		case <-rs.readerDone:
		case <-time.After(3 * time.Second):
			t.Fatalf("iteration %d: reader goroutine did not exit", iter)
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
