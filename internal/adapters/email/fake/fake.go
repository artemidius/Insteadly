// Package fake is a test-only email sender. It never opens a network connection and is
// never selectable through configuration; composition roots use it only in tests. It
// deduplicates by idempotency key and keeps its sent messages in memory.
package fake

import (
	"context"
	"sync"

	"github.com/artemidius/insteadly/internal/core/ports"
)

// Sender records accepted messages in memory and honours the stable idempotency key.
type Sender struct {
	mu       sync.Mutex
	sent     map[string]ports.EmailMessage
	order    []string
	calls    int
	failures int
	err      error
}

func New() *Sender {
	return &Sender{sent: make(map[string]ports.EmailMessage)}
}

// SetFailure makes the next n Send calls return err. A negative n fails every call.
func (s *Sender) SetFailure(n int, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.failures = n
	s.err = err
}

// Calls reports how many Send calls were attempted.
func (s *Sender) Calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// Sent returns accepted messages in first-acceptance order. It is a copy.
func (s *Sender) Sent() []ports.EmailMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]ports.EmailMessage, 0, len(s.order))
	for _, key := range s.order {
		out = append(out, s.sent[key])
	}
	return out
}

// Send implements ports.EmailSender. A duplicate idempotency key returns the same
// provider message ID without recording a second message.
func (s *Sender) Send(ctx context.Context, m ports.EmailMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.failures != 0 && s.err != nil {
		if s.failures > 0 {
			s.failures--
		}
		return "", s.err
	}
	id := "fake:" + m.IdempotencyKey
	if _, ok := s.sent[m.IdempotencyKey]; ok {
		return id, nil
	}
	s.sent[m.IdempotencyKey] = m
	s.order = append(s.order, m.IdempotencyKey)
	return id, nil
}
