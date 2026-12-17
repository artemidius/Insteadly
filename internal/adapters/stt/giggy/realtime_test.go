package giggy

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

// realtimeCapture records the fake server's view of the upgrade, the start frame, and
// the binary audio stream.
type realtimeCapture struct {
	mu            sync.Mutex
	xiKey         string
	authorization string
	path          string
	rawQuery      string
	start         map[string]any
	audio         [][]byte
	stopCount     int
}

func (c *realtimeCapture) setStart(m map[string]any) {
	c.mu.Lock()
	c.start = m
	c.mu.Unlock()
}

func (c *realtimeCapture) addAudio(data []byte) {
	c.mu.Lock()
	c.audio = append(c.audio, append([]byte(nil), data...))
	c.mu.Unlock()
}

func (c *realtimeCapture) incStop() {
	c.mu.Lock()
	c.stopCount++
	c.mu.Unlock()
}

func (c *realtimeCapture) requestInfo() (xiKey, authorization, path, rawQuery string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.xiKey, c.authorization, c.path, c.rawQuery
}

func (c *realtimeCapture) startMessage() map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.start
}

func (c *realtimeCapture) audioData() [][]byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([][]byte, len(c.audio))
	copy(out, c.audio)
	return out
}

func (c *realtimeCapture) stops() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.stopCount
}

func newRealtimeServer(t *testing.T, script func(t *testing.T, conn *websocket.Conn, c *realtimeCapture)) (*Adapter, *realtimeCapture) {
	t.Helper()
	c := &realtimeCapture{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.xiKey = r.Header.Get("xi-api-key")
		c.authorization = r.Header.Get("Authorization")
		c.path = r.URL.Path
		c.rawQuery = r.URL.RawQuery
		c.mu.Unlock()
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			t.Errorf("accept: %v", err)
			return
		}
		t.Cleanup(func() { _ = conn.CloseNow() })
		script(t, conn, c)
	}))
	t.Cleanup(ts.Close)
	return newTestAdapter(t, ts.URL), c
}

// wsWrite is best-effort: a script may still be writing when the adapter closes its socket
// (for example after rejecting a handshake), and that close race is not a test failure.
func wsWrite(t *testing.T, conn *websocket.Conn, v any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = wsjson.Write(ctx, conn, v)
}

func wsReadMap(t *testing.T, conn *websocket.Conn) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var m map[string]any
	if err := wsjson.Read(ctx, conn, &m); err != nil {
		return nil
	}
	return m
}

func wsReadMessage(conn *websocket.Conn) (websocket.MessageType, []byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return conn.Read(ctx)
}

// waitForSocketClose drains client messages until the client closes its side. It must not
// use CloseRead: that closes with a policy violation as soon as a data message arrives.
func waitForSocketClose(conn *websocket.Conn) {
	for {
		if _, _, err := conn.Read(context.Background()); err != nil {
			return
		}
	}
}

func readStart(t *testing.T, conn *websocket.Conn, c *realtimeCapture) map[string]any {
	t.Helper()
	start := wsReadMap(t, conn)
	if start != nil {
		if start["type"] != "start" {
			t.Errorf("first client message type = %v, want start", start["type"])
		}
		c.setStart(start)
	}
	return start
}

// defaultScript consumes start, completes the handshake, collects binary audio, sends a
// cumulative preview for the first two frames, then answers stop with input_complete and a
// final transcription.
func defaultScript(t *testing.T, conn *websocket.Conn, c *realtimeCapture) {
	t.Helper()
	if readStart(t, conn, c) == nil {
		return
	}
	wsWrite(t, conn, map[string]any{
		"type":            "generation_created",
		"generation_uuid": testGenerationUUID,
	})
	wsWrite(t, conn, map[string]any{
		"type":            "generation_updated",
		"status":          "queued",
		"generation_uuid": testGenerationUUID,
	})
	wsWrite(t, conn, map[string]any{
		"type":            "generation_updated",
		"status":          "processing",
		"generation_uuid": testGenerationUUID,
	})
	wsWrite(t, conn, map[string]any{
		"type":            "ready",
		"generation_uuid": testGenerationUUID,
		"attempt":         1,
		"sampleRateHz":    16000,
	})

	frames := 0
	seq := 0
	for {
		typ, data, err := wsReadMessage(conn)
		if err != nil {
			return
		}
		if typ == websocket.MessageText {
			var m map[string]any
			if json.Unmarshal(data, &m) != nil {
				return
			}
			if m["type"] == "stop" {
				c.incStop()
				wsWrite(t, conn, map[string]any{
					"type":            "input_complete",
					"generation_uuid": testGenerationUUID,
					"sequence":        frames,
				})
				wsWrite(t, conn, map[string]any{
					"type":            "transcription",
					"generation_uuid": testGenerationUUID,
					"attempt":         1,
					"sequence":        seq,
					"is_final":        true,
					"replace":         true,
					"alternatives":    []map[string]any{{"transcript": "Guten Tag."}},
				})
				return
			}
			continue
		}
		c.addAudio(data)
		frames++
		switch frames {
		case 1:
			wsWrite(t, conn, map[string]any{
				"type":            "transcription",
				"generation_uuid": testGenerationUUID,
				"attempt":         1,
				"sequence":        seq,
				"is_final":        false,
				"replace":         true,
				"alternatives":    []map[string]any{{"transcript": "Guten"}},
			})
			seq++
		case 2:
			wsWrite(t, conn, map[string]any{
				"type":            "transcription",
				"generation_uuid": testGenerationUUID,
				"attempt":         1,
				"sequence":        seq,
				"is_final":        false,
				"replace":         true,
				"alternatives":    []map[string]any{{"transcript": "Guten Tag."}},
			})
			seq++
		}
	}
}

func drainResults(stream ports.TranscriptionStream) <-chan []ports.TranscriptionEvent {
	done := make(chan []ports.TranscriptionEvent, 1)
	go func() {
		var events []ports.TranscriptionEvent
		for ev := range stream.Results() {
			events = append(events, ev)
		}
		done <- events
	}()
	return done
}

func waitResults(t *testing.T, stream ports.TranscriptionStream) []ports.TranscriptionEvent {
	t.Helper()
	select {
	case events := <-drainResults(stream):
		return events
	case <-time.After(3 * time.Second):
		t.Fatal("results channel did not close")
		return nil
	}
}

func TestRealtimeDialPathQueryAndAuth(t *testing.T) {
	a, c := newRealtimeServer(t, defaultScript)
	stream, err := a.TranscribeStream(context.Background(), ports.StreamOptions{
		Language: "de-AT",
		Hints:    []string{"Ordination Dr. Muster", "Hietzing"},
	})
	if err != nil {
		t.Fatalf("TranscribeStream: %v", err)
	}
	results := drainResults(stream)
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-results

	xiKey, authorization, path, rawQuery := c.requestInfo()
	if xiKey != testAPIKey {
		t.Errorf("xi-api-key = %q, want the api key", xiKey)
	}
	if authorization != "" {
		t.Errorf("Authorization = %q, must not use Bearer", authorization)
	}
	if path != "/v1/audio/transcriptions" {
		t.Errorf("path = %q", path)
	}
	if rawQuery != "" {
		t.Errorf("query = %q, want none", rawQuery)
	}

	start := c.startMessage()
	if start == nil {
		t.Fatal("start message not received")
	}
	if start["type"] != "start" {
		t.Errorf("type = %v, want start", start["type"])
	}
	if start["format"] != "raw" || start["encoding"] != "LINEAR16" {
		t.Errorf("format/encoding = %v/%v", start["format"], start["encoding"])
	}
	if start["sampleRateHz"] != float64(16000) {
		t.Errorf("sampleRateHz = %v, want 16000", start["sampleRateHz"])
	}
	if start["interimResults"] != true {
		t.Errorf("interimResults = %v, want true", start["interimResults"])
	}
	if start["language"] != "de" {
		t.Errorf("language = %v, want de", start["language"])
	}
	options, ok := start["options"].(map[string]any)
	if !ok || options["endpointing"] != "external" {
		t.Errorf("options = %v, want endpointing=external", start["options"])
	}
	if _, ok := start["hints"]; ok {
		t.Error("hints must not be sent")
	}
	if _, ok := start["context_bias"]; ok {
		t.Error("context_bias must not be sent")
	}
}

func TestRealtimeStartOmitsLanguageWhenUnset(t *testing.T) {
	a, c := newRealtimeServer(t, defaultScript)
	stream, err := a.TranscribeStream(context.Background(), ports.StreamOptions{})
	if err != nil {
		t.Fatalf("TranscribeStream: %v", err)
	}
	results := drainResults(stream)
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-results
	start := c.startMessage()
	if _, ok := start["language"]; ok {
		t.Errorf("language must be omitted, got %v", start["language"])
	}
}

func TestRealtimeFullFlow(t *testing.T) {
	a, c := newRealtimeServer(t, defaultScript)
	stream, err := a.TranscribeStream(context.Background(), ports.StreamOptions{})
	if err != nil {
		t.Fatalf("TranscribeStream: %v", err)
	}

	chunks := [][]byte{make([]byte, 640), make([]byte, 640)}
	for i := range chunks {
		for j := range chunks[i] {
			chunks[i][j] = byte(i*100 + j)
		}
	}
	for _, ch := range chunks {
		if err := stream.Feed(context.Background(), domain.AudioChunk{Data: ch}); err != nil {
			t.Fatalf("Feed: %v", err)
		}
	}

	results := drainResults(stream)
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	events := <-results

	if len(events) < 3 {
		t.Fatalf("events = %d, want at least 3", len(events))
	}
	if events[0].Text != "Guten" || events[0].Final {
		t.Errorf("first partial = %+v", events[0])
	}
	if events[1].Text != "Guten Tag." || events[1].Final {
		t.Errorf("second partial = %+v, want cumulative replacement", events[1])
	}
	finals := 0
	for _, ev := range events {
		if ev.Final {
			finals++
			if ev.Text != "Guten Tag." {
				t.Errorf("final text = %q", ev.Text)
			}
		}
	}
	if finals != 1 {
		t.Errorf("final events = %d, want exactly 1", finals)
	}

	audio := c.audioData()
	if len(audio) != len(chunks) {
		t.Fatalf("audio chunks = %d, want %d", len(audio), len(chunks))
	}
	for i := range chunks {
		if string(audio[i]) != string(chunks[i]) {
			t.Errorf("audio chunk %d not byte-identical", i)
		}
	}
	if c.stops() != 1 {
		t.Errorf("stop frames = %d, want 1", c.stops())
	}
}

func TestRealtimeHandshakeOrdering(t *testing.T) {
	created := map[string]any{"type": "generation_created", "generation_uuid": testGenerationUUID}
	ready := map[string]any{
		"type": "ready", "generation_uuid": testGenerationUUID, "attempt": 1, "sampleRateHz": 16000,
	}
	cases := map[string][]map[string]any{
		"ready before created": {ready},
		"created then transcription": {
			created,
			map[string]any{"type": "transcription", "transcript": "x"},
		},
		"generation_updated uuid mismatch": {
			created,
			map[string]any{"type": "generation_updated", "generation_uuid": "other", "status": "queued"},
			ready,
		},
		"missing generation uuid": {
			map[string]any{"type": "generation_created"},
			ready,
		},
		"ready uuid mismatch": {
			created,
			map[string]any{"type": "ready", "generation_uuid": "other", "attempt": 1, "sampleRateHz": 16000},
		},
		"unexpected sample rate": {
			created,
			map[string]any{"type": "ready", "generation_uuid": testGenerationUUID, "attempt": 1, "sampleRateHz": 8000},
		},
	}
	for name, events := range cases {
		t.Run(name, func(t *testing.T) {
			a, _ := newRealtimeServer(t, func(t *testing.T, conn *websocket.Conn, c *realtimeCapture) {
				if readStart(t, conn, c) == nil {
					return
				}
				for _, ev := range events {
					wsWrite(t, conn, ev)
				}
				waitForSocketClose(conn)
			})
			if _, err := a.TranscribeStream(context.Background(), ports.StreamOptions{}); err == nil {
				t.Fatal("expected handshake error")
			}
		})
	}
}

func TestRealtimeHandshakeToleratesGenerationUpdated(t *testing.T) {
	events := []map[string]any{
		{"type": "generation_created", "generation_uuid": testGenerationUUID},
		{"type": "generation_updated", "status": "queued", "generation_uuid": testGenerationUUID},
		{"type": "generation_updated", "status": "processing", "generation": map[string]any{
			"generation_uuid": testGenerationUUID,
		}},
		{"type": "ready", "generation_uuid": testGenerationUUID, "attempt": 1, "sampleRateHz": 16000},
	}
	a, _ := newRealtimeServer(t, func(t *testing.T, conn *websocket.Conn, c *realtimeCapture) {
		if readStart(t, conn, c) == nil {
			return
		}
		for _, ev := range events {
			wsWrite(t, conn, ev)
		}
		for {
			typ, data, err := wsReadMessage(conn)
			if err != nil {
				return
			}
			if typ != websocket.MessageText {
				continue
			}
			var m map[string]any
			if json.Unmarshal(data, &m) != nil {
				return
			}
			if m["type"] == "stop" {
				wsWrite(t, conn, map[string]any{
					"type":            "input_complete",
					"generation_uuid": testGenerationUUID,
					"sequence":        0,
				})
				wsWrite(t, conn, map[string]any{
					"type":            "transcription",
					"generation_uuid": testGenerationUUID,
					"attempt":         1,
					"sequence":        0,
					"is_final":        true,
					"replace":         true,
					"alternatives":    []map[string]any{{"transcript": "Guten Tag."}},
				})
				return
			}
		}
	})
	stream, err := a.TranscribeStream(context.Background(), ports.StreamOptions{})
	if err != nil {
		t.Fatalf("TranscribeStream: %v", err)
	}
	results := drainResults(stream)
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	eventsOut := <-results
	if len(eventsOut) == 0 {
		t.Fatal("no transcript events")
	}
	last := eventsOut[len(eventsOut)-1]
	if !last.Final || last.Text != "Guten Tag." {
		t.Fatalf("last event = %+v, want final %q", last, "Guten Tag.")
	}
}

func TestRealtimeNon101Handshake(t *testing.T) {
	cases := []struct {
		name      string
		body      string
		wantType  string
		wantCode  string
		wantParam string
	}{
		{
			name:     "native detail shape",
			body:     `{"detail":{"type":"auth_error","code":"invalid_api_key","message":"keep-out"}}`,
			wantType: "auth_error",
			wantCode: "invalid_api_key",
		},
		{
			name:      "openai-compatible shape",
			body:      `{"error":{"message":"keep-out","type":"invalid_request_error","param":"model","code":"bad"}}`,
			wantType:  "invalid_request_error",
			wantCode:  "bad",
			wantParam: "model",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(ts.Close)
			a := newTestAdapter(t, ts.URL)
			_, err := a.TranscribeStream(context.Background(), ports.StreamOptions{})
			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("err = %T %v, want *APIError", err, err)
			}
			if apiErr.StatusCode != http.StatusUnauthorized {
				t.Errorf("status = %d", apiErr.StatusCode)
			}
			if apiErr.Type != tc.wantType || apiErr.Code != tc.wantCode || apiErr.Param != tc.wantParam {
				t.Errorf("apiErr = %+v", apiErr)
			}
			if err.Error() == "" || strings.Contains(err.Error(), "keep-out") {
				t.Errorf("error must not retain the provider message: %v", err)
			}
		})
	}
}

func TestRealtimeFinalBeforeInputComplete(t *testing.T) {
	script := func(t *testing.T, conn *websocket.Conn, c *realtimeCapture) {
		if readStart(t, conn, c) == nil {
			return
		}
		wsWrite(t, conn, map[string]any{"type": "generation_created", "generation_uuid": testGenerationUUID})
		wsWrite(t, conn, map[string]any{"type": "ready", "generation_uuid": testGenerationUUID, "attempt": 1, "sampleRateHz": 16000})
		for {
			typ, data, err := wsReadMessage(conn)
			if err != nil {
				return
			}
			if typ != websocket.MessageText {
				continue
			}
			var m map[string]any
			if json.Unmarshal(data, &m) != nil {
				return
			}
			if m["type"] == "stop" {
				wsWrite(t, conn, map[string]any{
					"type": "transcription", "generation_uuid": testGenerationUUID, "attempt": 1,
					"sequence": 0, "is_final": true, "replace": true,
					"alternatives": []map[string]any{{"transcript": "too early"}},
				})
				waitForSocketClose(conn)
				return
			}
		}
	}
	a, _ := newRealtimeServer(t, script)
	stream, err := a.TranscribeStream(context.Background(), ports.StreamOptions{})
	if err != nil {
		t.Fatalf("TranscribeStream: %v", err)
	}
	results := drainResults(stream)
	err = stream.Close(context.Background())
	assertProtocolError(t, err, "final before input_complete")
	events := <-results
	for _, ev := range events {
		if ev.Final {
			t.Errorf("final must not be published: %+v", ev)
		}
	}
}

func TestRealtimeCloseWithoutFinal(t *testing.T) {
	script := func(t *testing.T, conn *websocket.Conn, c *realtimeCapture) {
		if readStart(t, conn, c) == nil {
			return
		}
		wsWrite(t, conn, map[string]any{"type": "generation_created", "generation_uuid": testGenerationUUID})
		wsWrite(t, conn, map[string]any{"type": "ready", "generation_uuid": testGenerationUUID, "attempt": 1, "sampleRateHz": 16000})
		for {
			typ, data, err := wsReadMessage(conn)
			if err != nil {
				return
			}
			if typ != websocket.MessageText {
				continue
			}
			var m map[string]any
			if json.Unmarshal(data, &m) != nil {
				return
			}
			if m["type"] == "stop" {
				wsWrite(t, conn, map[string]any{
					"type": "input_complete", "generation_uuid": testGenerationUUID, "sequence": 0,
				})
				_ = conn.Close(websocket.StatusNormalClosure, "")
				return
			}
		}
	}
	a, _ := newRealtimeServer(t, script)
	stream, err := a.TranscribeStream(context.Background(), ports.StreamOptions{})
	if err != nil {
		t.Fatalf("TranscribeStream: %v", err)
	}
	results := drainResults(stream)
	err = stream.Close(context.Background())
	assertProtocolError(t, err, "final transcript missing")
	events := <-results
	for _, ev := range events {
		if ev.Final {
			t.Errorf("final must not be published: %+v", ev)
		}
	}
}

func assertProtocolError(t *testing.T, err error, code string) {
	t.Helper()
	var pe *ProtocolError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %T %v, want *ProtocolError", err, err)
	}
	if pe.Code != code {
		t.Errorf("protocol error code = %q, want %q", pe.Code, code)
	}
}

func TestRealtimeTranscriptionFences(t *testing.T) {
	cases := []struct {
		name  string
		code  string
		event []map[string]any
	}{
		{
			name: "generation uuid mismatch",
			code: "generation uuid mismatch",
			event: []map[string]any{{
				"type": "transcription", "generation_uuid": "other", "attempt": 1,
				"sequence": 0, "is_final": false, "replace": true,
				"alternatives": []map[string]any{{"transcript": "x"}},
			}},
		},
		{
			name: "attempt change",
			code: "attempt mismatch",
			event: []map[string]any{{
				"type": "transcription", "generation_uuid": testGenerationUUID, "attempt": 2,
				"sequence": 0, "is_final": false, "replace": true,
				"alternatives": []map[string]any{{"transcript": "x"}},
			}},
		},
		{
			name: "sequence regression",
			code: "sequence regression",
			event: []map[string]any{
				{
					"type": "transcription", "generation_uuid": testGenerationUUID, "attempt": 1,
					"sequence": 0, "is_final": false, "replace": true,
					"alternatives": []map[string]any{{"transcript": "one"}},
				},
				{
					"type": "transcription", "generation_uuid": testGenerationUUID, "attempt": 1,
					"sequence": 0, "is_final": false, "replace": true,
					"alternatives": []map[string]any{{"transcript": "two"}},
				},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newRealtimeServer(t, func(t *testing.T, conn *websocket.Conn, c *realtimeCapture) {
				if readStart(t, conn, c) == nil {
					return
				}
				wsWrite(t, conn, map[string]any{"type": "generation_created", "generation_uuid": testGenerationUUID})
				wsWrite(t, conn, map[string]any{"type": "ready", "generation_uuid": testGenerationUUID, "attempt": 1, "sampleRateHz": 16000})
				for _, ev := range tc.event {
					wsWrite(t, conn, ev)
				}
				waitForSocketClose(conn)
			})
			stream, err := a.TranscribeStream(context.Background(), ports.StreamOptions{})
			if err != nil {
				t.Fatalf("TranscribeStream: %v", err)
			}
			_ = waitResults(t, stream)
			err = stream.Close(context.Background())
			assertProtocolError(t, err, tc.code)
		})
	}
}

func TestRealtimeErrorEvents(t *testing.T) {
	cases := []struct {
		name  string
		event map[string]any
		code  string
	}{
		{
			name:  "error object code",
			event: map[string]any{"type": "error", "error": map[string]any{"code": "boom", "message": "keep-out"}},
			code:  "boom",
		},
		{
			name:  "error top-level code",
			event: map[string]any{"type": "error", "code": "top_level", "message": "keep-out"},
			code:  "top_level",
		},
		{name: "credits low", event: map[string]any{"type": "credits_low"}, code: "credits_low"},
		{name: "credits exhausted", event: map[string]any{"type": "credits_exhausted"}, code: "credits_exhausted"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, _ := newRealtimeServer(t, func(t *testing.T, conn *websocket.Conn, c *realtimeCapture) {
				if readStart(t, conn, c) == nil {
					return
				}
				wsWrite(t, conn, map[string]any{"type": "generation_created", "generation_uuid": testGenerationUUID})
				wsWrite(t, conn, map[string]any{"type": "ready", "generation_uuid": testGenerationUUID, "attempt": 1, "sampleRateHz": 16000})
				wsWrite(t, conn, tc.event)
				waitForSocketClose(conn)
			})
			stream, err := a.TranscribeStream(context.Background(), ports.StreamOptions{})
			if err != nil {
				t.Fatalf("TranscribeStream: %v", err)
			}
			_ = waitResults(t, stream)
			err = stream.Close(context.Background())
			assertProtocolError(t, err, tc.code)
			if err != nil && strings.Contains(err.Error(), "keep-out") {
				t.Errorf("error must not retain provider message: %v", err)
			}
		})
	}
}

func TestRealtimeFeedValidation(t *testing.T) {
	a, _ := newRealtimeServer(t, defaultScript)
	stream, err := a.TranscribeStream(context.Background(), ports.StreamOptions{})
	if err != nil {
		t.Fatalf("TranscribeStream: %v", err)
	}
	t.Cleanup(func() { _ = stream.Close(context.Background()) })
	if err := stream.Feed(context.Background(), domain.AudioChunk{Data: nil}); err == nil {
		t.Error("empty chunk must error")
	}
	if err := stream.Feed(context.Background(), domain.AudioChunk{Data: make([]byte, 3)}); err == nil {
		t.Error("odd chunk must error")
	}
}

func TestRealtimeFeedAfterClose(t *testing.T) {
	a, _ := newRealtimeServer(t, defaultScript)
	stream, err := a.TranscribeStream(context.Background(), ports.StreamOptions{})
	if err != nil {
		t.Fatalf("TranscribeStream: %v", err)
	}
	results := drainResults(stream)
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-results
	if err := stream.Feed(context.Background(), domain.AudioChunk{Data: make([]byte, 640)}); !errors.Is(err, ErrStreamClosed) {
		t.Errorf("Feed after close = %v, want ErrStreamClosed", err)
	}
	if err := stream.Close(context.Background()); err != nil {
		t.Errorf("second Close = %v, want nil", err)
	}
}

func TestFeedDropOldest(t *testing.T) {
	// Construct a stream with a tiny queue and no writer to observe drop-oldest directly.
	s := &transcriptionStream{
		audioQ: make(chan []byte, 1),
		ctx:    context.Background(),
		log:    testLogger(),
	}
	ctx := context.Background()
	for i := 0; i < 3; i++ {
		data := []byte{byte(i), byte(i + 10)}
		if err := s.Feed(ctx, domain.AudioChunk{Data: data}); err != nil {
			t.Fatalf("Feed %d: %v", i, err)
		}
	}
	if got := s.dropped.Load(); got != 2 {
		t.Errorf("dropped = %d, want 2", got)
	}
	select {
	case data := <-s.audioQ:
		if string(data) != string([]byte{2, 12}) {
			t.Errorf("surviving chunk = %v, want {2,12}", data)
		}
	default:
		t.Fatal("queue is empty")
	}
}

func TestRealtimeDialFailureNoFallback(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := ts.URL
	ts.Close()
	a := newTestAdapter(t, url)
	if _, err := a.TranscribeStream(context.Background(), ports.StreamOptions{}); err == nil {
		t.Fatal("dial failure must surface")
	}
}

func TestRealtimeDropsUnknownFrames(t *testing.T) {
	script := func(t *testing.T, conn *websocket.Conn, c *realtimeCapture) {
		if readStart(t, conn, c) == nil {
			return
		}
		wsWrite(t, conn, map[string]any{"type": "generation_created", "generation_uuid": testGenerationUUID})
		wsWrite(t, conn, map[string]any{"type": "ready", "generation_uuid": testGenerationUUID, "attempt": 1, "sampleRateHz": 16000})
		wsWrite(t, conn, map[string]any{"type": "something_new", "opaque": "x"})
		for {
			typ, data, err := wsReadMessage(conn)
			if err != nil {
				return
			}
			if typ != websocket.MessageText {
				continue
			}
			var m map[string]any
			if json.Unmarshal(data, &m) != nil {
				return
			}
			if m["type"] == "stop" {
				wsWrite(t, conn, map[string]any{"type": "input_complete", "generation_uuid": testGenerationUUID, "sequence": 0})
				wsWrite(t, conn, map[string]any{
					"type": "transcription", "generation_uuid": testGenerationUUID, "attempt": 1,
					"sequence": 0, "is_final": true, "replace": true,
					"alternatives": []map[string]any{{"transcript": "ok"}},
				})
				return
			}
		}
	}
	a, _ := newRealtimeServer(t, script)
	stream, err := a.TranscribeStream(context.Background(), ports.StreamOptions{})
	if err != nil {
		t.Fatalf("TranscribeStream: %v", err)
	}
	results := drainResults(stream)
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	events := <-results
	if len(events) == 0 || !events[len(events)-1].Final || events[len(events)-1].Text != "ok" {
		t.Fatalf("events = %+v", events)
	}
}
