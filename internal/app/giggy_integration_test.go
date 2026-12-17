package app_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/artemidius/insteadly/internal/adapters/storage/local"
	sttgiggy "github.com/artemidius/insteadly/internal/adapters/stt/giggy"
	ttsgiggy "github.com/artemidius/insteadly/internal/adapters/tts/giggy"
	"github.com/artemidius/insteadly/internal/core/agent"
	"github.com/artemidius/insteadly/internal/core/domain"
	"github.com/artemidius/insteadly/internal/core/ports"
	"github.com/artemidius/insteadly/internal/core/runner"
)

const (
	integrationGiggyAPIKey = "fake-giggy-key-must-not-leak"
	integrationGiggyVoice  = "giggy-integration-voice"
	giggyFakeGeneration    = "giggy-fake-generation-1"
)

// --- fake Giggy server ----------------------------------------------------------

type giggyTTSConn struct {
	xiKey         string
	authorization string
	path          string
	outputFormat  string
	inactivity    string
	messages      []map[string]any
}

type giggySTTConn struct {
	xiKey         string
	authorization string
	path          string
	start         map[string]any
	audio         [][]byte
	stops         int
}

// giggyFake is one loopback server implementing the pinned Giggy TTS stream-input and
// live STT WebSocket protocols. It never contacts Giggy and records what each adapter sent.
type giggyFake struct {
	t   *testing.T
	srv *httptest.Server

	mu  sync.Mutex
	tts []*giggyTTSConn
	stt []*giggySTTConn
}

func newGiggyFake(t *testing.T) *giggyFake {
	t.Helper()
	f := &giggyFake{t: t}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/text-to-speech/", f.serveTTS)
	mux.HandleFunc("/v1/audio/transcriptions", f.serveSTT)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *giggyFake) serveTTS(w http.ResponseWriter, r *http.Request) {
	c := &giggyTTSConn{
		xiKey:         r.Header.Get("xi-api-key"),
		authorization: r.Header.Get("Authorization"),
		path:          r.URL.Path,
		outputFormat:  r.URL.Query().Get("output_format"),
		inactivity:    r.URL.Query().Get("inactivity_timeout"),
	}
	f.mu.Lock()
	f.tts = append(f.tts, c)
	f.mu.Unlock()

	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		f.t.Errorf("giggy tts accept: %v", err)
		return
	}
	defer func() { _ = conn.CloseNow() }()

	for {
		msg := wsReadJSON(f.t, conn)
		f.mu.Lock()
		c.messages = append(c.messages, msg)
		f.mu.Unlock()
		if msg == nil {
			return
		}
		if text, ok := msg["text"].(string); ok && text == "" {
			break
		}
	}

	audio := sineInt16(480, 440)
	half := len(audio) / 2
	_ = writeWSBestEffort(conn, map[string]any{
		"audio":   base64.StdEncoding.EncodeToString(int16SamplesBytes(audio[:half])),
		"segment": 0,
	})
	_ = writeWSBestEffort(conn, map[string]any{
		"audio":   base64.StdEncoding.EncodeToString(int16SamplesBytes(audio[half:])),
		"segment": 0,
	})
	_ = writeWSBestEffort(conn, map[string]any{"isFinal": true})
}

func (f *giggyFake) serveSTT(w http.ResponseWriter, r *http.Request) {
	c := &giggySTTConn{
		xiKey:         r.Header.Get("xi-api-key"),
		authorization: r.Header.Get("Authorization"),
		path:          r.URL.Path,
	}
	f.mu.Lock()
	f.stt = append(f.stt, c)
	f.mu.Unlock()

	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		f.t.Errorf("giggy stt accept: %v", err)
		return
	}
	defer func() { _ = conn.CloseNow() }()

	start := wsReadJSON(f.t, conn)
	f.mu.Lock()
	c.start = start
	f.mu.Unlock()
	if start == nil {
		return
	}
	wsWriteJSON(f.t, conn, map[string]any{
		"type":            "generation_created",
		"generation_uuid": giggyFakeGeneration,
	})
	wsWriteJSON(f.t, conn, map[string]any{
		"type":            "ready",
		"generation_uuid": giggyFakeGeneration,
		"attempt":         1,
		"sampleRateHz":    16000,
	})

	frames := 0
	for {
		typ, data, err := readWSMessage(conn)
		if err != nil {
			return
		}
		if typ == websocket.MessageText {
			var msg map[string]any
			if json.Unmarshal(data, &msg) != nil {
				return
			}
			if msg["type"] == "stop" {
				f.mu.Lock()
				c.stops++
				f.mu.Unlock()
				wsWriteJSON(f.t, conn, map[string]any{
					"type":            "transcription",
					"generation_uuid": giggyFakeGeneration,
					"attempt":         1,
					"sequence":        0,
					"is_final":        false,
					"replace":         true,
					"alternatives":    []map[string]any{{"transcript": "Guten"}},
				})
				wsWriteJSON(f.t, conn, map[string]any{
					"type":            "input_complete",
					"generation_uuid": giggyFakeGeneration,
					"sequence":        frames,
				})
				wsWriteJSON(f.t, conn, map[string]any{
					"type":            "transcription",
					"generation_uuid": giggyFakeGeneration,
					"attempt":         1,
					"sequence":        1,
					"is_final":        true,
					"replace":         true,
					"alternatives":    []map[string]any{{"transcript": "Guten Tag."}},
				})
				return
			}
			continue
		}
		f.mu.Lock()
		c.audio = append(c.audio, append([]byte(nil), data...))
		frames++
		f.mu.Unlock()
	}
}

func readWSMessage(conn *websocket.Conn) (websocket.MessageType, []byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return conn.Read(ctx)
}

func (f *giggyFake) ttsConns() []giggyTTSConn {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]giggyTTSConn, len(f.tts))
	for i, c := range f.tts {
		cp := *c
		cp.messages = append([]map[string]any(nil), c.messages...)
		out[i] = cp
	}
	return out
}

func (f *giggyFake) sttConns() []giggySTTConn {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]giggySTTConn, len(f.stt))
	for i, c := range f.stt {
		cp := *c
		cp.audio = make([][]byte, len(c.audio))
		for j, frame := range c.audio {
			cp.audio[j] = append([]byte(nil), frame...)
		}
		out[i] = cp
	}
	return out
}

// sineInt16 builds n PCM16 samples of a sine at the given frequency (24 kHz).
func sineInt16(n int, freq float64) []int16 {
	out := make([]int16, n)
	for i := range out {
		out[i] = int16(math.Round(0.5 * 32767 * math.Sin(2*math.Pi*freq*float64(i)/24000)))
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

// --- fake dialogue --------------------------------------------------------------

const (
	giggyProposeArgs = `{"start":"` + slotStart + `","end":"` + slotEnd + `","doctor":"Dr. A","practice":"Praxis A"}`
	giggyConfirmArgs = `{"start":"` + slotStart + `","end":"` + slotEnd + `","doctor":"Dr. A","practice":"Praxis A","confirmation_code":"TEST-123"}`
)

// giggyFakeDialogue replays the deterministic booked script while keeping the subject on
// the two Giggy speech adapters (no Mistral/OpenAI coupling). It records the user turn so
// the test can prove the Giggy STT final reached the dialogue boundary verbatim.
type giggyFakeDialogue struct {
	mu        sync.Mutex
	step      int
	userTurns []string
}

var _ ports.Dialogue = (*giggyFakeDialogue)(nil)

func (d *giggyFakeDialogue) NewSession(ctx context.Context, _ ports.SessionRequest) (ports.DialogueSession, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return &giggyFakeDialogueSession{owner: d}, nil
}

func (d *giggyFakeDialogue) next() (ports.AssistantTurn, error) {
	d.step++
	switch d.step {
	case 1:
		return newGiggyFakeTurn([]string{"Einen Moment bitte."}, ports.TurnResult{
			ToolCalls: []ports.ToolCall{{
				ID: "call_propose", Name: agent.ToolProposeSlot, Arguments: []byte(giggyProposeArgs),
			}},
		}), nil
	case 2:
		return newGiggyFakeTurn(nil, ports.TurnResult{
			ToolCalls: []ports.ToolCall{{
				ID: "call_confirm", Name: agent.ToolConfirmBooking, Arguments: []byte(giggyConfirmArgs),
			}},
		}), nil
	case 3:
		return newGiggyFakeTurn([]string{"Gerne, der Termin ist gebucht."}, ports.TurnResult{
			Outcome: &domain.Outcome{
				Kind:   domain.OutcomeBooked,
				Detail: "Termin bestätigt",
				BookedSlot: &domain.BookedSlot{
					DateTime: time.Date(2027, 1, 15, 9, 0, 0, 0, time.FixedZone("CET", 3600)),
				},
			},
		}), nil
	default:
		return nil, errors.New("giggy fake dialogue: unexpected turn")
	}
}

func (d *giggyFakeDialogue) texts() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.userTurns...)
}

type giggyFakeDialogueSession struct {
	owner *giggyFakeDialogue
}

func (s *giggyFakeDialogueSession) SendUserTurn(ctx context.Context, text string) (ports.AssistantTurn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.owner.mu.Lock()
	s.owner.userTurns = append(s.owner.userTurns, text)
	s.owner.mu.Unlock()
	return s.owner.next()
}

func (s *giggyFakeDialogueSession) SubmitToolResults(ctx context.Context, results []ports.ToolResult) (ports.AssistantTurn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(results) == 0 {
		return nil, errors.New("giggy fake dialogue: tool results are empty")
	}
	return s.owner.next()
}

func (s *giggyFakeDialogueSession) Interrupt(context.Context, string) error { return nil }

func (s *giggyFakeDialogueSession) SendControl(ctx context.Context, _ string) (ports.AssistantTurn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, errors.New("giggy fake dialogue: unexpected control turn")
}

func (s *giggyFakeDialogueSession) Close(context.Context) error { return nil }

type giggyFakeTurn struct {
	chunks <-chan string
	result ports.TurnResult
}

func newGiggyFakeTurn(chunks []string, result ports.TurnResult) *giggyFakeTurn {
	ch := make(chan string, len(chunks))
	for _, chunk := range chunks {
		ch <- chunk
	}
	close(ch)
	return &giggyFakeTurn{chunks: ch, result: result}
}

func (t *giggyFakeTurn) TextChunks() <-chan string { return t.chunks }

func (t *giggyFakeTurn) Wait(ctx context.Context) (ports.TurnResult, error) {
	if err := ctx.Err(); err != nil {
		return ports.TurnResult{}, err
	}
	return t.result, nil
}

// --- harness --------------------------------------------------------------------

type giggyHarness struct {
	*integrationHarness
	fake     *giggyFake
	dialogue *giggyFakeDialogue
}

// newGiggyHarness wires the real Giggy TTS and STT adapters through the real agent and
// runner with the m0 fake telephony/order fixture and a hand-rolled booked dialogue.
func newGiggyHarness(t *testing.T) *giggyHarness {
	t.Helper()
	fake := newGiggyFake(t)
	dialogue := &giggyFakeDialogue{}
	logs := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))

	stt, err := sttgiggy.New(sttgiggy.Config{
		APIKey: integrationGiggyAPIKey, BaseURL: fake.srv.URL,
		HTTPClient: &http.Client{}, Logger: logger,
	})
	if err != nil {
		t.Fatalf("stt New: %v", err)
	}
	tts, err := ttsgiggy.New(ttsgiggy.Config{
		APIKey: integrationGiggyAPIKey, BaseURL: fake.srv.URL,
		DefaultVoice: integrationGiggyVoice, HTTPClient: &http.Client{}, Logger: logger,
	})
	if err != nil {
		t.Fatalf("tts New: %v", err)
	}
	storage, err := local.New(t.TempDir())
	if err != nil {
		t.Fatalf("storage New: %v", err)
	}

	order := domain.Order{
		Status: domain.OrderScheduled,
		Clinic: domain.Clinic{Name: integrationClinic, Phone: "+431234567"},
		Patient: domain.Patient{
			FullName: "Synthetic Patient",
			Reason:   "Kontrolle",
			PreferredSlots: []domain.TimeRange{{
				Start: time.Date(2027, 1, 15, 8, 0, 0, 0, time.FixedZone("CET", 3600)),
				End:   time.Date(2027, 1, 15, 12, 0, 0, 0, time.FixedZone("CET", 3600)),
			}},
		},
	}
	created, err := storage.Orders().Create(context.Background(), order)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if _, err := storage.Orders().Update(context.Background(), created.ID, func(o *domain.Order) error {
		if err := o.Transition(domain.OrderPaid); err != nil {
			return err
		}
		return o.Transition(domain.OrderScheduled)
	}); err != nil {
		t.Fatalf("seed scheduled: %v", err)
	}

	ag, err := agent.New(agent.Config{
		STT: stt, TTS: tts, Dialogue: dialogue, Orders: storage.Orders(), Logger: logger,
	})
	if err != nil {
		t.Fatalf("agent New: %v", err)
	}
	session := newIntegrationSession()
	telephony := &integrationTelephony{session: session}
	run, err := runner.New(runner.Config{
		Telephony: telephony,
		Orders:    storage.Orders(),
		Agent:     ag,
		Logger:    logger,
	})
	if err != nil {
		t.Fatalf("runner New: %v", err)
	}
	return &giggyHarness{
		integrationHarness: &integrationHarness{
			store: storage, order: created, telephony: telephony, session: session,
			agent: ag, runner: run, logs: logs, baseURL: fake.srv.URL,
		},
		fake:     fake,
		dialogue: dialogue,
	}
}

func TestGiggySwapabilityFullChain(t *testing.T) {
	h := newGiggyHarness(t)
	final, err := h.run(t)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if final.Status != domain.OrderFinished {
		t.Fatalf("status = %q, want finished", final.Status)
	}
	if final.Outcome == nil || final.Outcome.Kind != domain.OutcomeBooked {
		t.Fatalf("outcome = %+v", final.Outcome)
	}
	if final.Outcome.BookedSlot == nil {
		t.Fatal("booked outcome has no booked slot")
	}
	wantSlot := time.Date(2027, 1, 15, 9, 0, 0, 0, time.FixedZone("CET", 3600))
	if !final.Outcome.BookedSlot.DateTime.Equal(wantSlot) {
		t.Errorf("booked slot = %v, want %v", final.Outcome.BookedSlot.DateTime, wantSlot)
	}
	if final.Outcome.BookedSlot.Doctor != "Dr. A" || final.Outcome.BookedSlot.Practice != "Praxis A" {
		t.Errorf("booked doctor/practice = %+v", final.Outcome.BookedSlot)
	}
	if final.Attempts != 1 {
		t.Errorf("attempts = %d, want 1", final.Attempts)
	}

	// STT final -> dialogue: the hand-rolled dialogue saw exactly the Giggy STT final.
	userTurns := h.dialogue.texts()
	if len(userTurns) != 1 || userTurns[0] != "Guten Tag." {
		t.Errorf("dialogue user turns = %q, want the Giggy STT final %q", userTurns, "Guten Tag.")
	}

	// TTS: four real stream-input sessions (disclosure, purpose, two replies), each with
	// xi-api-key (never Authorization), the pinned query, settings only on the first text
	// frame, and a terminal empty-text frame.
	tts := h.fake.ttsConns()
	if len(tts) != 4 {
		t.Fatalf("TTS connections = %d, want 4 (disclosure, purpose, reply 1, reply 2)", len(tts))
	}
	wantTexts := make([]string, 0, len(tts))
	for i, conn := range tts {
		if conn.xiKey != integrationGiggyAPIKey {
			t.Errorf("TTS[%d] xi-api-key = %q, want the API key", i, conn.xiKey)
		}
		if conn.authorization != "" {
			t.Errorf("TTS[%d] Authorization = %q, must not use Authorization", i, conn.authorization)
		}
		if conn.path != "/v1/text-to-speech/"+integrationGiggyVoice+"/stream-input" {
			t.Errorf("TTS[%d] path = %q, want the configured voice stream-input", i, conn.path)
		}
		if conn.outputFormat != "pcm_24000" {
			t.Errorf("TTS[%d] output_format = %q, want pcm_24000", i, conn.outputFormat)
		}
		if conn.inactivity != "180" {
			t.Errorf("TTS[%d] inactivity_timeout = %q, want 180", i, conn.inactivity)
		}
		if len(conn.messages) != 2 {
			t.Fatalf("TTS[%d] client messages = %d, want text + terminal", i, len(conn.messages))
		}
		first := conn.messages[0]
		text, _ := first["text"].(string)
		if text == "" {
			t.Errorf("TTS[%d] first frame text is empty", i)
		}
		settings, ok := first["voice_settings"].(map[string]any)
		if !ok {
			t.Errorf("TTS[%d] first frame is missing merged voice_settings", i)
		} else if settings["speed"] != float64(1) {
			t.Errorf("TTS[%d] voice_settings.speed = %v, want 1", i, settings["speed"])
		}
		terminal := conn.messages[1]
		if terminalText, ok := terminal["text"].(string); !ok || terminalText != "" {
			t.Errorf("TTS[%d] terminal frame = %v, want an empty text", i, terminal)
		}
		if _, ok := terminal["voice_settings"]; ok {
			t.Errorf("TTS[%d] terminal frame must not repeat voice_settings", i)
		}
		wantTexts = append(wantTexts, text)
	}
	if !strings.Contains(wantTexts[0], "KI-Assistent") {
		t.Errorf("AI disclosure was not spoken: %q", wantTexts[0])
	}
	if !strings.Contains(wantTexts[1], "Synthetic Patient") {
		t.Errorf("greeting purpose was not spoken: %q", wantTexts[1])
	}
	if wantTexts[2] != "Einen Moment bitte." {
		t.Errorf("turn-1 text = %q", wantTexts[2])
	}
	if wantTexts[3] != "Gerne, der Termin ist gebucht." {
		t.Errorf("final text = %q", wantTexts[3])
	}

	// STT: one live session, headerless canonical binary frames, start shape, one stop.
	stt := h.fake.sttConns()
	if len(stt) != 1 {
		t.Fatalf("STT connections = %d, want 1", len(stt))
	}
	sttConn := stt[0]
	if sttConn.xiKey != integrationGiggyAPIKey {
		t.Errorf("STT xi-api-key = %q", sttConn.xiKey)
	}
	if sttConn.authorization != "" {
		t.Errorf("STT Authorization = %q, must not use Authorization", sttConn.authorization)
	}
	if sttConn.path != "/v1/audio/transcriptions" {
		t.Errorf("STT path = %q", sttConn.path)
	}
	if sttConn.start == nil || sttConn.start["type"] != "start" {
		t.Fatalf("STT start = %v", sttConn.start)
	}
	for key, want := range map[string]any{
		"format": "raw", "encoding": "LINEAR16", "language": "de",
		"sampleRateHz": float64(16000), "interimResults": true,
	} {
		if sttConn.start[key] != want {
			t.Errorf("STT start[%q] = %v, want %v", key, sttConn.start[key], want)
		}
	}
	options, ok := sttConn.start["options"].(map[string]any)
	if !ok || options["endpointing"] != "external" {
		t.Errorf("STT start options = %v, want endpointing=external", sttConn.start["options"])
	}
	if sttConn.stops != 1 {
		t.Errorf("STT stop frames = %d, want 1", sttConn.stops)
	}
	inbound := utteranceFrames()
	if len(sttConn.audio) < 35 || len(sttConn.audio) > len(inbound) {
		t.Fatalf("STT binary frames = %d, want a contiguous window of at least the hangover", len(sttConn.audio))
	}
	for _, frame := range sttConn.audio {
		if len(frame) != domain.FrameBytes {
			t.Fatalf("STT binary frame length = %d, want %d", len(frame), domain.FrameBytes)
		}
	}
	start := -1
	for i := 0; i+len(sttConn.audio) <= len(inbound); i++ {
		match := true
		for j := range sttConn.audio {
			if !bytes.Equal(sttConn.audio[j], inbound[i+j]) {
				match = false
				break
			}
		}
		if match {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatal("STT audio is not one contiguous, ordered inbound window")
	}

	// Outbound canonical audio: every frame 640 bytes, at least one non-zero sample.
	h.session.mu.Lock()
	sent := append([][]byte(nil), h.session.sentAudio...)
	hangups := h.session.hangupCount
	h.session.mu.Unlock()
	if len(sent) == 0 {
		t.Fatal("no outbound canonical audio")
	}
	nonZeroOut := false
	for _, frame := range sent {
		if len(frame) != domain.FrameBytes {
			t.Fatalf("outbound frame length = %d", len(frame))
		}
		for _, b := range frame {
			if b != 0 {
				nonZeroOut = true
				break
			}
		}
	}
	if !nonZeroOut {
		t.Error("outbound audio was silent (Giggy TTS conversion did not produce samples)")
	}
	if hangups != 1 {
		t.Errorf("hangup count = %d, want 1", hangups)
	}

	// Hygiene: the fake Giggy key never appears in the captured logs.
	if strings.Contains(h.logs.String(), integrationGiggyAPIKey) {
		t.Error("fake Giggy API key leaked into logs")
	}
}
