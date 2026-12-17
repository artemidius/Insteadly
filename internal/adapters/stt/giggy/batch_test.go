package giggy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/artemidius/insteadly/internal/core/ports"
)

type batchSnapshot struct {
	postPath              string
	rawQuery              string
	contentType           string
	xiKey                 string
	authorization         string
	body                  []byte
	genCount              int
	genXiKey              string
	genAuthorization      string
	artifactCount         int
	artifactXiKey         string
	artifactAuthorization string
	artifactPath          string
	artifactRawQuery      string
}

type batchCapture struct {
	mu   sync.Mutex
	snap batchSnapshot
}

func (c *batchCapture) recordPost(r *http.Request, body []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.snap.postPath = r.URL.Path
	c.snap.rawQuery = r.URL.RawQuery
	c.snap.contentType = r.Header.Get("Content-Type")
	c.snap.xiKey = r.Header.Get("xi-api-key")
	c.snap.authorization = r.Header.Get("Authorization")
	c.snap.body = body
}

func (c *batchCapture) recordGeneration(r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.snap.genCount++
	c.snap.genXiKey = r.Header.Get("xi-api-key")
	c.snap.genAuthorization = r.Header.Get("Authorization")
}

func (c *batchCapture) recordArtifact(r *http.Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.snap.artifactCount++
	c.snap.artifactXiKey = r.Header.Get("xi-api-key")
	c.snap.artifactAuthorization = r.Header.Get("Authorization")
	c.snap.artifactPath = r.URL.Path
	c.snap.artifactRawQuery = r.URL.RawQuery
}

func (c *batchCapture) get() batchSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	snap := c.snap
	snap.body = append([]byte(nil), c.snap.body...)
	return snap
}

func writeJSONResp(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// happyBatchServer scripts the full batch flow: 202, one completed poll, and a signed
// artifact fetch. It records the auth headers on each hop.
func happyBatchServer(t *testing.T, transcript map[string]any) (*Adapter, *batchCapture) {
	t.Helper()
	c := &batchCapture{}
	var ts *httptest.Server
	ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == transcriptPath:
			body, _ := io.ReadAll(r.Body)
			c.recordPost(r, body)
			writeJSONResp(w, http.StatusAccepted, map[string]any{
				"generation": map[string]any{"generation_uuid": testGenerationUUID},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/generations/"+testGenerationUUID:
			c.recordGeneration(r)
			writeJSONResp(w, http.StatusOK, map[string]any{
				"api_version": "v1",
				"generation": map[string]any{
					"generation_uuid": testGenerationUUID,
					"status":          "completed",
					"result":          map[string]any{"url": ts.URL + "/artifact/transcript?signature=cap"},
				},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/artifact/transcript":
			c.recordArtifact(r)
			writeJSONResp(w, http.StatusOK, transcript)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	return newTestAdapter(t, ts.URL), c
}

func TestTranscribeFileRawWavBatch(t *testing.T) {
	pcm := make([]byte, 640)
	for i := range pcm {
		pcm[i] = byte(i)
	}
	a, c := happyBatchServer(t, map[string]any{
		"text":              "Guten Tag. Ich brauche einen Termin.",
		"languages":         []string{"de"},
		"audio_duration_ms": 20,
		"model":             "giggy-stt",
	})
	tr, err := a.TranscribeFile(context.Background(), bytes.NewReader(pcm), ports.BatchOptions{
		Language:    "de-AT",
		Hints:       []string{"Ordination Dr. Muster"},
		Timestamps:  true,
		Diarization: true,
	})
	if err != nil {
		t.Fatalf("TranscribeFile: %v", err)
	}
	if tr.Text != "Guten Tag. Ich brauche einen Termin." {
		t.Errorf("text = %q", tr.Text)
	}
	if tr.Segments == nil {
		t.Fatal("Segments must be non-nil")
	}
	if len(tr.Segments) != 0 {
		t.Errorf("Segments = %v, want empty (no timestamp/diarization support)", tr.Segments)
	}

	snap := c.get()
	if snap.postPath != transcriptPath {
		t.Errorf("path = %q", snap.postPath)
	}
	if snap.xiKey != testAPIKey {
		t.Errorf("xi-api-key = %q, want key", snap.xiKey)
	}
	if snap.authorization != "" {
		t.Errorf("Authorization = %q, must not be sent", snap.authorization)
	}
	if snap.contentType != "audio/wav" {
		t.Errorf("content-type = %q, want audio/wav", snap.contentType)
	}
	query, err := url.ParseQuery(snap.rawQuery)
	if err != nil {
		t.Fatalf("parse query: %v", err)
	}
	if got := query.Get("mode"); got != "batch" {
		t.Errorf("mode = %q, want batch", got)
	}
	if got := query.Get("language"); got != "de" {
		t.Errorf("language = %q, want de", got)
	}
	if len(query) != 2 {
		t.Errorf("query = %v, want only mode and language (hints must be ignored)", query)
	}
	expected := append(wavHeader(len(pcm)), pcm...)
	if !bytes.Equal(snap.body, expected) {
		t.Errorf("body = %d bytes, want header+raw PCM (%d)", len(snap.body), len(expected))
	}
	if len(snap.body) < wavHeaderBytes || string(snap.body[0:4]) != "RIFF" {
		t.Error("body does not start with a WAV header")
	}

	if snap.genCount != 1 {
		t.Errorf("generation polls = %d, want 1", snap.genCount)
	}
	if snap.genXiKey != testAPIKey || snap.genAuthorization != "" {
		t.Errorf("generation poll auth = %q/%q", snap.genXiKey, snap.genAuthorization)
	}
	if snap.artifactCount != 1 {
		t.Errorf("artifact fetches = %d, want 1", snap.artifactCount)
	}
	if snap.artifactXiKey != "" || snap.artifactAuthorization != "" {
		t.Errorf("artifact fetch leaked credentials: xi-api-key=%q Authorization=%q", snap.artifactXiKey, snap.artifactAuthorization)
	}
	if snap.artifactPath != "/artifact/transcript" || !strings.Contains(snap.artifactRawQuery, "signature=cap") {
		t.Errorf("artifact URL = %q?%s", snap.artifactPath, snap.artifactRawQuery)
	}
}

func TestTranscribeFileEmptyTextAndNoLanguage(t *testing.T) {
	a, c := happyBatchServer(t, map[string]any{
		"text":              "",
		"languages":         []string{},
		"audio_duration_ms": 20,
	})
	tr, err := a.TranscribeFile(context.Background(), bytes.NewReader(make([]byte, 640)), ports.BatchOptions{})
	if err != nil {
		t.Fatalf("TranscribeFile: %v", err)
	}
	if tr.Text != "" {
		t.Errorf("text = %q, want empty (no speech)", tr.Text)
	}
	if tr.Segments == nil || len(tr.Segments) != 0 {
		t.Errorf("Segments = %v, want non-nil empty", tr.Segments)
	}
	query, err := url.ParseQuery(c.get().rawQuery)
	if err != nil {
		t.Fatalf("parse query: %v", err)
	}
	if got := query.Get("mode"); got != "batch" {
		t.Errorf("mode = %q", got)
	}
	if _, ok := query["language"]; ok {
		t.Error("language must be omitted when unset")
	}
}

func TestTranscribeFilePollBackoffFailure(t *testing.T) {
	pcm := make([]byte, 640)
	var mu sync.Mutex
	polls := 0
	var ts *httptest.Server
	ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == transcriptPath:
			writeJSONResp(w, http.StatusAccepted, map[string]any{
				"generation": map[string]any{"generation_uuid": testGenerationUUID},
			})
		case r.Method == http.MethodGet && r.URL.Path == "/v1/generations/"+testGenerationUUID:
			mu.Lock()
			polls++
			p := polls
			mu.Unlock()
			if p == 1 {
				writeJSONResp(w, http.StatusOK, map[string]any{
					"generation": map[string]any{"generation_uuid": testGenerationUUID, "status": "processing"},
				})
				return
			}
			writeJSONResp(w, http.StatusOK, map[string]any{
				"generation": map[string]any{
					"generation_uuid": testGenerationUUID,
					"status":          "failed",
					"error_code":      "unsupported_audio",
					"result":          nil,
				},
			})
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	a := newTestAdapter(t, ts.URL)

	start := time.Now()
	_, err := a.TranscribeFile(context.Background(), bytes.NewReader(pcm), ports.BatchOptions{})
	elapsed := time.Since(start)
	var pe *ProtocolError
	if !errors.As(err, &pe) {
		t.Fatalf("err = %T %v, want *ProtocolError", err, err)
	}
	if pe.Code != "unsupported_audio" {
		t.Errorf("code = %q, want the provider error_code", pe.Code)
	}
	mu.Lock()
	gotPolls := polls
	mu.Unlock()
	if gotPolls != 2 {
		t.Errorf("polls = %d, want 2", gotPolls)
	}
	if elapsed < initialPollDelay/2 {
		t.Errorf("poll backoff elapsed = %v, want at least one delay", elapsed)
	}
}

func TestTranscribeFileAPIErrors(t *testing.T) {
	cases := []struct {
		status     int
		body       string
		wantCode   string
		temporary  bool
		retryAfter string
		wantDelay  time.Duration
	}{
		{400, `{"detail":{"type":"invalid_request_error","code":"bad","param":"language","message":"secret-ish"}}`, "bad", false, "", 0},
		{401, `{"detail":{"type":"auth_error","code":"invalid_api_key","message":"bad key"}}`, "invalid_api_key", false, "", 0},
		{429, `{"detail":{"type":"rate_limit_error","code":"rate_limited"}}`, "rate_limited", true, "3", 3 * time.Second},
		{500, `{"error":{"message":"boom"}}`, "", true, "", 0},
	}
	for _, tc := range cases {
		t.Run(http.StatusText(tc.status), func(t *testing.T) {
			ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Retry-After", tc.retryAfter)
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			t.Cleanup(ts.Close)
			a := newTestAdapter(t, ts.URL)
			_, err := a.TranscribeFile(context.Background(), bytes.NewReader(make([]byte, 640)), ports.BatchOptions{})
			var apiErr *APIError
			if !errors.As(err, &apiErr) {
				t.Fatalf("err = %T %v, want *APIError", err, err)
			}
			if apiErr.StatusCode != tc.status {
				t.Errorf("status = %d", apiErr.StatusCode)
			}
			if apiErr.Code != tc.wantCode {
				t.Errorf("code = %q, want %q", apiErr.Code, tc.wantCode)
			}
			if apiErr.Temporary() != tc.temporary {
				t.Errorf("temporary = %v, want %v", apiErr.Temporary(), tc.temporary)
			}
			if apiErr.RetryDelay() != tc.wantDelay {
				t.Errorf("retry delay = %v, want %v", apiErr.RetryDelay(), tc.wantDelay)
			}
			if strings.Contains(err.Error(), "secret-ish") || strings.Contains(err.Error(), "bad key") || strings.Contains(err.Error(), "boom") {
				t.Errorf("error leaks message text: %v", err)
			}
		})
	}
}

func TestTranscribeFileMissingGenerationUUID(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writeJSONResp(w, http.StatusAccepted, map[string]any{"generation": map[string]any{}})
	}))
	t.Cleanup(ts.Close)
	a := newTestAdapter(t, ts.URL)
	_, err := a.TranscribeFile(context.Background(), bytes.NewReader(make([]byte, 640)), ports.BatchOptions{})
	assertProtocolError(t, err, "missing generation uuid")
}

func TestTranscribeFileInputValidation(t *testing.T) {
	var calls int
	var mu sync.Mutex
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		writeJSONResp(w, http.StatusInternalServerError, map[string]any{})
	}))
	t.Cleanup(ts.Close)
	a := newTestAdapter(t, ts.URL)

	if _, err := a.TranscribeFile(context.Background(), bytes.NewReader(nil), ports.BatchOptions{}); err == nil {
		t.Error("empty input must error")
	}
	if _, err := a.TranscribeFile(context.Background(), strings.NewReader("abc"), ports.BatchOptions{}); err == nil {
		t.Error("odd input must error")
	}
	if _, err := a.TranscribeFile(context.Background(), errReader{err: io.ErrUnexpectedEOF}, ports.BatchOptions{}); err == nil {
		t.Error("reader error must propagate")
	}
	if _, err := a.TranscribeFile(context.Background(), bytes.NewReader(make([]byte, 640)), ports.BatchOptions{Language: "xx"}); err == nil {
		t.Error("unknown language must error before any request")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := a.TranscribeFile(ctx, bytes.NewReader(make([]byte, 640)), ports.BatchOptions{}); err == nil {
		t.Error("cancelled context must error")
	}

	mu.Lock()
	gotCalls := calls
	mu.Unlock()
	if gotCalls != 0 {
		t.Errorf("HTTP calls = %d, want 0 for invalid input", gotCalls)
	}
}

func TestTranscribeFileOverflow(t *testing.T) {
	if _, err := readCapped(strings.NewReader(strings.Repeat("a", 5)), 4); err == nil {
		t.Error("expected overflow error")
	}
	data, err := readCapped(strings.NewReader(strings.Repeat("a", 4)), 4)
	if err != nil || len(data) != 4 {
		t.Fatalf("readCapped under cap: len=%d err=%v", len(data), err)
	}
}

func TestAdapterNewValidation(t *testing.T) {
	if _, err := New(Config{APIKey: ""}); err == nil {
		t.Error("empty api key must error")
	}
	if _, err := New(Config{APIKey: "k", BaseURL: "http://api.giggy.ai"}); err == nil {
		t.Error("non-loopback http base url must error")
	}
	if _, err := New(Config{APIKey: "k", BaseURL: "http://localhost:1234"}); err != nil {
		t.Errorf("loopback http should be allowed: %v", err)
	}
	if _, err := New(Config{APIKey: "k", BaseURL: "ftp://x"}); err == nil {
		t.Error("ftp scheme must error")
	}
}
