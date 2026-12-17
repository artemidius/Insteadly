//go:build live

package app_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	dialoguedeepseek "github.com/artemidius/insteadly/internal/adapters/dialogue/deepseek"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// TestLiveDeepSeek runs one short, sequential, idempotent smoke against the real DeepSeek
// API: chat → one capture_info tool call → tool result → finish_call outcome. It is
// excluded from normal builds and never runs in CI or make verify.
//
//	go test -tags live -count=1 -run '^TestLiveDeepSeek$' -v ./internal/app
//
// Required: LIVE_DEEPSEEK=1 and DEEPSEEK_API_KEY (read directly, never via app config).
// The key, prompts, transcripts, and raw arguments are never logged.
func TestLiveDeepSeek(t *testing.T) {
	if os.Getenv("LIVE_DEEPSEEK") != "1" {
		t.Skip("set LIVE_DEEPSEEK=1 to run the live DeepSeek smoke test")
	}
	key := os.Getenv("DEEPSEEK_API_KEY")
	if key == "" {
		t.Skip("DEEPSEEK_API_KEY is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	dlg, err := dialoguedeepseek.New(dialoguedeepseek.Config{APIKey: key})
	if err != nil {
		t.Fatalf("dialogue New: %v", err)
	}
	sess, err := dlg.NewSession(ctx, ports.SessionRequest{
		OrderID:       domain.NewOrderID(),
		Tools:         []domain.Tool{captureInfoLiveTool()},
		OutcomeSchema: liveOutcomeSchema(),
	})
	if err != nil {
		t.Fatalf("dialogue NewSession: %v", err)
	}

	turn, err := sess.SendUserTurn(ctx, "Bitte erfassen Sie den Grund des Anrufs. Der Grund lautet Kontrolle. Beenden Sie danach den Anruf mit dem Ergebnis abgebrochen, denn dies ist ein automatischer Test.")
	if err != nil {
		t.Fatalf("dialogue SendUserTurn: %v", err)
	}
	for range turn.TextChunks() {
		// drain streamed text; never log it
	}
	res, err := turn.Wait(ctx)
	if err != nil {
		t.Fatalf("dialogue Wait: %v", err)
	}
	if len(res.ToolCalls) != 1 || res.ToolCalls[0].Name != "capture_info" {
		t.Fatalf("dialogue produced %d tool calls (want exactly one capture_info; model refused/wrong call)", len(res.ToolCalls))
	}
	call := res.ToolCalls[0]
	if !json.Valid(call.Arguments) {
		t.Fatal("capture_info arguments are not valid JSON")
	}
	var capture struct {
		Field string `json:"field"`
		Value string `json:"value"`
	}
	if err := json.Unmarshal(call.Arguments, &capture); err != nil {
		t.Fatalf("capture_info arguments decode: %v", err)
	}
	if capture.Field != "reason" || capture.Value == "" {
		t.Fatalf("capture_info arguments field = %q, value is empty = %v", capture.Field, capture.Value == "")
	}

	turn, err = sess.SubmitToolResults(ctx, []ports.ToolResult{
		{ID: call.ID, Result: []byte(`{"ok":true,"field":"reason"}`)},
	})
	if err != nil {
		t.Fatalf("dialogue SubmitToolResults: %v", err)
	}
	for range turn.TextChunks() {
		// drain streamed text; never log it
	}
	res, err = turn.Wait(ctx)
	if err != nil {
		t.Fatalf("dialogue Wait after tool result: %v", err)
	}
	if res.Outcome == nil {
		t.Fatalf("dialogue returned %d tool call(s) but no finish_call outcome", len(res.ToolCalls))
	}
	if res.Outcome.Kind != domain.OutcomeAborted {
		t.Fatalf("dialogue outcome = %q, want aborted", res.Outcome.Kind)
	}
}

func captureInfoLiveTool() domain.Tool {
	return domain.Tool{
		Name:        "capture_info",
		Description: "Capture one user-authorized item of patient information.",
		Parameters:  []byte(`{"type":"object","additionalProperties":false,"properties":{"field":{"type":"string","enum":["full_name","phone","birth_date","insurance_number","reason","note"]},"value":{"type":"string","minLength":1,"maxLength":2048}},"required":["field","value"]}`),
	}
}

func liveOutcomeSchema() []byte {
	return []byte(`{"type":"object","additionalProperties":false,"properties":{"kind":{"type":"string","enum":["booked","callback_needed","failed","aborted"]},"detail":{"type":"string","minLength":1},"booked_slot":{"type":"object","additionalProperties":false,"properties":{"date_time":{"type":"string","format":"date-time"},"doctor":{"type":"string"},"practice":{"type":"string"}},"required":["date_time"]},"callback_at":{"type":"string","format":"date-time"},"fail_reason":{"type":"string","minLength":1}},"required":["kind","detail"]}`)
}
