package giggy

import (
	"encoding/json"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
)

const (
	testAPIKey       = "test-giggy-api-key"
	testDefaultVoice = "test-default-voice"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestAdapter(t *testing.T, baseURL string) *Adapter {
	t.Helper()
	a, err := New(Config{
		APIKey:       testAPIKey,
		BaseURL:      baseURL,
		DefaultVoice: testDefaultVoice,
		Mode:         "streaming",
		HTTPClient:   &http.Client{},
		Logger:       testLogger(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return a
}

// ttsCapture records the fake REST server's view of each synthesis request.
type ttsCapture struct {
	mu            sync.Mutex
	requests      int
	method        string
	xiKey         string
	authorization string
	path          string
	rawQuery      string
	contentType   string
	bodies        []map[string]any
}

func (c *ttsCapture) record(r *http.Request, body []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.requests++
	c.method = r.Method
	c.xiKey = r.Header.Get("xi-api-key")
	c.authorization = r.Header.Get("Authorization")
	c.path = r.URL.Path
	c.rawQuery = r.URL.RawQuery
	c.contentType = r.Header.Get("Content-Type")
	var m map[string]any
	_ = json.Unmarshal(body, &m)
	c.bodies = append(c.bodies, m)
}

func (c *ttsCapture) requestInfo() (method, xiKey, authorization, path, rawQuery, contentType string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.method, c.xiKey, c.authorization, c.path, c.rawQuery, c.contentType
}

func (c *ttsCapture) requestCount() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.requests
}

func (c *ttsCapture) bodiesJSON() []map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]map[string]any, len(c.bodies))
	copy(out, c.bodies)
	return out
}

// newRealtimeServer starts a loopback HTTP server for the REST TTS endpoint. The script
// receives the request after its method, headers, and JSON body have been recorded.
func newRealtimeServer(t *testing.T, script func(t *testing.T, w http.ResponseWriter, r *http.Request, c *ttsCapture)) (*Adapter, *ttsCapture) {
	t.Helper()
	c := &ttsCapture{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		c.record(r, body)
		script(t, w, r, c)
	}))
	t.Cleanup(ts.Close)
	return newTestAdapter(t, ts.URL), c
}

// fastCapture extends the TTS capture with the artifact GET's headers. The fast flow must
// never forward xi-api-key or Authorization to the signed artifact host.
type fastCapture struct {
	ttsCapture
	getMu    sync.Mutex
	getKeys  []string
	getAuths []string
	getPaths []string
}

func (c *fastCapture) recordGet(r *http.Request) {
	c.getMu.Lock()
	defer c.getMu.Unlock()
	c.getKeys = append(c.getKeys, r.Header.Get("xi-api-key"))
	c.getAuths = append(c.getAuths, r.Header.Get("Authorization"))
	c.getPaths = append(c.getPaths, r.URL.Path)
}

func (c *fastCapture) getRequests() (keys, auths, paths []string) {
	c.getMu.Lock()
	defer c.getMu.Unlock()
	return append([]string(nil), c.getKeys...),
		append([]string(nil), c.getAuths...),
		append([]string(nil), c.getPaths...)
}

// fixtureMP3 loads the committed fast-mode fixture. Tests never generate audio.
func fixtureMP3(t *testing.T) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/fast_mono_24k.mp3")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	return data
}

// fastRedirect answers a fast-mode POST with the 303 that points at the loopback artifact.
func fastRedirect(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Location", "http://"+r.Host+"/fast.mp3")
	w.WriteHeader(http.StatusSeeOther)
}

// newFastServer serves the fast TTS protocol: POST /v1/text-to-speech is recorded and
// handed to script (fastRedirect when nil), and GET /fast.mp3 records its headers and
// returns the committed MP3 fixture.
func newFastServer(t *testing.T, script func(t *testing.T, w http.ResponseWriter, r *http.Request, c *fastCapture)) (*Adapter, *fastCapture) {
	t.Helper()
	c := &fastCapture{}
	mp3 := fixtureMP3(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/text-to-speech", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		c.record(r, body)
		if script == nil {
			fastRedirect(w, r)
			return
		}
		script(t, w, r, c)
	})
	mux.HandleFunc("/fast.mp3", func(w http.ResponseWriter, r *http.Request) {
		c.recordGet(r)
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write(mp3)
	})
	ts := httptest.NewServer(mux)
	t.Cleanup(ts.Close)
	a, err := New(Config{
		APIKey:       testAPIKey,
		BaseURL:      ts.URL,
		DefaultVoice: testDefaultVoice,
		Mode:         modeFast,
		HTTPClient:   &http.Client{},
		Logger:       testLogger(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return a, c
}

// artifactServer serves raw bytes as the signed fast-mode artifact.
func artifactServer(t *testing.T, body []byte) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		_, _ = w.Write(body)
	}))
	t.Cleanup(ts.Close)
	return ts
}

// writeAudio writes one progressive chunk and flushes it.
func writeAudio(w http.ResponseWriter, data []byte) {
	_, _ = w.Write(data)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}
}

// defaultScript streams a split raw PCM16 24 kHz body, as the real chunked endpoint does.
func defaultScript(t *testing.T, w http.ResponseWriter, r *http.Request, c *ttsCapture) {
	t.Helper()
	w.Header().Set("Content-Type", "audio/pcm;rate=24000;channels=1;bits=16")
	w.WriteHeader(http.StatusOK)
	audio := sineInt16(480, 440)
	half := len(audio) / 2
	writeAudio(w, int16SamplesBytes(audio[:half]))
	writeAudio(w, int16SamplesBytes(audio[half:]))
}

// sineInt16 builds n PCM16 samples of a sine at the given frequency (24 kHz).
func sineInt16(n int, freq float64) []int16 {
	out := make([]int16, n)
	for i := range out {
		out[i] = int16(math.Round(0.5 * 32767 * math.Sin(2*math.Pi*freq*float64(i)/ttsInputRate)))
	}
	return out
}

func int16SamplesBytes(samples []int16) []byte {
	out := make([]byte, 2*len(samples))
	for i, s := range samples {
		out[2*i] = byte(s)
		out[2*i+1] = byte(uint16(s) >> 8)
	}
	return out
}
