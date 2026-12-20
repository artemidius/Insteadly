// Package log is the no-network Stage 5A email sender. It records only a safe event and
// the internal idempotency key; it never logs or transmits the recipient, subject or
// body. The development Resend adapter is the real network sender; production
// notifications remain fail-closed behind the Stage 7E approval and 7A legal gates.
package log

import (
	"context"
	"io"
	"log/slog"

	"github.com/artemidius/insteadly/internal/core/ports"
)

// Sender implements ports.EmailSender without a provider.
type Sender struct {
	Logger *slog.Logger
}

func New(logger *slog.Logger) *Sender {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Sender{Logger: logger}
}

// Send logs only the internal idempotency key and returns a local pseudo provider ID.
func (s *Sender) Send(ctx context.Context, m ports.EmailMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	s.Logger.Info("notification email logged (no network)", "idempotency_key", m.IdempotencyKey)
	return "log:" + m.IdempotencyKey, nil
}
