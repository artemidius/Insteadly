package transcript

import (
	"context"
	"sync"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// EventKind distinguishes live original segments from later translation-state updates.
type EventKind string

const (
	EventSegment     EventKind = "segment"
	EventTranslation EventKind = "translation"
)

// Event is one owner-scoped transcript fan-out event.
type Event struct {
	RequestID   domain.CallRequestID
	UserID      domain.UserID
	Kind        EventKind
	Segment     SegmentView
	Translation TranslationView
	At          time.Time
}

// Hub is the bounded in-process transcript fan-out. A slow subscriber is dropped and
// reconnects; every reconnect re-snapshots, so no replay buffer is needed.
type Hub struct {
	mu     sync.Mutex
	closed bool
	subs   map[*hubSub]struct{}
	buffer int
}

type hubSub struct{ ch chan Event }

// NewHub builds a hub with a bounded per-subscriber buffer.
func NewHub(buffer int) *Hub {
	if buffer <= 0 {
		buffer = 64
	}
	return &Hub{subs: make(map[*hubSub]struct{}), buffer: buffer}
}

// Publish fans out one event without blocking. A full subscriber is dropped.
func (h *Hub) Publish(ev Event) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return
	}
	for sub := range h.subs {
		select {
		case sub.ch <- ev:
		default:
			delete(h.subs, sub)
			close(sub.ch)
		}
	}
}

// Subscribe registers a bounded channel and an idempotent unsubscribe.
func (h *Hub) Subscribe(ctx context.Context) (<-chan Event, func(), error) {
	if h == nil {
		return nil, nil, errHubClosed
	}
	if ctx != nil && ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, nil, errHubClosed
	}
	sub := &hubSub{ch: make(chan Event, h.buffer)}
	h.subs[sub] = struct{}{}
	var once sync.Once
	return sub.ch, func() {
		once.Do(func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			if _, ok := h.subs[sub]; ok {
				delete(h.subs, sub)
				close(sub.ch)
			}
		})
	}, nil
}

// Close closes every subscription and rejects new ones. Idempotent.
func (h *Hub) Close() error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil
	}
	h.closed = true
	for sub := range h.subs {
		delete(h.subs, sub)
		close(sub.ch)
	}
	return nil
}
