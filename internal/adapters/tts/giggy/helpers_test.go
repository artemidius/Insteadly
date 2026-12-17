package giggy

import (
	"context"
	"encoding/base64"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"
)

const (
	testAPIKey          = "test-giggy-api-key"
	testDefaultVoice    = "test-default-voice"
	testOutputFormat    = "pcm_24000"
	testInactivityLimit = "180"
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
		HTTPClient:   &http.Client{},
		Logger:       testLogger(),
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return a
}

// ttsCapture records the fake server's view of the upgrade request and client messages.
type ttsCapture struct {
	mu             sync.Mutex
	xiKey          string
	authorization  string
	path           string
	outputFormat   string
	inactivity     string
	messages       []map[string]any
	finalCandidate bool
}

func (c *ttsCapture) requestInfo() (xiKey, authorization, path, outputFormat, inactivity string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.xiKey, c.authorization, c.path, c.outputFormat, c.inactivity
}

func (c *ttsCapture) recordMessage(m map[string]any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.messages = append(c.messages, m)
	if text, ok := m["text"].(string); ok && text == "" {
		c.finalCandidate = true
	}
}

func (c *ttsCapture) clientMessages() []map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]map[string]any, len(c.messages))
	copy(out, c.messages)
	return out
}

func (c *ttsCapture) finalSeen() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.finalCandidate
}

func newRealtimeServer(t *testing.T, script func(t *testing.T, conn *websocket.Conn, c *ttsCapture)) (*Adapter, *ttsCapture) {
	t.Helper()
	c := &ttsCapture{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		c.xiKey = r.Header.Get("xi-api-key")
		c.authorization = r.Header.Get("Authorization")
		c.path = r.URL.Path
		c.outputFormat = r.URL.Query().Get("output_format")
		c.inactivity = r.URL.Query().Get("inactivity_timeout")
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

func wsWrite(t *testing.T, conn *websocket.Conn, v any) {
	t.Helper()
	wsWriteErr(t, conn, v)
}

func wsWriteErr(t *testing.T, conn *websocket.Conn, v any) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	err := wsjson.Write(ctx, conn, v)
	if err != nil {
		t.Errorf("ws write: %v", err)
	}
	return err
}

func readMap(conn *websocket.Conn) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var m map[string]any
	if err := wsjson.Read(ctx, conn, &m); err != nil {
		return nil, err
	}
	return m, nil
}

// collectTextFrames records client frames until the terminal end-of-input frame, which is
// the one with an empty text field. It returns false if the connection ends first.
func collectTextFrames(t *testing.T, conn *websocket.Conn, c *ttsCapture) bool {
	t.Helper()
	for {
		m, err := readMap(conn)
		if err != nil {
			return false
		}
		c.recordMessage(m)
		if text, ok := m["text"].(string); ok && text == "" {
			return true
		}
	}
}

// defaultScript consumes text input, then emits a split audio delta and isFinal.
func defaultScript(t *testing.T, conn *websocket.Conn, c *ttsCapture) {
	t.Helper()
	if !collectTextFrames(t, conn, c) {
		return
	}
	audio := sineInt16(480, 440)
	half := len(audio) / 2
	wsWrite(t, conn, map[string]any{
		"audio":   base64.StdEncoding.EncodeToString(int16SamplesBytes(audio[:half])),
		"segment": 0,
	})
	wsWrite(t, conn, map[string]any{
		"audio":   base64.StdEncoding.EncodeToString(int16SamplesBytes(audio[half:])),
		"segment": 0,
	})
	wsWrite(t, conn, map[string]any{"isFinal": true})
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
