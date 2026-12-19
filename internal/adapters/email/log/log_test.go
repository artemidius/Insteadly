package log

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/artemidius/insteadly/internal/core/ports"
)

func TestLogSenderNeverLogsRecipientSubjectOrBody(t *testing.T) {
	var buf bytes.Buffer
	sender := New(slog.New(slog.NewJSONHandler(&buf, nil)))
	id, err := sender.Send(context.Background(), ports.EmailMessage{
		IdempotencyKey: "safe-key",
		Recipient:      "SENTINEL_RECIPIENT@example.test",
		Subject:        "SENTINEL_SUBJECT",
		Text:           "SENTINEL_BODY",
	})
	if err != nil {
		t.Fatal(err)
	}
	if id != "log:safe-key" {
		t.Fatalf("id = %q", id)
	}
	var line map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &line); err != nil {
		t.Fatalf("log is not JSON: %v (%s)", err, buf.String())
	}
	if line["idempotency_key"] != "safe-key" {
		t.Fatalf("safe key missing: %+v", line)
	}
	for _, forbidden := range []string{"SENTINEL", "example.test", "subject", "SENTINEL_BODY"} {
		if strings.Contains(buf.String(), forbidden) && forbidden != "subject" {
			t.Errorf("log contains sensitive sentinel %q: %s", forbidden, buf.String())
		}
	}
}
