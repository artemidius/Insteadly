package transcript

import (
	"context"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

func TestHubDropsSlowSubscriberAndCloses(t *testing.T) {
	hub := NewHub(1)
	ch, unsubscribe, err := hub.Subscribe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	defer unsubscribe()
	ev := Event{RequestID: "request", UserID: "owner", Kind: EventSegment, At: time.Now()}
	hub.Publish(ev)
	hub.Publish(ev) // full subscriber is dropped and its channel closed
	select {
	case got, ok := <-ch:
		if !ok || got.RequestID != domain.CallRequestID("request") {
			t.Fatalf("first event = %+v, open=%v", got, ok)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out reading first event")
	}
	if _, ok := <-ch; ok {
		t.Fatal("slow subscriber channel was not closed")
	}
	if err := hub.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := hub.Subscribe(context.Background()); err == nil {
		t.Fatal("subscribe unexpectedly succeeded after hub close")
	}
}
