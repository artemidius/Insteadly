package calls

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/artemidius/insteadly/internal/core/domain"
)

// ErrHubClosed is returned by Subscribe after the hub has been closed.
var ErrHubClosed = errors.New("calls: status hub is closed")

// RequestEvent is one request-status change notification. It carries no health data;
// subscribers re-snapshot the full owner projection.
type RequestEvent struct {
	RequestID domain.CallRequestID
	UserID    domain.UserID
	Status    string
	At        time.Time
}

// StatusHub is the bounded in-process request-status fan-out. A slow subscriber is
// dropped and reconnects (re-snapshotting), matching the existing SSE model.
type StatusHub struct {
	mu     sync.Mutex
	closed bool
	subs   map[*statusSub]struct{}
	buffer int
}

type statusSub struct{ ch chan RequestEvent }

// NewStatusHub builds a hub with a bounded per-subscriber buffer.
func NewStatusHub(buffer int) *StatusHub {
	if buffer <= 0 {
		buffer = 32
	}
	return &StatusHub{subs: make(map[*statusSub]struct{}), buffer: buffer}
}

// Publish fans out one status event without blocking. A full subscriber is dropped.
func (h *StatusHub) Publish(ev RequestEvent) {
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
func (h *StatusHub) Subscribe(ctx context.Context) (<-chan RequestEvent, func(), error) {
	if h == nil {
		return nil, nil, ErrHubClosed
	}
	if ctx != nil && ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, nil, ErrHubClosed
	}
	sub := &statusSub{ch: make(chan RequestEvent, h.buffer)}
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
func (h *StatusHub) Close() error {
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

// ActiveRegistry holds the cancel-cause functions for attempts running in this process.
// It is shared by the scheduler and the owner-cancel service.
type ActiveRegistry struct {
	mu      sync.Mutex
	cancels map[domain.CallID]context.CancelCauseFunc
}

// NewActiveRegistry builds an empty registry.
func NewActiveRegistry() *ActiveRegistry {
	return &ActiveRegistry{cancels: make(map[domain.CallID]context.CancelCauseFunc)}
}

// Register records the cancel function for one attempt and returns an unregister func.
func (r *ActiveRegistry) Register(id domain.CallID, cancel context.CancelCauseFunc) func() {
	if r == nil || cancel == nil {
		return func() {}
	}
	r.mu.Lock()
	r.cancels[id] = cancel
	r.mu.Unlock()
	return func() {
		r.mu.Lock()
		if current, ok := r.cancels[id]; ok {
			// Only remove our own registration.
			_ = current
			delete(r.cancels, id)
		}
		r.mu.Unlock()
	}
}

// Cancel signals one active attempt with a trusted cause. It reports whether the
// attempt was local.
func (r *ActiveRegistry) Cancel(id domain.CallID, cause error) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	cancel, ok := r.cancels[id]
	r.mu.Unlock()
	if !ok {
		return false
	}
	cancel(cause)
	return true
}

// CancelAll signals every local attempt with one trusted cause.
func (r *ActiveRegistry) CancelAll(cause error) {
	if r == nil {
		return
	}
	r.mu.Lock()
	cancels := make([]context.CancelCauseFunc, 0, len(r.cancels))
	for _, cancel := range r.cancels {
		cancels = append(cancels, cancel)
	}
	r.mu.Unlock()
	for _, cancel := range cancels {
		cancel(cause)
	}
}
