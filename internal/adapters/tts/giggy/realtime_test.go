package giggy

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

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

func TestRealtimeRequestPathHeadersAndBody(t *testing.T) {
	a, c := newRealtimeServer(t, defaultScript)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{Voice: "voice_override"})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	if err := stream.FeedText(context.Background(), "Guten Tag."); err != nil {
		t.Fatalf("FeedText: %v", err)
	}
	drained := drainAudio(stream)
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-drained

	method, xiKey, authorization, path, rawQuery, contentType := c.requestInfo()
	if method != http.MethodPost {
		t.Errorf("method = %q, want POST", method)
	}
	if xiKey != testAPIKey {
		t.Errorf("xi-api-key = %q, want the api key", xiKey)
	}
	if authorization != "" {
		t.Errorf("Authorization = %q, must not use Bearer", authorization)
	}
	if path != "/v1/text-to-speech" {
		t.Errorf("path = %q, want /v1/text-to-speech", path)
	}
	if rawQuery != "" {
		t.Errorf("query = %q, want none", rawQuery)
	}
	if contentType != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", contentType)
	}

	bodies := c.bodiesJSON()
	if len(bodies) != 1 {
		t.Fatalf("requests = %d, want 1", len(bodies))
	}
	body := bodies[0]
	want := map[string]any{
		"text":          "Guten Tag.",
		"voice_id":      "voice_override",
		"mode":          "streaming",
		"output_format": "pcm_24000",
	}
	for k, v := range want {
		if body[k] != v {
			t.Errorf("body[%q] = %v, want %v", k, body[k], v)
		}
	}
	if len(body) != len(want) {
		t.Errorf("body fields = %v, want exactly %v", body, want)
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
	bodies := c.bodiesJSON()
	if len(bodies) != 1 {
		t.Fatalf("requests = %d, want 1", len(bodies))
	}
	if bodies[0]["voice_id"] != testDefaultVoice {
		t.Errorf("voice_id = %v, want the configured default %q", bodies[0]["voice_id"], testDefaultVoice)
	}
}

func TestRealtimeFeedTextConcatenatesIntoRequest(t *testing.T) {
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
	bodies := c.bodiesJSON()
	if len(bodies) != 1 {
		t.Fatalf("requests = %d, want 1", len(bodies))
	}
	if bodies[0]["text"] != "Guten Tag." {
		t.Errorf("text = %v, want the concatenated text", bodies[0]["text"])
	}
}

func TestRealtimeEmptyInputSendsEmptyText(t *testing.T) {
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
	bodies := c.bodiesJSON()
	if len(bodies) != 1 {
		t.Fatalf("requests = %d, want 1", len(bodies))
	}
	if bodies[0]["text"] != "" {
		t.Errorf("text = %v, want empty", bodies[0]["text"])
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
	if c.requestCount() != 1 {
		t.Errorf("requests = %d, want 1", c.requestCount())
	}
}

func TestRealtimeSplitFeedTextMatchesSingleFeedText(t *testing.T) {
	run := func(parts ...string) ([]byte, map[string]any) {
		t.Helper()
		a, c := newRealtimeServer(t, defaultScript)
		stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
		if err != nil {
			t.Fatalf("Speak: %v", err)
		}
		for _, part := range parts {
			if err := stream.FeedText(context.Background(), part); err != nil {
				t.Fatalf("FeedText(%q): %v", part, err)
			}
		}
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
		bodies := c.bodiesJSON()
		if len(bodies) != 1 {
			t.Fatalf("requests = %d, want 1", len(bodies))
		}
		return frames, bodies[0]
	}

	single, singleBody := run("Guten Tag.")
	split, splitBody := run("Guten ", "Tag.")
	if !bytes.Equal(single, split) {
		t.Fatal("split FeedText produced different canonical audio than one FeedText")
	}
	if singleBody["text"] != splitBody["text"] {
		t.Errorf("single text = %v, split text = %v", singleBody["text"], splitBody["text"])
	}

	// The body is streamed in multiple writes; the result must equal one conversion of the
	// complete PCM body.
	samples, err := decodeInt16LE(int16SamplesBytes(sineInt16(480, 440)))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	r := newResampler()
	want := int16LE(append(r.feed(samples), r.finish()...))
	if !bytes.Equal(single, want) {
		t.Fatalf("canonical bytes = %d, reference = %d", len(single), len(want))
	}
}

func TestRealtimeOutputIsPCM16LE(t *testing.T) {
	// Serve 0x4000 int16 (+0.5) constant samples: the output must reflect PCM16 decoding,
	// not a float32 interpretation of the same bytes.
	script := func(t *testing.T, w http.ResponseWriter, r *http.Request, c *ttsCapture) {
		t.Helper()
		w.Header().Set("Content-Type", "audio/pcm;rate=24000;channels=1;bits=16")
		constant := make([]int16, 480)
		for i := range constant {
			constant[i] = 0x4000
		}
		writeAudio(w, int16SamplesBytes(constant))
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
	if err := stream.FeedText(context.Background(), "late"); !errors.Is(err, ErrStreamClosed) {
		t.Errorf("FeedText after close = %v, want ErrStreamClosed", err)
	}
	if err := stream.Close(context.Background()); err != nil {
		t.Errorf("second Close = %v, want nil", err)
	}
	if c.requestCount() != 1 {
		t.Errorf("requests = %d, want 1", c.requestCount())
	}
}

func TestRealtimeNon2xxDecodesAPIError(t *testing.T) {
	cases := map[string]struct {
		status    int
		body      string
		code      string
		typ       string
		param     string
		temporary bool
	}{
		"native detail": {
			status:    http.StatusTooManyRequests,
			body:      `{"detail":{"code":"too_many_connections","message":"sensitive"}}`,
			code:      "too_many_connections",
			temporary: true,
		},
		"openai error": {
			status:    http.StatusServiceUnavailable,
			body:      `{"error":{"type":"rate_limit","code":"too_many_connections","param":"voice","message":"sensitive"}}`,
			code:      "too_many_connections",
			typ:       "rate_limit",
			param:     "voice",
			temporary: true,
		},
		"validation error": {
			status: http.StatusUnprocessableEntity,
			body:   `{"detail":{"code":"invalid_voice","message":"sensitive"}}`,
			code:   "invalid_voice",
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			script := func(t *testing.T, w http.ResponseWriter, r *http.Request, c *ttsCapture) {
				w.Header().Set("Retry-After", "3")
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}
			a, c := newRealtimeServer(t, script)
			stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
			if err != nil {
				t.Fatalf("Speak: %v", err)
			}
			_ = stream.FeedText(context.Background(), "hi")
			drained := drainAudio(stream)
			err = stream.Close(context.Background())
			<-drained
			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("Close = %v, want *APIError", err)
			}
			if apiErr.StatusCode != tc.status || apiErr.Code != tc.code {
				t.Errorf("APIError = %+v, want %d code %q", apiErr, tc.status, tc.code)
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
			if err := stream.FeedText(context.Background(), "more"); err == nil {
				t.Error("FeedText after provider error must fail")
			}
			if c.requestCount() != 1 {
				t.Errorf("requests = %d, want 1", c.requestCount())
			}
		})
	}
}

func TestRealtimeOddByteBodyIsProtocolError(t *testing.T) {
	script := func(t *testing.T, w http.ResponseWriter, r *http.Request, c *ttsCapture) {
		w.Header().Set("Content-Type", "audio/pcm;rate=24000;channels=1;bits=16")
		body := append(int16SamplesBytes(sineInt16(480, 440)), 7) // odd total length
		writeAudio(w, body)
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
}

// oddChunkReader returns at most chunk bytes per Read, splitting PCM16 samples across
// reads.
type oddChunkReader struct {
	data  []byte
	chunk int
}

func (r *oddChunkReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, io.EOF
	}
	n := r.chunk
	if n > len(r.data) {
		n = len(r.data)
	}
	if n > len(p) {
		n = len(p)
	}
	copy(p, r.data[:n])
	r.data = r.data[n:]
	return n, nil
}

func TestRealtimeStreamBodyReassemblesSampleAcrossReads(t *testing.T) {
	audio := int16SamplesBytes(sineInt16(480, 440))
	s := &realtimeStream{
		ctx:   context.Background(),
		audio: make(chan domain.AudioChunk, audioBufferSize),
		res:   newResampler(),
		fr:    &framer{},
	}
	var frames []byte
	got := make(chan struct{})
	go func() {
		for chunk := range s.audio {
			frames = append(frames, chunk.Data...)
		}
		close(got)
	}()
	r := &oddChunkReader{data: audio, chunk: 3}
	if err := s.streamBody(r); err != nil {
		t.Fatalf("streamBody: %v", err)
	}
	s.finalFlush()
	close(s.audio)
	<-got
	if len(frames) == 0 || len(frames)%domain.FrameBytes != 0 {
		t.Fatalf("frames = %d bytes, want a positive multiple of %d", len(frames), domain.FrameBytes)
	}
	samples, err := decodeInt16LE(audio)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	ref := newResampler()
	want := int16LE(append(ref.feed(samples), ref.finish()...))
	// The final zero-padded residual frame is part of the stream; compare the sample bytes.
	if !bytes.Equal(frames[:len(want)], want) {
		t.Fatal("odd-chunk reassembly changed the converted audio")
	}
}

func TestRealtimeSpeakPerformsNoNetworkIO(t *testing.T) {
	a, c := newRealtimeServer(t, defaultScript)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	if c.requestCount() != 0 {
		t.Fatalf("Speak issued %d requests, want none before Close", c.requestCount())
	}
	drained := drainAudio(stream)
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-drained
	if c.requestCount() != 1 {
		t.Errorf("requests = %d, want 1 after Close", c.requestCount())
	}
}

func TestRealtimeConnectFailureSurfacesAtClose(t *testing.T) {
	a, err := New(Config{
		APIKey:     "k",
		BaseURL:    "http://127.0.0.1:1", // unroutable loopback port
		HTTPClient: newDefaultHTTPClient(),
		Logger:     testLogger(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v (Speak performs no I/O)", err)
	}
	drained := drainAudio(stream)
	if err := stream.Close(context.Background()); err == nil {
		t.Error("Close must surface the connection failure")
	}
	<-drained
}

func TestRealtimeCloseContextDeadline(t *testing.T) {
	script := func(t *testing.T, w http.ResponseWriter, r *http.Request, c *ttsCapture) {
		<-r.Context().Done()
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
