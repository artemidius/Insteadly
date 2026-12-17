package giggy

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hajimehoshi/go-mp3"

	"github.com/artemidius/insteadly/internal/core/ports"
)

// fixtureSourceSeconds is the sine duration the committed fixture was generated from.
const fixtureSourceSeconds = 0.504

func TestFastRequestKeylessRedirectAndAudio(t *testing.T) {
	a, c := newFastServer(t, nil)
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{Voice: "voice_override"})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	if err := stream.FeedText(context.Background(), "Guten Tag."); err != nil {
		t.Fatalf("FeedText: %v", err)
	}
	var frames [][]byte
	audioDone := make(chan struct{})
	go func() {
		for chunk := range stream.Audio() {
			frames = append(frames, chunk.Data)
		}
		close(audioDone)
	}()
	if err := stream.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	<-audioDone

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
	if c.requestCount() != 1 {
		t.Errorf("POST requests = %d, want 1", c.requestCount())
	}
	bodies := c.bodiesJSON()
	if len(bodies) != 1 {
		t.Fatalf("bodies = %d, want 1", len(bodies))
	}
	body := bodies[0]
	wantBody := map[string]any{
		"text":          "Guten Tag.",
		"voice_id":      "voice_override",
		"mode":          "fast",
		"output_format": "mp3_24000_160",
	}
	for k, want := range wantBody {
		if body[k] != want {
			t.Errorf("body[%q] = %v, want %v", k, body[k], want)
		}
	}
	if len(body) != len(wantBody) {
		t.Errorf("body fields = %v, want exactly %v", body, wantBody)
	}

	keys, auths, paths := c.getRequests()
	if len(paths) != 1 || paths[0] != "/fast.mp3" {
		t.Fatalf("artifact GET paths = %v, want [/fast.mp3]", paths)
	}
	if keys[0] != "" {
		t.Errorf("artifact GET xi-api-key = %q, must be absent", keys[0])
	}
	if auths[0] != "" {
		t.Errorf("artifact GET Authorization = %q, must be absent", auths[0])
	}

	if len(frames) == 0 {
		t.Fatal("fast TTS produced no canonical frames")
	}
	nonSilent := false
	for _, frame := range frames {
		if len(frame) != frameBytes {
			t.Fatalf("frame length = %d, want %d", len(frame), frameBytes)
		}
		for _, b := range frame {
			if b != 0 {
				nonSilent = true
				break
			}
		}
	}
	if !nonSilent {
		t.Error("fast TTS output was silent")
	}
}

func TestFastUnexpectedStatus(t *testing.T) {
	cases := []struct {
		name     string
		status   int
		location string
		wantCode string
	}{
		{"200 no redirect", http.StatusOK, "", "unexpected 200 in fast mode"},
		{"303 no location", http.StatusSeeOther, "", "missing redirect location"},
		{"303 relative location", http.StatusSeeOther, "/fast.mp3", "missing redirect location"},
		{"303 non-http location", http.StatusSeeOther, "ftp://example.test/fast.mp3", "missing redirect location"},
		{"303 empty host", http.StatusSeeOther, "https:///fast.mp3", "missing redirect location"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, c := newFastServer(t, func(t *testing.T, w http.ResponseWriter, r *http.Request, _ *fastCapture) {
				if tc.location != "" {
					w.Header().Set("Location", tc.location)
				}
				w.WriteHeader(tc.status)
			})
			stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
			if err != nil {
				t.Fatalf("Speak: %v", err)
			}
			if err := stream.FeedText(context.Background(), "Guten Tag."); err != nil {
				t.Fatalf("FeedText: %v", err)
			}
			drained := drainAudio(stream)
			err = stream.Close(context.Background())
			<-drained
			var pe *ProtocolError
			if !errors.As(err, &pe) {
				t.Fatalf("Close = %v, want ProtocolError", err)
			}
			if pe.Code != tc.wantCode {
				t.Errorf("protocol code = %q, want %q", pe.Code, tc.wantCode)
			}
			if _, _, paths := c.getRequests(); len(paths) != 0 {
				t.Errorf("artifact GETs = %d, want none", len(paths))
			}
		})
	}
}

func TestFastGETNon2xxIsAPIError(t *testing.T) {
	a, _ := newFastServer(t, func(t *testing.T, w http.ResponseWriter, r *http.Request, _ *fastCapture) {
		w.Header().Set("Location", "http://"+r.Host+"/missing.mp3")
		w.WriteHeader(http.StatusSeeOther)
	})
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	if err := stream.FeedText(context.Background(), "Guten Tag."); err != nil {
		t.Fatalf("FeedText: %v", err)
	}
	drained := drainAudio(stream)
	err = stream.Close(context.Background())
	<-drained
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("Close = %v, want APIError", err)
	}
	if apiErr.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", apiErr.StatusCode)
	}
}

func TestFastDecodeErrors(t *testing.T) {
	fixture := fixtureMP3(t)
	wrongRate := append([]byte(nil), fixture...)
	idx := bytes.Index(wrongRate, []byte{0xff, 0xf3})
	if idx < 0 {
		t.Fatal("fixture has no MPEG-2 layer III frame header")
	}
	wrongRate[idx+2] &^= 0x0c // sample-rate index 1 (24 kHz) → 0 (22.05 kHz)

	cases := []struct {
		name     string
		body     []byte
		wantCode string
	}{
		{"oversize", make([]byte, maxMP3Bytes+1), "audio too large"},
		{"unexpected sample rate", wrongRate, "unexpected sample rate"},
		{"malformed", []byte("this is not an mp3"), "malformed audio"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			artifact := artifactServer(t, tc.body)
			a, _ := newFastServer(t, func(t *testing.T, w http.ResponseWriter, r *http.Request, _ *fastCapture) {
				w.Header().Set("Location", artifact.URL+"/artifact.mp3")
				w.WriteHeader(http.StatusSeeOther)
			})
			stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
			if err != nil {
				t.Fatalf("Speak: %v", err)
			}
			if err := stream.FeedText(context.Background(), "Guten Tag."); err != nil {
				t.Fatalf("FeedText: %v", err)
			}
			drained := drainAudio(stream)
			err = stream.Close(context.Background())
			<-drained
			var pe *ProtocolError
			if !errors.As(err, &pe) {
				t.Fatalf("Close = %v, want ProtocolError", err)
			}
			if pe.Code != tc.wantCode {
				t.Errorf("protocol code = %q, want %q", pe.Code, tc.wantCode)
			}
		})
	}
}

func TestFastAbortDuringGETCancelsWithoutFlush(t *testing.T) {
	started := make(chan struct{})
	artifact := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte{0xff, 0xf3, 0xe4, 0xc0}) // half of a 4-byte sample frame
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
		close(started)
		<-r.Context().Done()
	}))
	t.Cleanup(artifact.Close)
	a, _ := newFastServer(t, func(t *testing.T, w http.ResponseWriter, r *http.Request, _ *fastCapture) {
		w.Header().Set("Location", artifact.URL+"/artifact.mp3")
		w.WriteHeader(http.StatusSeeOther)
	})
	stream, err := a.Speak(context.Background(), ports.SpeakOptions{})
	if err != nil {
		t.Fatalf("Speak: %v", err)
	}
	if err := stream.FeedText(context.Background(), "Guten Tag."); err != nil {
		t.Fatalf("FeedText: %v", err)
	}
	var frames [][]byte
	audioDone := make(chan struct{})
	go func() {
		for chunk := range stream.Audio() {
			frames = append(frames, chunk.Data)
		}
		close(audioDone)
	}()
	closeErr := make(chan error, 1)
	go func() { closeErr <- stream.Close(context.Background()) }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("artifact GET did not reach the server")
	}
	if err := stream.Abort(context.Background()); err != nil {
		t.Fatalf("Abort: %v", err)
	}
	select {
	case <-audioDone:
	case <-time.After(2 * time.Second):
		t.Fatal("Abort did not close Audio")
	}
	select {
	case err := <-closeErr:
		if err != nil {
			t.Errorf("Close racing Abort: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not return after Abort")
	}
	if len(frames) != 0 {
		t.Errorf("Abort flushed partial audio: %d frames", len(frames))
	}
}

func TestDecodeMP3Fixture(t *testing.T) {
	data := fixtureMP3(t)
	dec, err := mp3.NewDecoder(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("NewDecoder: %v", err)
	}
	if dec.SampleRate() != ttsInputRate {
		t.Fatalf("sample rate = %d, want %d", dec.SampleRate(), ttsInputRate)
	}
	buf := make([]byte, audioReadChunk)
	samples := 0
	for {
		n, rerr := dec.Read(buf)
		if n > 0 {
			if n%4 != 0 {
				t.Fatalf("decoded read length = %d, want a multiple of 4", n)
			}
			for i := 0; i < n; i += 4 {
				left := int16(binary.LittleEndian.Uint16(buf[i : i+2]))
				right := int16(binary.LittleEndian.Uint16(buf[i+2 : i+4]))
				if left != right {
					t.Fatalf("stereo sample %d: L=%d R=%d, want L==R for mono", samples, left, right)
				}
			}
			samples += n / 4
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			t.Fatalf("Read: %v", rerr)
		}
	}
	if samples == 0 {
		t.Fatal("decoded fixture has no samples")
	}
	duration := float64(samples) / ttsInputRate
	if diff := math.Abs(duration - fixtureSourceSeconds); diff > 0.10*fixtureSourceSeconds {
		t.Errorf("decoded duration = %.4fs, want within 10%% of %.3fs", duration, fixtureSourceSeconds)
	}
	got := 0
	if err := decodeMP3(data, func(samples []float64) { got += len(samples) }); err != nil {
		t.Fatalf("decodeMP3: %v", err)
	}
	if got != samples {
		t.Errorf("decodeMP3 emitted %d samples, want %d", got, samples)
	}
}

func TestNewModeValidation(t *testing.T) {
	cases := []struct {
		name              string
		mode              string
		wantMode          string
		wantFormat        string
		wantValidationErr bool
	}{
		{"empty defaults to fast", "", modeFast, fastOutputFormat, false},
		{"fast", modeFast, modeFast, fastOutputFormat, false},
		{"streaming", modeStreaming, modeStreaming, streamOutputFormat, false},
		{"invalid", "bogus", "", "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, err := New(Config{
				APIKey:     "k",
				BaseURL:    "http://127.0.0.1:1",
				Mode:       tc.mode,
				HTTPClient: &http.Client{},
				Logger:     testLogger(),
			})
			if tc.wantValidationErr {
				if err == nil || !strings.Contains(err.Error(), "giggy tts: invalid mode") {
					t.Fatalf("New err = %v, want invalid mode", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("New: %v", err)
			}
			if a.mode != tc.wantMode {
				t.Errorf("mode = %q, want %q", a.mode, tc.wantMode)
			}
			if a.outputFormat != tc.wantFormat {
				t.Errorf("outputFormat = %q, want %q", a.outputFormat, tc.wantFormat)
			}
		})
	}
}
