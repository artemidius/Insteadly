package fake

import (
	"context"
	"errors"
	"testing"

	"github.com/artemidius/insteadly/internal/core/ports"
)

func TestFakeSenderDedupesAndFailsDeterministically(t *testing.T) {
	sender := New()
	ctx := context.Background()
	msg := ports.EmailMessage{IdempotencyKey: "outbox-1", Recipient: "synthetic@example.test", Subject: "subject", Text: "body"}
	first, err := sender.Send(ctx, msg)
	if err != nil {
		t.Fatal(err)
	}
	second, err := sender.Send(ctx, msg)
	if err != nil || first != second {
		t.Fatalf("duplicate send = %q, %q, %v", first, second, err)
	}
	if len(sender.Sent()) != 1 || sender.Calls() != 2 {
		t.Fatalf("sent=%d calls=%d", len(sender.Sent()), sender.Calls())
	}
	sender.SetFailure(1, &ports.EmailDeliveryError{Class: "temporary"})
	if _, err := sender.Send(ctx, ports.EmailMessage{IdempotencyKey: "outbox-2"}); err == nil {
		t.Fatal("expected configured failure")
	}
	if _, err := sender.Send(ctx, ports.EmailMessage{IdempotencyKey: "outbox-2"}); err != nil {
		t.Fatalf("failure was not consumed: %v", err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := sender.Send(cancelled, ports.EmailMessage{IdempotencyKey: "outbox-3"}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel err = %v", err)
	}
}
