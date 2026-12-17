package giggy

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
)

func drainAudio(stream ports.SpeechStream) <-chan struct{} {
	done := make(chan struct{})
	go func() {
		for range stream.Audio() {
		}
		close(done)
	}()
	return done
}

func TestRealtimeDialPathQueryAndAuth(t *testing.T) {
	a, c := newRealtimeServer(t, defaultScript)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{Voice: "voice_override"})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	drained := drainAudio(stream)
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-drained

	xiKey, authorization, path, outputFormat, inactivity := c.requestInfo()
	if xiKey != testAPIKey {
		t.Errorf("xi-api-key = %q, want the api key", xiKey)
	}
	if authorization != "" {
		t.Errorf("Authorization = %q, must not use Bearer on stream-input", authorization)
	}
	if path != "/v1/text-to-speech/voice_override/stream-input" {
		t.Errorf("path = %q", path)
	}
	if outputFormat != testOutputFormat {
		t.Errorf("output_format = %q, want %q", outputFormat, testOutputFormat)
	}
	if inactivity != testInactivityLimit {
		t.Errorf("inactivity_timeout = %q, want %q", inactivity, testInactivityLimit)
	}
}

func TestRealtimeDefaultVoice(t *testing.T) {
	a, c := newRealtimeServer(t, defaultScript)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	drained := drainAudio(stream)
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-drained
	_, _, path, _, _ := c.requestInfo()
	if path != "/v1/text-to-speech/"+testDefaultVoice+"/stream-input" {
		t.Errorf("path = %q, want the configured default voice", path)
	}
}

func TestRealtimeFirstMessageCarriesSettingsAndMergedText(t *testing.T) {
	a, c := newRealtimeServer(t, defaultScript)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	if err := stream.FeedText(context.Background(), "Guten "); err != nil {
		t.Fatalf("FeedText: %v", err)
	}
	if err := stream.FeedText(context.Background(), "Tag."); err != nil {
		t.Fatalf("FeedText: %v", err)
	}
	drained := drainAudio(stream)
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-drained

	msgs := c.clientMessages()
	if len(msgs) != 3 {
		t.Fatalf("client messages = %d, want 3: %v", len(msgs), msgs)
	}
	if msgs[0]["text"] != "Guten " {
		t.Errorf("first text = %v, want Guten ", msgs[0]["text"])
	}
	settings, ok := msgs[0]["voice_settings"].(map[string]any)
	if !ok {
		t.Fatalf("first message voice_settings = %v, want an object", msgs[0]["voice_settings"])
	}
	if settings["speed"] != float64(1) {
		t.Errorf("voice_settings.speed = %v, want 1", settings["speed"])
	}
	if msgs[1]["text"] != "Tag." {
		t.Errorf("second text = %v, want Tag.", msgs[1]["text"])
	}
	if _, ok := msgs[1]["voice_settings"]; ok {
		t.Error("settings must only ride on the first message")
	}
	if msgs[2]["text"] != "" {
		t.Errorf("terminal text = %v, want empty", msgs[2]["text"])
	}
	if _, ok := msgs[2]["voice_settings"]; ok {
		t.Error("terminal frame must not repeat settings")
	}
	if !c.finalSeen() {
		t.Error("terminal text frame not seen")
	}
}

func TestRealtimeEmptyInputSendsSettingsOnlyFirstFrame(t *testing.T) {
	a, c := newRealtimeServer(t, defaultScript)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	drained := drainAudio(stream)
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-drained

	msgs := c.clientMessages()
	if len(msgs) != 1 {
		t.Fatalf("client messages = %d, want 1 (settings + final), got %v", len(msgs), msgs)
	}
	if msgs[0]["text"] != "" {
		t.Errorf("text = %v, want empty", msgs[0]["text"])
	}
	settings, ok := msgs[0]["voice_settings"].(map[string]any)
	if !ok || settings["speed"] != float64(1) {
		t.Errorf("voice_settings = %v, want speech speed 1", msgs[0]["voice_settings"])
	}
}

func TestRealtimeFullFlow(t *testing.T) {
	a, c := newRealtimeServer(t, defaultScript)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	if err := stream.FeedText(context.Background(), "Guten "); err != nil {
		t.Fatalf("FeedText: %v", err)
	}
	if err := stream.FeedText(context.Background(), "Tag."); err != nil {
		t.Fatalf("FeedText: %v", err)
	}

	audioDone := make(chan [][]byte, 1)
	go func() {
		var frames [][]byte
		for chunk := range stream.Audio() {
			frames = append(frames, chunk.Data)
		}
		audioDone <- frames
	}()
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	frames := <-audioDone
	if len(frames) == 0 {
		t.Fatal("no canonical frames produced")
	}
	for i, f := range frames {
		if len(f) != domain.FrameBytes {
			t.Fatalf("frame %d = %d bytes, want %d", i, len(f), domain.FrameBytes)
		}
	}
	if !c.finalSeen() {
		t.Error("terminal input frame not sent")
	}
}

func TestRealtimeSplitDeltasMatchReference(t *testing.T) {
	// Two split base64 deltas must produce the same canonical output as one conversion of
	// the combined int16 samples.
	a, _ := newRealtimeServer(t, defaultScript)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	_ = stream.FeedText(context.Background(), "x")

	var frames []byte
	done := make(chan struct{})
	go func() {
		for chunk := range stream.Audio() {
			frames = append(frames, chunk.Data...)
		}
		close(done)
	}()
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-done

	audio := sineInt16(480, 440)
	samples, err := decodeInt16LE(int16SamplesBytes(audio))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	r := newResampler()
	ref := append(r.feed(samples), r.finish()...)
	want := int16LE(ref)

	if len(want) != len(frames) {
		t.Fatalf("canonical bytes = %d, reference = %d", len(frames), len(want))
	}
	for i := range want {
		if frames[i] != want[i] {
			t.Fatalf("byte %d = %d, reference %d", i, frames[i], want[i])
		}
	}
}

func TestRealtimeOutputIsPCM16LE(t *testing.T) {
	// Feed 0x4000 int16 (+0.5) constant samples: the output must reflect PCM16 decoding,
	// not a float32 interpretation of the same bytes.
	script := func(t *testing.T, conn *websocket.Conn, c *ttsCapture) {
		t.Helper()
		if !collectTextFrames(t, conn, c) {
			return
		}
		constant := make([]int16, 480)
		for i := range constant {
			constant[i] = 0x4000
		}
		wsWrite(t, conn, map[string]any{
			"audio":   base64.StdEncoding.EncodeToString(int16SamplesBytes(constant)),
			"segment": 0,
		})
		wsWrite(t, conn, map[string]any{"isFinal": true})
	}
	a, _ := newRealtimeServer(t, script)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	_ = stream.FeedText(context.Background(), "hi")
	var all []byte
	done := make(chan struct{})
	go func() {
		for chunk := range stream.Audio() {
			all = append(all, chunk.Data...)
		}
		close(done)
	}()
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-done
	if len(all) != 640 {
		t.Fatalf("output bytes = %d, want 640", len(all))
	}
	first := int16(binary.LittleEndian.Uint16(all[:2]))
	if first <= 0 {
		t.Errorf("first sample = %d, want positive (+0.5 input)", first)
	}
}

func TestRealtimeFeedTextValidation(t *testing.T) {
	a, _ := newRealtimeServer(t, defaultScript)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	if err := stream.FeedText(context.Background(), ""); err != nil {
		t.Errorf("empty text should be a no-op, got %v", err)
	}
	if err := stream.FeedText(context.Background(), string([]byte{0xff, 0xfe})); err == nil {
		t.Error("invalid UTF-8 must error")
	}
	if err := stream.FeedText(context.Background(), strings.Repeat("a", maxTextDelta+1)); err == nil {
		t.Error("oversized delta must error")
	}
	if err := stream.FeedText(context.Background(), strings.Repeat("a", maxTotalText)); err != nil {
		t.Errorf("text up to the buffer cap must be accepted: %v", err)
	}
	if err := stream.FeedText(context.Background(), "x"); err == nil {
		t.Error("text beyond Giggy's 8000-character buffer must error")
	}
	drained := drainAudio(stream)
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-drained
}

func TestRealtimeFeedTextAfterClose(t *testing.T) {
	a, _ := newRealtimeServer(t, defaultScript)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	drained := drainAudio(stream)
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-drained
	if err := stream.FeedText(context.Background(), "late"); !errors.Is(err, ErrStreamClosed) {
		t.Errorf("FeedText after close = %v, want ErrStreamClosed", err)
	}
	if err := stream.Close(context.Background()); err != nil {
		t.Errorf("second Close = %v, want nil", err)
	}
}

func TestRealtimeProviderError(t *testing.T) {
	script := func(t *testing.T, conn *websocket.Conn, c *ttsCapture) {
		t.Helper()
		if !collectTextFrames(t, conn, c) {
			return
		}
		wsWrite(t, conn, map[string]any{"error": map[string]any{"code": "invalid_message", "message": "sensitive"}})
		_ = conn.CloseNow()
	}
	a, _ := newRealtimeServer(t, script)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	_ = stream.FeedText(context.Background(), "hi")
	drained := drainAudio(stream)
	err = stream.Close(context.Background())
	<-drained
	var pe *ProtocolError
	if !errors.As(err, &pe) || pe.Code != "invalid_message" {
		t.Errorf("Close = %v, want ProtocolError invalid_message", err)
	}
	if strings.Contains(err.Error(), "sensitive") {
		t.Error("provider message text must not be retained")
	}
}

func TestRealtimeMalformedAudioDelta(t *testing.T) {
	cases := map[string]string{
		"bad base64": "not-base64!!!",
		"odd length": base64.StdEncoding.EncodeToString([]byte{1, 2, 3}),
	}
	for name, payload := range cases {
		t.Run(name, func(t *testing.T) {
			script := func(t *testing.T, conn *websocket.Conn, c *ttsCapture) {
				t.Helper()
				if !collectTextFrames(t, conn, c) {
					return
				}
				wsWrite(t, conn, map[string]any{"audio": payload, "segment": 0})
			}
			a, _ := newRealtimeServer(t, script)
			stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
			if err != nil {
				t.Fatalf("Speak: %v", err)
			}
			_ = stream.FeedText(context.Background(), "hi")
			drained := drainAudio(stream)
			err = stream.Close(context.Background())
			<-drained
			var pe *ProtocolError
			if !errors.As(err, &pe) {
				t.Errorf("Close = %v, want ProtocolError", err)
			}
		})
	}
}

func TestRealtimeIsFinalMissing(t *testing.T) {
	script := func(t *testing.T, conn *websocket.Conn, c *ttsCapture) {
		t.Helper()
		if !collectTextFrames(t, conn, c) {
			return
		}
		wsWrite(t, conn, map[string]any{
			"audio":   base64.StdEncoding.EncodeToString(int16SamplesBytes(sineInt16(480, 440))),
			"segment": 0,
		})
		_ = conn.Close(websocket.StatusNormalClosure, "")
	}
	a, _ := newRealtimeServer(t, script)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	_ = stream.FeedText(context.Background(), "hi")
	drained := drainAudio(stream)
	err = stream.Close(context.Background())
	<-drained
	var pe *ProtocolError
	if !errors.As(err, &pe) {
		t.Errorf("Close = %v, want ProtocolError (isFinal missing)", err)
	}
}

func TestRealtimeUnknownFrameIgnored(t *testing.T) {
	script := func(t *testing.T, conn *websocket.Conn, c *ttsCapture) {
		t.Helper()
		if !collectTextFrames(t, conn, c) {
			return
		}
		wsWrite(t, conn, map[string]any{"type": "cancelled"})
		wsWrite(t, conn, map[string]any{
			"audio":   base64.StdEncoding.EncodeToString(int16SamplesBytes(sineInt16(480, 440))),
			"segment": 0,
		})
		wsWrite(t, conn, map[string]any{"isFinal": true})
	}
	a, _ := newRealtimeServer(t, script)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	_ = stream.FeedText(context.Background(), "hi")
	var frames int
	drained := make(chan struct{})
	go func() {
		for chunk := range stream.Audio() {
			frames += len(chunk.Data)
		}
		close(drained)
	}()
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-drained
	if frames == 0 || frames%domain.FrameBytes != 0 {
		t.Fatalf("canonical audio = %d bytes, want a positive multiple of %d", frames, domain.FrameBytes)
	}
}

func TestRealtimeDialFailureSurfacesError(t *testing.T) {
	// A dial failure must surface as an error, never silently fall back to another path.
	a, err := New(Config{
		APIKey:     "k",
		BaseURL:    "http://127.0.0.1:1", // unroutable loopback port
		HTTPClient: newDefaultHTTPClient(),
		Logger:     testLogger(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if _, err := a.Speak(context.Background(), ports.SpeakOptions{}); err == nil {
		t.Error("expected dial error")
	}
}

func TestRealtimeRefusedUpgradeDecodesAPIError(t *testing.T) {
	cases := map[string]struct {
		body      string
		code      string
		typ       string
		param     string
		temporary bool
	}{
		"native detail": {
			body:      `{"detail":{"code":"too_many_connections","message":"sensitive"}}`,
			code:      "too_many_connections",
			temporary: true,
		},
		"openai error": {
			body:      `{"error":{"type":"rate_limit","code":"too_many_connections","param":"voice","message":"sensitive"}}`,
			code:      "too_many_connections",
			typ:       "rate_limit",
			param:     "voice",
			temporary: true,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", "3")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(ts.Close)
			a := newTestAdapter(t, ts.URL)
			_, err := a.Speak(context.Background(), ports.SpeakOptions{})
			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("Speak = %v, want *APIError", err)
			}
			if apiErr.StatusCode != http.StatusTooManyRequests || apiErr.Code != tc.code {
				t.Errorf("APIError = %+v, want 429 code %q", apiErr, tc.code)
			}
			if apiErr.Type != tc.typ || apiErr.Param != tc.param {
				t.Errorf("APIError type/param = %q/%q, want %q/%q", apiErr.Type, apiErr.Param, tc.typ, tc.param)
			}
			if apiErr.Temporary() != tc.temporary {
				t.Errorf("Temporary() = %v, want %v", apiErr.Temporary(), tc.temporary)
			}
			if apiErr.RetryDelay() != 3*time.Second {
				t.Errorf("RetryDelay() = %v, want 3s", apiErr.RetryDelay())
			}
			if strings.Contains(err.Error(), "sensitive") {
				t.Error("provider message text must not be retained")
			}
		})
	}
}

func TestRealtimeCloseContextDeadline(t *testing.T) {
	script := func(t *testing.T, conn *websocket.Conn, c *ttsCapture) {
		t.Helper()
		if !collectTextFrames(t, conn, c) {
			return
		}
		<-conn.CloseRead(context.Background()).Done()
	}
	a, _ := newRealtimeServer(t, script)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	_ = stream.FeedText(context.Background(), "hi")
	drained := drainAudio(stream)

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	err = stream.Close(ctx)
	<-drained
	if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		t.Fatalf("Close = %v, want context deadline/canceled", err)
	}
}

var _ ports.SpeechStream = (*realtimeStream)(nil)
